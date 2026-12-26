# ADR-0501: Compose verification and operations tools from existing tools

- Status: Accepted
- Date: 2026-10-21
- Scope: repository-wide
- Related: ADR-0101, ADR-0103, ADR-0202, ADR-0205, ADR-0206, ADR-0301, ADR-0302, ADR-0401, ADR-0402, ADR-0503, ADR-0601, ADR-0603

## Context

ADR-0401 defined the test layers and the failure modes they must detect, but in decision 14 it deliberately does not fix the form of implementation. Until the form is decided, no layer has an answer to "who checks this", and the decision stays incomplete (ADR-0401 decision 3).

Terraform itself provides `fmt` / `validate` / `test` / `plan` / `show`, and has none of the following.

- Detection of Provider-specific misconfiguration
- Detection of security misconfiguration
- Enforcement of repository-specific architecture policy
- Visibility of cost impact
- Generation of state migration candidates for resource renames / moves
- Continuous updates of dependency versions
- Verification of the behavior of the real system

Filling these with in-house implementations means maintaining, indefinitely, implementation assets unrelated to what ADR-0101 prioritizes (safety, reproducibility, testability). On the other hand, lining up tools without a policy makes several tools report the same failure mode, and nobody decides which tool is the authority for that layer. Read in reverse, ADR-0401 decision 2 demands "one authority per failure mode".

Security is different. Misconfiguration rules are written independently per tool, and a rule one tool lacks exists only in other tools (for example, disabling S3 ACLs (BucketOwnerEnforced) is absent from Trivy and present in Checkov). If one tool is made the authority, the gaps in that tool's rule set become gaps in the guarantee scope as they are.

In addition, the AWS Provider schema changes with the version. Guessing an argument from memory produces an error that is not detected until it runs.

## Decision

### Principles

1. Do not try to achieve quality assurance, maintenance, security, testing, refactoring and dependency management with Terraform alone. Combine mature existing tools.
2. Do not reimplement functions that the Terraform CLI provides with external tools.
3. Consider implementing an in-house tool only when all three of the following hold.

   - Existing tools cannot achieve it
   - It has value specific to this repository
   - It is used continuously

### Assignment of tools to layers

