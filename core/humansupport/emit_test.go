package humansupport_test

import (
	"testing"
	"time"

	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFormatOccurredAt(t *testing.T) {
	// UTC and exactly 3 fraction digits: rounded to microseconds, then truncated to milliseconds
	at := time.Date(2026, 11, 3, 14, 34, 5, 120_456_789, time.FixedZone("BRT", -3*3600))
	assert.Equal(t, "2026-11-03T17:34:05.120Z", humansupport.FormatOccurredAt(at))
	assert.Equal(t, "2026-11-03T17:34:05.000Z", humansupport.FormatOccurredAt(time.Date(2026, 11, 3, 17, 34, 5, 0, time.UTC)))
	assert.Equal(t, "2026-11-03T17:34:05.999Z", humansupport.FormatOccurredAt(time.Date(2026, 11, 3, 17, 34, 5, 999_400_000, time.UTC)))
	assert.Equal(t, "2026-11-03T17:34:06.000Z", humansupport.FormatOccurredAt(time.Date(2026, 11, 3, 17, 34, 5, 999_999_600, time.UTC)))
}

func TestEmitStartedAndEnded(t *testing.T) {
	env := newTestEnv(t)

	// the ticket that was just opened has the opened_on the database gave it
	require.False(t, env.ticket.OpenedOn().IsZero())

	require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, env.ticket))

	env.closeTicket(t)
	require.NoError(t, humansupport.EmitEnded(env.ctx, env.rt, env.oa, env.ticket))

	acts := actions(t)
	require.Len(t, acts, 2)

	var started, ended map[string]interface{}
	for _, a := range acts {
		he := metadataOf(a)["human_support_event"].(map[string]interface{})
		if he["event"] == "started" {
			started = he
		} else {
			ended = he
		}
	}
	require.NotNil(t, started)
	require.NotNil(t, ended)

	// US1 scenario 5: distinct ids for the two events, deterministic per ticket
	ticketUUID := string(env.ticket.UUID())
	assert.Equal(t, humansupport.EventID(ticketUUID, "started"), started["event_id"])
	assert.Equal(t, humansupport.EventID(ticketUUID, "ended"), ended["event_id"])
	assert.NotEqual(t, started["event_id"], ended["event_id"])

	// the times are the ones of the ticket
	assert.Equal(t, humansupport.FormatOccurredAt(env.ticket.OpenedOn()), started["occurred_at"])
	assert.Equal(t, humansupport.FormatOccurredAt(*env.ticket.ClosedOn()), ended["occurred_at"])

	// the action is addressed to the WWC channel and URN of the contact, and is not a message
	for _, a := range acts {
		assert.Equal(t, string(env.shopper.Channel.UUID), a["channel_uuid"])
		assert.Equal(t, string(env.shopper.URN), a["urn"])
		assert.EqualValues(t, env.shopper.Contact.ID, a["contact_id"])
		assert.Equal(t, "", a["text"])
		assert.Equal(t, "O", a["direction"])
		assert.Equal(t, "Q", a["status"])
		assert.Equal(t, false, a["high_priority"])
	}

	// nothing was saved as a message
	testsuite.AssertQuery(t, env.db, `SELECT count(*) FROM msgs_msg`).Returns(0)
}

func TestEmitIsIdempotentByEventID(t *testing.T) {
	env := newTestEnv(t)

	// the same transition processed twice carries the same event_id (the socket collapses it into one milestone)
	require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, env.ticket))
	require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, env.ticket))

	acts := actions(t)
	require.Len(t, acts, 2)
	first := metadataOf(acts[0])["human_support_event"].(map[string]interface{})
	second := metadataOf(acts[1])["human_support_event"].(map[string]interface{})
	assert.Equal(t, first, second)
}

func TestEmitOutOfScope(t *testing.T) {
	env := newTestEnv(t)

	// ticket of another ticketer
	other := testdata.InsertOpenTicket(env.db, testdata.Org1, env.shopper.Contact, testdata.Zendesk, testdata.DefaultTopic, "Other", "", nil).Load(env.db)
	require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, other))

	// wenichats ticket of a contact without a WWC URN
	cathy := testdata.InsertOpenTicket(env.db, testdata.Org1, testdata.Cathy, testdata.Wenichats, testdata.DefaultTopic, "Cathy", "", nil).Load(env.db)
	require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, cathy))

	// wenichats ticket whose recorded URN is on a channel that is not WWC
	wrong := testdata.InsertOpenTicket(env.db, testdata.Org1, testdata.Bob, testdata.Wenichats, testdata.DefaultTopic, "Bob", "", nil)
	env.db.MustExec(`UPDATE tickets_ticket SET config = $2 WHERE id = $1`, wrong.ID, `{"human-support-urn": "tel:+16055742222?id=10001&channel=`+string(testdata.TwilioChannel.UUID)+`"}`)
	require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, wrong.Load(env.db)))

	// the contact is blocked
	env.db.MustExec(`UPDATE contacts_contact SET status = 'B' WHERE id = $1`, env.shopper.Contact.ID)
	require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, env.ticket))
	env.db.MustExec(`UPDATE contacts_contact SET status = 'A' WHERE id = $1`, env.shopper.Contact.ID)

	// the org is suspended
	env.db.MustExec(`UPDATE orgs_org SET is_suspended = TRUE WHERE id = $1`, testdata.Org1.ID)
	defer env.db.MustExec(`UPDATE orgs_org SET is_suspended = FALSE WHERE id = $1`, testdata.Org1.ID)
	env.refresh(t)
	require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, env.ticket))

	assert.Empty(t, actions(t))
	assert.Empty(t, testsuite.CourierQueuedMsgs(t))
}

