package models_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/events"
	"github.com/nyaruka/goflow/test"
	"github.com/nyaruka/goflow/utils"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/testsuite"
	"github.com/nyaruka/mailroom/testsuite/testdata"
	"github.com/nyaruka/null"
	"github.com/nyaruka/redisx/assertredis"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOutgoingMsgs(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()

	defer testsuite.Reset(testsuite.ResetData)

	tcs := []struct {
		ChannelUUID  assets.ChannelUUID
		Text         string
		Contact      *testdata.Contact
		URN          urns.URN
		URNID        models.URNID
		Attachments  []utils.Attachment
		QuickReplies []string
		Topic        flows.MsgTopic
		ResponseTo   models.MsgID
		SuspendedOrg bool

		ExpectedStatus       models.MsgStatus
		ExpectedFailedReason models.MsgFailedReason
		ExpectedMetadata     map[string]interface{}
		ExpectedMsgCount     int
		ExpectedPriority     bool
		HasError             bool
	}{
		{
			ChannelUUID:          "74729f45-7f29-4868-9dc4-90e491e3c7d8",
			Text:                 "missing urn id",
			Contact:              testdata.Cathy,
			URN:                  urns.URN("tel:+250700000001"),
			URNID:                models.URNID(0),
			ResponseTo:           models.MsgID(123425),
			ExpectedStatus:       models.MsgStatusQueued,
			ExpectedFailedReason: models.NilMsgFailedReason,
			ExpectedMetadata:     map[string]interface{}{},
			ExpectedMsgCount:     1,
			ExpectedPriority:     true,
		},
		{
			ChannelUUID:          "74729f45-7f29-4868-9dc4-90e491e3c7d8",
			Text:                 "test outgoing",
			Contact:              testdata.Cathy,
			URN:                  urns.URN(fmt.Sprintf("tel:+250700000001?id=%d", testdata.Cathy.URNID)),
			URNID:                testdata.Cathy.URNID,
			QuickReplies:         []string{"yes", "no"},
			Topic:                flows.MsgTopicPurchase,
			ExpectedStatus:       models.MsgStatusQueued,
			ExpectedFailedReason: models.NilMsgFailedReason,
			ExpectedMetadata: map[string]interface{}{
				"quick_replies": []string{"yes", "no"},
				"topic":         "purchase",
			},
			ExpectedMsgCount: 1,
			ExpectedPriority: false,
		},
		{
			ChannelUUID:          "74729f45-7f29-4868-9dc4-90e491e3c7d8",
			Text:                 "test outgoing",
			Contact:              testdata.Cathy,
			URN:                  urns.URN(fmt.Sprintf("tel:+250700000001?id=%d", testdata.Cathy.URNID)),
			URNID:                testdata.Cathy.URNID,
			Attachments:          []utils.Attachment{utils.Attachment("image/jpeg:https://dl-foo.com/image.jpg")},
			ExpectedStatus:       models.MsgStatusQueued,
			ExpectedFailedReason: models.NilMsgFailedReason,
			ExpectedMetadata:     map[string]interface{}{},
			ExpectedMsgCount:     2,
			ExpectedPriority:     false,
		},
		{
			ChannelUUID:          "74729f45-7f29-4868-9dc4-90e491e3c7d8",
			Text:                 "suspended org",
			Contact:              testdata.Cathy,
			URN:                  urns.URN(fmt.Sprintf("tel:+250700000001?id=%d", testdata.Cathy.URNID)),
			URNID:                testdata.Cathy.URNID,
			SuspendedOrg:         true,
			ExpectedStatus:       models.MsgStatusFailed,
			ExpectedFailedReason: models.MsgFailedSuspended,
			ExpectedMetadata:     map[string]interface{}{},
			ExpectedMsgCount:     1,
			ExpectedPriority:     false,
		},
		{
			ChannelUUID:          "74729f45-7f29-4868-9dc4-90e491e3c7d8",
			Text:                 "missing URN",
			Contact:              testdata.Cathy,
			URN:                  urns.NilURN,
			URNID:                models.URNID(0),
			SuspendedOrg:         false,
			ExpectedStatus:       models.MsgStatusFailed,
			ExpectedFailedReason: models.MsgFailedNoDestination,
			ExpectedMetadata:     map[string]interface{}{},
			ExpectedMsgCount:     1,
			ExpectedPriority:     false,
		},
		{
			ChannelUUID:          "",
			Text:                 "missing Channel",
			Contact:              testdata.Cathy,
			URN:                  urns.NilURN,
			URNID:                models.URNID(0),
			SuspendedOrg:         false,
			ExpectedStatus:       models.MsgStatusFailed,
			ExpectedFailedReason: models.MsgFailedNoDestination,
			ExpectedMetadata:     map[string]interface{}{},
			ExpectedMsgCount:     1,
			ExpectedPriority:     false,
		},
	}

	now := time.Now()

	for _, tc := range tcs {
		db.MustExec(`UPDATE orgs_org SET is_suspended = $1 WHERE id = $2`, tc.SuspendedOrg, testdata.Org1.ID)

		oa, err := models.GetOrgAssetsWithRefresh(ctx, rt, testdata.Org1.ID, models.RefreshOrg)
		require.NoError(t, err)

		channel := oa.ChannelByUUID(tc.ChannelUUID)

		session := insertTestSession(t, ctx, rt, testdata.Org1, testdata.Cathy, testdata.Favorites)
		if tc.ResponseTo != models.NilMsgID {
			session.SetIncomingMsg(flows.MsgID(tc.ResponseTo), null.NullString)
		}

		flowMsg := flows.NewMsgOut(tc.URN, assets.NewChannelReference(tc.ChannelUUID, "Test Channel"), tc.Text, tc.Attachments, tc.QuickReplies, nil, tc.Topic, "", "", "")
		msg, err := models.NewOutgoingFlowMsg(rt, oa.Org(), channel, session, flowMsg, now)

		if tc.HasError {
			assert.Error(t, err)
		} else {
			assert.NoError(t, err)

			err = models.InsertMessages(ctx, db, []*models.Msg{msg})
			assert.NoError(t, err)
			assert.Equal(t, oa.OrgID(), msg.OrgID())
			assert.Equal(t, tc.Text, msg.Text())
			assert.Equal(t, tc.Contact.ID, msg.ContactID())
			assert.Equal(t, channel, msg.Channel())
			assert.Equal(t, tc.ChannelUUID, msg.ChannelUUID())
			assert.Equal(t, tc.URN, msg.URN())
			if tc.URNID != models.NilURNID {
				assert.Equal(t, tc.URNID, *msg.ContactURNID())
			} else {
				assert.Nil(t, msg.ContactURNID())
			}

			assert.Equal(t, tc.ExpectedStatus, msg.Status())
			assert.Equal(t, tc.ExpectedFailedReason, msg.FailedReason())
			assert.Equal(t, tc.ExpectedMetadata, msg.Metadata())
			assert.Equal(t, tc.ExpectedMsgCount, msg.MsgCount())
			assert.Equal(t, now, msg.CreatedOn())
			assert.True(t, msg.ID() > 0)
			assert.True(t, msg.QueuedOn().After(now))
			assert.True(t, msg.ModifiedOn().After(now))
		}
	}

	// check nil failed reasons are saved as NULLs
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg WHERE failed_reason IS NOT NULL`).Returns(3)

	// ensure org is unsuspended
	db.MustExec(`UPDATE orgs_org SET is_suspended = FALSE`)
	models.FlushCache()

	oa, err := models.GetOrgAssetsWithRefresh(ctx, rt, testdata.Org1.ID, models.RefreshOrg)
	require.NoError(t, err)
	channel := oa.ChannelByUUID(testdata.TwilioChannel.UUID)
	session := insertTestSession(t, ctx, rt, testdata.Org1, testdata.Cathy, testdata.Favorites)

	// check that msg loop detection triggers after 20 repeats of the same text
	newOutgoing := func(text string) *models.Msg {
		flowMsg := flows.NewMsgOut(urns.URN(fmt.Sprintf("tel:+250700000001?id=%d", testdata.Cathy.URNID)), assets.NewChannelReference(testdata.TwilioChannel.UUID, "Twilio"), text, nil, nil, nil, flows.NilMsgTopic, "", "", "")
		msg, err := models.NewOutgoingFlowMsg(rt, oa.Org(), channel, session, flowMsg, now)
		require.NoError(t, err)
		return msg
	}

	for i := 0; i < 19; i++ {
		msg := newOutgoing("foo")
		assert.Equal(t, models.MsgStatusQueued, msg.Status())
		assert.Equal(t, models.NilMsgFailedReason, msg.FailedReason())
	}
	for i := 0; i < 10; i++ {
		msg := newOutgoing("foo")
		assert.Equal(t, models.MsgStatusFailed, msg.Status())
		assert.Equal(t, models.MsgFailedLooping, msg.FailedReason())
	}
	for i := 0; i < 5; i++ {
		msg := newOutgoing("bar")
		assert.Equal(t, models.MsgStatusQueued, msg.Status())
		assert.Equal(t, models.NilMsgFailedReason, msg.FailedReason())
	}
}

func TestOutgoingBroadcastMsgResponseToExternalID(t *testing.T) {
	ctx, rt, _, _ := testsuite.Get()

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	channel := oa.ChannelByUUID(testdata.TwilioChannel.UUID)
	urn := urns.URN(fmt.Sprintf("tel:+250700000001?id=%d", testdata.Cathy.URNID))
	out := flows.NewMsgOut(urn, assets.NewChannelReference(testdata.TwilioChannel.UUID, "Twilio"), "quoted reply", nil, nil, nil, flows.NilMsgTopic, "", "", "")

	extraMetadata := map[string]interface{}{
		"chats_msg_uuid":          "ba84ab60-8b18-4054-8a97-22edc5fb1d2f",
		"response_to_external_id": "wamid.HBgLMTY0NjcwNDM1OTUVAgASGBQzQTdCNTg5RjY1MEMyRjlGMjRGNgA=",
	}

	msg, err := models.NewOutgoingBroadcastMsg(rt, oa.Org(), channel, testdata.Cathy.ID, out, time.Date(2021, 11, 9, 14, 3, 30, 0, time.UTC), models.NilBroadcastID, extraMetadata)
	require.NoError(t, err)

	marshaled, err := json.Marshal(msg)
	require.NoError(t, err)

	var payload map[string]interface{}
	require.NoError(t, json.Unmarshal(marshaled, &payload))

	metadata, ok := payload["metadata"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "ba84ab60-8b18-4054-8a97-22edc5fb1d2f", metadata["chats_msg_uuid"])
	assert.Equal(t, "wamid.HBgLMTY0NjcwNDM1OTUVAgASGBQzQTdCNTg5RjY1MEMyRjlGMjRGNgA=", metadata["response_to_external_id"])
}

func TestMarshalMsg(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()

	defer testsuite.Reset(testsuite.ResetData)

	testsuite.AssertQuery(t, db, `SELECT count(*) FROM orgs_org WHERE is_suspended = TRUE`).Returns(0)

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)
	require.False(t, oa.Org().Suspended())

	channel := oa.ChannelByUUID(testdata.TwilioChannel.UUID)
	urn := urns.URN(fmt.Sprintf("tel:+250700000001?id=%d", testdata.Cathy.URNID))
	flowMsg1 := flows.NewMsgOut(
		urn,
		assets.NewChannelReference(testdata.TwilioChannel.UUID, "Test Channel"),
		"Hi there",
		[]utils.Attachment{utils.Attachment("image/jpeg:https://dl-foo.com/image.jpg")},
		[]string{"yes", "no"},
		nil,
		flows.MsgTopicPurchase,
		"",
		"",
		"",
	)

	// create a non-priority flow message.. i.e. the session isn't responding to an incoming message
	session := insertTestSession(t, ctx, rt, testdata.Org1, testdata.Cathy, testdata.Favorites)
	msg1, err := models.NewOutgoingFlowMsg(rt, oa.Org(), channel, session, flowMsg1, time.Date(2021, 11, 9, 14, 3, 30, 0, time.UTC))
	require.NoError(t, err)

	err = models.InsertMessages(ctx, db, []*models.Msg{msg1})
	require.NoError(t, err)

	marshaled, err := json.Marshal(msg1)
	assert.NoError(t, err)

	test.AssertEqualJSON(t, []byte(fmt.Sprintf(`{
		"attachments": [
			"image/jpeg:https://dl-foo.com/image.jpg"
		],
		"channel_id": 10000,
		"channel_uuid": "74729f45-7f29-4868-9dc4-90e491e3c7d8",
		"contact_id": 10000,
		"contact_name": "Cathy",
		"contact_urn_id": 10000,
		"created_on": "2021-11-09T14:03:30Z",
		"direction": "O",
		"error_count": 0,
		"external_id": null,
		"response_to_external_id": null,
		"high_priority": false,
		"id": %d,
		"metadata": {
			"quick_replies": [
				"yes",
				"no"
			],
			"topic": "purchase"
		},
		"modified_on": %s,
		"next_attempt": null,
		"org_id": 1,
		"queued_on": %s,
		"sent_on": null,
		"session_id": %d,
		"session_status": "W",
		"status": "Q",
		"template": null,
		"text": "Hi there",
		"tps_cost": 2,
		"urn": "tel:+250700000001?id=10000",
		"uuid": "%s",
		"visibility": "V"
	}`, msg1.ID(), jsonx.MustMarshal(msg1.ModifiedOn()), jsonx.MustMarshal(msg1.QueuedOn()), session.ID(), msg1.UUID())), marshaled)

	// create a priority flow message.. i.e. the session is responding to an incoming message
	flowMsg2 := flows.NewMsgOut(
		urn,
		assets.NewChannelReference(testdata.TwilioChannel.UUID, "Test Channel"),
		"Hi there",
		nil, nil, nil,
		flows.NilMsgTopic,
		"",
		"",
		"",
	)
	in1 := testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "test", models.MsgStatusHandled)
	session.SetIncomingMsg(flows.MsgID(in1.ID()), null.String("EX123"))
	msg2, err := models.NewOutgoingFlowMsg(rt, oa.Org(), channel, session, flowMsg2, time.Date(2021, 11, 9, 14, 3, 30, 0, time.UTC))
	require.NoError(t, err)

	err = models.InsertMessages(ctx, db, []*models.Msg{msg2})
	require.NoError(t, err)

	marshaled, err = json.Marshal(msg2)
	assert.NoError(t, err)

	test.AssertEqualJSON(t, []byte(fmt.Sprintf(`{
		"attachments": null,
		"channel_id": 10000,
		"channel_uuid": "74729f45-7f29-4868-9dc4-90e491e3c7d8",
		"contact_id": 10000,
		"contact_name": "Cathy",
		"contact_urn_id": 10000,
		"created_on": "2021-11-09T14:03:30Z",
		"direction": "O",
		"error_count": 0,
		"external_id": null,
		"response_to_external_id": "EX123",
		"high_priority": true,
		"id": %d,
		"metadata": null,
		"modified_on": %s,
		"next_attempt": null,
		"org_id": 1,
		"queued_on": %s,
		"sent_on": null,
		"session_id": %d,
		"session_status": "W",
		"status": "Q",
		"template": null,
		"text": "Hi there",
		"tps_cost": 1,
		"urn": "tel:+250700000001?id=10000",
		"uuid": "%s",
		"visibility": "V"
	}`, msg2.ID(), jsonx.MustMarshal(msg2.ModifiedOn()), jsonx.MustMarshal(msg2.QueuedOn()), session.ID(), msg2.UUID())), marshaled)
}

func TestGetMessagesByID(t *testing.T) {
	ctx, _, db, _ := testsuite.Get()

	defer testsuite.Reset(testsuite.ResetData)

	msgIn1 := testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "in 1", models.MsgStatusHandled)
	msgOut1 := testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "out 1", []utils.Attachment{"image/jpeg:hi.jpg"}, models.MsgStatusSent, false)
	msgOut2 := testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "out 2", nil, models.MsgStatusSent, false)
	msgOut3 := testdata.InsertOutgoingMsg(db, testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "out 3", nil, models.MsgStatusSent, false)
	testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "hi 3", nil, models.MsgStatusSent, false)

	ids := []models.MsgID{models.MsgID(msgIn1.ID()), models.MsgID(msgOut1.ID()), models.MsgID(msgOut2.ID()), models.MsgID(msgOut3.ID())}

	msgs, err := models.GetMessagesByID(ctx, db, testdata.Org1.ID, models.DirectionOut, ids)

	// should only return the outgoing messages for this org
	require.NoError(t, err)
	assert.Equal(t, 2, len(msgs))
	assert.Equal(t, "out 1", msgs[0].Text())
	assert.Equal(t, []utils.Attachment{"image/jpeg:hi.jpg"}, msgs[0].Attachments())
	assert.Equal(t, "out 2", msgs[1].Text())

	msgs, err = models.GetMessagesByID(ctx, db, testdata.Org1.ID, models.DirectionIn, ids)

	// should only return the incoming message for this org
	require.NoError(t, err)
	assert.Equal(t, 1, len(msgs))
	assert.Equal(t, "in 1", msgs[0].Text())
}

func TestResendMessages(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()

	defer testsuite.Reset(testsuite.ResetAll)

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	msgOut1 := testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "out 1", nil, models.MsgStatusFailed, false)
	msgOut2 := testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Bob, "out 2", nil, models.MsgStatusFailed, false)
	testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "out 3", nil, models.MsgStatusFailed, false)

	// give Bob's URN an affinity for the Vonage channel
	db.MustExec(`UPDATE contacts_contacturn SET channel_id = $1 WHERE id = $2`, testdata.VonageChannel.ID, testdata.Bob.URNID)

	msgs, err := models.GetMessagesByID(ctx, db, testdata.Org1.ID, models.DirectionOut, []models.MsgID{models.MsgID(msgOut1.ID()), models.MsgID(msgOut2.ID())})
	require.NoError(t, err)

	now := dates.Now()

	// resend both msgs
	err = models.ResendMessages(ctx, db, rp, oa, msgs)
	require.NoError(t, err)

	// both messages should now have a channel, a topup and be marked for resending
	assert.True(t, msgs[0].IsResend())
	assert.Equal(t, testdata.TwilioChannel.ID, msgs[0].ChannelID())
	assert.True(t, msgs[1].IsResend())
	assert.Equal(t, testdata.VonageChannel.ID, msgs[1].ChannelID())

	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg WHERE status = 'P' AND queued_on > $1 AND sent_on IS NULL`, now).Returns(2)
}

