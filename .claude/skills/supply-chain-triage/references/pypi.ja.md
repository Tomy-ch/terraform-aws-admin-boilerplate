> このファイルは `pypi.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# 証拠の集め方 —— PyPI（uv）

`SKILL.md` の軸の定義と合わせて読む。このリポジトリの PyPI の側は
`python_tools` イメージとホストの venv である: [`python/graphify.in`](../../../../python/graphify.in) は、
版が `mise.toml` の写しである直接の依存を持ち、
[`python/pylock.graphify.toml`](../../../../python/pylock.graphify.toml) は推移的な依存をすべて、版、
wheel のファイル名、sha256、upload の時刻で固定する。ここでは2つの窓が出会い、どちらが
候補を捕まえたかで、トリアージが何のためかが決まる:

| 捕まえたもの | 覆う範囲 | トリアージが供給する先 |
| --- | --- | --- |
| `make tool-cooldown-gate` | `mise.toml` に `pypi:` の key として宣言した直接の依存 | 日付付きの `.github/tool-cooldown-bypass.toml` の項目の `reason` |
| `make py-lock` の推移的な窓（`--exclude-newer`）。`make py-lock-check` がオフラインで再検査する | lockfile へ解決された推移的な依存 | 上書きするものは無い —— 下の壁を見る |

**推移的な窓には、このリポジトリでは版ごとの例外が無い。** `make py-lock` が例外にするのは
`python/graphify.in` から読んだ直接の依存だけで、`make py-lock-check` は窓の内側に upload された
推移的な wheel を落とす。推移的な候補の LOW のスコアは「寝たら採って
安全」を意味し、「今採れ」を意味しない。

候補を install しない: `pip install`、`uv pip install`、`uv tool install`、`pipx` を使わない。ここでは
wheel だけを受け付けるので build backend は走らないが、package を import するとそのコードが走る。代わりに
メタデータを読み、wheel を展開する。

準備:

```sh
PKG=<package>          # e.g. graphifyy
CAND=<candidate>       # e.g. 0.9.131
BASE=<baseline>        # the version in python/pylock.graphify.toml
WORK="$SCRATCH/pypi-$PKG"; mkdir -p "$WORK"; cd "$WORK"
curl -fsSL "https://pypi.org/pypi/$PKG/json" > meta.json
jq -r --arg c "$CAND" --arg b "$BASE" '[$c, $b][] as $v | "\($v) \(.releases[$v] | map(.upload_time_iso_8601) | min)"' meta.json
```

## 軸 P —— 発行者

PyPI の JSON は upload した者を名指さない。発行者が見えるのは、Trusted Publisher の upload
（PEP 740）の provenance を通してだけで、ファイルごとである:

```sh
FILE=$(jq -r --arg v "$CAND" '.releases[$v][] | select(.packagetype == "bdist_wheel") | .filename' meta.json | head -1)
# 404 は「provenance を持たない」の意味である（取得の失敗ではない）
curl -fsS "https://pypi.org/integrity/$PKG/$CAND/$FILE/provenance" -o prov.json \
  && jq '.attestation_bundles[].publisher' prov.json || echo "no provenance"
```

- 発行者（リポジトリと workflow）を baseline のものと比べる。候補でリポジトリか
  workflow が違えば、それが所見である。
- どちらの版にも provenance が無ければ、軸は `0` ではなく `?` のままである。

## 軸 A —— 成果物と source

- provenance の bundle は、wheel をビルドした source のリポジトリと commit を名指す。その
  commit が上流の既定ブランチに在ることを確かめる（`gh api repos/<owner>/<repo>/compare/<default>...<sha>`）。
- provenance が無ければ、wheel の中身をタグの source と比べる（軸 D）。どちらも
  できなければ、軸は `?` である。
- lockfile の sha256 は、lock を書いた後にバイトが変わっていないことを証明する。それがどう作られたかに
  ついては何も言わない。

## 軸 D —— 実際に何が変わったか

```sh
for v in "$BASE" "$CAND"; do
  url=$(jq -r --arg v "$v" '.releases[$v][] | select(.packagetype == "bdist_wheel") | .url' meta.json | head -1)
  mkdir -p "$v" && curl -fsSLo "$v.whl" "$url" && unzip -q -o "$v.whl" -d "$v"
done
diff -ruN "$BASE" "$CAND" > range.diff; wc -l range.diff
grep -nE '^\+.*(subprocess|os\.system|eval\(|exec\(|base64|urllib|requests\.|socket|https?://[0-9]+\.|GITHUB_TOKEN|\.pth)' range.diff | head -40
```

- 走るのは wheel である。同梱のファイルの変更で、同じ範囲の上流の source に対応する変更の無いものは、
  最も強い信号の所見である —— `3` と採点する。
- 新しい最上位の `*.pth` ファイルは、venv のインタプリタが起動するたびに走る。説明されるまで `3` として
  扱う。
- graphify はリポジトリのファイルを読み、このリポジトリが使う AST の抽出にネットワークを要しない。
  新しい外向きの通信は不釣り合いである。

## 軸 S —— 依存と能力の面

```sh
for v in "$BASE" "$CAND"; do
  sed -n '/^Requires-Dist:/p' "$v"/*.dist-info/METADATA > "$v.requires.txt"
  cat "$v"/*.dist-info/entry_points.txt > "$v.entry.txt" 2>/dev/null || : > "$v.entry.txt"
done
diff "$BASE.requires.txt" "$CAND.requires.txt"; diff "$BASE.entry.txt" "$CAND.entry.txt"
```

- 新しい依存は新しい候補である。それぞれが lockfile に入り、同じ推移的な窓に
  捕まる。報告の中で名指す。
- sdist しか出さない依存は、設計上 `make py-lock` を落とす（`--only-binary :all:`）。それを
  lock が動けない理由として報告し、回避すべきものとしては報告しない。

## 報告の注記

- **暴露面**: ホストでは、道具はリポジトリへの書き込み権限を持つ作業端末で、開発者の権限で
  `tmp/python-tools/venv` から走る。コンテナでは、リポジトリをマウントして
  走る。ビルド時だけではなく、リポジトリへの書き込み権限に手の届く開発時として報告する。
- `make py-lock` が拒まれたときは、uv がどの package と版を名指したかと、答えは
  窓を待つか、木が寝ている版へ直接の依存を固定することだと述べる。
