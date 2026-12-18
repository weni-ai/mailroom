// Package generic implements a generic HTTP-based ticketer service.
//
// The contract spoken by this ticketer is documented in
// services/tickets/generic/generic-ticketer-service.md. Any partner that implements the documented
// HTTP endpoints can plug into the platform as a ticketer without requiring
// custom code in Mailroom.
package generic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/utils"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/core/presign"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/null"
	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"
)

const (
	typeGeneric = "generic"

	// Required config
	configBaseURL         = "base_url"
	configAPIToken        = "api_token"
	configWebhookSecret   = "webhook_secret"
	configSkipWebhookHMAC = "skip_webhook_hmac"

	// Optional metadata enrichment for partner-side context
	configProjectUUID = "project_uuid"
	configProjectName = "project_name"

	// Optional per-endpoint route overrides. When empty, DefaultRoutes is used.
	configRouteOpen           = "route_open"
	configRouteForward        = "route_forward"
	configRouteClose          = "route_close"
	configRouteReopen         = "route_reopen"
	configRouteHistory        = "route_history"
	configRouteHistoryMessage = "route_history_message"

	// history_mode controls how conversation history is delivered: "batch"
	// (default) sends HistoryRequest chunks to route_history; "one_by_one"
	// sends MessageRequest payloads to route_history_message (or route_forward).
	configHistoryMode      = "history_mode"
	configHistoryBatchSize = "history_batch_size"

	// Optional Go text/template that renders the History request body for both
	// batch and one_by_one modes. When empty, the standard contracts are sent.
	configHistoryTemplate = "history_template"

	// Optional Go text/template that maps the partner History response JSON
	// into the standard HistoryResponse shape.
	configHistoryResponseTemplate = "history_response_template"

	// Optional Go text/template that renders the Open request body. When empty,
	// the standard OpenRequest JSON contract is sent.
	configOpenTemplate = "open_template"

	// Optional Go text/template that maps the partner Open response JSON into
	// the standard OpenResponse shape (external_id, status, created_at).
	configOpenResponseTemplate = "open_response_template"

	// Optional Go text/template that renders the Forward request body. When
	// empty, the standard MessageRequest JSON contract is sent.
	configForwardTemplate = "forward_template"

	// Optional Go text/template that maps the partner Forward response JSON
	// into the standard MessageResponse shape (message_external_id, status).
	configForwardResponseTemplate = "forward_response_template"

	// Optional Go text/template that renders the Close request body. When
	// empty, the standard CloseRequest JSON contract is sent.
	configCloseTemplate = "close_template"

	// Optional Go text/template that maps the partner Close response JSON
	// into the standard CloseResponse shape (status).
	configCloseResponseTemplate = "close_response_template"

	// Optional Go text/templates for the inbound agent-message webhook
	// (POST .../messages). messages_template maps the partner request body into
	// the standard agent message payload; messages_response_template maps the
	// platform success response into the partner's expected shape.
	configMessagesTemplate         = "messages_template"
	configMessagesResponseTemplate = "messages_response_template"

	// Optional Go text/templates for the inbound close-ticket webhook
	// (POST .../tickets/close). tickets_close_template maps the partner request
	// body into the standard close payload; tickets_close_response_template
	// maps the platform success response into the partner's expected shape.
	configTicketsCloseTemplate         = "tickets_close_template"
	configTicketsCloseResponseTemplate = "tickets_close_response_template"

	// Webhook URL pattern (legacy, kept for compatibility with existing
	// ticketer webhook handlers in Mailroom).
	webhookBasePath = "/mr/tickets/types/" + typeGeneric + "/event_callback"
)

func init() {
	models.RegisterTicketService(typeGeneric, NewService)
}

// skipWebhookHMAC reports whether inbound webhook HMAC verification is
// disabled for this ticketer. Accepts "true", "1" or "yes" (case-insensitive).
func skipWebhookHMAC(config map[string]string) bool {
	return skipWebhookHMACValue(config[configSkipWebhookHMAC])
}

