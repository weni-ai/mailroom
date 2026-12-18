# Engineering Spec Quality Checklist: Expose Referenced Contact Fields to `open_template`

**Purpose**: Validate the engineering spec before planning or implementation
**Created**: 2026-12-16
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
- [x] Backward compatibility or a deprecation path is stated for each breaking change (no breaking change; additive optional field)
- [x] Data model and migration reversibility are covered, or the feature persists nothing (persists nothing)
- [x] Peak load is declared as a peak, with its window — the feature adds no load path, so the Principle XI declaration does not apply; the spec says so explicitly
- [x] Observability states what is logged, with which context, and which correlation identifier
- [x] Failure handling states timeouts, retriable failures, bounds and idempotency
- [x] The trust boundary and the server-side authorization check are identified

## Verifiability

- [x] Every success or acceptance criterion maps to a test in this repository
- [x] Flow coverage covers complete use cases, not only isolated methods
- [x] Failure paths are covered, not only the success path
- [x] Rollout and rollback are described, and rollback is safe — rollback is safe only after removing `.contact.fields` references from configs; the spec states this ordering

## Constitution

- [x] Every principle this feature touches has a row in Constitution Alignment
- [x] Every departure from a MUST is justified in the spec, not left to the code (Principle III and V departures are justified in the table)
- [x] No obligation of the constitution is left as an unfilled placeholder

## Notes

- Both clarification questions (trace retention of field values; redaction policy) were answered with the recommended options. They are recorded under Open Questions and Implementation Decisions. No `[NEEDS CLARIFICATION]` markers remain.
- Validation iteration 2 (after answers): all items pass.
- Known risk recorded in the spec, not a failing item: structural JSON injection through raw interpolation of field values is inherited from the text-based `open_template`. It is mitigated by the mandated `{{json ...}}` docs.
