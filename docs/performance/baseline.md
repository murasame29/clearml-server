# 性能ベースライン（Go 実装 vs Python 参照 2.4.0）

最適化の前に「同じ手順で再実行できる計測」と現状の数値を固定するための文書。この後に入れたバックエンドの改善と前後の数値は `docs/performance/backend-optimizations.md` にある。計測コードは `test/perf/`（バックエンド）と `web/perf/`（フロントエンド）にある。生の結果は `docs/performance/results/` に置いた。

## 再実行手順

```sh
# perfctl のビルド（Go 1.27 が無ければ golang:1.27.4 コンテナで同じコマンドを実行）
go build -o perfctl ./test/perf/cmd/perfctl

# 1 スタックずつ実行する（compose project は Go が perfbase、Python が perfbasepy、ポートは 38000-38099）
PERFCTL=$PWD/perfctl test/perf/run.sh go out/   # 起動時間、アイドル資源、seed、再起動、負荷、pprof
PERFCTL=$PWD/perfctl test/perf/run.sh py  out/
perfctl report -go out/load_go.json -py out/load_py.json   # 比較表（Markdown）

# フロントエンド（スタックを起動したまま）
cd web && npm ci && npm run build && npm run perf:bundle
PERF_WEB_URL=http://127.0.0.1:38080 PERF_MANIFEST=out/manifest_go.json PERF_OUT=out/web_go.json npm run perf:pages   # Go 版 UI
PERF_WEB_URL=http://127.0.0.1:38090 PERF_MANIFEST=out/manifest_py.json PERF_OUT=out/web_py.json PERF_LABEL=python-ui npm run perf:pages   # 公式 UI
```

- `REPS`（既定 3）で各シナリオ x 同時接続を繰り返し、結果には中央値と rps の最小・最大を記録する。`report` は rps を「中央値 (最小-最大)」で、応答バイト数（`avg_response_bytes`）を Go と Python で並べて出す。待機は `WAIT_TIMEOUT`（秒、既定 300）で打ち切る。認証キーは既定でデモキー。別のサーバーには `-access-key`/`-secret-key` または `PERFCTL_ACCESS_KEY`/`PERFCTL_SECRET_KEY` を使う。
- 各シナリオは計測前に 1 回だけ応答を検証する（`tasks.get_all_ex` の status 絞り込みは 100 件、`projects.get_all_ex` と `queues.get_all_ex` は seed した件数以上）。件数が合わないと中断するので、空の応答を速いと誤読しない。Go と Python の取得内容の一致は、同じ検証と `avg_response_bytes` の近さで確認する。
- `events.add_batch` は専用タスク（manifest の `ingest_task`、最後のタスク）にだけ書き込み、他のシナリオは読まない（`tasks.get_by_id_ex` の対象からも除外）。シナリオの実行順で最後に置くので、書き込みが読み取りシナリオのデータを増やさない。ただし `tasks.get_all_ex` の一覧には、この 1 件が更新日時の最新として現れ得る。
- pprof は環境変数 `CLEARML_API_PPROF_LISTEN`（例 `:6060`）を設定したときだけ別ポートで有効になる。既定は無効。`test/perf/compose.go.yaml` が有効化する。pprof は認証なしでヒープの中身も返すので、本番では `127.0.0.1:6060` のようにループバックだけで待ち受ける。compose のホスト公開ポートも `127.0.0.1` に限定している。プロファイルは `perfctl load -profile-dir ... -pprof-url ...` が最大同時接続の各シナリオで取得する（CPU は計測区間、heap と allocs は直後）。
- 負荷は **コンテナ IP に直接**送る。公開ポート経由だと docker-proxy が、接続を毎回閉じる Python サーバーに対し大量の接続リセットを起こし、計測が壊れる（実際に発生した）。`stack.sh up` が `api_url_<go|py>.txt` に URL を書く。
- 資源は cgroup v2 の `cpu.stat` と `memory.stat` を 1 秒間隔で読む（`perfctl resources`）。RSS 相当として `anon`（無名メモリ）を使う。ページキャッシュ（`file`）は別扱い。

