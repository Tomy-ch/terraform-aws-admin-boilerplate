> このファイルは `git-pr.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# git と PR（worker）

`/cluster-worker` §2・§3 の詳細である。禁止（force push・rebase・amend の後の push・保護ブランチの checkout）は
`AGENTS.md` *Git 規約* が持つ。リポジトリの検査と hook の呼び方は `local.md` *検査と負荷* にある
（`local.md` は `.claude/skills/cluster-bootstrap/references/local.md`）。

## 1. branch と worktree

- branch は今の origin のリリース線（`local.md` *名前*）から切る。待機していた古い branch は、使う前に
  リリース線を取り込み直す。
- 同じ worktree で続きの PR を切るときは、上流を保護ブランチにしない。

  ```sh
  git switch --no-track -c <新しい branch> "origin/<線>"
  git push -u origin <新しい branch>
  ```

- worktree を作り直すと、`tmp/` の前の回のレビューの記録を失う。要るなら先に写す。
- worktree の隔離の下では、別の worktree へ cd する複合の git コマンドや `git worktree add` が止められる。
  EnterWorktree の path で木を移ってから単発のコマンドに分けて打つか、隔離を抜けて（ExitWorktree の keep）から
  `git worktree add -b <branch> <path> origin/<線>` → `git branch --unset-upstream` と打つ。
- 要る線だけを fetch する。
- worktree を `rsync` などで写すと、`.git` は gitdir を指す1行のファイルなので、写しの中の git 操作が**元の
  worktree の index** を書き換える。写すときは `.git` を外す（git が要るなら写しで `git init`）。木の写しが要る
  確かめは `git archive HEAD | tar -x -C <置き場>` で作る。

## 2. commit

- **commit で hook を走らせるかは、`local.md` *検査と負荷* が決める。** merge commit も同じである。commit に `--no-verify` を
  付けるのは、その節がそう述べるときだけである。何も書いていなければ、`--no-verify` を付けずに commit する。クラスタでは、`/commit` の最後に
  検証の段が在っても走らせない（`/cluster-worker` §6）。単独の窓では `/commit` の手順に従う。どれも push（§3）には及ばない。
- **件名の prefix の直後に issue 番号を置かない。** `Fix: #N` は閉じるキーワードとして読まれ、既定のブランチへの
  merge で issue が閉じる。番号は後ろへ回す（「Fix: …の…（#N）」）。commit の本文にも `Closes #N` を書かず、
  `Refs #N` にする。閉じるのは PR 本文の `Closes` だけ。
- リリース線を取り込む merge commit は、既定の件名のまま（`git commit --no-edit`）。`Merge: …` の
  ような自作の件名は commit message の検査が型として落とす。merge の中の追加の直しは、本文に書くか型つきの別の commit に。
- **`git mv` は移しを index に積み、素の `git commit` は index の全部を取る。** 移しを積んだまま別のパスを `git add` して
  commit すると、移しもその commit に入る。パスで区切るときは `git commit -- <paths>` を使い、移しはその commit の
  直前に積む。
- commit の本文に誤りを書いても amend しない。正しい事実を PR 本文に書く。
- 未 push の branch に入れてはいけない値（秘密の形の値、抑止を要る形）が入ったら、同じ base から新しい branch を
  切り、`git restore --source=<古い> -- <paths>` か `git cherry-pick -n` で役割ごとに積み直す。`git restore` が変えるのは
  作業ツリーだけなので、直後に `git add -- <paths>` を打つ。打たないと、古い branch で新しく足したファイルが、エラーも無く
  commit から漏れる。古い方を消す前に、
  `git diff <古い> <新しい>` が空なことと、古い branch が origin に無いことを確かめる。全履歴の秘密の走査は
  ローカルの全 ref を読むので、古い branch が残る限り0件にならない。
- **ビルドの成果物を commit しない。** `-o` の無い `go build` は、いまのディレクトリに binary を残す。出力は `tmp/` の下に
  書く。commit ごとに `git show --stat` を見る。binary が紛れたら、後の commit で消しても履歴に残り、amend は禁止である。
  前の項のとおり、binary を一度も含まない新しい branch で積み直す（このとき `git diff <古い> <新しい>` に binary だけが
  出るのはよい）。古い branch を push 済みなら、新しい branch から PR を開き、古い PR を閉じる。

## 3. push

