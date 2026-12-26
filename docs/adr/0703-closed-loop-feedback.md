# ADR-0703: Close the loop of observing agent work in the repository's own issue tracker

- Status: Accepted
- Date: 2026-12-23
- Scope: repository-wide
- Related: ADR-0401, ADR-0501, ADR-0602, ADR-0701, ADR-0702

## Context

This repository assumes that agents carry out implementation, review and the creation of Pull Requests, and holds skills, rules and tools (`.claude/`, `.codex/`, `AGENTS.md`, `.makefiles/`) for that. Changes that fix them come in often. On the other hand, the failures and human interventions that occur during the work remain only in notes each person keeps by hand. There is no means to measure whether the same failure repeated, or whether it stopped after the fix. A fix can be made, but there is no ground for saying it is fixed.

A prior implementation (outside this repository) observed the following failures.

- Counting by session, one session spans several branches, and one piece of work is counted as several, and several as one. The same happens when automatic compaction or a child session for having a model read the conversation is used as the boundary.
- Running dispatches in parallel produced 21 issues from two pieces of work.
- Sending from the exit hook makes exit wait on the network.
- The path that put a verbatim excerpt of the conversation into the issue when summarization failed exposed credentials on a public surface (2 out of about 4,000 user utterances).

This repository is public, and its issue tracker is also a public surface. Terraform state and plans, account identifiers and local paths can appear in the conversation and in tool output (ADR-0602 decision 13).

Also, this repository is copied and used by its users. The findings of work at the copy (downstream) are for fixing that downstream's skills and rules, and are not collected as material for improving this repository (upstream).

## Decision

### The loop

1. Agent work is observed as the following loop. The span of a piece of work is stamped locally. After the span closes, fixed facts are counted and sent to that repository's issue tracker as a Feedback Issue. They are aggregated weekly per category. A human decides what to fix, fixes it, and closes the Issue. Only an Issue closed as completed is measured. 14 days after that close, whether an Issue of the same category was created within those 14 days is measured. A recurrence after the 14 days is shown separately. The recurrence side does not look at why an Issue was closed.
2. A human decides what to fix and when to close an Issue. No stage of the loop automatically rewrites skills, rules, settings or Issues.

### Windows

3. The unit of observation is the "window". A window corresponds to one piece of work and is not made to coincide with a session.
4. A window opens at SessionStart. Manual compaction and clear switch the window. Automatic compaction continues the same window. SessionEnd closes the window. A closed window is not reopened, and a resume after the close opens a new window. This keeps the sent Issue and the window's content from disagreeing. If the session ended without SessionEnd and its window is still open, a resume continues that window.
5. Subagents and child sessions an agent starts (including another agent's CLI) do not open, switch or close a window.
6. A window identifier has a form that contains no run of 12 or more digits.
7. Skills and the git post-commit hook stamp the times of work stages (plan approval, start of implementation, commit, start of review, creation of the Pull Request, merge) into the open window of the session that runs them. If that session has no open window, nothing is stamped. The stamp names are a closed list.

### Locations

8. Stamps, the dispatch queue (buffer), the dispatch index and the lock are placed in one location per clone, `closed-loop/` under git's common directory (`git rev-parse --git-common-dir`), and windows are separated by session. An agent may start in one checkout and work in another, and with a location per checkout the stamps of that work do not reach its window. They are not tracked by git. Deleting a worktree does not lose unsent windows. In an environment that cannot write to the common directory (an agent's sandbox), stamps are held in that checkout's `tmp/closed-loop/staged/`, and the next hook or dispatch in the same checkout that can write moves them. Deleting the worktree before that loses the held stamps. What is lost is only measurements.
9. The classification rules and the list of stamp names (settings) are placed in `.agents/closed-loop/` and tracked by git.
10. The findings themselves (data) are placed in the issue tracker. They are not accumulated inside the repository.
11. The core of aggregation and dispatch is written in Go in `scripts/agent/closed-loop/`. It is not put in ADR-0702's areas (it is neither a check nor an apply of the repository's structure), but it follows decision 6 of the same (Go) and decisions 13-17 (check discipline and tests). The shell called from hooks and post-commit is thin and only starts the core.

### Dispatch

