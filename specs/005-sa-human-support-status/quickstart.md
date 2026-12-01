# Quickstart: validar o atendimento humano visível (mailroom)

**Feature**: `005-sa-human-support-status` | **Plano**: [plan.md](./plan.md) | **Modelo**: [data-model.md](./data-model.md) | **Contratos**: [contracts/README.md](./contracts/README.md)

Guia de validação. Não contém código de implementação; o passo a passo de construção virá em `tasks.md`.

## Pré-requisitos

- Go 1.23.5.
- Postgres 15 com o banco `mailroom_test` (como no CI), Redis 7 e RabbitMQ locais.
- Cópia dos três schemas em `contracts/` (fonte: https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status/contracts ). Os testes de contrato leem essa cópia.
- Dependência de teste `github.com/santhosh-tekuri/jsonschema/v6` baixada (`go mod download`).
- Nenhum segredo real: os testes definem um segredo falso por teste. Para uma execução manual, o segredo do `author` vem de `MAILROOM_HUMAN_SUPPORT_AUTHOR_SECRET` (qualquer valor de teste).

## Preparação

1. Subir os serviços de apoio e criar o banco de teste conforme o CI (`.github/workflows/ci.yml`, job de teste).
2. Conferir que o ambiente compila: `go build ./...`.

## Validação automática

| Etapa | Comando | Resultado esperado |
|-------|---------|--------------------|
| Pacote novo | `go test ./core/humansupport/... -count=1 -p=1` | Verde: `author`, `event_id` (vetores conhecidos), escopo, emissão, marco pendente e contratos. |
| Callback | `go test ./services/tickets/wenichats/ -count=1 -p=1` | Verde: `typing.start`, `msg.read`, `author` em `msg.create`, `room.update`, limites e `400`. |
| Abertura e fechamento | `go test ./core/handlers/... ./web/ticket/... -count=1 -p=1` | Verde: `started` após commit, `ended` por `POST /mr/ticket/close`, escopo. |
| Entrega ao ticket | `go test ./core/tasks/handler/... -count=1 -p=1` | Verde: `delivered` por mensagem, sem alterar o encaminhamento. |
| Modelos | `go test ./core/models/... -count=1 -p=1` | Verde: `RETURNING opened_on`, getters, ação sem `msgs_msg`. |
| Suíte inteira | `go test ./... -p=1` | Verde. Rodar depois do `go mod tidy` (o `go get` do validador sobe `x/text` e `x/sys`). |
| Lint e vulnerabilidades | os passos do CI (`go vet`, verificação de vulnerabilidades) | Sem achados novos. |

## Cenários (o que precisa estar provado)

| # | Cenário | Prova | Spec |
|---|---------|-------|------|
| 1 | `typing.start` de ticket `wenichats` com contato WWC | 1 ação `typing_indicator` com `author` na fila do courier; nenhuma linha nova em `msgs_msg`; resposta `200` | US1, MFR-003/004 |
| 2 | `msg.create` com `user` | Resposta entregue como hoje; `author` em `msgs_msg.metadata` e na fila | US1, MFR-002 |
| 3 | `msg.read` com ids válidos, inválidos e repetidos | 1 ação `message_status` `read` só com ids válidos e únicos; lista inválida → `400` | US2, MFR-015 a 017 |
| 4 | Mensagem do cliente encaminhada ao ticket | 1 `delivered` por mensagem, na URN e canal da mensagem; falha de encaminhamento → sem `delivered` | US2, MFR-018 a 020 |
| 5 | Abrir ticket (Flows e API) | `started` só depois do commit; `occurred_at` = `opened_on`; transação desfeita → nada na fila | US3, MFR-010 |
| 6 | Fechar ticket (`room.update` e `/mr/ticket/close`) | `ended` uma vez por transição; repetir o fechamento não gera novo evento; `event_id` igual nos dois caminhos | US3, MFR-011/013 |
| 7 | Redis falha na emissão de `started`/`ended` | Marco pendente gravado; o job reenvia; esgotadas as tentativas vai a `human_support:failed` com log de erro | MFR-031 |
| 8 | Fora de escopo (outro ticketer, canal não WWC, org suspensa, contato inativo, ticket sem URN WWC) | Fila vazia; abrir/fechar/responder inalterados | MSC-007, MFR-001/032 |
| 9 | Segredo ausente | `author = {type: human_agent}`; resposta ao atendente segue; contador de degradação sobe | MFR-007 |
| 10 | Privacidade | Fila, `msgs_msg` e logs sem sobrenome, e-mail, segredo, URN ou texto | MSC-005 |
| 11 | Contratos | Exemplos validam; negativos são rejeitados; saída real da fila valida | MSC-006 |

Detalhe dos casos de contrato: [contracts/contract-tests.md](./contracts/contract-tests.md).

## Verificação manual opcional

- Conferir o conjunto de contratos no repositório de specs do produto: https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status ([validate.sh](https://github.com/weni-ai/vtex-cx-experience-specs/blob/main/specs/009-sa-human-support-status/validate.sh), `ajv` via Node).
- Com mailroom e courier locais, abrir um ticket `wenichats` de um contato WWC, disparar um `typing.start` pelo callback (`POST /mr/tickets/types/wenichats/event_callback/{ticketer}/{ticket}`) e ler a fila do courier no Redis para ver a ação. Não colar URN, e-mail nem segredo em tickets ou chats.

## Critérios de pronto desta validação

- Todos os comandos acima verdes.
- MSC-001 a MSC-008 cobertos pelos cenários.
- `mr_human_support_enqueue_elapsed` visível em `/mr/metrics` (P95 ≤ 0,5 s medido em ambiente real, não no teste).
- `WENI-CHANGELOG.md` com a entrada 1.107.0.
