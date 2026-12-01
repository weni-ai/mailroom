package humansupport_test

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"

	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pendingStarted makes the started milestone of the ticket pending (the queue fails once) and then fixes the queue
func pendingStarted(t *testing.T, env *testEnv) string {
	env.brokenQueue(t)
	require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, env.ticket))
	env.fixQueue(t)

	eventID := humansupport.EventID(string(env.ticket.UUID()), "started")
	require.NotNil(t, pendingRecord(t, env.rp, eventID))
	return eventID
}

func TestPendingJobRequeuesMilestone(t *testing.T) {
	env := newTestEnv(t)
	eventID := pendingStarted(t, env)

	// not due yet: nothing happens
	require.NoError(t, humansupport.RunPending(env.ctx, env.rt, time.Now()))
	assert.Empty(t, actions(t))
	assert.NotNil(t, pendingRecord(t, env.rp, eventID))

	// the next round after the backoff queues it, with the same event_id and time, and cleans up
	require.NoError(t, humansupport.RunPending(env.ctx, env.rt, time.Now().Add(time.Minute)))

	acts := actions(t)
	require.Len(t, acts, 1)
	he := metadataOf(acts[0])["human_support_event"].(map[string]interface{})
	assert.Equal(t, eventID, he["event_id"])
	assert.Equal(t, "started", he["event"])
	assert.Equal(t, humansupport.FormatOccurredAt(env.ticket.OpenedOn()), he["occurred_at"])
	assert.Equal(t, string(env.shopper.Channel.UUID), acts[0]["channel_uuid"])
	assert.Equal(t, string(env.shopper.URN), acts[0]["urn"])

	assert.Nil(t, pendingRecord(t, env.rp, eventID))
	assert.EqualValues(t, -1, pendingScore(t, env.rp, eventID))
	assert.Empty(t, failedRecords(t, env.rp))
}

func TestPendingJobBackoffAndGivingUp(t *testing.T) {
	env := newTestEnv(t)
	hook := logtest.NewGlobal()
	defer hook.Reset()
	logrus.SetLevel(logrus.DebugLevel)

	eventID := pendingStarted(t, env)
	env.brokenQueue(t) // every attempt fails from now on

	// after the n-th failure the next attempt is 60, 120, 240, 480, 900, 900 and 900 s away
	expected := []time.Duration{60, 120, 240, 480, 900, 900, 900}
	now := time.Now()
	for i, delay := range expected {
		now = now.Add(2 * time.Hour) // always due
		require.NoError(t, humansupport.RunPending(env.ctx, env.rt, now))

		rec := pendingRecord(t, env.rp, eventID)
		require.NotNil(t, rec, "attempt %d", i+1)
		assert.Equal(t, i+1, rec.Attempts)
		assert.EqualValues(t, now.Add(delay*time.Second).Unix(), pendingScore(t, env.rp, eventID), "attempt %d", i+1)
		assert.Empty(t, failedRecords(t, env.rp))
	}

	// the 8th failure gives up: it goes to the failed hash (which never expires) and out of the pending store
	now = now.Add(2 * time.Hour)
	require.NoError(t, humansupport.RunPending(env.ctx, env.rt, now))

	assert.Nil(t, pendingRecord(t, env.rp, eventID))
	assert.EqualValues(t, -1, pendingScore(t, env.rp, eventID))

	failed := failedRecords(t, env.rp)
	require.Len(t, failed, 1)
	var f map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(failed[eventID]), &f))
	assert.Equal(t, eventID, f["event_id"])
	assert.EqualValues(t, 8, f["attempts"])
	assert.Equal(t, "max attempts reached", f["reason"])
	assert.NotEmpty(t, f["failed_at"])
	assert.EqualValues(t, -1, ttlOf(t, env.rp, "human_support:failed"))

	// a log of error with only IDs, never the URN
	var gaveUp *logrus.Entry
	for _, e := range hook.AllEntries() {
		assert.NotContains(t, e.Message, "ext:")
		for _, v := range e.Data {
			assert.NotContains(t, toString(v), string(env.shopper.URN))
			assert.NotContains(t, toString(v), "ext:")
		}
		if e.Level == logrus.ErrorLevel && strings.Contains(e.Message, "gave up") {
			gaveUp = e
		}
	}
	require.NotNil(t, gaveUp, "expected an error log when giving up")
	assert.Equal(t, eventID, gaveUp.Data["event_id"])
	assert.Equal(t, string(env.ticket.UUID()), gaveUp.Data["ticket_uuid"])
}

