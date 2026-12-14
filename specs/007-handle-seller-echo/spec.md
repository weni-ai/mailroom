# Engineering Specification: Handle seller echo

**Repository**: weni-ai/mailroom — backend

**Feature Branch**: `007-handle-seller-echo`

**Created**: 2026-12-14

**Status**: Draft

## Inheritance from Product Spec

- Product Spec: WhatsApp Coexistence com atendimento pelo vendedor — https://github.com/weni-ai/vtex-cx-experience-specs/blob/f43c28db9e910f8029f7528159283653c0cec5f9/specs/023-wa-coexistence-seller/spec.md
- Pinned version: f43c28db9e910f8029f7528159283653c0cec5f9
- Architecture doc: none
- Inherited binding decisions: BD-001 (a seller message opens the attendance, including a seller-started conversation and app greeting or away messages Courier has already queued; the exceptions that reach this service are no Live Desk configured, and Live Desk down, in which case the room opens when it returns); BD-002 (the AI does not answer that shopper while the attendance is open; a reply already in flight may still leave); BD-003 (a message sent from the app is never sent back to the shopper); BD-004 (this version only: close after the sector inactivity time with no message from any side, even when the last message is the seller echo and even with no agent assigned; a disabled rule does not close; the shopper receives nothing beyond what that close already sends; a change to the sector rule applies to attendances already open); BD-005 (the seller message is stored with no author); BD-007 (after close, the AI receives the attendance conversation and answers from the next shopper message, not at close); BD-008 (the room goes to the queue the AI uses when it transfers with no specific reason, automatic assignment, no new screen and no per-number queue)
- Scope of this spec: consume `seller_msg_event`, open or forward the Live Desk room without a channel send and without a brain call, keep the AI silent while Live Desk is down and finish the open when it returns, close these attendances on the sector inactivity rule, and write one pending handover row on close
- Divergences: none

## Scope in This Repository

**This repository implements**: handling of the `seller_msg_event` Courier already queues; opening or reusing the Live Desk room for that contact; recording the seller message, including media, without sending it to WhatsApp and without an author; leaving `msgs_msg` at status `S`; skipping the brain, triggers, flow resume, and `handleMsgEvent` for this task; not opening a ticket and not silencing the AI when the project has no wenichats ticketer with a sector and a queue; persisting a gap when the room call fails so `handleBrainRouting` does not call the brain, and opening that room with the gap messages once Live Desk answers; closing these attendances with `(*service).Close` after the sector inactivity time; writing one pending `wa_conversation_handover` row on agent close and on that inactivity close, consumed only by the next shopper `msg_event`.

**Out of scope here**: the webhook, the Coexistence tag, and reconnection (Courier and Integrations); the Connect drawer, the feature flag, and funnel measurement SC-003 (Integrations); showing an author on the room (chats-engine, BD-005); importing history from before the connection (FR-007); groups, reactions, edits, and revokes (Courier never queues them); the 24-hour template window (FR-022), which stays Live Desk's rule; `msg_event` for shopper messages, except the brain skip while a gap row or an open ticket exists.

**Depends on**: Courier (`weni-ai/courier`, branch `015-wac-seller-echoes`, spec `specs/015-wac-seller-echoes`, contract `specs/015-wac-seller-echoes/contracts/seller-echo.md`) persists the `msgs_msg` row and pushes `seller_msg_event`. This spec consumes that payload unchanged and does not insert another `msgs_msg` row. Live Desk (chats-engine) accepts a room message with no user and does not echo `direction: "incoming"` to WhatsApp; `(*service).Close` keeps calling `CloseRoom`. RapidPro owns the new pending-room table in the same way it owns `wa_conversation_handover`. Nexus is not called on this path and is not changed.

## Current State

