# ADR-0606: Make AWS writes outside Terraform only through approved manifests, and record them

- Status: Accepted
- Date: 2026-12-16
- Scope: repository-wide
- Related: ADR-0101, ADR-0204, ADR-0301, ADR-0401, ADR-0501, ADR-0504, ADR-0601, ADR-0602, ADR-0604, ADR-0701, ADR-0702, state-backend/ADR-0104, audit-evidence/ADR-0102

## Context

The authoritative state of the infrastructure is the Terraform declaration in Git (ADR-0601 (change-delivery-path) decision 1). Even so, some writes remain that can only be made by calling the AWS API directly.

- Resources Terraform does not create (the default VPC that AWS creates)
- Cleanup of resources removed from state (scheduling a key deletion, deleting a Topic)
- One-time operations (starting a backfill job)
- Recovery the CI role cannot perform (ADR-0602 (bootstrap-and-ci-authentication) decision 9)

Today these go through two places: the write entry points of `scripts/aws/setup` (ADR-0702 (repository-operations-substrate) decisions 26 and 27), and a person's local shell.

Work in a local shell leaves no record of who acted, under which approval, what was typed, and what AWS returned. We read and classified 37 manual procedures. Only 8 could be written as one command per line with no shell branching, loops, jq or waits, and none of those 8 was an AWS write. Unless branching and value passing are expanded before execution, the object of approval cannot be fixed.

The entry points of `scripts/aws/setup` have discipline (reading preconditions, a diff, human confirmation, a closed list of writes, reading back). On the other hand, they have no record of approval, no per-line result, and no reconciliation against the trail on the AWS side.

The AWS CLI accepts arbitrary interpretation from its arguments and environment, even without going through a shell.

- Abbreviation and duplication of option names
- `--name=value`
- `--cli-input-json`
- `file://` in values
- The `!` shell of an alias
- `credential_process` in the configuration

The stderr of `--debug` prints the session token together with the request ID.

The guarantee is set by the permissions of the principal that executes. The break-glass role has `AdministratorAccess` (ADR-0301 (least-privilege-policy) decision 19). That principal can make requests without passing through any mechanism.

## Decision

### Scope

1. AWS writes outside the Terraform declaration are made through the plan and apply of `ops-migrate` (an operations mechanism; ADR-0702 (repository-operations-substrate) decision 1). The targets are limited to resources that are in no root's declaration, and resources removed from state with `removed`.
   - A migration file has a required field giving the grounds that its target is outside the declaration (the Pull Request that removed it from state, or the reason Terraform does not create it).
   - Migration files are placed under `ops/` in the repository (excluding control files). plan accepts only normalized relative paths under it.
   - A line of a migration file writes the argv of the write operation as is. Only `${account_id}` inside a value element is replaced by plan with the account of the plan session (the account of the ARN of the assumed-role session that STS returned). A `$` in a non-value element (the service, operation and option names) and a `$` in a value outside `${account_id}` are not accepted.
   - It is not used to change resources the Terraform declaration can hold, or to resolve drift (ADR-0601 (change-delivery-path) decision 13).
2. The entry points of `scripts/aws/setup` (ADR-0702 (repository-operations-substrate) decisions 26 and 27) are outside the scope of this ADR. When a write entry point of `scripts/aws/setup` is moved into this mechanism, this ADR and ADR-0702 (repository-operations-substrate) are amended per entry point.

### Plan and manifest

3. plan only reads, and produces a manifest, which is the unit of approval.
   - A line of the manifest is a pair of a typed operation and the argv the mechanism generates from that operation in exactly one way (the form used for display and matching).
   - Branching, loops and value passing are expanded by the plan's planner (a closed list in the mechanism's Go).
   - Anything that cannot be fixed at plan time (identifiers AWS returns, the next branch, the state after a wait) is not included in that manifest. A wait is a manifest boundary, and the work after the wait is produced by the next plan.
4. The manifest is JSON that keeps the boundaries of types and arrays, with fixed key order and whitespace, and the object of approval is its SHA-256. The manifest contains the following.
   - A one-time execution ID
   - The repository and commit
   - The path and SHA-256 of the migration file
   - env, account, partition and region, and the set of regions in which CloudTrail is queried for reconciliation (decision 17) (including region)
   - The expected role ARN
   - The digest of the mechanism's binary
   - The digest of the control file
   - The creation and expiry times
   - The plan session (the session ARN, AssumedRoleId, access key ID and window)
   - The lines (argv after the replacement of decision 1)
   It contains no credentials. The approval digest and the control file matching (decisions 6 and 9) apply to the argv after the replacement.
5. Each line has a precondition (a read condition re-read immediately before the write), a resume type (decision 14), and a summary safe to publish (one that fits the grammar of `scripts/lib/publicdiag`).

### Execution

6. apply executes only a manifest whose digest was approved.
   - For each line, it regenerates the argv from the typed operation and confirms an exact match with the argv in the manifest.
   - It redoes the control file matching.
   - Immediately before the write, it re-reads that line's precondition. If the precondition no longer holds, it stops without adding or removing lines.
   - The expiry time is evaluated immediately before each write.
