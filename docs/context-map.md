# Context map

This is the one-page map of the points where this repository exchanges a model with something it does not own (contact points), and of the relationships at those points. Ownership is [ADR-0701](adr/0701-documentation-ownership-and-language.md) decision 2.

- `/context-map` creates it; `/context-map-audit` checks the map against the repository
- `make contact-points` enumerates the candidate contact points. The map places every `(kind, counterpart)` of that enumeration either on an edge or as internal (see "Candidate mapping" below)
- People decide the relationship labels. An edge that is not decided is `undecided`, with the question needed to decide it
- How an integration works and a use case's public contract are owned by that use case's README and ADRs. This map records only the relationships and links to them

## Nodes

| Node | What it is |
| --- | --- |
| This repository | A reference implementation that declares the foundation of multiple AWS accounts in Terraform |
| AWS Provider | `hashicorp/aws`. Fetched from the Terraform Registry; `providers/providers.toml` holds its version as the single manifest |
| GitHub Actions | The CI platform and the OIDC IdP. The CI roles trust its tokens |
| The service-infrastructure repository | A separate repository that receives the roles and the contract parameter this repository hands out |
| Application CI | External repositories that push images to the ECR repositories in each environment account |
| Slack | The channel that receives the foundation's notifications through Chatbot |
| Registered domain and public DNS | The registration of the domain whose apex is the prd zone, and the users who query the zone's answers. The use case `dns-zone` is declared, but no env calls it |
| IAM Identity Center principals | The users and groups people manage in Identity Center |
| Operator-set values | Values people put into parameters through the `make setup-*` entry points (contacts, member account email addresses) |

## Edges

Direction is the flow of the model. Upstream is the side that provides the model.

| Edge | Counterpart | Direction | Label | Candidates, and the question needed to decide | Evidence | When the counterpart changes |
| --- | --- | --- | --- | --- | --- | --- |
| E1 | AWS Provider | upstream | undecided | Conformist / Anticorruption Layer. Internal resources follow the provider's schema. Public `variable`s do not pass the provider's representation through (ADR-0204). Question: call it an ACL including the public contract side, or split it into two edges with the internal Conformist one | `env/admin/versions.tf:5` (one of the requirements; 83 in total), the version at `providers/providers.toml:6`, [ADR-0205](adr/0205-module-dependency-policy.md) decision 9, [ADR-0204](adr/0204-no-generic-escape-hatch.md) | Raising the provider version can change internal argument names and defaults. Whether the public contract changes depends on whether the ACL holds |
| E2 | GitHub Actions | upstream | undecided | Conformist / Open Host Service. GitHub decides the shape of the token's claims, and the trust conditions follow it. Question: treat GitHub's OIDC as an entry point for many consumers (OHS) | `usecases/deployment-identity/internal/github-oidc/main.tf:10`, [ADR-0602](adr/0602-bootstrap-and-ci-authentication.md) | If the claim shape or the issuer changes, the CI roles can no longer be assumed |
| E3 | The service-infrastructure repository | downstream | undecided | Customer-Supplier / Published Language. The handoff contract is published as a parameter with a version (`contract_version`). Question: is this a relationship where this side accepts the service-infrastructure side's requirements as contract changes | `usecases/deployment-identity/internal/github-oidc/service_ci.tf:295`, [deployment-identity/ADR-0003](../usecases/deployment-identity/docs/adr/0003-service-ci-roles.md), [ADR-0604](adr/0604-state-split-by-apply-role.md) decisions 14-16, [ADR-0605](adr/0605-cross-account-values-via-shared-parameter.md) decisions 6-9 | The sending side's contract is declared. The receiving side's verification (ADR-0605 decision 9) is owned by the receiving repository and is not wired. Once wired, the receiving side's plan and apply stop before backend initialization when a required value cannot be read, when the verification values do not match, or when the contract version cannot be handled |
| E4 | Application CI | downstream | undecided | Open Host Service / Customer-Supplier. For each logical name in the input `repositories`, one repository and one push role are provided, and the push role trusts that `publisher`. Question: is this a relationship that accepts each consumer's requirements, or one that only provides a decided shape | `usecases/image-registry/internal/repository/main.tf:19`, `usecases/image-registry/main.tf:28` (`for_each` per logical name), `usecases/image-registry/internal/repository/publisher.tf:11` (trust conditions), [image-registry/ADR-0001](../usecases/image-registry/docs/adr/0001-workload-root-in-each-environment-account.md) | If the consumer repository's ID or environment changes, the push role can no longer be assumed |
| E5 | Slack | downstream | undecided | Conformist / Anticorruption Layer. The Slack workspace and channel are received by ID, not by name. The heartbeat body does not carry account IDs or ARNs, but Security Hub finding notifications go to the same Topic unprocessed. Question: is this an edge that only follows the shape Chatbot accepts, or is a layer that narrows what goes out, like the heartbeat, a property of the edge | `usecases/ops-notification/internal/chat-slack/main.tf:74`, `usecases/ops-notification/internal/heartbeat/main.tf:22`, `usecases/security-tooling/internal/finding-notification/main.tf:70`, [ops-notification/ADR-0201](../usecases/ops-notification/docs/adr/0201-chat-destination-read-only.md) | If the channel ID or Chatbot's authorization changes, notifications do not arrive |
| E6 | Registered domain and public DNS | upstream (registration), downstream (answers) | undecided | Conformist / Open Host Service. Delegation configured at the parent follows the registration side's shape, and the zone's answers are returned to anyone as public DNS (both are behavior after an env is wired). Question: treat it as one edge, or split it into registration and answers | `usecases/dns-zone/internal/zone/main.tf:14`, [dns-zone/ADR-0001](../usecases/dns-zone/docs/adr/0001-one-zone-per-environment-account.md) | Once wired, if the registration side's delegation disagrees with the zone's name servers, names do not resolve |
| E7 | IAM Identity Center principals | upstream | undecided | Conformist / Customer-Supplier. People manage users and groups in Identity Center, and the assignments read their IDs from a parameter. Question: is this a relationship that asks the principal-management side to meet this repository's requirements (the set of labels) | `usecases/organization-baseline/internal/access/main.tf:5`, `usecases/organization-baseline/internal/access/main.tf:128`, [organization-baseline/ADR-0204](../usecases/organization-baseline/docs/adr/0204-identity-center-permission-sets.md) | If a user or group is deleted, the assignment's principal cannot be resolved |
| E8 | Operator-set values | upstream | undecided | Published Language. `docs/setup/` publishes the shape of the values. Question: is it right to treat human input as conformance to the published shape | `env/admin/main.tf:44`, `usecases/organization-baseline/internal/organization/accounts.tf:17`, [docs/setup/account-baseline.md](setup/account-baseline.md), [docs/setup/organization-baseline.md](setup/organization-baseline.md) | For contacts, plan fails if any of the four keys is missing or fails validation. Extra keys are dropped by the type conversion and pass. For email addresses, plan fails if the key set does not match the member accounts or the format is wrong (`usecases/organization-baseline/internal/organization/accounts.tf:40`) |

