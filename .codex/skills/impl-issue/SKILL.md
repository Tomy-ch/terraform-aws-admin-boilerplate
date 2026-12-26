---
name: impl-issue
description: >-
  Drive an accepted issue from a release branch through an approved plan, implementation, reviews and a human-performed merge. Use for an issue URL or number (「この issue やって」) or to resume that run. Use the review skills for an existing diff.
---

# Impl Issue

Arguments: `<issue-url-or-number> [--review-mode=all|harmful|issues] [--issue-mode=search|file] [--flow=record-on-tripwire|halt-on-tripwire] [--plan=full|draft-review|single]`

Semi-automatic issue → PR pipeline. The machine handles progression, bookkeeping, and detection; the
human keeps every judgment call. A long autonomous run stops being a black box because each departure
from the approved plan surfaces when it happens rather than at the end.

The commands live here so a run is reproducible from this file alone. Detail that drives itself stays
behind pointers: `make help` (the list of targets that exist), `scripts/README.md` (what each tool of the
operations tooling solves), and `$repo-ops` (known symptoms and their remedies).

## When to Use

- The user hands over an issue URL / number and wants it taken to a merged PR.
- The user asks to resume a run that stopped at a decision point.

Do NOT use it for a change with no issue behind it (`$commit` + `$submit-pr` directly), for reviewing an
existing diff (`$impl-review` / `$test-review` / `$settle-comments`), or for authoring the skills
themselves.

## Contract

| | |
| --- | --- |
| **Owns** | Driving the issue → merged PR pipeline, reconciling the approved plan against what was built, and mechanically detecting the moments that need human judgment |
| **Never** | Filling in an undecided design on its own / the implementation judgment itself (the delegates own it) |
| **Starts when** | An accepted issue is handed over |
| **Stops when** | Only at the 5 places in the table below. It stops nowhere else, and records its calls in a PR comment |

## Stopping — the complete list

Where this pipeline stops is a specification, not a judgment. It stops here and nowhere else:

| # | Where | What is decided |
| --- | --- | --- |
| 1 | Step 0 | The four modes in two consecutive exchanges, before anything else |
| 2 | Step 3 | Approval of the written plan |
| 3 | Step 4 | A trip-wire whose row says halt |
| 4 | Step 7 | Which of the two peer review skills to run, each with its estimated return |
| 5 | Step 8 | What to do when a gate fails, and the merge itself |

**A stop is the end of a turn, not a question.** Read as "asking the user something", the list is
easy to satisfy while breaking it: the failure that actually happens asks nothing. A phase completes,
a progress report is the natural thing to write, and the report ends the turn — no approval was
requested, so the prohibition below never fires, yet the run is over and the rest of the work is back
with the user. Apply the list to turn endings, not only to questions.

Reports are how a long run stays legible; letting one be the last thing in the turn is the failure.
Write it, then keep working in the same turn. 「続けます」 and 「次は〜します」 are evidence of this bug
rather than a plan — you can only write them because you already know the next step, which means
nothing is blocking you. Do that step instead of announcing it.

**Being blocked is not stopping.** A turn also ends where the run has handed off to something outside
itself — CI, a background command, a delegated agent — and nothing independent of that handoff is
left to do. Nobody was asked to decide anything there, and what resumes the run is the notification
rather than an answer; the Merge step is built on exactly this, which is why it waits through a
background command instead of a foreground loop. The test is whether a decision about the work is
sitting with the user: if one is, it is a stop and belongs to the five rows; if none is, the wait is
a block, and the turn ends only when nothing is left that does not wait on the same thing.

Three moments look like stopping points and are not. Each is where an unlisted stop otherwise creeps
in:

- **A phase boundary.** The Step 3 approval covers Steps 4–9, because the plan enumerates the whole
  run and that is what was approved. A phase ending is not an event — and neither is a seam, where
  the run writes its record, recommends compacting, and continues; the PR seam asks first, but what
  it asks about is not the work.
- **A subagent's completion notification.** Reviews and audits fan out; a report arriving is where
  work resumes, not where it pauses.
- **A mode settled in Step 0.** That is spent authority. Re-confirming a fix which review mode already
  authorized asks the user to approve the same thing twice.

Asked one at a time, a stop always looks cheap while its cost is diffuse, so "ask" wins every
individual judgment. That is why the list above is closed rather than advisory.

## What this skill does NOT do

It holds no implementation judgment. It never decides which design to adopt, whether a reviewer is
right, or whether a finding deserves an issue. It routes those to the user and records the answer.

