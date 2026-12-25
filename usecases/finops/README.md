# finops

A use case that gives one account a monthly budget (AWS Budgets) and cost anomaly detection (AWS Cost Anomaly Detection), and sends both notifications to the `ops-notification` Topic in the same account. It belongs to the layer placed in an account regardless of whether applications exist, and is called from the workload root of each of the six accounts.

## Problem solved

It lets people notice cost increases caused by leftover resources or unexpected usage. The budget reports overruns and forecast overruns. Anomaly detection reports costs that deviate from the expected value. Neither is a mechanism that stops anything. Budgets reflects billing data with a delay of several hours to one day ([finops/ADR-0101](docs/adr/0101-notify-through-ops-notification.md)). Cost Anomaly Detection takes up to 24 hours to detect.

## Execution form and network boundary

- No processing runs on AWS. Budgets and Cost Anomaly Detection evaluate costs on the AWS side and send to the Topic
- It has no VPC and creates no outbound path. apply calls the Budgets and Cost Explorer APIs (class `aws-cost` in `.github/egress.toml` allows the outbound traffic of the CI job)

## Public contract

| Input | Type | Meaning |
| --- | --- | --- |
| `project` | `string` (lowercase letters and digits, at most 75 characters) | The project token placed at the start of names. It keeps the longest budget name (`<project>-log-archive-monthly-cost`) within the Budgets limit of 100 characters. It does not contain a cloud-kind word (`cloud_words` of `modules/project-token`), not even as a part ([ADR-0210](../../docs/adr/0210-project-token-names-role-not-cloud.md)) |
| `env` | `admin` / `security` / `log-archive` / `dev` / `stg` / `prd` | The env token of the account it is placed in. The `admin` monitor splits costs by member account; the others split costs by AWS service ([finops/ADR-0001](docs/adr/0001-monitor-dimension-by-account.md)) |
| `notification_topic_arn` | `string` (ARN of an SNS Topic. A FIFO Topic is not accepted) | The `topic_arn` of `ops-notification` in the same account. If the partition or account differs from the provider's, plan fails. Budgets cannot notify a Topic in another account |
| `monthly_budget_usd` | `number` (greater than 0, at most 2 decimal places) | The monthly budget amount (USD) of this account. In the management account it is a budget for the cost of the whole organization |
| `anomaly_threshold_usd` | `number` (greater than 0, at most 10000000000) | The lower bound (USD) of the impact of an anomaly to notify. Anomalies whose impact is at least this amount and at least 40% of the expected value are notified |

There are no outputs.

Names are determined by the inputs. The budget is `<project>-<env>-monthly-cost`. The monitor is `<project>-admin-linked-accounts` in the management account and `<project>-<env>-services` elsewhere. The subscription is `<project>-<env>-immediate`.

- Log location: none. CloudTrail holds the record of changes to budgets and monitors, and `security-tooling` and `audit-evidence` own its placement
- Notification Topic ARN for infrastructure alarms: received in `notification_topic_arn`. It has no metric alarm

## What it owns

- One budget: cost, monthly, USD. It covers all costs of the account and has no filter. It notifies the Topic when actual spend exceeds 85% and 100%, and when the forecast exceeds 100% ([finops/ADR-0101](docs/adr/0101-notify-through-ops-notification.md))
- One AWS managed monitor and one subscription pointing at it. The subscription notifies the Topic immediately (`IMMEDIATE`)

## supported / unsupported

supported:

- A configuration that places one in each of the six accounts and notifies that account's Topic
- A configuration that holds, in the management account, a budget for the whole organization and anomaly detection per member account

unsupported:

- Stopping with a budget (budget actions). The budget is used to detect leftovers ([finops/ADR-0101](docs/adr/0101-notify-through-ops-notification.md) decision 3)
- Email recipients, and daily or weekly anomaly summaries
- Narrowing the budget with a filter (service, tag, account, etc.), and budgets per workload cut by tags
- Tag, cost category, and customer managed monitors
- Choosing the set of budget and threshold notifications. The threshold percentages (85%, 100%, forecast 100%, and 40% for anomalies) are fixed
- Notifying a Topic in another account
- Immediate detection of abuse. The delay is large, so it is not a substitute for compromise detection (GuardDuty is the responsibility of `security-tooling`)
- Holding in Terraform the AWS services monitor that exists in the management account as a bootstrap precondition, and its email subscription ([finops/ADR-0001](docs/adr/0001-monitor-dimension-by-account.md)). A person attaches the tag `<project>:bootstrap` to them (`make setup-bootstrap-check-account` checks this), and the CI apply role carries a Deny that refuses changing or deleting them. Evaluation against actual requests has not been checked (the guarantee scope of [deployment-identity/ADR-0201](../deployment-identity/docs/adr/0201-enumerated-permissions.md))
- A configuration that places multiple envs in one account ([ADR-0604](../../docs/adr/0604-state-split-by-apply-role.md) decision 1)

