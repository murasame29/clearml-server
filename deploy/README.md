# Go stack の実行と Python stack との比較

## 前提

- `cmd/apiserver`, `cmd/fileserver`, `cmd/webserver`, `cmd/async-delete` が存在すること（Dockerfile と Makefile はこの名前でビルドする）。
- Python stack と同じホストパス（`/opt/clearml/...`）とポート（8008/8081/8080）を使うため、同時起動しない。
- コンテナは distroless の nonroot ユーザー（uid/gid 65532）で動く。`/opt/clearml/data/fileserver` と `/opt/clearml/logs` に書き込み権限が必要。
- 実行イメージは distroless のため、シェルやパッケージマネージャーは含まない。ヘルスチェックは `/usr/local/bin/healthprobe` を使う。

## 起動

```bash
sudo chown -R 65532:65532 /opt/clearml/data/fileserver /opt/clearml/logs
docker compose -f docker/compose.go.yaml up -d --build
```

uid 10001 で作成した既存の名前付きボリュームやホストディレクトリは、
起動前に `65532:65532` へ所有権を変更する。

Web UI の静的ファイルは `CLEARML_WEB_IMAGE`（既定 `clearml/server:2.4.0`）の `/usr/share/nginx/html` から取り込む。
webserver は非 root のため 8080 で待ち受け、ホスト側も `8080:8080`。

ローカルビルドは `make build`（`bin/` に出力）、検証は `make all`。

## Python stack との比較

1. Python stack を `docker compose -f docker/docker-compose.yml up -d` で起動し、同じ `/opt/clearml/data` を使うため結果を取得後に `down` する。
2. Go stack を起動し、同じリクエストを送って差分を見る。

```bash
for url in http://localhost:8008/debug.ping http://localhost:8008/server.info http://localhost:8081/ http://localhost:8080/; do
  curl -s -o /dev/null -w "%{http_code} $url\n" "$url"
done
curl -s http://localhost:8008/server.info
```

- API 応答は両 stack で JSON を保存し、`jq -S` で整形後に `diff` する。
- ClearML SDK の smoke test は `CLEARML_API_HOST=http://localhost:8008` を指して同じスクリプトを両 stack で実行する。
- 各 stack 起動後に `docker stats --no-stream` でメモリ使用量、`docker images` でイメージサイズを比較する。
