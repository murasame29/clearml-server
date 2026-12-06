# フロントエンドの性能改善

`baseline.md` の計測を同じ手順で繰り返し、改善ごとに前後を比べた記録。効果が数値で確認できた変更だけを入れている。

## 計測条件

- データ: `perfctl seed`（タスク 10,000 件、スカラー 50 万件）。`baseline.md` と同じ。
- スタック: Go 版（compose project `perffe`、web はポート 44080）。比較用に、変更前のビルドを同じデータに向けてポート 44090 で配信した。
- バンドル: `npm run perf:bundle`（gzip は level 9、brotli は quality 11）。
- ページ: `npm run perf:pages`（Chromium、キャッシュなし、3 回の中央値、1440x1000、スロットリングなし）。単一ホスト・単一回の計測なので、LCP と TBT は数十〜数百 ms 揺れる。
- 見た目: 18 画面（ダッシュボード、タスク一覧、split 表示、scalars、plots、console、比較のグラフと値、projects、models、reports、datasets、pipelines、workers、queues、endpoints、settings 2 画面）を変更前後で撮り、ピクセル単位で比べた。

## 1. ルートと重いコンポーネントの遅延読み込み

変更:
- `App.tsx` の各ルート（ダッシュボード、projects、reports、datasets、pipelines、workers、endpoints、settings）を `React.lazy` にした。ログイン画面は初期バンドルに残した。
- plotly を使うもの（タスク詳細の SCALARS / PLOTS タブ、モデルの SCALARS / PLOTS タブ、比較画面、workloads、project overview の Metric Snapshot、pipeline のプレビュー）と、ace を使うもの（Markdown エディタ、新規タスクのコードエディタ）を、使う画面で初めて読み込むようにした。`lib/plotly.ts` の `restyleOpacity` も plotly を動的 import する。
- 使われていなかった依存（`recharts`、`react-markdown`、`remark-gfm`）を削除した。
- CSS は分割しない。各機能の CSS を `main.tsx` で変更前と同じ順に読み込み、1 ファイルのままにした。生成された CSS は変更前とバイト単位で同一。ルートごとに分割すると、カスケードの順序が変わり見た目が崩れる（比較画面の CSS にあるカラーピッカーのスタイルが、タスク詳細で読み込まれなくなった）。

バンドル:

| 区分 | 変更前 gzip KiB | 変更後 gzip KiB | 変更前 brotli KiB | 変更後 brotli KiB |
|---|---:|---:|---:|---:|
| 初期ロード（JS 1 + CSS 1） | 1,886.7 | 224.0 | 1,410.0 | 182.5 |
| うち JS | 1,791.3 | 128.6 | 1,338.9 | 111.4 |
| 全チャンク | 1,903.5 | 1,928.6 | 1,425.3 | 1,476.0 |

画面を開いたときに読み込まれる JS（ネットワークの転送量）:

| 画面 | 変更前 KiB | 変更後 KiB |
|---|---:|---:|
| ダッシュボード | 1,790 | 147 |
| タスク一覧 | 1,790 | 215 |
| タスク詳細 scalars | 1,790 | 1,519 |
| 比較 scalars | 1,796 | 1,532 |

ページ計測（中央値）:

| 画面 | FCP 前 → 後 ms | LCP 前 → 後 ms | TBT 前 → 後 ms | long task 前 → 後 | JS ヒープ 前 → 後 MiB |
|---|---:|---:|---:|---:|---:|
| ダッシュボード | 780 → 160 | 804 → 460 | 436 → 0 | 1 → 0 | 10.3 → 2.7 |
| タスク一覧（10,000 件） | 932 → 148 | 1,052 → 528 | 529 → 0 | 1 → 0 | 26.7 → 19.8 |
| タスク詳細 scalars | 1,164 → 168 | 1,400 → 1,204 | 757 → 446 | 2 → 2 | 13.8 → 12.8 |
| 比較 scalars（3 タスク） | 1,052 → 128 | 1,796 → 844 | 1,767 → 755 | 3 → 3 | 17.1 → 16.2 |

読み取り: FCP は全画面で 1 秒前後から 130〜170 ms になり、`baseline.md` の公式 Angular UI（500〜700 ms）より速い。グラフのある画面は plotly（gzip 1,285 KiB）を読むので転送量は大きく変わらないが、最初の描画が plotly の解析を待たなくなった。

見た目: 18 画面中 16 画面は変更前と差分 0 ピクセル。残る 2 画面（split 表示、workers）の差分は、相対時刻（「n minutes ago」）とグラフの時刻軸ラベルの更新だけ。

## 2. 事前圧縮（brotli / gzip）、キャッシュヘッダー、イメージからソースマップを除く

