# Architecture Decision Records (deployment-identity)

Design decisions that apply only to the `deployment-identity` use case. Repository-wide ADRs live in [`docs/adr/`](../../../../docs/adr/README.md), and placement and numbering follow [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md).

## Index

### 00 Placement

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-ci-roles-in-management-account.md) | Place CI roles that can change IAM in the management account | Accepted |
| [0002](0002-account-prerequisite-service-linked-roles.md) | Create the service-linked roles that workload root use cases presuppose in the identity root first | Accepted |
| [0003](0003-service-ci-roles.md) | Hand off the service platform repository's CI roles and boundaries in the dev, stg and prd identity roots | Accepted |

### 01 Trust conditions

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-trust-by-immutable-environment-subject.md) | Limit trust conditions to an immutable-format environment sub and the repository and owner IDs | Accepted |

### 02 Permissions

| ID | Title | Status |
| --- | --- | --- |
| [0201](0201-enumerated-permissions.md) | Grant CI role permissions as an enumeration of Actions derived from the APIs the Provider calls | Accepted |