| Work | Owner |
| --- | --- |
| Commit splitting and execution | `$commit` |
| Push + PR create/update | `$submit-pr` |
| Review of the change itself | `$impl-review` |
| Review of the tests | `$test-review` |
| The comment stock of the touched declarations | `$settle-comments`, unconditionally at the end of Step 4 |
| The implementation itself | you, following the approved plan |

The two review skills are peers: neither invokes the other, and each is asked for separately (Step 7).
`$settle-comments` is not among them — it runs unconditionally at the end of Step 4.

## AI Modification Scope

`AGENTS.md` *What you may change* limits the default to `usecases/` / `modules/` / `env/` / `docs/` (excluding
the bodies of Accepted ADRs), and puts the repository-root configuration files, `.github/` and `LICENSE` on the
"do not touch without an instruction" side.
**Invoking this skill is that instruction** (`AGENTS.md` *Instruction by invoking a skill*) —
the issue decides the surface, and an issue about CI, tools, images or documents is never solvable inside
the four default areas.

The relaxation is bounded, and the bound is the plan:

- The Step 3 plan's **Files to touch** section is the permitted surface. A sensitive path outside the
  four default areas must appear there **before** it is edited — named explicitly, not implied by a
  glob.
- Say so when presenting the plan, so the user approves the sensitive paths knowingly rather than
  discovering them in the diff.
- Reaching a sensitive path the plan does not list halts under either flow mode (trip-wire 1′,
  Step 4). Ask; do not widen the surface and report it afterwards.

**What stays protected even while this skill runs** (do not touch it, whatever the issue asks for):

- `AGENTS.md` / `LICENSE`
- **The bodies of Accepted ADRs** (changing one is a stop point; ADR-0001 decision 2 owns the form of the change)
- Generated artifacts — terraform-docs generated regions, `.terraform.lock.hcl`, tfautomv output, and the
  regions that `make egress-apply` / `pin-actions-apply` / `pin-images-apply` / `versions-apply` write.
  **Regenerating through a make target is fine. Editing by hand is the violation** (*Trip-wires* 4)

## Step 0 — Confirm four modes

Ask about run policy first, then planning cost. The two exchanges form one stopping point.

Defaults are marked; the user's choice always wins.

### First call — run policy

**Review mode** — what happens to a review finding.

| Mode | Confirmed finding | Everything else |
| --- | --- | --- |
| `all` | Apply, even if the change is large | — |
| `harmful` *(default)* | Apply only what is clearly harmful within the change's scope | Route to issue mode |
| `issues` | Apply nothing | Route to issue mode |

**Issue mode** — how an unrelated finding becomes tracked.

| Mode | Behavior |
| --- | --- |
| `search` *(default)* | Search existing issues first; on a duplicate, comment there instead of filing |
| `file` | File without searching |

`issues` × `file` produces the most new issues of any combination. Before executing it, show the count
and confirm — a review easily yields a dozen findings, and a dozen new issues is itself noise.

**Flow mode** — what a trip-wire does. The names carry their trigger because this mode governs
trip-wires only; it is not a posture for the run, and it reaches none of the other four stopping
points.

| Mode | Behavior |
| --- | --- |
| `record-on-tripwire` *(default)* | Record the call and continue; surface every recorded call in one PR comment at the end |
| `halt-on-tripwire` | Stop at that trip-wire and ask |

**Neither mode reaches the trip-wires marked halt in Step 4.** Those are architecture, domain and
policy decisions, which `AGENTS.md` keeps behind a human gate unconditionally. The mode decides only
what happens at the remaining rows: `record-on-tripwire` continues and records them,
`halt-on-tripwire` asks about them too — worth picking when the user is present and wants scope
growth surfaced as it happens rather than at the end.

### Second call — plan mode

Confirm the planning budget.

**Plan mode** — how much the planning phase spends. Step 3 has three stages; this decides which of
them run. **Every mode satisfies Step 3's invariant** (the plan is seen by a model that is not the
implementer's) — that is not what is being traded away here. What varies is how many passes the plan
gets, and how many of those land on a frontier tier.

| Mode | Stages | Cost |
| --- | --- | --- |
| `full` *(default)* | 3a + 3b + 3c | Three passes — the drafter's, plus two more on a top tier |
| `draft-review` | 3b + 3c | Two passes; the framing stage is skipped |
| `single` | 3b only, drafted by a model from a different family than the implementer's | One pass |

**Say what the mode costs when you ask, not just what it does.** This is the one mode whose price is
paid every run regardless of the issue's size, so a default that is never priced is a default that
gets paid by accident. A one-line documentation fix and a cross-layer feature do not deserve the same
planning budget, and the user is the only one who knows which this is before Step 3 has read anything.

