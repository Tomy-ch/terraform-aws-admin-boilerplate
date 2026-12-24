# ADR-0101: Limit trust conditions to an immutable-format environment sub and the repository and owner IDs

- Status: Accepted
- Date: 2026-10-25
- Scope: deployment-identity
- Related: repository-wide/ADR-0602, repository-wide/ADR-0402, repository-wide/ADR-0206, repository-wide/ADR-0102

## Context

repository-wide/ADR-0602 (bootstrap-and-ci-authentication) decision 14 limits each role's trust condition with the environment claim of GitHub Actions OIDC, checks `aud`, the repository, the environment name, and the unchanging IDs of the repository and owner by exact match, and requires the use-case ADR to record the claims and AWS condition keys used. Decision 15 of the same forbids wildcards.

For repositories created after 2026-07-15, GitHub makes `sub` the immutable format, which adds numeric IDs to the owner and repository names. Earlier repositories keep the old format (`repo:<owner>/<repo>:...`) until they opt in. GitHub's documentation shows only a `ref`-form `sub` as an example of the immutable format, and its only environment-form examples are in the old format.

## Decision

1. The trust condition is one statement, with the Principal being the account's GitHub Actions OIDC provider and the Action being `sts:AssumeRoleWithWebIdentity`. Use only the `StringEquals` condition operator.
2. Fix the condition keys and values as follows. Condition keys are limited to those in the GitHub table of "Available keys for OIDC federation" in the IAM User Guide. In that table, `repository_id` and `repository_owner_id` are usable only in trust conditions (Available in session is No).

   | Condition key | Value |
   | --- | --- |
   | `token.actions.githubusercontent.com:aud` | `sts.amazonaws.com` |
   | `token.actions.githubusercontent.com:sub` | `repo:<owner>@<owner_id>/<repo>@<repo_id>:environment:<environment>` |
   | `token.actions.githubusercontent.com:repository_id` | The repository ID |
   | `token.actions.githubusercontent.com:repository_owner_id` | The owner ID |

3. The environment name is fixed to `<env>-<role>` (the role being the role column of the README role table) for each of this repository's CI roles (deployment-identity/ADR-0001 (ci-roles-in-management-account) decision 1), and is not input. Users cannot break the separation of environments per CI role of this repository. The environments of the service platform repository's CI roles follow deployment-identity/ADR-0003 (service-ci-roles) decision 2 (the apply backend role and the resource role trust the same apply environment).
4. The OIDC provider's audience is limited to the single value `sts.amazonaws.com`, and `thumbprint_list` is not set.
5. Do not handle the old-format `sub` or GitHub Enterprise Server (unsupported in `README.md`).
6. Deployment branch policies are matched against `GITHUB_REF`, and the ref of a job triggered by a Pull Request is `refs/pull/<number>/merge` (GitHub documentation: <https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments>, <https://docs.github.com/en/actions/reference/workflows-and-actions/events-that-trigger-workflows>). The plan environment allows this ref in addition to protected branches, and the environments of the other CI roles do not. The environment of the ops-migrate plan role (ops-plan) is not a plan environment and does not allow this ref (repository-wide/ADR-0606 decision 12). The environments of the three ops-migrate roles allow only that env's deploy branch. The declaration of protection settings (repository-wide/ADR-0603 (branch-protection-and-required-checks) decision 4) holds the declaration of environments.
7. The real token's `sub` takes the environment form of decision 2. The trust condition checks exact match with `StringEquals`, so if the shape differs, the CI assume fails and the jobs that use that role fail. The success or failure of that assume holds the check of this shape.
8. While the repository is being renamed, the `sub` value is two strings: the name after the rename and the name before it (an array of `StringEquals` values; matching either passes). The two differ only in the name part, and the owner name, both IDs and the environment name are the same. `repository_id` and `repository_owner_id` stay limited to one value each, so even if another repository takes the old name, its token is rejected by ID. The old name is taken in the input `github.previous_repository`. Before the rename, apply the two-name trust condition to every account that holds this repository's CI roles. After the rename, remove the old name only after confirming, in each account, that an assume with the real token `sub` of the new name succeeds, that there is no assume with the `sub` of the old name, and that every CI role's trust condition carries the new name string. For a role not started since the rename, the assume at its next start holds the confirmation, as in decision 7. If the order is reversed, at the moment of the rename no account's CI roles can be assumed, and every account needs the local recovery of repository-wide/ADR-0602 decision 9.

## Alternatives considered

### Option A: `StringLike` with the `repo:<owner>/<repo>:*` shape (the example in AWS documentation)

Any job in the repository can assume the role. This violates repository-wide/ADR-0602 decisions 14 and 15.

### Option B: State `token.actions.githubusercontent.com:environment` alongside `sub`

It is the same value from the same token as the environment part of `sub`, and adds no guarantee. It adds the burden of keeping the value consistent in two places.

### Option C: Accept both the old format and the immutable format

The trust condition gets two shapes, and Policy Test expectations become two. A repository in the old format can switch to the immutable format by opting in.

### Option D: In decision 8, make the input `github.repository` a set of names

The two names needed only during a rename become the permanent input shape. The type would also accept a list of other repositories' names, and although those are rejected by ID, the input no longer represents one repository.

### Option E: In decision 8, make the trust condition two statements, one per name, during a rename

The single statement of decision 1 breaks, and Policy Tests can no longer check the number of statements. It also adds the burden of keeping the remaining conditions of the two statements consistent.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Low (every job in the repository) | High | Medium (a shape weak to name re-registration remains) | High |
| Testability | Medium | Medium | Low (two expectations) | High |
| Contract Clarity | Low | Medium | Low | High |
| Maintainability | High | Medium | Low | High |
| Scope Control | Medium | High | Low | High |

The axes are defined in repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Working as-is with old-format `sub` repositories and GitHub Enterprise Server
- Letting users choose environment names

## Guarantee scope

- Guaranteed: the trust condition document is built from the input into the shape of decision 2. When `github.previous_repository` is passed, `sub` becomes two strings that differ only in the name, and the other conditions do not change (decision 8; Unit Test)
- Not guaranteed: that the `sub` shape of decision 2 matches the real token (Unit Tests cannot see it; a mismatch shows up as the assume failure of decision 7). That the real token's `sub` after the rename carries the new name (the post-rename assume of decision 8 confirms it)

## Verification

- Unit Test: `internal/github-oidc/tests/trust.tftest.hcl` confirms the CI roles' trust condition documents by exact match (including the two-string `sub` when `github.previous_repository` is passed), and `tests/validation.tftest.hcl` confirms the rejection of inputs whose names contain `*` `?` `:` and of a `github.previous_repository` equal to `github.repository`
- Policy Test (`make tf-policy`): the items of repository-wide/ADR-0602's Verification on the absence of wildcards in trust conditions, the environment form, and exact match. `sub` accepts only one string, or two strings that differ only in the name (decision 8)
- Operations mechanism (`make repo-settings-check`): the environment names of this repository's CI roles exist in the environment declaration
- Real token: decision 7. Each CI role is confirmed by being assumable every time a job of the CI entry that takes that role starts

## Consequences

A derived repository switches its `sub` format to immutable before use (stage 3 of `docs/setup/bootstrap.md`).

## Conditions for revisiting

- When the real token's `sub` differs from the shape of decision 2
- When GitHub retires or changes the environment-form `sub`
- When AWS changes the condition keys for GitHub OIDC
