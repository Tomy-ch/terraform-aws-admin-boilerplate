# ADR-0102: Fix the push role's permissions to the vocabulary of push and reading scan results

- Status: Accepted
- Date: 2026-11-19
- Scope: image-registry
- Related: repository-wide/ADR-0301, repository-wide/ADR-0402, repository-wide/ADR-0601

## Context

The push role is a credential that can place the images that run in production. With Actions other than push, it could remove the effect of immutable tags (delete a tag with `ecr:BatchDeleteImage` and then push with the same tag), loosen settings (`ecr:PutImageTagMutability`, `ecr:SetRepositoryPolicy`), or create repositories outside this use case (`ecr:CreateRepository`). repository-wide/ADR-0601 (change-delivery-path) decision 22 limits the triggering side's credentials to what the operations of decision 20, the push of artifacts, and reading scan results before deployment require.

## Decision

1. Fix the push role's Allow to the following two statements. Do not let the user choose.
   - On the repository's ARN: `ecr:BatchCheckLayerAvailability`, `ecr:BatchGetImage`, `ecr:CompleteLayerUpload`, `ecr:InitiateLayerUpload`, `ecr:PutImage` and `ecr:UploadLayerPart` (the Amazon ECR User Guide example of push to a single repository), and `ecr:DescribeImages` and `ecr:DescribeImageScanFindings` (the triggering side reads scan results before deployment)
   - On Resource `"*"`: `ecr:GetAuthorizationToken`. This Action has no resource-level permissions (Service Authorization Reference. repository-wide/ADR-0301 decision 9)
2. Check by exact match against the set above. Do not check by a list of denied Actions, because that misses Actions AWS adds.
3. Fix the role's inline policy to this one and its managed policies to empty, with exclusive resources.

## Alternatives considered

### Option A: The user chooses the permission vocabulary (`["push", "read-findings"]`)

There is effectively one choice, and it only adds a knob.

### Option B: AWS's example for all repositories (`repository/*`)

Splitting roles per repository loses its point.

## Guarantee scope

- Guaranteed: the push role has no ECR Action outside the vocabulary and no Action on other repositories
- Not guaranteed: that the vocabulary is exactly sufficient for a real push by docker, buildx and cosign (only visible in a real push)

## Verification

- Policy Test (`plan.image_registry_publisher`): exact match of the set of Allow Actions (`PLAN-PUB-01`); that the Resource of the push Actions is only the ARN of the repository of the same instance (`PLAN-PUB-02`); that the statement on Resource `"*"` is only `ecr:GetAuthorizationToken` (`PLAN-PUB-03`); exclusive resources (`PLAN-PUB-04`); that the push role's permissions boundary is `<name_prefix>-ci-boundary-image-registry-<logical-name>` for a repository of the project that holds the key (the logical name is taken from the name of the repository of the same instance), and the key-holding project's `<name_prefix>-ci-boundary-image-registry` for a repository of a provisioned project, and that the role's name starts with the repository's `<name_prefix>-ecr-` (`PLAN-PUB-05`. deployment-identity/ADR-0201 decisions 14 and 15)
- Policy Test (`plan.iam_action_wildcard`): `ecr:GetAuthorizationToken` is declared in `resource_wildcard_actions` of `conftest/plan/decl.json` (`PLAN-IAM-03`)

## Consequences

The triggering side can read scan results with `DescribeImageScanFindings`. Whether reading ENHANCED findings requires Inspector permissions has not been confirmed.

## Conditions for revisiting

- When a real push shows that an Action outside the vocabulary is required
- When it is decided that the triggering side reads scan results from Security Hub or Inspector
