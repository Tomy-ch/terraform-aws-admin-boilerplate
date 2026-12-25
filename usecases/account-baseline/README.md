# account-baseline

A use case that places, from the workload root of every account, the safe-side settings that can exist only once per account or per region. It does not own organization-side detection ([account-baseline/ADR-0001](docs/adr/0001-workload-root-in-every-account.md)). It is **experimental**, and the conditions for promotion and deletion are held by the same ADR.

## Problem solved

Security Hub's AWS Foundational Security Best Practices (FSBP) and CIS AWS Foundations Benchmark have controls evaluated per account or per account x region rather than per resource. The corresponding settings can exist only once per account or region, and two declarations overwrite each other. As the sole owner of those settings, this use case places them with the same values in the six accounts ([ADR-0604](../../docs/adr/0604-state-split-by-apply-role.md) decision 1).

## Execution form and network boundary

- No processing runs on AWS. It owns only account and region settings
- There is no outbound egress. AWS Config, as an AWS service, delivers to the Config receiving Bucket of `audit-evidence` in the log-archive account
- Per-region settings are placed in all regions enabled by default for each partition (17 in aws). There is one provider, and the settings are placed through the resource `region` argument ([account-baseline/ADR-0101](docs/adr/0101-default-regions-per-partition.md)). Config recording is placed only in the used regions (the provider's region and us-east-1) ([account-baseline/ADR-0102](docs/adr/0102-config-recorder-in-every-account.md))

## Public contract

| Input | Type | Meaning |
| --- | --- | --- |
| `project` | `string` (starts with a lowercase letter, only lowercase letters and digits, up to 234 characters) | The project token placed at the head of names. It does not contain a cloud-kind name (`cloud_words` of `modules/project-token`) even as a part ([ADR-0210](../../docs/adr/0210-project-token-names-role-not-cloud.md)) |
| `env` | `admin` / `security` / `log-archive` / `dev` / `stg` / `prd` | The env token of the target account. With `admin`, the IAM password policy and the ECR registry scanning configuration are not placed |
| `config_delivery` | `object({ bucket_name = string, kms_key_arn = string })` | The Config delivery target. `config_bucket_name` (the Config receiving Bucket) and `kms_key_arn` of `audit-evidence` in log-archive. The key accepts only the ARN of a single-Region key, and does not accept an alias or a multi-Region key (`mrk-`). It does not accept `null` |
| `config_history_retention_days` | `number` (an integer from 30 to 2557) | The number of days to keep the Config configuration history. It does not accept `null` |
| `security_contact` | `object({ name, title, email_address, phone_number })` (all `string`, `sensitive`) | The alternate security contact. Length and form follow the constraints of the PutAlternateContact API. `name` is 1 to 64 characters, `title` is 1 to 50 characters, `email_address` is an email address of up to 254 characters, and `phone_number` is in international form starting with `+` and a digit, up to 25 characters |

No input has a default value. If `config_delivery` or `config_history_retention_days` is `null`, it fails at plan. Regions, the scope and frequency of Config recording, and the value of each setting are not inputs.

Names: the Access Analyzer analyzer is `<project>-<env>-external`, and the Config recorder and delivery channel are `<project>-<env>`.

There are no outputs.

- Log location: none. Config deliveries are received by the Config receiving Bucket of `audit-evidence` and replicated to the vault (audit-evidence/ADR-0106). The record of setting changes is held by the organization trail
- Notification Topic ARN for infrastructure alarms: not received. It owns no resource that emits a metric worth notifying ([ADR-0102](../../docs/adr/0102-use-case-centric-scope.md) decision 25)

## What it owns

| Setting | Unit | Value | Corresponding control | Env where not placed |
| --- | --- | --- | --- | --- |
| S3 Public Access Block | Account | All four items `true` | S3.1 | - |
| Alternate security contact | Account | `security_contact` | Account.1 | - |
| IAM password policy | Account | Length 14 or more, uppercase, lowercase, digits and symbols, reuse prevention 24, 90 days. The same values as the break-glass of `organization-baseline` | IAM.7, 15, 16 | `admin` |
| EBS default encryption | Region | Enabled | EC2.7 | - |
| IAM Access Analyzer | Region | An external access analyzer of type `ACCOUNT` | IAM.28 | - |
| AWS Config recording | Account (SLR) and region (recorder, delivery channel, status, retention) | Placed only in the used regions (the provider's region and us-east-1; [ADR-0209](../../docs/adr/0209-default-regions-for-regional-controls.md) decision 8), recording all resources with `CONTINUOUS`. Global resources only in the provider's region ([account-baseline/ADR-0102](docs/adr/0102-config-recorder-in-every-account.md)) | Config.1 | - |
| VPC Block Public Access | Region | `block-bidirectional` | EC2.172 | - |
| Public sharing of SSM documents | Region | `Disable` | SSM.7 | - |
| SSM Automation log destination | Region | `CloudWatch` | SSM.6 | - |
| EMR block public access | Region | Enabled. The only port allowed to be public is 22 | EMR.2 | - |
| ECR registry scanning configuration | Region | Placed only in the used regions. `ENHANCED`, one rule (`CONTINUOUS_SCAN`, filter `*`) ([account-baseline/ADR-0104](docs/adr/0104-registry-scanning-in-member-used-regions.md)) | ECR.1, Inspector.2 | `admin` |

In the organization used to develop this repository, the ECR registry scanning configuration is declared as `BASIC` while Inspector is stopped (the rule is the same). The switch is `inspector_on` in `internal/registry-scanning/main.tf`, set to the same value as `inspector_on` of organization-baseline ("Operation of this repository" in [account-baseline/ADR-0104](docs/adr/0104-registry-scanning-in-member-used-regions.md)). <!-- sample:line -->

The only service-linked role it owns is the one for Config ([account-baseline/ADR-0103](docs/adr/0103-service-linked-roles-by-arn-reference.md)).

## supported / unsupported

supported:

- A configuration where each of the six accounts' workload roots calls it once
- Accounts in the aws partition where only the 17 regions enabled by default are enabled
- A configuration where `admin` does not place the password policy and the ECR registry scanning configuration
- The order of applying the member workload roots after Inspector ECR scanning has been enabled ([account-baseline/ADR-0104](docs/adr/0104-registry-scanning-in-member-used-regions.md) decision 4)

unsupported:

| Request | Reason |
| --- | --- |
| Organization-side detection (the organization trail, GuardDuty, Config aggregation, the organization analyzer, Inspector, Security Hub, detection notifications) | The responsibility of `security-tooling` (#473), owned under the delegated administrator. The Organizations policy that distributes enabling and disabling of detection to accounts and regions is owned by `organization-baseline`, and its contents are decided by `security-tooling` ([account-baseline/ADR-0001](docs/adr/0001-workload-root-in-every-account.md)). Security Hub CSPM standards and organization configuration are owned by no use case ([security-tooling/ADR-0404](../security-tooling/docs/adr/0404-security-hub-cspm-not-managed.md)) |
| Subscription to Security Hub CSPM standards (only in the organization used to develop this repository) | `security-tooling` owns it in the security account, only during the monthly inspection ("Operation of this repository (deviation from official recommendations)" in [security-tooling/ADR-0404](../security-tooling/docs/adr/0404-security-hub-cspm-not-managed.md)) <!-- sample:line --> |
| Macie (Security Hub Macie.1, 2) | It is data detection, not an account-level safe-side setting. Whether to own it is decided in `security-tooling` (#473) |
| AWS Support role (Security Hub IAM.18) | The path for human access is owned by `organization-baseline`. The assignment of the `support` permission set satisfies it in the assigned accounts ([organization-baseline/ADR-0204](../organization-baseline/docs/adr/0204-identity-center-permission-sets.md)) |
| Access Analyzer unused access analyzer | It is not among Security Hub controls, it is paid, and no user requests it ([ADR-0102](../../docs/adr/0102-use-case-centric-scope.md) decision 6) |
| Config rules and conformance packs | Per-account rules and packs are not placed. `security-tooling` does not own a form that distributes them to the organization either ([security-tooling/ADR-0301](../security-tooling/docs/adr/0301-no-organization-config-rules.md)) |
| Making the EBS default encryption key a customer managed key | Official recommendations have no unique value. General modules do not accept region ([ADR-0208](../../docs/adr/0208-us-east-1-resources-by-region-argument.md) decision 2) |
| Using a multi-Region key (`mrk-`) as the Config delivery key | The `audit-evidence` key is a single-Region key. The check on `config_delivery.kms_key_arn` accepts only ARNs whose key ID is in UUID form |
| Partitions other than aws | It has no set for them. It fails at plan ([account-baseline/ADR-0101](docs/adr/0101-default-regions-per-partition.md)) |
| Accounts with opt-in regions enabled | Same as above |
| Exceptions (exclusions) to VPC Block Public Access | An exception is the decision of the owner of the subnet that passes through an Internet Gateway; this use case owns only the form that blocks both directions |
| Choosing the scope and frequency of Config recording | They are uniquely determined by official recommendations, so they are fixed ([account-baseline/ADR-0102](docs/adr/0102-config-recorder-in-every-account.md)) |
| Choosing whether Config or the password policy exists independently of `env` | No feature flags are placed ([ADR-0204](../../docs/adr/0204-no-generic-escape-hatch.md)) |
| A configuration that places multiple envs in one account | [ADR-0604](../../docs/adr/0604-state-split-by-apply-role.md) decision 1 |

## Owners

| resource | Owner |
| --- | --- |
| S3 Public Access Block, alternate contact, password policy | [`internal/account-controls`](internal/account-controls/) |
| EBS default encryption, analyzer, VPC Block Public Access, the two SSM service settings, EMR block public access, the plan check that no default VPC exists | [`internal/regional-controls`](internal/regional-controls/) |
| Config SLR, recorder, delivery channel, status, retention | [`internal/config-recorder`](internal/config-recorder/) |
| ECR registry scanning configuration | [`internal/registry-scanning`](internal/registry-scanning/) |
| Enabling Inspector | Decided by `security-tooling` and distributed by the Organizations policy of `organization-baseline` |
| Password policy of the management account | The break-glass of `organization-baseline` |
| The Config delivery Bucket and key, and their Bucket Policy and Key Policy | `audit-evidence` |
| AWS Chatbot service-linked role | `deployment-identity` (#472) |
| The SCP that denies stopping and changing the settings (`deny-baseline-stop`), and the SCP that denies enabling opt-in regions (`DenyEnableRegion` of `deny-enable-region`; denial of requests outside the used regions in the same SCP is owned by organization-baseline/ADR-0101 decision 12) | The canonical source of the contents is this use case's [account-baseline/ADR-0201](docs/adr/0201-baseline-settings-changed-only-by-ci-apply.md). The attachment target is owned by `organization-baseline` |

It does not call general modules.

## Dependent use cases and decision Issues

- `audit-evidence`: `config_bucket_name` and `kms_key_arn` are received in `config_delivery`. Each account's ID is needed in `writers.config_source_accounts` of `audit-evidence`
- `deployment-identity`: each account's apply role has the permissions to create this use case's resources. Management is placed in `<project>-<env>-ci-apply-workload-2`, and reading in `<project>-<env>-ci-apply-workload-read` (also attached to the plan role). Reading the values the env root passes to this use case (the alternate contact parameter and the Config delivery key) is placed in `<project>-<env>-ci-apply-workload-read-2` (also attached to the plan role). For per-region Actions, a Deny on `aws:RequestedRegion` denies Config Actions outside the used regions (`used_by_partition` of `modules/default-regions`), and other Actions outside the set of repository-wide/ADR-0209 (`by_partition` of the same). Per-account settings (S3 Public Access Block, alternate contact, password policy) and the service-linked role are not limited by region. Updating the password policy is denied only in the management account by the governance Deny (deployment-identity/ADR-0201 decision 5) ([deployment-identity/ADR-0201](../deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 5, 13 and 17)
- Calling env roots: each account's workload root (`env/<env>/`). Already wired are `env/admin/` of the management account and `env/security/`, `env/log-archive/`, `env/dev/`, `env/stg/` and `env/prd/` of security, log-archive, dev, stg and prd. Roots other than log-archive build the Config delivery target from the log-archive account ID and the fixed name of audit-evidence, and look up the key ARN from the alias ARN with `kms:DescribeKey`. The log-archive root passes the outputs `config_bucket_name` and `kms_key_arn` of `audit-evidence` in the same root. The outputs are determined after the Bucket Policy and Key Policy, so the update that widens the delivery sources runs before the delivery channel is created. The alternate contact is read from the parameter `/<project>/account-baseline/security-contact` that a human places ([`docs/setup/account-baseline.md`](../../docs/setup/account-baseline.md))
- Region set: `modules/default-regions` ([ADR-0209](../../docs/adr/0209-default-regions-for-regional-controls.md))
- Egress declaration for all regions: class `aws-baseline` in `.github/egress.toml` (each region of `default-regions` in `region_set`; the ECR API uses the used regions). It is attached to the jobs of roots that call account-baseline. Because it is per class, the ECR destinations are also opened to the management account's job
- Decision issues: #98 (completion criteria of the resident layer), #472 (owner of the Chatbot SLR)

## Verification

Resident settings are not destroyed; they are confirmed by Policy Tests and zero drift. It has no real-environment tests (Integration / E2E) ([ADR-0401](../../docs/adr/0401-testing-policy.md)). It does not confirm that operations that must be denied are actually denied ("What it does not guarantee").

| Layer | What it confirms | Tool |
| --- | --- | --- |
| Unit | The values and presence of the four PAB items, the alternate contact and the password policy in `internal/account-controls`; in `internal/regional-controls`, the values and count of the six settings in each region, that plan fails for an enabled region outside the set, that the default VPC is read in each region of the set and plan fails by postcondition if one exists in even one region ([ADR-0105](docs/adr/0105-no-default-vpc.md) decision 3), and rejection of an empty set; in `internal/config-recorder`, the SLR, the recording scope, global recording only in home, the delivery target, status, retention days, that plan fails by the recorder's precondition when the provider's region is outside the set, and rejection of an empty set; in `internal/registry-scanning`, one per used region and its values (`ENHANCED`, `CONTINUOUS_SCAN`, filter `*`), and rejection of an empty set | `make tf-test` (`internal/*/tests/`) |
| Contract | Composition per env (the counts of Config, the password policy and the ECR registry scanning configuration; `admin` has zero registry scanning configurations, others have the number of used regions, and the set follows even when home is outside Tokyo), that the aws set reaches, where `config_delivery` reaches, that plan fails for partitions other than aws, and input checks (the form of `project` and the 234-character boundary, the length and form boundaries of the alternate contact) | `tests/contract.tftest.hcl`, `tests/validation.tftest.hcl` |
| Policy | `PLAN-ACB-00`-`06` (the shape of the declaration and its key set, the existence of changes to the inspected types, that single types are in the layer declaration's `singletons` with owner `account-baseline`, that per-region types, the Config types of any instance holding at least one Config type, and each of the two SSM settings exist in exactly the declared regions, the settings' values, the recorder's `role_arn` and status, global recording in one region, the four PAB items, and that the password policy values match the break-glass of `organization-baseline`). The shape checks of 01-04 apply only to the account-baseline reference plan. `PLAN-RSC-*` (`plan.registry_scanning`) checks, on the reference plan and on the real plans of the six member workload roots, that the ECR registry scanning configuration is zero in `admin` and exactly one in each used region elsewhere, with values of one rule of `ENHANCED`, `CONTINUOUS_SCAN` and filter `*`. `PLAN-ORG-09` checks that `ecr:PutRegistryScanningConfiguration` is in the Actions of `deny-baseline-stop` | `make tf-policy` (mock plan of the reference root). The real-plan part of `PLAN-RSC-*` is the CI plan of the member workload roots (`ci-policy`) |
| Policy (deletion protection) | `PLAN-STATE-*` (deletion and replacement of the 15 types in `stateful_protection.protected_types`: PAB, alternate contact, password policy, account alias, EBS default encryption, analyzer, SSM service setting, EMR block public access, VPC Block Public Access, ECR registry scanning configuration, SLR, recorder, delivery channel, recorder status, retention). The reference plan holds only creations, so it has no effect here. `conftest/plan/stateful_protection_test.rego` fails if a type drops out of the declaration | The real CI plan (`plan.stateful_protection`). It takes effect only on the plans of roots that call account-baseline (`env/admin/`, `env/security/`, `env/log-archive/`, `env/dev/`, `env/stg/`, `env/prd/`) |
| Static | Layer rules (including that other use cases, envs and general modules do not declare types that exist once per account or region (`LY401`)), type classification | `make layer-check`, `make infra-code-gate` |
| drift | That setting values read back by the real API do not differ from the declaration | That the plan after apply of each env's workload root shows no diff (`terraform-drift.yaml`) |

In the organization used to develop this repository, while Inspector is stopped, the Unit Test of the registry scanning configuration and `PLAN-RSC-02` check `BASIC` instead of `ENHANCED` ("Operation of this repository" in [account-baseline/ADR-0104](docs/adr/0104-registry-scanning-in-member-used-regions.md)). <!-- sample:line -->

KICS e592a0c5 (IAM Access Analyzer) is suppressed in `internal/account-controls/main.tf`, `internal/config-recorder/main.tf` and `internal/registry-scanning/main.tf`, which do not declare an analyzer. KICS requires an analyzer declaration per file. The reason and withdrawal conditions are held at the top of each file.

Failure modes that cannot be detected without destroying or with mocks ([ADR-0401](../../docs/adr/0401-testing-policy.md)):

| Failure mode | Symptom when it occurs | What detects it instead |
| --- | --- | --- |
| A request for a public ACL or an EBS volume that does not specify encryption is actually not denied or not encrypted | The setting exists but has no effect | Human confirmation after apply (not performed) |
| The value changes between the owner reading the current registry scanning configuration and the first apply's PUT | The first apply aligns to the declared value without showing the previous value in the plan | None. Narrowed by re-reading just before promotion and just before a retry (`make setup-organization-baseline-inspector-member-status`) |
| The CI apply role's PUT that changes the registry scanning configuration value is denied under the organization's Inspector policy, or requires the caller's `inspector2:Enable` | Apply cannot fix the drift, and apply fails | Apply failure. The first apply reveals only that a PUT of the same value succeeds |
| The writer that enables Inspector is subject to the SCP, and `deny-baseline-stop` denies writes to the registry scanning configuration | It does not become ENHANCED in a new member or in an account where Inspector was re-enabled | The Inspector.2 line of `make setup-organization-baseline-inspector-check`, and `inspector-member-status` |
| The registry scanning configuration value after Inspector is disabled and re-enabled | A diff appears in the next plan. Apply returns it to the declared value | Periodic plan |
| Under the organization's Inspector policy, a member principal can narrow the filter | Repositories that do not match are not scanned | `deny-baseline-stop` denies principals other than the CI apply role. Actual confirmation of the denial is the verification method of account-baseline/ADR-0201 |
| In an account where the Config SLR already exists, creating the SLR fails | Apply fails | Human confirmation before wiring (`make setup-account-baseline-preflight-check`) |
| Creation against an existing alternate contact and password policy fails instead of overwriting | Apply fails | Apply failure |
| Delivery by the SLR principal to another account's Bucket and key is denied | Config deliveries do not arrive | None. The delivery-interruption alarm of `audit-evidence` does not fire while the organization trail is writing. The replication alarm sees only replication of versions that reached the receiving Bucket |
| Setting values read back by the real API differ from the declaration | The plan shows a diff every time | The plan after wiring |
| SSM `setting_id` is written in the `/ssm/...` form, but the real API reads it back in ARN form | The plan shows a diff every time | The plan after wiring |
| In an account and region where VPC Block Public Access is set for the first time, a read immediately after setting returns `default-state`, and the provider's wait makes creation fail ([hashicorp/terraform-provider-aws#49517](https://redirect.github.com/hashicorp/terraform-provider-aws/issues/49517), [#50832](https://redirect.github.com/hashicorp/terraform-provider-aws/issues/50832)) | The setting is applied as declared, but the resource is tainted and the region in state becomes the provider's default region. The delete side of the replace removes the setting in the default region ([#50838](https://redirect.github.com/hashicorp/terraform-provider-aws/issues/50838)) | `kind=bpa-default-state` in the apply diagnostics. `PLAN-STATE-*` stops the replace, and state is re-imported by the per-env state re-import workflow (ADR-0602 decision 13; the procedure is 3.3 of [`docs/setup/account-baseline.md`](../../docs/setup/account-baseline.md)). Once #49517 and #50832 are closed and the provider is raised to the fixed version, remove the re-import workflow and its entry point (`ci-reimport-<env>-workload`), and the re-import stage and diagnostic classification of `scripts/aws/tf-local` |
| Another path (Security Hub central configuration, Control Tower, and so on) has already created the recorder or delivery channel | Creation stops and apply fails | Human confirmation before wiring (`make setup-account-baseline-preflight-check`; recorders and delivery channels in the used regions) |
| The mock SLR ARN is handwritten, and it is not confirmed that it matches the form of the real provider's value | The `role_arn` check of `PLAN-ACB-02` passes while seeing a form different from the actual value | None. No layer checks it |
| The detection of opt-in regions is confirmed only with mock `aws_regions` values | If the set returned by the real provider's `aws_regions` differs from the mock, an enabled opt-in region is missed | None |
| An opt-in region is enabled in the account after apply | The postcondition of `aws_regions` stops even the destroy plan | Plan failure |
| EMR block public access, the two SSM settings, VPC Block Public Access and the analyzer actually have no effect | The setting exists but has no effect | Human confirmation after apply (not performed) |

## What it does not guarantee

- That changes weakening the settings `PLAN-ACB-*` checks are caught on the real CI plan. `PLAN-ACB-*` applies only to the reference mock plan (the ECR registry scanning configuration is also checked by `PLAN-RSC-*` on the members' real plans). `plan.account_baseline` is not among the Policies applied to the real CI plan (listed by [`conftest/plan/README.md`](../../conftest/plan/README.md))
- That deletion and replacement of settings are stopped in an apply that does not go through the real CI plan. `plan.stateful_protection` applies only to the real CI plan
- That `deny-baseline-stop` actually denies stopping and changing settings in member accounts. Policy Tests check the SCP document, but there is no check that confirms the denial in real AWS
- That stopping and changing settings in the management account is denied. SCPs do not apply to the management account ([account-baseline/ADR-0201](docs/adr/0201-baseline-settings-changed-only-by-ci-apply.md) decision 6)
- That enabling an opt-in region in the management account is denied. SCPs do not apply to the management account, and detection of enabled regions is only the plan's postcondition
- The encryption and retention period of the default Log Group created by SSM Automation (`/aws/ssm/automation/executeScript`). It owns only the setting that makes the destination CloudWatch
- That, in real AWS, the `aws:RequestedRegion` Deny of the apply role denies requests outside the set (what [ADR-0209](../../docs/adr/0209-default-regions-for-regional-controls.md) does not guarantee)
- That the CI apply role does not remove S3 Public Access Block, EMR block public access or VPC Block Public Access. Deleting them uses the same Action as creating them, so they cannot be separated by permissions (decision 13 of the same)
- That AWS actually accepts a 255-character analyzer name built with the upper limit of `project` (234 characters). The boundary of the input check is confirmed by `tests/validation.tftest.hcl`
- The verdicts of Security Hub controls themselves. This use case does not enable Security Hub
- That repositories are actually scanned continuously. It owns up to the value of the registry scanning configuration, and does not own enabling Inspector or running scans
- That the CI apply role does not return the ECR registry scanning configuration to BASIC. Deletion uses the same `ecr:PutRegistryScanningConfiguration` as creation, so they cannot be separated by permissions

## Official implementation reference ([ADR-0206](../../docs/adr/0206-official-implementations-as-reference.md) decision 7 and 8)

Reference date: 2026-11-24

- No Registry module with AWS / HashiCorp as publisher was found (results of querying `https://registry.terraform.io/v1/modules/search` with `q` = `account-baseline` / `config-recorder` / `access-analyzer` / `ebs-encryption` / `security-baseline` and `provider=aws` have no namespace `aws`, `aws-ia`, `aws-samples` or `hashicorp`)
- Primary sources consulted: AWS SRA (the sections on the management account, the Security Tooling account, the Log Archive account and applications), the lists of controls covered by Security Hub FSBP and CIS AWS Foundations Benchmark (v3.0.0, v5.0.0), the Security Hub control pages for account, config, ec2, emr, iam, macie, s3 and ssm, the AWS region management documentation (regions enabled by default), document sharing and Automation logging in the Systems Manager User Guide, and the AWS Provider 6.70.0 schema (`terraform providers schema -json`)

Adopted findings:

- Enable the four account-level S3 Public Access Block items and EBS default encryption in all accounts and all regions (SRA, S3.1, EC2.7)
- Record Config in the used regions of all accounts, use the SLR, and record global resources in only one region (SRA, Config.1; the part departing from CIS 3.3 is in "Deviations from official recommendations")
- Place an external access analyzer per account. An organization analyzer does not count for IAM.28 (IAM.28)
- Alternate contact (Account.1), password policy (IAM.7, 15, 16), VPC Block Public Access (EC2.172), disabling public sharing of documents (SSM.7), Automation log output to CloudWatch Logs (SSM.6), EMR block public access (EMR.2)
- Default regions cannot be disabled, and only opt-in regions widen the set (region management documentation)
- Place the ECR registry scanning configuration, within the range where Inspector is enabled (outside the management account, in the used regions), with ENHANCED, continuous scanning and all repositories (Amazon Inspector User Guide "Scanning Amazon ECR container images", Amazon ECR User Guide "Enhanced scanning", Security Hub ECR.1 and Inspector.2; reference date 2026-12-10; [account-baseline/ADR-0104](docs/adr/0104-registry-scanning-in-member-used-regions.md))

Findings not adopted and reasons:

- Config delivery through a custom IAM role and `aws:PrincipalOrgID` (Config documentation): it fails the SLR check of Config.1 ([account-baseline/ADR-0102](docs/adr/0102-config-recorder-in-every-account.md))
- Owning the organization trail, GuardDuty, Inspector, Security Hub, Config aggregation and the organization analyzer under the delegated administrator (SRA): the responsibility of `security-tooling`
- Macie.1 and 2, IAM.18, the unused access analyzer, Config rules and conformance packs, the EBS default key: unsupported above

## Deviations from official recommendations ([ADR-0207](../../docs/adr/0207-default-value-policy.md) decision 11)

| Departed target | Record |
| --- | --- |
| Enabling Config per CIS AWS Foundations Benchmark 3.3 (the 15 regions outside the used regions) | [account-baseline/ADR-0102](docs/adr/0102-config-recorder-in-every-account.md), [ADR-0209](../../docs/adr/0209-default-regions-for-regional-controls.md) |

## Versions

- Each `versions.tf` of the main module, internal and reference declares the lower bound of the AWS Provider derived from the arguments and behavior each uses (ADR-0205 decision 7). The version used for tests and the reference lock are held by the canonical source in `providers/`
- Terraform is `>= 1.9.0, < 2.0.0`. The lower bound is the requirement that a variable's validation reads another object (the output of `modules/project-token` read by the validation of `project`) (since 1.9.0)
