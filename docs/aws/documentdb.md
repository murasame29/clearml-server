# Amazon DocumentDB で動かす

Go 実装を DocumentDB に接続するための調査結果、互換モード、IAM 認証(`MONGODB-AWS`)の設定をまとめる。
接続設定の一覧は [README.md](README.md)、モックによる検証手順は [local-verification.md](local-verification.md) を参照する。

表の「対応」列は AWS の公式ドキュメントの記述である。DocumentDB 8.0.3 の実機で確かめた内容は [real-aws-verification.md](real-aws-verification.md) にあり、確認できていない点は末尾の「未確認」にまとめた。

## 結論

- 対象は **DocumentDB 8.0 のインスタンスベースクラスター(エンジン 8.0.2 以降)** を推奨する。
  - 数値順の collation(`en_US`、`numericOrdering`)は 8.0 だけが対応する。タスク、プロジェクト、キュー、モデルの一覧ソートとインデックスが使う。
  - `$facet`(ワークロード集計)は 8.0.2 から、`$merge`(タスクのゴミ箱コピー)は 8.0 から、`$dateTrunc` は 8.0 から、`$round`/`$trunc` は 8.0.1 から使える。5.0 はこれらを持たない。
  - リトライ可能な書き込みは 8.0.2 から。それより前は `retryWrites=false` が必須。
- **5.0 は対象外**にする。collation、`$facet`、`$merge`、`$dateTrunc`、`$round`、`$trunc` が無く、代替実装(アプリ側ソートなど)を書くと Python 版との応答互換を保証できない。
- IAM 認証の分岐点: 公式ドキュメントは IAM 認証を「インスタンスベースのバージョン 5.0 で利用可能」と書き、8.0 の可否に触れていない。8.0 で `MONGODB-AWS` が使えない場合は、IAM 認証を諦めてパスワード認証(Secrets Manager から注入)で 8.0 を使う。コードは両方の URI を同じ設定で扱う。5.0 に下げて IAM 認証を取る選択は、上記の機能欠落のため勧めない。

## 使う機能と DocumentDB の対応

