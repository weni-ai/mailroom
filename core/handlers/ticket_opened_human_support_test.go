package handlers_test

import (
	"encoding/json"
	"testing"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/actions"
	"github.com/nyaruka/mailroom/core/handlers"
	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/services/tickets/wenichats"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTicketOpenedHumanSupport(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)

	// Cathy talks through a WWC channel, Bob doesn't
	wwc := testdata.InsertWWCChannel(db, testdata.Org1, "Shopping Assistant")
	db.MustExec(`UPDATE contacts_contacturn SET channel_id = $2 WHERE contact_id = $1`, testdata.Cathy.ID, wwc.ID)
	models.FlushCache()

	defer func() {
		testsuite.Reset(testsuite.ResetAll)
		testdata.DeleteChannel(db, wwc)
		httpx.SetRequestor(httpx.DefaultRequestor)
	}()

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		"https://chats-engine.dev.cloud.weni.ai/v1/external/rooms/": {
			httpx.NewMockResponse(200, nil, `{"uuid": "8ecb1e4a-b457-4645-a161-e2b02ddffa88"}`),
			httpx.NewMockResponse(200, nil, `{"uuid": "9ecb1e4a-b457-4645-a161-e2b02ddffa88"}`),
		},
	}))
	wenichats.SetDB(rt.DB)

	var cathyURNID models.URNID
	require.NoError(t, db.Get(&cathyURNID, `SELECT id FROM contacts_contacturn WHERE contact_id = $1`, testdata.Cathy.ID))

	openWenichats := func() []flows.Action {
		return []flows.Action{
			actions.NewOpenTicket(
				handlers.NewActionUUID(),
				assets.NewTicketerReference(testdata.Wenichats.UUID, "Weni Chats"),
				assets.NewTopicReference(testdata.SupportTopic.UUID, "Support", ""),
				"Help",
				nil,
				"Ticket",
			),
		}
	}

	handlers.RunTestCases(t, ctx, rt, []handlers.TestCase{
		{
			Actions: handlers.ContactActionMap{
				testdata.Cathy: openWenichats(),
				testdata.Bob:   openWenichats(),
			},
			SQLAssertions: []handlers.SQLAssertion{
				{SQL: "select count(*) from tickets_ticket where ticketer_id = $1", Args: []interface{}{testdata.Wenichats.ID}, Count: 2},
				{ // only the WWC contact has the URN recorded
					SQL:   "select count(*) from tickets_ticket where config::text like '%human-support-urn%'",
					Count: 1,
				},
				{SQL: "select count(*) from msgs_msg where metadata like '%action_type%'", Count: 0},
			},
			Assertions: []handlers.Assertion{
				func(t *testing.T, rt *runtime.Runtime) error {
					var uuid, config string
					require.NoError(t, db.QueryRow(`select uuid, config::text from tickets_ticket where contact_id = $1`, testdata.Cathy.ID).Scan(&uuid, &config))

					parsed := map[string]interface{}{}
					require.NoError(t, json.Unmarshal([]byte(config), &parsed))
					urn := urns.URN(parsed[humansupport.TicketConfigURN].(string))
					assert.Equal(t, int(cathyURNID), models.GetURNInt(urn, "id"))
					_, _, query, _ := urn.ToParts()
					assert.Contains(t, query, "channel="+string(wwc.UUID))

					// `started` is queued once, for the WWC contact only, after the ticket is saved
					acts := testsuite.CourierQueuedActions(t)
					require.Len(t, acts, 1)
					he := acts[0]["metadata"].(map[string]interface{})["human_support_event"].(map[string]interface{})
					assert.Equal(t, "started", he["event"])
					assert.Equal(t, humansupport.EventID(uuid, "started"), he["event_id"])

					// the time is the opened_on that was saved
					var id models.TicketID
					require.NoError(t, db.Get(&id, `select id from tickets_ticket where uuid = $1`, uuid))
					saved, err := models.LoadTickets(ctx, db, []models.TicketID{id})
					require.NoError(t, err)
					assert.Equal(t, humansupport.FormatOccurredAt(saved[0].OpenedOn()), he["occurred_at"])
					assert.Equal(t, string(wwc.UUID), acts[0]["channel_uuid"])
					assert.Equal(t, string(urn), acts[0]["urn"])
					return nil
				},
			},
		},
	})
}
