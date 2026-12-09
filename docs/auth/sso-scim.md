# SAML 2.0 SSO と SCIM 2.0 ユーザー管理

SSO と SCIM はどちらも既定で無効である。無効の間は、既存のログイン（simple、固定ユーザー）、SDK の API キー、
`test/compat` の応答は変わらない。

## 1. 現状の認証

### 1.1 サーバー側

| 要素 | 場所 | 内容 |
| --- | --- | --- |
| 認証器 | `internal/infrastructure/auth/authenticator.go` | `Authorization: Bearer <jwt>`、`Basic <access_key:secret_key>`、無ければ cookie `clearml_token_basic`（`CLEARML_API_SESSION_COOKIE_NAME`）を Bearer として扱う。成功後に `X-Clearml-Act-As` / `Impersonate-As` を適用する |
| トークン | `internal/infrastructure/auth/tokens.go` | HS256 の JWT。identity（user、company、role、user_name、company_name）、`session_id`、`exp` を持つ。失効は MongoDB の `goserver_state` に TTL 付きで保存する |
| `auth.login` | `internal/application/auth/register.go` | 認証済みの呼び出し元に新しいトークンを発行し、cookie を設定する |
| `auth.logout` | 同上 | トークンの `session_id` を失効させ、cookie を消す |
| `auth.create_user` | 同上 | auth DB の `user` と backend DB の `user` を作る（system / root 専用） |
| `login.supported_modes` | `internal/application/platformapi/login` | `basic.enabled`（固定ユーザー）、`sso`、`sso_providers` を返す。現在 `sso` と `sso_providers` は空 |
| ユーザー | auth DB `user`（`_id`、name、role、company、credentials、email、autocreated）、backend DB `user`（表示名など） | auth の `user` は Python 版が `strict` なので、フィールドを足さない |

### 1.2 Web

`web/src/lib/auth.tsx` と `web/src/pages/LoginPage.tsx`。`login.supported_modes` の `basic.enabled` が false なら simple
（Full Name だけ。webserver の API キーで `users.get_all` と `auth.create_user` を呼び、`auth.login` に
`X-Clearml-Impersonate-As` を付けてトークンを得る）、true なら Username と Password。トークンは `localStorage`
（`clearml-react-token`）に保存し、API 呼び出しは `Authorization: Bearer` で送る。

本家 UI のソースにある SSO 関連の定義は `login.supported_modes` の型だけである。
要求に `state` と `callback_url_prefix`（各 SSO プロバイダーのコールバック URL の前置き）、応答に
`sso`（名前から URL への対応）と `sso_providers`（`name`、`url`、`display_name`）がある。
Enterprise 版の画面と挙動は公開ドキュメントから確認できなかったため、この型に合わせ、画面は既存のログインページ
（ダークテーマのカード）にプロバイダーごとのボタンを足す形にした。

## 2. 全体構成

```
IdP (Keycloak / Okta / Entra ID)
   │ SAML Redirect/POST            │ SCIM 2.0 (HTTPS, Bearer)
   ▼                               ▼
internal/infrastructure/ssohttp    internal/infrastructure/scimhttp     ← net/http のハンドラー
   │                               │
internal/application/sso           internal/application/scim            ← ユースケース
   │ ports                         │
   └──────────── internal/application/identity ───────────┘             ← JIT、役割の決定、有効/無効、グループ
                          │ ports
infrastructure/saml (gosaml2)   infrastructure/mongo/identity   infrastructure/mongo/sso
```

依存方向は `docs/architecture/dependency-direction.md` に従う。application は gosaml2 を import しない
（XML 署名検証は infrastructure の adapter に置き、application は検証済みの `sso.Assertion` だけを受け取る）。
`internal/container` が配線する。

HTTP の入口は `internal/infrastructure/http` の `Options.Routes` に追加するルートである。`handleAPI`（`service.action`）
とは別の `net/http` ハンドラーで、`CLEARML_API_STRIP_PREFIX` がある場合は接頭辞付きのパスにも登録する。

### 2.1 エンドポイント

SAML（`{id}` は設定したプロバイダー ID）:

| メソッドとパス | 内容 |
| --- | --- |
| `GET /sso/saml/{id}/metadata` | SP メタデータ（`EntityDescriptor`）。ACS、署名・暗号化の証明書を含む |
| `GET /sso/saml/{id}/login?next=/path` | SP-initiated。AuthnRequest を作り IdP へ 302（Redirect）または自動 POST フォーム |
| `POST /sso/saml/{id}/acs` | Assertion Consumer Service。`SAMLResponse` と `RelayState` を受ける |
| `POST /sso/saml/{id}/logout` | SP-initiated ログアウト（GET では副作用を起こさない。リンクや画像でログアウトさせられないため POST のみ）。セッションを失効し、IdP の SLO URL があれば LogoutRequest を送る |
| `GET,POST /sso/saml/{id}/slo` | IdP が SP-initiated ログアウト後に戻る先。何も検証せず `/login` へ 303 で戻すだけ |

