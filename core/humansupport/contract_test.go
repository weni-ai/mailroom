package humansupport_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"
	"github.com/nyaruka/mailroom/web"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Pinned copies of the 1.0.0 contracts. Source:
// https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status/contracts
const contractsDir = "../../specs/005-sa-human-support-status/contracts"

type contractSchemas struct {
	shared   *jsonschema.Schema
	metadata *jsonschema.Schema
	callback *jsonschema.Schema

	// raw documents, to read the examples and the limits
	sharedDoc   map[string]any
	metadataDoc map[string]any
	callbackDoc map[string]any
}

func readDoc(t testing.TB, rel string) map[string]any {
	f, err := os.Open(filepath.Join(contractsDir, rel))
	require.NoError(t, err)
	defer f.Close()

	doc, err := jsonschema.UnmarshalJSON(f)
	require.NoError(t, err)
	return doc.(map[string]any)
}

// loadContracts compiles the three schemas in Draft 2020-12 with `format` asserted (it is only an annotation
// otherwise), registering each by its $id so the relative $ref between files resolves
func loadContracts(t testing.TB) *contractSchemas {
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()

	files := map[string]*map[string]any{}
	cs := &contractSchemas{}
	files["human-support-shared.schema.json"] = &cs.sharedDoc
	files["events/courier-msg-metadata.schema.json"] = &cs.metadataDoc
	files["events/chats-room-callback.schema.json"] = &cs.callbackDoc

	ids := map[string]string{}
	for rel, target := range files {
		*target = readDoc(t, rel)
		id := (*target)["$id"].(string)
		ids[rel] = id

		// each resource needs its own copy: the compiler keeps the document it is given
		doc := readDoc(t, rel)
		require.NoError(t, c.AddResource(id, doc))
	}

	var err error
	cs.shared, err = c.Compile(ids["human-support-shared.schema.json"])
	require.NoError(t, err)
	cs.metadata, err = c.Compile(ids["events/courier-msg-metadata.schema.json"])
	require.NoError(t, err)
	cs.callback, err = c.Compile(ids["events/chats-room-callback.schema.json"])
	require.NoError(t, err)

	return cs
}

// sharedDef compiles a $def of the shared schema on its own, to test the examples of the $defs
func sharedDef(t testing.TB, name string) *jsonschema.Schema {
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft2020)
	c.AssertFormat()

	doc := readDoc(t, "human-support-shared.schema.json")
	id := doc["$id"].(string)
	require.NoError(t, c.AddResource(id, doc))

	s, err := c.Compile(id + "#/$defs/" + name)
	require.NoError(t, err)
	return s
}

// num reads a JSON number of a schema document
func num(t testing.TB, v any) int {
	n, ok := v.(json.Number)
	require.True(t, ok, "not a number: %v", v)
	i, err := n.Int64()
	require.NoError(t, err)
	return int(i)
}

func examplesOf(t testing.TB, doc map[string]any) []any {
	ex, ok := doc["examples"].([]any)
	require.True(t, ok, "document has no examples")
	return ex
}

func defOf(doc map[string]any, name string) map[string]any {
	return doc["$defs"].(map[string]any)[name].(map[string]any)
}

// clone makes a deep copy of a JSON value
func clone(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	out, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
	if err != nil {
		panic(err)
	}
	return out
}

// mutated returns a copy of the example with the change applied
func mutated(example any, change func(m map[string]any)) any {
	c := clone(example).(map[string]any)
	change(c)
	return c
}

func exampleWith(t testing.TB, cs *contractSchemas, key, value string) map[string]any {
	for _, ex := range examplesOf(t, cs.metadataDoc) {
		m := ex.(map[string]any)
		if m[key] == value {
			return m
		}
	}
	t.Fatalf("no metadata example with %s=%s", key, value)
	return nil
}

