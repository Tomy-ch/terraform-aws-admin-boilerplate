# ADR-0403: Enable Macie for new accounts through the delegated administrator's organization configuration in the regions in use, hold the security session by importing it, and add existing members once through an owner entry point

- Status: Accepted
- Date: 2026-12-11
- Scope: security-tooling
- Related: repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0601, repository-wide/ADR-0604, repository-wide/ADR-0702, organization-baseline/ADR-0101, deployment-identity/ADR-0201, audit-evidence/ADR-0102, security-tooling/ADR-0001, security-tooling/ADR-0201

## Context

The management account's identity root sets the Amazon Macie delegated administrator to the security account in each region in use (the set in repository-wide/ADR-0209 decision 8) (security-tooling/ADR-0001). The Macie User Guide says the designation "also enables Macie in the current AWS Region for the designated administrator account." and "You must designate the same Macie administrator account in each of those Regions." The security account's Macie session exists through the designation, before this use case creates anything.

The organization configuration (DescribeOrganizationConfiguration, UpdateOrganizationConfiguration) holds only `autoEnable`, defined as "Specifies whether Amazon Macie is enabled automatically for accounts that are added to the organization." (Amazon Macie API Reference). It has no effect on existing accounts. The Macie User Guide says "To enable and manage Macie for existing accounts, you must manually add the accounts as Macie member accounts." and allows this operation only to the delegated administrator. Organization accounts become members without an invitation ("The member account doesn't receive an invitation or other notification that you established this relationship between your accounts."). CreateMember requires `account.accountId` and `account.email`.

