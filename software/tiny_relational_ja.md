# 小さなデータベース 3/4：KV の上にテーブルと制約を作る

> **⏱️ 所要時間**: 約 40 分（読む・準備 15 分、実験 25 分）
> **🎯 レベル**: Intermediate
> **💻 環境**: macOS または Linux、Go 1.22 以上
>
> **💡 用語**: 主キーは行を一意に特定します。外部キーは参照先の行が存在することを要求します。

## 目的

前章で記録した送金を、残高の差分ではなく `transfers` の 1 行として読みます。SQL はまだ使わず、**行の型と制約を実装し、残高・履歴が同時に確定する理由**を追います。同じ B+ 木、WAL、DB ディレクトリを使い続けます。

```mermaid
flowchart TD
  A["accounts: id, balance"] --> K["整数キー / 値"]
  T["transfers: id, from_id, to_id, amount"] --> K
  T -->|from_id / to_id| A
  K --> W["同じ B+ 木と WAL"]
```

## 前提条件

- [ ] [第 2 章](tiny_transactions_ja.md)の送金 ID 1 を確定済み。同じターミナルで `software/assets/tiny_kv` にいること。
- [ ] `$LAB/kv` と `$LAB/db` を残したこと。別のターミナルなら控えた絶対パスで `LAB` を設定し直します。

## 手順

### STEP 1: 既存のキーと履歴を行として読む

`AccountRow` と `TransferRow` は [relational.go](assets/tiny_kv/relational.go) の Go 型です。口座 1 は従来どおり **キー 1 → 残高**。送金行は `id` が主キーで、上位ビットで区別する 3 本のキーに `from_id`、`to_id`、`amount` を保存します。`id=1` の `from_id` のキーは `(1 << 60) | 1`。型のある表と、その下にある KV の物理的な置き方は別です。

```bash
"$LAB/kv" balance "$LAB/db" 1
# Expected output: 1 70
"$LAB/kv" history "$LAB/db"
# Expected output: 1 1 2 30   (id from_id to_id amount)
"$LAB/kv" scan "$LAB/db" 1152921504606846977 1152921504606846977
# Expected output: 1152921504606846977 1
```

最後の `scan` は `(1 << 60) | 1` を 10 進数で指定しています。値の 1 は送金元の口座 ID で、残高でも送金額でもありません。

### ✅ チェックポイント

- [ ] 作り直しやコピーなしで、前章と同じ情報が見えます。口座 ID と送金 ID は別の表の主キーなので、両方に 1 があっても衝突しません。

### STEP 2: 制約違反を試して履歴が増えないことを確かめる

CLI の `account`、`transfer` は型付きの Go API を呼びます。口座と送金の ID は 1〜1,073,741,823、金額は整数です。重複主キー、存在しない宛先、残高不足、同じ口座への送金、非正の送金額、残高の桁あふれを拒否します。

```bash
"$LAB/kv" account "$LAB/db" 1 999
# Expected output: duplicate account ID 1 (nonzero exit)
"$LAB/kv" transfer "$LAB/db" 2 1 999 10
# Expected output: account 999 does not exist (nonzero exit)
"$LAB/kv" transfer "$LAB/db" 2 1 2 999
# Expected output: insufficient funds (nonzero exit)
"$LAB/kv" balance "$LAB/db" 1
# Expected output: 1 70
"$LAB/kv" history "$LAB/db"
# Expected output: 1 1 2 30
```

### ✅ チェックポイント

- [ ] 宛先確認がロックの外にあってはならない理由は？　この教材にない削除を将来追加すると、確認から書き込みまでの間に宛先を消せてしまいます。外部キー確認と書き込みを同じ取引に置きます。
- [ ] 生の `put` は制約を迂回します。任意の KV ファイルを変換する仕組みではなく、第 1 章で決めたキーの配置を引き継いでいます。

### STEP 3: 有効な履歴を足し、復旧境界をテストする

```bash
"$LAB/kv" transfer "$LAB/db" 2 2 1 10
"$LAB/kv" transfer "$LAB/db" 3 3 4 5
"$LAB/kv" transfer "$LAB/db" 4 2 1 5
"$LAB/kv" transfer "$LAB/db" 5 3 4 5
"$LAB/kv" history "$LAB/db"
# Expected output:
# 1 1 2 30
# 2 2 1 10
# 3 3 4 5
# 4 2 1 5
# 5 3 4 5
go test -race -run '^(TestRelationalConstraints|TestTransferAtomicRecovery)$' -v
# Expected output: both tests PASS
```

### ✅ チェックポイント

- [ ] 1 件の送金に残高 2 件と履歴 3 キーがあり、次章で索引を作ると索引 1 キーも増えます。それでも書き込みは WAL 1 フレームです。
- [ ] 復旧テストでは、索引付き送金の 112 バイトのフレームを 0〜112 バイトまで残す全 113 通りを試します。完全なフレームの場合だけ、両残高・履歴・索引が揃って変わります。

## 学んだこと

- SQL がなくても、行・主キー・参照制約を設計できます。
- テーブルは論理的な見方です。実装例では、2 表とも同じ整数 KV に載っています。
- **次へ**：[第 4 章：SQL と実行計画](tiny_rdb_ja.md)。この 5 件の履歴から、口座 1 が送金元の行だけを検索します。

## トラブルシューティング

| 症状                    | 原因と対処                                                           |
| ----------------------- | -------------------------------------------------------------------- |
| `duplicate transfer ID` | 同じコマンドを実行済みです。`history` でどこまで進んだか確認します。 |
| `history` が空          | 第 2 章の送金を実行した DB か、`$LAB` のパスを確認します。           |

## クリーンアップ

第 4 章に進む場合は、同じ `$LAB/db` を残します。ここで終了する場合だけ削除します。

```bash
test -n "${LAB:-}" && test -f "$LAB/kv" && rm -r "$LAB"
# Expected output: none
```

## 参考文献

- [PostgreSQL：主キー・外部キーなどの制約](https://www.postgresql.org/docs/current/ddl-constraints.html)
- [SQLite：外部キー制約](https://sqlite.org/foreignkeys.html)
