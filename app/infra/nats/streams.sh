#!/bin/sh
# Creates the JetStream streams in streams/*.json, or updates them to the
# file. Streams are infrastructure: the services only publish and
# subscribe. Run by the nats-init service of docker compose; Kubernetes
# declares the same streams as NACK Stream resources instead.
#
# max_age and duplicate_window are nanoseconds (7 days, 2 minutes).
set -eu
for f in "$(dirname "$0")"/streams/*.json; do
  name=$(sed -n 's/^ *"name": *"\([^"]*\)".*/\1/p' "$f")
  if nats stream info "$name" >/dev/null 2>&1; then
    nats stream edit "$name" --config "$f" --force
  else
    nats stream add --config "$f"
  fi
done
