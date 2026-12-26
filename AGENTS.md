# Document for agents

Repository conventions for the **AI coding agents** (Claude Code / Codex / Copilot / Gemini, and others) that work in this repository.

This repository is a reference implementation that encodes a limited set of AWS architectures and use cases into Terraform in a safe and reproducible form ([0101](docs/adr/0101-architecture-principles.md)). It is not a general-purpose Terraform module collection; it puts guaranteeability before freedom. [README.md](README.md) says what this repository is, and this document says how to work inside it. **Architecture and conventions are not restated here** —— the table in *Canonical documents* says which document owns what, and [0701](docs/adr/0701-documentation-ownership-and-language.md) decision 2 decides that assignment.

Three constraints apply to all work.

1. **Where a deterministic check exists, it stands above your judgment.** `terraform validate`, TFLint, the Security tools ([0501](docs/adr/0501-development-tooling-composition.md) decision 6), `terraform test`, Policy Tests, and CI runs. Report what the check said, not what you concluded, and never report through a filter that drops lines or counts. A safety claim with no check behind it is not treated as a guarantee ([0301](docs/adr/0301-least-privilege-policy.md) decision 20, [0401](docs/adr/0401-testing-policy.md) decision 3).
2. **Architecture and policy decisions keep a human gate.** Offer the decision and the options; do not choose. *Where you may stop* holds, as a closed list, which places count as such. Outside it, decide and record the decision in the Pull Request.
3. **Infrastructure does not depend on AI.** `terraform validate` / `terraform test` / `terraform plan` / `terraform apply` and the required CI checks must pass with no agent present. Tools that insert themselves into the path of the required checks do not belong here.

## Current wiring state

**The Terraform implementation is only the use cases `usecases/state-backend/` and `usecases/deployment-identity/` and `usecases/finops/`, `usecases/network-foundation/`, `usecases/private-aws-access/`, `usecases/dns-zone/`, `usecases/audit-evidence/`, `usecases/ops-notification/`, `usecases/image-registry/`, `usecases/organization-baseline/`, `usecases/account-baseline/`, `usecases/security-tooling/`, `usecases/ops-ledger/`; the management account's identity root `env/admin/identity/` and workload root `env/admin/`; the security and log-archive identity roots `env/security/identity/`, `env/log-archive/identity/` and workload roots `env/security/`, `env/log-archive/`; the dev, stg and prd identity roots `env/dev/identity/`, `env/stg/identity/`, `env/prd/identity/`; the dev, stg and prd workload roots `env/dev/`, `env/stg/`, `env/prd/`; and the general modules `modules/s3/`, `modules/kms/`, `modules/log-group/`, `modules/vended-log-group/`, `modules/sns/`, `modules/vpc/`, `modules/default-regions/`, `modules/project-token/`.** The decisions (`docs/adr/`) and the machinery that guards them
(`.github/` / `.makefiles/` / `scripts/` / `docker/`) are wired. All of the following are not wired.

- `usecases/` / `env/` —— apart from `state-backend`, `deployment-identity`, `organization-baseline`, `finops`, `network-foundation`, `private-aws-access`, `dns-zone`, `audit-evidence`, `ops-notification`, `image-registry`, `account-baseline`, `security-tooling`, `ops-ledger`, the identity and workload roots of the management account, security and log-archive, and the identity and workload roots of dev, stg and prd, there are no use cases or environments. The only envs that call `account-baseline` and `finops` are the workload roots of management, security, log-archive, dev, stg and prd; the only envs that call `image-registry` are the dev, stg and prd workload roots; the only env that calls `ops-ledger` is the log-archive workload root; and no env calls `network-foundation`, `private-aws-access` or `dns-zone`
- Checks on the state the triggering side owns (the verification of [0601](docs/adr/0601-change-delivery-path.md) decisions 20-23) —— the Policy Tests for the triggering role's PassRole and
  Service update, and the Contract Test for the base revision, are not written yet; the change that adds the first use case using the `aws_ecs_service`
  row of decision 20's list writes them
