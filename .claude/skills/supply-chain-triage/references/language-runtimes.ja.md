> このファイルは `language-runtimes.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# 証拠の集め方 —— 言語ランタイム（`core:go` / `core:node` / `core:python`）

`SKILL.md` の軸の定義と合わせて読む。ここでの候補は、`mise.toml` に `core:` の key として宣言された
ランタイムで、`make tool-cooldown-candidate`（`mise.toml` を編集する前）か
`make tool-cooldown-gate`（pull request の上）が捕まえたものである。窓は、Go では
go.dev の release のページの日付（その翌日の 00:00 UTC）から、Node では `nodejs/node` の Release から、
Python では python.org の release の記録の `release_date` から数える
（`scripts/README.md` の `tool-cooldown/` の行）。

ランタイムを module や package と分けるもの:

- **成果物は、ほかのすべてを走らせるビルド済みの道具立てである。** 侵害されたランタイムは
  install の hook を要しない。それがコンパイラでありインタプリタである。だから baseline は常に
  呼び出し元が保つ版であり、移りはたいてい同じ minor の線の上の patch の release である。
- **発行者はアカウントではなくプロジェクトである。** release は、少数の名の知れた release チームが
  決まった間隔で切る。そのチームの外か、その間隔の外の release が P の所見である。
- **公開の時刻が無いことは、窓の問いではない。** `tool-cooldown` が公開の時刻を読めなかったなら、
  bypass は当てはまらず、どのトリアージのスコアもそれを変えない —— 先に取得元を
  直さなければならない。ここでのトリアージが答えるのは「版が窓の内側にある」ことだけである。

候補を実行しない: mise で install しない、取得した `go` / `node` / `python` の
binary を走らせない、Go を source からビルドしない（`gorebuild` も含む —— 候補のビルドを走らせる）。
取得して読むだけにする。

準備:

```sh
RT=<go|node|python>
PLATFORM=<os-arch>     # the host mise installs for: go darwin-arm64 / linux-amd64, node darwin-arm64 / linux-x64
CAND=<candidate>       # e.g. 1.27.5 / 26.14.0
BASE=<baseline>        # see below — never read it from a mise.toml that already carries CAND
WORK="$SCRATCH/rt-$RT-$CAND"; mkdir -p "$WORK"
git show "<base-ref>:mise.toml" | grep -nE "^\"?(core:)?$RT\"? *="   # from the repository root
```

baseline は移りの前の固定である: `make tool-cooldown-candidate` が候補を保留したときは
作業ブランチの `mise.toml`（編集の前に走る）、pull request の `make tool-cooldown-gate` が保留したときは
base の revision の `mise.toml`。base にそのランタイムの宣言が無ければ、baseline は無く、D は `?` である。

差分は、切り詰める API の compare の表示ではなく、source の手元の clone から読む。
clone は部分的で、読むだけである。その中の何もビルドも実行もしない。

## Go

### 軸 P —— 発行者

```sh
curl -fsSL https://go.dev/doc/devel/release | grep -nE "go$CAND|go$BASE" | head
gh api "repos/golang/go/commits/go$CAND" -q '{author: .commit.author.name, committer: .commit.committer.name, date: .commit.committer.date}'
gh api "repos/golang/go/commits/go$BASE" -q '{author: .commit.author.name, committer: .commit.committer.name}'
```

- release の commit は `[release-branch.goX.Y] goX.Y.Z` の版の上げで、release の自動化
  （`Gopher Robot`）が作者でも committer でもある。baseline と同じ身元なら連続性である。release の commit の
  人の名前や見慣れない名前が所見である。
- minor の release は月ごとの律動で出て、セキュリティの修正はしばしば golang-announce の一覧で
  予告される。律動の外の予告の無い release は、それだけでは侵害ではない —— D を読む。

### 軸 A —— 成果物と source

```sh
FILE="go$CAND.$PLATFORM.tar.gz"   # what mise fetches on this host
curl -fsSL 'https://go.dev/dl/?mode=json&include=all' | jq -r --arg f "$FILE" '.[].files[] | select(.filename == $f) | .sha256' > "$WORK/want.sha256"
curl -fsSLo "$WORK/$FILE" "https://dl.google.com/go/$FILE"
shasum -a 256 "$WORK/$FILE"; cat "$WORK/want.sha256"
curl -fsS "https://sum.golang.org/lookup/golang.org/toolchain@v0.0.1-go$CAND.$PLATFORM"
gh api "repos/golang/go/compare/release-branch.go${CAND%.*}...go$CAND" -q '.status, .behind_by'
```

- 取得した archive は、go.dev の一覧の `sha256` に一致しなければならない。その一覧は取得と同じ
  出所から来るので、一致が証明するのは mise が install するバイトが Google の一覧に載るバイトだということであり、
  それがどこから来たかではない。それだけで A を採点しない。
- module proxy を通して配られる道具立て（`golang.org/toolchain`）は `sum.golang.org` に
  記録されており、その zip が公開の後に差し替えられていないことを証明する —— module と同じ狭い主張である
  （`references/go-modules.md` の軸 A）。それは同じ release の別の包みであって、上の archive では
  ない。
- タグは `release-branch.goX.Y` の上の commit を指さなければならない: compare の status が `behind` か
  `identical` である。`diverged` か `ahead` はタグがブランチから外れていることを意味し、`3` である。
- Go の道具立ては再現可能にビルドされるが、それを確かめるにはビルドし直すことになり、このスキルは
  それをしない。採点せずにそう述べる。

### 軸 D —— 実際に何が変わったか

```sh
git clone -q --filter=blob:none --no-checkout --single-branch -b "release-branch.go${CAND%.*}" https://go.googlesource.com/go "$WORK/go"
cd "$WORK/go"
git log --oneline "go$BASE..go$CAND"
git diff --stat "go$BASE" "go$CAND" | tail -5
git diff "go$BASE" "go$CAND" > "$WORK/go.diff" && wc -l "$WORK/go.diff"   # a non-zero exit means D is ?
```

- `go.diff` を vendored のツリーも含めて全部読む。それが D を採点する証拠である。`git diff` が
  失敗した（解決しないタグ、取得できなかった blob）か、差分が大きすぎて
  読めないなら、D は `0` ではなく `?` である。
  `SKILL.md` の侵害の署名もそこで探す。
- minor の release は cherry-pick の一覧で、どれも `[release-branch.goX.Y]` に `Fixes #N`/
  `Updates #N` の行を伴う。それらを、release のページの候補の行とその milestone
  （`https://github.com/golang/go/issues?q=milestone:Go$CAND`）に突き合わせる。issue の無い commit、または
  notes が触れない `src/cmd/dist`、`src/cmd/go/internal/toolchain`、`misc/`、release の script の下の変更が、
  D の所見である。

