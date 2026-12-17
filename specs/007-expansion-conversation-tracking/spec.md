# Engineering Specification: Expansion conversation tracking — opt-out signal and inbound pass-through (Mailroom slice)

**Repository**: weni-ai/mailroom — backend

**Feature Branch**: `007-expansion-conversation-tracking`

**Created**: 2026-12-16

**Status**: Draft

**Input**: User description: "/speckit-specify https://github.com/vtex/vtex-cx-experience-specs/blob/5ea06319ff594a6285e4a18f32957488be66be6c/specs/013-expansion-conversation-tracking/architecture.md"

**Suggested cycle**: Full (`plan` → `tasks` → `implement`). The change adds inbound behavior on the Nexus route, a new `MAILROOM_*` configuration key and a producer role in a cross-repository contract.

## Inheritance from Product Spec

- Product Spec: Medição de conversas de expansão (origem e contadores diários) — https://github.com/vtex/vtex-cx-experience-specs/blob/0879e837d305ea8837920eb38efc6a53f48eb07b/specs/013-expansion-conversation-tracking/spec.md
- Pinned version: `0879e837d305ea8837920eb38efc6a53f48eb07b` (commit on `main`, merged through PR #50; the Product Spec has no tag yet — see Constitution Alignment, XVIII)
- Architecture doc: https://github.com/vtex/vtex-cx-experience-specs/blob/5ea06319ff594a6285e4a18f32957488be66be6c/specs/013-expansion-conversation-tracking/architecture.md — commit `5ea06319ff594a6285e4a18f32957488be66be6c` (`arch-v1`, Draft, open in [PR #54](https://github.com/vtex/vtex-cx-experience-specs/pull/54); the `013-expansion-conversation-tracking/arch-v1` tag does not exist yet)
- Inherited binding decisions: BD-002 (no contact data or message content in the measurement), BD-003 (no change for merchants and shoppers; a measurement failure never affects conversations), BD-004 (the measured conversation is the Nexus conversation), BD-005 (a request to leave counts as organic), BD-013 (Click to WhatsApp carries no ad, campaign or type); architecture AD-006 (request to leave signaled as the `opt_out` token in `metadata.expansion_signals`, detected at the edge — `courier` or `mailroom`, chosen by the engineering spec) and AD-009 (opaque `metadata.expansion_signals: string[]` along `courier` → `mailroom` → `nexus-ai` → `nexus-conversations`)
- Scope of this spec: Mailroom detects a request to leave on the inbound Nexus route and adds `"opt_out"` to the `metadata.expansion_signals` it forwards to `nexus-ai`, and forwards every other `expansion_signals` token from `courier` unchanged
- Divergences: none

## Scope in This Repository

**This repository implements**:

- **`opt_out` detection (AD-006)** on the brain route (`handleBrainRouting`, `core/tasks/handler/worker.go`). A message is a request to leave when, after normalization, its full text or its WhatsApp button payload (`metadata.button.payload`) exactly equals one of the configured opt-out phrases.
- **Signal merge**: when the message is a request to leave, the `metadata` forwarded to `nexus-ai` `POST /messages` (top-level `metadata` and `msg_event.metadata`) gets `"opt_out"` appended to `expansion_signals`. Every other key and token keeps its JSON value text (no number rounding).
- **Pass-through guarantee (AD-009)**: tokens emitted by `courier` (`ctwa`, `conversation_starter`, future ones) reach `nexus-ai` unchanged, under flow test.
- **Configuration**: `runtime.Config.ExpansionOptOutPhrases` (`MAILROOM_EXPANSION_OPT_OUT_PHRASES`), the single source of truth for the phrase list.
- A `WENI-CHANGELOG.md` entry (contract-affecting change and new configuration key).

**Out of scope here**:

- `courier`: emits `ctwa` and `conversation_starter`, and `status_timestamp` on `template-status`. With this decision, **`courier` does not emit `opt_out`**. The `courier` engineering spec and its tech lead (Paulo Bernardo) must be told.
- `nexus-ai`: shape validation of `expansion_signals` (at most 16 items, each matching `^[a-z0-9_]{1,64}$`) and forwarding to the SQS `message.received` event (AD-009).
- `nexus-conversations`: `conversation.contact_started`, `contact_key`, conversation and service day (AD-003). It decides which message is the first of the conversation, so Mailroom tags every matching message and does not track "first".
- `expansion-metrics-ms`: precedence (`opt_out` → `ctwa` → starter → proactive → organic), attribution, counters and the Preview guard (AD-007).
- Persisting the signal: `msgs_msg.metadata` written by `courier` is not rewritten.
- Brain calls made from inside flows (goflow `services/brain`) and messages that do not take the brain route (Implementation Decisions).

**Depends on**:

- `courier`: keeps sending WhatsApp Cloud button replies as `text = button.text` plus `metadata.button = {payload, text}` (`handlers/facebookapp/facebookapp.go`, `processWACButtonMetadata`), as on `main` today.
- `nexus-ai`: accepts `"opt_out"` like any other token and tolerates the absence of `expansion_signals`.
- Experience product trio (PM Matheus Soares): confirms the default opt-out phrase list before the SC-004 run (Implementation Decisions).

## Current State

- `core/tasks/handler/worker.go`, `MsgEvent` (~1107): `Text string`, `Metadata json.RawMessage`. `courier`'s payload is decoded without interpreting `metadata`.
- `handleMsgEvent` (~498): it archives the message without routing when the contact is deleted or blocked, or the channel is gone. It forwards `event.Metadata` to open tickets (`ticket.ForwardIncoming`). Then it fires a trigger, resumes an active flow session, or — on a BrainOn org with no open ticket and `shouldRouteToBrain` true — calls `handleBrainRouting` (~696). Otherwise it handles the message as inbox.
- `shouldFireTrigger` (~793) returns `false` whenever the org is BrainOn. Keyword triggers never fire for orgs whose messages reach Nexus, so they cannot express a request to leave for measured conversations.
- `parseMsgInMetadata` (~900) unmarshals `metadata` into `map[string]interface{}` to read `order`, `nfm_reply` and `ig_comment`, and logs an error on invalid JSON. Other keys are ignored.
- `handleBrainRouting` (~696): resolves `project_uuid`, consumes the handover context (`consumeHandoverContext`, which changes only the forwarded `text`), calls `requestToRouter`, marks the message handled and recalculates dynamic groups.
- `requestToRouter` (~1205): the `POST {RouterBaseURL}/messages?token=…` body carries `metadata: event.Metadata` and `msg_event` (a copy of the event with presigned attachments, so `msg_event.metadata` repeats the same bytes). The `goflow.HTTP(rtConfig)` client applies `WebhooksTimeout` (15 000 ms). Its `WebhooksMaxRetries` (2) applies to this call only when the router answers with a `Retry-After` header: gocommon `httpx.DefaultShouldRetry` otherwise retries only idempotent requests, and this `POST` has no `Idempotency-Key`. Status `>= 400` is an error.
- Error path (`worker.go` ~183–207): a failed contact event is requeued at the front of the contact queue while `ErrorCount < 3`, and `HandleEvent` returns `nil`; the third failure is logged as permanent. The requeue log adds the raw event (text and metadata) at error level, a pre-existing privacy issue outside this spec.
- Metrics: `worker.go` (~176–181) emits both `librato.Gauge("mr.<event>_elapsed" | "_latency")` and Prometheus summaries through `runtime/metrics`. No Weni deployment sets `MAILROOM_LIBRATO_*`, and the Mailroom dashboards in `kubernetes-manifests` read Prometheus, so Prometheus is the hook that is actually observed.
- Opt-out today: `core/models/marketing_opt_in.go` only reads the `marketing_opt_in` contact field to block outgoing MARKETING templates. Nothing marks an inbound message as a request to leave, in Mailroom or in `courier` `main` (`66609c75`).
- `runtime/config.go`: every tunable is a `Config` field with a `help` tag and a default in `NewDefaultConfig`. List values are comma-separated strings split where they are used (`S3SignedBuckets` in `core/presign/sign.go`, `DisallowedNetworks`).
- Preview / simulator: `web/simulation/simulation.go` runs on `goflow.Simulator(...)` and never reaches `handleMsgEvent`.
- Tests: `TestRequestToRouter` (`worker_test.go` ~510–620) asserts `JSONEq` on `metadata`. `TestBrainOnWithoutDisableAIResponseRoutesToRouter` (`handler_test.go` ~519) runs a full queued `MsgEventType` task against an `httptest` router, without metadata.

## Technical Approach

### Components Affected

| Component | Change | Why |
|-----------|--------|-----|
| `core/tasks/handler/expansion_signals.go` | new | Pure functions: `isOptOutRequest(text string, metadata json.RawMessage, phrases string) bool`, `normalizeOptOutText(string) string`, `withExpansionSignal(metadata json.RawMessage, signal string) (json.RawMessage, error)`. Constants `expansionSignalOptOut = "opt_out"` and `maxExpansionSignals = 16` (contract limit) |
| `core/tasks/handler/worker.go` → `handleBrainRouting` | modified (a few lines) | Before `requestToRouter`, when `isOptOutRequest` matches, build a copy of the event with the merged metadata and route the copy. The original `event` is untouched for every other use |
| `runtime/config.go` | modified | New field `ExpansionOptOutPhrases string` with a `help` tag and the launch default in `NewDefaultConfig` |
| `runtime/metrics/metrics.go` | modified | Prometheus counter `mr_expansion_opt_out_tagged_total` (`orgId` label, existing `global` and monitored-orgs gating) and helper `IncExpansionOptOutTagged` |
| `core/tasks/handler/expansion_signals_test.go` | new | Table tests for normalization, matching and merge |
| `core/tasks/handler/handler_test.go` | modified | Flow tests through the queued task (Test Strategy) |
| `WENI-CHANGELOG.md` | modified | Contract and configuration entry |

### Flow

1. `courier` enqueues a `MsgEventType` task. `metadata` may already contain `expansion_signals` (e.g. `["ctwa"]`) and, for a WhatsApp button reply, `button.payload`.
2. `handleMsgEvent` applies today's routing rules unchanged. Detection runs only inside `handleBrainRouting`, that is, only for messages that are about to reach Nexus.
3. `isOptOutRequest` normalizes `event.Text` and, when present, `metadata.button.payload`. It returns true when either exactly equals a normalized phrase from `rt.Config.ExpansionOptOutPhrases`. Phrases that normalize to `""` (a stray or trailing comma) are ignored, and text that normalizes to `""` (empty, emoji-only or punctuation-only) never matches. An empty configuration disables detection. Detection reads `event.Text`, never the router text that `consumeHandoverContext` may extend with handover context.
4. On a match, `withExpansionSignal(event.Metadata, "opt_out")`:
   - unmarshals `metadata` into `map[string]json.RawMessage`, so every other value — large integers, nested objects — keeps its JSON text; it re-encodes with `jsonx.Marshal` (HTML escaping off, as `requestToRouter` already does). Key order and insignificant whitespace may change, which today's forwarding already does when it re-encodes `metadata`;
   - `null` or absent `metadata` becomes `{"expansion_signals":["opt_out"]}`;
   - an `expansion_signals` string array gets `"opt_out"` appended unless already present (`uniqueItems`), keeping the existing order; when already present, the original bytes are returned;
   - an `expansion_signals` that is not a string array (object, number, array with a non-string item) is replaced by `["opt_out"]` (`nexus-ai` would drop the malformed value anyway); `null` becomes `["opt_out"]`;
   - an array already holding `maxExpansionSignals` items without `opt_out`, or `metadata` that is not a JSON object, returns an error.
5. On success, `handleBrainRouting` routes `routed := *event; routed.Metadata = merged`, and `requestToRouter` sends the merged bytes in `metadata` and `msg_event.metadata`. On a merge error, it logs a warning (`org_id`, `msg_uuid`, `channel_uuid`, no content) and routes the original event unchanged: the message is never blocked (FR-055).
6. On a successful tag, `metrics.IncExpansionOptOutTagged(event.OrgID)` increments `mr_expansion_opt_out_tagged_total`.
7. No match: the original `event.Metadata` is forwarded unchanged (AD-009 pass-through).

Normalization (`normalizeOptOutText`), standard library only:
- Unicode lower-casing (`strings.ToLower`).
- Trim leading and trailing runes that are space, punctuation, symbol, format or variation selector (`unicode.IsSpace`, `unicode.IsPunct`, `unicode.IsSymbol`, `unicode.Cf`, `unicode.Variation_Selector`), so `"Sair!"`, `" STOP "`, `"parar 🛑"` and `"parar ❤️"` match. Format characters and variation selectors cover emoji sequences: U+FE0F (emoji presentation) and U+200D (zero-width joiner) are neither punctuation nor symbol. General combining marks are not trimmed, so a decomposed accent is never cut from a word.
- Collapse internal whitespace to one space (`strings.Fields`).
- No diacritic folding. The phrase list carries both spellings (`parar promoções` and `parar promocoes`), which avoids promoting `golang.org/x/text` (indirect, `v0.3.7`, a vulnerable version) to a direct dependency.

Matching is **exact on the whole normalized message**, never a substring: "quero sair do grupo" or "não consigo parar de comprar" do not match.

### Rejected Alternatives

- **Detection in `courier`**: rejected by the developer's decision (Q1, 2026-12-16). The phrase list is operated in one place with Mailroom's configuration, and detection applies only to messages that actually reach Nexus.
- **Org keyword triggers as the opt-out source**: rejected. `shouldFireTrigger` disables triggers on BrainOn orgs, and triggers start flows — a behavior change for merchants (BD-003).
- **Substring or fuzzy matching**: rejected. A false positive turns a proactive or Click to WhatsApp conversation into organic. Exact phrases are what AD-006 describes ("palavra-chave de stop configurada").
- **Per-org or per-channel phrase lists**: rejected for v1 (Principle XVI). No requirement varies by org, and the list is a measurement rule owned by the Experience trio.
- **Unmarshal `metadata` into `map[string]interface{}`** (as `parseMsgInMetadata` does): rejected for the merge. It turns numbers into `float64` and can corrupt large integer IDs in other keys.
- **Restrict detection to WhatsApp channels**: rejected. Which channels have proactive use cases is catalog knowledge owned by `expansion-metrics-ms`. An `opt_out` on a channel without proactive cases changes nothing (the conversation is organic anyway).
- **Rewrite `msgs_msg.metadata`**: rejected. The stored message belongs to `courier`'s write path and feeds chats and history. The token is a measurement hint for Nexus only.

## Contracts

| Interface | Change | Version impact | Backward compatible |
|-----------|--------|----------------|---------------------|
| `POST {RouterBaseURL}/messages?token=…` (`nexus-ai`), fields `metadata` and `msg_event.metadata` | modified: on a detected request to leave, Mailroom adds `"opt_out"` to `expansion_signals` (Mailroom becomes a producer of `inbound-expansion-signals-delta` 1.0.0, as the architecture's contract table foresees); otherwise unchanged | minor | yes — additive optional key; every existing field and `from_conversation_starter` unchanged; `nexus-ai` must tolerate the key and its absence |
| `handler` queue task `MsgEventType` (`courier` → Mailroom), field `metadata` | none; may carry `expansion_signals` and `button` | none | yes — decoded as raw JSON |
| Configuration key `MAILROOM_EXPANSION_OPT_OUT_PHRASES` | added | minor | yes — the default reproduces the launch list; empty disables detection |
| Ticketer `Forward(..., metadata, ...)` | none; ticketers receive `courier`'s original `metadata` (no `opt_out`; detection runs only on the brain route) | none | yes |

**Consumers affected**: `nexus-ai` (Nexus team, Aldemylla Meireles) reads the token. The `courier` engineering spec drops `opt_out` from its scope. Both are notified through the architecture's approval table, where the Mailroom row (Lucas Linhares) changes from conditional to "PR expected".

`MAILROOM_EXPANSION_OPT_OUT_PHRASES` format: comma-separated phrases, each normalized at match time. Launch default:

```text
sair,parar,pare,stop,parar promoções,parar promocoes,não quero receber,nao quero receber,descadastrar,detener promociones,no quiero recibir,baja,stop promotions,unsubscribe
```

`cancelar` is deliberately absent: as a reply to an Order Status template it usually means "cancel my order", not "stop messaging me".

## Non-Functional Requirements

### Peak Load

- **Declared peak**: the architecture's binding peak is ~250 `conversation.contact_started` events/s sustained over a 1 h window, at 3× the 2029 Scorecard daily average (~8.5 M conversations/day). Each first message crosses this code. Every routed message runs the check, not only the first, so the Mailroom load path is all brain-routed inbound messages at the same 3× peak window. **The feature adds no I/O**: no query, no network call, no queue.
- **Per-message cost**: one normalization of `event.Text` (O(len(text))) plus at most `len(phrases)` string comparisons. The phrase string is split per call (~15 phrases, microseconds), keeping the worker stateless with no cache to invalidate. `metadata` is decoded into `map[string]json.RawMessage` only when the text did not match and `metadata` is non-empty (to read `button.payload`), and once more to merge on a match. Both are small in-memory decodes. The total stays far below the architecture's ≤ 5 ms p99 synchronous overhead budget on the message hot path.
- **Payload growth**: `"opt_out"` adds ≤ ~40 bytes, twice (`metadata` and `msg_event.metadata`), only on tagged messages.

### Observability

- Metric: `mr_expansion_opt_out_tagged_total`, a Prometheus counter in `runtime/metrics` incremented once per tagged message, following the existing `orgId`-labelled `mr_*` metrics. Librato is not used: no Weni deployment configures it.
- Log on merge failure: `logrus` warning `"unable to add opt_out expansion signal"` with `org_id`, `msg_uuid`, `channel_uuid`, `error` (shape only). It MUST NOT include `text`, `metadata`, button payload or URN (Principles V and VI).
- No log on a successful match: the metric is enough, and the text must not be logged.
- Correlation: `msg_uuid` and `msg_external_id` travel in `msg_event`. The architecture derives `correlation_id` for `conversation.contact_started` from them downstream.

### Failure Handling

- Detection and merge are pure in-memory functions with no external dependency, so there is no timeout or retry to add.
- Merge failure (`metadata` not an object, `expansion_signals` full): warn and route the original event. The message is still routed and handled; it can never fail or be requeued because of this feature (FR-055, BD-003).
- Router failures keep today's behavior: `WebhooksTimeout`, no HTTP-level retry unless the router sends `Retry-After` (non-idempotent `POST`), then the task requeue, up to 3 attempts. A retry recomputes the same deterministic merge, so the token is identical on every attempt. Duplicate deliveries cannot double-count: `conversation.contact_started` is emitted once per Nexus conversation and deduplicated by `conversation_uuid` in `expansion-metrics-ms`.

### Security and Authorization

- Trust boundary: `text` and `metadata` arrive from `courier` through the internal Redis `handler` queue and are shopper-controlled.
  - Mailroom treats them as untrusted. Matching is exact-string only: no regex built from input, no interpolation into SQL, URLs or logs.
  - Merge input is parsed with `encoding/json` into bounded types. An unexpected shape yields an error and the original bytes, never a panic.
  - The only value Mailroom writes into `expansion_signals` is the constant `"opt_out"`.
- A shopper typing "sair" can only make their own conversation organic, which is exactly FR-013. No privilege or cross-org effect exists.
- Privacy: no message text, payload or URN leaves Mailroom in a new place. The token carries no personal data (BD-002).
- No new endpoint, authorization check or secret.

## Test Strategy

| Success / acceptance criterion | How this repository proves it |
|--------------------------------|-------------------------------|
| SC-004 — request to leave counts as organic (FR-013): typed phrase | `handler_test.go` `TestBrainOnOptOutAddsExpansionSignal`, case `typed phrase`: BrainOn org, queued task with text `"Sair!"` and no metadata. The captured router body has `metadata.expansion_signals == ["opt_out"]`, and `msg_event.metadata` is equal. `msgs_msg.metadata` is unchanged and `status = 'H'`. |
| SC-004 — FR-013: WhatsApp marketing opt-out button | Same test, case `button payload`: text `"Não quero mais"`, metadata `{"button":{"payload":"Parar promoções","text":"Não quero mais"}}`. The router gets `button` intact plus `expansion_signals: ["opt_out"]`. |
| SC-004 — priority with Click to WhatsApp (FR-067) needs both tokens | Same test, case `existing signals`: metadata `{"expansion_signals":["ctwa"],"order_id":12345678901234567890}` with text `"stop"`. The router gets `["ctwa","opt_out"]` and `order_id` with its raw literal `12345678901234567890` (no rounding). |
| SC-004 — Click to WhatsApp and Conversation starters pass through (FR-065, FR-009) | `TestBrainOnForwardsExpansionSignalsToRouter`, cases `ctwa` and `conversation_starter` (`{"from_conversation_starter":true,"expansion_signals":["conversation_starter"]}`) with non-matching text: router `metadata` and `msg_event.metadata` are JSON-equal to the input. |
| SC-004 — a new catalog entry needs no Mailroom change (FR-003, AD-009) | Same test, case `future token`: `{"expansion_signals":["ig_story_reply"]}` is forwarded unchanged. |
| SC-004 — organic and template-without-reply cases are not altered | Case `no match`: text `"quero sair do grupo"` gives a router `metadata` JSON-equal to the input (no substring match). Case `no metadata`: router `metadata` is `null`. |
| SC-004 end to end | Run on the Experience squad's test store (architecture Phase 3), including a typed phrase and the marketing button. Outside this repository's suite. |
| SC-003 / NFR-004 — no perceptible slowdown | No I/O added (code review gate). The `core/tasks/handler` suite stays green. Unit tests keep detection in pure functions. |
| SC-001, SC-002 | Not this repository (`expansion-metrics-ms`). |

**Unit coverage** (`expansion_signals_test.go`):
- `normalizeOptOutText`: case, surrounding punctuation and emoji (including U+FE0F, ZWJ and skin tones), internal whitespace, no-break space, accented vs unaccented, empty and emoji-only text.
- `isOptOutRequest`:
  - exact match on text and on button payload;
  - substring non-match;
  - `cancelar` non-match;
  - empty configuration disables;
  - blank items and a trailing comma are ignored; empty and emoji-only text never match;
  - spaces around configured phrases;
  - non-string `button.payload` is ignored.
- `withExpansionSignal`:
  - `null`, `{}`, other keys with large integers and `<>&` strings keep their JSON text;
  - append to an existing array; already contains `opt_out` (original bytes returned);
  - `null`, object or mixed-type `expansion_signals` replaced; 16 items gives an error;
  - invalid JSON and top-level array give an error.
- `BenchmarkIsOptOutRequest`: match, 1 KB non-match and button payload with the default list. The result goes in the PR, not a CI gate.

**Flow coverage**: the whole inbound use case — `handler.QueueHandleTask` → `queue.PopNextTask` → `handler.HandleEvent` → `handleMsgEvent` → `handleBrainRouting` → `requestToRouter` → `httptest` router. It is asserted on the captured body, `msgs_msg` rows and Redis queue state, against `mailroom_test`, in the style of `TestBrainOnWithoutDisableAIResponseRoutesToRouter`.

**Failure paths covered**:
- `malformed metadata` (`metadata` is a JSON array) with text `"sair"`: the task succeeds, the message is handled, and the router gets the original bytes (no token).
- `signals full`: 16 tokens plus text `"sair"`: routed unchanged, handled.
- `detection disabled`: `rt.Config.ExpansionOptOutPhrases = ""` with text `"sair"`: no token.
- `router 5xx` with a tagged message: the router received the tagged body; `HandleEvent` returns `nil` after requeueing the event on the contact queue (`c:<org>:<contact>`) with `ErrorCount` 1; the message stays pending (`status = 'P'`).
- `not routed` (open ticket, `disable_ai_response`): the router is not called. The existing `TestBrainOnDisableAIResponseHandlesAsInbox`, `TestPendingHandoverNotConsumedWithOpenTicket` and `TestPendingHandoverNotConsumedWithWaitingSession` stay green.
- No refusal path applies: no authorization or scope boundary is touched.

**Stubbed at the boundary**: only the router (`nexus-ai`), via `httptest.NewServer` and `rt.Config.RouterBaseURL`. Queue, routing and persistence run for real.

**Gates**: `gofmt`, `go vet`, `go test ./... -p=1`.

## Rollout and Rollback

- **Order**: ship in the architecture's Phase 2, together with `courier` and `nexus-ai`. Tagging before `nexus-ai` forwards the field is harmless: unknown `metadata` keys are ignored and nothing is counted before Phase 4 (`measurement_started_at`).
- **Configuration**: the default list is active on deploy. Confirm the list with the PM before Phase 3, and set it in `kubernetes-manifests` only if it differs from the default.
- **Kill switch**: `MAILROOM_EXPANSION_OPT_OUT_PHRASES=""` disables detection with a restart, no code rollback. Conversations then fall back to their other signals, as when `courier` signals are rolled back (architecture Rollback).
- **Rollback**: reverting the Mailroom release removes the token. No data is persisted, and `nexus-ai` tolerates the absence, so the previous version remains fully viable. Days already final at `D+2 00:00 BRT` keep their numbers (NFR-005).

## Constitution Alignment

Checked against `.specify/memory/constitution.md` 2.0.0 (amended 2026-12-09). The architecture doc read Mailroom constitution 1.0.0 (`47e1ff32`). The principles it cites are renumbered in 2.0.0: "XII. Contained Changes" is now XVII and "IV. Observability" is now V. Their content is unchanged, so no conflict.

| Principle | How this spec complies | Exception + justification |
|-----------|------------------------|---------------------------|
| I. Version Control and Review | PR to `weni-ai/mailroom` `main`, reviewed, green `ci.yml`, well under 2,000 lines. | none |
| II. Security and Secrets | No secrets. No new dependency; `golang.org/x/text` is deliberately not promoted. | none |
| III. Never Trust the Client | `text` and `metadata` treated as untrusted: exact-string matching, bounded JSON decoding, constant token, errors instead of panics; tests cover malformed shapes. | none |
| IV. Explicit, Scoped Authorization | No endpoint added or changed; the effect is limited to the sender's own message. | none |
| V. Observability | Structured warning with opaque IDs only; metric through the Prometheus hook (`runtime/metrics`); text, payload and metadata never logged. | none |
| VI. Diagnosable Errors | The warning carries `org_id`, `msg_uuid`, `channel_uuid`; no message content. | none |
| VII. Versioned Contracts | Additive optional token on `POST /messages` (minor) and a new `MAILROOM_*` key (minor), recorded in `WENI-CHANGELOG.md`; old and new versions coexist. | none |
| VIII. Fail Gracefully and Predictably | Merge failure falls back to the original event; it never fails or requeues the message. Router failure behavior unchanged. | none |
| IX. Backward-Compatible Data Evolution | No schema change; `msgs_msg.metadata` not rewritten. | none |
| X. Bounded Retry Over REST | Existing bounded retries; the deterministic merge keeps retries identical. | none |
| XI. Scalability and Peak Load | Peak declared with window; no I/O, no cache, stateless. | none |
| XII. Tests Exercise Flows | Queued-task flow tests for match, pass-through, no-match, malformed input, disabled config and router failure. | none |
| XIII. Verification Integrity | Only the router is stubbed; tests fail if the token is missing, duplicated, or other keys change. | none |
| XIV. Code Clarity and Language | English identifiers and docs; a why-comment only on the `json.RawMessage` map choice and the missing diacritic folding. | none |
| XV. Explicit Over Clever | `expansionSignalOptOut`, `maxExpansionSignals` as named constants; the phrase list in `runtime.Config`. | none |
| XVI. Proportional Design | One global list, no per-org config, no cache, no new dependency; single source of truth for the phrases. | none |
| XVII. Contained Changes | `core/tasks/handler` (new file plus a few lines in `handleBrainRouting`), `runtime/config.go`, `runtime/metrics/metrics.go`, tests, changelog. No refactor of upstream-inherited code. The pre-existing raw-event error log on requeue is left for a separate change. | none |
| XVIII. Specification Traceability | Inheritance section in the mandated format; Product Spec and architecture pinned by commit. | **Departure**: XVIII requires the Product Spec to be tagged before its engineering spec is created. It has no tag yet; it is merged on `main` at `0879e837`, the same commit the architecture doc pins. Justification: the commit is immutable, all repositories of feature 013 pin it through the architecture doc, and the launch deadline (2027-01-01) does not allow waiting. The architecture doc's Risks section already tracks creating `013-expansion-conversation-tracking-v1`. **Remedy**: re-pin `Pinned version` (and the architecture doc to `arch-v1` once approved) before the implementation PR merges. |
| XIX. No Silent Divergence | AD-006 explicitly allows detection in Mailroom; nothing inherited is contradicted. | none |
| XX. Commit Messages | e.g. `feat: tag opt-out requests for nexus`, `test: guard expansion_signals pass-through`. | none |
| XXI. Changelog Maintenance | `WENI-CHANGELOG.md` entry for the `opt_out` token and `MAILROOM_EXPANSION_OPT_OUT_PHRASES`. | none |

## Implementation Decisions

- **Detection lives in Mailroom** (AD-006; developer decision on Q1, 2026-12-16). `courier` keeps `ctwa` and `conversation_starter` and does not emit `opt_out`. One producer per token avoids two diverging phrase lists.
- **Only the brain route is tagged.** Messages that resume a flow session, go to an open ticket or are skipped by channel settings do not reach Nexus, so they never open a measured conversation (BD-004). Routing rules are not changed (BD-003, FR-073).
- **Every matching routed message is tagged, not only the first.** `nexus-conversations` uses only the first message of a conversation, so a request to leave in the middle of a conversation does not change its origin.
- **Exact match on the normalized whole message or button payload**, from one global comma-separated list in `runtime.Config`. The default is the launch list in Contracts, to be confirmed by the PM before the SC-004 run. Changing it is a configuration change, with no deploy and no amendment, because it tunes how the inherited rule "pedido para sair" is recognized without changing the rule.
- **Merged metadata goes only to Nexus**: a copy of the event is routed; `msgs_msg.metadata`, ticketer forwarding and the in-memory `event` stay as `courier` sent them.
- **Merge preserves values** (each value's JSON text) through `map[string]json.RawMessage` and `jsonx.Marshal`; at most `maxExpansionSignals` (16) items; never fails the message.
- **No Preview handling in Mailroom**: simulator sessions never reach `handleBrainRouting`; AD-007 puts the guard in `nexus-ai` and `expansion-metrics-ms`.

## Divergences

none

## Open Questions

None. The phrase list confirmation with the PM is a pre-Phase-3 action recorded in Implementation Decisions and Rollout, not a blocker for planning.
