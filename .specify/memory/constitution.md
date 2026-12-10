<!--
Sync Impact Report:
- Version change: 1.0.0 → 2.0.0 (redefined Specification Traceability to support engineering-originated specs; added 5 principles and expanded existing principles from upstream bases)
- Modified principles:
  I. Version Control and Review (added 2,000-line PR size limit)
  III. Never Trust the Client (added injection/SSRF prevention and webhook/token authenticity, expiry, and replay checks)
  V. Observability (forbade silently swallowing errors)
  VIII. Fail Gracefully and Predictably (added atomic multi-step writes)
  X. Scalability and Peak Load (added bounded queries, no N+1/OS process spawning, async bulk work, scoped cache keys with TTL and invalidation)
  XI. Tests Exercise Flows (added refusal-path tests for unauthenticated, unauthorized, and cross-scope requests)
  XVIII. Specification Traceability (redefined to allow both product-derived specs and engineering-originated specs with Origin Without Product Spec header)
  XIX. No Silent Divergence (clarified scope applies only to product-derived specs)
- Added principles:
  IV. Explicit, Scoped Authorization
  IX. Backward-Compatible Data Evolution
  XII. Verification Integrity
  XIII. Code Clarity and Language
  XV. Proportional Design
- Removed principles: none
- Added sections: none
- Removed sections: none
- Templates requiring updates:
  ✅ .specify/presets/vtex-cx-engineering/templates/spec-template.md — preset installed; verify it includes both "## Inheritance from Product Spec" and "## Origin Without Product Spec" headers (Principle XVIII).
  ✅ .specify/templates/plan-template.md — generic "Constitution Check" gate is compatible.
  ✅ .specify/templates/tasks-template.md — no constitution-specific references.
- Follow-up TODOs:
  TODO(BRANCH_PROTECTION): confirm that branch protection on weni-ai/mailroom `main`
    blocks direct pushes and requires 1 approval + green CI (Principle I).
  TODO(PRODUCT_SPEC_REPO): record the URL of the product-spec repository that
    product-derived engineering specs in `specs/` inherit from (Principles XVIII, XIX).
  TODO(ACCOUNT_ID_MAPPING): confirm which Mailroom field represents the "account
    identifier" for error reports (Principle VI); org ID / project UUID are assumed
    for the project identifier.
  TODO(CHANGELOG_FORMAT): decide whether WENI-CHANGELOG.md migrates to Keep a
    Changelog categories (Principle XXI).
  TODO(VULN_SCAN): CI has no dependency vulnerability check yet (e.g. govulncheck)
    (Principle II).

Provenance:
- Source: weni-ai/vtex-cx-engineering-constitutions (main)
- Files: base-constitution.md, backend/base-constitution.md
- Domains: backend
- Project layer: weni-ai/mailroom (Go fork of nyaruka/mailroom)
-->

# Mailroom Constitution

Mailroom is the Weni-maintained fork of the RapidPro worker
(`github.com/nyaruka/mailroom`). It executes flows, campaigns, messaging, IVR,
tickets, and other background tasks, exposes an internal HTTP API under `web/`,
and integrates with PostgreSQL, Redis, RabbitMQ, SQS, ElasticSearch, and S3.
This constitution binds every change to this repository.

## Core Principles

### I. Version Control and Review

- All code MUST enter `main` through a pull request on
  `github.com/weni-ai/mailroom`.
- A merge MUST require at least one approved review and a green run of the `CI`
  workflow (`.github/workflows/ci.yml`).
- Direct pushes to `main` MUST be blocked via GitHub branch protection, not by
  convention.
- Pull requests MUST stay below 2,000 changed lines (additions plus deletions),
  excluding machine-generated artifacts; larger changes MUST be split into
  smaller, reviewable pull requests (stacked or sequential), each leaving `main`
  in a working state.

