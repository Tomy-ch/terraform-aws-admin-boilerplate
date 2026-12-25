# Layer rules

Checks, in the HCL source, the layer rules of [ADR-0102](../../../docs/adr/0102-use-case-centric-scope.md) decisions 14, 16, 17 and 18,
the attachment reference of [ADR-0301](../../../docs/adr/0301-least-privilege-policy.md) decision 21, the Terraform core lower bound of [ADR-0205](../../../docs/adr/0205-module-dependency-policy.md) decision 8 and
[ADR-0502](../../../docs/adr/0502-execution-engine-selection.md) decision 2,
the pairs allowed in `lifecycle.ignore_changes` by [ADR-0601](../../../docs/adr/0601-change-delivery-path.md) decision 20, and
the shape of the project token `validation` of [ADR-0210](../../../docs/adr/0210-project-token-names-role-not-cloud.md) decision 5
(the verification method of each ADR; [ADR-0501](../../../docs/adr/0501-development-tooling-composition.md) decision 5 assigns it to
Conftest as a convention on source structure). The ADRs own what is forbidden, and it is not restated here. Which references check (3) follows and what counts as a violation
is owned here (verification method of the same).

It is started by `make layer-check`. In CI, the layer job of the Pull Request Static Analysis (`tf-lint` of `terraform-gates.yaml`) runs it
after TFLint, and on a tree being applied, `apply-layer-check` of `terraform-apply.yaml` runs it. The apply job waits for its success
("Apply job" in [`.github/workflows/README.md`](../../../.github/workflows/README.md)). The checks of the check itself are
the Rego tests (`layer-verify`) and the Go tests of `scripts/terraform/hcl-input`, `scripts/terraform/hcl-tally`, `scripts/terraform/provider-schema` and others.

| Stage | make | What it judges |
| --- | --- | --- |
| Rego tests | `layer-verify` | Every deny ID has both a violating and a non-violating test, and all tests ran and passed (`infra-code-gate rego-tests`) |
| Independent count | `layer-inputs` | [`scripts/terraform/hcl-tally`](../../../scripts/README.md) writes, by a path separate from hcl-input, the list of regular files under the scan roots, the list of configuration files (`.tf`, `.tf.json`), and, per file read as syntax, the count of top-level block heads at line start (ADR-0702 decision 15). It fails if any root is missing or there are zero `.tf` files |
| The list of ADR-0601 decision 20 | `layer-owned` | `owned-attrs` of `scripts/aws/tf-local` reads the ADR-0601 table with `scripts/lib/ownedattrs` and writes it to JSON as `data.owned_attributes` (an array of `type` and `attribute` pairs). If the table cannot be read, is not exactly one, has zero rows, or is malformed, it stops without writing the JSON. This check holds no copy of the list (ADR-0702 decision 12). ADR-0601 is placed in the trigger paths of `terraform-gates` (`.github/settings/checks.json`) so that it runs even on a Pull Request that changes only ADR-0601 |
| Provider schema | `layer-schema` | [`scripts/terraform/provider-schema`](../../../scripts/README.md) matches the `.terraform.lock.hcl` files tracked by git against the locks in the `hcl-tally` list, and for each version of `hashicorp/aws` creates a temporary configuration that holds only that version. `provider-schema fetch` runs `init -lockfile=readonly` on each and takes `terraform providers schema -json`, and `provider-schema merge` writes to JSON (`data.layer_schema`) the union, per type, of writable arguments (`arguments`), deprecated writable arguments (`deprecated`; extracted with the same function as `make tf-policy`), and block names (`blocks`). It fails without writing the JSON, and does not start Conftest, when there are zero locks, a Provider block exists but its version cannot be read, a version is malformed, init or schema retrieval fails, or a version's schema cannot be read or has zero types. The schema per version stays in `tmp/layer-check/schema/` until the lock content changes, and is not refetched |
| HCL input | `layer-detect` | [`scripts/terraform/hcl-input`](../../../scripts/README.md) reads the files under the scan roots (`usecases` `modules` `env`) and writes blocks, nested blocks and attributes to JSON together with the expression syntax tree and the list of references (ADR-0501 decision 5). It matches the set of files read against the `hcl-tally` list. On a syntax error, an unknown expression, a symlink, or zero `.tf` files, it fails without writing the JSON and does not start Conftest |
| Check | `layer-detect` | Applies that JSON as a single input. It matches the input's shape, the set of files read as syntax and the count of top-level blocks against the independent count (the `hcl-tally` file list and line-start count) (`lib.hcl_input.input_errors`; ADR-0702 decision 15), matches the input's set of `.tf` and `.tf.json` against the `hcl-tally` list of configuration files, and matches the number of rules evaluated against the number of `deny contains` in `layer.rego` (`tf-local policy-result`) |