変更:
- ビルド時に `web/scripts/precompress.mjs` が、圧縮の効く各ファイル（JS、CSS、HTML、SVG、JSON、フォントなど 512 バイト以上）に `.br`（quality 11）と `.gz`（level 9）を作る。nginx は `brotli_static on` と `gzip_static on` でそれを返す。API の応答には従来どおりその場の gzip（level 6）を使う。
- 公式 nginx イメージにも nginx.org のパッケージにも brotli モジュールはない（nginx.org の 1.31.8 用モジュールは acme、geoip、image-filter、njs、perl、xslt のみ）。そのため `web/Dockerfile` の中間ステージで、実行イメージと同じ nginx のソース（`$NGINX_VERSION`）に対し `google/ngx_brotli` の静的モジュール（`static/`、コミット `53e0fb5` に固定）だけを `--with-compat` でビルドする。静的モジュールは事前圧縮ファイルを返すだけで、brotli ライブラリにリンクしない。
- Vite の出力先を `assetsDir: 'static'` にした。nginx は `/static/`（内容ハッシュ付きのビルド出力）だけを `public, max-age=31536000, immutable` にし、`/assets/`（`public/assets` のハッシュなしのロゴ、フォント、アイコン）と `index.html` は `no-cache`（ETag で再検証）にした。変更前は `/assets/` 全体が immutable で、ハッシュなしのファイルが更新後も古いまま残り得た。名前の正規表現でハッシュを判定する方法は、`theme-scr-dark.svg` や `infinity_anim--on_light.svg` が誤って一致したため採らなかった。
- `/assets/` に `expires 1y` と `add_header Cache-Control` の両方があり `Cache-Control` が二重に出ていたのを直した。location に `add_header` があるとサーバー単位の `add_header` は継承されないため、静的ファイルと `index.html` にセキュリティヘッダー（`X-Content-Type-Options` など）が付いていなかった。各 location に同じヘッダーを書いた。
- `gzip_vary on` を追加した（圧縮の有無で応答が変わることを中間キャッシュに伝える）。
- `.map`（17 MiB）を webserver イメージに入れない。ソースマップはビルド出力（`dist`）には残る。

確認（`curl -D -`）: `/static/index-*.js` は `Content-Encoding: br`、`Cache-Control: public, max-age=31536000, immutable`、`Vary: Accept-Encoding`。`Accept-Encoding: gzip` だけなら `gzip`、指定なしなら非圧縮。`/assets/logo.svg`、`/dashboard` は `no-cache`。

webserver イメージ（`docker images` の展開サイズ）: 154 MB → 141 MB。

画面を開いたときの転送量（KiB、スロットリングなし、1 の変更後との比較）:

| 画面 | 合計 前 → 後 | うち JS 前 → 後 |
|---|---:|---:|
| ダッシュボード | 505 → 336 | 148 → 128 |
| タスク一覧 | 514 → 361 | 215 → 184 |
| タスク詳細 scalars | 1,891 → 1,386 | 1,519 → 1,136 |
| 比較 scalars | 1,966 → 1,461 | 1,532 → 1,148 |

時間への効果: スロットリングなしのローカル計測では、グラフのある画面の LCP と TBT は同じ条件の繰り返しでも ±300 ms 揺れ、差は読み取れなかった（7 回の中央値を 2 回ずつ交互に実行）。そこで `perf/pages.mjs` に `PERF_NET="下りkbps,上りkbps,遅延ms"`（CDP の `Network.emulateNetworkConditions`）を追加し、下り 20 Mbps、上り 5 Mbps、遅延 40 ms で 5 回の中央値を取った。

| 画面 | FCP 変更前 / 1 の後 / 2 の後 ms | LCP 変更前 / 1 の後 / 2 の後 ms | TBT 変更前 / 1 の後 / 2 の後 ms |
|---|---:|---:|---:|
| ダッシュボード | 1,692 / 436 / 424 | 1,768 / 804 / 788 | 461 / 0 / 0 |
| タスク一覧 | 1,700 / 444 / 440 | 1,784 / 816 / 828 | 471 / 0 / 0 |
| タスク詳細 scalars | 1,680 / 448 / 432 | 1,816 / 1,916 / 1,748 | 486 / 346 / 349 |
| 比較 scalars | 1,864 / 436 / 424 | 2,144 / 1,876 / 1,708 | 1,243 / 791 / 789 |

読み取り: 回線を絞ると、1 の分割だけではタスク詳細 scalars の LCP が 100 ms 悪化していた。index → ルートのチャンク → SCALARS タブ → plotly と、読み込みが直列になるため。事前圧縮で plotly の転送が 1,285 → 934 KiB になり、変更前より速くなった。直列の待ちは 3 で扱う。

見た目: 18 画面中 16 画面は差分 0 ピクセル。workers と queues の差分は時刻軸のラベルの更新だけ。

