# Tasks: Expose Referenced Contact Fields to `open_template`

**Input**: Design documents from `specs/008-open-template-contact-fields/`
**Prerequisites**: `plan.md` (required), `spec.md` (required), `research.md`, `data-model.md`, `contracts/open-template-context.md`, `quickstart.md`

**Tests**: Explicitly requested in `spec.md` (Test Strategy) and required by Constitution Principles XII & XIII.

**Organization**: Tasks are grouped by user story / acceptance slice so each increment is independently testable.

## Format: `[ID] [P?] [Story] Description`

- **[P]**: Can run in parallel (different files, no dependencies on incomplete tasks)
- **[Story]**: User story label (`[US1]`, `[US2]`) — omitted on Setup, Foundational, and Polish phases
- Exact file paths included in every task

---

## Phase 1: Setup

**Purpose**: Verify baseline health of `services/tickets/generic` before making changes

- [X] T001 Run baseline package tests `go test ./services/tickets/generic/...` to confirm existing tests pass before edits

---

## Phase 2: Foundational (Blocking Prerequisites)

**Purpose**: Core DTO and AST extraction primitives required before wiring `service.Open` or running story tests

**⚠️ CRITICAL**: Complete T002 and T003 before starting Phase 3

- [X] T002 [P] Add `Fields map[string]string` with JSON tag `` `json:"fields,omitempty"` `` to `Contact` struct in `services/tickets/generic/client.go` (must remain `nil` when unreferenced so `omitempty` omits `"fields"` from default and history JSON; never populated in `buildHistoryContact` or `Forward`)
- [X] T003 [P] Add named constants (`"contact"`, `"fields"`, `"index"`) and `contactFieldKeys(tmpl *template.Template) []string` AST walker using `text/template/parse` in `services/tickets/generic/template.go` — walk every tree in `tmpl.Templates()` (when `t.Tree != nil && t.Tree.Root != nil`), recursing through `ListNode`, `ActionNode`, `IfNode`, `RangeNode`, `WithNode` (`Pipe`, `List`, `ElseList`), `TemplateNode` (`Pipe`), `PipeNode` (`Cmds`), `CommandNode` (`Args`), and `ChainNode` (`Node`); collect keys from `*parse.FieldNode` (`["contact", "fields", "<key>"]`), `*parse.VariableNode` (`["$", "contact", "fields", "<key>"]`), and `*parse.CommandNode` (`index` + `.contact.fields`/`$.contact.fields` + non-empty `*parse.StringNode`, ignoring `""`); return sorted, deduplicated `[]string` (`nil` when empty)

**Checkpoint**: `Contact.Fields` and `contactFieldKeys` compile and are ready for unit testing and service integration

---

## Phase 3: User Story 1 — Expose Referenced Contact Fields to `open_template` (Priority: P1) 🎯 MVP

**Goal**: Partners configuring `open_template` can reference contact custom fields via `.contact.fields.<key>`, `$.contact.fields.<key>`, `index .contact.fields "<key>"`, or `index $.contact.fields "<key>"`; only referenced keys are populated, and missing/unset fields render as `""` (never `<no value>`). (Covers Acceptance Criteria 1, 2, 3)

**Independent Test**: `go test -v -run 'TestParseOpenTemplate|TestContactFieldKeys|TestOpenWithTemplateContactFields' ./services/tickets/generic/...` passes, proving AST extraction, present-field rendering, empty-string fallback for missing/unset fields, and exclusion of unreferenced fields.

### Tests for User Story 1

- [X] T004 [P] [US1] Add unit tests for `contactFieldKeys` in `services/tickets/generic/template_test.go` covering: `.contact.fields.x`, `$.contact.fields.x`, `index .contact.fields "x-y"`, `index $.contact.fields "x-y"`, empty key `index .contact.fields ""` (ignored / empty result), keys inside `{{if}}`/`{{else}}`, `{{range}}`, `{{with}}`, `{{define}}`/`{{template}}`, pipelines (`{{.contact.fields.x | toString}}`), parenthesized sub-expressions (`{{json (index .contact.fields "x-y")}}`), deduplication + alphabetical sorting, bare `.contact.fields` (empty result), templates with no contact fields (empty result), and confirming invalid templates still fail with `invalid open_template`
- [X] T005 [P] [US1] Add Open flow tests in `services/tickets/generic/service_test.go` (`TestOpenWithTemplateContactFields`) exercising `svc.Open` through `httpx.NewMockRequestor` and `test.CreateTestSession`: (a) referenced field present on contact (`gender` via dot, `index`, and `{{json .contact.fields.gender}}` syntax) renders `"Male"`; (b) referenced undefined field (`cpf`), defined-but-unset field (`not_set`, `nil` `*FieldValue`), and a non-nil `*flows.FieldValue` with `Value == nil` render `""` and never `<no value>`; (c) unreferenced contact field (`join_date`) is not present in the outbound request body

### Implementation for User Story 1

- [X] T006 [US1] Store `openContactFields []string` on `service` struct and populate it via `contactFieldKeys(openTmpl)` inside `NewService` in `services/tickets/generic/service.go`
- [X] T007 [US1] Populate `contactDTO.Fields` in `service.Open` in `services/tickets/generic/service.go` when `len(s.openContactFields) > 0`: allocate `make(map[string]string, len(s.openContactFields))`, look up each key in `contact.Fields()`, set `fv.Text.Native()` when `fv != nil && fv.Value != nil` else `""`, and assign `contactDTO.Fields = fields` (leave `nil` when `len(s.openContactFields) == 0`)

