# Implementation Plan: Expose Referenced Contact Fields to `open_template`

**Branch**: `008-open-template-contact-fields` | **Date**: 2026-12-16 | **Spec**: [spec.md](spec.md)

**Input**: Feature specification from `specs/008-open-template-contact-fields/spec.md`

## Summary

Expose only the contact custom fields referenced by `open_template` (via `.contact.fields.<key>`, `$.contact.fields.<key>`, `index .contact.fields "<key>"`, or `index $.contact.fields "<key>"`) in the generic ticketer's `Open` request template context. Keys are extracted once at `NewService` time by walking the Go `text/template/parse` AST, populated in `service.Open` from `session.Contact().Fields()` (with `""` for missing/unset values), and omitted completely when unreferenced so the default contract, `forward_template`, and history payloads stay unchanged.

## Technical Context

**Language/Version**: Go 1.27 (`go1.27.5` installed; `go.mod` module `github.com/nyaruka/mailroom`)

**Primary Dependencies**: Standard library (`text/template`, `text/template/parse`, `sort`, `encoding/json`), `github.com/weni-ai/goflow` v1.21.1 (via `replace` for `github.com/nyaruka/goflow`), `github.com/nyaruka/gocommon`, `github.com/pkg/errors`, `github.com/stretchr/testify`

**Storage**: N/A (in-memory only; contact fields are already loaded on `flows.Session`)

**Testing**: `go test ./services/tickets/generic/...` (hermetic with `httpx.NewMockRequestor` and `goflow/test.CreateTestSession`); full CI gate `go test ./... -p=1`, `go vet`, `gofmt`

**Target Platform**: Linux server (Mailroom worker service)

**Project Type**: Backend service (Go)

**Performance Goals**: Zero additional DB queries or network calls; at most \(k\) in-memory map lookups per `Open` call where \(k\) is the number of distinct referenced keys in `open_template`

**Constraints**: Must not alter default `OpenRequest` JSON, `forward_template` / `MessageRequest` / `Forward`, or history payloads; must render `""` (never `<no value>`) for absent/unset referenced fields; PR must stay well under 2,000 changed lines

**Scale/Scope**: Single package (`services/tickets/generic`) plus `WENI-CHANGELOG.md` (~7 files modified)

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Principle | Pre-Design Status | Post-Design Status | Notes |
|-----------|-------------------|--------------------|-------|
| I. Version Control and Review | PASS | PASS | Single PR << 2,000 lines; requires review + green CI |
| II. Security and Secrets | PASS | PASS | No secrets or credentials added |
| III. Never Trust the Client | PASS (justified) | PASS (justified) | Values are data, not template source; output validated as JSON; docs mandate `{{json ...}}` (existing text-template trade-off documented in `spec.md`) |
| IV. Explicit, Scoped Authorization | PASS | PASS | No new HTTP endpoint; fields read from the session's own contact (org-scoped) |
| V. Observability | PASS (justified) | PASS (justified) | No new logs; Open HTTP trace keeps rendered body as sent per developer decision in `spec.md` |
| VI. Diagnosable Errors | PASS | PASS | Errors wrap template/HTTP errors without field values |
| VII. Versioned Contracts | PASS | PASS | Minor additive optional `fields` object; backward compatible |
| VIII. Fail Gracefully and Predictably | PASS | PASS | Nil-safe `FieldValue` and embedded `Value` handling; render errors fail before HTTP |
| IX. Backward-Compatible Data Evolution | PASS | PASS | No schema or persisted data changes |
| X. Bounded Retry Over REST | PASS | PASS | Existing Open retry and `Idempotency-Key` unchanged |
| XI. Scalability and Peak Load | PASS | PASS | Stateless; `openContactFields` derived from config at service init; no new load path |
| XII. Tests Exercise Flows | PASS | PASS | Flow tests via `svc.Open` and `svc.Forward` plus unit tests for AST extraction |
| XIII. Verification Integrity | PASS | PASS | Real `text/template` execution and real `goflow` session; only HTTP boundary stubbed |
| XIV. Code Clarity and Language | PASS | PASS | English code, comments, and docs |
| XV. Explicit Over Clever | PASS | PASS | Named constants for `"contact"`, `"fields"`, `"index"` |
| XVI. Proportional Design | PASS | PASS | Reuses existing JSON round-trip and adds one optional field |
| XVII. Contained Changes | PASS | PASS | Strictly scoped to `services/tickets/generic` and `WENI-CHANGELOG.md` |
| XVIII. Specification Traceability | PASS | PASS | `spec.md` opens with `Origin Without Product Spec` |
| XIX. No Silent Divergence | N/A | N/A | No Product Spec |
| XX. Commit Messages | PASS | PASS | Atomic Conventional Commits under 50 chars |
| XXI. Changelog Maintenance | PASS | PASS | `WENI-CHANGELOG.md` updated under shipping release |

