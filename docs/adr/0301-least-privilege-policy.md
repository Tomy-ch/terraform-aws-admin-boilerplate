# ADR-0301: Make least privilege the default, and do not make safe settings opt-in

- Status: Accepted
- Date: 2026-09-15
- Scope: repository-wide
- Related: ADR-0201, ADR-0203, ADR-0204, ADR-0206, ADR-0207, ADR-0401

## Context

Least Privilege is usually described as an IAM principle, but IAM alone does not decide the real permission boundary. If any of network reachability, resource policies, the key policies of encryption keys, the access paths to secrets, or subnet placement is loose, the boundary does not hold even when IAM is strict.

When safe settings are opt-in, the default configuration is an unsafe one. Every place the user did not explicitly enable stays vulnerable as it is. The boilerplate being "a reference implementation that encodes safe configurations" (ADR-0101) and safety being opt-in cannot coexist.

When the input for extending permissions is taken as arbitrary policy JSON, the content of the extension falls outside what the boilerplate verifies. Whether the result is least privilege can no longer be judged mechanically.

If the only path by which people reach the accounts is IAM Identity Center, a failure of it (a region failure, a misconfigured external IdP or MFA, a deleted permission set assignment) leaves nobody able to enter the accounts. AWS recommends keeping an emergency access path independent of Identity Center (break-glass), even when Identity Center is replicated to several regions. This repository creates the organization and the Identity Center permission sets in `organization-baseline`, so it cannot hand that path to operations outside the organization. The IAM User Guide recommends using phishing-resistant MFA such as passkeys and security keys whenever possible ("We recommend that you use phishing-resistant MFA such as passkeys and security keys whenever possible"), and, for physical devices, using security keys instead of hardware TOTP ("we recommend that you use security keys as an alternative to hardware TOTP devices"). Security Hub's IAM.6 requires hardware MFA only for root, and IAM.5 and IAM.19 for IAM users do not care about the type of MFA.

## Decision

### Scope of application

1. Apply Least Privilege to the whole AWS architecture, not only to IAM. The targets include at least the following.

   - IAM Policy / IAM Role
   - Resource Policy
   - Security Group
   - The range of traffic when Network ACLs are used
   - Subnet placement and the public / private boundary
   - KMS Key Policy
   - Access to secrets
   - S3 Bucket Policy
   - Access to Queues / Topics
   - Service-to-Service communication

### Basic principles

2. Do not make safe settings opt-in. The safe state is the default, and explicit input is required only when relaxation is needed.
3. The input for relaxation is also a semantic, typed contract, not arbitrary Policy JSON or the like (ADR-0201, ADR-0203).
4. As targets of Secure by Default, consider at least the following per use case, and set them according to the official recommendation (ADR-0207).

   - encryption at rest
   - encryption in transit
   - private network placement
   - public access blocking
   - access logging
   - safe TLS versions
   - least privilege IAM
   - restriction by resource policy
   - deletion protection
   - backup / retention
   - audit logging
   - secret management
   - service-specific safe settings such as the instance metadata service

5. Do not mechanically apply the same settings to every AWS service. Decide after checking the official recommendation for each use case.

### IAM

6. IAM policy documents are generated inside the boilerplate. Do not accept policy JSON or policy statements from users (ADR-0204).
7. Take permissions as semantics, and derive the required Actions internally (ADR-0201 decision 4). The meaning of a vocabulary (for example `read` / `write`) is defined in the use case's ADR, and the corresponding set of Actions is fixed by a Policy Test.
8. Statements that grant permissions (`Effect` is `Allow`) do not use Action wildcards (`service:*` and `*`). Statements that deny (`Deny`) may use wildcards to cover the target Actions without gaps.
9. A Resource wildcard (`"*"`) is allowed only for actions for which the AWS API does not support resource-level permissions. Even then, all of the following hold.

   - The action is separated into its own statement
   - The target is narrowed by Condition wherever possible
   - The allowed places and their grounds are recorded in the use case's ADR or design record

