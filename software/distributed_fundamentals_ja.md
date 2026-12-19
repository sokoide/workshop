# 返事が消えたら？ 再送・論理時計・Raft を実験する

> **⏱️ 所要時間**: 約 50 分（読む・準備する 10 分、実験 40 分）
> **🎯 レベル**: Intermediate
> **💻 環境**: Linux または macOS、Go 1.22.0 以上
>
> **💡 用語集**: [冪等性と再試行](../infra/glossary_ja.md#software)

## ゴール

在庫 10 個の店で 2 個を予約したのに、返事が来ません。残数は何個でしょうか？　サーバー 1 台からレプリカ 3 台へ広げながら、次の 3 つの問いを区別します。時計があっても二重予約は防げず、どのレプリカの結果を確定してよいかも決まりません。

```mermaid
flowchart LR
    A["1 台：同じ予約を 2 回処理したか？"] --> B["2 プロセス：事象 X は Y に影響し得たか？"]
    B --> C["3 台：どの履歴なら成功と返せるか？"]
```

## 前提条件

- Go 1.22.0 以上。リポジトリのルートでターミナルを開いてください。ネットワーク、コンテナ、クラウド契約、利用料は不要です。
- Go のスライスとマップが読めれば始められます。分散システムの実習経験は不要です。
- 同じターミナルを使います。実験はメモリ内で完結し、毎回同じ結果を出して終了します。中断時に保存するファイルはありません。再開時はモジュールのディレクトリに戻り、好きな STEP を繰り返せます。

## 手順

### STEP 1: 在庫が減った直後に返事を捨てる

まず、クライアントがタイムアウトする原因を **2 通り**考えてください。[retry.go](assets/distributed_fundamentals/retry.go) では更新後に返事だけを破棄します。その後、新しいサーバーオブジェクトに、同じキーで同じ個数を要求します。永続ストアの原子的な確定をメモリ上の 1 回の代入でモデル化しており、実際の DB、ディスク書き込み、プロセスクラッシュの実験ではありません。呼び出しは逐次実行で、この代入は goroutine 間の排他制御でもありません。実ファイルの同期とプロセス終了は [KV のトランザクション実習](tiny_transactions_ja.md) で比較できます。

```bash
cd software/assets/distributed_fundamentals
go run . retry
# 期待される結果:
# dedup=false first=timeout stock_at_timeout=8 retry_result=6 final_stock=6
# dedup=true first=timeout stock_at_timeout=8 retry_result=8 final_stock=8
go run . retry before
# 期待される結果: 両方の行で stock_at_timeout=10、final_stock=8。
go test -run 'TestRetryFaultBoundaries|TestReplayReturnsOriginalReceipt' -v
# 期待される結果: 両方のテストが PASS。
```

重複判定なしでは 2 回とも在庫を減らします。ありの場合は、キー、要求した個数、最初の結果を在庫更新と一緒に記録します。間に別の客が予約しても、再送には最初と同じ結果を返します。同じキーで個数だけを変えた要求は、再送ではなくエラーです。

### ✅ チェックポイント

- [ ] もし障害を確定の直前に移したら、**最初の**残数はいくつ？　答えは 10 個で、受付記録も残りません。クライアントが見るのは同じタイムアウトです。

### STEP 2: メッセージを遅らせて時計を比べる

[clocks.go](assets/distributed_fundamentals/clocks.go) では、A が送信し、B はそれが届く前にローカルな処理を 2 回進めます。シミュレーターの関数呼び出し順は固定ですが、当事者は時計を共有しておらず、この受信までに他の通信はありません。A の送信は B の 2 回目の処理の原因になり得ますか？

```bash
go run . clocks
# 期待される結果:
# A.send L=1 V=[1 0]; B.local L=2 V=[0 2]; B.receive L=3 V=[1 3]
# send vs local: concurrent; send vs receive: before
```

次は同じ送信と 2 回のローカル処理のまま、B が処理を始める**前**にメッセージを届けます。`send vs local` が変わるか予想してください。

```bash
go run . clocks early
# Expected output:
# A.send L=1 V=[1 0]; B.receive L=2 V=[1 1]; B.local L=4 V=[1 3]
# send vs local: before; send vs receive: before
```

Lamport 時計の送信側の値は**両方のケースで**小さくなりますが、「送信 → 受信 → ローカル処理」という経路があるのは 2 回目だけです。

Lamport 時計は事象ごとに 1 を足し、受信時には手元と受信値の大きい方に 1 を足します。ベクトル時計は**成分ごと**に最大値を取り、受信者の成分だけを 1 増やします。この固定メンバーで [1,0] と [0,2] は大小比較できず、並行です。[1,0] と [1,3] なら減る成分がなく増える成分があるので前者が先行します。どちらの数値も秒数や通信遅延ではありません。

### ✅ チェックポイント

- [ ] 最初の遅延ありの実験に戻ります。B が新たな送信事象として返事を送り、A が受け取ったら？　B の送信時は L=4、V=[1,4]、A の受信時は L=5、V=[2,4] です。では最初の 1 < 2 が因果関係を示さないのはなぜ？　B にはまだ A のメッセージが届いていないからです。

### STEP 3: リーダーを隔離し、未確定の末尾を置き換える

今度は 3 台で、予約操作を表す文字列をログのどこまで確定できるかを調べます。在庫を減らす処理は実行しません。`acknowledged=true` は、このモデルで提案が確定したという意味です。[raft.go](assets/distributed_fundamentals/raft.go) の開始時に、位置 1 の base はすでに確定済みです。次の要求の前に A を隔離します。A 自身はまだリーダーだと思っていますが、B と C は通信できます。どちら側の新規要求なら成功と返せるか予想してください。

```bash
go run . raft
# 期待される結果:
# healthy: leader=A term=1 commit=1
# split A | BC: A.local=minority A.commit=1 acknowledged=false
# split A | BC: leader=B term=2 B.commit=2 acknowledged=true
# heal: A term=2 leader=false commit=2 log=base,majority
# heal: B term=2 leader=true commit=2 log=base,majority
# heal: C term=2 leader=false commit=2 log=base,majority
go test ./...
# 期待される結果: ok  workshop/distributed_fundamentals
```

3 票中 2 票で B が任期 2 のリーダーになります。複製数を数えて確定位置を進めるには、**現任期のエントリー**が過半数に複製されていなければなりません。B の位置 2 の新規エントリーはこの条件を満たします。再接続すると A は任期 2 を知ってリーダーを降り、位置 2 の任期が一致しないため最初の追記要求を拒否します。B は一致する位置 1 に戻って送り直し、A の未確定エントリーを置き換えて確定位置を伝えます。すでに確定した部分は失われません。以前の任期のエントリーも、現任期のエントリーより前にあればその確定に伴って確定します。

**モデルの範囲:** 固定の 3 台、明示的に起こす選挙タイムアウト、接続中の相手との同期的な通信だけです。クラッシュ、スナップショット、ディスク、クライアント API、メンバー変更は扱いません。未複製の末尾はまとめて送り、パイプライン化しません。STEP 1 の受付記録は別の実験です。Raft 自体にはクライアントの再送を二重実行させない効果はありません。テスト通過は合意プロトコルの安全性や進行性の証明ではありません。

### ✅ チェックポイント

- [ ] 「手元のログに書けた」と「予約成功」が違うのはどの行？ `A.local=minority` でも `A.commit=1` のままです。[lab_test.go](assets/distributed_fundamentals/lab_test.go) では確定済みの先頭部分、古いログを持つ候補への投票拒否、現任期の確定条件を検証します。

## 学んだこと

- タイムアウトだけでは処理の成否は分かりません。受付記録が保持される間は、在庫更新と同時に記録することで安全に再送できます。
- 因果関係に矛盾しない時刻順と、因果関係そのものは別です。関係する事象をすべて記録すれば、ベクトル時計で並行と先行を区別できます。
- 成功を返せるログの範囲は単純な長さではなく、過半数による合意で決まります。
- 次は [Redis を使った冪等性の実習](idempotency_ja.md) と比較してください。

## トラブルシューティング

| 症状                                          | 原因 → 対処                                                                                                            |
| --------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| cannot find main module と表示される          | 作業ディレクトリが異なります。リポジトリのルートから STEP 1 の cd を実行してください。                                 |
| タイムアウトなのに残数 8 が返ったように見える | stock_at_timeout はシミュレーターから見える値です。クライアントには返っていません。                                    |
| A と B が同時にリーダーに見える               | 分断中なので両者の任期が違います。新規要求の過半数を確保できるのは B だけです。heal の行で再接続後も確認してください。 |

## クリーンアップ

サービスの起動やリポジトリ内のファイル作成はありません。次のコマンドでリポジトリのルートに戻ります。

```bash
cd ../../..
# 期待される結果: 出力なし。
```

## 参考資料

- [AWS Builders' Library: Making retries safe with idempotent APIs](https://aws.amazon.com/builders-library/making-retries-safe-with-idempotent-APIs/)
- [Lamport: Time, Clocks and the Ordering of Events in a Distributed System](https://www.microsoft.com/en-us/research/publication/time-clocks-ordering-events-distributed-system/)
- [Ongaro and Ousterhout: In Search of an Understandable Consensus Algorithm、図 2 と第 5 節](https://raft.github.io/raft.pdf)