- `core/tasks/handler/worker.go` `handleContactEvent` pops `c:<org_id>:<contact_id>` and switches on task type. `msg_event` calls `handleMsgEvent`. `ticket_closed` calls `handleTicketEvent`. Any other type returns `unknown contact event type` and leaves the contact loop. A handler error is requeued at the front of the contact queue while `ErrorCount < 3`, then dropped.
- `handleMsgEvent` loads open tickets, calls `(*Ticket).ForwardIncoming` for each, may fire a trigger, may resume a flow, and calls `handleBrainRouting` only when the org has Brain on, the contact has zero open tickets, and `shouldRouteToBrain` is true. `markMsgHandled` then sets the shopper message to handled and calls `UpdateTicketLastActivity`.
- `handleBrainRouting` calls `consumeHandoverContext`, then `requestToRouter` (`POST {RouterBaseURL}/messages`). `consumeHandoverContext` reads one pending `wa_conversation_handover` for the channel and contact, sets `consumed_on`, and appends `; Context:` (or `Context:` when the shopper text is empty). Mailroom has no insert for this table (`core/models/wa_conversation_handover.go` is lookup and consume only). The one-pending-row rule is the partial unique constraint `uq_wa_conv_handover_pending` on `(channel_id, contact_id) WHERE consumed_on IS NULL` in RapidPro `temba/wa_conversation_handovers/models.py`.
- `services/tickets/wenichats/service.go` `Forward` always posts `direction: "incoming"` to `{WenichatsServiceURL}/msgs/` and does not set a user. `Open` posts `{WenichatsServiceURL}/rooms/` with `queue_uuid` from the topic, `sector_uuid` from the ticketer config, and `user_email` only when an assignee is passed. `Close` calls `CloseRoom`. `CreateRoom` uses a 15 second context. The client retries through the `httpx.RetryConfig` from `goflow.HTTP`. There is no sector read. The ticketer type is `wenichats`; `NewService` refuses an empty `sector_uuid`.
- `web/ticket/open.go` is how an AI transfer becomes a ticket: RapidPro resolves a topic and Mailroom opens the room. `OpenTicketSerializer` in RapidPro uses `org.default_ticket_topic` when no topic is sent, and requires a topic for wenichats. `(*Topic).QueueUUID` is `tickets_topic.queue_uuid`. Topics load with `is_default DESC`.
- `models.CloseTickets` with `externally=true` calls `service.Close` and sets the ticket to `C`. `web/ticket/close.go` then `QueueTicketEvent`, which becomes `ticket_closed`. `handleTicketEvent` starts a ticket-closed flow trigger when one matches. It does not call the brain and does not write a handover row.
- `UpdateTicketLastActivity` runs for shopper messages that are marked handled and for an outgoing broadcast that carries a `ticket_id` (`core/models/msgs.go`). A seller echo never reaches either path today.
- `services/tickets/zendesk/cron.go` is the pattern for a single-instance cron: `mailroom.AddInitFunction`, `cron.Start` with a Redis lock, `allInstances` false.
- Courier dedups redelivery by echo id, so a second task for the same echo is not expected. The contact queue can still retry the same task.

## Technical Approach

### Components Affected

| Component | Change | Why |
|-----------|--------|-----|
| `core/tasks/handler/worker.go` | modified | New `seller_msg_event` case. `handleBrainRouting` returns before `consumeHandoverContext` and `requestToRouter` when a gap row is unresolved. `handleTicketEvent` writes the handover for a marked attendance. |
| `services/tickets/wenichats/service.go` and `client.go` | modified | Record the seller echo with `direction: "incoming"`, no user, `created_on` from `occurred_on`. Read the sector inactivity rule. |
| `services/tickets/wenichats/inactivity.go` | new | One cron completes gap opens and closes inactive marked attendances. |
| `core/models/wa_seller_room_pending.go` | new | Gap row `handleBrainRouting` and the cron share. |
| `core/models/wa_conversation_handover.go` | modified | Insert or update the one pending row. No consume on close. |
| `core/models/tickets.go` | modified | Mark these attendances in `tickets_ticket.config`. |
| `WENI-CHANGELOG.md` | modified | Record the consumed task type under the release that ships it. |

### Flow

Courier pushes `seller_msg_event` on `c:<org_id>:<contact_id>` and a `handle_contact_event` task on `handler:<org_id>`. `handleContactEvent` decodes the payload below and does not call `handleMsgEvent`, `requestToRouter`, `FindMatchingMsgTrigger`, or `runner.ResumeFlow`.

Task fields, consumed unchanged:

