# ADR-0301: Send public DNS query logs to a Log Group in us-east-1 encrypted with this use case's key

- Status: Accepted
- Date: 2026-11-20
- Scope: dns-zone
- Related: repository-wide/ADR-0207, repository-wide/ADR-0301, dns-zone/ADR-0303

## Context

Security Hub's Route53.2 requires DNS query logging for public zones. Route 53 sends a public zone's query logs only to a CloudWatch Logs Log Group in us-east-1, and receives the permission to send through an account-level resource policy (Route 53 Developer Guide "Public DNS query logging"). An account-level resource policy is a shared resource, limited to 10 per region, with no parent. AWS's example sets Resource to `log-group:/aws/route53/*`.

## Decision

1. Enable query logging for the public zone (Route53.2).
2. The Log Group is `/aws/route53/<zone name>`, in us-east-1, with retention of 365 days or more, encrypted with this use case's key. `internal/query-log` holds the key and the Log Group (dns-zone/ADR-0303). Retention days and deletion protection are received as input.
3. The resource policy is one account-level policy in us-east-1 (`<project>-<env>-dns-query-logs`). It has one statement. Principal is `route53.amazonaws.com`, Action is `logs:CreateLogStream` and `logs:PutLogEvents`, and Resource is only this use case's Log Group ARN followed by `:*`. It limits the requester with `aws:SourceAccount` and does not set `aws:SourceArn`. If the zone ARN is referenced, the document is not decided in the plan that creates the zone, and the Policy cannot read the document (`PLAN-INPUT-04`). The pattern `arn:aws:route53:::hostedzone/*` has no account and is not narrower than `aws:SourceAccount` (repository-wide/ADR-0301 (least-privilege-policy) decision 11). Not distinguishing other zones in the same account is placed under "What is deliberately given up".
4. Create the query log after the resource policy is written (`depends_on` on the output of `internal/query-log`).

## Alternatives considered

### Option A: Hold no query logging

It becomes a deviation from Route53.2. Query logs also become unavailable for DNSSEC operation (confirming availability before and after signing).

### Option B: A Log Group-level resource policy (`resource_arn`)

It does not use one of the region's 10 slots. Whether Route 53 accepts this form cannot be confirmed in the AWS documentation.

### Option C: Set Resource to `log-group:/aws/route53/*` as in AWS's example

It also allows writes to other Log Groups in the same account (repository-wide/ADR-0301 (least-privilege-policy) decision 1).

### Option D: Use `modules/vended-log-group`

Route 53 query logging is a path that does not use a delivery destination, and the shape of the resource policy also differs.

## What is deliberately given up

- Distinguishing writes from other public zones in the same account (Resource is limited to this Log Group only).
- One of the resource policy slots in us-east-1.
- Records of queries answered by the resolver's cache.

## Guarantee scope

- `internal/query-log/tests/` checks the Log Group name and the resource policy document. PLAN-DNS-02 checks the region, the key, the lower bound of retention days and the shape of the resource policy.
- That Route 53 accepts a Log Group encrypted with a key, a narrowed resource policy and the `aws:SourceAccount` condition is not confirmed. It is confirmed when an env's workload root calls this use case, by the deployment branch apply of dev and stg, which are applied before prd (repository-wide/ADR-0401 (testing-policy) decision 5).

## Verification

- `internal/query-log/tests/attributes.tftest.hcl`, `conftest/plan/dns_zone.rego` (PLAN-DNS-02)

## Consequences

- The CI apply role needs `logs:` and `kms:` permissions in us-east-1 (#814).

## Conditions for revisiting

- When it is confirmed that Route 53 accepts a Log Group-level resource policy (move to Option B).
- When the us-east-1 slots run out.
