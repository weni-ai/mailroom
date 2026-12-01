package wenichats_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/jmoiron/sqlx"
	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"
	"github.com/nyaruka/mailroom/web"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	hsAuthorSecret = "test-only-author-secret"
	hsRoomUUID     = "6c1b0cf7-51c3-4cd7-bbe7-36a29c5ccf3a"
)

// hsEnv is a Wenichats ticket of a contact that talks through a WWC channel, behind a running web server
type hsEnv struct {
	rt      *runtime.Runtime
	db      *sqlx.DB
	rp      *redis.Pool
	shopper *testdata.WWCShopper
	ticket  *testdata.Ticket
}

func newHSEnv(t *testing.T) *hsEnv {
	ctx, rt, db, rp := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
	rt.Config.HumanSupportAuthorSecret = hsAuthorSecret

	shopper := testdata.InsertWWCShopper(db, testdata.Org1, "Shopper")
	ticket := testdata.InsertOpenTicket(db, testdata.Org1, shopper.Contact, testdata.Wenichats, testdata.DefaultTopic, "I need help", "e0fa6b4b-92c2-4906-98dc-e1a9f6b141d2", nil)
	db.MustExec(`UPDATE tickets_ticket SET config = $2 WHERE id = $1`, ticket.ID, fmt.Sprintf(`{"human-support-urn": %q}`, shopper.URN))

	stop := web.StartTestServer(t, ctx, rt)
	t.Cleanup(func() {
		stop()
		testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
		testdata.DeleteChannel(db, shopper.Channel)
	})

	return &hsEnv{rt: rt, db: db, rp: rp, shopper: shopper, ticket: ticket}
}

// outOfScopeEnv is a Wenichats ticket of a contact that doesn't talk through a WWC channel
func newOutOfScopeEnv(t *testing.T) *hsEnv {
	ctx, rt, db, rp := testsuite.Get()
	testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
	rt.Config.HumanSupportAuthorSecret = hsAuthorSecret

	ticket := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Wenichats, testdata.DefaultTopic, "I need help", "e0fa6b4b-92c2-4906-98dc-e1a9f6b141d2", nil)

	stop := web.StartTestServer(t, ctx, rt)
	t.Cleanup(func() {
		stop()
		testsuite.Reset(testsuite.ResetData | testsuite.ResetRedis | testsuite.ResetStorage)
	})

	return &hsEnv{rt: rt, db: db, rp: rp, ticket: ticket}
}

func (e *hsEnv) path() string {
	return fmt.Sprintf("/mr/tickets/types/wenichats/event_callback/%s/%s", testdata.Wenichats.UUID, e.ticket.UUID)
}

func (e *hsEnv) post(t *testing.T, body string) (int, map[string]interface{}) {
	status, resp := web.PostJSON(t, e.rt, e.path(), []byte(body))
	parsed := map[string]interface{}{}
	_ = json.Unmarshal(resp, &parsed)
	return status, parsed
}

func (e *hsEnv) postTo(t *testing.T, ticketUUID, body string) int {
	path := fmt.Sprintf("/mr/tickets/types/wenichats/event_callback/%s/%s", testdata.Wenichats.UUID, ticketUUID)
	status, _ := web.PostJSON(t, e.rt, path, []byte(body))
	return status
}

func (e *hsEnv) status(t *testing.T) string {
	var status string
	require.NoError(t, e.db.Get(&status, `SELECT status FROM tickets_ticket WHERE id = $1`, e.ticket.ID))
	return status
}

// breakQueue makes queueing to the courier queue of the channel fail (a key of the wrong type), keeping Redis up
func (e *hsEnv) breakQueue(t *testing.T) {
	oa, err := models.GetOrgAssets(testsuiteCtx(), e.rt, testdata.Org1.ID)
	require.NoError(t, err)
	ch := oa.ChannelByUUID(e.shopper.Channel.UUID)
	require.NotNil(t, ch)

	rc := e.rp.Get()
	defer rc.Close()
	for _, priority := range []int{0, 1} {
		_, err := rc.Do("SET", fmt.Sprintf("msgs:%s|%d/%d", ch.UUID(), ch.TPS(), priority), "not a sorted set")
		require.NoError(t, err)
	}
}

func testsuiteCtx() context.Context {
	ctx, _, _, _ := testsuite.Get()
	return ctx
}

func runtimeOf() *runtime.Runtime {
	_, rt, _, _ := testsuite.Get()
	return rt
}

