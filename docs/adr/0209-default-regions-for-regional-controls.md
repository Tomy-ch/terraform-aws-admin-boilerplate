# ADR-0209: Place per-region safe-side settings in every region enabled by default, limit costly detection and recording to the regions in use, and deny requests outside them

- Status: Accepted
- Date: 2026-11-25
- Scope: repository-wide
- Related: ADR-0001, ADR-0102, ADR-0204, ADR-0205, ADR-0207, ADR-0208, ADR-0301, ADR-0401, ADR-0702

## Context

The AWS Foundational Security Best Practices and the CIS AWS Foundations Benchmark in AWS Security Hub have controls evaluated per pair of account and region (EC2.7, IAM.28, Config.1, EC2.172, SSM.6, SSM.7, EMR.2, GuardDuty.1, and others). AWS SRA requires default EBS encryption to be enabled in "every account and Region". Principals can create resources even in regions that are not used.

According to "Enable or disable AWS Regions in your account" in the AWS Account Management Reference Guide, regions launched before March 20, 2019 are enabled by default and cannot be disabled. The aws partition has 17 of them. Regions launched after that are opt-in. The set of default regions therefore neither grows nor shrinks.

More than one use case places per-region settings (the per-account control settings, and the designation of the organization's delegated administrators). The CI role's permissions and the runner's egress destinations (`.github/egress.toml`) need the same set. `make egress-check` failed when a block's `region` was not a region-shaped literal. The CI role's permissions were limited to the provider's region and us-east-1 by ADR-0208 decision 4.

IAM's `aws:RequestedRegion` represents the region of the endpoint the request called, and is always included in the request context ("AWS global condition context keys" in the IAM User Guide). The region in the ARN of a per-region resource matches the region of the endpoint that received the request.

Costly detection and recording (AWS Config recording, GuardDuty, Security Hub, Inspector) are billed per account and region. Placing them in unused regions means paying for regions that hold no resources. AWS Organizations SCPs can deny requests by the request's region (`aws:RequestedRegion`) (the AWS example SCP). SCPs do not apply to the management account or to service-linked roles (AWS Organizations User Guide).

## Decision

1. Among the safe-side settings evaluated and applied per region, the controls with no charge (default EBS encryption, the account's IAM Access Analyzer external access analyzer, the SSM, EMR and VPC settings, and others) are placed in every region of the set of decision 2. Costly detection and recording, the designation of delegated administrators for them, and the analysis the delegated administrator places for the organization (IAM Access Analyzer's organization external access analyzer) are placed in the regions in use of decision 8.
2. The set is, per partition, the regions AWS enables by default (those that are not opt-in). For aws it is 17. The set is held exactly once, as the output `by_partition` (a literal map keyed by partition) of the general module `modules/default-regions`, and is not written as a literal anywhere else in Terraform. No key is placed for a partition that has no set. The set is not a user input (ADR-0204 decision 2, ADR-0208 decision 3). What ADR-0205 decisions 1 and 2 reject is external modules; a general module referenced by a relative path inside the repository (decision 3 of the same) is not one.
3. A use case that places the settings keeps a single provider, takes `by_partition[data.aws_partition.<name>.partition]` as `for_each`, and places the resource with `region = each.key`. In a partition with no key, the placing use case stops the plan. Do not use the result of `data.aws_regions` as `for_each`.
4. The CI role's permissions for resources placed in the set of decision 2 are limited to the regions of that set. The CI role's permissions for resources placed in the regions in use of decision 8 (costly detection and recording, the designation of delegated administrators, and the analysis the delegated administrator places for the organization) are limited to the regions in use. An Allow on a Resource whose ARN carries a region enumerates the ARN for each target region. In the same role's inline policy, or in a customer managed policy attached to the same role, place a Deny (Resource `"*"`) that denies those Actions when the condition `StringNotEquals` on `aws:RequestedRegion` holds outside the target set. However, when an Action of a resource placed in the regions in use is also used by a resource placed in the set of decision 2 (creating an IAM Access Analyzer analyzer), do not place a Deny that denies that Action outside the regions in use, and limit the Allow for the resource placed in the regions in use to the ARN of those regions. Only when enumerating the regions of the ARN exceeds the policy character limit, and the Deny above in the same role denies all Actions of that Allow outside the target set, may the region part of the ARN be `*`. Record the set of allowed regions and its grounds, and the check that confirms the Deny's coverage of Actions, in that use case's ADR (ADR-0301 decision 11). Per-region Actions with no resource-level permissions are also limited by the same Deny that denies outside the target set. For Actions that accept a service-specific region condition key (`ec2:Region`), the Allow also carries the target set as a condition. Settings that exist once per account and Actions of global services are not included in the Deny. In a partition with no key in the set, these statements are not placed.
5. `make egress-check` reads `region = each.key` as each region of the set obtained by statically resolving the block's `for_each` from the root. The resolvable forms are a closed list (the `egress/` row of `scripts/README.md`), and it fails on an unresolvable form, an empty set, or an element that is not region-shaped. `data.aws_region.<name>.region` is resolved as the region of the root's aws provider (so the regions in use of decision 8 can be built in a resolvable form). A scalar `region` is limited to a literal, per ADR-0208 decision 1. `.github/egress.toml` holds a copy of the set in `region_set`, and writes per-region destinations in a form containing `{<set>}`. `make egress-check` also confirms that regions can be resolved in the use case's `reference/` root (ADR-0702 decision 20).
6. Copies of the set are limited to `region_set` in `.github/egress.toml` for tools that do not read Terraform, `default_regions` in `conftest/plan/decl.json`, and, for the regions in use, `organization_baseline.unused_regions.used_regions` in `conftest/plan/decl.json`. `make egress-check` and the Policy Test fail on drift. `region_set` is added by the change that declares a job running a root that places resources in the set. Test expectations do not count as copies (drift is caught by that test failing).
7. When a service is not offered in some region of the set, do not silently adopt a form that places it in only part of the set. Record it in the placing use case's ADR as a deviation under ADR-0207 decision 11.
8. The regions in use are the caller's provider region and us-east-1. us-east-1 is the region that requests to global services go to. The output `used_by_partition` of `modules/default-regions` builds them from the input `home_region` (the value of the caller's `data.aws_region`; not a user input).
9. In member accounts, requests outside the regions in use are denied by SCP (the shape of the statement is organization-baseline/ADR-0101 (organizational-units-and-policies) decision 12). In the management account, where SCPs do not apply, they are denied by a Deny in the permission set that can create resources (`organization_admin`), with a statement of the same `NotAction` and region condition as the member SCP (it carries no SCP exception condition; organization-baseline/ADR-0204 (identity-center-permission-sets) decision 3). break-glass, root, and the management account's CI role are outside the permission set and are not limited by this Deny.

