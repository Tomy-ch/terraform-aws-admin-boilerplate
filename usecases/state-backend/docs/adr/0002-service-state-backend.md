# ADR-0002: Provision the service platform repository's state and output Buckets and key with a dedicated internal module

- Status: Accepted
- Date: 2026-12-12
- Scope: state-backend
- Related: repository-wide/ADR-0602, repository-wide/ADR-0604, repository-wide/ADR-0605, state-backend/ADR-0101, state-backend/ADR-0102, state-backend/ADR-0103, state-backend/ADR-0104, state-backend/ADR-0105, state-backend/ADR-0201, deployment-identity/ADR-0003

## Context

repository-wide/ADR-0604 (state-split-by-apply-role) decisions 14-16 decide that each identity root of dev, stg and prd provisions, for the service platform repository, a state Bucket, a plan output Bucket, an apply output Bucket and a state key.

The current composition of this use case serves this repository's two roots, takes as input the ARNs of five CI roles, and assembles three Buckets and one key. `deployment-identity` creates the roles themselves. The bucket policy and the Key Policy assume this repository's fixed object keys (repository-wide/ADR-0604 (state-split-by-apply-role) decision 7) and the exception for the first bootstrap run on the management side (repository-wide/ADR-0602 (bootstrap-and-ci-authentication) decision 9).

## Decision

1. This use case in the identity roots of dev, stg and prd provisions, for the service platform repository, one each of a state Bucket, a plan output Bucket and an apply output Bucket, and one state key. It is not placed in the identity roots of management, security and log-archive.
2. A dedicated internal module holds the provisioning. Do not call twice the composition that assembles this repository's three Buckets and one key. The output Buckets may use the existing `internal/plan-output`.
3. To the provisioned Buckets and key, apply state-backend/ADR-0101 (sse-kms-with-state-key), ADR-0102 (no-mfa-delete-or-object-lock), ADR-0103 (expire-noncurrent-state-versions) and ADR-0104 (state-object-write-deny) for state encryption and version retention, state-backend/ADR-0105 (no-server-access-logs) for server access logs, and the relevant decisions of state-backend/ADR-0201 (plan-output-bucket) for output encryption, retention and readers. Do not apply this repository's exception for the first bootstrap run or its fixed object keys.
4. State the range of the state and lock objects the service platform repository uses explicitly in the provisioning contract, and limit writer, target and operation as combinations in the bucket policy of the provisioned state Bucket. In a normal apply, the role that reads and writes the contract's state and lock objects is the service platform repository's CI apply backend role (deployment-identity/ADR-0003 (service-ci-roles) decision 1). The lock release role is allowed only listing, reading and deleting the lock objects the contract identifies, and is not allowed writes to the state body or deletion of versions. The writer of the provisioned plan output is the plan role, and the writer of the apply output is the backend role, each limited to its own output objects. Deny deletion of objects in the provisioned output Buckets. Do not allow the service platform's resource roles or this repository's CI roles to read or write objects in the provisioned Buckets.
5. What is distinguished by name is the Bucket names and the key alias. The names of the provisioned Buckets and the key alias do not intersect with this repository's Bucket names and key aliases.
6. In existing environments, make the permission of the apply-identity role that creates the provisioned state key effective by the time that key is created. The change that adds the permission and the change that creates the key may enter the same promotion (deployment-identity/ADR-0201 decision 3).
7. The dedicated internal module of decision 2 creates the state key provisioned in decision 1 with the final Key Policy specified in `aws_kms_key.policy`. The key has this document from the first `CreateKey`, and no `aws_kms_key_policy` pointing at the same key is placed. What decision 3 inherits from state-backend/ADR-0201 decision 5 is the requirement for output encryption. Decision 5 defines the distinction of aliases.

    The key is an enabled, single-Region symmetric encryption key that uses AWS KMS key material. The key spec is `SYMMETRIC_DEFAULT`, the usage is `ENCRYPT_DECRYPT`, automatic rotation is enabled, the rotation period is 365 days, and the deletion waiting period is 30 days. Creation and policy updates do not bypass the lockout safety check. The key has one dedicated alias. The three provisioned Buckets share this key. It inherits the requirements decision 3 takes in: SSE-KMS, denying SSE-C, not using S3 Bucket Key, and output retention and readers.

    The Allows of the Key Policy are limited to the following combinations.

    - Allow this repository's plan role and apply-identity role `kms:DescribeKey`, `kms:GetKeyPolicy`, `kms:GetKeyRotationStatus` and `kms:ListResourceTags`, which read the key. Also allow the apply-identity role `kms:PutKeyPolicy` and `kms:EnableKeyRotation`, which manage the key's settings, and the key-side `kms:CreateAlias` needed to create the alias. `kms:CreateKey` and the alias-side `kms:CreateAlias` are handled on the IAM side. `kms:ListAliases` also follows the existing IAM read permissions.
    - Allow the service platform's plan role, in separate statements, `kms:Decrypt` on the state objects it reads under the contract, and `kms:GenerateDataKey` and `kms:Decrypt` on the objects the plan role writes in the plan output Bucket. Allow the apply backend role, in separate statements, `kms:Decrypt` and `kms:GenerateDataKey` on the state and lock objects it reads and writes under the contract, and `kms:GenerateDataKey` and `kms:Decrypt` on the objects the backend role writes in the apply output Bucket. Allow the lock release role only `kms:Decrypt` on the lock objects the contract identifies. Allow human readers only `kms:Decrypt` on the objects of both output Buckets, limited to the permission set role of state-backend/ADR-0201 decision 10. Inherit the `kms:CallerAccount` and `aws:PrincipalArn` conditions of that decision.
    - Limit the cryptographic operations above to via S3 in that Region with `kms:ViaService`, and to the contract's objects with `kms:EncryptionContext:aws:s3:arn`. Build the output writers and the object ranges from the same declaration as the Bucket Policy.
    - For recovery, place exactly one statement that delegates with the key account's root as the Principal. The `aws:PrincipalArn` of `ArnEquals` is the single full ARN of the break-glass role in the same account. The Actions used to identify, read and repair the Key Policy are limited to `kms:DescribeKey`, `kms:GetKeyPolicy` and `kms:PutKeyPolicy`. The IAM side of the break-glass role also allows these operations on the target key.

    Do not place an unconditional account delegation. For the provisioned key, do not allow cryptographic operations to the service platform's resource roles or this repository's CI roles, and do not allow `kms:ScheduleKeyDeletion` to any CI role. Do not allow this repository's workload apply role, or roles that carry that use case's boundary, to manage the provisioned key.
