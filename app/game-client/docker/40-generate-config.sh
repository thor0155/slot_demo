#!/bin/sh
# Writes the client's runtime config (assets/scripts/config.ts) from
# environment variables when the nginx container starts. An empty value keeps
# the client's default (the local docker-compose ports; the loading screen's
# timing in milliseconds).
set -eu

cat > /usr/share/nginx/html/config.js <<EOF2
window.__APP_CONFIG__ = {
  gameUrl: "${GAME_URL:-}",
  wsUrl: "${GAME_WS_URL:-}",
  loading: {
    fadeInMs: "${LOADING_FADE_IN_MS:-}",
    holdMs: "${LOADING_HOLD_MS:-}",
    fadeOutMs: "${LOADING_FADE_OUT_MS:-}",
    connectWaitMs: "${LOADING_CONNECT_WAIT_MS:-}"
  }
};
EOF2
