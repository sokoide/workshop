# WebAssembly 実習 1：CI の所要時間を計算する Wasm を作る

> **⏱️ 所要時間**: 約 30 分（準備 5 分、実習 25 分）
> **🎯 レベル**: Beginner
> **💻 環境**: macOS または Linux、Node.js 22 以降、GNU Make、WABT
>
> **💡 用語集**: [WebAssembly](glossary_ja.md#wasm)、[WAT](glossary_ja.md#wat)、[import と export](glossary_ja.md#wasm-imports-exports)

## ゴール

CI の Build が 3 秒、Test が 4 秒。待ち時間なしで順に走れば 7 秒、同時に始めれば 4 秒です。今回は**直列の合計**を WebAssembly（Wasm）で計算します。最後に、同じ計算を 2 ジョブで共有すると合計が混ざるか試しましょう。

## 前提条件

Node.js 22 以上と npm、GNU Make 3.81 以上を使います。リポジトリのルートで始め、以降は同じ端末で進めます。`make tools` は変換ツール WABT 1.0.39 を `build/tools` に入れます（初回はネット接続が必要）。`wat2wasm` と `wasm2wat` があれば省略できます。

## 手順

### STEP 1: まず 7 秒を出す

```sh
cd infra/assets/wasm/core
make tools
make build
node sum.mjs 3 4
# Output: 7
node sum.mjs 6 4
# Output: 10
```

`make build` は人が書くテキスト [duration.wat](assets/wasm/core/duration.wat) を `wat2wasm` でバイナリ `build/duration.wasm` に変換します。関数の全体を見てみましょう。

```wat
(module
  (func (export "sumSeconds") (param $buildSeconds i32) (param $testSeconds i32) (result i32)
    local.get $buildSeconds
    local.get $testSeconds
    i32.add))
```

`param` は引数、`result` は戻り値、`i32` は 32 ビット整数です。`export` で公開した名前を、呼び出し側（ホスト）の [sum.mjs](assets/wasm/core/sum.mjs) で探してください。

```js
const bytes = await readFile("build/duration.wasm");
const { instance } = await WebAssembly.instantiate(bytes, {});
console.log(instance.exports.sumSeconds(...args));
```

`args` はコマンドの数字を変換した配列 `[3, 4]`。`readFile` でバイト列を読み、`instantiate` で実行できる実体（Instance）を作ります。外部に要求する機能（import）がないので第 2 引数は `{}`。`...args` で 2 引数に展開して呼び出します。

### STEP 2: 3 命令を追い、足し算の限界を試す

```sh
od -An -tx1 -N8 build/duration.wasm
# Output: 00 61 73 6d 01 00 00 00
make -s inspect
```

先頭 4 バイトが Wasm の目印、次が形式のバージョン 1 です。`inspect` は `wasm2wat` で逆変換します。引数名は番号に変わっても、値を積む順は同じです。`sumSeconds(3, 4)` の途中の値を置く場所をスタックと呼びます。右端から出し入れします。

| 命令          | 実行後のオペランドスタック | 理由                                     |
| ------------- | -------------------------- | ---------------------------------------- |
| 最初          | `[]`                       | 引数はローカルにあり、まだ積まれていない |
| `local.get 0` | `[3]`                      | 第 1 引数を積む                          |
| `local.get 1` | `[3, 4]`                   | 第 2 引数を積む                          |
| `i32.add`     | `[7]`                      | 2 値を取り出し、和を積む                 |

関数の終わりに残った 7 が JS に戻ります。次の 2 問ではどちらが負になるでしょうか。

```sh
node sum.mjs 255 1
node sum.mjs 2147483647 1
```

### ✅ チェックポイント

- [ ] 256 と −2147483648 が出ましたか？ `i32.add` は下位 32 ビットを残します。後者の `0x80000000` を JS は符号付き整数として受け取ります。

### STEP 3: A、B、A の順に記録する

今度は [pipeline.wat](assets/wasm/core/pipeline.wat) が合計と件数を記憶します。[observe.mjs](assets/wasm/core/observe.mjs) の最後の A は 7 と 9 のどちらになるでしょうか。

```js
import { openJob } from "./pipeline.mjs";

const a = await openJob((n) => console.log("A:", n));
const b = await openJob((n) => console.log("B:", n));
a.addStageSeconds(3);
b.addStageSeconds(2);
a.addStageSeconds(4);
console.log("A average:", a.averageStageSeconds());
```

```sh
node observe.mjs
# Output:
# A: 3
# B: 2
# A: 7
# A average: 3
```

[pipeline.mjs](assets/wasm/core/pipeline.mjs) は `compile(bytes)` でコード（Module）を一度だけ作り、`openJob` ごとに `instantiate` します。各 Instance の `$elapsed` と `$count` は 0 から始まるので、A は 3 + 4。`i32.div_u` は符号なし整数の割り算で、7 ÷ 2 の商は 3 です。

JS → Wasm は export の `addStageSeconds`、Wasm → JS は import の `host.onElapsed`。Wasm が合計を渡し、JS のコールバックがジョブ名を付けて表示します。

**試してみよう**　`observe.mjs` の `b.addStageSeconds(2)` を `a.addStageSeconds(2)` に変えて `node observe.mjs` を再実行します。A の通知は 3、5、9。平均が変わらない理由は 9 ÷ 3 も 3 だからです。次のテスト前に `b` に戻します。

### STEP 4: 壊れたのはいつ？

```sh
make -s test
# 出力例（最終行）: bad-stack.wat: rejected (type mismatch)
cat build/bad-stack.log
# 出力例（抜粋）: type mismatch in i32.add
```

[テスト](assets/wasm/core/test.mjs) と Makefile が次の 3 種類のエラーを確認します。エラー名が表示され、`make` が正常終了すれば成功です。

| 段階           | この実習での例                                                                        | 観察される結果                                                                                               |
| -------------- | ------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| 検証           | [bad-stack.wat](assets/wasm/core/bad-stack.wat) で `i32` と `f32` を `i32.add` に渡す | WABT が型不一致を報告。実行まで進まない                                                                      |
| インスタンス化 | 有効な pipeline の import に `{ host: {} }` を渡す                                    | 必要な関数がなく、JS は `LinkError` を返す                                                                   |
| 実行           | 有効な関数で合計秒数を計測済みステージ数で整数除算する                                | ジョブ A の平均は整数で 3 秒。計測結果がまだないジョブでは 0 除算でトラップし、JS では `RuntimeError` になる |

### ✅ チェックポイント

- [ ] 型が正しいコードでも、データに応じて実行中にトラップする理由を説明できる。
- [ ] 計測結果がない場合の扱いを変えるなら？　たとえばホストで「計測データなし」を表示して関数を呼ばない。検証器は業務ルールまでは検査しない。

### 発展: 同じ加算を CPU で読む

ここからは読み物です。Wasm のスタックは値の流れを表し、実行時の置き場所はエンジンが決めます。次の抜粋では 7 がどのレジスタに残るか追ってください。

**x86-64（GNU as の Intel 構文、宛先が先）**: `EAX` と `ECX` は 32 ビット。この例では `EAX` に結果の 7 が残る。

```asm
.intel_syntax noprefix
mov eax, 3
mov ecx, 4
add eax, ecx
```

**68000（GNU as の Motorola 風構文、ソースが先）**: `MOVEQ` は符号付き 8 ビットの即値を 32 ビットに符号拡張する。`ADD.L` の `.L` は 32 ビットを表し、結果の 7 は `D0` に残る。

```asm
moveq #3,%d0
moveq #4,%d1
add.l %d1,%d0
```

**6502（ca65 構文）**: `ADC` は 8 ビットのアキュムレーター `A` に、もう一方の値とキャリーフラグ `C` を足す。`CLD` で 2 進演算にし、`CLC` で入力のキャリーを 0 にする。結果は `A = $07`、`C = 0`。

```asm
cld
lda #$03
clc
adc #$04
```

次に入力を 255 と 1 に変える。Wasm の `i32`、x86-64 の `EAX`、68000 の `D0` なら 256 はそのまま入る（68000 で 255 をロードするには `move.l #255,%d0` を使う）。6502 の 1 バイトだけでは `A = $00`、`C = 1` になる。2 バイトで結果を保持するには、下位バイトのキャリーを上位バイトの加算に渡す。ここでは下位バイトを `X` に控える。`TAX` と `LDA` は `C` を変えない。

```asm
cld
clc
lda #$ff
adc #$01
tax
lda #$00
adc #$00
```

`A:X = $01:$00` で 256 です。`TAX` の後に `CLC` を挟むと上位に渡す 1 が消え、結果は 0。Wasm の `i32.add` はキャリーフラグを公開しません。実際にレジスタを使うなら [8086 実習](../software/8086_ja.md) へ。

## 学んだこと

- `local.get` が値を積み、`i32.add` が 2 つ取り出して和を積みます。今回は整数だけなので [線形メモリ](glossary_ja.md#wasm-linear-memory) は使いません。
- Module はコード、Instance は実行時の状態を持ちます。JS が export を呼び、Wasm は import で渡された関数を呼び返します。
- 次は `build/duration.wasm` を残したまま、[ブラウザーで同じ Wasm を動かします](wasm_browser_ja.md)。新しい端末をリポジトリのルートで開いてください。

## トラブルシューティング

| 症状                                         | 原因と対処                                                                             |
| -------------------------------------------- | -------------------------------------------------------------------------------------- |
| `wat2wasm: No such file or directory`        | WABT が見つからない。このディレクトリで `make tools` を実行してから再度 `make build`。 |
| Node.js で `ENOENT`                          | `build/*.wasm` がまだない。`make build` してから `node observe.mjs`。                  |
| 逆変換で `$buildSeconds` ではなく `0` が出る | 名前の保存は実行の要件ではない。引数の順番と命令を比較する。                           |

## クリーンアップ

続きの実習を終えたら、このディレクトリで実行する。生成物と実習用にインストールした WABT だけを削除する。

```sh
make clean
# 期待される結果: build/ がなくなる。WAT と JS のソースは残る。
```

## 参考文献

- [WebAssembly Core Specification](https://webassembly.github.io/spec/core/)
- [W3C: WebAssembly JavaScript Interface](https://www.w3.org/TR/wasm-js-api-2/)
- [WebAssembly Binary Toolkit (WABT)](https://github.com/WebAssembly/wabt)
- [Intel: ADD](https://www.intel.com/content/www/us/en/developer/articles/technical/intel-sdm.html)、[Motorola: MOVEQ / ADD](https://www.nxp.com/docs/en/reference-manual/M68000PRM.pdf)、[MOS Technology: ADC / CLC / CLD](https://www.bitsavers.org/components/mosTechnology/6500-50A_MCS6500pgmManJan76.pdf)
