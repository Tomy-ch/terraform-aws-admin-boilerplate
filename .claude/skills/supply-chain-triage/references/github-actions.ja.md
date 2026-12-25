> このファイルは `github-actions.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# 証拠の集め方 —— GitHub Actions

`SKILL.md` の軸の定義と合わせて読む。これは4つの軸がすべて答えられるエコシステムである。成果物が
公開リポジトリの commit の範囲*そのもの*だからである —— 本物の差分、本物の作者、確かめられるタグと
commit の関係がある。暴露面も最も高い区分である: action は、自前のコードが1つも実行される前に、
ジョブの `GITHUB_TOKEN` と、その step が受け取る `secrets` を持って走る。

準備:

```sh
ACT=<owner/repo>       # e.g. actions/checkout
CAND=<candidate tag>   # the tag the skill wants to pin, e.g. v5.1.0 or v5
BASE_SHA=<baseline>    # the SHA currently in .github/actions-pin.toml
export GITHUB_TOKEN="$(gh auth token)"
WORK="$SCRATCH/gha-$(echo "$ACT" | tr / -)"; mkdir -p "$WORK"; cd "$WORK"
```

baseline は一つ前のタグではなく、**lockfile の SHA** である。それが今 workflow の走らせているものであり、
lockfile がリポジトリにとってのその正本である:

```sh
grep -n "$ACT" .github/actions-pin.toml
```

## まず軸 A —— タグの付け替えの確かめ

ここではこの軸をほかより先に行う。安く、実際の事件はこれで見つかったからである。Git のタグは
可変である。既に信頼しているタグを悪意ある commit へ付け替えることが、`tj-actions/changed-files`（2025）を
襲った攻撃であり、それを見えるようにするのが lockfile である。

```sh
# what the tag resolves to now (annotated tags: ^{} is the dereferenced commit)
git ls-remote "https://github.com/$ACT" "refs/tags/$CAND" "refs/tags/$CAND^{}"

# is that commit on the default branch?
NEW_SHA=<from above>
gh api "repos/$ACT/compare/$(gh api repos/$ACT -q .default_branch)...$NEW_SHA" -q '.status'
```

次のどちらかなら、ただちに `3` と採点する:

- **`.github/actions-pin.toml` に既に記録したタグが、今は別の SHA を指している。** 版の参照は
  変わっていないのにコードが変わった。それは更新ではなく、差し替えである。
- **タグの commit が既定ブランチから辿れない**（`compare` が `diverged` を返す、または commit が
  祖先でない）。release はブランチから切られる。ブランチから外れてぶら下がるタグは、説明すべき
  release の手順の異常か、攻撃のどちらかである。

そのうえで、release そのものが裏付けられているか、誰によってかを確かめる:

```sh
gh api "repos/$ACT/releases/tags/$CAND" -q '{tag: .tag_name, author: .author.login, created: .created_at, published: .published_at, draft, prerelease}'
gh api "repos/$ACT/tags" -q '.[] | select(.name=="'"$CAND"'") | .commit.sha'
```

`author` が過去の release の作者と違う release、または `created_at` と `published_at` が
大きく離れた release は、P の観察である —— 下へ持ち越す。

## 軸 P —— 発行者

```sh
gh api "repos/$ACT" -q '{owner: .owner.login, archived, fork, disabled, pushed_at, default_branch}'
gh api "repos/$ACT/compare/$BASE_SHA...$NEW_SHA" \
  -q '.commits[] | "\(.sha[0:8]) \(.author.login // "?") / \(.commit.author.name) \(.commit.verification.verified)"'
