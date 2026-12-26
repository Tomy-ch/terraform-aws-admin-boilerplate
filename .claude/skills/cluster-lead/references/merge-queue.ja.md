> このファイルは `merge-queue.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# merge の列（統括）

`/cluster-lead` §4 の詳細である。merge の規則そのもの（検証が失敗した PR を merge しない）は `AGENTS.md` *Git 規約* が持つ。
ここに書くのは、複数の PR を統括がまとめて流すときの手順である。リポジトリの検査の呼び方は `local.md` *検査と負荷*、昇格は
`local.md` *昇格* が名指すファイルにある（`local.md` は `.claude/skills/cluster-bootstrap/references/local.md`）。

統括は、この手順を自動にする補助のスクリプトをリポジトリの外（自分の worktree の `tmp/` の下など）に持ってよい。
スクリプトに頼るときも、下の照らしを落とさない。

## 1. 「merge 可」を列に入れる前の照らし

worker の「merge 可」が届く前に、自動の merge を仕掛けない。CI が緑になった後に、レビューの指摘が届くことがあるからである。届いた報告も、
信じて列に入れない。読み直す。

```sh
gh pr view <PR> --json headRefOid,headRefName,mergeStateStatus,baseRefName,body,closingIssuesReferences,isDraft,mergeable
gh pr checks <PR> --json name,state,link
```

- **head の SHA が報告と一致する。** 違えば worker が後から push している。新しい head で報告し直させる。
- **base が活きたリリース線である**（線を返す命令は `local.md` *名前*）。違えば列に入れない。次の線を切った直後に古い線へ残った
  PR は、`local.md` *昇格* が述べるとおりに付け替える。その節が付け替えを所有者に残すか、何も述べていなければ、所有者に
  上げる。それ以外の base も所有者に上げる。その PR は、base を名指した答えが
  あるときだけ、別の列に入れる。その列では、§2.2 と §2.3 を、活きたリリース線の代わりにその base で行う。検査に渡す値も同じである。昇格の PR は、この項に当てない。
- **CI は取り直した一覧で読む。** 緑の数え方（取り消した sibling の run の扱いを含む）は `/cluster-worker` §3 が持つ。
- **宣言の必須がその PR で報告されている。** PR の base が古いと、その後に足された検査が走っていない。いまの線で
  宣言された検査の名前（`local.md` *検査と負荷*）と、PR の check の名前を突き合わせる。path で選ばれずに skip されたものと、
  存在しないものを分ける。欠けていれば worker にリリース線を取り込ませる。
- **PR を閉じて開き直しても、merge ref は古い base のままのことがある**（`gh run rerun --failed` も同じ SHA）。base の
  側の直しを当てにするなら、取り込んだ新しい head を push させ、job のログの checkout の行
  （`Merge <head> into <いまの線の head>`）で確かめる。開き直しは run の無い head に CI を起動するためだけに使う。
- **レビューの記録。** 本文に impl と test のレビューの記録（範囲・モデル・所見の扱い）が分かれてある。2つの
  それぞれが `/cluster-worker` §5 の条件を満たすことを確かめる。省いたものは
  「省略と見積もり」の節の形でだけ受ける（`/cluster-worker` §5）。最後のレビューの後に足した commit（CI の直し、取り込みの
  解き方を含む）がレビューされている。取り込みや衝突の解消で機能・テストの意味を変える直しを積んでいたら、その直しだけを
  レビューに掛けさせてから merge する。記録が無ければ列に入れない。merge 済みで記録が無いものは事後レビューに回す。
- **自動の PR（Dependabot など）には、その記録を書き「merge 可」を送る worker がいない。** 統括がその head の差分を全部読み、「省略と見積もり」を
  見出しにした PR のコメントに記録を書く。head の SHA、何が変わったか、何を確かめたか、省いたスキルのそれぞれ、理由、見積もりを
  書く。本文は自動の側が書き直すことがあるので、残る写しはコメントである。`AGENTS.md` が本文への記録を求める所では、本文にも
  同じ記録を書き、merge の前に、残っていることと、その編集で CI が起動したなら緑であることを確かめる。厳しい規則 *Choice of reviews* が有効なら、その §3 をここにも当てる。コメントがレビューの記録と「merge 可」の報告の代わりになるのは、次がすべて成り立つときだけである。この節のほかの項は、そのまま当てる。
  - PR と、その commit のすべてが、自動のものである。次の命令は `Bot` とその名前、続けて commit ごとの作者・committer・署名の確かめを出す。
    順に、同じ bot、`web-flow` かその bot、`true` である。それ以外が出たら、その PR を先に両方のレビューに掛ける。

    ```sh
    gh api "repos/{owner}/{repo}/pulls/<PR>" --jq '"\(.user.type) \(.user.login)"'
    gh api --paginate "repos/{owner}/{repo}/pulls/<PR>/commits" --jq '.[] | "\(.author.login) \(.committer.login) \(.commit.verification.verified)"'
    ```

  - 変更が、`/cluster-worker` §5 の意味で小さい。それ以外では、レビューを省く前に所有者に訊くと `AGENTS.md` *レビューの段取り* が
    決めている。統括が読んだ結果を添えて訊き、PR とその head を名指した答えがあるときだけ列に入れる。答えが無ければ、worker に
    両方のレビューを掛けさせる。
  - head が、読んだときのままである。自動の側が PR を作り直したら、読み直して記録を書き直す。
- **PR の bot のコメントを読む。** 道具は所見を check でなくコメントにだけ出すことがある（`local.md` *検査と負荷*）。
- **公開の文面**（`/cluster-worker` §7）。決定の出どころの字面
  （`.claude/skills/cluster-lead/references/decisions-and-owner.md` §2）。
- **状態の読み違いを避ける。**
  - worker の PR は、統括が merge のために ready にするまで（§2.3）draft である。draft かどうかは `isDraft` で読む。draft は、検査の実行中は BLOCKED、緑になると CLEAN と
    出ることがある。BLOCKED だけでは理由は分からないので、検査・取り消された run の行・足りない承認を1つずつ見る。
    draft であることだけを理由に PR を返さない。draft は検査と衝突の有無で判断し、ready にした後で状態を読み直す
    （§2.3）。
  - 承認を待っている PR は、承認が無いと CLEAN にならない。待つことのある PR と承認者は、`local.md` *名前* が挙げる。
    待っていたら、検査を通してから、その承認者に頼む。ready にした後で分かったときも同じである。統括が代わりに承認しない。
  - **ruleset がスレッドの解決を求めるとき、未解決のレビューのスレッドが在ると、検査が全部緑でも PR は BLOCKED のままになりうる。**
    次の命令は、未解決のスレッドの ID を1行ずつ出す。無いと言えるのは、何も出さず exit 0 で終わったときだけである。1件でも在れば
    worker に返し、worker がスレッドごとに返事をして解決にする。

    ```sh
    Q='query($owner:String!,$repo:String!,$pr:Int!,$endCursor:String){repository(owner:$owner,name:$repo){pullRequest(number:$pr){reviewThreads(first:100,after:$endCursor){pageInfo{hasNextPage endCursor} nodes{id isResolved}}}}}'
    gh api graphql --paginate -F owner='{owner}' -F repo='{repo}' -F pr=<PR> -f query="$Q" --jq '.data.repository.pullRequest.reviewThreads.nodes[] | select(.isResolved | not) | .id'
    ```

  - push の直後の `mergeStateStatus` は UNKNOWN を返すことがある。間を置いて読み直す。

## 2. 列を流す

### 2.1 昇格が走っていないか

昇格の最中に線へ merge すると、走っている昇格が止まることがある。**merge の前に、昇格が走っていないかを見る**（見方は
`local.md` *昇格* が名指す）。走っていれば merge 可を受け取って並べるだけにし、昇格の終わりを待つ。

### 2.2 重ねた木で掛ける

1本ずつ取り込み直して CI を待つと、本数分の CI の待ちが直列に積もる。代わりに、列の PR を手元で重ねて、組み合わせで
壊れるものを merge の前に見つける。

1. 活きたリリース線の先頭から、使い捨ての木（統括の worktree の下の detached の worktree か、clone）を作る。
   次の段でその木に merge するので、自分の git のデータを持たない写しは使えない。
   この木から push しない。
2. 列の PR の head を順に merge する。衝突した PR は列から外し、worker に取り込みを頼む。**理由が何でも、列から PR を
   抜いたら、その後に merge すると本文に書いた PR も抜き、残りだけで重ねた木を作り直す** —— 依存する PR が単独でも
   検査を通ることがあり、検査では順の誤りが見つからない。
3. 重ねた木で、`local.md` *重ねた木で走らせる検査* が挙げる検査をすべて掛ける。GitHub の `pull/<N>/merge` は古い base のままの
   ことがあるので、照らす木には使わない。
4. **判定は終了コードで読む。** 出力をファイルに落とし、rc を見てから merge へ進む。`check | tail -2 && merge` の形は、
   pipefail が無いと tail の終了コードを見るので、落ちても merge が走る。

### 2.3 続けて merge する

- **merge のたびに、その前に、線に自分の検証が在れば、終わった run のうち最後の結果を読む（取り消された run は除く）。** 赤い間は、その直しだけを merge する。赤い線は昇格を止め、次の merge が何を壊したかも
  隠すからである。
- 取り込み直しなしで続けて merge する。ruleset が最新の base を求めない（`local.md` *名前*）間に限る。CI が終わっていない PR は待ち、fail か
  衝突した PR は飛ばして worker に返す。衝突は `mergeable` の CONFLICTING で読む。draft が CLEAN・UNSTABLE か
  どうかは、ready にした後（下）でだけ判定する。その時点でどちらでもない PR も、飛ばして返す。ただし、承認だけを待つ PR は承認者に頼み（§1）、
  取り消された sibling の run は統括が扱う（`/cluster-lead` §4）。
- **ruleset が最新の base を求めるときは、1本ずつ merge する。** 1本 merge するたびに、次の PR は base より遅れる。遅れている PR には、
  最初の1本でも
  `差し戻し（base の取り込み）` と返す。worker が base を取り込み、CI を待って、新しい head を報告し、その PR はもう一度 §1 を通る。
  重ねた木は、この場合も先に作る値打ちがある。一緒に入れると壊れる PR が、待つ前に分かる。
- **前の merge の後に、リポジトリ設定や environment が一時的に変えられていたら**、この merge の前に `local.md` *環境* の
  確かめを行う。
- **merge の直前に PR を読み直し、照らした head に固定して merge する。** `--match-head-commit` が固定するのは head だけで、
  照らした後の base の付け替えは止めない。merge の方式は merge である（それを許す ruleset は
  `local.md` *名前*）。

  ```sh
  gh pr view <PR> --json headRefOid,headRefName,baseRefName,isDraft
  ```

  head、head のブランチ名、base を §1 で読んだものと比べる。3つとも一致したときだけ、draft を ready にし（draft でない PR
  では飛ばす）、状態を読み直す。

  ```sh
  gh pr ready <PR>
  gh pr view <PR> --json headRefOid,mergeStateStatus
  ```

  `gh pr ready` の直後は UNKNOWN のことがあるので、数秒置いて読み直す。CLEAN か UNSTABLE なら、merge を別のコマンドとして打つ。

  ```sh
  gh pr merge <PR> --merge --match-head-commit <照らした SHA>
  ```

  - base か head のブランチ名が照らしたときと違えば、新しい base が別のリリース線でも §1 に戻す。重ねた木は、前の base で
    作ったものである。
  - `headRefOid` が動いていれば、新しい head で worker に報告し直させる。
  - ready にした後で merge できなければ、draft に戻して（`gh pr ready <PR> --undo`）から worker に返す。
    承認だけを待つ PR は ready のまま置き、承認の後、merge の直前の読み直しからやり直す。
- **リリース線宛ての PR の検査の起動の条件に `ready_for_review` を足さない。** merge の直前に draft を ready にするたびに、
  すべての検査が走り直し、終わるまで merge が止まる。
- **同じ宣言の隣り合う行を消す PR どうしは、必ず衝突する。** 同じ束に入れない。1本を merge し、次の PR の worker に線を
  取り込ませてから、その PR を merge する。
- 先に merge した PR と衝突して DIRTY になった PR は、worker に取り込みを頼み、次の束に入れる。
- GitHub の GraphQL の一時的な失敗で飛んだ PR は、次の束に入れ直す。
- 別の PR の merge を前提にする PR は、本文の順に従って後ろに置く。新しい決定で順の縛りの理由が消えたら、順を見直す。

## 3. merge の後

- **issue を閉じるのは統括である**（`/cluster-bootstrap` §2 の `/impl-issue` の締めくくりの行）。閉じるキーワードが効くのは、
  base が既定のブランチのときだけである。merge の後に issue の状態を読み、merge 可の報告の判定が完了で、まだ開いていれば
  completed で閉じて根拠をコメントする。判定が一部・保留なら閉じない。引き継ぎのコメントは、merge を知らされた worker が書く。
- 傘の issue や後続の作業が残る issue が、件名の `Fix: #N` や commit の本文の `Closes #N` で閉じてしまったら、開き直して
  コメントする。
