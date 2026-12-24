# Architecture Decision Records (dns-zone)

Design decisions that apply only to the `dns-zone` use case. Repository-wide ADRs are held by [`docs/adr/`](../../../../docs/adr/README.md), and placement and numbering follow [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md).

## Index

### 00 Placement

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-one-zone-per-environment-account.md) | Place one public zone in each environment's account, with prd as the apex | Accepted |

### 01 Delegation and records

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-delegation-values-passed-by-input.md) | Receive the delegation NS and DS values as input, and let only the prd apply write them | Accepted |
| [0102](0102-records-written-by-target-owner.md) | The use case that owns a record's target writes the record | Accepted |

### 02 Zone protection

| ID | Title | Status |
| --- | --- | --- |
| [0201](0201-zone-replacement-and-deletion-stopped.md) | Stop zone replacement and deletion, and fix force_destroy and accelerated recovery to false | Accepted |

### 03 Observation and signing in us-east-1

| ID | Title | Status |
| --- | --- | --- |
| [0301](0301-query-logging-in-us-east-1.md) | Send public DNS query logs to a Log Group in us-east-1 encrypted with this use case's key | Accepted |
| [0302](0302-dnssec-with-own-key.md) | Enable DNSSEC with this use case's asymmetric key, and place two alarms | Accepted |
| [0303](0303-us-east-1-by-region-argument.md) | Place us-east-1 resources with the resource's region argument, not a provider alias | Accepted |
