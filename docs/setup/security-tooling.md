# security-tooling runbook

## 1. Overview

A person confirms the path that delivers GuardDuty findings in the security account to the `ops-notification` Slack channel ([`usecases/security-tooling/README.md`](../../usecases/security-tooling/README.md), [security-tooling/ADR-0103](../../usecases/security-tooling/docs/adr/0103-guardduty-finding-notification.md)). The rule, dead-letter queue, key, and alarms are created when CI applies the security workload root. What a person does is the confirmation after the apply, the monthly delivery confirmation, and the reading when a notification did not arrive.

| Performed by | Responsibility |
| --- | --- |
| A person who can read the security account (the `read_only` permission set) | Confirming the artifacts (3.1) |
| A person who can use break-glass | Confirming delivery with a sample finding (3.2) |
| A person who holds the `terraform_plan` permission set | Reading the dead-letter queue messages (3.3) |
| A person who can read the security account and a person who can read the log-archive account | Confirming the state of the finding export destination and the objects in the vault (3.6) |
| A person who can use security break-glass and a person who can read the management account | Adding existing member accounts as Macie members (3.7) |
| A person who can read the security account | Confirming the Macie session, organization configuration, member state, and automated sensitive data discovery (3.8) |
| A person who can use break-glass | Confirming that the usage alarm reaches Slack (3.9) |
| A person who can read the security account | Confirming the IAM Access Analyzer organization external access analyzer (3.10) |
| A person who can read the security account and a person who can read billing | Confirming the Security Hub CSPM cost (3.11) |

The make entry points in this runbook read the region from the provider region of the security workload root (`env/security`). The notification path exists only in that one region. Findings in other regions are not notified.

## 2. State after setup

- In the security provider region, the rule `<project>-security-sec-guardduty` exists, along with its dead-letter queue, key, and four delivery alarms
- Creating a sample finding delivers one message to the security Slack channel
- In the organization used to develop this repository, the line above does not hold while the enablement policy stops GuardDuty (3.2) <!-- sample:line -->
- None of the delivery alarms is in ALARM
- The finding export destination in each used region can export to the GuardDuty receiving Bucket (`PUBLISHING`)
- In the organization used to develop this repository, the line above does not hold while the enablement policy stops GuardDuty (3.6) <!-- sample:line -->
- In each used region, the security Macie session is `ENABLED`, the delegated administrator's organization configuration `autoEnable` is `true`, the accounts other than security in the shared account ID list are `Enabled` as Macie members, the automated sensitive data discovery `status` is `ENABLED`, and automatic enablement for members (`autoEnableOrganizationMembers`) is `ALL` (3.7, 3.8)
- In each used region, exactly one IAM Access Analyzer analyzer of type `ORGANIZATION` exists, with the declared name `<project>-organization-external`, and its status is `ACTIVE` (3.10)

## 3. Procedure

### 3.1 Confirm the artifacts

Do this after the security workload root is applied, and when you suspect notifications are not arriving. It only reads.

```sh
make setup-security-tooling-notification-check PROFILE=<security の profile>
```

- The dead-letter queue exists, is encrypted with the key `alias/<project>-security-sec-guardduty-dlq`, and that alias points to an enabled customer managed key
- The rule exists ENABLED on the default event bus, its event pattern is all GuardDuty findings, its target is one `ops-notification` Topic in the same account and region as the queue, with no role and no event transformation, and its dead-letter queue is that queue
- The four delivery alarms (`-failed`, `-dlq-sent`, `-dlq-failed`, `-success-rate`) exist, each watches this rule's metric (for `-success-rate`, the expression and the metrics its variables point to as well), each ALARM, OK, and INSUFFICIENT_DATA action is exactly that one Topic, actions are enabled, and none is in ALARM

Not checked: the contents of the key's Key Policy and the queue policy (whether EventBridge can actually write), alarm thresholds, periods, and statistics, and delivery beyond the Topic. When the dead-letter queue is absent, it compares the target and the alarm destinations by name only, and prints on that line that account and region were not confirmed (the absent queue itself is `❌`).

If anything differs, it prints `❌` and ends NG. It prints two things that do not count toward pass or fail.

