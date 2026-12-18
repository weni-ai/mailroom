package generic_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/assets/static"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/test"
	"github.com/nyaruka/goflow/utils"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/core/presign"
	"github.com/nyaruka/mailroom/services/tickets/generic"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"
	"github.com/nyaruka/null"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	svcBaseURL       = "https://partner.example.com"
	svcAPIToken      = "svc-token"
	svcWebhookSecret = "svc-webhook-secret"
)

// newTicketer returns an in-memory flow ticketer registered as the "generic"
// type. The UUID is fixed so the webhook_base_url metadata field is stable
// across tests.
func newTicketer() *flows.Ticketer {
	return flows.NewTicketer(static.NewTicketer(
		assets.TicketerUUID("11111111-2222-3333-4444-555555555555"),
		"Generic Partner",
		"generic",
	))
}

// newDefaultTopic constructs an in-memory General topic so tests don't need a
// fresh OrgAssets DB query (which depends on the test DB schema being in
// sync with the Go code).
func newDefaultTopic() *flows.Topic {
	return flows.NewTopic(static.NewTopic(
		assets.TopicUUID(testdata.DefaultTopic.UUID),
		"General",
		assets.QueueUUID(""),
	))
}

func newModelTicketer(config map[string]string) *models.Ticketer {
	return models.BuildTicketer(
		models.TicketerID(1),
		assets.TicketerUUID("11111111-2222-3333-4444-555555555555"),
		testdata.Org1.ID,
		"generic",
		"Generic Partner",
		config,
	)
}

func TestNewServiceConfigValidation(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	ticketer := newTicketer()

	cases := []struct {
		name   string
		config map[string]string
	}{
		{"empty config", map[string]string{}},
		{"missing api_token", map[string]string{"base_url": svcBaseURL, "webhook_secret": svcWebhookSecret}},
		{"missing webhook_secret", map[string]string{"base_url": svcBaseURL, "api_token": svcAPIToken}},
		{"missing base_url", map[string]string{"api_token": svcAPIToken, "webhook_secret": svcWebhookSecret}},
		{"whitespace base_url", map[string]string{"base_url": "   ", "api_token": svcAPIToken, "webhook_secret": svcWebhookSecret}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(tc.config), context.Background(), nil)
			assert.EqualError(t, err, "missing base_url, api_token or webhook_secret in generic ticketer config")
		})
	}

	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
	}), context.Background(), nil)
	require.NoError(t, err)
	require.NotNil(t, svc)

	svc, err = generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":          svcBaseURL,
		"api_token":         svcAPIToken,
		"skip_webhook_hmac": "true",
	}), context.Background(), nil)
	require.NoError(t, err)
	require.NotNil(t, svc)

	_, err = generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
		"open_template":  `{"id":"{{.ticket_id"`,
	}), context.Background(), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid open_template")

	_, err = generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":               svcBaseURL,
		"api_token":              svcAPIToken,
		"webhook_secret":         svcWebhookSecret,
		"open_response_template": `{"external_id":"{{.id"`,
	}), context.Background(), nil)
	require.Error(t, err)

	_, err = generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":              svcBaseURL,
		"api_token":             svcAPIToken,
		"webhook_secret":        svcWebhookSecret,
		"token_refresh_enabled": "true",
		"token_refresh_type":    "custom",
	}), context.Background(), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "token_refresh_config")

	_, err = generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":         svcBaseURL,
		"api_token":        svcAPIToken,
		"webhook_secret":   svcWebhookSecret,
		"forward_template": `{"text":"{{.text"`,
	}), context.Background(), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid forward_template")

	_, err = generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":                  svcBaseURL,
		"api_token":                 svcAPIToken,
		"webhook_secret":            svcWebhookSecret,
		"forward_response_template": `{"message_external_id":"{{.id"`,
	}), context.Background(), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid forward_response_template")

	_, err = generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
		"close_template": `{"id":"{{.external_id"`,
	}), context.Background(), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid close_template")

	_, err = generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":                svcBaseURL,
		"api_token":               svcAPIToken,
		"webhook_secret":          svcWebhookSecret,
		"close_response_template": `{"status":"{{.state"`,
	}), context.Background(), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid close_response_template")
}

