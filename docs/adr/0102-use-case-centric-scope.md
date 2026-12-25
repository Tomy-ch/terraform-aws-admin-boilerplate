# ADR-0102: Define scope per use case

- Status: Accepted
- Date: 2026-10-21
- Scope: repository-wide
- Related: ADR-0001, ADR-0101, ADR-0103, ADR-0201, ADR-0202, ADR-0204, ADR-0205, ADR-0301, ADR-0401, ADR-0402, ADR-0501, ADR-0601, ADR-0602

## Context

When the responsibility boundary of reusable assets is cut "per AWS service", one module tries to express several architectures. Taking ECS as an example, a web service, a worker and a scheduled task use the same `aws_ecs_service` family of resources, but differ in network boundary, scaling, availability requirements and observability requirements. Merging them into one module increases `enable_*` and optional variables, and the combinations of configurations that actually hold can no longer be tested.

On the other hand, running on "add a setting when a user asks for one" makes the boilerplate's responsibility boundary grow without limit as the sum of requests. Each request may be justified on its own, but the sum produces a configuration space that cannot be guaranteed.

Even when the unit of scope is set to the use case, the same problem occurs one level down unless the layers that implement it are decided. If a use case declares resources directly, per-use-case differences and the enforcement of invariants mix in the same place. If per-purpose differences are brought into a part shared by several use cases, that part takes the same shape as a per-service module. If sharing stops, the same invariant is written once per use case. Where to put per-environment differences is not decided either.

Therefore, the unit of scope, the criteria for expanding scope, and the composition of the layers that implement it must be decided explicitly.

## Decision

### Unit

1. The unit of responsibility is the use case, not the AWS service. A use case is defined by its "role in the system".
2. The definition of a use case includes at least the following.

   - The problem the use case solves
   - The execution form and network boundary it presumes
   - The semantic interface it exposes (ADR-0201)
   - The range it supports (supported)
   - The range it explicitly does not support (unsupported)
   - The method of quality assurance (ADR-0401)

3. One use case expresses one architecture. One use case does not express several architectures.
4. This ADR does not fix the list of supported use cases. Whether to adopt an individual use case is decided when that use case itself is added. Examples of the intended granularity are as follows (these are examples and do not promise an implementation).

   - ECS Web Service
   - ECS Worker
   - Scheduled Job
   - Static CDN
   - Private Database
   - Bastion
   - Event-driven Lambda

### Scope decisions

5. When a user raises a new configuration request, decide in the following order.

   1. Can it be generalized as part of the contract of an existing supported use case? If so, add it to the formal contract.
   2. If it cannot be generalized, does it hold as an independent architecture? If so, separate it as a new use case.
   3. If neither, it is outside the boilerplate's responsibility.

6. A setting is not added only because "a specific user needs it".
7. When something is judged outside the responsibility, that judgment is recorded in the use case's unsupported list. The judgment is not left unrecorded.

### Composability

