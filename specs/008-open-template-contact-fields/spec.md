# Engineering Specification: Expose Referenced Contact Fields to `open_template`

**Repository**: mailroom — backend

**Feature Branch**: `008-open-template-contact-fields`

**Created**: 2026-12-16

**Status**: Draft

## Origin Without Product Spec

- Product Spec: none
- Problem: Partners cannot use a contact's custom field values in the `open_template` body of the generic ticketer. The template context is built from `OpenRequest`, whose `contact` object carries only `uuid`, `name`, `urn`, `urns` and `language`, so a template that references `.contact.fields.<key>` cannot be resolved.
- Acceptance criteria:
  1. When `open_template` references a contact field, the rendered Open request body contains that field's text value under the template's chosen key.
  2. A referenced field that the contact does not have, or has without a value, renders as `""`, never as `<no value>`.
  3. Only the keys the template references are present in the Open request. Other contact fields are not sent.
  4. When `open_template` is not configured, or references no contact field, the Open request body is byte-for-byte the same as today, with no `fields` key.
  5. `forward_template` and the Forward request do not receive contact fields. `MessageRequest`, `Forward` and its signature are unchanged.
  6. History payloads (`SendHistory`, `buildHistoryContact`, history templates) are unchanged.
  7. `services/tickets/generic/generic-ticketer-service.md` section 2.1.1 documents the new context, and `WENI-CHANGELOG.md` records the change under the release that ships it.
  8. `go test ./services/tickets/generic/...`, `go vet ./...`, `gofmt`, and the full pre-merge suite `go test ./... -p=1` pass.

## Scope in This Repository

**This repository implements**: the `contact.fields` template context for `open_template` in the generic ticketer: parse-time extraction of the referenced keys, population of those keys on the Open contact DTO, tests, and documentation.

**Out of scope here**: any change to `forward_template` or `MessageRequest`; sending all contact fields by default; history payloads; any change to the partner-side API contract beyond the optional `fields` object in the template context; schema changes.

**Depends on**: nothing outside this repository. The partner that consumes the rendered Open body must accept the new keys it chooses to reference. That is a partner-side choice and needs no platform change.

## Current State

- `services/tickets/generic/client.go:165` — `Contact` struct (`UUID`, `Name`, `URN`, `URNs`, `Language`). Used by `OpenRequest.Contact` and `HistoryRequest.Contact`. This feature adds an optional `Fields` member here.
- `services/tickets/generic/client.go` — `OpenRequest`, the body of `POST /v1/tickets`, and `openTicketRequest`. The payload is either the marshalled struct or the pre-rendered `json.RawMessage` from `open_template`.
- `services/tickets/generic/template.go:36` — `parseOpenTemplate`, which delegates to `parseNamedTemplate` (line 24) and so to `templateFuncs` (`json`, `toString`).
- `services/tickets/generic/template.go:105` — `renderRequestTemplate`. It marshals the request to JSON and unmarshals it into `map[string]interface{}`, so the template context is the JSON shape of the struct. An absent JSON key is absent from the context.
- `services/tickets/generic/template.go:121` — `renderOpenTemplate`. `executeTemplate` (near the end of the file) rejects empty and invalid-JSON output.
- `services/tickets/generic/service.go:125` — `service` struct. `openTemplate` is at line 135.
- `services/tickets/generic/service.go:148` — `NewService` parses `open_template` once, so a parse error fails the ticketer's creation with `invalid open_template`.
- `services/tickets/generic/service.go:308` — `Open`. The contact DTO is built at line 312. `contact.Fields()` is in memory on the session, so no DB access is needed.
- `services/tickets/generic/service.go:416` — `Forward`. It renders `forward_template` against `MessageRequest`, which has no `contact` key.
- `services/tickets/generic/history.go:143` — `buildHistoryContact` builds a separate `Contact` for history. It must not be changed.
- `services/tickets/generic/generic-ticketer-service.md:245` — section 2.1.1 "Custom payload with `open_template`".
- `services/tickets/generic/service_test.go:907` — `TestOpenWithTemplate`, the existing Open flow test through `svc.Open` with `httpx.NewMockRequestor`. `:1046` — `TestForwardWithTemplate`.
- `services/tickets/generic/template_test.go` — unit tests for parsing and rendering.
- Goflow session fixture (`test.CreateTestSession`, goflow `test/session.go`): the contact has `gender` = "Male" and `join_date`; `not_set` is a defined field with no value. Tests can use `gender` (present), `not_set` (defined, empty) and an undefined key such as `cpf` (absent).

