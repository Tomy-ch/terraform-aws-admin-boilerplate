# ADR-0402: Define the scope of Policy Tests and how they are verified

- Status: Accepted
- Date: 2026-10-21
- Scope: repository-wide
- Related: ADR-0102, ADR-0103, ADR-0202, ADR-0204, ADR-0301, ADR-0401, ADR-0501, ADR-0604

## Context

ADR-0501 decisions 4 and 6 assigned the Security layer to Trivy / Checkov / KICS / Semgrep CE, and the Policy layer to Conftest / OPA. But what the two detect overlaps. S3 public access, missing encryption, RDS public access and IAM wildcards are all held by the Security tools as default rules, and are at the same time things this repository wants to hold as invariants.

Without a boundary, the same violation is reported under two IDs. Suppressions (ADR-0501 decision 13) split across two places, and a state where only one side is silenced looks "handled". ADR-0501 decision 9 set the boundary between Unit and Policy, but not the boundary between Security and Policy.

Next, the Policies themselves are not verified. Rego is code, and a wrong Policy misses violations. A miss shows up as "all green", so it cannot be told apart from normal from the run result. ADR-0401 decision 3 says claims that cannot be verified are not treated as guarantees, but the checker itself sits outside this discipline.

Finally, what a Policy may use as the basis of its input is not decided. ADR-0301 decision 15 limits ingress from `0.0.0.0/0` to "components designed as internet exposure points", but how to judge "this is an exposure point" from the plan output is not defined. The option of declaring it with a tag puts the basis of an invariant on a value the user can override, because tags are user input (ADR-0204 decision 5). Judging by naming convention opens a hole through accidental matches.

## Decision

### The boundary between Security and Policy

1. The boundary between the two layers is as follows.

   | Layer | Target |
   | --- | --- |
   | Security (the tools of ADR-0501 decision 6) | Misconfigurations identifiable from general AWS best practice |
   | Policy (Conftest / OPA) | Architecture invariants of this repository that an external rule set cannot know |

