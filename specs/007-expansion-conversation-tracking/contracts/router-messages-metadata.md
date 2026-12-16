# Contract: `nexus-ai` `POST /messages`, fields `metadata` and `msg_event.metadata`

**Direction**: Mailroom → `nexus-ai` (the router) | **Call site**: `requestToRouter` (`core/tasks/handler/worker.go`)
**Architecture contract**: `inbound-expansion-signals-delta` 1.0.0 (AD-009). Mailroom becomes a producer of the `opt_out` token.
**Version impact**: minor, additive, backward compatible.

## What changes

Only the two `metadata` fields of the request body. Every other field (`project_uuid`, `contact_urn`, `text`, `attachments`, `contact_fields`, `channel_uuid`, `channel_type`, `channel`, `contact_name`, `stream_support`, and every other `msg_event` field) is unchanged.

| Case | `metadata` sent | `msg_event.metadata` sent |
|------|-----------------|---------------------------|
| Message is not a request to leave | exactly the value `courier` enqueued (today's behavior) | same |
| Request to leave, merge succeeds | `courier`'s object with `"opt_out"` appended to `expansion_signals` (rules in [data-model.md](../data-model.md) E4) | same bytes as `metadata` |
| Request to leave, merge fails (metadata not an object, or 16 signals) | exactly the value `courier` enqueued | same |

Invariants the consumer can rely on:

- `metadata` and `msg_event.metadata` are always equal to each other.
- `expansion_signals`, when Mailroom writes it, is an array of unique strings with at most 16 items, each matching `^[a-z0-9_]{1,64}$`.
- Mailroom writes only `"opt_out"`. Every token `courier` sent (`ctwa`, `conversation_starter`, any future token) is kept, in its original order, before `opt_out`.
- Values of other keys keep their JSON text (no number rounding). Key order and whitespace inside `metadata` are not part of the contract.
- The request is the same on every delivery attempt of the same message, including requeued attempts.

## Examples

Typed request to leave, no metadata from `courier`:

```json
"metadata": {"expansion_signals": ["opt_out"]}
```

Click to WhatsApp conversation where the shopper writes `stop`:

```json
// enqueued by courier
"metadata": {"expansion_signals": ["ctwa"], "order_id": 12345678901234567890}
// sent to nexus-ai
"metadata": {"expansion_signals": ["ctwa", "opt_out"], "order_id": 12345678901234567890}
```

WhatsApp marketing button `Parar promoções`:

```json
"metadata": {"button": {"payload": "Parar promoções", "text": "Não quero mais"}, "expansion_signals": ["opt_out"]}
```

Conversation starter, non-matching text (pass-through, unchanged):

```json
"metadata": {"from_conversation_starter": true, "expansion_signals": ["conversation_starter"]}
```

## Compatibility

- **Old `nexus-ai`**: `MessageHTTPBody.metadata` is an untyped `Dict`, so the new key is accepted and ignored.
- **New `nexus-ai`, old Mailroom**: `expansion_signals` from `courier` arrives as today, and `opt_out` is absent. `nexus-ai` must tolerate that.
- **Rolling deploy**: old and new Mailroom instances can serve the same org at the same time. A message handled by an old instance simply has no `opt_out`.

## Not changed

- The `handler` queue `MsgEventType` payload from `courier`: decoded as raw JSON, as today.
- Ticketer `Forward(..., metadata, ...)`: receives `courier`'s original metadata.
- `msgs_msg.metadata`: not rewritten.