4. Tools are assigned to the layers of ADR-0401 decision 4 as follows. Each layer has one authority. However, Static Analysis is split in two by scope as decision 5 says, and Security uses several tools together, each as a gate, as decision 6 says.

   | Layer | Tool | Real AWS |
   | --- | --- | --- |
   | Syntax | `terraform fmt` / `terraform validate` | Not needed |
   | Static Analysis | TFLint (with tflint-ruleset-aws when the AWS Provider is used). The conventions on the structure of this repository's source are Conftest / OPA (input is JSON built from the HCL source. Decision 5) | Not needed |
   | Security | Trivy / Checkov / KICS / Semgrep CE (decision 6) | Not needed |
   | Unit | `terraform test` (mock provider. `command = plan` is the default, and `command = apply` is used only to check values that plan does not determine) | Not needed |
   | Contract | `terraform test` | Not needed |
   | Policy | Conftest / OPA (input is `resource_changes` of the plan's JSON representation. Decision 8. The OPA CLI (`opa test`) owns the tests of the Policy, Conftest owns its application, and the OPA version is aligned with the one built into Conftest) | Not needed |
   | Integration | None. It does not run in a real environment (ADR-0401 decision 5). The kinds of failure it would carry are watched by `terraform plan` in CI, `terraform apply` after merge to a deploy branch, and the Drift row below (decision 10) | - |
   | E2E | None. It does not run in a real environment (ADR-0401 decision 5, decision 10) | - |
   | Cost | Infracost | Not needed |
   | Drift | `terraform plan -detailed-exitcode` (judged from `resource_changes` and `resource_drift` in the plan's JSON. ADR-0601 decision 12) | Needed |

5. TFLint is placed as a complement to `terraform validate`, not a replacement.

   The authority of Static Analysis is split by scope. TFLint owns general misconfiguration and conventions beyond formatting. Conftest owns the conventions on the structure of this repository's source — the layer rules of ADR-0102 decisions 14, 17 and 18, the composition of the usecases a root calls in ADR-0604 decisions 2-4, the invariants of the backend configuration (including the key and lock file of ADR-0604 decisions 7 and 8), the order of resource creation (`depends_on`, which the use case's ADR decides), and the detection of code execution in ADR-0103 decisions 9-11. The placement of roots (the location, under `env/`, of the directories that hold `*.tf` in ADR-0604 decision 5) is owned by the repository operations substrate (ADR-0702 decision 1), together with the coverage of the per-root CI jobs. The same convention is not written in both. The input of Conftest for this purpose is JSON built from the HCL source, kept separate from the input of the Policy layer (decision 8, ADR-0402 decision 11). The reason is that these conventions either do not appear in the output of `terraform show -json` (the backend configuration, the order of resource creation), or the check would be limited to the modules reached from the planned root. Detection of code execution is placed on this input because some components run during plan, and taking `terraform show -json` as input would allow the execution before the judgment (ADR-0103 decision 11).

   That JSON is built by the operations substrate (ADR-0702 decision 1), which reads the HCL source as a syntax tree. In addition to the block structure, it records for each attribute expression whether it is a literal value, a sequence of references, or a function call. The operations substrate holds no knowledge of the rules (declarations, layers, parent types), and Rego owns the judgment of the rules. The reason is that Conftest's HCL parser returns expressions as strings, and those strings leave forms in which a reference cannot be told apart from characters inside quotes, comments, and template directives. The operations substrate compares the set of files it read with an independent scan, and raises an error when the input has 0 items or when a file cannot be parsed as syntax (ADR-0702 decisions 13-15). JSON configuration (`.tf.json` and the like) fails as unsupported input, as ADR-0103 decision 11 says. This operations substrate meets the three conditions of decision 3 — the existing tool (Conftest's HCL parser) does not pass expressions as a syntax tree, the rules are specific to this repository, and it is used in every Static Analysis check. Conftest and the library that reads the HCL syntax tree are already in use, so the tools do not increase.

   However, the check that the declaration of protection settings (ADR-0603 decision 4) matches the **values** in the Terraform source is owned by the repository operations substrate (ADR-0702 decision 1). Its subject is that the declaration of environments and the environments named by the trust conditions of the `deployment-identity` roles match exactly, with nothing missing and nothing extra. From the source, this check reads only `source`, to identify the modules that call `deployment-identity`, and the literal values of the attributes that decide the environment names. It holds no conventions on the structure of the source. It raises an error when a value is not a literal and cannot be read, when a configuration file in an unreadable format exists, or when the number of identified modules disagrees with a count taken independently from the text of the source (ADR-0702 decisions 14 and 15).
