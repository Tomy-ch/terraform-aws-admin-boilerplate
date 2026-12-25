# Root composition and backend configuration invariants

Checks, in the HCL source, the composition of usecases that roots call under [ADR-0604](../../../docs/adr/0604-state-split-by-apply-role.md) decisions 2-4, and the
backend configuration invariants of decisions 7 and 8 of the same (the Static Analysis in the verification method of the same ADR;
[ADR-0501](../../../docs/adr/0501-development-tooling-composition.md) decision 5 assigns it to Conftest as a convention on source structure).
The same input is also used to check the callers of a usecase whose usecase ADR decided that only the workload root of one env calls it
(verification method of [security-tooling/ADR-0001](../../../usecases/security-tooling/docs/adr/0001-security-account-delegated-admin.md) decision 1).
The same input is also used to check that a call exists for a usecase whose usecase ADR decided that every workload root calls it
(verification method of decision 1 of [finops/ADR-0001](../../../usecases/finops/docs/adr/0001-monitor-dimension-by-account.md),
[account-baseline/ADR-0001](../../../usecases/account-baseline/docs/adr/0001-workload-root-in-every-account.md) and
[ops-notification/ADR-0001](../../../usecases/ops-notification/docs/adr/0001-topic-per-account-in-workload-root.md)).
The ADRs own what is forbidden, and it is not restated here.

It is started by `make root-check`. In CI, the layer job of the Pull Request Static Analysis (`tf-lint` of `terraform-gates.yaml`)
runs it, and on a tree being applied, `apply-root-check` of `terraform-apply.yaml` runs it. The apply job waits for its success
("Apply job" in [`.github/workflows/README.md`](../../../.github/workflows/README.md)). The checks of the check itself are
the Rego tests (`root-verify`) and the Go tests of `scripts/terraform/hcl-input`, `scripts/terraform/hcl-tally` and others.

| Stage | make | What it judges |
| --- | --- | --- |
| Rego tests | `root-verify` | Every deny ID has both a violating and a non-violating test, and all tests ran and passed (`infra-code-gate rego-tests`) |
| Check | `root-detect` | Applies as input the single JSON that [`scripts/terraform/hcl-input`](../../../scripts/README.md) read under the scan roots (`usecases` `env`). It matches the input's set of `.tf` and `.tf.json`, the files read as syntax and the count of top-level blocks, and the count of `module` blocks per file, against the counts that [`scripts/terraform/hcl-tally`](../../../scripts/README.md) took by a path separate from hcl-input (file enumeration and a line-start regular expression), and matches the number of rules evaluated against the number of `deny contains` in `root.rego` (`tf-local policy-result`) |

`tf-local policy-result` counts the `deny contains` at line start in `root.rego`. Place rules in this file without indentation.

## Reading failures

