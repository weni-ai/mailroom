package humansupport_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/core/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPendingMilestoneWhenCourierQueueFails(t *testing.T) {
	env := newTestEnv(t)
	env.brokenQueue(t)

	start := time.Now()

	// the queue to courier fails but the pending record can be saved: the caller sees no error (US1 scenario 7)
	require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, env.ticket))

	eventID := humansupport.EventID(string(env.ticket.UUID()), "started")
	rec := pendingRecord(t, env.rp, eventID)
	require.NotNil(t, rec)

	assert.Equal(t, 1, rec.V)
	assert.Equal(t, eventID, rec.EventID)
	assert.Equal(t, "started", rec.Event)
	assert.Equal(t, string(env.ticket.UUID()), rec.TicketUUID)
	assert.Equal(t, env.ticket.OrgID(), rec.OrgID)
	assert.Equal(t, humansupport.FormatOccurredAt(env.ticket.OpenedOn()), rec.OccurredAt)
	assert.Equal(t, 0, rec.Attempts)
	assert.NotEmpty(t, rec.LastError)
	assert.NotEmpty(t, rec.CreatedAt)

	// the first attempt is one backoff away (30 s) and the record expires in 24 h
	score := pendingScore(t, env.rp, eventID)
	assert.InDelta(t, start.Add(30*time.Second).Unix(), score, 3)
	assert.InDelta(t, 24*3600, ttlOf(t, env.rp, "human_support:pending:"+eventID), 5)

	// the record never holds the URN, a name or an e-mail: the target is built again from the ticket
	rc := env.rp.Get()
	defer rc.Close()
	raw, err := rc.Do("GET", "human_support:pending:"+eventID)
	require.NoError(t, err)
	assert.NotContains(t, string(raw.([]byte)), "ext:")
	assert.NotContains(t, string(raw.([]byte)), string(env.shopper.Channel.UUID))

	var keys map[string]interface{}
	require.NoError(t, json.Unmarshal(raw.([]byte), &keys))
	assert.ElementsMatch(t, []string{"v", "event_id", "event", "ticket_uuid", "org_id", "occurred_at", "attempts", "last_error", "created_at"}, keysOf(keys))

	// ended works the same way
	env.closeTicket(t)
	require.NoError(t, humansupport.EmitEnded(env.ctx, env.rt, env.oa, env.ticket))
	endedID := humansupport.EventID(string(env.ticket.UUID()), "ended")
	ended := pendingRecord(t, env.rp, endedID)
	require.NotNil(t, ended)
	assert.Equal(t, "ended", ended.Event)
	assert.Equal(t, humansupport.FormatOccurredAt(*env.ticket.ClosedOn()), ended.OccurredAt)

	// nothing reached the courier
	env.fixQueue(t)
	assert.Empty(t, actions(t))
}

func TestPendingMilestoneWhenRedisIsDown(t *testing.T) {
	env := newTestEnv(t)

	// neither the queue nor the pending store can be reached: the failure is reported, never swallowed
	rt := env.deadRedis()
	err := humansupport.EmitEnded(env.ctx, rt, env.oa, closedTicket(t, env))
	assert.Error(t, err)
	assert.Empty(t, actions(t))
}

func closedTicket(t *testing.T, env *testEnv) *models.Ticket {
	env.closeTicket(t)
	return env.ticket
}

func keysOf(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}
