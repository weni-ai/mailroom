---

description: "Task list for fixing Zendesk ticket reopen after close"
---

# Tasks: Fix Zendesk ticket reopen after close

**Input**: Design documents from `/specs/009-fix-zendesk-ticket-reopen/`
**Prerequisites**: `plan.md` (required), `spec.md` (required), `research.md`, `data-model.md`, `contracts/zendesk-callbacks.md`, `quickstart.md`

**Tests**: Explicitly requested in `spec.md` (Test Strategy), `plan.md` (Delivery Sequence), and Constitution Principle XII/XIII. Write failing tests first to prove both reported bugs before applying the fixes.

**Organization**: Tasks are grouped by user story so each increment can be implemented and verified independently, following the delivery sequence in `plan.md`.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies on incomplete tasks)
- **[Story]**: Which user story this task belongs to (`[US1]`, `[US2]`)
- Include exact file paths in every task description

---

## Phase 1: Setup (Baseline Verification)

**Purpose**: Confirm the existing Zendesk package compiles and passes before making changes.

- [X] T001 Run baseline Zendesk tests with `go test ./services/tickets/zendesk/ -p=1 -count=1` to confirm PostgreSQL (`mailroom_test`), Redis, and RabbitMQ harness health

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: No new schema, routes, dependencies, or shared cross-package infrastructure are required (`core/models` and `services/tickets/utils.go` stay untouched).

*No blocking foundational tasks — proceed directly to Phase 3.*

---

## Phase 3: User Story 1 - Final-Close Webhook Recognition & Repeated-Close Guard (Priority: P1) 🎯 MVP

**Goal**: Recognize `Fechado` (any letter case) in `status_changed` webhooks to close open Mailroom tickets (AC-1), and ignore final-close webhooks (`closed`, `cerrado`, `fechado`) for already-closed tickets so `closed_on`, closed events, and `ticket_closed` (CSAT) tasks are not duplicated (AC-6). Both ship together so `fechado` never triggers a duplicate CSAT flow.

**Independent Test**: Run `go test ./services/tickets/zendesk/ -p=1 -count=1` covering `status_test.go` and the `status_changed` webhook flow tests in `web_test.go` (`Fechado` on open ticket closes it; `Resolvido` then `Fechado` and `Closed` leave one closed event and one `ticket_closed` task in Redis; final close on a ticket seeded with `InsertClosedTicket` leaves `closed_on` unchanged and emits one Info log).

### Tests for User Story 1 ⚠️

> **NOTE: Write these tests FIRST and confirm the `Fechado` open-ticket test fails before implementation (proving bug 2).**

- [X] T002 [P] [US1] Add unit tests for `fechado`, `Fechado`, `FECHADO` and `zendeskStatusIsFinal` (`closed`, `cerrado`, `fechado`, case-insensitive; `solved`, `resuelto`, `resolvido` false) in `services/tickets/zendesk/status_test.go`
- [X] T003 [P] [US1] Add `status_changed` webhook test fixtures for `Fechado`, `Resolvido`, and `Closed` cases in `services/tickets/zendesk/testdata/`
- [X] T004 [US1] Add HTTP flow tests in `services/tickets/zendesk/web_test.go` verifying: (a) `Fechado` on an open ticket sets `tickets_ticket.status` to `C` with one closed event (AC-1), (b) `Resolvido` then `Fechado` and `Resolvido` then `Closed` leave one `tickets_ticketevent` close row and one queued `ticket_closed` task in Redis after resetting Redis (AC-6), and (c) final close on a ticket seeded with `InsertClosedTicket` leaves `tickets_ticket.closed_on` unchanged (later than 2018) and writes one Info log (AC-6) (depends on T003)

### Implementation for User Story 1

- [X] T005 [US1] Add `zendeskStatusIsFinal` (`closed`, `cerrado`, `fechado`, any letter case) and refactor `zendeskStatusIsClosed` to reuse `zendeskStatusIsFinal` plus `solved`, `resuelto`, `resolvido` in `services/tickets/zendesk/utils.go`
- [X] T006 [US1] Guard `status_changed` in `handleTicketerWebhook` so that when `zendeskStatusIsFinal` is true and the ticket is already closed (`C`), it logs one structured `logrus` Info entry with opaque fields (`org_id`, `contact_id`, `ticket_uuid`, `external_id`, `ticketer`, `zendesk_status`, `request_id` from `middleware.GetReqID(ctx)`) and returns `200 {"status": "handled"}` with no DB write and no event in `services/tickets/zendesk/web.go` (depends on T005)

