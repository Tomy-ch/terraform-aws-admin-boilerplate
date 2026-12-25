# terraform-aws-admin-boilerplate

**A reference implementation that encodes a limited set of AWS architectures and use cases into Terraform in a safe and
reproducible form.** It is not a general-purpose Terraform module collection; **it puts assurability ahead of freedom**
([ADR-0101](docs/adr/0101-architecture-principles.md)).

Having no opening that accepts anything is the nature of this repository. Configuration is typed and finite
([ADR-0203](docs/adr/0203-typed-configuration-policy.md)), there is no escape hatch that passes arbitrary values
([ADR-0204](docs/adr/0204-no-generic-escape-hatch.md)), and nothing depends on external Terraform modules
([ADR-0205](docs/adr/0205-module-dependency-policy.md)). Each of these is guarded by checks, and the conventions are
written down as ADRs instead of being left as tacit knowledge.

## Current state

**The Terraform implementation consists only of the bootstrap use cases `state-backend` and `deployment-identity`, the use cases `finops` and `network-foundation`, `private-aws-access` for VPC Endpoints, `dns-zone` for the public Hosted Zone, `audit-evidence` that stores the organization trail, `ops-notification` for notifications, the resident-layer use case `image-registry`, `account-baseline` for the safe-side settings of accounts and Regions, and the general modules `modules/s3/`, `modules/kms/`, `modules/log-group/`, `modules/vended-log-group/`, `modules/sns/`, `modules/vpc/`, `modules/default-regions/`, and `modules/project-token/`.** `state-backend` and `deployment-identity` each hold only the part for bootstrap stages 1-4. `state-backend` calls `modules/s3/` and `modules/kms/`; `network-foundation` calls `modules/kms/`, `modules/log-group/`, and `modules/vpc/`; `audit-evidence` calls `modules/kms/` and `modules/vended-log-group/`; `ops-notification` calls `modules/kms/` and `modules/sns/`; and `image-registry` calls `modules/kms/`. `account-baseline` and `deployment-identity` call `modules/default-regions/`. Every use case root that has `variable "project"` (13) calls `modules/project-token/`. The log-archive workload root calls `audit-evidence`; the management, security, log-archive, dev, stg, and prd workload roots call `finops` and `account-baseline`; the dev, stg, and prd workload roots call `image-registry`; and no env calls `network-foundation`, `private-aws-access`, or `dns-zone`. Everything else that exists is the decisions (`docs/adr/`) and the mechanisms that guard them.

| Area | State |
| --- | --- |
| `docs/adr/` | Repository-wide Accepted ADRs. `docs/adr/README.md` owns the list, and `make adr-lint` checks structure and cross-references |
| `.github/workflows/` | CI definitions. `.github/settings/rulesets/` and `.github/settings/checks.json` own the required checks |
| `.makefiles/` | Check definitions. `RUNNER_MODE` switches between host and container |
| `scripts/` | Repository operations tooling (Go). Tests pin the gates themselves |
| `docker/` | Images that provide the tools. The only source of versions is `mise.toml` |
| `conftest/` | Conftest Rego and declarations. `plan/` is the Policy Test ([`conftest/plan/README.md`](conftest/plan/README.md)) |
| `modules/` | Only the general modules `s3/`, `kms/`, `log-group/`, `vended-log-group/`, `sns/`, `vpc/`, `default-regions/`, and `project-token/` |
| `usecases/` | Only `state-backend/` and `deployment-identity/` (the part for bootstrap stages 1-4), `ops-notification/`, `finops/`, and `account-baseline/` called by each account's workload root (`admin/`, `security/`, `log-archive/`, `dev/`, `stg/`, `prd/`), `audit-evidence/` called by the log-archive workload root, `security-tooling/` called by the security workload root, `image-registry/` called by the dev, stg, and prd workload roots, and `network-foundation/`, `private-aws-access/`, and `dns-zone/` (called by no root) |
| `env/` | Only the identity roots (`<env>/identity/`) and workload roots (`<env>/`) of the management account and of the member accounts `security`, `log-archive`, `dev`, `stg`, and `prd` |
| `providers/` | The canonical provider versions (`providers.toml` and the `.terraform.lock.hcl` built from it). Each root's lock is a copy of it ([`providers/README.md`](providers/README.md)) |
| Terraform-side checks | fmt / validate / TFLint / `terraform test` / Policy Test (Conftest, input is the plan), and the Conftest checks for in-infrastructure code detection, resource creation order, layer rules, and root composition and backend configuration invariants (input is JSON built from the HCL source), are wired into `make`, pre-commit, and CI |

## Usage

[`mise.toml`](mise.toml) declares the tools in one place. All three execution paths read this file
([ADR-0503](docs/adr/0503-tool-execution-form.md) decision 1).

```sh
mise install                 # ホストへ道具を導入する（mise.toml の全エントリ。npm: の道具は除く。エージェント向けの rtk も入る）
make setup-host-tools-install      # うち、手元での実行がホストのものだけ（terraform / AWS CLI / pnpm）。mise.lock の照合値で確かめて入れる
make help                    # 検査とターゲットの一覧
make md-lint                 # 既定は RUNNER_MODE=container（docker compose 経由）
make md-lint RUNNER_MODE=host  # ホストで実行する（npm の道具は起動のたびに lockfile から入れる）
```

`make setup-host-tools-install` verifies against checksums only the artifacts it newly installs. If a plain
`mise install` installed the same version first, a later successful `make setup-host-tools-install` does not mean the
checksum was verified. To install with verification, use `make setup-host-tools-install` from a state where that version
is not installed. On a platform that has no entry in `mise.lock` (Intel Macs and others), `make setup-host-tools-install`
installs no tools.