| Field | Meaning |
|-------|---------|
| `org_id` | Org that owns the contact, channel, and message |
| `channel_id` | WhatsApp channel |
| `contact_id` | Shopper contact Courier already created |
| `urn` | `whatsapp:<phone or BSUID>` |
| `urn_id` | Contact URN id |
| `msg_id`, `msg_uuid` | Existing `msgs_msg` row |
| `msg_external_id` | Echo id, already stored as `msgs_msg.external_id` |
| `text` | Echo text |
| `attachments` | Array of `content_type:url` strings, or null. Includes image, audio, video, document, and sticker |
| `metadata` | `{"origin":"whatsapp_business_app"}` |
| `new_contact` | True when the shopper has never written. Opens a ticket the same way |
| `occurred_on` | RFC3339Nano echo timestamp, the same instant as `msgs_msg.sent_on` |

The handler loads the org, the contact, and the channel. The contact's org, the channel's org, and `org_id` must be the same. A missing contact or a mismatched org is logged with ids only and the task returns nil. It does not call Live Desk and does not insert a ticket.

**Live Desk configured** means the org has an active ticketer of type `wenichats` whose config `sector_uuid` is non-empty, and the org's active default topic (`tickets_topic.is_default`) has a non-empty `queue_uuid`. That `queue_uuid` is the queue `(*service).Open` already sends when the caller does not name another topic, which is the transfer with no specific reason (BD-008). No assignee is sent, so Live Desk's existing automatic assignment runs. There is no new queue and no per-number queue.

**No such ticketer.** Return nil. Do not insert a ticket and do not write a gap row. The next shopper `msg_event` still reaches `handleBrainRouting` because that function already requires zero open tickets and the gap check finds nothing.

**Open ticket already exists** (`LoadOpenTicketsForContact`). Do not open another. Post this echo into that room. Set `tickets_ticket.config` `seller_attendance` to `whatsapp_business_app` if it is not set, so a ticket the AI opened becomes one of these attendances once a seller echo is forwarded into it. Then `UpdateTicketLastActivity`.

**No open ticket, Live Desk configured.** `CreateRoom` with the default topic's `queue_uuid`, the ticketer `sector_uuid`, the contact, and no `user_email`. Insert the ticket the same way `web/ticket/open.go` does (`InsertTickets`, opened event, notifications) with `external_id` from the room, `assignee_id` null, and `config.seller_attendance = whatsapp_business_app`. Post the echo. Update last activity. Leave the `msgs_msg` row at status `S`, visibility `V`, and do not queue it for sending. `new_contact: true` uses this same open.

**Room post.** New method on the wenichats service, not `Forward` and not the outgoing agent path. `POST {baseURL}/msgs/` with `direction: "incoming"`, no user field, `external_id` = the echo id, `text`, `attachments` (null stays an empty list), `metadata` passed through, and `created_on` = `occurred_on`. `Forward` stays the shopper path (`created_on` = now) and is what `ForwardIncoming` keeps calling for `msg_event`. `direction: "outgoing"` is not used: Live Desk sends those back to the channel.

**Idempotent retry of the same task.** An open ticket is reused. The room uuid returned by `CreateRoom` is stored on the gap row before the ticket insert, so a second `CreateRoom` is not issued for a room that already exists. After the room has accepted the message the handler returns nil, so the contact queue does not requeue that task. A second task for the same echo is not expected (Courier dedups); if the contact queue delivers the same task again after a successful post, the open ticket is reused and the post is repeated with the same `external_id`. The handler still does not insert a `msgs_msg` row and does not change status `S`.

**Live Desk call fails** (connection error, timeout, HTTP 5xx, HTTP 429). Do not call the brain. Upsert one unresolved `wa_seller_room_pending` row for the channel and contact, keeping the earliest `occurred_on`. Return nil so the contact queue's three attempts are not the outage mechanism. `handleBrainRouting` sees that row and returns before `consumeHandoverContext` and `requestToRouter`. The shopper `msg_event` then falls through to `handleAsInbox`, so the message stays on `msgs_msg` and is marked handled. A 4xx on the room call is a bad request: log it with ids, do not write a gap row, return nil, and do not call the brain for that attempt only. The next seller task can try again. A 4xx is not retried by the cron.

