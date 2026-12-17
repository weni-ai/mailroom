# Implementation Plan: Expansion conversation tracking — opt-out signal and inbound pass-through (Mailroom slice)

**Branch**: `007-expansion-conversation-tracking` | **Date**: 2026-12-16 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/007-expansion-conversation-tracking/spec.md`

**Artifacts**: [research.md](research.md) · [data-model.md](data-model.md) · [contracts/router-messages-metadata.md](contracts/router-messages-metadata.md) · [contracts/configuration.md](contracts/configuration.md) · [contracts/observability.md](contracts/observability.md) · [quickstart.md](quickstart.md)

## Summary

On the brain route (`handleBrainRouting`), Mailroom recognizes a request to leave: the normalized message text, or the normalized WhatsApp button payload, equals one phrase from `MAILROOM_EXPANSION_OPT_OUT_PHRASES`. For such a message, Mailroom appends `"opt_out"` to `metadata.expansion_signals` in the body it sends to `nexus-ai` `POST /messages`, in both `metadata` and `msg_event.metadata`. Every other `expansion_signals` token from `courier` (`ctwa`, `conversation_starter`, future tokens) passes through unchanged.

The work is three pure functions in a new file, a few lines in `handleBrainRouting`, one `runtime.Config` field, one Prometheus counter, flow and unit tests, and a changelog entry. The feature adds no I/O, persists nothing and never fails or delays a message.

Planning confirmed the spec against the code and dependencies and corrected five facts in it (see Spec adjustments applied): router retry behavior, the requeue return value, the metric hook, the emoji trim set and the empty-phrase guard.

## Technical Context

**Language/Version**: Go 1.27 (`go.mod`; CI `go-version: 1.27.4`). The constitution's "1.23.5" is stale since `1ca15049`.

**Primary Dependencies**: standard library (`encoding/json`, `strings`, `unicode`), `github.com/nyaruka/gocommon/jsonx` (weni-ai fork v1.18.0), `github.com/prometheus/client_golang` (`promauto`, and `testutil` in tests), `sirupsen/logrus`, `pkg/errors`, `stretchr/testify`. No new module. `golang.org/x/text` stays indirect.

**Storage**: N/A. No table, column, Redis key or queue change. `msgs_msg.metadata` is not rewritten.

**Testing**: `go test ./... -p=1` with `testsuite` (PostgreSQL `mailroom_test`, Redis, RabbitMQ). The router is stubbed with `httptest.NewServer` through `rt.Config.RouterBaseURL`.

**Target Platform**: Linux containers, Mailroom `handler` workers.

**Project Type**: Backend service (queue worker with an internal HTTP API). Single Go module.

**Performance Goals**: ≤ 5 ms p99 added synchronous overhead per routed message (architecture budget). Expected: microseconds (research R9).

**Constraints**:

- Never block, fail or requeue a message because of this feature (FR-055, BD-003).
- No message text, payload, metadata or URN in logs or error reports (Principles V and VI).
- Values of other `metadata` keys keep their JSON text (research R5).
- Routing rules unchanged (BD-003, FR-073).

**Scale/Scope**: Every brain-routed inbound message at the declared 3× peak window (architecture: ~250 `conversation.contact_started`/s sustained over 1 h). About 250 changed lines including tests, well below the 2,000-line PR limit.

All Technical Context items are resolved. No NEEDS CLARIFICATION remains.

## Constitution Check

*GATE: passed before Phase 0 research. Re-checked after Phase 1 design: still passing.*

Constitution: `.specify/memory/constitution.md` v2.0.0.

| Principle | How the plan complies | Status |
|-----------|-----------------------|--------|
| I. Version Control and Review | One PR to `weni-ai/mailroom` `main`, about 250 lines, reviewed, green `ci.yml`. | ✅ |
| II. Security and Secrets | No secret. The phrase list is not secret. No new dependency. | ✅ |
| III. Never Trust the Client | Text and metadata come from the queue and are untrusted. Matching is exact string equality only. Metadata is decoded into bounded types (`struct`, `map[string]json.RawMessage`, `[]string`). Malformed shapes return an error, never a panic. The only value written is the constant `"opt_out"`. Unit and flow tests cover malformed shapes. | ✅ |
| IV. Explicit, Scoped Authorization | No endpoint added or changed. The tag affects only the sender's own message, inside the org already resolved by `handleMsgEvent`. | ✅ |
| V. Observability | Prometheus counter through `runtime/metrics`, the hook the dashboards read (research R7). A merge failure is a structured warning with opaque IDs and is handled explicitly (original metadata forwarded), not swallowed. Text, payload and metadata are never logged. | ✅ |
| VI. Diagnosable Errors | The warning carries `org_id`, `msg_uuid`, `channel_uuid` and a shape-only `error`. It is not an error level, so it does not reach Sentry. | ✅ |
| VII. Versioned Contracts | Additive optional token (minor) and a new `MAILROOM_*` key (minor). Old and new instances and consumers coexist ([contracts/](contracts/)). Recorded in `WENI-CHANGELOG.md`. | ✅ |
| VIII. Fail Gracefully | Pure in-memory functions, no external call. Merge failure falls back to the original metadata. Router timeout and requeue behavior unchanged. | ✅ |
| IX. Backward-Compatible Data Evolution | No schema or fixture change. | ✅ |
| X. Bounded Retry Over REST | No new retry. Existing task requeue (≤ 3 attempts) stays. The deterministic merge makes every attempt send the same body (research R6). | ✅ |
| XI. Scalability and Peak Load | Peak declared in the spec. Stateless, no cache, no I/O. Cost verified by a benchmark (Peak Load Plan). | ✅ |
| XII. Tests Exercise Flows | Queued-task flow tests for match (typed, button, with existing signals), pass-through (three tokens), no match, no metadata, malformed metadata, full signals, disabled config and router 5xx, plus the existing not-routed tests ([quickstart.md](quickstart.md)). No refusal path applies: no authorization boundary is touched. | ✅ |
| XIII. Verification Integrity | Only `nexus-ai` is stubbed. Assertions are on the captured body, DB rows, the Redis contact queue and the counter, so they fail if the token is missing, duplicated, in the wrong field, or if other keys change. | ✅ |
| XIV. Code Clarity and Language | English. Why-comments only on the `json.RawMessage` map (number preservation), the trim set (emoji modifiers) and the missing diacritic folding. | ✅ |
| XV. Explicit Over Clever | `expansionSignalOptOut` and `maxExpansionSignals` named constants. Phrases in `runtime.Config`. The routed copy of the event is explicit (`routed := *event`). | ✅ |
| XVI. Proportional Design | One global list, no per-org setting, no cache, one metric hook, no new dependency. The default list exists only in `NewDefaultConfig`. | ✅ |
| XVII. Contained Changes | `core/tasks/handler` (new file plus a few lines in `handleBrainRouting`), `runtime/config.go`, `runtime/metrics/metrics.go`, tests, changelog. No upstream-inherited function is refactored. The pre-existing error log that dumps the raw event (research R6) is left for a separate change. | ✅ |
| XVIII. Specification Traceability | Inheritance section in the mandated format, pinned by commit. **Departure** (recorded in the spec): the Product Spec has no tag yet. The remedy is to re-pin to the tag, and the architecture doc to `arch-v1`, before the implementation PR merges. This is a merge gate (Delivery Sequence step 6). | ⚠️ justified |
| XIX. No Silent Divergence | Nothing inherited is contradicted. AD-006 allows detection in Mailroom. The spec adjustments below change the "how", not the inherited "what". | ✅ |
| XX. Commit Messages | Conventional and atomic, for example `feat: add expansion opt-out phrases config`, `feat: tag opt-out requests for nexus`, `test: guard expansion_signals pass-through`, `docs: add 1.109.0 changelog entry`. | ✅ |
| XXI. Changelog Maintenance | `WENI-CHANGELOG.md` entry under `1.109.0` (minor: new contract token and configuration key). | ✅ |

**Gates**: no unjustified MUST violation. The XVIII departure is justified in the spec and turned into a merge gate.

## Project Structure

### Documentation (this feature)

```text
specs/007-expansion-conversation-tracking/
├── spec.md
├── plan.md                              # this file
├── research.md                          # Phase 0
├── data-model.md                        # Phase 1
├── quickstart.md                        # Phase 1
├── contracts/
│   ├── router-messages-metadata.md      # POST /messages metadata delta
│   ├── configuration.md                 # MAILROOM_EXPANSION_OPT_OUT_PHRASES
│   └── observability.md                 # metric and log names
├── checklists/
│   └── requirements.md
└── tasks.md                             # NOT created here (/speckit-tasks)
```

### Source Code (files affected)

```text
core/tasks/handler/
├── expansion_signals.go         # NEW: expansionSignalOptOut, maxExpansionSignals,
│                                #      normalizeOptOutText, isOptOutRequest, withExpansionSignal
├── expansion_signals_test.go    # NEW: U1–U3 table tests, B1 benchmark
├── worker.go                    # MODIFIED: handleBrainRouting tags a copy of the event before requestToRouter
└── handler_test.go              # MODIFIED: TestBrainOnOptOutAddsExpansionSignal (F1–F7),
                                 #           TestBrainOnForwardsExpansionSignalsToRouter (P1–P5)