| ID | Meaning | How to fix |
| --- | --- | --- |
| `RT001` | The declaration (`decl.json`) is malformed. `management_env` is not an env name; `usecases` is not an object; a value is neither `bootstrap` nor `control`; there is no `bootstrap` usecase; `workload_bound` is not an object, is empty, or has a value that is not an env name; the same usecase is in both `usecases` and `workload_bound`; `required_callers` is not an object or is empty, or a usecase's value is not an object holding only `except` (an array of env names without duplicates); the same usecase is in both `usecases` and `required_callers`; `required_callers` also requires other workload roots to call a usecase that `workload_bound` binds to one env; `shared_locals` is missing, is not a non-empty array, or a group is not an object holding only `dirs` (two or more root directories without duplicates) and `names` (a non-empty mapping from local names to `env`, `env_list` or `name_list`); `local_arguments` is present but is not a non-empty array, or a group is malformed; the key `retired_envs` is present (even with a `null` value) and is not an object holding only `superset` and `subset` (two different root directories), `name` (a local name), `protected_envs` (an array of env names) and `source` (the `type` and `name` of the data source of the shared list, and the `attribute` holding its JSON); `uncalled_usecases` is missing or is not an array of usecase names without duplicates; it has an unknown key | Fix the declaration |
| `RT002` | There are zero configuration files or roots. The files the input (hcl-input) read differ from the `hcl-tally` list. The count of `module` blocks in a file differs from the independent count | Make the files in the difference real files, or write so that `module "` does not come at line start. hcl-input fails on a symlink first |
| `RT003` | There is a JSON configuration (`.tf.json`) or an override file in a root (`override.tf`, `*_override.tf`). The check interprets neither | Write it in the original HCL (`.tf`) file |
| `RT004` | `usecases/<name>/` of a declared usecase has no `.tf`. The identity root of `management_env` has no `.tf`. The workload root (`env/<env>/`) of an env in `workload_bound` has no `.tf`. `usecases/<name>/` of a usecase in `required_callers`, or the workload root of an env in `except`, has no `.tf` | Fix the declaration |
| `RT005` | The input (hcl-input JSON) is malformed. Or the set of files read as syntax and the count of top-level blocks differ from the independent count (the shape of a block head at line start in a heredoc or block comment). On a broken input, the rules that read it are not evaluated | Start it from `make root-check`. Write so that the shape of a block head does not come at line start |
| `RT101` | An identity root (`env/<env>/identity/`) calls a usecase other than the declared ones (decision 3) | Call it from the workload root (`env/<env>/`) |
| `RT102` | An identity root other than the management account's calls a `control` usecase (decision 3) | Call it from the management account's identity root |
| `RT103` | A workload root calls a declared usecase (decision 4) | Call it from the identity root |
| `RT104` | A root's module `source` is not a literal relative path pointing inside the scan roots. The call target cannot be judged | Make it a relative path within the repository (the layer check's `LY201` and `LY202` also fail on the same input) |
| `RT105` | A workload root calls a usecase that `workload_bound` binds to another env | Call it from the workload root (`env/<env>/`) of the declared env |
| `RT106` | A workload root (`env/<env>/`) not in `except` does not call a `required_callers` usecase exactly once, counted by the resolved source (zero times, or two or more; the module name and file do not matter; calls in files Terraform does not read as configuration (names starting with `.`, ending with `~`, or starting and ending with `#`) are not counted). That call has `count` or `for_each`. `except` excludes all workload roots, and zero roots are looked at | Place exactly one `module` block, without `count` or `for_each` |
| `RT107` | The call of a workload root that calls the `notifier` usecase of the declaration `global_metric_alarms` does not pass to the input `input` a literal boolean containing no references or function calls. The value is not true when the same root calls any of `usecases`, or not false when it does not (a call that does not pass the input also fails) | Pass true as a literal only in the roots that call a declared usecase |
| `RT108` | A workload root calls a usecase in the declaration `uncalled_usecases` (calls in files Terraform does not read as configuration are not counted). One of the `usecases` of the declaration `global_metric_alarms` is not in `uncalled_usecases` | Remove the call. Add what is missing from the declaration. If it needs to be called, revisit the declaration and the holder of that usecase |
| `RT301` | In the top-level locals of a root in the declaration `shared_locals`, a name is not present exactly once (missing, or two or more). The value is not a literal of its kind (`env` is an env name string, `env_list` is a non-empty array of env names without duplicates, `name_list` is an array, possibly empty, of logical names without duplicates of up to 20 lowercase letters, digits and hyphens; a value containing references or function calls is not a literal). The literal text of the value differs between roots (arrays are also compared by order) | Align the locals of the declared roots to the same literal text |
| `RT302` | A root in the declaration `local_arguments` does not have exactly one `module` block with a matching name. The argument is missing, or is not the reference `local.<name>` itself (containing no function, index, conversion or literal) | Pass the local to the argument as is |
| `RT303` | In the top-level locals of the two roots (`superset`, `subset`) of the declaration `retired_envs`, the local `name` is not present exactly once. The value is not a literal array (possibly empty) of env names without duplicates (starting with a lowercase letter, of lowercase letters, digits and hyphens; a digits-only account ID is not accepted) (a malformed value is not printed in the message). It contains an env in `protected_envs`. The value of the `subset` root is not a subset of the value of the `superset` root. Either root does not have exactly one `data "<source.type>" "<source.name>"`, or that block does not have exactly one `postcondition` inside exactly one `lifecycle`, or its `condition` is not the expression tree `alltrue([for <variable> in local.<name> : contains(keys(jsondecode(self.<source.attribute>)), <variable>)])` (the for has exactly one iteration variable and no `if`, key or `...`) with only `local.<name>` and `self.<source.attribute>` as references in the expression (a copy inside a string is not counted as a block) (deployment-identity/ADR-0201 decision 15) | Add an env to be excluded to the `superset` root first, and place in the `subset` root only envs that are in `superset`. Do not place envs in `protected_envs`. Put on the data source of the shared list a postcondition checking that the excluded env is among the keys of its JSON |
| `RT401` | `provision_service` of an identity root that calls the two provisioning usecases (`backend` and `identity` of the declaration `service_provisioning`) is not, as a value containing no references or function calls, `true` for the envs in the declaration's `envs` and `false` otherwise (hcl-input folds constant expressions into values, so the value is looked at, not the literal text; deployment-identity/ADR-0003 decision 9, state-backend/ADR-0002 decision 10) | Write `provision_service = true` in the identity roots of the declared envs, and `false` elsewhere |
| `RT402` | An identity root does not call each of the two provisioning usecases exactly once. In the identity roots of the declaration's `envs`, `bucket_names` and `key_alias_names` of `service` of the `identity` usecase are not the single reference to the outputs `service_bucket_names` and `service_key_alias_names` of the `backend` usecase in the same root, or `provisioning_grant` of `service` of the `backend` usecase is not the single reference to the output `service_provisioning_grant` of the `identity` usecase in the same root. `service` has a non-literal key (deployment-identity/ADR-0003 decision 9, state-backend/ADR-0002 decision 6) | Reference the output in the same root exactly once |
| `RT201` | A root's backend is not exactly one, is not in `backend.tf`, is not `s3`, or a `cloud` block exists | Place one `backend "s3"` in the root's `backend.tf` |
| `RT202` | The backend `key` is not a literal of the value of decision 7 (`identity/terraform.tfstate` for an identity root, `workload/terraform.tfstate` for a workload root) | Write the value of decision 7 |
| `RT203` | `use_lockfile` is not the boolean literal `true` (missing, `false`, a string, an expression) (decision 8) | Write `use_lockfile = true` |
| `RT204` | `encrypt` is not the boolean literal `true` (decision 7) | Write `encrypt = true` |
| `RT205` | `dynamodb_table` is written (regardless of value) | Remove it. The lock is taken with the lock file |
| `RT206` | `kms_key_id` is written (regardless of value; decision 7) | Remove it. Pass the key with init's `-backend-config` |

