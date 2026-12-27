#!/usr/bin/env bash
# The slot-demo namespace's Secrets on Kubernetes, which External Secrets
# Operator makes from Infisical (deploy/bootstrap/overlays/local/secrets/,
# docs/08-infrastructure.md#secrets). The k8s tasks run it:
#
#   auth     stores the machine identity ESO reads Infisical as
#            (INFISICAL_CLIENT_ID, INFISICAL_CLIENT_SECRET) as infisical-auth
#   tidy     removes the copy of their values that kubectl apply kept in an
#            annotation of the Secrets of releases before Infisical (ESO takes
#            them over as they are, annotation and all)
#   sync     has ESO read every ExternalSecret's values from Infisical again
#            (they sync on a change only, refreshPolicy OnChange) and waits
#            until it has; NAMES to sync only those
#   mysql    gives MySQL's users the passwords of mysql-secret, before a new
#            one restarts MySQL (its users keep those they were created with)
#   mysql-check  checks that MySQL takes mysql-secret's passwords, once it
#            runs: its probes cannot tell (mysqladmin ping succeeds even when
#            the password is refused)
#   renew-check  before k8s:secrets:renew changes Infisical: the cluster can
#            take the new values at once (NAMES)
#   stamp    marks workloads with a checksum of the Secrets they read, so a
#            change restarts them: they read their secrets when they start
#   export   writes app-secrets's files to a directory, for the end-to-end
#            tests (SECRETS_DIR)
#
# Environment: NS (slot-demo).
set -euo pipefail

NS=${NS:-slot-demo}

# every Secret of the project
ALL="app-secrets nats-auth nack-nkey mysql-secret redis-secret admin-bootstrap"
# the services with a MySQL user, and with a Redis one
SERVICES="auth game admin payment platform"

die() { echo "$*" >&2; exit 1; }
upper() { printf '%s' "$1" | tr '[:lower:]' '[:upper:]'; }
has_secret() { kubectl get secret -n "$NS" "$1" > /dev/null 2>&1; }
# a key of a Secret, decoded
secret_value() {
  kubectl get secret -n "$NS" "$1" -o go-template="{{index .data \"$2\" | base64decode}}"
}

# The values go to kubectl on its input, never on a command line (where ps
# shows them); server-side, so no copy of them lands in an annotation.
infisical_auth() {
  local id secret
  id=$(printf '%s' "${INFISICAL_CLIENT_ID:?not set}" | base64 | tr -d '\n')
  secret=$(printf '%s' "${INFISICAL_CLIENT_SECRET:?not set}" | base64 | tr -d '\n')
  printf 'apiVersion: v1\nkind: Secret\nmetadata:\n  name: infisical-auth\n  namespace: %s\ntype: Opaque\ndata:\n  clientId: %s\n  clientSecret: %s\n' \
    "$NS" "$id" "$secret" | kubectl apply --server-side --field-manager=slot-demo -f - > /dev/null
  echo "infisical-auth holds INFISICAL_CLIENT_ID's credentials"
}

tidy() {
  local name
  for name in $ALL; do
    has_secret "$name" || continue
    if [ -n "$(kubectl get secret -n "$NS" "$name" -o jsonpath='{.metadata.annotations.kubectl\.kubernetes\.io/last-applied-configuration}')" ]; then
      kubectl annotate secret -n "$NS" "$name" kubectl.kubernetes.io/last-applied-configuration- > /dev/null
      echo "$name: removed the copy of its values kubectl apply had kept"
    fi
  done
}

# a field of an ExternalSecret, by JSONPath
es_field() { kubectl get externalsecret -n "$NS" "$1" -o jsonpath="$2"; }