Recommend `full` when the issue spans layers, changes a contract, or names a design decision;
`draft-review` when the shape is already settled and only the details need working out; `single` when
the change is small enough that the plan is a formality — and say which one you are recommending and
why, rather than presenting three unpriced options.

## The run record — where "record the call" writes to

This pipeline is told to record things: a trip-wire it continued past, a gate it skipped, a reviewer
finding it rejected, a judgment it deferred. Step 9 owes all of them to a PR comment at the end.

**They go in a file, appended as they happen** — beside the plan, under the gitignored `tmp/`, named
for the issue. Not into the conversation.
Before the first entry, confirm that `tmp/` is a real directory inside the worktree and not a
symlink (3b — Research and draft explains why).

A long run outlives its own context. Whatever is only remembered gets summarized away somewhere in
the middle, and the failure is silent in both directions: Step 9 still writes a confident PR comment,
and nothing in it says an entry went missing. A file is also what makes the run resumable — a session
that picks this up later can recover which modes were settled and what has fired since, which no
amount of inspecting the branch will tell it.

Append one line per event, each carrying what happened and what was decided:

| Written at | Entry |
| --- | --- |
| Step 0 | the four settled modes |
| Step 3 | the plan file's path, and whether 3a / 3c ran; the model each stage ran on, its family, failures, timeouts and retries |
| Step 4 | every trip-wire that fired — its number, what triggered it, and the call taken |
| Step 6 | every gate that did not run, and why |
| Step 7 | every finding rejected, or fixed differently than proposed, with the reason |
| Step 8 | what runtime verification covered, and what it did not |

Write the entry when the event happens, not in a batch at the end — a batch is exactly the thing a
compaction eats. Step 9 then builds its comment by reading this file, never by recalling the run.

## Seams — where compacting is cheap

Two points in the run carry almost nothing forward, because everything that matters is already on
disk. They are worth naming, because compaction that happens on its own lands wherever the window
happens to fill, which is routinely mid-implementation.

| Seam | Everything downstream needs | Where it already lives |
| --- | --- | --- |
| After Step 5 (implementation reconciled) | the approved plan, the diff, the calls taken so far | the plan file, `git diff`, the run record |
| After the PR is opened (Step 8, before runtime verification and while CI runs) | the PR, the branch, the calls taken so far | GitHub, `git`, the run record |

At either seam: **write the run record first, then recommend compacting, then keep going.** Recommend
it rather than merely mentioning it — a seam that announces an option nobody acts on saves nothing,
and the record has already made everything downstream recoverable, so there is no case for holding
context here.

**At the PR seam, ask.** Everything after it — `terraform plan` output, gate run logs, CI
logs — is the heaviest reading left in the run, so this is where compacting pays most and where an
unread notice costs most. The one exception is a run under standing full delegation with the user
away: there, announce it and continue, because a question nobody is present to answer stalls the run
at the moment it was told to finish on its own.

The Step 5 seam recommends without asking. It sits in front of work the run can get on with, so
blocking there buys nothing the PR seam does not already buy better.

**Neither seam is a stopping point, and the list stays at five.** That list enumerates where a
decision about the *work* is the user's to make; compaction decides nothing about the work and the run
proceeds either way. Asking at the PR seam does halt progress until it is answered — say so when the
run is unattended rather than treating the halt as free.

The implementation phase is the one that cannot be delegated to a subagent, so it is where a window
actually fills; the planning stages and the reviews already run as subagents and their windows never
reach this one. That asymmetry is why the seams sit where they do.

## Step 1 — Kickoff

```bash
printf '\033]0;%s\007' "<issue-number>-<slug>"   # label the window so parallel runs stay distinguishable
gh issue view <n> --json number,title,body,labels,state,comments
```

**Compare the issue against the actual base before writing anything.** An issue body is a snapshot of
the repo as it was when someone wrote it; line numbers, "X does not exist yet", and "Y has no consumer"
go stale. Verify each factual claim against the base you are about to branch from.

Then prepare a kickoff comment recording branch name, base commit, isolation method, and — most
importantly — **every discrepancy found above**. Posting it marks the issue as taken and gets the
corrections to the user while they are still cheap.

