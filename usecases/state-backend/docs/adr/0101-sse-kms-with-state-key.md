# ADR-0101: Encrypt the state Bucket with SSE-KMS under the state key, and have the backend name the key's ARN

- Status: Accepted
- Date: 2026-10-25
- Scope: state-backend
- Related: repository-wide/ADR-0207, repository-wide/ADR-0602, repository-wide/ADR-0501, repository-wide/ADR-0301

## Context

AWS states that using SSE-KMS with a customer managed key (CMK) for S3 encryption lets you control the key's permissions, rotation and auditing. Trivy reports a Bucket that does not use a CMK as AWS-0132, and Checkov as CKV_AWS_145.

When `encrypt` is true and `kms_key_id` is absent, Terraform's S3 backend specifies SSE-S3 (`AES256`) explicitly for writes of state and the lock file. S3 gives the encryption header of a request precedence over the Bucket's default encryption. So even if the Bucket's default is SSE-KMS, state is written with SSE-S3 unless the backend names the key.

Stage 1 of bootstrap creates the state Bucket with the AWS CLI, and stage 2 takes it in with an `import` block (repository-wide/ADR-0602 (bootstrap-and-ci-authentication) decisions 4, 6 and 8). Only what Terraform needs to store state may be created with the CLI (decision 5 of the same). The CMK and the Key Policy are not such things, and AWS places default encryption on every Bucket.

## Decision

1. The default encryption of the state Bucket is SSE-KMS under this use case's state key (CMK), and SSE-C is denied. S3 Bucket Key is not used.
2. The identity root's Terraform creates the key (the key, the Key Policy and the alias) as an artifact of the state backend (repository-wide/ADR-0602 (bootstrap-and-ci-authentication) decisions 1 and 5; it is not created with the CLI). In a new account, the stage 4 apply creates it. In an account that has finished stage 4, CI cannot recreate the key (deployment-identity/ADR-0201 (enumerated-permissions) decision 3).
3. The backend keeps `encrypt = true` and passes the key's ARN to `kms_key_id` with init's `-backend-config`. Before init, the operations tooling resolves the ARN from the alias, and fails if the Bucket's default encryption is SSE-KMS and its key does not match. CI fails if the key does not exist.
4. The stage 1 CLI does not place default encryption, and stage 2 does not take in the encryption setting. The stage 4 apply places the default encryption. For init from stage 2 to stage 4, before the key exists, a person explicitly chooses not to pass the key (the procedure is in `docs/setup/bootstrap.md`), and the state and lock file in that period are written with SSE-S3. The first CI apply that rewrites the state at stage 5 rewrites it with SSE-KMS.
5. Record the SSE-S3 and the reliance on the AWS default during the period of decision 4 as a deviation from the official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11; "Deviation from the official recommendation" below).
6. Not using Bucket Key is an independent judgment on a value the official recommendation does not decide (repository-wide/ADR-0207 decisions 3 and 4). State writes are a few per apply and plan, and the KMS requests and cost that Bucket Key reduces are small. With Bucket Key, decryption can continue without evaluating the Key Policy during the lifetime of a bucket-level key. Also, the encryption context becomes the Bucket's ARN, and per-root state object keys can no longer be distinguished in CloudTrail and in key conditions.

## Alternatives considered

### Option A: Do not write `kms_key_id`, and leave it to the Bucket's default with `encrypt = false`

It leaves Terraform's `kms_key_id` path. In stage 4 of a new account, writing state after the default changes to SSE-KMS midway through the apply needs key permissions for an executor the Key Policy does not name, and the write fails. Since the writes carry no key ID header, a Bucket Policy that requires a specific key (S3 User Guide) cannot be placed.

### Option B: Write the alias as a literal in `backend.tf`

S3 recommends naming the key by ARN. A principal that can repoint the alias can change where the state is encrypted. The stage 4 apply, before the key exists, fails when acquiring the lock.

### Option C: Use SSE-KMS with the AWS managed key (`aws/s3`)

It is no different from SSE-S3 in that readers cannot be narrowed by key permissions.

### Option D: Use S3 Bucket Key

Not adopted, for the reasons of decision 6.

### Evaluation

