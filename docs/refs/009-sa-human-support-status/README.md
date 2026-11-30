# Referências da feature 009-sa-human-support-status (somente leitura)

Cópias locais para o Spec Kit e o agente do Cursor lerem. **Não edite nada nesta pasta.**
A fonte da verdade é o repositório `weni-ai/vtex-cx-experience-specs`.

| Arquivo | Origem | Versão fixada |
|---------|--------|---------------|
| `product-spec.md` | `specs/009-sa-human-support-status/spec.md` | commit `5dbf6b398115c695326e59d65ce7113a8acaa97d` (emenda de 2026-11-24) |
| `architecture.md` | Architecture Document, branch `009-sa-human-support-status-architecture` | arch-v1 **Draft** (sem tag; trocar pela tag `009-sa-human-support-status/arch-v1` quando existir) |
| `contracts/` | `contracts/` do Architecture Document | 1.0.0 |
| `checklists/` | checklists da Product Spec e da arquitetura | idem |
| `mockups/` | protótipos do widget (início, durante e fim do atendimento) | — |

Copiado em: AAAA-MM-DD por: <nome>

## Como usar

- A Engineering Spec do mailroom (`specs/<NNN>-.../`) cita estes arquivos por ID (FR, NFR, BD, AD) e nunca redefine o que está aqui.
- Os únicos formatos válidos de payload são os de `contracts/`.
- Contratos que o mailroom **consome**: `contracts/events/chats-room-callback.schema.json`.
- Contratos que o mailroom **produz**: `contracts/events/courier-msg-metadata.schema.json`.
- Definições compartilhadas: `contracts/human-support-shared.schema.json`.
- Os demais contratos (courier, socket, widget) são contexto: o mailroom não os implementa.
- Observação: `checklists/requirements.md` aponta para `../spec.md`; aqui o arquivo se chama `product-spec.md`.

## Atualização

Se a arquitetura receber emenda antes da tag, copie de novo, atualize a tabela acima e rode `./validate.sh`.
