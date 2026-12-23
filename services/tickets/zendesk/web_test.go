package zendesk

import (
	"fmt"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"
	"github.com/nyaruka/mailroom/web"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelback(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()

	defer testsuite.Reset(testsuite.ResetData)

	// create a zendesk ticket for Cathy
	ticket := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "Have you seen my cookies?", "1234", nil)

	web.RunWebTests(t, ctx, rt, "testdata/channelback.json", map[string]string{"cathy_ticket_uuid": string(ticket.UUID)})
}

func TestEventCallback(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()

	defer testsuite.Reset(testsuite.ResetAll) // tests include destroying ticketer

	// create a zendesk ticket for Cathy
	ticket := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "Have you seen my cookies?", "1234", nil)

	web.RunWebTests(t, ctx, rt, "testdata/event_callback.json", map[string]string{"cathy_ticket_uuid": string(ticket.UUID)})
}

func TestWebhook(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()

	defer testsuite.Reset(testsuite.ResetData)

	// create a zendesk ticket for Cathy
	ticket := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "Have you seen my cookies?", "1234", nil)

	web.RunWebTests(t, ctx, rt, "testdata/webhook.json", map[string]string{"cathy_ticket_uuid": string(ticket.UUID)})
}

func TestCSAT(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()

	defer testsuite.Reset(testsuite.ResetData)

	// create a zendesk ticket for Cathy
	ticket := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "Have you seen my cookies?", "1234", nil)

	web.RunWebTests(t, ctx, rt, "testdata/csat.json", map[string]string{"cathy_ticket_uuid": string(ticket.UUID)})

}

func TestSync(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	prevToken := rt.Config.AuthToken
	rt.Config.AuthToken = "sesame"
	defer func() { rt.Config.AuthToken = prevToken }()

	openZD := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "open in both", "101", nil)
	solvedZD := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Bob, testdata.Zendesk, testdata.DefaultTopic, "closed in zd", "102", nil)
	missingZD := testdata.InsertOpenTicket(db, testdata.Org1, testdata.George, testdata.Zendesk, testdata.DefaultTopic, "no external id", "", nil)
	goneZD := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Alexandria, testdata.Zendesk, testdata.DefaultTopic, "missing in zd", "103", nil)
	testdata.InsertClosedTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "already closed", "199", nil)
	testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Mailgun, testdata.DefaultTopic, "other ticketer", "999", nil)

	web.RunWebTests(t, ctx, rt, "testdata/sync.json", map[string]string{
		"open_uuid":    string(openZD.UUID),
		"solved_uuid":  string(solvedZD.UUID),
		"missing_uuid": string(missingZD.UUID),
		"gone_uuid":    string(goneZD.UUID),
	})
}

func TestWebhookFechadoClosesOpenTicket(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis)
	defer testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis)

	ticket := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "Have you seen my cookies?", "1234", nil)

	web.RunWebTests(t, ctx, rt, "testdata/webhook_fechado_open.json", map[string]string{"cathy_ticket_uuid": string(ticket.UUID)})
}

func TestWebhookFinalCloseAfterResolvidoDoesNotDuplicate(t *testing.T) {
	cases := []struct {
		name    string
		fixture string
	}{
		{name: "Fechado", fixture: "testdata/webhook_resolvido_then_fechado.json"},
		{name: "Closed", fixture: "testdata/webhook_resolvido_then_closed.json"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, rt, db, rdb := testsuite.Get()
			testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis)
			defer testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis)

			ticket := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "Have you seen my cookies?", "1234", nil)

			web.RunWebTests(t, ctx, rt, tc.fixture, map[string]string{"cathy_ticket_uuid": string(ticket.UUID)})

			queueKey := fmt.Sprintf("c:%d:%d", testdata.Org1.ID, testdata.Cathy.ID)
			conn := rdb.Get()
			defer conn.Close()
			queued, err := redis.Int64(conn.Do("LLEN", queueKey))
			require.NoError(t, err)
			assert.Equal(t, int64(1), queued)
		})
	}
}

func TestWebhookFinalCloseOnAlreadyClosedTicket(t *testing.T) {
	ctx, rt, db, rdb := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis)
	defer testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis)

	ticket := testdata.InsertClosedTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "Already closed", "1234", nil)

	hook := logtest.NewGlobal()
	defer hook.Reset()

	web.RunWebTests(t, ctx, rt, "testdata/webhook_final_already_closed.json", map[string]string{"cathy_ticket_uuid": string(ticket.UUID)})

	var closedOn time.Time
	err := db.Get(&closedOn, "select closed_on from tickets_ticket where uuid = $1", string(ticket.UUID))
	require.NoError(t, err)
	assert.Greater(t, closedOn.Year(), 2018, "closed_on must not be overwritten by the 2018 test clock")

	queueKey := fmt.Sprintf("c:%d:%d", testdata.Org1.ID, testdata.Cathy.ID)
	conn := rdb.Get()
	defer conn.Close()
	queued, err := redis.Int64(conn.Do("LLEN", queueKey))
	require.NoError(t, err)
	assert.Equal(t, int64(0), queued)

	var matched []*logrus.Entry
	for _, entry := range hook.AllEntries() {
		if entry.Message == "zendesk final close ignored for already closed ticket" {
			matched = append(matched, entry)
		}
	}
	require.Len(t, matched, 1)
	assert.Equal(t, logrus.InfoLevel, matched[0].Level)
	assert.Equal(t, testdata.Org1.ID, matched[0].Data["org_id"])
	assert.Equal(t, testdata.Cathy.ID, matched[0].Data["contact_id"])
	assert.Equal(t, ticket.UUID, matched[0].Data["ticket_uuid"])
	assert.Equal(t, "1234", fmt.Sprint(matched[0].Data["external_id"]))
	assert.Equal(t, testdata.Zendesk.UUID, matched[0].Data["ticketer"])
	assert.Equal(t, "Fechado", matched[0].Data["zendesk_status"])
	assert.Contains(t, matched[0].Data, "request_id")
}

