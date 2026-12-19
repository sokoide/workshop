# Succinct データ構造入門（Go視点）

> **⏱️ 所要時間**: 約 90 分
> **🎯 レベル**: Advanced
> **💻 環境**: Go 1.22+、OS 不問

Succinct（簡潔）データ構造は、単なるデータ圧縮ではなく、**圧縮された状態のまま（デシリアライズせずに）データを検索・操作できる**手法です。データが持つ本来の情報量（情報理論的下界）に近いサイズで表現しつつ、`rank/select/access` といった操作を高速に行います。

この資料では、まず通常の `Trie` を見てから、`LOUDS` で「木をビット列に変える」流れを追います。先に結論を書くと、Succinct の本質は **ポインタの森を、連続した配列とビット列に置き換えること** です。

---

## ゴール

この資料を読み終えると、次のことができるようになります:

- Succinct データ構造が何を指すのか説明できる: データを `n + o(n)` ビットで表現し、展開せずにそのまま操作する
- ポインタベースの Trie から Radix Tree・Double Array を経て LOUDS のビット列に至る圧縮の流れを追える
- 収録されている Go のサンプル（ポインタ Trie、Double Array Trie、最小 `rank`）を実行して出力を読める
- 用途の更新頻度、検索の種類、使えるメモリから Radix Tree / Double Array / LOUDS を比較できる

---

## 先に小さな辞書で追う

辞書に `an`、`ant`、`as` を入れます。幅優先順は根、`a`、`an`、`as`、`ant`。子の数と終端フラグを紙に描いてから答え合わせしてください。子の数は `1 2 1 0 0`、形を表すビット列は `10 110 10 0 0`、根を除く各ノードへの枝ラベルは `a n s t`、終端フラグは `0 0 1 1 1` です。木の形だけでは `a` と `an` のどちらが単語かは判定できません。

## 前提知識

### Succinct と Compressed の違い

- **Succinct**: 元データを復元可能で、理論下界 `n` に対して `n + o(n)` ビットを目指す
- **Compressed**: 平均的には小さくなるが、最悪ケースや操作コストは実装依存

### なぜ現場で効くのか

- メモリ局所性が上がり、キャッシュヒット率が改善しやすい
- 配列の添字でポインタ追跡を減らせる。キャッシュミスや分岐予測ミスが減るかは計測して判断する
- 大規模辞書・全文検索・列指向データで有効

### まず覚える3点

- **構造をビット列に置く**: 木や配列の形をポインタではなくビットで表す
- **操作は `rank/select` に還元する**: 「何番目の子か」「親はどこか」をビット演算で引く
- **更新より参照向き**: 固定辞書や読み取り中心ワークロードで特に効く

---

## 1. ポインタベース Trie（比較対象）

まずは一般的な実装です。理解しやすい反面、ノードごとの `map` とポインタのオーバーヘッドが大きくなります。

```go
package main

import "fmt"

type trieNode struct {
	children map[byte]*trieNode
	isWord   bool
}

type trie struct {
	root *trieNode
}

func newTrie() *trie {
	return &trie{root: &trieNode{children: make(map[byte]*trieNode)}}
}

func (t *trie) Insert(word string) {
	n := t.root
	for i := 0; i < len(word); i++ {
		c := word[i]
		if n.children[c] == nil {
			n.children[c] = &trieNode{children: make(map[byte]*trieNode)}
		}
		n = n.children[c]
	}
	n.isWord = true
}

func (t *trie) Search(word string) bool {
	n := t.root
	for i := 0; i < len(word); i++ {
		c := word[i]
		next := n.children[c]
		if next == nil {
			return false
		}
		n = next
	}
	return n.isWord
}

func main() {
	t := newTrie()
	for _, w := range []string{"app", "apple", "banana", "ball"} {
		t.Insert(w)
	}
	fmt.Println(t.Search("app"))   // true
	fmt.Println(t.Search("appl"))  // false
	fmt.Println(t.Search("apple")) // true
}
```

