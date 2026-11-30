# Architecture Document: Atendimento humano visível no Shopping Assistant (tag, marcos, horário, status de leitura e nome do atendente)

**Feature**: `009-sa-human-support-status`

**Verdict**: full

**Status**: Draft

**Version**: arch-v1 — tag `009-sa-human-support-status/arch-v1` once approved

**Created**: 2026-11-23 | **Last amended**: 2026-11-24

## Inheritance from Product Spec

- Product Spec: Atendimento humano visível no Shopping Assistant (tag, marcos, horário, status de leitura e nome do atendente) — https://github.com/weni-ai/vtex-cx-experience-specs/blob/5dbf6b398115c695326e59d65ce7113a8acaa97d/specs/009-sa-human-support-status/spec.md
- Pinned version: commit `5dbf6b398115c695326e59d65ce7113a8acaa97d`, emenda de 2026-11-24 (confirmação de leitura no Live Desk), mesclada na `main` pelo PR #39. A Product Spec ainda não tem tag; a herança está fixada no commit, não numa tag.
- Inherited binding decisions: `BD-001`, `BD-002`, `BD-003`, `BD-004`, `BD-005`, `BD-006`, `BD-007`, `BD-008`, `BD-009`
- Divergences: none

## Assessment

| Criterion | Applies | Evidence in the Product Spec |
|-----------|---------|------------------------------|
| More than one repository or team changes | yes | *Inputs for Architecture & Engineering* (*Teams and products involved*): Experience (Shopping Assistant e canal), Engage (Live Desk, inclusive a configuração de confirmação de leitura, FR-047 a FR-053) e Engine (ciclo do atendimento). No código: `webchat-react`, `webchat-service`, `weni-webchat-socket`, `courier`, `mailroom` e `chats-engine`. |
| A public interface between repositories changes | yes | FR-005 a FR-033 e *Technical hypotheses*: hoje nenhum contrato carrega início ou fim do atendimento, entrega, leitura, autor ou nome de quem digita. Mudam o callback de sala `chats-engine` → `mailroom`, os metadados da fila `mailroom` → `courier`, o `POST /send` e o `POST /c/wwc/{uuid}/receive` entre `courier` e `weni-webchat-socket`, os frames WebSocket e a API pública do `@weni/webchat-service`. |
| New service, datastore, queue or infrastructure | no | *Data and persistence expectations*: reusa o MongoDB de histórico do `weni-webchat-socket`, a fila Redis do `courier`, o banco do Flows e o callback de sala existente. Nenhum serviço, fila ou datastore novo. |
| Data owned by one service is written or read by another | yes | *Key Entities* e *Interactions with other modules or products*: o primeiro nome e a leitura pelo atendente são do `chats-engine` e passam a ser gravados no Flows (`msgs_msg.metadata`) e no MongoDB do socket; o início e o fim do atendimento são do ticket (`mailroom`/Flows) e passam a ser marcos no histórico do socket. |
| Security, privacy or compliance impact | yes | *Privacy & Data Protection*, BD-003 e *Privacy and security impact*: o shopper passa a ver o primeiro nome do atendente e, com a confirmação de leitura ativada (BD-009), se ele leu as mensagens; o nome fica com as mensagens mesmo depois da exclusão dos dados do atendente; o estado da configuração nunca pode chegar ao shopper (FR-051). |
| Scale beyond what the affected services handle today | yes (risk recorded) | *Volume and scale* e NFR-001: eventos novos por mensagem do shopper (Entregue), por abertura de conversa (Lida), por digitação (heartbeat) e por ticket (dois marcos) passam pela fila do `courier` e pelo socket, que hoje não recebem nada disso. |

**Verdict**: `full` — seis repositórios de três squads mudam, com contratos novos em cinco fronteiras. Dados do Live Desk (nome e leitura do atendente) e do ticket passam a ser gravados e exibidos por outros serviços, com impacto de privacidade, e o volume de eventos novos no caminho `mailroom` → `courier` → socket precisa de NFR vinculante. A referência técnica confirmou `full` em 2026-11-23.

## Approval

- Technical reference (author): Paulo Bernardo

| Repository              | Tech lead      | Status  |
| ----------------------- | -------------- | ------- |
| `webchat-react`         | Paulo Bernardo | pending |
| `webchat-service`       | Paulo Bernardo | pending |
| `weni-webchat-socket`   | Paulo Bernardo | pending |
| `courier`               | Paulo Bernardo | pending |
| `mailroom` (Engine)     | Lucas Linhares | pending |
| `chats-engine` (Engage) | Kallil Souza   | pending |

## Impact Map

| Repository / service | Domain | Role in this feature | Engineering Spec expected | Constitution version |
|----------------------|--------|----------------------|---------------------------|----------------------|
| `chats-engine` (Engage, fora dos submódulos) | backend | Passa a enviar no callback de sala os eventos `typing.start` (heartbeat de até 1 a cada 5 s por sala e atendente) e `msg.read` (lista de `external_id` lidos, ao abrir a sala e com a sala aberta), marcando as mensagens do contato como lidas. Garante `room.update` em todos os caminhos de fechamento, inclusive a API externa (`api/v1/external/rooms/viewsets.py`, hoje sem callback). Mantém `user.first_name` e `user.email` no `msg.create`. Guarda e aplica a configuração de confirmação de leitura por projeto (ativada por padrão, alterada só por Moderador e Suporte): só coloca no `msg.read` mensagens recebidas com a configuração ativada e só emite com ela ativada no momento da leitura (AD-009). A configuração não sai do `chats-engine`. | yes | 2.1.0 |
| `mailroom` (Engine, fora dos submódulos) | backend | Origem dos marcos: emite `human_support_event` `started` ao abrir e `ended` ao fechar tickets `wenichats` de contatos em canal WWC, com `event_id` determinístico e `occurred_at` do ticket. Emite `message_status` `delivered` quando o repasse ao Live Desk dá certo (`ForwardIncoming`, hoje com retorno ignorado). Traduz `typing.start` e `msg.read` do callback em ações para o `courier`. Grava `author` (primeiro nome + ID opaco HMAC) nos metadados das respostas do atendente; sobrenome e e-mail não passam daqui. | yes | 1.0.0 |
| `engineering/courier` (`courier`) | backend | Trata `human_support_event` e `message_status` como ações (sem gravar status nem `msgs_msg`, como `typing_indicator`), repassa `author` nas mensagens e na digitação para o `POST /send` do socket, e grava `message.id` do shopper como `external_id` no `receive` do WWC. Demais handlers ignoram as chaves novas. | yes | 2.0.0 |
| `engineering/weni-webchat-socket` (`weni-webchat-socket`) | backend | Valida e aceita os tipos e campos novos no `POST /send`; persiste autor, status e marcos no MongoDB (histórico); define o `order_key` de cada item ao gravar e o envia no histórico e nos frames ao vivo; emite `message_saved` (com `order_key` e, só durante o atendimento, `status: sent`) depois do 2xx do `courier`; decide quais mensagens do shopper são do atendimento humano (AD-003, item 7); repassa `message.id` ao `courier`; aplica o controle de liberação (lista de canais + capacidade do widget) e informa `human_support_enabled` no `ready_for_message` (sem chamada externa). Responde ao frame novo `get_human_support_state` consultando o `contact_has_open_ticket` do Flows com timeout de 2 s, sem bloquear os outros frames da conexão; hoje essa consulta só existe no `verify_contact_timeout`. | yes | 2.1.0 |
| `webchat-service` | frontend | Release MINOR: gera `message.id` para toda mensagem do shopper; normaliza `author`, `message_status`, `human_support_event` e o histórico para a API pública (`camelCase`); ordena mensagens e marcos pelo `order_key` do servidor, e não pelo relógio do navegador; mantém `humanSupport`, `typingAuthor` e `features` no estado; deduz o estado do atendimento pelo último marco do histórico e o confirma com `get_human_support_state`; emite `human_support:changed`; declara a capacidade no `register` (`data.features.humanSupportStatus`, fixa em `true`, sem opção na configuração do widget). | yes | 2.1.0 |
| `engineering/webchat-react` (`webchat-react`) | frontend | Renderiza a tag do cabeçalho, os marcos, o horário com agrupamento por autor e minuto, os ícones de status, o nome no topo do balão e "[nome] está digitando", e suprime o "pensando" durante o atendimento humano. Só renderiza quando `features.humanSupportStatus` é verdadeiro. Chaves novas só em `en.json`; `pt.json` e `es.json` chegam pelo Crowdin. | yes | 3.0.0 |

**External dependencies**:

