# Implementation Plan: Atendimento humano visível no Shopping Assistant (mailroom)

**Branch**: `feat/sa-human-support-status` | **Date**: 2026-11-30 | **Spec**: [spec.md](./spec.md)

**Input**: Feature specification from `/specs/005-sa-human-support-status/spec.md`

**Note**: This template is filled in by the `/speckit-plan` command; its definition describes the execution workflow.

**Referências somente leitura (não editar)**: https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status (`architecture.md`, `contracts/`). Os três schemas que os testes compilam estão pinados em [contracts/](./contracts/). Decisões AD-001 a AD-007 e AD-009 são `binding`.

## Summary

O mailroom passa a produzir, para tickets `wenichats` de contato com canal WWC, quatro sinais que o courier entrega ao socket: `typing.start` e `msg.read` do chats-engine viram **ações** do courier (`typing_indicator` com `author`, `message_status` com status `read`); a abertura e o fechamento do ticket viram `human_support_event` (`started`/`ended`); a entrega da mensagem do cliente ao ticket vira `message_status` com status `delivered`; e a resposta do atendente (`msg.create`) passa a levar `author` nos metadados.

Abordagem técnica (detalhe em [research.md](./research.md)):

- Pacote novo `core/humansupport`: contrato (structs Go), `author` (HMAC), `event_id` (UUIDv5), escopo e destino (`ResolveTarget`), emissão limitada por timeout e marco pendente em Redis com job `cron` e fila de falhas.
- As ações são montadas por `models.NewCourierActionMsg` e enfileiradas direto com `msgio.QueueCourierMessages`, **sem** `msgs_msg`, **sem** topup, **sem** `SendMessages` (que engole o erro) e com a mesma prioridade das respostas de ticket.
- `author` entra na resposta por `extraMetadata`, sem mudar `tickets.SendReply`.
- `started` sai depois do commit (gancho do Flows e API); `ended` sai de `room.update` e de `POST /mr/ticket/close`; `delivered` sai de `handleMsgEvent` depois de `ForwardIncoming`, cujo retorno passa a ser lido.
- Contratos: fonte em https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status/contracts ; Go structs e testes de contrato que validam o JSON enfileirado contra `courier-msg-metadata.schema.json` e o callback contra `chats-room-callback.schema.json`, com os `examples` dos schemas pinados em [contracts/](./contracts/) como fixtures e casos negativos.
- Sem migração (o estado novo vai em `tickets_ticket.config` JSONB e em Redis) e **sem** flag ou lista de canais no mailroom (AD-007).

## Technical Context

**Language/Version**: Go 1.23.5 (CI `go-version`).

**Primary Dependencies**: `chi`, `gomodule/redigo` (`v2.0.0+incompatible`, tem `Pool.GetContext` e `DoWithTimeout`), `nyaruka/goflow` (URNs), `nyaruka/gocommon`, `buger/jsonparser`, `sirupsen/logrus`, `prometheus/client_golang`. Nova dependência **somente de teste**: `github.com/santhosh-tekuri/jsonschema/v6 v6.0.3` (D-11). UUIDv5 por `crypto/sha1` (sem dependência).

**Storage**: Postgres `tickets_ticket.config` (JSONB, chave nova `human-support-urn`; `RETURNING opened_on` no insert, sem DDL). Redis: três estruturas sob o prefixo `human_support:` (marco pendente, índice, fila de falhas) e a fila existente do courier. Sem migração. Ver [data-model.md](./data-model.md).

**Testing**: `go test ./... -p=1` com Postgres `mailroom_test`, Redis e RabbitMQ (como no CI). Testes web por `web.RunWebTests` com fixtures JSON; `testsuite.AssertCourierQueues`; `testdata.InsertOpenTicket`. Testes de contrato em `core/humansupport/contract_test.go`. Sem chamadas reais ao chats-engine nem ao courier. Guia em [quickstart.md](./quickstart.md).

**Target Platform**: worker/servidor Linux do mailroom (instâncias múltiplas, mesmo Redis).

**Project Type**: serviço web/worker em Go (monólito do mailroom); sem frontend.

**Performance Goals**: MSC-002: P95 de "evento do chats-engine → ação na fila do courier" ≤ 0,5 s (medido por `mr_human_support_enqueue_elapsed`). Pico declarado de ≈ 700 ações/min (≈ 11,7 pushes/s) somado a todos os projetos (Architecture Document). Um `LPUSH` por ação.