10. As a rule, do not adopt AWS managed policies. They are allowed only for service-linked roles and where AWS functionally requires their use, and the grounds are recorded. Otherwise, generate customer managed policies.

    However, the permission sets through which people reach the accounts from IAM Identity Center carry AWS managed job-function policies. The design record of `organization-baseline` holds, as a closed list, the policies that may be attached and the permission sets they are attached to. Unlike CI roles, human work cannot be enumerated in advance; enumerating the read Actions in this repository would run into the thousands and could not keep up each time AWS adds a service. AWS also recommends starting from job-function managed policies and narrowing them by observed usage. The Action wildcards inside these policies are outside decision 8, because they are not policy documents this repository generates. The break-glass role (decision 19) is treated the same way.
11. Fix every part of an Allow's target ARN that can be determined before the request. To enumerate full ARNs, first try to resolve the dependency order through resource references. Also check assembly from public outputs, inputs and published naming contracts. Consider at which point the permission is needed: creation, update, replacement, destruction, and the reads each of them requires.

    When full ARNs cannot be enumerated, use an ARN pattern whose variable part is limited to the needed range, narrow it with Conditions that take effect on requests for that Action, resource type and purpose, and record the grounds. For a statement that contains several Actions or resource types, check that the conditions apply to each, and split the statement when the scopes of application differ.

    Only when no Condition can narrow that request further may a named exception be placed, by recording all of the following in the use case's ADR.

    1. Why full ARNs cannot be enumerated. State the required request, the variable part, and the point at which its value becomes available. When the targets cannot be enumerated in advance because of listing or discovery, state why discovery is needed and the range of discovery. That AWS assigns the ID, or that the use case does not decide the name, is not by itself grounds.
    2. Why Conditions cannot narrow it. Check the service-specific and global condition keys applicable to the Action and resource type, the point at which the value appears on the request, and the targets that can be excluded while keeping the required request. Narrowing by an ownership tag is used when the designated tag can be enforced at creation and importing existing resources and changing or deleting the protecting tag can be denied.
    3. The remaining permission and its check. Name the principal or boundary, the purpose, Action, resource type, ARN pattern, conditions, and the range that combination reaches. Check that each generated Allow stays within the allowed combinations and that no Allow permits a combination outside them. When the range is narrowed by relying on a separate Deny, also check that Deny's principals, Action, Resource and conditions.

    The Resource of a denying statement may be written as a prefix-based ARN pattern that covers the determined ARNs, and does not need narrowing by Condition. Record in the use case's ADR the input validation or check that confirms it covers all target ARNs, the range it hits beyond the targets, and why the ARNs are not enumerated.

    The existing proviso that makes only the region part of an ARN `*` applies when enumerating the regions would exceed the policy's character limit and a Deny on the same role by `aws:RequestedRegion` denies all Actions of that Allow outside the allowed regions. Record in the use case's ADR the set of allowed regions and its grounds, and the check that confirms the Deny's coverage of Actions.

    An Allow that needs several S3 object keys may, inside a fully identified Bucket, end a fixed non-empty prefix with `/` and make the keys under it a pattern. Record in the use case's ADR the Bucket, the prefix, the Actions, the purpose, and why several keys are needed. Check that the needed keys match, and that another Bucket, an adjacent prefix, a prefix with the same name up to just before the delimiter, and Actions outside the target do not fall within the allowed range.

    This decision also applies to the Allows of permissions boundaries. Record in the use case's ADR, per statement, the Actions, Resources and conditions that statement includes in the upper bound of permissions. Check the upper bound including the boundary's other statements that allow the same Action.
