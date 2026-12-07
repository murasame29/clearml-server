# バックエンド（Go apiserver）の性能改善

`docs/performance/baseline.md` の計測とプロファイルを根拠に入れた改善の記録。改善ごとに、変更前後を同じ手順・同じデータで測った値を載せる。効果が測れなかった変更は入れていない。

## 計測の手順と条件

- データとシナリオは baseline.md と同じ（`perfctl seed` でタスク 10,000、スカラー 50 万、ログ 10 万行。`perfctl load` は closed-loop、ウォームアップ 3 秒 + 計測 20 秒、同時接続 1 と 16）。
- 1 つのスタック（mongo / redis / ES は seed 済みのまま）で apiserver のイメージだけを差し替えて比べる。変更前は改善前のコミットからビルドしたイメージ。負荷はコンテナ IP に直接送る。
- apiserver コンテナに `net.ipv4.tcp_tw_reuse=1` と広い `ip_local_port_range` を設定した。改善後の apiserver は ES への接続数が増え、ES クライアントの既定（`http.DefaultTransport` の `MaxIdleConnsPerHost` = 2）では TIME_WAIT のポートが尽きて `connect: cannot assign requested address` が出た（同時接続 16 の histogram で 72 件、get_task_log で 393 件）。変更前も同じ設定で測り直している。ES クライアントの接続プールは下の「残っている課題」を参照。
- CPU/リクエストは、同時接続 16 の計測区間に取った CPU プロファイルの総サンプル時間をリクエスト数で割った値（概算）。
- 単一ホスト・単一回の計測。差が 1.3 倍未満の行は誤差の範囲として扱う。

## まとめ（1〜4 をすべて入れた後、全シナリオ）

同じ seed 済みデータで、改善前のコミット（984bef6）と改善後の apiserver を差し替えて `perfctl load` の全シナリオを流した。CPU は平均コア数、anon は apiserver の無名メモリのピーク。

| シナリオ | 同時接続 | 変更前 rps | 変更後 rps | 比 | 変更前 p50 ms | 変更後 p50 ms | 変更前 p99 ms | 変更後 p99 ms | apiserver CPU | mongo CPU | apiserver anon MiB |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| auth.login | 16 | 2150.2 | 2175.0 | 1.01x | 7.3 | 7.2 | 11.4 | 11.4 | 3.11 → 3.09 | 3.91 → 3.96 | 30 → 30 |
| tasks.get_all_ex（status） | 1 | 55.3 | 59.8 | 1.08x | 17.8 | 16.4 | 23.5 | 23.7 | 0.47 → 0.33 | 0.73 → 0.80 | 27 → 25 |
| tasks.get_all_ex（status） | 16 | 151.5 | 146.6 | 0.97x | 105.0 | 108.7 | 138.5 | 136.0 | 1.25 → 0.78 | 8.09 → 7.34 | 32 → 32 |
| tasks.get_all_ex（名前検索） | 16 | 38.9 | 37.9 | 0.97x | 410.5 | 419.5 | 492.9 | 517.9 | 0.31 → 0.21 | 6.08 → 7.05 | 30 → 30 |
| tasks.get_by_id_ex | 16 | 3753.3 | 3928.5 | 1.05x | 4.0 | 3.8 | 8.4 | 8.1 | 3.48 → 3.33 | 2.95 → 3.05 | 34 → 35 |
| events.add_batch | 16 | 151.6 | 154.0 | 1.02x | 104.5 | 102.8 | 213.8 | 202.0 | 0.96 → 0.99 | 1.84 → 1.93 | 51 → 48 |
| scalar_metrics_iter_histogram | 1 | 10.6 | 18.1 | 1.70x | 93.4 | 54.4 | 113.3 | 73.1 | 1.96 → 1.17 | 0.11 → 0.14 | 55 → 46 |
| scalar_metrics_iter_histogram | 16 | 79.2 | 167.6 | 2.12x | 200.4 | 94.6 | 248.1 | 121.8 | 22.70 → 13.86 | 0.22 → 0.36 | 554 → 251 |
| events.get_task_log | 1 | 41.3 | 54.5 | 1.32x | 24.1 | 17.9 | 30.1 | 24.6 | 0.77 → 0.48 | 0.12 → 0.14 | 58 → 50 |
| events.get_task_log | 16 | 304.8 | 518.6 | 1.70x | 52.2 | 30.4 | 74.1 | 48.7 | 6.14 → 5.59 | 0.29 → 0.41 | 114 → 113 |
| projects.get_all_ex（stats） | 1 | 21.7 | 28.6 | 1.31x | 45.0 | 34.3 | 57.9 | 49.0 | 0.12 → 0.16 | 0.98 → 0.95 | 54 → 42 |
| projects.get_all_ex（stats） | 16 | 67.8 | 392.0 | 5.78x | 235.7 | 39.3 | 276.2 | 63.6 | 0.32 → 1.91 | 9.82 → 12.58 | 61 → 50 |
| workers.status_report | 16 | 3771.6 | 3695.1 | 0.98x | 4.2 | 4.2 | 7.5 | 7.6 | 2.85 → 2.81 | 0.11 → 0.10 | 60 → 50 |

