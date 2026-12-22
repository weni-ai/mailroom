# Engineering Specification: Handle Instagram DM handoff

**Repository**: weni-ai/mailroom — backend

**Feature Branch**: `008-handle-ig-dm-handoff`

**Created**: 2026-12-22

**Status**: Draft

## Origin Without Product Spec

- Product Spec: none
- Problem: Mailroom's contact-event switch does not handle `ig_dm_handoff`. Courier can already persist Instagram secondary actions as incoming `msgs_msg` rows and queue that task; an unknown type returns `unknown contact event type` and stops that contact's queue, and treating the row as `msg_event` would send it into flows and the AI agent.
- Acceptance criteria:
  - AC-M1: A Redis `ig_dm_handoff` for an existing contact is consumed, the contact queue continues, and no flow or AI session is started.
  - AC-M2: The human attendance / Live Desk path used for an unspecific agent transfer receives the stored incoming message (`msg_id`) and can render `text`, `attachments`, and `ig_dm_trigger`.
  - AC-M3: `new_contact: true` still results in human routing (the contact was created by Courier on this write).
  - AC-M4: A second `ig_dm_handoff` with the same `msg_uuid` does not open a second ticket.
  - AC-M5: A normal Instagram `msg_event` (user-initiated DM) is unchanged.
  - AC-M6: An unknown type other than `ig_dm_handoff` still errors as today.

## Scope in This Repository

**This repository implements**: consumption of the Redis task `ig_dm_handoff` on `c:<org_id>:<contact_id>`; loading the contact and the already-committed incoming `msgs_msg` row; opening or reusing human attendance on the same unspecific Live Desk transfer path seller echo already uses; forwarding the stored incoming message (`text`, `attachments`, metadata including `ig_dm_trigger`) into that room; marking the row handled; skipping `handleMsgEvent`, flow start, IVR, and the brain for this task; leaving `msg_event` unchanged; keeping the unknown-type stall for every other unknown type.

**Out of scope here**: Meta webhook classification, channel flags `require_user_initiated_dm` / `route_secondary_dm_to_human`, `WriteMsg` / `WriteChannelEvent`, comments (`ig_comment` / `forward_comments`), FBA, WAC, delivery reports, echo, and deleted messages (Courier, `016-ig-dm-handoff`); Live Desk UI labels and empty-text rendering (chats-engine); writing the channel flags (Integrations / ops); changing `msg_event`.

**Depends on**: Courier (`weni-ai/courier`, spec `specs/016-ig-dm-handoff`, contract `specs/016-ig-dm-handoff/contracts/ig-dm-handoff.md`) persists the incoming row and pushes `ig_dm_handoff`. This spec consumes that payload and does not insert another `msgs_msg` row. Live Desk (chats-engine) accepts `Forward` as `direction: "incoming"` with metadata. RapidPro owns the PostgreSQL schema; this change adds no table.

## Current State

