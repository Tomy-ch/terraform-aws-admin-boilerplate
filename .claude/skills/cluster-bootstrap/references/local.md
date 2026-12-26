# What is specific to this repository (cluster)

The three cluster skills and their common references point here by section name. Every repository that uses them has a file
with the same section names. A section with nothing to add says `無し`. The rules themselves stay with the documents that own
them; this file only says which command, path or document plays each part here.

## Names

| What | Here |
| --- | --- |
| Abbreviation in window names | `tabp` |
| Command that returns the live release line | `make -s base-branch`. If it prints nothing, suspect the fetch. GitHub's default branch can lag behind |
| Protected branch patterns | `.github/settings/branches.json` |
| Rulesets | `.github/settings/rulesets/common.json`: the merge method is merge only; a push dismisses approvals. A PR that changes a path with a code owner (`.github/CODEOWNERS`), such as a Dependabot PR on a pin file, can wait for that approval, which the owner gives; see on each PR whether it does. `.github/settings/rulesets/lines.json`: a release line does not require an up-to-date branch |
| Commit message check | `commitlint.config.js` |
| Whether the common files are edited here | Yes. The other repositories receive them as they are |

## AGENTS.md sections

The names the common files use are the headings of `AGENTS.md` here: *Where you may stop* (with *Stop points*, *Trip-wires* and
*Everything else*), *What to recommend*, *Review arrangement* (with *A response to review is itself unreviewed*), *Commands to use*, *Git conventions*, *Language* and
*Protected documents*.

## Workspace

- Worktrees live under .claude/worktrees directly below the main checkout. There is nothing to prepare beyond
  `/cluster-bootstrap` 1.2.
- Running `git fetch origin` for everything while a promotion is running can make the deployment branch ref fail with
  "cannot lock ref", and the following `make base-branch` can then return empty.
- Removing a worktree (step 4 of `/cluster-bootstrap` §4). The lead deletes its branch too.

  ```sh
  ROOT=$(dirname "$(git rev-parse --path-format=absolute --git-common-dir)")
  BASE=<線>
  git -C "$ROOT" fetch origin "$BASE"
  git -C "$ROOT" worktree remove "<worktree の絶対パス>"
  git -C "$ROOT" merge-base --is-ancestor <branch> "origin/$BASE" && git -C "$ROOT" branch -D <branch>
  ```

  - When `worktree remove` refuses with "modified or untracked files", check the contents with
    `git -C <worktree> status --short --ignored`. If all that remains is what step 4 allows to be lost, remove it with `--force`.
  - A Go module cache inside the worktree is read-only and stops the removal halfway with "Permission denied". Run `chmod -R u+w` on
    that cache before removing. If it already stopped, do the same and delete the path only when nothing but
    that cache is left and `git worktree list` no longer shows the path.
  - When `branch -d` refuses with "not fully merged", it may only mean the branch is not in HEAD; confirm it is an ancestor of
    the line, then delete it with `-D`.
- When deleting a remote branch, push from a worktree close to the tip of the release line (pre-push fails from the bare
  repository at the repository root or from an old worktree. This is not a bug).

## Checks and load

- **Call make targets as `make ai-<target>`** (`AGENTS.md` *Commands to use*), with `RUNNER_MODE=host`. An ai- target prints
  nothing on success, so read findings, counts, final verdict lines and printed commands from `tmp/ai-logs/<target>.txt`. Call
  targets whose output is itself the value (`make base-branch` and the like) bare.
- What `/cluster-worker` §6 still lets you run locally runs on the host. Leave anything run through docker to CI.
- The heavy checks are opa, conftest, terraform test and go test. The tool versions are declared in `mise.toml`.
- Commits run the hooks: `RUNNER_MODE=host git commit`. Do not put `--no-verify` on any commit, merge commits included.
- The push hooks run locally on every push; they are not left to CI. Push with `RUNNER_MODE=host` in front of `git push`. The variable name is `RUNNER_MODE` (`.makefiles/runner.mk`); if you
  misspell it, the pre-push scans run in docker. If `docker compose build` appears in the pre-push log, you are not on host.
- The rule for a cancelled sibling run covers runs of the CI Gate workflow only. Editing a PR's title or body starts it too, and the gate can read the cancelled run
  (ADR-0603 decision 17).
- Run helper scripts with `/usr/bin/python3 -I` (`.claude/skills/cluster-worker/references/local-checks.md` §8).
- The declared required checks are in `.github/settings/checks.json`.
- Trivy and other tools put findings in PR comments (`.github/workflows/trivy-fs.yaml`). When Trivy in the PR checks shows
  NEUTRAL with "configuration not found", it is a note that the trivy scan did not run by paths and code scanning has nothing
  to compare against; it is not a finding. Confirm that the PR comments have no findings, and write so.
