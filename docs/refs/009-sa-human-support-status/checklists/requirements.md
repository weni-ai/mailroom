# Specification Quality Checklist: Atendimento humano visível no Shopping Assistant

**Purpose**: Validate specification completeness and quality against the constitution before clarification, the FDD, and ratification
**Created**: 2026-11-03
**Feature**: [spec.md](../spec.md)

## Content Quality

- [x] No technical decisions or implementation details (architecture, technologies, services, APIs, data schemas, code); technical hypotheses only as non-binding context in Inputs for Architecture & Engineering
- [x] Focused on user value and business needs
- [x] Written for non-technical stakeholders
- [x] All mandatory sections completed; sections that do not apply state why
- [x] The spec covers exactly one independently testable MVR

## Requirement Completeness

- [x] No open questions, [NEEDS CLARIFICATION] markers, or placeholders remain
- [x] Every user answer is applied to the spec and logged under Clarifications
- [x] Requirements are testable and unambiguous (RFC 2119 language)
- [x] Success criteria are measurable, technology-agnostic, and state how they are measured
- [x] All acceptance scenarios are defined (Given/When/Then), including MUST NOT scenarios
- [x] Edge cases cover every dimension of the constitution, or state why a dimension does not apply
- [x] Scope is clearly bounded, including platforms and layouts
- [x] Premises have a source (confirmed by the user, or observed in the current product), and dependencies are identified

## Usability

- [x] Every journey describes the interaction step by step
- [x] States and defaults are defined for every screen, panel, or component touched
- [x] Multiple instances and context switching are defined (per-instance state, switching, events in instances not being viewed, continuity), or not applicable with the reason
- [x] Interruptions, concurrency, stability, and feedback and timing are defined
- [x] Forbidden behaviors (MUST NOT) are listed
- [x] Every visual element and non-visual behavior is marked as reused (naming the existing one) or new (with the reason)

## Roles, Permissions & Privacy

- [x] Roles & Permissions uses canonical names from `.specify/context/roles.md`, covers roles with no access, the unauthorized experience, and role changes during a session
- [x] Privacy & Data Protection inventories every personal data item (classification, purpose, exposure by role, retention, export and links, sharing including AI providers, international transfer, data subject rights), or states that no personal data is handled and why

## Handoff

- [x] Inputs for Architecture & Engineering are complete (affected surfaces and teams, data and persistence expectations, interactions with other modules, volume and scale, perceived performance and availability, privacy impact, measurement needs, rollout and compatibility, technical hypotheses or "None")
- [x] Binding decisions are product decisions, consistent with both visions
- [x] Decisions to Validate in the FDD lists question, decision, alternatives, and impact for each item, or reads "None"
- [x] Decision Log records every change since the first version with its reason, source, and affected IDs

## Notes

- Validation iteration 1 found three behaviors written without a PM decision (long Agent names, timestamps in the merchant test and preview, messages from before the launch). They were asked as Q49 to Q51 and applied to FR-004, FR-010, FR-025, BD-004, and Edge Cases.
- Validation iteration 1 also found a conflict between Q41 (validate the Engage dependency in the FDD) and Q45 (nothing to validate in the FDD). It was asked as Q46 and resolved: Decisions to Validate in the FDD reads "None".
- UI copy is the base approved by the PM (Q26). Design may adjust the wording in the final prototype (Golden Path stage 3), keeping the meaning; each adjustment is recorded in the Decision Log. The EN and ES accessibility labels were translated from the approved pt-BR labels (Q39) and follow the same rule.
- Only one success criterion (SC-001) was chosen by the PM (Q37).
- Amendment of 2026-11-24 (read-confirmation setting in the Live Desk, from the trio's comment): revalidated against every item above. Open points were asked as Q52 to Q65 and applied to Scope, Roles & Permissions, Journey 2, FR-019, FR-020, FR-043, FR-044, FR-047 to FR-053, NFR-005, Design & Usability Vision, Privacy & Data Protection, Edge Cases, Inputs for Architecture & Engineering, BD-001, BD-002, BD-005, BD-006, BD-009, SC-002, and Premises & Dependencies. The earlier answers Q9, Q21, and Q43 were revised or qualified and annotated. The technical hypothesis from the trio (the read status no longer forwarded when the setting is off) appears only under Inputs for Architecture & Engineering, labeled non-binding. Decisions to Validate in the FDD still reads "None" (Q62). The item "Expansion conversation catalog entry" was added as "Not applicable". The setting's screen (name, position, and copy) is defined by Engage and is recorded as a dependency (Q59).
- The architecture document of this spec (branch `009-sa-human-support-status-architecture`) inherits the decisions affected by this amendment and needs re-review (constitution, Principle X): the read status, the setting, and the release gate (BD-006).
