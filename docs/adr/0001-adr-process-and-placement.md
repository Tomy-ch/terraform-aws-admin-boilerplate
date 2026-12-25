# ADR-0001: Adopt ADRs and set their placement and ownership policy

- Status: Accepted
- Date: 2026-10-21
- Scope: repository-wide
- Related: ADR-0101, ADR-0102, ADR-0202, ADR-0702

This ADR supersedes the preceding ADR, which treated numbers as identifiers. What changed is only **the numbering scheme and the handling of identity** (decisions 4-11). The other decisions carry over unchanged.

## Context

The preceding ADR set two rules about numbers.

> A number is not reused after it is assigned. Gaps in the numbering are allowed.
> The identity of an ADR is `<scope>/ADR-<number>`.

Together, these meant that **an ADR could not be deleted**. Deleting one left a gap, and because the number was the identity, the gap could never be filled. As a result, the ADR list became a sequence of "decisions written so far", not "decisions in force now".

A real problem arose. When we decided to **drop decisions written beyond what was needed**, we faced two choices: close up the numbers or leave a gap. Leaving a gap hands readers a blank that says "something was here, but you cannot tell what". Closing up changes the meaning of number references already left in the git history (commit messages, Pull Request bodies).

Which cost is heavier depends on what a number is.

- If a number is an **identifier**, it must not be closed up, because the target a reference resolves to changes
- If a number is an **order**, it may be closed up, because the identifier is something else

The preceding ADR took the former, but **a number is weak as an identifier**. Numbers collide across scopes (decision 11), and readers cannot guess a decision's content from its number alone. The latter half of the file name (the kebab-case title), on the other hand, rarely collides across scopes and shows the content.

Therefore, moving identity to the title in the file name and treating the number as an order fits the reality better.

## Decision

### Adopting ADRs

1. Design decisions are recorded as ADRs. Design decisions are not conveyed only through code, code comments, or Pull Request descriptions.
2. ADRs are treated as immutable. A change to the content is made by superseding with a new ADR, not by rewriting the existing ADR. Fixing typos and fixing reference links are exempt from this.
   <!-- sample:begin -->
   **While this repository is distributed as a template, immutability does not apply.** A change to the content of an Accepted ADR is made by rewriting its body, keeping it in a form that states only the decisions in force now. git holds the old body. This is because what downstream receives is the decisions at that point, not a chain of reversals. A rewrite may be applied to any Accepted ADR (including 0101, which holds the principles). If, after a rewrite, one ADR holds several decisions that should be read independently, it may be split. As an exception to "the next slot in that group" of decision 10, the split-off ADR is placed right after the original number, and the later ADRs in that group are renumbered later in the sequence to make room. When shifting, the updates decision 7 lists are made in the same change. A rewrite is also a change of decisions and still requires human approval (the *Stop points* and *Protected documents* of AGENTS.md). This override does not pass to derived repositories. Removing the sample removes this region, and only the general form above remains.
   <!-- sample:end -->
3. Status is one of `Proposed` / `Accepted` / `Superseded by <scope>/<slug>` / `Deprecated`.

### Numbers and identity

4. **The identity of an ADR is `<scope>/<slug>`.** The slug is the file name without the number (`kebab-case-title`). `repository-wide/architecture-principles` and `ecs-web-service/architecture-principles` are different ADRs.
5. **A number expresses order and membership. It is not an identifier.** It exists so that the reading order and the boundaries of concerns can be read from the list, not to point to a decision.
6. **When an ADR is deleted, the later numbers in its group may be closed up.** There is no obligation to leave a gap. Numbers are not closed up across groups —— **keeping the renumbering inside a group is the reason for taking the form of decision 10.**
7. When decision 6 is applied, all of the following are done in the same change. Splitting them leaves references broken right after the close-up.

   - Renaming the files
   - **Changing the number that the body's heading claims.** If this is dropped, the inconsistency remains while every reference passes the existence check —— the reference does not point to nothing; it points to a **different** decision that exists
   - Updating the index
   - Updating cross-references in all ADR bodies
   - Updating references from documents other than ADRs (working conventions, comments in configuration files)

