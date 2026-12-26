> このファイルは `local-checks.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# 手元の検査（worker）

`/cluster-worker` §6 の詳細である。どの層が何を検出するかは ADR-0401 決定4、道具の割当は ADR-0501 決定4 が持つ。
Terraform の変更が merge の前に何を通すかは `AGENTS.md` *使うコマンド* が持つ。ここに書くのは、クラスタで手元に残る
検査と、このリポジトリで踏んだ落とし穴である。

**検査は CI で走らせる（`/cluster-worker` §6）。** 下で検査の走らせ方を述べる行が当たるのは、そこの例外が手元の実行を許すときだけ
である。走らせよという求めではない。

**make の target は `make ai-<target>` で呼ぶ**（`AGENTS.md` *使うコマンド*）。下で target を名前で挙げるときも、手元で
走らせるのは ai- の形である。ai- は成功のとき何も出さないので、所見と件数は `tmp/ai-logs/<target>.txt` を読む。出力
そのものが値になる target（`make base-branch`、`make tool-cooldown-outdated` など）は素で呼ぶ。

## 1. 選び方

- **lint・テスト・Security の道具は、変えた所の分も CI に任せる。** 変更が不確かなことは、手元で走らせる理由にならない。push して
  CI を読む。
- 変えた所に手元で当ててよいものが2つある。ファイルを書き換える整形（`terraform fmt <file>`・`gofmt -w <file>`）と、変えた package の
  `go build`（出力は `tmp/` の下）である。`-check` の形・`terraform validate`・lint は CI が持ち、`go build` はその代わりにならない。
- 往復を減らすには、一緒にすべき変更を1回の push にまとめ、CI の1回の run が報告したものを全部直してから次の push をする。
- CI が落ちたら、まず落ちた段のログを読む。ログで足りなければ、落ちたものだけを host で1回走らせる。Terraform と Policy は root を1つ、
  Go は落ちたテストを `-run` で、golangci-lint は報告された package だけにする（§4）。
- `go test ... | tail` は終了コードを隠す。`&&` で commit に繋がない。

## 2. head を返す前

| 検査 | 走る場所 |
| --- | --- |
| 秘密の走査（`make secret-scan`・`make trufflehog-scan`） | 手元の pre-push の hook。手でもう1度走らせない |
| 公開の文面の走査（`/cluster-worker` §7） | 手元。PR の本文・commit message・文書を出す前。CI は走らせない |
| md-lint・typos・editorconfig-check | CI |

CI のものが1回で通るように書く。

- 同じ構造の節を繰り返す文書は、見出しに区別の語を入れる（MD024）。
- fixture の ID は、英単語の綴りを途中で切った形を避けて数字にする（typos が誤字と読む）。
- Go のテストの raw string の中の HCL・JSON の字下げは tab にする（editorconfig-check が落とす。gofmt も golangci も見ない）。
- markdownlint-cli2 を直に打つと mise のエラーで落ちることがある。失敗を直すときは make の入口で走らせる。

## 3. 生成物と宣言

- **make の入口を足したり外したりしたら**、`make agent-rules-apply`（Codex の rules と `.claude/settings.json`）と
  `make makefiles-readme-apply`（`.makefiles/README.md` の生成区間）を走らせ、生成物を同じ PR に積む。忘れると
  `agent-rules-check`・`makefiles-readme-check`・`skill-lint` が落ち、gate も連れて落ちる。
- make にパターン規則の入口（`<接頭辞>%`）を足したら、読む側の2つを確かめる。`skill-lint` は `%` を任意の文字列と
  読むので `make <接頭辞><何でも>` が実在の参照として通り、Codex の rules は接頭辞つきの綴りを禁止しないので禁止を
  迂回できる。接頭辞は .mk の変数1か所に置き、両方の道具がそこから読む形にする。
- Go の関数を足したら、対応する Test を足す。`test-mapping` が落とし、それを呼ぶほかの検査と gate も連れて落ちる。
  `t.Skip` の理由に別のテストの名前を書かない（test-mapping が落とす）。理由は「なぜこの環境で確かめられないか」。
- workflow を足すときは、`.github/egress.toml` の job、bullfrog の三つ組（`make egress-apply` と `make egress-check`）、
  `.github/notify-channels.toml` の系統を同じ commit で揃える。`make actions-lint` は CI が走らせる。
- workflow の起動条件に新しいブランチの集合が要るときは、`scripts/repo/repo-settings` の集合に足して
  `make repo-settings-apply` で生成し、workflows の README の集合の表にも行を足す。
- CI から host で python の道具を呼ぶ job を足すと、job-tools-lint が名指す宣言（uv と python の commands、
  python-tools の dynamic）が要る。lint が名指すとおりに足す。
- lefthook に新しい種類の hook を足しても、各自の .git/hooks には `lefthook install` を打ち直すまで入らない。
  PR 本文の「所有者が打つ段」に書く。
- `make ref-record-lint` は git の追跡済みのファイルだけを見る。未追跡の新しい directory は先に `git add -N`。
- 成果物を公開する workflow で `actions/setup-go` の `cache: true` を使うと zizmor が cache-poisoning を出す。公開・
  配布の job は `cache: false` にする（抑止しない）。

## 4. Go

- golangci-lint は、`make go-lint` と同じ形で設定を明示して走らせる。`scripts/` から素で打つとリポジトリ直下の
  `.golangci.yaml` を読まず、既定の linter で「0 issues」と出る。

  ```sh
  cd scripts && GOWORK=off golangci-lint run --config ../.golangci.yaml <packages>
  ```

- `scripts/lib/` の package に関数を足すと、CI の golangci-lint と go vet で既存の呼び手が新たに落ちることが
  ある（contextcheck など）。push の前に import する側を挙げ、同じ直しが要るかを読む:
  `go -C scripts list -f '{{.ImportPath}} {{.Imports}}' ./...`。
- Sonar の規則は golangci の外にある。push の前に、それに沿って書く。誤検知も、まずコードで解く。
  - 分岐とループの入れ子で認知的複雑さが15を越えそうなら、関数を分ける。
  - 同じ字面のリテラルが3回以上ある所を0にする。既存の字面に足して3回目になっても新しい所見になる。

    ```sh
    rg -o '"([^"\\]|\\.){5,}"' <file> | sort | uniq -c | awk '$1>=3'
    ```

- 検査のテストは、実物のファイルを読まず一時ディレクトリの fixture で組む（ADR-0702 決定17）。実物の木への当ては、
  その検査を走らせる CI の job で確かめる。その検査を走らせる job がまだ無ければ、make の入口を手元で走らせる。
- 対象が0件のときに落ちる番兵を足したら、既存の fixture に正しい対象を1つ足す口を作り、0件のケースは素の fixture で別に
  固定する。
- 抑止せずに直す形: 書き込みと読み取りのパスは `os.Root`（`os.OpenRoot(dir)` の `ReadFile`）、テストの削除は
  `scripts/lib/testenv` の `RemoveUnder`（`os.RemoveAll` は forbidigo が落とす）、`exec.Command` は
  `exec.CommandContext`（noctx）、zip の取り出しは新しいディレクトリへ O_EXCL で。実行先が可変な G204 のように
  値で直せないものだけ、停止点として統括へ出す。
- Go のテストが module の外のファイル（`ops/control.json` など、`../../` で読む実物）を読むとき、go test はその
  変更を cache の鍵に入れず `(cached)` を返すことがある。実物を変えて確かめるときは `-count=1`。
- Terraform だけを変えても、`scripts/` の Go のテストが Terraform のソースを直に読んで形を検査していることがある
  （`scripts/aws/tf-local` など）。変えた領域を名指す `*_test.go` を `rg -l` で探し、どんな形を求めているかを読む。
  CI の Go Test は、すべての Terraform のパスで起動するわけではない。workflow のパスの条件が自分の PR を
  選ばなければ、「merge 可」の前に、そのテストだけを手元で走らせる。
- 並列のサブテストが1つの git リポジトリで worktree を作ると、CI の新しい git でだけ管理名が重なって落ちることが
  ある。サブテストごとにリポジトリを分ける。
- 閉じた httptest のポートで「つながらない」を作ると、並列の別の server がそのポートを拾うことがある。宛先は
  `http://127.0.0.1:0/` にし、dial の `*net.OpError` であることを確かめる。