| Axis | Option A | Option B | Option C | Option D | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | Medium (a Bucket Policy requiring the key cannot be placed) | Medium (repointing the alias changes the encryption target) | Low | Medium (Key Policy evaluation is delayed) | High |
| Testability | Medium | Low (stage 4 fails) | Medium | High | High |
| Contract Clarity | Low (`encrypt = false` reads opposite to the intent) | Medium | Medium | Medium | High |
| Maintainability | Medium | Low (bakes project and env into the backend) | High | High | Medium (init goes through the operations tooling) |
| Scope Control | Low (leaves Terraform's path) | Medium | Medium | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Narrowing the readers of state by key permissions from stage 1 of a new account until the first CI apply that rewrites the state at stage 5
- Reducing KMS requests and cost with Bucket Key

## Guarantee scope

- Guaranteed: the default encryption of the state Bucket is SSE-KMS under the state key, and it has settings that deny SSE-C and do not use Bucket Key. CI's init passes the key's ARN to the backend, and fails before init if the key does not exist or disagrees with the key of the Bucket's default (both as declarations and tool judgments; the behavior on the real API is not guaranteed)
- Not guaranteed: versions of state written before the switch remain with SSE-S3 until they pass the lifecycle days (state-backend/ADR-0103 (expire-noncurrent-state-versions)). A principal that can manage the key repoints the alias and the Bucket's default together (the cross-check detects repointing only one of them). A principal not named in the Key Policy (including the temporary IAM user) reads state. Recovery after stage 5 (repository-wide/ADR-0602 decision 9) does not read state

## Verification

- Unit Test: `modules/s3/tests/` confirms with a mock plan the encryption values (`aws:kms`, the key's ARN, `bucket_key_enabled = false`), the denial of SSE-C, and the validation and precondition of `kms_key_arn`
- Contract Test: `tests/contract.tftest.hcl` confirms that the encryption of the state Bucket and the two output Buckets names the same key, `state_key_arn` (for the outputs, state-backend/ADR-0201 decision 5)
- Policy Test: `plan.resource_policy_exclusive` (`PLAN-RPE-00` to `03`; 00 is that the declared resources and policies are in the input, and 03 is that the number of statements in the Bucket Policies of the two output Buckets matches the declaration; 03 is a Bucket Policy rule and is out of scope for the key) confirms that the declared Key Policy points at the state key, and that the declared one is the only `aws_kms_key_policy` that points at the state key (or whose target is not determined in the plan). A key has exactly one Key Policy, named `default`, and a resource outside the declaration that points at the same key can rewrite the declared Key Policy, so a document `plan.kms_key_policy` does not read could become the real one
- Unit Test (Go): the tests of the operations tooling that passes the key's ARN to init (`scripts/aws/tf-local`) confirm the output and failure for each case of the alias existing or not, disagreeing with the Bucket's default, and an explicit choice not to pass the key or not. They cross-check the copy of the alias name against the literal in the identity root's tests
- Security: `make trivy-config` does not report AWS-0132, and `make checkov` does not report CKV_AWS_145 (no suppression is held)
- Live environment: after the switching apply, CI's plan shows `No changes.`, and `get-bucket-encryption` is as declared (a person, `docs/setup/bootstrap.md`)

## Deviation from the official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11)

| Item | Content |
| --- | --- |
| Recommendation departed from | SSE-KMS with a CMK (Trivy AWS-0132, Checkov CKV_AWS_145). State it explicitly instead of relying on defaults (repository-wide/ADR-0207 decision 5) |
| Reason | A CMK is outside what stage 1 may create with the CLI (repository-wide/ADR-0602 decision 5), and the key is made by the stage 4 apply |
| Use-case constraints | The order of the bootstrap stages |
| Impact | security: from stage 1 of a new account until the first CI apply that rewrites the state at stage 5, the state is SSE-S3, and from stage 1 until the stage 4 apply, the default encryption and the denial of SSE-C rely on the AWS defaults. availability and cost: none |
| Alternatives | Option A (Alternatives considered) |
| Conditions for revisiting | When a path appears that can create the key before stage 1. When AWS changes the default for new Buckets |

## Consequences

A use case that uses `modules/s3` passes the key's ARN as a required input. A change that adds a root with a backend passes the key's ARN to that root's init. The workload root's apply role needs permission to list aliases and to read the default encryption of the state Bucket.

## Conditions for revisiting

- When workload roots are wired (the read permissions of the apply role, and the users in the Key Policy)
- When a requirement arises to change whether Bucket Key is used
- When a use case other than state-backend uses `modules/s3` (revisit making the key's ARN required, and Bucket Key, against that use case's requirements)
- When AWS changes the default encryption of new Buckets (decisions 4 and 5)
