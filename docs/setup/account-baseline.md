# account-baseline runbook

## 1. Overview

For each account, keep resident the safe-side settings of which only one can exist per account and Region ([`usecases/account-baseline/README.md`](../../usecases/account-baseline/README.md)). The settings are created when that account's workload root calls account-baseline and CI applies it. What a human does is the following two things, before merging the change that makes that root call account-baseline.

1. In the account that hosts AWS Config, confirm that nothing blocks the apply from creating resources
2. Place the alternate security contact in a parameter outside Terraform. The contact is personal information, so it is not placed in the repository

| Performed by | Responsibility |
| --- | --- |
| A person who holds the account's profile | The pre-wiring confirmation and placing the parameter |
| The repository administrator | The Pull Request that makes the root call account-baseline, and checking the plan after the apply |

Perform this in each account (admin, security, log-archive, dev, stg, prd) with that account's profile. The assignment in member accounts has no write permission, so perform 3.2 in a member with the profile of that account's break-glass role, and record its use (3.5 of [`member-bootstrap.md`](member-bootstrap.md)). The make entry points of this runbook read the region from the provider region of the `ENV` workload root (`env/<ENV>`), and do not work in an env that lacks that root. Only the two default VPC entry points of 3.6 read it from the identity root (`env/<ENV>/identity`).

That account's identity root must be applied before the workload root. The permission for the CI plan and apply roles to read the parameter is held by `deployment-identity` in the identity root ("Dependent use cases and decision Issues" of `usecases/account-baseline/README.md`).

## 2. State after setup

- In the account that hosts Config, the Config service-linked role (`AWSServiceRoleForConfig`) does not exist, and no configuration recorder or delivery channel exists in each of the Regions in use (the provider Region and us-east-1). The account-baseline apply creates all of them
- The parameter `/<project>/account-baseline/security-contact` exists with type String in the provider region of that account's workload root. Its value is a JSON object holding only the keys `name`, `title`, `email_address`, and `phone_number`, and each passes the validation of the account-baseline variable `security_contact`

## 3. Procedure

### 3.1 Before wiring, confirm that nothing blocks Config creation

