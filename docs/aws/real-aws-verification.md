# 実 AWS での検証

実際の DocumentDB と ElastiCache(Valkey)に、EKS の IRSA で接続して確かめた内容と結果。モックでの検証は [local-verification.md](local-verification.md) にある。モックでは見つからず、実機で初めて見つかった非互換が 2 件あり、どちらも修正した(下記「見つかった非互換」)。

> Redis(Valkey)は #15 と queue/worker の廃止で使わなくなった。ここにある ElastiCache と Valkey の検証は廃止前の記録で、現在のコードには対応する設定が無い。

検証日: 2026-12-07。

## 環境

| 対象 | 構成 |
|---|---|
| DocumentDB | インスタンスベースクラスター、エンジン 8.0.3、`db.t4g.medium` 1 台、TLS |
| ElastiCache | Valkey 8.0、レプリケーショングループ(クラスターモード無効)、`cache.t4g.micro` 1 ノード、転送中の暗号化あり、IAM 認証のユーザー `clearml`(`default` ユーザーは無効化) |
| OpenSearch | Amazon OpenSearch Service 3.9(2.19 から in-place で更新)、SigV4。設定と結果は [opensearch.md](opensearch.md#real-aws-verification) |
| 実行場所 | EKS 1.36 の Pod。ServiceAccount の IRSA で、`elasticache:Connect`(レプリケーショングループとユーザー)と `es:ESHttp*` だけを持つロールを引き受ける |
| 比較の基準 | Python 2.4.0(`clearml/server:2.4.0`)を平文の MongoDB、Redis、Elasticsearch 8.19.9 で動かしたもの |

Go の apiserver は次の設定で起動した(エンドポイントは省略)。

```
CLEARML_MONGODB_DOCUMENTDB_COMPAT=true
CLEARML_MONGODB_BACKEND_URI=mongodb://<クラスターエンドポイント>:27017/backend?tls=true&tlsCAFile=<global-bundle.pem>&replicaSet=rs0&authSource=%24external&authMechanism=MONGODB-AWS
CLEARML_MONGODB_AUTH_URI=(同じパラメーターで /auth)
CLEARML_REDIS_SERVICE_HOST=<プライマリエンドポイント>
CLEARML_REDIS_IAM_AUTH=true
CLEARML_REDIS_IAM_USER=clearml
CLEARML_REDIS_IAM_CACHE_NAME=<レプリケーショングループ ID>
CLEARML__apiserver__pre_populate__enabled=false
```

`$external` のユーザーは、IRSA のロール ARN に `backend` と `auth` の `readWrite` と `dbAdmin` を付けて作った。

## 手順

1. 接続だけの確認。`database.ConnectMongo`、`database.ConnectRedis` を Pod から呼び、DocumentDB で ping、insert、find、collection の drop、Valkey で DB 0 と DB 4 の set/get と `MULTI`/`EXEC` を行う。
2. apiserver の起動。空のデータベースから、マイグレーション、インデックス作成、初期ユーザー作成まで行う。
3. 差分検証。Pod の apiserver を `kubectl port-forward` で手元へ出し、`test/compat` の `TestEndpointSweep` と `TestScenarios` を Python 2.4.0 との間で流す。テストデータは両方に API で同じものを入れる。各回の前に DocumentDB の `backend`、`auth` と検索側の index を消した。

## 結果

| 確認したこと | 結果 |
|---|---|
| DocumentDB 8.0 での `MONGODB-AWS`(IRSA の認証情報) | 使えた |
| クラスターエンドポイントと `replicaSet=rs0` での接続 | 使えた(`directConnection` なし) |
| `$external` ユーザーに `readWrite` と `dbAdmin` | マイグレーションとインデックス作成まで通った。`dbAdmin` を外した場合は試していない |
| ElastiCache が presign のトークンを受け付けること | 受け付けた |
| `elasticache:Connect` だけを持つロールでの接続 | 通った |
| DB 0 と DB 4 の切り替え、`MULTI`/`EXEC` | 使えた |
| text インデックス(task、model、project) | 修正後は 3 つとも作成できた(修正前は失敗。下記) |
| 差分検証 | 修正後、605 件が一致。不一致は `storage.get_settings` の `aws.region` の 1 系統だけ |

`aws.region` の不一致は環境の差による。EKS の IRSA は Pod に `AWS_DEFAULT_REGION` を入れ、Go 版も Python 版(`clearml/backend_config/bucket_config.py` の既定値)もこの値を使う。比較に使った Python 版には `AWS_DEFAULT_REGION` が無いため空になった。

## 見つかった非互換

| 症状 | 原因 | 対応 |
|---|---|---|
| `events.add` などイベントの送信が 500 を返す(`Pipeline based document update`) | DocumentDB は集計パイプライン形式の更新(`update` に配列を渡す形)を受け付けない。タスクとモデルの統計更新(`internal/infrastructure/mongo/eventingest`)が使う | 互換モードでは、同じ `$set` の式を `aggregate` で評価し、結果を通常の `$set`/`$unset` で書き戻す。読んでから書くまでの間の他の書き込みは `last_update` の一致で検出し、最大 5 回やり直す。`last_update` はミリ秒精度のため、同じミリ秒に書いた 2 つの更新は検出できず、後の書き込みが残る |
| text インデックスが作れない(`Field 'default_language' is currently not supported`) | DocumentDB は `default_language` を受け付けない(英語のみ) | 互換モードのインデックスに `default_language` を付けない |
| task と model の text インデックスが作れない(`Cannot have more than 3 weights in compound text index`) | 重みを付けられるのは 3 フィールドまで | 重みが 3 を超えるインデックスは重みなしで作り、全フィールドを検索対象に残す。`$text_score` の並びが MongoDB と変わる |

## 確かめていないこと

- `$text` を使う検索の結果。差分検証のケースに `search_text` を使うものが無い。
- `$lookup` の `localField`/`foreignField` と `pipeline` の併用、暗黙の並び順。差分検証は通ったが、これらを狙ったケースは無い。
- `TestDeletionSideEffects`(両方のデータベースへの直接接続が要るため実行していない)、Web E2E。
- ElastiCache の 12 時間の切断と再接続、serverless のキャッシュ。
- DocumentDB 5.0、エラスティッククラスター。
- 長時間の運用、負荷、フェイルオーバー。
