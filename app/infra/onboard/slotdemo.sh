#!/bin/sh
# Onboards the local stack's own game provider (docs/13-provider-integration.md):
# provider "slotdemo" with the secret game signs with and game's balance
# callback URL, and its game cosmic-cascade, listed at the local game client
# with its icon (cosmic-cascade.png). Development only; runs on every
# `docker compose up` and puts these values back each time.
set -eu

PLATFORM=${PLATFORM_URL:-http://platform:8080}
TOKEN=$(cat /secrets/internal.token)
SECRET=$(cat /secrets/provider-slotdemo.key)
LAUNCH_URL=${SLOTDEMO_LAUNCH_URL:-http://localhost:5173}
CALLBACK_URL=${SLOTDEMO_CALLBACK_URL:-http://game:8080/callbacks/v1/balance}

call() { # method path body
	curl -fsS -X "$1" -H "X-Internal-Token: $TOKEN" -H 'Content-Type: application/json' -d "$3" \
		"$PLATFORM/internal/v1$2" -o /dev/null
}

i=0
until curl -fsS -o /dev/null "$PLATFORM/readyz"; do
	i=$((i + 1))
	[ "$i" -lt 60 ] || { echo "platform not ready" >&2; exit 1; }
	sleep 1
done

call PUT /providers/slotdemo "{\"name\":\"Slot Demo Studio\",\"status\":\"active\",\"callback_url\":\"$CALLBACK_URL\"}"
call POST /providers/slotdemo/secret "{\"secret\":\"$SECRET\"}"
call PUT /games/cosmic-cascade "{\"provider\":\"slotdemo\",\"name\":\"Cosmic Cascade\",\"status\":\"active\",\"sort\":10,\"launch_url\":\"$LAUNCH_URL\"}"
# its icon, through the internal API (a provider uploads its own through the
# provider API: docs/13, game icons)
curl -fsS -X PUT -H "X-Internal-Token: $TOKEN" -H 'Content-Type: image/png' \
	--data-binary @/onboard/cosmic-cascade.png "$PLATFORM/internal/v1/games/cosmic-cascade/icon" -o /dev/null
echo "onboarded provider slotdemo and game cosmic-cascade"
