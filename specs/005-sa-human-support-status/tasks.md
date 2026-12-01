# Tasks: Atendimento humano visível no Shopping Assistant (mailroom)

**Feature**: `005-sa-human-support-status` | **Spec**: [spec.md](./spec.md) | **Plano**: [plan.md](./plan.md) | **Pesquisa**: [research.md](./research.md) | **Modelo**: [data-model.md](./data-model.md) | **Contratos**: [contracts/README.md](./contracts/README.md) | **Testes de contrato**: [contracts/contract-tests.md](./contracts/contract-tests.md) | **Quickstart**: [quickstart.md](./quickstart.md)

**Input**: Design documents de `/specs/005-sa-human-support-status/`

**Testes**: incluídos. A spec exige um teste de fluxo por cenário de aceitação (Princípio X da constituição: sucesso e falha pelo handler real, Redis e fila reais) e o plano de testes de contrato já está definido em `contracts/contract-tests.md`. Os testes são escritos antes da implementação de cada história e devem falhar antes dela.

**Organização**: tarefas agrupadas por história de usuário (US1 marcos, US2 Entregue e Lida, US3 autor e digitação), para que cada uma seja implementada e testada sozinha.

## Formato: `[ID] [P?] [Story] Descrição`

- **[P]**: pode rodar em paralelo (arquivos diferentes, sem dependência de tarefa incompleta)
- **[Story]**: história a que a tarefa pertence (US1, US2, US3). Ausente em Setup, Fundação e Polimento.
- Caminhos exatos em cada descrição. IDs `MFR-`, `MSC-`, `AD-`, `D-`, `F-` referem a spec, plano e pesquisa.

## Convenções

- Módulo Go: `github.com/nyaruka/mailroom`. Testes de fluxo usam `testsuite` com `mailroom_test`, Redis e RabbitMQ (como no CI).
- Nenhum segredo real em fixture: o segredo do HMAC de teste é definido por teste.
- Nenhuma chamada real ao chats-engine, ao courier ou ao socket nos testes (mocks/dublês).
- Os schemas pinados em `contracts/` não são editados à mão. A fonte é https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status .

---

## Fase 1: Setup (infraestrutura compartilhada)

**Objetivo**: preparar dependência de teste e pré-requisitos de leitura dos contratos.

- [X] T001 Adicionar a dependência só de teste `github.com/santhosh-tekuri/jsonschema/v6 v6.0.3` com `go get -t` e rodar `go mod tidy` (sobe `golang.org/x/text` e `golang.org/x/sys` indiretos) em `go.mod` e `go.sum`
- [X] T002 [P] Verificar que `specs/005-sa-human-support-status/contracts/` (cópia de https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status/contracts , com `events/courier-msg-metadata.schema.json`, `events/chats-room-callback.schema.json` e `human-support-shared.schema.json`) está versionado no repositório e é lido por caminho relativo na raiz do repo; registrar o resultado na descrição do PR (pré-requisito de research.md D-11)

---

## Fase 2: Fundação (pré-requisitos bloqueantes)

**Objetivo**: tipos do contrato, helpers puros, emissão limitada, configuração, métricas e validador de contrato. **Nenhuma história começa antes desta fase.**

