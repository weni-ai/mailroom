# Engineering Specification: Upgrade Go Toolchain to 1.27

**Repository**: `weni-ai/mailroom` — backend

**Feature Branch**: `006-upgrade-go-1-27`

**Created**: 2026-12-09

**Status**: Draft

## Origin Without Product Spec

- Product Spec: none
- Problem: Mailroom is currently pinned to Go 1.23 across `go.mod`, CI (`.github/workflows/ci.yml`), Docker (`docker/Dockerfile`), and `README.md`. Upgrading the Go toolchain to 1.27 keeps the service on a supported compiler and standard library with current security fixes and runtime improvements.
- Acceptance criteria:
  1. `go.mod` declares `go 1.27`, and `go mod tidy` produces no unrelated diff.
  2. CI runs on Go `1.27.x`, and `go test ./... -p=1`, `gofmt`, and `go vet` pass.
  3. The Docker image builds on a Go 1.27 Alpine builder image and the resulting `mailroom` binary starts.
  4. The `weni-ai` forks pinned via `replace` (`github.com/weni-ai/gocommon` and `github.com/weni-ai/goflow`) compile and pass tests under Go 1.27.
  5. Any compile errors, `go vet` findings, or deprecated API usage introduced by Go 1.27 are fixed, or explicitly justified in this specification.
  6. Dependencies are checked for known vulnerabilities (Constitution Principle II).
  7. Rollback is reverting the change to Go 1.23 with no schema or data impact.

## Scope in This Repository

**This repository implements**:
- Updating the Go version directive in `go.mod` from `go 1.23` to `go 1.27` and running `go mod tidy` to verify module hygiene without unrelated dependency churn.
- Updating `env.go-version` in `.github/workflows/ci.yml` from `1.23.5` to `1.27.4`.
- Updating the builder base image in `docker/Dockerfile` from `golang:1.23-alpine3.20` to an existing `golang:1.27-alpine*` tag.
- Updating the minimum Go version prerequisite in `README.md` from `1.23` to `1.27`.
- Recording the toolchain upgrade in `WENI-CHANGELOG.md` under the release version that ships it.
- Fixing any compile errors, `go vet` warnings, or deprecated standard-library API issues surfaced by Go 1.27.
- Running a dependency vulnerability check (`govulncheck ./...`) against the Go 1.27 module graph.

**Out of scope here**:
- Functional behavior changes in flow execution, HTTP APIs, workers, or integrations.
- Dependency upgrades beyond what Go 1.27 strictly requires to compile and pass tests.
- Unrelated refactors, formatting changes outside touched files, or unrelated lint fixes.
- Edits to upstream `CHANGELOG.md` or upstream `nyaruka/mailroom`.

**Depends on**:
- Official Go 1.27 toolchain distribution (via `actions/setup-go@v6` in CI and `golang:1.27-alpine*` on Docker Hub).
- Existing pinned forks `github.com/weni-ai/gocommon v1.18.0` and `github.com/weni-ai/goflow v1.21.1` (resolved via `replace` in `go.mod`), including the GoFlow docs tarball fetched in `.github/workflows/ci.yml` and `docker/Dockerfile`.

## Current State

- `go.mod` (line 94) — pins `go 1.23` and replaces `github.com/nyaruka/gocommon` with `github.com/weni-ai/gocommon v1.18.0` and `github.com/nyaruka/goflow` with `github.com/weni-ai/goflow v1.21.1`.
- `.github/workflows/ci.yml` (line 4) — sets `env.go-version: '1.23.5'`, used by both the `test` job (`go test -p=1 -coverprofile=coverage.text -covermode=atomic ./...` against PostgreSQL 15/PostGIS, Redis 7, RabbitMQ 3.9, and local SQS test harness) and the `release` job (goreleaser).
- `docker/Dockerfile` (line 1) — builds `./cmd/...` using `FROM golang:1.23-alpine3.20 AS builder` and copies `/go/bin/` and `/app/docs` into `FROM alpine:3.20`.
- `README.md` (line 42) — documents `- Go 1.23 or newer` as the build-from-source prerequisite.
- `WENI-CHANGELOG.md` — records Weni-specific changes per release version (latest entry `1.107.0`).
- `cmd/mailroom/`, `runtime/`, `web/`, `core/`, `services/`, `testsuite/` — Go packages compiled and tested under the pinned toolchain.

