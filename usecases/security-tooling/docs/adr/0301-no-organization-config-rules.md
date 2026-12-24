# ADR-0301: Do not distribute AWS Config organization rules or conformance packs

- Status: Accepted
- Date: 2026-12-09
- Scope: security-tooling
- Related: repository-wide/ADR-0102, repository-wide/ADR-0207, repository-wide/ADR-0401, repository-wide/ADR-0402, repository-wide/ADR-0601, account-baseline/ADR-0102, security-tooling/ADR-0001, security-tooling/ADR-0201

## Context

`account-baseline` places AWS Config recording (the recorder and delivery) in every account that has a workload root, in the regions in use (repository-wide/ADR-0209 decision 8) (account-baseline/ADR-0102 (config-recorder-in-every-account)). This repository has nothing that evaluates the recorded configuration against rules (Config rules).

AWS has two forms for distributing evaluation to an organization: organization rules and organization conformance packs. Both are distributed from the Config delegated administrator, per region. The Security Tooling account section of the AWS Security Reference Architecture (SRA) says "The AWS Config delegated administrator SHOULD deploy a common set of organization Config rules to all accounts. Exclusions MAY be specified and SHOULD be documented.", and the SRA checklist says "AWS Config conformance packs SHOULD be deployed uniformly to all member accounts from the delegated administrator account."

The Security Hub CSPM standards also hold evaluation of the same rules. For each control of a standard, Security Hub CSPM creates its own service-linked rule in Config. It creates it separately even when the user has placed the same rule. AWS describes when to use each of the two as follows.

- AWS Config FAQ: "Use AWS Security Hub CSPM when you want AWS security best-practice checks with findings management, investigation through Amazon Detective, and automated response through Amazon EventBridge. Use a managed conformance pack when you need to evaluate and report your resources against a specific compliance or governance framework, including frameworks that Security Hub CSPM doesn't offer. Use a custom conformance pack to assemble your own standard, which can mix security, operational, and cost checks."
- Design considerations for Security Hub CSPM in the SRA Security Tooling section: "If a compliance standard, such as PCI-DSS, is already present in Security Hub CSPM, the fully managed Security Hub CSPM service is the easiest way to operationalize it. However, if you want to assemble your own compliance or security standard, which might include security, operational, or cost optimization checks, AWS Config conformance packs offer a simplified customization process."

The evaluations that Config rules could add fall into three kinds.

| Kind | Contents | Security Hub CSPM standards |
| --- | --- | --- |
| A | Rules that are in a standard (those this repository records by control ID as "followed") | Evaluated in accounts and regions where Security Hub CSPM and the standard and control are enabled, when the target resource meets the evaluation's preconditions |
| B | Rules derived from this repository's ADRs that are not in a standard (notification destinations, the set of delivery sources, trust conditions and so on) | Not evaluated |
| C | Rules of the conformance packs that AWS distributes as samples | Partly overlapping. No table of the overlap has been made |

To evaluate B with Config, use a matching managed rule where one exists, and otherwise make a custom rule that rewrites in Guard a rule written in Policy Test (Rego). The number of B rules and the number that managed rules match have not been counted. Whether Config can evaluate B (the recorded types and attributes, what Guard can read) has not been confirmed either.

This repository currently checks conformance to rules with the following three.

- Policy Test checks Terraform changes on the plan (repository-wide/ADR-0402 (policy-test-scope-and-verification))
- The scheduled plan checks drift after apply for resources in the declaration or state (repository-wide/ADR-0601 (change-delivery-path) decision 12). The scheduled plan runs once a day, targets the promoted roots, and looks at the differences that appear in the plan and remain subject to the drift judgment (excluding updates of only the attributes the triggering side owns). It does not apply Policy Test, so it is not a re-evaluation of the rules. A run in which a state lock file is found before or after the plan is not judged. Overlap with an apply only in the middle of the plan is not detected. The scheduled run itself is not guaranteed
- Among human changes, operations that an SCP enumerates and denies are denied in the accounts the SCP is attached to. The permissions of a CI role only limit what that role can do and do not deny the other roles that humans use