## Alternatives considered

### Option A: Hold the set as a literal in each use case that places resources in it

A copy is made per user, and a Policy that checks for drift is needed per user.

### Option B: Use `data.aws_regions` as `for_each`

The set is not fixed at plan time, so permissions and egress cannot be pinned. Opt-in regions join silently.

### Option C: Enumerate the permission ARNs per region

It allows the same requests as decision 4, but with the 17 regions of aws, the policies for reading and managing per-region controls exceed the 6,144-character limit of a customer managed policy. Each added policy lengthens the inline policy of the role that manages the CI role, which passes 90% of its limit.

### Option D: Allow with ARNs whose region is `*`, without a condition

It includes opt-in regions. In the management account, where SCPs do not apply, they become reachable once an opt-in region is enabled.

### Option E: Write egress destinations with a region wildcard

The declaration check rejects a `*` in the middle. Such a wildcard would also match endpoints of opt-in regions. The destination's region cannot be read, so it falls out of the cross-check against the regions where resources are placed.

### Evaluation

| Axis | Option A | Option B | Option C | Option D | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | High | Medium | High | Low | High |
| Testability | Medium (a check per copy) | Low | High | Medium | High |
| Contract Clarity | High | Medium | High | Medium | High |
| Maintainability | Low (copies multiply) | Low | Low (policies multiply) | High | Medium (correspondence between Deny and Allow) |
| Scope Control | Medium | Low | Medium | Low | High |

For the definitions of the axes, see ADR-0101.

## What is deliberately given up

- Costly detection and recording outside the regions in use. It does not detect principals that are SCP exceptions (the CI plan and apply roles), privileged `sts:AssumeRoot` sessions, service-linked roles, or management account principals acting outside the regions in use, nor Actions in the SCP's `NotAction` (`config:*`, `kms:*`, `chatbot:*`, and others; the list is organization-baseline/ADR-0101 decision 12) being called outside the regions in use
- Using opt-in regions
- Placing per-region safe-side settings in partitions that have no set
- Reading the CI role's Allow from an enumeration of complete ARNs including the region alone (the scope is read together with the Deny)

## Deviation from official recommendations

The record of repository-wide/ADR-0207 (default-value-policy) decision 11.

