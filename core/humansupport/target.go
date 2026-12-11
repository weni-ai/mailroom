package humansupport

import (
	"context"
	"net/url"

	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/runtime"

	"github.com/pkg/errors"
)

const (
	// TicketerTypeWenichats is the only ticketer type whose tickets produce human support signals
	TicketerTypeWenichats = "wenichats"

	// TicketConfigURN is the key of tickets_ticket.config that holds the full WWC URN (with `channel` and `id`
	// parameters) the milestones of the ticket are addressed to
	TicketConfigURN = "human-support-urn"
)

// Target is where the human support signals of a ticket are queued: the WWC channel and URN of its contact. It only
// lives in memory, the URN is never logged.
type Target struct {
	Org         *models.Org
	Channel     *models.Channel
	ContactID   models.ContactID
	URN         urns.URN
	ProjectUUID string
}

// SelectWWCURN picks the URN a ticket will address its human support milestones to: the first of the candidates
// whose channel is a WWC channel (candidates must be ordered with the preferred URN first, so the preferred URN
// wins when it is WWC). It returns urns.NilURN when there is none.
func SelectWWCURN(oa *models.OrgAssets, candidates []urns.URN) urns.URN {
	// a URN without its id can't address a msg (it is a URN not saved yet), so it is not a candidate
	return selectWWCURN(candidates, func(u urns.URN) bool { return models.GetURNInt(u, "id") > 0 && urnChannelIsWWC(oa, u) })
}

// InScopeTicketer returns whether the ticket belongs to the only ticketer that produces human support signals. It
// does no I/O.
func InScopeTicketer(oa *models.OrgAssets, ticket *models.Ticket) bool {
	ticketer := oa.TicketerByID(ticket.TicketerID())
	return ticketer != nil && ticketer.Type() == TicketerTypeWenichats
}

func selectWWCURN(candidates []urns.URN, isWWC func(urns.URN) bool) urns.URN {
	for _, u := range candidates {
		if u != urns.NilURN && isWWC(u) {
			return compactURN(u)
		}
	}
	return urns.NilURN
}

// compactURN keeps of a contact URN only what a milestone needs: scheme, path, display and the `id` and `channel`
// parameters. Anything else (priority, auth) is left out so it is not copied into the ticket config.
func compactURN(urn urns.URN) urns.URN {
	scheme, path, _, display := urn.ToParts()
	query, err := urn.Query()
	if err != nil {
		return urns.NilURN
	}

	compact := url.Values{}
	for _, key := range []string{"id", "channel"} {
		if v := query.Get(key); v != "" {
			compact.Set(key, v)
		}
	}

	out, err := urns.NewURNFromParts(scheme, path, compact.Encode(), display)
	if err != nil {
		return urns.NilURN
	}
	return out
}

// urnChannelIsWWC returns whether the channel the URN has affinity with exists in the org and is of type WWC
func urnChannelIsWWC(oa *models.OrgAssets, urn urns.URN) bool {
	channel := urnChannel(oa, urn)
	return channel != nil && channel.Type() == models.ChannelTypeWWC
}

// urnChannel returns the channel in the `channel` parameter of the URN, nil if it has none or it is not in the org
func urnChannel(oa *models.OrgAssets, urn urns.URN) *models.Channel {
	query, err := urn.Query()
	if err != nil {
		return nil
	}
	channelUUID := query.Get("channel")
	if channelUUID == "" {
		return nil
	}
	return oa.ChannelByUUID(assets.ChannelUUID(channelUUID))
}

// ResolveTarget decides whether the human support signals apply to the ticket and, if so, where they go. It returns
// nil, nil when the ticket is out of scope (it is not an error), in this order: the ticketer is not wenichats (no
// I/O), the ticket has no WWC URN, the channel is not WWC, the org is suspended, the contact is not active. Nothing
// about the scope comes from a callback body: only the ticket, its org and its contact decide it.
func ResolveTarget(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, ticket *models.Ticket) (*Target, error) {
	if !InScopeTicketer(oa, ticket) {
		return nil, nil
	}

	if oa.Org().Suspended() {
		return nil, nil
	}

	contact, err := models.LoadContactBasic(ctx, rt.DB, oa, ticket.ContactID())
	if err != nil {
		return nil, errors.Wrap(err, "error loading contact")
	}
	if contact == nil || contact.Status() != models.ContactStatusActive {
		return nil, nil
	}

	urn := urns.URN(ticket.Config(TicketConfigURN))
	if urn == urns.NilURN {
		// ticket opened before the URN was recorded: use the only WWC URN of the contact, if there is exactly one
		var wwc []urns.URN
		for _, u := range contact.URNs() {
			if urnChannelIsWWC(oa, u) {
				wwc = append(wwc, u)
			}
		}
		if len(wwc) != 1 {
			return nil, nil
		}
		urn = wwc[0]
	}

	channel := urnChannel(oa, urn)
	if channel == nil || channel.Type() != models.ChannelTypeWWC {
		return nil, nil
	}

	return &Target{
		Org:         oa.Org(),
		Channel:     channel,
		ContactID:   ticket.ContactID(),
		URN:         urn,
		ProjectUUID: string(oa.Org().ProjectUUID()),
	}, nil
}