- **Live Desk front-end (Engage)**: a tela do atendente precisa sinalizar ao `chats-engine` quando ele digita e quando está com a sala aberta na tela, para gerar `typing.start` e `msg.read`. A tela do atendente não muda (FR-043). A tela de configurações do Live Desk ganha a confirmação de leitura, com nome, posição, textos e estados definidos pelo Engage, visível só para Moderador e Suporte (FR-052, FR-053). O contrato entre o front-end do Live Desk e o `chats-engine` para essa configuração é interno ao Engage e fica nas Engineering Specs do Engage. Dono: squad Engage.
- **Flows (**`engineering/flows`**)**: sem mudança de código, mas com carga nova. O `GET /api/v2/internals/contact_has_open_ticket`, que hoje o socket só chama no frame `verify_contact_timeout`, passa a ser chamado também uma vez por conexão de widget novo em canal liberado, pelo `get_human_support_state`. O dono precisa ser avisado do volume (ver *Binding Non-Functional Requirements*). Dono: squad Engine.
- **Localization / Crowdin**: traduzir `pt.json` e `es.json` do `webchat-react` depois do merge das chaves em `en.json`, antes da validação de QA. Dono: time de Localization.
- **Design (Experience)**: redação e cores finais na etapa 3 (Product Spec, *Content* e *Accessibility*); ajustes ficam no `webchat-react` e não exigem emenda aqui. Dono: Design (Experience).
- **QA (Experience)**: amostras do SC-001 e do SC-002 (alternando a confirmação de leitura) em projetos de teste da VTEX antes da liberação geral. Dono: QA (Experience).

## Solution Overview

### Components

```mermaid
flowchart LR
  LDF["Live Desk front-end<br/>(Engage)"] -->|digitação, sala aberta| CE["chats-engine<br/>(Engage)"]
  CE -->|"callback de sala:<br/>msg.create, room.update,<br/>typing.start, msg.read"| MR["mailroom<br/>(Engine)"]
  MR -->|"CreateRoom, Forward<br/>(external_id)"| CE
  MR -->|"fila Redis: respostas com author<br/>e ações human_support_event,<br/>message_status, typing_indicator"| CO["courier<br/>(handler WWC)"]
  CO -->|"mensagens recebidas<br/>(fila do mailroom)"| MR
  MR --- FDB[("Flows DB<br/>tickets, msgs_msg")]
  CO --- FDB
  CO -->|"POST /send"| WS["weni-webchat-socket"]
  WS -->|"POST /c/wwc/{uuid}/receive<br/>(message.id)"| CO
  WS --- MDB[("MongoDB<br/>histórico")]
  WS -->|"contact_has_open_ticket<br/>(get_human_support_state, timeout 2 s)"| FL["flows<br/>(sem mudança de código)"]
  WS <-->|"WebSocket frames"| SV["webchat-service"]
  SV -->|"Message, estado, eventos"| RE["webchat-react"]
```

### Main Flows

Conexão, transferência, mensagem do shopper com status, aceitação, leitura, digitação e encerramento. Toda mudança que chega ao `webchat-service` é repassada ao `webchat-react` pela API pública (`message:received`, `message:updated`, `human_support:changed`); o diagrama mostra esse repasse só nos marcos.

```mermaid
sequenceDiagram
  participant LD as Live Desk front-end
  participant CE as chats-engine
  participant MR as mailroom
  participant CO as courier
  participant WS as weni-webchat-socket
  participant FL as flows
  participant SV as webchat-service
  participant RE as webchat-react

  SV->>WS: register (data.features.humanSupportStatus=true)
  WS->>WS: canal na lista e widget com a capacidade (AD-007, AD-008)
  WS-->>SV: ready_for_message (human_support_enabled, history), só MongoDB
  SV->>SV: deduz humanSupport.active pelo último marco do histórico
  SV-->>RE: features.humanSupportStatus, humanSupport.active (dedução)
  SV->>WS: get_human_support_state
  WS->>FL: contact_has_open_ticket (timeout 2 s)
  FL-->>WS: has_open_ticket
  WS-->>SV: human_support_state (active)
  SV-->>RE: humanSupport.active confirmado

  Note over MR: O fluxo do agente de IA envia o anúncio e abre o ticket wenichats
  MR->>CE: CreateRoom (callback_url)
  CE-->>MR: sala criada (na fila)
  MR->>CO: mensagem de anúncio do agente de IA
  MR->>CO: ação human_support_event started (occurred_at = opened_on)
  CO->>WS: POST /send message (anúncio)
  CO->>WS: POST /send type=human_support_event
  WS->>WS: grava marco (event_id único, order_key do socket)
  WS-->>SV: human_support_event
  SV-->>RE: humanSupport.active=true + marco depois do anúncio

  SV->>WS: message (message.id)
  WS->>CO: POST /receive (message.id)
  CO-->>WS: 200 (external_id = message.id)
  WS->>WS: conversa em atendimento, grava com author=contact, status=sent
  WS-->>SV: message_saved (order_key, status=sent)
  CO->>MR: mensagem recebida (fila do mailroom)
  MR->>CE: Forward aos tickets abertos (external_id)
  CE-->>MR: 2xx
  MR->>CO: ação message_status delivered
  CO->>WS: POST /send type=message_status
  WS->>WS: status só avança
  WS-->>SV: message_status delivered

  LD->>CE: atendente aceita a sala da fila
  Note over CE,SV: Nenhum evento atravessa a fronteira e nenhum marco aparece (FR-007)

  LD->>CE: atendente abre a sala
  CE->>CE: confirmação de leitura ativada, marca as mensagens elegíveis como lidas (AD-009)
  CE->>MR: callback msg.read (external_ids)
  MR->>CO: ação message_status read
  CO->>WS: POST /send type=message_status
  WS->>WS: grava read (status só avança)
  WS-->>SV: message_status read
  opt atendente com a sala aberta na tela recebe mensagem nova
    CE->>CE: marca a mensagem nova como lida
    CE->>MR: callback msg.read (external_id da mensagem nova)
    Note over MR,SV: Mesmo caminho até o widget (FR-019)
  end
  Note over MR,WS: delivered e read podem chegar fora de ordem pela fila, e o status só avança

  LD->>CE: atendente digita
  loop a cada 5 s no máximo enquanto digita
    CE->>MR: callback typing.start (user)
    MR->>CO: ação typing_indicator + author
    CO->>WS: POST /send typing_start from=human_agent
    WS-->>SV: typing_start (não grava)
  end
  CE->>MR: callback msg.create (user.first_name)
  MR->>CO: resposta com metadata.author
  CO->>WS: POST /send message.author
  WS->>WS: grava com author
  WS-->>SV: message (author) e o indicador some

  CE->>MR: callback room.update (sala fechada)
  MR->>MR: tickets.Close
  MR->>CO: ação human_support_event ended (occurred_at = closed_on)
  CO->>WS: POST /send type=human_support_event
  WS->>WS: grava marco (order_key do socket)
  WS-->>SV: human_support_event ended
  SV-->>RE: humanSupport.active=false + marco de fim
  Note over WS,RE: Uma mensagem do shopper gravada antes da chegada do marco fica antes dele, ao vivo e ao recarregar (FR-024)
```

Caminhos de falha (FR-035, FR-045):

```mermaid
sequenceDiagram
  participant CE as chats-engine
  participant MR as mailroom
  participant CO as courier
  participant WS as weni-webchat-socket
  participant SV as webchat-service

  alt Shopper offline quando o atendimento termina
    MR->>CO: ação human_support_event ended
    CO->>WS: POST /send
    WS->>WS: grava marco (cliente offline não é erro)
    WS-->>CO: 202
    Note over SV: Ao reconectar: o histórico traz o marco de fim com o horário real<br/>e a dedução pelo histórico já tira a tag
  else Repasse ao Live Desk falha
    MR->>CE: Forward
    CE-->>MR: erro
    Note over MR: Sem message_status delivered, a mensagem fica Enviada
  else Confirmação de leitura desativada no projeto
    Note over CE: Atendente abre a sala, mas nenhum msg.read é emitido (AD-009)
    Note over SV: As mensagens ficam Entregue, sem aviso para o shopper (FR-048, FR-051)
  else Live Desk não envia msg.read ou typing.start
    Note over SV: Último status confirmado, sem indicador e sem erro novo para o shopper
  else courier responde erro ao socket no envio do shopper
    WS-->>SV: error (como hoje)
    Note over SV: Ícone vermelho de falha, sem status (FR-023)
  else Flows lento ou indisponível na confirmação do estado
    SV->>WS: get_human_support_state
    Note over WS: contact_has_open_ticket estoura 2 s ou falha
    WS-->>SV: human_support_state sem active
    Note over SV: Mantém o estado deduzido pelo histórico, sem erro para o shopper
  end
```

## Decisions

Todas as decisões atravessam fronteiras entre repositórios. As `binding` valem para todas as Engineering Specs do *Impact Map*.

### AD-001 — Um único caminho pelo pipeline de mensagens existente `binding`

- **Context**: os eventos novos (marcos, status, digitação, autor) precisam chegar ao widget na ordem em que aconteceram em relação às mensagens (FR-024, FR-037) e ficar no histórico (BD-007). Hoje as respostas do atendente já seguem `chats-engine` → `mailroom` → `courier` → `weni-webchat-socket` → widget.
- **Decision**: todo evento novo segue o mesmo caminho das respostas do atendente. O `chats-engine` só fala com o `mailroom` (callback de sala); o `mailroom` só fala com o `courier` (fila Redis); o `courier` só fala com o socket (`POST /send`). Eventos que não são mensagem viajam como **ações** do `courier`: identificadas por `metadata.action_type`, nunca gravadas em `msgs_msg` e sem status de envio, como o `typing_indicator` já é hoje.
- **Alternatives considered**:
  - `chats-engine` *chamando um endpoint novo do socket* — rejeitado: não garante ordem em relação às mensagens que passam pelo `mailroom` e pelo `courier`, cria integração direta entre Engage e Experience e exigiria que o `chats-engine` soubesse o canal e a URN do widget.
  - *Socket consultando o Flows periodicamente* — rejeitado: sem horário real do evento e com latência acima do NFR-001.