SCIM は `/scim/v2` の下（§4）。どちらも nginx の `/api/` 経由なら `/api/sso/...`、`/api/scim/v2/...` になる。

Web に露出する API は `login.supported_modes` の拡張だけである。
`sso_providers` に `{name, display_name, url}` を返し、`url` は `callback_url_prefix`（無ければ `sso.base_url`）に
`/sso/saml/{id}/login` を付けたものにする。`sso` は `{name: url}` の対応。

## 3. SAML 2.0

### 3.1 ライブラリの選定

| | russellhaering/gosaml2 | crewjam/saml |
| --- | --- | --- |
| 最新版（2026-12-07 時点） | v0.12.0（2026-08-05） | v0.6.3（2026-11-08）。GitHub Releases は無く、タグのみ |
| 範囲 | SP のみ（AuthnRequest、Response 検証、メタデータ、SLO、EncryptedAssertion の復号） | IdP と SP |
| XML 署名 | goxmldsig v1.6.1 | 同じ（goxmldsig） |
| 公開済みの脆弱性 | 署名検証バイパス（2020、Critical）、nil 参照の DoS（2022）、Deflate 爆弾（2023）、CBC padding panic、未署名 LogoutRequest の受理（2026-03）、短い CipherValue の panic、未署名 LogoutResponse の受理、XML round-trip の割り当て増幅（2026-08）。v0.12.0 までに修正済み（v0.12.0 のリリースノートに未署名 LogoutResponse の拒否、XML トークン数の上限、復号 panic の修正がある） | 複数 Assertion による署名バイパス（2022）、Deflate 爆弾（CVE-2023-28119）、XSS（CVE-2023-45683）、encoding/xml 由来の署名偽造（CVE-2020-27846） |
| 保守 | 継続中。修正は GHSA で公開され、リリースノートに互換性の注意がある | 継続中だが、v0.6.1〜v0.6.3 が 2 日間隔で出ており API の変動が大きい |

**gosaml2 v0.12.0 を採用する。** SP だけを使うので IdP 側のコードを持ち込まない。
過去の脆弱性は署名検証、復号、XML 解析の境界に集中しており、いずれも利用側が補う設計ではなくライブラリ内で修正されている。
利用側の責任は次の 4 つに絞る。

1. `SkipSignatureValidation` を設定可能にしない（常に false）。
2. Assertion が 1 つだけで、Response か Assertion のどちらかの署名が検証済みであることを確認する。
3. 時刻、Audience、`InResponseTo`、リプレイを自前で検証する（gosaml2 は `InResponseTo` と再利用を見ない）。
4. `MaximumDecompressedBodySize`（1 MiB）と `MaximumXMLTokens`（50000）を、ライブラリの既定に頼らず実装で明示的に設定する。

gosaml2 v0.12.0 には `ClockSkew` が無い（main にはある）。`SAMLServiceProvider.Clock` を許容幅だけ過去にずらして
SubjectConfirmationData の期限検証に使い、Conditions の `NotBefore` / `NotOnOrAfter` と `AuthnInstant` は自前で実時刻と許容幅で判定する。

SCIM のライブラリは、サーバー全体を担う `elimity-com/scim`（タグ付きリリースが無く pseudo-version のみ）を使わない。
IdP ごとの癖（§4.5）を扱うため、リソース、PATCH、ページングは自前で書く。
フィルターと属性パスの構文解析だけ `github.com/scim2/filter-parser/v2`（v2.3.1、RFC 7644 の文法）を使う。

### 3.2 設定

環境変数（`CLEARML__apiserver__auth__sso__...`）と HOCON（`apiserver.auth.sso`）の両方で設定する。HOCON はこのリポジトリの
`internal/config/hocon.go` が `CLEARML__` 環境変数に展開する。オブジェクトのリストは JSON 文字列になる。

| 環境変数 | 既定 | 内容 |
| --- | --- | --- |
| `CLEARML__apiserver__auth__sso__enabled` | `false` | SSO 全体のスイッチ |
| `CLEARML__apiserver__auth__sso__base_url` | なし（有効時は必須） | ブラウザから見た API のルート（例 `https://clearml.example.com/api`）。ACS、メタデータ、SLO の URL の基準 |
| `CLEARML__apiserver__auth__sso__exclusive` | `false` | true なら、ログインページが SSO ボタンだけを表示する（Username、Password、Full Name の入力を隠す）。API 側の既存認証は止めない（§3.9） |
| `CLEARML__apiserver__auth__sso__providers` | `[]` | プロバイダーの JSON リスト（下表） |