func TestOpenAndForward(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 30, 0, 0, time.UTC)))

	originalDomain := rt.Config.Domain
	rt.Config.Domain = "mailroom.test"
	defer func() { rt.Config.Domain = originalDomain }()

	// CreateTestSession itself dispatches webhooks via the default requestor,
	// so it must run before we install the mock requestor below.
	session, _, err := test.CreateTestSession("", envs.RedactionPolicyNone)
	require.NoError(t, err)

	defer uuids.SetGenerator(uuids.DefaultGenerator)
	uuids.SetGenerator(uuids.NewSeededGenerator(12345))

	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets": {
			httpx.MockConnectionError,
			httpx.NewMockResponse(201, nil, `{"external_id":"EXT-OPEN-1","status":"open","created_at":"2026-05-20T14:30:01Z"}`),
		},
		svcBaseURL + "/v1/tickets/EXT-OPEN-1/messages": {
			httpx.MockConnectionError,
			httpx.NewMockResponse(202, nil, `{"message_external_id":"MSG-EXT-1","status":"queued"}`),
			httpx.NewMockResponse(202, nil, `{"message_external_id":"MSG-EXT-2","status":"queued"}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
		"project_uuid":   "f0e1d2c3-b4a5-4968-8c7d-9e0f1a2b3c4d",
		"project_name":   "Partner Project",
	}), context.Background(), nil)
	require.NoError(t, err)

	defaultTopic := newDefaultTopic()

	// Open: first attempt returns a connection error and surfaces it.
	logger := &flows.HTTPLogger{}
	_, err = svc.Open(session, defaultTopic, "Need human help", nil, logger.Log)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unable to connect to server")
	assert.Equal(t, 1, len(logger.Logs))

	// Open: second attempt succeeds and external_id is set on the ticket.
	logger = &flows.HTTPLogger{}
	ticket, err := svc.Open(session, defaultTopic, "Need human help", nil, logger.Log)
	require.NoError(t, err)
	require.NotNil(t, ticket)
	assert.Equal(t, "General", ticket.Topic().Name())
	assert.Equal(t, "Need human help", ticket.Body())
	assert.Equal(t, "EXT-OPEN-1", ticket.ExternalID())
	require.Equal(t, 1, len(logger.Logs))

	openLog := logger.Logs[0]
	assert.Contains(t, openLog.Request, "POST /v1/tickets ")
	assert.Contains(t, openLog.Request, "Authorization: Bearer ****************")
	// Go normalizes header names — "X-API-Version" hits the wire as
	// "X-Api-Version".
	assert.Contains(t, openLog.Request, "X-Api-Version: 1")
	assert.Contains(t, openLog.Request, "Idempotency-Key: open-"+string(ticket.UUID()))
	assert.Contains(t, openLog.Request, `"ticket_id":"`+string(ticket.UUID())+`"`)
	assert.Contains(t, openLog.Request, `"body":"Need human help"`)
	assert.Contains(t, openLog.Request, `"project_uuid":"f0e1d2c3-b4a5-4968-8c7d-9e0f1a2b3c4d"`)
	assert.Contains(t, openLog.Request, `"project_name":"Partner Project"`)
	assert.Contains(t, openLog.Request, `"webhook_base_url":"https://mailroom.test/mr/tickets/types/generic/event_callback/11111111-2222-3333-4444-555555555555"`)

	// Forward: connection error
	dbTicket := models.NewTicket(
		ticket.UUID(),
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID, // borrow any existing ticketer id; not persisted
		"EXT-OPEN-1",
		testdata.DefaultTopic.ID,
		"Need human help",
		models.NilUserID,
		map[string]interface{}{
			"contact-uuid":    string(testdata.Cathy.UUID),
			"contact-display": "Cathy",
		},
	)

	logger = &flows.HTTPLogger{}
	err = svc.Forward(dbTicket, flows.MsgUUID("4fa340ae-1fb0-4666-98db-2177fe9bf31c"), "Hello!", nil, nil, null.NullString, logger.Log)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unable to connect to server")

	// Forward: text-only happy path
	logger = &flows.HTTPLogger{}
	err = svc.Forward(dbTicket, flows.MsgUUID("4fa340ae-1fb0-4666-98db-2177fe9bf31c"), "Hello!", nil, nil, null.NullString, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 1, len(logger.Logs))

	fwdLog := logger.Logs[0]
	assert.Contains(t, fwdLog.Request, "POST /v1/tickets/EXT-OPEN-1/messages ")
	assert.Contains(t, fwdLog.Request, "Idempotency-Key: forward-4fa340ae-1fb0-4666-98db-2177fe9bf31c")
	assert.Contains(t, fwdLog.Request, `"direction":"incoming"`)
	assert.Contains(t, fwdLog.Request, `"sender":{"type":"contact","id":"`+string(testdata.Cathy.UUID)+`","name":"Cathy"}`)
	assert.Contains(t, fwdLog.Request, `"text":"Hello!"`)
	assert.NotContains(t, fwdLog.Request, `"attachments":`)

	// Forward: bucket objects use a durable link; external URLs stay as given.
	testsuite.UseDurableLinks(t, "mailroom.test", "current-secret", "media-bucket")
	logger = &flows.HTTPLogger{}
	photo := "https://media-bucket.s3.sa-east-1.amazonaws.com/media/photo.png"
	attachments := []utils.Attachment{
		"image/jpg:https://link.to/image.jpg",
		"audio/ogg:https://link.to/audio.ogg",
		utils.Attachment("image/png:" + photo),
	}
	err = svc.Forward(dbTicket, flows.MsgUUID("c0c0c0c0-d0d0-e0e0-f0f0-010203040506"), "with attach", attachments, nil, null.String("EXT-MSG-99"), logger.Log)
	require.NoError(t, err)
	require.Equal(t, 1, len(logger.Logs))

	fwdLog = logger.Logs[0]
	assert.Contains(t, fwdLog.Request, `"text":"with attach"`)
	assert.Contains(t, fwdLog.Request, `"url":"https://link.to/image.jpg"`)
	assert.Contains(t, fwdLog.Request, `"content_type":"image/jpg"`)
	assert.Contains(t, fwdLog.Request, `"url":"https://link.to/audio.ogg"`)
	assert.Contains(t, fwdLog.Request, `"url":"`+presign.DurableURL(photo)+`"`)
	assert.NotContains(t, fwdLog.Request, "X-Amz-")
	assert.Contains(t, fwdLog.Request, `"source_message_external_id":"EXT-MSG-99"`)
}

func TestOpenAlreadyOpenIsTreatedAsSuccess(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 30, 0, 0, time.UTC)))

	session, _, err := test.CreateTestSession("", envs.RedactionPolicyNone)
	require.NoError(t, err)

	defer uuids.SetGenerator(uuids.DefaultGenerator)
	uuids.SetGenerator(uuids.NewSeededGenerator(54321))
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets": {
			httpx.NewMockResponse(409, nil, `{"error":"ticket_already_open","message":"already exists","details":{"external_id":"EXT-EXIST-7"}}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
	}), context.Background(), nil)
	require.NoError(t, err)

	defaultTopic := newDefaultTopic()

	logger := &flows.HTTPLogger{}
	ticket, err := svc.Open(session, defaultTopic, "Need human help", nil, logger.Log)
	require.NoError(t, err)
	require.NotNil(t, ticket)
	assert.Equal(t, "EXT-EXIST-7", ticket.ExternalID())
}

