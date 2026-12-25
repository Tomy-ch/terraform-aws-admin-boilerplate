# ADR-0702: Make the repository operations substrate an independent area, implemented in Go

- Status: Accepted
- Date: 2026-09-16
- Scope: repository-wide
- Related: ADR-0001, ADR-0401, ADR-0501, ADR-0402, ADR-0302, ADR-0603, ADR-0103, ADR-0601, ADR-0503, ADR-0504, ADR-0606

## Context

ADR-0501 decision 4 assigned tools per failure mode of Terraform code. But there are check targets that table does not cover, and none of them currently has an owner.

- The structure of ADRs (the file naming convention required by ADR-0001's verification, the presence of metadata, the existence of the target of `Superseded by`)
- The CI definitions themselves (workflows, composite actions, and the conditions that trigger them)
- Dependency pinning (the targets of `uses:`, container images, tool versions)
- Branch operations (resolving the base, representing release lines)
- Reconciling the declaration and the actual state of protection settings (ADR-0603)
- Restricting outbound traffic from CI

These are checks not of the correctness of Terraform code but of **the repository's own structure and operations**. Adding them to the table of ADR-0501 decision 4 is a poor fit. That table states "who detects which failure mode of Terraform code", and the target is different.

On the other hand, if these are left alone, the verification ADR-0001 itself defined stays unexecuted. ADR-0401 decision 3 regards a decision that cannot be verified as incomplete, but the same state arises in the form where **not the decision but the checker is missing**.

Some of this can be covered by off-the-shelf tools (workflow syntax checks, template injection detection, secret detection). But no off-the-shelf tool exists for checks whose input is this repository's own declarations (reconciling the ruleset declaration with the actual state, detecting pin drift, the structure of ADRs). Only here is there an area that meets the first of the three conditions of ADR-0501 decision 3 (cannot be achieved with existing tools).

So an area for in-house implementation, its implementation language, and the discipline the checkers themselves must keep need to be decided. **A checker's failure shows up not as an error but as "green"**, so if the discipline is postponed, a state remains where checks that do not work look as if they work.

## Decision

### Area

1. Define the "repository operations substrate" as an area independent of the layers of ADR-0501 decision 4. Its targets are not the correctness of Terraform code but things that check or apply the repository's own structure, CI definitions, dependency pinning, branch operations, protection settings and outbound restriction. It also covers computing and validating the values that an entry point through which a human runs terraform locally passes to terraform. It also covers verifications that a human runs as the completion condition of a runbook, which read the state of the real environment and compare it with expectations. It also covers a CI plan job evaluating, with the plan role's credentials, the IAM policy documents of that plan against the same expectation table as that verification. It also covers operations that a human runs as steps of a runbook and that write to the real environment (hereafter, procedure execution). It also covers performing AWS writes outside Terraform declarations only through an approved manifest, recording them and reconciling them (`ops-migrate`; ADR-0606).
2. This area does not change the table of ADR-0501 decision 4. That table keeps the authority over verifying Terraform code. The operations substrate does not replace or supplement that table's layers.

### Boundary

3. Whether `terraform` can be run does not depend on whether the operations substrate exists. `terraform fmt` / `validate` / `test` / `plan` / `apply` must succeed, given the same arguments and values by a human, even when no part of the operations substrate works. In the entry points of checks and CI, the operations substrate may start terraform. In that case the invocation arguments are fixed per stage, and the operations substrate holds only computing the values passed to terraform, the order of invocation, and judging the output.
4. The reason for decision 3 is to keep a state where a failure of the operations substrate does not mean the infrastructure cannot be operated. What incident response needs is apply, not lint.
5. The operations substrate may be included in CI's required checks. What decision 3 requires is that terraform can be run without the operations substrate; it does not prevent adoption as a gate. Do not confuse the two.

### Implementation language

6. The implementation language is Go.
7. The reason is that the mechanism for AWS writes outside Terraform declarations (`ops-migrate`; ADR-0606) also operates AWS with the Go SDK, so **checks and writes to the real environment share one language runtime**. Writing the operations substrate in Go adds no language runtime. Choosing another language is a net addition. This is consistent with ADR-0205 decision 6 narrowing the targets of dependency management to providers and Terraform itself.
8. Do not implement in-house what an off-the-shelf single binary covers. The three conditions of ADR-0501 decision 3 apply to this area too.
9. At least the following use off-the-shelf tools. They are not targets of in-house implementation.

   - Workflow syntax and shell checks of `run:`
   - Template injection detection
   - Secret detection (ADR-0302 decisions 1 and 2)

### Shape

10. Adopt the shape where a declaration is placed in one place, apply writes it to each location, and the check fails on drift. Do not write the same value directly in several places.
11. **The check runs the same judgment as apply, without rewriting.** Do not implement check and apply separately. Separate implementations produce states that pass the check but break on apply, and the reverse.
12. Where possible, make the declaration itself the input of the check. Prefer structures where the declaration and the check read the same description.

### Check discipline

13. **When the check has zero targets, it does not exit as success.** It exits non-zero. Do not create a state where "the gate came off" and "passed" cannot be distinguished.
14. **Input that cannot be interpreted is treated as an error, not as something skipped.** A check is not allowed to silently narrow its scope.
15. A check that involves extraction reconciles the number extracted with a number obtained through an independent path. When one path breaks, it shows up as a difference in counts.
16. **Separate the check logic from the entry point, and give it tests.** When a checker stops checking, what is reported is not an error but green, so verifying the checker itself cannot be skipped. What ADR-0402 decisions 7-9 require of Policies applies to every mechanism in this area.
17. Test fixtures are built in a temporary directory. Tests do not take the repository's real files as input. A test that reads the real files passes or fails depending on the repository's content of the day, and stops being a test of the mechanism. However, a check that detects drift between a copy and its canonical may read the real file that is the canonical.
18. When a declaration that bypasses a check (a bypass) is provided, it meets all of the following.

    - An expiry is required. A bypass without an expiry is not allowed
    - The upper limit of the expiry is three months from the time of declaration. A far-future expiry cannot be distinguished from a permanent permission
    - Entries that have expired, exceed the limit, or **whose target does not exist** fail the gate
    - **An expiry arrives even if the declaration does not change, so this check also runs on a schedule.** With only Pull Request triggers, nobody hits an expiry

19. The checks of this area also follow ADR-0501 decision 26 and place authority in CI. Local hooks are designed on the premise that they are bypassed, and **no check that holds only in a hook is created**.

### Outbound restriction

20. Every CI job fixes the runner's outbound traffic to an allowlist in its first step. Only when the first step fails, the second step updates the apt index, adds to the apt source list, with top priority, the official mirror of another cloud not in that list, and checks with widening intervals whether the agent's distribution source responds; then the third step, with the same settings, retries once. The second step is fixed generated text, has a time limit, and its failure does not fail the job. If the third step fails, the job fails. A retry without an interval does not absorb fetch failures that last several seconds or more, or packages missing from the runner's apt index. A retry only against the mirrors the runner's list names does not absorb failures where they all fail to return a .deb at the same time. After the first three steps, the `if:` of a step with a status function (`always()`, `failure()`, `cancelled()`) has as its leading condition that the first or third step succeeded. A status function removes the implicit success condition, so without that leading condition, in a job where both the first and third steps failed, the step runs without the traffic restriction. `oidc-job-lint`, `contents-write-lint` and `required-check-lint` overlook the lines of the generated triple (the first step's `continue-on-error:`, every line after the second step's `name:`, and the third step's `if:`). What they overlook is limited to the lines that `make egress-check` requires to be identical, character for character, to the generated shape. The allowlist is held in the shape of decision 10: the declaration is `.github/egress.toml`, apply is `make egress-apply`, and the check is `make egress-check`. The allowlist of a job that runs Terraform includes the destinations called by the resource / data source types that root uses. `make egress-check` confirms that a block's `region` can be resolved in a use case's `reference/` root too. It fails if a reference root is missing or if a use case has no reference root (ADR-0401 decision 9). The reason is to fail an unresolvable shape in that use case's change before a CI root calls that use case.
21. Name resolution is also limited to the allowed domains. No sudo remains in steps after blocking starts. In a job where sudo remains, the traffic restriction itself can be removed from within a step. The second step of decision 20 is an exception: it is fixed generated text, and uses sudo only to check whether sudo is available (and finish without doing anything if it is not), update the apt index, and append to the apt source list (supplying the trailing newline and one line for the mirror the generated text selects).
22. The means is `bullfrogsec/bullfrog`. It blocks without a contract, and does not send connection records outside unless `api-token` is passed.
23. What this ADR states about the behavior of the means is read from the source of the version pinned by `.github/actions-pin.toml`. A Pull Request that bumps the version re-confirms those statements.

### Division of invocation

24. One invocation of the operations substrate has one purpose and starts only the tools for that purpose. Tools for different purposes (for example, `terraform` to make a plan, `aws` to place the full text, `conftest` to apply Policies) are not called in sequence within one invocation. make holds the order between purposes and the passing of values, and the operations substrate holds computing values and judging. However, the entry point for the set of checks a CI job calls (`check-set`) is an exception. The operations substrate holds the list of the set as a declaration, starts no tool other than make, and starts a child make exactly once, with the set's checks as goals, with `-k`. The child make holds the order between checks and the sharing of prerequisites. The operations substrate judges each check's pass or fail from the markers the child make leaves each time a check passes and from the child make's exit code. If the list were copied into make, the check that reads the list (`oidc-job-lint`) would have to parse make's text, and a misparse could not be detected. When one invocation carries several purposes, the handling of each purpose's failure is buried in one command, and each purpose can no longer be replaced or tested separately. Whether to skip a later purpose based on the result of an earlier one is also a judgment, and the operations substrate holds it. The later purpose's entry point takes the shape of reading the earlier purpose's result and finishing without doing anything. `ops-migrate` (ADR-0606) starts no external tool, and calls AWS with the Go SDK and GitHub over REST, using only settings the mechanism builds (ADR-0606 decision 7). plan, apply and reconciliation are one per invocation, and the owner holds the order between them and the passing of values through the workflow's dispatch inputs.
25. A make recipe holds only calling the operations substrate and tools in a fixed order, and light conditional branching. Judgment, computation, loops, and scripts that perform specific processing are not placed in recipes. As soon as a recipe holds a processing script, that mechanism is replaced as a whole with the operations substrate's Go. Tests are held by the operations substrate's Go tests, and no tests are written in `.mk`. A canary that confirms a check fails on input it should fail on is run by the operations substrate's Go that runs that check, before the main scan, within the same invocation. If the canary fails, it fails without running the main scan. A canary is not placed separately as a make target. The recipes called by the write job of ADR-0601 (change-delivery-path) decision 18 are not replaced with the operations substrate, because that job installs no tools; they take the shape of calling commands present on the runner (`git`, `gh`) in a fixed order.
26. The verifications and procedure execution of decision 1 may start `aws` as the tool for that purpose. For procedure execution only, `gh secret set` may be started to place secrets in a GitHub environment, and `gh secret list` to confirm they were placed, with values passed on standard input. The operations a verification starts are limited to reads (get, list, describe, head, simulate for permission evaluation, and reads whose verb is not of this form that the operations substrate names in a closed list per entry point). Naming is by exact match of the operation name, not allowed by prefix or wildcard. Named operations are limited to those whose access level in the Service Authorization Reference is Read or List. make holds unsetting the environment variables that change credentials and passing the profile and region to use, and the list of variables to unset is the same one used by the entry point through which a human runs terraform. If no profile is passed, the operations substrate finishes as a failure without performing verification or procedure execution. Because it uses real-environment credentials, it runs on the host (the same reason as ADR-0504 decisions 1 and 3). However, the verification in which a CI plan job evaluates the plan's documents runs on that job's runner, with the plan role's profile. The operations this verification starts are limited to evaluating the documents passed (simulate-custom-policy) and reading the ARNs used for evaluation and the caller. The published log shows only counts per category and a summary of rows that differ from expectations (role, Action, expectation, reason), and does not show resource ARNs or context values (ADR-0602 decision 13). `ops-migrate` does not start `aws` (decision 24). On the runner of the CI ops job, it obtains the credentials of the role for ops use itself from the GitHub Actions OIDC token (ADR-0606 decision 12). Procedure execution may read, with the same reads as verification, the record Bucket's name and key ARN to place them as secrets in the ops environment, and pass them to `gh secret set` on standard input.
27. Within one invocation, procedure execution confirms the prerequisites and current state with reads, shows the diff to write, receives a human confirmation input, writes, and confirms the result with reads. The write operations it starts are held by the operations substrate as a closed list per entry point, and no operation outside the list is built. If the current state is already the desired state, it finishes as success without writing anything; if a prerequisite is broken, it finishes non-zero without writing. Irreversible operations and operations bound by ordering with apply require typing the project name as the confirmation input. Procedure execution that confirms a rejection sends only requests that change nothing if not rejected (such as deleting or stopping a nonexistent name), confirms the result by the rejection in the request's response, and does not re-read after the write. The reason is that a request that changes nothing has no diff to re-read, and the desired state (being rejected) is not determined by reading the current state. Before sending, it confirms with reads the premise that the request changes nothing (such as the name not existing), and if that is broken, it does not send. It holds a closed list of write operations, and although the request is not an irreversible operation, the confirmation before sending a request that should be rejected requires typing the project name. If standard input is not a terminal, it does not write. Values that are secrets are read from the terminal without leaving them in arguments or shell history, and passed to aws through a temporary file whose permissions are limited to the owner. A runbook names the make entry point and does not copy commands. The reason is that a step where a human assembles values and copies commands detects neither mis-assembly nor skipped steps. Writes to the real environment are run by a human, and agents do not start procedure execution (the same reason as AGENTS.md trip-wire 8). Among AWS writes outside Terraform declarations, those with no procedure execution entry point are written by `ops-migrate` through the CI path, only as rows of an approved manifest (ADR-0606). In place of a human confirmation input, this path accepts as approval the environment's approval or, depending on the env, a merge to the deployment branch (ADR-0606 decision 12), and holds the reads before writing and the records after it per row. When a procedure execution entry point is moved to this path, it is revised per entry point as ADR-0606 decision 2 states.

   Procedure execution that measures which resources of an actual request an authorization condition takes effect on is limited to the following shape. The closed list of write operations is: creating a disposable role with a fixed-prefix name and its inline policy, assuming that role, creating the resources needed as targets of the request, requests that change nothing if not rejected, and deleting what was created. The operations substrate fixes the candidate statements and requests per entry point and does not take them from arguments. Before creating, it confirms with reads that no resource with the same prefix exists; on both completion and interruption it deletes what it created, and confirms the deletion by re-reading. The premise that a request changes nothing is confirmed by a role without the request's permission being rejected; if it is broken, it cleans up without judging. The confirmation input requires typing the project name. This procedure execution is not a test layer of ADR-0401 decision 4, is not run in CI, and its result is written as fact, together with the measurement date and the shape of the request, in the ADR that records the candidate statements.

## Alternatives considered

### Option A: Implement in TypeScript

Handling YAML, TOML and JSON is adequate, and the code is small. But this repository has no Node.js runtime, and adopting it adds one language runtime. The mechanism for AWS writes outside Terraform declarations (ADR-0606) operates AWS with the Go SDK, so in the end there would be two. The content of the checks has no TypeScript-specific requirement, and no ground justifies the net addition.

### Option B: Implement in shell scripts

No extra runtime is needed, and startup in CI is fast. But the checks in this area center on reading the structure of YAML, TOML and JSON, which in shell becomes chains of external commands. It is hard to meet decision 16 (separating check logic and testing it), and implementing decision 14 (treating uninterpretable input as an error) also becomes fragile.

### Option C: Have no operations substrate, and limit to what off-the-shelf tools cover

No implementation assets are added. But the verification ADR-0001 itself defined, reconciling the ruleset declaration with the actual state, and pin drift detection all take this repository's own declarations as input, so no off-the-shelf tool exists for them. As a result, the state of ADR-0401 decision 3 (only the norms remain while the checker is missing) continues.

### Option D: Use `step-security/harden-runner` as the means of outbound restriction

The free version blocks only in public repositories; in private ones the step stays green without blocking. There are failures where connections to allowed destinations fail right after blocking starts, and where the job remains without reporting completion after all steps finish.

### Option E: Use GitHub's native egress firewall as the means of outbound restriction

The version for hosted runners is a technical preview, and changes to the configuration format have been announced.

### Option F: Implement the means of outbound restriction in-house

It carries the ongoing cost of following changes to the runner's DNS configuration (rewriting `/etc/resolv.conf` through an egress proxy). It falls within the range that off-the-shelf tools cover under decision 8.

### Option G: Write tests targeting make recipes as Go tests of the operations substrate

Fix the behavior of recipes with Go tests, in forms such as expanding a recipe with `make -n` and counting arguments, or placing fake tools and actually running the recipe. The way the tests are written follows the discipline of decision 16. But tests are needed because the recipe has judgments, branches and loops, and putting the tests in Go leaves those judgments in the recipe. Where the judgment lives splits between make and Go, and the Go tests become tied to the details of make's expansion and execution. If recipes are only sequences of invocations, no behavior to confirm remains in them, and these tests become unnecessary.

### Option H: Move existing `.mk` tests while keeping them as a time-limited exception

List the `.mk` tests, exclude them from the check during the time limit, and remove them from the list each time logic is moved. The check can be made required before the move. But the list justifies the very shape of placing tests there until the time limit, and becomes a precedent that allows additions of the same shape even under the new rule. If the tests are removed in the same change that moves the logic, and the check is applied to the range already moved, no exception is needed.

### Evaluation

| Axis | Option A: TypeScript | Option B: Shell | Option C: None | Adopted: Go |
| --- | --- | --- | --- | --- |
| Security | Medium | Medium | Low (declaration and actual state keep drifting) | High |
| Testability | Medium | Low (hard to separate) | Low (checker missing) | High |
| Contract Clarity | Medium | Medium | Low | High |
| Scope Control | Low (net runtime addition) | High | High | Medium (aligns with a language that comes anyway) |
| Maintainability | Medium | Low | High | Medium |

## What is deliberately given up

- The small implementation footprint of having no operations substrate
- Minimizing the amount of check code
- Operations completed by local hooks alone
- The convenience of writing processing scripts inside `.mk`
- A means of fixing recipe behavior with tests. Recipes are only sequences of invocations and are given no behavior to confirm

## Guarantee scope

- Guaranteed: each `terraform` command succeeds even when the operations substrate does not work. Wired parts of the operations substrate have tests. A check does not report success while having no targets
- Not guaranteed: the absence of structural errors the operations substrate does not detect
- Not guaranteed (decision 25): that `.mk` has no processing scripts or tests. Review holds this
- Not guaranteed (decision 26): that the verification table covers every completion condition of the runbook. Review holds the correspondence
- Not guaranteed (decision 26): that the access level of named operations is Read or List. Review of a change that adds a name checks it against the Service Authorization Reference
- Not guaranteed (decision 27): that the entry points cover every write step of the runbook. Review holds the correspondence
- Not guaranteed (decisions 20-22): narrowing by port. bullfrog judges by destination IP, so any port on an allowed domain's IP can be reached, and so can other hosts sharing the same IP. `*.example.com` allows together destinations whose numbered part varies. Destinations the agent allows by default (the runner's result and cache stores) do not appear in the declaration
- Not guaranteed (decision 20): that the third step spans agent fetch failures that persist on the same runner. While the distribution source returns 403 only to that runner, or that runner cannot connect, the verification (if the second step runs it) and the third step both fail, and the job fails. Other runners in the same run at the same time could fetch (all 15 cases from 2026-12-01 to 12-20 that failed through the third step). This failure is absorbed by re-running the job on another runner, and there is no automatic re-run. If more than 10 runs fail through the third step in 14 days, revisit automatic re-runs
- Accepted limitation (decision 22): this repository does not guarantee continued upstream maintenance. The agent has no SLSA provenance and is verified only by the sha256 that the action's SHA pins. Before blocking, `nftables` is fetched with `apt-get` without version pinning. When the first step fails, the second step updates the apt index and adds the official mirror of another cloud (`us-east-1.ec2.archive.ubuntu.com` if `azure.archive.ubuntu.com` is in the list, otherwise `azure.archive.ubuntu.com`) to the apt source list with top priority, before the third step retries (decision 20). apt checks a .deb fetched from the added mirror against the index hash, and fails the install if it does not match. It does not move to other mirrors (confirmed with apt 2.8.4; not confirmed with the runner's apt version). Failures where the added mirror too fails to return a .deb at the same time, and failures in the runner-side path, are not absorbed. The agent distribution source the second step checks is a copy of the version named by the fetch script of bullfrog's version. The check is a separate request from the third step's fetch, so fetch failures that occur independently per request are not absorbed. The second step uses up to 2 minutes. This is added to the time the first step spent failing (up to about 4 minutes when the apt mirror does not respond, as observed on 2026-12-01), and is used within the job's `timeout-minutes`. If the first step fails after starting the agent, the second step sees there is no sudo and finishes without doing anything, and the third step may fail on installing after sudo has been removed. It fails safe, but loses the path where success comes from the readiness marker of a late-starting agent. It is dedicated to GitHub-hosted Ubuntu runners