- [X] T003 [P] Adicionar `ChannelTypeWWC = "WWC"` em `core/models/channels.go` (F-11)
- [X] T004 [P] Alterar `insertTicketSQL` para `RETURNING id, opened_on` em `core/models/tickets.go`, preencher `Ticket.OpenedOn` após `InsertTickets` e adicionar os getters `OpenedOn() time.Time` e `ClosedOn() *time.Time` (F-05, data-model §1)
- [X] T005 [P] Adicionar `NewCourierActionMsg(org, channel, contactID, urn, metadata)` em `core/models/msgs.go`: UUID v4 novo, `direction=O`, `status=Q`, `msg_count=1`, `high_priority=false`, `topup_id` nulo, `text` vazio, sem `id` de banco; **nunca** inserida em `msgs_msg` (D-02, MFR-004, MFR-005)
- [X] T006 [P] Adicionar em `runtime/config.go` os campos `HumanSupportAuthorSecret` (`MAILROOM_HUMAN_SUPPORT_AUTHOR_SECRET`, padrão vazio, `help` sem valor real), `HumanSupportEmitTimeoutMs` (1000), `HumanSupportPendingMaxAttempts` (8), `HumanSupportPendingBackoffSeconds` (30), `HumanSupportPendingBackoffMaxSeconds` (900), `HumanSupportPendingTTLHours` (24), `HumanSupportPendingIntervalSeconds` (30) e `HumanSupportPendingBatchSize` (100), todos com tag `help` e validação de faixa (data-model §5; MFR-007, MFR-030)
- [X] T007 [P] Adicionar em `runtime/metrics/metrics.go` as métricas `mr_human_support_action_total{action,outcome}`, `mr_human_support_enqueue_elapsed{action}` (resumo) e `mr_human_support_pending_size` (gauge), sem ID de contato ou URN nos rótulos (D-12, MSC-002)
- [X] T008 Criar `core/humansupport/contract.go` com as constantes do contrato (`ActionTypeTypingIndicator`, `ActionTypeHumanSupportEvent`, `ActionTypeMessageStatus`, `AuthorTypeHumanAgent`, `AuthorIDPrefix`, `AuthorIDHexLen`, `AuthorNameMaxLen`, `EventStarted`, `EventEnded`, `StatusDelivered`, `StatusRead`, `MaxStatusIDs`) e as structs `Author`, `HumanSupportEvent`, `MessageStatusUpdate`, `ActionMetadata`, `RoomCallbackUser` (sem `last_name`), `TypingStartContent`, `MsgReadContent`, `ReplyMetadata`, com as tags `json` de `contracts/README.md` §3 (MFR-003, MFR-030, F-08)
- [X] T009 [P] Criar `core/humansupport/eventid.go` com a função `EventID(ticketUUID, event)` que calcula UUIDv5 por `crypto/sha1` com o namespace `4d3f6c0e-8a52-4b1d-9e7f-3a1c5b9d2e60` e o nome `"<ticket_uuid>:started"` ou `"<ticket_uuid>:ended"` (D-07, MFR-013); criar `core/humansupport/eventid_test.go` com os vetores de `research.md` D-07 (`uuid5(DNS,"www.example.com")` = `2ed6657d-e927-568b-95e1-2665a8aea6a2`; ticket `e0fa6b4b-92c2-4906-98dc-e1a9f6b141d2` → `started` `2d7cc97b-afbb-567b-847a-b3bdd509b547` e `ended` `cd10052a-44d7-51c9-83b6-499f068b9f17`)
- [X] T010 Criar `core/humansupport/target.go` com `SelectWWCURN(preferred, urns)` (função pura: URN preferida se for de canal WWC; senão a primeira de canal WWC; senão vazio) e `ResolveTarget(ctx, rt, oa, ticket) (*Target, error)` que retorna `nil, nil` fora de escopo, nessa ordem: ticketer `wenichats` (sem I/O), URN gravada em `config["human-support-urn"]` (ou única URN WWC do contato para ticket antigo, F-13), canal existe em `oa` e é do tipo WWC, organização não suspensa, contato ativo (D-04, D-05, MFR-001, MFR-032); depende de T003 e T008
- [X] T011 Criar `core/humansupport/emit.go` com o núcleo de emissão `queueAction(ctx, rt, target, metadata)`: `context.WithTimeout` com `HumanSupportEmitTimeoutMs`, `rt.RP.GetContext`, `DoWithTimeout`, execução em goroutine com `select` em `ctx.Done()` (canal com buffer 1), `recover` que converte o `panic` do `assert` de `QueueCourierMessages` em erro, e `msgio.QueueCourierMessages` direto (não `SendMessages`) com a mesma prioridade das respostas de ticket (D-02, D-09, F-02, F-03, F-04, MFR-005, MFR-028); depende de T005, T006, T007, T008
- [X] T012 [P] Criar `core/humansupport/contract_test.go` com o carregamento dos três schemas de `specs/005-sa-human-support-status/contracts/` (fonte: https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status/contracts ) em tempo de teste, compilação em Draft 2020-12 com `AssertFormat()` ligado e registro por `$id`, e os testes CT-01 (`$id` contém `/1.0.0/`), CT-02 (exemplos de `courier-msg-metadata`), CT-03 (exemplos de `chats-room-callback`) e CT-07 (constantes de `contract.go` iguais aos valores dos schemas) (contracts/contract-tests.md §2); depende de T001, T008
- [X] T013 [P] Adicionar em `core/humansupport/contract_test.go` os casos negativos de saída CN-01 a CN-16 e de entrada do grupo "violação estrutural" (contracts/contract-tests.md §3 e §4), mutando um exemplo válido por caso; depende de T012
- [X] T014 Refatorar `handleEventCallback` em `services/tickets/wenichats/web.go` para ler o corpo com limite `callbackMaxBodyBytes` (1 MiB, constante nomeada) e responder `400` se estourar, mantendo a ordem atual (ticket `404`, `OrgAssets` `400`, tipo) e o comportamento de `msg.create` e `room.update` sem mudança (F-07, MFR-009, D-10); deixar o `switch` de tipo pronto para os casos novos; criar teste de regressão em `services/tickets/wenichats/web_test.go` que prova que `msg.create` e `room.update` do fixture atual não mudam de resposta (MSC-006)

