# ADR-0401: Make tests a first-class design requirement

- Status: Accepted
- Date: 2026-10-21
- Scope: repository-wide
- Related: ADR-0101, ADR-0102, ADR-0201, ADR-0202, ADR-0203, ADR-0207, ADR-0301

## Context

In Infrastructure as Code, being syntactically correct is not the same as building the intended infrastructure. A successful `terraform plan` shows only that the configuration is valid as Terraform.

Further, a resource being created successfully on AWS is a separate matter from the following holding.

- It meets the security requirements
- It meets the contract as a boilerplate
- It keeps the intended network boundary
- It is least privilege
- A change does not break existing use cases

These are different failure modes, and no single test method detects them all.

On the other hand, tests that use a real AWS environment are costly in run time, money and cleanup of the environment. The vessel for creating and destroying things in a real environment (a dedicated account, permissions to create and destroy, and reconciliation of what remains after destruction) is itself something to maintain and verify. The change path already hits the real environment through plan, apply to the deployment branches, and drift detection.

Therefore, each failure mode needs an assigned means of detection, and failure modes that need a real environment must be observed where the change path already hits the real environment.

## Decision

### Principles

1. Terraform code is not judged correct solely because "`terraform plan` succeeds".
2. Different failure modes are detected by different kinds of tests.
3. Settings and features whose test method cannot be explained are not published. Claims that cannot be verified are not treated as guarantees (ADR-0101 decision 9, ADR-0301 decision 20).

### Layers and responsibilities

4. The test layers and their responsibilities are as follows.

   | Layer | Failure modes detected | Real AWS |
   | --- | --- | --- |
   | Static Analysis | Syntax and formatting deviations, known misconfiguration patterns, violations of this repository's conventions (use of `any`, `extra_*` variables, external module sources, etc.) | Not needed |
   | Contract Test | Unintended changes to the schema of public variables / outputs (ADR-0202 decision 4) | Not needed |
   | Policy Test | Violations of security / reliability invariants (ADR-0301 decision 20) | Not needed |
   | Unit Test | Errors in the logic that derives configuration from inputs (conditional branches, derivation from semantic inputs) | Not needed |
   | Integration Test | Coupling between resources, constraints on the AWS API side (creation order, mutual exclusion of attributes, replacement conditions) | Needed |
   | E2E Test | Behavior from the user's point of view (reachability, execution results, effectiveness of permission boundaries) | Needed |

5. Only Integration Test and E2E Test need a real AWS environment. **This repository does not run them in a real environment. The kinds of failure they carry are observed through plan, the promotion apply, and drift.** What each observes is limited to the following.

   | Layer | Observed by plan | Observed by the promotion apply | Observed by drift |
   | --- | --- | --- | --- |
   | Integration Test | Replacement conditions (changes that plan shows as a replacement), resolution of references, values decided by reads from AWS | Constraints on creation order and mutual exclusion of attributes. Acceptance for prd first requires a successful apply of the same tree to develop or staging (ADR-0603 decision 43) | Attributes changed on the AWS side after apply, changes and deletions outside Terraform (ADR-0601 decision 12) |
   | E2E Test | Not observed (Policy Test observes permission boundaries in the declaration) | Not observed (a successful apply shows only that the AWS API accepted the declaration) | The actual state of resources that decide reachability and permission boundaries departing from the declaration |

   Kinds of failure not observed by plan, the promotion apply, or drift are not guaranteed (decision 12).

6. Static Analysis / Contract Test / Policy Test / Unit Test must be able to run without AWS credentials. This is achieved with the Provider's mock feature.

### Areas not tested

7. The following are not tested.

   - The behavior of the AWS Provider itself (that the Provider works according to its schema)
   - The availability and performance of AWS services themselves
   - The user's application code
   - Configurations declared unsupported (ADR-0102)

### Run scope

8. The run scope per trigger is as follows.

   | Trigger | Layers run |
   | --- | --- |
   | Pull Request | Static Analysis / Contract Test / Policy Test / Unit Test |
   | Manual run against a chosen ref | The same four layers as Pull Request |

   There is no trigger that runs Integration Test or E2E Test (decision 5). plan runs on Pull Requests and promotion Pull Requests, apply runs after a merge into a deployment branch, and drift detection runs on the scheduled run (ADR-0601).

### Fixtures and references

9. Each supported use case has at least one reference (a root that represents the recommended configuration; its location is ADR-0102 decision 12).
10. A reference is treated as both documentation and a test fixture. A reference that no test refers to is not placed.
11. A reference represents the recommended configuration of its use case. An unsupported configuration is not shown as a reference.

### Handling of layers not run in a real environment

12. Kinds of failure that none of plan, the promotion apply, or drift observes in the table of decision 5 are recorded as "Not guaranteed" in the guarantee scope of the ADR of the use case that has them. This includes at least the following —— that recovery from an intentionally broken state works, the side effects of actual AWS API requests (that requests that should be denied are actually denied, that resources created outside Terraform are reclaimed), and resources that remain after destroy. When a layer or tool is removed, the failure modes that become undetectable by removing it are also stated explicitly (the same form of judgment as ADR-0207 decision 14).