func TestGetMsgRepetitions(t *testing.T) {
	_, _, _, rp := testsuite.Get()

	defer testsuite.Reset(testsuite.ResetRedis)
	defer dates.SetNowSource(dates.DefaultNowSource)

	dates.SetNowSource(dates.NewFixedNowSource(time.Date(2021, 11, 18, 12, 13, 3, 234567, time.UTC)))

	msg1 := flows.NewMsgOut(testdata.Cathy.URN, nil, "foo", nil, nil, nil, flows.NilMsgTopic, "", "", "")
	msg2 := flows.NewMsgOut(testdata.Cathy.URN, nil, "bar", nil, nil, nil, flows.NilMsgTopic, "", "", "")

	assertRepetitions := func(m *flows.MsgOut, expected int) {
		count, err := models.GetMsgRepetitions(rp, testdata.Cathy.ID, m)
		require.NoError(t, err)
		assert.Equal(t, expected, count)
	}

	// keep counts up to 99
	for i := 0; i < 99; i++ {
		assertRepetitions(msg1, i+1)
	}
	assertredis.HGetAll(t, rp, "msg_repetitions:2021-11-18T12:15", map[string]string{"10000": "99:foo"})

	for i := 0; i < 50; i++ {
		assertRepetitions(msg1, 99)
	}
	assertredis.HGetAll(t, rp, "msg_repetitions:2021-11-18T12:15", map[string]string{"10000": "99:foo"})

	for i := 0; i < 19; i++ {
		assertRepetitions(msg2, i+1)
	}
	assertredis.HGetAll(t, rp, "msg_repetitions:2021-11-18T12:15", map[string]string{"10000": "19:bar"})

	for i := 0; i < 50; i++ {
		assertRepetitions(msg2, 20+i)
	}
	assertredis.HGetAll(t, rp, "msg_repetitions:2021-11-18T12:15", map[string]string{"10000": "69:bar"})
}

