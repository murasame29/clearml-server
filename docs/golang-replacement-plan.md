# ClearML Server Go 置き換え計画

ステータス: 全 205 エンドポイントを Go で実装済み。Go 実行経路から Python 実装とランタイムは外れている。残りは Python コードの削除と、実データ相当の環境での移行検証。API/データ互換の検証結果は [compat/verification.md](compat/verification.md) を参照。

基準日: 2026-12-04

upstream: https://github.com/clearml/clearml-server

fork: https://github.com/murasame29/clearml-server

基準コミット: `01c46945cc15ddb9d007310f6c60128a46d76fcc`

## 目的

ClearML Server を fork し、bugfix と機能追加を行いながら、最終的にはサーバー側の Python 実装を Go に置き換える。
利用者から見た ClearML 互換性を維持し、既存の ClearML SDK、ClearML Agent、Web UI、保存済みデータを継続利用できる状態を目指す。

最終形では次を満たす。

- API サーバー、ファイルサーバー、非同期ジョブを Go で実行し、Web UI は React + nginx の別コンテナで配信する。
- 本番コンテナに Python ランタイムを残さない。
- API の URL、HTTP メソッド、リクエスト・レスポンス形式、エラー、認証、API バージョン交渉を維持する。
- MongoDB、Elasticsearch、Redis の既存データと設定を引き継げるようにする。
- 既存の Docker Compose 構成について、イメージと起動コマンドの変更だけで移行できるようにする。
- ClearML Server の SSPL v1 と各コンポーネントのライセンスを遵守する。

## スコープ外

次は互換性が確立するまで着手しない。

- MongoDB、Elasticsearch、Redis を別のデータストアへ置き換えること。
- API やデータベーススキーマの独自変更。
- Web UI を React + nginx の別コンテナとして再実装する。
- ClearML Agent / Agent Services の Go への置き換え。
- 互換性を犠牲にした内部構造の簡素化。

Web UI は `clearml/clearml-web` が別リポジトリで管理されており、ライセンスは Apache-2.0 である。
この fork では UI を React + Vite + TypeScript で再実装し、nginx の別コンテナで配信する。
Go サーバーイメージには Web UI の静的資産を含めない。
Agent Services も別イメージであり、置き換え対象ではなく接続互換性の対象とする。

## 初回調査で確認した構成

- `apiserver`: Flask、mongoengine ベースの API サーバー。
- `fileserver`: Flask ベースのファイルサーバー。
- `async_delete`: Redis、MongoDB、Elasticsearch、ファイルサーバーを使う非同期削除ジョブ。
- `webserver`: 別途ビルドされた Web UI を配信する構成。
- データストア: MongoDB、Elasticsearch、Redis。
- API は tasks、models、projects、queues、events、auth、users、organization、reports、pipelines、serving、workers、storage、server などのドメインに分かれる。
- Python ファイルは 231 個、既存 API テストは 37 ファイル、`@endpoint(` 定義は約 215 か所ある。
- API には同一エンドポイントの複数バージョン実装と、後方互換用の変換処理が含まれる。

この規模から、一括書き換えではなく、互換性テストを門にした段階移行を採用する。

## 基本方針

### 1. 互換性を最優先する

内部実装の美しさより、既存クライアントと既存データに対する振る舞いを優先する。
特に次を互換性契約として扱う。

- URL、HTTP メソッド、ステータスコード、レスポンスのフィールド省略規則。
- API バージョンごとのリクエスト・レスポンス差異。
- 認証トークン、資格情報、Cookie、ユーザーと workspace の権限。
- ID、時刻、ページング、ソート、検索・フィルタ構文。
- バリデーションエラーと ClearML 固有のエラーコード。
- MongoDB のドキュメント構造、Elasticsearch の index / mapping、Redis のキーと TTL。
- 非同期処理の順序、再試行、冪等性。

互換性の根拠は Python コードを読み替えた推測だけにせず、実行結果と自動テストで確認する。

### 2. データ層は最初から共有する

初期の Go 実装は既存の MongoDB、Elasticsearch、Redis をそのまま使う。
独自スキーマへの移行やデータ移行ツールの開発を Go 化の前提条件にしない。

これにより、移行期間中の切り戻しと、既存環境からのアップグレードを単純に保つ。
スキーマ変更が必要な機能は、互換レイヤーと移行手順を別途設計する。

### 3. Strangler 方式で置き換える

移行期間だけリバースプロキシを置き、エンドポイント単位で Python 版と Go 版へ振り分ける。
未実装の API は Python 版へ流し、実装済みの API から Go 版へ切り替える。

同じデータに対する書き込み権限を両実装へ無秩序に持たせない。
切り替え単位ごとに authoritative な実装を一つ決め、二重書き込みは原則行わない。

### 4. Python 版を互換性の基準実装として残す