12. Cryptographic operations on KMS keys (`kms:Decrypt`, `kms:Encrypt`, `kms:GenerateDataKey` and the like) and `kms:CreateGrant` are not granted by IAM policy. The key's Key Policy allows them by naming the principals that use them. The role of an IAM Identity Center permission set changes the suffix of its ARN when the assignment is recreated (IAM Identity Center User Guide "Referencing permission sets in resource policies"), so it is named with Principal `*`, the condition `kms:CallerAccount` limited to the fixed value of the key's account, and `aws:PrincipalArn` limited with `ArnLike` to the name pattern of that permission set's role. The pattern is subject to decision 11, and its grounds are recorded in the use case's ADR. What the Key Policy delegates to the account is limited to the key management Actions and does not include cryptographic operations or `kms:CreateGrant`. The list of principals that use a key sits in one place, the Key Policy, per key, and adding an IAM Allow does not make the key usable. However, when a Key Policy allows cryptographic operations by naming an IAM role in another account with an exact ARN match, put the same Actions on the same key, with the same `kms:ViaService` and encryption context conditions, in that role's IAM policy. KMS requires a principal in another account to be allowed by both the Key Policy and the IAM policy of the principal's account (AWS KMS Developer Guide "Allowing users in other accounts to use a KMS key"). This IAM permission is a copy of the Key Policy's naming; the role and statement it is placed on are recorded in the use case's ADR and declared as exclusions of `PLAN-IAM-04`.

### Network

13. The network default is deny. Allow only the traffic that is needed.
14. Narrow ingress by referencing source security groups wherever possible. Allowing by CIDR is limited to cases where a security group reference is impossible.
15. Ingress from `0.0.0.0/0` and `::/0` is limited to components designed as internet-facing points (load balancers, CDNs and the like). Do not allow direct ingress to the workload itself.
16. Egress is also defined per use case to the range needed. Fully open is not the default.
17. When users need to add a traffic path, define it as a contract that specifies the destination semantically (ADR-0204 decision 7).

### Crossing boundaries

18. Cross-account access is not allowed by default. When it is needed, design it as an explicit use case, and take the conditions of the trust relationship (account, Condition, external ID and the like) as a typed contract.
19. The use case that creates the organization (`organization-baseline`) provides the emergency access path (break-glass) for when the normal path by which people reach the accounts (IAM Identity Center) cannot be used. Its shape is limited to the following.

    - It is placed in the management account. The management account already holds permissions that reach every account in the organization, so placing it there does not widen the reachable range. Placing it in another account would give that account a new path that reaches all accounts
    - Place two break-glass IAM users in the management account (a spare for when one becomes unusable). They have console sign-in only, have no access keys, and are denied creating access keys for themselves. MFA is phishing-resistant FIDO MFA (a security key or a passkey); TOTP (neither virtual nor hardware devices) is not used. A physical FIDO security key is strongly recommended, and next best is a passkey that is not synced off the device. Synced passkeys are avoided, because break-glass would then depend on a personal cloud account. The recommended side cannot be distinguished through the API, so what is enforced is only that it is FIDO. The password and MFA are not created by Terraform; a person sets them up and stores them. The names do not represent an individual
    - The permissions an IAM user holds on itself are limited to assuming each account's break-glass role and managing its own MFA and password. Work inside the management account also goes through the management account's break-glass role
    - In addition, to assume the break-glass role from the AWS CLI, the IAM user is allowed same-device `aws login`. The Actions are AWS Sign-In's `signin:AuthorizeOAuth2Access` and `signin:CreateOAuth2Token`, and the Resource is limited to the management account's `oauth2/public-client/localhost` in that region. Authentication on another device (`oauth2/public-client/remote`) is not allowed. Token issuance is limited to the authorization code and refresh token grants
    - Place a break-glass role in every account (the management account included). Its trust condition is limited to the management account's break-glass IAM users and requires that they authenticated with MFA. Its permission is the AWS managed policy `AdministratorAccess`. This is an exception to decisions 8 and 10. It is because the work needed in an emergency cannot be enumerated in advance, and the exception is limited to the break-glass role
    - Exempting member accounts' break-glass role from SCP denies is limited to denies that would block recovery (the deny on writing state; ADR-0602 decision 11) and the deny on requests outside the regions in use in an account being bootstrapped (because the writes of the bootstrap procedure reach outside the regions in use; organization-baseline/ADR-0101 decision 9), and the exemption is limited to the break-glass role's ARN. It is not exempted from the denies on stopping detection or the denies that protect audit logs and their keys. Emergency work does not need them, and exempting it would become a path by which the management account side makes its own records unreadable
    - Sign-ins by break-glass IAM users and assumptions of the break-glass role are always notified as events that do not happen in normal times (the `ops-notification` Topic). Use of the management account's root and calls to `sts:AssumeRoot` are notified in the same way
    - The management account's root and the centralized management of member accounts' root (`sts:AssumeRoot`) are kept as the last resort for when break-glass cannot be used. In the management account, the principals allowed `sts:AssumeRoot` are limited to the break-glass role and the `AdministratorAccess` permission set that denies `sts:AssumeRoot` with an unconditional Deny (SCPs do not apply to the management account, so the limit is made in IAM). The latter limit prevents mistakes; it is not a boundary (organization-baseline/ADR-0204)

