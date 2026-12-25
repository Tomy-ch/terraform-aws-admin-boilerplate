# Architecture Decision Records (image-registry)

Design decisions that apply only to the `image-registry` use case. The repository-wide ADRs are held by [`docs/adr/`](../../../../docs/adr/README.md), and placement and numbering follow [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md).

## Index

### 00 Placement

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-workload-root-in-each-environment-account.md) | Place repositories in the workload root of each environment account, and do not push or pull across accounts | Accepted |

### 01 Triggering side

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-publisher-trust.md) | Limit the push role's trust condition to the triggering side's immutable-form environment sub and IDs | Accepted |
| [0102](0102-publish-permission-vocabulary.md) | Fix the push role's permissions to the vocabulary of push and reading scan results | Accepted |

### 02 Image protection

| ID | Title | Status |
| --- | --- | --- |
| [0201](0201-customer-managed-key.md) | Encrypt repositories with one CMK per account | Accepted |
| [0202](0202-repository-write-deny.md) | The repository policy has no Allow, and denies writes by anyone other than the push role and the deletion of images | Accepted |
| [0203](0203-count-based-lifecycle.md) | Lifecycle expires tagged images by count only, and a reduction of the count is an irreversible change | Accepted |

### 03 Scanning

| ID | Title | Status |
| --- | --- | --- |
| [0301](0301-registry-scanning-owned-by-account-baseline.md) | Hold no registry scanning configuration, and place only per-repository scan on push | Accepted |
