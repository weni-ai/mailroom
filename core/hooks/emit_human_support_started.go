package hooks

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/runtime"

	"github.com/sirupsen/logrus"
)

// EmitHumanSupportStartedHook is our post-commit hook that queues the `started` human support milestone of the
// tickets opened in a transaction. Being post-commit, it only runs once the ticket is saved as open.
var EmitHumanSupportStartedHook models.EventCommitHook = &emitHumanSupportStartedHook{}

type emitHumanSupportStartedHook struct{}

// Apply queues a `started` milestone for each opened ticket of the wenichats ticketer. It does no I/O for tickets of
// other ticketers. It never returns an error: a milestone that can't be queued is kept as pending, and one that can't
// even be kept is logged, but opening the ticket is not undone nor reported as failed.
func (h *emitHumanSupportStartedHook) Apply(ctx context.Context, rt *runtime.Runtime, tx *sqlx.Tx, oa *models.OrgAssets, scenes map[*models.Scene][]interface{}) error {
	for _, ts := range scenes {
		for _, t := range ts {
			ticket := t.(*models.Ticket)
			if !humansupport.InScopeTicketer(oa, ticket) {
				continue
			}

			if err := humansupport.EmitStarted(ctx, rt, oa, ticket); err != nil {
				logrus.WithFields(logrus.Fields{
					"ticket_uuid": ticket.UUID(),
					"contact_id":  ticket.ContactID(),
				}).WithError(err).Error("error emitting human support started milestone")
			}
		}
	}
	return nil
}