出典: [Supported MongoDB APIs](https://docs.aws.amazon.com/documentdb/latest/developerguide/mongo-apis.html)、[Functional differences](https://docs.aws.amazon.com/documentdb/latest/developerguide/functional-differences.html)、[Collation](https://docs.aws.amazon.com/documentdb/latest/developerguide/collation.html)、[Text search](https://docs.aws.amazon.com/documentdb/latest/developerguide/text-search.html)、[IAM identity auth](https://docs.aws.amazon.com/documentdb/latest/developerguide/iam-identity-auth.html)。

| 機能 | 使う場所 | 5.0 | 8.0 | 互換モードでの扱い |
|---|---|---|---|---|
| `MONGODB-AWS` 認証 | 接続 | 可 | 記載なし(8.0.3 の実機で可) | URI で指定する。SDK の認証情報チェーンを使う |
| 集計パイプライン形式の更新(`update` に配列) | eventingest のタスクとモデルの統計更新 | 不可 | 不可(8.0.3 の実機で確認) | 同じ `$set` の式を `aggregate` で評価し、通常の `$set`/`$unset` で書き戻す。`last_update` の一致で競合を検出してやり直す |
| collation(`en_US` + `numericOrdering`) | queue、project、modelfamily、organization、taskread の find/aggregate、`company_1_project_1` インデックス | 不可 | 可(planner v3 のみ) | そのまま使う。5.0 は非対応 |
| `$merge`(`whenMatched: replace`、`whenNotMatched: insert`) | `taskedit` のゴミ箱コピー | 不可 | 可 | そのまま使う。コピーの失敗はログに残して削除を続ける(Python と同じ) |
| `$facet` | `organization/workloads.go` | 不可 | 8.0.2 以降 | そのまま使う |
| `$$REMOVE` | `organization/workloads.go` | 不可 | 不可 | 除外の `$project` ステージに置き換える |
| `find` の `allowDiskUse` | modelfamily、taskread | 不可 | 不可(aggregate のみ可) | `find` からは付けない。aggregate は付ける |
| `$text`、`$meta: textScore` | project、modelfamily、organization、taskread の検索 | 可 | 可 | そのまま使う。下記の text インデックスの制限あり |
| text インデックス | task、model、project の `main_text_index` | 可(コレクションに 1 つ) | 可(同左) | 内部形式 `_fts`/`_ftsx` ではなく実フィールドのキーで作る。`_id` と配列フィールド(`models.*`)は除く。作成に失敗したら警告だけ出して続ける |
| `$dateDiff`、`$dateAdd` | workloads | 可 | 可 | そのまま使う |
| `$dateTrunc` | workloads | 不可 | 可 | そのまま使う |
| `$round`、`$trunc` | eventingest、platformapi | 不可 | 8.0.1 以降 | そのまま使う |
| `$lookup`(`localField`/`foreignField` と `pipeline` の併用) | workloads | 記載に曖昧さあり | 同左 | そのまま使う。未確認 |
| `$expr` + `$regexMatch` | project | 可 | 可 | そのまま使う |
| `$regex`(`i` オプション含む) | 各検索 | 可(インデックスは `hint` が要る。性能のみ) | 同左 | そのまま使う |
| `$objectToArray`、`$map`、`$range`、`$filter`、`$switch`、`$let`、`$indexOfArray`、`$setUnion`、`$arrayElemAt`、`$strLenCP`、`$first` ほか | 各 aggregate | 可 | 可 | そのまま使う |
| 更新演算子 `$set`、`$unset`、`$inc`、`$pull`、`$pullAll`、`$addToSet`、`$push`(`$each`、`$slice`) | 各更新 | 可 | 可 | そのまま使う |
| `retryWrites` | 接続 | 不可(`false` 必須) | 8.0.2 以降は可 | URI で指定する |
| トランザクション、change stream、`$natural` の逆順 | 使わない | | | |

`$elemMatch` を `$all` の中で使うコードは無い(DocumentDB の非対応事項に当たらない)。

### 互換モードの有効化

`CLEARML_MONGODB_DOCUMENTDB_COMPAT=true`。既定は無効で、無効のときのクエリは変わらない。有効にすると次を切り替える。

- `internal/infrastructure/mongo/organization/workloads.go`: `$$REMOVE` を除外の `$project` に置き換える。
- `internal/infrastructure/mongo/modelfamily/find.go`、`internal/infrastructure/mongo/taskread/many.go`: `find` に `allowDiskUse` を付けない。
- `internal/infrastructure/mongo/migration/indexes.go`: text インデックスの作り方(上の表)。
- `internal/infrastructure/mongo/eventingest/pipeline_update.go`: 集計パイプライン形式の更新を `aggregate` と通常の更新に置き換える。

切り替えの実装は `internal/infrastructure/mongo/dialect` にある。

### text インデックスの注意

DocumentDB の text インデックスは次の制限を持つ(Text search のページ)。互換モードはこれを避けるよう作り、8.0.3 の実機で task、model、project の 3 つが作成できることを確かめた。

- コレクションに 1 つだけ。
- 配列フィールドは不可。`models.input.model` と `models.output.model` は配列のため互換モードのインデックスから外す。task の検索はこのフィールドを含まなくなる。
- 重みを付けられるのは 3 フィールドまで(実機のエラーは `Cannot have more than 3 weights in compound text index`)。task と model の `main_text_index` は重みが 3 を超えるため、互換モードでは重みなしで作る。検索対象のフィールドは変わらず、`order_by=$text_score` の並びだけが変わる。project は 3 フィールドなので重みを残す。
- `default_language` は指定できない(実機のエラーは `Field 'default_language' is currently not supported`)。互換モードでは付けない。
- 英語のみ、大文字小文字を区別しない。MongoDB と同じ結果を返す保証はない。`order_by=$text_score` の並びは Python 版と一致しない可能性がある。
- 作成に失敗した場合は警告ログ(`text index not created`)が出て、`$text` を使う検索がエラーになる。

## IAM 認証(`MONGODB-AWS`)

### 接続

DocumentDB の接続 URI に `authMechanism=MONGODB-AWS` と `authSource=$external` を付け、ユーザー名とパスワードは書かない。

```
CLEARML_MONGODB_BACKEND_URI=mongodb://<クラスターエンドポイント>:27017/backend?tls=true&tlsCAFile=/etc/ssl/docdb/global-bundle.pem&replicaSet=rs0&readPreference=secondaryPreferred&retryWrites=false&authSource=%24external&authMechanism=MONGODB-AWS
CLEARML_MONGODB_AUTH_URI=mongodb://<クラスターエンドポイント>:27017/auth?...(同じパラメーター)
CLEARML_MONGODB_DOCUMENTDB_COMPAT=true
```

- `tlsCAFile` には [global-bundle.pem](https://truststore.pki.rds.amazonaws.com/global/global-bundle.pem) を渡す。
- `retryWrites=false` はエンジン 8.0.2 より前だけ必要で、8.0.2 以降は外せる。
- `readPreference=secondaryPreferred` を付けると読み取りがレプリカに回る。書き込み直後の読み取りが古くなりうるので、既定の primary のままにするか、影響を確認してから付ける。

### 認証情報の取得

mongo-driver v2.10.1 には `AWS_WEB_IDENTITY_TOKEN_FILE` を読む処理があるが、STS のエンドポイントがグローバルの `https://sts.amazonaws.com` に固定されている(`internal/credproviders/assume_role_provider.go` の URL)。リージョナル STS やエンドポイントの差し替えができないため、`ConnectMongo` は URI が `MONGODB-AWS` でユーザー名なしのときに、aws-sdk-go-v2 の既定の認証情報チェーンを `options.Credential.AWSCredentialsProvider` に渡す。IRSA(`AWS_ROLE_ARN`、`AWS_WEB_IDENTITY_TOKEN_FILE`)、環境変数、ECS、EC2 のロールがチェーンで解決される。`AWS_ENDPOINT_URL_STS` で STS の接続先を変えられる。

URI にアクセスキーを書いた場合は、そのキーが先に使われる(チェーンは使われない)。

### DocumentDB 側の準備

IAM ロールを `$external` のユーザーとして primary user で作る。primary user は IAM 認証できないので、アプリ用にはロールを使う。

```javascript
use $external;
db.createUser({
  user: "arn:aws:iam::<アカウントID>:role/<IRSAで引き受けるロール>",
  mechanisms: ["MONGODB-AWS"],
  roles: [ { role: "readWrite", db: "backend" }, { role: "readWrite", db: "auth" } ]
});
```

ClearML はインデックスの作成も行うので、`readWrite` に加えて `dbAdmin` 相当が要る場合がある。実機では `readWrite` と `dbAdmin` の両方を付けてマイグレーションとインデックス作成まで通った。`dbAdmin` を外した場合は試していない。

### 接続が切れる条件

IAM の一時認証情報は接続の確立時にだけ使われ、期限が切れても既存の接続は切れない。新しい接続を作るときに、SDK のチェーンが最新の認証情報を返す。

## 未確認(実 AWS で確かめる)

8.0.3 の実機で確かめた項目(`MONGODB-AWS`、クラスターエンドポイントと `replicaSet=rs0`、text インデックスの作成、差分検証)は [real-aws-verification.md](real-aws-verification.md) にある。残りは次のとおり。

1. `$external` ユーザーに `dbAdmin` が必須かどうか。
2. `$text` を使う検索の結果。差分検証のケースに含まれていない。
3. `$lookup` の `localField`/`foreignField` と `pipeline` の併用。差分検証は通ったが、狙ったケースは無い。
4. 暗黙の並び順。DocumentDB は並びを保証しないため、`sort` を持たないクエリの結果順は Python 版と異なりうる。
