# Architecture Decision Records (finops)

Design decisions that apply only to the `finops` use case. [`docs/adr/`](../../../../docs/adr/README.md) holds the repository-wide ADRs, and placement and numbering follow [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md).

## Index

### 00 Placement

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-monitor-dimension-by-account.md) | Place budget and anomaly detection in every account, and split the monitor dimension between the management account and member accounts | Accepted |

### 01 Notification

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-notify-through-ops-notification.md) | Send budget and anomaly notifications only to one Topic in the same account, and do not use budgets as a stopping mechanism | Accepted |