- `core/tasks/handler/worker.go` `handleContactEvent` pops `c:<org_id>:<contact_id>` and switches on task type. `msg_event` calls `handleMsgEvent`. `seller_msg_event` calls `handleSellerMsgEvent`. `new_conversation` and `referral` call `HandleChannelEvent`. Any other type returns `unknown contact event type` and leaves the contact loop. A handler error is requeued at the front of the contact queue while `ErrorCount < 3`, then dropped. `ig_dm_handoff` is not a case, so enabling Courier flag 2 before this handler ships stalls Instagram contacts.
- `handleMsgEvent` loads open tickets, calls `(*Ticket).ForwardIncoming` for each (errors ignored), may fire a trigger, may resume a flow, and calls `handleBrainRouting` only when the org has Brain on, the contact has zero open tickets, and `shouldRouteToBrain` is true. `markMsgHandled` then sets the shopper message to handled and calls `UpdateTicketLastActivity`. Instagram comments are gated by `forward_comments` inside `shouldRouteIGCommentToBrain`. This path is the AI/flows path Courier just avoided for secondary actions.
- `handleBrainRouting` skips the brain when `HasUnresolvedSellerRoom` is true, otherwise posts to `{RouterBaseURL}/messages`. An open ticket already prevents this call because `handleMsgEvent` requires `len(tickets) == 0`.
- `core/tasks/handler/seller_event.go` is the analogous dedicated contact-queue handler. `liveDeskTarget` selects an active `wenichats` ticketer with a non-empty `sector_uuid` and the org's active default topic with a non-empty `queue_uuid`. `OpenSellerRoom` creates the room on that queue with no assignee. Seller echoes are outgoing (`direction=O`, `status=S`) and are posted with `RecordSellerEcho`. `ig_dm_handoff` is incoming (`direction=I`, `status=P`) and must show as a shopper message.
- `services/tickets/wenichats/service.go` `Forward` posts `{WenichatsServiceURL}/msgs/` with `direction: "incoming"`, `text` only when non-blank, `attachments`, `metadata`, and `external_id` when present. `created_on` is now. `(*Ticket).ForwardIncoming` in `core/models/tickets.go` is the shopper path `handleMsgEvent` already uses.
- `web/ticket/open.go` is how an AI transfer becomes a ticket: RapidPro resolves a topic and Mailroom opens the room. `OpenTicketSerializer` in RapidPro uses `org.default_ticket_topic` when no topic is sent. `(*Topic).QueueUUID` is `tickets_topic.queue_uuid`.
- `models.GetMessagesByID` loads `msgs_msg` rows by org, direction, and ids. `UpdateMessage` sets status, visibility, and `msg_type`. Incoming handled messages use status `H` and `msg_type` `I`.
- Courier does not push handoff rows onto the send queue `msgs`. Mailroom has no Instagram send on this path today and must not add one.
- Mailroom never reads `channels_channel.config` keys `require_user_initiated_dm` or `route_secondary_dm_to_human`.

## Technical Approach

### Components Affected

| Component | Change | Why |
|-----------|--------|-----|
| `core/tasks/handler/worker.go` | modified | Register `ig_dm_handoff` on the contact-event switch next to `msg_event`, `seller_msg_event`, `new_conversation`, and `referral`. |
| `core/tasks/handler/ig_dm_handoff.go` | new | Decode the task, load contact and row, open or reuse attendance, forward the incoming message, mark handled. |
| `core/tasks/handler/ig_dm_handoff_test.go` | new | Flow tests through `HandleEvent`. |
| `core/tasks/handler/seller_event.go` | unchanged | `liveDeskTarget` stays the Live Desk selector. The IG handler calls it; seller behaviour stays. |
| `services/tickets/wenichats/seller.go` | unchanged | `OpenSellerRoom` already creates the unspecific Live Desk room. |
| `core/models/tickets.go` | unchanged | `ForwardIncoming` and `LoadOpenTicketsForContact` already forward a shopper message. |
| `core/models/msgs.go` | unchanged | `GetMessagesByID` and `UpdateMessage` already load and mark the row. |
| `WENI-CHANGELOG.md` | modified | Record the consumed task type under the release that ships it. |

### Flow

Courier pushes `ig_dm_handoff` on `c:<org_id>:<contact_id>` and a `handle_contact_event` task on `handler:<org_id>`. `handleContactEvent` decodes the payload below and does not call `handleMsgEvent`, `requestToRouter`, `FindMatchingMsgTrigger`, `HandleChannelEvent`, or `runner.ResumeFlow`.

Task fields, consumed as identifiers; the stored row is the source of truth for `text`, `attachments`, `metadata`, and `external_id`:

| Field | Meaning |
|-------|---------|
| `org_id` | Org that owns the contact, channel, and message |
| `channel_id` | Instagram channel |
| `contact_id` | Contact Courier already created or found for `instagram:<id>` |
| `urn` | `instagram:<id>` |
| `urn_id` | Contact URN id |
| `msg_id`, `msg_uuid` | Existing incoming `msgs_msg` row |
| `msg_external_id` | Meta `mid`, or empty |
| `text` | Body, postback title, joined feedback payloads, or empty |
| `attachments` | S3 / `geo:` values already stored on the row, or null |
| `metadata` | Copy of `msgs_msg.metadata`, always including `ig_dm_handoff: true` and `ig_dm_trigger` |
| `ig_dm_trigger` | Same value as `metadata.ig_dm_trigger` |
| `new_contact` | True when this write created the contact. Informational; human routing still runs |
| `created_on` | RFC3339 row `created_on` |

