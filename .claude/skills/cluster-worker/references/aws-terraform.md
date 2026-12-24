# AWS and Terraform (worker)

How to verify the Provider schema is owned by `AGENTS.md` *Canonical documents* and ADR-0501 decision 21, the test
layers by ADR-0401 decision 4, and the order of preference for real AWS by `AGENTS.md` *Commands to use*. What is written
here is the division of work in a cluster, and the pitfalls hit.

## 1. Division of work

- **The worker does not write to AWS.** It does not apply or break-glass either. When a read is needed, send the command
  to the lead (the lead runs it read-only). A read that needs break-glass becomes an owner step.
- In drafts of owner steps (procedures handed to the lead), keep to the following.
  - Do not use a specific line of make output to judge success or failure. Shape it so it can be passed when the verdict
    line does not appear (a time or path field).
  - Do not assume that the body of a record decryptable only with break-glass can be read read-only. Confirm with
    head-object (version, retention, KMS), the plan's diagnostic lines, and the digest copy.
- A setup entry point that writes back a lost value (an entry point that writes to AWS) first judges the state with a
  read, and writes in a form that does not overwrite (do not add `--overwrite` to ssm put-parameter). When the candidates
  cannot be narrowed to one, fail without writing. Add `prevent_destroy` on the side that caused the loss.

## 2. Terraform

- When you change a list of declared values (NotAction, key users, and so on), fix all the copies (policies, access,
  `conftest/plan/decl.json`, tftest) and the expected counts together.
- Removing a public output is a breaking change. An experimental usecase is exempt under ADR-0102 decision 21, but a
  stable one cannot take it after v1.0.0.
- Even after removing an output, if a runbook reads that resource by name, pin it by adding a name assert to the
  name's Unit Test. Fix the README's Contract row together with the test file and the count it points to.
- A variable's validation can read other objects from Terraform 1.9.0, and `strcontains` exists from 1.5.0. It passes
  locally even when the usecase's `required_version` stays low, so when you use them, raise that usecase's
  `versions.tf` and the README's version line, and pass it to the body and to whoever owns the release notes as a
  breaking change of the public contract.
- Write the `policy_arn` of an attachment as a direct reference to the managed policy instance, not as `each.value`
  (a Go test in `scripts/aws/tf-local` checks the shape).
- A permission and the resource created with that permission may go in the same PR and the same promotion. If the first
  apply fails with AccessDenied because of IAM propagation delay, re-run the failed job (if the CloudTrail denial time is
  right after the same apply's permission update, it is waiting for propagation; if the re-run also fails, the
  permission is insufficient). Put in the body the procedure to confirm with simulate-principal-policy, before the
  promotion, that the permission matches the actual request's shape (ARN, multi-valued condition keys). The canonical
  procedure is `docs/setup/bootstrap.md`.
- Even when simulate shows everything allowed, the actual call can be denied (a condition key attached to the evaluation
  of only some resources, and so on). simulate passes the value to every resource, so this difference is invisible.
- Upgrading Terraform fails the lock-shape watch in `scripts/aws/tf-local` (an intended watch). Compare upstream
  `internal/states/statemgr/locker.go` and the s3 backend's diff before raising the constant.
- HashiCorp's SHA256SUMS signature can be verified even without gpg on the host. Check it with a throwaway Go module
  that uses `openpgp.CheckDetachedSignature` of ProtonMail/go-crypto, which `scripts/go.mod` already depends on, and
  match the primary key fingerprint against the value on the official page.

## 3. Writing Policy (Rego)

- **Write boundary and policy ceilings as positive checks: "only this form is allowed".** A negative check fails only the
  bad forms you thought of, and wildcards, missing conditions, too many Actions, NotAction and NotResource pass
  silently.
  - Name every form of allowed statement: exact match of the Action set, a single Resource in complete form, the
    Condition operator, key and value, and the absence of NotAction and NotResource.
  - Reference existing constants for the vocabulary; do not make copies.
  - Each negative case breaks only one property and keeps the rest in the correct form. Confirm with mutations that
    remove the rule's conditions one at a time that the matching negative case fails.
- **In plan rules, do not compare unwritten fields with `== null`.** The real AWS Provider emits unwritten fields as
  empty values (`""`, `0`, `{}`) for values read back from state. Even in a create plan, string fields of elements of
  set blocks come out as `""`. A mock plan emits `null` for all of them. For fields expected "not to have" a value, use a
  helper that reads null and empty values the same, naming the field, and put three inputs in the Unit Test: the mock
  shape, the real create shape, and the shape of an existing resource.
- When you remove an exception path from a Rego declaration, review the fixtures. Fixtures that rely on the removed path
  fail.
- When you add a test that reads the real control file for acceptance in the real environment, shape it so the
  acceptance rules pass both when "all are present" and when "all are absent", and fail when only one side is. The
  cleanup PR then passes without rewriting the test, and a forgotten removal fails too.

## 4. ops-migrate migration files

- Write the account in the ARNs of migration files as `${account_id}`. An `re:` expression in `ops/control.json` matches
  the whole element.
- For a PR that removes rules and files added for a trial, confirm that the reversal is complete by
  `git diff -- ops/` against the commit before the adding PR being empty.
- Whether cleanup keeps or removes a migration file is decided by whether the tests of `scripts/aws/ops-migrate` read it
  by path. Keep the ones that are read, removing only their rules and permissions, and remove the ones that are not read.
  Write the reason for keeping them in the body.

## 5. AWS CLI and JSON

- When matching AWS CLI JSON in Go, receiving fields as string or bool collapses missing, null and empty into the same
  value. Receive them as `*string` or `*bool`, reject missing and null, and put a test that tells empty from missing.
- Checks of aws-cli arguments assume that it accepts short forms, the `=` form, `--cli-input-json`, `file://` and
  aliases. The output of `--debug` shows the session token. Confirm with a fake endpoint.
