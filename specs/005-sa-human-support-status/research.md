# Pesquisa (Fase 0): Atendimento humano visível no Shopping Assistant (slice do mailroom)

**Feature**: `005-sa-human-support-status` | **Spec**: [spec.md](./spec.md) | **Plano**: [plan.md](./plan.md)

Este documento fecha tudo o que a spec deixou para o plano (OQ-5, OQ-6, OQ-7, nome do segredo, algoritmo do `event_id`, TTL e limites de MFR-031) e confirma no `HEAD` os pontos de entrada lidos no commit `584ec7a2`. Nenhuma decisão `binding` (AD-001 a AD-007, AD-009) é alterada. Onde o código real diverge do que a spec supôs, está em **Achados** e não vira mudança de decisão (Architecture Document em https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status ).

Verificação do `HEAD`: `git log 584ec7a2..HEAD` nos arquivos de entrada mostra só `1496261e` (canal para o Nexus, em `core/tasks/handler/worker.go`), que não toca nenhum ponto de entrada abaixo.

## 1. Pontos de entrada confirmados no HEAD

| # | Ponto de entrada | Local no HEAD | Confirmado | O que muda neste plano |
|---|------------------|---------------|-----------|------------------------|
| 1 | Callback de sala | `services/tickets/wenichats/web.go` `handleEventCallback` (rota `POST /mr/tickets/types/wenichats/event_callback/{ticketer}/{ticket}`) | Resolve o ticket (`404`), depois `OrgAssets` (`400`), lê o corpo **sem limite** (`io.ReadAll`), lê `type`, e só aceita `msg.create` e `room.update` (`default` → `400 invalid event type`). O campo `user` é lido como `interface{}` e ignorado (`MessageResponse.User`, `client.go:261`). | Dois `case` novos (`typing.start`, `msg.read`); `author` em `msg.create`; `EmitEnded` em `room.update`; leitura do corpo com limite. |
| 2 | `Open` (CreateRoom) | `services/tickets/wenichats/service.go:156` | **Não é onde o ticket é gravado.** `Open` só cria a sala e devolve `flows.Ticket`. A linha em `tickets_ticket` é inserida depois, por dois caminhos (2a e 2b). | Nenhuma mudança em `Open`/`Close`/`Forward` do serviço (MFR-014; XII). |
| 2a | Abertura pelo Flows | `core/handlers/ticket_opened.go` (`NewTicket` com `config` só `contact-uuid` e `contact-display`) + pré-commit `hooks.InsertTicketsHook` + pós-commit `hooks.SendTicketsHistoryHook` | Confirmado. O pós-commit é o ponto certo para `started` (ticket já gravado como aberto, MFR-010). | Grava `human-support-urn` no `config`; novo gancho pós-commit para `started`. |
| 2b | Abertura pela API | `web/ticket/open.go` (`NewTicket(..., nil)`; `InsertTickets` dentro de transação; `tx.Commit()`) | Confirmado. `config` é `nil` hoje. | Grava `human-support-urn` no `config`; `started` depois do `tx.Commit()`. |
| 3 | `Close` (ticketer) | `services/tickets/wenichats/service.go:298` chama só `CloseRoom` no chats-engine | Não marca nada no ticket. O fechamento do ticket é `models.CloseTickets` (`core/models/tickets.go:622`). | Nenhuma mudança no `Close` do serviço. |
| 3a | Fechamento | `models.CloseTickets` ← `services/tickets/utils.go` (`tickets.Close`, chamado por `room.update`) e `web/ticket/close.go` (`POST /mr/ticket/close`, inclui o pedido do Flows) | Único `UPDATE ... status = 'C'` do código (`closeTicketSQL`). Só os tickets que estavam abertos entram no mapa de eventos devolvido (com `request == ""`). Muta `ClosedOn` no objeto em memória. | `EmitEnded` explícito nos dois chamadores que podem ter ticket `wenichats`. |
| 4 | `Forward` | `services/tickets/wenichats/service.go:262` | Já envia `external_id` (`msg.ExternalID`). Sem mudança. | Nenhuma. |
| 5 | `ForwardIncoming` | `core/models/tickets.go:163`, chamado em `core/tasks/handler/worker.go` (~590-594) num laço sobre `LoadOpenTicketsForContact`, **retorno descartado** | Confirmado. `channel` já está carregado nesse ponto; `event.URN`, `event.URNID`, `event.MsgExternalID` já estão no `MsgEvent` (`worker.go:1107`). | Capturar o erro por ticket; um `delivered` por mensagem depois do laço. |
| 6 | `SendReply` / `SendReplyWithCatalog` | `services/tickets/utils.go` → `sendReply` → `models.CreateBroadcastMessages` (não-Wpp) → `msgio.SendMessages` | Confirmado: `extraMetadata` entra no `metadata` por `MergeMaps`, é gravado em `msgs_msg.metadata` e vai no JSON da fila. `chats_msg_uuid` e `response_to_external_id` seguem o mesmo caminho. Prioridade: `HighPriority = false` (sem sessão). | `author` entra por `extraMetadata`, **sem mudar `utils.go`**. |
| 7 | `Msg.MarshalJSON` | `core/models/msgs.go:235` (`json.Marshal(m.m)`) | Confirmado. `Metadata null.Map` sai como `metadata` (omitempty). Não é preciso mudar o método. | Só um construtor novo de mensagem de ação (aditivo). |
| 8 | Caminho do `typing_indicator` do agente de IA | `core/tasks/msgs/send_wpp_broadcast.go:178-183` → `models.CreateWppBroadcastMessages` (`msgs.go:1902`; separa `action_type == "typing_indicator"` em `msgs.go:~2255`, não insere em `msgs_msg`, não aloca topup) → `msgio.SendMessages` → `msgio.QueueCourierMessages` → `PushCourierBatch` | Confirmado. É o único lugar que separa ação de mensagem. | Reaproveitamos **os dois últimos elos** (`QueueCourierMessages` e `PushCourierBatch`) e o tipo `Msg`; **não** o `SendMessages` nem o `CreateWppBroadcastMessages` (ver D-02). |

