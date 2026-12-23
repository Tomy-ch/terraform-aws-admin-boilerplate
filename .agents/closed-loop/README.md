# closed-loop

エージェントの作業の観測の循環（[ADR-0703](../../docs/adr/0703-closed-loop-feedback.md)）の設定です。決定は ADR が、送出の本体は [`scripts/closed-loop`](../../scripts/closed-loop/main.go) と [`scripts/lib/closedloop`](../../scripts/lib/closedloop/window.go) が持ちます。

`config.json` の欄:

| 欄 | 意味 |
| --- | --- |
| `marks` | スキルと post-commit が打刻してよい段の名前の閉じた一覧（決定7）。Feedback Issue の本文の段の並びもこの順 |
| `rules` | 分類の規則。件数 `signal`（`toolFailures`・`interrupts`）が `min` 以上の窓に `label` を付ける。label は `feedback/` で始まる |

送り先に `rules` の label が無ければ、その label を付けずに送ります。`feedback` の label が無ければ何も送りません（決定16）。label を作るのは人です。

打刻と送出の待ちは、その worktree の `tmp/closed-loop/` に在ります（決定8）。送る予定の本文は `make closed-loop-report` で見られます。
