# Quickstart: validate the Zendesk reopen fix

## Prerequisites

- Go 1.27
- PostgreSQL on `localhost:5432`, with the `mailroom_test` user and database restored from `mailroom_test.dump`
- Redis on `localhost:6379` and RabbitMQ on `localhost:5672`

The `Start PostgreSQL` and `Initialize database` steps in `.github/workflows/ci.yml` have the exact setup commands. The tests reset this database, so do not point them at one you want to keep.

## Run

```bash
gofmt -l services/tickets/zendesk
go vet ./services/tickets/zendesk/
go test ./services/tickets/zendesk/ -p=1 -count=1
go test ./... -p=1
```

`gofmt` must print nothing, and the other commands must pass.

## Scenarios to cover

| Scenario | Expected |
|----------|----------|
| `Fechado` webhook, open ticket (AC-1) | Ticket closed, one closed event |
| Channelback, closed ticket, Zendesk `solved` or `closed` (AC-2) | Message created, ticket stays closed, no reopened event |
| Channelback, closed ticket, Zendesk `open` or `pending` (AC-3) | Message created, ticket reopened, one reopened event |
| Channelback, closed ticket, 503, ticket absent, or no `external_id` (AC-4) | Message created, ticket stays closed |
| Any channelback to a closed ticket (AC-5) | One decision log, without message text |
| `Resolvido` then `Fechado`; same with `Closed` (AC-6) | One closed event and one `ticket_closed` task |
| Final close on a ticket seeded as closed (AC-6) | `closed_on` unchanged |
| Channelback, open ticket (AC-7) | Message created, no row in `request_logs_httplog` |
| Channelback, closed ticket, wrong secret | 401, no lookup, no message, ticket unchanged |
| Lookup with an expired token | New token absent from the stored HTTP log |
| Lookup client | 5 s deadline; shared client unchanged |

Response formats are in [contracts/zendesk-callbacks.md](./contracts/zendesk-callbacks.md), and test traps in [research.md](./research.md) (R7).

## Confirm the tests detect the bugs

Before the fix, the AC-1 and AC-2 tests must fail. With `fechado` added but no final-close guard, the AC-6 test must fail.

## After the deploy

Follow "Rollout and Rollback" in [spec.md](./spec.md). Run the sync route without `sync=true` first; applying it can send late CSAT surveys.
