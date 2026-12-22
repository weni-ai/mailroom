# Engineering Spec Quality Checklist: Handle Instagram DM handoff

**Purpose**: Validate the engineering spec before planning or implementation
**Created**: 2026-12-22
**Feature**: [spec.md](../spec.md)

## Origin

- [x] Product Spec is `none`, and the origin section matches the format required by the constitution, field for field
- [x] Problem and acceptance criteria are concrete and observable
- [x] Every acceptance criterion maps to a test in this repository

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

- Validation passed on 2026-12-22. No `[NEEDS CLARIFICATION]` markers.
- Origin is engineering: Product Spec is `none`. Courier contract `specs/016-ig-dm-handoff/contracts/ig-dm-handoff.md` is a consumed interface, not a Product Spec.
- AC-M1 through AC-M6 map to `HandleEvent` flow tests in Test Strategy.
- Safe rollback is clear `route_secondary_dm_to_human` first, drain leftover `ig_dm_handoff` tasks, then roll Mailroom back. Reverting Mailroom while flag 2 is on stops that contact's queue.
- Lite cycle: ready for `/speckit-implement`. `/speckit-plan` remains optional.