プロバイダー 1 件（JSON のキー）:

| キー | 既定 | 内容 |
| --- | --- | --- |
| `id` | 必須 | URL に使う英数字、`-`、`_`。重複不可 |
| `display_name` | `id` | ボタンの表示名 |
| `company` | `CLEARML_API_DEFAULT_COMPANY` | ユーザーを作る company |
| `idp_metadata_url` / `idp_metadata_file` / `idp_metadata_xml` | いずれか 1 つ | IdP メタデータ。URL は初回使用時に取得し 1 時間キャッシュする（起動時には取得しない。IdP が止まっていても apiserver は起動する）。メタデータの署名用証明書はすべて信頼する |
| `idp_entity_id`、`idp_sso_url`、`idp_slo_url`、`idp_certificates` | メタデータから | メタデータを使わない場合の手動指定。`idp_certificates` は PEM のリスト |
| `sp_entity_id` | `<base_url>/sso/saml/<id>/metadata` | SP の EntityID（Audience の期待値） |
| `sp_certificate_file`、`sp_private_key_file` | なし | SP の署名・暗号化の鍵。AuthnRequest の署名、SLO の署名、EncryptedAssertion の復号に使う。ファイルのパスで指定し、PEM を環境変数に直接入れない |
| `sign_requests` | `false` | AuthnRequest と LogoutRequest に署名する（鍵が必要） |
| `sso_binding` | `redirect` | AuthnRequest の送信方法。`redirect` または `post` |
| `name_id_format` | `emailAddress` | AuthnRequest の `NameIDPolicy` |
| `attributes.email` | `email` | 属性名。`urn:oid:...`、Entra の長い claim URI も指定できる |
| `attributes.name` / `given_name` / `family_name` | `displayName` / `givenName` / `surname` | 表示名の元。`name` が無ければ `given_name family_name`、それも無ければメール |
| `attributes.groups` | `groups` | グループ名の属性。複数値 |
| `jit` | `true` | 初回ログインでユーザーを作る。false なら事前にプロビジョニング（SCIM）済みの人だけが入れる |
| `default_role` | `user` | JIT で作るユーザーの役割。`admin`、`superuser`、`user`、`annotator`、`guest` から選ぶ |
| `group_roles` | `{}` | グループ名から役割への対応（§5）。空なら IdP は役割を変えない |
| `allow_idp_initiated` | `false` | IdP-initiated を受ける（§3.4） |
| `allowed_email_domains` | `[]` | 空でなければ、メールのドメインがこの中にあるユーザーだけを受け入れる。設定すると `link_by_email` も有効になる（§3.5） |
| `link_by_email` | `false` | 初回ログインで、メールが `userName` と一致する既存ユーザー（SAML 未結び付け）へ結び付ける。IdP がメールの所有を検証する場合だけ true にする（§3.5） |
| `clock_skew_sec` | `60` | 時刻検証の許容幅 |
| `max_assertion_age_sec` | `300` | `IssueInstant` の最大経過秒。IdP-initiated の再利用を狭める |
| `slo_enabled` | `false` | ログアウト時に IdP へ LogoutRequest を送る（SP-initiated のみ）。IdP-initiated の LogoutRequest は受け付けず、`/slo` は LogoutResponse の署名も検証しないため、SP メタデータに SingleLogoutService を載せない（§3.6） |

起動時に設定を検証する。ID の重複、`base_url` の欠落、`sp_entity_id` が URL でない、メタデータ指定が無い、
`sign_requests` なのに鍵が無い、`group_roles` が system / root を指す、を拒否して apiserver を起動しない。

### 3.3 SP-initiated ログイン