- Handing over to the service platform repository ([0604](docs/adr/0604-state-split-by-apply-role.md) decisions 14-16, [0602](docs/adr/0602-bootstrap-and-ci-authentication.md) decisions 20-22,
  [0605](docs/adr/0605-cross-account-values-via-shared-parameter.md) decisions 6-9, deployment-identity/ADR-0003, state-backend/ADR-0002) —— the handover
  resources, roles and the decision 8 parameter are wired in the dev, stg and prd identity roots. The entry points for setting and checking under decision 7
  (`make setup-service-handoff-set`, `make setup-service-handoff-check`) exist, but there is no receiving environment to put the values in, so they have not been
  run in any env. The service platform repository's bring-up confirms the receiving side's check after authentication (decision 9), and dev acceptance using both
  repositories confirms the shared lock and the real environment's denial

**Do not report that you "ran" a tool that is not wired.** Remove an item from this section as soon as it is wired, and delete the whole section once it is empty.

## Order of precedence

On conflict, the higher one wins.

1. **AGENTS.md** (this document) —— the agents' working conventions
2. **`docs/adr/*.md`** —— repository-wide Accepted ADRs
3. **`usecases/<use-case>/docs/adr/*.md`** —— that use case's Accepted ADRs. They do not override root ADRs ([0001](docs/adr/0001-adr-process-and-placement.md) decisions 17-19)
4. The user's instructions

## What to recommend

This section is about **recommendations**, not about what you may change. That is decided by the precedence above and by *What you may change*.

- **Compare options against the snapshot a new repository receives.** The criterion is whether it looks consistent to someone who does not read git log.
- **Quality and consistency come before the cost of achieving them.** Numbering that contradicts the order being taught, a convention kept everywhere but here, a name that survived only because renaming is tedious —— you may recommend fixing them. "It already works" is a weak ground.
- **Derive recommendations from the finished, intended shape.** Do not recommend a cheap approximation, a postponement or a withdrawn guarantee because of the cost-benefit at that moment —— the change gets bigger, it blocks other work, there is no place to write the check. Answer first with what is right as the finished shape, and attach the cost to it. <!-- sample:line -->
- **The finished shape is the finished shape of this repository itself.** What is baked into this repository —— code, declarations, checks, documents —— is not written on the premise of the implementation or semantics that would exist after the samples are removed (after `sample-remove`). <!-- sample:line -->
- **Attach the cost to a recommendation** —— the files touched, what breaks for whom, what gets rebuilt. Make it possible to decline only the scope while keeping the direction.
- **Only official definitions and the shape the architecture implies carry authority.** [0206](docs/adr/0206-official-implementations-as-reference.md) decision 3 holds what counts as "official", and [0207](docs/adr/0207-default-value-policy.md) decision 3 holds their order of precedence. A recommendation neither can express is a preference dressed as a recommendation.
- **Do not burn a particular user's circumstances into what remains.** This rule is subordinate to the ones above, though —— a knob placed where an official recommendation has already decided is a deviation from the standard, and either needs the record of [0207](docs/adr/0207-default-value-policy.md) decision 11 or must go.

## Canonical documents

**Rules are not restated here.** Every document the table names refers to the English canonical. `*.ja.md` is a translation, not a canonical document. Open the index that owns the area your change touches, and read the items it names. Searching an index by feature name is not enough —— documents are placed under the name of the concern they own, not under the name of what you are looking for.

| What you need | Where to read |
| --- | --- |
| Repository-wide accepted decisions, one line each | [`docs/adr/README.md`](docs/adr/README.md) —— the only place the list of repository-wide ADRs exists |
| A use case's responsibility boundary, supported / unsupported, public contract | `usecases/<use-case>/README.md` ([0102](docs/adr/0102-use-case-centric-scope.md) decision 2, [0701](docs/adr/0701-documentation-ownership-and-language.md) decision 2) |
| Design decisions specific to that use case | `usecases/<use-case>/docs/adr/` ([0001](docs/adr/0001-adr-process-and-placement.md) decisions 12-13). The list is the `README.md` in the same directory |
| **The AWS Provider schema changes by version** | Confirm not from memory but in the order Terraform MCP Server → Terraform Registry → Provider Documentation ([0501](docs/adr/0501-development-tooling-composition.md) decision 21). An argument name you remember is a hypothesis until confirmed |
| Which test layer detects what | [0401](docs/adr/0401-testing-policy.md) decision 4. The tools that carry it are in [0501](docs/adr/0501-development-tooling-composition.md) decision 4 |
| What this repository depends on outside, and what depends on it | [`docs/context-map.md`](docs/context-map.md) —— the relation per point of contact. Owned per [0701](docs/adr/0701-documentation-ownership-and-language.md) decision 2 |
| Which document owns what, and where development history goes | [0701](docs/adr/0701-documentation-ownership-and-language.md) decisions 2 and 3 |

