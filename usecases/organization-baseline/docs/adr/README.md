# Architecture Decision Records (organization-baseline)

Design decisions that apply only to the `organization-baseline` use case. [`docs/adr/`](../../../../docs/adr/README.md) holds the repository-wide ADRs, and placement and numbering follow [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md).

## Index

### 00 Placement

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-governance-in-management-identity-root.md) | Place governance in the management account's identity root, and do not delegate Identity Center or centralized root management | Accepted |

### 01 Organization structure and policies

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-organizational-units-and-policies.md) | Fix internally the OU tree and the content and attachment targets of SCPs, RCPs, declarative policies and enablement policies | Accepted |
| [0102](0102-ec2-account-status-report.md) | Place the EC2 account status report output in a dedicated Bucket and key, and start it with a dedicated role | Accepted |

### 02 Human access

| ID | Title | Status |
| --- | --- | --- |
| [0201](0201-break-glass.md) | Hold break-glass as IAM users and a role in the management account | Accepted |
| [0202](0202-member-break-glass-via-stacksets.md) | Distribute the member accounts' break-glass role with a service-managed StackSet | Accepted |
| [0203](0203-member-bootstrap-read-role.md) | Use a read role distributed by a StackSet for the plan of member account bootstrap | Accepted |
| [0204](0204-identity-center-permission-sets.md) | Hold IAM Identity Center permission sets as a closed list, and assign them by USER to the management account and by GROUP to members | Accepted |
