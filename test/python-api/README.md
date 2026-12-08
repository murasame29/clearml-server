# Official ClearML API tests

`automated/` and `api_client.py` are the API tests of the Python server (clearml/server 2.4.0). Only the tests of removed features (queues, workers, project workloads, enqueue and worker steps in `test_batch_operations`, `test_tags`, `test_tasks_edit` and `test_tasks_running`) are deleted. The tests
import helper modules of the Python server (`apiserver.config_repo`, `apiserver.apierrors`, `apiserver.database`,
`apiserver.es_factory`), so `run.sh` runs them inside the reference image `clearml/server:2.4.0` with this
directory mounted at `/opt/clearml/apiserver/tests`. The repository carries no Python helper code.

## Run

Start a Go stack (MongoDB, Elasticsearch and Redis ports must be reachable from the test container), then:

```sh
SM_API_URL=http://127.0.0.1:8008 test/python-api/run.sh                      # all tests
SM_API_URL=http://127.0.0.1:8008 test/python-api/run.sh apiserver/tests/automated/test_tags.py
```

Environment: `SM_API_URL` (required), `SM_API_KEY` / `SM_API_SECRET` (default: the tests user of
`config/default/apiserver/secure.conf`), `PY_IMAGE`, `DOCKER_NETWORK` (default `host`), `MONGO_HOST`/`MONGO_PORT`,
`ELASTIC_HOST`/`ELASTIC_PORT`, `REDIS_HOST`/`REDIS_PORT` (tests that read the databases directly use them).
The script installs pytest into the throwaway container and needs network access for that.

## Expected result

Against the Go stack (last full run before the queue and worker removal: 150 tests; 125 remain and the result was not re-measured): 5 environment-dependent errors (`test_project_aggregations`, 4 in `test_users`;
the reference server fails the same ones) and 2 skips. `test_subprojects.test_get_all_with_stats` can fail when the host clock steps backwards. See
`docs/compat/verification.md`.