func TestChannelbackClosedTicketReopenGate(t *testing.T) {
	cases := []struct {
		name           string
		externalID     string
		fixture        string
		expectedLevel  logrus.Level
		expectedStatus string
		expectedReopen bool
		expectedReason string
	}{
		{
			name:           "zendesk solved keeps closed",
			externalID:     "1234",
			fixture:        "testdata/channelback_closed_solved.json",
			expectedLevel:  logrus.InfoLevel,
			expectedStatus: "solved",
			expectedReopen: false,
			expectedReason: "zendesk_finished",
		},
		{
			name:           "zendesk closed keeps closed",
			externalID:     "1234",
			fixture:        "testdata/channelback_closed_closed.json",
			expectedLevel:  logrus.InfoLevel,
			expectedStatus: "closed",
			expectedReopen: false,
			expectedReason: "zendesk_finished",
		},
		{
			name:           "zendesk open reopens",
			externalID:     "1234",
			fixture:        "testdata/channelback_closed_open.json",
			expectedLevel:  logrus.InfoLevel,
			expectedStatus: "open",
			expectedReopen: true,
			expectedReason: "zendesk_active",
		},
		{
			name:           "zendesk pending reopens",
			externalID:     "1234",
			fixture:        "testdata/channelback_closed_pending.json",
			expectedLevel:  logrus.InfoLevel,
			expectedStatus: "pending",
			expectedReopen: true,
			expectedReason: "zendesk_active",
		},
		{
			name:           "zendesk 503 keeps closed without retry",
			externalID:     "1234",
			fixture:        "testdata/channelback_closed_503.json",
			expectedLevel:  logrus.WarnLevel,
			expectedStatus: "",
			expectedReopen: false,
			expectedReason: "status_unknown",
		},
		{
			name:           "zendesk ticket missing keeps closed",
			externalID:     "1234",
			fixture:        "testdata/channelback_closed_missing.json",
			expectedLevel:  logrus.WarnLevel,
			expectedStatus: "",
			expectedReopen: false,
			expectedReason: "status_unknown",
		},
		{
			name:           "empty external_id keeps closed",
			externalID:     "",
			fixture:        "testdata/channelback_closed_bad_external_id.json",
			expectedLevel:  logrus.WarnLevel,
			expectedStatus: "",
			expectedReopen: false,
			expectedReason: "status_unknown",
		},
		{
			name:           "non-numeric external_id keeps closed",
			externalID:     "not-a-number",
			fixture:        "testdata/channelback_closed_bad_external_id.json",
			expectedLevel:  logrus.WarnLevel,
			expectedStatus: "",
			expectedReopen: false,
			expectedReason: "status_unknown",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, rt, db, _ := testsuite.Get()
			testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis)
			defer testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis)

			ticket := testdata.InsertClosedTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "Have you seen my cookies?", tc.externalID, nil)

			hook := logtest.NewGlobal()
			defer hook.Reset()

			web.RunWebTests(t, ctx, rt, tc.fixture, map[string]string{"cathy_ticket_uuid": string(ticket.UUID)})

			var matched []*logrus.Entry
			for _, entry := range hook.AllEntries() {
				if entry.Message == "zendesk channelback reopen decision" {
					matched = append(matched, entry)
				}
			}
			require.Len(t, matched, 1)
			entry := matched[0]
			assert.Equal(t, tc.expectedLevel, entry.Level)
			assert.Equal(t, testdata.Org1.ID, entry.Data["org_id"])
			assert.Equal(t, testdata.Cathy.ID, entry.Data["contact_id"])
			assert.Equal(t, ticket.UUID, entry.Data["ticket_uuid"])
			assert.Equal(t, tc.externalID, fmt.Sprint(entry.Data["external_id"]))
			assert.Equal(t, testdata.Zendesk.UUID, entry.Data["ticketer"])
			assert.Equal(t, tc.expectedStatus, entry.Data["zendesk_status"])
			assert.Equal(t, tc.expectedReopen, entry.Data["reopened"])
			assert.Equal(t, tc.expectedReason, entry.Data["reason"])
			assert.Contains(t, entry.Data, "request_id")

			// Ensure message text is never logged in any field.
			for k, v := range entry.Data {
				assert.NotContains(t, fmt.Sprint(v), "We can help", "field %s must not contain message text", k)
			}
		})
	}
}

func TestChannelbackOpenTicketMakesNoLookup(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis)
	defer testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis)

	ticket := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "Have you seen my cookies?", "1234", nil)

	hook := logtest.NewGlobal()
	defer hook.Reset()

	web.RunWebTests(t, ctx, rt, "testdata/channelback_open_no_lookup.json", map[string]string{"cathy_ticket_uuid": string(ticket.UUID)})

	for _, entry := range hook.AllEntries() {
		assert.NotEqual(t, "zendesk channelback reopen decision", entry.Message)
	}
}

func TestChannelbackClosedTicketWrongSecret(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis)
	defer testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis)

	ticket := testdata.InsertClosedTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "Have you seen my cookies?", "1234", nil)

	hook := logtest.NewGlobal()
	defer hook.Reset()

	web.RunWebTests(t, ctx, rt, "testdata/channelback_closed_wrong_secret.json", map[string]string{"cathy_ticket_uuid": string(ticket.UUID)})

	for _, entry := range hook.AllEntries() {
		assert.NotEqual(t, "zendesk channelback reopen decision", entry.Message)
	}
}