**Checkpoint**: User Story 1 is complete and independently testable via `go test ./services/tickets/zendesk/ -p=1 -count=1`.

---

## Phase 4: User Story 2 - Zendesk Status Lookup & Channelback Reopen Gate (Priority: P1)

**Goal**: Before reopening a closed Mailroom ticket on channelback, look up the Zendesk ticket status via `GET /api/v2/tickets/show_many.json?ids={id}` using a 5 s timeout and no retries; reopen only on active statuses (AC-3), keep closed on finished (AC-2) or unknown statuses (AC-4), always deliver the reply, persist the redacted HTTP trace, write one structured decision log (AC-5), and skip the lookup for open tickets (AC-7) or invalid secrets.

**Independent Test**: Run `go test ./services/tickets/zendesk/ -p=1 -count=1` covering `service_test.go` (5 s deadline, no retry, shared client untouched, refreshed token redaction) and the channelback HTTP flow tests in `web_test.go` (AC-2, AC-3, AC-4, AC-5, AC-7, and 401 refusal path).

### Tests for User Story 2 ⚠️

> **NOTE: Write these tests FIRST and confirm the `solved`/`closed` channelback test fails before implementation (proving bug 1).**

- [X] T007 [P] [US2] Create `services/tickets/zendesk/service_test.go` with a custom `http.RoundTripper` test verifying: (a) the lookup request has a 5 s deadline, (b) the shared `http.Client` timeout and retry settings remain unchanged, (c) a 503 response is not retried, and (d) the post-call redactor redacts both the original OAuth token and a refreshed OAuth token while ignoring empty tokens
- [X] T008 [P] [US2] Add channelback and `show_many.json` mock response fixtures (`solved`, `closed`, `open`, `pending`, missing ticket, 503 error) in `services/tickets/zendesk/testdata/`
- [X] T009 [US2] Add channelback HTTP flow tests in `services/tickets/zendesk/web_test.go` verifying: (a) closed ticket + Zendesk `solved` / `closed` delivers message, keeps status `C`, no reopened event (AC-2), (b) closed ticket + Zendesk `open` / `pending` delivers message, sets status `O`, one reopened event (AC-3), (c) closed ticket + single mocked 503 (proving no retry), absent ticket, and empty/non-numeric `external_id` delivers message and keeps status `C` (AC-4), (d) `logrus` test hook asserts one decision log per closed-ticket channelback with `org_id`, `contact_id`, `ticket_uuid`, `external_id`, `ticketer`, `zendesk_status`, `reopened`, `reason` (`zendesk_active`, `zendesk_finished`, `status_unknown`), `request_id`, Info/Warn levels, and no message text (AC-5), (e) open ticket delivers message with zero rows in `request_logs_httplog` (AC-7), and (f) wrong secret on closed ticket returns `401 {"error": "ticketer secret mismatch"}` with zero rows in `request_logs_httplog`, no message, and ticket unchanged (depends on T008)

### Implementation for User Story 2

- [X] T010 [US2] Add a named 5 s timeout constant and a single-ticket status lookup method in `services/tickets/zendesk/service.go` that copies `RESTClient` and its `http.Client` (`Timeout` = 5 s, `httpRetries = nil`), calls `ShowManyTickets` with one numeric ID, matches the returned ticket by ID (treating absent ticket or empty status as unknown), wraps lookup errors with the HTTP status code when `trace.Response != nil`, and builds a post-call redactor from the original and current OAuth tokens (skipping empty tokens)
- [X] T011 [US2] Update `handleChannelback` in `services/tickets/zendesk/web.go` to retain the service returned by `tickets.FromTicketUUID`; when `ticket.Status != "O"`, parse `ticket.ExternalID` as a numeric Zendesk ID, call the status lookup, insert the HTTP trace via a local `models.HTTPLogger` (logging insert failure as Error without failing the request), call `tickets.Reopen` only when Zendesk returns a non-empty non-finished status (`!zendeskStatusIsClosed`), emit the structured `logrus` decision log (Info for `zendesk_active` and `zendesk_finished`, Warn with error for `status_unknown`; fields `org_id`, `contact_id`, `ticket_uuid`, `external_id`, `ticketer`, `zendesk_status`, `reopened`, `reason`, `request_id` from `middleware.GetReqID(ctx)`; no message text, URNs, or tokens), and always proceed to fetch files, send the reply, and return `200` (depends on T005, T010)

