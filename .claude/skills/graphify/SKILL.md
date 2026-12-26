---
name: graphify
description: >-
  Build a knowledge graph of this repository's Terraform (resources, data sources, variables, locals, outputs, module calls and the references between them) with `make graphify-update`, or fetch the graph CI published for the work's base branch with `make graphify-fetch`, then answer structural questions from it with `make graphify-query` — which resource reads which variable, what a module call wires in, what depends on what, where a symbol is defined. The extraction is AST-only and calls no LLM, and the output lives under `tmp/graphify/`. Use it when someone asks to map or explore the Terraform structure, trace how a value flows between blocks or modules, or wants a dependency overview before a refactor — 「構成をグラフにして」「この resource はどこから参照されている？」「module の依存を見たい」「graphify」. It assumes the tool is already set up (uv, Python and the lockfile's venv on the host, or the tools container) and reports and stops if it is not; it never installs anything. Do NOT use it as evidence that something is safe or unused — it is a reading aid, not a gate (deterministic checks are `terraform validate` / TFLint / the policy tests) — and do NOT use it to establish what the repository currently does in general (`/repo-truth`).
---

# Graphify

A skill for reading the Terraform configuration as a knowledge graph built from the AST alone. The tool is `graphifyy` (PyPI). Its
version is declared canonically in `mise.toml`, and `python/pylock.graphify.toml` pins its dependencies.

**This graph is a reading aid, not a check.** It is not on the path of the required checks (constraint 3 of `AGENTS.md`).
Never treat a missing edge as grounds for "no dependency" or "unused" — forms the extractor cannot read
(dynamic expressions, `for_each` expansion, values passed in from outside) do not become edges. State safety and non-use claims from the output of the deterministic checks
(`terraform validate`, TFLint, Policy Test).

Write every report to the user in Japanese.

## Steps

### 1. Fetch the shared graph or build one locally

To ask about the structure of the work's base (the Pull Request's base), fetch the shared graph that CI built for each published branch.

```sh
make graphify-fetch                                  # 作業ブランチ → open な PR の base の連鎖 → origin の追跡先 の順に公開ブランチを探す
make graphify-fetch GRAPHIFY_BRANCH=release/v1.0.0   # 取得元を明示する（作業のベースと違う線を読むとき、判定が止まったとき）
make graphify-source-branch                          # 取得せずに、取得元になる公開ブランチの名前だけを出す
```

- Confirm that the source branch in the output (`取得元`) matches the work's base. If it differs, specify it again with `GRAPHIFY_BRANCH`.
- The shared graph is the structure of the tree at the generating commit in the output (`生成元の commit`). Read how that commit relates to your `HEAD` from the
  freshness line (`鮮度`), and act on it before you answer. When you answer, state which commit's graph you used and its freshness.

  | `鮮度` | Relation to `HEAD` | What to do |
  | --- | --- | --- |
  | `一致` | The same commit | Use it as is |
  | `古い` | The graph is behind `HEAD` | Read the code for whatever the difference touches |
  | `先行` | The graph holds changes `HEAD` does not have | Take the base in, or build the graph locally |
  | `分岐` | Each side has changes the other does not | Build the graph locally |
  | `不明` | It cannot be compared: the commit is not in the local history, or a shallow history hides the relation | Run `git fetch` (`git fetch --unshallow` in a shallow clone) and fetch the graph again. If it stays `不明`, say so in the answer |

  Uncommitted changes are never in the shared graph, and the freshness does not count them.
- The newest runs may hold no artifact, or an expired one. The fetch then goes back to an older run and prints a line for each run it skipped (`飛ばした実行`). When there
  is such a line, the graph is not the newest publication: say so in the answer.
- When the fetch stops, relay the output as is and stop. Do not guess and pick another branch, and do not work around the check. The main cases are when the source
  cannot be resolved (detached HEAD, two or more PRs, a cycle, no published branch reached), when no shared graph is left, when 100 runs of one trigger were read without
  finding one (`読み切れず`), when the provenance does not match the chosen run or the graph (`食い違います`, or `形ではありません`), and when `gh` has no authentication.
- The fetch destination is `tmp/graphify/shared/<artifact-id>/`. Ask with the `GRAPH=` the output shows (step 2).

To ask with your local changes included, build the graph locally.

```sh
make ai-graphify-update                      # RUNNER_MODE=container（既定）—— python_tools のコンテナで実行
make ai-graphify-update RUNNER_MODE=host     # ホストの uv と Python で、lockfile から tmp/python-tools/venv へ同期して実行
```

- The input is the whole repository. What `.gitignore` excludes (`tmp/` and others) is not read.
- The output goes under `tmp/graphify/graphify-out/` (`graph.json`, analysis helper files, the AST cache).
  Do not commit it.
- It calls no LLM (`--code-only`). It asks for no API key.
- If `graph.json` already exists and nothing changed, it finishes quickly from the cache.

**If it fails, stop there and report.** Do not fix it, and do not try another way of installing.

| Output | Meaning | What to tell the user |
| --- | --- | --- |
| uv or Python is not on PATH, or the Python version differs from the declaration (host) | The host tools are not installed | That these are tools `make setup-host-tools-install` installs |
| The lockfile sync failed (host), or the image cannot be built (container) | Drift between the lockfile and the declaration, a hash mismatch, a fetch failure | The relevant output lines as is. That `make py-lock-check` checks the lockfile |
| Cannot connect to Docker (container) | The container path is unavailable | That the `RUNNER_MODE=host` path exists |

**Do not install anything yourself.** Never use `pip install`, `uv tool install`, `pipx`, or a tool's `install` subcommand
(*Introducing tools* in `AGENTS.md`).

### 2. Ask

```sh
make graphify-query Q='aws_s3_bucket.this を参照しているもの'
make graphify-query GRAPH=tmp/graphify/shared/<ID>/graph.json Q='...'   # 取得した共有グラフへ問う
```

- `Q` may be natural language or a node name (see the vocabulary below). It returns the result of a breadth-first traversal of the graph.
- When a name is ambiguous, it returns candidates with exit code 3. Pick one candidate and ask again.
- If no graph exists, it fails and asks you to run `make graphify-update` or `make graphify-fetch` first.

When you answer, **confirm the graph's answer in the original `.tf` first**, then state it. Each node has `source_file` and
`source_location` (`L<line>`), so open that location and quote it. Never assert anything on the graph alone.

### 3. Read the vocabulary

[`references/terraform-vocabulary.md`](references/terraform-vocabulary.md) owns what node names and edge kinds mean.
Read it before composing a question and before interpreting an answer.

## What this skill does not cover

The tool has other features, but this repository does not use them. If asked for them, say they are not used and stop.

- LLM-based extraction (semantic edges, community naming) — it requires an API key and sends data outside
- Installing or uninstalling the tool, integrating it into agents or git hooks, watch
- Export to wikis, Obsidian, Neo4j and the like, the MCP server, cloning repositories, the global graph

## Cautions

- Never state that the absence of edges to external Terraform modules is grounds for not depending on external modules.
  ADR-0205 forbids depending on external modules, and the graph is not a means of confirming that.
- `tmp/graphify/` is a working area and may be deleted. Once deleted, the next `make graphify-update` rebuilds it.
