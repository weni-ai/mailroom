# Engineering Specification: Fix Zendesk ticket reopen after close

**Repository**: weni-ai/mailroom — backend

**Feature Branch**: `009-fix-zendesk-ticket-reopen`

**Created**: 2026-12-23

**Status**: Draft

## Origin Without Product Spec

- Product Spec: none
- Problem: A Zendesk channelback reopens any closed Mailroom ticket without checking the Zendesk status and without a log, and the later status webhook with `Fechado` is ignored. Tickets finished in Zendesk therefore stay open in Mailroom, and the contact's next message goes to Zendesk instead of the bot (17 to 22 Dec 2026, one org: 75 reopenings, 67 contacts, 51 tickets still open).
- Acceptance criteria:
  - AC-1: A `status_changed` webhook with status `Fechado` (any letter case) closes an open Mailroom ticket.
  - AC-2: A channelback for a closed Mailroom ticket whose Zendesk ticket is `solved` or `closed` delivers the message to the contact and leaves the ticket closed.
  - AC-3: A channelback for a closed Mailroom ticket whose Zendesk ticket is in any other status still reopens it and delivers the message.
  - AC-4: When the Zendesk status cannot be determined, the message is still delivered and the ticket stays closed.
  - AC-5: Every channelback that finds a closed ticket writes one structured log stating whether it was reopened and why.
  - AC-6: The final-close webhook that follows a solve does not create a second closed event or start the ticket-closed flow (CSAT) again.
  - AC-7: A channelback for an open ticket behaves as today and makes no Zendesk status request.

## Scope in This Repository

**This repository implements**: recognition of `fechado`; the Zendesk status check before a channelback reopen; the reopen decision log; the guard against a repeated closed event on final close.

**Out of scope here**:

- Closing the 51 affected tickets by code. The existing sync route covers it; see Rollout and Rollback.
- Zendesk follow-up tickets. `Forward` pushes the message UUID as `external_id`, while `processCommentOnNewTicket` resolves that value as a ticket UUID, so the Mailroom ticket keeps the original Zendesk ID after a follow-up is created. Not changed here.
- Customer-side Zendesk triggers and automations, and the CSAT flow definition (owned by the org).
- The reopen on a status webhook with `open`, `abierto` or `aberto`, which stays as it is.

**Depends on**: Zendesk `GET /api/v2/tickets/show_many.json`, already used by the sync, which returns the untranslated status. The webhook, in contrast, carries the localized `{{ticket.status}}`.

## Current State

- `services/tickets/zendesk/web.go` `handleChannelback` — verifies the ticketer secret, then calls `tickets.Reopen` whenever the ticket is not open. No Zendesk lookup, no log. It discards the service returned by `tickets.FromTicketUUID`, and it is not wrapped in `web.WithHTTPLogs`.
- `services/tickets/zendesk/web.go` `handleTicketerWebhook` — closes when `zendeskStatusIsClosed` is true, reopens on open statuses, and answers `handled` for everything else, including statuses it does not know.
- `services/tickets/zendesk/utils.go` `zendeskStatusIsClosed` — knows `solved`, `closed`, `resuelto`, `cerrado`, `resolvido`. `fechado` is missing.
- `core/models/tickets.go` `CloseTickets` — skips an already closed ticket only when `request` is empty. The webhook always passes a non-empty `request`, so closing a closed ticket overwrites `closed_on` and inserts another closed event.
- `services/tickets/utils.go` `Close` — queues that event. `handleTicketEvent` in `core/tasks/handler/worker.go` then starts the org's ticket-closed flow, interrupting whatever session the contact is in.
- **Consequence**: adding `fechado` alone would make the solved-to-closed transition, days after the solve, run the CSAT flow a second time. `closed` and `cerrado` already have this defect.
- `services/tickets/zendesk/client.go` `ShowManyTickets` — existing status lookup. It uses the shared client: 15 s timeout and 2 retries with backoff starting at 5 s, too slow for a synchronous callback under the server's 30 s `WriteTimeout`.
- `services/tickets/zendesk/sync.go` and `cron.go` — close open tickets that Zendesk reports as solved or closed, by route or by a cron gated by `MAILROOM_ZENDESK_TICKET_SYNC`. Unchanged.

## Technical Approach

### Components Affected

| Component | Change | Why |
|-----------|--------|-----|
| `services/tickets/zendesk/utils.go` | modified | Add `fechado`; add `zendeskStatusIsFinal` for `closed`, `cerrado`, `fechado`, and make `zendeskStatusIsClosed` reuse it so each term is listed once. |
| `services/tickets/zendesk/service.go` | modified | Add a status lookup for one ticket, with its own short timeout and no retry. |
| `services/tickets/zendesk/web.go` | modified | Gate the channelback reopen on the Zendesk status and log the decision; skip a final close on a closed ticket. |
| `services/tickets/zendesk/status_test.go`, `web_test.go`, `testdata/` | modified | Coverage listed in Test Strategy. |
| `WENI-CHANGELOG.md` | modified | Record the fix in the release that ships it. |