- **Consequences**: um único modelo de entrega e de retry por fronteira; os marcos e status herdam a ordenação e a idempotência do caminho de mensagens. O `courier` passa a ter três tipos de ação, e o `mailroom` precisa enfileirar ações também a partir de tickets, o que hoje só existe para o broadcast do agente de IA.
- **Constitution constraints honored**: `courier` IV (metadados aditivos) e XVI (mudança contida ao handler WWC e ao despacho de ações); `mailroom` VI (payload de fila versionado); `chats-engine` IV (callback aditivo).
- **Decided by**: Paulo Bernardo, 2026-11-23.

### AD-002 — Início e fim do atendimento têm origem no `mailroom` `binding`

- **Context**: FR-001 a FR-008, FR-035 e FR-046. O `mailroom` abre o ticket e cria a sala (`services/tickets/wenichats/service.go` `Open`) e fecha o ticket ao receber `room.update` (`web.go`), ou quando o fechamento vem do próprio Flows. Aceitação e transferências entre atendentes ou filas não passam pelo `mailroom` e não geram marco (FR-007).
- **Decision**:
  1. O `mailroom` enfileira `human_support_event` `started` quando um ticket `wenichats` é aberto e `ended` quando ele passa de aberto para fechado, por qualquer caminho. Só tickets de contatos em canal WWC (AD-006).
  2. `occurred_at` é o `opened_on` ou `closed_on` do ticket (RFC 3339, UTC, milissegundos). `event_id` é determinístico por (ticket, evento), por exemplo UUIDv5, para que retentativas e duplicidades virem um único marco.
  3. O socket grava o marco no histórico do MongoDB como item `message.type = human_support_event` e ignora um `event_id` repetido.
  4. **Ordem definida pelo servidor (`order_key`)**: a posição de todo item da conversa (mensagens de qualquer autor e marcos) segue uma chave que o socket define no momento em que grava o item: `order_key`, inteiro em milissegundos, no relógio do socket. O socket grava a chave no histórico e a envia no frame ao vivo correspondente (`message`, `human_support_event` e, para a mensagem do shopper, `message_saved`, enviado sempre que o socket a grava, em qualquer modo). O `webchat-service` ordena só por essa chave, nunca pelo relógio do navegador. Como a mesma chave é usada ao vivo e no histórico, a posição ao vivo e a posição depois de recarregar são iguais (FR-034), o marco de início fica depois do anúncio do agente de IA (FR-005) e uma mensagem do shopper enviada no momento do encerramento fica do mesmo lado do marco de fim nos dois casos (FR-024). Regras:
     - Empate de `order_key`: desfeito pelo `_id` do documento, no socket e no histórico.
     - Mensagem do shopper ainda sem `sent` (pendente ou com falha): fica no fim da lista, na ordem local, como hoje.
     - Itens de antes do lançamento não têm `order_key`. Nos itens novos, o `timestamp` do documento passa a ser `floor(order_key / 1000)`, para que a ordenação e o filtro `before` atuais continuem misturando itens antigos e novos corretamente. Na falta de `order_key`, o widget usa `timestamp` convertido para milissegundos.
     - A ordem não define o horário exibido: a bolha mostra `message.timestamp` e o marco mostra `occurred_at`.
  5. Na conexão e na reconexão, o estado atual chega em dois passos, sem chamada externa no `register`:
     - **Dedução pelo histórico**: o `webchat-service` deduz o estado pelo último marco do histórico que chega no `ready_for_message` (um `started` sem `ended` depois dele significa atendimento aberto). A tag aparece sem esperar nenhum serviço.
     - **Confirmação pelo Flows**: em seguida, o widget envia `get_human_support_state`. O socket consulta o `contact_has_open_ticket` do Flows com timeout de 2 s, sem bloquear os outros frames da conexão, e responde `human_support_state` com `active`. Se o Flows falhar ou estourar o prazo, a resposta vem sem `active` e o widget mantém a dedução (FR-045). A confirmação cobre os casos que o histórico não resolve: tickets abertos antes do lançamento, sem marco retroativo (FR-046), e um fim que não chegou ao socket. A mesma confirmação atualiza o estado da conversa no socket, que decide quais mensagens do shopper recebem status (AD-003, item 7).
- **Alternatives considered**:
  - *Marco gravado pelo widget a partir do estado do ticket* — rejeitado: o horário seria o de quando o widget soube, não o do evento (FR-035), e o histórico dependeria do navegador.
  - *Usar o UUID do ticket como* `event_id` — rejeitado: um ticket gera dois eventos, e o UUID do ticket é identificador interno que não precisa chegar ao navegador.
  - *Consultar o Flows dentro do* `register` *e mandar o estado no* `ready_for_message` — rejeitado: põe uma chamada HTTP síncrona nova no caminho de toda conexão, e o cliente do Flows no socket não tem timeout; um Flows lento atrasaria o `ready_for_message` e travaria os frames do shopper.
  - *O socket mandar o estado por conta própria depois do* `ready_for_message` — rejeitado: exigiria um trabalho em segundo plano por conexão no socket; com o pedido vindo do widget, só widgets novos em canais liberados geram consultas, no mesmo padrão do `verify_contact_timeout`.
  - *Só o histórico, sem Flows* — rejeitado: tickets abertos antes do lançamento ficariam sem tag (FR-046), e um fim perdido deixaria a tag presa.
  - *Ordenar pelo horário de chegada em segundos, como o histórico faz hoje* — rejeitado: o histórico ordena só por `timestamp` em segundos, sem desempate; as mensagens do atendente e do agente de IA são gravadas com o horário do `courier`, e as do shopper com o do socket; e o `webchat-service` posiciona as mensagens ao vivo pelo relógio do navegador (`Date.now()`). A posição ao vivo e a de depois de recarregar poderiam divergir.
  - *Sequência estrita por conversa (contador no Redis)* — rejeitado: acrescenta uma ida ao Redis e um ponto de falha a cada gravação. O FR-024 e o FR-034 exigem a mesma posição ao vivo e no histórico, não a ordem "verdadeira" entre eventos separados por milissegundos, e isso o `order_key` em milissegundos já garante por ser a mesma chave nos dois caminhos.
  - *Ordenar o marco pelo* `occurred_at` — rejeitado: o ticket é gravado antes de a mensagem de anúncio do agente de IA sair pela fila, e o `courier` marca as mensagens com o horário de envio. Ordenado pelo horário do evento, o marco de início ficaria antes do anúncio ao recarregar, e o de fim poderia trocar de lado com uma mensagem do shopper enviada no momento do encerramento.
- **Consequences**: marcos corretos mesmo com o shopper offline. O `contact_has_open_ticket` considera qualquer ticketer (risco registrado).
- **Constitution constraints honored**: `mailroom` VII (falha ao enfileirar o marco não impede o fechamento do ticket) e VIII (idempotência por `event_id`); `weni-webchat-socket` II (validação na fronteira) e VII (estado durável no MongoDB, não em memória).
- **Decided by**: Paulo Bernardo, 2026-11-23.

### AD-003 — Status da mensagem do shopper com ID gerado no widget `binding`

- **Context**: FR-017 a FR-024, BD-002. Hoje a mensagem do shopper não tem ID de ponta a ponta, o socket não confirma texto, o `mailroom` ignora o resultado do `Forward` e o `room_mark_read` só zera o contador da sala.
- **Decision**:
  1. O `webchat-service` gera `message.id` (`^[A-Za-z0-9_-]{1,64}$`, único na conversa) para toda mensagem do shopper. O socket repassa ao `courier` no `receive`, o `courier` grava como `external_id`, e o `mailroom` já repassa esse `external_id` ao `chats-engine` no `Forward`.
  2. O `message.id` é **opcional em todas as fronteiras** e nunca é condição para a mensagem chegar. Clientes que não o enviam (versões anteriores do `webchat-service`, widgets legados e integrações próprias com o socket) continuam funcionando como hoje: a mensagem é repassada, gravada e chega ao Live Desk, só que sem nenhum status. O socket não emite `sent` sem ID, o `mailroom` só emite `delivered` para mensagens com `external_id`, e o `msg.read` ignora mensagens sem `external_id`. ID inválido é tratado como ausente.
  3. **Enviada**: depois que o `courier` responde 2xx, o socket grava a mensagem e emite `message_saved` com o `order_key` (em qualquer modo, para posicionar a mensagem). O frame só inclui `status: sent` quando a mensagem foi gravada durante o atendimento humano (item 7). `delivered` e `read` continuam no `message_status`.
  4. **Entregue**: o `mailroom` enfileira `message_status` `delivered` quando o `Forward` ao Live Desk dá certo, com a sala na fila ou atribuída.
  5. **Lida**: o `chats-engine` marca as mensagens do contato como lidas e envia `msg.read` com os `external_id`, ao abrir a sala e, com a sala aberta na tela, a cada mensagem nova do contato. O `mailroom` repassa como `message_status` `read`. Lotes de até 200 IDs. O `msg.read` só existe com a confirmação de leitura ativada e só lista mensagens elegíveis (AD-009); desativada, as mensagens ficam Entregue (FR-048).
  6. O status só avança (`sent` < `delivered` < `read`). O socket grava no histórico só transições para frente; o widget aplica a mesma regra. Nenhum evento leva horário de leitura (BD-003).
  7. **Quem decide se a mensagem é "do atendimento humano" é o socket, no momento em que a grava** (FR-017, FR-022, FR-024, FR-046). A mensagem do shopper só recebe `status` e o frame `sent` se, naquele momento, a conversa (contato e canal) estiver em atendimento humano para o socket. A presença de `status` é a marcação: o widget mostra o ícone se e somente se a mensagem tem `status`, ao vivo ou no histórico, sem calcular posição em relação aos marcos. Regras:
     - **Estado da conversa no socket**: vem do último marco gravado para a conversa (`started` sem `ended` depois dele = em atendimento), que é durável no MongoDB, e pode ficar em cache no Redis, atualizado a cada marco gravado.
     - **Confirmação do Flows**: quando o `get_human_support_state` confirma um atendimento aberto sem marco de início gravado (ticket aberto antes do lançamento, FR-046), o socket passa a considerar a conversa em atendimento até gravar um `ended`. A consulta acontece na conexão, antes de qualquer mensagem do shopper.
     - **Consistência com os marcos**: como marco e mensagem recebem o `order_key` na gravação (AD-002, item 4), uma mensagem gravada antes do marco de fim tem `status` e fica antes dele, e uma gravada depois não tem `status` e fica depois. Isso vale ao vivo, depois de recarregar e em qualquer página do histórico.
     - **Autocorreção**: um `delivered` ou `read` que chega para uma mensagem sem `status` prova que ela foi repassada ao Live Desk, já que o `mailroom` só repassa com ticket aberto. O socket grava o status mesmo assim, e um marco perdido não apaga os ícones.
     - **Estados locais**: `pending` e `error` continuam locais ao widget (FR-023). Com `humanSupport.active` verdadeiro, o widget mostra o relógio (Enviando) até o `message_saved`; no modo IA, o relógio some no envio local, como hoje (FR-022).