8. Record decision 7 below as a deviation from the official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11).
9. The caller of this use case states explicitly whether to provision a backend set for the service platform repository, with the boolean input `provision_service`, which has no default and does not allow null. `true` is limited to the case where `env` is one of dev, stg and prd and `service` specifies the provisioning target. When `false`, `service` is limited to null. Exactly one dedicated internal module of decision 2 is placed when `true`. Its count does not depend on the attributes of `service` or on the role ARNs. The constraints specific to the provisioned names apply to the provisioning call.
10. The three identity roots of decision 1 specify `true` for `provision_service`, and the identity roots of management, security and log-archive specify `false`.

## Alternatives considered

### Option A: Call once more the composition that assembles this repository's three Buckets and one key

No code needs to be added. However, that composition assumes this repository's five role ARNs, fixed object keys and the exception for the first bootstrap run, and it does not fit the service platform repository's set of roles and range of object keys. Holding those assumptions by switching inputs falls under the switch of repository-wide/ADR-0102 (use-case-centric-scope) decision 15.

### Option B: Separate as object keys within this repository's state Bucket

Buckets and keys do not increase. However, the service platform repository's roles would be added to the Key Policy of this repository's state key and to the bucket policy of the state Bucket, and the boundary of repository-wide/ADR-0604 (state-split-by-apply-role) decision 16 would rest only on the object-key conditions of the resource policies.

## Guarantee scope