**Cron**, one instance, Redis lock `wa_seller_attendance`, every minute, 5 minute context. First it loads unresolved gap rows. For each, it opens the room if `room_uuid` is empty, inserts the ticket if it is missing, then posts the gap messages in `msgs_msg.id` order for that contact and channel with `created_on >= occurred_on`: seller rows (`direction = O` and metadata `origin` = `whatsapp_business_app`) through the seller post, shopper rows (`direction = I`) through `ForwardIncoming`. It sets `resolved_on` only after the ticket exists and those posts have succeeded. Then it loads open tickets with `config.seller_attendance = whatsapp_business_app`. For each distinct `sector_uuid` it `GET {WenichatsServiceURL}/sectors/` (follow `next`, page cap in a named constant) and uses the object whose `uuid` is the ticketer `sector_uuid`. The inactivity rule is that object's configured auto-close: enabled flag and duration. The duration is not copied onto the ticket. A missing or disabled rule skips the close. When the rule is on and `now - last_activity_on` is at least that duration, call `CloseTickets` with `externally=true` (so `(*service).Close` runs `CloseRoom`) and `QueueTicketEvent`. Shopper, seller, and Live Desk replies already move `last_activity_on` (seller via this handler, shopper via `markMsgHandled`, agent reply via the ticket broadcast). The cron reads the sector again on the next pass, so a change applies to attendances already open.

**Close.** `handleTicketEvent` for `ticket_closed`, when the ticket config has the marker, writes one pending handover and does not call the brain. The existing ticket-closed trigger is unchanged. The transcript is `msgs_msg` for that contact and channel from `opened_on` through `closed_on`, ordered by `id`, skipping status `F`. Shopper lines are direction `I`. Seller lines are direction `O` with metadata `{"origin":"whatsapp_business_app"}`. Other visible direction `O` rows are Live Desk replies. Lines are prefixed `[shopper]`, `[seller]`, and `[agent]`. No person name is added. Media-only rows include the attachment content type. The text keeps the most recent part that fits in 32000 runes (`sellerHandoverMaxRunes`). `context_type` is `history`. If a pending row already exists for the channel and contact, its `context_text`, `context_type`, and `occurred_on` are updated in place. Otherwise one row is inserted. `consumed_on` stays null. The next shopper `msg_event`, with no open ticket and no gap row, already consumes it inside `handleBrainRouting`.

### Rejected Alternatives

- Calling `handleMsgEvent` for the echo: it forwards as a shopper message, can fire a trigger, resume a flow, and call the brain.
- Posting `direction: "outgoing"`: that is the agent-reply path, and Live Desk sends it back to WhatsApp.
- Treating the contact queue's three retries as the Live Desk outage path: the task is then dropped and nothing stops the next shopper message from reaching the brain.
- Inserting an open ticket with no room as the silence marker when Live Desk is not configured: that would stop the AI, which FR-018 forbids. The gap row is written only after a configured ticketer's room call fails.
- Storing a second inactivity duration in Mailroom: the sector setting is the only clock, and a copy would ignore a change for attendances already open.
- Consuming the handover on close, or calling the brain on close: the next shopper `msg_event` is what attaches `; Context:` and consumes the row.
- Inserting a second `msgs_msg` or moving the echo off status `S`: Courier already stored the sent echo, and requeueing it would send it to WhatsApp.

## Contracts

| Interface | Change | Version impact | Backward compatible |
|-----------|--------|----------------|---------------------|
| Redis task `seller_msg_event` on `c:<org_id>:<contact_id>` / `handle_contact_event` on `handler:<org_id>` | added (consumer) | minor | yes. Existing task types are unchanged. Mailroom must be in production before Courier pushes this type. |
| `POST {WenichatsServiceURL}/msgs/` body for a seller echo | added caller | minor | yes. `direction` stays `incoming`. No user field. Shopper `Forward` is unchanged. |
| `POST {WenichatsServiceURL}/rooms/` | used, not modified | patch | yes. Same room create as `Open`, with the default topic queue and no assignee. |
| `GET {WenichatsServiceURL}/sectors/` | added caller | minor | yes. Read only. |
| `PATCH {WenichatsServiceURL}/rooms/{uuid}/close/` | used via `(*service).Close` | patch | yes. |
| `wa_conversation_handover` insert | added writer | minor | yes. Same columns and the same partial unique constraint. Old Mailroom still only consumes. |
| `wa_seller_room_pending` | added | minor | yes. New table. The previously deployed Mailroom does not read it. |
| `tickets_ticket.config.seller_attendance` | added key | minor | yes. Old Mailroom ignores the key. |
| `msgs_msg` for the echo | unchanged | patch | yes. Status stays `S`. No new row. |
| `POST {RouterBaseURL}/messages` | not called for this task, and not called while a gap row is unresolved | patch | yes. Shopper routing with no open ticket and no gap row is unchanged. |
| `MAILROOM_*` | unchanged | patch | yes. No new configuration key. |

