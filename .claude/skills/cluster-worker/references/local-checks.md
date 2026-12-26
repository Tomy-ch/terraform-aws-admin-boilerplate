# Local checks (worker)

This is the detail of `/cluster-worker` §6. Which layer detects what is owned by ADR-0401 decision 4, and the tool
assignment by ADR-0501 decision 4. What a change to Terraform passes before the merge is owned by `AGENTS.md` *Commands to
use*. What is written here is what is left to run locally in a cluster, and the pitfalls hit in this repository.

**Checks run in CI (`/cluster-worker` §6).** A line below that says how to run a check applies only when an exception there lets
you run it. It is not a request to run it.

**Call make targets as `make ai-<target>`** (`AGENTS.md` *Commands to use*). Even where a target is named below, the
local run uses the ai- form. An ai- target prints nothing on success, so read findings and counts from
`tmp/ai-logs/<target>.txt`. Call targets whose output is itself the value (`make base-branch`,
`make tool-cooldown-outdated`, and so on) bare.

## 1. Choosing

- **Leave lint, tests and the Security tools to CI, for the changed parts too.** Uncertainty about a change is not a reason to
  run them locally; push and read CI.
- Two things stay local on what you changed: formatting that rewrites the files (`terraform fmt <file>`, `gofmt -w <file>`), and
  `go build` of the changed packages, with its output under `tmp/`. The `-check` forms, `terraform validate` and lint are CI's, and
  `go build` does not stand in for them.
- To cut round trips, put changes that belong together into one push, and fix everything one CI run reports before the next push.
- When CI fails, read the failed step's log first. If the log is not enough, run once, on the host, only what failed: one root for
  Terraform and Policy, `-run` with the failed test for Go, the reported package for golangci-lint (§4).
- `go test ... | tail` hides the exit code. Do not chain it into a commit with `&&`.

## 2. Before handing back the head

| Check | Where it runs |
| --- | --- |
| Secret scans (`make secret-scan`, `make trufflehog-scan`) | Locally, in the pre-push hook. Do not run them a second time by hand |
| The public-text scan (`/cluster-worker` §7) | Locally, before publishing a PR body, a commit message, or a document. CI does not run it |
| md-lint, typos, editorconfig-check | CI |

Write so that the CI ones pass the first time:

- A document that repeats sections of the same structure puts a distinguishing word in each heading (MD024).
- For fixture IDs, avoid English words cut off mid-spelling and use digits (typos reads them as typos).
- Indent HCL and JSON inside raw strings in Go tests with tabs (editorconfig-check fails them; neither gofmt nor golangci checks them).
- Running markdownlint-cli2 directly can fail with a mise error. When you fix a failure, run it through the make entry point.

## 3. Generated files and declarations

- **When you add or remove a make entry point**, run `make agent-rules-apply` (the Codex rules and
  `.claude/settings.json`) and `make makefiles-readme-apply` (the generated region of `.makefiles/README.md`), and stack
  the generated files in the same PR. If you forget, `agent-rules-check`, `makefiles-readme-check` and `skill-lint` fail,
  and the gate fails with them.
- When you add a pattern-rule entry point (`<prefix>%`) to make, check the two readers. `skill-lint` reads `%` as any
  string, so `make <prefix><anything>` passes as a real reference, and the Codex rules do not forbid prefixed spellings, so
  a prohibition can be bypassed. Put the prefix in one .mk variable and make both tools read it from there.
- When you add a Go function, add the matching Test. `test-mapping` fails otherwise, and the other checks and the gate
  that call it fail with it. Do not write another test's name as the reason in `t.Skip` (test-mapping fails it). The
  reason is "why this cannot be confirmed in this environment".
- When you add a workflow, align in the same commit the job in `.github/egress.toml`, the bullfrog triple
  (`make egress-apply` and `make egress-check`), and the channel in `.github/notify-channels.toml`. CI runs
  `make actions-lint`.
- When a workflow trigger needs a new set of branches, add it to the sets in `scripts/repo/repo-settings`, generate with
  `make repo-settings-apply`, and add a row to the set table in the workflows README too.
- Adding a job that calls a python tool on the host from CI needs the declarations job-tools-lint names (the uv and
  python commands, the python-tools dynamic). Add them exactly as the lint names them.
- Adding a new kind of hook to lefthook does not reach each person's .git/hooks until `lefthook install` is run again.
  Write it under "所有者が打つ段" in the PR body.
- `make ref-record-lint` sees only files tracked by git. Run `git add -N` on a new untracked directory first.
- Using `cache: true` of `actions/setup-go` in a workflow that publishes artifacts makes zizmor report cache-poisoning.
  Set `cache: false` on publishing and distribution jobs (do not suppress it).

## 4. Go

- Run golangci-lint with the configuration given explicitly, the same way as `make go-lint`. Run bare from `scripts/`, it
  does not read `.golangci.yaml` at the repository root and reports "0 issues" with the default linters.

  ```sh
  cd scripts && GOWORK=off golangci-lint run --config ../.golangci.yaml <packages>
  ```