7. AWS calls are made with the Go SDK. The mechanism does not start external programs.
   - The SDK uses only the configuration the mechanism builds: credentials, region, and a configuration in which the mechanism counts retries and pages.
   - It does not read the shared configuration file, the credentials file, or `credential_process`.
   - Only the stage that receives credentials (decision 19) reads the person's configuration.
   - The SDK dependency is pinned in `scripts/go.mod` and goes through the review of ADR-0501 (development-tooling-composition) decision 3 and ADR-0702 (repository-operations-substrate) decisions 8 and 9.
8. Through retries and paging, one line can become several AWS requests. The mechanism counts and records the requests per line.

### Control file

9. The generated argv of each line is matched against the rules of the control file.
   - The control file is JSON and holds a sequence of rules.
   - Rules are matched from the top, and the first terminal rule that matches decides. A line that matches no terminal rule is rejected.
   - Actions
     - Terminal: `allow`, `deny`, `approve` (allows, but requires an additional per-line confirmation)
     - Non-terminal: `count` (records the match and proceeds to the next rule)
   - The default is `deny`, and it cannot be changed.
10. Rule fields
    - Required
      - `id`: ASCII lowercase letters, digits and hyphens, with no duplicates
      - `match`: a sequence of argv elements
      - `action`
      - `reason`: a string that is not whitespace only
    - Optional
      - `phase`: `plan` or `apply`. If omitted, the rule applies only to `plan`
      - `env`: a non-empty array of env names
      - `expires`: an instant in UTC. The instant itself is not included
    - Elements of `match`: a literal, an element starting with `re:` (a Go regexp matched against the whole element), `*` (exactly one element), `**` (zero or more; only for `deny` and `count`).
    - `allow` and `approve` match the whole argv.
    - The first two elements (the service and the operation) are literals (except `re:` in `deny`).
    - `phase` names the stage that executes the request. Reads that plan executes are matched against `phase: plan` rules, and lines that apply executes (writes, and the re-read of preconditions immediately before a write) are matched against `phase: apply` rules.
    - A rule that allows a write states `phase: apply` explicitly. The `plan` stage allows only operations in the closed list of reads.
