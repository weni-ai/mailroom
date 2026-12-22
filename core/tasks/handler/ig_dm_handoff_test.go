package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/core/queue"
	"github.com/nyaruka/mailroom/core/tasks/handler"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"
	"github.com/nyaruka/null"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIGDMHandoffOpensTicketWithoutBrainOrFlow(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertIGContact(t, db, "IG Open")
	enableLiveDesk(t, db)
	prepareBrain(t, db)
	desk, routerHits := stubLiveDesk(t, rt, http.StatusOK, true)
	defer desk.Close()

	msg := insertIGHandoffMsg(t, db, channel, contact, "loved the story", "mid-1", []string{"image/jpeg:https://example.com/story.jpg"}, `{"ig_dm_handoff":true,"ig_dm_trigger":"story_reply","reply_to.story.url":"https://example.com/s","extra_unknown":"keep"}`)
	event := igHandoffEvent(contact, channel, urn, urnID, msg, "loved the story", "mid-1", "story_reply", false)
	queueIGHandoff(t, rc, event)

	follow := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "hello after handoff", models.MsgStatusPending)
	queueShopper(t, rc, contact, channel, urn, urnID, follow, "hello after handoff")

	popped, err := queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err)
	require.NotNil(t, popped)
	require.NoError(t, handler.HandleEvent(ctx, rt, popped))

	assert.Equal(t, 0, routerHits())
	assert.Equal(t, 1, desk.rooms)
	require.GreaterOrEqual(t, len(desk.msgs), 1)
	assert.Equal(t, "incoming", desk.msgs[0]["direction"])
	assert.Equal(t, "loved the story", desk.msgs[0]["text"])
	assert.Equal(t, "mid-1", desk.msgs[0]["external_id"])
	meta, _ := desk.msgs[0]["metadata"].(map[string]interface{})
	require.NotNil(t, meta)
	assert.Equal(t, "story_reply", meta["ig_dm_trigger"])
	assert.Equal(t, true, meta["ig_dm_handoff"])
	atts, _ := desk.msgs[0]["attachments"].([]interface{})
	require.Len(t, atts, 1)

	var status, msgType string
	require.NoError(t, db.Get(&status, `SELECT status FROM msgs_msg WHERE id = $1`, msg.ID()))
	require.NoError(t, db.Get(&msgType, `SELECT msg_type FROM msgs_msg WHERE id = $1`, msg.ID()))
	assert.Equal(t, "H", status)
	assert.Equal(t, "I", msgType)
	assertOpenIGTicket(t, db, contact, 1)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg WHERE contact_id = $1 AND direction = 'O'`, contact.ID).Returns(0)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM flows_flowsession WHERE contact_id = $1`, contact.ID).Returns(0)

	var followStatus string
	require.NoError(t, db.Get(&followStatus, `SELECT status FROM msgs_msg WHERE id = $1`, follow.ID()))
	assert.Equal(t, "H", followStatus)
}

func TestIGDMHandoffNewContactOpensTicket(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertIGContact(t, db, "IG New")
	enableLiveDesk(t, db)
	desk, routerHits := stubLiveDesk(t, rt, http.StatusOK, true)
	defer desk.Close()

	msg := insertIGHandoffMsg(t, db, channel, contact, "first touch", "mid-new", nil, `{"ig_dm_handoff":true,"ig_dm_trigger":"story_mention"}`)
	event := igHandoffEvent(contact, channel, urn, urnID, msg, "first touch", "mid-new", "story_mention", true)
	handleIGHandoff(t, ctx, rt, rc, event)

	assert.Equal(t, 0, routerHits())
	assert.Equal(t, 1, desk.rooms)
	assertOpenIGTicket(t, db, contact, 1)
}

func TestIGDMHandoffEmptyTextStillForwards(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertIGContact(t, db, "IG Heart")
	enableLiveDesk(t, db)
	desk, _ := stubLiveDesk(t, rt, http.StatusOK, true)
	defer desk.Close()

	msg := insertIGHandoffMsg(t, db, channel, contact, "", "", nil, `{"ig_dm_handoff":true,"ig_dm_trigger":"like_heart"}`)
	handleIGHandoff(t, ctx, rt, rc, igHandoffEvent(contact, channel, urn, urnID, msg, "", "", "like_heart", false))

	require.Len(t, desk.msgs, 1)
	assert.Equal(t, "incoming", desk.msgs[0]["direction"])
	text, _ := desk.msgs[0]["text"].(string)
	assert.Equal(t, "", text)
	meta, _ := desk.msgs[0]["metadata"].(map[string]interface{})
	require.NotNil(t, meta)
	assert.Equal(t, "like_heart", meta["ig_dm_trigger"])
	assertOpenIGTicket(t, db, contact, 1)
}

