# Data Model: Expose Referenced Contact Fields to `open_template`

**Feature**: `specs/008-open-template-contact-fields/spec.md`  
**Date**: 2026-12-16

No database tables, columns, or Redis/queue schemas are added or modified. All data structures are in-memory Go types in `services/tickets/generic`.

## Entities

### `Contact` (`services/tickets/generic/client.go`)

DTO serialized inside `OpenRequest.Contact` and `HistoryRequest.Contact`.

| Field | Go Type | JSON Tag | Rules |
|-------|---------|----------|-------|
| `UUID` | `string` | `json:"uuid"` | Existing; contact UUID |
| `Name` | `string` | `json:"name,omitempty"` | Existing; anonymized to contact ID under `RedactionPolicyURNs` |
| `URN` | `string` | `json:"urn"` | Existing; preferred or first URN |
| `URNs` | `[]string` | `json:"urns,omitempty"` | Existing; all contact URNs |
| `Language` | `string` | `json:"language,omitempty"` | Existing; contact language code |
| `Fields` | `map[string]string` | `json:"fields,omitempty"` | **Added**. `nil` unless `open_template` references at least one contact field. When non-nil, contains **only** the keys in `service.openContactFields`, each mapped to `fv.Text.Native()` or `""` when absent/empty. Never populated in `buildHistoryContact` or `Forward`. |

### `service` (`services/tickets/generic/service.go`)

In-memory ticketer service instance created per ticketer config in `NewService`.

| Field | Go Type | Rules |
|-------|---------|-------|
| `openTemplate` | `*template.Template` | Existing; parsed from `config["open_template"]` |
| `openContactFields` | `[]string` | **Added**. Derived once in `NewService` by `contactFieldKeys(openTmpl)`. Sorted, deduplicated list of contact field keys referenced under `.contact.fields` / `$.contact.fields`. `nil`/empty when `openTemplate == nil` or no contact fields are referenced. Immutable after construction. |

## State Transitions

None. `openContactFields` is computed once at `NewService` construction time and read-only during `Open`. `Contact.Fields` is ephemeral per `Open` invocation.

## Validation Rules

- `open_template` syntax validation happens in `parseOpenTemplate` during `NewService`; invalid templates still return an error wrapping `invalid open_template`.
- Rendered output validation happens in `executeTemplate` during `Open`; empty or invalid JSON output still fails before any outbound HTTP call.
- Nil safety on contact field lookup: `fv := contactFields[key]`; if `fv != nil && fv.Value != nil`, value is `fv.Text.Native()`, else `""`.
