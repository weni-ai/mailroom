# Testes de contrato: plano

**Feature**: `005-sa-human-support-status` | **Contratos**: [README.md](./README.md) | **Pesquisa**: [../research.md](../research.md) (D-11)

Local dos testes: `core/humansupport/contract_test.go` (e `privacy_test.go`). Validador: `github.com/santhosh-tekuri/jsonschema/v6` (só em teste), com `AssertFormat()` ligado e os três schemas registrados por `$id`. A fonte é https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status/contracts . Os testes leem a cópia em `specs/005-sa-human-support-status/contracts/` (`human-support-shared.schema.json`, `events/courier-msg-metadata.schema.json`, `events/chats-room-callback.schema.json`).

## 1. Fixtures

| Fonte | Como é obtida |
|-------|---------------|
| Exemplos positivos | Campo `examples` dos próprios schemas: raiz do `courier-msg-metadata` (4), raiz do `chats-room-callback` (4), `$defs` do `human-support-shared` (`author` 5, `messageStatusUpdate` 2, `humanSupportEvent` 2, ids 1 cada). |
| Casos negativos | Construídos no teste, mutando um exemplo válido (uma mutação por caso). |
| Saída real | Enfileirada pelo código de produção (handler real + Redis real), lida de volta com `testsuite.AssertCourierQueues` ou `LRANGE` e validada. |

## 2. Testes positivos

| ID | O que prova |
|----|-------------|
| CT-01 | Os três schemas compilam em Draft 2020-12 e o `$ref` entre arquivos resolve. O `$id` de cada um contém `/1.0.0/`. |
| CT-02 | Todo exemplo de `courier-msg-metadata` valida. |
| CT-03 | Os 4 exemplos de `chats-room-callback` validam (`msg.create`, `room.update`, `typing.start`, `msg.read`). |
| CT-04 | Cada exemplo de callback, enviado ao handler real, produz a fila esperada, e **o `metadata` enfileirado valida** contra `courier-msg-metadata`. Para `msg.create`, valida também o `metadata` da linha em `msgs_msg`. |
| CT-05 | `started` e `ended` enfileirados validam; `occurred_at` tem exatamente 3 casas de milissegundo; o conjunto de chaves do `metadata` é exatamente o esperado (cobre F-09). |
| CT-06 | `delivered` e `read` enfileirados validam; `ids` únicos e dentro de 1 a 200. |
| CT-07 | Constantes de `contract.go` (`MaxStatusIDs`, `AuthorNameMaxLen`, `AuthorIDHexLen`, enums) coincidem com os valores lidos dos schemas. |

## 3. Casos negativos: saída (`courier-msg-metadata`)

Cada caso deve ser **rejeitado** pelo schema (e, quando for regra do mailroom, o código de produção nunca o produz).

| ID | Mutação do exemplo válido |
|----|---------------------------|
| CN-01 | `message_status` com chave extra (`read_at`) |
| CN-02 | `message_status.ids` com 201 itens |
| CN-03 | `message_status.ids` vazio |
| CN-04 | `message_status.ids` com item repetido |
| CN-05 | `message_status.status = "sent"` |
| CN-06 | `message_status.ids` com item fora do padrão (`"a b"`, 65 caracteres) |
| CN-07 | `human_support_event` sem `event_id` |
| CN-08 | `human_support_event.event = "accepted"` |
| CN-09 | `event_id` que não é UUID; `occurred_at` sem fuso |
| CN-10 | `action_type = "message_status"` sem o payload `message_status` (idem para `human_support_event`) |
| CN-11 | `action_type` desconhecido |
| CN-12 | `author` `human_agent` com `name` mas sem `id` |
| CN-13 | `author` com `last_name` ou `email` |
| CN-14 | `author.id` com `ha_` + 31 hex; com maiúsculas; sem prefixo |
| CN-15 | `author.type = "ai_agent"` ou `"contact"` |
| CN-16 | `author.name` com 81 caracteres |

## 4. Casos negativos: entrada (`chats-room-callback`)

O schema descreve o contrato; o handler segue D-10. Dois grupos:

| Grupo | Casos | Resultado esperado no schema | Resultado esperado no handler |
|-------|-------|------------------------------|-------------------------------|
| Violação estrutural | `msg.read` com 201 ids; `msg.read` com lista vazia; `typing.start`/`msg.read` sem `room`; `external_ids` que não é lista; `typing.start` sem `user` | Rejeita | `400`, nada enfileirado |
| Leitor tolerante (OQ-7) | chaves extras; e-mail inválido ou ausente; ids duplicados; id inválido numa lista com ids bons | Rejeita (ou não cobre) | **Aceita**: ignora o extra, `author` degradado, deduplica, descarta o inválido, enfileira o resto |

O segundo grupo existe para documentar a divergência intencional entre "o que o produtor deve mandar" e "o que o mailroom tolera".

## 5. Cenários de produto com contrato (resumo)

| Cenário (spec) | Verifica |
|----------------|----------|
| US1: `typing.start` de ticket WWC | 1 ação `typing_indicator` com `author`; contato certo; sem linha em `msgs_msg`. |
| US1: `msg.create` com `user` | `author` em `msgs_msg.metadata` e na fila; mensagem entregue como hoje. |
| US2: `msg.read` com ids | 1 ação `message_status` (`read`) com os ids válidos e únicos. |
| US2: encaminhamento ao ticket | 1 ação `delivered` por mensagem, endereçada à URN e ao canal da própria mensagem. |
| US3: abrir/fechar | `started`/`ended` com `event_id` fixo e `occurred_at` do ticket; repetição colapsa. |
| Escopo (MSC-007) | Ticket de outro ticketer, canal não WWC, org suspensa, contato inativo: fila vazia. |

## 6. Testes de privacidade (MSC-005)

Com um *hook* de teste do `logrus` e leitura da fila e de `msgs_msg`:

| ID | Verifica |
|----|----------|
| CP-01 | Nem o JSON da fila, nem `msgs_msg.metadata`, nem os logs contêm sobrenome, e-mail, o segredo do HMAC, a URN ou o texto de mensagem. |
| CP-02 | Em `author`, só `type`, `name`, `id`. |
| CP-03 | Segredo ausente: `author = {type: human_agent}`, contador de degradação incrementa, resposta ao atendente segue `200`. |
| CP-04 | Falha de enfileirar: o log tem IDs (ticket, contato, canal, projeto, `event_id`) e nenhuma URN. |

## 7. Execução

`go test ./core/humansupport/... -count=1 -p=1` (precisa de Postgres `mailroom_test`, Redis e RabbitMQ). Passos e variáveis em [../quickstart.md](../quickstart.md).