**Constraints**: `typing`/`read`/`started`/`ended`/`delivered` **nunca** bloqueiam nem derrubam abrir, fechar, encaminhar ou responder (MFR-002, MFR-029). Nenhum dado pessoal em log, métrica, `msgs_msg` ou fila além do contrato (MFR-006, MSC-005). Sem migração; sem flag no mailroom. Corpo do callback ≤ 1 MiB; até 200 `external_ids`. Emissão com teto de 1 s (`HUMAN_SUPPORT_EMIT_TIMEOUT_MS`). Contratos `1.0.0` aditivos.

**Scale/Scope**: um ticketer (`wenichats`) × um tipo de canal (WWC). Quatro arquivos existentes ganham chamadas pequenas (`web.go`, `ticket_opened.go`, `open.go`/`close.go`, `worker.go`); o resto é pacote novo. Ver Project Structure.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-check after Phase 1 design.*

| Princípio | Gate | Resultado |
|-----------|------|-----------|
| I. Version Control and Review | Entra por PR com revisão e CI verde | Pass. Nenhum commit neste comando; branch `feat/sa-human-support-status`. |
| **II. Security and Secrets** | Segredo do HMAC de `author` só em variável de ambiente; sem valor padrão real; nenhum segredo, e-mail ou URN em log, fixture ou doc; dependência nova com origem confiável | **Pass.** `MAILROOM_HUMAN_SUPPORT_AUTHOR_SECRET` vem de `runtime.Config` com padrão **vazio** e `help` sem valor (D-06). Ausente → `author` degradado, nunca um segredo embutido. Fixtures usam segredo e e-mails falsos. Teste de privacidade varre fila, `msgs_msg` e logs (MSC-005). `santhosh-tekuri/jsonschema/v6` é Apache-2.0 (verificado no `LICENSE` do módulo em cache), só em teste, não entra no binário; rodar a verificação de vulnerabilidades do CI após o `go get` (tarefa). |
| **III. Never Trust the Client** | Todo campo de entrada validado por tipo, formato e limite; nada da entrada escolhe org, canal, contato ou URN | **Exceção aceita (Complexity Tracking).** Callback: corpo ≤ 1 MiB, `type` conhecido, `room` UUID, `user` objeto, `external_ids` lista de 1 a 200 com cada id em `^[A-Za-z0-9_-]{1,64}$`, `first_name` ≤ 80 runas, e-mail validado (D-10). Escopo e destino saem do **ticket** da URL, nunca do corpo (D-05). Limitação conhecida: a URL do callback não tem token (existente), registrada como R-05. |
| IV. Observability | Métricas Prometheus; logs sem dado pessoal | Pass. Três métricas novas (D-12), rótulos sem ID de contato. Logs só com UUIDs de ticket/contato/canal/projeto e `event_id`. |
| V. Diagnosable Errors | Erro fatal chega ao Sentry com contexto de ID | Pass. Esgotamento do marco pendente e registro ilegível vão para a fila de falhas **e** log de erro com IDs. |
| **VI. Versioned Contracts** | Mudanças aditivas e versionadas; contrato citado, não duplicado | **Pass.** `courier-msg-metadata` e `chats-room-callback` em `1.0.0`; `author` e as ações novas são campos novos no `metadata` (courier ignora o que não conhece). A fonte é https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status/contracts ; [contracts/README.md](./contracts/README.md) aponta para ela. Os testes leem a cópia dos três schemas em `contracts/` e afirmam o `$id` `1.0.0`. Config `human-support-urn` e o registro Redis têm versão (`v: 1`). Chaves `MAILROOM_*` novas são aditivas com padrão seguro. `WENI-CHANGELOG.md`: MINOR 1.107.0 (XVI). |
| **VII. Fail Gracefully and Predictably** | Falha de dependência tem teto de tempo e destino; `panic` não escapa; o fluxo principal segue | **Pass.** Emissão sob `context.WithTimeout` (1 s) com `GetContext`/`DoWithTimeout` e goroutine+`select` (D-09); `recover` do `assert` de `QueueCourierMessages`; nenhuma chamada síncrona nova a outro serviço (MFR-028). Falha de `typing`/`delivered` → log e métrica, resposta `200`; `started`/`ended` → marco pendente (D-08); `msg.read` → `500` para o chats-engine reentregar (MFR-033). Abrir, fechar, encaminhar e responder não mudam de resultado. |
| **VIII. Bounded Retry Over REST** | Retentativa limitada, só para erro transitório, idempotente, com destino final | **Pass.** O marco pendente tem no máximo 8 tentativas com backoff exponencial 30 s → 900 s (D-08). Só falha de Redis/timeout é repetida; registro ilegível ou de versão desconhecida vai direto à fila de falhas. Idempotência por `event_id` UUIDv5 (D-07), e o socket colapsa a repetição. Esgotado → `human_support:failed` (sem TTL) + log de erro; nunca descartado. `typing` e `delivered` não têm retentativa (o próximo sinal substitui). Não há chamada REST nova. |
| IX. Scalability and Peak Load | Pico declarado; sem estado em processo; um escritor por job | Pass. ≈ 700/min (F-14). Estado só em Redis. O job usa trava Redis (`cron.Start`, `allInstances=false`). |
| X. Tests Exercise Flows | Cenários pelo caminho real; sem simulação do que se quer provar | Pass. Cada cenário das US1 a US3 e MSC-001 a MSC-008 tem teste que passa pelo handler real e pelo Redis real (ver quickstart). Contratos validados com os schemas reais. |
| XI. Explicit Over Clever | Limites e regras com nome; sem efeito colateral escondido | Pass. Constantes nomeadas (200 ids, 80 runas, 1 MiB); `EmitEnded` explícito nos chamadores, em vez de dentro de `CloseTickets` (D-03). |
| XII. Contained Changes | Só o necessário; sem refatorar legado | Pass. `Open`/`Close`/`Forward` do serviço, `tickets.SendReply`, o trecho do `typing_indicator` do agente de IA e o pool Redis ficam intactos. Alterações em arquivos existentes são chamadas pontuais. |
| XIII. Specification Traceability | Spec de engenharia deriva de Product Spec **com tag** | **Exceção justificada** (Complexity Tracking). |
| XIV. No Silent Divergence | Divergência com o herdado é explícita | Pass. Nenhuma decisão `binding` é alterada; achados F-01 a F-14 estão em [research.md](./research.md), com tratamento. |
| XV. Commit Messages | Conventional Commits | Pass para este desenho. Nenhum commit aqui. |
| XVI. Changelog | Mudança visível ao usuário em `WENI-CHANGELOG.md` | Pass. Tarefa de implementação: entrada `feat:` em 1.107.0. |

