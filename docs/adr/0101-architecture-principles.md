# ADR-0101: Prefer guaranteeability over freedom

- Status: Accepted
- Date: 2026-09-15
- Scope: repository-wide
- Related: ADR-0001, ADR-0102, ADR-0201, ADR-0203, ADR-0204, ADR-0401

## Context

There are two broad design directions for reusable Terraform assets.

1. A general-purpose module collection that thinly wraps each AWS Provider resource, so that users get the same freedom as with the resource
2. A reference implementation that encodes a limited set of architectures in a safe and reproducible form

(1) can express any configuration, but the correctness, safety and reproducibility of the configuration remain the user's responsibility. What the module can guarantee stops at "creating resources that are valid as Terraform"; it cannot guarantee "that the architecture is safe". The more freedom there is, the more combinatorially the configuration space the module can take grows, and the relatively smaller the testable range becomes.

This repository takes (2). The criterion for design decisions must therefore be "what the boilerplate can guarantee", not "what users can do". So that each ADR does not redefine this criterion again and again, it is fixed here as the repository-wide evaluation axis.

## Decision

### Positioning

1. What this repository provides is the following one thing.

   > A reference implementation that encodes a limited set of AWS architectures and use cases into Terraform in a safe and reproducible form.

2. The following are not goals.

   - A general-purpose Terraform module collection
   - Thin wrappers of AWS Provider resources
   - Making any AWS configuration expressible

### Priorities

3. When design decisions conflict, the following take priority.

   - Safety
   - Reproducibility
   - Testability
   - Clarity of contracts
   - Reduction of cognitive load
   - Least privilege
   - Completeness per use case

4. The following are not primary evaluation axes.

   - User freedom
   - Generality
   - Support for arbitrary configurations

5. A proposal that adds freedom must compare it with the guarantees that freedom loses. Freedom is not added without that comparison.

### Evaluation axes

6. Every ADR compares its alternatives on at least the following evaluation axes. Each ADR may select the relevant axes, but Security, Testability, Contract Clarity and Scope Control are always evaluated.

   | Axis | Meaning |
   | --- | --- |
   | Security | Can least privilege and safe defaults be kept? |
   | Testability | Can the behavior be guaranteed by automated tests? |
   | Contract Clarity | Is the module's contract clear? |
   | Type Safety | Can untyped data be eliminated? |
   | Maintainability | Can it follow changes in the Provider / AWS? |
   | Cognitive Load | Can users use it without being aware of AWS internal structure? |
   | Reproducibility | Can an equivalent configuration be reproduced from the same input? |
   | Upgradeability | Can internal implementation changes be kept from spreading to users? |
   | Observability | Can the build and operational state be observed? |
   | Scope Control | Does the boilerplate's responsibility not expand without limit? |

### Design principles

7. The basic principles of the whole repository are as follows. The details and exception conditions of each principle are defined in the corresponding ADR.

   1. Test everything that can reasonably be tested. (ADR-0401 (testing-policy))
   2. Do not expose raw AWS resources as the public interface. (ADR-0201 (public-interface-policy))
   3. Do not depend on external Terraform modules, including official modules. (ADR-0205 (module-dependency-policy))
   4. Use the latest official implementations as reference implementations before building our own. (ADR-0206 (official-implementations-as-reference))
   5. Optimize for supported use cases, not configurability. (ADR-0102 (use-case-centric-scope))
   6. Least privilege must be the default. (ADR-0301 (least-privilege-policy))
   7. Configuration must be semantic, typed, and finite. (ADR-0203 (typed-configuration-policy))
   8. Raw JSON and untyped configuration are prohibited by default. (ADR-0203 (typed-configuration-policy))
   9. Generic escape hatches are prohibited by default. (ADR-0204 (no-generic-escape-hatch))
   10. Expose intent, not provider schema. (ADR-0201 (public-interface-policy))
   11. Treat the concrete AWS resource topology as an implementation detail whenever possible. (ADR-0202 (internal-topology-as-implementation-detail))

### Checks in design review