`core/models` and `services/tickets/utils.go` are not changed; other ticketers share them.

### Flow

**Channelback**

1. Decode the form, load the ticket and verify the ticketer secret, as today.
2. If the ticket is open, go to step 5.
3. Look up the Zendesk status by the ticket's `external_id`:
   - solved or closed: do not reopen;
   - any other status returned: call `tickets.Reopen`, as today;
   - unknown (empty or non-numeric `external_id`, ticket absent from the response, request error or timeout): do not reopen.
4. Write the decision log, and store the HTTP trace through a local `models.HTTPLogger`.
5. Fetch files, send the reply and respond, as today. `SendReply` does not depend on the ticket status.

**Status webhook**

1. Authenticate, parse and look up the ticket, as today.
2. If the status is final and the ticket is already closed, log it and answer `handled` with no write and no event.
3. Otherwise continue as today. `Fechado` on an open ticket closes it and queues one closed event.

### Rejected Alternatives

- Only adding `fechado`: fixes AC-1 but repeats the CSAT flow (AC-6), and tickets stay wrongly open between solve and final close.
- Never reopening on channelback: the webhook reopens only on `open`. An agent who replies and sets the ticket to pending would leave the conversation closed in Mailroom.
- Suppressing the reopen for a time window after the close: guesses at the state Zendesk can report exactly.
- Removing `request != ""` from `CloseTickets`: shared by other ticketers, and would also change repeated `solved` webhooks.
- Wrapping the route in `web.WithHTTPLogs`: it turns a log insert failure into an HTTP 500 after the message was sent, which invites a duplicate reply.

## Contracts

| Interface | Change | Version impact | Backward compatible |
|-----------|--------|----------------|---------------------|
| `POST /mr/tickets/types/zendesk/channelback` | Same request and response. A finished ticket is no longer reopened. | patch | yes |
| `POST /mr/tickets/types/zendesk/webhook/{ticketer}` | Same request and response. `Fechado` closes; a final close on a closed ticket has no effect. | patch | yes for the payload; see below |

**Consumers affected**: orgs whose Zendesk sends `Closed` or `Cerrado` stop getting the repeated ticket-closed flow on final close. An org that relies on that second run would notice, so it is stated in `WENI-CHANGELOG.md`. A close made in Weni is not affected: `web/ticket/close.go` queues its own event.

## Non-Functional Requirements

### Peak Load

Design peak: 5 channelbacks per second to closed tickets, per ticketer, over one minute. This is an assumption, not a measurement; the only observed figure is 75 reopenings in six days for one org. Each one costs at most one status lookup. Open tickets cost none.

### Observability

One `logrus` entry per decision, with `org_id`, `contact_id`, `ticket_uuid`, `external_id`, `ticketer`, `zendesk_status`, `reopened`, `reason` (`zendesk_active`, `zendesk_finished`, `status_unknown`) and `request_id` from `middleware.RequestID`.

- Info for `zendesk_active` and `zendesk_finished`; Warn with the error for `status_unknown`.
- Info when a final close is skipped, with the ticket fields above that apply.
- Never logged: message text, URNs, secrets or tokens.
- The lookup is stored in the ticketer's HTTP logs. Redaction must cover the token in use after an OAuth refresh, not only the token the service was built with.

### Failure Handling

- **Status lookup**: named constant of 5 s per request, no retry. With an expired token the client may make three requests (lookup, refresh, lookup), so the bound is 15 s, inside the 30 s `WriteTimeout`.
- **Lookup fails**: deliver and keep closed (AC-4). A wrong "closed" corrects itself on the next channelback or on an `open` webhook; a wrong "open" is the reported incident.
- **HTTP log insert fails**: logged as an error; the reply still goes out.
- **Reopen or send fails**: returned to Zendesk, as today.
- **Repeated final close**: no effect, so webhook redelivery is safe.

### Security and Authorization

- The form and webhook body stay validated at the handlers. The channelback secret and the webhook basic auth are still checked before any lookup or write.
- The Zendesk ID comes from the stored ticket, parsed as a number, and the subdomain from the ticketer config. Neither comes from the request.
- No new secret or configuration key.

## Test Strategy

| Success / acceptance criterion | How this repository proves it |
|--------------------------------|-------------------------------|
| AC-1 | `status_test.go`: `fechado`, `Fechado`, `FECHADO`. Webhook flow test: `Fechado` on an open ticket sets status `C`. This reproduces the second bug. |
| AC-2 | Channelback flow test on a closed ticket with `show_many` returning `solved`, then `closed`: one outgoing message, status `C`, no reopened event. This reproduces the first bug. |
| AC-3 | Same flow with `open` and `pending`: status `O`, one reopened event, message created. |
| AC-4 | Same flow with a Zendesk 503, a response without the ticket, and an empty `external_id`: message created, status `C`. A single mocked 503 also proves there is no retry. |
| AC-5 | A `logrus` test hook asserts one entry with the expected `reason` and `reopened`, and no message text. |
| AC-6 | Webhook flow test: `Resolvido` then `Fechado` leaves one closed event, one queued `ticket_closed` task and an unchanged `closed_on`. Repeated for `Closed`. |
| AC-7 | Channelback on an open ticket: message created and no row in `request_logs_httplog`. |

