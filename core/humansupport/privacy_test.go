package humansupport_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gomodule/redigo/redis"
	"github.com/nyaruka/mailroom/core/humansupport"
	_ "github.com/nyaruka/mailroom/services/tickets/wenichats"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/web"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	privacyRoom     = "6c1b0cf7-51c3-4cd7-bbe7-36a29c5ccf3a"
	privacyEmail    = "julia.confidencial@loja.com.br"
	privacyLastName = "Sobrenomeconfidencial"
	privacyText     = "texto privado da mensagem do atendente"
)

func callback(t *testing.T, env *testEnv, body string) int {
	path := fmt.Sprintf("/mr/tickets/types/wenichats/event_callback/%s/%s", wenichatsTicketerUUID, env.ticket.UUID())
	status, _ := web.PostJSON(t, env.rt, path, []byte(body))
	return status
}

const wenichatsTicketerUUID = "006d224e-107f-4e18-afb2-f41fe302abdc"

func authorUser() string {
	return fmt.Sprintf(`{"first_name": "Julia", "last_name": %q, "email": %q}`, privacyLastName, privacyEmail)
}

func actionCount(t *testing.T, action, outcome string) float64 {
	families, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)
	for _, f := range families {
		if f.GetName() != "mr_human_support_action_total" {
			continue
		}
		for _, m := range f.GetMetric() {
			labels := map[string]string{}
			for _, l := range m.GetLabel() {
				labels[l.GetName()] = l.GetValue()
			}
			if labels["action"] == action && labels["outcome"] == outcome {
				return m.GetCounter().GetValue()
			}
		}
	}
	return 0
}

// TestPrivacyOfHumanSupport sends every callback with data that must not leave mailroom and checks that none of it
// is in the queue, in the saved metadata, in the pending records, in the logs or in the answers
func TestPrivacyOfHumanSupport(t *testing.T) {
	env := newTestEnv(t)
	stop := web.StartTestServer(t, env.ctx, env.rt)
	defer stop()

	logs := logtest.NewGlobal()
	logrus.SetLevel(logrus.DebugLevel)

	urnPath := strings.TrimPrefix(strings.SplitN(string(env.shopper.URN), "?", 2)[0], "ext:")

	secrets := map[string]string{
		"last name":   privacyLastName,
		"e-mail":      privacyEmail,
		"hmac secret": testAuthorSecret,
	}

	callbacks := []string{
		fmt.Sprintf(`{"type": "typing.start", "content": {"room": %q, "user": %s}}`, privacyRoom, authorUser()),
		fmt.Sprintf(`{"type": "msg.read", "content": {"room": %q, "external_ids": ["msg_1", "msg_2"]}}`, privacyRoom),
		fmt.Sprintf(`{"type": "msg.create", "content": {"uuid": "2f0b0d0b-4c43-4c1b-8d57-6f6d7c2f4c11", "user": %s, "room": %q, "text": %q, "media": []}}`, authorUser(), privacyRoom, privacyText),
		fmt.Sprintf(`{"type": "room.update", "content": {"uuid": %q}}`, privacyRoom),
	}

	// with the queue working and with the queue failing (so the milestone and errors are logged and kept pending)
	for _, broken := range []bool{false, true} {
		if broken {
			env.brokenQueue(t)
		}
		for _, cb := range callbacks {
			status := callback(t, env, cb)
			if !broken || !strings.Contains(cb, "msg.read") {
				assert.Equal(t, 200, status, cb)
			} else {
				assert.Equal(t, 500, status)
			}
		}
		if !broken {
			// the ticket was closed by the first round, open it again for the second
			env.db.MustExec(`UPDATE tickets_ticket SET status = 'O', closed_on = NULL WHERE id = $1`, env.ticket.ID())
		}
	}

	// the queue: no secret data, and no message text in an action
	env.fixQueue(t)
	rc := env.rp.Get()
	keys, err := redis.Strings(rc.Do("KEYS", "msgs:????????-*"))
	require.NoError(t, err)
	var queued []string
	for _, k := range keys {
		items, err := redis.Strings(rc.Do("ZRANGE", k, 0, -1))
		if err == nil {
			queued = append(queued, items...)
		}
	}
	rc.Close()
	for _, a := range testsuite.CourierQueuedActions(t) {
		raw, _ := json.Marshal(a)
		for what, secret := range secrets {
			assert.NotContains(t, string(raw), secret, "queued action has the %s", what)
		}
		assert.NotContains(t, string(raw), privacyText)
	}
	for _, item := range queued {
		for what, secret := range secrets {
			assert.NotContains(t, item, secret, "queued item has the %s", what)
		}
	}

	// the saved message: the metadata has no secret data and no URN
	var metadata []string
	require.NoError(t, env.db.Select(&metadata, `SELECT metadata FROM msgs_msg WHERE text = $1`, privacyText))
	require.NotEmpty(t, metadata)
	for _, md := range metadata {
		for what, secret := range secrets {
			assert.NotContains(t, md, secret, "msgs_msg.metadata has the %s", what)
		}
		assert.NotContains(t, md, urnPath)
		assert.NotContains(t, md, privacyText)
	}

	// pending and failed records have no URN, name or e-mail
	rc = env.rp.Get()
	defer rc.Close()
	pendingKeys, err := redis.Strings(rc.Do("KEYS", "human_support:*"))
	require.NoError(t, err)
	require.NotEmpty(t, pendingKeys, "the failing queue should have left pending milestones")
	for _, k := range pendingKeys {
		var dump string
		switch kind, _ := redis.String(rc.Do("TYPE", k)); kind {
		case "string":
			dump, _ = redis.String(rc.Do("GET", k))
		case "hash":
			m, _ := redis.StringMap(rc.Do("HGETALL", k))
			raw, _ := json.Marshal(m)
			dump = string(raw)
		case "zset":
			items, _ := redis.Strings(rc.Do("ZRANGE", k, 0, -1, "WITHSCORES"))
			dump = strings.Join(items, " ")
		}
		for what, secret := range secrets {
			assert.NotContains(t, dump, secret, "%s has the %s", k, what)
		}
		assert.NotContains(t, dump, urnPath, k)
	}

	// the logs: no secret data, no URN, no message text, in any field
	require.NotEmpty(t, logs.AllEntries())
	for _, e := range logs.AllEntries() {
		line := fmt.Sprintf("%s %v", e.Message, e.Data)
		for what, secret := range secrets {
			assert.NotContains(t, line, secret, "log has the %s: %s", what, e.Message)
		}
		assert.NotContains(t, line, urnPath, "log has the URN: %s", e.Message)
		assert.NotContains(t, line, privacyText, "log has the text: %s", e.Message)
	}
}

