# ADR-0301: Hold no registry scanning configuration, and place only per-repository scan on push

- Status: Accepted
- Date: 2026-11-19
- Scope: image-registry
- Related: repository-wide/ADR-0102, repository-wide/ADR-0207, repository-wide/ADR-0401, repository-wide/ADR-0402

## Context

Security Hub ECR.1 requires scanning on push or continuous scanning, and Inspector.2 (FSBP) requires Inspector's ECR scanning (ENHANCED). AWS recommends placing the scanning configuration per private registry, and has announced the deprecation of the per-repository `PutImageScanningConfiguration`. The registry scanning configuration is one per account x region. Two declarations overwrite each other, and destroy returns it to BASIC (no rules). Activating Inspector's ECR scanning also rewrites the same configuration to ENHANCED (Amazon Inspector User Guide "Activating a scan type"). If a root holds a configuration that is one per account, it and the `account-baseline` declaration overwrite the same configuration. Trivy (AVD-AWS-0030) and Checkov (CKV_AWS_163) look only at the per-repository `scan_on_push`.

## Decision

1. This use case holds no registry scanning configuration. A configuration that can exist only once per account or region is held by `account-baseline` (repository-wide/ADR-0102 (use-case-centric-scope) decision 16).
2. Place the per-repository `scan_on_push = true`. It satisfies the tools' requirement with a value, and is not a suppression.
3. This use case does not use create on push, pull through cache or replication.
4. This use case does not hold the activation of Inspector (the scan types and regions are in security-tooling/ADR-0401, and the policy that distributes enabled / disabled is in `organization-baseline`).

## Alternatives considered

### Option A: This use case holds the registry scanning configuration

The configuration that is one per account gets two owners together with `account-baseline`, and they overwrite each other. The writer also overlaps with the activation of Inspector.

### Option B: `security-tooling` holds it

`security-tooling` holds the organization-side detection in the delegated administrator account. The registry scanning configuration is a per-account configuration.

The comparison of configuration values (BASIC, `SCAN_ON_PUSH`, filter) is held by the ADR of the side that holds the configuration.

## Guarantee scope

- Guaranteed: the per-repository `scan_on_push` is `true`. This use case does not write the registry scanning configuration
- Not guaranteed: that this use case's repositories are continuously scanned (it depends on the registry scanning configuration and the activation of Inspector). How the per-repository `scan_on_push` is treated under ENHANCED

## Verification

- Layer check (`LY401` of `make layer-check`): the owner of `aws_ecr_registry_scanning_configuration` in the declaration `singletons` is `account-baseline`, and placing it under this use case fails
- Security: Trivy AVD-AWS-0030, Checkov CKV_AWS_163

## Consequences

Whether this use case's repositories are continuously scanned depends on the registry scanning configuration.

## Conditions for revisiting

- When AWS discontinues the per-repository scanning configuration (remove decision 2)