**Checkpoint**: tipos, escopo, emissão limitada, configuração, métricas, validação de contrato e limite de corpo prontos. As histórias podem começar.

---

## Fase 3: História 1 - Marcos de início e fim do atendimento (Prioridade P1) 🎯 MVP

**Objetivo**: enfileirar `human_support_event` `started` ao abrir e `ended` ao fechar ticket `wenichats` de contato WWC, com recuperação de marco pendente.

**Teste independente**: abrir e fechar um ticket `wenichats` de contato com URN WWC e conferir na fila do `courier` duas ações válidas com `occurred_at` igual a `opened_on` e `closed_on`; repetir com contato de WhatsApp (nada enfileirado); derrubar o Redis e conferir que o ticket abre e fecha igual.

### Testes da História 1 (escrever antes da implementação; devem falhar)

- [X] T015 [P] [US1] Teste de fluxo em `core/handlers/ticket_opened_test.go`: evento "ticket aberto" de contato com URN WWC grava `human-support-urn` no `config` e enfileira `started` com `occurred_at` igual ao `opened_on` gravado e `event_id` = `EventID(ticket, started)`; contato sem URN WWC ou ticketer diferente de `wenichats` não enfileira nada (US1 cenários 1 e 6, MFR-032)
- [X] T016 [P] [US1] Teste de fluxo em `web/ticket/open_test.go`: `POST /mr/ticket/open` com contato WWC enfileira `started` depois do commit; com a transação desfeita (falha de `InsertTickets`) nenhum `started` é enfileirado (US1 cenário 8, MFR-010)
- [X] T017 [P] [US1] Teste de fluxo em `services/tickets/wenichats/web_test.go`: `room.update` de ticket aberto WWC fecha o ticket, responde `200 {"status":"handled"}` e enfileira um `ended` com `occurred_at` igual ao `closed_on`; um segundo `room.update` responde `200` sem novo `ended` (US1 cenários 2 e 4, MFR-011)
- [X] T018 [P] [US1] Teste de fluxo em `web/ticket/close_test.go`: `POST /mr/ticket/close` enfileira um `ended` por ticket WWC que transitou de aberto para fechado; ticket já fechado não gera `ended`; ticket de outro ticketer não enfileira nada (US1 cenário 3, MFR-011, MSC-007)
- [X] T019 [P] [US1] Teste de fluxo em `core/humansupport/emit_test.go`: `started` e `ended` do mesmo ticket têm `event_id` diferentes; a mesma transição processada duas vezes tem o mesmo `event_id` (US1 cenário 5, MFR-013, MSC-004)
- [X] T020 [P] [US1] Teste de falha em `core/humansupport/pending_test.go` (usa Redis real): falha da fila do `courier` com Redis aceitando o registro → ticket abre/fecha normalmente, registro pendente gravado com `event_id`, `event`, `occurred_at`, canal e URN, `room.update` responde `200` (US1 cenário 7, MFR-031, MFR-002)
- [X] T021 [P] [US1] Teste de falha em `services/tickets/wenichats/web_test.go`: Redis indisponível (registro pendente não gravado) no `room.update` → resposta `500`; ticket permanece fechado no banco (Edge Cases, MFR-031, MSC-003)
- [X] T022 [P] [US1] Teste de job em `core/humansupport/cron_test.go`: registro pendente é reenfileirado na rodada seguinte; falha transitória incrementa `attempts` e dobra o backoff até o teto de 900 s; ao esgotar 8 tentativas o registro vai para `human_support:failed` (sem TTL) com log só com IDs; registro ilegível ou com `v` desconhecido vai direto a `human_support:failed` sem nova tentativa; alvo fora de escopo é removido com log de info; duas instâncias rodando a rodada não reenfileiram o mesmo marco (trava Redis) (MSC-008, MFR-031, D-08, Princípio VIII)
- [X] T023 [P] [US1] Teste de fluxo de transação em `core/hooks/emit_human_support_started_test.go`: o gancho pós-commit só dispara quando a transação de abertura foi confirmada (MFR-010)

