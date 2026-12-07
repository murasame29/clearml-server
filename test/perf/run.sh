#!/usr/bin/env bash
# Usage: run.sh <go|py> <outdir>
# Starts a fresh stack, seeds it, and records startup, idle/loaded resources, API latency and profiles.
# Needs: docker, a built perfctl (PERFCTL, default ./perfctl), curl, bc. Tune with TASKS, DURATION, WARMUP, CONC,
# REPS (repetitions per scenario; results hold the median and rps min/max) and WAIT_TIMEOUT (seconds, default 300).
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
kind=${1:?go|py}
out=$(mkdir -p "${2:?outdir}" && cd "$2" && pwd)
perfctl=${PERFCTL:-./perfctl}
duration=${DURATION:-20s}
warmup=${WARMUP:-3s}
conc=${CONC:-1,16}
reps=${REPS:-3}
wait_timeout=${WAIT_TIMEOUT:-300}
project=perfbase; [ "$kind" = py ] && project=perfbasepy

# RESUME=1 skips setup and measures an already seeded stack (api_url_<kind>.txt must be current).
if [ -z "${RESUME:-}" ]; then
"$here/stack.sh" "$kind" down >&2 || true
"$here/stack.sh" "$kind" up "$out"
api=$(cat "$out/api_url_$kind.txt")

# Idle resources (30s after a 20s settle).
sleep 20
"$perfctl" resources -project "$project" -duration 30s -out "$out/resources_idle_$kind.csv"

start=$(date +%s)
"$perfctl" seed -url "$api" -out "$out/manifest_$kind.json" -tasks "${TASKS:-10000}" | tee "$out/seed_$kind.log"
echo "$(( $(date +%s) - start ))" >"$out/seed_seconds_$kind.txt"

# Restart time with data: from `docker restart` of the API container until debug.ping answers.
cid=$(docker ps -q --filter "label=com.docker.compose.project=$project" --filter "label=com.docker.compose.service=apiserver")
t0=$(date +%s.%N)
docker restart "$cid" >/dev/null
# The container IP changes on restart, so resolve it again while polling.
deadline=$(( SECONDS + wait_timeout ))
until api="http://$(docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$cid"):8008" && curl -fsS --max-time 5 "$api/debug.ping" >/dev/null 2>&1; do
  [ "$SECONDS" -lt "$deadline" ] || { echo "apiserver did not answer within ${wait_timeout}s" >&2; exit 1; }
  sleep 0.2
done
echo "$(echo "$(date +%s.%N) - $t0" | bc)" >"$out/restart_seconds_$kind.txt"
echo "$api" >"$out/api_url_$kind.txt"
echo "${api%:8008}:6060" >"$out/pprof_url_$kind.txt"
sleep 10

fi
api=$(cat "$out/api_url_$kind.txt")
pprof_args=()
if [ "$kind" = go ]; then pprof_args=(-profile-dir "$out/profiles_$kind" -pprof-url "$(cat "$out/pprof_url_$kind.txt")"); fi
sleep 10

# Loaded run: the sampler covers every scenario window plus the settle time.
secs=$("$perfctl" load -estimate -duration "$duration" -warmup "$warmup" -concurrency "$conc" -reps "$reps")
"$perfctl" resources -project "$project" -duration "${secs}s" -out "$out/resources_load_$kind.csv" &
sampler=$!
"$perfctl" load -url "$api" -manifest "$out/manifest_$kind.json" -out "$out/load_$kind.json" \
  -duration "$duration" -warmup "$warmup" -concurrency "$conc" -reps "$reps" "${pprof_args[@]}" | tee "$out/load_$kind.log"
wait "$sampler"
"$perfctl" resources -project "$project" -duration 20s -out "$out/resources_after_$kind.csv"
"$perfctl" resources -summary "$out/resources_load_$kind.csv" -results "$out/load_$kind.json" >"$out/resources_by_scenario_$kind.md"
echo "done: $out"