### Policy as Code

13. Verification of security invariants is implemented as Policy Tests and does not depend on visual confirmation in review.
14. Policy Tests target Terraform's plan output (in machine-readable form). This ADR does not fix the choice of implementation format.
15. An invariant that falls under ADR-0301 decision 20 is treated as "guaranteed" only once it is implemented as a Policy Test.

## Alternatives considered

### Option A: Verify only that `terraform validate` and `plan` succeed

Run cost is minimal, but none of security invariants, the public contract or actual behavior can be verified. It cannot back the guarantees that ADR-0101 and ADR-0301 claim.

### Option B: Unify around real-environment tests (Integration / E2E)

Actual behavior can be verified directly, but running per Pull Request is impractical and feedback is slow. Breaking the contract or violating a security invariant can be detected only as a failure in the real environment.

### Option C: Run all layers on all triggers

Coverage is maximal, but cost and run time lower the run frequency, and tests end up being bypassed.

### Option D: Run Integration / E2E on a replica created and destroyed in a real environment

Actual behavior can be verified directly after the Pull Request and before production-equivalent. However, the dedicated account that creates and destroys the replica, the permissions to create, destroy and clean up, and reconciliation of what remains after destruction each become things to maintain and verify. Resident configurations that cannot be replicated (the authentication path, the organization structure, settings that can exist only once per account) end up being substituted by Policy Tests, confirmation of denial, and drift anyway. The cost of maintaining the vessel does not pay for detecting failure modes that do not appear before prd through plan and the promotion apply.

### Evaluation

| Axis | Option A: plan success only | Option B: real-environment centered | Option C: everything on every trigger | Option D: real-environment replica | Adopted: per layer + observed on the change path |
| --- | --- | --- | --- | --- | --- |
| Security | Low | Medium (detection is slow) | High | High | Medium (denial of actual requests is not observed) |
| Testability | Low | Medium | High | High | Medium |
| Contract Clarity | Low | Medium | High | High | High |
| Reproducibility | Low | Medium | High | Medium (needs reconciliation of what remains) | High |
| Run cost | Low | High | High | High | Low |
| Feedback speed | High | Low | Low | Medium | High |

## What is deliberately given up

- Verifying real-environment behavior at the time of the Pull Request
- Running Integration / E2E on a replica created and destroyed in a real environment before entering production-equivalent
- Verifying the AWS Provider itself and AWS services themselves
- Verifying unsupported configurations

## Guarantee scope

- Guaranteed: for supported use cases, the public contract, security invariants and derivation logic are each verified in their corresponding layer. Of the kinds of failure of Integration / E2E, those that the table of decision 5 assigns to plan, the promotion apply, or drift are observed there
- Not guaranteed: behavior from the user's point of view (reachability, execution results, effectiveness of permission boundaries). That requests that should be denied are actually denied. That recovery from an intentionally broken state works. That resources created outside Terraform are reclaimed. That no resources remain after destroy. Failures caused by differences in inputs, permissions or AWS state between develop / staging, which are applied before prd, and prd (the guarantee scope of ADR-0603 decision 43). That a check broken by a change outside the tree, such as a runner image update, is noticed before the next Pull Request, push to a line, or manual run (decision 8)

## Verification

Compliance with this ADR itself is checked by the following.

- Each supported use case has a reference, and tests refer to it
- Each supported use case has Contract Tests and Policy Tests
- Pull Request-triggered tests complete without AWS credentials
- The four Pull Request layers in the manual-run row of decision 8 are run by `.github/workflows/scheduled-verify.yaml` on manual dispatch, as the same tree checks as the Pull Request and the line verification (`line-verify.yaml`). `make required-check-lint` confirms that the workflow starts on manual dispatch and on no other event, and that the set of checks it calls matches the tree checks of the line verification and calls them unconditionally. The declaration in `.github/settings/checks.json` holds the set of checks called. Which of the four layers each check runs is held by the called workflow and make entry point, and the check does not confirm it (changes to `.github/settings/checks.json` are seen by code owner review. Changes to the called workflow are seen by it only where CODEOWNERS assigns an owner).

## Consequences

- Adding a new public setting comes with adding a means of verification.
- Because Integration / E2E are not run in a real environment, the review scope at Provider updates matters (ADR-0206 decision 12).
- Adding or changing a reference is treated as a change to test assets.
- The kinds of failure that the Integration Test carries and that are observed at the promotion apply (decision 5) first appear, before production-equivalent, in the promotion apply to develop or staging. Recovery from a failure of that apply is a revert on the release line and its promotion (ADR-0601).
- Use case ADRs carry the "Not guaranteed" items of decision 12.

## Conditions for revisiting

- When a means of Integration-equivalent verification that needs no real environment becomes practical
- When failures that first appear in the promotion apply (those plan does not observe in the table of decision 5) are found repeatedly before promotion to prd
- When a kind of failure placed under "Not guaranteed" in decision 12 is found in production-equivalent