func TestContractVersion(t *testing.T) {
	// CT-01
	cs := loadContracts(t)
	for name, doc := range map[string]map[string]any{"shared": cs.sharedDoc, "metadata": cs.metadataDoc, "callback": cs.callbackDoc} {
		assert.Contains(t, doc["$id"], "/1.0.0/", "contract %s must stay in version 1.0.0; if it changed, review specs/005-sa-human-support-status/contracts", name)
	}
}

func TestContractExamplesValidate(t *testing.T) {
	cs := loadContracts(t)

	// CT-02: every example of courier-msg-metadata
	metaExamples := examplesOf(t, cs.metadataDoc)
	assert.Len(t, metaExamples, 4)
	for i, ex := range metaExamples {
		assert.NoError(t, cs.metadata.Validate(ex), "metadata example %d", i)
	}

	// CT-03: the four callback examples (msg.create, room.update, typing.start, msg.read)
	cbExamples := examplesOf(t, cs.callbackDoc)
	assert.Len(t, cbExamples, 4)
	for i, ex := range cbExamples {
		assert.NoError(t, cs.callback.Validate(ex), "callback example %d", i)
	}

	// the examples of the shared $defs
	for name, count := range map[string]int{"author": 5, "messageStatusUpdate": 2, "humanSupportEvent": 2, "humanAgentId": 1, "clientMessageId": 1} {
		schema := sharedDef(t, name)
		exs := defOf(cs.sharedDoc, name)["examples"].([]any)
		assert.Len(t, exs, count, name)
		for i, ex := range exs {
			assert.NoError(t, schema.Validate(ex), "%s example %d", name, i)
		}
	}
}

func TestContractConstants(t *testing.T) {
	// CT-07: the constants of contract.go are the values of the schemas
	cs := loadContracts(t)

	update := defOf(cs.sharedDoc, "messageStatusUpdate")
	props := update["properties"].(map[string]any)
	ids := props["ids"].(map[string]any)
	assert.EqualValues(t, humansupport.MaxStatusIDs, num(t, ids["maxItems"]))
	assert.EqualValues(t, 1, num(t, ids["minItems"]))
	assert.Equal(t, []any{humansupport.StatusDelivered, humansupport.StatusRead}, props["status"].(map[string]any)["enum"])

	// author: human_agent variant
	var human map[string]any
	for _, v := range defOf(cs.sharedDoc, "author")["oneOf"].([]any) {
		p := v.(map[string]any)["properties"].(map[string]any)
		if p["type"].(map[string]any)["const"] == humansupport.AuthorTypeHumanAgent && len(p) > 1 {
			human = p
		}
	}
	require.NotNil(t, human)
	assert.EqualValues(t, humansupport.AuthorNameMaxLen, num(t, human["name"].(map[string]any)["maxLength"]))

	idPattern := defOf(cs.sharedDoc, "humanAgentId")["pattern"].(string)
	assert.Equal(t, fmt.Sprintf("^%s[0-9a-f]{%d}$", humansupport.AuthorIDPrefix, humansupport.AuthorIDHexLen), idPattern)

	event := defOf(cs.sharedDoc, "humanSupportEvent")["properties"].(map[string]any)
	assert.Equal(t, []any{humansupport.EventStarted, humansupport.EventEnded}, event["event"].(map[string]any)["enum"])

	assert.Equal(t,
		[]any{humansupport.ActionTypeTypingIndicator, humansupport.ActionTypeHumanSupportEvent, humansupport.ActionTypeMessageStatus},
		cs.metadataDoc["properties"].(map[string]any)["action_type"].(map[string]any)["enum"],
	)

	assert.Equal(t, `^[A-Za-z0-9_-]{1,64}$`, defOf(cs.sharedDoc, "clientMessageId")["pattern"])
	assert.Equal(t, humansupport.ClientMessageIDPattern.String(), defOf(cs.sharedDoc, "clientMessageId")["pattern"])
}