- Guaranteed: nothing. The checks of decisions 1-5 are not wired, and the change that places the provisioning creates them (Verification)
- Not guaranteed: how state is split and locked inside the service platform repository (repository-wide/ADR-0604 (state-split-by-apply-role) decision 14)

## Verification

- Policy Test (not wired): the bucket policy of the provisioned state Bucket limits the combinations of writer, target and operation as decision 4 says, and denies the lock release role writes to the state body and deletion of versions. Deletion of objects in the provisioned output Buckets is denied. This repository's CI roles have no reads or writes of objects in the provisioned Buckets, and the grantees of cryptographic operations in the Key Policy of the provisioned state key do not include this repository's CI roles (decision 4, repository-wide/ADR-0604 (state-split-by-apply-role) decision 16). Resource roles have no reads or writes of objects in the provisioned Buckets and no cryptographic operations on the provisioned key (decisions 4 and 7)
- Unit Test (not wired): only the identity roots of dev, stg and prd have the provisioning resources, the Bucket names and the key alias do not intersect with this repository's, and encryption, version retention and retention days (decisions 1, 3 and 5)
- A Contract Test checks the type and requiredness of decision 9's input and the allowed combinations of `env`, `provision_service` and `service`. A Unit Test checks that the three identity roots of decision 10 have the three provisioned Buckets and two keys, and that the other three identity roots have no provisioning resources.
- The creation of the provisioned key, allows and denies, the behavior after a role is recreated, and the recovery of the Key Policy by the break-glass role are confirmed in the acceptance that uses the dev provisioning. Until the acceptance is done, it is not guaranteed that these hold in the live environment.

## Deviation from the official recommendation

- **What departs.** The default statement shown in "Default key policy" of the KMS Developer Guide, which allows `kms:*` to the key's account and delegates permissions to IAM, is not placed on the provisioned key. The normal management path specifies roles directly, and delegation to the account is limited to the one recovery statement of decision 7. The source shows the default configuration, and it is not used as grounds that AWS recommends a conditional recovery statement.
- **Reason and use-case constraints.** repository-wide/ADR-0604 decision 16 limits the CI that manages the settings of the provisioned key to this repository's apply-identity role. On the other hand, the workload apply role can manage `key/*` on the condition of the key's properties. If the key is created with the default delegation, that IAM Allow can reach the provisioned key too before the final document is placed. A deny based on the alias cannot cover the period before the alias is attached.
- **Impact on Security.** The administrators, users and recovery delegate are fixed at creation time. Adding a normal IAM Allow alone cannot add users of the key beyond the delegates. The apply-identity role, which has `PutKeyPolicy`, and the break-glass role can rewrite future permissions, so the trust conditions and management permissions of both roles become part of this boundary.
- **Impact on Availability.** If the direct role specification stops working after recreation, the corresponding management, reads and writes, and release stop. Update the principals of the Key Policy while both the recovery delegation and the IAM-side Allow hold. Until confirmed in the acceptance, it is guaranteed neither that permissions remain after recreation with the same name nor that lost permissions can be recovered.
- **Impact on Cost.** This creation method adds no permanent key; the key is the one of decision 1. What increases is the cost of maintaining the key settings of the dedicated module, the layer and plan checks, and the recovery procedure. The actual charges are not confirmed.
- **Alternatives.** The option that keeps the default delegation and denies by alias cannot cover the time right after creation. The option that splits the management range by an ownership tag needs the boundary to be designed to include, beyond the conditions at key creation, the principals that can attach and change tags. As a method that satisfies decision 16 without widening the existing workload permissions and tag write permissions, adopt the method that has the final document from the first time.
- **Conditions for revisiting.** Revisit when an IAM condition becomes available that can identify the provisioned key from the time of creation and that principals with permissions cannot rewrite later, or when the Provider's creation order or required APIs change. If a positive recovery test does not pass with the conditional delegation, another role succeeds in the same operation, or repair after recreation does not hold, stop promotion with this recovery method and revisit the decision.

## Conditions for revisiting

- When the service platform repository needs to widen the range of state beyond the provisioning contract