6. Security **uses tools whose rules come from different origins, and makes all of them gates.** Even if the subject is the same, a tool whose rules are written by a different party is brought in as a separate tool.

   | Tool | Origin of the rules |
   | --- | --- |
   | Trivy | Aqua Security (trivy-checks) |
   | Checkov | Prisma Cloud (Bridgecrew) |
   | KICS | Checkmarx |
   | Semgrep CE | semgrep-rules (not placed in the repository; fetched at run time) |

   The gate threshold of each tool is owned by the check definitions (`.makefiles/`) (decision 14). When several tools report the same misconfiguration, do not make one of them the authority and silence the others. Fix the value, or place the suppression of decision 13 in each tool that reported it.

   The criterion for adding a tool is that the origin of its rules differs from every existing one. A tool with the same origin (one that imports the same rule set) is not added.

   <!-- sonarcloud:begin -->
   SonarCloud is used alongside as a non-authoritative aid, to report maintainability viewpoints (duplication, complexity) that no layer in the table of decision 4 holds. It is not a required check (`ci-gate` of CI Gate does not stop a merge). The check fails if a finding newly reported by the PR analysis has an impact severity of BLOCKER or HIGH. The quality gate result alone does not fail it. When a finding overlaps with the Security tools (decision 6) or TFLint, the judgment follows the tools in the table of decision 4. SonarCloud needs external credentials and, for a private repository, costs money depending on the size analyzed, so the operations substrate holds a means for a derived repository to remove it.
   <!-- sonarcloud:end -->

   <!-- github-code-security:replace-begin -->
   OpenSSF Scorecard is used alongside as a non-authoritative aid, to report the supply-chain hygiene of the repository (pinning of references, token permissions, dangerous workflows and so on) periodically. It is not a required check, and its score does not stop a Pull Request. The results are sent to code scanning as SARIF and are not sent to OpenSSF's public API — publishing requires the API's condition that limits the job's steps to specific actions, and this repository's jobs, which begin with the runner containment steps (ADR-0702 decisions 20-23), do not meet it. The upstream action runs in docker, and under the runner containment the daemon's mount of host paths is refused, so the CLI is run directly (ADR-0503 decision 7). When a finding overlaps with zizmor, Trivy, or the check on pinning of references, the judgment follows those.
   <!-- github-code-security:replace-with -->
   <!-- = OpenSSF Scorecard is used alongside as a non-authoritative aid, to report the supply-chain hygiene of the repository (pinning of references, token permissions, dangerous workflows and so on) periodically. It is not a required check, and its score does not stop a Pull Request. The results are placed in an artifact and are not sent to OpenSSF's public API — publishing requires the API's condition that limits the job's steps to specific actions, and this repository's jobs, which begin with the runner containment steps (ADR-0702 decisions 20-23), do not meet it. The upstream action runs in docker, and under the runner containment the daemon's mount of host paths is refused, so the CLI is run directly (ADR-0503 decision 7). When a finding overlaps with zizmor, Trivy, or the check on pinning of references, the judgment follows those. -->
   <!-- github-code-security:replace-end -->

   <!-- github-code-security:begin -->
   CodeQL is used alongside as a non-authoritative aid, to look at the operations substrate in `scripts/` and the workflows in terms of data flow from untrusted input to execution, paths, and credentials. The Security tools (the table of decision 6) and zizmor look at textual rules, so nothing follows the data flow. It is not a required check, and its findings do not stop a Pull Request. It runs weekly, and the results are sent to code scanning as SARIF. When a finding overlaps with Semgrep CE, zizmor, or golangci-lint, the judgment follows those. CodeQL and sending SARIF to code scanning require GitHub Code Security for a private repository, so the operations substrate holds a means for a derived repository to remove them. After removal, the scans that produce SARIF themselves remain.
   <!-- github-code-security:end -->

   <!-- github-code-security:replace-begin -->
   For scanning the tool runner image (ADR-0503 decision 4), Trivy is used alongside as a non-authoritative aid, to report known vulnerabilities in the OS packages of the built image and in the tools put into the image. Trivy's dependency scan looks only at lockfiles, and its misconfiguration scan looks only at the text of the Dockerfile, so nothing looks at the built contents. It is not a required check, and its findings stop nothing. It runs weekly, and the results are sent to code scanning as SARIF.
   <!-- github-code-security:replace-with -->
   <!-- = For scanning the tool runner image (ADR-0503 decision 4), Trivy is used alongside as a non-authoritative aid, to report known vulnerabilities in the OS packages of the built image and in the tools put into the image. Trivy's dependency scan looks only at lockfiles, and its misconfiguration scan looks only at the text of the Dockerfile, so nothing looks at the built contents. It is not a required check, and its findings stop nothing. It runs weekly, and the results are placed in an artifact and the job summary. -->
   <!-- github-code-security:replace-end -->

   The scan of agent configuration (Trustabl) is used alongside as a non-authoritative aid, to report dangerous shapes in the agent and skill definitions and MCP declarations under `.claude/` and `.codex/`. It is not a required check, and its findings stop nothing. It runs weekly. The rule set is fetched at run time, and its version is fixed in the check definition. The tool is not given permission to write to code scanning or Pull Requests, and findings appear only in the job summary and an artifact. When the rules cannot be fetched and the scan cannot stand, the job fails instead of saying there are no findings.
7. Static Analysis / Security / Unit / Contract / Policy complete without AWS credentials (ADR-0401 decision 6). Unit Tests use `mock_provider` / `mock_resource` / `mock_data` and do not depend on the real AWS API.
8. The input of Policy Tests is `resource_changes` of the plan's JSON representation (the exception is ADR-0402 decision 11). Without credentials it is taken from `test_plan` of `terraform test -json -verbose` under the mock provider, and for a real plan from the output of `terraform show -json`. The former is not a versioned, documented format, so the Policy checks `plan_format_version`. This meets the requirement of ADR-0401 decision 14.
9. Do not confuse Unit Tests with Policy Tests. Verification of the logic that derives configuration from input (defaults, conditional branches, `for_each`, ARN assembly) is Unit, and enforcement of architecture invariants (no public access, no wildcards, encryption required) is Policy. The same property is not written in both.
10. Do not place tools that create resources in a real environment to examine them (drivers that put external verification between apply and destroy, Terratest, `terraform test` with a real provider). The kinds of failure of Integration and E2E are watched at the places in the table of ADR-0401 decision 5 (plan in CI, apply on the deploy branch, drift detection). What is not watched there is recorded as not guaranteed by the ADR of the use case that holds it (ADR-0401 decision 12).