## Determining the root

The root is determined by the directory position. `env/<env>/` is a workload root and `env/<env>/identity/` is an identity root, and the
`.tf` files under them are read. A directory whose name starts with `.` and an env named `tests` are also read as roots if the position matches.

That no `.tf` is placed at any other position under `env/` (except under `.terraform`) (the placement of decision 5), and that each root has jobs for plan, apply,
lock release and leaving the lock, are checked by `make oidc-job-lint` (ADR-0501 decision 5).

A `module` `source` is judged by the path after joining it with the directory and resolving `.` and `..` textually (`lib.hcl_input.module_target`;
the same resolution as the layer check). If the resolved target is `usecases/<name>` and `<name>` is in the declaration, it is taken as calling a usecase of that kind.
An env root calling something other than `usecases/<name>` (a directory under a usecase, another root, a local module, a nonexistent target)
fails in the layer check's `LY203` and `LY204` (ADR-0102 decision 17). `RT101`-`RT103` and `RT105` presuppose input that passed that check.
That the apply job and the Pull Request required checks run both checks is checked by `make oidc-job-lint`.

## Declaration

`root_decl` of [`decl.json`](decl.json) holds it.

- `management_env`: The env name of the management account. The only identity root that can call control usecases is `env/<management_env>/identity/`
- `usecases`: From a usecase directory name to the kind of components it has (`bootstrap` or `control` of [ADR-0602](../../../docs/adr/0602-bootstrap-and-ci-authentication.md)
  decision 1). An identity root can call only the usecases here
