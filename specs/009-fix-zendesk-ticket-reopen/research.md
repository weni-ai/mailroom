# Research: Fix Zendesk ticket reopen after close

The spec settles the main approach and its rejected alternatives. This file covers what reading the code added.

## R1. Source of the Zendesk status

- **Decision**: call the existing `RESTClient.ShowManyTickets` with one ID, and match the returned ticket by that ID.
- **Rationale**: the sync already uses it, and it returns the untranslated status. A missing ticket is simply absent from the list, which maps to `status_unknown`.
- **Alternatives considered**: a new `GET /tickets/{id}.json` method adds client code for the same data. The last webhook status is not stored and is localized.

## R2. Timeout without affecting other callers

- **Decision**: copy the `RESTClient` and its `http.Client`, set `Timeout` to a named 5 s constant on the copy, and set `httpRetries` to `nil`.
- **Rationale**: `goflow.HTTP` returns a client shared by the whole process, so changing it in place would affect webhooks and other ticketers. `httpx` does not retry when the config is `nil`. The copied client keeps the same transport and connection pool.
- **Token refresh**: the `oauth` field is a pointer, so the copy shares the rotated refresh token, and `OnRefresh` still saves the new tokens.
- **Testing**: `httpx.MockRequestor` ignores the `http.Client`, so flow tests cannot prove the timeout. A test in `service_test.go` uses a custom `http.RoundTripper` to check the request deadline and that the original client is unchanged.
- **Alternatives considered**: a context deadline would require changing every client method, since they take no context.

## R3. Redaction after a token refresh

- **Decision**: build the redactor for the lookup log after the call, from the original token and the token then held by the copied client. Ignore an empty token.
- **Rationale**: `service.redactor` only knows the token the service was built with. After a 401 and refresh, the returned trace carries the new token in its `Authorization` header. The refresh request is not in the returned trace, so the client secret is not logged.
- **Empty token**: `utils.NewRedactor` uses `strings.NewReplacer`, where an empty value matches between all characters and would ruin the log.
- **Alternatives considered**: changing the redactor for all service calls fixes the same gap elsewhere, but is outside this change (XVII).

## R4. Useful error for a failed lookup

- **Decision**: include the HTTP status code when wrapping the lookup error.
- **Rationale**: `baseClient.request` builds its error only from the `description` field. A 503 without a JSON body gives an empty message, so the Warn log would say nothing.
- **Note**: the trace has no response on a connection error or timeout, so check `trace.Response` for `nil`.

## R5. Storing the lookup trace

- **Decision**: use a local `models.HTTPLogger`, insert it right after the lookup, and log an insert failure as an error without failing the request.
- **Rationale**: `cron.go` already does this. `web.WithHTTPLogs` would return 500 after the message was sent.

## R6. Final-close guard

- **Decision**: in `handleTicketerWebhook`, return `handled` before `tickets.Close` when `zendeskStatusIsFinal` is true and the ticket is closed. Apply it only to `status_changed`.
- **Rationale**: `CloseTickets` skips closed tickets only when `request` is empty, and the webhook always sends one.
- **Limit**: a repeated `solved` webhook still creates a second event, as today. The spec keeps this on purpose.

## R7. Test traps

- **`closed_on`**: `RunWebTests` resets the clock to the same 2018 instant for every case, so comparing `closed_on` between two cases could pass even if it was overwritten. Seed the ticket with `InsertClosedTicket`, which uses the real clock, and assert that `closed_on` is still later than 2018.
- **Redis**: closed events are queued in Redis, so these tests must also reset Redis. `AssertContactTasks` or a direct `LLEN` on `c:<org>:<contact>` counts them.
- **No retry**: a second request without a mock panics and becomes a 500, so one mocked 503 with an expected 200 proves there is no retry.
- **Unwanted lookup**: a case without mocks uses the real requestor. For AC-7 and the wrong secret, assert that `request_logs_httplog` has no rows, and install an empty `MockRequestor` where the test controls it.