- push は `git push -u origin <branch>` を、`local.md` *検査と負荷* の hook の設定を付けて打つ。
- **push の hook を手元で走らせるか、CI に任せるかも、その節が決める。** CI に任せるときは、push の hook が持つ秘密の検査の
  すべてを、push のたびに先に手で走らせ、終了コードで読み、命令ごとの結果を報告に書く。その検査はその節が挙げる。1つも無いか、hook が持つものより少なければ、push せずに統括へ知らせる。どの設定でも、秘密の検査を通さずに push しない。
- **push の前にリリース線を取り込み、PR ができたら `mergeable` を確かめる**（`/submit-pr` が開いた後と、その後の push の
  たび）。base と衝突している PR では `pull_request` の
  workflow が起動せず、check の一覧は0件のままになる —— 「まだ待っている」のではない。
  `gh pr view <PR> --json mergeable,mergeStateStatus` で読む。CONFLICTING なら取り込んで（§6）push し直す。
- **pre-push が落ちたら、打ち直す前にログを残す。** `lefthook run pre-push > <scratchpad>/pre-push.log 2>&1` を
  打ち、どの段が落ちたかを読んでから打ち直す。理由が分からないまま通すと、検査を飛ばしたのと見分けがつかない。
  hook を手元で走らせるなら、報告に `--no-verify` も `LEFTHOOK=0` も付けていないことと、ログのパスを書く。
- `local.md` *環境* が挙げるもので落ちたら、統括に知らせる。
- リモートの branch を消すときは、`local.md` *作業場所* に従う。

## 4. PR の本文

- 日本語。`.github/pull_request_template.md` に従う（`/submit-pr`）。公開の文面の走査は `/cluster-worker` §7。
- **その常設の答え（`/cluster-bootstrap` §2）が在るクラスタでは、PR を draft で開く**（`gh pr create --draft`）。CI は draft でもほかの PR と同じに走る。自分で ready に
  しない。統括が merge の直前にする。昇格の PR は統括が持ち、draft にしない。
- **閉じる issue は本文に `Closes #N` を書く。** 書かないと merge しても閉じない。キーワードが効くのは base が
  既定のブランチのときだけで、既定でない base では Development の手動の紐付けと merge の後の手動の close が要る。
  紐付けは `gh pr view <PR> --json closingIssuesReferences` で照らす。
- 決定の出どころは決まった字面で書く（`.claude/skills/cluster-lead/references/decisions-and-owner.md` §2）。
- エージェントの設定ファイル（`.claude/`・`.codex/`）に1行でも触れたら、「下した決定」に、触れた行と振る舞いを
  変えないことを書く。
- 別の PR の merge が前提の PR は、本文の頭に「#N の merge の後に merge します」と書き、merge 可の報告にも順を
  添える。前提の節が base に無いという指摘は、merge の順で解けるなら直さず、理由を本文に書く。
- 宛先が付け替わったら、本文の宛先の行と前提の記述を直す。
- **push せずに本文だけ直すときは、いまの本文を取ってから直す。** 手元の下書きから戻すと、後から書かれたものを
  消す。

  ```sh
  gh pr view <PR> --json body -q .body > <scratchpad>/body.md
  gh pr edit <PR> --body-file <scratchpad>/body.md
  ```

- **push の直後に、PR の題や本文を編集しない。** 編集でも PR の検査が起動することがあり、新しい head の run が2本できて片方が
  取り消され、gate が取り消された側を見て赤になることがある。push の前に直すか、検査が終わってから
  1回にまとめて直す。赤になったら、取り消された sibling の run の規則（`/cluster-worker` §3）に従う。直した後は
  新しい run が緑になってから merge 可を送る。
- `gh pr view` も `gh issue view` も `--comments` と `--json` を同時に使えない。コメントは `--json comments` で読む。

## 5. CI を追う

- CI の判定の読み方は `/cluster-worker` §3。
- 落ちたら失敗した step のログを読む。全体のログを引かない。
  - 進行中の run の失敗を早く読むには job 単位で引く（`gh run view --log-failed` は run の完了まで読めない）。

    ```sh
    gh api repos/<owner>/<repo>/actions/jobs/<id>/logs --allow-escape-sequences | sed 's/\x1b\[[0-9;]*m//g' | rg '<語>'
    ```

  - step ごとの conclusion を先に `gh api repos/<owner>/<repo>/actions/jobs/<id>` で見てから引く。
