package handler

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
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
	// SellerMsgEventType is the contact-queue task Courier pushes for a WhatsApp Business app echo.
	SellerMsgEventType = "seller_msg_event"
	// sellerHandoverMaxRunes is the most recent part of an attendance transcript written to wa_conversation_handover.
	sellerHandoverMaxRunes = 32000
	// sellerOpenerLookback is how far before opened_on a first attendance looks for the echo Courier stored
	// before the ticket row. A contact that already has a closed ticket uses that closed_on instead.
	sellerOpenerLookback = 15 * time.Minute
	// sellerOpenerMessageCap is the newest seller echoes loaded from before opened_on.
	sellerOpenerMessageCap = 50
)

// sellerTicketNS is the UUID v5 namespace for the ticket uuid sent to Live Desk.
// It is derived from the channel, contact, and earliest occurred_on so a retry uses the same uuid.
var sellerTicketNS = [16]byte{0x7c, 0x1a, 0x0e, 0x3a, 0x4b, 0x2d, 0x4f, 0x8e, 0x9a, 0x6c, 0x0d, 0x5e, 0x1f, 0x2a, 0x3b, 0x4c}

// SellerMsgEvent is the seller_msg_event payload. new_contact uses the same open as any other echo.
type SellerMsgEvent struct {
	ContactID     models.ContactID   `json:"contact_id"`
	OrgID         models.OrgID       `json:"org_id"`
	ChannelID     models.ChannelID   `json:"channel_id"`
	MsgID         flows.MsgID        `json:"msg_id"`
	MsgUUID       flows.MsgUUID      `json:"msg_uuid"`
	MsgExternalID null.String        `json:"msg_external_id"`
	URN           urns.URN           `json:"urn"`
	URNID         models.URNID       `json:"urn_id"`
	Text          string             `json:"text"`
	Attachments   []utils.Attachment `json:"attachments"`
	Metadata      json.RawMessage    `json:"metadata"`
	NewContact    bool               `json:"new_contact"`
	OccurredOn    time.Time          `json:"occurred_on"`
}

func handleSellerMsgEvent(ctx context.Context, rt *runtime.Runtime, taskOrgID int, queuedOn time.Time, event *SellerMsgEvent) error {
	log := sellerLog(event, queuedOn, "")
	if event.OrgID == 0 || event.ContactID == models.NilContactID || event.ChannelID == models.NilChannelID || event.MsgID == 0 {
		log.Error("seller event missing ids")
		return nil
	}
	if taskOrgID != 0 && int(event.OrgID) != taskOrgID {
		log.WithField("task_org_id", taskOrgID).Error("seller event org does not match task")
		return nil
	}
	if event.OccurredOn.IsZero() {
		event.OccurredOn = time.Now().UTC()
	}

	oa, err := models.GetOrgAssets(ctx, rt, event.OrgID)
	if err != nil {
		return errors.Wrap(err, "error loading org")
	}
	contacts, err := models.LoadContacts(ctx, rt.DB, oa, []models.ContactID{event.ContactID})
	if err != nil {
		return errors.Wrap(err, "error loading contact")
	}
	if len(contacts) == 0 {
		log.Error("seller event contact not in org")
		return nil
	}
	if oa.ChannelByID(event.ChannelID) == nil {
		log.Error("seller event channel not in org")
		return nil
	}
	contact := contacts[0]

	tickets, err := models.LoadOpenTicketsForContact(ctx, rt.DB, contact)
	if err != nil {
		return errors.Wrap(err, "error loading open tickets")
	}
	if len(tickets) > 0 {
		return forwardSellerEcho(ctx, rt, oa, contact, tickets, event, queuedOn)
	}

	ticketer, topic := liveDeskTarget(oa)
	if ticketer == nil || topic == nil {
		log.Info("no live desk ticketer for seller event")
		return nil
	}
	return openSellerAttendance(ctx, rt, oa, contact, ticketer, topic, event, queuedOn)
}