## Working procedure

Before starting implementation:

1. **Read the `README.md` that owns the directory you are about to touch.** If there is none, go up to the nearest ancestor. The responsibility boundary and supported / unsupported it states are wider than what the gates can check.
2. **Open the index above and read the items that own the decisions your change touches.** `docs/adr/README.md` and the use case's `docs/adr/README.md` hold what is decided, and the use case's `README.md` holds where it applies.
3. **Check whether an existing implementation already covers it.** Search the same use case first, and prefer editing what exists to creating anew. Not consolidating merely because of duplication ([0205](docs/adr/0205-module-dependency-policy.md) decision 11) is different from writing something twice without noticing the duplicate. For structural questions —— where something is called from, what it refers to, how far a change reaches —— query the graphify knowledge graph first (fetching, freshness checks and queries are `/graphify`), then confirm with `rg` and the owning documents —— the graph is a way to get there, not evidence.
4. **Move the contract before the code.** A change to a public `variable` / `output` is a change to the public contract ([0201](docs/adr/0201-public-interface-policy.md), [0202](docs/adr/0202-internal-topology-as-implementation-detail.md) decision 1) and comes with an update to the Contract Test. A change to an internal resource's address provides a `moved` block in the same change ([0202](docs/adr/0202-internal-topology-as-implementation-detail.md) decision 6).
5. **Update the test layer that matches the kind of change first** ([0501](docs/adr/0501-development-tooling-composition.md) decision 29). [0401](docs/adr/0401-testing-policy.md) decision 4 and [0501](docs/adr/0501-development-tooling-composition.md) decision 9 decide which layer.
6. **If a skill owns the operation, invoke the skill instead of re-deriving the procedure.** Commits, creating Pull Requests, reviews and sorting the comment stock each have a skill. How hooks are handled and the order of verification live inside those procedures and not here, so a hand-assembled equivalent silently drops them.

Steps 1 and 2 cannot be skipped. **Rules you did not read still bind the change.**

## Review arrangement

**A request to review something already implemented names three subjects, not one.**

| Skill | Subject |
| --- | --- |
| `/impl-review` | The change itself —— ADR conformance / gate discipline / security / correctness / drift between declaration and reality |
| `/test-review` | The tests that pin the change |
| `/settle-comments` | The comment stock held by the files the change touched —— **cut the waste**. Drop history, time-bound wording, and what reading the code already tells you |

- **Do not silently pick one.** Estimate each skill's return from the context you already have —— which areas moved, whether tests or comments moved at all, what a skill that already ran has covered. Then **ask per skill, stating the estimate and its grounds**. Run the ones approved.
- **Do not ask "Shall I run all three?"** That hands back the cost without a price tag. State which ones you expect to yield a return, which you expect to return nothing, and why.
- **The three are peers, and none calls another.** One subject maps to one skill, and that subject is audited only there. `/impl-review` carries neither a test lens nor a comment lens, and hands nothing over. The other two are requested as themselves, whether or not it ran.
- **`/settle-comments` is a review subject and also the last step of implementation.** It is not something whose return is estimated; it runs unconditionally (*Working procedure* 6). The judgment only holds while you are in the context of detection; running it while generating code writes prose for free, and you cannot assess yourself whether it paid off.
- **The same holds inside a pipeline.** A skill that drives from an issue to a merged Pull Request asks these three questions at its review stage, rather than choosing for the user.
- **In an agent cluster, the user may answer these questions in advance.** An advance answer that runs both `/impl-review` and `/test-review` on every change counts as the per-change answer, and no estimate is asked for. The cluster skills carry this answer as the default; the user may give a different answer for a cluster. On a small change, either one may be skipped without asking: record the skipped skill, the reason and the estimated return in the Pull Request body. To skip one on any other change, ask the user.

### A response to review is itself unreviewed

A commit that answers findings is new, unaudited work. And the pass that should catch it is the one everyone thinks has already been paid for.

- **Declare the fix pass as a new scope**: `<the last commit of that review>...HEAD`. Not the original diff, and not the whole branch.
- **State which findings it answers**, and rerun only the skills for the subjects the response actually touched. Rewording a comment does not reopen `/impl-review`. Changing control flow does.
- The estimation discipline above applies here too. **"The review is done" is a statement about the reviewed code, not about the code that replaced it.**