- The number of messages in the dead-letter queue. If it is not 0, read them in 3.3
- The names of the rule's metrics present in CloudWatch. Compare their spelling with the names the alarms watch (`FailedInvocations`, `InvocationsSentToDlq`, `InvocationsFailedToBeSentToDlq`, `SuccessfulInvocationAttempts`, `InvocationAttempts`). A metric does not appear in the list until it has a value, so `InvocationsSentToDlq` and `InvocationsFailedToBeSentToDlq` do not appear until an event fails delivery. If a name an alarm watches is not in the list and a name that differs only in spelling appears (for example `…ToDLQ`), that alarm is likely not watching the real metric. Fix the alarm's metric name in a Pull Request. That change fixes both the metric name in Terraform and the name this entry point holds (`findingCountMetrics` in `scripts/aws/setup/sectool.go`)

### 3.2 Confirm delivery with a sample finding

Do this once right after setting up the path, and in the monthly break-glass test ([`organization-baseline.md`](organization-baseline.md) 3.6, step 4). The only principal that can create a sample finding in the security account is the break-glass role. Record the date of use and the purpose.

In the organization used to develop this repository, do not do this while the enablement policy stops GuardDuty. Do it in the first monthly test after enabling it again ([security-tooling/ADR-0103](../../usecases/security-tooling/docs/adr/0103-guardduty-finding-notification.md) decision 7). <!-- sample:line -->

```sh
make setup-security-tooling-sample-findings PROFILE=<security の break-glass の role の profile>
```

- The profile has the break-glass user's profile as `source_profile` and the security account's break-glass role as `role_arn` (the same shape as `organization-baseline.md` 3.10, step 4)
- If the credentials' account is not the ACTIVE `<project>-security`, the entry point stops without creating anything. It prints the principal name and the tail of the account ID, asks for the project name, and then creates a sample in the provider region's detector, naming exactly one type
- Do not use "Generate sample findings" in the console. It creates sample findings of every type, and all of them are notified
- Watch for one finding notification to arrive in the security Slack channel. If none arrives, do 3.1 and read the alarms and the number of dead-letter queue messages
- The entry point confirms only that the create request succeeded. A person confirms arrival in Slack
- The entry point does not confirm that the credentials' role is the break-glass role. A person looks at the printed principal name before typing the input

### 3.3 Read the dead-letter queue messages

Do this when the alarm `<project>-security-sec-guardduty-dlq-sent` fires, and when 3.1 reports a non-zero message count. Messages disappear after the 14-day retention passes.

```sh
make setup-security-tooling-dlq-read PROFILE=<security の terraform_plan の permission set の profile>
```

- Only the role of the permission set that `env/security` passed to `dlq_reader_permission_set_name` (`<project>-terraform-plan`) can read. The key's Key Policy allows decryption via SQS to that role only. Create the profile with the temporary profile procedure in `organization-baseline.md` 3.12, and delete it after reading
- The entry point prints the message count, and if it is 0, ends without receiving. If it cannot read the number of receivable messages (`ApproximateNumberOfMessages`), it ends in failure without receiving. If it is not 0, it asks for the project name and then receives up to 10 messages
- **Do not delete.** A received message is hidden from other receives for the visibility timeout (30 seconds). If you run it again right away, hidden messages are not printed
- It prints the time the message entered the queue, the failure reason EventBridge attached (`ERROR_CODE`, `ERROR_MESSAGE`, and so on), and the finding ID, type, and event time. Values taken from a message have non-printable characters replaced with spaces, 12-digit numbers masked, and are cut at 300 characters. It does not print the whole finding body. The finding itself remains in GuardDuty for 90 days
- There is no redrive path. After fixing the path, read the missed period from the message times, and look at the findings of that period in the GuardDuty console

### 3.4 Confirm the Config aggregator

Do this after the apply that places the aggregator in the security workload root, and when you suspect data is not being aggregated. It only reads.

```sh
make setup-security-tooling-aggregator-check PROFILE=<security の profile>
```

