#!/bin/sh
# Writes the site's runtime config (src/config.ts) from environment variables
# when the nginx container starts. An empty value keeps the default (the local
# docker-compose ports).
set -eu

cat > /usr/share/nginx/html/config.js <<CONF
window.__APP_CONFIG__ = {
  authUrl: "${AUTH_URL:-}",
  platformUrl: "${PLATFORM_URL:-}",
  paymentUrl: "${PAYMENT_URL:-}",
  gameClientUrl: "${GAME_CLIENT_URL:-}"
};
CONF
