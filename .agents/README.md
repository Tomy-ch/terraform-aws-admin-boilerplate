# `.agents/`

Holds agent-independent declarations that agent tools read. They are not placed in either tool's directory (`.claude/`, `.codex/`), so that the content is the same whether Claude Code or Codex reads it. The repository's conventions are owned by [AGENTS.md](../AGENTS.md).

## Layout

| Path | Contents |
| --- | --- |
| `cluster/core.toml` | Declaration of the SHA-256 of each common body of the cluster skills, which several repositories hold verbatim (checked by `make skill-lint`) |
| `doc-pair/doc-pair.toml` | Declaration of exemptions and grace periods for untranslated documents for the canonical / translation pairs of Markdown (read by `make doc-pair-lint`) |
| `doc-router/routes.conf` | Table that maps an edited path to the documents that govern that change |

## doc-router

A table that maps an edited path to the documents that govern that file. What it looks up is the nearest README (derived by walking upward) and the documents of the rows this table matches. The canonical source for the format and the matching is the package doc of `scripts/lib/docrouter`.

Right before a file is written, the PreToolUse hook (`agent-hook doc-router`) on Claude Code's Edit and Write and on Codex's apply_patch passes the documents looked up for each edited path into the agent's context. It does not block the edit.

- **Do not write the nearest README.** Putting into the table what walking upward already finds leaves only the table stale on the day the README moves
- **The table may be incomplete.** A path not listed reports only its README. Add only rows for documents not reachable from the nearest README, and only rows whose basis (an ADR decision, etc.) has been confirmed. A wrong row is the only defect
- **What `make doc-router-lint` checks** is that each row's glob matches a tracked file and that the document exists as a tracked regular file. It does not check whether the document really governs that path —— that is left to review