1. The following entry point confirms two things in one run and prints every item as `✅` or `❌`. If even one is NG, it ends NG

   ```sh
   make setup-account-baseline-preflight-check PROFILE=<そのアカウントの profile> ENV=<env>
   ```

   - The Config service-linked role does not exist. account-baseline creates this role, so creation fails if it exists
   - In each Region that hosts Config (the Regions in use: the provider Region of the env's root and us-east-1), no configuration recorder or delivery channel exists. If Security Hub central configuration, Control Tower, or similar created them first, creation fails

   The entry point reads the Regions that host Config and the env every time from the Terraform of `usecases/account-baseline` (`used_by_partition` of `modules/default-regions` that the `regions` of module `config_recorder` draws on, and `count`) and from the provider Region of the env's root that make passes

2. If NG, do not wire. Find out what created it, decide how to handle it, and then redo 1. Only one recorder and one delivery channel can exist per Region, and account-baseline does not import existing ones (the failure mode table of [`usecases/account-baseline/README.md`](../../usecases/account-baseline/README.md))

### 3.2 Place the alternate contact parameter

1. Place the parameter `/<project>/account-baseline/security-contact` with the following entry point. Do this in every account

   ```sh
   make setup-account-baseline-security-contact PROFILE=<そのアカウントの profile> ENV=<env>
   ```

   - Enter the four values (name, title, email, phone number) twice each, without echo. If the two entries do not match, or a value does not pass the validation of the account-baseline variable `security_contact` (which the entry point reads every time from `usecases/account-baseline/variables.tf`), it ends without writing. The message then names only the key and does not print the value
   - Before writing, it shows whether it places or re-places the parameter and which keys change, and asks you to type the project name. It does not show values
   - After placing, it reads the parameter back and confirms that it matches the entered values
   - If the parameter already matches the entry, it does not write. If a parameter exists whose type is not String, it ends without writing. A human decides whether to re-place it

2. To change the contact, redo 1 as well. If the parameter exists, it shows the changing keys and re-places it. The next apply of the workload root re-places the account's alternate contact

Place the value only in the parameter. Do not write it in the repository, a Pull Request, an issue, or CI logs. The entry point puts the value in neither output nor errors, and passes it to aws not as an argument but through a temporary file only the owner can read.

The type is String. The CI plan and apply roles read this parameter with `ssm:GetParameter` (`deployment-identity`). The env root passes the value to account-baseline's `security_contact`; the variable is `sensitive`, so it does not appear in the plan display, but it remains in plaintext in the Terraform state. The state Bucket and key own the protection of the state ([`usecases/state-backend/README.md`](../../usecases/state-backend/README.md)).

### 3.3 Re-import the state when VPC Block Public Access creation is tainted

In an account and Region that configures VPC Block Public Access for the first time, the AWS-side setting can progress while the provider's wait fails the creation and taints it. The apply diagnostic line is `kind=bpa-default-state`, and the `回復:` line after it names the workflow of this section and the region. The failure mode table of [`usecases/account-baseline/README.md`](../../usecases/account-baseline/README.md) owns the cause and the judgment of whether recovery is needed.

The re-import is done with the apply role by that env's state re-import workflow (`terraform-reimport.yaml`, `terraform-reimport-<env>.yaml`) ([ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 13). The CI apply role is an exception to the denial of requests outside the Regions in use (`deny-enable-region`), so it can also re-import in Regions outside the Regions in use. The "State reimport job" section of [`.github/workflows/README.md`](../../.github/workflows/README.md#state-reimport-job) owns the shape of the job.

1. Do not rerun the CI apply. Replacing the tainted resource removes the provider's default Region setting on the delete side. `PLAN-STATE-*` stops the replace
2. Confirm that no CI apply run for that env is running or waiting, and dispatch the re-import workflow from that env's deploy branch. The target region is not taken as input; it is derived from the taint in the state

   ```sh
   gh workflow run terraform-reimport-<env>.yaml --ref <デプロイブランチ>   # admin は terraform-reimport.yaml --ref admin
   ```

   - In each tainted region, it confirms read-only that the AWS-side setting is `update-complete` in the declared mode (`block-bidirectional`). If even one differs, it fails without touching the state. Wait for the change to take effect, then dispatch again
   - In each region, it removes the resource from the state and imports it as `<region>@<region>`
   - It confirms that the imported state's id and region are that region, that the mode is as declared, and that the taint is gone
   - If there is no taint, it succeeds without changing anything
3. Before rerunning the CI apply, confirm in the workload root's plan that the replace of the re-imported resource is gone and that the remaining changes are only the creation of resources the stopped apply would have created. Look at the job summary of `drift-<env>-workload` in a drift run (`gh workflow run terraform-drift.yaml`). You may continue only when no VPC Block Public Access in any region that the logs of all runs of step 2 (including runs that failed midway) named as `<region>: taint されています` has a create (`create`) or replace line, and the other changes are only the creation of resources the stopped apply would have created. If a create or replace remains in a named region, stop without rerunning the apply ("If it fails midway" below)
   - In the drift run, read the contents of the job summary, not the job's success or failure. The list of changing resources puts the plan's change lines and the lines for differences between the state and the re-read reality side by side without separating them. The plan's summary line holds the count on the plan side
   - Right after the first apply, the differences between the state at creation and the re-read reality (`update` lines carrying attribute names, such as `tags` or `recording_group`) can make the verdict drift and turn the job red. If the same resource has no plan change line, this difference is not a difference from the declaration, and it disappears when the apply of step 4 rewrites the state
4. Rerun the CI apply on the same commit as the tree confirmed in step 3. Rerun the failed apply run or promote that commit. If you promote a different commit, reconfirm step 3 on the plan of that promotion Pull Request. After it succeeds, trigger a drift run and confirm that the env's `drift-<env>-workload` job succeeds and the verdict is clean (0 items)

If it fails midway: if it failed before removal, dispatch step 2 again. A region that was removed from the state but not imported leaves no taint marker in the state, so it is not a target of the next dispatch and appears as a create in the plan of step 3. A region where the taint remains appears as a replace. In either case, stop without rerunning the apply, record it in a Pull Request or issue, and consult. A stuck lock can be released by `Terraform Unlock` after 35 minutes have passed.

### 3.6 Delete the default VPC once

In each account, delete once the default VPCs of all Regions enabled by default (the set that the `regions` of module `regional_controls` in `usecases/account-baseline` draws on), only those without dependencies ([account-baseline/ADR-0105](../../usecases/account-baseline/docs/adr/0105-no-default-vpc.md) decision 2, the exception to [ADR-0601](../adr/0601-change-delivery-path.md) decision 11). The owner performs this. In member accounts, perform it during bootstrap (6 of 3.3 of [`member-bootstrap.md`](member-bootstrap.md)) with the profile of that account's break-glass role, and write the date and purpose of use in the Pull Request. An SCP denies requests outside the Regions in use, and the only human principal exempted is the break-glass role of an account in bootstrap ([organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md) decision 9).
In the management account, perform it with a profile that can write to EC2.

1. Run only the check, and see per Region 「無い」 (absent), 「消す」 (delete), 「書かない（依存の数）」 (do not write, with the dependency count), or 「読めない」 (unreadable). This entry point does not write

   ```sh
   make setup-account-baseline-default-vpc-check PROFILE=<profile> ENV=<env>
   ```

   - Counted as dependencies are ENIs, instances, VPC endpoints, NAT gateways, peering (requester and accepter), non-default subnets, non-default security groups, non-default network ACLs, VPN gateway attachments, Transit Gateway attachments, egress-only IGWs, flow logs, non-main route tables (including those without associations), IGWs from the second onward, and routes in the main route table other than local and the default route (to the IGW). A Region with any of them is 「書かない」
   - The entry point reads the region from the provider of that account's identity root (`env/<env>/identity`; for the management account, `env/admin/identity`). The workload root is added after bootstrap closes, so it does not exist during bootstrap
   - If the credentials' account is not the `ENV` ID (for admin, the management account) in the list of account IDs that the management account shares (parameter `/<project>/organization-baseline/account-ids`), it stops without reading EC2. The profile must be able to read that parameter with `ssm:GetParameter`. It also stops when two envs in the list resolve to the same account
   - If any Region is 「書かない」 or 「読めない」, it ends NG. It deletes neither
   - Launch settings that implicitly use the default subnet (launch templates and others) do not appear in this count. Confirm with the users that they are not in use

2. For a 「書かない」 Region, remove the dependencies (remove service-managed ENIs through the parent service), then redo 1
3. Delete. The entry point shows the 「消す」 Regions, accepts the typed project name, then, per Region, re-reads and, if unchanged, deletes the default subnets, the IGW (after detaching it), and the default VPC in that order, and re-reads to confirm they are gone

   ```sh
   make setup-account-baseline-default-vpc-delete PROFILE=<profile> ENV=<env>
   ```

   - A Region that has changed on re-read is marked `❌` without writing
   - If a write fails midway, it stops and prints the remaining Regions. Confirm the rest with 1, then redo. If the deletion after detaching the IGW fails, it prints the detached IGW's ID. A detached IGW is not visible to 1, so a human deletes the IGW with that ID
   - It does nothing in Regions already deleted. Recreating does not restore the original VPC and subnet IDs

4. Run 1 again and confirm that every Region is 「無い」
