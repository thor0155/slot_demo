#!/bin/sh
# Starts Redis with a user per service (docker compose and Kubernetes run the
# same script): each may use the keys under its own prefix alone, so one
# service cannot read or change another's sessions, codes and limits.
#
#   <svc>:*      read and write, for its own service (game:*, auth:* ...)
#   auth:tv:*    read only, for game, payment and platform: the token
#                versions auth keeps, which they check a player's token
#                against (authx.RedisVersionStore)
#
# The passwords come from <SVC>_REDIS_PASSWORD. The default user, which a
# client is before it signs in, may only PING: the health checks use it, and
# a service without its password fails on its first command.
#
# The commands: reading and writing keys, Lua scripts (EVALSHA, EVAL) and
# MULTI/EXEC, without the dangerous and admin ones (FLUSHALL, KEYS, CONFIG,
# MONITOR ...). SCAN and RANDOMKEY are taken away too: they list every key,
# not only the user's own. No pub/sub channels: realtime's broker is NATS.
set -eu

commands='-@all +@read +@write +@scripting +@transaction +@connection -@dangerous -@admin -scan -randomkey'

# the ACL file holds the passwords: readable by the server alone
umask 077
acl=/tmp/users.acl
{
  echo "user default on nopass resetchannels -@all +ping"
  for svc in auth game admin payment platform; do
    var="$(echo "$svc" | tr '[:lower:]' '[:upper:]')_REDIS_PASSWORD"
    eval "password=\${$var:-}"
    [ -n "$password" ] || { echo "$var is not set" >&2; exit 1; }
    case "$svc" in
      game | payment | platform) read_only='%R~auth:tv:*' ;;
      *) read_only='' ;;
    esac
    echo "user $svc on >$password resetchannels ~$svc:* $read_only $commands"
  done
} > "$acl"
# the image's entrypoint starts redis-server as the redis user when it is
# started as root
[ "$(id -u)" != 0 ] || chown redis "$acl"

exec docker-entrypoint.sh redis-server --aclfile "$acl" "$@"
