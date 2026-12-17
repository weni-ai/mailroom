package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/jmoiron/sqlx"
	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/flows"
	_ "github.com/nyaruka/mailroom/core/handlers"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/core/queue"
	"github.com/nyaruka/mailroom/core/tasks/handler"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMsgEvents(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	testdata.InsertKeywordTrigger(db, testdata.Org1, testdata.Favorites, "start", models.MatchOnly, nil, nil)
	testdata.InsertKeywordTrigger(db, testdata.Org1, testdata.IVRFlow, "ivr", models.MatchOnly, nil, nil)

	testdata.InsertKeywordTrigger(db, testdata.Org2, testdata.Org2Favorites, "start", models.MatchOnly, nil, nil)
	testdata.InsertCatchallTrigger(db, testdata.Org2, testdata.Org2SingleMessage, nil, nil)

	// give Cathy and Bob some tickets...
	openTickets := map[*testdata.Contact][]*testdata.Ticket{
		testdata.Cathy: {
			testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Mailgun, testdata.DefaultTopic, "Ok", "", nil),
			testdata.InsertOpenTicket(db, testdata.Org1, testdata.Cathy, testdata.Zendesk, testdata.DefaultTopic, "Ok", "", nil),
		},
	}
	closedTickets := map[*testdata.Contact][]*testdata.Ticket{
		testdata.Cathy: {
			testdata.InsertClosedTicket(db, testdata.Org1, testdata.Cathy, testdata.Mailgun, testdata.DefaultTopic, "", "", nil),
		},
		testdata.Bob: {
			testdata.InsertClosedTicket(db, testdata.Org1, testdata.Bob, testdata.Mailgun, testdata.DefaultTopic, "Ok", "", nil),
		},
	}

	db.MustExec(`UPDATE tickets_ticket SET last_activity_on = '2021-01-01T00:00:00Z'`)

	// clear all of Alexandria's URNs
	db.MustExec(`UPDATE contacts_contacturn SET contact_id = NULL WHERE contact_id = $1`, testdata.Alexandria.ID)

	models.FlushCache()

	// insert a dummy message into the database that will get the updates from handling each message event which pretends to be it
	dbMsg := testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "", models.MsgStatusPending)

	db.MustExec(`INSERT INTO public.orgs_org (id, is_active, created_on, modified_on, uuid, name, plan, timezone, date_format, is_anon, is_flagged, is_suspended, uses_topups, is_multi_org, is_multi_user, brand, created_by_id, modified_by_id, limits,flow_languages, brain_on) 
	VALUES (3, true, NOW(), NOW(), '6ff4ea5d-2ae4-41a0-a01e-a9480b6a1dda'::uuid, 'BrainOn Org', 'basic', 'UTC', 'D', false, false, false, false, false, false, 'Sample Brand', 1, 1, '{"limit1": 10}', '{}', true);`)

	tcs := []struct {
		Hook          func()
		Org           *testdata.Org
		Channel       *testdata.Channel
		Contact       *testdata.Contact
		Text          string
		ExpectedReply string
		ExpectedType  models.MsgType
	}{
		{nil, testdata.Org1, testdata.TwitterChannel, testdata.Cathy, "noop", "", models.MsgTypeInbox},
		{nil, testdata.Org1, testdata.TwitterChannel, testdata.Cathy, "start other", "", models.MsgTypeInbox},
		{nil, testdata.Org1, testdata.TwitterChannel, testdata.Cathy, "start", "What is your favorite color?", models.MsgTypeFlow},
		{nil, testdata.Org1, testdata.TwitterChannel, testdata.Cathy, "purple", "I don't know that color. Try again.", models.MsgTypeFlow},
		{nil, testdata.Org1, testdata.TwitterChannel, testdata.Cathy, "blue", "Good choice, I like Blue too! What is your favorite beer?", models.MsgTypeFlow},
		{nil, testdata.Org1, testdata.TwitterChannel, testdata.Cathy, "MUTZIG", "Mmmmm... delicious Mutzig. If only they made blue Mutzig! Lastly, what is your name?", models.MsgTypeFlow},
		{nil, testdata.Org1, testdata.TwitterChannel, testdata.Cathy, "Cathy", "Thanks Cathy, we are all done!", models.MsgTypeFlow},
		{nil, testdata.Org1, testdata.TwitterChannel, testdata.Cathy, "noop", "", models.MsgTypeInbox},

		{nil, testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "other", "Hey, how are you?", models.MsgTypeFlow},
		{nil, testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "start", "What is your favorite color?", models.MsgTypeFlow},
		{nil, testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "green", "Good choice, I like Green too! What is your favorite beer?", models.MsgTypeFlow},
		{nil, testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "primus", "Mmmmm... delicious Primus. If only they made green Primus! Lastly, what is your name?", models.MsgTypeFlow},
		{nil, testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "george", "Thanks george, we are all done!", models.MsgTypeFlow},
		{nil, testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "blargh", "Hey, how are you?", models.MsgTypeFlow},

		{nil, testdata.Org1, testdata.TwitterChannel, testdata.Bob, "ivr", "", models.MsgTypeFlow},

		// no URN on contact but handle event, session gets started but no message created
		{nil, testdata.Org1, testdata.TwilioChannel, testdata.Alexandria, "start", "", models.MsgTypeFlow},

		// start Fred back in our favorite flow, then make it inactive, will be handled by catch-all
		{nil, testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "start", "What is your favorite color?", models.MsgTypeFlow},
		{func() {
			db.MustExec(`UPDATE flows_flow SET is_active = FALSE WHERE id = $1`, testdata.Org2Favorites.ID)
		}, testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "red", "Hey, how are you?", models.MsgTypeFlow},

		// start Fred back in our favorites flow to test retries
		{func() {
			db.MustExec(`UPDATE flows_flow SET is_active = TRUE WHERE id = $1`, testdata.Org2Favorites.ID)
		}, testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "start", "What is your favorite color?", models.MsgTypeFlow},

		//brain_on test
		{nil, testdata.Org3, testdata.TwitterChannel, testdata.Alexandria, "brain_on test", "", models.MsgTypeInbox},
	}

	makeMsgTask := func(org *testdata.Org, channel *testdata.Channel, contact *testdata.Contact, text string) *queue.Task {
		event := &handler.MsgEvent{
			ContactID: contact.ID,
			OrgID:     org.ID,
			ChannelID: channel.ID,
			MsgID:     dbMsg.ID(),
			MsgUUID:   dbMsg.UUID(),
			URN:       contact.URN,
			URNID:     contact.URNID,
			Text:      text,
		}

		eventJSON, err := json.Marshal(event)
		assert.NoError(t, err)

		task := &queue.Task{
			Type:  handler.MsgEventType,
			OrgID: int(org.ID),
			Task:  eventJSON,
		}

		return task
	}

	last := time.Now()

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		"https://nexus.stg.cloud.weni.ai/messages?token=": {
			httpx.NewMockResponse(200, nil, ``)}}))

	for i, tc := range tcs {
		models.FlushCache()

		// reset our dummy db message into an unhandled state
		db.MustExec(`UPDATE msgs_msg SET status = 'P', msg_type = NULL WHERE id = $1`, dbMsg.ID())

		// run our hook if we have one
		if tc.Hook != nil {
			tc.Hook()
		}

		task := makeMsgTask(tc.Org, tc.Channel, tc.Contact, tc.Text)

		err := handler.QueueHandleTask(rc, tc.Contact.ID, task)
		assert.NoError(t, err, "%d: error adding task", i)

		task, err = queue.PopNextTask(rc, queue.HandlerQueue)
		assert.NoError(t, err, "%d: error popping next task", i)

		err = handler.HandleEvent(ctx, rt, task)
		assert.NoError(t, err, "%d: error when handling event", i)

		// check that message is marked as handled with expected type
		testsuite.AssertQuery(t, db, `SELECT msg_type, status FROM msgs_msg WHERE id = $1`, dbMsg.ID()).
			Columns(map[string]interface{}{"msg_type": string(tc.ExpectedType), "status": "H"}, "%d: msg state mismatch", i)

		// if we are meant to have a reply, check it
		if tc.ExpectedReply != "" {
			testsuite.AssertQuery(t, db, `SELECT text FROM msgs_msg WHERE contact_id = $1 AND created_on > $2 ORDER BY id DESC LIMIT 1`, tc.Contact.ID, last).
				Returns(tc.ExpectedReply, "%d: response mismatch", i)
		}

		// check any open tickets for this contact where updated
		numOpenTickets := len(openTickets[tc.Contact])
		testsuite.AssertQuery(t, db, `SELECT count(*) FROM tickets_ticket WHERE contact_id = $1 AND status = 'O' AND last_activity_on > $2`, tc.Contact.ID, last).
			Returns(numOpenTickets, "%d: updated open ticket mismatch", i)

		// check any closed tickets are unchanged
		numClosedTickets := len(closedTickets[tc.Contact])
		testsuite.AssertQuery(t, db, `SELECT count(*) FROM tickets_ticket WHERE contact_id = $1 AND status = 'C' AND last_activity_on = '2021-01-01T00:00:00Z'`, tc.Contact.ID).
			Returns(numClosedTickets, "%d: unchanged closed ticket mismatch", i)

		last = time.Now()
	}

	// should have one remaining IVR task to handle for Bob
	task, err := queue.PopNextTask(rc, queue.BatchQueue)
	assert.NoError(t, err)
	assert.NotNil(t, task)
	assert.Equal(t, queue.StartIVRFlowBatch, task.Type)

	// check messages queued to courier
	testsuite.AssertCourierQueues(t, map[string][]int{
		fmt.Sprintf("msgs:%s|10/1", testdata.TwitterChannel.UUID): {1, 1, 1, 1, 1},
		fmt.Sprintf("msgs:%s|10/1", testdata.Org2Channel.UUID):    {1, 1, 1, 1, 1, 1, 1, 1, 1},
	})

	// Fred's sessions should not have a timeout because courier will set them
	testsuite.AssertQuery(t, db, `SELECT count(*) from flows_flowsession where contact_id = $1 and timeout_on IS NULL AND wait_started_on IS NOT NULL`, testdata.Org2Contact.ID).Returns(2)

	// force an error by marking our run for fred as complete (our session is still active so this will blow up)
	db.MustExec(`UPDATE flows_flowrun SET is_active = FALSE WHERE contact_id = $1`, testdata.Org2Contact.ID)
	task = makeMsgTask(testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "red")
	handler.QueueHandleTask(rc, testdata.Org2Contact.ID, task)

	// should get requeued three times automatically
	for i := 0; i < 3; i++ {
		task, _ = queue.PopNextTask(rc, queue.HandlerQueue)
		assert.NotNil(t, task)
		err := handler.HandleEvent(ctx, rt, task)
		assert.NoError(t, err)
	}

	// on third error, no new task
	task, err = queue.PopNextTask(rc, queue.HandlerQueue)
	assert.NoError(t, err)
	assert.Nil(t, task)

	// mark Fred's flow as inactive
	db.MustExec(`UPDATE flows_flow SET is_active = FALSE where id = $1`, testdata.Org2Favorites.ID)
	models.FlushCache()

	// try to resume now
	task = makeMsgTask(testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "red")
	handler.QueueHandleTask(rc, testdata.Org2Contact.ID, task)
	task, _ = queue.PopNextTask(rc, queue.HandlerQueue)
	assert.NotNil(t, task)
	err = handler.HandleEvent(ctx, rt, task)
	assert.NoError(t, err)

	// should get our catch all trigger
	testsuite.AssertQuery(t, db, `SELECT text FROM msgs_msg WHERE contact_id = $1 AND direction = 'O' ORDER BY id DESC LIMIT 1`, testdata.Org2Contact.ID).Returns("Hey, how are you?")
	previous := time.Now()

	// and should have failed previous session
	testsuite.AssertQuery(t, db, `SELECT count(*) from flows_flowsession where contact_id = $1 and status = 'F' and current_flow_id = $2`, testdata.Org2Contact.ID, testdata.Org2Favorites.ID).Returns(2)

	// trigger should also not start a new session
	task = makeMsgTask(testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "start")
	handler.QueueHandleTask(rc, testdata.Org2Contact.ID, task)
	task, _ = queue.PopNextTask(rc, queue.HandlerQueue)
	err = handler.HandleEvent(ctx, rt, task)
	assert.NoError(t, err)

	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg WHERE contact_id = $1 AND direction = 'O' AND created_on > $2`, testdata.Org2Contact.ID, previous).Returns(0)

}

func TestBrainOnMsgEventCalculatesDynamicGroups(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	db.MustExec(`CREATE TABLE IF NOT EXISTS internal_project (
		id SERIAL PRIMARY KEY,
		project_uuid UUID NOT NULL,
		org_ptr_id INTEGER NOT NULL
	)`)
	db.MustExec(`INSERT INTO internal_project (project_uuid, org_ptr_id) VALUES ($1, $2)`, uuids.New(), testdata.Org1.ID)

	db.MustExec(`UPDATE orgs_org SET brain_on = TRUE WHERE id = $1`, testdata.Org1.ID)

	group := testdata.InsertContactGroup(db, testdata.Org1, assets.GroupUUID(uuids.New()), "BrainLangEng", "language = eng")

	channel := testdata.InsertChannel(db, testdata.Org1, "TW", "Brain Channel", []string{"tel"}, "SR", map[string]interface{}{})

	contact := testdata.InsertContact(db, testdata.Org1, flows.ContactUUID(uuids.New()), "Brain Contact", envs.Language(`eng`))
	urn := urns.URN("tel:+250700000010")
	urnID := testdata.InsertContactURN(db, testdata.Org1, contact, urn, 1000)

	models.FlushCache()

	dbMsg := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "brain_on dynamic groups", models.MsgStatusPending)

	httpx.SetRequestor(httpx.NewMockRequestor(map[string][]httpx.MockResponse{
		"https://nexus.stg.cloud.weni.ai/messages?token=": {
			httpx.NewMockResponse(200, nil, ``),
		},
	}))

	event := &handler.MsgEvent{
		ContactID: contact.ID,
		OrgID:     testdata.Org1.ID,
		ChannelID: channel.ID,
		MsgID:     dbMsg.ID(),
		MsgUUID:   dbMsg.UUID(),
		URN:       urn,
		URNID:     urnID,
		Text:      "brain_on dynamic groups",
	}

	eventJSON, err := json.Marshal(event)
	require.NoError(t, err)

	task := &queue.Task{
		Type:  handler.MsgEventType,
		OrgID: int(testdata.Org1.ID),
		Task:  eventJSON,
	}

	err = handler.QueueHandleTask(rc, contact.ID, task)
	require.NoError(t, err, "error adding task")

	task, err = queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err, "error popping next task")

	err = handler.HandleEvent(ctx, rt, task)
	require.NoError(t, err, "error when handling event")

	// message should be marked as handled inbox by brain path
	testsuite.AssertQuery(t, db, `SELECT msg_type, status FROM msgs_msg WHERE id = $1`, dbMsg.ID()).
		Columns(map[string]interface{}{"msg_type": string(models.MsgTypeInbox), "status": "H"})

	// dynamic group should have been (re)calculated for this contact
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM contacts_contactgroup_contacts WHERE contactgroup_id = $1 AND contact_id = $2`, group.ID, contact.ID).
		Returns(1)
}

