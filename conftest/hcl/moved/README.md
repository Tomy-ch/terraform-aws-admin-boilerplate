# Migration for changes to internal resource addresses

Checks [ADR-0202](../../../docs/adr/0202-internal-topology-as-implementation-detail.md) decision 6 (a change to an internal resource address
provides a migration such as a `moved` block in the same change) against the HCL source (the Static Analysis in the same ADR's Verification;
[ADR-0501](../../../docs/adr/0501-development-tooling-composition.md) decision 5 assigns it to Conftest as a convention on the structure of the source).
What is required is owned by the ADR and is not restated here.

It is started with `make moved-check`. In CI, `tf-lint` in `terraform-gates.yaml` (called by the Pull Request gate, the line verification, and the scheduled verification)
runs `moved-verify` within the `make tf-static-check` set and `moved-detect` in a separate step.

| Stage | make | What it judges |
| --- | --- | --- |
| Rego tests | `moved-verify` | Each deny ID has violating and non-violating tests, and all tests ran and passed (`infra-code-gate rego-tests`) |
| Check | `moved-detect` | Reads the tree of the first parent of the commit under check (extracted from the local commit by `scripts/terraform/moved-check base`) and the HEAD tree, each with `scripts/terraform/hcl-input` and `scripts/terraform/hcl-tally`; `scripts/terraform/moved-check bundle` bundles the parent tree into data `moved_base`, and the check runs with the HEAD tree as input. The number of rules evaluated is matched against the number of `deny contains` in `moved.rego` (`tf-local policy-result`) |

## What is compared

- Declarations: the `resource "<type>" "<name>"` and `module "<name>"` blocks in `.tf` under `usecases`, `modules`, and `env` (per directory, in units of addresses without keys). `tests` and `reference` directly under a module's directory, and files Terraform does not read as configuration (names starting with `.`, ending with `~`, or starting and ending with `#`), are not seen
- Vanished declarations: those in directory D of the parent tree and not in the same D of the HEAD tree (call the address a)
- What covers them (the `from` of `moved` and `removed` in the HEAD tree. Only addresses without an index are counted. A `from` with an index moves only one instance, so it does not cover a declaration)
  - A `from` with the same address as a (either `moved` or `removed`)
  - A `removed` whose `from` is an ancestor module of a (for example, `from = module.m` covers `module.m.aws_x.a`)
  - A `moved` whose `from` is an ancestor module of a, when the directory reached by following `to` (a sequence of `module.<name>` steps) and the remaining module steps of a through the calls in the HEAD tree has the remaining declaration of a, or a `moved` or `removed` that names it in `from` (a declaration not present at the destination needs a separate `removed`). In intermediate directories too, one that names in `from` the remaining address as seen from there is counted. `to` and the remaining module steps are each followed up to 4 steps. When the same call name has two or more destinations (override files, etc.), it is not followed and does not cover
- Retired env roots: when the directory D of a vanished declaration is an env root (`env/<env>` or `env/<env>/identity`), the HEAD tree has no file under D, and `<env>` is not in `env` of the deploy branch declaration (`deploy` in `.github/settings/branches.json`) (the declaration is read by `scripts/terraform/moved-check envs` with `lib/branchdecl`, which passes the set of envs to data `deploy_envs`), D's declarations require nothing to cover them
- Where to look: inside D and in all of D's callers. A caller is a module call in the parent tree whose source resolves to D (excluding calls in `tests`, `reference`, and files Terraform does not read), and the search uses the address prefixed with `module.<call-name>.`. Callers are followed up to 4 levels
- Scope confirmation: each of the two trees has `.tf` under `usecases`, `modules`, and `env`, and `resource` has two labels and `module` has one

## Reading failures

| ID | Meaning | How to fix |
| --- | --- | --- |
| `MV001` | `data.moved_base` is missing, malformed, or disagrees with the independent count (hcl-tally). The number of labels of `resource` or `module` in the parent tree is wrong | Start it from `make moved-check` |
| `MV002` | The parent tree's `usecases`, `modules`, and `env` have no declaration to compare. One of the trees lacks `.tf` in any of `usecases`, `modules`, or `env` (a missing scan root) | Check the extraction and the scan roots |
| `MV005` | The HEAD tree's input (the hcl-input JSON) is malformed or disagrees with the independent count. The number of labels of `resource` or `module` in the HEAD tree is wrong | Start it from `make moved-check` |
| `MV003` | The set of envs for confirming retirement (`data.deploy_envs`) is missing, empty, or has an element not in the shape of an env. It fails even when no root has vanished | Start it from `make moved-check`. Fix the declaration |
| `MV101` | No `moved` or `removed` covering the vanished declaration exists in D or in any of its callers | Put `moved { from = <old-address>  to = <new-address> }` in the same change, or `removed { from = <old-address> }` if the deletion is intended |
| `MV102` | The `from` of `moved` or `removed` cannot be read as a traversal of attributes and indexes (a string, a splat, etc.) | Write `from` as a traversal |

## What is not guaranteed

- Changes to the key set of `for_each` or `count` (where the declaration is the same and only the instance keys change, including switching from `count` to `for_each`). The key set is sometimes not determinable from HCL
- `data` declarations, and the `tests` and `reference` trees (which hold no state)
- That `to` of `moved` points to the right destination (except when an ancestor-module `moved` has the destination's declarations confirmed)
- That a `moved` that moves one instance at a time (a `from` with an index) moved every instance. Only a `from` without an index covers a declaration
- The comparison is against the first parent of the commit under check, so after a change that added a `moved` enters the line, while some deploy branch (env) has not yet applied that change, removing that `moved` in a later change does not fail (the parent tree has no old declaration). That env's promotion becomes a deletion of the old address and a creation of the new address
- Configurations that follow callers deeper than 4 levels
- Where the state of a retired env root goes. A change that removes the root's directory together with the env in the declaration passes on the premise that the root's state is not moved with Terraform and is discarded together with that env's account
