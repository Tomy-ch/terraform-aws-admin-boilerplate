# closed-loop

Configuration for the observation loop of agent work ([ADR-0703](../../docs/adr/0703-closed-loop-feedback.md)). The decisions are owned by the ADR, and the sending itself by [`scripts/agent/closed-loop`](../../scripts/agent/closed-loop/main.go) and [`scripts/lib/closedloop`](../../scripts/lib/closedloop/window.go).

Fields of `config.json`:

| Field | Meaning |
| --- | --- |
| `marks` | Closed list of the stage names that skills and post-commit may stamp (decision 7). The order of stages in a Feedback Issue body also follows this order |
| `rules` | Classification rules. A window whose count `signal` (`toolFailures`, `interrupts`) is `min` or more gets `label`. A label starts with `feedback/` |

If the destination does not have a `rules` label, the issue is sent without that label. If the destination does not have the `feedback` label, nothing is sent (decision 16). Humans create labels.

Stamps and the send queue are in one location per clone, `closed-loop/` under `git rev-parse --git-common-dir` (decision 8). `make closed-loop-report` shows every window there: whether it was sent, the seconds between its stages, and findings such as a window that was never closed or stamps out of order. `make closed-loop-send-dry` shows the destination, candidate labels, title and body that the next send would create, without starting `gh`. It does not look at the destination, so it cannot tell whether a label exists there or whether a window whose send stopped partway already has its Issue. Stamps still held in a checkout are not in it.

The title of a Feedback Issue is `[feedback] <window identifier>`, and its body is one identifying line and one fenced block marked `yaml closed-loop` (decision 20). Keys of the block:

| Key | Meaning |
| --- | --- |
| `window_id`, `client` | The window identifier, and the agent (`claude` or `codex`) |
| `opened_at`, `closed_at` | When the window opened and closed, in epoch seconds |
| `prompts`, `tool_calls`, `tool_failures`, `interrupts` | Counts from the transcript. When it could not be counted (always for Codex), the lines are omitted, so a missing line is not 0 |
| `phases` | The seconds between neighbouring stages that have a stamp, from `openedAt` through `marks` in order to `closedAt`. A stage uses its first stamp. Every time is cut to whole seconds before the difference is taken. `sec` is negative when stamps are out of order; they are not re-sorted, so that the disorder stays visible |

A stage stamp goes into the open window of the session that runs it, from any checkout of the clone. The session is read from the environment variable the agent passes to commands (`CODEX_SESSION_ID`, `CODEX_THREAD_ID`, `CLAUDE_CODE_SESSION_ID`, the first that is set), so a commit made outside an agent stamps nothing. Inside a sandbox that cannot write to the clone's location, the stamp is held in the checkout's `tmp/closed-loop/staged/` until the next hook or send in the same checkout moves it. Each held stamp records the absolute path of its checkout, so when `tmp/` points to a place shared with another repository, only this checkout's stamps are moved. A stamp that cannot be read, or that does not say where it was made, is kept and reported by that hook or in `send.log`; delete it by hand once you have looked at it. The path stays on the machine and is never put in an Issue. If the window is sent before its held stamps are moved, for example from another checkout, the Issue lacks those stamps.

The weekly aggregation (`make closed-loop-weekly`) covers a period of completed days, cut in JST with both ends included. Without a period it takes the most recently completed Monday to Sunday, so any run in the 7 days from the day after that Sunday covers the same period, even if it starts late. To aggregate an older week, name its Sunday with `TO=`. `FROM=` and `TO=` (`YYYY-MM-DD`) set the period: `FROM=` alone runs to the day before the run, and `TO=` alone takes the 7 days ending that day. A last day that is not completed, or a reversed period, makes it fail. Every number is as of the end of the period: an Issue created later is left out, and one closed later counts as open. Labels and reopening are the exception: they are read as they are when the aggregation runs.

For each close as completed at least 14 days old, it counts whether an Issue of the same classification was created within those 14 days and, in a separate column, after them. A close less than 14 days old is counted as not judgeable yet. An Issue closed for another reason (not planned, duplicate) was not fixed, so its own close is not measured and is only counted in its own column. The recurrence side does not look at the reason: an Issue created within the 14 days counts as a recurrence however it was closed. A closed Issue whose reason is unknown makes the aggregation fail. Only the last close of each Issue is considered (an earlier close before a reopen and re-close is not counted). `feedback/` labels not in the configuration's `rules` are grouped as "classification not in the configuration", and label names are not output.
