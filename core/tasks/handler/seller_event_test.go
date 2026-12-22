package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/jmoiron/sqlx"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/utils"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/core/queue"
	"github.com/nyaruka/mailroom/core/tasks/handler"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/services/tickets/wenichats"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"
	"github.com/nyaruka/null"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	sellerSectorUUID = "1a4bae05-993c-4f3b-91b5-80f4e09951f2"
	sellerQueueUUID  = "11111111-1111-1111-1111-111111111111"
)

func TestSellerMsgEventOpensTicketWithoutBrainOrChannelSend(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertSellerContact(t, db, "Seller Open")
	enableLiveDesk(t, db)
	prepareBrain(t, db)
	desk, routerHits := stubLiveDesk(t, rt, http.StatusOK, true)
	defer desk.Close()

	occurred := time.Now().Add(-2 * time.Second)
	msgID := insertSellerEcho(t, db, channel, contact, "photo from the shop", "echo-1", []utils.Attachment{"image/jpeg:https://example.com/a.jpg"})
	handleSeller(t, ctx, rt, rc, &handler.SellerMsgEvent{
		ContactID:     contact.ID,
		OrgID:         testdata.Org1.ID,
		ChannelID:     channel.ID,
		MsgID:         msgID,
		MsgUUID:       flows.MsgUUID(uuids.New()),
		MsgExternalID: "echo-1",
		URN:           urn,
		URNID:         urnID,
		Text:          "photo from the shop",
		Attachments:   []utils.Attachment{"image/jpeg:https://example.com/a.jpg"},
		Metadata:      json.RawMessage(`{"origin":"whatsapp_business_app"}`),
		OccurredOn:    occurred,
	})

	assert.Equal(t, 0, routerHits())
	assert.Equal(t, 1, desk.rooms)
	require.Len(t, desk.msgs, 1)
	assert.Equal(t, "incoming", desk.msgs[0]["direction"])
	assert.Equal(t, "echo-1", desk.msgs[0]["external_id"])
	_, hasUser := desk.msgs[0]["user"]
	assert.False(t, hasUser)
	atts, _ := desk.msgs[0]["attachments"].([]interface{})
	require.Len(t, atts, 1)

	var status string
	require.NoError(t, db.Get(&status, `SELECT status FROM msgs_msg WHERE id = $1`, msgID))
	assert.Equal(t, "S", status)
	assertOpenSellerTicket(t, db, contact, 1)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM wa_seller_room_pending WHERE channel_id = $1 AND contact_id = $2 AND resolved_on IS NULL`, channel.ID, contact.ID).Returns(0)
}

func TestSellerMsgEventNewContactOpensTicket(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertSellerContact(t, db, "Seller New")
	enableLiveDesk(t, db)
	desk, routerHits := stubLiveDesk(t, rt, http.StatusOK, true)
	defer desk.Close()

	msgID := insertSellerEcho(t, db, channel, contact, "hello", "echo-new", nil)
	handleSeller(t, ctx, rt, rc, &handler.SellerMsgEvent{
		ContactID:     contact.ID,
		OrgID:         testdata.Org1.ID,
		ChannelID:     channel.ID,
		MsgID:         msgID,
		MsgUUID:       flows.MsgUUID(uuids.New()),
		MsgExternalID: "echo-new",
		URN:           urn,
		URNID:         urnID,
		Text:          "hello",
		NewContact:    true,
		Metadata:      json.RawMessage(`{"origin":"whatsapp_business_app"}`),
		OccurredOn:    time.Now().Add(-2 * time.Second),
	})

	assert.Equal(t, 0, routerHits())
	assert.Equal(t, 1, desk.rooms)
	assertOpenSellerTicket(t, db, contact, 1)
}

func TestSellerMsgEventSecondDoesNotOpenAnotherTicket(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertSellerContact(t, db, "Seller Second")
	enableLiveDesk(t, db)
	desk, routerHits := stubLiveDesk(t, rt, http.StatusOK, true)
	defer desk.Close()

	first := sellerEvent(contact, channel, urn, urnID, insertSellerEcho(t, db, channel, contact, "one", "echo-a", nil), "one", "echo-a")
	second := sellerEvent(contact, channel, urn, urnID, insertSellerEcho(t, db, channel, contact, "two", "echo-b", nil), "two", "echo-b")
	handleSeller(t, ctx, rt, rc, first)
	handleSeller(t, ctx, rt, rc, second)

	assert.Equal(t, 0, routerHits())
	assert.Equal(t, 1, desk.rooms)
	assert.Len(t, desk.msgs, 2)
	assertOpenSellerTicket(t, db, contact, 1)
}

func TestSellerMsgEventNoTicketerStillRoutesShopperToBrain(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertSellerContact(t, db, "Seller No Desk")
	db.MustExec(`UPDATE tickets_ticketer SET is_active = FALSE WHERE org_id = $1 AND ticketer_type = 'wenichats'`, testdata.Org1.ID)
	models.FlushCache()
	prepareBrain(t, db)
	_, routerHits := stubLiveDesk(t, rt, http.StatusOK, true)

	msgID := insertSellerEcho(t, db, channel, contact, "echo", "echo-none", nil)
	handleSeller(t, ctx, rt, rc, sellerEvent(contact, channel, urn, urnID, msgID, "echo", "echo-none"))

	assert.Equal(t, 0, routerHits())
	assertOpenSellerTicket(t, db, contact, 0)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM wa_seller_room_pending WHERE contact_id = $1`, contact.ID).Returns(0)

	shopper := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "oi", models.MsgStatusPending)
	handleShopper(t, ctx, rt, rc, contact, channel, urn, urnID, shopper, "oi")
	assert.Equal(t, 1, routerHits())
}

