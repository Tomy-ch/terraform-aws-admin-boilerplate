# audit-evidence runbook

## 1. Overview

CI creates the log-archive account's evidence vault and the Config landing Bucket ([`usecases/audit-evidence/README.md`](../../usecases/audit-evidence/README.md)) by applying the log-archive workload root (`env/log-archive`). A human does three things: confirms the real API responses that Plan and Unit Test cannot see, creates the job that carries versions whose replication from the landing Bucket to the vault failed (4), and creates the job that carries GuardDuty versions that have no replication status (5). The confirmation runs once before and once after the writers (the organization trail and Config) start delivering. Create the job of 4 when the replication failure alarm fires. Create the job of 5 when versions are found that arrived while no replication rule existed, or that have no replication status before a finding account is removed.

| Performed by | Responsibility |
| --- | --- |
| Repository administrator | The confirmation before and after the writers, and recording the results in the Pull Request |
| Holder of the break-glass credentials | Creating the job that carries versions whose replication failed (4), and creating the job that carries GuardDuty versions with no replication status (5) |

Prerequisites:

- The log-archive workload root has been applied
- The local terminal has two profiles of the IAM Identity Center `<project>-read-only` permission set: one for the management account and one for the log-archive account. Create the management account profile in 3.12 of [`organization-baseline.md`](organization-baseline.md). Create the log-archive profile by running `aws configure sso` with the same SSO session as the management account and choosing log-archive as the account and `<project>-read-only` as the role
- The make entry points of this runbook only read, except for creating the jobs of 4 and 5. Each takes a profile (`PROFILE`) and reads the region from the provider region of the log-archive workload root

## 2. Confirmation before the writers