func skipWebhookHMACValue(value string) bool {
	v := strings.TrimSpace(strings.ToLower(value))
	return v == "true" || v == "1" || v == "yes"
}

type service struct {
	rtConfig                *runtime.Config
	db                      models.Queryer
	client                  *Client
	ticketer                *flows.Ticketer
	redactor                utils.Redactor
	projectUUID             string
	projectName             string
	historyMode             string
	historyBatchSize        int
	openTemplate            *template.Template
	openContactFields       []string
	openResponseTemplate    *template.Template
	forwardTemplate         *template.Template
	forwardResponseTemplate *template.Template
	closeTemplate           *template.Template
	closeResponseTemplate   *template.Template
	historyTemplate         *template.Template
	historyResponseTemplate *template.Template
}

// NewService creates a new generic ticket service from the given config map.
// Required keys: base_url, api_token. webhook_secret is required unless
// skip_webhook_hmac is true.
func NewService(rtCfg *runtime.Config, httpClient *http.Client, httpRetries *httpx.RetryConfig, ticketer *flows.Ticketer, model *models.Ticketer, ctx context.Context, db models.Queryer) (models.TicketService, error) {
	config := model.ConfigMap()
	baseURL := strings.TrimSpace(config[configBaseURL])
	apiToken := strings.TrimSpace(config[configAPIToken])
	webhookSecret := strings.TrimSpace(config[configWebhookSecret])
	skipHMAC := skipWebhookHMAC(config)

	if baseURL == "" || apiToken == "" {
		return nil, errors.New("missing base_url, api_token or webhook_secret in generic ticketer config")
	}
	if !skipHMAC && webhookSecret == "" {
		return nil, errors.New("missing base_url, api_token or webhook_secret in generic ticketer config")
	}

	routes := Routes{
		OpenTicket:         config[configRouteOpen],
		ForwardMessage:     config[configRouteForward],
		CloseTicket:        config[configRouteClose],
		ReopenTicket:       config[configRouteReopen],
		SendHistory:        config[configRouteHistory],
		SendHistoryMessage: config[configRouteHistoryMessage],
	}

	var openTmpl *template.Template
	if src := strings.TrimSpace(config[configOpenTemplate]); src != "" {
		var err error
		openTmpl, err = parseOpenTemplate(src)
		if err != nil {
			return nil, err
		}
	}

	var openRespTmpl *template.Template
	if src := strings.TrimSpace(config[configOpenResponseTemplate]); src != "" {
		var err error
		openRespTmpl, err = parseOpenResponseTemplate(src)
		if err != nil {
			return nil, err
		}
	}

	var forwardTmpl *template.Template
	if src := strings.TrimSpace(config[configForwardTemplate]); src != "" {
		var err error
		forwardTmpl, err = parseForwardTemplate(src)
		if err != nil {
			return nil, err
		}
	}

	var forwardRespTmpl *template.Template
	if src := strings.TrimSpace(config[configForwardResponseTemplate]); src != "" {
		var err error
		forwardRespTmpl, err = parseForwardResponseTemplate(src)
		if err != nil {
			return nil, err
		}
	}

	var closeTmpl *template.Template
	if src := strings.TrimSpace(config[configCloseTemplate]); src != "" {
		var err error
		closeTmpl, err = parseCloseTemplate(src)
		if err != nil {
			return nil, err
		}
	}

	var closeRespTmpl *template.Template
	if src := strings.TrimSpace(config[configCloseResponseTemplate]); src != "" {
		var err error
		closeRespTmpl, err = parseCloseResponseTemplate(src)
		if err != nil {
			return nil, err
		}
	}

	var historyTmpl *template.Template
	if src := strings.TrimSpace(config[configHistoryTemplate]); src != "" {
		var err error
		historyTmpl, err = parseHistoryTemplate(src)
		if err != nil {
			return nil, err
		}
	}

	var historyRespTmpl *template.Template
	if src := strings.TrimSpace(config[configHistoryResponseTemplate]); src != "" {
		var err error
		historyRespTmpl, err = parseHistoryResponseTemplate(src)
		if err != nil {
			return nil, err
		}
	}

	redactArgs := []string{apiToken}
	if webhookSecret != "" {
		redactArgs = append(redactArgs, webhookSecret)
	}

	clientOpts := []ClientOption{WithRoutes(routes)}
	refreshOpts, err := ParseTokenRefreshOptions(config)
	if err != nil {
		return nil, err
	}
	if refreshOpts != nil {
		if refreshOpts.RefreshToken != "" {
			redactArgs = append(redactArgs, refreshOpts.RefreshToken)
		}
		if refreshOpts.ClientSecret != "" {
			redactArgs = append(redactArgs, refreshOpts.ClientSecret)
		}
		if refreshOpts.Config.Body != "" {
			redactArgs = append(redactArgs, refreshOpts.Config.Body)
		}
		if db != nil {
			persistCtx := ctx
			if persistCtx == nil {
				persistCtx = context.Background()
			}
			refreshOpts.OnUpdate = func(newAccessToken, newRefreshToken string, expiresAt int64) {
				updates := map[string]string{configAPIToken: newAccessToken}
				if newRefreshToken != "" {
					updates[configRefreshToken] = newRefreshToken
				}
				if expiresAt > 0 {
					updates[configExpiresIn] = strconv.FormatInt(expiresAt, 10)
				}
				if err := model.UpdateConfig(persistCtx, db, updates, nil); err != nil {
					logrus.WithError(err).WithField("ticketer_uuid", model.UUID()).Error("failed to persist generic ticketer oauth tokens after refresh")
				}
			}
		}
		clientOpts = append(clientOpts, WithTokenRefresh(*refreshOpts))
	}

	return &service{
		rtConfig:                rtCfg,
		db:                      db,
		client:                  NewClient(httpClient, httpRetries, baseURL, apiToken, clientOpts...),
		ticketer:                ticketer,
		redactor:                utils.NewRedactor(flows.RedactionMask, redactArgs...),
		projectUUID:             config[configProjectUUID],
		projectName:             config[configProjectName],
		historyMode:             parseHistoryMode(config[configHistoryMode]),
		historyBatchSize:        parseHistoryBatchSize(config[configHistoryBatchSize]),
		openTemplate:            openTmpl,
		openContactFields:       contactFieldKeys(openTmpl),
		openResponseTemplate:    openRespTmpl,
		forwardTemplate:         forwardTmpl,
		forwardResponseTemplate: forwardRespTmpl,
		closeTemplate:           closeTmpl,
		closeResponseTemplate:   closeRespTmpl,
		historyTemplate:         historyTmpl,
		historyResponseTemplate: historyRespTmpl,
	}, nil
}

