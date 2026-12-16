package handler

import (
	"context"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"
)

// RunSellerAttendance finishes gap opens and closes inactive seller attendances.
// One pass is safe to run again: an unresolved row stays unresolved when Live Desk is still down.
func RunSellerAttendance(ctx context.Context, rt *runtime.Runtime) error {
	if err := completeSellerGaps(ctx, rt); err != nil {
		logrus.WithError(err).Error("seller attendance gap pass failed")
	}
	if err := closeInactiveSellerAttendances(ctx, rt); err != nil {
		logrus.WithError(err).Error("seller attendance close pass failed")
	}
	return nil
}

func completeSellerGaps(ctx context.Context, rt *runtime.Runtime) error {
	gaps, err := models.ListUnresolvedSellerRooms(ctx, rt.DB)
	if err != nil {
		return err
	}
	for _, gap := range gaps {
		if err := completeSellerGap(ctx, rt, gap); err != nil {
			logrus.WithError(err).WithFields(logrus.Fields{
				"org_id":     gap.OrgID,
				"contact_id": gap.ContactID,
				"channel_id": gap.ChannelID,
				"task_type":  SellerMsgEventType,
			}).Error("seller gap not completed")
		}
	}
	return nil
}

func completeSellerGap(ctx context.Context, rt *runtime.Runtime, gap *models.SellerRoomPending) error {
	oa, err := models.GetOrgAssets(ctx, rt, gap.OrgID)
	if err != nil {
		return err
	}
	contacts, err := models.LoadContacts(ctx, rt.DB, oa, []models.ContactID{gap.ContactID})
	if err != nil {
		return err
	}
	if len(contacts) == 0 || oa.ChannelByID(gap.ChannelID) == nil {
		logrus.WithFields(logrus.Fields{
			"org_id":     gap.OrgID,
			"contact_id": gap.ContactID,
			"channel_id": gap.ChannelID,
			"task_type":  SellerMsgEventType,
		}).Error("seller gap contact or channel is not in the org")
		return models.ResolveSellerRoom(ctx, rt.DB, gap.ID)
	}
	ticketer := oa.TicketerByID(gap.TicketerID)
	_, topic := liveDeskTarget(oa)
	if ticketer == nil || topic == nil || ticketer.Config("sector_uuid") == "" {
		logrus.WithFields(logrus.Fields{
			"org_id":     gap.OrgID,
			"contact_id": gap.ContactID,
			"channel_id": gap.ChannelID,
			"task_type":  SellerMsgEventType,
		}).Error("seller gap has no live desk ticketer")
		return models.ResolveSellerRoom(ctx, rt.DB, gap.ID)
	}

	desk, err := sellerDesk(ctx, rt, ticketer)
	if err != nil {
		return err
	}
	logger := &models.HTTPLogger{}
	defer func() {
		if insertErr := logger.Insert(ctx, rt.DB); insertErr != nil {
			logrus.WithError(insertErr).WithField("org_id", gap.OrgID).Error("error writing live desk http log")
		}
	}()

	occurred := gap.OccurredOn.UTC().Truncate(time.Microsecond)
	roomUUID := string(gap.RoomUUID)
	if roomUUID == "" {
		open, err := models.LoadOpenTicketsForContact(ctx, rt.DB, contacts[0])
		if err != nil {
			return err
		}
		for _, ticket := range open {
			if ticket.TicketerID() == ticketer.ID() && ticket.ExternalID() != "" {
				roomUUID = string(ticket.ExternalID())
				break
			}
		}
		if roomUUID != "" {
			if _, err := models.UpsertSellerRoom(ctx, rt.DB, gap.OrgID, gap.ChannelID, gap.ContactID, ticketer.ID(), roomUUID, occurred); err != nil {
				return err
			}
		}
	}
	if roomUUID == "" {
		ticketUUID := sellerTicketUUID(gap.ChannelID, gap.ContactID, occurred)
		roomUUID, err = desk.OpenSellerRoom(ctx, oa, contacts[0], topic, ticketUUID, "", logger.Ticketer(ticketer))
		if err != nil {
			if errors.Cause(err) == models.ErrLiveDeskBadRequest {
				logrus.WithError(err).WithFields(logrus.Fields{
					"org_id":      gap.OrgID,
					"contact_id":  gap.ContactID,
					"channel_id":  gap.ChannelID,
					"ticket_uuid": ticketUUID,
					"task_type":   SellerMsgEventType,
				}).Error("live desk rejected seller room")
				return models.ResolveSellerRoom(ctx, rt.DB, gap.ID)
			}
			return err
		}
		if _, err := models.UpsertSellerRoom(ctx, rt.DB, gap.OrgID, gap.ChannelID, gap.ContactID, ticketer.ID(), roomUUID, occurred); err != nil {
			return err
		}
	}

	ticketUUID := sellerTicketUUID(gap.ChannelID, gap.ContactID, occurred)
	ticket, err := ensureSellerTicket(ctx, rt, oa, contacts[0], ticketer, topic, ticketUUID, roomUUID)
	if err != nil {
		return err
	}
	if err := postSellerGap(ctx, rt, oa, desk, ticketer, ticket, gap.ChannelID, occurred, logger); err != nil {
		if errors.Cause(err) == models.ErrLiveDeskBadRequest {
			logrus.WithError(err).WithFields(logrus.Fields{
				"org_id":      gap.OrgID,
				"contact_id":  gap.ContactID,
				"channel_id":  gap.ChannelID,
				"ticket_uuid": ticket.UUID(),
				"task_type":   SellerMsgEventType,
			}).Error("live desk rejected seller gap message")
			return models.ResolveSellerRoom(ctx, rt.DB, gap.ID)
		}
		return err
	}
	if err := models.UpdateTicketLastActivity(ctx, rt.DB, []*models.Ticket{ticket}); err != nil {
		return err
	}
	return models.ResolveSellerRoom(ctx, rt.DB, gap.ID)
}