runtime/
├── config.go                    # MODIFIED: ExpansionOptOutPhrases field, help tag, default in NewDefaultConfig
└── metrics/metrics.go           # MODIFIED: mr_expansion_opt_out_tagged_total counter, IncExpansionOptOutTagged

WENI-CHANGELOG.md                # MODIFIED: 1.109.0 entry
```

**Structure Decision**: The detection and merge functions live in `core/tasks/handler`, next to their only caller, as package-private functions. A separate package would be an abstraction with a single use (Principle XVI). The metric follows the existing `runtime/metrics` helpers (`orgId` label with `global` and the monitored-orgs gating).

## Detailed Design

### `handleBrainRouting` change

After `consumeHandoverContext` and before `requestToRouter`:

1. `routed := event`.
2. If `isOptOutRequest(event.Text, event.Metadata, rt.Config.ExpansionOptOutPhrases)`:
   - `merged, err := withExpansionSignal(event.Metadata, expansionSignalOptOut)`;
   - on error: `logrus.WithFields(org_id, msg_uuid, channel_uuid).WithError(err).Warn("unable to add opt_out expansion signal")` and keep `routed = event`;
   - on success: `tagged := *event; tagged.Metadata = merged; routed = &tagged`, then `metrics.IncExpansionOptOutTagged(event.OrgID)`.
3. `requestToRouter(routed, ...)`. `requestToRouter` is unchanged: it already puts `event.Metadata` in `metadata` and copies the event into `msg_event`.

Detection reads `event.Text`, not `routerText`, which may carry handover context (research R1). The original `event` is never mutated, so `UpdateMessage`, group recalculation and any later use see `courier`'s data.

The metric is incremented after a successful merge and before the router call. A router failure therefore still counts the tag, and a requeued attempt counts it again. The counter measures tagging decisions, not deliveries. Deduplication of conversations happens downstream by `conversation_uuid` (spec, Failure Handling).

### Functions (`expansion_signals.go`)

Contracts and rules are in [data-model.md](data-model.md) E3 and E4. Implementation notes:

- `normalizeOptOutText`: `strings.TrimFunc` with the trim predicate from research R2, then `strings.Fields` and join.
- `isOptOutRequest`: normalize the text once. Split the phrases on `,`, normalize each and skip empty ones. Return early on a text match. Decode `metadata` for `button.payload` only when needed (research R4).
- `withExpansionSignal`: `map[string]json.RawMessage`, `[]string`, `jsonx.Marshal` (research R5). Errors are wrapped with `github.com/pkg/errors` and carry shape-only messages.

## Inherited Context

- Product Spec: Medição de conversas de expansão (origem e contadores diários) — https://github.com/vtex/vtex-cx-experience-specs/blob/0879e837d305ea8837920eb38efc6a53f48eb07b/specs/013-expansion-conversation-tracking/spec.md
- Pinned version: `0879e837d305ea8837920eb38efc6a53f48eb07b` (no tag yet, see Constitution Check XVIII)
- Architecture doc: https://github.com/vtex/vtex-cx-experience-specs/blob/5ea06319ff594a6285e4a18f32957488be66be6c/specs/013-expansion-conversation-tracking/architecture.md — commit `5ea06319ff594a6285e4a18f32957488be66be6c` (`arch-v1`, Draft, [PR #54](https://github.com/vtex/vtex-cx-experience-specs/pull/54))
- Engineering Spec: `specs/007-expansion-conversation-tracking/spec.md`

## Delivery Sequence

1. **`runtime/config.go`**: `ExpansionOptOutPhrases` with its help tag and launch default. It comes first because the functions and tests read it.
2. **`expansion_signals.go` and its unit tests (U1–U3, B1)**: pure functions, test-first. They pin normalization and merge before any wiring.
3. **`runtime/metrics/metrics.go`**: counter and helper. It must exist before the wiring calls it.
4. **`handleBrainRouting` wiring and flow tests (F1–F7, P1–P5)**: the observable behavior, proven through the queued task. Existing router and not-routed tests must stay green.
5. **`WENI-CHANGELOG.md` `1.109.0`**: describes the `opt_out` token, the pass-through guarantee and `MAILROOM_EXPANSION_OPT_OUT_PHRASES`.
6. **Merge gate**: update `Pinned version` (Product Spec tag) and the architecture doc reference (`arch-v1` tag) in `spec.md` and in this plan, then merge. Record the benchmark result in the PR description.

**Cross-repository coordination**:

- Nothing has to ship before Mailroom. Tagging before `nexus-ai` forwards the field is harmless, because unknown `metadata` keys are accepted (research R10) and nothing is counted before Phase 4.
- `nexus-ai` (Aldemylla Meireles): must accept `"opt_out"` and tolerate the absence of `expansion_signals`. It ships in the same architecture Phase 2.
- `courier` (Paulo Bernardo): its engineering spec must drop `opt_out` from its scope. Notify before its implementation starts.
- Architecture approval table: the Mailroom row (Lucas Linhares) changes from conditional to "PR expected".
- Experience PM (Matheus Soares): confirm the phrase list before the SC-004 run (Phase 3). This is not a blocker for implementation.

## Peak Load Plan

- **Declared peak**: all brain-routed inbound messages at the architecture's 3× window (~250 `conversation.contact_started`/s sustained over 1 h, ~8.5 M conversations/day in 2029). Every routed message runs the check.
- **How this plan sustains it**: no I/O, no lock, no cache and no shared state. Each message costs one O(n) normalization, about 15 short phrase comparisons and, at most, two small in-memory JSON decodes and one encode. Workers stay stateless and scale horizontally as today.
- **How it is verified**:
  - `BenchmarkIsOptOutRequest` (B1), run once on the PR branch, with the result in the PR. The expected order is microseconds against the 5 ms p99 budget.
  - Code review checks that no I/O was added.
  - After deploy, `mr_contact_event_elapsed{event_type="msg_event"}` p99 shows no step change.

## Observability Plan

- **Structured logs added**: one `warning`, `unable to add opt_out expansion signal`, in `handleBrainRouting`, with `org_id`, `msg_uuid`, `channel_uuid` and `error` ([contracts/observability.md](contracts/observability.md)). No log on success.
- **Correlation identifier**: `msg_uuid` and `msg_external_id` already travel in `msg_event` to `nexus-ai`, which derives `correlation_id` for `conversation.contact_started` downstream. The warning carries `msg_uuid`.
- **Error reports**: none added. The warning does not reach Sentry, and the merge never produces an error-level event.
- **Signals watched after rollout**:
  - `mr_expansion_opt_out_tagged_total{orgId="global"}` rate: non-zero after the first test messages, then a small fraction of routed messages;
  - the count of `unable to add opt_out expansion signal` warnings, which should be near zero;
  - `mr_contact_event_elapsed` p99, which should not change.

## Rollout and Rollback Plan

- **Rollout**: direct deploy in architecture Phase 2. The default phrase list is active on deploy. Set `MAILROOM_EXPANSION_OPT_OUT_PHRASES` in `kubernetes-manifests` only if the PM's confirmed list differs from the default.
- **Backward compatibility window**: during a rolling deploy, old instances send no `opt_out` and new ones do. `nexus-ai` tolerates both. Old `nexus-ai` ignores the key.
- **Rollback**: either set `MAILROOM_EXPANSION_OPT_OUT_PHRASES=""` and restart (kill switch, no code change), or revert the Mailroom release. Both are safe because nothing is persisted and every consumer tolerates the absence of the token. Days already final at `D+2 00:00 BRT` keep their numbers (NFR-005).
- **Migration reversibility**: no migration.

## Risks

| Risk | Likelihood | Impact | Mitigation |
|------|------------|--------|------------|
| A phrase in the list is a common reply in a non-opt-out sense, which causes false `opt_out` and undercounts proactive conversations | medium | medium | Exact whole-message match; `cancelar` excluded; PM confirms the list before Phase 3; the list changes by configuration |
| Decomposed (NFD) accented input does not match | low | low | Unaccented spellings in the list; a miss leaves the other signals in place (research R2) |
| A stray comma in the configured list | low | high without a guard | Empty normalized phrases ignored, unit-tested (research R3) |
| `nexus-ai` ships later than Mailroom | medium | none | Unknown keys accepted; nothing counted before Phase 4 |
| Pre-existing: the requeue error log dumps the raw contact event (text, metadata) to Sentry | certain on router failures | medium (privacy) | Out of scope (XVII). Open a separate fix that logs only `msg_uuid`, `org_id`, `contact_id`, `error_count`. |

## Complexity Tracking

No Constitution Check violation needs justification. The XVIII departure is justified in the spec and handled as the Delivery Sequence step 6 merge gate.

## Spec adjustments applied

These change the spec's "how" to match the code and dependencies. None touches an inherited "what", so XIX does not apply.

1. **Router retries** (Current State, Failure Handling): the router `POST` is not retried at the HTTP level unless the router sends `Retry-After`. gocommon otherwise retries only idempotent requests, so in practice retries come from the task requeue (research R6).
2. **Router 5xx flow test** (Test Strategy): `HandleEvent` returns `nil` after requeueing the event with `ErrorCount` 1, and the message stays pending. It does not return the wrapped error (research R6).
3. **Metric hook** (Components, Flow step 6, Observability, Constitution V): Prometheus counter `mr_expansion_opt_out_tagged_total` in `runtime/metrics`, replacing `librato.Gauge`, which no Weni deployment configures (research R7).
4. **Trim set** (Normalization): format characters and variation selectors are also trimmed, so emoji such as `❤️` with U+FE0F are removed (research R2).
5. **Empty phrases and empty text** (Flow step 3, Normalization, unit coverage): empty normalized phrases are ignored, and empty normalized text never matches (research R3).
6. **Merge precision** (Flow step 4): a non-string-array `expansion_signals` is replaced; values keep their JSON text while key order and whitespace may change; encoding uses `jsonx.Marshal` (research R5).
7. **Comma-separated config precedent** (Current State): `S3SignedBuckets` and `DisallowedNetworks` already are list-valued strings (research R8).

## Divergence Gate

- Divergences found while planning: none.
- Tasks blocked by an open amendment: none. The XVIII re-pin is a merge gate, not an amendment.

## Done (Phase 1)

- [x] Research with decisions and alternatives ([research.md](research.md))
- [x] Data model and merge rules ([data-model.md](data-model.md))
- [x] Contracts: router metadata, configuration key, observability names ([contracts/](contracts/))
- [x] Validation guide ([quickstart.md](quickstart.md))
- [x] Spec adjusted to match the code (list above)
- [ ] `tasks.md` (next command: `/speckit-tasks`)