The handler loads the org, the contact, the channel, and the incoming row with `GetMessagesByID(..., DirectionIn, ...)`. The contact's org, the channel's org, the row's org, and `org_id` must be the same. The row's `contact_id`, `channel_id`, and `uuid` must match the task. The row must be `direction=I`. `metadata.ig_dm_handoff` must be JSON `true`. A missing contact, a mismatched org, a missing row, or a row that is not a handoff is logged with ids only and the task returns nil. It does not call Live Desk, does not insert a ticket, and does not call the brain.

Unknown extra metadata keys are ignored. `ig_dm_trigger` values `story_mention`, `story_reply`, `like_heart`, `message_reaction`, `postback`, `optin`, `referral`, `messaging_feedback`, and `unknown` all take this same human path. Trigger `unknown` is logged at info with ids and `ig_dm_trigger`; it does not page on-call.

If the loaded row is already status `H`, return nil. That is the idempotent redelivery of the same `msg_id` / `msg_uuid`. Do not open a ticket and do not post to Live Desk again.

**Open ticket already exists** (`LoadOpenTicketsForContact`). Do not open another. Call `ForwardIncoming` with the stored `msg_uuid`, `text`, `attachments`, `metadata`, and `external_id`. Check the error. Then `UpdateMessage` to status `H`, visibility `V`, `msg_type` `I`, and `UpdateTicketLastActivity`. This is the project's existing "already in human attendance" rule.

**No open ticket, Live Desk configured.** Live Desk configured means `liveDeskTarget`: an active ticketer of type `wenichats` whose config `sector_uuid` is non-empty, and the org's active default topic (`tickets_topic.is_default`) with a non-empty `queue_uuid`. That `queue_uuid` is the queue an unspecific transfer already uses. No assignee is sent. Derive a ticket UUID v5 from `msg_uuid` so a retry of the same task uses the same uuid. `LookupTicketByUUID`: if that ticket exists and is open, reuse it; if it exists and is closed, do not open another. Otherwise `OpenSellerRoom` with that ticket uuid, then insert the ticket the same way seller echo does (`InsertTickets`, opened event, notifications) with `external_id` from the room, `assignee_id` null, and no seller config marker. Forward the incoming row with `ForwardIncoming`. Mark the row handled. Update last activity. `new_contact: true` uses this same open. Do not allocate a topup. Do not queue an outgoing send.

**No Live Desk configured.** Mark the row handled as inbox (`H` / `V` / `I`). Do not insert a ticket. Do not call the brain. The artifact stays on `msgs_msg` for the RapidPro inbox. A later user-initiated `msg_event` is unchanged, including brain routing when no ticket is open.

**Room post.** Reuse `ForwardIncoming` / `Forward`. `direction` stays `incoming`. Empty `text` is posted as empty; Mailroom does not invent display copy for `like_heart`, `story_mention`, or `optin`. Full metadata is passed through so Live Desk can render `ig_dm_trigger` and the extra keys. `outgoing` is not used.

**Deleted or blocked contact.** Same as `handleMsgEvent`: mark the row handled and archived, do not open a ticket.

The contact queue continues after a nil return. A later `msg_event` for a user-initiated DM still enters `handleMsgEvent`. While this handler's ticket is open, that path already skips the brain.

### Rejected Alternatives

- Calling `handleMsgEvent` for the handoff: it can fire a trigger, resume a flow, and call the brain.
- Treating the task as `new_conversation` or `referral`: Courier already decided this path is not a channel event.
- Reading `require_user_initiated_dm` / `route_secondary_dm_to_human`: if the task arrived, Courier already decided.
- Posting `direction: "outgoing"` or `RecordSellerEcho`: this row is an incoming shopper message, not a seller echo, and outgoing posts are sent back to the channel.
- Keying idempotency only on `msg_external_id`: optin, referral, unknown, and some postbacks have an empty `mid`.
- A dedicated Instagram-secondary Live Desk queue: the unspecific transfer already uses the default topic queue.
- A new gap table and cron for Live Desk downtime: seller echo needed that because a product spec required AI silence while Live Desk was down. This change is lite; the contact-queue retry, HTTP logs, and the pending row keep the failure recoverable.
- Swallowing every unknown contact-event type: AC-M6 keeps today's stall for types other than `ig_dm_handoff`.
- Changing comment handling or `msg_event`.