**Rationale:** The policy is only real when the platform enforces it. Peer review
and a protected `main` keep history auditable and stop unreviewed changes from
reaching the production worker that every Weni project depends on. Keeping pull
requests under 2,000 changed lines preserves human and automated review quality,
avoids silent skips from diff-size limits, reduces merge conflicts, and makes
regressions easier to isolate and revert.

### II. Security and Secrets

- Secrets MUST never be committed. This includes `MAILROOM_AUTH_TOKEN`,
  `MAILROOM_DB` / `MAILROOM_REDIS` credentials, `MAILROOM_SENTRY_DSN`, AWS keys,
  SMTP credentials, and channel or ticketer tokens. Test fixtures (`testsuite/`,
  `mailroom_test.dump`, `weni_dump.sql`) MUST contain only fake credentials.
- Secrets MUST come from an external secrets manager and be injected at runtime as
  `MAILROOM_*` environment variables read by `runtime.Config`. Defaults in
  `runtime/config.go` MUST NOT hold real credentials.
- Access MUST follow least privilege by default. Cloud access SHOULD use workload
  identity (e.g. IRSA for S3/SQS) rather than static access keys.
- Dependencies MUST come only from trusted sources: the Go module proxy and the
  forks pinned by `replace` directives in `go.mod` (`weni-ai/gocommon`,
  `weni-ai/goflow`). Dependencies MUST be checked for known vulnerabilities.

**Rationale:** Leaked credentials and untrusted dependencies are among the most
common and most damaging breaches. Mailroom holds database and messaging-channel
credentials for every org, so prevention is far cheaper than remediation.

### III. Never Trust the Client

- Everything that reaches Mailroom from outside MUST be treated as potentially
  malicious, incomplete, or incorrect until rigorously validated. That covers
  HTTP requests to `web/` endpoints, webhook and ticketer callbacks, and payloads
  consumed from Redis queues, RabbitMQ, and SQS.
- Every external input MUST be validated for type, format, range, and business
  rules at the server boundary before use (for example
  `utils.UnmarshalAndValidateWithLimit(r.Body, request, web.MaxRequestBytes)` with
  `validate` struct tags, followed by handler business-rule checks).
- External input MUST NOT be interpolated directly into SQL queries, shell
  commands, templates, file paths, or unvalidated outbound URLs.
- Inbound webhooks, callbacks, and tokens MUST be verified for authenticity,
  expiry, and replay protection before any side effect, using server-fixed
  algorithms and constant-time secret comparison (e.g. `crypto/subtle`).
- Authorization MUST be enforced on the server for every request, regardless of
  any check already performed by the client or upstream service.

**Rationale:** Clients and external producers run outside Mailroom's control and
can be inspected, modified, replayed, or bypassed. Validating inputs,
parameterizing queries and outbound targets, and verifying cryptographic
authenticity before side effects prevent injection, SSRF, replay, and
privilege-escalation attacks that client-side checks can never stop.

### IV. Explicit, Scoped Authorization

- Every HTTP endpoint under `web/` MUST declare explicit authorization middleware
  or checks that verify the caller is allowed to perform that action on that
  specific resource — caller identity alone MUST NOT be treated as authorization.
- Access MUST be denied by default: an endpoint without an explicit authorization
  check MUST be rejected rather than left open.
- Endpoints MUST expose only the HTTP methods required by their contract;
  unintended verbs on shared routers or handlers MUST be closed.
- In the rare case an endpoint must be reachable without an authenticated user
  (such as a ticketer or channel callback), it MUST use a dedicated middleware or
  check named for the reason it is open and verifying the alternative trust
  signal (such as a webhook signature or internal token), and the justification
  MUST be recorded in the engineering spec.
- Every read, write, and related-resource reference on an org-scoped entity MUST
  enforce the caller's org scope boundary in the data access layer (`core/models`);
  an omitted or empty filter MUST NOT widen a query across orgs, and server-owned
  ownership or role fields MUST NOT be writable from external input.
