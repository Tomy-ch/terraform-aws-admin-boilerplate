> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# GitHub Actions Workflows

CI の workflow 定義。Pull Request を止めるゲート、供給網のクールダウン、秘密と誤設定の走査、
そしてリリース昇格の境界で効くゲートに分かれる。

道具の割当は [ADR-0501](../../docs/adr/0501-development-tooling-composition.md) 決定4 が、
検査の定義は `.makefiles/` が持つ。ここが持つのは**起動の条件と、GitHub Actions 固有の制約**だけである。

## 起動の方針

| 群 | いつ走るか | 何をするか |
| --- | --- | --- |
| Pull Request の gate | 線宛の Pull Request | 各検査の workflow がその Pull Request で自身を起動し、`pr-gate.yaml` が走るべき検査の run を待って、lint / テスト / 宣言と実体のずれで merge を止める |
| 線の検証 | 線への push | 木だけで決まる required の検査の workflow（まとめて起動する検査では、束ねる workflow）が、その push で path で絞らずに起動し、`line-verify.yaml` がその run を待つ。デプロイブランチへの昇格はその成功を待つ |
| 手動の検証 | 手動 | `scheduled-verify.yaml` が、線の検証と同じ検査を選んだ ref に走らせる（ADR-0401 決定8 の手動の起動の行）。merge も昇格も止めず、通知を持たない。Release のタグを打つには、その結果が要る |
| デプロイブランチへの経路 | デプロイブランチ宛の Pull Request | 宛先ごとの `deploy-gate-<env>.yaml` が、デプロイブランチへ入る commit の出所と、その宛先の env の plan を報告する。`deploy-gate.yaml` は、すべての宛先に共通の検査（`call-trivy-release-gate`）を持つ |
| 供給網のクールダウン | Pull Request（gate が判定する）と週次 | 公開直後のバージョンの採用を窓で止め、バイパスの期限を回収する |
| 走査 | Pull Request（gate が判定する）と週次（`<x>-schedule.yaml`） | 秘密・誤設定・依存の脆弱性・workflow 自身の穴を報告する |
| イメージの走査 | 週次と手動 | `image-scan.yaml` がツールランナーのイメージ（go_tools・node_tools・python_tools）を組み、OS のパッケージと道具の既知の脆弱性を Trivy で見て、所見を job の要約と artifact に置く。何も止めない |
| イメージの走査の送信 | 同上 | `image-scan.yaml` の `upload` の job が所見を code scanning へ送る。走査の job は書き込みの権限を持たず、この job だけが `security-events: write` を持つ <!-- github-code-security:line --> |
| リポジトリの衛生 | Pull Request（gate が判定する） | 綴り、`.editorconfig` の宣言とのずれ、Pull Request のどれかの commit が足した実行形式の blob（後の commit で外したものを含む。`commitlint.yaml`）で merge を止める |
| 供給網の衛生の報告 | 週次と既定ブランチ（線のどれか）への push | OpenSSF Scorecard の所見を artifact に置く。何も止めない |
| 供給網の衛生の報告の送信 | 同上 | OpenSSF Scorecard の所見を code scanning へ送る <!-- github-code-security:line --> |
| データの流れの報告 | 週次と手動 | `codeql.yaml` が `scripts/`（go）と workflow（actions）を CodeQL で解析し、所見を code scanning へ送る。解析の job は書き込みの権限を持たず、SARIF を上げる job だけが `security-events: write` を持つ。何も止めない <!-- github-code-security:line --> |
| エージェントの設定の報告 | 週次と手動 | `agent-config-scan.yaml` が `.claude/`・`.codex/` のエージェントとスキルの定義と MCP の宣言を走査し、所見を job の要約と artifact に出す。道具に書き込みの権限を渡さない。規則を取れず走査が成り立たないときは落とす。何も止めない |
| 読み手の fuzz | 週次と手動 | `go-fuzz-schedule.yaml` が `scripts/` の手で書いた読み手の Go の fuzz の対象を、それぞれ60秒（手動の起動では入力の秒数。1〜999秒の形だけを受け、合計は25分まで）走らせる。対象の列挙と起動は `scripts/lint/go-fuzz` が持ち、対象が0件なら落とす。失敗の入力を artifact に上げ、失敗を保守の系統へ通知する。何も止めない |
| 知識グラフの公開 | release_base のデプロイブランチと各線への push と手動 | `graphify.yaml` が Terraform の構成の知識グラフ（AST だけ。LLM の API と鍵を使わない）と生成元の情報（`provenance.json`）を artifact（`graphify-<実行の試行>`、保持90日）として上げる。走っている公開は後の push で取り消さず、ブランチごとに1つずつ公開し、待っている公開は同じブランチの後の起動（push・手動・再実行）の公開に置き換わる。何も止めず、どの gate も呼ばない。公開の step は graphify の出力をランナーのファイルへ向け、ログには失敗の1行と、知識グラフに機械の絶対パスがあったときの欄の名前・件数・最初の位置だけを、値を伏せて出す。手元の取得は `make graphify-fetch`。artifact の形は公開ブランチの側の workflow が決めるので、形を変えた後、その変更の入っていない公開ブランチ（昇格の前のデプロイブランチと、ほかの線）からは、変更が届いて公開されるまで取得できない（手動の起動もそのブランチの workflow で走るので、解けない） |
| 上流の報告 | 週次と手動 | 宣言より新しい版や、手で写した一覧と上流とのずれを issue へ書く。何も止めない |
| apply | env を持つデプロイブランチへの push | その env のアカウントの identity root と workload root を、この順に apply する。失敗を通知し、失敗を戻す revert のブランチを用意する |
| lock の解除 | 人が手動で起動する | apply の job の timeout を超えて残った state の lock を外す |
| lock を残す | 人が手動で起動する | lock の解除を障害の前に試すために、apply と同じ role で state の lock を取り、外さずに残す |
| drift の検出 | 毎日と手動 | env ごとのアカウントの identity root と workload root を、デプロイブランチの先頭の木で plan し、drift を issue と通知に残す。適用しない |
| ops-migrate | 人が手動で起動する | Terraform の宣言の外の AWS の書き込みを、plan・apply・verify（承認者を持つ env では approve も）の mode ごとに1回ずつ行い、記録する |
| リリース昇格のゲート | デプロイブランチ宛の Pull Request | 修正版の無い脆弱性も含めて落とす |

ブランチの名前は [`branches.json`](../settings/branches.json) から `make repo-settings-apply` が生成し、
`repo-settings-check` がずれを落とす。apply の起動条件（`on.push.branches`）は、job の `environment:` の env の
デプロイブランチ1つになる。ほかの workflow は、生成する行の末尾に印 `# branch-set: <集合>` を置く。

| 集合 | 展開 | 置ける行 |
| --- | --- | --- |
| `ruleset` | デプロイブランチと各線（`<接頭辞>**`）。ruleset が保護する集合と同じ | `branches:` |
| `deploy` | デプロイブランチ | `branches:`、`contains(fromJSON('[...]'), <ref>)` を持つ `if:` |
| `lines` | 各線（`<接頭辞>**`） | `branches:`、`(startsWith(<ref>, '<接頭辞>') \|\| ...)` を持つ `if:` |
| `gate` | 各線（`<接頭辞>**`）。線の ruleset（`lines`）の対象と同じ | `branches:` |
| `deploy-env` | env を持つデプロイブランチ。その ruleset（`deploy-<branch>`）の対象を合わせたものと同じ | `branches:` |
| `deploy-env:<env>` | env `<env>` を apply するデプロイブランチ1つ。その ruleset（`deploy-<branch>`）の対象と同じ | `branches:` |
| `release-base-lines` | release_base のデプロイブランチと各線（`<接頭辞>**`）。知識グラフを公開する workflow の起動条件。`scripts/toolchain/graphify-share` は同じ宣言から、このうち版の形の線だけを公開ブランチとして読む | `branches:` |

印の無い `branches:` / `branches-ignore:` の一覧（apply の workflow のものを除く）と、ブランチの名前か ref を値に持つ
値（`github` と `inputs` の下の値と、それを関数や演算で加工した値）を式の中で作った文字列と比べる式（印の行で生成した
項を除く）と、式として読めない式は、`repo-settings-check` が落とす。見分ける規則は検査が持つ（[`scripts/README.md`](../../scripts/README.md)
の `repo-settings/` の行）。`env:` や step・job の出力へ移した値の比較と、シェルの中の比較は見ない。

## Pull Request の gate

線（印 `# branch-set: gate`）宛の Pull Request の検査は、`pr-gate.yaml` の job `ci-gate` が1つの context で
判定する（ADR-0603 決定17・18）。線の ruleset（`lines`）が required とするのは
`ci-gate` だけである。どの検査をどの path で走らせるかは [`checks.json`](../settings/checks.json) が持つ（キーの意味は
[`.github/settings/README.md`](../settings/README.md) の「checks.json」）。判定は `scripts/release/ci-gate`（`poll`）が持つ。

- **走らせる条件は宣言だけが持つ。** 各検査の workflow は、束ねる workflow が起動するもの（次の項）を除き、`pull_request` で自身を起動する。その `types`・`branches`・`paths`
  （`# check-triggers:begin` と `# check-triggers:end` の間）、run の題（`run-name`。`# check-triggers-title:begin` と
  `# check-triggers-title:end` の間）、最上位の `concurrency`（`# check-triggers-concurrency:begin` と
  `# check-triggers-concurrency:end` の間）は、`make check-triggers-apply` が `checks.json` と `branches.json` から書き、`make check-triggers-check`
  がずれで落とす（[`scripts/README.md`](../../scripts/README.md) の `check-triggers/`・`lib/checktriggers/` の行）。検査は自身の条件で job を飛ばさない
- **GitHub の起動の条件で選べない検査は、束ねる workflow が起動する。** `select` が `removal` の検査は
  `removal-gate.yaml` が、plan の検査（`plan_env` を持つ）は `plan-gate.yaml` がまとめて起動する。
  job `select`（`make ci-changes`）が gate と同じ規則で判定し、検査ごとの job `call-<name>` が選ばれたものだけを `workflow_call` で呼ぶ。
  `plan-gate.yaml` は `detect-infra-code` の成功の後にだけ plan を呼ぶ（「インフラ内コードの検出への依存」）。gate はそれらの検査を、
  束ねる workflow の run で受け取る。`select` が成功しなければ、呼び出しは飛ばされ、その run は成功で終わらない
- **宣言は base の commit と merge の結果から読む。** gate と job `select` は、`checks.json` と `branches.json` を、Pull Request の
  base の commit（merge commit `github.sha` の第1の親）の木と、workflow の定義の木であるその merge commit の木から読む。どちらかの宣言で走るべき検査は
  走るべきとし、どちらかが合否に数える検査は数える。宣言を1行変えるだけで、Pull Request が自分の検査を省くことはできない
- **検査を外すには、base に既に在る印が要る。** base に在り merge の結果に無い検査は、base の宣言がその検査に
  `removable`（外してよい理由）を持たなければ gate を失敗にする。印が在れば、gate はその検査を待たず、警告で名指す。印の無い検査を
  外すには、先に `removable` を足す Pull Request を入れる
- **gate を `removable` を知らない版へ戻すには、Pull Request が2つ要る。** gate は merge の結果のコードで動いて base の `checks.json` を読み、知らない
  key を拒むので、base に key が残る間は1つの取り消しでは失敗する。先に `removable` をすべて外す Pull Request を入れ、その後に残りを戻す
- **gate は走るべき検査を一度だけ決め、その run を問い合わせる。** job `ci-gate`（`make ci-gate-poll`）は、起動した時に一度だけ、走るべき検査を
  `make ci-changes` と同じ規則で決め、その後20秒ごとに Pull Request の head の SHA の `pull_request` の workflow の run を問い合わせる。workflow の
  ファイルごとに最新の run（その最後の attempt）の結論で判定する。commit status と check run は読まない。job の `permissions` は `actions: read`・`contents: read`・
  `pull-requests: read` だけである
- **gate は、自分の run を題で見分ける。** 生成した `run-name` は、Pull Request の run の題を `pr=<number> base=<branch> action=<action>` にする。gate は、題が
  自分の Pull Request の番号といまの base を示し、最後の base の変更より後に作られた run だけを数え、ほかはまだ作られていないものとして扱う。
  同じ head を別の base へ出した Pull Request の run と、base を付け替える前の run は、base を元に戻しても、これで読まない
- **gate は、最初の2分は決めず、合格の直前に確かめ直す。** 起動から2分までは run の結論で決めない。遅れて一覧に出た run も見るためである。
  合格にする直前に Pull Request を読み、head か base が起動の時から変わっていれば失敗にする。base を変えて戻した場合も含む
- **gate は、走るべき検査がすべて成功したときだけ合格とする。** 合否に数える検査のうち、走るべきものは `success` で、走るべきでない宣言の検査は
  run が無ければ合格、在れば `success` であることを求める。要る値の在否は、絞る前に、読んだすべての run で確かめる。走るべき検査の最新の run が5分以内に作られないこと、60分以内に判定が定まらないこと（job の
  `timeout-minutes` はそれより長い。どちらも、job の開始より少し後の、判定のプログラムの起動から数える）、走るべき検査の集合を決められないこと、合否に数える検査が1件も無いことも失敗とする。`required` が `false` の
  検査は判定の表に載せるが、合否に数えない。表は job summary に全件を出し、
  run へのリンクと、合否に数える検査に限り、失敗した job と step と、失敗した・作られなかったときの次の一手を添える
- **失敗した検査を走り直したら、gate も走り直す。** 検査の走り直しでは gate は起動しない。検査が成功した後に gate を走り直す。5分と60分は数え直す
- **部分を持つ検査は、job の中の step を選ぶ。** `checks.json` の項目が `parts` を持つ検査（`repo-lint`）は、
  1つの job の中に部分ごとに1つ以上の step を持つ。先頭の job `select`（`make ci-changes`）が、走る部分を `<検査>:<部分>` の字面で出力に足す。
  部分の step の `if:` は末尾に
  `(needs.select.outputs.run == '' || contains(fromJSON(needs.select.outputs.run), '<検査>:<部分>'))` を持ち、出力が空なら全部を走らせる ——
  `select` は Pull Request でだけ、取り除いた後の木でないときだけ判定するので、線の検証・手動の検証・取り除いた後の木は全部の部分を走らせる。
  判定の step は、選ばれずに飛ばした step だけを成功に数え、選ばれた部分の step が1つも無ければ落とす。gate は
  その run の結論だけを読む。形は `make required-check-lint` と `make actions-cutoff-lint` が見る
- **新しい head は、前の head の gate を取り消す。** `pr-gate.yaml` の `concurrency` は決まった group と `cancel-in-progress: true` で、新しい head の
  gate が報告する。gate の run が起動できなければ `ci-gate` は報告されず、merge は止まる（ADR-0603 決定18）
- **base を変えたら、push するか Pull Request を開き直す。** 検査は `edited` で起動しないので、base を変えても走らず、変更より後に作られた run だけを数える
  gate は失敗する。base を元に戻しても同じである。push するか、Pull Request を閉じて開き直すと検査が起動する。題か本文だけの編集では gate だけが走り直す
- **`edited` でも起動するのは gate だけである。** 判定は base に依るので、base の付け替えで走り直す。title だけの編集を job の `if:` で飛ばすと、`ci-gate` が skipped（成功と数える）になり失敗した `ci-gate` を上書きできるので、飛ばさない。同じ SHA に `ci-gate` の check が並ぶことは受け入れる（ADR-0603 の保証しないこと）

### 線の検証

線への push ごとに、`checks.json` の検査のうち `scope` が `tree` で `required` が `true`、`plan_env` を持たないものの
workflow が、その commit の木に対して path で絞らずに自身を起動する（束ねる workflow が起動する検査は、その束ねる
workflow から走る）。`line-verify.yaml`（印 `# branch-set: lines`）は、その commit とその線の `push` の run のうち、自身の run の作成の1分前より後に作られたもの（workflow のファイルごとに最も新しい run）を問い合わせ、ただ1つの job
`line-gate`（`make ci-line-poll`）が1つの context で報告する（ADR-0603 決定37・38）。宣言は push した commit の
木から読む。

- 合格は、それらの検査の run がすべて `success` のときだけである。push 以外のイベントと、線でない ref では失敗する
- 同じ線へ後の push が来ると、前の push の各検査の run と `line-verify.yaml` の run は取り消される
- デプロイブランチの ruleset（`deploy-<branch>`）は `line-gate` を required とし、`ci-gate` を required と
  しない。昇格の Pull Request の head は線の先頭の commit で、その push の `line-gate` を待つ。線の先頭に
  ならなかった commit と run を取り消された commit は、線への push の線の検証の成功を持たず、デプロイブランチへ入らない。
  required の check は名前と報告元の app でしか照合されないので、`deploy-source-check-<env>` は名前ではなく run で
  確かめる（「デプロイブランチへの経路」）
- plan は待たない。AWS の状態に依って木だけでは決まらず、Pull Request でだけ走る（「plan の job」）
- `line-verify.yaml` は push だけで起動し、push を path で絞らない。job の id `line-gate` はこの workflow の外に
  置かない —— skip された job の check は、同じ commit の同じ名前の required の context を成功として満たす

`scheduled-verify.yaml` は、手動の起動で選んだ ref に、`line-verify.yaml` が
run を待つものと同じ検査を呼ぶ（ADR-0401 決定8 の手動の起動の行）。新しいタグを打つ `make tag-*` が、このファイルの名前で `production` に起動し、
結果を Release に記録し、要る結果が欠ければタグの前に止まる（[`docs/setup/release.md`](../../docs/setup/release.md)）。判定の job（`line-gate`）は持たない。手動の run の
check-run を、昇格が待つ `line-gate` の context に混ぜないためである。通知は持たない。起動した人が結果を読む。
`make required-check-lint` が、`inputs` の無い `workflow_dispatch` だけで起動することと、
呼ぶ検査の集合が線の検証と同じで条件（`if:`・`needs:`）なしに呼ぶことを確かめる。

- `secret-scan.yaml` は schedule の起動と手動の起動では履歴の全体を走査する。
  週次の `secret-scan-schedule.yaml` の失敗は、セキュリティの系統へ届く

### デプロイブランチへの経路

宛先ごとの `deploy-gate-<env>.yaml`（印 `# branch-set: deploy-env:<env>`）は、env `<env>` のデプロイブランチ宛の
Pull Request で起動し、その ruleset（`deploy-<branch>`）が直接 required とする、宛先に依る context（出所の検査と
plan の判定）を、native の job で報告する。`deploy-gate.yaml`（印 `# branch-set: deploy-env`）は、すべての宛先に
共通のものを報告する。
reusable workflow の中の job の context には caller の名前が前に付き、required の名前と合わない。昇格の
Pull Request はコードの検査を走らせ直さず、線の検証の `line-gate` を待つ（「線の検証」）。

| workflow | job | 報告するもの |
| --- | --- | --- |
| `deploy-gate-<env>.yaml` | `deploy-source-check-<env>` | その宛先へ入る commit の出所（ADR-0603 決定31。判定の内容は「apply の job」）。同じ job の egress の許可の受付（ADR-0603 決定46）は、宛先の先頭の木と head の木を data として開き、そのコードを実行しない |
| `deploy-gate-admin.yaml` | `plan-admin-identity`・`plan-admin-workload` | env `admin` の plan の判定（「plan の job」） |
| `deploy-gate-<env>.yaml`（`<env>` は `security`・`log-archive`・`dev`・`stg`・`prd`） | `plan-<env>-identity`・`plan-<env>-workload` | メンバーアカウントの env の plan の判定（「plan の job」） |

- **宛先に依る検査は、宛先ごとの workflow に置き、その宛先宛の Pull Request でだけ起動する。** 昇格は1つの線の先頭の
  commit をすべての宛先へ並べて運ぶので、昇格の Pull Request は同じ head の commit を持つ。check は commit に付くので、
  宛先に依る判定（出所の検査の木の一致、その env の plan）を全宛先で同じ名前で報告すると、ほかの宛先の成功や skip が、
  その宛先の失敗と区別できず、required を満たしうる（ADR-0603 決定38 と同じ理由）。job の `if:` で宛先を見て skip する
  形も採らない。宛先でない workflow は起動しないので、その名前の check は付かない。起動先が required とする宛先とちょうど一致する
  ことは `make required-check-lint` が、plan の job を置く `pull_request` の workflow が資格情報の env の
  `deploy-gate-<env>.yaml` で印が `deploy-env:<env>` であることは `make oidc-job-lint` が見る

