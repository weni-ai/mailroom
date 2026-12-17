---

description: "Task list for expansion conversation tracking — opt-out signal and inbound pass-through (Mailroom slice)"
---

# Tasks: Expansion conversation tracking — opt-out signal and inbound pass-through (Mailroom slice)

**Input**: Design documents from `specs/007-expansion-conversation-tracking/`

**Prerequisites**: [plan.md](plan.md), [spec.md](spec.md), [research.md](research.md), [data-model.md](data-model.md), [contracts/](contracts/), [quickstart.md](quickstart.md)

**Tests**: Included. The spec's Test Strategy and constitution Principle XII require flow tests through the queued task, plus unit tests for the pure functions. Write the tests first and see them fail before implementing.

**Organization**: The engineering spec has no prioritized user stories, so the stories come from its scope:

- **US1 (P1, MVP)**: a request to leave, typed or sent by button, on a message routed to Nexus reaches `nexus-ai` with `"opt_out"` in `metadata.expansion_signals`, and the message is never blocked (AD-006, FR-013, FR-055).
- **US2 (P2)**: `expansion_signals` tokens from `courier` (`ctwa`, `conversation_starter`, future tokens) reach `nexus-ai` unchanged, and non-matching messages are not altered (AD-009, FR-065, FR-009, FR-003).

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependency on an incomplete task)
- **[Story]**: The user story the task belongs to (US1, US2)
- Paths are relative to the repository root (single Go module)

---

## Phase 1: Setup

**Purpose**: Branch and a green baseline before any change

- [X] T001 Create branch `007-expansion-conversation-tracking` from an up-to-date `main` (`git switch -c 007-expansion-conversation-tracking`) and commit the `specs/007-expansion-conversation-tracking/` documents as `docs: add expansion opt-out spec and plan`
- [X] T002 Record the baseline: restore `mailroom_test` from `mailroom_test.dump` and run `go test ./core/tasks/handler/ ./runtime/... -p=1`; it must pass before any change, so later failures belong to this feature

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: The configuration field that detection reads, and the flow-test fixture both stories use

**⚠️ CRITICAL**: No user story work can begin until this phase is complete

- [X] T003 Add `ExpansionOptOutPhrases string` to `runtime.Config` in `runtime/config.go`, next to `RouterBaseURL`/`RouterAuthToken`, with the help tag `help:"comma separated list of phrases that mark an inbound message routed to Nexus as a request to leave (opt_out expansion signal); empty disables detection"`, and set the default in `NewDefaultConfig` to exactly `sair,parar,pare,stop,parar promoções,parar promocoes,não quero receber,nao quero receber,descadastrar,detener promociones,no quiero recibir,baja,stop promotions,unsubscribe` (no `cancelar`). This default is the only copy of the list in code ([contracts/configuration.md](contracts/configuration.md), data-model E1). Commit `feat: add expansion opt-out phrases config`
- [X] T004 Add an unexported flow-test fixture in `core/tasks/handler/handler_test.go`, modelled on the setup in `TestBrainOnWithoutDisableAIResponseRoutesToRouter` without changing that test (Principle XVII). It should create `internal_project` for `testdata.Org1`, set `brain_on = TRUE`, insert a `TW` channel, a contact, a URN and an incoming pending message with given text, and start an `httptest` router that captures every request body and answers a configurable status (default 200). It sets `rt.Config.RouterBaseURL` and `RouterAuthToken`. Also add a helper that queues a `MsgEventType` task built from a `handler.MsgEvent` with given `Text` and `Metadata`, pops it with `queue.PopNextTask(rc, queue.HandlerQueue)` and calls `handler.HandleEvent`, plus a helper that reads `mr_expansion_opt_out_tagged_total{orgId="global"}` from `prometheus.DefaultGatherer` (0 when absent) so tests assert deltas without exporting package internals

**Checkpoint**: Config field and fixture ready. US1 and US2 can now proceed.

---

## Phase 3: User Story 1 — Request to leave tagged for Nexus (Priority: P1) 🎯 MVP

**Goal**: On the brain route, a message whose normalized text or WhatsApp button payload exactly equals a configured phrase is forwarded to `nexus-ai` with `"opt_out"` appended to `expansion_signals` in both `metadata` and `msg_event.metadata`. A merge failure never blocks the message.

**Independent Test**: `go test ./core/tasks/handler/ -p=1 -run 'OptOut|NormalizeOptOut|WithExpansionSignal'` passes. A queued `"Sair!"` on a BrainOn org reaches the `httptest` router with `metadata == {"expansion_signals":["opt_out"]}`, the message ends `status = 'H'`, and the counter rises by 1 ([quickstart.md](quickstart.md) F1–F7, U1–U3).

