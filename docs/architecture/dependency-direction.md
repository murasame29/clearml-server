# 依存方向の整理

## 方針

`internal/application` から `internal/infrastructure` への依存をなくし、
依存方向を次に統一する。

```
internal/container (wiring)
        ↓
internal/infrastructure → internal/application → internal/model
```

- `internal/model`: ドメイン型、インターフェース、エラー。外部技術に依存しない。
- `internal/application`: ユースケースと port。インフラ実装を import しない。
- `internal/infrastructure`: MongoDB / Redis / Elasticsearch / 認証などの実装。
- `internal/container`: 実装を生成し、application の port に注入する composition root。

workload-knocker の `internal/workload/model` がインターフェースを定義し、
`internal/app/container` が実装を組み立てる構成と同じ考え方である。

## 層ごとの規則

| 層 | import してよいもの | import してはいけないもの |
| --- | --- | --- |
| `internal/model` | 標準ライブラリと `internal/model` 配下 | 外部モジュール全般、`internal/config`、`internal/infrastructure`、`internal/container` |
| `internal/application` | 標準ライブラリ、`internal/model`、`internal/application` | DB / キャッシュ / 検索 / クラウド SDK のドライバ（mongo-driver、go-redis、go-elasticsearch、aws / gcs / azure SDK など）、`internal/config`、`internal/infrastructure`、`internal/container` |
| `internal/infrastructure` | 上記すべて、ドライバ、`internal/config` | `internal/container` |
| `internal/container` | すべて | なし |

- クライアントを保持する `Dependencies` は `internal/container` にある。
- application は、使う側で interface（port）を定義する。Mongo / Redis / Elasticsearch / ローカルファイルの実装は infrastructure に置く。
- 設定ファイルや環境変数から application の設定値を作る処理は infrastructure か container に置く。
  application は `Settings` 型だけを持つ。
- DB に保存するタイムスタンプ（`created`、`last_update`、`last_change` など）はリポジトリが `clock.NowFunc` で生成する。
  application はリポジトリに現在時刻にするフィールド名を渡し、応答に必要な時刻はリポジトリの戻り値から受け取る。
  例外として、application の計算にも使う時刻（イベントの `timestamp` の既定値、キューのメトリクスの計測時刻）と、
  保存しない判定用の時刻（期限、集計範囲、キャッシュ判定）は application が作る。

## 確認方法

`internal/archtest` の Go テストが `go list -deps` で上の規則を検査する。
`make test`（CI の `go test` ステップ）で実行され、違反すると失敗する。

```bash
go test ./internal/archtest
```

- `internal/model` が標準ライブラリ以外に依存していないこと。
- `internal/model` と `internal/application` が、ドライバ、`internal/config`、`internal/infrastructure`、`internal/container` へ（推移的にも）依存していないこと。
- `internal/infrastructure` が `internal/container` に依存していないこと。
- `internal/model` と `internal/application` のテストが、同じ禁止対象を import していないこと。
  例外は `internal/archtest/dependency_test.go` の `testImportAllowlist` に理由とともに列挙する
  （現在は `application/auth` と `application/user` が、実際のトークン実装と in-memory ストアを使うテストのために `infrastructure/auth` を import している）。

## 検証

リファクタリング後に次を実行した。

- `go test ./...`
- `go vet ./...`
- `go build ./cmd/...`
- HTTP 差分検証: seed 18/18、シナリオ 11/11、全エンドポイント sweep 564/564 で差分なし
- Python 公式 API テスト: failure 0、環境依存エラー 5 件、skip 2 件