// TestBrainOnIGCommentRoutesToRouter verifies that Instagram feed comments
// with ig_comment metadata are routed to Nexus when BrainOn and forward_comments are active.
func TestBrainOnIGCommentRoutesToRouter(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	projectUUID := uuids.New()

	db.MustExec(`CREATE TABLE IF NOT EXISTS internal_project (
		id SERIAL PRIMARY KEY,
		project_uuid UUID NOT NULL,
		org_ptr_id INTEGER NOT NULL
	)`)
	db.MustExec(`INSERT INTO internal_project (project_uuid, org_ptr_id) VALUES ($1, $2)`, projectUUID, testdata.Org1.ID)

	db.MustExec(`UPDATE orgs_org SET brain_on = TRUE WHERE id = $1`, testdata.Org1.ID)

	channel := testdata.InsertChannel(db, testdata.Org1, "IG", "Instagram Brain", []string{"instagram"}, "SR", map[string]interface{}{
		"forward_comments": true,
	})

	contact := testdata.InsertContact(db, testdata.Org1, flows.ContactUUID(uuids.New()), "IG Comment Contact", envs.Language(`eng`))
	urn := urns.URN("instagram:5678")
	urnID := testdata.InsertContactURN(db, testdata.Org1, contact, urn, 1000)

	models.FlushCache()

	dbMsg := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "Hello World", models.MsgStatusPending)

	commentMetadata := json.RawMessage(`{"ig_comment": {"id": "30065218", "text": "Hello World", "from": {"id": "5678", "username": "username"}}, "ig_response_type": "dm_comment"}`)

	// Earlier tests in this package install httpx.MockRequestor; reset so the router POST
	// reaches the local test server instead of panicking on an unmocked URL.
	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.DefaultRequestor)

	reqCh := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		reqCh <- body
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	rt.Config.RouterBaseURL = server.URL
	rt.Config.RouterAuthToken = "router-token"

	event := &handler.MsgEvent{
		ContactID: contact.ID,
		OrgID:     testdata.Org1.ID,
		ChannelID: channel.ID,
		MsgID:     dbMsg.ID(),
		MsgUUID:   dbMsg.UUID(),
		URN:       urn,
		URNID:     urnID,
		Text:      "Hello World",
		Metadata:  commentMetadata,
	}

	eventJSON, err := json.Marshal(event)
	require.NoError(t, err)

	task := &queue.Task{
		Type:  handler.MsgEventType,
		OrgID: int(testdata.Org1.ID),
		Task:  eventJSON,
	}

	err = handler.QueueHandleTask(rc, contact.ID, task)
	require.NoError(t, err, "error adding task")

	task, err = queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err, "error popping next task")

	err = handler.HandleEvent(ctx, rt, task)
	require.NoError(t, err, "error when handling event")

	testsuite.AssertQuery(t, db, `SELECT msg_type, status FROM msgs_msg WHERE id = $1`, dbMsg.ID()).
		Columns(map[string]interface{}{"msg_type": string(models.MsgTypeInbox), "status": "H"})

	body := <-reqCh

	var payload struct {
		Metadata json.RawMessage   `json:"metadata"`
		Text     string            `json:"text"`
		Channel  map[string]string `json:"channel"`
	}
	require.NoError(t, json.Unmarshal(body, &payload))
	assert.Equal(t, "Hello World", payload.Text)
	assert.JSONEq(t, string(commentMetadata), string(payload.Metadata))

	// channels without an address still send the key, as an empty string
	assert.Equal(t, map[string]string{
		"channel_uuid": string(channel.UUID),
		"type":         "IG",
		"name":         "Instagram Brain",
		"address":      "",
	}, payload.Channel)

	var metadata map[string]interface{}
	require.NoError(t, json.Unmarshal(payload.Metadata, &metadata))
	igComment, ok := metadata["ig_comment"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "30065218", igComment["id"])
}

