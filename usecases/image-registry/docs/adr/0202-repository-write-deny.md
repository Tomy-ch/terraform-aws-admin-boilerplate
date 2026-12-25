# ADR-0202: The repository policy has no Allow, and denies writes by anyone other than the push role and the deletion of images

- Status: Accepted
- Date: 2026-11-19
- Scope: image-registry
- Related: repository-wide/ADR-0301, image-registry/ADR-0102

## Context

Access to an ECR repository is decided by the combination of the IAM policies of the same account and the repository policy. Pull from the repository is held through IAM by the Execution Role of the Compute in the same account (#94. There is no cross-account pull). Immutable tags stop overwriting the same tag, but do not stop deleting a tag and then pushing with the same tag. If another principal in the same account obtains write permissions through IAM, it can place images without going through the push role.

## Decision

1. The repository policy has no Allow.
2. It has the following two Denies. The Principal is the account (`arn:<partition>:iam::<account>:root`).
   - Deny `ecr:CompleteLayerUpload`, `ecr:InitiateLayerUpload`, `ecr:PutImage` and `ecr:UploadLayerPart` to principals whose `aws:PrincipalArn` is not that repository's push role
   - Deny `ecr:BatchDeleteImage` without conditions. Only the lifecycle policy deletes images
3. There is one repository policy per repository, and it is placed in the same file as the repository. KICS 69e7c320 checks only the policies in the same file.
4. The statements of decision 2 have neither `Resource` nor `NotResource`. A statement takes effect only on the repository the repository policy is attached to.

## Points that deviate from the official recommendation (repository-wide/ADR-0207 decision 11)

- The official recommendation deviated from: every statement in the examples in "Private repository policy examples" of the Amazon ECR User Guide has `"Resource": "*"`
- The reason for deviating: ECR's SetRepositoryPolicy rejects a repository policy whose statement has `Resource` with `InvalidParameterException` (Invalid repository policy provided), even when the value is `"*"` and even for an Allow statement of the same shape as the example. It accepts the same statement with `Resource` removed
- The use-case constraint: to place the two Denies of decision 2 on the repository, the document must be one SetRepositoryPolicy accepts
- Impact: none of security, availability and cost changes. A repository policy statement takes effect only on that repository, whether or not it has `Resource`
- Alternatives: `"Resource": "*"` in the shape of the example (ECR does not accept it). Deny only through IAM without placing a repository policy (Option A. It cannot stop writes and deletion by principals in the same account)
- Conditions for revisiting: when ECR starts accepting `Resource` in repository policy statements (return to the shape of the example)

## Alternatives considered

### Option A: Do not place a repository policy

Writes and deletion are possible with IAM permissions of the same account alone. KICS 69e7c320 reports a finding.

### Option B: Make the Principal `"*"`

It also covers principals outside the account, but Trivy AVD-AWS-0032 treats Principal `"*"` as a finding without looking at the Effect, and a suppression is needed. Principals outside the account cannot write in the first place, because there is no Allow.

## Guarantee scope

- Guaranteed: as the shape of the repository policy, writes by anyone other than the push role and the deletion of images are denied
- Not guaranteed: that the two Denies of decision 2, with the account as Principal, deny actual `ecr:PutImage` and `ecr:BatchDeleteImage` requests of IAM principals. That the Deny of `ecr:BatchDeleteImage` does not stop deletion by lifecycle. Neither is confirmed in real AWS. What the Unit Test and the Policy Test check is the shape of the repository policy statements

## Verification

- Unit Test: `repository_policy_names_this_repository_and_publisher` in `internal/repository/tests/repository.tftest.hcl`
- Policy Test (`plan.image_registry`): the absence of Allow (`PLAN-ECR-07`), the Action, Principal and condition shape of the write Deny (`PLAN-ECR-08`), the deletion Deny (`PLAN-ECR-09`), that neither statement has `Resource` or `NotResource` (`PLAN-ECR-08` and `09`. Decision 4), one per repository (`PLAN-ECR-10`)
- Security: KICS 69e7c320, Trivy AVD-AWS-0032, Checkov CKV_AWS_32

## Consequences

Deleting an image by hand requires a Pull Request that changes the repository policy.

## Conditions for revisiting

- When pull from another account is handled (when #94 changes)
- When real AWS shows that the Deny of decision 2 does not take effect, or that it stops lifecycle
- When ECR starts accepting `Resource` in repository policy statements (remove decision 4 and return to the shape of the official example)
