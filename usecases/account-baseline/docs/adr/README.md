# Architecture Decision Records (account-baseline)

Design decisions that apply only to the `account-baseline` use case. [`docs/adr/`](../../../../docs/adr/README.md) holds the repository-wide ADRs, and placement and numbering follow [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md).

## Index

### 00 Placement

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-workload-root-in-every-account.md) | Call from the workload root of every account, hold only the safe-side settings that can be placed only once per account or region, and start as experimental | Accepted |

### 01 How settings are placed

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-default-regions-per-partition.md) | Place per-region settings in the set of repository-wide/ADR-0209, and stop the plan when an enabled region is outside the set | Accepted |
| [0102](0102-config-recorder-in-every-account.md) | Record AWS Config in the regions in use of every account, and deliver to log-archive | Accepted |
| [0103](0103-service-linked-roles-by-arn-reference.md) | This use case holds only the service-linked role that AWS Config recording needs | Accepted |
| [0104](0104-registry-scanning-in-member-used-regions.md) | Place the ECR registry scanning configuration in the regions in use outside the management account, with ENHANCED, continuous scanning and all repositories | Accepted |
| [0105](0105-no-default-vpc.md) | Delete the default VPC in every region enabled by default in the six accounts, and stop the plan if one exists | Accepted |

### 02 Organization denials

| ID | Title | Status |
| --- | --- | --- |
| [0201](0201-baseline-settings-changed-only-by-ci-apply.md) | Do not let anyone outside the CI apply role stop the account-level safe-side settings, and let no one enable opt-in regions | Accepted |
