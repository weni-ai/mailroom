# Feature Specification: Atendimento humano visível no Shopping Assistant (slice do mailroom)

**Repository**: weni-ai/mailroom — backend (squad Engine)

**Feature Branch**: `005-sa-human-support-status` (nenhuma branch criada: não há hook `before_specify` registrado). Feature de produto: `009-sa-human-support-status`.

**Created**: 2026-11-30

**Status**: Draft

**Input**: User description: "Engineering Spec do mailroom para a feature 009-sa-human-support-status (Atendimento humano visível no Shopping Assistant). Fontes somente leitura em https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status : Product Spec (commit 5dbf6b3), Architecture Document (arch-v1; AD-001 a AD-007 e AD-009 binding, AD-008 guidance) e contratos. Só o que muda no mailroom; chats-engine, courier e weni-webchat-socket são fronteiras."

**Convenção de IDs**: `FR-`, `NFR-`, `BD-`, `SC-` e `AD-` sem prefixo são IDs **herdados** (Product Spec e Architecture Document) e são só citados, nunca redefinidos. `MFR-`, `MSC-` e `OQ-` são IDs **desta spec**. A fonte somente leitura é https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status .

## Inheritance from Product Spec

- Product Spec: Atendimento humano visível no Shopping Assistant (tag, marcos, horário, status de leitura e nome do atendente) — https://github.com/weni-ai/vtex-cx-experience-specs/blob/5dbf6b398115c695326e59d65ce7113a8acaa97d/specs/009-sa-human-support-status/spec.md
- Pinned version: commit `5dbf6b398115c695326e59d65ce7113a8acaa97d` (emenda de 2026-11-24). A Product Spec ainda não tem tag (ver OQ-8); waiver de XIII registrado em plan.md (Complexity Tracking).
- Architecture doc: https://github.com/weni-ai/vtex-cx-experience-specs/blob/4f2c4b4906e7a53c53bdbb89dd75a0cedb492b27/specs/009-sa-human-support-status/architecture.md — Architecture Document da feature `009-sa-human-support-status`, arch-v1 **Draft**, pinado pelo commit `4f2c4b4906e7a53c53bdbb89dd75a0cedb492b27` (último commit que alterou o arquivo na branch `009-sa-human-support-status-architecture`). Tag prevista `009-sa-human-support-status/arch-v1` quando aprovada; a fixação passa a ser essa tag nesse momento. Árvore atual: https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status . Contratos 1.0.0 em https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status/contracts . Os três schemas que o mailroom lê em teste estão pinados em `contracts/`.
- Inherited binding decisions: BD-001 a BD-009 (em especial BD-001, BD-002, BD-003, BD-005, BD-009); AD-001, AD-002, AD-003, AD-004, AD-005, AD-006, AD-007 e AD-009 (`binding`). AD-008 é `guidance` e não gera trabalho no mailroom. O mailroom não tem papel no AD-009: não conhece a configuração de confirmação de leitura.
- Scope of this spec: a linha `mailroom` (Engine) do *Impact Map* do Architecture Document: (1) aceitar `typing.start` e `msg.read` no callback de sala; (2) montar e gravar `author` nas respostas do atendente; (3) traduzir `typing.start` em ação `typing_indicator` com `author`; (4) traduzir `msg.read` em ação `message_status` `read`; (5) emitir `human_support_event` `started` e `ended` a partir do ticket `wenichats`; (6) emitir `message_status` `delivered` quando o repasse ao Live Desk dá certo. Fora desta spec: tudo o que `chats-engine`, `courier`, `weni-webchat-socket`, `webchat-service` e `webchat-react` fazem por dentro.
- Divergences: none

## Clarifications

### Session 2026-11-30

- Q: Quando o mailroom não consegue enfileirar um marco (início ou fim de atendimento), o marco deve ser recuperado depois ou pode se perder? → A: Recuperar. Tentativa na hora; se falhar, o marco pendente fica guardado no Redis e um job periódico o reenfileira até dar certo, com limites em `runtime.Config` (MFR-031).
- Q: Quando o contato tem mais de uma URN, qual delas o mailroom deve usar para enviar `started` e `ended`, já que o `ended` pode sair depois de o contato ter trocado a URN preferida? → A: Guardar, na abertura, a URN WWC escolhida no `config` do ticket e usar essa mesma URN no `started` e no `ended` (MFR-032).
- Q: Todo fechamento de ticket `wenichats` passa pelo mailroom, ou o Flows também fecha tickets direto no banco, sem chamar o mailroom? → A: Todo fechamento passa pelo mailroom. Não há fechamento direto no banco no escopo desta spec (MFR-011).
- Q: Quando o mailroom não consegue enfileirar um `msg.read` ou um `typing.start`, o que ele deve responder ao `chats-engine`: erro 500 para repetir, ou 200 com o erro só registrado? → A: `msg.read` responde 500 e o `chats-engine` repete; `typing.start` responde 200 com o erro registrado, porque o próximo heartbeat renova o indicador (MFR-033).
- Q: Quando um marco é recuperado com atraso (MFR-031), é aceitável que mensagens do shopper enviadas durante o atraso fiquem com status diferente do que o FR-024 pede, ou a arquitetura deve mudar antes do plano? → A: Socket vai lidar com isso. O mailroom não muda a regra; a dependência fica registrada para a Engineering Spec do socket (OQ-9).

## Fronteiras do mailroom

O mailroom só descreve aqui o que **recebe** e o que **emite**. O comportamento interno dos vizinhos é herdado e não é reespecificado.

| Direção | Vizinho | O que atravessa | Formato (único válido) |
|---------|---------|-----------------|------------------------|
| Recebe | `chats-engine` | Callback de sala: `msg.create`, `room.update` (formas já existentes) e `typing.start`, `msg.read` (novos) | `contracts/events/chats-room-callback.schema.json` (1.0.0) |
| Recebe | `courier` (fila do mailroom) | Mensagem recebida do shopper, com `external_id` quando o widget enviou `message.id` (caminho existente) | `contracts/human-support-shared.schema.json`, `$defs/clientMessageId` |
| Emite | `courier` (fila Redis) | Respostas do atendente com `metadata.author`; ações `typing_indicator`, `human_support_event` e `message_status` | `contracts/events/courier-msg-metadata.schema.json` (1.0.0) e `contracts/human-support-shared.schema.json` |
| Chama | `chats-engine` | `Forward` com `external_id` (inalterado, sem arquivo de contrato) | — |