// Open opens a new ticket on the partner side, mapping Mailroom session +
// topic + assignee into the OpenRequest documented in section 2.1 of the
// spec.
func (s *service) Open(session flows.Session, topic *flows.Topic, body string, assignee *flows.User, logHTTP flows.HTTPLogCallback) (*flows.Ticket, error) {
	ticket := flows.OpenTicket(s.ticketer, topic, body, assignee)
	contact := session.Contact()

	contactDTO := Contact{
		UUID:     string(contact.UUID()),
		Name:     contact.Name(),
		Language: string(contact.Language()),
	}

	// Respect the org-level redaction policy: anonymize the contact name
	// when URNs would otherwise leak identity.
	if session.Environment().RedactionPolicy() == envs.RedactionPolicyURNs {
		contactDTO.Name = fmt.Sprintf("%d", contact.ID())
	}

	if preferred := contact.PreferredURN(); preferred != nil {
		contactDTO.URN = preferred.URN().String()
	} else if urnList := contact.URNs(); len(urnList) > 0 {
		contactDTO.URN = urnList[0].URN().String()
	} else {
		return nil, errors.New("contact has no URNs to open generic ticket with")
	}
	for _, u := range contact.URNs() {
		contactDTO.URNs = append(contactDTO.URNs, u.URN().String())
	}

	if len(s.openContactFields) > 0 {
		contactFields := contact.Fields()
		fields := make(map[string]string, len(s.openContactFields))
		for _, key := range s.openContactFields {
			if fv := contactFields[key]; fv != nil && fv.Value != nil {
				fields[key] = fv.Text.Native()
			} else {
				fields[key] = ""
			}
		}
		contactDTO.Fields = fields
	}

	req := &OpenRequest{
		TicketID: string(ticket.UUID()),
		Contact:  contactDTO,
		Body:     body,
		OpenedAt: dates.Now(),
	}

	if topic != nil {
		req.Topic = &Topic{
			UUID:      string(topic.UUID()),
			Name:      topic.Name(),
			QueueUUID: string(topic.QueueUUID()),
		}
	}
	if assignee != nil {
		req.Assignee = &Assignee{
			Email: assignee.Email(),
			Name:  assignee.Name(),
		}
	}

	req.Metadata = s.buildOpenMetadata(session)

	idempotencyKey := "open-" + string(ticket.UUID())

	var payload interface{} = req
	if s.openTemplate != nil {
		templatedBody, err := renderOpenTemplate(s.openTemplate, req)
		if err != nil {
			return nil, errors.Wrap(err, "error rendering open_template")
		}
		payload = json.RawMessage(templatedBody)
	}

	trace, err := s.client.openTicketRequest(payload, idempotencyKey)
	if trace != nil {
		logHTTP(flows.NewHTTPLog(trace, flows.HTTPStatusFromCode, s.redactor))
	}
	if err != nil {
		// A 409 with an existing external_id in `details` means the partner
		// already has this ticket open from a prior attempt — treat as
		// success and reuse the existing external_id.
		var ce *ClientError
		if errors.As(err, &ce) && ce.StatusCode == http.StatusConflict && len(ce.Details) > 0 {
			existing := &struct {
				ExternalID string `json:"external_id"`
			}{}
			if jsonErr := json.Unmarshal(ce.Details, existing); jsonErr == nil && existing.ExternalID != "" {
				ticket.SetExternalID(existing.ExternalID)
				return ticket, nil
			}
		}
		return nil, errors.Wrap(err, "error opening generic ticket")
	}

	resp, err := s.parseOpenResponse(trace.ResponseBody)
	if err != nil {
		return nil, err
	}

	if resp.ExternalID == "" {
		return nil, errors.New("generic ticketer did not return an external_id")
	}
	ticket.SetExternalID(resp.ExternalID)
	return ticket, nil
}