func TestIGDMHandoffOpenTicketForwardsWithoutNewTicket(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertIGContact(t, db, "IG Existing")
	enableLiveDesk(t, db)
	testdata.InsertOpenTicket(db, testdata.Org1, contact, testdata.Wenichats, testdata.DefaultTopic, "", "room-existing", nil)
	desk, routerHits := stubLiveDesk(t, rt, http.StatusOK, true)
	defer desk.Close()

	msg := insertIGHandoffMsg(t, db, channel, contact, "already open", "mid-open", nil, `{"ig_dm_handoff":true,"ig_dm_trigger":"postback","title":"Buy","payload":"BUY"}`)
	handleIGHandoff(t, ctx, rt, rc, igHandoffEvent(contact, channel, urn, urnID, msg, "already open", "mid-open", "postback", false))

	assert.Equal(t, 0, routerHits())
	assert.Equal(t, 0, desk.rooms)
	require.Len(t, desk.msgs, 1)
	assert.Equal(t, "already open", desk.msgs[0]["text"])
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM tickets_ticket WHERE contact_id = $1 AND status = 'O'`, contact.ID).Returns(1)
}

func TestIGDMHandoffSameMsgUUIDDoesNotOpenSecondTicket(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertIGContact(t, db, "IG Redeliver")
	enableLiveDesk(t, db)
	desk, _ := stubLiveDesk(t, rt, http.StatusOK, true)
	defer desk.Close()

	msg := insertIGHandoffMsg(t, db, channel, contact, "once", "mid-once", nil, `{"ig_dm_handoff":true,"ig_dm_trigger":"story_reply"}`)
	event := igHandoffEvent(contact, channel, urn, urnID, msg, "once", "mid-once", "story_reply", false)
	handleIGHandoff(t, ctx, rt, rc, event)
	handleIGHandoff(t, ctx, rt, rc, event)

	assert.Equal(t, 1, desk.rooms)
	assert.Len(t, desk.msgs, 1)
	assertOpenIGTicket(t, db, contact, 1)
}

func TestIGDMHandoffSecondDoesNotOpenAnotherTicket(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertIGContact(t, db, "IG Second")
	enableLiveDesk(t, db)
	desk, _ := stubLiveDesk(t, rt, http.StatusOK, true)
	defer desk.Close()

	first := insertIGHandoffMsg(t, db, channel, contact, "one", "mid-a", nil, `{"ig_dm_handoff":true,"ig_dm_trigger":"story_reply"}`)
	second := insertIGHandoffMsg(t, db, channel, contact, "two", "mid-b", nil, `{"ig_dm_handoff":true,"ig_dm_trigger":"story_mention"}`)
	handleIGHandoff(t, ctx, rt, rc, igHandoffEvent(contact, channel, urn, urnID, first, "one", "mid-a", "story_reply", false))
	handleIGHandoff(t, ctx, rt, rc, igHandoffEvent(contact, channel, urn, urnID, second, "two", "mid-b", "story_mention", false))

	assert.Equal(t, 1, desk.rooms)
	assert.Len(t, desk.msgs, 2)
	assertOpenIGTicket(t, db, contact, 1)
}

func TestIGDMHandoffEmptyExternalIDStillIdempotent(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertIGContact(t, db, "IG Optin")
	enableLiveDesk(t, db)
	desk, _ := stubLiveDesk(t, rt, http.StatusOK, true)
	defer desk.Close()

	msg := insertIGHandoffMsg(t, db, channel, contact, "", "", nil, `{"ig_dm_handoff":true,"ig_dm_trigger":"optin","referrer_id":"abc"}`)
	event := igHandoffEvent(contact, channel, urn, urnID, msg, "", "", "optin", false)
	handleIGHandoff(t, ctx, rt, rc, event)
	handleIGHandoff(t, ctx, rt, rc, event)

	assert.Equal(t, 1, desk.rooms)
	assertOpenIGTicket(t, db, contact, 1)
}

func TestIGDMHandoffNoTicketerMarksInbox(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertIGContact(t, db, "IG No Desk")
	db.MustExec(`UPDATE tickets_ticketer SET is_active = FALSE WHERE org_id = $1 AND ticketer_type = 'wenichats'`, testdata.Org1.ID)
	models.FlushCache()
	prepareBrain(t, db)
	_, routerHits := stubLiveDesk(t, rt, http.StatusOK, true)

	msg := insertIGHandoffMsg(t, db, channel, contact, "inbox only", "mid-inbox", nil, `{"ig_dm_handoff":true,"ig_dm_trigger":"unknown"}`)
	handleIGHandoff(t, ctx, rt, rc, igHandoffEvent(contact, channel, urn, urnID, msg, "inbox only", "mid-inbox", "unknown", false))

	assert.Equal(t, 0, routerHits())
	assertOpenIGTicket(t, db, contact, 0)
	var status string
	require.NoError(t, db.Get(&status, `SELECT status FROM msgs_msg WHERE id = $1`, msg.ID()))
	assert.Equal(t, "H", status)
}

func TestIGDMHandoffLeavesUserDMMsgEventUnchanged(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertIGContact(t, db, "IG User DM")
	enableLiveDesk(t, db)
	prepareBrain(t, db)
	_, routerHits := stubLiveDesk(t, rt, http.StatusOK, true)

	shopper := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "user dm", models.MsgStatusPending)
	handleShopper(t, ctx, rt, rc, contact, channel, urn, urnID, shopper, "user dm")
	assert.Equal(t, 1, routerHits())
}

func TestUnknownContactEventTypeStillErrors(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, _, _, _ := insertIGContact(t, db, "IG Unknown Type")
	task := &queue.Task{Type: "not_a_real_event", OrgID: int(testdata.Org1.ID), Task: []byte(`{}`), QueuedOn: time.Now()}
	require.NoError(t, handler.QueueHandleTask(rc, contact.ID, task))
	popped, err := queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err)
	require.NotNil(t, popped)
	err = handler.HandleEvent(ctx, rt, popped)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown contact event type")
}

func TestIGDMHandoffRejectsCrossOrgContact(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	enableLiveDesk(t, db)
	desk, _ := stubLiveDesk(t, rt, http.StatusOK, true)
	defer desk.Close()

	msg := testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "cross", models.MsgStatusPending)
	event := &handler.IGDMHandoffEvent{
		OrgID:     testdata.Org1.ID,
		ChannelID: testdata.TwilioChannel.ID,
		ContactID: testdata.Org2Contact.ID,
		URN:       testdata.Org2Contact.URN,
		URNID:     testdata.Org2Contact.URNID,
		MsgID:     msg.ID(),
		MsgUUID:   msg.UUID(),
		Text:      "cross",
		Metadata:  json.RawMessage(`{"ig_dm_handoff":true,"ig_dm_trigger":"story_reply"}`),
		CreatedOn: time.Now(),
	}
	handleIGHandoff(t, ctx, rt, rc, event)

	assert.Equal(t, 0, desk.rooms)
	assert.Empty(t, desk.msgs)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM tickets_ticket WHERE contact_id = $1 AND status = 'O'`, testdata.Org2Contact.ID).Returns(0)
}

