# Engineering Specification: Fix opening seller context

**Repository**: weni-ai/mailroom — backend

**Feature Branch**: `008-fix-opening-seller-context`

**Created**: 2026-12-17

**Status**: Draft

## Origin Without Product Spec

- Product Spec: none
- Problem: Courier inserts the seller echo on `msgs_msg` before Mailroom inserts the Live Desk ticket, and `recordSellerHandover` builds the transcript with `created_on >= ticket.OpenedOn()`, so the message that opened the attendance is missing from `wa_conversation_handover`. When that echo is the only seller line, `sellerChannels` stays empty and no history row is written, so the agent resumes without the seller's first line.
- Acceptance criteria: (1) the seller message that opened the attendance is present in the pending handover text the next shopper message sends to the router; (2) an attendance whose only seller message is that opener still writes one pending `history` row; (3) messages that belong to an earlier attendance, and shopper messages sent after that attendance closed and before this ticket opened, are absent from this handover.

## Scope in This Repository

**This repository implements**: the close-time transcript in `recordSellerHandover` includes seller echoes that belong to this attendance but were inserted before `tickets_ticket.opened_on`, including the case where that echo is the only seller line. The row is still one pending `wa_conversation_handover` with `context_type = history`, consumed by the next shopper `msg_event`.

**Out of scope here**: Courier's insert order (`weni-ai/courier`); the Live Desk room (`chats-engine`); Nexus `get_context` and the Langfuse trace (they display the context this row already supplies); changing `tickets_ticket.opened_on` or the RabbitMQ ticket-created payload; rewriting handover rows already consumed; replaying the missed line into a room that is already closed.

**Depends on**: Courier keeps inserting the echo with `direction = O`, `status = S`, and metadata `origin = whatsapp_business_app` before this worker inserts the ticket. No change is required from Courier, Live Desk, or Nexus. The next shopper `msg_event` already consumes the pending row in `consumeHandoverContext`.

## Current State

- `core/tasks/handler/worker.go` `handleTicketEvent` loads the ticket and the contact from the database. On `ticket_closed`, when `tickets_ticket.config` `seller_attendance` is `whatsapp_business_app`, it calls `recordSellerHandover`. Other ticket types do not write a handover. The contact queue retries a returned error while `ErrorCount < 3`, then logs a permanent failure and drops the task (`handleContactEvent`).
- `core/tasks/handler/seller_event.go` `recordSellerHandover` sets the upper bound to `ticket.ClosedOn()` or `time.Now()` when closed is nil, then calls `models.LoadAttendanceMessages(contactID, ticket.OpenedOn(), closed)`. It groups by `channel_id` and writes a row only for channels that have at least one message whose `Origin()` is `whatsapp_business_app`. `sellerTranscript` keeps lines `HandoverRole` accepts (`[shopper]`, `[seller]`, `[agent]`), and `models.RecentHandoverText` keeps the newest 32000 runes (`sellerHandoverMaxRunes`). A contact with no `whatsapp:` URN logs `org_id`, `contact_id`, `ticket_uuid`, and `task_type` and returns nil without writing.
- `core/models/wa_conversation_handover.go` `LoadAttendanceMessages` selects `msgs_msg` for the contact with `created_on >= from`, `created_on <= to`, and `status != 'F'`, ordered by `id`. `UpsertPendingHistoryHandover` inserts `context_type = history` or updates the pending row in place (`ON CONFLICT (channel_id, contact_id) WHERE consumed_on IS NULL`). `postSellerGap` in `seller_event.go` calls the same loader with the gap's `occurred_on`, not `opened_on`, and posts those rows to the room.
- `core/models/tickets.go` `InsertTickets` sets `opened_on` to PostgreSQL `NOW()` after `CreateRoom` returns. The echo's `created_on` is therefore earlier than `opened_on` by the queue delay plus the room call. The production sample is message `14:29:28.213`, ticket `opened_on` `14:29:28.630`. `CreateRoom` uses a 15 second context, so the gap can be seconds, not only the sub-second sample.
- `consumeHandoverContext` (`core/tasks/handler/worker.go`) reads that pending row on the next shopper `msg_event` and appends `; Context:` (or `Context:` when the shopper text is empty). Mailroom does not implement `get_context`.
- `TestSellerAttendanceCloseWritesPendingHandoverConsumedByNextMsg` covers a close whose messages sit inside `[opened_on, closed_on]` (`opened_on = NOW() - 1 hour`, `closed_on = NOW() + 1 hour`). It does not insert a seller row with `created_on < opened_on`.