Não é do mailroom (fronteira): o `chats-engine` decidir quando emite `typing.start` e `msg.read`, guardar e aplicar a confirmação de leitura (AD-009) e enviar `room.update` em todo fechamento de sala; o `courier` tratar as ações, respeitar a prioridade e repassar ao socket; o socket gravar, ordenar (`order_key`), fazer o status só avançar e aplicar a lista de canais (AD-007).

## User Scenarios & Testing *(mandatory)*

Cada história é testável sozinha contra os `examples` dos contratos. Os testes usam o segredo de teste do HMAC e dublês de Redis e do `chats-engine` (Princípio X: sucesso e falha, sem chamada externa real).

### User Story 1 - Marcos de início e fim do atendimento humano (Priority: P1)

Quando um ticket `wenichats` é aberto para um contato com URN em canal WWC, o mailroom enfileira para o `courier` a ação `human_support_event` `started`. Quando esse ticket passa de aberto para fechado, por qualquer caminho, enfileira `ended`. Cada marco leva o horário do ticket e um `event_id` determinístico. Falhar ao enfileirar nunca impede abrir nem fechar o ticket.

**Why this priority**: sem os marcos o shopper não vê a tag nem o início e o fim (FR-001, FR-003, FR-005, FR-006), e os status das mensagens (US2) só valem dentro do atendimento (FR-017). Itens de engenharia 5, 6, 8 e 9. É a origem dos marcos (AD-002).

**Independent Test**: com um ticket `wenichats` de um contato com URN `ext` em canal WWC, abrir e depois fechar o ticket e conferir na fila do `courier` duas ações que validam contra `courier-msg-metadata.schema.json`, no formato do example `human_support_event`, com `occurred_at` igual a `opened_on` e `closed_on` do ticket. Repetir com um contato de WhatsApp e conferir que nada é enfileirado. Derrubar o Redis e conferir que o ticket abre e fecha igual.

**Acceptance Scenarios**:

1. **Given** um contato com URN em canal WWC e o ticketer `wenichats`, **When** o ticket é aberto, **Then** é enfileirada uma ação `human_support_event` com `event: started`, `occurred_at` igual ao `opened_on` do ticket (RFC 3339, UTC, milissegundos) e `event_id` UUID, endereçada ao canal e à URN WWC do contato.
2. **Given** um ticket `wenichats` aberto de um contato WWC, **When** o callback `room.update` chega, **Then** o ticket é fechado como hoje, o callback responde `200 {"status":"handled"}` e é enfileirada uma ação `human_support_event` com `event: ended` e `occurred_at` igual ao `closed_on` do ticket.
3. **Given** um ticket `wenichats` aberto de um contato WWC, **When** ele é fechado por outro caminho que passa pelo mailroom (API de fechamento de ticket do mailroom, fechamento pedido pelo Flows, ticket ainda na fila sem atendente), **Then** acontece o mesmo `ended` do cenário 2.
4. **Given** o ticket já fechado, **When** um segundo `room.update` ou uma segunda tentativa de fechamento chega, **Then** nenhuma segunda ação `ended` é enfileirada e o callback responde `200`.
5. **Given** a mesma transição (mesmo ticket e mesmo evento) processada duas vezes (retentativa, outra instância), **When** as duas ações são comparadas, **Then** têm o mesmo `event_id`; e o `event_id` de `started` é diferente do de `ended` do mesmo ticket.
6. **Given** um ticket de outro ticketer, ou de contato cuja URN não é de canal WWC, **When** ele é aberto ou fechado, **Then** nenhuma ação nova é enfileirada e o comportamento é o de hoje (AD-006).
7. **Given** a fila do `courier` falha ao receber o marco, mas o Redis aceita o registro pendente, **When** o ticket é aberto ou fechado, **Then** o ticket abre ou fecha normalmente, o erro é registrado só com IDs, canal e projeto, o marco vai para o registro pendente (MFR-031) e o callback `room.update` responde `200`. Se nem o registro pendente pode ser gravado, o callback responde `500` e o caso segue para OQ-9.
8. **Given** a abertura do ticket que falha (a sala não foi criada, ou a transação foi desfeita), **When** o fluxo termina, **Then** nenhum `started` é enfileirado.

---

### User Story 2 - Entregue e Lida (Priority: P1)

O mailroom marca como Entregue a mensagem do shopper quando o repasse ao Live Desk dá certo, e repassa como Lida os `external_id` que o `chats-engine` informa em `msg.read`. As duas coisas viram a ação `message_status` para o `courier`, com ids no formato do ID da mensagem do shopper e lotes de até 200.

**Why this priority**: tira a dúvida do shopper na espera (FR-018, FR-019) e é o caminho único de Lida (AD-003, item 5). Itens de engenharia 1 (`msg.read`), 4 e 7, com os itens 8, 9 e 10 valendo para a história.

**Independent Test**: (a) enviar ao callback o example `msg.read` e conferir `200` e uma ação `message_status` `read` com os mesmos dois ids; (b) entregar à fila do mailroom uma mensagem WWC com `external_id` válido, com o `Forward` dublê respondendo 2xx, e conferir uma ação `delivered` com esse id; repetir com o `Forward` falhando e conferir que nada é emitido e que o resto do tratamento da mensagem segue como hoje.

**Acceptance Scenarios**:

1. **Given** um ticket `wenichats` de contato WWC, **When** chega o example `msg.read` (`external_ids` com `msg_1793195220123_k3j9x2` e `msg_1793195231456_p0q8w1`), **Then** o callback responde `200 {"status":"handled"}` e é enfileirada uma ação `message_status` com `status: read` e exatamente esses ids, sem horário de leitura.
2. **Given** um `msg.read` com 200 ids, **When** chega, **Then** é aceito e vira uma ação com os 200 ids; **Given** 201 ids, lista vazia, `room` ausente ou `external_ids` que não é lista, **Then** responde `400` e nada é enfileirado.
3. **Given** um `msg.read` para um ticket desconhecido, **When** chega, **Then** responde `404`; **Given** um ticket que não é de contato WWC, **Then** responde `200` e nada é enfileirado.
4. **Given** um `msg.read` com ids fora do formato do ID da mensagem do shopper, **When** chega, **Then** esses ids são descartados como ausentes (AD-003, item 2) e os válidos seguem; se nenhum resta, responde `200` sem enfileirar.
5. **Given** uma mensagem do shopper de canal WWC com `external_id` válido e um ticket `wenichats` aberto do contato, **When** o `Forward` ao Live Desk responde com sucesso, **Then** é enfileirada uma ação `message_status` com `status: delivered` e `ids` com esse `external_id`, endereçada ao canal e à URN da mensagem.
6. **Given** a mesma mensagem, **When** o `Forward` falha, **Then** nenhum `delivered` é emitido (a mensagem fica Enviada) e o tratamento da mensagem (gatilhos, fluxo, sessão) segue como hoje.
7. **Given** uma mensagem sem `external_id` ou com `external_id` fora do formato, **When** o `Forward` tem sucesso, **Then** nenhum `delivered` é emitido e a mensagem chega ao Live Desk como hoje.
8. **Given** uma mensagem que tem mais de um ticket aberto, **When** o repasse tem sucesso em pelo menos um ticket `wenichats` de contato WWC, **Then** é emitido um único `delivered` para a mensagem.
9. **Given** o Redis indisponível, **When** o `delivered` não pode ser enfileirado, **Then** o resultado do `Forward` e o resto do tratamento da mensagem não mudam.
10. **Given** qualquer `msg.read` válido, **When** o mailroom o processa, **Then** ele o repassa sem consultar nem registrar nenhum estado da confirmação de leitura (AD-009); nenhum payload da fila nem log contém essa configuração.
11. **Given** um `msg.read` válido e a fila do `courier` falhando, **When** o callback é tratado, **Then** responde `500` para o `chats-engine` repetir; **Given** um `typing.start` válido na mesma falha, **Then** responde `200`, com o erro registrado só com IDs (MFR-033).

