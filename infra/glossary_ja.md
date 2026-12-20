# インフラ勉強会用語集

このドキュメントは、各ワークショップで登場する専門用語の簡潔な説明をまとめたものです。

## <a name="network"></a>ネットワーク用語

### L1 / L2 / L3 (Layer 1/2/3)

OSI 参照モデルまたは TCP/IP モデルのレイヤーを指します。

| レイヤー | 名称             | 主なプロトコル/機器    | 説明                               |
| :------- | :--------------- | :--------------------- | :--------------------------------- |
| L1       | 物理層           | ケーブル、NIC          | 電気信号の送受信                   |
| L2       | データリンク層   | Ethernet, MAC アドレス | 同一セグメント内の通信             |
| L3       | ネットワーク層   | IP, ルーター           | 異なるネットワーク間のルーティング |
| L4       | トランスポート層 | TCP, UDP               | エンドツーエンドの通信制御         |

### L2 分離 (Layer 2 Separation)

同じ物理ネットワーク上で、論理的に通信を分離する技術。VLAN や VxLAN などが該当します。

### L3 ルーティング (Layer 3 Routing)

異なる IP サブネット間でパケットを転送する機能。ルーターが担当します。

### MAC アドレス

Media Access Control Address。ネットワークインターフェース（NIC）に割り当てられる 48bit の一意識別子。

```text
例: 00:1A:2B:3C:4D:5E
```

### IP アドレス

Internet Protocol Address。ネットワーク上のデバイスを識別するためのアドレス。IPv4 は 32bit、IPv6 は 128bit。

```text
IPv4 例: 192.168.1.1
IPv6 例: 2001:db8::1
```

### サブネットマスク

IP アドレスのどの部分がネットワーク部で、どの部分がホスト部かを示す。

```text
例: 255.255.255.0 (/24)
     -> 192.168.1.0 〜 192.168.1.255 の範囲
```

### デフォルトゲートウェイ

自サブネット外の宛先へのパケットを転送するルーターの IP アドレス。

### NAT (Network Address Translation)

プライベート IP アドレスとグローバル IP アドレスを変換する技術。

```text
プライベート: 192.168.1.10 ---[NAT]---> グローバル: 203.0.113.5
```

---

## <a name="container"></a>コンテナ・仮想化用語

### Rootful / Rootless

- **Rootful**: root 権限で動作するコンテナランタイム。
- **Rootless**: 一般ユーザー権限で動作するコンテナランタイム。

### Network Namespace

Linux カーネルの機能で、ネットワークスタック（インターフェース、ルーティングテーブル、ファイアウォールルール）をプロセスごとに分離する。

### veth (Virtual Ethernet)

仮想のイーサネットケーブルペア。Network Namespace 間の接続に使用。

```text
┌─────────────┐     veth      ┌─────────────┐
│ Namespace A │<------------->│ Namespace B │
└─────────────┘   (peer)      └─────────────┘
```

---

## <a name="kubernetes"></a>Kubernetes 用語

### Pod

Kubernetes におけるデプロイの最小単位。同じネットワーク名前空間、ストレージ、IP アドレスを共有する 1 つ以上のコンテナで構成される。

### Deployment

Pod の「あるべき状態」を管理するリソース。レプリケーション、自己修復、ローリングアップデートなどを担当する。

### Service

Pod の集合に対する論理的な名前と、それらにアクセスするためのポリシー（固定 IP や DNS）を定義する抽象化レイヤー。

### ConfigMap / Secret

アプリケーションの設定データや機密情報（パスワード、鍵など）を、コンテナイメージから分離して Pod に注入するためのリソース。

### PersistentVolume (PV) / PersistentVolumeClaim (PVC)

K8s のストレージ抽象化。PV は実際のストレージリソース、PVC はユーザーや Pod によるストレージの利用要求。

### Helm

Kubernetes 用のパッケージマネージャー。複雑なアプリケーションを「Chart」として定義・インストール・管理できる。

### Ingress

クラスタ内のサービスへの外部アクセス（主に HTTP/HTTPS）を管理する API オブジェクト。

---