## 環境と条件

| 項目 | 値 |
|---|---|
| ホスト | Linux 64 コア、メモリ 432 GiB、Docker（cgroup v2）。コンテナに CPU/メモリ制限なし |
| データストア | 両スタックとも mongo 8.0.15、redis 8.2.3、elasticsearch 8.19.9（ヒープ 2 GiB 固定）。データは名前付きボリューム |
| Go | このリポジトリの `docker/Dockerfile.server`（distroless）、web は nginx + React |
| Python | `clearml/server:2.4.0`（apiserver / fileserver / webserver） |
| 負荷生成 | 同一ホスト上の `perfctl`。closed-loop（応答を待って次を送る）、同時接続 1 と 16、ウォームアップ 3 秒 + 計測 20 秒 |
| データ量 | タスク 10,000 件（20 プロジェクト、完了 1/3、実行中 1/11、他は created）。スカラー 500,000 件（重いタスク 10 件 x 10 系列 x 4,000 iter = 400,000 + 軽いタスク 200 件 x 10 系列 x 50 iter = 100,000）。ログ 100,000 行（5 タスク x 20,000）。キュー 5（各 20 タスク）、ワーカー 50 |

データ量の根拠: タスク一覧と projects の統計は件数に比例して重くなるため、数千〜1 万件規模の運用を想定して 10,000 件にした。スカラーは UI の `scalar_metrics_iter_histogram` が 1 タスク当たり数十万点を返し得る規模（10 系列 x 4,000 iter）を重いタスクとして置いた。

注意:
- 下の結果表の数値は、`REPS` 導入前の単一ホスト・単一回の計測で、誤差の見積もりは取っていない。すべて**この環境での推定値**であり、他の環境の性能を保証しない。差が 2 倍未満の項目は順位付けに使わない。再計測は `REPS=3` 以上で行い、中央値と rps の最小-最大を確認する。
- `perfctl resources` は cgroup v2（`/sys/fs/cgroup/system.slice/docker-<id>.scope`）が前提で、無ければエラーで止まる（`test/perf/README.md`）。
- `events.add_batch` は負荷中に専用タスクのデータが増える（1 回の計測で 1 タスクに数万点）。他のシナリオには影響しない構成にした（上記）が、表の数値は構成変更前の実行順で取ったもの。
- Python の fileserver コンテナは資源サンプリングに現れなかった（原因は未確認）。Python の資源は apiserver / webserver / データストアのみ。
- Python（Werkzeug）は応答ごとに接続を閉じる。同時接続 16 の Python の `tasks.get_by_id_ex`（p99 8.1 秒）と `workers.status_report`（p99 4.1 秒）の長い裾は、接続の再確立（SYN の再送待ち）が含まれる可能性が高く、サーバー処理時間だけの値ではない。`auth.login` の 16 件のエラーはクライアントのポート枯渇（`cannot assign requested address`）で、サーバーの失敗ではない。これらの行は同時接続 1 の行と合わせて読むこと。

## 結果: API（rps と応答時間 ms）

`rps 比` は Go / Python。エラーは エラー数/リクエスト数。