The Macie resources in AWS Provider 6.73.0 include `aws_macie2_account` (create EnableMacie, read GetMacieSession, update UpdateMacieSession, delete DisableMacie), `aws_macie2_organization_configuration` (create and update UpdateOrganizationConfiguration, delete does nothing) and `aws_macie2_member`. No resource holds automated sensitive data discovery. `aws_macie2_member` has `email` as a required, replacing argument, and its read copies GetMember's `email` into state. The Amazon Macie API Reference defines GetMember's `email` as "This value is null if the account is associated with the administrator account through AWS Organizations." The declared value and the read-back value do not match, and the plan keeps proposing a replacement (DeleteMember and CreateMember) (hashicorp/terraform-provider-aws#26218, open).

The SCP `deny-detection-stop` denies operations that stop Macie and operations that change its settings (including disassociating and deleting members and updating the session), except for the security CI apply (security-tooling/ADR-0201). It does not deny CreateMember.

The default of `autoEnableOrganizationMembers` in automated sensitive data discovery (UpdateAutomatedDiscoveryConfiguration) is `ALL`, defined as "enable it for all existing accounts and new member accounts" (Amazon Macie API Reference). AWS says automated discovery is on by default for new Macie administrator accounts ("For new Macie admin accounts, automated sensitive data discovery is turned on by default.", AWS Security Blog). After security was set as the delegated administrator, in both regions in use, the status was ENABLED and `autoEnableOrganizationMembers` was `ALL` (`make setup-security-tooling-macie-check`). The Macie User Guide says per-member states cannot be changed while it is `ALL` ("Cannot modify account states while auto-enable is set to ALL.").

## Decision

1. This use case holds one Macie delegated administrator organization configuration per region in use. `organization-baseline` owns the designation of the delegated administrator.
2. Set the organization configuration to `auto_enable = true`, and do not make it an input. Accounts newly added to the organization become Macie members through this.
3. Hold the security account's own Macie session, which the delegated administrator designation enabled, as `aws_macie2_account` per region in use, and the calling root takes it in with `import` (ID `<security-account-id>@<region>`). Do not write its arguments (`status`, `finding_publishing_frequency`). Do not give the CI role EnableMacie, DisableMacie or UpdateMacieSession. Put the type in `stateful_protection.protected_types`, so deletion and replacement fail at plan (repository-wide/ADR-0604 decision 11).
4. The owner adds existing member accounts as Macie members once per region in use, through the write entry point `make setup-security-tooling-macie-members` (repository-wide/ADR-0702 decision 27). This is an operation repository-wide/ADR-0601 allows as an exception to the declaration and change path. Terraform does not hold members, and the CI role is not given CreateMember.
   - The targets are every account other than security in the shared account ID list, combined with the regions in use read from the declaration, and they are not accepted as typed input.
   - Email addresses are read from the organization's account list with the management account's credentials, are not put in arguments or output, and are passed through a temporary file only the owner can read.
   - It confirms the delegated administrator and the security session by reading, and adds only pairs that are not members. If an expected target is in some other state, or an account outside the declaration is in a continuing relationship, it stops without writing.
   - After adding, it reads every pair again. It does not send invitations (CreateInvitations).
   - No entry point is placed for suspending, disassociating or deleting members.
5. Do not make the management account a Macie member (the second item in "Departures from official recommendations").
6. Do not place automated sensitive data discovery, classification jobs, custom data identifiers, findings filters, allow lists, the export destination for classification results, or the findings publication settings in this use case. For automated sensitive data discovery, accept the state that exists after the delegated administrator designation (status ENABLED, auto-enablement for new members and all members `ALL`) as the official default. This use case changes neither the state, nor the classification scope (excluded Buckets), nor the sensitivity inspection template. The state is not in the declaration; the entry point of decision 8 judges it.
7. In a partition that `used_by_partition` of `modules/default-regions` does not hold, the Regions to place in are undetermined, so stop the plan.
8. The owner checks the real environment's state with the security credentials through the read-only entry point `make setup-security-tooling-macie-check` (repository-wide/ADR-0702 decision 26). For each region in use, it judges that the session is ENABLED, the organization configuration's autoEnable is true, and every target of decision 4 is Enabled as a member. It also judges that the status of automated sensitive data discovery is ENABLED and `autoEnableOrganizationMembers` is `ALL`. An item it cannot read does not pass. Member state and the state of automated sensitive data discovery appear neither in state nor in drift detection, so this entry point is the only watch.

## Departures from official recommendations

The record under repository-wide/ADR-0207 (default-value-policy) decision 11.

- Official recommendation departed from: AWS SRA's "If S3 objects are encrypted with an AWS KMS key that you manage, you MUST add the Macie service-linked role as a key user to that KMS key"
- Extent of the departure: the state key (plan and apply output are also encrypted with this key; every account), the ec2-report key (management account), and, among the objects in the evidence vault, the Config receiver and the GuardDuty receiver, those encrypted with an evidence key that does not allow Macie to decrypt
- Reason for departing: State and output can contain secrets. The key limits decryption per CI role by naming objects (the state-backend README, `PLAN-SBW-06`). The vault is long-term evidence, and its readers are limited (audit-evidence/ADR-0102). SCPs do not apply to service-linked roles. The Config receiver uses the same evidence key as the vault, and that key does not allow Macie to decrypt. The receiver sets current-version expiration and noncurrent-version deletion to 1 day each, and versions whose replication is incomplete are excluded from expiration. It cannot be guaranteed that automated discovery inspects a given object before it expires, and it has not been confirmed that Macie's decryption can be limited, through S3, to the receiver's objects alone. Therefore the use of finding sensitive information mixed into resource configurations from the Config receiver's bodies is not held
- Consequences
  - security: For those objects, Macie sees only metadata ("If Macie isn't allowed to use the applicable KMS key, Macie can only store and report metadata for the object.")
  - availability: Unchanged
  - cost: No charges arise for inspecting those objects' bodies. The object monitoring charge of automated sensitive data discovery is charged on the number of objects
- Alternative: adding the Macie service-linked role to every customer managed key. Not taken, because it breaks the readers' contract for state and evidence
- Conditions for revisiting: when a classification requirement arises for data outside the scope, and it is confirmed that the scope can be limited including the paths for viewing and storing findings. When the target, deadline and required coverage for classifying the Config receiver's bodies are set, and it is confirmed that decryption can be limited to the receiver's objects alone, that the classification requirement can be met before expiration, and the scope of viewing and storing findings and discovery results

- Official recommendations departed from: AWS SRA's "Macie is enabled in all accounts through AWS Organizations", and Security Hub Macie.1 for the management account
- Reason for departing: The management account's Buckets are four, three for state and output and one for ec2-report, and under the first departure their bodies are not inspected. Including it would require permissions and operations to enable Macie in the management account first ("you can't add the AWS Organizations management account as a member account unless Macie is already enabled for the account."). And SCPs do not apply to it
- Consequences
  - security: Macie does not see the public access, encryption or sharing state of the management account's Buckets
  - availability: Unchanged
  - cost: No Macie charges arise in the management account
- Conditions for revisiting: when S3 data subject to classification is placed in the management account. When a control is decided that requires Macie's Bucket monitoring even without reading bodies

## Alternatives considered

### Option A: Hold existing members with `aws_macie2_member` and `lifecycle.ignore_changes = [email]`

It looks like a form that sits in the declaration and drift detection, but the Provider's read only copies `invite` and `status` from the member's state, and the plan shows no diff even when a member drops out. The watch ends up depending on the check entry point anyway.

On top of that, it costs the following.

- Adding to `ignore_changes` a pair that is not owned by the triggering side, for a reason that is a Provider defect (a change in the meaning of the list in repository-wide/ADR-0601)
- Adding Organizations DescribeAccount and ListParents to the security CI role, so the plan can read the email addresses for creation
- Giving CI CreateMember

Not taken.

### Option C: Wait for the upstream Provider fix

hashicorp/terraform-provider-aws#26218 remains open with no prospect of a fix, and meanwhile existing accounts do not become Macie members. Not taken.

### Option D: Do not hold the security session in Terraform, and only read it at the entry point

It is not in state, and a stopped session does not appear in the plan. Not taken.

### Option E: Create the security session in Terraform

The designation has already enabled it, so creation collides with the existing session. The CI role does not hold EnableMacie (deployment-identity/ADR-0201). Not taken.

### Option F: Disable automated sensitive data discovery, or narrow its scope, through a human write entry point

Disabling it (`DISABLED` via UpdateAutomatedDiscoveryConfiguration) makes Security Hub Macie.2 FAILED and departs from the official default. The savings are the object monitoring charge and the charge for inspecting the bodies of objects that meet the classification conditions and that Macie can read. Objects encrypted with the keys in the first departure are not body-inspected in the first place.

Narrowing the scope (excluding Buckets with UpdateClassificationScope, selecting data identifiers with UpdateSensitivityInspectionTemplate) keeps the status `ENABLED` and `ALL`, and the judgment of decision 8 still passes. Excluding per account (BatchUpdateAutomatedDiscoveryAccounts) first requires changing `ALL` to `NEW` or `NONE`, which departs from the official default. No requirement to narrow the scope has arisen.

Neither write has a resource in the Provider, and neither sits in the declaration or drift detection. After `deny-detection-stop` is extended to Security, they are denied, including for break-glass (security-tooling/ADR-0201 decision 5). Not taken.

## Guarantee scope

- Guaranteed
  - For each region in use, there is exactly one organization configuration with `auto_enable = true` and exactly one session (Unit Test)
  - The plan stops in a partition that has no set of regions in use (Unit Test)
  - Deletion and replacement of the session fail in the CI plan and apply (`PLAN-STATE-01`)
  - The type cannot be placed outside this use case (`LY401`)
  - For the entry point that adds members (the Go tests in `scripts/aws/setup`)
    - Its only write is CreateMember
    - It does not write if a premise is broken or a member is in an unexpected state
    - It does not add Enabled pairs
    - It does not put email addresses in arguments or output
    - It does not write if the typed input differs from the project name
  - The check entry point passes only when every pair is Enabled and automated sensitive data discovery is ENABLED and `ALL` (the Go tests in `scripts/aws/setup`)
- Not guaranteed
  - That the designation has enabled Macie in security (if not, the import fails at plan)
  - That `auto_enable` actually enables Macie in new accounts
  - That members remain members after being added (known only when the check entry point is run)
  - Whether CreateMember validates the email value of an organization account
  - In what state `list-members --only-associated false` returns organization accounts that are not members
  - That automated sensitive data discovery remains ENABLED and `ALL` (known only when the check entry point is run)
  - That automated sensitive data discovery actually samples and inspects objects in Buckets outside the keys
  - That no arguments are written on the session (there is no check; writing them makes the apply fail for lack of permission)
  - Macie charges

## Verification

- Decisions 1, 2, 3 and 7: `usecases/security-tooling/internal/macie/tests/` and `usecases/security-tooling/tests/macie.tftest.hcl` (Unit Test, including the Contract of the output `macie_regions`), and `env/security/tests/` (the IDs imported)
- Decision 3: `stateful_protection.protected_types` in `conftest/plan/decl.json` (`PLAN-STATE-01`)
- Decisions 4 and 8: the Go tests in `scripts/aws/setup`
- Real environment: after the M-1 promotion and the M-3b apply, the owner runs `make setup-security-tooling-macie-members` once and checks with `make setup-security-tooling-macie-check`
- Failures mock cannot detect: a Region with no designation, the effect of `auto_enable`, CreateMember's actual response, member state, and the state of automated discovery. Only the entry points see them

## Conditions for revisiting

- When the AWS Provider stops reading back `email` for organization members, or it can be ignored (move decision 4 into the Terraform declaration)
- The two conditions for revisiting in the departures
- When a pinnable version of the AWS Provider (or awscc) can read, update and import the delegated administrator's automated sensitive data discovery (move the state of decisions 6 and 8 into the declaration)
- When a workload adds Buckets outside the keys and the inspection charges of automated sensitive data discovery exceed expectations (decide whether to narrow the scope from the three-way classification of requirements)
- When the set of regions in use changes (repository-wide/ADR-0209)