## Technical Approach

### Components Affected

| Component | Change | Why |
|-----------|--------|-----|
| `core/models/tickets.go` | modified | One lookup for the previous closed ticket of this org and contact, so the pre-open read has an exclusive lower bound. |
| `core/models/wa_conversation_handover.go` | modified | New read of seller-origin rows with `created_on` strictly before `opened_on`. `LoadAttendanceMessages` stays the inclusive window. |
| `core/tasks/handler/seller_event.go` | modified | Merge those rows into the transcript before `sellerTranscript`, so a lone opener still fills `sellerChannels`. |
| `core/tasks/handler/seller_event_test.go` | modified | Flow tests for the opener before `opened_on`, the single-seller attendance, and exclusion of the previous attendance. |
| `WENI-CHANGELOG.md` | modified | Record the transcript fix under the release that ships it. |

### Flow

`handleTicketEvent` is unchanged up to the call. `recordSellerHandover` still runs only for a closed ticket whose config `seller_attendance` is `whatsapp_business_app`.

1. Load the inclusive window as today: `LoadAttendanceMessages(contactID, openedOn, closed)`.
2. Resolve the lower bound for echoes that missed that window. `LatestClosedOnBefore` reads one row: `org_id`, `contact_id`, `id <> this ticket`, `closed_on IS NOT NULL`, `closed_on <= opened_on`, `ORDER BY closed_on DESC LIMIT 1`. When that `closed_on` exists, the pre-open lower bound is that instant (exclusive). When the contact has no earlier closed ticket, the lower bound is `opened_on - sellerOpenerLookback` (`15 * time.Minute`).
3. `LoadOpeningSellerMessages` selects `msgs_msg` for that `org_id` and `contact_id` with `created_on > lower`, `created_on < opened_on`, `direction = O`, `status != 'F'`, and metadata `origin = whatsapp_business_app`, `ORDER BY id DESC LIMIT sellerOpenerMessageCap` (`50`). The handler reverses that page so the transcript stays oldest first.
4. Merge by `id` with the inclusive window. A row cannot fall in both predicates. Group by `channel_id` as today. `sellerTranscript` and `UpsertPendingHistoryHandover` are unchanged. A channel whose only seller line is the pre-open echo now has `sellerChannels` set, so the single-message attendance writes one pending `history` row.
5. Shopper and agent rows are still only those inside `[opened_on, closed_on]`. The pre-open query does not select them, so a shopper message between the previous close and this open stays out.
6. Messages of the previous attendance have `created_on <=` that attendance's `closed_on`, so the exclusive lower bound leaves them out. That includes the previous attendance's own opener, which has `created_on <` the previous `opened_on` and therefore also `<` the previous `closed_on`.

`postSellerGap` keeps calling `LoadAttendanceMessages` with the gap `occurred_on`. This change does not widen that replay.

A pre-open query that hits the cap logs an error with `org_id`, `contact_id`, `ticket_uuid`, and `task_type`, and keeps the newest 50 seller echoes. The opener is the newest of that burst. The write still proceeds.

When the merged set has no seller-origin row, do not call `UpsertPendingHistoryHandover`. Log an error with `org_id`, `contact_id`, `ticket_uuid`, and `task_type`. An empty write would replace a pending summary. Return nil.

### Rejected Alternatives