**Checkpoint**: User Story 1 is fully functional and independently testable (MVP)

---

## Phase 4: User Story 2 — Preserve Default Contract, Forward Isolation, and History Payloads (Priority: P2)

**Goal**: Confirm zero regression to the default Open payload, `open_template` without contact-field references, `forward_template` / `Forward` / `MessageRequest`, and history payloads. (Covers Acceptance Criteria 4, 5, 6)

**Independent Test**: `go test -v -run 'TestOpenAndForward|TestOpenWithTemplate|TestForward.*|TestSendHistory.*' ./services/tickets/generic/...` passes with no `"fields"` key on non-referencing Open requests and no `contact.fields` exposed to `forward_template`.

### Tests for User Story 2

- [X] T008 [P] [US2] Add Open default-contract assertion in `services/tickets/generic/service_test.go` verifying that when `open_template` references no contact fields (and when `open_template` is unset), the rendered/default outbound request body contains no `"fields"` key (e.g. `{{json .contact}}` omits `"fields"`)
- [X] T009 [US2] Add Forward regression test `TestForwardTemplateDoesNotReceiveContactFields` in `services/tickets/generic/service_test.go` asserting that a `forward_template` referencing `.contact.fields.gender` fails with `error rendering forward_template` and makes no HTTP call, while a `forward_template` without contact-field references renders as before and `MessageRequest`/`Forward` behavior is unchanged

**Checkpoint**: Both User Story 1 and User Story 2 pass independently; `Forward`, `MessageRequest`, and `history.go` remain untouched

---

## Phase 5: Polish & Cross-Cutting Concerns

**Purpose**: Documentation, changelog, formatting, static analysis, and final verification (Covers Acceptance Criteria 7, 8)

- [X] T010 [P] Update section 2.1.1 ("Custom payload with `open_template`") in `services/tickets/generic/generic-ticketer-service.md` to document: `.contact.fields` availability, only referenced keys are sent, missing/unset values render as `""`, `{{.contact.fields.<key>}}` / `{{index .contact.fields "<key>"}}` / `{{json ...}}` recommendation, literal-key requirement, and that `forward_template` does not receive contact fields
- [X] T011 [P] Add a `feat:` entry under the next minor release section at the top of `WENI-CHANGELOG.md` describing exposure of referenced contact fields to `open_template` in the generic ticketer
- [X] T012 Run `gofmt -l services/tickets/generic/`, `go vet ./...`, `go test -v ./services/tickets/generic/...`, and the full pre-merge suite `go test ./... -p=1` (with local PostgreSQL `mailroom_test`, Redis, and RabbitMQ running per `specs/008-open-template-contact-fields/quickstart.md`) and confirm all checks pass

---

## Dependencies & Execution Order

### Phase Dependencies

- **Phase 1 (Setup)**: No dependencies — run immediately
- **Phase 2 (Foundational)**: Depends on Phase 1 — **blocks** Phase 3 and Phase 4
- **Phase 3 (US1 — MVP)**: Depends on Phase 2 (`T002`, `T003`)
  - `T004` can run in parallel with `T006`/`T007` (different files)
  - `T005` depends on `T006` → `T007` to pass (can be written first for TDD red-green)
- **Phase 4 (US2)**: Depends on Phase 3 (`T007`) to verify no regressions after `Open` wiring
- **Phase 5 (Polish)**: `T010` and `T011` can run in parallel anytime after Phase 3; `T012` runs last after all edits

### Parallel Opportunities

- **Phase 2**: `T002` (`client.go`) and `T003` (`template.go`) touch different files → run in parallel
- **Phase 3**: `T004` (`template_test.go`) and `T006`/`T007` (`service.go`) touch different files → run in parallel
- **Phase 4**: `T008` and `T009` are independent test functions in `service_test.go` (apply together in one edit or sequentially)
- **Phase 5**: `T010` (`generic-ticketer-service.md`) and `T011` (`WENI-CHANGELOG.md`) touch different files → run in parallel

---

## Parallel Example: Foundational + User Story 1

```bash
# Phase 2 in parallel:
Task T002: "Add Fields map[string]string to Contact in services/tickets/generic/client.go"
Task T003: "Add contactFieldKeys AST walker in services/tickets/generic/template.go"

# Phase 3 in parallel (after Phase 2):
Task T004: "Add contactFieldKeys unit tests in services/tickets/generic/template_test.go"
Task T006+T007: "Wire openContactFields in NewService and Open in services/tickets/generic/service.go"
```

---

## Implementation Strategy

### MVP First (User Story 1)

1. Complete Phase 1 (baseline check) and Phase 2 (`client.go` + `template.go`)
2. Complete Phase 3 (`service.go` + unit & Open flow tests)
3. Validate with `go test -v ./services/tickets/generic/...`

### Full Delivery

4. Complete Phase 4 (default-contract & Forward regression tests)
5. Complete Phase 5 (docs in `generic-ticketer-service.md`, `WENI-CHANGELOG.md`, `gofmt`, `go vet`, final `go test`)