func forwardSellerEcho(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, contact *models.Contact, tickets []*models.Ticket, event *SellerMsgEvent, queuedOn time.Time) error {
	for _, ticket := range tickets {
		ticketer := oa.TicketerByID(ticket.TicketerID())
		if ticketer == nil {
			return errors.Errorf("ticketer %d not in org", ticket.TicketerID())
		}
		desk, err := sellerDesk(ctx, rt, ticketer)
		if err != nil {
			return err
		}
		logger := &models.HTTPLogger{}
		err = desk.RecordSellerEcho(ctx, string(ticket.ExternalID()), event.Text, event.Attachments, event.Metadata, event.MsgExternalID, event.OccurredOn, logger.Ticketer(ticketer))
		if insertErr := logger.Insert(ctx, rt.DB); insertErr != nil {
			sellerLog(event, queuedOn, string(ticket.UUID())).WithError(insertErr).Error("error writing live desk http log")
		}
		if err != nil {
			return sellerCallResult(ctx, rt, event, queuedOn, string(ticket.UUID()), ticketer.ID(), string(ticket.ExternalID()), err)
		}
		if err := models.MarkSellerAttendance(ctx, rt.DB, ticket); err != nil {
			return err
		}
	}
	if err := models.UpdateTicketLastActivity(ctx, rt.DB, tickets); err != nil {
		return errors.Wrap(err, "error updating ticket last activity")
	}
	sellerLog(event, queuedOn, string(tickets[0].UUID())).Info("recorded seller echo on open ticket")
	return nil
}

func openSellerAttendance(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, contact *models.Contact, ticketer *models.Ticketer, topic *models.Topic, event *SellerMsgEvent, queuedOn time.Time) error {
	gap, err := models.LookupUnresolvedSellerRoom(ctx, rt.DB, event.ChannelID, event.ContactID)
	if err != nil {
		return err
	}
	// A row already here means Live Desk failed earlier. Replay every message since that
	// instant. A first attempt posts only this echo; the contact queue delivers the rest.
	replayGap := gap != nil
	occurred := event.OccurredOn.UTC().Truncate(time.Microsecond)
	if gap != nil && !gap.OccurredOn.IsZero() {
		occurred = gap.OccurredOn.UTC().Truncate(time.Microsecond)
	}
	ticketUUID := sellerTicketUUID(event.ChannelID, event.ContactID, occurred)
	roomUUID := ""
	if gap != nil {
		roomUUID = string(gap.RoomUUID)
	}

	desk, err := sellerDesk(ctx, rt, ticketer)
	if err != nil {
		return err
	}
	logger := &models.HTTPLogger{}
	defer func() {
		if insertErr := logger.Insert(ctx, rt.DB); insertErr != nil {
			sellerLog(event, queuedOn, string(ticketUUID)).WithError(insertErr).Error("error writing live desk http log")
		}
	}()

	if roomUUID == "" {
		roomUUID, err = desk.OpenSellerRoom(ctx, oa, contact, topic, ticketUUID, string(event.URN), logger.Ticketer(ticketer))
		if err != nil {
			if errors.Cause(err) == models.ErrLiveDeskBadRequest {
				sellerLog(event, queuedOn, string(ticketUUID)).WithError(err).Error("live desk rejected seller room")
				return nil
			}
			if _, saveErr := models.UpsertSellerRoom(ctx, rt.DB, event.OrgID, event.ChannelID, event.ContactID, ticketer.ID(), "", occurred); saveErr != nil {
				return saveErr
			}
			sellerLog(event, queuedOn, string(ticketUUID)).WithError(err).Error("live desk seller room failed")
			return nil
		}
	}

	saved, err := models.UpsertSellerRoom(ctx, rt.DB, event.OrgID, event.ChannelID, event.ContactID, ticketer.ID(), roomUUID, occurred)
	if err != nil {
		return err
	}
	ticket, err := ensureSellerTicket(ctx, rt, oa, contact, ticketer, topic, ticketUUID, roomUUID)
	if err != nil {
		return err
	}
	var postErr error
	if replayGap {
		postErr = postSellerGap(ctx, rt, oa, desk, ticketer, ticket, event.ChannelID, occurred, logger)
	} else {
		postErr = desk.RecordSellerEcho(ctx, roomUUID, event.Text, event.Attachments, event.Metadata, event.MsgExternalID, event.OccurredOn, logger.Ticketer(ticketer))
	}
	if postErr != nil {
		return sellerCallResult(ctx, rt, event, queuedOn, string(ticket.UUID()), ticketer.ID(), roomUUID, postErr)
	}
	if err := models.UpdateTicketLastActivity(ctx, rt.DB, []*models.Ticket{ticket}); err != nil {
		return errors.Wrap(err, "error updating ticket last activity")
	}
	if err := models.ResolveSellerRoom(ctx, rt.DB, saved.ID); err != nil {
		return err
	}
	sellerLog(event, queuedOn, string(ticket.UUID())).Info("opened seller attendance")
	return nil
}

