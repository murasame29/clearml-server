# API compatibility inventory

検証手順と最新の結果は [verification.md](verification.md) を参照。

`endpoint-matrix.md` and `endpoints.json` list every ClearML endpoint defined in
`apiserver/schema/services/*.conf`, with versions, authorize/roles/internal flags,
Python request/response model names, source files and Go implementation status.
Both files are generated. Do not edit them by hand.

## Update

```bash
python3 hack/api_inventory.py
```

Run it after changing a schema `.conf`, a Python `@endpoint`, or adding/removing a Go
endpoint registration. It needs only the Python 3 standard library and is deterministic
(sorted output, no timestamps).

## CI

```bash
python3 hack/api_inventory.py --check
```

Exits 1 and names the stale files when the committed outputs differ from a fresh run.

## How values are derived

- Flags: endpoint-level value, else the service `_default`, else `_api_defaults.conf`.
- Versions: keys of the form `N.M` under each endpoint.
- Models: `request_data_model` / `response_data_model` in the `@endpoint` decorator
  (parsed with `ast`). Per-version schema refs are in `endpoints.json`.
- Go status: `implemented` when a non-test `.go` file under `internal/` has the
  endpoint name (for example `"debug.ping"`) as a string literal; otherwise `missing`.
  It does not verify behavior.