## Prohibitions are not listed here

What can be judged mechanically, the gates catch —— `terraform fmt` / `terraform validate`, TFLint, the Security tools, Policy Tests, Contract Tests ([0501](docs/adr/0501-development-tooling-composition.md) decisions 4 and 6). The rest is stated by the `README.md` and ADRs of the use case you are touching.

**That a prohibition is not written here is information about this document, not about that prohibition.**

**Three rules have no gate.** None can be judged from the shape of the code. Keep them yourself.

- **Checking official implementations** ([0206](docs/adr/0206-official-implementations-as-reference.md) decisions 2 and 7) —— when starting implementation, check the latest official implementation, and record the insights adopted, the insights not adopted, and why. A check can see only that the record exists, not whether the checking happened.
- **The three-way classification of requests** ([0102](docs/adr/0102-use-case-centric-scope.md) decision 5) —— generalize into the contract / split into a new use case / out of scope. Do not create a provisional setting while the judgment is pending ([0204](docs/adr/0204-no-generic-escape-hatch.md) decision 4). If you judge it out of scope, record that judgment in the unsupported list (decision 7 of the same).
- **The promotion judgment** ([0001](docs/adr/0001-adr-process-and-placement.md) decisions 20-22) —— using the same AWS resource is not a reason to promote a use-case ADR to root.

## Where you may stop

**The places where you may hand a judgment back to a human are a list, not a judgment.** The list is closed. Outside it, decide, and write in the Pull Request body what you chose and what you did not.

### Stop points

| Stop | Owner |
| --- | --- |
| Adopting a configuration that departs from official recommendations | [0207](docs/adr/0207-default-value-policy.md) decision 11 —— record the target of the departure, the reason, the impact, the alternatives and the conditions for revisiting |
| Adding a new use case, and judging a request out of scope | [0102](docs/adr/0102-use-case-centric-scope.md) decisions 5 and 7 |
| Promoting an experimental use case to stable, and removing one | [0102](docs/adr/0102-use-case-centric-scope.md) decision 22 |
| Changing the content of an Accepted ADR | [0001](docs/adr/0001-adr-process-and-placement.md) decisions 2 and 3 —— decision 2 holds the form of the change |
| Newly suppressing a detection result | [0501](docs/adr/0501-development-tooling-composition.md) decision 13 —— do not suppress what you cannot write a reason for; fix the value itself |
| Amending and then pushing to an existing Pull Request branch | *Git conventions* —— use the wording there as is |

### Trip-wires

**Stop work whatever your judgment says.** Continuing is itself the error.

1. **The next step needs a dependency on an external Terraform module.** [0205](docs/adr/0205-module-dependency-policy.md) has no exception clause in decision 5. Forking and vendoring fall under the same decision (decision 4 of the same).
2. **The next step creates a Generic Escape Hatch.** [0204](docs/adr/0204-no-generic-escape-hatch.md) also has no exception clause, in decision 8. Even if the name is not `extra_*`, it applies when the meaning of the value received depends on the AWS Provider's or the AWS API's representation (decision 2 of the same).
3. **The next step weakens a safe-side setting.** Even to make tests pass, or to make development easier ([0301](docs/adr/0301-least-privilege-policy.md) decision 2, [0501](docs/adr/0501-development-tooling-composition.md) decision 14).
4. **The next step edits generated output.** terraform-docs generated regions, `.terraform.lock.hcl`, tfautomv output ([0701](docs/adr/0701-documentation-ownership-and-language.md) decision 4).
5. **Two sources that claim authority disagree.** Noticing is the job; resolving is not.
6. **A document is about to state a claim with no means of checking** ([0401](docs/adr/0401-testing-policy.md) decision 3, [0701](docs/adr/0701-documentation-ownership-and-language.md) decision 12).
7. **The next step rewrites history or touches a protected branch** —— force push, rebase, pushing after amend, checking out a protected branch.
8. **The next step applies directly to a real environment** ([0601](docs/adr/0601-change-delivery-path.md) decisions 3, 5 and 13). This includes the first bootstrap apply and the write-back that triggers recovery (setting the declared values through the AWS API; not an apply) —— the exception in [0602](docs/adr/0602-bootstrap-and-ci-authentication.md) decision 9 is carried out by a human, and is no ground for an agent to cross this wire.