Config rule results appear in the account and region where the evaluation occurred. In regions where Security Hub CSPM is enabled, Security Hub CSPM in the same region receives the findings of managed and custom rule evaluations performed after enablement (excluding the evaluations of Security Hub CSPM's service-linked rules). This repository has no wiring that carries member account results to the security account's notification Topic.

This ADR decides whether to evaluate the recorded configuration with Config rules and conformance packs. It covers the form that distributes to the organization and the form that places them per account instead. This ADR does not decide whether to enable Security Hub CSPM or whether to place a Config aggregator.

## Decision

1. Do not distribute Config organization rules (managed or custom) or organization conformance packs.
2. Do not place kind A again as Config organization rules. Kind A is evaluated only in accounts and regions where Security Hub CSPM and the standard and control are enabled. The decision to enable Security Hub CSPM and the choice of standards and controls are outside this ADR.
3. Do not hold the evaluation of kinds B and C in Config. B stays within what Policy Test, the scheduled plan and SCPs check.
4. Instead of the form that distributes to the organization, do not adopt per-account rules and conformance packs (the form in which each root places them in its own account). That form is one members can change, and departs from the aim of the SRA's "Organization Config rules MUST be deployed from the delegated administrator account so that member accounts cannot modify them." `account-baseline` lists Config rules and conformance packs as unsupported.
5. Because nothing is distributed to the organization, do not ask `organization-baseline` for the delegation registration needed for distribution (`config-multiaccountsetup.amazonaws.com`). The registration for aggregation (`config.amazonaws.com`) is outside this decision.

## Departures from official recommendations

The record of repository-wide/ADR-0207 (default-value-policy) decision 11.

- Official recommendation departed from: the SRA's "The AWS Config delegated administrator SHOULD deploy a common set of organization Config rules to all accounts." and the SRA checklist's "AWS Config conformance packs SHOULD be deployed uniformly to all member accounts from the delegated administrator account."
- Reason for the departure: if kind A is also placed as Config organization rules, then where the same control is enabled and the target resource meets the evaluation's preconditions, the evaluation and findings of the same rule come in two streams (the two AWS statements on when to use each, in Context). For kind B, the rules that no managed rule matches would be held in two languages, Rego and Guard. Among kind C, the CIS sample goes only up to v1.4, while Security Hub CSPM offers CIS v5.0.0 as a standard. The overlap between the other samples and the standards has not been confirmed
- Use case constraint: `security-tooling` holds organization detection with the security delegated administrator (security-tooling/ADR-0001 (security-account-delegated-admin)). It has no wiring that carries member account Config results to the security notification Topic. Even if rules were distributed, with this repository's wiring the results would not reach the security notification Topic
- Consequences
  - security: kind B, and resources that the controls of the enabled standards do not target, are not evaluated by Config rules. A change to a resource in the declaration or state is known as a difference that remains subject to the drift judgment, in a run in which the scheduled plan could judge. The time to detection is not guaranteed. A change reverted before the next plan, and a change that does not appear in the plan as a difference, are not known. In accounts and regions where Security Hub CSPM and the matching standard and control are not enabled, kind A is not evaluated in the real environment either
  - availability: no running resource is changed by this decision
  - cost: Config rule evaluation charges do not increase with this decision
- Alternatives: Options S, P and A in "Alternatives considered"
- Conditions for revisiting: the "Conditions for revisiting" section at the end

## Alternatives considered

### Option S: Distribute a few rules chosen from kind B as organization rules

Choose the rules to detect independently, and distribute them as a matching managed rule or a custom rule to the regions in use (repository-wide/ADR-0209 decision 8). Config recording must be enabled where they are distributed. To distribute from the delegated administrator to the management account, a human creates the required service-linked role if the management account lacks it. The delegation registration, trusted access, the permissions of the security CI role and SCP statements are needed. Custom rules additionally need Guard rules and their tests. The Provider documentation says organization managed rules are created in the management account, while the AWS API Reference allows the delegated administrator (a conflict, not resolved).

### Option P: Distribute sample conformance packs

Distribute the CIS or the Well-Architected Security Pillar sample to the same targets as Option S. No Guard rules are needed. The CIS sample goes only up to v1.4, while Security Hub CSPM offers CIS v5.0.0 as a standard.

### Option A: Per-account rules

`account-baseline` places the rules in each root. No delegation registration is needed. Members can change them (decision 4).

### Evaluation

| Aspect | Adopted option | Option S | Option P | Option A |
| --- | --- | --- | --- | --- |
| Security | Kind B, and resources that the controls of the enabled standards do not target, are not evaluated by Config rules | The chosen rules are evaluated on change triggers or periodically. There is no wiring that carries the results to the security notification Topic | The scope of the sample is evaluated. There is no wiring that carries the results to the security notification Topic | Same as Option S. Members can change the rules |
| Testability | No check is added | A confirmation that reads the distribution state is needed. Custom rules also need tests of the Guard rules | A confirmation that reads the distribution state is needed | Checks of the wiring of each root are needed |
| Contract Clarity | The public contract does not change | The list of distributed rules enters the contract | The pack name and version enter the contract | The contract of `account-baseline` changes |
| Scope Control | Documents only | Reaches `organization-baseline`, `deployment-identity` and `security-tooling` | Same as Option S | Reaches the roots of every env |
| Relation to official recommendations | Departs from the two SRA SHOULD statements. Follows the two statements on when to use each | Follows the SHOULD for common rules. Departs from the pack SHOULD | Follows the pack SHOULD. The SHOULD for common organization rules is a separate item, and whether distributing packs satisfies it has not been confirmed. Does not follow the statements on when to use each | Departs from the aim of the MUST to distribute from the delegated administrator |

## What is deliberately given up

- Evaluation of kind B rules by Config rules (on change triggers and periodically)
- Evaluation, by Config rules this repository places, of resources that are in neither the declaration nor state
- Reporting by conformance packs against frameworks that Security Hub CSPM does not have

## Guarantee scope

- Guaranteed: nothing. This ADR places no components
- Not guaranteed
  - That kind A is evaluated in the real environment. It depends on enabling Security Hub CSPM and on the choice of standards and controls
  - That kind B still conforms to the rules after apply. The scheduled plan only looks, in runs it could judge, at the differences that remain subject to the drift judgment for resources in the declaration or state, and is not a rule evaluation
  - That resources in neither the declaration nor state conform to the rules
  - That nobody has placed Config rules or packs inside an account. No SCP statement denies placing them

## Verification

- No components are placed, so there is no Unit Test or Policy Test
- No check denies Config rule and conformance pack declarations across the whole tree. The HCL rule `IC010` rejects types not in the classification declaration (`conftest/hcl/infra_code/decl.json`), so a change that adds the rule and pack types comes with a change to the classification declaration. Once added to the classification, they are not rejected by `IC010`. A change that adds them comes with a change to this ADR
- For the delegation registration, the Unit Test of `organization-baseline` checks the keys of the existing resource (service principals) and the registration target by exact match. Adding the distribution principal to the same declaration fails it. A change that adds it as a separate resource, and a change that alters only the principal argument without changing the key, are not checked
- That the real environment has no rules or packs placed by humans is not checked

## Consequences

- The "Config rules and conformance packs" row in the unsupported list of `account-baseline` points to this ADR
- The decision that enables the Security Hub CSPM standards bears the evaluation of kind A in place of this ADR

## Conditions for revisiting

- When it is decided not to place Security Hub CSPM
- When a Security Hub CSPM standard control does not detect an expected violation
- When a rule is found in kind B for which the scheduled plan cannot meet the required detection time, or which a principal not covered by an SCP denying its change can alter
- When reporting against a framework that Security Hub CSPM does not have is needed
- When a path that carries member account Config results to the security account comes into existence