---

### User Story 3 - Autor nas respostas e digitação (Priority: P2)

O mailroom monta o `author` do atendente (primeiro nome e ID opaco por HMAC) e o grava nos metadados da resposta; e traduz o `typing.start` em ação `typing_indicator` que leva o mesmo `author`. Sobrenome e e-mail nunca saem do mailroom.

**Why this priority**: torna o atendimento pessoal (FR-025, FR-031), mas só faz sentido com a US1 (herdado: Journey 3 depende da Journey 1). Itens de engenharia 1 (`typing.start`), 2 e 3.

**Independent Test**: enviar ao callback o example `msg.create` (Julia) e conferir que a resposta tem `metadata.author` com `type`, `name` e `id`, que o `id` bate com o HMAC recalculado com o segredo de teste, e que sobrenome e e-mail não aparecem em lugar nenhum do JSON da fila nem da linha em `msgs_msg`. Enviar o example `typing.start` e conferir uma ação `typing_indicator` com o mesmo `author`. Repetir `msg.create` com `user: null`.

**Acceptance Scenarios**:

1. **Given** o example `msg.create` com `user.first_name` "Julia", **When** o callback é tratado, **Then** a resposta é criada e enviada como hoje e seus metadados trazem `author = {type: "human_agent", name: "Julia", id: "ha_" + 32 hex}`, gravados em `msgs_msg.metadata` e presentes no JSON da fila.
2. **Given** um `msg.create` com `user: null` (mensagem de sistema do Live Desk), **When** tratado, **Then** `author = {type: "human_agent"}`, sem `name` e sem `id`, e nunca como agente de IA.
3. **Given** um `user` com `first_name` vazio ou só com espaços, **When** tratado, **Then** `author` leva `type` e `id` e não leva `name` (FR-027).
4. **Given** o mesmo e-mail em caixa diferente no mesmo projeto, **When** o `author` é montado, **Then** o `id` é o mesmo; **Given** o mesmo e-mail em projetos diferentes, ou e-mails diferentes com o mesmo primeiro nome, **Then** os `id` são diferentes.
5. **Given** o example `typing.start`, **When** chega, **Then** o callback responde `200` e é enfileirada uma ação `typing_indicator` com `author` do atendente (mesma regra de montagem), endereçada ao canal e à URN WWC do contato, sem gravar em `msgs_msg`.
6. **Given** um ticket que não é `wenichats` com contato WWC, **When** chegam `msg.create` ou `typing.start`, **Then** não há `author` nem ação nova, e o comportamento é o de hoje (para `typing.start` sem contexto WWC, responde `200` sem enfileirar).
7. **Given** qualquer `msg.create` ou `typing.start` com `user`, **When** tratado, **Then** `last_name` e `email` não aparecem em `metadata`, no JSON da fila, em logs nem em relatórios de erro (BD-003).
8. **Given** o segredo do HMAC, **When** o serviço sobe e processa pedidos, **Then** o segredo vem de variável de ambiente `MAILROOM_*`, não está no código, não está em fixture de produção e não aparece em logs.

---

### Edge Cases

- **Contato com várias URNs ou canais**: a URN WWC é escolhida na abertura e gravada no ticket (MFR-032), então o `ended` usa a mesma URN do `started`, mesmo que o contato tenha trocado a preferida. A ação nunca vai para um canal que não é WWC (AD-006).
- **Ticket aberto antes do deploy, sem a chave no `config`** (FR-046): o `ended` segue o default da seção *Assumptions*.
- **Contato não ativo, canal ausente ou organização suspensa**: sem destino válido não há ação, e isso não é erro nem muda o ticket, o `Forward` ou a resposta.
- **Aceitação da sala e transferência entre atendentes ou filas**: não passam pelo mailroom e não geram marco (FR-007). Nada a fazer.
- **Fechamento pela API `/mr/ticket/close`**: entra em MFR-011 como qualquer outro fechamento do mailroom; o marco de fim sai pela mesma regra (Clarifications 2026-11-30).
- **Ticket fechado com `externally` verdadeiro** (fechamento pedido pelo Flows, que também fecha a sala): se o `chats-engine` mandar depois um `room.update`, o ticket já está fechado e não há segundo `ended`.
- **`msg.read` ou `typing.start` para ticket já fechado**: o mailroom não filtra pelo estado do ticket, só pelo escopo (AD-006); o socket só avança status.
- **Mensagem de abertura automática enviada em nome do atendente**: chega como `msg.create` com `user` objeto e leva `author` como qualquer resposta.
- **`msg.create` sem texto e sem anexo**: continua sem criar resposta; nada é gravado, nem `author`.
- **Resposta com catálogo**: `author` vale também para as respostas de `SendReplyWithCatalog`, sem mudar o tratamento de catálogo (spec 004).
- **`delivered` e `read` fora de ordem**: o mailroom emite cada um quando o seu gatilho acontece; o "só avança" é do socket e do widget.
- **Troca do segredo do HMAC**: muda o `id` dos atendentes dali em diante; o histórico gravado não muda (AD-005, consequências).
- **Eventos novos durante a implantação em partes**: instâncias antigas respondem `400` a `typing.start` e `msg.read`; por isso o mailroom é implantado inteiro antes de o `chats-engine` enviar os tipos novos (ver *Entrega*).
- **Marco recuperado depois do fato** (MFR-031): chega ao socket tarde. Como o socket decide o status pelo último marco gravado (AD-003, item 7), mensagens do shopper gravadas na janela de atraso podem ter status diferente do que FR-024 pede. O mailroom não muda essa regra; o socket trata o caso (Clarifications 2026-11-30, OQ-9).
- **Redis totalmente indisponível** no momento de gravar o marco pendente: o registro não existe e o marco se perde. É a perda residual que MFR-031 não cobre; ver OQ-9.