1. ブラウザが `GET /sso/saml/{id}/login?next=/dashboard` を開く。`next` は先頭が `/` で `//` や `\` を含まない相対パスだけを許し、
   不正なら `/` にする（オープンリダイレクトの防止）。
2. サーバーが AuthnRequest（`ID` は `_` + 128 bit の乱数、`IssueInstant`、`AssertionConsumerServiceURL`、
   `NameIDPolicy`）を作り、乱数の `RelayState` を採番する。MongoDB の `goserver_state` に flow を 10 分の TTL で保存する。
3. 同じ応答で flow nonce の cookie `clearml_sso_flow` を設定する（乱数、`HttpOnly`、`Secure`、`SameSite=None`、10 分、
   Path は ACS）。nonce は MongoDB の flow にも保存する。
4. IdP へ 302（Redirect Binding。署名する場合は `SigAlg` と `Signature` を付ける）か、自動 POST フォームを返す。

**ブラウザ束縛（login CSRF の防止）。** ACS は IdP からのクロスサイト POST なので、`SameSite=Lax`/`Strict` の cookie は
送られない。そのため flow cookie は `SameSite=None` が必須で、`Secure` も必須になる（HTTPS で公開すること。
`localhost` の検証は主要ブラウザが Secure cookie を許す）。ACS は `RelayState` で引いた flow の nonce と cookie の値を
定数時間で比べ、一致しなければ `invalid_response` で拒否する。これにより、攻撃者が自分の flow で得た Response を
被害者のブラウザへ送り込んでも、被害者は攻撃者のアカウントでログインしない。cookie は ACS の応答で必ず削除する。
IdP-initiated（`allow_idp_initiated`）の Response には対応する flow が無いためこの束縛が効かず、login CSRF と
Response の差し替えに対して無防備になる。既定は無効で、必要な場合だけ有効にし、有効にしたら `allowed_email_domains` と
`max_assertion_age_sec` を併せて絞ること。

### 3.4 ACS（Response の検証）

`POST /sso/saml/{id}/acs`。次の順に検証し、1 つでも失敗したら 401 のエラーページ（`/login?sso_error=<code>` へ 303）にする。
理由の詳細はログにだけ書き、画面には分類コード（`invalid_response`、`expired`、`replay`、`not_allowed`、`user_disabled`、
`provisioning_failed`）だけを出す。

1. ボディの大きさを 1 MiB までに制限する。`SAMLResponse` は base64。
2. gosaml2 の `ValidateEncodedResponse`: XML 署名（IdP の証明書。複数可）、必要なら EncryptedAssertion の復号、
   Issuer、Status が Success、`Recipient` が ACS URL、SubjectConfirmationData の期限。
3. Assertion がちょうど 1 つ。Response か Assertion のどちらかの署名が検証済み。
4. Audience が `sp_entity_id` を含む。`NotBefore` と `NotOnOrAfter` を `clock_skew_sec` の幅で判定する。
   `IssueInstant` が `max_assertion_age_sec` より古くない。`SubjectConfirmationData.NotBefore` があれば同様に判定する。
5. `InResponseTo`:
   - ある場合、`RelayState` で引いた MongoDB の flow の `request_id` と一致する。flow は `FindOneAndDelete` で原子的に取り出して削除する。
     flow が無い、プロバイダーが違う、`request_id` が違う場合は拒否する。
   - 無い場合（IdP-initiated）、`allow_idp_initiated` が true のときだけ受ける。`RelayState` は相対パスだけを `next` として使う。
6. リプレイ: すべての検証（5 と手順 7、8）に通った後で、Assertion の `ID` を MongoDB の `goserver_state` へ期限付きかつ未登録時だけ保存する。
   既にあれば拒否する。共有状態を保存できないときはログインを拒否する（フェイルクローズ）。
7. `NameID` が空でない。`Format` が `transient` の場合は、属性のメールを安定した識別子として使う（メールが無ければ拒否）。
8. `allowed_email_domains` を満たす。

### 3.5 ユーザーの対応づけと JIT

識別子は `(provider, NameID)` である。`identity` コレクション（§4.7）に `(provider, subject)` で引く。

1. 見つかった: そのユーザー。
2. 見つからず、`allowed_email_domains` を設定済み、または `link_by_email: true` のときだけ、属性のメールが既存ユーザー
   （SCIM で作られたものなど）の `userName` と大文字小文字を無視して一致し、そのユーザーがどの SAML 識別子にも
   結び付いていない場合に、その識別子を結び付ける。NameID は `userName` と照合しない（IdP によっては利用者が選べる値で、
   メールの所有の証明にもならない）。別の SAML 識別子（別プロバイダーを含む）に結び付き済みなら `provisioning_failed` で拒否する。
   どちらの設定も無ければメールでは結び付けず、SCIM で先に作ったユーザーは `jit: true` でも新規作成と衝突して拒否される。
3. それ以外で `jit` が true: ユーザーを作る。auth の `user`（role は §5 の結果、email は属性のメール）、backend の `user`
   （表示名）、`identity`（`active=true`）の順に作り、途中で失敗したら作ったものを戻す。メールが既存の（SSO 管理でない）
   ユーザーと衝突したら `provisioning_failed` にする。**既存のローカルユーザーへメールだけで自動的に結び付けることはしない**
   （IdP が任意のメールを主張できるため、アカウント乗っ取りの経路になる）。
4. `jit` が false で見つからない: `not_allowed`。

見つかったユーザーの `active=false` なら `user_disabled`。ログインのたびに、IdP の属性で表示名を更新し、
`group_roles` があれば役割を更新する（§5）。

成功したら `auth.Service.TokenForUser` でトークンを発行し（`session_id` つき）、cookie `clearml_token_basic` に設定して
`next` の相対パスへ 303 で戻す。トークンは URL に出さない。Web は `/sso/callback` ページで、cookie だけを根拠に
`auth.login`（Authorization ヘッダー無し）を呼んでトークンを受け取り、`localStorage` に保存する（§6）。

### 3.6 ログアウト

- ローカル: `auth.logout` が `session_id` を失効し cookie を消す（既存）。
- ログイン時に `sso:sess:<provider>:<NameID>` へ `session_id` を保存し（TTL はトークンの有効期間）、
  `sso:sessinfo:<session_id>` に `NameID` と `SessionIndex` を保存する。
- `slo_enabled` かつ `idp_slo_url` がある場合、`POST /sso/saml/{id}/logout` がトークンを失効して cookie を消し、
  LogoutRequest（`NameID`、`SessionIndex`、署名つき）を IdP へ送る。IdP は `/slo` へ戻り、`/slo` は何も検証せず
  副作用なしで `/login` へ 303 で戻すだけである（ローカルのセッションは `/logout` の時点で失効済み）。
- IdP-initiated の LogoutRequest と LogoutResponse の署名検証は実装していない。このため SP メタデータには
  SingleLogoutService を載せない。IdP 側のセッションの終了が要件なら、IdP のセッション期限で管理する。
- `slo_enabled` が false なら、ローカルのログアウトだけを行う。IdP 側のセッションは残る。

### 3.7 複数の IdP

プロバイダーごとに ACS、メタデータ、SLO、`identity` の `(provider, subject)`、リプレイのキー、`group_roles` を持つ。
同じ人が 2 つのプロバイダーから入る場合、SCIM の `userName`（メール）で最初に結び付いた 1 つのユーザーに、
後からもう一方のプロバイダーの識別子が結び付く（§3.5 の 2）。結び付きは識別子ごとに独立し、片方を外してもユーザーは残る。

### 3.8 時計のずれとキャッシュ

- 許容幅は既定 60 秒。IdP とサーバーの NTP 同期が前提である。
- IdP メタデータは 1 時間キャッシュし、署名検証に失敗したときは 1 回だけ再取得して再検証する（証明書のローテーション対応）。
  取得に失敗したら古いキャッシュを使い続ける。キャッシュが無ければログインを拒否する。

### 3.9 既存のログインとの共存

- 有効にしても、固定ユーザー、simple、API キー、`auth.login` は変わらない。`exclusive` は Web の表示だけを変える。
- SSO を唯一の入口にする場合は、`exclusive` に加えて webserver の API キー（`CLEARML__secure__credentials__webserver__*`）を
  外すか差し替える。simple ログインはこのキーで `auth.create_user` を呼ぶため、キーを残すと API 経由でユーザーを作れる。
  この点は運用の注意として README に残し、サーバー側では強制しない（Python 版との互換のため）。

## 4. SCIM 2.0

RFC 7643（スキーマ）と RFC 7644（プロトコル）。IdP ごとの癖は Okta と Microsoft Entra ID の公式ドキュメントの例に合わせる。

### 4.1 有効化と認証

| 環境変数 | 既定 | 内容 |
| --- | --- | --- |
| `CLEARML__apiserver__auth__scim__enabled` | `false` | 無効なら `/scim/v2/*` は 404 |
| `CLEARML__apiserver__auth__scim__tokens` | `[]` | JSON のリスト `{"name": "okta", "token": "<値>", "company": "<id>"}`。`company` の既定は `CLEARML_API_DEFAULT_COMPANY` |
| `CLEARML__apiserver__auth__group_companies` | `{}` | SAML と SCIM が共用するグループから company・role への対応。1 グループに単一オブジェクトまたはオブジェクトのリストを指定する |
| `CLEARML__apiserver__auth__scim__max_results` | `200` | `count` の上限（既定の `count` は 100） |
| `CLEARML__apiserver__auth__scim__default_role` | `user` | SCIM で作るユーザーの役割 |
| `CLEARML__apiserver__auth__scim__group_roles` | `{}` | グループ名から役割への対応（JSON、§5） |
| `CLEARML__apiserver__auth__scim__gate_cache_sec` | `5` | 無効化の判定のキャッシュ秒数（§4.6） |
| `CLEARML__apiserver__auth__scim__trust_forwarded_headers` | `false` | true のときだけ、SCIM の応答に含めるリンクを `X-Forwarded-Proto`/`X-Forwarded-Host` から作る。値を上書きするプロキシの背後でだけ有効にする（既定は `Host` とリクエストの TLS を使う） |

`Authorization: Bearer <token>` だけを受ける。比較は SHA-256 を取ってから定数時間で行う。トークンが空、16 文字未満、
重複する場合は起動時に拒否する。推奨は 32 文字以上の乱数（例: `openssl rand -base64 32`）で、IdP ごとに別のトークンを使う。共有 `group_companies` が空なら、トークンごとに company が決まり、その company のユーザーとグループだけを扱う。

共有 `group_companies` がある場合は、1 つの Okta アプリと 1 つの SCIM トークンで Group Push を受ける。Okta は通常 User を先に作り、その後に Group membership を送るため、対応するグループがまだ無い User は論理的に保持するがログインを許可しない。グループ追加で対応する company の identity を作成・再有効化し、削除で不要になった company の identity だけを無効化する。User の `active=false` は全 company、`active=true` は現在の Group Push 状態に従って再有効化する。
認証に失敗したら 401 と `WWW-Authenticate: Bearer`、SCIM のエラー本文を返す。SCIM 用のトークンで通常の API は呼べない。

応答の `Content-Type` は `application/scim+json`。要求は `application/scim+json` と `application/json` の両方を受ける。
IdP が送る `Accept` が `application/json` でも応答は `application/scim+json` のままにする（Okta、Entra とも許容する）。
エラーは RFC 7644 §3.12 の形式（`schemas`、`status`（文字列）、`scimType`、`detail`）にする。

### 4.2 エンドポイント

| パス | メソッド | 内容 |
| --- | --- | --- |
| `/scim/v2/ServiceProviderConfig` | GET | `patch.supported=true`、`bulk.supported=false`、`filter.supported=true`（`maxResults`）、`changePassword.supported=false`、`sort.supported=false`、`etag.supported=false`、`authenticationSchemes`（`oauthbearertoken`） |
| `/scim/v2/ResourceTypes`、`/ResourceTypes/{id}` | GET | `User`、`Group` |
| `/scim/v2/Schemas`、`/Schemas/{id}` | GET | User と Group のスキーマ（サポートする属性だけ） |
| `/scim/v2/Users` | GET、POST | 一覧（`filter`、`startIndex`、`count`）、作成（201 と `Location`） |
| `/scim/v2/Users/{id}` | GET、PUT、PATCH、DELETE | 取得、置換、部分更新、削除（204） |
| `/scim/v2/Groups`、`/Groups/{id}` | 同上 | グループ |

`.search`（POST）、`/Me`、Bulk は実装しない。`ServiceProviderConfig` にそう書く。

### 4.3 User

サポートする属性（それ以外は受け取って無視し、応答には出さない。必須や型の違反は 400 `invalidValue`）:

| SCIM | ClearML |
| --- | --- |
| `id`（読み取り専用） | auth の `user._id`（ClearML のユーザー ID） |
| `externalId` | `identity.external_id` |
| `userName`（必須、company 内で大文字小文字を無視して一意） | `identity.user_name`。ログインの NameID と対応づける（§3.5） |
| `name.givenName` / `familyName` / `formatted` | backend の `user.given_name` / `family_name` と表示名 |
| `displayName` | auth と backend の `user.name`。無ければ `name.formatted`、それも無ければ `userName` |
| `emails[]`（`value`、`type`、`primary`） | auth の `user.email`。`primary=true`、無ければ最初の `work`、無ければ最初。メールが無く `userName` が `@` を含めばそれを使う |
| `active` | `identity.active`（既定 true） |
| `groups[]`（読み取り専用） | `scim_group` の `members` から算出 |
| `meta`（`resourceType`、`created`、`lastModified`、`location`、`version`） | `identity` から算出。`version` は弱い ETag 形式の文字列（`W/"<n>"`）を返すが、`If-Match` は見ない（ETag 非対応） |

`password` は受け取っても保存しない（ClearML のパスワードは SSO では使わない）。応答に出さない。

メールは auth の `user.email` が一意（sparse）なため、衝突したら 409 `uniqueness` を返す。

### 4.4 Group

| SCIM | ClearML |
| --- | --- |
| `id` | `scim_group._id`（UUID） |
| `displayName`（必須、company 内で一意） | グループ名。§5 の役割の対応の鍵 |
| `externalId` | 同名 |
| `members[]`（`value`、`display`、`$ref`、`type`） | ユーザー ID のリスト。存在しない ID は 400 `invalidValue` |

グループの変更で、該当ユーザーの役割を再計算する（§5）。グループの削除は物理削除で、所属していたユーザーの役割を再計算する。

### 4.5 filter、PATCH、ページング

**filter**: RFC 7644 の文法を `scim2/filter-parser/v2` で解析する。評価できる属性は `id`、`userName`、`externalId`、
`displayName`、`active`、`emails.value`、`emails[type eq "work"]`、`name.givenName`、`name.familyName`、`meta.lastModified`、
`members.value`（グループ）。演算子は `eq ne co sw ew gt ge lt le pr` と `and or not`、括弧。比較の大文字小文字は SCIM の属性定義
（`userName` と `displayName` は無視、`externalId` と `id` は区別）に従う。Okta と Entra が実際に送る `userName eq "x"`、
`externalId eq "x"`、`displayName eq "x"`、Entra の `members eq "id"`（グループ）は、`userName`、`externalId`、`id` の一致だけを
インデックス検索にし、それ以外は company のユーザーを読み込んでメモリ上で評価する。未対応の属性は 400 `invalidFilter`。

**PATCH**: `schemas` が `urn:ietf:params:scim:api:messages:2.0:PatchOp`、`Operations[]`（`op` は大文字小文字を無視）。
`add`、`replace`、`remove` を実装する。対応するパス: `userName`、`externalId`、`displayName`、`active`、`name.givenName`、
`name.familyName`、`name.formatted`、`emails`、`emails[type eq "work"].value`、`emails[primary eq true].value`、
グループの `displayName`、`members`、`members[value eq "<id>"]`。パス無しの `add` と `replace` は値のオブジェクトを属性ごとに適用する
（Okta が `{"op":"replace","value":{"active":false}}` を送る）。IdP の癖:

- Entra は `active` を文字列 `"True"` / `"False"` で送る。真偽値と、大文字小文字を無視した `true` / `false` の文字列を受ける。
- Entra は `emails[type eq "work"].value` のような値つきのパス、`displayName`、`name.givenName` を `replace` で送る。
- Entra のグループの `members` は `add`（`value` が `[{"value":"id"}]`）、`remove`（`path` が `members[value eq "id"]`、
  または `path: "members"` と `value` のリスト）、`replace`（全置換）の 3 つを使う。
- 存在しない値の `remove` は成功扱い（冪等）。`userName` の `remove` は 400 `mutability`。
- 1 リクエストの操作は原子的にまとめて検証し、1 つでも不正なら何も変更せず 400 を返す。

**ページング**: `startIndex`（1 始まり、既定 1、1 未満は 1）、`count`（既定 100、`max_results` を上限、0 は件数だけ）。
応答は `totalResults`、`startIndex`、`itemsPerPage`、`Resources`。順序は `userName`（グループは `displayName`）の昇順で固定する
（`sortBy` は受けて無視する）。

### 4.6 `active=false`、削除、API キー

`active=false`（PUT、PATCH、POST のいずれでも）の効果:

1. `identity.active=false`、`identity.not_before` を現在時刻にする。トークンの `iat` は秒単位なので、`not_before` は
   次の秒に切り上げる（`identity.RevocationTime`）。切り捨てると、同じ秒に発行されたトークンが再有効化後に通ってしまう。
   代わりに、失効の直後 1 秒未満に発行したトークンも拒否される（役割の変更直後の取り直しが 1 回失敗しうる）。
2. 認証の入口（`Authenticator`）が、トークン（Bearer と cookie）と `Basic`（API キー）のどちらでも、ユーザーが無効なら
   401 `invalid credentials: user is deactivated` を返す。`auth.login` を含む全エンドポイントが対象で、`X-Clearml-Act-As` /
   `Impersonate-As` の対象ユーザーが無効の場合も拒否する。
3. `not_before` より前に発行されたトークン（`iat` で判定）は、再度有効にしても使えない。API キー（credentials）は
   `auth` の `user` から消さない。再度有効にすればそのまま使える。
4. SAML のログインは `user_disabled` で拒否する。
5. 判定は各 apiserver プロセスで `gate_cache_sec`（既定 5 秒）キャッシュする。SCIM の変更を受けたプロセスは即座に更新し、
   他のレプリカには最大でこの秒数だけ遅れる。0 ならキャッシュしない。

`DELETE /Users/{id}`（204）は **論理削除** にする:

- 理由: タスクやモデルは作成者としてユーザー ID を持つ。物理削除すると、履歴の表示名が引けなくなり、再利用された ID との混同も起こりうる。
  Python 版にもユーザーの物理削除の API は無い。
- `identity.active=false` と `identity.deleted=true`、`deleted_at` を記録し、`not_before` を更新する。
- auth の `user` から `credentials` を空にし（API キーを永久に失効）、`email` を外す（メールの一意制約を解放。
  元のメールは `identity.deleted_email` に残す）。
- SCIM からは存在しないものとして扱う（GET と PATCH は 404、一覧に出ない）。`userName` と `externalId` の一意制約からも外れるので、
  同じ `userName` の POST は新しい ClearML ユーザーを作る。
- グループの `members` からは外す。

### 4.7 データの保存先

auth の `user` は変更せず、auth DB に 2 つのコレクションを足す（Python 版の `strict` の都合と、Python 版が読む既存のドキュメントを変えないため）。

`identity`（`_id` は auth の `user._id`）:

```
company, person_id, membership, active, scim_active, deleted, user_name, user_name_lc, external_id,
source: "scim" | "saml" | "scim+saml",
saml: [{provider, subject, session_index?}],
saml_groups: [..],                 // 直近の SAML ログインで見えたグループ名
not_before, created, last_modified, version, deleted_at, deleted_email
```

インデックス: `(company, user_name_lc)` のユニーク（`deleted` が false のものだけの部分インデックス）、
`(saml.provider, saml.subject)` のユニーク（sparse）、`(company, external_id)`。

`scim_group`: `_id`（UUID）、`company`、`display_name`、`display_name_lc`、`external_id`、`members`（ユーザー ID）、
`created`、`last_modified`、`version`。インデックスは `(company, display_name_lc)` のユニーク。

時刻は他のコレクションと同じく、リポジトリが `clock.NowFunc` で作る。`identity` を持たないユーザー
（固定ユーザー、simple、system、API キーだけのユーザー）は常に有効で、SSO と SCIM の影響を受けない。

## 5. グループと役割

- `group_companies` が空なら、既定ではグループで権限を変えない。`group_roles` が空なら、IdP は役割を作成時にだけ（`default_role`）決め、その後は変えない。
- 共有 `group_companies` がある場合は、各グループの `{company, role}` を役割と company 所属の正本にする。`group_roles` は使わない。
- `group_roles`（SAML はプロバイダーごと、SCIM は全体）は `{"clearml-admins": "admin", "ml-engineers": "superuser"}` の形で、
  キーはグループ名（大文字小文字を無視）。値は `admin`、`superuser`、`user`、`annotator`、`guest` のいずれか。
  `system` と `root` は指定できない。
- 役割の決定: ユーザーの所属グループ（SCIM の `scim_group` と、直近の SAML ログインの `saml_groups` の和集合）に対応する役割のうち、
  `admin` > `superuser` > `user` > `annotator` > `guest` の順で最も強いものを採る。対応するグループが 1 つも無ければ `default_role`。
- 対応表が空でない場合に限り、役割を再計算して auth の `user.role` に書く。SSO と SCIM のどちらも対応表を持たない
  ユーザー（`identity` の無いユーザー）には触れない。
- 役割が変わったら `not_before` を更新して既存のトークンを失効させ、次のリクエストで新しい役割のトークンを取り直させる
  （Web は 401 でログインページへ戻る）。
- 手動の `auth.edit_user` による役割変更は、対応表を使うユーザーでは次の再計算で上書きされる。この場合は IdP が正であることを運用で周知する。

## 6. 画面（Web）

- ログインページ（`web/src/pages/LoginPage.tsx`）: `sso_providers` があれば、既存のフォームの下に区切りとプロバイダーごとの
  ボタン（「Sign in with <display_name>」）を表示する。`exclusive` なら、フォームを隠してボタンだけにする。
  ボタンは `url` へ `window.location` で遷移する（`next` は現在の `from`）。
- `/sso/callback`（新規ルート）: cookie を根拠に `auth.login` を呼び、トークンを保存して `next` へ移動する。失敗したら
  ログインページにエラーを出す。
- `/login?sso_error=<code>`: ログインページが分類コードを短い文に置き換えて表示する。
- ログアウト: SSO のセッションでは `localStorage` にプロバイダー ID を残し、サインアウト時にそのプロバイダーの
  `/sso/saml/{id}/logout` へ POST する（フォーム送信）（`slo_enabled` なら IdP のログアウトを経由する）。
- 本家 UI の見た目に合わせる方針は維持し、既存のボタン、色、余白のクラスだけを使う。

## 7. 検証

- Go: SAML は、テスト用の IdP（テストコード内で署名した Response）で、署名不正、Assertion の差し替え（署名ラッピング）、
  期限切れ、Audience 違い、`InResponseTo` 違い、リプレイ、複数 Assertion、`allow_idp_initiated` の可否、`transient` の NameID を単体テストする。
  SCIM は Okta と Entra が送る形のリクエスト（作成、`userName eq` の検索、`active` の PATCH、グループの `members` の add / remove、削除）を
  HTTP ハンドラー越しに試す。
- 結合: Keycloak を自分の compose（project 名 `ssoscim`、ポート 39000〜39099）で立てて IdP にし、Playwright で SAML ログイン、
  JIT 作成、ログアウト、署名不正とリプレイの拒否を確認する。SCIM は同じスタックの apiserver に対して HTTP で確認し、
  無効化したユーザーの API キーと既存トークンが拒否されることを確認する。
- 回帰: SSO と SCIM が無効の既定で、既存の E2E と `test/compat` が変わらず通る。

## 8. 実 IdP で確認できていない点

Okta と Entra ID の実テナントは使えない。両社の公式ドキュメントにある要求の形を元にテストを書いたため、
実テナントでの接続（Entra のプロビジョニング「テスト接続」、Okta の SCIM アプリの検証、SAML アプリの属性名）は未確認である。
