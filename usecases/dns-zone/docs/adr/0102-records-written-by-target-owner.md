# ADR-0102: The use case that owns a record's target writes the record

- Status: Accepted
- Date: 2026-11-20
- Scope: dns-zone
- Related: repository-wide/ADR-0102, repository-wide/ADR-0204, repository-wide/ADR-0301, dns-zone/ADR-0101

## Context

If a record's target (CloudFront, ALB, S3 and so on) and the record's owner are different use cases, the record remains when the target is destroyed. If the target is a resource someone else can claim again, the remaining record becomes a takeover path. If the zone owner holds every record, the record input becomes the AWS representation. Route 53 can narrow the permission to write records with conditions on name, type and operation, but it has no tag condition (Route 53 Developer Guide "Using IAM policy conditions for fine-grained access control"). There is one apply role per account, and no role per use case.

## Decision

1. The only records this use case writes are the prd delegation NS and DS.
2. Other records are written by the module of the use case that owns the target. That module receives `zone_id` and `zone_name` as input, and the records are destroyed together with the target (a semantic input of the receiving module, per repository-wide/ADR-0102 (use-case-centric-scope) decision 18).
3. A record writer under decision 2 writes only names under `zone_name`. It does not write the apex, NS, DS or SOA.
4. The `route53:ChangeResourceRecordSets` of a role that writes records is limited to the names it writes, with `route53:ChangeResourceRecordSetsNormalizedRecordNames` under `ForAllValues:StringEquals` or `ForAllValues:StringLike`. Narrow with Allow, not Deny. That Allow, and the Policy that rejects an unnarrowed Allow, belong to a change in `deployment-identity` (#814).
5. Do not use `aws_route53_records_exclusive`, which holds a zone's records exclusively.

## Alternatives considered

### Option A: This use case holds every record

The record input becomes a pass-through of the Provider representation (repository-wide/ADR-0204 (no-generic-escape-hatch) decision 2). The record remains when the target is destroyed.

### Option B: Put the narrowing Policy in this use case's change

At the time of this change, there is no identity policy holding a Route 53 Allow. A rule with no subject passes without looking at anything.

## What is deliberately given up

- This use case holding, as a list, the records other use cases wrote.

## Guarantee scope

- PLAN-DNS-05 checks that this use case's records are NS and DS, and that they are under the zone's name rather than at the zone's apex.
- The narrowing of the names of records other use cases write is not checked in this change (#814).

## Verification

- `conftest/plan/dns_zone.rego` (PLAN-DNS-05 and 06)

## Consequences

- Each time a use case that writes records is added, the enumeration of names in the apply role grows.

## Conditions for revisiting

- When there is an apply role per use case.
- When Route 53 comes to accept a tag condition.