func TestContractNegativeOutput(t *testing.T) {
	// CN-01 to CN-16: each mutation of a valid example must be rejected
	cs := loadContracts(t)

	status := exampleWith(t, cs, "action_type", "message_status")
	event := exampleWith(t, cs, "action_type", "human_support_event")
	typing := exampleWith(t, cs, "action_type", "typing_indicator")

	ids := func(n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = fmt.Sprintf("msg_%d", i)
		}
		return out
	}
	setStatus := func(f func(ms map[string]any)) func(m map[string]any) {
		return func(m map[string]any) { f(m["message_status"].(map[string]any)) }
	}
	setEvent := func(f func(he map[string]any)) func(m map[string]any) {
		return func(m map[string]any) { f(m["human_support_event"].(map[string]any)) }
	}
	setAuthor := func(a map[string]any) func(m map[string]any) {
		return func(m map[string]any) { m["author"] = a }
	}
	validID := "ha_5f0c3a9e1b7d4c2a8e6f0b1d3c5a7e9f"

	tcs := []struct {
		id      string
		example any
		change  func(m map[string]any)
	}{
		{"CN-01", status, setStatus(func(ms map[string]any) { ms["read_at"] = "2026-11-03T17:34:05.120Z" })},
		{"CN-02", status, setStatus(func(ms map[string]any) { ms["ids"] = ids(201) })},
		{"CN-03", status, setStatus(func(ms map[string]any) { ms["ids"] = []any{} })},
		{"CN-04", status, setStatus(func(ms map[string]any) { ms["ids"] = []any{"msg_1", "msg_1"} })},
		{"CN-05", status, setStatus(func(ms map[string]any) { ms["status"] = "sent" })},
		{"CN-06a", status, setStatus(func(ms map[string]any) { ms["ids"] = []any{"a b"} })},
		{"CN-06b", status, setStatus(func(ms map[string]any) { ms["ids"] = []any{strings.Repeat("a", 65)} })},
		{"CN-07", event, setEvent(func(he map[string]any) { delete(he, "event_id") })},
		{"CN-08", event, setEvent(func(he map[string]any) { he["event"] = "accepted" })},
		{"CN-09a", event, setEvent(func(he map[string]any) { he["event_id"] = "not-a-uuid" })},
		{"CN-09b", event, setEvent(func(he map[string]any) { he["occurred_at"] = "2026-11-03T17:34:05.120" })},
		{"CN-10a", status, func(m map[string]any) { delete(m, "message_status") }},
		{"CN-10b", event, func(m map[string]any) { delete(m, "human_support_event") }},
		{"CN-11", status, func(m map[string]any) { m["action_type"] = "something_else" }},
		{"CN-12", typing, setAuthor(map[string]any{"type": "human_agent", "name": "Julia"})},
		{"CN-13a", typing, setAuthor(map[string]any{"type": "human_agent", "id": validID, "last_name": "Souza"})},
		{"CN-13b", typing, setAuthor(map[string]any{"type": "human_agent", "id": validID, "email": "julia@loja.com.br"})},
		{"CN-14a", typing, setAuthor(map[string]any{"type": "human_agent", "id": "ha_" + strings.Repeat("a", 31)})},
		{"CN-14b", typing, setAuthor(map[string]any{"type": "human_agent", "id": "ha_" + strings.Repeat("A", 32)})},
		{"CN-14c", typing, setAuthor(map[string]any{"type": "human_agent", "id": strings.Repeat("a", 32)})},
		{"CN-15a", typing, setAuthor(map[string]any{"type": "ai_agent"})},
		{"CN-15b", typing, setAuthor(map[string]any{"type": "contact"})},
		{"CN-16", typing, setAuthor(map[string]any{"type": "human_agent", "id": validID, "name": strings.Repeat("a", 81)})},
	}

	for _, tc := range tcs {
		assert.Error(t, cs.metadata.Validate(mutated(tc.example, tc.change)), tc.id)
	}

	// the valid examples are still valid with an author of each accepted shape
	for _, a := range []map[string]any{
		{"type": "human_agent", "name": "Julia", "id": validID},
		{"type": "human_agent", "id": validID},
		{"type": "human_agent"},
		{"type": "human_agent", "id": validID, "name": strings.Repeat("a", 80)},
	} {
		assert.NoError(t, cs.metadata.Validate(mutated(typing, setAuthor(a))), "%v", a)
	}
}

