# ADR-0201: Public interfaces express intent and do not expose the Provider schema

- Status: Accepted
- Date: 2026-09-15
- Scope: repository-wide
- Related: ADR-0101, ADR-0102, ADR-0202, ADR-0203, ADR-0207, ADR-0301

## Context

Designing a module interface to map to the arguments of AWS Provider resources effectively republishes the Provider's schema. For example, the following shape is equivalent to handing the schema of `aws_ecs_service` straight to the user.

```hcl
ecs_service = {
  deployment_controller      = ...
  enable_execute_command     = ...
  propagate_tags             = ...
  scheduling_strategy        = ...
  placement_constraints      = ...
  capacity_provider_strategy = ...
}
```

This shape has the following problems.

- The user cannot configure it without reading the AWS Provider documentation (no abstraction exists)
- The space of input combinations becomes equal to the Provider's schema, and cannot be tested
- Changing the internal resource layout breaks the public contract (ADR-0202 does not hold)
- Safe defaults cannot be maintained (ADR-0301 does not hold)
- When the meaning of an attribute changes for AWS's reasons, the boilerplate cannot absorb it

Likewise, taking IAM in the form `actions = ["s3:GetObject", "s3:GetObjectVersion", ...]` moves the party that guarantees least privilege to the user's side.

## Decision

### Input

1. Public variables are defined by the semantics of the use case, not by the AWS Provider schema.
2. As a rule, do not create public variables that map 1:1 to the arguments of Provider resources.
3. What the user declares is "what they want to achieve", not "which resources to create and how". The intended shape is as follows.

   ```hcl
   services = {
     api = {
       type           = "web"
       container_port = 8080
       cpu            = 512
       memory         = 1024
       desired_count  = 2
     }
   }
   ```

4. Permissions are taken by semantics, and the boilerplate derives the required IAM Actions internally.

   ```hcl
   permissions = ["read"]
   ```

   A shape that requires the user to enumerate IAM Actions is not the standard (ADR-0301).

5. From the role specified (for example, `service_type = "web"`), configuration such as ALB integration, health checks, service configuration, security groups and log delivery is derived. A shape that lines up individual enable flags is not the standard.
6. Values the official recommendation determines uniquely are not exposed at all (ADR-0207). Only inputs that belong to the user's own requirements are exposed.

### Output

7. Outputs do not export internal resources exhaustively.
8. What is exposed as an output is limited to values that fall under one of the following and whose concrete connection target can be explained.

   - An identifier needed to connect to another supported use case
   - An identifier needed to connect to a system outside the boilerplate (DNS, CI/CD, monitoring platforms, and so on)
   - A stable, logical value the user needs to refer to in operations

9. Each output is justified together with the connecting use case that needs it. Do not add one because it "would be convenient".
10. When an ARN or ID is exposed, what is exposed is "the role that identifier represents", not the internal resource layout. Naming is role-based (for example, `alb_dns_name` is allowed; naming derived from an internal address, such as `aws_lb_main_dns_name`, is not).
11. Information for debugging is not part of the public contract. Internal state is observed through Terraform state and AWS-side means of observation.
12. Adding, removing or changing the meaning of an output is treated as a change to the public contract (ADR-0202).

### Exceptions

13. An exception to this ADR is allowed only when the ADR of the use case records the exposed attribute, the reason, the alternatives and the conditions for revisiting. Do not introduce an exception implicitly.

## Alternatives considered

### Option A: Pass the Provider schema through as is (pass-through)

The implementation cost is minimal, and new Provider features are available immediately. But no abstraction exists, and none of the guarantees ADR-0101 sets out (safe defaults, testability, reduced cognitive load) holds.

### Option B: A semantic interface as the base, with partial direct settings on internal resources alongside it

Migration is easy and individual requests are easy to meet, but the direct-setting path tends to become the default way of use, and it effectively converges to Option A. It is also inconsistent with the prohibition of Generic Escape Hatches (ADR-0204).

### Option C: Expose every attribute of internal resources as outputs

The user's observability is maximized, but the internal layout is fixed into the public contract, and ADR-0202 does not hold.

### Evaluation

| Axis | Option A: pass-through | Option B: alongside | Option C: expose all outputs | Adopted: semantic contract |
| --- | --- | --- | --- | --- |
| Security | Low | Low | Medium | High |
| Testability | Low | Low | Medium | High |
| Contract Clarity | Low | Low | Medium | High |
| Cognitive Load | High | High | Medium | Low |
| Upgradeability | Low | Low | Low | High |
| Maintainability | Medium (following is easy) | Low | Low | High |

## What is deliberately given up

- Using new Provider features immediately without a configuration change
- The user adjusting internal resources directly
- Observing internal resources exhaustively through outputs

## Guarantee scope

- Guaranteed: public variables and outputs are defined by semantics independent of the AWS Provider schema
- Not guaranteed: a means of access to every feature the Provider offers

## Verification

- Contract Test: fix the schema of public variables and outputs as a snapshot, and detect unintended additions, removals and type changes.
- Static Analysis: detect patterns where a public variable name matches the argument name of a Provider resource, and warn.
- Policy Test: verify that the IAM policy generated from a semantic input (for example, `permissions`) matches the intended set of Actions.
- Unit Test: verify at the plan level that the configuration derived from a role specification (for example, `service_type`) is as expected.

## Consequences

- New Provider features are exposed only after a design decision on the boilerplate side.
- The goal is a state where the user can configure without reading the AWS Provider documentation.
- Freedom to change the internal implementation is secured (ADR-0202).

## Conditions for revisiting

- When use case requirements that semantic abstraction cannot express recur across several use cases
- When exceptions about outputs accumulate in a particular use case and approach an effective exposure of the internal layout