func TestOpenPartnerError(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 30, 0, 0, time.UTC)))

	session, _, err := test.CreateTestSession("", envs.RedactionPolicyNone)
	require.NoError(t, err)

	defer uuids.SetGenerator(uuids.DefaultGenerator)
	uuids.SetGenerator(uuids.NewSeededGenerator(11111))
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets": {
			httpx.NewMockResponse(422, nil, `{"error":"invalid_topic","message":"unknown topic uuid"}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
	}), context.Background(), nil)
	require.NoError(t, err)

	defaultTopic := newDefaultTopic()

	logger := &flows.HTTPLogger{}
	ticket, err := svc.Open(session, defaultTopic, "Need human help", nil, logger.Log)
	assert.Nil(t, ticket)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "error opening generic ticket")

	var clientErr *generic.ClientError
	require.True(t, errors.As(err, &clientErr))
	assert.Equal(t, 422, clientErr.StatusCode)
	assert.Equal(t, "invalid_topic", clientErr.Code)
}

func TestCloseAndReopen(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 30, 0, 0, time.UTC)))
	defer uuids.SetGenerator(uuids.DefaultGenerator)
	uuids.SetGenerator(uuids.NewSeededGenerator(99999))
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets/EXT-A/close": {
			httpx.NewMockResponse(204, nil, ``),
		},
		svcBaseURL + "/v1/tickets/EXT-B/close": {
			httpx.NewMockResponse(409, nil, `{"error":"already_closed","message":"already closed"}`),
		},
		svcBaseURL + "/v1/tickets/EXT-FAIL/close": {
			httpx.NewMockResponse(500, nil, `{"error":"server_error","message":"boom"}`),
		},
		svcBaseURL + "/v1/tickets/EXT-A/reopen": {
			httpx.NewMockResponse(200, nil, ``),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
	}), context.Background(), nil)
	require.NoError(t, err)

	ticketA := models.NewTicket("88bfa1dc-be33-45c2-b469-294ecb0eba90", testdata.Org1.ID, testdata.Cathy.ID, testdata.RocketChat.ID, "EXT-A", testdata.DefaultTopic.ID, "first", models.NilUserID, nil)
	ticketB := models.NewTicket("645eee60-7e84-4a9e-ade3-4fce01ae28f1", testdata.Org1.ID, testdata.Bob.ID, testdata.RocketChat.ID, "EXT-B", testdata.DefaultTopic.ID, "second", models.NilUserID, nil)
	ticketEmpty := models.NewTicket("8aa8c4bc-9b94-4e3c-9bfe-3bb4b9ea3c61", testdata.Org1.ID, testdata.Bob.ID, testdata.RocketChat.ID, "", testdata.DefaultTopic.ID, "no-ext", models.NilUserID, nil)

	// Close: a happy 204 + a 409 (already closed, ignored) + a ticket with no
	// external_id (skipped silently).
	logger := &flows.HTTPLogger{}
	err = svc.Close([]*models.Ticket{ticketA, ticketB, ticketEmpty}, logger.Log)
	require.NoError(t, err)
	assert.Equal(t, 2, len(logger.Logs)) // empty external_id skips the call

	assert.Contains(t, logger.Logs[0].Request, "POST /v1/tickets/EXT-A/close ")
	assert.Contains(t, logger.Logs[0].Request, `"closed_by":{"type":"platform","id":"system"}`)
	assert.Contains(t, logger.Logs[1].Request, "POST /v1/tickets/EXT-B/close ")

	// Close: a 500 should bubble up as an error after logging.
	ticketFail := models.NewTicket("0f0f0f0f-1111-2222-3333-444444444444", testdata.Org1.ID, testdata.Bob.ID, testdata.RocketChat.ID, "EXT-FAIL", testdata.DefaultTopic.ID, "bad", models.NilUserID, nil)
	logger = &flows.HTTPLogger{}
	err = svc.Close([]*models.Ticket{ticketFail}, logger.Log)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "error closing generic ticket")
	assert.Equal(t, 1, len(logger.Logs))

	// Reopen: happy path
	logger = &flows.HTTPLogger{}
	err = svc.Reopen([]*models.Ticket{ticketA}, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 1, len(logger.Logs))
	assert.Contains(t, logger.Logs[0].Request, "POST /v1/tickets/EXT-A/reopen ")
	assert.Contains(t, logger.Logs[0].Request, `"reopened_by":{"type":"platform","id":"system"}`)
}

func TestCloseWithTemplate(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 50, 0, 0, time.UTC)))
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets/EXT-CLOSE-1/close": {
			httpx.NewMockResponse(200, nil, `{"status":"closed"}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
		"close_template": `{"id":"{{.external_id}}","by":{{json .closed_by}},"at":"{{.closed_at}}"}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	ticket := models.NewTicket(
		"88bfa1dc-be33-45c2-b469-294ecb0eba90",
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-CLOSE-1",
		testdata.DefaultTopic.ID,
		"body",
		models.NilUserID,
		nil,
	)

	logger := &flows.HTTPLogger{}
	err = svc.Close([]*models.Ticket{ticket}, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 1, len(logger.Logs))

	reqBody := logger.Logs[0].Request
	assert.Contains(t, reqBody, `"id":"EXT-CLOSE-1"`)
	assert.Contains(t, reqBody, `"by":{"id":"system","type":"platform"}`)
	assert.Contains(t, reqBody, `"at":"2026-05-20T14:50:00Z"`)
	assert.NotContains(t, reqBody, `"ticket_id":`)
	assert.NotContains(t, reqBody, `"closed_by":`)
}

func TestCloseWithTemplateInvalidJSON(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
		"close_template": `not-json {{.external_id}}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	ticket := models.NewTicket(
		"88bfa1dc-be33-45c2-b469-294ecb0eba90",
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-CLOSE-1",
		testdata.DefaultTopic.ID,
		"body",
		models.NilUserID,
		nil,
	)

	logger := &flows.HTTPLogger{}
	err = svc.Close([]*models.Ticket{ticket}, logger.Log)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "close_template")
	assert.Contains(t, err.Error(), "invalid JSON")
	assert.Equal(t, 0, len(logger.Logs))
}