**Gate result**: PASS (no unjustified violations).

## Project Structure

### Documentation (this feature)

```text
specs/008-open-template-contact-fields/
├── spec.md                              # Engineering spec
├── checklists/
│   └── requirements.md                  # Spec quality checklist
├── plan.md                              # This file
├── research.md                          # Phase 0 research findings
├── data-model.md                        # Phase 1 in-memory DTO & service state
├── quickstart.md                        # Phase 1 validation guide
├── contracts/
│   └── open-template-context.md         # Phase 1 open_template context contract
└── tasks.md                             # Phase 2 output (/speckit-tasks)
```

### Source Code (repository root)

```text
services/tickets/generic/
├── client.go                            # Add Fields map[string]string `json:"fields,omitempty"` to Contact
├── template.go                          # Add contactFieldKeys AST walker + named constants
├── template_test.go                     # Unit tests for key extraction & render behavior
├── service.go                           # Store openContactFields in service; populate in Open
├── service_test.go                      # Open flow tests + Forward regression test
└── generic-ticketer-service.md          # Update §2.1.1 with contact.fields docs

WENI-CHANGELOG.md                        # Add entry under the shipping release
```

**Structure Decision**: Changes stay entirely inside Mailroom's existing `services/tickets/generic` package and top-level `WENI-CHANGELOG.md`, matching Mailroom's flat package layout and Principle XVII (Contained Changes).

## Complexity Tracking

No constitution violations to track.

## Inherited Context

- Product Spec: none
- Engineering Spec: `specs/008-open-template-contact-fields/spec.md`

## Delivery Sequence

1. **DTO update (`client.go`)** — Add `Fields map[string]string` (`json:"fields,omitempty"`) to `Contact` so `service.go` and tests can reference it.
2. **AST key extraction (`template.go` + `template_test.go`)** — Implement `contactFieldKeys` with named constants (`"contact"`, `"fields"`, `"index"`), handling `FieldNode`, `VariableNode` (`$`), `CommandNode` (`index`), and recursive node traversal across `tmpl.Templates()`. Verify with unit tests (including invalid templates and empty/bare cases).
3. **Service wiring (`service.go` + `service_test.go`)** — Store `openContactFields` in `service` during `NewService`, populate `contactDTO.Fields` in `Open` using `fv.Text.Native()` with `""` fallback, and add Open flow tests (present, missing/unset, unreferenced exclusion, default/no-field unchanged) plus the Forward regression test.
4. **Documentation & Changelog (`generic-ticketer-service.md`, `WENI-CHANGELOG.md`)** — Document `contact.fields` in section 2.1.1 (both dot and `index` syntax, `{{json ...}}` recommendation, empty-string fallback, Forward exclusion) and add the `WENI-CHANGELOG.md` entry.
5. **Verification** — Run `gofmt -l services/tickets/generic/`, `go vet ./...`, `go test -v ./services/tickets/generic/...`, and the full pre-merge suite `go test ./... -p=1`.

**Cross-repository coordination**: none.

## Peak Load Plan

- **Declared peak**: None — per `spec.md`, this feature does not add or change a load path (no new HTTP calls, DB queries, or queue work).
- **How this plan sustains it**: Stateless per-request in-memory lookups bounded by the number of keys referenced in `open_template`; `openContactFields` is computed once at `NewService` initialization.
- **How it is verified**: Code inspection and unit/flow tests confirming zero extra DB/HTTP calls during `Open`.

## Observability Plan

- **Structured logs added**: None (field values must not be logged per Principle V).
- **Correlation identifier**: Unchanged (`X-Request-Id` header and `ticket_id` UUID).
- **Error reports**: Existing wrapped errors (`invalid open_template`, `error rendering open_template`) contain no field values.
- **Signals watched after rollout**: Existing Open HTTP error rate and `error rendering open_template` failures for ticketers that opt in to `.contact.fields`.

## Rollout and Rollback Plan

- **Rollout**: Direct deploy via a single PR and minor release tag; opt-in per ticketer by adding `.contact.fields` references to `open_template`.
- **Backward compatibility window**: Full backward compatibility for all existing ticketer configs (with or without `open_template`).
- **Rollback**: Remove `.contact.fields` references from any ticketer's `open_template` config before reverting the binary, since the previous version does not populate `contact.fields`.
- **Migration reversibility**: N/A (no schema or persisted data changes).