## Verification

- Static Analysis: the terraform arguments the operations substrate starts are fixed per stage (decision 3; each tool's tests fix the argument sequence)
- Static Analysis: each part of the operations substrate has tests (decision 16)
- Tests of each mechanism: exit non-zero on input with zero targets (decision 13)
- Tests of each mechanism: return an error on uninterpretable input (decision 14)
- Tests of each mechanism: check-set passes the set's checks to one child make, and fails on a check without a marker, a child make failure, and an empty set (decision 24)
- Tests of each mechanism: the aws operations a verification builds are limited to read verbs or reads named by that entry point. Naming is by exact match, and it does not start another operation with the same prefix or start in an entry point that did not name it. If no profile is passed, it finishes as a failure without performing verification or procedure execution (decision 26)
- Tests of each mechanism: the write operations procedure execution builds are limited to that entry point's list. It does not build writes when there is no confirmation input, when a prerequisite is broken, or when standard input is not a terminal. It does not build writes when already in the desired state (decision 27)
- `egress-check`: fails when a job with steps has no bullfrog step; when it is not the first step; when the second step is not the generated shape that, only when the first step fails, updates the apt index, adds an apt source and checks the agent distribution source; when the third step is not the shape that runs with the same settings only when the first step fails and fails the job on its own failure; when the `if:` of a step after the third step with a status function does not lead with the success of the first or third step via `&&`, or has `||` outside the parentheses after it; when a line naming a status function is outside a readable `if:` expression; or when it deviates from the generated `with:` containing `enable-sudo: false` (decisions 20 and 21). It also fails when a resource / data source type that a declared root uses by following modules does not match a declared type; when the allowlist of the job that runs a root lacks the destinations of a type the root calls; when a job that allows a type's destinations is not named by any root; when the job-root pairs that the CI plan / apply entry points run disagree with the job-root pairs the declaration names; when the region where a root places a type's resource / data source (the literal of the block's `region` argument; for a block without one, the single region of the root's aws provider) has no destination of that type containing that region; when no root places that type in the region of a type's region-containing destination; or when a block's `region` argument is not a literal in the form of a region. However, destinations of global services whose region AWS fixes (organizations.us-east-1.amazonaws.com, ce.us-east-1.amazonaws.com) are held by the operations substrate as a closed list and excluded from this reconciliation (decision 20)
- Tests of `lib/harden`: run the second step's `run:` with sudo, timeout, apt-get, tee, curl, sleep and the location of the apt source list replaced, and confirm that it finishes without doing anything if there is no sudo, continues even if the index update fails, adds to the apt source list only the one line of the mirror matching the cloud the list names, after supplying the trailing newline, finishes as soon as the check of the agent distribution source passes, and finishes non-zero if none pass. Also confirm that the worst-case time recounted from the text fits within the second step's time limit (decisions 20 and 21)
- Scheduled run: the expiry check of bypass declarations runs independently of Pull Request triggers (decision 18)
- Review: decisions 8 and 9 (do not implement in-house what off-the-shelf tools cover) cannot be judged by machine. They are review points for Pull Requests that add to the operations substrate
- Review: decisions 22 and 23 (the behavior of the means) cannot be judged by machine. They are review points for Pull Requests that bump the version of `bullfrogsec/bullfrog`. This includes that the URL of the agent distribution source the second step of decision 20 checks matches the fetch URL (including the version) of that version's `action/scripts/download_agent.sh`
- Review: in decision 24, that one invocation has one purpose cannot be judged by machine. In decision 25, that `.mk` has no processing scripts or tests cannot be judged by machine either. They are review points for Pull Requests that add make recipes or parts of the operations substrate

## Consequences

- This repository comes to hold the Go toolchain. Its version is pinned per ADR-0501 decision 19.
- ADR-0001's verification is given an executor for the first time.
- Each addition to the operations substrate needs tests of that mechanism itself.

## Conditions for revisiting

- When the mechanism for AWS writes outside Terraform declarations (ADR-0606) comes to be written in something other than Go, and the only reason for Go becomes the check operations substrate
- When an off-the-shelf tool that covers this area's checks appears
- When the size of the operations substrate can no longer be managed in a single language and directory
- When GitHub's native egress firewall for hosted runners reaches public preview or later and becomes usable in this repository (decision 22)
- When bullfrog stops being updated, or advisories about sudo or DNS bypass remain unfixed (decision 22)
- When bullfrog comes to retry agent fetching and package installation with waits and alternative sources (remove the second and third steps of decision 20 and the leading condition of steps with status functions; at the same time, remove the exception by which `oidc-job-lint`, `contents-write-lint` and `required-check-lint` overlook the lines of the generated triple)
- When the apt of GitHub-hosted runners stops reading `/etc/apt/apt-mirrors.txt` as a source list (the one line the second step of decision 20 adds stops taking effect; the second step leaves a warning in the run log, but the check does not fail)
- When the entry points for measuring authorization exceed three and common parts of candidate statements, requests and judgment become visible, revisit whether to consolidate them into a general entry point that reads a declaration.
