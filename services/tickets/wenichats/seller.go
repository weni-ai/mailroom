package wenichats

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/utils"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/null"
	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"
)

const (
	// liveDeskCallTimeout is the deadline for one Live Desk call. Open already uses this bound for CreateRoom.
	liveDeskCallTimeout = 15 * time.Second
	// sectorPageCap stops a sector list that never ends. A sector past this cap is treated as missing.
	sectorPageCap = 20
)

// OpenSellerRoom creates the room on the default topic queue with no assignee.
// The returned uuid is the Live Desk room. The ticket uuid is the one Mailroom will store.
func (s *service) OpenSellerRoom(ctx context.Context, oa *models.OrgAssets, contact *models.Contact, topic *models.Topic, ticketUUID flows.TicketUUID, contactURN string, logHTTP flows.HTTPLogCallback) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, liveDeskCallTimeout)
	defer cancel()

	room := &RoomRequest{
		Contact:      &Contact{CustomFields: map[string]interface{}{}},
		CustomFields: map[string]interface{}{},
		SectorUUID:   s.sectorUUID,
		QueueUUID:    string(topic.QueueUUID()),
		TicketUUID:   string(ticketUUID),
		CallbackURL: fmt.Sprintf(
			"https://%s/mr/tickets/types/wenichats/event_callback/%s/%s",
			s.rtConfig.Domain,
			s.ticketer.UUID(),
			ticketUUID,
		),
	}
	room.Contact.ExternalID = string(contact.UUID())
	if oa.Env().RedactionPolicy() == envs.RedactionPolicyURNs {
		room.Contact.Name = fmt.Sprintf("%d", int64(null.Int(contact.ID())))
		room.IsAnon = true
	} else {
		room.Contact.Name = contact.Name()
	}
	if contactURN == "" {
		contactURN = firstWhatsAppURN(contact.URNs())
	}
	room.Contact.URN = contactURN
	for _, group := range contact.Groups() {
		room.Contact.Groups = append(room.Contact.Groups, Group{UUID: string(group.UUID()), Name: group.Name()})
	}
	for k, v := range contact.Fields() {
		if v != nil {
			room.CustomFields[k] = v.Text.Render()
		}
	}
	if db != nil {
		ticketer, err := models.LookupTicketerByUUID(ctx, db, s.ticketer.UUID())
		if err != nil {
			return "", errors.Wrap(err, "failed to lookup ticketer")
		}
		if ticketer != nil && ticketer.Config("project_uuid") != "" && ticketer.Config("project_name_origin") != "" {
			room.ProjectInfo = &ProjectInfo{
				ProjectUUID: ticketer.Config("project_uuid"),
				ProjectName: ticketer.Config("project_name_origin"),
			}
		}
	}

	created, trace, err := s.restClient.createRoom(ctx, room)
	if trace != nil {
		logHTTP(flows.NewHTTPLog(trace, flows.HTTPStatusFromCode, s.redactor))
	}
	if err != nil {
		return "", errors.Wrap(classifyLiveDesk(trace, err), "failed to create wenichats room")
	}
	return created.UUID, nil
}

// RecordSellerEcho posts the echo as an incoming room message with no user.
// createdOn is the echo instant. Forward stays on the shopper clock and is not used here.
func (s *service) RecordSellerEcho(ctx context.Context, roomUUID, text string, attachments []utils.Attachment, metadata json.RawMessage, externalID null.String, createdOn time.Time, logHTTP flows.HTTPLogCallback) error {
	ctx, cancel := context.WithTimeout(ctx, liveDeskCallTimeout)
	defer cancel()

	msg := &MessageRequest{
		Room:        roomUUID,
		Attachments: []Attachment{},
		Direction:   "incoming",
		CreatedOn:   createdOn,
		Metadata:    metadata,
	}
	if externalID != null.NullString {
		msg.ExternalID = externalID
	}
	for _, attachment := range attachments {
		msg.Attachments = append(msg.Attachments, Attachment{ContentType: attachment.ContentType(), URL: attachment.URL()})
	}
	if text != "" {
		msg.Text = rewriteMediaLinks(text)
	}

	_, trace, err := s.restClient.createMessage(ctx, msg)
	if trace != nil {
		logHTTP(flows.NewHTTPLog(trace, flows.HTTPStatusFromCode, s.redactor))
	}
	if err != nil {
		return errors.Wrap(classifyLiveDesk(trace, err), "error send message to wenichats")
	}
	return nil
}

