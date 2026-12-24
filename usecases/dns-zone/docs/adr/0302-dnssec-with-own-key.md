# ADR-0302: Enable DNSSEC with this use case's asymmetric key, and place two alarms

- Status: Accepted
- Date: 2026-11-20
- Scope: dns-zone
- Related: repository-wide/ADR-0301, repository-wide/ADR-0207, dns-zone/ADR-0101, dns-zone/ADR-0201, dns-zone/ADR-0303

## Context

In addition to matching the parent's NS to the zone's name servers, AWS recommends DNSSEC as an additional defense against dangling delegation (Route 53 Developer Guide "Protecting against dangling delegation records"). A Route 53 KSK requires an `ECC_NIST_P256` signing key in us-east-1, whose Key Policy allows `dnssec-route53.amazonaws.com` `DescribeKey`, `GetPublicKey` and `Sign`, and `CreateGrant` conditioned on `kms:GrantIsForAWSResource` (same, "Working with customer managed keys for DNSSEC"). AWS strongly recommends alarms that detect signing failures (same, "Configuring DNSSEC signing"). Those metrics are emitted only in us-east-1. `modules/kms` creates only symmetric encryption keys.

## Decision

1. Enable DNSSEC signing for the zone. The KSK is `ACTIVE`, and signing is `SIGNING`.
2. `internal/dnssec-key` holds the KSK's key. It is in us-east-1, `ECC_NIST_P256` and `SIGN_VERIFY`, single-region, with a 30-day deletion grace. An asymmetric key cannot have automatic rotation, so set `enable_key_rotation = false`, and KSK rotation is a human procedure.
3. The Key Policy consists of the delegation of management to the account root (which excludes cryptographic operations and `kms:CreateGrant`; repository-wide/ADR-0301 (least-privilege-policy) decision 12) and two statements to `dnssec-route53.amazonaws.com`. Those two statements limit the requester with `aws:SourceAccount` and do not set `aws:SourceArn`. If the zone ARN is referenced, the document is not decided in the plan that creates the zone, and the Policy applied to CI's real plan rejects it as an unreadable document (`PLAN-KMS-09`). The pattern `arn:aws:route53:::hostedzone/*` has no account and is not narrower than `aws:SourceAccount` (repository-wide/ADR-0301 (least-privilege-policy) decision 11). Not distinguishing other zones in the same account is placed under "What is deliberately given up".
4. Place alarms in us-east-1 on the two metrics (`DNSSECInternalFailure` and `DNSSECKeySigningKeysNeedingAction`). The notification target is a Topic in us-east-1 in the same account (input `notify_topic_arn`). Whether a CloudWatch alarm action accepts a Topic in another region is not confirmed, so it is limited to the same region (#421).
5. The child zone's DS is copied into the prd `delegations` after the child zone's signing becomes active. A human registers the apex DS with the registrar. When disabling DNSSEC, remove the parent's DS first, wait for the DS TTL, then disable signing, then disable the KSK (same, "Disabling DNSSEC signing").

## Alternatives considered

### Option A: Hold no DNSSEC

It does not hold the configuration AWS recommends as an additional defense. The defense against subdomain takeover is reduced to stopping replacement and the NS copy procedure.

### Option B: Add asymmetric keys to `modules/kms`

The key type becomes an input that changes the key's structure and the shape of the Key Policy, which amounts to a switch (repository-wide/ADR-0102 (use-case-centric-scope) decision 15).

### Option C: Allow `kms:*` to the account root as in the Provider's example

It puts cryptographic operations on the IAM delegation (repository-wide/ADR-0301 decision 12).

### Option D: Place no alarms

Nobody notices that signing has stopped, or that the KSK can no longer use the key. After the DS is registered, this becomes a stop of name resolution.

## What is deliberately given up

- Distinguishing use of this key by the KSK of another zone in the same account.
- Automatic KSK rotation.
- Wiring into an environment that has no Topic in us-east-1 (it cannot be wired into env until #421).

## Guarantee scope

- `internal/dnssec-key/tests/`, PLAN-DNS-03 and `plan.kms_key_policy` check the key type, region and Key Policy. `internal/zone/tests/` and PLAN-DNS-04 check the state of the KSK and signing, and the alarms' metric, region and notification target.
- That Route 53 accepts the `aws:SourceAccount` in the two Key Policy statements and can create the KSK, and that the role that creates the KSK needs no key permissions, are not confirmed. They are confirmed when an env's workload root calls this use case, by the deployment branch apply of dev and stg, which are applied before prd (repository-wide/ADR-0401 (testing-policy) decision 5).

## Verification

- `internal/dnssec-key/tests/`, `internal/zone/tests/`, `conftest/plan/dns_zone.rego` (PLAN-DNS-03 and 04), `conftest/plan/kms_key_policy.rego`

## Consequences

- After destroy, the DNSSEC key remains pending deletion (Security Hub KMS.3).
- If Security Hub's KMS.4 raises a Finding on the asymmetric key, the record under "Deviation from the official recommendation" in the README covers it.

## Conditions for revisiting

- When it is confirmed that a CloudWatch alarm accepts a Topic in another region (remove the region limit on the notification target).
- When KMS gains automatic rotation for asymmetric keys.
