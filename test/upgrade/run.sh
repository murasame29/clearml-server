#!/usr/bin/env bash
# Startup and upgrade checks for the Go apiserver. See README.md.
# Usage: GO_IMAGE=<apiserver image> test/upgrade/run.sh [scenario...]
set -uo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
GO_IMAGE=${GO_IMAGE:?set GO_IMAGE to the Go apiserver image}
PY_IMAGE=${PY_IMAGE:-clearml/server:2.4.0}
P=upg$$
NET=$P-net
PY_PORT=${PY_PORT:-39008}
GO_PORT=${GO_PORT:-39009}
KEY=EXTRAKEY123456789012
SECRET=EXTRASECRET1234567890123456789012345678901234567890
PREPOP="-e CLEARML__apiserver__pre_populate__enabled=true -e CLEARML__apiserver__pre_populate__zip_files=/opt/clearml/db-pre-populate -e CLEARML__apiserver__pre_populate__artifacts_path=/tmp/artifacts"
failures=0
containers=()

log() { echo "[upgrade] $*"; }
fail() { echo "[upgrade] FAIL: $*" >&2; failures=$((failures + 1)); }
check() { # description, condition result (0 = ok)
  if [ "$2" -eq 0 ]; then log "ok: $1"; else fail "$1"; fi
}

run() { # name, args...
  local name=$P-$1
  shift
  docker run -d --name "$name" --network "$NET" "$@" > /dev/null
  containers+=("$name")
}

remove_containers() { # keeps the shared elasticsearch
  local c keep=()
  for c in "${containers[@]}"; do
    if [ "$c" = "$P-es" ]; then keep+=("$c"); continue; fi
    docker stop -t 2 "$c" > /dev/null 2>&1 || true
    docker rm "$c" > /dev/null 2>&1 || true
  done
  containers=("${keep[@]}")
}

cleanup() {
  for c in "${containers[@]}"; do
    docker stop -t 2 "$c" > /dev/null 2>&1 || true
    docker rm "$c" > /dev/null 2>&1 || true
  done
  docker network rm "$NET" > /dev/null 2>&1 || true
}
trap cleanup EXIT

mongo_eval() { docker exec "$P-mongo-$1" mongosh --quiet --eval "$2"; }

wait_for() { # description, timeout seconds, command...
  local what=$1 limit=$2
  shift 2
  for _ in $(seq "$limit"); do
    if "$@" > /dev/null 2>&1; then return 0; fi
    sleep 1
  done
  fail "timeout waiting for $what"
  return 1
}

mongo_ready() { mongo_eval "$1" 'db.adminCommand("ping").ok'; }
ping_ok() { curl -fsS -m 3 "http://127.0.0.1:$1/debug.ping"; }
login_code() { curl -s -m 200 -o /dev/null -w '%{http_code}' -u "$KEY:$SECRET" -X POST "http://127.0.0.1:$1/auth.login"; }

start_infra() {
  docker network create "$NET" > /dev/null
  run es -e discovery.type=single-node -e xpack.security.enabled=false -e ES_JAVA_OPTS="-Xms512m -Xmx512m" \
    -e cluster.routing.allocation.disk.threshold_enabled=false elasticsearch:8.19.9
  wait_for elasticsearch 180 docker exec "$P-es" curl -fs http://127.0.0.1:9200/_cluster/health
}

new_db() { # suffix: starts a mongo and a redis named mongo-<suffix> / redis-<suffix>
  run "mongo-$1" mongo:8.0.15
  run "redis-$1" redis:8.2.3
  wait_for "mongo-$1" 60 mongo_ready "$1"
}

backend_env() { # suffix
  echo "-e CLEARML_ELASTIC_SERVICE_HOST=$P-es -e CLEARML_MONGODB_SERVICE_HOST=$P-mongo-$1 -e CLEARML_REDIS_SERVICE_HOST=$P-redis-$1 -e CLEARML_SERVER_DEPLOYMENT_TYPE=linux -e CLEARML_SERVER_VERSION=2.4.0"
}

start_python() { # name, db suffix, host port
  # shellcheck disable=SC2046
  run "$1" -p "127.0.0.1:$3:8008" -v "$HERE/conf:/opt/clearml/config:ro" $(backend_env "$2") $PREPOP "$PY_IMAGE" apiserver
}

start_go() { # name, db suffix, host port or "none", extra docker args...
  local name=$1 suffix=$2 port=$3
  shift 3
  local publish=()
  if [ "$port" != none ]; then publish=(-p "127.0.0.1:$port:8008"); fi
  # shellcheck disable=SC2046
  run "$name" "${publish[@]}" -v "$HERE/conf:/opt/clearml/config:ro" $(backend_env "$suffix") "$@" "$GO_IMAGE"
}

users_summary() { # mongo suffix
  mongo_eval "$1" 'db.getSiblingDB("auth").user.find({},{name:1,role:1,"credentials.key":1}).sort({_id:1}).forEach(d=>print(JSON.stringify(d)))'
}