- histogram の同時接続 16 で apiserver の anon ピークは 554 → 251 MiB（ES 応答を汎用 map に展開しなくなったため）。
- `queues.get_all_ex` は表から外した。結果が登録中のワーカー数（`workers.status_report` が登録し、タイムアウトで消える）で大きく変わり、全シナリオの連続実行では前後の条件が揃わなかった（同時接続 1 で 154 rps と 33 rps）。同じ状態で続けて測ると、変更前 26.7 / 299.8 rps、変更後 26.7 / 302.4 rps（同時接続 1 / 16）で差はない。
- `tasks.get_all_ex`、`auth.login`、`add_batch`、`status_report` の rps は誤差の範囲。`tasks.get_all_ex` は Mongo 律速で、変わったのは apiserver の CPU（3 を参照）。

## 1. Elasticsearch 応答のデコード

### 変更

- `internal/infrastructure/elastic/esjson`: ES 応答用の小さな JSON リーダーを追加した。応答本体はプールしたバッファに読み、`encoding/json` の反射（`reflect.mapassign`、`any` への展開）を通らずに走査する。汎用形（`map[string]any` / `[]any` / `json.Number` / string / bool / nil）が必要な箇所は `DecodeMap` / `Any` で `encoding/json` + `UseNumber` と同じ値を作る（単体テストとファズテストで標準ライブラリと一致を確認）。
- `eventmetric.Store.SearchHistogram`（新しいポート `EventStore.SearchHistogram`）: `scalar_metrics_iter_histogram` の集計応答を `metrics > variants > <histogram>` のバケットだけ型付き構造体に読み、他のフィールドは読み飛ばす。値（`key`、`key_as_string`、`avg_val.value`）は汎用デコードと同じ型（`json.Number`、string、nil）で保持するので、応答 JSON の数値表現は変わらない。
- `eventingest.Store` の search / scroll: `_scroll_id`、`hits.total.value`、`hits.hits[]._id` と `_source` だけを読む。`_source` はイベントの全フィールドを返す必要があるため汎用形のまま。
- `esjson` 以外の ES クライアント層（`internal/infrastructure/database/elastic.go`）は変更していない。

### 結果（同時接続 16、同じデータで apiserver だけ差し替え）

| シナリオ | 版 | rps | p50 ms | p95 ms | p99 ms | CPU ms/req |
|---|---|---:|---:|---:|---:|---:|
| scalar_metrics_iter_histogram | 変更前 | 67.1 | 232.3 | 296.6 | 352.3 | 289 |
| scalar_metrics_iter_histogram | esjson の汎用デコード | 98.9 | 160.5 | 190.8 | 207.3 | 151 |
| scalar_metrics_iter_histogram | + 型付き histogram | 149.9 | 106.0 | 121.8 | 133.0 | 85 |
| get_task_log（1,000 行） | 変更前 | 288.1 | 50.6 | 93.9 | 114.5 | 25 |
| get_task_log（1,000 行） | 変更後 | 440.7 | 35.5 | 48.9 | 56.3 | 14 |