- **Alternatives considered**:
  - *Lida como marca de tempo da sala* — rejeitado: depende de relógios de serviços diferentes e deixa ambíguo o status gravado de cada mensagem.
  - *Entregue emitido pelo* `chats-engine` — rejeitado: o `mailroom` já sabe do resultado do `Forward` e não depende de uma mudança no Engage para o Entregue.
  - *O widget decidir pela posição da mensagem em relação aos marcos* — rejeitado: a primeira página do histórico (20 itens) pode trazer um `ended` sem o `started`, uma página sem marcos é ambígua, e tickets abertos antes do lançamento não têm marco de início (FR-046). A regra ficaria dividida entre `webchat-service` e `webchat-react` e dependeria do estado atual vindo do Flows.
  - *Usar status ≥ `delivered` como sinal de atendimento* — rejeitado: uma mensagem que ficou em Enviada por falha no repasse perderia o ícone, contra o FR-045, e o ✓ de Enviada só apareceria depois do Entregue, atrasando o FR-018.
- **Consequences**: a entrega de uma mensagem do shopper passa a gerar até três eventos (sent, delivered, read em lote). O ID depende só do widget e é reaproveitado por serviços que já transportam `external_id`.
- **Constitution constraints honored**: `courier` IX e X (ID inválido é ignorado, a mensagem nunca é perdida por causa dele); `mailroom` VII (falha ao enfileirar o status não afeta o `Forward`); `chats-engine` XVII (só o atendente da sala gera `msg.read`, como no `room_mark_read`); `webchat-service` XV (status monotônico no estado).
- **Decided by**: Paulo Bernardo, 2026-11-23.

### AD-004 — Digitação do atendente por heartbeat `binding`

- **Context**: FR-031 a FR-033, NFR-001 e NFR-002. A digitação não existe no Live Desk; o `courier` sempre envia `from: "ai-assistant"`.
- **Decision**: o `chats-engine` envia `typing.start` pelo callback da sala enquanto o atendente digita, no máximo 1 a cada 5 segundos por sala e atendente, sem evento de parada. O `mailroom` repassa como ação `typing_indicator` com `author`. O `courier` envia `typing_start` com `from: "human_agent"` e `author`. O widget mostra "[nome] está digitando" e esconde 10 segundos depois do último heartbeat ou quando chega uma mensagem desse autor. Durante o atendimento humano, o widget não mostra os indicadores de "pensando" do agente de IA. A digitação nunca é gravada.
- **Alternatives considered**:
  - `chats-engine` *enviando direto ao socket* — rejeitado pelos mesmos motivos do AD-001.
  - *Eventos de início e fim de digitação* — rejeitado: um fim perdido deixaria o indicador preso; o heartbeat com expiração é seguro por construção.
- **Consequences**: o tráfego de digitação fica limitado a 1 evento a cada 5 s por atendente digitando. Widgets antigos já tratam qualquer `from` diferente de `ai-assistant` como digitação sem nome.
- **Constitution constraints honored**: `chats-engine` XII (limite de taxa declarado); `courier` X (ação não crítica, falha só registrada); `webchat-service` XV (expiração no estado, sem indicador preso).
- **Decided by**: Paulo Bernardo, 2026-11-23.

### AD-005 — Identidade do atendente: primeiro nome e ID opaco calculados no `mailroom` `binding`

- **Context**: FR-014, FR-025 a FR-030, BD-003 e a decisão do PM de manter o nome depois da exclusão dos dados do atendente. O `msg.create` traz `user.first_name`, `last_name` e `email`; o `mailroom` hoje descarta o campo.
- **Decision**:
  1. O `mailroom` monta `author = {type: "human_agent", name, id}`, em que `name` é só o primeiro nome, omitido quando vazio (FR-027), e `id` é `ha_` + 32 caracteres hexadecimais de HMAC-SHA256(segredo do `mailroom`, `<project_uuid>:<e-mail em minúsculas>`).
  2. `author` é gravado em `msgs_msg.metadata` da resposta (retrato no envio, FR-028) e no MongoDB do socket. Sobrenome e e-mail nunca saem do `mailroom`.
  3. Mensagens do Live Desk sem atendente (`msg.create` com `user` nulo, como mensagens de sistema) levam `author = {type: "human_agent"}`, sem `name` e sem `id`. Elas aparecem como parte do atendimento humano, sem nome, e nunca como do agente de IA.
  4. Mensagens do agente de IA não levam nome (FR-030). Com o recurso ligado no canal, o socket grava `author` `ai_agent` nas mensagens de saída sem `author` e `contact` nas do shopper. Os marcos não têm autor.
  5. O agrupamento por autor e minuto (FR-014) usa `author.type` e, para atendentes, `author.id`. Duas atendentes chamadas Julia são autores diferentes. Mensagens de sistema do Live Desk (sem `id`) formam um autor próprio.
- **Alternatives considered**:
  - *Só o primeiro nome* — rejeitado: duas pessoas com o mesmo primeiro nome seriam agrupadas como uma.
  - *ID opaco gerado pelo* `chats-engine` — rejeitado: exigiria mudar o `msg.create` sem necessidade, já que o `mailroom` recebe o e-mail e pode derivar um ID que não é reversível.
- **Consequences**: trocar o segredo muda o ID dos atendentes daí em diante; o histórico gravado não muda. O e-mail não chega ao Flows nem ao navegador.
- **Constitution constraints honored**: `mailroom` II (segredo em variável de ambiente, fora de logs) e III (valida `user` no callback); `weni-webchat-socket` II (valida `author` na fronteira).
- **Decided by**: Paulo Bernardo, 2026-11-23.

### AD-006 — Escopo: Live Desk em canais de Shopping Assistant e todos os fechamentos `binding`

- **Context**: BD-001, FR-043 e FR-044 (só o Shopping Assistant muda, em todos os canais), e FR-003 e FR-006 (o fim vale para qualquer encerramento, inclusive na fila).
- **Decision**:
  1. O `mailroom` só emite os eventos novos e `author` para tickets do ticketer `wenichats` de contatos com URN em canal WWC, endereçados a esse canal e a essa URN.
  2. No `courier`, só o handler WWC envia `human_support_event` e `message_status` e usa `author`. Os demais handlers ignoram as chaves novas; o WhatsApp continua como hoje.
  3. O `chats-engine` envia `room.update` em todo caminho que fecha uma sala, inclusive a API externa, que hoje fecha sem callback.
- **Alternatives considered**:
  - *Emitir marcos para qualquer ticketer* — rejeitado: leitura, digitação e nome só existem no Live Desk, e o BD-006 exige todos os elementos juntos.
- **Consequences**: tickets de outros ticketers no Shopping Assistant continuam sem marcos. Um fechamento sem `room.update` deixaria a tag ligada até a próxima conexão, quando o `get_human_support_state` corrige o estado.
- **Constitution constraints honored**: `courier` XVI (mudança contida ao WWC); `chats-engine` IV (callback existente, sem mudança de forma).
- **Decided by**: Paulo Bernardo, 2026-11-23.

### AD-007 — Liberação por uma lista de canais no socket `binding`