## Contracts

| Interface | Change | Version impact | Backward compatible |
|-----------|--------|----------------|---------------------|
| Redis task `ig_dm_handoff` on `c:<org_id>:<contact_id>` / `handle_contact_event` on `handler:<org_id>` | added (consumer) | minor | yes. Existing task types are unchanged. Mailroom must be in production before both Courier flags are true. |
| `msgs_msg.metadata` keys `ig_dm_handoff` and `ig_dm_trigger` | consumed | minor | yes. Readers that ignore unknown metadata keys stay valid. |
| `POST {WenichatsServiceURL}/msgs/` via `Forward` | used, not modified | patch | yes. Same shopper `direction: "incoming"` body, including metadata. |
| `POST {WenichatsServiceURL}/rooms/` via `OpenSellerRoom` | used, not modified | patch | yes. Same room create as seller echo: default topic queue, no assignee. |
| `msgs_msg` for the handoff row | status `P` → `H` after successful handling | patch | yes. Direction stays `I`. No new row. No send-queue push. |
| `tickets_ticket` | insert when no open ticket and Live Desk is configured | patch | yes. Same columns as an unspecific open. No new config key. |
| `msg_event` / `new_conversation` / `referral` | unchanged | patch | yes. |
| `MAILROOM_*` | unchanged | patch | yes. No new configuration key. |
| `channels_channel.config` | not read | patch | yes. |

**Consumers affected**: Courier is the producer of `ig_dm_handoff` and already implements the payload. Live Desk receives room creates and incoming messages. Operators read the new task type in `WENI-CHANGELOG.md` for the release that ships it. chats-engine may later label `ig_dm_trigger`; that is not this repository.

## Data Model and Migrations

- **`msgs_msg`**: the row Courier inserted stays `direction = I`, `visibility = V`, metadata including `ig_dm_handoff: true` and `ig_dm_trigger`. After successful handling Mailroom sets `status = H` and `msg_type = I`. The row is not pushed onto `msgs`.
- **`tickets_ticket`**: opened only when no ticket is open and Live Desk is configured. Same shape as an unspecific open: default topic, no assignee. No new config key.
- **No new table.** Idempotency uses `msg_uuid` / `msg_id` and the handled status. Ticket uuid is derived from `msg_uuid`.

**Migrations**: none. RapidPro schema is unchanged. The previously deployed Mailroom still reads and writes `msgs_msg` and `tickets_ticket` as before. Rolling back the binary does not require a schema rollback. A leftover `ig_dm_handoff` task after rollback stalls that contact's queue until the type is consumed again or the flags are cleared; that order is in Rollout and Rollback.

## Non-Functional Requirements

### Peak Load

Peak is 50 `ig_dm_handoff` tasks per second per org during a promotional Instagram story window, on top of that org's existing user-initiated `msg_event` peak, both on `handler:<org_id>` and serialized per contact by the contact lock `handleContactEvent` already takes. There is no fan-out and no new queue.

### Observability

Structured `logrus` fields: `org_id`, `contact_id`, `channel_id`, `msg_id`, `ticket_uuid`, `task_type` (`ig_dm_handoff`), `ig_dm_trigger`, and `elapsed_ms` from `task.QueuedOn` to the room post. The existing `mr.<type>_elapsed` and `mr.<type>_latency` gauges and `metrics.ObserveContactEventElapsed` / `ObserveContactEventLatency` record the new type because they key off `contactEvent.Type`. Correlation is the contact-queue task plus `msg_id`. Errors that reach Sentry go out at error level with those opaque ids. Logs do not include message text, attachments, URNs, phone numbers, or the auth token. Trigger `unknown` is an info log, not a page. A Live Desk failure is logged and returned; it is not discarded.

### Failure Handling