Run this before the changes that enable the organization trail (#473) and each account's Config delivery (#22; the delivery sources are `config_source_envs` in `env/log-archive/main.tf`). Make its result a precondition for starting those changes.

1. With the log-archive profile, check the vault. The entry point prints each of the following as one line, `✅` or `❌`
   - Object Lock is enabled, and the default retention is COMPLIANCE for the number of days in `retention_days` of `env/log-archive/main.tf`
   - The Sid and Effect of the Bucket Policy statements exactly match the statements in `usecases/audit-evidence/internal/archive-bucket/policy.tf` (the Deny on TLS, deletion and retention; the Deny on replication outside the prefix that arrives from the Config landing Bucket; the CloudTrail Allow; and the read Allow for the security investigation role only when the module in `env/log-archive/main.tf` passes a 12-digit ID literal or `local.account_ids["<env>"]` to `audit_reader_account_id`). If `audit_reader_account_id` is absent or the literal `null`, the read statement is not expected. For any other expression (such as a conditional that can become `null` at run time), stop without starting the check. The vault has no Config statement. The statements' Action, Principal and Condition are not inspected (the plan Policy Test inspects them)
   - There is exactly one delivery-gap alarm, it is in ALARM (because the writers have not delivered yet), and its ALARM, OK and INSUFFICIENT_DATA notification targets are all the ops-notification Topic only. Right after apply, it can be INSUFFICIENT_DATA until the first evaluation (one hour); in that case wait and run again
   - There is exactly one access log delivery, and it sends to a Log Group
   - If `config_source_envs` in `env/log-archive/main.tf` is not empty, the following are also printed for the Config landing Bucket (`<project>-log-archive-audit-cfg-<account-id>-<region>-an`) (if it is empty, the landing Bucket is not read)
     - Object Lock is not enabled (Config cannot deliver to a Bucket that has an Object Lock default retention. [audit-evidence/ADR-0106](../../usecases/audit-evidence/docs/adr/0106-config-landing-bucket-and-replication.md))
     - The Sid and Effect of the Bucket Policy statements match the statements in `usecases/audit-evidence/internal/landing/policy.tf`, and there are as many per-source Config statements (`AWSConfigBucketDelivery<account-id>`) as there are entries in `config_source_envs`
     - There is exactly one replication rule, `config-to-vault`; it is Enabled and its destination is the vault
     - There is exactly one replication failure alarm and one replication delay alarm (`<project>-log-archive-audit-cfg-replication-failed` and `-delayed`), and their three notification targets are all the ops-notification Topic only. Their state is not inspected (no metrics are emitted while there is no replication)
   - If `audit_evidence_writers` in `env/log-archive/main.tf` has `guardduty`, the following are also printed for the GuardDuty landing Bucket (`<project>-log-archive-audit-gd-<account-id>-<region>-an`), each line prefixed with `GuardDuty の` (if it does not, one line says this was not checked)
     - Object Lock is not enabled
     - The Sid and Effect of the Bucket Policy statements exactly match, in `usecases/audit-evidence/internal/landing/policy.tf`, the Deny on TLS, writes and deletion, the Deny on the folder-writing role, and the GuardDuty statements
     - The replication rules exactly match one `guardduty-to-vault-<account>` per account (finding account) taken from the list of account IDs the management account shares plus the management account, minus the envs in `guardduty_retired_envs` of `env/log-archive/main.tf`; every rule is Enabled and its destination is the vault. If `guardduty_retired_envs` contains the delegated administrator's env or an env not in the list, stop with 1 before reading the landing Bucket
     - Each finding account's replication failure and delay alarms (`<project>-log-archive-audit-gd-replication-<account>-failed` and `-delayed`) have the same shape as for the Config landing Bucket
     - Every account prefix directly under `AWSLogs/` of the landing Bucket is carried by a replication rule that is Enabled and sends to the vault (findings of an account with no rule can be lost by the landing Bucket's expiration without ever entering the vault. This count does not tell which versions are already gone). Prefixes of accounts of envs in `guardduty_retired_envs` are not counted; their count is printed on a separate line (step 1 of 6 reconciles their versions)
     - For each region in `detectors` of `guardduty`, the folder (`AWSLogs/<delegated-administrator-account>/GuardDuty/<region>/`) exists with 0 bytes. The delegated administrator's account is resolved by looking up the env that `account_id` refers to in the list of account IDs the management account shares (using organization read access and read access to that list)

   ```sh
   make setup-audit-evidence-vault-check PROFILE=<log-archive の read-only の profile>
   ```

2. With the management account profile, check `DescribeKey` on the evidence key. If the credentials are not the organization's management account, stop without checking. It prints that the key of the organization's `<project>-log-archive` account passes when looked up by alias ARN and is refused with `AccessDeniedException` when looked up by key ARN (`kms:RequestAlias` in the Key Policy. [audit-evidence/ADR-0201](../../usecases/audit-evidence/docs/adr/0201-archive-key-cross-account-services.md)). It does not distinguish whether the refusal comes from the Key Policy or from IAM (since the alias ARN passes, it is confirmed that IAM allows `kms:DescribeKey`)

   ```sh
   make setup-audit-evidence-describe-key-check PROFILE=<管理アカウントの read-only の profile>
   ```

Both exit with 0 if everything is `✅`, with 1 if there is a `❌` or the credentials do not fit the prerequisites, and with 2 on an aws failure, an unreadable response, or when the Terraform declaration cannot be read. 12-digit numbers in the output are masked. Copy the `✅` and `❌` lines into the Pull Request that enables the writers. Do not copy the aws failure lines, because the aws error text can contain the SSO session name (the user's name); write only the name of the failed operation in the Pull Request.

## 3. Confirmation after the writers

Run this after the apply that promotes the change enabling the organization trail (#473) to security, once the trail's first object has reached the vault (arrival takes from a few minutes to a dozen or so minutes). If there are Config delivery sources, the first object from each source's Config must also have reached the landing Bucket. With the log-archive profile, the entry point prints each of the following as one line, `✅` or `❌`.

- An object delivered by the organization trail exists under `AWSLogs/<organization-id>/` (the first one in lexicographic key order is read). If there is none, it is `❌` and the object retention line is not printed. If it has not arrived yet, wait and run again
- That object has a retention, its mode is COMPLIANCE, and its expiry is the number of days in `retention_days` of `env/log-archive/main.tf` from the object's creation (difference less than one hour)
- If `config_source_envs` in `env/log-archive/main.tf` is empty, a line that is not `✅` says Config delivery was not checked. Success or failure is decided by the organization trail and alarm lines
- If `config_source_envs` is not empty, the declared delivery sources and the delivery sources of the delivery statements in the Config landing Bucket's Bucket Policy match both as a set of accounts and in the number of statements. Envs are resolved to accounts with the parameter of account IDs that the management account shares with the organization and with the management account's ID. Counted as delivery statements are the statements whose Sid starts with `AWSConfigBucketDelivery`, and, regardless of Sid, the statements that allow object writes (an Action that matches `s3:PutObject`). Each counted statement must have the same account in the Sid suffix, `Resource` and `aws:SourceAccount`, `Effect` Allow, the Config service as its only principal, and `s3:PutObject` as its only Action. If they do not match, it is `❌` and the per-source lines are not printed. A delivery source with no delivery statement is printed by env name; statements for accounts not in the declaration and statements of a different shape are printed as counts
- For each delivery-source env, an object delivered by Config (a file under a `ConfigHistory` or `ConfigSnapshot` level, below the region, year, month and day levels of the key) exists under `AWSLogs/<that-account>/Config/` of the landing Bucket. All region levels are walked and the first one found is read. Files Config places to check write access are not counted. If there is none, it is `❌`, the remaining lines for that env are not printed, and other envs continue. Config history arrives every six hours and only for resource types that changed, so if it has not arrived yet, wait and run again
- For that object, a replica exists at the same key in the vault, has a retention, its mode is COMPLIANCE, and its expiry is at least the number of days in `retention_days` from the creation in the landing Bucket (a shortfall of less than one hour is allowed). If there is no replica, wait until replication completes and run again (usually within 15 minutes). How many minutes after the creation in the landing Bucket the retention starts is printed as a record line, not a check line (the verification of [audit-evidence/ADR-0106](../../usecases/audit-evidence/docs/adr/0106-config-landing-bucket-and-replication.md))
- Likewise, if `config_source_envs` is not empty, there is exactly one replication failure alarm and one replication delay alarm (`<project>-log-archive-audit-cfg-replication-failed` and `-delayed`), and neither is in ALARM. The alarms read missing data as the previous state, and no failure metrics are emitted while there are no replication failures, so INSUFFICIENT_DATA also passes. This line only inspects that they are not in ALARM now. INSUFFICIENT_DATA does not distinguish between no failures and no metrics being emitted (that metrics are emitted is listed by [usecases/audit-evidence/README.md](../../usecases/audit-evidence/README.md) as a "failure mode that mock cannot detect"). Even after returning from ALARM to OK, `FAILED` versions remain (section 4), so the absence of past failures is not inspected either. The replica line reads only one object per delivery source, so if a replication failure of another object remains in ALARM, this line finds it
- There is exactly one delivery-gap alarm, it is OK, and its ALARM, OK and INSUFFICIENT_DATA notification targets are all the ops-notification Topic only. The alarm is evaluated every hour, so it can remain in ALARM until an hourly evaluation has passed after the first delivery. In that case wait and run again

```sh
make setup-audit-evidence-writer-check PROFILE=<log-archive の read-only の profile>
```

If `SINCE` is not passed, the Config lines only inspect that an object exists, not when it was delivered (the lines say so). To confirm deliveries after adding a delivery source or widening a policy, pass that time in UTC. The Config lines then require an object whose `LastModified` is at or after that time. Only objects whose key day level is on or after the day before the UTC day of `SINCE` are read. The organization trail lines do not change. If there are zero declared delivery sources, `SINCE` is not used.

```sh
make setup-audit-evidence-writer-check PROFILE=<log-archive の read-only の profile> SINCE=2026-12-07T15:00:00Z
```

The lines show env names, counts, the passed `SINCE` time, the retention days and the retention start offset; they do not show account IDs, object keys or Bucket names. aws failure lines show only the error code and the operation name. When there are declared delivery sources and the mapping table could be read, if the credentials' account is not the log-archive account in the mapping table, it stops with 1 before reading the landing Bucket. With credentials of another account, it usually stops before that with 2 because the vault is not found. This entry point does not guarantee the following.

- It reads one object per delivery source. It does not inspect per-region delivery or that delivery continues afterwards
- It does not inspect conditions of the delivery statements other than `aws:SourceAccount` (`s3:x-amz-acl`). It does not inspect statements of the landing Bucket that are not per delivery source (the confirmation before the writers inspects their Sid and Effect. The whole statements are pinned on the declaration side by the Unit Test in `usecases/audit-evidence/internal/landing/tests/`)
- Objects whose key day level is older than the day before `SINCE` are not counted, even if their `LastModified` is at or after `SINCE`
- When there are zero declared delivery sources, the landing Bucket and its Bucket Policy are not read even if they remain
- It does not tell apart an environment of the same name in another organization

The exit codes, the masking of 12-digit numbers and how to copy the results are the same as in section 2. Copy the results into the issue that enabled the organization trail, and also copy the per-delivery-source Config lines and the retention start line into the issue that enabled Config delivery (#22).

## 4. Carry versions whose replication failed to the vault

Run this when the replication failure alarm (`<project>-log-archive-audit-cfg-replication-failed`) notifies ALARM. Versions whose replication status is `FAILED` are not resent automatically and the landing Bucket's lifecycle does not expire them either, so they remain in the landing Bucket until a job is created. The alarm returning to OK does not mean the `FAILED` versions are gone ([audit-evidence/ADR-0106](../../usecases/audit-evidence/docs/adr/0106-config-landing-bucket-and-replication.md) decisions 7 and 8).

Creating the job requires `s3:CreateJob` in the log-archive account and `iam:PassRole` on the Batch Replication role (`<project>-log-archive-audit-cfg-batch-replication`). The Identity Center permission sets that enter member accounts do not have these, so use a profile for a session of the log-archive break-glass role. The SCP `protect-log-vault` does not deny these two (it denies only `iam:PassRole` on the replication rule's role).

1. Confirm that the change fixing the cause of the failure (the key's Key Policy, the replication role's permissions, a Deny in the vault's Bucket Policy, and so on) has been promoted. A job created while the cause remains fails again on the same versions
2. Create the job with the profile of the log-archive break-glass role. Place the profile in the form of step 4 of 3.10 in [`organization-baseline.md`](organization-baseline.md). Since the landing Bucket's name contains the credentials' account ID, the entry point confirms that its replication rule can be read as sending to the vault and that the Batch Replication role exists, then shows the job it will create, accepts the typed project name, creates the job, and prints the job ID and status. It does not read whether `FAILED` versions exist, so do not run it when the alarm has not fired

   ```sh
   make setup-audit-evidence-config-replication-retry PROFILE=<log-archive の break-glass の role の profile>
   ```

   The job uses a manifest that S3 generates targeting versions whose replication status is `FAILED`, and carries the versions according to the replication rule (`S3ReplicateObject`). The manifest and the completion report are not saved. It starts without waiting for confirmation
3. With the log-archive read-only profile, confirm that the latest job this entry point created within 90 days is `Complete`, has no failed tasks, and has one or more tasks (versions were carried). Jobs are identified by a Description that contains the replication rule ID and the landing Bucket's name; jobs whose Description does not contain the landing Bucket's name are not counted. Read such a job by the job ID printed when it was created. Until it becomes `Complete`, wait and run again. It also prints the total, succeeded and failed task counts

   ```sh
   make setup-audit-evidence-config-replication-retry-check PROFILE=<log-archive の read-only の profile>
   ```

4. Record the creation date, the job ID, and the `✅` and `❌` lines and counts of 3 in an issue or Pull Request. As a use of break-glass, keep it together with the output of step 5 of 3.6 in [`organization-baseline.md`](organization-baseline.md)

The job does not save a completion report, so per-version failure reasons are not kept. If there are failed tasks, look for the cause in CloudTrail and the replication metrics, fix it, and redo from 2. 12-digit digit sequences in the job ID can be masked in the output.

A replication failure of the GuardDuty landing Bucket (alarm `<project>-log-archive-audit-gd-replication-<account>-failed`) follows the same procedure. The Batch Replication role is `<project>-log-archive-audit-gd-batch-replication`, the replication rules are `guardduty-to-vault-<account>` per finding account (excluding envs in `guardduty_retired_envs`), and the entry points are the following two.

```sh
make setup-audit-evidence-guardduty-replication-retry PROFILE=<log-archive の break-glass の role の profile>
make setup-audit-evidence-guardduty-replication-retry-check PROFILE=<log-archive の read-only の profile>
```

## 5. Carry GuardDuty versions that arrived while no replication rule existed to the vault

Finding versions that arrived in the GuardDuty landing Bucket while no replication rule carried their prefix have no replication status. Unlike versions whose replication status is `PENDING` or `FAILED`, expiration and deletion by the landing Bucket's lifecycle are not held for them, so they can disappear before being carried ([audit-evidence/ADR-0106](../../usecases/audit-evidence/docs/adr/0106-config-landing-bucket-and-replication.md) decisions 5 and 8). When the check of 2 counts prefixes with no rule, run this after promoting the change that adds that account's rule to log-archive. The permissions and profile are the same as in 4.

1. Confirm with the check of 2 (zero prefixes with no rule) that the change adding that account's replication rule has been promoted to log-archive. Versions that match no rule do not enter the job's manifest
2. Create the job with the profile of the log-archive break-glass role. The entry point confirms that the credentials are a session of the log-archive `<project>-break-glass` role and performs the same checks as 2 of 4. It then enumerates to the end, current and noncurrent, the versions under each finding account's replication rule prefix (`AWSLogs/<account>/GuardDuty/`), including 0-byte versions (including the delegated administrator's folder), and prints per version the key (with the account replaced by the env), version ID, whether current or noncurrent, size and replication status. Delete markers and keys that match no rule's prefix (exactly `AWSLogs/`, or the prefix of a removed env's account) are not enumerated. If the enumeration or the status read fails, or there are no versions without replication status (candidates), it ends without creating a job. If there are candidates, it shows the job it will create, accepts the typed project name, writes the candidates' keys and version IDs to `tmp/setup/<landing-bucket-name>-backfill-candidates.json`, and then creates the job. If it cannot write them, it does not create the job

   ```sh
   make setup-audit-evidence-guardduty-replication-backfill PROFILE=<log-archive の break-glass の role の profile>
   ```

   The job uses a manifest that S3 generates targeting versions with no replication status (`NONE`), and carries the versions according to the replication rule. It is distinguished from the job that retries FAILED versions (4) by its Description
3. In the same checkout as 2, confirm with the log-archive read-only profile. Confirm that the job from the same invocation as the record kept in 2 (its Description has the invocation identifier) is `Complete`, has no failed tasks and has succeeded tasks, and that for each key and version ID pair among the candidates kept in 2, the replication status of that version in the landing Bucket is `COMPLETED` and the version with the same key and version ID in the vault is a replica with an Object Lock retention. Pairs that could not be confirmed, including pairs whose version cannot be read, are printed as `❌` lines, along with their count. The mode and expiry of each pair are also printed

   ```sh
   make setup-audit-evidence-guardduty-replication-backfill-check PROFILE=<log-archive の read-only の profile>
   ```

4. Record the list of versions printed in 2 and the `✅` and `❌` lines of 3 in an issue or Pull Request. The lines of the list of 2 whose replication status is `NONE` are the candidates, and 3 prints one `✅` or `❌` per pair. 0-byte versions are reconciled as one pair each like other versions, whether current or noncurrent. For the result of a noncurrent version, use the line of the key and version ID of the version that was noncurrent in 2. Versions that disappeared before 2 appear in neither entry point. Record versions known to have disappeared as such

## 6. Remove a GuardDuty finding account

When removing an env from the accounts GuardDuty findings belong to ([deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 15), add the env to `guardduty_retired_envs` of the two log-archive roots, in the order workload root (`env/log-archive/main.tf`), then identity root (`env/log-archive/identity/main.tf`). The identity root's list must be a subset of the workload root's list, and the delegated administrator's env (security) cannot be placed in either (`RT303` of `make root-check`). This list is neither an entry point for stopping the audit of an active member nor one for removing an account from the organization.

If versions with no replication status (including 0-byte versions) exist under the prefix of the removed env's account, recover and reconcile them before removing, in the order `setup-audit-evidence-guardduty-retire-drain-check`, `setup-audit-evidence-guardduty-replication-backfill`, `setup-audit-evidence-guardduty-replication-backfill-check`, `setup-audit-evidence-guardduty-retire-drain-check` (with the same `ENV`). The second and third are steps 2 and 3 of 5, and run while the removed env's replication rule still exists. Run the third only when the second created a job in this round (running the third when the second ended with zero candidates without creating a job reconciles the previous round's record left in the same checkout). If the second ends with zero candidates and the versions that had no status in the first are no longer visible, record those versions as ones whose recovery could not be confirmed. Keep the third's result for all candidates; if any candidate under the prefix of the removed env's account could not be confirmed, do not proceed regardless of the result of the final check.

Keep the mapping between the removed env and its ID in the list of account IDs the management account shares at the same value until the promotion of step 4 is done. Deleting the key, or assigning another ID to the same env, makes both roots unable to reference the old ID's resources and permissions (both roots stop at plan if an env in `guardduty_retired_envs` is not in the list).

1. After confirming that the removed env will no longer be a source of findings, with the log-archive read-only profile, read to the end the current and noncurrent versions under that env's account prefix (`AWSLogs/<account>/GuardDuty/`) of the landing Bucket, including 0-byte versions, and confirm that every version's replication status is `COMPLETED` and that the vault has a replica with the same key and version ID, with the vault's default retention mode (`COMPLIANCE`) and an expiry later than the time read after the last vault read. Versions that cannot be reconciled are printed as per-version lines and as counts per status (`PENDING`, `FAILED`, no status, other status, replica cannot be reconciled). For `PENDING`, wait and run again; for `FAILED`, carry them with the GuardDuty entry point of 4, and for no status, with 5, then run again. Do not proceed until it is `✅`

   ```sh
   make setup-audit-evidence-guardduty-retire-drain-check PROFILE=<log-archive の read-only の profile> ENV=<外す env>
   ```

2. Promote to log-archive the change that adds the env to `guardduty_retired_envs` in `env/log-archive/main.tf` and sets `log-archive-workload` of `audit_evidence_guardduty_findings.shared.retired_envs` in `conftest/plan/decl.json` to the same value (the Unit Test in `env/log-archive/tests/` checks that the two have the same value). The workload root's replication rule, the replication role's destination, the vault and key permissions, and that env's two alarms disappear. The identity root and the shared list are not changed, so the old ID's permissions remain for plan's refresh, apply's deletion, and reruns after a failure
3. After the promotion's apply, with the log-archive read-only profile, confirm that the env's replication failure and delay alarms (the two full names `<project>-log-archive-audit-gd-replication-<account>-failed` and `-delayed`) do not exist, and that the replication rules and alarms of the remaining finding accounts exactly match the mapping table minus `guardduty_retired_envs`. All alarms of all three types, metric, composite and log, are read by the name prefix (`<project>-log-archive-audit-gd-replication-`), and it also inspects that the two names of the removed env are in none of the types, that there are no other alarms, including alarms of previously removed envs and alarms that are not metric alarms, and that each alarm watches the replication metrics of that account's rule (`RuleId`, `SourceBucket` and `DestinationBucket` of `AWS/S3`). It also confirms that every prefix under `AWSLogs/` of the landing Bucket other than the removed env's is carried by a replication rule. If `guardduty_retired_envs` has no env, it stops with 1 without checking. Record the result lines in the promotion's Pull Request, together with the removed env and the applied revision. Do not proceed until it is `✅`

   ```sh
   make setup-audit-evidence-guardduty-retire-removal-check PROFILE=<log-archive の read-only の profile> ENV=<外した env>
   ```

4. In a separate change, add the same env to `guardduty_retired_envs` in `env/log-archive/identity/main.tf` and promote it to the log-archive identity root. Only now does the vault prefix of the old ID (`AWSLogs/<account>/GuardDuty/*`) disappear from the GuardDuty boundary that deployment-identity builds

The set of accounts GuardDuty findings belong to is limited to 16, including the delegated administrator (`audit_evidence_sources.guardduty_finding_account_ids` of deployment-identity). The count is taken over the identity root's set, so even after steps 2 and 3, the removed env's ID counts as one until the promotion of step 4 is done. When the set has 16 entries, add a new finding account only after the promotion of step 4 for the removed env is done. Adding it before step 4 makes the identity root's set 17 entries and stops at plan. Needing 17 or more requires revisiting the length of the boundary and the audit-evidence policy (deployment-identity/ADR-0201 decision 21).

To return a removed env to the finding accounts, use the reverse order. First remove the env from the identity root's `guardduty_retired_envs` and promote, then remove it from the workload root's list and the value in `conftest/plan/decl.json` and promote. Do not change the mapping in the shared list until it has been removed from both lists.