- Subtract a fixed slack from `opened_on` and reuse it for every role. A slack large enough for the 15 second `CreateRoom` deadline includes the tail of a previous attendance that closed inside that slack, and it also pulls shopper messages from the gap. A slack fitted to the 417ms sample misses a slow room create.
- Set `tickets_ticket.opened_on` to the echo's `created_on`. `InsertTickets` writes `NOW()`, and `TicketRMQMessage.created_on` publishes `opened_on`. Moving that clock changes the ticket-created event and does not repair tickets already opened. The bug is the transcript predicate, not the ticket clock.
- Lower the `from` argument of `LoadAttendanceMessages` for every caller. `postSellerGap` must keep replaying shopper and seller rows from the gap `occurred_on`. A wider shared lower bound would post the previous attendance into the new room.
- Include every row with `created_on` after the previous `closed_on`. The shopper message that already resumed the agent sits in that gap and must not reappear in the next attendance's history.

## Contracts

| Interface | Change | Version impact | Backward compatible |
|-----------|--------|----------------|---------------------|
| `wa_conversation_handover.context_text` for `context_type = history` | modified content | patch | yes. Same columns, same partial unique key, same consume path. The text gains the opening `[seller]` line. Old and new Mailroom both read `context_text`. |
| `wa_conversation_handover` insert / upsert | unchanged shape | patch | yes. `UpsertPendingHistoryHandover` SQL is unchanged. |
| Redis `ticket_closed` on `c:<org_id>:<contact_id>` | unchanged | patch | yes. |
| `msgs_msg` | unchanged | patch | yes. No new row and no status change. |
| `tickets_ticket.opened_on` and the RabbitMQ ticket-created payload | unchanged | patch | yes. |
| `POST {RouterBaseURL}/messages` | unchanged | patch | yes. The existing `; Context:` prefix carries the corrected text. |
| `MAILROOM_*` | unchanged | patch | yes. No new configuration key. |

**Consumers affected**: Nexus already shows the consumed `context_text` in `get_context`. No Nexus release is required. Courier and Live Desk are not called on this path. Operators read the fix in `WENI-CHANGELOG.md` for the release that ships it.

## Data Model and Migrations

- **`wa_conversation_handover`**: same pending row per channel and contact. `context_text` is the transcript after the merge. `occurred_on` stays the close time. `consumed_on` stays null until the next shopper message.
- **`msgs_msg`**: the opener stays the row Courier inserted (`direction = O`, metadata `origin = whatsapp_business_app`, `created_on` before `opened_on`). It is only selected, not updated.
- **`tickets_ticket`**: `opened_on`, `closed_on`, and `config.seller_attendance` are only read. The previous-ticket lookup is a read.

**Migrations**: none. RapidPro's schema is unchanged, and `mailroom_test.dump` is unchanged. The previously deployed Mailroom still reads and writes the same columns; it keeps the old window until this binary is running. Rolling back the binary does not require a schema rollback. Rows written by this binary remain valid `context_text` for the previous binary's `consumeHandoverContext`.

## Non-Functional Requirements

### Peak Load

The change sits on the existing `ticket_closed` path, one attendance close at a time per contact, on `handler:<org_id>`. Peak is that org's seasonal sales window. Closes cannot exceed the 50 `seller_msg_event` tasks per second per org already declared for opening those attendances. Each close adds one `LIMIT 1` ticket lookup and one seller-echo lookup capped at 50 rows, beside the transcript query that already runs. There is no fan-out, no new queue, and no new cron.

### Observability

Structured `logrus` fields on this path: `org_id`, `contact_id`, `ticket_uuid`, `channel_id` when a row is written, and `task_type` `ticket_closed`. On success, log those ids and `pre_open_count` (the number of seller echoes merged from before `opened_on`). On a capped pre-open read, and when a marked attendance closes with zero seller lines, log at error with the same ids. Query and upsert failures are returned and logged by `handleContactEvent` with `org_id`, `contact_id`, and `error_count`. Logs do not include message text, URNs, phone numbers, or `context_text`. The correlation identifier is `ticket_uuid`. No new metric. The existing `mr.ticket_closed_elapsed` and `mr.ticket_closed_latency` gauges already cover this task type.

### Failure Handling