### Checking

20. Of the above, what can be judged mechanically is implemented as Policy Test invariants. A safety claim without an invariant is not treated as a guarantee.

### Destroying IAM attachments

21. A managed policy attached to a role is detached before the policy when the role and policy are destroyed or replaced. Give each attachment a resource that removes the attachment on destruction (`aws_iam_role_policy_attachment`), and make it reference the policy it attaches. The exclusive resource that strips out-of-band attachments (`aws_iam_role_policy_attachments_exclusive`) does not remove attachments on destruction. Therefore it is not made the owner of attachments; it carries the same policies and is used alongside.

## Alternatives considered

### Option A: Make safe settings opt-in, and follow the AWS / Provider defaults

Initial adoption is easy for users, but the default configuration is unsafe. It cannot coexist with the premise of ADR-0101.

### Option B: Apply least privilege only to IAM

The implementation scope is clear, but the boundary is broken by loose networks or resource policies, so it is not an effective guarantee.

### Option C: Provide safe defaults while allowing extension by policy JSON

It responds to extension requests immediately, but the content of the extension falls outside verification, and whether it is least privilege cannot be judged mechanically. It falls under ADR-0204.

### Option D: Delegate `kms:*` to the account in the KMS key's Key Policy and grant cryptographic operations by IAM (against decision 12)

AWS's default Key Policy and the key users statement the console creates (the form that limits `kms:CreateGrant` by `kms:GrantIsForAWSResource`) take this shape. The principals that can use the key grow from anywhere in the account's IAM Allows, and no per-key list remains in the Key Policy. AWS's "Least-privilege permissions" also limits delegating `kms:*` to cases where IAM narrows it further, and lists naming principals explicitly in the Key Policy as an option. Decision 12 takes the latter, and records the following as a deviation from the former (ADR-0207 (default-value-policy) decision 11).

- Which use case constraint it comes from: it does not come from a use case constraint. It is a repository-wide principle
- What deviates: the default Key Policy's delegation of `kms:*` to the account, and the form that grants cryptographic operations by IAM
- Reason: name the principals that use a key in one place, the Key Policy, per key, and create no path to use a key from IAM Allows or grants
- Impact: for security, adding an IAM Allow does not make the key usable. For availability, every added principal that uses the key needs a Key Policy change, and consumers whose AWS service needs grants (RDS, ECR and the like) need a change that adds to the Key Policy a statement limiting `kms:CreateGrant` by `kms:ViaService` and `kms:GrantIsForAWSResource`. A Key Policy is limited to 32,768 characters. Cost does not change
- Alternative: this Option D
- Conditions for revisiting: "Conditions for revisiting" below

### Option E: Do not provide break-glass, and treat it as out of scope (against decision 19)

It adds no long-term credentials. However, this repository creates the organization and Identity Center, so there is nowhere outside the organization to hand it to. What remains is only the management account's root and `sts:AssumeRoot`, and `sts:AssumeRoot` can perform only five task policies (auditing and deleting root credentials, creating the root password, and unlocking S3 Bucket Policies and SQS Queue Policies), which is not the permission to operate an account. AWS recommends not using root for anything other than the work only root can do.

### Option F: Place the break-glass IAM users in the security account (against decision 19)

This is the shape the former Security Pillar of AWS Well-Architected (SEC10-BP05) showed. The Framework after the 2026-11-16 revision recommends a dedicated emergency account (FND05-BP02). However, in this repository the daily work of investigating detections happens in the security account (ADR-0604 decision 1). Placing a path that reaches all accounts there spreads the damage of compromising an account with daily traffic to the whole organization.

