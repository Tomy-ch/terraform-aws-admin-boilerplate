# dns-zone

A use case that owns one public Route 53 Hosted Zone for each environment account (dev, stg, prd). The prd zone is the apex of the registered domain and delegates to the dev and stg zones. Records are written by the use case that owns what they point to. It is a layer placed in the account regardless of whether an application exists ([dns-zone/ADR-0001](docs/adr/0001-one-zone-per-environment-account.md)).

## Problem solved

Use cases with a public surface (`static-web`, `public-api-alb`, and so on) write per-environment names into the same zone. If the zone's owner is one of the use cases that write records, destroying that use case removes the zone, and the delegation NS left in the parent dangles (dangling delegation, a path to subdomain takeover). Recreating the zone changes the name servers, which then disagree with the parent's delegation. This use case owns the zone and the delegation as a single owner, stops replacement and deletion of the zone, and passes it to other use cases by identifier.

## Execution form and network boundary

- No processing runs on AWS. Terraform creates the resources
- The zone is public only and has no VPC. It does not own private zones (`vpc`) or VPC associations
- Route 53 authoritative servers answer public DNS. The zone is signed with DNSSEC ([dns-zone/ADR-0302](docs/adr/0302-dnssec-with-own-key.md))
- Resources placed in us-east-1 (the query log Log Group and key, the resource policy, the DNSSEC key, the DNSSEC alarms) are there because Route 53 accepts them only in that region. It is not a communication path ([dns-zone/ADR-0303](docs/adr/0303-us-east-1-by-region-argument.md))

## Public contract

