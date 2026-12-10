# グループと company の対応づけ、複数 company への所属、プロジェクト単位の RBAC

この文書は設計である。実装は含まない。SSO と SCIM の設計は `docs/auth/sso-scim.md`（以下 SSO 文書）にあり、
用語（`identity`、`scim_group`、`group_roles`、`not_before`、gate）はそこで定義したものをそのまま使う。

要望は次の 3 つである。

1. IdP のグループを company に対応づける。ユーザーは複数のグループに所属できる。
2. グループが別々の company に対応するユーザーは、複数の company に所属し、画面で切り替える。トークンと API キーは company ごと。
3. プロジェクトごとに、グループへ閲覧 / 編集 / 管理を与える。配下のサブプロジェクト、タスク、モデル、データセット、パイプライン、
   レポートに継承する。キューとワーカーは company 全体で、管理は admin のみ。どのグループにも割り当てていないプロジェクトは、
   company の全員が今どおり使える。

複数 company の機能（`group_companies`、§2）と RBAC（`rbac.enabled`、§3 以降）は独立したスイッチにする。
どちらも既定で無効であり、無効の間は応答も挙動も Python 2.4.0 と同じである（§7）。

## 0. 調査結果

### 0.1 現状のコード

| 項目 | 現状 | 場所 |
| --- | --- | --- |
| company の持ち方 | auth DB の `user` は `company` を 1 つだけ持つ（Python 版の `company = StringField(required=True)`）。`user.email` は一意（sparse）のインデックス | `internal/infrastructure/mongo/migration/indexes.go`、Python `database/model/auth.py` |
| トークン | identity クレーム（`user`、`company`、`role`、`user_name`、`company_name`）、`session_id`、`exp`。company は既にトークンの中にある | `internal/application/auth/contract/types.go` の `TokenIdentity` |
| API キー | auth の `user.credentials`。`Basic` で認証すると、そのユーザー（= 1 company）の identity になる | `internal/infrastructure/auth/authenticator.go` の `authorizeCredentials` |
| 認証後の identity | `model.Identity{UserID, CompanyID, Role, UserName, CompanyName}`。全ハンドラーが `req.Identity.CompanyID` でデータを絞る | `internal/model/api.go` |
| `organization.get_user_companies` | 呼び出し元の company 1 件と、その company のユーザー一覧（`allocated`、`owners`）を返す。Python 版も同じ（`company_id` の 1 件だけ） | `internal/application/organization/service.go`、Python `services/organization.py` |
| gate | `identity.Gate` が user ID ごとに `Active` と `NotBefore` を返す（5 秒キャッシュ）。user ID は company ごとの `user` ドキュメントに 1 対 1 | `internal/application/identity/gate.go` |
| `identity` | auth DB のコレクション。`_id` は auth の `user._id`、`company`、`saml: [{provider, subject}]`、`saml_groups`。`(saml.provider, saml.subject)` が一意 | SSO 文書 §4.7 |
| 役割 | `group_roles` が `scim_group` と `saml_groups` の和集合から company 内の役割を 1 つ決める | SSO 文書 §5 |
| プロジェクト | ドキュメントは `company`、`name`、`basename`、`parent`、`path`（祖先の ID の配列。親から順）を持つ。タスクとモデルは `project`（ID）、`company` を持つ。レポートは `type=report` のタスク | `internal/application/project/hierarchy.go` |
| 検索の絞り込み | 各サービスが `Cond` を組み立て、`domain.Scope{Company, AllowPublic, NoProjectFilter, Projects, NullProject}` で会社と公開データ（`company=""`）を絞る。共通の入口は無い | `internal/application/project/domain/repository.go` |
| エンドポイント | `docs/compat/endpoints.json` に登録がある。主なサービスは tasks 49、events 28、models 22、projects 21、queues 21、reports 10、workers 8、pipelines 2 | `docs/compat/endpoints.json` |
| Web の「Team's Work」 | **company の切り替えではない。** 本家 UI の「My Work / Team's Work」は、現在の company の中でユーザーによる絞り込み（自分の項目だけ、または全員）を切り替えるヘッダーのメニューである | `web/src/components/Layout.tsx`、`web/src/lib/workScope.ts` |

### 0.2 Python 版 2.4.0（`clearml/server:2.4.0` 相当のイメージ）

- OSS 版は 1 つの company（既定 `d1bd92a3b039400cbafc60a7a5b1e52b`）だけを前提にする。`organization.get_user_companies` は
  `User.objects(company=company_id)` で現在の company のユーザーを数え、`companies` に 1 件だけ返す。
- 起動時の初期化（`mongo/initialize/__init__.py`）は company ごとに `_ensure_company` と `_ensure_default_queue(company_id)` を呼ぶ。
  company を増やす場合は、同じ初期化を追加の company にも行う必要がある（§2.6）。
- ユーザーの役割は `admin`、`superuser`、`user`、`annotator`、`guest`（と system 用の `system`、`root`）。RBAC は無い。

### 0.3 本家 Enterprise の公開情報（公式ドキュメントで確認できた範囲）