## Owners

- This use case owns the budget, the monitor, and the subscription
- `ops-notification` owns the notification Topic, its Topic Policy, and its key. This use case only sends to the Topic and has no Topic Policy

## Dependent use cases and decision Issues

- Use case: receives `topic_arn` of `ops-notification` in `notification_topic_arn`. The Topic Policy and the Key Policy of the key must allow sending from `budgets.amazonaws.com` and `costalerts.amazonaws.com` with `aws:SourceAccount` of the same account (a declaration on the `ops-notification` side). The Topic Policy refuses notifications from budgets whose names do not start with `<project>-`, so the budget name (`<project>-<env>-monthly-cost`) starts with that prefix (`PLAN-SNSNAME-01` of `conftest/plan` checks it on the same plan)
- The CI apply role must receive Budgets and Cost Explorer permissions from `deployment-identity`
- Decision Issues: #97 (account placement of the notification Topic), #98 (completion criteria of the resident layer), #109 (where alarms live). All are closed
- Cost Explorer is enabled in the management account (`docs/setup/bootstrap.md` 2-2). Member accounts can see their own costs by default

## Verification

- Unit Test (mock): `internal/budget/tests/` checks by exact match the budget type, period, unit, amount string, the three notification thresholds, and the derivation of recipients, plus the preconditions on the Topic partition and account. `internal/cost-anomaly/tests/` checks the monitor type and dimension, and the subscription's recipient, threshold, wiring to the monitor, and preconditions. `tests/validation.tftest.hcl` checks the validation of public variables
- Contract Test: it has no public output, so `tests/contract.tftest.hcl` pins where each public input arrives (the Topic as the recipient of budget and anomaly notifications, the amount in the budget, the threshold as the anomaly threshold, `env` as the monitor dimension)
- Policy Test (`make tf-policy`): against the plan of `reference/tests/policy-input.tftest.hcl`, it checks that no budget action is created or updated, that the budget has notifications, that the recipients of budget notifications and of the anomaly subscription are the same single Topic with no email, that the frequency is `IMMEDIATE`, that the budget does not narrow costs with a filter, and that there is exactly one budget and one subscription per usecase instance. Values not determined at plan time fail at 02-04 (`PLAN-FINOPS-*`. The list is in [`conftest/plan/README.md`](../../conftest/plan/README.md))
- Static Analysis (`make layer-check`, `make infra-code-gate`): checks the layer rules and the classification of resource types on the HCL source. `RT106` of `make root-check` checks that every workload root not in the declaration `required_callers.finops.except` calls finops exactly once, without `count` or `for_each`
- Real-environment tests (Integration / E2E): none ([ADR-0401](../../docs/adr/0401-testing-policy.md)).

The workload roots of the six accounts (`env/admin`, `env/security`, `env/log-archive`, `env/dev`, `env/stg`, `env/prd`) call it. The following have no test that checks them on real AWS. Of these, the ones that take the form of a failing apply, such as an API refusal, surface in the CI apply of the roots that call finops:

- That notifications reach the Topic. AWS shows no example key policy for Budgets to send to an encrypted Topic. Budgets waits for billing data to be reflected; Cost Anomaly Detection waits up to 24 hours for detection and for 10 days of history
- That the API refuses on name, Topic region, or the AWS managed monitor quota. If a manually created AWS services monitor exists in a member account, apply fails on the quota. For the quota and names, the human check before wiring (`make setup-finops-preflight-check`. 3.1 of [`docs/setup/finops.md`](../../docs/setup/finops.md)) looks for the absence of an anomaly monitor, subscription, and budget in that account
- That plan shows a diff every time due to reading back `limit_amount` and reading back a budget that does not specify a period
- That the management account's budget and the `LINKED_ACCOUNT` monitor include the management account's own costs
- That member account budgets and monitors can see costs when "linked account access" of Cost Explorer is removed in the management account
- That the CI role's permissions cover the Provider's actual calls