| シナリオ | 同時接続 | Go rps | Go p50 | Go p95 | Go p99 | Go err | Py rps | Py p50 | Py p95 | Py p99 | Py err | rps 比 |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| auth.login | 1 | 212.0 | 4.76 | 6.36 | 8.19 | 0/4241 | 102.4 | 9.62 | 11.47 | 12.33 | 0/2048 | 2.1x |
| auth.login | 16 | 2070.0 | 7.61 | 10.55 | 12.08 | 0/41415 | 42.6 | 146.88 | 191.00 | 230.02 | 16/1414 | 48.6x |
| tasks.get_all_ex（status 絞り込み、-last_update、100 件） | 1 | 53.7 | 18.44 | 22.32 | 24.98 | 0/1074 | 14.8 | 58.40 | 141.22 | 152.27 | 0/297 | 3.6x |
| tasks.get_all_ex（status 絞り込み、-last_update、100 件） | 16 | 145.3 | 109.53 | 129.53 | 140.34 | 0/2914 | 15.3 | 1024.31 | 1670.61 | 2012.50 | 0/312 | 9.5x |
| tasks.get_all_ex（名前検索、tags、name 昇順） | 1 | 24.8 | 32.05 | 73.93 | 84.60 | 0/497 | 12.2 | 72.61 | 156.44 | 167.52 | 0/245 | 2.0x |
| tasks.get_all_ex（名前検索、tags、name 昇順） | 16 | 33.8 | 462.79 | 579.66 | 604.64 | 0/680 | 15.3 | 1010.17 | 1644.70 | 1922.18 | 0/310 | 2.2x |
| tasks.get_by_id_ex | 1 | 414.1 | 2.31 | 3.48 | 5.79 | 0/8283 | 148.7 | 5.76 | 7.02 | 7.67 | 0/3017 | 2.8x |
| tasks.get_by_id_ex | 16 | 3721.2 | 3.98 | 7.26 | 9.62 | 0/74493 | 13.0 | 110.11 | 4062.69 | 8104.07 | 0/270 | 286.2x（上記注意） |
| events.add_batch（スカラー 100 件） | 1 | 22.1 | 42.21 | 65.40 | 76.45 | 0/442 | 15.6 | 52.13 | 87.61 | 556.47 | 0/313 | 1.4x |
| events.add_batch（スカラー 100 件） | 16 | 137.8 | 104.50 | 197.66 | 562.23 | 0/2765 | 53.2 | 289.56 | 420.43 | 482.39 | 0/1075 | 2.6x |
| events.scalar_metrics_iter_histogram（10 系列 x 4,000 iter） | 1 | 8.5 | 110.04 | 174.44 | 204.54 | 0/170 | 4.3 | 223.07 | 299.74 | 330.62 | 0/87 | 2.0x |
| events.scalar_metrics_iter_histogram（10 系列 x 4,000 iter） | 16 | 58.0 | 234.43 | 580.53 | 697.58 | 0/1168 | 4.3 | 3740.72 | 5253.95 | 6261.13 | 0/97 | 13.6x |
| events.get_task_log（1,000 行） | 1 | 35.0 | 27.02 | 40.38 | 51.07 | 0/701 | 33.1 | 29.33 | 33.36 | 92.45 | 0/662 | 1.1x |
| events.get_task_log（1,000 行） | 16 | 296.8 | 50.29 | 86.45 | 112.78 | 0/5946 | 54.0 | 292.47 | 387.00 | 438.53 | 0/1093 | 5.5x |
| projects.get_all_ex（include_stats） | 1 | 15.7 | 54.82 | 122.18 | 130.84 | 0/315 | 17.3 | 56.71 | 66.05 | 71.22 | 0/346 | 0.9x |
| projects.get_all_ex（include_stats） | 16 | 66.5 | 239.09 | 274.47 | 289.01 | 0/1342 | 58.1 | 270.25 | 365.18 | 417.40 | 0/1169 | 1.1x |
| queues.get_all_ex | 1 | 26.7 | 37.33 | 42.63 | 44.47 | 0/535 | 22.2 | 39.33 | 108.35 | 127.94 | 0/444 | 1.2x |
| queues.get_all_ex | 16 | 394.9 | 38.85 | 60.35 | 67.89 | 0/7907 | 20.9 | 760.42 | 960.76 | 1072.06 | 0/431 | 18.9x |
| workers.status_report | 1 | 455.1 | 1.95 | 3.90 | 4.69 | 0/9102 | 139.9 | 6.00 | 7.18 | 7.92 | 0/2806 | 3.3x |
| workers.status_report | 16 | 5580.7 | 2.52 | 5.30 | 7.48 | 0/111687 | 21.1 | 90.89 | 2093.61 | 4122.20 | 0/440 | 265.0x（上記注意） |