同時接続 1:

| シナリオ | 版 | rps | p50 ms | p95 ms |
|---|---|---:|---:|---:|
| scalar_metrics_iter_histogram | 変更前 | 9.5 | 104.0 | 118.3 |
| scalar_metrics_iter_histogram | 変更後 | 15.9 | 62.3 | 72.0 |
| get_task_log | 変更前 | 33.3 | 27.8 | 47.3 |
| get_task_log | 変更後 | 47.5 | 20.5 | 25.1 |

histogram は rps 2.2 倍、1 リクエストの CPU は 3.4 分の 1。変更後のプロファイルでは、残りの CPU はバケットの走査（約 26%）、応答の JSON エンコード（約 18%）、GC。

### 互換性の確認

- `test/compat`（Python `clearml/server:2.4.0` と Go を新しいボリュームで起動して比較）: TestDifferential / TestScenarios / TestEndpointSweep の 598 件すべて一致。`events lifecycle` シナリオに、`events.add_batch`（小数・指数表記の値、同じ timestamp のログ行）、`events.get_task_log`（batch_size 指定）、`events.scalar_metrics_iter_histogram`（間引きあり・なし）を追加した。
- Web E2E 58 件が通過。

## 2. `projects.get_all_ex` の統計集計

### 原因

統計の集計（`ProjectBLL.get_project_stats` の移植）は、対象プロジェクトのタスク 10,060 件を読み、`$group` で 1 件ごとに 13 個の累積式（ステータス 10 個の `$cond` と runtime、24 時間以内完了、最大 started）を評価していた。mongosh で同じ `$match` の形を比べると、`$match` + 件数だけの集計は約 18 ms、元の集計は約 45〜50 ms で、時間の大半は文書の読み出しではなく累積式の評価だった。`system_tags` は配列（multikey）なので、索引だけで済ませる（covered query）ことはできない。

### 変更

`$group` のキーを `{project, status}` にし、累積式を 4 個（件数、runtime、24 時間以内完了、最大 started）に減らした。ステータス別の件数と、`completed_tasks_24h` から除くステータス（queued / in_progress / failed）の判定は、グループのキーを使って Go 側で行う。runtime はタスクごとに `floor((completed - started) / 1000)` してから足す Python の式をそのまま使うので、合計値は変わらない。status が無い・null のタスクは Python と同じく `unknown` に数え、文字列以外の status はどのステータスにも数えない。

キャッシュは入れていない。Python 版はこの統計をキャッシュしておらず、タスク作成直後の統計が変わらないことを互換性の前提にした。

新しい集計と Python の集計を同じデータ（status の欠損・null・未知の値、started / completed の欠損や逆転、archived を含む 240 件）で実行して結果が一致することを、`internal/infrastructure/mongo/project/stats_integration_test.go` で確認する（`CLEARML_TEST_MONGO_URI` を設定したときだけ実行）。

mongosh で単体の集計を 30 回ずつ: 元の形 45〜50 ms、新しい形 24〜27 ms。

### 結果（同じデータで apiserver だけ差し替え）

| 同時接続 | 版 | rps | p50 ms | p95 ms | p99 ms | mongo CPU コア | mongo CPU ms/req |
|---:|---|---:|---:|---:|---:|---:|---:|
| 1 | 変更前 | 20.1 | 49.0 | 58.2 | 63.3 | 1.02 | 51 |
| 1 | 変更後 | 37.8 | 25.8 | 31.6 | 37.8 | 0.90 | 24 |
| 16 | 変更前 | 68.9 | 230.4 | 261.3 | 281.8 | 10.22 | 148 |
| 16 | 変更後 | 421.4 | 37.3 | 45.0 | 50.3 | 13.08 | 31 |

同時接続 16 では Mongo の 1 リクエスト当たり CPU が 4.8 分の 1 になり、rps は 6.1 倍。単体の集計時間の差（約 2 倍）より大きいのは、変更前は Mongo の CPU が飽和して待ちが積み上がっていたため。

### 互換性の確認