### Option G: Enter a dedicated emergency account directly from an external IdP by SAML (against decision 19)

This is the procedure in the IAM Identity Center documentation. It assumes an external IdP and does not work in a configuration that uses the Identity Center directory. It does not help against a failure of the external IdP. It adds one account.

### Option H: Enumerate people's permission sets with customer managed policies too (against the exception in decision 10)

It follows the principle of decision 10, and the allowed Actions line up with this repository's declarations. However, the reads needed for investigation span all AWS services, and the enumeration runs to thousands of Actions. Every added service needs a follow-up change, and omissions show up as "cannot see" failures. The permissions of the organization's administrators are effectively `*` even when enumerated, and collide head-on with decision 8.

### Evaluation

| Axis | Option A: opt-in | Option B: IAM only | Option C: JSON extension allowed | Adopted: default everywhere |
| --- | --- | --- | --- | --- |
| Security | Low | Medium (boundary breaks) | Low | High |
| Testability | Medium | Medium | Low | High (made into invariants) |
| Contract Clarity | Medium | Medium | Low | High |
| Type Safety | Medium | Medium | Low | High |
| Cognitive Load | High | Medium | High | Low |
| Responsiveness to extension | High | Medium | High | Low (deliberate) |

## What is deliberately given up

- Being able to add arbitrary IAM policies and network rules
- Being able to use cross-account access by default
- Limiting the path by which people reach the accounts to SSO alone (the two break-glass IAM users remain as the exception)
- Immediate response to permission extensions

## Guarantee scope

