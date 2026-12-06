# Differential compatibility harness

Sends identical HTTP requests to the Python reference server and the Go candidate, normalizes IDs, timestamps and tokens, then compares status, `Content-Type`, and JSON structure and values (JSON lines supported). Mismatches print as `[case] body.path: reference=... candidate=...`.

## Run

Start both servers, then from the repository root:

```sh
COMPAT_REFERENCE_URL=http://localhost:8008 \
COMPAT_CANDIDATE_URL=http://localhost:18008 \
go test -tags integration -count=1 -v ./test/compat/...
```

`go test ./...` without the tag runs only offline unit tests (httptest servers); no external services are needed.

## Deletion side effects

`TestDeletionSideEffects` runs delete and reset scenarios (`deletion.go`) and compares the `url_to_delete` rows (urls, count, type, storage_type) each server left behind. It needs MongoDB access and the fileserver base URL that is in each server's `url_prefixes`:

```sh
COMPAT_REFERENCE_MONGO_URI=mongodb://localhost:27017 COMPAT_CANDIDATE_MONGO_URI=mongodb://localhost:27018 \
COMPAT_REFERENCE_FILES_URL=http://localhost:8081 COMPAT_CANDIDATE_FILES_URL=http://localhost:18081 \
go test -tags integration -count=1 -run TestDeletionSideEffects ./test/compat/...
```

The test is skipped when these variables are unset.

## Add a case

Append to `SeedCases` in `cases.go`. Fields: `Method`, `Path` (sent verbatim), `Headers`, `Cookies`, `Body` or `RawBody`, `IgnorePaths` (dotted, e.g. `meta.trx`), `CompareHeaders`, and `After` (follow-up requests that verify side effects, run in order on both servers).

## Normalization

UUID/32-hex strings become `<ID>`; ISO timestamps and epoch values under time-like keys become `<TIME>`; values under token/secret/cookie/authorization keys become `<TOKEN>`. Extend `Normalize` in `compat.go`.