出典: [Access Rules (RBAC)](https://clear.ml/docs/latest/docs/webapp/settings/webapp_settings_access_rules) と
[Users & Groups](https://clear.ml/docs/latest/docs/webapp/settings/webapp_settings_users)（2026-12-07 に取得）。

- 「Access Rules」は Settings の下にあり、プロジェクト、タスク、モデル、Dataviews、データセット、キューを対象に、
  ユーザー、サービスアカウント、グループへ **Read Only** または **Read & Modify** を与える。
- 何も設定しないと、全ユーザーが全リソースに Read & Modify を持つ。これは今回の「割り当てなしは全員が使える」と同じ規則である。
- 権限はリソースの階層に沿って継承される（プロジェクトを与えると中のタスクとモデルも使える）。
- Enterprise のユーザー一覧には Groups 列があり、ユーザーは複数のグループに属する。

公式ドキュメントから確認できなかった点: Enterprise の RBAC の API 名とスキーマ、複数 company（workspace）を 1 人が切り替える仕様の詳細、
Manage に相当する権限の有無。これらは本設計の独自の判断であり、名前は用語（Access Rules、Read Only、Read & Modify）に寄せるだけにする。

## 1. データモデル

### 1.1 方針

1. **ユーザー ID は company ごとに分ける。** 同じ人が 2 つの company に所属するなら、auth の `user` ドキュメントも 2 つ持つ
   （ID は別）。1 つの ID が複数 company を持つ方式は採らない。理由は §1.2。
2. 人の同一性は `identity` の新しいフィールド `person_id` でつなぐ。
3. グループ名は IdP が決める文字列で、グループは company の中にだけ存在する。権限の付与はグループの名前に対して行う。
4. プロジェクトへの付与は新しいコレクション `project_access` に持つ。

### 1.2 複数 company の持ち方の比較

| | A. company ごとにユーザー ID を分ける（採用） | B. 1 つの ID が複数 company に所属する |
| --- | --- | --- |
| auth の `user` | 変更なし（`company` は 1 つ） | `company` を配列にする必要があり、Python 版の `strict` スキーマと互換でない |
| 既存データ | そのまま。タスクやモデルの `user`、`company` の対の意味が変わらない | `user` と `company` の組の意味が変わり、`users.get_all` など `company` 一致で引く全箇所を直す |
| トークンと API キー | 今のまま company ごとになる（キーは `user.credentials` にあり、ユーザー ID = company 内の 1 人） | キーを company ごとに分ける仕組みが新規に要る |
| SDK の互換 | 設定した API キーの組が 1 company に結びつく。SDK は変更不要 | SDK は company を指定する手段が無く、キーから company を決める新しい経路が要る |
| gate | user ID ごとの判定がそのまま使える（所属の追加と外れ = そのドキュメントの有効 / 無効） | company ごとの判定に作り直す |
| 欠点 | email の一意制約と衝突する（§1.3）。画面の切り替えで別のユーザー ID になる（過去のタスクの所有者は company ごとに別人として表示される） | 上の通り改修が広い |

A の欠点は小さく、Python 版との互換を壊さない。**A を採用する。**

### 1.3 `identity` の変更（auth DB）

SSO 文書 §4.7 のフィールドに次を足す。

```
person_id: string          // 同じ人の identity が共有する ID。無ければ自分の _id とみなす（移行でバックフィルしない）
email: string              // auth の user.email を持たない 2 つ目以降の company の identity が保持するメール
last_login: time           // 最後に SAML でログインした時刻。ログイン直後の company の選択に使う（§2.4）
membership: "scim" | "saml-group" | "both"   // この company に所属している根拠。saml-group だけなら次回の SAML ログインで再評価される
```

インデックスの変更:

- `(saml.provider, saml.subject)` の一意（sparse）を `(company, saml.provider, saml.subject)` の一意（sparse）に置き換える。
  同じ人の identity が company ごとに 1 つずつあり、どれも同じ `(provider, subject)` を持つため。
- `(person_id)` を追加（sparse）。

auth の `user.email` は一意（sparse）である（Python 版も同じ）。2 つ目以降の company のユーザーは `user.email` を **持たない**
（sparse なので衝突しない）。メールの表示は `identity.email` から補う（`users.get_current_user`、`users.get_all` のハンドラーが、
`user.email` が空で `identity` があれば `identity.email` を使う）。1 つ目（最初に作られた）の company のユーザーは今のまま `user.email` を持つ。

### 1.4 グループと company の対応

グループは company の中の名前である。次の 2 つの経路があり、どちらも company が決まった上でグループ名を持つ。

| 経路 | グループの company | 場所 |
| --- | --- | --- |
| SCIM（`/scim/v2/Groups`） | 共有の `group_companies` が Group Push の名前から company を決める。対応表が空なら従来どおり SCIM トークンの company | 設定（§1.5） |
| SAML の `groups` 属性 | 共有の `group_companies`、または後方互換のプロバイダー別 `group_companies` が名前から company を決める | 設定（§1.5） |

対応表の置き場所は **設定（環境変数と HOCON）を正とし、DB には持たない。** 理由: company の増減は運用者の作業で頻度が低く、
GitOps で管理したい。画面で編集できると、IdP と設定とデータベースの 3 か所が食い違う。付与（§1.6）が参照するのはグループ名だけで、
対応表の変更で付与の移行は要らない。

### 1.5 設定

SAML と SCIM が共用する `CLEARML__apiserver__auth__group_companies` を設定する。1 グループから複数 company を付与するときはリスト、1 company だけなら従来の単一オブジェクトも使える。

```json
{
  "clearml-intern": {"company": "intern-company", "role": "user"},
  "clearml-employee": [
    {"company": "employee-company", "role": "user"},
    {"company": "intern-company", "role": "user"}
  ]
}
```

SAML プロバイダー内の `group_companies` も後方互換のため残す。共有設定がある場合は共有設定を SAML と SCIM の正本とし、プロバイダー別設定は共有設定が空のときだけ使う。`unmapped_groups` は SAML プロバイダーごとに `deny` または `provider_company` を指定する。

- キーはグループ名（大文字小文字を無視）。`role` は SSO 文書 §5 の `group_roles` と同じ値（`admin`、`superuser`、`user`、`annotator`、`guest`）。
  `system` と `root` は指定できない。
- ユーザーが所属する company の集合は、assertion のグループのうち `group_companies` に一致するものの `company` の和集合。
- company ごとの役割は、その company に対応するグループの `role` のうち最も強いもの（`admin` > `superuser` > `user` > `annotator` > `guest`）。
- どのグループも一致しないときは `unmapped_groups` で決める。`deny` ならログインを `not_allowed` で拒否し、
  `provider_company` ならプロバイダーの `company` に `default_role` で所属させる。
- 既存の `group_roles` は `group_companies` が空のときだけ従来どおり働く。`group_companies` があるときは `group_roles` を無視し、起動時に両方が
  指定されていたら拒否する（どちらが正か曖昧になるため）。
- 追加の company の一覧と名前: `CLEARML__apiserver__auth__companies`（JSON のリスト `[{"id": "...", "name": "..."}]`）。
  起動時に存在しなければ作る（§2.6）。`group_companies` と SCIM トークンが指す company がこの一覧と既定の company のどれでもなければ起動を拒否する。

共有 `group_companies` が空なら、SCIM は従来どおりトークンの company だけを管理し、`scim__group_roles` で役割を決める。共有設定がある場合は 1 つの SCIM トークンで Group Push を受け、グループ名から company と役割を決める。

### 1.6 プロジェクトへの付与（backend DB の `project_access`）

```
_id            string      付与の ID（UUID）
company        string
project        string      プロジェクトの ID
group          string      グループ名（表示用の原文）
group_lc       string      小文字化したグループ名（照合用）
level          string      "view" | "edit" | "manage"
created        time
created_by     string      ユーザー ID
last_modified  time
```

- インデックス: `(company, project, group_lc)` の一意、`(company, group_lc)`。
- 1 つのプロジェクトに複数のグループを付けられる。同じ `(project, group)` は 1 件で、レベルは上書きする。
- レベルの意味:

| レベル | できること |
| --- | --- |
| `view` | プロジェクトと配下の一覧、取得、比較、スカラー・プロットの表示。作成、変更、削除、キューへの投入はできない |
| `edit` | `view` に加えて、配下のタスク、モデル、データセット、パイプライン、レポートの作成、変更、削除、キュー投入、サブプロジェクトの作成 |
| `manage` | `edit` に加えて、そのプロジェクトの名前変更、移動、削除、付与の追加と取り消し |

- 付与は継承する。プロジェクト P の有効なレベルは、P 自身と P の祖先（`path`）に付いた付与のうち、ユーザーのグループに一致するものの最大である。
  取り消す（deny）付与は設けない。付与は足し算だけで、子で親より弱くすることはできない。
- **付与が 1 つも無いプロジェクトは、company の全員が今どおり使える。** 判定は §3.1。
- グループの名前の変更（SCIM の `displayName` の変更）では付与が外れる。identity サービスのグループ更新で、同じ company の `project_access.group` を
  同じ処理の中で書き換える（`UpdateGroup`）。SAML のグループ名は IdP 側の名前がそのまま鍵であり、名前が変われば付与は別のグループになる。
- ユーザーへの直接の付与とサービスアカウントは、今回の対象外（グループだけ）。Enterprise はどちらも持つので、後から `principal` を持つ形に拡張できるよう
  `group` を `principal: {type, id}` に一般化する選択肢は §9 に残す。

### 1.7 company 全体の資源

キューとワーカーは company 全体で、管理は admin のみ。`queues.create`、`update`、`delete`、`add_or_update_metadata`、`remove_task` 以外の
投入と取り出し系は、タスクのプロジェクトの権限で判定する（§3.4）。RBAC が有効なとき、キューとワーカーの変更系だけ `AllowedRoles` を admin 系に絞る
（無効なら今のまま）。付与の対象にはならない。

## 2. 認証

### 2.1 ログインと company の決定

SAML の ACS（SSO 文書 §3.4 の検証の後、§3.5 の対応づけの代わり）の手順:

1. assertion の `(provider, NameID)` と属性から、グループ名の一覧を作る。
2. `group_companies` から所属する company の集合と company ごとの役割を決める（§1.5）。
3. 各 company について、その company の `identity`（`company` と `(provider, subject)` で引く）を見つける。
   - ある: 有効にし、役割を再計算する。無効だった場合は `not_before` を後に進める必要はない（無効化のときに進めてある）。
   - 無い: `jit` が true なら、その company にユーザーを作る（§3.5 と同じ手順。`person_id` は同じ人の既存の identity のものを再利用し、
     無ければ新しい UUID）。メールは、その人の最初のユーザーだけ `user.email` に入れ、それ以降は `identity.email` に入れる。
4. 所属から外れた company（assertion に対応するグループが無くなったのに、`membership` が `saml-group` で有効な identity）は無効にする（§2.5）。
5. ログイン後に使う company を決める（§2.4）。その company の user ID でトークンを発行する。

### 2.2 トークンと API キー

- トークンの形式は変えない。company はすでにクレームにある。別の company のトークンは別のユーザー ID と別の `session_id` を持つ。
- API キーは `user.credentials` の中にあるので、company ごとのキーになる。`auth.create_credentials` は呼び出し元（= 現在の company のユーザー）のキーを作る。
  SDK の `api.credentials` を company ごとに分ければ、各 company の SDK 設定になる。サーバー側の変更は要らない。
- `X-Clearml-Act-As` / `Impersonate-As` は対象のユーザー ID の company で動く（現状と同じ）。

### 2.3 company の切り替え

| 要素 | 内容 |
| --- | --- |
| `organization.get_user_companies` | 呼び出し元と同じ `person_id` を持つ有効な identity すべての company を返す。各要素は従来の `id`、`name`、`allocated`、`owners` に加えて、複数 company が有効なときだけ `user_id`（その company での自分のユーザー ID）、`role`、`current`（現在の company か）を持つ。複数 company が無効なら従来どおり 1 件で、追加のフィールドは付けない |
| `auth.login` | 要求に任意の `company`（文字列）を追加する。指定があり、現在の identity の `person_id` と同じ有効な identity がその company にあれば、そのユーザーのトークンを発行して cookie を更新する。無ければ `invalid_id` 相当のエラー（`auth.get_token_for_user` の company 違いと同じエラー）。複数 company が無効のときは従来どおり未知の項目として無視する（応答は変わらない） |
| cookie | `clearml_token_basic` を切り替え先のトークンで置き換える（名前は変えない）。常に 1 つの company を指す |
| 切り替え後の API | Bearer は新しいトークンだけを使う。旧トークンは失効させない（別のタブが使っていてもよい。SSO のログアウトで `session_id` ごとに失効する） |

`auth.login` を拡張するのは、トークン発行と cookie 更新が既にここにあり、新しいエンドポイントを増やさずに済むため。Enterprise の同等の API は
公開ドキュメントから確認できなかった（§0.3）。

### 2.4 ログイン直後の company

その人の有効な identity のうち `last_login` が最新のもの（無ければ company 名の昇順で最初）。`next` に company を含めたい場合に備えて、
ACS の `next` と別に `?company=<id>` を受けてもよいが、初期実装には入れない。

### 2.5 所属の追加と外れ

| 契機 | 追加 | 外れ |
| --- | --- | --- |
| SAML ログイン | assertion のグループが新しい company に対応すれば、identity を作る（JIT）。再有効化もここ | assertion に無くなった company の identity を `active=false` にし、`not_before` を `RevocationTime(now)` にする。`membership` が `scim` または `both` の identity は外さない（SCIM が正） |
| SCIM（Users の `active`、Groups の `members`） | Group Push の名前に対応する全 company の identity を作成または再有効化する | グループから外れた結果、付与するグループが無くなった company の identity だけを無効化する。`active=false` は全 company を無効化する |

外れたときの扱い:

- **トークンと API キー:** その company の `identity` だけを無効にするので、その company のトークンと API キーだけが拒否される
  （gate は user ID ごとに判定するため、他の company のトークンは使える）。
- **データ:** タスク、モデルなどは消さない。作成者は元のユーザー ID のまま残る。ユーザーは削除しない（再所属すると同じ ID が復活し、API キーも
  そのまま使える。SCIM の `active=false` と同じ扱い）。
- **SAML だけの外れの遅れ:** SAML のグループの変化は、そのユーザーが次にログインするまで分からない。トークンの有効期間の間は古い所属が残る。
  すぐに外したい運用は SCIM を併用する。SSO 文書 §3.9 と同じく、これは運用上の注意として README に残す。
- 切り替え先がなくなった（唯一の company から外れた）ユーザーは、ログインできない。現在の company から外れたセッションは次の API 呼び出しで 401 になり、
  Web はログインページに戻る。同じ人の別の company があれば、ログインページから入り直す。

### 2.6 追加の company の作成

`CLEARML__apiserver__auth__companies` の各 company について、起動時に（存在しなければ）Python 版 `_ensure_company` に相当する処理を行う。既存の company ドキュメントは変更しない。company を **減らす** 操作（削除）は今回は扱わない。
company ごとの Web サーバー用の API キーと固定ユーザーは追加しない（simple ログインは既定の company だけ）。

## 3. 認可の判定

### 3.1 無制限と制限の判定

`project_access` を `company` ごとに読み込み、次を計算する（会社単位のスナップショット）。

- `Roots`: 付与を 1 つ以上持つプロジェクトの ID の集合。
- `Restricted`: `Roots` の各プロジェクトとその全子孫（`path` に `Roots` の ID を含むプロジェクト）。付与が無いサブツリーはここに入らない。

プロジェクト P は、P が `Restricted` に入らなければ **無制限**（company の全員が今までどおり使える）。入るなら、ユーザーのグループに一致する付与の祖先を含む最大のレベルが
有効なレベルになる。一致する付与が無ければ `none`（見えない）。

ユーザーごとの値:

- `Groups`: その user ID のグループ名の集合。SCIM の `scim_group.members` と `identity.saml` のグループ（`saml_groups`）の和集合
  （SSO 文書 §5 の役割と同じ集合）。
- `Denied`: `Restricted` のうち、有効なレベルが `none` のプロジェクトの ID の集合。
- `Visible-ancestors`: 有効なレベルが `view` 以上のプロジェクトの祖先で `Denied` に入るもの。一覧では見せ、中身は見せない（§3.3）。

admin（と system、root）は常にすべて `manage`。`Denied` は空で、判定は呼ばない。

### 3.2 判定の場所

2 層にする。

**層 1: 登録メタデータによる入口の判定（by-id と書き込み）。** `model.Endpoint` に任意の `Access` フィールドを足す（零値は「判定しない」）。

```go
type Access struct {
    Kind  string // task | model | project | queue | none
    Field string // 要求の中の ID の項目名。複数の ID なら配列も受ける
    Level string // view | edit | manage
}
```

`internal/infrastructure/http` の `handleAPI` が、認証と `AllowedRoles` の後に、`Access` を持つエンドポイントについて ID をプロジェクトに解決し
（`task`、`model` はその `project` を引く。`project` はその ID）、判定する。`rbac.enabled` が false のときは `Access` を読まない。
タスクとモデルの ID からプロジェクトへの対応は、短い TTL（`cache_sec`）の LRU に置く。プロジェクトの移動で破棄する。

判定結果:

- 読み取りで `none`: そのエンティティが無いときと同じエラー（`invalid_task_id` など）を返し、存在を教えない。
- 書き込みで、`view` はあるが `edit` が足りない: 403 `forbidden`。`none` のときは読み取りと同様に not found。
- `_many` 系（`tasks.delete_many`、`tasks.enqueue_many`、`models.delete_many` など）: 項目ごとに判定し、拒否された項目は Python の `failures` の形で返す
  （`error: {codes: [403], msg: ...}`）。許可された項目は処理する。

**層 2: 一覧と検索の絞り込み（サービス内）。** `get_all`、`get_all_ex`、`get_by_id_ex`、`get_count`、タグ、ハイパーパラメーター、メトリクスなど、
`Cond` を自分で作るサービスは、`access.Policy` から `ListFilter` を受けて条件に足す。

```go
// internal/application/access
type Policy interface {
    // Enabled is false for the no-op policy; callers skip all work.
    Enabled() bool
    Level(ctx context.Context, id *model.Identity, projectID string) (Level, error)
    // DeniedProjects returns the project IDs the caller cannot read (nil means no restriction).
    DeniedProjects(ctx context.Context, id *model.Identity) ([]string, error)
    // ListableProjects is DeniedProjects minus the ancestors of readable projects.
    ListableDenied(ctx context.Context, id *model.Identity) ([]string, error)
}
```

`Disabled`（`Enabled() == false`）を既定の実装にし、nil を返さない。`domain.Scope` に `DeniedProjects []string` を足し、Mongo のリポジトリが
`project: {$nin: denied}` を `company` と同じ位置で `$and` に加える。`DeniedProjects` が空なら、**生成される Mongo のフィルターは今と完全に同じ**になる。

層 2 を「リポジトリの検索条件」に置く理由: 件数、ページング、`scroll_id`、`order_by` は DB が決めるので、アプリ側でフィルターすると
`total` とページがずれる。層 1 だけだと、一覧の絞り込みを全エンドポイントに書き忘れても検出できないので、**テストで両方を強制する**（§8.1）。

### 3.3 一覧、検索、統計

| 対象 | 絞り込み |
| --- | --- |
| `tasks.get_all`、`get_all_ex`、`get_by_id_ex`、`get_types`、`get_hyper_parameters`、`get_configurations`、`get_unique_metric_variants`、タグ 等 | `project` が `Denied` に入らない（`project` が無いタスクは常に可） |
| `models.*`、`reports.*`、`pipelines.*` | 同上（レポートとパイプラインのステップは `project` を持つタスクなので同じ） |
| `projects.get_all`、`get_all_ex` | `_id` が `ListableDenied` に入らない。`Visible-ancestors` は一覧に残るが、`stats` は **自分が見られるタスクと子孫だけ**から計算する |
| `projects.get_all_ex` の `include_stats` | `TaskStatsByProject` と `ChildProjectStats` の `match` に `Denied` の除外を足す。ユーザーごとに値が変わる |
| `projects.get_by_id`、`update`、`delete`、`move` 等の by-id | 層 1 |
| `organization.get_entities_count`、`get_tags`、`get_project_workloads` | 件数とタグの元になるクエリに同じ除外を足す |
| `users.get_all`、`users.get_all_ex` | company のユーザーは全員に見える（RBAC の対象外）。`active_users` の集計は `Denied` を除外する |
| `events.*`、`tasks.get_by_id_ex` 等の ID 指定の読み取り | 層 1（`task` / `model` の ID → プロジェクト） |

`Denied` が大きいと `$nin` が重くなる。上限 `rbac.max_denied_projects`（既定 5000）を超えたら、警告ログを 1 回出す。
動作は変えない（見せすぎる側へはフォールバックしない）。許可リスト `$in` に切り替える案は、無制限のプロジェクトの ID も列挙する必要があり
同じく大きくなるため採らない。上限を超える運用は想定せず、逃げ道（タスクとモデルにアクセス制御用の非正規化フィールドを持たせる）は §9 に残す。
性能の見積りは §3.7。

### 3.4 プロジェクトをまたぐ操作

| 操作 | 必要な権限 |
| --- | --- |
| タスクの作成（`tasks.create`、`tasks.clone`）で `project` を指定 | 移動先で `edit`。`clone` は元のタスクで `view` も要る |
| `tasks.edit` で `project` を変更、`tasks.move`、`models.move` 等 | 元と先のどちらでも `edit` |
| プロジェクトの移動（`projects.move`、`projects.update` の `parent` 変更） | 移動するプロジェクトで `manage`、新しい親で `edit`。移動の結果 `path` が変わるので、`Restricted` と `Denied` を再計算する（キャッシュを破棄） |
| プロジェクトの作成（親を指定） | 親で `edit`。親が無制限なら、`user` ロール以上なら誰でも今まで通り |
| プロジェクトの削除 | `manage`。配下に権限が違うサブプロジェクトがある場合、削除する子孫のすべてで `manage` が要る |
| 比較（`tasks.get_all_ex` の複数 ID、スカラーとプロットの比較の `events.*`） | 対象のすべてのタスクの `view`。1 つでも見えなければ、その ID は結果から外す（`get_all_ex` と同じ） |
| タスクの親子（`tasks.edit` の `parent`）、`tasks.get_all_ex` の `parent` | 親のタスクで `view`。親が見えないときは、`parent` の ID は残すが、親の詳細は見せない |
| パイプライン（コントローラーのタスクとステップ） | ステップはコントローラーと同じプロジェクト（`.pipelines` サブプロジェクトの下）に作られる。プロジェクトの付与は `path` で継承するので、コントローラーの `edit` があればステップも `edit` |
| データセット（`.datasets` サブプロジェクト）、レポート | 同上（プロジェクトの子孫、またはタスク） |
| タスクのキュー投入、キューからの取り出し（`tasks.enqueue`、`queues.*`） | タスクで `edit`。キュー自体には権限を付けない（company 全体） |
| `workers.*`、キューの作成、変更、削除 | RBAC 有効時は admin（system、root）だけ。読み取りは今のまま |
| 公開データ（`company=""`） | 判定の対象外（今のまま全員が読める） |

### 3.5 継承の計算とキャッシュ

- 付与の取得: `project_access` の `company` 一致（`(company, group_lc)` のインデックス）を全件読む。1 つの company で数千件までを想定する。
- `Restricted` の展開: `projects` に `{company, path: {$in: Roots}}` を引き、`Roots` と合わせる。`(company, path)` のインデックスが要る（§6）。
- ユーザーごとの `Denied`: `Restricted` から、ユーザーのグループに一致する付与（祖先を含む）を持つものを引く。計算量は `|Restricted| × 深さ`。
- キャッシュ:
  - company のスナップショット（`Roots`、`Restricted`、付与の索引）と、ユーザーごとの `Groups` と `Denied` を、プロセス内に TTL `cache_sec`（既定 5 秒、
    gate と同じ）で持つ。最大エントリー数は gate と同じ 10000。
  - 付与の変更、プロジェクトの作成、移動、削除、グループの所属の変更を **このプロセスが行った** ときは、該当 company とユーザーを即座に破棄する。
    他のレプリカは最大 `cache_sec` 遅れる。権限を **弱める** 操作の遅れは最大 5 秒で、gate の `active=false` と同じ許容である。
  - Redis で破棄を通知する案（`rbac:ver:<company>` を INCR し、各リクエストで GET して照合）は、1 リクエストあたり Redis 1 往復を足す。
    既定は入れず、必要になったら `cache_sec=0` かこの案を選ぶ（§9）。
- タスクとモデルの ID → プロジェクトの LRU は同じ TTL。

### 3.6 admin と system

- `admin`、`system`、`root` は全プロジェクトで `manage`。`Disabled` の経路と同じく計算を飛ばす。
- `superuser` は通常のユーザーと同じに扱う（付与で判定する）。Python 版の `superuser` は company 内のユーザー管理の一部を持つだけで、データへの特別な権限は無いため。
- `guest` は付与があっても `view` までに丸める（`min(role の上限, 付与のレベル)`）。`annotator` は従来どおりエンドポイントの `AllowedRoles` で絞られ、
  その上でプロジェクトの付与を見る。`user` と `superuser` の上限は `manage`。
- 固定ユーザーと `identity` を持たないユーザーも、`user` と同じく付与で判定する（グループを持たないので、制限されたプロジェクトは `none`）。
  simple ログインのユーザーは通常のユーザーで、RBAC を有効にするなら admin の API キーで運用する。

### 3.7 性能への影響

- 付与が無い company: `Restricted` が空で `Denied` も空。要求ごとのコストは、キャッシュ済みスナップショットの参照（ミューテックスとマップの 1 回）だけ。
  Mongo のフィルターは変わらない。
- 付与がある company: タスクとモデルの検索に `project: {$nin: Denied}` が足される。`Denied` が数百件なら、既存の `company_1_project_1_*` 系のインデックスの
  範囲走査に `$nin` を足すだけで、計画は変わらない（実測で確認する）。`Denied` が数千件に近づくとフィルターのサイズと比較コストが増える。
- 層 1 の by-id 判定は、キャッシュに無い場合に `tasks` または `models` を 1 回引く（`project` だけ）。events 系は ID が多いので、ID の集合を 1 回の `$in` で引く。
- 測り方（PR #9 の `docs/performance/` の手順とスクリプトを使う。このブランチには未取り込みなので、取り込まれた後に使う）:
  1. RBAC 無効、有効かつ付与なし、有効かつ付与あり（`Denied` が 0、100、1000、5000 件）の 4 通りで、
     `tasks.get_all_ex`、`projects.get_all_ex`（`include_stats`）、`events.get_task_log` などの代表エンドポイントのレイテンシ（p50、p99）と RPS を比べる。
  2. 合格条件: 「有効かつ付与なし」は無効に対して p99 が 3% 以内。付与ありは `Denied` 1000 件で p99 が 15% 以内を目安にし、外れたら §9 の非正規化を検討する。
  3. pprof で `access` パッケージが CPU の上位に出ないことを確認する。

## 4. 管理 API と画面

### 4.1 API

サービス名は Web の「Access Rules」に合わせる（Enterprise の API 名は確認できていない。§0.3）。要求と応答の形は既存の `*.get_all` と `*.create` の慣習
（`id`、`ids`、`page`、`page_size`、`order_by`）に従う。権限の変更はプロジェクトの `manage`（または admin）が必要。

| エンドポイント | 内容 |
| --- | --- |
| `access_rules.create` | `project`、`groups`（名前の配列）、`level`。各 `(project, group)` を作るか上書きする。`{ids: [...]}` を返す |
| `access_rules.get_all` | `project`、`group`、`level` で絞る。`projects` の ID と `groups` を返す。呼び出し元が `manage` を持つプロジェクト（または admin は全部）の付与だけを返す |
| `access_rules.update` | `id` で `level` を変更 |
| `access_rules.delete` | `ids`。取り消す |
| `access_rules.get_my_access` | プロジェクトの ID の配列に対して、呼び出し元の有効なレベル（`none`、`view`、`edit`、`manage`）を返す。Web が編集ボタンの出し分けに使う |
| `user_groups.get_all` | company で知られているグループの一覧。SCIM のグループ、`group_companies` に載る名前、付与に使われている名前の和集合。`name`、`source`、`members`（SCIM のみ件数）を返す。admin と `manage` を持つユーザーが読める |
| `organization.get_user_companies` | §2.3 |
| `auth.login` | §2.3 |

`rbac.enabled=false` のとき、`access_rules.*` と `user_groups.*` は **登録しない**（Python 版と同じく未知のエンドポイントとして扱う）。

付与の変更は監査ログ（stdout の構造化ログ）に `actor`、`company`、`project`、`group`、`before`、`after` を書く。

### 4.2 Web

本家 UI の見た目に合わせる方針（既存のクラスとテーマだけを使う）を維持する。

- **company の切り替え:** ヘッダーの右上のユーザーメニュー（`web/src/components/Layout.tsx`）に、複数の company があるときだけ「Workspace」の見出しと一覧を出す。
  選ぶと `auth.login {company}` を呼び、トークンを保存し、キャッシュを消して現在のページを開き直す。
  **既存の「My Work / Team's Work」はそのまま残す。** これは company ではなくユーザーによる絞り込みであり、切り替えには使えない（§0.1）。
- **Access Rules（Settings の新しいページ）:** Enterprise の「Access Rules」に合わせた表（Resource、Permission、Groups）と「+ ADD RULES」のダイアログ。
  admin の画面。ダイアログはプロジェクトの選択、権限（Read Only、Read & Modify、Manage）、グループの複数選択。
- **プロジェクトの設定の「Access」タブ:** `manage` を持つユーザーが、そのプロジェクトの付与を見て、足して、外せる。継承された付与（親から）は編集できない行として出し、
  どのプロジェクトから来たかを表示する。
- 権限が無い操作（作成、編集、削除、キュー投入）のボタンは、`access_rules.get_my_access` で `view` のときに無効にする。サーバー側の判定が正で、画面は表示だけを整える。
- 権限のあるプロジェクトの祖先で中身が見えないものは、グレーの名前だけの行として出し、開くと見られる子だけが並ぶ。
- 一覧ページの件数と統計はサーバーが絞り込んだ値をそのまま出す。

## 5. 複数 company と RBAC の関係

- 付与は company の中のプロジェクトにだけ付く（`project_access.company`）。company をまたぐ付与は無い。
- 同じ人が 2 つの company で別のグループを持てば、company ごとに別々に判定される（user ID が別なので `Groups` も別）。
- SSO のグループ名は company をまたいで同じ名前になりうる。付与は `(company, group_lc)` で引くので、混ざらない。

## 6. RBAC 無効時の互換と移行

### 6.1 互換の保証

1. `rbac.enabled` が false（既定）なら、コンテナは `access.Disabled` を配線し、`access_rules.*` と `user_groups.*` を登録せず、
   `Endpoint.Access` を読む層 1 の処理も付けない。`model.Endpoint` に足すフィールドは零値で影響しない。
2. `group_companies` が空（既定）なら、SSO と SCIM の処理は今のまま（`company` は 1 つ）。`organization.get_user_companies` と `auth.login` の追加項目は出さない。
3. 保証のためのテスト（§8）:
   - **フィルターの同一性:** `access.Disabled` で全サービスの検索条件を組み立て、リポジトリが生成する Mongo のフィルター（BSON）を、この設計の導入前に保存した
     ゴールデンと比べる。
   - **登録の同一性:** 無効のとき、`List()` が返すエンドポイント名と最低バージョンが `docs/compat/endpoints.json` と一致する（`access_rules.*` が無い）。
   - **`test/compat`:** 既定（無効）で全件一致。さらに「`rbac.enabled=true` で付与ゼロ」の状態でも全件一致することを確認する（有効にしただけでは何も変わらないことの保証）。
4. 新しいインデックスは、有効にしたときだけ作る（`project_access`、`projects` の `(company, path)`）。`identity` のインデックスの置き換えは
   SSO または SCIM が有効なときだけ行う。

### 6.2 既存 DB への移行

| 対象 | 内容 |
| --- | --- |
| `project_access`（新規コレクション、backend DB） | `rbac.enabled` で起動したとき `(company, project, group_lc)` 一意と `(company, group_lc)` を作る。データの移行は無い（既存のプロジェクトは付与なし = 全員が使える） |
| `project` の `(company, path)` | 子孫の展開に必要。既存のインデックスに無ければ作る。`path` は既に全プロジェクトに入っている |
| `identity` | `(saml.provider, saml.subject)` の一意を `(company, saml.provider, saml.subject)` の一意に置き換える（先に新しいインデックスを作り、できたら古いものを落とす。重複は無いので失敗しない）。`(person_id)` を追加。`person_id`、`email`、`last_login`、`membership` は **バックフィルしない**（無いときの既定値: `person_id` = `_id`、`membership` = `source` から導く、`last_login` = 空） |
| 戻し | `rbac.enabled=false` に戻せば `project_access` は読まれない（データは残る）。`identity` のインデックスを古い形に戻すのは、複数 company を使い始めた後は重複で作れない。戻す前に、同じ `(provider, subject)` を持つ他の company の identity を片付けること |
| 追加の company | §2.6 |

`projects.update` などの Python 互換のスキーマ（`project` ドキュメント）は変えない。`project_access` と `identity` の新しいフィールドは Python 版が読まない
コレクションとフィールドにだけ置く。

## 7. 実装の分担案

次の 4 つに分け、並行で進められる。依存は矢印の先が前提である。

```
A（データモデルと管理 API）  ──┐
                                ├─►  C（認可の判定と一覧の絞り込み）
B（複数 company と切り替え） ──┘          ▲
                                          │
D（Web）  ← A と B と C の API の形が決まれば並行できる
```

### A. データモデルと管理 API

- 内容: `project_access` のストア、`access_rules.*` と `user_groups.*`、`access.Policy` の **型と Disabled と計算部分**（付与から `Restricted` と `Denied`
  を計算する純粋関数とキャッシュ）、設定の読み込み（`rbac.*`）、インデックス、監査ログ。グループ名の変更に伴う付与の書き換え。
- 触る範囲: 新規 `internal/application/access/`、新規 `internal/infrastructure/mongo/access/`、`internal/config/`、`internal/container/`（配線）、
  `internal/infrastructure/mongo/migration/indexes.go`、`internal/application/identity/service.go`（グループ更新の連動だけ）。
- 前提: なし。最初に Policy のインターフェース（§3.2）と `Level` の型を確定して、B、C、D に渡す。

### B. 複数 company と切り替え

- 内容: `identity` の追加フィールドと `person_id`、インデックスの置き換え、`group_companies` と `unmapped_groups` の設定、SAML ログインの複数 company の処理
  （JIT、無効化、`last_login`）、追加の company の作成、`organization.get_user_companies`、`auth.login` の `company`、メールの補完。
- 触る範囲: `internal/application/identity/`（saml.go、service.go、types.go）、`internal/application/sso/`、`internal/application/auth/`
  （register.go のみ）、`internal/application/organization/service.go`、`internal/application/user/`（メール補完）、`internal/infrastructure/mongo/identity/`、
  `internal/infrastructure/mongo/auth/`、`internal/config/`。
- 前提: なし（A と独立）。A と同じ `internal/config/` と `identity/service.go` を触るので、設定の項目名と、`UpdateGroup` の呼び出し口を A と先に合わせる。

### C. 認可の判定と一覧の絞り込み

- 内容: `model.Endpoint.Access`、`handleAPI` の層 1、各サービスの層 2（`domain.Scope.DeniedProjects` と Mongo のフィルター、`include_stats`）、プロジェクトをまたぐ操作、
  `_many` 系の `failures`、キューとワーカーの `AllowedRoles`、ID → プロジェクトの LRU。**エンドポイントの分類表**（全 `endpoints.json` を `Access` または「判定なし」に割り付ける）。
- 触る範囲: `internal/model/api.go`、`internal/infrastructure/http/`、`internal/application/{project,taskread,taskedit,tasklifecycle,modelfamily,report,queue,organization,eventmetric}/`
  と対応する `internal/infrastructure/mongo/*`。作業量が一番大きい。サービスごと（project、task 系、model と report、event、queue と organization）に分割できる
  （分割の境界は `domain.Scope` と `Access` の型を A が先に固定した後）。
- 前提: A の Policy。B には依存しない（RBAC は単一 company でも動く）。

### D. Web

- 内容: company の切り替え（ユーザーメニュー）、Access Rules ページ、プロジェクトの Access タブ、`get_my_access` によるボタンの無効化、グレーの祖先の行、
  Playwright の E2E（モックではなく実サーバー）。
- 触る範囲: `web/src/components/Layout.tsx`、`web/src/lib/auth.tsx`、新規ページとコンポーネント、`web/e2e/`。
- 前提: API の要求と応答の形（§2.3、§4.1）。A、B の実装を待たずにモックサーバーで進めてよいが、結合は A、B、C が入ってから。

### E. 共通

- `docs/auth/rbac.md`（この文書）の更新、README の注意（SAML の遅れ、キューとワーカー）、性能計測（§3.7）。C の後。

## 8. テスト計画

### 8.1 単体

- `access`: 付与から `Restricted`、`Denied`、`Visible-ancestors` を計算する。階層（親と子で別のグループ）、複数グループ、`guest` の上限、admin の迂回、
  付与の無いサブツリー、移動後の再計算、キャッシュの TTL と即時破棄。
- 分類表のテスト: `endpoints.json` の全エンドポイントが `Access`、「company 全体」、「判定なし」のどれかに分類されている（未分類があると失敗）。
  `get_all*` 系の全サービスが `DeniedProjects` を受け取っていること（フェイクのリポジトリで `Scope.DeniedProjects` が渡る）を確認する。
- フィルターのゴールデン（§6.1）。`$nin` が `company` と同じ `$and` に入ること。
- identity: `group_companies` の解決、所属の追加と外れ、`unmapped_groups`、`person_id` の再利用、`membership` が `scim` のときに外れないこと、メールの補完。
- `auth.login` の `company`: 別の人の company と無効な company の拒否。

### 8.2 統合（実 MongoDB）

- 付与のあるデータで、一覧の件数、ページング、`scroll_id`、`include_stats`、`organization.get_entities_count` が、見えない項目を除いた値になる。
- `_many` 系の `failures`。プロジェクトの移動で権限が変わる。サブプロジェクトの継承。
- 2 つの company を使うユーザーで、トークンと API キーが company ごとに別のデータを返す。

### 8.3 E2E（Keycloak の SSO スタック `test/sso`）

SSO 文書 §7 のスタックに、グループ属性を含むユーザーと company を 2 つ足す。

1. グループ `ml-team-a` と `ml-team-b` に所属するユーザーでログインし、2 つの company が `get_user_companies` に出る。Web で切り替えられる。
2. IdP でグループを外して再ログインすると、その company の identity が無効になり、旧トークンと API キーが拒否される。もう一方の company は使える。
3. SCIM でグループの `members` を変えると、付与が変わり、Web の一覧とボタンが変わる（`cache_sec` 以内の遅れを許容）。
4. `view` のユーザーが編集 API を叩いて 403、`none` のユーザーは not found、付与の無いプロジェクトは両方とも使える。
5. Playwright: Access Rules の追加と取り消し、プロジェクトの Access タブ、company の切り替え、ボタンの無効化。

### 8.4 `test/compat`

- 既定（無効）: 全件一致。
- `rbac.enabled=true` かつ付与ゼロ: 全件一致。
- 付与あり: Python 版には対応する挙動が無いので比較しない。代わりに、同じシナリオで管理者のトークンでは Python と一致することを確認する。

### 8.5 性能

§3.7 の 4 通りの計測を PR #9 の手順で行い、結果を `docs/performance/` に足す。

## 9. 決めきれない点

| # | 論点 | 選択肢 | 推奨 |
| --- | --- | --- | --- |
| 1 | 画面の切り替えの置き場所 | (a) ユーザーメニューに Workspace を足す。(b) 既存の「Team's Work」を company の切り替えに置き換える | (a)。「Team's Work」は company ではなくユーザーの絞り込みで、置き換えると本家 UI と挙動が変わる。要望に「Team's Work を使う想定」とあるので、確認したい |
| 2 | 切り替えの API | (a) `auth.login` に `company` を足す。(b) `auth.switch_company` を新設 | (a)。Enterprise の API は確認できていない |
| 3 | `unmapped_groups` の既定 | `deny` または `provider_company` | `deny`（最小権限）。ただし `group_companies` を足した直後に、IdP のグループ設定が不十分だとログインできなくなる |
| 4 | 権限を弱めたときの遅れ | (a) `cache_sec`（5 秒）の遅れを許す。(b) Redis で破棄を通知（1 要求あたり Redis 1 往復を足す）。(c) キャッシュなし | (a)。gate と同じ。厳しい要件が出たら (b) |
| 5 | 見えないプロジェクトの扱い | (a) 見えないプロジェクトの ID は not found。(b) 403 を返して存在を示す | (a)（存在を教えない）。ただし書き込みで `view` がある場合は 403（権限が足りないと分かるほうが運用しやすい） |
| 6 | 祖先の見せ方 | 付与されたプロジェクトの祖先のうち、制限されているものを (a) 名前だけ見せる（中身は絞る）。(b) 見せない（子が孤立する） | (a)。階層の画面が壊れないため |
| 7 | `superuser` の扱い | (a) `user` と同じ。(b) `admin` と同じ（全プロジェクトで `manage`） | (a)。Python 版の `superuser` はデータの権限を持たない |
| 8 | 付与の対象 | (a) グループだけ。(b) グループとユーザーとサービスアカウント（`principal`） | (a)（要望どおり）。(b) に拡張するなら、`project_access.group` を `principal: {type, id}` にしておくほうが後から楽。今から `principal` で作るかどうか |
| 9 | 付与の 3 段階 | `manage` を持たせるか（Enterprise の公開情報は Read Only と Read & Modify の 2 段階） | 要望が 3 段階なので採用。`manage` は付与の委任とプロジェクトの移動、削除に使う |
| 10 | 追加の company の作成 | (a) 設定の一覧から起動時に作る。(b) API で作る | (a)。company の削除と改名は扱わない。company 数が増えるなら (b) を別の作業にする |
| 11 | 複数タブでの切り替え | (a) `localStorage` を共有し、全タブが同じ company になる。(b) タブごとに `sessionStorage` | (a)。現状のトークンの保存方式のまま。タブごとに別の company を開きたい要望が出たら (b) |
| 12 | `Denied` が非常に大きい運用 | (a) 上限（5000）で警告。(b) タスクとモデルに ACL 用のフィールドを非正規化して持つ | (a)。計測（§3.7）で足りなければ (b)。(b) は Python 版が読むコレクションへのフィールド追加になるので、互換の確認が別途要る |
| 13 | SAML のグループ変化の反映 | ログイン時だけ。SCIM を併用すると即時 | 現状のまま。SAML だけで運用する場合はトークンの有効期間（`expiration_sec` の上限）を短くすることを README に書く |
| 14 | 2 つ目以降の company のメール | (a) `identity.email` に持つ。(b) auth の `user.email` の一意制約を外す | (a)。(b) は Python 版が作るインデックスと食い違う |

## 10. 実 IdP と実環境で確認できていない点

- Okta と Entra ID の実テナントは使えない。グループ属性の名前と、複数 company を使うグループの設計は、公式ドキュメントの例に基づく。
- Enterprise の RBAC と複数 company の実際の画面と API は、公開ドキュメントから確認できなかった。この設計の API 名、レベル（`manage`）、
  切り替えの操作は独自の判断である。
- 性能の数字（§3.7 の合格条件）は目標であり、実測していない。

## 11. 実装で設計から変えた点

§9 の決めきれない点は、すべて推奨を採った。実装の途中で次を変えた。

| 箇所 | 変更 | 理由 |
| --- | --- | --- |
| 最初の付与（§4.1） | 付与の無いプロジェクトに最初の付与を作れるのは admin（system、root を含む）だけ。付与があるプロジェクトでは `manage` を持つ人も作れる | 付与の無いプロジェクトは全員が `manage` 扱いなので、一般ユーザーが自分のグループだけに付与して他を締め出せてしまう |
| RBAC が有効かどうかの通知 | `users.get_current_user` の応答に、有効なときだけ `rbac: {enabled: true}` を足す | Web がログイン後に必ず呼ぶ API だから。無効なら応答は今と同じ。**有効にすると、権限が 0 件でも `test/compat` でこのフィールドだけが Python と異なる**（§6.1 の 3 の例外） |
| ワーカー（§1.7、§3.4） | `workers.register`、`unregister`、`status_report` は company の全員が使える。キューの作成、変更、削除、メタデータ、`clear_queue` は admin だけ | clearml-agent は一般ユーザーの API キーで登録と報告をする |
| `Endpoint.Access`（§3.2） | 各サービスの登録には書かず、`internal/application/access/classify.go` の分類表 1 か所から登録時に付ける。1 つのエンドポイントに複数の ID 項目があるので配列にし、`Mode`（`many`、`filter`、`batch`）を足した。親をパス名で決める `projects.create` などのため、`project_name` / `parent_name` を足した | 分類漏れをテスト 1 か所で検出するため |
| `identity_company_saml` | `sparse` ではなく `saml.provider` が存在する文書だけの partial filter にした | 複合の sparse インデックスは `company` だけがある文書も対象にするので、SAML を持たない identity が 2 件目で重複になった |
| 設定の置き場所（§1.5） | `group_companies` と `unmapped_groups` は SSO の設定ローダー（`internal/infrastructure/ssoconfig`）のプロバイダー設定に入れた | 既存の SSO 設定と同じ場所で読むため |
| ログイン直後の company（§2.4） | `last_login` が無いときは company の ID の昇順 | identity の層は company 名を持たないため |
| `person_id`（§1.3） | 最初の identity は自分の `_id` を入れる。2 つ目以降は再利用する | 新しい UUID を作る必要が無いため |
| projects の絞り込み（§3.3） | 子プロジェクトの集計は `ListableDenied` を使う。`DeniedProjects` が空でないときは、ユーザーごとに結果が変わるので、`distinctValues` とタグのキャッシュを使わない | 一覧に出るプロジェクトだけを数えるため |

既知の制約:

- `auth.login {company}` で切り替えた後のログアウトは、IdP のシングルログアウトを送らない（SSO セッションの記録がログインしたユーザーにしか無い）。
- `queues.get_next_task`（エージェントの取り出し）は、取り出すまでタスクが決まらないので company 全体のまま。
- RBAC を有効にした環境で Web の E2E を流すときは、`E2E_ACCESS_KEY` / `E2E_SECRET_KEY` に admin か system の資格情報を渡す（準備で作るキューが admin 専用になるため）。