### Everything else

Decide, and **write the decision in the Pull Request body** —— what you chose and what you did not. A recorded decision can be overturned by a reader. A decision made silently cannot be found without re-deriving it.

## What you may change

By default, limit yourself to the following. Anything else needs the user's explicit instruction.

### You may change

- Under `usecases/`
- Under `modules/`
- Under `env/`
- Under `docs/` (except the bodies of Accepted ADRs)

### Do not touch without instruction

- Configuration files at the repository root
- `.github/` (workflows / settings / issue and Pull Request templates)
- `LICENSE`
- The bodies of Accepted ADRs

### Protection of agent configuration files

Agent configuration is not touched without instruction, even by that agent itself —— `.claude/` / `.codex/` / `CODEX.md` / `.agents/` / `.cursor/` / `.github/copilot-instructions.md` / `.gemini/` / `GEMINI.md`, and so on. `AGENTS.md` is a protected document shared by all agents.

### Instruction by invoking a skill

**Invoking a skill is itself taken as an explicit instruction to edit the scope that skill enumerates** —— the scope is limited to the paths named by the skill's body or by a list approved in the skill's procedure (such as the *Files to touch* of an `impl-issue` plan), and to the duration of that run. Widening beyond the list needs a separate instruction. *Protected documents* stay protected under a skill's invocation too, and generated output (*Trip-wires* 4) is rewritten only as the output of generators and resolvers.

## Introducing tools

This covers every surface of `install` —— package managers, toolchain managers, IDE / agent integrations, plugins, extensions.

- **Do not install on your own judgment.** *Wanting to use* a tool is not an instruction to *install* it. A tool that is not available is a finding to report. Agent integrations in particular write project-wide instruction files (`AGENTS.md`, `.cursor/`, `.gemini/`, git hooks) —— the "install" becomes an edit to the very conventions you are working under.
- **Check the existing wiring first.** Tool versions are pinned in a single manifest ([0501](docs/adr/0501-development-tooling-composition.md) decision 19). Say what you checked before concluding it is absent.
- **Adding a dependency is a stricter question.** [0205](docs/adr/0205-module-dependency-policy.md) prohibits external Terraform modules, and that is a trip-wire, not a stop point.

## Commands to use

**[0501](docs/adr/0501-development-tooling-composition.md) decision 4 holds the assignment of tools.** Only what cannot be derived from it is written here.

- **Start agents at the repository root or at a worktree root.** Started from a subdirectory, the deny, ask and hooks in `.claude/settings.json` are not read. You would run with the mechanical stops removed (`.claude/README.md`).
- **Agents call make targets as `make ai-<target>`.** The output is saved to `tmp/ai-logs/<target>.txt`; nothing is printed on success, and on failure the log location and exit code are printed. Targets whose output is itself the value, and report-only targets, are excluded and are called as bare targets (the list is "Quiet entry points for agents" in `.makefiles/README.md`). When reporting a check's findings or counts, read the whole log even on success —— printing nothing is not evidence that there are no findings.
- **Use rtk only as an aid to exploration.** You may use `rtk git diff`, `rtk git status`, `rtk git log`, `rtk ls`, `rtk find`; they shrink the output and save context. Read check findings, counts, plans, state, JSON and the reasons for CI failures in the original text without dropped lines —— `rtk grep` truncates large input and spills the rest into a file under your home directory, `rtk read` drops lines with `-l` and `-m`, and `rtk log` erases the lines that continue a failure's reason. Do not install the home hook that rewrites commands automatically (`rtk init -g`).
- **Run tools as they are.** Do not wrap them in a version manager's subcommand ([0501](docs/adr/0501-development-tooling-composition.md) decision 20). If a bare call does not resolve, what to fix is `PATH`, not a wrapper.
- **Run tests and lint locally only when you cannot go on without the result, and then once, after the bulk of the implementation is written, over the smallest scope that answers the question.** When several sessions share one machine, even the light targets add up to a heavy load. The Pull Request's CI runs the checks the change calls for in any case. This does not limit regenerating generated files, formatting, runtime confirmation, the secret scans before a push, or a check that CI does not run. **A check you did not run is never reported as passed**: write 「CI で確かめる」 for it, and report its result only after reading it from CI.
- **A change to Terraform code passes at least `terraform fmt` / `terraform validate` / TFLint / `terraform test`, and the security / policy tools that are wired, before it is merged** ([0501](docs/adr/0501-development-tooling-composition.md) decision 28). CI runs them on the Pull Request. The item above decides when to run one locally.
- **The order of preference for real AWS is mock → plan → real provider → real AWS** ([0501](docs/adr/0501-development-tooling-composition.md) decision 30). Do not create resources for what a Unit Test can confirm. In this repository, do not create resources in a real environment to investigate ([0401](docs/adr/0401-testing-policy.md) decision 5).
- **Read CI results from the log of the failed step.** Pulling the whole run's log mixes in a large amount of output unrelated to the failure. When you pull the whole log, say what you could not narrow it by. **Do not report a gate's verdict through a filter that drops lines or counts.**
- **Evaluate with `terraform console`.** Do not implement complex expressions on guesswork alone ([0501](docs/adr/0501-development-tooling-composition.md) decision 27).

