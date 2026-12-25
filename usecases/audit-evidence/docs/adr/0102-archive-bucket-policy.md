# ADR-0102: The archive Bucket Policy holds only Deny without principal exceptions and Allow for typed writer services and the one investigation role

- Status: Accepted
- Date: 2026-11-19
- Scope: audit-evidence
- Related: repository-wide/ADR-0204, repository-wide/ADR-0207, repository-wide/ADR-0301, repository-wide/ADR-0402, audit-evidence/ADR-0101, audit-evidence/ADR-0201, audit-evidence/ADR-0106

## Context

The only writers of evidence are an AWS service (the organization trail) and a same-account role that replicates from the landing Buckets (which receive Config delivery and GuardDuty finding export, one per writer) (audit-evidence/ADR-0106). Human and CI principals do not write objects, do not delete them, and do not change retention. Object Lock prevents deleting versions. It does not prevent deletion that places a delete marker, specifying a retention longer than the default, or extending retention through legal hold and event hold (Amazon S3 User Guide "Object Lock considerations").

If a service Allow has no request-source condition, a trail or Config in another account can write (confused deputy). The `aws:SourceArn` of the organization trail is the ARN of the trail owned by the management account (CloudTrail User Guide "Amazon S3 bucket policy for CloudTrail"). A Bucket Policy cannot prevent its own rewriting and deletion.

The example Bucket Policy for GuardDuty export limits `s3:GetBucketLocation` and `s3:PutObject` with `aws:SourceAccount` and an `aws:SourceArn` of the detector ARN. The export of the delegated administrator account also writes the findings of members in the same region to the same destination. The Allow in that example has no `s3:ListBucket` (GuardDuty User Guide "Exporting generated findings to Amazon S3").

On 2026-12-12, `CreatePublishingDestination` returned `InvalidInputException` in two regions of security. The access log of the log-archive landing Bucket had lines at 05:48:10Z where `REST.GET.LOCATION` by `svc:guardduty.amazonaws.com` was 200 and `REST.HEAD.BUCKET` was 403 `AccessDenied`. No `PutObject` or KMS call was found in the records checked for this attempt.

After `s3:ListBucket` was allowed to GuardDuty with the same request-source conditions as the other Allows, `CreatePublishingDestination` in the two regions returned the same exception on retries at 11:01Z and 11:06Z. 11:01:22Z was the same second as the us-east-1 create request, and the only operation in the checked access log was `REST.GET.LOCATION`. 11:01:28Z was the same second as the ap-northeast-1 create request, and `REST.HEAD.BUCKET` was 403 `AccessDenied`. At 11:06:04Z, a 0 byte `REST.PUT.OBJECT` to the key `AWSLogs/` was 403 `AccessDenied`. The create requests of both regions fell in the same second, and which one this line corresponds to cannot be identified. The checked access logs do not identify all the S3 operations that correspond to each create request.

The GuardDuty `s3:PutObject` Allow at the time was limited to `AWSLogs/<delegated administrator account>/GuardDuty/*`, and the key `AWSLogs/` was outside that range. In the KMS records checked for the same time window, no record of a denied request to the evidence key was found. The cause of the failed creation has not been identified.

## Decision