- **Context**: *Rollout and compatibility* (primeiro projetos de teste da VTEX, depois todos de uma vez), BD-005 (nenhuma configuração obrigatória para o merchant; a única configuração é a confirmação de leitura, BD-009) e BD-006 (todos os elementos juntos). A lista de canais é um controle operacional da liberação, não uma configuração do merchant.
- **Decision**: um único controle no `weni-webchat-socket`: lista de canais permitidos em variável de ambiente, com `*` na liberação geral. Os serviços anteriores emitem sempre, dentro do escopo do AD-006. Para canais fora da lista, o socket descarta `human_support_event` e `message_status`, remove `author`, não grava nada novo e responde 202, para que ninguém repita a chamada por causa do controle.
- **Alternatives considered**:
  - *Duas listas (*`mailroom` *e socket)* — rejeitado: duas listas para manter sincronizadas.
  - *GrowthBook* — rejeitado: só o `chats-engine` usa hoje; exigiria o SDK no socket e no widget.
- **Consequences**: o socket é o ponto único de reversão imediata. O tráfego novo de `mailroom` e `courier` existe desde o deploy deles, inclusive para canais ainda desligados (risco de volume registrado).
- **Constitution constraints honored**: `weni-webchat-socket` VII (configuração sem estado em memória além da lista carregada) e XII (lançamento alinhado entre repositórios).
- **Decided by**: Paulo Bernardo, 2026-11-23.

### AD-008 — Capacidade declarada pelo widget e marcador de lançamento `guidance`

- **Context**: o bundle do widget pode ficar em cache com uma versão antiga depois da liberação, e o FR-010 exige que mensagens de antes do lançamento continuem sem horário, nome ou status.
- **Decision**:
  1. A gravação segue o canal: com o canal liberado, o socket grava autor, status e marcos mesmo sem cliente conectado. A entrega segue a conexão: os frames e campos novos só vão para uma conexão cujo widget declarou `register.data.features.humanSupportStatus = true`. Para widgets sem a capacidade, o socket remove os campos novos e deixa os marcos fora do `history`.
  2. A capacidade não é configuração. As versões do `webchat-service` que implementam a feature enviam `humanSupportStatus: true` fixo, sem opção na configuração do widget (BD-005, BD-006); versões anteriores não enviam a chave, o que o socket lê como falso. Quem liga o recurso é só a lista de canais (AD-007). O mecanismo reaproveita o padrão do modo de voz: mesmo mapa `features` do `register`, em `camelCase` como o `voiceMode`, lido pelo `isFeatureEnabled` do socket.
  3. Com o recurso ligado para a conexão, o socket responde `data.human_support_enabled: true` no `ready_for_message`, como já faz com `data.voice_enabled`, e omite a chave caso contrário. O `webchat-service` expõe isso como `state.features.humanSupportStatus`.
  4. Com o canal liberado, toda mensagem gravada tem `author`. Uma mensagem sem `author` é de antes do lançamento naquele canal, e o widget a mostra como hoje.
- **Alternatives considered**:
  - *Marcador por data de corte global* — rejeitado: o lançamento é por canal (AD-007).
- **Consequences**: widgets antigos nunca recebem tipos que não sabem renderizar. Como a gravação segue o canal, as mensagens de um widget antigo num canal liberado são gravadas com `author` e horário, mas sem status, porque o widget antigo não envia `message.id` (AD-003, item 2). Se o shopper depois reabrir a conversa com um widget novo, essas mensagens aparecem com horário e, as enviadas durante o atendimento, sem ✓ (risco registrado).
- **Constitution constraints honored**: `weni-webchat-socket` XII; `webchat-service` IV (MINOR retrocompatível).
- **Decided by**: proposta deste documento em 2026-11-23, a confirmar pela referência técnica para virar `binding`.

### AD-009 — Confirmação de leitura aplicada só no `chats-engine` `binding`

- **Context**: emenda de 2026-11-24 da Product Spec: BD-009, FR-047 a FR-053, NFR-005 e SC-002, com ajustes em FR-019, FR-020, BD-002 e BD-006. A configuração é do Live Desk, por projeto, ativada por padrão para todos os projetos no lançamento, e só Moderador e Suporte a veem e alteram. Desativada, as mensagens do shopper ficam em Entregue. A mudança vale na hora (P95 ≤ 2 s): o que já era Lida continua Lida, e mensagens recebidas com a configuração desativada continuam Entregue mesmo depois da reativação (FR-050). O shopper não pode ver o estado da configuração (FR-051). O `msg.read` do callback de sala (AD-003, item 5) é o único caminho do Lida, e nasce no `chats-engine`.
- **Decision**:
  1. O `chats-engine` é o dono da configuração: guarda o valor por projeto (ativado quando nunca foi definido, o que cobre o lançamento e os atendimentos já abertos, FR-047), aplica a permissão (Moderador e Suporte; os demais papéis não veem, FR-052) e decide o efeito.
  2. **Regra de emissão do `msg.read`**: um `external_id` só entra no `msg.read` se as duas condições forem verdadeiras:
     - a configuração está ativada no momento da leitura (abertura da sala ou mensagem nova com a sala aberta);
     - a mensagem foi recebida na sala com a configuração ativada. O `chats-engine` registra essa elegibilidade quando a mensagem chega, então uma mensagem recebida com a configuração desativada nunca entra num `msg.read`, nem depois da reativação (FR-050).
  3. Mensagens já Lida não mudam ao desativar, porque o status só avança no socket e no widget (AD-003, item 6). Desativada, nenhum `msg.read` é emitido; o atendimento segue igual, e só o Lida deixa de existir (FR-051).
  4. A configuração e o seu estado não saem do `chats-engine`: nenhum contrato do *Impact Map* muda de forma, e `mailroom`, `courier`, socket e widget continuam iguais. O efeito para o shopper é só a ausência do `read`.
  5. NFR-005: como a regra é avaliada a cada leitura, a mudança vale para todas as conversas abertas do projeto assim que o valor salvo é lido. Qualquer cache do valor no `chats-engine` tem validade de no máximo 1 s, e o salvamento segue a regra do último valor gravado entre dois Moderadores (FR-052).
- **Alternatives considered**:
  - *Propagar o estado da configuração até o socket e descartar o `read` lá* — rejeitado: leva o estado para o caminho do navegador (risco para o FR-051), exige propagar a mudança para todas as conversas abertas para cumprir o NFR-005 e faz mais repositórios mudarem.
  - *O `mailroom` consultar a configuração antes de repassar cada `msg.read`* — rejeitado: cria uma chamada síncrona entre Engine e Engage por evento, e a regra de reativação (FR-050) continuaria exigindo o registro de elegibilidade por mensagem no `chats-engine`.
  - *Decidir só pelo estado da configuração no momento da leitura* — rejeitado: uma mensagem recebida com a configuração desativada viraria Lida se a sala fosse aberta depois da reativação, contra o FR-050.
- **Consequences**: a emenda fica contida no Engage. O `chats-engine` passa a guardar a elegibilidade de leitura por mensagem do contato e a configuração por projeto; o front-end do Live Desk ganha a tela da configuração. O SC-002 é medido no `chats-engine`, registrando em log o estado da configuração a cada leitura e se o `msg.read` foi emitido, sem conteúdo nem dado pessoal.
- **Constitution constraints honored**: `chats-engine` XVII (autorização explícita no servidor para ver e alterar a configuração) e IV (callback sem mudança de forma); `mailroom`, `courier` e `weni-webchat-socket` não mudam por causa desta decisão.
- **Decided by**: Paulo Bernardo, 2026-11-24.

## Contracts

| Contract | Kind | Producer | Consumers | File | Version | Backward compatible |
|----------|------|----------|-----------|------|---------|---------------------|
| Definições compartilhadas (autor, ID da mensagem, status, evento de atendimento) | JSON Schema compartilhado | dono do documento (referência técnica) | todos os repositórios do *Impact Map* | [contracts/human-support-shared.schema.json](contracts/human-support-shared.schema.json) | 1.0.0 | yes — novo |
| Callback de sala `chats-engine` → `mailroom` | event (HTTP callback) | `chats-engine` | `mailroom` | [contracts/events/chats-room-callback.schema.json](contracts/events/chats-room-callback.schema.json) | 1.0.0 — delta sobre `msg.create` e `room.update` atuais | yes — tipos novos `typing.start` e `msg.read`; o `mailroom` sobe antes, porque hoje responde 400 a tipos desconhecidos |
| Metadados da mensagem na fila `mailroom` → `courier` | event / queue | `mailroom` | `courier` | [contracts/events/courier-msg-metadata.schema.json](contracts/events/courier-msg-metadata.schema.json) | 1.0.0 — delta sobre `metadata` (inclui `action_type` existente) | yes — chaves opcionais; `courier` sobe antes |
| `POST /send` (`courier` → socket) | HTTP | `weni-webchat-socket` | `courier` | [contracts/openapi.weni-webchat-socket.yaml](contracts/openapi.weni-webchat-socket.yaml) | 1.0.0 — delta sobre `IncomingPayload` | yes — campos e tipos aditivos; socket sobe antes |
| `POST /c/wwc/{channel_uuid}/receive` (socket → `courier`) | HTTP | `courier` | `weni-webchat-socket` | [contracts/openapi.courier.yaml](contracts/openapi.courier.yaml) | 1.0.0 — delta sobre `miPayload` | yes — `message.id` opcional, ignorado por versões antigas |
| Frames WebSocket e histórico | WebSocket message | `weni-webchat-socket` (frames do servidor) e `webchat-service` (frames do cliente) | `webchat-service` e `weni-webchat-socket` | [contracts/messages/socket-frames.schema.json](contracts/messages/socket-frames.schema.json) | 1.0.0 — delta sobre `register`, `message`, `ready_for_message`, `typing_start` e `history`; frames novos `get_human_support_state`, `human_support_state`, `message_saved`, `message_status` e `human_support_event` | yes — entregue só a widgets com a capacidade (AD-008) |
| API pública `@weni/webchat-service` (`Message`, estado, eventos) | API pública da biblioteca | `webchat-service` | `webchat-react`, integradores | [contracts/messages/webchat-service-message.schema.json](contracts/messages/webchat-service-message.schema.json) | 1.0.0 — delta sobre 1.21.0; release MINOR | yes — campos opcionais em `camelCase` |

