# Infra-code detection (code embedded in the infrastructure)

It is started with `make infra-code-gate`, and the CI required context has the same name. Its content is split into three stages.

| Stage | make | What it judges |
| --- | --- | --- |
| Rego tests | `infra-code-verify` | Each deny is verified with both an input that violates it and an input that does not (the discipline of ADR-0402 decisions 7-9) |
| Declaration cross-check | `infra-code-decl-check` | The existence of source locations, referenced ADRs, the language's required contexts, code owner declarations, required declarations |
| Detection | `infra-code-detect` | The shape of the input and the independent counts (the file list and line-start block counts of `scripts/terraform/hcl-tally`), type classification, matching of the constructs that execute code against the allowlist, paths, and that the rules were evaluated |

What can be judged from the HCL source is owned by the Rego in this tree, and what reads the file system, Markdown, and other
declarations is owned by [`scripts/terraform/infra-code-gate`](../../../scripts/README.md). This is because Rego cannot see the
file system and Conftest does not read Markdown (ADR-0103 decision 11).

The input is a single JSON that [`scripts/terraform/hcl-input`](../../../scripts/README.md) builds from every regular file under
the scan roots (ADR-0501 decision 5), and the namespace `infra_code` evaluates it in one pass. Whether an allowlist entry matches
no construct cannot be decided without seeing every file. If hcl-input fails, make stops there and does not start Conftest
(fix the file named by the line starting with `❌ hcl-input:`). Conftest's violations are reported by `infra-code-gate count`.

## Reading failures

A deny message starts with a fixed ID and includes what to fix.

| ID | Meaning | How to fix |
| --- | --- | --- |
| `IC001` | A file in the scan roots is neither a configuration file nor an unsupported input, and matches no exclusion declaration (`.md` and `.tftpl` in [`input.rego`](input.rego), and `.terraform.lock.hcl`) | Remove it from the scan roots. If that is not possible, add it to the exclusions in `input.rego` |
| `IC002` | A JSON configuration (`.tf.json`, etc.) or `.tfquery.hcl` | Write it in HCL. Detection does not interpret these |
| `IC003` | A top-level block that cannot be interpreted | Make detection able to read that block before using it |
| `IC004` | The declaration has an unknown key. A type row's `executes_code` is not `true` / `false`. An allowlist entry lacks `id` or `owner`. An entry's `reasons` is not a non-empty array of reason codes without duplicates. A provider's `command_blocks` is not an array without duplicates of positions that can be written in a `command_block:<block>` code. The declaration itself is missing | Fix the key's spelling / write the missing key |
| `IC005` | The shape of the input (the hcl-input JSON) is wrong. Or the set of files read differs from the `hcl-tally` list, or the per-file count of top-level blocks differs from the line-start count. On a broken input, the rules that read it are not evaluated | Start it from `make infra-code-gate`. A difference from the line-start count means a block-head shape is at the start of a line in a heredoc or block comment |
| `IC010` | A type not in the type classification | Add a row to `types` in [`decl.json`](decl.json) |
| `IC011` | Infrastructure code not in the allowlist. Or, among detections of a construct that is in the allowlist, one for a reason the entry's `reasons` does not list | Add an entry to `allowlist`. If this repository owns the code, write the ADR of ADR-0103 decision 13. If the entry exists, add the reason to `reasons` only when the code is intended |
| `IC012` | A type that decision 9 places on the decision 5 side is classified on the other side | Set `executes_code` to `true` |
| `IC013` / `IC014` | A provider not in the provider classification / a source that is not a literal. The source in `required_providers` is in scope even without a provider block | Add a row to `providers` / make the source a literal |
| `IC020` | An allowlist entry matches no infrastructure code. Or a reason in the entry's `reasons` matches no detection of that construct | Delete the entry / remove that reason from `reasons` |
| `IC030`-`IC033` | Path violations of an allowlist entry (decision 15) | As the message says |
| `IC034` | An allowlist entry has an argument that passes code as a list (`program` of `external`, etc.) | It cannot be put on the allowlist, because which element is code cannot be decided and the path cannot be checked |

The fix for `IC010` and `IC011` is to add a declaration, but each row of the declaration is subject to code owner review
(ADR-0103 decision 14).

## Declaration

[`decl.json`](decl.json) holds it in one place (ADR-0103 decision 12). Its path is held only by `IC_DECL` in
`.makefiles/terraform/infra-code.mk`, and the same file is passed to Conftest's `--data` and to `-decl` of `infra-code-gate decl`.
Passing a directory to `--data` deep-merges the other files in it into the detection input as well.

## Writing the declaration