func TestSellerMsgEventLiveDeskDownSkipsBrainAndOpensOnRecovery(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertSellerContact(t, db, "Seller Down")
	enableLiveDesk(t, db)
	prepareBrain(t, db)
	desk, routerHits := stubLiveDesk(t, rt, http.StatusServiceUnavailable, true)
	defer desk.Close()

	msgID := insertSellerEcho(t, db, channel, contact, "while down", "echo-down", nil)
	handleSeller(t, ctx, rt, rc, sellerEvent(contact, channel, urn, urnID, msgID, "while down", "echo-down"))
	assert.Equal(t, 0, routerHits())
	assertOpenSellerTicket(t, db, contact, 0)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM wa_seller_room_pending WHERE channel_id = $1 AND contact_id = $2 AND resolved_on IS NULL`, channel.ID, contact.ID).Returns(1)

	shopper := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "anyone there", models.MsgStatusPending)
	handleShopper(t, ctx, rt, rc, contact, channel, urn, urnID, shopper, "anyone there")
	assert.Equal(t, 0, routerHits())

	desk.status = http.StatusOK
	require.NoError(t, handler.RunSellerAttendance(ctx, rt))

	assert.Equal(t, 0, routerHits())
	assert.Equal(t, 1, desk.rooms)
	assert.GreaterOrEqual(t, len(desk.msgs), 2)
	assertOpenSellerTicket(t, db, contact, 1)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM wa_seller_room_pending WHERE channel_id = $1 AND contact_id = $2 AND resolved_on IS NULL`, channel.ID, contact.ID).Returns(0)
}

func TestSellerMsgEventOpenTicketLiveDeskDownReusesRoom(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertSellerContact(t, db, "Seller Open Down")
	enableLiveDesk(t, db)
	prepareBrain(t, db)
	existing := testdata.InsertOpenTicket(db, testdata.Org1, contact, testdata.Wenichats, testdata.DefaultTopic, "", "room-existing", nil)
	desk, routerHits := stubLiveDesk(t, rt, http.StatusServiceUnavailable, true)
	defer desk.Close()

	msgID := insertSellerEcho(t, db, channel, contact, "while ticket open", "echo-open-down", nil)
	handleSeller(t, ctx, rt, rc, sellerEvent(contact, channel, urn, urnID, msgID, "while ticket open", "echo-open-down"))

	assert.Equal(t, 0, routerHits())
	assert.Equal(t, 0, desk.rooms)
	testsuite.AssertQuery(t, db, `
		SELECT count(*) FROM wa_seller_room_pending
		WHERE channel_id = $1 AND contact_id = $2 AND resolved_on IS NULL AND room_uuid = $3`,
		channel.ID, contact.ID, "room-existing").Returns(1)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM tickets_ticket WHERE contact_id = $1 AND status = 'O'`, contact.ID).Returns(1)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM tickets_ticket WHERE id = $1 AND external_id = $2`, existing.ID, "room-existing").Returns(1)

	desk.status = http.StatusOK
	require.NoError(t, handler.RunSellerAttendance(ctx, rt))

	assert.Equal(t, 0, routerHits())
	assert.Equal(t, 0, desk.rooms)
	require.NotEmpty(t, desk.msgs)
	assert.Equal(t, "echo-open-down", desk.msgs[0]["external_id"])
	assert.Equal(t, "room-existing", desk.msgs[0]["room"])
	assertOpenSellerTicket(t, db, contact, 1)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM tickets_ticket WHERE contact_id = $1 AND status = 'O'`, contact.ID).Returns(1)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM wa_seller_room_pending WHERE channel_id = $1 AND contact_id = $2 AND resolved_on IS NULL`, channel.ID, contact.ID).Returns(0)
}

