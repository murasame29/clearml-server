# Repository layout and data files

The server is written in Go. The Python implementation of clearml/server 2.4.0 was removed from this repository;
the `clearml/server:2.4.0` image is the reference side of every compatibility check.

| Path | Contents |
|---|---|
| `cmd/`, `internal/`, `pkg/` | Go servers (apiserver, fileserver, async-delete, webserver, healthprobe). Dependency rules: `docs/architecture/dependency-direction.md`. |
| `config/default/apiserver`, `config/default/fileserver` | Default HOCON configuration read at runtime (`CLEARML_DEFAULT_CONFIG_DIR`). The image installs them at `/opt/clearml/apiserver/config/default` and `/opt/clearml/fileserver/config/default`, as in the reference image. |
| `assets/elastic/index_templates` | Elasticsearch index and component templates applied at startup (image path `/opt/clearml/apiserver/elastic/index_templates`). |
| `assets/apierrors/errors.conf` | Error codes. `internal/model/apierr/codes.go` is generated from it with `go generate ./internal/model/apierr`, and a test fails on drift. |
| `assets/schema/services` | API schema (endpoints, versions, flags). Input of `hack/api_inventory.py`, which generates `docs/compat/endpoints.json` and `endpoint-matrix.md`. |
| `test/compat` | Differential tests against the reference image. |
| `test/python-api` | Official Python API tests, run inside the reference image against the Go stack. |
| `test/upgrade` | Startup and upgrade checks on databases prepared by the reference image. |
| `web/` | React web UI. |

These data files moved out of `apiserver/` and `fileserver/` so the Go build does not depend on Python package paths.

## Licensing of imported files

`apiserver/LICENSE` was removed with the Python sources. `config/default/**`, `assets/**` and `test/python-api/**` were taken from ClearML Inc.'s `clearml-server` and remain under the Server Side Public License v1 (copyright 2025 ClearML Inc.), the same license as the root `LICENSE`.