**Reavaliação pós-desenho (Fase 1)**: mesmos resultados. O desenho não adicionou endpoint, tabela, migração nem flag. Dois pontos reforçados:

- **II**: o único segredo novo é uma variável de ambiente com padrão vazio; o desenho não o grava em lugar algum nem o lê de fixture. A dependência de teste não toca o binário.
- **VII/VIII**: o único estado novo que sobrevive a falha é o marco pendente, com tentativas e prazo finitos e destino final observável.

## Project Structure

### Documentation (this feature)

```text
specs/005-sa-human-support-status/
├── plan.md              # Este arquivo
├── research.md          # Fase 0: pontos de entrada no HEAD, achados F-*, decisões D-*
├── data-model.md        # Fase 1: config do ticket, registros Redis, entidades, regras
├── quickstart.md        # Fase 1: como validar (comandos e cenários, sem código)
├── contracts/
│   ├── README.md        # Fonte no repositório de specs do produto + structs Go + mapa schema→struct
│   ├── contract-tests.md# Plano dos testes de contrato (fixtures, negativos, privacidade)
│   ├── human-support-shared.schema.json
│   └── events/          # courier-msg-metadata e chats-room-callback (cópia lida pelo go test)
├── checklists/
│   └── requirements.md
└── tasks.md             # Fase 2 (/speckit-tasks) - NÃO criado por este comando
```

### Source Code (repository root)

```text
core/humansupport/                       # NOVO
├── contract.go          # constantes e structs do contrato (Author, ActionMetadata, ...)
├── author.go            # BuildAuthor: HMAC-SHA256, nome, degradação
├── eventid.go           # UUIDv5 (started/ended)
├── target.go            # ResolveTarget, SelectWWCURN (escopo MFR-001)
├── emit.go              # EmitTyping/EmitRead/EmitDelivered/EmitStarted/EmitEnded + timeout/recover
├── pending.go           # store Redis: pendente, índice, fila de falhas
├── cron.go              # job de reenvio (cron.Start)
└── *_test.go            # inclui contract_test.go, privacy_test.go

core/models/
├── msgs.go              # + NewCourierActionMsg (aditivo)
├── tickets.go           # + RETURNING opened_on, OpenedOn()/ClosedOn(), chave de config
└── channels.go          # + ChannelTypeWWC

core/handlers/ticket_opened.go           # grava human-support-urn; anexa o gancho de started
core/hooks/emit_human_support_started.go # NOVO: gancho pós-commit
web/ticket/open.go                       # grava human-support-urn; started após commit
web/ticket/close.go                      # EmitEnded por ticket que transitou
core/tasks/handler/worker.go             # lê o retorno de ForwardIncoming; EmitDelivered
services/tickets/wenichats/web.go        # typing.start, msg.read, author, EmitEnded, limite de corpo
runtime/config.go                        # chaves HUMAN_SUPPORT_*
runtime/metrics/metrics.go               # três métricas
mailroom.go (ou init do pacote)          # registra o cron e o aviso de segredo ausente
WENI-CHANGELOG.md                        # 1.107.0
go.mod / go.sum                          # + jsonschema/v6 (teste)
```

