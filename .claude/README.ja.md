> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# `.claude/`

このリポジトリで Claude Code が読む設定を置く。リポジトリの規約は [AGENTS.md](../AGENTS.md) が持ち、ここには
置き場と、Claude で道具を使うときの運用だけを書く。

## 置き場

| パス | 中身 |
| --- | --- |
| `skills/<名前>/` | スキル。Codex 側の対は `.codex/skills/<名前>/`（[.codex/README.md](../.codex/README.md)） |
| `agents/<名前>.md` | 読み取り専用の役（finder・verifier など）。スキルが並行の作業を任せる先 |
| `settings.json` | 権限の規則（deny・ask・allow）と hook の登録。`make agent-rules-apply` の生成物で、手で編集しない（Edit は ask にしてある）。正本は `scripts/lib/agentrules` の宣言と make target の宣言で、Codex の rules（`.codex/rules/`）と同じ宣言から作る。個人の設定は `settings.local.json`（commit しない）に置く |

## 権限と hook

`settings.json` は2つの層を持つ。

| 層 | 何をするか | 外せるか |
| --- | --- | --- |
| 静的な規則 | `permissions.deny`・`ask`・`allow`。その綴りに当たる起動がすべてその判定になるものだけを置く | deny は hook でも allow でも外せない |
| command-guard | Bash の PreToolUse の hook。コマンドを shell として読み、包み（`env`・`sudo`・`xargs`・`sh -c`・`rtk` ほか）と後ろへ置いた option を見て、例外を持つ判定（make の target と代入・`git push` の宛先・`gh api` の method と path・`aws s3 cp` の向き）を出す | deny は exit 2 で止める |

判定は3段に分ける。

| 判定 | 置くもの |
| --- | --- |
| deny | 所有者がどんな状況でも許さない操作だけ。git の force push・`--mirror`・rebase（`--abort` を含む）・`pull --rebase`・`filter-branch`・`filter-repo`、保護 ref への push（guard）、`terraform apply`・`destroy`、make の `ci-apply-*`・`ci-opsapply-*`・`ops-migrate-local-apply`（`ai-` の入口も）、aws の秘密・資格情報・平文の鍵・そのまま使える token と署名付き URL を返す操作（`sts assume-role`・`assume-root`・`iam create-access-key`・`s3 presign`、DB・cluster・インスタンスへ入る token・パスワード・鍵を返す `redshift get-cluster-credentials`・`ec2 create-key-pair` などを含む）と `--debug`、make の伏せを外す `RAW=1`・`IDS=1`（guard。書き込みの入口にも、recipe が分類と合わない木にも効く） |
| ask | 実環境とリポジトリの設定を変える、取り消しにくい書き込みだけ（所有者の決定、2026-12-24）。タグの push・保護ブランチへの切り替え、terraform の import・refresh・taint・untaint・force-unlock・state の書き換え・`init -migrate-state`・workspace の削除、gh の secret・variable・`repo edit`・release・workflow の起動と有効・無効、`gh api` の設定の path（ruleset・environment・保護・secret・variable・workflow・リリース・tag と保護 ref・webhook・collaborator・deploy key）への書き込み、aws の書き込み・権限とタグの変更・認証（guard）、`rtk init`（ホームの設定へ hook を置く）、生成物の Edit、make の `tag-*`・`branch-*`・`hotfix-patch`・`apply-revert`・`ci-reimport-*`・`ci-unlock-*`・`ci-hold-*`・`ci-revert-push`・`ops-migrate-local-plan`・`ops-migrate-local-outside-request` と、AWS か GitHub の設定を書き、確認を持たない `setup-` の入口・`setup-host-tools-install` |
| 規則なし | 上の2つの外のすべて。aws の読み取り、`git commit --amend`（force push は deny）、terraform の `console`・`providers lock`・workspace の作成と選択、PR・issue のコメントと review の返信（`gh api` の設定でない path を含む）、GraphQL の mutation、rtk の読み取りの形の外（`rtk find` の、コマンドを起動し・消し・ファイルへ書く option を含む）、make の検査・CI の入口・読み取りとログインの `setup-` の入口、確認を端末からだけ読む `setup-` の書き込みの入口（端末を持たない起動では errNotTerminal で止まる）、guard が判定できない起動（字面で決まらない語・包みの中身・走る木・期限切れ・内部の誤り）。規則なしの起動は Claude Code の権限の mode が決める |

