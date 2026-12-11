# Modelo de dados: Atendimento humano visível no Shopping Assistant (mailroom)

**Feature**: `005-sa-human-support-status` | **Plano**: [plan.md](./plan.md) | **Pesquisa**: [research.md](./research.md)

**Sem migração de banco.** O único dado novo no Postgres vai em `tickets_ticket.config` (JSONB, já existente). O resto é Redis e mensagens na fila do courier. Os formatos de fio (JSON do courier e do callback) **não** são redefinidos aqui: ver [contracts/README.md](./contracts/README.md).

## 1. Postgres: `tickets_ticket` (sem DDL)

| Campo | Mudança | Regra |
|-------|---------|-------|
| `config` (JSONB, `null.Map`) | Chave nova `human-support-urn` (string) | Gravada na abertura de ticket `wenichats` quando o contato tem URN de canal WWC. Valor: URN completa com parâmetros `channel=<uuid>` e `id=<urn_id>` (ex.: `ext:abc123?channel=...&id=42`). Ausente quando não há URN WWC (MFR-032). Nunca é regravada depois (os dois marcos usam a mesma). Convive com `contact-uuid` e `contact-display`. |
| `opened_on` | Sem mudança de coluna | `insertTicketSQL` passa a ter `RETURNING id, opened_on` para preencher `Ticket.OpenedOn` depois do `InsertTickets` (F-05). |
| `closed_on` | Sem mudança de coluna | Preenchida em memória por `CloseTickets`; lida pelo getter novo `ClosedOn()`. |

Getters novos em `models.Ticket`: `OpenedOn() time.Time` e `ClosedOn() *time.Time`. Constante nova: `models.ChannelTypeWWC = "WWC"`.

**Compatibilidade**: ticket sem a chave (aberto antes do deploy) segue o fallback de D-04/F-13. Ticket com a chave e leitor antigo: o JSONB é ignorado pelo código anterior, então o rollback é seguro.

## 2. Mensagem de ação (`models.Msg` em memória, fila do courier)

Construída por `models.NewCourierActionMsg(org, channel, contactID, urn, metadata)`. **Não** é inserida em `msgs_msg`.

| Campo do `Msg` | Valor |
|----------------|-------|
| `uuid` | UUID v4 novo por ação |
| `direction` | `O` |
| `status` | `Q` |
| `msg_count` | 1 |
| `high_priority` | `false` (MFR-005) |
| `topup_id` | nulo |
| `text` | `""` |
| `contact_id`, `channel`/`channel_uuid`, `contact_urn_id`, `urn` | do alvo resolvido (`Target`), URN com `id` e `channel` |
| `org_id` | da organização do ticket |
| `metadata` | `ActionMetadata` serializado (ver contratos) |
| `id` | `0` (não existe linha) |

Invariantes: `metadata.action_type` ∈ {`typing_indicator`, `human_support_event`, `message_status`} e a chave do payload correspondente está presente (regras `allOf` do schema); `author` só em `typing_indicator`; `occurred_at` tem milissegundos.

Resposta do atendente (`msg.create`): continua uma mensagem comum em `msgs_msg`; o `metadata` ganha `author` (por `extraMetadata`) junto de `chats_msg_uuid` e `response_to_external_id`.

## 3. Entidades de domínio (Go, em `core/humansupport`)

| Entidade | Campos | Origem e regras |
|----------|--------|-----------------|
| `Target` | `Org`, `Channel`, `ContactID`, `URN` (com `id` e `channel`), `ProjectUUID` | Resultado de `ResolveTarget`. `nil` = fora de escopo (ticketer ≠ `wenichats`, sem URN WWC, canal não WWC, org suspensa, contato inativo). Vive só em memória; a URN nunca é logada. |
| `Author` | `Type` (`human_agent`), `Name` (opcional), `ID` (opcional) | `BuildAuthor(cfg, projectUUID, firstName, email)`. `ID = "ha_" + hex(HMAC-SHA256(segredo, projectUUID + ":" + lower(trim(email))))[:32]` (35 caracteres). `Name` = `first_name` aparado, ≤ 80 runas, omitido se vazio ou se `ID` indisponível. Degradado = só `Type`. |
| `HumanSupportEvent` | `EventID`, `Event` (`started`/`ended`), `OccurredAt` | `EventID` = UUIDv5 (D-07). `OccurredAt` = `opened_on` ou `closed_on` do ticket, UTC, RFC 3339 com 3 casas de milissegundo (µs arredondado, ms truncado). |
| `MessageStatusUpdate` | `IDs []string` (1 a 200, únicos), `Status` (`delivered` ou `read`) | `delivered`: um id (o `external_id` da mensagem do cliente). `read`: lista do callback depois de descartar inválidos e repetidos. |
| `RoomCallbackUser` | `FirstName`, `Email` | Decodificado à parte do `MessageResponse`. **Sem sobrenome** (BD-003). |
| `PendingRecord` | ver seção 4 | Marco que não foi enfileirado. |

## 4. Redis (todas as chaves sob `human_support:`)

| Chave | Tipo | TTL | Conteúdo |
|-------|------|-----|----------|
| `human_support:pending:<event_id>` | string (JSON) | `HUMAN_SUPPORT_PENDING_TTL_HOURS` (24 h) | `PendingRecord` |
| `human_support:pending` | ZSET | sem TTL | membro = `event_id`; score = epoch (s) da próxima tentativa |
| `human_support:failed` | HASH | sem TTL | campo = `event_id`; valor = `PendingRecord` com `failed_at` e `reason` |