読み取り:
- Go は全シナリオで同等以上だが、`projects.get_all_ex`（統計付き）と `events.get_task_log` の同時接続 1、`queues.get_all_ex` の同時接続 1 は Python とほぼ同じ。これらはサーバーのアプリ層ではなくデータストア側が支配的。
- Go の同時接続 16 で伸びが小さいのは `tasks.get_all_ex`（名前検索 33.8 rps、同時接続 1 の 1.4 倍）と `projects.get_all_ex`（66.5 rps、4.2 倍）。いずれも MongoDB が CPU を使い切っている（下表）。

## 結果: 資源

### 起動・イメージ・seed

| 項目 | Go | Python |
|---|---:|---:|
| スタック全体の起動（compose up から `debug.ping` 応答まで、ES 含む） | 34.6 秒 | 62.5 秒 |
| apiserver 再起動（データ 10,000 タスク + 50 万イベント入り、`docker restart` から応答まで） | 1.6 秒 | 10.4 秒 |
| seed（同一の `perfctl seed`、同時接続 16） | 24 秒 | 271 秒 |
| イメージ: apiserver（`docker images` の展開サイズ / 圧縮コンテンツ） | 52.3 MB / 13.4 MB | 1.46 GB / 373.5 MB |
| イメージ: fileserver | 30.3 MB / 7.6 MB | 1.46 GB / 373.5 MB（apiserver と同一イメージ） |
| イメージ: webserver | 154 MB / 42.4 MB | 1.46 GB / 373.5 MB（同上） |

Python の 3 サービスは同一イメージなので、合計ではなく 1 つ分。

### アイドル時と負荷後（`anon` MiB、CPU はコア数）

| サービス | Go アイドル | Go 負荷後 | Py アイドル | Py 負荷後 |
|---|---:|---:|---:|---:|
| apiserver | 13 MiB / 0.005 | 56 MiB / 0.006 | 99 MiB / 0.009 | 262 MiB / 0.008 |
| fileserver | 3 MiB / 0.000 | 3 MiB | 未取得 | 未取得 |
| webserver | 35 MiB / 0.002 | 38 MiB | 31 MiB / 0.000 | 31 MiB |
| mongo | 132 MiB | 277 MiB | 129 MiB | 253 MiB |
| elasticsearch | 2,855 MiB | 3,302 MiB | 2,881 MiB | 3,226 MiB |

### 負荷時（同時接続 16）の CPU 平均コア数 / apiserver の `anon` ピーク MiB

全行は `docs/performance/results/resources_by_scenario_{go,py}.md`。主なもの:

| シナリオ | Go apiserver | Go mongo | Go ES | Py apiserver | Py mongo | Py ES |
|---|---:|---:|---:|---:|---:|---:|
| auth.login | 3.05 / 31 | 3.83 | 0.02 | 0.28 / 102 | 0.16 | 0.01 |
| tasks.get_all_ex（status） | 1.17 / 35 | 7.61 | 0.01 | 0.85 / 128 | 0.38 | 0.01 |
| tasks.get_all_ex（名前検索） | 0.35 / 33 | 7.62 | 0.02 | 0.86 / 131 | 0.87 | 0.01 |
| tasks.get_by_id_ex | 3.71 / 36 | 3.31 | 0.03 | 0.08 / 131 | 0.12 | 0.03 |
| events.add_batch | 1.08 / 50 | 2.35 | 1.87 | 0.75 / 137 | 0.23 | 0.99 |
| scalar_metrics_iter_histogram | 18.00 / 661 | 0.23 | 6.60 | 0.70 / 262 | 0.14 | 0.49 |
| events.get_task_log | 8.17 / 138 | 0.36 | 3.74 | 0.81 / 262 | 0.20 | 0.47 |
| projects.get_all_ex（stats） | 0.30 / 61 | 9.13 | 0.01 | 0.58 / 260 | 6.75 | 0.01 |
| queues.get_all_ex | 4.55 / 74 | 1.47 | 0.02 | 0.88 / 262 | 0.14 | 0.01 |
| workers.status_report | 4.36 / 67 | 0.11 | 0.02 | 未取得 | 未取得 | 未取得 |

Python の `workers.status_report`（同時接続 16）はサンプラーが先に終了して未取得（同時接続 1 は apiserver 0.73 コア）。`run.sh` のサンプリング時間の余裕を 60 秒から 180 秒に増やした。