**Flow coverage**: tests enter through the HTTP routes with `web.RunWebTests` and assert rows in `mailroom_test` and tasks in Redis.

**Failure paths covered**: lookup error, ticket missing in Zendesk, missing external ID, and a wrong channelback secret on a closed ticket (401, no lookup, no message, ticket unchanged).

**Stubbed at the boundary**: Zendesk, through `httpx` mocks. PostgreSQL and Redis are the real test harness.

## Rollout and Rollback

Single Mailroom deploy, with no flag, migration or ordering with other repositories.

**Verify in production**: for the affected org, decision logs with `reason=zendesk_finished` appear with `reopened=false`, and no ticket finished in Zendesk is reopened by a channelback.

**Tickets already open**, after the deploy:

1. Call `POST /mr/tickets/types/zendesk/sync/{ticketer}` without `sync=true`. It only reports, in `would_close`, what would be closed.
2. Review the list. The route closes everything in `would_close`; it cannot target single tickets. A contact talking in a follow-up can appear there, because Mailroom still points to the original Zendesk ticket.
3. Decide about the CSAT before applying. Each close starts the ticket-closed flow, so contacts would get a late survey, and the sync passes no webhook parameters to that flow. Pausing the org's trigger during the run avoids it.
4. Call it again with `sync=true`.

Also check `MAILROOM_ZENDESK_TICKET_SYNC` in production. The cron should already close these tickets every 12 hours by default, so 51 open tickets suggest it is disabled or failing. Enabling it has the CSAT effect above, for every Zendesk org.

**Rollback**: redeploy the previous version. No persisted format changes, so it remains viable; the original defects return.

## Constitution Alignment

| Principle | How this spec complies | Exception + justification |
|-----------|------------------------|---------------------------|
| I. Version Control and Review | One pull request, far below 2,000 lines. | none |
| II. Security and Secrets | No new secret; the refreshed token is redacted in HTTP logs. | none |
| III. Never Trust the Client | Existing validation and secret checks run before any lookup or write. | The existing `!=` secret comparison is not constant-time and there is no replay check. Both predate this fix and affect all Zendesk routes; they belong to a separate change (XVII). |
| IV. Explicit, Scoped Authorization | No new route. The ticket's own ticketer secret authorizes the action. | none |
| V. Observability | Each decision is logged with structured, opaque fields. | none |
| VI. Diagnosable Errors | Logs carry org, contact, ticket and request identifiers. | none |
| VII. Versioned Contracts | Payloads unchanged; the behavior change is in the changelog. | none |
| VIII. Fail Gracefully and Predictably | Explicit 5 s timeout; a Zendesk outage does not block the reply. | none |
| IX. Backward-Compatible Data Evolution | No schema change. | none |
| X. Bounded Retry Over REST | The lookup is a read, not data propagation. | No retry, because the caller waits synchronously; the failure is logged and the next event corrects it. |
| XI. Scalability and Peak Load | Peak declared; at most one lookup per channelback; no in-process state. | none |
| XII. Tests Exercise Flows | HTTP flow tests cover success, failure and refusal. | none |
| XIII. Verification Integrity | Only Zendesk is stubbed. | none |
| XIV. Code Clarity and Language | English code; localized Zendesk statuses are external values. | none |
| XV. Explicit Over Clever | The timeout is a named constant. | none |
| XVI. Proportional Design | Reuses the existing client, logger and helpers; no flag or new config. | none |
| XVII. Contained Changes | Limited to the Zendesk ticketer. | The guard also covers `closed` and `cerrado`: one rule for the same status in every language. |
| XVIII. Specification Traceability | Opens with the required origin section. | none |
| XX. Commit Messages | Conventional Commits, one logical change each. | none |
| XXI. Changelog Maintenance | Entry in `WENI-CHANGELOG.md`, patch version. | none |

## Implementation Decisions

- **Deliver without reopening**: the agent's message always reaches the contact. Only the ticket state depends on Zendesk.
- **Unknown status keeps the ticket closed**: a wrongly open ticket blocks the bot until someone intervenes; a wrongly closed one recovers with the next event.
- **Final-close guard in the webhook handler**: applies to all three languages and only when the ticket is already closed. A repeated `solved` webhook keeps today's behavior.
- **Dedicated timeout, shared client code**: the lookup reuses `ShowManyTickets` on a copy of the REST client with a 5 s timeout and no retries, so the sync and cron keep their settings.
- **Cycle**: small enough for the lite cycle (`/speckit-implement` directly).

## Open Questions

- none