func TestIGDMHandoffLiveDeskDownLeavesPending(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertIGContact(t, db, "IG Down")
	enableLiveDesk(t, db)
	prepareBrain(t, db)
	desk, routerHits := stubLiveDesk(t, rt, http.StatusServiceUnavailable, true)
	defer desk.Close()

	msg := insertIGHandoffMsg(t, db, channel, contact, "while down", "mid-down", nil, `{"ig_dm_handoff":true,"ig_dm_trigger":"story_reply"}`)
	handleIGHandoff(t, ctx, rt, rc, igHandoffEvent(contact, channel, urn, urnID, msg, "while down", "mid-down", "story_reply", false))

	assert.Equal(t, 0, routerHits())
	assertOpenIGTicket(t, db, contact, 0)
	var status string
	require.NoError(t, db.Get(&status, `SELECT status FROM msgs_msg WHERE id = $1`, msg.ID()))
	assert.Equal(t, "P", status)
}

func TestIGDMHandoffLiveDeskBadRequestLeavesPending(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertIGContact(t, db, "IG 4xx")
	enableLiveDesk(t, db)
	desk, routerHits := stubLiveDesk(t, rt, http.StatusBadRequest, true)
	defer desk.Close()

	msg := insertIGHandoffMsg(t, db, channel, contact, "bad request", "mid-4xx", nil, `{"ig_dm_handoff":true,"ig_dm_trigger":"story_reply"}`)
	handleIGHandoff(t, ctx, rt, rc, igHandoffEvent(contact, channel, urn, urnID, msg, "bad request", "mid-4xx", "story_reply", false))

	assert.Equal(t, 0, routerHits())
	assertOpenIGTicket(t, db, contact, 0)
	var status string
	require.NoError(t, db.Get(&status, `SELECT status FROM msgs_msg WHERE id = $1`, msg.ID()))
	assert.Equal(t, "P", status)
}

func TestIGDMHandoffMissingMarkerIgnored(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertIGContact(t, db, "IG No Marker")
	enableLiveDesk(t, db)
	desk, _ := stubLiveDesk(t, rt, http.StatusOK, true)
	defer desk.Close()

	msg := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "plain", models.MsgStatusPending)
	handleIGHandoff(t, ctx, rt, rc, igHandoffEvent(contact, channel, urn, urnID, msg, "plain", "", "story_reply", false))

	assert.Equal(t, 0, desk.rooms)
	assertOpenIGTicket(t, db, contact, 0)
	var status string
	require.NoError(t, db.Get(&status, `SELECT status FROM msgs_msg WHERE id = $1`, msg.ID()))
	assert.Equal(t, "P", status)
}

