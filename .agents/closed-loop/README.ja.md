> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# closed-loop

エージェントの作業の観測の循環（[ADR-0703](../../docs/adr/0703-closed-loop-feedback.md)）の設定です。決定は ADR が、送出の本体は [`scripts/agent/closed-loop`](../../scripts/agent/closed-loop/main.go) と [`scripts/lib/closedloop`](../../scripts/lib/closedloop/window.go) が持ちます。

`config.json` の欄:

| 欄 | 意味 |
| --- | --- |
| `marks` | スキルと post-commit が打刻してよい段の名前の閉じた一覧（決定7）。Feedback Issue の本文の段の並びもこの順 |
| `rules` | 分類の規則。件数 `signal`（`toolFailures`・`interrupts`）が `min` 以上の窓に `label` を付ける。label は `feedback/` で始まる |

送り先に `rules` の label が無ければ、その label を付けずに送ります。`feedback` の label が無ければ何も送りません（決定16）。label を作るのは人です。

打刻と送出の待ちは、その worktree の `tmp/closed-loop/` に在ります（決定8）。送る予定の本文は `make closed-loop-report` で見られます。

段の打刻は、その worktree のいまの窓（最後に開いた窓）に入ります。同じ worktree で2つの session を並べて走らせると、片方のスキルや commit の打刻がもう片方の窓に入ることがあります。窓ごとの打刻を正しく分けたいときは、session ごとに worktree を分けてください。

週次の集計（`make closed-loop-weekly`）の対象は、完了した日だけの期間です。日は JST で切り、両端を含みます。期間を指定しなければ、直近に完了した月曜から日曜を対象にするので、その日曜の翌日から7日間の実行は、遅れて始まっても同じ期間を集計します。もっと前の週を集計するには、`TO=` でその週の日曜を指定します。期間は `FROM=` と `TO=`（`YYYY-MM-DD`）で指定します。`FROM=` だけなら実行の前日まで、`TO=` だけならその日を含む7日間です。最終日が完了していないか、期間が逆転していれば失敗します。どの数も期間の終わりの時点のものです。後に作られた Issue は除き、後に閉じた Issue は開いているものとして数えます。ただし label と開き直しは、集計したときの姿で読みます。

完了で閉じてから14日が経った close ごとに、同じ分類の Issue がその14日の間に作られたかを数え、その後に作られたかを別の列に数えます。閉じてから14日が経たない close は、まだ判定できないものとして数えます。ほかの理由（対応しない・重複）で閉じた Issue は直した物ではないので、その close は測らず、専用の列に件数だけを出します。再発の側は閉じた理由を見ません。14日の間に作られた Issue は、どう閉じられていても再発に数えます。閉じた理由が分からない Issue があれば、集計は失敗します。close は Issue ごとの最後の close だけを見ます（開き直して閉じ直した前の close は数えません）。設定の `rules` に無い `feedback/` の label は「設定に無い分類」にまとめ、label の名前は出しません。
