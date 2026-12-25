# ADR-0105: Let nothing outside the log-archive CI apply role change the vault's Bucket, keys, log delivery or alarms

- Status: Accepted
- Date: 2026-12-02
- Scope: audit-evidence
- Related: audit-evidence/ADR-0102, audit-evidence/ADR-0201, audit-evidence/ADR-0301, organization-baseline/ADR-0101, account-baseline/ADR-0201, deployment-identity/ADR-0201, audit-evidence/ADR-0106

## Context

The archive Bucket Policy rejects deleting and overwriting objects and changing their retention. It does not reject rewriting or deleting the Bucket Policy itself, changing the lifecycle, the Object Lock default retention or the encryption configuration, disabling a key or rewriting its Key Policy, deleting the server access log delivery, or deleting the delivery stall alarm (audit-evidence/ADR-0102 decision 6). A principal in the log-archive account with management permissions for S3, KMS, CloudWatch Logs and CloudWatch can change these, and either put evidence not yet written outside the protection or stop the writers' delivery. Versions already written are protected by COMPLIANCE retention (audit-evidence/ADR-0101).

`organization-baseline` owns where an SCP is attached, and the owner of the protected configuration decides what it denies (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 5). account-baseline/ADR-0201 (baseline-settings-changed-only-by-ci-apply) holds the content of `deny-baseline-stop` with the same split.

An SCP does not affect the management account, service-linked roles or AWS service principals. The writers (the organization trail, Config, CloudWatch Logs delivery) write as AWS service principals, so this SCP does not apply to them. The only SCP exceptions for the break-glass role are `deny-state-write` and the denial of requests outside the used regions in member accounts still being bootstrapped (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 9). No SCP denies the recovery Actions of a root session via `sts:AssumeRoot` (decision 8 of the same).

The names of this use case's components all start with `<project>-<env>-audit` (the Bucket, the aliases of the two keys, the access log Log Group, the delivery source and delivery destination, the alarm). A key's ARN is not determined until it is created.

## Decision