**Contact field API (goflow v1.21.1, the version resolved by `go.mod`)**: `contact.Fields()` returns `flows.FieldValues`, which is `map[string]*flows.FieldValue`. It is not `map[string]*flows.Value` as the request states. `FieldValue` embeds `*Value`, so the text is `fv.Text.Native()`. An entry may be `nil` (field defined, no value), and a `FieldValue` with a nil embedded `Value` must also be treated as empty. `core/hooks/commit_field_changes.go:46` reads values the same way.

## Technical Approach

### Components Affected

| Component | Change | Why |
|-----------|--------|-----|
| `services/tickets/generic/client.go` (`Contact`) | modified | Add `Fields map[string]string` with `json:"fields,omitempty"`. Absent when empty, so the default contract is unchanged. |
| `services/tickets/generic/template.go` | modified | Add `contactFieldKeys(tmpl *template.Template) []string`, which walks the parse trees and returns the sorted, deduplicated referenced keys. |
| `services/tickets/generic/service.go` (`service`, `NewService`, `Open`) | modified | Store `openContactFields []string` at parse time. In `Open`, populate `contactDTO.Fields` for those keys only. |
| `services/tickets/generic/service_test.go` | modified | Open flow tests and the Forward regression test. |
| `services/tickets/generic/template_test.go` | modified | Key extraction unit tests. |
| `services/tickets/generic/generic-ticketer-service.md` | modified | Section 2.1.1 documents the new context. |
| `WENI-CHANGELOG.md` | modified | Entry under the release that ships the change. |

### Flow

1. **Configuration (`NewService`)**: `open_template` is parsed by `parseOpenTemplate`. Then `contactFieldKeys` walks the parse trees and stores the referenced keys on the service. A parse error still returns `invalid open_template`.
2. **Open (`Open`)**: the contact DTO is built as today. If `openContactFields` is empty, nothing else happens. Otherwise a `fields` map gets one entry per referenced key. The value is `fv.Text.Native()` when the field has a value, and `""` otherwise.
3. **Rendering**: `renderOpenTemplate` marshals `OpenRequest`. Because `fields` is non-empty whenever a key is referenced, it survives `omitempty` and is present in the context. `.contact.fields.<key>` and `index .contact.fields "<key>"` resolve against it.
4. **Validation and send**: `executeTemplate` validates the JSON, then the body is sent as today. The request uses the same route, headers, idempotency key and retry policy.
5. **Forward and history**: no change. The Forward template context has no `contact` key. Referencing `.contact.fields` in `forward_template` therefore fails at render time, as it does today, and no HTTP call is made.

**Key extraction rules (`contactFieldKeys`)**: the walker visits every tree in `tmpl.Templates()`, so `{{define}}` blocks are included. Recursion covers `ListNode`, `ActionNode`, `IfNode`, `RangeNode`, `WithNode` (`Pipe`, `List`, and `ElseList`), `TemplateNode` (`Pipe`), `PipeNode` (`Cmds`, including nested `PipeNode` inside `CommandNode.Args`), `CommandNode` (`Args`), and `ChainNode` (`Node`). A key is collected from:

- a `FieldNode` with Ident `["contact", "fields", "<key>"]`, or a `VariableNode` with Ident `["$", "contact", "fields", "<key>"]` (the `$` form is needed inside `range` and `with`);
- a `CommandNode` whose arguments are the identifier `index`, a `FieldNode` or `VariableNode` for `contact.fields` (in either form), and a non-empty `StringNode`, for example `index .contact.fields "data-nascimento"` (an empty string key `""` is ignored).

Everything else is ignored, including a bare `.contact.fields` with no key.

### Rejected Alternatives

- **Build the template context explicitly (a separate map instead of the JSON round trip)**: rejected. It duplicates the `OpenRequest` shape and creates a second context that can drift. The JSON round trip already defines the context, and only one optional key is added.
- **Always send `fields`, even empty**: rejected. It would change the default contract, which must stay byte-for-byte identical. `omitempty` plus "populate only when referenced" keeps both guarantees.
- **Send all contact fields when `open_template` is set**: rejected by the request (only referenced keys). It would also leak data the partner has not asked for.
- **Resolve values lazily at render time with a template function (for example `field "cpf"`)**: rejected. It changes the template function set and the context contract, and it needs the session inside the renderer. Parse-time extraction keeps the renderer pure.
- **Add a DB query in `Open` to load fields**: rejected by the request. `contact.Fields()` is already in memory on the session.
- **Reject a bare `.contact.fields` reference at parse time**: rejected. A bare reference renders `null` today (`{{json .contact.fields}}`) and a valid template that uses it must keep working (Principle VII). It stays `null` when no key is referenced, and only referenced keys are populated when some are.

