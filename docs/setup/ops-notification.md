# ops-notification runbook

## 1. Overview

Each account delivers platform notifications to a Slack channel ([`usecases/ops-notification/README.md`](../../usecases/ops-notification/README.md)). CI creates the Topic, key, heartbeat and Chatbot channel configuration by applying that account's workload root. A human does three things that Terraform does not own: authorizes the Slack workspace, prepares the channel, and confirms after apply. Authorization is OAuth and cannot be turned into a command.

| Performed by | Responsibility |
| --- | --- |
| A person who can add apps to the Slack workspace | Preparing the channel and authorizing the workspace for Chatbot |
| A person who can enter that account's console | Authorizing the workspace for Chatbot and noting the IDs |
| Repository administrator | The Pull Request that writes the IDs into the env values, and the confirmation after apply |

Perform this in each of the six accounts (admin, security, log-archive, dev, stg, prd) before merging the change that makes that account's workload root call ops-notification. Applying before authorization is expected to make the creation of the Chatbot configuration fail (not verified).

That account's identity root must be applied before the workload root. The Chatbot service-linked role (`AWSServiceRoleForAWSChatbot`) is created by `deployment-identity` in the identity root, and the workload root reads it by name. If it does not exist, the workload root's plan fails ("What to check when plan fails" in [`usecases/ops-notification/README.md`](../../usecases/ops-notification/README.md)). Do not create the role with the CLI or the console. The identity root's apply would then fail on the duplicate name. Confirm the role exists with that account's profile (`ENV` is the env name)

```sh
make setup-ops-notification-chatbot-role-check PROFILE=<そのアカウントの profile> ENV=<env>
```

The make entry points of this runbook read the region from the provider region of the workload root of `ENV` (`env/<ENV>`). They do not work for an env that has no such root

## 2. State after setup

- The account's Chatbot has the destination Slack workspace authorized
- Each account has one Slack channel that receives notifications
- The env values contain that workspace's ID (starting with `T`) and the channel's ID (starting with `C`)
- A heartbeat arrives in that channel every day at 9:00 (Asia/Tokyo). One message comes from the Topic in the provider region, and in accounts that place a us-east-1 Topic (the env root passes `notify_global_metric_alarms = true`; only roots that call a usecase with alarms on metrics emitted only in us-east-1) one more comes from the us-east-1 Topic; they are distinguished by the region in the title and body (`schedule_expression` in `usecases/ops-notification/internal/heartbeat/main.tf`)

## 3. Procedure

### 3.1 Prepare the channel that receives notifications

1. In Slack, create the channel that receives notifications. The channel may be separate per account, or one channel may be shared by several accounts. When sharing, write the same ID into each env root and create the channel only the first time. A Chatbot configuration is created per account and does not cross accounts
2. The recommended name is `#<project>-aws-<env>-ops`. `<project>` is the `project` value the env root passes to the usecase, and `<env>` is the env name (`admin`, `security`, `log-archive`, `dev`, `stg`, `prd`) written without abbreviation
   - `aws` shows that it is a channel for notifications from AWS and keeps it from being confused with channels for other purposes
   - Starting with `<project>` groups the channels together in the channel list
   - `<env>` and `ops` trace to the names `<project>-<env>-ops-*` of the resources ops-notification creates
   - The name is a recommendation, not a convention. The channel name does not enter Terraform (only the ID is passed), so changing it later does not stop notifications
3. Choose a place you look at every day, so that you notice a day when the heartbeat does not arrive

### 3.2 Authorize the Slack workspace for Chatbot

Chatbot is in us-west-2, outside the regions in use. The denial of requests outside the regions in use, in both the management account's `organization_admin` permission set (repository-wide/ADR-0209 decision 9) and the members' SCP (`deny-enable-region`), has `chatbot:*` in `NotAction` and does not deny the Chatbot API (organization-baseline/ADR-0101 decision 12). In the management account, perform 3.2, step 1 of 3.3 and step 2 of 3.4 with `organization_admin` (pass its profile as `PROFILE`). The assignments to member accounts have no write permissions, so perform 3.2 and step 2 of 3.4 with that account's break-glass role, and step 1 of 3.3 with the assigned `read_only` profile (3.5 of [`member-bootstrap.md`](member-bootstrap.md)).

1. In that account's console, open "Amazon Q Developer in chat applications" (formerly AWS Chatbot)
2. Under "Chat client", choose "Slack" and press "Configure client" (the Japanese console labels them 「チャットクライアント」 and 「クライアントを設定」)
3. On the Slack authorization screen, confirm that the workspace at the top right is the destination workspace and press "Allow". If the workspace requires approval to add apps, redo this after an administrator approves
4. Return to the console and confirm that the workspace appears in the list. Do not press "Configure new channel". Terraform creates the channel configuration; one created in the console remains as a duplicate outside Terraform's management