## 2. Achados (código real x spec/arquitetura)

Nenhum contradiz uma decisão `binding`. Cada um tem o tratamento adotado no plano.

| ID | Achado | Efeito no plano |
|----|--------|-----------------|
| F-01 | A spec (MFR-004) supõe estender a separação de `typing_indicator`. As respostas de ticket passam por `CreateBroadcastMessages`, que **não** tem essa separação, e as ações novas não passam por nenhum dos dois broadcasts. | As ações são construídas e enfileiradas direto (D-02). MFR-004 vale por construção: nada é inserido em `msgs_msg`, nada aloca topup. O trecho `msgs.go:~2255` fica intocado (XII); um teste prova que nenhuma linha nova aparece em `msgs_msg`. |
| F-02 | `msgio.SendMessages` **engole** o erro de `QueueCourierMessages` (só registra e marca a mensagem como pendente no banco). Para uma ação sem linha no banco isso não detecta a falha. | Chamar `QueueCourierMessages` direto para receber o erro e acionar o marco pendente (MFR-031). |
| F-03 | `QueueCourierMessages` usa `assert` com `panic` se a mensagem não tem canal, `ChannelUUID` ou URN com `id`. `Msg.SetURN` exige `id` na URN. | O construtor valida antes e devolve erro; o emissor tem `recover` (Princípio VII). A URN de endereçamento precisa carregar `?id=` e `channel=`. |
| F-04 | O pool Redis (`mailroom.go:336`) é `Wait: true`, sem timeout de conexão ou leitura; `rt.RP.Get()` pode bloquear sem limite. | Emissão limitada por `context` + `Pool.GetContext` + `DoWithTimeout` (redigo `v2.0.0+incompatible` tem as duas) com prazo em `runtime.Config`. Não se mexe no pool global (XII). Risco residual: `Dial` sem timeout (R-03). |
| F-05 | `insertTicketSQL` devolve só `id`; `opened_on` é `NOW()` do banco. Depois do `InsertTickets`, `Ticket.OpenedOn` fica zerado. Não há getters `OpenedOn()`/`ClosedOn()`. | `RETURNING id, opened_on` (sem migração) e dois getters novos. `closed_on` vem do `now` gravado em memória por `CloseTickets`. |
| F-06 | `closeTicketSQL` grava `closed_on` com `dates.Now()` do Go (ns); o Postgres guarda µs. | `occurred_at` = valor arredondado a µs e truncado a ms, igual para `started` e `ended`. Diferença residual com a coluna só no limite de 1 ms; aceita (R-06). |
| F-07 | O callback lê o corpo sem limite e `web.MaxRequestBytes` é 32 MB. MFR-009 exige limite. | Constante nomeada `callbackMaxBodyBytes` (1 MiB) em `wenichats`, aplicada à leitura comum. Estourou → `400`. |
| F-08 | `MessageResponse.User` é `interface{}` e a struct é compartilhada com o cliente do chats-engine. | Decodificar `content.user` à parte, numa struct própria **sem `last_name`** (BD-003 por construção: o sobrenome nem é lido). |
| F-09 | A raiz de `courier-msg-metadata.schema.json` tem `additionalProperties: true`. Chave extra na raiz **passa** no schema. | Casos negativos miram objetos fechados (`author`, `message_status`, `human_support_event`) e as regras `allOf`; "chave nova na raiz" é verificada por teste Go (conjunto exato de chaves). |
| F-10 | Em Draft 2020-12 `format` (`uuid`, `date-time`, `email`) é só anotação, a menos que o validador asserte. | O validador de teste liga `AssertFormat()`. |
| F-11 | Não existe constante de tipo de canal WWC (só `ChannelTypeAndroid` e `ChannelTypeTelephony`). O canal vai no parâmetro `channel` da URN em memória. | Constante `models.ChannelTypeWWC = "WWC"` (aditiva). O `config` guarda a URN completa com `?channel=&id=`. |
| F-12 | A resposta de ticket usa a **primeira URN com canal de envio** do contato, não a URN do `config`. Com contato de várias URNs, a resposta pode sair por canal não-WWC. | `author` é decidido pelo escopo do ticket (MFR-001/MFR-032), não pelo canal final. Handlers não-WWC do courier ignoram `author` (AD-006). Registrado como R-02; roteamento das respostas não muda (XII). |
| F-13 | Tickets de antes do deploy não têm `human-support-urn`. | Resolução tardia: contato com **exatamente uma** URN WWC; senão sem ação e log só com IDs. |
| F-14 | Picos de ≈ 700/min de ações novas. | ≈ 11,7 pushes/s no total; cabe no pool de 36 conexões (R-04). |