func TestBrainOnIGCommentWithoutForwardSkipsRouter(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	projectUUID := uuids.New()

	db.MustExec(`CREATE TABLE IF NOT EXISTS internal_project (
		id SERIAL PRIMARY KEY,
		project_uuid UUID NOT NULL,
		org_ptr_id INTEGER NOT NULL
	)`)
	db.MustExec(`INSERT INTO internal_project (project_uuid, org_ptr_id) VALUES ($1, $2)`, projectUUID, testdata.Org1.ID)

	db.MustExec(`UPDATE orgs_org SET brain_on = TRUE WHERE id = $1`, testdata.Org1.ID)

	channel := testdata.InsertChannel(db, testdata.Org1, "IG", "Instagram Brain", []string{"instagram"}, "SR", map[string]interface{}{})

	contact := testdata.InsertContact(db, testdata.Org1, flows.ContactUUID(uuids.New()), "IG Comment Contact", envs.Language(`eng`))
	urn := urns.URN("instagram:5678")
	urnID := testdata.InsertContactURN(db, testdata.Org1, contact, urn, 1000)

	models.FlushCache()

	dbMsg := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "Hello World", models.MsgStatusPending)

	commentMetadata := json.RawMessage(`{"ig_comment": {"id": "30065218", "text": "Hello World", "from": {"id": "5678", "username": "username"}}}`)

	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.DefaultRequestor)

	reqCh := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		reqCh <- body
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	rt.Config.RouterBaseURL = server.URL
	rt.Config.RouterAuthToken = "router-token"

	event := &handler.MsgEvent{
		ContactID: contact.ID,
		OrgID:     testdata.Org1.ID,
		ChannelID: channel.ID,
		MsgID:     dbMsg.ID(),
		MsgUUID:   dbMsg.UUID(),
		URN:       urn,
		URNID:     urnID,
		Text:      "Hello World",
		Metadata:  commentMetadata,
	}

	eventJSON, err := json.Marshal(event)
	require.NoError(t, err)

	task := &queue.Task{
		Type:  handler.MsgEventType,
		OrgID: int(testdata.Org1.ID),
		Task:  eventJSON,
	}

	err = handler.QueueHandleTask(rc, contact.ID, task)
	require.NoError(t, err, "error adding task")

	task, err = queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err, "error popping next task")

	err = handler.HandleEvent(ctx, rt, task)
	require.NoError(t, err, "error when handling event")

	testsuite.AssertQuery(t, db, `SELECT msg_type, status FROM msgs_msg WHERE id = $1`, dbMsg.ID()).
		Columns(map[string]interface{}{"msg_type": string(models.MsgTypeInbox), "status": "H"})

	select {
	case body := <-reqCh:
		t.Fatalf("expected router not to be called, got body: %s", string(body))
	case <-time.After(100 * time.Millisecond):
	}
}

