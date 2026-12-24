# ADR-0205: Do not depend on external Terraform modules

- Status: Accepted
- Date: 2026-10-21
- Scope: repository-wide
- Related: ADR-0101, ADR-0102, ADR-0201, ADR-0202, ADR-0206, ADR-0207

## Context

Terraform has many reusable modules, official from AWS, official from HashiCorp, and community-made. Adopting them as runtime dependencies lowers the implementation cost, but creates the following obligations to follow.

- Interface changes of the external module
- Changes to the external module's internal resource configuration
- Changes to the external module's default values
- Upgrades of the external module (Provider compatibility, Terraform version compatibility)
- Use cases the external module does not support

All of these arise for reasons unrelated to this repository's design decisions.

A more fundamental problem is that the generality of the external module flows in as it is. A generic module targets diverse users, so its freedom, default values and choice of resource configuration are designed toward "reasonable for anyone". This repository takes the strategy of securing its guarantee scope by restricting freedom (ADR-0101), so this property is in direct conflict.

Also, an external module holds its internal resource configuration as its own contract. Taking it in means that the decision to treat internal configuration as an implementation detail (ADR-0202) does not hold at the external module's layer.

## Decision

### Module dependencies

1. Do not adopt Terraform modules as runtime dependencies. This applies regardless of publisher (AWS official, HashiCorp official, community-made, internal or external).
2. Do not adopt utility modules either (including ones that create no resources, such as naming, tag generation and CIDR calculation).
3. The `source` of a `module` block is limited to a relative path within the repository. Do not use external sources such as the Terraform Registry, Git URLs, HTTP or S3.
4. Forking and vendoring an external module are also treated as "depending on an external module" and are not adopted. Take in the needed knowledge as a reference implementation per ADR-0206.
5. This ADR has no exception clause. If an exception is judged necessary, define the scope of allowed dependencies, the selection criteria, the upgrade responsibility and the security response procedure in a new ADR that supersedes this ADR.

### Provider dependencies

6. Adopt providers as dependencies. Do not treat modules and providers as the same. The differences between them are as follows.

   | Aspect | External module | Provider |
   | --- | --- | --- |
   | What it provides | A choice of resource configuration and abstraction | A means of access to the AWS API |
   | Replaceability | Replaceable by an in-house implementation | Not replaceable |
   | Effect on the contract | The internal configuration is subordinate to an external contract | Subordinate only to the resource schema |
   | Ownership of design decisions | External | This repository |

7. Each module declares version constraints in `required_providers` for the Providers it uses. The lower bound is the version derived from the arguments and behavior the module actually uses, in a form that excludes major updates that may break compatibility. Do not pin the upper bound excessively. The Provider version used for tests follows decision 9.
8. Likewise, `required_version` (Terraform itself) declares a lower bound derived from the features that the module body, its tests and the modules it calls actually use. In a root, this includes the prerequisites needed to run that root. The Terraform version used for tests is the manifest pin (ADR-0502 decision 2).
9. Lock files are managed in env and reference roots (the units that are the starting point of apply, or that run `terraform init` as test fixtures). A reference doubles as a test fixture (ADR-0401 decision 10). Lock files are not managed in the directories of modules that are not roots. The canonical of provider versions is the single `providers/.terraform.lock.hcl`, and `providers/providers.toml` pins each provider to one version. A root's lock has the same content as the canonical. An init done in a non-root module for tests copies the canonical into that directory and runs with `-lockfile=readonly`. The versions the canonical pins are checked against the waiting period since publication (ADR-0702).
10. A provider version update is conditional on passing each test layer of ADR-0401.

### Handling duplication

11. Accept that not using external modules produces similar implementations within the repository. Do not consolidate code only because the implementation is duplicated.
12. Consolidation is grounded in sharing an architecture invariant, and the unit of consolidation is a general module (`modules/<module>/`). A general module is also an internal implementation detail of the repository (ADR-0102 decisions 9, 12 and 15).