## Requirements *(mandatory)*

### Functional Requirements

**Transversais (valem para as três histórias)**

- **MFR-001** (AD-006, item 1; BD-001): O mailroom MUST emitir `author` e as ações novas (`human_support_event`, `message_status`, `typing_indicator` com `author`) só para tickets do ticketer `wenichats` cujo contato tem URN em canal WWC, endereçadas a esse canal e a essa URN. Fora disso, o comportamento MUST ser o de hoje e nenhuma chave nova pode aparecer nos metadados nem na fila.
- **MFR-002** (Princípio VII; AD-002, AD-003): Falhar ao montar ou enfileirar `author`, ação, marco ou status MUST NOT impedir nem alterar a abertura do ticket, o fechamento do ticket, o repasse (`Forward`) ou a criação e o envio da resposta do atendente. A falha MUST ser registrada (ver MFR-006) e não pode virar erro para quem chamou, salvo o caso explícito do `msg.read`, que segue MFR-033. Para `started` e `ended`, a falha de enfileiramento MUST também entrar na recuperação de MFR-031; registrar o log não basta.
- **MFR-003** (Princípio VI; "Não invente campos"): Todo `metadata` produzido MUST validar contra `courier-msg-metadata.schema.json` e `human-support-shared.schema.json`: só as chaves `author`, `action_type`, `human_support_event` e `message_status` novas, em `snake_case`, sem campo extra e sem horário em `message_status`. As chaves existentes (`chats_msg_uuid`, `response_to_external_id`, catálogo e as demais) MUST manter o significado e o comportamento de hoje. Uma ação MUST levar exatamente a chave do seu `action_type`.
- **MFR-004** (AD-001; contrato de metadados): `human_support_event` e `message_status` MUST ser ações: MUST NOT ser gravadas em `msgs_msg`, MUST NOT consumir franquia (topup) nem ter status de envio, com o mesmo tratamento que `typing_indicator` já recebe. `typing_indicator` MUST continuar sem ser gravado.
- **MFR-005** (item 10; contrato de metadados): As ações MUST ser enfileiradas com a **mesma prioridade das respostas de ticket** do mesmo canal, para que um marco não ultrapasse a mensagem anterior. O mailroom MUST NOT criar prioridade própria para as ações (ver OQ-3).
- **MFR-006** (Princípios IV e V): Logs e relatórios de erro dos fluxos desta feature MUST conter só IDs opacos, canal e projeto (por exemplo `event_id`, `chats_msg_uuid`, UUID do ticket, UUID do canal, `org_id` ou UUID do projeto, quantidade de ids). MUST NOT conter texto de mensagem, nome, sobrenome, e-mail, URN, telefone, os `external_id` por extenso em lote, segredo, nem o estado da confirmação de leitura.
- **MFR-007** (AD-005; Princípio II): O segredo do HMAC MUST vir de uma variável de ambiente lida por `runtime.Config`, com `help` e valor padrão sem segredo real, MUST NOT estar no código, em fixtures de produção ou em logs, e MUST NOT ser reutilizado de outro segredo do mailroom. Um nome de variável é decisão do plano.
- **MFR-008** (Princípio IX; AD-002): A feature MUST ser sem estado no processo: idempotência vem do `event_id` determinístico e não de memória do mailroom, de modo que qualquer instância produz o mesmo resultado para o mesmo evento.
- **MFR-009** (Princípio III; modelo de erro do Architecture Document): O callback `event_callback` MUST manter as respostas `200 {"status":"handled"}`, `400` (corpo inválido ou tipo desconhecido), `404` (ticket desconhecido) e `500` (falha interna) e a ordem de hoje (resolver o ticket antes de tratar o tipo). `msg.create` e `room.update` MUST manter o comportamento atual além do que está nesta spec. O corpo MUST ser lido com limite de tamanho e validado quanto a tipo, formato e faixa; chaves além das do contrato MUST ser ignoradas (leitor tolerante) e MUST NOT gerar `400` (OQ-7).

**US1 — marcos de início e fim**

- **MFR-010** (AD-002, item 1): O mailroom MUST enfileirar `human_support_event` `started` quando um ticket `wenichats` de contato WWC é aberto, por qualquer caminho de abertura do mailroom, e só depois de o ticket estar gravado como aberto. Se a abertura falhar ou for desfeita, MUST NOT haver `started`. Se o enfileiramento do `started` falhar, MUST seguir MFR-031.
- **MFR-011** (AD-002, item 1; FR-003, FR-006): O mailroom MUST enfileirar `human_support_event` `ended` quando um ticket `wenichats` de contato WWC passa de aberto para fechado, por qualquer caminho de fechamento que passa pelo mailroom (callback `room.update`, fechamento por API do mailroom, fechamento pedido pelo Flows, fechamento na fila sem atendente). O gatilho MUST ser a transição real de aberto para fechado, e não a chamada: fechar um ticket que já estava fechado MUST NOT gerar novo `ended`. Se o enfileiramento do `ended` falhar, MUST seguir MFR-031: a recuperação usa o marco pendente guardado, e não uma nova transição, porque na repetição o ticket já está fechado. Por confirmação (Clarifications 2026-11-30), todo fechamento de ticket `wenichats` passa pelo mailroom, pelo callback `room.update` ou pela API `/mr/ticket/close`; não há fechamento direto no banco a cobrir.
- **MFR-012** (AD-002, item 2; FR-035): `occurred_at` MUST ser o `opened_on` (em `started`) ou o `closed_on` (em `ended`) gravados no ticket, em RFC 3339, UTC, com milissegundos, e MUST NOT ser o instante do enfileiramento, para que um marco entregue tarde ou repetido leve o horário real.
- **MFR-013** (AD-002, item 2; `humanSupportEvent`): `event_id` MUST ser UUID calculado só a partir de (ticket, evento), sem relógio, sem aleatoriedade e sem estado de instância (UUIDv5 com um namespace constante é o formato do example do contrato). MUST ser diferente para `started` e `ended` do mesmo ticket e MUST NOT ser o UUID do ticket nem permitir recuperá-lo.
- **MFR-014** (AD-002; FR-007): O mailroom MUST NOT emitir marco para aceitação da sala nem para transferência entre atendentes ou filas.