func TestBrainOnWithoutDisableAIResponseRoutesToRouter(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	projectUUID := uuids.New()

	db.MustExec(`CREATE TABLE IF NOT EXISTS internal_project (
		id SERIAL PRIMARY KEY,
		project_uuid UUID NOT NULL,
		org_ptr_id INTEGER NOT NULL
	)`)
	db.MustExec(`INSERT INTO internal_project (project_uuid, org_ptr_id) VALUES ($1, $2)`, projectUUID, testdata.Org1.ID)

	db.MustExec(`UPDATE orgs_org SET brain_on = TRUE WHERE id = $1`, testdata.Org1.ID)

	channel := testdata.InsertChannel(db, testdata.Org1, "TW", "Brain Channel", []string{"tel"}, "SR", map[string]interface{}{})
	db.MustExec(`UPDATE channels_channel SET address = $1 WHERE id = $2`, "+250785551313", channel.ID)

	contact := testdata.InsertContact(db, testdata.Org1, flows.ContactUUID(uuids.New()), "Brain Contact", envs.Language(`eng`))
	urn := urns.URN("tel:+250700000012")
	urnID := testdata.InsertContactURN(db, testdata.Org1, contact, urn, 1000)

	models.FlushCache()

	dbMsg := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "route without flag", models.MsgStatusPending)

	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.DefaultRequestor)

	reqCh := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		reqCh <- body
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	rt.Config.RouterBaseURL = server.URL
	rt.Config.RouterAuthToken = "router-token"

	event := &handler.MsgEvent{
		ContactID: contact.ID,
		OrgID:     testdata.Org1.ID,
		ChannelID: channel.ID,
		MsgID:     dbMsg.ID(),
		MsgUUID:   dbMsg.UUID(),
		URN:       urn,
		URNID:     urnID,
		Text:      "route without flag",
	}

	eventJSON, err := json.Marshal(event)
	require.NoError(t, err)

	task := &queue.Task{
		Type:  handler.MsgEventType,
		OrgID: int(testdata.Org1.ID),
		Task:  eventJSON,
	}

	err = handler.QueueHandleTask(rc, contact.ID, task)
	require.NoError(t, err, "error adding task")

	task, err = queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err, "error popping next task")

	err = handler.HandleEvent(ctx, rt, task)
	require.NoError(t, err, "error when handling event")

	testsuite.AssertQuery(t, db, `SELECT msg_type, status FROM msgs_msg WHERE id = $1`, dbMsg.ID()).
		Columns(map[string]interface{}{"msg_type": string(models.MsgTypeInbox), "status": "H"})

	select {
	case body := <-reqCh:
		assert.Contains(t, string(body), "route without flag")

		var payload struct {
			Channel map[string]string `json:"channel"`
		}
		require.NoError(t, json.Unmarshal(body, &payload))
		assert.Equal(t, map[string]string{
			"channel_uuid": string(channel.UUID),
			"type":         "TW",
			"name":         "Brain Channel",
			"address":      "+250785551313",
		}, payload.Channel)
	case <-time.After(100 * time.Millisecond):
		t.Fatal("expected router to be called for a channel without disable_ai_response")
	}
}

func TestBrainOnDisableAIResponseHandlesAsInbox(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	projectUUID := uuids.New()

	db.MustExec(`CREATE TABLE IF NOT EXISTS internal_project (
		id SERIAL PRIMARY KEY,
		project_uuid UUID NOT NULL,
		org_ptr_id INTEGER NOT NULL
	)`)
	db.MustExec(`INSERT INTO internal_project (project_uuid, org_ptr_id) VALUES ($1, $2)`, projectUUID, testdata.Org1.ID)

	db.MustExec(`UPDATE orgs_org SET brain_on = TRUE WHERE id = $1`, testdata.Org1.ID)

	channel := testdata.InsertChannel(db, testdata.Org1, "TW", "Brain Channel", []string{"tel"}, "SR", map[string]interface{}{
		"disable_ai_response": true,
	})

	contact := testdata.InsertContact(db, testdata.Org1, flows.ContactUUID(uuids.New()), "Brain Contact", envs.Language(`eng`))
	urn := urns.URN("tel:+250700000011")
	urnID := testdata.InsertContactURN(db, testdata.Org1, contact, urn, 1000)

	models.FlushCache()

	dbMsg := testdata.InsertIncomingMsg(db, testdata.Org1, channel, contact, "stay in inbox", models.MsgStatusPending)

	defer httpx.SetRequestor(httpx.DefaultRequestor)
	httpx.SetRequestor(httpx.DefaultRequestor)

	reqCh := make(chan []byte, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		reqCh <- body
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	rt.Config.RouterBaseURL = server.URL
	rt.Config.RouterAuthToken = "router-token"

	event := &handler.MsgEvent{
		ContactID: contact.ID,
		OrgID:     testdata.Org1.ID,
		ChannelID: channel.ID,
		MsgID:     dbMsg.ID(),
		MsgUUID:   dbMsg.UUID(),
		URN:       urn,
		URNID:     urnID,
		Text:      "stay in inbox",
	}

	eventJSON, err := json.Marshal(event)
	require.NoError(t, err)

	task := &queue.Task{
		Type:  handler.MsgEventType,
		OrgID: int(testdata.Org1.ID),
		Task:  eventJSON,
	}

	err = handler.QueueHandleTask(rc, contact.ID, task)
	require.NoError(t, err, "error adding task")

	task, err = queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err, "error popping next task")

	err = handler.HandleEvent(ctx, rt, task)
	require.NoError(t, err, "error when handling event")

	testsuite.AssertQuery(t, db, `SELECT msg_type, status FROM msgs_msg WHERE id = $1`, dbMsg.ID()).
		Columns(map[string]interface{}{"msg_type": string(models.MsgTypeInbox), "status": "H"})

	select {
	case body := <-reqCh:
		t.Fatalf("expected router not to be called, got body: %s", string(body))
	case <-time.After(100 * time.Millisecond):
	}
}

// brainRouterFixture is a BrainOn org with a TW channel and a stub router that records every
// request body. Each newMsg call creates its own contact, so an event requeued in one case is
// never popped by another.
type brainRouterFixture struct {
	db      *sqlx.DB
	channel *testdata.Channel
	urnSeq  int

	mu     sync.Mutex
	status int
	bodies [][]byte
}

type brainRouterMsg struct {
	channel *testdata.Channel
	contact *testdata.Contact
	urn     urns.URN
	urnID   models.URNID
	msg     *flows.MsgIn
}

// routerMessagesBody holds the parts of the router POST /messages body these tests check.
type routerMessagesBody struct {
	Metadata json.RawMessage `json:"metadata"`
	MsgEvent struct {
		Metadata json.RawMessage `json:"metadata"`
	} `json:"msg_event"`
}

func newBrainRouterFixture(t *testing.T, rt *runtime.Runtime, db *sqlx.DB) *brainRouterFixture {
	db.MustExec(`CREATE TABLE IF NOT EXISTS internal_project (
		id SERIAL PRIMARY KEY,
		project_uuid UUID NOT NULL,
		org_ptr_id INTEGER NOT NULL
	)`)
	db.MustExec(`INSERT INTO internal_project (project_uuid, org_ptr_id) VALUES ($1, $2)`, uuids.New(), testdata.Org1.ID)
	db.MustExec(`UPDATE orgs_org SET brain_on = TRUE WHERE id = $1`, testdata.Org1.ID)

	f := &brainRouterFixture{
		db:      db,
		channel: testdata.InsertChannel(db, testdata.Org1, "TW", "Brain Channel", []string{"tel"}, "SR", map[string]interface{}{}),
		status:  http.StatusOK,
	}
	models.FlushCache()

	// Earlier tests in this package install httpx.MockRequestor; reset so the router POST
	// reaches the local test server instead of panicking on an unmocked URL.
	httpx.SetRequestor(httpx.DefaultRequestor)
	t.Cleanup(func() { httpx.SetRequestor(httpx.DefaultRequestor) })

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.bodies = append(f.bodies, body)
		status := f.status
		f.mu.Unlock()
		w.WriteHeader(status)
	}))
	t.Cleanup(server.Close)

	rt.Config.RouterBaseURL = server.URL
	rt.Config.RouterAuthToken = "router-token"
	return f
}

func (f *brainRouterFixture) setStatus(status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status = status
}