## Official implementation reference ([ADR-0206](../../docs/adr/0206-official-implementations-as-reference.md) decisions 7 and 8)

Reference date: 2026-11-19

- No Registry module for Budgets or Cost Anomaly Detection published by AWS or HashiCorp was found (the results of querying `https://registry.terraform.io/v1/modules/search` with `q` = `budgets` / `cost anomaly` and `provider=aws` contain no namespace `aws`, `aws-ia`, or `hashicorp`)
- Primary sources consulted: AWS Well-Architected COST02-BP05 and COST01-BP05 (the Cost Optimization Pillar edition. The same BPs in the Framework body could not be opened by URL, and their wording has not been checked), the Cost Anomaly Detection User Guide's "Getting started", "Quotas and restrictions", "Creating an Amazon SNS topic for anomaly notifications", and "Using EventBridge with Cost Anomaly Detection", the AWS Budgets User Guide's "Creating an Amazon SNS topic for budget notifications" and "Using budget templates", the Budgets and Cost Explorer API References, Cost Management's "Controlling access to Cost Explorer", AWS Organizations' "Best practices for the management account", the management account section of AWS SRA, the control lists of Security Hub FSBP and CIS AWS Foundations Benchmark, and the AWS Provider 6.70.0 documentation for `aws_budgets_budget`, `aws_ce_anomaly_monitor`, and `aws_ce_anomaly_subscription`

Adopted findings:

- Place a budget per account that covers all costs of the account (COST02-BP05, COST01-BP05)
- Hold an AWS managed monitor on the organization's primary dimension alongside an AWS services monitor. Monitors per member account can only be placed in the management account (Getting started, Quotas)
- The Budgets notification Topic is placed in the same account (the Budgets SNS documentation)
- Only immediate notifications of Cost Anomaly Detection are received through SNS, and a subscription can hold one Topic
- Place in the management account only what can be done only in the management account (the organization-wide budget, monitors per member account)

Findings not adopted and reasons:

- Budget actions (COST02-BP05): [finops/ADR-0101](docs/adr/0101-notify-through-ops-notification.md) decision 3 does not make the budget a stopping mechanism
- Budgets per workload cut by tags (COST01-BP05): it would mean receiving the budget filter in the Provider and API representation as is ([ADR-0204](../../docs/adr/0204-no-generic-escape-hatch.md))
- Receiving anomalies through EventBridge: a subscription is required either way, and events are emitted in the home region of Cost Anomaly Detection, so delivering them to the Topic requires a cross-region rule and role. The documentation does not say whether events are emitted without a subscription
- The statement in the Provider's SNS example that opens Topic operations to all principals in the same account: `ops-notification` holds the Topic Policy, and this use case does not copy it

Security Hub FSBP and CIS AWS Foundations Benchmark have no control targeting Budgets, Cost Explorer, or Cost Anomaly Detection. `make trivy-config`, `checkov`, `kics`, and `semgrep` report no findings for these three resource types. KICS e592a0c5 (IAM Access Analyzer) is a finding raised regardless of type, and it is suppressed in the two files under `internal/` for the same reason as in other modules.

## Deviations from official recommendations ([ADR-0207](../../docs/adr/0207-default-value-policy.md) decision 11)

- Budgets are not held per workload cut by tags (the latter half of AWS Well-Architected COST01-BP05): [finops/ADR-0001](docs/adr/0001-monitor-dimension-by-account.md)

The budget notification thresholds (85%, 100%, forecast 100%) and the anomaly notification percentage (40%) are an independent judgment because there is no clear official recommendation ([finops/ADR-0101](docs/adr/0101-notify-through-ops-notification.md) decision 6).

## Versions

- Terraform is `>= 1.11.0, < 2.0.0`. The lower bound is the declaration of the called `internal/cost-anomaly` (required by `override_during` in tests, available from 1.11.0). Terraform requires that the `required_version` of called modules is also satisfied. The reference declaration is also `>= 1.11.0` because of the `override_during` requirement in tests
- For the AWS Provider lower bound, each `versions.tf` declares the version derived from the arguments and behavior used by the main module, internal, and reference respectively (ADR-0205 decision 7). The canonical source under `providers/` holds the version used in tests and the reference lock