### 軸 S —— 面

minor の release は依存を足さない。`src/go.mod` / `src/cmd/go.mod` が、notes の名指す
vendored の `golang.org/x/*` の上げだけで動いたことを確かめる:

```sh
git diff --stat "go$BASE" "go$CAND" -- 'src/go.mod' 'src/cmd/go.mod' 'src/vendor' 'src/cmd/vendor'
```

## Node

### 軸 P —— 発行者（Node）

```sh
gh api "repos/nodejs/node/releases/tags/v$CAND" -q '{author: .author.login, published_at}'
AT=<published_at of the candidate>
gh api --paginate "repos/nodejs/node/releases?per_page=100" -q '.[] | select(.draft == false and (.published_at | type) == "string" and (.tag_name | startswith("v'"${CAND%%.*}"'.")) and .published_at < "'"$AT"'") | .author.login'   # a non-zero exit means P is ?
```

- Release の作者は、候補より前に同じ major の線で release を切ったことのある者であるべきである。
  一度もしたことのない login が所見である。採点の前に A を読む。人を release チームに結びつけるのは
  署名の鍵だからである。`gh api` が非0で終わったなら、部分的な一覧は証拠ではなく、
  P は `?` である。

### 軸 A —— 成果物と source（Node）

```sh
FILE="node-v$CAND-$PLATFORM.tar.gz"   # what mise fetches on this host
curl -fsSLo "$WORK/pubring.kbx" https://github.com/nodejs/release-keys/raw/HEAD/gpg/pubring.kbx
curl -fsSLo "$WORK/SHASUMS256.txt.asc" "https://nodejs.org/dist/v$CAND/SHASUMS256.txt.asc"
curl -fsSLo "$WORK/$FILE" "https://nodejs.org/dist/v$CAND/$FILE"
gpgv --keyring="$WORK/pubring.kbx" --output "$WORK/SHASUMS256.txt" < "$WORK/SHASUMS256.txt.asc"
cd "$WORK" && grep " $FILE\$" SHASUMS256.txt | shasum -a 256 -c -
```

