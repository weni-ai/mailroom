package handler

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"time"

	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/utils"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/null"
	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"
)

const (
	// IGDMHandoffType is the contact-queue task Courier pushes for an Instagram secondary action.
	IGDMHandoffType = "ig_dm_handoff"
)

// igDMHandoffTicketNS is the UUID v5 namespace for the ticket uuid opened from a handoff msg_uuid.
var igDMHandoffTicketNS = [16]byte{0x3e, 0x9a, 0x71, 0x04, 0xc2, 0x58, 0x4d, 0x1b, 0x8f, 0x20, 0x6a, 0x91, 0x47, 0x0e, 0x5c, 0xd3}

var liveDeskStatusRE = regexp.MustCompile(`status (\d{3})`)

// IGDMHandoffEvent is the ig_dm_handoff payload. Identifiers are taken from the task;
// text, attachments, metadata, and external_id come from the stored msgs_msg row.
type IGDMHandoffEvent struct {
	OrgID         models.OrgID       `json:"org_id"`
	ChannelID     models.ChannelID   `json:"channel_id"`
	ContactID     models.ContactID   `json:"contact_id"`
	URN           urns.URN           `json:"urn"`
	URNID         models.URNID       `json:"urn_id"`
	MsgID         flows.MsgID        `json:"msg_id"`
	MsgUUID       flows.MsgUUID      `json:"msg_uuid"`
	MsgExternalID null.String        `json:"msg_external_id"`
	Text          string             `json:"text"`
	Attachments   []utils.Attachment `json:"attachments"`
	Metadata      json.RawMessage    `json:"metadata"`
	IGDMTrigger   string             `json:"ig_dm_trigger"`
	NewContact    bool               `json:"new_contact"`
	CreatedOn     time.Time          `json:"created_on"`
}

func handleIGDMHandoff(ctx context.Context, rt *runtime.Runtime, taskOrgID int, queuedOn time.Time, event *IGDMHandoffEvent) error {
	log := igDMHandoffLog(event, queuedOn, "", "")
	if event.OrgID == 0 || event.ContactID == models.NilContactID || event.ChannelID == models.NilChannelID || event.MsgID == 0 || event.MsgUUID == "" {
		log.Error("ig dm handoff missing ids")
		return nil
	}
	if taskOrgID != 0 && int(event.OrgID) != taskOrgID {
		log.WithField("task_org_id", taskOrgID).Error("ig dm handoff org does not match task")
		return nil
	}

	oa, err := models.GetOrgAssets(ctx, rt, event.OrgID)
	if err != nil {
		return errors.Wrap(err, "error loading org")
	}
	msgs, err := models.GetMessagesByID(ctx, rt.DB, event.OrgID, models.DirectionIn, []models.MsgID{models.MsgID(event.MsgID)})
	if err != nil {
		return errors.Wrap(err, "error loading handoff message")
	}
	if len(msgs) == 0 {
		log.Error("ig dm handoff message not in org")
		return nil
	}
	msg := msgs[0]
	if msg.ContactID() != event.ContactID || msg.ChannelID() != event.ChannelID || msg.UUID() != event.MsgUUID {
		log.Error("ig dm handoff message does not match task")
		return nil
	}
	if !igDMHandoffMarked(msg) {
		log.Error("ig dm handoff marker missing")
		return nil
	}

	contacts, err := models.LoadContacts(ctx, rt.DB, oa, []models.ContactID{event.ContactID})
	if err != nil {
		return errors.Wrap(err, "error loading contact")
	}
	if len(contacts) == 0 {
		log.Error("ig dm handoff contact not in org")
		if err := models.UpdateMessage(ctx, rt.DB, event.MsgID, models.MsgStatusHandled, models.VisibilityArchived, models.MsgTypeInbox, models.NilTopupID); err != nil {
			return errors.Wrap(err, "error marking deleted contact handoff as handled")
		}
		return nil
	}
	contact := contacts[0]
	channel := oa.ChannelByID(event.ChannelID)
	if channel == nil {
		log.Error("ig dm handoff channel not in org")
		return nil
	}

	trigger := igDMHandoffTrigger(msg)
	log = igDMHandoffLog(event, queuedOn, "", trigger)
	if trigger == "unknown" {
		log.Info("ig dm handoff unknown trigger")
	}

	if msg.Status() == models.MsgStatusHandled {
		return nil
	}

	if contact.Status() == models.ContactStatusBlocked {
		if err := models.UpdateMessage(ctx, rt.DB, event.MsgID, models.MsgStatusHandled, models.VisibilityArchived, models.MsgTypeInbox, models.NilTopupID); err != nil {
			return errors.Wrap(err, "error marking blocked contact handoff as handled")
		}
		return nil
	}

	tickets, err := models.LoadOpenTicketsForContact(ctx, rt.DB, contact)
	if err != nil {
		return errors.Wrap(err, "error loading open tickets")
	}
	if len(tickets) > 0 {
		return forwardIGDMHandoff(ctx, rt, oa, tickets, msg, event, queuedOn, trigger)
	}

	ticketer, topic := liveDeskTarget(oa)
	if ticketer == nil || topic == nil {
		if err := models.UpdateMessage(ctx, rt.DB, event.MsgID, models.MsgStatusHandled, models.VisibilityVisible, models.MsgTypeInbox, models.NilTopupID); err != nil {
			return errors.Wrap(err, "error marking handoff as inbox")
		}
		log.Info("no live desk ticketer for ig dm handoff")
		return nil
	}
	return openIGDMHandoff(ctx, rt, oa, contact, ticketer, topic, msg, event, queuedOn, trigger)
}