- 同じ seed 済みデータに変更前と変更後の apiserver を並べ、同じ読み取りリクエスト 238 件（`tasks.get_all_ex`、`projects.get_all_ex` の stats 各種、histogram、ログなど）の応答を `meta.id` / `meta.trx` 以外で比べ、数値リテラルを含めて全件一致した。
- `test/compat` 598 件一致、Web E2E 58 件通過。

## 3. `tasks.get_all_ex` の apiserver 側の割り当て

### 調べたこと

- `only_fields` は Mongo の `projection` として渡っている（Mongo のプロファイラで確認。`find` に `last_metrics`、`name` などの投影がある）。
- status 絞り込みのクエリは Python 版と同じ形（`sort: {last_update: -1, _id: 1}`、Python も `id` を末尾に足す）。`{status, last_update}` 索引で完了タスク 3,334 件をすべて読み、メモリ上で並べ替えて skip する。`{status, last_update: -1, _id}` などの索引を試したが、先頭ページは 22 ms → 6 ms になる一方、skip 2,000 では 21 ms → 30〜53 ms に悪化したので入れていない。rps は Mongo（同時接続 16 で 8〜10 コア）で頭打ちで、apiserver の変更では変わらない。
- apiserver の割り当ては、`bufio.NewReaderSize` が約 24%（mongo-driver の `Cursor.All` が文書ごとに 4 KiB の `bufio.Reader` を作る）、`setDefault` が約 12%、`normalize` が約 9%。

### 変更

- `taskread` の Mongo 読み出しを `Cursor.All` から `cursor.Next` + `bson.Unmarshal`（ドライバー内部でプールした reader を使う）に変えた。デコード結果が `Cursor.All` と同じになることを単体テストで確認する。
- `normalize` は、デコード直後で呼び出し側が所有する map / slice をコピーせずにその場で変換する。
- `include` の投影があるときは、投影の先頭セグメントのフィールドにだけ mongoengine の既定値を入れる。既定値はフィールドごとに独立しているので、投影後の文書は変わらない（全クラス・複数の投影で、全フィールドに既定値を入れてから投影した結果と一致することを単体テストで確認）。

### 結果（同時接続 16、apiserver の CPU）

| シナリオ | 版 | rps | p50 ms | apiserver CPU コア | apiserver CPU ms/req |
|---|---|---:|---:|---:|---:|
| status 絞り込み | 変更前 | 154.6 | 102.7 | 1.28 | 7.1 |
| status 絞り込み | 変更後 | 149.5 | 106.6 | 0.88 | 4.9 |
| 名前検索 | 変更前 | 38.5 | 414.7 | 0.32 | 6.7 |
| 名前検索 | 変更後 | 38.8 | 410.6 | 0.23 | 4.6 |

rps と応答時間は誤差の範囲（Mongo 律速）。apiserver の 1 リクエスト当たり CPU は約 3 割減。

### 名前の部分一致検索（未対応）

`_any_` の部分一致は、Python と同じく `name` と `_id` への大文字小文字を無視した正規表現の `$or` になる。正規表現は索引の範囲で絞れず、`{company, name}` と `_id` の索引キー約 2 万件を走査し、2,000 文書を読む。単独では約 24 ms だが、同時接続 16 では Mongo の 1 クエリ当たり CPU が 75〜94 ms（スロークエリログの `cpuNanos`）に増え、38 rps で頭打ちになる。結果を変えずに索引で絞る方法（n-gram の補助フィールドなど）はスキーマと書き込み側の変更が要り、Python 版が書いたデータとの互換も崩れるため、この作業では入れていない。

## 4. API 応答の JSON エンコード

### 原因

1〜3 の後のプロファイルで、応答の書き出し（`writeResponse` の `json.Encoder.Encode`）が histogram の CPU の約 18%、get_task_log の約 23% を占めた。応答の `data` はほぼ `map[string]any` / `[]any` / 数値 / 文字列で、`encoding/json` はこれを反射で 1 値ずつ処理する。

### 変更