**Before posting, run the secret scan over the file that holds the comment body.** The discrepancies can
contain values copied from the working tree or from logs. An issue comment is public the moment it is
posted, so use only the command in *Pre-send scan* of
`.claude/skills/impl-review/references/codex-run.md` §5.
Replace `'<RUN_DIR>/prompt.md'` with the comment body file, and run it without `<files-to-read>` and
`<diff-file>`. On a detection, redact the values and scan again; once the exit code is 0, post the file
that passed the scan. When the scan itself fails, for example because `gitleaks` is unavailable, do not post.

```bash
gh issue comment <n> --body-file <file>
```

## Step 2 — Secure the environment

Do this before any code is touched, so nothing lands in a shared checkout. Which half applies depends
on whether the branch exists yet — cutting and resuming are different operations, and running the
former against a branch that already carries work loses that work.

### Cut the working branch

Follow CODEX.md for where to work.

```bash
# 1. 活きたリリース線を origin の実状態から解決する。
BASE=$(make -s base-branch)
test -n "$BASE" || { echo "ベースブランチを解決できませんでした"; exit 1; }

# 2. 古いローカル参照ではなく、いまの origin から切る。
git fetch origin "$BASE"
git switch -c feature/<n>-<slug> "origin/$BASE"
```

`make base-branch` reads the actual state of `origin`. **Use nothing else** — the local
`refs/remotes/origin/HEAD` is fixed at clone time and not updated by `git fetch`, GitHub's default
branch stays on the previous release line, and the harness's "Main branch" line reports the same
stale symref. **All three answer without a warning**, so a branch cut from a base one generation old
looks correct until a file everyone assumes exists turns out to be missing.

There is one pitfall here (`$repo-ops` §2).

- **`git switch -c … origin/release/*` sets the new branch's upstream to a protected branch.**
  A bare `git push` with no arguments in that state goes to the protected branch. Always make the
  first push explicit with `git push -u origin <branch>`.

If the user's instruction names a release version other than the resolved line, **ask before cutting**
— an intentional backport target is the one case the resolver cannot know.

### When the branch already exists

The work has started. Observe and report. **Do not redo it.**

**Read the run record before anything else.** The branch shows how far the work got, but not
**what was decided about it** — the settled modes, the trip-wires that fired and the gates that were
skipped exist only in that file. Resuming without reading it starts with an empty decision history,
and all of it drops out of the Step 9 comment.

Every command below only reads.

```bash
git rev-parse --abbrev-ref HEAD
git status --porcelain
git log --oneline "origin/$(make -s base-branch)..HEAD"
gh pr view --json number,state,url 2>/dev/null || echo 'PR: なし'
```

## Step 3 — Plan, then wait

**The invariant: the plan is seen by a model from a different family than the implementer's.** The three stages below
are one default way of satisfying it, not the rule — read the rule off the session's own model rather
than off a model name written here.

No later gate re-opens the plan: `$impl-review` / `$test-review` both take the finished
change as their subject, so whether the plan solves the issue at all is checked here or nowhere.
Drafting it well and drafting it unbiased are different jobs, so they run as separate stages. **The
three add no stopping point** — the approval at the end is the same single wait.

| Stage | Runs on | Produces | Runs in |
| --- | --- | --- | --- |
| 3a Framing | a tier at or near the top, on a family that is not the implementer's | the questions the plan must answer — nothing else | `full` |
| 3b Research and draft | the strongest tier available for research and drafting, as a subagent | the plan file | every mode |
| 3c Plan review | the same model as 3a; in `single`, the invariant is carried by 3b instead | findings, appended to the plan file as their own section | `full`, `draft-review` |

**Resolve model families and tiers from the available models at runtime.** Under `single`, 3b's model must be a family that is not the implementer's, because it is then
the only pass the plan gets.

If no model can carry a stage that needs a different family, record that stage as not run, and do not
proceed until one can be arranged.

### 3a — Framing

Hand it the issue body, the Step 1 issue-vs-base discrepancies, and the paths you have already read.

**It returns open questions, not answers.** It has read almost nothing of the repository at this
point, so anything it asserts is a generality — and a generality handed to a stronger drafter anchors
rather than widens. Ask it what must be decided and where a plan of this shape usually misses
something. Refuse a draft plan, a recommendation, or a
direction if it returns one.

### 3b — Research and draft

Run it as a subagent, so the research happens in a window that carries none of the orchestrator's
accumulated framing. Give it the issue, your Step 1 corrections, the paths you have already read, and
3a's questions. Tell it to verify your summary rather than trust it.

It owes an answer to **every** 3a question — either how it decided, or that the question does not
apply here.