Live Desk calls (`OpenSellerRoom`, `Forward`) use a `context.Context` deadline of 15 seconds, the same bound `Open` and `OpenSellerRoom` already use, and the existing `httpx.RetryConfig` on the wenichats client. Retries inside that client run only for connection errors, timeouts, HTTP 5xx, and HTTP 429. A 4xx is not retried. The room create is keyed by the ticket uuid derived from `msg_uuid`. Forward is keyed by Mailroom-side handled status because `Forward` does not send `msg_uuid` and `msg_external_id` may be empty.

A retriable Live Desk failure is returned to `handleContactEvent`, which requeues the task up to three times. After that the error is logged as a permanent failure. The incoming row stays at status `P` so it remains recoverable from the inbox. Ticket insert and the opened event stay in one PostgreSQL transaction. The handler does not mark the row handled until Live Desk has accepted the forward, or until the no-Live-Desk inbox path runs. A 4xx is logged with ids, the row stays `P`, and the task returns nil so a bad request does not stall the contact forever; the row remains recoverable.

A missing or mismatched payload returns nil after an id-only log, so a poison task does not stall the queue. Database errors are returned and follow the three-attempt cap.

### Security and Authorization

The trust boundary is the Redis task Courier pushes. The handler validates types and required ids, then reloads the contact, the channel, and the `msgs_msg` row and checks they belong to `org_id` before any Live Desk call or any insert. A mismatched or missing contact does not open a ticket. `sector_uuid` and `queue_uuid` come from the ticketer and the default topic, not from the task. The task cannot set an assignee or `direction`. Channel flags are not read. Live Desk auth stays `WenichatsAuthToken` from `runtime.Config` (`MAILROOM_WENICHATS_AUTH_TOKEN`), already injected at runtime. No new secret. SQL uses bound parameters through existing model helpers. Message text is forwarded to Live Desk and is not written to logs.

## Test Strategy

| Success / acceptance criterion | How this repository proves it |
|--------------------------------|-------------------------------|
| AC-M1: A Redis `ig_dm_handoff` for an existing contact is consumed, the contact queue continues, and no flow or AI session is started. | `TestIGDMHandoffOpensTicketWithoutBrainOrFlow` queues `ig_dm_handoff` then a following `msg_event` on the same contact and asserts the second task is consumed, the router is not called for the handoff, and no flow session is started. |
| AC-M2: The human attendance / Live Desk path used for an unspecific agent transfer receives the stored incoming message (`msg_id`) and can render `text` / `attachments` / `ig_dm_trigger`. | The same test asserts one ticket on the default topic queue, no assignee, and a Live Desk post with `direction=incoming`, the stored text, attachments, and metadata including `ig_dm_trigger`. |
| AC-M3: `new_contact: true` still results in human routing. | `TestIGDMHandoffNewContactOpensTicket` uses `new_contact: true` and asserts the same open path. |
| AC-M4: A second `ig_dm_handoff` with the same `msg_uuid` does not open a second ticket. | `TestIGDMHandoffSameMsgUUIDDoesNotOpenSecondTicket` delivers the same task twice and asserts one ticket. A second distinct handoff while the ticket is open is covered by `TestIGDMHandoffSecondDoesNotOpenAnotherTicket`. |
| AC-M5: A normal Instagram `msg_event` (user-initiated DM) is unchanged. | `TestIGDMHandoffLeavesUserDMMsgEventUnchanged` handles a user-initiated Instagram `msg_event` with Brain on and no open ticket and asserts the router is called as today. |
| AC-M6: An unknown type other than `ig_dm_handoff` still errors as today. | `TestUnknownContactEventTypeStillErrors` queues a type that is neither `ig_dm_handoff` nor a known type and asserts `unknown contact event type` and that the contact queue does not continue. |

**Flow coverage**: the tests enter through `HandleEvent`, hit the `mailroom_test` database and Redis, and assert tickets, `msgs_msg`, and the Live Desk and router HTTP calls.