var igURNSeq atomic.Int64

func insertIGContact(t *testing.T, db *sqlx.DB, name string) (*testdata.Contact, *testdata.Channel, urns.URN, models.URNID) {
	t.Helper()
	channel := testdata.InsertChannel(db, testdata.Org1, "IG", name, []string{"instagram"}, "SR", map[string]interface{}{})
	contact := testdata.InsertContact(db, testdata.Org1, flows.ContactUUID(uuids.New()), name, envs.Language("eng"))
	urn := urns.URN(fmt.Sprintf("instagram:%d", 100000+igURNSeq.Add(1)))
	urnID := testdata.InsertContactURN(db, testdata.Org1, contact, urn, 1000)
	return contact, channel, urn, urnID
}

func insertIGHandoffMsg(t *testing.T, db *sqlx.DB, channel *testdata.Channel, contact *testdata.Contact, text, externalID string, attachments []string, metadata string) *flows.MsgIn {
	t.Helper()
	msg := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, text, models.MsgStatusPending)
	if attachments == nil {
		attachments = []string{}
	}
	var ext interface{}
	if externalID != "" {
		ext = externalID
	}
	db.MustExec(`UPDATE msgs_msg SET metadata = $2, attachments = $3, external_id = $4 WHERE id = $1`, msg.ID(), metadata, pq.Array(attachments), ext)
	return msg
}

func igHandoffEvent(contact *testdata.Contact, channel *testdata.Channel, urn urns.URN, urnID models.URNID, msg *flows.MsgIn, text, externalID, trigger string, newContact bool) *handler.IGDMHandoffEvent {
	return &handler.IGDMHandoffEvent{
		OrgID:         testdata.Org1.ID,
		ChannelID:     channel.ID,
		ContactID:     contact.ID,
		URN:           urn,
		URNID:         urnID,
		MsgID:         msg.ID(),
		MsgUUID:       msg.UUID(),
		MsgExternalID: null.String(externalID),
		Text:          text,
		Attachments:   msg.Attachments(),
		Metadata:      json.RawMessage(fmt.Sprintf(`{"ig_dm_handoff":true,"ig_dm_trigger":"%s"}`, trigger)),
		IGDMTrigger:   trigger,
		NewContact:    newContact,
		CreatedOn:     time.Now().UTC(),
	}
}

func handleIGHandoff(t *testing.T, ctx context.Context, rt *runtime.Runtime, rc redis.Conn, event *handler.IGDMHandoffEvent) {
	t.Helper()
	queueIGHandoff(t, rc, event)
	popped, err := queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err)
	require.NotNil(t, popped)
	require.NoError(t, handler.HandleEvent(ctx, rt, popped))
}

func queueIGHandoff(t *testing.T, rc redis.Conn, event *handler.IGDMHandoffEvent) {
	t.Helper()
	raw, err := json.Marshal(event)
	require.NoError(t, err)
	task := &queue.Task{Type: handler.IGDMHandoffType, OrgID: int(event.OrgID), Task: raw, QueuedOn: time.Now()}
	require.NoError(t, handler.QueueHandleTask(rc, event.ContactID, task))
}

func queueShopper(t *testing.T, rc redis.Conn, contact *testdata.Contact, channel *testdata.Channel, urn urns.URN, urnID models.URNID, msg *flows.MsgIn, text string) {
	t.Helper()
	event := &handler.MsgEvent{
		ContactID: contact.ID,
		OrgID:     testdata.Org1.ID,
		ChannelID: channel.ID,
		MsgID:     msg.ID(),
		MsgUUID:   msg.UUID(),
		URN:       urn,
		URNID:     urnID,
		Text:      text,
	}
	raw, err := json.Marshal(event)
	require.NoError(t, err)
	task := &queue.Task{Type: handler.MsgEventType, OrgID: int(testdata.Org1.ID), Task: raw, QueuedOn: time.Now()}
	require.NoError(t, handler.QueueHandleTask(rc, contact.ID, task))
}

func assertOpenIGTicket(t *testing.T, db *sqlx.DB, contact *testdata.Contact, want int) {
	t.Helper()
	testsuite.AssertQuery(t, db, `
		SELECT count(*) FROM tickets_ticket
		WHERE contact_id = $1 AND status = 'O' AND topic_id = $2 AND assignee_id IS NULL
		  AND ticketer_id = $3`,
		contact.ID, testdata.DefaultTopic.ID, testdata.Wenichats.ID).Returns(want)
}
