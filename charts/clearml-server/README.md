# clearml-server Helm chart

Go 版 ClearML サーバーの apiserver(8008)、fileserver(8081)、webserver(8080)、async-delete を Kubernetes にデプロイする。
MongoDB(DocumentDB)、Redis(Valkey)、Elasticsearch(OpenSearch)はこの chart に含めないので、別途用意して環境変数で接続先を渡す。

## インストール

```bash
helm install clearml oci://ghcr.io/murasame29/charts/clearml-server \
  --version 0.1.0 --namespace clearml --create-namespace -f values.yaml
```

イメージは `ghcr.io/murasame29/clearml-server-<component>`(`apiserver`、`fileserver`、`async-delete`、`web`)を使う。
タグの既定値は chart の `appVersion`。

## 主な values

| キー | 既定値 | 内容 |
|---|---|---|
| `global.imageRegistry` | `ghcr.io/murasame29` | 全コンポーネントのイメージのレジストリ |
| `global.env` | `{}` | apiserver と async-delete に共通で渡す環境変数。値が map なら `valueFrom` として扱う |
| `global.envFrom` | `[]` | apiserver と async-delete に共通の `envFrom`(既存 Secret の認証情報など) |
| `serviceAccount.create` / `name` / `annotations` | `true` / `""` / `{}` | IRSA は `annotations` に `eks.amazonaws.com/role-arn` を書く |
| `<component>.image.repository` / `tag` | `clearml-server-<component>` / `""` | `tag` が空なら `appVersion` |
| `<component>.replicas` | `1`(async-delete は `0`) | async-delete は 0 のとき Deployment を作らない |
| `<component>.resources` / `nodeSelector` / `tolerations` / `affinity` | 空 | Pod の配置とリソース |
| `<component>.podLabels` / `podAnnotations` | 空 | Pod に付けるラベルと注釈 |
| `<component>.podSecurityContext` / `securityContext` | UID/GID 65532、`runAsNonRoot`、`readOnlyRootFilesystem`、`drop: [ALL]` | |
| `<component>.extraEnv` / `envFrom` | 空 | コンポーネント個別の環境変数 |
| `<component>.extraVolumes` / `extraVolumeMounts` | 空 | CA バンドルなどの追加マウント |
| `<component>.service.type` / `port` / `annotations` | `ClusterIP` / 8008・8081・8080 | async-delete は Service なし |
| `fileserver.persistence.existingClaim` | `""` | 既存 PVC を `/mnt/fileserver` にマウントする。最優先 |
| `fileserver.persistence.enabled` / `size` / `storageClass` / `accessModes` | `false` / `10Gi` / `""` / `[ReadWriteOnce]` | `existingClaim` が空で `enabled` なら PVC を作る。どちらも無ければ emptyDir(Pod と一緒に消える) |
| `asyncDelete.fileserverHost` | `""` | 空なら chart の fileserver Service |
| `launcher.enabled` | `false` | Kueue 連携の launcher を有効にする。詳細は [docs/kueue.md](../../docs/kueue.md) |
| `launcher.namespaces` / `defaultQueue` / `kueueApiVersion` | リリースの namespace / `""` / `v1beta2` | LocalQueue を読む namespace、default queue、LocalQueue の API バージョン |
| `launcher.jobTemplate.image` / `credentialsSecret` / `resources` | 空 | 生成される `default.yaml` の agent イメージ、認証情報の Secret、resources |
| `launcher.jobTemplates` | `{}` | `<LocalQueue 名>.yaml` や `default.yaml` を完全な Job マニフェストで渡す |

`<component>` は `apiserver`、`fileserver`、`webserver`、`asyncDelete`。
ルートファイルシステムを読み取り専用にするため、全 Pod の `/tmp` に emptyDir をマウントする。
Go 実装のログは標準出力だけに出るので、`/var/log/clearml` のマウントは要らない。
書き込みが要るのは fileserver の `/mnt/fileserver` と nginx の `/tmp` だけ。

webserver の nginx は `CLEARML_WEB_API_UPSTREAM` と `CLEARML_WEB_FILES_UPSTREAM` を chart の Service 名で受け取り、`/api/` と `/files/` を転送する。
Web UI の認証情報(`USER_KEY`、`USER_SECRET`、`COMPANY_ID`)は `webserver.envFrom` で既存 Secret から渡す。

## AWS(IRSA、DocumentDB、ElastiCache、OpenSearch)

環境変数の意味と値の例は [docs/aws/README.md](../../docs/aws/README.md) を参照する。chart では次のように `global.env` へまとめて書く。

```yaml
serviceAccount:
  annotations:
    eks.amazonaws.com/role-arn: arn:aws:iam::123456789012:role/clearml
global:
  env:
    CLEARML_MONGODB_DOCUMENTDB_COMPAT: "true"
    CLEARML_MONGODB_BACKEND_URI: "mongodb://...:27017/backend?tls=true&tlsCAFile=/etc/ssl/docdb/global-bundle.pem&authSource=%24external&authMechanism=MONGODB-AWS"
    CLEARML_MONGODB_AUTH_URI: "mongodb://...:27017/auth?tls=true&tlsCAFile=/etc/ssl/docdb/global-bundle.pem&authSource=%24external&authMechanism=MONGODB-AWS"
    CLEARML_REDIS_SERVICE_HOST: master.clearml-cache.xxxx.apne1.cache.amazonaws.com
    CLEARML_REDIS_IAM_AUTH: "true"
    CLEARML_ELASTIC_SERVICE_HOST: search-clearml-xxxx.ap-northeast-1.es.amazonaws.com
fileserver:
  persistence:
    existingClaim: clearml-files
```

DocumentDB の CA バンドルは `apiserver.extraVolumes` / `extraVolumeMounts`(async-delete も同様)でマウントする。
完全な例は [ci/test-values.yaml](ci/test-values.yaml)。