gh api "repos/$ACT/commits?per_page=100" -q '[.[].author.login] | group_by(.) | map({(.[0]): length}) | add'
```

- 候補の範囲の `login` で、リポジトリの最近の履歴に現れないものが所見である。
- ほかでは commit に署名しているリポジトリで `verification.verified` が並んで false なら `2` である。
- **アーカイブされたか新しく移管された**リポジトリの action がまだ参照されているなら、この版の
  スコアに関わらず報告に値する、続いている危険である。

## 軸 D —— 実際に何が変わったか

比較は本物の commit の範囲である。全部読む。これらの差分は小さい。

```sh
gh api "repos/$ACT/compare/$BASE_SHA...$NEW_SHA" -q '.files[] | "\(.status)\t\(.changes)\t\(.filename)"'
gh api "repos/$ACT/compare/$BASE_SHA...$NEW_SHA" -q '.commits[].commit.message' | head -20
```

効いてくるファイルについては、patch そのものを取得する:

```sh
gh api "repos/$ACT/compare/$BASE_SHA...$NEW_SHA" \
  -H 'Accept: application/vnd.github.v3.diff' > range.diff
grep -nE '^\+.*(process\.env|ACTIONS_RUNTIME_TOKEN|GITHUB_TOKEN|child_process|execSync|eval\(|atob\(|curl |wget |base64 -d|/proc/self|memdump|https?://[0-9]+\.)' range.diff | head -40
```

action の形は3つで、payload の在る場所も3つである:

- **JavaScript の action**（`runs.using: node*`）: 走るのは `dist/` の下に commit された bundle で、
  レビューされるのは `src/` である。**対応する `src/` の変更の無い `dist/` の変更は、このエコシステムで
  最も強い信号の所見である —— `3` と採点する。** 逆に、bundle が source と整合することを、
  仮定せずに確かめる:

  ```sh
  awk '/^diff --git/{f=$0} /^\+/{if (f ~ /dist\//) d++; if (f ~ /src\//) s++} END{print "dist+:", d+0, "src+:", s+0}' range.diff
  ```

  `src+` が0か0に近いのに対して `dist+` が大きいのが、引き上げるべき形である。

- **composite の action**（`runs.using: composite`）: `action.yml` に足された `run:` の step をすべて読む。
  新しい shell の step は、ジョブの資格情報を持った任意のコードの実行である。

- **Docker の action**（`runs.using: docker`）: `image:` か `Dockerfile` が変わったら、分析は
  `references/docker-images.md` へ移り、同じ証拠の薄さの但し書きが付く。

範囲の中の `.github/workflows/` の変更も読む: 上流のリポジトリの `pull_request_target`、新しい `secrets`
の参照、self-hosted runner は、*彼らの* release がどう作られるかに効く。それが、信頼している
経路である。

## 軸 S —— 依存と能力の面

```sh
gh api "repos/$ACT/contents/action.yml?ref=$NEW_SHA" -q '.content' | base64 -d > action.new.yml
gh api "repos/$ACT/contents/action.yml?ref=$BASE_SHA" -q '.content' | base64 -d > action.old.yml
diff action.old.yml action.new.yml
```

- 新しい `inputs` はたいてい無害である。URL や token を指す新しい**既定値**は無害ではない。
- JS の action の `package.json` が依存を得たなら、bundle は今やどこか別の場所のコードを運んでいる
  —— その依存に同じ軸を当てる。
- **追加された通信先に注目する。** このリポジトリの workflow は `bullfrogsec/bullfrog` を
  `egress-policy: block` で走らせ、許可先は `.github/egress.toml` が宣言して
  `make egress-check` が突合する。**宣言に無い宛先は落ちる** —— 事後に見えるのではなく、
  塞がれる。action の更新が新しい宛先を要求しているなら、それは宣言を1つ増やす判断であり、
  そこが審査の場所である。

## 報告の注記

- 暴露面の行は常に最も高い区分である: **ジョブの資格情報を持って CI で実行される**。
- `/actions-pin` が一つ前へ戻す規則を経てこのスキルに来たときは、どの代わりが在るかを述べる —— 同じ major の
  最も新しい寝かせた正確な版は、たいてい今すぐ採れ、上書きをまったく要しない。
  ここでの HIGH のスコアには安い答えがある。
- 軸 A が付け替えられたタグを見つけたなら、それは版の判断ではなく上流のセキュリティの出来事である。
  古い SHA と新しい SHA、影響を受ける workflow のファイル（`grep -rn "$ACT" .github/`）を名指し、
  報告できるようにし、現在の固定を監査できるようにする。