**ask は所有者が答えるまでセッションを止める。** 答える人の居ない窓が止まらないよう、ask は取り消しにくい書き込みだけに置き、判定できない起動では ask を出さない（宣言の検証が、Unknown の ask を落とす）。

- **非対話の起動（`claude -p`）では、ask はどの mode でも deny と同じになる**（実測、Claude Code 2.1.351）。確認を出す相手が居ないからである。
- **プロジェクトの allow（rtk の読み取りの4つの形を含む）は、workspace trust を受け入れるまで無視される**（実測）。deny・ask・hook は trust の前から効く。
- **hook の ask は allow に勝つ**（実測）。allow の綴りに当たっても、command-guard が ask を返せば確認になる。
- AWS は書き込みを ask（guard だけが判定し、静的な規則は出さない）、秘密・資格情報・復号の結果を返す操作と `--debug` を deny にし、ほかは規則なしにする。名指しの deny の静的な規則は、global option の無い `aws <サービス> <操作>` と、在る `aws * <サービス> <操作>` の2形を並べる —— 途中の `*` の前後の空白は両方要り、`*` は前後の空白を飛び越えない（実測）。
- 直に打つ `terraform plan`・backend つきの `init`・`output`・`show`・`test` と `gh pr merge` は素通しにする。
- make の `setup-` の入口は、`makeRules` がすべてを読み取り・書き込み・deny のどれかに名指す。分類の無い `setup-` の入口（説明の無い規則を含む）、`setup-` と、deny・ask の接頭辞（`ci-apply-` ほか）に重なるパターン規則、make に無い名前の分類、読み取りの入口の recipe が名指しの道具・下位コマンド・引数と違うことは、`make agent-rules-apply` と `make agent-rules-check` が落とす。別の木を読む guard は、recipe の合わない読み取りを規則なしに、setup- へ改名する前の名前を今の名前と同じ判定にする。`ci-` の入口は接頭辞で分ける（`ci-apply-`・`ci-opsapply-` は deny、`ci-reimport-`・`ci-unlock-`・`ci-hold-` は ask、ほかは規則なし）。`ci-` の入口は CI の資格情報（OIDC の後に作る profile）を前提にし、手元では走らないので、記録の Bucket に書く `ci-opsplan-` も規則なしにしている。読み取りと確かめないまま規則なしにした `setup-` の入口（`makeRules` の、入口を名指さず理由だけを持つ行）は、理由の文を照らす検査を持たない。どの入口がそれに当たるかは、テストが本体の表と独立に書いた一覧で固める。Codex の禁止の分類（説明の `[CI]`・`[所有者]` ほか）は Claude の判定に使わない。
- 宣言を変えたら `make agent-rules-apply` で設定を、`make agent-hook-build` で binary を作り直す。どちらかが古いと、command-guard は binary の表で判定し、古いことを添える（次の節）。

## command-guard の状態

起動部は `scripts/agent/agent-hook/launch.sh`、binary は `make agent-hook-build` が `tmp/bin/agent-hook` に作る。binary は起動のたびに、埋め込んだ入力の hash を今の source と、設定が渡す契約の版を自分の表と照らす。

**command-guard は、判定できないときに止める側へ倒れる。** 失敗は exit 2 で返し、hook には `"onFailure": "block"` を置く。公式の hooks の文書（code.claude.com の「Block the action when a hook fails」、2026-12-24 に確認）によれば、起動できない・期限を過ぎた・0 と 2 のほかで終わった、のどれでも Claude Code が呼び出しを止める。止まったままにならないよう、判定できなかったときも、コマンドが build の入口 —— `make agent-hook-build`・`make ai-agent-hook-build`・`make agent-rules-apply`・`make ai-agent-rules-apply` —— と完全に一致すれば、起動部は通す。前後の空白、引数、代入、複合のコマンドが付けば一致しない。binary が判定できるときは、入口もその判定に従う。入口の一覧は起動部の `entries` が持ち、`make agent-rules-apply` と `make agent-rules-check` は、その target（`lib/agentrules` の `RecoveryTargets`）が make に在ることを確かめる。

