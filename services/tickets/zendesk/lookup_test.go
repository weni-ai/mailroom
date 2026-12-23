package zendesk

import (
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/goflow/flows"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestLookupTicketStatusTimeoutNoRetryAndSharedClientUnchanged(t *testing.T) {
	var calls int
	var observedDeadline time.Duration
	var hasDeadline bool

	sharedClient := &http.Client{
		Timeout: 15 * time.Second,
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			calls++
			if dl, ok := req.Context().Deadline(); ok {
				hasDeadline = true
				observedDeadline = time.Until(dl)
			}
			return &http.Response{
				StatusCode: http.StatusServiceUnavailable,
				Header:     make(http.Header),
				Body:       io.NopCloser(bytes.NewBufferString("Service Unavailable")),
				Request:    req,
			}, nil
		}),
	}
	sharedRetries := httpx.NewFixedRetries(time.Millisecond, time.Millisecond)

	svc := &service{
		restClient: NewRESTClient(sharedClient, sharedRetries, "d3v-nyaruka", "orig-token", nil, nil),
	}

	var logged []*flows.HTTPLog
	status, err := svc.LookupTicketStatus(1234, func(l *flows.HTTPLog) {
		logged = append(logged, l)
	})

	require.Error(t, err)
	assert.Contains(t, err.Error(), "503")
	assert.Empty(t, status)
	assert.Equal(t, 1, calls, "503 response must not be retried")
	assert.True(t, hasDeadline, "lookup request must have a context deadline")
	assert.LessOrEqual(t, observedDeadline, statusLookupTimeout)
	assert.Greater(t, observedDeadline, statusLookupTimeout-2*time.Second)

	// Shared client and retry config must remain untouched.
	assert.Equal(t, 15*time.Second, sharedClient.Timeout)
	assert.Same(t, sharedRetries, svc.restClient.httpRetries)
	assert.Len(t, logged, 1)
}

func TestLookupTicketStatusRedactsOriginalAndRefreshedToken(t *testing.T) {
	origToken := "orig-secret-token-123"
	refreshedToken := "refreshed-secret-token-456"

	var showManyCalls int
	client := &http.Client{
		Timeout: 15 * time.Second,
		Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if strings.Contains(req.URL.Path, "/oauth/tokens") {
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(bytes.NewBufferString(`{"access_token":"` + refreshedToken + `","refresh_token":"new-refresh","token_type":"bearer"}`)),
					Request:    req,
				}, nil
			}
			showManyCalls++
			if showManyCalls == 1 {
				return &http.Response{
					StatusCode: http.StatusUnauthorized,
					Header:     http.Header{"Content-Type": []string{"application/json"}},
					Body:       io.NopCloser(bytes.NewBufferString(`{"error":"invalid_token"}`)),
					Request:    req,
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(bytes.NewBufferString(`{"tickets":[{"id":1234,"status":"solved"}]}`)),
				Request:    req,
			}, nil
		}),
	}

	oauth := &OAuthConfig{
		ClientID:     "client-id",
		ClientSecret: "client-secret",
		RefreshToken: "old-refresh-token",
	}
	svc := &service{
		restClient: NewRESTClient(client, nil, "d3v-nyaruka", origToken, nil, oauth),
	}

	var logged []*flows.HTTPLog
	status, err := svc.LookupTicketStatus(1234, func(l *flows.HTTPLog) {
		logged = append(logged, l)
	})

	require.NoError(t, err)
	assert.Equal(t, "solved", status)
	require.Len(t, logged, 1)
	assert.NotContains(t, logged[0].Request, origToken)
	assert.NotContains(t, logged[0].Request, refreshedToken)
	assert.Contains(t, logged[0].Request, flows.RedactionMask)
}

func TestLookupRedactorIgnoresEmptyTokens(t *testing.T) {
	redactor := newLookupRedactor("", "real-token", "")
	out := redactor("Bearer real-token hello")
	assert.Equal(t, "Bearer "+flows.RedactionMask+" hello", out)

	noop := newLookupRedactor("", "")
	assert.Equal(t, "unchanged text", noop("unchanged text"))
}
