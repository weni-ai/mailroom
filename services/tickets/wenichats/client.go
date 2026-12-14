package wenichats

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gomodule/redigo/redis"
	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/mailroom/core/models"
	"github.com/nyaruka/mailroom/runtime"
	"github.com/nyaruka/null"
	"github.com/pkg/errors"
)

type baseClient struct {
	httpClient  *http.Client
	httpRetries *httpx.RetryConfig
	authToken   string
	baseURL     string
	rtCfg       *runtime.Config
	redisPool   *redis.Pool
}

func newBaseClient(httpClient *http.Client, httpRetries *httpx.RetryConfig, baseURL, authToken string, rtCfg *runtime.Config, redisPool *redis.Pool) baseClient {

	return baseClient{
		httpClient:  httpClient,
		httpRetries: httpRetries,
		authToken:   authToken,
		baseURL:     baseURL,
		rtCfg:       rtCfg,
		redisPool:   redisPool,
	}
}

type errorResponse struct {
	Detail json.RawMessage `json:"detail"`
}

func (c *baseClient) request(method, url string, params *url.Values, payload, response interface{}) (*httpx.Trace, error) {
	return c.requestContext(context.Background(), method, url, params, payload, response)
}

func (c *baseClient) requestContext(ctx context.Context, method, url string, params *url.Values, payload, response interface{}) (*httpx.Trace, error) {
	pjson, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	data := strings.NewReader(string(pjson))
	req, err := httpx.NewRequest(method, url, data, nil)
	if err != nil {
		return nil, err
	}
	req = req.WithContext(ctx)
	req.Header.Add("Content-Type", "application/json")
	if c.authToken != "" {
		req.Header.Add("Authorization", "Bearer "+c.authToken)
	}

	if params != nil {
		req.URL.RawQuery = params.Encode()
	}

	trace, err := httpx.DoTrace(c.httpClient, req, c.httpRetries, nil, -1)
	if err != nil {
		return trace, err
	}

	if trace.Response.StatusCode >= 400 {
		response := &errorResponse{}
		err := jsonx.Unmarshal(trace.ResponseBody, response)
		if err != nil {
			return trace, errors.Wrap(err, fmt.Sprintf("couldn't parse error response: %v", string(trace.ResponseBody)))
		}
		detail := strings.TrimSpace(string(response.Detail))
		if len(response.Detail) > 0 {
			var detailStr string
			if json.Unmarshal(response.Detail, &detailStr) == nil {
				detail = strings.TrimSpace(detailStr)
			}
		}
		if detail == "" {
			body := strings.TrimSpace(string(trace.ResponseBody))
			if body != "" {
				detail = fmt.Sprintf("request failed with status %d: %s", trace.Response.StatusCode, body)
			} else {
				detail = fmt.Sprintf("request failed with status %d", trace.Response.StatusCode)
			}
		}
		return trace, errors.New(detail)
	}

	if response != nil {
		err = json.Unmarshal(trace.ResponseBody, response)
		return trace, errors.Wrap(err, "couldn't parse response body")
	}

	return trace, nil
}

func (c *baseClient) post(url string, payload, response interface{}) (*httpx.Trace, error) {
	return c.request("POST", url, nil, payload, response)
}

func (c *baseClient) get(url string, params *url.Values, response interface{}) (*httpx.Trace, error) {
	return c.request("GET", url, params, nil, response)
}

func (c *baseClient) patch(url string, params *url.Values, payload, response interface{}) (*httpx.Trace, error) {
	return c.request("PATCH", url, nil, payload, response)
}

type Client struct {
	baseClient
}

func NewClient(httpClient *http.Client, httpRetries *httpx.RetryConfig, baseURL, authToken string, rtCfg *runtime.Config, redisPool *redis.Pool) *Client {
	return &Client{
		baseClient: newBaseClient(httpClient, httpRetries, baseURL, authToken, rtCfg, redisPool),
	}
}

