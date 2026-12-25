# ADR-0102: Record AWS Config in the regions in use of every account, and deliver to log-archive

- Status: Accepted
- Date: 2026-11-24
- Scope: account-baseline
- Related: repository-wide/ADR-0204, repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0401, account-baseline/ADR-0001, account-baseline/ADR-0101, account-baseline/ADR-0103, audit-evidence/ADR-0106

## Context

Security Hub's Config.1 (Critical) checks that Config is enabled in the region, that recording covers the resources that enabled controls require, and that the recorder uses the service-linked role. It recommends limiting the recording of IAM global resources to one region. Item 3.3 of the CIS AWS Foundations Benchmark v3.0.0 and v5.0.0 requires enabling Config in every region. AWS SRA requires enabling Config in each region that holds resources, in the management account and in each member account.

repository-wide/ADR-0209 (default-regions-for-regional-controls) owns the regions where costly recording is placed, and decisions 1 and 8 of it limit them to the regions in use (the provider's region and us-east-1). Requests outside the regions in use are denied by the SCP of the member OUs and by the Deny of the management account's permission set (decision 9 of the same).

A customer managed recorder can be created only once per account x region. The delivery destination is the Config landing Bucket of `audit-evidence` in the log-archive account and the evidence key. Config cannot deliver to a Bucket with a default Object Lock retention (AWS Config Developer Guide "Working with the delivery channel"). So `audit-evidence` receives Config delivery in the landing Bucket with a per-account statement (`config.amazonaws.com` and `aws:SourceAccount`) and replicates it to the vault (audit-evidence/ADR-0106).

## Decision

1. The Config recorder, delivery channel, recorder status and retention are placed in every region in use of repository-wide/ADR-0209 decision 8 (used_by_partition of modules/default-regions).
2. The recorder uses the service-linked role (`AWSServiceRoleForConfig`). account-baseline/ADR-0103 (service-linked-roles-by-arn-reference) owns how the SLR is held.
3. The recording scope is all supported resources, and IAM global resources are recorded only in the provider's region (home). The recording frequency is `CONTINUOUS`. Scope and frequency are not inputs.
4. The delivery destination is received through the input `config_delivery` (the `bucket_name` of the Config landing Bucket of `audit-evidence`, and the `kms_key_arn` of the evidence key). The key is received by ARN, not by alias.
5. The retention days of the configuration history are received through the input `config_history_retention_days` (an integer from 30 to 2557 inclusive).

## Alternatives considered

### Option A: Keep it resident, and stop the recorder while it is not used

Changes while it is stopped are not recorded, and Config.1 is not met either. It is also incompatible with the SCP that denies stopping.

### Option B: Deliver to one organization Bucket with a custom IAM role and `aws:PrincipalOrgID` (the advice of the Config documentation)

It fails the SLR check of Config.1. `audit-evidence` receives with per-account statements.

### Option C: Place in every region of the set of account-baseline/ADR-0101 (the 17 enabled by default)

Outside the regions in use, requests are denied by the SCP, and almost no resources to record arise. Even so, the per-account, per-region recording fee is charged. It contradicts repository-wide/ADR-0209 decision 1.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Low | Medium | High | High |
| Testability | Medium | Medium | High | High |
| Contract Clarity | Low | Medium | High | High |
| Maintainability | Low | Low (holds a role) | Medium | High |
| Scope Control | Low | Medium | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Letting the user choose the recording frequency and scope

## Guarantee scope

- Guaranteed: in the reference plan, the four Config types exist in each region in use (and not in the other regions of the set enabled by default), the recorder's `role_arn` has the form of the Config SLR's ARN, the status is enabled, and the recorder that records global resources is in exactly one region. `config_delivery` reaches the delivery channel of each region. The plan fails when the provider's region is outside the set (when no recorder records global resources) and when the set is empty
- Not guaranteed: that the provider regions of the `env` roots are aligned (the expectation of aggregator-check presupposes it)
- Not guaranteed: that delivery reaches a Bucket in another account with the SLR as the principal. That the delivered history is replicated to the vault (audit-evidence/ADR-0106). That the range of `config_history_retention_days` matches the range the API accepts

## Verification

- Unit Test: `recorder_per_region` in `internal/config-recorder/tests/` confirms the SLR's service name, continuous recording of all resources, global recording only in home, the delivery destination, the status and the retention days. `home_region_outside` confirms that the plan fails on the recorder's precondition when the provider's region is outside the set, and `empty_regions` confirms that an empty set is rejected
- Contract Test: `workload_account` in `tests/contract.tftest.hcl` confirms the Config composition and the delivery destination. `workload_account` confirms that the set of recorders is the regions in use (`ap-northeast-1` and `us-east-1`). `tests/validation.tftest.hcl` confirms the form of the key in `config_delivery` and the range of the retention days
- Policy Test (`make tf-policy`): `PLAN-ACB-01` (in an instance that holds even one Config type, the four types exist in exactly each region of the copy of the regions in use in `conftest/plan/decl.json`, with none missing and none extra), `PLAN-ACB-02` (`role_arn` and status), `PLAN-ACB-03` (global recording in one region)

## Consequences

`writers.config_source_accounts` of `audit-evidence` needs the ID of each account that calls this use case.

## Deviation from the official recommendation

- Recommendation departed from: item 3.3 of the CIS AWS Foundations Benchmark v3.0.0 and v5.0.0 (enable Config in every region). The 15 regions outside the regions in use in each account
- Reason: repository-wide/ADR-0209 decision 1 (costly recording only in the regions in use). Requests outside the regions in use are denied by the SCP and the Deny of the permission set (decision 9 of the same)
- Use case constraint: the regions in use are only the provider's region and us-east-1
- Impact
  - security: there is no configuration history for resources that the SCP exception principals (the CI plan and apply roles, service-linked roles, management account principals) created outside the regions in use ("What is deliberately given up" of repository-wide/ADR-0209)
  - availability: unchanged
  - cost: the recording fee of 15 regions is not charged
- Relation to Config.1 and AWS SRA:
  - Config.1 requires Config in the regions where Security Hub is used, and Security Hub is also placed in the regions in use, so it does not fail
  - "each member account and AWS Region that contains the resources" of AWS SRA is met by limiting the regions that hold resources to the regions in use. Resources that the SCP exception principals (repository-wide/ADR-0209 decision 9) created outside the regions in use are not recorded, and for those resources it is not met
- Alternative: Option C
- Conditions for revisiting: any of the conditions for revisiting of repository-wide/ADR-0209

## Conditions for revisiting

- Any of the conditions for revisiting in "Deviation from the official recommendation" above
- When a user who wants to change the recording frequency or scope appears (add it as a semantic input)