上のコードを `main.go` として保存して実行します（単一ファイルなら `go mod init` は不要です）:

```bash
go run main.go
# 期待される結果:
# true
# false
# true
```

### 構造イメージ

```mermaid
graph TD
    R["root"]
    R --> A["a"]
    R --> B["b"]
    A --> AP1["p"]
    AP1 --> AP2["p"]
    AP2 --> ALEAF["* app"]
    AP2 --> L["l"]
    L --> E["e"]
    E --> APPLE["* apple"]
    B --> BA["a"]
    BA --> BAN["n..."]
    BA --> BAL["l..."]
```

この形は直感的ですが、各ノードが `map` とポインタを持つため、単語数が増えるほどメモリ効率が悪化しやすくなります。

### なぜポインタベース（pointer base）はメモリを使いやすいのか

`Trie` 自体の理論上の情報量は「どのノードに、どの文字の枝があるか」と「単語終端か」です。しかしポインタベース実装では、それ以外のランタイム都合の情報も大量に抱えます。

- 各ノードがポインタを持つ
- `map` 自体のヘッダやバケットを持つ
- ノードがヒープ上に散らばり、アロケーション単位が細かくなる
- 実データより「管理コスト」の比率が大きくなりやすい

つまり、「木の形」を表したいだけなのに、実際には **ポインタ、ハッシュテーブル、アロケータ管理情報** に多くのメモリを払っています。

### ✅ Checkpoint

- [ ] ポインタベース Trie のサンプルを実行し、メモリがどこに消えるか（ノードごとの map、ポインタ、アロケータのオーバーヘッド）を言える

---

## 2. Radix Tree / Patricia Trie（構造の圧縮）

分岐点と単語の終端を残し、その間の単一子の鎖を辺のラベルにまとめます。例えば下図の `app` は子が 1 つでも単語の終端です。終端を記録せずにそこまで圧縮すると、`app` が辞書から消えてしまいます。

- **メリット**: 木の深さが抑えられ、ノード数が劇的に減る。Go の `httprouter` などで採用されている。
- **デメリット**: 文字列の切り貼りが発生するため、実装が少し複雑になる。

### 構造イメージ

```mermaid
graph TD
    R["root"]
    R -- "app" --> AP["app *"]
    AP -- "le" --> APPLE["apple *"]
    R -- "ba" --> BA["ba"]
    BA -- "nana" --> BANANA["banana *"]
    BA -- "ll" --> BALL["ball *"]
```

### ✅ Checkpoint

- [ ] Radix Tree がポインタベース Trie の何を圧縮するのか（単一子の鎖をラベル付き辺に畳む）を説明できる

---

## 3. Double Array Trie（配列による高速化）

2 つの整数配列（`base` と `check`）に子への遷移を格納し、別の終端フラグ `term` で単語と接頭辞を区別します。構築に時間がかかり、使わないスロットも生じますが、各入力バイトに対する遷移の手順は一定です。

- **遷移式**: `next_state = base[current_state] + code(char)`
- **検証式**: `check[next_state] == current_state`（その遷移が正しいか確認）

### メリット

- **検索コスト**: 配列の添字アクセスのみで遷移できる（O(1) per character）。
- **ポインタレス**: 連続したメモリ領域に配置されるためキャッシュ効率が良い。

### デメリット

- **構築コスト**: 空きスペースを探しながら埋める必要があり、構築が重い。
- **動的更新**: 基本的に静的な辞書向き。

### 変換の流れ

```mermaid
flowchart LR
    T["Trie"] --> A["根を状態 0 としてキューへ"]
    A --> B["base[s] を決める<br>（子が衝突しない位置を探す）"]
    B --> C["next = base[s] + code(c)<br>check[next] = s で記録"]
    C --> D["終端ノードに<br>term フラグを立てる"]
```

### 例（`app`, `apple`, `ban` の 3 単語）

下表は後掲の Go コードが作る配列のうち、使われている要素です。構築時は幅優先順に処理しますが、状態番号はその順番ではなく**配列の添字**です。文字コードは `a=1, …, z=26` を使います。