## Technical Approach

### Components Affected

| Component | Change | Why |
|-----------|--------|-----|
| `go.mod` | modified | Bump `go 1.23` to `go 1.27` and verify `go mod tidy` produces no unrelated diff. |
| `.github/workflows/ci.yml` | modified | Bump `env.go-version` from `'1.23.5'` to `'1.27.3'` (or latest `1.27.x`) so CI tests and releases run on Go 1.27. |
| `docker/Dockerfile` | modified | Bump builder image from `golang:1.23-alpine3.20` to an existing `golang:1.27-alpine*` tag matching the Alpine runtime base. |
| `README.md` | modified | Update minimum Go prerequisite from `1.23` to `1.27`. |
| `WENI-CHANGELOG.md` | modified | Record the Go 1.27 toolchain upgrade under the shipping release version. |
| Affected Go source files (`cmd/`, `runtime/`, `web/`, `core/`, `services/`, `testsuite/`) | modified (only if required) | Fix any compile errors, `go vet` findings, or deprecated API issues introduced by Go 1.27. |

### Flow

1. **Toolchain pin update**: Update `go.mod`, `.github/workflows/ci.yml`, `docker/Dockerfile`, and `README.md` to Go 1.27.
2. **Module hygiene**: Run `go mod tidy` and confirm `go.mod` and `go.sum` contain no unrelated dependency changes.
3. **Compilation and static analysis**: Run `go build ./cmd/...`, `go vet ./...`, and `gofmt -l .` under Go 1.27. Fix any Go 1.27 compile errors, vet findings, or deprecated API usages in scope.
4. **Full test suite**: Run `go test ./... -p=1` against the test harness (PostgreSQL `mailroom_test`, Redis, RabbitMQ, local SQS test harness), verifying Mailroom and the `weni-ai/gocommon` and `weni-ai/goflow` replace dependencies compile and pass.
5. **Vulnerability check**: Run `govulncheck ./...` to inspect the Go 1.27 standard library and dependency graph for known vulnerabilities and document findings.
6. **Container verification**: Build the Docker image from `docker/Dockerfile` and verify the resulting `./mailroom` binary starts cleanly (e.g., `--help` or startup check).
7. **Changelog**: Record the upgrade in `WENI-CHANGELOG.md` under the release version that ships it.

### Rejected Alternatives

- **Upgrading third-party dependencies alongside Go 1.27**: Rejected because it violates Principle XVII (Contained Changes), enlarges the diff, and makes regressions harder to isolate and revert.
- **Upgrading only `.github/workflows/ci.yml` while leaving `go.mod` or `docker/Dockerfile` on Go 1.23**: Rejected because it creates toolchain drift between local development, CI, and production container builds (violating Principle XVI single source of truth).

## Contracts

No runtime or wire contracts are changed by this toolchain upgrade.

| Interface | Change | Version impact | Backward compatible |
|-----------|--------|----------------|---------------------|
| HTTP API (`web/`) | unchanged | none | yes |
| Redis / RabbitMQ / SQS task and message payloads | unchanged | none | yes |
| Shared RapidPro PostgreSQL schema | unchanged | none | yes |
| Configuration keys (`MAILROOM_*`) | unchanged | none | yes |
| Build toolchain (`go.mod`, CI, Docker builder) | modified (`1.23` → `1.27`) | minor/patch | yes (runtime artifacts remain drop-in compatible) |