- Background workers (`workers.go`, `core/tasks/`) and queue consumers MUST
  re-verify org scope and current state rather than trusting message payloads
  blindly.

**Rationale:** Authentication alone only proves who the caller is, not which org
or record they may touch. Default-deny routing, closed HTTP verbs, data-layer
scope predicates, and worker re-verification ensure multi-tenant isolation holds
across every entry point, not only at the HTTP middleware layer.

### V. Observability

- Logs MUST be structured (`logrus` with fields such as `org_id`, `contact_uuid`,
  `session_uuid`, `task_type`) and MUST NOT contain secrets, auth tokens, or
  sensitive personal data such as message text, URNs, or phone numbers.
- Errors MUST be traceable across components through correlation identifiers:
  the HTTP request ID (`middleware.RequestID`), task/queue identifiers, and
  flow session/run UUIDs.
- Errors MUST NOT be silently swallowed; caught failures MUST either be handled
  explicitly as part of expected control flow or recorded with structured
  context.
- Metrics MUST go through the existing hooks (Prometheus/Librato) rather than
  ad-hoc logging.

**Rationale:** Structured, privacy-safe telemetry makes incidents diagnosable
without creating new data-exposure risks, while forbidding silent error
suppression prevents failures from disappearing without a trace.

### VI. Diagnosable Errors

- Every error that reaches Sentry (via the `logrus_sentry` hook on error, fatal,
  and panic levels) MUST carry enough context to be located and filtered without
  reproducing it. At minimum that means the project identifier (org ID / project
  UUID), the account identifier, the user or contact identifier, and the
  correlation identifier of the request or task.
- These identifiers MUST be opaque (IDs/UUIDs).
- Names, e-mail addresses, phone numbers, URNs, message content, and government
  identifiers MUST NOT be attached to an error report under any circumstance.

**Rationale:** An error without context can be counted but not investigated.
Opaque identifiers give the filtering an investigation needs and keep reports free
of personal data, as Principle V requires.

### VII. Versioned Contracts

- Every public interface MUST be versioned following SemVer. Mailroom's public
  interfaces are:
  - the HTTP API under `web/` consumed by RapidPro/Weni services;
  - task and message payloads exchanged via Redis (including with Courier),
    RabbitMQ, and SQS;
  - the shared RapidPro database schema Mailroom reads and writes;
  - configuration keys (`MAILROOM_*`).
- Changes MUST be backward compatible or ship with an announced deprecation path.
  Silent breaking changes MUST NOT be introduced.
- Payload changes MUST tolerate old and new formats during rolling deploys.

**Rationale:** RapidPro, Courier, Weni services, and running Mailroom instances of
different versions all depend on these contracts at the same time. Explicit
versioning and deprecation let them adapt without outages.

### VIII. Fail Gracefully and Predictably

- Every call to an external dependency (PostgreSQL, Redis, RabbitMQ, SQS, S3,
  ElasticSearch, webhooks, ticketers, classifiers, Weni services) MUST have an
  explicit timeout or a `context.Context` deadline. Such calls MUST NOT block
  indefinitely.
- Multi-step writes that must succeed or fail together MUST run atomically (e.g.
  within a PostgreSQL transaction) so a partial failure cannot leave persisted
  state inconsistent or trigger premature external side effects.
- Failures MUST be handled explicitly. They MUST be returned as wrapped errors
  (`github.com/pkg/errors`) and surfaced as consistent error responses through the
  `web/` error helpers. They MUST NOT surface as unhandled panics or leaked
  internals such as SQL, stack traces, or credentials.
- A failing task MUST NOT crash the worker or block other orgs' queues.

**Rationale:** Failure is a certainty, not an edge case. Timeouts, atomic writes,
and predictable error boundaries keep a partial outage of one dependency or one
org contained instead of corrupting state, stalling the whole worker, or exposing
internals to callers.

### IX. Backward-Compatible Data Evolution