## Alternatives considered

### Option A: Adopt official modules as runtime dependencies

Superior in implementation cost and initial coverage. But the authority over the public contract, default values and internal configuration moves outside, and none of ADR-0201 / 0005 / 0006 / 0010 / 0011 can be guaranteed at the external module layer. The timing of applying security fixes also becomes subordinate to the external release cycle.

### Option B: Fork official modules and use them

Freedom to change is gained, but the cost of following upstream is carried continuously. The generality at the time of the fork remains, which does not match the direction of ADR-0101. In effect it becomes "in-house implementation + an obligation to follow", and the benefits cancel out.

### Option C: Allow utility modules only

Since they create no resources, the impact seems small, but mechanisms for dependency management, supply chain and version following must be introduced after all. Once introduced, those mechanisms carry pressure to expand to resource-creating modules.

### Evaluation

| Axis | Option A: depend on official modules | Option B: fork | Option C: utility only | Adopted: no dependency |
| --- | --- | --- | --- | --- |
| Security | Medium (depends on external releases) | Medium | Medium | High (owns the configuration) |
| Contract Clarity | Low | Medium | Medium | High |
| Maintainability | Medium (high at first, falls with following) | Low | Medium | Medium |
| Upgradeability | Low | Low | Medium | High |
| Scope Control | Low (generality flows in) | Low | Medium | High |
| Reproducibility | Medium | Medium | Medium | High |
| Implementation cost | Low | Medium | Low | High (deliberately accepted) |

## What is deliberately given up

- The reduction in implementation cost from external modules
- Free following of the edge cases external modules already handle
- Automatic intake of the continuous improvements by the external module's community

## Guarantee scope

- Guaranteed: this repository owns the authority over every configuration the boilerplate creates
- Not guaranteed: equivalence with the features external modules provide. Behavior at the lower-bound version. The lower bound is the version derived from the features used, and test success at that version is not required

## Verification

- Static Analysis: check that the `source` of `module` blocks is only a relative path within the repository.
- Static Analysis: check that each module declares `required_version`, and that a module that uses Providers declares `required_providers` for the Providers it uses.
- Static Analysis: check that the lower bound of a module's `required_version` is not below the lower bound of the in-repository modules it calls (`make layer-check`).
- Review: that the lower bounds of `required_providers` and `required_version` are derived from the features used (decisions 7 and 8). This cannot be judged by machine, so it is a review point for Pull Requests that change a lower bound
- CI: initialize per the pin and the canonical (decision 9), and the target tests succeed. The pass condition for a Provider version update is each test layer of decision 10
- Contract Test: verify that the snapshot of the public contract does not change on a provider version update.
- Static Analysis: check that a root's lock has the same content as the canonical; that the locks git tracks under the scanned roots are limited to those of roots, and that the canonical and every root's lock are tracked; and that the canonical's providers and versions match the pins in `providers/providers.toml` (`make tf-lock-check`; `make tf-init` runs it first).
- Supply-chain waiting period: take the publication time of the provider versions the canonical pins from the Terraform Registry, and check it against the waiting period (`make tool-cooldown-gate`).

## Consequences

- Implementation cost is higher than when adopting external modules. This is a cost already accepted on the grounds of ADR-0101's priorities.
- Knowledge from external modules is taken in as reference implementations (ADR-0206).
- The targets of dependency management are limited to providers and Terraform itself.
- A provider version update is done as a change that changes the pins in `providers/providers.toml` and regenerates the canonical and the roots' locks. Tests of non-root modules also do not use the new version until that change lands.

## Conditions for revisiting

- When the complexity of the AWS API reaches a level where an in-house implementation cannot maintain a safe configuration
- When an external module appears with constraints equivalent to this repository's (limited use cases, typed contracts, least-privilege defaults), and the stability of its contract has been demonstrated