### Implementação da História 1

- [X] T024 [US1] Criar `core/humansupport/pending.go` com o store Redis do marco pendente: `PendingRecord` (JSON, `v: 1`, campos de `data-model.md` §4, sem URN, nome ou e-mail), `human_support:pending:<event_id>` (string com `EX` = TTL), `human_support:pending` (ZSET, score = epoch da próxima tentativa) e `human_support:failed` (HASH sem TTL); operações `Save`, `Remove`, `Due`, `MoveToFailed`; cada uma com timeout de contexto (D-08, MFR-031, Princípio VII)
- [X] T025 [US1] Implementar em `core/humansupport/emit.go` as funções `EmitStarted(ctx, rt, oa, ticket)` e `EmitEnded(ctx, rt, oa, ticket)`: `occurred_at` = `opened_on`/`closed_on` em UTC, RFC 3339 com 3 casas de milissegundos (µs arredondado, ms truncado, F-06), `event_id` por `EventID`, destino por `ResolveTarget`, enfileiramento por `queueAction`; em falha, gravar o marco pendente (T024) e registrar o erro só com IDs; retornar erro só se nem o pendente puder ser gravado (MFR-002, MFR-010, MFR-011, MFR-012, MFR-031); depende de T010, T011, T024
- [X] T026 [US1] Criar `core/humansupport/cron.go` com o job de reenvio registrado por `cron.Start(quit, rt, "human_support_pending", interval, false, fn)` (trava Redis do `utils/cron`), que processa até `HumanSupportPendingBatchSize` registros vencidos por rodada, aplica o backoff e as regras de T022, remove a chave e o índice só depois do enfileiramento bem-sucedido, e registra membros expirados do índice como erro (D-08, MFR-031, Princípio IX); depende de T024, T025
- [X] T027 [US1] Registrar o job de T026 na inicialização do mailroom (onde os crons já são iniciados em `mailroom.go` ou no pacote de inicialização equivalente), e expor `mr_human_support_pending_size` com o tamanho do ZSET (T007, D-12); depende de T026
- [X] T028 [US1] Criar `core/hooks/emit_human_support_started.go` com o gancho pós-commit que chama `humansupport.EmitStarted` para cada ticket `wenichats` aberto na transação, sem fazer I/O para ticket de outro ticketer (D-03, MFR-010); depende de T025
- [X] T029 [US1] Alterar `core/handlers/ticket_opened.go`: ao montar o ticket, gravar `config["human-support-urn"]` com `SelectWWCURN` quando o contato tem URN WWC (sem regravar depois, data-model §1) e anexar o gancho de T028 pós-commit (Fluxo de abertura pelo Flows, research.md 2a); depende de T028, T010
- [X] T030 [US1] Alterar `web/ticket/open.go`: gravar `config["human-support-urn"]` com a mesma regra de `SelectWWCURN` e chamar `humansupport.EmitStarted` depois do `tx.Commit()`, sem alterar o resultado da API (research.md 2b, MFR-010, MFR-032); depende de T025, T010
- [X] T031 [US1] Alterar `services/tickets/wenichats/web.go` no `room.update`: capturar se o ticket estava aberto antes de `tickets.Close` e, em transição real, chamar `humansupport.EmitEnded`; falha que não consegue gravar o pendente responde `500`, falha coberta pelo pendente responde `200 {"status":"handled"}` (D-03, MFR-011, MFR-031, MFR-009); depende de T025
- [X] T032 [US1] Alterar `web/ticket/close.go`: para cada ticket de `evts` que transitou de aberto para fechado, chamar `humansupport.EmitEnded` de forma explícita após o fechamento; falha só registrada (D-03, MFR-011); depende de T025

**Checkpoint**: a História 1 funciona sozinha. Testes T015 a T023 passam; abrir, fechar e encaminhar não mudam de resultado com o Redis derrubado.

---

## Fase 4: História 2 - Entregue e Lida (Prioridade P1)

**Objetivo**: enfileirar `message_status` `delivered` quando o repasse ao Live Desk dá certo, e `message_status` `read` a partir do callback `msg.read`.

