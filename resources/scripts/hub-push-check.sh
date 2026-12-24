#!/usr/bin/env bash
# Checks that the Docker Hub credentials docker push would use may push to a
# repository, without pushing anything: it asks Docker Hub's token service
# for a push token on that repository, as docker push does, and reads the
# access granted. Usage: hub-push-check.sh NAMESPACE/REPOSITORY
set -euo pipefail

repo="${1:?usage: hub-push-check.sh NAMESPACE/REPOSITORY}"
config="${DOCKER_CONFIG:-$HOME/.docker}/config.json"
registry="https://index.docker.io/v1/"

fail() { echo "Docker Hub: $*" >&2; exit 1; }

[ -f "$config" ] || fail "no $config: docker login first"

# the credentials: a credential helper (Docker Desktop's credsStore), else
# the base64 user:secret that docker login keeps in config.json
user=""; secret=""
helper=$(sed -n 's/.*"credsStore"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$config" | head -n 1)
if [ -n "$helper" ]; then
  creds=$(printf '%s' "$registry" | "docker-credential-$helper" get 2>/dev/null) || fail "not signed in (credential helper $helper has nothing for Docker Hub): docker login"
  user=$(printf '%s' "$creds" | sed -n 's/.*"Username"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')
  secret=$(printf '%s' "$creds" | sed -n 's/.*"Secret"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')
else
  auth=$(tr -d '\n' < "$config" | sed -n 's/.*"https:\/\/index\.docker\.io\/v1\/"[[:space:]]*:[[:space:]]*{[^}]*"auth"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')
  [ -n "$auth" ] || fail "not signed in: docker login"
  pair=$(printf '%s' "$auth" | base64 -d)
  user="${pair%%:*}"; secret="${pair#*:}"
fi
[ -n "$user" ] && [ -n "$secret" ] || fail "not signed in: docker login"

# the credentials go to curl on stdin, not in its arguments, which other
# processes can read; curl's config quotes escape \ and "
escaped=$(printf '%s:%s' "$user" "$secret" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g')
response=$(printf 'user = "%s"\n' "$escaped" | curl -fsS --config - \
  "https://auth.docker.io/token?service=registry.docker.io&scope=repository:$repo:pull,push") \
  || fail "the sign-in of $user was refused (expired or revoked token?): docker login again"
token=$(printf '%s' "$response" | sed -n 's/.*"token"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')
[ -n "$token" ] || fail "no token in Docker Hub's answer"

# the token is a JWT: its payload lists the actions granted on the repository
payload=$(printf '%s' "$token" | cut -d. -f2 | tr '_-' '/+')
case $(( ${#payload} % 4 )) in 2) payload="$payload==" ;; 3) payload="$payload=" ;; esac
access=$(printf '%s' "$payload" | base64 -d 2>/dev/null | tr -d '\n ')
printf '%s' "$access" | grep -q '"actions":\[[^]]*"push"' \
  || fail "$user may not push to $repo: sign in as its owner (docker login), or set IMAGE_NAMESPACE"
echo "Docker Hub: $user may push to $repo"