## Candidate mapping

Each `(kind, counterpart)` of `make contact-points` is placed on an edge or as internal. The counterpart is written exactly as the enumeration prints it.

| Kind | Counterpart | Placement |
| --- | --- | --- |
| `provider` | `hashicorp/aws` | E1 |
| `oidc-provider` | `"https://token.actions.githubusercontent.com"` | E2 |
| `parameter-write` | `"/${local.project}/deployment-identity/service-contract"` | E3 |
| `image-repository` | `var.name` | E4 |
| `chat-channel` | `var.slack.team_id, var.slack.channel_id` | E5 |
| `dns-zone` | `var.zone_name` | E6 |
| `identity-center` | `aws_ssoadmin_instances.this` | E7 |
| `parameter-read` | `"/${var.project}/organization-baseline/identity-center-principals"` | E7 |
| `parameter-read` | `"/tabp/account-baseline/security-contact"` | E8 |
| `parameter-read` | `"/${var.project}/organization-baseline/member-account-emails"` | E8 |
| `state-backend` | `s3` | internal: `usecases/state-backend` declares the state Bucket ([ADR-0604](adr/0604-state-split-by-apply-role.md)) |
| `parameter-write` | `"/${var.project}/organization-baseline/account-ids"` | internal: the readers are this repository's env roots ([ADR-0605](adr/0605-cross-account-values-via-shared-parameter.md)) |
| `parameter-read` | `"/tabp/organization-baseline/account-ids"` | internal: written by `usecases/organization-baseline/internal/account-ids/main.tf` |
| `parameter-read` | `"arn:${data.aws_partition.current.partition}:ssm:${data.aws_region.current.region}:${data.aws_organizations_organization.this.master_account_id}:parameter/tabp/organization-baseline/account-ids"` | internal: same as above |
| `parameter-read` | `"arn:${data.aws_partition.current.partition}:ssm:${data.aws_region.current.region}:${data.aws_organizations_organization.this.master_account_id}:parameter/${local.project}/organization-baseline/account-ids"` | internal: same as above |

## Diagram

```mermaid
flowchart LR
  repo[This repository]
  aws[AWS Provider]
  gha[GitHub Actions]
  svc[Service-infrastructure repository]
  app[Application CI]
  slack[Slack]
  dns[Registered domain and public DNS]
  idc[IAM Identity Center principals]
  ops[Operator-set values]
  aws -- "E1 undecided" --> repo
  gha -- "E2 undecided" --> repo
  repo -- "E3 undecided" --> svc
  repo -- "E4 undecided" --> app
  repo -- "E5 undecided" --> slack
  dns -- "E6 undecided" --- repo
  idc -- "E7 undecided" --> repo
  ops -- "E8 undecided" --> repo
```

## What this map does not cover

- Contracts between use cases. The canonical of a public `variable` / `output` is `usecases/<use-case>/README.md` ([ADR-0102](adr/0102-use-case-centric-scope.md) decision 2); these are relationships inside the repository, so they are not edges
- External modules. [ADR-0205](adr/0205-module-dependency-policy.md) decision 5 forbids them, so there are always zero
- How integrations work (role permissions, notification paths, delegation procedures). Each use case's README and ADRs own that

This line is a trial and is not merged (#2639).