**Teste independente**: enviar o example `msg.read` e conferir `200` e uma ação `read` com os dois ids; entregar uma mensagem WWC com `external_id` válido ao worker, com o `Forward` dublê respondendo 2xx, e conferir um `delivered`; com o `Forward` falhando, nada é emitido.

### Testes da História 2 (escrever antes da implementação; devem falhar)

- [X] T033 [P] [US2] Teste de fluxo em `services/tickets/wenichats/web_test.go`: o example `msg.read` (`msg_1793195220123_k3j9x2` e `msg_1793195231456_p0q8w1`) responde `200 {"status":"handled"}` e enfileira uma ação `message_status` `read` com exatamente esses ids e sem horário (US2 cenário 1, MFR-016)
- [X] T034 [P] [US2] Teste de fluxo em `services/tickets/wenichats/web_test.go`: `msg.read` com 200 ids é aceito e vira uma ação com 200 ids; com 201 ids, lista vazia, `room` ausente ou `external_ids` que não é lista responde `400` e não enfileira nada; ticket desconhecido responde `404`; ticket que não é de contato WWC responde `200` sem enfileirar (US2 cenários 2 e 3, MFR-015)
- [X] T035 [P] [US2] Teste de fluxo em `services/tickets/wenichats/web_test.go`: ids fora de `^[A-Za-z0-9_-]{1,64}$` são descartados, ids repetidos são removidos mantendo a ordem, os válidos seguem; se nenhum resta responde `200` sem enfileirar (US2 cenário 4, MFR-017, D-10)
- [X] T036 [P] [US2] Teste de falha em `services/tickets/wenichats/web_test.go`: `msg.read` válido com a fila do `courier` falhando responde `500` para o `chats-engine` repetir (US2 cenário 11, MFR-033)
- [X] T037 [P] [US2] Teste de fluxo em `core/tasks/handler/worker_test.go`: mensagem WWC com `external_id` válido e ticket `wenichats` aberto com `Forward` dublê com sucesso enfileira um `delivered` com `ids = [external_id]` endereçado à URN e ao canal da mensagem; dois tickets abertos com sucesso geram um único `delivered` (US2 cenários 5 e 8, MFR-018)
- [X] T038 [P] [US2] Teste de falha em `core/tasks/handler/worker_test.go`: `Forward` falhando não emite `delivered`; mensagem sem `external_id` ou com `external_id` fora do formato não emite `delivered`; em todos os casos gatilhos, sessão e fluxo seguem como hoje (US2 cenários 6 e 7, MFR-019); Redis indisponível no `delivered` não muda o resultado do `Forward` (US2 cenário 9, MFR-002)
- [X] T039 [P] [US2] Teste de unidade em `core/humansupport/ids_test.go`: `FilterExternalIDs` aceita o padrão `^[A-Za-z0-9_-]{1,64}$`, descarta não-string e formato inválido, remove duplicados mantendo ordem, e verifica o limite de 200 sobre a contagem antes do descarte (D-10)

### Implementação da História 2

- [X] T040 [P] [US2] Criar `core/humansupport/ids.go` com `ClientMessageIDPattern` (regex do contrato), `FilterExternalIDs(raw []interface{}) []string` (descarta ids inválidos, deduplica preservando ordem) e a verificação de contagem 1..`MaxStatusIDs` feita antes do descarte (D-10, MFR-017); depende de T008
- [X] T041 [US2] Implementar em `core/humansupport/emit.go` as funções `EmitRead(ctx, rt, oa, ticket, ids)` (um único lote de até 200 ids, retorna erro para o chamador, MFR-033) e `EmitDelivered(ctx, rt, oa, ticket, channel, urn, externalID)` (endereça a URN e o canal da própria mensagem montando a URN com `urns.NewURNFromParts(scheme, path, "id=<urnid>&channel=<uuid>", "")`, só loga e mede, MFR-018, MFR-019); depende de T011, T040
- [X] T042 [US2] Adicionar em `services/tickets/wenichats/web.go` o caso `msg.read`: validar `content.room` como UUID e `external_ids` como lista de 1 a 200 antes do descarte, chamar `FilterExternalIDs`, `ResolveTarget` (fora de escopo → `200` sem enfileirar), `EmitRead`; falha da fila → `500`; lista vazia após descarte → `200` sem enfileirar (MFR-015, MFR-016, MFR-017, MFR-033); depende de T014, T041
- [X] T043 [US2] Alterar `core/tasks/handler/worker.go` (~linha 593): capturar o retorno de `ForwardIncoming` por ticket sem mudar a ordem do laço nem o tratamento da mensagem; depois do laço, se algum ticket `wenichats` de contato WWC teve sucesso e `MsgExternalID` é válido, chamar `humansupport.EmitDelivered` uma única vez (MFR-018, MFR-019, MFR-002, Princípio XII); depende de T041