- `workload_bound`: From a usecase directory name to the env name of the only workload root that can call it. It holds the usecases whose usecase ADR limits the caller
  to the workload root of one env. Calls from other workload roots fail with `RT105`, and calls from identity roots
  fail with `RT101` (a usecase placed here cannot be placed in `usecases`, so identity roots cannot call it)
- `required_callers` (required): From a usecase directory name to `{"except": [<env-name>...]}`. It holds the usecases whose usecase ADR decided that every workload root calls them.
  `RT106` checks that every workload root not in `except` calls it exactly once. It holds no list of envs, so adding a workload root brings it into scope automatically.
  `except` is placed only while the procedure in the usecase's README temporarily removes the call.
  Removing `required_callers` from the declaration or emptying it would make `RT106` look at nothing, so it fails with `RT001`
- `shared_locals` (required): A non-empty array of groups of locals that must have the same literal text. Removing it from the declaration fails with `RT001`, so that `RT301` does not pass without comparing anything. A group's `dirs` are root directories (two or more), and `names` maps a local name to its value kind
  (`env`, `env_list`, `name_list`). A shared module cannot be placed under env (ADR-0102 decision 17), so the same list is written in two roots and their match is checked here.
  - The log-archive workload root and identity root hold the audit-evidence source envs (`config_source_envs`) with the same literal text (deployment-identity/ADR-0201 decision 15)
  - The dev, stg and prd workload roots and identity roots hold the logical names of image-registry repositories (`image_registry_repositories`) with the same literal text (deployment-identity/ADR-0201 decision 13)
- `local_arguments` (optional; if present, a non-empty array): Groups where a local must be passed as is to an argument of a root's `module`. A group's `dirs` are root directories, `module` is the module name, `argument` is the argument name, and `local` is the name of the local passed. `RT302` checks that the argument receives, without conversion or exclusion, the local whose literal text `shared_locals` checks. The dev, stg and prd identity roots pass the local as is to `image_registry_repositories` of `deployment_identity` (deployment-identity/ADR-0201 decision 13). So that removing it from the declaration does not silently stop the comparison, the test of that env's identity root (`tests/imports.tftest.hcl`) names this declaration and the `shared_locals` group and checks them. On the workload root side, that env's `tests/image_registry_wiring.tftest.hcl` checks that the keys of the `image-registry` repositories are the same set as the local
- `retired_envs` (may be omitted): A pair of lists of envs to exclude that two roots hold in a local of the same name. `superset` and `subset` are root directories, `name` is the local name, `protected_envs` are the envs that cannot be placed in either list, and `source` is the data source of the shared list whose postcondition checks that the excluded envs exist (`insecure_value` of `data.aws_ssm_parameter.account_ids`). The log-archive workload root (`superset`) and identity root (`subset`) hold the envs to exclude from the owning accounts of GuardDuty findings (`guardduty_retired_envs`), and `RT303` checks that the identity root's list is a subset of the workload root's list and does not include security, the delegated administrator (deployment-identity/ADR-0201 decision 15, step 6 of [`docs/setup/audit-evidence.md`](../../../docs/setup/audit-evidence.md)). If it is not in the declaration, `RT303` looks at nothing. That the actual declaration names these two roots and the local is checked by `env/log-archive/identity/tests/imports.tftest.hcl`

- `global_metric_alarms` (required): The usecases that have alarms on metrics emitted only in us-east-1 (`usecases`), and the name of the input (`input`) of the usecase that receives whether to place their notification destination (`notifier`; a `required_callers` usecase). `RT107` checks it ([ops-notification/ADR-0001](../../../usecases/ops-notification/docs/adr/0001-topic-per-account-in-workload-root.md) decision 1). Removing it from the declaration fails with `RT001`, so that `RT107` does not pass without looking at anything. If the `input` name drifts from the implementation, every call is treated as not passing the input and fails with `RT107`
- `uncalled_usecases` (required): The array of names of usecases that this repository's workload roots do not call. `RT108` checks it. The holder of the notification destination for alarms on metrics emitted only in us-east-1 (the us-east-1 Topic, key, heartbeat and Chatbot subscription) is the service platform repository, and this repository's workload roots do not set `notify_global_metric_alarms` to true. Therefore, it includes all `usecases` of `global_metric_alarms` (`dns-zone` today). `RT107` alone would pass by requiring true of a root that calls that usecase, so a gap fails with `RT108`. Removing it from the declaration fails with `RT001`, so that `RT108` does not pass without looking at anything

