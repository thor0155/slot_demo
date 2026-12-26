#!/usr/bin/env bash
# The slot-demo namespace's Secrets on Kubernetes, which External Secrets
# Operator makes from Infisical (deploy/bootstrap/overlays/local/secrets/,
# docs/08-infrastructure.md#secrets). The k8s tasks run it:
#
#   tidy     removes the copy of their values that kubectl apply kept in an
#            annotation of the Secrets of releases before Infisical (ESO takes
#            them over as they are, annotation and all)
#   sync     has ESO read every ExternalSecret's values from Infisical again
#            (they sync on a change only, refreshPolicy OnChange) and waits
#            until it has; NAMES to sync only those
#   mysql    gives MySQL's users the passwords of mysql-secret, before a new
#            one restarts MySQL (its users keep those they were created with)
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
  stamp=$(date +%s)
  # each one's last refresh (macOS's bash 3 has no associative arrays)
  for i in "${!names[@]}"; do
    befores[i]=$(es_field "${names[i]}" '{.status.refreshTime}')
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
mysql_sync() {
  kubectl get pod -n "$NS" mysql-0 > /dev/null 2>&1 || { echo "MySQL is not running: it makes its users with mysql-secret's passwords when it first starts"; return; }
  local sql root value user
  root=$(secret_value mysql-secret MYSQL_ROOT_PASSWORD)
  [[ $root =~ ^[A-Za-z0-9_]+$ ]] || die "mysql-secret: MYSQL_ROOT_PASSWORD has characters this script does not quote"
  sql="ALTER USER IF EXISTS 'root'@'%' IDENTIFIED BY '$root'; ALTER USER IF EXISTS 'root'@'localhost' IDENTIFIED BY '$root';"
  for user in $SERVICES; do
    value=$(secret_value mysql-secret "$(upper "$user")_DB_PASSWORD")
    [[ $value =~ ^[A-Za-z0-9_]+$ ]] || die "mysql-secret: $(upper "$user")_DB_PASSWORD has characters this script does not quote"
    sql="$sql ALTER USER IF EXISTS '$user'@'%' IDENTIFIED BY '$value';"
  done
  # the password on the first line of the input, the statements after it; an
  # empty line: the one the pod started with. Nothing on a command line.
  run() {
    kubectl exec -i -n "$NS" mysql-0 -c mysql -- sh -c \
      'IFS= read -r pw; [ -n "$pw" ] || pw=$MYSQL_ROOT_PASSWORD; MYSQL_PWD=$pw mysql -uroot -h 127.0.0.1 --batch --silent'
  }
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

# app-secrets's files into a directory
export_secrets() {
  local dir=${1:?usage: k8s-secrets.sh export DIR} key value
  has_secret app-secrets || die "the cluster has no app-secrets"
  rm -rf "$dir"
  mkdir -p "$dir"
  # shellcheck disable=SC2016 # a Go template's variables, not the shell's
  while read -r key value; do
    printf '%s' "$value" | base64 -d > "$dir/$key"
  done < <(kubectl get secret -n "$NS" app-secrets -o go-template='{{range $k, $v := .data}}{{$k}} {{$v}}{{"\n"}}{{end}}')
  echo "app-secrets's files are in $dir"
}

case "${1:-}" in
  tidy) tidy ;;
  sync) sync "${2:-}" ;;
  mysql) mysql_sync ;;
  stamp) shift; stamp "$@" ;;
  export) export_secrets "${2:-}" ;;
  *) die "usage: k8s-secrets.sh tidy|sync [NAMES]|mysql|stamp SECRETS KIND/NAME...|export DIR" ;;
esac