func TestContractNegativeInput(t *testing.T) {
	// structural violations are rejected by the schema, and by the handler with 400 (see the wenichats tests).
	// The tolerant reader group is rejected by the schema too, but the handler accepts it (OQ-7).
	cs := loadContracts(t)

	var typing, read, create any
	for _, ex := range examplesOf(t, cs.callbackDoc) {
		switch ex.(map[string]any)["type"] {
		case "typing.start":
			typing = ex
		case "msg.read":
			read = ex
		case "msg.create":
			create = ex
		}
	}
	require.NotNil(t, typing)
	require.NotNil(t, read)
	require.NotNil(t, create)

	content := func(m map[string]any) map[string]any { return m["content"].(map[string]any) }
	ids := func(n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = fmt.Sprintf("msg_%d", i)
		}
		return out
	}

	structural := map[string]struct {
		example any
		change  func(m map[string]any)
	}{
		"msg.read 201 ids":             {read, func(m map[string]any) { content(m)["external_ids"] = ids(201) }},
		"msg.read empty list":          {read, func(m map[string]any) { content(m)["external_ids"] = []any{} }},
		"msg.read without room":        {read, func(m map[string]any) { delete(content(m), "room") }},
		"typing.start without room":    {typing, func(m map[string]any) { delete(content(m), "room") }},
		"msg.read ids is not a list":   {read, func(m map[string]any) { content(m)["external_ids"] = "msg_1" }},
		"typing.start without user":    {typing, func(m map[string]any) { delete(content(m), "user") }},
		"typing.start room not a uuid": {typing, func(m map[string]any) { content(m)["room"] = "room-1" }},
	}
	for name, tc := range structural {
		assert.Error(t, cs.callback.Validate(mutated(tc.example, tc.change)), name)
	}

	// 200 ids is the limit and is accepted
	assert.NoError(t, cs.callback.Validate(mutated(read, func(m map[string]any) { content(m)["external_ids"] = ids(200) })))

	tolerated := map[string]struct {
		example any
		change  func(m map[string]any)
	}{
		"typing.start extra key":        {typing, func(m map[string]any) { content(m)["extra"] = 1 }},
		"typing.start invalid e-mail":   {typing, func(m map[string]any) { content(m)["user"].(map[string]any)["email"] = "not-an-email" }},
		"typing.start without e-mail":   {typing, func(m map[string]any) { delete(content(m)["user"].(map[string]any), "email") }},
		"msg.read duplicated ids":       {read, func(m map[string]any) { content(m)["external_ids"] = []any{"msg_1", "msg_1"} }},
		"msg.read invalid id in a list": {read, func(m map[string]any) { content(m)["external_ids"] = []any{"msg_1", "a b"} }},
		"msg.create user is null":       {create, func(m map[string]any) { content(m)["user"] = nil }},
	}
	for name, tc := range tolerated {
		err := cs.callback.Validate(mutated(tc.example, tc.change))
		if name == "msg.create user is null" {
			assert.NoError(t, err, name) // allowed by the contract (Live Desk system message)
		} else {
			assert.Error(t, err, name)
		}
	}
}

// schemaValue turns a decoded JSON value into one the schema validator accepts (numbers as json.Number)
func schemaValue(t testing.TB, v any) any {
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	out, err := jsonschema.UnmarshalJSON(strings.NewReader(string(raw)))
	require.NoError(t, err)
	return out
}

