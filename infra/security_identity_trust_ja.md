# Security 実践 2：Identity と暗号の信頼境界

> **⏱️ 所要時間**: 約 45 分（準備 5 分、実習 40 分）
> **🎯 レベル**: 中級
> **💻 環境**: macOS または Linux、Go 1.24+
>
> **💡 用語集**: [OAuth2](glossary_ja.md#oauth2)、[TLS とは](tls_ja.md)

## ゴール

架空の文書サービスで、本人確認に成功しても文書を編集できない理由、CA を更新すると一部のクライアントだけが停止する理由、暗号鍵を廃棄するとバックアップが復元できない理由を実験します。認証・認可・鍵管理を独立した境界として扱います。

```mermaid
flowchart LR
    U["利用者"] --> I["認証基盤"]
    I -->|検証済みの事実| P["文書サービスの認可"]
    R["文書関係・方針の版"] --> P
    P --> S["暗号化された文書"]
    K["鍵の保管と復旧"] --> S
```

## 前提条件

- Go 1.24 以上と Make（標準ライブラリの AES-GCM と X.509 を使用）。
- リポジトリのルートから始めます。実習対象はすべて架空のデータとメモリ上の鍵です。追加サービス、コンテナ、権限昇格、クラウド費用は不要です。
- 既存の [Kerberos](kerberos_ja.md)、[OAuth2](oauth2_ja.md)、[Entra ID](oauth2_entra_ja.md)、[TLS](tls_ja.md)、[シークレット管理](secret_management_ja.md)は実環境へ発展する教材です。本章ではサービスの設置手順を繰り返しません。

## 手順

### STEP 1: 認証と委任と認可を分ける

認証基盤の種類を変えても、文書を変更できるかはサービス自身が判断します。

| 方式           | 何を提供するか                                              | 利用側が確かめること                                                                                                          |
| -------------- | ----------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| Kerberos       | KDC（鍵配送センター）からサービス用チケットを取得する仕組み | 信頼するレルム、対象サービス、時刻条件、チケットと認証子。文書の編集権限は別                                                  |
| OAuth 2.0      | API リソースへのアクセスを委任する枠組み                    | トークンの種類・発行元・対象 API・期限・スコープ等。JWT なら署名、opaque token なら発行元の照会など、プロファイルに沿って検証 |
| OpenID Connect | OAuth 2.0 上の本人確認レイヤー                              | クライアント側で ID トークンを検証する。ID トークンを文書 API のアクセストークンとして扱わない                                |

実運用は既存の認証ライブラリによる検証を前提にし、発行元の識別子と主体識別子を混同しない。メールアドレスの一致だけで別の発行元のアカウントを結合しません。ブラウザではセッションの期限・失効・再認証を別に管理し、本人が端末を失った場合の資格情報復旧、通知、古いセッションの扱いを設計します。機密操作は追加の本人確認を求められるようにします。セッションの存在自体は十分な認証強度の証拠ではありません。

[モデルコード](assets/security_identity_trust/policy_test.go) は認証済みの事実を入力するローカルの仕様テストであり、トークンの作成・検証は行いません。"blue" テナント、編集可能な文書、本人確認の有効時刻 60（教材用の整数時計）という契約です。

```sh
cd infra/assets/security_identity_trust
go version
# Expected output: go version go1.24 or later
go test -count=1 -v -run '^TestIdentityPolicy$'
# Expected output: allowed, wrong_audience, id_token_not_access, assurance_expired ... PASS
# PASS means the expected allow/deny decision was observed.
```

| 事実                                       | 結果                | 文書の状態 |
| ------------------------------------------ | ------------------- | ---------- |
| 編集者、適切な発行元・対象・scope、時刻 30 | updated             | Budget     |
| 別 API 向け、ID 用の資格情報、期限切れ     | credential-rejected | Draft      |
| 別テナント、読取 scope、編集関係なし       | not-permitted       | Draft      |
| 資格情報は有効、追加本人確認の時刻 60      | step-up-required    | Draft      |

### ✅ チェックポイント

- [ ] 本人確認と文書の編集権限を独立して説明できますか？
- [ ] 資格情報の期限 100 に対して 60 が別にある理由は何ですか？（機密操作に必要な認証の再確認です。数値は標準で定められた値ではありません。）

### STEP 2: 権限のキャッシュはいつ古くなるか

**時刻を追う**　`TestStaleSharingGrant` の要求は時刻 30 と 31 です。追加認証の期限は 60、資格情報の期限は 100。どちらも期限内なのに、なぜ 2 回目だけ失敗するでしょうか。次に `TestIdentityPolicy` の時刻 60 と 100 を比較します。100 では両期限に達していますが、`rename` が資格情報を先に検査するため `credential-rejected` になります。

RBAC はロールと操作の対応で判断します。ReBAC は利用者・グループ・特定の文書との関係も判断に使います。例えば編集ロールを持つ人が全ての文書を編集できるとは限りません。本例は単一の編集関係と方針の版番号を使う簡易モデル。Zanzibar の分散認可やグラフ探索を実装したものではありません。

```sh
go test -count=1 -v -run '^TestStaleSharingGrant$'
# Expected output: TestStaleSharingGrant ... PASS
```

1. Alice に共有された文書を Budget に変更。キャッシュには編集関係と版 1 が残ります。
2. 管理者が共有を取り消し、方針の版を 2 へ更新します。資格情報は同じままです。
3. 再度変更すると、版の不一致によってキャッシュが更新され、拒否されます。文書は Budget のままです。

実装は逐次かつ常に最新の版を取得できる前提です。分散環境では読み取りと書き込みの整合性、無効化の配送、障害時の方針、有効期限を設計・検証する必要があります。重要な更新では権限の鮮度を確認できないなら拒否し、安易に古い許可へ戻さない設計を検討します。

### ✅ チェックポイント

- [ ] アクセストークンを失効させずに共有だけ削除した場合、どの関係を確認すればよいですか？（対象文書の最新の許可関係です。）

### STEP 3: ルート CA の更新順序を実験する

[証明書コード](assets/security_identity_trust/trust_rotation_test.go) は Go の crypto/x509 で架空のルート A と B を生成し、それぞれ中間 CA、文書サービス用証明書を発行します。実際の証明書署名を検証しますが TLS サーバーは起動しません。時刻は固定し、OS の信頼ストアには触れません。

まず表の A/B の結果を予想して実行します。

```sh
go test -count=1 -v -run '^TestTrustRotation$'
# Expected output: before/A, before/B, overlap/A, overlap/B, after/A, after/B ... PASS
```

| クライアントの信頼するルート | A 発行の証明書 | B 発行の証明書 |
| ---------------------------- | -------------- | -------------- |
| A のみ                       | 許可           | 拒否           |
| A と B                       | 許可           | 許可           |
| B のみ                       | 拒否           | 許可           |

予定更新では信頼束を先に配布し、夜間ジョブや災害復旧環境を含めて新証明書への接続を確認し、退役を判断します。漏えいした古い鍵を信頼し続ける手順ではありません。名前不一致、中間 CA 欠落、有効期間外も拒否されます。信頼するルートや期待する接続名は証明書の自己申告から決めず、利用側が持ちます。Go の証明書検証単体は失効確認、TLS ハンドシェイクでの鍵所持の証明、業務認可を保証しません。

一時コピーで信頼束の配布順序を変更します。新しい仕様は「before 時点で A と B の双方を信頼する」。まず before/B の期待値だけを変更し、旧設定のままでは拒否されることを確認します。

```sh
lab=$(mktemp -d)
sed '/"before\/B"/s/"unknown authority"/"ok"/' trust_rotation_test.go > "$lab/trust_rotation_test.go"
(cd "$lab" && go test -count=1 -run '^TestTrustRotation$/^before$/^B$' trust_rotation_test.go) > "$lab/red.log" 2>&1
# Expected output: nothing on screen; Go test exits nonzero.
grep -F 'got "unknown authority"; want "ok"' "$lab/red.log"
# Expected output: the expected authority mismatch (not a compilation error).
```

次に before/A と before/B が共通に使う beforeRoots を A と B に変更し、すべてのテストを実行します。元ファイルは変更しません。

```sh
sed 's/beforeRoots := labPool(a.root)/beforeRoots := labPool(a.root, b.root)/' "$lab/trust_rotation_test.go" > "$lab/new.go"
mv "$lab/new.go" "$lab/trust_rotation_test.go"
(cd "$lab" && go test -count=1 -v trust_rotation_test.go)
# Expected output: all nine TestTrustRotation cases PASS.
```

### ✅ チェックポイント

- [ ] 最初に赤になった理由は？（期待値では B を信頼しているが、旧設定の信頼束には B が含まれないため。）
- [ ] CA B を信頼していてもサーバー名が違う場合に接続してはいけない理由を説明できますか？

### STEP 4: 保存データと鍵の退役を結び付ける

[保存契約コード](assets/security_identity_trust/storage_test.go) は実際の AES-GCM を使います。ランダムな nonce（同じ鍵での再利用を避ける入力）は標準ライブラリに任せ、AAD（暗号化せず完全性を保護する付加データ）に信頼できるテナント・文書 ID を含めます。復号時の認証に失敗したら現在値を変えません。本例のメモリ上の鍵、暗号文、AAD は教材用です。

Go の [NewGCMWithRandomNonce](https://pkg.go.dev/crypto/cipher#NewGCMWithRandomNonce) は 12 バイトの nonce を暗号文に付け、16 バイトの認証タグと合わせて 28 バイト増やします。同一鍵での暗号化は最大 2^32 メッセージという API の制約を守る必要があります。本番では全ワーカーを含めた鍵ごとの利用量を管理し、上限より十分早く更新します。

```sh
go test -count=1 -v -run '^TestStorage'
# Expected output: TestStorageContract ... PASS; TestStorageKeyRetirement ... PASS
make test
# Expected output: all tests PASS
```

鍵 v2 で新規保存しても古いバックアップは v1 に依存します。TestStorageKeyRetirement は v1 と v2 の読取りが可能なことと、v1 を鍵参照表から外したら旧版を復元できないことを確認します。参照表からの削除は物理的な安全消去ではありません。

| 管理対象         | 更新完了の条件                                                                                                                                            |
| ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| 外部 API 用キー  | 保管サービスに新しい版を登録するだけでは失効しない。発行元でも旧資格情報が無効になったことを確認                                                          |
| 暗号鍵           | 保存中のバックアップも含めて旧鍵への依存を数え、隔離復元を確認。廃棄条件を承認する                                                                        |
| パスワード       | 照合専用なら平文復号不要。レコードごとに異なる salt とパスワード向け KDF（例：Argon2id）を使用。salt は秘密ではなく、弱いパスワードを強くするものでもない |
| パスワード保管庫 | 正規利用者が復号できる設計。端末紛失時の復旧、マスターパスワード変更、鍵の保護、追加の秘密の保管を確認                                                    |

PQC（耐量子暗号）への移行も棚卸しから始めます。NIST の 2024 年規格の ML-KEM は鍵確立、ML-DSA/SLH-DSA は署名用です。アルゴリズム名だけでなく鍵の用途・保存形式・ライブラリ・利用相手・保持期間・移行担当・互換性試験を台帳にします。新規格の対応と安全なプロトコルの相互運用は別です。この実習は PQC の性能や安全性を検証していません。

### ✅ チェックポイント

- [ ] v2 で新規書込みできた時点で v1 を廃棄できますか？（旧バックアップがそれに依存する間はできません。意図的に復元不能にする場合は別途承認が必要です。）
- [ ] tenant/document の AAD が変わっても復号を許可するべきですか？（いいえ。本例では保護した文脈に一致しないため拒否します。）

## 学んだこと

- 本人確認、認証強度、資格情報の対象 API、現在の文書関係は異なる検査です。
- キャッシュの整合性は認可の設計に含めます。
- CA の予定更新にはクライアントとの互換期間が必要な場合があります。
- 鍵のローテーションと旧版の廃棄は別の時点です。
- 次の教材：[Zero Trust](zero_trust_ja.md)、[Web Security 防御](web_security_defense_ja.md)、[シークレット管理](secret_management_ja.md)。

## トラブルシューティング

| 症状                                          | 原因と対応                                       |
| --------------------------------------------- | ------------------------------------------------ |
| Go API が未定義                               | Go 1.24+ を確認                                  |
| 変更実験以外で FAIL                           | まず編集していない基準ファイル・実行条件で再検証 |
| 変更実験で unknown authority を受け取って失敗 | 旧設定では B を信頼しないため、期待した RED      |

## クリーンアップ

鍵はテストプロセスの終了で通常の参照がなくなります。証明書ファイル、永続 DB、稼働中サービスはありません。STEP 3 の一時コピーだけを削除します。

```sh
rm "$lab/trust_rotation_test.go" "$lab/red.log"
rmdir "$lab"
# Expected output: no output
```

## 参考資料

- [Kerberos V5 (RFC 4120)](https://www.rfc-editor.org/rfc/rfc4120.html)
- [OpenID Connect Core](https://openid.net/specs/openid-connect-core-1_0.html)
- [OAuth 2.0 Security Best Current Practice (RFC 9700)](https://www.rfc-editor.org/rfc/rfc9700.html)
- [Go crypto/x509](https://pkg.go.dev/crypto/x509#Certificate.Verify)
- [NIST PQC standards announcement](https://csrc.nist.gov/News/2024/postquantum-cryptography-fips-approved)