**Checkpoint**: a História 2 funciona sozinha. Testes T033 a T039 passam; o tratamento de mensagens recebidas não mudou.

---

## Fase 5: História 3 - Autor nas respostas e digitação (Prioridade P2)

**Objetivo**: montar `author` (primeiro nome e ID opaco HMAC) nas respostas do atendente e traduzir `typing.start` em ação `typing_indicator` com `author`.

**Teste independente**: enviar o example `msg.create` (Julia) e conferir `metadata.author` com `type`, `name` e `id` (HMAC recalculado com o segredo de teste), sem sobrenome e sem e-mail na fila nem em `msgs_msg`; enviar `typing.start` e conferir uma `typing_indicator` com o mesmo `author`; `msg.create` com `user: null` leva `{type: "human_agent"}`.

### Testes da História 3 (escrever antes da implementação; devem falhar)

- [X] T044 [P] [US3] Teste de unidade em `core/humansupport/author_test.go`: `id` = `ha_` + 32 hex de HMAC-SHA256 com segredo de teste; e-mail em caixa diferente no mesmo projeto dá o mesmo `id`; projetos diferentes ou e-mails diferentes dão `id` diferentes; `name` aparado, cortado em 80 runas e omitido quando vazio; degradação para `{type: "human_agent"}` quando segredo, UUID do projeto ou e-mail faltam (MFR-021, MFR-025, FR-027, OQ-5, OQ-6)
- [X] T045 [P] [US3] Teste de fluxo em `services/tickets/wenichats/web_test.go`: o example `msg.create` (Julia) cria e envia a resposta como hoje, com `metadata.author` = `{type:"human_agent", name:"Julia", id}` gravado em `msgs_msg.metadata` e presente no JSON da fila; `id` bate com o HMAC do segredo de teste (US3 cenário 1, MFR-023)
- [X] T046 [P] [US3] Teste de fluxo em `services/tickets/wenichats/web_test.go`: `msg.create` com `user: null` leva `author = {type:"human_agent"}` sem `name` e sem `id`; `first_name` só com espaços não leva `name`; ticket fora de escopo não leva `author` (US3 cenários 2, 3 e 6, MFR-022, MFR-001)
- [X] T047 [P] [US3] Teste de fluxo em `services/tickets/wenichats/web_test.go`: `typing.start` de ticket WWC responde `200` e enfileira uma `typing_indicator` com `author` endereçada à URN e canal WWC, sem linha em `msgs_msg` e sem topup (US3 cenário 5, MFR-027, MFR-004)
- [X] T048 [P] [US3] Teste de fluxo em `services/tickets/wenichats/web_test.go`: `typing.start` de ticket fora de escopo (ticketer diferente, contato sem URN WWC) responde `200` sem enfileirar; `typing.start` sem `user` objeto responde `400`; e-mail inválido ou ausente não derruba o evento (US3 cenário 6, MFR-026, D-10)
- [X] T049 [P] [US3] Teste de falha em `services/tickets/wenichats/web_test.go`: fila do `courier` falhando no `typing.start` responde `200` e registra o erro só com IDs, sem repetir (MFR-033)
- [X] T050 [P] [US3] Teste de privacidade em `core/humansupport/privacy_test.go` com hook de `logrus` capturado: sobrenome, e-mail, segredo do HMAC, URN e texto de mensagem não aparecem na fila, em `msgs_msg.metadata`, em logs nem em erros (CP-01, CP-02, MSC-005, MFR-006, MFR-024)
- [X] T051 [P] [US3] Teste de degradação em `core/humansupport/privacy_test.go`: sem segredo configurado, `author` sai como `{type:"human_agent"}`, o contador de degradação sobe, a resposta ao atendente segue com `200` (CP-03, MFR-007)

### Implementação da História 3

