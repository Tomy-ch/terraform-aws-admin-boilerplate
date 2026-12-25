# Architecture Decision Records (repository-wide)

This directory holds the design decisions that apply to the whole repository.

Design decisions that apply only to a specific use case go in `usecases/<use-case>/docs/adr/` instead, and that directory's `README.md` holds their list. Placement, numbering, promotion conditions and review points follow [ADR-0001](0001-adr-process-and-placement.md).

## Index

**The first two digits of a number are the group, and the last two are the slot within the group** (ADR-0001 decisions 10-11). A group shows the reading order and the boundary of a concern,
and a new ADR enters the group of its concern at the next slot.

### 00 Operating ADRs

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-adr-process-and-placement.md) | Adopt ADRs and set their placement and ownership policy (the number is group and slot, the identity is the slug) | Accepted |

### 01 Architecture principles and scope

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-architecture-principles.md) | Prefer guaranteeability over freedom | Accepted |
| [0102](0102-use-case-centric-scope.md) | Define scope per use case | Accepted |
| [0103](0103-infrastructure-code-gate.md) | Infrastructure holds no business logic, and the executable code the repository holds passes human judgment | Accepted |

### 02 Public contract and design policy

| ID | Title | Status |
| --- | --- | --- |
| [0201](0201-public-interface-policy.md) | Public interfaces express intent and do not expose the Provider schema | Accepted |
| [0202](0202-internal-topology-as-implementation-detail.md) | Treat the internal AWS resource layout as an implementation detail | Accepted |
| [0203](0203-typed-configuration-policy.md) | Public settings are typed and finite; Raw JSON and untyped settings are prohibited | Accepted |
| [0204](0204-no-generic-escape-hatch.md) | Provide no Generic Escape Hatch | Accepted |
| [0205](0205-module-dependency-policy.md) | Do not depend on external Terraform modules | Accepted |
| [0206](0206-official-implementations-as-reference.md) | Use official implementations as reference implementations (Knowledge Source) | Accepted |
| [0207](0207-default-value-policy.md) | Decide setting values on the grounds of official best practices, and do not expose them to users | Accepted |
| [0208](0208-us-east-1-resources-by-region-argument.md) | Place resources that can only live in us-east-1 with the resource's region argument | Accepted |
| [0209](0209-default-regions-for-regional-controls.md) | Place per-region safe-side settings in every region enabled by default, limit costly detection and recording to the regions in use, and deny requests outside them | Accepted |
| [0210](0210-project-token-names-role-not-cloud.md) | The project token names the role and does not include the name of the cloud | Accepted |

### 03 Security

| ID | Title | Status |
| --- | --- | --- |
| [0301](0301-least-privilege-policy.md) | Make least privilege the default, and do not make safe settings opt-in | Accepted |
| [0302](0302-secret-leak-detection.md) | Treat secrets leaking into history as an independent verification layer | Accepted |

### 04 Testing

| ID | Title | Status |
| --- | --- | --- |
| [0401](0401-testing-policy.md) | Make tests a first-class design requirement | Accepted |
| [0402](0402-policy-test-scope-and-verification.md) | Define the scope of Policy Tests and how they are verified | Accepted |

### 05 Tools and execution environment

| ID | Title | Status |
| --- | --- | --- |
| [0501](0501-development-tooling-composition.md) | Compose verification and operations tools from existing tools | Accepted |
| [0502](0502-execution-engine-selection.md) | Adopt Terraform as the execution engine, not OpenTofu | Accepted |
| [0503](0503-tool-execution-form.md) | Keep one declaration of tools, and split execution into three paths | Accepted |
| [0504](0504-credential-handling-tool-execution.md) | Run tools that handle real AWS credentials on the host | Accepted |
| [0505](0505-ci-runner-label-pinning.md) | Pin CI runner labels to a single declaration | Accepted |

### 06 Change path and CI

| ID | Title | Status |
| --- | --- | --- |
| [0601](0601-change-delivery-path.md) | Limit the change path to Git, and apply through CI/CD after merge | Accepted |
| [0602](0602-bootstrap-and-ci-authentication.md) | Bootstrap with the CLI and import, and authenticate CI with OIDC | Accepted |
| [0603](0603-branch-protection-and-required-checks.md) | Manage branch patterns and protection settings in a single declaration, and set the criteria for required checks | Accepted |
| [0604](0604-state-split-by-apply-role.md) | Split state per applying role, with two roots per env: identity and workload | Accepted |
| [0605](0605-cross-account-values-via-shared-parameter.md) | Define how identifiers cross accounts and how handed-over values pass between repositories in one account | Accepted |
| [0606](0606-out-of-band-aws-operations.md) | Make AWS writes outside Terraform only through approved manifests, and record them | Accepted |

### 07 Documents and operations substrate

| ID | Title | Status |
| --- | --- | --- |
| [0701](0701-documentation-ownership-and-language.md) | Decide the ownership and language of documents | Accepted |
| [0702](0702-repository-operations-substrate.md) | Make the repository operations substrate an independent area, implemented in Go | Accepted |
| [0703](0703-closed-loop-feedback.md) | Close the loop of observing agent work in the repository's own issue tracker | Accepted |

## Reading order

ADR-0101 defines the evaluation axes and principles for the whole repository, and the other ADRs are decisions below it. On a first read, this order is recommended.

1. ADR-0101 (premises and evaluation axes)
2. ADR-0102 → ADR-0103 (the unit of scope, and what infrastructure does not hold)
3. ADR-0201 → ADR-0202 → ADR-0203 → ADR-0204 (public contract)
4. ADR-0205 → ADR-0206 → ADR-0207 (dependencies and the grounds for setting values)
5. ADR-0301 (security)
6. ADR-0401 → ADR-0501 → ADR-0402 → ADR-0302 (the verification layers, the tools that carry them, verifying the checks themselves, and the checks over history)
7. ADR-0601 → ADR-0602 → ADR-0603 → ADR-0604 → ADR-0605 → ADR-0606 (the path by which a change reaches the real environment, the bootstrap that makes it possible, the gates that guard merge, how state and roots are split, how identifiers are passed across accounts, and the path for writes outside Terraform)
8. ADR-0502 (choice of execution engine)
9. ADR-0702 → ADR-0503 → ADR-0504 → ADR-0505 → ADR-0703 (the operations machinery outside Terraform, the tool declaration and execution environments, the execution environment for tools that handle credentials, pinning the CI runners that run them, and the loop of observing agent work)
10. ADR-0001 → ADR-0701 (operating ADRs and the documents themselves)

## Dependencies

```text
repository-wide ADR
        |
        v
use-case ADR  (usecases/<use-case>/docs/adr/)
        |
        v
Terraform implementation
        |
        v
AWS resources
```

AWS resources are the result of design decisions, not the starting point of the ADR system. Dependencies run in this one direction only (ADR-0001 decisions 17-19).

## Adding a new ADR

1. Copy [template.md](template.md).
2. Judge the scope and decide the placement (ADR-0001 decisions 5-9, and the checklist in decision 20).
3. Compare the alternatives on ADR-0101's evaluation axes.
4. Write the verification. A decision that cannot be verified by machine is considered incomplete (ADR-0401 decision 3).
