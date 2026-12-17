# Contract: observability signals

Dashboards and alerts depend on these names, so they are part of the interface.

## Metric

| Name | Type | Labels | Incremented when |
|------|------|--------|------------------|
| `mr_expansion_opt_out_tagged_total` | Prometheus counter (`runtime/metrics`) | `orgId`: `global` always, plus the org ID for orgs listed in `MAILROOM_PROMETHEUS_MONITOR_ORGS` | a routed message matched an opt-out phrase and the forwarded metadata carries `opt_out` (merge succeeded, or the token was already present) |

Nothing is incremented for non-matching messages or for merge failures (the warning log below covers those).

## Log

| Level | Message | Fields | When |
|-------|---------|--------|------|
| `warning` | `unable to add opt_out expansion signal` | `org_id`, `msg_uuid`, `channel_uuid`, `error` | a matched message's metadata could not be merged; the original metadata is forwarded |

- `error` describes the shape only (for example `metadata is not a JSON object`, `expansion_signals is full`). It never quotes the input.
- No field holds message text, button payload, metadata, URN or contact name (Principles V and VI).
- Warning level does not reach Sentry: the `logrus_sentry` hook fires on error, fatal and panic.
- A successful match is not logged.