func actionsOf(t *testing.T, actionType string) []map[string]interface{} {
	var out []map[string]interface{}
	for _, a := range testsuite.CourierQueuedActions(t) {
		md := a["metadata"].(map[string]interface{})
		if actionType == "" || md["action_type"] == actionType {
			out = append(out, a)
		}
	}
	return out
}

func mdOf(a map[string]interface{}) map[string]interface{} {
	return a["metadata"].(map[string]interface{})
}

func roomUpdateBody() string {
	return fmt.Sprintf(`{"type": "room.update", "content": {"uuid": %q}}`, hsRoomUUID)
}

// US1: room.update ends the human support

func TestRoomUpdateEmitsEnded(t *testing.T) {
	env := newHSEnv(t)

	status, resp := env.post(t, roomUpdateBody())
	assert.Equal(t, 200, status)
	assert.Equal(t, "handled", resp["status"])
	assert.Equal(t, "C", env.status(t))

	ended := actionsOf(t, "human_support_event")
	require.Len(t, ended, 1)

	he := mdOf(ended[0])["human_support_event"].(map[string]interface{})
	assert.Equal(t, "ended", he["event"])
	assert.Equal(t, humansupport.EventID(string(env.ticket.UUID), "ended"), he["event_id"])
	assert.Regexp(t, `^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`, he["occurred_at"])

	// the time is the closed_on that was saved
	var closedOn time.Time
	require.NoError(t, env.db.Get(&closedOn, `SELECT closed_on FROM tickets_ticket WHERE id = $1`, env.ticket.ID))
	assert.Equal(t, humansupport.FormatOccurredAt(closedOn), he["occurred_at"])
	assert.Equal(t, string(env.shopper.Channel.UUID), ended[0]["channel_uuid"])
	assert.Equal(t, string(env.shopper.URN), ended[0]["urn"])

	// it is not a message
	testsuite.AssertQuery(t, env.db, `SELECT count(*) FROM msgs_msg`).Returns(0)

	// the same event again (chats-engine repeats it): the ticket is already closed, no second ended
	status, _ = env.post(t, roomUpdateBody())
	assert.Equal(t, 200, status)
	assert.Len(t, actionsOf(t, "human_support_event"), 1)
}

func TestRoomUpdateOutOfScope(t *testing.T) {
	env := newOutOfScopeEnv(t)

	status, resp := env.post(t, roomUpdateBody())
	assert.Equal(t, 200, status)
	assert.Equal(t, "handled", resp["status"])
	assert.Equal(t, "C", env.status(t))
	assert.Empty(t, actionsOf(t, ""))
}

func TestRoomUpdateQueueFailureIsPending(t *testing.T) {
	env := newHSEnv(t)
	env.breakQueue(t)

	// the queue fails, but the milestone is kept as pending and chats-engine gets a 200
	status, resp := env.post(t, roomUpdateBody())
	assert.Equal(t, 200, status)
	assert.Equal(t, "handled", resp["status"])
	assert.Equal(t, "C", env.status(t))

	rc := env.rp.Get()
	defer rc.Close()
	exists, err := redis.Int(rc.Do("EXISTS", "human_support:pending:"+humansupport.EventID(string(env.ticket.UUID), "ended")))
	require.NoError(t, err)
	assert.Equal(t, 1, exists)
}

func TestRoomUpdateRedisDown(t *testing.T) {
	env := newHSEnv(t)

	good := env.rt.RP
	env.rt.RP = &redis.Pool{Dial: func() (redis.Conn, error) {
		return redis.Dial("tcp", "127.0.0.1:1", redis.DialConnectTimeout(200*time.Millisecond))
	}}
	defer func() { env.rt.RP = good }()

	// nothing can be saved: 500 so chats-engine delivers the event again. The ticket stays closed.
	status, _ := env.post(t, roomUpdateBody())
	assert.Equal(t, 500, status)
	assert.Equal(t, "C", env.status(t))
}

// US2: msg.read becomes a read status

func msgReadBody(room string, ids string) string {
	return fmt.Sprintf(`{"type": "msg.read", "content": {"room": %q, "external_ids": %s}}`, room, ids)
}