**Consumers affected**: RapidPro, Courier, and Weni services experience no contract change. Developers building Mailroom from source must use Go 1.27 or newer (documented in `README.md`).

## Non-Functional Requirements

### Peak Load

No load path is added or modified. Mailroom continues to operate at its existing production peak load across HTTP API requests, flow execution, and Redis/RabbitMQ/SQS worker queues during campaign peaks, with no new goroutines, queues, or datastore queries introduced.

### Observability

No changes to structured logging (`logrus`), Sentry error reporting (`logrus_sentry`), or Prometheus/Librato metrics. Existing correlation identifiers (`middleware.RequestID`, task/queue IDs, session/run UUIDs) remain unchanged, and no secrets or sensitive personal data are logged.

### Failure Handling

No changes to external dependency timeouts, `context.Context` deadlines, atomic database transactions, or REST/SQS retry policies. Build, `go vet`, `gofmt`, and test failures fail fast in `.github/workflows/ci.yml` before any release is published.

### Security and Authorization

No HTTP endpoints, authorization middleware, or trust boundaries are added or modified. Dependency vulnerability scanning (`govulncheck ./...`) is executed against the Go 1.27 toolchain and module graph to satisfy Constitution Principle II. No secrets or credentials are introduced or modified.

## Test Strategy

| Success / acceptance criterion | How this repository proves it |
|--------------------------------|-------------------------------|
| `go.mod` declares `go 1.27`, and `go mod tidy` produces no unrelated diff. | Inspect `go.mod` (`go 1.27`), run `go mod tidy`, and verify `git diff go.mod go.sum` contains no unrelated changes. |
| CI runs on Go `1.27.x`. `go test ./... -p=1`, `gofmt`, and `go vet` pass. | `.github/workflows/ci.yml` sets `go-version: '1.27.3'` (or latest `1.27.x`); local and CI runs of `go test ./... -p=1`, `gofmt -l .`, and `go vet ./...` exit 0. |
| The Docker image builds on the Go 1.27 builder and the resulting binary starts. | `docker build -f docker/Dockerfile .` succeeds using the `golang:1.27-alpine*` builder, and running `./mailroom --help` (or container entrypoint startup check) exits cleanly without linker/runtime errors. |
| The `weni-ai` forks pinned via `replace` (`gocommon`, `goflow`) compile and pass tests under Go 1.27. | `go build ./...` and `go test ./... -p=1` compile and exercise `github.com/weni-ai/gocommon v1.18.0` and `github.com/weni-ai/goflow v1.21.1` across flow, handler, and service tests. |
| Any compile errors, `go vet` findings, or deprecated API usage introduced by Go 1.27 are fixed, or explicitly justified in the spec. | `go build ./...` and `go vet ./...` pass cleanly; any unavoidable finding is documented with justification in `Implementation Decisions`. |
| Dependencies are checked for known vulnerabilities (Principle II). | Run `govulncheck ./...` under Go 1.27 and record the output/remediation status in the implementation report. |
| Rollback is reverting the change to Go 1.23 with no schema or data impact. | Verified by absence of schema, migration, or wire-format changes; `git revert` restores Go 1.23 cleanly. |

**Flow coverage**: The full existing end-to-end flow test suite (`go test ./... -p=1` across `web/`, `core/handlers`, `core/tasks`, `core/models`, `services/`) exercises HTTP entry points, authorization, persistence (`mailroom_test` PostgreSQL), Redis, RabbitMQ, and SQS under Go 1.27.

**Failure paths covered**: All existing error, timeout, retry, and refusal-path tests in `web/`, `core/`, and `services/` run unchanged under Go 1.27 and must remain green.

**Stubbed at the boundary**: External HTTP APIs, webhooks, ticketers, and AWS SQS remain stubbed at the existing test harness boundaries (`httpx` mocks and `TEST_SQS_SQSTEST=1` local SQS harness).

## Rollout and Rollback