// parseOpenResponse maps or decodes the partner Open response into OpenResponse.
func (s *service) parseOpenResponse(raw []byte) (*OpenResponse, error) {
	if s.openResponseTemplate != nil {
		resp, err := mapOpenResponse(s.openResponseTemplate, raw)
		if err != nil {
			return nil, errors.Wrap(err, "error mapping open_response_template")
		}
		return resp, nil
	}
	return decodeOpenResponse(raw)
}

// Forward delivers an inbound contact message to the partner over the
// MessageRequest endpoint documented in section 2.2 of the spec.
func (s *service) Forward(ticket *models.Ticket, msgUUID flows.MsgUUID, text string, attachments []utils.Attachment, metadata json.RawMessage, msgExternalID null.String, logHTTP flows.HTTPLogCallback) error {
	externalID := string(ticket.ExternalID())
	if externalID == "" {
		return errors.New("cannot forward message: ticket has no external_id")
	}

	req := &MessageRequest{
		TicketID:   string(ticket.UUID()),
		ExternalID: externalID,
		Direction:  "incoming",
		Sender: Sender{
			Type: "contact",
			ID:   ticket.Config("contact-uuid"),
			Name: ticket.Config("contact-display"),
		},
		SentAt: dates.Now(),
	}

	if string(msgUUID) != "" {
		req.MessageID = string(msgUUID)
	}
	if strings.TrimSpace(text) != "" {
		req.Text = text
	}
	for _, a := range attachments {
		req.Attachments = append(req.Attachments, Attachment{
			ContentType: a.ContentType(),
			URL:         presign.DurableURL(a.URL()),
		})
	}

	req.Metadata = buildForwardMetadata(metadata, msgExternalID)

	// Use the message UUID as the idempotency key when available so retries
	// of the same source message are coalesced on the partner side.
	idempotencyKey := ""
	if string(msgUUID) != "" {
		idempotencyKey = "forward-" + string(msgUUID)
	}

	var payload interface{} = req
	if s.forwardTemplate != nil {
		templatedBody, err := renderForwardTemplate(s.forwardTemplate, req)
		if err != nil {
			return errors.Wrap(err, "error rendering forward_template")
		}
		payload = json.RawMessage(templatedBody)
	}

	trace, err := s.client.forwardMessageRequest(externalID, payload, idempotencyKey)
	if trace != nil {
		logHTTP(flows.NewHTTPLog(trace, flows.HTTPStatusFromCode, s.redactor))
	}
	if err != nil {
		return errors.Wrap(err, "error forwarding message to generic ticketer")
	}

	if _, err := s.parseForwardResponse(trace.ResponseBody); err != nil {
		return err
	}
	return nil
}

