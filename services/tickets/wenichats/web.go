package wenichats

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/buger/jsonparser"
	"github.com/go-chi/chi"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/mailroom/core/humansupport"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/mailroom/services/tickets"
	"github.com/nyaruka/mailroom/web"
	"github.com/pkg/errors"
	"github.com/sirupsen/logrus"
)

var (
	mb5   = 5 * 1024 * 1024
	mb16  = 16 * 1024 * 1024
	mb100 = 100 * 1024 * 1024
)

// callbackMaxBodyBytes is the maximum size of the body of a chats-engine callback (1 MiB). A bigger body gets a 400.
const callbackMaxBodyBytes = 1 << 20

var mediaTypeMaxBodyBytes = map[string]int{
	"text/plain":                    mb100,
	"application/pdf":               mb100,
	"application/vnd.ms-powerpoint": mb100,
	"application/msword":            mb100,
	"application/vnd.ms-excel":      mb100,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document":   mb100,
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": mb100,
	"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":         mb100,
	"audio/aac": mb16, "audio/mp4": mb16, "audio/mpeg": mb16, "audio/amr": mb16,
	"image/jpeg": mb5, "image/png": mb5,
	"video/mp4": mb16, "video/3gp": mb16,
}

func init() {
	base := "/mr/tickets/types/wenichats"
	web.RegisterJSONRoute(http.MethodPost, base+"/event_callback/{ticketer:[a-f0-9\\-]+}/{ticket:[a-f0-9\\-]+}", web.WithHTTPLogs(handleEventCallback))
}

type eventCallbackRequest struct {
	Type    string          `json:"type"`
	Content MessageResponse `json:"content"`
}

func handleEventCallback(ctx context.Context, rt *runtime.Runtime, r *http.Request, l *models.HTTPLogger) (interface{}, int, error) {
	ticketUUID := uuids.UUID(chi.URLParam(r, "ticket"))

	ticket, _, _, err := tickets.FromTicketUUID(ctx, rt, flows.TicketUUID(ticketUUID), typeWenichats)
	if err != nil {
		return errors.Errorf("no such ticket %s", ticketUUID), http.StatusNotFound, nil
	}

	oa, err := models.GetOrgAssets(ctx, rt, ticket.OrgID())
	if err != nil {
		return err, http.StatusBadRequest, nil
	}

	// read one byte more than the limit to know if the body is too big
	body, err := io.ReadAll(io.LimitReader(r.Body, callbackMaxBodyBytes+1))
	if err != nil {
		return err, http.StatusBadRequest, nil
	}
	if len(body) > callbackMaxBodyBytes {
		return errors.Errorf("body exceeds the limit of %d bytes", callbackMaxBodyBytes), http.StatusBadRequest, nil
	}

	eventType, err := jsonparser.GetString(body, "type")
	if err != nil {
		return err, http.StatusBadRequest, nil
	}

	switch eventType {
	case "msg.create":
		eMsg := &eventCallbackRequest{}
		if err := json.Unmarshal([]byte(body), eMsg); err != nil {
			logrus.Errorf("error unmarshalling event callback request: %v", err)
			return err, http.StatusInternalServerError, nil
		}

		eMsg.Content.Text = rewriteMediaLinks(eMsg.Content.Text)

		extraMetadata := map[string]interface{}{
			"chats_msg_uuid": eMsg.Content.UUID,
		}
		if eMsg.Content.ReplyTo != nil && eMsg.Content.ReplyTo.ExternalID != "" {
			extraMetadata["response_to_external_id"] = eMsg.Content.ReplyTo.ExternalID
		}

		// replies of human support of a WWC contact say who wrote them. The user is read only through the struct
		// that has no last name, and a user that can't be read only degrades the author.
		var replyUser struct {
			Content struct {
				User *humansupport.RoomCallbackUser `json:"user"`
			} `json:"content"`
		}
		_ = json.Unmarshal(body, &replyUser)
		if author := humansupport.ReplyAuthor(ctx, rt, oa, ticket, replyUser.Content.User); author != nil {
			extraMetadata["author"] = author
		}

		if eMsg.Content.Catalog.HasCatalog() {
			header, footer, catalog, catalogMeta := eMsg.Content.Catalog.BroadcastParts()
			for k, v := range catalogMeta {
				extraMetadata[k] = v
			}

			// Delivery reads the catalog wording from metadata and sends msg.Text as a separate plain message.
			catalogBody, headerText, bodyErr := catalogReplyBody(eMsg.Content.Text, header.Text)

			if bodyErr != nil {
				return bodyErr, http.StatusBadRequest, nil
			}

			extraMetadata["body"] = catalogBody
			if headerText != "" {
				extraMetadata["header"] = headerText
				header.Text = headerText
			} else {
				header = models.BroadcastMessageHeader{}
			}

			msg, err := tickets.SendReplyWithCatalog(ctx, rt, ticket, "", nil, extraMetadata, header, footer, catalog)
			if err != nil {
				return errors.Wrapf(err, "error on send ticket catalog reply"), http.StatusBadRequest, nil
			}
			if msg == nil {
				return errors.New("catalog reply was not created"), http.StatusBadRequest, nil
			}
			return map[string]string{"status": "handled"}, http.StatusOK, nil
		}

		attachments := []*tickets.File{}
		for _, a := range eMsg.Content.Media {
			file, err := prepareAttachmentFile(a)
			if err != nil {
				return errors.Wrapf(err, "error preparing attachment file '%s'", a.URL), http.StatusInternalServerError, nil
			}
			attachments = append(attachments, file)
		}

		txtMsg := strings.TrimSpace(eMsg.Content.Text)
		if txtMsg != "" || len(attachments) > 0 {
			_, err = tickets.SendReply(ctx, rt, ticket, txtMsg, attachments, extraMetadata)
			if err != nil {
				logrus.Errorf("error on send ticket reply: %v", err)
				return errors.Wrapf(err, "error on send ticket reply"), http.StatusBadRequest, nil
			}
		}
	case "room.update":
		wasOpen := ticket.Status() == models.TicketStatusOpen

		err = tickets.Close(ctx, rt, oa, ticket, false, nil, "")
		if err != nil {
			return errors.Wrapf(err, "error on close ticket"), http.StatusInternalServerError, nil
		}

		// only a real transition from open to closed ends the human support. If the milestone can't be queued it is
		// kept as pending and the answer is still 200. Only if it can't even be kept the answer is 500, so
		// chats-engine delivers the event again.
		if wasOpen && humansupport.InScopeTicketer(oa, ticket) {
			if err := humansupport.EmitEnded(ctx, rt, oa, ticket); err != nil {
				logrus.WithFields(logrus.Fields{"ticket_uuid": ticket.UUID(), "contact_id": ticket.ContactID()}).WithError(err).Error("error emitting human support ended milestone")
				return errors.New("error on emit human support ended"), http.StatusInternalServerError, nil
			}
		}
	case "msg.read":
		return handleMsgRead(ctx, rt, oa, ticket, body)
	case "typing.start":
		return handleTypingStart(ctx, rt, oa, ticket, body)
	default:
		return errors.New("invalid event type"), http.StatusBadRequest, nil
	}

	return map[string]string{"status": "handled"}, http.StatusOK, nil
}