- Guaranteed: the permissions and traffic paths the boilerplate generates match the set derived from the semantic input
- Guaranteed: the shape of the break-glass path (the number of IAM users and their kinds of credentials, the role's trust condition, the range of the exception to decisions 8 and 10, the range of the SCP exemption, the notification path) is as declared
- Guaranteed: the AWS managed policies attached to people's permission sets are only those in the design record's list. The organization administrators' permission set is assigned only in the management account and directly to users
- Not guaranteed: permissions granted outside the boilerplate, and IAM operations on the user's account side
- Guaranteed: a managed policy attachment to a role (`aws_iam_role_policy_attachment`) either references an `aws_iam_policy` in the same module or attaches an AWS managed policy ARN (decision 21). Without the reference, on destruction and replacement the policy deletion runs before the detachment, and the deletion fails
- Not guaranteed: the contents of the AWS managed policies attached to people's permission sets. When AWS revises them, people's permissions change without the declaration changing
- Not guaranteed: the storage of the break-glass password and MFA. While there is a single maintainer, the password and MFA cannot be held by separate people (for the management account's root, AWS recommends that no one person holds both). That break-glass actually gets in (MFA is required, so it cannot be confirmed automatically; a person tries it periodically). Which kind of FIDO MFA is used: a physical security key, a non-synced passkey, or a synced passkey (the API cannot distinguish them)

## Verification

- Policy Test (required): verify the following as invariants.
  - No Action wildcard exists in an Allow statement of a policy document
  - Resource wildcards are not used except for actions registered in the allowlist. No `NotResource` Allow grants the same range. No unused action remains in the allowlist
  - Ingress from `0.0.0.0/0` and `::/0` does not exist except on resources declared as internet-facing points
  - The set of Actions generated from the semantic permission specification exactly matches the expected set
  - When verifying conformance to decision 11's exception table or provisos, identify the target role, policy or boundary, and the combinations of Action, Resource and Condition its Allows permit. Compare the combinations of the generated policy document with the combinations the matching row allows. Do not conclude the conformance of statements outside the checked target, or of other rows, from one row's check result.
  - The KMS Key Policy's delegation to the account has no cryptographic operations and no `kms:CreateGrant`. The Allows of identity-based policies (the inline policies of roles, users and groups, and customer managed policies) have no KMS cryptographic operations and no `kms:CreateGrant`, except the statements declared as exclusions from `PLAN-IAM-04` under the proviso of decision 12
  - There are exactly two break-glass IAM users, and Terraform holds no access keys or login profiles for them. The IAM users' Allows are limited to `sts:AssumeRole` on the break-glass role and managing their own MFA and password, and creating long-term credentials (`iam:CreateAccessKey`, `iam:CreateServiceSpecificCredential`, `iam:UploadSSHPublicKey`, `iam:UploadSigningCertificate`) is Denied unconditionally on all Resources
    - For decision 19's `aws login`, the IAM users' Allows may additionally have `signin:AuthorizeOAuth2Access` and `signin:CreateOAuth2Token` limited to the `oauth2/public-client/localhost` Resource only, and the `signin:CreateOAuth2Token` Allow limits the grants to authorization code and refresh token. No other Resource and no other `signin:` Action are allowed
  - The break-glass role's trust condition requires the break-glass IAM users' ARNs and `aws:MultiFactorAuthPresent`
  - The exception to decisions 8 and 10 (`AdministratorAccess`) is attached only to the break-glass role
  - The SCP exemption is limited to the break-glass role's ARN for the denies that would block recovery (the deny on writing state), and, for the deny on requests outside the regions in use in an account being bootstrapped, to that account's break-glass role ARN limited by its account ID
  - In the management account, the principals allowed `sts:AssumeRoot` are limited to the break-glass role, and the `AdministratorAccess` permission set Denies `sts:AssumeRoot` unconditionally
  - The AWS managed policies attached to permission sets match the design record's list (an allowlist per permission set). No attachment of a policy outside the list exists, and no unused entry remains in the list
  - The assignments of the permission set that carries `AdministratorAccess` are only in the management account and only `principal_type = "USER"`. No assignment to a member account uses a permission set carrying `AdministratorAccess`
  - For each policy the exclusive resource (`aws_iam_role_policy_attachments_exclusive`) carries, exactly one attachment to the same role exists. No attachment exists that the exclusive resource does not carry (decision 21; `plan.iam_role_attachment_pairing`, `PLAN-ATTACH-*`)
- Security (the tools of ADR-0501 decision 6): Secure by Default settings such as encryption, public access block and secure transport are enabled. Settings whose detection the tools' default rules miss in the way this repository writes them are held by Policy Tests, per the text under the table in ADR-0402 decision 6.
- Unit Test: verify the derived results for combinations of permission vocabulary and input.
- Human procedure: periodically try actually signing in with break-glass and assuming the role. Confirming the notification is added by the change that wires the notification path (#610). The procedure and frequency are held by the Verification of the `organization-baseline` README.
- Static Analysis (Conftest, on HCL source; `LY309` in `conftest/hcl/layer/`): the `policy_arn` of `aws_iam_role_policy_attachment`, after following `local` and `each`, references only an `aws_iam_policy` in the same module, or is an AWS managed policy ARN that builds only the partition part from `data.aws_partition` (decision 21). The Policy Test input has no configuration, so the reference is checked in the HCL source
- Static Analysis: check that no variable accepts policy JSON (shared with ADR-0204).

## Consequences

- Extending the permission vocabulary comes with updating the Policy Test's expected set.
- That only intended traffic succeeds and unintended traffic is denied is not verified in a real environment (ADR-0401 decision 5). What the Policy Test looks at is the policy document in the plan, not whether actual requests are denied.
- When a permission a user needs does not exist in the boilerplate's vocabulary, it is judged by the three-way choice of ADR-0102 decision 5.

## Conditions for revisiting

- When AWS adds resource-level permissions and the places where Resource wildcards are allowed can be removed
- When several use cases that need cross-account access arise
- When permission requests that the semantic permission vocabulary cannot express recur
- When IAM Access Analyzer has collected enough of the Actions that people's permission sets actually use (narrow to customer managed policies). When a revision of an AWS managed policy unintentionally widens people's permissions
- When there are two or more maintainers (the shape where the password and MFA are held separately, and IAM users are named per person). When an external IdP becomes the identity source (re-evaluate Option G). When AWS provides an emergency access mechanism independent of Identity Center
- When a user appears that cannot work without being granted cryptographic operations by IAM (a principal a Key Policy cannot name). When the principals and statements one key's Key Policy names approach the 32,768-character limit. When a consumer of a service that needs grants could not be served by adding a statement to the Key Policy