// parseForwardResponse maps or decodes the partner Forward response into MessageResponse.
func (s *service) parseForwardResponse(raw []byte) (*MessageResponse, error) {
	if s.forwardResponseTemplate != nil {
		resp, err := mapForwardResponse(s.forwardResponseTemplate, raw)
		if err != nil {
			return nil, errors.Wrap(err, "error mapping forward_response_template")
		}
		return resp, nil
	}
	return decodeForwardResponse(raw)
}

// Close notifies the partner that one or more tickets were closed on the
// platform side. A 409 on any single ticket is treated as already-closed and
// does not abort the loop.
func (s *service) Close(tickets []*models.Ticket, logHTTP flows.HTTPLogCallback) error {
	now := dates.Now()
	for _, t := range tickets {
		externalID := string(t.ExternalID())
		if externalID == "" {
			continue
		}
		req := &CloseRequest{
			TicketID:   string(t.UUID()),
			ExternalID: externalID,
			ClosedBy:   ActorRef{Type: "platform", ID: "system"},
			ClosedAt:   now,
		}
		idempotencyKey := fmt.Sprintf("close-%s-%d", t.UUID(), now.UnixNano())

		var payload interface{} = req
		if s.closeTemplate != nil {
			templatedBody, err := renderCloseTemplate(s.closeTemplate, req)
			if err != nil {
				return errors.Wrapf(err, "error rendering close_template for ticket %s", t.UUID())
			}
			payload = json.RawMessage(templatedBody)
		}

		trace, err := s.client.closeTicketRequest(externalID, payload, idempotencyKey)
		if trace != nil {
			logHTTP(flows.NewHTTPLog(trace, flows.HTTPStatusFromCode, s.redactor))
		}
		if err != nil {
			var ce *ClientError
			if errors.As(err, &ce) && ce.StatusCode == http.StatusConflict {
				continue
			}
			return errors.Wrapf(err, "error closing generic ticket %s", t.UUID())
		}

		if _, err := s.parseCloseResponse(trace.ResponseBody); err != nil {
			return errors.Wrapf(err, "error parsing close response for ticket %s", t.UUID())
		}
	}
	return nil
}

// parseCloseResponse maps or decodes the partner Close response into CloseResponse.
func (s *service) parseCloseResponse(raw []byte) (*CloseResponse, error) {
	if s.closeResponseTemplate != nil {
		resp, err := mapCloseResponse(s.closeResponseTemplate, raw)
		if err != nil {
			return nil, errors.Wrap(err, "error mapping close_response_template")
		}
		return resp, nil
	}
	return decodeCloseResponse(raw)
}