```text
prefix   state   base   check   term
(root)      0      1       0      0
a           2      1       0      0
b           3      3       0      0
ap         17      2       2      0
ba          4      1       3      0
app        18      1      17      1
ban        15      0       4      1
appl       13      1      18      0
apple       6      0      13      1
```

`app` を手で追います。状態 0 から `a` で 1 + 1 = 2、`p` で 1 + 16 = 17、次の `p` で 2 + 16 = 18。毎回、移動先の `check` は移動元と一致し、`term[18]` は真です。では `ap` が単語ではない理由は？　状態 17 まで進めても、そこは終端ではないからです。

### 何が起きているかを図で見る

```mermaid
graph TD
    subgraph "ポインタ Trie（変換前）"
        R0["root"] --> A0["a"]
        R0 --> B0["b"]
        A0 --> P10["p"]
        P10 --> P20["p *"]
        P20 --> L0["l"]
        L0 --> E0["e *"]
        B0 --> BA0["a"]
        BA0 --> N0["n *"]
    end
    subgraph "Double Array（変換後）"
        direction LR
        T1["base[17] = 2"]
        T2["check[18] = 17"]
        T3["term[18] = true"]
    end
    P20 -. "ポインタなし<br>配列参照で代替" .-> T1
```

### Go 実装例

シンプルな Double Array Trie（アルファベット小文字限定）の構築と検索です。

```go
package main

import "fmt"

const alphabetSize = 26

// DoubleArrayTrie は base, check, term の 3 配列で Trie を表す。
// base[s] + code(c) = 次の状態, check[next] == s で遷移を検証する。
type DoubleArrayTrie struct {
	base  []int
	check []int
	term  []bool
}

// newDAT は小さいスロット数で初期化する。
func newDAT(size int) *DoubleArrayTrie {
	d := &DoubleArrayTrie{
		base:  make([]int, size),
		check: make([]int, size),
		term:  make([]bool, size),
	}
	for i := range d.check {
		d.check[i] = -1 // 未使用
	}
	return d
}

// code は文字 c を 1-based の整数に変換する（'a'=1, 'b'=2, ...）。
func code(c byte) int { return int(c-'a') + 1 }

// Build は単語リストから Double Array を構築する（最小デモ実装）。
// 入力キーは ASCII の英小文字。挿入順は問わない。
func Build(words []string) *DoubleArrayTrie {
	// まずポインタ Trie を作り、その後 DA に変換する。
	type node struct {
		children [alphabetSize + 1]*node
		isWord   bool
	}
	insert := func(root *node, word string) {
		n := root
		for i := 0; i < len(word); i++ {
			idx := code(word[i])
			if n.children[idx] == nil {
				n.children[idx] = &node{}
			}
			n = n.children[idx]
		}
		n.isWord = true
	}

	root := &node{}
	for _, w := range words {
		insert(root, w)
	}

	dat := newDAT(1024)
	dat.check[0] = 0 // root の check は自分自身 or 0

	// BFS で DA に詰める。
	type item struct {
		n     *node
		state int
	}
	queue := []item{{root, 0}}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]

		if cur.n.isWord {
			dat.term[cur.state] = true
		}

		// 子を収集する。
		var children []int
		for c := 1; c <= alphabetSize; c++ {
			if cur.n.children[c] != nil {
				children = append(children, c)
			}
		}
		if len(children) == 0 {
			continue
		}

		// base を探す: base[s] + children[i] がすべて空きスロットになる最小値。
		b := 1
	outer:
		for {
			ok := true
			for _, c := range children {
				next := b + c
				if next >= len(dat.base) || dat.check[next] != -1 {
					ok = false
					break
				}
			}
			if ok {
				break outer
			}
			b++
			// 配列を必要に応じて拡張する。
			for b+alphabetSize >= len(dat.base) {
				dat.base = append(dat.base, make([]int, 256)...)
				dat.check = append(dat.check, make([]int, 256)...)
				dat.term = append(dat.term, make([]bool, 256)...)
				for i := len(dat.check) - 256; i < len(dat.check); i++ {
					dat.check[i] = -1
				}
			}
		}

		dat.base[cur.state] = b
		for _, c := range children {
			next := b + c
			dat.check[next] = cur.state
			queue = append(queue, item{cur.n.children[c], next})
		}
	}
	return dat
}

// Search は word が辞書に含まれるかを判定する。
func (d *DoubleArrayTrie) Search(word string) bool {
	s := 0
	for i := 0; i < len(word); i++ {
		c := code(word[i])
		next := d.base[s] + c
		if next < 0 || next >= len(d.check) || d.check[next] != s {
			return false
		}
		s = next
	}
	return d.term[s]
}

func main() {
	words := []string{"app", "apple", "ban"}
	dat := Build(words)

	tests := []string{"app", "apple", "ap", "ban", "band", "a"}
	for _, w := range tests {
		fmt.Printf("Search(%q) = %v\n", w, dat.Search(w))
	}
}
```