O `Forward` do `mailroom` ao `chats-engine` (`CreateMessage` com `external_id`) e o `contact_has_open_ticket` do Flows não mudam e não têm arquivo.

### Cross-Cutting Conventions

- **Error model**:
  - `mailroom` (callback): `200 {"status":"handled"}`; `400` para corpo inválido ou tipo desconhecido; `404` para ticket desconhecido; `500` para falha interna, como hoje.
  - `weni-webchat-socket` (`POST /send`): `202` inclusive quando o controle de liberação descarta o evento ou o cliente está offline; `400` para corpo inválido nos tipos novos; `author` inválido em `message` ou `typing_start` é descartado e o resto é entregue; `500` para falha de histórico ou roteamento. No WebSocket, falha ou timeout do Flows no `get_human_support_state` vira `human_support_state` sem `active`, nunca um frame `error`.
  - `courier` (`receive`): `message.id` inválido é ignorado e a mensagem é aceita; demais erros como hoje.
  - Widget: nenhum evento novo gera mensagem de erro para o shopper (FR-045). Frames inválidos são descartados com aviso estruturado, sem conteúdo nem dado pessoal.
- **Authentication and authorization**:
  - `chats-engine` → `mailroom`: a URL de retorno é por ticket e criada pelo `mailroom`, sem mudança. Só o atendente da sala gera `msg.read`, validado no `chats-engine` como no `room_mark_read`.
  - `courier` ↔ socket: rede interna, sem autenticação, como hoje (risco existente, fora do escopo).
  - Socket ↔ widget: sessão registrada; um shopper só recebe frames e histórico da própria conversa. Os eventos são endereçados por URN e canal.
- **Pagination and filtering**: o histórico mantém a paginação atual do `get_history`; mensagens e marcos são ordenados pelo `order_key` do servidor, com desempate pelo `_id` e itens antigos pelo `timestamp` (AD-002, item 4).
- **Idempotency**:
  - Marcos: `event_id` determinístico por (ticket, evento); repetição não cria outro marco.
  - Status: aplicar o mesmo status ou um anterior não muda nada.
  - Digitação: cada heartbeat só renova a expiração.
  - `POST /send`: o `courier` mantém `Idempotency-Key` com o UUID da mensagem e retentativas limitadas.
  - `chats-engine` → `mailroom`: retentativas limitadas em 5xx, 429 e timeout; os eventos novos são idempotentes.
- **Naming and casing**: `snake_case` em todo o caminho de backend (callback, fila, `POST /send`, `receive`, frames e MongoDB); o `webchat-service` normaliza para `camelCase` na própria fronteira (`humanSupportEvent`, `occurredAt`, `typingAuthor`). Valores de enumeração mantêm a forma do produtor (`human_agent`, `delivered`).
- **Correlation ID**: o `message.id` correlaciona a mensagem do shopper do widget ao Live Desk; o `event_id` correlaciona o marco do `mailroom` ao histórico; nas respostas do atendente, o `chats_msg_uuid` dos metadados segue como hoje. Logs registram só esses IDs, canal e projeto: nunca texto, nome ou e-mail.

### Compatibility and Deprecation

Todas as mudanças são aditivas, com versões MINOR e nenhuma remoção. Cada receptor sobe antes do produtor correspondente (*Delivery Sequence*). Widgets antigos não recebem nada novo (AD-008), e o `typing_start` de atendente já é exibido por eles como digitação sem nome. Mensagens de antes do lançamento de cada canal continuam sem horário, nome ou status (FR-010). A janela de compatibilidade dura até a liberação geral (`*` na lista do socket) e o fim da entrega de traduções do Crowdin.

## Data

| Entity | Owner service | Datastore | Readers / writers outside the owner | Consistency |
|--------|---------------|-----------|-------------------------------------|-------------|
| Ticket (período de atendimento humano: aberto/fechado, `opened_on`, `closed_on`) | `mailroom` | Flows DB (`tickets_ticket`) | `weni-webchat-socket` — escreve o marco no histórico — via `human_support_event`; lê o estado atual via `contact_has_open_ticket` | eventual |
| Marco no histórico do widget | `weni-webchat-socket` | MongoDB (`message`) | `webchat-service` — lê — via `history` e `human_support_event` | eventual em relação ao ticket |
| Atendente (nome, e-mail) | `chats-engine` | Postgres do Live Desk (`User`) | `mailroom` — lê no `msg.create` e no `typing.start`; grava só o primeiro nome e o ID opaco | retrato no envio (sem sincronização posterior) |
| Autor da mensagem (`author`) | `mailroom` (respostas do atendente) e `weni-webchat-socket` (contato e agente de IA) | Flows DB (`msgs_msg.metadata`) e MongoDB (`message`) | `courier` — lê da fila e repassa; `webchat-service` — lê | retrato no envio |
| Leitura da mensagem do contato pelo atendente | `chats-engine` | Postgres do Live Desk (mensagens, com a elegibilidade de leitura gravada quando a mensagem chega) | `mailroom` → `courier` → socket — via `msg.read` e `message_status`, só para mensagens elegíveis (AD-009) | eventual |
| Confirmação de leitura (configuração do projeto) | `chats-engine` | Postgres do Live Desk (configuração do projeto) | Front-end do Live Desk — lê e altera, só para Moderador e Suporte, por contrato interno do Engage. Nenhum outro serviço lê o valor | forte dentro do `chats-engine`; efeito em até 2 s (NFR-005) |
| Status da mensagem do shopper exibido no widget | `weni-webchat-socket` | MongoDB (`message`, só mensagens do shopper) | `mailroom` (Entregue, Lida) via `courier`; o socket grava Enviada | eventual, monotônico |
| ID da mensagem do shopper | `webchat-service` (gera) | `msgs_msg.external_id` (Flows), mensagens do Live Desk (`external_id`), MongoDB | todos no caminho, só leitura | imutável |

**Personal data, retention and compliance**:

- O primeiro nome do atendente é dado pessoal. Ele fica em `msgs_msg.metadata` e no MongoDB pelo mesmo tempo que o histórico da conversa, sem TTL novo, e continua lá depois da exclusão dos dados do atendente (decisão do PM na Product Spec).
- O ID opaco é pseudônimo: não é reversível sem o segredo do `mailroom` e nunca é exibido.
- Sobrenome, e-mail e horário da leitura nunca saem do `mailroom` nem do `chats-engine` (BD-003).
- Com a confirmação de leitura desativada, a leitura do atendente não sai do `chats-engine` (FR-048). A configuração é dado do projeto, não pessoal, e nunca sai do `chats-engine`, então o shopper não tem como ver o estado dela (FR-051).
- A digitação não é gravada.
- Os horários das mensagens e dos marcos seguem a retenção do histórico.
- Nenhum compartilhamento novo com terceiros, e nenhum dado pessoal novo em URL ou log.

## Binding Non-Functional Requirements

Linha de base medida em produção em 2026-11-23, em taxas de 5 minutos. Os picos de 1 minuto são maiores e não foram obtidos.

| Sinal de hoje | Janela | Pico | Mediana | Fonte |
|---------------|--------|------|---------|-------|
| `courier` WWC: mensagens enviadas ao socket | 30 dias | 154/min | 28,75/min | Mimir `cr_msg_send_success_count{channel_type="WWC"}` |
| `courier` WWC: mensagens recebidas do shopper | 30 dias | 134,5/min | 24,5/min | Mimir `cr_msg_receive_by_type_count{channel_type="WWC"}` |
| Socket: total de requisições HTTP (todas as rotas) | 30 dias | 8.612/min | 3.016/min | Mimir `istio_requests_total` (job do socket) |
| Socket: conexões simultâneas (proxy por gauge do Envoy) | 30 dias | ≈ 29.900 | ≈ 9.470 | Mimir `envoy_server_total_connections` |
| `mailroom`: callbacks do Live Desk (todos os canais) | 24 h | 10.460/h (≈ 174/min) | 1.491/h | Loki, logs de acesso |
| `chats-engine`: salas criadas (todos os canais) | 24 h | 1.209/h (≈ 20/min) | 123/h | Loki, logs de acesso |
| `chats-engine`: mensagens criadas pela API externa | 24 h | 7.446/h (≈ 124/min) | 1.446/h | Loki, logs de acesso |

Os picos por fluxo abaixo são limites superiores derivados dessa base. Salas e mensagens do Live Desk incluem todos os canais, não só o Shopping Assistant. Somando os limites, as ações novas ficam em até ≈ 700/min na fila do `courier` e no `POST /send`: cerca de 4,5 vezes o pico atual de envios WWC e cerca de 8% do tráfego HTTP total do socket.

