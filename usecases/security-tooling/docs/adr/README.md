# Architecture Decision Records (security-tooling)

Design decisions that apply only to the `security-tooling` use case. Repository-wide ADRs are held by [`docs/adr/`](../../../../docs/adr/README.md), and placement and numbering follow [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md).

## Index

### 00 Placement

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-security-account-delegated-admin.md) | Hold organization detection in the security account as delegated administrator, and start as experimental | Accepted |

### 01 Organization trail and notification

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-organization-trail.md) | Place the organization trail to record management event reads and writes in all regions and send them to audit-evidence and CloudWatch Logs | Accepted |
| [0102](0102-break-glass-and-root-usage-alarms.md) | Notify break-glass, root and `sts:AssumeRoot` usage with metric filters and alarms on the organization trail's Log Group | Accepted |
| [0103](0103-guardduty-finding-notification.md) | Send GuardDuty findings to the `ops-notification` Topic from the single provider region | Accepted |
| [0104](0104-guardduty-finding-export.md) | Export GuardDuty findings from the delegated administrator's detectors in the regions in use to the log-archive vault | Accepted |

### 02 Denying operations that stop detection

| ID | Title | Status |
| --- | --- | --- |
| [0201](0201-detection-stop-denied-by-scp.md) | Deny, by SCP, the operations that stop or hide organization detection, outside the security CI apply role | Accepted |

### 03 Configuration evaluation and aggregation

| ID | Title | Status |
| --- | --- | --- |
| [0301](0301-no-organization-config-rules.md) | Do not distribute AWS Config organization rules or conformance packs | Accepted |
| [0302](0302-organization-config-aggregator.md) | Place one AWS Config organization aggregator in the provider's region and aggregate all regions | Accepted |
| [0303](0303-organization-access-analyzer.md) | Place one IAM Access Analyzer organization external access analyzer in each region in use of the delegated administrator security account | Accepted |

### 04 Detection enablement

| ID | Title | Status |
| --- | --- | --- |
| [0401](0401-inspector-scan-types-by-organizations-policy.md) | Distribute Inspector scan type enablement through an Organizations policy, and leave scan settings and findings to the delegated administrator | Accepted |
| [0402](0402-guardduty-enablement-by-organization-policy.md) | Enable GuardDuty and its protection plans in the regions in use of every account in the organization through the Organizations GuardDuty policy | Accepted |
| [0403](0403-macie-organization-configuration.md) | Enable Macie for new accounts through the delegated administrator's organization configuration in the regions in use, hold the security session by importing it, and add existing members once through an owner entry point | Accepted |
| [0404](0404-security-hub-cspm-not-managed.md) | Do not hold Security Hub CSPM standards and organization configuration in Terraform; hold only the delegated administrator designation | Accepted |

### 05 Evidence reading

| ID | Title | Status |
| --- | --- | --- |
| [0501](0501-audit-evidence-reader-role.md) | Read the evidence vault read-only from a single investigation role in the security account | Accepted |
