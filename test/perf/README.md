# Performance measurement

Seeds a ClearML server with benchmark data, drives the main API calls, samples container CPU and memory, and collects pprof profiles. Procedure, environment and results: `docs/performance/baseline.md`.

- `cmd/perfctl`: `seed`, `load`, `resources`, `report` subcommands.
- `compose.go.yaml` / `compose.python.yaml`: stacks for this repository and for `clearml/server:2.4.0` (projects `perfbase` and `perfbasepy`, host ports 38000-38099).
- `stack.sh`: start/stop a stack and record startup time and image sizes.
- `run.sh`: the whole sequence for one stack. `RESUME=1` skips setup.

The frontend measurements live in `web/perf/` (`npm run perf:bundle`, `npm run perf:pages`).
