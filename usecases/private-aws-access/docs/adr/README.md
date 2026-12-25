# Architecture Decision Records (private-aws-access)

Design decisions that apply only to the `private-aws-access` use case. Repository-wide ADRs are held by [`docs/adr/`](../../../../docs/adr/README.md), and placement and numbering follow [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md).

## Index

### 00 Placement

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-endpoints-in-each-environment-vpc.md) | Hold VPC Endpoints to AWS services in each environment's VPC, and start as experimental | Accepted |

### 01 Endpoint set and reach

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-endpoints-derived-from-consumer-capabilities.md) | Derive the endpoint set from the capabilities consumers use | Accepted |

### 02 Boundary and observation

| ID | Title | Status |
| --- | --- | --- |
| [0201](0201-endpoint-policy-boundary.md) | Let the endpoint policy pass only the capabilities' Actions, limited to this account's principals and resources | Accepted |
| [0202](0202-endpoint-alarm.md) | Place a PacketsDropped alarm on each interface endpoint | Accepted |