8. A use case has its points of connection to other use cases or external systems only through semantic inputs and outputs (ADR-0201).
9. Modules (general modules and the modules in a use case's `internal/`; decision 12) are implementation details internal to the repository and are not a public contract. They do not presume being referenced directly from outside.
10. How several use cases are combined (which use cases are arranged and how) is not something the boilerplate guarantees.

### Layers of composition

11. The composition has three layers: env → usecase → module. env calls only usecases and does not call modules directly.
12. The location of each layer is as follows.

    | Layer | Location | What it holds |
    | --- | --- | --- |
    | env | `env/<env>/` | Per-environment values and the combination of usecases. The starting point of apply |
    | usecase | `usecases/<use-case>/` | The public contract (decision 2) and the composition of modules |
    | general module | `modules/<module>/` | The resources of a mechanism that holds in the same shape in every use case, and its invariants. Includes modules that hold no resources and output only invariant values that a repository-wide ADR defines (example: `modules/default-regions` of ADR-0209) |
    | usecase module | `usecases/<use-case>/internal/<module>/` | A mechanism specific to that use case that a general module cannot express |

    `internal/` is placed only when needed. A use case's recommended configuration is placed in `usecases/<use-case>/reference/` (ADR-0401 decisions 9-11). It is not placed at the repository root.

13. Only usecases are the subject of the public contract and the semver guarantee. env is the layer where users hold values, and modules are internal implementation as decision 9 says.
14. The `*.tf` files directly under `usecases/<use-case>/` do not contain `resource` blocks or `provider` blocks. This applies only to files directly under it, and does not include `internal/` and `reference/`. Per-use-case differences are expressed by the composition of modules and their inputs and outputs, and modules hold the enforcement of invariants. A usecase is a child module called from env, so blocks that can be placed only in a root module (`import`, and `backend` and `cloud` of `terraform`) are not placed here either.
15. One module groups one mechanism. A general module holds only a mechanism that holds in the same shape in every use case (including the invariant values of decision 12), and does not carry per-use-case differences through switching inputs (a kind of purpose, `enable_*`, and so on). An input that only changes a value without changing the structure (a set of grantees, a retention period, and so on) is not a switch. If an input changes whether a resource exists or which kind it is, it is a switch. A mechanism that a general module cannot express is placed in the `internal/` of the use case that needs it. Attachment-type resources are placed in the same module as their parent (decision 18), so if a resource of a general module needs a specific attachment, the parent resource is placed in `internal/` together with it.
16. What use cases share between them is of two kinds, module code and resource instances, and they are handled separately.

    - Module code: placed in `modules/` as a general module, and each use case calls it. No other location for sharing is set up
    - Resource instances: the owning use case creates exactly one instance, and it is passed to other use cases by an identifier such as an ARN, ID, Endpoint or DNS name. The receiving use case takes the identifier in a `variable` and passes it to the modules it calls. env passes the sender's output there. Passing across roots is done through remote state or an SSM Parameter. Remote state requires reading the sender's whole state, so which one to use, and what permissions to allow the receiver, follow ADR-0301. However, for an identifier whose naming rule the sender's public contract fixes, and for which the permissions the receiver gets with that identifier are limited to the same value by an IAM condition, env may build it from the naming rule and the account and partition, and pass it. In place of having a passing path, env's Unit Test runs the sender's module in the same test and confirms that the built value matches the sender's output. If they do not match, the IAM condition denies the receiver's apply. For an identifier whose naming rule the sender's public contract fixes (for a construct whose name AWS decides, the input that decides that name, such as the issuer URL of an OIDC provider), and which the receiver uses only as the principal of a resource-based policy or a trust condition, env may also build it from the naming rule and the account and partition, and pass it. This identifier is not limited to the same value by an IAM condition, so a Policy Test on the real plan of the receiver's root compares the whole ARN of that principal with the value built from the account and partition the plan reads independently and the fixed name, and fails before apply if they differ or cannot be read. The match against the sender's output in env's Unit Test is required as well. Within the same root, an identifier that must be read in plan without waiting for the sender's change may be read with a data source from the SSM Parameter the sender wrote (it is the value from the previous apply). In that case it is compared with the sender's output, and the point at which it stops on a mismatch follows ADR-0605 decision 10. This path is limited to the read of the management account's record key in ADR-0605 decision 10

      However, a construct of which there is one per account and whose name AWS decides (a construct of the account preconditions in ADR-0602 decision 1) may be read by the receiver from a data source by that name. It has neither a passing path nor a value env builds. The receiver's plan confirms its existence and instance, and fails in plan if it is absent (ADR-0604 decision 3)
    - Do not depend on the address of another use case's internal resources

17. The targets the `source` of a module block may point to are limited per layer as follows.

    - env points only to `usecases/<use-case>/`
    - A usecase points only to `modules/` and its own `internal/`
    - A module in `internal/` points only to `modules/` and the `internal/` of the same use case
    - A general module points only to `modules/`. References between general modules are not circular
    - `reference/` points only to the use case that holds it

    `source` is limited to relative paths within the repository (ADR-0205 decision 3) and is judged on the path after normalization.

18. Wiring within a use case (Security Group rules, IAM Policies, DNS records, resource-level policies, and so on) is not placed as independent resources. It is expressed as semantic inputs of the receiving module. Attachment-type resources (bucket policies, queue policies, Security Group rules, role policies, and so on) are placed in the same module as their parent resource.

    A setting that an attachment-type resource writes is not written with an argument of the parent resource. That argument is not written whatever its value (an empty list also writes that the setting is empty). An attachment-type resource that replaces the whole document of the parent's setting is placed only once per parent. This is because when two resources write the same setting, they overwrite each other on every apply or leave a permanent diff, and the resource a check reads disagrees with the setting actually in effect. However, an argument declared as holding the whole set of the parent's setting exclusively in the parent's argument may be written with the parent's argument. In that case, no attachment-type resource that writes the same setting is placed on that parent.

    Which arguments write the same setting as an attachment-type resource, and which attachment types replace the whole document, are decided by declaration. For a type declared as a parent of an attachment type, all writable arguments (attributes and blocks) that the Provider's schema deprecates are classified in the declaration, whether or not they write the same setting as the attachment type. This is so that completeness can be confirmed by machine. Among non-deprecated arguments, those that the resource's NOTE says overwrite each other when used together with the attachment type are listed in the declaration. Arguments of types not declared as a parent of an attachment type are not subject to this rule.

### experimental

19. A use case whose contract is not stable may be added after it is explicitly marked as experimental.
20. Even an experimental use case is not exempt from the following principles.

    - A typed, finite public interface (ADR-0203)
    - The prohibition of Generic Escape Hatches (ADR-0204)
    - Least privilege and Secure by Default (ADR-0301)
    - Running Static Analysis / Contract Test / Policy Test / Unit Test (ADR-0401)

21. The only exemption experimental grants is "backward compatibility of the public contract".
22. An experimental use case records, in that use case's ADR, its conditions for promotion to stable and its deletion if they cannot be met. Indefinite experimental status is not allowed.

### Infrastructure notifications and logs

23. A CloudWatch metric alarm for notification is placed in the module that holds the resource that emits the metric (a general module or a module in a use case's `internal/`). No module that only gathers alarms is set up. Whether an alarm fires is decided by the specification of the side that emits the metric (the conditions under which it is reported, stopping emission while inactive, enabling a prerequisite feature), so that knowledge is placed in the same module as the resource. An alarm on a metric that a CloudWatch Logs metric filter emits is placed in the same module as the filter and the Log Group. Alarms that send actions to something other than the Topic (scaling and so on) are outside decision 23.
24. A module that holds an alarm takes the ARN of the same account's infrastructure notification Topic as an input, puts only that Topic in all of `alarm_actions`, `ok_actions` and `insufficient_data_actions`, and sets `actions_enabled` and `treat_missing_data` explicitly. The module decides the value of `treat_missing_data` per metric. Decision 24 applies to every metric alarm. A change that places an alarm sending actions to something other than the Topic decides, in the same change, how decision 24's targets are divided and the check for it.
25. A use case that holds a resource emitting a metric worth notifying has the ARN of decision 24's Topic as an input. A use case that stands before that Topic, and a use case that holds no resource emitting a metric worth notifying, do not take it, and write that they do not take it and why in the inputs section of that use case's `README.md`.
26. A use case that holds a resource that emits logs holds that log's Log Group itself (a Bucket for kinds that can only be delivered to S3). Whether to include the location in the outputs follows ADR-0201 decisions 8 and 9. S3 server access logs are delivered to CloudWatch Logs, not S3.

## Alternatives considered

### Option A: Cut modules per AWS service

Units like `ecs` / `rds` / `s3` are the public surface. Resource reusability is high, but one module carries several architectures, and optional variables and `enable_*` increase. This falls directly into ADR-0101's warning signs. Even when the public surface is the use case, if the general modules beneath it carry per-use-case differences through switching inputs, the same problem occurs in the module layer —— that is why decision 15 limits what general modules hold.

### Option B: Take the whole configuration in a single huge module

Users have a single place to enter input, but the input type grows huge and the impact of a change spans the whole repository. Partial tests and partial changes become impossible.

### Option C: Expose primitive modules and let users compose them

Expressiveness is high, but the correctness of the composition (consistency of network boundaries, IAM and observability) becomes the user's responsibility, and what the boilerplate guarantees effectively disappears.

### Option D: Expose Capability-level modules and provide combinations as Composition Presets

The public surface has two kinds: Capability and Preset. For a combination not in a Preset, users compose Capabilities, and as with Option C, the correctness of the composition moves to the user's responsibility.

### Option E: Set up a location for sharing separate from general modules

Set up a location outside general modules, such as `_shared/`, for parts used by several use cases. The general module layer is already the shared layer, so there are two locations and the decision of which to use remains. It tends to become a catch-all for parts that belong to neither.

### Option F: Make every module private to a use case and have no general modules

The path by which per-purpose differences flow into modules disappears. But mechanisms with the same shape in every use case (Public Access Block, encryption, buckets with enforced TLS, and so on) are written once per use case. A fix to an invariant must be followed in every use case, and the place for sharing invariants that ADR-0205 decision 12 allows disappears.

### Evaluation

| Axis | Option A: per service | Option B: single huge module | Option C: expose primitives | Option D: Capability + Preset | Option E: separate shared location | Option F: all modules private | Adopted: per use case, general module + internal |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Security | Medium | Medium | Low (composition is the user's responsibility) | Low (outside Presets is the user's responsibility) | Medium | Medium (fixes to invariants are scattered) | High |
| Testability | Low (combinations diverge) | Low (partial verification impossible) | Low | Medium | Medium | High | High (finite configurations) |
| Contract Clarity | Low | Low | Medium | Medium | Medium (two locations) | High | High (two locations, but the choice is decided by decision 15's criteria) |
| Scope Control | Low | Low | Low | Medium | Low (becomes a catch-all) | High | Medium (prescribes the decision flow, but decision 15 cannot be judged by machine) |
| Cognitive Load | Medium | High | High | High | Medium | Medium | Medium (the choice between a general module and `internal/` remains) |
| Upgradeability | Medium | Low | Low | Medium | Medium | Low (the same fix in each place) | High |
| Implementation duplication | Little | Little | Little | Little | Little | Much | Medium (parents with specific attachments are duplicated in `internal/`) |

## What is deliberately given up

- Exposure per AWS service, and the reusability it brings
- The freedom of composition that comes from exposing primitive modules externally
- Partial support for unsupported use cases
- Adding use-case-specific features to general modules (specific ones are placed in `internal/`)

## Guarantee scope

- Guaranteed: the completeness of use cases declared supported (safe defaults, tests, clarity of contracts). The layer rules of decisions 14, 17 and 18 are kept for the declared types and arguments. For types declared as a parent of an attachment type, the writable arguments that the Provider's schema deprecates are classified in the declaration
- Not guaranteed: configurations declared unsupported, and arbitrary combinations of use cases. The correctness of decision 18's declaration (having listed arguments that only the resource's NOTE reveals, the judgment of whether an attachment type replaces the whole document, the choice of arguments declared as held exclusively). Among duplicates where `count` and `for_each` instances of one attachment-type resource that replaces the whole document point to the same parent, those whose form does not select the parent resource directly by `each.key` or `count.index` (also `each.value` when `for_each` is the parent resource itself)

## Verification

- Each use case has a document describing supported / unsupported (its existence is checked by Static Analysis)
- Each use case has at least one reference and is the subject of Contract Tests and Policy Tests (ADR-0401)
- For an experimental use case, an ADR exists that says so and states its promotion and deletion conditions
- Policy Test (`plan.metric_alarm_actions`, `PLAN-ALARM-01`): the three actions of every metric alarm point only to the same single SNS Topic (decision 24). Checkov's CKV_AWS_319 looks at `actions_enabled`
- Decisions 23, 25 and 26 cannot be judged by machine. An alarm and the resource emitting its metric being in different modules, or a use case not writing in its README why it does not take the Topic, are signs of starting to break and are looked at in review
- The following are checked by Conftest reading JSON built from the HCL source in the Static Analysis layer (ADR-0501 decision 5)
  - The `*.tf` files directly under `usecases/<use-case>/` contain no `resource` blocks, no `provider` blocks, and none of the blocks of decision 14 that can be placed only in a root module (decision 14)
  - The `source` of a module block points only to the targets allowed per layer (decision 17)
  - The argument of an attachment-type resource that points to its parent references only a resource of the parent's type in the same module (decision 18). Which references are followed and what counts as a violation is held by `conftest/hcl/layer/`
  - A parent resource does not write an argument declared as writing the same setting as an attachment type. An attachment-type resource declared as replacing the whole document, and its `count` and `for_each` instances, do not reference the same parent from two or more places (decision 18). Whether the parent is the same is matched, since by the previous item the parent is pointed to by a reference in the same module, by the reference and the form of the index that selects the parent, not by plan values. A pair between separate resources that cannot be matched is treated as a violation, and among the instances of one resource, only the form that selects the parent directly is judged
  - For a parent argument declared as held exclusively, no attachment-type resource that writes the same setting references that parent (decision 18)
  - A resource of a type declared as placeable only once per account or Region exists only under the declared owning use case (`usecases/<owner>/`). env, general modules and other use cases do not declare that type directly (decision 16). The declaration of types and owners is held by `conftest/hcl/layer/`, and the Policy Test derives from it
  - For types declared as a parent of an attachment type, all writable arguments that the Provider's schema deprecates are classified in the declaration (decision 18)
- The declaration of decision 18 is held by `conftest/hcl/layer/`. When the same arguments are also listed in the declaration of ADR-0402 decision 17, one side is canonical and the other is derived from it
- Review: the choice of arguments in decision 18 that rests on the resource's NOTE, and the judgment of whether an attachment type replaces the whole document. Neither can be judged by machine, so they are review points for Pull Requests that change the declaration. The grounds for the judgment are placed in the Provider docs and the AWS API docs (ADR-0206 decision 3, ADR-0501 decision 21)

- Identifiers built from a naming rule (the proviso of decision 16): env's Unit Test runs the sender's module in the same test and confirms that the built value matches the output. However, the test holds a copy of the inputs passed to the sender (project and env), so drift between that copy and the real inputs does not show in this test

Decision 15 (general modules do not carry per-use-case differences) cannot be judged by machine. A kind of purpose or `enable_*` appearing in a general module's inputs, or arguments used only by a specific use case increasing, are signs of starting to break and are looked at in review. A mechanism that shows the signs is moved to `internal/`.

## Consequences

- Some user requests are explicitly answered "out of scope".
- Deciding to add a use case becomes a heavier procedure than deciding to add a setting.
- Even a setting that can be written with the parent's inline argument is written with an attachment type, except for arguments declared as held exclusively. When the Provider adds a deprecated argument to a parent's type, the layer check fails until it is classified.
- A mechanism that a general module cannot express is built in each use case's `internal/`. Duplication among them is not merged only because it is duplication (ADR-0205 decision 11).
- When a resource of a general module needs a specific attachment, the parent resource is placed in `internal/` together with it (decisions 15 and 18), so the invariants that parent holds are duplicated per use case, and following fixes is also per use case. The same shape of cost as the reason Option F was rejected is accepted, limited to this range.
- A change to a general module reaches every use case that calls it. A change to a general module's inputs and outputs is detected by the Contract Tests of the calling use cases (ADR-0401).
- Per-environment differences gather in env, and usecases do not know about environments.

## Conditions for revisiting

- When requests classified as unsupported recur across several use cases
- When a general module's inputs keep growing with switches for specific use cases
- When duplication across use cases' `internal/` reaches a level that hinders following security fixes