**Structure Decision**: pacote novo `core/humansupport` (D-01) concentra toda a regra; os arquivos existentes só ganham chamadas pontuais. Sem diretório novo de topo. A Product Spec e a arquitetura ficam em https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status ; só os três schemas que o teste compila ficam em `contracts/`.

## Riscos do plano

| ID | Risco | Tratamento |
|----|-------|-----------|
| R-01 | Redis totalmente fora na hora de `started`/`ended`: o marco pendente também não é gravado. | Aceito (OQ-9). `room.update` devolve `500` para o chats-engine reentregar; os demais caminhos registram erro. |
| R-02 | Contato de várias URNs: a resposta pode sair por canal não-WWC (F-12). | `author` por escopo do ticket; handlers não-WWC ignoram. Registrado para ciência do tech lead. |
| R-03 | `Dial` Redis sem timeout (F-04): a goroutine pode ficar presa depois do teto. | O chamador é liberado pelo `select`; o pool é global e fica fora do escopo (XII). |
| R-04 | Pool Redis (36) sob pico. | Cabe com folga (F-14); métricas acompanham. |
| R-05 | URL do callback sem token. | Aceito como exceção à III (Complexity Tracking). Nada do corpo escolhe org/contato; `room` só é validado quanto ao formato. Limitação: UUID do ticket aparece no log de requisições. |
| R-06 | `occurred_at` pode diferir da coluna em ≤ 1 ms (F-06). | Aceito. |
| R-07 (OQ-3) | A prioridade em lote das respostas de ticket pode não cumprir NFR-001 (≤ 0,5 s até a fila, ≤ 1 s até o socket) na fila do `courier`. | Pendente com o tech lead do `courier`. O plano segue a prioridade das respostas (MFR-005) e mede `mr_human_support_enqueue_elapsed`. Sem essa confirmação, o P95 não tem prova. |

## Complexity Tracking

| Violação | Por que é necessária | Alternativa mais simples rejeitada porque |
|----------|----------------------|-------------------------------------------|
| XIII: a Product Spec `009-sa-human-support-status` não tem tag; está fixada no commit `5dbf6b3` (OQ-8). **Waiver**: tag `009-sa-human-support-status-v1` (padrão do repositório, ex.: `008-order-status-trade-policy-v1`) a criar no commit `5dbf6b3`, que já está na `main`; quando existir, re-fixar a spec na tag. **Aceite do dono (PM, Matheus Soares): pendente de registro escrito.** | O Architecture Document e os contratos já foram escritos e fixados nesse commit; esperar a tag bloqueia o trabalho. | Esperar a tag: atrasa a entrega sem mudar o conteúdo. A referência por commit é imutável e fica registrada na spec. |
| III: o callback `event_callback` de `wenichats` (`services/tickets/wenichats/web.go`, rota sem `RequireAuthToken`) não exige credencial. A rota já existia antes desta feature; esta feature não a torna pública. | O `chats-engine` envia os eventos para a URL de retorno que o mailroom grava ao criar a sala (`service.go`), sem credencial própria. Autenticar exige mudar esse contrato entre equipes. | Assinar a URL (HMAC por ticket): exige emenda da arquitetura (AD: URL "sem mudança") e confirmar que o `chats-engine` repassa a URL inteira (não verificado: submódulo `engineering/` ausente). Token global (`RequireAuthToken`): o `chats-engine` precisaria enviar um header que hoje não tem. **Controle compensatório**: UUID do ticket v4 aleatório (122 bits) na URL; o callback só age no ticket da URL e na org dele (org vem do banco, nunca do corpo; D-05, D-10); corpo com limite de 1 MiB e validado. **Limitação conhecida**: o `RequestURI` com o UUID do ticket é gravado no log `request completed` (`web/middleware.go`), então quem lê os logs pode chamar o callback. Mascarar essa rota (como já ocorre com `/mr/media/`) é mudança separada (XII). **Aceite do dono (tech lead mailroom, Lucas Linhares): pendente de registro escrito.** |
| Dependência de teste nova (`santhosh-tekuri/jsonschema/v6`) com bump de `x/text` e `x/sys` indiretos. | Os schemas são Draft 2020-12 com `$ref` entre arquivos; só um validador que entenda isso prova o contrato no `go test`. | `xeipuuv/gojsonschema` não entende 2020-12; `ajv`/Node não roda no `go test`. Validar à mão deixaria o contrato sem prova automática. |
