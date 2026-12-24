# ADR-0203: Public settings are typed and finite; Raw JSON and untyped settings are prohibited

- Status: Accepted
- Date: 2026-09-15
- Scope: repository-wide
- Related: ADR-0101, ADR-0201, ADR-0204, ADR-0301, ADR-0401

## Context

Terraform's type system allows `any` and `map(any)`, so a public interface can accept arbitrary structures without being typed. Likewise, IAM policies and resource policies can be accepted as JSON strings.

Allowing these has the following consequences.

- The contract becomes unclear (what can be passed cannot be read from the code)
- Validation becomes hard (the structure is not fixed, so semantic checks are not possible)
- Breaking changes cannot be detected (no schema diff can be obtained)
- The internal structure of Provider resources is effectively exposed (ADR-0201 does not hold)
- Least privilege cannot be guaranteed (any policy can be injected; ADR-0301 does not hold)
- The precision of static analysis drops
- Generative tools more easily generate attributes that do not exist or wrong structures

The decision to "skip typing" is cheap at implementation time, but disables every means of guarantee at once from then on.

## Decision

### Principles

1. Public variables are defined as finite, explicit contracts in Terraform's type system.
2. Public variables do not use the following.

   - `any`
   - `map(any)` / `list(any)` / `set(any)`
   - `any` as an attribute of an object type
   - A `map(string)` that defines no structure, where the keys effectively work as setting names

3. Do not provide variables of the following form.

   ```hcl
   extra_config       = {}
   resource_overrides = {}
   additional_settings = {}
   ```

   These also fall under ADR-0204 (the prohibition of Generic Escape Hatches).

4. Do not provide an interface that accepts arbitrary JSON written by the user. IAM policies, resource policies, bucket policies and the like are generated inside the boilerplate (ADR-0301).

### Order of type choice

5. The input representation is chosen in the following order of priority. The lower it is, the more its adoption is avoided.

   1. enum (a `string` whose allowed values are enumerated by `validation`)
   2. `bool`
   3. primitive (`string` / `number`)
   4. typed object
   5. typed list / typed set
   6. generic map (the keys are user-defined identifiers, and the values are typed objects)
   7. raw JSON

6. Priority 6 (generic map) is allowed only when the keys are user-defined logical names (for example, service names) and the values are fully typed objects. A map whose keys work as setting names is not allowed.
7. Priority 7 (raw JSON) is limited to cases that meet the exception clause (decision 12).

### Discipline of type definitions

8. Object types use `optional()` to make optional attributes explicit, and place default values on the type definition side.
9. When `null` is treated as a meaningful value, its meaning (one of: unspecified, disabled, or deferring to the AWS-side default) is written in the variable's description. Do not create a `null` with more than one meaning.
10. An input that can be expressed as a finite set is not left as a plain `string`; it is given `validation` as an enum.
11. `validation` is limited to type constraints. Security invariants do not rely on `validation` alone, and are also verified by Policy Tests (ADR-0401).

### Exceptions

12. An exception is considered only when an external API has JSON as a first-class interface and converting it into a meaningful type on the boilerplate side is extremely difficult.
13. When an exception is adopted, the following are recorded in an ADR (as a rule, a use-case ADR).

    - The input concerned, and the concrete reason typing it is difficult
    - The range of structures accepted, and how it is verified
    - The means of maintaining least privilege and security invariants
    - The conditions for revisiting

14. An exception is limited to that input and does not spread to other inputs. Do not relax the typing of other inputs because an exception exists.

## Alternatives considered

### Option A: Allow `map(any)` and raw JSON, and explain the expected structure in documentation

Easy to implement, and easy to follow Provider changes. But the contract exists only in documentation, and neither machine verification nor schema diff detection is possible. The breaking-change judgment of ADR-0202 does not work.

### Option B: Typed as the principle, with JSON input alongside "for advanced users"

Natural as a gradual migration, but once the JSON path becomes the default way of use, neither least privilege nor Contract Tests can be guaranteed. It creates a state where the guarantee scope differs per user.

### Option C: Accept JSON input and validate it inside the boilerplate

Structural checks are possible, but the check becomes string parsing at Terraform run time, and no contract as a type is obtained. Editor completion, static analysis and schema snapshots all stop working.

### Evaluation

| Axis | Option A: allow untyped | Option B: alongside | Option C: JSON + run-time check | Adopted: typed and finite |
| --- | --- | --- | --- | --- |
| Type Safety | Low | Low | Medium | High |
| Security | Low | Low | Medium | High |
| Testability | Low | Low | Medium | High |
| Contract Clarity | Low | Medium | Medium | High |
| Maintainability | Medium | Low | Medium | Medium |
| Cognitive Load | High | High | High | Low |

## What is deliberately given up

- The user passing arbitrary structures
- Supporting new Provider attributes without updating type definitions
- Reducing the cost of writing type definitions

## Guarantee scope

- Guaranteed: the structure of public variables is fixed as a type and can be detected as a schema diff
- Not guaranteed: accepting inputs that are not expressed as a type

## Verification

- Static Analysis: check that `any` does not appear in public variables. Detect variable names that contain `extra_` / `additional_` / `override`.
- Contract Test: fix the schema of public variables (name, type, optional, default) as a snapshot.
- Unit Test: verify the boundary values of `validation` (allowed and disallowed values).
- Policy Test: verify that generated artifacts (IAM policies and the like) satisfy security invariants, not only the types of the inputs.

## Consequences

- Supporting a new Provider attribute requires updating the type definition and the tests.
- Adding a public variable makes it subject to Contract Tests from that point.
- Type definitions work as documentation as they are.

## Conditions for revisiting

- When Terraform's type system changes so that constraints it cannot express today (discriminated unions, mutual exclusion constraints, and so on) become expressible
- When applications of the exception clause recur across several use cases and the principle needs revisiting
