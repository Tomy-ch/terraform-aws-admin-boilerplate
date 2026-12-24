# ADR-0302: Place one AWS Config organization aggregator in the provider's region and aggregate all regions

- Status: Accepted
- Date: 2026-12-09
- Scope: security-tooling
- Related: repository-wide/ADR-0201, repository-wide/ADR-0204, repository-wide/ADR-0207, repository-wide/ADR-0301, repository-wide/ADR-0401, account-baseline/ADR-0102, deployment-identity/ADR-0201, organization-baseline/ADR-0101, security-tooling/ADR-0001, security-tooling/ADR-0201, security-tooling/ADR-0301

## Context

`account-baseline` places AWS Config recording (the recorder and delivery) in every account that has a workload root, in the regions in use (repository-wide/ADR-0209 decision 8) (account-baseline/ADR-0102 (config-recorder-in-every-account)). The recorded configuration and compliance state exist per account and region, and this repository has no means to query them in one place.

The Security Tooling account section of the AWS Security Reference Architecture (SRA) says "The AWS Config delegated administrator account SHOULD also aggregate resource configuration and compliance data from all member accounts", and the SRA checklist says "AWS Config MUST have an organization aggregator set up. The aggregator includes all Regions." The Config delegated administrator is designated as the security account (`config.amazonaws.com`).

An organization aggregator takes an IAM role through which Config reads the list of the organization's accounts. The AWS Config Developer Guide page on creating an aggregator shows two ways for that role to hold its permissions.

- The console procedure: "In the IAM console, attach the `AWSConfigRoleForOrganizations` managed policy to your IAM role."
- The CLI procedure: "If have not attached a policy to your IAM role, attach the `AWSConfigRoleForOrganizations` managed policy or enter the following command". The command that follows creates a customer managed policy that allows four Actions, `organizations:ListAccounts`, `organizations:DescribeOrganization`, `organizations:ListAWSServiceAccessForOrganization` and `organizations:ListDelegatedAdministrators`, on Resource `*`

The Actions of the AWS managed policy `AWSConfigRoleForOrganizations` are the same four. The example role trust on the same page trusts only `config.amazonaws.com` and has no condition.

The official documents conflict. The AWS Config API Reference says the delegated administrator can call `PutConfigurationAggregator` ("If the caller is a registered delegated administrator, AWS Config calls `ListDelegatedAdministrators` API to verify whether the caller is a valid delegated administrator."). The AWS Provider documentation for `aws_config_configuration_aggregator` says "you must be signed in to the master account". This ADR follows the AWS documentation.

Whether the aggregator carries `aws:SourceAccount` and `aws:SourceArn` when it assumes the role is not settled by the official documentation. The Developer Guide recommends the two keys as a general point about Config and gives their values for the recorder role. The aggregator examples (CLI, CloudFormation, Provider) have no condition in the trust.

Deleting the aggregator also deletes the aggregated data (Service Authorization Reference: "delete the specified configuration aggregator and the aggregated data associated with the aggregator"). Config deletes the organization's data when the role has been invalid for more than 7 days (the Troubleshooting (aggregate-data-troubleshooting) page of the Developer Guide: "If the IAM role is invalid for more than 7 days, AWS Config deletes data for entire organization.").

The SCP `deny-detection-stop` has a statement that denies creating, updating and deleting the aggregator to everyone except the security CI apply (security-tooling/ADR-0201 (detection-stop-denied-by-scp)).

This ADR decides where and with what scope to place the aggregator, and what to pass to Config. security-tooling/ADR-0301 (no-organization-config-rules) decides Config rules and conformance packs.

## Decision

1. Place one organization aggregator in the provider's region of the security account. Name it `<project>-organization`. It has one source, the organization, and aggregates all regions (`all_regions`). It does not enumerate regions and has no account source. Do not attach tags (repository-wide/ADR-0204 (no-generic-escape-hatch) decision 5).
2. Place one role that Config assumes. Name it `<project>-security-sec-config-org`. Attach the permissions boundary of `security-tooling` (deployment-identity/ADR-0201 (enumerated-permissions) decisions 14 and 15). The trust is `config.amazonaws.com` only, limited to requests from this account by the condition `StringEquals` on `aws:SourceAccount` (an independent judgment; repository-wide/ADR-0207 (default-value-policy) decisions 3 and 4). If Config does not carry this key, the aggregator cannot assume the role. In that case, write the reason in this ADR first, then remove the condition.
3. The role's permissions are the four organization read Actions (`organizations:DescribeOrganization`, `organizations:ListAccounts`, `organizations:ListAWSServiceAccessForOrganization`, `organizations:ListDelegatedAdministrators`). These are the same Actions as the policy the official CLI procedure shows. Hold them as an inline policy, written as one statement per Action with Resource `"*"` (repository-wide/ADR-0301 (least-privilege-policy) decision 9). Do not attach the AWS managed policy (decision 10 of the same). Do not make it a customer managed policy as in the official example either. The security CI apply role has no permission to attach policies to `security-tooling` roles (`iam:AttachRolePolicy`), and the roles `security-tooling` creates are aligned on holding only inline policies. The inline policies and managed policies are pinned by exclusive lists.
4. Create the aggregator after the role's inline policy and the exclusive lists. The Provider does not retry `PutConfigurationAggregator`, so declare the order.
5. Make the aggregator a type protected from replacement and deletion (`plan.stateful_protection`). The security CI apply role does not hold deletion of the aggregator (deployment-identity/ADR-0201 (enumerated-permissions) decision 18).
6. Do not add public inputs or outputs. Nothing in this repository reads the aggregator's data (repository-wide/ADR-0201 (public-interface-policy)).

