# AWS 認証のローカル検証

実 AWS のアカウントを使わずに、IRSA、DocumentDB(`MONGODB-AWS`)、ElastiCache の IAM 認証、S3 の認証の流れをローカルのモックで端から端まで確かめる。この文書は DocumentDB / Valkey / S3 と共通の STS の節を持つ。OpenSearch の節は末尾にある。

## モックの選定

| | LocalStack | moto(server モード) |
|---|---|---|
| ライセンスと入手 | 2026-03-23 以降、単一のイメージになり、起動にアカウントと auth token が必要([公式ブログ](https://blog.localstack.cloud/localstack-single-image-next-steps/)、[2026.03.0 リリース](https://blog.localstack.cloud/localstack-for-aws-release-2026-03-0/)) | Apache-2.0。Docker Hub の `motoserver/moto`。登録もトークンも不要 |
| 採用 | **使わない**(登録と token が要る) | **使う**(検証した版: 5.2.6.dev) |
| STS | 提供される | `AssumeRoleWithWebIdentity`、`GetCallerIdentity` あり([STS](https://docs.getmoto.org/en/latest/docs/services/sts.html))。ロールが存在しなくても引き受けられる |
| 署名の検証 | 未評価 | 既定では検証しない。`INITIAL_NO_AUTH_ACTION_COUNT` で IAM 風の検証を有効にできるが、判定するリクエスト数を事前に決める作りで、`AssumeRoleWithWebIdentity` も数に入る。引き受けが続く構成には向かない([IAM-like Access Control](https://docs.getmoto.org/en/latest/docs/iam.html)) |
| S3 | あり | データ面あり(署名は検証しない) |
| OpenSearch、ElastiCache、DocumentDB | 未評価 | 制御面のみ(クラスターの作成と参照の API)。データ面(Mongo、Redis、OpenSearch のプロトコル)は無い |
| 発行した秘密鍵の参照 | | `GET /moto-api/data.json` の `iam.AccessKey` に `access_key_id` と `secret_access_key` が出る。検証プロキシがこれで署名を再計算する |

LocalStack の Hobby 層は無料だがアカウントと token が要るため対象外にした。MIT ライセンスの別のエミュレーター(Floci など)は評価していない。

moto はデータ面を持たず、署名も検証しないため、検証側は次のテスト用プロキシで補う。ElastiCache と DocumentDB は moto にデータ面が無いので、Valkey と mongod を実体にしてプロキシで認証だけを模す。

## 構成

`test/awsmock/compose.yaml`(プロジェクト名 `awsiam`、ホストのポート 41000〜41099)。

```
   アプリ ──(IRSA 環境変数 + 合成 JWT)──► sts(:5001)  ── 署名検証 ──► moto
     │                                    s3 (:5002)  ── 署名検証 ──► moto   (秘密鍵は moto の data.json から取得)
     ├─ MONGODB-AWS ─► docdbproxy ──GetCallerIdentity を署名のまま転送──► sts ─► moto
     │                      └─ 認証後に中継 ──► mongo:8.0.15
     └─ ElastiCache IAM ─► valkeyproxy(TLS、トークン検証)─► 認証後に中継 ──► valkey/valkey:8
```

| 部品 | 場所 | 役割 |
|---|---|---|
| `sts`、`s3` | `test/awsmock/sigv4proxy` | moto の前で SigV4 のヘッダー署名を検証する。署名の不一致、15 分より古い・先のリクエスト、サービス名の違い、署名の無いリクエストを 403 にする。署名の無い `AssumeRoleWithWebIdentity` だけは通す(AWS と同じ) |
| `docdbproxy` | `test/awsmock/docdbproxy` | `MONGODB-AWS` の SASL 会話のサーバー側。クライアントが署名した `GetCallerIdentity` を STS(上の `sts`)へそのまま送らせ、返った ARN を許可リストと照合する。通ったら mongod に中継する。認証前は `hello` と SASL 以外を拒否する |
| `valkeyproxy` | `test/awsmock/valkeyproxy` | TLS を終端し、`AUTH`/`HELLO` のパスワードを ElastiCache の IAM トークンとして検証する(下記)。通ったら Valkey に中継する |
| `valkeyproxy-short` | 同上 | 12 時間の切断を 5 秒に縮めた同じプロキシ |
| `init` | compose | EKS が置くのと同じ形の合成 JWT をファイルに書く(moto は中身を見ない) |

`valkeyproxy` の検証内容: ユーザー名と `User=` の一致、サービス名 `elasticache`、リージョン、署名ヘッダーが `host` だけ、キャッシュ名が小文字で既知、serverless かどうかの一致、`X-Amz-Expires` が 900 秒以下、有効期限、署名(moto から取った秘密鍵で再計算)。`MULTI` の中の `AUTH`/`HELLO` は拒否する。接続は `-max-conn-age` を過ぎると切る(`AUTH`/`HELLO` で延長)。

## 実行

```sh
docker compose -f test/awsmock/compose.yaml up -d --build
test/awsmock/run.sh                         # 結合テスト(Go コンテナがスタックのネットワークで動く)
docker compose -f test/awsmock/compose.yaml down -v
```

アプリ全体を通す検証(Go の apiserver と、Python 2.4.0 の参照サーバー):

```sh
docker compose -f test/awsmock/compose.yaml --profile e2e up -d --build
# 初回は Python 側の初期データ投入が終わるまで 3 分ほど待つ
```

`apiserver-go`(`localhost:41040`)は IRSA の環境変数、`MONGODB-AWS` の URI、IAM の Valkey、DocumentDB 互換モードで起動する。`apiserver-ref`(`localhost:41041`)は Python 2.4.0 で、平文の Mongo と Redis を使う。差分検証は次で流す。

```sh
COMPAT_REFERENCE_URL=http://apiserver-ref:8008 COMPAT_CANDIDATE_URL=http://apiserver-go:8008 \
COMPAT_ACCESS_KEY=EYVQ385RW7Y2QQUH88CZ7DWIQ1WUHP COMPAT_SECRET_KEY=XhkH6a6ds9JBnM_MrahYyYdO-wS2bqFSm8gl-V0UZXH26Ydd6Eyi28TeBEoSr6Z3Bes \
go test -tags integration -count=1 ./test/compat/...      # スタックのネットワークに入った Go コンテナで実行
```

同じイメージを平文のバックエンドに向けた `apiserver-plain`(`--profile baseline`)が、IAM 以外の差を切り分ける基準になる。

## 検証した内容と結果

`test/awsmock/run.sh` が実行する結合テスト(すべて通った)。

| 流れ | テスト | 確認したこと |
|---|---|---|
| IRSA | `TestIRSAThroughStandardChain` | `AWS_ROLE_ARN`、`AWS_WEB_IDENTITY_TOKEN_FILE`、`AWS_REGION` と `AWS_ENDPOINT_URL_STS` だけで、SDK の既定チェーンが moto から一時認証情報を得る。その認証情報で署名した `GetCallerIdentity` が通り、秘密鍵を変えた署名と無署名は拒否される |
| DocumentDB | `TestMongoIAMLogin` | `database.ConnectMongo` が `MONGODB-AWS` で TLS 接続し、insert と find ができる |
| | `TestMongoRejects…` | 認証しないクライアント、許可リストに無いロール、秘密鍵が違う署名、サーバー時計が 20 分進み/遅れの署名を拒否する |
| Valkey | `TestValkeyIAMCommandsTransactionsAndLock` | IAM トークンで接続し、`MULTI`/`EXEC` と、Lua による分散ロックの解放が動く |
| | `TestValkeyGeneratesFreshTokenForEveryConnection` | 接続を作り直すたびに新しいトークンが作られ、使い回されない |
| | `TestValkeyReconnectsAfterServerSideCutoff` | サーバー側が接続を切った後、go-redis が新しいトークンで再接続する。既定の `ConnMaxLifetime` は 11 時間 |
| | `TestValkeyReauthExtendsTheConnection` | 3 秒ごとの `AUTH` で、5 秒の切断を超えて接続が続く。再認証を止めると切れる |
| | `TestValkeyRejectsReauthInsideMulti` | `MULTI` の中の `AUTH` が拒否される |
| | `TestValkeyRejectsBadTokens` | 期限切れ(16 分前)、別サービス名、別リージョン、大文字のキャッシュ名、別のキャッシュ、別のユーザー、serverless の取り違え、署名の改ざん、トークンでない文字列を `WRONGPASS` で拒否する。正しいトークンは通る(対照) |
| | `TestValkeyRejectsUnauthenticatedAndExpiredByServerClock` | 認証なしは `NOAUTH`、サーバー時計が 16 分進んだときは期限切れの扱い |
| S3 | `TestS3DeleteWithIRSACredentials` | IRSA の認証情報でバケットを作り、オブジェクトを置き、async-delete の `S3Storage`(`use_credentials_chain`)で削除できる。秘密鍵が違う署名は拒否される |

アプリ全体の起動と差分検証(`--profile e2e`)。

- `apiserver-go` は、DocumentDB 互換モードを有効にして、IRSA で STS から認証情報を得て `MONGODB-AWS` で mongod に接続し、IAM トークンで Valkey に接続して、マイグレーション、インデックス作成、初期データ投入、分散ロックまで完了して `healthy` になった。
- 差分検証の結果は、IAM と互換モードの経路と、平文のバックエンドで同じイメージを動かした基準とで、失敗するケースが同じだった。決まって失敗するのは `server.config`、`server.endpoints`、`server.get_stats`(いずれも環境固有の値)と `users_current`(参照側が 400 を返す)で、IAM の経路に固有の差は無かった。ほかに Python 参照サーバーが `iat` が未来のトークンとして 401 を返す断続的な失敗があり、実行ごとに対象が変わる。
- `organization` の統合テスト(`CLEARML_TEST_MONGO_URI`)で、互換モードのワークロード集計が通常のクエリと同じ結果を返すことを確かめた。

## モックと実 AWS で挙動が違いうる点

実機で確かめた結果と、モックでは見つからなかった非互換(集計パイプライン形式の更新、text インデックスの `default_language` と重みの数)は [real-aws-verification.md](real-aws-verification.md) にある。

- **IAM ポリシーの評価**。`elasticache:Connect`、`sts:AssumeRoleWithWebIdentity` のトラストポリシー、S3 のバケットポリシーは評価していない。署名と認証情報の正しさだけを確かめている。
- **DocumentDB の `$external` ユーザー**。許可リストの ARN 照合で代用した。ロールの権限(`readWrite`、`dbAdmin`)、8.0 での `MONGODB-AWS` の可否は確かめていない。STS の呼び出しは、実際は DocumentDB が行う。
- **DocumentDB の機能差**。バックエンドは MongoDB 8.0.15 で、DocumentDB の欠落機能(`$$REMOVE` や `find` の `allowDiskUse` など)で失敗しない。互換モードは「代替の形が MongoDB で正しく動く」ことだけを確かめた。text インデックスの制限、クラスターエンドポイントとレプリカセット、並び順の保証は確かめていない。
- **ElastiCache の 12 時間の切断**。時間を 5 秒に縮めた再現で、実際の 12 時間での挙動は確かめていない。トークンの検証は公開されている仕様(AWS のサンプルコード)から書いたもので、実サービスの検証ロジックとは別物。serverless の挙動(クラスターモード、データベース番号)は確かめていない。
- **STS**。署名の時間窓(15 分)と署名そのものは、moto ではなく前段のプロキシが検証している。実 STS のスロットリングやリージョナルエンドポイントの違いは再現していない。引き受けた認証情報の有効期限切れは検証していない。
- **S3**。aws-chunked のストリーミング署名は、先頭の署名だけを検証する。

## CI に載せる案

現在の `go-ci.yml` には載せていない。`test/awsmock/run.sh` のテスト本体は約 30 秒(実測。そのうち 15 秒は再認証の待ち時間)で、前にイメージのビルドと取得(moto、プロキシ、mongo、valkey)が付く。GitHub Actions での所要時間は測っていない。`go-ci.yml` に足すなら、`docker compose up -d --build` と `test/awsmock/run.sh` の 2 ステップで済む。`--profile e2e` の全体検証は Elasticsearch を 2 つ起動し、Python 側の初期データ投入に 3 分ほどかかるため、PR ごとではなく定期実行が向く。

## OpenSearch

OpenSearch の節は別のブランチで追記される。