func TestSellerMsgEventLiveDeskBadRequest(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertSellerContact(t, db, "Seller Bad")
	enableLiveDesk(t, db)
	prepareBrain(t, db)
	_, routerHits := stubLiveDesk(t, rt, http.StatusBadRequest, true)

	msgID := insertSellerEcho(t, db, channel, contact, "bad", "echo-bad", nil)
	handleSeller(t, ctx, rt, rc, sellerEvent(contact, channel, urn, urnID, msgID, "bad", "echo-bad"))

	assert.Equal(t, 0, routerHits())
	assertOpenSellerTicket(t, db, contact, 0)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM wa_seller_room_pending WHERE contact_id = $1`, contact.ID).Returns(0)
}

func TestSellerMsgEventRejectsCrossOrgContact(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	enableLiveDesk(t, db)
	called := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	rt.Config.WenichatsServiceURL = server.URL
	wenichats.SetDB(rt.DB)
	wenichats.SetRedis(rt.RP)

	handleSeller(t, ctx, rt, rc, &handler.SellerMsgEvent{
		ContactID:     testdata.Org2Contact.ID,
		OrgID:         testdata.Org1.ID,
		ChannelID:     testdata.WhatsAppCloudChannel.ID,
		MsgID:         1,
		MsgUUID:       flows.MsgUUID(uuids.New()),
		MsgExternalID: "echo-x",
		URN:           urns.URN("whatsapp:250700000005"),
		Text:          "nope",
		OccurredOn:    time.Now(),
	})

	assert.False(t, called)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM tickets_ticket WHERE contact_id = $1`, testdata.Org2Contact.ID).Returns(0)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM wa_seller_room_pending WHERE contact_id = $1`, testdata.Org2Contact.ID).Returns(0)
}

func TestSellerAttendanceCloseWritesPendingHandoverConsumedByNextMsg(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertSellerContact(t, db, "Seller Close")
	enableLiveDesk(t, db)
	prepareBrain(t, db)
	desk, routerHits := stubLiveDesk(t, rt, http.StatusOK, true)

	insertAttendanceMessages(t, db, channel, contact)
	ticket := testdata.InsertClosedTicket(db, testdata.Org1, contact, testdata.Wenichats, testdata.DefaultTopic, "", "room-closed", nil)
	db.MustExec(`
		UPDATE tickets_ticket
		SET opened_on = NOW() - INTERVAL '1 hour',
		    closed_on = NOW() + INTERVAL '1 hour',
		    config = COALESCE(config::jsonb, '{}'::jsonb) || '{"seller_attendance":"whatsapp_business_app"}'::jsonb
		WHERE id = $1`, ticket.ID)
	db.MustExec(`
		INSERT INTO wa_conversation_handover(org_id, channel_id, contact_id, contact_urn, context_type, context_text, occurred_on, created_on)
		VALUES ($1, $2, $3, $4, 'summary', 'old', NOW(), NOW())`,
		testdata.Org1.ID, channel.ID, contact.ID, urn.String())

	queueTicketClosed(t, ctx, rt, rc, contact, ticket)
	assert.Equal(t, 0, routerHits())
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM wa_conversation_handover WHERE channel_id = $1 AND contact_id = $2 AND consumed_on IS NULL`, channel.ID, contact.ID).Returns(1)
	var contextType, contextText string
	require.NoError(t, db.Get(&contextType, `SELECT context_type FROM wa_conversation_handover WHERE channel_id = $1 AND contact_id = $2 AND consumed_on IS NULL`, channel.ID, contact.ID))
	require.NoError(t, db.Get(&contextText, `SELECT context_text FROM wa_conversation_handover WHERE channel_id = $1 AND contact_id = $2 AND consumed_on IS NULL`, channel.ID, contact.ID))
	assert.Equal(t, "history", contextType)
	assert.Contains(t, contextText, "[shopper]")
	assert.Contains(t, contextText, "[seller]")
	assert.Contains(t, contextText, "[agent]")

	shopper := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "and now", models.MsgStatusPending)
	handleShopper(t, ctx, rt, rc, contact, channel, urn, urnID, shopper, "and now")
	assert.Equal(t, 1, routerHits())
	assert.Contains(t, desk.routerBody, "; Context:")
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM wa_conversation_handover WHERE channel_id = $1 AND contact_id = $2 AND consumed_on IS NOT NULL`, channel.ID, contact.ID).Returns(1)
}

func TestSellerHandoverIncludesMessageCreatedBeforeOpen(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertSellerContact(t, db, "Seller Opener")
	enableLiveDesk(t, db)
	prepareBrain(t, db)
	desk, routerHits := stubLiveDesk(t, rt, http.StatusOK, true)

	previous := testdata.InsertClosedTicket(db, testdata.Org1, contact, testdata.Wenichats, testdata.DefaultTopic, "", "room-previous", nil)
	setSellerTicketSpan(t, db, previous.ID, "5 hours", "3 hours")
	insertAgedSellerEcho(t, db, channel, contact, urnID, "previous opener line", "echo-prev-open", "5 hours 1 second")
	insertAgedSellerEcho(t, db, channel, contact, urnID, "previous in window", "echo-prev-in", "4 hours")
	insertAgedIncoming(t, db, channel, contact, urnID, "between attendances", "2 hours")

	current := testdata.InsertClosedTicket(db, testdata.Org1, contact, testdata.Wenichats, testdata.DefaultTopic, "", "room-current", nil)
	setSellerTicketSpan(t, db, current.ID, "1 hour", "-1 hour")
	insertAgedSellerEcho(t, db, channel, contact, urnID, "manda teu email", "echo-open", "1 hour 1 second")
	insertAgedSellerEcho(t, db, channel, contact, urnID, "seller follow up", "echo-follow", "30 minutes")
	insertAgedIncoming(t, db, channel, contact, urnID, "client email reply", "20 minutes")

	otherContact, otherChannel, _, otherURN := insertSellerContact(t, db, "Other Seller")
	insertAgedSellerEcho(t, db, otherChannel, otherContact, otherURN, "other contact seller", "echo-other", "1 hour 1 second")

	queueTicketClosed(t, ctx, rt, rc, contact, current)
	var contextText string
	require.NoError(t, db.Get(&contextText, `SELECT context_text FROM wa_conversation_handover WHERE channel_id = $1 AND contact_id = $2 AND consumed_on IS NULL AND context_type = 'history'`, channel.ID, contact.ID))
	openerAt := strings.Index(contextText, "[seller] manda teu email")
	followAt := strings.Index(contextText, "[seller] seller follow up")
	shopperAt := strings.Index(contextText, "[shopper] client email reply")
	require.GreaterOrEqual(t, openerAt, 0)
	assert.Less(t, openerAt, followAt)
	assert.Less(t, followAt, shopperAt)
	assert.NotContains(t, contextText, "previous opener line")
	assert.NotContains(t, contextText, "previous in window")
	assert.NotContains(t, contextText, "between attendances")
	assert.NotContains(t, contextText, "other contact seller")

	shopper := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "recebeu?", models.MsgStatusPending)
	handleShopper(t, ctx, rt, rc, contact, channel, urn, urnID, shopper, "recebeu?")
	assert.Equal(t, 1, routerHits())
	assert.Contains(t, desk.routerBody, "; Context:")
	assert.Contains(t, desk.routerBody, "manda teu email")
	assert.NotContains(t, desk.routerBody, "previous opener line")
}

func TestSellerHandoverWritesWhenOnlyOpenerExists(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, _, urnID := insertSellerContact(t, db, "Seller Only")
	ticket := testdata.InsertClosedTicket(db, testdata.Org1, contact, testdata.Wenichats, testdata.DefaultTopic, "", "room-only", nil)
	setSellerTicketSpan(t, db, ticket.ID, "1 hour", "-1 hour")
	insertAgedSellerEcho(t, db, channel, contact, urnID, "only opener line", "echo-only", "1 hour 1 second")

	queueTicketClosed(t, ctx, rt, rc, contact, ticket)
	var contextType, contextText string
	require.NoError(t, db.Get(&contextType, `SELECT context_type FROM wa_conversation_handover WHERE channel_id = $1 AND contact_id = $2 AND consumed_on IS NULL`, channel.ID, contact.ID))
	require.NoError(t, db.Get(&contextText, `SELECT context_text FROM wa_conversation_handover WHERE channel_id = $1 AND contact_id = $2 AND consumed_on IS NULL`, channel.ID, contact.ID))
	assert.Equal(t, "history", contextType)
	assert.Equal(t, "[seller] only opener line", contextText)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM wa_conversation_handover WHERE contact_id = $1 AND consumed_on IS NULL AND context_type = 'history'`, contact.ID).Returns(1)
}

