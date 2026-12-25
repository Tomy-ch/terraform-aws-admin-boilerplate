# image-registry

A use case that stores, in one environment account, the container images pushed by the triggering side (the CI of an application that uses GBp). It owns ECR private repositories and the push roles that the triggering side assumes. It is a layer placed in the account regardless of whether an application exists, and it is called from the workload root of each environment account (dev / stg / prd) (#94. No account for shared infrastructure is set up. [image-registry/ADR-0001](docs/adr/0001-workload-root-in-each-environment-account.md)).

## Problem solved

The images that Task definitions specify by digest ([ADR-0601](../../docs/adr/0601-change-delivery-path.md) decisions 20-23) need a place to live. That place needs the following.

- The same tag does not point to a different image (immutable tags)
- Images are scanned at push time and for vulnerabilities published afterwards
- Only the triggering side's push role can write images, and only lifecycle deletes images
- The triggering side can push without holding long-term access keys

## Execution form and network boundary

It consists only of an AWS managed service (ECR) and runs no code. The triggering side assumes the push role through GitHub Actions OIDC and pushes to the public ECR endpoint. The path through which Compute Tasks pull (the VPC Endpoints `ecr.api` and `ecr.dkr`, and the S3 gateway) is owned by `private-aws-access`.

## Public contract

| Input | Type | Meaning |
| --- | --- | --- |
| `project` | `string` (lowercase letters and digits, up to 20 characters) | The first token of names. It does not contain a cloud-kind name (`cloud_words` of `modules/project-token`) even as a substring ([ADR-0210](../../docs/adr/0210-project-token-names-role-not-cloud.md)) |
| `env` | `string` (`dev` / `stg` / `prd`) | The second token of names. Workloads are not placed in the management account, so `admin` is not accepted |
| `repositories` | `map(object({ retained_images = number, publisher = object({ owner, owner_id, repository, repository_id, environment }) }))` | The key is a logical name (lowercase letters, digits, hyphens, up to 20 characters). The repository becomes `<project>-<env>/<logical-name>`. `retained_images` is the number of tagged images to keep (an integer of 2 or more). `publisher` is the GitHub repository (owner, name, and immutable numeric IDs) and environment allowed to push to that repository |
| `github_oidc_provider_arn` | `string` (the ARN of the GitHub Actions OIDC provider) | `github_oidc_provider_arn` of `deployment-identity` |
| `registry_manager_role_arn` | `string` (an IAM role ARN) | The role that applies this use case (the workload root's apply role). The repository encryption key allows creating and retiring grants through ECR only for this role |
| `permissions_boundary_arn` | `string` (a customer managed policy ARN) | The permissions boundary attached to the push roles of `project_repositories`. `image-registry` in `permissions_boundary_arns` of `deployment-identity` (a boundary dedicated to the service infrastructure repository, which allows only the repositories and push roles of the handed-off token). Only policies in this account are accepted. A push role whose `project_repositories` token differs from the handed-off token cannot push under this boundary |
| `repository_permissions_boundary_arns` | `map(string)` (values are customer managed policy ARNs) | The permissions boundary attached to the push role, per logical name in `repositories`. `image-registry-<logical-name>` in `permissions_boundary_arns` of `deployment-identity`. The keys must be the same set as the keys of `repositories` (an output precondition fails on any excess or shortfall). Only policies in this account are accepted |
| `project_repositories` | `map(map(object(...)))` (values have the same shape as `repositories`. Empty by default) | The outer key is another project's token (the same shape as `project`, with a value different from `project`), and the inner key is a logical name. The repository becomes `<token>-<env>/<logical-name>` and the push role becomes `<token>-<env>-ecr-publish-<logical-name>`, encrypted with the same single key as the `project` repositories ([image-registry/ADR-0201](docs/adr/0201-customer-managed-key.md) decision 5). The outer key does not contain a cloud-kind name (`cloud_words` of `modules/project-token`) even as a substring ([ADR-0210](../../docs/adr/0210-project-token-names-role-not-cloud.md) decision 4) |

| provider | Meaning |
| --- | --- |
| `aws` | Creates the lifecycle policies, repository policies, push roles, and their permissions. The repositories themselves are created with the two aliases below |
| `aws.shared_key` | Creates only the key, Key Policy, and alias. Pass a provider with the same account, region, and role as `aws`. A caller that creates a new shared key with a dedicated token before the transfer adds the ownership tag pair to this provider's default tags. A caller that passes a token inherited through the transfer to `project`, and a caller that has not been handed an ownership tag pair, pass the same provider as `aws` ([image-registry/ADR-0201](docs/adr/0201-customer-managed-key.md) decisions 4 and 5) |
| `aws.repository` | Creates only the repositories themselves (`aws_ecr_repository`) of `repositories` (the `project` token). Pass a provider with the same account, region, and role as `aws`. A caller that creates new ones with a dedicated token before the transfer adds the ownership tag pair to this provider's default tags. A caller that passes a token inherited through the transfer to `project`, and a caller that has not been handed an ownership tag pair, pass the same provider as `aws` ([image-registry/ADR-0201](docs/adr/0201-customer-managed-key.md) decisions 4 and 5) |
| `aws.project_repository` | Creates only the repositories themselves of `project_repositories` (other tokens). A caller that adds repositories of a token for new creation after the transfer adds the ownership tag pair to this provider's default tags and limits `project_repositories` to that token. Other callers pass the same provider as `aws` (decisions 4 and 5 of the same) |

| Output | Consumer |
| --- | --- |
| `repositories` | `arn` and `url` per logical name. `url` is the push destination for the triggering side and the image input of Compute use cases (the triggering side writes the digest into the Task definition revision. [ADR-0601](../../docs/adr/0601-change-delivery-path.md) decisions 20-23). `arn` is the Resource of the pull permission of a Compute use case's Execution Role |
| `publisher_role_arns` | The ARN of the push role per logical name. The triggering side's workflow assumes it |
| `project_repositories` | `arn` and `url` per token of `project_repositories` and per logical name. Used the same way as `repositories` |
| `project_publisher_role_arns` | The ARN of the push role per token of `project_repositories` and per logical name |

It does not own log locations. ECR has no Log Group, and API records are owned by CloudTrail (`security-tooling`, `audit-evidence`). It also does not accept a notification target for infrastructure alarms. This is because it has no metrics that infrastructure alarms target ([ADR-0102](../../docs/adr/0102-use-case-centric-scope.md) decision 25).

### Supply contract (responsibilities of the triggering side)

- Tags are `<version>-<sha>`. Do not re-push the same tag. ECR does not check the tag shape, so the triggering side keeps the shape. The only thing this use case guarantees is that the same tag does not point to a different digest
- Signatures and attestations are placed in the same repository as OCI 1.1 referrers. The tag scheme (`sha256-<digest>.sig`) is not used
- The triggering side decides whether a deployment is allowed (scan results, signature verification). The push role can read scan results for that purpose
- The GitHub environment passed to `publisher.environment` is protected in the triggering side's repository. Set required reviewers, and limit the deployment branch policy to protected branches or tags. The push role's trust condition looks only as far as the environment name, so an unprotected environment lets anyone who can write to that repository push

## What it owns

- The encryption key (`modules/kms`). One per account, shared by all repositories of `repositories` and `project_repositories`. Created with the provider alias `aws.shared_key`. The alias `alias/<project>-<env>-ecr` is a public name, and `deployment-identity` limits the apply role's alias operations to the full ARN of this name (deployment-identity/ADR-0201 decision 13), so changing it drops that permission (`tests/naming.tftest.hcl`)
- For each item of `repositories` and `project_repositories` (`internal/repository/`)
  - A private repository. Immutable tags (`IMMUTABLE`, no exclusions), KMS encryption with the key, scan on push, `force_delete = false`
  - A lifecycle policy. Keeps `retained_images` tagged images and deletes the oldest first. It has no rule for untagged images ([image-registry/ADR-0203](docs/adr/0203-count-based-lifecycle.md))
  - A repository policy. It has no Allow, and denies writes by anyone other than the push role and image deletion (`ecr:BatchDeleteImage`) ([image-registry/ADR-0202](docs/adr/0202-repository-write-deny.md))
  - A push role (`<project>-<env>-ecr-publish-<logical-name>`. `deployment-identity` uses the name to build the apply role's permissions with full ARNs. [deployment-identity/ADR-0201](../deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 13). The trust condition is limited to the immutable-format `sub` and IDs of `publisher` ([ADR-0602](../../docs/adr/0602-bootstrap-and-ci-authentication.md) decision 19, [image-registry/ADR-0101](docs/adr/0101-publisher-trust.md)), and the permissions are limited to the push vocabulary ([image-registry/ADR-0102](docs/adr/0102-publish-permission-vocabulary.md)). Inline policies and managed policies are fixed with exclusive resources, and a permissions boundary is attached (for `repositories`, the value for that logical name in `repository_permissions_boundary_arns`; for `project_repositories`, `permissions_boundary_arn`)

## supported / unsupported

supported:

- A configuration with multiple repositories, each with its own push role, in one environment account
- One triggering side (a pair of GitHub repository and environment) per repository
- Placing signatures and attestations as OCI 1.1 referrers
- A configuration that adds repositories of another project's token to the call that owns the key and encrypts them with the same key (when, after the transfer, the receiving side creates repositories for a new token)

unsupported:

- Receiving the key from outside (a configuration that encrypts repositories with a key created by another call). To keep a single writer of the key and alias, repositories of other tokens are added to the call that owns the key ([image-registry/ADR-0201](docs/adr/0201-customer-managed-key.md) decision 5)
- Passing tags to the key or repositories through variables that differ from other resources ([ADR-0204](../../docs/adr/0204-no-generic-escape-hatch.md) decision 5). Ownership tags are attached only to the resources that the condition protects, through the default tags of the aliases of decision 4 (`aws.shared_key`, `aws.repository`, `aws.project_repository`)

- Pull and push from another account (#94. Each environment account owns its own repositories)
- Tag overwriting (`MUTABLE`) and tag exclusion filters (`IMMUTABLE_WITH_EXCLUSION`)
- Tag-scheme signatures (`sha256-<digest>.sig`). They collide with immutable tags and are also counted toward the lifecycle count
- Cross-region and cross-account replication. Images differ per env, and they are pushed to each account. Preparedness for a regional outage is re-pushing by the triggering side
- Pull through cache and repository creation templates. Both create repositories outside this use case, and their defaults are `MUTABLE` and AES256
- This use case owning the registry scanning configuration. There is one configuration per account x region, and it is not owned by this use case ([image-registry/ADR-0301](docs/adr/0301-registry-scanning-owned-by-account-baseline.md))
- Notification of scan results
- Enabling Inspector. Scan types and regions are decided by [security-tooling/ADR-0401](../security-tooling/docs/adr/0401-inspector-scan-types-by-organizations-policy.md), and the Organizations policy that distributes enablement and disablement is owned by `organization-baseline`
- Triggering sides other than GitHub Actions

## What it does not guarantee

- That the tag shape is `<version>-<sha>` (supply contract)
- That callers pass to the three aliases providers with the same account, region, and role as `aws`, that they assign tokens and providers before and after the transfer as decision 5 states, and that they do not create resources for other purposes with a provider to which the ownership tag pair was added
- That images referenced by running Tasks are not deleted. Pushing new versions beyond `retained_images` deletes versions even if a Service still references them. Anyone holding the push role can delete the running version and the rollback version by continuously pushing new tags, without going through the denial of `ecr:BatchDeleteImage`
- Verifying the shape of the triggering side's role trust conditions outside the declared roles. `plan.publisher_trust` checks only the roles in `publisher_trust.roles` of `conftest/plan/decl.json`. It does not check roles added in an env root either
- That the triggering side's environment is protected. The deployment branch policy and approvals of the GitHub environment are owned by the triggering side's repository ([ADR-0602](../../docs/adr/0602-bootstrap-and-ci-authentication.md) decision 19). The setup procedure is [`docs/setup/image-registry.md`](../../docs/setup/image-registry.md)
- That this use case's repositories are continuously scanned. This depends on the registry scanning configuration and on Inspector being enabled ([image-registry/ADR-0301](docs/adr/0301-registry-scanning-owned-by-account-baseline.md))
- That Inspector is enabled (depends on the enablement policy of `organization-baseline`)
- There is no test that verifies the following on real AWS
  - That a key grant is created per repository
  - That the repository settings, lifecycle policy, and repository policy statements stored in AWS have the shape this use case decided
  - That ECR retires the key grant when a repository is deleted

## Owners

This use case owns the key, repositories, lifecycle policies, repository policies, and push roles. It does not own the registry scanning configuration ([image-registry/ADR-0301](docs/adr/0301-registry-scanning-owned-by-account-baseline.md)). The push roles' permissions boundary is owned by `deployment-identity`, Inspector enablement by `security-tooling` (#473), the VPC Endpoints of the pull path by `private-aws-access`, and the pull permission by the Execution Role of Compute use cases.

## Dependent use cases and decision Issues

- Use cases: `deployment-identity` (`github_oidc_provider_arn`, the ARN of the apply role, `image-registry` and `image-registry-<logical-name>` in `permissions_boundary_arns`)
- External: GitHub Actions OIDC (the triggering side's repository and environment)
- Decision Issues: #94 (place ECR in each environment account), #95 (the digest supply path. [ADR-0601](../../docs/adr/0601-change-delivery-path.md) decisions 20-23)
- The workload root's apply role (`deployment-identity`) has the permissions to create and configure ECR, IAM, and KMS. The ECR repository part is held by `<project>-<env>-ci-apply-image-registry` and `-image-registry-read`, writes to push roles by `<project>-<env>-ci-apply-image-registry-roles` (`-roles-2`, `-roles-3`) with paired statements per logical name, and reads of push roles and the key part by the shared workload policy ([deployment-identity/ADR-0201](../deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 13). Creating key grants is allowed by `RolesViaEcrGrant` in the Key Policy, and `kms:CreateGrant` is not granted on the IAM side. The grant retirement (`kms:RetireGrant`) that ECR sends on repository deletion is sent with the credentials of the deleting principal and does not take effect through the Key Policy, so it is needed on the IAM side of the deleting principal (AWS KMS Developer Guide "Retiring and revoking grants"). The apply role does not delete repositories, so it does not have `kms:RetireGrant`

## Verification

- Unit Test (mock): `internal/repository/tests/` verifies the lifecycle document, the repository policy, the push role's trust condition, the Resource of its permissions and its permissions boundary, and input checks; `tests/naming.tftest.hcl` verifies names; `tests/validation.tftest.hcl` verifies input checks; `tests/contract.tftest.hcl` verifies public outputs; and `reference/tests/plan.tftest.hcl` verifies the reference values. The `RolesViaEcr` statement of the key's Key Policy is checked by the tests of `modules/kms`
- Policy Test (`make tf-policy`): against the plan of `reference/tests/policy-input.tftest.hcl`, `plan.image_registry` (`PLAN-ECR-*`) verifies one lifecycle policy and one repository policy per repository, a lifecycle that deletes only by count, `force_delete = false`, and the Deny shape of a repository policy without Allow; `plan.image_registry_publisher` (`PLAN-PUB-*`) verifies the exact match of the push role's Actions, the Resource, exclusivity, and the permissions boundary name; `plan.publisher_trust` (`PLAN-PUBTRUST-*`) verifies the shape of the trust condition; and `plan.stateful_protection` verifies deletion and replacement of repositories and lifecycle policies, shortening of the retained count (`PLAN-STATE-09`), and an unreadable count (`PLAN-STATE-10`). The list of Policies is in [`conftest/plan/README.md`](../../conftest/plan/README.md)
- Security (`make trivy-config` / `checkov` / `kics` / `semgrep`): immutable tags (Trivy AVD-AWS-0031, Checkov CKV_AWS_51, KICS d1846b12), per-repository scan on push (Trivy AVD-AWS-0030, Checkov CKV_AWS_163), CMK (Checkov CKV_AWS_136, KICS 0e32d561), public repository policy (Trivy AVD-AWS-0032, Checkov CKV_AWS_32), existence of a repository policy (KICS 69e7c320)
- Real-environment tests (Integration / E2E): none ([ADR-0401](../../docs/adr/0401-testing-policy.md)).

Failure modes that cannot be detected ([ADR-0401](../../docs/adr/0401-testing-policy.md)):

- Excess or shortfall in push Actions. Whether real pushes by docker, buildx, and cosign (referrer scheme) need Actions outside the vocabulary
- How the per-repository `scan_on_push` is treated under an ENHANCED registry. Whether it causes a perpetual diff in the plan
- That the repository policy's Deny (with the account as Principal) actually denies `ecr:PutImage` and `ecr:BatchDeleteImage` by the account's IAM principals. That the Deny on `ecr:BatchDeleteImage` does not stop deletion by lifecycle
- That ECR can create grants with the workload root's apply role. No check verifies this on the CI path, and it is noticed when an apply that adds a repository fails
- That `kms:RetireGrant` through ECR exists on the IAM side of the principal that deletes a resident repository. Without it, ECR's grant retirement is refused, the grant remains, and it counts toward the key's grant limit (Amazon ECR User Guide "Encryption at rest")
- That OCI 1.1 referrers are not counted toward the lifecycle `tagged` count

## Official implementation reference ([ADR-0206](../../docs/adr/0206-official-implementations-as-reference.md) decisions 7 and 8)

Reference date: 2026-11-19

- No ECR Registry module published by AWS / HashiCorp was found (the results of querying `https://registry.terraform.io/v1/modules/search` with `q` = `ecr` / `ecr-repository` / `container-registry` and `provider=aws` contain none of the namespaces `aws`, `aws-ia`, `hashicorp`, or `aws-samples`. 2026-11-19)
- Primary sources consulted: the AWS Provider 6.70.0 documentation for `aws_ecr_repository`, `aws_ecr_lifecycle_policy`, and `aws_ecr_repository_policy`; the Amazon ECR User Guide ([Image tag mutability](https://docs.aws.amazon.com/AmazonECR/latest/userguide/image-tag-mutability.html), [Image scanning](https://docs.aws.amazon.com/AmazonECR/latest/userguide/image-scanning.html), [Lifecycle policy parameters](https://docs.aws.amazon.com/AmazonECR/latest/userguide/lifecycle_policy_parameters.html), [Encryption at rest](https://docs.aws.amazon.com/AmazonECR/latest/userguide/encryption-at-rest.html), [Pushing an image (IAM)](https://docs.aws.amazon.com/AmazonECR/latest/userguide/image-push-iam.html)); Security Hub [ECR controls](https://docs.aws.amazon.com/securityhub/latest/userguide/ecr-controls.html) (ECR.1, ECR.2, ECR.3, ECR.5) and [FSBP](https://docs.aws.amazon.com/securityhub/latest/userguide/fsbp-standard.html) (including Inspector.2). The CIS AWS Foundations Benchmark has no items for ECR or Inspector

Adopted findings:

- Immutable tags (ECR.2). `IMMUTABLE` is set explicitly, with no exclusions
- Per-repository scan on push (ECR.1). Trivy AVD-AWS-0030 and Checkov CKV_AWS_163 are satisfied by value
- One lifecycle policy is placed (ECR.3)
- Push permissions are limited to the repository ARN, and only `ecr:GetAuthorizationToken` is placed in a separate statement with Resource `"*"` (the single-repository example in Pushing an image)
- Encryption with a CMK (ECR.5). The encryption setting cannot be changed after creation, so it is fixed from the start. The creator is allowed `kms:CreateGrant` and `kms:DescribeKey` in the Key Policy with `kms:ViaService = ecr.<region>.amazonaws.com` (Encryption at rest). The `kms:RetireGrant` that the User Guide requires in the repository creator's IAM policy does not take effect through the Key Policy, and is needed on the IAM side of the principal that deletes the repository (AWS KMS Developer Guide "Retiring and revoking grants")

Findings not adopted and reasons:

- A rule that deletes untagged images by age (the standard lifecycle example): signature and attestation referrers are deleted together with their subject, so it is not needed, and it could delete images pushed by digest only ([image-registry/ADR-0203](docs/adr/0203-count-based-lifecycle.md))
- Lifecycle archive (`transition`): archived images cannot be pulled, which breaks rollback
- `aws_ecr_account_setting`: registry policy and blob mounting are not used
- This use case owning the per-registry scanning configuration (the Image tag mutability page's "specifying it per private registry is a best practice", Inspector.2): there is one configuration per account x region, and it is not owned by this use case ([image-registry/ADR-0301](docs/adr/0301-registry-scanning-owned-by-account-baseline.md))

## Deviations from official recommendations ([ADR-0207](../../docs/adr/0207-default-value-policy.md) decision 11)

The repository policy statements have no `Resource`. This departs from the repository policy examples in the ECR User Guide (every statement has `"Resource": "*"`). [image-registry/ADR-0202](docs/adr/0202-repository-write-deny.md) owns the reason for departing, its impact, and the review condition. It follows Security Hub ECR.1, ECR.2, ECR.3, and ECR.5. The registry scanning configuration that Inspector.2 checks and Inspector enablement are outside what this use case owns. That the key's Key Policy removes cryptographic operations from the delegation to the account is owned by "Deviations from official recommendations" in [`modules/kms`](../../modules/kms/README.md).

Suppressions of Security tools ([ADR-0501](../../docs/adr/0501-development-tooling-composition.md) decision 13):

- Checkov CKV_AWS_393 (the push role in `internal/repository/publisher.tf`): Checkov does not accept GitHub's immutable-format `sub` (`repo:<owner>@<id>/<repo>@<id>`) as a repo shape. `PLAN-PUBTRUST-06` and `08` check the same invariants (absence of wildcards, agreement between `sub` and IDs)
- KICS e592a0c5 (IAM Access Analyzer) and e38a8e0a (tag): the same reason as other modules (the responsibility of `account-baseline`, [ADR-0204](../../docs/adr/0204-no-generic-escape-hatch.md) decision 5). The reasons and withdrawal conditions are at the top of each file

## Versions

- Terraform is `>= 1.9.0, < 2.0.0`. The lower bound is required because variable validation reads other variables (`project`, read by the validation of `project_repositories`) (since 1.9.0). The reference declaration is `>= 1.11.0` because the tests require `override_during` (since 1.11.0)
- For the AWS Provider lower bound, each `versions.tf` declares the version derived from the arguments and behaviors used by the main module, the internal modules, and the reference respectively (ADR-0205 decision 7). The versions used in tests and the reference lock are owned by the canonical source in `providers/`
