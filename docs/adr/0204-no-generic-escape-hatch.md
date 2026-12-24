# ADR-0204: Provide no Generic Escape Hatch

- Status: Accepted
- Date: 2026-09-15
- Scope: repository-wide
- Related: ADR-0101, ADR-0102, ADR-0201, ADR-0203, ADR-0301

## Context

When a request outside the supported scope arises, adding an "anything goes" setting like the following solves it in the short term.

```hcl
extra_iam_policy_json
additional_security_group_rules
resource_overrides
extra_tags_by_resource
custom_resource_arguments
```

But an Escape Hatch leaks the implementation outside the boilerplate's contract. The result is the following state.

- Even within the same use case, the real configuration differs per user
- The configuration actually running falls outside the boilerplate's test scope
- Security invariants cannot be maintained (permissions and communication paths can be added from outside)
- The impact of an upgrade cannot be judged
- Users depend on the schema of Provider resources (ADR-0201 does not hold)

Further, an Escape Hatch hides a design signal: "the definition of the use case is insufficient". The request is not recorded, and the chance to promote it into a formal contract is lost.

## Decision

1. Do not provide generic setting injection points. Specifically, do not expose variables of the following forms.

   - Ones that receive an arbitrary IAM policy document or policy statement (for example `extra_iam_policy_json`, `additional_iam_statements`)
   - Ones that receive arbitrary security group rules (for example `additional_security_group_rules`)
   - Ones that override the arguments of internal resources (for example `resource_overrides`, `custom_resource_arguments`)
   - Ones that inject settings per internal resource (for example `extra_tags_by_resource`)
   - Ones that make additional arbitrary resources be created

2. "Generic" means that the meaning of the value received depends on the representation of the AWS Provider or the AWS API, not on the semantics of the use case. Even if its name is not `extra_*`, anything that meets this condition is treated as an Escape Hatch.
3. For a new request, choose one of the following three options.

   1. Add a semantic contract as a formal feature of the boilerplate (ADR-0201)
   2. Separate it as a new use case (ADR-0102)
   3. Judge it outside the boilerplate's responsibility (record it per ADR-0102 decision 7)

4. Do not introduce a provisional Escape Hatch while the judgment is deferred.
5. Tags are attached through the following two paths only.

   1. Common tags: a single repository-wide input attaches them uniformly to every resource the boilerplate creates.
   2. Ownership tags: the pair of ownership tags issued as a permission condition is attached only to the resources that condition protects. The use case places in its public contract a provider alias used only when creating those resources, and the caller adds the pair of ownership tags to that provider's default tags. The ADR of the use case that places the alias lists the resources created with that alias.

   Do not provide inputs that specify tags per resource or per resource type (including variables that receive a map of tags).
6. For IAM, when permissions must be added, extend the vocabulary of semantic permission specification (ADR-0301). Do not solve it by receiving a policy document.
7. For networking, when communication paths must be added, define them as a contract that specifies the destination semantically (the target use case or a logical role). Do not solve it by specifying CIDRs or rules directly.
8. This ADR has no exception clause. If an exception is judged necessary, redefine the scope and limits in a new ADR that supersedes this ADR.

## Alternatives considered

### Option A: Provide an Escape Hatch, and leave its use at the user's own risk

Unsupported requests can be met immediately, and the pressure to add features goes down. But the scope the boilerplate can guarantee differs per user, and the premise "guarantee the completeness of the supported use cases" (ADR-0101) no longer holds.

### Option B: Provide an Escape Hatch, and warn and check on use

An operation that detects dangerous injection with Policy Tests. Only known patterns can be detected, and it is powerless against unknown configurations. Also, a configuration that passes the check is mistaken for "supported".

### Option C: A limited Escape Hatch (only specific resources can be overridden)

Narrowing the scope seems to limit the impact, but the target resources become fixed in the public contract, and ADR-0202 no longer holds.

### Evaluation

| Axis | Option A: own risk | Option B: with checks | Option C: limited override | Adopted: provide none |
| --- | --- | --- | --- | --- |
| Security | Low | Medium (known patterns only) | Medium | High |
| Testability | Low (the real configuration is unknown) | Low | Medium | High |
| Contract Clarity | Low | Low | Medium | High |
| Upgradeability | Low | Low | Low | High |
| Scope Control | Low | Low | Medium | High |
| Responsiveness to requests | High | High | Medium | Low (deliberate) |

## What is deliberately given up

- A means of meeting unsupported requests immediately
- Solving through workarounds on the user's side
- Extending the configuration without changing the boilerplate

## Guarantee scope

- Guaranteed: as long as a use case is used, the real configuration is within the boilerplate's test scope
- Not guaranteed: a means of realizing configurations the boilerplate does not provide

## Verification

- Static Analysis: a forbidden-pattern check on public variable names (prefixes and suffixes such as `extra_`, `additional_`, `override`, `custom_`, `_json`).
- Static Analysis: detection of definitions suspected of receiving JSON through a public variable of type `string` (those whose description or name contains policy/json/document).
- Contract Test: a snapshot of the public variable schema makes the addition of Escape Hatch-like inputs reviewable.
- Policy Test: verify that the generated IAM policies and security group rules match the set derived inside the boilerplate (that no element of external origin exists).

## Consequences

- An unsupported request is not solved until it is classified as a feature addition, a new use case, or out of scope.
- Requests are not absorbed into an Escape Hatch, and become visible as design decisions.
- Short-term responsiveness goes down.

## Conditions for revisiting

- When requests that cannot be classified into any of the three options (decision 3) arise repeatedly
- When the granularity of use case definitions itself needs revisiting