## Contracts

| Interface | Change | Version impact | Backward compatible |
|-----------|--------|----------------|---------------------|
| Rendered `open_template` context (`.contact`) | modified: optional `fields` object, present only when the template references a contact field | minor | yes. Templates that do not reference contact fields are unchanged. |
| `Contact` Go struct (`client.go`) | modified: optional `Fields` member | minor | yes. The default JSON omits it. |
| `forward_template`, `MessageRequest`, `Forward` | unchanged | none | yes |
| History payloads and history templates | unchanged | none | yes |

## Data Model and Migrations

No persisted state is added or changed. No schema change. Nothing is stored; the referenced keys are derived from the ticketer's `open_template` config at `NewService` time.

**Migrations**: none. The previously deployed version keeps working against the same data. See Rollout for the rollback ordering that does matter.

## Non-Functional Requirements

### Peak Load

This feature does not add or change a load path: no new HTTP call, no new query, no new queue work. Per `Open` call it adds at most `k` in-memory map lookups, where `k` is the number of distinct referenced keys, which is bounded by the size of the template. The peak Open rate is not restated here, because the Principle XI peak declaration applies to features that add or change a load path.

### Observability

- No new log lines. Mailroom's structured logs must not carry field values (Principle V), and none are added.
- The Open HTTP trace is recorded through `logHTTP` with `flows.NewHTTPLog(trace, ..., s.redactor)`. That trace contains the rendered request body. Once a template references a field, the body includes that field's value. Today the body already includes the contact name and URN. The redactor masks only the API token, webhook secret and refresh credentials. The decision to keep values as sent is recorded in Open Questions, item 1.
- Correlation: unchanged. The `X-Request-Id` header and the ticket UUID in the body are unchanged.

### Failure Handling

- **External dependency**: the Open call to the partner. Its timeout, retry configuration and `httpx` behavior are unchanged. No new external call is introduced.
- **Field lookup**: in memory, cannot fail. A `nil` entry or an absent key yields `""`. A `FieldValue` whose embedded `Value` is nil is also treated as empty, so the code never dereferences a nil pointer.
- **Rendering error**: returned as `error rendering open_template` before any HTTP call, as today.
- **Invalid JSON after rendering**: `executeTemplate` rejects it. A value containing a quote or a control character inside a string literal of the template can make the output invalid. That fails closed with no HTTP call. The docs recommend `{{json ...}}` for this reason.
- **Error text**: errors wrap the template or HTTP error without including field values.
- **Retry policy**: unchanged. Open is idempotent through `Idempotency-Key: open-<ticket_uuid>`, and that behavior does not change.

### Security and Authorization

- **Trust boundary**: the field values originate from contacts, which can be set by flows and inbound messages. They are external input that reaches a partner payload. This is the same trust level as the existing `.body` and `.contact.name`.
- **Template source**: values are data, not template source. They are never parsed as template code, so no template injection is possible.
- **Structural injection**: a value interpolated as raw text inside a JSON string can break the structure, for example by inserting a `"` followed by additional keys. This is a property of the existing text-based `open_template` and is not introduced here. Mitigation: the documentation mandates `{{json .contact.fields.<key>}}` for any value placed in JSON, and `executeTemplate` still validates the output as JSON.
- **Authorization**: this is a platform-initiated call with no HTTP endpoint. The contact is the one in the session being opened, so the values belong to the same org and contact as the ticket. No cross-org data is reachable.
- **Secrets**: none added. The redactor is unchanged.
- **Data minimization**: only referenced keys are populated, so an unreferenced field never leaves Mailroom through this path.

## Test Strategy

