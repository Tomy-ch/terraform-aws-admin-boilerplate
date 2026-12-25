# ADRs and documents (worker)

Which document owns what is owned by ADR-0701 decisions 2 and 3. How changes to an Accepted ADR are handled is owned by
`AGENTS.md` *Stop points* and ADR-0001 decision 2. What is written here is the practice for presenting wording in a
cluster, and the pitfalls hit while writing documents.

## 1. ADR wording

- Present a change to an ADR body to the lead before the commit, with the before and after wording side by side. After
  approval, put an "ADR-only commit" at the top of the PR. The lead raises it to the owner.
- With the wording proposal, also give what does not change (the paragraphs left untouched) and why. It makes the scope
  easier to judge.
- After implementing, check the approved wording against the scope the check sees once more. Review repeatedly finds a
  sentence broader than the check, or one that conflicts with another ADR's decision. When you find one, propose
  narrowing it.
- Do not write a list of specific use cases in a root ADR. The root holds only the rule, and the reason it does not apply
  is held by each README (ADR-0001 decisions 17-19).
- Write an ADR's verification statement to match which test layer sees it. A Policy Test cannot check against inputs
  that are not in the plan (such as a handoff contract).

## 2. Issues

- Write issue drafts following the `/new-issue` procedure, verifying the premises one by one. Write unverified for what
  you have not verified. The lead files the issue.
- Title prefix rules: work to do after v1.0.0 gets "【v1.0.0リリース後対応】". An issue to be closed after verification on
  the downstream repository's side makes that clear in its title. Do not add it to issues whose titles are rewritten
  automatically.
- Write links to another repository in the redirect form, and do not create cross-references or comments.
- For a removal plan (lines to remove at v1.0.0 and the like), do not trust the counts and lists in the issue body;
  recount on the base. PRs after the issue was written may have started using the code slated for removal for another
  purpose. Count every line-head marker with `git grep -c`, and confirm the current callers for each removal candidate.
- When you add a sentence that disappears at v1.0.0, put `<!-- v1.0.0 で削除: #141 -->` at the end of the line, and add
  an item to #141.

## 3. Public text

- The scan for 12-digit numbers and operational words is owned by `/cluster-worker` §7.
- Do not reference planning documents from documents or code that remain. Point to the owner of the content (an ADR, a
  README) (`make plan-ref-lint` fails it).
- When replacing a section of a runbook, search the whole tree for sentences that reference section numbers, and check
  each one against the content after the replacement for conflicts.
- When checking an expected value such as "N sentences" or "N items" in a document, follow the history of changes to the
  count in the check code with `git log -S`, and state from which commit it has been N.
- Changing only the reference inside a suppression's reason is not a new suppression (it does not hit the stop point of
  ADR-0501 decision 13). Confirm that the ID, scope and withdrawal condition are unchanged, and write it in the body as
  "所有者の委任による判断".
- Look up a provider's tier (official, partner, community) from `tier` in the Terraform Registry API. Confirm it before
  writing "official provider", and put it in the reference record.
- Do not get ahead with implementations or shape fixes for the downstream repository (the destination that copies this
  repository). All you may do is open an issue on that side and summarize the content.

## 4. Procedures people run

- Make confirmations and procedures that people run locally executable as a single command. Do not line up long command
  sequences and expected values in a runbook for people to copy. First see whether it can be aligned with an existing
  make entry point. Propose its location and implementation language following ADR-0702 (operations tooling in Go, in
  `scripts/`) and ADR-0701.
- The one-line form handed to the owner (including the fish terminal) is
  `.claude/skills/cluster-lead/references/decisions-and-owner.md` §3.

## 5. Release notes

- Count from the comparison tag up to the tree right before the merge. Recount PRs that came in later and issues that
  closed later. Re-take the counts with the jq of `/release-notes`; do not settle for only the numbers named.
- A new line is cut from production, so the first-parent merges are only promotions. Collect PRs from all merges, and
  decide whether each is in the tag with `git merge-base --is-ancestor <merge> <tag>`.
- Under "不具合修正", also include recurrences of problems listed in the previous version's notes and remaining fixes.
  Count fixes to files that did not exist in the previous version only toward the scale. Do not write an issue closed as
  not planned as closed or as completed.
- Put docs-only PRs through impl review (fact-checking) too.
- When an SCP declaration has no attachment target, do not write "denies"; write "added a deny statement to the
  declaration".
