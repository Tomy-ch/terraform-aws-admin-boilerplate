# ADR-0206: Use official implementations as reference implementations (Knowledge Source)

- Status: Accepted
- Date: 2026-09-15
- Scope: repository-wide
- Related: ADR-0201, ADR-0203, ADR-0205, ADR-0207, ADR-0301

## Context

Not adopting external modules as runtime dependencies (ADR-0205) does not mean discarding the knowledge external modules have accumulated.

Official modules and official documentation contain information an in-house implementation cannot easily obtain.

- Constraints on the AWS API side (creation order, replacement conditions on update, attributes that cannot be specified together)
- Provider-specific constraints and the handling of lifecycle
- Edge cases, and known workarounds for them
- Defaults and recommendations for security-related settings
- How to handle version differences

Implementing without researching these ends up rediscovering known problems. In particular, for settings on IAM, encryption and network boundaries, an error directly becomes a breach of a security invariant.

On the other hand, copying an official module as it is lets the generality that ADR-0205 was meant to avoid flow in as code. Official modules target diverse users, so they have more freedom than this repository.

## Decision

### Basic policy

1. Use external official implementations as a Knowledge Source / Reference Implementation, not as a dependency.

   > Do not use it as a Dependency. Use it as a Knowledge Source / Reference Implementation.

2. When starting to implement an AWS resource, as a rule, check the latest official implementation as of the start.

### Definition of "official"

3. "Official" in this ADR means the following.

   1. Terraform Registry modules whose publisher is AWS or HashiCorp
   2. AWS official documentation (a service's User Guide, API Reference, Security Guide, Best Practices)
   3. Official design guidance, including the AWS Well-Architected Framework and the AWS Security Reference Architecture (AWS Prescriptive Guidance)
   4. The official documentation and source of the Terraform AWS Provider
   5. Security advisories / bulletins that AWS or HashiCorp publishes
   6. The security standards AWS Security Hub provides (AWS Foundational Security Best Practices, CIS AWS Foundations Benchmark) and the documentation of their controls. The body of the CIS Benchmark is a third-party document, but Security Hub implements it as a standard and AWS documents it, so it is treated as official through that path

4. Anything else (community modules, blogs, third-party explanations) may be consulted, but is not adopted alone as the grounds for a decision.

### What to consult

5. When consulting, check at least the following.

   - Resource configuration and dependencies
   - AWS Provider-specific constraints
   - Default values, and their grounds
   - Lifecycle settings (`create_before_destroy`, `ignore_changes`, and so on) and their reasons
   - IAM configuration
   - Validation
   - Edge cases
   - Conditions required for optional resources
   - Constraints in the AWS API
   - Handling of version differences
   - Security-related settings
   - Findings when checked against the AWS Well-Architected Security Pillar and the controls of the Security Hub standards (AWS Foundational Security Best Practices, CIS AWS Foundations Benchmark)

### Intake procedure

6. The following procedure is the baseline. Copying is not the goal.

   1. Read the official implementation
   2. Extract the needed knowledge
   3. Limit it to the target use case (ADR-0102)
   4. Cut unneeded freedom (ADR-0101, ADR-0203)
   5. Restructure it into the boilerplate's own contract (ADR-0201)

7. Record the findings adopted and the findings deliberately not adopted (with the reasons). A record that only says "consulted" is insufficient.

### Records

8. The reference record is kept in `usecases/<use-case>/README.md` for a use case, and in the module's README for a general module (`modules/`). The record items are the following.

   - The official documentation or module consulted, and its version / date
   - The AWS Provider version at the time of consultation
   - The settings adopted and their grounds
   - The settings not adopted, and their reasons
   - Among the Security Hub controls checked against, those not followed, and their reasons (not following is recorded as a deviation under ADR-0207 decision 11)

9. As a rule, do not leave the reference source as a code comment. Code comments are written only to explain why a value is non-obvious. The list of reference sources is separated from the code, which localizes staleness.
10. Do not expose the version of the official implementation consulted as a public contract to users (as with ADR-0207 decision 7). It is treated as the grounds for an implementation decision inside the boilerplate.

### Following upstream

11. Updates to official implementations are not followed automatically (automatic following amounts to a runtime dependency).
12. Following is done on the following triggers.

    - When a security advisory is published (review the use cases that use the service concerned)
    - On a major version update of the AWS Provider
    - Periodic review (per target use case, at least once a year)

13. When a follow-up review results in changing a setting, follow ADR-0207 (deciding default values). When nothing changes, still record the judgment and its time.

## Alternatives considered

### Option A: Do not consult official implementations (fully in-house implementation)

External influence is fully excluded, but AWS API constraints and edge cases are discovered only through the implementer's experience. The risk of overlooking security-related settings is high.

### Option B: Vendor official implementations and modify only the needed parts

Knowledge is taken in to the fullest, but generality flows in as code, and the obligation to follow upstream differences remains. This falls under ADR-0205 decision 4.

### Option C: Continuously monitor updates to official implementations and take in differences automatically

Missed follow-ups decrease, but in effect it carries the same following cost as a runtime dependency. Also, intake decisions become mechanical, and the chance to apply ADR-0101's priority (cut freedom) is lost.

### Evaluation

| Axis | Option A: do not consult | Option B: vendoring | Option C: automatic following | Adopted: use as reference implementation |
| --- | --- | --- | --- | --- |
| Security | Low (risk of overlooking) | Medium | Medium | High |
| Scope Control | High | Low | Low | High |
| Maintainability | Medium | Low | Low | Medium |
| Contract Clarity | Medium | Low | Low | High |
| Reproducibility | Medium | Medium | Low (varies with external changes) | High |
| Implementation cost | High | Low | Medium | Medium |

## What is deliberately given up

- Taking in updates to official implementations automatically
- Coverage equivalent to official modules
- Tracing the correspondence between reference sources and the boilerplate implementation in the code

## Guarantee scope

- Guaranteed: the official implementation was checked at the start of implementation, and the grounds for adoption and rejection are recorded
- Not guaranteed: continuous agreement with the latest state of the official implementation

## Verification

- Static Analysis (`make ref-record-lint`): check that the README of each use case and each general module (`modules/`) has exactly one "Official implementation reference" section, and that the section has a reference date (`Reference date:`) readable as a date, the AWS Provider version, one or more adopted findings (`Adopted findings:`), and one or more findings not adopted with their reasons (`Findings not adopted and reasons:`). The AWS Provider version consulted at the start is checked excluding the follow-up review lines. If follow-up review lines (`Follow-up review:`, decisions 12 and 13) exist, check that each line is placed at the end of the section separated by a blank line, and has a date on or after the reference date, a trigger, a scope, the Provider version read, the number of items and the count per verdict, and that the total of the counts, including unjudged, matches the number of items. The content of the record and its agreement with the official implementation are not checked; the review below owns them.
- Review: items 12 and 13 of ADR-0101 decision 8's checklist (was the latest official implementation checked; what was adopted and what was discarded) are mandatory items of implementation review.
- Policy Test: the security-related settings adopted from the reference are verified by machine as invariants (ADR-0301, ADR-0401).

## Consequences

- A research phase occurs before implementation starts.
- Updating the reference record becomes the work unit of periodic review.
- Responding to security advisories is made explicit as a review trigger.

## Conditions for revisiting

- When handling services whose official recommendations change faster than the periodic review cycle can follow
- When security advisories become so frequent that trigger-based review cannot process them
- When Security Hub provides a new version of the CIS AWS Foundations Benchmark as a standard, or retires the standard (revise the version checked against)