func TestResolveTarget(t *testing.T) {
	env := newTestEnv(t)

	target, err := humansupport.ResolveTarget(env.ctx, env.rt, env.oa, env.ticket)
	require.NoError(t, err)
	require.NotNil(t, target)
	assert.Equal(t, env.shopper.URN, target.URN)
	assert.Equal(t, env.shopper.Channel.UUID, target.Channel.UUID())
	assert.Equal(t, env.shopper.Contact.ID, target.ContactID)
	assert.Equal(t, string(env.oa.Org().ProjectUUID()), target.ProjectUUID)

	// a ticket opened before the URN was recorded uses the only WWC URN of the contact
	env.db.MustExec(`UPDATE tickets_ticket SET config = '{}' WHERE id = $1`, env.ticket.ID())
	old := testdata.Ticket{ID: env.ticket.ID(), UUID: env.ticket.UUID()}
	target, err = humansupport.ResolveTarget(env.ctx, env.rt, env.oa, old.Load(env.db))
	require.NoError(t, err)
	require.NotNil(t, target)
	assert.Equal(t, env.shopper.Channel.UUID, target.Channel.UUID())
	assert.Equal(t, models.URNID(env.shopper.URNID), models.GetURNID(target.URN))

	// ...but not when the contact has two WWC URNs: there is no way to know which one
	second := testdata.InsertContactURNOnChannel(env.db, testdata.Org1, env.shopper.Contact, urns.URN("ext:second"), 500, env.shopper.Channel)
	require.NotZero(t, second)
	target, err = humansupport.ResolveTarget(env.ctx, env.rt, env.oa, old.Load(env.db))
	require.NoError(t, err)
	assert.Nil(t, target)
}

func TestEmitDelivered(t *testing.T) {
	env := newTestEnv(t)
	ch := env.oa.ChannelByUUID(env.shopper.Channel.UUID)

	// the URN and channel of the message itself are used
	urn := urns.URN("ext:" + string(env.shopper.Channel.UUID)[:8])
	require.NoError(t, humansupport.EmitDelivered(env.ctx, env.rt, env.oa, ch, env.shopper.Contact.ID, urn, env.shopper.URNID, "msg_1793195220123_k3j9x2"))

	acts := actions(t)
	require.Len(t, acts, 1)
	assert.Equal(t, string(env.shopper.Channel.UUID), acts[0]["channel_uuid"])
	ms := metadataOf(acts[0])["message_status"].(map[string]interface{})
	assert.Equal(t, "delivered", ms["status"])
	assert.Equal(t, []interface{}{"msg_1793195220123_k3j9x2"}, ms["ids"])
	assert.Equal(t, "message_status", metadataOf(acts[0])["action_type"])

	// ids with a bad format are not emitted
	require.NoError(t, humansupport.EmitDelivered(env.ctx, env.rt, env.oa, ch, env.shopper.Contact.ID, urn, env.shopper.URNID, "a b"))
	require.NoError(t, humansupport.EmitDelivered(env.ctx, env.rt, env.oa, ch, env.shopper.Contact.ID, urn, env.shopper.URNID, ""))
	assert.Len(t, actions(t), 1)
}

func TestEmitReadAndTyping(t *testing.T) {
	env := newTestEnv(t)

	require.NoError(t, humansupport.EmitRead(env.ctx, env.rt, env.oa, env.ticket, []string{"msg_1", "msg_2"}))
	require.NoError(t, humansupport.EmitTypingStart(env.ctx, env.rt, env.oa, env.ticket, &humansupport.RoomCallbackUser{FirstName: "Julia", Email: "julia@loja.com.br"}))

	acts := actions(t)
	require.Len(t, acts, 2)
	for _, a := range acts {
		md := metadataOf(a)
		switch md["action_type"] {
		case "message_status":
			ms := md["message_status"].(map[string]interface{})
			assert.Equal(t, "read", ms["status"])
			assert.Equal(t, []interface{}{"msg_1", "msg_2"}, ms["ids"])
			assert.NotContains(t, ms, "read_at")
		case "typing_indicator":
			author := md["author"].(map[string]interface{})
			assert.Equal(t, "human_agent", author["type"])
			assert.Equal(t, "Julia", author["name"])
			assert.Regexp(t, `^ha_[0-9a-f]{32}$`, author["id"])
		default:
			t.Fatalf("unexpected action %v", md["action_type"])
		}
	}

	// no ids: nothing to queue
	require.NoError(t, humansupport.EmitRead(env.ctx, env.rt, env.oa, env.ticket, nil))
	assert.Len(t, actions(t), 2)
}

func TestEmitFailsReturnedForRead(t *testing.T) {
	env := newTestEnv(t)
	env.brokenQueue(t)

	// a read status reports the failure to the caller (so chats-engine delivers it again)
	err := humansupport.EmitRead(env.ctx, env.rt, env.oa, env.ticket, []string{"msg_1"})
	assert.Error(t, err)

	// typing too reports it, for the caller to log; there is no retry and no pending record
	err = humansupport.EmitTypingStart(env.ctx, env.rt, env.oa, env.ticket, &humansupport.RoomCallbackUser{FirstName: "Julia", Email: "j@x.com"})
	assert.Error(t, err)
}