8. When making a new design decision into an ADR, and when adding or changing a public interface, check at least the following.

   1. Which use case does this solve?
   2. Is that use case one the boilerplate should support?
   3. Does it expose an AWS resource's schema to users as is?
   4. Can it be turned into a more semantic interface?
   5. Does it escape into Raw JSON or `map(any)`?
   6. Is it trying to create a Generic Escape Hatch?
   7. Can Least Privilege be kept?
   8. Is the safe setting the default?
   9. How will it be tested?
   10. Is it an interface for which a Contract Test can be written?
   11. Is it a structure that allows Static Analysis?
   12. Were the latest official implementations checked?
   13. Which findings of the official implementations were adopted, and what was discarded?
   14. Does it leak the Provider's circumstances into the boilerplate's public contract?
   15. Can the internal resource composition be changed in the future?
   16. Once this setting is made public, can it be maintained in the future?
   17. Is a setting being added only "just in case"?
   18. If this feature were removed, would the use case really fail to hold?

### Design warning signs

9. When any of the following is observed, reconsider the design before proceeding with the implementation. These are not violations in themselves; they are treated as indicators that the contract boundary may be starting to break.

   | Sign | Suggests |
   | --- | --- |
   | Variables correspond 1:1 to the arguments of a Provider resource | It has become a thin wrapper |
   | There are a large number of optional variables | Several use cases are packed into one module |
   | `map(any)` becomes necessary | The semantics of the public interface have not been defined |
   | Raw JSON input becomes necessary | Resource implementation details leak to users |
   | `extra_*` grows | The module's responsibility boundary is starting to break |
   | `enable_*` grows in large numbers | One module is trying to express several architectures |
   | Users cannot set a variable without reading the AWS Provider documentation | The abstraction is insufficient |
   | A setting exists whose testing method cannot be explained | The boilerplate cannot guarantee that setting |

### Target state

10. What users have to think about is "which supported architecture to use and what to achieve as a system", not "which AWS resource to configure and how".
11. The complexity of the AWS Provider, the connections between resources, standard security settings, IAM, observability, and Terraform-specific implementation details are absorbed on the boilerplate side as far as possible.

## Alternatives considered

### Option A: Make it a general-purpose Terraform module collection

Thinly wrap AWS Provider resources so that users can assemble any configuration. Expressiveness is maximal, but the configuration space grows combinatorially, and safety and reproducibility cannot be guaranteed. Tests are limited to "the resource can be created".

### Option B: Have both freedom and guarantees (safe defaults + every setting overridable)

Provide safe defaults while making every setting overridable. In real operation the override path becomes the default way of use, and the boilerplate's guarantee degrades to "a suggestion of initial values". Test targets are limited to configurations that are not overridden, and the configurations actually running cannot be verified.

### Evaluation

| Axis | Option A: general-purpose collection | Option B: defaults + everything overridable | Adopted: guarantees first |
| --- | --- | --- | --- |
| Security | Low (user's responsibility) | Low (can be disabled by override) | High (kept as an invariant) |
| Testability | Low (the configuration space diverges) | Low (real configurations cannot be verified) | High (finite configuration space) |
| Contract Clarity | Low (re-exposes the schema) | Medium (double contract) | High |
| Reproducibility | Low | Medium | High |
| Scope Control | Low | Low | High |
| Cognitive Load | High | High | Low |
| Expressiveness | High | High | Low (deliberate) |

## What is deliberately given up

- Being able to express any AWS configuration
- Being able to absorb a wide range of user requests in a single module
- A "works for now" path for unsupported configurations

## Guarantee scope

- Guaranteed: for the use cases defined as supported, safe defaults, reproducibility, and backing by tests
- Not guaranteed: unsupported configurations, and the results of resource operations done outside this repository

## Verification

This ADR is a higher-level principle and is not verified by machine on its own. Its effectiveness is secured by the verification means of each lower-level ADR (ADR-0201 (public-interface-policy) / ADR-0203 (typed-configuration-policy) / ADR-0204 (no-generic-escape-hatch) / ADR-0205 (module-dependency-policy) / ADR-0301 (least-privilege-policy) / ADR-0401 (testing-policy)). Of the warning signs, the following are subject to static checks.

- The appearance of the `any` type in public variables
- The appearance of variable names that contain `extra_` / `additional_` / `override`
- The number of optional variables per module exceeding a threshold (treated as a warning)

## Consequences

- A user's individual request is classified as generalization into an existing use case's contract, separation into a new use case, or out of responsibility (ADR-0102 decision 5).
- "Cannot do it" can be the correct design outcome.

## Conditions for revisiting

- When evidence builds up that most supported use cases need configurations outside the contract
- When any of the priorities (decision 3) proves impossible to keep in actual operation
