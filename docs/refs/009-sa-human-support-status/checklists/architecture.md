# Architecture Document Checklist: Atendimento humano visível no Shopping Assistant

**Purpose**: Validate the architecture document before approval
**Created**: 2026-11-23
**Document**: [architecture.md](../architecture.md)

## Inheritance

- [x] Exactly one Product Spec is referenced, pinned by commit or tag — *Inheritance from Product Spec*: commit `5dbf6b3` (emenda de 2026-11-24, re-fixada pelo Gate 0); a Product Spec ainda não tem tag (registrado em *Risks*).
- [x] Every BD-* that constrains the design is listed — `BD-001` a `BD-009`.
- [x] Nothing redefines problem, scope, journeys or success criteria — o documento só cita FR, NFR e BD; não há seção de problema, escopo ou jornadas.
- [x] No decision contradicts a BD-*; Divergences is `none` or links to an amendment — *Divergences*: none. O ajuste de texto das Premissas da Product Spec é recomendação, sem contradição (*Risks*).

## Assessment

- [x] Every criterion has evidence from the Product Spec — tabela *Assessment*.
- [x] The verdict follows from the criteria and was confirmed by the user — `full` (critérios 4, 5 e 6), confirmado pela referência técnica em 2026-11-23.
- [x] Only the sections required by the verdict are present — `full`: todas as seções do template.

## Boundaries

- [x] Every impacted repository appears in the Impact Map with its role — seis repositórios; Flows, front-end do Live Desk, Crowdin, Design e QA em *External dependencies*.
- [x] Every decision crosses a boundary (no internal schema, modules or frameworks) — AD-001 a AD-009 tratam de contratos, origem de eventos, ownership, liberação e onde a confirmação de leitura é aplicada; nenhuma coluna, índice ou módulo interno é fixado.
- [x] Every decision lists alternatives and consequences — todos os AD.
- [x] Every binding decision names who decided it — AD-001 a AD-007: Paulo Bernardo, 2026-11-23; AD-009: Paulo Bernardo, 2026-11-24. AD-008 é `guidance`, aguardando confirmação.

## Contracts

- [x] Every contract has a machine-readable file, a producer and its consumers — tabela *Contracts*.
- [x] The Contracts table is the complete index: every file under `contracts/` has a row, and every row's file exists — 7 arquivos, 7 linhas.
- [x] Every contract file passed lint, or the report says lint did not run — `@redocly/cli lint` sem erros nem avisos nos dois OpenAPI; JSON Schemas compilados com Ajv (draft 2020-12), todos os `examples` válidos e 4 casos negativos rejeitados.
- [x] Every response and event has examples usable as mocks — `examples` em todas as respostas OpenAPI, em todos os eventos e frames e na API pública.
- [x] Error model, authorization failure, idempotency and correlation ID are defined — *Cross-Cutting Conventions*.
- [x] Each side's constitution is honored on its own side of the contract — campo *Constitution constraints honored* de cada AD.
- [x] Compatibility and deprecation are stated for every changed contract — coluna *Backward compatible* e *Compatibility and Deprecation*.

## Delivery

- [x] What each repository can build in parallel against mocks is stated — *Delivery Sequence and Parallelism*.
- [x] Deploy order, flags and compatibility window are stated — passos 1 a 6, lista do socket (AD-007) e janela até a liberação geral.
- [x] Binding NFRs are quantified, with peak and window (full only) — latência, expiração e taxa por evento quantificadas, com linha de base medida em produção (5 min em 30 dias e 1 h em 24 h) e limites superiores por fluxo. Ficam pendentes, em *Risks* e bloqueando o passo 6: os picos de 1 minuto, a parcela do Shopping Assistant e a taxa de novas conexões no socket.
- [x] Data ownership and consistency are stated for every shared entity (full only) — tabela *Data*.