type sectorRule struct {
	enabled bool
	wait    time.Duration
	failed  bool
}

func closeInactiveSellerAttendances(ctx context.Context, rt *runtime.Runtime) error {
	tickets, err := models.LoadOpenSellerAttendances(ctx, rt.DB)
	if err != nil {
		return err
	}
	orgs := map[models.OrgID]*models.OrgAssets{}
	rules := map[string]sectorRule{}
	var rc redis.Conn
	defer func() {
		if rc != nil {
			rc.Close()
		}
	}()

	for _, ticket := range tickets {
		oa, ok := orgs[ticket.OrgID()]
		if !ok {
			oa, err = models.GetOrgAssets(ctx, rt, ticket.OrgID())
			if err != nil {
				logrus.WithError(err).WithField("org_id", ticket.OrgID()).Error("error loading org for seller inactivity")
				continue
			}
			orgs[ticket.OrgID()] = oa
		}
		ticketer := oa.TicketerByID(ticket.TicketerID())
		if ticketer == nil {
			continue
		}
		sectorUUID := ticketer.Config("sector_uuid")
		if sectorUUID == "" {
			continue
		}
		rule, seen := rules[sectorUUID]
		if !seen {
			rule = readSectorRule(ctx, rt, ticketer, sectorUUID)
			rules[sectorUUID] = rule
		}
		if rule.failed || !rule.enabled {
			continue
		}
		if time.Since(ticket.LastActivityOn()) < rule.wait {
			continue
		}
		logger := &models.HTTPLogger{}
		events, err := models.CloseTickets(ctx, rt, oa, models.NilUserID, []*models.Ticket{ticket}, true, false, logger, "")
		if insertErr := logger.Insert(ctx, rt.DB); insertErr != nil {
			logrus.WithError(insertErr).WithField("ticket_uuid", ticket.UUID()).Error("error writing live desk http log")
		}
		if err != nil {
			logrus.WithError(err).WithFields(logrus.Fields{
				"org_id":      ticket.OrgID(),
				"contact_id":  ticket.ContactID(),
				"ticket_uuid": ticket.UUID(),
				"task_type":   SellerMsgEventType,
			}).Error("error closing inactive seller attendance")
			continue
		}
		if rc == nil {
			rc = rt.RP.Get()
		}
		for closed, evt := range events {
			if err := QueueTicketEvent(rc, closed.ContactID(), evt); err != nil {
				logrus.WithError(err).WithField("ticket_uuid", closed.UUID()).Error("error queuing seller attendance close")
			}
		}
	}
	return nil
}

func readSectorRule(ctx context.Context, rt *runtime.Runtime, ticketer *models.Ticketer, sectorUUID string) sectorRule {
	desk, err := sellerDesk(ctx, rt, ticketer)
	if err != nil {
		logrus.WithError(err).WithField("org_id", ticketer.OrgID()).Error("error loading live desk for sector rule")
		return sectorRule{failed: true}
	}
	enabled, wait, err := desk.SectorInactivity(ctx, sectorUUID)
	if err != nil {
		logrus.WithError(err).WithFields(logrus.Fields{
			"org_id":    ticketer.OrgID(),
			"task_type": SellerMsgEventType,
		}).Error("error reading sector inactivity rule")
		return sectorRule{failed: true}
	}
	return sectorRule{enabled: enabled, wait: wait}
}