- If the credentials are not for the ACTIVE `<project>-security`, it stops without reading the aggregator
- In the provider region, exactly one aggregator `<project>-organization` exists, and no other aggregator exists
- Its source is a single organization source, aggregates all regions, and the role passed to Config is this account's `<project>-security-sec-config-org` (the whole ARN is compared)
- At least one source status row exists, and every row is `SUCCEEDED`. A row that is not successful prints its region, state, and error code. A value that is not a word of 1 to 64 letters and underscores, or not in the shape of a region name, is replaced with a marker instead of being printed
- For each account of the envs that place Config recording (the `account-baseline` declaration), at least one resource is aggregated. The expected envs and regions are derived from the `account-baseline` declaration (the regions are the used regions: each env root's provider region and us-east-1; if they differ by env or a root's provider region cannot be read, it ends with 2 without reading the aggregator), and each env's account ID is looked up in the mapping table the organization shares. If an env that places recording is missing from the mapping table, the mapping table has an env not in the declaration, or two envs resolve to the same account, it ends with 2 without reading the aggregator
- The declared accounts that have data also appear in the per-account counts
- No data exists for accounts outside the declaration

If anything differs, it prints `❌` and ends NG. It prints three things that do not count toward pass or fail.

- The number of status rows per source type (`ORGANIZATION`, `ACCOUNT`). AWS decides the row granularity
- The number of account x region pairs whose resource count is positive. Missing pairs are not used for pass or fail (how AWS returns a region with zero resources has not been confirmed)
- Accounts that have data in regions outside the declaration

Not checked: the role's trust and the contents of its inline policy (the Policy Test checks them in plan), the contents and freshness of the aggregated configuration, compliance state, and per-region recording state (the `account-baseline` confirmation checks it). It does not print account IDs.

Right after placing the aggregator, data may not be aggregated yet. On `❌`, wait and run it again, and if it is still `❌`, see the failure table in [`usecases/security-tooling/README.md`](../../usecases/security-tooling/README.md). If the role stays invalid for more than 7 days, Config deletes the organization's data.

### 3.5 Stop GuardDuty and Security Hub outside the used regions

