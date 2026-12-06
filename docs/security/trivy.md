# Trivy スキャン

## CI

`.github/workflows/trivy.yml` が次を検査し、`MEDIUM` 以上の検出で失敗する。

- リポジトリの依存関係 (`trivy fs --scanners vuln`)
- Dockerfile の設定 (`trivy config`)
- `docker/Dockerfile.server` の各実行イメージ (`apiserver`, `fileserver`, `async-delete`)
- `web/Dockerfile` の Web UI 実行イメージ (`web`)

`push` / `pull_request` に加えて毎週月曜 03:00 UTC に実行する。trivy-action に渡す Trivy は、下記の検証版 `v0.77.0` に固定している。

## 修正済みの検出

### 依存関係

- `apiserver/requirements.txt` の `pymongo` を 4.15 から 4.18.3 へ更新した。
  - CVE-2026-88029, CVE-2026-96747, CVE-2026-96748, CVE-2026-96749, CVE-2026-106435

### 実行イメージ

- 実行イメージは `gcr.io/distroless/static-debian12:nonroot` に移行し、
  UID/GID 65532 の rootless コンテナにした。シェルとパッケージマネージャーを含まない。
- Web UI は `nginx:1.31-alpine` を `apk upgrade` した上で UID/GID 65532 で実行する。
- Go イメージのヘルスチェックは distroless 内に持ち込んだ `/usr/local/bin/healthprobe` で実行する。
- `clearml/server` のデータイメージ参照を `latest` から `2.4.0` に固定した。

### Dockerfile 設定

- `docker/Dockerfile.server`: `clearml/server:latest` の使用をやめた。
- `docker/build/Dockerfile`: builder を `node` ユーザーで実行し、
  `apt-get install` に `--no-install-recommends` を付けた。
- `final_image_preparation.sh`: `apt-get install` に `--no-install-recommends` を付けた。

## 検証

`aquasec/trivy:0.77.0` で次を確認した。

| 対象 | スキャン | MEDIUM 以上 |
|---|---|---|
| リポジトリ | `trivy fs --scanners vuln` | 0 |
| Dockerfile | `trivy config` | 0 |
| `clearml-go/apiserver:trivy` | `trivy image` | 0 |
| `clearml-go/fileserver:trivy` | `trivy image` | 0 |
| `clearml-go/web:trivy` | `trivy image` | 0 |
| `clearml-go/async-delete:trivy` | `trivy image` | 0 |

## rootless / distroless の検証

- Go 3 イメージと Web UI 1 イメージを `USER 65532:65532` で起動し、`docker top` で UID 65532 を確認した。
- `docker compose` で新規ボリュームから起動し、API / fileserver / async-delete は
  `healthprobe`、Web UI は nginx の `/healthz` でヘルスチェックが成功することを確認した。
- 新規 DB に対する pre-populate と Python 公式 API テストを実行し、
  failure 0、環境依存エラー 5 件、skip 2 件を確認した。
- 新規 DB で不足していた MongoDB / auth のインデックス作成を追加し、
  `project` の名前一意制約など Python 版と同じ制約が働くことを確認した。

## 既知の別問題

`docker/build/Dockerfile` の web UI ビルドは、upstream `clearml-web` が
`package-lock.json` を持たず `npm ci` が失敗する。`pnpm-lock.yaml` へ移行した
upstream の変更に、このレガシービルドスクリプトが未対応なためである。
Go 版の実行イメージは `docker/Dockerfile.server` でビルドしており、この影響を受けない。