func TestCloseWithResponseTemplate(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 50, 0, 0, time.UTC)))
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets/EXT-CLOSE-2/close": {
			httpx.NewMockResponse(200, nil, `{"result":{"state":"closed"}}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":                svcBaseURL,
		"api_token":               svcAPIToken,
		"webhook_secret":          svcWebhookSecret,
		"close_template":          `{"id":"{{.external_id}}"}`,
		"close_response_template": `{"status":"{{.result.state}}"}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	ticket := models.NewTicket(
		"88bfa1dc-be33-45c2-b469-294ecb0eba90",
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-CLOSE-2",
		testdata.DefaultTopic.ID,
		"body",
		models.NilUserID,
		nil,
	)

	logger := &flows.HTTPLogger{}
	err = svc.Close([]*models.Ticket{ticket}, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 1, len(logger.Logs))
	assert.Contains(t, logger.Logs[0].Request, `"id":"EXT-CLOSE-2"`)
}

func TestCloseWithResponseTemplateInvalidJSON(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets/EXT-CLOSE-3/close": {
			httpx.NewMockResponse(200, nil, `{"result":{"state":"closed"}}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":                svcBaseURL,
		"api_token":               svcAPIToken,
		"webhook_secret":          svcWebhookSecret,
		"close_response_template": `not-json {{.result.state}}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	ticket := models.NewTicket(
		"88bfa1dc-be33-45c2-b469-294ecb0eba90",
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-CLOSE-3",
		testdata.DefaultTopic.ID,
		"body",
		models.NilUserID,
		nil,
	)

	logger := &flows.HTTPLogger{}
	err = svc.Close([]*models.Ticket{ticket}, logger.Log)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "close_response_template")
	assert.Contains(t, err.Error(), "invalid JSON")
	require.Equal(t, 1, len(logger.Logs))
}

func TestSendHistoryEmptyIsNoop(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(nil))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
	}), ctx, db)
	require.NoError(t, err)

	dbTicket := models.NewTicket("88bfa1dc-be33-45c2-b469-294ecb0eba90", testdata.Org1.ID, testdata.Cathy.ID, testdata.RocketChat.ID, "EXT-X", testdata.DefaultTopic.ID, "x", models.NilUserID, nil)
	logger := &flows.HTTPLogger{}
	err = svc.SendHistory(dbTicket, testdata.Cathy.ID, nil, logger.Log)
	assert.NoError(t, err)
	assert.Equal(t, 0, len(logger.Logs))
}