func TestMsgRead(t *testing.T) {
	env := newHSEnv(t)

	status, resp := env.post(t, msgReadBody(hsRoomUUID, `["msg_1793195220123_k3j9x2", "msg_1793195231456_p0q8w1"]`))
	assert.Equal(t, 200, status)
	assert.Equal(t, "handled", resp["status"])

	reads := actionsOf(t, "message_status")
	require.Len(t, reads, 1)
	ms := mdOf(reads[0])["message_status"].(map[string]interface{})
	assert.Equal(t, "read", ms["status"])
	assert.Equal(t, []interface{}{"msg_1793195220123_k3j9x2", "msg_1793195231456_p0q8w1"}, ms["ids"])
	assert.NotContains(t, ms, "read_at")
	assert.Equal(t, string(env.shopper.Channel.UUID), reads[0]["channel_uuid"])
	assert.Equal(t, string(env.shopper.URN), reads[0]["urn"])
	testsuite.AssertQuery(t, env.db, `SELECT count(*) FROM msgs_msg`).Returns(0)
}

func TestMsgReadLimits(t *testing.T) {
	env := newHSEnv(t)

	ids := func(n int) string {
		items := make([]string, n)
		for i := range items {
			items[i] = fmt.Sprintf("%q", fmt.Sprintf("msg_%d", i))
		}
		return "[" + strings.Join(items, ",") + "]"
	}

	// 200 are accepted, as a single action with 200 ids
	status, _ := env.post(t, msgReadBody(hsRoomUUID, ids(200)))
	assert.Equal(t, 200, status)
	reads := actionsOf(t, "message_status")
	require.Len(t, reads, 1)
	assert.Len(t, mdOf(reads[0])["message_status"].(map[string]interface{})["ids"], 200)

	testsuite.Reset(testsuite.ResetRedis)

	for name, body := range map[string]string{
		"201 ids":            msgReadBody(hsRoomUUID, ids(201)),
		"empty list":         msgReadBody(hsRoomUUID, `[]`),
		"null list":          msgReadBody(hsRoomUUID, `null`),
		"not a list":         msgReadBody(hsRoomUUID, `"msg_1"`),
		"no external_ids":    fmt.Sprintf(`{"type": "msg.read", "content": {"room": %q}}`, hsRoomUUID),
		"no room":            `{"type": "msg.read", "content": {"external_ids": ["msg_1"]}}`,
		"room not a uuid":    msgReadBody("room-1", `["msg_1"]`),
		"content is a list":  `{"type": "msg.read", "content": []}`,
		"no content":         `{"type": "msg.read"}`,
		"room is not string": `{"type": "msg.read", "content": {"room": 12, "external_ids": ["msg_1"]}}`,
	} {
		status, _ := env.post(t, body)
		assert.Equal(t, 400, status, name)
	}
	assert.Empty(t, actionsOf(t, ""))

	// unknown ticket
	assert.Equal(t, 404, env.postTo(t, "7a1f2d6e-3b0c-4c52-9b1a-0f4e2d9a8c11", msgReadBody(hsRoomUUID, `["msg_1"]`)))
	assert.Empty(t, actionsOf(t, ""))
}

func TestMsgReadOutOfScope(t *testing.T) {
	env := newOutOfScopeEnv(t)

	status, resp := env.post(t, msgReadBody(hsRoomUUID, `["msg_1"]`))
	assert.Equal(t, 200, status)
	assert.Equal(t, "handled", resp["status"])
	assert.Empty(t, actionsOf(t, ""))
}

func TestMsgReadDiscardsInvalidIDs(t *testing.T) {
	env := newHSEnv(t)

	long := strings.Repeat("a", 65)
	status, _ := env.post(t, msgReadBody(hsRoomUUID, fmt.Sprintf(`["msg_1", "bad id!", "msg_2", 12, null, "msg_1", "", %q, "msg_3", "msg_2"]`, long)))
	assert.Equal(t, 200, status)

	reads := actionsOf(t, "message_status")
	require.Len(t, reads, 1)
	assert.Equal(t, []interface{}{"msg_1", "msg_2", "msg_3"}, mdOf(reads[0])["message_status"].(map[string]interface{})["ids"])

	testsuite.Reset(testsuite.ResetRedis)

	// nothing valid left: handled, nothing queued
	status, resp := env.post(t, msgReadBody(hsRoomUUID, `["bad id!", 12, ""]`))
	assert.Equal(t, 200, status)
	assert.Equal(t, "handled", resp["status"])
	assert.Empty(t, actionsOf(t, ""))
}

func TestMsgReadQueueFailure(t *testing.T) {
	env := newHSEnv(t)
	env.breakQueue(t)

	// 500 so chats-engine sends the event again
	status, _ := env.post(t, msgReadBody(hsRoomUUID, `["msg_1"]`))
	assert.Equal(t, 500, status)
}

