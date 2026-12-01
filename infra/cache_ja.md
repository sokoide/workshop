# Redis 実習：Sorted Sets で作るリアルタイム・ゲームランキング

> **⏱️ 所要時間**: 約 45 分
> **🎯 レベル**: Intermediate
> **💻 環境**: Linux（Podman）、Go 1.25.6+

この実習では、Redis の強力なデータ構造である **Sorted Sets (ZSET)** を使用して、スコアの加算、上位の取得、不正ユーザーの除外ができるゲームランキングを構築します。

> **💡 用語集**: この実習で登場する[Sorted Set (ZSET)](glossary_ja.md#cache)や[Sets](glossary_ja.md#cache)などの専門用語は [用語集](glossary_ja.md) を参照してください。

## ゴール

以下の機能を備えたランキングシステムを **クリーンアーキテクチャ** に基づいて構築します。

```mermaid
sequenceDiagram
    participant CLI as CLI (Framework)
    participant UC as Usecase
    participant Repo as Redis Repository
    participant Redis as Redis Server

    CLI->>UC: GetTopRankers(ctx, 10)
    UC->>Repo: GetTopRankers(ctx, 10)
    Note over Repo, Redis: Sorted Set から上位 N 名を取得
    Repo->>Redis: ZREVRANGE game_leaderboard 0 9 WITHSCORES
    Redis-->>Repo: []redis.Z (Scores & IDs)
    Repo-->>UC: []domain.UserScore

    loop 各ユーザーのチェック
        UC->>Repo: IsBanned(ctx, userID)
        Note over Repo, Redis: Set に ID が存在するか確認
        Repo->>Redis: SISMEMBER banned_users userID
        Redis-->>Repo: boolean
        Repo-->>UC: boolean
    end

    Note over UC: Ban ユーザーを除外し、順位を再割り当て
    UC-->>CLI: []domain.UserScore (Filtered)
```

**この実習で習得すること:**

1. **Sorted Sets (ZSET)**: スコアに基づいた自動ソート機能の活用。
2. **Sets**: 重複のない集合（Ban リスト等）の効率的な管理。
3. **Clean Architecture**: 外部ストレージ（Redis）の詳細をドメイン層から分離。

---

## リアルタイム集計の課題

従来、数百万人のユーザーの順位を RDBMS (SQL) で管理しようとすると、パフォーマンスが大きな壁となります。

### ❌ 課題

- **ソートコスト**: 数百万行のデータをスコア順に並び替える処理は、書き込みのたびに行うと極めて重い。
- **ロック競合**: 高頻度なスコア更新が発生すると、DB のロック待ちが発生しスループットが低下する。
- **計算の重複**: 各ユーザーが自分の順位を知るために、毎回全件スキャンに近い処理が必要になる。

### ✅ Redis Sorted Sets の解決策

- **順位の維持**: メンバー数を N とすると、スコア加算は O(log N)。上位 M 件の取得は O(log N + M) で、返す件数に応じて処理が増えます。
- **豊富なコマンド**: 「上位 N 名の取得」や「特定ユーザーの順位取得」が専用コマンドで提供されている。

---

## アーキテクチャ

Go アプリケーションは、ビジネスロジックを Redis の詳細から独立させています。

### 想定ディレクトリ構造

```text
infra/assets/redis_leaderboard/
├── domain/         # エンティティとインターフェース
├── usecase/        # ランキング・Banロジック
├── infra/          # Redis アダプター
├── main.go         # エントリーポイント & 依存注入
└── go.mod
```

---

## 準備

### 1. 作業ディレクトリへ移動する

リポジトリルートから開始します。以降は同じターミナルで実行します。

```bash
cd infra/assets/redis_leaderboard
go mod download
# 期待される結果: エラーなし。Go 要件は go.mod の 1.25.6
```

### 2. Redis の起動 (Podman)

Makefile を使用する場合（推奨）:

```bash
make redis-up
```

podman を直接使用する場合:

```bash
podman run -d --name workshop-redis -p 6379:6379 docker.io/library/redis:alpine
```

コンテナはこの実習専用です。再実行時に古いスコアや Ban 状態が残る場合は、`make redis-down` → `make redis-up` で初期化してから STEP 1 へ戻ります。

### ✅ チェックポイント

- [ ] `podman ps` で `workshop-redis` が `Up` 状態であることを確認した
- [ ] `redis-cli ping`（インストール済みの場合）または `podman exec workshop-redis redis-cli ping` で `PONG` が返ることを確認した

---

## 実習ステップ

### STEP 1: スコアの加算 (ZINCRBY)

ユーザーのスコアに点数を加算します(同じユーザーはポイントが蓄積されます)。Redis 内部で自動的に順序が入れ替わります。

```bash
go run main.go -action add -user user1 -score 100
go run main.go -action add -user user2 -score 250
go run main.go -action add -user user3 -score 180
```

### STEP 2: トップランカーの表示 (ZREVRANGE)

上位 3 名をスコアの降順で取得します。

```bash
go run main.go -action top -n 3
# 期待される結果: user2(250), user3(180), user1(100)
```

`ZREVRANGE` では、同点のメンバーを ID の逆辞書順で返します。同点を同順位にする要件がある場合は、その順位ルールをアプリケーション側で定義します。 [Redis ZREVRANGE](https://redis.io/docs/latest/commands/zrevrange/)

### 予測して確認: 同じユーザーへの加算

`user1` に 100 点をもう一度加えると何点になるでしょうか？予測してから実行します。

```bash
go run main.go -action add -user user1 -score 100
go run main.go -action top -n 3
# 期待される結果: user2(250), user1(200), user3(180)
```

<details>
<summary>ヒントと解答例</summary>

ZINCRBY は上書きではなく加算です。user1 は 200 点になり、user3 より上に移ります。同じコマンドの再試行も再加算になるので、入力イベントの重複排除は別に必要です。

</details>

### STEP 3: 不正ユーザーの Ban (Sets)

特定のユーザーを Ban リストに追加し、ランキングから除外します。

```bash
go run main.go -action ban -user user2
go run main.go -action top -n 3
# 期待される結果: user2 が消え、user1(200) が 1 位、user3(180) が 2 位
```

このサンプルは Redis から上位 3 件を取得した後に、Ban 済みメンバーを除外して表示順位を詰めます。そのため、4 位以下に表示可能なメンバーがいても 2 件だけ返る場合があります。常に表示可能な上位 3 件を返すには、取得範囲を追加するか、表示対象だけの ZSET を維持する設計が必要です。

---

## クリーンアーキテクチャのポイント

ビジネスルール（Usecase 層）は、**「Ban されているユーザーはランキングに表示しない」**というルールのみを知っています。

- **Domain**: `LeaderboardRepository` インターフェースを定義。
- **Infra**: `go-redis` を使ってインターフェースを実装。

この構成により、将来的にランキングの保存先を Redis から別の高速な DB に変更しても、ビジネスロジック（Usecase）を一切修正せずに済みます。

---

## 学んだこと

- メンバー数を N、取得件数を M としたとき、スコア加算は O(log N)、順位の範囲取得は O(log N + M) になること
- ビジネスルール（Ban ユーザーの除外）を Usecase 層に、キャッシュから独立した形でモデル化する方法
- Domain 層で定義した `LeaderboardRepository` インターフェースにより、Redis を交換可能に保つ方法
- Podman で Redis コンテナを起動・片付けし、接続を検証する方法

**次のステップ**: この実習の背後にあるキャッシュの理論は [Go言語におけるキャッシュパターン](../software/go_cache_patterns_ja.md) で深掘りできます。

---

## 片付け

Makefile を使用する場合（推奨）:

```bash
make redis-down
```

podman を直接使用する場合:

```bash
podman stop workshop-redis
podman rm workshop-redis
```

---

## 参考文献

- [Redis Documentation: Sorted Sets](https://redis.io/docs/data-types/sorted-sets/)
- [go-redis Guide](https://redis.uptrace.dev/)

---

## トラブルシューティング

### Redis に接続できない

**症状**: `dial tcp: connection refused`

**原因と対処**:

- Redis コンテナが起動しているか確認

  ```bash
  podman ps --filter name=workshop-redis
  ```

- ポート 6379 が正しく公開されているか確認

  ```bash
  podman port workshop-redis
  # 6379/tcp -> 0.0.0.0:6379 と表示されるはず
  ```

### プログラムがパニックになる

**症状**: `runtime error: invalid memory address`

**原因と対処**:

- Redis サーバーが起動していない状態でプログラムを実行

  ```bash
  # 先に Redis を起動
  make redis-up
  # または
  podman start workshop-redis
  ```

### スコアが正しく反映されない

**症状**: ランキングに追加したユーザーが表示されない

**原因と対処**:

- Redis 内のデータを直接確認

  ```bash
  podman exec -it workshop-redis redis-cli
  > ZREVRANGE game_leaderboard 0 -1 WITHSCORES
  ```

- Ban リストを確認

  ```bash
  > SMEMBERS banned_users
  ```

---

## 環境別注意事項

### macOS の場合

Podman は動作しますが、Homebrew で Redis を直接インストールすることも可能です。

```bash
brew install redis
brew services start redis
```

この場合、コード内の接続先を `localhost:6379` に変更してください。

### Windows の場合

- WSL2 上の Ubuntu で Podman を使用することを推奨
- または Docker Desktop for Windows でも同じコマンドが動作します（`podman` → `docker` に置き換え）