type sectorListResponse struct {
	Next    string            `json:"next"`
	Results []json.RawMessage `json:"results"`
}

type sectorInactivity struct {
	Enabled  *bool   `json:"enabled"`
	IsActive *bool   `json:"is_active"`
	Minutes  float64 `json:"minutes"`
	Time     float64 `json:"time"`
	Duration float64 `json:"duration"`
}

type sectorRecord struct {
	UUID           string            `json:"uuid"`
	InactivityRule *sectorInactivity `json:"inactivity_rule"`
}

// SectorInactivity reads the sector list and returns that sector's auto-close.
// A missing or disabled rule returns enabled false. A failed read returns an error so the caller does not close.
func (s *service) SectorInactivity(ctx context.Context, sectorUUID string) (bool, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, liveDeskCallTimeout)
	defer cancel()

	sectors, err := s.restClient.listSectors(ctx)
	if err != nil {
		return false, 0, err
	}
	for _, raw := range sectors {
		var sector sectorRecord
		if err := json.Unmarshal(raw, &sector); err != nil {
			continue
		}
		if sector.UUID != sectorUUID {
			continue
		}
		enabled, wait := inactivityWait(sector.InactivityRule)
		return enabled, wait, nil
	}
	return false, 0, nil
}

func inactivityWait(rule *sectorInactivity) (bool, time.Duration) {
	if rule == nil {
		return false, 0
	}
	var enabled bool
	switch {
	case rule.Enabled != nil:
		enabled = *rule.Enabled
	case rule.IsActive != nil:
		enabled = *rule.IsActive
	default:
		return false, 0
	}
	minutes := rule.Minutes
	if minutes == 0 {
		minutes = rule.Time
	}
	if minutes == 0 {
		minutes = rule.Duration
	}
	if !enabled || minutes <= 0 {
		return false, 0
	}
	return true, time.Duration(minutes * float64(time.Minute))
}

func (c *Client) createRoom(ctx context.Context, room *RoomRequest) (*RoomResponse, *httpx.Trace, error) {
	response := &RoomResponse{}
	trace, err := c.requestContext(ctx, http.MethodPost, c.baseURL+"/rooms/", nil, room, response)
	if err != nil {
		return nil, trace, err
	}
	return response, trace, nil
}

func (c *Client) createMessage(ctx context.Context, msg *MessageRequest) (*MessageResponse, *httpx.Trace, error) {
	response := &MessageResponse{}
	trace, err := c.requestContext(ctx, http.MethodPost, c.baseURL+"/msgs/", nil, msg, response)
	if err != nil {
		return nil, trace, err
	}
	return response, trace, nil
}

func (c *Client) listSectors(ctx context.Context) ([]json.RawMessage, error) {
	next := c.baseURL + "/sectors/"
	var all []json.RawMessage
	for page := 0; page < sectorPageCap && next != ""; page++ {
		response := &sectorListResponse{}
		_, err := c.requestContext(ctx, http.MethodGet, next, nil, nil, response)
		if err != nil {
			return nil, errors.Wrap(err, "error listing wenichats sectors")
		}
		all = append(all, response.Results...)
		next = response.Next
		if page == sectorPageCap-1 && next != "" {
			logrus.WithField("pages", sectorPageCap).Warn("wenichats sector list stopped at page cap")
		}
	}
	return all, nil
}

func classifyLiveDesk(trace *httpx.Trace, err error) error {
	if err == nil || trace == nil || trace.Response == nil {
		return err
	}
	code := trace.Response.StatusCode
	if code >= 400 && code < 500 && code != http.StatusTooManyRequests {
		return errors.Wrap(models.ErrLiveDeskBadRequest, err.Error())
	}
	return err
}

func firstWhatsAppURN(list []urns.URN) string {
	for _, urn := range list {
		if strings.HasPrefix(urn.String(), "whatsapp:") {
			return urn.String()
		}
	}
	if len(list) > 0 {
		return list[0].String()
	}
	return ""
}
