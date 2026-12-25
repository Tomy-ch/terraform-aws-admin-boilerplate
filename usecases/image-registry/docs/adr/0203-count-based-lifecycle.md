# ADR-0203: Lifecycle expires tagged images by count only, and a reduction of the count is an irreversible change

- Status: Accepted
- Date: 2026-11-19
- Scope: image-registry
- Related: repository-wide/ADR-0207, repository-wide/ADR-0604, image-registry/ADR-0202

## Context

Security Hub ECR.3 requires a lifecycle policy to exist, and does not look at its content. There is no official recommendation for the retention amount. It is decided by the user's rollback depth and release frequency (the retention requirement of repository-wide/ADR-0207 decision 8). Signatures and attestations can be placed as OCI 1.1 referrers in untagged manifests. When lifecycle deletes the subject, ECR also deletes the referrers.

## Decision

1. There is one lifecycle policy per repository, with one rule: `tagStatus = "tagged"`, `tagPatternList = ["*"]`, `countType = "imageCountMoreThan"`, `countNumber = retained_images`, `action = expire`.
2. Have no untagged rule and no age-based rule.
3. `retained_images` is a required input with no default, and is an integer of 2 or more. The lower bound of 2 is an independent judgment (repository-wide/ADR-0207 decision 4). With 1, you cannot return to the previous version.
4. A change that reduces the count is an irreversible change (repository-wide/ADR-0604 decision 12). Deleted images do not come back. `aws_ecr_lifecycle_policy` is declared as a protection target, and a reduction does not pass without a declaration permitting it.

## Alternatives considered

### Option A: Add a rule that expires untagged images by age

It can delete referrers before their subject. It deletes images pushed only by digest (which have no tag), and can break the pull of running Tasks.

### Option B: Expire by age (`sinceImagePushed`)

In a repository whose releases have stopped, the only running version is deleted.

### Option C: Move to archive (`transition`)

Images in archive cannot be pulled, which breaks rollback. The minimum retention period delays deletion.

## Guarantee scope

- Guaranteed: lifecycle keeps the `retained_images` newest tagged images (as the shape of the rule)
- Not guaranteed: that images referenced by running Tasks are not deleted. Anyone holding the push role can delete the running version and the rollback target version without going through the denial of `ecr:BatchDeleteImage` (image-registry/ADR-0202), by pushing `retained_images` new tags. That referrers are not counted

## Verification

- Unit Test: `lifecycle_keeps_retained_tagged_images` in `internal/repository/tests/repository.tftest.hcl`, and the rejection of counts in `tests/validation.tftest.hcl`
- Policy Test (`plan.image_registry`): the shape of the rule and the lower bound of the count (`PLAN-ECR-05`), one per repository (`PLAN-ECR-04`). `plan.stateful_protection`: reduction of the count (`PLAN-STATE-09`)

## Consequences

The user decides the count from how long the Compute Service can reference old versions (the rollback depth).

## Conditions for revisiting

- When ECR gains a mechanism that protects images referenced by running Tasks from lifecycle
- When it turns out that referrers are counted in the `tagged` count
