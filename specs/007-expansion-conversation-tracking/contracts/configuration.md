# Contract: configuration key `MAILROOM_EXPANSION_OPT_OUT_PHRASES`

**Field**: `runtime.Config.ExpansionOptOutPhrases` (`string`)
**Version impact**: minor (new key, Principle VII). Recorded in `WENI-CHANGELOG.md`.
**Owner of the values**: Experience product trio (PM Matheus Soares). Mailroom owns the format.

## Format

- Comma-separated phrases, for example `sair,parar,stop promotions`.
- Each phrase is normalized at match time ([data-model.md](../data-model.md) E3): lower-cased, surrounding spaces, punctuation, symbols and emoji modifiers removed, internal whitespace collapsed. Writing `Stop`, ` stop ` or `STOP!` in the list is the same as `stop`.
- There is no diacritic folding. List both spellings when both are expected (`parar promoções,parar promocoes`).
- Items that normalize to nothing (`,,` or a trailing comma) are ignored.
- A phrase can't contain a comma.
- A phrase matches only the whole normalized message or the whole WhatsApp button payload, never part of it.

## Values

| Value | Effect |
|-------|--------|
| unset | Launch default below |
| `""` (set to empty) | Detection disabled, which is the kill switch. Expansion signals from `courier` still pass through. |
| any list | Replaces the default entirely. It doesn't add to the default. |

Launch default (in `NewDefaultConfig`, the only copy in code):

```text
sair,parar,pare,stop,parar promoções,parar promocoes,não quero receber,nao quero receber,descadastrar,detener promociones,no quiero recibir,baja,stop promotions,unsubscribe
```

`cancelar` is deliberately absent: as a reply to an Order Status template it usually means "cancel my order".

## Operations

- Changing the list is a configuration change in `kubernetes-manifests` followed by a restart. No code deploy is needed.
- The value is not secret.
- `help` tag text: `comma separated list of phrases that mark an inbound message routed to Nexus as a request to leave (opt_out expansion signal); empty disables detection`.
