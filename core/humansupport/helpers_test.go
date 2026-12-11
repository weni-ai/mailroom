package humansupport_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/jmoiron/sqlx"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"

	"github.com/stretchr/testify/require"
)

const testAuthorSecret = "test-only-author-secret"

// testEnv is a Wenichats ticket of a contact that talks through a WWC channel
type testEnv struct {
	ctx     context.Context
	rt      *runtime.Runtime
	db      *sqlx.DB
	rp      *redis.Pool
	shopper *testdata.WWCShopper
	ticket  *models.Ticket
	oa      *models.OrgAssets
}

// newTestEnv resets the data and creates a WWC shopper with an open Wenichats ticket, whose config holds the
// human-support-urn as it is recorded when the ticket is opened
func newTestEnv(t *testing.T) *testEnv {
	ctx, rt, db, rp := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
	rt.Config.HumanSupportAuthorSecret = testAuthorSecret

	shopper := testdata.InsertWWCShopper(db, testdata.Org1, "Shopper")
	t.Cleanup(func() {
		testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
		testdata.DeleteChannel(db, shopper.Channel)
	})

	ref := testdata.InsertOpenTicket(db, testdata.Org1, shopper.Contact, testdata.Wenichats, testdata.DefaultTopic, "I need help", "e0fa6b4b-92c2-4906-98dc-e1a9f6b141d2", nil)
	db.MustExec(`UPDATE tickets_ticket SET config = $2 WHERE id = $1`, ref.ID, fmt.Sprintf(`{"human-support-urn": %q}`, shopper.URN))

	env := &testEnv{ctx: ctx, rt: rt, db: db, rp: rp, shopper: shopper}
	env.ticket = ref.Load(db)
	env.refresh(t)
	return env
}

// refresh reloads the org assets (so new channels are seen) and the ticket
func (e *testEnv) refresh(t *testing.T) {
	models.FlushCache()
	oa, err := models.GetOrgAssets(e.ctx, e.rt, testdata.Org1.ID)
	require.NoError(t, err)
	e.oa = oa
}

// closeTicket closes the ticket as the room.update callback does, so it has a closed_on
func (e *testEnv) closeTicket(t *testing.T) {
	_, err := models.CloseTickets(e.ctx, e.rt, e.oa, models.NilUserID, []*models.Ticket{e.ticket}, false, false, &models.HTTPLogger{}, "")
	require.NoError(t, err)
	require.NotNil(t, e.ticket.ClosedOn())
}

// brokenQueue makes queueing to courier fail for the channel (a key of the wrong type) without touching the keys of
// the pending store
func (e *testEnv) brokenQueue(t *testing.T) {
	ch := e.oa.ChannelByUUID(e.shopper.Channel.UUID)
	require.NotNil(t, ch)

	rc := e.rp.Get()
	defer rc.Close()
	for _, priority := range []int{0, 1} {
		_, err := rc.Do("SET", fmt.Sprintf("msgs:%s|%d/%d", ch.UUID(), ch.TPS(), priority), "not a sorted set")
		require.NoError(t, err)
	}
}

// fixQueue removes the keys that broke the queue of the channel
func (e *testEnv) fixQueue(t *testing.T) {
	ch := e.oa.ChannelByUUID(e.shopper.Channel.UUID)
	require.NotNil(t, ch)

	rc := e.rp.Get()
	defer rc.Close()
	for _, priority := range []int{0, 1} {
		_, err := rc.Do("DEL", fmt.Sprintf("msgs:%s|%d/%d", ch.UUID(), ch.TPS(), priority))
		require.NoError(t, err)
	}
}

// deadRedis returns a copy of the runtime whose Redis can't be reached
func (e *testEnv) deadRedis() *runtime.Runtime {
	rt := *e.rt
	rt.RP = &redis.Pool{
		Dial: func() (redis.Conn, error) {
			return redis.Dial("tcp", "127.0.0.1:1", redis.DialConnectTimeout(200*time.Millisecond))
		},
	}
	return &rt
}

// actions returns the actions queued to courier
func actions(t *testing.T) []map[string]interface{} {
	return testsuite.CourierQueuedActions(t)
}

// metadataOf returns the metadata of a queued msg
func metadataOf(m map[string]interface{}) map[string]interface{} {
	return m["metadata"].(map[string]interface{})
}

// pendingRecord reads a pending record straight from Redis, nil if there is none
func pendingRecord(t *testing.T, rp *redis.Pool, eventID string) *humansupport.PendingRecord {
	rc := rp.Get()
	defer rc.Close()

	raw, err := redis.Bytes(rc.Do("GET", "human_support:pending:"+eventID))
	if err == redis.ErrNil {
		return nil
	}
	require.NoError(t, err)

	rec := &humansupport.PendingRecord{}
	require.NoError(t, json.Unmarshal(raw, rec))
	return rec
}

// pendingScore returns the score (epoch seconds of the next attempt) of the event in the index, -1 if it is not there
func pendingScore(t *testing.T, rp *redis.Pool, eventID string) int64 {
	rc := rp.Get()
	defer rc.Close()

	score, err := redis.Int64(rc.Do("ZSCORE", "human_support:pending", eventID))
	if err == redis.ErrNil {
		return -1
	}
	require.NoError(t, err)
	return score
}

func failedRecords(t *testing.T, rp *redis.Pool) map[string]string {
	rc := rp.Get()
	defer rc.Close()

	m, err := redis.StringMap(rc.Do("HGETALL", "human_support:failed"))
	require.NoError(t, err)
	return m
}

func ttlOf(t *testing.T, rp *redis.Pool, key string) int64 {
	rc := rp.Get()
	defer rc.Close()

	ttl, err := redis.Int64(rc.Do("TTL", key))
	require.NoError(t, err)
	return ttl
}

func urnOf(s string) urns.URN { return urns.URN(s) }