上のコードを `main.go` として保存して実行します:

```bash
go run main.go
# 期待される結果:
# Search("app") = true
# Search("apple") = true
# Search("ap") = false
# Search("ban") = true
# Search("band") = false
# Search("a") = false
```

### このコードで理解すべき点

- `base[s] + code(c)` が次の状態番号になる（ポインタの代わり）
- `check[next] == s` で「その遷移が本当にこの親から来たものか」を検証する
- `base` の値は「すべての子が空きスロットに入る最小オフセット」として探索する
- 実運用では配列サイズを事前計算し、スパース圧縮や DAFSA を組み合わせることが多い

### ✅ Checkpoint

- [ ] Double Array Trie のサンプルを実行し、`base[s] + code(c)` と `check` 配列がポインタ走査をどう置き換えるかを説明できる

---

## 4. Succinct Trie の考え方（LOUDS）

木（Trie）の各ノードを幅優先探索（BFS: Breadth-First Search）順に並べ、ポインタの代わりに「連続したビット列」として木構造を表します。

- 各ノードの子数を `1...10`（`1` を子の数だけ並べて `0` で閉じる）で表現
- ラベル配列（辺文字）を別配列で保持
- `rank/select` で親子関係を復元

### 変換の流れ

```mermaid
flowchart LR
    T["Trie"] --> B["BFS順にノードを並べる"]
    B --> L["各ノードの子数を LOUDS に変換"]
    B --> C["辺ラベルを配列に格納"]
    L --> Q["rank/select で親子関係を復元"]
    C --> Q
```

### 例（概念）

```text
ノードの子数: [3,2,1,0,1,0,...]
LOUDS:        1110 110 10 0 10 0 ...
```

### 何が起きているかをASCIIで見る

```text
Trie:
root
├─ a
│  └─ p
│     └─ p *
└─ b
   └─ a *

BFS順:
[root][a][b][p][a][p]

子の数:
root=2, a=1, b=1, p=1, a=0, p=0

LOUDS:
110 10 10 10 0 0
```

読み方は単純です。子が 2 個なら `110`、子が 1 個なら `10`、子が 0 個なら `0` です。木の形そのものはこのビット列に押し込み、文字情報は別のラベル配列に置きます。

この例では、根の直後の区切り `0` が 0 始まりの位置 2 にあります。`select0(1)` はこの位置を返します。最初の 2 個の `1` は根から伸びる辺です。左から数えて 1 番目の `1` の子は BFS 番号 1 の `a`、2 番目の子は BFS 番号 2 の `b` です（根の BFS 番号は 0）。`rank1(i)` は位置 `i` までの `1` の個数を数えるので、この対応を求められます。補助索引を加えると、ビット列全体を先頭から走査せずに問い合わせできます。

### LOUDS で何が良くなるのか

LOUDS では、木の形をポインタではなく連続したビット列に落とし込みます。その結果、次の改善が得られます。