| Flow | Peak (with window) | Latency target | Error budget | Derived from |
|------|--------------------|----------------|--------------|--------------|
| Marco de início e tag | 1 evento por ticket `wenichats` aberto em canal WWC; limite superior ≈ 20/min (salas criadas em todos os canais, pico de 1 h em 24 h) | P95 ≤ 2 s entre `opened_on` e o frame no widget (`mailroom` → fila ≤ 0,5 s; fila → `courier` → socket ≤ 1 s; socket → widget ≤ 0,5 s) | 0 marcos perdidos: com cliente offline o marco é gravado e chega pelo histórico | NFR-001, FR-035 |
| Marco de fim e saída da tag | 1 evento por ticket fechado; limite superior ≈ 20/min, como o início | P95 ≤ 2 s entre `closed_on` e o frame no widget, incluindo o callback `room.update` | 0 marcos perdidos, como acima | NFR-001, FR-006 |
| Lida | 1 evento `msg.read` por abertura de sala ou por mensagem do contato com a sala aberta; até 200 IDs por evento; limite superior ≈ 135/min (mensagens WWC recebidas, pico de 5 min em 30 dias) | P95 ≤ 2 s entre a abertura da sala e o frame no widget | Nunca Lida sem `msg.read` (BD-002) nem com a confirmação de leitura desativada (BD-009); status nunca regride | NFR-001, FR-019, FR-020, FR-048 |
| Mudança da confirmação de leitura | Rara: alteração manual de Moderador ou Suporte | Efeito em todas as conversas abertas do projeto em P95 ≤ 2 s depois do salvamento (cache do valor no `chats-engine` ≤ 1 s) | Nenhum `msg.read` emitido depois do efeito da desativação; nenhuma mensagem recebida com a configuração desativada vira Lida | NFR-005, FR-050 |
| Digitação | ≤ 1 evento a cada 5 s por atendente digitando; estimativa ≈ 370/min (≈ 124 mensagens de atendente por minuto em todos os canais × até 3 heartbeats por mensagem) | Aparece em P95 ≤ 2 s; some ≤ 10 s depois do último heartbeat | Perda de heartbeat só esconde o indicador; nunca fica preso | NFR-001, NFR-002 |
| Confirmação do estado na conexão (`get_human_support_state` → Flows) | 1 chamada ao `contact_has_open_ticket` por conexão de widget novo em canal liberado, inclusive reconexões e "Usar aqui"; taxa de novas conexões por minuto não medida (só há ≈ 29.900 conexões simultâneas no pico) | Timeout de 2 s na chamada ao Flows; a dedução pelo histórico já mostra o estado antes da resposta | Falha ou timeout não bloqueia a conexão nem as mensagens e não gera erro para o shopper (FR-045) | FR-035, FR-045, FR-046 |
| Enviada e Entregue | 1 evento cada por mensagem do shopper durante o atendimento; limite superior ≈ 135/min cada (mensagens WWC recebidas) | P95 ≤ 2 s (não vinculante na Product Spec; alvo de projeto) | Falha não gera erro ao shopper; a mensagem fica no último status | FR-018, FR-045 |

## Delivery Sequence and Parallelism

- **In parallel against the contract mocks**: os seis repositórios podem começar no primeiro dia com os `examples` dos arquivos em `contracts/`.
  - `chats-engine`: `typing.start`, `msg.read` e `room.update` em todos os fechamentos.
  - `mailroom`: marcos, Entregue, tradução de `typing.start` e `msg.read`, e `author` com HMAC.
  - `courier`: as novas ações, `author` e `message.id`.
  - Socket: validação, persistência, `sent`, controle de liberação e `ready_for_message`.
  - `webchat-service`: ID, normalização, estado e eventos.
  - `webchat-react`: UI, i18n em `en.json` e acessibilidade.
- **Must ship first**: os receptores antes dos produtores, com a lista do socket vazia até a validação.
- **Deploy order and compatibility window**:
  1. `weni-webchat-socket`, com a lista vazia, e `courier`, em qualquer ordem entre si. Os dois são aditivos: o socket aceita os tipos novos e o `message.id`; o `courier` entende as ações novas e o `author` e grava o `external_id`.
  2. `mailroom`: passa a emitir marcos, Entregue e `author`, e aceita `typing.start` e `msg.read` no callback.
  3. `chats-engine` e o front-end do Live Desk: passam a enviar `typing.start`, `msg.read` (já com a regra de elegibilidade do AD-009) e `room.update` em todos os fechamentos, e entregam a configuração de confirmação de leitura, ativada por padrão para todos os projetos. A entrega só sai com a configuração disponível (BD-006, FR-053).
  4. `webchat-service` (MINOR no npm) e depois `webchat-react`, com a dependência atualizada, o merge de `en.json` e a espera pelo PR do Crowdin com `pt.json` e `es.json`.
  5. QA do SC-001 nos canais dos projetos de teste da VTEX, colocados na lista do socket.
  6. Liberação geral: `*` na lista do socket.
- **Rollback**:
  - A lista do socket é o desligamento imediato: os widgets voltam ao comportamento de hoje sem rollback dos outros repositórios. O que já foi gravado continua no histórico.
  - O `webchat-react` volta de forma independente, porque o `webchat-service` novo continua compatível.
  - O `chats-engine` volta de forma independente: sem `typing.start` e `msg.read`, o widget fica sem digitação e sem Lida, sem erro.
  - O `mailroom` e o `courier` só devem voltar depois de desligar a lista do socket, para não deixar canais liberados sem marcos.

## Risks and Open Questions

- **Picos medidos só em parte**: a linha de base de *Binding Non-Functional Requirements* dá limites superiores (até ≈ 700/min de ações novas, cerca de 4,5 vezes o pico atual de envios WWC). Faltam:
  - picos de 1 minuto (só há taxas de 5 minutos);
  - a parcela do Shopping Assistant nas salas e mensagens do Live Desk (os números cobrem todos os canais);
  - a separação entre `msg.create` e `room.update` no `mailroom` e a do `POST /send` no socket (não há métrica por rota);
  - a taxa de novas conexões no socket, que define a carga do `get_human_support_state` no Flows;
  - a série de 30 dias do `mailroom` e do `chats-engine` (o Loki só respondeu em 24 h).

  Fechar essas medições e dimensionar a fila do `courier`, o socket e o Flows antes do passo 6. — Owner: Paulo Bernardo — Blocks: passo 6 da *Delivery Sequence*
- **Tráfego novo antes da liberação**: pelo AD-007, o `mailroom` e o `courier` emitem para todos os canais WWC desde o passo 2, mesmo com a lista vazia. Acompanhar o volume da fila do `courier` e do `POST /send` entre os passos 2 e 6. — Owner: Paulo Bernardo — Blocks: nothing
- **Latência da fila do** `courier` **para o NFR-001**: as ações precisam ter a mesma prioridade das respostas de ticket para não ultrapassar nem atrasar a mensagem anterior. Validar na Engineering Spec do `mailroom` e do `courier`. — Owner: tech lead `courier` [a definir] — Blocks: Engineering Spec do `courier`
- **Fechamento pela API externa sem** `room.update`: hoje `api/v1/external/rooms/viewsets.py` fecha a sala sem callback, então o ticket no Flows também não fecha. O AD-006 exige o callback; confirmar com o Engage se isso é intencional para algum integrador. — Owner: tech lead `chats-engine` [a definir] — Blocks: Engineering Spec do `chats-engine`
- **Sinal de digitação e de sala aberta no front-end do Live Desk**: depende de uma mudança no front-end do Engage, fora dos repositórios mapeados aqui. — Owner: squad Engage — Blocks: passo 3
- **Tela e permissão da confirmação de leitura**: a tela de configurações do Live Desk, o papel "Suporte" (equipe interna da VTEX) no `chats-engine` e a recusa do salvamento quando o papel muda (FR-052) dependem do Engage e ficam nas Engineering Specs dele. Sem a tela disponível, a entrega não sai (BD-006, FR-053). — Owner: tech lead `chats-engine` (Kallil Souza) — Blocks: passo 3
- **Mensagens de antes do deploy do `chats-engine`**: a elegibilidade de leitura (AD-009) é gravada quando a mensagem chega. Mensagens recebidas antes do deploy não têm o registro e devem ser tratadas como elegíveis, já que a configuração começa ativada para todos (FR-047). — Owner: tech lead `chats-engine` (Kallil Souza) — Blocks: nothing
- **Assinatura de mensagens do setor**: quando o setor usa `sign_messages`, o texto já chega como "Julia:\n\n…", e com o nome no topo do balão o shopper veria o nome duas vezes. A Product Spec não trata o caso; levar ao PM (trio). — Owner: PM (Matheus Soares) — Blocks: nothing
- **Carga nova no Flows por conexão**: o `get_human_support_state` acrescenta uma chamada ao `contact_has_open_ticket` por conexão de widget novo em canal liberado, que hoje só acontece no `verify_contact_timeout`. Medir as conexões por minuto no socket, avisar o squad Engine do volume antes do passo 5 e, se preciso, aplicar um cache curto por contato no socket. — Owner: Paulo Bernardo — Blocks: passo 6 da *Delivery Sequence*
- **Cliente do Flows no socket sem timeout**: o `http.Client` de `pkg/flows/client.go` é criado sem `Timeout`, então o `verify_contact_timeout` de hoje já pode esperar sem limite. O `get_human_support_state` exige timeout explícito de 2 s; a Engineering Spec do socket deve aplicar timeout também às chamadas atuais. — Owner: tech lead `weni-webchat-socket` (Paulo Bernardo) — Blocks: Engineering Spec do socket
- `contact_has_open_ticket` **considera qualquer ticketer**: um ticket aberto em outro ticketer acenderia a tag na reconexão, sem marcos. Raro no Shopping Assistant; avaliar se o Flows deve filtrar por `wenichats`, o que seria uma emenda com o Flows no *Impact Map*. — Owner: Paulo Bernardo — Blocks: nothing
- **Texto das Premissas da Product Spec**: a seção *Premises & Dependencies* pede ao Engage que o Live Desk informe transferência, encerramento e nome. Pelo AD-002 e pelo AD-005, a transferência nasce no `mailroom` e o nome já chega no `msg.create`; do Engage, falta a digitação, a leitura e o `room.update` em todos os fechamentos. Não contradiz nenhum BD; recomendar ao trio ajustar o texto na próxima emenda da Product Spec. — Owner: PM (Matheus Soares) — Blocks: nothing
- **Mensagens sem status enviadas por um widget antigo durante o atendimento**: um shopper com o bundle antigo em cache, num canal já liberado, envia mensagens sem `message.id`. Elas chegam ao Live Desk normalmente, mas nunca ganham status. Se ele reabrir a conversa com o widget novo, essas mensagens aparecem dentro do período de atendimento sem ✓, um desvio do FR-017 limitado à janela de troca de bundle. Mitigação: liberar o canal (passo 5 e 6) só depois que o bundle novo estiver publicado e o cache do CDN expirado. — Owner: Paulo Bernardo — Blocks: nothing
- **Código lido fora dos submódulos**: os submódulos de `engineering/` não estão inicializados neste clone. O estado atual foi lido nos clones locais: `webchat-react` `6705b3c`, `webchat-service` `95a391c`, `weni-webchat-socket` `a1c4c57`, `courier` `ed20c34e`, `flows` `1b1507341`, `mailroom` `584ec7a2` e `chats-engine` `5849fe0c`. Cada Engineering Spec confirma no próprio repositório. — Owner: Paulo Bernardo — Blocks: nothing
- **Product Spec sem tag**: a herança está fixada no commit `5dbf6b3` (emenda de 2026-11-24). Criar a tag da Product Spec e re-fixar este documento pelo Gate 0, registrando no *Amendment Log*. — Owner: PM (Matheus Soares) — Blocks: fixação definitiva
- **Tag e fixação**: depois do merge e das aprovações, criar e enviar a tag `009-sa-human-support-status/arch-v1`. — Owner: Paulo Bernardo — Blocks: fixação nas Engineering Specs

