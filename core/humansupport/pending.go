package humansupport

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/runtime"

	"github.com/pkg/errors"
)

// Redis keys of the pending milestones (see data-model.md §4)
const (
	pendingKeyPrefix = "human_support:pending:" // string (JSON PendingRecord) with a TTL, one per event_id
	pendingIndexKey  = "human_support:pending"  // ZSET: event_id -> epoch seconds of the next attempt
	failedKey        = "human_support:failed"   // HASH without TTL: event_id -> FailedRecord

	pendingRecordVersion = 1

	// pendingStoreTimeout is the time limit of every operation of the pending store
	pendingStoreTimeout = 2 * time.Second

	// pendingClaimLease is how long a record taken by a run of the job is invisible to other runs
	pendingClaimLease = 5 * time.Minute
)

// PendingRecord is a milestone (started/ended) that could not be queued to courier. It holds no URN, name or e-mail:
// when it is sent again the target is built again from the ticket.
type PendingRecord struct {
	V          int          `json:"v"`
	EventID    string       `json:"event_id"`
	Event      string       `json:"event"`
	TicketUUID string       `json:"ticket_uuid"`
	OrgID      models.OrgID `json:"org_id"`
	OccurredAt string       `json:"occurred_at"`
	Attempts   int          `json:"attempts"`
	LastError  string       `json:"last_error"`
	CreatedAt  string       `json:"created_at"`
}

// Metadata returns the courier action metadata of this milestone
func (r *PendingRecord) Metadata() ActionMetadata {
	return ActionMetadata{
		ActionType: ActionTypeHumanSupportEvent,
		HumanSupportEvent: &HumanSupportEvent{
			EventID:    r.EventID,
			Event:      r.Event,
			OccurredAt: r.OccurredAt,
		},
	}
}

// FailedRecord is what is kept in the failed hash: the record (if it was readable), when and why it was given up
type FailedRecord struct {
	*PendingRecord
	FailedAt string `json:"failed_at"`
	Reason   string `json:"reason"`
	Raw      string `json:"raw,omitempty"` // only for records that could not be read
}

func pendingKey(eventID string) string { return pendingKeyPrefix + eventID }

func epoch(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) }

// withStore runs fn with a redis connection that has a time limit per command
func withStore(ctx context.Context, rt *runtime.Runtime, fn func(rc redis.Conn) error) error {
	ctx, cancel := context.WithTimeout(ctx, pendingStoreTimeout)
	defer cancel()

	rc, err := rt.RP.GetContext(ctx)
	if err != nil {
		return errors.Wrap(err, "error getting redis connection")
	}
	defer rc.Close()

	return fn(timeoutConn{rc, pendingStoreTimeout})
}

// pendingSave stores (or overwrites) the record and schedules its next attempt
func pendingSave(ctx context.Context, rt *runtime.Runtime, record *PendingRecord, next time.Time) error {
	raw, err := json.Marshal(record)
	if err != nil {
		return errors.Wrap(err, "error marshalling pending record")
	}
	ttl := int64(rt.Config.HumanSupportPendingTTLHours) * 3600

	return withStore(ctx, rt, func(rc redis.Conn) error {
		rc.Send("MULTI")
		rc.Send("SET", pendingKey(record.EventID), raw, "EX", ttl)
		rc.Send("ZADD", pendingIndexKey, epoch(next), record.EventID)
		_, err := rc.Do("EXEC")
		return err
	})
}

// pendingRemove deletes the record and its index entry
func pendingRemove(ctx context.Context, rt *runtime.Runtime, eventID string) error {
	return withStore(ctx, rt, func(rc redis.Conn) error {
		rc.Send("MULTI")
		rc.Send("DEL", pendingKey(eventID))
		rc.Send("ZREM", pendingIndexKey, eventID)
		_, err := rc.Do("EXEC")
		return err
	})
}

// pendingMoveToFailed gives the milestone up: it goes to the failed hash (never expires) and leaves the index
func pendingMoveToFailed(ctx context.Context, rt *runtime.Runtime, eventID string, record *PendingRecord, raw []byte, reason string) error {
	failed := &FailedRecord{
		PendingRecord: record,
		FailedAt:      time.Now().UTC().Format(time.RFC3339),
		Reason:        reason,
	}
	if record == nil {
		failed.Raw = string(raw)
	}
	failedJSON, err := json.Marshal(failed)
	if err != nil {
		return errors.Wrap(err, "error marshalling failed record")
	}

	return withStore(ctx, rt, func(rc redis.Conn) error {
		rc.Send("MULTI")
		rc.Send("HSET", failedKey, eventID, failedJSON)
		rc.Send("DEL", pendingKey(eventID))
		rc.Send("ZREM", pendingIndexKey, eventID)
		_, err := rc.Do("EXEC")
		return err
	})
}

// pendingGet returns the raw record, nil if it does not exist (it expired)
func pendingGet(ctx context.Context, rt *runtime.Runtime, eventID string) ([]byte, error) {
	var raw []byte
	err := withStore(ctx, rt, func(rc redis.Conn) error {
		var err error
		raw, err = redis.Bytes(rc.Do("GET", pendingKey(eventID)))
		if err == redis.ErrNil {
			raw, err = nil, nil
		}
		return err
	})
	return raw, err
}

// claimDueScript takes up to `limit` event ids whose next attempt is due and, in the same step, moves their next
// attempt to the lease end so no other run of the job takes them too
var claimDueScript = redis.NewScript(4, `
-- KEYS: [IndexKey, Now, Limit, LeaseEnd]
local ids = redis.call("ZRANGEBYSCORE", KEYS[1], "-inf", KEYS[2], "LIMIT", 0, tonumber(KEYS[3]))
for _, id in ipairs(ids) do
  redis.call("ZADD", KEYS[1], KEYS[4], id)
end
return ids
`)

// pendingClaimDue returns up to `limit` event ids that are due at `now` and holds them for the lease time
func pendingClaimDue(ctx context.Context, rt *runtime.Runtime, now time.Time, limit int) ([]string, error) {
	var ids []string
	err := withStore(ctx, rt, func(rc redis.Conn) error {
		var err error
		ids, err = redis.Strings(claimDueScript.Do(rc, pendingIndexKey, epoch(now), limit, epoch(now.Add(pendingClaimLease))))
		return err
	})
	return ids, err
}

// pendingSize returns the number of milestones waiting in the index
func pendingSize(ctx context.Context, rt *runtime.Runtime) (int, error) {
	var size int
	err := withStore(ctx, rt, func(rc redis.Conn) error {
		var err error
		size, err = redis.Int(rc.Do("ZCARD", pendingIndexKey))
		return err
	})
	return size, err
}

// pendingUnindex removes only the index entry (for a record that expired)
func pendingUnindex(ctx context.Context, rt *runtime.Runtime, eventID string) error {
	return withStore(ctx, rt, func(rc redis.Conn) error {
		_, err := rc.Do("ZREM", pendingIndexKey, eventID)
		return err
	})
}

// parsePending reads a stored record, returning an error for unreadable content or an unknown version
func parsePending(raw []byte) (*PendingRecord, error) {
	record := &PendingRecord{}
	if err := json.Unmarshal(raw, record); err != nil {
		return nil, errors.New("unreadable pending record")
	}
	if record.V != pendingRecordVersion {
		return nil, fmt.Errorf("unknown pending record version %d", record.V)
	}
	if record.EventID == "" || record.TicketUUID == "" {
		return nil, errors.New("incomplete pending record")
	}
	return record, nil
}
