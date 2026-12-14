# Engineering Spec Quality Checklist: Handle seller echo

**Purpose**: Validate the engineering spec before planning or implementation
**Created**: 2026-12-14
**Feature**: [spec.md](../spec.md)

## Inheritance

- [x] Exactly one Product Spec is referenced
- [x] Pinned version is an immutable commit or tag, not a bare URL or ID
- [x] The inheritance section matches the format required by the constitution, field for field
- [x] Architecture doc is either `none` or pinned by commit/tag
- [x] Inherited binding decisions are listed
- [x] The spec does not redefine problem, scope rationale, user journeys or success criteria
- [x] Divergences is `none`, or links to an amendment in the product repository

## Technical Completeness

- [x] Scope in this repository is bounded, and what other repos own is named
- [x] Current state references real paths in this codebase
- [x] Technical approach names the components affected and the flow between them
- [x] Every changed public interface appears in Contracts with its SemVer impact
- [x] Backward compatibility or a deprecation path is stated for each breaking change
- [x] Data model and migration reversibility are covered, or the feature persists nothing
- [x] Peak load is declared as a peak, with its window
- [x] Observability states what is logged, with which context, and which correlation identifier
- [x] Failure handling states timeouts, retriable failures, bounds and idempotency
- [x] The trust boundary and the server-side authorization check are identified

## Verifiability

- [x] Every success or acceptance criterion maps to a test in this repository
- [x] Flow coverage covers complete use cases, not only isolated methods
- [x] Failure paths are covered, not only the success path
- [x] Rollout and rollback are described, and rollback is safe

## Constitution

- [x] Every principle this feature touches has a row in Constitution Alignment
- [x] Every departure from a MUST is justified in the spec, not left to the code
- [x] No obligation of the constitution is left as an unfilled placeholder

## Notes

- Validation passed on 2026-12-14. No `[NEEDS CLARIFICATION]` markers.
- Pinned version is commit `f43c28db9e910f8029f7528159283653c0cec5f9` (`origin/023-wa-coexistence-seller`). That commit has no tag. The departure from the constitution's tagging sentence is recorded under Principle XVIII.
- SC-003 (connection under 5 minutes) is mapped in Test Strategy to the Integrations slice of the same product spec. This repository does not connect numbers. SC-001 and SC-002 map to handler flow tests here.
- Safe rollback is revert Courier first, then Mailroom. The new table stays. Reverting Mailroom while Courier still pushes `seller_msg_event` stops that contact's queue; that order is called out in Rollout and Rollback.
- Principle X departure (gap cron does not drop the row after a finite attempt cap) is justified in Constitution Alignment by FR-019.
