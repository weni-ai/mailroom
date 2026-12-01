package humansupport

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/core/msgio"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/runtime/metrics"

	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"
)

// outcomes of an action, used as label of mr_human_support_action_total
const (
	outcomeQueued         = "queued"
	outcomePending        = "pending"
	outcomeFailed         = "failed"
	outcomeSkipped        = "skipped"
	outcomeDegradedAuthor = "degraded_author"
)

// timeoutConn gives every command a time limit, so a slow Redis can't hold an emission past its deadline
type timeoutConn struct {
	redis.Conn
	timeout time.Duration
}

func (c timeoutConn) Do(cmd string, args ...interface{}) (interface{}, error) {
	return redis.DoWithTimeout(c.Conn, c.timeout, cmd, args...)
}

// emitTimeout is the maximum time a single emission can take
func emitTimeout(rt *runtime.Runtime) time.Duration {
	return time.Duration(rt.Config.HumanSupportEmitTimeoutMs) * time.Millisecond
}

// FormatOccurredAt formats an instant as the contract wants: UTC, RFC 3339 with exactly 3 fraction digits (the
// database keeps microseconds, so it is rounded to them and then truncated to milliseconds).
func FormatOccurredAt(t time.Time) string {
	return t.UTC().Round(time.Microsecond).Truncate(time.Millisecond).Format("2006-01-02T15:04:05.000Z")
}

// actionMap turns the typed metadata into the map a courier msg carries. It is built only from the contract structs.
func actionMap(md ActionMetadata) (map[string]interface{}, error) {
	raw, err := json.Marshal(md)
	if err != nil {
		return nil, err
	}
	m := make(map[string]interface{})
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// queueAction queues an action to courier for the target, with a time limit. It never panics: the sanity checks of
// the queueing code (which panic) are turned into errors. The action is not saved in msgs_msg and takes no topup. It
// is queued directly (not through msgio.SendMessages) so the error reaches the caller.
func queueAction(ctx context.Context, rt *runtime.Runtime, target *Target, md ActionMetadata) error {
	start := time.Now()

	metadata, err := actionMap(md)
	if err != nil {
		return errors.Wrap(err, "error building action metadata")
	}

	msg, err := models.NewCourierActionMsg(target.Org, target.Channel, target.ContactID, target.URN, metadata)
	if err != nil {
		return errors.Wrap(err, "error building action msg")
	}

	timeout := emitTimeout(rt)
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// buffered so the goroutine can always finish, even if we stopped waiting for it
	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("panic queueing action: %v", r)
			}
		}()

		rc, err := rt.RP.GetContext(ctx)
		if err != nil {
			done <- errors.Wrap(err, "error getting redis connection")
			return
		}
		defer rc.Close()

		done <- msgio.QueueCourierMessages(timeoutConn{rc, timeout}, target.ContactID, []*models.Msg{msg})
	}()

	select {
	case err = <-done:
	case <-ctx.Done():
		err = errors.Wrap(ctx.Err(), "timeout queueing action")
	}

	metrics.ObserveHumanSupportEnqueueElapsed(md.ActionType, time.Since(start).Seconds())
	return err
}

// targetLog returns the log fields that identify a target, never the URN
func targetLog(ticket *models.Ticket, target *Target) logrus.Fields {
	fields := logrus.Fields{
		"ticket_uuid": ticket.UUID(),
		"contact_id":  ticket.ContactID(),
	}
	if target != nil {
		fields["channel_uuid"] = target.Channel.UUID()
		fields["project_uuid"] = target.ProjectUUID
	}
	return fields
}

// EmitStarted queues the `started` milestone of a ticket that was just opened (and committed). It never fails the
// caller because of the queue: if the milestone can't be queued it is saved as pending to be sent again. It returns an
// error only if it could not even be saved as pending.
func EmitStarted(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, ticket *models.Ticket) error {
	return emitMilestone(ctx, rt, oa, ticket, EventStarted, ticket.OpenedOn())
}

// EmitEnded queues the `ended` milestone of a ticket that was just closed, with the same guarantees as EmitStarted
func EmitEnded(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, ticket *models.Ticket) error {
	closedOn := ticket.ClosedOn()
	if closedOn == nil {
		return errors.Errorf("ticket %s has no closed_on", ticket.UUID())
	}
	return emitMilestone(ctx, rt, oa, ticket, EventEnded, *closedOn)
}