## Alternatives considered

### Option A: Attach the AWS managed policy

This is the shape of the official console procedure. It follows AWS when AWS adds Actions. The security CI apply role needs `iam:AttachRolePolicy` and a declaration of the policies it may attach (`PLAN-AWP-04`). AWS managed policies are used only for service-linked roles and where AWS requires their use for the function (repository-wide/ADR-0301 (least-privilege-policy) decision 10). No statement has been found that the use of this policy is required for the function.

### Option B: Create and attach a customer managed policy

This is the shape of the official CLI procedure, and also fits the wording of repository-wide/ADR-0301 (least-privilege-policy) decision 10 (customer managed policies apart from AWS managed ones). It adds a policy resource and the permission to attach it. Like the adopted option, it does not follow AWS when AWS adds Actions.

### Option C: Do not place an aggregator

This departs from the MUST of the SRA checklist and the SHOULD of the body text. Security Hub aggregation does not carry resource configuration, so it is no substitute.

### Evaluation

| Aspect | Adopted option | Option A | Option B | Option C |
| --- | --- | --- | --- | --- |
| Security | The role's permissions are pinned to the four enumerated Actions | Actions that AWS adds are attached without a change | Same as the adopted option | Configuration and compliance state cannot be queried in one place |
| Testability | Unit Test and Policy Test check the inline policy statements by exact match | The contents of the attached policy are not visible in the plan | The policy statements are checked by exact match | No check is added |
| Contract Clarity | The public contract does not change | Same | Same | Same |
| Scope Control | `security-tooling` and the boundary's Allow | Reaches the CI role's permissions and the `PLAN-AWP-04` declaration | Same as left | Documents only |
| Relation to official recommendations | The same four Actions as the official CLI procedure. Only how they are held (inline) differs from the official example (customer managed policy) | The shape of the official console procedure | The shape of the official CLI procedure | Departs from the MUST |

## What is deliberately given up

- Following the Actions that AWS adds to the managed policy
- An entry point that reads the aggregator's data, and saving queries over the aggregation (advanced query)
- Deletion and replacement of the aggregator by the security CI
- Tags on the aggregator and the role

## Guarantee scope

- Guaranteed (all of these are guarantees on the reference and env plans; Unit Test and Policy Test)
  - That there is one aggregator, its source is the one organization source, `all_regions` is true, and it has no region enumeration, account source or tags
  - That the role the aggregator passes is the declared role (on the plan after apply; on the create plan the role ARN is not fixed, so the Unit Test's mock apply checks it)
  - That the role's trust is one statement that allows only `config.amazonaws.com`, limited to requests from this account
  - That the role's inline policy is only the four organization reads, and that inline policies and managed policies are pinned by exclusive lists
  - That a plan that replaces or deletes the aggregator fails on `plan.stateful_protection`
  - That the role's name is in the Resource of the statement of the SCP `deny-detection-stop` that protects the role (organization-baseline's `PLAN-ORG-12` and Unit Test; the correspondence between the two is a match of the name strings)
- Not guaranteed
  - **That the aggregator can be created from the delegated administrator with the current registration (the one for `config.amazonaws.com`).** The official documents conflict (Context). It is not known until the first apply
  - **That Config can assume this role.** That Config carries a value matching the `aws:SourceAccount` condition has not been confirmed. If it does not match, the aggregator can be created but aggregates nothing
  - The range of accounts and regions that are aggregated
  - That the aggregated data persists. If the role is invalid for more than 7 days, Config deletes the organization's data
  - That an SCP protects the role and the aggregator in the security account. `deny-detection-stop` has no attachment (security-tooling/ADR-0201 (detection-stop-denied-by-scp) decision 7). Until it is attached, other principals in the security account can change the role's trust, inline policy and boundary, and the aggregator
  - That `DenyTrailRoleChange` of the SCP `deny-detection-stop` actually denies operations on the role Config assumes. It is not tried in the real environment (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 11). Policy Test and Unit Test confirm by string match that the `Resource` of `DenyTrailRoleChange` contains the Config role name.
  - That the role holds Actions that AWS adds as required for the aggregator. The role's permissions are pinned to the four enumerated Actions and do not follow revisions of the AWS managed policy. If they become insufficient, the aggregator's source status becomes failed or the aggregated range has gaps. The only means of knowing is a human check
  - That the security CI apply role does not create other aggregators in the provider's region. That role can create and update any aggregator in the provider's region (deployment-identity/ADR-0201 (enumerated-permissions) decision 13). Policy Test fails an aggregator outside the declaration on the plan