# Python initializes a database, the data is copied to an empty Mongo, and the Go server takes over.
scenario_switchover() {
  log "scenario: switch from a Python-initialized database"
  new_db py
  new_db go
  start_python python py "$PY_PORT"
  wait_for "python apiserver" 400 ping_ok "$PY_PORT" || return 0
  local before
  before=$(users_summary py)

  docker exec "$P-mongo-py" mongodump --archive=/tmp/dump.archive --quiet
  local dump
  dump=$(mktemp)
  docker cp "$P-mongo-py:/tmp/dump.archive" "$dump"
  docker cp "$dump" "$P-mongo-go:/tmp/dump.archive"
  rm -f "$dump"
  docker exec "$P-mongo-go" mongorestore --archive=/tmp/dump.archive --quiet

  start_go go-switch go "$GO_PORT"
  wait_for "go apiserver on the Python database" 120 ping_ok "$GO_PORT" || {
    docker logs "$P-go-switch" 2>&1 | tail -20 >&2
    return 0
  }
  check "go starts on a Python-initialized database" 0

  local after logs
  after=$(users_summary go)
  [ "$before" = "$after" ]
  check "users and credentials from Python survive the first Go start" $?
  [ "$(login_code "$GO_PORT")" = 200 ]
  check "login with a secure.conf credential works on Go" $?
  logs=$(docker logs "$P-go-switch" 2>&1)
  ! grep -q "removing user" <<< "$logs"
  check "no configured user is removed" $?
  ! grep -q "@example.com" <<< "$logs"
  check "logs do not contain user emails" $?

  local idx
  idx=$(mongo_eval go 'db.getSiblingDB("backend").task.getIndexes().filter(i=>i.name=="company_1_project_1").length')
  [ "$idx" = 1 ]
  check "task index company_1_project_1 is kept" $?
  local py_idx go_idx
  py_idx=$(index_names py)
  go_idx=$(index_names go)
  # Python creates the url_to_delete indexes lazily, so Go may hold more. Go no longer manages storage_settings.
  local missing
  missing=$(comm -23 <(echo "$py_idx") <(echo "$go_idx") | grep -v '^backend\.storage_settings\.' || true)
  [ -z "$missing" ]
  check "no Python index is missing after the Go start${missing:+: $missing}" $?
}

index_names() { # mongo suffix
  mongo_eval "$1" 'for (const d of ["backend","auth"]) { const db0 = db.getSiblingDB(d); for (const c of db0.getCollectionNames().sort()) { for (const i of db0.getCollection(c).getIndexes()) print(d+"."+c+"."+i.name) } }' | sort
}

# Three replicas start together on an empty database.
scenario_concurrent() {
  log "scenario: three replicas on an empty database"
  new_db rep
  local i
  for i in 1 2 3; do
    # shellcheck disable=SC2086
    start_go "rep$i" rep none $PREPOP &
  done
  wait
  sleep 45
  local up=0 populated=0 logs
  for i in 1 2 3; do
    if [ "$(docker inspect -f '{{.State.Running}} {{.RestartCount}}' "$P-rep$i")" = "true 0" ]; then up=$((up + 1)); fi
    logs=$(docker logs "$P-rep$i" 2>&1)
    if grep -q "pre-populating" <<< "$logs"; then populated=$((populated + 1)); fi
  done
  [ "$up" = 3 ]
  check "all three replicas are running without restarts" $?
  [ "$(mongo_eval rep 'db.getSiblingDB("backend").queue.countDocuments({name:"default"})')" = 1 ]
  check "exactly one default queue" $?
  [ "$populated" = 1 ]
  check "pre-populate runs on exactly one replica" $?
}

# The lock key must match the Python server so that mixed replicas exclude each other.
scenario_lock_key() {
  log "scenario: init lock key"
  new_db lock
  start_python lockpy lock "$PY_PORT"
  wait_for "python apiserver" 400 ping_ok "$PY_PORT" || return 0
  local want
  want="dist_lock_$(docker exec -w /opt/clearml "$P-lockpy" python3 -c 'from apiserver.database import db; from apiserver.server_init.app_sequence import AppSequence as A; db.initialize(); print(A._get_db_instance_key())' 2>/dev/null | tail -1)"
  docker stop -t 2 "$P-lockpy" > /dev/null
  docker exec "$P-redis-lock" redis-cli set "$want" held-by-test EX 300 > /dev/null
  start_go lockgo lock none
  sleep 15
  ! docker logs "$P-lockgo" 2>&1 | grep -q "starting API server"
  check "go waits while the python lock key is held" $?
  docker exec "$P-redis-lock" redis-cli del "$want" > /dev/null
  wait_for "go starts after the lock is released" 120 sh -c "docker logs $P-lockgo 2>&1 | grep -q 'starting API server'"
}

# A MongoDB outage must surface as a server error, not as invalid credentials.
scenario_mongo_down() {
  log "scenario: MongoDB paused"
  new_db down
  start_go godown down "$GO_PORT"
  wait_for "go apiserver" 120 ping_ok "$GO_PORT" || return 0
  local token
  token=$(curl -s -u "$KEY:$SECRET" -X POST "http://127.0.0.1:$GO_PORT/auth.login" | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
  docker pause "$P-mongo-down" > /dev/null
  [ "$(login_code "$GO_PORT")" = 500 ]
  check "auth.login returns 500 while MongoDB is unavailable" $?
  local code
  code=$(curl -s -m 200 -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $token" -H 'Content-Type: application/json' \
    -X POST -d '{}' "http://127.0.0.1:$GO_PORT/tasks.get_all_ex")
  [ "$code" = 500 ]
  check "tasks.get_all_ex returns 500 while MongoDB is unavailable" $?
  docker unpause "$P-mongo-down" > /dev/null
}

main() {
  local scenarios=("$@")
  if [ ${#scenarios[@]} -eq 0 ]; then scenarios=(switchover concurrent lock_key mongo_down); fi
  start_infra
  for s in "${scenarios[@]}"; do
    "scenario_$s"
    remove_containers
  done
  if [ "$failures" -gt 0 ]; then
    echo "[upgrade] $failures check(s) failed" >&2
    exit 1
  fi
  log "all checks passed"
}

main "$@"