- 出所の検査の job は Pull Request の base の commit を checkout し（`ref: github.event.pull_request.base.sha`、
  `fetch-depth: 0`）、そこにある宣言と `scripts/repo/repo-settings` で判定する。Pull Request は検査のコードと宣言を
  書き換えられない。egress の許可の受付（`make promotion-egress-gate`）も base の commit のコードで走り、head の木は手元の git の
  object から取り出して data として読むだけで、その木の Makefile・Go・Terraform を実行しない。
  job の定義そのものは Pull Request の側のもので、書き換えうる。`deploy-gate-<env>.yaml` と
  `scripts/repo/repo-settings/` は code owner の対象に置く（ADR-0603 の保証しないこと）
- 判定は base に依るので、`deploy-gate-<env>.yaml` は `pull_request` の `edited`（base の付け替えを含む）でも起動する。
  env を持つデプロイブランチへ base を付け替えた Pull Request で、付け替えた後の base の宛先の出所の検査と plan が走る。`types` が
  `opened`・`synchronize`・`reopened`・`edited` を含むことは `make required-check-lint` が見る
- **受付のコードと、それが読む宣言の形は、同じ変更に入れない。** 昇格の受付は宛先の先頭のコードで head の木を読むので、受付の
  コードが知らない形（`ci.mk` の入口の種別や入口でないターゲット、egress の宣言の欄、workflow の job・artifact・run-name の名前、
  受付の出力の鍵、base の commit で呼ぶ make の入口）を線へ入れると、その変更を運ぶ昇格はどの宛先でも止まる。先に受付のコードの
  変更だけを入れて env を持つすべてのデプロイブランチへ昇格し、その後に形を足す（ADR-0603 決定52）。その間に登録簿と入口の対応の
  テストが要る除外は、形を足す変更で外す。順を逆にした線の Pull Request は、gate が判定する `promotion-compat.yaml` が落とす
  （ADR-0603 決定50）。この検査は各デプロイブランチの先頭（`refs/remotes/origin/<branch>`）の `scripts` から受付の道具を
  build し、merge の木を読ませる。`checks.json` の `scope` が `pr` なので、線の検証は待たない（決定51）
- `call-trivy-release-gate` は `trivy-release-gate.yaml` を条件なしで呼ぶ。起動の `branches:` が base を
  デプロイブランチに限るためである

### 直接 required とする context は必ず報告される

ruleset が直接 required とする context は、merge の前に**報告されなければならない。** GitHub は報告の無い check を
「該当しない」とは読まず、待ち続ける —— その Pull Request は恒久的に merge 可能にならない。そこで、その context を
報告する workflow の `pull_request` に `paths:` を置かず、`branches:` は印 `# branch-set: <集合>` で `branches.json`
から生成した一覧に限る（ADR-0603 決定16）。`line-gate` は push で報告する。

`make required-check-lint` が、`rulesets/` の宣言と `checks.json` と `branches.json` を入力に次を見る（ADR-0603 決定19・20。規則の
全体は [`scripts/README.md`](../../scripts/README.md) の `required-check-lint/` の行）。

- 直接 required とする各 context を報告する job がちょうど1つあり、reusable workflow を呼ばず、`name:` を持たず、
  その workflow が `workflow_call` を持たず、`pull_request` が上の形であること。`branches:` を置くなら、その印の
  集合は context を required とする ruleset の対象と同じもの（`lines` は `gate`、`deploy-<branch>` のすべてが required と
  するなら `deploy-env`、1つの `deploy-<branch>` だけなら `deploy-env:<その env>`）であること。`deploy-<branch>` の ruleset が required とする context の workflow は、`pull_request` の `types` に
  `opened`・`synchronize`・`reopened`・`edited` を持つこと
- 線の ruleset の required が `ci-gate` の1つだけであること
- 自身で起動する検査の workflow と、`removal-gate.yaml`・`plan-gate.yaml` の check-triggers の印の間（起動の条件・run の題・workflow の
  `concurrency`）が、`make check-triggers-apply` が宣言から書くものと同じであること。ほかの workflow が印を持たず、2つの検査が1つの workflow を共有せず、
  検査が束ねる workflow の名前を使わず、宣言に無い workflow が線への Pull Request で起動しないこと
- `pr-gate.yaml` が `pull_request` だけで起動し、`concurrency` が決まった group と `cancel-in-progress: true` だけで、job `ci-gate` だけを持つこと。
  その job が `runs-on`・`timeout-minutes`（問い合わせの上限の60分より長い）・`permissions`（`actions: read`・`contents: read`・`pull-requests: read` だけ）・`steps` だけを持ち、
  その steps が、egress が生成した三つ組のほかに、`ref` の無い checkout・setup-go・Go の module の取得・`make ci-gate-poll` の並びちょうどであること
- `line-verify.yaml` が `push` だけで起動し、その push がすべての線を path で絞らずに含み、job `line-gate` だけを持つこと。その job が、自分の決まった group・
  `actions: read` と `contents: read` だけの `permissions`・履歴を取らない checkout・`make ci-line-poll` で、`ci-gate` と同じ形であること
- `removal-gate.yaml`・`plan-gate.yaml` が、各検査を `call-<name>` でちょうど1度ずつ、決まった `needs`・`if:`・`uses:` と、呼ばれる
  workflow の宣言から組んだ `permissions`・`secrets` で呼び、ほかの job が `select` だけ（`plan-gate.yaml` は `detect-infra-code` も）であること。
  gate は束ねた run の結論だけを読むので、宣言と違う条件で飛ばされた呼び出しは、検査が走らないまま緑になる。
  plan の検査の `call-<name>` は、`needs: [select, detect-infra-code]` と、`needs.detect-infra-code.result == 'success'` を積の1項に持つ `if:` を持つ
  （「インフラ内コードの検出への依存」）
- `select`（部分を持つ検査の workflow も持つ）が `make ci-changes` の出力をそのまま渡す決まった形で、部分の step の `if:` が
  その出力を読む選びの式で終わり、その step を持つ job が `needs` に `select` を直接持つこと
- `scheduled-verify.yaml` の check-callers の印の間（`call-<name>` の job）が、`make check-callers-apply` が宣言から書くものと
  同じで、印の間の外に `call-<name>` が無いこと
- 印の間の `call-<name>` の job は、`with:` を持たず、`permissions` に呼ばれる側の job の permissions の和を、`secrets:`
  に呼ばれる側の `workflow_call.secrets` の名前へ `${{ secrets.<名前> }}` を渡す。
  `needs`・`if:` は持たない。この形は `lib/checkcallers` が持ち、手で書かない
- `checks.json` が名指す workflow が、下の「検査の workflow」の形であること
- job の id `ci-gate`・`line-gate` がそれぞれの workflow の外に無く、
  `call-<name>` の id が required の context と同じ名前でないこと
- plan の context（`checks.json` の `plan_env` を持つ検査の `contexts`）`plan-<env>-<root>` を報告する判定の job が、同じ
  workflow の `make ci-plan-<env>-<root>` を走らせる plan の本体の job だけを `needs` に持ち、`if:` が `always()` で、
  `make ci-needs-judge` だけで判定すること。同じ workflow に本体がちょうど
  1つ無いことも落とす（「plan の job」）。逆向きに、`pull_request` で起動する workflow の plan の本体が宣言の context を
  持たないことも落とす
- 宛先1つの ruleset だけが required とする context の workflow が、`pull_request` だけで起動し、`branches:` の印を持つこと
- 出所の検査の context を報告する job が、`needs`・`if:`・`continue-on-error` を持たず、判定の step より前に base の
  commit を無条件に1度だけ checkout し、`make deploy-source-check RUNNER_MODE=host` だけの step を無条件に1つ持ち、
  その step の `env` が Pull Request の `BASE_REF`・`BASE_SHA`・`HEAD_SHA`・`DEFAULT_BRANCH` だけであること

### 検査の workflow

`checks.json` が名指す workflow は、束ねる workflow が起動するものを除き、`pull_request` と、線の検証が待つものは線への push で、自身を起動する。`scheduled-verify.yaml`・`<x>-schedule.yaml` からも `workflow_call` で
呼ばれ、束ねる workflow が起動する検査は `removal-gate.yaml` か `plan-gate.yaml` から呼ばれる。走らせるかどうかは宣言から生成した起動の条件か呼び手が決め、
workflow は自身の条件で skip しない（ADR-0603 決定16・17・19）。

- **`pull_request` の起動と、線の検証が待つ検査の `push` の起動は、生成したものだけである。** 自身で起動する検査の workflow は、これらを check-triggers の印の間にだけ置く（「Pull Request の gate」）。
  束ねる workflow が起動する検査は、どちらでも起動しない。
  `schedule` の起動と、線の検証が待たない検査の `push`（保護ブランチへの merge の後の code scanning など）の起動は、その workflow 自身が持ってよい
- **job の `if:` は値がちょうど `always()` のものだけを置ける**（下の job `comment` を除く）。検査の workflow が job を自身の条件で skip
  すると、検査しないまま run が成功で終わる。`always()` は job を走らせる側の条件で、skip を作らない
  - `sonarcloud.yaml` の `findings` がこれを持つ。走査が落ちても、コメントの本文を組み立てる <!-- sonarcloud:line -->
- **required の検査の step は、自身の条件で検査を飛ばさない。** 飛んだ step は job を落とさないので、検査しないまま run が成功で終わる。
  `continue-on-error` は SARIF を送る step だけに置く。許す項と、
  見ないもの（`run:` の shell の中の条件など）は、[scripts/README.md](../../scripts/README.md) の `required-check-lint/` の行が持つ
- **検査で Pull Request へ書くのは job `comment` だけである。** 検査を走らせる job は外から取った code を動かすので、その token に `pull-requests: write` を持たせない。検査の job は、
  status と title を job の出力で、本文を artifact で渡す。`comment` はほかの job をすべて待ち、本文を取って `upsert-pr-comment` を呼ぶ。何も検査しないので、自身の条件で skip する（Pull Request でだけ走る）
  ただ1つの job で、`continue-on-error` を持つただ1つの job でもある（ADR-0603 決定17）。`make required-check-lint` がその形に限る。ほかの step を持つなら、同じ名前でもふつうの検査の job として見る。
  検査を呼ぶ workflow は `pull-requests: write` を渡したままである。GitHub が、呼ばれる job の権限を呼び手以下に限るためで、検査の job には付かない。
  取得そのものが落ちると、検査は終わっているのにコメントは打ち切りと書く。検査の判定は変わらない。
  fork の Pull Request では token が読み取りだけなので、コメントは出ず、判定は変わらない
- **生成した最上位の `concurrency` だけを置く。** 自身で起動する workflow の `concurrency` は、後の起動が前の run を取り消すよう、起動の条件と一緒に生成する。
  group は、Pull Request と push では ref で、ほかのイベントでは run で分け、同じ run が取り除いた後の木でもう一度呼ぶ検査では入力 `remove_samples` でも分ける。
  呼ばれた workflow の group は呼び手の `github` で評価される。job は `concurrency` を持たず、`workflow_call` だけで起動する workflow は最上位の `concurrency` も持たない。
  その run の取り消しは呼び手の group が担う
- **取り除いた後の木でも呼ばれる。** `removed-tree-verify.yaml` が入力 `remove_samples: true` で呼ぶ workflow は、checkout のすべての直後に取り除きの差分を当てる step を持ち、その回は Pull Request へ結果を書かず、artifact の名前を入力で分ける。呼ぶ検査と除外は `scripts/lib/removedtree` が持ち、形は `required-check-lint` が見る（[scripts/README.md](../../scripts/README.md) の `lib/removedtree/` の行） <!-- remover:line -->
- **既定ブランチの code scanning は、線への push の run が更新する。** 既定ブランチは線のどれかである。code scanning へ SARIF を
  送る workflow は、自身の `push` に線を path で絞らずに含む。ほかの workflow に呼ばれることは数えない。送信の失敗を許すのは
  Pull Request だけにする（`continue-on-error: ${{ github.event_name == 'pull_request' }}`）。code scanning の障害で merge を止めず、ほかの起動では run を落として、
  既定ブランチの所見が古いことを見えるようにする。障害の間は線の検証が赤いままで、昇格は待つ。線の検証が待つ検査なら、
  送る step とそれを持つ job の `if:`（送る composite action の中で送信へ至る step のものを含む）は、イベントと ref を条件にしない
  決まった項（runner の準備の成否・`always()`）だけで書き —— SARIF のファイルの有無は条件にせず、無ければ送信を落とす ——、
  送る job の実効の permissions（job に無ければ workflow のもの）は `security-events: write` を持つ。その検査は、このリポジトリの SARIF を送る reusable workflow を呼ばず、まとめて起動もしない。ただし、起動が
  <!-- github-code-security:replace-begin -->
  `schedule` を含み、ほかには `workflow_dispatch` だけを持つ workflow（週次の走査の `codeql.yaml` など）は、既定ブランチの code scanning を週に1度更新する
  形なので、この規則の対象にしない。線の検証が結果を待たない
  workflow（`scorecard.yaml`）の `if:` が既定ブランチへの push で送る step に届くかと、リポジトリの外の action と reusable workflow の内側の送信は
  <!-- github-code-security:replace-with -->
  <!-- = `schedule` を含み、ほかには `workflow_dispatch` だけを持つ workflowは、既定ブランチの code scanning を週に1度更新する -->
  <!-- = 形なので、この規則の対象にしない。線の検証が結果を待たない -->
  <!-- = workflow の `if:` が既定ブランチへの push で送る step に届くかと、リポジトリの外の action と reusable workflow の内側の送信は -->
  <!-- github-code-security:replace-end -->
  検査しない

形は `make required-check-lint` が見る。

## Terraform を実行する job

### インフラ内コードの検出への依存

`terraform` を AWS credentials 付きで実行する job は、インフラ内コードの検出の成功に依存させる
（ADR-0601 決定9、ADR-0103）。`needs:` は workflow をまたげないので、その job を置く workflow の中に
`make infra-code-gate` を走らせる job を置き、`needs:` で依存する。例外は、`workflow_call` だけで起動する workflow の
job である。呼ばれた workflow は呼び手の job が始めるまで始まらないので、呼び手の job が、呼び手の workflow の中の
検出の job を `needs:` に持ち、`if:` を持つなら、その最上位の積（`&&`）の1項に `needs.<検出の id>.result == 'success'`
を置けば足りる。呼び手が1つも無いか、検出を待たない呼び手が1つでもあれば違反である。`plan-gate.yaml` の
`detect-infra-code` が、plan の workflow（`terraform-plan*.yaml`）の呼び出しのためのこの検出である。job の `if:` を持つなら
`needs.<id>.result == 'success'` を含め、status の関数（`always()`・`!cancelled()` など）・論理和・否定を置かない
—— 置くと、検出が落ちても credentials を伴う job が走る。検査の workflow の job は `if:` を持たず、`needs`
の暗黙の成功の条件で待つ。検出の job は、その workflow の中で path で絞らない。判定を変える入力
（宣言、Rego、ADR、code owner の宣言）が広いためである。検査の workflow の中の検出は、その workflow が
走るときに走る。`infra-code-gate.yaml` は、`checks.json` の検査 `infra-code-gate` の `paths` に当たる Pull Request で
起動し、その `paths` が検出の読む入力をすべて覆うことは `make infra-code-gate`（`infra-code-gate decl`）が確かめる。

### plan の job

plan の job は、environment `admin-plan` の下で OIDC により plan の role を assume し（ADR-0602 決定14）、管理アカウントの
identity root と workload root を plan する。置き場は2つある。

| job | 起動 | 判定 |
| --- | --- | --- |
| `terraform-plan.yaml` の `plan-admin`（identity root と workload root を、この順に1つの job で plan する） | `plan-gate.yaml` が `call-terraform-plan-admin` で呼ぶ（`checks.json` の `terraform-plan-admin`）。`plan_env` が `admin` なので、base が `admin` の `from` の線で、変更したファイルが `paths` に当たる Pull Request でだけ走る | gate の合否に数える |
| `deploy-gate-admin.yaml` の `run-plan-admin-identity`・`run-plan-admin-workload` | デプロイブランチ `admin` 宛の Pull Request。path で絞らない —— AWS の側の状態は、どのファイルを変えたかと無関係に plan を変える | 同じ workflow の判定の job `plan-admin-identity`・`plan-admin-workload` を、`deploy-admin` の ruleset が直接 required とする（`checks.json` の `terraform-plan-admin` の `contexts`） |
| `terraform-plan-<env>.yaml` の `plan-<env>`（`<env>` は `security`・`log-archive`・`dev`・`stg`・`prd`。identity root と workload root を、この順に1つの job で plan する） | `plan-gate.yaml` が `call-terraform-plan-<env>` で呼ぶ（`checks.json` の `terraform-plan-<env>`）。`plan_env` が `<env>` なので、base が `<env>` の `from` の線で、変更したファイルが `paths` に当たる Pull Request でだけ走る | gate の合否に数える |
| `deploy-gate-<env>.yaml` の `run-plan-<env>-identity`・`run-plan-<env>-workload` | env `<env>` のデプロイブランチ宛の Pull Request（admin と同じ理由） | 同じ workflow の判定の job `plan-<env>-identity`・`plan-<env>-workload` を、`deploy-<env>` の ruleset が直接 required とする（`checks.json` の `terraform-plan-<env>` の `contexts`） |

線の検証は plan を待たない（「線の検証」）。

- **デプロイブランチ宛の plan の required の context は、判定の job が報告する。** `deploy-gate-<env>.yaml` は、検出の job
  `detect-infra-code`、その成功を待つ plan の本体 `run-plan-<env>-<root>`、本体だけを `needs` に持つ判定の job
  `plan-<env>-<root>`（`if: ${{ always() }}`、`make ci-needs-judge`）を持つ。本体を直接 required にすると、検出の
  job の失敗で skip された本体が成功として数えられ、検出が落ちた Pull Request を merge できる。判定の job は本体の
  `failure`・`cancelled`・`skipped` を、どれも不合格にする。判定の job は
  Pull Request の base の commit を checkout して `make ci-needs-judge` を走らせる。plan の行は本体の job のログにあり、
  判定の job のログには無い（`make pr-plan` の `CHECK` は本体の job の名前）。形は `make required-check-lint` が見る

- **identity root の plan は、立ち上げを閉じる順序も判定する（ADR-0604 決定6）。** 段 `ci-bootstrap-close` が
  checkout した木の管理アカウントの identity root の `removed` block を読む。メンバーの plan は、その env を手放す
  `removed` block があれば、変更なしで、取り込んだ module の resource を持つことを求める。管理アカウントの plan は、
  手放す env のメンバーの plan が gate に数えられることを求める。リリース線へ立ち上げを閉じる Pull Request を
  merge できるかは、同じ `plan-gate.yaml` の run の `call-terraform-plan-<env>` が決める

- **公開されるログに plan の全文を出さない。** 全文は plan の出力の Bucket へ置き、ログと job summary
  には終了コード・件数・object の key・SHA-256・版 ID と、全文から導いた値のうち許可の文法
  （`scripts/lib/publicdiag`）に当たるものだけを出す（ADR-0602 決定13、`.makefiles/terraform/operation/ci.mk`）。
  失敗の診断（AWS の service・operation・error code・拒否された Action、条件の失敗のファイルと行）、変わる
  resource の address、Policy の違反の規則の ID と件数がそれに当たり、違反の文は全文へ置く。全文は、
  init・plan・apply の `-json` の stream と、plan の人の読む差分（`terraform show`）を順に持つ。identity root の plan の、CI の role の policy の
  文書の評価（`scripts/aws/bootstrap-check` の `plan-permissions`）も、区分ごとの件数と期待と違う行の要約だけを出し、aws の
  失敗は許可の文法に当たる欄だけを出して、aws の error の文は全文へ置く