- ノードごとのポインタが不要になる
- `map` を持たないため、ハッシュテーブルの管理コストが消える
- データが配列に密に詰まるので、キャッシュ局所性が良くなる
- 木構造を「配列 + ビット演算」で扱えるので、巨大辞書でスケールしやすい

要するに、ポインタベースが「オブジェクトの集合」で木を持つのに対し、LOUDS は **木をシリアライズされた配列のまま、デシリアライズせずに直接操作できるデータ** として持つイメージです。

### 逆に LOUDS のデメリットは何か

メモリ効率は良い一方で、実装と更新は難しくなります。

- `rank/select` の理解と実装が必要で、学習コストが高い
- 1 ノード追加のような局所更新がしづらく、再構築寄りになる
- デバッグ時に構造を目で追いにくい
- 小規模データでは、実装複雑性の割に効果が出にくい
- ラベル探索や補助インデックス設計を誤ると、期待した速度が出ない

### ✅ Checkpoint

- [ ] LOUDS のビット列（BFS 順に各ノード `1...10`）を、それが表す木の形にデコードできる

---

## 5. Goでの最小 Rank 実装（学習用）

以下は「ビット列を `[]uint64` で持つ」最小例です。`Rank1` は線形走査なので学習目的ですが、Go での実装スタイルとしては自然です。

```go
package succinct

import "math/bits"

type BitVector struct {
	words []uint64
	nbits int
}

func NewBitVector(nbits int) *BitVector {
	return &BitVector{
		words: make([]uint64, (nbits+63)/64),
		nbits: nbits,
	}
}

func (bv *BitVector) Set(i int) {
	if i < 0 || i >= bv.nbits {
		return
	}
	bv.words[i/64] |= 1 << (i % 64)
}

func (bv *BitVector) Get(i int) bool {
	if i < 0 || i >= bv.nbits {
		return false
	}
	return (bv.words[i/64]>>(i%64))&1 == 1
}

// Rank1 returns number of 1-bits in [0, i].
func (bv *BitVector) Rank1(i int) int {
	if bv.nbits == 0 {
		return 0
	}
	if i < 0 {
		return 0
	}
	if i >= bv.nbits {
		i = bv.nbits - 1
	}

	full := i / 64
	sum := 0
	for w := 0; w < full; w++ {
		sum += bits.OnesCount64(bv.words[w])
	}

	lastBits := (i % 64) + 1
	mask := ^uint64(0)
	if lastBits < 64 {
		mask = (uint64(1) << lastBits) - 1
	}
	sum += bits.OnesCount64(bv.words[full] & mask)
	return sum
}
```

これはライブラリのコードで、単体で実行するプログラムではありません。ワード境界を確かめるには、新しい作業用ディレクトリで上のコードを `bitvector.go`、下のテストを `bitvector_test.go` として保存します。

```go
package succinct

import "testing"

func TestRankBoundary(t *testing.T) {
	bv := NewBitVector(65)
	bv.Set(0)
	bv.Set(64)
	if bv.Rank1(63) != 1 || bv.Rank1(64) != 2 {
		t.Fatal("rank must include the bit at its index")
	}
}
```

```bash
go test -v bitvector.go bitvector_test.go
# Expected output: --- PASS: TestRankBoundary
```

### このコードで理解すべき点

- ビット列を `[]bool` ではなく `[]uint64` に詰める
- `math/bits` を使って `1` の個数を数える
- 実運用では `Rank1` のたびに全走査せず、補助配列を追加して高速化する

### ✅ Checkpoint

- [ ] 位置 63 と 64 で rank の値が変わるのはなぜか。64 は次のワードの先頭ビットであり、この rank は指定位置を含みます。この実装は手前のワードを走査するので、計算量は問い合わせ位置に依存します。

---

## 6. 計算量とトレードオフ

| 手法              | 空間効率             | 検索速度 | 更新 | 主な用途               |
| :---------------- | :------------------- | :------- | :--- | :--------------------- |
| **ポインタ Trie** | 低（ポインタ大）     | 中       | 高速 | 試作・頻繁な更新       |
| **Radix Tree**    | 中（統合ノード）     | 中上     | 中   | ルーター、パス検索     |
| **Double Array**  | 高（配列のみ）       | **極高** | 困難 | 大規模静的辞書         |
| **LOUDS**         | **極高（理論限界）** | 中上     | 困難 | 超大規模・省メモリ要求 |

