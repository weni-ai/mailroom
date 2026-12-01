package ticket

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/services/tickets/wenichats"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"
	"github.com/nyaruka/mailroom/web"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const chatsEngineRooms = "https://chats-engine.dev.cloud.weni.ai/v1/external/rooms/"

func humanSupportActions(t *testing.T) []map[string]interface{} {
	var out []map[string]interface{}
	for _, a := range testsuite.CourierQueuedActions(t) {
		if _, ok := a["metadata"].(map[string]interface{})["human_support_event"]; ok {
			out = append(out, a)
		}
	}
	return out
}

func ticketConfig(t *testing.T, ticketUUID string) map[string]interface{} {
	_, _, db, _ := testsuite.Get()

	var raw string
	require.NoError(t, db.Get(&raw, `SELECT COALESCE(config::text, 'null') FROM tickets_ticket WHERE uuid = $1`, ticketUUID))
	cfg := map[string]interface{}{}
	require.NoError(t, json.Unmarshal([]byte(raw), &cfg))
	return cfg
}

func startServer(t *testing.T) {
	ctx, rt, _, _ := testsuite.Get()
	stop := web.StartTestServer(t, ctx, rt)
	t.Cleanup(stop)
}

func TestOpenTicketHumanSupportStarted(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)

	shopper := testdata.InsertWWCShopper(db, testdata.Org1, "Shopper")
	defer func() {
		testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
		testdata.DeleteChannel(db, shopper.Channel)
	}()
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	wenichats.SetDB(rt.DB)
	startServer(t)

	open := func(contactID models.ContactID) (int, map[string]interface{}) {
		httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
			chatsEngineRooms: {httpx.NewMockResponse(200, nil, `{"uuid":"8ecb1e4a-b457-4645-a161-e2b02ddffa88"}`)},
		}))
		body := fmt.Sprintf(`{"org_id": 1, "contact_id": %d, "ticketer_id": 7, "topic_id": 1, "assignee_id": 0}`, contactID)
		status, resp := web.PostJSON(t, rt, "/mr/ticket/open", []byte(body))
		parsed := map[string]interface{}{}
		require.NoError(t, json.Unmarshal(resp, &parsed))
		return status, parsed
	}

	// a WWC contact: the ticket records the URN and the `started` milestone is queued after it is saved
	status, resp := open(shopper.Contact.ID)
	require.Equal(t, 200, status, "%v", resp)
	ticketUUID := resp["uuid"].(string)

	cfg := ticketConfig(t, ticketUUID)
	urn := urns.URN(cfg[humansupport.TicketConfigURN].(string))
	assert.Equal(t, int(shopper.URNID), models.GetURNInt(urn, "id"))
	_, _, query, _ := urn.ToParts()
	assert.Contains(t, query, "channel="+string(shopper.Channel.UUID))
	assert.Equal(t, shopper.URN.Identity(), urn.Identity())

	started := humanSupportActions(t)
	require.Len(t, started, 1)
	he := started[0]["metadata"].(map[string]interface{})["human_support_event"].(map[string]interface{})
	assert.Equal(t, "started", he["event"])
	assert.Equal(t, humansupport.EventID(ticketUUID, "started"), he["event_id"])
	assert.Equal(t, string(shopper.Channel.UUID), started[0]["channel_uuid"])
	assert.Equal(t, string(urn), started[0]["urn"])

	var ticketID models.TicketID
	require.NoError(t, db.Get(&ticketID, `SELECT id FROM tickets_ticket WHERE uuid = $1`, ticketUUID))
	loaded, err := models.LoadTickets(ctx, db, []models.TicketID{ticketID})
	require.NoError(t, err)
	ticket := loaded[0]
	assert.Equal(t, humansupport.FormatOccurredAt(ticket.OpenedOn()), he["occurred_at"])

	// it is not a message
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg`).Returns(0)

	// a contact without WWC channel: the ticket opens as always, with no URN recorded and nothing queued
	testsuite.Reset(testsuite.ResetRedis)
	status, resp = open(testdata.Cathy.ID)
	require.Equal(t, 200, status, "%v", resp)
	assert.NotContains(t, ticketConfig(t, resp["uuid"].(string)), humansupport.TicketConfigURN)
	assert.Empty(t, humanSupportActions(t))
}

func TestCloseTicketHumanSupportEnded(t *testing.T) {
	_, rt, db, _ := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)

	shopper := testdata.InsertWWCShopper(db, testdata.Org1, "Shopper")
	defer func() {
		testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
		testdata.DeleteChannel(db, shopper.Channel)
	}()
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	wenichats.SetDB(rt.DB)
	startServer(t)

	wwc := testdata.InsertOpenTicket(db, testdata.Org1, shopper.Contact, testdata.Wenichats, testdata.DefaultTopic, "Help", "11111111-92c2-4906-98dc-e1a9f6b141d2", nil)
	db.MustExec(`UPDATE tickets_ticket SET config = $2 WHERE id = $1`, wwc.ID, fmt.Sprintf(`{"human-support-urn": %q}`, shopper.URN))
	internal := testdata.InsertOpenTicket(db, testdata.Org1, shopper.Contact, testdata.Mailgun, testdata.DefaultTopic, "Help", "17", nil)
	cathy := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Wenichats, testdata.DefaultTopic, "Help", "22222222-92c2-4906-98dc-e1a9f6b141d2", nil)

	closeTickets := func(ids ...models.TicketID) {
		httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
			"https://api.mailgun.net/v3/tickets.rapidpro.io/messages":        {httpx.NewMockResponse(200, nil, `{"id": "<1@tickets.rapidpro.io>", "message": "Queued. Thank you."}`)},
			chatsEngineRooms + "11111111-92c2-4906-98dc-e1a9f6b141d2/close/": {httpx.NewMockResponse(200, nil, `{}`)},
			chatsEngineRooms + "22222222-92c2-4906-98dc-e1a9f6b141d2/close/": {httpx.NewMockResponse(200, nil, `{}`)},
		}))
		body, _ := json.Marshal(map[string]interface{}{"org_id": 1, "user_id": 3, "ticket_ids": ids})
		status, resp := web.PostJSON(t, rt, "/mr/ticket/close", body)
		require.Equal(t, 200, status, string(resp))
	}

	// tickets of other ticketers, or of contacts that are not on a WWC channel, produce nothing
	closeTickets(internal.ID, cathy.ID)
	assert.Empty(t, humanSupportActions(t))

	// the WWC ticket ends its human support, once
	closeTickets(wwc.ID)
	ended := humanSupportActions(t)
	require.Len(t, ended, 1)
	he := ended[0]["metadata"].(map[string]interface{})["human_support_event"].(map[string]interface{})
	assert.Equal(t, "ended", he["event"])
	assert.Equal(t, humansupport.EventID(string(wwc.UUID), "ended"), he["event_id"])
	assert.Equal(t, string(shopper.Channel.UUID), ended[0]["channel_uuid"])
	assert.Equal(t, string(shopper.URN), ended[0]["urn"])

	// closing it again is not a transition
	closeTickets(wwc.ID)
	assert.Len(t, humanSupportActions(t), 1)

	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg`).Returns(0)
}

