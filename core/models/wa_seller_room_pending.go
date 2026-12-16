package models

import (
	"context"
	"database/sql"
	"time"

	"github.com/nyaruka/null"
	"github.com/pkg/errors"
)

// SellerRoomPending is one unresolved Live Desk open for a channel and contact.
// Message text stays on msgs_msg. occurred_on is the earliest failed attempt.
type SellerRoomPending struct {
	ID         int64       `db:"id"`
	OrgID      OrgID       `db:"org_id"`
	ChannelID  ChannelID   `db:"channel_id"`
	ContactID  ContactID   `db:"contact_id"`
	TicketerID TicketerID  `db:"ticketer_id"`
	RoomUUID   null.String `db:"room_uuid"`
	OccurredOn time.Time   `db:"occurred_on"`
}

const lookupUnresolvedSellerRoomSQL = `
SELECT id, org_id, channel_id, contact_id, ticketer_id, room_uuid, occurred_on
FROM wa_seller_room_pending
WHERE channel_id = $1 AND contact_id = $2 AND resolved_on IS NULL
`

// LookupUnresolvedSellerRoom returns the unresolved gap row, or nil when the contact is not waiting on Live Desk.
func LookupUnresolvedSellerRoom(ctx context.Context, db Queryer, channelID ChannelID, contactID ContactID) (*SellerRoomPending, error) {
	row := &SellerRoomPending{}
	err := db.GetContext(ctx, row, lookupUnresolvedSellerRoomSQL, channelID, contactID)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, errors.Wrap(err, "error looking up pending seller room")
	}
	return row, nil
}

// HasUnresolvedSellerRoom reports whether handleBrainRouting must skip this contact.
func HasUnresolvedSellerRoom(ctx context.Context, db Queryer, channelID ChannelID, contactID ContactID) (bool, error) {
	var waiting bool
	err := db.GetContext(ctx, &waiting, `
		SELECT EXISTS(
			SELECT 1 FROM wa_seller_room_pending
			WHERE channel_id = $1 AND contact_id = $2 AND resolved_on IS NULL
		)`, channelID, contactID)
	if err != nil {
		return false, errors.Wrap(err, "error checking pending seller room")
	}
	return waiting, nil
}

const listUnresolvedSellerRoomsSQL = `
SELECT id, org_id, channel_id, contact_id, ticketer_id, room_uuid, occurred_on
FROM wa_seller_room_pending
WHERE resolved_on IS NULL
ORDER BY id ASC
`

// ListUnresolvedSellerRooms returns every gap the cron still has to finish.
func ListUnresolvedSellerRooms(ctx context.Context, db Queryer) ([]*SellerRoomPending, error) {
	rows, err := db.QueryxContext(ctx, listUnresolvedSellerRoomsSQL)
	if err != nil {
		return nil, errors.Wrap(err, "error listing pending seller rooms")
	}
	defer rows.Close()

	pending := make([]*SellerRoomPending, 0)
	for rows.Next() {
		row := &SellerRoomPending{}
		if err := rows.StructScan(row); err != nil {
			return nil, errors.Wrap(err, "error scanning pending seller room")
		}
		pending = append(pending, row)
	}
	if err := rows.Err(); err != nil {
		return nil, errors.Wrap(err, "error iterating pending seller rooms")
	}
	return pending, nil
}

const upsertSellerRoomSQL = `
INSERT INTO wa_seller_room_pending(org_id, channel_id, contact_id, ticketer_id, room_uuid, occurred_on, created_on)
VALUES($1, $2, $3, $4, $5, $6, NOW())
ON CONFLICT (channel_id, contact_id) WHERE resolved_on IS NULL
DO UPDATE SET
  occurred_on = LEAST(wa_seller_room_pending.occurred_on, EXCLUDED.occurred_on),
  room_uuid = COALESCE(wa_seller_room_pending.room_uuid, EXCLUDED.room_uuid),
  ticketer_id = EXCLUDED.ticketer_id
RETURNING id, org_id, channel_id, contact_id, ticketer_id, room_uuid, occurred_on
`

// UpsertSellerRoom keeps one unresolved row. An empty roomUUID does not clear a room already stored.
// occurredOn is kept at the earliest instant so the gap window does not move forward.
func UpsertSellerRoom(ctx context.Context, db Queryer, orgID OrgID, channelID ChannelID, contactID ContactID, ticketerID TicketerID, roomUUID string, occurredOn time.Time) (*SellerRoomPending, error) {
	var room null.String
	if roomUUID != "" {
		room = null.String(roomUUID)
	}
	row := &SellerRoomPending{}
	err := db.GetContext(ctx, row, upsertSellerRoomSQL, orgID, channelID, contactID, ticketerID, room, occurredOn)
	if err != nil {
		return nil, errors.Wrap(err, "error upserting pending seller room")
	}
	return row, nil
}

// ResolveSellerRoom marks the gap finished. The brain skip ends when no unresolved row remains.
func ResolveSellerRoom(ctx context.Context, db Queryer, id int64) error {
	err := Exec(ctx, "resolve seller room", db, `
		UPDATE wa_seller_room_pending SET resolved_on = NOW() WHERE id = $1 AND resolved_on IS NULL
	`, id)
	if err != nil {
		return errors.Wrap(err, "error resolving pending seller room")
	}
	return nil
}