1. Deny the Actions that change this use case's components with the `organization-baseline` SCP `protect-log-vault`. The denied Actions and Resources are as follows. `<p>` in the Resource is `<project>-log-archive-audit`, which fixes the env token to `log-archive`.

   | Target | Action | Resource |
   | --- | --- | --- |
   | Bucket | `s3:AllowVendedLogDeliveryForResource`, `s3:DeleteBucket`, `s3:DeleteBucketPolicy`, `s3:DeleteBucketWebsite`, `s3:PutAccelerateConfiguration`, `s3:PutAnalyticsConfiguration`, `s3:PutBucketAcl`, `s3:PutBucketCORS`, `s3:PutBucketLogging`, `s3:PutBucketNotification`, `s3:PutBucketObjectLockConfiguration`, `s3:PutBucketOwnershipControls`, `s3:PutBucketPolicy`, `s3:PutBucketPublicAccessBlock`, `s3:PutBucketVersioning`, `s3:PutBucketWebsite`, `s3:PutEncryptionConfiguration`, `s3:PutIntelligentTieringConfiguration`, `s3:PutLifecycleConfiguration`, `s3:PutMetricsConfiguration`, `s3:PutReplicationConfiguration` | `arn:aws:s3:::<p>-*` |
   | Key | `kms:CreateGrant`, `kms:DisableKey`, `kms:DisableKeyRotation`, `kms:PutKeyPolicy`, `kms:ScheduleKeyDeletion` | `arn:aws:kms:*:*:key/*` (condition `ForAnyValue:StringLike` on `kms:ResourceAliases` with `alias/<p>*`) |
   | Alias | `kms:CreateAlias`, `kms:DeleteAlias`, `kms:UpdateAlias` | `arn:aws:kms:*:*:alias/<p>*` |
   | Log delivery and Log Group | `logs:AssociateKmsKey`, `logs:CreateDelivery`, `logs:DeleteDataProtectionPolicy`, `logs:DeleteDelivery`, `logs:DeleteDeliveryDestination`, `logs:DeleteDeliveryDestinationPolicy`, `logs:DeleteDeliverySource`, `logs:DeleteLogGroup`, `logs:DeleteLogStream`, `logs:DeleteRetentionPolicy`, `logs:DisassociateKmsKey`, `logs:PutDeliveryDestination`, `logs:PutDeliveryDestinationPolicy`, `logs:PutDataProtectionPolicy`, `logs:PutDeliverySource`, `logs:PutLogGroupDeletionProtection`, `logs:PutRetentionPolicy`, `logs:PutSubscriptionFilter`, `logs:PutTransformer`, `logs:UpdateDeliveryConfiguration` | `delivery-destination:<p>*`, `delivery-source:<p>*`, `delivery:*`, `log-group:<p>*` (each after `arn:aws:logs:*:*:`) |
   | CloudWatch Logs resource policy | `logs:DeleteResourcePolicy`, `logs:PutResourcePolicy` | `*` (condition `StringEquals` on `aws:PrincipalAccount` with the log-archive account ID) |
   | Alarm | `cloudwatch:DeleteAlarms`, `cloudwatch:DisableAlarmActions`, `cloudwatch:PutAlarmMuteRule`, `cloudwatch:PutLogAlarm`, `cloudwatch:PutMetricAlarm`, `cloudwatch:SetAlarmState` | `arn:aws:cloudwatch:*:*:alarm:<p>*` |
   | Bucket inventory | `s3:PutInventoryConfiguration` | `arn:aws:s3:::<p>-*` |
   | Replication role and Batch Replication role | `iam:AttachRolePolicy`, `iam:DeleteRole`, `iam:DeleteRolePermissionsBoundary`, `iam:DeleteRolePolicy`, `iam:DetachRolePolicy`, `iam:PutRolePermissionsBoundary`, `iam:PutRolePolicy`, `iam:UpdateAssumeRolePolicy`, `iam:UpdateRole`, `iam:UpdateRoleDescription` | `arn:aws:iam::*:role/<p>-*` |
   | Passing the replication role | `iam:PassRole` | `arn:aws:iam::*:role/<p>-cfg-replication`, `arn:aws:iam::*:role/<p>-gd-replication` |

   The S3 APIs that delete a configuration, except `DeleteBucketWebsite`, require the corresponding `Put` Action (the mapping of S3 operations to Actions in the Service Authorization Reference). Tags, ABAC and grant revocation (`s3:PutBucketTagging`, `s3:PutBucketAbac`, `kms:TagResource`, `kms:UntagResource`, `kms:RevokeGrant`, `kms:RetireGrant` and so on) are not denied. The Bucket Policy and the Key Policy depend on neither tags nor grants, so these do not change the vault's protection.

   The names of the Config landing Bucket, the replication role and the Batch Replication role (audit-evidence/ADR-0106 decisions 1, 4 and 8) start with `<p>-cfg-`, and fall into the Resource of the Bucket row, the inventory row and the role row. The names of the replication alarms also start with `<p>` and fall into the alarm row. `iam:PassRole` is included to deny passing the replication role to the replication rule of another Bucket and having it write to the vault. Passing the Batch Replication role is not denied. A human passes it when creating a job, and that role can only initiate replication of the landing Bucket.

   The Bucket, key, alias, and log delivery and Log Group statements of the same SCP also list, in their Resources and alias conditions, the components of the ops-migrate records (`<project>-log-archive-ops-ledger`, and `<project>-log-archive-ops-local` for the records of the local path). ops-ledger/ADR-0105 (ledger-config-changed-only-by-ci-apply) owns their content, and the table of this decision describes only the vault's part.