func (f *brainRouterFixture) newMsg(text string) *brainRouterMsg {
	f.urnSeq++
	contact := testdata.InsertContact(f.db, testdata.Org1, flows.ContactUUID(uuids.New()), "Brain Contact", envs.Language(`eng`))
	urn := urns.URN(fmt.Sprintf("tel:+25079900%04d", f.urnSeq))
	urnID := testdata.InsertContactURN(f.db, testdata.Org1, contact, urn, 1000)
	msg := testdata.InsertIncomingMsg(f.db, testdata.Org1, f.channel, contact, text, models.MsgStatusPending)
	return &brainRouterMsg{channel: f.channel, contact: contact, urn: urn, urnID: urnID, msg: msg}
}

// takeBody requires that the router received exactly one request since the last call and
// returns its decoded body.
func (f *brainRouterFixture) takeBody(t *testing.T) routerMessagesBody {
	f.mu.Lock()
	bodies := f.bodies
	f.bodies = nil
	f.mu.Unlock()

	require.Len(t, bodies, 1, "expected exactly one router request")
	var body routerMessagesBody
	require.NoError(t, json.Unmarshal(bodies[0], &body))
	return body
}

// handleQueuedMsgEvent queues a msg_event task for m with the given text and metadata, pops it
// from the handler queue and handles it, as a handler worker does.
func handleQueuedMsgEvent(t *testing.T, ctx context.Context, rt *runtime.Runtime, rc redis.Conn, m *brainRouterMsg, text string, metadata json.RawMessage) error {
	event := &handler.MsgEvent{
		ContactID: m.contact.ID,
		OrgID:     testdata.Org1.ID,
		ChannelID: m.channel.ID,
		MsgID:     m.msg.ID(),
		MsgUUID:   m.msg.UUID(),
		URN:       m.urn,
		URNID:     m.urnID,
		Text:      text,
		Metadata:  metadata,
	}

	eventJSON, err := json.Marshal(event)
	require.NoError(t, err)

	task := &queue.Task{
		Type:  handler.MsgEventType,
		OrgID: int(testdata.Org1.ID),
		Task:  eventJSON,
	}
	require.NoError(t, handler.QueueHandleTask(rc, m.contact.ID, task), "error adding task")

	task, err = queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err, "error popping next task")

	return handler.HandleEvent(ctx, rt, task)
}

// expansionOptOutTaggedCount reads mr_expansion_opt_out_tagged_total{orgId="global"}, or 0
// when the counter has not been incremented yet.
func expansionOptOutTaggedCount(t *testing.T) float64 {
	families, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)

	for _, family := range families {
		if family.GetName() != "mr_expansion_opt_out_tagged_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			for _, label := range metric.GetLabel() {
				if label.GetName() == "orgId" && label.GetValue() == "global" {
					return metric.GetCounter().GetValue()
				}
			}
		}
	}
	return 0
}

