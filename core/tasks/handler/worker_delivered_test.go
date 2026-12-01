package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/utils"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/core/queue"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"
	"github.com/nyaruka/null"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeWenichats is a double of the wenichats ticket service, so the test controls what Forward answers. (The real
// service can't be imported here: it depends on this package.)
type fakeWenichats struct {
	forwardErr error
	forwarded  int
}

func (f *fakeWenichats) Open(session flows.Session, topic *flows.Topic, body string, assignee *flows.User, logHTTP flows.HTTPLogCallback) (*flows.Ticket, error) {
	return nil, nil
}
func (f *fakeWenichats) Forward(ticket *models.Ticket, msgUUID flows.MsgUUID, text string, attachments []utils.Attachment, metadata json.RawMessage, externalID null.String, logHTTP flows.HTTPLogCallback) error {
	f.forwarded++
	return f.forwardErr
}
func (f *fakeWenichats) Close(tickets []*models.Ticket, logHTTP flows.HTTPLogCallback) error {
	return nil
}
func (f *fakeWenichats) Reopen(tickets []*models.Ticket, logHTTP flows.HTTPLogCallback) error {
	return nil
}
func (f *fakeWenichats) SendHistory(ticket *models.Ticket, contactID models.ContactID, runs []*models.FlowRun, logHTTP flows.HTTPLogCallback) error {
	return nil
}

func deliveredActions(t *testing.T) []map[string]interface{} {
	var out []map[string]interface{}
	for _, a := range testsuite.CourierQueuedActions(t) {
		if _, ok := a["metadata"].(map[string]interface{})["message_status"]; ok {
			out = append(out, a)
		}
	}
	return out
}

func TestDeliveredStatusOnForward(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)

	fake := &fakeWenichats{}
	models.RegisterTicketService("wenichats", func(*runtime.Config, *http.Client, *httpx.RetryConfig, *flows.Ticketer, *models.Ticketer, context.Context, models.Queryer) (models.TicketService, error) {
		return fake, nil
	})

	shopper := testdata.InsertWWCShopper(db, testdata.Org1, "Shopper")
	defer func() {
		testsuite.Reset(testsuite.ResetAll)
		testdata.DeleteChannel(db, shopper.Channel)
	}()

	// the shopper's ticket (config as it is recorded on opening)
	openTicket := func() {
		ref := testdata.InsertOpenTicket(db, testdata.Org1, shopper.Contact, testdata.Wenichats, testdata.DefaultTopic, "Help", string(uuids.New()), nil)
		db.MustExec(`UPDATE tickets_ticket SET config = $2 WHERE id = $1`, ref.ID, fmt.Sprintf(`{"human-support-urn": %q}`, shopper.URN))
	}

	// handle puts a message of the shopper through the handler, as courier would have queued it
	handle := func(externalID null.String) {
		rc := rp.Get()
		defer rc.Close()

		msgUUID := flows.MsgUUID(uuids.New())
		var msgID flows.MsgID
		require.NoError(t, db.Get(&msgID,
			`INSERT INTO msgs_msg(uuid, text, created_on, direction, status, visibility, msg_count, error_count, next_attempt, contact_id, contact_urn_id, org_id, channel_id)
			 VALUES($1, 'Where is my order?', NOW(), 'I', 'P', 'V', 1, 0, NOW(), $2, $3, $4, $5) RETURNING id`,
			msgUUID, shopper.Contact.ID, shopper.URNID, testdata.Org1.ID, shopper.Channel.ID))

		event := &MsgEvent{
			ContactID:     shopper.Contact.ID,
			OrgID:         testdata.Org1.ID,
			ChannelID:     shopper.Channel.ID,
			MsgID:         msgID,
			MsgUUID:       msgUUID,
			MsgExternalID: externalID,
			URN:           shopper.URN,
			URNID:         shopper.URNID,
			Text:          "Where is my order?",
		}
		eventJSON, err := json.Marshal(event)
		require.NoError(t, err)

		task := &queue.Task{Type: MsgEventType, OrgID: int(testdata.Org1.ID), Task: eventJSON}
		require.NoError(t, QueueHandleTask(rc, shopper.Contact.ID, task))
		popped, err := queue.PopNextTask(rc, queue.HandlerQueue)
		require.NoError(t, err)
		require.NoError(t, HandleEvent(ctx, rt, popped))
	}

	reset := func() {
		testsuite.Reset(testsuite.ResetRedis)
		fake.forwarded = 0
		fake.forwardErr = nil
	}

	openTicket()
	models.FlushCache()

	// the message reached the ticket: one `delivered`, addressed to the URN and channel of the message
	handle(null.String("msg_1793195220123_k3j9x2"))
	assert.Equal(t, 1, fake.forwarded)

	acts := deliveredActions(t)
	require.Len(t, acts, 1)
	ms := acts[0]["metadata"].(map[string]interface{})["message_status"].(map[string]interface{})
	assert.Equal(t, "delivered", ms["status"])
	assert.Equal(t, []interface{}{"msg_1793195220123_k3j9x2"}, ms["ids"])
	assert.Equal(t, string(shopper.Channel.UUID), acts[0]["channel_uuid"])
	assert.Equal(t, string(shopper.URN), acts[0]["urn"])
	assert.NotContains(t, ms, "delivered_at")

	// two open tickets that got it: still a single `delivered`
	reset()
	openTicket()
	models.FlushCache()
	handle(null.String("msg_two_tickets"))
	assert.Equal(t, 2, fake.forwarded)
	acts = deliveredActions(t)
	require.Len(t, acts, 1)
	assert.Equal(t, []interface{}{"msg_two_tickets"}, acts[0]["metadata"].(map[string]interface{})["message_status"].(map[string]interface{})["ids"])

	// Forward failed: no `delivered`, and the message is handled as always
	reset()
	fake.forwardErr = fmt.Errorf("chats-engine is down")
	handle(null.String("msg_forward_fails"))
	assert.Equal(t, 2, fake.forwarded)
	assert.Empty(t, deliveredActions(t))

	// no external id, or one out of the format: no `delivered`, but the message is forwarded as always
	for _, id := range []null.String{"", "bad id!", null.String(fmt.Sprintf("%065d", 0))} {
		reset()
		handle(id)
		assert.Equal(t, 2, fake.forwarded, "external id %q", id)
		assert.Empty(t, deliveredActions(t), "external id %q", id)
	}

	// the queue to courier fails: the forward result and the handling of the message are the same
	reset()
	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)
	ch := oa.ChannelByUUID(shopper.Channel.UUID)
	require.NotNil(t, ch)
	rc := rp.Get()
	for _, priority := range []int{0, 1} {
		_, err := rc.Do("SET", fmt.Sprintf("msgs:%s|%d/%d", ch.UUID(), ch.TPS(), priority), "not a sorted set")
		require.NoError(t, err)
	}
	rc.Close()

	handle(null.String("msg_queue_fails"))
	assert.Equal(t, 2, fake.forwarded)
}