評価は設計上の目安で、ベンチマーク結果ではありません。実メモリには Double Array の空きスロットや LOUDS のラベル・補助索引も含めます。

### 一言で比較すると

- **ポインタベース**: 作りやすく更新しやすいが、ランタイムのオーバーヘッドによりメモリを食いやすい
- **Double Array**: 構築は大変だが、参照が爆速かつコンパクト。
- **LOUDS**: この方式の木の形は 2N − 1 ビット。ラベル、終端、補助索引は別に数える。

### ラフ試算: 600 万ノードの Trie

同じバイト列を格納する Trie が、根を含めて `N = 600 万` ノードあると仮定します。共有される接頭辞の長さは辞書によって異なります。実際の見積もりでは入力からノード数を数えます。

#### ポインタベース Trie のざっくり内訳

この教材の `trieNode` が 16 バイトの環境なら、ノード本体だけで `600 万 × 16 = 96 MB` です。子を保持する map の管理領域、確保された容量、アロケータのコストは別にかかります。map のサイズは Go のバージョンと子の数に依存します。

#### LOUDS Trie のざっくり内訳

- 木の形には、辺ごとの `1` が `N - 1` 個、ノードごとの `0` が `N` 個あるため `2N - 1` ビット（約 1.5 MB）。
- ラベルは根以外の各ノードの入力辺に 1 バイト（約 6 MB）。
- 単語終端は各ノードに 1 ビット（約 0.75 MB）。

この 3 配列の合計は約 8.25 MB です。実装では `rank/select` の補助索引とスライスの確保容量も加わります。ここでの MB は 100 万バイトです。

#### この比較から言えること

同じ辞書でも、ノードを個別に確保する方式と連続した配列に詰める方式では、保持するデータの内訳が変わります。採用判断では同一データを使い、構築時のピークメモリ、構築後の保持量、検索のヒット・ミス時のレイテンシを測ります。

### メモリ差の比較で確認する項目

| 表現           | メモリを左右する量                       |
| -------------- | ---------------------------------------- |
| ポインタベース | ノード数、各ノードの map 容量            |
| Radix Tree     | パス圧縮後のノード数、辺ラベルの格納方法 |
| Double Array   | 空きスロットを含む配列長、要素のバイト幅 |
| LOUDS          | ビット列、ラベル、終端フラグ、補助索引   |

**実務判断の目安**

- 語彙が固定に近い辞書・インデックス: Succinct を検討
- 頻繁更新・仕様変更多い段階: まず通常 Trie で検証

### 使いどころを一枚で見る

```mermaid
flowchart TD
    A["対象データは大きいか"] -->|Yes| B["読み取り中心か"]
    A -->|No| N["通常構造で十分"]
    B -->|Yes| C["速度重視か、省メモリ重視か"]
    B -->|No| D["更新頻度が高いので通常Trie寄り"]
    C -->|速度| E["Double Array Trie"]
    C -->|メモリ| F["Succinct (LOUDS)"]
    C -->|バランス| G["Radix Tree"]
```

### ✅ Checkpoint

- [ ] 要求（速度 / 省メモリ / 更新頻度）を与えられて、判断フローから構造を選べる

---

## 7. SWE向け実装ガイド（Go）

- まずは `[]uint64` + `bits.OnesCount64` でベースラインを作る
- `go test -bench . -benchmem` でメモリとレイテンシを計測する
- インデックス構築（rank/select の補助配列）は別フェーズで追加する
- API は用途別に分ける: `Builder`（構築）と `Reader`（参照）
- 更新が必要なら、`immutable snapshot` + 差分再構築を検討する

### 導入順

1. `BitVector` を作る
2. `Rank/Select` を実装する
3. `LOUDS` で木構造を載せる
4. ベンチして、通常 Trie と比較する

