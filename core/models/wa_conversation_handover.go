package models

import (
	"context"
	"database/sql"
	"time"
	"unicode/utf8"

	"github.com/lib/pq"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/utils"
	"github.com/nyaruka/null"
	"github.com/pkg/errors"
)

// WAConversationHandover is a pending WhatsApp Conversation Orchestration handover
// waiting to be attached to the next inbound that reaches the brain router.
type WAConversationHandover struct {
	ID          int64  `db:"id"`
	ContextText string `db:"context_text"`
}

const lookupPendingWAConversationHandoverSQL = `
SELECT id, context_text
FROM wa_conversation_handover
WHERE channel_id = $1 AND contact_id = $2 AND consumed_on IS NULL
`

// LookupPendingWAConversationHandover returns the unconsumed handover for the
// channel+contact pair, or nil if none exists.
func LookupPendingWAConversationHandover(ctx context.Context, db Queryer, channelID ChannelID, contactID ContactID) (*WAConversationHandover, error) {
	h := &WAConversationHandover{}
	err := db.GetContext(ctx, h, lookupPendingWAConversationHandoverSQL, channelID, contactID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrapf(err, "error looking up pending wa conversation handover")
	}
	return h, nil
}

const consumePendingWAConversationHandoverSQL = `
UPDATE wa_conversation_handover
SET consumed_on = NOW(), consumed_msg_id = $1
WHERE id = $2 AND consumed_on IS NULL
`

// ConsumePendingWAConversationHandover marks the handover consumed by msgID.
// Returns false when another worker already consumed the row.
func ConsumePendingWAConversationHandover(ctx context.Context, db Queryer, id int64, msgID flows.MsgID) (bool, error) {
	res, err := db.ExecContext(ctx, consumePendingWAConversationHandoverSQL, msgID, id)
	if err != nil {
		return false, errors.Wrapf(err, "error consuming pending wa conversation handover")
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, errors.Wrapf(err, "error reading rows affected for wa conversation handover consume")
	}
	return n > 0, nil
}

const upsertPendingHandoverSQL = `
INSERT INTO wa_conversation_handover(
	org_id, channel_id, contact_id, contact_urn, context_type, context_text, occurred_on, created_on
) VALUES ($1, $2, $3, $4, 'history', $5, $6, NOW())
ON CONFLICT (channel_id, contact_id) WHERE consumed_on IS NULL
DO UPDATE SET
	context_type = 'history',
	context_text = EXCLUDED.context_text,
	occurred_on = EXCLUDED.occurred_on
`

// UpsertPendingHistoryHandover inserts the one pending history row, or updates it in place.
// consumed_on is left null so the next shopper message is what consumes it.
func UpsertPendingHistoryHandover(ctx context.Context, db Queryer, orgID OrgID, channelID ChannelID, contactID ContactID, contactURN, contextText string, occurredOn time.Time) error {
	err := Exec(ctx, "upsert wa conversation handover", db, upsertPendingHandoverSQL, orgID, channelID, contactID, contactURN, contextText, occurredOn)
	if err != nil {
		return errors.Wrap(err, "error writing pending wa conversation handover")
	}
	return nil
}

// AttendanceMessage is one msgs_msg row in an attendance transcript or a gap replay.
type AttendanceMessage struct {
	ID          flows.MsgID    `db:"id"`
	UUID        flows.MsgUUID  `db:"uuid"`
	Text        string         `db:"text"`
	Direction   MsgDirection   `db:"direction"`
	Status      MsgStatus      `db:"status"`
	Visibility  MsgVisibility  `db:"visibility"`
	Attachments pq.StringArray `db:"attachments"`
	Metadata    null.Map       `db:"metadata"`
	ExternalID  null.String    `db:"external_id"`
	CreatedOn   time.Time      `db:"created_on"`
	SentOn      *time.Time     `db:"sent_on"`
	ChannelID   ChannelID      `db:"channel_id"`
}

// EchoTime is the seller echo instant. Courier stores that on sent_on; created_on is the fallback.
func (m *AttendanceMessage) EchoTime() time.Time {
	if m.SentOn != nil && !m.SentOn.IsZero() {
		return *m.SentOn
	}
	return m.CreatedOn
}

// Origin returns the metadata origin, or empty when the row has none.
func (m *AttendanceMessage) Origin() string {
	if m == nil || m.Metadata.Map() == nil {
		return ""
	}
	origin, _ := m.Metadata.Map()["origin"].(string)
	return origin
}