**Consumers affected**: Courier is the producer of `seller_msg_event` and already implements the payload. Live Desk receives room creates, incoming messages with no user, and `CloseRoom`. Nexus receives the handover only through the existing `; Context:` prefix on the next shopper message. Operators read the new task type in `WENI-CHANGELOG.md` for the release that ships it.

## Data Model and Migrations

- **`wa_seller_room_pending`**: one unresolved row per channel and contact while Live Desk has not accepted the room. Columns: `org_id`, `channel_id`, `contact_id`, `ticketer_id`, `room_uuid` (null until `CreateRoom` returns), `occurred_on` (earliest failed attempt; gap messages are `msgs_msg` at or after this time), `resolved_on` (null until the ticket exists and the gap posts have succeeded), `created_on`. Partial unique constraint on `(channel_id, contact_id) WHERE resolved_on IS NULL`. No message text. Messages stay on `msgs_msg`.
- **`tickets_ticket.config`**: key `seller_attendance` = `whatsapp_business_app` on tickets this handler opens and on tickets it forwards a seller echo into. The inactivity cron and the handover write select on this key. Partial index on `last_activity_on` for `status = 'O'` and that key, so the cron is not a scan of every open ticket.
- **`wa_conversation_handover`**: one pending row (`consumed_on` null) per channel and contact, `context_type` `history`, `context_text` the trimmed transcript, `contact_urn` the contact's WhatsApp URN, `occurred_on` the close time. Insert or update. Do not set `consumed_on` here.
- **`msgs_msg`**: the echo row Courier inserted stays `direction = O`, `status = S`, `visibility = V`, `external_id` = echo id, metadata `{"origin":"whatsapp_business_app"}`.

**Migrations**: RapidPro adds `wa_seller_room_pending` and the partial index in an expand-only migration, the same ownership as `wa_conversation_handover`. Mailroom does not ship a schema change RapidPro does not define. `mailroom_test.dump` and the test setup that already creates `wa_conversation_handover` gain the new table. The previous Mailroom release does not read the table or the config key, and it still reads and writes `msgs_msg` and `tickets_ticket` as before. Rolling back the binary does not require rolling back the migration. Dropping the table or the index is a later contract step, not this release.

## Non-Functional Requirements

### Peak Load

Peak is 50 `seller_msg_event` tasks per second per org during a seasonal sales window, on top of that org's existing shopper `msg_event` peak, both on `handler:<org_id>` and serialized per contact by the contact lock `handleContactEvent` already takes. There is no fan-out and no new queue. The cron is one pass per minute on the instance that holds the Redis lock, off the message path. The 10 second room budget (NFR-001, SC-002) is the contact-event path with no deferred job in front of the Live Desk post when Live Desk is up.

### Observability

Structured `logrus` fields: `org_id`, `contact_id`, `channel_id`, `msg_id`, `ticket_uuid`, `task_type` (`seller_msg_event`), and `elapsed_ms` from `task.QueuedOn` to the room post. The existing `mr.<type>_elapsed` and `mr.<type>_latency` gauges and `metrics.ObserveContactEventElapsed` / `ObserveContactEventLatency` record the new type because they key off `contactEvent.Type`. Errors that reach Sentry go out at error level with those opaque ids. Logs do not include message text, attachments, URNs, phone numbers, or the auth token. The expected Live Desk failure returns nil after the gap row is stored, so it does not fall through the existing raw-event error log in `handleContactEvent`. A failed sector read or a failed gap persist is logged with the same ids and is not discarded.

