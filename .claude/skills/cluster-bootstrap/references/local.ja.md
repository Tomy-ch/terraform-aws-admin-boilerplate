> このファイルは `local.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# このリポジトリに固有のもの（クラスタ）

クラスタの3つのスキルと共通の references は、節の名前でここを指す。それらを使うリポジトリは、どれも同じ節の名前のファイルを
持つ。足すものの無い節には「無し」と書く。規則そのものは所有する文書に置いたままにし、ここには、どの命令・パス・文書が
その役を担うかだけを書く。

## 名前

| もの | このリポジトリでは |
| --- | --- |
| 窓の名前に付ける略称 | `tabp` |
| 活きたリリース線を返す命令 | `make -s base-branch`。何も出なければ fetch を疑う。GitHub の既定のブランチは遅れていることがある |
| 保護ブランチのパターン | `.github/settings/branches.json` |
| ruleset | `.github/settings/rulesets/common.json`: merge の方式は merge だけ。push で承認は外れる。code owner の在るパス（`.github/CODEOWNERS`）を変える PR（pin のファイルを変える Dependabot の PR など）は、その承認を待つことがある。承認するのは所有者で、待っているかは PR ごとに見る。`.github/settings/rulesets/lines.json`: リリース線は最新の base を求めない |
| commit message の検査 | `commitlint.config.js` |
| 共通のファイルをここで直すか | 直す。ほかのリポジトリは、そのまま受け取る |

## AGENTS.md の節

共通のファイルが使う名前は、ここでは `AGENTS.md` の見出しそのものである: *手を止めてよい場所*（*停止点*・*トリップワイヤ*・
*それ以外* を含む）、*何を推奨するか*、*レビューの段取り*（*レビューへの応答は、それ自体が未レビューである* を含む）、*使うコマンド*、*Git 規約*、*言語*、*保護された文書*。

## 作業場所

- worktree は、本体の checkout の直下の .claude/worktrees の下に置く。用意は `/cluster-bootstrap` 1.2 のほかに無い。
- 昇格が走っている間に `git fetch origin` を全体に打つと、デプロイブランチの ref が「cannot lock ref」で落ち、
  続く `make base-branch` が空を返すことがある。
- worktree を外す（`/cluster-bootstrap` §4 の手順4）。その branch も統括が消す。

  ```sh
  ROOT=$(dirname "$(git rev-parse --path-format=absolute --git-common-dir)")
  BASE=<線>
  git -C "$ROOT" fetch origin "$BASE"
  git -C "$ROOT" worktree remove "<worktree の絶対パス>"
  git -C "$ROOT" merge-base --is-ancestor <branch> "origin/$BASE" && git -C "$ROOT" branch -D <branch>
  ```

  - `worktree remove` が「modified or untracked files」で断ったら、`git -C <worktree> status --short --ignored` で中身を
    確かめる。残っているのが、手順4が失ってよいとするものだけなら `--force` で外す。
  - worktree の中の Go の module cache は書き込み禁止で、外す途中に「Permission denied」で止まる。外す前に、その cache に
    `chmod -R u+w` を当てる。既に止まっていたら、残っているのがその cache だけで、`git worktree list` にそのパスが無いときに限り、
    同じことをしてからパスを消す。
  - `branch -d` が「not fully merged」で拒むのは HEAD に入っていないだけのことがあるので、線の祖先であることを確かめてから
    `-D` で消す。
- リモートの branch を消すときは、リリース線の先頭に近い worktree から push する（リポジトリ直下の bare や古い
  worktree からは pre-push が落ちる。不具合ではない）。

## 検査と負荷

- **make の target は `make ai-<target>` で呼び**（`AGENTS.md` *使うコマンド*）、`RUNNER_MODE=host` を付ける。ai- は成功のとき
  何も出さないので、所見・件数・最後の判定の行・出力されたコマンドは `tmp/ai-logs/<target>.txt` から読む。出力そのものが
  値になる target（`make base-branch` など）は素で呼ぶ。
- `/cluster-worker` §6 が手元に残す検査は、host で走らせる。docker 経由のものは CI に任せる。
- 重い検査は opa・conftest・terraform test・go test である。道具の版は `mise.toml` が宣言する。
- commit で hook を走らせる（`RUNNER_MODE=host git commit`）。merge commit も含めて、どの commit にも `--no-verify` を付けない。
- push の hook は、push のたびに手元で走らせる。CI に任せない。push は、`git push` の前に `RUNNER_MODE=host` を付けて打つ。変数名は `RUNNER_MODE`（`.makefiles/runner.mk`）で、綴りを
  違えると pre-push の走査が docker で走る。pre-push のログに `docker compose build` が出たら host になっていない。
- 取り消された sibling の run の規則が当たるのは、CI Gate の workflow の run だけである。PR の題や本文の編集でも起動し、gate が取り消された run を読むことがある
  （ADR-0603 決定17）。
- 補助のスクリプトは `/usr/bin/python3 -I` で走らせる（`.claude/skills/cluster-worker/references/local-checks.md` §8）。
- 宣言の必須の検査は `.github/settings/checks.json` にある。
- Trivy ほかの道具は、所見を PR のコメントに出す（`.github/workflows/trivy-fs.yaml`）。PR の checks の Trivy が NEUTRAL で
  「configuration not found」と出るのは、paths で trivy の走査が走らず code scanning が比べる相手を持たないという注記で、
  所見ではない。PR のコメントに所見が無いことを確かめて、そう書く。
- 新しい usecase・tree の検査・規則を持つ package を足す PR は、`.github/settings/release-checks.json` への追加も
  要る（`release-checks-lint` が名指しで落とす）。

## 直列の資源

同時に1つの窓しか使えないもの: 無し。

## 常設の答えに足す行

`.claude/skills/cluster-bootstrap/references/stricter-rules.md` の規則は、ここではどれも有効にしていない。

| スキル・段 | 問い | クラスタでの扱い |
| --- | --- | --- |
| 昇格の承認（開いて merge する） | どの env の昇格を統括に任せるか | 既定は所有者のまま。所有者が答えた env と条件だけを常設の答えにする（`/cluster-lead` §5） |

## レビュー

- draft の PR を先に開く。2つのレビューは、その CI が緑になってから、その head に掛ける。`/impl-review` には、
  再レビューでも `--no-comment` を渡す。応答の commit は、push の前に再レビューし、1回の push にまとめる。push のたびに CI がもう1回走るからである。
- Codex の手順は `.claude/skills/impl-review/references/codex-reviewer.md` と
  `.claude/skills/impl-review/references/codex-run.md` にある。モデルの推奨は後者の §2 にある。
- 変更を `高` にする境界は、アカウントとユースケースである。
- テストの方針は `scripts/README.md` の Test Strategy である。
- Go のテストで ID の fixture に12桁が要るときは、`"1111"+"1111"+"1111"` のように連結で書く。
- `/manage-skill` が持つ検査は、その §4 と Definition of Done にある: `make ai-skill-lint`・`make ai-adr-lint`・
  `make ai-md-lint`。

## 重ねた木で走らせる検査

1. 生成物と宣言の検査。

   ```sh
   make ai-makefiles-readme-check ai-agent-rules-check ai-egress-check ai-skill-lint ai-versions-check RUNNER_MODE=host
   ```

2. 昇格の受付の互換（ADR-0603 決定50）。PR ごとの `promotion-compat` の緑は、その PR が単独で入ったときの判定である。
   `make promotion-compat-check` は CI の入口だが、入力を環境変数で渡せば手元でも走る（入力の正本は
   `scripts/release/promotion-compat/main.go` の説明）。各デプロイブランチの先頭は `refs/remotes/origin/<branch>` から読み、
   自分では fetch しないので、先に fetch する。

   ```sh
   git fetch origin <各デプロイブランチ>
   BASE_SHA=<線の先頭の SHA> MERGE_SHA=<重ねた木の最後の merge の SHA> make ai-promotion-compat-check RUNNER_MODE=host
   ```

   各デプロイブランチの先頭の scripts を build するので重い。1窓で同時に1本の上限に数える。

## merge の報告に足す行

昇格の受付が読むファイルに PR が触れたとき
（`.claude/skills/cluster-worker/references/local-promotion-compat.md`）:

```text
受付が読む形: <足していない、根拠>
```

## 片付けに足す段

- network は、その worktree の compose project のものである。`/submit-pr` の Step 10 のコマンドで、「merge 可」の前と、片付けのときに
  消す。container がつながっているものは残る。他の窓の分まで消す prune はしない。
- 片付けのときは、その project のイメージと Go の cache の volume も、worktree の中で消す。ほかの volume は、作り直せないデータを持ちうるので残す。共有のものは、名前の絞り込みで残る。compose は、共有の
  イメージや volume にも作った project の label を付けるので、`docker compose down --rmi local -v` では消えてしまう。

  ```sh
  project=$(docker compose config --format json | jq -r '.name // empty')
  if [ -n "$project" ]; then
    docker image ls --filter "label=com.docker.compose.project=$project" --filter "reference=$project-*" --format '{{.Repository}}:{{.Tag}}' |
      while read -r i; do docker image rm "$i"; done
    docker volume ls -q --filter "label=com.docker.compose.project=$project" --filter "name=^${project}_go_(mod|build)_cache\$" |
      while read -r v; do docker volume rm "$v"; done
  fi
  ```

- クラスタを閉じるときに、`make tool-image-prune` を1回打つ。14日使われていない道具の共有のイメージを消し、使用中のものは残す。
- `tmp/closed-loop/staged/` に打刻が残っていれば、報告に書く。hook が回収するのは、その worktree で窓を /compact したか閉じたときで、よそへ
  移ったときではない。よそへ写したものは読まれない。統括は、打刻が1つも残っていなくなってから worktree を外す。
- 残ってよい未追跡の道具の作業場所は `.mise/` などである。

## merge の後の打刻

`/impl-issue` は自分で merge した直後に打刻するが、クラスタではその場面が無い。代わりに worker が打刻する。

```sh
make -s closed-loop-mark NAME=mergedAt >/dev/null 2>&1 || true
```

- 打刻は打つたびに時刻が増えるので、PR ごとに1度だけ打つ。
- 打刻はいまの窓に入る。PR を開いた後にこの窓を手で圧縮した、clear した、閉じて再開した、または作り直したなら、打刻しない。merge が
  別の作業に数えられるからである。
- 手動の圧縮は観測の窓を切り替える（ADR-0703 決定4）ので、PR とその merge が2つの窓に分かれる。自動の圧縮は切り替えない。

## 所有者の手作業

- **読み取りは統括、書き込みは所有者。** read-only の profile で済む確かめ（`*-check` の入口、AWS の describe・get の
  読み取り）は統括が打つ。
- 次は所有者に残す: AWS への書き込み、apply（手元の apply を含む）、break-glass とそれが要るもの、書き込みの入口（`setup-*` の
  書き込み）、リポジトリ設定と保護の設定の適用、常駐の実体の destroy。
- 読み取りの SSO は1日ほどで切れる。読めなくなったら所有者にログインを頼む。
- 所有者から break-glass の資格情報を「使ってよい」と言われても使わない。読み取りは read-only で足りることを
  伝え、使わないセッションを閉じるよう勧める。
- **所有者の端末は fish のことがある。** fish でもそのまま打てる1行で渡す（シェルの変数の代入や `VAR=値 cmd` の形に頼らず、
  一時の環境変数は `env` を前に置く）。

## 昇格

- ここでの昇格は、リリース線からデプロイブランチへの PR であり、その merge が実環境へ当たる。apply は統括が見張る。手順、
  走っているかの見方、束ね方、タグと線は `.claude/skills/cluster-lead/references/local-promotion.md` にある。
- PR を新しいリリース線へ付け替えた後に、緑を確かめる検査は `promotion-compat` である。

## 環境

- リポジトリ設定や environment を一時的に変えたら、作業の直後と次の merge の前に、実態の required の context を宣言と
  diff し、件数と名前を確かめる。保護の迂回の資格情報を CI や手元の補助に置かない。
- 手元の docker の network が溜まると（`all predefined address pools have been fully subnetted`）、pre-push の秘密の走査が
  落ちる。worker の片付けで compose の network を消させ、prune は所有者の承認の後にだけ行う。
- 道具の版を上げる PR が線に入ったら、ホストの道具は統括が整える。worker は install も uninstall もしない。

## 作り直すファイル

- `docker/images-pin.toml` が衝突したら、`git checkout --theirs` で base 側を取ってから `make pin-images-resolve`（ai- で
  包めない target なので素で呼ぶ）と `make ai-pin-images-apply` を走らせる。続けて `make ai-versions-check`・
  `make ai-egress-check`・`make ai-pin-actions-check`。結果はそれぞれ `tmp/ai-logs/` の下のログで読む。
- Dependabot の docker-compose の PR は `docker/images-pin.toml` を書かないので、pin-images-check が落ちる。
  `make pin-images-resolve`（素で）と `make ai-pin-images-apply` の commit を同じ branch に積む（base から大きく遅れていたら
  先に base を merge する）。

## 公開の文面で探す語

| 禁じるもの | 探す語 | 当てる所 | 例外 | 理由 |
| --- | --- | --- | --- | --- |
| 統括の役の語 | `統括` | PR・issue・commit の文面、足した行 | クラスタのスキルとその PR。足した行では、別の意味の語（プログラムの worker など）も | 運用の言葉をリポジトリに焼き込まない |
| worker の役の語 | `worker` | PR・issue・commit の文面、足した行 | クラスタのスキルとその PR。足した行では、別の意味の語（プログラムの worker など）も | 同上 |
| 12桁の数字のすべて | `(?:(?<![0-9A-Za-z])[0-9a-f]{64}(?![0-9A-Za-z])(*SKIP)(*FAIL))?(?<![0-9])[0-9]{12}(?![0-9])` | PR・issue・commit の文面、足した行、Codex への入力 | 64桁の小文字の16進数（SHA-256 など）の一部。探す語が外すのは、それだけである | 12桁の数字はアカウント ID に見える。アカウント ID でなくても、job ID でも同じ。run ID（11桁）や日付・件数で参照する |

## 固有のファイル

| ファイル | 中身 |
| --- | --- |
| `.claude/skills/cluster-lead/references/local-promotion.md` | 昇格、タグと線（統括） |
| `.claude/skills/cluster-worker/references/local-checks.md` | 手元に残る検査、head を返す前に見るもの、道具・lint・テストの落とし穴 |
| `.claude/skills/cluster-worker/references/local-adr-docs.md` | ADR の字面、issue の文案、公開の文面、リリースノート |
| `.claude/skills/cluster-worker/references/local-aws-terraform.md` | Terraform・IAM・Policy Test・AWS の読み取りの落とし穴 |
| `.claude/skills/cluster-worker/references/local-promotion-compat.md` | 昇格の受付・egress・CI の入口の登録簿に触れる変更 |