## <a name="security"></a>セキュリティ・ゼロトラスト用語

### Zero Trust Architecture (ZTA)

「決して信頼せず、常に検証する」という原則に基づくセキュリティモデル。アクセス元の場所に関わらず、すべてのアクセス要求に対して認証と認可を行う。

### mTLS (Mutual TLS)

相互 TLS。セキュアな接続を確立する前に、クライアントとサーバーの両方がデジタル証明書を使用して互いの身元を証明するプロセス。

### SPIFFE / SPIRE

- **SPIFFE**: Secure Production Identity Framework for Everyone。ソフトウェアサービスを識別するためのオープン標準。
- **SPIRE**: SPIFFE Runtime Environment。SPIFFE API を実装し、ワークロードに対して ID を発行するランタイム。

### SVID (SPIFFE Verifiable Identity Document)

ワークロードが他のワークロードに対して自分の身元を証明するために使用する文書（通常は X.509 証明書）。

### RBAC (Role-Based Access Control)

役割ベースのアクセス制御。組織内での個々のユーザーの役割に基づいて、リソースへのアクセスを制限する方法。

### NetworkPolicy

Pod 間の通信をネットワークレベル（L3/L4）で制御するための Kubernetes リソース。

### TLS / SSL (Transport Layer Security / Secure Sockets Layer)

2 点間の通信を暗号化し、証明書でサーバーの身元を検証するプロトコル。SSL は非推奨の旧世代、TLS はその後継。

```text
https:// → TLS 上の HTTP（デフォルトポート 443）
```

### CA (Certificate Authority)

公開鍵とドメイン・組織などの身元を結びつけるデジタル証明書を発行する、信頼された第三者機関。

```text
信頼連鎖: ルート CA → 中間 CA → サーバー証明書
```

### Secret Management (シークレット管理)

API キー・パスワード・証明書などの機密情報を、ソースコードやコンテナイメージに埋め込まず、中央集約して保管・配布する運用。

### Vault

HashiCorp のオープンソースのシークレット管理ツール。シークレットを暗号化して保管し、短命な動的クレデンシャルを発行できる。

### KV Engine (KV Secrets Engine)

Vault でシークレットを単純なキー・バリュー形式で保管するエンジン。バージョン 2（KV v2）ではバージョニングとソフトデリートが利用可能。

### Presigned URL (プリサイン URL)

特定のオブジェクト（S3 や MinIO など）へのダウンロード・アップロード権限を、期限付きで付与する URL。

---

## <a name="mesh"></a>サービスメッシュ用語

### Service Mesh

サービス間通信を管理するための専用インフラ層。可観測性、セキュリティ、信頼性などの機能を提供する。

### Sidecar Proxy (Envoy)

アプリケーションコンテナと同じ Pod 内にデプロイされるプロキシインスタンス。すべての送受信トラフィックをインターセプトして管理する。

### Istio

マイクロサービスを保護、接続、監視するためのオープンソースのサービスメッシュ。

### Control Plane / Data Plane

- **Control Plane**: プロキシ（Envoy）の管理と設定を行う（例：Istiod）。
- **Data Plane**: サービス間の実際のトラフィックを処理する（例：Envoy プロキシ）。

---

## <a name="oauth2"></a>OAuth2・アイデンティティ用語

### OAuth2

認可のための標準プロトコル。ユーザーのパスワードを教えることなく、サードパーティアプリケーションにリソースへのアクセスを許可する。

### <a name="access-token"></a>Access Token (JWT)

特定のリソースへのアクセス権を証明するためのトークン。JSON Web Token (JWT) 形式が一般的。

### <a name="resource-server"></a>Resource Server (リソースサーバー)

保護されたリソースをホストし、認可サーバーが発行したアクセストークンで認証されたリクエストを受け付けるサーバー（例: ユーザーデータを返す REST API）。

### Entra ID (Azure AD)

Microsoft が提供するクラウドベースのアイデンティティおよびアクセス管理サービス。

---

## <a name="mq"></a>メッセージキュー用語

### Pub/Sub (Publish/Subscribe)