## 3. Decisões

### D-01 Pacote novo `core/humansupport`
- **Decisão**: concentra tipos de contrato, `author`, `event_id`, escopo/endereço, emissão e marco pendente (store + cron). Arquivos: `contract.go`, `author.go`, `eventid.go`, `target.go`, `emit.go`, `pending.go`, `cron.go`.
- **Por quê**: `models` não pode importar `msgio` (ciclo) e o código é chamado de `web/ticket`, `core/hooks`, `core/tasks/handler` e `services/tickets/wenichats`. Num pacote só, a regra de escopo (MFR-001) tem um dono.
- **Alternativas**: espalhar em `services/tickets/wenichats` (rejeitada: `worker.go` e `web/ticket` importariam o serviço do ticketer); lógica dentro de `models.CloseTickets` (rejeitada: ciclo de import e efeito colateral escondido, Princípio XI).
- **Imports**: `humansupport` → `models`, `msgio`, `runtime`, `runtime/metrics`, `utils/cron`. Nenhum deles importa `humansupport`.

### D-02 Ação construída direto e enfileirada com `QueueCourierMessages`
- **Decisão**: `models.NewCourierActionMsg(org, channel, contactID, urn, metadata)` (aditivo) monta um `*Msg` com os campos observáveis do `typing_indicator` de hoje: UUID novo, `Direction out`, `Status queued`, `MsgCount 1`, `HighPriority false`, `TopupID nil`, sem ID de banco. `humansupport` o enfileira com `msgio.QueueCourierMessages`. Não passa por `CreateBroadcastMessages`, `CreateWppBroadcastMessages` nem `SendMessages`.
- **Por quê**: F-01, F-02, F-03. Prioridade em lote é a das respostas de ticket (MFR-005): marco e status não ultrapassam a mensagem anterior.
- **Alternativas**: estender a separação de `msgs.go:~2255` e reusar `CreateWppBroadcastMessages` (rejeitada: traz avaliação de template, repetição e topup, e mexe em código herdado do upstream); reusar `SendMessages` (rejeitada: engole o erro).