sync() {
  local name stamp before tries ready i
  local -a names befores
  read -ra names <<< "${1:-$ALL}"
  # each one's last refresh (macOS's bash 3 has no associative arrays)
  for i in "${!names[@]}"; do
    befores[i]=$(es_field "${names[i]}" '{.status.refreshTime}')
  done
  # refreshTime counts in seconds: a refresh the annotation makes falls in a
  # later second than any before it, so it never reads as the old one
  sleep 1
  stamp=$(date +%s)
  for i in "${!names[@]}"; do
    kubectl annotate externalsecret -n "$NS" "${names[i]}" --overwrite "force-sync=$stamp" > /dev/null
  done
  for i in "${!names[@]}"; do
    name=${names[i]} before=${befores[i]}
    tries=0
    # a refresh after the annotation that ended Ready. One that failed is
    # retried (a store not ready yet when they were made, say): only a
    # minute of failures fails, with ESO's reason
    while :; do
      ready=$(es_field "$name" '{.status.conditions[?(@.type=="Ready")].status}')
      if [ "$ready" = True ] && [ "$(es_field "$name" '{.status.refreshTime}')" != "$before" ]; then break; fi
      tries=$((tries + 1))
      if [ $tries -ge 60 ]; then
        echo "$name: ${ready:-not synced yet}: $(es_field "$name" '{.status.conditions[?(@.type=="Ready")].message}')" >&2
        die "External Secrets Operator has not made $name from Infisical in a minute. Infisical without the values yet: task k8s:secrets:upload (FRESH=true for a new cluster). A store that is not ready (kubectl get secretstore -n $NS infisical): the INFISICAL_* values of .env, task k8s:infisical:auth. More: kubectl describe externalsecret -n $NS $name"
      fi
      sleep 1
    done
  done
  echo "the Secrets have Infisical's values"
}

# MySQL makes its users once, with the passwords of mysql-secret its first
# start had. A new mysql-secret reaches them here: signed in as root with the
# new password or, before MySQL has it, the one its pod started with, it sets
# every user's (root's too). Run it before MySQL restarts with the new
# Secret: the old root password is gone then.
# a password of mysql-secret, which the SQL below takes unquoted
db_password() {
  local value
  value=$(secret_value mysql-secret "$1")
  [[ $value =~ ^[A-Za-z0-9_]+$ ]] || die "mysql-secret: $1 has characters this script does not quote"
  printf '%s' "$value"
}

# mysql_as USER: runs the statements of its input in MySQL as USER, with the
# password on the input's first line; an empty line: root's password the pod
# started with. Nothing on a command line.
mysql_as() {
  kubectl exec -i -n "$NS" mysql-0 -c mysql -- sh -c \
    'IFS= read -r pw; [ -n "$pw" ] || pw=$MYSQL_ROOT_PASSWORD; MYSQL_PWD=$pw mysql -u"$0" -h 127.0.0.1 --batch --silent' "$1"
}

mysql_sync() {
  if ! kubectl get pod -n "$NS" mysql-0 > /dev/null 2>&1; then
    # its data may be there (k8s:delete keeps it), with users of other
    # passwords: mysql-check tells once MySQL runs
    echo "MySQL is not running: mysql-check checks its users' passwords once it does"
    return
  fi
  local sql root user
  root=$(db_password MYSQL_ROOT_PASSWORD)
  sql="ALTER USER IF EXISTS 'root'@'%' IDENTIFIED BY '$root'; ALTER USER IF EXISTS 'root'@'localhost' IDENTIFIED BY '$root';"
  for user in $SERVICES; do
    sql="$sql ALTER USER IF EXISTS '$user'@'%' IDENTIFIED BY '$(db_password "$(upper "$user")_DB_PASSWORD")';"
  done
  run() { mysql_as root; }
  if printf '%s\nSELECT 1;\n' "$root" | run > /dev/null 2>&1; then
    printf '%s\n%s\n' "$root" "$sql" | run
    echo "MySQL's users have mysql-secret's passwords"
  elif printf '\nSELECT 1;\n' | run > /dev/null 2>&1; then
    printf '\n%s\n' "$sql" | run
    echo "MySQL's users have mysql-secret's new passwords"
  else
    die "MySQL takes neither mysql-secret's root password nor the one its pod started with: the old password is lost (see docs/08-infrastructure.md#secrets)"
  fi
}