Python の apiserver は 1 コア強で頭打ち（GIL）。Go は並列に使える分、1 リクエスト当たりの CPU はむしろ大きい項目がある（例: histogram は Go が約 310 ms、Python が約 160 ms の CPU/リクエスト）。

## 結果: フロントエンド

### ビルド成果物（Go 版 React UI、`npm run perf:bundle`）

| 区分 | ファイル数 | raw KiB | gzip KiB | brotli KiB |
|---|---:|---:|---:|---:|
| 初期ロード（index.html 参照: JS 1 + CSS 1） | 2 | 6,710.6 | 1,886.7 | 1,410.0 |
| 全チャンク | 8 | 6,756.2 | 1,903.5 | 1,425.3 |

初期ロードが `index-*.js` 1 本（6,118 KiB raw / 1,791 KiB gzip）に集約されており、遅延読み込みされるチャンクは 7 個（計 46 KiB）で効果がない。ビルドは `chunkSizeWarningLimit` の警告を出している。`dist` には `.map` も含まれ、nginx イメージに入る。

### ページ計測（Chromium、キャッシュなし、3 回の中央値、1440x1000、スロットリングなし）

`TTI 相当` は最後の long task の終了時刻。`TBT` は long task の 50 ms 超過分の合計。Go 版は nginx + 新 React UI、Python 版は公式 Angular UI（`clearml/server:2.4.0`）。初回ログインのダイアログは両方とも localStorage で抑止した。

| 画面 | UI | FCP ms | LCP ms | load ms | 最後の long task 終了 ms | TBT ms | long task 数 | 転送 KiB（うち JS） | JS ヒープ MiB | DOM ノード |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| ダッシュボード | React | 768 | 800 | 784 | 676 | 421 | 1 | 2,157 (1,790) | 10.3 | 269 |
| ダッシュボード | Angular | 504 | 504 | 257 | 1,256 | 420 | 3 | 3,725 (3,411) | 30.1 | 633 |
| タスク一覧（10,000 件） | React | 764 | 840 | 784 | 689 | 418 | 1 | 2,098 (1,790) | 28.4 | 1,160 |
| タスク一覧（10,000 件） | Angular | 684 | 708 | 253 | 1,546 | 632 | 4 | 3,668 (3,411) | 94.1 | 2,321 |
| タスク詳細 scalars | React | 756 | 840 | 770 | 923 | 451 | 2 | 2,161 (1,790) | 13.8 | 1,034 |
| タスク詳細 scalars | Angular | 596 | 596 | 270 | 1,559 | 596 | 4 | 3,677 (3,411) | 36.8 | 1,703 |
| 比較 scalars（3 タスク） | React | 760 | 972 | 803 | 1,509 | 842 | 3 | 2,229 (1,796) | 17.1 | 25,197 |
| 比較 scalars（3 タスク） | Angular | 600 | 1,380 | 265 | 1,478 | 513 | 4 | 3,676 (3,411) | 36.2 | 1,635 |

タスク一覧のスクロール（ホイール 30 回）: React は最大フレーム 83 ms、50 ms 超のフレーム 4 個。Angular は最大 300 ms、25 個。

読み取り: React 版は転送量と JS ヒープで小さいが、FCP は 6 MiB 超の単一 JS の解析・実行待ちで Angular より約 80〜260 ms 遅い。比較画面は DOM ノードが 25,197 個（Angular の約 15 倍）で TBT が最大。LCP と TBT の値は 1 回の計測で揺れる（`web_*.json` に生値）。

## プロファイルから分かったボトルネック（Go、同時接続 16、`results/pprof_cpu_top.txt`）