// queuedMetadata returns the metadata of every action and every reply queued to courier
func queuedMetadata(t testing.TB) (actions []map[string]any, replies []map[string]any) {
	for _, msgs := range testsuite.CourierQueuedMsgs(t) {
		for _, m := range msgs {
			md, _ := m["metadata"].(map[string]interface{})
			if _, isAction := md["action_type"]; isAction {
				actions = append(actions, md)
			} else {
				replies = append(replies, md)
			}
		}
	}
	return
}

func TestContractCallbackExamplesThroughHandler(t *testing.T) {
	// CT-04: every callback example, sent to the real handler, produces the expected queue and the queued
	// metadata is valid for courier
	cs := loadContracts(t)
	env := newTestEnv(t)
	stop := web.StartTestServer(t, env.ctx, env.rt)
	defer stop()

	path := fmt.Sprintf("/mr/tickets/types/wenichats/event_callback/%s/%s", wenichatsTicketerUUID, env.ticket.UUID())

	byType := map[string]map[string]any{}
	for _, ex := range examplesOf(t, cs.callbackDoc) {
		m := ex.(map[string]any)
		byType[m["type"].(string)] = m
	}
	require.Len(t, byType, 4)

	send := func(typ string) {
		body, err := json.Marshal(byType[typ])
		require.NoError(t, err)
		status, resp := web.PostJSON(t, env.rt, path, body)
		require.Equal(t, 200, status, "%s: %s", typ, resp)
	}

	// msg.create: the reply goes out with its author, in the queue and in msgs_msg
	send("msg.create")
	actions, replies := queuedMetadata(t)
	assert.Empty(t, actions)
	require.Len(t, replies, 1)
	assert.NoError(t, cs.metadata.Validate(schemaValue(t, replies[0])), "queued reply metadata")
	assert.Contains(t, replies[0], "author")

	var stored string
	require.NoError(t, env.db.Get(&stored, `SELECT metadata FROM msgs_msg`))
	var storedMD map[string]any
	require.NoError(t, json.Unmarshal([]byte(stored), &storedMD))
	assert.NoError(t, cs.metadata.Validate(schemaValue(t, storedMD)), "msgs_msg.metadata")

	// typing.start and msg.read: one action each
	send("typing.start")
	send("msg.read")
	actions, _ = queuedMetadata(t)
	require.Len(t, actions, 2)
	types := map[string]bool{}
	for _, md := range actions {
		assert.NoError(t, cs.metadata.Validate(schemaValue(t, md)), "%v", md["action_type"])
		types[md["action_type"].(string)] = true
	}
	assert.Equal(t, map[string]bool{"typing_indicator": true, "message_status": true}, types)

	// room.update: the human support ended
	send("room.update")
	actions, _ = queuedMetadata(t)
	require.Len(t, actions, 3)
	ended := 0
	for _, md := range actions {
		assert.NoError(t, cs.metadata.Validate(schemaValue(t, md)))
		if md["action_type"] == "human_support_event" {
			ended++
		}
	}
	assert.Equal(t, 1, ended)
}

var occurredAtPattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$`)

func TestContractMilestones(t *testing.T) {
	// CT-05: started and ended validate, with exactly 3 millisecond digits and exactly the expected keys
	cs := loadContracts(t)
	env := newTestEnv(t)

	require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, env.ticket))
	env.closeTicket(t)
	require.NoError(t, humansupport.EmitEnded(env.ctx, env.rt, env.oa, env.ticket))

	actions, replies := queuedMetadata(t)
	assert.Empty(t, replies)
	require.Len(t, actions, 2)
	for _, md := range actions {
		assert.NoError(t, cs.metadata.Validate(schemaValue(t, md)))
		assert.ElementsMatch(t, []string{"action_type", "human_support_event"}, keysOf(md))

		he := md["human_support_event"].(map[string]any)
		assert.ElementsMatch(t, []string{"event_id", "event", "occurred_at"}, keysOf(he))
		assert.Regexp(t, occurredAtPattern, he["occurred_at"])
	}
}

func TestContractMessageStatus(t *testing.T) {
	// CT-06: delivered and read validate, with unique ids, between 1 and 200
	cs := loadContracts(t)
	env := newTestEnv(t)

	ch := env.oa.ChannelByUUID(env.shopper.Channel.UUID)
	require.NotNil(t, ch)
	require.NoError(t, humansupport.EmitDelivered(env.ctx, env.rt, env.oa, ch, env.shopper.Contact.ID, env.shopper.URN, env.shopper.URNID, "msg_1793195220123_k3j9x2"))

	ids := make([]string, humansupport.MaxStatusIDs)
	for i := range ids {
		ids[i] = fmt.Sprintf("msg_%d", i)
	}
	require.NoError(t, humansupport.EmitRead(env.ctx, env.rt, env.oa, env.ticket, ids))

	actions, _ := queuedMetadata(t)
	require.Len(t, actions, 2)
	statuses := map[string]int{}
	for _, md := range actions {
		assert.NoError(t, cs.metadata.Validate(schemaValue(t, md)))

		ms := md["message_status"].(map[string]any)
		list := ms["ids"].([]any)
		assert.GreaterOrEqual(t, len(list), 1)
		assert.LessOrEqual(t, len(list), 200)
		seen := map[any]bool{}
		for _, id := range list {
			assert.False(t, seen[id], "repeated id %v", id)
			seen[id] = true
		}
		statuses[ms["status"].(string)] = len(list)
	}
	assert.Equal(t, map[string]int{"delivered": 1, "read": 200}, statuses)
}

func TestContractNoNewRootKeysAndScope(t *testing.T) {
	// CT-04/F-09: the root of the metadata has only the known keys, and what is out of scope produces nothing
	env := newTestEnv(t)

	require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, env.ticket))
	require.NoError(t, humansupport.EmitRead(env.ctx, env.rt, env.oa, env.ticket, []string{"msg_1"}))
	require.NoError(t, humansupport.EmitTypingStart(env.ctx, env.rt, env.oa, env.ticket, &humansupport.RoomCallbackUser{FirstName: "Julia", Email: "julia@loja.com.br"}))

	known := []string{"author", "action_type", "human_support_event", "message_status"}
	actions, _ := queuedMetadata(t)
	require.Len(t, actions, 3)
	for _, md := range actions {
		for _, k := range keysOf(md) {
			assert.Contains(t, known, k, "new key in the root of the metadata")
		}
	}

	// a ticket of another ticketer for a WWC contact, and a wenichats ticket of a contact that is not on WWC
	testsuite.Reset(testsuite.ResetRedis)
	other := testdata.InsertOpenTicket(env.db, testdata.Org1, env.shopper.Contact, testdata.Mailgun, testdata.DefaultTopic, "Help", "17", nil).Load(env.db)
	noWWC := testdata.InsertOpenTicket(env.db, testdata.Org1, testdata.Cathy, testdata.Wenichats, testdata.DefaultTopic, "Help", "18", nil).Load(env.db)

	for _, ticket := range []*models.Ticket{other, noWWC} {
		require.NoError(t, humansupport.EmitStarted(env.ctx, env.rt, env.oa, ticket))
		require.NoError(t, humansupport.EmitRead(env.ctx, env.rt, env.oa, ticket, []string{"msg_1"}))
		require.NoError(t, humansupport.EmitTypingStart(env.ctx, env.rt, env.oa, ticket, &humansupport.RoomCallbackUser{FirstName: "Julia", Email: "julia@loja.com.br"}))
		assert.Nil(t, humansupport.ReplyAuthor(env.ctx, env.rt, env.oa, ticket, nil))
	}
	actions, replies := queuedMetadata(t)
	assert.Empty(t, actions)
	assert.Empty(t, replies)
}
