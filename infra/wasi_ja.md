# WebAssembly 3/3：WASI コマンドで CI の所要時間を保存する

> **⏱️ 所要時間**: 約 20 分（ビルド 5 分、実験 15 分）
> **🎯 レベル**: 中級
> **💻 環境**: macOS または Linux（WSL2 でも可）、Go 1.21 以上、Node.js 22 以上、Make 3.81 以上
>
> **💡 用語集**: [Wasm](glossary_ja.md#wasm)、[WASI](glossary_ja.md#wasi)、[preopen](glossary_ja.md#wasi-preopen)

## ゴール

CI の Build が 3 秒、Test が 4 秒。直列の合計 7 秒をファイルに保存します。`cat` で読めるのに、保存したプログラム自身が読み込めないのはなぜでしょうか。起動オプションを 1 つ変えて確かめます。

```mermaid
flowchart LR
    Guest["Go ゲスト: /timings/last.txt"] -->|WASI Preview 1 のファイル操作| Host["Node ホスト: preopens"]
    Host -->|対応づけなし| Error["読み込み失敗"]
    Host -->|/timings を対応づけ| File["ホストのファイル: build/timings/last.txt"]
```

## 前提条件

- リポジトリのルートから開始し、すべての手順を同じ POSIX シェルで実行します。
- Go 1.21 以降が本教材のコンパイルターゲットに対応します。WASI ランタイムには Node.js 22 以降の標準機能を使います。npm モジュール、コンテナ、Wasmtime のインストール、クラウドアカウントは不要です。
- 背景となる教材は[第 1 回：Wasm の基礎](wasm_core_ja.md)と[第 2 回：ブラウザ](wasm_browser_ja.md)です。前章の生成物は使いません。今回はブラウザから呼ぶ関数ではなく、標準入出力を使う**コマンド**をビルドします。

## 実習ステップ

### STEP 1: 標準入力だけで 7 秒を出す

```sh
cd infra/assets/wasm/wasi
make
printf '3 4\n' | node host.mjs sum
# Output: 7
printf '0 4\n' | node host.mjs sum
# Output: 4
```

`make` は `GOOS=wasip1 GOARCH=wasm` で [main.go](assets/wasm/wasi/main.go) を WASI Preview 1 向けにビルドします。第 1 回と同名の `duration.wasm` ですが、こちらは Go 製の別のコマンドです。

1. `printf` が 2 つの整数を標準入力に送ります。各 0〜65535 秒、入力全体で 128 バイトまでです。
2. Node.js の [host.mjs](assets/wasm/wasi/host.mjs) が `wasi.getImportObject()` で入出力関数を渡し、`wasi.start(instance)` でゲストを起動します。
3. Go の `readTotal` が合計し、`sum` は標準出力へ書きます。`ExperimentalWarning` は Node.js の標準エラー出力です。

### ✅ チェックポイント

- [ ] 入力だけで結果が変わりました。ファイルを渡さずに計算できます。では `save` もできるでしょうか。

### STEP 2: ファイルが書けない理由を探す

```sh
mkdir -p build/timings
printf '3 4\n' | node host.mjs save || printf 'exit=%s\n' "$?"
# Output: cannot save /timings/last.txt: ... exit=1
printf '3 4\n' | node host.mjs --timings save
# Output: 7
cat build/timings/last.txt
# Output: 7
```

ディレクトリは最初から存在します。違いは教材のホストが `--timings` を受け取ったときだけ、起動時にディレクトリをゲストに渡すことです。これを **preopen** と呼びます。

```js
preopens: withTimings ? { "/timings": resolve("build/timings") } : {},
```

Go の `os.WriteFile` が使う `/timings/last.txt` は、ホストでは `build/timings/last.txt` です。`save` は毎回このファイルを上書きします。実習専用のディレクトリを使ってください。

### ✅ チェックポイント

- [ ] 次は `sum` で 10 秒を出します。その後 `load` が返すのは 7 と 10 のどちらでしょうか。

### STEP 3: ディレクトリを渡さない場合と渡す場合を比較する

```sh
printf '6 4\n' | node host.mjs sum
# Output: 10
node host.mjs load || printf 'exit=%s\n' "$?"
# 期待される結果: cannot load /timings/last.txt: ... に続いて exit=1
node host.mjs --timings load
# 期待される結果: 7
make test
# 期待される結果（最終行）: PASS: stdin, save, preopen off/on, and reload in a fresh instance
```

`node` を呼ぶたびに、新しいインスタンスが起動します。最初の `load` は、**ホストにファイルがあるのに**失敗します。2 回目はホストがディレクトリを再び渡したので、同じファイルを読めます。テストは別の一時ディレクトリでこの比較を再現し、手元の保存データを変更しません。

### ✅ チェックポイント

- [ ] 最初の `load` を成功させるには、再ビルド、別ファイルの作成、ディレクトリを渡すことのどれが必要ですか？　ファイルの存在と、ゲストからそのファイルを指定できることを区別して説明しましょう。

## 学んだこと

- `sum` は表示だけ、`save` は保存もします。最後に保存した 7 はホストのファイルに残り、新しい Instance でも同じ対応づけで読めます。
- [ブラウザー版](wasm_browser_ja.md) は入力 2 つをオリジン別に保存し、今回は合計だけをファイルに保存します。どちらも保存先を用意するのはホストです。
- Go の `wasip1` は WASI Preview 1 の関数を要求します。信頼できる教材だけを実行してください。`node:wasi` は未知のコードを安全に隔離する用途には使えません。

## トラブルシューティング

| 症状                                                  | 確認すること                                                                                                                                          |
| ----------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| `ExperimentalWarning` の後に `7` が出る               | 警告は Node API に関する標準エラー出力です。所要時間は標準出力に出ています。                                                                          |
| `--timings load` でも読めない                         | 教材ディレクトリから実行し、`build/timings` の作成と STEP 2 の `save` を確認してください。`--timings` は `load` の**前**に指定します。                |
| ディレクトリを渡さないと `Bad file number` などが出る | ゲストにディレクトリを渡していません。エラーの詳細はホストにより異なります。終了コードが 0 以外になり、ディレクトリを渡すと成功することを確認します。 |

## 片付け

```sh
make clean
rmdir build/timings build
# 期待される結果: 生成した duration.wasm と練習用の保存データを削除。停止するサービスはありません
```

`rmdir` は空でないディレクトリを削除しないため、追加で置いたファイルは残ります。

## 参考文献

- [Go 公式：WASI サポートと wasip1 ターゲット](https://go.dev/blog/wasi)
- [Node.js 公式：WASI、preopen、実装上の注意](https://nodejs.org/api/wasi.html)
- [WASI 公式：バージョンとモジュール／コンポーネントの違い](https://wasi.dev/releases)
