# fileserver のテナント分離

認証を有効にした fileserver は、保存先を company 単位に分ける。

- 保存パス: `<root>/<company id>/<クライアントが指定したパス>`。company はトークンから決まり、URL には現れない。
- SDK / UI が使う URL(`https://host/files/<path>`)は変わらない。
- 他 company のパスは存在しないものとして 404 になる。`company/..` などの親参照は拒否する。
- async-delete(role `system` のトークン)だけが `<company>/<path>` の形で `delete_many` を呼べる。company 単体の削除と `..` を含むパスは拒否する。
- async-delete は `url_to_delete` の company を使って `<company>/<path>` を組み立てる。URL が自社の領域から出る場合は即 failed にする。
- 認証を無効にした fileserver(`auth.enabled: false`)は従来どおり単一の root を使う。

## 既存データの移行

認証を有効にした既存環境は、デプロイ前に root 直下のデータを company ディレクトリへ移す。移行しないと既存ファイルは 404 になる。

1. fileserver と async-delete を停止する(`replicas: 0`)。
2. 保存先ボリュームのバックアップを取る。
3. 所有 company を決める。単一 company の環境は、その company id(未変更なら apiserver の `default_company`)。複数 company の環境は、`tasks` / `models` の artifact URI から company ごとに対象パスを抽出する。
4. root 直下のエントリを `<root>/<company id>/` へ `mv` する。コピーではなく `mv` なので追加容量は要らない。

   ```sh
   cd /opt/clearml/data/fileserver
   mkdir -p <company id>
   for e in $(ls -A | grep -v '^<company id>$'); do mv "$e" <company id>/; done
   ```

5. fileserver と async-delete を新しい image で起動する。
6. UI から既存 task の artifact をダウンロードできることを確認する。

ロールバックは image を戻し、`<company id>/` 配下を root 直下へ `mv` で戻す。

## 残る制約

- 同じ company 内ではユーザー間・プロジェクト間の分離はしない。
- company id はトークンの claim を使う。トークンは署名され、apiserver が失効を確認する(キャッシュは最大 300 秒)。
- role `system` のトークンを持つ主体は全 company の削除ができる。このトークンは async-delete 専用とし、配布しない。