The plan is a written artifact, not a chat message, because Step 5 compares against it mechanically.
Write it under the gitignored `tmp/`, a real directory inside the worktree. Do not make `tmp/` a symlink
to a directory outside the worktree. Writing outside the Codex sandbox requires approval and stops an
unattended run. It must contain:

| Section | Why it is required |
| --- | --- |
| Files to touch | Step 5 diffs this against `git diff --name-only` |
| Per-step deliverables | Lets a partially-finished run be resumed or handed over |
| Chosen options **and rejected ones, with reasons** | Trip-wire 2 fires when a rejected option is later adopted |
| Gate table | Fixes at plan time whether runtime verification is required, so it cannot be quietly dropped |
| Official check (only for a plan that creates or changes an AWS resource) | The sources checked against ([ADR-0206](../../../docs/adr/0206-official-implementations-as-reference.md) decision 3), the findings against the Security Hub controls, and what was adopted and not adopted with the reasons (decisions 5, 7 and 8 of the same). A control not followed is shown at plan approval as the stop point of [ADR-0207](../../../docs/adr/0207-default-value-policy.md) decision 11. `AGENTS.md` lists this check as a rule with no gate, so without a section in the plan the check silently drops out |

### 3c — Plan review

`single` has no 3c. Under `full` and `draft-review`, whether it is required is decided by who carried the
3b drafting and the write to the plan file.

- **When a model of the implementer's family drafted 3b**, no model of another family has seen the plan
  yet, so **3c is required**.
- **When a model of another family drafted 3b and its output was copied into the plan without
  summarizing or filtering**, the invariant is satisfied, but the copy did not verify the draft, so
  **3c is required**.
- **3c is optional only when a drafter of another family wrote the plan file itself.** Run 3c when the
  change is large enough to be worth a second read, and skip it when it is not.

In the 3c of a run where a drafter of another family had its output copied into the plan without
summarizing or filtering, add **the lens of reading the draft as unverified** to 3c's instructions. Have
it open the working branch's tree and check for assertions of unconfirmed facts (argument names, make
targets, ADR and decision numbers, the contents of existing files) and mistaken paths (paths that do not
exist, paths of another use case or worktree).

Append its findings to the plan file as their own section and **present them beside the plan, not
folded into it** — a reviewer that silently rewrote the plan would hide the disagreement at the moment
the user is being asked to approve it. The user arbitrates each finding at the approval below.

Give each stage, read-only, only the tree, issue and plan it needs. Do not pass other work records or credentials. The output is in Japanese, carries the stage and the model, and the questions, draft and findings are recorded in the plan without summarizing. Record an empty output, a malformed output, a failure or a timeout, and retry on a model that meets the same conditions.

### Then wait

Present the plan and **wait for approval. Do not implement before it.**

**That approval covers Steps 4–9.** The plan enumerates the whole run, so no phase inside it needs
approving again; the run continues to the next stopping point on its own.

Record the time when the user approves the plan.

```bash
make -s closed-loop-mark NAME=planApprovedAt >/dev/null 2>&1 || true   # 窓に段を打刻する（ADR-0703 決定7）。失敗しても止めない
```

## Step 4 — Implement, watching five trip-wires

The plan is approved and implementation begins — the boundary between deciding and building, which
only this skill knows:

```bash
make -s closed-loop-mark NAME=implStartedAt >/dev/null 2>&1 || true   # 窓に段を打刻する（ADR-0703 決定7）。失敗しても止めない
```

Follow the approved plan. These triggers are deliberately mechanical — relying on you to *notice* that
a decision was significant is exactly how drift goes unreported.

| # | Trip-wire | Default | Why |
| --- | --- | --- | --- |
| 1 | Touching a file not in the plan, **inside the four default areas** (`usecases/` / `modules/` / `env/` / `docs/`) | Record | The surface grew, but within what `AGENTS.md` already allows |
| 1′ | The same **outside them** (repository-root configuration files, `.github/`, `scripts/`, `.makefiles/`, `docker/`) | **Halt** | The plan is the permitted surface. Widening it is the human's call |
| 2 | Adopting an option the plan rejected, or a third option | **Halt** | The rejection had a reason. Overturning it silently throws that reason away |
| 3 | A lint / CI failure rooted in a **design rule** | **Halt** | It is not formatting. Satisfying it changes the design |
| 4 | Rejecting a reviewer's finding, or fixing it differently than proposed, **when it concerns design, safety (security included) or the public contract, or when you cannot tell whether it does** | **Halt** | Even a correct finding can come with a harmful proposed fix. That call is not one person's |
| 4′ | The same for any other finding | Record | Write the reason for each one in the PR body, where a reader can overturn it |
| 5 | Skipping a gate | Record | Step 6 already requires writing it in the PR |
| **6** | **Hitting any of the `AGENTS.md` *Trip-wires*** | **Halt** | Stop the work whatever the judgment says. **Continuing is itself the error** |

