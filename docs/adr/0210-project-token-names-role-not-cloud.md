# ADR-0210: The project token names the role and does not include the name of the cloud

- Status: Accepted
- Date: 2026-12-23
- Scope: repository-wide
- Related: ADR-0001, ADR-0102, ADR-0201, ADR-0202, ADR-0203, ADR-0205, ADR-0209, ADR-0401

## Context

A use case puts the project token at the head of resource names (`<project>-<env>-...`). The token consists only of lowercase letters and digits, and has no separator character. The token goes into the names of resources where a name change means replacement, such as S3 Buckets and IAM roles. Changing the token means recreating those resources.

The same role (the organization management side, the service platform side) may also be held with Terraform on another cloud. If the same role can be named with the same token, which cloud a resource belongs to is known from where it is placed (account, project, subscription). If the token includes the name of the kind of cloud (such as `aws`), the same role on another cloud needs a different token, and roles can no longer be matched by token. Removing it later means recreating resources, as above.

The token has no separator character, so it cannot be matched at word boundaries. Matching by substring also rejects ordinary words that contain a rejected word as a part.

## Decision

1. The project token names the role the configuration carries. Do not include a word that denotes a kind of cloud at any position in the token.
2. The rejected words are held exactly once, as the output `cloud_words` (a literal list) of the general module `modules/project-token`, and are not written as literals anywhere else in Terraform. The words are, for each public cloud that has the vendor's official provider in the Terraform Registry, its abbreviation, the vendor name, and the provider name. Words that appear widely in ordinary English words (`oci`) are not included. What ADR-0205 (module-dependency-policy) decisions 1 and 2 reject is external modules; a general module inside the repository (decisions 3 and 12 of the same) is not one.
3. Matching is by substring. A token that is an ordinary word containing a rejected word as a part (`laws` contains `aws`) is also rejected.
4. A use case's public variable that receives the project token rejects, by `validation`, any value that contains one of the words of decision 2 as a part. This covers `project` and also inputs that receive values another repository uses as a project token (a token handed off, the key of the token of a shared resource, and so on). A module in the use case's `internal/` receives only values that passed the `validation` of the use case root, so it does not need this (ADR-0202 (internal-topology-as-implementation-detail) decision 1). This rejection constrains the set of values the token accepts and is not a security invariant, so `validation` alone satisfies ADR-0203 (typed-configuration-policy) decision 11, and no Policy Test is needed.
5. When a use case root declares `variable "project"`, it calls `modules/project-token` from the same directory. The condition of that `validation` takes the form of checking with `alltrue` that the token contains none of the words of `cloud_words`.

## Alternatives considered

### Option A: Copy the word list as a literal into each use case's `validation`

Copies are made for every use case and input, and a separate check is needed to see that they are aligned. It does not fit ADR-0205 decision 12, which makes the general module the unit of sharing.

### Option B: Check only the values the env roots pass, with a check on the HCL source

The use case's public contract rejects nothing. It does not see the reference roots, users' roots or test values, and the failure comes at the static check stage rather than at plan.

### Option C: Match at word boundaries

The token has no separator character, so there are no boundaries.

### Option D: Include `oci` in the list

It widely rejects ordinary words used in role names, such as `social`, `associate` and `society`. Oracle Cloud can be rejected with `oracle`.

### Option E: Pass the token to a general module and keep the judgment in the module too

The failure happens on the child module's variable. It does not fail pointing at the use case's public variable, so it cannot be pinned by the public contract's Unit Test.

### Option F: Keep only a documented rule, with no check

A rule with no check is not a guarantee (ADR-0401 (testing-policy) decision 3).

### Evaluation

| Axis | Option A | Option B | Option D | Option F | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | Medium | Medium | Medium | Low | Medium (a naming rule; it does not change permissions) |
| Testability | Medium (a check per copy) | Low (env roots only) | High | Low | High |
| Contract Clarity | Medium | Low | Medium (many false positives) | Low | High |
| Maintainability | Low (copies multiply) | Medium | High | High | High |
| Scope Control | Medium | Medium | Medium | High | High |

For the definitions of the axes, see ADR-0101 (architecture-principles).

## What is deliberately given up

- Tokens that are ordinary words containing a rejected word as a part (`laws`, `paws`, `draws`, and so on)
- Rejecting tokens that contain `oci`, and tokens that contain the name of a cloud not on the list
- Using a use case root with Terraform before 1.9.0 (because `validation` reads a module's output)

## Guarantee scope

- Guaranteed: the use case root's `variable "project"` rejects any value that contains one of the words of decision 2 as a part. That the `validation` condition has the form of decision 5 (`alltrue` over each word of `cloud_words` that the token does not contain it) is checked by the layer check (`LY601`). Rejection per word, and acceptance of tokens that contain no word, are checked by the Unit Test
- Guaranteed: the word list is as the module declares (the module's Unit Test)
- Not guaranteed: that the list includes the names of all clouds
- Not guaranteed: rejecting tokens that denote a cloud with an abbreviation of a word (initials and the like)
- Not guaranteed: that inputs receiving a token under a name other than `project` (decision 4) have a `validation`. `LY601` does not look at them; only that use case's Unit Test does

## Verification

- Unit Test: `modules/project-token/tests/` (exact match of `cloud_words`), negative cases in each use case that receives a token (a token containing a word of decision 2 fails with `expect_failures`), and that the values of the env and reference roots pass (those roots' tests)
- Static Analysis (`LY601` of `make layer-check`): the use case root's `variable "project"` has a `validation` with an `alltrue` that iterates over `cloud_words` of `modules/project-token` in the same directory and tests only `var.project`. The condition expression is limited to the form `contains([false], strcontains(var.project, w))`, and the layer check goes as far as confirming that it tests the iterated word `w`

## Consequences

- A use case that receives the token calls `modules/project-token`, and its Terraform lower bound becomes 1.9.0 or later
- For callers on Terraform versions before 1.9.0, and for callers already using a token that contains a word of decision 2, this is a change that breaks the public contract. The latter change the token, and so recreate resources, as the decision's Context states
- A use case that newly has `variable "project"` adds the `validation` of decision 5. If it does not, `LY601` fails

## Conditions for revisiting

- When a major cloud is added or changes its name
- When false positives actually prevent a user from choosing a token
- When the token is given a separator character