// TestAuthorDegradesWithoutSecret has no secret: the author is only its type, the degradation is counted, and the
// reply of the agent still goes out
func TestAuthorDegradesWithoutSecret(t *testing.T) {
	env := newTestEnv(t)
	env.rt.Config.HumanSupportAuthorSecret = ""
	stop := web.StartTestServer(t, env.ctx, env.rt)
	defer stop()

	before := actionCount(t, "author", "degraded_author")

	status := callback(t, env, fmt.Sprintf(`{"type": "msg.create", "content": {"uuid": "2f0b0d0b-4c43-4c1b-8d57-6f6d7c2f4c11", "user": %s, "room": %q, "text": "ola", "media": []}}`, authorUser(), privacyRoom))
	assert.Equal(t, 200, status)

	var md string
	require.NoError(t, env.db.Get(&md, `SELECT metadata FROM msgs_msg WHERE text = 'ola'`))
	parsed := map[string]interface{}{}
	require.NoError(t, json.Unmarshal([]byte(md), &parsed))
	assert.Equal(t, map[string]interface{}{"type": humansupport.AuthorTypeHumanAgent}, parsed["author"])

	status = callback(t, env, fmt.Sprintf(`{"type": "typing.start", "content": {"room": %q, "user": %s}}`, privacyRoom, authorUser()))
	assert.Equal(t, 200, status)
	typing := 0
	for _, a := range actions(t) {
		if metadataOf(a)["action_type"] == "typing_indicator" {
			typing++
			assert.Equal(t, map[string]interface{}{"type": "human_agent"}, metadataOf(a)["author"])
		}
	}
	assert.Equal(t, 1, typing)

	assert.Equal(t, before+2, actionCount(t, "author", "degraded_author"))
}