- **失敗の診断は、ログと job summary の診断の行から読む。** 原因が AWS の message にだけ在る失敗は全文を、拒否と
  権限の反映の遅れは `make ci-trail`（CloudTrail）を読む（類型ごとの手段は `docs/setup/bootstrap.md` の表）。`make ci-trail` は
  人の手元の入口で、主体は CloudTrail を読むだけの IAM Identity Center の permission set である。permission set が
  配線されるまでは、CloudTrail を読むだけの IAM user で走らせ、root の資格情報では走らせない
  （`docs/setup/bootstrap.md` の「CloudTrail で拒否を引く」）
- **全文は、ログの版 ID で読み、SHA-256 を確かめる。** plan の role は `pr/*`・`branch/*` のどの key にも
  書けるので、版を指定せずに読んだ最新の版は、別の run が書いたものでありうる（ADR-0602 の保証しないこと）。
  `aws s3api get-object --bucket <Bucket> --key <key> --version-id <版 ID> plan.txt` の後、
  `openssl dgst -sha256 -binary plan.txt | base64` がログの sha256 と一致することを確かめる。全文は state の鍵で
  暗号化されており、読む主体には Key Policy による復号が要る。Key Policy が復号を許すのは CI の role だけなので、
  人がこの手順を実行できる主体は無い（`usecases/state-backend/README.md` の unsupported）
- **AWS のアカウント ID は environment `admin-plan` の secret `AWS_ACCOUNT_ID` に置く。** 宣言
  （`environments.json`）は secret を持たないので、管理者が置く。無ければ拒否の step で失敗する
- **fork・Dependabot の Pull Request では、資格情報を取る前の step で失敗する。** skip にしない
  （ADR-0602 決定14）。Copilot coding agent の Pull Request は、人が workflow の実行を承認したときだけ走る。
  この承認を省くリポジトリの設定を有効にしないこと（設定を突き合わせる検査は無い）
- **plan の role を assume した後、plan の前に、apply 系の role の assume が拒否されることを確かめる。**
  `make ci-assume-denied` が同じ job の OIDC token で、`pull_request` で起動する種別のほかのすべての role
  （`scripts/lib/cientry` の `DeniedRoles` が登録簿から求める）を assume し、
  すべてが STS の `AccessDenied` でなければ落ちる。ops-migrate の3つの role（ops-plan・ops-apply・ops-verify）も
  確かめる。log-archive の外の identity root を段1（`ops_ledger_key_lookup = false`。deployment-identity/ADR-0201 決定24）で
  宣言する間は、role の無いアカウントが在りうるので、登録簿の `AssumeDeniedFrom` でこの確かめから外す（段との一致は
  `lib/cientry` のテストが見る）。資格情報は置かない。plan の job のこの step は skip できず、
  欠ければ `make oidc-job-lint` が落ちる。失敗した assume は run ごとに CloudTrail に残る（session 名は `gha-denied-` で始まる）
- **リリース線宛の plan は、管理アカウントの今の状態に対する差分である。** 管理アカウントへ当たっているのは
  デプロイブランチ `admin` の木なので、リリース線へ merge されてまだ `admin` へ昇格していない変更も差分に出る
  （ADR-0603 決定13）。その差分は、リリース線の Pull Request が足す変更より大きいことがある
- job の形（environment、取る role、起動条件、拒否の step、拒否の確認、terraform の経路、`run:` と `env:` に置けるもの）は
  `make oidc-job-lint` が見る。拒否の step の本文はシェルなので字面からは選べず、code owner のレビューが持つ
- **plan の job を持つ workflow の起動は、`workflow_call` だけか、`deploy-gate-<env>.yaml` の `pull_request` だけである。**
  `deploy-gate-<env>.yaml` の `<env>` は plan の job の資格情報の env で、`pull_request` の `branches:` の印は
  `# branch-set: deploy-env:<env>` である（`make oidc-job-lint`）。
  `id-token: write` を渡して reusable workflow を呼ぶ job（`call-terraform-plan-admin`）は、このリポジトリの
  `./.github/workflows/` の下の、`workflow_call` だけで起動する workflow を呼び、permissions を `contents: read` と
  `id-token: write` に限る。呼ばれた側の job は、それ自身として plan の job の規則を受ける（`make oidc-job-lint`）

### apply の job

`terraform-apply.yaml` の `apply-admin-identity` と `apply-admin-workload` は、管理アカウント（env `admin`）のデプロイブランチ
`admin` への push で起動し、OIDC により role を assume して（ADR-0602 決定14）、管理アカウントの root を apply する。
`apply-admin-identity` は environment `admin-apply-identity` の下で apply-identity の role を取って identity root を、
`apply-admin-workload` は environment `admin-apply` の下で apply の role を取って workload root を apply する。path で絞らない。
メンバーアカウントの root は、env ごとの `terraform-apply-<env>.yaml` の `apply-<env>-identity` と `apply-<env>-workload` が、
env のデプロイブランチへの push で、それぞれ environment `<env>-apply-identity` と `<env>-apply` の下で同じ形に apply する
（`<env>` は `security`・`log-archive`・`dev`・`stg`・`prd`）。デプロイブランチの名前は
`branches.json` が env に対応づける（`security`・`log-archive` は env と同じ、`dev`・`stg`・`prd` は `develop`・`staging`・`production`）。
`on.push.branches` は `branches.json` から `make repo-settings-apply` が生成し、`make repo-settings-check` が
ずれを落とす（[`.github/settings/README.md`](../settings/README.md) の「branches.json」）。

- **管理アカウントへ apply するのは `admin` だけである**（ADR-0601 決定4）。リリース線（`release/*`）と
  hotfix の線（`hotfix/*`）は変更を集める線で、その push は apply を起動しない。1つの state に複数の
  ブランチが apply すると、遅れたブランチの push が古い構成を apply し直す。environment `admin-apply-identity`
  と `admin-apply` の deployment branch policy は `admin` だけを許す
- **変更は昇格で当てる。** 変更はまずリリース線へ merge し、そのリリース線から `admin` への Pull Request を
  merge すると apply が走る。`admin` 宛の Pull Request では `deploy-gate-admin.yaml` の出所の検査と plan が走る。`admin` は Pull Request の
  merge でだけ進む（ruleset）
- **`admin` へ入れてよい commit は、ブランチ名ではなく到達性で決まる。** `deploy-admin` の ruleset が required とする
  `deploy-source-check-admin`（`deploy-gate-admin.yaml`）が、次をすべて満たす Pull Request だけを通す（ADR-0603 決定31）。head のブランチ名は見ない —— 保護パターンに
  当たるブランチは書き込み権限で作れるが、デフォルトブランチを変えられるのは管理者だけである
  - デフォルトブランチが `admin` の `from` の線（`release/`）のどれかであり、デプロイブランチ自身でない
  - head の commit が `origin/<デフォルトブランチ>` の祖先である
  - `git merge-tree --write-tree <base> <head>` が衝突せず、その木が head の木と一致する

  これにより `admin` の木は、常にリリース線でレビューされた commit の木と一致する。feature のブランチと
  hotfix の線からは `admin` へ入れられない
- **`admin` への昇格は1件ずつ受け付ける（ADR-0603 決定40〜42）。** 同じ job は、出所の検査の後に `make promotion-lock-gate`
  で受付を判定する。起動の base が今の `admin` の先頭で、その先頭の apply の最新の attempt が identity と workload とも
  成功（または所有者の回復の承認）し、`admin` 宛の open な Pull Request がそれ1つだけのときだけ通す。評価した組は job の
  outputs と artifact（`promotion-lock-<attempt>`）に残し、plan の job はこの job の成功の後に始める。`admin` への merge
  は、merge の直前に `make promotion-lock-merge-check PR=<番号> HEAD=<SHA>` を打ち、0 のときだけ行う
- **`production` への昇格は、先行の apply の成功の後に受け付ける（ADR-0603 決定43〜45）。** `deploy-source-check-prd`
  は、出所の検査の後に `make promotion-order-gate` で受付を判定する。`branches.json` の `after` が名指す先行（`develop`・
  `staging`）のどれかの先頭が、この head を第2親に持つ同じ木の merge commit で、その先頭への push の apply の最新の
  attempt で identity と workload の apply が成功しているときだけ通す。required の context は増やさない。merge は、
  merge の直前に `make promotion-order-check PR=<番号> HEAD=<SHA>` を打ち、最後の行が `promotion-order: verdict accept`
  のときだけ行う
- **昇格は、線の検証が成功した commit だけを運ぶ。** `deploy-admin` の ruleset は `deploy-source-check-admin`・plan・
  `line-gate` を required とし、
  `ci-gate` を required としない。昇格の Pull Request はコードの検査を走らせ直さず、
  head の commit の `line-gate`（「線の検証」）を待つ（ADR-0601 決定10）
- **線の検証の成功は、名前ではなく run で確かめる（ADR-0603 決定31・38）。** required の check は名前と報告元の app でしか
  照合されず、head の木の `pull_request` の workflow が同じ名前の job を走らせても満たせる。`deploy-source-check-<env>` は、
  上の3つに加えて、head の commit にデフォルトブランチへの push で起動した `line-verify.yaml` の run が在り、その最新の
  attempt が成功し、その attempt の job `line-gate` が成功していることを、GitHub が run に付ける起動のイベント・ブランチ・
  workflow のファイル・attempt と job の結論で確かめる。job の結果を読んだ後に run を読み直し、attempt・status・conclusion が
  変わっていれば（再実行が始まった）成功と数えない。記録の欄が欠けた run は、ほかの run が成功していても読めない誤りにする
- **昇格の merge の手順（ADR-0603 決定31）。** どのデプロイブランチでも次の順に行う。job の定義は head の木のものなので、
  同じ確かめを手元で取り直し、merge を確かめた head に固定する
  1. `git fetch origin` の後で `make promotion-source-check PR=<番号> HEAD=<SHA>` を打ち、0 のときだけ進む。成功すると、
     最後に merge のコマンドを出す
  2. merge は、確かめたリポジトリと head に限って行う: `gh pr merge <番号> --repo <owner/name> --merge --match-head-commit <SHA>`。head が動いていれば
     GitHub が merge を拒む
  3. merge の後に `git fetch origin` を打ち、`make promotion-reporter-check PR=<番号> HEAD=<SHA>` を打つ。期待（宛先・
     required の context・それを報告する workflow のファイル）は、作業ツリーではなく merge commit の第1親（merge の前の宛先の
     先頭）の木を git の object から読んで導く —— 作業ツリーは、昇格した、まだ信頼しない木でありうる。required の名前の
     check を期待する workflow のほかが報告していれば、知らせて次の昇格を止める
- **デプロイブランチはどれも env を持つ（ADR-0603 決定36）。** 出所の検査を課すのは env を持つデプロイブランチの ruleset
  なので、`make repo-settings-check` が env を持たないデプロイブランチを落とす
- **止めるときは、`admin` 宛の Pull Request を merge しない。** 後続の apply は `admin` への merge でだけ起きる
  （ADR-0601 決定19）。デフォルトブランチは動かさない
- **昇格は開くときに承認し、緑ならすぐ merge する。** どのデプロイブランチでも同じである。CI が緑で、plan の行と
  変わる resource の一覧が本文の見込みと一致すれば、すぐ merge する。merge の前に止めるのは ADR-0601 決定10 の
  場合だけである。リリース線への merge は止めない。昇格の Pull Request の CI の間に merge すると、head が進んで
  その CI が走り直すだけで、確かめていない木は入らない（`deploy-source-check-<env>`、ADR-0603 決定31）。リリース線への
  merge は次の昇格まで実環境に当たらず、apply の失敗は後続の apply で直る（ADR-0601 決定19）ので、apply の
  終わりも待たない
- **hotfix の間は、どのデプロイブランチへも昇格できない。** `scripts/release/release` がデフォルトブランチを `hotfix/*` へ
  移すと、デフォルトブランチが `from` の線でないので `deploy-source-check-<env>` が落ちる。hotfix を閉じたら、管理者が
  デフォルトブランチをリリース線へ戻し（`gh repo edit --default-branch release/vX.Y.Z`）、hotfix の修正を
  リリース線へ merge してから昇格する。デフォルトブランチの戻し忘れは `deploy-source-check-<env>` が昇格の時点で
  落とすが、修正をリリース線へ merge したことはどの検査も見ない
- **タグは、`production` の apply の成功の後に人が打つ。** 成功は、`terraform-apply-prd.yaml` の run の
  `apply-prd-identity` と `apply-prd-workload` の両方の成功を言う。`make tag-*` は apply の成否を確かめない
- **Pull Request の plan を持ち越さない。** job が push の commit で plan し直し、その plan に Policy
  （identity root は `plan.stateful_protection`・`plan.kms_key_policy`・`plan.resource_policy_exclusive`・`plan.s3_bucket_namespace`・
  `plan.state_backend_write_deny`・`plan.state_backend_bucket`、workload root は root ごとに `ci.mk` の `POLICY_NAMESPACES_<ENV>_WORKLOAD` が並べるもの。どの root にも `plan.stateful_protection`・`plan.s3_bucket_namespace` が掛かる。ほかの Policy が workload root の実 plan に掛からない理由は `usecases/ops-notification/README.md` の
  保証しないもの）を掛け、通った plan だけを apply する（ADR-0601 決定6、ADR-0604 決定11、
  `.makefiles/terraform/operation/ci.mk` の `CI_APPLY`）。plan は lock を取る。変更の無い plan も apply する
- **古い commit を apply しない。** 再実行は元の run の commit と payload を使うので、job の `if:` は古い
  run を止めない。資格情報を取る前の step（`refuse-stale`）が、起動したブランチの先頭の commit を
  `git ls-remote` で取り直し、run の commit と違えば失敗する。先頭を1つに決められなくても失敗する。lint
  （`make oidc-job-lint`）は、その step の `run:` がこの並びの行だけから成り、REST API を呼ぶ道具（`gh`・
  `curl`・`wget`・`api.github.com`）を字面に持たないことを見る —— REST の上限は PR の CI と分け合う。
  並びの形は `scripts/README.md` の `oidc-job-lint/` の行が持つ。どのブランチから起動できるかは environment が限る
- **concurrency は workflow 全体に1つ置き、実行中の apply を止めない。** 待っている run は後から来た
  run に置き換わるので、線の途中の commit は apply されず、最新の commit だけが apply される
- **公開されるログに terraform の出力を出さない。** ログには plan と apply の終了コード・件数と、全文を置いた
  object の key・SHA-256・版 ID と、許可の文法に当たる診断の行だけを出し、job summary には件数と apply の成否と
  同じ key・SHA-256・版 ID と診断の行だけを出す（plan の job と同じ。失敗の経路でも job summary を書く）。apply の全文は、identity root なら plan の全文と同じ Bucket の
  `apply/` の下へ apply-identity の role が置き、workload root なら apply の出力の Bucket へ apply の role が
  置く（ADR-0602 決定13）。Bucket の名前と key を得た後は、plan・Policy・apply の
  どこで失敗しても全文を置いてから失敗する。apply には job の `timeout-minutes` より短い時間
  （`scripts/aws/tf-local` の `applyTimeout`）で SIGINT を送り、terraform がそれで止まれば全文を置いてから失敗する。
  job の cancel か `timeout-minutes` の到達で止まったときと、置き場への書き込みが失敗したときは、全文を置けない
- **AWS のアカウント ID は environment `admin-apply-identity` と `admin-apply` の secret `AWS_ACCOUNT_ID` に置く。**
  無ければ拒否の step で失敗する。置いてから「Re-run failed jobs」で再実行する（先頭の commit のままなら通る）
- 検出の job は `apply-infra-code-gate` として、この workflow に置く。`infra-code-gate.yaml` の
  `infra-code-gate` と同名にすると、必須 context を報告する job が2つになる（`make required-check-lint`）
- **apply する木で、resource の作成の順序と層の規則と root の構成を確かめる。** `apply-resource-order-check` が
  `make resource-order-check`（[`conftest/hcl/resource_order/`](../../conftest/hcl/resource_order/README.md)）を、
  `apply-layer-check` が `make layer-check`（[`conftest/hcl/layer/`](../../conftest/hcl/layer/README.md)）を、
  `apply-root-check` が `make root-check`（[`conftest/hcl/root/`](../../conftest/hcl/root/README.md)）を
  走らせ、apply の job はその成功を `needs` と `if:` で待つ。Pull Request では gate が判定する `terraform-gates.yaml`（`checks.json` で `required` が `true`）の
  `tf-lint` が同じ検査を走らせ、その配線が外れれば `make oidc-job-lint` が落ちる。ただし必須検査は base の
  更新を要求しないので、merge された木は検査されていないことがある。資格情報を取る job が `needs` に置ける job は、次に限る（`make oidc-job-lint`）。`revert-plan` の `needs` には
  検査の job を置かない —— revert は apply の job の結果だけで決まり、検査が落ちた apply の job は `skipped` で終わる
  - 検出の job と、この3つの検査の job。どれも決めた make だけを走らせ、skip も失敗の無視もできない形に限る
  - workload root の apply の job に限り、同じ workflow で同じ env の identity root の apply の job。待つ側の `if:` は、
    その `result == 'success'` を含む。identity root の apply が apply の role の権限と permissions boundary を書き、
    workload root の apply がそれを使うので、同じ run の中で順に当てる
- **root ごとに、plan・apply・lock の解除・lock を残す job を1つずつ置く。** root は `env/<env>/identity/`（identity root）と
  `env/<env>/`（workload root）に限り（ADR-0604 決定5）、それぞれに Pull Request で起動する plan の job が1つ以上、
  apply の job と lock の解除の job と lock を残す job がちょうど1つずつ要る。state の取り込み直しの job（ADR-0602 決定13）は、
  取り込み直す型を持つ root にだけ、多くとも1つ置く。make の入口は `ci-<種別>-<env>-<root>`
  （種別は `scripts/lib/cientry` の登録簿の種別、`<root>` は `identity` か `workload`）。root を足す変更は、同じ変更でその job を足す。
  配置と job の過不足は `make oidc-job-lint` が、root が呼ぶ usecase と backend の設定（key が ADR-0604 決定7 の値で、
  lock file を使う）は `make root-check` が落とす
- **env ごとに、apply の workflow と lock の解除の workflow と lock を残す workflow を1つずつ置く。** 1つの workflow が複数の env の apply を
  持つと、`on.push.branches` を1つのデプロイブランチに決められない（`make repo-settings-check`）。同じ env の
  identity root と workload root の apply の job は同じ workflow に置く。lock の解除の job と lock を残す job も、それぞれ env ごとの
  workflow にまとめる。state の取り込み直しの job は root ごとの workflow に置き、管理アカウントの identity root の job は
  `terraform-reimport-admin-identity.yaml` に置く。workflow のファイル名は変えない —— `apply-revert` は最後に成功した run を workflow の
  ファイル名で引くので、改名はその履歴を断つ。env `admin` の workflow は env の無い名前（`terraform-apply.yaml` など）の
  まま置き、ほかの env の workflow は `terraform-{plan,apply,unlock,lock-hold,reimport}-<env>.yaml` と名付ける
- **workload root の apply の全文は、apply の出力の Bucket に置く。** identity root の全文は plan の出力の
  Bucket の `apply/` に置く。apply の role は plan の出力の Bucket に書けない（`scripts/aws/tf-local` の `ci-prepare` が選ぶ）
- job の形（environment、取る role、起動条件、検出・順序の検査・層の検査への依存、拒否の step、terraform の経路、concurrency、
  `run:` と `env:` に置けるもの）は
  `make oidc-job-lint` が、apply の入口が plan の失敗・終了コードと JSON の食い違い・Policy の違反と評価の欠け
  のどれでも apply を呼ばずに非ゼロで終わることは、`scripts/aws/tf-local` の段のテストが偽物の
  terraform・aws・conftest で段を順に起動して見る

保証しないこと:

- **Pull Request の plan と、apply の plan が同じであること。** 必須検査は base の更新を要求しない
  （ruleset の宣言の `strict_required_status_checks_policy: false`）ので、merge された木は
  最後に plan された木と違いうる。apply の job の plan と Policy が最後の関門である
