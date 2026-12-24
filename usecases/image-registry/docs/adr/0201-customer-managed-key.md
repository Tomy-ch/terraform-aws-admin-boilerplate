# ADR-0201: Encrypt repositories with one CMK per account

- Status: Accepted
- Date: 2026-11-19
- Scope: image-registry
- Related: repository-wide/ADR-0207, repository-wide/ADR-0301, repository-wide/ADR-0501

## Context

ECR's default encryption is AES256, and FSBP and the CIS AWS Foundations Benchmark do not fail it. ECR.5 (encryption with a CMK) is not part of FSBP. On the other hand, among this repository's Security tools, Checkov (CKV_AWS_136) and KICS (0e32d561) require a CMK, and AES256 needs two suppressions. The encryption setting cannot be changed after the repository is created.

## Decision

1. Encrypt repositories with `encryption_type = "KMS"` and the CMK this use case holds (`modules/kms`). Do not make the encryption method an input.
2. There is one key per account, and every repository this call creates (including the repositories of other project tokens in decision 5) shares it.
3. The key's Key Policy allows `kms:CreateGrant` and `kms:DescribeKey` via ECR (`kms:ViaService = ecr.<region>.amazonaws.com`) only to the role of the input `registry_manager_role_arn` (`via = "ecr"` of `modules/kms`). ECR creates grants with the permissions of the repository's creator (Amazon ECR User Guide "Encryption at rest"). The grant retirement (`kms:RetireGrant`) that ECR sends on repository deletion does not take effect in a Key Policy, so it is not placed in the Key Policy. It is required via ECR on the IAM side of the principal that deletes the repository (AWS KMS Developer Guide "Retiring and revoking grants").
4. Pass `aws.shared_key` to the `modules/kms` call that creates the shared key. Use `aws.repository` for the `project` repository itself, and `aws.project_repository` for the `project_repositories` repositories themselves. The resources created with `aws.shared_key` are limited to the key, the Key Policy and the alias, and the resources created with the latter two aliases are limited to `aws_ecr_repository`. The repository policy and lifecycle, and the push role and its permissions, are created with the default provider. The caller passes to each alias a provider that uses the same account, region and role as the default provider and has the same common tags. The provisioned pair of ownership tags used as a permission condition is added only to the default tags of the alias that creates the resources that condition protects (repository-wide/ADR-0204 decision 5).
5. One call can hold, in addition to the repository of the `project` token, the repositories of other project tokens passed in the input `project_repositories`. The repository's name is `<token>-<env>/<logical-name>`, the push role's name is `<token>-<env>-ecr-publish-<logical-name>`, and the names of the key and the alias are derived from `project` (the one key of decision 2). A token follows the same rules as `project` and differs from `project`. There is no input that receives a key from outside. When a repository of a new token is added after the transfer, it is added to the call that holds the transferred key (keeping a single writer of the key and the alias). When the service platform repository newly creates a shared key and repositories with a dedicated token before the transfer, it passes that token to `project` and adds the pair of ownership tags to `aws.shared_key` and `aws.repository`. After the transfer, it passes the inherited token to `project`, and does not add the ownership pair to the `aws.shared_key` and `aws.repository` used for the shared key and that token's repositories. It passes the dedicated token for new creation to `project_repositories`, and adds the ownership pair only to `aws.project_repository`. A call that adds the ownership pair to this alias limits the repositories placed in `project_repositories` to that dedicated scope.

## Alternatives considered

### Option A: Make AES256 explicit

It is not a deviation from the official recommendation, but it needs suppressions for Checkov and KICS. A finding that a value can satisfy is not suppressed (repository-wide/ADR-0501 decision 13). It also does not satisfy ECR.5.

### Option B: The AWS managed key (`aws/ecr`)

Checkov passes, but KICS requires a CMK ID. The Key Policy cannot name the principals that use the key.

### Option C: One key per repository

The cost scales with the number of repositories, and the guarantee does not increase.

### Option D: An input that receives an existing key from outside

The form that takes the key's ARN, or looks up the alias from the token of the side that holds the key. Whether the key has a single writer, and the role the Key Policy allows to create grants, can diverge between calls. If the call that holds the key is mistakenly switched to the receiving side, the key, alias and Key Policy in the state become targets of deletion.

### Option E: A variable that passes tags to the key

The form that adds a tags variable to image-registry and `modules/kms`. It falls under the per-kind tag input of repository-wide/ADR-0204 decision 5.

## Guarantee scope

- Guaranteed: repositories are encrypted with this use case's CMK, and the Key Policy limits the principal allowed `kms:CreateGrant` via ECR to the role the input `registry_manager_role_arn` points to
- Guaranteed: the repositories of `project` and `project_repositories` use the same one key. Within this use case, the resources that use `aws.shared_key` are limited to the key, the Key Policy and the alias, and the resources that use `aws.repository` and `aws.project_repository` are each limited to the `aws_ecr_repository` defined in decision 4.
- Not guaranteed: that ECR can create grants with this shape of Key Policy at the request of the role the caller specified in `registry_manager_role_arn` (the apply role in this repository's workload root, and the resource role after the transfer to the service platform repository). That ECR creates a per-repository grant on repository creation and retires it on deletion. Neither is confirmed in real AWS. What the Unit Test and the Policy Test check is the statements of the Key Policy
- Not guaranteed: that the account, region, role and default tags of the provider the caller passes to each alias satisfy decision 4, that the caller assigns the tokens and providers before and after the transfer as decision 5 says, or preventing the caller from using those providers for other purposes too.

## Verification

- Unit Test: `roles_via_ecr` in `modules/kms/tests/policy.tftest.hcl` checks the statements of the Key Policy
- Unit Test: `tests/naming.tftest.hcl` checks that the repositories of two tokens are encrypted with the same key ARN, that there is one key and one alias, and that the alias is derived from `project`
- The Contract Test pins a call that passes the default provider and the three aliases, and the shape of the existing outputs when `project_repositories` is omitted. The provider assignment check confirms that each definition of the key, the Key Policy, the alias, the repositories themselves of the two kinds of tokens, the repository policy and lifecycle, and the push role and its permissions resolves to the provider of decision 4, including the passing to child modules.
- Policy Test (PLAN-ECR-13 of `plan.image_registry`): takes the name prefix of the role allowed to create grants from the alias of the key of the same instance
- Policy Test (`plan.kms_key_policy`): the delegation and the shape of the Principal in the Key Policy (`PLAN-KMS-*`)
- Security: Checkov CKV_AWS_136, KICS 0e32d561, Trivy AVD-AWS-0033

## Consequences

The cost of the key and a KMS request on every push and pull are incurred. If the IAM of the principal that deletes a repository lacks `kms:RetireGrant` via ECR, ECR's grant retirement is denied, the grant remains, and it counts toward the key's grant limit (Amazon ECR User Guide "Encryption at rest"). The apply role of this repository's workload root does not delete repositories, so it does not hold this permission (deployment-identity/ADR-0201 decision 13). The resource role of the service platform repository is also not given deletion of resident repositories (deployment-identity/ADR-0003 decision 4).

## Conditions for revisiting

- When ECR allows changing the encryption setting
- When the Security tools no longer treat AES256 as a finding