func TestSellerHandoverSkipsNonSellerTicket(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, _, urnID := insertSellerContact(t, db, "Not Seller")
	ticket := testdata.InsertClosedTicket(db, testdata.Org1, contact, testdata.Wenichats, testdata.DefaultTopic, "", "room-plain", nil)
	db.MustExec(`UPDATE tickets_ticket SET opened_on = NOW() - INTERVAL '1 hour' WHERE id = $1`, ticket.ID)
	insertAgedSellerEcho(t, db, channel, contact, urnID, "should stay out", "echo-plain", "1 hour 1 second")

	queueTicketClosed(t, ctx, rt, rc, contact, ticket)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM wa_conversation_handover WHERE contact_id = $1 AND context_type = 'history'`, contact.ID).Returns(0)
}

func TestSellerHandoverCloseFailureDoesNotWrite(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()
	defer testsuite.Reset(testsuite.ResetAll)

	contact, channel, urn, urnID := insertSellerContact(t, db, "Seller Cancel")
	ticket := testdata.InsertClosedTicket(db, testdata.Org1, contact, testdata.Wenichats, testdata.DefaultTopic, "", "room-cancel", nil)
	setSellerTicketSpan(t, db, ticket.ID, "1 hour", "-1 hour")
	insertAgedSellerEcho(t, db, channel, contact, urnID, "cancel opener", "echo-cancel", "1 hour 1 second")
	db.MustExec(`
		INSERT INTO wa_conversation_handover(org_id, channel_id, contact_id, contact_urn, context_type, context_text, occurred_on, created_on)
		VALUES ($1, $2, $3, $4, 'summary', 'keep-this-summary', NOW(), NOW())`,
		testdata.Org1.ID, channel.ID, contact.ID, urn.String())

	raw := []byte(fmt.Sprintf(`{"org_id":1,"contact_id":%d,"ticket_id":%d,"event_type":"C","created_on":"2026-12-17T12:00:00Z"}`, int64(null.Int(contact.ID)), int64(null.Int(ticket.ID))))
	var evt models.TicketEvent
	require.NoError(t, json.Unmarshal(raw, &evt))
	require.NoError(t, handler.QueueTicketEvent(rc, contact.ID, &evt))
	popped, err := queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err)
	require.NotNil(t, popped)

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.NoError(t, handler.HandleEvent(cancelled, rt, popped))

	var contextType, contextText string
	require.NoError(t, db.Get(&contextType, `SELECT context_type FROM wa_conversation_handover WHERE channel_id = $1 AND contact_id = $2 AND consumed_on IS NULL`, channel.ID, contact.ID))
	require.NoError(t, db.Get(&contextText, `SELECT context_text FROM wa_conversation_handover WHERE channel_id = $1 AND contact_id = $2 AND consumed_on IS NULL`, channel.ID, contact.ID))
	assert.Equal(t, "summary", contextType)
	assert.Equal(t, "keep-this-summary", contextText)
}

func TestSellerInactivityClosesWhenSectorRuleOnAndSkipsWhenOff(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetAll)

	enableLiveDesk(t, db)
	var ruleOn atomic.Bool
	ruleOn.Store(true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/sectors/":
			enabled := "false"
			if ruleOn.Load() {
				enabled = "true"
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"results":[{"uuid":"`+sellerSectorUUID+`","inactivity_rule":{"enabled":`+enabled+`,"minutes":1}}]}`)
		default:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"uuid":"room"}`)
		}
	}))
	defer server.Close()
	rt.Config.WenichatsServiceURL = server.URL
	rt.Config.WenichatsAuthToken = "test-token"
	wenichats.SetDB(rt.DB)
	wenichats.SetRedis(rt.RP)

	idle, channel, _, _ := insertSellerContact(t, db, "Seller Idle")
	openIdle := testdata.InsertOpenTicket(db, testdata.Org1, idle, testdata.Wenichats, testdata.DefaultTopic, "", "room-idle", nil)
	db.MustExec(`UPDATE tickets_ticket SET opened_on = NOW() - INTERVAL '3 hours' WHERE id = $1`, openIdle.ID)
	markIdleSellerTicket(t, db, openIdle.ID)
	insertSellerEcho(t, db, channel, idle, "last from the seller", "echo-idle", nil)

	require.NoError(t, handler.RunSellerAttendance(ctx, rt))
	var status string
	require.NoError(t, db.Get(&status, `SELECT status FROM tickets_ticket WHERE id = $1`, openIdle.ID))
	assert.Equal(t, "C", status)

	rc := rp.Get()
	defer rc.Close()
	popped, err := queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err)
	require.NotNil(t, popped)
	require.NoError(t, handler.HandleEvent(ctx, rt, popped))
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM wa_conversation_handover WHERE contact_id = $1 AND consumed_on IS NULL AND context_type = 'history'`, idle.ID).Returns(1)

	ruleOn.Store(false)
	kept, keptChannel, _, _ := insertSellerContact(t, db, "Seller Kept")
	openKept := testdata.InsertOpenTicket(db, testdata.Org1, kept, testdata.Wenichats, testdata.DefaultTopic, "", "room-kept", nil)
	markIdleSellerTicket(t, db, openKept.ID)
	insertSellerEcho(t, db, keptChannel, kept, "still the seller", "echo-kept", nil)

	require.NoError(t, handler.RunSellerAttendance(ctx, rt))
	require.NoError(t, db.Get(&status, `SELECT status FROM tickets_ticket WHERE id = $1`, openKept.ID))
	assert.Equal(t, "O", status)
}

