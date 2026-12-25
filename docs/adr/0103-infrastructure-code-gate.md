# ADR-0103: Infrastructure holds no business logic, and the executable code the repository holds passes human judgment

- Status: Accepted
- Date: 2026-10-25
- Scope: repository-wide
- Related: ADR-0001, ADR-0101, ADR-0102, ADR-0401, ADR-0402, ADR-0501, ADR-0601, ADR-0603, ADR-0702

## Context

This repository holds AWS resources and their connections. The consuming repository holds the presentation to users and the business processing. Of the ways this assignment can break, the one to avoid most is infrastructure owning business logic. When business logic enters the infrastructure, a change to business requirements becomes a change to the infrastructure, and the responsibility boundary that ADR-0102 (Define scope per use case) sets is decided somewhere other than its declaration.

Whether code is business logic cannot be judged from its shape. Code of the same shape can be header normalization, or it can be a decision on whether something may be viewed. What a machine can do stops at finding the components that make code run.

Code runs on two paths. One is the execution path on AWS (Lambda, Lambda@Edge, CloudFront Functions, EC2 `user_data`, and so on). The other is the execution path of `terraform` (provisioners, the `external` data source). Part of the latter runs inside plan. The `external` data source runs its program every time state is refreshed, and the `aws_lambda_invocation` data source invokes the function on every plan when the function is known (each provider's documentation). A check that takes `terraform show -json` as input (ADR-0402 (Define the scope of Policy Tests and how they are verified) decision 11) lets the code run before it judges.

A form that enumerates and detects the components that make code run returns a gap in the enumeration as an all-green result. Besides Lambda and provisioners, CloudWatch Synthetics canaries, SSM Documents, AppSync resolvers, and others make code run.

From the configuration source, it cannot be determined who holds the source of the code that runs. A reference to a container image or to an artifact built elsewhere can also point to something built in this repository.

## Decision

### Judging business logic

1. This repository does not own business logic. Business logic is code that needs a change when business requirements change. Examples: whether something may be viewed, state transitions, validation of business data, deciding the content of a notification.
2. Code that needs no change when business requirements change is technical logic, and may be placed in this repository. Examples: header normalization, URL rewriting, format conversion between AWS services, protocol handling.
3. When a mechanism and a decision appear in the same place, this repository holds the mechanism, and the consuming repository holds the decision and the data. Example: this repository holds the matching against a deny list, and the consuming repository holds what to deny and the contents of the list.
4. Declarations of logical resources (routing, event patterns, filters, and so on) are not treated as code unless they fall under decision 5.

### Target

5. What this ADR calls infrastructure code is a Terraform component that makes one of the following run on AWS or while `terraform` runs.

   - The body of a program or a command written in an argument (for example, the `code` of CloudFront Functions, `user_data`, the `command` / `inline` of a provisioner)
   - A path that points to a file in this repository, or an artifact made from it (for example, the `filename` of Lambda, the `program` of the `external` data source)
   - A reference to an artifact built elsewhere (for example, a container image, an object another repository holds)

6. A component that falls under the third item of decision 5, and whose code source another repository holds, is called externally owned infrastructure code. The owner of that logic is the repository that holds the source. This repository holds only the settings of the execution platform, and does not impose decisions 13, 17 and 18 on externally owned infrastructure code.
7. The repository operations substrate (ADR-0702 (Make the repository operations substrate an independent area, implemented in Go)) does not run on AWS and is not run from `terraform` (ADR-0702 decision 3), so it is not infrastructure code. If a program of the operations substrate is made to run from a component of decision 5, that component is infrastructure code and is treated the same as other infrastructure code.

### Detection

8. A human judges whether code is business logic. The check detects infrastructure code and fails what is not on the allowlist, which sends it to human judgment.
9. A single declaration classifies the types of the typed components (resource, data source, ephemeral resource, action) that appear in this repository's configuration into types that fall under decision 5 and types that do not. If a type not in the classification appears, the check fails. A type that can have `user_data`, a type that can fall under decision 5 through any of its arguments, and a type that calls and runs the code of another component (for example, the `aws_lambda_invocation` data source) are types that fall under decision 5.
10. Provisioners and command execution through provider settings are detected regardless of the type classification.
11. Detection is done by the Static Analysis of ADR-0501 (Compose verification and operations tools from existing tools) decision 5, where Conftest reads JSON made from the HCL source. It is not done by a check that takes `terraform show -json` as input. The detection check does not end as success when the input has zero items, and treats input it cannot interpret as an error (the same discipline as ADR-0702 decisions 13 and 14). The input is every configuration file Terraform reads (`.tf`, `.tf.json`, override files, and the `.tftest.hcl` that `terraform test` reads), and the number of files read is matched against a number counted on a path independent of detection (ADR-0702 decision 15). JSON configuration (`.tf.json` and the like) is read and then failed as unsupported input. What cannot be judged from the HCL source —— the reality of the source location an allowlist entry points to, the referenced ADR, and the matching of the code owner declaration against the required declaration —— is judged by the repository operations substrate (ADR-0702). The ordering of detection and the jobs that run `terraform` with AWS credentials is owned by ADR-0601 (Limit the change path to Git, and apply through CI/CD after merge) decision 9. A job that runs `terraform` without AWS credentials and does not depend on detection (`terraform test` and the like) can run code before detection, so it meets the following.

    - The job's permissions are limited to reading the repository's contents
    - Checkout does not leave credentials in the working tree
    - Outbound traffic is limited to an allowlist
    - A restored cache is used only after its contents are matched against a fixed value

### Allowlist

12. Detected infrastructure code passes only when it matches an allowlist entry. The allowlist is a single declaration, and each entry has the following.

    - An identification that points to the component uniquely
    - The reasons of detection it accepts (a type of decision 9, a provisioner, command execution through provider settings, provider settings whose contents cannot be read). An entry passes only the detections of that component for the reasons it lists
    - The kind (owned by this repository / externally owned)
    - If owned by this repository: the location of the code source, its language, and the reference to the ADR of decision 13
    - If externally owned: the repository that holds the source

13. The ADR that an entry owned by this repository references has the Status `Accepted` and has sections with the following headings. The heading names are exactly these.

    - `Why native integration cannot solve it`
    - `Inputs and outputs`
    - `Failure handling`
    - `Why business requirement changes do not require modification` —— the answer to the questions of decisions 1-3

    The reference is written with the identity (`<scope>/<slug>`) of ADR-0001 (Adopt ADRs and set their placement and ownership policy (the number is group and slot, the identity is the slug)) decision 4, not with the number.

14. The following changes are subject to review by a code owner.

    - The allowlist, and the type classification of decision 9
    - The detection checks and the inputs of their tests. The detection tools are this repository's tools that are started for generating input, checking and judging results from the entry points of the infrastructure code, resource order, layer and root checks, and from the entry points of the checks that confirm the constraints of decision 11 and the jobs' dependence on detection. The target is each tool and this repository's packages that it imports transitively, tests included.
    - The startup definitions these entry points load (`Makefile` and the make definitions it loads), and this repository's files that define the build, startup and Go module resolution of the tools.
    - The code source an entry owned by this repository points to
    - The workflow that runs the detection job, and the job dependencies of ADR-0601 decision 9
    - The declaration that makes the detection job required
    - The code owner declaration itself

    Fetching and verifying the dependencies of the detection tools, building them and testing them do not use a Go workspace, and use `scripts/go.mod` and `scripts/go.sum`.

15. If an allowlist entry matches no component, or a reason it lists does not match the detection of that component, the check fails. For an entry owned by this repository, the check also fails when the source location does not exist, and when a path the component references is not under the source location. This judgment follows these rules.

    - A path is resolved against the directory of the module that declared the component, normalized, and judged after symlinks are resolved
    - A path that cannot be determined statically (a path built from variables or expressions) and a path that points outside the repository fail. A path based on `path.module` has its value determined by the location of the file that declared it, so it is treated as statically determined
    - An entry whose source location points to the repository root, or to a whole use case or module, fails
    - If the component of an externally owned entry references a path in the repository, the check fails
16. The allowlist is a declaration that is an input to a check (ADR-0702 decision 12). It is neither the suppression of check results of ADR-0501 decision 13 nor the bypass of ADR-0702 decision 18. It has no expiry. Suppressing detection itself follows ADR-0501 decision 13.

### After approval

17. Infrastructure code owned by this repository places its source, its dependency libraries and its build procedure in this repository.
18. For each language of infrastructure code owned by this repository, lint and test are required checks in CI. The mapping between a language and the required context that carries it is placed in the same declaration as the allowlist. A language that has an entry on the allowlist requires its mapped context to be in the required set. An entry with a language not in the mapping fails.

### `user_data`

19. The `user_data` of EC2 and Lightsail is limited to startup processing (installing agents, fetching images), and holds no application logic.

## Alternatives considered

### Option A: Enumerate and detect the components that make code run

Enumerate Lambda, Lambda@Edge, CloudFront Functions, provisioners and the `external` data source, and detect what matches them. No classification declaration is needed, and maintenance is light. But paths not in the enumeration (CloudWatch Synthetics, SSM Documents, AppSync resolvers, the `aws_lambda_invocation` data source, and so on) are not detected, and a gap shows up as an all-green result.

### Option B: Detect in the Policy layer that takes `terraform show -json` as input

Detect with the same input as Policy Tests. The configuration after module expansion is visible. But the `external` data source and the `aws_lambda_invocation` data source run inside plan, so code runs before the judgment.

### Option C: Include the repository operations substrate in infrastructure code

Make the programs of `scripts/` subject to the allowlist and ADR references too. The allowlist applies to every change to the operations substrate, and the area of ADR-0702 decisions 1-2 gets two authorities. The operations substrate runs neither on AWS nor from terraform (ADR-0702 decision 3), so detecting it leaves nothing to judge.

### Option D: Exclude externally owned code from detection

Do not detect what another repository holds the source of. The allowlist can be kept small. But the source location cannot be determined from the configuration source, so by claiming external ownership an artifact built in this repository can be placed without detection.

### Option E: Make an allowlist entry only the identification of the component

Entries stay short. But a change that rewrites the source of an allowed component does not involve a change to the allowlist, and does not return to human review.

### Evaluation

| Axis | Option A: enumeration | Option B: Policy layer | Option C: include the operations substrate | Option D: exclude externally owned | Option E: identification only | Adopted |
| --- | --- | --- | --- | --- | --- | --- |
| Security | Low (what is outside the enumeration passes) | Low (runs before the judgment) | Medium | Low (can be excluded by claim) | Low (swapping the source passes) | High |
| Testability | Medium (gaps cannot be detected) | Medium | Medium | Medium | Medium | High |
| Contract Clarity | Medium | Medium | Low (the area has two authorities) | Medium | Medium | High |
| Maintainability | High | Medium | Low (applies to every change to the operations substrate) | High | High | Medium (each type needs a classification row) |
| Scope Control | Medium | Medium | Low | Medium | Medium | High |

For the definitions of the axes, see ADR-0101 (Prefer guaranteeability over freedom).

## What is deliberately given up

- Using a new resource / data source type without a classification declaration and its review
- Placing an externally owned execution platform (Compute that runs on a container image, and the like) without an allowlist entry
- Evaluating, in plan, components that run code inside plan, in a job with AWS credentials, before detection

## Guarantee scope

- Guaranteed:
  - A type not in the classification of decision 9, infrastructure code not on the allowlist, infrastructure code detected for a reason the allowlist entry does not list, an allowlist entry that matches no component, and a reason an entry lists that does not match the detection of that component do not pass the detection check
  - An entry owned by this repository references an ADR whose Status is `Accepted` and that has the headings of decision 13
- Not guaranteed:
  - That infrastructure code contains no business logic, and the validity of what each section of decision 13 says. The check looks at the presence of the sections, not their content
  - The correctness of each row of the classification. Misclassifying a type that falls under decision 5 to the side that does not, covering every type that can fall under decision 5 through any of its arguments, and reclassifying a type whose arguments grew in a provider update are left to the review of the classification (decision 14)
  - That the source of an entry declared externally owned actually exists in another repository
  - That the content of `user_data` is limited to startup processing
  - That the approval of a code owner's review is actually obtained. The requirement on the number of approvers is owned by ADR-0603 (Manage branch patterns and protection settings in a single declaration, and set the criteria for required checks) decisions 21-22
  - Swapping code on AWS without going through Git
  - That code does not run before detection in a job that runs `terraform` without AWS credentials (`terraform test` and the like). Dependence on detection is required only of jobs with credentials (ADR-0601 decision 9). The reach of code run in such a job is narrowed by the constraints of decision 11

## Verification

- Static Analysis (Conftest, HCL source): fails on a type not in the classification. A type that can have `user_data`, and the types decision 9 gives as examples, are classified on the side that falls under decision 5 (decision 9)
- Static Analysis (same): detects provisioners and command execution through provider settings regardless of type. Detects them even when the value of a provider setting that can run commands cannot be resolved statically (decision 10)
- Static Analysis (same): fails on infrastructure code not on the allowlist. Fails on infrastructure code detected for a reason the entry does not list. Fails on an entry that matches no component, and on a reason that does not match the detection of that component (decisions 12 and 15)
- Static Analysis (repository operations substrate): the reference of an entry owned by this repository exists, its Status is `Accepted`, and it has sections with the headings of decision 13. An externally owned entry has the repository that holds the source (decisions 12-13)
- Static Analysis (same): the paths declared as code owner targets exist (decision 14)
- Static Analysis (Conftest, and the repository operations substrate that counts): does not succeed when the input has zero items. Errors on input it cannot interpret. The number of files read matches the number from the independent path (decision 11)
- Static Analysis (Conftest, HCL source): reads JSON configuration and fails it as unsupported input (decision 11)
- Static Analysis (Conftest, HCL source): fails on an entry whose component references a path not under the location, a path that cannot be determined statically, a path that points outside the repository, and an externally owned entry that references a path in the repository. Judges after resolving `..`. Passes a path based on `path.module`, and fails a path based on `path.root` or `path.cwd` and a path built from expressions (decision 15)
- Static Analysis (repository operations substrate): fails on an entry whose source location does not exist, and on a location that is too broad. Judges after resolving symlinks (decision 15)
- Static Analysis: a job that runs `terraform` without AWS credentials and does not depend on detection meets the four constraints of decision 11 (decision 11)
- Tests of the checks themselves: each check above is verified with both violating and non-violating input (the discipline of ADR-0402 decisions 7-9 is imposed on this check)
- Static Analysis: the detection context is in the required declaration (decision 14)
- Consistency check: the detection job reports the required context (ADR-0603 decision 19)
- Static Analysis: the code owner declaration has each target of decision 14
- The `decl` stage of `make infra-code-gate` confirms that the tools derived from the protected entry points, what they import, and the files of the startup definitions are covered by the code owner declaration. `go-modules-lint` confirms that each path of starting the tools, building them, and fetching and verifying modules fixes `GOWORK=off`, and confirms, with a fixture that places a workspace in a parent directory, that the build entry point selects the dependencies of `scripts/go.mod`.
- Static Analysis: for a language that has an entry on the allowlist, its mapped context is in the required declaration. Fails on an entry with a language not in the mapping (decision 18)
- Review (cannot be judged by machine): the judgment by decisions 1-4, the content of each section of decision 13, and the content of `user_data` under decision 19

## Consequences

- A use case that has components that make code run comes with allowlist entries. An entry owned by this repository comes with an ADR that has the sections of decision 13.
- An execution platform whose source the consuming side holds, such as Compute that runs on a container image, also comes with an externally owned entry.
- A change that uses a new type comes with one row in the classification declaration, and that row is subject to review by a code owner.
- The detection check comes before the jobs that run `terraform` with AWS credentials.

## Conditions for revisiting

- When a means of making code owner review work under a single maintainer is decided. When a second maintainer joins. When it is decided to run agents as a GitHub principal separate from humans (the author and the approver separate, and the approval requirement holds even alone)
- When adding classification rows becomes so frequent that it obstructs the change path
- When a path that makes code run and cannot be detected from the HCL source is found
- When a case is observed where an artifact built in this repository was placed in an entry declared externally owned
