# Startup and upgrade checks

Runs the Go apiserver image against databases prepared by the Python reference image (`clearml/server:2.4.0`) with Docker. Each scenario uses its own MongoDB and Redis; the checks fail the script with a non-zero exit code.

```sh
docker build -f docker/Dockerfile.server --target apiserver -t clearml-go/apiserver:ci .
GO_IMAGE=clearml-go/apiserver:ci test/upgrade/run.sh [switchover|concurrent|lock_key|mongo_down]
```

| Scenario | Checks |
|---|---|
| `switchover` | A database initialized and pre-populated by Python is copied to an empty MongoDB and Go starts on it. Users and credentials from `conf/apiserver.conf` (fixed users) and `conf/secure.conf` survive, login works, logs hold no email, no Python index is missing. |
| `concurrent` | Three replicas start together on an empty database: all stay up, one default queue exists, pre-populate runs once. |
| `lock_key` | Go waits while the Redis key held by the Python server (`dist_lock_db_init_<md5>`) is set. |
| `mongo_down` | With MongoDB paused, `auth.login` and `tasks.get_all_ex` return 500, not 401. |

Environment: `GO_IMAGE` (required), `PY_IMAGE`, `PY_PORT`, `GO_PORT`. Ports bind to 127.0.0.1. Containers and the network are removed on exit.