## Verification

- Checks per decision

  | Decision | Unit Test (`terraform test`, mock plan) | Policy Test (the reference plan and the real plan of the security workload) | Outside the plan |
  | --- | --- | --- | --- |
  | 1 | The aggregator's name, one organization source, `all_regions`, and no region enumeration, account source or tags. The name the usecase builds (`<project>-organization`) | `PLAN-SECTOOL-15`: the declared aggregator exists, the shape of the source, no tags, and no aggregator outside the declaration in the input. The ARN of the role the aggregator passes carries the declared role's name and the account of the boundary ARN (when the role ARN is not fixed on the create plan, the reference target cannot be seen) | The range actually aggregated is a human check |
  | 2 | Exact match of the role's name, boundary and trust document. The name when `project` is 35 characters. Rejection of a boundary from another account or partition | `PLAN-SECTOOL-15`: the trust is one statement that allows only `config.amazonaws.com`, limited to the account of the boundary ARN. `plan.workload_role_boundary`: the role's boundary | That Config can assume the role is a human check |
  | 3 | Exact match of the inline policy document. The two exclusive lists | `PLAN-SECTOOL-15`: the inline policy holds exactly the four reads, as one Allow statement per Action. The exclusive lists are that one inline policy and no managed policy. The input has no resource that attaches an inline or managed policy other than the declared one to this role | — |
  | 4 | — | — | An HCL rule (`RO005` of `conftest/hcl/resource_order`) checks the `depends_on` declaration: the aggregator has the inline policy and the two exclusive lists in `depends_on`. The actual order of creation in AWS is not checked |
  | 5 | — | The declaration of the protected type in `plan.stateful_protection`. That the CI role does not hold deletion is checked by the deployment-identity Unit Test | — |
  | 6 | — | — | — |

- Real environment (human): after the aggregator is placed, read with the security read-only principal that exactly one aggregator exists, that the source status is succeeded, and the range of aggregated accounts and regions. A separate change that lands at the same time as the aggregator adds the entry point for reading. Until then, a human types `aws configservice describe-configuration-aggregator-sources-status`. Write the result in the Pull Request
- Integration Test and E2E Test do not run against the real environment (repository-wide/ADR-0401 (testing-policy) decision 5). Record the observations that remain besides plan, promotion apply and drift, and the failure modes they do not see, in the format of decision 12 of the same. **The remaining observations are no substitute for Integration Test**

    | Failure mode | Remaining observation |
    | --- | --- |
    | The aggregator cannot be created from the delegated administrator | The first apply to security |
    | Config cannot assume the role (trust condition, boundary) | Human check (source status) |
    | The aggregated range has gaps | Human check |
    | Drift after creation | Scheduled drift detection of the env root |
    | The role becomes invalid and the data is deleted | Human check (only the state at the time it is typed) |

## Consequences

- The security CI role holds creating and updating, listing, and reading tags of the aggregator, and PassRole for the one role Config assumes (deployment-identity/ADR-0201 (enumerated-permissions) decisions 13 and 14)
- The statement of the SCP `deny-detection-stop` that protects roles names the role Config assumes by its full name (security-tooling/ADR-0201 (detection-stop-denied-by-scp) decision 1)
- To retire or rename the aggregator, a human deletes it with a security principal. After `deny-detection-stop` is attached to the Security OU, principals other than the security CI apply cannot delete the aggregator, so revise the SCP statement first
- The README's failure table holds the diagnosis and the rollback when the first apply fails

## Conditions for revisiting

- When the first apply fails for lack of a delegation registration (consider registering `config-multiaccountsetup.amazonaws.com`)
- When it turns out that Config does not carry `aws:SourceAccount` (remove the condition). When AWS documents the values of the keys the aggregator carries (add `aws:SourceArn`)
- When AWS changes the Actions of `AWSConfigRoleForOrganizations`
- When the aggregator's source status becomes failed
- When a user or CI that reads the aggregator's data appears (add the entry point and public outputs)
- When common tag input is wired
- When the regions the organization uses are narrowed