非同期通信パターンのひとつ。送信者（Publisher）がメッセージを送り、受信者（Subscriber）がそれを購読する。

### Exchange (RabbitMQ)

メッセージをルール（Direct, Fanout, Topic, Headers）に基づいてキューにルーティングするコンポーネント。

| タイプ  | 説明                         |
| :------ | :--------------------------- |
| Direct  | 完全一致のルーティングキー   |
| Fanout  | 全てのキューに配信           |
| Topic   | ワイルドカードパターンマッチ |
| Headers | ヘッダー属性でのマッチ       |

### Routing Key

メッセージの宛先を指定するためのキー。ドット区切りの形式が一般的。

```text
例: market.btc.usd
```

### ワイルドカード

Topic Exchange で使用するパターンマッチ文字。

| 文字 | 説明                   | 例                                         |
| :--- | :--------------------- | :----------------------------------------- |
| `*`  | 1 単語にマッチ         | `market.*.jpy` → `market.btc.jpy` にマッチ |
| `#`  | 0 個以上の単語にマッチ | `market.#` → `market.btc.usd` にマッチ     |

---

## <a name="cache"></a>キャッシュ用語

### Sorted Set (ZSET)

Redis のデータ構造。スコアによってソートされたメンバーの集合。ランキングの実装などに適している。

```text
ZADD game_leaderboard 100 player1
ZADD game_leaderboard 250 player2
ZREVRANGE game_leaderboard 0 9  # 上位 10 名を取得
```

### Write-Through / Cache-Aside

- **Write-Through**: キャッシュとバックエンドデータベースの両方に同時にデータを書き込む方式。
- **Cache-Aside**: まずキャッシュを確認し、データがなければ（キャッシュミス）データベースから読み取ってキャッシュを更新する方式。

### Sets

重複を許さないメンバーの集合。

```text
SADD banned_users player2
SISMEMBER banned_users player2  # 1 (true)
```

---

## <a name="storage"></a>ストレージ用語

### iSCSI (Internet Small Computer Systems Interface)

SCSI のブロックストレージコマンドを IP ネットワーク上で運ぶプロトコル。リモートストレージをローカルディスクであるかのように利用できる。

### LUN (Logical Unit Number)

ストレージシステムがイニシエータ（クライアント）に提供する論理ユニットを識別する番号。イニシエータは LUN をブロックデバイスとして扱う。

### Object Storage (オブジェクトストレージ)

データをファイルやブロックではなく、オブジェクト（データ + メタデータ + 一意 ID）として管理するストレージモデル。非構造化データに適する。例: Amazon S3、MinIO。

### Bucket (バケット)

オブジェクトストレージでオブジェクトを格納する容器。オブジェクトはバケット名とキーでアドレス指定される（例: `my-bucket/photos/1.png`）。

### <a name="lsm-tree"></a>LSM-tree（Log-Structured Merge-Tree）

更新をまずメモリに受け、ソート済みの不変なファイルに書き出す方式。読み取りでは複数の表が候補になり、compaction で表をマージして不要な版を整理する。

### <a name="cow-bplus-tree"></a>Copy-on-Write B+ tree

変更する木のページを上書きせず、新しいページに書き、整合したルートを公開する方式。参照中の古いページは読み取り用に残り、不要になってから再利用できる。

### <a name="storage-amplification"></a>読み取り・書き込み・空間の増幅

1 回の論理読み取りに必要な追加の読み取り作業、論理書き込みに対する実際の書き込み量、論理的な有効データに対する保存量。3 つは独立した指標で、時間やファイル長だけからすべては分からない。

### <a name="mmap"></a>mmap（ファイルマッピング）

ファイルの範囲をプロセスの仮想アドレスに対応づける OS API。マッピングの長さは、その瞬間に物理メモリを使っている量とは限らない。

### <a name="file-page-cache"></a>ファイルページキャッシュ（page cache）

OS がファイルの内容をページ単位で RAM に保持する仕組み。通常の読み取りとマッピングで共有されることがある。ファイルと一致しているクリーンページは、必要に応じて回収し、後で読み直せる。

### <a name="dirty-page-writeback"></a>ダーティページと書き戻し（writeback）