- **新しいリリース線を、そのまま `admin` へ昇格できること。** 新しい線は `production` から切る。`admin` が
  新しい線に無い変更を持つと（古い線をリリースする前に新しい線を切った、など）、merge の結果の木が head の木と
  一致せず、`deploy-source-check-admin` が落ちる。回復は、古い線を新しい線へ merge する Pull Request（base merge）で
  その変更の履歴を新しい線へ入れることである。その変更が要らなければ、続けて新しい線の上で revert する。
  そのうえで昇格する
- **GitHub の merge の結果が、`deploy-source-check-admin` が `git merge-tree` で求めた木と一致すること。** 必須検査は
  base の更新を要求しないので、検査の後に `admin` かデフォルトブランチが進むこともある。違えば、apply の失敗の
  revert の判定が `admin` の先頭とその第2親の木の不一致として検出し、revert を用意しない。merge の直前の照合
  （`make promotion-lock-merge-check`）が見るのは受付の組（Pull Request の head、`admin` の先頭、apply の attempt）までで、
  デフォルトブランチの先頭と、成立した merge の木は見ない。照合を呼ばない merge（GitHub の画面など）と、照合から merge
  の成立までの間の割り込みも見ない（ADR-0603 決定40 と保証範囲）

### lock の解除の job

`terraform-unlock.yaml` の `unlock-admin-identity` と `unlock-admin-workload` は、人が `workflow_dispatch` で起動する。
メンバーアカウントの root の lock は、`terraform-unlock-<env>.yaml` の `unlock-<env>-identity` と `unlock-<env>-workload` が、
それぞれ environment `<env>-unlock-identity` と `<env>-unlock` の下で同じ形に外す。起動するブランチは env のデプロイブランチ `<branch>` である（`gh workflow run terraform-unlock-<env>.yaml --ref <branch>`）。
`unlock-admin-identity` は environment `admin-unlock-identity` の下で unlock-identity の role を assume して、管理アカウントの
identity root の state に残った lock file（`identity/terraform.tfstate.tflock`）を外す。`unlock-admin-workload` は
environment `admin-unlock` の下で unlock の role を assume して、workload root の lock file（`workload/terraform.tfstate.tflock`）を
外す。1回の起動で両方の root を見て、lock の無い root では何もしない。apply の job が timeout・cancel・
ランナーの障害で止まると lock file が残り、以後の apply は lock の取得で落ちる。書き込みの拒否
（ADR-0604 決定9）が入り、bootstrap の一時 IAM user の例外が外れた後は、state Bucket に書ける IAM の主体は CI の role だけなので、人はこの job で外す。

- **unlock-identity と unlock の role は、それぞれの root の lock file を外すことしかできない。** 持つのは、prefix を lock file の
  key に限った state Bucket の一覧と、lock file の読み取りと削除だけである。復号は、state の鍵の Key Policy が
  同じ lock file の object に限って許す。`s3:PutObject` と `s3:DeleteObjectVersion` は持たない
  （deployment-identity/ADR-0201 決定9・11）。environment は apply の environment と分け、デプロイブランチ
  `admin` だけを許す（ADR-0602 決定13-14）
- **apply の concurrency の group に入らない。** この workflow は自分の group を `cancel-in-progress: false`
  で持つ。apply の run を待たせも取り消しもせず、lock の解除の run どうしは直列になる。apply に対する安全性は
  次の3つが担う
  - **閾値**: 消すのは、apply の job の `timeout-minutes` に余裕を足した時間より古い lock だけである。apply の
    job はその時間を超えて走らないので、走っている apply の lock は閾値に届かない。古さは S3 が記録した
    lock file の `LastModified` で測る。閾値は `scripts/aws/tf-local` の定数で、apply の job の
    `timeout-minutes` とのずれは tf-local のテストが見る
  - **読んだ版の条件**: 読んで判定した版だけを、その ETag を条件にした削除（`delete-object --if-match`）で
    消す。判定の後に lock file が置き換わっていれば、削除は失敗する。`ci-unlock` がこの形で消すことは
    `scripts/aws/tf-local` の段のテストが見る
  - **Terraform の lock の取得**: Terraform v1.17.1（版は `mise.toml`。`scripts/aws/tf-local` の `lockFormatTerraform`
    との一致は tf-local のテストが見る）の S3 backend は、lock file を `If-None-Match: *` の
    条件付きの書き込みで作る（`lockWithFile`）。lock file が在る間は apply の lock の取得が失敗するので、
    2つの apply が同時に lock を持つことは無い。この性質を見る検査はリポジトリに無い

  group が同じ root の apply の job の group と違うことは、`make oidc-job-lint` が workflow をまたいで照合する
- **新しい lock は消さない。** ID などを出して失敗する。lock が無ければ何も消さずに成功する
- **CI のランナーが apply の job か lock を残す job か state の取り込み直しの job で取った lock だけを消す。** apply の job は plan で
  lock を取ってから apply し、lock を残す job は plan で lock を取って止まるので、`Operation` が `OperationTypePlan` と `OperationTypeApply`
  の lock を消す。state の取り込み直しの job は `terraform state rm`（`Operation` は `state-rm`）と `terraform import`（種別の無い
  operation の `OperationTypeInvalid`）で lock を取るので、workload root（VPC BPA の取り込み直しの入口を置く root）ではその2つも消す。
  管理アカウントの identity root の取り込み直しの job は `terraform untaint`（`Operation` は `untaint`）で lock を取るので、その root
  ではそれも消す。メンバーアカウントの identity root で消すのは `OperationTypePlan` と `OperationTypeApply` だけである。`Who` が `runner@` で始まらない lock と、`Operation`
  が root ごとのこの集合に無い lock は、古くても ID などを出して失敗する（ADR-0604 決定8）。人の手元の apply の
  lock は、その apply を実行した人が `terraform force-unlock` で外す
- **版を指定せずに消す。** 版管理の下で delete marker になり、消した lock の版は lifecycle の日数
  （state-backend/ADR-0103）まで残る。ログに消した lock の版 ID と delete marker の版 ID を出すので、
  run のログから版を辿れる。版 ID の無い（版管理の外の）lock は消さずに失敗する
- **terraform は呼ばない。** `terraform force-unlock` は init を要し、lock の ID を lock file から読むので
  ID の照合が自己参照になり、削除に条件を付けない
- **ログに出すのは lock の ID・Operation・Who・Version・Created・LastModified・経過分と版 ID だけである。**
  `Path`（Bucket 名がアカウント ID を含む）と `Info` は出さない。`Who` は GitHub-hosted runner の利用者
  （`runner@` で始まる）のときだけそのまま出し、それ以外は伏せる —— 人の手元の利用者名とホスト名を
  公開のログに出さない
- **自動では起動しない。** 残った lock は apply が途中で止まった信号であり、外す前に人が止まった run の
  ログを見る。push でも起動しない —— merge のたびに lock を消す経路になる
- **外した後、lock で落ちた apply の run を「Re-run all jobs」で再実行する。** `admin` の先頭の
  commit のままなら `refuse-stale` を通る。「Re-run failed jobs」では成功した identity root の job が新しい attempt に
  入らず、次の昇格の受付（ADR-0603 決定40）が、最新の attempt で identity と workload の両方の成功を見つけられない
- **`admin` から起動する**（`gh workflow run terraform-unlock.yaml --ref admin`）。hotfix の間も同じである。
  古い commit の拒否（`refuse-stale`）と検出への依存（`unlock-infra-code-gate`）は、apply の job と同じで
  ある。job の `if:` は ref で絞らず、起動できるブランチは environment `admin-unlock-identity` と `admin-unlock` が `admin` だけに
  限る。`admin` 以外から起動した run を environment が失敗にするか skip にするかを、GitHub の文書は述べていない
- **AWS のアカウント ID は environment `admin-unlock-identity` と `admin-unlock` の secret `AWS_ACCOUNT_ID` に置く。** 無ければ
  拒否の step で失敗する
- 通知は持たない。人が起動し、結果を画面で見る
- 許す AWS の宛先は `aws-state` クラス（STS と S3）だけである。egress の `root` はこの job も名指すが、
  型の宛先は `ci-unlock-*` だけを呼ぶ job に求めない（「ランナーの封じ込め」節）
- job の形は `make oidc-job-lint` が、`ci-unlock` が lock の無いとき以外は lock を消すか非ゼロで終わり、
  新しい lock・置き換わった lock・読めない lock・人の手元の apply の lock を消さないことは `scripts/aws/tf-local` の段のテストが
  偽物の aws で見る

保証しないこと:

- **CI のランナーの lock が、apply の job か lock を残す job か state の取り込み直しの job のものであること。** `Who` と `Operation` は
  lock の書き手が書く値で、`runner@` で始まる利用者がそれらの job の外で取った同じ `Operation` の lock も、閾値を超えれば消す
- **読めない lock file を外すこと。** 中身を Terraform の lock として読めない lock file と、版 ID の無い
  lock file は、消さずに失敗する。一時 IAM user の書き込みが拒否された後は、
  それを外す手順がこのリポジトリに無い（ADR-0602 決定9）
- **起動できる人を絞ること。** write 権限を持つ人なら起動できる。environment の reviewer は置かない ——
  障害のときに人が1人しか居なくても外せるようにする。実行されるのは `admin` の先頭の workflow と
  コードだけで、できることは閾値を超えた lock file 1つを消すことに限られる

### lock を残す job

メンバーアカウントの root では、`terraform-lock-hold-<env>.yaml` の `hold-<env>-identity` と `hold-<env>-workload` が、
それぞれ environment `<env>-apply-identity` と `<env>-apply` の下で同じ形に lock を残す。起動するブランチは `<env>` である。

`terraform-lock-hold.yaml` の `hold-admin-identity` と `hold-admin-workload` は、人が `workflow_dispatch` で起動し、
それぞれの root の apply の job と同じ environment と role（identity root は `admin-apply-identity` と apply-identity、workload root は
`admin-apply` と apply）を取って、管理アカウントの root の state に lock を取り、外さずに残す。1回の起動で両方の root に lock を
残すので、閾値を過ぎて外すまで、両方の root の apply が止まる。lock の解除の role の権限（lock file の一覧・読み取り・削除と、その復号）は
lock が残る障害が起きるまで使われないので、bootstrap の段5 でこの job が残した lock を `Terraform Unlock` で外し、
障害の前に一度実物で評価する（ADR-0604 決定8）。Actions の画面で apply の run を取り消しても lock は残らない ——
terraform は取り消しの信号（SIGINT・SIGTERM）で lock を外してから止まる。

- **lock は terraform 自身に取らせる。** `CI_HOLD`（`.makefiles/terraform/operation/ci.mk`）は init の後、lock が
  無いことを確かめてから、lock を取る `terraform plan`（`-parallelism=1`）を裏で起動する。plan の全文に lock を
  取った後の行（resource の `Refreshing state...` か data source の `Reading...`）が現れたら SIGKILL で止める。
  lock file は Terraform の S3 backend が書くので、`Terraform Unlock` が相手にするのは障害で残る lock と同じ形の
  lock である。待つ判定は `scripts/aws/tf-local` の `ci-hold-plan` が持つ
- **残った lock を確かめてから成功する。** 止めた後に lock file の一覧を取り直し、lock が残っていて、`Who` が
  `runner@`・`Operation` が `OperationTypePlan` の、lock の解除が消す形であることを `tf-local ci-hold-verify` で確かめる。
  ログに lock の説明と、`Terraform Unlock` が消せるようになる時刻（`LastModified` に閾値を足した時刻）を出す。
  plan が行を出す前に終わった、止めた後に lock が無い、消せない形の lock が残った、のどれでも失敗する。どの段で
  終わっても、裏の terraform は `ci-hold-plan` が止める
- **起動の前に lock が無いことを確かめる。** 前の apply が残した lock を、この job が残した lock と取り違えない。
  lock が在れば plan を起動せずに失敗する
- **apply しない。** state と AWS の resource を変えず、plan の出力も保存しない。plan の全文はランナーの外に出さない
- **apply の concurrency の group に入る。** workflow 全体の group を、apply の job と字面で同じ
  `terraform-apply-admin` にし、`cancel-in-progress: false` で持つ。apply と並んで走って lock を奪い合わず、
  実行中の apply の後ろで待つ。ただし GitHub は、同じ group で待っている run を後から来た run で置き換える。
  apply の run が待っている間にこの job を起動すると、その apply の run は走らずに取り消され、通知も出ない。
  起動の前に、`admin` で走っている apply の run と待っている run が無いことを確かめる（`docs/setup/bootstrap.md` 段5 手順6）
- **lock を残している間、その root の apply は lock の取得で落ちる。** 落ちた apply は通知され、lock の失敗は
  revert しない（「apply の失敗の revert」）。`Terraform Unlock` が消せるのは閾値を超えた後なので、それまでは
  apply が止まる。外した後、`admin` の先頭の commit の apply の run を再実行する
- **`timeout-minutes` は閾値の apply の job の時間を超えない。** この job が閾値より長く生きると、生きている
  plan が持つ lock を lock の解除が消しうる。`make ci-hold-*` を走らせる job の `timeout-minutes` が
  `scripts/aws/tf-local` の閾値以下であることは、tf-local のテストが見る
- **lock を残す workflow に、ほかの CI の入口を持つ job を置かない。** lock の解除の workflow にも lock を残す job を
  置かない。同じ run の中で、lock を残す処理と apply か lock の解除が並んで走る（`make oidc-job-lint`）
- **`admin` から起動する**（`gh workflow run terraform-lock-hold.yaml --ref admin`）。古い commit の拒否
  （`refuse-stale`）と検出への依存（`hold-infra-code-gate`）は apply の job と同じである。順序・層・root の
  検査には依存しない —— apply しないからである
- **AWS のアカウント ID は environment `admin-apply-identity` と `admin-apply` の secret `AWS_ACCOUNT_ID` を読む。** apply の job と
  同じ secret である
- 通知は持たない。人が起動し、結果を画面で見る
- 許す AWS の宛先は、その root の apply の job と同じクラスである。`ci-hold-*` は terraform を
  呼ぶ入口なので、egress の `root` に名指され、型の宛先を求められる（「ランナーの封じ込め」節）
- job の形（role・environment・concurrency の group の apply の job との一致、起動条件、拒否の step、入口）は
  `make oidc-job-lint` が、lock を残す入口の段が apply も削除も書き込みもせず、lock を確かめるまで成功しないことは
  `scripts/aws/tf-local` の段のテストが偽物の terraform と aws で見る

保証しないこと:

- **plan が lock を持つ時間が、待つ判定と SIGKILL に間に合うこと。** plan が lock を取った後の行を出してから
  終わるまでの間に止められなければ、lock は残らず job は失敗する。起動し直せば足りるが、繰り返し失敗するなら
  root の plan が速すぎる
- **SIGKILL で止めた terraform の provider のプロセスが、すぐに止まること。** 片付けはランナーの job の終わりに
  任せる

### state の取り込み直しの job

`terraform-reimport.yaml`（`admin`）と `terraform-reimport-<env>.yaml` の `reimport-<env>-workload` は、人が `workflow_dispatch` で
起動し、その env の workload root の apply の job と同じ environment（`<env>-apply`）と role（apply）を取って、apply が AWS 側では
宣言どおりに終えたのに provider が taint した resource を、AWS の resource を変えずに state へ取り込み直す（ADR-0602 決定13）。
対象の型は VPC Block Public Access である。原因と撤回の条件は `usecases/account-baseline/README.md` の故障モードの表が、
起動から apply の走らせ直しまでの手順は `docs/setup/account-baseline.md` 3.3 が持つ。

- **対象の region を入力に取らない。** `CI_REIMPORT`（`.makefiles/terraform/operation/ci.mk`）は init の後、`terraform show -json`
  の state から taint された VPC Block Public Access の instance を求め（`ci-reimport-targets`）、その region だけを扱う。taint が
  無ければ、region ごとの VPC Block Public Access の設定を読まず、state も変えずに成功する（資格情報の確かめ・state Bucket と鍵の
  読み取り・init・state の読み取りは走る）。起動は入力の無い手動の起動だけである（ADR-0602 決定14）
- **state を変える前に、AWS 側が宣言どおりであることを確かめる。** region ごとに `ec2 describe-vpc-block-public-access-options`
  を読み、mode が宣言（`block-bidirectional`）で状態が `update-complete` であることを確かめる（`ci-reimport-check`）。1つでも
  違えば state に触れずに失敗する。反映を待ってから起動し直す
- **state だけを直す。** 外す直前に、taint が確かめたときと同じ region に付いていることを確かめ直し、違えば state に触れずに
  失敗する。そのうえで region ごとに、resource を state から外し（`terraform state rm`）、`<region>@<region>` で import し直す。
  region を付けない import は provider の既定のリージョンを state に書く。取り込んだ後の state で、id・region・mode が宣言どおりで
  taint が外れたことを確かめるまで成功しない。判定は `scripts/aws/tf-local` の `ci-reimport-targets`・`ci-reimport-check`・
  `ci-reimport-import`・`ci-reimport-show` が持ち、1つの段は terraform か aws の一方だけを起動する
- **apply しない。** AWS の resource を変えず、plan も保存しない。取り込み直した後の差分は、apply の run の再実行か昇格で、
  いつもの plan と Policy を通して当てる
- **apply の concurrency の group に入る。** workflow 全体の group を、その env の apply の job と字面で同じにし、
  `cancel-in-progress: false` で持つ。apply と並んで lock を奪い合わない。lock を残す job と同じく、apply の run が待っている
  間に起動すると、その apply の run は取り消される
- **取り込み直しの workflow に、ほかの CI の入口を持つ job を置かない。** 別の root の取り込み直しの job も置かず、job に
  `strategy`（matrix）を置かない。1回の起動が、1つの root の state だけを1つの job で書き換える。lock の解除の workflow にも
  置かない（`make oidc-job-lint`）
- **terraform と aws の stderr を公開のログへ出さない。** terraform の stderr はランナーの中の全文にだけ置き、aws の失敗は
  許可の文法に当たる欄だけを出す。照合の失敗は、違う欄の名前だけを出し、値を出さない（ADR-0602 決定13）
- **`<env>` のデプロイブランチから起動する**（`gh workflow run terraform-reimport-<env>.yaml --ref <branch>`。`admin` は
  `terraform-reimport.yaml --ref admin`）。古い commit の拒否（`refuse-stale`）と検出への依存（`reimport-infra-code-gate`）は
  apply の job と同じである。順序・層・root の検査には依存しない —— apply しないからである
- **途中で止まった lock は、lock の解除の job が外せる。** `state rm` と `import` の lock も、S3 の `LastModified` から閾値（apply の
  job の `timeout-minutes` の30分に余裕の5分を足した35分）を超えた後に `Terraform Unlock` が消す。workload root の lock に限る
  （「lock の解除の job」）。この job の `timeout-minutes` は apply の job と同じ30分である（`scripts/aws/tf-local` のテスト）
- 通知は持たない。人が起動し、結果を画面で見る
- 許す AWS の宛先は、その root の apply の job と同じクラスである
- job の形（role・environment・concurrency の group の apply の job との一致、起動条件、拒否の step、入口、root ごとに多くとも1つ）は
  `make oidc-job-lint` が、入口の段が AWS 側が宣言どおりでなければ state を変えず、apply しないことは `scripts/aws/tf-local` の段のテストが
  偽物の terraform と aws で見る

保証しないこと:

- **taint の原因が、provider の待ちの失敗であること。** 段が見るのは、AWS 側の設定が宣言どおりであることと、state で taint
  されていることだけである。どちらも満たせば、ほかの原因の taint も取り込み直す。起動の前に、apply の診断の `kind=bpa-default-state`
  を確かめる