**US2 — Entregue e Lida**

- **MFR-015** (item 1; AD-003, item 5; `chats-room-callback.schema.json`): O callback MUST aceitar `msg.read` com `content.room` (UUID) e `content.external_ids` (lista de 1 a 200 itens únicos) e responder pelo mesmo modelo de erro (MFR-009). Corpo sem `room`, sem lista, com lista vazia ou com mais de 200 itens MUST responder `400`.
- **MFR-016** (item 4; AD-003, item 5): Um `msg.read` válido de ticket em escopo MUST virar uma ação `message_status` com `status: read` e `ids` iguais aos `external_ids` recebidos, como um único lote (no máximo 200). O mailroom MUST NOT acrescentar, filtrar por critério próprio, reordenar com efeito de negócio nem juntar `msg.read` de callbacks diferentes.
- **MFR-017** (AD-003, item 2; `clientMessageId`): Ids fora do formato `^[A-Za-z0-9_-]{1,64}$` MUST ser tratados como ausentes: descartados, sem `400` quando o corpo é válido. Se nenhum id resta, o callback MUST responder `200` sem enfileirar.
- **MFR-018** (item 7; AD-003, item 4): Quando uma mensagem do shopper de canal WWC é repassada com sucesso a um ticket `wenichats` aberto e tem `external_id` válido, o mailroom MUST enfileirar `message_status` `delivered` com `ids = [external_id]`, endereçado ao canal e à URN da mensagem. Se houver mais de um ticket aberto, MUST emitir um único `delivered` por mensagem.
- **MFR-019** (AD-003, itens 2 e 4; Princípio XII): Sem `external_id` válido, ou com o repasse falhando, o mailroom MUST NOT emitir `delivered`. O resultado do repasse passa a ser usado só para essa decisão; o tratamento da mensagem recebida (repasse, gatilhos, sessão, fluxo) MUST continuar exatamente como hoje, inclusive quando o repasse falha.
- **MFR-020** (AD-009; FR-051): O mailroom MUST NOT conhecer, consultar, guardar, repassar nem registrar a configuração de confirmação de leitura. `msg.read` é repassado como chega; a ausência de Lida com a configuração desativada é efeito de o `chats-engine` não o emitir.

**US3 — autor e digitação**

- **MFR-021** (AD-005, item 1; `author`): Para cada `msg.create` de ticket em escopo com `content.user` objeto, o mailroom MUST montar `author = {type: "human_agent", name, id}`, onde `name` é só o primeiro nome (`first_name` sem espaços nas pontas, omitido quando vazio, FR-027) e `id` é `ha_` seguido dos 32 primeiros caracteres hexadecimais de HMAC-SHA256(segredo do mailroom, `<project_uuid>:<e-mail em minúsculas>`).
- **MFR-022** (AD-005, item 3): Com `content.user` nulo, o `author` MUST ser `{type: "human_agent"}` sem `name` e sem `id`. Nenhuma resposta do Live Desk MUST sair com `author` de agente de IA nem sem `author` quando o canal e o ticket estão em escopo.
- **MFR-023** (AD-005, item 2; FR-028): O `author` MUST ser gravado em `msgs_msg.metadata` da resposta (retrato do envio, sem sincronização posterior) e enviado nos metadados da fila. Vale para todas as respostas criadas pelo `msg.create` (texto, mídia e catálogo).
- **MFR-024** (BD-003; AD-005, item 2): Sobrenome e e-mail MUST NOT sair do mailroom: o e-mail só entra no cálculo do `id` em memória, e nem ele nem o sobrenome podem estar em `metadata`, na fila, na linha de `msgs_msg`, em logs ou em erros.
- **MFR-025** (AD-005, item 1): O `id` MUST ser estável por (projeto, e-mail sem distinção de caixa) enquanto o segredo não muda, MUST diferir entre projetos e entre e-mails diferentes, e MUST NOT ser reversível sem o segredo.
- **MFR-026** (item 1; AD-004; `chats-room-callback.schema.json`): O callback MUST aceitar `typing.start` com `content.room` (UUID) e `content.user` (com `first_name` e `email`), pelo mesmo modelo de erro (MFR-009).
- **MFR-027** (item 3; AD-004): Um `typing.start` de ticket em escopo MUST virar uma ação `typing_indicator` com `author` montado pela mesma regra do `msg.create` (MFR-021 e MFR-022), sem gravar em `msgs_msg`. Uma ação `typing_indicator` de atendente MUST sempre levar `author`, porque sem `author` ela significa agente de IA. Cada heartbeat gera uma ação (a limitação de taxa é do `chats-engine`).

**Desempenho, carga e entrega**

- **MFR-028** (item 10; NFR-001; Princípio IX): O tempo entre o evento que gera a ação (recebimento do callback, ou ticket gravado como aberto ou fechado, ou repasse concluído) e a ação estar na fila do `courier` MUST ter P95 ≤ 0,5 s, sob a carga de pico declarada abaixo. O mailroom MUST NOT acrescentar chamada síncrona nova a outro serviço no caminho dessas ações.
- **MFR-029** (Princípios VI e XVI; *Delivery Sequence*): A mudança MUST ser aditiva (chaves opcionais, tipos novos aceitos pelo callback), registrada em `WENI-CHANGELOG.md` na versão que a entrega, e o mailroom MUST ser implantado depois do socket e do `courier` e antes de o `chats-engine` enviar `typing.start` e `msg.read`.
- **MFR-030** (Princípio XI): Limites e literais com significado (lote de 200, comprimento máximo do nome, prefixo `ha_`, 32 caracteres hexadecimais, namespace do `event_id`) MUST ser constantes nomeadas ou valores de `runtime.Config`.
- **MFR-031** (Princípio VIII; AD-002, item 2; orçamento de erro de NFR-001, "0 marcos perdidos"; Clarifications 2026-11-30): Quando o enfileiramento de `started` ou `ended` falha, o mailroom MUST guardar o marco pendente no Redis, com o que é preciso para enfileirá-lo de novo (`event_id`, `event`, `occurred_at`, canal e URN, como na ação), e MUST reenfileirá-lo por um job periódico até dar certo. Regras:
  - a tentativa na hora e as retentativas do job têm número máximo e intervalo crescente (*backoff*), definidos em `runtime.Config`;
  - o job MUST coordenar as instâncias por trava no Redis (Princípio IX), para que duas instâncias não reenfileirem o mesmo marco ao mesmo tempo; se acontecer, a duplicata colapsa pelo `event_id` (MFR-013);
  - o registro pendente sai do Redis só depois do enfileiramento bem-sucedido;
  - esgotadas as tentativas, o registro MUST ir para uma fila de falhas no Redis, com log só com IDs, canal e projeto (MFR-006); MUST NOT ser descartado;
  - o registro pendente tem tempo de vida limitado em `runtime.Config`; o valor é decisão do plano (ver OQ-9);
  - o registro MUST NOT conter sobrenome, e-mail, texto de mensagem nem o estado da confirmação de leitura (MFR-006, MFR-024);
  - só nesse caso o `room.update` responde `200` mesmo com a falha de enfileiramento, porque o marco já está guardado; se nem o registro pendente pode ser gravado, responde `500` (ver Edge Cases). Essa é a única mudança de código de resposta para falha de enfileiramento em relação a hoje.