- `TestIGDMHandoffOpensTicketWithoutBrainOrFlow`: existing contact, `story_reply` with text, attachments, and metadata. One ticket, incoming room post, row status `H`, router not called, no outgoing send, following event consumed.
- `TestIGDMHandoffNewContactOpensTicket`: `new_contact` true, same open path.
- `TestIGDMHandoffEmptyTextStillForwards`: `like_heart` with empty text. Live Desk still receives the post with metadata `ig_dm_trigger`.
- `TestIGDMHandoffOpenTicketForwardsWithoutNewTicket`: contact already in human attendance. Forward into that ticket, no second ticket.
- `TestIGDMHandoffSameMsgUUIDDoesNotOpenSecondTicket`: redelivery of the same `msg_uuid` after success. One ticket, no second open.
- `TestIGDMHandoffEmptyExternalIDStillIdempotent`: empty `msg_external_id`. Redelivery still does not open a second ticket.
- `TestIGDMHandoffNoTicketerMarksInbox`: no wenichats ticketer. No ticket. Row marked handled. Router not called for this task.
- `TestIGDMHandoffLeavesUserDMMsgEventUnchanged`: user-initiated Instagram `msg_event` still routes to the brain when Brain is on and no ticket is open.
- `TestUnknownContactEventTypeStillErrors`: unknown type other than `ig_dm_handoff`.
- `TestIGDMHandoffRejectsCrossOrgContact`: contact org differs from `org_id`. No ticket, no Live Desk call.

**Failure paths covered**: Live Desk 503 (task error, row stays `P`, router not called), Live Desk 4xx (logged, row stays `P`), missing ticketer, cross-org task, missing handoff marker on the row, unknown extra metadata key ignored, unknown contact-event type still errors, empty `mid` redelivery.

**Stubbed at the boundary**: `httptest` for `WenichatsServiceURL` and `RouterBaseURL`. PostgreSQL (`mailroom_test`) and Redis are the test harness, as in `core/tasks/handler/seller_event_test.go`. The router and Live Desk are not called on the live network.

## Rollout and Rollback

1. Ship this Mailroom release to production so `ig_dm_handoff` is accepted. Until Courier flag 2 is true, the new case is idle.
2. Courier with both flags default off is already safe: no new task is pushed.
3. Set `require_user_initiated_dm: true` on a pilot IG channel (secondary actions disappear; AI only sees user DMs). Mailroom is not involved.
4. Set `route_secondary_dm_to_human: true` on that channel. Channel cache delay in Courier is up to 5 minutes.
5. Record the consumed task type in `WENI-CHANGELOG.md` for the release version that ships it.

There is no Mailroom feature flag. Rollback of this binary while flag 2 is on makes `handleContactEvent` return `unknown contact event type` and stops that contact's queue. Clear `route_secondary_dm_to_human` first (and wait for Courier's channel cache), drain leftover `ig_dm_handoff` tasks, then roll Mailroom back. Incoming handoff rows already stored stay on `msgs_msg`. Tickets already opened stay open.

## Constitution Alignment

