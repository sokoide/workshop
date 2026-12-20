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

- 第 1 回で `duration.wasm` をビルド済み。まだなら先に第 1 回のツール準備を実施します。
- Python 3.9+、Make、curl、WebAssembly のストリーミング API と Web Storage を使えるブラウザー（例：Chromium 158）。クラウド、アカウントは不要です。
- コマンドはリポジトリのルートから実行します。完成版は [index.html](assets/wasm/browser/index.html) と [host.js](assets/wasm/browser/host.js) です。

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

同じマシンのブラウザーで `http://127.0.0.1:8765/browser/` を開きます。このページの JS は HTTP レスポンスを `WebAssembly.instantiateStreaming(response, {})` に渡します。エンジンはダウンロード中からコンパイルを開始でき、成功するとコンパイル済みの `module` と、それを実体化した `instance` が返ります。公開関数は `instance.exports` から呼べます。拡張子が正しくても、サーバーが正しい MIME タイプで配信していなければ使えません。

### ✅ チェックポイント

- [ ] `Ready · imports: 0 · export: sumSeconds` が表示された。
- [ ] 空の `{}` でよいのはなぜか？（ヒント：[duration.wat](assets/wasm/core/duration.wat) は数値を足すだけで、ホスト関数を呼びません。）

### STEP 2: CI の所要時間を計算し、予算と比較する

**Build (s)** を初期値の **3**、**Test (s)** を **4** のまま **Calculate** を押します。結果は **7 s**（7 秒）で、判定は **Within budget**（予算内）です。Build を **8** に変えると古い結果が消え、再計算すると **12 s**、**Over budget**（予算超過）になります。以下はゲストで行う計算とホストで行う判定の抜粋です。

```js
const { instance } = await WebAssembly.instantiateStreaming(response, {});
const total = instance.exports.sumSeconds(8, 4);
document.querySelector("#total").textContent = `${total} s`;
document.querySelector("#budget").textContent =
  total > budgetSeconds ? "Over budget" : "Within budget";
```

`sumSeconds` の型は `(i32, i32) -> i32`。引数の JS の数値が i32 に変換され、結果が数値として戻ります。Wasm の型だけでは「各ステップの所要時間は 0〜99 秒の整数」という入力条件は表せません。入力検証と DOM の更新はホスト JS と HTML が行い、10 秒の予算もホストが決めます。なお、2 つの所要時間の合計を経過時間とみなせるのは、待ち時間や付帯処理を含まない連続した順次実行だけです。並列実行の経過時間には使えません。

### ✅ チェックポイント

- [ ] **8 秒 + 4 秒 = 12 秒** で予算超過になった。**3.5** を入力すると古い結果が消え、計算できない。
- [ ] 予算を 10 秒から 12 秒に上げるとき、Wasm ファイルは変わるか？（答え：変わらない。同じ 12 秒が予算内になる。）

### STEP 3: 保存、再読み込み、オリジンの違いを観察する

1. **Forget saved inputs**、続いて **Restore inputs** を押すと `No saved inputs.` と表示されます。Build を **8**、Test を **4** にして **Calculate** しても、まだ復元できません。
2. **Save inputs** を押してから Build を **1** に変えます。再読み込みして **Restore inputs** を押してください。最後に編集した 1 でなく保存した 8 が戻り、Wasm が合計 **12 秒** を再計算します。
3. 端末 B で次を実行し、同じブラウザーの新しいタブで `http://127.0.0.1:8766/browser/` を開きます。未使用のオリジンなら **Restore inputs** は `No saved inputs.`。元の 8765 では復元できます。

```sh
python3 -m http.server 8766 --bind 127.0.0.1 --directory infra/assets/wasm
# 期待される結果: 同じ教材がポート 8766 でも配信される
```

保存先はサーバー上のファイルではありません。ホスト JS がブラウザーの `localStorage` に、キー `workshop.wasm.ci-timing.v1`、文字列値 `[8,4]` を書きます。同じブラウザープロファイルのトップレベルページでは、スキーム・ホスト・ポートが同じなら再読み込み後も利用できます。サイトデータを削除すれば消え、ブラウザーの設定によっては書き込めません。ブラウザーが自動で Wasm のメモリやファイルを永続化しているわけではありません。

### ✅ チェックポイント

- [ ] 元のタブでは **12 秒** を復元でき、別ポートでは同じファイルを配信しても保存内容が見えなかった。
- [ ] このデータを別端末へ持ち出すには？（例：ホストに JSON のダウンロードと選択ファイルからの復元を実装する。本実習はそこまでは行いません。）

## 学んだこと

- Wasm は合計を返し、ホストが予算の判定・UI・保存を担当します。2 つの値には同期型の Web Storage で足ります。大量の CI 実行履歴を端末に持つなら、非同期の IndexedDB などを検討します。
- 拡張子 `.wasm` はホストの契約を示しません。例えば Go の `GOOS=js GOARCH=wasm` プログラムは同じ Go リリースの `wasm_exec.js` を使い、通常は `go.importObject` を渡して `go.run(instance)` で起動します。この実習のように `{}` と `sumSeconds` で呼べるとは限りません。
- [第 3 回：WASI](wasi_ja.md)ではブラウザーではなくコマンド用ランタイムをホストにし、明示的に許可したディレクトリを読みます。WASI を使うだけでブラウザーの保存領域にアクセスできるわけではありません。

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
- [Go Wiki: WebAssembly](https://go.dev/wiki/WebAssembly)
