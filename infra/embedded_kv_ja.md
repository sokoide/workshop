# 組み込み KV 実習：Pebble の LSM-tree と bbolt の Copy-on-Write B+ tree

> **⏱️ 所要時間**: 約 45 分（準備 5 分、実習 40 分）
> **🎯 レベル**: 中級
> **💻 環境**: macOS または Linux、Go 1.23 以上
>
> **💡 用語集**: [LSM-tree](glossary_ja.md#lsm-tree)、[Copy-on-Write B+ tree](glossary_ja.md#cow-bplus-tree)、[増幅](glossary_ja.md#storage-amplification)

## ゴール

CI のビルドキャッシュを想像してください。キーはビルド ID、値はビルド結果のメタデータです。上書きや期限切れで半分を消した後、**検索結果が同じなのに、なぜファイルの大きさも読み書き時間も違う**のでしょうか。Pebble と bbolt に同じ操作を流し、書き込み・検索・整理を分けて測ります。

```mermaid
flowchart LR
    D["同じキー・値・操作列"] --> L["Pebble: WAL + MemTable"]
    L -->|flush| S["ソート済み SSTable"]
    S -->|compaction| M["新しい SSTable"]
    D --> B["bbolt: B+ tree の変更ページを書き直す"]
    B -->|commit| P["新しいルートを公開"]
    P --> F["旧ページは不要になってから再利用"]
```

## 前提条件

- リポジトリのルートから開始し、同じ POSIX シェルで進めます。Go 1.23 以上とローカルの作業領域が必要です。最初の依存取得にはネットワークを使います。DB サーバーやコンテナは不要です。
- [Go の実装](assets/embedded_kv/)は Pebble v1.1.5 と bbolt v1.4.3 を使います。データはすべて実習用に生成します。
- B+ 木や WAL の最小実装を先に読みたい人は、[小さな永続 KV](../software/tiny_kv_ja.md)へ。本編は実在するエンジンの違いを観察する実習なので、前提にはしません。

## 手順

### STEP 1: 8 件のうち 4 件を消す

まず小さなキャッシュで試します。3 件ずつまとめて書くと、8 件の投入に何回のコミットが必要でしょうか。

```sh
cd infra/assets/embedded_kv
go test ./...
go run . -summary -keys 8 -rounds 1 -batch 3
```

両エンジンで次の列を見ます。`-summary` でも検索と検証は実行します。`ops` は処理件数、`commits` は実習が成功を確認した書き込みバッチ数です。整理処理内部のトランザクションや OS の同期回数は数えません。

```text
phase            ops commits live_bytes
load               8       3       2152
overwrite-1        8       3       2152
delete-half        4       2       1076
compact            0       0       1076
verify-reopen      4       0       1076
```

1. `load` は 3 + 3 + 2 件の 3 回。キー `item/00000000` は 13 バイト、値は 256 バイトなので、論理サイズは `8 × (13 + 256) = 2152` バイトです。
2. `overwrite-1` では同じキーに同じ長さの新しい値を書きます。`delete-half` は奇数 ID を削除します。
3. `compact` で整理し、`verify-reopen` で DB を開き直します。残った ID 0、2、4、6 と最新の値を順に検証します。違えばエラーで止まります。

[main.go](assets/embedded_kv/main.go) の `writeBatches` は順番を表す配列 `order` を分割し、最後の 2 件もそのまま渡します。

```go
for chunk := range slices.Chunk(order, c.batch) {
    for i, index := range chunk {
        batch[i] = data[index]
    }
    if err := db.write(batch[:len(chunk)]); err != nil {
        return err
    }
    commits++
}
```

[engines.go](assets/embedded_kv/engines.go) では値が `nil` なら削除です。Pebble は `Set` / `Delete` をまとめて `batch.Commit(pebble.Sync)`、bbolt は `db.Update` 内で `Put` / `Delete` を行い、関数が成功するとコミットします。

### ✅ チェックポイント

- [ ] `-keys 8` を `-keys 9` に変えて再実行します。偶数 ID が 5 件残るので、最後の `live_bytes` は 1345。`disk_bytes` は同じ割合で減りましたか？

### STEP 2: 更新前から開いていた読み取りには A と B のどちらが見えるか

今度は bbolt で、A を書いた直後に読み取りを開始します。読み取りを開いたまま、別のトランザクションで同じキーに B を書きます。

```sh
go run ./cmd/pagepin
# Output: old reader sees A; new reader sees B after the same overwrite
```

[pagepin](assets/embedded_kv/cmd/pagepin/main.go) の `db.Begin(false)` は読み取り専用トランザクションを返します。これが開始時点の木を参照するスナップショットです。

- `snapshot held` では古いルートから A、新しいルートから B が読めます。bbolt は変更した葉と必要な祖先を別のページに書き、メタページで新しいルートを公開します。これが **Copy-on-Write** です。
- `snapshot.Rollback()` で読み取りを終了します。B の書き込みは確定済みです。次の小さな書き込み後に、再利用待ちの `pending_pages` と再利用可能な `free_pages` を見比べます。

### ✅ チェックポイント

- [ ] Mac での実測例では待機中が 21 → 2、空きが 0 → 19 になりました。件数は環境依存です。再マッピング待ちを避けるため、この実験では 16 MiB のマップを先に確保しています。ファイル長の比較は次で行います。

### STEP 3: 12,000 件で削除前後のファイルを比べる

```sh
lab=$(mktemp -d)
go run . -out "$lab/db"
du -sk "$lab/db"/*
# Output: bbolt-compacted.db, bbolt.db, pebble
```

`-summary` を外すと検索と flush も表示されます。既定はシード 42、初回は昇順、上書きはランダム順で 3 周、128 件ずつ同期コミットします。値は非圧縮です。次は macOS arm64、Go 1.27.5 での一例（MiB）。

| 地点                               | 論理サイズ | Pebble のファイル長（L0 ファイル数） |                       bbolt のファイル長 |
| ---------------------------------- | ---------: | -----------------------------------: | ---------------------------------------: |
| 初回投入後（Pebble は flush 後）   |       3.08 |                            4.61（2） |                                     8.00 |
| 3 回の上書き後（同上）             |       3.08 |                           22.81（8） |                                    16.00 |
| 半分削除後（同上）                 |       1.54 |                           22.90（9） |                                    16.00 |
| 整理後に開き直した `verify-reopen` |       1.54 |                            1.57（0） | 新ファイル 2.00、元ファイルも 16.00 残る |

- **Pebble** はログ（WAL）とメモリ上の表（MemTable）に更新を記録します。`flush-*` は表をソート済みファイル（SSTable）に書き出します。削除マーカーが旧版を隠すので、削除しても表が増えることがあります。`compact` は表を整理し、スナップショットに必要な版を残します。自動整理は既定で停止しています。
- **bbolt** は元の `bbolt.db` の空きを再利用できます。ここでの `compact` は有効なキーを別の `bbolt-compacted.db` にコピーします。以降の `disk_bytes` は新ファイルだけです。例では元の 16 MiB と合わせて 18 MiB が残ります。
- `disk_bytes` はファイル長の合計、`du -sk` は割り当て済み容量（KiB）です。Pebble の内訳は `wal_bytes`、`sst_bytes`、その他の `aux_bytes`。不要ファイルの削除や WAL 再利用で値は変わります。`l0_files` は先頭レベルの表の数です。

### ✅ チェックポイント

- [ ] Pebble の `flush-delete` と `verify-reopen` を比較します。この例では `sst_bytes` が 12.64 → 1.57 MiB。どちらも有効なキーは 6000 件です。
- [ ] `disk_bytes / live_bytes` はその時点の空間増幅の目安です。書き込み増幅には累積書き込み量、読み取り増幅には調べたページ数などが必要です。今回の時間とファイル長だけでは求まりません。

### STEP 4: 同じミスでも探す場所が違う

直前の出力で `ms`（検証を含むフェーズ全体のミリ秒）と `ops` を見ます。各読み取りフェーズで 1 つのスナップショットを使います。

| 行                         | 何を試すか                                      |
| -------------------------- | ----------------------------------------------- |
| `point-hit` / `point-miss` | 既存キーと、範囲外の未登録キーを各 12000 回検索 |
| `short-range`              | 256 か所から各最大 16 行。`ops` は開始位置の数  |
| `probe-hit-before/after`   | 整理の前後で残った 6000 件を同じ順に検索        |
| `probe-miss-before/after`  | 整理の前後で削除した 6000 件を同じ順に検索      |

範囲検索では Pebble が複数の表をマージする場合があります。bbolt は木の中で開始位置を探し、カーソルを進めます。どちらも書き込み直後の同じプロセスで測ります。

この例の Pebble では削除済みキーの検索が 168.5 → 36.9 ms。整理前は複数の表が候補になり、Bloom filter で一部を除外できます。キャッシュの影響もあるので、差のすべてを整理の効果とは断定できません。`verify-reopen` は開き直しと全件照合を含みます。

次はバッチサイズだけを変えます。1 件ずつの同期には時間がかかります。

```sh
go run . -summary -keys 1500 -rounds 1 -batch 128
go run . -summary -keys 1500 -rounds 1 -batch 1
# Output: load commits = 12, then 1500
```

### ✅ チェックポイント

- [ ] バッチを大きくすると確定の単位も変わります。`load` の時間だけでなく、通常表示の `flush-*` と `compact` も見てください。
- [ ] 追加実験は STEP 3 の既定条件を基準に、`go run . -order random` で初回投入順だけ、または `go run . -auto-compact` で Pebble の自動整理設定を変えます。各条件を数回試し、中央値とばらつきを比べてください。

## 学んだこと

同じ検索結果でも、古い版の残り方と空き領域の再利用方法は異なります。次は [mmap 実習](mmap_ja.md) でファイルのどのバイトを参照しているか追います。

## トラブルシューティング

| 症状                           | 確認すること                                                                                                          |
| ------------------------------ | --------------------------------------------------------------------------------------------------------------------- |
| 依存の取得に失敗する           | Go のバージョン、プロキシ設定、ネットワークを確認。初回のみ依存を取得する                                             |
| `-out` の指定が拒否される      | データを上書きしないため、存在しない新しいパスを指定するか、指定を省略する                                            |
| 上書きの試行で待ち時間が長い   | まず既定値に戻す。同期コミットを 1 件ずつ行うと待ち時間が増え、自動 compaction を止めてラウンドを増やすと表が蓄積する |
| ファイル長が削除後にも減らない | 最新キーが消えたかを先に確認する。Pebble は整理前の表が残り得る。bbolt は元ファイルをそのまま再利用する               |

## 片付け

STEP 3 の一時ディレクトリだけを削除します。`-out` を省略した実行は自動で片付きます。

```sh
rm -r "${lab:?}/db"
rmdir "$lab"
```

## 参考文献

- [Pebble 公式リポジトリ](https://github.com/cockroachdb/pebble)
- [Cockroach Labs：Pebble のストレージ層](https://www.cockroachlabs.com/docs/stable/architecture/storage-layer)
- [bbolt 公式：トランザクション、読み取り、ページ](https://github.com/etcd-io/bbolt)
- [The Log-Structured Merge-Tree（原論文）](https://www.cs.umb.edu/~poneil/lsmtree.pdf)