func TestSendHistoryBatchDefault(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	historyAfter := time.Now().Add(-time.Minute).Format("2006-01-02 15:04:05")
	testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "history in", models.MsgStatusHandled)
	testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "history out", nil, models.MsgStatusSent, false)

	endpoint := svcBaseURL + "/v1/tickets/EXT-HIST/history"
	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		endpoint: {
			httpx.NewMockResponse(200, nil, `{"status":"history_received","messages_received":2}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
	}), ctx, db)
	require.NoError(t, err)

	dbTicket := models.NewTicket(
		"88bfa1dc-be33-45c2-b469-294ecb0eba90",
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-HIST",
		testdata.DefaultTopic.ID,
		`{"history_after":"`+historyAfter+`"}`,
		models.NilUserID,
		map[string]interface{}{
			"contact-uuid":    string(testdata.Cathy.UUID),
			"contact-display": "Cathy",
		},
	)

	logger := &flows.HTTPLogger{}
	err = svc.SendHistory(dbTicket, testdata.Cathy.ID, nil, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 1, len(logger.Logs))
	assert.Contains(t, logger.Logs[0].Request, "POST /v1/tickets/EXT-HIST/history ")
	assert.Contains(t, logger.Logs[0].Request, `"messages":[`)
	assert.Contains(t, logger.Logs[0].Request, `"direction":"incoming"`)
	assert.Contains(t, logger.Logs[0].Request, `"direction":"outgoing"`)
}

func TestSendHistoryOneByOneDefault(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	historyAfter := time.Now().Add(-time.Minute).Format("2006-01-02 15:04:05")
	testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "one in", models.MsgStatusHandled)
	testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "one out", nil, models.MsgStatusSent, false)

	msgEndpoint := svcBaseURL + "/v1/tickets/EXT-ONE/messages"
	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		msgEndpoint: {
			httpx.NewMockResponse(200, nil, `{"message_external_id":"x","status":"received"}`),
			httpx.NewMockResponse(200, nil, `{"message_external_id":"y","status":"received"}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
		"history_mode":   "one_by_one",
	}), ctx, db)
	require.NoError(t, err)

	dbTicket := models.NewTicket(
		"88bfa1dc-be33-45c2-b469-294ecb0eba90",
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-ONE",
		testdata.DefaultTopic.ID,
		`{"history_after":"`+historyAfter+`"}`,
		models.NilUserID,
		map[string]interface{}{
			"contact-uuid":    string(testdata.Cathy.UUID),
			"contact-display": "Cathy",
		},
	)

	logger := &flows.HTTPLogger{}
	err = svc.SendHistory(dbTicket, testdata.Cathy.ID, nil, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 2, len(logger.Logs))
	assert.Contains(t, logger.Logs[0].Request, "POST /v1/tickets/EXT-ONE/messages ")
	assert.Contains(t, logger.Logs[0].Request, `"text":"one in"`)
	assert.Contains(t, logger.Logs[1].Request, `"text":"one out"`)
	assert.Contains(t, logger.Logs[1].Request, `"direction":"outgoing"`)
}

func TestSendHistoryBatchSize(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	historyAfter := time.Now().Add(-time.Minute).Format("2006-01-02 15:04:05")
	testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "batch 1", models.MsgStatusHandled)
	testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "batch 2", nil, models.MsgStatusSent, false)

	endpoint := svcBaseURL + "/v1/tickets/EXT-BATCH/history"
	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		endpoint: {
			httpx.NewMockResponse(200, nil, `{"status":"history_received","messages_received":1}`),
			httpx.NewMockResponse(200, nil, `{"status":"history_received","messages_received":1}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":           svcBaseURL,
		"api_token":          svcAPIToken,
		"webhook_secret":     svcWebhookSecret,
		"history_batch_size": "1",
	}), ctx, db)
	require.NoError(t, err)

	dbTicket := models.NewTicket(
		"88bfa1dc-be33-45c2-b469-294ecb0eba90",
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-BATCH",
		testdata.DefaultTopic.ID,
		`{"history_after":"`+historyAfter+`"}`,
		models.NilUserID,
		map[string]interface{}{
			"contact-uuid":    string(testdata.Cathy.UUID),
			"contact-display": "Cathy",
		},
	)

	logger := &flows.HTTPLogger{}
	err = svc.SendHistory(dbTicket, testdata.Cathy.ID, nil, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 2, len(logger.Logs))
}

func TestSendHistoryWithTemplate(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	historyAfter := time.Now().Add(-time.Minute).Format("2006-01-02 15:04:05")
	testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "tmpl in", models.MsgStatusHandled)

	endpoint := svcBaseURL + "/v1/tickets/EXT-TMPL/history"
	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		endpoint: {
			httpx.NewMockResponse(200, nil, `{"status":"history_received","messages_received":1}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":         svcBaseURL,
		"api_token":        svcAPIToken,
		"webhook_secret":   svcWebhookSecret,
		"history_template": `{"ticket":"{{.ticket_id}}","items":{{len .messages}}}`,
	}), ctx, db)
	require.NoError(t, err)

	dbTicket := models.NewTicket(
		"88bfa1dc-be33-45c2-b469-294ecb0eba90",
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-TMPL",
		testdata.DefaultTopic.ID,
		`{"history_after":"`+historyAfter+`"}`,
		models.NilUserID,
		map[string]interface{}{
			"contact-uuid":    string(testdata.Cathy.UUID),
			"contact-display": "Cathy",
		},
	)

	logger := &flows.HTTPLogger{}
	err = svc.SendHistory(dbTicket, testdata.Cathy.ID, nil, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 1, len(logger.Logs))
	assert.Contains(t, logger.Logs[0].Request, `"ticket":"88bfa1dc-be33-45c2-b469-294ecb0eba90"`)
	assert.Contains(t, logger.Logs[0].Request, `"items":1`)
}

