> このファイルは `npm.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# 証拠の集め方 —— npm（pnpm）

`SKILL.md` の軸の定義と合わせて読む。このリポジトリの npm の側は
`node_tools` イメージである: [`docker/tools/node/`](../../../../docker/tools/node/) は、版が `mise.toml` の写しである
`package.json` と、推移的な依存をすべて版と integrity で固定する `pnpm-lock.yaml` を持つ。ここでは
2つの窓が出会い、どちらが候補を捕まえたかで、トリアージが何のためかが決まる:

| 捕まえたもの | 覆う範囲 | トリアージが供給する先 |
| --- | --- | --- |
| `make tool-cooldown-gate` | `mise.toml` に `npm:` の key として宣言した直接の依存 | 日付付きの `.github/tool-cooldown-bypass.toml` の項目の `reason` |
| pnpm の `minimumReleaseAge`（`make node-tools-lock` が失敗する） | lockfile へ解決された推移的な依存 | 上書きするものは無い —— 下の壁を見る |

**推移的な窓には、このリポジトリでは版ごとの例外が無い。**
`minimumReleaseAgeExclude` は `make versions-apply` が直接の依存から書き、
`make versions-check` が検査するので、手で足した項目はゲートで落ちる。推移的な候補の LOW のスコアは
「寝たら採って安全」を意味し、「今採れ」を意味しない。

候補を install しない: `pnpm install` / `npm install` は lifecycle の script を走らせ、install script を
走らせること*そのもの*が npm の攻撃である。代わりに registry のメタデータと tarball を読む。

準備:

```sh
PKG=<package>          # e.g. markdownlint-cli2, or @scope/name
CAND=<candidate>       # e.g. 0.24.1
BASE=<baseline>        # the version in docker/tools/node/pnpm-lock.yaml
WORK="$SCRATCH/npm-$(echo "$PKG" | tr '/@' '--')"; mkdir -p "$WORK"; cd "$WORK"
curl -fsSL "https://registry.npmjs.org/$PKG" > meta.json
jq -r --arg c "$CAND" --arg b "$BASE" '.time[$c], .time[$b]' meta.json
```

## 軸 P —— 発行者

```sh
jq -r --arg v "$CAND" '.versions[$v]._npmUser.name' meta.json
jq -r '[.versions[]._npmUser.name] | group_by(.) | map({(.[0]): length}) | add' meta.json
jq -r '.maintainers[].name' meta.json
```

- 候補の `_npmUser` が、それより前の版を一度も公開していなければ、それが所見である。
- 候補の直前に足された maintainer、または長く眠っていた package が1日に2回
  公開することは、説明されるまで `2` である。

## 軸 A —— 成果物と source

```sh
jq '.versions[env.CAND].dist | {integrity, attestations}' --arg CAND "$CAND" meta.json
# 404 は「attestation を持たない」の意味である（取得の失敗ではない）
if curl -fsS "https://registry.npmjs.org/-/npm/v1/attestations/$PKG@$CAND" -o att.json; then
  jq '.attestations[].predicateType' att.json
else
  echo "no attestations"
fi
jq -r --arg v "$CAND" '.versions[$v].gitHead // "none"' meta.json
```

- SLSA の provenance の attestation は、tarball をビルドした source のリポジトリ、commit、workflow を
  名指す。その commit が上流の既定ブランチに在ることを確かめる（`gh api repos/<owner>/<repo>/compare/<default>...<sha>`）。
- attestation も `gitHead` も無ければ、残るのは tarball そのものだけである: それをタグの
  source と比べる（下）。どちらもできなければ、軸は `?` である。
- lockfile の `integrity` は、lock を書いた後にバイトが変わっていないことを証明する。それがどう
  作られたかについては何も言わない。

## 軸 D —— 実際に何が変わったか

```sh
for v in "$BASE" "$CAND"; do
  url=$(jq -r --arg v "$v" '.versions[$v].dist.tarball' meta.json)
  mkdir -p "$v" && curl -fsSL "$url" | tar -xz -C "$v"
done
diff -ruN "$BASE/package" "$CAND/package" > range.diff; wc -l range.diff
grep -nE '^\+.*(process\.env|child_process|execSync|spawn\(|eval\(|new Function|atob\(|Buffer\.from\([^)]*base64|https?://[0-9]+\.|\.npmrc|GITHUB_TOKEN)' range.diff | head -40
```

- 走るのは tarball である。同梱の `dist/` や minify されたファイルの変更で、同じ範囲の上流の source に
  対応する変更の無いものは、最も強い信号の所見である —— `3` と採点する。
- `markdownlint-cli2` と `commitlint` はリポジトリのファイルを読む。新しい外向きの通信は、
  どちらにとっても不釣り合いである。

## 軸 S —— 依存と能力の面

```sh
for v in "$BASE" "$CAND"; do
  jq --arg v "$v" '.versions[$v]
    | {lifecycle: (.scripts // {} | with_entries(select(.key | test("^(pre|post)?install$|^prepare$")))),
       bin, dependencies, optionalDependencies, os, cpu}' meta.json > "$v.surface.json"
done
diff "$BASE.surface.json" "$CAND.surface.json"
```

- `scripts` の残り（lint や test など）は install 時に走らないので、ここでは見ない。
- **新しい `preinstall` / `install` / `postinstall`** は、ここでは設計上 install を落とす
  （空の許可一覧の `strictDepBuilds`）ので、黙って走ることはできない —— それでもこの軸では `3`
  である: install の時のコードを要し始めた package は、攻撃の形である。
- 新しい依存は新しい候補である。それぞれが lockfile に入り、同じ推移的な窓に
  捕まる。報告の中で名指す。

## 報告の注記

- **暴露面**: 道具はリポジトリをマウントした `node_tools` のコンテナの中で走り、
  `RUNNER_MODE=container` は呼び出し元の `GITHUB_TOKEN` をそこへ渡す（`.makefiles/runner.mk`）。
  ビルド時だけではなく、token に手の届くビルド時・開発時として報告する。
- `make node-tools-lock` が拒まれたときは、pnpm がどの package と版を名指したかと、
  答えは窓を待つか、木が寝ている版へ直接の依存を固定することだと述べる。