- `events.scalar_metrics_iter_histogram`: apiserver が約 18 コアを使い、CPU の約 67% が Elasticsearch 応答の JSON デコード（`eventmetric.decodeResponse`、`encoding/json` v2 が `map[string]any` と `any` に展開）。allocs の約 29% が `reflect.mapassign`。heap は 472 → 661 MiB に増える。
- `events.get_task_log`: CPU の約 40% が ES 応答のデコード（`elastic/eventingest.decode`）。同じく map への展開が支配的。
- `tasks.get_all_ex`（status 絞り込み）: apiserver は約 1.2 コアしか使わず、Mongo が 7.6 コア。apiserver 側では GC（`gcBgMarkWorker` 29%）と、`bufio.NewReaderSize` が allocs の 22%（約 2.9 GB/20 秒）。`taskread.normalize` と `setDefault` が次点。Mongo の explain では `status`/`type` 絞り込みに `last_update` ソートの索引を使い skip 1,000 で 1,100 文書を取得（38 ms）。深いページほど増える。
- `tasks.get_all_ex`（名前検索 + tags）: explain は `SORT_MERGE` の IXSCAN から 994 文書を FETCH して tags で絞る（keys 4,056、134 ms）。Mongo が 7.6 コア。名前の部分一致（正規表現）は索引を効率よく使えていない。
- `projects.get_all_ex`（stats）: Mongo のプロファイラで、`task` コレクションに対し `$match → $project → $group` の集計が 10,060 文書を全件読む（約 40〜47 ms/回、返却は 27 行）。Mongo が 9.1 コア。
- `auth.login`: CPU の約 29% が認証時の Mongo `FindOne`（`authorizeCredentials`）、約 22% が `TokenForUser`。Mongo も 3.8 コア使う。リクエストごとに Mongo を引いている。
- `queues.get_all_ex`: CPU の 35% が `attachWorkers`。
- `tasks.get_by_id_ex` と `workers.status_report`: アプリ層は軽く、システムコール（ネットワーク I/O）と GC が中心。`workers.status_report` は 5,580 rps で apiserver 4.4 コア。
- 共通: `middleware.Logging` が各リクエストのパスに入っている（1 リクエストごとのログ出力コストは未分離）。

制約: allocs と heap の pprof は起動からの累計で、シナリオ別ではない（CPU プロファイルは各シナリオの計測区間のみ）。Mongo のクエリ形状はプロファイラで一部のみ確認した。`only_fields` の投影が Mongo 側に押し込まれているかは未確認。

## 改善候補（期待効果の大きい順）

期待効果は上の計測値に対する見込みで、実測前の推定。互換性リスクは「応答 JSON が変わり得るか」。どれも `test/compat` の一致を保つことが前提。