1. The Deny statements of the Bucket Policy use Principal `"*"` and hold no principal exceptions (`aws:PrincipalArn` and the like): requests that are not TLS, `s3:PutObject` by principals that are not services, `s3:DeleteObject` and `s3:DeleteObjectVersion`, specifying a retention that exceeds the default retention days, specifying a mode other than the default mode, and legal hold and event hold. The event hold Deny also applies to `s3:ReplicateObject`. Replication (`s3:ReplicateObject`, `s3:ReplicateTags`, `s3:ReplicateDelete`) is denied for destinations that match neither the prefix of a Config source account (`AWSLogs/<account>/Config/`) nor the per-account prefix of each account in `writers.guardduty.finding_account_ids` (`AWSLogs/<account>/GuardDuty/`, audit-evidence/ADR-0106 decision 3). `s3:ReplicateObject` has no condition keys for retention and mode (Service Authorization Reference). That a replica cannot carry retention and mode is kept by the source landing Bucket having no Object Lock (audit-evidence/ADR-0106 decision 1).
2. Allow is placed only for service principals and for one investigation role in the account of the input `audit_reader_account_id` (`<project>-security-sec-audit-reader`; security-tooling/ADR-0501). A service principal Allow limits the request source to fixed values (repository-wide/ADR-0402 decision 20). The investigation role Allow sets the Principal to an exact match of that role's ARN, and consists of two statements: one allows `s3:ListBucket` and `s3:ListBucketVersions` on the Bucket, and the other allows `s3:GetObject` and `s3:GetObjectVersion` under `AWSLogs/`. They have no Condition. The Deny of decision 1 also applies to this role. A read by a principal in another account needs both the Bucket Policy permission and the IAM permission in the principal's account (Amazon S3 User Guide "How Amazon S3 authorizes a request for an object operation"). The organization trail limits `aws:SourceArn` to an exact match of the trail ARN. The GuardDuty and Config Allows are not placed on the vault; each is placed on its landing Bucket (audit-evidence/ADR-0106 decision 6). GuardDuty is allowed `s3:GetBucketLocation` on the landing Bucket ARN and `s3:PutObject` on all objects of the landing Bucket (`arn:aws:s3:::<landing Bucket>/*`), one statement each. The write Resource also covers the PUT to the key `AWSLogs/` observed in the same second as the retry. Both statements limit `aws:SourceAccount` to the delegated administrator account ID and `aws:SourceArn` to an exact match of one of the declared detector ARNs. Even if creating the export destination fails, these request-source conditions are not removed. Config limits `aws:SourceAccount` to the account ID. The GuardDuty landing Bucket also holds two `s3:PutObject` Deny statements whose Principal is limited to `guardduty.amazonaws.com`: writes that are not SSE-KMS, and writes with a key that is not the evidence key (the example in GuardDuty User Guide "Exporting generated findings to Amazon S3"). This rejects export destinations whose key the recorded side holds (Context of audit-evidence/ADR-0201). The Config replication role (audit-evidence/ADR-0106 decision 4) is not allowed through the Bucket Policy; it writes only with IAM permissions in the same account.
3. Writers are received through the typed input `writers`, which has fixed keys per kind (`cloudtrail_organization_trail` is the trail name, the owning account, the organization ID and the region; `config_source_accounts` is account IDs; `guardduty` is the delegated administrator account ID, the per-region detector IDs, and `finding_account_ids`, the set of account IDs to which the replicated findings belong). The module builds the ARNs and object prefixes. A new kind is added when that writer's requirement is generalized into the contract (repository-wide/ADR-0102 (use-case-centric-scope) decision 5).
4. The Config write statements are split per account on the landing Bucket, so that one account's Config cannot write to another account's prefix.
5. Do not place a Principal `"*"` Deny that rejects writes other than SSE-KMS. It breaks the delivery of digests for CloudTrail log file validation (CloudTrail User Guide "Security best practices"). The GuardDuty Deny of decision 2 limits the Principal to GuardDuty, so it does not hit CloudTrail writes.
6. Denying operations that change the Bucket, key and log delivery configuration is held not by the Bucket Policy but by the organization SCP (`protect-log-vault`).

## Alternatives considered

### Option A: Name the CI apply role as an exception to the Deny

An opening to receive the role ARN across roots is added, and if that role is taken over, the evidence can be deleted. A Bucket Policy cannot prevent its own deletion, so it would not prevent configuration changes either.

### Option B: Receive writer ARNs or policy statements as input

It becomes a Generic Escape Hatch whose value meaning depends on the AWS representation (repository-wide/ADR-0204 (no-generic-escape-hatch) decision 2).