- `SHASUMS256.txt.asc` は releaser の鍵で署名されている。`nodejs/release-keys` の keyring の鍵による
  正しい署名と、その行に一致する archive が、mise が install するバイトを release チームに
  結びつける。どの鍵が署名したかを記録する。誤った署名、keyring の外の署名者、
  一致しない archive は `3` である。`gpgv` が PATH に無ければ、A は `?` である。
- 署名は成果物を release チームに結びつけるのであって、source の commit にではない。タグが
  `vN.x` の release の線の上の commit を指していることも確かめる:
  `gh api "repos/nodejs/node/compare/v${CAND%%.*}.x...v$CAND" -q .status` が `behind` か `identical` である。

### 軸 D —— 実際に何が変わったか（Node）

```sh
git clone -q --filter=blob:none --no-checkout --single-branch -b "v${CAND%%.*}.x" https://github.com/nodejs/node "$WORK/node"
cd "$WORK/node"
gh api "repos/nodejs/node/releases/tags/v$CAND" -q .body > "$WORK/notes.md"
git log --oneline "v$BASE..v$CAND"
git diff --stat "v$BASE" "v$CAND" | tail -5
git diff "v$BASE" "v$CAND" > "$WORK/node.diff" && wc -l "$WORK/node.diff"   # a non-zero exit means D is ?
```

- `node.diff` と `notes.md` を、`deps/` も含めて全部読む。`git diff` が失敗したか、差分が
  大きすぎて読めない（V8 か OpenSSL の更新を含む minor の release はたいていそうである）なら、D は `0` ではなく `?` である。
- release notes を commit の一覧と突き合わせて読む。`deps/` の下の更新（V8、OpenSSL、npm、undici）は
  普通である。notes が名指さない `deps/` の変更、または release か署名の script に触れる
  `tools/` の下の変更が、D の所見である。

### 軸 S —— 面（Node）

Node は npm と corepack を同梱する。同梱の `deps/npm` か `deps/corepack` の版を変える release は
面の変化である。notes がそれを名指すことを確かめる。

## Python

mise は Python を、ビルド済みの python-build-standalone の archive から install する
（`mise.lock` の `tools.python` の url）。一方、窓は python.org の release の記録から数える。この
2つは別の成果物である: CPython の release が source で、archive はそれをサードパーティがビルドした
ものである。

```sh
curl -fsS "https://www.python.org/api/v2/downloads/release/?name=Python%20$CAND" \
  | jq '.[] | {name, is_published, pre_release, release_date, release_notes_url}'
```

- **P**: CPython の release は、その minor の線の release manager が切る。ほかの誰かが切ったか
  署名した release が所見である。python-build-standalone の archive は
  GitHub の artifact attestation（`mise.lock` の `provenance`）を持つ。それが
  `astral-sh/python-build-standalone` のリポジトリを名指すことを確かめる。
- **D**: changelog は `release_notes_url` である。予定された bugfix でも、changelog に名指された
  セキュリティの release でもない patch の release は、説明されるまで `2` である。
- **A**: archive はサードパーティのビルドであって、CPython の source の tarball ではない。上の
  attestation のほかに、そのバイトを CPython の source に結びつけるものは無く、軸は `?` である。

## これが答えられないこと

- binary がタグの source からビルドされたかどうか —— どちらのプロジェクトも、mise が使う取得物について
  provenance を公開しておらず、ビルドし直すことは範囲の外である。A は「誰が署名したか / 公開の後に
  差し替えられたか」については答えられ、「この commit からビルドされたか」については答えられない。
- `go` でも `node` でもないランタイムには、ここに手順が無い。`tool-cooldown` はそれを未解決として落とすので、
  トリアージがそれを入れるものになることは決してない。