## Amendment Log

| Version (tag) | Change | Reason | Approved by | Specs that must re-pin |
|---------------|--------|--------|-------------|------------------------|
| arch-v1 | Initial version | — | [pending] | — |
| arch-v1 (antes da tag) | AD-002: marcos ordenados pela chegada ao socket, com `occurred_at` só como horário exibido (`socket-frames.schema.json`, `webchat-service-message.schema.json`). AD-005: mensagens do Live Desk sem atendente levam `author` `human_agent` sem `name` e `id` (`human-support-shared.schema.json`, `chats-room-callback.schema.json`, `courier-msg-metadata.schema.json`). Fluxo principal completado com conexão, salto `courier` → `mailroom`, aceitação sem marco, leitura com a sala aberta e corrida entre Entregue e Lida | Revisão do fluxo principal: ordenar pelo `occurred_at` punha o marco de início antes do anúncio do agente de IA ao recarregar e podia trocar de lado uma mensagem enviada no encerramento (FR-005, FR-024, FR-034); mensagens de sistema do Live Desk seriam gravadas como do agente de IA | Paulo Bernardo | nenhuma (a tag `arch-v1` ainda não existe) |
| arch-v1 (antes da tag) | AD-003, item 2 (novo): `message.id` opcional em todas as fronteiras, sem status quando ausente; itens seguintes renumerados. AD-008: consequência corrigida (mensagens de widget antigo em canal liberado ganham `author` e horário, sem status). `socket-frames.schema.json`: `message.id` deixa de ser descrito como obrigatório. Risco novo sobre mensagens sem status na troca de bundle | A versão anterior dizia que o ID era obrigatório com o recurso ligado, mas repassava a mensagem sem ele, e a consequência do AD-008 contradizia o item 1 | Paulo Bernardo | nenhuma (a tag `arch-v1` ainda não existe) |
| arch-v1 (antes da tag) | AD-008, itens 2 e 3 (novos): a capacidade é fixa nas versões novas do `webchat-service`, sem opção de configuração; chave renomeada para `register.data.features.humanSupportStatus` (`camelCase`, como `voiceMode`); o `ready_for_message` passa a responder `data.human_support_enabled: true`, como `data.voice_enabled`, no lugar de `data.features.human_support_status`. Contratos `socket-frames.schema.json` e `webchat-service-message.schema.json` ajustados | Alinhar ao mecanismo existente do modo de voz e deixar explícito que a flag não é configuração do merchant (BD-005) | Paulo Bernardo | nenhuma (a tag `arch-v1` ainda não existe) |
| arch-v1 (antes da tag) | AD-002, item 4: o estado na conexão deixa de vir no `ready_for_message`. O widget deduz pelo último marco do histórico e confirma com o frame novo `get_human_support_state`, respondido por `human_support_state` (sem `active` em falha ou timeout de 2 s do Flows). `socket-frames.schema.json` e `webchat-service-message.schema.json` ajustados; NFR e riscos novos sobre a carga no Flows e o cliente do Flows sem timeout; Flows nas dependências externas com o volume novo | Análise externa: a consulta ao Flows no `register` era uma chamada síncrona nova no caminho de toda conexão, não reaproveitamento, e o cliente do Flows no socket não tem timeout | Paulo Bernardo | nenhuma (a tag `arch-v1` ainda não existe) |
| arch-v1 (antes da tag) | AD-002, item 4 (novo): ordem definida pelo servidor com `order_key` (ms, relógio do socket, definido ao gravar), enviado no histórico e nos frames `message`, `human_support_event` e `message_status: sent`; desempate por `_id`; `timestamp` dos itens novos = `floor(order_key / 1000)`; o `webchat-service` ordena só por `order_key`. O estado na conexão passa a ser o item 5. Removida a frase errada sobre "o mesmo relógio das mensagens". `human-support-shared.schema.json` (`orderKey`), `socket-frames.schema.json` e `webchat-service-message.schema.json` ajustados | Revisão externa, ponto 1: o histórico ordena só por segundos e sem desempate, as mensagens do atendente usam o relógio do `courier` e o widget posiciona as mensagens ao vivo pelo relógio do navegador, então a posição ao vivo e a de depois de recarregar poderiam divergir (FR-024, FR-034) | Paulo Bernardo | nenhuma (a tag `arch-v1` ainda não existe) |
| arch-v1 (antes da tag) | AD-003, item 7: o socket decide, ao gravar, se a mensagem do shopper é do atendimento humano (último marco gravado ou confirmação do Flows); a presença de `status` é a marcação e o widget mostra o ícone se e somente se houver status; autocorreção por `delivered`/`read`. Frame novo `message_saved` (sempre, com `order_key`, e `status: sent` só durante o atendimento); `message_status` fica só com `delivered` e `read`. AD-002, item 5: a confirmação do Flows atualiza o estado da conversa no socket. `socket-frames.schema.json`, `webchat-service-message.schema.json` e `openapi.courier.yaml` ajustados | Revisão externa, ponto 4: decidir pela posição em relação aos marcos falhava com a primeira página do histórico (20 itens, `ended` sem `started`), páginas sem marcos e tickets abertos antes do lançamento (FR-017, FR-022, FR-046). Separar o `message_saved` evita que mensagens do modo IA fiquem sem `order_key` | Paulo Bernardo | nenhuma (a tag `arch-v1` ainda não existe) |
| arch-v1 (antes da tag) | Herança re-fixada na emenda da Product Spec de 2026-11-24 (commit `5dbf6b3`, confirmação de leitura no Live Desk), com `BD-009`. AD-009 (novo): a configuração é aplicada só no `chats-engine`; `msg.read` só com a configuração ativada na leitura e só para mensagens recebidas com ela ativada; a configuração não sai do `chats-engine`. AD-003, item 5, e AD-007 ajustados; `chats-room-callback.schema.json` com a regra de emissão; Impact Map, dependências externas, *Data*, NFR-005, entrega, diagramas e riscos atualizados. Nenhum outro contrato muda | Emenda da Product Spec: FR-047 a FR-053, NFR-005, BD-009 e SC-002, com ajustes em FR-019, FR-020, FR-043, FR-044, BD-001, BD-002, BD-005 e BD-006 | Paulo Bernardo | nenhuma (a tag `arch-v1` ainda não existe) |
| arch-v1 (antes da tag) | *Binding Non-Functional Requirements*: linha de base de produção (Mimir em 30 dias, Loki em 24 h) e limites superiores de pico por fluxo; risco de pico reescrito com as medições que faltam | Resultado da consulta ao Grafana | Paulo Bernardo | nenhuma (a tag `arch-v1` ainda não existe) |