Row 6 points to eight items: depending on an external Terraform module, creating a Generic Escape Hatch,
weakening a safe-side setting, editing a generated artifact, two sources that claim authority
disagreeing, a document about to state a claim with no means of checking it, rewriting history or acting
on a protected branch, and applying directly to a real environment.
**Flow mode does not relax this** — `AGENTS.md` says so.

**The implementation is not finished until the comment pass has run.** Write the code bare, then invoke
`$settle-comments` over the declarations this change touched. `AGENTS.md` puts it here rather than in
Step 7 because the judgment only works once generation has stopped, and it is **unconditional** — its
return is not estimated and the user is not asked whether to run it. Its own questions still apply:
pass the scope (the touched declarations) and the apply mode so it does not re-ask what this run has
already settled.

**Halt rows halt under either flow mode** — they are the human gate `AGENTS.md` places on architecture,
domain and policy decisions. When one fires, present the situation with your recommendation.
`halt-on-tripwire` extends that treatment to the Record rows; `record-on-tripwire` appends them to
the run record and continues, and Step 9 surfaces every recorded call in one PR comment — built by
reading that file, not by recalling the run.

### When generated artifacts are involved

This repository has no codegen. What it has instead are **declaration → generated target** pairs, each
with an `apply` and a `check`.

```bash
make ai-versions-apply    # mise.toml       → scripts/go.mod / docker/tools/Dockerfile
make ai-egress-apply      # .github/egress.toml → workflow の bullfrog の with:
make ai-pin-actions-apply # .github/actions-pin.toml → uses: の @sha
make ai-pin-images-apply  # docker/images-pin.toml   → FROM の @sha256
```

**Never edit a generated target by hand** (*Trip-wires* 4). Fix the canonical source and run `apply`.
Include the `apply` output in the plan's **Files to touch** — running it without that fires row 1′.

## Step 5 — Reconcile the plan against reality

Run this before the gates. Compare:

- `git diff --name-only` against the plan's file list — report additions and untouched entries.
- Options actually taken against the plan's chosen/rejected lists.
- Gate table entries against what you ran and what you are leaving to CI.

Present the deltas. A long run drifts for good reasons; the problem is drift the user never saw. If
nothing drifted, say so in one line and move on.

## Step 6 — Local gates

Format Go changes with `make ai-go-fmt`. `lefthook run pre-commit --force` owns the full set of pre-commit checks. Following CODEX.md, run the checks that correspond to the change locally, and confirm the rest from the CI results. Confirm the hook and CI checks in `.lefthook.yaml` and the workflows, and read pass or fail from unfiltered output and the exit code (`$repo-ops` §9).

If anything was not run locally, **say so in the PR**. Silence reads as "verified".

Runtime verification is deliberately *not* here. It belongs after the PR exists (Step 8), so CI runs
in parallel with it instead of after it.

## Step 7 — Review

A completed change has two review subjects, each owned by one skill: `$impl-review` (the change) and
`$test-review` (the tests). They are peers — neither invokes the other — so this step must not silently
pick one. The comment stock is **not** a third subject here: `$settle-comments` already ran at Step 4 as
part of implementing, so there is nothing left to estimate.

Follow *Review arrangement* in `AGENTS.md`: **estimate each skill's return from the context this
run already holds** — which layers the change touched, whether the tests moved at all, what an
earlier pass already covered — then ask the user per skill, stating that estimate and its reason, and
run what they approve. "Shall I run all three?" is not a question; it hands the cost back unpriced.

This step is where the estimate is cheapest to make: the plan, the diff, and the Step 5 reconciliation
are already in hand.

Run the approved reviews on a model from a different family than the implementer's. Stack the change with `$commit`, and pass the base and head to compare and the model. If no model can carry it, record it as not run, and do not treat the review as complete.

Handle findings per the review mode from Step 0. Auto-application is confined to what is
machine-checkable — formatting, lint fixes, comment-quality findings, regenerated artifacts. **A fix
that changes the design is always a decision point**, even under review mode `all`: `all` authorizes a
large rewrite, not an unreviewed one.

Stack the changes that applied findings with `$commit` before moving to Step 8. `$submit-pr` assumes a clean
working tree, and stops at Step 8 if the fixes are left uncommitted.