- When you add a function to a package under `scripts/lib/`, existing callers can newly fail in CI's golangci-lint and go vet
  (contextcheck and others). Before the push, list the importers and read whether they need the same change:
  `go -C scripts list -f '{{.ImportPath}} {{.Imports}}' ./...`.
- Sonar's rules are outside golangci. Write to them before push. Solve false positives in code first, too.
  - If nested branches and loops look set to push cognitive complexity past 15, split the function.
  - Bring places where the same literal appears three or more times to zero. Adding to an existing literal so it appears
    a third time is also a new finding.

    ```sh
    rg -o '"([^"\\]|\\.){5,}"' <file> | sort | uniq -c | awk '$1>=3'
    ```

- Build tests of checks with fixtures in a temporary directory, not by reading real files (ADR-0702 decision 17).
  Confirm the effect on the real tree in the CI job that runs that check. If no job runs it yet, run its make entry point locally.
- When you add a sentinel that fails when there are zero targets, create a way to add one correct target to the
  existing fixture, and pin the zero case separately with a bare fixture.
- Forms that fix rather than suppress: for write and read paths, `os.Root` (`ReadFile` of `os.OpenRoot(dir)`); for
  deletion in tests, `RemoveUnder` of `scripts/lib/testenv` (forbidigo fails `os.RemoveAll`); `exec.Command` →
  `exec.CommandContext` (noctx); zip extraction into a new directory with O_EXCL. Only what cannot be fixed by value,
  such as G204 with a variable execution target, goes to the lead as a stop point.
- When a Go test reads a file outside the module (a real file read via `../../`, such as `ops/control.json`), go test
  can leave that change out of the cache key and return `(cached)`. Use `-count=1` when you change the real file to
  confirm.
- Even when you change only Terraform, Go tests in `scripts/` may read the Terraform source directly and check its shape
  (`scripts/aws/tf-local` and others). Find the `*_test.go` naming the changed area with `rg -l` and read what shape it expects.
  CI's Go Test does not start for every Terraform path. When the workflow's path conditions do not select your PR, run just that test
  locally before `merge 可`.
- Parallel subtests that create worktrees in one git repository can fail only with CI's newer git because the
  administrative names collide. Give each subtest its own repository.
- If you make "cannot connect" with a closed httptest port, another parallel server can pick up that port. Use
  `http://127.0.0.1:0/` as the target, and confirm it is a dial `*net.OpError`.
- Releasing a flock with Close alone leaves the lock held while a child between fork and exec holds a copy of the fd.
  Call `LOCK_UN` before closing, and make the test deterministic by re-acquiring while keeping the child that holds the
  copy alive.
- Reproducing flakiness that appears only on CI's Linux takes many runs, which §6 of `/cluster-worker` does not allow; ask the lead
  first. The way is looping `go test -count=N` in the golang alpine image (`-race`
  needs gcc, musl-dev and `CGO_ENABLED=1`).
- When you put diagnostic text on CI's public surfaces (run logs, PR comments), treat git and gh stderr as subject to
  ADR-0602 decision 13 too. Do not output raw text; use the form of `scripts/lib/publicdiag`. Keep raw text only on the
  local execution path.
- Go version upgrades are owned by `/go-upgrade`, tool versions by `/tools-upgrade`, and image digests by
  `/images-pin`. Pitfalls hit inside those procedures:
  - In the window right after an upgrade, PATH and GOROOT stay pinned to the old version, and `make versions-check`
    fails on the version mismatch. If the new version is not installed, do not install it; leave it to CI.
  - `make go-tidy-check` always fails on an uncommitted go.mod. Run it after the commit.
  - `make go-cooldown-gate` looks only at go.mod's direct requires, not at the `go` line.
  - A freshly built image has nothing to step back to, so `make pin-images-resolve` fails (by design). Unless there is
    a reason to hurry, hold it, and write in the PR body the date the digest reaches the window.
  - Running `make mise-lock` bare writes `checksum_source` into the lock and `make versions-check` fails. Run it as
    `MISE_USE_VERSIONS_HOST=0 make mise-lock`.
  - `make tool-cooldown-outdated` run bare prints only counts. Add `OUT=<file>` if you need the list.
  - Upgrading only opa fails the check that requires a match with Conftest's built-in OPA. Hold it until Conftest
    catches up.
  - A bypass key is the `mise.toml` key itself. Before the expiry, you may remove the row before the window opens (the
    audit only warns about versions that have not reached the window, and the PR gate does not count an expiry that is
    only the passage of time). A row past its expiry fails `make tool-cooldown-audit`. The audit runs only on the weekly
    schedule (which can be hours late) and on manual dispatch, so open the PR that removes it before the expiry.

## 5. Policy (Rego) and HCL