| 状態 | 誰が見つけるか | 知らせ | guard だけが止める操作 | ほかの操作 |
| --- | --- | --- | --- | --- |
| 正常 | | deny・ask のときだけ | 止まる（ask は確認を出す） | 通る |
| binary が無い・実行形式でない | 起動部 | `make agent-hook-build` を案内する1行、exit 2 | 止まる | 止まる（build の入口だけ通る） |
| binary だけ古い | binary | `make agent-hook-build` を案内する1行を判定に添える | binary の表で判定する | 通る |
| 設定だけ古い・新しい | binary | `make agent-rules-apply` と `make agent-hook-build` を案内する1行を判定に添える | 同上 | 通る |
| 起動部が無い・木の直下を取れない | settings.json の command | 固定の1行、exit 2 | 止まる | 止まる |
| 入力の異常・source を読めない・判定の前の期限切れ・判定の外の panic | binary（起動部が exit 2 に変える） | 種類だけの固定の1行 | 止まる | 止まる |
| 判定の途中の期限切れ | binary | 出さない | それまでの起動の判定を返し、残りの起動は判定しない | 残りの起動は通る |
| 判定の中の panic | binary | 出さない | その起動だけ判定しない（規則なし） | その起動は通る |
| hook の期限（10秒）を過ぎた・hook を起動できない | Claude Code | Claude Code の定型の誤り | 止まる（`onFailure`） | 止まる |

古い binary の表は、手元の木の宣言の変更をまだ知らない —— 宣言に足したばかりの guard だけの deny は、build し直すまで効かない（所有者の決定、2026-12-24）。添える1行は、deny では stderr の2行目に、ask と当たらないときは JSON の `additionalContext` に出す。知らせは入力の断片と path を含まない。

**古い binary は、自分で作り直しを起動する。** command-guard・session-start・doc-router が binary の古さに気づき、走っている binary がその木の `tmp/bin/agent-hook` そのものなら、`agent-hook rebuild` を切り離して起動し、知らせを「裏で作り直しています（make agent-hook-build は打たないでください）」に替える。hook は待たないので、10秒の期限には掛からない。その呼び出しは古い binary で判定し、次の呼び出しから新しい binary になる。

- 作り直しは `tmp/bin/.agent-hook.build.lock` の flock を待たずに取り、取れなければ何もしない。並行の hook が何本来ても、build は1本である。
- `make agent-hook-build` を10分の上限で走らせる。期限では make の process group ごと止め、recipe の子を残さない。出力を `tmp/bin/.agent-hook.build.log` に、試した source の hash と結果を `tmp/bin/.agent-hook.build.state` に書く。
- 同じ hash で失敗していれば、source が変わるまで作り直さず、知らせに失敗とログの場所を添える。
- 走っている binary が別の木の binary なら、作り直さない。たとえば `CLAUDE_PROJECT_DIR` の木と、hook の cwd の木が違うときである。別の木の binary を書き換えないためである。
- `make agent-hook-build` は、build の間だけ `tmp/bin/.agent-hook.build.running` を置き、10分の内の印が在れば始めずに落ちる。作り直しも印が在れば始めず、知らせは「別の build が走っている印があります」になる。手で打つ build と作り直しが、同じ binary と `.agent-hook.prev` を書き合わないためである。
  - 印を見てから置くまでの間は排他でないので、ほぼ同時に始めた2本は重なりうる。作り直しの make が別の build の印に拒まれて落ちたときは、失敗を記録しない。
  - 印は recipe の終わりと、INT・HUP・TERM で外す。INT・HUP・TERM では、build の前の binary も戻す。`kill -9` や OOM で落ちた build の印は残り、10分経つまで手の build と作り直しを止める。
  - 期限で止めた作り直しは、印を外し、build の前の binary を戻す。ただし、印が起動から30秒より後に置き直されていれば（手の build のもの）どちらにも触れない。binary が既に source の hash を埋め込んでいれば（build の記録の `-ldflags` を読む）、印は外し、binary は戻さない。
  - 10分は recipe の `find -mmin -10` と Go の `rebuildTimeout` の2箇所に書いてある。BSD の find は分を切り上げるので、recipe は約9分を過ぎた印を古いと読む。
- source の Go のファイルを変えただけで、次の hook が host で `make agent-hook-build` を走らせる。この起動は Bash の道具も command-guard も通らず、道具の呼び出しの記録に残らない。残るのは hook の知らせと、上のログと記録である。

**本体の checkout の遅れは、作り直しでは直らない。** binary は遅れた source と hash が合うので、古いと判定されない。session-start は、main の checkout が手元のリリースの線より遅れていれば、そのことを1文で添える。