// Reopen notifies the partner that one or more tickets were reopened on the
// platform side.
func (s *service) Reopen(tickets []*models.Ticket, logHTTP flows.HTTPLogCallback) error {
	now := dates.Now()
	for _, t := range tickets {
		externalID := string(t.ExternalID())
		if externalID == "" {
			continue
		}
		req := &ReopenRequest{
			TicketID:   string(t.UUID()),
			ExternalID: externalID,
			ReopenedBy: ActorRef{Type: "platform", ID: "system"},
			ReopenedAt: now,
		}
		idempotencyKey := fmt.Sprintf("reopen-%s-%d", t.UUID(), now.UnixNano())

		trace, err := s.client.ReopenTicket(externalID, req, idempotencyKey)
		if trace != nil {
			logHTTP(flows.NewHTTPLog(trace, flows.HTTPStatusFromCode, s.redactor))
		}
		if err != nil {
			return errors.Wrapf(err, "error reopening generic ticket %s", t.UUID())
		}
	}
	return nil
}

// SendHistory delivers past contact messages to the partner using the configured
// history_mode. With no matching messages, it is a no-op.
func (s *service) SendHistory(ticket *models.Ticket, contactID models.ContactID, runs []*models.FlowRun, logHTTP flows.HTTPLogCallback) error {
	externalID := string(ticket.ExternalID())
	if externalID == "" {
		return errors.New("cannot send history: ticket has no external_id")
	}

	since := resolveHistorySince(ticket, runs)

	cx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	msgs, err := models.SelectContactMessages(cx, s.db, int(contactID), since)
	if err != nil {
		return errors.Wrap(err, "failed to get history messages")
	}
	if len(msgs) == 0 {
		return nil
	}

	contactDTO, err := s.buildHistoryContact(cx, ticket, contactID, msgs)
	if err != nil {
		return err
	}

	historyMsgs := make([]HistoryMessage, 0, len(msgs))
	for _, msg := range msgs {
		historyMsgs = append(historyMsgs, historyMessageFromMsg(msg, contactDTO.UUID))
	}

	baseReq := &HistoryRequest{
		TicketID:   string(ticket.UUID()),
		ExternalID: externalID,
		Contact:    contactDTO,
		Metadata:   s.buildHistoryMetadata(),
	}

	if s.historyMode == historyModeOneByOne {
		return s.sendHistoryOneByOne(ticket, externalID, baseReq, msgs, historyMsgs, logHTTP)
	}
	return s.sendHistoryBatch(externalID, baseReq, historyMsgs, logHTTP)
}

func (s *service) sendHistoryBatch(externalID string, baseReq *HistoryRequest, historyMsgs []HistoryMessage, logHTTP flows.HTTPLogCallback) error {
	batches := chunkHistoryMessages(historyMsgs, s.historyBatchSize)
	for i, batch := range batches {
		req := *baseReq
		req.Messages = batch

		idempotencyKey := fmt.Sprintf("history-%s-%d", baseReq.TicketID, i)

		var trace *httpx.Trace
		var err error
		if s.historyTemplate != nil {
			body, renderErr := renderHistoryTemplate(s.historyTemplate, &req)
			if renderErr != nil {
				return errors.Wrap(renderErr, "error rendering history_template")
			}
			trace, err = s.client.SendHistoryRaw(externalID, body, idempotencyKey)
		} else {
			trace, err = s.client.SendHistory(externalID, &req, idempotencyKey)
		}

		if trace != nil {
			logHTTP(flows.NewHTTPLog(trace, flows.HTTPStatusFromCode, s.redactor))
		}
		if err != nil {
			return errors.Wrapf(err, "error sending history batch %d to generic ticketer", i)
		}

		if _, err := s.parseHistoryResponse(trace.ResponseBody); err != nil {
			return errors.Wrapf(err, "error parsing history response for batch %d", i)
		}
	}
	return nil
}