// US3: typing.start and the author of the replies

func typingBody(room, user string) string {
	return fmt.Sprintf(`{"type": "typing.start", "content": {"room": %q, "user": %s}}`, room, user)
}

func expectedAuthorID(t *testing.T, email string) string {
	oa, err := models.GetOrgAssets(testsuiteCtx(), runtimeOf(), testdata.Org1.ID)
	require.NoError(t, err)

	mac := hmac.New(sha256.New, []byte(hsAuthorSecret))
	mac.Write([]byte(string(oa.Org().ProjectUUID()) + ":" + email))
	return "ha_" + hex.EncodeToString(mac.Sum(nil))[:32]
}

func TestTypingStart(t *testing.T) {
	env := newHSEnv(t)

	status, resp := env.post(t, typingBody(hsRoomUUID, `{"first_name": "Julia", "last_name": "Souza", "email": "Julia@Loja.com.br "}`))
	assert.Equal(t, 200, status)
	assert.Equal(t, "handled", resp["status"])

	typing := actionsOf(t, "typing_indicator")
	require.Len(t, typing, 1)
	author := mdOf(typing[0])["author"].(map[string]interface{})
	assert.Equal(t, map[string]interface{}{"type": "human_agent", "name": "Julia", "id": expectedAuthorID(t, "julia@loja.com.br")}, author)
	assert.Equal(t, string(env.shopper.Channel.UUID), typing[0]["channel_uuid"])
	assert.Equal(t, string(env.shopper.URN), typing[0]["urn"])

	// no message and no topup, and the last name never leaves
	testsuite.AssertQuery(t, env.db, `SELECT count(*) FROM msgs_msg`).Returns(0)
	raw, _ := json.Marshal(typing)
	assert.NotContains(t, string(raw), "Souza")
}

func TestTypingStartValidation(t *testing.T) {
	env := newHSEnv(t)

	// a user that is not an object, or no user, is a bad request
	for name, body := range map[string]string{
		"no user":         fmt.Sprintf(`{"type": "typing.start", "content": {"room": %q}}`, hsRoomUUID),
		"null user":       typingBody(hsRoomUUID, `null`),
		"user is string":  typingBody(hsRoomUUID, `"julia@loja.com.br"`),
		"user is list":    typingBody(hsRoomUUID, `[]`),
		"room not a uuid": typingBody("room-1", `{"first_name": "Julia"}`),
		"no room":         `{"type": "typing.start", "content": {"user": {"first_name": "Julia"}}}`,
	} {
		status, _ := env.post(t, body)
		assert.Equal(t, 400, status, name)
	}
	assert.Empty(t, actionsOf(t, ""))

	// an invalid or missing e-mail doesn't drop the event: the author is degraded
	for name, user := range map[string]string{
		"invalid email": `{"first_name": "Julia", "email": "not an email"}`,
		"no email":      `{"first_name": "Julia"}`,
		"empty user":    `{}`,
	} {
		testsuite.Reset(testsuite.ResetRedis)
		status, _ := env.post(t, typingBody(hsRoomUUID, user))
		assert.Equal(t, 200, status, name)

		typing := actionsOf(t, "typing_indicator")
		require.Len(t, typing, 1, name)
		assert.Equal(t, map[string]interface{}{"type": "human_agent"}, mdOf(typing[0])["author"], name)
	}
}

func TestTypingStartOutOfScope(t *testing.T) {
	env := newOutOfScopeEnv(t)

	status, resp := env.post(t, typingBody(hsRoomUUID, `{"first_name": "Julia", "email": "julia@loja.com.br"}`))
	assert.Equal(t, 200, status)
	assert.Equal(t, "handled", resp["status"])
	assert.Empty(t, actionsOf(t, ""))
}

func TestTypingStartQueueFailure(t *testing.T) {
	env := newHSEnv(t)
	env.breakQueue(t)

	// a heartbeat: 200, no retry
	status, resp := env.post(t, typingBody(hsRoomUUID, `{"first_name": "Julia", "email": "julia@loja.com.br"}`))
	assert.Equal(t, 200, status)
	assert.Equal(t, "handled", resp["status"])
}

func msgCreateBody(user string) string {
	return fmt.Sprintf(`{"type": "msg.create", "content": {"uuid": "2f0b0d0b-4c43-4c1b-8d57-6f6d7c2f4c11", "user": %s, "room": %q, "text": "Hello there", "media": []}}`, user, hsRoomUUID)
}