2. The only exception is the log-archive CI apply role (`<project>-log-archive-ci-apply`), named with `ArnNotLike` on `aws:PrincipalArn` with the env fixed. That role is what applies this use case. Only the inventory statement also excepts the Batch Replication roles (`<p>-cfg-batch-replication`, `<p>-gd-batch-replication`). A job with an S3-generated manifest requires that role to have `s3:PutInventoryConfiguration` on the source Bucket (Amazon S3 User Guide "Configuring an IAM role for S3 Batch Replication"). That role's IAM permissions and boundary are limited to the landing Bucket (audit-evidence/ADR-0106 decision 8), and it cannot write the vault's inventory. The account in the exception role's ARN is limited to the log-archive account ID (because the `protect-log-vault` statements are shared with the record Buckets; ops-ledger/ADR-0105 decision 2).
3. Do not make the break-glass role an exception (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 9, `PLAN-ORG-05`). When the vault's configuration breaks, recovery goes through the CI apply path. When the CI path is unavailable, fix the state and the CI path with break-glass first, then restore with a CI apply (the same as account-baseline/ADR-0201 (baseline-settings-changed-only-by-ci-apply) decision 3).
4. A key's ARN cannot be built from a name, so the keys are limited to the vault's two keys with `kms:ResourceAliases`. The same SCP denies creating, re-pointing and deleting aliases, so a principal outside the exception cannot remove an alias from a key to escape the condition.
5. The CloudWatch Logs resource policy Actions have no resource-level permissions (Service Authorization Reference). Set the Resource to `*`, and limit it to principals of the log-archive account with `aws:PrincipalAccount`. This keeps it off the resource policy of the security account in the Security OU, where the SCP is attached.
6. The Bucket statement is limited to `Null` on `aws:AssumedRoot` being `true`. It does not deny unlocking a Bucket Policy (S3UnlockBucketPolicy) by a root session via `sts:AssumeRoot` (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 8, `PLAN-ORG-04`).
7. Attach it to Security, per organization-baseline/ADR-0101 (organizational-units-and-policies) decision 4.

## Alternatives considered

### Option A: Make the break-glass role an exception too

It could be fixed with break-glass even when the CI path is unavailable. However, break-glass has `AdministratorAccess`, and one more principal could change the vault. It would change the decision that limits SCPs excepting break-glass to `deny-state-write` and the bootstrap-time denial of requests outside the used regions, and `PLAN-ORG-05`.

### Option B: Deny on all keys in log-archive (`key/*`)

It does not have the propagation delay of the alias condition (Not guaranteed, below). However, attached to the Security OU, it also hits the keys of the security account. Avoiding that requires attaching it to the log-archive account, which differs from the attachment target of organization-baseline/ADR-0101 (organizational-units-and-policies) decision 5.

### Option C: Limit the keys with `aws:ResourceTag`

The keys carry no tags (what is not granted in deployment-identity/ADR-0201 (enumerated-permissions)), so it cannot be used.

### Option D: Do not deny the CloudWatch Logs resource policy Actions

It does not hit the security account. However, rewriting the resource policy in log-archive would let another principal write to the access log Log Group, or stop the delivery.

### Evaluation

| Axis | Option A | Option B | Option C | Option D | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | Medium (more principals can change it) | High | - | Medium | High |
| Testability | Medium | High | - | High | High (`PLAN-ORG-11`) |
| Contract Clarity | Low (two exception rules) | Medium | - | Medium | High |
| Maintainability | Medium | Low (the attachment target differs from the table) | - | High | Medium (adding a component also changes the SCP) |
| Scope Control | Medium | Low (hits the security keys) | - | High | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Fixing the vault's configuration with break-glass without going through the CI path
- Writing the CloudWatch Logs resource policy in log-archive from outside the CI apply role

## Guarantee scope

