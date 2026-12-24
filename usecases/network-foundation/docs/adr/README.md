# Architecture Decision Records (network-foundation)

Design decisions that apply only to the `network-foundation` use case. The repository-wide ADRs are held by [`docs/adr/`](../../../../docs/adr/README.md), and placement and numbering follow [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md).

## Index

### 00 Placement

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-one-vpc-per-environment-account.md) | Place one VPC in each environment account | Accepted |

### 01 Topology

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-two-tiers-and-fixed-cidr-slots.md) | Split subnets into two tiers, private and isolated, and allocate CIDRs in fixed slots | Accepted |
| [0102](0102-routes-owned-by-network-foundation.md) | Only this use case holds the Route Table routes, inline and exclusively | Accepted |

### 02 Observability

| ID | Title | Status |
| --- | --- | --- |
| [0201](0201-flow-logs-encrypted-with-own-key.md) | Encrypt Flow Logs with this use case's key, and make only the delivery role's DescribeLogGroups Resource "*" | Accepted |
| [0202](0202-no-alarm-topic.md) | Do not accept the notification destination of infrastructure alarms | Accepted |