`internal/infrastructure/http/jsonenc.go` に、`map[string]any`、`[]any`、`[]map[string]any`、`[]string`、string、bool、整数、float64、`json.Number`、`json.Marshaler` を直接バイト列に書くエンコーダーを追加し、応答の封筒（meta と data）をこれで書く。出力は `encoding/json`（`SetEscapeHTML(false)`）とバイト単位で同じにした: キーはバイト順に並べる、float64 は `encoding/json` と同じ ES6 形式（`1e-7`、`1e+21`）、文字列のエスケープ（`\b`、`\f`、U+2028/2029、不正な UTF-8 は U+FFFD）、`MarshalJSON` の出力は `json.Compact`。それ以外の型、NaN/Inf、不正な `json.Number`、nil ポインタは `encoding/json` に任せ、エラー時は従来どおり本文を書かない。書き出し用のバッファはプールする。

一致の確認: 固定の境界値、ランダムに生成した 2 万個の値、200 個の封筒で `encoding/json` の出力と比べる単体テストと、文字列・float のファズテスト。`json.Number` の文法検査は `internal/infrastructure/jsonlit` に置き、`encoding/json` とのファズテストで一致を確かめた（同じ検査を `esjson` も使う）。

マイクロベンチマーク（100 行のタスク一覧相当）: `encoding/json` 161 µs・25.7 KB・206 allocs、新しいエンコーダー 106 µs・4.8 KB・100 allocs。

### 結果（同時接続 16、同じデータで apiserver だけ差し替え）

| シナリオ | 版 | rps | p50 ms | p99 ms | CPU ms/req |
|---|---|---:|---:|---:|---:|
| scalar_metrics_iter_histogram | 変更前 | 156.2 | 102.3 | 121.6 | 83 |
| scalar_metrics_iter_histogram | 変更後 | 176.0 | 91.1 | 110.0 | 75 |
| get_task_log | 変更前 | 407.8 | 39.1 | 58.7 | 12.5 |
| get_task_log | 変更後 | 493.8 | 32.0 | 49.5 | 9.3 |
| tasks.get_by_id_ex | 変更前 | 3,819 | 3.94 | 8.42 | 0.8 |
| tasks.get_by_id_ex | 変更後 | 4,060 | 3.69 | 8.04 | 0.8 |
| queues.get_all_ex | 変更前 | 1,127 | 13.9 | 22.2 | - |
| queues.get_all_ex | 変更後 | 1,138 | 13.7 | 21.7 | - |

get_task_log は rps 1.2 倍、CPU 26% 減。histogram は CPU 10% 減。get_by_id_ex と queues は誤差の範囲。

## 入れなかったもの

- **GOMAXPROCS / GOMEMLIMIT**: Go 1.25 以降はコンテナの CPU 制限（cgroup）から GOMAXPROCS を自動で決めるので、apiserver 側の設定は不要。GOMEMLIMIT はメモリ制限のある条件で計測していないため既定を入れていない。
- **応答の圧縮**: Python 版は Flask-Compress（1.23、zstd / br / gzip / deflate、500 バイト以上）で apiserver の応答を圧縮する。例として `tasks.get_all_ex {}`（新しいボリュームの初期データ）は Python が br で 413,880 バイト、Go は非圧縮で 1,520,099 バイト。ブラウザからの通信は web コンテナの nginx（`gzip on`、`application/json`）が圧縮しているので、差が出るのは SDK などが apiserver に直接つなぐ場合。同一ホストの計測では圧縮の CPU 増しか測れず、効果をこの手順で示せないので入れていない。互換の観点では、Python と同じアルゴリズム選択（zstd > br > gzip）を入れるかを別途決める必要がある。

## 残っている課題

- ES クライアントの接続プール: `database.NewElastic` は `elasticsearch.Config` に Transport を渡しておらず、ホスト当たりのアイドル接続が 2 本しか再利用されない。高負荷で接続の作成と TIME_WAIT が増え、上記のポート枯渇が起きる。`http.Transport` の `MaxIdleConnsPerHost` を同時実行数に見合う値（例: 64〜256）にするのが妥当。このファイルは OpenSearch 対応の作業と競合するため、この変更には含めていない。
