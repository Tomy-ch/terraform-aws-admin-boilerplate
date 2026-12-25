# ADR-0207: Decide setting values on the grounds of official best practices, and do not expose them to users

- Status: Accepted
- Date: 2026-09-15
- Scope: repository-wide
- Related: ADR-0201, ADR-0202, ADR-0203, ADR-0206, ADR-0301, ADR-0401

## Context

There are two directions for deciding setting values.

1. Expose them to users as choices and leave the judgment to them
2. Decide them on the boilerplate's side and do not expose them

If (1) is the default, public variables keep growing. But many setting values have a clear recommendation on the AWS or Terraform side, and there is in fact no room for the user to judge. TLS policy, enabling encryption and public access block are examples. Exposing these is closer to "providing a path to misconfiguration" than to "letting the user judge".

On the other hand, using the Terraform Provider's default values as they are is not the same as following official best practices. Provider defaults are sometimes decided for the following reasons.

- Maintaining backward compatibility
- Reflecting the AWS API's default
- Maintaining historical behavior
- Omitting optional fields

So the choice "do not set it explicitly" does not mean "the recommended value was adopted".

Also, official recommendations are not fixed. Recommended configurations change with updates to AWS services, the Provider and official implementations. The design must let the boilerplate absorb this change internally.

## Decision

### Basic policy

1. As a rule, setting values follow the best practices recommended in official documentation and official implementations.

   > Prefer official best-practice defaults over user configurability.

2. The definition of "official" follows ADR-0206 decision 3.

### Order of priority for decisions

3. Setting values are decided in the following order.

   1. AWS's explicit official recommended values and best practices
   2. Official design guidance such as the AWS Well-Architected Framework and the AWS Security Reference Architecture, and the security standards of AWS Security Hub (AWS Foundational Security Best Practices, CIS AWS Foundations Benchmark). Where they disagree with 1, follow 1
   3. The latest implementation of AWS's official Terraform modules
   4. The official documentation of HashiCorp / the Terraform AWS Provider
   5. Official security guides specific to an AWS service
   6. Own judgment, only when no clear official recommendation exists

4. When own judgment (priority 6) is adopted, record the reason in the design record or ADR of the use case concerned.

### Handling Provider defaults

5. Do not depend unconditionally on Provider defaults. Values the boilerplate wants to guarantee are set explicitly, even when they match the Provider default.
6. The targets of explicit setting are at least the following.

   - Settings involved in security invariants
   - Settings involved in reliability invariants
   - Settings that may change with a Provider major version update

### Criteria for exposure

7. Values uniquely determined by official recommendations are not exposed to users. They are fixed inside the boilerplate. Examples of targets are the following.

   - TLS policy
   - Encryption enabled / disabled
   - public access block
   - Log encryption
   - Requiring secure transport

8. As a rule, only inputs that belong to the user's own requirements are exposed to users.

   - workload size
   - business requirement
   - availability requirement
   - retention requirement
   - scaling requirement
   - Domain-specific settings (domain names, identifiers, and so on)

9. That is, what users are made to input is "the user's own requirements", not "the correct way to configure infrastructure".
10. Before adding a new variable or setting value, confirm the following.

    1. Does an AWS official recommended value exist?
    2. What is the reason it cannot be fixed to the official recommended value?
    3. Is this value really the user's own requirement?
    4. Is it not trying to expose a Provider resource's parameter as it is?
    5. Can it not be closed into a finite type such as an enum?
    6. Can the boilerplate side not decide a safe default?
    7. Does a user's misconfiguration not break a security / reliability invariant?
    8. Can this setting be verified by a Contract Test or Policy Test?
    9. If the official recommendation changes in the future, can the boilerplate follow it internally?

### Deviating from the recommendation

11. A configuration that deviates from an official recommendation is not adopted implicitly. Record the following in the ADR of the use case concerned.

    - Which official recommendation it deviates from
    - Why it needs to deviate
    - Which use case constraint it comes from
    - The impact on security / availability / cost
    - Alternatives
    - Conditions for revisiting

    When a general module (ADR-0102 decision 15) has a configuration that deviates from an official recommendation, every use case that uses that module inherits the deviation, so record the same items in that module's `README.md`. If the deviation comes from a use case constraint, also record it in that use case's ADR, and the module's record refers there.