- flock を Close だけで外すと、fork から exec までの子が fd の写しを持つ間は排他が残る。`LOCK_UN` を呼んでから閉じ、
  テストは写しを持つ子を生かしたまま取り直す決定的な形にする。
- CI の Linux でだけ出る揺らぎの再現には何度も走らせる必要があり、`/cluster-worker` §6 の例外に入らない。先に統括へ訊く。
  やり方は、golang の alpine イメージで `go test -count=N` を回して再現させる（`-race` には
  gcc・musl-dev と `CGO_ENABLED=1`）。
- 診断の文を CI の公開の面（run のログ・PR のコメント）へ出すときは、git・gh の stderr も ADR-0602 決定13 の対象
  として扱う。生の文は出さず、`scripts/lib/publicdiag` の形にする。生の文は手元の実行の経路だけに置く。
- Go の版上げは `/go-upgrade`、道具の版は `/tools-upgrade`、image の digest は `/images-pin` が持つ。その手順の中で
  踏んだ落とし穴:
  - 版を上げた直後の窓は PATH と GOROOT が古い版に固定され、`make versions-check` が版の不一致で落ちる。新しい版が
    入っていなければ install せず CI に任せる。
  - `make go-tidy-check` は未 commit の go.mod で必ず落ちる。commit の後に走らせる。
  - `make go-cooldown-gate` は go.mod の直接の require だけを見て、`go` 行は見ない。
  - 出来立ての image は退行先が無く `make pin-images-resolve` が落ちる（設計どおり）。急ぐ理由が無ければ据え置き、
    digest が窓に届く日を PR 本文に書く。
  - `make mise-lock` を素で打つと lock に `checksum_source` が書かれ `make versions-check` が落ちる。
    `MISE_USE_VERSIONS_HOST=0 make mise-lock` で回す。
  - `make tool-cooldown-outdated` は素では件数しか出ない。一覧が要るなら `OUT=<ファイル>` を付ける。
  - opa だけを上げると Conftest の内蔵の OPA との一致を求める検査が落ちる。Conftest が追いつくまで据え置く。
  - bypass の key は `mise.toml` のキーそのもの。期限の前なら、窓が明ける前に行を外してよい（audit は窓に届かない版を
    警告に留め、PR の gate は時間の経過だけの期限切れを数えない）。期限が切れた行は `make tool-cooldown-audit` を落とす。
    audit が走るのは週次の schedule（数時間遅れることがある）と手動の起動だけなので、期限の前に外す PR を出しておく。

