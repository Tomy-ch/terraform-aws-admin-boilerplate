# ADR-0104: Export GuardDuty findings from the delegated administrator's detectors in the regions in use to the log-archive vault

- Status: Accepted
- Date: 2026-12-10
- Scope: security-tooling
- Related: repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0301, audit-evidence/ADR-0102, audit-evidence/ADR-0106, audit-evidence/ADR-0201, security-tooling/ADR-0103, security-tooling/ADR-0201, deployment-identity/ADR-0201

## Context

GuardDuty keeps the findings it generates for only 90 days (GuardDuty User Guide "Exporting generated findings to Amazon S3"). The AWS SRA checklist states "GuardDuty findings MUST be exported to a central S3 bucket in the Log Archive account for retention and encrypted with a customer managed KMS key.", and the Security Tooling account page states "Export GuardDuty findings to a central S3 bucket in the Log Archive account for retention beyond 90 days."

The export setting (publishing destination) is placed on the detector per region. A setting placed in the delegated administrator account also exports the findings of member accounts in the same region to the same destination. The Bucket and key must be in the same region, and the same Bucket and key pair can be used for the export of any region (the same User Guide). The GuardDuty delegated administrator is designated as the security account in the regions in use (the provider's region and us-east-1) (repository-wide/ADR-0209 (default-regions-for-regional-controls)). The detectors are created by the organization configuration, and this repository's Terraform does not create them.

The receiving side of the export is the GuardDuty landing Bucket of audit-evidence in log-archive and the evidence key, and the landing Bucket carries objects to the vault (the Object Lock Bucket) by same-region replication (audit-evidence/ADR-0106 (config-landing-bucket)). The landing Bucket's Bucket Policy and the key's Key Policy allow writes only from the detector ARNs passed in `writers.guardduty` (audit-evidence/ADR-0102 (archive-bucket-policy), audit-evidence/ADR-0201 (archive-key)). Both the landing Bucket and the vault deny `s3:PutObject` by non-service principals (the landing Bucket allows only the folder keys to the log-archive CI apply role).

The official page says to create the `AWSLogs/<account>/GuardDuty/<Region>` folder before exporting ("GuardDuty does not create any folders on your behalf."), and requires the principal that sets up the export to have `s3:GetBucketLocation` and `s3:PutObject` besides the GuardDuty Actions. It does not mention Object Lock. AWS Config could not deliver to the same vault, which has an Object Lock default retention (audit-evidence/ADR-0106 (config-landing-bucket)). In the creation failure of 2026-12-12, the landing Bucket's access log had `REST.GET.LOCATION` (200) and `REST.HEAD.BUCKET` (403 `AccessDenied`) by the GuardDuty service principal, and no `PutObject` or KMS call. `s3:ListBucket`, which `HeadBucket` needs, is absent from the official page's Bucket Policy example. Even after allowing `s3:ListBucket` on the landing Bucket under the same source condition as the other Allows, creation of the destination failed on the retries at 11:01Z and 11:06Z. At 11:01:28Z a 403 on `REST.HEAD.BUCKET` was recorded in the same second as the ap-northeast-1 create request, and at 11:06:04Z a 403 on a 0 byte `REST.PUT.OBJECT` to key `AWSLogs/` was recorded in the same second as the create requests of both regions. Which create request the PUT corresponds to cannot be identified. The GuardDuty write Allow at the time was limited to `AWSLogs/<security-account>/GuardDuty/*`, and key `AWSLogs/` was outside that range (Context of audit-evidence/ADR-0102).

This ADR decides which regions' findings are exported, to where, with whose permissions, and how it is known that export is working.

## Decision

1. In each region in use (`used_by_partition` of `modules/default-regions`), place one destination on the security account's detector. The detector is read with a data source and not created. If there is no detector in that region, the plan stops. In a partition that `used_by_partition` does not hold, the plan stops.
   In the organization used to develop this repository, no destination is placed while the enablement policy stops GuardDuty ("How this repository operates"). <!-- sample:line -->
2. The destination is the GuardDuty landing Bucket in log-archive (audit-evidence/ADR-0106. Input `finding_export_bucket_name`) and the evidence key (`kms_key_arn` of input `archive`). The landing Bucket has no Object Lock and carries objects to the vault by same-region replication. The vault has an Object Lock default retention, and the GuardDuty User Guide does not mention export to such a Bucket. The GuardDuty User Guide says to create the `AWSLogs/<account>/GuardDuty/<Region>` folder before exporting, and that GuardDuty does not create folders. The vault denies writes by non-service principals, so the folder cannot be placed there, and audit-evidence places the folder in the landing Bucket. No prefix is placed in the destination ARN. The replication rule placed on the landing Bucket to carry exported findings to the vault, and its per-account prefixes, follow audit-evidence/ADR-0106 decision 3. The keys observed for member findings are recorded in the Context of the same ADR. The Resource and source conditions of the `s3:PutObject` allowed to GuardDuty on the landing Bucket are defined by audit-evidence/ADR-0102 decision 2. No tags are attached.
3. Retention rides on the default retention of the vault that is the replication target (`retention_days` of audit-evidence), and this usecase has no retention input. Between being written to the landing Bucket and being replicated, the finding objects are not WORM (audit-evidence/ADR-0106 "What is deliberately given up").
4. The security CI apply role is granted creation, update and deletion of destinations, reading of destinations and detectors, and `s3:GetBucketLocation` on the landing Bucket and `s3:PutObject` on `AWSLogs/<security-account>/GuardDuty/*` (deployment-identity/ADR-0201 (enumerated-permissions) decision 13). The GuardDuty User Guide requires these two of the principal that sets up the export. The landing Bucket's Bucket Policy does not allow this role. `guardduty:TagResource` is not granted.
5. That export is working is confirmed by a human, who reads with `make setup-security-tooling-export-check` that each region in use has one destination whose state is `PUBLISHING` and whose target matches the landing Bucket's ARN, and reads the vault's replicas in the log-archive account. No sample finding is created.

## Alternatives considered

### Option A: Have it write directly to the vault

Point the GuardDuty destination at the vault, which has an Object Lock default retention. No landing Bucket, replication role or alarm is needed, and findings are WORM from the time they are written. The vault denies writes by non-service principals, so the folder the official page requires before export cannot be placed. The GuardDuty User Guide does not mention export to a Bucket with an Object Lock default retention, and Config cannot deliver to the same vault (audit-evidence/ADR-0106).

### Option B: Place it only on the detector of the provider's region

The us-east-1 findings of the delegated administrator and of members disappear after 90 days. The official page says the export setting is placed per region.

### Evaluation

Option A cannot place the folder, and that it can write to the Object Lock vault cannot be confirmed from official sources. Option B is not adopted.

## What is deliberately given up

- Findings raised before the destination is placed (the official page says new findings and updated findings are exported)
- Archived findings (not exported by default. The same User Guide)
- Findings outside the regions in use and in opt-in regions (no delegated administrator is designated there)
- Re-sending findings from the period when the destination was broken (within 90 days they remain in GuardDuty)

## Guarantee scope

- Guaranteed (Unit Test, layer check, deployment-identity's Unit Test, Policy Test)
  - Each region in use has one destination, it points to that region's detector, its target is the ARN of the Bucket of input `finding_export_bucket_name` (no prefix) and the evidence key, and it has no tags
  - The security CI apply role has `s3:GetBucketLocation` on the target landing Bucket and `s3:PutObject` on `AWSLogs/<security-account>/GuardDuty/*` (deployment-identity's Unit Test)
  - The set follows the provider's region (one if the provider's region is us-east-1). The plan stops in a partition that `used_by_partition` does not hold
  - The security CI role's destination permissions are limited to the Actions of decision 4 and the ARNs of this account's detectors and destinations (`*` for `CreatePublishingDestination` and `ListDetectors`, which have no resource type), and the Deny of the plan and apply roles denies requests outside the regions in use (repository-wide/ADR-0209 decision 4)
  - For the mock plans of the `env/security` and `env/log-archive` workload roots, the following values match the expected values in `conftest/plan/decl.json` (Policy Test)
    - In `env/security`, each declared region has one GuardDuty destination, and its `destination_arn` matches the ARN of the declared GuardDuty landing Bucket in log-archive
    - In `env/log-archive`, in the `AWSGuardDutyWrite` statement of the GuardDuty landing Bucket Policy, `aws:SourceAccount` under `StringEquals` matches the declared account ID, and the set of `aws:SourceArn` matches the set of declared detector ARNs
- Not guaranteed
  - That GuardDuty can write to the landing Bucket that has the folder. A human confirms it after the first finding
  - Whether GuardDuty checks the landing Bucket with the caller's credentials when the destination is created. The access log in the same time window as the failed attempts recorded requests by the GuardDuty service principal, but that alone does not identify the principals or order of all requests at creation. Whether access with the caller's credentials is required is unconfirmed.
  - That the finding objects are WORM between being written to the landing Bucket and being replicated to the vault (audit-evidence/ADR-0106 "What is deliberately given up")
  - That in the real environment `finding_export_bucket_name` points to the GuardDuty landing Bucket placed in log-archive. The Policy Test compares the target ARN in security's mock plan against the declared expected value. The target of the real environment's destination is confirmed by a human with the procedure of decision 5
  - That the detector IDs log-archive specifies in `writers.guardduty` match the actual detector IDs in each region of security. What the Policy Test of these two roots compares the source against is the `AWSGuardDutyWrite` statement of the landing Bucket Policy. A match between the set of detectors the Bucket Policy and Key Policy allow in the real environment and the set of detectors used for export is not guaranteed
  - That principals other than the security CI apply role are denied from recreating or deleting the destinations (the SCP of security-tooling/ADR-0201 does not hold the destination Actions)
  - That a human reads the exported findings, and that a stop of export is reported (no alarm is placed)

## Verification

| Decision | Unit Test (`terraform test`, mock plan) | Outside the plan |
| --- | --- | --- |
| 1 | `internal/finding-export/tests/`: one destination and one detector read in each region of regions. Rejects an empty set and values that are not region names. `tests/export.tftest.hcl`: the set is the regions in use, and it stops in a partition outside `used_by_partition`. `tests/notification_us_east_1.tftest.hcl`: one if the provider's region is us-east-1 | The classification that the destination is not placed in the same module as its parent detector is held by the layer declaration (`not_attachments` in `conftest/hcl/layer/decl.json`). There is no check that stops a change that creates detectors with Terraform |
| 2 | Exact match of the destination's region, detector, target, key, type and tags. Rejects an alias key and a key in another partition. `tests/export.tftest.hcl`: the target is the Bucket of input `finding_export_bucket_name` and the key of `archive` | `env/log-archive/tests/wiring.tftest.hcl` checks the set of GuardDuty writer account IDs and detector regions the root builds. audit-evidence's Unit Test checks, for the writers passed, the statements of the landing Bucket Policy and Key Policy and the folders. `PLAN-AUDIT-03`, `05` and `07` check, on the reference plan, the set of detectors in the landing Bucket's statements and the key's statements, the two Deny statements, the folder exception and the expiration filter. `tf-policy` fails if it cannot obtain the mock plan of either the `env/security` or the `env/log-archive` workload root. `PLAN-GDW-00` requires exactly one plan of each root in the combined input. `PLAN-GDW-01` compares the `destination_arn` of security's destinations in each region, and `PLAN-GDW-02` compares the set of `aws:SourceAccount` and `aws:SourceArn` under `StringEquals` in `AWSGuardDutyWrite` of log-archive's landing Bucket Policy, each against the expected values in `conftest/plan/decl.json`. |
| 3 | — | The vault's retention is held by audit-evidence |
| 4 | deployment-identity's `tests/permissions_security.tftest.hcl` checks the full text of security-tooling's two policies (including the two S3 statements on the landing Bucket) and the Deny outside the regions in use of the plan and apply roles (also when the provider's region is us-east-1) | `PLAN-REGION-01` and `02` check on the reference plan that an Allow with region `*` is limited by the Deny of the regions in use |
| 5 | — | The entry point's Go test (`scripts/aws/setup`) checks the judgment of state, target (match with the GuardDuty landing Bucket's ARN) and count, and that it does not write. A human runs the entry point after the security workload apply, and after the first finding reads the landing Bucket's access log and the vault's replicas |

In the organization used to develop this repository, the Unit Test of the decision 1 row also checks that the number of destination modules matches `guardduty_export_on`. `PLAN-GDW-01` also accepts the zero-entry shape while it is stopped ("How this repository operates"). <!-- sample:line -->

## Consequences

- The security CI role has the GuardDuty destination permissions in the regions in use and the two S3 permissions on the landing Bucket (deployment-identity/ADR-0201 decision 13)
- The security workload root's job goes out to the GuardDuty endpoints of the regions in use (`.github/egress.toml`)
- While the destinations exist, finding replicas remain in the vault for `retention_days` and cannot be deleted
- The promotion of this usecase is applied after the GuardDuty landing Bucket and folders exist in the log-archive workload root
- A change to the detectors in log-archive's `writers.guardduty` is applied at the same time as this usecase's set

<!-- sample:begin -->
## How this repository operates

This section applies only to the organization used to develop this repository. While the enablement policy stops GuardDuty ("How this repository operates (departures from official recommendations)" of security-tooling/ADR-0402), the detectors remain with the same IDs as before stopping, in the `DISABLED` state (read on 2026-12-21 in the regions in use of every account in the organization). A stopped detector does not create findings. Whether a destination can be created on a `DISABLED` detector is not stated in the GuardDuty API Reference. Therefore, the export of decision 1 is handled as follows.

1. The destination module is placed only when `guardduty_export_on` (a bool literal) in `export.tf` is `true`. While stopped, it is `false`. `guardduty_export_on` is `true` only when `guardduty_on` of `organization-baseline` is `true`.
2. The detector IDs in log-archive's `writers.guardduty` are not changed while stopped.
3. When stopping, apply the security workload root (which deletes the destinations) first and organization-baseline (which stops the policy) after. Before applying security, do the confirmation of decision 5 on the revision with export still enabled (the tree before taking in the stopping change), and confirm that the destinations in the regions in use are `PUBLISHING` and that there are no delivery failures.
4. When restoring, apply organization-baseline (which enables the policy) first and the security workload root (which places the destinations) after. After placing the destinations, do the confirmation of decision 5.

Guaranteed: the number of destination modules matches the value of `guardduty_export_on` (`tests/export.tftest.hcl`). If `guardduty_export_on` is `true`, `guardduty_on` is also `true` (the same). The destinations in security's mock plan are zero in every region in use, or exactly one in every region in use (`PLAN-GDW-01`). While stopped, each region in use has exactly one detector, in the `DISABLED` state (`make setup-organization-baseline-guardduty-member-check`).

Not guaranteed: that the detector IDs are the same as before stopping (the entry point does not compare IDs. It is a fact confirmed by reading. If they changed, fix `writers.guardduty.detectors` with the procedure in the audit-evidence README, fix `guardduty_wiring.source_arns` in `conftest/plan/decl.json` in the same change (`PLAN-GDW-02`), and apply the log-archive workload root before the security workload root). Findings whose delivery to the vault could not be confirmed by the confirmation before stopping (including those waiting for delivery at the time of the confirmation).
<!-- sample:end -->

## Conditions for revisiting

- When the GuardDuty User Guide comes to cover export to a Bucket with an Object Lock default retention (compare Option A again)
- When the shape of replication from the landing Bucket to the vault changes
- When the regions in use change
- When the delegated administrator is moved to an account other than security
- When creation of the destination fails even with the landing Bucket's Bucket Policy in the shape of the official example (audit-evidence/ADR-0102 decision 2). The means to compare again are held by the conditions for revisiting of audit-evidence/ADR-0102
