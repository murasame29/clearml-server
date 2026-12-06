# Go 実装の互換性検証記録

基準日: 2026-12-05 (JST)

対象ブランチ: `feature/go-server-rewrite`

## 検証環境

Python 参照実装と Go 実装を同一ホストで並走させた。

| 役割 | URL |
|---|---|
| Python API | `http://127.0.0.1:8008` |
| Go API | `http://127.0.0.1:18008` |
| Python fileserver | `http://127.0.0.1:8081` |
| Go fileserver | `http://127.0.0.1:18081` |

Go 側のデータは、検証開始時に Python 側の MongoDB を dump/restore して揃えた。
Elasticsearch と Redis は Go 側を空にしてから検証した。

## 自動検証

次を実行し、すべて成功した。

```bash
export GOFLAGS=-mod=readonly
go test ./...
go vet ./...
go build ./cmd/...
docker compose -f docker/compose.go.yaml config --quiet
docker build -f docker/Dockerfile.server --target apiserver .
python3 hack/api_inventory.py --check
```

## HTTP 差分検証

`test/compat` の integration test を Python 参照実装と Go 実装に対して実行した。

| suite | ケース数 | 差分 |
|---|---:|---:|
| `TestDifferential` (seed) | 18 | 0 |
| `TestScenarios` (認証付きシナリオ) | 11 | 0 |
| `TestEndpointSweep` (空ボディ全エンドポイント) | 564 | 0 |

`TestEndpointSweep` は、全エンドポイントを未バージョン指定と宣言済みバージョンで呼び出し、
ルーティング、バージョン解決、認証、リクエスト検証を比較する。

## Python 公式 API テスト

`test/python-api`（本家の API テストをそのまま保存したもの）を、参照イメージ `clearml/server:2.4.0` の中から Go スタックに対して実行した（手順は `test/python-api/README.md`）。
最良の実行では 150 件中、環境依存の 5 件だけがエラーで、2 件が skip、それ以外は成功した。

環境依存のエラーは次のとおり。

- `test_project_aggregations`: `apiclient.user_auth_only` の資格情報が必要。
- `test_users` の 4 件: tests ユーザー (role=user) では `auth.create_user` が 403。
  system ユーザーでは `users.get_current_user` が backend user 不在で失敗する。

これらは Go 実装固有の差分ではない。Python 参照実装に対して同じテストを実行した場合も
同じ 5 件がエラーになる。

### 時刻に依存するテストの不安定性

`workers.test_get_count` と `test_subprojects.test_get_all_with_stats` は、
ホストの wall clock が NTP 調整で巻き戻ると失敗することがある。
検証ホストでは約 30 秒ごとに wall clock が約 3 秒戻ることを実測した。

- `test_get_count` は `sleep(5)` 後に `last_seen=4` で worker が消えることを期待するが、
  sleep 中に時計が約 3 秒戻ると経過時間が約 2 秒になり、worker が残る。
- `test_get_all_with_stats` は 1 秒間のタスク実行時間の合計を期待するが、
  同じ理由で `2` ではなく `1` になることがある。

どちらも Python 参照実装でも再現する。Go 実装の不具合ではないため、
Go 側の時刻処理を Python と変えてまで合わせることはしない。

## pre-populate 検証

Go 実装は `apiserver.pre_populate` に対応した。空の MongoDB に対して Go スタックを起動し、
`examples-1.9.1.zip`、`nvidia.zip`、`services.zip` を投入できることを確認した。

検証方法:

- Python 参照実装と Go 実装を、それぞれ空の MongoDB / Elasticsearch / Redis で起動した。
- 両者で pre-populate を実行し、`tasks.get_all`、`models.get_all`、`projects.get_all`、`queues.get_all` の内容を比較した。
  ランダムな queue ID を除き、構造と値は一致した。
- この新規構築済みスタック同士で HTTP 差分検証を実行し、seed 18/18、認証付きシナリオ 11/11、
  全エンドポイント sweep 564/564 で差分がないことを確認した。
- Go スタックを再起動し、pre-populate が再実行されないことを確認した。

## MongoDB インデックス

Python 版は mongoengine のモデル定義から MongoDB のインデックスを作成する。
Go 版も migration 後に同じインデックスを作成するようにした。

対象には次を含む。

- task / model / project の検索・ソート用インデックスと text インデックス
- project の `(name, company)` 一意制約
- queue の `(name, company)` 一意制約
- storage_settings の `company` 一意制約
- versions の `(created, num)` インデックス
- auth user の `email` 一意・sparse インデックス

新規 DB で Python 版と同じインデックス名・キーが作られることを確認した。

## 依存方向リファクタリング

`internal/application` から `internal/infrastructure` への import をなくした。
実装の生成は `internal/container` に集約し、依存方向を
`infrastructure → application → model` に統一した。

リファクタリング後も次を確認した。

- `go test ./...`、`go vet ./...`、`go build ./cmd/...`
- HTTP 差分検証: seed 18/18、シナリオ 11/11、全エンドポイント sweep 564/564 で差分なし
- Python 公式 API テスト: failure 0、環境依存エラー 5 件、skip 2 件

詳細は [architecture/dependency-direction.md](../architecture/dependency-direction.md) を参照。

## 結論

API のルーティング、バージョン解決、認証、リクエスト検証、空ボディ応答、
認証付きの主要シナリオ、pre-populate による初期データ投入、および Python 公式 API テストの大部分は
Go 実装で互換であることを確認した。

Python 公式 API テストは、最良の実行で 150 件中 failure 0、環境依存エラー 5 件、skip 2 件だった。
環境依存エラーは `test_project_aggregations` と `test_users` 4 件で、Python 参照実装でも同じ結果になる。

Go の実行経路から Python 実装と Python ランタイムは外れている。
Web UI は `web/` の React + Vite + TypeScript 実装へ置き換え、nginx の別コンテナで配信する。
Playwright によりログイン、dashboard、projects、experiments、models、queues、workers、reports、
pipelines、serving、settings の画面 E2E を検証している。