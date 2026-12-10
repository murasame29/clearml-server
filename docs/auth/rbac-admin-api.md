# RBAC の管理 API と設定（実装メモ）

設計は `docs/auth/rbac.md`。ここには担当 A の実装で決まった設定項目と、API の要求と応答の形を書く。

## 設定

| 環境変数 | 既定 | 内容 |
| --- | --- | --- |
| `CLEARML__apiserver__rbac__enabled` | `false` | 有効にすると `access_rules.*` と `user_groups.get_all` を登録し、`project_access` と `project` の `(company, path)` のインデックスを作る |
| `CLEARML__apiserver__rbac__cache_sec` | `5` | 付与とグループ所属のプロセス内キャッシュの秒数。0 でキャッシュなし |
| `CLEARML__apiserver__rbac__max_denied_projects` | `5000` | ユーザーごとの Denied がこの数を超えたら警告を 1 回出す（動作は変えない） |

## エンドポイント（最低バージョン 2.1）

レベルは `view`、`edit`、`manage`。付与の追加、変更、取り消しは、対象プロジェクトの `manage` を持つユーザーか admin（system、root を含む）だけができる。
どの付与にも覆われていないプロジェクトは、admin だけが最初の付与を作れる（一般ユーザーが全員に使えるプロジェクトを自分のグループ専用にして、他を締め出すのを防ぐため）。

| エンドポイント | 要求 | 応答 |
| --- | --- | --- |
| `access_rules.create` | `{project, groups: [name], level}` | `{ids: [...]}`。同じ `(project, group)` は上書き。グループ名は大文字小文字を区別しない |
| `access_rules.get_all` | `{project?: id または [id], group?, level?}` | `{rules: [{id, project, group, level, created, created_by, last_modified}], projects: [{id, name}], total}`。呼び出し元が `manage` を持つプロジェクトの付与だけ（admin は全部） |
| `access_rules.update` | `{id, level}` | `{updated: 1, rule}` |
| `access_rules.delete` | `{ids: [...]}` | `{deleted: n}` |
| `access_rules.get_my_access` | `{projects: [id]}` | `{access: {<id>: "none"\|"view"\|"edit"\|"manage"}}`。付与に覆われないプロジェクトは `manage` |
| `user_groups.get_all` | `{}` | `{groups: [{name, source, sources, members?}]}`。`source` は `scim`、`config`、`grant` の優先順で最初の 1 つ。`members` は SCIM のグループだけ。admin か `manage` を持つユーザーだけが呼べる（それ以外は 403） |

エラー: 必須項目と値の誤りは `validation error`（400/12）、存在しないプロジェクトは `invalid project id`（400/401）、権限不足は `forbidden (modification not allowed)`（403/21）。
付与の変更は stdout の構造化ログに `event=access_rules.<create|update|delete>`、`actor`、`company`、`project`、`group`、`before`、`after` で残る。

## 判定の API（C が使う）

`internal/application/access` の `Policy`（`Level`、`DeniedProjects`、`ListableDenied`）。無効のときは `access.Disabled`（常に `Manage`、絞り込みなし）。
`container.Dependencies.Access.Policy` が常に有効な実装を持つ（nil にならない）。書き込む側は `Engine.Invalidate(company)` を呼ぶと、このプロセスのキャッシュが即座に破棄される
（プロジェクトの作成、移動、削除のあとに C が呼ぶ）。

## グループの変更との連動

`identity.Service.Access`（`identity.AccessSync`）が設定されていると、SCIM のグループの作成、更新、削除でそのメンバーのキャッシュを破棄し、
グループ名の変更で `project_access.group` を同じ処理の中で書き換える（同じ `(project, 新しい名前)` が既にあれば高いほうのレベルを残す）。