- **MFR-033** (Princípios VII e VIII; AD-003, item 5; AD-004; Clarifications 2026-11-30): Se o enfileiramento da ação `message_status` `read` (vinda de `msg.read`) falha, o callback MUST responder `500`, para o `chats-engine` repetir, porque o evento é idempotente. Se o enfileiramento da ação `typing_indicator` (vinda de `typing.start`) falha, o callback MUST responder `200`, registrar o erro só com IDs (MFR-006) e não repetir, porque o próximo heartbeat renova o indicador. Em nenhum dos dois o erro pode ser silencioso (Princípio VIII). Se as tentativas do `chats-engine` se esgotam, a Lida só volta na próxima abertura da sala ou numa mensagem nova do contato; isso é aceito.
- **MFR-032** (AD-006, item 1; AD-002, item 2; Clarifications 2026-11-30): Na abertura de ticket `wenichats` de contato com URN WWC, o mailroom MUST gravar no `config` do ticket a URN WWC que vai endereçar `started` e `ended`. A escolha é: a URN preferida do contato, se for de canal WWC; senão, a primeira URN do contato de canal WWC; se nenhuma for WWC, nenhum marco é emitido e nada é gravado. As duas aberturas (pelo evento do Flows e pela API de abertura do mailroom) MUST aplicar a mesma regra. `started` e `ended` MUST usar a URN gravada, mesmo que a preferida do contato mude depois. A URN é dado de endereçamento: MUST NOT aparecer em log nem em relatório de erro (MFR-006).

### Carga de pico declarada (Princípio IX)

Valores copiados da tabela *Binding Non-Functional Requirements* do Architecture Document, como **picos** e limites superiores (não médias). Os picos de 1 minuto não foram medidos (risco herdado, sem dono no mailroom).

| Fluxo | Pico (janela) | Origem |
|-------|---------------|--------|
| Marco `started` | ≈ 20/min (limite superior: salas criadas em todos os canais, pico de 1 h) | NFR-001 |
| Marco `ended` | ≈ 20/min | NFR-001 |
| `message_status` `read` (callbacks `msg.read`) | ≈ 135/min, até 200 ids por evento | NFR-001 |
| `message_status` `delivered` | ≈ 135/min | NFR-001 |
| `typing_indicator` de atendente (callbacks `typing.start`) | ≈ 370/min (≤ 1 a cada 5 s por atendente digitando) | NFR-001, NFR-002 |
| **Total de ações novas** | **≈ 700/min** (≈ 505/min de callbacks novos, além dos ≈ 174/min de callbacks de hoje em pico de 24 h) | Architecture Document |

### Key Entities *(include if feature involves data)*

- **Ticket `wenichats` de contato WWC**: o registro que o mailroom já tem. Fornece `opened_on` e `closed_on` e a transição aberto → fechado. Não ganha coluna nova; ganha uma chave no `config` com a URN WWC de endereçamento (MFR-032).
- **Ação do courier**: mensagem enfileirada que não é mensagem (`action_type` presente). Nunca vai para `msgs_msg`, nunca tem status de envio. Tipos: `typing_indicator`, `human_support_event`, `message_status`.
- **Marco (`human_support_event`)**: `event_id`, `event` (`started` ou `ended`) e `occurred_at`. Um por transição de ticket.
- **Marco pendente**: marco que não foi enfileirado na hora; fica no Redis até ser enfileirado ou ir para a fila de falhas (MFR-031). Não é campo do ticket.
- **Atualização de status (`message_status`)**: `ids` (1 a 200 IDs de mensagem do shopper) e `status` (`delivered` ou `read`). Sem horário.
- **Autor (`author`)**: `human_agent` com `name` (primeiro nome, retrato do envio) e `id` (`ha_` + 32 hex, pseudônimo), ou `human_agent` sem os dois (mensagem de sistema). Fica em `msgs_msg.metadata` e na fila.
- **ID da mensagem do shopper (`external_id`)**: gerado no widget e só transportado; o mailroom já o repassa ao `chats-engine` no `Forward`.

## Success Criteria *(mandatory)*

Critérios de verificação do slice do mailroom. Não redefinem os critérios de sucesso do produto (SC-001, SC-002) nem os NFR herdados; mostram como o mailroom contribui para eles.

### Measurable Outcomes

- **MSC-001**: Os quatro `examples` de `courier-msg-metadata.schema.json` e os quatro de `chats-room-callback.schema.json` são reproduzidos em teste de fluxo: cada callback de exemplo produz a saída esperada, e toda saída do mailroom validada contra o schema passa. (Contribui para SC-001.)
- **MSC-002**: Em teste de carga no pico declarado, P95 do evento até a ação na fila do `courier` ≤ 0,5 s (NFR-001), sem queda no tempo de abrir, fechar e repassar tickets.
- **MSC-003**: Com o Redis indisponível, 100% das aberturas, fechamentos, repasses e respostas do atendente têm o mesmo resultado de hoje (MFR-002).
- **MSC-004**: Para o mesmo (ticket, evento) processado duas ou mais vezes, 100% das ações têm o mesmo `event_id`; para uma transição real, exatamente uma ação `started` e uma `ended`.
- **MSC-005**: Em 100% dos casos de teste, nenhum sobrenome, e-mail, segredo, texto de mensagem ou URN aparece em `metadata`, na fila, em logs ou em relatórios de erro (MFR-006, MFR-024).
- **MSC-006**: Os tipos de callback existentes mantêm os códigos de resposta e os efeitos de hoje (suíte atual verde), e os tipos novos respondem `200`, `400`, `404` e `500` como na MFR-009.
- **MSC-007**: Nenhuma ação nova é enfileirada para ticket de outro ticketer nem para contato sem URN WWC (MFR-001).
- **MSC-008**: Com falha transitória do enfileiramento de marcos, 100% dos marcos são enfileirados depois pelo job, sem duplicata visível, ou ficam na fila de falhas com log; nenhum some sem registro (MFR-031).