| Input | Type | Meaning |
| --- | --- | --- |
| `project` | `string` (lowercase letters and digits, up to 42 characters) | The leading token of names. It does not contain a cloud-kind name (`cloud_words` of `modules/project-token`) even as a part ([ADR-0210](../../docs/adr/0210-project-token-names-role-not-cloud.md)) |
| `env` | `dev` / `stg` / `prd` | The env token of the account where the zone is placed. The prd zone is `apex_domain`; the others are `<env>.<apex_domain>` |
| `apex_domain` | `string` (lowercase FQDN, no trailing dot, up to 240 characters) | The apex of the registered domain. Registration is a human procedure ([`docs/setup/dns-zone.md`](../../docs/setup/dns-zone.md)) |
| `delegations` | `map(object({ name_servers = list(string), ds_record = optional(string) }))` | Values for delegating from the prd zone to the dev and stg zones. The key is `dev` or `stg`. `name_servers` is the child zone's output `name_servers` (four Route 53 name servers without duplicates), and `ds_record` is the child zone's output `ds_record` (`<key tag> 13 2 <digest>`). Environments other than prd pass an empty map (passing values fails at plan) |
| `query_log_retention_days` | `number` | The number of days to keep the public DNS query log. A value of 365 or more that CloudWatch Logs accepts |
| `query_log_deletion_protection` | `bool` | Whether to refuse deletion of the query log Log Group |
| `notify_topic_arn` | `string` (ARN of an SNS Topic in us-east-1) | The notification target of the DNSSEC alarms. A Topic in us-east-1 of the same account (#421) |

No input has a default value.

| Output | Consumer |
| --- | --- |
| `zone_id` | Use cases that write records ([dns-zone/ADR-0102](docs/adr/0102-records-written-by-target-owner.md) decision 2) |
| `zone_arn` | The Resource of the permissions of the role that writes records (`deployment-identity`) |
| `zone_name` | Use cases that write records, and the name narrowing of the permission to write records. It has no trailing dot |
| `name_servers` | `delegations` of prd for dev and stg; the domain's registrar for prd (copied by a human) |
| `ds_record` | `delegations` of prd for dev and stg; the domain's registrar for prd (copied by a human) |
| `query_log_group_arn` | Log location (us-east-1, no trailing `:*`) |

- Log location: the public DNS query log is `query_log_group_arn` (`/aws/route53/<zone name>`). CloudTrail holds the record of API calls
- Notification Topic ARN for infrastructure alarms: received through `notify_topic_arn`. The change that outputs the us-east-1 Topic is #421

## What it owns

| Component | Contents |
| --- | --- |
| `internal/zone` | The public Hosted Zone (`force_destroy = false`, `enable_accelerated_recovery = false`), the query log configuration, the KSK (`ACTIVE`) and DNSSEC signing, the delegation NS (TTL 3600) and DS (TTL 300), and the two DNSSEC alarms (`DNSSECInternalFailure`, `DNSSECKeySigningKeysNeedingAction`, us-east-1) |
| `internal/query-log` | The query log key (symmetric key, alias `<project>-<env>-dns-query-logs`) and its Key Policy, the Log Group (`/aws/route53/<zone name>`, class `STANDARD`), and the account-level resource policy (`<project>-<env>-dns-query-logs`). All in us-east-1 |
| `internal/dnssec-key` | The KSK key (`ECC_NIST_P256`, `SIGN_VERIFY`, us-east-1, alias `<project>-<env>-dns-dnssec`) and its Key Policy |

## What it does not own yet

| Not owned yet | Change that adds it |
| --- | --- |
| Accelerated recovery of the zone's control plane | When availability of changes to the prd zone becomes a requirement. Added as a typed bool ([dns-zone/ADR-0201](docs/adr/0201-zone-replacement-and-deletion-stopped.md)) |
| Record set protection (protection against changes to the apex NS and SOA) | When the AWS Provider has a resource for it |
| Allowing the query log through a per-Resource resource policy (`resource_arn`) | When it is confirmed through AWS documentation or a real environment that Route 53 accepts that form ([dns-zone/ADR-0301](docs/adr/0301-query-logging-in-us-east-1.md)) |

## supported / unsupported

| Category | Item |
| --- | --- |
| supported | One public zone in each environment account. prd is the apex and delegates to dev and stg. DNSSEC signing and the query log |
| unsupported | This use case writing records other than NS and DS. Records are written by the use case that owns what they point to ([dns-zone/ADR-0102](docs/adr/0102-records-written-by-target-owner.md)) |
| unsupported | Owning all records of the zone exclusively (`aws_route53_records_exclusive`). It deletes other use cases' records |
| unsupported | Private zones and VPC associations, Route 53 Resolver |
| unsupported | Grandchild delegation (zones further below the dev and stg zones), and delegation from zones other than prd |
| unsupported | Writing delegations using another account's state, provider or role ([ADR-0301](../../docs/adr/0301-least-privilege-policy.md) decision 18). A human copies the values into the env values ([dns-zone/ADR-0101](docs/adr/0101-delegation-values-passed-by-input.md)) |
| unsupported | Reusable delegation sets, domain registration (Route 53 Domains), health checks and failover records |
| unsupported | Zones without DNSSEC, zones without a query log |
| unsupported | Applying AWS Shield Advanced to the zone. It is a paid contract made at the account or organization level and is not decided per zone |
| unsupported | Internationalized domain name TLDs (TLDs starting with `xn--`). `apex_domain` accepts only TLDs of lowercase letters |

## Owners

| Resource | Owner |
| --- | --- |
| The zone, the delegation NS and DS, the query log configuration, Log Group and key, the DNSSEC key, KSK and signing, the DNSSEC alarms | This use case |
| One of the account-level CloudWatch Logs resource policy slots in us-east-1 (up to 10 per region) | This use case. A use case that adds a policy in the same region counts this one |
| Records other than NS and DS | The use case that owns what the record points to |
| Permissions of the role that writes records (name narrowing of `route53:ChangeResourceRecordSets`) | `deployment-identity` (#814) |
| Domain registration, the registrar's NS and DS, KSK rotation | Humans ([`docs/setup/dns-zone.md`](../../docs/setup/dns-zone.md)) |
| The notification Topic in us-east-1 | `ops-notification` (#421) |

## Dependent use cases and decision Issues

- Dependent use case: `ops-notification` (the us-east-1 Topic, #421). Until then, it cannot be wired into an env
- Decisions: #94 (owner of shared infrastructure, the Route 53 topic), #98 (completion criteria of the resident layer)

## Contract for use cases that write records

- Write records only for names under `zone_name`. Do not write the apex (`zone_name` itself), NS, DS or SOA
- Limit `route53:ChangeResourceRecordSets` of the role that writes records to the names that use case writes, with `route53:ChangeResourceRecordSetsNormalizedRecordNames` under `ForAllValues:StringEquals` or `ForAllValues:StringLike` (Route 53 Developer Guide "[Using IAM policy conditions for fine-grained access control](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/specifying-conditions-route53.html)"). Names are lowercase with no trailing dot, and `*` is written as `\052`. Narrow with Allow, not Deny. The Policy check is owned by the `deployment-identity` change that adds that Allow (#814)
- Place a record in the same use case as what it points to, and destroy it together with that target

## Verification

| Layer | Tool | What it checks |
| --- | --- | --- |
| Unit | `internal/*/tests/`, `tests/composition.tftest.hcl` | Derivation of the zone name, fixing of `force_destroy` and accelerated recovery, the name, type and TTL of the delegation NS and DS, the DNSSEC key's kind, region and Key Policy, the query log Log Group's name and resource policy and that the retention period and deletion protection reach the Log Group, the alarms' metric, region and notification target, and that environments other than prd cannot have delegations (`tests/composition.tftest.hcl`) |
| Contract | `tests/contract.tftest.hcl`, `tests/validation.tftest.hcl` | Output wiring, allowed input values |
| Policy | `conftest/plan/dns_zone.rego` and `conftest/plan/stateful_protection.rego` (input is the plan of `reference/tests/policy-input.tftest.hcl`) | The table below |
| Integration / E2E | Not held ([ADR-0401](../../docs/adr/0401-testing-policy.md)) | Each item of "What it does not guarantee" below |

| Policy | What it checks |
| --- | --- |
| `PLAN-STATE-*` | Stops replacement, deletion and removal from management of the zone, the KSK and DNSSEC signing unless the root declares permission ([dns-zone/ADR-0201](docs/adr/0201-zone-replacement-and-deletion-stopped.md)) |
| `PLAN-DNS-00` | The shape of the declaration, that each declared address is in the input with the declared type, and that the alarms and the delegation NS and DS records are of the declared count |
| `PLAN-DNS-01` | The zone's `force_destroy` and accelerated recovery are explicit `false` |
| `PLAN-DNS-02` | The query log points to a Log Group encrypted with the declared key with retention of 365 days or more, the Log Group, its key and the resource policy are in us-east-1, and the resource policy allows only that Log Group to Route 53 |
| `PLAN-DNS-03` | The DNSSEC key's kind, region and Key Policy, and that the KSK uses the declared key |
| `PLAN-DNS-04` | The KSK and signing are enabled, and the two DNSSEC alarms are in us-east-1 |
| `PLAN-DNS-05` | This use case's records are NS or DS, their names are not the zone apex, consist only of DNS labels (each 63 characters or fewer) under the zone name, are 253 characters or fewer in total, and contain neither `*` nor `\052` |
| `PLAN-DNS-06` | No type outside the declaration exists under the use case |

## What it does not guarantee

- Creation and destruction in real AWS. At the time of this change, no env root calls this use case (the dev, stg and prd workload roots exist but do not call it; wiring is #814)
- That Route 53 can write the query log, given a Log Group encrypted with a key, a resource policy whose Resource is narrowed to one Log Group, and an `aws:SourceAccount` condition
- That KSK creation and signing succeed even with `aws:SourceAccount` placed in the two statements of the DNSSEC Key Policy. That the role creating the KSK needs no key permissions (the AWS documentation does not state a requirement)
- That the CloudWatch alarms can notify the us-east-1 Topic (#421)
- That out-of-band changes (records added by other means, rewriting of the parent's delegation) appear in the next plan's diff. Records this use case does not own do not appear in the plan
- That prd's `delegations` match the child zones' actual name servers and DS. They are values of another account and do not appear in the plan. Stopping zone replacement closes the trigger for disagreement, but re-copying after a replacement through a permission declaration is owned by the procedure
- That the registrar's NS and DS match the prd zone, KSK rotation, recovery from DS inconsistency (human procedures)
- That the query log records every DNS query. Queries answered by a resolver cache do not reach Route 53
- Policy applies only to the reference plan. Whether it applies to the env plan is decided by wiring into the env (#814)
- That a change to `name` of `aws_route53_zone` becomes a replacement (Provider behavior). If it becomes a replacement, `PLAN-STATE-*` stops it

## Official implementation reference ([ADR-0206](../../docs/adr/0206-official-implementations-as-reference.md) decision 7 and 8)

Reference date: 2026-11-20

- No Terraform module for Route 53 Hosted Zones with AWS as publisher exists in the Terraform Registry (the only Route 53 module with AWS or HashiCorp as publisher is `aws-ia/route53-recovery-controller` for Application Recovery Controller)
- AWS Provider v6.73.0 documentation of `aws_route53_zone`, `aws_route53_query_log`, `aws_route53_key_signing_key`, `aws_route53_hosted_zone_dnssec`, `aws_route53_record` and `aws_cloudwatch_log_resource_policy`
- Route 53 Developer Guide ([Protecting against dangling delegation records](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/protection-from-dangling-dns.html), [Using IAM policy conditions](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/specifying-conditions-route53.html), [Public DNS query logging](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/query-logs.html), [Configuring DNSSEC signing](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/dns-configuring-dnssec.html), [Enabling DNSSEC signing](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/dns-configuring-dnssec-enable-signing.html), [Disabling DNSSEC signing](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/dns-configuring-dnssec-disable.html), [Working with customer managed keys for DNSSEC](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/dns-configuring-dnssec-cmk-requirements.html), [Identity and access management](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/access-control-managing-permissions.html), [Best practices for Amazon Route 53 DNS](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/best-practices-dns.html), [Accelerated recovery](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/accelerated-recovery.html))
- AWS Security Hub Route 53 controls ([Route53.1 and Route53.2](https://docs.aws.amazon.com/securityhub/latest/userguide/route53-controls.html)) and KMS controls ([KMS.3 and KMS.4](https://docs.aws.amazon.com/securityhub/latest/userguide/kms-controls.html))
- CIS AWS Foundations Benchmark (Security Hub v5.0.0, v3.0.0, v1.4.0, v1.2.0). It has no Route 53 items
- Route 53-specific items of AWS Well-Architected and AWS SRA were not checked

Adopted findings:

- Query logging for public zones (Route53.2). The Log Group is placed in us-east-1, and the resource policy allows only that Log Group to Route 53
- Make the delegation NS match the child zone's name servers, and do not write the NS to the parent before the child zone is created (dangling delegation). Stop zone replacement
- Enable DNSSEC as an additional defense against dangling delegation, and place alarms on the two metrics. Start the DS TTL short. When disabling, remove the DS first
- Delegate only from the immediate parent, and make the TTL of the delegation NS longer (Best practices)
- Narrow the permission to write records with the Normalized record names condition, and write it as Allow. Do not give zone operations to record writers

Findings not adopted and reasons:

- Route53.1 (health check tags): it does not own health checks
- Reusable delegation sets: stopping zone replacement does not create a dangling window ([dns-zone/ADR-0101](docs/adr/0101-delegation-values-passed-by-input.md))
- Accelerated recovery: it belongs to availability requirements, and the zone cannot be deleted while it is enabled ([dns-zone/ADR-0201](docs/adr/0201-zone-replacement-and-deletion-stopped.md))
- Record set protection: the AWS Provider has no resource for it
- The form in the Provider example that allows `kms:*` to the account root in the Key Policy: cryptographic operations are not placed on IAM delegation ([ADR-0301](../../docs/adr/0301-least-privilege-policy.md) decision 12)

## Deviations from official recommendations ([ADR-0207](../../docs/adr/0207-default-value-policy.md) decision 11)

- **If KMS.4 (automatic key rotation) produces a Finding for the DNSSEC key.** Asymmetric keys cannot have automatic rotation. The recommendation departed from is KMS.4; the reason is that the key kind is determined by the Route 53 requirement (`ECC_NIST_P256`); the impact is that key rotation is owned by a human procedure (KSK rotation); there is no alternative; the review condition is when KMS supports automatic rotation of asymmetric keys. The Security Hub documentation does not state how asymmetric keys are treated, and whether a Finding appears has not been confirmed

## Versions

- Each `versions.tf` of the main module, internal and reference declares the lower bound of the AWS Provider derived from the arguments and behavior each uses (ADR-0205 decision 7). The resource `region` argument (AWS Provider v6) is used as a literal ([dns-zone/ADR-0303](docs/adr/0303-us-east-1-by-region-argument.md)). The version used for tests and the reference lock are held by the canonical source in `providers/`