2. The criterion is "is this a rule that cannot be written without reading this repository's ADRs". A rule that can be written without reading them is Security; one that cannot is Policy.
3. A check that **any** of the Security tools (ADR-0501 decision 6) holds as a default rule is not duplicated as a Policy. If a duplicate arises, Security is the authority and the Policy side is removed. Duplication among Security tools is outside the scope of this decision (ADR-0501 decisions 6 and 13).
4. When a Security tool's rule is looser than this repository's invariant, the tool is not disabled; a Policy is added to tighten it. **Do not confuse suppression with tightening.**
5. A suppression is written only in the configuration of the layer that holds authority over that check. A suppression of a Security finding is written in each tool that reported it (ADR-0501 decision 13).
6. Examples of applying the boundary are as follows. This table is illustrative and is not a list of Policies.

   | Check | Authority | Reason |
   | --- | --- | --- |
   | Blocking S3 public access | Security | Can be written without reading the ADRs |
   | Enabling encryption | Security | Same as above |
   | Prohibiting RDS public access | Security | Same as above |
   | Prohibiting IAM Action wildcards (forms the Security tools' default rules detect) | Security | Same as above |
   | Prohibiting IAM Action wildcards (forms the Security tools' default rules do not detect, including an Allow with `NotAction` that has the same effect) | Policy | Decision 4 |
   | Limiting ingress from `0.0.0.0/0` and `::/0` to modules designed as internet exposure points | Policy | What is an exposure point is decided by this repository's design (ADR-0301 decision 15) |
   | The set of Actions derived from a semantic permission specification matches the generated policy exactly | Policy | The derivation rules are held by the ADR of the use case (ADR-0301 decision 7) |
   | No wildcard exists in OIDC trust conditions | Policy | The shape of the targets and conditions belongs to this repository's design |

   When the Security tools' default rules do not detect documents written the way this repository writes them, Policy holds the check by decision 4. The second IAM Action wildcard row in the table is an example.

### Verifying the Policies themselves

7. A Policy is code and has tests. The Policy tests are a required check in CI.
8. Policy tests have **both violating and non-violating inputs**. A test with only non-violating inputs is not treated as tested.
9. Adding or changing a Policy comes with adding or changing its tests. A Policy without tests is not wired.
10. The Policy layer of ADR-0401 decision 4 includes the Policies' own tests. A Policy Test can be called "guaranteed" only when that Policy itself is verified.

### Inputs a Policy may depend on

11. The input of a Policy is `resource_changes` of Terraform's JSON plan representation (ADR-0501 decision 8). Credential-free checks use the `test_plan` that `terraform test -json -verbose` emits under the mock provider, and plans with the real provider use the output of `terraform show -json`. The only input a Policy reads for judgment is `resource_changes`, which both share (the check of the format version is ADR-0501 decision 8). Besides the input, it reads the declarations and the list from the Provider schema in decision 18. It also reads the input file's name as the root name (the basename without `.json`). CI passes each root's plan under the name `<env>-<root>.json`, and reference roots use the use case name (stateful_protection's per-root permission declaration, state_backend's instances). However, only when looking at an attachment whose parent's computed ARN is not decided in a create plan, it reads the references in the `configuration` of `terraform show -json` and the data read before the plan in `prior_state`. If either is missing or does not resolve to exactly one, it fails. `test_plan` has neither of these, so reference roots decide the values in the plan with overrides. Also, only when looking at a change that removes a resource of a protected type from state (`removed`), it reads whether that address is in `prior_state`. Also, only when looking at the expected reader accounts of the audit-evidence vault, it reads the value of the declared data source (the list of shared accounts) from the `prior_state` of the declared root's plan. As a value independent of the Bucket Policy and Key Policy it checks, it reads exactly one record whose `mode` is `data` from the same plan file, and if there is none or it does not resolve to exactly one, it fails the plan that names the readers. Also, only when looking at the set of finding accounts expected by the audit-evidence GuardDuty replication, it reads the values of the two declared data sources (the list of shared accounts and the organization) from the `prior_state` of the declared root's plan. As expected values independent of the replication rules and policy it checks, it reads, from `prior_state.values.root_module.resources` of the same plan file, exactly one record for each data source whose address matches the declared address and whose `mode` is `data`, and uses the union of all account IDs in the shared list and the organization's `master_account_id`. In the plan of the root that has the GuardDuty replication, if either record is missing or there are several, or if either value is missing or unreadable so the expected set cannot be determined, it fails that plan. A root with no `prior_state` is read as having no address in state.
12. A Policy may depend on the Terraform address of a resource (`module.<name>.<type>.<name>`). ADR-0202 makes addresses an implementation detail **with respect to the public contract**, and that does not extend to checks inside the repository.
13. Architectural roles such as "is an internet exposure point" are judged by address. Tags, naming conventions and values the user can input are not used as the basis for judging roles.
14. The reasons for decision 13 are as follows.

    - Tags are input the user specifies (ADR-0204 decision 5), so the basis of the invariant would sit on a value the user can touch
    - A naming convention is a string match, and the judgment passes on an accidental match
    - The boilerplate owns addresses. When they change, ADR-0202 decision 6 requires a `moved` block, so a missed Policy update appears in the plan

15. A Policy that depends on addresses gathers the addresses it depends on into one place. It takes a form in which the Policies to update can be identified when the module structure changes. Modules are called from use cases (ADR-0102 decisions 11-12), so addresses nest as `module.<use-case>.module.<module>.<type>.<name>`. The same general module can be called from several use cases, and an `internal/` module of the same name can exist per use case, so the gathering uses addresses that include the use case.
16. No dedicated tool for judging roles is implemented. Of the three conditions of ADR-0501 decision 3, it does not meet the first (cannot be achieved with existing tools).

### Arguments that write settings by a path the Policy does not read

17. A Policy reads a setting from the declared type and attributes of the resource that writes it. When an argument of a parent resource writes the same setting as another resource, that argument rewrites the same setting by a path the Policy does not read. Types that have such arguments are listed in the declaration the Policy Test reads. The listed types are limited to the types the Policy Test declared as subject to protection of stateful resources (ADR-0604 decision 11). Arguments that write the same setting as an attachment type, and deprecated arguments of types declared as the parent of an attachment type, are held by the declaration of ADR-0102 decision 18, and the Policy Test derives them from there. The declaration the Policy Test holds carries only the other arguments. For a listed type, all writable arguments (attributes and blocks) that the Provider schema marks deprecated are listed, whether or not they write the same setting as another resource. This is so coverage can be confirmed by machine. Arguments that the resource's NOTE says overwrite each other when used together with another resource are also listed. Each argument carries its value when not written (`null` for an attribute, an empty list for a block). For a target that ADR-0102 decision 18 declares the parent owns exclusively, that parent argument is the source from which the configuration document is read, and its existence, its determined value, its exclusivity and the document's content are checked. For other targets of the same argument, the value when not written is required.
18. A Policy Test whose input is a reference's plan fails a change in which an argument declared in decision 17 is not its value when not written, and a change in which that value is not decided in the plan. It also fails when a declared type or argument appears nowhere in the input, and when a writable argument of a declared type that the Provider schema marks deprecated is missing from the declaration. The latter schema is extracted, as a per-type list of deprecated arguments, from `provider_schemas` of the `test_plan` under the mock provider, and is passed to the Policy as data, like the declaration. The extraction checks `provider_format_version` and fails if it is not the expected version. Targets of the exclusive-ownership declaration in decision 17 follow the addendum of decision 17.
19. The checks of decisions 17 and 18 rely on this repository's input design, that is, which resource a Policy reads a setting from. An external rule set cannot know this design, so by decision 2 they are placed in Policy.

### Judgments that read a value as fixed

20. A judgment in which a Policy reads the requester, the encryption context or the Resource value as "fixed to a single value" does not read a value containing a wildcard (`*`, `?`) or an IAM policy variable (`${...}`) as fixed. A policy variable is substituted at request time, and which value it hits is not decided in the plan. Escapes (`${$}` and so on) are not distinguished either, and are treated as containing one.

### Judgments that count the principals reached

21. A judgment in which a Policy reads whether an Allow's Resource hits a resource and counts the principals whose permissions reach that resource does not read a Resource containing an IAM policy variable (`${...}`) as either hitting or not hitting. A Resource that can hit when the policy variable is read as an arbitrary string is reported as a violation. This is because, in a judgment that matches the set of principals reached against another document, either reading errs toward one side. As in decision 20, escapes (`${*}` and so on) and variables with default values are not distinguished either. A judgment that uniformly rejects policy variables in Resource satisfies this.

## Alternatives considered

### Option A: Do not separate Security and Policy, and consolidate into one of them

Consolidating into Trivy cannot express repository-specific invariants (custom rules can be written, but that equals writing Policy in Trivy's notation). Consolidating into Conftest means reimplementing general AWS best practice in our own Rego, which goes against both ADR-0501 decision 1 and decision 3.

### Option B: Declare architectural roles with tags

Roles become readable from the plan output. But tags are user input, and the basis of the invariant moves to the user's side. The premise of ADR-0301 decision 2, "the user cannot relax security invariants", collapses at the entrance of the judgment.

### Option C: Implement a dedicated tool for judging roles

The semantics of the judgment can be defined on our own. But judging by address is enough for this scope, and it does not meet the first condition of ADR-0501 decision 3. The judge itself becomes a new subject of verification.

### Evaluation

| Axis | Option A: consolidate into one | Option B: declare with tags | Option C: dedicated tool | Adopted: boundary + judgment by address |
| --- | --- | --- | --- | --- |
| Security | Medium (cannot express, or reimplements) | Low (the basis is on the user's side) | Medium | High |
| Testability | Medium | Medium | Low (the judge is unverified) | High (the Policies themselves are verified) |
| Contract Clarity | Low (the authority is undetermined) | Medium | Medium | High (one authority) |
| Scope Control | Medium | Medium | Low (implementation assets grow) | High |
| Maintainability | Low (maintaining duplicates) | Medium | Low | Medium (Policies need updating when the structure changes) |

## What is deliberately given up

- The insurance of checking the same invariant twice with several tools
- The user being able to specify roles by declaration
- Policies needing no change when a module's internal structure changes

## Guarantee scope

- Guaranteed: between Security and Policy, each invariant has one authority for its check. Wired Policies have tests. In a reference's plan, the declared arguments are at their value when not written, and the writable arguments of declared types that the Provider schema marks deprecated are in the declaration (decisions 17 and 18). Judgments that read a value as fixed do not read a value containing a wildcard or a policy variable as fixed (decision 20). Judgments that count the principals reached do not count a Resource that contains a policy variable and can hit, and report it as a violation (decision 21)
- Not guaranteed: the coverage of the Security layer's rule sets. That invariants not targeted by any Policy hold. That arguments only a resource's NOTE tells of are listed in the declaration. Arguments of types not subject to protection that write the same setting as another resource (arguments that write the same setting as an attachment type are forbidden by ADR-0102 decision 18, and the layer check fails them in the HCL source). That types added to the protection targets are listed in the declaration

## Verification

- Static Analysis: Policy tests exist as a required check in CI (decision 7)
- Static Analysis: no Policy without tests exists (decision 9)
- Static Analysis (`make tf-policy`): runs the Policy tests with the per-case limit set to the value `.makefiles/` declares, and fails naming any test that exceeds the limit. The version of OPA that runs the tests matches the version of the OPA built into Conftest that evaluates on application (decision 7)
- Policy tests: each Policy reports a violation for a violating input (decision 8)
- Policy tests: for each argument declared in decision 17, a violation is reported for a written value and for a value not decided in the plan, and none for the value when not written. A violation is reported when a declared type or argument is missing from the input, and when a writable argument that the Provider schema marks deprecated is missing from the declaration (decision 18)
- Policy tests: for each judgment that reads a value as fixed, a violation is reported for values containing a wildcard or a policy variable (decision 20)
- Policy tests: for each judgment that counts the principals reached, a violation is reported for a Resource that contains a policy variable and can hit the target. A judgment that does not uniformly reject policy variables in Resource reports none for a Resource that does not hit even when the variable is read as an arbitrary string (decision 21)
- Static Analysis (`make tf-policy` runs this canary before the main scan): in a mock provider plan, the value of a written string attribute appears in the Policy input without being hidden by an override. The list of deprecated arguments extracted from the Provider schema reaches the Policy (decision 18)
- Unit Test (`scripts/terraform/provider-schema`): the writable arguments the Provider schema marks deprecated are extracted with the same function as the layer check (ADR-0102 decision 18), and the same list is obtained from the same schema (decision 18)
- Review: placement judgments by the criterion of decision 2, the absence of duplicates under decision 3, and the selection of arguments based on a resource's NOTE under decision 17. None can be judged by machine, so they are review points for Pull Requests that add or change Policies

## Consequences

- Adding a Policy comes with adding Policy tests.
- A change that changes a module's address comes with both a `moved` block (ADR-0202 decision 6) and a Policy update.
- The "internet exposure point" of ADR-0301 decision 15 is implemented as a module boundary. Creating a new exposure point means adding a module.

## Conditions for revisiting

- When any of the Security tools gains expressiveness equivalent to Conftest in writing custom rules, and the two layers can be judged mergeable
- When judging roles by address can no longer follow changes in module granularity
- When the number of Policies reaches a scale that duplicate judgment by review (decision 3) cannot follow
- When the Provider stops marking deprecated the arguments that write the same setting as another resource, and matching against the schema in decision 18 no longer represents coverage of the declaration
- When any of the Security tools starts detecting, with a default rule, a check that Policy holds per the sentence below the table (the Policy side is removed by decision 3)