## Assumptions

- Os defaults abaixo valem até a resposta das perguntas abertas; nenhum contradiz BD ou AD.
- O canal de uma URN é o indicado pelo parâmetro `channel` da própria URN, como o mailroom já lê (`GetURNChannelID`); o canal é WWC quando o tipo dele é `WWC`. O esquema da URN (`ext` nos dados de teste) não identifica o canal sozinho. Qual URN usar quando o contato tem mais de uma está em MFR-032 (Clarifications 2026-11-30).
- Ticket aberto antes do deploy não tem a chave da URN no `config`. O `ended` desse ticket usa a única URN WWC do contato, se houver exatamente uma; se houver mais de uma ou nenhuma, o marco não é enviado, o caso é registrado só com IDs e a tag se corrige na reconexão pelo `get_human_support_state` (AD-006, consequências). Isto é um default adotado nesta spec; ver OQ-1.
- O `event_id` usa UUIDv5 sobre uma entrada fixa de (ticket, evento) com namespace constante do mailroom; só a determinação é herdada (AD-002), o algoritmo exato é decisão do plano.
- Um `msg.read` com corpo estruturalmente válido nunca responde `400` por causa do conteúdo dos ids (ids inválidos são descartados, MFR-017), para o `chats-engine` não repetir uma chamada que não vai passar.
- Falha ao enfileirar `typing.start` responde `200` (digitação não é crítica, o próximo heartbeat renova); falha ao enfileirar `msg.read` responde `500`, para o `chats-engine` repetir (o evento é idempotente). Confirmado em Clarifications 2026-11-30 (MFR-033).
- Se o segredo do HMAC, o UUID do projeto ou o e-mail do atendente não estão disponíveis, o `author` sai como `{type: "human_agent"}` sem `name` e sem `id`, e o erro é registrado só com IDs. Ver OQ-5.
- O `first_name` com mais de 80 caracteres é cortado em 80 para o `author` continuar válido. Ver OQ-6.
- O mailroom não valida o estado do ticket (aberto ou fechado) para `typing.start`, `msg.read` e `msg.create`, como `msg.create` já faz hoje.
- Todo fechamento de ticket `wenichats` passa pelo mailroom (Clarifications 2026-11-30), pelo callback `room.update` ou pela API `/mr/ticket/close`; por isso MFR-011 cobre todos os fechamentos.
- Dependências: o socket trata o marco recuperado com atraso (Clarifications 2026-11-30, OQ-9); o `courier` e o socket sobem antes (aceitam as ações novas e o `author`); o `chats-engine` só envia os tipos novos depois do mailroom; a lista de canais do socket (AD-007) é o único controle de liberação e o mailroom emite sempre dentro do escopo MFR-001.

## Perguntas abertas (código real x arquitetura)

Nenhuma contradiz uma decisão binding. Cada uma tem um default adotado nesta spec e nenhuma bloqueia a escrita do plano; a decisão não é tomada por conta própria quando o código real diverge do Architecture Document em https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status .

| ID | Pergunta | Default adotado | Dono | Bloqueia |
|----|----------|-----------------|------|----------|
| OQ-1 | O ticket não guarda o canal. Como o mailroom escolhe canal e URN para o contato com várias URNs ou canais (o `Open` usa a URN preferida ou a primeira)? | Resolvida em 2026-11-30 (MFR-032): URN WWC escolhida na abertura e gravada no `config` do ticket. Resta só o default do ticket antigo (Assumptions). | Tech lead mailroom (Lucas Linhares) | Plano |
| OQ-2 | O Flows pode fechar ticket direto no banco sem passar pelo mailroom? Nesse caso não há `ended` (MFR-011 cobre só os caminhos do mailroom). Resolvida em 2026-11-30 (Clarifications) e confirmada em 2026-12-01: o Flows nunca fecha ticket direto no banco. Não há caminho sem `ended` a cobrir. | Tech lead mailroom e squad Engine (Flows) | Fechada |
| OQ-3 | Respostas de ticket entram hoje com prioridade em lote (não alta). "Mesma prioridade" (item 10) herda isso. A fila do `courier` cumpre NFR-001 (≤ 0,5 s do mailroom à fila e ≤ 1 s da fila ao socket) nessa prioridade? | Seguir a prioridade das respostas de ticket, sem criar uma nova (MFR-005). | Tech lead `courier` [a definir] | Spec do `courier`; passo 6 da entrega |
| OQ-4 | Resposta quando o enfileiramento de `msg.read` ou `typing.start` falha: `500` (o `chats-engine` repete) ou `200`? | Resolvida em 2026-11-30 (MFR-033): `msg.read` → `500`; `typing.start` → `200` com erro registrado. | Tech lead mailroom e tech lead `chats-engine` (Kallil Souza) | Plano |
| OQ-5 | Falta segredo, UUID do projeto ou e-mail para calcular `author.id`: o contrato não permite `name` sem `id`. | `author = {type: "human_agent"}` sem `name` e sem `id` (nunca ausente, para não ser lido como agente de IA, AD-008 item 4) e erro registrado só com IDs. | Tech lead mailroom | Plano |
| OQ-6 | O callback aceita `first_name` de até 150 caracteres e `author.name` de até 80. | Cortar em 80 caracteres. | Tech lead mailroom | Plano |
| OQ-7 | Rigor da validação do callback: o contrato fecha `typing.start` e `msg.read` (`additionalProperties: false`) e exige `user.email` com formato de e-mail. | Tolerar chaves extras; validar tipo, formato e faixa do que o mailroom usa; `user.email` ausente em `msg.create` não derruba a resposta (cai no default da OQ-5). | Tech lead mailroom | Plano |
| OQ-8 | A Product Spec não tem tag e o Architecture Document está em Draft sem tag (Princípio XIII exige produto tagueado e pin imutável). | Fixar no commit `5dbf6b3`; trocar pela tag quando existir e registrar em *Divergences* se o pin mudar. | PM (Matheus Soares) e Paulo Bernardo | Fixação definitiva |
| OQ-9 | Um marco recuperado (MFR-031) chega tarde. O socket decide o status pelo último marco gravado (AD-003, item 7), então mensagens do shopper gravadas durante o atraso podem não ter o status que FR-024 pede. Se o Redis cai por completo, nem o registro pendente é gravado. | Resolvida em 2026-11-30 (resposta curta): o socket trata o marco recuperado com atraso. Dependência para a Engineering Spec do socket, porque o AD-003, item 7 não descreve esse caso. A perda com Redis total segue como risco registrado. | Paulo Bernardo (arquitetura) e tech lead do socket | Plano; aceite de MFR-031 |