- [X] T052 [US3] Criar `core/humansupport/author.go` com `BuildAuthor(secret, projectUUID, firstName, email) *Author`: `id` = `"ha_" + hex(HMAC-SHA256(secret, projectUUID + ":" + lower(trim(email))))[:32]`, `name` = `first_name` aparado, até `AuthorNameMaxLen` runas, omitido se vazio ou se o `id` não pode ser calculado; degradação para só `type` com log de aviso só com IDs e incremento do contador (D-06, MFR-021, MFR-022, MFR-024, MFR-025); depende de T008, T006
- [X] T053 [US3] Alterar `core/humansupport/emit.go` para incluir `EmitTypingStart(ctx, rt, oa, ticket, user)`: `author` por `BuildAuthor`, ação `typing_indicator` por `queueAction`, sem `msgs_msg`, erro registrado e métrica, sem retentativa (MFR-027, MFR-033, D-09); depende de T052, T011
- [X] T054 [US3] Alterar `services/tickets/wenichats/web.go` para aceitar `typing.start`: decodificar `content.room` e `content.user` pela struct `TypingStartContent` (sem `last_name`), validar UUID e objeto, chamar `EmitTypingStart` no escopo de `ResolveTarget`, responder `200` com erro registrado em falha da fila (MFR-026, MFR-027, MFR-033, D-10); depende de T053, T042
- [X] T055 [US3] Alterar `services/tickets/wenichats/web.go` no `msg.create`: decodificar `content.user` pela struct `RoomCallbackUser` (sem `last_name`), montar `author` com `BuildAuthor` **só** para ticket em escopo de `ResolveTarget`, e passar `author` em `extraMetadata` (chave `author`, forma de `ReplyMetadata`) para `tickets.SendReply` e `tickets.SendReplyWithCatalog`, sem alterar `services/tickets/utils.go` (F-08, F-01, MFR-021 a MFR-023, MFR-001); depende de T052, T010
- [X] T056 [US3] Alterar a inicialização do mailroom (`mailroom.go` ou o pacote de inicialização equivalente): registrar um log de erro único quando `HumanSupportAuthorSecret` está vazio, sem nunca logar o valor do segredo (data-model §5, D-06, MFR-007); depende de T006

**Checkpoint**: a História 3 funciona sozinha. Testes T044 a T051 passam; sobrenome e e-mail não saem do mailroom.

---

## Fase 6: Polimento e preocupações transversais

**Objetivo**: provas de contrato de ponta a ponta, entrega e verificação final.

- [X] T057 [P] Adicionar em `core/humansupport/contract_test.go` os testes CT-04 (cada exemplo de callback enviado ao handler real produz a fila esperada e o `metadata` enfileirado valida contra `courier-msg-metadata`; para `msg.create`, o `metadata` de `msgs_msg` também valida), CT-05 (`started`/`ended` com exatamente 3 casas de milissegundo e conjunto exato de chaves de `metadata`) e CT-06 (`delivered`/`read` com `ids` únicos e entre 1 e 200) (contracts/contract-tests.md §2, MSC-001, MSC-006)
- [X] T058 [P] Adicionar em `core/humansupport/contract_test.go` a verificação de que nenhuma chave nova aparece na raiz do `metadata` além de `author`, `action_type`, `human_support_event` e `message_status`, e de que ticket de outro ticketer ou contato sem URN WWC não produz nenhuma ação nova nem chave nova (F-09, MSC-007, MFR-001, MFR-003)
- [X] T059 [P] Adicionar em `core/models/msgs_test.go` a prova de que nenhuma linha de ação (`human_support_event`, `message_status`, `typing_indicator`) é inserida em `msgs_msg` e nenhuma franquia é alocada (MFR-004, F-01)
- [X] T060 [P] Verificar em `runtime/metrics/metrics_test.go` (ou teste equivalente) que `mr_human_support_enqueue_elapsed` aparece em `/mr/metrics` depois de um enfileiramento (quickstart, MSC-002); o P95 de 0,5 s é medido em ambiente real, não neste teste
- [X] T061 Adicionar em `WENI-CHANGELOG.md` a entrada `feat:` na versão 1.107.0 (MINOR) descrevendo o atendimento humano visível no Shopping Assistant: marcos, entrega, leitura, nome do atendente e digitação (MFR-029, Princípio XVI)
- [X] T062 Rodar `gofmt -l .` e `go vet ./...` e corrigir achados nos arquivos tocados por este trabalho (constituição, *Development Workflow and Quality Gates*)
- [X] T063 Rodar a verificação de vulnerabilidades de dependências (`govulncheck ./...`) sobre o `go.mod` alterado em T001 e registrar o resultado no PR (Princípio II, MFR-029)
- [X] T064 Rodar a suíte completa com `go test ./... -p=1` contra Postgres `mailroom_test`, Redis e RabbitMQ, e conferir que a cobertura não diminui (quickstart, constituição, *Quality Gates*)
- [X] T065 Conferir a checklist de `quickstart.md` (*Critérios de pronto*) e os cenários 1 a 11 com os testes das histórias, anotando no PR qual teste prova cada MSC-001 a MSC-008

