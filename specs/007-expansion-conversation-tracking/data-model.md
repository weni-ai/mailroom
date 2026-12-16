# Data Model: Expansion conversation tracking — opt-out signal and inbound pass-through

**Feature**: `007-expansion-conversation-tracking` | **Spec**: [spec.md](spec.md) | **Research**: [research.md](research.md)

The feature persists nothing. There is no table, column, Redis key or queue change. The entities below are an in-memory configuration value, the JSON shape Mailroom reads from the `handler` queue, and the JSON shape it forwards to `nexus-ai`.

## E1. Opt-out phrase list (configuration)

| Field | Type | Source | Default |
|-------|------|--------|---------|
| `runtime.Config.ExpansionOptOutPhrases` | `string` | `MAILROOM_EXPANSION_OPT_OUT_PHRASES` (file < env < CLI, ezconf) | launch list, see [contracts/configuration.md](contracts/configuration.md) |

Rules:

- The value is split on `,`. Each item is normalized with the same function as the message (E3).
- Items that normalize to `""` are ignored (research R3).
- A value with no non-empty item, including `""`, disables detection.
- This field is the only source of truth for the phrases. No constant in code repeats the list. The default lives only in `NewDefaultConfig`.

## E2. Inbound message event (read only)

`handler.MsgEvent`, decoded from the `MsgEventType` task that `courier` enqueues. Unchanged struct. The fields the feature reads:

| Field | Type | Use |
|-------|------|-----|
| `Text` | `string` | Matched after normalization (E3). Never logged. |
| `Metadata` | `json.RawMessage` | May be absent, `null`, or a JSON object. Read for `button.payload` (E3) and merged (E4). |
| `OrgID`, `MsgUUID`, `ChannelID` | IDs | Merge-failure log fields and the metric label (`OrgID`). |

`Metadata` keys the feature knows about. Every other key is opaque and preserved.

| Key | Shape | Producer |
|-----|-------|----------|
| `expansion_signals` | `string[]`, each `^[a-z0-9_]{1,64}$`, at most 16, unique | `courier` (`ctwa`, `conversation_starter`, future tokens); Mailroom adds `opt_out` |
| `button` | `{"payload": string, "text": string}` | `courier`, WhatsApp Cloud button reply (`processWACButtonMetadata`) |
| `from_conversation_starter` | `bool` | `courier`; untouched |

## E3. Opt-out decision

Normalization `normalizeOptOutText(s)`:

1. `strings.ToLower(s)`.
2. Trim leading and trailing runes where `unicode.IsSpace`, `unicode.IsPunct`, `unicode.IsSymbol`, `unicode.Is(unicode.Cf, r)` or `unicode.Is(unicode.Variation_Selector, r)`.
3. `strings.Join(strings.Fields(s), " ")`.

Decision `isOptOutRequest(text, metadata, phrases) bool` is true when both conditions hold:

- some phrase `p` in E1 has `normalize(p) != ""`; and
- `normalize(text) == normalize(p)`, or `metadata.button.payload` decodes as a string and `normalize(payload) == normalize(p)`.

The text is checked first. `metadata` is decoded only when the text did not match and `metadata` is non-empty. Matching is equality on the whole normalized string, never a substring.

## E4. Forwarded metadata (merge)

`withExpansionSignal(metadata, "opt_out") (json.RawMessage, error)` runs only when E3 is true.

| Input `metadata` | Result |
|------------------|--------|
| absent, `""` or `null` | `{"expansion_signals":["opt_out"]}` |
| object without `expansion_signals` | same object plus `"expansion_signals":["opt_out"]` |
| object whose `expansion_signals` is a string array without `opt_out`, length < 16 | array with `"opt_out"` appended, existing order kept |
| object whose `expansion_signals` already contains `opt_out` | original bytes, unchanged |
| object whose `expansion_signals` is `null` | `["opt_out"]` |
| object whose `expansion_signals` is not a string array (object, number, mixed array) | replaced by `["opt_out"]` |
| object whose `expansion_signals` has 16 items and no `opt_out` | error |
| array, string, number or invalid JSON | error |

Every other key keeps its JSON value text, for example `12345678901234567890` stays the same literal. Key order and insignificant whitespace may change. Encoding uses `jsonx.Marshal` with HTML escaping off (research R5).

### State per routed message

```text
               ┌─ no match ───────────────────────────► forward original metadata
routed msg ──► E3
               └─ match ──► E4 ─┬─ ok ──► forward merged metadata, metric +1
                                └─ error ─► warn log (ids only) ─► forward original metadata
```

The decision is a pure function of `(text, metadata, phrases)`. A requeued event (router failure) produces the same result on every attempt.

## Named constants

| Name | Value | Meaning |
|------|-------|---------|
| `expansionSignalOptOut` | `"opt_out"` | The only token Mailroom writes |
| `maxExpansionSignals` | `16` | `nexus-ai` contract limit on `expansion_signals` length |

## Not persisted

- `msgs_msg.metadata` keeps what `courier` wrote.
- The in-memory `event` used for tickets, triggers and inbox handling keeps the original `Metadata`. Only a copy (`routed := *event`) carries the merged bytes into `requestToRouter`.
