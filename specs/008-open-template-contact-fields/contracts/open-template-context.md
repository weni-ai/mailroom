# Contract: `open_template` Context (`contact.fields`)

**Feature**: `specs/008-open-template-contact-fields/spec.md`  
**Package**: `services/tickets/generic`  
**SemVer Impact**: Minor (additive, backward-compatible)

## Outbound `OpenRequest` Template Context

When `config.open_template` is configured on a generic ticketer, the template executes against the JSON representation of `OpenRequest`.

### Default Contract (no `open_template`, or `open_template` references no contact fields)

The `contact` object contains only its existing keys:

```json
{
  "uuid": "7ad9d98e-321f-4c61-9a50-79b1c7d7f621",
  "name": "João Silva",
  "urn": "whatsapp:+5511999999999",
  "urns": ["whatsapp:+5511999999999"],
  "language": "por"
}
```

The `fields` key is **absent** (omitted).

### Extended Context (`open_template` references one or more contact fields)

When `open_template` statically references keys under `.contact.fields` (or `$.contact.fields`), the `contact` object includes `fields` containing **only** those referenced keys:

```json
{
  "uuid": "7ad9d98e-321f-4c61-9a50-79b1c7d7f621",
  "name": "João Silva",
  "urn": "whatsapp:+5511999999999",
  "urns": ["whatsapp:+5511999999999"],
  "language": "por",
  "fields": {
    "cpf": "123.456.789-00",
    "data-nascimento": ""
  }
}
```

### Recognized Reference Forms

| Syntax | Example | Extracted key |
|--------|---------|---------------|
| Dot field access | `{{.contact.fields.cpf}}` | `cpf` |
| Root field access (inside `range` / `with`) | `{{$.contact.fields.cpf}}` | `cpf` |
| `index` with string literal (non-identifier keys) | `{{index .contact.fields "data-nascimento"}}` | `data-nascimento` |
| `index` with root + string literal | `{{index $.contact.fields "data-nascimento"}}` | `data-nascimento` |

Works inside `if`/`else`, `range`, `with`, `define` sub-templates, pipelines (`{{.contact.fields.cpf | json}}`), and parenthesized sub-expressions (`{{json (index .contact.fields "data-nascimento")}}`).

### Guarantees

1. **Minimization**: Unreferenced contact fields are never populated into `contact.fields`.
2. **Empty-string fallback**: Referenced keys that are absent on the contact or have no value are populated as `""` (never `<no value>`).
3. **JSON safety recommendation**: Templates interpolating field values into JSON should use `{{json .contact.fields.cpf}}` or `{{json (index .contact.fields "data-nascimento")}}` to avoid invalid JSON from quotes or control characters.
4. **Scope isolation**: `forward_template`, `MessageRequest`, and history payloads/templates do **not** receive `contact.fields`.