---

## Dependências e ordem de execução

### Dependências entre fases

- **Setup (Fase 1)**: sem dependências. T001 bloqueia T012 e T013.
- **Fundação (Fase 2)**: depende de Setup. **Bloqueia todas as histórias.**
- **US1 (Fase 3)**: depende da Fundação. É o MVP.
- **US2 (Fase 4)**: depende da Fundação. Reaproveita `ResolveTarget` e o callback de T014; pode começar em paralelo com US1 se houver equipe, mas T042 depende de T041 e T014, e T043 não depende de US1.
- **US3 (Fase 5)**: depende da Fundação e de T042 (o `typing.start` usa o mesmo caso do callback de `msg.read`).
- **Polimento (Fase 6)**: depende das histórias desejadas. T064 e T065 são as últimas.

### Dependências dentro de cada história

- Testes (T015 a T023, T033 a T039, T044 a T051) são escritos e precisam **falhar** antes da implementação.
- Store e núcleo de emissão (T024, T025) antes do job (T026) e dos pontos de chamada (T028 a T032).
- Chamadas em arquivos de handler (`web.go`, `worker.go`, `open.go`, `close.go`, `ticket_opened.go`) só depois do núcleo de `humansupport`.

### Oportunidades de paralelismo

- Fundação: T003, T004, T005, T006 e T007 (arquivos diferentes) e T009 podem rodar juntos.
- Testes de cada história são [P] entre si (arquivos diferentes ou casos independentes).
- Em US1, T028 (gancho), T030 (open.go) e T032 (close.go) são arquivos diferentes e podem rodar em paralelo depois de T025.
- Em US2, T040 (ids.go) é independente de T041.

---

## Exemplo de paralelismo: História 1

```bash
# Testes da História 1 em paralelo (arquivos diferentes):
Tarefa: "T015 teste de abertura pelo Flows em core/handlers/ticket_opened_test.go"
Tarefa: "T016 teste de abertura pela API em web/ticket/open_test.go"
Tarefa: "T018 teste de fechamento pela API em web/ticket/close_test.go"
Tarefa: "T022 teste do job em core/humansupport/cron_test.go"
```

---

## Estratégia de implementação

### MVP primeiro (História 1)

1. Concluir Setup (Fase 1) e Fundação (Fase 2)
2. Concluir História 1 (Fase 3)
3. **Parar e validar**: marcos de início e fim chegam à fila com o horário do ticket; Redis derrubado não muda abrir e fechar
4. Mostrar a demonstração antes de seguir

### Entrega incremental

1. Fundação pronta
2. US1 (marcos): validar isoladamente
3. US2 (Entregue e Lida): validar isoladamente
4. US3 (autor e digitação): validar isoladamente
5. Polimento e changelog 1.107.0

**Observação de entrega (fora das tarefas de código)**: a ordem de implantação é socket e courier → **mailroom** → chats-engine (MFR-029, *Entrega e compatibilidade*). O mailroom precisa subir antes de o chats-engine enviar `typing.start` e `msg.read`.

---

## Notas

- `[P]` = arquivos diferentes, sem dependência de tarefa incompleta
- `[Story]` mapeia a tarefa para a história da spec, para rastreabilidade
- Cada história é completável e testável sozinha
- Verificar que os testes falham antes de implementar
- Fazer commit a cada tarefa ou grupo lógico (Princípio XV: Conventional Commits, até 50 caracteres)
- Parar em cada checkpoint para validar a história isoladamente
- Evitar: tarefas vagas, dois tasks editando o mesmo trecho de `web.go` ao mesmo tempo, dependência entre histórias que quebre a independência
- Questões abertas que podem bloquear tarefas: OQ-3 (prioridade na fila do `courier`, sem dono confirmado) e OQ-9 (socket trata marco recuperado com atraso). Não bloqueiam o código, mas bloqueiam o aceite de MFR-031 e NFR-001.
