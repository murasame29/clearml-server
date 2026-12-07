# Performance measurement

Seeds a ClearML server with benchmark data, drives the main API calls, samples container CPU and memory, and collects pprof profiles. Procedure, environment and results: `docs/performance/baseline.md`.

- `cmd/perfctl`: `seed`, `load`, `resources`, `report` subcommands.
- `compose.go.yaml` / `compose.python.yaml`: stacks for this repository and for `clearml/server:2.4.0` (projects `perfbase` and `perfbasepy`, host ports 38000-38099).
- `stack.sh`: start/stop a stack and record startup time and image sizes.
- `run.sh`: the whole sequence for one stack. `RESUME=1` skips setup.

The frontend measurements live in `web/perf/` (`npm run perf:bundle`, `npm run perf:pages`).

## Prerequisites

- Linux with Docker using cgroup v2 and the systemd cgroup driver: `perfctl resources` reads `/sys/fs/cgroup/system.slice/docker-<id>.scope`. When that directory is missing it stops with an error instead of writing empty CSVs.
- `curl`, `bc`, `python3` for the scripts; Go 1.27 to build `perfctl`.
- Credentials default to the stock server's demo keys. For another server pass `-access-key` / `-secret-key` or set `PERFCTL_ACCESS_KEY` / `PERFCTL_SECRET_KEY`.
- `run.sh` repeats every scenario `REPS` times (default 3) and records the median and the rps min/max. `WAIT_TIMEOUT` (seconds, default 300) bounds the waits for the API.