更新され、ファイル上の内容とまだ一致していないページはダーティ。OS は書き戻しによって更新をファイルへ反映する。別プロセスから値が見えることと、書き戻しの完了は同じではない。

---

## <a name="load-balancer"></a>ロードバランサ用語

### Load Balancer (ロードバランサ)

複数のサーバーにトラフィックを分散する装置またはソフトウェア。可用性とスケーラビリティを向上させる。ロードバランサー自体が単一障害点（SPOF）にならないよう、冗長化も必要になる。

### VIP (Virtual IP)

仮想 IP アドレス。ロードバランサーがクライアントからのリクエストを受け付けるための不変の IP アドレス。

### DNAT (Destination NAT)

宛先 IP アドレスを書き換える技術。VIP 宛のパケットをバックエンドサーバーの IP に変換する。

```text
192.168.10.100:80 (VIP) → 192.168.20.10:80 (Backend)
```

### SNAT (Source NAT)

送信元 IP アドレスを書き換える技術。バックエンドからのレスポンスが正しくロードバランサー経由で戻るようにする。

### Round Robin (ラウンドロビン)

リクエストを順番に各サーバーに割り振るスケジューリングアルゴリズム。

### Least Connections (最小接続数)

最も接続数が少ないサーバーにリクエストを割り振るスケジューリングアルゴリズム。

### ipvs (IP Virtual Server)

Linux カーネルレベルのロードバランシング機能。

### DSR (Direct Server Return)

バックエンドサーバーからクライアントに直接応答を返すモード。ロードバランサーはリクエストのみを転送し、戻りパケットを処理しないため、スループットが向上する。

---

## <a name="rate-limiting"></a>レート制限用語

### Rate Limiting (レート制限)

一定期間内のリクエスト数を制限する技術。サービスの過負荷を防ぎ、公平性を保つ。

### Fixed Window (固定窓)

時間を固定枠に区切り、各枠内のリクエスト数をカウントするアルゴリズム。実装が簡単だが、枠の境界でスパイクが発生する可能性がある。

### Sliding Window (スライディング窓)

直近の時間区間でリクエスト数を測る方式。スライディングログは個々のリクエストを記録し、重み付きカウンターは隣接する窓の件数から近似する。

### Token Bucket (トークンバケット)

一定レートで補充されるトークンバケットからトークンを消費するアルゴリズム。バースト許容と定常レート制限のバランスが取れている。

```text
[容量: 10] [補充レート: 1/秒]
リクエストごとに1トークン消費
```

### Throttling (スロットリング)

リクエストの頻度を制限すること。帯域幅制限や API 呼び出し制限などで使用。

---

## <a name="software"></a><a name="idempotency"></a>冪等性用語

### Idempotency (冪等性)

同じ操作を何度行っても結果が変わらない性質。

```text
例: x = 5 （冪等）
例: x++ （非冪等）
```

### Idempotency Key (冪等性キー)

クライアントが生成する一意識別子。再試行時に同じキーを使用することで、重複処理を防ぐ。

```text
Header: Idempotency-Key: uuid-v4
```

### Retry (再試行)

失敗したリクエストを再送すること。冪等性がない操作では危険。

### Dead Letter Queue (デッドレターキュー)

処理に失敗したメッセージを一時的に格納するキュー。後で再試行 or 分析に使用。

---

## <a name="protocol"></a>プロトコル用語

### TCP/IP Stack

TCP と IP を中心とするインターネット通信プロトコルの階層的な実装。

### カプセル化

上位レイヤーのデータを下位レイヤーのペイロードとして包み込む処理。

```text
[ICMP] → [IPv4 [ICMP]] → [Ethernet [IPv4 [ICMP]]]
```

### Raw Socket

OS のネットワークスタックをバイパスして、生のパケットを送受信するためのソケット。

### Keep-Alive (キープアライブ)

1 つの TCP コネクションを複数の HTTP リクエストで再利用し、リクエストごとに新しい接続を確立しない仕組み。

### Multiplexing (多重化)