func (c *Client) CreateRoom(room *RoomRequest) (*RoomResponse, *httpx.Trace, error) {
	url := c.baseURL + "/rooms/"
	response := &RoomResponse{}
	trace, err := c.post(url, room, response)
	if err != nil {
		return nil, trace, err
	}
	return response, trace, nil
}

func (c *Client) UpdateRoom(roomUUID string, room *RoomRequest) (*RoomResponse, *httpx.Trace, error) {
	url := fmt.Sprintf("%s/rooms/%s/", c.baseURL, roomUUID)
	response := &RoomResponse{}
	trace, err := c.patch(url, nil, room, response)
	if err != nil {
		return nil, trace, err
	}
	return response, trace, nil
}

func (c *Client) CloseRoom(roomUUID string) (*RoomResponse, *httpx.Trace, error) {
	url := fmt.Sprintf("%s/rooms/%s/close/", c.baseURL, roomUUID)
	response := &RoomResponse{}
	trace, err := c.patch(url, nil, nil, response)
	if err != nil {
		return nil, trace, err
	}
	return response, trace, nil
}

func (c *Client) SendHistoryBatch(roomUUID string, history []HistoryMessage) (*httpx.Trace, error) {
	url := fmt.Sprintf("%s/rooms/%s/history/", c.baseURL, roomUUID)
	return c.post(url, history, nil)
}

func (c *Client) CreateMessage(msg *MessageRequest) (*MessageResponse, *httpx.Trace, error) {
	url := fmt.Sprintf("%s/msgs/", c.baseURL)
	response := &MessageResponse{}
	trace, err := c.post(url, msg, response)
	if err != nil {
		return nil, trace, err
	}
	return response, trace, nil
}

func (c *Client) GetQueues(params *url.Values) (*QueuesResponse, *httpx.Trace, error) {
	url := fmt.Sprintf("%s/queues/", c.baseURL)
	response := &QueuesResponse{}
	trace, err := c.get(url, params, response)
	if err != nil {
		return nil, trace, err
	}
	return response, trace, nil
}

type ProjectInfo struct {
	ProjectUUID string `json:"uuid,omitempty"`
	ProjectName string `json:"name,omitempty"`
}

type RoomRequest struct {
	TicketUUID   string                 `json:"ticket_uuid,omitempty"`
	QueueUUID    string                 `json:"queue_uuid,omitempty"`
	UserEmail    string                 `json:"user_email,omitempty"`
	SectorUUID   string                 `json:"sector_uuid,omitempty"`
	Contact      *Contact               `json:"contact,omitempty"`
	CreatedOn    *time.Time             `json:"created_on,omitempty"`
	CustomFields map[string]interface{} `json:"custom_fields,omitempty"`
	CallbackURL  string                 `json:"callback_url,omitempty"`
	FlowUUID     assets.FlowUUID        `json:"flow_uuid,omitempty"`
	IsAnon       bool                   `json:"is_anon,omitempty"`
	History      []HistoryMessage       `json:"history,omitempty"`
	ProjectInfo  *ProjectInfo           `json:"project_info,omitempty"`
	Protocol     string                 `json:"protocol"`
}

type Contact struct {
	ExternalID   string                 `json:"external_id,omitempty"`
	Name         string                 `json:"name,omitempty"`
	Email        string                 `json:"email,omitempty"`
	Phone        string                 `json:"phone,omitempty"`
	CustomFields map[string]interface{} `json:"custom_fields,omitempty"`
	URN          string                 `json:"urn,omitempty"`
	Groups       []Group                `json:"groups,omitempty"`
}

