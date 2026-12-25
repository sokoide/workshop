# Software Security 第3部：実行基盤・隔離・レジリエンス

> **⏱️ 所要時間**: 約 40 分
> **🎯 レベル**: 中級
> **💻 環境**: Linux または macOS（Python 3.10+）
>
> **💡 用語集**: [ネットワーク](glossary_ja.md#network)、[コンテナ](glossary_ja.md#container)、[セキュリティ](glossary_ja.md#security)、[レート制限](glossary_ja.md#rate-limiting)

## ゴール

文書サービスにプレビュー用ワーカーを追加する。許可された文書を読み、一時ファイルにプレビューを生成し、結果を返す。ワーカーにバグがあったら、処理が集中したら、バックアップに期限切れの文書が残っていたら、何が起きるだろうか。

```mermaid
flowchart LR
  U["利用者"] --> G["Gateway: 受付制御"]
  G --> A["文書API: オブジェクト単位の認可"]
  A --> Q["容量制限付きキュー"]
  Q --> W["Worker: サービスIDとOS制限"]
  W -->|"許可された接続"| A
  W --> F["一時出力"]
  A --> B["バックアップ: 有効期限を保持"]
```

独立した防御を区別し、正常系だけでなく拒否系も確認する。

- 通信を許すことは、認証・認可とは異なる。
- プロセスの権限と資源上限は別の制御点。
- キュー容量はリクエスト頻度の上限ではない。再試行にはテナント単位の冪等性が必要。
- 保持期限はレコードがいつ利用できなくなるかを判断するもので、物理消去の保証ではない。

## 前提条件

- [ ] Python 3.10+（標準ライブラリのみ）
- [ ] 実際のファイルサイズ制限の検証には Linux または macOS。ポリシーとサービスのモデルは Windows でも動作する
- [ ] 隔離や ID の概念を知らなければ [コンテナランタイム](container_runtime_ja.md) と [Zero Trust](zero_trust_ja.md) の導入を読む。そこでのインストール手順は不要

ネットワーク、実環境の資格情報、クラウド費用、管理者権限、実文書は不要。リポジトリルートから開始する。[完全なソースファイル](assets/security_platform/) は小さな教育用モデルであり、本番実装ではない。

## 実習手順

### STEP 1: 通信到達性と ID を分ける

各層が実際に何を保証するかを考えよう。

| 層                 | 目的                                          | 単独では確認できないこと           |
| ------------------ | --------------------------------------------- | ---------------------------------- |
| DNS とルーティング | 相手の探索と接続。VLAN は L2 ドメインを分ける | サーバーの身元・文書への権限       |
| 通信フィルタ       | 方向、プロトコル、ポートによる許可            | 利用者の文書アクセス権             |
| TLS/mTLS           | 正しく構成した場合、意図した通信相手の認証    | 特定の文書を読んでよいか           |
| 文書 API           | 主体、資源、操作を照合                        | 侵害されたプロセスの OS 権限の制限 |

異なる 2 つの Pod 間で新規接続するには、Kubernetes の NetworkPolicy 上、送信元の egress と受信側の ingress の両方の許可が必要。方向はそれぞれ独立している。ある方向で Pod を選択する複数のポリシーは、許可通信の**和集合**になる。順序で結果が変わるわけではない。その方向について Pod を選択するポリシーがなければ、NetworkPolicy は制限しない。Pod が選択されているが許可集合が空である状態とは異なる。

次の[ポリシーモデル](assets/security_platform/test_platform_layers.py) を実行する前に、各テストの期待値を予測する。

```sh
cd infra/assets/security_platform
python3 -B -m unittest -v test_platform_layers.NetworkContract
# Expected output:
# Ran 5 tests ...
# OK
```

設定変更をレビューしよう。文書 API の運用者が受信側に TCP 8443 の許可を追加した。これでワーカーから接続できるか。

```sh
python3 -B - <<'PY'
from test_platform_layers import Direction, net_decision
src = Direction("preview", "out", frozenset({("docs", "TCP", 443)}))
dst = Direction("docs", "in", frozenset({("preview", "TCP", 8443)}))
extra = Direction("preview", "out", frozenset({("docs", "TCP", 8443)}))
for policies in ([src, dst], [src, dst, extra]):
    print(net_decision(policies, "preview", "docs", "TCP", 8443))
PY
# Expected output:
# (False, True)
# (True, True)
```

2 行目で許可になっても、相手が待ち受けていること、証明書が正しいこと、利用者に権限があることは確認できない。このモデルでは CNI による強制、Pod の選択、ノード・自己通信の例外、応答通信、DNS の依存、NAT、既存接続は扱わない。実環境では CNI がポリシー適用をサポートするか確認し、マニフェストが存在することを証拠とせず、意図した通信を観測する。相関 ID と拒否した機器やポリシーの版を記録し、文書本文や資格情報は記録しない。

### ✅ チェックポイント

- [ ] 2 つの結果の差は送信側の許可だけである理由を説明できる。
- [ ] 正しいワーカーからの TLS 接続が成功しても、全テナントの文書の読み出しは認可されない。

### STEP 2: OS による出力上限を観察する

namespace はプロセスから見える資源を変えるが、カーネル自体が分離されるわけではない。seccomp は利用可能なシステムコールを制限するが、文書のアクセス権は管理しない。Landlock は対応する Linux ABI 上で追加のアクセス制限ができ、cgroup はプロセス群の資源を制限できる。独立した機構を選ぶ。どれか一つで完全な隔離境界が得られるわけではない。

使い捨ての子プロセスと一時ファイルで実際の OS による制限を調べる。`resource.RLIMIT_FSIZE` を 1024 バイトに設定し、ちょうど 1024 バイトを書き込み、さらに 1 バイト書こうとする。

```sh
python3 -B -m unittest -v test_platform_layers.OutputContract
# Expected output:
# Ran 1 test ...
# OK
```

この実験では子プロセスのみ `SIGXFSZ` を無視し、書き込みエラー（`EFBIG`）を確認する。親はファイルが 1024 バイトのままで、自身の上限が変わらないことを確認する。シェルの上限やシステム設定は変えない。一時ファイルは自動削除される。Windows では OS のテストだけが skip される。

この上限はファイル 1 個についてのもの。総ファイル数、総使用容量、CPU やメモリは制限されない。実サービスでは専用の作業領域、入力と引き渡すファイル記述子の明示的な管理、プロセス群の資源予算も用意する。途中まで書かれた結果は成功とは限らない。正常完了後に限りプレビューを公開する。

### ✅ チェックポイント

- [ ] Python の長さ判定ではなく OS がファイルの伸長を止めた。
- [ ] なぜ他テナントの文書を読めない証明にはならないか説明できる。

### STEP 3: 再試行時の意味を壊さずに受付制御する

キューには処理待ちスロットが 1 個ある。受付記録の別の予算には、処理待ちと完了済みを両方数える。呼び出し側は認可済みのテナントとリクエストキーを渡す。文書 ID を比較して、受付済み、同一リクエストの再確認、内容の不一致、混雑のいずれかと判断する。完了記録の保持期間を超える時間待っていても、未完了ジョブは期限切れにならない。

```sh
python3 -B -m unittest -v test_service_contracts.QueueContract
# Expected output:
# Ran 5 tests ...
# OK
```

[モデル](assets/security_platform/service_contracts.py) を読み、キューと受付記録が満杯のとき、同じテナントとキーで再度要求した結果を予想する。同じキーで別の文書を要求する場合とも比較する。

```sh
python3 -B - <<'PY'
from service_contracts import Job, Queue
q = Queue(capacity=1, receipt_capacity=1, retention=10)
a = Job("blue", "r1", "doc1")
b = Job("blue", "r2", "doc2")
print(q.submit(a, 0), q.submit(a, 0), q.submit(b, 0))
print(q.submit(Job("blue", "r1", "doc2"), 1))
q.complete("blue", "r1", 1)
print(q.submit(b, 10), q.submit(b, 11))
PY
# Expected output:
# accepted repeat busy
# conflict
# busy accepted
```

時刻 11（完了時刻 1 + 保持期間 10）で完了記録が期限切れになる。キューと受付記録のスロットは別。受付時に両方を予約することで重複管理の記録を無言で失わずに済む。期限切れ後は同じキーも新規処理として受け付ける可能性がある。実サービスでは再試行可能期間と業務上の影響に合わせて保持期間を定義する。HTTP API では主体ごとの割当超過（429）とシステム全体の過負荷（多くの場合 503）を区別し、再試行方法を伝える。バックオフ、タイムアウト、負荷制御、同時処理上限、テナント間の公平性は別の要求である。

モデルは ID の検証、実ジョブの実行、永続化、複数レプリカの並行処理、テナント別クォータ、exactly-once の副作用を保証しない。テストが仮想時刻を渡している。

### ✅ チェックポイント

- [ ] 満杯のときも同一リクエストの再試行は新しいスロットを使わず、不一致の要求は拒否する。
- [ ] 完了記録が期限切れになる時刻を計算し、保持期間と記憶容量のトレードオフを説明できる。

### STEP 4: 復元による期限切れデータの復活を防ぐ

**予想**　期限内の blue の行を復元した直後、green の利用者が読めるでしょうか。復元件数、blue の閲覧可否、green の閲覧可否、期限到達時の blue の閲覧可否を順に表示します。

```sh
python3 -B - <<'PY'
from service_contracts import Row, restore, visible
rows = restore((Row("blue", "doc2", 20),), 10)
print(len(rows), visible(rows[0], "blue", 10), visible(rows[0], "green", 10),
      visible(rows[0], "blue", 20))
PY
# Expected output: 1 True False False
```

絶対時刻で表現される有効期限はレコード自身の情報であり、バックアップを復元した時刻ではない。ローカルモデルの保持期限の試験を実行する。

```sh
python3 -B -m unittest -v test_service_contracts.RestoreContract
# Expected output:
# Ran 2 tests ...
# OK
```

期限が 10 のレコードは、物理的に残っていても時刻 10 にアクセスできない。時刻 10 と 20 を期限とする 2 件のバックアップを時刻 10 に復元しても、2 件目のレコードだけを復元し、その期限は延長しない。元のスナップショットは変更されない。この実習はバックアップの消去、データの削除保証、保持に関する法令への適合、復旧時間の検証ではない。実サービスではスナップショットを保護し、削除・保持の判断を復元先にも適用し、復旧中のアクセスを制限し、再公開前に整合性を確認する。[冪等性の実習](../software/idempotency_ja.md) にストレージ層での別の演習がある。

### ✅ チェックポイント

- [ ] 論理アクセス、バックグラウンド削除、物理バックアップ保持は別の事項。
- [ ] スナップショットを復元してもレコードの TTL はリセットされない。

### STEP 5: 仕様の退行をポリシー試験で検出する

同じ実習ディレクトリで隔離した Red/Green の実習を行う。使い捨てコピーのポリシーモデルだけ、許可通信の和集合を積集合に変更する。対応するテストが失敗し、元の実装では通ることを確認する。実際のネットワークポリシーや Git 管理下のファイルは変更しない。

```sh
python3 -B - <<'PY'
from pathlib import Path
import subprocess, sys, tempfile
name = "test_platform_layers.py"
original = Path(name).read_text()
bad = original.replace("or any(flow in p.allow", "or all(flow in p.allow")
assert bad != original
with tempfile.TemporaryDirectory() as tmp:
    Path(tmp, name).write_text(bad)
    result = subprocess.run([sys.executable, "-B", "-m", "unittest",
        "test_platform_layers.NetworkContract.test_policy_union_is_independent_of_order"],
        cwd=tmp, capture_output=True, text=True)
    assert result.returncode == 1 and "FAIL:" in result.stderr, result.stderr
    print("RED: composition regression detected", flush=True)
subprocess.run([sys.executable, "-B", "-m", "unittest",
    "test_platform_layers", "test_service_contracts"], check=True)
print("GREEN: reference contracts passed")
PY
# Expected output (実行時間は変動):
# RED: composition regression detected
# Ran 13 tests ...
# OK
# GREEN: reference contracts passed
```

配布されたテストとモデルは出発点。実際のネットワークプラグイン、複数ワーカープロセス、バックアップサービスで同様の検証を行うには、どのコンポーネントで何を観測すべきか考える。

### ✅ チェックポイント

- [ ] モデルに意図的な退行を入れると失敗し、元の契約テストは成功した。
- [ ] どれが実際に OS で検証した挙動か、どれがモデルによる予測かを区別できる。

## 学んだこと

- 通信、身元、OS による強制、資源消費は別々に調べる。
- 正しい意味で許可ポリシーを組み合わせ、両端をテストする。
- 受付制御、作業量、再試行情報に上限を設けて可用性を守る。
- アクセス可能性と復元の意味を検証し、データの物理消去と混同しない。
- 実行基盤をさらに学ぶ: [VLAN](vlan_ja.md)、[コンテナランタイム](container_runtime_ja.md)、[Zero Trust](zero_trust_ja.md)、[レート制限](rate_limiting_ja.md)。

## トラブルシューティング

| 症状                                 | 原因と対応                                                                                                            |
| ------------------------------------ | --------------------------------------------------------------------------------------------------------------------- |
| モジュールが見つからない             | STEP 1 のとおり `infra/assets/security_platform` へ移動する。                                                         |
| OS のテストが skip された            | 実際の制限を観察するには Linux または macOS で実行する。モデルだけでは確認できない。                                  |
| OS のテストが予期せぬエラーを返す    | Python のバージョンと環境のサポートを調べる。成功させるためにホストの資源制限を増やさない。未検証環境として記録する。 |
| テストは通るが実クラスタの動作が違う | 実際の CNI、選択条件、接続状態、ルーティングを個別に確認する。このモデルはエミュレータではない。                      |

## 後片付け

全実習は同期的に終了し、一時ファイルと変更用コピーは自動削除される。ネットワークサービス、常駐プロセス、コンテナ、外部資源は一切生成しない。

```sh
cd ../../..
# リポジトリルートへ戻る。
```

## 参考文献

- [Kubernetes NetworkPolicy](https://kubernetes.io/docs/concepts/services-networking/network-policies/)
- [NIST SP 800-207: Zero Trust Architecture](https://csrc.nist.gov/pubs/sp/800/207/final)
- [Linux kernel: seccomp](https://docs.kernel.org/userspace-api/seccomp_filter.html)
- [Linux kernel: Landlock](https://docs.kernel.org/userspace-api/landlock.html)
- [Python resource limits](https://docs.python.org/3/library/resource.html)