## 3. 最初の画面のチャンクを URL から先読みする

変更: `web/src/lib/preload.ts` の `preloadForPath` を `main.tsx` の起動時に呼ぶ。URL に応じて、ルートのチャンク、タスク詳細の SCALARS / PLOTS タブ、比較画面、plotly の `import()` を最初に始める。1 と 2 の後は、ログイン状態の確認（`Protected` の読み込み中表示）→ ルートのチャンク → タブ → plotly と順に待っていた。`import()` の対象は `lazy()` と同じモジュールなので、チャンクは共有される。plotly を先読みするのは、最初の表示でグラフを描く画面（タスクの scalars / plots、比較のグラフ、project overview、workloads、workers / queues、endpoints）だけ。datasets と pipelines の一覧は plotly を読まない（1 の変更後に読み込まれるファイルを確認した）。

ページ計測（下り 20 Mbps、上り 5 Mbps、遅延 40 ms、5 回の中央値、2 の後 → 3 の後）:

| 画面 | FCP ms | LCP ms | TBT ms | 転送 KiB |
|---|---:|---:|---:|---:|
| ダッシュボード | 424 → 452 | 788 → 820 | 0 → 0 | 336 → 337 |
| タスク一覧 | 440 → 456 | 828 → 832 | 0 → 0 | 361 → 365 |
| タスク詳細 scalars | 432 → 500 | 1,748 → 1,600 | 349 → 352 | 1,386 → 1,390 |
| 比較 scalars | 424 → 516 | 1,708 → 1,472 | 789 → 764 | 1,461 → 1,466 |

スロットリングなし（7 回の中央値）: タスク詳細 scalars の LCP 988 ms、比較 scalars の LCP 720 ms（2 の後の 4 回の計測は 1,008〜1,420 ms と 844〜1,188 ms）。

読み取り: グラフのある画面は LCP が 150〜240 ms 短くなった。その代わり FCP が 30〜90 ms 遅くなる。最初に描く読み込み中の表示と、先読みの JS が帯域を取り合うため。完成した画面が出るまでの時間を優先して採用した。ダッシュボードとタスク一覧の差は計測の揺れの範囲。DOM ノードが 1 増えるのは、Vite が先読みのために `<link rel="modulepreload">` を挿入するため。

見た目: 18 画面中 16 画面は差分 0 ピクセル。workers と queues の差分は時刻軸のラベルだけ。

## 4. 比較画面のスカラーグラフでマーカーを描かない（本家と同じ描き方）

原因: 比較画面の DOM 25,207 ノードのうち、約 24,000 が plotly の SVG マーカー（`g.points` に 1 系列 2,000 個）だった。`features/compare/graphs.ts` が、点が 2 点以上なら常に `mode: 'lines+markers'` を指定していた。本家（`clearml-web` の `tasks.utils.ts` の比較スカラー）は API の `{name, x, y}` に `type: 'scatter'` を足すだけで `mode` を指定しない。plotly はこのとき、20 点未満の系列にだけマーカーを付ける。タスク詳細の SCALARS（`ScalarsTab.tsx`）はすでに本家と同じだった。

変更: 比較のトレースから `mode` を外した。20 点未満の系列は、従来どおりマーカー付きで描かれる。

本家との確認: 本家の webserver（`clearml/server:2.4.0`）を同じ Go API につなぎ（ポート 44095）、同じ 3 タスクの比較画面を撮った。本家は線だけでマーカーはなく、横軸の範囲（目盛り 0〜3000、4000 の目盛りなし）も変更後と同じ。変更前はマーカーの分だけ軸に余白ができ、目盛りが 4000 まで出ていた。

ページ計測（比較 scalars、3 の後 → 4 の後）:

| 条件 | DOM ノード | TBT ms | long task | 最後の long task 終了 ms | LCP ms | JS ヒープ MiB |
|---|---:|---:|---:|---:|---:|---:|
| スロットリングなし（7 回の中央値） | 25,212 → 1,160 | 736 → 361 | 3 → 2 | 1,267 → 868 | 720 → 776 | 15.6 → 13.8 |
| 20 Mbps / 40 ms（5 回の中央値） | 25,212 → 1,160 | 764 → 319 | 3 → 2 | 2,023 → 1,508 | 1,472 → 1,420 | 15.6 → 13.8 |

読み取り: DOM ノードは 22 分の 1 になり、TBT は約半分、操作できるようになる時刻（最後の long task の終了）は 400〜500 ms 早くなった。LCP の差は計測の揺れの範囲。`baseline.md` の本家 Angular UI の比較画面（DOM 1,635、TBT 513 ms）より少ない。