- 同じ SHA の取り消された run が gate に赤を残したら、手で走らせ直さず、取り消された sibling の run の規則
  （`/cluster-worker` §3）で判定する。
- 一時的な失敗（runner の準備の失敗、道具の取得の「error sending request」、Go のテストの揺らぎ）は、
  `gh run rerun <run> --failed` で通るかを見てから原因を調べる。
- skip は path で選ばれなかった検査である。差分が触る検査が pass かを名指しで確かめて報告する。
- CI を待つ背景の仕掛けは head の SHA で止める。push のたびに新しい head で立て直す。

## 6. リリース線の取り込み

- 取り込む線は、その PR の base である（`gh pr view <PR> --json baseRefName`）。PR がまだ無ければ、これから開く PR の
  base（活きたリリース線か、所有者が答えた base）である。
- 取り込みは merge で（rebase しない）。衝突は `/resolve-merge` で解く。生成物は手で直さず、作り直す。
- 束の中で先の PR と衝突して DIRTY になったら、統括から取り込みを頼まれる。
- 新しいリリース線へ宛先を付け替えた後は、`origin/<新しい線>` を merge で取り込む。宛先を変えただけでは merge ref
  は古い base のまま。`local.md` *昇格* がこの場面に挙げる検査が緑なのを確かめてから merge 可を出し直す。
- 隣り合う段落を相手と自分がそれぞれ消していて衝突したら、両方を消して空行を1つにそろえ、どちらの字面も
  残っていないことを `rg` で確かめる。
- `AGENTS.md` の同じ項を相手の PR も書き換えていたら、リリース線側の新しい字面を採り、自分の意図だけを当て直す。
- merge の途中で自分の直しを別の commit に分けたいときに、`git restore --staged` で外さない（取り込んだ側の
  そのファイルの内容が merge の commit から抜ける）。merge は解消だけで commit し、直しは後に足す。
- 長い1行の表が衝突したら、`git checkout --conflict=diff3` で三者の版を出し（使えなければ `git show :1:<path>`・`:2:<path>`・`:3:<path>` で
  書き出す。どれかが無ければ、片方がファイルを足したか消したので、`/resolve-merge` に任せる）、句読点で区切って `git merge-file`
  に掛けると機械で解けることが多い。区切りの印に NUL を使わない（binary と見なされる）。
- 生成したファイルや解決の結果のファイルが衝突したら、`local.md` *作り直すファイル* に従う。
- 取り込んだ新しい入口やテストが、自分の PR が外したもの（宣言の欄・fixture・address）を読んでいないかを、
  衝突が無くても `rg` で探す。
- 「相手の PR が消すので merge の順で解く」とした行は、取り込んだ後に消えたことと、置き換わった節が自分の
  前提に頼っていないことを確かめ、本文の記述を事実に直す。
- 衝突の解消や取り込みで機能・テストの意味を変える直しを積んだら、merge 可の前にその直しだけをレビューに掛ける。

## 7. 片付け

- クラスタでの worktree の片付けは `/cluster-worker` §10。
- `/submit-pr` の後は、`local.md` *片付けに足す段* がそこに挙げる段を行う。
- ADR の字面の承認より先に実装の commit を積んでしまったら（`/cluster-worker` §2 の後の段落に反する）、base から新しい branch を切り、承認済みの ADR の
  commit を先頭に置いてから実装の commit を cherry-pick する。古い branch は統括の了承を得てから消す。

## 8. gh の落とし穴

- `gh run list --workflow X` は既定のブランチに X が無いと 404。`--branch` は fork の PR の head の名前にも当たる
  ので event で絞る。照会先は `GH_REPO` と set-default に従うので、origin を名指すなら `-R`。
- `gh api --paginate` は頁ごとの JSON を続けて出す。total_count と ID の重複で読み切ったかを照らし、1頁目だけで
  「無い」と言わない。
- `gh ... --jq` の `env.X` は export した変数しか読めない。
- `gh release view <無いタグ>` の stderr はちょうど「release not found」。`gh api --include` は 4xx でも stdout の
  1行目に状態行を出す。
- Dependabot の PR が、`local.md` *作り直すファイル* が Dependabot について書いた落ち方をしたら、それに従う。
- push で承認が外れるなら（`local.md` *名前*）、Dependabot の PR に push すると所有者の承認も外れるので、merge 可に
  その旨を添える。