Do this exactly once, after the promotion apply of the change (#1024) that narrows the GuardDuty, Inspector, and Security Hub delegated administrator designations to the used regions (the provider region and us-east-1; repository-wide/ADR-0209 decisions 1 and 8). The security account's detectors and hubs remain even in regions whose designation was removed, so a person stops them. Do this before the promotion of the following two changes. Once either is attached to the Security OU, it also applies to the break-glass role.

- The change that extends `deny-detection-stop` to the Security OU (it denies operations that stop GuardDuty and Security Hub; security-tooling/ADR-0201)
- The change that extends the denial of requests outside the used regions to the Security OU (it denies even reads in those regions; organization-baseline/ADR-0101 decision 12)

After these two are in, the entry points in this section stop as follows.

- `deny-detection-stop` denies the detector deletion and the Security Hub disablement of the stopping entry point (`retired-regions-disable`)
- The denial of requests outside the used regions denies the reads (`retired-regions-check` and the re-read in the stopping entry point)

Because this uses the break-glass role, record the date of use and the purpose.

```sh
make setup-security-tooling-retired-regions-disable PROFILE=<security の break-glass の role の profile>
```

- If the credentials' account is not the ACTIVE `<project>-security`, the entry point stops without reading anything. It does not confirm that the credentials' role is the break-glass role. A person looks at the printed principal name before typing the input
- For each region outside the used regions (the default regions of `modules/default-regions` minus the provider region and us-east-1), it reads and prints the detector, its finding count, and whether Security Hub is enabled. If any of these cannot be read, it stops without writing anything. If no detector and no hub exist anywhere, it passes without any input or write
- After asking for the project name, it re-reads a detector's finding count right before deleting it, and deletes it only when the count is 0 (findings and settings cannot be restored; GuardDuty User Guide). It disables enabled hubs. **It deletes only detectors that had 0 findings before the confirmation; if the re-read shows 1 or more, or the re-read fails, it does not delete and prints `❌`.** A detector that had findings before the confirmation is not deleted even if it later reads 0. Read those findings in the GuardDuty console, then decide whether to delete. Findings that appear between the re-read and the deletion cannot be prevented
- A region where a write is denied prints `❌`, and it moves on to other regions. At the end, it re-reads the stopped regions and prints `❌` for anything that remains. You may run it again until everything is `✅`
- **When a detector with findings remains as `❌`.** The entry point does not delete that detector, so 3.5 is not finished. The owner reads the findings in that region's GuardDuty console. Outside the used regions there should be no resources or activity, so the findings are either sample findings or traces of activity outside the used regions. If they are traces of activity, treat them as an incident before deleting, and export and keep the findings (deletion cannot be undone). Once you decide there is no need to keep them, disable GuardDuty from Settings in that region's console (the entry point does not delete a detector with findings, so only this step is done by a person in the console). Then confirm with the read-only entry point that it is `✅`
- To look at the state by reading only, use the following entry point

```sh
make setup-security-tooling-retired-regions-check PROFILE=<security の profile>
```

### 3.6 Confirm the GuardDuty finding export destination

Do this with the security account's credentials after the promotion apply that sets the finding export destination on the security workload root, and before alarms or audits (security-tooling/ADR-0104). Before setting the export destination, confirm with the log-archive read-only profile that the GuardDuty receiving Bucket and folders exist in the log-archive workload root (both are readable, not 404). Also read that the receiving Bucket's Bucket Policy (`aws s3api get-bucket-policy`) has the two GuardDuty Allow statements `AWSGuardDutyGetBucketLocation` and `AWSGuardDutyWrite`, that the Resource of `AWSGuardDutyGetBucketLocation` is the receiving Bucket's ARN and the Resource of `AWSGuardDutyWrite` is that ARN with `/*` appended, and that the filter prefix of the replication rule (`aws s3api get-bucket-replication`) is `AWSLogs/<security-account>/GuardDuty/` (audit-evidence/ADR-0102 decision 2, ADR-0106 decision 3). After retrying the creation of the export destination, whether or not it succeeded, record with the log-archive read-only profile the number of versions (`aws s3api list-object-versions`) of the object whose key is exactly `AWSLogs/` in the receiving Bucket, and the size of each version. If there are no versions, record 0 (the verification method of audit-evidence/ADR-0106).

In the organization used to develop this repository, do not place the export destination while the enablement policy stops GuardDuty. `export-check` makes the absence of an export destination in every used region its condition for `✅`. The order for restoring it is owned by "How this repository operates" in [security-tooling/ADR-0104](../../usecases/security-tooling/docs/adr/0104-guardduty-finding-export.md). <!-- sample:line -->

```sh
aws s3api head-object --profile <log-archive の read-only の profile> --bucket <project>-log-archive-audit-gd-<log-archive のアカウント>-<region>-an --key AWSLogs/<security のアカウント>/GuardDuty/<region>/
aws s3api head-object --profile <log-archive の read-only の profile> --bucket <project>-log-archive-audit-gd-<log-archive のアカウント>-<region>-an --key AWSLogs/<security のアカウント>/GuardDuty/us-east-1/
```

```sh
make setup-security-tooling-export-check PROFILE=<security の profile>
```

- If the credentials' account is not the ACTIVE `<project>-security`, the entry point stops without reading anything
- It reads the log-archive account ID from the organization read and the account ID list the management account shares, and builds the GuardDuty receiving Bucket's ARN (`<project>-log-archive-audit-gd-<log-archive-account>-<provider-region>-an`). If log-archive is not in the list, it stops without reading the export destination
- For each used region (the provider region and us-east-1), it reads that exactly one detector and exactly one export destination exist, that the export destination's status is `PUBLISHING`, and that its destination matches the receiving Bucket's ARN. A region that does not match is `❌`, and it prints the destination, the status, and the time exporting stopped working
- A status of `PUBLISHING` does not mean objects reached the vault. After a finding created or updated after the time the export destination was placed (or recreated) appears, a person reads, with the log-archive account's credentials, that the GuardDuty receiving Bucket's access log (Log Group `<project>-log-archive-audit-access-log`) shows the GuardDuty principal's `REST.PUT.OBJECT` with 200, and that a replica with the same key as that request, created after the time of that request, exists in the vault (`ReplicationStatus` of `aws s3api head-object` is `REPLICA`, and `LastModified` is after the request time). If multiple versions of the same key exist and you cannot match this request to a version, treat delivery as unconfirmed. Objects older than that are not evidence of delivery from the current export destination. While there are no findings there are no objects either, so record delivery as unconfirmed (do not create a sample finding, because it cannot be deleted during the vault's default retention)
- When the status is `UNABLE_TO_PUBLISH_FIX_DESTINATION_PROPERTY`, read the status of the GuardDuty principal's requests in the GuardDuty receiving Bucket's access log, and confirm whether that region's detector ARN is in the receiving Bucket's Bucket Policy and the trail key's Key Policy (log-archive's `writers.guardduty`). Do not change the vault's Bucket Policy
- If an object exists in the receiving Bucket but no replica exists in the vault, read the replication status of the receiving Bucket's object (`ReplicationStatus` of `aws s3api head-object`). If it is `PENDING`, wait for replication (usually within 15 minutes). If it is `FAILED`, replication failed; carry it with `make setup-audit-evidence-guardduty-replication-retry` ([audit-evidence runbook](audit-evidence.md) section 4)