### Placement of tests

11. Tests are placed in `tests/` under their subject. This is the same for usecases, general modules, and modules in `internal/` (ADR-0102 decision 12). Only usecases have a public contract (ADR-0102 decision 13), so Contract Tests are placed in the usecase's `tests/`.

    ```text
    usecases/<use-case>/
    ├── main.tf
    ├── variables.tf
    ├── outputs.tf
    ├── internal/<module>/
    │   └── tests/
    └── tests/
        ├── defaults.tftest.hcl
        ├── validation.tftest.hcl
        ├── contract.tftest.hcl
        └── behavior.tftest.hcl
    modules/<module>/
    └── tests/
    ```

12. Do not mix tests that create resources in real AWS with tests that do not in the same file.

### Suppression

13. Suppressing check results (TFLint / Trivy / Checkov / KICS / Semgrep / Conftest / zizmor / Terraform warnings) is allowed only when all of the following hold.

    - The unit of suppression is the pair of finding ID and target path, not a rule or a scanner. However, only when the rule itself fundamentally conflicts with this repository's policy or with another check, and no target can satisfy it by fixing the value, may the rule be suppressed as the unit. Even then, write what it conflicts with and the condition for withdrawal at the place of suppression
    - Each entry states "why it is acceptable". What cannot be given a reason is not suppressed; fix the value itself
    - Delete it when the conditions change. Do not make it a permanent allowlist
    - When a tool cannot express the pair of finding ID and target path in an external configuration file, use an inline suppression attached to the target file or resource. An inline suppression also names the finding ID, and writes the reason and the condition for withdrawal at the same place. Forms that take no ID (those that exclude only a path or only a block) and forms in which neither the ID nor the target can be read (result hashes) are not used
    - When a tool has neither a finding ID nor inline suppression (Terraform warnings), the suppression is placed in the declaration that the gate judging that finding reads. The diagnostic heading (`summary`) is the finding ID, and the target is named by the file path, the enclosing block, and the diagnostic body. Line numbers are not part of the target. Each declaration states the number of hits, the reason, and the condition for withdrawal, and a declaration whose hit count does not match (including 0) fails the gate
    - When several tools report the same misconfiguration and it is accepted without fixing the value, a suppression is placed in each tool that reported it, with the same reason. The canonical reason is placed in one location (a use-case ADR or the module's `README.md`), and each suppression points there

14. Do not skip checks unconditionally. Do not weaken safe-side settings (blocking public access, encryption, limiting IAM, limiting security groups, `validation`) to make testing or development easier. When needed, treat it as a design change (ADR-0102 decision 5).

    Do not reduce checks or loosen gate thresholds on the grounds of the simplicity of CI and the tool composition — the number of tools, the number of jobs, run time, short configuration. The threshold values are owned by the check definitions (`.makefiles/`), not by this ADR. A change that loosens a threshold is treated as a change to this decision. The criteria for what goes into the required checks are owned by ADR-0603 decisions 9-11. Removing duplication to keep one authority (decisions 4 and 5) is outside the scope of this item. Reducing the Security tools (decision 6) is within the scope of this item.

### Refactoring

15. tfautomv may be used to generate candidate `moved` blocks for renames and moves of resources / modules. A human judges whether to adopt each candidate. The responsibility to provide the migration means that ADR-0202 decision 6 requires does not move to the tool.

### Dependency updates

16. Dependabot continuously proposes updates to GitHub Actions, Docker images (Dockerfile and compose), and Go modules. Terraform itself and the other tools that the manifest (decision 19) pins are not covered by Dependabot, so `make tool-cooldown-outdated` reports new upstream versions and a human takes them in. Provider versions (the canonical of ADR-0205 decision 9) are not put on Dependabot either, and `make tool-cooldown-outdated` reports them. The reason is that Dependabot does not run the step that regenerates the root locks from the canonical.
17. Update proposals have a cooldown. Its number of days is not shorter than the window applied when taking in updates of that ecosystem (the window for re-resolving digests / SHAs, and the window of the gate for taking in Go modules). If it is shorter, proposals that cannot be taken in open first.
18. Do not auto-merge update PRs. Passing the verification of ADR-0601 decision 2 is the condition.

### Version pinning and execution

19. The versions of the tools this ADR names are pinned in a single manifest at the repository root. Tools that are not pinned are not used in CI's required checks.

    However, tools that upstream distributes as container images and that run in that image per ADR-0503 decision 4 are not put in the manifest. Where their versions and digests live is owned by ADR-0503 decision 10. The Semgrep CE rule set is fixed to a semgrep-rules commit in its check definition (`.makefiles/security/semgrep.mk`), and is fetched at run time without being placed in the repository. The reason is that the [Semgrep Rules License v1.0](https://semgrep.dev/legal/rules-license) does not allow redistribution of the rules.
20. Tools are run as they are (bare). The form that wraps them in a version manager subcommand (`<manager> exec -- <command>`) is not used locally, in hooks, or in CI recipes. When wrapping seems necessary, the remedy is fixing `PATH`, not adding a wrapper.

### Referring to the Provider specification

21. Do not guess the arguments of AWS Provider resources / data sources from memory. When something is unclear, confirm the current specification in the following order.

    1. Terraform MCP Server
    2. Terraform Registry
    3. Provider Documentation

22. This decision sets the means of reference, and does not replace the recording obligations that ADR-0206 decisions 7 and 8 impose.

### Tools that are not CI gates

23. The following are development aids and are not included in CI's required checks.

    - terraform-ls (editor integration)
    - `terraform console` (expression evaluation)
    - Rover / Inframap / `terraform graph` (visualization)
    - terraform-docs (documentation generation)

24. Infracost is used to visualize cost differences, and is not an absolute condition for refusing deployment. It is treated as detection of unintended high-cost resources and as review support.
25. The documentation terraform-docs generates is not a quality assurance mechanism of this repository. Do not maintain generatable documentation by hand as a duplicate.
26. The checks placed in local git hooks are limited to what is too late to find after a push: a secret or a widened suppression of its scan, a commit message whose fix requires rewriting history, and a workflow that starts running before CI fails it (an unpinned action, a job without an outbound restriction, widened permissions or token exposure). Other checks are not placed in hooks. Hooks are not a substitute for CI. CI owns enforcement (ADR-0601).
27. Do not implement complex expressions by guessing alone. Evaluate them with `terraform console`.

### Required runs on change

28. A change to Terraform code passes at least the following before it is merged. CI runs them on the Pull Request (decision 26). A local run does not replace them.

    - `terraform fmt`
    - `terraform validate`
    - TFLint
    - `terraform test`

    When security / policy tools are wired, the change passes them too.

29. When changing an existing resource, first add or update the test layer (Unit / Contract / Policy) that corresponds to the kind of change.
30. Do not create resources in real AWS for what a Unit Test can confirm. The order of priority is mock → plan → real provider → real AWS.

### Order of introduction

31. The initial introduction is Terraform CLI / TFLint / `terraform test` / Trivy / Checkov / KICS / Semgrep CE / Dependabot / Terraform MCP Server.
32. The next stage is Conftest (OPA) / Infracost / tfautomv / local hooks.
33. terraform-docs / Rover / Inframap are introduced when the need arises. Do not place only a pin for an unused tool. However, a tool that agents call directly during their work is pinned even if none of `.makefiles/`, `.github/workflows/`, or `docker/tools/Dockerfile` calls it — without a pin, its version and source split per agent's local machine without passing the cooldown. Such a tool is not put into build, test, CI, or the path of the required checks (constraint 3 of AGENTS.md).

## Alternatives considered

### Option A: Use only Terraform itself, and implement the missing checks in-house

No external tools are depended on, and the content of the checks is fully owned. However, each of the Static Analysis / Security / Policy / Cost / Drift layers would have an in-house implementation, creating maintenance debt unrelated to what ADR-0101 prioritizes. The coverage of security rules cannot keep up with the rule sets of specialized tools.

### Option B: Line up tools in every layer, allowing duplication

Fewer misses, but in the layers where this repository writes the rules, such as Static Analysis, Unit and Policy, the same rule would be maintained in two notations, and which one is right is not decided. The structure of ADR-0401 decision 2, "assign a means of detection per failure mode", breaks. **Only Security does not have this drawback** — outside parties write the rules, and this repository maintains only the suppressions. The adopted option allows duplication only for Security.

### Option C: Move verification and execution to a managed platform

Integrate with the verification and execution that Terraform Cloud / Spacelift and the like provide. The wiring cost is minimal, but the verification composition becomes subordinate to the platform's feature set, and whether the layer definitions of ADR-0401 can be kept is decided by the vendor's circumstances. The means to reproduce the same check locally and in CI also depends on what the platform provides.

### Option D: Make one tool the authority for Security too

Suppressions gather in one place, and the number of findings is also minimal. However, the guarantee scope inherits the gaps in that tool's rule set as they are. Trivy does not check disabling S3 ACLs. Adding rules would mean maintaining custom rules in-house, which goes against decisions 1 and 3.

### Evaluation

| Axis | Option A: in-house | Option B: duplication in every layer | Option C: platform | Option D: one authority for Security too | Adopted: one authority per layer, Security uses several |
| --- | --- | --- | --- | --- | --- |
| Security | Low (coverage cannot keep up) | Medium (suppressions scatter) | Medium (subordinate to what is provided) | Medium (inherits the gaps of one rule set) | High |
| Testability | Medium | Medium | Medium | High | High (canaries show that each gate can fail) |
| Contract Clarity | Medium | Low (authority undefined) | Medium | High | Medium (Security judges per tool, and suppressions are per tool too) |
| Scope Control | Low (implementation assets grow) | Low (tools keep growing) | Medium | High | Medium (Security tools grow only by the origin criterion) |
| Maintainability | Low | Low | Medium (varies with outside circumstances) | Medium | Medium (suppressions with the same reason are needed for every tool) |
| Reproducibility | Medium | Medium | Low (hard to reproduce locally) | High | High (pin + digest + bare execution) |
| Implementation cost | High | Low | Low | Low | Medium |

## What is deliberately given up

- Keeping the total number of tools minimal
- The simplicity of CI and the tool composition (decision 14)
- The "insurance against misses" from duplicated checks in layers other than Security
- Deciding on one tool as right for Security findings
- Needing only one place for the suppression of the same misconfiguration
- An execution experience integrated by a single vendor
- Fully owning the content of the checks

## Guarantee scope

- Guaranteed: each layer of ADR-0401 except Integration and E2E (ADR-0401 decision 5) is assigned an executable tool, and each scope has one authority (Static Analysis has two by the scopes of decision 5, and each tool of decision 6 is a gate for Security). Suppressions are recorded with their reasons
- Not guaranteed: the coverage of what each tool detects, and the coverage of the union of the Security tools. That no error the tools do not report exists. The kinds of failure of Integration and E2E that the table of ADR-0401 decision 5 does not assign to plan, apply, or drift

## Verification

- Static Analysis: a CI job exists for each layer in decision 4 that has a tool
- Static Analysis: the Rego of the structure conventions of decision 5 has tests for both violating and non-violating input (the same discipline as ADR-0402 decision 8)
- Static Analysis: the tests of the operations substrate that builds the input of decision 5 pin that it raises an error when the input has 0 items,
  when a file cannot be parsed as syntax, and when the set of files read disagrees with an independent scan (ADR-0702 decisions 13-15)
- Static Analysis: suppression entries are pairs of finding ID and target, with reasons (decision 13)
- Static Analysis: every tool used in CI's required checks is pinned in the manifest, or its image digest is fixed in a lockfile (decision 19)
- Static Analysis: each tool of decision 6 has a canary that shows it fails under the same conditions as the real scan
- Static Analysis: the job of each tool of decision 6 is declared as a required context
- Static Analysis: no recipe / hook definition contains `<manager> exec` (decision 20)
- Static Analysis: the cooldown of each ecosystem in `.github/dependabot.yml` is not below the resolution window applied when taking in that ecosystem (decision 17)
- Review: the Pull Request shows the CI results of decision 28, and its body does not report a check that was not run as passed
- Review: a Pull Request that removes a check or loosens a threshold comes with a change to this ADR (decision 14)

## Consequences

- The table of decision 4 becomes the only description of which check is owned by whom for the layers of ADR-0401. The assignment of checks that do not belong to the layers of that table is owned by the ADR that sets them (Secret Scan is ADR-0302 decision 2).
- Suppressions of findings remain, with reasons, in per-tool configuration files, in the inline form of decision 13, or in declarations that gates read. Suppressions of the same Security misconfiguration are placed once per tool.
- Integration / E2E, which need real AWS, are not run, so the tests complete without credentials.

## Conditions for revisiting

- When `terraform test` can express assertions equivalent to Policy Tests without an external policy engine
- When a means is obtained to run verification that creates resources in a real environment to examine them, without a dedicated account and a cleanup mechanism (decision 10)
- When any of the assigned tools is no longer maintained
- When the judgment that a second tool is needed in the same layer, other than Security, arises repeatedly
- When any of the Security tools comes to import the same rule set as another tool (it no longer meets the origin criterion)
- When any of the Security tools changes its license and no longer meets the conditions of use in this repository