var roomUUIDRegex = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// handleMsgRead queues a `read` status for the shopper messages the agent has read
func handleMsgRead(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, ticket *models.Ticket, body []byte) (interface{}, int, error) {
	var req struct {
		Content humansupport.MsgReadContent `json:"content"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return errors.New("invalid msg.read content"), http.StatusBadRequest, nil
	}
	if !roomUUIDRegex.MatchString(req.Content.Room) {
		return errors.New("invalid msg.read room"), http.StatusBadRequest, nil
	}
	// the number of ids is checked as received, before the invalid ones are discarded
	if !humansupport.IsValidIDCount(len(req.Content.ExternalIDs)) {
		return errors.Errorf("msg.read needs between 1 and %d external_ids", humansupport.MaxStatusIDs), http.StatusBadRequest, nil
	}

	ids := humansupport.FilterExternalIDs(req.Content.ExternalIDs)
	if len(ids) > 0 {
		// a failure here is answered with 500 so chats-engine delivers the event again
		if err := humansupport.EmitRead(ctx, rt, oa, ticket, ids); err != nil {
			return errors.New("error on emit read status"), http.StatusInternalServerError, nil
		}
	}
	return map[string]string{"status": "handled"}, http.StatusOK, nil
}

// handleTypingStart queues a typing indicator with the author. It is a heartbeat that is replaced by the next one, so
// a failure is logged and the answer is still 200.
func handleTypingStart(ctx context.Context, rt *runtime.Runtime, oa *models.OrgAssets, ticket *models.Ticket, body []byte) (interface{}, int, error) {
	var req struct {
		Content humansupport.TypingStartContent `json:"content"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		return errors.New("invalid typing.start content"), http.StatusBadRequest, nil
	}
	if !roomUUIDRegex.MatchString(req.Content.Room) {
		return errors.New("invalid typing.start room"), http.StatusBadRequest, nil
	}
	if req.Content.User == nil {
		return errors.New("typing.start needs a user"), http.StatusBadRequest, nil
	}

	if err := humansupport.EmitTypingStart(ctx, rt, oa, ticket, req.Content.User); err != nil {
		logrus.WithFields(logrus.Fields{"ticket_uuid": ticket.UUID(), "contact_id": ticket.ContactID()}).WithError(err).Error("error emitting typing indicator")
	}
	return map[string]string{"status": "handled"}, http.StatusOK, nil
}

func prepareAttachmentFile(m Attachment) (*tickets.File, error) {
	file, err := tickets.FetchFileWithMaxSize(m.URL, nil, 100*1024*1024)
	if err != nil {
		return nil, errors.Wrapf(err, "error fetching ticket file '%s'", m.URL)
	}
	file.ContentType = m.ContentType

	maxBodyBytes := mediaTypeMaxBodyBytes[file.ContentType]
	if maxBodyBytes == 0 {
		maxBodyBytes = mb100
	}
	bodyReader := io.LimitReader(file.Body, int64(maxBodyBytes)+1)
	bodyBytes, err := io.ReadAll(bodyReader)
	if err != nil {
		return nil, errors.Wrapf(err, "error reading ticket file '%s'", m.URL)
	}

	if bodyReader.(*io.LimitedReader).N <= 0 {
		return nil, fmt.Errorf("unable to send media type %s because response body exceeds %d bytes limit", file.ContentType, maxBodyBytes)

	}
	file.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	return file, nil
}