### Option C: Allow Config writes to all accounts in one statement

One account's Config could write fake records to another account's prefix.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Medium (the exception role can delete) | Low | Medium | High |
| Testability | High | Low | High | High |
| Contract Clarity | Medium | Low | High | High |
| Maintainability | Medium | Low | High | High |
| Scope Control | Medium | Low | High | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Preservation of evidence for litigation (legal hold), and writers specifying retention per object.

## Guarantee scope

- Guaranteed: the vault's Bucket Policy document matches the nine Deny statements determined by the input, the trail Allow, and the two read statements of the investigation role (when the input is passed), and holds no GuardDuty or Config Allow. Service principal Allows limit the request source to fixed values. The only other Allow besides the services is the two fixed-shape read statements for the one `<project>-security-sec-audit-reader` role outside the Bucket's account, and that role matches the role in another account to which the key's Key Policy allows decryption. The Deny holds no principal exceptions. The trail named by the Bucket Policy matches the trail named by the key's Key Policy. The Config accounts named by the landing Bucket Policy match those named by the key's Key Policy. The GuardDuty detectors named by the Bucket Policy of the GuardDuty landing Bucket match those named by the key's Key Policy
- Not guaranteed: that the Deny rejects in the actual API. Preventing the log-archive CI apply role (the exception of `protect-log-vault`) from rewriting or deleting the Bucket Policy

## Verification

- Unit Test: `internal/archive-bucket/tests/policy.tftest.hcl` confirms an exact match of the document with a mock apply, for each presence or absence of Config and GuardDuty and for each mode. `internal/landing/tests/` checks the GuardDuty statements
- Policy Test: `PLAN-AUDIT-02` (the shape of the Allows; the shape of the investigation role's two read statements, and that both statements are present and name the same role), `PLAN-AUDIT-03` (the presence of the Deny, the absence of exceptions, the match of days and mode, and the shape of the two GuardDuty Deny statements when the GuardDuty landing Bucket allows GuardDuty writes), `PLAN-AUDIT-05` (the match of the investigation role between the Bucket Policy and the Key Policy, the match of the trail, and the per-Action match of the GuardDuty detectors between the GuardDuty landing Bucket and the key, with `aws:SourceArn` present)
- Whether the Deny rejects in the real API is not confirmed. No test checks it

## Consequences

The only path for a human investigation to read objects is the one investigation role in the security account (security-tooling/ADR-0501). When `audit_reader_account_id` is null, no cross-account read permission for the investigation role is placed. A Key Policy can name only existing principals (AWS KMS API Reference "PutKeyPolicy"), so `audit_reader_account_id` is passed after the security workload root has created that role.

The GuardDuty Deny holds the ARN of the evidence key, so `writers.guardduty` is passed after the apply that creates the key. In the same plan as the key, the Bucket Policy of the GuardDuty landing Bucket is not determined at plan, and `PLAN-AUDIT-07` fails.

## Conditions for revisiting

- When creating the export destination still fails after the Bucket Policy of decision 2 is applied, and a denial of an S3 request by the GuardDuty service principal is observed in the same time window. Keeping the Resource and the Deny, compare the applied Bucket Policy, the principal of the request, the request-source information and encryption headers that could be obtained, and the KMS records of the same time window.
- When 403s of `REST.HEAD.BUCKET` are observed repeatedly in the same time window as failed creations, and no `PutObject` that can be matched to that attempt is found. For each attempt, record the region, the detector, and the times and request IDs of both CloudTrail and S3, and note any line whose correspondence could not be identified. Confirm with AWS whether `HeadBucket` is needed for creation, and whether that request includes `aws:SourceAccount` and `aws:SourceArn`. Do not add an unconditioned `s3:ListBucket`.
- When a new writer kind is added to the contract
- When a requirement that needs legal hold arises