`PendingRecord` (JSON, versão 1):

| Campo | Tipo | Observação |
|-------|------|------------|
| `v` | int | `1`. Versão desconhecida → fila de falhas (D-08). |
| `event_id` | string | UUIDv5 |
| `event` | string | `started` ou `ended` |
| `ticket_uuid` | string | Para o log e para refazer o alvo |
| `org_id` | int | Para carregar `OrgAssets` na repetição |
| `occurred_at` | string | Mesmo instante do evento original |
| `attempts` | int | Tentativas já feitas |
| `last_error` | string | Classe do erro, sem dado pessoal |
| `created_at` | string | RFC 3339 |

O registro **não** guarda URN, nome nem e-mail: ao repetir, o alvo é refeito a partir do ticket (`config["human-support-urn"]`).

### Transições do marco pendente

```text
emissão ──ok──▶ (nada gravado)
   │
   └─falha de Redis/timeout──▶ PENDENTE (attempts=0, próxima = agora + 30 s)
                                   │
                  job (a cada 30 s, trava Redis, lote 100)
                                   │
              ┌──ok───────────────▶ REMOVIDO (chave e índice)
              ├──falha transitória, attempts < 8 ──▶ PENDENTE (attempts+1, backoff ×2, teto 900 s)
              ├──attempts = 8 ─────────────────────▶ FALHADO (human_support:failed + log de erro)
              ├──ilegível / versão desconhecida ───▶ FALHADO (sem retentativa)
              └──alvo fora de escopo agora ────────▶ REMOVIDO (log de info com IDs)
   chave expirada com membro no índice ──▶ membro removido + log de erro
```

## 5. Configuração (`runtime.Config`, ezconf, prefixo `MAILROOM_`)

| Campo | Variável | Padrão | Validação |
|-------|----------|--------|-----------|
| `HumanSupportAuthorSecret` | `MAILROOM_HUMAN_SUPPORT_AUTHOR_SECRET` | vazio | Vazio → `author` degradado + erro único no start. **Segredo**: nunca logado. |
| `HumanSupportEmitTimeoutMs` | `MAILROOM_HUMAN_SUPPORT_EMIT_TIMEOUT_MS` | 1000 | > 0 |
| `HumanSupportPendingMaxAttempts` | `MAILROOM_HUMAN_SUPPORT_PENDING_MAX_ATTEMPTS` | 8 | ≥ 1 |
| `HumanSupportPendingBackoffSeconds` | `MAILROOM_HUMAN_SUPPORT_PENDING_BACKOFF_SECONDS` | 30 | ≥ 1 |
| `HumanSupportPendingBackoffMaxSeconds` | `MAILROOM_HUMAN_SUPPORT_PENDING_BACKOFF_MAX_SECONDS` | 900 | ≥ backoff inicial |
| `HumanSupportPendingTTLHours` | `MAILROOM_HUMAN_SUPPORT_PENDING_TTL_HOURS` | 24 | ≥ 1 |
| `HumanSupportPendingIntervalSeconds` | `MAILROOM_HUMAN_SUPPORT_PENDING_INTERVAL_SECONDS` | 30 | ≥ 1 |
| `HumanSupportPendingBatchSize` | `MAILROOM_HUMAN_SUPPORT_PENDING_BATCH_SIZE` | 100 | ≥ 1 |

Nenhuma chave liga ou desliga a feature (AD-007).

## 6. Regras de validação (entrada do callback)

| Evento | Campo | Regra | Falha |
|--------|-------|-------|-------|
| todos | corpo | ≤ 1 MiB (`callbackMaxBodyBytes`) | `400` |
| todos | `type` | `msg.create`, `room.update`, `typing.start`, `msg.read` | `400 invalid event type` |
| `typing.start`, `msg.read` | `content.room` | UUID | `400` |
| `typing.start` | `content.user` | objeto | `400` |
| `typing.start`, `msg.create` | `user.email` | e-mail válido, senão `author` degradado | sem erro |
| `typing.start`, `msg.create` | `user.first_name` | aparado, ≤ 80 runas | corta |
| `msg.read` | `content.external_ids` | lista com 1 a 200 itens | `400` |
| `msg.read` | cada id | string `^[A-Za-z0-9_-]{1,64}$` | descartado |
| `msg.read` | ids repetidos | removidos, ordem preservada | silencioso |
| `msg.read` | lista vazia após descarte | nada enfileirado | `200` |

## 7. Algoritmos

- **`author.id`**: `"ha_" + hex(HMAC-SHA256(segredo, projectUUID + ":" + lower(trim(email))))[:32]`. Determinístico por projeto e e-mail; não reversível; o e-mail não sai do mailroom (BD-001, BD-003).
- **`event_id`**: UUIDv5 (RFC 4122, SHA-1) com namespace `4d3f6c0e-8a52-4b1d-9e7f-3a1c5b9d2e60` e nome `"<ticket_uuid>:started"` ou `":ended"`. Valores de referência no [research.md](./research.md) (D-07).
- **`occurred_at`**: UTC, arredondado a µs e truncado a ms, formato RFC 3339 com exatamente 3 casas decimais e `Z`.
- **Escopo**: [research.md](./research.md) D-05.