`tf-local policy-result` counts the `deny contains` at line start in `layer.rego`. Place rules in this file without indentation.

The ordering above, "if it fails, Conftest is not started", is held by make stopping at each stage (`.makefiles/terraform/layer.mk`). The
conditions under which each stage fails are pinned by the Go tests of each tool. Conftest's exit code is discarded, and `tf-local policy-result` fails when it cannot read the result or
the result does not match the number of rules.

## Reading failures

A line starting with `❌ hcl-input:` is a failure at a stage before Conftest. Fix the file and position that line names (write `.tf.json` in HCL, and
a symlink as the real file).

| ID | Meaning | How to fix |
| --- | --- | --- |
| `LY001` | The declaration (`decl.json`) is malformed. `attachments` is not a non-empty object; an item does not hold exactly the keys `parents`, `optional`, `parent_arguments`, `whole_document`; a parent type of `parent_arguments` is not in that item's `parents`; `whole_document` is `true` but the parent arguments are not exactly one; a reason in `not_attachments` is empty; the same type is in both categories; `singletons` is not a non-empty object, or a type's value is not a non-empty array of owning usecase names without duplicates, or a type is not in `not_attachments` or not in the Provider schema (`data.layer_schema`; `LY306` when it cannot be read); `unrelated_deprecated_arguments` or `inline_owned` is malformed or has a type that is not a parent type; the same argument is in both `parent_arguments` and `unrelated_deprecated_arguments`; an argument of `inline_owned` is in no `parent_arguments`; `inline_owned_modules` is malformed (including when a type in `addresses` is not a parent type or has an index key), or an argument is in no `parent_arguments`, or the same argument is also in `inline_owned`; the unwritten value of the same argument disagrees between items | Fix the declaration |
| `LY002` | A scan root has neither `.tf` nor `.tf.json`. Or the set of `.tf` and `.tf.json` the input (hcl-input) read differs from the `hcl-tally` list of configuration files | Make the files in the difference real files, or move them out of the scan roots |
| `LY003` | A scan root has a JSON configuration (`.tf.json`). The check does not interpret it (ADR-0501 decision 5, ADR-0103 decision 11) | Write it in HCL (`.tf`) |
| `LY004` | The input is malformed (the shape `lib.hcl_input` reads: the shape of blocks, attributes, expressions, references and steps, the expression kind of index steps, `within` pointing at an index step, `filter` being a boolean), or the set of files read as syntax differs from the `hcl-tally` list, or the count of top-level blocks per file differs from the line-start count, or that independent count was not passed. In this case, the other rules that read the input are not evaluated (the rules on the shape of the declaration and the list that do not read the input, such as `LY001` and `LY311`, appear alongside if they have errors) | Start it from `make layer-check`. Align the output shape of `scripts/terraform/hcl-input` with the shape `conftest/hcl/lib/hcl_input.rego` reads |
| `LY101` | A `.tf` directly under `usecases/<use-case>/` has a `resource` (decision 14) | Place it in a module; the usecase composes modules |
| `LY102` | A `.tf` directly under `usecases/<use-case>/` has a `provider` (decision 14) | Place it in the env root |
| `LY103` | A `.tf` directly under `usecases/<use-case>/` has a block that only a root module can have (`import`, `backend` and `cloud` of `terraform`) (decision 14) | Place it in the env root |
| `LY201` | A module `source` is not a literal starting with `./` or `../` (decision 17, ADR-0205 decision 3) | Make it a relative path within the repository |
| `LY202` | The normalized `source` points outside the scan roots | Point at a layer location within the repository |
| `LY203` | `source` points at a target the caller's layer does not allow (decision 17) | Call a target the layer allows |
| `LY204` | The directory `source` points at has no `.tf` | Fix the target |
| `LY205` | The directory calling a module is not any layer location (decision 12) | Move it to a layer location |
| `LY206` | Module calls form a cycle | Break the cycle |
| `LY301` | An argument of an attachment-type resource that points at its parent does not reference only resources of the declared parent types in the same module (decision 18) | Place it in the same module as the parent resource, and reference the parent |
| `LY302` | A non-`optional` attachment-type resource has none of the declared parent arguments | If the Provider renamed the argument, fix the declaration |
| `LY304` | A resource of a parent type writes an argument declared as writing the same setting as the attachment type (`parent_arguments`). Regardless of value (`null`, `[]`, an empty block and `dynamic` also count as written) (decision 18) | Write it in the attachment-type resource |
| `LY305` | Separate resources of the same type that replace the whole document (`whole_document`) point at the same parent. Their parent selections ("Parent selection" below) are both unindexed, the same literal index, or one is unindexed | Merge them into one resource |
| `LY306` | Matching against the Provider schema. `data.layer_schema` is missing, empty or malformed; a parent type is not in the schema or has no writable argument; a deprecated writable argument of a parent type is in neither `parent_arguments` nor `unrelated_deprecated_arguments`; a declared argument is not a writable argument in the schema; an argument of `unrelated_deprecated_arguments` is not deprecated; an unwritten value does not match the schema kind (`[]` for a block, `null` for an attribute) | If you upgraded the Provider version, classify the added deprecated arguments. Fix the declared argument names |
| `LY307` | An attachment-type resource whose `parent_arguments` include a parent argument declared as exclusively owned (`inline_owned`, or `inline_owned_modules` within a declared module) points at that parent (the proviso of decision 18) | Write it with the parent argument |
| `LY308` | Separate resources of the same type that replace the whole document point at the same parent leaf, and whether they are the same instance cannot be judged from the references. Either has `count` or `for_each`, or the parent selection cannot be judged | Merge them into one resource, or point at separate instances with literal indexes |
| `LY309` | Among the possible values of `policy_arn` of `aws_iam_role_policy_attachment`, there is something (a reference, a literal, or an expression whose content cannot be read) that is neither a reference to an `aws_iam_policy` in the same module nor an AWS managed policy ARN; or there is no possible value; or `policy_arn` is not written (ADR-0301 decision 21; "Policy references" below) | Place an `aws_iam_policy` in the same module and reference it. Write an AWS managed policy ARN as a literal, or as a template that builds only the partition from `data.aws_partition` |
| `LY310` | The module directory named by `inline_owned_modules` has no resource of the declared type writing the declared argument, or a resource (type and name) in `addresses` is not a parent writing the argument in that module | Remove the declaration, or fix the directory or address |
| `LY311` | The list (`data.owned_attributes`) is not a non-empty array of items holding only `type` and `attribute` (non-empty strings; `attribute` is not `all`). It fails even when the tree has no `ignore_changes` | Start it from `make layer-check`, and confirm that `tf-local owned-attrs` can read the ADR-0601 table |
| `LY312` | `ignore_changes` of a `lifecycle` directly under a top-level `resource` has any of: `all`, an attribute not in the list, a quoted string, a partial attribute (an index or a `.` continuation), an expression. Only a list of attribute names that are in the list paired with that resource's type is allowed. An empty list `[]` also fails —— the input JSON folds constant expressions into values, so `[]` cannot be distinguished from an expression that folds to `[]` (`true ? [] : []`). If zero attributes are ignored, do not write `ignore_changes`. `data` and `module` are not looked at. If the list is malformed, it is not evaluated (only LY311 fails) | To add to the list, revise ADR-0601 decision 20 |
| `LY303` | A resource type in use is in neither `attachments` nor `not_attachments` of the declaration. Appearing only as a parent type does not count as classified | Classify it by the criteria below and add it to the declaration |
| `LY401` | A resource of a type declared as one-per-account-or-region (`singletons`) is outside the declared owning usecase (`usecases/<owner>/`). Declarations in env roots, general modules and other usecases fail (decision 16). Data sources are not looked at | Place it in the owning usecase; other usecases receive the identifier |
| `LY501` | In a module call in a `.tf`, the lower bound of the caller's `required_version` is below the called module's lower bound. Terraform requires the called module's `required_version` to be satisfied as well, so the caller cannot be initialized at its declared lower bound (ADR-0205 decision 8). The `module` of a test `run` is not looked at (requirements specific to tests do not propagate to the caller) | Make the caller's lower bound at least the called module's lower bound |
| `LY502` | `required_version` cannot be read as a string `>= x.y.z` or `>= x.y.z, < a.b.c` (with versions valid as SemVer) (a form with two lower-bound terms is not read either), there are two or more in one directory, or the caller or callee of a module call does not declare it | Write exactly one, in the form `>= x.y.z, < 2.0.0` |
| `LY503` | The lower bound of `required_version` equals the Terraform pin in `mise.toml` (the declaration's `terraform_pin`) (ADR-0502 decision 2) | Derive the lower bound from the features used |
| `LY504` | The declaration's `terraform_pin` is not an `x.y.z` string (pre-release and build markers are not accepted either) | Confirm that the key `terraform_pin` is at the top level of `decl.json` (add it if missing), and copy the `mise.toml` version with `make versions-apply` |
| `LY601` | `variable "project"` in a `.tf` directly under `usecases/<use-case>/` does not have, as the `condition` of its `validation`, the shape in which one `for` is the argument of `alltrue`, the iteration target is the output `cloud_words` of the `modules/project-token` module (the resolved `source`) called from the same directory, and the value is `contains([false], strcontains(var.project, <iterated-word>))` (ADR-0210 decision 5). Writing the negation as a unary expression (`!`) also fails, because its content does not appear in the input and whether it tests the iterated word cannot be seen. `variable "project"` under `internal/` is not looked at | Call `modules/project-token` in the same directory and use `condition = alltrue([for w in module.<name>.cloud_words : contains([false], strcontains(var.project, w))])` |

## Determining the layer

The layer is determined by the directory position (decision 12). A directory under `env/` is env, `usecases/<use-case>` is usecase,
`usecases/<use-case>/internal/<module>` is a usecase module, `usecases/<use-case>/reference` is reference, and
`modules/<module>` is a general module. Any other directory (including under `usecases/<use-case>/tests/`) is not a layer location;
calling a module from it fails with `LY205`, and pointing at it fails with `LY203`. `source` is judged by the path after joining it with the directory and resolving `.` and `..` textually,
and the existence of the target is judged by the set of directories of the `.tf` files read.

## Following arguments that point at the parent

The references in the expression of an argument pointing at the parent are read from the attribute's `refs` in the input. `scripts/terraform/hcl-input` walks the expression as a syntax tree and extracts the references
(the root and the attribute, index and splat steps). Literal strings, the `$${` escape, comments, iteration variables of `for` expressions (including
same-named ones when nested), and one-word object keys without parentheses are not references. References inside template interpolations and directives, conditional expressions, function arguments,
and parenthesized object keys are all references. The set of extracted references is matched against `Variables()` of `hclsyntax`
before writing. Rego turns each reference into a token of the root and the first step's name (`aws_s3_bucket.this`, `local.x`), and follows it as follows.

- `local.<name>` is followed to all references of the attribute of that name in the `locals` of the same directory. A `local` without a definition is a reference that cannot be followed and is a violation
- `each.key` and `each.value` are followed to all references of that resource's `for_each`
- The content of an index directly after the root and first name of a reference (`aws_s3_bucket.this[...]`, `local.all[...]`) only selects the parent, so it is not followed.
  Further nested indexes inside that index are not followed either. Indexes after an attribute, the second and later indexes, indexes after a function call, parentheses or tuple,
  and indexes inside expressions after a splat are followed. `count.index` is not counted as a reference
- The content of a `for` expression's condition (after `if`) only filters elements and does not produce a value pointing at the parent, so it is not followed. The collection and value of a `for` expression
  inside that condition are not followed either. The collection, key and value of a `for` expression that has a condition are followed
- A reference whose first step is not a name (including root-only ones) becomes a root-only token and does not pass as a parent

If there is no followed reference, or even one is not a resource of a declared parent type declared in the same directory, it is a violation.
An argument with `*` as its parent type (a polymorphic parent type) may point to a resource of any type in the same directory.

### Parent selection (LY305, LY308)

For each resource of a type that replaces the whole document, determine the parent leaf followed from the argument pointing at the parent, and how that leaf is selected. The selection is read from the step directly after
the first name of the leaf reference. If there is no step or it is an attribute, it is "unindexed"; if it is an index and the input expression kind is `literal`, it is "literal"
(a numeric-looking string is converted to a number, and `this[0]` and `this["0"]` read the same); otherwise it is "cannot be judged". A leaf reached via a `local`
inherits the selection of the references in that `local`'s definition. A leaf reached by indexing a `local` (`local.all[each.key]`), and a leaf reached via `each` by following
to the `for_each` expression, are "cannot be judged". Only pairs of separate resources of the same type in the same directory are compared.
Instances of `count` and `for_each` of one resource are not compared with each other.

### Policy references (LY309)

`policy_arn` of `aws_iam_role_policy_attachment` passes when every possible value is one of the following and at least one exists.
A resource that does not write `policy_arn` fails.

- Reference: what it follows to by the method above is an `aws_iam_policy` declared in the same directory
- Literal: a string of the form `arn:<partition>:iam::aws:policy/<path><name>` (partition is a name that is `aws` or starts with `aws-`)
- Template: has only the three parts `arn:`, `${<partition>}` and `:iam::aws:policy/<path><name>`, and `<partition>` is
  `data.aws_partition.<name>.partition`, or what an alias consisting only of `local.<name>` follows to is that. It is read as this form only when it is the whole attribute expression or the whole value of a `local`,
  and nothing beyond that `local` is followed

The possible values are collected from the attribute expression, the `local` expressions followed by the reference-following method, and the `for_each` expression when following `each`.
Strings inside literal values (object values and array elements), the literal parts of templates, tuple elements, and object values are
counted. Object keys are counted only when `policy_arn` references `each.key`. Indexes inside reference steps are not counted. Function
calls, `for` expressions, and expressions whose content cannot be read as syntax (conditionals, splats, operators, expression indexes) cannot determine which value flows, so
they are violations in themselves (the content of a `for` expression is not followed). However, when the whole attribute expression is `aws_iam_policy.<name>[each.key].arn`, that resource's `for_each` is
exactly `aws_iam_policy.<name>` (the same name), and `aws_iam_policy.<name>` in the same module has its own `for_each`
(any expression), the index can only be a key of an instance of the same policy, so it is read as a reference rather than failing as an expression index.
An index that is not `each.key` itself, a `for_each` that is another policy or an expression transforming `aws_iam_policy.<name>` or goes through a `local`,
a referenced policy without `for_each` (`each.key` is not a key of its instances), reading an attribute other than `arn`, and interposing parentheses, an object or a function call
(such as `({ a = aws_iam_policy.p[each.key].arn, b = "..." }).b`) fail as expression indexes. This shape is read because `scripts/terraform/hcl-input`
writes, as `indexed_traversal`, only an expression where steps follow directly the result of indexing a reference with a reference. A `local` is read as a whole
expression, so even for a `local` that passes only some attribute of an object to `policy_arn`, the literals of the other attributes are counted.

Writing `policy_arn` with a function call such as `one()`, `try()`, `element()` or `toset()`, or with a conditional, fails as an expression whose value cannot be determined.
Reference a policy by index, as in `aws_iam_policy.x[0].arn`, or write `aws_iam_policy.x[each.key].arn` under
`for_each = aws_iam_policy.x`. When written in this form and the referenced `aws_iam_policy.x` has neither `for_each` nor `count`,
the message advises: if there is one policy, remove the attachment's `for_each` and reference `aws_iam_policy.x.arn` directly; to grant
per key, put `for_each` on the policy itself. When it has only `count`, it advises removing the attachment's `for_each` and
referencing `aws_iam_policy.x[0].arn`, and, to grant per key, changing the policy's `count` to `for_each`.
When a partition alias `local` is cyclic or points at a `local` without a definition, it is not read as a template either, and fails.

Decision 21 covers only grants to roles, so the attachment types for users and groups are not looked at.

## Declaration

[`decl.json`](decl.json) holds it.

- `terraform_pin`: A copy of the Terraform version in `mise.toml`. `make versions-apply` writes it and `make versions-check` fails on drift. `LY503` reads it

- `attachments`: For each attachment resource type, `parents` (from an argument pointing at the parent to the array of types accepted as parents) and
  `optional` (whether it may write none of the declared parent arguments). Arguments are written as a dotted sequence spanning blocks, like
  `protected_resource.s3_bucket.bucket_name`, and a block written with `dynamic` is read as the same argument. The rule that folds `dynamic.<name>.content` into
  `<name>` is held by `scripts/terraform/hcl-input`, and it folds any depth of nesting
- `not_attachments`: Types that are not attachment types, and the reason. A type that becomes a parent is also placed here to state that it is not itself an attachment type
- `parent_arguments` of each item in `attachments`: From a parent type to the parent arguments that write the same setting as that attachment type, and their unwritten values
  (`null` for an attribute, `[]` for a block). If there are none, state an empty object explicitly. `whole_document`: whether it is a type that replaces the whole document of the parent's
  setting (boolean). So that omission is not read as "none", it is stated explicitly on every item
- `unrelated_deprecated_arguments`: Arguments of an attachment type's parent type that are deprecated but do not write the same setting as the attachment type, with
  a reason (`reason`) and the unwritten value (`unwritten`). A deprecated argument is always placed in either `parent_arguments` or here (`LY306`)
- `inline_owned`: Arguments declared as exclusively owning the parent's whole set of settings through the parent argument, and the reason. Those arguments are excluded from `LY304`, and
  placing an attachment type that writes the same setting on that parent fails with `LY307`
- `inline_owned_modules`: A declaration applying the same treatment as `inline_owned` only to parents inside the named module directories. From a parent type, to
  the argument, and from the module directory (relative to the repository root; not ending in `/`) to `reason` (the reason) and `addresses` (the addresses of
  that parent in the plan, without index keys). The same type in modules outside the declaration stays subject to `LY304`. If the named module has no resource writing the argument,
  or a resource (type and name) of an address is not a parent writing the argument in that module, it fails with `LY310`. The address's
  module path is not visible from HCL, so it is not checked. The plan check derives the exclusively owned addresses from here (`conftest/plan/README.md`).
  If absent, it is read as empty
- `singletons`: From a type that can exist only once per account or region (the management account for organization settings) to the array of names of the
  usecases that hold it (`LY401`). Types are limited to those in `not_attachments`. The Policy Test `PLAN-ACB-06` derives the owner of the password policy from
  here, and `PLAN-ACB-00` checks that the types of account-baseline's declaration are here with owner `account-baseline`
  (`conftest/plan/README.md`). When adding a type, confirm that the Provider docs or the AWS API docs state explicitly that only one can exist per account or
  region, or that a second declaration overwrites the first.
  `aws_config_configuration_recorder_status` is an attachment type; `LY301` requires the parent recorder to be in the same module,
  and it is bound to the recorder's owner, so it is not listed in `singletons`
- The Policy Test derives the declaration of ADR-0402 decision 17 for protected types from `parent_arguments` and `unrelated_deprecated_arguments`
  ("Declaration" in `conftest/plan/README.md`)

### Classification criteria

An attachment type is a resource that names exactly one parent resource and rewrites that parent's attributes (policy, setting, set of rules, association).
Its identity is determined by the pair of parent and arguments, and even if it has its own name or ARN, it presupposes the parent's existence.

- An association joining two resources (such as `aws_iam_role_policy_attachment`) is included as an attachment type, and its parent is the protected side
  (the side holding the invariant). The other argument is not declared
- Child resources with their own identity and lifecycle (such as `aws_lb_listener`) and resources configured per account or region
  are placed in `not_attachments`. A type whose parent Terraform does not create is also placed in `not_attachments`, because its parent cannot be in the same module
- Confirm the arguments pointing at the parent and the parent types in the Provider schema (ADR-0501 decision 21). `optional` is `true` when none of the declared parent arguments
  is `required` in the schema
- `parent_arguments` lists the arguments that the Provider schema deprecates and that it tells you to replace with that attachment type, and arguments that, even if
  not deprecated, the resource's NOTE says overwrite or conflict when combined with the attachment type (ADR-0102 decision 18).
  Arguments whose NOTE allows combination with `ignore_changes` of `lifecycle`, and arguments like tags whose NOTE tells only of per-key conflicts, are not listed
- `whole_document` is `true` only for types whose Provider docs or AWS API docs state explicitly that it replaces the whole of the parent's setting, or that only one can
  exist per parent. A type that cannot be confirmed is `false`

## What is not guaranteed

- The correctness of the declaration. A type with a wrong classification, parent argument, parent type or `optional` falls out of the check to the extent of that error. For a type with `optional`
  wrongly set to `true`, `LY302` does not work
- Among duplicates where instances of `count` and `for_each` of one resource of a type that replaces the whole document point at the same parent, those that do not select the parent
  directly by `each.key` or `count.index` (also `each.value` if `for_each` is the parent resource itself)
  (guarantee scope of ADR-0102). Pairs between separate resources that cannot be judged fall to the failing side with `LY308`
- The correctness of the declaration of decision 18. The parent arguments that write the same setting (`parent_arguments`) are chosen from what the resource's NOTE tells, and
  whether it replaces the whole document (`whole_document`) is judged from the Provider docs and the AWS API docs. Neither can be judged by machine,
  so they are review points for a Pull Request that changes the declaration (verification method of ADR-0102)
- A parent selected by a reference inside the index directly after a reference. `aws_s3_bucket.this[module.x.key]` passes `aws_s3_bucket.this` as the parent
- Following an iteration variable inside the `content` of a `dynamic` (`protected_resource.value`) to `for_each`. The iteration variable is a reference that cannot be followed and is a violation
- The count of nested blocks and attributes. Only the set of files and the count of top-level blocks are matched against the independent count; nested
  blocks and attributes are not counted independently. That `hcl-input` outputs nested blocks (including ones without attributes and `dynamic`) and attributes without dropping them is
  pinned by the Go tests of `hcl-input`
- A resource in a directory that has no module call and is not a layer location does not hit `LY101`. If it is an attachment type,
  `LY301` looks at it
- A single-instance type not in `singletons`. That the Pull Request starting to use the type adds it to the declaration is a review matter
- `singletons` determines the owner per type. Even a type with one instance per setting key (the kind of alternate contact, the SSM service setting ID)
  cannot be split by key and held by separate usecases
- The `source` of `module` in a `run` of `.tftest.hcl`
- `.tf` outside the scan roots. Placing configuration files outside the roots fails in `make infra-code-gate`
