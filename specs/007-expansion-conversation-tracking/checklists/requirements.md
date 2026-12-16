# Engineering Spec Quality Checklist: Expansion conversation tracking — opt-out signal and inbound pass-through (Mailroom slice)

**Purpose**: Validate the engineering spec before planning or implementation
**Created**: 2026-12-16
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

- Validation iteration 1 (pass-through only): all items passed; Q1 open.
- Validation iteration 2 (after Q1 = detect `opt_out` in Mailroom): all items pass; no `[NEEDS CLARIFICATION]` markers remain.
- SC-001 and SC-002 are mapped explicitly as "not this repository" (owned by `expansion-metrics-ms`). SC-004 is covered for the Mailroom hop by flow tests (typed phrase, button payload, coexistence with `ctwa`, pass-through, no-match), and end to end by the architecture's Phase 3 run.
- The persisted-state section was removed: the feature persists nothing in Mailroom (`msgs_msg.metadata` is not rewritten).
- Justified departure (Constitution XVIII): the Product Spec is pinned by commit `0879e837`, not by a tag, because no tag exists yet. Re-pin to `013-expansion-conversation-tracking-v1` (and the architecture doc to `arch-v1`) before the implementation PR merges.
- Pre-Phase-3 action (not a blocker): the PM confirms the default `MAILROOM_EXPANSION_OPT_OUT_PHRASES` list.
