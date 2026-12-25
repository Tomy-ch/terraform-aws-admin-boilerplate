# dns-zone runbook

## 1. Overview

This runbook places a public Hosted Zone per environment under the registered domain ([`usecases/dns-zone/README.md`](../../usecases/dns-zone/README.md)). CI creates the zones, the query logs, the DNSSEC keys and signing, and the prd delegation records by applying each account's workload root. People perform what Terraform does not own: registering the domain and configuring the registrar, copying values across accounts (the child zones' name servers and DS), and the KSK rotation.

| Performed by | Responsibility |
| --- | --- |
| The domain registrar's account holder | Registering the domain; registering the NS and DS at the registrar |
| Repository administrator | The Pull Requests that write env values, and the checks after apply |

Prerequisites:

- The workload root of each environment's account can call `dns-zone` (the dev, stg and prd workload roots exist but do not call `dns-zone`; the wiring for dev, stg and prd is #814)
- The same account has, in us-east-1, the Topic that receives the DNSSEC alarm notifications (#421)
- The make entry points in this runbook take the profile of the account that holds the zone (`PROFILE`), the env's name (`ENV`), and the zone's name (`ZONE`; `<apex_domain>` for prd, `<env>.<apex_domain>` otherwise), and read the region from the provider region of the workload root of `ENV` (`env/<ENV>`)

## 2. State after setup

- The prd account has the apex zone (`<apex_domain>`), and the registrar's NS and DS point to that zone
- The dev and stg accounts each have a `<env>.<apex_domain>` zone, and the prd zone holds their NS and DS as delegation records
- Every zone is signed with DNSSEC and sends query logs to a Log Group in us-east-1

## 3. Procedure

Keep the order. Do not write NS into the parent before creating the child zone. Add DS only after that zone's signing has become active.

### 3.1 Register the domain

Register `apex_domain` at a registrar. Registration happens outside Terraform, and the user chooses the registrar.

### 3.2 Create the dev and stg zones

Write `apex_domain` in the dev and stg env values, set `delegations` to an empty map, and apply. After the apply, run the following entry point in each account and note the output. The entry point reads the zone's NS and the DS of the single `ACTIVE` KSK with signing in `SIGNING`, and prints them in the form to write into prd's `delegations`. It checks the NS and DS against the same shape as the `delegations` validation. If signing is not yet `SIGNING`, it omits `ds_record` and prints the reason. If the DS contains 12 consecutive digits, the account-ID masking would corrupt the value, so it stops without printing anything; in that case, print again with `IDS=1` (this output does not mask 12-digit numbers, including in aws error messages)

```sh
make setup-dns-zone-delegation-values PROFILE=<dev のアカウントの profile> ENV=dev ZONE=dev.<apex_domain>
make setup-dns-zone-delegation-values PROFILE=<stg のアカウントの profile> ENV=stg ZONE=stg.<apex_domain>
```

### 3.3 Create the prd zone and delegate dev and stg

Write `apex_domain` and, as `delegations`, the values the entry point printed in 3.2 into the prd env values, and apply.

```hcl
delegations = {
  dev = {
    name_servers = ["ns-...", "ns-...", "ns-...", "ns-..."]
    ds_record    = "<key tag> 13 2 <digest>"
  }
  stg = {
    name_servers = ["ns-...", "ns-...", "ns-...", "ns-..."]
    ds_record    = "<key tag> 13 2 <digest>"
  }
}
```

You may add the DS after confirming that the delegation resolves with NS alone. When the entry point of 3.2 omitted `ds_record`, rerun the entry point after signing recovers and add it.

When you recreate the dev or stg zone (a replacement through the Policy allow declaration), remove that child's NS and DS from prd's `delegations` and apply before applying the new zone. Do not leave the old NS in the parent.

### 3.4 Register the prd NS and DS at the registrar

Register the prd zone's NS as the registrar's name servers, and the KSK's DS as the registrar's DS. ★ Keep the order. A wrong order makes the name unresolvable (the Route 53 DNSSEC documentation warns about this).

- Add the DS only after the name server switch has propagated (after the TTL of the NS in the parent zone has passed). Before it propagates, the old name servers return responses not signed with the new KSK, which do not match the DS
- Do not change the name servers while a DS for another key remains at the registrar. The new zone's KSK does not match that DS

If the domain is registered in Route 53 Domains of this account, run the following entry points in order with the prd account's profile.

1. Change the registrar's name servers to the zone's NS. If the registrar has a DS that does not belong to the zone's KSK, the entry point stops without changing anything (remove the DS first with step 1 of 4). If they already match, it writes nothing

   ```sh
   make setup-dns-zone-registrar-ns PROFILE=<prd のアカウントの profile> ENV=prd ZONE=<apex_domain>
   ```

2. Wait for the switch to propagate, then add the KSK's DS to the registrar. The entry point writes only when the registrar's name servers match the zone's NS, the zone's signing is `SIGNING`, and exactly one KSK is `ACTIVE`. If a DS for the same public key exists, it writes nothing. The entry point cannot confirm propagation, so run it only after confirming that `dig +short NS <apex_domain>` in 3.5 returns the zone's NS

   ```sh
   make setup-dns-zone-registrar-ds PROFILE=<prd のアカウントの profile> ENV=prd ZONE=<apex_domain>
   ```

For other registrars, register `name_servers` from the prd apply output as the registrar's name servers, and after propagation register `ds_record` as the registrar's DS. Do both in the registrar's console; there is no entry point.

### 3.5 Verify

```sh
dig +short NS <apex_domain>
dig +short NS dev.<apex_domain>
dig +dnssec +short SOA dev.<apex_domain>
```

Confirm that the NS match the apply output and that the `+dnssec` queries carry RRSIG. Check the zone-side signing per zone with the following entry point. It passes when signing is `SIGNING`, exactly one KSK is `ACTIVE`, and its KMS key is in us-east-1, `Enabled`, `ECC_NIST_P256` and `SIGN_VERIFY`

```sh
make setup-dns-zone-signing-check PROFILE=<そのアカウントの profile> ENV=<env> ZONE=<zone の名前>
```

## 4. Recovering from a DS mismatch

When the DNSSEC alarm fires, or when a DS mismatch makes the name unresolvable, proceed in the following order (Route 53 Developer Guide "Disabling DNSSEC signing" and "Troubleshooting DNSSEC signing").

1. Remove the parent's DS (for the apex, at the registrar; for dev and stg, delete `ds_record` in prd's `delegations` and apply)
2. Wait for the DS TTL (300 seconds; for the registrar's DS, the registrar's TTL)
3. If the KSK status is `ACTION_NEEDED`, confirm that the key is enabled and the Key Policy has not changed, and re-activate the KSK with the following entry point. The entry point writes, after taking the project name as input, only when there is exactly one KSK, it is `ACTION_NEEDED`, and the KMS key meets the requirements of 3.5. The entry point does not check the Key Policy, so first confirm with plan that there is no difference

   ```sh
   make setup-dns-zone-ksk-activate PROFILE=<そのアカウントの profile> ENV=<env> ZONE=<zone の名前>
   ```

4. After confirming with 3.5 that signing has recovered, copy the DS again

This use case has no zone with DNSSEC removed. Removing signing itself is a change to the contract.

## 5. Rotating the KSK

Route 53 does not rotate the KSK automatically. Add a new KSK, copy the parent's DS to the new KSK's value, wait for the old DS's TTL, and then remove the old KSK. Adding a KSK requires a change to this use case's contract.