mysql_check() {
  local user pw refused=""
  for user in root $SERVICES; do
    if [ "$user" = root ]; then pw=$(db_password MYSQL_ROOT_PASSWORD); else pw=$(db_password "$(upper "$user")_DB_PASSWORD"); fi
    printf '%s\nSELECT 1;\n' "$pw" | mysql_as "$user" > /dev/null 2>&1 || refused="$refused $user"
  done
  [ -z "$refused" ] || die "MySQL refuses mysql-secret's passwords for:$refused. Its data has users of other passwords: mysql-secret changed while MySQL was not running, so nothing gave them the new ones. Put the old values back in Infisical (its version history of each secret), k8s:apply, then k8s:secrets:renew while MySQL runs (docs/08-infrastructure.md#secrets)"
  echo "MySQL takes mysql-secret's passwords"
}

# Before Infisical changes: what renew puts in place right after must work,
# or Infisical and the cluster would part (a new password Infisical has and
# MySQL's users do not)
renew_check() {
  local name
  for name in ${1:?usage: k8s-secrets.sh renew-check NAMES}; do
    kubectl get externalsecret -n "$NS" "$name" > /dev/null 2>&1 ||
      die "the cluster has no ExternalSecret $name to take the new values: k8s:apply first"
  done
  case " $1 " in
    *" mysql-secret "*)
      [ "$(kubectl get pod -n "$NS" mysql-0 -o jsonpath='{.status.containerStatuses[0].ready}' 2>/dev/null)" = true ] ||
        die "MySQL is not running: a new mysql-secret must reach its users while it runs (k8s:apply first)" ;;
  esac
}

# stamp SECRETS KIND/NAME...: the annotation slot-demo/secrets, a checksum of
# the Secrets' values. It changes only with them, so an apply that leaves the
# Secrets as they were keeps the pods. The manifests do not have it, so an
# apply keeps it.
stamp() {
  local secrets=$1 sum name workload
  shift
  sum=$(for name in $secrets; do kubectl get secret -n "$NS" "$name" -o jsonpath='{.data}'; echo; done | cksum | cut -d' ' -f1)
  for workload in "$@"; do
    # slot-demo/redis-secret: the annotation of releases before 12.6
    kubectl patch -n "$NS" "$workload" --type merge \
      -p "{\"spec\":{\"template\":{\"metadata\":{\"annotations\":{\"slot-demo/secrets\":\"$sum\",\"slot-demo/redis-secret\":null}}}}}" > /dev/null
  done
}

# app-secrets's files into a directory: the default one, made again, or one
# that is empty or new (never .secrets/, compose's own, say)
EXPORT_DIR=.task/k8s-secrets
export_secrets() {
  local dir=${1:?usage: k8s-secrets.sh export DIR} key value
  has_secret app-secrets || die "the cluster has no app-secrets"
  if [ "$dir" = "$EXPORT_DIR" ]; then
    rm -rf "$dir"
  elif [ -e "$dir" ] && [ -n "$(ls -A "$dir")" ]; then
    die "$dir is not empty: the files go into an empty or new directory ($EXPORT_DIR by default)"
  fi
  mkdir -p "$dir"
  # shellcheck disable=SC2016 # a Go template's variables, not the shell's
  while read -r key value; do
    printf '%s' "$value" | base64 -d > "$dir/$key"
  done < <(kubectl get secret -n "$NS" app-secrets -o go-template='{{range $k, $v := .data}}{{$k}} {{$v}}{{"\n"}}{{end}}')
  echo "app-secrets's files are in $dir"
}

case "${1:-}" in
  auth) infisical_auth ;;
  tidy) tidy ;;
  sync) sync "${2:-}" ;;
  mysql) mysql_sync ;;
  mysql-check) mysql_check ;;
  renew-check) renew_check "${2:-}" ;;
  stamp) shift; stamp "$@" ;;
  export) export_secrets "${2:-}" ;;
  *) die "usage: k8s-secrets.sh auth|tidy|sync [NAMES]|mysql|mysql-check|renew-check NAMES|stamp SECRETS KIND/NAME...|export DIR" ;;
esac
