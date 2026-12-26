# Go stack の実行と参照実装（clearml/server イメージ）との比較

## 前提

- `cmd/apiserver`, `cmd/fileserver`, `cmd/async-delete` が存在すること。
- Web UI は `web/` の React アプリを `web/Dockerfile` でビルドし、nginx の別コンテナとして配信する。
- Python stack と同じホストパス（`/opt/clearml/...`）とポート（8008/8081/8080）を使うため、同時起動しない。
- Go 実行イメージは distroless の nonroot ユーザー（uid/gid 65532）で動く。
  `/opt/clearml/data/fileserver` と `/opt/clearml/logs` に書き込み権限が必要。
- Web UI の nginx イメージも UID/GID 65532 の非 root ユーザーで動作する。

## 起動

```bash
sudo chown -R 65532:65532 /opt/clearml/data/fileserver /opt/clearml/logs
docker compose -f docker/compose.go.yaml up -d --build
```

uid 10001 で作成した既存の名前付きボリュームやホストディレクトリは、
起動前に `65532:65532` へ所有権を変更する。

既存データは Python stack（root）が作ったものである。Python と Go を交互に起動する場合は、
Go の起動前に毎回 `chown -R 65532:65532` をやり直す。Python は root で動くため、書き込んだファイルの所有者が戻る。

以前の Go ビルドで初期化した DB では、初回起動時に Python と定義が違うインデックスを作り直す。
作り直しは初期化ロック（`apiserver.db_init_timout`、既定 120 秒）を持ったまま実行されるので、
task コレクションが大きい場合はこの値を上げるか、最初の 1 台だけを起動してから台数を増やす。

`webserver` サービスは `web/Dockerfile` の multi-stage build で Vite の成果物を作り、
nginx が 8080 で配信する。Go サーバーイメージには Web UI の静的資産を含めない。
`WEB_IMAGE` や upstream `clearml/server` の web assets への依存はない。

ブラウザは同一オリジンの `/api` と `/files` にアクセスし、nginx がそれぞれ
`apiserver:8008` と `fileserver:8081` へプロキシする。API のベース URL を変える場合は
`VITE_API_URL` をビルド時に指定する。

既定の simple ログイン（パスワードなし）を使う場合は、Web コンテナが
`USER_KEY` / `USER_SECRET` / `COMPANY_ID` から `credentials.json` を生成する。
API 側は同じ値の `webserver` 資格情報を `CLEARML__secure__credentials__webserver__user_key` /
`CLEARML__secure__credentials__webserver__user_secret` で受け取る。
Compose では `CLEARML_WEB_USER_KEY` / `CLEARML_WEB_USER_SECRET` を設定すると両方に反映される。

## 必須のシークレット

既定のシークレットは同梱しない。次が未設定、32 文字未満、または過去に同梱していた値の場合、起動に失敗する。

| 変数 | 対象 |
|---|---|
| `CLEARML__fileserver__internal__delete_secret` (Compose では `CLEARML_INTERNAL_DELETE_SECRET`) | fileserver, async-delete (同じ値。cross-company 削除は async-delete だけに許可) |
| `CLEARML__fileserver__auth__enabled` (Compose では `CLEARML_FILESERVER_AUTH_ENABLED`) | fileserver, async-delete (同じ値。Helm は `fileserverAuth.enabled` 1 か所) |
| `CLEARML__secure__auth__token_secret` (Compose では `CLEARML_TOKEN_SECRET`) | apiserver, async-delete |
| `CLEARML__secure__credentials__<name>__user_key` / `user_secret` (`apiserver`, `fileserver`, `webserver`, `tests`) | 設定した名前のみ作成される |

`user_key` と `user_secret` は両方設定するか、両方空にする。空にした内部ユーザーの認証情報は起動時に削除される。
過去の既定値を使っていた環境は、すべて新しい値に更新する。

固定ユーザー認証を有効にする場合は、API に次を設定する。

```bash
CLEARML__apiserver__auth__fixed_users__enabled=true
CLEARML__apiserver__auth__fixed_users__users='[{"username":"demo","password":"demo1234","name":"Demo User"}]'
```

simple モードは認証を要求しないため、信頼できるネットワークでのみ使用する。

ローカルビルドは `make build`（`bin/` に出力）、Go 検証は `make all`。
フロントエンドの検証は次のとおり。

```bash
cd web
npm ci
npm run typecheck
npm run build
npx playwright install chromium
npm run test:e2e
```

Playwright は既定で `http://127.0.0.1:5173` の Vite dev server を起動し、
`E2E_BASE_URL` を指定した場合はその URL に対して実行する。

## Kubernetes

Helm chart は [charts/clearml-server](../charts/clearml-server/README.md) にある。
イメージは `ghcr.io/murasame29/clearml-server-<component>`、chart は `oci://ghcr.io/murasame29/charts/clearml-server` で配布する。

## 参照実装（Python stack）との比較

リポジトリに Python 実装は無い。比較対象は `clearml/server` イメージを使う `docker/docker-compose.yml` で起動する。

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