### ✅ Checkpoint

- [ ] 導入順（`BitVector` -> `Rank/Select` -> `LOUDS`）と、各ステップが前のステップの上に成り立つ理由を説明できる

---

## 8. 実際の LOUDS Trie を読む：Mozc

Mozc の [LoudsTrie ヘッダー](https://github.com/google/mozc/blob/master/src/storage/louds/louds_trie.h)を開き、`louds_`、`terminal_bit_vector_`、`edge_character_` を探してください。小さな辞書の「形」「単語の終端」「枝の文字」に対応します。Mozc は仮想の根も使うので、教材の添字をそのまま当てはめることはできません。

### 完全一致・共通接頭辞検索・予測補完を区別する

同じ辞書でも、3 つの操作は別の問いに答えます。

| 操作           | クエリー | 結果              | 探し方                               |
| -------------- | -------- | ----------------- | ------------------------------------ |
| 完全一致       | `a`      | なし              | 経路はあっても終端ではない           |
| 共通接頭辞検索 | `ants`   | `an`、`ant`       | 入力をたどる途中で通過した終端を返す |
| 予測補完       | `a`      | `an`、`ant`、`as` | 接頭辞の下の部分木から終端を列挙する |

### ✅ Checkpoint

- [ ] ヘッダー内で `HasKey` と `PrefixSearch` を探す。1 本の経路上で終端を複数返せるのはどちらか。3 つの操作のうち部分木全体をたどる必要があるのはどれか。

---

## 9. 「1 文字」を何で表すか決める

Unicode の Trie でも、各ノードに全文字分の子を確保する必要はありません。疎な map なら実在する枝だけを持ちます。バイト Trie ではラベルの種類が 0〜255 に限られる反面、経路が深くなることがあります。例えば `あ` は 1 コードポイントで UTF-8 の 3 バイト、`A` はどちらも 1 です。

### 同じ入力を使って比較する

実際のキーのコードポイント数とバイト数を数え、バイト単位の一致でよいかを決めます。例えば `é` と `e` に結合用の鋭アクセントを続けた文字は、見た目は同じでもバイト列は別です。同じキーとして扱いたければ、構築時と検索時で同じ正規化を**先に**行います。LOUDS も Double Array もこれを自動では解決しません。

### ✅ Checkpoint

- [ ] ラベルが 256 種類なら、どのノードも 256 個の子を確保するのか。可能なラベルの範囲、実際に存在する子の数、データの格納方法を区別してください。

---

## まとめ

- **Radix Tree**: 子が 1 個しかないノードの連なりを、ラベル付きの 1 本の辺にまとめます。
- **Double Array**: オフセットに文字コードを足し、遷移先の親を照合します。配置によっては空きスロットが生じます。
- **LOUDS**: 木の形をビットで表します。ラベル、終端印、ナビゲーション用の索引には別途領域が必要です。

---

## 学んだこと

- 簡潔データ構造は、情報理論上の下限に近い領域で操作できることを目指します。下限は何を表すかで決まり、木の形に対する下限は辞書全体のサイズではありません。
- `rank` と `select` によって、木の形を表すビット列から親子関係をたどれます。
- ルーティングと読み取り専用辞書では要件が違います。キーと検索の種類を実際の用途に合わせ、メモリ・更新コスト・検索速度を比べます。
- 実装や学習は `BitVector -> rank/select -> LOUDS` の順に進められます。

---

## 片付け

この資料ではコンテナも外部サービスも使いません。サンプルは単一ファイルの Go プログラムです。保存した作業ディレクトリがあれば、使い終わったら削除してください。

---

## 参考文献

- [Mozc: Google 日本語入力（LOUDS の実社会での活用例）](https://github.com/google/mozc)
- [Apache Lucene FST（有限状態トランスデューサ辞書）](https://lucene.apache.org/core/9_12_0/core/org/apache/lucene/util/fst/package-summary.html)
- [Go スライス: 使い方と内部構造](https://go.dev/blog/slices-intro)
