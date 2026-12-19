# 冪等性（Idempotency）パターン：安全な再試行を実現する設計

> **⏱️ 所要時間**: 約 45 分
> **🎯 レベル**: Intermediate
> **💻 環境**: Linux（Podman）、Go 1.23+

この実習では、分散システムにおいてネットワーク障害やタイムアウトが発生した際に安全に再試行を行うための「冪等性（Idempotency）」パターンを学びます。

> **💡 用語集**: この実習で登場する[冪等性](../infra/glossary_ja.md#software)や[再試行](../infra/glossary_ja.md#software)、[デッドレターキュー](../infra/glossary_ja.md#software)などの専門用語は [用語集](../infra/glossary_ja.md) を参照してください。

## まず、返事だけが消える場面を考える

残高 100 から 30 を引く要求を送ります。サーバーは成功しましたが、返事が届きません。同じ要求をもう一度処理すると残高は 40 になり、返事を再送するだけなら 70 のままです。クライアントがタイムアウトしたという事実だけでは、どちらを選ぶべきか分かりません。

この実習では、**同じ処理の再試行には同じキーを使い、別の処理には別のキーを使う**と覚えてください。重複判定と残高更新が独立していると、その間で停止したときにずれます。成功後に返事だけが消える場合と、処理そのものが失敗する場合を分けて追ってみましょう。 [再送・論理時計・Raft 実習](distributed_fundamentals_ja.md) では、Redis を使わずに返事の欠落を再現し、処理と重複記録をまとめる理由を確かめられます。

## 実装コード

この実習の実行可能な最小サンプルは [`software/assets/idempotency/`](assets/idempotency/) にあります。Redis に残高と冪等性キーを保存する CLI です。

```bash
ls software/assets/idempotency
# domain/  usecase/  infra/  main.go
```

## ゴール

Redis を使う課金 CLI で、新規の引き落としと以前の結果の再送を区別します。そのうえで、この例が二重引き落としを防げない障害箇所を特定します。残高と結果は、同一トランザクションではなく 2 回の Redis 書き込みで保存します。

```mermaid
sequenceDiagram
    participant Client
    participant API
    participant DB

    Note over Client,DB: ❌ 非冪等な操作
    Client->>API: POST /charge (retry)
    API->>DB: INSERT charge
    Client->>API: POST /charge (retry!)
    API->>DB: INSERT charge (重複!)
    Note over DB: 二重課金発生!

    Note over Client,DB: ✅ 冪等な操作
    Client->>API: POST /charge (idempotency-key: abc123)
    API->>DB: Check key → INSERT charge
    Client->>API: POST /charge (idempotency-key: abc123)
    API->>DB: Check key → Found (skip)
    Note over DB: 前回と同じ結果を返す
```

**この実習で理解すること:**

1. **冪等性の定義**: 同じ操作を繰り返したとき、意図された状態への効果が 1 回だけ実行した場合と等しい性質。
2. **Idempotency Key**: クライアント生成の一意識別子を活用したパターン。
3. **冪等性の設計**: HTTP メソッドと冪等性の関係。

---

## 冪等性の課題

分散システムでは、ネットワーク障害やタイムアウトが日常的に発生します。

### ❌ 課題

- **二重処理**: クライアントが応答を受け取る前に再試行すると、同じ処理が 2 回実行される。
- **不整合**: 残高更新、在庫減少、課金処理などで重複が発生するとデータが破損する。
- **曖昧な状態**: リクエストが処理されたかどうかが不明確になる。

### ✅ 冪等性の解決策

- **安全な再試行**: 結果が保存されていれば再度引き落とさずに応答できる。
- **正確性**: 返事の欠落だけでなくクラッシュにも備えるには、業務更新と結果の記録を同時に確定させる。
- **明確性**: リクエストの状態を追跡可能。

---

## HTTP メソッドと冪等性

HTTP の冪等性は、リクエストが意図するサーバー側の効果に関する性質です。再試行でステータスコードが変わることや、アクセスログが追加されることはあります。以下の課金例は CLI で動かし、図の HTTP 応答は API 化した場合の例です。 [RFC 9110 §9.2.2](https://www.rfc-editor.org/rfc/rfc9110.html#section-9.2.2)

| メソッド | 冪等性  | 説明                                                                                |
| :------- | :------ | :---------------------------------------------------------------------------------- |
| GET      | ✅ あり | リソースの表現を読み取る                                                            |
| HEAD     | ✅ あり | GET に対応するヘッダーを読み取る                                                    |
| PUT      | ✅ あり | リソースの完全置換（同じデータなら同じ結果）                                        |
| DELETE   | ✅ あり | リソースの削除（初回は 204、再試行は 404 になり得る。対象はどちらの場合も削除済み） |
| POST     | ❌ なし | リソースの作成（同じデータでも毎回新しいリソースが作成される）                      |
| PATCH    | ⚠️ 依存 | 変更内容による（絶対値なら冪等、相対値なら非冪等）                                  |

**重要**: POST はデフォルトで非冪等です。特別な重複検出機構がなければ、同じリクエストを 2 回送ると 2 つの異なるリソースが作成される可能性があります。冪等性が必要な場合は、サーバー側で重複検出（例：Idempotency Key）を実装するか、冪等性を保証する設計にしてください。

---

## アーキテクチャ

実習の CLI は残高を Redis の `balance:<user>`、完了結果を `idemp:<key>` に保存します。CLI 出力の `DB (Freshly Processed)` は、残高更新を実行した経路を示すラベルです。

### Idempotency Key パターン

```mermaid
flowchart TD
    A[Request] --> B{Has key?}
    B -- No --> C[Update balance]
    C --> R[Return result]
    B -- Yes --> D{Stored result?}
    D -- Yes --> E[Validate original request and return result]
    D -- No --> F{Acquire lock?}
    F -- No --> G[Return in-progress error]
    F -- Yes --> H{Recheck result}
    H -- Found --> E
    H -- Missing --> I[Update balance]
    I --> J[Save request and result]
    J --> R
```

---

## サンプルのディレクトリ構造

```text
software/assets/idempotency/
├── domain/                  # エンティティとポート
│   └── repository.go        # リポジトリと冪等性ストアのインターフェース
├── usecase/                 # ビジネスロジック
│   └── charge_usecase.go    # 課金処理ユースケース
├── infra/                   # インフラストラクチャ
│   └── idempotency_store.go # Redis の冪等性ストア実装
└── main.go                  # 依存注入
```

---

## 準備

### 1. 実習専用の Redis を起動する

リポジトリのルートから、Go 1.23 以上、`uuidgen`、コンテナランタイム **1 種類**を使います。ローカルのポート 6379 が空いている状態で新しいコンテナを起動してください。CLI の接続先は `localhost:6379` 固定です。起動に失敗した場合は、別の Redis に書き込まないよう先に進まないでください。最後まで同じシェルを使い、Docker の場合は `runtime=docker` に変えます。

```bash
runtime=podman
"$runtime" run -d --name idempotency-redis -p 127.0.0.1:6379:6379 docker.io/library/redis:alpine
"$runtime" exec idempotency-redis redis-cli PING
# Expected output: PONG
```

### 2. Go モジュールに移動する

```bash
cd software/assets/idempotency
go test ./...
# Expected output: the module tests pass.
```

### ✅ チェックポイント

- [ ] Redis が起動していることを確認した

---

## 実習ステップ

### STEP 1: 非冪等な API の問題確認

まず、冪等性のない実装で問題を再現します。

```bash
# 課金処理を実行（残高: 1000円、支払い: 100円）
go run main.go -user user1 -amount 100
# Result: &{Status:success Balance:900 Source:DB (Freshly Processed)}

# タイムアウトを想定して再試行
go run main.go -user user1 -amount 100
# Result: &{Status:success Balance:800 Source:DB (Freshly Processed)}
```

**問題**: 同じ取引が 2 回処理され、残高が 2 回減少しました。

### ✅ チェックポイント

- [ ] 非冪等な実装で二重処理が発生することを確認した

### STEP 2: Idempotency Key の実装

クライアント生成の一意キーを使用して冪等性を実現します。

```bash
# 同じシェルでキーを一度だけ生成する
key=$(uuidgen)

# Idempotency Key を指定して課金
go run main.go -user user2 -amount 100 -idempotency-key "$key"
# Result: &{Status:success Balance:900 Source:DB (Freshly Processed)}

# 同じキーで再試行
go run main.go -user user2 -amount 100 -idempotency-key "$key"
# Result: &{Status:success Balance:900 Source:Cache (Idempotent)}

go run main.go -user user2 -amount 50 -idempotency-key "$key"
# Expected output: idempotency key conflicts ... (nonzero exit)
"$runtime" exec idempotency-redis redis-cli GET balance:user2
# Expected output: 900
```

### ✅ チェックポイント

- [ ] 同じ Idempotency Key で再試行しても、処理が重複しないことを確認した
- [ ] 同じキーで金額だけを変えると、エラーになり残高が変わらないことを確認した

### STEP 3: 冪等性ストアを確認

サンプルでは Redis に処理結果を 24 時間保存します。キーの接頭辞は `idemp:` です。

STEP 2 と同じシェルで、保存された要求・応答と残り秒数を確認します。

```bash
"$runtime" exec idempotency-redis redis-cli GET "idemp:$key"
"$runtime" exec idempotency-redis redis-cli TTL "idemp:$key"
```

`GET` は `request` と `response` を含む JSON を返します。実行直後の `TTL` は 0 より大きく 86400 以下です。`-1` は有効期限なし、`-2` はキーが存在しないことを示します。保存と読み取りの実装は [Redis アダプター](assets/idempotency/infra/idempotency_store.go) で確認できます。

### ✅ チェックポイント

- [ ] Redis に処理結果が保存されていることを確認した
- [ ] TTL で結果キーの残り秒数を確認した

### STEP 4: 冪等性付き課金処理を読む

サンプルの `ChargeUsecase.Execute` は、結果の取得、Redis の `SETNX` によるロック、残高更新、結果保存の順に実行します。

[ユースケース](assets/idempotency/usecase/charge_usecase.go)と[Redis ロックアダプター](assets/idempotency/infra/idempotency_store.go)を読みます。実行可能なサンプルはユーザーと正の金額を検証し、結果確認、所有者トークンによるロック取得、結果の再確認、残高更新、リクエストと結果の保存を行います。同じキーを異なる要求で使うとエラーになります。Redis やデコードのエラー時も処理を停止します。

保存結果に元のリクエストを含める形式に変更しています。旧版の保存結果は成功応答として扱わず拒否するため、新しい演習には新しいキーを使ってください。

残高更新直後に結果保存が失敗した場合、次の実行では保存済み結果が見つからず、再度課金する可能性があります。このエラーが出たら、再試行の前に残高と処理記録を照合します。実運用では、残高更新と結果レコードの確定を同一トランザクションに含め、同一口座の並行更新も制御します。

### ✅ チェックポイント

- [ ] `Execute` で 2 回の書き込みを確認した。`UpdateBalance` の成功後、`SaveResult` の成功前に停止したら再試行で二重課金になり得ます。ロックでは最初の書き込みを取り消せません。

---

## 高度なパターン

### 1. 処理中のリクエストの扱い

同じ Idempotency Key で同時に複数のリクエストが来た場合：

```mermaid
sequenceDiagram
    participant C1 as Client 1
    participant C2 as Client 2
    participant API
    participant Store
    participant DB

    C1->>API: POST (key: abc)
    API->>Store: Check key
    Store-->>API: Not found

    Note over API: Lock key: abc (processing)

    C2->>API: POST (key: abc)
    API->>Store: Check key
    Store-->>API: Lock exists
    API-->>C2: 409 Conflict (try again later)

    API->>DB: Process charge
    DB-->>API: Success
    API->>Store: Save result
    Store-->>API: Saved
    API-->>C1: 200 OK
```

ロック取得に使う Redis の `SetNX` は、キーが存在しない場合だけ、所有者トークンを有効期限 30 秒で設定します。取得できなければ CLI は処理中エラーを返します。解除時は、Lua スクリプトでトークンの照合と削除を原子的に行います。`Execute` はリクエストがキャンセルされても解除を試み、解除処理には独立した 2 秒のタイムアウトを設けています。ロック期限を超えて実行中の処理は継続するため、期限切れ後は別の実行と重なる可能性があります。

### 2. Key の有効期限戦略

サンプルでは、完了結果を 24 時間保持します。期限が切れたキーを再送すると、保存済み結果が見つからず、新規の操作として扱われ得ます。保持期間は、クライアントが再試行する最大期間と、障害後に処理結果を照合する期間から決めます。二重処理を長期間防ぐ必要がある決済では、操作 ID と結果を永続的な取引記録で照合します。

### 3. 部分的な冪等性

課金 API の再試行では、同じ取引による残高の減少を 1 回に抑えます。一方、受信ログはリクエストごとに残せます。通知や領収書送信も 1 回に抑える要件があるなら、その効果を別途定義し、同じ取引 ID で重複を検出できるよう設計します。

---

## 学んだこと

- 冪等性キーなしで再試行すると、二重課金・二重作成・状態破壊が起きる理由
- 同じキーと要求内容で再試行した際に、保存済みの結果を再利用する方法
- トレードオフの整理: どの操作が本質的に冪等で、どの操作に明示的なキーが必要か
- Redis バックエンドのサンプル CLI をエンドツーエンドで実行・片付けする方法

---

## 片付け

```bash
"$runtime" stop idempotency-redis
"$runtime" rm -v idempotency-redis
```

---

## 参考文献

- [Stripe API: Idempotency Keys](https://stripe.com/docs/api/idempotent_requests)
- [AWS: Designing Idempotent APIs](https://docs.aws.amazon.com/appsync/latest/devguide/designing-idempotent-apis.html)
- [RFC 9110: HTTP Semantics](https://httpwg.org/specs/rfc9110.html)

---

## 🔧 トラブルシューティング

### Idempotency Key の衝突

**症状**: 異なるリクエストで同じ Key が生成される

**原因と対処:**

- **UUID v4 の使用**: 暗号的に強力な乱数生成器を使用してください
- **業務操作ごとに 1 キー**: クライアントは再送時にも元のキーを保持します。試行ごとに新しい UUID を作ると重複検出は働きません。

### 処理中のリクエストがハングする

**症状**: Lock が残ったまま、後続のリクエストがブロックされる

**原因と対処:**

- **Lock の TTL**: ロックには必ず TTL（通常 30 秒）を設定してください
- **期限切れはデッドロック検出ではありません**: 30 秒を過ぎても元の処理が動いている場合があります。バックオフは競合を和らげますが、期限切れ後の古い処理の書き込みを防げません。引き落としの成否が不明なら、再試行前に記録を照合します。

### Redis と永続 DB の不整合

**症状**: Redis には結果があるが、永続 DB には反映されていない

**原因と対処:**

- **トランザクションの境界**: 本番では残高変更と冪等性結果を同じトランザクションまたは原子的な操作で保存してください。このサンプルは別々に更新するため、通常の再試行を示すもので、障害時の原子性は保証しません。
  - ❌ キャッシュ保存 → DB コミット（キャッシュだけが成功する可能性）
  - ⚠️ DB コミット → キャッシュ保存（結果保存が失敗すると、再試行で二重課金になる可能性）

---

## 環境別注意事項

### macOS の場合

Linux VM を使うコンテナランタイム（たとえば Docker）で同じ手順を実行できます。コンテナの Redis とホストの既存 Redis を同じポートで起動しないでください。

### Windows の場合

WSL2 上の Ubuntu で Podman を使用することを推奨します。

**サンプルの制約**: 残高更新と結果保存は別操作です。結果保存の失敗は処理結果が不確かなエラーとして返すため、再試行前に残高を照合してください。所有者トークンは期限切れの所有者による新しいロックの削除を防ぎますが、期限切れ後の古い処理による書き込みまでは防ぎません。同じ口座へ異なるキーで並行処理する場合も競合します。本番の課金には、残高と結果の原子的な保存、口座単位の競合制御、永続的な要求記録が必要です。