// fixedUUIDs always generates the same UUID
type fixedUUIDs struct{ id uuids.UUID }

func (g fixedUUIDs) Next() uuids.UUID { return g.id }

func TestOpenTicketRolledBackQueuesNothing(t *testing.T) {
	_, rt, db, _ := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)

	shopper := testdata.InsertWWCShopper(db, testdata.Org1, "Shopper")
	defer func() {
		testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
		testdata.DeleteChannel(db, shopper.Channel)
	}()
	defer httpx.SetRequestor(httpx.DefaultRequestor)
	defer uuids.SetGenerator(uuids.DefaultGenerator)

	wenichats.SetDB(rt.DB)
	startServer(t)

	// a ticket already has the UUID the new ticket will get, so InsertTickets fails and the transaction is undone
	taken := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Mailgun, testdata.DefaultTopic, "Help", "17", nil)
	uuids.SetGenerator(fixedUUIDs{uuids.UUID(taken.UUID)})

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		chatsEngineRooms: {httpx.NewMockResponse(200, nil, `{"uuid":"8ecb1e4a-b457-4645-a161-e2b02ddffa88"}`)},
	}))

	body := fmt.Sprintf(`{"org_id": 1, "contact_id": %d, "ticketer_id": 7, "topic_id": 1, "assignee_id": 0}`, shopper.Contact.ID)
	status, resp := web.PostJSON(t, rt, "/mr/ticket/open", []byte(body))
	assert.Equal(t, 500, status, string(resp))
	assert.Contains(t, string(resp), "error inserting tickets")

	testsuite.AssertQuery(t, db, `SELECT count(*) FROM tickets_ticket WHERE contact_id = $1`, shopper.Contact.ID).Returns(0)
	assert.Empty(t, humanSupportActions(t))
}