- **Rollout**: Merge via pull request on `github.com/weni-ai/mailroom` with at least one approved review and a green `CI` workflow run on Go 1.27.x. Cut a SemVer git tag to publish the release binary via goreleaser and build/deploy the new Docker image. No cross-repository deployment ordering or feature flags are required.
- **Rollback**: Revert the PR commit(s) to restore Go 1.23 in `go.mod`, `.github/workflows/ci.yml`, `docker/Dockerfile`, `README.md`, and `WENI-CHANGELOG.md`, and redeploy the previous release image/tag. Because no database schema, Redis/RabbitMQ/SQS payload, or configuration contract changes, the previous Go 1.23 release remains 100% compatible with production state.

## Constitution Alignment

| Principle | How this spec complies | Exception + justification |
|-----------|------------------------|---------------------------|
| I. Version Control and Review | Delivered via PR under 2,000 changed lines with approved review and green CI. | none |
| II. Security and Secrets | Uses only trusted Go proxy and pinned `weni-ai` forks; runs `govulncheck ./...` to check dependencies for known vulnerabilities; no secrets added. | none |
| V. Observability | Preserves existing structured `logrus` logging, correlation IDs, and metrics unchanged. | none |
| VII. Versioned Contracts | No breaking changes to HTTP, queue, DB, or config contracts. | none |
| VIII. Fail Gracefully and Predictably | Preserves existing timeouts, transactions, and error boundaries unchanged. | none |
| IX. Backward-Compatible Data Evolution | No schema or data changes; rolling deploys and rollbacks remain fully compatible. | none |
| XI. Scalability and Peak Load | No load path changed; peak load baseline unchanged. | none |
| XII. Tests Exercise Flows | Full flow test suite (`go test ./... -p=1`) runs against PostgreSQL, Redis, and RabbitMQ under Go 1.27. | none |
| XIII. Verification Integrity | No tests skipped, mocked out, or weakened; `go vet`, `gofmt`, and `go test` must pass genuinely. | none |
| XIV. Code Clarity and Language | All spec, code, and changelog updates written in English. | none |
| XVI. Proportional Design | Simplest toolchain upgrade with a single consistent Go 1.27 target across `go.mod`, CI, Docker, and `README.md`. | none |
| XVII. Contained Changes | Strictly limited to Go 1.27 upgrade files and required Go 1.27 compatibility fixes; no unrelated refactors or dependency bumps. | none |
| XVIII. Specification Traceability | Opens with `## Origin Without Product Spec` in the exact constitution-mandated format. | none |
| XX. Commit Messages | Commits follow Conventional Commits (`chore:` / `fix:`), atomic and concise. | none |
| XXI. Changelog Maintenance | Records the upgrade in `WENI-CHANGELOG.md` under the shipping release version; `CHANGELOG.md` untouched. | none |

## Implementation Decisions

- **Go 1.27 patch version in CI**: Pin `env.go-version` in `.github/workflows/ci.yml` to `'1.27.3'` (matching the current Go 1.27 patch release installed locally) while keeping `go 1.27` in `go.mod` so local developers on any Go 1.27.x patch can build without friction.
- **Docker Alpine builder tag**: Use `golang:1.27-alpine3.20` if published on Docker Hub, or the closest existing `golang:1.27-alpine*` tag (aligning the runtime `FROM alpine:<version>` stage only if required for `libc`/ABI compatibility with the compiled binary).
- **Vulnerability scanning**: Execute `govulncheck ./...` as part of implementation verification to satisfy Principle II without expanding scope into unrelated CI pipeline redesign (adding a permanent CI vuln-scan job is tracked separately in the constitution's `TODO(VULN_SCAN)`).
- **Constitution parenthetical note**: `.specify/memory/constitution.md` line 491 mentions `(currently 1.23.5)` as an illustrative reference to `.github/workflows/ci.yml`. Updating the constitution requires a separate governance amendment PR and is not part of this toolchain upgrade.
