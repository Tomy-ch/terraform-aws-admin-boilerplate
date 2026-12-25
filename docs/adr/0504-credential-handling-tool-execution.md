# ADR-0504: Run tools that handle real AWS credentials on the host

- Status: Accepted
- Date: 2026-09-24
- Scope: repository-wide
- Related: ADR-0503, ADR-0602, ADR-0501, ADR-0301, ADR-0401

## Context

Decision 4 of [ADR-0503](0503-tool-execution-form.md) (Keep one declaration of tools, and split execution into three paths) divided the execution environments of tools in a table. The subjects of that table are the execution engine, inspection tools that are single static binaries, tools that need an install from a package ecosystem, and the operations machinery. The whole Context of the same ADR addresses one problem: "when the same check runs with a different tool in each environment, a mismatch between CI and the local machine cannot be isolated." The table is drawn to answer that problem.

This repository has a tool that fits no row of that table. It is the AWS CLI, which step 1 of decision 4 of [ADR-0602](0602-bootstrap-and-ci-authentication.md) (Bootstrap with the CLI and import, and authenticate CI with OIDC) uses to create the state backend itself. It is not an inspection tool, not an execution engine, and not operations machinery. **It is a tool that changes the real environment, and it uses AWS credentials that a human holds.**

A missing row in the table means there is no decision about that tool. In fact, when `.makefiles/host-tools.mk` introduced this tool on the host, the grounds for that judgment existed only in the comment directly above the tool's declaration in `mise.toml`. **A comment is not the owner of a rule** ([ADR-0701](0701-documentation-ownership-and-language.md) decision 1). A comment has no check, and nobody is asked to update it when the declaration moves.

The judgment needed is about the execution environment. Unlike an inspection tool, this tool reads credentials and writes to the real environment. **Choosing the execution environment is also choosing where those credentials pass.**

## Decision

1. On the local machine, tools that operate the real environment with real AWS credentials run on the host.
2. `.makefiles/host-tools.mk` introduces the tools of decision 1 on the host. The source of the version is the manifest of decision 19 of [ADR-0501](0501-development-tooling-composition.md) (Compose verification and operations tools from existing tools), and a static check guards the version copied from there.
3. The reasons for decision 1 are the following two.

   - **Do not pass the AWS credentials a human holds across a container boundary.** Passing them means choosing an environment variable, a mount of the credentials file, or a credential process, and each of these widens the reach of the credentials by one. The widened reach does not shrink after the tool is done.
   - Bootstrap is a procedure a human carries out from the local machine before CI can run (steps 1 to 4 of ADR-0602 decision 4). The value of keeping the launch path short outweighs the value of unifying the paths.

4. The AWS CLI is placed as a tool that falls under decision 1 (step 1 of ADR-0602 decision 4).
5. Decision 1 is a decision about the execution environment and includes nothing more. Running on the host does not mean the permissions of the credentials used may be widened. This is the same as ADR-0602 decision 2 denying bootstrap an exemption from [ADR-0301](0301-least-privilege-policy.md) (Make least privilege the default, and do not make safe settings opt-in).

### Matters this ADR does not decide

6. **Whether the tools of decision 1 may exist in the tool runner image is outside the scope of this ADR.** The reason is that no means of checking that claim by machine exists at present ([ADR-0401](0401-testing-policy.md) (Make tests a first-class design requirement) decision 3). If a claim without a check is stated as a decision, only the rule remains, and nobody knows whether it is kept.

## Alternatives considered

### Option A: Run in the tool runner image

It becomes the same path as the inspection tools, and the local machine has one fewer execution environment. It is also consistent with "definition in one place" of ADR-0503 decision 8.

However, the credentials must be passed across a container boundary, and a new path for that must be chosen. What is gained is a unified launch path, and **no failure mode is closed**. Bootstrap failures come from credentials and permissions, not from the tool's version, and a container does not make them reproducible.