func TestBrainOnOptOutAddsExpansionSignal(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	f := newBrainRouterFixture(t, rt, db)

	assertMsgStatus := func(t *testing.T, m *brainRouterMsg, status string) {
		testsuite.AssertQuery(t, db, `SELECT status FROM msgs_msg WHERE id = $1`, m.msg.ID()).Returns(status)
	}

	t.Run("typed phrase", func(t *testing.T) {
		m := f.newMsg("Sair!")
		before := expansionOptOutTaggedCount(t)

		require.NoError(t, handleQueuedMsgEvent(t, ctx, rt, rc, m, "Sair!", nil))

		body := f.takeBody(t)
		assert.JSONEq(t, `{"expansion_signals":["opt_out"]}`, string(body.Metadata))
		assert.JSONEq(t, string(body.Metadata), string(body.MsgEvent.Metadata))
		assertMsgStatus(t, m, "H")
		testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg WHERE id = $1 AND metadata IS NULL`, m.msg.ID()).Returns(1)
		assert.Equal(t, before+1, expansionOptOutTaggedCount(t))
	})

	t.Run("button payload", func(t *testing.T) {
		m := f.newMsg("Não quero mais")
		before := expansionOptOutTaggedCount(t)
		metadata := json.RawMessage(`{"button":{"payload":"Parar promoções","text":"Não quero mais"}}`)

		require.NoError(t, handleQueuedMsgEvent(t, ctx, rt, rc, m, "Não quero mais", metadata))

		body := f.takeBody(t)
		assert.JSONEq(t, `{"button":{"payload":"Parar promoções","text":"Não quero mais"},"expansion_signals":["opt_out"]}`, string(body.Metadata))
		assert.JSONEq(t, string(body.Metadata), string(body.MsgEvent.Metadata))
		assertMsgStatus(t, m, "H")
		assert.Equal(t, before+1, expansionOptOutTaggedCount(t))
	})

	t.Run("existing signals", func(t *testing.T) {
		m := f.newMsg("stop")
		before := expansionOptOutTaggedCount(t)
		metadata := json.RawMessage(`{"expansion_signals":["ctwa"],"order_id":12345678901234567890}`)

		require.NoError(t, handleQueuedMsgEvent(t, ctx, rt, rc, m, "stop", metadata))

		body := f.takeBody(t)
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(body.Metadata, &fields))
		assert.Len(t, fields, 2)
		assert.JSONEq(t, `["ctwa","opt_out"]`, string(fields["expansion_signals"]))
		assert.Equal(t, `12345678901234567890`, string(fields["order_id"]))
		assert.JSONEq(t, string(body.Metadata), string(body.MsgEvent.Metadata))
		assertMsgStatus(t, m, "H")
		assert.Equal(t, before+1, expansionOptOutTaggedCount(t))
	})

	t.Run("malformed metadata", func(t *testing.T) {
		m := f.newMsg("sair")
		before := expansionOptOutTaggedCount(t)

		require.NoError(t, handleQueuedMsgEvent(t, ctx, rt, rc, m, "sair", json.RawMessage(`[1,2]`)))

		body := f.takeBody(t)
		assert.JSONEq(t, `[1,2]`, string(body.Metadata))
		assert.JSONEq(t, string(body.Metadata), string(body.MsgEvent.Metadata))
		assertMsgStatus(t, m, "H")
		assert.Equal(t, before, expansionOptOutTaggedCount(t))
	})

	t.Run("signals full", func(t *testing.T) {
		m := f.newMsg("sair")
		before := expansionOptOutTaggedCount(t)
		signals := make([]string, 16)
		for i := range signals {
			signals[i] = fmt.Sprintf("signal_%d", i)
		}
		metadata, err := json.Marshal(map[string]interface{}{"expansion_signals": signals})
		require.NoError(t, err)

		require.NoError(t, handleQueuedMsgEvent(t, ctx, rt, rc, m, "sair", metadata))

		body := f.takeBody(t)
		assert.JSONEq(t, string(metadata), string(body.Metadata))
		assert.JSONEq(t, string(body.Metadata), string(body.MsgEvent.Metadata))
		assertMsgStatus(t, m, "H")
		assert.Equal(t, before, expansionOptOutTaggedCount(t))
	})

	t.Run("detection disabled", func(t *testing.T) {
		phrases := rt.Config.ExpansionOptOutPhrases
		rt.Config.ExpansionOptOutPhrases = ""
		defer func() { rt.Config.ExpansionOptOutPhrases = phrases }()

		m := f.newMsg("sair")
		before := expansionOptOutTaggedCount(t)

		require.NoError(t, handleQueuedMsgEvent(t, ctx, rt, rc, m, "sair", nil))

		body := f.takeBody(t)
		assert.JSONEq(t, `null`, string(body.Metadata))
		assert.JSONEq(t, `null`, string(body.MsgEvent.Metadata))
		assertMsgStatus(t, m, "H")
		assert.Equal(t, before, expansionOptOutTaggedCount(t))
	})

	t.Run("router 5xx", func(t *testing.T) {
		f.setStatus(http.StatusInternalServerError)
		defer f.setStatus(http.StatusOK)
		// the requeued event stays on the handler queue; clear it so no later test pops it
		defer testsuite.Reset(testsuite.ResetRedis)

		m := f.newMsg("sair")

		// the handler requeues the failed event and reports success to the worker
		require.NoError(t, handleQueuedMsgEvent(t, ctx, rt, rc, m, "sair", nil))

		body := f.takeBody(t)
		assert.JSONEq(t, `{"expansion_signals":["opt_out"]}`, string(body.Metadata))
		assert.JSONEq(t, string(body.Metadata), string(body.MsgEvent.Metadata))
		assertMsgStatus(t, m, "P")

		queued, err := redis.Strings(rc.Do("LRANGE", fmt.Sprintf("c:%d:%d", testdata.Org1.ID, m.contact.ID), 0, -1))
		require.NoError(t, err)
		require.Len(t, queued, 1)

		requeued := &queue.Task{}
		require.NoError(t, json.Unmarshal([]byte(queued[0]), requeued))
		assert.Equal(t, handler.MsgEventType, requeued.Type)
		assert.Equal(t, 1, requeued.ErrorCount)
	})
}

func TestBrainOnForwardsExpansionSignalsToRouter(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	f := newBrainRouterFixture(t, rt, db)

	tcs := []struct {
		name     string
		text     string
		metadata json.RawMessage
	}{
		{"ctwa", "oi", json.RawMessage(`{"expansion_signals":["ctwa"]}`)},
		{"conversation_starter", "oi", json.RawMessage(`{"from_conversation_starter":true,"expansion_signals":["conversation_starter"]}`)},
		{"future token", "oi", json.RawMessage(`{"expansion_signals":["ig_story_reply"]}`)},
		{"no match", "quero sair do grupo", json.RawMessage(`{"foo":"bar"}`)},
		{"no metadata", "oi", nil},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			m := f.newMsg(tc.text)
			before := expansionOptOutTaggedCount(t)

			require.NoError(t, handleQueuedMsgEvent(t, ctx, rt, rc, m, tc.text, tc.metadata))

			expected := `null`
			if tc.metadata != nil {
				expected = string(tc.metadata)
			}
			body := f.takeBody(t)
			assert.JSONEq(t, expected, string(body.Metadata))
			assert.JSONEq(t, expected, string(body.MsgEvent.Metadata))
			testsuite.AssertQuery(t, db, `SELECT status FROM msgs_msg WHERE id = $1`, m.msg.ID()).Returns("H")
			assert.Equal(t, before, expansionOptOutTaggedCount(t))
		})
	}
}

func TestChannelEvents(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	// add some channel event triggers
	testdata.InsertNewConversationTrigger(db, testdata.Org1, testdata.Favorites, testdata.TwitterChannel)
	testdata.InsertReferralTrigger(db, testdata.Org1, testdata.PickANumber, "", testdata.VonageChannel)

	// add a URN for cathy so we can test twitter URNs
	testdata.InsertContactURN(db, testdata.Org1, testdata.Bob, urns.URN("twitterid:123456"), 10)

	tcs := []struct {
		EventType      models.ChannelEventType
		ContactID      models.ContactID
		URNID          models.URNID
		OrgID          models.OrgID
		ChannelID      models.ChannelID
		Extra          map[string]interface{}
		Response       string
		UpdateLastSeen bool
	}{
		{handler.NewConversationEventType, testdata.Cathy.ID, testdata.Cathy.URNID, testdata.Org1.ID, testdata.TwitterChannel.ID, nil, "What is your favorite color?", true},
		{handler.NewConversationEventType, testdata.Cathy.ID, testdata.Cathy.URNID, testdata.Org1.ID, testdata.VonageChannel.ID, nil, "", true},
		{handler.WelcomeMessageEventType, testdata.Cathy.ID, testdata.Cathy.URNID, testdata.Org1.ID, testdata.VonageChannel.ID, nil, "", false},
		{handler.ReferralEventType, testdata.Cathy.ID, testdata.Cathy.URNID, testdata.Org1.ID, testdata.TwitterChannel.ID, nil, "", true},
		{handler.ReferralEventType, testdata.Cathy.ID, testdata.Cathy.URNID, testdata.Org1.ID, testdata.VonageChannel.ID, nil, "Pick a number between 1-10.", true},
	}

	models.FlushCache()

	for i, tc := range tcs {
		start := time.Now()
		time.Sleep(time.Millisecond * 5)

		event := models.NewChannelEvent(tc.EventType, tc.OrgID, tc.ChannelID, tc.ContactID, tc.URNID, tc.Extra, false)
		eventJSON, err := json.Marshal(event)
		assert.NoError(t, err)

		task := &queue.Task{
			Type:  string(tc.EventType),
			OrgID: int(tc.OrgID),
			Task:  eventJSON,
		}

		err = handler.QueueHandleTask(rc, tc.ContactID, task)
		assert.NoError(t, err, "%d: error adding task", i)

		task, err = queue.PopNextTask(rc, queue.HandlerQueue)
		assert.NoError(t, err, "%d: error popping next task", i)

		err = handler.HandleEvent(ctx, rt, task)
		assert.NoError(t, err, "%d: error when handling event", i)

		// if we are meant to have a response
		if tc.Response != "" {
			testsuite.AssertQuery(t, db, `SELECT text FROM msgs_msg WHERE contact_id = $1 AND contact_urn_id = $2 AND created_on > $3 ORDER BY id DESC LIMIT 1`, tc.ContactID, tc.URNID, start).
				Returns(tc.Response, "%d: response mismatch", i)
		}

		if tc.UpdateLastSeen {
			var lastSeen time.Time
			err = db.Get(&lastSeen, `SELECT last_seen_on FROM contacts_contact WHERE id = $1`, tc.ContactID)
			assert.NoError(t, err)
			assert.True(t, lastSeen.Equal(start) || lastSeen.After(start), "%d: expected last seen to be updated", i)
		}
	}
}

func TestTicketEvents(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	rc := rt.RP.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	// add a ticket closed trigger
	testdata.InsertTicketClosedTrigger(rt.DB, testdata.Org1, testdata.Favorites)

	ticket := testdata.InsertClosedTicket(rt.DB, testdata.Org1, testdata.Cathy, testdata.Mailgun, testdata.DefaultTopic, "Where are my shoes?", "", nil)
	modelTicket := ticket.Load(db)

	event := models.NewTicketClosedEvent(modelTicket, testdata.Admin.ID, "")

	err := handler.QueueTicketEvent(rc, testdata.Cathy.ID, event)
	require.NoError(t, err)

	task, err := queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err)

	err = handler.HandleEvent(ctx, rt, task)
	require.NoError(t, err)

	testsuite.AssertQuery(t, rt.DB, `SELECT count(*) FROM msgs_msg WHERE contact_id = $1 AND direction = 'O' AND text = 'What is your favorite color?'`, testdata.Cathy.ID).Returns(1)
}

func TestStopEvent(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	// schedule an event for cathy and george
	db.MustExec(`INSERT INTO campaigns_eventfire(scheduled, contact_id, event_id) VALUES (NOW(), $1, $3), (NOW(), $2, $3);`, testdata.Cathy.ID, testdata.George.ID, testdata.RemindersEvent1.ID)

	// and george to doctors group, cathy is already part of it
	db.MustExec(`INSERT INTO contacts_contactgroup_contacts(contactgroup_id, contact_id) VALUES($1, $2);`, testdata.DoctorsGroup.ID, testdata.George.ID)

	event := &handler.StopEvent{OrgID: testdata.Org1.ID, ContactID: testdata.Cathy.ID}
	eventJSON, err := json.Marshal(event)
	require.NoError(t, err)
	task := &queue.Task{
		Type:  handler.StopEventType,
		OrgID: int(testdata.Org1.ID),
		Task:  eventJSON,
	}

	err = handler.QueueHandleTask(rc, testdata.Cathy.ID, task)
	assert.NoError(t, err, "error adding task")

	task, err = queue.PopNextTask(rc, queue.HandlerQueue)
	assert.NoError(t, err, "error popping next task")

	err = handler.HandleEvent(ctx, rt, task)
	assert.NoError(t, err, "error when handling event")

	// check that only george is in our group
	testsuite.AssertQuery(t, db, `SELECT count(*) from contacts_contactgroup_contacts WHERE contactgroup_id = $1 AND contact_id = $2`, testdata.DoctorsGroup.ID, testdata.Cathy.ID).Returns(0)
	testsuite.AssertQuery(t, db, `SELECT count(*) from contacts_contactgroup_contacts WHERE contactgroup_id = $1 AND contact_id = $2`, testdata.DoctorsGroup.ID, testdata.George.ID).Returns(1)

	// that cathy is stopped
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM contacts_contact WHERE id = $1 AND status = 'S'`, testdata.Cathy.ID).Returns(1)

	// and has no upcoming events
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM campaigns_eventfire WHERE contact_id = $1`, testdata.Cathy.ID).Returns(0)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM campaigns_eventfire WHERE contact_id = $1`, testdata.George.ID).Returns(1)
}

