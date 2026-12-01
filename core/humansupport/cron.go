package humansupport

import (
	"context"
	"sync"
	"time"

	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/mailroom"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/runtime/metrics"
	"github.com/nyaruka/mailroom/utils/cron"

	"github.com/sirupsen/logrus"
)

const pendingCronName = "human_support_pending"

func init() {
	mailroom.AddInitFunction(startPendingCron)
	mailroom.AddInitFunction(warnIfAuthorSecretMissing)
}

// startPendingCron starts the job that queues again the milestones that could not be queued. The lock of cron.Start
// makes sure only one instance runs it at a time; a milestone queued twice anyway collapses by its event_id.
func startPendingCron(rt *runtime.Runtime, wg *sync.WaitGroup, quit chan bool) error {
	interval := time.Duration(rt.Config.HumanSupportPendingIntervalSeconds) * time.Second

	cron.Start(quit, rt, pendingCronName, interval, false, func() error {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute*2)
		defer cancel()
		return RunPending(ctx, rt, time.Now())
	})
	return nil
}

// warnIfAuthorSecretMissing logs an error once at startup when the secret of the author id is not configured. The
// value of the secret is never logged.
func warnIfAuthorSecretMissing(rt *runtime.Runtime, wg *sync.WaitGroup, quit chan bool) error {
	if rt.Config.HumanSupportAuthorSecret == "" {
		logrus.Error("MAILROOM_HUMAN_SUPPORT_AUTHOR_SECRET is not set: the author of human support messages will have no name and no id")
	}
	return nil
}

// nextAttemptDelay is how long to wait after the n-th failed attempt (n >= 1): the initial backoff doubled for each
// failure, up to the maximum (30, 60, 120, 240, 480, 900, 900 s with the defaults)
func nextAttemptDelay(rt *runtime.Runtime, attempts int) time.Duration {
	delay := time.Duration(rt.Config.HumanSupportPendingBackoffSeconds) * time.Second
	max := time.Duration(rt.Config.HumanSupportPendingBackoffMaxSeconds) * time.Second

	for i := 0; i < attempts; i++ {
		delay *= 2
		if delay >= max {
			return max
		}
	}
	if delay > max {
		return max
	}
	return delay
}

// RunPending is one round of the job: it takes up to HumanSupportPendingBatchSize milestones whose time has come and
// queues them again. It returns an error only if the store itself can't be read.
func RunPending(ctx context.Context, rt *runtime.Runtime, now time.Time) error {
	ids, err := pendingClaimDue(ctx, rt, now, rt.Config.HumanSupportPendingBatchSize)
	if err != nil {
		return err
	}

	for _, eventID := range ids {
		processPending(ctx, rt, eventID, now)
	}

	if size, err := pendingSize(ctx, rt); err == nil {
		metrics.SetHumanSupportPendingSize(size)
	}
	return nil
}

func processPending(ctx context.Context, rt *runtime.Runtime, eventID string, now time.Time) {
	log := logrus.WithField("event_id", eventID)

	raw, err := pendingGet(ctx, rt, eventID)
	if err != nil {
		// transient: the claim lease releases it for a later round
		log.WithField("cause", errorClass(err)).Error("error reading pending human support milestone")
		return
	}
	if raw == nil {
		// the record expired while its index entry stayed
		log.Error("pending human support milestone expired before it could be queued")
		if err := pendingUnindex(ctx, rt, eventID); err != nil {
			log.WithField("cause", errorClass(err)).Error("error removing expired pending human support milestone from the index")
		}
		return
	}

	record, err := parsePending(raw)
	if err != nil {
		// no retry helps with this: keep it for people to look at
		log.WithField("reason", err.Error()).Error("unusable pending human support milestone moved to failed")
		metrics.IncHumanSupportAction(ActionTypeHumanSupportEvent, outcomeFailed)
		if err := pendingMoveToFailed(ctx, rt, eventID, nil, raw, err.Error()); err != nil {
			log.WithField("cause", errorClass(err)).Error("error moving pending human support milestone to failed")
		}
		return
	}

	log = log.WithFields(logrus.Fields{"ticket_uuid": record.TicketUUID, "org_id": record.OrgID, "event": record.Event})

	remove := func(reason string) {
		log.Info(reason)
		metrics.IncHumanSupportAction(ActionTypeHumanSupportEvent, outcomeSkipped)
		if err := pendingRemove(ctx, rt, eventID); err != nil {
			log.WithField("cause", errorClass(err)).Error("error removing pending human support milestone")
		}
	}

	ticket, err := models.LookupTicketByUUID(ctx, rt.DB, flows.TicketUUID(record.TicketUUID))
	if err == nil && ticket == nil {
		remove("pending human support milestone dropped: ticket not found")
		return
	}

	var target *Target
	if err == nil {
		var oa *models.OrgAssets
		oa, err = models.GetOrgAssets(ctx, rt, record.OrgID)
		if err == nil {
			target, err = ResolveTarget(ctx, rt, oa, ticket)
		}
	}
	if err == nil && target == nil {
		remove("pending human support milestone dropped: ticket is out of scope")
		return
	}

	if err == nil {
		err = queueAction(ctx, rt, target, record.Metadata())
	}
	if err == nil {
		log.Info("pending human support milestone queued")
		metrics.IncHumanSupportAction(ActionTypeHumanSupportEvent, outcomeQueued)
		if err := pendingRemove(ctx, rt, eventID); err != nil {
			log.WithField("cause", errorClass(err)).Error("error removing pending human support milestone")
		}
		return
	}

	// transient failure: try again later, or give up after the maximum number of attempts
	record.Attempts++
	record.LastError = errorClass(err)

	if record.Attempts >= rt.Config.HumanSupportPendingMaxAttempts {
		log.WithFields(logrus.Fields{"attempts": record.Attempts, "cause": record.LastError}).Error("pending human support milestone gave up and moved to failed")
		metrics.IncHumanSupportAction(ActionTypeHumanSupportEvent, outcomeFailed)
		if err := pendingMoveToFailed(ctx, rt, eventID, record, nil, "max attempts reached"); err != nil {
			log.WithField("cause", errorClass(err)).Error("error moving pending human support milestone to failed")
		}
		return
	}

	next := now.Add(nextAttemptDelay(rt, record.Attempts))
	log.WithFields(logrus.Fields{"attempts": record.Attempts, "cause": record.LastError}).Warn("pending human support milestone failed again")
	if err := pendingSave(ctx, rt, record, next); err != nil {
		log.WithField("cause", errorClass(err)).Error("error saving pending human support milestone")
	}
}