- A PR that adds a new usecase, a tree check, or a package that holds rules also needs an addition to
  `.github/settings/release-checks.json` (`release-checks-lint` fails it by name).

## Serial resources

Things only one window may use at a time: 無し.

## Rows added to the standing answers

None of the rules in `.claude/skills/cluster-bootstrap/references/stricter-rules.md` is turned on here.

| Skill and step | Question | Handling in the cluster |
| --- | --- | --- |
| Promotion approval (opening and merging) | Which envs' promotions to entrust to the lead | By default, stays with the owner. Only the envs and conditions the owner answered become a standing answer (`/cluster-lead` §5) |

## Reviews

- Open the draft PR first. Run both reviews once its CI is green, on that head. Re-review the response commits before the push (`/impl-review` always with `--no-comment`), and put them
  into one push: each push runs CI again.
- The procedure for Codex is in `.claude/skills/impl-review/references/codex-reviewer.md` and
  `.claude/skills/impl-review/references/codex-run.md`. The model recommendation is in §2 of the latter.
- The boundaries that make a change `高` are accounts and use cases.
- The test policy is the Test Strategy of `scripts/README.md`.
- When an ID fixture in a Go test needs 12 digits, write it as a concatenation such as `"1111"+"1111"+"1111"`.
- The checks `/manage-skill` owns are in its §4 and Definition of Done: `make ai-skill-lint`, `make ai-adr-lint` and
  `make ai-md-lint`.

## Checks on the stacked tree

1. The generated-output and declaration checks.

   ```sh
   make ai-makefiles-readme-check ai-agent-rules-check ai-egress-check ai-skill-lint ai-versions-check RUNNER_MODE=host
   ```

2. The compatibility of the promotion intake (ADR-0603 decision 50). A green `promotion-compat` on each PR is the verdict for
   that PR going in alone. `make promotion-compat-check` is the CI entry point, but it also runs locally when the inputs are
   passed as environment variables (the canonical source of the inputs is the description in
   `scripts/release/promotion-compat/main.go`). It reads the head of each deployment branch from
   `refs/remotes/origin/<branch>` and does not fetch by itself, so fetch first.

   ```sh
   git fetch origin <各デプロイブランチ>
   BASE_SHA=<線の先頭の SHA> MERGE_SHA=<重ねた木の最後の merge の SHA> make ai-promotion-compat-check RUNNER_MODE=host
   ```

   It builds the scripts at the head of each deployment branch, so it is heavy. Count it toward the limit of one at a time
   per window.

## Lines added to the merge report

When the PR touched a file that the promotion admission reads
(`.claude/skills/cluster-worker/references/local-promotion-compat.md`):

```text
受付が読む形: <足していない、根拠>
```

## Steps added to the cleanup

- The networks are those of the worktree's compose project. Delete them with the commands of `/submit-pr` Step 10, before `merge 可`
  and again in the cleanup. They leave a network that a container is attached to. Do not prune, which would also delete other
  windows' networks.
- In the cleanup, also delete that project's images and Go cache volumes, in the worktree. Leave any other volume: it may hold data that cannot be rebuilt. The name filter leaves shared ones: compose labels a
  shared image or volume with the project that made it, so `docker compose down --rmi local -v` would delete it.

  ```sh
  project=$(docker compose config --format json | jq -r '.name // empty')
  if [ -n "$project" ]; then
    docker image ls --filter "label=com.docker.compose.project=$project" --filter "reference=$project-*" --format '{{.Repository}}:{{.Tag}}' |
      while read -r i; do docker image rm "$i"; done
    docker volume ls -q --filter "label=com.docker.compose.project=$project" --filter "name=^${project}_go_(mod|build)_cache\$" |
      while read -r v; do docker volume rm "$v"; done
  fi
  ```

- Run `make tool-image-prune` once when the cluster closes. It removes the shared tool images not used for 14 days and keeps the ones in use.
- When `tmp/closed-loop/staged/` still holds a stamp, say so in the report. A hook collects it when the window is compacted
  or closed in that worktree, not when it moves away, and a copy elsewhere is not read. The lead removes the worktree once no stamp is left in it.
- Untracked tool workspaces that may remain are `.mise/` and the like.

## Stamp after the merge

`/impl-issue` stamps the merge right after its own merge, which does not happen in a cluster. The worker stamps it instead.