func TestSendHistoryCustomRouteMessage(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	historyAfter := time.Now().Add(-time.Minute).Format("2006-01-02 15:04:05")
	testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "custom in", models.MsgStatusHandled)

	customEndpoint := svcBaseURL + "/api/conversations/EXT-CUSTOM/history-msg"
	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		customEndpoint: {
			httpx.NewMockResponse(200, nil, `{"message_external_id":"x","status":"received"}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":              svcBaseURL,
		"api_token":             svcAPIToken,
		"webhook_secret":        svcWebhookSecret,
		"history_mode":          "one_by_one",
		"route_history_message": "/api/conversations/{external_id}/history-msg",
	}), ctx, db)
	require.NoError(t, err)

	dbTicket := models.NewTicket(
		"88bfa1dc-be33-45c2-b469-294ecb0eba90",
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-CUSTOM",
		testdata.DefaultTopic.ID,
		`{"history_after":"`+historyAfter+`"}`,
		models.NilUserID,
		map[string]interface{}{
			"contact-uuid":    string(testdata.Cathy.UUID),
			"contact-display": "Cathy",
		},
	)

	logger := &flows.HTTPLogger{}
	err = svc.SendHistory(dbTicket, testdata.Cathy.ID, nil, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 1, len(logger.Logs))
	assert.Contains(t, logger.Logs[0].Request, "POST /api/conversations/EXT-CUSTOM/history-msg ")
}

func TestCustomRoutesThroughConfig(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 30, 0, 0, time.UTC)))

	session, _, err := test.CreateTestSession("", envs.RedactionPolicyNone)
	require.NoError(t, err)

	defer uuids.SetGenerator(uuids.DefaultGenerator)
	uuids.SetGenerator(uuids.NewSeededGenerator(22222))
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/api/conversations": {
			httpx.NewMockResponse(201, nil, `{"external_id":"EXT-ROUTE-1","status":"open","created_at":"2026-05-20T14:30:00Z"}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
		"route_open":     "/api/conversations",
	}), context.Background(), nil)
	require.NoError(t, err)

	defaultTopic := newDefaultTopic()

	logger := &flows.HTTPLogger{}
	ticket, err := svc.Open(session, defaultTopic, "test", nil, logger.Log)
	require.NoError(t, err)
	require.NotNil(t, ticket)
	assert.Equal(t, "EXT-ROUTE-1", ticket.ExternalID())
	require.Equal(t, 1, len(logger.Logs))
	assert.Contains(t, logger.Logs[0].Request, "POST /api/conversations ")
}

func TestOpenWithTemplate(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 30, 0, 0, time.UTC)))

	session, _, err := test.CreateTestSession("", envs.RedactionPolicyNone)
	require.NoError(t, err)

	defer uuids.SetGenerator(uuids.DefaultGenerator)
	uuids.SetGenerator(uuids.NewSeededGenerator(33333))
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets": {
			httpx.NewMockResponse(201, nil, `{"external_id":"EXT-TMPL-1","status":"open","created_at":"2026-05-20T14:30:00Z"}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
		"open_template":  `{"id":"{{.ticket_id}}","customer":{{json .contact}},"subject":"{{.body}}"}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	logger := &flows.HTTPLogger{}
	ticket, err := svc.Open(session, newDefaultTopic(), "Need human help", nil, logger.Log)
	require.NoError(t, err)
	require.NotNil(t, ticket)
	assert.Equal(t, "EXT-TMPL-1", ticket.ExternalID())
	require.Equal(t, 1, len(logger.Logs))

	reqBody := logger.Logs[0].Request
	assert.Contains(t, reqBody, `"id":"`+string(ticket.UUID())+`"`)
	assert.Contains(t, reqBody, `"subject":"Need human help"`)
	assert.Contains(t, reqBody, `"customer":`)
	assert.NotContains(t, reqBody, `"ticket_id":`)
	assert.NotContains(t, reqBody, `"fields"`)
}