- session-start は、セッションを始めたときと開き直したとき（`startup`・`resume`）に、`git fetch` を切り離して1回起動する。取るのは origin のリリースの線の ref で、ref として書くのは `refs/remotes/origin/release/*` だけである。FETCH_HEAD と自動の maintenance は書かず、作業ツリーと HEAD には触れない（object は取り込む）。
- fetch は認証の問いを出さない。端末の問いは `GIT_TERMINAL_PROMPT=0` で、askpass は git の側を `GIT_ASKPASS` を空で置いて（空の資格情報を送らずに落ちる）、ssh の側を `SSH_ASKPASS_REQUIRE=never` にして止める。ssh の設定と credential helper は利用者のものをそのまま使う。上限は1分で、失敗は黙る。数が新しくなるのは次のセッションの知らせからである。
- 本体を進めるのは所有者である。進めた後の build し忘れは、上の作り直しが拾う。

**止める側へ倒れることが前提とするもの**（どれも検査を持たない）:

- `onFailure` は Claude Code v2.1.295 以降が読む。それより古い Claude Code は欄を読まずに無視し、期限切れと起動の失敗は止めずに通す（exit 2 で返す状態は、版に依らず止まる）。Claude Code の版を pin する場所は無い。
- build に要る Go が host に無いと、binary が無い窓は build の入口のほかの Bash を打てない。所有者が自分の端末で `make agent-hook-build` を走らせる。
- サブディレクトリから起動した窓は、この設定そのものを読まない（次の節）。
- 自動の作り直しを持たない binary は、自分では直らない。この仕組みが入る前の binary は、1回だけ手で `make agent-hook-build` を走らせる。
- 起動部は入口を JSON の生の文字列で照らし、Claude Code が渡す入力が正準の JSON（キーの重複と `\u` で書いたキーが無い）であることに依る。tool_input の中で `command` より前の欄が `{` か `}` を含むときと、文字列の値が `tool_input` か `command` で終わるとき（`"command` のように引用符の後ろの末尾を含む）は入口に当たらず、止まったままになる。
- 判定できないときに通した入口は、guard の判定を通らない。Claude Code の権限の設定だけが効く。

## 知らせと打刻の hook

どの hook からどの下位コマンドを起動するかは、`scripts/lib/agentrules` の hook の表が持ち、Codex の `.codex/hooks.json` も
同じ表から作る。下の3つは作業を止めない。binary の古さは command-guard と同じ照らし方で見つける（宣言の表を読まないので、
契約の版は渡さない）。起動部か binary が無いときも、知らせの2つは固定の1行を文脈へ渡し、closed-loop は exit 0 で終わる。

| hook | event | 何をするか | 誤りのとき |
| --- | --- | --- | --- |
| session-start | SessionStart | いまの checkout の1行（worktree か、branch、base の線と前後の commit 数）を文脈へ渡す | 種類だけの固定の1行を文脈へ渡し、exit 0 |
| doc-router | Edit・Write の PreToolUse | 編集先を統べる文書（最も近い README と `.agents/doc-router/routes.conf` の行）を、書く前に文脈へ渡す。hook の cwd の作業ツリーの外の編集先は見ない | 同上 |
| closed-loop | SessionStart・PreCompact・SessionEnd | 作業の窓を打刻する（ADR-0703）。SessionStart では、閉じた窓の送出（`make closed-loop-send`）を待たずに切り離して起動する | stdout に何も出さず、種類だけの固定の1行を stderr に出し、exit 0 |

## 残るリスク

設定と command-guard は誤って走らせることへの歯止めであり、資格情報を持たせないことに代わる境界ではない。

