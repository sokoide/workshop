# 小さなデータベース 4/4：同じ SQL を 2 通りの方法で実行する

> **⏱️ 所要時間**: 約 30 分（読む・準備 10 分、実験 20 分）
> **🎯 レベル**: Intermediate
> **💻 環境**: macOS または Linux、Go 1.22 以上
>
> **💡 用語**: 述語は「どの行か」を判定する条件、射影は「どの列を返すか」の指定、実行計画は「どのように行を探すか」の手順です。

## 目的

アリスが送ったのは、どの送金で、いくらだったでしょうか。同じ SQL で 2 回調べ、間に二次索引を追加します。**返る行数**と**実際に調べる行数**を、別々に予想してください。

```mermaid
flowchart LR
  Q[SQL 文] --> P[構文と列名を検査]
  P --> C[読み方を選ぶ]
  C --> S[送金を全件走査して絞り込む]
  C --> I[送金元の索引から該当行を読む]
  S --> R[id と amount を返す]
  I --> R
```

## 前提条件

- [ ] Go 1.22 以上、sh 系シェル、[テーブルと制約の実習](tiny_relational_ja.md)の完了が必要です。追加パッケージ、サーバー、コンテナ、クラウド費用は不要です。
- [ ] 第 3 回のターミナル、バイナリー、DB を引き継ぎます。作業ディレクトリはリポジトリのルートから見て `software/assets/tiny_kv` です。再開時は `LAB` に前回の一時ディレクトリを設定し、作業ディレクトリへ戻ります。DB の作り直しやデータの再投入はしません。
- [ ] 各コマンドは 1 つずつ順に実行します。毎回、別プロセスが同じ DB を開き、ログを再生してから処理し、閉じます。同じディレクトリを複数プロセスで同時に開かないでください。

## 手順

### STEP 1: 全件走査で読む行数を予想する

第 3 回の送金が 5 件あり、索引がまだないことを確認します。送金元が 1 の行だけに絞り、2 列だけ返します。SQL をシェル変数に保存して、2 回目もまったく同じ問い合わせを使います。

```bash
DB="$LAB/db"
"$LAB/kv" history "$DB"
# Expected output: 送金 ID・送金元・送金先・金額（ヘッダーなし）
# 1 1 2 30
# 2 2 1 10
# 3 3 4 5
# 4 2 1 5
# 5 3 4 5
q='SELECT id, amount FROM transfers WHERE from_id = 1;'
"$LAB/kv" sql "$DB" "EXPLAIN $q"
# Expected output: plan: TableScan(transfers)
"$LAB/kv" sql "$DB" "$q"
# Expected output:
# plan: TableScan(transfers)
# id amount
# 1 30
# rows_read=5 index_entries_read=0
```

### ✅ チェックポイント

- [ ] 返ったのは 1 行ですが、調べた送金は 5 行です。走査では各行の送金元を検査しています。返す列を減らすだけでは、探す行は減りません。
- [ ] `EXPLAIN` は SELECT を実行せず、計画だけを選びました。通常の SELECT の末尾に出るのは見積もりではなく、実行中に数えた読み取りです。どちらのコマンドも DB を開く際には、メモリ上の B+ 木を再構築します。

### STEP 2: 二次索引を作り、同じ SQL を再実行する

索引は `(from_id, transfer_id)` 順なので、アリスの送金が連続して並びます。そこから送金 ID を取り出し、本体の行で金額を調べます。既存の履歴が全部登録される**前に**索引を使い始めると、検索結果が欠けます。そこで既存行の索引項目と、索引の完成を知らせるフラグを同じトランザクションに入れます。

```bash
"$LAB/kv" sql "$DB" 'CREATE INDEX transfers_from ON transfers(from_id);'
# Expected output: CREATE INDEX
"$LAB/kv" sql "$DB" "EXPLAIN $q"
# Expected output: plan: IndexScan(transfers.from_id)
"$LAB/kv" sql "$DB" "$q"
# Expected output:
# plan: IndexScan(transfers.from_id)
# id amount
# 1 30
# rows_read=1 index_entries_read=1
```

### ✅ チェックポイント

- [ ] 索引を作る前に記録した送金でも結果は同じです。読んだのは本体 1 行と索引 1 項目。本体は 0 行ではありません。索引には金額がないからです。
- [ ] これで 5 倍速くなったと言えますか？　いいえ。比較したのは論理的な送金行数と索引項目数です。KV の呼び出し回数、木の節数、ディスクページ数、WAL 再生量、経過時間は測っていません。計画の選択もコスト推定ではなく固定ルールです。

