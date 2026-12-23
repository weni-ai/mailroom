# Implementation Plan: Fix Zendesk ticket reopen after close

**Branch**: `009-fix-zendesk-ticket-reopen` | **Date**: 2026-12-23 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `/specs/009-fix-zendesk-ticket-reopen/spec.md`

## Summary

A Zendesk channelback reopens any closed Mailroom ticket, and the `Fechado` status webhook is ignored, so finished tickets stay open and the contact never returns to the bot. The fix asks Zendesk for the ticket status before a channelback reopen, always delivers the message, logs each decision, recognizes `fechado`, and ignores a final-close webhook for a ticket that is already closed. All changes stay inside `services/tickets/zendesk`.

## Technical Context

**Language/Version**: Go 1.27 (`go.mod`; CI uses 1.27.4)

**Primary Dependencies**: `go-chi/chi`, `logrus`, `pkg/errors`, and the `weni-ai` forks of `gocommon` (`httpx`) and `goflow`. No new dependency.

**Storage**: PostgreSQL (`tickets_ticket`, `tickets_ticketevent`, `request_logs_httplog`) and Redis (contact task queue). No schema change.

**Testing**: `go test`, `testsuite`, `web.RunWebTests`, `httpx` mocks and the `logrus` test hook

**Target Platform**: Linux server

**Project Type**: Web service and background worker

**Performance Goals**: 5 channelbacks per second to closed tickets, per ticketer, for one minute (spec assumption)

**Constraints**: 5 s per lookup request, no retry, at most three requests (15 s) when the token is refreshed; server `WriteTimeout` is 30 s

**Scale/Scope**: Three production files, their tests, and one changelog entry

No item is left as NEEDS CLARIFICATION. Decisions are in [research.md](./research.md).

## Constitution Check

*GATE: passed before Phase 0 and again after Phase 1.*

| Principle | Result | Evidence |
|-----------|--------|----------|
| I, XX. Review and commits | Pass | One small pull request with atomic Conventional Commits. |
| II. Security and Secrets | Pass | The lookup log redacts the original and the refreshed token (research R3). |
| III. Never Trust the Client | Pass, with recorded exception | Secrets are checked before any lookup or write. The existing `!=` comparison and missing replay check are tracked below. |
| IV. Scoped Authorization | Pass | No new route. The Zendesk ID and subdomain come from stored data. |
| V, VI. Observability | Pass | One structured log per decision, with opaque identifiers only. |
| VII, IX. Contracts and data | Pass | Payloads and schema unchanged. See [contracts](./contracts/zendesk-callbacks.md). |
| VIII. Fail Predictably | Pass | Explicit timeout; a lookup failure never blocks the reply. |
| X. Bounded Retry | Pass | Applies to data propagation. The lookup is a read and is not retried. |
| XI. Peak Load | Pass | At most one lookup per channelback to a closed ticket; no in-process state. |
| XII, XIII. Tests | Pass | Tests enter through the HTTP routes; only Zendesk is stubbed. |
| XIV, XV, XVI. Clarity and proportion | Pass | Named timeout constant, one list of final statuses, no flag or new configuration. |
| XVII. Contained Changes | Pass | `core/models` and `services/tickets/utils.go` are not touched. |
| XVIII. Traceability | Pass | The spec opens with `Origin Without Product Spec`. XIX does not apply. |
| XXI. Changelog | Pass | Entry in `WENI-CHANGELOG.md` under the patch release that ships it. |

## Project Structure

### Documentation (this feature)

```text
specs/009-fix-zendesk-ticket-reopen/
├── spec.md
├── plan.md
├── research.md
├── data-model.md
├── quickstart.md
├── contracts/
│   └── zendesk-callbacks.md
├── checklists/
│   └── requirements.md
└── tasks.md             # created by /speckit-tasks
```

### Source Code (repository root)

```text
services/tickets/zendesk/
├── utils.go             # fechado, zendeskStatusIsFinal
├── service.go           # status lookup for one ticket
├── web.go               # channelback gate, decision log, final-close guard
├── status_test.go       # status terms
├── service_test.go      # lookup timeout and token redaction
├── web_test.go          # HTTP flow tests
└── testdata/            # new channelback and webhook cases
WENI-CHANGELOG.md
```

**Structure Decision**: Extend the existing Zendesk package. `service_test.go` is added to the files named in the spec because the `httpx` mocks bypass the HTTP client, so the timeout needs its own test (research R2).

## Complexity Tracking

| Violation | Why Needed | Simpler Alternative Rejected Because |
|-----------|------------|-------------------------------------|
| III: the channelback secret comparison is not constant-time and has no replay check | Both predate this fix and affect every Zendesk route | Changing them here would widen a bug fix (XVII). They belong to a separate change. |

## Inherited Context

- Product Spec: none
- Engineering Spec: [spec.md](./spec.md)

## Delivery Sequence

1. **Failing tests for the two reported bugs** (`Fechado` on an open ticket; channelback on a solved ticket): prove the defects before the fix.
2. **Final-close guard, together with `fechado`**: `fechado` must never ship without the guard, or the final close would run the CSAT flow again.
3. **Status lookup in `service.go`**, with its timeout and redaction tests: the handler depends on it.
4. **Channelback gate and decision log in `web.go`**, with the remaining flow tests.
5. **`WENI-CHANGELOG.md`** and the full suite.

Steps 2 and 4 both edit `web.go` and `web_test.go`, so they run in sequence.

**Cross-repository coordination**: none

## Peak Load Plan

- Declared peak: 5 channelbacks per second to closed tickets, per ticketer, over one minute. This is an assumption, not a measurement.
- How this plan sustains it: one lookup per request and none for open tickets. If every lookup used its full 5 s, about 25 requests would be waiting at once, or 75 in the 15 s token-refresh case. No database transaction is held while waiting.
- How it is verified: flow tests assert the number of lookups. After the deploy, compare decision-log volume and `request_time` in `request_logs_httplog` with the assumption. No load test is planned at this volume.

## Observability Plan

- Structured logs added: one entry per channelback to a closed ticket, and one per skipped final close, both in `web.go`. Fields are listed in the spec.
- Correlation identifier: `middleware.RequestID` creates it and the handler reads it with `middleware.GetReqID(ctx)`.
- Error reports: a failed lookup is a Warn, so it does not reach Sentry. A failed HTTP log insert is an Error with the same opaque fields.
- Signals watched after rollout: `reason=zendesk_finished` with `reopened=false` appears for the affected org, and `status_unknown` stays rare. A steady stream of `status_unknown` means the lookup is failing and tickets are not being reopened.

## Rollout and Rollback Plan

- Rollout: one direct Mailroom deploy, no flag. Then follow the spec's steps for the tickets already open; that run can send late CSAT surveys, so the org decides first.
- Backward compatibility window: old and new instances can run together. Until the deploy ends, an old instance may still reopen a finished ticket.
- Rollback: redeploy the previous version. No persisted format changes.
- Migration reversibility: not applicable, no migration.

## Risks

- **Slow attachments**: `tickets.FetchFile` has no timeout and can wait 15 s between retries. Together with a 15 s lookup, a request could pass the 30 s `WriteTimeout`, and Zendesk could then resend the reply. This needs an expired token, a slow Zendesk and failing files at once. `FetchFile` is shared, so it is not changed here.
- **Concurrent events**: an `open` webhook that arrives during the lookup can add a second reopened event. The ticket still ends open, and reopening does not start a flow.
