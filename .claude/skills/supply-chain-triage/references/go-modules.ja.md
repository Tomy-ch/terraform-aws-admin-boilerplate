> このファイルは `go-modules.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# 証拠の集め方 —— Go modules

`SKILL.md` の軸の定義と合わせて読む。Go はいつもの釣り合いを逆さにする:
完全性はほとんどただである —— `go.sum` と module proxy の checksum database が既に持っている。
freshness の側は `make go-cooldown-gate` が見ており（`go.mod` の差分で追加・更新された direct の
module が cooldown 窓を満たすか）、棚卸しは `make go-cooldown-audit` である。
**窓を外す判断は、その1回の判断として現れる** —— そこがこの triage の場所である。

押さえておく帰結は2つ:

- **lifecycle の script が無い。** `go get` は module のコードを走らせない。install の hook の
  攻撃の類は存在しないので、軸 D の注意は*後で*走るコードに向ける: `init()`
  関数、`//go:embed` の blob、`go:generate` の指示、build constraint に隠れたファイル。
- **`go.mod` / `go.sum` が `CODEOWNERS` に在るのは、まさにレビューが新しさの唯一の制御だからである。**
  ここでのトリアージは道具立てのゲートの補いではない —— それ*が*ゲートである。

準備:

```sh
MOD=<module-path>      # e.g. github.com/owner/repo
CAND=<candidate>       # e.g. v1.9.0
BASE=<baseline>        # the version in go.mod
WORK="$SCRATCH/go-$(echo "$MOD" | tr / -)"; mkdir -p "$WORK"; cd "$WORK"
go list -m -versions "$MOD"
curl -fsSL "https://proxy.golang.org/$(echo "$MOD" | tr 'A-Z' 'a-z')/@v/$CAND.info"
```

## 軸 P —— 発行者

module には発行者のアカウントが無い。VCS の履歴が発行者の記録である。

```sh
git clone --filter=blob:none --no-checkout "https://$MOD" repo 2>/dev/null; cd repo
git log --format='%an <%ae> %d' "$BASE".."$CAND" | sort -u
git log --format='%an' "$BASE" | sort | uniq -c | sort -rn | head   # who normally commits here
gh api "repos/<owner>/<repo>" -q '{owner: .owner.login, archived, fork, pushed_at}'
cd "$WORK"
```

- 候補の範囲の committer で、プロジェクトの履歴のどこにも現れないものが P の所見である。
- **所有者の変更やアーカイブ**を確かめる —— 移管されたかアーカイブされたリポジトリで、module のパスが
  まだ解決するなら、乗っ取りの形をした状況である。
- 既定ブランチの祖先でない commit を指すタグは、下の軸 A に属する。

## 軸 A —— 成果物と source

ほとんどはただで答えられるが、*狭く*答えられる —— `0` と採点する前に限界を読む。

```sh
# the proxy's recorded hashes; sum.golang.org is consulted automatically on download
go mod download -x -json "$MOD@$CAND" | jq '{Version, Info, Zip, Sum, GoModSum}'
```

- `sum.golang.org` への収録と、一致する `go.sum` は、成果物が**公開の後に差し替えられていない**ことと、
  その版が proxy の中で不変であることを証明する。環境の中にそれを弱めるものが無いことを確かめる:
  `go env GOFLAGS GONOSUMDB GOPRIVATE GOINSECURE GONOSUMCHECK` は空であるべきで、このリポジトリは
  どれも設定していない。
- **これは無害さを証明しない。** 悪意を持って公開された版は、検証可能に、不変に
  悪意を持つ。「公開の後に改ざんされていない」に `0` を付け、本当の問いは軸 D に運ばせる。
