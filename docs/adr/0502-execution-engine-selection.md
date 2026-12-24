# ADR-0502: Adopt Terraform as the execution engine, not OpenTofu

- Status: Accepted
- Date: 2026-09-16
- Scope: repository-wide
- Related: ADR-0101, ADR-0205, ADR-0206, ADR-0501, ADR-0602

## Context

The ADRs of this repository have consistently written "Terraform". That usage names the configuration language in general, and it has not been recorded as a choice of execution engine. The moment `terraform` is written into the manifest that pins tool versions (ADR-0501 decision 19), the largest dependency of the repository is decided without a record.

There are two options.

- Terraform (HashiCorp, BUSL-1.1)
- OpenTofu (Linux Foundation, MPL-2.0; a fork prompted by the 2023 license change)

**As an operating policy, this repository favors OSS when the options are equal.** No ADR has recorded this stance so far. The choice of engine is where it collides hardest with this stance. If only the conclusion is recorded, neither the fact that the stance was bent nor what was gained in exchange remains.

In addition, one of the points widely raised as a premise of this judgment was refuted by checking the facts. The premise "OpenTofu does not keep up with the latest state of providers" did not hold at the time of the survey (see the record in decision 11).

## Decision

### Adoption

1. The execution engine is Terraform. The pin starts from 1.16.2, the latest at the time of the survey.
2. What the manifest pins is the CLI version. What a module declares in `required_version` is the lower bound derived from the features it actually uses (ADR-0205 decision 8). The two are not fixed to the same value. Do not create a structure where every CLI update raises the lower bound of every module.

### Reasons for not adopting

3. The reason for not adopting OpenTofu is **one point only: TFLint, which ADR-0501 decision 4 made the authority for Static Analysis, does not target OpenTofu.** Losing one authority of a check layer directly hits what ADR-0101 decision 3 prioritizes (testability).
4. The following are not reasons for or against adoption. A reconsideration that brings them up as reasons is not accepted.

   - The kind of license. What BUSL-1.1 restricts is offering a competing service, and the way this repository is used does not fall under it
   - The number of features, and which one implemented a feature first
   - Adoption share
   - The corporate attributes of the provider

5. Do not implement a replacement for TFLint in-house. tflint-ruleset-aws is a rule set maintained to follow the schema of the AWS provider. Replacing it is not one-time work; it becomes an obligation to follow every provider release. It contradicts ADR-0501 decision 2 (do not reimplement with external tools what the Terraform CLI provides) and decision 3 (the three conditions for an in-house implementation).
6. Do not assume that "TFLint works as long as OpenTofu-specific syntax is not used". State encryption is syntax inside the `terraform` block, so **the moment the biggest reason for adopting OpenTofu is actually used, the premise of Static Analysis collapses**. Do not adopt a configuration where whether a check holds depends on which features are used.

### Record of the stance given up

7. This decision goes against the operating policy of favoring OSS when the options are equal. The breakdown of the collision is recorded as follows.

   | Area | Content |
   | --- | --- |
   | Given up | Using an engine under an OSI-approved license. The engine not being supplied by a single company |
   | Not given up | The license of this repository itself. The policy for choosing tools other than the engine |
   | Gained in exchange | The authority of the Static Analysis layer (ADR-0501 decision 4) |

8. This decision is not a precedent for choosing other tools. Outside the engine, when several options have equal features, OSS is favored.
9. When the options are not equal, do not adopt a configuration that lacks a check layer for license reasons. Decision 3 is the result of applying this general rule.

### Preparing for independence of supply

10. Minimize dependence on engine-specific features. In particular, do not depend on features that do not work with the CLI alone and require HCP Terraform (the range already rejected by Option C of ADR-0501). Maintain the table of ADR-0501 decision 4 so that it also serves as the list of checks lost on switching engines.

### Record of the survey