12. Dispatch is done in the background at the next SessionStart after the window closes. It does not send at SessionEnd.
13. Dispatch has a lock and a per-window dispatch index. Even when started concurrently, only one Issue is created from one window. A window already dispatched is not sent. A window whose dispatch failed remains unsent and is carried over to the next run.
14. The destination is determined only from that checkout's `origin`. The destination repository name or URL is written neither in code nor in settings. If there is no `origin`, or it does not resolve as a GitHub repository, nothing is sent.
15. Downstream findings are closed in the downstream issue tracker and are not collected upstream. There is no path that sends upstream.
16. If the destination has no `feedback` label, nothing is sent and the window remains unsent. A human creates the label.
17. If `gh` is absent or not authenticated, nothing is sent and the window remains unsent. Neither is treated as a failure.

### Public-surface constraints

18. The body and labels of a Feedback Issue carry only aggregated counts, categories, the kind of agent, times (when the window opened and closed, and the seconds between stages), and references (window identifiers, commit SHAs, Issue and Pull Request numbers, skill names, stamp names).
19. The following are not carried: the text of memory, conversation and tool output and quotations from them, file paths, account information (identifiers, ARNs, profile names, user names), and runs of 12 or more digits.
20. The title is `[feedback] <window identifier>`. The body is one identifying line and one fenced block whose info string is `yaml closed-loop`, and the block's keys are in snake_case. The line of a value that could not be observed is omitted, which keeps it apart from 0. The dispatch tool builds the body only from lines of fixed forms, and before sending confirms that every line of the body matches those forms. If even one line does not match, it does not send. It is not written as searching for and dropping forbidden things (it is written in the allowing form).
21. There is no path that has a model read the conversation (local reading, summarization in CI), and no path that substitutes a verbatim excerpt.

### Weekly

22. The weekly aggregation only reads the feedback Issues of `origin`, and outputs the result to the workflow's Job Summary. It does not rewrite Issues or labels. It does not use a model for aggregation.
23. The weekly aggregation is not included in the required checks. The correctness of the aggregation code is guarded by the Go tests in `scripts/` (a required check).

### Boundaries

24. A failure at any stage of the loop does not stop terraform runs, commits or agent work. Hooks and post-commit always exit 0. The post-commit stamp is not a check, so it does not fall under ADR-0702 decision 19 (do not create checks that hold only in hooks).
25. The loop's machinery is kept in copies as well. In a copy, by decisions 14 and 15, it closes in that copy's issue tracker.

## Alternatives considered

### Option A: Use the session as the unit

The identifier the hook receives can be used as it is, and the implementation is small. But a session does not coincide with a piece of work (the first item of Context). When one piece of work is counted as several, re-measuring recurrence measures how sessions are cut, not the number of pieces of work.

### Option B: Send at SessionEnd

It can send right after closing, and the wait is short. But exit waits on the network, and a `gh` failure looks like an exit failure. Sending in the background at the next SessionStart avoids both.

### Option C: Have a model summarize the conversation and also classify it

Classification accuracy may improve. But it cannot be guaranteed by machine that no verbatim text mixes into the summary before it goes to a public surface, and the fallback path for a failed summary exposed credentials (the fourth item of Context). Summarizing in CI means placing credentials and a token in CI, adding an AI dependency separate from the infrastructure's required path. With only counts, categories and references, the body can be built from lines of fixed forms only.

### Option D: Collect findings upstream

The upstream can choose improvements from the findings of many users. But the content of downstream work goes out to the public surface of the upstream (a third party), and information leaves the users' consent and control. Downstream skills and rules are for the downstream to fix, not material for upstream improvement.

### Option E: Write it in TypeScript, as the prior implementation does

More can be copied. But as with ADR-0702 Option A, the language runtimes of this repository's operations substrate increase, and the aggregation tests take a path separate from the Go tests.

### Option F: Add it to the targets of ADR-0702 decision 1

The decisions can be gathered in one ADR. But ADR-0702's areas are the checks and applies of the repository's own structure, CI, pinning and protection, and observing work is none of these. Widening the targets would let "may be included in the required checks" of decision 5 of the same be read as applying to observation too.

### Evaluation

| Axis | Option A: session | Option B: SessionEnd | Option C: model summary | Option D: collect upstream | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | Medium | Medium | Low (verbatim text and credentials can leak) | Low (downstream information goes to a third party) | High (fixed-form lines only) |
| Testability | Low (counting depends on how sessions are cut) | Medium | Low (output is not deterministic) | Medium | High |
| Contract Clarity | Low | Medium | Low | Low | High |
| Scope Control | Medium | Medium | Low (AI dependency in CI) | Low | High |
| Maintainability | Medium | Medium | Low | Medium | Medium (rewritten in Go) |