// sellerCallResult stores a gap and returns nil for a retriable Live Desk failure.
// A 4xx is logged and not retried. A failure to store the gap is returned so the contact queue can retry it.
// roomUUID is the Live Desk room already tied to this contact, if any. An empty value means
// the cron still has to CreateRoom. Seeding the existing ticket room avoids opening a second one.
func sellerCallResult(ctx context.Context, rt *runtime.Runtime, event *SellerMsgEvent, queuedOn time.Time, ticketUUID string, ticketerID models.TicketerID, roomUUID string, callErr error) error {
	log := sellerLog(event, queuedOn, ticketUUID).WithError(callErr)
	if errors.Cause(callErr) == models.ErrLiveDeskBadRequest {
		gap, lookupErr := models.LookupUnresolvedSellerRoom(ctx, rt.DB, event.ChannelID, event.ContactID)
		if lookupErr != nil {
			return lookupErr
		}
		if gap != nil {
			if err := models.ResolveSellerRoom(ctx, rt.DB, gap.ID); err != nil {
				return err
			}
		}
		log.Error("live desk rejected seller echo")
		return nil
	}
	if _, err := models.UpsertSellerRoom(ctx, rt.DB, event.OrgID, event.ChannelID, event.ContactID, ticketerID, roomUUID, event.OccurredOn); err != nil {
		return err
	}
	log.Error("live desk seller echo failed")
	return nil
}

