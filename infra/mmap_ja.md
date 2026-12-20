# mmap 実習：ID 42 の居場所を探す

> **⏱️ 所要時間**: 約 40 分（準備 5 分、実習 35 分）
> **🎯 レベル**: 中級
> **💻 環境**: macOS または Linux、C コンパイラ（Clang/GCC）、Make
>
> **💡 用語集**: [mmap](glossary_ja.md#mmap)、[ページキャッシュ](glossary_ja.md#file-page-cache)、[ダーティページと書き戻し](glossary_ja.md#dirty-page-writeback)

## ゴール

64 MiB のビルド成果物カタログから ID 42 を探します。ヒントは 256 KiB の索引です。同じ場所を `mmap` と `pread` で読み、最後は 1 バイトだけ書き換えて、ファイルを開き直したら何が残るか確かめます。

```mermaid
flowchart LR
    K["ID = 42"] --> I["RAM: ソート済み索引<br/>ID → ファイルオフセット"]
    I -->|"二分探索"| V["仮想アドレス: mmap の先頭 + offset"]
    V -->|"読み取り"| P["OS のファイルページキャッシュ"]
    P <-->|"必要に応じて読み込み／書き戻し"| D["ファイル本体"]
```

## 前提条件

- リポジトリのルートから始めます。macOS（Apple Silicon でも可）または Linux、C コンパイラ、Make、実習用のディスク空き 100 MiB 程度。コンテナや管理者権限は不要です。
- 索引実習は使い捨てのデータを作ります。書き込み実習も小さな専用ファイルだけを使い、システム全体のキャッシュ設定を変更しません。
- [組み込み KV 実習](embedded_kv_ja.md)は、bbolt で mmap と Copy-on-Write を使う実例です。この実習だけでも進められます。

## 手順

### STEP 1: ID 42 は 42 番目にある？

同じ端末で最後まで進めます。索引は ID 順、本体は固定シードでシャッフルしてあります。位置はすべて 0 始まりです。

```sh
cd infra/assets/mmap_lab/search
make
lab=$(mktemp -d)
./build/mmap_index generate "$lab/data"
./build/mmap_index get "$lab/data" 42 mmap
# Output:
# mode=mmap index_heap_bytes=262144 data_file_bytes=67108864 mapped_virtual_bytes=67108864
# index_entry=42 slot=11867 record_bytes=4096
# found key=42 offset=48607232 value=artifact-00000042
```

[mmap_index.c](assets/mmap_lab/search/mmap_index.c) の `lookup` を実行順に追います。

1. `pread_all` で索引 `index.bin` をヒープに読み込みます。1 件は ID 8 バイトと本体の位置 8 バイト。どちらもリトルエンディアンで、`16384 × 16 = 262144` バイトです。
2. ID の昇順と位置の範囲を全件検査します。`lower_bound` は二分探索で指定 ID 以上になる最初の位置を返し、呼び出し側が ID の一致を確認します。毎回の準備は O(N)、探索は O(log N) です。
3. 索引の 42 番から得るのは、本体 `records.bin` の先頭からのバイト数です。`48607232 ÷ 4096 = 11867` なので本体の 11867 番にあります。

**答え合わせ**　レコード先頭の ID 8 バイトを飛ばし、続く 17 バイトを直接表示します。`od` の `-j` は飛ばすバイト数、`-N` は読むバイト数、`-tc` は文字表示です。

```sh
od -An -tc -j $((48607232 + 8)) -N 17 "$lab/data/records.bin"
# Output: a r t i f a c t - 0 0 0 0 0 0 4 2
```

### ✅ チェックポイント

- [ ] `42` を `43` に変えて検索し、表示された `offset` を `od` に使います。末尾は `4 3` になりましたか？

### STEP 2: ポインターで読むか、バッファーに読むか

同じ 42 を指定して、`mapped_virtual_bytes` と `found` のどちらが変わるか予想します。

```sh
./build/mmap_index get "$lab/data" 42 pread
# Output: ... mapped_virtual_bytes=0
# found key=42 offset=48607232 value=artifact-00000042
./build/mmap_index get "$lab/data" 16384 mmap || printf 'exit=%s\n' "$?"
# Output: not found: key=16384
# exit=2
make check
# Output: mmap index checks passed
```

ID は 0〜16383 なので、16384 は索引だけで検索が終わります。見つかった場合の 2 経路を抜粋します。`data` は本体を開いたファイル記述子、`offset` は検査済みのバイト位置です。

```c
mapping = mmap(NULL, (size_t)data_size, PROT_READ, MAP_PRIVATE, data, 0);
if (mapping == MAP_FAILED)
    sys_fail("mmap");
record = (const unsigned char *)mapping + (size_t)offset;
```

`NULL` で開始アドレスを OS に任せ、ファイル位置 0 から `data_size` バイトを読み取り専用で対応づけます。戻り値が先頭アドレスです。1 バイト単位で足せるように型を変え、目的の位置を指します。64 MiB は仮想アドレスの長さです。実際に触れたページや先読みされたページが RAM に載るため、物理メモリの使用量は別に考えます。

```c
unsigned char buffer[HEADER];
pread_all(data, buffer, sizeof buffer, (off_t)offset);
record = buffer;
```

`HEADER` は 64 バイトです。`pread_all` は `pread` が返したバイト数だけ位置を進め、短い読み取りでも 64 バイトが揃うまで繰り返します。両経路とも先頭の ID と文字列の終端を検査します。どちらにも OS のページキャッシュが効きます。

### ✅ チェックポイント

- [ ] `mapped_virtual_bytes=0` でも索引のヒープは 256 KiB です。
- [ ] `offset > data_size - RECORD` なら拒否します。加算の桁あふれを避けるためです。検査後も読み取り中はファイルを切り詰めないでください。末尾を越えたページへのアクセスで `SIGBUS` が起きる場合があります。

### STEP 3: 1 バイト書き換えたら A と B のどちらが残る？

別の [lifetime.c](assets/mmap_lab/lifetime/lifetime.c) は起動ごとに 16 MiB の一時ファイルを作り、中央のページの先頭に `A` を書きます。`private` と `shared` の両方で、同じ代入を行います。

```c
volatile char *bytes = mapping;
bytes[offset] = 'B';
const char mapped = bytes[offset];
const char file = read_byte(fd, (off_t)offset);
```

`volatile` でメモリへの読み書きを実行させます。`read_byte` は同じファイル記述子から `pread` で 1 バイト読みます。どちらのモードも `PROT_READ | PROT_WRITE` で、マップへの書き込みが可能です。

```sh
cd ../lifetime
make
./build/lifetime private
./build/lifetime shared
```

| モード        | 代入直後の mapped | 同期前の pread | 開き直した後 |
| ------------- | ----------------- | -------------- | ------------ |
| `MAP_PRIVATE` | B                 | A              | A            |
| `MAP_SHARED`  | B                 | B              | B            |

私有マップは変更したページを自分用にコピーします。共有マップはファイルに対応するページを更新します。同期前にもキャッシュ経由で B が見えます。

### ✅ チェックポイント

- [ ] 私有マップでは `open(path, O_RDONLY)` で開いても B を書けました。変更先が私有ページだからです。共有書き込みには書き込み可能な記述子を使います。

### STEP 4: 同期とメモリの回収を区別する

```sh
./build/lifetime shared --fsync
# Output: msync(MS_SYNC) succeeded
# fsync succeeded
# after explicit sync: pread=B
./build/lifetime read
make test
```

1. `shared` は毎回 `msync(address, page, MS_SYNC)` で変更した 1 ページの同期完了を待ちます。開始位置はページ境界です。`--fsync` を付けると続いて `fsync(fd)` でファイルの同期も要求します。どちらも失敗時は停止します。
2. `munmap` でポインターが使えなくなります。`close` だけならマップは残ります。開き直した結果はキャッシュからも読めるため、電源断後の復旧は検証できません。
3. `read` は読み取り専用で先頭・中央・末尾の 3 ページに触れ、前後の常駐ページ数を `mincore` で調べます。初期化時に中央へ A を書いているため、開始時点で 0 とは限りません。

| 実測例       | OS ページ長 | アクセス前 → 後 |
| ------------ | ----------- | --------------- |
| macOS arm64  | 16 KiB      | 1/1024 → 3/1024 |
| Ubuntu arm64 | 4 KiB       | 1/4096 → 3/4096 |

OS は変更のないページを必要に応じて回収できます。共有の変更済みページは書き戻しが必要です。`munmap` してもキャッシュは残り得ます。`mincore` はその瞬間の観測で、プロセスの RSS や回収の証拠にはなりません。

### ✅ チェックポイント

- [ ] 同じ 16 MiB でもページ数が違う理由を説明できますか？　STEP 1 のレコード長は両方とも 4096 バイトです。
- [ ] `make test` は 4 モードの読み取り値を検査します。先読みなどで常駐数が変わっても合格します。

## 学んだこと

索引が示すのはファイル内の位置です。`mmap` はそこをポインターで参照できるようにします。変更の見え方、書き戻し、ページの回収は別々に考えます。[組み込み KV 実習](embedded_kv_ja.md) では bbolt が古いページをいつ再利用できるか観察できます。

## トラブルシューティング

| 症状                                   | 確認すること                                                                      |
| -------------------------------------- | --------------------------------------------------------------------------------- |
| データ作成が拒否される                 | 指定したデータディレクトリはまだ存在しない名前にする。既存データは上書きしない    |
| 期待した ID が出ない                   | `generate` 時の件数と ID の範囲を確認。索引と本体は同じ生成回の組を使う           |
| 観測した resident ページ数が説明と違う | OS や実行順、先読み、キャッシュの状態で変わる。決まったページ数を成功条件にしない |
| 共有マップの値をすぐ読み直せた         | キャッシュから見えた可能性がある。物理ストレージへの永続化を確認したわけではない  |

## 片付け

最初のシェルで、作った実習用ディレクトリだけを削除します。

```sh
rm "${lab:?}/data/index.bin" "$lab/data/records.bin"
rmdir "$lab/data" "$lab"
# 期待される結果: 実習用の索引とデータだけが削除される
```

## 参考文献

- [POSIX: mmap](https://pubs.opengroup.org/onlinepubs/9799919799/functions/mmap.html)
- [POSIX: msync](https://pubs.opengroup.org/onlinepubs/9799919799/functions/msync.html)
- [Linux man-pages: mincore](https://man7.org/linux/man-pages/man2/mincore.2.html)
- [Linux man-pages: fsync](https://man7.org/linux/man-pages/man2/fsync.2.html)
- [Linux カーネル: VM とダーティページの設定](https://docs.kernel.org/admin-guide/sysctl/vm.html)