### 3.7 Add existing member accounts as Macie members

Do this once, after the promotion apply that sets Macie on the security workload root (security-tooling/ADR-0403). The organization configuration `autoEnable` enables only accounts that newly join the organization, and does not make existing accounts members (Macie User Guide). Terraform does not own the members ([security-tooling README](../../usecases/security-tooling/README.md#why-macie-members-are-added-through-an-entry-point)).

Prerequisites:

- In the management account's identity root, security is designated as the Macie delegated administrator in each used region, and that promotion apply has finished
- The promotion apply of the security workload root that imports the Macie organization configuration and session has finished (the entry point reads that the organization configuration `autoEnable` is `true` in each used region, and otherwise stops without writing)

```sh
make setup-security-tooling-macie-members PROFILE=<security の break-glass の role の profile> ORG_PROFILE=<管理アカウントの profile>
```

- If the account of the `PROFILE` credentials is not the ACTIVE `<project>-security`, the entry point stops without reading anything. It prints the principal and the account. It also stops if the credentials' account ID differs from the security ID in the shared account ID list
- It stops if the `ORG_PROFILE` credentials are not those of the organization's management account, or if the partition is not `aws`
- The targets to add are the pairs of every account other than security in the account ID list the management account shares, and the used regions read from the declaration of the Macie module in `usecases/security-tooling`. Neither targets nor regions are accepted as input
- Emails are read from the organization's account list with the management account's credentials. It stops if a target is not in the list, its name is not `<project>-<env>`, it is not ACTIVE, or it has no email. Emails are never shown on screen or in arguments; they are passed to aws through a temporary file only the owner can read, which is deleted after the invocation
- For each region, it reads that the Macie delegated administrator is exactly the ENABLED security (with the management account's credentials), that the security Macie session is `ENABLED`, and that the organization configuration `autoEnable` is `true`. If anything is broken or cannot be read, it stops without writing
- It reads the member list (including relationships that ended) and prints `済み` (`Enabled`) or `足す` (not in the list) for each pair. If an expected target is in any other state (`Paused`, `Removed`, `Invited`, and so on), or an account outside the declaration is in a state other than an ended relationship (`Removed`, `Resigned`, `EmailVerificationFailed`), it prints `❌` and stops without writing anything. Accounts outside the declaration whose relationship ended are printed on a `判定しない:` line. Read that state, then decide what to do
- If everything is `Enabled`, it ends with `✅` without writing anything. If there is something to add, after accepting the typed project name, it adds only the `足す` pairs with `CreateMember` (it does not invite). This is the only write operation
- After adding, it re-reads every pair and prints `❌` for any pair that is not `Enabled`
- If it fails partway, it stops there and prints the pairs added and the `残り:` pairs. Running it again restarts from the reads, and the added pairs become `済み`
- There is no entry point that removes added members. `deny-detection-stop` denies `DisassociateMember` and `DeleteMember` (security-tooling/ADR-0201)

### 3.8 Confirm Macie

Do this with the security account's credentials after 3.7 and before audits (security-tooling/ADR-0403). It only reads.

```sh
make setup-security-tooling-macie-check PROFILE=<security の profile>
```

- If the credentials' account is not the ACTIVE `<project>-security`, the entry point stops without reading anything
- From the organization read and the account ID list the management account shares, it expects the accounts other than security as Macie members. If the credentials' account ID differs from the security ID in the list, it stops without reading Macie. If the list has no account other than security, it stops without reading Macie
- The used regions (the provider region and us-east-1) are read from the declaration of the Macie module in `usecases/security-tooling`. If the declaration cannot be read, it stops without reading Macie
- For each used region, it reads that the security Macie session is `ENABLED`, that the organization configuration `autoEnable` is `true`, and that each expected member's relationship status is `Enabled`. Items that do not match and items that could not be read are `❌`, and it moves on to other items and regions. A member line's `❌` is accompanied by the 3.7 entry point
- For each used region, it also reads that the automated sensitive data discovery `status` is `ENABLED` and that automatic enablement for members (`autoEnableOrganizationMembers`) is `ALL` (security-tooling/ADR-0403 decision 8). While it is `ALL`, the per-member state cannot be changed, so this line confirms that it is enabled down to the members. Values that do not match and settings that could not be read are `❌`

### 3.9 Confirm that the usage alarm reaches Slack

Do this once after placing the security workload root, with the credentials of the security account's break-glass role (security-tooling/ADR-0102, the promotion condition of ADR-0001 decision 6). Record the date of use and the purpose.

```sh
make setup-security-tooling-alarm-notify PROFILE=<security の break-glass の role の profile>
```

- The profile has the same shape as in 3.2. The entry point does not confirm that the credentials' role is the break-glass role. A person looks at the printed principal name before typing the input
- The alarm name is built from the Log Group name in `usecases/security-tooling` and the metric filter kinds in `internal/trail-log-group` (the keys of `patterns` in `locals`). If the name wiring (the name passed to the module, the `for_each` and names of the metric filters and alarms) is not in the decided shape, it stops without reading the CloudWatch alarm and without changing its state. The default is the first kind in the declaration (`root-usage`), and `KIND=<kind>` selects another kind. The five alarms share the same Topic as their destination, so one is enough to confirm the path
- Assuming the break-glass role is itself an event that can fire alarms such as `break-glass-assume-role`. Do not choose an alarm that is firing
- If the credentials' account is not the ACTIVE `<project>-security`, the entry point stops without writing. If the alarm does not exist, is not in the provider region, is not `OK`, has actions disabled, or any of its ALARM, OK, and INSUFFICIENT_DATA destinations is not exactly one security `ops-notification` Topic in the same account, it stops without writing. If it is `ALARM`, it may be a real event, so read CloudTrail first
- It prints the principal name and the tail of the account ID, and asks for the project name. After the input, it confirms the same shape again and confirms that the alarm's ARN is the same as before the input, then sets that alarm's state to `ALARM` (`set-alarm-state`). Watch for one ALARM notification with the chosen alarm's name to arrive in the security Slack channel. Notifications of other usage alarms can also arrive in the same channel, so tell them apart by name
- A state changed by hand is re-decided from the metric value at the next evaluation. With no event, it returns to `OK`; if the event continues, it stays `ALARM`. After writing, the entry point re-reads the state every 15 seconds until a deadline of five times the length of one alarm evaluation (the declared `period` x `evaluation_periods`). If it reads `OK` with a state timestamp newer than right before the write by the deadline, it prints `✅`. At that point, watch for one OK notification with the chosen alarm's name to arrive as well. If it cannot read that by the deadline, it prints the state and ends NG
- The entry point confirms only that the state-change request succeeded and that the state returned to `OK`. A person confirms arrival in Slack. That the filter matches the event is confirmed in the monthly break-glass test ([`organization-baseline.md`](organization-baseline.md) 3.6)

### 3.10 Confirm the IAM Access Analyzer organization analyzer

Do this with the security account's credentials after the security workload root is applied and before audits ([security-tooling/ADR-0303](../../usecases/security-tooling/docs/adr/0303-organization-access-analyzer.md)). It only reads.

```sh
make setup-security-tooling-access-analyzer-check PROFILE=<security の profile>
```

- If the credentials' account is not the ACTIVE `<project>-security`, the entry point stops without reading anything
- The analyzer name and the used regions (the provider region and us-east-1) are read from the declaration of the analyzer module in `usecases/security-tooling`. If the declaration cannot be read, the type is not the literal `ORGANIZATION`, or the region set is not the used regions (`used_by_partition`), it stops without reading the analyzer list. It does not read outside the used regions
- For each used region, it reads the list of analyzers of type `ORGANIZATION` and checks that there is exactly one, its name is the declared name, its type is `ORGANIZATION`, and its status is `ACTIVE`. Zero, two or more, a different name, a different type, a status other than `ACTIVE`, and a list that could not be read are `❌`, and it moves on to other regions. It does not print the names of analyzers outside the declaration. If the status is not `ACTIVE`, it adds the `statusReason` code
- `DISABLED` appears when the delegated administrator designation or trusted access has been removed (IAM User Guide). Confirm the management account side with `make setup-organization-baseline-delegated-admin-check` and `-service-access-check`. `FAILED` appears when a member account's service-linked role could not be created (IAM Access Analyzer API Reference)

### 3.11 Confirm the Security Hub CSPM cost

Do this before deciding whether to enable Security Hub CSPM standards across the organization ([README](../../usecases/security-tooling/README.md#whether-to-enable-security-hub-cspm-standards)). Do it by reading only.

1. For each used region of the security account, read the enabled standards with `aws securityhub get-enabled-standards`.
2. For the same account and each region, read Usage in the Security Hub CSPM console. It shows the number of security checks and findings and the remaining free trial period (Security Hub User Guide). The values cover only that account and region.
3. If within the free trial, read the estimate of the monthly cost of continuing to use it in the same account and region (the AWS Security Hub CSPM pricing page). If the trial has ended, read the Security Hub CSPM and AWS Config amounts in billing.
4. Estimate the amount when extended to member accounts from the number of accounts and regions and the number of resources, using the security check unit price, the finding ingestion unit price and its monthly free tier, and the configuration item unit price (the pricing page).
5. Discuss the amount, and whether it can be covered as a maintenance cost, with the cost owner.

## 4. What has not been confirmed

- That the organization analyzer actually raises findings for external access to member account resources. 3.10 checks only the analyzer's state

- The granularity of the aggregator's source status rows (one per organization, or per region) and the contents of `SourceId`. 3.4 does not hard-code the number of rows
- The time from placing the aggregator until data is aggregated

- That AWS denies a principal other than the break-glass role trying to create a sample finding (the permission sets assigned to security are expected not to have GuardDuty write)
- That AWS denies a principal other than the break-glass role trying to change an alarm's state (the permission sets assigned to security are expected not to have `cloudwatch:SetAlarmState`)
- That the changed state returns to `OK` within the 3.9 deadline (five times the length of one evaluation). This is not known until 3.9 is actually done once

- That EventBridge can actually write to the dead-letter queue with a customer managed key. If it cannot, events that failed delivery do not remain in the queue, and detection relies on the alarm `-dlq-failed`
- That the reader permission set's role can actually read messages (until 3.3 is done once while messages exist)

- That in regions whose delegated administrator designation was removed, the security detectors and hubs remain, and that Security Hub can be disabled after the designation is removed. That `describe-hub` in a region where Security Hub is not enabled returns the error code `InvalidAccessException` (the 3.5 entry point reads only a failure that exactly matches this code as "not enabled"; a different code stops it as a read failure)
- That GuardDuty can write findings to the GuardDuty receiving Bucket that has folders. This is not known until 3.6 reads the status, and the access log and replica after the first finding
- Whether GuardDuty checks the receiving Bucket with the caller's credentials when the export destination is created. The security CI role has `s3:GetBucketLocation` and `s3:PutObject` on the receiving Bucket, but the receiving Bucket's Bucket Policy does not allow that role, so if it does check, that request is denied (the effect on the creation result is unconfirmed)
- Whether `COUNT_BY_SEVERITY` of `get-findings-statistics` counts archived findings (if it does not, a detector that holds only archived findings is read as 0 and deleted)
- Whether the delegated administrator designation also enables the default standards in the security account (the designation page of the Security Hub User Guide does not say). Step 1 of 3.11 only reads the state after the designation