### STEP 3: 送金を追加し、索引が追従することを確かめる

第 3 回と同じ送金コマンドを使います。索引がある場合は、同じトランザクション内で索引項目も追加します。次のプロセスは索引を手作業で作り直さなくても、新しい送金を検索できるはずです。

```bash
"$LAB/kv" transfer "$DB" 6 1 2 3
# Expected output: none
"$LAB/kv" sql "$DB" "$q"
# Expected output:
# plan: IndexScan(transfers.from_id)
# id amount
# 1 30
# 6 3
# rows_read=2 index_entries_read=2
go test -run '^(TestSQLPlansAndProjection|TestTransferIndex)$' -v
# Expected output: both tests PASS
```

### ✅ チェックポイント

- [ ] 後から索引に取り込んだ送金 1 と、送金時に索引に追加した送金 6 が両方見えます。もし索引の更新が別のコミットなら、その間の停止で送金が記録されたのに検索で見えなくなる可能性があります。
- [ ] 同じ CLI で `SELECT amount FROM transfers WHERE id = 6;` も試してください。予想する計画は送金元索引ではなく主キー検索、金額は 3 です。
- [ ] 実習で ID 順になったのはこの読み方の結果です。一般の SQL は、`ORDER BY` のない問い合わせに対して、その順番を保証しません。

**自分で条件を変える**：送金実績がない口座 7 ならどうなるでしょうか。行を返さない問い合わせでも、全件走査したのか、索引に該当がなかったのかは別です。第 3 章で作った口座と履歴は変更しません。

```bash
"$LAB/kv" sql "$DB" 'SELECT id FROM transfers WHERE from_id = 7;'
# Expected output:
# plan: IndexScan(transfers.from_id)
# id
# rows_read=0 index_entries_read=0
go test -run '^TestWorkshopCLI$' -v
# Expected output: --- PASS: TestWorkshopCLI
```

この 0 は「該当する行・索引項目を訪れなかった」の意味です。索引の有無を確認したり、B+ 木で範囲の先頭を探したりする処理は行っています。

## 学んだこと

- SQL で指定する結果は同じでも、読み方は変えられます。[sql.go](assets/tiny_kv/sql.go) が 1 文を解析し、対応する構文を検査して、[リレーショナル層](assets/tiny_kv/relational.go)に処理を渡します。
- 表は `accounts(id,balance)` と `transfers(id,from_id,to_id,amount)` の 2 つです。`SELECT *` または列を指定した射影が使え、条件は `id` または `transfers.from_id` の等価比較を 1 個指定できます。`INSERT INTO accounts (id,balance) VALUES (...,...)` は口座作成と同じ制約を使います。送金は履歴への直接挿入ではなく、必ず送金操作を使います。
- 任意の `CREATE TABLE`、`JOIN`、`ORDER BY`、SQL の `UPDATE` や `BEGIN/COMMIT` は未実装です。次の発展課題は、送金と送金元口座の結合です。Go で口座全件走査版と主キー検索版を作り、同じ結果に要する読み取りを比べられます。

## トラブルシューティング

| 症状                                               | 原因と対処                                                                                                                                                                             |
| -------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 最初から索引走査になる、または送金 ID 6 が既にある | その DB は途中まで実行済みです。`history` と `EXPLAIN` で現在地を確認して再開します。最初から試すなら**新しい**一時ディレクトリで第 1〜3 回を実行します。                              |
| 大きな履歴で索引作成に失敗する                     | WAL の 1 フレームは最大 256 組です。既存の送金 255 件と完成フラグ 1 個までを一括登録できます。新しい実験ではもっと早く索引を作ってください。作成後の送金で索引を増やすことはできます。 |
| SQL がエラーになる                                 | 1 回につき引用符で囲んだ SQL を 1 文だけ渡します。索引名・表名・列名は上記のものを使います。非対応の構文は黙って無視せずエラーになります。                                             |

## クリーンアップ

**全 4 回**の実習を終えたら、第 1 回で作った実習専用の一時ディレクトリだけを削除します。続けて試すなら残してください。停止するサーバーはありません。

```bash
test -n "${LAB:-}" && test -f "$LAB/kv" && rm -r "$LAB"
# Expected output: none
```

## 参考文献

- [PostgreSQL：EXPLAIN の読み方](https://www.postgresql.org/docs/current/using-explain.html)
- [SQLite：問い合わせ計画で索引を使う仕組み](https://www.sqlite.org/queryplanner.html)