func toString(v interface{}) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func TestPendingJobUnusableRecordsGoToFailed(t *testing.T) {
	env := newTestEnv(t)

	rc := env.rp.Get()
	defer rc.Close()

	put := func(eventID, raw string) {
		_, err := rc.Do("SET", "human_support:pending:"+eventID, raw, "EX", 3600)
		require.NoError(t, err)
		_, err = rc.Do("ZADD", "human_support:pending", time.Now().Add(-time.Minute).Unix(), eventID)
		require.NoError(t, err)
	}
	put("garbage", "{not json")
	put("future", `{"v":2,"event_id":"future","event":"started","ticket_uuid":"x"}`)

	require.NoError(t, humansupport.RunPending(env.ctx, env.rt, time.Now()))

	failed := failedRecords(t, env.rp)
	require.Len(t, failed, 2)
	assert.Contains(t, failed["garbage"], "unreadable")
	assert.Contains(t, failed["future"], "unknown pending record version 2")
	for _, id := range []string{"garbage", "future"} {
		exists, err := redis.Bool(rc.Do("EXISTS", "human_support:pending:"+id))
		require.NoError(t, err)
		assert.False(t, exists, id)
		assert.EqualValues(t, -1, pendingScore(t, env.rp, id))
	}
	assert.Empty(t, actions(t))
}

func TestPendingJobDropsOutOfScopeAndExpired(t *testing.T) {
	env := newTestEnv(t)
	eventID := pendingStarted(t, env)

	// the contact stopped being active: it is out of scope now, so it is dropped with an info log
	env.db.MustExec(`UPDATE contacts_contact SET status = 'B' WHERE id = $1`, env.shopper.Contact.ID)
	require.NoError(t, humansupport.RunPending(env.ctx, env.rt, time.Now().Add(time.Minute)))
	assert.Nil(t, pendingRecord(t, env.rp, eventID))
	assert.EqualValues(t, -1, pendingScore(t, env.rp, eventID))
	assert.Empty(t, failedRecords(t, env.rp))
	assert.Empty(t, actions(t))
	env.db.MustExec(`UPDATE contacts_contact SET status = 'A' WHERE id = $1`, env.shopper.Contact.ID)

	// an index entry whose record expired is removed and logged as an error
	hook := logtest.NewGlobal()
	defer hook.Reset()
	rc := env.rp.Get()
	defer rc.Close()
	_, err := rc.Do("ZADD", "human_support:pending", time.Now().Add(-time.Minute).Unix(), "expired-event")
	require.NoError(t, err)

	require.NoError(t, humansupport.RunPending(env.ctx, env.rt, time.Now()))
	assert.EqualValues(t, -1, pendingScore(t, env.rp, "expired-event"))

	found := false
	for _, e := range hook.AllEntries() {
		if e.Level == logrus.ErrorLevel && e.Data["event_id"] == "expired-event" {
			found = true
		}
	}
	assert.True(t, found, "expected an error log for the expired record")
}

func TestPendingJobTwoRunsQueueOnce(t *testing.T) {
	env := newTestEnv(t)
	pendingStarted(t, env)

	// two instances running the round at the same time must not queue the same milestone twice
	now := time.Now().Add(time.Minute)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			assert.NoError(t, humansupport.RunPending(env.ctx, env.rt, now))
		}()
	}
	wg.Wait()

	assert.Len(t, actions(t), 1)
}

func TestPendingJobOtherTicketer(t *testing.T) {
	env := newTestEnv(t)

	// a record of a ticket that is gone is dropped
	rc := env.rp.Get()
	defer rc.Close()
	rec := `{"v":1,"event_id":"e1","event":"ended","ticket_uuid":"0b2d2d5c-3b3e-4f6c-8f55-5f1f1c0d0e0e","org_id":1,"occurred_at":"2026-11-03T17:41:47.903Z","attempts":0}`
	_, err := rc.Do("SET", "human_support:pending:e1", rec, "EX", 3600)
	require.NoError(t, err)
	_, err = rc.Do("ZADD", "human_support:pending", time.Now().Add(-time.Minute).Unix(), "e1")
	require.NoError(t, err)

	require.NoError(t, humansupport.RunPending(env.ctx, env.rt, time.Now()))
	assert.Nil(t, pendingRecord(t, env.rp, "e1"))
	assert.Empty(t, failedRecords(t, env.rp))

	// and one of a ticket of another ticketer is out of scope
	other := testdata.InsertOpenTicket(env.db, testdata.Org1, env.shopper.Contact, testdata.Zendesk, testdata.DefaultTopic, "x", "", nil)
	rec2 := `{"v":1,"event_id":"e2","event":"started","ticket_uuid":"` + string(other.UUID) + `","org_id":1,"occurred_at":"2026-11-03T17:41:47.903Z","attempts":0}`
	_, err = rc.Do("SET", "human_support:pending:e2", rec2, "EX", 3600)
	require.NoError(t, err)
	_, err = rc.Do("ZADD", "human_support:pending", time.Now().Add(-time.Minute).Unix(), "e2")
	require.NoError(t, err)
	require.NoError(t, humansupport.RunPending(env.ctx, env.rt, time.Now()))
	assert.Nil(t, pendingRecord(t, env.rp, "e2"))
	assert.Empty(t, testsuite.CourierQueuedMsgs(t))
}
