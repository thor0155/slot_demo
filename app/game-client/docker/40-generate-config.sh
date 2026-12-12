#!/bin/sh
# Writes the client's runtime config (assets/scripts/config.ts) from
# environment variables when the nginx container starts. An empty value keeps
# the client's default (the local docker-compose ports).
set -eu

cat > /usr/share/nginx/html/config.js <<EOF
window.__APP_CONFIG__ = {
  gameUrl: "${GAME_URL:-}",
  wsUrl: "${GAME_WS_URL:-}"
};
EOF