### D-03 `ended` explícito nos dois chamadores; `started` em pós-commit
- `room.update`: `wasOpen := ticket.Status() == Open` antes de `tickets.Close`; sucesso e `wasOpen` → `EmitEnded`. Falha em gravar o marco pendente → 500 (o chats-engine reentrega).
- `POST /mr/ticket/close`: para cada ticket em `evts` (só os que transitaram), `EmitEnded`; falha só registrada.
- Abertura pelo Flows: gancho pós-commit `hooks.EmitHumanSupportStartedHook` anexado em `ticket_opened.go`. Abertura pela API: chamada após `tx.Commit()` em `web/ticket/open.go`.
- **Por quê**: a transição real é o gatilho (MFR-011); o pós-commit garante "só depois de gravado" (MFR-010). Para ticket de outro ticketer sai na primeira checagem, sem I/O.
- **Alternativas**: mudar a assinatura de `tickets.Close` (rejeitada: vários serviços chamam); callback dentro de `CloseTickets` (rejeitada: efeito colateral implícito).
- **Corrida**: dois fechamentos simultâneos emitem o mesmo `event_id`; o socket colapsa (MFR-013).
- **Escopo**: teste fecha ticket de outro ticketer pelos dois caminhos e confirma fila vazia (MSC-007).

### D-04 Endereço do marco: `config["human-support-urn"]`
- **Decisão**: na abertura de ticket `wenichats` grava-se a URN completa (`ext:...?channel=<uuid>&id=<n>`) no `config` (JSONB, sem migração). Seleção: URN preferida se o canal é WWC; senão a primeira URN de canal WWC; senão nada (MFR-032). Função pura `SelectWWCURN` usada pelas duas aberturas.
- **Por quê**: `started` e `ended` usam a mesma URN mesmo que a preferida mude. A URN completa mantém `?id=` e `channel=` que `Msg.SetURN` exige. A URN **nunca** vai para log (MFR-006).
- **Alternativas**: guardar só o ID e reler o contato no `ended` (rejeitada: consulta a mais, frágil se a URN for removida).
- Chave com hífen, como `contact-uuid` e `contact-display`.
- **Ticket antigo** (F-13): sem a chave, usa a única URN WWC do contato; senão sem ação.

### D-05 Escopo e destino: `ResolveTarget`
`ResolveTarget(ctx, rt, oa, ticket) (*Target, error)`; `(nil, nil)` = fora de escopo (não é erro). Checagens, em ordem: tipo do ticketer é `wenichats` (de `oa`, sem I/O); URN gravada (ou resolução do ticket antigo); canal existe em `oa` e é WWC; organização não suspensa; contato ativo. Usado por `author`, `typing.start`, `msg.read`, `started` e `ended`. `delivered` não usa o `config`: endereça a URN e o canal da própria mensagem, montando a URN com `urns.NewURNFromParts(scheme, path, "id=<urnid>&channel=<uuid>", "")`.

### D-06 `author`: HMAC, nome e degradação (OQ-5, OQ-6)
- `id = "ha_" + hex(HMAC-SHA256(segredo, project_uuid + ":" + lower(trim(email))))[:32]`; `name` = `first_name` sem espaços nas pontas, cortado em 80 **runas**, omitido se vazio.
- **Degradação**: segredo, `project_uuid` ou e-mail ausente/vazio → `author = {type: "human_agent"}` (nunca ausente, para não ser lido como agente de IA); `name` também é omitido quando o `id` não pode ser calculado (o contrato proíbe `name` sem `id`). Log de aviso só com IDs.
- **Segredo ausente em produção**: um log de erro único na inicialização e um contador Prometheus por evento degradado.
- **Variável (MFR-007)**: `HumanSupportAuthorSecret` em `runtime.Config` → `MAILROOM_HUMAN_SUPPORT_AUTHOR_SECRET`; padrão vazio; `help` sem valor real. Não reutiliza `MediaLinkSecret`.
- **Alternativa**: erro 500 sem segredo (rejeitada: derrubaria respostas do atendente, contra MFR-002).

### D-07 `event_id`: UUIDv5 por `ticket_uuid:evento`
- UUIDv5 (SHA-1) com namespace `4d3f6c0e-8a52-4b1d-9e7f-3a1c5b9d2e60` e nome `"<ticket_uuid>:started"` ou `":ended"`. Implementação com `crypto/sha1`, sem dependência nova.
- Testes: vetor conhecido `uuid5(DNS, "www.example.com") = 2ed6657d-e927-568b-95e1-2665a8aea6a2`; para o ticket `e0fa6b4b-92c2-4906-98dc-e1a9f6b141d2`: `started` → `2d7cc97b-afbb-567b-847a-b3bdd509b547`; `ended` → `cd10052a-44d7-51c9-83b6-499f068b9f17` (calculados à parte com `uuid.uuid5`).
- **Por quê**: determinístico, sem relógio nem estado (MFR-008, MFR-013); distinto para `started` e `ended`.

