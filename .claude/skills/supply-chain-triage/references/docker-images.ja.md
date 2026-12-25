> このファイルは `docker-images.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# 証拠の集め方 —— Docker イメージ

`SKILL.md` の軸の定義と合わせて読む。**まず、そもそも走らせるかを決める。** これは最も証拠の薄い
エコシステムであり、その理由は構造にあって `images-pin` が既に記録している。可変のタグには問い合わせられる
履歴が無いので、registry が答えるのは「このタグが*今*何を指しているか」だけである。rebuild には
公開された source の差分が無い。

実際の帰結として、軸 D はしばしば `?` になり、軸 A もよくそうなる。すると判定は
INSUFFICIENT-EVIDENCE に落ちる —— つまり窓がそのまま効き、それは `images-pin` の rule 2 がトリアージなしで
既にしたことである。判断が本当にそれを必要とするときに走らせる:

- **rule 3** —— 前の lock の項目を持たない新しいイメージで、戻れる寝かせた digest が無く、
  `resolve` が閉じる側で失敗する。ここには「古い固定をそのまま保つ」という選択肢が無いので、待つことと
  `days=0` の bootstrap との選択への入力は証拠だけである。
- このイメージを名指す registry かベースイメージの advisory。
- セキュリティの修正を運ぶ rebuild を、時間に追われて採りたいとき。

定常の rule 2 の保留を正当化し直すために走らせない。

候補を `docker run` しない。pull してメタデータを調べるのはよい。実行するのはよくない。

準備:

```sh
IMG=<image:tag>        # e.g. golang:1.26.5-alpine, postgres:18.3-bookworm
BASE_DIGEST=<from docker/images-pin.toml, if any>
WORK="$SCRATCH/img-$(echo "$IMG" | tr :/ --)"; mkdir -p "$WORK"; cd "$WORK"
grep -n "$IMG" docker/images-pin.toml
docker buildx imagetools inspect "$IMG" --raw > index.json
docker buildx imagetools inspect "$IMG" --format '{{json .Manifest}}' > manifest.json
```

## 軸 P —— 発行者

イメージでは、「発行者」は名前空間と、その後ろのビルドの経路である。

```sh
# Official images live under library/ and are built by Docker's own infrastructure
case "$IMG" in */*) echo "third-party namespace";; *) echo "official (library/)";; esac
curl -fsSL "https://hub.docker.com/v2/repositories/library/${IMG%%:*}" 2>/dev/null | jq '{user, is_official: .is_official, last_updated}'
```

- **公式イメージ**（`golang`、`postgres`、`node`）は、Dockerfile が
  `docker-library/official-images` に公開されており、Docker のビルドの群が rebuild する。連続性は強く、
  P はたいてい `0` である。
- **サードパーティの名前空間**（`grafana/otel-lgtm`、ベンダーのイメージ）は、ベンダー自身の経路を通る。
  名前空間が lockfile の記録から変わっていないこと、リポジトリが新しく移管されていないことを確かめる。
  同じタグで名前空間が変わっていれば `3` である。
- GHCR のイメージでは、source のリポジトリ（下の `org.opencontainers.image.source`）を解決し、
  それに `references/github-actions.md` の P の確かめを当てる。

## 軸 A —— 成果物と source

公式イメージが実際に答えられるのはここであり、ほかのほとんどは答えられない。

```sh
docker buildx imagetools inspect "$IMG" --format '{{json .Provenance}}' 2>/dev/null | head -40
docker buildx imagetools inspect "$IMG" --format '{{json .Image.Config.Labels}}' | jq
```

- **OCI の source のラベル** —— `org.opencontainers.image.source` / `.revision` が、イメージを
  ビルドしたリポジトリと commit を名指す。在るなら、`references/github-actions.md` とまったく同じように、
  その commit が存在し既定ブランチに在ることを確かめる。それで軸が閉じる。
- **SLSA の provenance / attestation** —— `--format '{{json .Provenance}}'` は、発行者が作っていれば
  buildkit の attestation を返し、builder と source を名指す。発行者が cosign で署名しているなら、
  在ることを信じるのではなく検証する:

  ```sh
  cosign verify-attestation --type slsaprovenance "$IMG" 2>&1 | head -20
  ```

- **公式イメージ**: タグの Dockerfile は `docker-library/official-images` に在るので、attestation が
  無くても source を確かめられる —— タグがまだそこに載っていて、その `GitCommit` が上流と
  一致することを確かめる。
- ラベルも attestation も公式の掲載も無ければ、A は `?` である。そう述べる。`0` と採点しない。

**このリポジトリは配布用のイメージを作らない。** `docker/` に在るのは道具を走らせるための
ランナーのイメージだけで、署名も provenance も SBOM も出していない。したがってこの軸が見るのは、
ベースイメージそのもの —— `docker/images-pin.toml` が digest で固定している上流である
（[ADR-0503](../../../../docs/adr/0503-tool-execution-form.md)）。

## 軸 D —— 実際に何が変わったか

rebuild には source の差分が無いので、代わりは **package の単位の SBOM の差分**である。これは
実のところベースイメージの rebuild の本当の中身、つまりどの OS の package が動いたかである。

```sh
docker buildx imagetools inspect "$IMG" --format '{{json .SBOM}}' > sbom.new.json 2>/dev/null
jq -r '.SPDX.packages[]? | "\(.name)\t\(.versionInfo)"' sbom.new.json | sort > pkgs.new.txt
```

baseline と比べるには、**前の digest** を明示して指す —— タグはもうそれを指して
いない:

```sh
docker buildx imagetools inspect "${IMG%%:*}@$BASE_DIGEST" --format '{{json .SBOM}}' > sbom.old.json
jq -r '.SPDX.packages[]? | "\(.name)\t\(.versionInfo)"' sbom.old.json | sort > pkgs.old.txt
diff pkgs.old.txt pkgs.new.txt
```

読み方:

- **予想どおりの package だけが、上向きに、distro のセキュリティ更新と整合して動いた** → 無害の
  強い証拠。`0`。これは公式イメージの rebuild の普通の姿であり、トリアージが本当に窓を果たす
  ただ1つの場合である。
- **イメージが得る理由の無い package が現れた**（コンパイラ、ネットワークの道具、distroless の
  イメージの中の shell）→ `3`。
- **どちらの側にも SBOM が公開されていない** → `?`。下の config の比較へ戻る。それはより
  弱いが、無いよりはよい。

config と layer の比較は、いつでもできる:

```sh
docker buildx imagetools inspect "$IMG" --format '{{json .Image.Config}}' > cfg.new.json
docker buildx imagetools inspect "${IMG%%:*}@$BASE_DIGEST" --format '{{json .Image.Config}}' > cfg.old.json
diff <(jq -S '{Entrypoint,Cmd,Env,User,WorkingDir,ExposedPorts,Volumes}' cfg.old.json) \
     <(jq -S '{Entrypoint,Cmd,Env,User,WorkingDir,ExposedPorts,Volumes}' cfg.new.json)
diff <(jq -r '.history[]?.created_by' cfg.old.json) <(jq -r '.history[]?.created_by' cfg.new.json)
diff <(jq -r '.layers[].digest' manifest.json) /dev/null | head
```

- patch の rebuild で `Entrypoint` / `Cmd` / `User` が変わっていれば `3` である —— セキュリティの rebuild は、
  イメージの起動のしかたも、誰として走るかも変えない。
- 新しい `Env` の項目、新しく公開されたポート、`root` へ移った `User` は、それぞれ所見である。
- `history[].created_by` の並びは、ビルドの手順の差分に最も近いものである。上流の Dockerfile が
  説明しない余分な step が所見である。
- patch の範囲をはるかに超える layer の数の変化は、説明すべき何かを指す `2` である。

脆弱性の走査は裏付けであって答えではない —— このリポジトリは既にイメージに対して Trivy を走らせている:

```sh
trivy image --scanners vuln --severity HIGH,CRITICAL "$IMG" | head -30
```

CVE を*取り除き*、1つも足さない rebuild は、正当な patch と整合する。意図的に仕込んだ
backdoor は検出できないので、それだけで軸 D を閉じることはない。

## 軸 S —— 面

上の SBOM と config の差分が覆う。それでも別に報告する。「新しい package が無い」と
「新しい能力が無い」は別の主張だからである。新しい `ExposedPorts`、新しい `Volumes` の項目、
`User: root` への後退、SBOM に足された `bin` のような項目は、すべてここに属する。

## 報告の注記

- 暴露面の行は最も高い区分である: ベースイメージは**自分たちのコードより先に CI で実行され**、
  compose のサービスのイメージならローカルの開発環境でも走る。
- rule 3 の壁が当てはまるときは、必ず述べ直す: LOW のスコアでもなお、イメージが寝るのを待つことと
  意図的な `days=0` の bootstrap との選択が残る。代わりに採れる寝かせた digest が無いからである。
  `images-pin` は自分からは新しい digest を採らない。
- いくつの軸が `?` で返ったかをはっきり述べる。このエコシステムでは2つがよくあり、正直な判定は
  そのとき INSUFFICIENT-EVIDENCE である —— cooldown が既に出したのと同じ答えである。それが
  rule 3 の判断だったなら無駄な実行ではない。待つことが正しいという証拠である。