- **サブディレクトリから起動すると、プロジェクトの設定が読まれない**（実測）。deny も hook も効かない。AGENTS.md はリポジトリか worktree の直下から起動することを求める。worktree から起動したときは、その worktree の写しの `settings.json` が読まれる（実測）。
- **スクリプトと recipe の中は見ない。** `bash <script>.sh` の中、make の recipe の中、運用機構の binary を直に起動したときの中のコマンドは判定しない。make は target の名前と代入で判定する。
- **guard を通らずに通った呼び出しでは、guard だけが出す deny は落ちる。** v2.1.295 より古い Claude Code で、hook が期限を過ぎたか起動できなかったときがそれに当たる。保護 ref への push・後ろへ置いた `--force`・包んだ `terraform apply`・make の `RAW=1`・`IDS=1` は、静的な規則だけでは止まらない。規則なしの make の読み取りの入口は、guard が無いと伏せを外す代入も素通しになる。
- **aws のサービス名と操作名の間に置いた global option（`aws sts --region x get-session-token`）は、guard だけが剥がして判定する。** 静的な規則はこの形を覆えないので、同じとき、秘密を返す操作も規則なしに落ちる。
- **ask は人の判断に頼る。** ask に残した操作（gh の設定の書き込み・aws の書き込み・terraform の state の変更・生成物の Edit ほか）は、所有者が確認を許せば走る。
- **判定できない起動は止めない。** 字面で決まらない語（`git push origin $B`・`aws $SVC $OP`・`gh api "$URL"`）、包みの中身が読めない起動（`bash -c "$CMD"`・入れ子の深い包み）、走る木が読めない make、判定の途中の期限切れ（それより後ろの起動）と panic は、guard だけが出す deny も ask も出さず、規則なしになる（所有者の決定、2026-12-24）。git の走るディレクトリが字面で決まらないとき（`cd "$D" && git push ...`）は、Claude Code を起動した木（`CLAUDE_PROJECT_DIR` の木。hook の cwd の木ではない）の保護ブランチの宣言で照らす。別の木へ移って push すると、その木の宣言ではなく起動した木の宣言で照らされる。rtk で包んだコマンドは、下位コマンドより前の rtk の option（`-v`・`--verbose`・`--skip-env` ほか）を剥がし、`run`・`npx` は位置に依らず `-c`・`--command`（`=` の形を含む）・`--call` の値も判定し、どの包みも先頭の option（`--shell` の値を含む）の後ろの語か字面の1語の文字列を判定して、強い方を取る。
- **GraphQL の mutation は止めない。** `gh api graphql` の書き込みは、gh の資格情報の権限の範囲に任せる。
- **壊れた settings.json は、そのファイルの規則をすべて落とす**（実測。警告だけで続く）。手で編集せず、`make agent-rules-apply` が生成し、`make agent-rules-check` がずれを落とす。
- **argv の先頭が字面で決まらないコマンド**（`$TOOL apply`）は、道具が分からないので判定しない。
- **確認を端末からだけ読む `setup-` の書き込みの入口は、端末の判定に頼る。** 端末の判定は人が居ることの証明ではなく、`script` や expect で pty を割り当てた起動は判定を通る。止まることを保証するのは、端末を持たない素の Bash で起動したときまでである。make の入口が、名指した確認つきの入口を呼ぶことは生成が照らすが、その入口の関数が確認より前に書かないことは、関数ごとのテストに頼る。
- **`find` の `-exec`・`-execdir`・`-ok`・`-okdir` の中身は判定しない。** `rtk find . -exec terraform apply \;` も素の `find -exec` も、guard は包みとして読まず、規則なしになる。
- **rtk の allow の `rtk git diff`・`rtk git log` は、`--output=<file>` で作業ツリーにファイルを書ける。** 作業ツリーの中の書き込みで git で戻せるので、allow に残す（実装の判断（レビューで承認、2026-12-25））。
- **Codex には command-guard が無い。** Codex の rules は argv の先頭からの字句の一致だけで判定し、後ろへ置いた option・前へ置いた代入・包みを見ない（`.codex/README.md` の残るリスク）。

## rtk

rtk はシェルの出力を縮めて文脈を節約する道具で、版は `mise.toml` が pin する（ADR-0501 決定33 の但し書き）。
使ってよい形と、原文で読むものは AGENTS.md の *使うコマンド* が持つ。Codex は rtk を使わない（`.codex/rules/rtk.rules`）。
`Makefile`・`.makefiles/`・`.github/`・`docker/`・`docker-compose.yaml`・`.lefthook.yaml`・`scripts/` の追跡された
ファイル（Markdown と、検査の表そのものを持つ `scripts/toolchain/versions/agenttools*.go` を除く）に rtk が現れないことは、`make versions-check`（`scripts/toolchain/versions` の `agent-check`）が
確かめる。

**rtk は所有者が先に入れる。** `mise install` が入れる。入っていない手元でエージェントが `rtk` を打つと、mise の
shim が自動で入れ、`mise.lock` を書き直して `.mise/` を作るので、自動の導入に任せない。

### ホームの hook を入れない

`rtk init -g` は、エージェントが打つコマンドを自動で rtk へ書き換える hook をホームの設定に置く。この
リポジトリで作業するエージェントの手元には入れない（AGENTS.md の *使うコマンド*）。理由は3つある。

- **書き換えが黙って起きる。** 検査の所見・件数・plan を、行を落としうる出力で読んだことに気づけない
- **pin が効かない。** hook は `PATH` の rtk を引くので、`mise.toml` の版と別の版が走りうる
- **チェックアウトに入らない。** hook とその除外の一覧はホームに在り、リポジトリから揃えられない
