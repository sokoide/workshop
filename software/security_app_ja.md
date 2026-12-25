# Software Security 1：文書サービスの約束をテストで守る

> **⏱️ 所要時間**: 約 40 分（読解・準備 10 分 + 実習 30 分）
> **🎯 レベル**: 中級
> **💻 環境**: macOS / Linux、Go 1.22.0+
>
> **💡 用語集**: [セキュリティ](../infra/glossary_ja.md#security)、[Web オリジン](../infra/glossary_ja.md#web-origin)

## ゴール

Alice は予算案を編集できる。Bob は閲覧できるが編集できない。別テナントにも**同じ ID の文書**がある。正しいデータを送っただけでは更新を許可できない。業務上の不変条件を定義し、HTTP の境界で守り、応答と全ての文書の状態をテストしよう。

```mermaid
flowchart LR
    U["ブラウザ（模擬リクエスト）"] --> H["HTTP 境界：Origin、セッション、入力"]
    H --> A["テナント・操作の認可"]
    A --> D["メモリ上の文書"]
    D --> R["HTML 出力・応答ヘッダー"]
    A --> L["最小限の更新監査"]
```

図は役割を示しており、処理順序そのものではない。この実装では、セッションと文書への権限を確認してから更新用の本文を解析する。文書更新はブラウザの Origin と CSRF に関する契約も満たす必要がある。

## 前提条件

- Go 1.22.0 以上とリポジトリルートのターミナル。Make は任意。
- Go の map とテストを読めること。ブラウザ、コンテナ、サービスのアカウント、通信やクラウド費用は不要。
- **ローカル専用**の完成済み参考実装を使う。`httptest` で本物の Go HTTP ハンドラーを呼び出すが、待受ソケットは開かない。固定のセッション値と CSRF 値は架空のテスト用データで、本番用の秘密ではない。TLS、実ログイン、Cookie 発行、ブラウザでの強制、永続化、分散整合性は検証しない。

## 手順

### STEP 1: コードを変更する前に脅威モデルを書く

資産（文書内容と編集権限）、主体（閲覧者、編集者、未ログインの利用者）、信頼境界（クライアント→ハンドラー、ハンドラー→状態、状態→表示形式）を特定する。最初に、コードとは独立して契約を決める。

| リクエスト                                               | 契約                                     |
| -------------------------------------------------------- | ---------------------------------------- |
| 未ログインの更新                                         | 401、両方の文書を変えない                |
| 閲覧者の更新または別テナントへのアクセス                 | 403、拒否時は両方の文書を変えない        |
| 編集者だがタイトルの入力形式が不正                       | 400、両方の文書を変えない                |
| 編集者かつ正しいタイトル                                 | 204、指定文書のみ変更する                |
| 文字としてのマークアップを含む文書名を権限のある人が読む | 200、HTML タグではなくテキストとして表す |

完成コードの [app.go](assets/security_app/app.go) で判定経路を追ってみよう。初期状態は `blue/d1 = Budget` と `green/d1 = Plan`。Alice の模擬セッションは blue の編集者、Bob は blue の閲覧者。

独立した作業用コピーを作る。以降は同じシェルで操作し、中断するなら表示されたディレクトリを控える。リポジトリの原本には手を加えない。

```bash
lab_dir=$(mktemp -d "${TMPDIR:-/tmp}/workshop-security-app.XXXXXX")
cp -R software/assets/security_app/. "$lab_dir/"
cd "$lab_dir"
printf 'Lab: %s\n' "$lab_dir"
go test -run 'TestAuthenticationAndAuthorization|TestUpdateAndEscaping' -v
# 期待される出力 (Expected output): TestAuthenticationAndAuthorization
# （5 個のサブテストを含む）と TestUpdateAndEscaping が PASS。末尾に PASS と ok。
```

`other-tenant` と `other-tenant-missing` を比較します。Alice が green の d1 と存在しない文書を指定しても、どちらも 403 です。`ServeHTTP` は所属を確認してから文書を検索するためです。同じ Alice でも blue の存在しない文書は 404 です。拒否時は `assertUnchanged` が文書マップ全体を初期値と比較し、意図しない新規作成も検出します。

### ✅ チェックポイント

- [ ] ログインできた利用者に 403 を返すことがあるのはなぜか。ヒント：誰かを認証することと、資源への操作を許すことは別。
- [ ] 文書キーを単なる `d1` でなくペアにする理由は？　答え：別テナントの同じ ID が同じ状態を指してはならない。

### STEP 2: 入力と出力の契約を追う

更新は JSON プロパティをただ一つ受け付ける。名前は `title`、値は空でない文字列で最大 40 Unicode コードポイント。シリアライズされた本文には別に 1024 バイトの上限がある。TestBodyBoundary は同じ有効な JSON に空白を足して、ちょうど 1024 バイトを許可し 1025 バイトを拒否する。一般的な構造体への JSON デコードは既定で重複プロパティを受理する場合があるので、この実装はプロパティ一つと入力末尾を明示的に要求する。不正な生 UTF-8 も拒否する。エスケープ表現の Unicode は Go の JSON デコーダーの規則で扱い、Unicode 正規化や見た目の一文字（書記素）の数え上げは行わない。

```bash
go test -run 'TestRequestBoundary|TestTitleBoundary|TestBodyBoundary|TestUpdateAndEscaping' -v
# 期待される出力 (Expected output): RequestBoundary のサブテスト 10 個、
# TitleBoundary、BodyBoundary と UpdateAndEscaping が PASS。
```

[app_test.go](assets/security_app/app_test.go) の各ケースを読む。HTTP ステータスだけでなく文書の状態を検証していることに注目しよう。`R&D <review>` は与えられた値のまま保存する。HTML 表示には `html/template` を使い、`R&amp;D &lt;review&gt;` を含むテキストを応答にする。タイトルはデータであって、テンプレートではない。

### ✅ チェックポイント

- [ ] 猫を 40 個、41 個入力した場合の結果は？　答え：40 個は成功、41 個は拒否。1024 バイトの上限は本文処理を独立に制限する。
- [ ] HTML エスケープ済み文字列を保存する方法が一般解でない理由は？　ヒント：HTML、JSON、CSV は同じ値でも異なる表現を要求する。

### STEP 3: ブラウザのポリシーと資源の認可を分離する

**予想**　ポータルから Bob が blue/d1 を更新します。先に送る OPTIONS と、続く PATCH はそれぞれ成功するでしょうか。

許可する HTTPS オリジンを `docs.example.test` と `portal.example.test` の二つに限定する。どちらも架空のアドレスでサーバーを用意しない。ハンドラーは許可済み Origin に限り CORS の応答を許可する。プリフライトはブラウザのリクエスト方針を確認するもので、ログインしていなくても成功することがある。文書編集の認可ではない。

更新にはさらに、許可済み Origin と、認証済みセッションに対応した CSRF ヘッダーが必要。本実習のブラウザ専用契約では Origin の省略も拒否する。非ブラウザクライアントには別途認証経路を設計する。CORS は利用者の権限を付与せず、Origin だけでは任意の HTTP クライアントを認証できない。

```bash
go test -run 'TestOriginAndCSRF|TestPreflight|TestAuditMinimization' -v
# 期待される出力 (Expected output): 全 4 テストと OriginAndCSRF のサブテスト 6 個が PASS。
```

```text
OPTIONS 204, events=0
PATCH 403, events=[{denied bob}], both documents unchanged
```

`TestPreflightThenViewerPatch` の最初の 204 は送信予定のメソッドとヘッダーを許可した結果です。次の要求では Cookie で Bob を特定し、閲覧者なので更新を拒否します。監査記録が 1 件増えても文書は変化しません。テストはハンドラーを 2 回呼び、実ブラウザは使いません。

許可された HTML 応答のヘッダーに注目する。制限的な CSP、`nosniff`、`no-store` は出力エンコードとは別の層。更新監査は架空の主体と結果だけを保存し、タイトル、任意の URL、資格情報は記録しない。本番では安全な資源 ID、時刻、相関 ID、ログの保護と保持期間、誰が閲覧できるかも決める。

### ✅ チェックポイント

- [ ] プリフライトは成功したのに Bob の更新は 403。矛盾する？　いいえ、ブラウザの通信方針と資源へのアクセス許可は別の問い。
- [ ] 未確認の範囲は？　答え：実ブラウザでの強制、Cookie 属性、Cookie・CSRF の発行、実認証。この実習はハンドラーの判断と応答ヘッダーを検証する。

### STEP 4: Red-Green TDD で要求を変える

製品担当者が最大 40 個ではなく 41 コードポイントに変えたいと言った。1024 バイト上限は維持する。まず作業用コピーの `app_test.go` で、コードとは独立したテストの期待値を変更する。

- `TestTitleBoundary` の許可する個数を 40 から 41 にし、診断メッセージも変更する。
- `TestRequestBoundary` の `length` ケースで、拒否すべき個数を 41 から 42 にする。

この時点では実装を変更しない。

```bash
go test -run 'TestTitleBoundary|TestRequestBoundary|TestBodyBoundary' -v
# 期待される出力 (Expected output): TestTitleBoundary FAIL（400）、RequestBoundary と BodyBoundary は PASS。
```

次に `app.go` の `maxTitleRunes` を 40 から 41 に変更し、再実行する。

```bash
go test -v ./...
# 期待される出力 (Expected output): 9 件のトップレベルテストとそのサブテストが PASS。
go test -race ./...
# 期待される出力 (Expected output): ok。実行された経路でデータ競合報告なし。
go vet ./...
# 期待される出力 (Expected output): 診断メッセージなし。
```

認可、本文上限、出力エンコード、変更ルールは変わっていない。テストの期待個数は実装定数から導出しない。中断後は控えておいた作業ディレクトリへ戻り、最後のチェックポイントを再実行する。リポジトリの原本は当初の 40 コードポイントの仕様を維持している。

### ✅ チェックポイント

- [ ] 実装変更前に失敗、変更後に成功したことを実際に確認する。
- [ ] 許可する最大値のテストだけを変えれば十分でない理由は？　新しい上限の直後の拒否も確認する必要がある。

## 学んだこと

- 業務上のセキュリティ不変条件を、独立した正常・拒否テストにする。
- 主体、テナント、操作の権限を区別し、拒否時は文書を変えない。
- バイト数・文字数の制限を別々に課し、出力の文脈に応じてエンコードする。
- ブラウザの応答ヘッダー、CSRF ポリシー、監査の最小化を別の対策として扱う。
- 言語・API レベルの防御は [セキュアコーディング](secure_coding_ja.md)、ブラウザを扱う発展教材は [Web セキュリティ防御編](../infra/web_security_defense_ja.md)（別の前提条件あり）へ。

## トラブルシューティング

| 症状                         | 原因・対応                                                               |
| ---------------------------- | ------------------------------------------------------------------------ |
| Go モジュールが見つからない  | 表示された、`go.mod` のある作業ディレクトリで実行する。                  |
| 初回の実行が遅い             | 初回は標準ライブラリをコンパイルする場合がある。外部モジュールは不要。   |
| 変更後も境界テストが失敗する | 変更した個数が意図どおりか、実装が 41 になったか確認する。               |
| race detector が使えない     | 対応ホストとコンパイラが必要。通常のテストを行い、未確認として記録する。 |

## クリーンアップ

ポート、コンテナ、クラウド資源は作成していない。作業ディレクトリから出て、STEP 1 で表示されたパスを確認してから、そのコピーだけを削除する。

```bash
printf '%s\n' "$lab_dir"
cd ..
# 使い捨ての workshop-security-app ディレクトリであることを確認してから実行:
rm -r -- "$lab_dir"
```

## 参考資料

- [Go html/template](https://pkg.go.dev/html/template)
- [Go net/http/httptest](https://pkg.go.dev/net/http/httptest)
- [OWASP Input Validation Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Input_Validation_Cheat_Sheet.html)
- [OWASP CSRF Prevention Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Cross-Site_Request_Forgery_Prevention_Cheat_Sheet.html)
- [OWASP Authorization Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html)
- [MDN CORS](https://developer.mozilla.org/en-US/docs/Web/HTTP/Guides/CORS)
