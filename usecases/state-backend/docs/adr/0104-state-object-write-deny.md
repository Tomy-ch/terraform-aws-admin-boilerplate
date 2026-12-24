# ADR-0104: Limit object writes to the state Bucket, with the Bucket Policy, to combinations of CI role, object key and operation

- Status: Accepted
- Date: 2026-11-13
- Scope: state-backend
- Related: repository-wide/ADR-0602, repository-wide/ADR-0604, repository-wide/ADR-0102, repository-wide/ADR-0204, repository-wide/ADR-0207, state-backend/ADR-0101, state-backend/ADR-0201

## Context

repository-wide/ADR-0604 (state-split-by-apply-role) decision 9 says that each apply role can write only to its own root's object key and lock file, that the lock release role can only delete the corresponding root's lock file, and that all other writes are denied by role ARN in the state Bucket's bucket policy. repository-wide/ADR-0602 (bootstrap-and-ci-authentication) decision 11 says that after bootstrap completes, writes to the state backend are limited to the CI roles. An IAM Allow applies only to the principal it is given to, and cannot deny AdministratorAccess principals or IAM principals added in the future.

In the evaluation of IAM conditions, a negated operator is true when the condition key is absent from the request. `aws:PrincipalArn` returns the role's ARN in a request from an assumed role.

The S3 User Guide has both a passage saying that a PutObject that specifies `x-amz-server-side-encryption: aws:kms` without the key ID header is encrypted with the AWS managed key `aws/s3`, and a passage that reads as saying that if the Bucket's default encryption has a key, that key is used. If it is encrypted with `aws/s3`, then since principals in the same account can use `aws/s3` via S3, that object can be read outside the state key's key policy. state-backend/ADR-0101 (sse-kms-with-state-key) encrypts state with the state key and limits readers with the state key's key policy.

## Decision

1. In the state Bucket's bucket policy, place a Deny that denies object writes (`s3:PutObject`, `s3:DeleteObject`, `s3:DeleteObjectVersion`, and the replication writes `s3:ReplicateObject` and `s3:ReplicateDelete`) to every principal other than the apply roles of the identity root and workload root and the lock release roles of the identity root and workload root (unlock-identity and unlock). The Principal is `"*"`, and the exception is written as an exact match on the role ARNs with `ArnNotEquals` on `aws:PrincipalArn`.
2. For each role of decision 1, place a Deny that denies writes outside the object keys that role may write, and a Deny that denies the operations not allowed on those object keys. An apply role can write only `s3:PutObject` and `s3:DeleteObject` to its own root's state object key and lock file, and a lock release role can write only `s3:DeleteObject` to its own root's lock file (unlock-identity for the identity root, unlock for the workload root). `s3:DeleteObjectVersion` and replication writes are allowed to no role. The bucket policy is this outer layer, and each role's IAM Allow is narrower still (deployment-identity/ADR-0201 (enumerated-permissions) decisions 5 and 9). For example, IAM does not grant `s3:DeleteObject` on the state object key.
3. The Resource of the write Denies is the object ARNs only, and the Actions are limited to the five of decision 1. They do not include the Bucket's ARN or Actions on the Bucket's settings. This is so that a principal that can rewrite the Bucket Policy can fix a mistaken deny.
4. The exception roles, object keys and operations are received through typed inputs of `modules/s3`. The operation is received as one of two values, "write" and "delete only", and AWS Action strings are not received. No input that receives policy statements is created (repository-wide/ADR-0204 (no-generic-escape-hatch) decisions 1 and 2).
5. Of `s3:PutObject` to the state Bucket, deny the following to all principals. A request whose encryption method header is present and is not `aws:kms`. A request whose key ID header is present and is not the state key's ARN. A request whose method header is `aws:kms` and that has no key ID header. A request without the condition keys is not denied. The condition keys are compared by value after confirming with `Null` that they are present. Whichever key a request with the method header `aws:kms` and no key ID header is encrypted with, this deny hits only requests written with a key other than the state key.
6. Do not place the write Deny on the plan output Bucket. The only principal that writes the plan output is the plan role, and repository-wide/ADR-0602 decision 13 limits it with IAM.
7. The executor of bootstrap stage 4 in a new account (an IAM user without a path) is in the exception of decision 1, in the same object keys and operations as the identity root's apply role of decision 2, and in the exception to the method header deny of decision 5, until the first change of stage 5 removes it. The exception is written with the user's ARN. That `aws:PrincipalArn` becomes the user's ARN in a request from an `aws login` session is a fact that this repository's bootstrap procedure observes with `aws sts get-caller-identity`, not a statement in the AWS documentation. The period ends with the apply of the first change of stage 5.