- Schema changes and data migrations MUST be committed with the code that requires
  them and MUST remain backward-compatible with the currently deployed application
  version so a rollout can be safely rolled back without data loss or downtime.
- Destructive schema changes — such as dropping, renaming, or tightening a column
  still read or written by live instances — MUST follow an expand-and-contract
  sequence across separate deployments unless downtime is explicitly approved in
  the engineering spec.
- Because RapidPro owns the PostgreSQL schema, Mailroom MUST NOT introduce schema
  changes that RapidPro migrations do not define; Mailroom queries, models, and
  `mailroom_test.dump` fixtures MUST stay backward-compatible with the live schema
  across rolling deploys.

**Rationale:** Application instances and database migrations rarely switch
atomically during deploys or rollbacks. Keeping every schema and query step
compatible with the previous running version ensures a bad release can be
reverted immediately without breaking production traffic.

### X. Bounded Retry Over REST

- When data is propagated to another service over REST, a failed call MUST be
  retried rather than dropped.
- A retry MUST be attempted only on failures that could succeed on another
  attempt: connection errors, timeouts, HTTP 5xx, or HTTP 429. It MUST NOT be
  attempted on a 4xx that reflects a defect in the request.
- Retries MUST only apply to operations that are idempotent or protected by a
  deduplication key (e.g. message/ticket UUIDs). Operations that are neither MUST
  be made idempotent rather than left without retry.
- Every retry policy MUST define a maximum number of attempts and a backoff
  strategy, preferably via `httpx.Retries` from `gocommon`. Limits MUST be named
  constants or `runtime.Config` values (e.g. `WebhooksMaxRetries`). Unbounded retry
  MUST NOT be used.
- When attempts are exhausted, the failure MUST be logged and MUST remain
  recoverable: persisted as a failed or errored record, recorded in HTTP logs, or
  requeued. It MUST NOT be silently discarded.

**Rationale:** Propagation between services usually fails for transient reasons,
so retrying keeps services converging. But resending a request rejected on its
merits only adds load, and retrying non-idempotent operations duplicates effects
such as messages or tickets. Bounds keep retry from amplifying an outage. A
recoverable exhausted state keeps data from disappearing between two services
that each believe they succeeded.

### XI. Scalability and Peak Load

- Mailroom instances MUST be stateless so they can scale horizontally. State that
  outlives a single request or task MUST live in PostgreSQL, Redis, S3, or a
  queue, never only in process memory or on local disk.
- In-process caches (e.g. org assets in `core/models/assets.go`) are allowed only
  as rebuildable copies of data whose source of truth is external.
- Shared cache keys for scoped data MUST include the scope identifier (e.g. org
  ID, and actor identifier when actor-specific), define an explicit TTL, and be
  invalidated or versioned by every write path that mutates the underlying data.
- Collection queries and list endpoints MUST be bounded through pagination or
  explicit caps and indexed on hot scope and filter paths; N+1 query loops and
  spawning OS processes inside request handlers MUST NOT be introduced.
- Long-running bulk imports, synchronizations, or fan-out work SHOULD execute
  asynchronously and idempotently (via Mailroom tasks/queues) rather than
  blocking request handling.
- Cron-style jobs MUST coordinate across instances through Redis locks.
- The expected peak load (messages/s, flow starts, concurrent sessions, or queue
  depth) MUST be declared in the engineering spec of any feature that adds or
  changes a load path, stated as peak and not as average.

**Rationale:** Capacity is a design input, not something to discover during an
incident; sizing for average traffic fails exactly at campaign or seasonal peaks.
Statelessness, bounded queries, background offloading, and scope-isolated caches
allow horizontal instances to sustain the declared peak without exhausting
connections, leaking cached data across orgs, or serving stale state.

### XII. Tests Exercise Flows

- Every flow MUST have at least one test covering the complete use case through
  its real entry point, authorization, and persistence layer, from input to
  resulting effect. Examples: an HTTP request to a `web/` endpoint, a queued
  task, or a flow event handled by `core/handlers`, asserted against the
  resulting DB rows, queued messages, or HTTP calls. Such tests SHOULD use
  `testsuite` against the `mailroom_test` database, plus Redis and RabbitMQ.