### D-08 Marco pendente (MFR-031)
- **Estrutura** (detalhe em [data-model.md](./data-model.md)): registro `human_support:pending:<event_id>` (string JSON, `EX` = TTL), índice `human_support:pending` (ZSET, score = próxima tentativa), fila de falhas `human_support:failed` (HASH, sem TTL).
- **Job**: `cron.Start(quit, rt, "human_support_pending", intervalo, false, fn)`, com trava Redis do `cron.Start`; duplicata colapsa pelo `event_id`.
- **Limites** (`runtime.Config`, com padrão seguro):

| Campo (`MAILROOM_...`) | Padrão | Motivo |
|------------------------|--------|--------|
| `HUMAN_SUPPORT_EMIT_TIMEOUT_MS` | 1000 | Teto de uma emissão; P95 alvo é 0,5 s. |
| `HUMAN_SUPPORT_PENDING_MAX_ATTEMPTS` | 8 | ≈ 1 h de tentativas com os intervalos abaixo. |
| `HUMAN_SUPPORT_PENDING_BACKOFF_SECONDS` | 30 | Intervalo inicial; dobra a cada falha. |
| `HUMAN_SUPPORT_PENDING_BACKOFF_MAX_SECONDS` | 900 | Teto (30, 60, 120, 240, 480, 900, 900, 900 s). |
| `HUMAN_SUPPORT_PENDING_TTL_HOURS` | 24 | Muito acima do tempo de tentativas. |
| `HUMAN_SUPPORT_PENDING_INTERVAL_SECONDS` | 30 | Frequência do job. |
| `HUMAN_SUPPORT_PENDING_BATCH_SIZE` | 100 | Registros por rodada. |

- **Esgotou**: vai para `human_support:failed` (sem TTL) com log de erro só com IDs; nunca é descartado.
- **Sem retentativa útil** (Princípio VIII): registro ilegível ou de versão desconhecida vai direto à fila de falhas. Falha de Redis e timeout são repetidos.
- **Registro expirado ainda no índice**: logado como erro.
- Campo `v: 1` no registro (Princípio VI).
- **Alternativas**: HASH único (rejeitada: sem TTL por campo); lista Redis (rejeitada: sem agendamento por horário).

### D-09 Emissão limitada e sem pânico (Princípio VII)
`context.WithTimeout(ctx, HumanSupportEmitTimeoutMs)`; `rt.RP.GetContext`; `DoWithTimeout`; execução numa goroutine com `select` no `ctx.Done()` (cobre o `Dial` sem timeout; canal com buffer 1); `recover` converte o `panic` do `assert` em erro. Falha → marco pendente (`started`/`ended`), log + métrica (`delivered`, `typing`) ou erro ao chamador (`read`, MFR-033). Nenhuma chamada síncrona nova a outro serviço (MFR-028).

### D-10 Validação do callback (Princípio III; OQ-6, OQ-7)

| Regra | Decisão |
|-------|---------|
| Corpo | Limite 1 MiB; excedeu → `400`. |
| `type` desconhecido | `400 invalid event type`, como hoje. |
| `typing.start` | `content.room` UUID, senão `400`. `content.user` objeto, senão `400`. E-mail ausente/inválido **não** dá `400`: `author` degradado. Chaves extras ignoradas. |
| `msg.read` | `content.room` UUID, senão `400`. `external_ids` lista de 1 a 200, senão `400` (contagem **antes** de descartar). Item não-string ou fora de `^[A-Za-z0-9_-]{1,64}$` é descartado; repetidos removidos mantendo a ordem. Vazio após descarte → `200` sem enfileirar. |
| `msg.create` com `user` | Objeto → `author` com nome e id; `null`/ausente/outro tipo → `{type: human_agent}`. |
| `room` x ticket | **Não se confronta** `content.room` com `ticket.ExternalID`; o ticket da URL é a autoridade. A URL não tem token (existente): risco R-05. |
| Escopo de org | Nada do corpo escolhe org, canal, contato ou URN. |
| Falha de enfileirar (MFR-033) | `msg.read` → `500`; `typing.start` → `200` com erro registrado. |

