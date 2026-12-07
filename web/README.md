# ClearML Web UI (React)

ClearML Server の Web UI を React 19 + Vite 8 + TypeScript 7 で実装したものです。
ClearML 公式 Web UI の情報設計、配色、Heebo フォント、アイコン、64px サイドバーに合わせています。

## 開発

```bash
npm ci
npm run dev
```

Vite は `/api` を `http://127.0.0.1:28008`、`/files` を `http://127.0.0.1:28081` へプロキシします。
接続先は `CLEARML_API_PROXY` / `CLEARML_FILES_PROXY` で変更できます。

## 本番ビルド

```bash
npm run typecheck
npm run build
```

`dist/` を nginx が配信します。`VITE_API_URL` を指定しない場合は同一オリジンの `/api` を使います。

## ログインモード

本家 ClearML Web と同じく、`login.supported_modes` の `basic.enabled` でモードを切り替えます。

- `basic.enabled=false`（simple モード）: パスワード不要。`Full Name` を入力し、
  既存ユーザーならそのユーザーとして、未登録なら新規ユーザーを作成してログインします。
  Web サーバーは `credentials.json` の Web サーバー資格情報を使います。
  認証を要求しないため、信頼できるネットワークでのみ使用してください。
- `basic.enabled=true`（fixed users モード）: `Username` / `Password` でログインします。
  `CLEARML__apiserver__auth__fixed_users__users` の JSON でユーザーを設定します。

本番 nginx は起動時に `USER_KEY`、`USER_SECRET`、`COMPANY_ID` から
`credentials.json` を生成します。既定値は Go API が投入する `webserver` 資格情報と一致します。
API 側の資格情報を変更する場合は、`CLEARML_WEB_USER_KEY` / `CLEARML_WEB_USER_SECRET` を
API と Web の両方に渡してください。

## E2E

```bash
npx playwright install chromium
npm run test:e2e
```

既定では Vite dev server を起動し、Go API (`E2E_API_URL`、既定 `http://127.0.0.1:28008`) に
テストデータを投入して全画面を検証します。既存の nginx コンテナに対して実行する場合は
`E2E_BASE_URL=http://127.0.0.1:8080` を指定します。

simple モードでは `E2E_SIMPLE_USER`（既定 `Default User`）でログインします。
fixed users モードでは `E2E_USERNAME` / `E2E_PASSWORD`（既定 `demo` / `demo1234`）を使います。

## 構成

- `src/lib/api.ts`: ClearML API クライアントと Bearer 認証
- `src/lib/auth.tsx`: ログイン状態と `auth.login` / `auth.logout`
- `src/components/Layout.tsx`: サイドバー、ヘッダー、グローバル検索
- `src/pages/`: dashboard、projects、experiments、models、queues、workers、reports、pipelines、serving、settings
- `nginx.conf`: SPA fallback、`/api` / `/files` プロキシ、セキュリティヘッダー。
  転送先は `CLEARML_WEB_API_UPSTREAM`(既定 `apiserver:8008`)と `CLEARML_WEB_FILES_UPSTREAM`(既定 `fileserver:8081`)で変えられる。
  `docker-entrypoint.sh` が `/tmp/nginx.conf` に書き出して起動する
- `Dockerfile`: Node 24 build + nginx 1.31、UID/GID 65532

## ライセンス

アプリケーションコードは本リポジトリの SSPL v1 に従います。
`public/assets/` の ClearML ロゴ、Heebo フォント、`trains` アイコンフォントと、
`src/styles/official.css` / `src/styles/official-shell.css` のデザイン値は
[clearml-web](https://github.com/clearml/clearml-web) (Apache-2.0) を基にしています。
ライセンス全文は `public/assets/LICENSE-clearml-web.txt` にあります。