見た目: 比較画面は本家と同じ描き方に変わった（上記）。ほかの 17 画面は変更なし（workers と queues の差分は時刻軸のラベルだけ）。

## 5. タスク一覧の行をメモ化する

原因: タスク一覧は 30 件ずつ追加で読み込む（本家と同じ無限スクロール）。読み込むたびに、表の全行（スクロール計測の終わりには 900 行前後）を描き直していた。選択状態の判定も行ごとに `checked.includes` で配列を走査していた。

変更: `features/tasks/TasksTable.tsx` の行を `memo` した `TaskTableRow` に分けた。クリック、右クリック、チェックの処理は ref 経由で渡すので、親が描き直しても行の props は変わらない。追加読み込みでは既存行のオブジェクトがそのまま残るため（`ExperimentsPage.tsx` の `loadMore`）、新しい行だけが描かれる。選択は `Set` で判定する。仮想化（表示範囲の行だけを描く）は入れていない。一覧は本家と同じく読み込んだ分だけ DOM に持ち、スクロール位置の復元やブラウザ内検索の挙動を変えないため。

計測: 変更前後のビルドを同じ nginx でポート 44092 / 44093 に並べ、タスク一覧（10,000 件）だけを交互に 3 回ずつ測った（各 5 回の中央値）。`perf/pages.mjs` に `PERF_ONLY`（画面の選択）、`PERF_CPU`（CDP の `Emulation.setCPUThrottlingRate`）、結果の `scrollRows`（スクロール後の行数）を追加した。スクロールはホイール 30 回（80 ms 間隔）。

| 条件 | 最大フレーム ms 前 → 後 | 50 ms 超のフレーム 前 → 後 | スクロール後の行数 前 → 後 | JS ヒープ MiB 前 → 後 |
|---|---:|---:|---:|---:|
| CPU 等倍 | 83〜133 → 33〜100 | 7〜20 → 0〜11 | 690〜900 → 870〜930 | 17.5〜21.7 → 14.2〜14.9 |
| CPU 4 倍遅い | 267〜317 → 200〜233 | 32〜39 → 30〜34 | 540〜600 → 660 | 14.5〜15.7 → 11.7 |

読み取り: 遅い CPU では最大フレームが約 25% 短く、同じスクロール時間で 1〜2 ページ多く読み込めた（追加読み込みの描画が軽くなったため）。JS ヒープは 2〜6 MiB 減った（行ごとのクロージャが減ったため）。初期表示（FCP、LCP、TBT）は変わらない。

見た目: 変更なし（18 画面。比較画面は 4 の変更、workers と queues は時刻軸のラベルの差分）。

## 採用しなかったもの

### React Compiler

一次情報: `@vitejs/plugin-react` 6.3.1 の README は、Rust 版（`compiler: true`、`oxc-transform-react`）を experimental としている。`oxc-transform-react` の最新 0.158.0 は plugin の peer 範囲（`>=0.152.0 <0.157.0`）の外。Babel 版は `babel-plugin-react-compiler` 1.0.0（安定版）、`@rolldown/plugin-babel` 0.3.2、`@babel/core` 7.29.17 を `reactCompilerPreset()` で使う。

Babel 版を入れて計測した（4 の後と比較、7 回の中央値）:

| 画面 | TBT ms 前 → 後 | LCP ms 前 → 後 | 転送 KiB 前 → 後 |
|---|---:|---:|---:|
| ダッシュボード | 0 → 0 | 456 → 436 | 337 → 350 |
| タスク一覧 | 0 → 0 | 512 → 532 | 365 → 406 |
| タスク詳細 scalars | 356 → 787 | 984 → 1,528 | 1,390 → 1,435 |
| 比較 scalars | 361 → 406 | 776 → 800 | 1,466 → 1,516 |

20 Mbps / 40 ms でもタスク詳細 scalars の TBT は 318 → 757 ms、比較 scalars の LCP は 1,420 → 2,096 ms に悪化した。JS は全チャンク合計で gzip 118 KiB 増え、ビルド時間は約 2 秒から 13 秒になった。タスク一覧のスクロールは単独の計測で改善して見えたが（最大フレーム 83 → 50〜67 ms）、全画面を通した計測では差がなかった。悪化の原因（グラフの描画の回数など）は調べていない。効果が確認できなかったので入れず、5 の手書きのメモ化を一覧の行だけに入れた。

### `users.get_preferences` の重複

1 画面で 2〜3 回、同じ本文で呼ばれる（`AppShell.tsx`、`lib/preferences.ts`、`features/compare/colorPrefs.ts`）。応答は約 1 KiB で、ほかの取得と並行して飛ぶため、表示までの時間への影響は計測で見えなかった。そのほかの API に重複はなかった（ダッシュボード、タスク一覧、タスク詳細 scalars、比較 scalars で確認）。
