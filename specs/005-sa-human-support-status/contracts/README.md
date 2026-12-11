# Contratos: Atendimento humano visível no Shopping Assistant (mailroom)

**Feature**: `005-sa-human-support-status` | **Plano**: [../plan.md](../plan.md) | **Testes de contrato**: [contract-tests.md](./contract-tests.md)

> A fonte dos contratos é https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status (versão `1.0.0` no `$id`). Este diretório guarda o mapa para as structs Go, o plano de teste e a cópia dos três schemas que o `go test` lê (`human-support-shared.schema.json`, `events/courier-msg-metadata.schema.json`, `events/chats-room-callback.schema.json`). Product Spec, Architecture Document e os demais contratos (OpenAPI, socket, mensagens) ficam só naquele repositório. Se um contrato mudar, a mudança é feita lá e a cópia daqui é atualizada a partir de lá (Princípio XIV), nunca editada à mão.

## 1. Contratos que o mailroom toca

| Contrato (fonte) | Direção | Papel do mailroom |
|------------------|---------|-------------------|
| [`courier-msg-metadata.schema.json`](https://github.com/weni-ai/vtex-cx-experience-specs/blob/main/specs/009-sa-human-support-status/contracts/events/courier-msg-metadata.schema.json) (cópia: `events/courier-msg-metadata.schema.json`) | mailroom → fila Redis do courier | **Produtor.** Valida: `metadata` de `typing_indicator`, `human_support_event`, `message_status` e `author` da resposta. |
| [`chats-room-callback.schema.json`](https://github.com/weni-ai/vtex-cx-experience-specs/blob/main/specs/009-sa-human-support-status/contracts/events/chats-room-callback.schema.json) (cópia: `events/chats-room-callback.schema.json`) | chats-engine → mailroom (`event_callback`) | **Consumidor.** Valida: `typing.start`, `msg.read`, `msg.create` (com `user`) e `room.update`. |
| [`human-support-shared.schema.json`](https://github.com/weni-ai/vtex-cx-experience-specs/blob/main/specs/009-sa-human-support-status/contracts/human-support-shared.schema.json) (cópia: `human-support-shared.schema.json`) | referenciado pelos dois acima | `$defs`: `author`, `humanAgentId`, `clientMessageId`, `orderKey`, `messageStatusUpdate`, `humanSupportEvent`. Só `$ref`. |
| [OpenAPI e mensagens](https://github.com/weni-ai/vtex-cx-experience-specs/tree/main/specs/009-sa-human-support-status/contracts) | courier / socket | **Fora do escopo do mailroom.** Ficam no repositório de specs do produto. |

Pontos que o schema **não** cobre (F-09): chaves extras na raiz do `metadata` passam no schema (`additionalProperties: true`); isso é verificado por teste Go.

## 2. Mapa campo a campo (schema → struct → origem)

| Schema (`$defs` ou propriedade) | Struct Go | Origem do valor no mailroom |
|---------------------------------|-----------|-----------------------------|
| `metadata.action_type` | `ActionMetadata.ActionType` | Fixo por emissor. |
| `metadata.author` / `author` | `Author` | `BuildAuthor` (`typing.start`, `msg.create`). |
| `metadata.human_support_event` / `humanSupportEvent` | `HumanSupportEvent` | `EmitStarted` / `EmitEnded`. |
| `metadata.message_status` / `messageStatusUpdate` | `MessageStatusUpdate` | `EmitDelivered` / `EmitRead`. |
| `chats-room-callback#/$defs/typingStart` | `TypingStartContent` | `handleEventCallback`. |
| `chats-room-callback#/$defs/msgRead` | `MsgReadContent` | `handleEventCallback`. |
| `chats-room-callback#/$defs/user` | `RoomCallbackUser` | `handleEventCallback` (sem sobrenome). |
| `chats-room-callback#/$defs/msgCreate`, `roomUpdate` | tipos já existentes (`MessageResponse`, ...) | Sem mudança de forma. |

## 3. Structs Go (assinaturas; sem corpo de implementação)

Pacote `core/humansupport`, arquivo `contract.go`. Nomes de campo JSON seguem os schemas; `omitempty` espelha o que o schema deixa opcional.

```go
// Constantes do contrato (valores vêm dos schemas; um teste compara com eles).
const (
    ActionTypeTypingIndicator   = "typing_indicator"
    ActionTypeHumanSupportEvent = "human_support_event"
    ActionTypeMessageStatus     = "message_status"

    AuthorTypeHumanAgent = "human_agent"
    AuthorIDPrefix       = "ha_"
    AuthorIDHexLen       = 32
    AuthorNameMaxLen     = 80 // runas

    EventStarted = "started"
    EventEnded   = "ended"

    StatusDelivered = "delivered"
    StatusRead      = "read"

    MaxStatusIDs = 200
)

type Author struct {
    Type string `json:"type"`
    Name string `json:"name,omitempty"`
    ID   string `json:"id,omitempty"`
}

type HumanSupportEvent struct {
    EventID    string `json:"event_id"`
    Event      string `json:"event"`
    OccurredAt string `json:"occurred_at"`
}

type MessageStatusUpdate struct {
    IDs    []string `json:"ids"`
    Status string   `json:"status"`
}

// Metadata de uma ação enfileirada para o courier.
type ActionMetadata struct {
    ActionType        string               `json:"action_type"`
    Author            *Author              `json:"author,omitempty"`
    HumanSupportEvent *HumanSupportEvent   `json:"human_support_event,omitempty"`
    MessageStatus     *MessageStatusUpdate `json:"message_status,omitempty"`
}

// Callback do chats-engine (entrada). Sem sobrenome (BD-003).
type RoomCallbackUser struct {
    FirstName string `json:"first_name"`
    Email     string `json:"email"`
}

type TypingStartContent struct {
    Room string            `json:"room"`
    User *RoomCallbackUser `json:"user"`
}

type MsgReadContent struct {
    Room        string        `json:"room"`
    ExternalIDs []interface{} `json:"external_ids"` // itens validados um a um
}
```

`ExternalIDs` é `[]interface{}` de propósito: item que não é string é **descartado**, não derruba o evento (D-10).

Metadados da resposta do atendente (`msg.create`), que seguem em `msgs_msg.metadata`:

```go
type ReplyMetadata struct {
    ChatsMsgUUID         string  `json:"chats_msg_uuid"`
    ResponseToExternalID string  `json:"response_to_external_id,omitempty"`
    Author               *Author `json:"author,omitempty"`
}
```

Regra de uso: o JSON de saída é montado **só** a partir destas structs (nunca de `map[string]interface{}` solto) e nunca recebe `last_name`, e-mail, URN nem texto de mensagem (MSC-005).

## 4. Regras de compatibilidade (Princípio VI)

- Mudanças são **aditivas**: o courier ignora chaves de `metadata` que não conhece, então um mailroom novo não quebra um courier antigo, nem o contrário.
- `occurred_at` com milissegundos; `event_id` UUIDv5; `author.id` com prefixo `ha_` e 32 hex: todos conferidos pelo schema e por teste.
- Se um dos três `$id` deixar de ser `1.0.0`, o teste de contrato falha de propósito e obriga a revisar este diretório.