- Isolated method tests are allowed and SHOULD cover edge cases and input
  variations, but MUST NOT be a flow's only coverage.
- Every flow MUST cover its success path and its failure paths. Whenever an
  operation is restricted by role or resource scope, flow tests MUST also cover
  refusal paths proving that unauthenticated, unauthorized, or cross-org
  requests are rejected and leave persisted state unchanged.
- An error or refusal path no test exercises MUST NOT be considered covered.

**Rationale:** A suite of isolated method tests can be green while the
composition of routing, authorization, handlers, hooks, and models is broken.
Exercising the real entry point across happy, error, and refusal paths proves
both functional correctness and tenant isolation where bugs are most expensive
in production.

### XIII. Verification Integrity

- Automated checks and tests MUST verify real behavior and MUST fail when the
  behavior, contract, or guard they cover regresses.
- A test MUST NOT mock, stub, or bypass the subject, permission, filter, or
  boundary contract it claims to prove.
- Automated test suites that run on every change (`go test ./... -p=1`) MUST be
  deterministic and hermetic: external networks, third-party APIs, and shared
  infrastructure outside the test harness MUST be stubbed or isolated at the
  boundary (e.g. `httpx` mocks, local SQS test harness) rather than called live.
- Test suites that intentionally exercise real external dependencies
  (integration, end-to-end, contract) MAY reach them when labeled as such, run in
  a dedicated stage separate from the per-change suite, and never target
  production resources.
- Failing checks, lint rules, type checks, or coverage gates MUST NOT be silenced
  or skipped without an explicit justification.

**Rationale:** A green suite that mocks away the mechanism under test, passes
through regressions, or disables quality gates creates false confidence where
defects hide. Hermetic boundaries keep the per-change suite fast, reproducible,
and independent of external outages or shared state.

### XIV. Code Clarity and Language

- All code, identifiers, comments, and technical documentation MUST be written in
  English; domain-specific terms or acronyms that only carry meaning in their
  original language MAY remain untranslated.
- Code MUST prioritize clarity over brevity or cleverness so that what happens is
  evident where it is written.
- Comments MUST explain *why* a non-obvious decision was made — the constraint,
  trade-off, or external quirk behind it — and MUST NOT restate *what* the code
  already expresses; code that needs a comment to explain what it does SHOULD be
  rewritten to say it directly.
- Dead branches and commented-out code MUST NOT be committed.

**Rationale:** A shared language and self-explanatory code let any engineer across
teams read, review, and maintain a repository without hidden context. Why-comments
preserve constraints the code cannot express on its own, whereas narrative
comments and dead code drift out of sync and mislead readers.

### XV. Explicit Over Clever

- Hidden side effects and implicit control flow MUST NOT be introduced to save
  lines.
- Any literal carrying domain or operational meaning (a threshold, limit, timeout,
  retry count, batch size, or queue name) MUST be a named constant or a
  `runtime.Config` field, not an inline value. Literals that carry no meaning
  beyond their value (an index of `0`, an increment of `1`) are exempt.

**Rationale:** Hidden side effects and unexplained magic numbers obscure
operational limits and safe ranges from reviewers, whereas explicit control flow
and named constants make behavior auditable at the call site.

### XVI. Proportional Design

- Every change MUST use the simplest design that satisfies the current
  specification within Mailroom's established architecture.
- Abstractions, indirection layers, extension points, or configuration flags MUST
  NOT be introduced for hypothetical future needs when only a single concrete use
  case exists, unless required by an architectural boundary of the project.
- Every decision encoded in code or configuration — a business rule, a shared
  default, an environment value — MUST have a single source of truth within the
  repository, whereas incidental duplication MAY remain local when extracting it
  would create premature coupling.