### Tests for User Story 1 (write first, must fail) ⚠️

- [X] T005 [P] [US1] Write table test `TestNormalizeOptOutText` in `core/tasks/handler/expansion_signals_test.go` (quickstart U1): `"Sair!"`→`"sair"`; `" STOP "`→`"stop"`; `"parar 🛑"`, `"parar ❤️"` (❤ + U+FE0F), `"stop 👍🏻"` and `"\u200bsair\u200d"`→ the bare word; `"Não  Quero Receber."`→`"não quero receber"`; no-break space (U+00A0) trimmed; `"promoções"` stays distinct from `"promocoes"`; `"stop 2"` stays `"stop 2"`; `""`, `"👍"` and `"!!!"`→`""`
- [X] T006 [US1] Write table test `TestIsOptOutRequest` in `core/tasks/handler/expansion_signals_test.go` (quickstart U2), using the default list from `runtime.NewDefaultConfig().ExpansionOptOutPhrases`. Match cases: exact text, and button payload `{"button":{"payload":"Parar promoções","text":"Não quero mais"}}` with non-matching text. Non-match cases: `"quero sair do grupo"` (no substring match), `"não consigo parar de comprar"`, `"cancelar"`, phrases `""` (detection disabled), phrases `"sair,,parar,"` with text `"👍"` and with text `""` (blank items ignored, empty text never matches). Configured `" Stop! , SAIR "` matches `"stop"`. `{"button":{"payload":123}}`, metadata `[1,2]` and metadata `null` with non-matching text return false without panic
- [X] T007 [US1] Write table test `TestWithExpansionSignal` in `core/tasks/handler/expansion_signals_test.go` (quickstart U3, data-model E4). Compare the result decoded into `map[string]json.RawMessage` so value text is asserted per key. Cases:
  - `nil`, `""` and `null` give `{"expansion_signals":["opt_out"]}`;
  - `{}` gains the key;
  - `{"order_id":12345678901234567890,"note":"<a&b>"}` keeps `order_id` raw `12345678901234567890` and `note` raw `"<a&b>"` (no `\u003c`);
  - `{"expansion_signals":["ctwa"]}` gives `["ctwa","opt_out"]`;
  - `{"expansion_signals":["opt_out"]}` returns the input bytes unchanged (`assert.Equal` on bytes);
  - `expansion_signals` of `null`, `{"a":1}` and `["ctwa",1]` gives `["opt_out"]`;
  - 16 distinct tokens without `opt_out` gives an error;
  - `[1,2]`, `"str"` and `{bad` give an error
- [X] T008 [US1] Write `BenchmarkIsOptOutRequest` in `core/tasks/handler/expansion_signals_test.go` (quickstart B1) with sub-benchmarks `match` (`"Sair!"`), `no_match_1kb` (1 KB non-matching text, metadata `{"foo":"bar"}`) and `button_payload`, all using the default list
- [X] T009 [P] [US1] Write `TestBrainOnOptOutAddsExpansionSignal` in `core/tasks/handler/handler_test.go` with subtests using the T004 fixture (quickstart F1–F7). In every case, assert that the captured `metadata` equals `msg_event.metadata` (`assert.JSONEq`) and read the counter delta.
  - `typed phrase`: text `"Sair!"`, no metadata. Router metadata `{"expansion_signals":["opt_out"]}`, `msgs_msg.status = 'H'`, `msgs_msg.metadata` unchanged, counter +1.
  - `button payload`: text `"Não quero mais"`, metadata `{"button":{"payload":"Parar promoções","text":"Não quero mais"}}`. `button` intact plus `"expansion_signals":["opt_out"]`.
  - `existing signals`: text `"stop"`, metadata `{"expansion_signals":["ctwa"],"order_id":12345678901234567890}`. `["ctwa","opt_out"]`, and `order_id` raw literal unchanged.
  - `malformed metadata`: text `"sair"`, metadata `[1,2]`. `HandleEvent` returns nil, status `'H'`, router metadata `[1,2]`, counter +0.
  - `signals full`: text `"sair"`, 16 distinct tokens. Routed unchanged, status `'H'`, counter +0.
  - `detection disabled`: `rt.Config.ExpansionOptOutPhrases = ""`, text `"sair"`. Router metadata `null`, counter +0.
  - `router 5xx`: router answers 500, text `"sair"`. `HandleEvent` returns nil, the captured body carries `opt_out`, `msgs_msg.status = 'P'`, and `LRANGE c:<org>:<contact> 0 -1` holds one task with `error_count` 1 (research R6). Do not expect `HandleEvent` to return the error.

