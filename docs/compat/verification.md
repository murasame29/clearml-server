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

リポジトリの `apiserver/tests/automated` を Go スタックに対して実行した。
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

## 既知の未実装

### pre-populate

Go 実装は `apiserver.pre_populate` による examples / services / nvidia データの投入を実装していない。
`docker/compose.go.yaml` は Python 版と同じ環境変数を渡しているが、Go イメージには
`/opt/clearml/db-pre-populate` がなく、Go 側の import 処理もない。

そのため、新規 Go インストールでは Python 版と異なり、初期 examples が空になる。
既存 Python 環境の MongoDB データを引き継ぐ場合は、この差分は発生しない。

pre-populate の Go 化は `docs/golang-replacement-plan.md` の残作業として扱う。

## 結論

API のルーティング、バージョン解決、認証、リクエスト検証、空ボディ応答、
認証付きの主要シナリオ、および Python 公式 API テストの大部分は Go 実装で互換であることを確認した。

ただし、pre-populate が未実装のため、新規インストール時の初期データまで含めた
「完全互換」はまだ主張しない。既存データの引き継ぎを前提とした API/データ互換が現時点の検証範囲である。