## 5. Policy（Rego）と HCL

- **Rego に整形の道具（`opa fmt -w`）を自動で掛けない。** 括弧を外して意味を変えることがある。手元の
  `opa fmt -l` は版の違いで触っていないファイルも挙げる。合否は自分が触ったファイルで見る。
- `opa test` は `GOMAXPROCS=4`、`--timeout 120s` 以上。負荷で時間切れの ERROR は FAIL と分けて数える。落ちたテスト
  だけを `-r` で絞って打ち直し、報告に負荷と打ち直しを書く。
- plan の Policy Test はディレクトリごと、layer の宣言も渡す。対象の .rego を列挙して渡すと偽の FAIL が出る。

  ```sh
  GOMAXPROCS=4 opa test conftest/plan conftest/hcl/layer/decl.json --timeout 120s -r 'data.plan.<package>'
  ```

  タイムアウトの既定は `.makefiles/terraform/policy-timeout.mk`。
- ディレクトリの一部だけに `opa test` を当てると、無関係の偽の FAIL が大量に出ることがある。変更を外した状態でも
  同じかを見て、同じなら呼び方の問題として CI に任せる。
- **テストの rego のトップレベルの規則名に deny・violation・warn（とその `_…` の続き）を使わない。** Conftest が
  判定の規則として評価し、`scripts/lib/regotest` の検査が落とす。`opa parse --format json <file>` の規則名で照らす。