## Observações do código atual

Lidas no checkout atual (`main`; o Architecture Document registra o mailroom em `584ec7a2`). Registradas para o plano, sem mudar nenhuma decisão.

- **Callback** (`services/tickets/wenichats/web.go`): resolve o ticket primeiro (`404`), depois o `OrgAssets` (`400`), depois o tipo; só `msg.create` e `room.update` são aceitos e qualquer outro tipo responde `400 invalid event type`. Coerente com o contrato. O campo `user` hoje é lido e ignorado.
- **Fechamento** (`room.update`): chama `tickets.Close`, que usa `models.CloseTickets`. Essa função só fecha o ticket que ainda está aberto (exceto quando `request` não é vazio) e define `closed_on` no próprio fechamento. Outros chamadores do mesmo ponto: API de fechamento do mailroom e a sincronização do Zendesk. Cobre MFR-011: todo fechamento `wenichats` passa por esses caminhos (Clarifications 2026-11-30). Confirmado no código: se o enfileiramento do `ended` falha, a resposta é `500`, mas o ticket já está fechado no banco; na repetição do chats-engine, `CloseTickets` ignora ticket já fechado, então o `ended` nunca sai. É o motivo de MFR-031 (Clarifications 2026-11-30).
- **Abertura**: o ticket é inserido pelo gancho do evento "ticket aberto" (dentro da transação do fluxo) e pela API de abertura do mailroom. `started` precisa acontecer só depois de o ticket estar gravado como aberto (MFR-010). Os dois caminhos gravam o `config` do ticket: a montagem a partir do evento do Flows (`core/handlers/ticket_opened.go`, que hoje grava só `contact-uuid` e `contact-display`) e a API de abertura (`web/ticket/open.go`). A URN WWC (MFR-032) entra nos dois.
- **Gravação das mensagens** (`core/models/msgs.go`): na criação de mensagens de broadcast só `action_type = typing_indicator` é separado da gravação em `msgs_msg` e da alocação de franquia. As duas ações novas hoje seriam gravadas; MFR-004 exige estender esse tratamento.
- **Prioridade**: respostas de ticket são montadas sem sessão e saem com prioridade em lote (`HighPriority = false`). Ver OQ-3.
- **Repasse** (`core/tasks/handler/worker.go`): `ForwardIncoming` é chamado para todos os tickets abertos do contato e o retorno é descartado. O `delivered` (MFR-018, MFR-019) passa a usar o retorno e só para tickets `wenichats` de contato WWC; o resto do tratamento fica como está (Princípio XII). O `MsgExternalID` da mensagem recebida já chega do `courier`.
- **Projeto**: o UUID do projeto está em `Org.ProjectUUID()` e pode estar vazio em organizações sem esse dado (OQ-5).

## Conformidade com a constituição do mailroom (resumo)

| Princípio | Onde esta spec responde |
|-----------|------------------------|
| II Segredos | MFR-007: segredo do HMAC em `MAILROOM_*`, fora de logs |
| III Nunca confiar no cliente | MFR-009, MFR-015, MFR-017, MFR-026: callback validado e com limite de tamanho. Ausência de autenticação no callback: exceção aceita em plan.md (Complexity Tracking) |
| IV e V Observabilidade e erros | MFR-006: só IDs, canal e projeto |
| VI Contratos versionados | MFR-003, MFR-029: aditivo, contratos 1.0.0, tolera formato antigo e novo |
| VII Falhar com graça | MFR-002: falha ao enfileirar nunca impede abrir, fechar ou repassar |
| VIII Retentativa limitada | MFR-008, MFR-013, MFR-031: eventos idempotentes; marco pendente com retentativa limitada e fila de falhas; `Forward` mantém as retentativas de hoje |
| IX Escala e pico | MFR-008, MFR-028, tabela de carga de pico |
| X Testes de fluxo | *User Scenarios & Testing*: sucesso e falha por história, contra os `examples` |
| XI Explícito | MFR-030: literais com significado são constantes |
| XII Mudanças contidas | MFR-019: só o retorno do repasse passa a ser usado |
| XIII e XIV Rastreabilidade | *Inheritance from Product Spec*; OQ-8; *Divergences*: none |
| XVI Changelog | MFR-029: entrada em `WENI-CHANGELOG.md` |

## Entrega e compatibilidade (visão do mailroom)

Herdado de *Delivery Sequence and Parallelism*, só o que toca o mailroom:

- Ordem: socket (lista de canais vazia) e `courier` → **mailroom** → `chats-engine` e Live Desk. O mailroom precisa subir antes porque hoje responde `400` a tipos desconhecidos.
- Desde o deploy do mailroom, as ações novas existem para todos os canais WWC, mesmo os desligados na lista do socket (AD-007): é o risco de volume já registrado.
- Rollback: o mailroom só volta depois de desligar a lista do socket, para não deixar canais liberados sem marcos.
- Paralelismo: o mailroom pode começar no primeiro dia contra os `examples` de `contracts/`, sem esperar os outros repositórios.

## Rastreabilidade (item de engenharia → história → requisitos → herdado)

| Item | História | Requisitos desta spec | Herdado citado |
|------|----------|-----------------------|----------------|
| 1 Callback `typing.start` e `msg.read` | US2, US3 | MFR-009, MFR-015, MFR-017, MFR-026 | AD-003, AD-004, contrato do callback |
| 2 `author` na resposta | US3 | MFR-021 a MFR-025 | AD-005, BD-003, FR-027, FR-028 |
| 3 `typing.start` → `typing_indicator` | US3 | MFR-027 | AD-004 |
| 4 `msg.read` → `message_status` `read` | US2 | MFR-016, MFR-020 | AD-003, AD-009, BD-002 |
| 5 `started` | US1 | MFR-010, MFR-012, MFR-013, MFR-031, MFR-032 | AD-002, FR-001, FR-005 |
| 6 `ended` | US1 | MFR-011, MFR-012, MFR-013, MFR-014, MFR-031, MFR-032 | AD-002, FR-003, FR-006, FR-007 |
| 7 `delivered` | US2 | MFR-018, MFR-019 | AD-003, FR-018 |
| 8 Escopo | US1, US2, US3 | MFR-001 | AD-006, BD-001 |
| 9 Falha, idempotência, segredo, logs | US1, US2, US3 | MFR-002, MFR-006, MFR-007, MFR-008 | Princípios II, IV, VII, VIII |
| 10 Prioridade e latência | US1, US2, US3 | MFR-005, MFR-028 | NFR-001 |