- Root causes MUST be fixed rather than masked with workarounds, and redundant
  checks SHOULD NOT repeat invariants already enforced by types, schemas, or an
  upstream boundary.

**Rationale:** Speculative abstractions, pass-through wrappers, and redundant
defensive checks add cognitive and maintenance cost without solving a real
problem today. Giving every encoded decision a single source of truth prevents
behavioral and environment drift, while waiting for concrete use cases before
abstracting keeps coupling low.

### XVII. Contained Changes

- A change MUST be limited to the context it was asked to address. Refactoring,
  renaming, reformatting, or behavior adjustments outside that context MUST NOT
  ride along; each belongs to its own change.
- This is especially binding for code inherited from upstream
  `nyaruka/mailroom`, where unrelated edits make future upstream merges harder.
- Principle XX (atomic commits) governs how a change is split internally. An
  in-scope change MAY span several commits.

**Rationale:** A change beyond its stated scope is a change nobody reviewed on
purpose. It hides the intended fix in unrelated edits and turns a revert into a
choice between losing the fix and keeping an unrelated regression.

### XVIII. Specification Traceability

- An engineering spec (`specs/<feature>/spec.md`) either derives from a product
  spec or originates in engineering. Both are regular paths of the process;
  neither requires a justification, and either may follow the full or the lite
  cycle.
- When the change has a product spec:
  - The engineering spec MUST derive from exactly one approved product spec and
    MUST reference it through an immutable, pinned version (commit or tag); a
    mutable URL or ID alone MUST NOT be used.
  - The product spec MUST exist and be tagged before its engineering spec is
    created.
  - The engineering spec MUST NOT redefine the inherited "what": problem, scope,
    success criteria, and binding decisions.
  - A technical architecture document SHOULD be produced for non-trivial
    features. When it exists, it MUST be linked and pinned by commit or tag; its
    absence MUST NOT block the engineering spec.
  - The engineering spec MUST open with this section, in exactly this format:

```
## Inheritance from Product Spec
- Product Spec: <title> — <URL>
- Pinned version: <commit/tag>
- Architecture doc: <none | URL + commit/tag>
- Inherited binding decisions: <short list>
- Scope of this spec: <slice implemented by this repo>
- Divergences: <none | link to amendment>
```

- When the change originates in engineering (without a product spec), the
  engineering spec states its own "what" and MUST open with this section, in
  exactly this format:

```
## Origin Without Product Spec
- Product Spec: none
- Problem: <what is wrong or missing, in one or two sentences>
- Acceptance criteria: <observable outcomes that prove the change is done>
```

**Rationale:** Traceability from intent to technical execution keeps decisions
auditable and lets any change be traced back to the need that justified it.
Pinning product specs guarantees every team implements the same version of a
feature, while allowing engineering-originated specs (fixes, hotfixes, technical
debt) keeps their problem and acceptance criteria explicit and verifiable. A
fixed opening format for each path keeps the origin machine-checkable across
repositories.

### XIX. No Silent Divergence

- When a technical need contradicts something inherited from the product spec
  (scope, success criteria, or a binding decision), it MUST NOT be implemented
  silently in code.
- The divergence MUST be raised as an amendment in the product repository and
  recorded in the `Divergences` field of the engineering spec's inheritance
  section, linking to it.
- Once the amendment is approved and produces a new tag, the engineering spec's
  `Pinned version` MUST be updated to that tag.
- A technical difference that contradicts nothing inherited is an implementation
  decision and MUST live in the engineering spec.
- This principle applies only to engineering specs derived from a product spec; a
  spec without one inherits nothing it could diverge from.

**Rationale:** In a federated model where the product spec is the single source
of truth, a silent code deviation lets intent and implementation drift with no
audit trail.

### XX. Commit Messages

- Commits MUST follow Conventional Commits: `<type>: <description>`. Allowed
  types are `feat`, `fix`, `docs`, `refactor`, `test`, `chore`.
