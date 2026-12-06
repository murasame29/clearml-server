#!/bin/bash
# OpenSearch checks on the awsmock stack (profile opensearch); see docs/aws/local-verification.md.
#   test/awsmock/opensearch.sh test [image]     SigV4 and IRSA integration tests (opensearch_test.go)
#   test/awsmock/opensearch.sh compat [image]   differential compat against the Python 2.4.0 reference
#   test/awsmock/opensearch.sh e2e [image]      Playwright Web E2E on example data
#   test/awsmock/opensearch.sh down             remove the stack and its volumes
# AWSMOCK_PROJECT renames the compose project, AWSMOCK_COMPOSE_OVERRIDE adds a compose file (for example to move host ports).
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
project=${AWSMOCK_PROJECT:-awsiam}
compose=(docker compose -p "$project" -f "$root/test/awsmock/compose.yaml")
[ -n "${AWSMOCK_COMPOSE_OVERRIDE:-}" ] && compose+=(-f "$AWSMOCK_COMPOSE_OVERRIDE")
compose+=(--profile opensearch)
mode=${1:?usage: opensearch.sh test|compat|e2e|down [opensearch-image]}
export OPENSEARCH_IMAGE=${2:-opensearchproject/opensearch:2}
logdir=${AWSMOCK_LOGDIR:-$(mktemp -d)}
gitdir=$(git -C "$root" rev-parse --path-format=absolute --git-common-dir)

# The shared module cache keeps repeated runs fast; the git dir is mounted for the VCS stamping in go commands.
gorun() {
  docker run --rm --network "${project}_mock" -v "$root":/src -v "$gitdir":"$gitdir":ro -v clearml-go-modcache:/go/pkg/mod -w /src "$@"
}

fresh_stack() {
  "${compose[@]}" down -v
  "${compose[@]}" up -d --build --wait --wait-timeout 900
}

case $mode in
down) "${compose[@]}" down -v ;;
test)
  export PRE_POPULATE=false
  fresh_stack
  gorun -e AWSMOCK_REQUIRE_OPENSEARCH=1 -v "${project}_ca:/ca:ro" golang:1.27.4 go test -tags awsmock -count=1 -v -run OpenSearch ./test/awsmock/ ;;
compat)
  export PRE_POPULATE=false
  # The Python reference sometimes rejects a fresh token as "not yet valid (iat)"; retry on a clean stack.
  for attempt in 1 2 3 4 5; do
    fresh_stack
    if gorun -e COMPAT_REFERENCE_URL=http://apiserver-ref:8008 -e COMPAT_CANDIDATE_URL=http://apiserver-os:8008 \
      -e COMPAT_ACCESS_KEY=EGRTCO8JMSIGI6S39GTP43NFWXDQOW \
      -e COMPAT_SECRET_KEY=LPEJbGJ6bK4tujQcmrD3i1dbMBDdwUwelVa-LG0K0FFmY9bzH_H0Sw \
      golang:1.27.4 go test -tags integration -count=1 -timeout 30m ./test/compat/ >"$logdir/compat-$attempt.log" 2>&1; then
      tail -3 "$logdir/compat-$attempt.log"
      echo "compat passed on attempt $attempt"; exit 0
    fi
    echo "attempt $attempt failed; see $logdir/compat-$attempt.log" >&2
  done
  exit 1 ;;
e2e)
  export PRE_POPULATE=true
  fresh_stack
  # Sharing the web container's network makes the page origin localhost, a secure context: the app needs crypto.subtle and the clipboard.
  docker run --rm --network "container:$("${compose[@]}" ps -q web-os)" -v "$root/web":/web -w /web -e CI=1 -e E2E_BASE_URL=http://localhost:8080 -e E2E_API_URL=http://apiserver-os:8008 \
    node:24 sh -c 'npm ci --no-audit --no-fund && npx playwright install --with-deps chromium && npm run test:e2e' ;;
*) echo "unknown mode $mode" >&2; exit 2 ;;
esac
