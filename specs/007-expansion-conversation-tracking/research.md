# Research: Expansion conversation tracking — opt-out signal and inbound pass-through

**Feature**: `007-expansion-conversation-tracking` | **Date**: 2026-12-16 | **Spec**: [spec.md](spec.md) | **Plan**: [plan.md](plan.md)

The spec has no open question. This phase checked every claim the spec makes about the current code and about its dependencies, and settled the implementation details the spec leaves open. Each item is written as Decision / Rationale / Alternatives considered. Items marked **spec corrected** changed `spec.md`, and the changes are listed in the plan.

## R1. Where detection runs and which text it reads

- **Decision**: Detection runs inside `handleBrainRouting` (`core/tasks/handler/worker.go` ~696), before `requestToRouter`. It reads `event.Text`, the inbound text as `courier` sent it, and never `routerText`.
- **Rationale**: `handleMsgEvent` reaches `handleBrainRouting` only when the org is BrainOn, the contact has no open ticket, no flow session was resumed, and `shouldRouteToBrain` is true (~657). That is exactly the "message about to reach Nexus" scope (BD-004). `consumeHandoverContext` can turn the text into `"<text>; Context: <handover context>"`, which would never match a phrase exactly. The shopper's own words are `event.Text`.
- **Alternatives considered**: Running detection at the top of `handleMsgEvent` would also tag messages that never reach Nexus and would hand the merged metadata to ticketers and triggers. Matching `routerText` breaks every match whenever a handover context is pending.

## R2. Normalization and the trim set (spec corrected)

- **Decision**: `normalizeOptOutText` lower-cases with `strings.ToLower`, trims leading and trailing runes that are space, punctuation, symbol, format (`unicode.Cf`) or variation selector (`unicode.Variation_Selector`), and collapses internal whitespace with `strings.Fields`. There is no diacritic folding.
- **Rationale**: Checked with Go's `unicode` tables: U+1F6D1 🛑, U+2764 ❤ and U+1F3FB (skin tone) are symbols, but U+FE0F (emoji presentation selector, category Mn) and U+200D (zero-width joiner, category Cf) are neither punctuation nor symbol. With the spec's original rule, `"parar ❤️"` (`❤` + U+FE0F) keeps U+FE0F at the edge and does not match. Adding `Cf` and `Variation_Selector` handles emoji sequences without trimming general combining marks (Mn). Trimming all combining marks would strip a decomposed accent from the end of a word. U+00A0 (no-break space) is already `unicode.IsSpace`.
- **Alternatives considered**: Trimming every non-letter, non-digit rune is simpler but would also remove digits at the edges ("stop 2" would match "stop"). Using `golang.org/x/text/unicode/norm` for NFC plus diacritic folding is rejected by the spec (it would promote a vulnerable indirect `v0.3.7` to a direct dependency). The phrase list carries both spellings instead.
- **Residual risk**: text sent in decomposed form (NFD), such as `promoc` + U+0327 + `o` + U+0303 + `es`, does not match `parar promoções`. WhatsApp clients send composed text (NFC), and the unaccented spelling `parar promocoes` is in the list, so the gap is limited to accented NFD input. The effect is an untagged message, which keeps the conversation's other signals. It is never a wrong tag.

## R3. Empty phrases and empty text (spec corrected)

- **Decision**: Phrases that normalize to `""` are skipped, and text that normalizes to `""` never matches. An empty or blank configuration disables detection.
- **Rationale**: `strings.Split("sair,,parar,", ",")` yields empty items. A message made only of punctuation or emoji (`"👍"`, `"!!!"`) or a media-only message (`text = ""`) normalizes to `""`. Without this guard, a stray comma in `MAILROOM_EXPANSION_OPT_OUT_PHRASES` would tag every such message as a request to leave and turn proactive conversations into organic ones, which is the false positive the spec rejects.
- **Alternatives considered**: Rejecting empty items in `Config.Validate` would make a typo in the list crash Mailroom at startup, which is worse than skipping the item.

## R4. Reading the WhatsApp button payload

