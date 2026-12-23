# Contract: Zendesk callbacks

Request and response formats do not change. Only the effects described here do. The state rules are in [data-model.md](../data-model.md).

## `POST /mr/tickets/types/zendesk/channelback`

**Request** (form): `message`, `thread_id` (Mailroom ticket UUID), `recipient_id` and `metadata` (JSON with `ticketer` and `secret`) are required; `file_urls[]` and `parent_id` are optional.

| Status | When | Body |
|--------|------|------|
| 200 | Message created, whether or not the ticket was reopened | `{"external_id": "<msg id>", "allow_channelback": true}` |
| 400 | Invalid form or metadata, unknown ticket, file or send failure | `{"error": "..."}` |
| 401 | Wrong ticketer secret; no lookup, message or ticket change | `{"error": "ticketer secret mismatch"}` |
| 500 | The reopen failed | `{"error": "..."}` |

**Changed**: a closed ticket is reopened only when Zendesk reports an active status. A failed lookup does not change the response.

## `POST /mr/tickets/types/zendesk/webhook/{ticketer}`

**Request** (JSON, basic auth): `event` and `id` are required; `status` and `tags` are optional.

| Status | When | Body |
|--------|------|------|
| 200 | Processed, including a skipped final close | `{"status": "handled"}` |
| 200 | No matching ticket | `{"status": "ignored"}` |
| 400 | Invalid payload, or the close or reopen failed | `{"error": "..."}` |
| 401 | Wrong credentials | `{"status": "unauthorized"}` |
| 404 | Unknown ticketer | `{"error": "..."}` |

**Changed**: `Fechado` closes an open ticket. `Closed`, `Cerrado` or `Fechado` on a closed ticket has no effect and does not start the ticket-closed flow.

## Consumed: `GET https://{subdomain}.zendesk.com/api/v2/tickets/show_many.json?ids={id}`

Uses the ticketer's OAuth token. Mailroom reads only `tickets[].id` and `tickets[].status`:

```json
{"tickets": [{"id": 1234, "status": "solved"}]}
```

An error, a timeout, a missing ticket or an empty status is treated as unknown.
