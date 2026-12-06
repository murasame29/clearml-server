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
