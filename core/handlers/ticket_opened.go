package handlers

import (
	"context"

	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/events"
	"github.com/nyaruka/mailroom/core/hooks"
	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/core/tasks/rabbitmq/publishers"
	sqsPublishers "github.com/nyaruka/mailroom/core/tasks/sqs/publishers"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/services/tickets"

	"github.com/jmoiron/sqlx"
	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"
)

func init() {
	models.RegisterEventHandler(events.TypeTicketOpened, handleTicketOpened)
}

// handleTicketOpened is called for each ticket opened event
func handleTicketOpened(ctx context.Context, rt *runtime.Runtime, tx *sqlx.Tx, oa *models.OrgAssets, scene *models.Scene, e flows.Event) error {
	event := e.(*events.TicketOpenedEvent)

	ticketer := oa.TicketerByUUID(event.Ticket.Ticketer.UUID)
	if ticketer == nil {
		return errors.Errorf("unable to find ticketer with UUID: %s", event.Ticket.Ticketer.UUID)
	}

	var topicID models.TopicID
	if event.Ticket.Topic != nil {
		topic := oa.TopicByUUID(event.Ticket.Topic.UUID)
		if topic == nil {
			return errors.Errorf("unable to find topic with UUID: %s", event.Ticket.Topic.UUID)
		}
		topicID = topic.ID()
	}

	var assigneeID models.UserID
	if event.Ticket.Assignee != nil {
		assignee := oa.UserByEmail(event.Ticket.Assignee.Email)
		if assignee == nil {
			return errors.Errorf("unable to find user with email: %s", event.Ticket.Assignee.Email)
		}
		assigneeID = assignee.ID()
	}

	config := map[string]interface{}{
		"contact-uuid":    scene.Contact().UUID(),
		"contact-display": tickets.GetContactDisplay(oa.Env(), scene.Contact()),
	}

	// a wenichats ticket of a contact that talks through a WWC channel records the URN its human support milestones
	// are addressed to, so both milestones use the same one
	if ticketer.Type() == humansupport.TicketerTypeWenichats {
		if urn := humansupport.SelectWWCURN(oa, scene.Contact().URNs().RawURNs()); urn != urns.NilURN {
			config[humansupport.TicketConfigURN] = string(urn)
		}
	}

	ticket := models.NewTicket(
		event.Ticket.UUID,
		oa.OrgID(),
		scene.ContactID(),
		ticketer.ID(),
		event.Ticket.ExternalID,
		topicID,
		event.Ticket.Body,
		assigneeID,
		config,
	)

	scene.AppendToEventPreCommitHook(hooks.InsertTicketsHook, ticket)
	scene.AppendToEventPostCommitHook(hooks.SendTicketsHistoryHook, ticket)
	scene.AppendToEventPostCommitHook(hooks.EmitHumanSupportStartedHook, ticket)

	publishers.PublishTicketCreated(rt, oa.OrgID(), publishers.TicketRMQMessage{
		UUID:         ticket.UUID(),
		ContactUUID:  scene.ContactUUID(),
		ProjectUUID:  oa.Org().ProjectUUID(),
		TicketerType: string(ticketer.Type()),
		CreatedOn:    event.CreatedOn(),
	})

	// is ab2 if is_multi_agents is true
	isMultiAgents := oa.Org().ConfigBoolValue("is_multi_agents", false)
	if isMultiAgents {
		sqsPublishers.PublishTicketCreated(rt, oa.OrgID(), sqsPublishers.TicketSQSMessage{
			TicketUUID:  uuids.UUID(ticket.UUID()),
			ContactURN:  scene.Contact().PreferredURN().URN().Identity(),
			ProjectUUID: oa.Org().ProjectUUID(),
			ChannelUUID: uuids.UUID(scene.Session().Contact().PreferredChannel().UUID()),
			CreatedOn:   event.CreatedOn(),
		}, sqsPublishers.OriginFlow)
	}

	logrus.WithFields(logrus.Fields{
		"contact_uuid":  scene.ContactUUID(),
		"session_id":    scene.SessionID(),
		"ticket_uuid":   event.Ticket.UUID,
		"ticketer_name": ticketer.Name,
		"ticketer_uuid": ticketer.UUID,
	}).Debug("ticket opened")

	return nil
}