管理アカウントの identity root の `terraform-reimport-admin-identity.yaml` の `reimport-admin-identity` は、同じ入口の段
（`CI_REIMPORT`）を、identity root の apply の job と同じ environment（`admin-apply-identity`）と role（apply-identity）で走らせ、
CI の apply が作成の後に失敗して残した taint のうち、回復の対象として宣言された address の taint を、AWS の resource を変えずに外す
（ADR-0602 決定13）。対象は `conftest/plan/decl.json` の `identity_recovery` の permission set と、`state_backend.instances` の
`admin-identity` の接頭辞から導く立ち上げの中のメンバーの state の鍵で、原因と撤回の条件は
`usecases/organization-baseline/README.md` と `usecases/state-backend/README.md` の故障モードの表が、手順は
`docs/setup/organization-baseline.md` 3.3 と `docs/setup/member-bootstrap.md` 3.2 が持つ。上の規則のうち、入力を取らないこと・
apply しないこと・concurrency の group・ほかの入口を置かないこと・stderr を出さないこと・起動のブランチ（`--ref admin`）は同じである。

- **宣言の外の taint があれば、何も変えない。** `ci-reimport-targets` は state の taint をすべて宣言と突き合わせ、1つでも宣言の外に
  あれば、address を出さずに件数だけを出して止まる。メンバーの宣言が無い間（立ち上げの中のアカウントが無い間）は、メンバーの鍵の
  taint も宣言の外である
- **state を変える前に、同じ実体が AWS に在り、作成を終えていることを確かめる。** permission set は state の ARN で読め、state の
  tag（所有の tag）をすべて同じ値で持つこと、メンバーの鍵は、鍵の ARN のアカウントが state の組織のアカウントのうち宣言の env の
  ものと一致することを求めてから、そのアカウントの `OrganizationAccountAccessRole` を引き受けて、state の ARN の鍵が有効で削除の
  予約が無く、単一 region の顧客管理の鍵であることを読む（`ci-reimport-check`）。管理アカウント自身の鍵は対象にしない
- **taint だけを外す。** 外す直前に、対象の address と識別子が確かめたときのままであることを確かめ直し、1件ずつ `terraform untaint`
  を打つ。外した後の state で、taint が無く確かめた実体を指すことを確かめるまで成功しない（`ci-reimport-import`・`ci-reimport-show`）
- 外した後の差分（メンバーの鍵の alias と Key Policy など）は、通常の plan と Policy を通して当てる。メンバーの鍵では、先に
  `creating` を外す（`docs/setup/member-bootstrap.md` 3.2）
- 途中で止まった `untaint` の lock は、閾値を超えた後に `Terraform Unlock` の `unlock-admin-identity` が消す（「lock の解除の job」）

保証しないこと:

- **taint の原因が、宣言した故障モードであること。** 段が見るのは、宣言した address で、同じ実体が在り作成を終えていることだけである。
  permission set の割当や付与、鍵の alias と Key Policy の状態は見ない。それらは後の plan が示す
- `OrganizationAccountAccessRole` が鍵を読めること（作成の直後の既定の Key Policy に依る）と、apply-identity の role の読み取りの
  権限が実際の要求に足りること。実環境で taint を起こして確かめてはいない

### drift の job

`terraform-drift.yaml` の `drift-admin-identity` と `drift-admin-workload` は、毎日の schedule と入力の無い
`workflow_dispatch` で起動し、environment `admin-plan` の下で plan の role を取って、管理アカウントの identity root と
workload root を plan し、drift を検出する（ADR-0601 決定12）。検出は通知であり、適用も自動修復もしない（同 決定13・14）。
メンバーアカウントの root は、同じ workflow の `drift-target-<env>`・`drift-infra-code-gate-<env>`・`drift-<env>-identity`・
`drift-<env>-workload` が、environment `<env>-plan` の下で同じ形に見る。
新しい role も environment も持たない —— plan の role の信頼条件は environment の名前で job を限り、event と ref を見ない
（ADR-0602 決定14）。

- **plan する木は、デプロイブランチ `admin` の先頭の commit である。** AWS に当たっているのはデプロイブランチの木なので、
  schedule が走るデフォルトブランチの木を plan すると、昇格していない変更がいつも差分に出て drift と区別できない。
  資格情報を持たない `drift-target-admin` が `make ci-target-drift` で先頭の commit を git から取り（ブランチの名前は
  `branches.json` から導く）、検出の job `drift-infra-code-gate-admin` と drift の job は、その commit を checkout する
  （ADR-0601 決定9 を同じ commit で満たす）。手動の起動もデフォルトブランチから行い、plan する木は起動した ref ではなく
  デプロイブランチの先頭である
- **昇格の前の root は判定しない。** 昇格は root の単位で見る。`drift-target-admin` は、デフォルトブランチの木の drift の
  入口ごとに、デプロイブランチの木の `ci.mk` が同じ入口を持つかを `promoted-<env>-<root>` に出し、持たない root（入口を
  足した変更が merge されてから昇格するまで）の drift の job は走らない。報告は昇格の前の root を除いた集合で判定し、
  昇格の前の root の件数を job summary に出す。昇格済みの root が1つも無い回だけ、issue を動かさず通知もしない。
  木の job と検出の job の失敗は、昇格の済みに依らず失敗である
- **判定は1回の `terraform plan -detailed-exitcode` と、plan の JSON の2つの欄による**（ADR-0501 決定4）。
  `resource_changes`（宣言との差）が1件でもあるか終了コードが 2 なら drift、`resource_drift`（前回の state と refresh した
  実態の差）は、変わった最上位の属性がすべて ADR-0601 決定20 の一覧の組（resource type と属性）である項目だけを外し、
  残りがあれば drift とする。一覧は ADR の表から `scripts/lib/ownedattrs` が読み、読めなければ判定しない。
  role とバケットの、同じ module の個別の resource の Terraform 自身の写しが古いだけの項目も、ADR-0601 決定12 の条件で外す。
  削除・置換は一覧の resource type でも外さない。`check` block（ADR-0601 決定23）の結果は読まない。plan は lock を
  取らず（ADR-0604 決定8）、Policy も掛けない —— 適用の判断をしないからである
- **plan した commit と木を記録する。** drift の job は、checkout した commit とその木を outputs の `planned-sha`・`planned-tree` に書く。資格情報を持たない報告の job（`report`）が、needs の outputs から root ごとの記録（`scripts/lib/driftrecord`）を組み、artifact `drift-records-<attempt>` に上げる。drift の job は資格情報を取った後に action を呼べない（`make oidc-job-lint`）ため、記録を上げるのは報告の job である。記録を組むのは plan の段が終わった job だけで、ほかの job（plan の段かその前で落ちた・昇格の前）の記録は無く、記録が1つも無くても drift の報告は止めない。clean の記録は、job が成功したときだけ書く
- **apply と重なった回は判定しない。** plan の前と後に state の lock file の有無を見て、在れば未確定とする。apply の
  途中の実態を drift と取り違えて issue を開かないためである。未確定は失敗として通知し、issue は動かさない
- **結果は3値で、肯定側から読む。** drift の job は GITHUB_OUTPUT の `result` に `clean`・`drift`・`inconclusive` を書き、
  `drift` と `inconclusive` では job を赤にする。報告の job `report` は `result == 'clean'` で成功した job だけを
  clean と読み、`drift` で落ちた job を drift と読む。それ以外（空の result、skip、取り消し、検出の job や木の job の失敗）は
  すべて失敗である。drift を赤にするのは、outputs が届かなかった回を、緑のまま黙って消さずに失敗の通知へ倒すためである
- **issue に出すのは root ごとの件数と run の URL だけである。** issue「Terraform Drift Report」は drift がある間は開き、
  無くなったら閉じる。本文には、drift の集合の SHA-256 の印も置き、次の回が集合の変化を見分ける。前回の報告として読むのは、
  題名が同じで、`GITHUB_TOKEN` で作られ（作者が `app/github-actions`）、本文が upsert-report-issue の印で始まる開いた issue だけで
  ある（`gh issue list --author` と `ci-drift-report` の両方で確かめる）。誰でも開ける issue の本文の印で通知を止めさせない。
  開いた issue の一覧が `--limit` の件数に達した回は、前回の報告を見落としうるので報告の job が落ちる。変わる resource の
  address（plan の job と同じく `lib/publicdiag` が、role の名前・リージョン・整数の index のほかの key を伏せる）と
  変わった最上位の属性の名前は、drift の job の job summary にだけ書く。属性の値はどこにも書かない。plan が失敗した回の
  job summary には、plan の job と同じく許可の文法の欄だけの診断を書く。plan の全文は plan の job と同じく plan の出力の
  Bucket の `branch/admin/` の下に置き、ログには key・SHA-256・版 ID と診断の行だけを出す
- **通知は critical の deploy の系統へ、drift の集合が変わったときだけ送る。** 新しく出たとき・変わったとき・解消したときに
  `notify-drift` が検出のモードで送り、同じ集合が続く間は送らない。失敗・取り消し・未確定は毎回 `notify-failure` が送る。
  報告の job が走らなかった run（取り消し）も失敗として送る
- **印は通知が届いた後に書く。** `report` は issue を、印を前回のまま保った本文で書く（新しく開く issue は印を持たない。
  解消した回は issue を閉じない）。`notify-drift` が成功した後にだけ、`mark-report` が印を今回の集合の値にする（解消した
  回は閉じる）。通知が届かなかった回は印が前回のまま残り、次の回も同じ集合を通知する
- **apply の concurrency の group に入らない。** workflow 全体の group は `terraform-drift`（`cancel-in-progress: false`）で、
  apply・lock の解除・lock を残す workflow の group と違う。同じ group では、待っている drift の run と apply の run が互いを
  取り消しうる
- **AWS のアカウント ID は environment `admin-plan` の secret `AWS_ACCOUNT_ID` を読む。** plan の job と同じ secret である。
  資格情報を取る前の `refuse-off-default` が、起動が schedule か手動であることと、ref がデフォルトブランチであることを
  確かめ、違えば失敗する。`*-plan` の environment は承認者と待機時間を持たない（`make repo-settings-check` が実態を突き合わせる）。
  持たせると定期の job が承認待ちで止まる
- 許す AWS の宛先は、その root の plan の job と同じクラスである。`ci-drift-*` は terraform を呼ぶ入口なので、egress の
  `root` に名指され、型の宛先を求められる（「ランナーの封じ込め」節）
- root を足す変更は、その root の drift の job（`make ci-drift-<env>-<root>`）と、その系統の通知の宣言を同じ変更に含める。
  `make oidc-job-lint` の root の網羅が、root ごとに drift の job がちょうど1つあることを求める
- job の形（起動条件と1日1回の schedule、environment と role、拒否の step、拒否の確認、待つ job、checkout する
  commit、`if:`、concurrency の group、報告と2つの通知と印を書く job の存在と `if:`）は `make oidc-job-lint` が、判定と、値を出さないことは `scripts/aws/tf-local` の
  段のテストが偽物の terraform と aws で見る

保証しないこと:

- **drift の定期実行が走ること。** GitHub の schedule は高負荷で遅れ、落とされることがあり、public のリポジトリでは
  60 日の無活動で無効になる（GitHub の文書の「Events that trigger workflows」）。欠けた回は次の回が拾う。無効になったときは
  push で起動する見張りも同時に止まるので、GitHub の中に見張りを置いても失敗の形が移るだけである。気づき方は、issue の
  更新と run の一覧である
- **Terraform の外で作られ、宣言にも state にも無い resource を検出すること**（import 漏れを含む）。plan はそれを扱わない
  （ADR-0601 の保証しないこと）
- **plan の間だけ走って終わった apply と重なったこと。** lock file は plan の前と後にしか見ないので、その間に始まって
  終わった apply は見えない。その回の drift は、次の回が apply の後の実態で確かめ直す
- **schedule の run の OIDC token の `sub` が environment の形になること。** GitHub の文書は environment を参照する job の
  `sub` を environment の形とし、例は `workflow_dispatch` である。schedule は名指されていない
- **リポジトリが private のとき、`drift-target-admin` がデプロイブランチを取れること。** checkout は資格情報を残さず
  （`persist-credentials: false`）、この job の git は認証を持たない
- **書く issue が前回の報告であること。** upsert-report-issue は開いた issue を題名だけで選ぶ（ほかの報告の workflow と同じ
  既存の流儀）。同じ題名の issue を別の主体が先に開けば、報告と印はその issue に書かれうる。前回の報告として読む側は、上の
  作者と印で絞る
- **`mark-report` が落ちた回に、そのことが通知されること。** 印が前回のまま残るので、次の回が同じ集合をもう一度通知する

### apply の失敗の revert

`terraform-apply.yaml` の apply の job が commit の宣言を AWS に対して評価した後に失敗すると、`revert-plan` が、
最後に成功した apply の commit へ宣言を戻す revert のブランチを用意するかを決め、`revert-push` がそれを push する。
Pull Request は人が通知の URL から開き、通常の経路（リリース線への検査・review・merge と、`admin` への昇格と
apply）で戻す。CI は Pull Request を
作らず、merge もしない。前の commit を apply し直すことはしない。決定は ADR-0601 決定17-19 が持ち、ここは
その運用の細則を持つ。

- **identity root の apply の job は、やり直しを終えた後の結果を outputs に書く。** 初回の apply が、自分の role に効く権限の
  変更（inline policy・managed policy の付与・付けている policy の版）で許した要求だけを IAM の反映の遅れで拒まれうる形のとき、同じ job の中で `ci-retry-arm` からのやり直しの段が1回だけやり直す
  （ADR-0601 決定17。条件は `scripts/README.md` の `tf-local/`）。`failure` と apply の step の結果は、その最終の結果で、
  回復すれば revert も workload の apply の待ちも成功として読み、回復しなければ `failure` は `apply`（2回目の apply の打ち切りなら `timeout`）で次の段へ渡る
- **戻すのは、commit の中身が原因でありうる失敗だけである。** apply の入口（`.makefiles/terraform/operation/ci.mk` の `CI_APPLY` が起動する
  `scripts/aws/tf-local` の段）が失敗した段を apply の job の outputs の `failure` に書き、`scripts/aws/apply-revert` が読む。plan・Policy・apply・
  apply の打ち切りは戻す。init までの準備、plan と apply の lock の取得、apply が終わった後（全文の置き場への
  書き込みを含む）の失敗と、`refuse-stale` の拒否・資格情報の失敗・検出・順序の検査・層の検査の失敗（どれも apply の step に
  届かない）は戻さない。先に失敗した段は、その後に全文を置けなくても書き換えない。
  apply の step の結果か失敗の段を受け取れなければ、対象外と読まずに `revert-plan` が失敗する
- **戻す範囲は、最後に成功した apply の commit から失敗した commit までの first-parent の merge のすべてである。**
  待っている run は後から来た run に置き換わるので、1回の apply が複数の merge を含みうる。最後に成功した commit は、
  同じデプロイブランチ（`admin`）への push で起動した run のうち、apply の job が成功した最も新しい run の commit で、Actions の
  run と job の記録から読む（environment の deployment は `deployments: write` を持つ主体が API で作れるので読まない）。
  直近の 100 件に無い、祖先でない、first-parent の鎖が届かない、merge でない commit を挟む、木が同じ、一時の
  worktree で範囲を revert すると衝突するか木が一致しない —— いずれも用意せず、理由を通知する。
  木が同じなら失敗の原因は commit の中身に無く、revert を merge した後の apply が失敗しても次の revert は作られない
- **revert は `admin` の上では作らず、失敗した merge が運んだリリース線の commit の上で作り、デフォルトブランチへ
  向ける**（ADR-0601 決定17）。`admin` の先頭 `H` は昇格の merge で、その第2親 `H^2` が運んだリリース線の
  commit である。`revert-plan` は、デフォルトブランチが `admin` の `from` の線であること、`H^2` が
  `origin/<デフォルトブランチ>` の祖先であること、`H^2` の木が `H` の木と一致することを確かめる
  （`deploy-source-check-admin` と同じ判定）。そのうえで範囲の merge を `H^2` の上で新しい順に `-m 1` で revert し、
  木が最後に成功した commit の木と一致することを見る。どれかが成り立たなければ用意せず、理由を通知する ——
  hotfix の間に失敗した apply もこれに当たり、hotfix を閉じた後に人が用意する。通知の URL が開く Pull Request の
  宛先はデフォルトブランチで、merge した revert は昇格で `admin` へ運ぶ。リリース線の先頭が `H^2` より進んで
  いれば revert の Pull Request が衝突しうるので、人が Pull Request の上で解く
- **`admin` の最初の apply が失敗したときは、revert を用意しない。** 成功した apply の run が無いので、
  `revert-plan` は理由を通知する。人は、リリース線で直して昇格するか、リリース線の先頭の上で
  `git revert -m 1 <失敗した admin の merge>` を行う Pull Request を開き、merge してから昇格する
- **identity root の apply が、同じ apply で足した権限の反映の遅れで落ちたときは、revert を使わずに再実行する。**
  role や Bucket を足す変更は、apply-identity の inline policy を書いてから作るが、その書き込みが IAM の評価へ
  反映される前に作成が評価されると `AccessDenied` で落ちる（usecases/deployment-identity/README.md の検証方法）。
  失敗の段は `apply` なので revert のブランチが用意されて通知が来るが、その Pull Request は開かない。run の画面の
  「Re-run failed jobs」で再実行し（`admin` の先頭が同じ commit なら `refuse-stale` を通る）、緑になったら
  用意された `revert/apply-<run>` のブランチを消す。再実行も同じ `AccessDenied` で落ちるなら反映の遅れではないので、
  止まって通知の revert を使うかを判断する
- **判定は `revert-plan` が持ち、書き込みの token を持つのは `revert-push` だけである。** `revert-plan` は
  `contents: read` と `actions: read` で、範囲を一時の worktree で実際に revert して木の一致を確かめ、同じ名前の
  ブランチの有無も見る。`revert-push` は `contents: write` だけを持ち、道具を導入せず、決まった commit を `revert-plan` が確かめたのと
  同じ順で1回の `git revert` に渡し、`--force` を付けずに push する。token は gh の credential helper が
  `GH_TOKEN` から push の1回にだけ渡す。job の形は `make contents-write-lint` が、revert の範囲・順序・`-m 1` は
  `scripts/aws/apply-revert` のテストが `revert-plan` の側で見る。push の入口（`apply-revert.mk`）は git と gh を
  決まった順に呼ぶだけで、テストを持たない（ADR-0702 決定25）
- **ブランチの名前は `branches.json` の `revert` の接頭辞と run の番号から決める**（`revert/apply-<run>`）。
  同じ run の再実行は同じ名前になり、同じ木のブランチが在れば push せずに通知だけを出す。宣言は `repo-settings` と
  `apply-revert` が同じ読み手（`scripts/lib/branchdecl`）で読み、接頭辞が無いか `lines` と重なれば、どちらも落ちる
- **`.github/workflows/` を戻す範囲は CI が push できない。** `GITHUB_TOKEN` は workflows の権限を持てない。
  通知が載せる `make apply-revert REVERT_HEAD=… REVERT_COMMITS='…' REVERT_BRANCH=…` を手元で
  そのまま実行すると、手元の資格情報で同じ revert を push する
- **後続の apply は止めない。** revert が merge される前に別の昇格が入っても、その apply は走る。apply は `admin` の
  先頭の木全体を当てるので、成功すれば Git と実環境は一致し、用意した revert は要らなくなる。失敗すれば次の
  revert が最後に成功した commit から計算し直され、前の revert を含む。止めたいときは、`admin` 宛の Pull Request を
  merge しない
- **通知は失敗の通知と別に届く。** `notify-revert` が critical の deploy の系統へ、Pull Request を開く URL か、
  手元のコマンドか、用意しなかった理由を、検出のモードで送る。失敗の通知（`notify-failure`）は revert の job を
  待たない。revert の対象でない失敗では送らない
- **root を足したら、その apply の job を revert の判定へ足す。** `revert-plan` の `needs`・`if:` の
  `needs.<job>.result == 'failure'`・step の `APPLY_REVERT_RESULTS`（job ごとの result・apply の step の結果・失敗の段）に
  足し、`notify-failure` の `needs` と、その job の成功を通知する job を足す。`APPLY_REVERT_WORKFLOW` は
  その workflow 自身のファイル名である。過不足は `make oidc-job-lint` が workflow ごとに落とす。最後に成功した
  commit は、名指したすべての apply の job が成功した run の commit になる。skipped の job（identity root の
  apply が失敗して待っていた workload root の job など）は戻す対象なしに数え、ほかの job の失敗で判定する。
  revert は commit 単位なので、片方の root だけが失敗しても、成功した側の変更も戻す
