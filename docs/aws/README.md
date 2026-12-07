# AWS で動かす

EKS(IRSA)から DocumentDB、ElastiCache(Valkey)、S3 に IAM の認証情報で接続するための設定。

| 文書 | 内容 |
|---|---|
| [documentdb.md](documentdb.md) | DocumentDB の互換性調査、推奨バージョン、互換モード、`MONGODB-AWS` の設定 |
| [elasticache.md](elasticache.md) | ElastiCache の IAM トークン、設定、serverless の注意 |
| [local-verification.md](local-verification.md) | モックでの認証検証の手順と結果、実 AWS との差 |
| [real-aws-verification.md](real-aws-verification.md) | 実際の DocumentDB 8.0.3 と Valkey 8.0 に IRSA で接続した検証と、見つかった非互換 |
| [opensearch.md](opensearch.md) | OpenSearch Service の SigV4 / basic 認証、API 互換性、OpenSearch 3.9 の実機検証 |

## 認証情報の取得(共通)

Go の apiserver と async-delete は、AWS SDK for Go v2 の既定の認証情報チェーンを使う。EKS で ServiceAccount に IAM ロールを割り当てると、Pod に次の環境変数が入り、SDK が `AssumeRoleWithWebIdentity` を呼ぶ。

| 環境変数 | 内容 |
|---|---|
| `AWS_ROLE_ARN` | 引き受けるロール |
| `AWS_WEB_IDENTITY_TOKEN_FILE` | ServiceAccount トークンのパス |
| `AWS_REGION` | リージョン。ElastiCache の署名と S3 に使う |
| `AWS_ENDPOINT_URL_STS` | 省略可。STS の接続先を変える(モックの検証に使う) |

## 設定の一覧

| 対象 | 環境変数 | 例 |
|---|---|---|
| MongoDB | `CLEARML_MONGODB_BACKEND_URI`、`CLEARML_MONGODB_AUTH_URI` | `mongodb://host:27017/backend?tls=true&tlsCAFile=...&authSource=%24external&authMechanism=MONGODB-AWS` |
| DocumentDB 互換モード | `CLEARML_MONGODB_DOCUMENTDB_COMPAT` | `true` |
| Valkey | `CLEARML_REDIS_SERVICE_HOST`、`CLEARML_REDIS_SERVICE_PORT`、`CLEARML_REDIS_IAM_AUTH`、`CLEARML_REDIS_IAM_USER`、`CLEARML_REDIS_IAM_CACHE_NAME`、`CLEARML_REDIS_IAM_SERVERLESS`、`CLEARML_REDIS_IAM_REGION`、`CLEARML_REDIS_TLS_CA_FILE`、`CLEARML_REDIS_CONN_MAX_LIFETIME` | [elasticache.md](elasticache.md) |

環境変数は既存の HOCON の上書き(`CLEARML__...`)とは別の `CLEARML_` 系で、`internal/config/config.go` の `Mongo` と `Redis` に対応する。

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
  - name: CLEARML_REDIS_SERVICE_HOST
    value: "master.clearml-cache.xxxx.apne1.cache.amazonaws.com"
  - name: CLEARML_REDIS_IAM_AUTH
    value: "true"
  - name: CLEARML_REDIS_IAM_USER
    value: "clearml"
  - name: CLEARML_REDIS_IAM_CACHE_NAME
    value: "clearml-cache"
```

## S3

- fileserver(`internal/infrastructure/fileserver`)は S3 を使わない。Python 版と同じくローカルのディレクトリ(`CLEARML_UPLOAD_FOLDER`)に保存するため、S3 向けの対応は不要。
- async-delete の S3 削除(`internal/infrastructure/storage/asyncjob/s3.go`)は、ストレージ設定の `use_credentials_chain` が `true` のとき SDK の既定チェーンを使う。IRSA はこのチェーンに含まれるので、コードの変更なしで動く。設定が無いバケットはキーとシークレットが要る。結合テスト(`TestS3DeleteWithIRSACredentials`)で、IRSA の認証情報による削除と、秘密鍵が違う署名の拒否を確かめた。
- バケットのホスト(S3 互換のエンドポイント)を持たない設定では、SDK が AWS の S3 エンドポイントを選ぶ。`AWS_ENDPOINT_URL_S3` で接続先を変えられる。
- ロールに必要な権限は `s3:DeleteObject`(対象のバケットとプレフィックス)。IAM ポリシーの評価は実 AWS で確認していない。
