# バックエンド（Go apiserver）の性能改善

`docs/performance/baseline.md` の計測とプロファイルを根拠に入れた改善の記録。改善ごとに、変更前後を同じ手順・同じデータで測った値を載せる。効果が測れなかった変更は入れていない。

## 計測の手順と条件

- データとシナリオは baseline.md と同じ（`perfctl seed` でタスク 10,000、スカラー 50 万、ログ 10 万行。`perfctl load` は closed-loop、ウォームアップ 3 秒 + 計測 20 秒、同時接続 1 と 16）。
- 1 つのスタック（mongo / redis / ES は seed 済みのまま）で apiserver のイメージだけを差し替えて比べる。変更前は改善前のコミットからビルドしたイメージ。負荷はコンテナ IP に直接送る。
- apiserver コンテナに `net.ipv4.tcp_tw_reuse=1` と広い `ip_local_port_range` を設定した。改善後の apiserver は ES への接続数が増え、ES クライアントの既定（`http.DefaultTransport` の `MaxIdleConnsPerHost` = 2）では TIME_WAIT のポートが尽きて `connect: cannot assign requested address` が出た（同時接続 16 の histogram で 72 件、get_task_log で 393 件）。変更前も同じ設定で測り直している。ES クライアントの接続プールは下の「残っている課題」を参照。
- CPU/リクエストは、同時接続 16 の計測区間に取った CPU プロファイルの総サンプル時間をリクエスト数で割った値（概算）。
- 単一ホスト・単一回の計測。差が 1.3 倍未満の行は誤差の範囲として扱う。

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

## 残っている課題

- ES クライアントの接続プール: `database.NewElastic` は `elasticsearch.Config` に Transport を渡しておらず、ホスト当たりのアイドル接続が 2 本しか再利用されない。高負荷で接続の作成と TIME_WAIT が増え、上記のポート枯渇が起きる。`http.Transport` の `MaxIdleConnsPerHost` を同時実行数に見合う値（例: 64〜256）にするのが妥当。このファイルは OpenSearch 対応の作業と競合するため、この変更には含めていない。