- `service_provisioning` (required): The envs provisioned to the service platform repository (`envs`), and the two bootstrap usecases that pass each other the provisioning boolean, names and grant identifier
  (`backend` is state-backend, `identity` is deployment-identity). `RT401` and `RT402` check it. Removing it from the declaration fails with `RT001`, so that
  `RT401` and `RT402` do not pass without looking at anything. `RT004` checks that the identity roots of `envs` exist

Besides Rego, this declaration is also read by the stage `ci-bootstrap-close` (`scripts/lib/bootstrapclose`) of CI's identity root plan entry point and apply entry point.
From the management account's env and the `bootstrap` usecases, it resolves the `from` of the `removed` blocks that close the bootstrap. If there is a kind other than `bootstrap` and
`control`, that stage cannot read it and fails.

ADR-0602 decision 1 defines the kinds of components, and this declaration holds which usecase falls under which. A change that adds a usecase holding bootstrap or control components
adds it to this declaration in the same change. A usecase in the declaration that does not exist fails with `RT004`.

## How HCL is read

What is read is only: the block kinds (`module`, `backend` and `cloud` of `terraform`, `locals`, the `data` of the declaration `retired_envs.source`, and the
`lifecycle` and `postcondition` inside it), the `source` of `module`, whether a `module` calling a usecase of the declaration `required_callers` has `count` or `for_each`, the attributes of `backend`, the
literal values of the locals named by the declarations `shared_locals` and `retired_envs`, the shape of the expressions of the module arguments named by the declaration `local_arguments`, and the shape and references of the `condition` of that `postcondition`. References inside other expressions are not read. Non-literal values (templates containing interpolation, variables, function calls) are
treated as non-literal without reading their content, and fail with `RT104` for `source`, with `RT202`-`RT204` for `key`, `use_lockfile` and `encrypt`,
with `RT301` for a local of `shared_locals`, and with `RT303` for a local of `retired_envs`. Only the section `# --- 入力の読み方 ---` (reading the input) of `root.rego` and `lib.hcl_input` touch the shape of the hcl-input JSON.

## What is not guaranteed

- A usecase whose usecase ADR limits its callers but which is not in `workload_bound`. It does not fail whichever workload root calls it
- A change that removes a usecase's row from `required_callers`, and forgetting to revert an env added to `except`. Both are explicit edits of the declaration and do not fail the check (`conftest/hcl/` is subject to code owner review)
- The correctness of the declaration. A usecase that holds bootstrap or control components but is not in the declaration does not hit `RT103` when called from a workload root,
  and fails with `RT101` when called from an identity root. The match between each usecase's README responsibility boundary and the declaration is not checked by machine
- The actual arguments of init. Overrides such as `key` via `-backend-config` are closed by CI's and the local `make` init passing only `bucket` and `kms_key_id`
  (the tests of `scripts/aws/tf-local`), and a `terraform init` typed by hand is not looked at
- That the value of `kms_key_id` is not empty. That CI's init passes the value matched against the state key is checked by `stateKey` of `scripts/aws/tf-local` and
  its tests. The local bootstrap init while no key exists (`-missing sse-s3` in steps 2-4 of [`docs/setup/bootstrap.md`](../../../docs/setup/bootstrap.md))
  does not pass a key
- The independent path that counts `module "` and top-level block heads at line start also counts lines inside heredocs and block comments.
  In that case it fails with `RT005` or `RT002` (it does not break in the passing direction)
- The value of the condition of `RT303`'s postcondition. `RT303` looks at the shape of the expression tree, and does not evaluate whether the condition is true with `local.<name>` and the actual value of the shared list (the plan's postcondition checks that)
- The literal text of the locals of `shared_locals` and `retired_envs`. hcl-input folds constant expressions containing no references or function calls (such as `true ? ["dev"] : ["prd"]`) into values before passing them, so `RT301` and `RT303` look at the folded value and not at whether it was written in array and string syntax
- `.tf` outside the scan roots. Placing configuration files outside the roots fails in `make infra-code-gate`
