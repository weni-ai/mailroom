# Quickstart Validation Guide: Expose Referenced Contact Fields to `open_template`

**Feature**: `specs/008-open-template-contact-fields/spec.md`  
**Contract**: `specs/008-open-template-contact-fields/contracts/open-template-context.md`  
**Data Model**: `specs/008-open-template-contact-fields/data-model.md`

## Prerequisites

- Go 1.27.x toolchain (verified: `go1.27.5`)
- Repository checked out on feature branch from `main`
- For the full Mailroom test suite (`go test ./... -p=1`), local PostgreSQL (`mailroom_test`), Redis, and RabbitMQ must be running. The targeted generic ticketer package tests (`go test ./services/tickets/generic/...`) are hermetic and use `httpx.NewMockRequestor` plus goflow's in-memory session fixture.

## Validation Commands

### 1. Run generic ticketer unit & flow tests

```bash
go test -v ./services/tickets/generic/...
```

Expected: all existing tests plus the new tests in `template_test.go` and `service_test.go` pass.

### 2. Static checks & formatting

```bash
gofmt -l services/tickets/generic/
go vet ./services/tickets/generic/...
```

Expected: empty output from `gofmt -l`, exit code `0` from `go vet`.

### 3. Verify Acceptance Scenarios

| Scenario | Verified By | Expected Outcome |
|----------|-------------|------------------|
| Referenced field present on contact (`gender`) | `TestOpenWithTemplateContactFields` (`service_test.go`) | Outbound POST body contains `"Male"` (both dot and `index` syntax) |
| Referenced field absent (`cpf`) or unset (`not_set`) | `TestOpenWithTemplateContactFields` (`service_test.go`) | Outbound POST body contains `""`, never `<no value>` |
| Unreferenced field on contact (`join_date`) | `TestOpenWithTemplateContactFields` (`service_test.go`) | `join_date` is absent from outbound POST body |
| No contact fields referenced / no `open_template` | `TestOpenWithTemplate`, `TestOpenWithTemplateNoContactFields`, `TestOpenAndForward` | Outbound POST body has no `"fields"` key |
| `forward_template` regression | `TestForwardTemplateDoesNotReceiveContactFields` (`service_test.go`) | `forward_template` does not expose `contact.fields` |
| AST extraction edge cases & invalid templates | `TestContactFieldKeys`, `TestParseOpenTemplate` (`template_test.go`) | Sorted deduplicated keys for dot, `$`, `index`, `if`/`range`/`with`/`define`/pipe; empty for none/bare; `invalid open_template` on syntax error |
| Docs & changelog | Manual inspection of `services/tickets/generic/generic-ticketer-service.md` (§2.1.1) and `WENI-CHANGELOG.md` | Both updated and accurate |