### Failure Handling

Live Desk calls (`CreateRoom`, the seller post, `GET /sectors/`, `CloseRoom`) use a `context.Context` deadline of 15 seconds, the same bound `Open` already uses for `CreateRoom`, and the existing `httpx.RetryConfig` on the wenichats client. Retries inside that client run only for connection errors, timeouts, HTTP 5xx, and HTTP 429. A 4xx is not retried. The room create and the seller post are idempotent on the stored `room_uuid` and on `external_id` = echo id. The contact-queue cap stays three attempts and is not the outage policy: on a retriable room failure the handler writes the gap row and returns nil. The cron retries unresolved gap rows once per minute. That retry has no attempt cap that deletes the row or clears the brain skip, because the room has to open when Live Desk returns and the AI has to stay silent until then. The rate is one pass per minute on one instance. When a pass fails, the error is logged and the row stays. A failure to insert the gap row is returned to `handleContactEvent`, which requeues the task up to three times and then logs a permanent failure. Ticket insert and the opened event stay in one PostgreSQL transaction, after `room_uuid` is on the gap row. The handover insert and the in-place update of an existing pending row run in one transaction so the partial unique constraint holds. A cron pass that cannot read the sector does not close tickets for that sector.

### Security and Authorization

The trust boundary is the Redis task Courier pushes. The handler validates types and required ids, then re-checks that the contact and the channel belong to `org_id` before any Live Desk call or any insert. A mismatched or missing contact does not open a ticket and does not write a gap row. `sector_uuid` and `queue_uuid` come from the ticketer and the default topic, not from the task. The task cannot set an assignee, an author, or `direction`. Live Desk auth stays `WenichatsAuthToken` from `runtime.Config` (`MAILROOM_WENICHATS_AUTH_TOKEN`), already injected at runtime. No new secret. SQL uses bound parameters. The handover text is message content stored in the existing handover table; it is not written to logs.

## Test Strategy

| Success / acceptance criterion | How this repository proves it |
|--------------------------------|-------------------------------|
| SC-001: no AI reply to the shopper after the attendance opens, other than a reply already in flight | `TestSellerMsgEventOpensTicketWithoutBrainOrChannelSend` and `TestSellerMsgEventSecondDoesNotOpenAnotherTicket` assert `requestToRouter` is not called. `TestSellerMsgEventLiveDeskDownSkipsBrainAndOpensOnRecovery` asserts a shopper `msg_event` during the gap does not call the router. The in-flight reply is a send already queued before this task and is not started here. |
| SC-002: a message sent from the app is visible in the room within 10 seconds | `TestSellerMsgEventOpensTicketWithoutBrainOrChannelSend` runs the queued task through `HandleEvent` and asserts the room post happens on that handling, with no extra queue and no sleep. The gauge `mr.seller_msg_event_latency` is the production measurement from `QueuedOn`. The clock from the app through Courier is outside this process. |
| SC-003: number connected in under 5 minutes | Owned by Integrations (the drawer and the 022 funnel). This repository does not connect numbers and does not add a test for that clock. |

**Flow coverage**: the tests enter through `HandleEvent` / the cron, hit the `mailroom_test` database, and assert tickets, `msgs_msg`, handover rows, and the Live Desk and router HTTP calls.

- `TestSellerMsgEventOpensTicketWithoutBrainOrChannelSend`: no open ticket, `new_contact` false. One ticket on the default topic queue, no assignee, config marker set, room post `direction=incoming` with the echo `external_id`, attachments, and no user field. Router not called. `msgs_msg.status` stays `S`. No outgoing send.
- `TestSellerMsgEventNewContactOpensTicket`: `new_contact` true, same open path.
- `TestSellerMsgEventSecondDoesNotOpenAnotherTicket`: a second event for the same contact posts into the open ticket and does not insert a second ticket.
- `TestSellerMsgEventNoTicketerStillRoutesShopperToBrain`: no wenichats ticketer. The seller task inserts nothing and leaves no gap row. A following shopper `msg_event` calls the router.
- `TestSellerMsgEventLiveDeskDownSkipsBrainAndOpensOnRecovery`: room post returns 503. Router is not called. A shopper `msg_event` is not routed. After the stub returns 200, one cron pass opens one room, posts the seller echo and the shopper message, and resolves the gap row.
- `TestSellerAttendanceCloseWritesPendingHandoverConsumedByNextMsg`: agent close via `ticket_closed`, and the inactivity close, each leave one pending `history` row. The next `msg_event` with no open ticket receives `; Context:` and sets `consumed_on`. Close does not call the router.
- `TestSellerInactivityClosesWhenSectorRuleOnAndSkipsWhenOff`: last message is a seller echo, no assignee. Rule on closes through `CloseRoom` after the sector duration. Rule off leaves the ticket open. A stubbed sector change between passes is what the second pass uses.
- `TestSellerMsgEventRejectsCrossOrgContact`: contact org differs from `org_id`. No ticket, no Live Desk call, no gap row.