| Success / acceptance criterion | How this repository proves it |
|--------------------------------|-------------------------------|
| 1. Referenced field value appears in the rendered Open body | `service_test.go`: `TestOpenWithTemplateContactFields` with `{{.contact.fields.gender}}`, asserting the body contains `"Male"`. A second case uses `index .contact.fields "gender"`. |
| 2. Missing or empty field renders `""` | `service_test.go`: template references `cpf` (undefined) and `not_set` (defined, no value). The body contains `""` and does not contain `<no value>`. |
| 3. Only referenced keys are sent | `service_test.go`: template references `gender` only. The body contains `gender` and does not contain `join_date`, even though the contact has it. |
| 4. Default contract unchanged | `service_test.go`: existing `TestOpenWithTemplate` plus a new case with no contact-field reference, asserting the body has no `"fields"` key. `TestOpenAndForward` default payload assertions still pass. |
| 5. Forward receives no contact fields | `service_test.go`: `TestForwardTemplateDoesNotReceiveContactFields`. A `forward_template` that references `.contact.fields.gender` fails with `error rendering forward_template` and makes no HTTP call. A `forward_template` without contact-field references renders as before. |
| 6. History unchanged | existing `TestSendHistoryWithTemplate` and history tests pass unmodified. |
| 7. Documentation and changelog | reviewed in the PR; section 2.1.1 and the changelog entry are required before merge (Principle XXI). |
| 8. Suite passes | `go test ./services/tickets/generic/... -p=1`, `go vet ./...`, `gofmt`, and the full pre-merge suite `go test ./... -p=1`. |

**Extraction unit tests** (`template_test.go`): `.contact.fields.x`, `$.contact.fields.x`, `index .contact.fields "x-y"`, keys inside `{{if}}`, `{{range}}`, `{{with}}`, a `{{define}}` block, a pipeline argument (`{{.contact.fields.x | toString}}`), a template with no contact fields (empty result), a bare `.contact.fields` (empty result), and invalid templates still returning `invalid open_template`. Output is sorted and deduplicated.

**Flow coverage**: the complete Open use case, from `svc.Open` through template rendering, `httpx` mock, and the returned external ID, with the request body asserted. Forward: `svc.Forward` through `forward_template` rendering and the error path.

**Failure paths covered**: render error for a `forward_template` referencing contact fields; invalid JSON after Open rendering (fails before HTTP, existing behavior); a missing field (renders `""`, not an error).

**Stubbed at the boundary**: the partner HTTP endpoint through `httpx.NewMockRequestor`, as the existing Open and Forward tests do. Contact fields come from the goflow test session fixture, not a live database.

**Constitution check on tests**: the tests exercise the real text/template execution and the real goflow session, so they do not mock the subject under test (Principle XIII).

## Rollout and Rollback

- **Single PR**, expected well under 2,000 changed lines (Principle I). Commits follow Conventional Commits (Principle XX), for example `feat: expose referenced contact fields to open_template`, `test: ...`, `docs: ...`.
- **Release**: additive contract change, so a minor version (Principle VII and XXI). The changelog entry goes at the top of `WENI-CHANGELOG.md` under the release that ships it.
- **Enablement**: opt-in per ticketer. Partners start referencing fields only after the release is deployed. No feature flag is needed.
- **Rollback ordering**: once a ticketer's `open_template` references `.contact.fields`, rolling back the code makes that template fail to render. Before rolling back, the partner or operator must remove those references from the config. Rollback is otherwise safe: no data was written.

## Constitution Alignment

Checked against `.specify/memory/constitution.md` (version 2.0.0).

| Principle | How this spec complies | Exception + justification |
|-----------|------------------------|---------------------------|
| I. Version Control and Review | Single PR under 2,000 changed lines, merged through review and CI | none |
| II. Security and Secrets | No secrets added; no config keys added | none |
| III. Never Trust the Client | Field values are external input. They are data, not template source, and the rendered output is validated as JSON before sending. Only referenced keys leave the platform. | Values are interpolated as text into operator-written JSON templates, the same as `.body` and `.contact.name`. Structural injection is bounded to the partner payload of the same contact and mitigated by the mandated `{{json ...}}` docs. Changing this to automatic escaping would change the existing template semantics and is out of scope. |
| IV. Explicit, Scoped Authorization | No endpoint is added. The values come from the session's own contact, so the org scope of the ticket is preserved. | none |
| V. Observability | No new logs. No values in Mailroom logs. | The Open HTTP trace, recorded through `logHTTP`, includes the rendered body and so the referenced values. This matches the existing contact name and URN in that trace. Decided: kept as sent (Open Questions, item 1). |
| VI. Diagnosable Errors | Errors wrap the template or HTTP error without field values. Identifiers remain UUIDs. | none |
| VII. Versioned Contracts | Additive, optional `fields`. Default body unchanged. Minor version. Consumers opt in. | none |
| VIII. Fail Gracefully and Predictably | No new external call. Render and parse errors are returned explicitly. Nil `FieldValue` and `Value` are handled. | none |
| IX. Backward-Compatible Data Evolution | No schema change. Rollback ordering is documented. | none |
| X. Bounded Retry Over REST | No change to the retry policy. Open stays idempotent through its existing key. | none |
| XI. Scalability and Peak Load | Stateless. Referenced keys are derived from config and not cached across requests. No new load path. | none |
| XII. Tests Exercise Flows | Open and Forward flow tests through the service entry points, with success, render-error and refusal-style paths. | none |
| XIII. Verification Integrity | Real template execution and real goflow session. Only the partner HTTP boundary is stubbed. | none |
| XIV. Code Clarity and Language | English identifiers and comments. Comments explain why, for example why `fields` is populated only when referenced. | none |
| XV. Explicit Over Clever | Named constants for the context path segments (`contact`, `fields`) and the `index` function name. | none |
| XVI. Proportional Design | The JSON round trip is reused. Only one optional field is added. Parse-time extraction is simple. | none |
| XVII. Contained Changes | History, Forward, `MessageRequest` and response templates are not touched. No refactor rides along. | none |
| XVIII. Specification Traceability | Origin block opens this spec, in the required format. | none |
| XIX. No Silent Divergence | Not applicable: no Product Spec. | none |
| XX. Commit Messages | Conventional Commits, atomic commits, imperative descriptions under 50 characters. | none |
| XXI. Changelog Maintenance | `WENI-CHANGELOG.md` entry under the shipping release. | none |

