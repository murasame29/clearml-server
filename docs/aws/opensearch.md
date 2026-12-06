# Running on Amazon OpenSearch Service

The Go server can use an Amazon OpenSearch Service **domain** (OpenSearch 2.x or 3.x) instead of Elasticsearch 8. Requests can be signed with SigV4 using the AWS default credential chain, which includes IRSA and EKS Pod Identity. Elasticsearch 8 keeps working unchanged. OpenSearch Serverless is not supported.

Local verification (what was run, and what it cannot show) is in [local-verification.md](local-verification.md).

## Configuration

| Environment variable | HOCON path | Default | Meaning |
| --- | --- | --- | --- |
| `CLEARML_ELASTIC_EVENTS_URL`, `CLEARML_ELASTIC_WORKERS_URL` | `hosts.elastic.{events,workers}.url` | built from host and port | Domain endpoint, for example `https://vpc-clearml-abc.ap-northeast-1.es.amazonaws.com` |
| `CLEARML_ELASTIC_AUTH_MODE` | `hosts.elastic.auth.mode` | `none` | `none`, `basic` or `sigv4` |
| `CLEARML_ELASTIC_USERNAME`, `CLEARML_ELASTIC_PASSWORD` | `hosts.elastic.auth.username`, `.password` | empty | Used by `basic` (fine-grained access control with an internal user) |
| `CLEARML_ELASTIC_AWS_REGION` | `hosts.elastic.auth.region` | SDK region, then the endpoint host name | Signing region |
| `CLEARML_ELASTIC_AWS_SERVICE` | `hosts.elastic.auth.service` | `es` | Signing service name |

With `sigv4`, credentials come from `config.LoadDefaultConfig` of aws-sdk-go-v2. On EKS with IRSA the pod needs `AWS_ROLE_ARN` and `AWS_WEB_IDENTITY_TOKEN_FILE` (injected by the service account annotation) and a region (`AWS_REGION` or the setting above). The credential cache refreshes before expiry, so no restart is needed.

The IAM role needs `es:ESHttpGet`, `es:ESHttpPost`, `es:ESHttpPut`, `es:ESHttpHead` and `es:ESHttpDelete` on `arn:aws:es:<region>:<account>:domain/<name>/*`. If fine-grained access control is on, the role also has to be mapped to a backend role that may manage index templates and the `events-*`, `queue_metrics_*`, `worker_stats_*` and `serving_stats_*` indices. Neither the IAM evaluation nor the domain access policy was exercised locally.

## Client decision

The server uses `*elasticsearch.Client` (go-elasticsearch v8.19.7) in about 2,600 lines under `internal/infrastructure/elastic` and in task deletion. The v8 client refuses any 2xx response without `X-Elastic-Product: Elasticsearch` (`genuineCheckHeader`), and OpenSearch does not send it.

| Option | Cost | Risk |
| --- | --- | --- |
| Move to opensearch-go | Rewrite every `esapi` call, request option and response decoder | Large change in code that compat tests cover only through the HTTP API; a second client would be needed to keep Elasticsearch 8 |
| Custom thin HTTP client | New code for scroll, bulk, delete-by-query, retries and connection handling | Re-implements what the existing client does |
| **Keep go-elasticsearch and replace its `http.RoundTripper`** | One file (`internal/infrastructure/database/elastic.go`) | The product check is satisfied by adding the header to successful responses, so the client no longer detects a non-Elasticsearch server. That check has no use here |

The third option was chosen. Both engines are driven by the same code, so the Elasticsearch 8 behaviour cannot drift. The round tripper also signs the template-bootstrap requests (`internal/infrastructure/elastic/bootstrap`), which previously used `http.DefaultClient`. The signer buffers the body to hash it; the largest request is a bulk of events, which the server already builds in memory.

## API compatibility

APIs used by the Go implementation, taken from the code, and where each was checked.

| Feature | Used for | OpenSearch domain | Checked |
| --- | --- | --- | --- |
| Composable index templates and component templates (`_index_template`, `_component_template`, `composed_of`, `priority`) | `apiserver/elastic/index_templates` | Supported by OpenSearch (see [index templates](https://docs.opensearch.org/latest/api-reference/index-apis/create-index-template/) and [component templates](https://docs.opensearch.org/latest/api-reference/index-apis/component-template/)) | All templates install on OpenSearch 2.19.8 and 3.10.1 |
| `_search` with `terms`, `date_histogram`, `avg`/`min`/`max`, `cardinality`, `top_hits`, `composite`, `exists`, `range`, `missing`, `_source` filtering, `sort` | event and metric queries | Supported | compat sweep and scenarios, Web E2E on both versions |
| `search_after` pagination | event listing | Supported | same |
| Scroll (`scroll` parameter and `_search/scroll`) | plot and debug-image reads | Supported on domains ([scroll API](https://docs.opensearch.org/latest/api-reference/search-apis/scroll/)); the AWS operation table for 2.17 and earlier lists `_search/scroll` | Web E2E (graphs) |
| `_bulk` with `refresh` | event ingest, worker stats, queue metrics | Supported | pre-population imports about 9,600 events; compat |
| `_delete_by_query` with `conflicts=proceed` | task deletion and reset | Supported on domains ([delete by query](https://docs.opensearch.org/3.10/api-reference/document-apis/delete-by-query/)); listed in the AWS table for 2.17 and earlier | compat deletion scenarios |
| `_count`, index `HEAD` | existence checks | Supported | compat |
| Mapping types `keyword`, `float`, `integer`, `long`, `date`, `boolean`, `text`, `binary` | templates | Supported | templates install and ingest works |

The AWS page "Supported operations in Amazon OpenSearch Service" describes 2.19 by pointing to the OpenSearch REST reference, so for 2.19 and later the open-source reference is the authority. Amazon-specific limits that matter here: the `_cluster/settings` API accepts only the flat settings form, and `index.blocks.write` is removed from managed domains. The server uses neither.

## OpenSearch Serverless

Not supported, by decision. The [Serverless operations table](https://docs.aws.amazon.com/opensearch-service/latest/developerguide/serverless-genref.html) has no `_search/scroll` and no `_delete_by_query`, and both are used. Serverless signs with the service name `aoss`. The configuration above allows `service=aoss`, but the missing operations would fail at run time. Supporting it would mean replacing scroll with `search_after` or point-in-time and delete-by-query with search plus bulk delete.

## Not verified

- No real Amazon OpenSearch Service domain, real STS, or real EKS was used. SigV4 and IRSA were checked against moto behind the signature-verifying proxy of `test/awsmock`, so that proxy's strictness is the limit of what was shown.
- IAM policy evaluation, fine-grained access control, VPC and security groups, and the domain's own behaviour (for example blue/green changes that drop connections) are not covered.
- Amazon-specific `es` versus `aoss` handling was checked only by unit tests, not against a real endpoint.
- EKS Pod Identity uses the same SDK chain (container credentials endpoint) but was not run; only the web identity (IRSA) path was run.