11. Before the control file, built-in denials held in the mechanism's Go are applied. The control file cannot override them.
    - Routes out of the arguments
      - `--cli-input-json` and `--cli-input-yaml`
      - Values that start with a URI scheme and `://` (including `file://`, `fileb://`, `http://` and `https://`)
      - Options for endpoint, profile, debug, CA, and skipping signing
      - Any other global option
    - Operations that amount to arbitrary execution or privilege escalation inside AWS (the mechanism's Go holds the list)
    - Values containing non-ASCII characters, control characters or NUL (except those the type explicitly allows)
    - The built-in denials apply to the argv after the replacement of decision 1.
    - The list is changed as a change to the mechanism's Go and to this ADR.

### Approval and guarantees

12. The CI path
    - plan runs with a purpose role that allows only reads, in environment `<env>-ops-plan`. apply runs with the write purpose role, in environment `<env>-ops-apply`. Reconciliation (decision 17) runs with the reconciliation purpose role, in environment `<env>-ops-verify`. The re-confirmation of `approve` lines is received only in envs with approvers, by a job without credentials, in environment `<env>-ops-approve`, which has approvers. The trust conditions of the three roles are each limited by their environment (ADR-0602 (bootstrap-and-ci-authentication) decision 14). In an env with approvers, the apply role cannot be assumed before approval. The session uses the execution ID as its RoleSessionName, and apply confirms that the name of the returned assumed-role session is the execution ID (AssumeRoleWithWebIdentity cannot set SourceIdentity in the request). There is one workflow per env that uses the ops environments; it is started only by workflow_dispatch (the workflow's trigger condition), and plan, apply, verify, and in envs with approvers approve, each run as a separate run per mode of the start input. The refs allowed into the ops environments are limited to the declared branches (the environment's deployment branch policy). This follows the assignment of ADR-0602 (bootstrap-and-ci-authentication) decision 14 (trust conditions by environment, refs by deployment branch policy, the start event by the workflow's trigger condition).
    - The form of approval is decided per env. An env that treats the merge into the deployment branch as approval places no approvers on `<env>-ops-apply` and does not have `<env>-ops-approve`. Changes reach that env only through the merge of a Pull Request into the deployment branch (the protection and reconciliation of ADR-0603 (branch-protection-and-required-checks) decisions 1-7), and that merge is the approval of the migration file and the control file. Other envs have approvers and receive the apply approval and the re-confirmation of `approve` lines. Currently only dev is an env that treats the merge into the deployment branch as approval. The set of envs is held in one place, the registry of CI entry points (`scripts/lib/cientry`). apply, the declaration checks and the workflow checks read this set. It is not decided from whether an environment has approvers. This is so that merely removing approvers from the declaration does not create a shape in which that env's apply passes without approval.
    - The apply of an env that treats the merge into the deployment branch as approval does not read the environment's approval. Instead, it confirms the following about the OIDC token passed to STS.
      - `environment` is `<env>-ops-apply`.
      - `ref` is that env's deployment branch (taken from the single declaration of branch patterns).
      - `sha` and `actor` are present.

      After confirming, it places `ref`, `sha`, the starter (`actor`) and the run ID in the approval record. The record holds the kind of grounds (deployment branch). The apply of an env with approvers, and the reconciliation and resume that read that attempt's records, reject records of this kind. The mechanism does not look up Pull Requests. The merge and the Pull Request can be traced later from the `sha` in the record.
    - The plan of an env that treats the merge into the deployment branch as approval rejects lines that match an `approve` rule, and places no manifest. `check` rejects an `approve` rule whose env is limited to only that env. To allow an operation in that env, limit `allow` to that env and `approve` to envs with approvers, and do not let the two env sets intersect. This is so that the meaning of the control file does not change silently by env.
    - Besides reads, the plan role has only `s3:PutObject` on the key of its own session's manifest in the ledger Bucket, and the cryptographic operation on the ledger key that the write needs (generating a data key) (the same shape as the write of plan output in ADR-0602 (bootstrap-and-ci-authentication) decision 13; when the key is in another account, it is allowed both in the Key Policy and in the IAM on the principal's side, ADR-0301 (least-privilege-policy) decision 12). It has no other mutating permission. The manifest key is `<env>/<plan-role-id>:<execution-id>/manifest.json`, and the Resource of the Allow in the ledger Bucket's Bucket Policy and in the plan role's IAM policy is limited to `<env>/${aws:userid}/manifest.json` (the `aws:userid` of an assumed-role session is `<role-id>:<session-name>`; ops-ledger/ADR-0102 (ledger-bucket-policy) decision 3). plan builds the key from the AssumedRoleId in the STS response and outputs it.
    - The approvers of environments are held by the declaration (`.github/settings/environments.json`) and by its application and reconciliation against the actual state (ADR-0603 (branch-protection-and-required-checks) decision 49). In single-owner operation, the approver of `<env>-ops-apply` and `<env>-ops-approve` in envs with approvers is the owner, and self-review prevention is not enabled (enabling it would leave no one able to approve). This approval is not two-person approval; it is treated the same as the "re-confirmation by the same person" of decision 15. The approver IDs of both environments, the self-review prevention setting, and the prohibition of bypass by administrators are matched between the declaration and the actual state.
    - The approval record (in envs with approvers, the ID of the run that received the environment approval and its approver, and the records of the re-confirmation of `approve` lines; in envs that treat the merge into the deployment branch as approval, the run ID and the above `ref`, `sha` and starter) is bound to the pair of the manifest digest and the version ID, and placed in the ledger Bucket. Before writing, apply confirms that the record is that env's form of approval for the same pair of digest and version ID. In envs with approvers, it confirms that it is the approval of `<env>-ops-apply` and that it contains every re-confirmation of `approve` lines. It rejects records for a different pair and records missing a re-confirmation. A match between the input digest and the content of the Bucket alone is not treated as approved.
    - Approval is bound to the pair of the manifest digest and the version ID through the GitHub run title (the workflow's run-name) and the approval. Before building the approval record, apply confirms all of the following through the GitHub REST API. If any one differs, it stops without touching the record.
      - The run and repository of the OIDC token passed to STS match the start input, and `run_attempt` is 1 (a re-run of an apply run is not accepted; resume is done by a new start).
      - Its own run is in progress, and its title exactly matches `ops-apply <env> <execution-id> <digest> <version-id>`. In envs with approvers, it has received the approval of `<env>-ops-apply`.
      - If there are `approve` lines, the re-confirmation run is a different run from its own, in the same repository, finished with success, its title matches `ops-approve <env> <execution-id> <digest> <version-id> <line-digest>...` (the set of line digests exactly matches the `approve` lines), and it has received the approval of `<env>-ops-approve`.
    - plan places the body of the manifest in the ledger Bucket (decision 16). The owner passes, as the input of the next start, the manifest key, digest, version ID, execution ID and `approve` line digests from plan's public output (decision 18). Workflow artifacts and job outputs are not used. apply and reconciliation rebuild the key (`<env>/<AssumedRoleId>/manifest.json`) from the AssumedRoleId of the plan session in the manifest they read and the execution ID of the start, and execute nothing if it differs from the key passed. apply reads the key by version ID, and reconciliation reads its only version.
    - Because the apply role reads the manifest and the attempt records before writing, it has listing of the versions of its own env's records in the ledger Bucket (`s3:ListBucketVersions`), reads with a version ID (`s3:GetObjectVersion`), and their decryption (ops-ledger/ADR-0102 decision 3, ops-ledger/ADR-0201 (ledger-key) decision 2).
    - Before writing, apply confirms all of the following. If any one differs, it executes nothing.
      - The digest of the manifest read from the ledger Bucket by version ID matches the digest in the start input.
      - The principal, account, partition and region of the credentials match the values in the manifest.
      - The digest of the running mechanism binary and the digest of the loaded control file match the values in the manifest.
      - The handling of the execution ID corresponds to a first run or a resume under decision 14.
    - In envs with approvers, a manifest containing `approve` lines receives re-confirmation in environment `<env>-ops-approve`, with the digests of those lines included in the input.
    - The permissions of the purpose roles are limited to the union of the operations in the allow list, and do not include the operations of the built-in denials of decision 11. They have no permission to change the record destination, its key, the trail, or the role's own permissions.
13. The guarantee is divided by where execution happens.
    - The CI path guarantees that only the lines of an approved manifest are executed, with that role.
    - In an env that treats the merge into the deployment branch as approval, the "approved manifest" is the manifest determined by the following two.
      - That the plan of a run on the deployment branch placed it (the deployment branch policy of `<env>-ops-plan` limits it to the deployment branch)
      - That the title of the apply run named it

      What the claims of apply show extends only to the fact that an apply run on that branch executed that manifest.
    - The local path (decision 19) does not have that guarantee. It guarantees that requests without an approved line are detected and can be explained, through reconciliation (decision 17) against an independent trail (CloudTrail).
    - The true boundary is IAM permissions. The mechanism and the control file are a layer for audit and for preventing mistakes.
14. Order of execution per line
    1. Record the intent. If it cannot be recorded, do not send.
    2. Send to AWS.
    3. Append the result as a separate object.
    - A line whose response or record was lost after sending is "result unknown", and the subsequent lines stop.
    - First run and resume
      - A start of apply takes `attempt-<k>` under the execution ID (`<env>/<execution-id>/`; its prefix is separate from the manifest key) by writing it with `If-None-Match: *` (k is the next after the last attempt in the records). If two starts try to take the same k, only one passes.
      - In the record of the attempt's start, the attempt's principal (the session ARN and the access key ID), the start time, and the expiry time of the credentials are written before sending to AWS. At the end of the attempt, the end time is written.
      - A first run is a start with k equal to 1. A resume is a start for which records of a previous attempt exist.
      - A resume is allowed only when every previous attempt has either recorded its end or passed the expiry time of its credentials and can no longer send. If neither, it ends without sending anything.
      - In a resume, lines that have a result are skipped, and lines that have only an intent are handled by the resume types below.
    - Resume follows the type the planner declared per operation.
      - `token`: resend the same request with the idempotency token fixed at approval time
      - `postcondition`: when achievement can be determined uniquely from the post-state, confirm achievement by a read and record it
      - `replan`: do not resend automatically; replan and re-approve the rest
    - The manifest ends at a line for which AWS returned an error.
15. In single-owner operation, the additional confirmation of `approve` is not two-person approval. It is recorded as "re-confirmation by the same person", bound to the target, the impact and the digest of that line. An env that treats the merge into the deployment branch as approval has no `approve` lines (decision 12).

### Records and reconciliation

16. Records are placed in a dedicated ledger Bucket in the log-archive account. The records of the CI path and the records of the local path (decision 19) are placed in separate Buckets and keys. Both Buckets are held by a new use case, `ops-ledger`, and share the following properties.
    - They have Object Lock in COMPLIANCE mode and versioning.
    - Writes are forced to use `If-None-Match: *` by the Bucket Policy.
    - Records are read with a version ID, not by reading only the latest version. A key collision is not treated as success; the existing content is checked.
    - They are not placed in the state Bucket or in the audit-evidence vault.
17. Reconciliation (verify) queries CloudTrail management events by each attempt's principal session and time window (from the time in the attempt's start record of decision 14 to its end time, or, if absent, to the expiry time of the credentials), and works in both directions. The plan session is recorded and queried in the same form. Requests of the plan session are matched not against approved lines but against the reads allowed at the plan stage (`phase: plan` rules), and requests that do not match are listed as "requests without an approved line".
    - Requests that correspond to approved lines
    - Requests present in AWS without an approved line
    States are divided into match, missing request ID, pending reconciliation (before delivery), multiple candidates, and request without an approved line. A match is not decided by closeness in time alone. Reconciliation of the Puts of records (S3 data events) is outside the scope of this ADR. Reconciliation queries all regions in the manifest's set of regions, and only events in the manifest's region are associated with lines and reads. For the precondition and post-state reads that apply sends, the intent is recorded before sending, and the request ID after the response (an error response is also recorded if a request ID was obtained). Reconciliation associates those reads by request ID only. An intent-only read without a request ID is not matched to any event; it is pending reconciliation within the delivery grace period, and missing request ID after the grace period.
    - KMS events for the record key that S3 calls when reading and writing records (those whose `invokedBy` is S3, whose key is the record key, and whose encryption context object corresponds to a record of the execution being reconciled) are excluded from reconciliation. At most one is excluded per combination of the attempt session's access key, the event name, and the encryption context object. Because the mechanism writes one record object at most once (`If-None-Match`) and reads it at most once in one session, from the second one on they are checked as requests from outside the mechanism.
18. Public output (job logs and summaries, Pull Requests) shows only each line's summary safe to publish, the counts of reconciliation states, and the values passed to the next start (the manifest key, digest and version ID, the execution ID, and the digests of `approve` lines). The full argv, AWS error messages and responses are placed only in the ledger Bucket.

### Local path

19. The targets of the local path are limited to work within the scope of decision 1 (resources outside the declaration) that falls under one of the following. The principal is limited to that account's break-glass role (ADR-0301 (least-privilege-policy) decision 19).
    - Work that SCPs deny to the CI purpose roles, and that the break-glass role can perform within the SCP exceptions of ADR-0301 (least-privilege-policy) decision 19
    - Work done while no CI role of that account can be assumed
    - An adoption test of "Verification" performed in the dev account (including its re-runs). The targets are limited to disposable resources the owner creates for that test and no root declares. Other envs do not accept this trigger
    The recovery targets of ADR-0602 (bootstrap-and-ci-authentication) decision 9 (the bootstrap components, which are inside the declaration) are not targets of this path. That recovery is done by the method of decision 9 of the same (writing back the declared values with the break-glass role).
    - Conditions judged by machine: apply executes only after confirming that the principal of the credentials is that account's break-glass role. If the principal differs, it executes nothing. Only a manifest whose env is dev can carry the adoption test trigger.
    - Only an apply with the adoption test trigger accepts a test stop designation that names one line. That apply stops immediately after AWS accepts the request of the named line, before recording the result, and does not record the end of the attempt. The stopped line is a "result unknown" line of decision 14, and resume and reconciliation use only the same records as any other attempt. An apply with another trigger, and the CI path, end without sending anything if they receive that designation.
    - Conditions a person confirms and records: plan writes the trigger (one of the above) and its grounds (a CloudTrail event showing a CI purpose role's request denied by an SCP, a record that no CI role can be assumed, or a record of creating disposable resources for the adoption test) into the manifest. The owner records, through the confirmation typed at apply, that they confirmed those grounds. The correctness of the grounds is not judged by machine.
    - The assumption of the break-glass role is notified as ADR-0301 (least-privilege-policy) decision 19 states. The individual requests inside the assumed session are not notified. Reconciliation under decision 17 lists them.
    - Credentials are split into two stages. The first start obtains short-lived credentials from the person's profile. The second start executes the approved manifest without reading the person's configuration.
    - If standard input is not a terminal, nothing is written (the same as ADR-0702 (repository-operations-substrate) decision 27).
    - Immediately before an `approve` line, typing the beginning of that line's digest and the project name is required.
    - The form of records and reconciliation is the same as the CI path, and records are placed in a ledger Bucket and key separate from the CI path's (decision 16, the `ops-ledger` input `local_writers`). The break-glass role writes only under its own env's `<env>/` in the local path's record Bucket, and its data key generation and decryption with that key are also limited to objects under that prefix. The three purpose roles of the CI ops-migrate cannot write to the local path's record Bucket and cannot use its key. The break-glass role cannot write to the CI record Bucket and cannot use its key. Listing and version reads of both Buckets by the break-glass role of the log-archive account are not denied by the Bucket Policy (they are the permissions of an administrator in the same account). Retrieving an object body requires decryption permission on each key, and the CI record key does not allow decryption to the break-glass role. The CI apply and reconciliation do not accept the local path's record Bucket, and the local path does not accept the CI record Bucket. Adding the break-glass role as a writer is a change that creates this path.
20. Agents do not start the plan or apply of this mechanism (for the same reason as trip-wire 8 in `AGENTS.md`; plan also reads the real environment).

## Alternatives considered

### Option A: Run raw AWS CLI argv without going through a shell

The manual AWS writes did not fit one command per line as they were (0 of them). The CLI interprets abbreviations, duplication, input files, aliases and `credential_process`, and the same request can be written in different text. It does not print the request ID except with `--debug`, and `--debug` prints the session token. Not adopted.

### Option B: Generate CLI argv from typed operations, and regenerate and match them at apply

argv can be executed in a form people can read. Still, verification that seals the environment of the CLI child process (HOME, configuration, environment variables) remains, as does the problem that the request ID cannot be obtained. We adopt the alternative of making the SDK the canonical and argv the form used for display and matching.

### Option C: Place records under a separate prefix of the state Bucket

The state Bucket allows writes only to per-role keys (state-backend/ADR-0104 (state-object-write-deny)) and does not adopt Object Lock (state-backend/ADR-0102 (no-mfa-delete-or-object-lock)). `If-None-Match` passes after a delete marker. Recovery of state and preservation of the trail cannot be verified separately in the same Bucket. Not adopted.

### Option D: DynamoDB and Lambda

Approval depends on GitHub or a person's start, so this adds no auditability. It duplicates the locking tool with the S3 lock file used for Terraform state locking (ADR-0604 (state-split-by-apply-role) decision 8). A principal holding permissions always exists. Not adopted.

### Option E: Build nothing, and keep adding entry points to `scripts/aws/setup`

The discipline can be kept, but there is no approval record, no per-line result, and no reconciliation on the AWS side. Not adopted (the entry points themselves remain, per decision 2).

### Option F: Make routes out of the arguments and arbitrary-execution APIs the default deny of the control file

Writing one `allow` line above them removes the denial. A check to catch that would be needed, and the same list would be held twice, in declarations. Not adopted.

### Option G: Make `approve` a two-person approval

With a single owner, the same person just presses approve twice. Even if it is called two-person approval, one person makes the judgment. Not adopted.

### Evaluation

| Axis | Option A | Option C | Option D | Option E | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | Low (can be bypassed through CLI interpretation) | Medium (loosens the state Bucket's denials) | Medium (a resident principal) | Medium (no approval record) | High (SDK, built-in denials, dedicated roles, COMPLIANCE) |
| Testability | Low | Medium | Low | Medium | High (the core is testable without AWS, and the adoption test is done in dev) |
| Contract Clarity | Low | Medium | Medium | Medium | High (the manifest digest is the object of approval) |
| Maintainability | Medium | Medium | Low | Medium (Go per entry point) | Medium (Go per planner and per operation) |
| Scope Control | Low | Medium | Low | High | High (targets limited to outside the declaration) |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- The freedom of a local shell (working by typing arbitrary commands and proceeding while looking at the results)
- Finishing, with one approval, work whose continuation is not determined at plan time (waits and identifiers AWS returns become approval boundaries)
- The "only the approved sequence" guarantee on the local path (replaced by detection and explanation)
- Two-person approval

## Guarantee scope

- Guaranteed
  - On the CI path, only the lines of a manifest whose digest was approved are executed with the purpose role, as operations that match the regenerated argv and have passed the control file and the built-in denials
  - Before sending to AWS, each line's intent remains as a record that cannot be overwritten or deleted (during the Object Lock retention period; the `ops-ledger` ADR sets the period)
  - The result of a line whose result could be recorded remains in the same way
  - The subsequent lines stop at a result-unknown line
  - Within the principal session and time window recorded per attempt, requests without an approved line are listed by reconciliation against CloudTrail management events (limited to delivered events)
- Not guaranteed
  - That requests outside the approved sequence are not executed on the local path (only detection and explanation are guaranteed)
  - The record of the result of a line that stopped after AWS accepted it (that line remains as "result unknown" with only its intent)
  - Detection of requests outside the reconciliation window, and of requests not from the manifest's principal session
  - Records past the retention period
  - That the list of built-in denials covers every API for arbitrary execution and privilege escalation (supplemented by the default denial, `match` that names operations as literals, and role permissions)
  - That CloudTrail's `requestID` matches the request ID in the SDK response (lines that do not match are recorded as a separate state)
  - Reconciliation on the AWS side of the Puts of records
  - Two-person approval
  - In an env that treats the merge into the deployment branch as approval, the approver of the Pull Request, and the match between what was seen in the Pull Request and what was executed. The mechanism does not check these. The grounds of approval are the protection of the deployment branch (Pull Request merges only) and the record of the run's `ref` and `sha`. The starter is the person who started the workflow, not the person who merged nor the approver.
  - That a principal able to assume the plan role places a manifest first with another execution ID as its session name, making the plan for that execution ID fail (preemption). Only the `<env>-ops-plan` job of a workflow_dispatch on the deployment branch can assume the plan role. `If-None-Match` and Object Lock refuse to overwrite a manifest placed first, so the later plan fails and no replacement occurs. Approval is bound to the pair of the manifest digest and the version ID, so a manifest placed first is not executed without approval for that pair
  - That, in actual requests, a write to a manifest key containing `:` passes, and that `${aws:userid}` in the ledger Bucket's Bucket Policy is substituted for a request from the plan role of another account. This cannot be confirmed from the owner's local entry point (the plan role trusts only GitHub OIDC, and other principals are not writers of the ledger Bucket). It is confirmed by the first plan through reconciliation in the dev workflow. Until then, only the dev workflow is placed, and no workflow for other envs is added (the apply order in "Consequences")
  - Closing the path of an env before its workflow is added by any mechanism other than whether the workflow exists. Protection is determined by whether the workflow exists; the environment's deployment branch policy (limited to the deployment branch) refuses entry into the environment to a job of an unmerged workflow, so that job cannot assume the role (the role's trust condition is limited by environment)
  - Distinguishing result unknown from pending reconciliation by exit code. Through the CI entry point (make), both become the same failure exit code. Which one it is must be read from the log
  - That the list of a run's approvals can be read with a `GITHUB_TOKEN` with `actions: read`. GitHub's documentation says it can be read with read permission, but does not state the correspondence to the permissions of `GITHUB_TOKEN`. This is confirmed by the first apply in an env with approvers

## Verification

Each decision is mapped to the layer that detects it.

| Decision | Verification |
| --- | --- |
| 1 | Unit Test: `check` and plan fail if the grounds field of a migration file is empty. The correctness of the grounds' content (whether the target is truly outside the declaration) is reviewed in the Pull Request that adds the migration file (no machine check). plan fails if the migration file's path is not a normalized relative path under `ops/`, or if it is a control file. `${account_id}` in a migration file is replaced by the account of the plan session and enters the manifest, and plan fails on a `$` in a non-value element and on any other `$` in a value |
| 2 | A decision that defines an out-of-scope mechanism, with no check. When an entry point of `scripts/aws/setup` is moved, this ADR and ADR-0702 are amended per decision 2 |
| 3 and 5 | Unit Test: fails if a line the planner produces is not only typed operations, or lacks a precondition, a resume type or a public summary |
| 4 | Unit Test: the encoding of the manifest is deterministic, and argv with different element boundaries yield different digests |
| 6 | Unit Test: on a mismatch in argv regeneration, a mismatch in control file matching, a change in a precondition, or an expired manifest, not a single write is sent |
| 7 and 8 | Unit Test: the mechanism does not start external programs (it has no way to start them), the SDK does not read the shared configuration file, and the number of requests of one line is recorded |
| 9 and 10 | Unit Test: when the same read operation is allowed only by a `phase: plan` rule, it is allowed at the plan stage and rejected at the apply stage (the re-read immediately before a write), and vice versa. Failing and passing examples for each condition of `ops-migrate check` (unknown fields, duplicate JSON keys, missing required fields, empty `reason`, expired, regular expression parse failures, the shape of `match`, dead rules, partial overlap of `allow` and `approve`, zero rules, an `approve` rule limited only to an env that treats the merge into the deployment branch as approval). The plan of an env that treats the merge into the deployment branch as approval places no manifest on a line matching `approve`. The plan stage rejects write operations. The input of `check` is the control file path, and within the same start, a canary control file that must fail is run before the main scan (ADR-0702 (repository-operations-substrate) decision 25). As a static check, `make ops-migrate-check` runs in the CI required checks (`terraform-gates.yaml`) (ADR-0702 (repository-operations-substrate) decisions 5 and 19) |
| 11 | Unit Test: each element of the list of built-in denials is rejected even if it matches an `allow` in the control file |
| 12 | Policy Test (`PLAN-OPS-*` of `plan.deployment_identity_ops_roles`, the reference plan of the identity root): the Allow Actions of the three purpose roles are contained in the closed set declared per role (checked in the allowing form). The mutating permissions of the plan role are only `s3:PutObject` on its own session's manifest key in the ledger Bucket and data key generation on the ledger key. `terraform test` (`ops.tftest.hcl` in `internal/github-oidc` of deployment-identity): the trust conditions of the three roles are each limited to their environment. `make repo-settings-check` and `make repo-settings-drift`: the approver IDs, the self-review prevention setting and the prohibition of bypass by administrators of `<env>-ops-apply` and `<env>-ops-approve`, and the deployment branch policy of the ops environments, match the declaration (ADR-0603 (branch-protection-and-required-checks) decision 49). `make oidc-job-lint`: the trigger condition of the ops jobs is workflow_dispatch only, the environment matches the entry point's role, and the job that re-confirms `approve` lines has neither id-token nor a CI entry point. Unit Test (`scripts/aws/ops-migrate`): if any of the apply run's title, state or `<env>-ops-apply` approval, the re-confirmation run's title, state or `<env>-ops-approve` approval, or the OIDC token's `run_attempt` differs, no approval record is placed and no write is sent. In an env that treats the merge into the deployment branch as approval, it passes without reading the environment approval, and if any of the claims `environment`, `ref`, `sha` or `actor` is missing or differs, no approval record is placed and no write is sent. In envs with approvers (stg and prd), no write is sent if the apply approval is missing, if the re-confirmation of `approve` lines is missing, or if there is a record whose kind of grounds is deployment branch. `make repo-settings-check`: `<env>-ops-apply` of an env that treats the merge into the deployment branch as approval has no approvers, and `<env>-ops-approve` does not exist. `make oidc-job-lint`: that env's workflow has no approve job, and the workflows of other envs have one |
| 13 | Seen through the combination of the checks of decisions 12, 14, 17 and 19 (the guarantee of the CI path by the checks of decision 12, the detection on the local path by the reconciliation of decision 17). The division of the guarantee itself has no check |
| 12 and 14 | Unit Test: if any of the matches before apply's write (the manifest digest; principal, account, partition and region; the binary and control file digests) differs, no write is sent. Of two starts taking `attempt-<k>` at the same time, only one proceeds. When a previous attempt has neither ended nor expired, the start for the next k ends without sending anything. apply sends no write for a manifest without an approval record, an approval record for a different pair of digest or version ID, or a record missing the re-confirmation of `approve` lines |
| 14 | Unit Test: each resume type (`token` resends with the same token, `postcondition` confirms by a read without sending, `replan` stops without sending), and the stop on result unknown |
| 15 and 19 | Unit Test: on the local path, nothing is written if standard input is not a terminal. Nothing is sent if the typing for an `approve` line does not match. Nothing is sent if the principal is not the break-glass role. The adoption test trigger is not accepted in a manifest that is not dev. If a test stop designation is received anywhere other than a local apply with the adoption test trigger (other triggers and the CI path), nothing is sent. It stops immediately after acceptance of the designated line, before recording the result, and does not record the end of the attempt |
| 16 | Tests of `ops-ledger` and Policy Test (`PLAN-OPL-*` of `plan.env_ops_ledger` on the mock plan of the log-archive workload root, for both the CI path's and the local path's Buckets): Object Lock in COMPLIANCE mode and its days, enforcement of `s3:if-none-match`, denial of deletion, and that the plan role's write Allow is limited to its own session's manifest (`${aws:userid}`) |
| 17 | Unit Test: the division of reconciliation states (match, missing request ID, pending reconciliation, multiple candidates, request without an approved line), using fake CloudTrail events. That the sessions of both first-run and resume attempts are queried, events at the window boundaries, and exclusion of events from sessions with no record. That requests of the plan session that do not match a `phase: plan` rule are listed. That an intent-only read without a request ID is matched to no event and becomes pending reconciliation or missing request ID. That KMS events for the record key called by S3 are excluded only once per combination of the session's access key, the event name and the encryption context object, and that the second one becomes a request without an approved line |
| 18 | Unit Test: fails if the public output contains anything other than summaries safe to publish, the counts of reconciliation states, and the values passed to the next run (the grammar of `scripts/lib/publicdiag`). plan's output has the lines for the manifest key, digest, version ID, execution ID and `approve` line digests |
| 20 | Human discipline (trip-wire 8 in `AGENTS.md`). No machine check |

Acceptance test (dev, manual start): plan, apply and verify pass with the acceptance migration file.

- The acceptance migration file has one or more write lines. Its content, and the matching `allow` rule of the control file limited to dev, are decided by the owner. The operations of the lines are limited to those in the mechanism's table of typed operations.
- The permission for that write (the Actions and targets of the inline policy of dev's ops-apply role) does not exist at the time of the change that introduces the CI path. As deployment-identity/ADR-0201 decision 24 states, the change that adds that migration file also adds the permission, and the acceptance Pull Request carries the migration file, the control file rule and the permission together.
- Example: the owner first creates, outside the mechanism (with the break-glass role or similar), a disposable SNS Topic whose name does not overlap Terraform's. The acceptance migration file has one line, `sns delete-topic` for that Topic, and that line matches an `allow` rule of the control file limited to dev. The acceptance Pull Request adds `sns:DeleteTopic` on exactly that Topic's ARN to dev's ops-apply role.
- If apply or verify fails and the target remains, the owner deletes it with the break-glass role or with the next migration file. The owner decides which.

The path of envs with approvers (the apply approval, the re-confirmation of `approve` lines, reading approvals with a `GITHUB_TOKEN` with `actions: read`) is confirmed at the first start after that env's workflow is added, with a migration file that has an `approve` line. It is confirmed in stg before prd.

Adoption test (dev, the adoption test trigger of the local path, decision 19): with a test stop designation, the process is stopped immediately after AWS accepts, then resumed under the same approval, and the following are confirmed.

- No side effects are duplicated (the `token` type may resend with the same token; the `postcondition` and `replan` types do not resend)
- The unsettled line can be identified
- verify lists requests that did not go through the mechanism as "requests without an approved line". Within the reconciliation window of the stopped attempt, the owner sends one request outside the mechanism with the same credentials as that attempt, and sees that the event is listed

## Consequences

- This path is added to the closed list of ADR-0601 (change-delivery-path) decision 11.
- The handling of this mechanism is added to ADR-0702 (repository-operations-substrate) decisions 1, 24, 26 and 27. Decision 1: included in the targets of operations mechanisms. Decision 24: uses the SDK and does not start external tools. Decisions 26 and 27: its relation to running procedures, and writes in CI. The three ops roles, their environments and their trigger conditions are added to ADR-0602 (bootstrap-and-ci-authentication) decisions 13 and 14. Environment approvers are added to ADR-0603 (branch-protection-and-required-checks) decision 49.
- The amendments to ADR-0601 (change-delivery-path), ADR-0602 (bootstrap-and-ci-authentication), ADR-0603 (branch-protection-and-required-checks) and ADR-0702 (repository-operations-substrate) are made in the change that introduces the CI path. This ADR becomes Accepted in an ADR-only change after confirmation with actual requests in dev (the last step of the apply order below).
- A dependency on the AWS SDK for Go v2 enters `scripts/go.mod`. It becomes subject to the go-cooldown window and to vulnerability scanning.
- A use case `ops-ledger`, which holds the ledger Buckets and keys, is added to the log-archive account. Apply order: each env's identity root creates the purpose roles (stage 1). The log-archive workload root creates `ops-ledger` through CI's promotion apply (a local apply is stopped by SCP; ops-ledger/ADR-0105 decision 4). In the stage 2 change, in which identity roots outside log-archive place the ledger key statements, the registry of CI entry points also starts confirming the denial of assuming the purpose roles. The change that introduces the CI path (the declarations of the environments and approvers of the six envs, and the dev workflow) may come before or after stage 2. The first plan in dev is started after the stage 2 apply. Before that merge, the owner applies the environments and checks them against the actual state. After the merge, the first plan through reconciliation in dev is run with actual requests of the acceptance migration file (the acceptance test of "Verification"), and the properties of actual requests listed under what is not guaranteed are confirmed. The workflows of the other five envs are added after that confirmation and after this ADR becomes Accepted. The local path's record Bucket and key are applied in the order of the permissions of the log-archive identity root's apply role, the CI promotion apply of the log-archive workload root (creation), and the apply of the management account's identity root (adding them to the SCP's targets), and the local path is put into use after confirming them following the SCP. The decision on the order is held by deployment-identity/ADR-0201 decision 24 and ops-ledger/ADR-0105 decision 4. The procedure is held by `docs/setup/ops-migrate.md`.
- Per-env purpose roles and boundaries are added to the identity root (deployment-identity).
- Four GitHub environments are added per env (`<env>-ops-plan`, `<env>-ops-apply`, `<env>-ops-approve`, `<env>-ops-verify`; an env that treats the merge into the deployment branch as approval has the three excluding `<env>-ops-approve`; `.github/settings/environments.json`), and a per-env workflow (`ops-migrate-<env>.yaml`) is added. To declare and apply environment approvers, ADR-0603 (branch-protection-and-required-checks) decision 49 and the repository settings tooling are amended.
- Runbooks name this mechanism's make targets.

## Conditions for revisiting

- When someone other than the owner who can approve joins (decision 15 to two-person approval)
- When result-unknown stops, or "requests without an approved line" in reconciliation, recur in normal operation
- When an operation that amounts to arbitrary execution or privilege escalation is found outside the list of built-in denials
- When independent reconciliation of the Puts of records is needed (the cost of data events and excluding the delivery destination)
- When the tests of the path with approvers are sufficiently pinned in CI, or when the direction of closing stg is decided (whether to add stg to the envs that treat the merge into the deployment branch as approval)
- When operation comes to require approvers other than the owner for merges into the deployment branch (whether to include Pull Request approval in the grounds of dev's approval)
- When a write entry point of `scripts/aws/setup` is moved into this mechanism
- When Terraform comes to be able to hold, as declarations, the operations this mechanism currently performs
