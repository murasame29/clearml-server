# awsmock

AWS の認証の流れをローカルのモックで確かめるテスト用ツール。手順、構成、結果、実 AWS との差は [docs/aws/local-verification.md](../../docs/aws/local-verification.md) にある。

- `compose.yaml`: moto、検証プロキシ、mongod、Valkey、(`--profile e2e`)Go と Python の ClearML。プロジェクト名 `awsiam`、ホストのポート 41000〜41099。
- `run.sh`: 結合テスト(`-tags awsmock`)をスタックのネットワークで実行する。
- `opensearch.sh`: profile `opensearch`(Go と OpenSearch、`es-sigv4` の署名検証)の結合テスト、差分検証、Web E2E。
- `sigv4proxy`、`docdbproxy`、`valkeyproxy`、`mockkit`: プロキシの実装。`cmd/` に起動用の main がある。サーバーのバイナリには含まれない。