### D-11 Contrato: `santhosh-tekuri/jsonschema/v6` (só em teste)
- **Decisão**: `github.com/santhosh-tekuri/jsonschema/v6 v6.0.3`, somente em teste. Spike: os três schemas compilam em Draft 2020-12; o `$ref` relativo resolve quando os arquivos são registrados por `$id`; exemplos e negativos se comportam como esperado; `AssertFormat()` ligado (F-10).
- **Custo**: `go get` sobe `golang.org/x/text` para v0.14.0 e `golang.org/x/sys` para v0.5.0; rodar a suíte inteira após `go mod tidy`.
- **Alternativas**: `xeipuuv/gojsonschema` (só até Draft 7 — rejeitada); `ajv` via Node no repositório de specs do produto ([validate.sh](https://github.com/weni-ai/vtex-cx-experience-specs/blob/main/specs/009-sa-human-support-status/validate.sh); verificação manual).
- **Fixtures**: a fonte é https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status/contracts . Os três schemas que o mailroom compila (`human-support-shared.schema.json`, `events/courier-msg-metadata.schema.json`, `events/chats-room-callback.schema.json`) estão pinados em `contracts/` e são lidos em tempo de teste; os `examples` saem deles. O teste afirma o `$id` `1.0.0` e falha se mudar (Princípio XIV).
- **Pré-requisito**: esses três arquivos precisam estar versionados em `specs/005-sa-human-support-status/contracts/` para o CI achar os schemas.

### D-12 Métricas (Princípio IV)
`mr_human_support_action_total{action,outcome}` (`queued`, `pending`, `failed`, `skipped`, `degraded_author`); `mr_human_support_enqueue_elapsed{action}` (resumo, mede MSC-002); `mr_human_support_pending_size` (gauge). Sem ID de contato nem URN nos rótulos.

### D-13 Controle de liberação
**Nenhum** no mailroom (AD-007; restrição do pedido): sem flag, sem lista de canais. O mailroom emite sempre dentro de MFR-001; o desligamento é a lista do socket. Consequência: tráfego novo desde o deploy, inclusive para canais ainda desligados; rollback do mailroom só depois de desligar a lista do socket.

## 4. Itens de engenharia → arquivos (rastreio para `/speckit-tasks`)

| Item | Arquivos |
|------|----------|
| 1 callback `typing.start`/`msg.read` | `services/tickets/wenichats/web.go` |
| 2 `author` | `web.go` + `core/humansupport/author.go` |
| 3 `typing.start` → ação | `web.go` + `emit.go` |
| 4 `msg.read` → ação | `web.go` + `emit.go` |
| 5 `started` | `core/handlers/ticket_opened.go`, `core/hooks/emit_human_support_started.go`, `web/ticket/open.go`, `core/models/tickets.go` |
| 6 `ended` | `web.go` (`room.update`), `web/ticket/close.go` |
| 7 `delivered` | `core/tasks/handler/worker.go` |
| 8 escopo | `core/humansupport/target.go` |
| 9 falha, idempotência, segredo, logs | `humansupport` (emissor, pending), `runtime/config.go` |
| 10 prioridade e latência | `models.NewCourierActionMsg` (`HighPriority=false`), métricas |

## 5. Perguntas que continuam abertas (não bloqueiam o plano)

- **OQ-2** (Flows fecha ticket direto no banco?): **fechada** em 2026-12-01. O Flows nunca fecha ticket direto no banco; todo fechamento passa pelo mailroom (`room.update` ou `/mr/ticket/close`), então não há caminho sem `ended`.
- **OQ-3** (prioridade em lote cumpre NFR-001 na fila do `courier`): com o tech lead do `courier`. Emitimos com a prioridade das respostas de ticket e medimos `mr_human_support_enqueue_elapsed`.
- **OQ-8** (Product Spec sem tag): fixada no commit `5dbf6b3`; ver Complexity Tracking do plano.
- **OQ-9** (perda com Redis totalmente fora): risco aceito R-01; o atraso na recuperação é tratado pelo socket.
- **Novas**: R-02 (resposta por URN não-WWC) e R-05 (callback sem token) precisam de ciência do tech lead do mailroom; ambos têm padrão adotado.