```sh
make -s closed-loop-mark NAME=mergedAt >/dev/null 2>&1 || true
```

- Each stamp adds a time, so stamp once per PR.
- The stamp goes into the current window. If this window was compacted by hand, cleared, closed and resumed, or replaced after the PR was opened, do
  not stamp: the merge would be filed under other work.
- A manual compaction switches the observation window (ADR-0703 decision 4), so the PR and its merge would land in two windows.
  Automatic compaction does not switch it.

## Owner's manual steps

- **Reads are the lead's; writes are the owner's.** The lead runs the confirmations that a read-only profile covers (`*-check`
  entry points, describe and get reads of AWS).
- These stay with the owner: AWS writes, apply (local apply included), break-glass and anything that needs it, write entry points
  (the writes of `setup-*`), applying repository and protection settings, and destroying resident resources.
- The read SSO session expires in about a day. When reads stop working, ask the owner to log in.
- Even if the owner says the break-glass credentials "may be used", do not use them. Tell the owner that read-only is enough for
  reads, and recommend closing the unused session.
- **The owner's terminal may be fish.** Hand over a single line that also works as is in fish (do not rely on shell variable
  assignment or the `VAR=値 cmd` form; put `env` in front for temporary environment variables).

## Promotion

- Promotion here is a PR from the release line to a deployment branch, and its merge applies to a real environment. The lead
  watches the apply. The procedure, how to see whether one is running, batching, tags and lines are in
  `.claude/skills/cluster-lead/references/local-promotion.md`.
- After retargeting a PR to a new release line, the check to confirm green is `promotion-compat`.

## Environment

- When you temporarily change repository settings or an environment, diff the actual required contexts against the
  declaration right after the work and before the next merge, and confirm the count and the names. Never place credentials
  that bypass protection in CI or in local helpers.
- When local docker networks pile up (`all predefined address pools have been fully subnetted`), the pre-push secret scan
  fails. Have the workers delete the compose networks during cleanup, and prune only after the owner's approval.
- When a PR that upgrades tool versions enters the line, the lead sets up the host tools. Workers neither install nor
  uninstall.

## Files to regenerate

- When `docker/images-pin.toml` conflicts, take the base side with `git checkout --theirs`, then run
  `make pin-images-resolve` (a target that cannot be wrapped in ai-, so call it bare) and `make ai-pin-images-apply`. Then run
  `make ai-versions-check`, `make ai-egress-check` and `make ai-pin-actions-check`. Read each result from its log under
  `tmp/ai-logs/`.
- Dependabot's docker-compose PRs do not write `docker/images-pin.toml`, so pin-images-check fails. Stack a commit of
  `make pin-images-resolve` (bare) and `make ai-pin-images-apply` on the same branch (merge the base first if the branch is
  far behind).

## Public-text patterns

| Forbidden | Pattern to search with | Where it applies | Exempt | Why |
| --- | --- | --- | --- | --- |
| The role word for the lead | `統括` | The text of PRs, issues and commits; added lines | The cluster skills and their PRs; in added lines, also the word in another sense (a worker of a program) | Operational vocabulary is not baked into the repository |
| The role word for a worker | `worker` | The text of PRs, issues and commits; added lines | The cluster skills and their PRs; in added lines, also the word in another sense (a worker of a program) | The same |
| Any 12-digit number | `(?:(?<![0-9A-Za-z])[0-9a-f]{64}(?![0-9A-Za-z])(*SKIP)(*FAIL))?(?<![0-9])[0-9]{12}(?![0-9])` | The text of PRs, issues and commits; added lines; input to Codex | A run inside a 64-digit lowercase hexadecimal value, such as a SHA-256. The pattern leaves out only that | A 12-digit number reads as an account ID. This holds even when it is not one, such as a job ID. Refer by run ID (11 digits), date, or count |

## Local files

| File | Contents |
| --- | --- |
| `.claude/skills/cluster-lead/references/local-promotion.md` | promotion, tags and lines (lead) |
| `.claude/skills/cluster-worker/references/local-checks.md` | what is left to run locally, what to look at before handing back the head, and the pitfalls of tools, lint and tests |
| `.claude/skills/cluster-worker/references/local-adr-docs.md` | ADR wording, issue drafts, public text, release notes |
| `.claude/skills/cluster-worker/references/local-aws-terraform.md` | pitfalls of Terraform, IAM, Policy Test and AWS reads |
| `.claude/skills/cluster-worker/references/local-promotion-compat.md` | changes that touch the promotion admission, egress, or the CI entry registry |