- Guaranteed: `protect-log-vault` denies the Actions of decision 1 on the Resources of decision 1, the only exception is the log-archive CI apply role, and only the inventory statement also excludes the Batch Replication roles (`PLAN-ORG-11`)
- Not guaranteed: operations by principals of the management account. An SCP does not affect the management account
- Not guaranteed: unlocking a Bucket Policy by a root session via `sts:AssumeRoot` (decision 6)
- Not guaranteed: key operations by principals outside the exception while a key does not carry the vault's alias, and during the up to 5 minutes until an alias change reaches key authorization (KMS Developer Guide "ABAC for AWS KMS"). This covers the period from key creation until the alias is attached (the module creates the alias after the key and the Key Policy), and the middle of a key replacement (which `PLAN-STATE-*` stops in the CI plan). It is the same in nature as the reason deployment-identity/ADR-0201 (enumerated-permissions) decision 13 rejected `kms:ResourceAliases` in the Allow of the apply role
- Not guaranteed: that a principal able to rewrite the log-archive CI apply role (the log-archive apply-identity role, the break-glass role) changes the vault through that role
- Not guaranteed: that a principal in log-archive able to create roles or rewrite trust recreates a role named `<project>-log-archive-ci-apply` and enters the exception. The exception matches by name within the log-archive account
- Not guaranteed: changes to the Topic for delivery stall notifications (`ops-notification`). It is not a target of this SCP
- Not guaranteed: suppressing notifications by creating, under another name, a composite alarm that points to the vault's alarm as `ActionsSuppressor`. The Resource of `cloudwatch:PutCompositeAlarm` is the composite alarm being created, and it cannot be limited by name
- Not guaranteed: denying tags, ABAC and grant revocation (decision 1). If the Bucket Policy or the Key Policy comes to depend on tags or grants, add them to decision 1
- Not guaranteed: that the SCP actually denies requests. It is not tried in the live environment (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 11)
- Not guaranteed: that versions in the Config landing Bucket are not deleted before replication (Not guaranteed in audit-evidence/ADR-0106)
- Not guaranteed: that the denial of passing the replication role and the Batch Replication role exception of the inventory statement take effect in the live environment. `PLAN-ORG-11` and the Unit Test only look at the documents (Verification)
- Not guaranteed: that the Batch Replication role cannot write the vault's inventory configuration. The SCP does not deny it; that role's IAM permissions and boundary deny it

## Verification

- Unit Test: in `usecases/organization-baseline/internal/organization/tests/organization.tftest.hcl`, `vault_scp` pins the Actions, Resources and conditions of the nine statements of `protect-log-vault`, and `vault_scp_project` pins that the Resources and the exception are built from project
- Policy Test (`make tf-policy`): `PLAN-ORG-11` checks that Deny statements deny every pair of Action and Resource of decision 1; that the exception is the log-archive CI apply role and the Batch Replication roles in the inventory statement, and only the CI apply role in the other statements; that the project of the Resources and aliases is the same as the project of that role; that the key statement is limited to the vault's aliases, the resource policy statement to the plan's log-archive account, and the Bucket statement to requests without `aws:AssumedRoot`. `PLAN-ORG-04`, `PLAN-ORG-05` and `PLAN-ORG-01` check the recovery Actions, the break-glass exception and the attachment target
- Live environment: denial is not confirmed (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 11). After promoting a change to the statements, and after the delivery stall alarm's evaluation (1 hour) has passed, run `make setup-audit-evidence-writer-check` with the log-archive read-only profile. That alarm being OK confirms that the writers' deliveries reach the vault. Config delivery and replication are checked by passing the promotion time as `SINCE`, with rows where objects and replicas from that time on exist per source, and rows where the replication failure and latency alarms are not ALARM (when a Config source exists). `PLAN-ORG-11` and the Unit Test look at the documents for the Resource of the replication role PassRole statement (`<p>-cfg-replication`, `<p>-gd-replication`) and for the Batch Replication roles excepted in the inventory statement (`<p>-cfg-batch-replication`, `<p>-gd-batch-replication`). `make setup-audit-evidence-writer-check` reads only the Config landing Bucket and does not look at the delivery and replication of the GuardDuty landing Bucket, so it does not confirm the two `gd` items

## Consequences

- A change that adds a component to this use case adds the Actions that change it to `protect-log-vault`, and revises `PLAN-ORG-11` and `vault_scp` in the same change
- A change to the component name prefix (`<project>-<env>-audit`) or to the name of the log-archive CI apply role also revises the Resources and the exception of `protect-log-vault`
- A change to the name of the log-archive CI apply role also changes the exception of the ops-migrate record statements (it shares the exception with ops-ledger/ADR-0105 (ledger-config-changed-only-by-ci-apply))
- In accounts of the Security OU (including security), principals outside the CI apply role are denied deleting and changing `delivery:*`. This is because a delivery ARN has no name

## Conditions for revisiting

- When the decision on SCPs that except break-glass (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 9) changes
- When AWS adds resource-level permissions to the CloudWatch Logs resource policy Actions
- When a delivery ARN comes to have a name
- When the task policy of `sts:AssumeRoot` changes