func TestOpenWithTemplateInvalidJSON(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	session, _, err := test.CreateTestSession("", envs.RedactionPolicyNone)
	require.NoError(t, err)

	defer uuids.SetGenerator(uuids.DefaultGenerator)
	uuids.SetGenerator(uuids.NewSeededGenerator(44444))
	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
		"open_template":  `not-json {{.ticket_id}}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	logger := &flows.HTTPLogger{}
	_, err = svc.Open(session, newDefaultTopic(), "test", nil, logger.Log)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "open_template")
	assert.Contains(t, err.Error(), "invalid JSON")
	assert.Equal(t, 0, len(logger.Logs))
}

func TestOpenWithResponseTemplate(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 30, 0, 0, time.UTC)))

	session, _, err := test.CreateTestSession("", envs.RedactionPolicyNone)
	require.NoError(t, err)

	defer uuids.SetGenerator(uuids.DefaultGenerator)
	uuids.SetGenerator(uuids.NewSeededGenerator(55555))
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets": {
			httpx.NewMockResponse(201, nil, `{"data":{"id":"EXT-MAPPED-1","state":"open","created":"2026-05-20T14:30:03Z"}}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":               svcBaseURL,
		"api_token":              svcAPIToken,
		"webhook_secret":         svcWebhookSecret,
		"open_template":          `{"id":"{{.ticket_id}}","subject":"{{.body}}"}`,
		"open_response_template": `{"external_id":"{{.data.id}}","status":"{{.data.state}}","created_at":"{{.data.created}}"}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	logger := &flows.HTTPLogger{}
	ticket, err := svc.Open(session, newDefaultTopic(), "Need help", nil, logger.Log)
	require.NoError(t, err)
	require.NotNil(t, ticket)
	assert.Equal(t, "EXT-MAPPED-1", ticket.ExternalID())
	require.Equal(t, 1, len(logger.Logs))
	assert.Contains(t, logger.Logs[0].Request, `"subject":"Need help"`)
}

func TestOpenWithResponseTemplateMissingExternalID(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	session, _, err := test.CreateTestSession("", envs.RedactionPolicyNone)
	require.NoError(t, err)

	defer uuids.SetGenerator(uuids.DefaultGenerator)
	uuids.SetGenerator(uuids.NewSeededGenerator(66666))
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets": {
			httpx.NewMockResponse(201, nil, `{"data":{"id":""}}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":               svcBaseURL,
		"api_token":              svcAPIToken,
		"webhook_secret":         svcWebhookSecret,
		"open_response_template": `{"external_id":"{{.data.id}}","status":"open"}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	logger := &flows.HTTPLogger{}
	_, err = svc.Open(session, newDefaultTopic(), "test", nil, logger.Log)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "did not return an external_id")
}

func TestForwardWithTemplate(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 30, 0, 0, time.UTC)))

	defer uuids.SetGenerator(uuids.DefaultGenerator)
	uuids.SetGenerator(uuids.NewSeededGenerator(77777))
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets/EXT-FWD-1/messages": {
			httpx.NewMockResponse(200, nil, `{"message_external_id":"MSG-TMPL-1","status":"received"}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":         svcBaseURL,
		"api_token":        svcAPIToken,
		"webhook_secret":   svcWebhookSecret,
		"forward_template": `{"ticket":"{{.external_id}}","from":{{json .sender}},"body":"{{.text}}","msg_id":"{{.message_id}}"}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	dbTicket := models.NewTicket(
		flows.TicketUUID("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"),
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-FWD-1",
		testdata.DefaultTopic.ID,
		"body",
		models.NilUserID,
		map[string]interface{}{
			"contact-uuid":    string(testdata.Cathy.UUID),
			"contact-display": "Cathy",
		},
	)

	logger := &flows.HTTPLogger{}
	err = svc.Forward(dbTicket, flows.MsgUUID("4fa340ae-1fb0-4666-98db-2177fe9bf31c"), "Hello templated!", nil, nil, null.NullString, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 1, len(logger.Logs))

	reqBody := logger.Logs[0].Request
	assert.Contains(t, reqBody, `"ticket":"EXT-FWD-1"`)
	assert.Contains(t, reqBody, `"body":"Hello templated!"`)
	assert.Contains(t, reqBody, `"msg_id":"4fa340ae-1fb0-4666-98db-2177fe9bf31c"`)
	assert.Contains(t, reqBody, `"from":`)
	assert.NotContains(t, reqBody, `"ticket_id":`)
	assert.NotContains(t, reqBody, `"direction":`)
}

func TestForwardWithTemplateInvalidJSON(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":         svcBaseURL,
		"api_token":        svcAPIToken,
		"webhook_secret":   svcWebhookSecret,
		"forward_template": `not-json {{.text}}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	dbTicket := models.NewTicket(
		flows.TicketUUID("aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"),
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-FWD-1",
		testdata.DefaultTopic.ID,
		"body",
		models.NilUserID,
		map[string]interface{}{
			"contact-uuid":    string(testdata.Cathy.UUID),
			"contact-display": "Cathy",
		},
	)

	logger := &flows.HTTPLogger{}
	err = svc.Forward(dbTicket, flows.MsgUUID("4fa340ae-1fb0-4666-98db-2177fe9bf31c"), "Hello", nil, nil, null.NullString, logger.Log)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "forward_template")
	assert.Contains(t, err.Error(), "invalid JSON")
	assert.Equal(t, 0, len(logger.Logs))
}

func TestForwardWithResponseTemplate(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 30, 0, 0, time.UTC)))

	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets/EXT-FWD-2/messages": {
			httpx.NewMockResponse(200, nil, `{"result":{"id":"MSG-MAPPED-1","state":"received"}}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":                  svcBaseURL,
		"api_token":                 svcAPIToken,
		"webhook_secret":            svcWebhookSecret,
		"forward_template":          `{"ticket":"{{.external_id}}","body":"{{.text}}"}`,
		"forward_response_template": `{"message_external_id":"{{.result.id}}","status":"{{.result.state}}"}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	dbTicket := models.NewTicket(
		flows.TicketUUID("bbbbbbbb-cccc-dddd-eeee-ffffffffffff"),
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-FWD-2",
		testdata.DefaultTopic.ID,
		"body",
		models.NilUserID,
		map[string]interface{}{
			"contact-uuid":    string(testdata.Cathy.UUID),
			"contact-display": "Cathy",
		},
	)

	logger := &flows.HTTPLogger{}
	err = svc.Forward(dbTicket, flows.MsgUUID("4fa340ae-1fb0-4666-98db-2177fe9bf31c"), "Hello mapped!", nil, nil, null.NullString, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 1, len(logger.Logs))
	assert.Contains(t, logger.Logs[0].Request, `"body":"Hello mapped!"`)
}

func TestForwardWithResponseTemplateInvalidJSON(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets/EXT-FWD-3/messages": {
			httpx.NewMockResponse(200, nil, `{"result":{"id":"MSG-1"}}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":                  svcBaseURL,
		"api_token":                 svcAPIToken,
		"webhook_secret":            svcWebhookSecret,
		"forward_response_template": `not-json {{.result.id}}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	dbTicket := models.NewTicket(
		flows.TicketUUID("cccccccc-dddd-eeee-ffff-000000000000"),
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-FWD-3",
		testdata.DefaultTopic.ID,
		"body",
		models.NilUserID,
		map[string]interface{}{
			"contact-uuid":    string(testdata.Cathy.UUID),
			"contact-display": "Cathy",
		},
	)

	logger := &flows.HTTPLogger{}
	err = svc.Forward(dbTicket, flows.MsgUUID("4fa340ae-1fb0-4666-98db-2177fe9bf31c"), "Hello", nil, nil, null.NullString, logger.Log)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "forward_response_template")
	assert.Contains(t, err.Error(), "invalid JSON")
	require.Equal(t, 1, len(logger.Logs))
}

