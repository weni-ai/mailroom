package hooks_test

import (
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/mailroom/core/hooks"
	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTicket(t *testing.T, contact *testdata.Contact, ticketer *testdata.Ticketer, config map[string]interface{}) *models.Ticket {
	ctx, _, db, _ := testsuite.Get()

	ticket := models.NewTicket(flows.TicketUUID(uuids.New()), testdata.Org1.ID, contact.ID, ticketer.ID, "", testdata.DefaultTopic.ID, "Help", models.NilUserID, config)
	require.NoError(t, models.InsertTickets(ctx, db, []*models.Ticket{ticket}))
	return ticket
}

func TestEmitHumanSupportStartedHook(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
	rt.Config.HumanSupportAuthorSecret = "test-only-author-secret"

	shopper := testdata.InsertWWCShopper(db, testdata.Org1, "Shopper")
	defer func() {
		testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
		testdata.DeleteChannel(db, shopper.Channel)
	}()

	models.FlushCache()
	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	apply := func(tickets ...*models.Ticket) error {
		args := make([]interface{}, len(tickets))
		for i, tk := range tickets {
			args[i] = tk
		}
		return hooks.EmitHumanSupportStartedHook.Apply(ctx, rt, nil, oa, map[*models.Scene][]interface{}{{}: args})
	}

	wwc := newTicket(t, shopper.Contact, testdata.Wenichats, map[string]interface{}{humansupport.TicketConfigURN: string(shopper.URN)})
	otherTicketer := newTicket(t, shopper.Contact, testdata.Mailgun, map[string]interface{}{humansupport.TicketConfigURN: string(shopper.URN)})
	noWWC := newTicket(t, testdata.Cathy, testdata.Wenichats, nil)

	// only the wenichats ticket of the WWC contact queues its `started`, with the time the ticket was opened
	require.NoError(t, apply(wwc, otherTicketer, noWWC))

	acts := testsuite.CourierQueuedActions(t)
	require.Len(t, acts, 1)
	he := acts[0]["metadata"].(map[string]interface{})["human_support_event"].(map[string]interface{})
	assert.Equal(t, "started", he["event"])
	assert.Equal(t, humansupport.EventID(string(wwc.UUID()), "started"), he["event_id"])
	assert.Equal(t, humansupport.FormatOccurredAt(wwc.OpenedOn()), he["occurred_at"])
	assert.Equal(t, string(shopper.URN), acts[0]["urn"])
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg`).Returns(0)

	// the hook never fails the commit, even when nothing can be queued or saved
	testsuite.Reset(testsuite.ResetRedis)
	good := rt.RP
	rt.RP = &redis.Pool{Dial: func() (redis.Conn, error) {
		return redis.Dial("tcp", "127.0.0.1:1", redis.DialConnectTimeout(200*time.Millisecond))
	}}
	defer func() { rt.RP = good }()

	assert.NoError(t, apply(wwc))
}

func TestEmitHumanSupportStartedOnlyAfterCommit(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
	rt.Config.HumanSupportAuthorSecret = "test-only-author-secret"

	shopper := testdata.InsertWWCShopper(db, testdata.Org1, "Shopper")
	defer func() {
		testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
		testdata.DeleteChannel(db, shopper.Channel)
	}()

	models.FlushCache()
	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	contacts, err := models.LoadContacts(ctx, db, oa, []models.ContactID{shopper.Contact.ID})
	require.NoError(t, err)
	flowContact, err := contacts[0].FlowContact(oa)
	require.NoError(t, err)

	// the ticket is opened inside a transaction, and the hook is attached to the scene as a post-commit hook
	tx, err := db.BeginTxx(ctx, nil)
	require.NoError(t, err)
	ticket := models.NewTicket(flows.TicketUUID(uuids.New()), testdata.Org1.ID, shopper.Contact.ID, testdata.Wenichats.ID, "", testdata.DefaultTopic.ID, "Help", models.NilUserID,
		map[string]interface{}{humansupport.TicketConfigURN: string(shopper.URN)})
	require.NoError(t, models.InsertTickets(ctx, tx, []*models.Ticket{ticket}))

	scene := models.NewSceneForContact(flowContact)
	scene.AppendToEventPostCommitHook(hooks.EmitHumanSupportStartedHook, ticket)

	// while the transaction is open nothing is queued, and if it is undone nothing ever is
	assert.Empty(t, testsuite.CourierQueuedActions(t))
	require.NoError(t, tx.Rollback())
	assert.Empty(t, testsuite.CourierQueuedActions(t))
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM tickets_ticket WHERE uuid = $1`, ticket.UUID()).Returns(0)

	// committed: the post-commit hooks run and the milestone is queued
	tx, err = db.BeginTxx(ctx, nil)
	require.NoError(t, err)
	require.NoError(t, models.InsertTickets(ctx, tx, []*models.Ticket{ticket}))
	require.NoError(t, tx.Commit())
	assert.Empty(t, testsuite.CourierQueuedActions(t), "committing alone doesn't queue: the hook is post-commit")

	tx, err = db.BeginTxx(ctx, nil)
	require.NoError(t, err)
	require.NoError(t, models.ApplyEventPostCommitHooks(ctx, rt, tx, oa, []*models.Scene{scene}))
	require.NoError(t, tx.Commit())
	assert.Len(t, testsuite.CourierQueuedActions(t), 1)
}