## Alternatives considered

### Option A: Deny all but the owner per object key (do not confine writers to their object keys)

Deny "all but the owner role" per object key with `ArnNotEquals`, and split the exceptions for the whole object range per Action. One kind of statement is enough, but the bucket policy cannot deny the lock release role deleting unreserved object keys (such as a future root's object key), and the apply role can also write to unreserved object keys. It does not satisfy "writes to any other object key and lock file are denied in the bucket policy" of repository-wide/ADR-0604 decision 9.

### Option B: Write it with `NotPrincipal`

The IAM User Guide does not recommend `NotPrincipal` for new resource-based policies, and says that it denies IAM principals with a permissions boundary regardless of the value. Instead it shows as an example a Deny with `"Principal": "*"` and `ArnNotEquals` on `aws:PrincipalArn`, and decision 1 is that form.

### Option C: Do not make the encryption headers a condition

The backend's writes send the key's ARN in a header, so correct writes are not denied. However, under one reading of the S3 User Guide, an `aws:kms` write without a key ID is encrypted with `aws/s3`, and a single header mistake lets it pass the design that limits readers with the state key's key policy (state-backend/ADR-0101). Under the other reading too, decision 5 does not deny correct writes. Decision 5 also adds a Bucket-side layer over the operations tooling's check for detecting a forgotten key (an explicit `AES256`).

### Option D: Also deny requests without a key ID (do not add `Null`)

The part uploads and the completion request of a multipart upload are authorized by `s3:PutObject` and have no encryption header. A negated operator is true when the key is absent, so writes of large state could fail.

### Option E: Place the same Deny on the plan output Bucket too

The only principal that writes the plan output is the plan role, and it is limited with IAM (repository-wide/ADR-0602 decision 13). The plan output disappears after the retention period (state-backend/ADR-0201 (plan-output-bucket)), and it is not state.

### Option F: Narrow stage 4 to outside the Bucket Policy with `-target`

repository-wide/ADR-0202 (internal-topology-as-implementation-detail) decision 7 does not document operating procedures that assume a targeted apply. The plan of the stage 4 PR would not be no-change, and repository-wide/ADR-0602 decision 10 would not be satisfied. The TLS deny would also be absent from stage 4 to stage 5.

### Evaluation

| Axis | Option A | Option B | Option C | Option D | Option E | Option F | Adopted |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Security | Medium (cannot deny deletion of unreserved object keys) | Medium (wrongly denies principals with a boundary) | Medium (cannot deny `aws/s3` writes) | High | High | Low (no deny from stage 4 to stage 5) | High |
| Testability | High | Medium | High | Low (multipart can fail) | Medium | Low | High |
| Contract Clarity | Medium | Low | High | Medium | Medium | Low | High |
| Maintainability | High (one kind of statement) | Medium | High | Medium | Medium (Buckets have two shapes) | Low (the procedure carries a list of targets) | Medium (reading `NotResource`) |
| Scope Control | Medium | Medium | High | Medium | Low (extends to a Bucket that is not state) | Low | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- AWS service principals writing to the state Bucket. A request without `aws:PrincipalArn` hits the Deny of decision 1. S3 Lifecycle expiration is not evaluated by the Bucket Policy
- The guarantee of the deny against the apply-identity role. apply-identity can rewrite the Bucket Policy. Decisions 2 and 5 detect mistaken writes by apply-identity, but do not stop an intended rewrite
- Writers that name the key by alias or key ID. The condition value of decision 5 is the key's ARN
- Object operations outside the five Actions of decision 1. `s3:PutObjectAcl` has no effect because the Bucket's ACLs are disabled. `s3:PutObjectTagging` and `s3:DeleteObjectTagging` do not change the content of state. `s3:AbortMultipartUpload` lets another principal abort a writer's in-progress multipart upload, but does not rewrite state. `s3:UpdateObjectEncryption` can swap the key of an object after it is written, but it requires decryption with the state key, so only principals of the key policy that can already read state can do it

## Guarantee scope

- Guaranteed: the Bucket Policy document has the shape of decisions 1-5 (Unit Test and Policy Test)
- Not guaranteed:
  - Deletion of the Bucket Policy by the management account's root (repository-wide/ADR-0602 decision 11). Rewriting of the Bucket Policy by apply-identity
  - Of the evaluation on the real API, the side where the exception roles pass is seen only once, by the apply that introduces this decision itself and by the no-change plan of the re-run right after it. The side where principals not in the exception are denied is seen only once, by a person running `delete-object` on a nonexistent object key as the temporary IAM user. `put-object` can also be denied by the state key's Key Policy, so it cannot be separated from the Bucket Policy's deny. The side where an exception role is denied for a wrong encryption header is not seen on the real API
  - How the value of the condition key `s3:x-amz-server-side-encryption-aws-kms-key-id` appears in a request that names the key by something other than an ARN
  - Whether S3 fills the encryption condition keys in the part uploads and the completion request of a multipart upload, and if so, in what form. If it fills them in the key ID form, decision 5 denies writes once state grows to a size written with multipart
  - Whether S3 encrypts a request with the method header `aws:kms` and no key ID header with `aws/s3` or with the default encryption key (the statements of the S3 User Guide disagree)
  - That the stage 4 executor's exception is removed by the first change of stage 5. The Policy Test does not take the env roots as input, so what sees it is only the success condition of stage 5 in `docs/setup/bootstrap.md`

## Verification

- Unit Test: `modules/s3/tests/policy.tftest.hcl` looks at the exact match of the document, and `tests/writers.tftest.hcl` looks at the input checks
- Policy Test: `plan.state_backend_write_deny` (`PLAN-SBW-00` to `12`; 08 is that the TLS deny is present, 09 is that there is no statement that is not a Deny, 10 is that the CI roles' IAM and the Key Policy limit the state objects to the same range, 11 is that creating is declared only while that instance's state key is being created, and 12 is that the exceptions to the write deny of the two output Buckets match the writer roles; it looks at each instance declared in each root's `state_backend.instances`), and `plan.resource_policy_exclusive` (`PLAN-RPE-00` to `03`; 00 is that the declared resources and policies are in the input, and 03 is that the number of statements in the Bucket Policies of the two output Buckets matches the declaration; 03 does not target the state Bucket's Bucket Policy. It confirms that the declared Bucket Policy points at the state Bucket, and that the declared one is the only `aws_s3_bucket_policy` that points at the state Bucket (or whose target is not determined in the plan). A Bucket has one Bucket Policy, and a resource outside the declaration that points at the same Bucket replaces it, so a document `plan.state_backend_write_deny` does not read could become the real one)
- Contract Test: apply, apply_identity, unlock_identity and unlock of `ci_role_arns` and `bootstrap_executor_user_name` reach the exceptions of `modules/s3`
- Procedure: in the success condition of stage 5, `delete-object` on a nonexistent object key by a principal not in the exception returns `AccessDenied` (`docs/setup/bootstrap.md`)

## Consequences

- `ci_role_arns` requires `apply` (a breaking change to the public contract)
- After stage 5, only the lock release role (the CI path) can delete a leftover lock file
- Bootstrap of a new account sets `bootstrap_executor_user_name` at stage 3 and removes it at the first change of stage 5

## Conditions for revisiting

- When a consumer that needs writes by service principals uses `modules/s3`
- When the principals that release the lock, or the number of roots, change (repository-wide/ADR-0604 decisions 5 and 9)
- When the names of the roots' object keys (repository-wide/ADR-0604 decision 7) change
- When a writer that names the state key by alias or key ID is needed (decision 5)
- When the disagreement in the S3 documentation (decision 5) is resolved