func TestMsgEventWithNewContactFields(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	models.FlushCache()

	// insert a dummy message into the database
	dbMsg := testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "test fields", models.MsgStatusPending)

	// create a MsgEvent with NewContactFields
	event := &handler.MsgEvent{
		ContactID:        testdata.Cathy.ID,
		OrgID:            testdata.Org1.ID,
		ChannelID:        testdata.TwilioChannel.ID,
		MsgID:            dbMsg.ID(),
		MsgUUID:          dbMsg.UUID(),
		URN:              testdata.Cathy.URN,
		URNID:            testdata.Cathy.URNID,
		Text:             "test fields",
		NewContactFields: map[string]string{"gender": "Male", "age": "30"},
	}

	eventJSON, err := json.Marshal(event)
	require.NoError(t, err)

	task := &queue.Task{
		Type:  handler.MsgEventType,
		OrgID: int(testdata.Org1.ID),
		Task:  eventJSON,
	}

	err = handler.QueueHandleTask(rc, testdata.Cathy.ID, task)
	require.NoError(t, err, "error adding task")

	task, err = queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err, "error popping next task")

	err = handler.HandleEvent(ctx, rt, task)
	require.NoError(t, err, "error when handling event")

	// message should be marked as handled
	testsuite.AssertQuery(t, db, `SELECT status FROM msgs_msg WHERE id = $1`, dbMsg.ID()).
		Returns("H")

	// contact fields should have been updated
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM contacts_contact WHERE id = $1 AND fields->$2 = '{"text":"Male"}'::jsonb`, testdata.Cathy.ID, testdata.GenderField.UUID).
		Returns(1)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM contacts_contact WHERE id = $1 AND fields->$2 = '{"text":"30", "number": 30}'::jsonb`, testdata.Cathy.ID, testdata.AgeField.UUID).
		Returns(1)
}

func TestMsgEventBlockedContactFieldsNotModified(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	// block George
	db.MustExec(`UPDATE contacts_contact SET status = 'B' WHERE id = $1`, testdata.George.ID)

	// clear George's fields first
	db.MustExec(`UPDATE contacts_contact SET fields = '{}' WHERE id = $1`, testdata.George.ID)

	models.FlushCache()

	// insert a dummy message into the database
	dbMsg := testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.George, "blocked test", models.MsgStatusPending)

	// create a MsgEvent with NewContactFields for a blocked contact
	event := &handler.MsgEvent{
		ContactID:        testdata.George.ID,
		OrgID:            testdata.Org1.ID,
		ChannelID:        testdata.TwilioChannel.ID,
		MsgID:            dbMsg.ID(),
		MsgUUID:          dbMsg.UUID(),
		URN:              testdata.George.URN,
		URNID:            testdata.George.URNID,
		Text:             "blocked test",
		NewContactFields: map[string]string{"gender": "Male"},
	}

	eventJSON, err := json.Marshal(event)
	require.NoError(t, err)

	task := &queue.Task{
		Type:  handler.MsgEventType,
		OrgID: int(testdata.Org1.ID),
		Task:  eventJSON,
	}

	err = handler.QueueHandleTask(rc, testdata.George.ID, task)
	require.NoError(t, err, "error adding task")

	task, err = queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err, "error popping next task")

	err = handler.HandleEvent(ctx, rt, task)
	require.NoError(t, err, "error when handling event")

	// message should be marked as handled (archived for blocked contacts)
	testsuite.AssertQuery(t, db, `SELECT status FROM msgs_msg WHERE id = $1`, dbMsg.ID()).
		Returns("H")

	// contact fields should NOT have been updated (blocked contact)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM contacts_contact WHERE id = $1 AND fields = '{}'`, testdata.George.ID).
		Returns(1)
}