### Relation to cost

12. Official best practices are not always the lowest cost. Treat the following separately.

    | Category | Handling |
    | --- | --- |
    | Security / Reliability invariant | Maintain as a rule |
    | Performance recommendation | Judge per use case |
    | Cost optimization | Judge according to the use case's SLO and scale |

13. For Multi-AZ, NAT Gateway, backup retention, cross-region replication, enhanced monitoring, log retention and the like, decide adoption according to the target use case's requirements after understanding the official recommendation.
14. When dropping a recommended configuration for cost reasons, decide by stating explicitly "which guarantee is being dropped", not "drop it because it is expensive".

### Versioning

15. When deciding a setting value, keep the following as a record inside the boilerplate (it may be combined into the same record as ADR-0206 decision 8).

    - The official documentation consulted
    - The version of the official implementation consulted
    - The AWS Provider version
    - The time of the judgment
    - The recommended settings adopted

16. Do not expose the consulted version itself as a public contract to users.
17. A change of default value that follows a change in official recommendations is not a breaking change as long as it does not change the public contract (ADR-0202 decision 5). However, if applying it involves resource replacement, follow ADR-0202 decision 8.

### Log retention

18. A CloudWatch Logs Log Group states its retention in days explicitly and does not choose unlimited. The number of days is decided by the use case's requirements (decision 13). This is because in a plan, a Log Group that does not write retention and a Log Group that states unlimited explicitly look like the same value (`0`) and cannot be told apart.

## Alternatives considered

### Option A: Expose setting values to users as much as possible

The user's scope of control is maximized, but public variables increase and paths to misconfiguration increase. It is not consistent with ADR-0101 and ADR-0201.

### Option B: Leave it to Provider defaults (do not set explicitly)

The least code. But behavior may change for the Provider's reasons, so reproducibility and security invariants cannot be guaranteed. "Not set" and "chose the recommended value" can no longer be told apart.

### Option C: Set safe defaults while making every item overridable

Easy to migrate, but the guarantee is lost once the override path becomes the default form of use (the same outcome as ADR-0101 Option B and ADR-0204).

### Evaluation

| Axis | Option A: expose all | Option B: Provider default | Option C: default + overridable | Adopted: fixed internally |
| --- | --- | --- | --- | --- |
| Security | Low | Medium (indeterminate) | Low | High |
| Reproducibility | Medium | Low | Medium | High |
| Contract Clarity | Low | Low | Medium | High |
| Cognitive Load | High | Low | High | Low |
| Upgradeability | Low | Low | Low | High (absorbed internally) |
| Testability | Low | Medium | Low | High |

## What is deliberately given up

- Users being able to override recommended values
- The option of leaving the judgment of setting values to users
- The reduction in implementation volume from leaving things to Provider defaults

## Guarantee scope

- Guaranteed: setting values that are not exposed are decided on recorded grounds
- Not guaranteed: setting values individually optimized per user

## Verification

- Policy Test: verify that settings involved in security / reliability invariants are set explicitly to the expected values (detect implicit dependence on Provider defaults).
- Contract Test: fix the number and content of public variables as a snapshot, so that the exposure of "values uniquely determined by the recommendation" can be detected.
- Unit Test: verify the configuration derived from default values at the plan level.
- Static Analysis: check that each use case has a record of the grounds for its setting values.
- Policy Test (`plan.log_group`, `PLAN-LOGS-01`): the retention in days of every Log Group is a number of 1 or more (decision 18)

## Consequences

- Adding a public variable requires passing the confirmation of decision 10.
- Updates to official recommendations are reflected as default changes inside the boilerplate.
- Users' inputs take a form close to a declaration of requirements.

## Conditions for revisiting

- When, for a value judged to be uniquely determined by official recommendations, the requirements diverge between use cases
- When changes in official recommendations make default changes frequently involve resource replacement
