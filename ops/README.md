# ops

The place for declarations of AWS operations outside Terraform's declarations ([ADR-0606](../docs/adr/0606-out-of-band-aws-operations.md)).
The mechanism itself (the operations mechanism `ops-migrate`) is in [`scripts/aws/ops-migrate`](../scripts/aws/ops-migrate/).

| path | Contents |
| --- | --- |
| `control.json` | The control file. The sequence of rules matched against the argv the mechanism generates |

**The meaning and shape of the rules are not written here.** The match order, actions, items, and `match` elements are owned by ADR-0606 decisions 9 and 10, and the built-in denials that the control file cannot override by decision 11 of the same.

The check for the control file is `make ops-migrate-check`. What it fails is owned by the `ops-migrate` row of [`scripts/README.md`](../scripts/README.md) and by the rows for decisions 9 and 10 in the "Verification" section of ADR-0606.