互換性検証が終わるまで Python 版を残す。検証が済んだ後、Python 実装（`apiserver/`、`fileserver/` の Python コードと Python イメージのビルド）は削除してよい（2026-12-06 決定）。
Go が実行時に読む設定とデータ（`apiserver/config`、`apiserver/elastic/index_templates`、`apiserver/apierrors/errors.conf` など）は残すか移す。
Python 版は differential test の比較対象、障害時の切り戻し先、仕様調査の基準として使う。

## 互換性テスト基盤

実装より先に、次を用意する。

1. 現行の Docker Compose で Python 版を起動し、既存の API テスト結果を記録する。
2. 対応対象の ClearML SDK / Agent バージョンを固定し、代表的な E2E シナリオを定義する。
3. 同一の初期データから Python 版と Go 版を起動し、同じ HTTP 要求を送る。
4. レスポンスを正規化して比較する。ID、時刻、トークンなど非決定的な値は比較規則を個別に定義する。
5. HTTP レスポンスだけでなく、MongoDB、Elasticsearch、Redis への副作用も比較する。
6. エラー応答、権限不足、workspace 越境、存在しない ID、不正な検索条件を正常系と同じ密度で検査する。
7. エンドポイントごとの実装状況とテスト状況を互換性マトリクスで管理する。

比較対象のレスポンスに差異がある場合は、意図した差異であることをテスト上に明記しない限り失敗とする。
既存テストの assertion を Go 実装に合わせて弱めない。

### 最低限の E2E シナリオ

- ログイン、トークン検証、資格情報の作成と失効。
- project / task / model / queue の作成、検索、更新、削除。
- task の enqueue、dequeue、開始、停止、完了、失敗、clone。
- scalar、plot、debug image、ログ、artifact の送信と取得。
- model の登録、公開、取得、削除。
- ファイルのアップロード、ダウンロード、削除。
- worker 登録、状態報告、queue 指標。
- organization、report、pipeline、serving の代表操作。
- Web UI のログイン、project 一覧、task 一覧、task 詳細、metrics、model、queue。
- 旧バージョンで作成したデータディレクトリを使った起動とアップグレード。

## 段階的な実装計画

### M0: ベースライン固定

- upstream のコミットとコンテナイメージの対応を記録する。
- API、設定項目、環境変数、データストア、ジョブの棚卸しを行う。
- 既存テストを実行し、既知の失敗と環境依存の失敗を分ける。
- 対応対象の ClearML SDK / Agent / Web UI バージョンを決める。
- エンドポイント一覧と互換性マトリクスを生成する。

完了条件: 現行 Python 版の起動方法、テスト方法、対応範囲が第三者にも再現できる。

### M1: Go の骨格と互換性テスト

- Go モジュール、ビルド、lint、unit test、integration test の骨格を作る。
- 設定読み込み、構造化ログ、エラー応答、DB 接続、ヘルスチェックを実装する。
- Python 版と Go 版を並べて起動するテスト環境を作る。
- differential test と SDK E2E を CI に組み込む。

完了条件: Go 版が未実装 API を Python 版へ委譲でき、テスト基盤自体が既知の差異を検出できる。

### M2: 低リスクなコンポーネント

- ファイルサーバーを Go 化する。
- Web UI の静的配信を Go 化する。
- `debug.ping`、`server.info`、ログイン方式取得などの読み取り系 API を移植する。
- 認証トークン検証の共通処理を実装する。

完了条件: ファイル操作と静的配信が既存クライアントから使え、長時間配信・大きなファイル・Range request・認証失敗を確認できる。

### M3: 認証と主要メタデータ API

- auth、login、users を移植する。
- projects、tasks、models、queues を依存順に移植する。
- workspace 権限、公開・非公開、タグ、ページング、フィルタ、batch 操作を検証する。
- Web UI の主要な参照・編集操作を Go 版へ切り替える。

完了条件: SDK と Agent の基本ワークフローが Go 版だけで完結し、既存データを使った更新と切り戻しができる。

### M4: events と残りの API

- events、metrics、logs、plots、debug samples を移植する。
- Elasticsearch の mapping、集計、時系列データ、大量イベント投入の互換性を確認する。
- organization、reports、pipelines、serving、workers、storage を移植する。
- async delete、pre-populate、アップグレード補助処理を Go 化する。

完了条件: 互換性マトリクスの対象 API がすべて Go 版で実装され、既知の未対応項目が明示されている。

### M5: 置き換えとリリース候補

- Docker Compose とイメージを Go 版へ切り替える。
- 現行 Python 版からのアップグレード、バックアップ、リストア、切り戻しを実データ相当の環境で検証する。
- 負荷試験、長時間 soak test、メモリリーク、接続枯渇、再起動時の挙動を確認する。
- Python ランタイムと Python 実装を本番経路から外す。
- SSPL 上のソース提供方法と変更通知を整える。

完了条件: Python 版なしで全 E2E と互換性テストが通り、既存環境からの移行手順と切り戻し手順が検証済みである。

## Go 側の構成

実装した構成は次のとおり。層の依存規則は [architecture/dependency-direction.md](architecture/dependency-direction.md) にある。