### Implementation for User Story 1

- [X] T010 [US1] Create `core/tasks/handler/expansion_signals.go` with the constants `expansionSignalOptOut = "opt_out"` and `maxExpansionSignals = 16` (the `nexus-ai` contract limit on `expansion_signals` length), and `normalizeOptOutText(s string) string`. It does `strings.ToLower`, then `strings.TrimFunc` removing runes where `unicode.IsSpace`, `unicode.IsPunct`, `unicode.IsSymbol`, `unicode.Is(unicode.Cf, r)` or `unicode.Is(unicode.Variation_Selector, r)`, then `strings.Join(strings.Fields(s), " ")`. No diacritic folding, standard library only. Add a why-comment on the trim set (U+FE0F and ZWJ are neither punctuation nor symbol; combining marks are kept so decomposed accents are not cut) and on the missing folding (avoids promoting `golang.org/x/text`). T005 must pass
- [X] T011 [US1] Implement `isOptOutRequest(text string, metadata json.RawMessage, phrases string) bool` in `core/tasks/handler/expansion_signals.go` (data-model E3). Normalize `text` once. Split `phrases` on `,`, normalize each and skip items that normalize to `""`. Return false when the normalized text is `""` and there is no payload to check. Compare the text first. Only if it did not match and `len(metadata) > 0`, decode into ``struct{ Button struct{ Payload string `json:"payload"` } `json:"button"` }``, ignore decode errors without logging, and compare the normalized non-empty payload. Equality only, never substring. T006 must pass
- [X] T012 [US1] Implement `withExpansionSignal(metadata json.RawMessage, signal string) (json.RawMessage, error)` in `core/tasks/handler/expansion_signals.go` (data-model E4, research R5):
  - `len == 0` or `null` gives `{"expansion_signals":[signal]}`;
  - otherwise unmarshal into `map[string]json.RawMessage`, and return a `github.com/pkg/errors` error `"metadata is not a JSON object"` on failure;
  - decode `expansion_signals` into `[]string`; on failure, replace it with `[signal]`;
  - if `signal` is already present, return the original `metadata` bytes;
  - if `len >= maxExpansionSignals`, return error `"expansion_signals is full"`;
  - otherwise append `signal`, keeping the order, and encode with `jsonx.Marshal` (`github.com/nyaruka/gocommon/jsonx`, HTML escaping off).
  
  Error messages never quote the input. Add a why-comment on `map[string]json.RawMessage` (keeps large integers and other values as their original JSON text). T007 and T008 must pass
- [X] T013 [P] [US1] Add the Prometheus counter `mr_expansion_opt_out_tagged_total` (`promauto.NewCounterVec`, help `"The number of inbound messages routed to Nexus that were tagged with the opt_out expansion signal"`, label `orgId`) and `func IncExpansionOptOutTagged(orgId models.OrgID)` in `runtime/metrics/metrics.go`. Follow the existing pattern: increment the org label only when the org is in `orgsToMonitor`, and always increment `globalLabel` ([contracts/observability.md](contracts/observability.md))
- [X] T014 [US1] Wire detection into `handleBrainRouting` in `core/tasks/handler/worker.go`, after `consumeHandoverContext` and before `requestToRouter`:
  - `routed := event`;
  - when `isOptOutRequest(event.Text, event.Metadata, rt.Config.ExpansionOptOutPhrases)`, call `withExpansionSignal(event.Metadata, expansionSignalOptOut)`;
  - on error, `logrus.WithFields(logrus.Fields{"org_id": event.OrgID, "msg_uuid": event.MsgUUID, "channel_uuid": channel.UUID()}).WithError(err).Warn("unable to add opt_out expansion signal")` and keep the original event;
  - on success, `tagged := *event; tagged.Metadata = merged; routed = &tagged`, then `metrics.IncExpansionOptOutTagged(event.OrgID)`;
  - pass `routed` to `requestToRouter`.
  
  Match on `event.Text`, never `routerText`. Never mutate `event`. Never log text, payload, metadata or URN. Leave `requestToRouter` unchanged. T009 must pass. Commit `feat: tag opt-out requests for nexus`
- [X] T015 [US1] Confirm that messages which are not routed get no tag and that existing router behavior is unchanged: `go test ./core/tasks/handler/ -p=1 -run 'TestBrainOnDisableAIResponseHandlesAsInbox|TestPendingHandoverNotConsumedWithOpenTicket|TestPendingHandoverNotConsumedWithWaitingSession|TestRequestToRouter|TestBrainOnWithoutDisableAIResponseRoutesToRouter'` passes without editing those tests in `core/tasks/handler/handler_test.go` or `core/tasks/handler/worker_test.go`