func (s *service) sendHistoryOneByOne(ticket *models.Ticket, externalID string, baseReq *HistoryRequest, msgs []*models.Msg, historyMsgs []HistoryMessage, logHTTP flows.HTTPLogCallback) error {
	contactUUID := baseReq.Contact.UUID
	contactName := baseReq.Contact.Name

	for i, msg := range msgs {
		historyMsg := historyMsgs[i]
		idempotencyKey := fmt.Sprintf("history-%s-%s", baseReq.TicketID, historyMsg.MessageID)

		var trace *httpx.Trace
		var err error

		if s.historyTemplate != nil {
			ctx := historyOneByOneTemplateContextFrom(baseReq, historyMsg)
			body, renderErr := renderHistoryTemplate(s.historyTemplate, ctx)
			if renderErr != nil {
				return errors.Wrap(renderErr, "error rendering history_template")
			}
			trace, err = s.client.SendHistoryMessageRaw(externalID, body, idempotencyKey)
		} else {
			req := messageRequestFromMsg(ticket, externalID, msg, contactUUID, contactName)
			trace, err = s.client.SendHistoryMessage(externalID, req, idempotencyKey)
		}

		if trace != nil {
			logHTTP(flows.NewHTTPLog(trace, flows.HTTPStatusFromCode, s.redactor))
		}
		if err != nil {
			return errors.Wrapf(err, "error sending history message %s to generic ticketer", historyMsg.MessageID)
		}

		if _, err := s.parseHistoryResponse(trace.ResponseBody); err != nil {
			return errors.Wrapf(err, "error parsing history response for message %s", historyMsg.MessageID)
		}
	}
	return nil
}

// parseHistoryResponse maps or decodes the partner History response into HistoryResponse.
func (s *service) parseHistoryResponse(raw []byte) (*HistoryResponse, error) {
	if s.historyResponseTemplate != nil {
		resp, err := mapHistoryResponse(s.historyResponseTemplate, raw)
		if err != nil {
			return nil, errors.Wrap(err, "error mapping history_response_template")
		}
		return resp, nil
	}
	return decodeHistoryResponse(raw)
}

// buildOpenMetadata gathers the optional metadata block sent on Open. All
// fields are best-effort — missing data is omitted rather than aborting the
// request.
func (s *service) buildOpenMetadata(session flows.Session) map[string]interface{} {
	metadata := map[string]interface{}{}

	if s.projectUUID != "" {
		metadata["project_uuid"] = s.projectUUID
	}
	if s.projectName != "" {
		metadata["project_name"] = s.projectName
	}

	if runs := session.Runs(); len(runs) > 0 && runs[0].Flow() != nil {
		flow := runs[0].Flow()
		metadata["flow"] = map[string]string{
			"uuid": string(flow.UUID()),
			"name": flow.Name(),
		}
	}

	if channel := session.Contact().PreferredChannel(); channel != nil {
		metadata["channel"] = map[string]string{
			"uuid":    string(channel.UUID()),
			"name":    channel.Name(),
			"address": channel.Address(),
		}
	}

	// Inform partner about the platform-side webhook base URL so they don't
	// need to hard-code it. The full per-event URL is base + suffix (see
	// section 4 of the spec).
	if s.rtConfig != nil && s.rtConfig.Domain != "" {
		metadata["webhook_base_url"] = fmt.Sprintf(
			"https://%s%s/%s",
			s.rtConfig.Domain,
			webhookBasePath,
			s.ticketer.UUID(),
		)
	}

	if len(metadata) == 0 {
		return nil
	}
	return metadata
}

// buildForwardMetadata merges Mailroom's per-message metadata blob with the
// source message external_id (when present) into a single map for the partner.
func buildForwardMetadata(raw json.RawMessage, msgExternalID null.String) map[string]interface{} {
	out := map[string]interface{}{}
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	if msgExternalID != null.NullString && string(msgExternalID) != "" {
		out["source_message_external_id"] = string(msgExternalID)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
