---
name: graphify
description: >-
  Build, or fetch the CI-published graph for the work's base branch, and query a Terraform knowledge graph to locate definitions, trace references and module inputs, or map dependencies before a refactor (「構成をグラフにして」「この resource の参照元は？」). Requires the tools container or host uv and Python. Use $repo-truth for general repository facts. Never infer safety or non-use from the graph.
---

# Graphify

Build a knowledge graph of the Terraform configuration from the AST alone, and trace definitions and references. `mise.toml` declares the version of
`graphifyy` from PyPI, and `python/pylock.graphify.toml` pins its dependencies. Neither extraction nor querying
uses an LLM, and no API key is asked for. Report to the user in Japanese.

**The graph is a reading aid and is not part of the required checks** (constraint 3 of `AGENTS.md`).
The extractor may miss dynamic expressions, `for_each` expansion, and values passed in from outside. Never conclude
the absence of a dependency, non-use, or safety from a missing edge. On safety and non-use, answer only within what checks such as `terraform validate`,
TFLint and Policy Test actually showed. Depending on external Terraform modules is forbidden by
[ADR-0205](../../../docs/adr/0205-module-dependency-policy.md), and the graph cannot confirm compliance.
When asked about repository facts in general, point to `$repo-truth`.

## 1. Fetch the shared graph or build a graph

To ask about the structure of the work's base (the Pull Request's base), fetch the shared graph that CI built for each published branch
with `make graphify-fetch`. The source is resolved in order from the working branch, the chain of open PR bases, then the tracking branch on `origin`.
You can specify it explicitly with `GRAPHIFY_BRANCH=<publish-branch>`.

- Confirm that the source branch in the output (`取得元`) matches the work's base. If it differs, specify it again with `GRAPHIFY_BRANCH`.
- Check the generating commit in the output (`生成元の commit`) against the commit you are examining. Later changes and uncommitted changes are not included.
  When you answer, state which commit's graph you used.
- When the resolution stops, when the shared graph is missing or expired, or when `gh` has no authentication, show the output and stop.
  Do not guess and pick another branch.
- The fetch destination is `tmp/graphify/shared/<artifact-id>/`. Ask with the `GRAPH=` the output shows.

To ask with your local changes included, build the graph with one of the two, matching the runtime that is already set up.

| Runtime | Command |
| --- | --- |
| Container (default) | `make ai-graphify` runs in the `python_tools` image |
| Host | `make ai-graphify RUNNER_MODE=host` syncs from the lockfile into `tmp/python-tools/venv` with uv and Python, then runs |

It extracts the whole repository with `--code-only`. It does not read `tmp/` and the other paths `.gitignore` excludes.
`graph.json`, analysis helper files and the AST cache are written to `tmp/graphify/graphify-out/`.
If nothing changed, the cache is reused. Do not commit `tmp/graphify/`. If it is deleted, the next `make graphify` rebuilds it.

**If building fails, report and stop.** Do not repair it, and do not retry by another path.

| Output | Likely cause | What to tell the user |
| --- | --- | --- |
| On host, uv or Python is not on PATH, or the Python version differs from the declaration | The required tools or versions are not in place | That these are tools `make setup-host-tools-install` installs |
| On host, the lockfile sync failed, or on container, the image cannot be built | Drift from the declaration, a hash mismatch, a fetch failure | Show the relevant lines as is, and that `make py-lock-check` checks the lockfile |
| On container, cannot connect to Docker | The container path is unavailable | That the `RUNNER_MODE=host` path exists |

Do not install anything yourself. Do not use `pip install`, `uv tool install`, `pipx`, or a tool's `install` subcommand either
(*Introducing tools* in `AGENTS.md`).

## 2. Compose the question and confirm the original definition

Before querying and before interpreting the result, check node names and edge directions in `.claude/skills/graphify/references/terraform-vocabulary.md`.
Use the same runtime as when building, and pass natural language or a node name in `Q`.

```sh
make graphify-query Q='aws_s3_bucket.this を参照しているもの'
make graphify-query GRAPH=tmp/graphify/shared/<ID>/graph.json Q='...'
```

- If no graph exists, it fails and asks you to run `make graphify` or `make graphify-fetch` first.
- If the name is ambiguous and graphify returns exit code 3 with candidates, tell the targets apart by `source_file`, pick one candidate, and ask again.
- From the breadth-first traversal result, take each node's `source_file` and `source_location` (`L<line>`).
  **Open the relevant location in the original `.tf`, confirm the definition or reference, and quote it.** Never assert anything from the graph alone.

## Out of scope

If asked for any of the following, say this repository does not use it and stop.

- LLM extraction that requires an API key and sends data outside (semantic edges, community naming)
- install / uninstall, integration into agents or git hooks, watch
- Export to wikis, Obsidian, Neo4j and the like, the MCP server, cloning repositories, the global graph