func forwardIGDMHandoff(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, tickets []*models.Ticket, msg *models.Msg, event *IGDMHandoffEvent, queuedOn time.Time, trigger string) error {
	metadata, err := igDMHandoffMetadataJSON(msg)
	if err != nil {
		return err
	}
	for _, ticket := range tickets {
		if err := ticket.ForwardIncoming(ctx, rt, oa, msg.UUID(), msg.Text(), msg.Attachments(), metadata, msg.ExternalID()); err != nil {
			return igDMHandoffCallResult(event, queuedOn, string(ticket.UUID()), trigger, err)
		}
	}
	if err := models.UpdateMessage(ctx, rt.DB, event.MsgID, models.MsgStatusHandled, models.VisibilityVisible, models.MsgTypeInbox, models.NilTopupID); err != nil {
		return errors.Wrap(err, "error marking handoff as handled")
	}
	if err := models.UpdateTicketLastActivity(ctx, rt.DB, tickets); err != nil {
		return errors.Wrap(err, "error updating ticket last activity")
	}
	igDMHandoffLog(event, queuedOn, string(tickets[0].UUID()), trigger).Info("forwarded ig dm handoff to open ticket")
	return nil
}

func openIGDMHandoff(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, contact *models.Contact, ticketer *models.Ticketer, topic *models.Topic, msg *models.Msg, event *IGDMHandoffEvent, queuedOn time.Time, trigger string) error {
	ticketUUID := igDMHandoffTicketUUID(event.MsgUUID)
	existing, err := models.LookupTicketByUUID(ctx, rt.DB, ticketUUID)
	if err != nil {
		return errors.Wrap(err, "error looking up handoff ticket")
	}
	if existing != nil {
		if existing.Status() != models.TicketStatusOpen {
			igDMHandoffLog(event, queuedOn, string(ticketUUID), trigger).Info("ig dm handoff ticket already closed")
			return nil
		}
		return forwardIGDMHandoff(ctx, rt, oa, []*models.Ticket{existing}, msg, event, queuedOn, trigger)
	}

	desk, err := sellerDesk(ctx, rt, ticketer)
	if err != nil {
		return err
	}
	logger := &models.HTTPLogger{}
	defer func() {
		if insertErr := logger.Insert(ctx, rt.DB); insertErr != nil {
			igDMHandoffLog(event, queuedOn, string(ticketUUID), trigger).WithError(insertErr).Error("error writing live desk http log")
		}
	}()

	roomUUID, err := desk.OpenSellerRoom(ctx, oa, contact, topic, ticketUUID, string(event.URN), logger.Ticketer(ticketer))
	if err != nil {
		return igDMHandoffCallResult(event, queuedOn, string(ticketUUID), trigger, err)
	}

	ticket, err := insertIGDMHandoffTicket(ctx, rt, oa, contact, ticketer, topic, ticketUUID, roomUUID)
	if err != nil {
		return err
	}
	return forwardIGDMHandoff(ctx, rt, oa, []*models.Ticket{ticket}, msg, event, queuedOn, trigger)
}

