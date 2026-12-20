# ブラウザーで Wasm を動かす：CI の所要時間ダッシュボード（2/3）

> **⏱️ 所要時間**: 約 25 分（準備 5 分、実習 20 分）
> **🎯 レベル**: 初級
> **💻 環境**: macOS または Linux、Python 3.9+、モダンブラウザー
>
> **💡 用語集**: [Wasm の import / export](glossary_ja.md#wasm-imports-exports)、[Web オリジン](glossary_ja.md#web-origin)

## ゴール

[第 1 回](wasm_core_ja.md)の Wasm 関数を変えずに、CI（継続的インテグレーション）の所要時間をローカルで確認するダッシュボードを作ります。順に実行するビルドとテストの所要時間を合計し、目安の 10 秒に収まるかを表示します。入力を保存し、再読み込みしても使える範囲を確認します。

```mermaid
flowchart LR
    H["HTTP サーバー"] -->|"duration.wasm"| J["ブラウザーの JavaScript"]
    J -->|"sumSeconds(3, 4)"| W["Wasm インスタンス"]
    W -->|"7"| J
    J -->|"合計と予算の判定"| D["DOM"]
    J <-->|"明示的な保存・復元"| L["localStorage"]
```

## 前提条件

- リポジトリのルートで端末を 2 つ開きます。Python 3.9 以上、Make、curl、最近の Chrome や Firefox を使います。
- 初めてなら Node.js 22 以上と npm を用意し、端末 A で `make -C infra/assets/wasm/core tools` を実行します。第 1 回のビルド済みファイルがあれば省略できます。
- [index.html](assets/wasm/browser/index.html) が入力欄、[host.js](assets/wasm/browser/host.js) が計算と保存をつなぎます。

## 手順

### STEP 1: HTTP でモジュールを配信する

端末 A で次を実行し、サーバーを起動したままにします。配信対象は教材ディレクトリだけで、外部の端末からは接続できません。

```sh
make -C infra/assets/wasm/core build
python3 -m http.server 8765 --bind 127.0.0.1 --directory infra/assets/wasm
# 期待される結果: 127.0.0.1 のポート 8765 で待ち受ける
```

端末 B で、ブラウザーに届くレスポンスを確認します。

```sh
curl -sI http://127.0.0.1:8765/core/build/duration.wasm
# 期待される結果: 200 OK、Content-type: application/wasm
```

同じマシンのブラウザーで [http://127.0.0.1:8765/browser/](http://127.0.0.1:8765/browser/) を開きます。このページの JS は HTTP レスポンスを `WebAssembly.instantiateStreaming(response, {})` に渡します。エンジンはダウンロード中からコンパイルを開始でき、成功するとコンパイル済みの `module` と、それを実体化した `instance` が返ります。公開関数は `instance.exports` から呼べます。拡張子が正しくても、サーバーが正しい MIME タイプで配信していなければ使えません。

### ✅ チェックポイント

- [ ] `Ready · imports: 0 · export: sumSeconds` が表示された。
- [ ] 空の `{}` でよいのはなぜか？（ヒント：[duration.wat](assets/wasm/core/duration.wat) は数値を足すだけで、ホスト関数を呼びません。）

### STEP 2: 合計を変えずに予算内にする

Test は **4** に固定します。表の上から順に Build と Budget を設定し、毎回 **Calculate** を押します。最後の行では判定だけが変わるでしょうか。

| Build | Budget | Total | Verdict       |
| ----- | ------ | ----- | ------------- |
| 3     | 10     | 7 s   | Within budget |
| 6     | 10     | 10 s  | Within budget |
| 7     | 10     | 11 s  | Over budget   |
| 8     | 10     | 12 s  | Over budget   |
| 8     | 12     | 12 s  | Within budget |

`host.js` の `draw` を見てください。`$` は ID から画面の要素を取り出す関数、`sumSeconds` は `instance.exports.sumSeconds` です。

```js
const budgetSeconds = Number($("limit").value);
const total = sumSeconds(build, test);
$("total").textContent = `${total} s`;
$("budget").textContent =
  total > budgetSeconds ? "Over budget" : "Within budget";
```

Wasm に渡すのは Build と Test だけです。JS が予算を数値に変換して `>` で比較するので、同点なら予算内です。

### ✅ チェックポイント

- [ ] Build に **3.5** を入れると結果が消え、計算できません。`index.html` の `min="0" max="99" step="1"` が整数秒に制限します。
- [ ] Build を **8**、Budget を **10** に戻します。次は入力と判定のどちらが保存されるか調べます。

### STEP 3: 保存、再読み込み、オリジンの違いを観察する

1. **Forget saved inputs** → **Calculate** → **Restore inputs** の順に押します。計算しても `No saved inputs.` のままです。
2. **Save inputs** を押し、Build を **1** に変えて再読み込みします。Budget を **12** にして **Restore inputs** を押すと、Build が **8** に戻り、合計は **12 s**、判定は **Within budget**。保存したのは `[8,4]` だけで、現在の予算で判定し直します。
3. 端末 B で次を実行し、同じブラウザーの別タブで [ポート 8766](http://127.0.0.1:8766/browser/) を開きます。未使用なら **Restore inputs** は `No saved inputs.`。8765 ではまだ復元できます。

```sh
python3 -m http.server 8766 --bind 127.0.0.1 --directory infra/assets/wasm
# 期待される結果: 同じ教材がポート 8766 でも配信される
```

保存先はサーバー上のファイルではありません。ホスト JS がブラウザーの `localStorage` に、キー `workshop.wasm.ci-timing.v1`、文字列値 `[8,4]` を書きます。同じブラウザープロファイルのトップレベルページでは、スキーム・ホスト・ポートが同じなら再読み込み後も利用できます。サイトデータを削除すれば消え、ブラウザーの設定によっては書き込めません。ブラウザーが自動で Wasm のメモリやファイルを永続化しているわけではありません。

### ✅ チェックポイント

- [ ] 元のタブでは **12 秒** を復元でき、別ポートでは同じファイルを配信しても保存内容が見えなかった。
- [ ] このデータを別端末へ持ち出すには？（例：ホストに JSON のダウンロードと選択ファイルからの復元を実装する。本実習はそこまでは行いません。）

## 学んだこと

- Wasm は合計を返し、JS が判定と保存を担当します。予算を変えても Wasm の再ビルドは不要です。
- [第 3 回](wasi_ja.md) では、保存先をブラウザーからファイルに変えます。今度は同じファイルがあるのに読み込めない状況を作ります。

## トラブルシューティング

| 症状                                   | 原因と対処                                                                                                                                    |
| -------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------- |
| `HTTP 404 for duration.wasm`           | 第 1 回のビルドと配信ルートを確認します。HTML をダブルクリックするのではなく上記の HTTP URL を開きます。                                      |
| `needs Content-Type: application/wasm` | 応答ヘッダーを確認し、サーバーの `.wasm` の MIME マッピングを `application/wasm` にします。欠落時に HTML を 200 で返す設定にも注意します。    |
| 再読み込み後に計算結果が出ない         | 自動復元ではありません。同じプロファイル・同じオリジンで **Restore inputs** を押します。ストレージを拒否していても **Calculate** は使えます。 |
| ポートが使用中                         | 空いている 2 つのポートを選び、コマンドと URL の両方を置き換えます。                                                                          |

## クリーンアップ

使用した各オリジンで **Forget saved inputs** を押します。削除対象はこの教材のキーだけです。両方のサーバーをそれぞれ **Ctrl+C** で停止します。中断して再開するなら、ビルド済みファイルを残し、同じポートで再起動して **Restore inputs** を押します。第 1 回のビルド成果物も不要になったら次を実行します。

```sh
make -C infra/assets/wasm/core clean
# 期待される結果: core/build/ の生成物（ローカルに導入したツールを含む）だけを削除する
```

## 参考文献

- [W3C: WebAssembly Web API](https://www.w3.org/TR/wasm-web-api-2/)
- [WHATWG: Web Storage](https://html.spec.whatwg.org/multipage/webstorage.html)
