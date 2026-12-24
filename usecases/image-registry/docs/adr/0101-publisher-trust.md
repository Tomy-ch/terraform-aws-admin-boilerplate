# ADR-0101: Limit the push role's trust condition to the triggering side's immutable-form environment sub and IDs

- Status: Accepted
- Date: 2026-11-19
- Scope: image-registry
- Related: repository-wide/ADR-0602, repository-wide/ADR-0402, deployment-identity/ADR-0101

## Context

repository-wide/ADR-0602 (bootstrap-and-ci-authentication) decision 19 applies the first item of decision 14 (exact match of `aud`, the repository and environment name that `sub` contains, and the unchanging IDs of the repository and owner) and decision 15 (the prohibition of wildcards) also to roles through which the CI of a repository outside this repository (the triggering side) operates AWS. It requires the values used for the limitation to be received as typed inputs. The push role is the first triggering-side role in this use case.

## Decision

1. The push role's trust condition is one statement. Its Principal is the OIDC provider of the input `github_oidc_provider_arn`, its Action is `sts:AssumeRoleWithWebIdentity`, and its only condition operator is `StringEquals`.
2. The condition keys and the rules for their values are the same four as deployment-identity/ADR-0101 (trust-by-immutable-environment-subject) decision 2, and the values are built from the input `repositories[*].publisher`. `sub` is `repo:<owner>@<owner_id>/<repository>@<repository_id>:environment:<environment>`.
3. `publisher` receives the owner, the name, the two numeric IDs and the environment name as separate values, and does not receive the claim string. Each value is limited to the characters GitHub allows in names, and does not accept `*`, `?`, `:`, `/` or `@`.
4. The environment name is received as an input. Unlike deployment-identity, the name and protection of the triggering side's environment are held by the triggering side's repository (repository-wide/ADR-0602 decision 19).
5. One repository corresponds to one role and one triggering side.

## Alternatives considered

### Option A: Receive the claim string (`sub`) as an input

The shape check becomes only a regular expression on the string, and validation must reject every wildcard and every ref form without gaps. It is close to a Generic Escape Hatch that receives the AWS and GitHub representation as is (repository-wide/ADR-0204 decision 2).

### Option B: The old-form `sub` (`repo:<owner>/<repo>:environment:<env>`)

If the owner's or repository's name is reassigned, another repository can obtain the same `sub`. The ID condition keys can compensate, but `sub` itself is not unique.

### Option C: Combine the triggering sides into one role of the account

The per-repository Resource limitation and the exception to the repository policy's Deny (image-registry/ADR-0202) gather in one role, and if one triggering side is compromised, it can push to every repository.

## Guarantee scope

- Guaranteed: only GitHub Actions jobs of the input combination of repository, owner and environment can assume the push role (as the shape of the trust condition)
- Not guaranteed: that the triggering side's environment is protected. The content of the workflows of the triggering side's repository

## Verification

- Unit Test: `publisher_trust_is_immutable_environment_sub` in `internal/repository/tests/repository.tftest.hcl` checks the condition keys, values and Principal, and `tests/validation.tftest.hcl` checks the rejection of wildcards and of non-numeric IDs
- Policy Test (`plan.publisher_trust`): the number of statements, the Action, that the Principal is the GitHub Actions OIDC provider, that only `StringEquals` is used, the four keys, the absence of wildcards, `aud`, and the shape of `sub` and its match with the IDs (`PLAN-PUBTRUST-01`-`08`)
- Checkov CKV_AWS_393 does not accept the immutable-form `sub`, so it is suppressed, and the Policy Test above is the authority ("Deviation from the official recommendation" in `README.md`)

## Consequences

The triggering side creates a GitHub environment, and passes its name and the IDs of the repository and owner to the user. If the triggering side's repository still uses the old-form `sub`, it needs to opt in to the immutable form.

## Conditions for revisiting

- When GitHub changes the immutable-form `sub`
- When a triggering side other than GitHub Actions is handled