No new outbound call. `handleContactEvent` already bounds the task with `context.WithTimeout` of 5 minutes, and the two new reads and the existing upsert use that context. A cancelled or expired context fails the query, returns the error, and does not write. A failure of `LatestClosedOnBefore`, `LoadOpeningSellerMessages`, `LoadAttendanceMessages`, or `UpsertPendingHistoryHandover` is returned before a partial transcript is written, so a failed pre-open read cannot persist the old window and hide the bug. `handleContactEvent` requeues that task while `ErrorCount < 3`, then logs a permanent failure. The upsert is idempotent: a retry after a successful write updates the same pending row. A retry does not insert a second pending row. There is no HTTP retry and no new attempt cap. The pre-open read is bounded by `sellerOpenerMessageCap`.

### Security and Authorization

The trust boundary is the Redis `ticket_closed` task. `handleTicketEvent` already loads the ticket and the contact by id from PostgreSQL; the transcript uses `ticket.OrgID()` and `ticket.ContactID()`, not ids taken from the task body as a query scope. `LatestClosedOnBefore` and `LoadOpeningSellerMessages` both filter `org_id` and `contact_id`. A message for another contact or another org is not selected. SQL parameters stay bound. The handover text is message content stored in the existing table and is not logged. No new secret.

## Test Strategy

| Success / acceptance criterion | How this repository proves it |
|--------------------------------|-------------------------------|
| The seller message that opened the attendance appears in the history the next shopper message hands to the agent | `TestSellerHandoverIncludesMessageCreatedBeforeOpen` inserts the opener with `created_on` before `opened_on`, closes through `ticket_closed` and `HandleEvent`, and asserts the pending `context_text` and the next shopper router body contain that `[seller]` line ahead of the later seller and shopper lines. |
| An attendance whose only seller message is that opener still generates context | `TestSellerHandoverWritesWhenOnlyOpenerExists` inserts only that pre-open echo, closes through `HandleEvent`, and asserts one pending row with `context_type = history` whose text is that line. |
| Messages from earlier attendances are not included | The same `TestSellerHandoverIncludesMessageCreatedBeforeOpen` also inserts a previous closed ticket, its opener and an in-window seller line, and a shopper message after that `closed_on` and before this `opened_on`. The new `context_text` does not contain those three strings. |

**Flow coverage**: both tests enter through `QueueTicketEvent` and `HandleEvent`, use the `mailroom_test` database, and assert `wa_conversation_handover` plus the router HTTP body. The first test continues through the next shopper `msg_event`, which is the path that attaches `; Context:`. `TestSellerAttendanceCloseWritesPendingHandoverConsumedByNextMsg` stays as the in-window regression.

**Failure paths covered**: `TestSellerHandoverSkipsNonSellerTicket` closes a ticket without `seller_attendance` while a pre-open seller echo exists and asserts no pending `history` row. `TestSellerHandoverIncludesMessageCreatedBeforeOpen` asserts another contact's seller echo in the same instants is absent. `TestSellerHandoverCloseFailureDoesNotWrite` runs `HandleEvent` for `ticket_closed` with a cancelled context and asserts an existing pending summary row is not replaced. A failed pre-open read is returned rather than swallowed; the contact queue's three retries are the existing `handleContactEvent` behavior.

**Stubbed at the boundary**: `httptest` for `WenichatsServiceURL` and `RouterBaseURL`, same harness as `seller_event_test.go`. PostgreSQL and Redis are the test harness. Nexus and Langfuse are not called.

## Rollout and Rollback

Deploy this Mailroom binary. No Courier, RapidPro, or Nexus release has to go with it. There is no feature flag. Attendances that close after the deploy get the corrected transcript. Attendances already closed, and handover rows already consumed, are not rewritten.

Rollback is a binary rollback. The previous process uses the old window again, so later closes can drop the opener once more. Rows this binary already wrote stay readable. No migration is applied or reverted. `msgs_msg` and `opened_on` are untouched, so rollback does not resend messages or shift ticket open times.

## Constitution Alignment