func TestMsgEventNewContactFieldsDynamicGroups(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	// create a dynamic group based on gender field
	group := testdata.InsertContactGroup(db, testdata.Org1, assets.GroupUUID(uuids.New()), "Males", `gender = "Male"`)

	// ensure Bob doesn't have any gender field set
	db.MustExec(`UPDATE contacts_contact SET fields = '{}' WHERE id = $1`, testdata.Bob.ID)

	models.FlushCache()

	// Bob should not be in the Males group initially
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM contacts_contactgroup_contacts WHERE contactgroup_id = $1 AND contact_id = $2`, group.ID, testdata.Bob.ID).
		Returns(0)

	// insert a dummy message into the database
	dbMsg := testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Bob, "dynamic groups test", models.MsgStatusPending)

	// create a MsgEvent with NewContactFields that should trigger dynamic group recalculation
	event := &handler.MsgEvent{
		ContactID:        testdata.Bob.ID,
		OrgID:            testdata.Org1.ID,
		ChannelID:        testdata.TwilioChannel.ID,
		MsgID:            dbMsg.ID(),
		MsgUUID:          dbMsg.UUID(),
		URN:              testdata.Bob.URN,
		URNID:            testdata.Bob.URNID,
		Text:             "dynamic groups test",
		NewContactFields: map[string]string{"gender": "Male"},
	}

	eventJSON, err := json.Marshal(event)
	require.NoError(t, err)

	task := &queue.Task{
		Type:  handler.MsgEventType,
		OrgID: int(testdata.Org1.ID),
		Task:  eventJSON,
	}

	err = handler.QueueHandleTask(rc, testdata.Bob.ID, task)
	require.NoError(t, err, "error adding task")

	task, err = queue.PopNextTask(rc, queue.HandlerQueue)
	require.NoError(t, err, "error popping next task")

	err = handler.HandleEvent(ctx, rt, task)
	require.NoError(t, err, "error when handling event")

	// message should be marked as handled
	testsuite.AssertQuery(t, db, `SELECT status FROM msgs_msg WHERE id = $1`, dbMsg.ID()).
		Returns("H")

	// contact field should have been updated
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM contacts_contact WHERE id = $1 AND fields->$2 = '{"text":"Male"}'::jsonb`, testdata.Bob.ID, testdata.GenderField.UUID).
		Returns(1)

	// Bob should now be in the Males group after dynamic group recalculation
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM contacts_contactgroup_contacts WHERE contactgroup_id = $1 AND contact_id = $2`, group.ID, testdata.Bob.ID).
		Returns(1)
}

func TestTimedEvents(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	rc := rp.Get()
	defer rc.Close()

	defer testsuite.Reset(testsuite.ResetAll)

	// start to start our favorites flow
	testdata.InsertKeywordTrigger(db, testdata.Org1, testdata.Favorites, "start", models.MatchOnly, nil, nil)

	tcs := []struct {
		EventType string
		Contact   *testdata.Contact
		Message   string
		Response  string
		ChannelID models.ChannelID
		OrgID     models.OrgID
	}{
		// 0: start the flow
		{handler.MsgEventType, testdata.Cathy, "start", "What is your favorite color?", testdata.TwitterChannel.ID, testdata.Org1.ID},

		// 1: this expiration does nothing because the times don't match
		{handler.ExpirationEventType, testdata.Cathy, "bad", "", testdata.TwitterChannel.ID, testdata.Org1.ID},

		// 2: this checks that the flow wasn't expired
		{handler.MsgEventType, testdata.Cathy, "red", "Good choice, I like Red too! What is your favorite beer?", testdata.TwitterChannel.ID, testdata.Org1.ID},

		// 3: this expiration will actually take
		{handler.ExpirationEventType, testdata.Cathy, "good", "", testdata.TwitterChannel.ID, testdata.Org1.ID},

		// 4: we won't get a response as we will be out of the flow
		{handler.MsgEventType, testdata.Cathy, "mutzig", "", testdata.TwitterChannel.ID, testdata.Org1.ID},

		// 5: start the parent expiration flow
		{handler.MsgEventType, testdata.Cathy, "parent", "Child", testdata.TwitterChannel.ID, testdata.Org1.ID},

		// 6: respond, should bring us out
		{handler.MsgEventType, testdata.Cathy, "hi", "Completed", testdata.TwitterChannel.ID, testdata.Org1.ID},

		// 7: expiring our child should be a no op
		{handler.ExpirationEventType, testdata.Cathy, "child", "", testdata.TwitterChannel.ID, testdata.Org1.ID},

		// 8: respond one last time, should be done
		{handler.MsgEventType, testdata.Cathy, "done", "Ended", testdata.TwitterChannel.ID, testdata.Org1.ID},

		// 9: start our favorite flow again
		{handler.MsgEventType, testdata.Cathy, "start", "What is your favorite color?", testdata.TwitterChannel.ID, testdata.Org1.ID},
	}

	last := time.Now()
	var sessionID models.SessionID
	var runID models.FlowRunID
	var runExpiration *time.Time

	for i, tc := range tcs {
		time.Sleep(50 * time.Millisecond)

		var task *queue.Task
		if tc.EventType == handler.MsgEventType {
			event := &handler.MsgEvent{
				ContactID: tc.Contact.ID,
				OrgID:     tc.OrgID,
				ChannelID: tc.ChannelID,
				MsgID:     flows.MsgID(1),
				MsgUUID:   flows.MsgUUID(uuids.New()),
				URN:       tc.Contact.URN,
				URNID:     tc.Contact.URNID,
				Text:      tc.Message,
			}

			eventJSON, err := json.Marshal(event)
			assert.NoError(t, err)

			task = &queue.Task{
				Type:  tc.EventType,
				OrgID: int(tc.OrgID),
				Task:  eventJSON,
			}
		} else if tc.EventType == handler.ExpirationEventType {
			var expiration time.Time
			if tc.Message == "bad" {
				expiration = time.Now()
			} else if tc.Message == "child" {
				db.Get(&expiration, `SELECT expires_on FROM flows_flowrun WHERE session_id = $1 AND is_active = FALSE`, sessionID)
				db.Get(&runID, `SELECT id FROM flows_flowrun WHERE session_id = $1 AND is_active = FALSE`, sessionID)
			} else if runExpiration != nil {
				expiration = *runExpiration
			} else {
				// exited runs no longer have expiration set so just fake a value - the task will ignore inactive runs anyway
				expiration = time.Now().Add(time.Hour * 24)
			}

			task = handler.NewExpirationTask(
				tc.OrgID,
				tc.Contact.ID,
				sessionID,
				runID,
				expiration,
			)
		}

		err := handler.QueueHandleTask(rc, tc.Contact.ID, task)
		assert.NoError(t, err, "%d: error adding task", i)

		task, err = queue.PopNextTask(rc, queue.HandlerQueue)
		assert.NoError(t, err, "%d: error popping next task", i)

		err = handler.HandleEvent(ctx, rt, task)
		assert.NoError(t, err, "%d: error when handling event", i)

		if tc.Response != "" {
			testsuite.AssertQuery(t, db, `SELECT text FROM msgs_msg WHERE contact_id = $1 AND created_on > $2 ORDER BY id DESC LIMIT 1`, tc.Contact.ID, last).
				Returns(tc.Response, "%d: response: mismatch", i)
		}

		err = db.Get(&sessionID, `SELECT id FROM flows_flowsession WHERE contact_id = $1 ORDER BY created_on DESC LIMIT 1`, tc.Contact.ID)
		assert.NoError(t, err)

		err = db.Get(&runID, `SELECT id FROM flows_flowrun WHERE contact_id = $1 ORDER BY created_on DESC LIMIT 1`, tc.Contact.ID)
		assert.NoError(t, err)

		err = db.Get(&runExpiration, `SELECT expires_on FROM flows_flowrun WHERE contact_id = $1 ORDER BY created_on DESC LIMIT 1`, tc.Contact.ID)
		assert.NoError(t, err)

		last = time.Now()
	}

	// test the case of a run and session no longer being the most recent but somehow still active, expiration should still work
	r, err := db.QueryContext(ctx, `SELECT id, session_id from flows_flowrun WHERE contact_id = $1 and is_active = FALSE order by created_on asc limit 1`, testdata.Cathy.ID)
	assert.NoError(t, err)
	defer r.Close()
	r.Next()
	r.Scan(&runID, &sessionID)

	expiration := time.Now()

	// set both to be active (this requires us to disable the path change trigger for a bit which asserts flows can't cross back into active status)
	db.MustExec(`ALTER TABLE flows_flowrun DISABLE TRIGGER temba_flowrun_path_change`)
	db.MustExec(`UPDATE flows_flowrun SET is_active = TRUE, status = 'W', expires_on = $2 WHERE id = $1`, runID, expiration)
	db.MustExec(`UPDATE flows_flowsession SET status = 'W' WHERE id = $1`, sessionID)
	db.MustExec(`ALTER TABLE flows_flowrun ENABLE TRIGGER temba_flowrun_path_change`)

	// try to expire the run
	task := handler.NewExpirationTask(
		testdata.Org1.ID,
		testdata.Cathy.ID,
		sessionID,
		runID,
		expiration,
	)

	err = handler.QueueHandleTask(rc, testdata.Cathy.ID, task)
	assert.NoError(t, err)

	task, err = queue.PopNextTask(rc, queue.HandlerQueue)
	assert.NoError(t, err)

	err = handler.HandleEvent(ctx, rt, task)
	assert.NoError(t, err)

	testsuite.AssertQuery(t, db, `SELECT count(*) from flows_flowrun WHERE is_active = FALSE AND status = 'F' AND id = $1`, runID).Returns(1)
	testsuite.AssertQuery(t, db, `SELECT count(*) from flows_flowsession WHERE status = 'F' AND id = $1`, sessionID).Returns(1)
}