**Checkpoint**: US1 is fully functional. A request to leave is tagged, failures fall back to the original metadata, and the counter moves.

---

## Phase 4: User Story 2 — Courier signals reach Nexus unchanged (Priority: P2)

**Goal**: Under a flow test, prove that `metadata` and `msg_event.metadata` sent to `nexus-ai` equal what `courier` enqueued whenever the message is not a request to leave, for every current and future token.

**Independent Test**: `go test ./core/tasks/handler/ -p=1 -run TestBrainOnForwardsExpansionSignalsToRouter` passes ([quickstart.md](quickstart.md) P1–P5). It depends only on Phase 2 and passes on today's routing code even without US1.

### Tests for User Story 2

- [X] T016 [US2] Write `TestBrainOnForwardsExpansionSignalsToRouter` in `core/tasks/handler/handler_test.go` with subtests using the T004 fixture. For each, assert that captured `metadata` and `msg_event.metadata` are `assert.JSONEq` to the input, that `msgs_msg.status = 'H'`, and that the counter delta is 0.
  - `ctwa`: text `"oi"`, `{"expansion_signals":["ctwa"]}`.
  - `conversation_starter`: text `"oi"`, `{"from_conversation_starter":true,"expansion_signals":["conversation_starter"]}`.
  - `future token`: text `"oi"`, `{"expansion_signals":["ig_story_reply"]}`.
  - `no match`: text `"quero sair do grupo"`, `{"foo":"bar"}`.
  - `no metadata`: text `"oi"`, no metadata; router `metadata` is `null`.
  
  Commit `test: guard expansion_signals pass-through`

### Implementation for User Story 2

- [X] T017 [US2] If T016 fails, fix the cause in `core/tasks/handler/worker.go` (`handleBrainRouting` must pass the original `event` when `isOptOutRequest` is false) rather than loosening the assertions (Principle XIII). No other production change is expected for this story

**Checkpoint**: US1 and US2 both pass independently.

---

## Phase 5: Polish & Cross-Cutting Concerns

**Purpose**: Changelog, gates, verification and the traceability merge gate

- [X] T018 [P] Add a `1.109.0` entry (`1.108.0` was released upstream by the seller echo feature while this plan was written) at the top of `WENI-CHANGELOG.md` in the existing format (version line, `----------`, ` * ` bullets):
  - ` * feat: tag inbound messages routed to Nexus as a request to leave. When the whole text or the WhatsApp button payload matches a phrase in the new MAILROOM_EXPANSION_OPT_OUT_PHRASES (comma separated, empty disables detection), "opt_out" is appended to metadata.expansion_signals in the POST /messages body (metadata and msg_event.metadata). Other expansion_signals tokens from courier are forwarded unchanged, and msgs_msg.metadata is not rewritten`
  - ` * feat: add the mr_expansion_opt_out_tagged_total Prometheus counter`
  
  Commit `docs: add 1.109.0 changelog entry`
- [X] T019 Run the gates from the repository root: `gofmt -l .` prints nothing, `go vet ./...` passes and `go test ./... -p=1` passes (constitution, Development Workflow)
  - Result (2026-12-16): `go vet ./...` passes. `gofmt -l .` lists 20 files, none changed by this feature, and all of them are already unformatted on `origin/main` (left alone, Principle XVII). `go test ./... -p=1` passes in every package except `core/models` `TestImportNotifications`, which fails the same way on a clean `origin/main` checkout in the local Docker setup (emulated PostGIS) and passes in CI on `main` (`8cc190f2`).
- [X] T020 Run `go test ./core/tasks/handler/ -run '^$' -bench BenchmarkIsOptOutRequest -benchmem` and record ns/op and allocs/op per sub-benchmark in the PR description, against the 5 ms p99 budget (research R9, plan Peak Load Plan)
  - Result (Apple M4, `-count=3`), for the PR description: `match` ~220 ns/op, 264 B/op, 4 allocs/op; `no_match_1kb` ~3.8 µs/op, 4490 B/op, 25 allocs/op; `button_payload` ~2.0 µs/op, 1291 B/op, 36 allocs/op. The worst case is over 1,000× below the 5 ms budget.