| Principle | How this spec complies | Exception + justification |
|-----------|------------------------|---------------------------|
| I. Version Control and Review | The change merges through a pull request on `weni-ai/mailroom`. The diff is the handover read plus tests, well under 2,000 lines. | none |
| II. Security and Secrets | No new secret. Tests use the harness and do not embed credentials. | none |
| III. Never Trust the Client | The task is not the scope of the read. Ticket and contact are loaded from PostgreSQL, and both new queries bind `org_id` and `contact_id`. | none |
| IV. Explicit, Scoped Authorization | No new HTTP route. The worker re-reads the ticket. The new reads refuse another org or another contact. The non-seller ticket test proves the widened read does not run without the attendance marker. | none |
| V. Observability | Id-only structured logs, including the zero-seller and capped-read errors. Message text and URNs are not logged. The query error is returned, not discarded. | none |
| VI. Diagnosable Errors | Error logs carry `org_id`, `contact_id`, and `ticket_uuid`. No names, URNs, or message text. | none |
| VII. Versioned Contracts | The handover text is a patch to an existing payload. Columns, task types, and `opened_on` stay compatible. | none |
| VIII. Fail Gracefully and Predictably | A failed read returns before the upsert. The worker retries a bounded three times and does not panic. One contact's failure does not stop other orgs. | none |
| IX. Backward-Compatible Data Evolution | No schema change. The previous binary still works against the same tables. Rollback does not drop data. | none |
| XI. Scalability and Peak Load | Peak is declared above. The new reads are `LIMIT 1` and `LIMIT 50`. State stays in PostgreSQL. | none |
| XII. Tests Exercise Flows | Each acceptance criterion is a `HandleEvent` test through the ticket close and, for the history the agent sees, the next shopper message. Scope and failure are covered. | none |
| XIII. Verification Integrity | Tests assert the handover row and the router body against `mailroom_test`. They do not mock `recordSellerHandover` or the SQL. | none |
| XIV. Code Clarity and Language | Code, comments, and this spec are in English. `whatsapp_business_app` stays the stored origin value. | none |
| XV. Explicit Over Clever | `sellerOpenerLookback` (15 minutes) and `sellerOpenerMessageCap` (50) are named constants next to `sellerHandoverMaxRunes`. | none |
| XVI. Proportional Design | The inclusive window, the transcript labels, the 32000-rune trim, and the upsert stay. The fix is one extra bounded read and a merge. | none |
| XVII. Contained Changes | `postSellerGap`, `LoadAttendanceMessages`, `consumeHandoverContext`, and `InsertTickets` keep their current behavior. | none |
| XVIII. Specification Traceability | Opens with `## Origin Without Product Spec` in the constitution format. Product Spec is `none`. | none |
| XX. Commit Messages | Implementation commits use Conventional Commits, imperative, at most 50 characters. | none |
| XXI. Changelog Maintenance | `WENI-CHANGELOG.md` records the transcript fix under the release that ships it. `CHANGELOG.md` is not used. | none |

## Implementation Decisions

- **Where the opener is recovered**: a second read of seller-origin rows with `created_on` strictly before `opened_on`, merged by `id` with the existing `[opened_on, closed_on]` window. The ticket clock stays `NOW()`.
- **Lower bound**: the previous closed ticket's `closed_on` for the same org and contact, exclusive. That is what keeps the earlier attendance out even when this open is only a few hundred milliseconds after the echo. The 15 minute lookback applies only when the contact has no earlier closed ticket, so the first attendance of a contact stays a bounded read and still covers the 15 second room deadline plus queue delay.
- **Which rows before `opened_on`**: seller origin only (`direction = O` and `origin = whatsapp_business_app`). Shopper and agent lines before `opened_on` stay out, including the shopper message that consumed the previous handover.
- **Cap**: 50 newest pre-open seller echoes. The opener is the newest of the burst that landed before `InsertTickets`. Hitting the cap is logged and does not drop the write.
- **No backfill**: closes that already ran keep the transcript they wrote. The next close after deploy is the first corrected one.
- **Empty seller set**: still no upsert, so a pending summary is not replaced with an empty history. The new error log is what makes that miss visible.