## What is deliberately given up

- Reading the causes of failures from the content of the conversation. Findings are only counts, categories and references, and the person who reads the Issue reads the causes from the local conversation
- Accuracy of automatic classification. Categories are assigned by fixed rules, and a human reassigns them
- Collecting the findings of many users upstream to choose improvements
- Stamps still held in a worktree when it is deleted (decision 8)
- Counting work continued by a resume after the close as one window. It is split into two windows (decision 4)
- Stamps of commits made outside an agent's session
- The convenience of using the session identifier as the window as it is

## Guarantee scope

- Guaranteed: the body of a Feedback Issue consists only of lines of fixed forms, and contains no quotations, paths, account information or numbers of 12 or more digits (decisions 18-20). At most one Issue is created from one window (decision 13). The destination is only `origin` (decisions 14 and 15). A failure of the loop does not stop terraform runs or commits (decision 24)
- Not guaranteed: that classification is correct. A human reassigns it in triage
- Not guaranteed: that no stamp is missed. If a skill's procedure is skipped, stage times are missing. Missing values are sent as missing (their lines are omitted) and are not filled in
- Not guaranteed: that the content of the work cannot be inferred from reference numbers or skill names. Only references that may be public are allowed by name
- Not guaranteed: that the weekly aggregation runs every week. It is not a required check

## Verification

- Tests of `scripts/agent/closed-loop`: building the body does not produce, from inputs containing quotations, paths, account information or 12-digit numbers, lines containing them. A body containing even one line that does not match the fixed forms is not sent (decisions 18-20)
- Same: even when two dispatches are started concurrently, only one Issue is created from one window. A window already dispatched is not sent. A failed window remains unsent and is sent on the next run (decision 13)
- Same: the destination is determined from `origin`, and if `origin` is another repository, it sends only to that repository. If there is no `origin` or it does not resolve, nothing is sent. It holds no upstream repository name (decisions 14 and 15)
- Same: if the destination has no `feedback` label, nothing is sent and the window remains unsent. If `gh` is absent or not authenticated, nothing is sent and it does not end in failure (decisions 16 and 17)
- Same: manual compaction and clear switch the window, and automatic compaction continues the same window. A resume after the close opens a new window, and a resume of a window still open continues it. SessionStart of subagents and child sessions does not open or switch a window (decisions 4 and 5)
- Same: a window identifier contains no run of 12 or more digits (decision 6). A stamp name outside the closed list is not stamped. The stamps of two sessions running in the same clone do not go into each other's windows (decision 7)
- Same: a window opened in one checkout receives the stamps of the same session from another checkout of the same clone. When the common directory cannot be written, stamps are held in the checkout, and move to the window once it can be written (decision 8)
- Same: the weekly aggregation outputs counts per category, recurrence in the same category within 14 days of a close as completed, and recurrence after that. A close not yet 14 days old is not judged. A recurrence is counted regardless of why it was closed (decision 1). It builds no call that rewrites Issues (decision 22)
- Same: the stamp entry point and the dispatch entry point exit 0 even when the core fails (decision 24)
- Static Analysis: `scripts/agent/closed-loop` has tests (ADR-0702 decision 16. `make test-mapping`)
- Review: decision 2 (no automatic rewriting) and decision 21 (no model reads the conversation) are review points for Pull Requests that change the loop's machinery

## Consequences

- `.claude/settings.json` and `.codex/hooks.json` gain SessionStart, PreCompact and SessionEnd hooks, and `.lefthook.yaml` gains post-commit.
- The procedures of the skills that stamp (impl-issue, impl-review, submit-pr) gain one stamp line.
- Creating the `feedback` label and the category labels at the destination becomes a human step. If they are not created, nothing is sent.
- A weekly workflow is added, and the egress declaration needs the GitHub API destination.

## Conditions for revisiting

- When Issues keep coming whose fixed-form lines alone are not enough to decide what to fix (consider a form that handles body text together with a human check before publication)
- When cases keep coming where the window boundary disagrees with the work (automatic compaction, resume after the close, detection of child sessions)
- When the operation moves to not making the issue tracker public
- When the weekly aggregation shows recurrence but no fixing changes follow (the loop is not closed)