Then present every recorded trip-wire and deferred judgment together, in one place. Batching beats
trickling: the user sees the shape of the whole run at once.

## Step 8 — PR, then runtime verification, then merge

Open the PR first via `$submit-pr` so CI can run the checks.

### Link the issue to the PR's Development field

**`$submit-pr` owns the judgment, keyword and matching procedures** (its Step 4 *Originating issue and closing
keyword* and Step 7 *Check the originating issue's link*). Pass `$submit-pr` the following.

- The origin issue's number
- The judgment (`完了` / `一部` / `保留`) from comparing the plan's definition of done with the diff in
  Step 5, and its basis

Write the `起点の issue:` line of the `$submit-pr` report into the run record as is. When the judgment is
`保留`, the matching is a mismatch or unconfirmed, or manual work remains (linking in the Development
field, closing by hand after the merge), **re-read it before the merge confirmation (*Merge* below)**.
Check whether the reasons for `保留` are resolved, and re-read `closingIssuesReferences` to see whether a
human linked it. Show the remaining items to the user at the merge confirmation. Check the linkage state
before proceeding to the merge.

### The merge gate — what counts as evidence that it works

Read the results of the applicable checks from the Pull Request's CI and record their coverage and verdicts. *Commands to use* in `AGENTS.md` decides whether to run a check locally. A human
carries the apply to a real environment.

```bash
gh pr checks <n>
```

Compare the declared required contexts with the contexts actually reported — a difference means that
workflow does not exist, or its `on:` filter did not start it (`$repo-ops` §3).

```bash
gh api "repos/<owner>/<repo>/rules/branches/$(gh pr view <pr> --json baseRefName -q .baseRefName | sed 's|/|%2F|g')" \
  -q '.[] | select(.type=="required_status_checks") | .parameters.required_status_checks[].context' | sort
```

**Being green and having looked are different things.** When a check says "no findings", confirm its
scanned count or exit code (`$repo-ops` §4). A check that reports no count is itself a finding.

**Whether to merge is the same as whether to apply to a real environment** (ADR-0601 decision 10). Never
merge a Pull Request whose verification failed.

Never report a tool that is not wired as "run by CI". When reporting, open `AGENTS.md` *Current wiring
state* to check what is not wired.

### Merge

Wait for CI without burning the session on a foreground sleep loop — run a background command that
exits once the checks settle, so one notification arrives:

```bash
until [ "$(gh pr checks <n> --json bucket --jq '[.[]|select(.bucket=="pending")]|length')" = "0" ]; do sleep 30; done
gh pr checks <n>
```

Then ask before merging. Row 5 of the stopping list puts the merge itself with the user, so green
checks are the precondition for the question rather than the answer to it: report what CI said and
what runtime verification found, and ask the user to merge. Verify the PR is merged before Step 9.

Record the merge after confirming it succeeded.

```bash
make -s closed-loop-mark NAME=mergedAt >/dev/null 2>&1 || true   # 窓に段を打刻する（ADR-0703 決定7）。失敗しても止めない
```

## Step 9 — Close out

Read the issue's state after the merge. A closing keyword takes effect only when the judgment was `完了`
and the PR's base was the default branch (`$submit-pr` Step 4).

```bash
gh issue view <n> --json state -q .state
```

- `CLOSED` — write only the handover comment.
- `OPEN` with the judgment `完了` — write the handover comment and close it by hand.

  ```bash
  gh issue comment <n> --body-file <handover> && gh issue close <n>
  ```

- `OPEN` with the judgment `一部` or `保留` — leave the issue open, and write the remaining items, and what
  must be in place before it closes, in the handover comment.

The handover comment covers what was decided, what surprised you relative to the plan, and what was
deliberately left undone.

Route findings that fall outside the change to the tracker per the issue mode. Under `search`, prefer
a follow-up comment on an existing issue over a new one — the issue count is itself a cost, and a
duplicate buries the original.

Verify findings before filing by exercising the relevant gate or inspecting actual CI evidence.

Finally, record in a PR comment any call not already visible in a commit message or the PR
description. **Read the run record and work down it**; every trip-wire recorded rather than halted on
lands here, and the file is the only place they all survive.

## Delegating without double-asking

Sub-skills ask their own questions. Since this skill already settled them with the user, pass the
answers as a payload so the sub-skill skips its own gate.

| Sub-skill | Pass through | Suppresses |
| --- | --- | --- |
| `$commit` | The grouping you already presented | Its grouping-approval question |
| `$submit-pr` | That a review already ran; the push decision; the origin issue's number, and the judgment against the definition of done with its basis | Its Phase 0 review prompt and push confirmation |
| `$impl-review` | Scope and cross-family reviewer model | Its Step 0 |
| `$test-review` | Scope and cross-family reviewer model | Its scope and model questions |
| `$settle-comments` (Step 4) | Scope **and apply mode** | Its scope and apply-mode questions |

**Every row is required, because a missing one reinstates a gate this skill already settled.** A
sub-skill whose default is to confirm per item — `$settle-comments` is the one to watch — will do exactly
that when its apply mode does not arrive, and the omission is invisible until the questions start.

Asking the user the same thing twice trains them to approve without reading, which defeats the
decision points this skill exists to create.

## Do / Do NOT

- Cut the working branch before touching code. Make the first push with an explicit refspec.
- On resume, read the run record first, then observe and report the state of the branch, working tree
  and PR. Do not redo the work.
- Verify the issue's claims against the actual base, and put the discrepancies in the kickoff comment.
- Get the plan approved before implementing, and keep it as a file so Step 5 can diff against it.
- Put the plan through a model from a different family than the implementer's, and present that review's findings
      beside the plan rather than folded into it.
- Treat the five trip-wires as mechanical triggers, not as things to notice.
- Stop only at the five listed places — stopping means ending the turn, not only asking;
      append every other call to the run record as it happens.
- At a seam, write the record and recommend compacting — asking at the PR seam, announcing at the
  Step 5 one, and announcing at both when the user has delegated and left.
- Pass every sub-skill its settled answers, apply mode included.
- Once the PR exists, write the result of `$submit-pr`'s `closingIssuesReferences` matching into the run
  record, and re-read whatever remains before the merge.
- Say explicitly which gates ran locally and which are left to CI (「CI で確かめる」).
- Read gate output and check its coverage.
- Verify a finding at runtime before filing an issue for it.
- Do NOT: Merge when required verification failed or is missing.
- Do NOT: Present green CI as runtime verification.
- Do NOT: Auto-apply a fix that changes the design, in any mode.
- Do NOT: Ask for approval at a phase boundary, or treat a subagent's completion as one.
- Do NOT: End a turn on a progress report. Write the report and continue in the same turn.
- Do NOT: Let the framing stage return a plan, a recommendation, or a direction instead of questions.
- Do NOT: Pick which review skills run, or run one on the assumption another chains it.
- Do NOT: File an issue without checking for an existing one, unless issue mode says to.
- Do NOT: Push to a protected branch, or rely on a bare `git push` (the upstream can point at a protected branch).
- Do NOT: Cut the branch again just because the session resumed.
- Do NOT: Poll CI in a foreground sleep loop.
- Do NOT: Carry the run's decisions in context alone, or build Step 9's comment by recalling them.
- Do NOT: Treat a seam as a stopping point, or wait at one.

## Checklist

- [ ] Four modes confirmed and planning cost explained. Required cross-family stages and outputs recorded.
- [ ] Kickoff comment posted, including issue-vs-base discrepancies.
- [ ] Took the right half of Step 2: fetched from the base `make base-branch` resolved and cut a new
      branch — or observed and reported the existing branch without cutting it again.
      The base was not taken from `origin/HEAD` or GitHub's default branch.
- [ ] Plan built through the stages plan mode selected, every 3a question answered when 3a ran, all
      applicable sections present, seen by a model from a different family than the implementer's, and approved before
      implementation.
- [ ] Trip-wires handled per their row's default and the flow mode; nothing silently absorbed, every
      call appended to the run record when it happened.
- [ ] Both seams taken: record written, compaction recommended, and the PR seam asked unless the run
      was unattended under standing delegation.
- [ ] No stop outside the five listed places, and no turn ended at a phase boundary or on a
      progress report.
- [ ] Plan reconciled against the actual diff.
- [ ] The PR lists the checks run locally with their results, and the checks left to CI as 「CI で確かめる」.
- [ ] The comment pass run unconditionally at the end of Step 4. The two review skills each estimated
      and put to the user; the approved ones run with their
      answers passed through. Auto-application confined to machine-checkable fixes.
- [ ] Decision points presented together.
- [ ] PR opened, then applicable gate results, coverage and omissions reported — before merging.
- [ ] The origin issue's judgment and the `closingIssuesReferences` matching written in the run record,
      and `保留` items and manual work re-read before the merge.
- [ ] Issue state read after the merge, with a handover comment. Closed by hand only when an issue judged
      `完了` was still open. Out-of-scope findings verified, then handled per issue mode; remaining
      judgment calls written in a PR comment.
