# Security policy

## Reporting a vulnerability

**Do not report through a public issue.** Anyone can read an issue, so the report itself
discloses an unfixed vulnerability.

Report through GitHub **Private Vulnerability Reporting**. From the repository's
**Security** tab → **Report a vulnerability**, you can send a report only maintainers can read.

If this feature is disabled in a repository created from the template, contact the repository owner directly.
<!-- = Contact: <security@example.com> (replace it in the repository you created) -->

Include in the report:

- The affected version or commit
- Steps to reproduce (attach minimal reproduction code if you have it)
- The expected impact (what can be read / what can be written / what stops)

## Response process

| Stage | Target |
| --- | --- |
| Acknowledgement | Within 3 business days |
| Initial assessment (impact and severity) | Within 7 business days |
| Release of a fixed version | Adjusted to the assessment; the reporter is kept informed |

Work on `high` and above starts within 48 hours.

## Supported versions

| Version | Supported |
| --- | --- |
| The latest release | ✅ |
| Earlier | ❌ |

This is a **template repository** and ships no distributed artifacts. The repository you create
rewrites the table above to fit its own operation.

## Checks this repository applies to itself

[ADR-0501](docs/adr/0501-development-tooling-composition.md) decision 4 owns the assignment of detection means, and [ADR-0302](docs/adr/0302-secret-leak-detection.md) decision 2 owns the decision to treat secret leakage as an independent layer and the assignment of its detection means.

| Layer | Means | Where it runs |
| --- | --- | --- |
| Secret leakage | gitleaks / trufflehog / Trivy secret (a detection by any one fails) | pre-push hook and CI (gitleaks and trufflehog: the commit range a Pull Request adds and the whole history weekly; Trivy: the working tree) |
| Dependency vulnerabilities | Trivy fs | CI. Report only on a Pull Request; blocking is decided at promotion |
| Tool runner image vulnerabilities | Trivy image (report only) | Weekly and manual |
| **Dependencies this Pull Request adds** | Dependency Review | CI (looks only at the Pull Request's diff) <!-- github-code-security:line --> |
| Configuration misconfigurations | Trivy config / Checkov / KICS / Semgrep CE (four tools with different rule sources; ADR-0501 decision 6) | Blocks in CI. Thresholds are owned by each definition under `.makefiles/security/` |
| Workflow definitions | zizmor (blocks at high) / actionlint / shellcheck | pre-commit hook and CI |
| Runner egress | bullfrog (`egress-policy: block`, `enable-sudo: false`) | Every job. The allowlist's single source of truth is `.github/egress.toml` |
| Versions too new in the supply chain | go-cooldown / tool-cooldown | Pull Requests and weekly |
| Reference pinning | pin-actions / pin-images | CI (actions pinned to commits, images to digests) |
| Spelling and `.editorconfig` | typos / editorconfig-checker | pre-commit hook and CI |
| Supply chain hygiene | OpenSSF Scorecard (report only) | Weekly and on push to the default branch |
| Data flow of the operations tooling and workflows | CodeQL (go and actions; report only; to code scanning) | Weekly and manual <!-- github-code-security:line --> |
| Agent configuration | Trustabl (report only; to the job summary and an artifact) | Weekly and manual |
| Dependency updates | Dependabot + cooldown | Weekly |

Everything else only shows its findings. When red becomes the normal state, the habit of stopping at red breaks first.

**To tolerate a detection, write the reason and the withdrawal condition in the suppression file.** Do not disable in bulk
([ADR-0501](docs/adr/0501-development-tooling-composition.md) decision 13).