- 古い revert のブランチは自動では消えない。後の apply が成功したら、人が消す

保証しないこと:

- **revert の apply が成功すること。** revert が stateful な resource の削除を含めば `plan.stateful_protection` で
  落ちうる。Bucket Policy が CI の role を拒んだ場合（`docs/setup/bootstrap.md` の診断の節）も同じ理由で落ちる
- **`GITHUB_TOKEN` が `.github/workflows/` を変える push を拒むこと。** 権限の一覧に workflows が無いことまでは
  文書で確かめたが、拒否そのものは公式の文書に無い。拒まれなければ、`revert-push` が push するだけである
- **人が URL から開いた Pull Request で、必須検査が承認待ちにならずに走ること。** `GITHUB_TOKEN` が起こした
  イベントの run は承認を要するが、Pull Request を開くのは人である。この経路を通した実例はまだ無い
- **失敗した job の outputs が後続の job へ渡ること。** 渡らなければ apply の step の結果が空になり、`revert-plan`
  が失敗して通知へ出る。黙って働かなくはならない
- **apply の job を足した後の最初の run が失敗したときに、revert のブランチを用意すること。** 最後に成功した commit は、
  名指したすべての apply の job が成功した run から探すので、足した job が一度も成功していなければ戻す先が無く、
  用意しなかった理由を通知する。その run の失敗は、通知の後に人が直す
- **`contents: write` の token がタグと保護されていないブランチへ書けないこと。** 書けるのは `revert-push` の間だけで、
  走るのは `admin` に merge された木の `make ci-revert-push` だけである

## ops-migrate の job

`ops-migrate-<env>.yaml` は、Terraform の宣言の外の AWS の書き込み（[ADR-0606](../../docs/adr/0606-out-of-band-aws-operations.md)）を、
所有者が `workflow_dispatch` で mode を選んで1回ずつ起動する。workflow は、dev・admin・security・log-archive・stg・prd の6つの env に1つずつ在る。手順は
[`docs/setup/ops-migrate.md`](../../docs/setup/ops-migrate.md) が持つ。

| mode | job | environment | permissions | すること |
| --- | --- | --- | --- | --- |
| （すべて） | `ops-infra-code-gate` | 無し | `contents: read` | `make infra-code-gate`。資格情報を取る job はこの成功を待つ |
| `plan` | `plan` | `<env>-ops-plan` | `contents: read`・`id-token: write` | `make ci-opsplan-<env>`。移行のファイルを照らし、前提を読み取りで観測し、manifest を記録の Bucket に置く |
| `approve` | `approve` | `<env>-ops-approve`（承認者あり） | `contents: read` | 資格情報を持たない。承認を受け、入力の形を確かめて成功する。manifest が `approve` の行を持つときだけ使う。デプロイブランチの merge を承認とする env の workflow は持たない |
| `apply` | `apply` | `<env>-ops-apply`（承認者を持つ env では承認者あり） | `contents: read`・`id-token: write`・`actions: read` | `make ci-opsapply-<env>`。承認した manifest の行を送り、意図と結果を記録する |
| `verify` | `verify` | `<env>-ops-verify` | `contents: read`・`id-token: write` | `make ci-opsverify-<env>`。記録を CloudTrail の管理 event と照らす |

mode ごとに別の run にするのは、apply が**自分の run** の題と承認を、approve の行の再確認を**別の run** の題と承認として
照らすからである（ADR-0606 決定12）。デプロイブランチの merge を承認とする env（いまは dev）は、デプロイブランチへの merge を承認とし、approve の mode と
environment の承認を持たない。その env の apply は、自分の run の題と、OIDC の token の `environment`・`ref`・`sha`・
`actor` を照らして記録する。前の run の出力（plan の `manifest_key`・`manifest_digest`・`manifest_version_id`・
`execution_id`、承認者を持つ env では `approve_line_digests` と approve の run の ID）は、所有者が次の起動の入力に渡す。artifact と job の出力は使わない。

形は次のとおりである。

- **run の題（`run-name`）は1行の式で組む。** apply は `ops-apply <env> <実行 ID> <digest> <版 ID>`、approve は
  `ops-approve <env> <実行 ID> <digest> <版 ID> <行の digest>...`、そのほかは `ops-<mode> <env>` である。ops-migrate の
  apply は、自分の run が実行中で、題がこの manifest の apply の形にちょうど当たることと、承認者を持つ env では、
  `<env>-ops-apply` の承認を受けたことと、approve の行があれば、再確認の run が別の run で、success で終わり、題が行の digest の集合にちょうど当たり、
  `<env>-ops-approve` の承認を受けたことを確かめる。題と承認の読み取りに、apply の job だけが `actions: read` の
  `GITHUB_TOKEN` を持つ
- **入力は step の `env:` で渡し、`run:` に展開しない。** 入口の step の `env:` に置けるのは入口が読む名前
  （`CI_ACCOUNT_ID`・`CI_OPS_*`、apply の `GITHUB_TOKEN`）だけである。plan の実行 ID は
  `gh-${{ github.run_id }}-${{ github.run_attempt }}` で、plan の re-run は別の manifest を作る
- **値は environment の secret から渡す。** `AWS_ACCOUNT_ID` と `OPS_LEDGER_BUCKET` は plan・apply・照合の environment に、
  `OPS_LEDGER_KEY_ARN` は照合の environment にだけ置く。Bucket の名前と鍵の ARN はアカウント ID を含むので、宣言に置かない
- **concurrency を置かない。** 同じ group に新しい run が並ぶと、既存の pending の run は取り消されて置き換わる。承認を
  待つ apply の run が pending に当たるかを GitHub の文書は述べておらず、後の起動に黙って取り消されうる。試行の排他は
  ops-migrate の記録（`attempt-<k>` の `If-None-Match`）が持つ
- **起動できるブランチは environment が限る。** ops の environment の `deploy_from` は、その env のデプロイブランチ（`deploy-branch`）で、
  `can_admins_bypass` は false である。role の信頼条件は environment の名前で job を限る（ADR-0602 決定14）ので、
  merge されていない workflow の job は role を引き受けられず、再確認の承認も受けられない
- **承認者は所有者1人である。** 承認者を持つ env の `<env>-ops-apply` と `<env>-ops-approve` の承認者は、`environments.json` の記号
  `repository-owner` を `make setup-environments-apply` が所有者の ID に解いて置き、`make repo-settings-drift` が照らす
  （ADR-0603 決定49）。`prevent_self_review` は false で、所有者は自分の起動を承認する

再実行の扱い:

- **plan の re-run は新しい manifest を作る。** 実行 ID が attempt を含むので、前の manifest は使われずに残る
- **apply の re-run は ops-migrate が拒む。** STS に渡した OIDC の token の `run_attempt` が 1 でなければ、承認の記録と
  記録の Bucket に触れる前に止まる。再開は、同じ入力の新しい dispatch で行う。再開の前の履歴の検査と再開の型は
  ADR-0606 決定14 が持つ
- **照合待ちは、同じ入力の起動し直しで待つ。** verify は apply の終わりから15分以上たってから起動する。CloudTrail の
  配信が追いつく前の verify は照合待ちで落ちる。そのときは、同じ入力で verify を起動し直す

検査:

- job の形は `make oidc-job-lint` が見る（[`scripts/README.md`](../../scripts/README.md) の `oidc-job-lint/` の行）。
  ops の job は `ci-aws-credentials` と `ci-assume-denied` を使わず、入口をちょうど1回走らせ、environment が入口の
  `<env>-<role>` と一致し、起動は `workflow_dispatch` だけで、`actions: read` は apply の job だけが持ち、`run:` は
  入口だけである。`<env>-ops-approve` の job は id-token と CI の入口を持たず、1つの workflow は1つの env の入口と
  再確認だけを持つ。approve の job は、承認者を持つ env の workflow ではちょうど1つ、デプロイブランチの merge を承認とする env の workflow では0件である。
  資格情報を取らない job の environment も、宣言に在ることを見る
- 許す宛先は、plan と apply が `aws-ops` クラス、verify が `aws-ops-trail` クラス、approve が base だけである
  （「ランナーの封じ込め」節）

保証しないこと:

- **終了コードで、結果不明と照合待ちを分けること。** make を通すと、ops-migrate の終了コード 3（結果不明）と
  4（照合待ち）はどちらも失敗の 2 になる。どちらかはログの最後の行で読む
- **`actions: read` の `GITHUB_TOKEN` で、run の承認の一覧を読めること。** 文書は「read access を持つ者が使える」と
  述べるが、`GITHUB_TOKEN` の権限との対応を述べていない。承認者を持つ env の最初の apply で確かめる

## 結果コメント

Pull Request のコメントは、**検査が報告すべきことを持っているときにだけ作られる。** 通った検査が
1つずつコメントを残すと、誰も訊いていないことが並び、言うことのある1件が埋まる。

判定は `upsert-pr-comment` の `status` が運ぶ。コメントの作成を抑えるのは文字列 `success` だけで、
それ以外の値 —— 打ち切られた job が残す空文字を含めて —— はコメントを作る。
検査では、検査を走らせた job ではなく job `comment` が投稿する（「検査の workflow」）。
Dependency Review は例外で、通ってもコメントする。変わった package の一覧と評点を載せるためである。 <!-- github-code-security:line -->

**沈黙は修正の報告にならない。** `success` が抑えるのは*作成*であって更新ではない。前の push で
落ちた検査は、自分の赤いコメントを緑の結果でその場に上書きする。読み手は、失敗が報告された場所で
それが解決したことを知る —— 不在に気づくことによってではなく。

**判定は肯定側から導く。** 手前のステップが `status` を出すならそれを渡し、綺麗な状態が件数や
フラグで表されるなら、その値そのものを検査する（`steps.<id>.outputs.count == '0' && 'success' || 'findings'`）。
所見の側を検査してはならない。差が出るのは**生成側のステップが走らなかったとき**である ——
出力は空になり、それは綺麗な値ではない（`comment` へ渡す job の出力でも同じ）ので、検査は黙らずに報告する。逆に書くと、途中で終わった
run がすべて合格に見える。

## ジョブの打ち切り

job は判定に到達しないまま止まりうる —— timeout、cancel、ランナーの障害。そのとき Pull Request に
何が見えるかは、走っていた道具の性質ではなく、job とコメントステップの宣言の仕方から決まる。
**そしてここでの既定はすべて間違った側である。** `make actions-cutoff-lint` が下の規則を課す。

**`upsert-pr-comment` を呼ぶステップは、cancel の後でも到達可能でなければならない。**
Actions は、状態検査関数を含まない `if:` へ暗黙の `success() &&` を前置する。打ち切られた job は
コメントステップを skip し、Pull Request には何の痕跡も残らない —— 一方 `Fail if …` は通常
`always()` を持つので check は赤くなる。**理由の読めない赤は、どちらの半分よりも悪い。**
条件には `always()` か `cancelled()` が要る。`failure()` は資格を持たない —— cancel された job で
false になる。コメントする job が `needs` でほかの job を待つなら、その job の `if:` も同じである。
無ければ、待つ job の失敗がコメントごと skip させる。

**body ファイルの不在は、ステップの失敗ではなく打ち切りとして報告する。** 早くに打ち切られた job は
ファイルを書くステップまで到達しないので、不在はまさにコメントが生き延びるべき場合の通常の形である。
`upsert-pr-comment` は打ち切りの通知を出し、呼び出し側の見出しを差し替える —— job が走らなかったと
述べる本文を、呼び出し側が設定したどの題も説明できない。

**不在は検査の半分でしかないので、呼び出し側は打ち切り用の見出しも渡す。** 多くの検査ステップは
出力を `tee` で body ファイルへ流し、`title` を終了コードから後で設定する。検査の途中で打ち切られた
job は**書きかけのファイル**を残し、action はそれを完成したものと区別できない。呼び出し側が
`${{ steps.<id>.outputs.title || '## ⚠️ <check>: CUT OFF (no result produced)' }}` でもう半分を運ぶ
（別の job がコメントするなら `needs.<job>.outputs.<名前>`）。
GitHub の式の罠に注意 —— `cond && '' || X` は常に `X` になる。空文字が falsy なので、見出しは
truthy 側へ置く。

**すべての job が `timeout-minutes` を持つ。** 無ければ GitHub の既定 360 分まで走り、1つのハングが
ランナーを6時間押さえる。値は実測の最大 × 3 を 5 分単位へ切り上げ、下限 10 分。完了した run が
まだ無い job は 15 分。

| job | 分 | 式から外れる理由 |
| --- | --- | --- |
| `go-test.yaml:go-test` | 20 | 実測 約5分 |
| `terraform-gates.yaml:tf-validate-test` | 45 | 実測 約15分。15 分で打ち切られた run があり、その所要は実測に含まない |
| `terraform-gates.yaml:tf-policy-rego`、`terraform-gates.yaml:tf-policy-plan` | 45 | Rego のテストと plan を1つの job で走らせていたときの実測 約14分 |
| `terraform-gates.yaml:tf-policy` | 15 | 完了した run がまだ無い（shard の報告を集めるだけの job） |
| `terraform-gates.yaml:tf-lint` | 15 | 実測 約4分 |
| `terraform-gates.yaml:tf-fmt-check`、`infra-code-gate.yaml:infra-code-gate` | 10 | 実測 3分未満 |
| `notify.yaml:notify`、`tool-outdated-report.yaml:report`、`partitions-drift-report.yaml:report`、`closed-loop-weekly.yaml:weekly` | 15 | 実測できる完了 run が無い |
| `go-test.yaml:test-mapping` | 15 | 同上（新設） |
| `repo-lint.yaml:repo-lint` | 30 | 完了 run がまだ無い。木の全体か宣言を読む軽い検査（部分は `.github/settings/checks.json` の repo-lint の parts）を1つの job で順に走らせる。束ねる前の各 job の直近の所要（1〜2分）の和に、準備を1回に減らした分を見込んで置く |
| `go-lint.yaml:go-lint`、`go-lint.yaml:go-fmt-check` | 15 | 同上（新設） |
| `deploy-gate-<env>.yaml:detect-infra-code`、`plan-gate.yaml:detect-infra-code`、`terraform-apply.yaml:apply-infra-code-gate`、`terraform-apply.yaml:apply-resource-order-check`、`terraform-apply.yaml:apply-layer-check`、`terraform-apply.yaml:apply-root-check` | 15 | 同上（新設） |
| `removal-gate.yaml:select`、`plan-gate.yaml:select`、`repo-lint.yaml:select` | 10 | 実測できる完了 run が無い（新設）。変更の判定（`make ci-changes`）だけを走らせる |
| 各検査の job `comment` | 10 | 実測の最大は94秒。本文を取って投稿するだけである |
| `pr-gate.yaml:ci-gate` | 70 | `make ci-gate-poll` の問い合わせの上限の60分より長くし、job が切られる前に gate が自身の判定に届くようにする |
| `terraform-unlock.yaml` の3 job | 15 | 同上（新設）。apply の job と違い terraform を呼ばない |
| `terraform-apply.yaml:revert-plan`、`terraform-apply.yaml:revert-push` | 15 | 同上（新設）。terraform を呼ばない |
| `deploy-gate-admin.yaml` の plan の本体の2 job、`terraform-apply.yaml` の apply の2 job、`terraform-drift.yaml` の drift の2 job | 30 | AWS の API を呼ぶ。role の session（3600 秒）より短く置く |
| `terraform-plan.yaml:plan-admin` | 45 | 2つの root を1つの role の session で続けて plan する。session（3600 秒）より短く置く |
| `terraform-{plan,apply,unlock,lock-hold}-<env>.yaml`・`deploy-gate-<env>.yaml`・`terraform-drift.yaml` のメンバーアカウントの env の job | admin の同じ役割の job と同じ | 同上 |
| `deploy-gate-<env>.yaml` の判定の job（`plan-<env>-identity`・`plan-<env>-workload`） | 15 | 実測できる完了 run が無い（新設）。判定だけを走らせる |
| `terraform-drift.yaml:drift-target-admin`、`terraform-drift.yaml:drift-infra-code-gate-admin`、`terraform-drift.yaml:report`、`terraform-drift.yaml:mark-report` | 15 | 実測できる完了 run が無い（新設） |
| `sonarcloud.yaml:sonarcloud`、`sonarcloud.yaml:findings` | 15 | 同上（新設） <!-- sonarcloud:line --> |
| `sonarcloud-branch.yaml:scan` | 15 | `sonarcloud.yaml:sonarcloud` の走査と解析の待ちと同じ（新設） <!-- sonarcloud:line --> |
| `sample-remove-check.yaml:sample-remove-check` | 15 | 実測 約2分 <!-- remover:line --> |
| `sample-remove-scan.yaml:partial-removal` | 25 | 完了 run の実測が無い（新設）。取り除きを5回と、一方の区分だけを取り除いた木2つでの宣言と生成物の検査を順に走らせる <!-- remover:line --> |
| `sample-remove-tree.yaml:removed-tf-validate-test`、`sample-remove-tree.yaml:removed-tf-policy` | 45 | 完了 run の実測が無い（新設）。取り除いた後の木で、`terraform-gates.yaml:tf-validate-test` と同じ範囲、`tf-policy-rego` と `tf-policy-plan` を1つの job にした範囲を走らせる。上限はそれぞれの job と同じに置く <!-- remover:line --> |
| `sample-remove-scan.yaml:removed-tf-lint` | 15 | 完了 run の実測が無い（新設）。取り除いた後の木で、`terraform-gates.yaml:tf-lint`（最初の親と比べる moved-detect を除く）と `infra-code-gate.yaml:infra-code-gate` と同じ検査を走らせる <!-- remover:line --> |
| `sample-remove-scan.yaml:removed-iac-scan` | 45 | 完了 run の実測が無い（新設）。取り除いた後の木で、Security の4つの道具（それぞれの job の上限は 15）を1つの job で順に走らせる <!-- remover:line --> |
| `checkov.yaml:checkov`、`kics.yaml:kics`、`semgrep.yaml:semgrep`、`trivy-secret.yaml:trivy-secret` | 15 | 実測できる完了 run が無い（新設） |
| `image-scan.yaml:scan` | 45 | 実測できる完了 run が無い（新設）。go_tools の段は mise で道具を20近く入れてからイメージを組む |
| `image-scan.yaml:upload` | 10 | 実測できる完了 run が無い（新設）。SARIF を上げるだけ |
| `secret-scan.yaml:secret-scan` | 30 | 実測は Pull Request のみ。週次（`secret-scan-schedule.yaml` が呼ぶ）は履歴全体を走査し、完了 run が無い。gitleaks と trufflehog（それぞれ 15）を1つの job で順に走らせる。上限はその和 |
| `scorecard.yaml:scorecard` | 15 | 実測できる完了 run が無い（新設） |
| `trivy-fs.yaml:trivy-fs` | 20 | 脆弱性の走査とライセンスの棚卸し（それぞれ 10）を1つの job で順に走らせる。上限はその和 |
| `codeql.yaml:analyze-go` | 30 | 実測できる完了 run が無い（新設）。`scripts/` を組んでから解析する <!-- github-code-security:line --> |
| `codeql.yaml:analyze-actions` | 15 | 実測できる完了 run が無い（新設） <!-- github-code-security:line --> |
| `codeql.yaml:upload` | 10 | 実測できる完了 run が無い（新設）。SARIF を上げるだけ <!-- github-code-security:line --> |
| `agent-config-scan.yaml:scan` | 10 | 実測できる完了 run が無い（新設）。手元の走査は1分未満 |
| `go-fuzz-schedule.yaml:go-fuzz` | 30 | 実測できる完了 run が無い（新設）。対象ごとに60秒を順に走らせる |
| `deploy-gate-<env>.yaml:deploy-source-check-<env>` | 15 | 同上（新設） |
| `api-budget.yaml:api-budget` | 15 | 同上（新設） |
| `ops-migrate-<env>.yaml:apply`、`ops-migrate-<env>.yaml:verify`（6つの env） | 30 | 実測できる完了 run が無い（新設）。apply は行ごとに読み取り・記録・送信を順に行い、verify は manifest のリージョンの集合の各リージョンを 500ms 以上空けて引く。ops の role の session（3600 秒）より短く置く |