複数の独立したリクエストストリームを 1 つのコネクション上で同時に運ぶこと。HTTP/2 では単一 TCP コネクション上で実現される。

### HoL Blocking (ヘッドオブラインブロッキング)

同じコネクション上で、先に並んだデータが後続のデータの送信を妨げることで発生する遅延。HTTP/2 over TCP では、パケットロス 1 件で全ストリームが遅延する。

---

## <a name="architecture"></a>アーキテクチャ・IaC 用語

### Clean Architecture

関心を同心円状のレイヤー（Domain, UseCase, Infra, Framework）に分離し、依存関係を内側に向けるソフトウェア設計パターン。

```text
Framework → UseCase → Domain ← Infra
            (depends on)
```

### IaC (Infrastructure as Code)

サーバー・ネットワーク・クラウドリソースなどのインフラを、手動操作ではなく宣言的なコードファイルで管理する手法。レビュー・バージョン管理・再現性が可能になる。

### Terraform

HashiCorp のオープンソース IaC ツール。設定ファイルから目的の状態との差分をプランとして算出し、実環境に適用する。

### Provider (Terraform)

特定のプラットフォーム（AWS、Google Cloud、Kubernetes など）のリソースを API 経由で管理する Terraform プラグイン。

### Service Discovery (サービスディスカバリ)

実行時にサービスが互いのアドレスを発見する仕組み。DNS（Kubernetes Service など）やレジストリ（Consul など）で実現される。

### Sharding (シャーディング)

キーに基づいて大規模なデータセットを複数の独立したデータベース（シャード）に分割し、書き込みとストレージを水平スケールさせる手法。

### Consistent Hashing (コンシステントハッシュ)

ノードの追加・削除時に再マッピングされるキーの割合を最小限に抑えるキー分散手法。リシャーディング時のデータ移動量を削減できる。

---

## <a name="go"></a>Go 言語用語

### Context (context.Context)

キャンセル信号、タイムアウト、期限付き値を伝播する Go の標準パターン。

### インターフェース (interface)

メソッドの集合を定義した型。「Accept interfaces, return structs」が原則。

### CGO

Go から C 言語のコードを呼び出すための仕組み。

---

## <a name="wasm-terms"></a>WebAssembly とランタイム用語

### <a name="wasm"></a>WebAssembly（Wasm）

移植可能な命令形式と実行モデル。`.wasm` モジュールは通常バイナリで、どの外部機能を使えるかはホストが決める。Core WebAssembly 自体には DOM もファイルシステムもない。

### <a name="wat"></a>WebAssembly Text Format（WAT）

モジュール構造を人が読める形で表すテキスト形式。通常は `.wat` ファイルに記述し、`wat2wasm` などのツールでバイナリ形式に変換する。

### <a name="wasm-imports-exports"></a>Wasm の import と export

import はインスタンスがホストや別モジュールから受け取るもの、export は外部に公開する関数やメモリなど。コンパイル済みのモジュールから、異なるホスト側の実装を結び付けた複数のインスタンスを作れる。

### <a name="wasm-linear-memory"></a>Wasm の線形メモリ

プログラムからは連続したバイト配列に見える領域。ポインターはその中のバイトオフセットで、ホストのネイティブポインターではない。文字列やレコードを受け渡すには、符号化や配置を両側で決める必要がある。

### <a name="wasi"></a>WebAssembly System Interface（WASI）

対応するホストが入出力・時計・ファイルなどを提供するためのインターフェース群。WASI Preview 1 と WASI 0.2 のインターフェースは異なり、どちらもブラウザの DOM ではない。

### <a name="wasi-preopen"></a>事前に開いたディレクトリ（preopen）

WASI ホストが起動時にゲストへ渡すファイルアクセス権。ホストのファイルシステム全体を見せず、ゲスト側で指定した名前から特定のディレクトリだけを利用させる。

### <a name="web-origin"></a>Web オリジン

通常の HTTP(S) ページでは、スキーム・ホスト・ポートの組み合わせ。ブラウザの本実習の保存領域はオリジンごとに分かれ、`http://127.0.0.1:8000` と `http://127.0.0.1:8001` は共有しない。