func postSellerGap(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, desk models.SellerRoomService, ticketer *models.Ticketer, ticket *models.Ticket, channelID models.ChannelID, since time.Time, logger *models.HTTPLogger) error {
	msgs, err := models.LoadAttendanceMessages(ctx, rt.DB, ticket.ContactID(), since, time.Now().Add(time.Minute))
	if err != nil {
		return err
	}
	for _, msg := range msgs {
		if msg.ChannelID != channelID {
			continue
		}
		switch {
		case msg.Direction == models.DirectionOut && msg.Origin() == models.SellerAttendanceOrigin:
			err = desk.RecordSellerEcho(ctx, string(ticket.ExternalID()), msg.Text, msg.AttachmentList(), metadataRaw(msg), msg.ExternalID, msg.EchoTime(), logger.Ticketer(ticketer))
		case msg.Direction == models.DirectionIn:
			err = ticket.ForwardIncoming(ctx, rt, oa, msg.UUID, msg.Text, msg.AttachmentList(), metadataRaw(msg), msg.ExternalID)
		default:
			continue
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func ensureSellerTicket(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, contact *models.Contact, ticketer *models.Ticketer, topic *models.Topic, ticketUUID flows.TicketUUID, roomUUID string) (*models.Ticket, error) {
	open, err := models.LoadOpenTicketsForContact(ctx, rt.DB, contact)
	if err != nil {
		return nil, err
	}
	if len(open) > 0 {
		if open[0].ExternalID() == "" && roomUUID != "" {
			if err := models.UpdateTicketExternalID(ctx, rt.DB, open[0], roomUUID); err != nil {
				return nil, err
			}
		}
		if err := models.MarkSellerAttendance(ctx, rt.DB, open[0]); err != nil {
			return nil, err
		}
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
		map[string]interface{}{models.SellerAttendanceConfigKey: models.SellerAttendanceOrigin},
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

func recordSellerHandover(ctx context.Context, rt *runtime.Runtime, ticket *models.Ticket, contact *models.Contact) error {
	closed := time.Now()
	if ticket.ClosedOn() != nil {
		closed = *ticket.ClosedOn()
	}
	msgs, err := models.LoadAttendanceMessages(ctx, rt.DB, ticket.ContactID(), ticket.OpenedOn(), closed)
	if err != nil {
		return err
	}
	// Courier inserts the opening echo before InsertTickets sets opened_on, so created_on >= opened_on misses it.
	// The previous attendance's closed_on is the exclusive floor. Without one, the lookback stays bounded.
	lower := ticket.OpenedOn().Add(-sellerOpenerLookback)
	previousClosed, err := models.LatestClosedOnBefore(ctx, rt.DB, ticket.OrgID(), ticket.ContactID(), ticket.ID(), ticket.OpenedOn())
	if err != nil {
		return err
	}
	if previousClosed != nil {
		lower = *previousClosed
	}
	opening, err := models.LoadOpeningSellerMessages(ctx, rt.DB, ticket.OrgID(), ticket.ContactID(), lower, ticket.OpenedOn(), sellerOpenerMessageCap)
	if err != nil {
		return err
	}
	if len(opening) == sellerOpenerMessageCap {
		sellerHandoverLog(ticket).WithField("pre_open_count", len(opening)).Error("seller opener read hit cap")
	}
	msgs = append(opening, msgs...)
	sort.Slice(msgs, func(i, j int) bool { return msgs[i].ID < msgs[j].ID })

	byChannel := map[models.ChannelID][]*models.AttendanceMessage{}
	sellerChannels := map[models.ChannelID]bool{}
	for _, msg := range msgs {
		byChannel[msg.ChannelID] = append(byChannel[msg.ChannelID], msg)
		if msg.Origin() == models.SellerAttendanceOrigin {
			sellerChannels[msg.ChannelID] = true
		}
	}
	if len(sellerChannels) == 0 {
		sellerHandoverLog(ticket).Error("seller attendance closed with no seller lines")
		return nil
	}
	urn := whatsappContactURN(contact.URNs())
	if urn == "" {
		sellerHandoverLog(ticket).Error("seller attendance has no urn for handover")
		return nil
	}
	for channelID := range sellerChannels {
		text := sellerTranscript(byChannel[channelID])
		if err := models.UpsertPendingHistoryHandover(ctx, rt.DB, ticket.OrgID(), channelID, ticket.ContactID(), urn, text, closed); err != nil {
			return err
		}
		openerID, openerAt, openerInHistory := openingSellerInHistory(opening, ticket.OpenedOn(), text)
		sellerHandoverLog(ticket).WithFields(logrus.Fields{
			"channel_id":        channelID,
			"pre_open_count":    len(opening),
			"opener_in_history": openerInHistory,
			"opener_msg_id":     openerID,
			"opener_created_on": openerAt,
			"opened_on":         ticket.OpenedOn(),
			"first_line_role":   historyLineRole(text),
			"history_lines":     historyLineCount(text),
		}).Info("recorded seller handover")
	}
	return nil
}

func sellerHandoverLog(ticket *models.Ticket) *logrus.Entry {
	return logrus.WithFields(logrus.Fields{
		"org_id":      ticket.OrgID(),
		"contact_id":  ticket.ContactID(),
		"ticket_uuid": ticket.UUID(),
		"task_type":   TicketClosedEventType,
	})
}

// openingSellerInHistory reports the oldest seller echo stored before the ticket opened,
// and whether that echo's line is in the transcript written for the agent.
func openingSellerInHistory(opening []*models.AttendanceMessage, openedOn time.Time, transcript string) (flows.MsgID, time.Time, bool) {
	var opener *models.AttendanceMessage
	for _, msg := range opening {
		if !msg.CreatedOn.Before(openedOn) || msg.HandoverRole() != "seller" {
			continue
		}
		if opener == nil || msg.ID < opener.ID {
			opener = msg
		}
	}
	if opener == nil {
		return 0, time.Time{}, false
	}
	line := "[seller] " + handoverBody(opener)
	return opener.ID, opener.CreatedOn, strings.Contains(transcript, line)
}

func historyLineRole(transcript string) string {
	switch {
	case strings.HasPrefix(transcript, "[seller]"):
		return "seller"
	case strings.HasPrefix(transcript, "[shopper]"):
		return "shopper"
	case strings.HasPrefix(transcript, "[agent]"):
		return "agent"
	default:
		return ""
	}
}

func historyLineCount(transcript string) int {
	if transcript == "" {
		return 0
	}
	return strings.Count(transcript, "\n") + 1
}

func sellerTranscript(msgs []*models.AttendanceMessage) string {
	lines := make([]string, 0, len(msgs))
	for _, msg := range msgs {
		role := msg.HandoverRole()
		if role == "" {
			continue
		}
		lines = append(lines, "["+role+"] "+handoverBody(msg))
	}
	return models.RecentHandoverText(lines, sellerHandoverMaxRunes)
}

func handoverBody(msg *models.AttendanceMessage) string {
	parts := make([]string, 0, 1+len(msg.Attachments))
	if strings.TrimSpace(msg.Text) != "" {
		parts = append(parts, strings.TrimSpace(msg.Text))
	}
	for _, att := range msg.AttachmentList() {
		if ct := att.ContentType(); ct != "" {
			parts = append(parts, ct)
		}
	}
	return strings.Join(parts, " ")
}

func whatsappContactURN(list []urns.URN) string {
	for _, urn := range list {
		if strings.HasPrefix(urn.String(), "whatsapp:") {
			return urn.String()
		}
	}
	if len(list) > 0 {
		return list[0].String()
	}
	return ""
}

func liveDeskTarget(oa *models.OrgAssets) (*models.Ticketer, *models.Topic) {
	rawTicketers, err := oa.Ticketers()
	if err != nil {
		return nil, nil
	}
	var ticketer *models.Ticketer
	for _, item := range rawTicketers {
		candidate, ok := item.(*models.Ticketer)
		if !ok || candidate.Type() != "wenichats" || candidate.Config("sector_uuid") == "" {
			continue
		}
		ticketer = candidate
		break
	}
	if ticketer == nil {
		return nil, nil
	}
	rawTopics, err := oa.Topics()
	if err != nil {
		return nil, nil
	}
	for _, item := range rawTopics {
		topic, ok := item.(*models.Topic)
		if !ok || !topic.IsDefault() {
			continue
		}
		if topic.QueueUUID() == "" {
			return nil, nil
		}
		return ticketer, topic
	}
	return nil, nil
}

func sellerDesk(ctx context.Context, rt *runtime.Runtime, ticketer *models.Ticketer) (models.SellerRoomService, error) {
	svc, err := ticketer.AsService(rt.Config, flows.NewTicketer(ticketer), ctx, rt.DB)
	if err != nil {
		return nil, err
	}
	desk, ok := svc.(models.SellerRoomService)
	if !ok {
		return nil, errors.Errorf("ticketer %d cannot record a seller echo", ticketer.ID())
	}
	return desk, nil
}

func sellerLog(event *SellerMsgEvent, queuedOn time.Time, ticketUUID string) *logrus.Entry {
	fields := logrus.Fields{
		"org_id":     event.OrgID,
		"contact_id": event.ContactID,
		"channel_id": event.ChannelID,
		"msg_id":     event.MsgID,
		"task_type":  SellerMsgEventType,
	}
	if ticketUUID != "" {
		fields["ticket_uuid"] = ticketUUID
	}
	if !queuedOn.IsZero() {
		fields["elapsed_ms"] = time.Since(queuedOn).Milliseconds()
	}
	return logrus.WithFields(fields)
}

func sellerTicketUUID(channelID models.ChannelID, contactID models.ContactID, occurred time.Time) flows.TicketUUID {
	occurred = occurred.UTC().Truncate(time.Microsecond)
	mac := sha1.New()
	_, _ = mac.Write(sellerTicketNS[:])
	_, _ = io.WriteString(mac, fmt.Sprintf("%d:%d:%s", int64(null.Int(channelID)), int64(null.Int(contactID)), occurred.Format(time.RFC3339Nano)))
	sum := mac.Sum(nil)[:16]
	sum[6] = (sum[6] & 0x0f) | 0x50
	sum[8] = (sum[8] & 0x3f) | 0x80
	return flows.TicketUUID(fmt.Sprintf("%x-%x-%x-%x-%x", sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16]))
}

func metadataRaw(msg *models.AttendanceMessage) json.RawMessage {
	if len(msg.Metadata.Map()) == 0 {
		return nil
	}
	raw, err := msg.Metadata.MarshalJSON()
	if err != nil {
		return nil
	}
	return raw
}