func emitMilestone(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, ticket *models.Ticket, event string, at time.Time) error {
	if at.IsZero() {
		return errors.Errorf("ticket %s has no time for event %s", ticket.UUID(), event)
	}

	eventID := EventID(string(ticket.UUID()), event)
	record := &PendingRecord{
		V:          pendingRecordVersion,
		EventID:    eventID,
		Event:      event,
		TicketUUID: string(ticket.UUID()),
		OrgID:      ticket.OrgID(),
		OccurredAt: FormatOccurredAt(at),
	}

	target, err := ResolveTarget(ctx, rt, oa, ticket)
	if err != nil {
		// can't tell the scope now, so keep the milestone to decide later
		return savePending(ctx, rt, record, ticket, nil, errors.Wrap(err, "error resolving target"))
	}
	if target == nil {
		metrics.IncHumanSupportAction(ActionTypeHumanSupportEvent, outcomeSkipped)
		return nil
	}

	err = queueAction(ctx, rt, target, record.Metadata())
	if err != nil {
		return savePending(ctx, rt, record, ticket, target, err)
	}

	metrics.IncHumanSupportAction(ActionTypeHumanSupportEvent, outcomeQueued)
	return nil
}

// savePending keeps a milestone that could not be queued so the job sends it again
func savePending(ctx context.Context, rt *runtime.Runtime, record *PendingRecord, ticket *models.Ticket, target *Target, cause error) error {
	record.LastError = errorClass(cause)
	record.CreatedAt = time.Now().UTC().Format(time.RFC3339)

	log := logrus.WithFields(targetLog(ticket, target)).WithFields(logrus.Fields{"event_id": record.EventID, "event": record.Event})

	next := time.Now().Add(time.Duration(rt.Config.HumanSupportPendingBackoffSeconds) * time.Second)
	if err := pendingSave(ctx, rt, record, next); err != nil {
		metrics.IncHumanSupportAction(ActionTypeHumanSupportEvent, outcomeFailed)
		log.WithError(err).WithField("cause", record.LastError).Error("error saving pending human support milestone")
		return errors.Wrap(err, "error saving pending human support milestone")
	}

	metrics.IncHumanSupportAction(ActionTypeHumanSupportEvent, outcomePending)
	log.WithField("cause", record.LastError).Error("error queueing human support milestone, saved as pending")
	return nil
}

// errorClass returns a short description of an error that is safe to log and store: no dynamic content
func errorClass(err error) string {
	if err == nil {
		return ""
	}
	cause := errors.Cause(err)
	if cause == context.DeadlineExceeded {
		return "timeout"
	}
	return fmt.Sprintf("%T", cause)
}

// EmitRead queues a `read` status for the (already validated, unique) client message ids as a single batch. Unlike
// the other emissions it returns the queue error, so the caller can ask chats-engine to deliver the event again.
func EmitRead(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, ticket *models.Ticket, ids []string) error {
	target, err := ResolveTarget(ctx, rt, oa, ticket)
	if err != nil {
		return errors.Wrap(err, "error resolving target")
	}
	if target == nil || len(ids) == 0 {
		metrics.IncHumanSupportAction(ActionTypeMessageStatus, outcomeSkipped)
		return nil
	}

	md := ActionMetadata{
		ActionType:    ActionTypeMessageStatus,
		MessageStatus: &MessageStatusUpdate{IDs: ids, Status: StatusRead},
	}
	if err := queueAction(ctx, rt, target, md); err != nil {
		metrics.IncHumanSupportAction(ActionTypeMessageStatus, outcomeFailed)
		logrus.WithFields(targetLog(ticket, target)).WithField("cause", errorClass(err)).Error("error queueing read status")
		return err
	}

	metrics.IncHumanSupportAction(ActionTypeMessageStatus, outcomeQueued)
	return nil
}