| # | 候補 | 根拠 | 期待効果 | 作業量 | 互換性リスク |
|---|---|---|---|---|---|
| 1 | Web の JS を分割（plotly.js、ace、recharts、react-markdown を route 単位で動的 import）。初期ロードを 1,787 KiB gzip から 5 分の 1 以下にする | 初期 JS 1 本 6.1 MiB、遅延チャンク計 46 KiB | FCP/LCP の短縮、転送量の大幅減。Angular の FCP（500〜700 ms）に追いつける見込み | 小〜中（`React.lazy`、`rolldownOptions.output.codeSplitting`） | なし（UI 見た目は不変） |
| 2 | ES 応答のデコードを型付き構造体 + 必要なフィールドだけに変更（`any` と map をやめる）。histogram は集計応答の形に合わせて直接デコード | histogram で CPU の 67%、task_log で 40%。allocs の最大要因が `mapassign` | histogram の CPU を数分の 1 に（18 コア → 数コア）、rps は ES 側（6.6 コア）まで改善。heap 増加も抑制 | 中 | 低（内部表現のみ。出力 JSON は compat で確認） |
| 3 | `projects.get_all_ex` の stats を全タスク走査から減らす（必要フィールドだけの投影、`project` + 集計用の複合索引、結果の短時間キャッシュ） | Mongo が 9.1 コア、毎回 10,060 文書を走査 | Mongo CPU の大幅減、p50 54 ms → 10 ms 台を狙える | 中 | 低（キャッシュ導入時は更新遅延の許容を決める） |
| 4 | `tasks.get_all_ex` の取得量削減: `only_fields` を投影として Mongo に渡す、Go 側で全文書を `map` に展開してから正規化している箇所（`normalize`、`setDefault`、`copyPath`）を必要フィールドだけにする | Mongo 7.6 コア、apiserver の allocs が `normalize`/`setDefault` で 15% 超 | 一覧の rps を数倍に、GC 負荷を低減 | 中 | 中（投影で省いたフィールドの既定値補完が変わらないこと） |
| 5 | `tasks.get_all_ex` の名前検索: 部分一致を索引で絞れる形（接頭辞固定、または text/trigram 的な補助）にするか、tags 条件を索引に含める。深いページは skip ではなく範囲指定（`last_update` + `_id` のカーソル）に | 名前検索 p50 463 ms（同時接続 16）、994 文書 FETCH、skip 1,000 で 38 ms | 検索系の p95 を半分以下に | 中〜大 | 中（Python と同じ並び・件数になること。カーソル化は API 互換を崩さない範囲で内部のみ） |
| 6 | 認証結果のキャッシュ（トークン検証とクレデンシャル参照を短い TTL でメモリ保持、失効時は無効化） | `auth.login` で Mongo FindOne が CPU の 29%、Mongo 3.8 コア。`get_by_id_ex` も認証を毎回引く可能性 | 全 API の固定コスト削減。`get_by_id_ex` は 3,700 rps から更に伸びる見込み | 小〜中 | 中（失効・権限変更の反映遅延。TTL を短く、設定で制御） |
| 7 | `GOMEMLIMIT` と `GOMAXPROCS`（コンテナの CPU 制限に合わせる）、`GOGC` の調整。ヒープ急増（histogram で 661 MiB）に対する上限 | 制限なしで 64 コア全てを使う。GC が 20〜30%（status 絞り込み、add_batch） | 本番のコンテナ制限下での尾の安定。設定のみ | 小 | なし |
| 8 | 応答の圧縮（gzip、`Accept-Encoding` 対応）と JSON エンコードの見直し（`bufio.NewReaderSize` が allocs の 22%: リクエストごとに新しいバッファを作っている箇所をプール化） | allocs の最大単独項目が `bufio.NewReaderSize`（status 絞り込み）。大きな応答（スカラー、ログ）が非圧縮 | 転送量の削減、GC 削減 | 小〜中 | 低（圧縮は `Accept-Encoding` 交渉。Python 版は圧縮しているか未確認） |
| 9 | タスク一覧の仮想化（行を表示範囲だけ描画）と比較画面の DOM 削減（比較 scalars が 25,197 ノード、TBT 842 ms） | 比較画面の DOM は Angular の約 15 倍。一覧のスクロールで 50 ms 超フレーム 4 個 | 比較画面の TBT と描画時間の短縮、メモリ減 | 中 | なし（見た目維持） |
| 10 | `queues.get_all_ex` の `attachWorkers`（ワーカー一覧を毎回引く）と `workers.status_report` のログ/書き込み経路を軽量化、リクエストログの出力コストを見直し | `attachWorkers` が CPU の 35%、Mongo 1.5 コア。`Logging` ミドルウェアが全経路に入る | キュー一覧の rps 向上、全 API の固定コスト減 | 小 | 低 |

補足の候補（根拠が弱いので順位外）: ES の `scalar_metrics_iter_histogram` はサンプル数 6,000 まで間引いた集計を ES 側で完結できるか、`events.add_batch` の Mongo 統計更新（`UpdateStatistics`、CPU の 11%）を非同期にまとめるか。コネクションプールの上限は Mongo/ES 双方で未計測。

## 確認できていないこと

- 単一ホスト、同時接続 1 と 16 のみ。CPU/メモリ制限をかけた本番相当条件、長時間（リーク）、多数のクライアント接続は未計測。
- Python の fileserver の資源、webserver の負荷時資源は取得できていない。fileserver 自体の負荷試験はしていない。
- 公式 Angular UI は同じ手順でログインして計測したが、タスク詳細の scalars の「描画完了」の定義は両 UI で揃えていない（ネットワークアイドル + 2 秒の静止を待っている）。
- 改善候補の期待効果は推定で、実装後に同じ手順で再計測して確認する。
