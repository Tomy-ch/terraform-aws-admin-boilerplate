# Terraform vocabulary

How to read node names and edge kinds in the graph `make graphify-update` builds (`tmp/graphify/graphify-out/graph.json`).
Extraction uses tree-sitter's HCL AST and uses no LLM.

## Nodes

A node's `label` shows its kind in a form close to a Terraform address.

| `label` form | What it represents |
| --- | --- |
| `<type>.<name>` (e.g. `aws_s3_bucket.this`) | A `resource` block |
| `data.<type>.<name>` | A `data` block |
| `var.<name>` | A `variable` block |
| `local.<name>` | One entry of `locals` |
| `output.<name>` | An `output` block |
| `module.<name>` | A `module` call |
| `Terraform module: <dir>` | The directory of a called module (the target of `module_source`) |

Every node has the following.

- `source_file` — the path of the defining `.tf` (relative to the extraction root)
- `source_location` — the first line of the definition (`L<line>`)
- `attributes` — the block's arguments that could be read literally from the AST (expressions stay as strings)

`*.tftest.hcl` is read, but it holds no symbols, so it rarely becomes a node.

## Edges

| `relation` | Direction | What it represents |
| --- | --- | --- |
| `references` | referrer → referenced | A reference inside an expression (`aws_s3_bucket.this.id`, `var.x`, `local.y`, `module.m.out`) |
| `contains` | file or grouping → block | Where the block is written |
| `depends_on` | declaring side → named side | An ordering stated explicitly with the `depends_on` argument |
| `module_source` | `module.<name>` → `Terraform module: <dir>` | A module call and the directory of its `source` |

## Limits when reading

- Only references that appear literally become edges. `for_each` and `count` expansion, the contents of `dynamic` blocks,
  names assembled from strings, and values passed in from outside do not become edges, or become a single pre-expansion edge.
- A missing edge does not mean a missing dependency. Never use it as grounds for "unused" or "safe".
- The extraction root is the whole repository, so blocks with the same name (such as `aws_s3_bucket.this` in each module)
  appear as separate nodes. Tell which one is which by `source_file`.
