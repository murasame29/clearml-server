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

## 実施済み

- `platformapi` の login / server / storage / serving / workers / pipelines
- `taskread`、`taskedit`、`tasklifecycle`
- `project`、`organization`、`report`、`queue`
- `eventingest`、`eventmetric`、`modelfamily`

これらの `Register` は application から infrastructure を生成しなくなった。
実装の生成は `internal/container` の `platformapi_registration.go` と
`domain_registration.go` に集約している。

あわせて次を移した。

- `queue/esmetrics` を `internal/infrastructure/elastic/queuemetrics` へ移動
- イベントの `IndexAction` / `Hit` / `SearchResult` を application 側へ移動
- `modelfamily` の型とエラーを application 側へ移動し、infrastructure は alias で参照
- `Timestamp` を `internal/model` へ移動

## 残り

`auth` と `user` は、認証ストアの型・エラー・ヘルパーが
`internal/infrastructure/auth` に残っているため、application から infrastructure を参照している。

対象ファイル:

- `internal/application/auth/register.go`
- `internal/application/auth/service.go`
- `internal/application/user/register.go`
- `internal/application/user/service.go`

次段階では、これらの型・エラー・リクエストヘルパーを application 側の contract へ移し、
`auth` / `user` のサービス生成も `internal/container` へ移す。

## 確認方法

次を実行し、許可した auth / user 以外に出力がないことを確認する。

```bash
grep -rn 'github.com/clearml/clearml-server/internal/infrastructure' \
  internal/application --include='*.go' | grep -v '_test.go'
```

期待する出力は上記の auth / user 4 ファイルのみ。

## 検証

リファクタリング後に次を実行した。

- `go test ./...`
- `go vet ./...`
- `go build ./cmd/...`
- HTTP 差分検証: seed 18/18、シナリオ 11/11、全エンドポイント sweep 564/564 で差分なし
- Python 公式 API テスト: failure 0、環境依存エラー 5 件、skip 2 件