| Principle | How this spec complies | Exception + justification |
|-----------|------------------------|---------------------------|
| I. Version Control and Review | The change merges through a pull request on `weni-ai/mailroom` and stays under 2,000 changed lines. | none |
| II. Security and Secrets | No new secret. Live Desk auth stays `MAILROOM_WENICHATS_AUTH_TOKEN`. Tests use harness stubs. | none |
| III. Never Trust the Client | The Redis payload is validated and the org, contact, channel, and row are reloaded before any side effect. Queue uuid and sector uuid are not taken from the task. | none |
| IV. Explicit, Scoped Authorization | No new HTTP route. The worker rejects a task whose contact, channel, or row is not in `org_id`. The cross-org test asserts no ticket and no Live Desk call. | none |
| V. Observability | Id-only structured logs, existing contact-event metrics, no message text or URN. Live Desk failure is logged and returned, not swallowed. | none |
| VI. Diagnosable Errors | Sentry context is `org_id`, `contact_id`, `channel_id`, `msg_id`, `ticket_uuid`. No names, URNs, or message text. | none |
| VII. Versioned Contracts | The new task type is additive. Existing `msg_event`, `Forward`, and the router body are unchanged. Rollback order is in Rollout. | none |
| VIII. Fail Gracefully and Predictably | Live Desk calls have a 15 second context. Ticket insert is transactional. A Live Desk failure does not crash the worker or block other contacts. The brain is not called for this task. | none |
| IX. Backward-Compatible Data Evolution | No schema change. Status `H` on an incoming row is the existing handled state. The previous binary still works against the live schema. | none |
| X. Bounded Retry Over REST | The HTTP client retries only retriable statuses, with the existing retry config. The contact queue retries a returned error up to three times. After that the failure is logged and the row stays at `P`. | none |
| XI. Scalability and Peak Load | Peak is declared above. State is in PostgreSQL and Redis. Work is serialized per contact on the existing queue. | none |
| XII. Tests Exercise Flows | Each flow in Test Strategy enters through `HandleEvent` and asserts database rows and outbound calls, including failure and the cross-org refusal. | none |
| XIII. Verification Integrity | The suite uses the `mailroom_test` database and stubs Live Desk and the router at HTTP. It does not mock `handleMsgEvent` to prove the brain was skipped. | none |
| XIV. Code Clarity and Language | New code, comments, and this spec are in English. Metadata keys `ig_dm_handoff` and `ig_dm_trigger` stay the Courier contract names. | none |
| XV. Explicit Over Clever | The 15 second Live Desk deadline, the task type name, and the ticket-uuid derivation from `msg_uuid` are named in code. | none |
| XVI. Proportional Design | Reuses `liveDeskTarget`, `OpenSellerRoom`, `ForwardIncoming`, `GetMessagesByID`, `UpdateMessage`, and the contact queue. No new table, queue, or flag. | none |
| XVII. Contained Changes | `msg_event`, comment handling, and seller echo stay as they are. | none |
| XVIII. Specification Traceability | Opens with `## Origin Without Product Spec` in the constitution format. Product Spec is `none`. | none |
| XIX. No Silent Divergence | No Product Spec is inherited. | none |
| XX. Commit Messages | Implementation commits use Conventional Commits, imperative, at most 50 characters. | none |
| XXI. Changelog Maintenance | `WENI-CHANGELOG.md` records the new consumed task type under the release that ships it. `CHANGELOG.md` is not used. | none |

## Implementation Decisions

- **Queue / transfer reason**: the org's active default topic (`tickets_topic.is_default`) and its `queue_uuid`, selected by `liveDeskTarget`. That is the queue an unspecific transfer already uses. No assignee is passed. No dedicated Instagram-secondary reason or queue.
- **Already in human attendance**: if `LoadOpenTicketsForContact` returns any open ticket, forward into those tickets and do not open another. Same rule `handleMsgEvent` already uses for a shopper message.
- **Live Desk rendering**: Mailroom posts stored `text`, `attachments`, and full `metadata` through `ForwardIncoming`. Empty text stays empty. Labeling `ig_dm_trigger` and choosing copy for `like_heart`, `story_mention`, and `optin` is Live Desk's display, outside this repository. Mailroom's obligation is to expose the artifact.
- **No Live Desk**: mark the row handled as inbox, insert no ticket, call no brain. A later user-initiated `msg_event` stays AC-M5.
- **Live Desk unavailable**: return the error, use the contact queue's three attempts, keep HTTP logs, leave the row at `P`. No new gap table in this lite change.
- **AI silence while the ticket is open**: reuse the existing rule. `handleMsgEvent` calls the brain only when the contact has zero open tickets. This handler opens that ticket; it does not add a second silence mechanism.
- **Trigger `unknown`**: land in the same human queue as the other triggers. Log info with ids and `ig_dm_trigger`. Do not page on-call.
- **Idempotency**: same `msg_id` / `msg_uuid`. If the row is already `H`, return nil. Ticket uuid is derived from `msg_uuid`. Do not key only on `mid`.
- **Source of truth**: `text`, `attachments`, `metadata`, and `external_id` come from the loaded `msgs_msg` row, not from a divergent task copy.
- **`new_contact`**: informational. Courier already created the contact. Human routing still runs.
- **No topup and no send**: Courier did not bill this inbound and did not queue it on `msgs`. Mailroom does not allocate a topup and does not send anything to Instagram.
- **Cycle**: lite. Implement from this spec. Plan and tasks are optional.
- **No Mailroom flag**: handoff tasks are handled whenever they arrive. Courier's channel flags gate production of the task.

## Open Questions

- none