Do not create a per-environment definition for the same check. `.makefiles/` holds the definition in one place, and
differences between execution environments are expressed only by the launch prefix (decision 8 of the same).

## Reading order

1. [`docs/adr/README.md`](docs/adr/README.md) —— **the only place where the list of repository-wide accepted decisions exists.**
   The first two digits of a number are the concern group, and the last two digits are the slot within the group.
2. [`AGENTS.md`](AGENTS.md) —— how to work in this repository. It is written for AI coding agents, but it also holds
   as conventions when a human reads it.
3. [`scripts/README.md`](scripts/README.md) —— what the operations tooling checks.
4. [`.github/workflows/README.md`](.github/workflows/README.md) —— CI trigger conditions and constraints specific to
   GitHub Actions.

## Deriving from this repository

```sh
make setup-repo    # タグ・ブランチ・ラベル・ルールセット・environment・Private Vulnerability Reporting を初期化する
```

**It includes irreversible operations** (bulk tag deletion, moving the default branch). Before running it, read what
[`scripts/repo/repo-setup/`](scripts/repo/repo-setup/) does.

<!-- remover:begin -->
What is removed from this repository falls into two categories, and a derived repository decides per category whether to remove it.

- Samples: what a derived repository replaces with its own configuration. Every derived repository removes them
- Paid tools: tools that are free to use in a public repository but need a fee or an external contract in a private repository. A derived repository used as private removes them

```sh
make setup-remove-samples DRY_RUN=1    # 取り除くものを表示するだけ（setup-remove-licensed も同じ）
make setup-remove-samples              # サンプルを取り除く。commit はしない
make setup-remove-licensed             # 費用の掛かる道具を取り除く。ONLY= で下の domain に絞れる
make setup-remove-all                  # 残っている区分をすべて取り除く
```

A tree with only one category removed keeps the tooling to remove the other one later. Removing both also removes the tooling itself.
The `sample-remove/` row of [`scripts/README.md`](scripts/README.md) owns what belongs to which category and how markers are placed.

| domain | What is removed | What a private repository needs |
| --- | --- | --- |
| `github-code-security` | CodeQL (`codeql.yaml`), Dependency Review (`dependency-review.yaml`), and the upload of each scan's SARIF to code scanning. Scorecard and Image Scan remain, and their results remain in artifacts and job summaries | GitHub Code Security. It is purchasable on the Team or Enterprise plan, at $30 per active committer per month. Unless under paid GitHub Advanced Security, the CodeQL CLI license does not permit analyzing non-OSS code or generating databases in CI |
| `sonarcloud` | The SonarCloud scan (`sonarcloud.yaml`, `sonar-project.properties`, `scripts/repo/sonar-findings`) | A SonarCloud organization and project, and `SONAR_TOKEN`. Private projects are free up to 50k lines; beyond that a paid plan is required (from $34 per month) |

The prices were confirmed on 2026-12-24 on GitHub's Security plans page, the GitHub Docs pages "About code scanning" and
"About dependency review", `LICENSE.md` of `github/codeql-cli-binaries`, and SonarQube Cloud's pricing page. Prices and
terms can change. The figures were read as summaries of the pages and were not checked character by character against the page text.

The `SONAR_TOKEN` secret and the project on the SonarCloud side remain after removal. A human deletes them.
<!-- remover:end -->

<!-- sonarcloud:begin -->
To keep SonarCloud, create a project on SonarCloud and register `SONAR_TOKEN` as an Actions secret. Until it is
registered, the scan only writes "NOT RUN" on the Pull Request and does not fail. If findings newly reported by the
Pull Request analysis include a BLOCKER or HIGH impact severity, the findings job in `sonarcloud.yaml` fails.
Suppressions are placed in `sonar-project.properties` with a reason. Marking a finding Accept or False positive in the
SonarCloud UI is not a suppression; it is still counted.
<!-- sonarcloud:end -->

### Prerequisites for use in a private repository

Even with the tools removed, the following three fall under GitHub plan conditions in a private repository.

- **Actions run time.** In a public repository, runs on standard runners are free. In a private repository, usage beyond the plan's
  free quota is billed (the GitHub Docs page "GitHub Actions billing"). This repository runs many checks on every Pull Request and
  every push to a line, so it easily exceeds the quota. The free quota is expressed differently depending on the page. GitHub's pricing page
  says 2,000 minutes per month on Free and 3,000 minutes per month on Team, and GitHub Docs says the equivalent of $12 per month on Free and $18 per month on Team.
- **Environment approvers and wait timers.** On the GitHub Free, Pro, and Team plans, approvers (required reviewers) and wait timers are
  available only in public repositories. On GitHub Free, a private repository cannot have environments at all (the GitHub Docs pages
  "Deployments and environments" and "Managing environments for deployment"). This repository places approvers on environments through
  `reviewers` in `.github/settings/environments.json`, so a private repository needs
  GitHub Enterprise. Without it, the approval stage has no effect.
- **Rulesets and protected branches.** In a GitHub Free organization they are available only in public repositories; a private repository needs GitHub Team or
  higher (GitHub's pricing page, the GitHub Docs page "About protected branches"). This repository's protection settings (`.github/settings/`) are
  placed as rulesets.

The conditions above were confirmed on each page on 2026-12-24 and can change. They were read as summaries of the pages and were not checked character by character against the page text.

## License

[MIT](LICENSE)