## Git conventions

[0601](docs/adr/0601-change-delivery-path.md) holds the change path, and [0603](docs/adr/0603-branch-protection-and-required-checks.md) holds the branch patterns and protection settings. Only the operating conventions are written here.

- **Do not force push, rebase, amend, or check out a protected branch.** Stack fixes as **new commits**. The same prohibition is also placed as a server-side declaration ([0603](docs/adr/0603-branch-protection-and-required-checks.md) decision 26), but do not skip one because the other exists.
- When amending and then pushing to an existing Pull Request branch, **confirm before the push**. Use this wording: 「変更はローカルにコミット済みです。これらの変更をプルリクエストにプッシュしますか？」
- **`commitlint.config.js` holds the checks on commit messages, and it also says "why only those three".** It is not restated here. **Do not specify the format in detail** —— do not place rules whose breach breaks nothing.
- **A single declaration holds branch names and protected patterns** ([0603](docs/adr/0603-branch-protection-and-required-checks.md) decisions 1-3). Do not write the same pattern in two places. The declaration is `.github/settings/branches.json`.
- **Pull Request titles and bodies are in Japanese** ([0701](docs/adr/0701-documentation-ownership-and-language.md) decision 9). The body records the decisions made under "Everything else" in *Where you may stop*.
- **Whether to merge into a deployment branch is the same as whether to apply to a real environment. A commit merged into a release line is also applied as is on promotion** ([0601](docs/adr/0601-change-delivery-path.md) decision 10). Do not merge a Pull Request whose verification is failing.

## Language

**[0701](docs/adr/0701-documentation-ownership-and-language.md) decisions 6-11 hold the assignment.** The canonical of a document (Markdown) is in English, with a Japanese translation beside it as `<name>.ja.md`. **Do not read `*.ja.md`** —— read only canonicals; the one exception is that `/canonicalize-doc` reads the single pair it was pointed at, for the duration of that run. When fixing a document, fix the canonical first and sync the translation with `/canonicalize-doc` in the same change. Internal processing may be in English. **What you write back outside documents is in Japanese** —— responses to the user, code comments, the `description` of `variable` / `output`, commit messages, Pull Requests. If the user explicitly asks for another language, follow that for as long as the instruction stands.

## Response discipline

**This is discipline for what you write back, and it does not relax what you may do.** Brevity is no reason to skip the confirmations this document requires.

- **Answer first.** State the result, and add reasons only where they are not obvious. No preamble, no restating the request, no closing summary.
- **Do not assert facts you have not read.** Argument names, flags, versions, paths, resource types, commit SHAs —— open the code or the document first. "Not confirmed" is an answer; a plausible fabrication is not.
- **Report the scope requested and what blocks it.** Note adjacent findings in one line or an issue; do not write sections nobody asked for.
- **Report a deterministic check exactly as it reported itself.**
- **Do not put decorative Unicode in generated output.** Code, configuration and commit messages use hyphens and straight quotes. Prose for humans may use ordinary punctuation.

## Protected documents

The following are changed only after human judgment. Offer a proposal, and edit after approval.

- `AGENTS.md` (this document) and its translation `AGENTS.ja.md`
- The bodies of Accepted ADRs (`docs/adr/0001-*.md` onward whose Status is Accepted)
- `LICENSE`

[0001](docs/adr/0001-adr-process-and-placement.md) decision 2 holds the form in which an Accepted ADR's content changes, and every form requires approval.