- The description MUST be imperative, specific, and no longer than 50 characters.
- Commits MUST be atomic: one logical change per commit.

**Rationale:** Conventional commits enable automated changelogs and semantic
versioning; atomic commits simplify bisecting, reverting, and reviewing.

### XXI. Changelog Maintenance

- Public libraries MUST maintain a changelog in Keep a Changelog format.
  Mailroom is a deployed service, not a public library, so that format is not
  mandated here.
- Every user-facing or contract-affecting change MUST still be recorded in
  `WENI-CHANGELOG.md` under the release version that ships it.
- `CHANGELOG.md` holds upstream history and MUST NOT be used for Weni changes.
- Version bumps (git tags released by goreleaser) MUST follow SemVer, with
  breaking contract changes (Principle VII) bumping MAJOR.

**Rationale:** A maintained changelog tells RapidPro/Weni operators what each
deploy changes. SemVer alignment sets predictable upgrade expectations.

## Technology and Runtime Constraints

- **Language/toolchain:** Go, version pinned by `go-version` in
  `.github/workflows/ci.yml` (currently 1.23.5). Module path stays
  `github.com/nyaruka/mailroom` for upstream compatibility.
- **Forked dependencies:** `gocommon` and `goflow` resolve to `weni-ai` forks via
  `replace` in `go.mod`. Bumping them is a contract-relevant change (Principle
  VII) and MUST be noted in `WENI-CHANGELOG.md`.
- **Layout:** `cmd/mailroom` (entrypoint), `runtime/` (config and clients), `web/`
  (HTTP API), `core/` (models, handlers, hooks, tasks, queues, msgio, runner),
  `services/` (ticketers, IVR, external services), `testsuite/` (test helpers and
  fixtures).
- **Configuration:** only through `runtime.Config` (file < `MAILROOM_*` env vars <
  CLI flags). New tunables MUST be added there with a `help` tag and a safe
  default.
- **Datastores:** PostgreSQL schema is owned by RapidPro. Mailroom MUST NOT
  introduce schema changes that RapidPro migrations do not define, and test
  fixtures in `mailroom_test.dump` MUST be kept in sync.

## Development Workflow and Quality Gates

- The full suite MUST pass with `go test ./... -p=1` (serial: tests share the
  `mailroom_test` database, Redis, and RabbitMQ) locally and in CI before merge.
- Code MUST be `gofmt`-formatted and pass `go vet`.
- New or changed behavior MUST ship with flow tests per Principle XII and adhere
  to Verification Integrity (Principle XIII). Coverage is reported to Codecov and
  SHOULD NOT decrease.
- Reviewers MUST check Principles II, III, IV, VII, IX, and X explicitly for any
  change touching `web/`, queue payloads, data access, or outbound HTTP
  integrations.
- Releases are cut by pushing a SemVer git tag. The `release` CI job publishes via
  goreleaser only after tests pass.

## Governance

- This constitution supersedes conflicting local practice. When it conflicts with
  the upstream sources (`weni-ai/vtex-cx-engineering-constitutions`), the
  engineering root prevails over the backend domain, and the backend domain
  prevails over this project layer.
- **Amendments** MUST be made by pull request, reviewed under Principle I, and
  regenerated or reconciled with the upstream sources via `setup-engineering`.
  Each amendment MUST update the Sync Impact Report and the version line below.
- **Versioning** of this document follows SemVer:
  - MAJOR: removing or redefining a principle;
  - MINOR: adding a principle or section, or materially expanding guidance;
  - PATCH: clarifications and wording fixes.
- **Compliance:** every `/speckit.plan` MUST include a Constitution Check against
  these principles. Violations MUST be justified in the plan's Complexity
  Tracking table. `/speckit.analyze` treats any conflict with a MUST as CRITICAL.
  Pull request reviews MUST verify compliance.

**Version**: 2.0.0 | **Ratified**: 2026-10-01 | **Last Amended**: 2026-12-09