- **Do not apply a formatter (`opa fmt -w`) to Rego automatically.** It can remove parentheses and change the meaning.
  Local `opa fmt -l` also lists untouched files because of version differences. Judge pass or fail by the files you
  touched.
- Run `opa test` with `GOMAXPROCS=4` and `--timeout 120s` or more. Count timeout errors (`ERROR`) caused by load separately from
  FAILs. Re-run only the failed tests narrowed with `-r`, and write the load and the re-run in the report.
- Run the plan Policy Test per directory, and pass the layer declaration too. Listing the target .rego files and passing
  them produces false FAILs.

  ```sh
  GOMAXPROCS=4 opa test conftest/plan conftest/hcl/layer/decl.json --timeout 120s -r 'data.plan.<package>'
  ```

  The default timeout is in `.makefiles/terraform/policy-timeout.mk`.
- Running `opa test` on only part of a directory can produce a large number of unrelated false FAILs. Check whether the
  same happens with your change removed; if so, it is a problem of invocation, so leave it to CI.
- **Do not use deny, violation or warn (or their `_…` continuations) as top-level rule names in test rego.** Conftest
  evaluates them as verdict rules, and the check in `scripts/lib/regotest` fails them. Check with the rule names from
  `opa parse --format json <file>`.
- `with` cannot be written in a rule head (write `result if { ... with ... }` in the body). A rule name colliding with
  another file in the same package fails, so add a unique prefix. When you add a fixture to the HCL layer check, register
  it in the fixture list too.
- `scripts/terraform/hcl-input` folds constant expressions into literals and emits unary expressions (`!x`) in a form
  with no children. Put degenerate forms (an empty list, a folded expression) in fixtures and confirm they fail. If you
  want to pin the negated form, check the whole expression tree for equality in Rego.
- The order to run the layer check on the real tree without docker is `scripts/terraform/hcl-tally` →
  `scripts/terraform/hcl-input` (needs `-listed`) → `opa eval`. decl.json comes in with the directory, so do not add it
  again with `-d`.
- How to write the rules themselves (writing the allowed form, the read-back form) is
  `.claude/skills/cluster-worker/references/local-aws-terraform.md` §3.

## 6. Terraform tests and the Security tools

- When you add a required input, fix **the callers' tests too**. Some env tests call a usecase directly with
  `module { source = … }`, which root validate does not catch. Sweep them with
  `rg -l 'usecases/<usecase>"' -g '*.tftest.hcl'`.
- When you add an input to a module inside a usecase, also fix that module's own `tests/`. Sweep the ancestors' `tests/`
  with `fd -t d '^tests$' usecases/<usecase>`, confirm in CI's log that those directories ran, and
  name them in the report.
- When you add a Terraform file, confirm in CI that all four Security tools read it (Checkov, KICS, Trivy
  and semgrep of ADR-0501 decision 6). semgrep's rules come from the commit pinned by `.makefiles/security/semgrep.mk`.
- checkov also parses `*.tftest.hcl`, and fails with "Parsing errors" (zero findings) on multi-line expressions,
  nested interpolations, and `%` of `format` inside interpolations in `error_message`. Make error_message a fixed
  sentence or a simple one-line interpolation.
- CI runs `make resource-order-check` on resource_order declarations. Confirm that it can fail with a mutation that breaks the value (§7).

## 7. Mutation (a temporary rewrite to see a check fail)

- CI does not run mutations, so they stay local. Run only the test that the mutation should fail, not the whole package or directory.
- After the commit, apply it to a copy made with `git archive HEAD | tar -x -C <destination>`, and run serially. Do not apply
  it to the working tree and revert.
- **Confirm with `git diff` that the mutation landed before reading the verdict.** A replacement tool can silently do
  nothing.
- Remove conditions one at a time and see whether the matching test fails. If one survives, add an assertion that can
  tell it apart from another path returning the same sentinel.
- Change a JSON declaration by reading and writing it with python's json, save the original and restore it, and confirm
  that `git diff` is empty after restoring.

## 8. Shell and make quirks of this repository

Quirks that hold in any repository are in `.claude/skills/cluster-worker/references/shell.md`.

- `make shell-brace-lint` checks Makefile, .mk, .sh and workflow run steps for a shell variable right before a full-width
  character (write it as `${var}`).
- Running bare `python3` in a worktree that declares a new python makes the shim run all the way to installation. Run
  helper scripts with `/usr/bin/python3 -I`.
- PyYAML is not available in local Python. Do not install it; read with a throwaway Go test.
- make 3.81 quirks: it does not accept target-specific `override export`. `$*` is empty in pattern-specific variables.
  Command-line values beat per-target assignments, so writing `X: export X = …` with the same name fails recursively
  when unspecified. Put `MAKE='$(MAKE)'` on recipe lines that call a tool which starts a child make.
- Do not make make recipes the subject of tests. Put verdicts, calculations and branches in Go (`scripts/`), and Go owns
  the tests too (ADR-0702). If you need to touch a .mk test, tell the lead before starting.
