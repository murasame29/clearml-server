# Trivy スキャン

## CI

`.github/workflows/trivy.yml` が次を検査し、`MEDIUM` 以上の検出で失敗する。

- リポジトリの依存関係 (`trivy fs --scanners vuln`)
- Dockerfile の設定 (`trivy config`)
- `docker/Dockerfile.server` の各実行イメージ (`apiserver`, `fileserver`, `webserver`, `async-delete`)

## 修正済みの検出

### 依存関係

- `apiserver/requirements.txt` の `pymongo` を 4.15 から 4.18.3 へ更新した。
  - CVE-2026-88029, CVE-2026-96747, CVE-2026-96748, CVE-2026-96749, CVE-2026-106435

### 実行イメージ

- `docker/Dockerfile.server` のベースイメージで `apk upgrade` を実行し、
  Alpine の `busybox`, `libcrypto3`, `libssl3`, `ssl_client`, `zlib` を更新した。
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
| `clearml-go/webserver:trivy` | `trivy image` | 0 |
| `clearml-go/async-delete:trivy` | `trivy image` | 0 |

## 既知の別問題

`docker/build/Dockerfile` の web UI ビルドは、upstream `clearml-web` が
`package-lock.json` を持たず `npm ci` が失敗する。`pnpm-lock.yaml` へ移行した
upstream の変更に、このレガシービルドスクリプトが未対応なためである。
Go 版の実行イメージは `docker/Dockerfile.server` でビルドしており、この影響を受けない。