# finops runbook

## 1. Overview

Each account keeps a resident monthly budget and cost anomaly detection ([`usecases/finops/README.md`](../../usecases/finops/README.md)). The configuration is created when the account's workload root calls finops and CI applies it. The one thing a person does is a single check, before applying the change that makes a member account's root call finops.

| Performed by | Responsibility |
| --- | --- |
| A person who holds the account's read-only profile | The check before wiring |
| The repository administrator | The Pull Request that makes the root call finops |

Perform it in each member account that wires finops (security, log-archive, dev, stg, prd), with that account's read-only profile. The management account is out of scope. It is correct for the management account to hold the AWS services monitor and subscription as bootstrap artifacts ([`bootstrap.md`](bootstrap.md) 2-4, finops/ADR-0001 decision 4).

The account's workload root must already call ops-notification and be applied. finops notifies the ops-notification Topic in the same account, and the entry point of this runbook also uses that Topic to confirm which account it is looking at. The entry point reads the region from the provider region of the `ENV` workload root (`env/<ENV>`). It does not work for an env that has no such root.

## 2. State after setup

- At the point before wiring, a member account that wires finops has no anomaly monitor, no anomaly subscription, and no budget. The later finops apply creates all of them

## 3. Procedure

### 3.1 Before wiring, confirm there is no anomaly monitor, subscription, or budget

In a member account, do this before the merge into its deploy branch.

1. Run the entry point below. It prints every item as `✅` or `❌`. If any item is NG, it ends NG

   ```sh
   make setup-finops-preflight-check PROFILE=<そのアカウントの読み取りの profile> ENV=<env>
   ```

   - The env's ops-notification Topic exists in the credentials' account. An empty list comes back from any account, so a Topic that carries the env name confirms which account is being looked at. If it is absent, the entry point ends NG without reading the anomaly and budget lists
   - No anomaly monitor exists. A member account can have at most one AWS managed monitor, and if one exists, creating the finops monitor fails. A custom monitor created by hand also counts as a leftover you must know about before wiring
   - No anomaly subscription exists
   - No budget exists. If a budget with the same name exists, creating the finops budget fails. A budget created by hand under a different name also counts as a leftover you must know about before wiring

   The account confirmation goes only as far as the Topic with the env's name existing in the credentials' account. The entry point cannot detect a mix-up where you pass the profile of another account that holds a Topic with the same project and env name (such as an old account before it was recreated).

   The entry point only reads. It reads the Topic name from the `usecases/ops-notification` Terraform on every run. The output is only counts and monitor types; it does not print account IDs, ARNs, or names. In an account with no budget, the aws CLI prints nothing for the budget list and exits with code 0. The entry point uses `--query` to extract two values, the list and the continuation token, and reads a list the aws CLI prints as `null` (a field absent from the response) as zero items. When nothing is printed at all, it fails instead of reading zero items. The aws CLI also prints the same `null` for a response that has only unknown fields and for a body that cannot be parsed as JSON, so the entry point cannot tell those apart from a response with no budget.

2. If the heading line (`# env <env> のアカウントの…`) and the item lines are not printed, and the entry point ends after printing only a single diagnostic line starting with `❌`, nothing has been confirmed. When you pass the management account (`admin`) as `ENV`, the diagnostic says it is out of scope. When you pass a name that has no workload root (`env/<ENV>`), the entry point cannot read the region and stops with a diagnostic that the root's `backend.tf` is missing. When a list cannot be read or interpreted, check the credentials' expiry, the read permissions (`sns:GetTopicAttributes`, `ce:GetAnomalyMonitors`, `ce:GetAnomalySubscriptions`, `budgets:ViewBudget`), and that Cost Explorer is available in the account, then redo 1

3. If NG, do not wire. If the Topic line is NG, either the profile belongs to another account or ops-notification has not been applied yet. If the monitor, subscription, or budget line is NG, confirm what created it, decide whether to delete or keep it, then redo 1. finops does not import existing monitors, subscriptions, or budgets