// AttachmentList converts the stored attachment strings.
func (m *AttendanceMessage) AttachmentList() []utils.Attachment {
	out := make([]utils.Attachment, len(m.Attachments))
	for i := range m.Attachments {
		out[i] = utils.Attachment(m.Attachments[i])
	}
	return out
}

// HandoverRole is the transcript label for this row. Empty means the row is not part of the transcript.
func (m *AttendanceMessage) HandoverRole() string {
	if m.Visibility != VisibilityVisible || m.Status == MsgStatusFailed {
		return ""
	}
	switch m.Direction {
	case DirectionIn:
		return "shopper"
	case DirectionOut:
		if m.Origin() == SellerAttendanceOrigin {
			return "seller"
		}
		return "agent"
	default:
		return ""
	}
}

const selectAttendanceMessagesSQL = `
SELECT id, uuid, text, direction, status, visibility, attachments, metadata, external_id, created_on, sent_on, channel_id
FROM msgs_msg
WHERE contact_id = $1
  AND created_on >= $2
  AND created_on <= $3
  AND status != 'F'
ORDER BY id ASC
`

// LoadAttendanceMessages loads visible-candidate messages for a contact in [from, to], oldest first.
func LoadAttendanceMessages(ctx context.Context, db Queryer, contactID ContactID, from, to time.Time) ([]*AttendanceMessage, error) {
	rows, err := db.QueryxContext(ctx, selectAttendanceMessagesSQL, contactID, from, to)
	if err != nil {
		return nil, errors.Wrap(err, "error querying attendance messages")
	}
	defer rows.Close()

	msgs := make([]*AttendanceMessage, 0)
	for rows.Next() {
		msg := &AttendanceMessage{}
		if err := rows.StructScan(msg); err != nil {
			return nil, errors.Wrap(err, "error scanning attendance message")
		}
		msgs = append(msgs, msg)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "error iterating attendance messages")
	}
	return msgs, nil
}

const selectOpeningSellerMessagesSQL = `
SELECT id, uuid, text, direction, status, visibility, attachments, metadata, external_id, created_on, sent_on, channel_id
FROM msgs_msg
WHERE org_id = $1
  AND contact_id = $2
  AND created_on > $3
  AND created_on < $4
  AND status != 'F'
  AND direction = $5
  AND COALESCE(metadata::jsonb, '{}'::jsonb)->>'origin' = $6
ORDER BY id DESC
LIMIT $7
`

// LoadOpeningSellerMessages loads seller echoes inserted before the ticket opened, newest first.
// The caller merges them with the inclusive attendance window. The limit keeps the read bounded.
func LoadOpeningSellerMessages(ctx context.Context, db Queryer, orgID OrgID, contactID ContactID, after, before time.Time, limit int) ([]*AttendanceMessage, error) {
	rows, err := db.QueryxContext(ctx, selectOpeningSellerMessagesSQL, orgID, contactID, after, before, string(DirectionOut), SellerAttendanceOrigin, limit)
	if err != nil {
		return nil, errors.Wrap(err, "error querying opening seller messages")
	}
	defer rows.Close()

	msgs := make([]*AttendanceMessage, 0)
	for rows.Next() {
		msg := &AttendanceMessage{}
		if err := rows.StructScan(msg); err != nil {
			return nil, errors.Wrap(err, "error scanning opening seller message")
		}
		msgs = append(msgs, msg)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "error iterating opening seller messages")
	}
	return msgs, nil
}

// RecentHandoverText keeps the newest whole lines that fit in maxRunes.
// A single line longer than the cap keeps its newest runes.
func RecentHandoverText(lines []string, maxRunes int) string {
	if maxRunes <= 0 || len(lines) == 0 {
		return ""
	}
	kept := make([]string, 0, len(lines))
	total := 0
	for i := len(lines) - 1; i >= 0; i-- {
		line := lines[i]
		n := utf8.RuneCountInString(line)
		sep := 0
		if len(kept) > 0 {
			sep = 1
		}
		if total+sep+n > maxRunes {
			if len(kept) == 0 {
				runes := []rune(line)
				if len(runes) > maxRunes {
					line = string(runes[len(runes)-maxRunes:])
				}
				return line
			}
			break
		}
		kept = append(kept, line)
		total += sep + n
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	out := ""
	for i, line := range kept {
		if i > 0 {
			out += "\n"
		}
		out += line
	}
	return out
}
