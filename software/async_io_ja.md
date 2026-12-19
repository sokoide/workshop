# epoll → kqueue → IOCP：届いた通知と、実際に読めたバイトを区別する

> **⏱️ 所要時間**: 約 40 分（1 種類の OS で実行。別の OS でも試す場合は各 10 分追加）
> **🎯 レベル**: 中級
> **💻 環境**: Linux、macOS、Windows のいずれか。C11 コンパイラ。ネットワークサービス不要

## 目的

3 通の同じメッセージを、3 種類のカーネル API で読みます。通知が来たときに**これから読む**のか、それとも**読み終えた結果を使う**のか。この違いを OS ごとのコードに閉じ込め、メッセージの解釈を共通化します。

| 方式         | 登録または発行するもの                                         | 通知で返るもの                                 | データの場所                                     |
| ------------ | -------------------------------------------------------------- | ---------------------------------------------- | ------------------------------------------------ |
| Linux epoll  | 読み取りたいファイル記述子                                     | 登録時の識別情報とイベントフラグ               | これから `read` でバッファに入れる               |
| macOS kqueue | 記述子と `EVFILT_READ` フィルター                              | 条件に合ったイベント。EOF が付く場合もある     | 本文はイベントにはない。`read` で読む            |
| Windows IOCP | ハンドルをポートに関連付けてから、overlapped `ReadFile` を発行 | 完了キー、操作を示すポインター、バイト数、成否 | 成功なら**その操作に渡したバッファ**にすでにある |

## 前提条件

- Linux 5+ または macOS 12+：C11 コンパイラと Make 3.81+。Windows 10/11：Visual Studio 2022 Build Tools の C++ ワークロード（C コンパイラを含む）と Windows SDK。
- リポジトリ直下でシェルを開きます。Windows では Developer Command Prompt を使います。手元の OS の手順だけ実行すれば構いません。サービス、sudo、ダウンロード、クラウド課金は不要です。
- 予習は [Linux の epoll HTTP クライアント](epoll_ja.md)。この教材では通信を同じマシン内で完結させ、HTTP より小さな形式を使います。

## 手順

### STEP 1: 最初の 2 バイトでパーサーが何を覚えるか予測する

メッセージ形式は「長さを示す符号なし 1 バイト（1〜8）、続いてその長さの本文」です。送る内容は `03 C A T | 01 X | 02 O K`。縦線はメッセージの**意味上の区切り**で、読み取りの区切りではありません。[共通パーサー](assets/async_io/frames.c)で、`want` は本文の長さ、`have` は受信済みの本文の長さです。`03 C` を読んだ時点の値は？　次にまとめて `A T 01` が来たら、何が出力されるでしょうか。

リポジトリ直下から実行します（Unix シェル）。

```bash
cd software/assets/async_io
make build/test_frames && ./build/test_frames
# 期待される結果: PASS: 256 chunkings; invalid lengths and truncated EOF rejected
```

Windows では STEP 3 のコマンドで同じテストを実行します。[テスト](assets/async_io/test_frames.c)では 9 バイト間の 8 か所で「区切る・区切らない」を選び、一括受信から 1 バイトずつの受信まで、全パターンを確認します。これはパーサーのテストで、OS のイベントは模擬していません。

### ✅ チェックポイント

- [ ] 最初の断片の直後は `want=3, have=1` で、まだ何も出力しない。次の断片で `CAT` を出力し、`want=1, have=0` になる。
- [ ] この時点の EOF は空のメッセージではない。長さだけ読めた次のメッセージが途中で途切れた状態。

### STEP 2: Linux または macOS で準備の整った記述子から読む

STEP 1 と同じディレクトリで実行します。[準備通知のサンプル](assets/async_io/ready.c)はローカルのパイプを使います。ソケットも外部サーバーも不要で、コンパイルした OS に対応する実際の API が動きます。

```bash
make test run
# 期待される結果（末尾の4行）:
# frame=CAT
# frame=X
# frame=OK
# frames=3
```

`watch → wait_readable → read` の順に追います。Linux は `EPOLLIN`、macOS は `EVFILT_READ` を登録し、どちらもここではレベルトリガー（条件が続く間は通知対象）です。書き手は最初に `03 C` だけを渡します。これを読み切ると、非ブロッキングの読み取りは `EAGAIN` になります。「**今は**空だが書き手はまだいる」という意味です。スレッドや sleep に頼らず再現できるよう、この時点でサンプルが残りを供給して書き手を閉じます。もう一度待ち、ハングアップや EOF の通知があっても残ったデータを読みます。この Unix パイプでは、長さが正のバッファに対する `read` が 0 を返したところが終端です。

ここで、読みかけのメッセージを捨てずに待ちに戻る瞬間を観察します。