- `cmd/apiserver`、`cmd/fileserver`、`cmd/async-delete`: 各サービスのエントリポイント。
- `cmd/webserver`: 静的配信用のエントリポイント。Compose の Web UI は `web/Dockerfile`（nginx）で配信する。
- `cmd/healthprobe`: distroless イメージ用のヘルスチェック。
- `internal/model`: ドメイン型、インターフェース、エラー（`apierr`）。
- `internal/application`: ドメイン単位のユースケースと port（auth、project、queue、taskedit、tasklifecycle、eventingest など）。
- `internal/infrastructure`: MongoDB、Elasticsearch、Redis、認証、ストレージ、HTTP の実装。
- `internal/container`: 実装を組み立てる composition root。
- `internal/apicompat`: API バージョンとモデルの互換定義。
- `internal/archtest`: 依存方向の検査。
- `test/compat`: Python 版との differential test。`test/upgrade`: Python で初期化した DB からの切り替え検証。

最初から過度な共通化をせず、移植した縦割り機能ごとに domain / application / infrastructure をそろえる。

## bugfix・機能追加の進め方

- upstream へ出す bugfix は `upstream/master` から独立したブランチに切り、最小差分で PR を作る。
- Go 置き換え用の長期ブランチに、個人向け CI、無関係なドキュメント変更、別機能の修正を混ぜない。
- 互換性に関わる bugfix は、先に再現テストを Python 版へ追加し、その後に Go 版でも同じテストを通す。
- 新機能は既存の API 互換性を壊さない形で追加し、互換性マトリクスと E2E を更新する。
- upstream の取り込みは定期的に rebase で行い、長期ブランチに merge commit を作らない。
- 1 PR は 1 つの論理変更に限定し、生成コードと機能変更を分ける。

## ライセンスと公開方針

ClearML Server は Server Side Public License v1.0（SSPL v1）で提供されている。
この fork と Go 置き換え版も、ClearML Server の派生実装として SSPL v1 に従う前提で進める。

- ルートの `LICENSE` と既存の著作権表示を維持する。
- Go で新規作成するファイルも独自に MIT / Apache-2.0 などへ変更しない。
- 改変版には、改変したこと、日付、fork のソース取得先を明示する。
- バイナリやコンテナを配布する場合は、対応するソースコードも SSPL v1 で提供する。
- 第三者がネットワーク越しに利用できるサービスとして提供する場合は、SSPL v1 第 13 条の Service Source Code の範囲を確認する。管理、UI、API、自動化、監視、backup、storage、hosting に使うプログラムも対象になりうる。
- 公開サービス化や商用提供の前に、ソース提供範囲と運用構成を法務の観点でも確認する。
- `clearml-web`、MongoDB、Elasticsearch、Redis、Go 依存ライブラリは別ライセンスのため、それぞれの LICENSE / NOTICE を維持し、SSPL と混同しない。
- ClearML の名称とロゴについて、公式版や ClearML 社による承認と誤認される表示を避ける。

## 主なリスク

- mongoengine の暗黙的な型変換、query、projection が API 互換性に強く影響している。
- Elasticsearch の mapping と集計結果が、単純な HTTP 互換テストだけでは検出できない差異を持つ。
- Redis のキー、TTL、分散ロック、非同期処理が API の可視性に影響する。
- Web UI が文書化されていないレスポンス差異やエラー形式に依存している可能性がある。
- API のバージョン交渉と後方互換コードが、単純な route 数の比較より実装範囲を大きくする。
- 長期間の並行開発で upstream との差分が広がる。
- 「全 Go 化」と「Web UI の作り替え」を同時に進めると、互換性問題と UI 問題を切り分けられなくなる。

対策は、早期の互換性テスト、データ層共有、ドメイン単位の切り替え、upstream 追随、Web UI 置き換えの分離である。

## 実装前に作る ADR

1. Go のモジュール構成、HTTP router、設定管理、ログ。
2. MongoDB / Elasticsearch / Redis の互換性維持とデータ移行方針。
3. 認証トークン、Cookie、資格情報、workspace 権限の互換方式。
4. differential test の比較規則と互換性マトリクス。
5. Strangler 用ルーティングと切り戻し方式。
6. Web UI 配信とコンテナパッケージング。
7. SSPL v1 のソース提供、変更通知、公開サービス運用。

## 直近の着手順

1. Python 版の Docker Compose 環境と既存 API テストを動かし、ベースラインを保存する。
2. 全エンドポイント、API バージョン、設定項目、Redis キー、Elasticsearch index の一覧を作る。
3. 対応対象クライアントと E2E シナリオを固定する。
4. 上記 ADR のうち、テスト基盤、データ互換性、認証方式を先に決める。
5. Go の骨格と differential test を作り、最初の縦割り機能としてファイルサーバーを移植する。

この順序なら、Go の実装量が増える前に「互換性をどう証明するか」を検証できる。