type RoomResponse struct {
	UUID string `json:"uuid"`
	User struct {
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Email     string `json:"email"`
	} `json:"user"`
	Contact struct {
		ExternalID   string                 `json:"external_id"`
		Name         string                 `json:"name"`
		Email        string                 `json:"email"`
		Status       string                 `json:"status"`
		Phone        string                 `json:"phone"`
		CustomFields map[string]interface{} `json:"custom_fields"`
		CreatedOn    time.Time              `json:"created_on"`
	} `json:"contact"`
	Queue struct {
		UUID       string    `json:"uuid"`
		CreatedOn  time.Time `json:"created_on"`
		ModifiedOn time.Time `json:"modified_on"`
		Name       string    `json:"name"`
		Sector     string    `json:"sector"`
	} `json:"queue"`
	CreatedOn    time.Time              `json:"created_on"`
	ModifiedOn   time.Time              `json:"modified_on"`
	IsActive     bool                   `json:"is_active"`
	CustomFields map[string]interface{} `json:"custom_fields"`
	CallbackURL  string                 `json:"callback_url"`
}

type HistoryMessage struct {
	Text        string       `json:"text"`
	Direction   string       `json:"direction"`
	Attachments []Attachment `json:"attachments"`
	CreatedOn   time.Time    `json:"created_on"`
}

type MessageRequest struct {
	Room        string          `json:"room"`
	Text        string          `json:"text"`
	CreatedOn   time.Time       `json:"created_on"`
	Direction   string          `json:"direction"`
	Attachments []Attachment    `json:"attachments"`
	Metadata    json.RawMessage `json:"metadata,omitempty"`
	ExternalID  null.String     `json:"external_id,omitempty"`
}

type MessageResponse struct {
	UUID    string      `json:"uuid"`
	User    interface{} `json:"user"`
	Room    string      `json:"room"`
	Contact struct {
		UUID         string `json:"uuid"`
		Name         string `json:"name"`
		Email        string `json:"email"`
		Status       string `json:"status"`
		Phone        string `json:"phone"`
		CustomFields struct {
		} `json:"custom_fields"`
		CreatedOn time.Time `json:"created_on"`
	} `json:"contact"`
	Text      string          `json:"text"`
	Seen      bool            `json:"seen"`
	Media     []Attachment    `json:"media"`
	CreatedOn string          `json:"created_on"`
	Catalog   *CatalogContent `json:"catalog,omitempty"`
	ReplyTo   *struct {
		ExternalID string `json:"external_id"`
	} `json:"reply_to,omitempty"`
}

// CatalogContent is a product catalog sent by a Chats agent to the contact.
type CatalogContent struct {
	Products    []flows.ProductEntry `json:"products,omitempty"`
	Action      string               `json:"action,omitempty"`
	SendCatalog bool                 `json:"send_catalog,omitempty"`
	Carousel    bool                 `json:"carousel,omitempty"`
	Header      string               `json:"header,omitempty"`
	Footer      string               `json:"footer,omitempty"`
}

func (c *CatalogContent) HasCatalog() bool {
	if c == nil {
		return false
	}
	return c.Carousel || c.SendCatalog || len(c.Products) > 0
}

func (c *CatalogContent) BroadcastParts() (models.BroadcastMessageHeader, string, models.BroadcastCatalogMessage, map[string]interface{}) {
	header := models.BroadcastMessageHeader{}
	if c.Header != "" {
		header = models.BroadcastMessageHeader{Type: "text", Text: c.Header}
	}

	catalog := models.BroadcastCatalogMessage{
		Products:         c.Products,
		ActionButtonText: c.Action,
		SendCatalog:      c.SendCatalog,
		Carousel:         c.Carousel,
	}

	extra := map[string]interface{}{}
	if c.Carousel {
		extra["product_carousel"] = true
	}
	if c.Action != "" {
		extra["action"] = c.Action
	}
	return header, c.Footer, catalog, extra
}

type Attachment struct {
	ContentType string `json:"content_type"`
	URL         string `json:"url"`
}

type baseResponse struct {
	Count    int    `json:"count"`
	Next     string `json:"next"`
	Previous string `json:"previous"`
}

type QueuesResponse struct {
	baseResponse
	Results []Queue `json:"results"`
}

type Queue struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

type Group struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

const (
	tokenCacheKey = "internal-user-token"
	tokenExpiry   = 6 * time.Hour
	lockTimeout   = 10 * time.Second
)

type authResponse struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}