func TestOpenWithTemplateContactFields(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 30, 0, 0, time.UTC)))

	session, _, err := test.CreateTestSession("", envs.RedactionPolicyNone)
	require.NoError(t, err)

	// Inject a defined-but-unset field (nil *FieldValue) and a non-nil *FieldValue
	// with nil embedded *Value to verify nil-safe empty-string fallback.
	session.Contact().Fields()["not_set"] = nil
	session.Contact().Fields()["nil_value"] = &flows.FieldValue{}

	defer uuids.SetGenerator(uuids.DefaultGenerator)
	uuids.SetGenerator(uuids.NewSeededGenerator(88888))
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets": {
			httpx.NewMockResponse(201, nil, `{"external_id":"EXT-CF-1","status":"open","created_at":"2026-05-20T14:30:00Z"}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
		"open_template": `{
			"gender_dot":"{{.contact.fields.gender}}",
			"gender_index":"{{index .contact.fields "gender"}}",
			"gender_json":{{json .contact.fields.gender}},
			"cpf":"{{.contact.fields.cpf}}",
			"not_set":"{{.contact.fields.not_set}}",
			"nil_value":"{{.contact.fields.nil_value}}",
			"all_fields":{{json .contact.fields}}
		}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	logger := &flows.HTTPLogger{}
	ticket, err := svc.Open(session, newDefaultTopic(), "Need help", nil, logger.Log)
	require.NoError(t, err)
	require.NotNil(t, ticket)
	assert.Equal(t, "EXT-CF-1", ticket.ExternalID())
	require.Equal(t, 1, len(logger.Logs))

	reqBody := logger.Logs[0].Request
	assert.NotContains(t, reqBody, "<no value>")
	assert.NotContains(t, reqBody, "join_date")
	assert.Contains(t, reqBody, `"gender_dot":"Male"`)
	assert.Contains(t, reqBody, `"gender_index":"Male"`)
	assert.Contains(t, reqBody, `"gender_json":"Male"`)
	assert.Contains(t, reqBody, `"cpf":""`)
	assert.Contains(t, reqBody, `"not_set":""`)
	assert.Contains(t, reqBody, `"nil_value":""`)
}

func TestOpenDefaultPayloadOmitsContactFields(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 30, 0, 0, time.UTC)))

	session, _, err := test.CreateTestSession("", envs.RedactionPolicyNone)
	require.NoError(t, err)

	defer uuids.SetGenerator(uuids.DefaultGenerator)
	uuids.SetGenerator(uuids.NewSeededGenerator(88889))
	defer httpx.SetRequestor(httpx.DefaultRequestor)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets": {
			httpx.NewMockResponse(201, nil, `{"external_id":"EXT-DEF-1","status":"open","created_at":"2026-05-20T14:30:00Z"}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":       svcBaseURL,
		"api_token":      svcAPIToken,
		"webhook_secret": svcWebhookSecret,
	}), context.Background(), nil)
	require.NoError(t, err)

	logger := &flows.HTTPLogger{}
	_, err = svc.Open(session, newDefaultTopic(), "Need help", nil, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 1, len(logger.Logs))
	assert.NotContains(t, logger.Logs[0].Request, `"fields"`)
}

func TestForwardTemplateDoesNotReceiveContactFields(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	defer dates.SetNowSource(dates.DefaultNowSource)
	dates.SetNowSource(dates.NewSequentialNowSource(time.Date(2026, 5, 20, 14, 30, 0, 0, time.UTC)))

	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		svcBaseURL + "/v1/tickets/EXT-FWD-CF/messages": {
			httpx.NewMockResponse(200, nil, `{"message_external_id":"MSG-CF-1","status":"received"}`),
		},
	}))

	ticketer := newTicketer()
	svc, err := generic.NewService(rt.Config, http.DefaultClient, nil, ticketer, newModelTicketer(map[string]string{
		"base_url":         svcBaseURL,
		"api_token":        svcAPIToken,
		"webhook_secret":   svcWebhookSecret,
		"forward_template": `{"ticket":"{{.external_id}}","contact":{{json .contact}},"gender":"{{.contact.fields.gender}}"}`,
	}), context.Background(), nil)
	require.NoError(t, err)

	dbTicket := models.NewTicket(
		flows.TicketUUID("dddddddd-eeee-ffff-0000-111111111111"),
		testdata.Org1.ID,
		testdata.Cathy.ID,
		testdata.RocketChat.ID,
		"EXT-FWD-CF",
		testdata.DefaultTopic.ID,
		"body",
		models.NilUserID,
		map[string]interface{}{
			"contact-uuid":    string(testdata.Cathy.UUID),
			"contact-display": "Cathy",
		},
	)

	logger := &flows.HTTPLogger{}
	err = svc.Forward(dbTicket, flows.MsgUUID("4fa340ae-1fb0-4666-98db-2177fe9bf31c"), "Hello", nil, nil, null.NullString, logger.Log)
	require.NoError(t, err)
	require.Equal(t, 1, len(logger.Logs))
	assert.Contains(t, logger.Logs[0].Request, `"contact":null`)
	assert.Contains(t, logger.Logs[0].Request, `"gender":"<no value>"`)
}