限界に触れ始めた job は実測を追い越している。数字を小突かず、測り直して式を当て直す。
再利用可能 workflow を呼ぶ job は `timeout-minutes` を持てない（キーが無効）ので、検査は除外し、
上限は呼ばれる側の job が持つ。

3つの規則が1つの検査に同居しているのは、これが3つの方針ではないからである —— 上限の無い job が
打ち切りを生み、2つのコメント規則がそれを読めるものにする。どれか1つだけ直しても Pull Request は
何も良くならない。

## 通知の起動条件

通知は受け手ごとに4つの系統に分かれる。deploy の2つは、環境の役割（[ADR-0604](../../docs/adr/0604-state-split-by-apply-role.md) 決定1）で分ける。

| 系統 | 送るもの |
| --- | --- |
| セキュリティ | 走査の定期実行（`govulncheck-schedule.yaml`・`secret-scan-schedule.yaml`・`trivy-fs-schedule.yaml`・`trivy-secret-schedule.yaml`・`zizmor-schedule.yaml`）と `scorecard.yaml` の失敗と検出、`image-scan.yaml` の週次の失敗と取り消し（所見は job の要約と artifact に出す）、`agent-config-scan.yaml` の週次の失敗と取り消し（所見は job の要約と artifact にだけ出す） |
| セキュリティ（CodeQL） | `codeql.yaml` の週次の失敗と取り消し（所見は code scanning にだけ出す） <!-- github-code-security:line --> |
| critical の deploy | 管理アカウント（admin）・security・log-archive と本番（prd）の apply の成功と失敗と、drift の検出の変化と失敗 |
| promotion の deploy | 本番へ上がる途中の段（dev・stg）の apply の成功と失敗。drift は env を問わず critical へ送る |
| 保守 | 上流の報告（`partitions-drift-report.yaml`）と、エージェントの作業の観測の週次の集計（`closed-loop-weekly.yaml`）と、読み手の週次の fuzz（`go-fuzz-schedule.yaml`）の失敗 |

critical は、壊れると他の環境へ響く環境である。本番は利用者へ、管理アカウントは state backend と CI の
role を通じて、security と log-archive は組織全体の検出と監査の証跡を通じて、すべての環境へ響く。env を足すときは、その役割に合う系統へ割り当てる。

系統ごとの secret の名前と、`notify.yaml` を呼ぶ job の系統は
[`.github/notify-channels.toml`](../notify-channels.toml) が宣言する。`make notify-channel-lint`（`make actions-lint`
に含まれる）が、`notify.yaml` を呼ぶすべての job がその系統の secret を渡していることを確かめ、宣言に無い
呼び出しと、呼び出しの無い宣言を落とす。

- **系統は、呼び出し側が `notify.yaml` の `slack-webhook-url` へ渡す secret で選ぶ。** Incoming Webhook は
  URL ごとに宛先のチャンネルが決まるので、`notify.yaml` の secret の入力は1つである。通知の job は
  environment を持たないので、secret はリポジトリの secret である
- **secret が未設定の系統は、notice を出して配信を省く。別の系統へ代わりに送らない** —— `notify.yaml` は
  代わりの宛先を持たず、critical の通知が別の系統の宛先へ届く取り違えは起きない
- **deploy は成功も通知する。走査は成功を通知しない** —— deploy の成功は何がいつ適用されたかの記録であり、
  走査の成功は何も起きなかったことの報告にすぎない。変更の無い apply も成功として通知し、plan の件数の行
  （`No changes.` か `Plan: …`）を載せて変更の有無を見分けられるようにする。件数の行は apply の job の
  outputs で渡り、terraform の出力は含まない

走査の定期実行（週次）は、検査の workflow `<x>.yaml` を `workflow_call` で呼ぶ `<x>-schedule.yaml` が持つ。検査の
workflow は通知を持たず、`<x>-schedule.yaml` が、呼んだ job の結果（呼ばれた workflow が検査ごとの status を出力する
ならそれ、空なら呼んだ job 全体の result）が `failure` または `cancelled` のとき、schedule の起動に限って
`notify.yaml` を呼ぶ。Pull Request の失敗は作者に見えている。**スケジュールの失敗は誰にも見えない** —— それが
通知の存在理由である。`cancelled` を含めるのは、timeout やランナー障害で殺された job が `failure`
ではなくそちらを報告するため。

`<x>-schedule.yaml` の通知の job の名前と `if:` の形は `make notify-channel-lint` が照らす。failure モードは `notify-failure`（検査が複数なら
`notify-failure-<検査>`）、検出モードは `notify-detection` と名付け、`notify-failure-<検査>` は `<検査>-status` で終わる status を、
ほかは残りの status を見る。`if:` は1行の積で書き、項を並べ替えてよいが、足しも消しもしない。

報告のみの走査は所見があっても job が緑のままなので、failure モードは決して発火しない。それらは
検出モードで `notify.yaml` を呼び、実行者・ref・commit と所見そのものを名指しする。どのモードも
webhook の secret が未設定なら配信を省いて run を緑のままにする —— 作られたばかりのリポジトリが、
送れない通知で落とされることはない。

どの起動条件で検出通知を出すかは、正しい受け手が誰かから決まる。脆弱性の走査ではスケジュール実行
だけである。Pull Request では所見は既に、それを持ち込んだ作者宛のコメントに在る。**週次の所見は、
止まっているコードに対して新しく公開された勧告であり、放っておくと誰にも届かない。**

| workflow | 発火条件 | 起動 |
| --- | --- | --- |
| `trivy-fs-schedule.yaml` | 修正版のある CRITICAL / HIGH / MEDIUM | schedule |
| `govulncheck-schedule.yaml` | 運用機構（`scripts/`）の Go のコードの呼び出し経路が届く既知脆弱性 | schedule |

`tool-outdated-report.yaml` は `notify.yaml` を呼ばず、宣言より新しい版が上流に在ることを issue へ書く。
`partitions-drift-report.yaml` は、写しと上流のずれと、上流と比べられなかったことを issue へ書き、比べられなかった回は
job も落とす。issue へ書く前の段（setup・egress・checkout）で落ちた回は issue に現れないので、スケジュールの失敗を
保守の系統へ通知する。

`terraform-drift.yaml` は、drift の集合が前回の issue の印と変わったときに検出のモードで、失敗・取り消し・未確定のときに
failure モードで、critical の deploy の系統へ送る（「drift の job」）。印は検出の通知が届いた後にだけ今回の値にするので、
届かなかった通知は次の回にもう一度送られる。drift は管理アカウントの実態が Git からずれたことで、
apply の失敗と同じ受け手が直す。

`terraform-apply.yaml` は push で起動するが、スケジュールと同じ理由で failure モードを持つ —— merge の後の
失敗は誰にも見えず、merge したのに apply されない状態を黙って作る。検出・順序の検査・層の検査の job が落ちると
apply の job は `skipped` で終わるので、検査と apply のどの job の `failure` / `cancelled` でも通知する。通知が名指す
job は、workload root の apply が失敗か取り消しならそれ、次に identity root の apply が走ったならそれ、どちらも走らなければ
成功しなかった検査の job（検出の job を先に見る）である。
apply の job が `success` で終わったときは、apply の job ごとの `notify-success-<env>-<root>` が成功のモードで通知する。revert の結果は
`notify-revert` が検出のモードで別に送る（「apply の失敗の revert」）。`terraform-unlock.yaml` は
通知を持たない —— 人が起動し、結果を画面で見ている。

秘密の走査（gitleaks / trufflehog / Trivy secret）と `zizmor`（high）は所見で job を落とすので、
<!-- github-code-security:replace-begin -->
failure モードが既に届けている。`scorecard.yaml` は failure モードだけを持つ —— 所見の届け先は
code scanning の alert である。`trivy-license` は誰もまだ問題だと合意していないライセンスを報告するため、
<!-- github-code-security:replace-with -->
<!-- = failure モードが既に届けている。`scorecard.yaml` は failure モードだけを持つ —— 所見の届け先は -->
<!-- = artifact である。`trivy-license` は誰もまだ問題だと合意していないライセンスを報告するため、 -->
<!-- github-code-security:replace-end -->
意図的に繋いでいない。

## Go のクールダウン

Go には `min-release-age` に相当するものが無い。`go get` に「新しすぎる版を拒む」と言わせる手段は
存在しない。これが道具とゲートの関係を反転させる —— pnpm は解決時に拒むので resolver がゲートだが、
ここでは**検査がゲートそのもの**であり、報告だけに留めると窓はどこにも存在しなくなる。

`go-cooldown.yaml` は Pull Request でゲートし、対象は変更が追加・更新した require だけである。
`go.mod` に既に在るものは据え置かれ、窓はこれから先に効く —— 継承した状態にすべてのブランチを
人質に取らせない。落とすのは**直接**の require だけ。間接の版は MVS が選び、直接依存自身の下限より
上に置かれうる。そこを下げることは Pull Request にできないので、落とせば手当のできない赤になる。

窓は **7日**（`scripts/toolchain/go-cooldown/main.go` の `defaultWindowDays`）。Go module は install script を
持たない —— `go mod download` は何も実行しない —— ので、公開直後の版が install 時に機械を取る類は
存在しない。窓が買うのは、悪意あるコードがビルドされ出荷されるまでの時間である。

緊急の迂回は [`go-cooldown-bypass.toml`](../go-cooldown-bypass.toml) が持ち、全エントリが期限を持つ
（[ADR-0702](../../docs/adr/0702-repository-operations-substrate.md) 決定18）。期限は `go.mod` が
変わらなくても訪れる。**だからスケジュール実行が要る** —— Pull Request の gate が落とすバイパスの違反は、
変更が触れた require に掛かるエントリと、変更が足すか書き換えたエントリのものに限る。日付が進んだだけの
期限切れで全 Pull Request を落とさないためである（[ADR-0603](../../docs/adr/0603-branch-protection-and-required-checks.md)
決定11）。それを落とすのはスケジュール実行の audit である。

## AWS CLI の署名

AWS CLI の配布元は照合値を公開しないので、`mise.lock` の AWS CLI の照合値は、lock を作るときに mise が
配布物から計算した値である。Linux の zip には配布元が PGP の署名を出すので、`aws-cli-signature.yaml` は
その照合値が、配布元の鍵（`scripts/toolchain/versions/awscli-team.hex`。指紋は `scripts/toolchain/versions` の宣言）で署名を
照らした配布物の値であることを確かめる（[ADR-0503](../../docs/adr/0503-tool-execution-form.md) 決定2）。

Pull Request で走るのは、照合の入力（`mise.lock`・`mise.toml`、鍵、照合の実装とその依存、起動の定義）に
当たる変更だけである（`checks.json` の `paths`）。走った検査は、base...HEAD で変わったファイルが
`mise.toml` と `mise.lock` だけで、AWS CLI の entry が base と同じときだけ、配布元へ要求せずに通す。
それ以外 —— 鍵や照合の実装が変わった変更を含む —— は Linux の2つとも照らす。base は gate の変更の判定と同じイベントの base の SHA で、履歴はすべて取る。base を読めなければ落ちる。
日付の経過だけで落ちる検査は置かない —— 鍵の期限が過ぎて落ちるのは、照合の入力を変えた変更と、lock を
作り直す `make mise-lock` だけである（[ADR-0603](../../docs/adr/0603-branch-protection-and-required-checks.md)
決定11）。macOS の pkg は、配布元が署名を出さないので照らさない。

## ランナーの封じ込め

このディレクトリのすべての job は、最初の step で `bullfrogsec/bullfrog` を `egress-policy: block`・
`dns-policy: allowed-domains-only`・`enable-sudo: false` で、自分の `allowed-domains` とともに開始する。
最初の step（`id: harden-runner`、`continue-on-error: true`）が落ちたときだけ、2番目の step（回復）が
準備をし、同じ設定の3番目の step（`id: harden-runner-retry`）がやり直す。3番目が落ちれば job は落ちる。
bullfrog は agent の取得とパッケージの導入を再試行せず、配布元の一時的なエラーで必須の job を落とすためである。
回復は次を行う。

- `apt-get update` を上限つきで走らせる。bullfrog は `apt-get update` をせずに `apt-get install` するので、
  索引に無いパッケージは何度やり直しても入らない
- apt の取得元の一覧（`/etc/apt/apt-mirrors.txt`）へ、一覧に無い別のクラウドの公式のミラーを最優先で加える。
  runner の一覧のミラーがそろって .deb を返さない障害（2026-12-01 の AWS 上の runner）に備える。取った .deb は
  apt が索引の hash と照合する
- bullfrog が取る版の agent が取れるかを、間を広げて確かめる。取れた後に再試行へ進む。取ったものは書きも
  実行もしない

回復の step は `continue-on-error: true` と `timeout-minutes: 2` を持ち、失敗しても止まっても再試行へ進む。
job を落とすかは再試行が決める。本文の字面と理由は `scripts/lib/harden` が持つ。
再試行が成功するのは、agent が準備の印（`/var/run/bullfrog/agent-ready`）を書いたときだけである。本体が
agent を起動した後で落ちた場合、回復は sudo が無いことを見て何もせずに終わり、再試行は sudo を外された後の導入で落ちうる —— 安全側に落ちるが、
遅れて起動した agent の印で成功する経路は失う。どちらでも、通信制限の無いまま job が進むことはない
（v0.11.1 の `action/src/main.ts` で確かめた。版を上げる Pull Request は確かめ直す。ADR-0702 決定23）。

**status の関数（`always()`・`failure()`・`cancelled()`）を持つ step は、bullfrog の成功を条件の先頭に持つ。**
status の関数は暗黙の `success()` を外すので、本体と再試行が2つとも落ちた job でも走り、そのとき通信制限は
無い。`if:` は `(steps.harden-runner.outcome == 'success' || steps.harden-runner-retry.outcome == 'success') && always()` のように、この条件と `&&` で始め、その後ろで `||` を使うなら括弧で囲む
（`&&` より弱く結ぶので、先頭の条件を迂回する）。`make egress-check` がこの形を求め、`make egress-apply` は
書き換えない（式は人が書く）。status の関数は step の `if:` の式の中にだけ書く —— `- if:` の書き出し、引用符で囲んだキー、
フロースタイル、`run:` の中に現れると、読めない形として落ちる。YAML のアンカーとエイリアスも同じ理由で使わない。job の `if:` は別の job を決めるもので、その job の bullfrog が守るので対象外である。
外向きの接続と名前解決を一覧に照らし、それ以外を拒む —— 侵害された action や道具のダウンロードが、
その job に用の無い宛先へ持ち出せない。sudo を外すのは、sudo が残る job では step の中から通信制限
そのものを外せるからである。決定と受け入れた限界は [ADR-0702](../../docs/adr/0702-repository-operations-substrate.md)
決定20-23 が持つ。

このステップは**すべての job にインラインで置かれる。これは好みではなく制約である。**
ローカルの composite action（`uses: ./.github/actions/*`）はリポジトリを checkout して初めて解決され、
bullfrog は checkout の**前**に走らなければならない —— checkout 自体が外向きの呼び出しであり、
それを守ることが目的だからである。括り出すと、塞ぐために置いた窓が開く。

**固定されていないのは一覧の出所の方である。** [`.github/egress.toml`](../egress.toml) が SSOT で、
`make egress-apply` が各 job の先頭の3つの step を本体の `uses:` を写して丸ごと書き、`make egress-check` がずれで
落ちる。bullfrog の step が `name` / `id` / `continue-on-error` / `if` / `uses` / `with` 以外のキーを持つこと、3つの step が
job の先頭に並んでいないこと、本体と再試行の間が生成した回復の step と一字一句同じでないこと（`make egress-apply` は、生成した `name:` を持つ旧い字面の回復を書き直す）、steps を持つ job に bullfrog が無いこと、steps を読み取れない job（`steps:` は4桁、step は
6桁のハイフンで始める）も、同じ検査が拒む。拒む条件の一覧は
[`scripts/README.md`](../../scripts/README.md) の `egress/` の行が持つ。

**job は宛先ではなく能力のクラスを宣言する。** job が何に到達するかは、その job が*何をするか*から
決まり、job 自身の素性からは決まらない —— 実行は `make` から docker、コンテナ内の `mise` へ降りるので、
必要な宛先は YAML から見えない。

| クラス | 宛先 | 当たるもの |
| --- | --- | --- |
| `base` | GitHub API / web / codeload、`objects` / `raw` / `release-assets.githubusercontent.com`、`*.actions.githubusercontent.com`、結果と cache の置き場のうち bullfrog の agent が既定で許さない番号の `productionresultssa<N>.blob.core.windows.net`（足し方は宣言のコメント）。IP は `127.0.0.100`（理由と外す条件は宣言のコメント。IP はドメインの判定を経ずに通すので、宣言の検査が `127.0.0.0/8` の外を拒む） | **すべての job に暗黙に適用される。** `classes` に書かない |
| `mise` | mise 自身の配布元と、`mise.toml` が解決するすべての backend —— aqua / GitHub releases、Go の toolchain と module proxy、node の配布元、npm レジストリ（npm の道具を lockfile から入れる pnpm と、`npm:` の宣言の公開時刻を引く tool-cooldown が使う）、Terraform Registry（provider の公開時刻と一覧を引く tool-cooldown の job が `extra` で足す）、PyPI と python.org（`pypi:` の宣言と Python の公開時刻と一覧を引く tool-cooldown の job が `extra` で足す）、および Sigstore（mise が artifact attestation を検証する） | 道具を導入するすべての job。`setup-go` で Go を入れて `scripts/` の道具を建てる gate・線の検証・出所の検査の job も、このクラスを宣言する |
| `go` | mise が Go の版の一覧を引く先、Go の toolchain の配布元、module proxy（`mise` の部分集合） | Go だけを入れて `scripts/` の道具をビルドし、他の道具を入れない job（Checkov / KICS / Semgrep） |
| `terraform` | Terraform Registry と provider の配布元 | Terraform を実行する job（[ADR-0205](../../docs/adr/0205-module-dependency-policy.md) により外部 module は引かない） |
| `trivy` | 脆弱性 DB と checks バンドルの OCI の配布元 | Trivy を実行する job |
| `docker-hub` | Docker Hub の registry・認証・layer の配布元（R2 と S3 は Docker Hub の Bucket のホストだけ） | 上流のイメージで道具を実行する job（Checkov / KICS / Semgrep）、docker/tools のイメージを組む job（Versions Check。`python_tools` の段が取る uv のイメージと wheel の配布元は `extra` で足す） |
| `deps-dev` | deps.dev（パッケージの供給網の情報） | 依存を評価する job（Scorecard ほか） |
| `aws-state` | STS・S3 の endpoint（region と wildcard の理由は宣言のコメント） | OIDC で role を assume し、state の Bucket に触れる job（lock の解除の job） |
| `aws` | `aws-state` に加えて IAM・KMS・S3 Control の endpoint | Terraform で AWS の API を呼ぶ job |
| `aws-notify` | `aws` に加えて SNS・EventBridge Scheduler・Chatbot の endpoint | 通知の構成物を持つ workload root を Terraform で扱う job |
| `aws-governance` | `aws` に加えて GuardDuty・Inspector・Security Hub・Macie（`default-regions` の集合の各 region）と CloudTrail の endpoint | 委任管理者の指定を持つ identity root を Terraform で扱う job（identity root の plan・apply・lock を残す job） |
| `aws-cost` | `aws` に加えて Budgets・Cost Explorer の endpoint | 費用の監視の構成物を持つ workload root を Terraform で扱う job |
| `aws-audit` | `aws` に加えて CloudWatch Logs・monitoring の endpoint | 証跡の保管庫を持つ workload root を Terraform で扱う job |
| `aws-trail` | `aws` に加えて CloudWatch Logs・monitoring・CloudTrail・EventBridge・SQS の endpoint と、GuardDuty と Macie（`used-regions` の各 region）の endpoint | 組織の trail と、それを受ける Log Group と、GuardDuty の finding の通知の rule と dead-letter queue と、GuardDuty の finding の書き出し先と、Macie の組織の設定と security の session を持つ workload root（security）を Terraform で扱う job |
| `aws-baseline` | `aws` に加えて IAM Access Analyzer・EC2・EMR・SSM（`default-regions` の集合の各 region）と Config・ECR の API（`used-regions` の各 region）と Account の endpoint | アカウントとリージョンの安全側の設定（account-baseline）を持つ workload root を Terraform で扱う job |
| `aws-bootstrap-close` | `aws` に加えて EC2（`default-regions` の集合の各 region）の endpoint | メンバーの identity root の plan の job（立ち上げを閉じる段が集合の各リージョンの既定の VPC を読む。[ADR-0604](../../docs/adr/0604-state-split-by-apply-role.md) 決定6） |
| `aws-ops` | `aws-state` に加えて KMS・SNS の provider の region の endpoint | ops-migrate の plan と apply の job（型付きの操作のサービスを SDK で呼ぶ） |
| `aws-ops-trail` | `aws-state` に加えて CloudTrail（`default-regions` の集合の各 region）の endpoint | ops-migrate の照合（verify）の job |

