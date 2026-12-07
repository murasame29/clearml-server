#!/usr/bin/env bash
# Usage: stack.sh <go|py> <up|down> [outdir]
# up   : starts the stack and writes startup seconds (data stores ready, API healthy) and image sizes to outdir.
# down : removes containers and volumes of that stack.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
kind=${1:?go|py}
action=${2:?up|down}
out=${3:-.}
case "$kind" in
  go) project=perfbase; file=$here/compose.go.yaml; api=http://127.0.0.1:38008 ;;
  py) project=perfbasepy; file=$here/compose.python.yaml; api=http://127.0.0.1:38018 ;;
  *) echo "unknown stack $kind" >&2; exit 2 ;;
esac
compose() { docker compose -p "$project" -f "$file" "$@"; }

case "$action" in
  up)
    mkdir -p "$out"
    compose build >&2
    compose pull --ignore-buildable >&2
    start=$(date +%s.%N)
    compose up -d >&2 &
    deadline=$(( SECONDS + ${WAIT_TIMEOUT:-300} ))
    until curl -fsS --max-time 5 "$api/debug.ping" >/dev/null 2>&1; do
      [ "$SECONDS" -lt "$deadline" ] || { echo "apiserver did not answer within ${WAIT_TIMEOUT:-300}s" >&2; exit 1; }
      sleep 0.2
    done
    end=$(date +%s.%N)
    wait
    echo "$(echo "$end - $start" | bc)" >"$out/startup_seconds_$kind.txt"
    # Load tests use the container IP: the docker-proxy on published ports resets connections when the
    # Python server closes every connection (see docs/performance/baseline.md).
    ip=$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$(compose ps -q apiserver)")
    echo "http://$ip:8008" >"$out/api_url_$kind.txt"
    echo "http://$ip:6060" >"$out/pprof_url_$kind.txt"
    for svc in apiserver fileserver webserver; do
      img=$(compose images "$svc" --format json | python3 -c 'import json,sys; d=json.load(sys.stdin); d=d[0] if isinstance(d,list) else d; print(d["Repository"]+":"+d["Tag"])')
      printf '%s %s content=%s disk=%s\n' "$svc" "$img" "$(docker image inspect -f '{{.Size}}' "$img")" "$(docker images --format '{{.Size}}' "$img")"
    done >"$out/image_sizes_$kind.txt"
    ;;
  down)
    compose down -v
    ;;
esac
