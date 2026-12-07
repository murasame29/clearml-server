#!/usr/bin/env bash
# Runs the official ClearML API tests (test/python-api) against SM_API_URL inside the reference image.
set -euo pipefail

dir=$(cd "$(dirname "$0")" && pwd)
image=${PY_IMAGE:-clearml/server:2.4.0}
: "${SM_API_URL:?set SM_API_URL, e.g. http://127.0.0.1:8008}"
# The tests user from config/default/apiserver/secure.conf (a fixed development credential).
key=${SM_API_KEY:-EGRTCO8JMSIGI6S39GTP43NFWXDQOW}
secret=${SM_API_SECRET:-LPEJbGJ6bK4tujQcmrD3i1dbMBDdwUwelVa-LG0K0FFmY9bzH_H0Sw}

docker run --rm --network "${DOCKER_NETWORK:-host}" \
  -e SM_API_URL -e "SM_API_KEY=$key" -e "SM_API_SECRET=$secret" \
  -e "CLEARML_MONGODB_SERVICE_HOST=${MONGO_HOST:-127.0.0.1}" -e "CLEARML_MONGODB_SERVICE_PORT=${MONGO_PORT:-27017}" \
  -e "CLEARML_ELASTIC_SERVICE_HOST=${ELASTIC_HOST:-127.0.0.1}" -e "CLEARML_ELASTIC_SERVICE_PORT=${ELASTIC_PORT:-9200}" \
  -e "CLEARML_REDIS_SERVICE_HOST=${REDIS_HOST:-127.0.0.1}" -e "CLEARML_REDIS_SERVICE_PORT=${REDIS_PORT:-6379}" \
  -e CLEARML__logging__handlers__text_file__filename=/dev/null \
  -v "$dir":/opt/clearml/apiserver/tests:ro \
  --entrypoint sh "$image" -c \
  'pip install -q --disable-pip-version-check pytest && cd /opt/clearml && PYTHONDONTWRITEBYTECODE=1 python3 -m pytest -q -p no:cacheprovider "$@"' sh "${@:-apiserver/tests/automated}"