**Failure paths covered**: Live Desk 503, Live Desk 4xx (no gap row, no router call), missing ticketer, cross-org task, sector rule off, handover unique row updated instead of duplicated, router not called on close.

**Stubbed at the boundary**: `httptest` for `WenichatsServiceURL` and `RouterBaseURL`. PostgreSQL (`mailroom_test`) and Redis are the test harness, as in `core/tasks/handler/worker_test.go`. The router and Live Desk are not called on the live network.

## Rollout and Rollback

Ship this Mailroom release to production before the Courier release that pushes `seller_msg_event`. Until Courier pushes the type, the new case is idle. There is no Mailroom feature flag; the product flag only controls the Connect drawer (FR-024). Record the consumed task type in `WENI-CHANGELOG.md` for the release version that ships it.

Rollback of this binary while Courier still pushes `seller_msg_event` makes `handleContactEvent` return `unknown contact event type` and stops that contact's queue. Revert Courier first, then Mailroom. The new table and index can stay in place: the previous binary ignores them. A rollback during a Live Desk outage stops the brain skip for contacts that only had a gap row, because the previous binary does not read `wa_seller_room_pending`. Handover rows already inserted are still consumed by the previous binary's `consumeHandoverContext`.

`msgs_msg` rows are not rewritten, so rollback does not resend echoes and does not drop them.

## Constitution Alignment

