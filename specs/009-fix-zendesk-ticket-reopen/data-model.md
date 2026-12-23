# Data Model: Fix Zendesk ticket reopen after close

No table, column, entity or persisted format is added or changed. This file records the state rules.

## Existing data used

| Data | Use |
|------|-----|
| `tickets_ticket.status` | `O` (open) or `C` (closed); decides whether a lookup is needed |
| `tickets_ticket.external_id` | Zendesk ticket ID; may be empty or non-numeric |
| `tickets_ticket.closed_on` | Must not change on a repeated final close |
| `tickets_ticketevent` | One row per close or reopen |
| `request_logs_httplog` | One row per status lookup that produced a trace |

## Zendesk status groups

| Group | Terms (any letter case) | Helper |
|-------|-------------------------|--------|
| Final | `closed`, `cerrado`, `fechado` | `zendeskStatusIsFinal` |
| Finished | Final group plus `solved`, `resuelto`, `resolvido` | `zendeskStatusIsClosed` |
| Active | Any other non-empty status returned by the lookup | none |

An empty status returned by the lookup counts as unknown.

## Channelback transitions

The message is delivered in every row.

| Mailroom ticket | Zendesk status | Lookup | Result | `reason` |
|-----------------|----------------|--------|--------|----------|
| Open | not checked | no | stays open | no decision log |
| Closed | active | yes | reopened, one reopened event | `zendesk_active` |
| Closed | finished | yes | stays closed | `zendesk_finished` |
| Closed | unknown: lookup failed or ticket absent | yes | stays closed | `status_unknown` |
| Closed | unknown: `external_id` empty or non-numeric | no | stays closed | `status_unknown` |

## Status webhook transitions

| Mailroom ticket | Webhook status | Result |
|-----------------|----------------|--------|
| Open | finished | closed, one closed event, one `ticket_closed` task |
| Closed | final | no write, no event, one Info log |
| Closed | `solved`, `resuelto`, `resolvido` | as today: `closed_on` updated and another closed event |
| Closed | `open`, `abierto`, `aberto` | reopened, as today |
| Any | other | no change, as today |