11. The facts checked as the grounds for this decision are recorded (in the same form as ADR-0206 decision 8).

    - Survey date: 2026-09-16
    - Terraform 1.16.2 (2026-09-09) / OpenTofu 1.12.6 (2026-08-19)
    - TFLint 0.64.0 (2026-07-17) / tflint-ruleset-aws 0.48.0 (2026-06-29)
    - AWS provider: the latest in both `registry.opentofu.org` and `registry.terraform.io` is 6.64.0. The number of stable versions kept is 513 in the former and 503 in the latter
    - The OpenTofu issue on linting (opentofu/opentofu #2213, opened 2024-11-22) is open and pending-decision. Neither a first-party implementation of `tofu lint` nor a fork of TFLint has been started
    - The license of TFLint is MPL-2.0, but part of the `terraform` package is BUSL-1.1, and the distributed binary is bound by both
    - Terraform 1.16.0 (2026-08-26) officially supported the `import` block inside modules (the premise of ADR-0602 decision 6)

## Alternatives considered

### Option A: Adopt OpenTofu and keep using TFLint within Terraform-compatible syntax

This appears to keep the license stance and Static Analysis both. But OpenTofu-specific syntax becomes unusable, so the very reasons for choosing OpenTofu, state encryption first among them, cannot be used. In addition, which syntax TFLint accepts changes for upstream reasons that this side cannot control. **Whether the check holds comes to depend on someone else's implementation circumstances.**

### Option B: Adopt OpenTofu and replace Static Analysis with in-house Policy

This keeps the license stance and allows the specific features. But it takes on the obligation to keep maintaining a rule set that follows the schema of the AWS provider. It contradicts ADR-0501 decisions 2 and 3, and it is not consistent with the priority order of ADR-0101 decision 3 (maintenance effort is not placed above testability).

### Option C: Adopt OpenTofu and have no Static Analysis layer

The simplest, and it keeps the license stance. But among the failure modes ADR-0401 decision 4 defines, the means of detecting syntax and format deviations, deprecated settings, and invalid Provider settings is lost. Removing a layer without stating the failure modes that stop being detected is the form of judgment ADR-0401 decision 12 forbids.

### Evaluation

| Axis | Option A: limit to compatible syntax | Option B: in-house Policy | Option C: no layer | Adopted: Terraform |
| --- | --- | --- | --- | --- |
| Security | Medium | Medium (gaps in following become holes) | Low | High |
| Testability | Medium (varies with upstream circumstances) | Medium | Low (layer missing) | High |
| Contract Clarity | Medium | Medium | Medium | High |
| Scope Control | Medium | Low (implementation assets keep growing) | High | High |
| Maintainability | Low (uncontrollable dependency) | Low (continuous obligation to follow) | High | Medium |
| License / independence of supply | High | High | High | **Low (deliberately given up)** |

The axis "License / independence of supply" is not in the list of ADR-0101 decision 6. That decision allows each ADR to add axes, so it is added as an axis for this ADR only.

## What is deliberately given up

- Using an execution engine under an OSI-approved license
- The execution engine not being supplied by a single company
- Having a means of defense other than migration against a change in the supplier's license policy
- OpenTofu-specific features (client-side encryption of state, `for_each` on providers, early variable evaluation, `-exclude`)

## Guarantee scope

- Guaranteed: every layer of ADR-0501 decision 4 holds on the chosen engine. The checks lost on switching engines are identifiable
- Not guaranteed: the license of the execution engine keeps its current terms in the future. Features equivalent to the OpenTofu-specific features are provided

## Verification

- Static Analysis: the engine version pinned in the manifest exists (ADR-0501 decision 19)
- Static Analysis: the `required_version` of each module is not fixed to the same value as the CLI pin (decision 2)
- Static Analysis: no setting that requires HCP Terraform (the `cloud` block and the like) exists (decision 10)
- Review: send back any proposal to reconsider on the reasons decision 4 lists. It cannot be judged by machine, so it is a review point for Pull Requests that propose revisiting this ADR

## Consequences

- The defense against plaintext state is limited to encryption at rest with KMS and access control (ADR-0602). This decision has removed client-side encryption as an option.
- A mismatch between the license policy of this repository and the license of the engine becomes the normal state. When distributing it as a template, the README states this so that adopters can recognize the difference.
- To keep room for migration, the table of ADR-0501 decision 4 doubles as the list of what is affected on switching engines.

## Conditions for revisiting

- A first-party implementation of `tofu lint`, or a TFLint-equivalent linter that supports OpenTofu, reaches a practical level
- TFLint announces support for OpenTofu
- The license of Terraform changes in a way that restricts how this repository is used
- The layers of ADR-0501 decision 4 no longer hold with the CLI alone and require HCP Terraform
- A problem caused by plaintext state surfaces in a form that KMS and access control cannot close
