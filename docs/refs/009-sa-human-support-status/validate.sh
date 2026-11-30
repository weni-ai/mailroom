#!/usr/bin/env bash
# Confere se os $ref entre os contratos resolvem, se os examples são válidos e se os OpenAPI passam no lint.
# Requer Node 18+. Uso: ./docs/refs/009-sa-human-support-status/validate.sh
set -euo pipefail
cd "$(dirname "$0")/contracts"
S=human-support-shared.schema.json
for f in $S events/chats-room-callback.schema.json events/courier-msg-metadata.schema.json \
         messages/socket-frames.schema.json messages/webchat-service-message.schema.json; do
  extra=(); [ "$f" != "$S" ] && extra=(-r "$S")
  npx -y -p ajv-cli@5 -p ajv-formats@3 ajv compile --spec=draft2020 -c ajv-formats --strict=false -s "$f" "${extra[@]}"
done
npx -y @redocly/cli lint openapi.courier.yaml openapi.weni-webchat-socket.yaml