// queuedReplies returns the metadata of the messages (not actions) queued to courier
func queuedReplies(t *testing.T) []map[string]interface{} {
	var out []map[string]interface{}
	for _, msgs := range testsuite.CourierQueuedMsgs(t) {
		for _, m := range msgs {
			md, _ := m["metadata"].(map[string]interface{})
			if _, isAction := md["action_type"]; !isAction {
				out = append(out, md)
			}
		}
	}
	return out
}

func TestMsgCreateAuthor(t *testing.T) {
	env := newHSEnv(t)

	status, resp := env.post(t, msgCreateBody(`{"first_name": "Julia", "last_name": "Souza", "email": "julia@loja.com.br"}`))
	assert.Equal(t, 200, status)
	assert.Equal(t, "handled", resp["status"])

	want := map[string]interface{}{"type": "human_agent", "name": "Julia", "id": expectedAuthorID(t, "julia@loja.com.br")}

	// the author is in the metadata of the message that is saved, and in the one that is queued
	var stored string
	require.NoError(t, env.db.Get(&stored, `SELECT metadata FROM msgs_msg WHERE text = 'Hello there'`))
	var md map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(stored), &md))
	assert.Equal(t, want, md["author"])
	assert.Equal(t, "2f0b0d0b-4c43-4c1b-8d57-6f6d7c2f4c11", md["chats_msg_uuid"])
	assert.NotContains(t, stored, "Souza")
	assert.NotContains(t, stored, "julia@loja.com.br")

	replies := queuedReplies(t)
	require.Len(t, replies, 1)
	assert.Equal(t, want, replies[0]["author"])
}

func TestMsgCreateAuthorDegraded(t *testing.T) {
	env := newHSEnv(t)

	// no user: an agent-less message from the Live Desk still reads as human support
	status, _ := env.post(t, msgCreateBody(`null`))
	assert.Equal(t, 200, status)
	replies := queuedReplies(t)
	require.Len(t, replies, 1)
	assert.Equal(t, map[string]interface{}{"type": "human_agent"}, replies[0]["author"])

	// a name with only spaces has no name
	testsuite.Reset(testsuite.ResetRedis)
	status, _ = env.post(t, msgCreateBody(`{"first_name": "   ", "email": "julia@loja.com.br"}`))
	assert.Equal(t, 200, status)
	replies = queuedReplies(t)
	require.Len(t, replies, 1)
	author := replies[0]["author"].(map[string]interface{})
	assert.Equal(t, "human_agent", author["type"])
	assert.NotContains(t, author, "name")
	assert.Equal(t, expectedAuthorID(t, "julia@loja.com.br"), author["id"])

	// no secret configured: author without id and name, and the reply goes through
	testsuite.Reset(testsuite.ResetRedis)
	env.rt.Config.HumanSupportAuthorSecret = ""
	status, _ = env.post(t, msgCreateBody(`{"first_name": "Julia", "email": "julia@loja.com.br"}`))
	assert.Equal(t, 200, status)
	replies = queuedReplies(t)
	require.Len(t, replies, 1)
	assert.Equal(t, map[string]interface{}{"type": "human_agent"}, replies[0]["author"])
}

func TestMsgCreateOutOfScopeHasNoAuthor(t *testing.T) {
	env := newOutOfScopeEnv(t)

	status, _ := env.post(t, msgCreateBody(`{"first_name": "Julia", "email": "julia@loja.com.br"}`))
	assert.Equal(t, 200, status)

	var stored string
	require.NoError(t, env.db.Get(&stored, `SELECT metadata FROM msgs_msg WHERE text = 'Hello there'`))
	assert.NotContains(t, stored, "author")
}

func TestCallbackBodyLimit(t *testing.T) {
	env := newHSEnv(t)

	// a body over 1 MiB is a bad request, whatever the event
	big := fmt.Sprintf(`{"type": "msg.read", "content": {"room": %q, "external_ids": ["msg_1"], "padding": %q}}`, hsRoomUUID, strings.Repeat("x", 1<<20))
	status, _ := env.post(t, big)
	assert.Equal(t, 400, status)
	assert.Empty(t, actionsOf(t, ""))

	// one that fits is handled
	ok := fmt.Sprintf(`{"type": "msg.read", "content": {"room": %q, "external_ids": ["msg_1"], "padding": %q}}`, hsRoomUUID, strings.Repeat("x", 1<<19))
	status, _ = env.post(t, ok)
	assert.Equal(t, 200, status)
	assert.Len(t, actionsOf(t, "message_status"), 1)
}