- **Decision**: When `event.Text` does not match and `metadata` is non-empty, decode `metadata` into a struct with only `Button struct{ Payload string }`. A decode error (metadata not an object, `button` not an object, or `payload` not a string) means "no payload" and is not logged.
- **Rationale**: Confirmed in `courier` (`handlers/facebookapp/facebookapp.go` `processWACButtonMetadata`, ~565): a WhatsApp Cloud button reply produces `metadata.button = {"payload": ..., "text": ...}`. A typed decode reads only the one field it needs and never builds an `interface{}` tree. Malformed metadata is already logged once by `parseMsgInMetadata`, so a second log would only add noise.
- **Alternatives considered**: Reusing the `map[string]interface{}` that `parseMsgInMetadata` builds would couple detection to an upstream-inherited function and its side effects on `msgIn` (Principle XVII).

## R5. Merge encoding and what "kept byte-for-byte" means (spec corrected)

- **Decision**: `withExpansionSignal` decodes `metadata` into `map[string]json.RawMessage`, decodes `expansion_signals` into `[]string`, appends `"opt_out"` when absent and re-encodes with `jsonx.Marshal` (gocommon), the encoder `requestToRouter` already uses. Every other value keeps its JSON text. Object key order and insignificant whitespace may change. When `opt_out` is already present, the original bytes are returned unchanged.
- **Rationale**:
  - `json.RawMessage` keeps each value's literal, so `12345678901234567890` is not rounded through `float64`.
  - Go encodes maps with sorted keys. JSON objects are unordered, and `nexus-ai` reads `metadata` as a dict.
  - `requestToRouter` already re-encodes `metadata` with `jsonx.Marshal`, which compacts a `RawMessage`. Today's forwarding therefore already normalizes whitespace, so "byte-for-byte" can only mean value-preserving.
  - `jsonx.Marshal` sets `SetEscapeHTML(false)`. Plain `json.Marshal` would rewrite `<`, `>` and `&` inside other string values as `\u003c` and similar, which is still valid JSON but no longer the same text.
- **Shape rules** (from the spec, with one precision):
  - absent, empty or `null` metadata becomes `{"expansion_signals":["opt_out"]}`;
  - an `expansion_signals` value that does not decode as `[]string` (an object, a number, or an array holding a non-string) is replaced by `["opt_out"]`. `nexus-ai` validates each item against `^[a-z0-9_]{1,64}$` and would drop the field anyway. A JSON `null` decodes as an empty list and gets `["opt_out"]`;
  - an array with `maxExpansionSignals` (16) items and no `opt_out` returns an error;
  - metadata that is not a JSON object (array, string, invalid JSON) returns an error.
- **Alternatives considered**: Decoding into `map[string]interface{}` corrupts large integers (rejected in the spec). Splicing bytes into the original document without decoding would keep the key order but means hand-writing a JSON editor for no consumer benefit (Principle XVI).

## R6. Router failure and retry behavior (spec corrected)

- **Decision**: The feature adds no retry. Two facts in the spec are corrected:
  1. `requestToRouter` sends a `POST` without an `Idempotency-Key`. gocommon `httpx.DefaultShouldRetry` retries only idempotent requests (or a `Retry-After` within the backoff), so `WebhooksMaxRetries` applies to the router call only when `nexus-ai` sends `Retry-After`. A plain 5xx or a timeout fails at once, which is what the `httptest` router in the flow test does.
  2. On a handler error, `HandleEvent` (`worker.go` ~183–207) increments `ErrorCount`, requeues the event on the contact queue while `ErrorCount < 3`, logs the error and **returns `nil`**. It does not return the wrapped error.
- **Rationale**: The router-5xx flow test must assert what the code does: `HandleEvent` returns `nil`, the message stays pending (`status = 'P'`), the contact queue holds the event with `ErrorCount` 1, and the router received the tagged body. Because the requeue re-runs `handleMsgEvent` from the start and the merge is deterministic, every attempt sends the same token.
- **Alternatives considered**: Adding an `Idempotency-Key` to enable HTTP retries changes `nexus-ai`'s contract and is outside this feature (Principle XVII).
- **Pre-existing issue, out of scope**: the requeue log adds the raw contact event (`"event": event`, which includes `text` and `metadata`) at error level, so it reaches Sentry. That breaks Principles V and VI today, for every failed inbound message, with or without this feature. It should be fixed in a separate change (see plan, Risks).

