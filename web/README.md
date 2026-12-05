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

## E2E

```bash
npx playwright install chromium
npm run test:e2e
```

既定では Vite dev server を起動し、Go API (`E2E_API_URL`、既定 `http://127.0.0.1:28008`) に
テストデータを投入して全画面を検証します。既存の nginx コンテナに対して実行する場合は
`E2E_BASE_URL=http://127.0.0.1:8080` を指定します。

## 構成

- `src/lib/api.ts`: ClearML API クライアントと Bearer 認証
- `src/lib/auth.tsx`: ログイン状態と `auth.login` / `auth.logout`
- `src/components/Layout.tsx`: サイドバー、ヘッダー、グローバル検索
- `src/pages/`: dashboard、projects、experiments、models、queues、workers、reports、pipelines、serving、settings
- `nginx.conf`: SPA fallback、`/api` / `/files` プロキシ、セキュリティヘッダー
- `Dockerfile`: Node 24 build + nginx 1.31、UID/GID 65532

## ライセンス

アプリケーションコードは本リポジトリの SSPL v1 に従います。
`public/assets/` の ClearML ロゴ、Heebo フォント、`trains` アイコンフォントと、
`src/styles/official.css` / `src/styles/official-shell.css` のデザイン値は
[clearml-web](https://github.com/clearml/clearml-web) (Apache-2.0) を基にしています。
ライセンス全文は `public/assets/LICENSE-clearml-web.txt` にあります。