// EmitTypingStart queues a typing indicator with the author for the target of the ticket. There is no retry: the
// next heartbeat replaces it. The error is returned only so the caller can log it with its own context.
func EmitTypingStart(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, ticket *models.Ticket, user *RoomCallbackUser) error {
	target, err := ResolveTarget(ctx, rt, oa, ticket)
	if err != nil {
		return errors.Wrap(err, "error resolving target")
	}
	if target == nil {
		metrics.IncHumanSupportAction(ActionTypeTypingIndicator, outcomeSkipped)
		return nil
	}

	md := ActionMetadata{
		ActionType: ActionTypeTypingIndicator,
		Author:     NewAuthor(rt, ticket, target.ProjectUUID, user),
	}
	if err := queueAction(ctx, rt, target, md); err != nil {
		metrics.IncHumanSupportAction(ActionTypeTypingIndicator, outcomeFailed)
		logrus.WithFields(targetLog(ticket, target)).WithField("cause", errorClass(err)).Error("error queueing typing indicator")
		return err
	}

	metrics.IncHumanSupportAction(ActionTypeTypingIndicator, outcomeQueued)
	return nil
}

// NewAuthor builds the author of a callback user with the configured secret. When the author can't get an id (no
// secret, project or valid e-mail) it is degraded to its type only, a warning with IDs is logged and the degradation
// counter goes up. Neither the e-mail nor the secret is ever logged.
func NewAuthor(rt *runtime.Runtime, ticket *models.Ticket, projectUUID string, user *RoomCallbackUser) *Author {
	var firstName, email string
	if user != nil {
		firstName, email = user.FirstName, user.Email
	}

	author := BuildAuthor(rt.Config.HumanSupportAuthorSecret, projectUUID, firstName, email)
	if author.IsDegraded() {
		metrics.IncHumanSupportAction("author", outcomeDegradedAuthor)
		logrus.WithFields(logrus.Fields{
			"ticket_uuid":  ticket.UUID(),
			"contact_id":   ticket.ContactID(),
			"project_uuid": projectUUID,
		}).Warn("human support author degraded to its type only")
	}
	return author
}

// EmitDelivered queues a `delivered` status for a shopper message that reached the ticket. It addresses the URN and
// channel of the message itself (so it needs no ticket scope and no ticket config), only logs and measures a failure,
// and never retries: a later `read` supersedes it. It does nothing when the message has no valid external id.
func EmitDelivered(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, channel *models.Channel, contactID models.ContactID, urn urns.URN, urnID models.URNID, externalID string) error {
	if !IsValidClientMessageID(externalID) {
		metrics.IncHumanSupportAction(ActionTypeMessageStatus, outcomeSkipped)
		return nil
	}

	scheme, path, _, _ := urn.ToParts()
	target, err := urns.NewURNFromParts(scheme, path, fmt.Sprintf("id=%d&channel=%s", urnID, channel.UUID()), "")
	if err != nil {
		return errors.Wrap(err, "error building target urn")
	}

	t := &Target{
		Org:         oa.Org(),
		Channel:     channel,
		ContactID:   contactID,
		URN:         target,
		ProjectUUID: string(oa.Org().ProjectUUID()),
	}

	md := ActionMetadata{
		ActionType:    ActionTypeMessageStatus,
		MessageStatus: &MessageStatusUpdate{IDs: []string{externalID}, Status: StatusDelivered},
	}
	if err := queueAction(ctx, rt, t, md); err != nil {
		metrics.IncHumanSupportAction(ActionTypeMessageStatus, outcomeFailed)
		logrus.WithFields(logrus.Fields{
			"contact_id":   contactID,
			"channel_uuid": channel.UUID(),
			"project_uuid": t.ProjectUUID,
			"cause":        errorClass(err),
		}).Error("error queueing delivered status")
		return err
	}

	metrics.IncHumanSupportAction(ActionTypeMessageStatus, outcomeQueued)
	return nil
}

// ReplyAuthor builds the author of an agent reply (msg.create). It returns nil for a ticket out of scope, so only
// replies of human support of a WWC contact carry an author. It never fails the reply: if the scope can't be
// resolved the reply goes without author, and the problem is logged with IDs only.
func ReplyAuthor(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, ticket *models.Ticket, user *RoomCallbackUser) *Author {
	target, err := ResolveTarget(ctx, rt, oa, ticket)
	if err != nil {
		logrus.WithFields(logrus.Fields{"ticket_uuid": ticket.UUID(), "contact_id": ticket.ContactID()}).WithField("cause", errorClass(err)).Error("error resolving human support scope for reply author")
		return nil
	}
	if target == nil {
		return nil
	}
	return NewAuthor(rt, ticket, target.ProjectUUID, user)
}