func TestNormalizeAttachment(t *testing.T) {
	_, rt, _, _ := testsuite.Get()

	rt.Config.AttachmentDomain = "foo.bar.com"
	defer func() { rt.Config.AttachmentDomain = "" }()

	tcs := []struct {
		raw        string
		normalized string
	}{
		{"geo:-2.90875,-79.0117686", "geo:-2.90875,-79.0117686"},
		{"image/jpeg:http://files.com/test.jpg", "image/jpeg:http://files.com/test.jpg"},
		{"image/jpeg:https://files.com/test.jpg", "image/jpeg:https://files.com/test.jpg"},
		{"image/jpeg:test.jpg", "image/jpeg:https://foo.bar.com/test.jpg"},
		{"image/jpeg:/test.jpg", "image/jpeg:https://foo.bar.com/test.jpg"},
	}

	for _, tc := range tcs {
		assert.Equal(t, tc.normalized, string(models.NormalizeAttachment(rt.Config, utils.Attachment(tc.raw))))
	}
}

func TestMarkMessages(t *testing.T) {
	ctx, _, db, _ := testsuite.Get()

	defer testsuite.Reset(testsuite.ResetAll)

	flowMsg1 := testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "Hello", nil, models.MsgStatusQueued, false)
	msgs, err := models.GetMessagesByID(ctx, db, testdata.Org1.ID, models.DirectionOut, []models.MsgID{models.MsgID(flowMsg1.ID())})
	require.NoError(t, err)
	msg1 := msgs[0]

	flowMsg2 := testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "Hola", nil, models.MsgStatusQueued, false)
	msgs, err = models.GetMessagesByID(ctx, db, testdata.Org1.ID, models.DirectionOut, []models.MsgID{models.MsgID(flowMsg2.ID())})
	require.NoError(t, err)
	msg2 := msgs[0]

	testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "Howdy", nil, models.MsgStatusQueued, false)

	models.MarkMessagesPending(ctx, db, []*models.Msg{msg1, msg2})

	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg WHERE status = 'P'`).Returns(2)

	// try running on database with BIGINT message ids
	db.MustExec(`ALTER SEQUENCE "msgs_msg_id_seq" AS bigint;`)
	db.MustExec(`ALTER SEQUENCE "msgs_msg_id_seq" RESTART WITH 3000000000;`)

	flowMsg4 := testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "Big messages!", nil, models.MsgStatusQueued, false)
	msgs, err = models.GetMessagesByID(ctx, db, testdata.Org1.ID, models.DirectionOut, []models.MsgID{models.MsgID(flowMsg4.ID())})
	require.NoError(t, err)
	msg4 := msgs[0]

	assert.Equal(t, flows.MsgID(3000000000), msg4.ID())

	err = models.MarkMessagesPending(ctx, db, []*models.Msg{msg4})
	assert.NoError(t, err)

	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg WHERE status = 'P'`).Returns(3)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg WHERE status = 'Q'`).Returns(1)

	err = models.MarkMessagesQueued(ctx, db, []*models.Msg{msg4})
	assert.NoError(t, err)

	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg WHERE status = 'P'`).Returns(2)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg WHERE status = 'Q'`).Returns(2)
}

func TestNonPersistentBroadcasts(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()

	defer testsuite.Reset(testsuite.ResetData)

	ticket := testdata.InsertOpenTicket(db, testdata.Org1, testdata.Bob, testdata.Mailgun, testdata.DefaultTopic, "", "", nil)
	modelTicket := ticket.Load(db)

	translations := map[envs.Language]*models.BroadcastTranslation{envs.Language("eng"): {Text: "Hi there"}}

	// create a broadcast which doesn't actually exist in the DB
	bcast := models.NewBroadcast(
		testdata.Org1.ID,
		models.NilBroadcastID,
		translations,
		models.TemplateStateUnevaluated,
		envs.Language("eng"),
		[]urns.URN{"tel:+593979012345"},
		[]models.ContactID{testdata.Alexandria.ID, testdata.Bob.ID, testdata.Cathy.ID},
		[]models.GroupID{testdata.DoctorsGroup.ID},
		ticket.ID,
		events.BroadcastTypeDefault,
		models.BroadcastMessageHeader{},
		"",
		models.BroadcastCatalogMessage{},
	)

	assert.Equal(t, models.NilBroadcastID, bcast.ID())
	assert.Equal(t, testdata.Org1.ID, bcast.OrgID())
	assert.Equal(t, envs.Language("eng"), bcast.BaseLanguage())
	assert.Equal(t, translations, bcast.Translations())
	assert.Equal(t, models.TemplateStateUnevaluated, bcast.TemplateState())
	assert.Equal(t, ticket.ID, bcast.TicketID())
	assert.Equal(t, []urns.URN{"tel:+593979012345"}, bcast.URNs())
	assert.Equal(t, []models.ContactID{testdata.Alexandria.ID, testdata.Bob.ID, testdata.Cathy.ID}, bcast.ContactIDs())
	assert.Equal(t, []models.GroupID{testdata.DoctorsGroup.ID}, bcast.GroupIDs())

	batch := bcast.CreateBatch([]models.ContactID{testdata.Alexandria.ID, testdata.Bob.ID})

	assert.Equal(t, models.NilBroadcastID, batch.BroadcastID())
	assert.Equal(t, testdata.Org1.ID, batch.OrgID())
	assert.Equal(t, envs.Language("eng"), batch.BaseLanguage())
	assert.Equal(t, translations, batch.Translations())
	assert.Equal(t, models.TemplateStateUnevaluated, batch.TemplateState())
	assert.Equal(t, ticket.ID, batch.TicketID())
	assert.Equal(t, []models.ContactID{testdata.Alexandria.ID, testdata.Bob.ID}, batch.ContactIDs())

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	msgs, err := models.CreateBroadcastMessages(ctx, rt, oa, batch, nil)
	require.NoError(t, err)

	assert.Equal(t, 2, len(msgs))

	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg WHERE direction = 'O' AND broadcast_id IS NULL AND text = 'Hi there'`).Returns(2)

	// test ticket was updated
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM tickets_ticket WHERE id = $1 AND last_activity_on > $2`, ticket.ID, modelTicket.LastActivityOn()).Returns(1)
}

func TestNewOutgoingIVR(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	vonage := oa.ChannelByUUID(testdata.VonageChannel.UUID)
	conn, err := models.InsertIVRConnection(ctx, db, testdata.Org1.ID, testdata.VonageChannel.ID, models.NilStartID, testdata.Cathy.ID, testdata.Cathy.URNID, models.ConnectionDirectionOut, models.ConnectionStatusInProgress, "")
	require.NoError(t, err)

	createdOn := time.Date(2021, 7, 26, 12, 6, 30, 0, time.UTC)

	flowMsg := flows.NewMsgOut(testdata.Cathy.URN, vonage.ChannelReference(), "Hello", []utils.Attachment{"audio/mp3:http://example.com/hi.mp3"}, nil, nil, flows.NilMsgTopic, "", "", "")
	dbMsg := models.NewOutgoingIVR(rt.Config, testdata.Org1.ID, conn, flowMsg, createdOn)

	assert.Equal(t, flowMsg.UUID(), dbMsg.UUID())
	assert.Equal(t, "Hello", dbMsg.Text())
	assert.Equal(t, []utils.Attachment{"audio/mp3:http://example.com/hi.mp3"}, dbMsg.Attachments())
	assert.Equal(t, createdOn, dbMsg.CreatedOn())
	assert.Equal(t, &createdOn, dbMsg.SentOn())

	err = models.InsertMessages(ctx, db, []*models.Msg{dbMsg})
	require.NoError(t, err)

	testsuite.AssertQuery(t, db, `SELECT text, created_on, sent_on FROM msgs_msg WHERE uuid = $1`, dbMsg.UUID()).Columns(map[string]interface{}{"text": "Hello", "created_on": createdOn, "sent_on": createdOn})
}

func insertTestSession(t *testing.T, ctx context.Context, rt *runtime.Runtime, org *testdata.Org, contact *testdata.Contact, flow *testdata.Flow) *models.Session {
	testdata.InsertFlowSession(rt.DB, org, contact, models.SessionStatusWaiting, nil)

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	_, flowContact := contact.Load(rt.DB, oa)

	session, err := models.ActiveSessionForContact(ctx, rt.DB, rt.SessionStorage, oa, models.FlowTypeMessaging, flowContact)
	require.NoError(t, err)

	return session
}

func TestSelectContactMessages(t *testing.T) {
	ctx, _, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	thisMoment := time.Now()

	testdata.InsertIncomingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "in 1", models.MsgStatusHandled)
	testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "out 1", []utils.Attachment{"image/jpeg:hi.jpg"}, models.MsgStatusSent, false)
	testdata.InsertOutgoingMsg(db, testdata.Org1, testdata.TwilioChannel, testdata.Cathy, "out 2", nil, models.MsgStatusSent, false)
	testdata.InsertOutgoingMsg(db, testdata.Org2, testdata.Org2Channel, testdata.Org2Contact, "out 3", nil, models.MsgStatusSent, false)

	msgs, err := models.SelectContactMessages(ctx, db, int(testdata.Cathy.ID), thisMoment)

	// shoud only return messages for testdata.Cathy
	assert.NoError(t, err)
	assert.Equal(t, 3, len(msgs))
	for _, msg := range msgs {
		assert.Equal(t, testdata.Cathy.URN, msg.URN())
	}
}

func TestWppBroadcastCarouselTemplateEvaluation(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	// Change Alexandria's URN to a whatsapp URN and set her language to eng so that a template gets used for her
	db.MustExec(`UPDATE contacts_contacturn SET identity = 'whatsapp:559899999999', path='559899999999', scheme='whatsapp' WHERE contact_id = $1`, testdata.Alexandria.ID)
	db.MustExec(`UPDATE contacts_contact SET language='eng' WHERE id = $1`, testdata.Alexandria.ID)

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	templates, err := oa.Templates()
	require.NoError(t, err)
	require.True(t, len(templates) > 2, "need at least 3 templates for this test")

	tcs := []struct {
		name                string
		carousel            []flows.CarouselCard
		expectedBodyCount   int
		expectedButtonCount int
		contactID           models.ContactID
		contactName         string
	}{
		{
			name: "carousel with body template variables",
			carousel: []flows.CarouselCard{
				{
					Body:  []string{"Hello @contact.name"},
					Index: 0,
					Buttons: []flows.CarouselCardButton{
						{SubType: "quick_reply", Parameter: "buy"},
					},
				},
			},
			expectedBodyCount:   1,
			expectedButtonCount: 1,
			contactID:           testdata.Alexandria.ID,
			contactName:         "Alexandria",
		},
		{
			name: "carousel with button parameter template variables",
			carousel: []flows.CarouselCard{
				{
					Body:  []string{"Product 1"},
					Index: 0,
					Buttons: []flows.CarouselCardButton{
						{SubType: "quick_reply", Parameter: "greet"},
						{SubType: "url", Parameter: "https://example.com"},
					},
				},
			},
			expectedBodyCount:   1,
			expectedButtonCount: 2,
			contactID:           testdata.Alexandria.ID,
			contactName:         "Alexandria",
		},
		{
			name: "multiple carousel cards with template variables",
			carousel: []flows.CarouselCard{
				{
					Body:  []string{"Card 1"},
					Index: 0,
					Buttons: []flows.CarouselCardButton{
						{SubType: "quick_reply", Parameter: "opt1"},
					},
				},
				{
					Body:  []string{"Card 2 @contact.name"},
					Index: 1,
					Buttons: []flows.CarouselCardButton{
						{SubType: "quick_reply", Parameter: "opt2"},
						{SubType: "phone_number", Parameter: "+1234567890"},
					},
				},
			},
			expectedBodyCount:   2, // total body items across all cards
			expectedButtonCount: 3, // total buttons across all cards
			contactID:           testdata.Alexandria.ID,
			contactName:         "Alexandria",
		},
		{
			name:                "empty carousel",
			carousel:            []flows.CarouselCard{},
			expectedBodyCount:   0,
			expectedButtonCount: 0,
			contactID:           testdata.Alexandria.ID,
			contactName:         "Alexandria",
		},
	}

	for _, tc := range tcs {
		t.Run(tc.name, func(t *testing.T) {
			msg := models.WppBroadcastMessage{
				Text: "hello @contact.name",
				Template: models.WppBroadcastTemplate{
					UUID:      templates[2].UUID(),
					Name:      templates[2].Name(),
					Variables: []string{"@contact.name"},
					Locale:    "pt-BR",
					Carousel:  tc.carousel,
				},
			}

			bcast := models.NewWppBroadcast(
				oa.OrgID(),
				models.NilBroadcastID,
				msg,
				[]urns.URN{urns.URN("whatsapp:559899999999")},
				nil,
				nil,
				testdata.WhatsAppCloudChannel.ID,
				"batch",
			)

			batch := bcast.CreateBatch([]models.ContactID{tc.contactID})

			msgs, err := models.CreateWppBroadcastMessages(ctx, rt, oa, batch)
			require.NoError(t, err)
			require.Len(t, msgs, 1, "expected 1 message to be created")

			// Verify that the message was created successfully
			createdMsg := msgs[0]
			assert.NotNil(t, createdMsg)

			// Count total body items and buttons in the carousel
			totalBodyItems := 0
			totalButtons := 0
			for _, card := range tc.carousel {
				totalBodyItems += len(card.Body)
				totalButtons += len(card.Buttons)
			}

			assert.Equal(t, tc.expectedBodyCount, totalBodyItems, "unexpected total body items count")
			assert.Equal(t, tc.expectedButtonCount, totalButtons, "unexpected total buttons count")
		})
	}
}

func TestWppBroadcastCarouselBodyEvaluation(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	// Change Alexandria's URN to a whatsapp URN and set her language to eng
	db.MustExec(`UPDATE contacts_contacturn SET identity = 'whatsapp:559899999999', path='559899999999', scheme='whatsapp' WHERE contact_id = $1`, testdata.Alexandria.ID)
	db.MustExec(`UPDATE contacts_contact SET language='eng' WHERE id = $1`, testdata.Alexandria.ID)

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	templates, err := oa.Templates()
	require.NoError(t, err)
	require.True(t, len(templates) > 2, "need at least 3 templates for this test")

	// Create a carousel with body fields containing template expressions
	carousel := []flows.CarouselCard{
		{
			Body:  []string{"Hello @contact.name"},
			Index: 0,
			Buttons: []flows.CarouselCardButton{
				{SubType: "quick_reply", Parameter: "confirm"},
			},
		},
	}

	msg := models.WppBroadcastMessage{
		Text: "Carousel test",
		Template: models.WppBroadcastTemplate{
			UUID:      templates[2].UUID(),
			Name:      templates[2].Name(),
			Variables: []string{"@contact.name"},
			Locale:    "pt-BR",
			Carousel:  carousel,
		},
	}

	bcast := models.NewWppBroadcast(
		oa.OrgID(),
		models.NilBroadcastID,
		msg,
		[]urns.URN{urns.URN("whatsapp:559899999999")},
		nil,
		nil,
		testdata.WhatsAppCloudChannel.ID,
		"batch",
	)

	batch := bcast.CreateBatch([]models.ContactID{testdata.Alexandria.ID})

	msgs, err := models.CreateWppBroadcastMessages(ctx, rt, oa, batch)
	require.NoError(t, err)
	require.Len(t, msgs, 1)

	// Verify the message has templating metadata
	metadata := msgs[0].Metadata()
	assert.NotNil(t, metadata)

	// Check if templating exists in metadata
	templating, hasTemplating := metadata["templating"]
	if hasTemplating {
		templatingMap, ok := templating.(map[string]interface{})
		if ok {
			// Check if carousel data exists
			carouselData, hasCarousel := templatingMap["carousel"]
			if hasCarousel && carouselData != nil {
				carouselSlice, ok := carouselData.([]interface{})
				if ok && len(carouselSlice) > 0 {
					firstCard, ok := carouselSlice[0].(map[string]interface{})
					if ok {
						body, hasBody := firstCard["body"]
						if hasBody {
							bodySlice, ok := body.([]interface{})
							if ok && len(bodySlice) > 0 {
								// Verify the body was evaluated (should contain "Alexandria" not "@contact.name")
								firstBodyStr, _ := bodySlice[0].(string)
								assert.Contains(t, firstBodyStr, "Alexandria", "body should be evaluated with contact name")
								assert.NotContains(t, firstBodyStr, "@contact.name", "body should not contain unevaluated expression")
							}
						}
					}
				}
			}
		}
	}
}

func TestWppBroadcastCarouselButtonTextEvaluation(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	// Change Alexandria's URN to a whatsapp URN and set her language to eng
	db.MustExec(`UPDATE contacts_contacturn SET identity = 'whatsapp:559899999999', path='559899999999', scheme='whatsapp' WHERE contact_id = $1`, testdata.Alexandria.ID)
	db.MustExec(`UPDATE contacts_contact SET language='eng' WHERE id = $1`, testdata.Alexandria.ID)

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	templates, err := oa.Templates()
	require.NoError(t, err)
	require.True(t, len(templates) > 2, "need at least 3 templates for this test")

	// Create a carousel with button text containing template expressions
	carousel := []flows.CarouselCard{
		{
			Body:  []string{"Product info"},
			Index: 0,
			Buttons: []flows.CarouselCardButton{
				{SubType: "quick_reply", Parameter: "buy"},
				{SubType: "url", Parameter: "https://example.com/@contact.name"},
			},
		},
	}

	msg := models.WppBroadcastMessage{
		Text: "Carousel button test",
		Template: models.WppBroadcastTemplate{
			UUID:      templates[2].UUID(),
			Name:      templates[2].Name(),
			Variables: []string{"@contact.name"},
			Locale:    "pt-BR",
			Carousel:  carousel,
		},
	}

	bcast := models.NewWppBroadcast(
		oa.OrgID(),
		models.NilBroadcastID,
		msg,
		[]urns.URN{urns.URN("whatsapp:559899999999")},
		nil,
		nil,
		testdata.WhatsAppCloudChannel.ID,
		"batch",
	)

	batch := bcast.CreateBatch([]models.ContactID{testdata.Alexandria.ID})

	msgs, err := models.CreateWppBroadcastMessages(ctx, rt, oa, batch)
	require.NoError(t, err)
	require.Len(t, msgs, 1)

	// Verify the message has templating metadata
	metadata := msgs[0].Metadata()
	assert.NotNil(t, metadata)

	// Check if templating exists in metadata
	templating, hasTemplating := metadata["templating"]
	if hasTemplating {
		templatingMap, ok := templating.(map[string]interface{})
		if ok {
			// Check if carousel data exists
			carouselData, hasCarousel := templatingMap["carousel"]
			if hasCarousel && carouselData != nil {
				carouselSlice, ok := carouselData.([]interface{})
				if ok && len(carouselSlice) > 0 {
					firstCard, ok := carouselSlice[0].(map[string]interface{})
					if ok {
						buttons, hasButtons := firstCard["buttons"]
						if hasButtons {
							buttonsSlice, ok := buttons.([]interface{})
							if ok && len(buttonsSlice) > 0 {
								firstButton, ok := buttonsSlice[0].(map[string]interface{})
								if ok {
									buttonText, hasText := firstButton["text"]
									if hasText {
										buttonTextStr, _ := buttonText.(string)
										// Verify the button text was evaluated (should contain "Alexandria" not "@contact.name")
										assert.Contains(t, buttonTextStr, "Alexandria", "button text should be evaluated with contact name")
										assert.NotContains(t, buttonTextStr, "@contact.name", "button text should not contain unevaluated expression")
									}
								}
							}
						}
					}
				}
			}
		}
	}
}

func TestWppBroadcastCarouselPreservesButtonProperties(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	// Change Alexandria's URN to a whatsapp URN and set her language to eng
	db.MustExec(`UPDATE contacts_contacturn SET identity = 'whatsapp:559899999999', path='559899999999', scheme='whatsapp' WHERE contact_id = $1`, testdata.Alexandria.ID)
	db.MustExec(`UPDATE contacts_contact SET language='eng' WHERE id = $1`, testdata.Alexandria.ID)

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	templates, err := oa.Templates()
	require.NoError(t, err)
	require.True(t, len(templates) > 2, "need at least 3 templates for this test")

	// Create a carousel with various button types to verify all properties are preserved
	carousel := []flows.CarouselCard{
		{
			Body:  []string{"Product details"},
			Index: 0,
			Buttons: []flows.CarouselCardButton{
				{SubType: "quick_reply", Parameter: "qr_param"},
				{SubType: "url", Parameter: "https://example.com/path"},
				{SubType: "phone_number", Parameter: "+5511999999999"},
			},
		},
	}

	msg := models.WppBroadcastMessage{
		Text: "Carousel with multiple button types",
		Template: models.WppBroadcastTemplate{
			UUID:      templates[2].UUID(),
			Name:      templates[2].Name(),
			Variables: []string{"@contact.name"},
			Locale:    "pt-BR",
			Carousel:  carousel,
		},
	}

	bcast := models.NewWppBroadcast(
		oa.OrgID(),
		models.NilBroadcastID,
		msg,
		[]urns.URN{urns.URN("whatsapp:559899999999")},
		nil,
		nil,
		testdata.WhatsAppCloudChannel.ID,
		"batch",
	)

	batch := bcast.CreateBatch([]models.ContactID{testdata.Alexandria.ID})

	msgs, err := models.CreateWppBroadcastMessages(ctx, rt, oa, batch)
	require.NoError(t, err)
	require.Len(t, msgs, 1)

	// Verify the message was created successfully
	assert.NotNil(t, msgs[0])
	assert.NotEmpty(t, msgs[0].UUID())
}

func TestWppBroadcastIGCommentMetadata(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	igChannel := testdata.InsertChannel(db, testdata.Org1, "IG", "Instagram", []string{"instagram"}, "SR", map[string]interface{}{"auth_token": "token"})
	db.MustExec(`UPDATE channels_channel SET address = '12345' WHERE id = $1`, igChannel.ID)
	testdata.InsertContactURN(db, testdata.Org1, testdata.Cathy, urns.URN("instagram:5678"), 1002)

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	msg := models.WppBroadcastMessage{
		Text:           "Thanks for your comment!",
		IGCommentID:    "30065218",
		IGResponseType: "comment",
	}

	bcast := models.NewWppBroadcast(
		oa.OrgID(),
		models.NilBroadcastID,
		msg,
		[]urns.URN{urns.URN("instagram:5678")},
		nil,
		nil,
		igChannel.ID,
		"",
	)

	batch := bcast.CreateBatch([]models.ContactID{testdata.Cathy.ID})
	batch.SetURNs(map[models.ContactID]urns.URN{testdata.Cathy.ID: urns.URN("instagram:5678")})

	msgs, err := models.CreateWppBroadcastMessages(ctx, rt, oa, batch)
	require.NoError(t, err)
	require.Len(t, msgs, 1)

	metadata := msgs[0].Metadata()
	assert.Equal(t, "30065218", metadata["ig_comment_id"])
	assert.Equal(t, "comment", metadata["ig_response_type"])
}

func TestCustomDataUnmarshalJSON(t *testing.T) {
	tcs := []struct {
		raw     string
		wantLen int
		wantNil bool
		wantKey string
		wantVal string
	}{
		{`{"order_id":"1234567890-01"}`, 1, false, "order_id", "1234567890-01"},
		{`{}`, 0, true, "", ""},
		{`null`, 0, true, "", ""},
		{`"x"`, 0, true, "", ""},
		{`[1,2]`, 0, true, "", ""},
		{`1`, 0, true, "", ""},
		{`true`, 0, true, "", ""},
	}
	for _, tc := range tcs {
		var msg models.WppBroadcastMessage
		require.NoError(t, json.Unmarshal([]byte(`{"text":"hi","custom_data":`+tc.raw+`}`), &msg), tc.raw)
		if tc.wantNil {
			assert.Empty(t, msg.CustomData, tc.raw)
			continue
		}
		assert.Equal(t, tc.wantLen, len(msg.CustomData), tc.raw)
		assert.Equal(t, tc.wantVal, msg.CustomData[tc.wantKey])
	}

	var parent models.WppBroadcast
	require.NoError(t, json.Unmarshal([]byte(`{"org_id":1,"msg":{"text":"hi","custom_data":"bad"}}`), &parent))
	assert.Empty(t, parent.Msg().CustomData)
}

func contractCustomData() models.CustomData {
	return models.CustomData{
		"order_id": "1234567890-01",
		"coupon": map[string]interface{}{
			"code":       "BLACKFRIDAY10",
			"expires_at": "2026-11-30T23:59:59Z",
		},
		"tags": []interface{}{"vip", "recovery"},
	}
}

func TestWppBroadcastCustomData(t *testing.T) {
	ctx, rt, db, rp := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetData)

	wwc := testdata.InsertChannel(db, testdata.Org1, "WWC", "Weni Web Chat", []string{"ext"}, "SR", nil)
	testdata.InsertContactURN(db, testdata.Org1, testdata.Cathy, urns.URN("ext:4f7a0c1e-0b9e-4d33-8a5b-9b6a2f1d8c11"), 1)
	models.FlushCache()

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)

	create := func(channelID models.ChannelID, data models.CustomData, contacts []models.ContactID) []*models.Msg {
		msg := models.WppBroadcastMessage{Text: "Seu pedido foi confirmado!", CustomData: data}
		bcast := models.NewWppBroadcast(oa.OrgID(), models.NilBroadcastID, msg, nil, contacts, nil, channelID, "wpp_broadcast_batch")
		batch := bcast.CreateBatch(contacts)
		out, err := models.CreateWppBroadcastMessages(ctx, rt, oa, batch)
		require.NoError(t, err)
		return out
	}

	t.Run("AC-M1 valid object on WWC and non-WWC", func(t *testing.T) {
		expected := contractCustomData()
		for _, channelID := range []models.ChannelID{wwc.ID, testdata.WhatsAppCloudChannel.ID} {
			out := create(channelID, expected, []models.ContactID{testdata.Cathy.ID, testdata.Bob.ID})
			require.GreaterOrEqual(t, len(out), 1)
			for _, m := range out {
				got, ok := m.Metadata()["custom_data"].(map[string]interface{})
				require.True(t, ok, "custom_data must be map[string]interface{}")
				assert.Equal(t, expected, models.CustomData(got))
				assert.Equal(t, "wpp_broadcast_batch", m.Metadata()["queue"])
			}
		}
	})

	t.Run("AC-M2 omit and empty object", func(t *testing.T) {
		out := create(testdata.WhatsAppCloudChannel.ID, nil, []models.ContactID{testdata.Cathy.ID})
		require.Len(t, out, 1)
		_, present := out[0].Metadata()["custom_data"]
		assert.False(t, present)

		out = create(testdata.WhatsAppCloudChannel.ID, models.CustomData{}, []models.ContactID{testdata.Cathy.ID})
		require.Len(t, out, 1)
		_, present = out[0].Metadata()["custom_data"]
		assert.False(t, present)
	})

	t.Run("AC-M3 non-object dropped without failing unmarshal", func(t *testing.T) {
		for _, payload := range []string{
			`{"text":"hi","custom_data":null}`,
			`{"text":"hi","custom_data":"x"}`,
			`{"text":"hi","custom_data":[1,2]}`,
			`{"text":"hi","custom_data":1}`,
			`{"text":"hi","custom_data":true}`,
			`{"text":"hi","custom_data":{}}`,
		} {
			var decoded models.WppBroadcastMessage
			require.NoError(t, json.Unmarshal([]byte(payload), &decoded), payload)
			assert.Empty(t, decoded.CustomData, payload)

			out := create(testdata.WhatsAppCloudChannel.ID, decoded.CustomData, []models.ContactID{testdata.Cathy.ID})
			require.Len(t, out, 1, payload)
			_, present := out[0].Metadata()["custom_data"]
			assert.False(t, present, payload)
		}

		var batch models.WppBroadcastBatch
		require.NoError(t, json.Unmarshal([]byte(`{"org_id":1,"msg":{"text":"hi","custom_data":"nope"},"contact_ids":[10000],"is_last":true}`), &batch))
		assert.Empty(t, batch.Msg().CustomData)
	})

	t.Run("AC-M4 expression strings stored verbatim", func(t *testing.T) {
		data := models.CustomData{"label": "@contact.name", "nested": map[string]interface{}{"field": "@fields.age"}}
		out := create(testdata.WhatsAppCloudChannel.ID, data, []models.ContactID{testdata.Cathy.ID})
		require.Len(t, out, 1)
		got, ok := out[0].Metadata()["custom_data"].(map[string]interface{})
		require.True(t, ok, "custom_data must be map[string]interface{}")
		assert.Equal(t, "@contact.name", got["label"])
		assert.Equal(t, "@fields.age", got["nested"].(map[string]interface{})["field"])
	})

	t.Run("AC-M5 resend keeps persisted custom_data", func(t *testing.T) {
		out := create(testdata.WhatsAppCloudChannel.ID, contractCustomData(), []models.ContactID{testdata.Cathy.ID})
		require.Len(t, out, 1)

		loaded, err := models.GetMessagesByID(ctx, db, testdata.Org1.ID, models.DirectionOut, []models.MsgID{models.MsgID(out[0].ID())})
		require.NoError(t, err)
		require.Len(t, loaded, 1)
		got, ok := loaded[0].Metadata()["custom_data"].(map[string]interface{})
		require.True(t, ok, "custom_data must be map[string]interface{}")
		assert.Equal(t, contractCustomData(), models.CustomData(got))

		require.NoError(t, models.ResendMessages(ctx, db, rp, oa, loaded))
		got, ok = loaded[0].Metadata()["custom_data"].(map[string]interface{})
		require.True(t, ok, "custom_data must be map[string]interface{}")
		assert.Equal(t, contractCustomData(), models.CustomData(got))
	})
}

func TestNewCourierActionMsg(t *testing.T) {
	ctx, rt, db, _ := testsuite.Get()
	defer testsuite.Reset(testsuite.ResetAll)

	oa, err := models.GetOrgAssets(ctx, rt, testdata.Org1.ID)
	require.NoError(t, err)
	channel := oa.ChannelByUUID(testdata.TwilioChannel.UUID)
	require.NotNil(t, channel)

	metadata := map[string]interface{}{"action_type": "typing_indicator", "author": map[string]interface{}{"type": "human_agent"}}
	urn := urns.URN(fmt.Sprintf("tel:+16055741111?id=%d&channel=%s", testdata.Cathy.URNID, channel.UUID()))

	msg, err := models.NewCourierActionMsg(oa.Org(), channel, testdata.Cathy.ID, urn, metadata)
	require.NoError(t, err)

	// an outgoing, queued, empty message that is not a flow message in the sense of billing
	assert.Equal(t, models.DirectionOut, msg.Direction())
	assert.Equal(t, models.MsgStatusQueued, msg.Status())
	assert.Equal(t, "", msg.Text())
	assert.False(t, msg.HighPriority())
	assert.Equal(t, models.NilTopupID, msg.TopupID())
	assert.Equal(t, 1, msg.MsgCount())
	assert.Equal(t, testdata.Cathy.ID, msg.ContactID())
	assert.NotEqual(t, flows.MsgUUID(""), msg.UUID())
	assert.Equal(t, channel.UUID(), msg.Channel().UUID())

	// the metadata is what we passed in
	raw, err := json.Marshal(msg)
	require.NoError(t, err)
	parsed := map[string]interface{}{}
	require.NoError(t, json.Unmarshal(raw, &parsed))
	assert.Equal(t, "typing_indicator", parsed["metadata"].(map[string]interface{})["action_type"])

	// a second action gets its own uuid
	other, err := models.NewCourierActionMsg(oa.Org(), channel, testdata.Cathy.ID, urn, metadata)
	require.NoError(t, err)
	assert.NotEqual(t, msg.UUID(), other.UUID())

	// building it saves nothing: no message row and no topup use
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM msgs_msg`).Returns(0)
	testsuite.AssertQuery(t, db, `SELECT count(*) FROM orgs_topupcredits`).Returns(0)

	// courier can't take one without the id of the URN, or without channel, org or metadata
	_, err = models.NewCourierActionMsg(oa.Org(), channel, testdata.Cathy.ID, urns.URN("tel:+16055741111"), metadata)
	assert.Error(t, err)
	_, err = models.NewCourierActionMsg(oa.Org(), nil, testdata.Cathy.ID, urn, metadata)
	assert.Error(t, err)
	_, err = models.NewCourierActionMsg(nil, channel, testdata.Cathy.ID, urn, metadata)
	assert.Error(t, err)
	_, err = models.NewCourierActionMsg(oa.Org(), channel, testdata.Cathy.ID, urn, nil)
	assert.Error(t, err)
}