A key of `types` is `<kind>.<type>`, where the kind is `resource` / `data` / `ephemeral` / `action`.
For a type whose `executes_code` is `true`, every construct that appears is detected regardless of its arguments.
`path_args` are arguments that point to a file in this repository, and `body_args` are arguments that hold a code body;
both are used to judge the path of an allowlist entry (decision 15).

A key of `providers` is a source address (`registry.terraform.io/<namespace>/<name>`). `command_blocks` lists, `.`-separated,
the positions of blocks that execute commands. An `exec` block at any depth is detected without being listed here.
The same applies to an `exec` key of an object in an attribute value, including one written in the result expression of a `for` expression (the value, and the key of an object `for`)
(even if the result expression is a literal constant, that key is a real configuration key, so it is counted). Keys in the iteration target and condition of a `for` expression
do not become result keys, so they are not counted. A map in a literal value is not re-read as an expression even if it has the same keys (`kind`, etc.) as an expression node. In a provider's configuration, a `for` expression, an expression whose inside cannot be read as syntax
(conditional, splat, operator, expression index), and an object whose keys are not literals can hide `exec` inside, so they are detected as infrastructure code
with the reason "unresolvable expression" (`IC011`; to use one, add an entry to the allowlist). For a provider whose `command_blocks` is not empty,
the values of references, function calls, and interpolations (`kubernetes = local.k`, `merge(var.v, {...})`, `"${var.h}"`) can also hide
`exec` in what they refer to, so they are detected as "unresolvable expression". References in a provider whose `command_blocks` is empty (`hashicorp/aws`) are not detected.

An allowlist entry's `id` is `<declaring-module-directory>#<kind>.<type>.<name>`. A provider is written
`<module-directory>#provider.<name>[.<alias>]`, a provider in `.tftest.hcl` `<file>#provider.<name>`,
and a `removed` block with a provisioner `<module-directory>#removed.<from-address>`.
However many times a module is called, one entry is enough.

An entry's `reasons` is an array of the reason codes of the detections accepted for that construct (ADR-0103 decision 12). An entry passes only
detections for the reasons it lists. A detection for a reason it does not list fails with `IC011`, and a reason that matches no detection of that construct fails with `IC020`.

| Code | Detection reason |
| --- | --- |
| `type` | A type whose `executes_code` is `true` (decision 9) |
| `provisioner` | A provisioner (including those of `removed` blocks) |
| `provider_exec` | `exec` in a provider's configuration |
| `unresolved` | A provider configuration whose inside cannot be read (the "unresolvable expression" above) |
| `command_block:<block>` | A provider block declared in `command_blocks` (`<block>` is the declared position) |

| `owner` | Keys it has |
| --- | --- |
| `repository` | `source` (the source location), `language`, `adr` (`<scope>/<slug>`), `reasons` |
| `external` | `repository` (`<host>/<owner>/<repo>`), `reasons` |

When adding an entry owned by this repository, also add the `source` line to [`.github/CODEOWNERS`](../../../.github/CODEOWNERS).
The `language` must be in `languages`, and its `contexts` must be in the required declaration (ADR-0103 decision 18).

For an entry with inline code (`code` of CloudFront Functions, etc.), write the declared file itself in `source`.

## Reading values

hcl-input passes the values of `path_args` and `body_args` with their expression kind (`conftest/hcl/lib/hcl_input.rego`), and `category` in [`allowlist.rego`](allowlist.rego)
splits them into four: a string literal (inline code or a path), an expression (template, function call,
reference, `for` expression, other; a path if it is a `file()`-family call), a list (`IC034`), and anything else (`IC030`). The string of an expression is not read.

## What is not guaranteed

- References are not followed. If an attribute value of a provider whose `command_blocks` is empty is a reference or a function call,
  `exec` inside the referred value is not seen
- Providers whose alias is not a literal get the same `id` (`<解けない alias>`, the literal that `alias_of` returns) within the same module and match one entry
- Composition by override files is not reproduced. Detection is per block, so provisioners added by override files
  are detected too. Argument values after composition are not seen
- Completeness of `path_args` and `body_args`. Reviewing the type rows on a provider update that adds arguments is the job of review
  (ADR-0103 "What is not guaranteed")
- That the source, dependency libraries, and build procedure of code owned by this repository are in the repository (decision 17)
- That the contents of `user_data` are limited to boot processing (decision 19)
- Where a module's `source` points. Detection reads the HCL in the repository, so it does not see the contents of modules pulled
  from outside the repository. Restricting `source` to relative paths within the repository is the layer check (ADR-0102 decision 17)
- Only string literals, templates whose head alone is a `path.module` reference and whose rest is string, and
  `file()`-family functions taking one of these as the first argument (later arguments do not matter) are treated as statically determined paths. Everything else
  (including outputs of `data.archive_file`) fails