- `with` は規則の頭に書けない（本体で `result if { ... with ... }`）。同じ package の別ファイルと規則名がぶつかると
  落ちるので、固有の接頭辞を付ける。HCL の層の検査に fixture を足したら、fixture の一覧にも登録する。
- `scripts/terraform/hcl-input` は定数の式を literal に畳み、単項の式（`!x`）を子の無い形で出す。退化した形（空の list・
  畳まれた式）を fixture に置いて落ちることを見る。否定の形を固定させたいなら、Rego で式の木の全体を等しさで照らす。
- 層の検査を docker なしで実の木に当てる順は `scripts/terraform/hcl-tally` → `scripts/terraform/hcl-input`（`-listed` が要る）→
  `opa eval`。decl.json はディレクトリで入るので `-d` で重ねない。
- 書き方そのもの（許す形で書く、読み戻しの形）は `.claude/skills/cluster-worker/references/local-aws-terraform.md` §3。

## 6. Terraform のテストと Security の道具

- 必須の入力を足したら、**呼び手のテストまで**直す。env の tests が usecase を `module { source = … }` で直接
  呼ぶ形があり、root の validate では捕まらない。`rg -l 'usecases/<usecase>"' -g '*.tftest.hcl'` で洗う。
- usecase の内部の module に入力を足したら、その module 自身の `tests/` も直す。祖先の `tests/` を
  `fd -t d '^tests$' usecases/<usecase>` で洗い、その directory が走ったことを CI のログで確かめて、報告に名指す。
- Terraform のファイルを足したら、Security の道具が4つともそれを読んだことを CI で確かめる（ADR-0501 決定6 の
  Checkov・KICS・Trivy・semgrep）。semgrep の規則は `.makefiles/security/semgrep.mk` が固定した commit から取る。
- checkov は `*.tftest.hcl` も解釈し、`error_message` の補間の中の複数行の式・入れ子の補間・`format` の `%` で
  「Parsing errors」（所見0件）で落ちる。error_message は決まった文か、1行の単純な補間にする。
- resource_order の宣言には、CI が `make resource-order-check` を走らせる。落ちうることは、値を崩す変異で確かめる（§7）。

## 7. 変異（検査が落ちることを見る一時の書き換え）

- 変異は CI が走らせないので、手元に残る。変異が落とすはずのテストだけを走らせ、package や directory の全体は走らせない。
- commit の後に `git archive HEAD | tar -x -C <置き場>` の写しへ当て、直列に回す。作業ツリーに当てて戻さない。
- **変異が当たったことを `git diff` で確かめてから判定を読む。** 置換の道具が黙って何もしないことがある。
- 条件を1つずつ外して、対応するテストが落ちるかを見る。生き残ったら、同じ sentinel を返す別の経路と区別できる
  表明を足す。
- JSON の宣言は python の json で読み書きして変え、元を退避して戻し、戻した後の `git diff` が空であることを見る。

## 8. このリポジトリのシェルと make の癖

どのリポジトリでも成り立つ癖は `.claude/skills/cluster-worker/references/shell.md` が持つ。

- `make shell-brace-lint` が、全角の文字の直前のシェルの変数（`${var}` と書く）を Makefile・.mk・.sh・workflow の run で見る。
- 新しい python を宣言した worktree で素の `python3` を打つと shim が導入まで走らせる。補助のスクリプトは
  `/usr/bin/python3 -I` で。
- 手元の Python に PyYAML は無い。install せず、使い捨ての Go のテストで読む。
- make 3.81 の癖: target 固有の `override export` を受けない。パターン固有の変数では `$*` が空になる。コマンド
  ラインの値は target ごとの代入より勝つので、同じ名前で `X: export X = …` と書くと未指定のとき再帰で落ちる。
  レシピから子の make を起動する道具を呼ぶ行には `MAKE='$(MAKE)'` を置く。
- make のレシピをテストの対象にしない。判定・計算・分岐は Go（`scripts/`）へ置き、テストも Go が持つ（ADR-0702）。
  .mk のテストに手を入れる必要が出たら、着手の前に統括へ知らせる。
