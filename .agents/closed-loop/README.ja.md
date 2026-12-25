> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# closed-loop

エージェントの作業の観測の循環（[ADR-0703](../../docs/adr/0703-closed-loop-feedback.md)）の設定です。決定は ADR が、送出の本体は [`scripts/agent/closed-loop`](../../scripts/agent/closed-loop/main.go) と [`scripts/lib/closedloop`](../../scripts/lib/closedloop/window.go) が持ちます。

`config.json` の欄:

| 欄 | 意味 |
| --- | --- |
| `marks` | スキルと post-commit が打刻してよい段の名前の閉じた一覧（決定7）。Feedback Issue の本文の段の並びもこの順 |
| `rules` | 分類の規則。件数 `signal`（`toolFailures`・`interrupts`）が `min` 以上の窓に `label` を付ける。label は `feedback/` で始まる |

送り先に `rules` の label が無ければ、その label を付けずに送ります。`feedback` の label が無ければ何も送りません（決定16）。label を作るのは人です。

打刻と送出の待ちは、clone に1つの置き場（`git rev-parse --git-common-dir` の下の `closed-loop/`）に在ります（決定8）。`make closed-loop-report` は、そこに在るすべての窓について、送ったか、段の間の秒数、所見（閉じていない窓や、前後した打刻など）を出します。`make closed-loop-send-dry` は、次の送出が作る予定の宛先と label の候補と題と本文を、`gh` を起動せずに出します。送り先を見ないので、label が送り先に在るかと、送出が途中で止まった窓の Issue が既に在るかは分かりません。checkout に一時的に置いたままの打刻は、そこに入りません。

Feedback Issue の題は `[feedback] <窓の識別子>` で、本文は識別の1行と、`yaml closed-loop` の印の付いた囲み1つです（決定20）。囲みのキー:

| キー | 意味 |
| --- | --- |
| `window_id`、`client` | 窓の識別子と、エージェント（`claude` か `codex`） |
| `opened_at`、`closed_at` | 窓を開いた時刻と閉じた時刻。epoch 秒 |
| `prompts`、`tool_calls`、`tool_failures`、`interrupts` | transcript から数えた件数。数えられなかったとき（Codex はいつも）は行ごと省くので、行が無いことは 0 ではない |
| `phases` | 打刻のある隣り合う段の間の秒数。`openedAt` から `marks` の並びを経て `closedAt` まで。段の時刻は最初の打刻。どの時刻も秒に切り捨ててから差を取る。打刻が前後していれば `sec` は負になる。前後が見えるよう、並べ直さない |

段の打刻は、同じ clone のどの checkout から打っても、それを動かしている session の開いた窓に入ります。session は、エージェントがコマンドに渡す環境変数（`CODEX_SESSION_ID`・`CODEX_THREAD_ID`・`CLAUDE_CODE_SESSION_ID` のうち、先に在るもの）から読むので、エージェントの外で行った commit は何も打刻しません。clone の置き場に書けない sandbox の中では、打刻を checkout の `tmp/closed-loop/staged/` に一時的に置き、同じ checkout の次の hook か送出が移します。置いた打刻には checkout の絶対パスを書くので、`tmp/` が別のリポジトリと同じ場所を指していても、移すのはこの checkout の打刻だけです。読めない打刻と、置いた場所の書かれていない打刻は、消さずに残し、その hook か `send.log` で知らせます。中を見てから手で消してください。パスは手元にだけ残り、Issue には出ません。別の checkout から送るなどして、移す前に窓が送られれば、その打刻は Issue に載りません。

週次の集計（`make closed-loop-weekly`）の対象は、完了した日だけの期間です。日は JST で切り、両端を含みます。期間を指定しなければ、直近に完了した月曜から日曜を対象にするので、その日曜の翌日から7日間の実行は、遅れて始まっても同じ期間を集計します。もっと前の週を集計するには、`TO=` でその週の日曜を指定します。期間は `FROM=` と `TO=`（`YYYY-MM-DD`）で指定します。`FROM=` だけなら実行の前日まで、`TO=` だけならその日を含む7日間です。最終日が完了していないか、期間が逆転していれば失敗します。どの数も期間の終わりの時点のものです。後に作られた Issue は除き、後に閉じた Issue は開いているものとして数えます。ただし label と開き直しは、集計したときの姿で読みます。

完了で閉じてから14日が経った close ごとに、同じ分類の Issue がその14日の間に作られたかを数え、その後に作られたかを別の列に数えます。閉じてから14日が経たない close は、まだ判定できないものとして数えます。ほかの理由（対応しない・重複）で閉じた Issue は直した物ではないので、その close は測らず、専用の列に件数だけを出します。再発の側は閉じた理由を見ません。14日の間に作られた Issue は、どう閉じられていても再発に数えます。閉じた理由が分からない Issue があれば、集計は失敗します。close は Issue ごとの最後の close だけを見ます（開き直して閉じ直した前の close は数えません）。設定の `rules` に無い `feedback/` の label は「設定に無い分類」にまとめ、label の名前は出しません。
