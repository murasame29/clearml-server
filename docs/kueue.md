# Kueue による queue と実行

ClearML の queue / worker / agent 常駐は廃止した。
リモート実行(`Task.execute_remotely()`、`Task.enqueue()`、PipelineController のリモート step、Web UI の Enqueue)は、
[Kueue](https://kueue.sigs.k8s.io/) が受け入れ制御する Kubernetes Job として動く。

## 全体像

```mermaid
flowchart LR
  SDK[ClearML SDK / Web UI] -->|tasks.enqueue| API[apiserver]
  API -->|launch_request を upsert| Mongo[(MongoDB)]
  L[launcher] -->|claim: findOneAndUpdate| Mongo
  L -->|suspend=true の Job を作成| K8s[Kubernetes API]
  K8s --> Kueue[Kueue]
  Kueue -->|admit すると unsuspend| Pod[Pod: clearml-agent execute --id TASK]
  Pod -->|tasks.started / completed / failed| API
  L -->|LocalQueue を kueue_queue に同期| Mongo
  L -->|Job の失敗を task に反映| Mongo
```

- **apiserver は Kubernetes に触れない。** enqueue / dequeue / stop は Mongo の `launch_request` を書くだけ。
- **launcher(`cmd/launcher`)だけが Kubernetes API を使う。** 専用 ServiceAccount と namespace 限定の Role で動く。
- Pod の中では `clearml-agent execute --id <task_id>` をワンショットで実行する。常駐 agent、Redis の worker 状態、ES の queue/worker 統計は使わない。

## LocalQueue と ClearML queue の対応

- ClearML の queue は Kueue の **LocalQueue** そのもの。launcher が設定した namespace の LocalQueue を一定間隔で一覧し、Mongo の `kueue_queue` コレクションへ同期する。
- queue ID は `sha256("<namespace>/<name>")` の先頭 16 バイトを 32 桁の hex にしたもの。同じ LocalQueue からは常に同じ ID になる。
- queue 名は、launcher が 1 namespace だけを扱うとき LocalQueue 名、複数のときは `namespace/name`。
- default queue は `CLEARML_LAUNCHER_DEFAULT_QUEUE`(chart では `launcher.defaultQueue`)で指定し、`system_tags` に `default` が付く。
- queue の作成・編集・削除・並べ替えは API では行わない。Kubernetes で LocalQueue / ClusterQueue を管理する。
- 既存の `queue` コレクションは読み書きしない。データは drop しない。

## 残した API と SDK での使われ方

| API | 使うもの |
|---|---|
| `queues.get_all`(`name` は正規表現、`id`、`page`、`only_fields`) | `Task.enqueue(queue_name=...)` / `execute_remotely(queue_name=...)` が名前から ID を引く(`get_queue_id`)。Web UI の queue 選択 |
| `queues.get_by_id` | 同上の `get_queue_id`、queue 名の表示 |
| `queues.get_default` | queue を指定しない enqueue、Web UI |
| `queues.get_all_ex` | Web UI の queue 選択 |
| `queues.get_num_entries` | `Task.get_num_enqueued_tasks()`。Job を待っている task と実行中の task の合計 |
| `tasks.enqueue` / `tasks.enqueue_many` | `Task.enqueue`、`execute_remotely`、PipelineController、Web UI の Enqueue |
| `tasks.dequeue` / `tasks.dequeue_many` | `Task.dequeue`、Web UI の Dequeue |
| `tasks.stop` / `tasks.stop_many` | Web UI の Abort、SDK の停止。キュー待ちと実行中のどちらも Job を削除して `stopped` にする |
| `tasks.reset` | dequeue 部分は launch request の取り消し |

`tasks.archive` / `tasks.delete` も、キュー待ちや実行中の task の launch request を取り消す。

削除した API: `workers.*`、`queues.create` / `update` / `delete` / `add_task` / `remove_task` / `move_task_*` / `clear_queue` / `get_next_task` / `peek_task` / `get_queue_metrics` / `*_metadata`。
ES の `queue_metrics` / `worker_stats` テンプレートと、Web の Workers & Queues 画面も削除した。

`tasks.enqueue` の挙動の違い:

- 存在しない queue 名を指定しても queue は作られない。`invalid queue id`(400/701)を返す。
- `verify_watched_queue` は queue が存在すれば `queue_watched: true` を返す。worker が見ているかではなく、Kueue が受け入れるかどうかは enqueue の時点では分からない。
- 同じ queue にもう enqueue 済みの task は `task already queued`(400/706)。別の queue への再 enqueue は前の Job を置き換える。

## 状態遷移と launcher の動き

task の `execution.queue` と status(`queued` → `in_progress` → `completed` / `failed` / `stopped`)は従来どおり。

1. **enqueue**: apiserver が task を `queued` にし、`launch_request`(`_id` = task ID)を upsert する。`seq` を 1 増やし、`desired=run`、`state=pending` にする。
2. **launch**: launcher が `findOneAndUpdate` で request を **lease**(既定 30 秒)付きで取る。複数 replica でも同じ request は 1 つの replica しか処理しない。
   `suspend: true`、`kueue.x-k8s.io/queue-name` 付きの Job `clearml-<task_id>-<seq>` を作る。名前が決定的なので、リトライしても二重に作られない(`AlreadyExists` は成功扱い)。
   作成後に `state=launched`。以前の `seq` の Job は削除する。
3. **admit**: Kueue が quota に空きがあれば Job を unsuspend する。quota を超える Job は suspend のまま待つ。task は `queued` のまま。
4. **実行**: Pod 内の `clearml-agent execute` が `tasks.started` / `completed` / `failed` を自分で報告する。launcher はこれらを上書きしない。
5. **dequeue / stop**: apiserver が `desired=cancel` にする。launcher が task の Job を `propagationPolicy: Background` で削除し、`state=done`。apiserver は task を直ちに `stopped`(dequeue なら元の status)にする。
6. **失敗の反映**: launcher は一定間隔で `launched` の request と Job を突き合わせる。
   - Job が Failed: task が `queued` / `in_progress` なら `failed` にし、Job の reason と message を `status_message` に残す。
   - Job が Succeeded なのに task が終了を報告していない: `failed`。
   - Job が消えて猶予(30 秒)を過ぎた: `failed`。
   - Job を作れない(LocalQueue がない、template がない、など)が 5 回続く: `failed`。
   task がすでに `completed` / `stopped` などなら何もしない(状態を戻さない)。

launcher は SIGTERM を受けると、新しい request の取得を止め、処理中の 1 ステップを終えてから終了する。

## 権限

launcher の Role は、設定した namespace ごとに次だけを許可する。

| apiGroup | resources | verbs |
|---|---|---|
| `batch` | `jobs` | get, list, watch, create, delete |
| `""` | `pods` | get, list, watch |
| `kueue.x-k8s.io` | `localqueues` | get, list |

ClusterRole は使わない。apiserver の ServiceAccount には Kubernetes の権限を与えない。

## Job template

queue ごとの Job template は ConfigMap(chart の `launcher.jobTemplates`)に置く。
`<LocalQueue 名>.yaml` があればそれを、なければ `default.yaml` を、Job 作成のたびに読む。形式は `batch/v1` の Job マニフェスト。

launcher が template に足すもの:

- 名前、namespace、ラベル(`kueue.x-k8s.io/queue-name`、`clearml.io/task-id`、`clearml.io/company-id`、`clearml.io/enqueue-seq`、`app.kubernetes.io/managed-by`)、annotation(`clearml.io/task-id`)
- `spec.suspend: true`。`backoffLimit` が未指定なら 0(失敗した task を Kubernetes に再実行させない)
- 先頭 container の `command`(未指定なら `clearml-agent`)と `args: [execute, --id, <task_id>]`
- 環境変数 `CLEARML_TASK_ID`、`CLEARML_API_HOST`、`CLEARML_WEB_HOST`、`CLEARML_FILES_HOST`(template にある同名の値は上書きしない)

**認証情報は template 側で Secret 参照にする。** launcher は Secret の値を読まず、Job spec にも書かない。
chart の既定 template は `launcher.jobTemplate.credentialsSecret` の Secret(`CLEARML_API_ACCESS_KEY`、`CLEARML_API_SECRET_KEY`)を `envFrom` で渡す。

**task の `container.image` は使わない。** `clearml-agent execute` は動いている Pod の中でそのまま task を実行し、Docker を起動しない。
イメージ、resources、nodeSelector は queue(ClusterQueue の quota と対)ごとの管理者の方針であり、task から任意のイメージを選べると quota の分け方が崩れる。
GPU など別のイメージが必要なら、LocalQueue ごとに template を分ける。

## インストールの前提

1. Kueue をインストールする([公式の手順](https://kueue.sigs.k8s.io/docs/installation/))。LocalQueue の API バージョンは Kueue のリリースによって違う(0.21 は `v1beta2`)。違う場合は `launcher.kueueApiVersion` を変える。
2. ResourceFlavor、ClusterQueue、LocalQueue を作る。LocalQueue は launcher が見る namespace に置く。
3. `clearml-agent` が入ったイメージと、agent 用ユーザーの認証情報の Secret を用意する。
4. chart で `launcher.enabled=true` にする(例は `charts/clearml-server/ci/launcher-values.yaml`)。

## 制限

- Kueue が Job を evict(preemption)して suspend に戻した場合、task は `in_progress` のまま Job の再 admit を待つ。
- `queues.get_num_entries` は待機中と実行中の合計で、Kueue の pending workload 数ではない。
- launcher の同期は一定間隔の list で、watch ではない。Job の失敗が task に反映されるまで最大で同期間隔(既定 5 秒)かかる。
- 失敗の理由は Job の condition だけ。Pod の ImagePullBackOff などは、Job が Failed になるまで task に出ない。
- 動作確認は kind と Kueue 0.21 で行った。他の組み合わせは未確認。