## R7. Metric hook: Prometheus, not Librato (spec corrected)

- **Decision**: Add a Prometheus counter `mr_expansion_opt_out_tagged_total` in `runtime/metrics/metrics.go`, labelled `orgId` with the existing `global` and `MAILROOM_PROMETHEUS_MONITOR_ORGS` gating, through a helper `IncExpansionOptOutTagged(orgID)`. Do not add a `librato.Gauge`.
- **Rationale**: The Mailroom dashboards in `kubernetes-manifests` (`claudio/base/cm-dashboard-mailroom.yaml`) read Prometheus. No `MAILROOM_LIBRATO_*` key is set in any manifest, so `librato.Gauge` is a no-op in Weni deployments. A gauge set to 1 per event is not a count either. A counter is the right Prometheus type, and `prometheus/testutil` (same module, no new dependency) lets the flow test assert the increment (Principle XIII).
- **Alternatives considered**: Emitting both Librato and Prometheus, as `worker.go` does for `_elapsed` and `_latency`, adds a hook nobody reads (Principle XVI). Following the `GaugeVec.Add` idiom of `flowBatchStartCount` uses a gauge for a monotonic count, so the `rate()` queries a counter supports would not work.

## R8. Configuration field shape

- **Decision**: `ExpansionOptOutPhrases string` in `runtime.Config`, with a `help` tag that names the comma-separated format and says that an empty value disables detection. The launch list is the default in `NewDefaultConfig`. The string is split and normalized on each call.
- **Rationale**: `S3SignedBuckets` and `DisallowedNetworks` already are comma-separated strings in `runtime.Config`, split where they are used (`core/presign/sign.go` ~42). ezconf reads `MAILROOM_EXPANSION_OPT_OUT_PHRASES` as a plain string, and commas and spaces are kept. `testsuite.Get()` builds a fresh `runtime.NewDefaultConfig()` per test, so a test can set the field without leaking into other tests. Splitting and normalizing about 15 phrases per routed message costs microseconds (R9).
- **Alternatives considered**: Parsing once in `Validate` into an unexported cache field means hidden state on a shared struct, and tests that set the field directly would bypass the cache (Principle XV). A `[]string` field is not supported by the existing ezconf string, int and bool pattern.

## R9. Per-message cost against the ≤ 5 ms p99 budget

- **Decision**: Verify with a Go benchmark (`BenchmarkIsOptOutRequest`) over a matching text, a non-matching 1 KB text and a button-payload case with the default list. It is run once and its result recorded in the PR. It is not a CI gate.
- **Rationale**: The work is one normalization of the text (O(n)), the split and normalization of about 15 short phrases, at most one small typed decode of `metadata` and, on a match, one map decode and encode. Expected cost is a few microseconds, three orders of magnitude below the budget. A benchmark replaces "trust me" with a number without adding a load test for code that does no I/O.
- **Alternatives considered**: A load test on staging measures the whole worker, where this feature is noise.

## R10. Dependencies and cross-repository facts

- **`courier`**: button metadata shape confirmed (R4). The local `courier` checkout (`b7914c1b`, 2026-07-15) has no `expansion_signals`. The tokens arrive with the `courier` change of the same architecture Phase 2.
- **`nexus-ai`**: the local checkout (`d513a68e`, 2026-08-06) has no `expansion_signals` handling. `MessageHTTPBody.metadata` and `msg_event` are untyped `Optional[Dict]` (`router/http_bodies.py`), so unknown keys are accepted today, and a tagged message sent before the `nexus-ai` release is harmless (spec, Rollout).
- **Contract limits**: `"opt_out"` matches `^[a-z0-9_]{1,64}$`. `maxExpansionSignals = 16` mirrors `nexus-ai`'s limit, so Mailroom never produces an array `nexus-ai` would reject.
- **Go and CI**: Go 1.27 (`go.mod`), CI `go-version: 1.27.4`. The constitution still says 1.23.5. That text is stale since `1ca15049` and does not affect this feature.