1つの job に固有のものは、その job の `extra` へ置く —— 走査のデータ源、通知先の `hooks.slack.com`。
2つ目の job の `extra` に現れた宛先は、クラスへ移す。

**クラスは意図的に粗い。** 細かく割れば allowlist は締まるが、分類の判断が増える。**そして間違った
クラスに置かれた job こそ、この仕組みが取り除こうとしている失敗である。** 必要より少し広いクラスも、
その外側はすべて拒む。

宛先はポートを付けないドメイン名で書く。bullfrog は port で絞らないので、ポート付きは宣言の検査が
拒む。`*.example.com` は apex を含まない。宛先を足すには `.github/egress.toml` を編集し（能力から
導かれるならクラスへ、そうでなければ job の `extra` へ）、`make egress-apply` を実行して生成された
`with:` を commit する。インラインの `with:` を手で編集しない —— `make egress-check` が拒む。

**Terraform を実行する job の AWS の宛先は、Terraform の設定から突き合わせる。** 宣言の `root` が
CI の実行する root とそれを実行する job を、`type` が resource / data source の型の呼ぶ宛先を持つ。
`make egress-check` は root から相対パスの module を辿って型を集め、どの `type` にも当たらない型と、
`type` の宛先を持たない job と、`type` の宛先を許すのにどの root にも名指されていない job で落ちる。
job が実際に実行する root は、job が呼ぶ CI の入口 `make ci-<種別>-*`（種別は `scripts/lib/cientry` の登録簿の種別）を
`.makefiles/terraform/operation/ci.mk` の呼び出しの引数から読み（配置は ADR-0604 決定5）、`root` の名指しと食い違えば落ちる。
`type` の宛先を求めるのは、その root で Terraform を実行する種別（登録簿の `Terraform`）の入口を呼ぶ job だけである ——
Terraform を実行しない種別の入口だけを呼ぶ job には求めない。区別は呼ぶ入口から導くので、lock の解除の job が
Terraform を実行する種別の入口も呼べば、その job は型の宛先を求められる。root を名指す job のどれも Terraform を
実行する種別の入口を呼ばなければ落ちる。root に触れない入口（env を対象とする種別。ops-migrate の入口）だけを呼ぶ job は、`type` の宛先を許しても `root` に名指されなくてよい —— Terraform を実行せず、AWS は入口の道具が SDK で呼ぶ。region を含む
`type` の宛先の region の集合が、その `type` に当たる型のブロックを置く region の集合（ブロックの `region`
引数のリテラル。持たないブロックは、辿る aws の provider のただ 1 つの `region`）と一致しなければ落ち、
ブロックの `region` 引数（`action` は `config` の中）が region の形のリテラルでなくても、`action` の `region` を
読めない形（`config` の外の `region`、2 つ以上の `config`、dynamic の `config`）でも落ちる。`region = each.key` だけは、
ブロックの `for_each` を module の呼び出しの文脈で解いた集合の各 region として読み、解けない形・空の集合・region の形でない
要素で落ちる（解ける形は `scripts/README.md` の `egress/` の行）。region の集合の宛先は、宣言の `region_set` の集合と
宛先の `{<set>}` で書く（`[region_set.<name>]` の `regions = ["us-east-1", ...]` と、宛先の `"ec2.{<name>}.amazonaws.com"`。
1つの宛先に `{}` は1つで、どの宛先も使わない集合は落ちる）。`usecases/*/reference` の root も辿り、ブロックの `region` を解けなければ落ちる（宛先は求めない）。
AWS が region を固定した global のサービスの宛先は、`scripts/toolchain/egress` の閉じた一覧が突き合わせから外す。job の外（`jobs:` より前の `env:` など）に入口の名前が在っても落ちる。
新しい AWS のサービスの型を足す変更は、その `type` と、クラスへの宛先の追加を同じ変更に含める。
Terraform を実行する job を足す変更は、その root の `root` の宣言を同じ変更に含める。接頭辞の `type` は、
当たる型がすべて同じ宛先を呼ぶと言える範囲に限る —— 同じサービス名の下で別の endpoint を呼ぶ型
（S3 の directory bucket など）は、型名で別に宣言する。宛先が欠けると、Provider は遮断された呼び出しを再試行し続け、
job は理由を出さずに時間切れになる —— plan が通っても apply で初めて呼ぶ API があるので、plan の
成功はこの欠落を示さない。backend や資格情報の交換のように型を経ない呼び出し、`ci.mk` の入口を経ずに
terraform を実行する job、workflow の行に現れない入口の呼び出し（composite action の中など）は、
この突き合わせの外にある。

resource を外すときは、宛先の許可を2段で外す。削除の apply も、state に残る resource を読み直して消すために、その型の宛先を呼ぶ
（Terraform の削除の動きからの推定で、確かめた run は無い）。

1. module の呼び出しと、どの root も使わなくなった `type`（とその宛先）を外す。引き続き使う `type` でも、どの root も
   呼ばなくなった region の宛先は `type` の宣言から外す。job の class と `extra` は外さない —— `egress-check` が
   同じ変更での削除を求めるのは `type` の宣言とその宛先であって、job の許可ではない。
2. その変更を、その root を apply する各デプロイブランチへ昇格し、各 env のその root で削除の apply が成功したことを
   確かめる。
3. その後の変更で、使われなくなった class と `extra` を job から外す。class を引き続き使う job が在るときは、その
   class の `hosts` から、それを使うどの job も要らなくなった宛先だけを外す。

1 と 3 を同じ変更に入れるか、2 の前に 3 を昇格すると、削除の apply は宛先を塞がれて、理由を出さずに時間切れになると
見込む（確かめた run は無い）。塞がれた宛先は、上と同じく bullfrog の判定の表に現れる。直し方は、外した class か
`extra` を戻して apply し直すことである。

昇格の受付（ADR-0603 決定46〜48）は、判定の時点の宛先のデプロイブランチの先頭の木から、その env の root ごとに要る宛先を展開する。
head の木でその root の Terraform を実行する job が、その宛先のどれかを通さなければ、`deploy-source-check-<env>` の
`make promotion-egress-gate` が失敗する。要る宛先は先頭の木の `type`・`region_set` と HCL から展開するので、先頭の木に
まだ在る型の宛先の最後の許可を、module と同じ変更で外した昇格は落ちる（同じ宛先をほかの class か `extra` が保てば通る）。

先頭への push の apply で、その root の apply の job の成功を確かめられないとき（失敗・取り消し・skip・実行中）に通るのは、
先頭の木でその root を実行する job が許す宛先のドメインを減らさない head だけである。2 が失敗した後に 3 を昇格すると、
先頭の木からは型が既に消えているが、ここで落ちる。失敗の修正と revert は、job の許可を保ったまま昇格する。
成功の証拠は宛先の env 自身の root の apply の job だけで、prd の先行の成功（決定43）と admin の回復の承認（決定41）は
これに代わらない。apply の run が無い・2つ以上ある・応答や木を読み切れない・対象が0件のときは、受付は成功しない。

受付は、判定の後に宛先を base にする open な Pull Request を読み（draft を含む）、対象の1件だけで、その head が判定した
head のときだけ通す。そのうえで apply の証拠と先頭を読み直す。同じ宛先に Pull Request が2件以上 open な間は、どれも通らない
（ADR-0603 決定46）。残す1件を決め、ほかを閉じた後に、その1件を閉じて開き直し、受付と plan を取り直す。merge の直前の
やり直しは無い。受付が見るのは受付の時点の先頭と head の木と、apply の job の結論で、受付の後の apply の再実行と、実の AWS で
削除が終わったことは見ない（ADR-0603 の保証範囲）。受付は、先頭・apply の run と attempt・root ごとの証拠の状態と課した条件・
open な Pull Request の数を、step の output と job summary に残す。読むのは base の commit のコードで、head の木は data として開くので、
`.github/egress.toml` の書き方と意味、workflow の job の形、`ci.mk` の入口の形を変える変更は、読み手を先に
各デプロイブランチへ昇格してから使う。

塞がれた宛先は、run の job summary に bullfrog が出す接続ごとの判定の表に現れる。job のログからは
理由の見えない失敗に当たったとき読むのはそこで、直し方はクラスか `extra` を広げることであって、
`audit` へ落とすことではない。

## ランナーの版

`runs-on:` が名指しする label は [`.github/runners-pin.toml`](../runners-pin.toml) が SSOT で、
`make pin-runners-apply` が各 workflow へ書き込み、`make pin-runners-check` がずれで落ちる。
label を手で書き換えない —— check が拒む。

**何を固定し何を固定しないかは [ADR-0505](../../docs/adr/0505-ci-runner-label-pinning.md) が所有する。**
止まるのは OS の版が入れ替わることだけで、同じ label の下でのイメージ更新は止まらない。

## 共有 composite action

再利用する composite action は [`.github/actions/`](../actions/) に置く。

| action | 役割 |
| --- | --- |
| `setup-mise` | digest を検証してから pin された mise を導入し、呼び出し側が名指しした道具を入れる |
| `go-modules` | `scripts/go.sum` を鍵に Go のモジュールの cache を復元し、再試行つきで取得して検証し、外れたときだけ保存する |
| `upsert-pr-comment` | マーカーによる PR コメントの upsert（既存を検出 → 更新 / 作成）。`status: success` は既存を更新するが新規は作らない |
| `notify-detail` | 走査の Markdown 要約を所見の行だけへ削る。検出通知が、PR コメント向けの散文を運ばずに所見を名指しできる |
| `upsert-report-issue` | 定期の報告を、title を同一性の鍵にした1件の issue へ書く。呼び出し側が `open`（作成・更新）・`close`・`keep`（何もしない）を選ぶ |

### mise の導入

mise を要する workflow は [`setup-mise`](../actions/setup-mise/action.yaml) を使う。action は pin された
mise のバイナリをリトライ付きでファイルへ落とし、版と digest でキャッシュし、実行の前に毎回 SHA256 を
検証する。**復元されたというだけでキャッシュを信用しない** —— 不一致は捨てて取り直し、2度目の
不一致で job を落とす。

道具の版は [`mise.toml`](../../mise.toml) に残る。呼び出し側が渡すのは、必要な道具の指定だけである。
action は道具を `MISE_LOCKED` で [`mise.lock`](../../mise.lock) の取得元と照合値からだけ入れ、版と取得元を
GitHub API に問い合わせない —— 問い合わせると、並ぶ Pull Request の CI が `GITHUB_TOKEN` の API の上限を
分け合い、上限に当たった job が落ちる（ADR-0503 決定2）。lock に無い道具と宣言と違う版は入れずに落ちる。
版を変えたら `make mise-lock` で lock を書き直す。lock と宣言のずれは `make versions-check` が落とす。
`make actions-mise-pin-lint` が、action の版・digest・キャッシュキーの三点の不一致を拒む。mise 自身を
更新するときは、`mise.toml` の `min_version` を上げて `make pin-mise-resolve` を走らせる —— action と
`docker/tools/Dockerfile` の版と照合値を書き、宣言とのずれは `make pin-mise-check` が落とす。
上げた版には、`make tool-cooldown-gate` が `github:jdx/mise` の Release の公開時刻に14日の窓を掛ける。

`tools` には、その job が走らせる make の入口が起動する道具を、make の step より前に並べる。recipe か Go の道具に新しい
道具の起動を足したら、それを走らせる job の `tools` にも足す。足し漏れは `make job-tools-lint`（`actions-lint` の前提）が
Pull Request の時点で落とす。名前と供給元の対応と、過大近似の除外は [`job-tools.json`](../job-tools.json) が持つ
（[`scripts/README.md`](../../scripts/README.md) の `job-tools-lint/` の行）。

### Go のモジュールの取得

`scripts/` の Go の道具を建てる job は、make より前に [`go-modules`](../actions/go-modules/action.yaml) を通る。
mise で Go を入れる job は、`setup-mise` が `tools` に `go` を語として含むときにそれを呼ぶので、workflow には
書かない。`actions/setup-go` を使う job は、その直後に `cache: "false"` で呼ぶ —— cache は setup-go が持つ。

action は次の順に進む。

1. `scripts/go.sum` の hash を鍵に、module の cache を復元する。`restore-keys` は持たない —— Go は module を
   消さないので、近い鍵から復元して保存すると、`go.sum` が変わるたびに cache が膨らむ
2. `GOWORK=off go -C scripts mod download` を、間を空けて最大4回試し、すべて落ちたら job を落とす。proxy.golang.org の
   一時エラーを吸収するためで、download は cache に在る module も `go.sum` と突き合わせる
3. `GOWORK=off go -C scripts mod verify` で、cache の zip と展開先が download の時点から書き換わっていないことを見る。
   verify は `go.sum` を読まないので、2 の後でなければ連鎖が閉じない
4. 復元が外れたときだけ保存する。保存は make より前に行い、job のコードが触れた後の内容を保存しない

base の commit を checkout する job（`deploy-gate-<env>.yaml` の `deploy-source-check-<env>` と判定の
job）は、その木に action が在るとは限らない。これらの job だけは 2 と同じ再試行を inline の `run:` で
持つ。env の名前と値と本文が action と同じであることは検査が見る。出所の検査の job と判定の job の `run:` を閉じた
集合に限る検査も、この step だけはちょうど同じときに認める（`scripts/lib/gomodules`）。`make go-modules-lint` が、action の順と
中身、`setup-mise` からの呼び出し、`actions/setup-go` を使う job の呼び出しと、この例外の形を見る。

### キャッシュの安全性

キャッシュはブランチ単位である —— run が復元するのは自分の ref のものと既定ブランチのものだけ ——
ので、Pull Request の run が、後の `release/*` の push が復元するキャッシュを書くことはできない。
だから通常の CI ではキャッシュを有効にしたままにする。

汚染が可能になるのは、**信用できない PR のコードが信用された scope で実行され、その間にキャッシュが
保存されるとき**である。`pull_request_target` と `workflow_run` は base ref の scope で走るので、そこで
PR の head を checkout する workflow は、特権のある run が読む場所にキャッシュを残す。この2つを
組み合わせない。信用できないコードを扱う workflow はキャッシュを切る。

復元したキャッシュは、固定値と突き合わせてから使う（ADR-0103 決定11）。mise のバイナリは digest で、Go の
module は `go.sum` で突き合わせる（[Go のモジュールの取得](#go-のモジュールの取得)）。

### PR コメントのフェンス

**攻撃者が内容を左右できるテキストを囲むフェンスは、そのテキストから長さを決める。固定しない。**
`upsert-pr-comment` は本文中で最長のバッククォート連続より1つ長いフェンスを計算するが、それは
`details-summary` を渡した経路でのみである。その入力が無ければ本文は素通しになる —— 呼び出し側の
いくつかは、描画されることを意図した Markdown（見出し・表・自前の `<details>`）を書くからである。

素通しの経路で本文の一部を自分でフェンスする呼び出し側は、そのフェンスを自分で所有する。固定の
3連バッククォートは、ソース行を再現する本文なら何でも閉じられる —— Pull Request の作者が書いた
ファイルを引用する linter は、3連バッククォートをブロックの内側へ落とし、以降が bot の名前で
生きた Markdown として描画される。

**同じ規則がインラインのコードスパンにも掛かる。**長さ1のフェンスに過ぎないためである。path が
効く場合で、保持できないバイトは NUL と `/` だけなので、バッククォート・`@`・リンク記法はすべて
使える。呼び出し側は、リポジトリ由来の path をスパンにも裸の Markdown にも置かず、一覧そのものから
取った長さで一覧全体をフェンスする。

呼び出し側は本文を action の `max-length` 未満に保つ必要もある。**これはフェンスの付与より前に
適用される** —— そこで切られた本文は閉じフェンスを失う。

`make pr-comment-fence-lint` は機械的に判定できる部分を見るが、本文が攻撃者由来かどうかは判定できない。
**規則の方が linter より広い。**

## 補足

- **PR へコメントする job に secret を渡さない。** secret のマスクが覆うのは、ランナーが job の出力を
  ログへ取り込む経路だけである。ステップが `tee` でファイルへ書いたバイトはそこを通らず、
  `upsert-pr-comment` は本文をまさにそのファイルから読む。ログでマスクされて見えた値が、公開された
  コメントへ生のまま着地する。`make pr-comment-secret-lint` が、この action を使う job か、
  その job が `artifact-ids` で取る artifact を上げた job へ `GITHUB_TOKEN` 以外が渡されたときに落ちる。検査は直接の `secrets` 参照だけを読むので、
  `needs.<job>.outputs` 経由なら迂回できる —— **保つのは linter ではなく規則である。**
- **`upsert-pr-comment` は自分のコメントを、bot の作者と先頭のマーカーで突き合わせる。** 公開リポジトリ
  では誰でもマーカーを持つコメントを投稿でき、ここの workflow はすべて同じ bot でコメントするので、
  マーカーも作者も単独ではコメントを識別しない。action が書いた本文は必ずマーカーで始まり、
  仕込まれたものはそうならない。`github-token` は bot として投稿するトークンでなければならない ——
  PAT はユーザとして投稿し、その コメントを action は決して見つけられず、毎回新しいコメントを残す。
- **`run:` の本文へ補間された式はコードであり、それを見るのは zizmor だけである。** `${{ }}` は
  シェルが何かを解釈する前に置換されるので、引用符の無い `github.event.*` はコマンドを終わらせて
  攻撃者のものを始める。shellcheck 系のゲートはこれに構造的に盲目である（理由は
  [`scripts/README.md`](../../scripts/README.md) の `actions-shellcheck` の行）。式を `env:` へ束ね、
  シェルでは `"$VAR"` として読む —— 値はそこへデータとして届く。
- zizmor の audit への例外は `.github/zizmor.yml` に置く。`ignore` はファイル単位であり、同じ audit に
  当たる**新しい** workflow は落ちる。エントリは恒久の allowlist として残さず、元の所見が直った時点で
  消す（[ADR-0501](../../docs/adr/0501-development-tooling-composition.md) 決定13）。
- **GitHub は 60 日 commit の無いスケジュール workflow を自動で無効にし、それを黙って行う。**
  生かし続けることはこのテンプレートの範囲外である —— keepalive の job は用意しない。静かになった
  リポジトリは、Actions タブから再有効化することになると思っておくこと。
- テンプレートから作られたリポジトリは、すべての workflow が `disabled_fork` 状態で始まり、何も
  走らない。`make setup-workflows-enable` が列挙して有効化する。冪等で、再実行してよい。
- `trivy-fs.yaml` は check を落とさない。所見は修正版の有無にかかわらず PR コメントへ
  書かれ、止める判定はリリース昇格のゲートが持つ。**昇格が既知の脆弱性を黙って出荷することも、
  所見は code scanning へも送る。 <!-- github-code-security:line -->
  通常の Pull Request が自分の持ち込んでいない脆弱性に人質を取られることも、どちらも起こさない。**
- `govulncheck.yaml` も check を落とさない。