| Principle | How this spec complies | Exception + justification |
|-----------|------------------------|---------------------------|
| I. Version Control and Review | The change merges through a pull request on `weni-ai/mailroom`. If the diff exceeds 2,000 lines excluding fixtures, split so the handler and the cron each leave `main` working. | none |
| II. Security and Secrets | No new secret. Live Desk auth stays `MAILROOM_WENICHATS_AUTH_TOKEN`. Tests use the harness stubs, not real tokens. | none |
| III. Never Trust the Client | The Redis payload is validated and the org, contact, and channel are reloaded before any side effect. Queue uuid and sector uuid are not taken from the task. | none |
| IV. Explicit, Scoped Authorization | No new HTTP route. The worker rejects a task whose contact or channel is not in `org_id`. The cross-org test asserts no ticket and no Live Desk call. | none |
| V. Observability | Id-only structured logs, existing contact-event metrics, no message text or URN. Expected Live Desk failure is logged and stored, not swallowed. | none |
| VI. Diagnosable Errors | Sentry context is `org_id`, `contact_id`, `channel_id`, `msg_id`, `ticket_uuid`. No names, URNs, or message text. | none |
| VII. Versioned Contracts | The new task type, the new table, and the config key are additive. Existing `msg_event`, `Forward`, and the router body are unchanged. Rollback order is in Rollout. | none |
| VIII. Fail Gracefully and Predictably | Live Desk calls have a 15 second context. Ticket insert is transactional. A Live Desk failure does not crash the worker or block other contacts. The brain is not called on that failure. | none |
| IX. Backward-Compatible Data Evolution | The new table and index are expand-only and owned by a RapidPro migration. The previous binary still works against the new schema. `msgs_msg` is not migrated. | none |
| X. Bounded Retry Over REST | The HTTP client retries only retriable statuses, with the existing retry config, and the room post is keyed by echo id. | The gap cron retries an unresolved row every minute with no attempt cap that deletes it. FR-019 requires the room to open when Live Desk returns and the AI to stay silent until then. The rate is one locked pass per minute. The row stays and the error is logged. The contact queue still drops at three errors if the gap row itself cannot be saved. |
| XI. Scalability and Peak Load | Peak is declared above. State is in PostgreSQL and Redis, not in process memory. The cron holds one Redis lock. The open-ticket query uses the partial index. Sector reads are capped by a page limit and reused inside one pass. | none |
| XII. Tests Exercise Flows | Each flow in Test Strategy enters through `HandleEvent` or the cron and asserts database rows and outbound calls, including failure and the cross-org refusal. | none |
| XIII. Verification Integrity | The suite uses the `mailroom_test` database and stubs Live Desk and the router at HTTP. It does not mock `handleBrainRouting` to prove the brain was skipped. | none |
| XIV. Code Clarity and Language | New code, comments, and this spec are in English. The config value `whatsapp_business_app` stays the Courier metadata value. | none |
| XV. Explicit Over Clever | `sellerHandoverMaxRunes` (32000), the 15 second Live Desk deadline, the cron interval, the sector page cap, and the config key are named constants. | none |
| XVI. Proportional Design | Reuses `Open`'s room create, `Close`, `ForwardIncoming` for shopper gap messages, `consumeHandoverContext`, the default topic, and the contact queue. No new author, queue, or inactivity duration. | none |
| XVII. Contained Changes | Shopper `Forward`, `msg_event`, and the router body stay as they are. The raw-event error log in `handleContactEvent` is not rewritten. | none |
| XVIII. Specification Traceability | Opens with `## Inheritance from Product Spec` in the constitution format. One product spec. Architecture doc is `none`. | The product spec is pinned to commit `f43c28db9e910f8029f7528159283653c0cec5f9` because `git describe --exact-match` finds no tag. That commit is `origin/023-wa-coexistence-seller` and the spec file is clean. The constitution also says the product spec is tagged before the engineering spec. The pin is the commit, which Gate 0 requires when there is no tag. |
| XIX. No Silent Divergence | Divergences is `none`. The queue, the room direction, the gap row, and the handover update are implementation decisions and contradict nothing inherited. | none |
| XX. Commit Messages | Implementation commits use Conventional Commits, imperative, at most 50 characters. | none |
| XXI. Changelog Maintenance | `WENI-CHANGELOG.md` records the new consumed task type under the release that ships it. `CHANGELOG.md` is not used. | none |

## Implementation Decisions

- **Queue**: the org's active default topic (`tickets_topic.is_default`) and its `queue_uuid`. That is the queue `(*service).Open` sends when the caller does not choose another topic, and RapidPro's `OpenTicketSerializer` uses `org.default_ticket_topic` when a topic is not required. No assignee is passed. A purpose-specific queue is a transfer with a reason, which this path does not invent.
- **Room direction**: a new wenichats method posts `direction: "incoming"` with no user and `created_on` = `occurred_on`. `Forward` is left on `dates.Now()` so shopper forwards do not change. `outgoing` is not sent.
- **Silence while Live Desk is down**: a row in `wa_seller_room_pending`, not an open ticket and not the three contact-queue retries. `handleBrainRouting` checks it before consuming a handover, so a previous attendance's context is not consumed while the new room is still down.
- **Which attendances**: `config.seller_attendance = whatsapp_business_app`, set when this handler opens the ticket or forwards an echo into an existing one. Inactivity and the handover write use that marker. An AI-opened ticket that never receives a seller echo stays on Live Desk's current close and does not get a Mailroom handover insert. Mailroom cannot see the Coexistence tag, and that tag is out of scope here.
- **Handover text**: `[shopper]`, `[seller]`, `[agent]` lines from `msgs_msg` in id order, most recent 32000 runes. Those labels are roles in the context string, not a room author. An existing pending row is updated so `uq_wa_conv_handover_pending` holds.
- **One cron** completes gap opens and inactivity closes, so a second scheduler is not added.
- **Inactivity message**: `(*service).Close` only. Mailroom does not compose a new shopper message. The sector payload is read on each pass; the rule is whatever `GET /sectors/` returns for that `sector_uuid`. A missing or disabled rule does not close.
- **No Mailroom flag**: seller tasks are handled whenever they arrive. The product flag does not gate this worker.

## Divergences

none