8. **The cost of decision 6 is accepted.** Number references left in the git history (commit messages, Pull Request bodies, conversation records) point elsewhere after renumbering. These cannot be fixed retroactively.
9. To lighten decision 8, **when an ADR body refers to an ADR, it writes both the number and the title**. A number-only reference leads readers to the wrong decision after renumbering.
10. File names are `NNNN-kebab-case-title.md`. The number has four digits: **the first two are the group, and the last two are the slot within the group.** A group expresses a boundary of concerns, and a slot expresses order within it. Groups are taken consecutively from 00, and a new group is added at the end with the next number.

    A new ADR enters the group its decision belongs to, at the next slot in that group. **A decision that fits no group is a sign that the way groups are cut does not match reality** —— do not force it into a nearby group; first decide whether to create a new group.

11. The numbering scheme is independent per scope. Numbers do not need to be unique across the repository. The way groups are cut is also independent per scope, and a use-case scope does not need to have the same groups as repository-wide. An `ADR-NNNN` without a scope points to an ADR in the same scope as the ADR it is written in. To point to an ADR in another scope, prefix the scope.

### Placement

12. ADRs are managed in two tiers by their scope of application.

    - repository-wide ADR: `docs/adr/`
    - use-case-local ADR: `usecases/<use-case>/docs/adr/`

    Each scope's index is placed in `README.md` directly under that scope's ADR directory (`docs/adr/README.md`, `usecases/<use-case>/docs/adr/README.md`). The root index does not list use-case ADRs.

    `<use-case>` also serves as the scope name of use-case-local ADRs, and is kebab-case (`[a-z0-9]+(-[a-z0-9]+)*`). References with a scope (decision 11) and `Superseded by` (decision 3) look up their target by this name.

13. The principle is as follows.

    > Repository-wide decisions are stored at the repository level.
    > Use-case-specific decisions are colocated with the owning use case.

14. The location of an ADR itself expresses the ownership scope of that design decision. Placement is subject to ADR review.

### Ownership and subject

15. The subject of an ADR is an architecture invariant or a use case, not an AWS resource. The topic is "how to guarantee the network boundary of the use case", not "how to create a Security Group".
16. Even a decision about a specific resource is placed under the use case when that resource is an internal implementation of a specific use case. No root ADR is created per resource.

### Dependency direction

17. The dependency direction is root ADR → use-case ADR.
18. A use-case ADR may refer to a root ADR as a precondition.
19. A root ADR does not depend on the implementation details of a specific use case. When a root ADR mentions a specific use case as an example, the text does not presume that use case exists.

### Promotion

20. A decision that started as a use-case ADR is considered for promotion to a root ADR when it meets any of the following.

    - The same principle applies to two or more use cases
    - It is a repository-wide security invariant
    - It affects the public contract between modules
    - It affects the repository-wide test policy
    - It should be kept as a principle for use cases added later too
    - Leaving it to each use case to decide individually is itself a risk

21. The following are not reasons for promotion.

    - Happening to use the same AWS resource
    - The implementations being similar at the moment
    - The Provider's default being the same
    - Wanting to reduce code duplication
    - Possibly being able to share it in the future

22. The ground for promotion is "they share the same architecture invariant", not "they use the same resource". Sharing ADRs is treated as a separate matter from DRY in code.
23. On promotion, the original use-case ADR becomes `Superseded by repository-wide/<slug>`, and the root ADR does not refer to the original ADR (keeping the dependency direction).

### What not to make an ADR

24. **A rule whose violation breaks nothing is not placed in an ADR.** Visual uniformity, variation in notation, and preferences about the order of work are not decisions.
25. Decision 24 is judged by whether one can state "what breaks when that rule is violated". A rule for which this cannot be stated goes into working conventions or comments in configuration files, not into an ADR.

### Review

26. When adding or changing an ADR, check the following in addition to the content.

    1. Does this decision apply to the whole repository?
    2. Is it not a decision for a specific use case only?
    3. Does it not take an AWS resource itself as its subject?
    4. Can it not be expressed as a higher-level architecture invariant?
    5. Is it really necessary to force it on other use cases?
    6. Does the same decision not already exist as a root ADR?
    7. Is it not promoted to root when a use-case ADR is enough?
    8. Is an invariant common to several use cases not duplicated in each place?
    9. **Can one state what breaks when it is violated?** (decision 25)