## Implementation Decisions

- **Referenced keys are computed once in `NewService`**: the walk runs over the parsed template, so there is no per-request parsing and no per-request allocation of the key list. The result is stored on the service as `openContactFields []string`, sorted and deduplicated for deterministic output.
- **`fields` is populated only when at least one key is referenced**: `omitempty` then keeps the default body unchanged, and a referenced key is always present in the context, so `.contact.fields.<key>` never fails on a nil intermediate value. This resolves the `omitempty` concern in the request.
- **Value source is `fv.Text.Native()`**: the text representation is what users see for the field. Location and number fields expose their text, not a parsed form, which keeps the partner contract to plain strings.
- **Every referenced key is always present**: a key with no value or no field definition is written as `""`. Absence and emptiness are indistinguishable to the template by design, which matches the request.
- **The walker covers `tmpl.Templates()`**: this includes `{{define}}` blocks, which can be invoked with `{{template}}` and can reference contact fields. Walking every associated tree is simpler than resolving invocation names and stays correct.
- **Recognized forms are the two in the request, plus `$`**: `$.contact.fields.<key>` is added because `.` rebinds inside `range` and `with`, and the root must be reachable there.
- **Unsupported forms are not resolved**: dynamic lookups (`index .contact.fields $k` with a variable key), aliasing through a variable (`$f := .contact.fields` then `$f.cpf`), and a `with` over `.contact` are not detected, so their keys are never populated. Depending on the form, such a reference either fails to execute (nil intermediate) or renders `<no value>` when some other key is populated. The docs state that keys must be written literally in one of the recognized forms. A bare `.contact.fields` renders `null` when nothing is referenced, as it does today.
- **Documentation example uses `json` for values placed in JSON**: the docs show `"cpf": {{json .contact.fields.cpf}}` as the recommended form, because it produces a valid quoted string. The `{{.contact.fields.<key>}}` form is shown inside a JSON string, with the same warning as the existing `.body` example.
- **Tests use goflow fixture values**: `gender` ("Male"), `not_set` (defined without value) and `cpf` (undefined). The fixture is the single source for the test data.
- **Named constants**: `contact`, `fields` and `index` are named constants in `template.go`, so the walker's matching rules are defined once.
- **Open HTTP trace keeps referenced values as sent**: the trace is handled like the existing contact name and URN in it. No value-based masking is added. The redactor is unchanged. Rationale: masking requires value-based redaction of the rendered body, which is brittle and adds a second rendering path. The org's trace retention is the control for this data.
- **Redaction policy does not extend to field values**: the `urns` policy keeps replacing only the contact name, and field values are sent as configured. The request defines the field contract, and the policy's stated purpose is identity in the name and URNs.

## Divergences

Not applicable: there is no Product Spec, so nothing is inherited and nothing can diverge.

## Open Questions

Resolved:

1. **Open HTTP trace**: referenced field values stay in the trace exactly as sent, the same as the contact name and URN. No value-based masking is added. Decided by the developer.
2. **Redaction policy**: the org redaction policy keeps governing only the contact name and URNs (`service.go:320`). Referenced field values are sent as configured, including under the `urns` policy. Decided by the developer.