- [X] T021 Walk through `specs/007-expansion-conversation-tracking/quickstart.md`: every scenario ID (F1–F7, P1–P5, U1–U3, B1) maps to a passing test, and the PR stays below 2,000 changed lines (Principle I)
  - Result: F1–F7 are the subtests of `TestBrainOnOptOutAddsExpansionSignal`, P1–P5 of `TestBrainOnForwardsExpansionSignalsToRouter`, U1–U3 are `TestNormalizeOptOutText`, `TestIsOptOutRequest`, `TestWithExpansionSignal`, and B1 is `BenchmarkIsOptOutRequest`; all pass. The branch changes 1,759 lines against `origin/main` (634 outside `specs/`, of which about 480 are tests).
- [ ] T022 Merge gate (Principle XVIII): once the Product Spec tag (`013-expansion-conversation-tracking-v1`) and the architecture `arch-v1` tag exist, update `Pinned version` and the architecture doc reference in `specs/007-expansion-conversation-tracking/spec.md` and the Inherited Context in `specs/007-expansion-conversation-tracking/plan.md`. Do not merge the implementation PR before this
- [ ] T023 [P] Record the cross-repository notices in `specs/007-expansion-conversation-tracking/plan.md` (Cross-repository coordination) with the date each was sent:
  - `courier` tech lead (Paulo Bernardo): drop `opt_out` from the `courier` engineering spec;
  - `nexus-ai` (Aldemylla Meireles): accept `"opt_out"` and tolerate the absence of `expansion_signals`;
  - architecture approval table: Mailroom row (Lucas Linhares) changes to "PR expected";
  - Experience PM (Matheus Soares): confirm the phrase list before the SC-004 run

---

## Dependencies & Execution Order

### Phase Dependencies

- **Setup (Phase 1)**: no dependency.
- **Foundational (Phase 2)**: depends on Setup and blocks both stories. T003 and T004 touch different files and can run in parallel.
- **US1 (Phase 3)**: depends on Phase 2.
- **US2 (Phase 4)**: depends on Phase 2 only. It does not need US1 code, because pass-through is today's behavior. If US1 is merged first, T016 also guards that US1 did not break pass-through.
- **Polish (Phase 5)**: T018 and T023 can start any time. T019–T021 need US1 and US2 done. T022 is the last step before merge.

### Within User Story 1

- T005–T008 (unit tests, same file, in order) and T009 (flow test, other file) are written first and must fail.
- T010 → T011 → T012 (same file, each makes its test pass).
- T013 (metrics file) can run in parallel with T010–T012.
- T014 needs T011, T012 and T013, and makes T009 pass.
- T015 runs after T014.

### Parallel Opportunities

- T003 ∥ T004 (config vs test fixture).
- T005 ∥ T009 (unit test file vs flow test file).
- T013 ∥ T010–T012 (metrics file vs `expansion_signals.go`).
- T016 (US2) can be written alongside US1 work, but T009 and T016 both edit `handler_test.go`, so serialize the edits or merge carefully.
- T018 ∥ T023 (changelog vs plan notes).

---

## Parallel Example: User Story 1

```bash
# Tests first, in parallel (different files):
Task: "T005 TestNormalizeOptOutText in core/tasks/handler/expansion_signals_test.go"
Task: "T009 TestBrainOnOptOutAddsExpansionSignal in core/tasks/handler/handler_test.go"

# Implementation, in parallel (different files):
Task: "T010–T012 normalizeOptOutText, isOptOutRequest, withExpansionSignal in core/tasks/handler/expansion_signals.go"
Task: "T013 mr_expansion_opt_out_tagged_total in runtime/metrics/metrics.go"

# Then, alone:
Task: "T014 wire detection into handleBrainRouting in core/tasks/handler/worker.go"
```

## Parallel Example: User Story 2

```bash
# Independent of US1 code once Phase 2 is done:
Task: "T016 TestBrainOnForwardsExpansionSignalsToRouter in core/tasks/handler/handler_test.go"
```

---

## Implementation Strategy

### MVP First (User Story 1)

1. Phase 1 (T001–T002), then Phase 2 (T003–T004).
2. Phase 3 (T005–T015): requests to leave are tagged, with every failure path covered.
3. **Stop and validate**: run the US1 independent test and T015.

### Incremental Delivery

1. Add US2 (T016–T017) to guard pass-through.
2. Polish (T018–T021), then the merge gate T022.
3. One PR for the whole feature (about 250 lines). The stories are separate commits, not separate PRs.

---

## Notes

- Never log message text, button payload, metadata or URN (Principles V and VI). The only new log is the T014 warning with opaque IDs.
- Do not refactor upstream-inherited code or existing tests (Principle XVII). The pre-existing raw-event error log on requeue (research R6) belongs in a separate issue and PR, not in this feature.
- Commits follow Conventional Commits, imperative, ≤ 50 characters (Principle XX).
