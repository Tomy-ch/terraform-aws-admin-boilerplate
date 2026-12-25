# Resource creation order

Checks against the HCL source that a resource in a declared module has the declared resource in its `depends_on`
(the resource creation order that [ADR-0501](../../../docs/adr/0501-development-tooling-composition.md) decision 5 assigns to Conftest as a convention on the structure of the source).
The order does not appear in the output of `terraform show -json` (decision 5 of the same), so the Policy layer
(`conftest/plan/`) does not see it. Which order to keep is decided by the use case ADR that the declaration's `adr` names.

It is started with `make resource-order-check`. In CI, the Pull Request's Static Analysis layer job (`tf-lint` in `terraform-gates.yaml`)
runs it after TFLint, and for trees that are applied, `apply-resource-order-check` in `terraform-apply.yaml`
runs it. The apply job waits for it to succeed ("Apply job" in [`.github/workflows/README.md`](../../../.github/workflows/README.md)). The checks of the check itself are the Rego tests (`resource-order-verify`) and the Go tests of `scripts/terraform/hcl-input`, `scripts/terraform/hcl-tally`, and others.

| Stage | make | What it judges |
| --- | --- | --- |
| Rego tests | `resource-order-verify` | Each deny ID has both violating and non-violating tests, and all tests ran and passed (`infra-code-gate rego-tests`) |
| Check | `resource-order-detect` | Runs with a single JSON that [`scripts/terraform/hcl-input`](../../../scripts/README.md) read under the scan roots (`usecases` `modules` `env`) as input. Matches the set of `.tf` and `.tf.json` in the input, and the files read as syntax and their top-level block counts, against the independent count of [`scripts/terraform/hcl-tally`](../../../scripts/README.md), and matches the number of rules evaluated against the number of `deny contains` (`tf-local policy-result`) |

## Reading failures

| ID | Meaning | How to fix |
| --- | --- | --- |
| `RO001` | The declaration's `rules` is empty, or an entry is neither four non-empty strings `module` / `resource` / `after` / `adr` (`after` is `<type>.<name>` or `var.<name>`) nor six non-empty strings `module` / `call` / `target` / `input` / `value` / `adr` (`value` is `var.<name>` or an attribute of it, `module.<name>.<output>`, or `module.<name>[<n>].<output>`; `n` is an integer of 0 or more written without leading 0) | Fix the declaration |
| `RO002` | The scan roots have neither `.tf` nor `.tf.json`. Or the files the input (hcl-input) read differ from the `hcl-tally` list | Make the files in the list difference real files, or remove them from the scan roots. hcl-input fails symlinks first |
| `RO003` | The declared module's directory has no `.tf` | If the module moved, fix the declaration's `module` |
| `RO004` | The module does not have exactly one of the declared resource. If `after` is `var.<name>`, the module does not have exactly one of that variable | If the address or the input name changed, fix the declaration |
| `RO005` | The resource's `depends_on` does not have the declared resource | Restore `depends_on`. To change the order, change the `adr` decision first |
| `RO006` | The scan roots have a JSON configuration (`.tf.json`). The check does not interpret it (ADR-0501 decision 5, ADR-0103 decision 11) | Write it in HCL (`.tf`) |
| `RO007` | The shape of the input (the hcl-input JSON) is wrong. Or the set of files read as syntax and the top-level block counts differ from the independent count. On a broken input, the rules that read it are not evaluated | Start it from `make resource-order-check`. A difference in block counts means a block-head shape is at the start of a line in a heredoc or block comment |
| `RO008` | In a call rule, the module does not have exactly one `module.<call>`, its `source` does not point to `target`, or it does not pass `value` (`var.<name>` or an attribute of it, `module.<name>.<output>`, or `module.<name>[<n>].<output>` for a fixed instance of a call with `count`; `n` is an integer of 0 or more written without leading 0) as is to its `input`. `[<n>]` matches only when the expression index is a numeric literal whose value is `n`; a string index, splat, or variable or expression index does not match. The order identifier does not reach the callee's `depends_on` | Pass the input as is. To change the order, change the `adr` decision first |

## Declaration

[`decl.json`](decl.json) holds it. `module` is the directory from the scan root, `resource` and `after` are
`<type>.<name>` within the module (without an index key), and `adr` is the ADR that decided the order. `after` can also be `var.<name>`, which checks that the resource
references the input (such as the identifier of the grant of the creation permission) through `depends_on`. A call rule (`module` / `call` / `target` / `input` /
`value` / `adr`) checks that `module.<call>` in the module calls `target` and passes `value` as is to `input`, and, paired with the input rule, pins that the order identifier reaches the callee's
resource.

## What is not guaranteed

- Dependencies Terraform derives from references other than `depends_on`. Only that the declared dependency is explicit is checked. Of the elements of `depends_on`,
  only those whose steps are all attribute references are read as addresses
- The order of modules and resources not in the declaration
