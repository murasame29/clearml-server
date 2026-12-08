# AWS で動かす

EKS(IRSA)から DocumentDB に IAM の認証情報で接続するための設定。

| 文書 | 内容 |
|---|---|
| [documentdb.md](documentdb.md) | DocumentDB の互換性調査、推奨バージョン、互換モード、`MONGODB-AWS` の設定 |
| [local-verification.md](local-verification.md) | モックでの認証検証の手順と結果、実 AWS との差 |
| [real-aws-verification.md](real-aws-verification.md) | 実際の DocumentDB 8.0.3 と Valkey 8.0 に IRSA で接続した検証(Valkey は Redis を廃止する前の記録)と、見つかった非互換 |
| [opensearch.md](opensearch.md) | OpenSearch Service の SigV4 / basic 認証、API 互換性、OpenSearch 3.9 の実機検証 |

## 認証情報の取得(共通)

Go の apiserver と async-delete は、AWS SDK for Go v2 の既定の認証情報チェーンを使う。EKS で ServiceAccount に IAM ロールを割り当てると、Pod に次の環境変数が入り、SDK が `AssumeRoleWithWebIdentity` を呼ぶ。

| 環境変数 | 内容 |
|---|---|
| `AWS_ROLE_ARN` | 引き受けるロール |
| `AWS_WEB_IDENTITY_TOKEN_FILE` | ServiceAccount トークンのパス |
| `AWS_REGION` | リージョン |
| `AWS_ENDPOINT_URL_STS` | 省略可。STS の接続先を変える(モックの検証に使う) |

## 設定の一覧

| 対象 | 環境変数 | 例 |
|---|---|---|
| MongoDB | `CLEARML_MONGODB_BACKEND_URI`、`CLEARML_MONGODB_AUTH_URI` | `mongodb://host:27017/backend?tls=true&tlsCAFile=...&authSource=%24external&authMechanism=MONGODB-AWS` |
| DocumentDB 互換モード | `CLEARML_MONGODB_DOCUMENTDB_COMPAT` | `true` |

環境変数は既存の HOCON の上書き(`CLEARML__...`)とは別の `CLEARML_` 系で、`internal/config/config.go` の `Mongo` に対応する。

### Kubernetes のマニフェスト例

```yaml
serviceAccountName: clearml          # IRSA の注釈でロールに結び付ける
env:
  - name: CLEARML_MONGODB_DOCUMENTDB_COMPAT
    value: "true"
  - name: CLEARML_MONGODB_BACKEND_URI
    value: "mongodb://clearml.cluster-xxxx.ap-northeast-1.docdb.amazonaws.com:27017/backend?tls=true&tlsCAFile=/etc/ssl/docdb/global-bundle.pem&replicaSet=rs0&retryWrites=false&authSource=%24external&authMechanism=MONGODB-AWS"
  - name: CLEARML_MONGODB_AUTH_URI
    value: "mongodb://clearml.cluster-xxxx.ap-northeast-1.docdb.amazonaws.com:27017/auth?tls=true&tlsCAFile=/etc/ssl/docdb/global-bundle.pem&replicaSet=rs0&retryWrites=false&authSource=%24external&authMechanism=MONGODB-AWS"
```

Redis(ElastiCache)は使わない。以前 Redis に置いていた状態は MongoDB とプロセス内メモリに移った。