- Official recommendations deviated from: the AWS SRA checklist's "GuardDuty detector MUST be enabled for all Regions.", AWS Security Hub GuardDuty.1's "It is highly recommended that you enable GuardDuty in all supported AWS Regions. Doing so allows GuardDuty to generate findings about unauthorized or unusual activity, even in Regions that you do not actively use.", and 3.3 of CIS AWS Foundations Benchmark v3.0.0 and v5.0.0 (enable AWS Config in all regions)
- Why it deviates: the reason for the recommendations is to see unauthorized activity in unused regions. This repository denies that activity itself (decision 9)
- Use case constraint: the regions in use are only the provider's region and us-east-1
- Impact
  - security: the activity of the principals listed in "What is deliberately given up" above is not detected outside the regions in use
  - availability: unchanged
  - cost: no per-account detection and recording charges are incurred outside the regions in use. The amount has not been estimated
- Alternative: also place costly detection and recording in every region of the set of decision 2 (the shape before this ADR)
- Conditions for revisiting: the "Conditions for revisiting" section at the end

Config.1 ("Config.1 requires that AWS Config is enabled in all Regions in which you use Security Hub CSPM.") is not deviated from, because Security Hub is also placed in the regions in use. Default EBS encryption (SRA's "every account and Region") is placed in every region by decision 1.

## Guarantee scope

- Not guaranteed: that the copy of the regions in use (`organization_baseline.unused_regions.used_regions` in `decl.json`) matches the provider region of the real environment. The Policy Test compares it only with the SCP condition of the reference plan (whose provider region is Tokyo)
- Guaranteed: Terraform consumers that call the module use the same set (the output of the same module). The copies do not drift from the Terraform set (`decl.json` by the Policy Test; `region_set` by `make egress-check` when there is a job running a root that places resources in the set). The Actions of the CI role's Allow whose ARN region is `*` are included in a Deny, in the same role's inline policy or in a customer managed policy attached to the same role, that denies outside the set (for Actions of resources placed in the regions in use, outside the regions in use), and that Deny's set matches the declaration (Policy Test). The regions named by the CI role's Allow (those whose ARN region is neither `*` nor contains `?`) are limited to the regions in use (Policy Test). The Allow in the proviso of decision 4, limited by Resource to the regions in use without a Deny, is limited by this. Decision 4 also permits an Allow that enumerates the regions of the set of decision 2, but this check fails an Allow that names a region outside the regions in use. The first change that uses an enumeration of the set of decision 2 widens this check to the target set per Action. Per-region Actions with no resource-level permissions are included in the Deny (Unit Test). A configuration whose `region = each.key` set cannot be resolved fails in the CI roots and in the reference roots
- Not guaranteed: that an Allow enumerating regions is accompanied by a Deny in the same role that denies outside the target set (decision 4). The Policy Test of the correspondence between Deny and Allow looks only at Allows whose ARN region is `*`. That the regions of an enumerating Allow are within the regions in use is checked by the named-region check above
- Not guaranteed: rejecting a consumer that writes the same set as a literal without calling the module. Only review catches it
- Not guaranteed: that the Deny actually denies requests outside the set in real AWS (the Policy Test looks at the shape of the Deny statement, not at actual requests; ADR-0401 decision 5). That the service is offered in every region of the set (decision 7 is confirmed by the placing use case when work begins)

## Verification

- Unit Test: `modules/default-regions/tests/` (the count and representative elements), the exact match and length of the documents of use cases that hold the permissions, and the match between the Deny's Actions and the Actions of the per-region Allows
- Policy Test (`make tf-policy`): the regions of the placing use case's reference plan are in `default_regions` of `decl.json` with nothing missing or extra; the correspondence between the CI role's Allows whose ARN region is `*` and the Deny, and the Deny's set; the regions named by the CI role's Allow are limited to the regions in use; the target policies are present in the input (`PLAN-REGION-*`)
- `make egress-check`, and the Go tests of `scripts/toolchain/egress`

## Consequences

- Use cases that place resources in the set call `modules/default-regions`. A use case newly placing resources in the set adds the CI role's Allow in the shape of decision 4, adds to the Deny's Actions, and declares the egress destinations of the placing root with the `region_set` template
- Instances of resources placed in the set multiply by the number of regions in the set

## Conditions for revisiting

- When AWS changes the definition of regions enabled by default
- When a user who uses opt-in regions appears
- When a user who uses a partition other than aws appears
- When a use case appears whose service is not offered in a region of the set (decision 7)
- When the regions in use are increased
- When principals that SCPs do not apply to (the management account, service-linked roles) need a path to create resources outside the regions in use