type liveDeskStub struct {
	*httptest.Server
	mu         sync.Mutex
	status     int
	rooms      int
	msgs       []map[string]interface{}
	routerBody string
}

func stubLiveDesk(t *testing.T, rt *runtime.Runtime, status int, countRouter bool) (*liveDeskStub, func() int) {
	t.Helper()
	desk := &liveDeskStub{status: status}
	desk.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		desk.mu.Lock()
		code := desk.status
		desk.mu.Unlock()
		if code >= 400 {
			w.WriteHeader(code)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/rooms/":
			desk.mu.Lock()
			desk.rooms++
			desk.mu.Unlock()
			_, _ = io.WriteString(w, `{"uuid":"room-1"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/msgs/":
			var payload map[string]interface{}
			_ = json.Unmarshal(body, &payload)
			desk.mu.Lock()
			desk.msgs = append(desk.msgs, payload)
			desk.mu.Unlock()
			_, _ = io.WriteString(w, `{}`)
		case r.Method == http.MethodGet && r.URL.Path == "/sectors/":
			_, _ = io.WriteString(w, `{"results":[{"uuid":"`+sellerSectorUUID+`","inactivity_rule":{"enabled":false}}]}`)
		default:
			_, _ = io.WriteString(w, `{"uuid":"room-1"}`)
		}
	}))
	routerHits := 0
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if countRouter {
			desk.mu.Lock()
			routerHits++
			desk.routerBody = string(body)
			desk.mu.Unlock()
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(router.Close)
	rt.Config.WenichatsServiceURL = desk.URL
	rt.Config.WenichatsAuthToken = "test-token"
	rt.Config.RouterBaseURL = router.URL
	rt.Config.RouterAuthToken = "router-token"
	wenichats.SetDB(rt.DB)
	wenichats.SetRedis(rt.RP)
	t.Cleanup(desk.Close)
	return desk, func() int {
		desk.mu.Lock()
		defer desk.mu.Unlock()
		return routerHits
	}
}

func enableLiveDesk(t *testing.T, db *sqlx.DB) {
	t.Helper()
	db.MustExec(`
		UPDATE tickets_ticketer
		SET is_active = TRUE,
		    config = COALESCE(config::jsonb, '{}'::jsonb) || jsonb_build_object('sector_uuid', $2::text)
		WHERE id = $1`, testdata.Wenichats.ID, sellerSectorUUID)
	db.MustExec(`UPDATE tickets_topic SET queue_uuid = $2 WHERE id = $1`, testdata.DefaultTopic.ID, sellerQueueUUID)
	models.FlushCache()
}

func prepareBrain(t *testing.T, db *sqlx.DB) {
	t.Helper()
	db.MustExec(`CREATE TABLE IF NOT EXISTS internal_project (
		id SERIAL PRIMARY KEY,
		project_uuid UUID NOT NULL,
		org_ptr_id INTEGER NOT NULL
	)`)
	db.MustExec(`DELETE FROM internal_project WHERE org_ptr_id = $1`, testdata.Org1.ID)
	db.MustExec(`INSERT INTO internal_project (project_uuid, org_ptr_id) VALUES ($1, $2)`, uuids.New(), testdata.Org1.ID)
	db.MustExec(`UPDATE orgs_org SET brain_on = TRUE WHERE id = $1`, testdata.Org1.ID)
	models.FlushCache()
}

var sellerURNSeq atomic.Int64

func insertSellerContact(t *testing.T, db *sqlx.DB, name string) (*testdata.Contact, *testdata.Channel, urns.URN, models.URNID) {
	t.Helper()
	channel := testdata.InsertChannel(db, testdata.Org1, "WA", name, []string{"whatsapp"}, "SR", map[string]interface{}{})
	contact := testdata.InsertContact(db, testdata.Org1, flows.ContactUUID(uuids.New()), name, envs.Language("eng"))
	urn := urns.URN(fmt.Sprintf("whatsapp:55119%08d", sellerURNSeq.Add(1)))
	urnID := testdata.InsertContactURN(db, testdata.Org1, contact, urn, 1000)
	return contact, channel, urn, urnID
}

func setSellerTicketSpan(t *testing.T, db *sqlx.DB, id models.TicketID, openedAgo, closedAgo string) {
	t.Helper()
	db.MustExec(`
		UPDATE tickets_ticket
		SET opened_on = NOW() - $2::interval,
		    closed_on = NOW() - $3::interval,
		    config = COALESCE(config::jsonb, '{}'::jsonb) || '{"seller_attendance":"whatsapp_business_app"}'::jsonb
		WHERE id = $1`, id, openedAgo, closedAgo)
}

func insertAgedSellerEcho(t *testing.T, db *sqlx.DB, channel *testdata.Channel, contact *testdata.Contact, urnID models.URNID, text, externalID, ago string) {
	t.Helper()
	// created_on is fixed on insert. temba_update_channelcount rejects updates to it.
	require.NoError(t, db.Get(new(flows.MsgID), `
		INSERT INTO msgs_msg(uuid, text, created_on, sent_on, direction, status, visibility, msg_count, error_count, next_attempt, contact_id, contact_urn_id, org_id, channel_id, high_priority, metadata, external_id)
		VALUES($1, $2, NOW() - $3::interval, NOW() - $3::interval, 'O', 'S', 'V', 1, 0, NOW(), $4, $5, $6, $7, FALSE, '{"origin":"whatsapp_business_app"}', $8)
		RETURNING id`, flows.MsgUUID(uuids.New()), text, ago, contact.ID, urnID, testdata.Org1.ID, channel.ID, externalID))
}

func insertAgedIncoming(t *testing.T, db *sqlx.DB, channel *testdata.Channel, contact *testdata.Contact, urnID models.URNID, text, ago string) {
	t.Helper()
	require.NoError(t, db.Get(new(flows.MsgID), `
		INSERT INTO msgs_msg(uuid, text, created_on, direction, status, visibility, msg_count, error_count, next_attempt, contact_id, contact_urn_id, org_id, channel_id)
		VALUES($1, $2, NOW() - $3::interval, 'I', 'H', 'V', 1, 0, NOW(), $4, $5, $6, $7)
		RETURNING id`, flows.MsgUUID(uuids.New()), text, ago, contact.ID, urnID, testdata.Org1.ID, channel.ID))
}

func insertSellerEcho(t *testing.T, db *sqlx.DB, channel *testdata.Channel, contact *testdata.Contact, text, externalID string, attachments []utils.Attachment) flows.MsgID {
	t.Helper()
	msg := testdata.InsertOutgoingMsg(db, testdata.Org1, channel, contact, text, attachments, models.MsgStatusSent, false)
	db.MustExec(`UPDATE msgs_msg SET metadata = $2, external_id = $3 WHERE id = $1`, msg.ID(), `{"origin":"whatsapp_business_app"}`, externalID)
	return msg.ID()
}

func insertAttendanceMessages(t *testing.T, db *sqlx.DB, channel *testdata.Channel, contact *testdata.Contact) {
	t.Helper()
	testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "need a price", models.MsgStatusHandled)
	insertSellerEcho(t, db, channel, contact, "it is 10", "echo-price", nil)
	testdata.InsertOutgoingMsg(db, testdata.Org1, channel, contact, "I can help", nil, models.MsgStatusSent, false)
}

func sellerEvent(contact *testdata.Contact, channel *testdata.Channel, urn urns.URN, urnID models.URNID, msgID flows.MsgID, text, externalID string) *handler.SellerMsgEvent {
	return &handler.SellerMsgEvent{
		ContactID:     contact.ID,
		OrgID:         testdata.Org1.ID,
		ChannelID:     channel.ID,
		MsgID:         msgID,
		MsgUUID:       flows.MsgUUID(uuids.New()),
		MsgExternalID: null.String(externalID),
		URN:           urn,
		URNID:         urnID,
		Text:          text,
		Metadata:      json.RawMessage(`{"origin":"whatsapp_business_app"}`),
		OccurredOn:    time.Now().Add(-2 * time.Second),
	}
}

func handleSeller(t *testing.T, ctx context.Context, rt *runtime.Runtime, rc redis.Conn, event *handler.SellerMsgEvent) {
	t.Helper()
	raw, err := json.Marshal(event)
	require.NoError(t, err)
	task := &queue.Task{Type: handler.SellerMsgEventType, OrgID: int(event.OrgID), Task: raw, QueuedOn: time.Now()}
	require.NoError(t, handler.QueueHandleTask(rc, event.ContactID, task))
	popped, err := queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err)
	require.NotNil(t, popped)
	require.NoError(t, handler.HandleEvent(ctx, rt, popped))
}

func handleShopper(t *testing.T, ctx context.Context, rt *runtime.Runtime, rc redis.Conn, contact *testdata.Contact, channel *testdata.Channel, urn urns.URN, urnID models.URNID, msg *flows.MsgIn, text string) {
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
	popped, err := queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err)
	require.NotNil(t, popped)
	require.NoError(t, handler.HandleEvent(ctx, rt, popped))
}

func queueTicketClosed(t *testing.T, ctx context.Context, rt *runtime.Runtime, rc redis.Conn, contact *testdata.Contact, ticket *testdata.Ticket) {
	t.Helper()
	raw := []byte(fmt.Sprintf(`{"org_id":1,"contact_id":%d,"ticket_id":%d,"event_type":"C","created_on":"2026-12-14T12:00:00Z"}`, int64(null.Int(contact.ID)), int64(null.Int(ticket.ID))))
	var evt models.TicketEvent
	require.NoError(t, json.Unmarshal(raw, &evt))
	require.NoError(t, handler.QueueTicketEvent(rc, contact.ID, &evt))
	popped, err := queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err)
	require.NotNil(t, popped)
	require.NoError(t, handler.HandleEvent(ctx, rt, popped))
}

func assertOpenSellerTicket(t *testing.T, db *sqlx.DB, contact *testdata.Contact, want int) {
	t.Helper()
	testsuite.AssertQuery(t, db, `
		SELECT count(*) FROM tickets_ticket
		WHERE contact_id = $1 AND status = 'O' AND topic_id = $2 AND assignee_id IS NULL
		  AND ticketer_id = $3 AND config->>'seller_attendance' = 'whatsapp_business_app'`,
		contact.ID, testdata.DefaultTopic.ID, testdata.Wenichats.ID).Returns(want)
}

func markIdleSellerTicket(t *testing.T, db *sqlx.DB, id models.TicketID) {
	t.Helper()
	db.MustExec(`
		UPDATE tickets_ticket
		SET config = COALESCE(config::jsonb, '{}'::jsonb) || '{"seller_attendance":"whatsapp_business_app"}'::jsonb,
		    last_activity_on = NOW() - INTERVAL '2 hours',
		    assignee_id = NULL
		WHERE id = $1`, id)
}
