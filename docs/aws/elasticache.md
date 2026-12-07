# ElastiCache(Valkey)に IAM 認証で接続する

出典: [Authenticating with IAM in ElastiCache](https://docs.aws.amazon.com/AmazonElastiCache/latest/dg/auth-iam.html)。接続設定の一覧は [README.md](README.md)、モックでの検証は [local-verification.md](local-verification.md)、Valkey 8.0 のレプリケーショングループでの実機の検証は [real-aws-verification.md](real-aws-verification.md)。

## 仕様と実装の対応

| ElastiCache の仕様 | 実装 |
|---|---|
| Valkey 7.2 以上(Redis OSS 7.0 以上)。IAM 認証は TLS が必須 | `CLEARML_REDIS_IAM_AUTH=true` のとき TLS を常に有効にする |
| トークンは SigV4 の presigned リクエスト。`GET http://<キャッシュ名>/?Action=connect&User=<ユーザー>`(serverless は `&ResourceType=ServerlessCache` を加える)。サービス名 `elasticache`、有効期限 900 秒、先頭の `http://` を除いた文字列がパスワード | `awsiam.TokenGenerator`。単体テストで独立実装の SigV4 と署名が一致することを確認している |
| キャッシュ名は小文字 | `TokenGenerator` が小文字にする |
| ユーザー名とユーザー ID は同じ値にする | `CLEARML_REDIS_IAM_USER` を `AUTH`/`HELLO` のユーザー名と presign の `User` に使う |
| トークンは 15 分で失効。失効したトークンでの再認証は拒否される | go-redis の `CredentialsProviderContext` が接続を作るたびに新しいトークンを作る。使い回さない |
| IAM 認証の接続は 12 時間で切れる。`AUTH`/`HELLO` で延長できる | `ConnMaxLifetime` を 11 時間(既定)にして、12 時間に達する前に接続を作り直す。12 時間以上は設定できない |
| `MULTI`/`EXEC` と Lua の中では再認証できない | 再認証はアプリが行わず、接続の作り直し時だけ認証する。`MULTI` の中で `AUTH` が起きることはない |

`MULTI`/`EXEC` は `internal/infrastructure/redis/project/kv.go` の `TxPipeline`、Lua は `internal/infrastructure/database/lock.go` の分散ロック解放が使う。どちらも IAM 認証した接続でそのまま動く(モックの結合テストで確認)。

## 設定

| 環境変数 | 既定 | 内容 |
|---|---|---|
| `CLEARML_REDIS_SERVICE_HOST`、`CLEARML_REDIS_SERVICE_PORT` | `127.0.0.1`、`6379` | エンドポイント |
| `CLEARML_REDIS_IAM_AUTH` | `false` | IAM トークンで認証する |
| `CLEARML_REDIS_IAM_USER` | なし | IAM 有効の ElastiCache ユーザー(ユーザー ID と同じ名前)。必須 |
| `CLEARML_REDIS_IAM_CACHE_NAME` | なし | レプリケーショングループ ID、または serverless キャッシュ名。必須 |
| `CLEARML_REDIS_IAM_SERVERLESS` | `false` | serverless キャッシュのとき `true` |
| `CLEARML_REDIS_IAM_REGION` | `AWS_REGION` | 署名のリージョン |
| `CLEARML_REDIS_TLS` | `false` | パスワード認証でも TLS を使うとき `true`(IAM では常に有効) |
| `CLEARML_REDIS_TLS_CA_FILE` | システムの CA | 追加の CA バンドル |
| `CLEARML_REDIS_TLS_SERVER_NAME` | ホスト名 | 証明書を検証するホスト名 |
| `CLEARML_REDIS_CONN_MAX_LIFETIME` | IAM のとき `11h` | 接続の最長利用時間(Go の duration 形式)。IAM では 12 時間未満 |

認証情報は AWS SDK の既定のチェーンから取る。EKS では IRSA の `AWS_ROLE_ARN` と `AWS_WEB_IDENTITY_TOKEN_FILE` が使われる。

IAM ポリシー(ロールに付ける)の例:

```json
{
  "Version": "2012-10-17",
  "Statement": [{
    "Effect": "Allow",
    "Action": "elasticache:Connect",
    "Resource": [
      "arn:aws:elasticache:ap-northeast-1:<アカウントID>:replicationgroup:clearml-cache",
      "arn:aws:elasticache:ap-northeast-1:<アカウントID>:user:clearml"
    ]
  }]
}
```

serverless の場合、キャッシュの Resource は `arn:aws:elasticache:<リージョン>:<アカウントID>:serverlesscache:<キャッシュ名>` にする。

## 形ごとの注意

- **レプリケーショングループ(クラスターモード無効)** を第一の対象にする。このコードは単一ノード向けの `redis.Client` を使い、`CLEARML_REDIS_APISERVER_DB`(既定 0)と `CLEARML_REDIS_WORKERS_DB`(既定 4)の 2 つのデータベースを使う。
- **serverless** はクラスターモード有効でのみ提供される。次の点を実機で確かめてから使う(未確認)。
  - データベース番号の切り替え。クラスターモードでは `SELECT` が使えない構成がある。Valkey 9.0 以降は serverless で複数のデータベースを持てるとドキュメントにある。9.0 より前は `CLEARML_REDIS_WORKERS_DB=0` にして、キー名の衝突が無いかを確認する。
  - 複数キーの `MULTI`/`EXEC` はクラスターモードで同じスロットのキーに限られる(`CROSSSLOT`)。`kv.go` の `TxPipeline` が同じスロットのキーだけを扱うかは未確認。
  - go-redis の `redis.Client` を serverless のエンドポイントに向けて動くか。

## 未確認(実 AWS で確かめる)

Valkey 8.0 のレプリケーショングループ(クラスターモード無効)では、presign のトークンが受け付けられること、`elasticache:Connect` だけを持つロールで接続できること、DB 0 と DB 4 の切り替え、`MULTI`/`EXEC` を確かめた。残りは次のとおり。

1. 12 時間で切断された接続を go-redis が再接続すること。モックでは切断までの時間を 5 秒に縮めて確認した。
2. serverless のキャッシュでの、データベース番号、`CROSSSLOT`、`redis.Client` の動作。