```bash
make trace
# 期待される結果（抜粋）:
# read=2 want=3 have=1 frames=0
# EAGAIN: want=3 have=1
# ready: try read
# read=2 want=0 have=0 frames=1
# EOF: frames=3
```

最初の通知では 1 通も完成しません。次の通知で残りを読み、3 通とも完成します。この回数は実習の書き込みを 2 段階に分けた結果で、1 フレームあたりの通知回数やパケットの到着順を保証するものではありません。

### ✅ チェックポイント

- [ ] なぜ `EAGAIN` で途中のメッセージを捨てないのか？　**次回**の通知後に届く `A T` で完成するから。
- [ ] なぜハングアップ通知だけで終了しないのか？　最後の 7 バイトがまだパイプに残っている可能性があるから。

### STEP 3: Windows で完了済みの読み取り結果を使う

Windows の **Developer Command Prompt** をリポジトリ直下で開いて実行します。

```bat
cd software\assets\async_io
test-windows.cmd
rem 期待される結果: 最後に frame=CAT、frame=X、frame=OK、frames=3 の4行。
```

[Windows 版](assets/async_io/iocp.c)は同じマシン内のバイトモードの名前付きパイプを使います。両端を接続し、読み取りハンドルを IOCP に関連付けます。書き手がデータを渡す**前**に、2 バイトを読み取る overlapped I/O を発行します。保留は異常ではありません。今回の既定の通知モードでは即時成功でも完了通知が届きます。通知を取り出してから、報告されたバイト数だけ共通パーサーに渡し、バッファを再利用します。閉じた名前付きパイプの終端は `ERROR_BROKEN_PIPE` です。発行時の即時失敗として返る場合と、完了時の失敗として届く場合を区別し、即時失敗の後は通知を待ちません。これは名前付きパイプの挙動で、ソケット全般の EOF 規則ではありません。

### ✅ チェックポイント

- [ ] なぜ完了通知の本文を得るために再度 `ReadFile` しないのか？　それは**次のデータ**を読み取る別の操作だから。
- [ ] 同時に 2 個の読み取りを発行するなら、それぞれに専用の `OVERLAPPED` とバッファが必要。それぞれの完了を受け取るまで識別できる状態で保持する。

## 学んだこと

- メッセージ境界は長さで決める。通知・読み取り・完了の回数には依存しない。
- 準備通知は「操作を試せる」、完了通知は「発行した操作が終わった」を意味する。
- OS の契約は個別に検証する。[共通の期待出力](assets/async_io/expected.txt)に一致しても、同じ順序・回数で通知されたとは言えない。
- 次は [epoll の HTTP クライアント](epoll_ja.md)に戻り、リクエストごとに、次の通知まで保持する状態を探す。

教材作成時は Linux arm64（epoll）と macOS arm64（kqueue）で実際のパイプを使い、テストと出力照合が通りました。Windows 版の C ソースは x86-64 のオブジェクトファイルへのクロスコンパイルまで確認しました。Windows 上のリンクと `test-windows.cmd` の実行は未確認です。

## トラブルシューティング

| 症状                            | 原因・対処                                                                                                           |
| ------------------------------- | -------------------------------------------------------------------------------------------------------------------- |
| `cl` が見つからない             | C++ ワークロードを導入し、VS の Developer Command Prompt を起動する。WSL は Windows IOCP でなく Linux epoll を使う。 |
| 最後のメッセージが消えた        | ハングアップで即終了していないか、短い読み取りでパーサー状態をリセットしていないか確認する。                         |
| 改造した Windows 版が待ち続ける | 即時成功を二重に処理していないか、即時失敗に対して存在しない完了通知を待っていないか確認する。                       |

## クリーンアップ

サンプル終了後に常駐するプロセスはありません。生成ファイルだけ消す場合は教材ディレクトリで実行します。

```bash
rm -rf ./build
# 期待される結果: 出力なし（Linux/macOS）。
```

```bat
if exist build rmdir /s /q build
rem 期待される結果: 出力なし（Windows）。
```

## 参考リンク

- [Linux man-pages: epoll(7)](https://man7.org/linux/man-pages/man7/epoll.7.html)
- [FreeBSD manual: kqueue(2), kevent(2)](https://man.freebsd.org/cgi/man.cgi?query=kqueue&sektion=2)
- [Microsoft: I/O completion ports](https://learn.microsoft.com/en-us/windows/win32/fileio/i-o-completion-ports)
- [Microsoft: ReadFile](https://learn.microsoft.com/en-us/windows/win32/api/fileapi/nf-fileapi-readfile)
- [Microsoft: GetQueuedCompletionStatus](https://learn.microsoft.com/en-us/windows/win32/api/ioapiset/nf-ioapiset-getqueuedcompletionstatus)