- より鋭い A の問いは、module の zip が VCS のタグと一致するかである。比べる:

  ```sh
  unzip -q "$(go env GOMODCACHE)/cache/download/$(echo "$MOD" | tr 'A-Z' 'a-z')/@v/$CAND.zip" -d zip
  git -C repo checkout -q "$CAND" 2>/dev/null || git -C repo checkout -q "v${CAND#v}"
  diff -rq "zip/$MOD@$CAND" repo --exclude='.git' | grep -v '^Only in repo' | head -30
  ```

  zip の中のファイルでタグに対応するものが無ければ `3` である。タグが無いかリポジトリに
  届かなければ、A は `?` である —— 透明性ログだけではこれに答えない。

## 軸 D —— 実際に何が変わったか

zip の差分ではなく VCS の差分を読む。同じ中身に、作者とメッセージが
付いている。

```sh
cd repo && git log --oneline "$BASE".."$CAND" | head -40
git diff --stat "$BASE".."$CAND" | tail -20
git diff "$BASE".."$CAND" | head -500
```

そのうえで、範囲を Go の形の署名に絞って grep する:

```sh
git diff "$BASE".."$CAND" -U0 | grep -nE '^\+.*(os/exec|exec\.Command|net\.Dial|http\.(Get|Post|NewRequest)|os\.Getenv|os\.ReadFile\("/|unsafe\.|//go:embed|//go:generate|syscall\.|import "C")' | head -40
git diff "$BASE".."$CAND" --name-only | grep -E '_(linux|darwin|windows)\.go$|^\.github/' | head
git diff "$BASE".."$CAND" -U0 | grep -nE '^\+func init\(' | head
cd "$WORK"
```

それぞれが何のためか:

- **`func init()` の追加** —— module のコードが import されただけで走る唯一の場所。`init()` を
  持たなかったライブラリに新しく現れたら、全部読むに値する。
- プロセスを起こす理由も cgo へ降りる理由も無い package の中の **`os/exec`、`syscall`、`import "C"`**。
- **新しい blob の `//go:embed`**、またはツリーの中の新しい binary ファイル —— source を読めるままに
  保たなければならないときの payload の運び手。
- **`//go:generate`** —— 開発の間に、開発者の資格情報で走る。
- **プラットフォームの接尾辞や build tag の付いたファイル**。一部の対象でだけコンパイルされ、
  何気ないレビューアからコードを隠すのに最も楽な場所である。
- **公開された範囲の中の `.github/` の変更** —— release の手順そのものが走らせる workflow。

vendored のツリーは大きさの罠である: `vendor/` の変動が `--stat` を占める。読むときは除く
（`git diff "$BASE".."$CAND" -- . ':(exclude)vendor'`）が、まったく無視はしない —— 上流の更新で
説明されない vendored ファイルの編集は所見である。

## 軸 S —— 依存と能力の面

```sh
diff <(go mod download -json "$MOD@$BASE" | jq -r .GoMod | xargs cat 2>/dev/null) /dev/null >/dev/null 2>&1
cd repo && git diff "$BASE".."$CAND" -- go.mod go.sum | head -60; cd "$WORK"
```

新しく要求された module ごとに、それが何かを確かめる: 最近作られ、タグが1つで履歴の無い package が、
成熟した依存に引き込まれているなら、npm が見るのと同じ密輸の型である。候補が `main` package や、
リポジトリがそれからビルドすることになる `cmd/` の binary を足すかどうかも記す。

最後に、到達性の問いを立てる —— ただしその限界を読む:

```sh
make govulncheck
```

きれいな結果は、*既知の* advisory に到達しないことを意味する。**その代償を明示する** —— Go の脆弱性
データベースがまだ取り込んでいない advisory は、所見を1つも生まない。つまりこの結果は、今週
publish されたものについて何も言っていない。triage が置かれているのはまさにその状況である。
裏付けとして使い、答えとして使わない。

`make govulncheck` は `scripts/` のコードの呼び出し経路が届くものだけを報告し、ゲートしない。
呼び出し経路に関わらず依存に在る既知脆弱性は `make trivy-fs`（報告のみ）と `make trivy-fs-release`
（リリース昇格ゲート）が見る。