func insertIGDMHandoffTicket(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, contact *models.Contact, ticketer *models.Ticketer, topic *models.Topic, ticketUUID flows.TicketUUID, roomUUID string) (*models.Ticket, error) {
	open, err := models.LoadOpenTicketsForContact(ctx, rt.DB, contact)
	if err != nil {
		return nil, err
	}
	if len(open) > 0 {
		return open[0], nil
	}

	ticket := models.NewTicket(
		ticketUUID,
		oa.OrgID(),
		contact.ID(),
		ticketer.ID(),
		roomUUID,
		topic.ID(),
		"",
		models.NilUserID,
		nil,
	)
	tx, err := rt.DB.BeginTxx(ctx, nil)
	if err != nil {
		return nil, errors.Wrap(err, "error starting ticket transaction")
	}
	defer tx.Rollback()
	if err := models.InsertTickets(ctx, tx, []*models.Ticket{ticket}); err != nil {
		return nil, errors.Wrap(err, "error inserting ticket")
	}
	evt := models.NewTicketOpenedEvent(ticket, models.NilUserID, models.NilUserID)
	if err := models.InsertTicketEvents(ctx, tx, []*models.TicketEvent{evt}); err != nil {
		return nil, errors.Wrap(err, "error inserting ticket events")
	}
	if err := models.NotificationsFromTicketEvents(ctx, tx, oa, map[*models.Ticket]*models.TicketEvent{ticket: evt}); err != nil {
		return nil, errors.Wrap(err, "error inserting ticket notifications")
	}
	if err := tx.Commit(); err != nil {
		return nil, errors.Wrap(err, "error committing ticket")
	}
	return ticket, nil
}

func igDMHandoffCallResult(event *IGDMHandoffEvent, queuedOn time.Time, ticketUUID, trigger string, callErr error) error {
	log := igDMHandoffLog(event, queuedOn, ticketUUID, trigger).WithError(callErr)
	if liveDeskBadRequest(callErr) {
		log.Error("live desk rejected ig dm handoff")
		return nil
	}
	log.Error("live desk ig dm handoff failed")
	return callErr
}

func liveDeskBadRequest(err error) bool {
	if err == nil {
		return false
	}
	if errors.Cause(err) == models.ErrLiveDeskBadRequest {
		return true
	}
	for e := err; e != nil; e = errors.Unwrap(e) {
		match := liveDeskStatusRE.FindStringSubmatch(e.Error())
		if len(match) != 2 {
			continue
		}
		code, convErr := strconv.Atoi(match[1])
		if convErr != nil {
			continue
		}
		if code >= 400 && code < 500 && code != 429 {
			return true
		}
	}
	return false
}

func igDMHandoffMarked(msg *models.Msg) bool {
	marked, ok := msg.Metadata()["ig_dm_handoff"].(bool)
	return ok && marked
}

func igDMHandoffTrigger(msg *models.Msg) string {
	trigger, _ := msg.Metadata()["ig_dm_trigger"].(string)
	return trigger
}

func igDMHandoffMetadataJSON(msg *models.Msg) (json.RawMessage, error) {
	if len(msg.Metadata()) == 0 {
		return nil, nil
	}
	raw, err := json.Marshal(msg.Metadata())
	if err != nil {
		return nil, errors.Wrap(err, "error marshalling handoff metadata")
	}
	return raw, nil
}

func igDMHandoffTicketUUID(msgUUID flows.MsgUUID) flows.TicketUUID {
	mac := sha1.New()
	_, _ = mac.Write(igDMHandoffTicketNS[:])
	_, _ = io.WriteString(mac, string(msgUUID))
	sum := mac.Sum(nil)[:16]
	sum[6] = (sum[6] & 0x0f) | 0x50
	sum[8] = (sum[8] & 0x3f) | 0x80
	return flows.TicketUUID(fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16]))
}

func igDMHandoffLog(event *IGDMHandoffEvent, queuedOn time.Time, ticketUUID, trigger string) *logrus.Entry {
	fields := logrus.Fields{
		"org_id":     event.OrgID,
		"contact_id": event.ContactID,
		"channel_id": event.ChannelID,
		"msg_id":     event.MsgID,
		"task_type":  IGDMHandoffType,
	}
	if ticketUUID != "" {
		fields["ticket_uuid"] = ticketUUID
	}
	if trigger != "" {
		fields["ig_dm_trigger"] = trigger
	}
	if !queuedOn.IsZero() {
		fields["elapsed_ms"] = time.Since(queuedOn).Milliseconds()
	}
	return logrus.WithFields(fields)
}
