# WebAssembly 実習 1：CI の所要時間を計算する Wasm を作る

> **⏱️ 所要時間**: 約 30 分（準備 5 分、実習 25 分）
> **🎯 レベル**: Beginner
> **💻 環境**: macOS または Linux、Node.js 22 以降、GNU Make、WABT
>
> **💡 用語集**: [WebAssembly](glossary_ja.md#wasm)、[WAT](glossary_ja.md#wat)、[import と export](glossary_ja.md#wasm-imports-exports)

## ゴール

CI の Build が 3 秒、Test が 4 秒。この足し算を Wasm に任せ、Node.js で 7 秒と表示する。次の実習では**同じバイナリ**をブラウザーに渡す。7 秒はステージが直列で、待ち時間がない場合の経過時間。たとえば同時に開始した並列ステージなら経過時間は 4 秒で、7 秒とはならない。

WebAssembly と Wasm は同じもの。WAT はモジュールを人が読める形で書くテキスト形式で、`.wasm` はそのバイナリ形式。WASI は別の層で、今回の足し算には不要だ。

```mermaid
flowchart LR
    A["duration.wat"] -->|wat2wasm| B["duration.wasm"]
    B -->|エンジンが検証・コンパイル| C["Module"]
    C -->|インスタンス化| D["Instance"]
    E["Node.js ホスト"] -->|"exports.sumSeconds(3, 4)"| D
    D -->|"7"| E
```

## 前提条件

- ターミナルを 1 つ開く。最初のコマンドだけリポジトリのルートから、以降は同じシェルの `infra/assets/wasm/core` から実行する。
- Node.js 22 以降と付属の npm、GNU Make 3.81 以降。WABT の `wat2wasm` と `wasm2wat` がなければ、実習用に 1.0.39 をローカル導入する。初回ダウンロード時のみネットワークが必要。管理者権限、クラウド料金、前提となる実習はない。

## 手順

### STEP 1: WAT をバイナリにし、足し算を追う

```sh
cd infra/assets/wasm/core
make tools                 # WABT が PATH にあれば省略可
make build
od -An -tx1 -N8 build/duration.wasm
# 出力: 00 61 73 6d 01 00 00 00
make -s inspect
# 出力例（抜粋）: local.get 0、local.get 1、i32.add、(export "sumSeconds" (func 0))
```

最初の 4 バイトが Wasm のマジックナンバー、次の 4 バイトがこのバイナリ形式のバージョン 1。これは WASI のバージョンではない。`inspect` は逆変換の `wasm2wat` を使う。引数名やコメントが消えても命令の意味は変わらない。

[duration.wat（全コード）](assets/wasm/core/duration.wat) の引数も戻り値も 32 ビット整数。たとえば `sumSeconds(3, 4)` の命令を、右端が一番上のスタックとして読む。

| 命令          | 実行後のオペランドスタック | 理由                                     |
| ------------- | -------------------------- | ---------------------------------------- |
| 最初          | `[]`                       | 引数はローカルにあり、まだ積まれていない |
| `local.get 0` | `[3]`                      | 第 1 引数を積む                          |
| `local.get 1` | `[3, 4]`                   | 第 2 引数を積む                          |
| `i32.add`     | `[7]`                      | 2 値を取り出し、和を積む                 |

### ✅ チェックポイント

- [ ] バイナリの先頭と逆変換した命令を確認した。
- [ ] JS で計算すると 2147483648 になる `2147483647 + 1` は、この export ではどう見えるか？　ヒント：`i32.add` は下位 32 ビットを残し、JS に返る `i32` は符号付き整数として見える（−2147483648）。

### STEP 2: 同じ加算を x86-64・68000・6502 と比べる

命令数を競うのではなく、**入力・結果・繰り上がりがどこにあるか**を追う。STEP 1 の WAT は引数をローカルから取り出して、型付きのオペランドスタックに積む。以下の 3 つも 3 + 4 を計算するが、レジスタの使い方が異なる。説明用の抜粋で、関数の呼び出しや戻り、出力は含まない。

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

これで `A:X = $01:$00`、つまり 256。32 ビットなら下位から 4 バイトについて同じ加算を繰り返し、結果を RAM などに置く。`i32.add` は同じ幅の加算を 1 命令で表し、CPU のような算術フラグを Wasm の命令からは直接読めない。

WAT のオペランドスタックは**検証・実行モデル**。命令ごとに RAM を触ることを意味せず、エンジンは値をネイティブのレジスタに置ける。6502 の `JSR` が戻り番地を置くハードウェアスタックとは用途が違い、上の `ADC` はそのスタックを使わない。これらのアセンブリの入力・出力レジスタは説明のための選択。実際の関数では、呼び出し側と ABI（引数・戻り値や保存すべきレジスタの約束）を合わせる。Wasm 版はここでは `sumSeconds(i32, i32) -> i32` を export して JS との境界を定義している。

Wasm 側の 32 ビットの結果は、その場で確かめられる。

```sh
node --input-type=module -e '
  import { readFileSync } from "node:fs";
  const { instance } = await WebAssembly.instantiate(readFileSync("build/duration.wasm"), {});
  console.log(instance.exports.sumSeconds(255, 1));
'
# 出力: 256
```

命令の詳細は [Intel: ADD](https://www.intel.com/content/www/us/en/developer/articles/technical/intel-sdm.html)、[Motorola: MOVEQ / ADD](https://www.nxp.com/docs/en/reference-manual/M68000PRM.pdf)、[MOS Technology: ADC / CLC / CLD](https://www.bitsavers.org/components/mosTechnology/6500-50A_MCS6500pgmManJan76.pdf) を参照。説明用の命令列は、別途テスト用のコードに組み込んで x86-64 は Rosetta、68000 は QEMU、6502 は sim65 で確認した。実習の `make test` にこれらの環境は不要。ARM64 の Mac が命令を直接実行するわけではない。

### ✅ チェックポイント

- [ ] `ADC #$04` の直前の `C` が 1 だったら 3 + 4 はどうなる？　ヒント：`ADC` は 3 + 4 + 1 を計算する。
- [ ] 2 バイトの例で `TAX` の直後に `CLC` を入れると何が壊れるか？　下位バイトは 0 のままで、上位バイトに届くべき 1 を消すため、結果は 256 でなく 0 になる。

### STEP 3: 同じ Module から 2 つの CI ジョブの計測結果を記録する

```sh
node observe.mjs
# 出力:
# imports: none; exports: sumSeconds
# Build 3s + Test 4s = 7s
# host.onElapsed absent: LinkError
# host observed: job A=3,7 job B=2
# 7 / 2 = 3 (whole seconds); no samples (0 / 0): RuntimeError
```

[ホスト側の全コード](assets/wasm/core/observe.mjs) で `WebAssembly.compile(bytes)` が返すのは、再利用できる **Module**。それをインスタンス化すると、ホストから呼べる **export** が `instance.exports` に現れる。最初の `sumSeconds` は import を必要とせず、計測結果も保持しない。

対照実験の [pipeline.wat（全コード）](assets/wasm/core/pipeline.wat) は合計秒数と計測したステージ数を可変グローバルに保持する。ステージの計測結果が追加されるたびに、ホストから受け取った **import** `host.onElapsed` に合計秒数を渡す。ホストは 1 つの Module から 2 つの **Instance** を作り、ジョブごとの通知を別々の配列に記録する。ジョブ A が 7 秒になっても、ジョブ B は 0 秒から始まる。インスタンス内部で定義したグローバルが別々だからだ。ホストから状態を明示的に渡して共有する設計とは異なる。

### ✅ チェックポイント

- [ ] ジョブ A が `3,7`、ジョブ B が `2` と通知し、ジョブ間で合計が混ざらなかった。
- [ ] `host.onElapsed` の実装はどちら側にあるか？　宣言は WAT、実装は JS。Wasm が勝手に端末へ表示したわけではない。

### STEP 4: 型エラーと実行時トラップを区別する

```sh
make -s test
# 出力例（最終行）: bad-stack.wat: rejected (type mismatch)
cat build/bad-stack.log
# 出力例（抜粋）: type mismatch in i32.add
```

どの段階で失敗するかを比べる。テストは次の 3 ケースが区別できないと失敗する。

| 段階           | この実習での例                                                                        | 観察される結果                                                                                               |
| -------------- | ------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| 検証           | [bad-stack.wat](assets/wasm/core/bad-stack.wat) で `i32` と `f32` を `i32.add` に渡す | WABT が型不一致を報告。実行まで進まない                                                                      |
| インスタンス化 | 有効な pipeline の import に `{ host: {} }` を渡す                                    | 必要な関数がなく、JS は `LinkError` を返す                                                                   |
| 実行           | 有効な関数で合計秒数を計測済みステージ数で整数除算する                                | ジョブ A の平均は整数で 3 秒。計測結果がまだないジョブでは 0 除算でトラップし、JS では `RuntimeError` になる |

### ✅ チェックポイント

- [ ] 型が正しいコードでも、データに応じて実行中にトラップする理由を説明できる。
- [ ] 計測結果がない場合の扱いを変えるなら？　たとえばホストで「計測データなし」を表示して関数を呼ばない。検証器は業務ルールまでは検査しない。

## 学んだこと

- レジスタ主体の命令と違い、Wasm ではオペランドスタックで値の流れを表す。8 ビット加算では、より大きな結果を表すためにキャリーを次のバイトへ渡す。
- WAT と Wasm バイナリは同じ命令を表せる。バイナリを検証しても、すべての入力で正常終了する保証はない。
- Module は再利用でき、内部で定義した可変状態は Instance ごとに分かれる。
- export はホストから呼び出す入口。import はモジュールが外部に要求する機能。
- 今回は整数だけをローカルやグローバルに持つため、[線形メモリ](glossary_ja.md#wasm-linear-memory)は使っていない。文字列を渡す設計なら、たとえばホストが Wasm の export したメモリに UTF-8 のバイト列を書き、Wasm の関数に先頭位置（バイト単位のオフセット）とバイト数を渡す。ホストと Wasm で文字コードとバイト範囲の約束が必要になる。
- 次は [ブラウザーで同じ Wasm を動かす](wasm_browser_ja.md)。続ける場合は `build/duration.wasm` を残す。再開時はこのディレクトリで `make -s test` が成功すればよい。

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