- 合図の台帳を照らし、merge したらすぐ、渡した worker に `merge 済` を返す。worker はその返事で merge の時刻を打刻し、
  worktree の片付けを始める。次の担当を同じ worktree で続けるかも、その返事に書く。報告を受けたら、worktree を外す（`/cluster-bootstrap` §4）。
  昇格の結果は別に知らせる。

## 4. 待ちの仕掛け

背景のコマンドで merge や昇格の終わりを待つときの落とし穴である。シェルそのものの癖は
`.claude/skills/cluster-worker/references/shell.md` が持つ。

- **待ちは1本の直列にする。** 待ちを別の待ちのコマンド行の引数に結び付けない。並べ替えるときは、後ろの待ちを先に全部
  止めてから起動し直す。止める前に、その待ちがもう merge していないかを `gh pr view --json state` で確かめる。
- `pgrep -f` で照らす名前を、待ちのコマンド行そのものに書かない。自分に当たり、条件が成り立たないまま待ち続ける。照らす
  名前はスクリプトのファイルの中にだけ置き、PR の状態は `gh pr view --json state` で見る。
- 背景の Bash の中で `&` を使わない。仕掛けが切り離され、終わりの知らせが来ない。
- CI を待つ仕掛けは head の SHA で止める。push で head が動いたら、新しい head で立て直す。
