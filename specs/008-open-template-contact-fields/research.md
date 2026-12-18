# Research: Expose Referenced Contact Fields to `open_template`

**Feature**: `specs/008-open-template-contact-fields/spec.md`  
**Date**: 2026-12-16

## 1. Go `text/template/parse` AST Walking

- **Decision**: Walk every associated template tree via `tmpl.Templates()` (inspecting `t.Tree.Root` when non-nil) using a recursive type-switch over `text/template/parse.Node`. Collect keys from:
  1. `*parse.FieldNode` where `len(n.Ident) >= 3 && n.Ident[0] == "contact" && n.Ident[1] == "fields"` → `n.Ident[2]`.
  2. `*parse.VariableNode` where `len(n.Ident) >= 4 && n.Ident[0] == "$" && n.Ident[1] == "contact" && n.Ident[2] == "fields"` → `n.Ident[3]`.
  3. `*parse.CommandNode` where `len(n.Args) >= 3`, `Args[0]` is `*parse.IdentifierNode` with `Ident == "index"`, `Args[1]` is a `*parse.FieldNode` with `Ident == ["contact", "fields"]` or `*parse.VariableNode` with `Ident == ["$", "contact", "fields"]`, and `Args[2]` is `*parse.StringNode` with `Args[2].Text != ""` → `Args[2].Text` (empty string keys are ignored).
  Recurse into `*parse.ListNode` (`Nodes`), `*parse.ActionNode` (`Pipe`), `*parse.IfNode` / `*parse.RangeNode` / `*parse.WithNode` (`Pipe`, `List`, `ElseList`), `*parse.TemplateNode` (`Pipe`), `*parse.PipeNode` (`Cmds`, plus any nested `*parse.PipeNode` inside `CommandNode.Args`), `*parse.CommandNode` (`Args`), and `*parse.ChainNode` (`Node`). Return a deduplicated, `sort.Strings`-ordered slice (`nil` when empty).
- **Rationale**: Covers standard dot-access (`{{.contact.fields.cpf}}`), root-access inside `range`/`with` (`{{$.contact.fields.cpf}}`), non-identifier keys (`{{index .contact.fields "data-nascimento"}}`, `{{index $.contact.fields "data-nascimento"}}`), conditionals (`if`/`else`), loops, pipelines (`{{.contact.fields.cpf | json}}`), parenthesized sub-pipelines (`(index .contact.fields "x-y")`, parsed as a `*parse.PipeNode` inside `CommandNode.Args`), and `{{define}}` blocks. Zero external dependencies.
- **Alternatives considered**:
  - Regex scanning of the raw template string: rejected — brittle with comments, quoted literals, whitespace, and nested actions; AST walking is exact and built into the standard library.
  - Only walking `tmpl.Tree.Root`: rejected — misses `{{define}}` sub-templates invoked via `{{template}}`.

## 2. Contact Field Accessor in `goflow` (`v1.21.1`)

- **Decision**: Read each referenced key `k` from `contact.Fields()[k]`. When the returned `*flows.FieldValue` is non-nil and its embedded `*flows.Value` is non-nil, use `fv.Text.Native()`; otherwise use `""`.
- **Rationale**: Verified against the resolved module (`/home/rafaelsoares/go/pkg/mod/github.com/weni-ai/goflow@v1.21.1/flows/contact.go:273` and `flows/field.go:36,73,158`): `contact.Fields()` returns `flows.FieldValues` (`map[string]*flows.FieldValue`), where `FieldValue` embeds `*Value` and `Value.Text` is `types.XText` with `.Native() string`. Matches existing usage in `core/hooks/commit_field_changes.go:46`. Checking both `fv != nil` and `fv.Value != nil` prevents nil-pointer dereferences when a field is defined on the org but unset on the contact (stored as `nil` in `FieldValues`) or constructed without a `Value`.
- **Alternatives considered**:
  - Calling `fv.ToXValue(env)` or formatting typed values (`Number`, `Datetime`): rejected — `Text.Native()` is the canonical string representation of every field type and keeps `Contact.Fields` as `map[string]string`.

## 3. JSON `omitempty` and Template Rendering Behavior

- **Decision**: Add `Fields map[string]string` with tag `` `json:"fields,omitempty"` `` on `Contact` in `services/tickets/generic/client.go`. In `service.Open`, populate `contactDTO.Fields` only when `len(s.openContactFields) > 0`, always setting every referenced key (to its text value or `""`).
- **Rationale**:
  - When `len(s.openContactFields) == 0`, `contactDTO.Fields` is `nil`, so `json:"fields,omitempty"` omits `"fields"` completely. Both the default `OpenRequest` body and `open_template` contexts that do not reference contact fields remain byte-for-byte identical.
  - When `len(s.openContactFields) > 0`, `contactDTO.Fields` has at least one entry, so `omitempty` preserves `"fields": { ... }` during the JSON round-trip in `renderRequestTemplate`. Every referenced key exists in the map with a `string` value (including `""`), so Go's `text/template` resolves `{{.contact.fields.missing}}` and `{{index .contact.fields "missing"}}` to `""` rather than `<no value>` or a nil-intermediate error.
  - Verified behavior of `text/template` on a `map[string]interface{}` when `"fields"` is absent: `{{.contact.fields.x}}` yields `<no value>` (or fails on deeper indexing if `missingkey=error`), whereas when `"fields"` is present with key `"x": ""` it yields `""`. The baseline test in `template_test.go` will also confirm how an unpopulated `contact.fields` behaves before and after.
- **Alternatives considered**:
  - Constructing the template context map manually instead of JSON round-tripping `OpenRequest`: rejected — duplicates `OpenRequest` serialization logic and risks drift.
  - Omitting `omitempty` on `Contact.Fields`: rejected — would emit `"fields": null` on the default contract and history payloads, breaking backward compatibility.

## 4. Forward & History Isolation

- **Decision**: Do not modify `MessageRequest`, `Forward`, `buildHistoryContact`, or `SendHistory`. Add a regression test in `service_test.go` verifying `forward_template` does not receive `contact.fields`.
- **Rationale**: `MessageRequest` has no `contact` field (`Sender` only), and `Forward` receives `*models.Ticket` rather than `flows.Session`. Evaluating `.contact.fields.gender` in `forward_template` fails template execution on the nil intermediate `.contact` and returns `error rendering forward_template` before any HTTP call is made; the test verifies that failure path and confirms a normal `forward_template` still renders as before.
- **Alternatives considered**: None — explicitly out of scope in the spec.