**Checkpoint**: User Stories 1 and 2 are both complete and independently verified.

---

## Phase 5: Polish & Cross-Cutting Concerns

**Purpose**: Changelog documentation and full repository verification.

- [X] T012 [P] Document the Zendesk `Fechado` recognition, channelback reopen fix, and behavior change for repeated `Closed`/`Cerrado`/`Fechado` webhooks under the patch release entry in `WENI-CHANGELOG.md`
- [X] T013 Run `gofmt -l services/tickets/zendesk` (must output nothing) and `go vet ./services/tickets/zendesk/` to verify formatting and static analysis (depends on T006, T011)
- [X] T014 Run `go test ./services/tickets/zendesk/ -p=1 -count=1` and then the full suite `go test ./... -p=1` per `specs/009-fix-zendesk-ticket-reopen/quickstart.md` (depends on T012, T013)

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: No dependencies — start immediately.
- **Foundational (Phase 2)**: None required.
- **User Story 1 (Phase 3)**: Depends on Phase 1. Must land `fechado` and the final-close guard together (T005 → T006).
- **User Story 2 (Phase 4)**: Depends on T005 (`zendeskStatusIsClosed` in `utils.go`) and runs after T006 because both US1 and US2 edit `services/tickets/zendesk/web.go` and `services/tickets/zendesk/web_test.go`.
- **Polish (Phase 5)**: Depends on all user stories completing.

### Within Each User Story

- Write tests first and confirm they fail before implementation (TDD / bug reproduction per `plan.md` Delivery Sequence).
- `utils.go` (T005) before `web.go` (T006, T011).
- `service.go` (T010) before `web.go` channelback gate (T011).

### Parallel Opportunities

- In **US1**: T002 (`status_test.go`) and T003 (`testdata/`) can run in parallel.
- In **US2**: T007 (`service_test.go`) and T008 (`testdata/`) can run in parallel.
- In **Polish**: T012 (`WENI-CHANGELOG.md`) can run in parallel with T013 (`gofmt`/`go vet`) once code changes finish.

---

## Parallel Example: User Story 2

```bash
# Launch independent test files for User Story 2 together:
Task: "T007 [P] [US2] Create services/tickets/zendesk/service_test.go..."
Task: "T008 [P] [US2] Add channelback and show_many.json mock response fixtures in services/tickets/zendesk/testdata/"
```

---

## Implementation Strategy

### MVP First (User Story 1 Only)

1. Complete Phase 1: Baseline test run (T001).
2. Complete Phase 3: User Story 1 (T002–T006) — `Fechado` closes open tickets and final-close webhooks never duplicate CSAT flows.
3. **STOP and VALIDATE**: `go test ./services/tickets/zendesk/ -p=1 -count=1`.

### Full Feature Delivery

1. Complete Phase 4: User Story 2 (T007–T011) — channelback status lookup, reopen gate, decision logs, and token redaction.
2. Complete Phase 5: Changelog entry and full test suite validation (T012–T014).

---

## Notes

- `[P]` tasks touch different files with no dependencies on incomplete tasks.
- `[US1]` and `[US2]` map tasks to the acceptance criteria in `spec.md` (US1: AC-1, AC-6; US2: AC-2, AC-3, AC-4, AC-5, AC-7).
- `core/models` and `services/tickets/utils.go` must not be modified (Constitution Principle XVII).
- Keep commits atomic and Conventional Commits compliant (`fix:`, `test:`, `docs:`), per Constitution Principle XX.
