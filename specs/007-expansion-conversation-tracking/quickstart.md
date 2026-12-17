# Quickstart: validating opt-out tagging and signal pass-through

**Feature**: `007-expansion-conversation-tracking` | **Spec**: [spec.md](spec.md) | **Contracts**: [contracts/](contracts/)

This guide proves the feature end to end through the real entry point, a queued `MsgEventType` task. The only stub is `nexus-ai`, replaced by an `httptest` server.

## Prerequisites

- Go 1.27 (`go.mod`; CI pins `1.27.4`).
- PostgreSQL with the `mailroom_test` database restored from `mailroom_test.dump`, Redis and RabbitMQ on localhost, as for the rest of the suite (`go test ./... -p=1`).
- No new environment variable is needed for tests. `testsuite.Get()` loads `runtime.NewDefaultConfig()`, which carries the launch phrase list.

## Validation scenarios

Each row is a test the implementation adds. "Router body" means the JSON captured by the `httptest` router, and "both" means `metadata` and `msg_event.metadata`, which must be equal.

### Flow tests (`core/tasks/handler/handler_test.go`)

| ID | Test / case | Input (text, metadata) | Expected outcome |
|----|-------------|------------------------|------------------|
| F1 | `TestBrainOnOptOutAddsExpansionSignal` / typed phrase | `"Sair!"`, none | both `== {"expansion_signals":["opt_out"]}`; `msgs_msg.status = 'H'`; `msgs_msg.metadata` unchanged; counter `+1` |
| F2 | same / button payload | `"Não quero mais"`, `{"button":{"payload":"Parar promoções","text":"Não quero mais"}}` | both keep `button` and gain `expansion_signals:["opt_out"]` |
| F3 | same / existing signals | `"stop"`, `{"expansion_signals":["ctwa"],"order_id":12345678901234567890}` | `expansion_signals == ["ctwa","opt_out"]`; `order_id` raw value `12345678901234567890` |
| F4 | same / malformed metadata | `"sair"`, `[1,2]` | task succeeds; status `'H'`; both are `[1,2]`; counter unchanged |
| F5 | same / signals full | `"sair"`, 16 distinct tokens | routed unchanged; status `'H'`; counter unchanged |
| F6 | same / detection disabled | `"sair"`, none; `rt.Config.ExpansionOptOutPhrases = ""` | both `null`; counter unchanged |
| F7 | same / router 5xx | `"sair"`, none; router answers 500 | `HandleEvent` returns `nil`; router got the tagged body; `msgs_msg.status = 'P'`; contact queue `c:<org>:<contact>` holds the event with `error_count` 1 |
| P1 | `TestBrainOnForwardsExpansionSignalsToRouter` / ctwa | `"oi"`, `{"expansion_signals":["ctwa"]}` | both JSON-equal to input |
| P2 | same / conversation_starter | `"oi"`, `{"from_conversation_starter":true,"expansion_signals":["conversation_starter"]}` | both JSON-equal to input |
| P3 | same / future token | `"oi"`, `{"expansion_signals":["ig_story_reply"]}` | both JSON-equal to input |
| P4 | same / no match | `"quero sair do grupo"`, `{"foo":"bar"}` | both JSON-equal to input (no substring match) |
| P5 | same / no metadata | `"oi"`, none | both `null` |

Existing tests that must stay green, because they prove messages that are not routed get no tag: `TestBrainOnDisableAIResponseHandlesAsInbox`, `TestPendingHandoverNotConsumedWithOpenTicket`, `TestPendingHandoverNotConsumedWithWaitingSession`, `TestRequestToRouter`, `TestBrainOnWithoutDisableAIResponseRoutesToRouter`.

### Unit tests (`core/tasks/handler/expansion_signals_test.go`)

| ID | Function | Cases |
|----|----------|-------|
| U1 | `normalizeOptOutText` | case; surrounding punctuation; emoji with U+FE0F, ZWJ and skin tone; internal whitespace; no-break space; accented vs unaccented kept distinct; empty and emoji-only become `""` |
| U2 | `isOptOutRequest` | exact text match; button payload match; substring non-match; `cancelar` non-match; empty config; blank items and trailing comma ignored; emoji-only and empty text never match; spaces and case in configured phrases; non-string `button.payload` ignored |
| U3 | `withExpansionSignal` | `nil`, `null`, `{}`; other keys with large integers and `<>&` strings keep their text; append to existing array; `opt_out` already present returns the input bytes; `expansion_signals` `null`, object or mixed array replaced; 16 items gives an error; top-level array and invalid JSON give an error |
| B1 | `BenchmarkIsOptOutRequest` | match, 1 KB non-match, button payload; default list |

## Commands

From the repository root:

```bash
# feature tests (unit and flow)
go test ./core/tasks/handler/ -p=1 -run 'OptOut|ExpansionSignal|NormalizeOptOut|WithExpansionSignal|RequestToRouter|BrainOn|PendingHandover' -v

# per-message cost (record the result in the PR; not a CI gate)
go test ./core/tasks/handler/ -run '^$' -bench BenchmarkIsOptOutRequest -benchmem

# gates
gofmt -l .            # must print nothing
go vet ./...
go test ./... -p=1
```

Expected:

- All tests pass.
- The benchmark reports microseconds per operation, far below the 5 ms p99 budget (research R9).
- `gofmt -l` prints nothing.

## After deploy (staging, then production)

- `mr_expansion_opt_out_tagged_total{orgId="global"}` increases when a test contact on a BrainOn org sends `sair` ([contracts/observability.md](contracts/observability.md)).
- The `nexus-ai` request log, or its SQS `message.received` event once `nexus-ai` forwards it, shows `metadata.expansion_signals` containing `opt_out` for that message.
- No `unable to add opt_out expansion signal` warning appears in normal traffic.
- SC-004 end to end runs on the Experience squad's test store (architecture Phase 3), outside this repository.
