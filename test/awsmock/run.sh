#!/bin/sh
# Runs the awsmock end-to-end tests inside a Go container on the mock stack's network.
# Start the stack first: docker compose -f test/awsmock/compose.yaml up -d --build
# Extra arguments go to `go test`, for example: test/awsmock/run.sh -run TestMongoIAMLogin
set -eu
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
GIT_DIR=$(git -C "$ROOT" rev-parse --git-common-dir)
case "$GIT_DIR" in /*) ;; *) GIT_DIR="$ROOT/$GIT_DIR" ;; esac
P=${AWSMOCK_PROJECT:-awsiam}
exec docker run --rm --network "${P}_mock" \
  -v "$ROOT":/src -v "$GIT_DIR":"$GIT_DIR":ro \
  -v "${P}_ca":/ca:ro -v clearml-go-modcache:/go/pkg/mod \
  -w /src golang:1.27.4 \
  go test -tags awsmock -count=1 -v ./test/awsmock/ "$@"