### 3.3 Note the IDs and write them into the env values

1. Note the workspace ID (alphanumeric, starting with `T`). The following entry point prints the ENABLED workspaces authorized for Chatbot and their team IDs. If there is no ENABLED workspace, it ends with NG; redo 3.2

   ```sh
   make setup-ops-notification-workspace-check PROFILE=<そのアカウントの profile> ENV=<env>
   ```

2. Note the channel ID (alphanumeric, starting with `C`). In Slack, click the channel name; it is shown at the bottom of the details that open
3. If the channel is private, invite the Amazon Q app to the channel (`/invite`, or "Integrations" -> "Add an App" in the channel details)
4. Write the two IDs into `team_id` and `channel_id` of `chat.slack` that the account's env root passes to ops-notification. The IDs are not secret, but in a public repository the values that point to the workspace and channel become public

### 3.4 Confirm after apply

1. Right after apply, confirm that each placed Topic has exactly one Chatbot subscription. A successful apply does not guarantee that Chatbot subscribed to the Topic. The Chatbot service-linked role creates the subscription while creating and updating the configuration, and the configuration creation returns success even when it could not. The following entry point confirms that the Topic in the provider region, and the us-east-1 Topic if the env root places one, each have exactly one Chatbot https subscription (whether one is placed is read from `notify_global_metric_alarms` of the env root)

   ```sh
   make setup-ops-notification-subscriptions-check PROFILE=<そのアカウントの profile> ENV=<env>
   ```

2. If a Topic has no subscription, use the following entry point to remove only that Topic from the SNS topics of the configuration `<project>-<env>-ops-chat` and save, then add it again and save. Before saving, it shows the Topic without a subscription and asks for the project name to be typed. The guardrails, role, logging and user authorization are passed again with their current values. The final state is the same as the Terraform declaration, so the next plan shows no diff. After saving, it re-reads the subscriptions and ends in failure if none is visible

   ```sh
   make setup-ops-notification-resubscribe PROFILE=<そのアカウントの profile> ENV=<env>
   ```

   Whether Chatbot resubscribes when the configuration is saved again through the API is not documented. If the entry point ends without being able to confirm the subscription, in the Amazon Q Developer in chat applications console, remove only that Topic from the SNS topics of the configuration `<project>-<env>-ops-chat` and save, then add it again and save. Then redo 1
3. At the next 9:00 (Asia/Tokyo), confirm that as many heartbeats as placed Topics (one or two) arrive in the channel, and write the result in the Pull Request. One arrives with the provider region in the title, and in accounts that place a us-east-1 Topic, one with `us-east-1`
4. If none arrives, review the authorization of 3.2 and the IDs and invitation of 3.3
5. If only one of the two arrives, inspect the Topic, key and schedule of the region that did not arrive. The procedure is "What to check when the heartbeat does not arrive" in [`usecases/ops-notification/README.md`](../../usecases/ops-notification/README.md)

## 4. Confirming what remains of the retirement of the old us-east-1 Topic

The env workload roots of this repository do not place a us-east-1 Topic (`notify_global_metric_alarms = false`). `RT108` checks that they do not call a usecase with alarms on metrics emitted only in us-east-1 ([`conftest/hcl/root/README.md`](../../conftest/hcl/root/README.md)).

With the current call (`module.us_east_1_alarm_topic`), CI's apply cannot pass the transition in which an account that placed the Topic stops placing it (true to false). A plan set to false is failed by `PLAN-STATE-01` because of the deletion of the key, the Key Policy and the Topic.

The following entry point reads whether the us-east-1 Topic and alias placed by the call before it had a placement condition (`module.us_east_1_topic`) exist, and the state of the key reachable from them. It does not write. List the pairs of env and that account's break-glass role profile, separated by spaces.

```sh
make setup-ops-notification-us-east-1-retire PROFILES="admin=<profile> security=<profile> log-archive=<profile> dev=<profile> stg=<profile> prd=<profile>"
```

For each account, the entry point confirms the following, then prints whether the us-east-1 Topic and alias exist and the state of the key. If any does not hold, it stops at that account.

- The env root does not place a us-east-1 Topic
- The credentials are a session of that account's `<project>-break-glass` role
- The credentials' account is the account that matches the env in the list of the organization's member account IDs, and the Topic in the provider region exists
- CI's apply is done (the heartbeat's us-east-1 schedule group does not exist, and the Chatbot configuration does not subscribe to the us-east-1 Topic)

If neither the Topic nor the alias exists, it ends in success. If either remains, it ends in failure and the owner confirms what remains.