## Alternatives considered

### Option A: Keep numbers as identifiers and allow gaps (the form of the preceding ADR)

The target a reference resolves to never changes. Number references in the git history are safe too. But ADRs cannot be deleted, and the list becomes a sequence of "decisions written so far", not "decisions in force now". **A decision to drop decisions written beyond what was needed cannot be carried out without sacrificing the readability of the list.**

### Option B: Have no numbers and manage by slug only

The renumbering problem cannot arise in principle. But the reading order and the direction of dependency can no longer be read from the list. ADRs are built up from higher-level decisions to lower ones, so order is part of the content.

### Option C: Close up numbers but keep a mapping table to the old numbers in the index

Number references in the history can be resolved. But the mapping table grows with every ADR, and **it makes readers read what moved before they read what is in force**. The purpose of the index changes.

### Evaluation

| Axis | Option A: allow gaps | Option B: no numbers | Option C: keep a mapping table | Adopted: numbers are order |
| --- | --- | --- | --- | --- |
| Contract Clarity | Medium (the list becomes a history) | Medium (order cannot be read) | Low (the index has two purposes) | High |
| Maintainability | Low (cannot delete) | High | Low (the mapping table grows) | High |
| Scope Control | Low (excess decisions cannot be dropped) | High | Medium | High |
| Testability | High | High | Medium | High (the existence of cross-references is checked) |
| Stability of external references | High | High | Medium | **Low (deliberately given up)** |

## What is deliberately given up

- Number references left in the git history always pointing to the same decision
- Being able to point to an ADR uniquely by number alone
- The information "something was at this number in the past"

## Guarantee scope

- Guaranteed: cross-references between ADR bodies always point to ADRs that exist. Each scope's index matches the actual files
- Not guaranteed: resolution of number references left outside the repository (git history, Pull Request bodies, conversation records)

## Verification

The following are subject to static checks (the Static Analysis layer of ADR-0401).

- File names conform to `NNNN-kebab-case-title.md` (decision 10)
- Numbers do not collide within the same scope (decision 11)
- Slugs do not collide within the same scope (decision 4)
- Use case names are kebab-case (decision 12)
- The number the body's heading claims matches the number in the file name (decision 7)
- The top metadata has Status / Date / Scope
- Status is one of the values of decision 3 (decision 3)
- When Status is `Superseded by`, the referenced ADR exists (decisions 3 and 23)
- **Every `ADR-NNNN` without a scope that an ADR body refers to exists in the same scope** (decisions 7, 9 and 11)
- Every `<scope>/ADR-NNNN` that an ADR body refers to exists in that scope (decision 11)
- Each scope's index matches that scope's actual files, and the index's Status column matches the body's Status (decision 12)
- Each row of each scope's index sits under a group heading, and the first two digits of its number match that group (decisions 2 and 10)
- A root ADR body does not name a specific use case's directory (`usecases/<use-case>/`) or a path under it (decision 19)

The override of decision 2 (rewriting bodies while distributed) cannot be judged by machine. <!-- sample:line -->

Decisions 24-25 (do not place rules whose violation breaks nothing) cannot be judged by machine. They are handled as review point 9 of decision 26.

## Consequences

- ADRs can be deleted and the later numbers closed up. The list becomes a sequence of "decisions in force now".
- Renumbering involves updating every reference, so it is done as a standalone change. It is not mixed with other changes.
- Number references left in the git history point to a different decision after renumbering. **This cost cannot be undone retroactively.**
- Writing the title alongside references from ADR bodies makes it harder for readers to reach the wrong decision after renumbering.

## Conditions for revisiting

- When renumbering becomes frequent and number references in the history can no longer be followed in practice
- When a way references break is observed that the existence check of cross-references cannot catch
- When the number of ADRs reaches a scale that ordering by number cannot handle
- When this repository stops being distributed as a template. Delete the override of decision 2 <!-- sample:line -->