### Option B: Do not decide the execution environment, and leave it to the user

Without a decision, it works in any environment. However, the path of the credentials changes per user, and the bootstrap runbook cannot say "where to run it". A procedure whose runbook cannot be written blurs what is to be recorded (ADR-0602 decision 10) as an exception to decision 5 of [ADR-0601](0601-change-delivery-path.md) (Limit the change path to Git, and apply through CI/CD after merge).

### Option C: Supersede ADR-0503 and add a row to the table of decision 4

The classification gathers into one table, and there is one place to read. **ADR-0503 decision 5 already names the path of credentials as one of its reasons** (about `terraform`: "adding one container boundary to the hand-off of credentials through OIDC adds a path"), so a row whose reason is credentials is not itself new in that table.

The reason not to adopt it is the difference in subject. Decision 5 speaks of **short-lived credentials that CI obtains through OIDC**, and this ADR speaks of **long-lived credentials that a human holds**. The former is a matter of the number of paths. The latter is a matter of reach, and a widened reach does not shrink after the tool is done. Placing these two as rows of the same table leaves the reader unable to tell the grounds of the rows apart. In addition, the conditions for revisiting ADR-0503 (the speed of the CI execution environment, whether npm / PyPI tools are needed) do not match the conditions for revisiting this decision.

### Evaluation

| Axis | Option A: run in the image | Option B: leave it to the user | Option C: supersede 0503 | Adopted: run on the host |
| --- | --- | --- | --- | --- |
| Security | Low (the reach of the credentials widens) | Low (the path is undefined) | High | High |
| Testability | Medium | Low (the premise cannot be written) | High | Medium (checks up to the introduction) |
| Contract Clarity | Medium | Low | Medium (the table carries two kinds of reason) | High |
| Maintainability | Medium | High | Low (requires updating every reference) | High |
| Scope Control | Medium | Low | Medium | High |

## What is deliberately given up

- Having a single execution environment on the local machine
- Launching the bootstrap tools on the same path as the inspection tools
- Knowing by machine that "the tools of decision 1 are not in the image" (decision 6)
- Reading the classification of tool execution environments from a single table

## Guarantee scope

- Guaranteed: the tools of decision 1 are introduced on the host at the version the manifest declares. The check does not pass while the copy of that version has drifted from the declaration
- Not guaranteed: that the tools of decision 1 do not exist in the tool runner image. Which credentials a human uses at run time. That the introduced tools were actually run on the host

## Verification

The following are targets of static checks (the Static Analysis layer of ADR-0401).

- `.makefiles/host-tools.mk` has a statement that introduces the tools of decision 1, and its version matches the manifest of decision 2. **The number of matches is compared with an expected value, so if the statement disappears, the check fails as "0 matches".** It does not return success after losing its target (decision 13 of [ADR-0702](0702-repository-operations-substrate.md) (Make the repository operations substrate an independent area, implemented in Go))
- As decision 6 says, there is no check for "does not exist in the image". **This gap is one this ADR explicitly accepts, and it must not be read as if a check existed**

## Consequences

- The bootstrap runbook may assume that the tools of decision 1 are on the host. `.makefiles/host-tools.mk` provides the entry point for introducing them
- Step 1 of bootstrap can run even in an environment where Docker is not available. The property ADR-0503 decision 5 stated about terraform applies to this tool too
- The table of ADR-0503 decision 4 does not change. This ADR speaks of a kind the table does not cover, and does not rewrite the table's rows
- Each time the tools that fall under decision 1 increase, a judgment of the scope of application comes with it

## Conditions for revisiting

- When a check that matches the host / container classification appears. The claim that decision 6 left out of scope can then be given a machine check
- When passing credentials is standardized in a form that does not add a path even across a container boundary
- When two or more tools fall under decision 1 and they can no longer be handled by individual judgment
- When bootstrap no longer requires running on a human's local machine
