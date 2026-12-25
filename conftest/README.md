# conftest

The place for the Rego that Conftest reads and its declarations. Each check has one tree, and its declaration is placed in `decl.json` inside that tree.
`make` starts each check separately, passing only that tree to `-p` and only that declaration file to `--data`.
`-p` reads only `.rego`, so placing the declaration inside the tree does not mix it into the Rego input.

| Tree | Check | Input | Declaration | Entry |
| --- | --- | --- | --- | --- |
| [`hcl/infra_code/`](hcl/infra_code/README.md) | Infra-code detection (code embedded in the infrastructure) ([ADR-0103](../docs/adr/0103-infrastructure-code-gate.md)) | JSON that `scripts/terraform/hcl-input` builds from the HCL source ([ADR-0501](../docs/adr/0501-development-tooling-composition.md) decision 5) | `hcl/infra_code/decl.json` | `make infra-code-gate` |
| [`hcl/resource_order/`](hcl/resource_order/README.md) | Resource creation order (ADR-0501 decision 5; the order is decided by the use case's ADR) | JSON that `scripts/terraform/hcl-input` builds from the HCL source (ADR-0501 decision 5) | `hcl/resource_order/decl.json` | `make resource-order-check` |
| [`hcl/layer/`](hcl/layer/README.md) | Layer rules ([ADR-0102](../docs/adr/0102-use-case-centric-scope.md) decisions 14, 16, 17, and 18; decision 16 is `LY401`), attachment references ([ADR-0301](../docs/adr/0301-least-privilege-policy.md) decision 21; `LY309`), and the shape of the `validation` of the project token ([ADR-0210](../docs/adr/0210-project-token-names-role-not-cloud.md) decision 5; `LY601`) | JSON that `scripts/terraform/hcl-input` builds from the HCL source (ADR-0501 decision 5) | `hcl/layer/decl.json`, and the lists of writable and deprecated arguments that `make layer-check` extracts from the locked AWS Provider schema (ADR-0102 decision 18) | `make layer-check` |
| [`hcl/root/`](hcl/root/README.md) | Invariants of the usecase composition a root calls and of the backend configuration ([ADR-0604](../docs/adr/0604-state-split-by-apply-role.md) decisions 2-4, 7, and 8) | JSON that `scripts/terraform/hcl-input` builds from the HCL source (ADR-0501 decision 5) | `hcl/root/decl.json` | `make root-check` |
| [`hcl/moved/`](hcl/moved/README.md) | A change to an internal resource address has `moved` or `removed` in the same change ([ADR-0202](../docs/adr/0202-internal-topology-as-implementation-detail.md) decision 6) | Two JSONs that `scripts/terraform/hcl-input` builds from the HEAD tree and from the tree of the first parent of the commit under check (extracted by `scripts/terraform/moved-check`) (ADR-0501 decision 5) | None | `make moved-check` |
| [`plan/`](plan/README.md) | Policy Test ([ADR-0402](../docs/adr/0402-policy-test-scope-and-verification.md)) | `terraform show -json` (ADR-0501 decision 8) | `plan/decl.json`, `hcl/layer/decl.json` (derives part of `inline_arguments`, ADR-0402 decision 17; `singletons` is read by `PLAN-ACB-00` and `PLAN-ACB-06`), and the list of deprecated arguments that `make tf-policy` extracts from the Provider schema (ADR-0402 decision 18) | `make tf-policy` |

`hcl/lib/` is the shared part (`hcl_input.rego`) for reading the JSON that `scripts/terraform/hcl-input` builds, and is not a check.
Checks that read HCL pass it as an additional `-p`. `hcl/lib/fixtures/` and the `fixtures/` of each check tree are Rego test
fixtures (txtar), which `*-verify` turns into JSON with `hcl-input fixtures` and passes to `opa test`. Rego tests are run with `opa test`,
and the check tree's declaration (`decl.json`) is not loaded as data. Do not place `.json`, `.yaml`, or `.yml` other than the declaration
under a tree (`infra-code-gate rego-tests` reports it as a violation).
