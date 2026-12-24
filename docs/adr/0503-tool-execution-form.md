# ADR-0503: Keep one declaration of tools, and split execution into three paths

- Status: Accepted
- Date: 2026-09-17
- Scope: repository-wide
- Related: ADR-0501, ADR-0602, ADR-0302, ADR-0702

## Context

ADR-0501 decision 19 decided that tool versions are pinned in a single manifest, but it did not decide **where those tools run**. Decision 20 says only "Run tools as they are. Do not wrap them in version manager subcommands". That forbids covering up a failure to resolve `PATH` with a wrapper. It does not answer the choice of execution environment itself.

This repository has three execution environments.

- The user's local machine
- The disposable execution environment of CI
- A container for checks

**When the same check runs with different tools in each environment, a discrepancy between CI and the local machine cannot be isolated.** Even when the versions match, the results change if dependency resolution differs. So the aim of the design is not to unify the execution environment into one. It is **to guarantee that the same tools run on every path**.

What the manifest can pin is limited.

- **A single static binary** runs once its version is pinned. The binary fetched is the tool itself
- **Artifacts of a package ecosystem** (npm / PyPI) still **need their dependencies installed** even when the runtime version is pinned. The manifest reaches only the runtime. Beyond it, a lockfile and an install procedure are needed

This repository needs tools of the latter kind. Markdown is a main product of this repository (the ADRs, `AGENTS.md`, the `README.md` of each use case), and the ready-made tools that check its format are in the npm ecosystem. The same applies to commit message checks (the canonical source is `commitlint.config.js`). Since they do not meet the first condition of ADR-0501 decision 3 (cannot be done with existing tools), there is no reason to choose an in-house implementation.

In addition, **when one check has two definitions, one of them rots**. A configuration with a separate target per execution environment writes the same command in two places, and a state where only one was updated cannot be detected until both are run.

## Decision

### One declaration

1. A single manifest holds the declaration of tool versions. **All three execution paths read this manifest.**

   | Path | How tools are provided |
   | --- | --- |
   | Local | The version manager reads the manifest and installs onto the host. Package ecosystem tools are excluded |
   | CI | Each setup action provides the main runtimes, and the rest are read from the manifest. Package ecosystem tools are excluded |
   | Container | The image build reads the manifest and installs |

   However, the "tools the upstream distributes as container images" of decision 4 are not listed in the manifest, and decision 10 defines the source of their versions.

   The manifest also holds the version declaration of package ecosystem tools, but the version manager does not install them.
   The version manager's install does not read the repository's lockfile, and it re-resolves transitive dependencies on every install.
   Every path installs from the same lockfile, which copies the manifest's declaration (decision 17).
2. Do not place a configuration that re-lists the versions on the image side or on the CI definition side. Do not create a second source. The tools of decision 10 also have a single source of version.

   The copies the image build and the CI definition need (the checksums of the runtime, the version of the package manager and the checksums of its distribution, the version of the version manager itself and the checksums of its distribution) and the mise lockfile (mise.lock; for each tool in the manifest it holds the resolved version and, per platform, the download source and checksum) are generated from the manifest's declaration, and their match with the declaration is checked. Do not re-list them by hand. CI and the image build install tools with a setting that resolves them only from mise.lock (if the lock has no entry with the same version as the declaration, the version manager fails without installing). For the version of the version manager itself, the declaration is the lower bound the manifest imposes on the version manager (`min_version` in mise.toml), and CI and the image build install the distribution of that version after verifying it against its checksums. The local install (make setup-host-tools-install) also installs tools with a setting that resolves them only from mise.lock. The Linux checksums of AWS CLI in mise.lock are obtained, when the lock is created, from distributions whose PGP signature, issued by the distributor per distribution, has been verified with the distributor's key. A lock whose signatures cannot be verified is not adopted, and the original lock is kept. The verifying key is pinned by fingerprint.
3. **At image build time, check that the runtime version the base image provides matches the manifest's declaration.** If it does not match, the build fails. This stops the versions of the three paths from silently diverging, at build time.

### Execution environments

4. Execution environments are split as follows.

   | Target | Local execution |
   | --- | --- |
   | The execution engine (`terraform`) | Host |
   | Check tools that are a single static binary | Container. They are also installed on the host, but the default path for checks is the container |
   | Tools that need a package ecosystem install (npm / PyPI) | Container |
   | Running the operations substrate (ADR-0702) | Container |
   | The part of the operations substrate that runs `aws` with credentials for a real environment (ADR-0702 decision 26) | Host |
   | The part of the operations substrate that needs a premise the tool runner's provider stage does not have: using `git`, `gh`, the GitHub API or an agent CLI with host credentials; launching `docker`, the host's `terraform` or a child `make`; taking the version manager itself or the inputs of an image build as input; handling only the terminal's standard input or the display of a list; reading host state (load) or an agent's work records; being launched every time from git hooks and agent hooks; using the CI runner's environment variables and output files outside the working tree | Host. The GitHub token is not passed into the container's environment; it is passed only to the tool launched |
   | Tools the upstream distributes as container images | Container (the upstream image pinned by digest). No host path is mounted; the check target is copied into the container and the tool is run against it. CI does the same |
   | Generating and verifying package ecosystem lockfiles (pnpm, uv) | Host |

   Lockfiles are generated and verified on the host because the container image is built from those lockfiles. Once a lockfile drifts from the manifest, the image cannot be built. If the tool that fixes the drift were placed in the container, the means of fixing would break first.

   The operations substrate is launched on the host only when the tool runner's provider stage cannot have its premise. Do not choose the host for what can have its premise there. Choosing the host loses the guarantee of decision 6 that "the tools are all present". Which entry point falls in which row is held per entry point by the comment in the .mk that holds the entry point, as a marker of a fixed form.

5. Do not put `terraform` in a container. The reasons are as follows.

   - It is a single static binary and runs once its version is pinned
   - Adding one more container boundary to the OIDC credential handoff of ADR-0602 decision 12 adds paths
   - It is the tool people and CI launch most often, and extra time per launch accumulates

6. The operations substrate runs in a container not for isolation but **to guarantee that the tools are all present**. The operations substrate calls host-side tools such as `git`, and its tests actually launch them and check the argument lists built. In an environment where they are missing, the check itself does not hold.
7. **In CI, run the provided tools directly.** Do not wrap the disposable execution environment in another container. Double isolation on top of an already isolated environment closes no new failure mode.

   However, the "tools the upstream distributes as container images" of decision 4 run in that image in CI too. The container here is not for isolation; it is the form of distribution. Under the runner's network restriction (ADR-0702 decision 21) the daemon refuses to mount host paths, so the check target is passed by copying.

   Package ecosystem tools are run directly after being installed onto the host in the form of decision 17, from the same lockfile as the container.
   The same applies when the host path is chosen locally.

### One place of definition

8. **Do not create a definition per execution environment for the same check.** A check's definition is placed in one place, and the difference between execution environments is expressed only by the launch prefix.
9. What decision 8 forbids is duplicated definitions, not differences between execution environments. The means of switching the prefix takes a form that does not change the definition itself.

### Containers

10. Pin the base image by digest. Tag-only references are not allowed. Once a tag is moved, it silently pulls a different image. The same applies to tools that run in an upstream image: the tag of `image:` holds the version, and the same lockfile as the base image holds the digest. Do not declare them again in the manifest (ADR-0501 decision 19).
11. Separate the stage that builds tools from the stage that provides them. Do not leave the version manager itself or the install cache in the providing stage.
12. Do not pass credentials needed at build time as build arguments. They remain in the image history, so use a handoff means that does not remain in the history.
13. **Match the base image's libc with the CI execution environment.** Otherwise, a tool whose upstream publishes a distribution for only one of them can be installed in CI but not in the container. This is an environment difference in itself, and it surfaces only when a tool is added.

### Package managers

14. Package management for the npm ecosystem is pnpm, and for the PyPI ecosystem it is uv.
15. Every entry of the PyPI-side lockfile has a version and a hash, and hash verification at install time is mandatory. A lockfile in which any entry lacks a version or a hash fails the whole install. **Hash verification itself doubles as the check.** The lockfile takes a form that holds a file name and hash per distribution, so that which distributions are listed can be verified from the lockfile without waiting for the install.
16. The PyPI side accepts only built distributions. Even a source distribution whose hash matches runs a setup script at install time, so hash verification alone cannot block arbitrary code execution. Distributions other than wheels are refused both at resolution time and at install time, and verification fails if the lockfile lists a distribution other than a wheel.
17. On the npm side, whether or not there are in-tree packages, the tools and their transitive dependencies are pinned by the lockfile and installed frozen, and whether dependency lifecycle scripts may run is declared. The install fails the moment a dependency not in the declaration brings in a script.

    On both the npm side and the PyPI side, the lockfile and the declaration form one pair, and both the image build and the path that runs directly on the host install from that one pair.
    The host path goes through a frozen install (on the PyPI side, a sync with hash verification) every time it launches a tool, and if the lockfile drifts from the copy of the declaration,
    or the integrity or hash does not match, it fails before launching the tool. It does not fall back to a tool of the same name on PATH.
18. The default of the declaration of decision 17 is empty, and install-time scripts are not run at all.

   On transitive dependencies, the same supply-chain window as the manifest's tools is applied when the lockfile is resolved. The window for direct dependencies is applied to the manifest, and it is not applied twice.

### Scope of introduction

19. Per ADR-0501 decision 33, do not place a runner whose tool to run does not exist. The PyPI-side runner is placed in the same change that introduces the target tool.

## Alternatives considered

### Option A: Run everything on the host

Launch is the fastest, and there is no dependence on Docker. But npm / PyPI tools are then installed and run on each user's host. A lockfile can align the versions and integrity of dependencies, but the runtime and OS that run them do not align across users, and **the same check runs in a different environment for each user**. When CI and the local machine disagree, the cause cannot be isolated.

### Option B: Use containers both locally and in CI

The launch path becomes fully one, and isolation of problems is simplest. But the CI execution environment is already disposable, and the time to build the image there is added to every job. The isolation gained is double, and it closes no new failure mode.

### Option C: Keep a check definition per execution environment

Each environment can have the shortest description. But the same command is written in two places, and a state where only one was updated cannot be detected until both are run.

### Evaluation

| Axis | Option A: all on host | Option B: all in containers | Option C: two definitions | Adopted: one declaration, three paths |
| --- | --- | --- | --- | --- |
| Security | Medium (install environment undefined) | High | Medium | High |
| Testability | Low (results can differ per user) | High | Low (one side rots) | High |
| Contract Clarity | Medium | High | Low (which is right is undefined) | High |
| Scope Control | High | Medium | Low (descriptions doubled) | High |
| Reproducibility | Low | High | Medium | High |
| Speed of execution | High | Low | High | Medium |

### How AWS CLI distributions are verified

The AWS CLI distributor does not publish checksums, and it issues a PGP signature for the Linux zip (not for the macOS pkg). The following were compared, and the form adopted verifies the Linux signature when the lock is created and when the inputs of the verification change.

- Add checksums to the upstream definition (aqua-registry): there is no public value to copy. Even if the upstream definition can hold signature verification, whether the version manager uses it as the grounds for the lock's checksums is decided separately
- Accept the lock's checksums as taken from the first distribution fetched, and only record them: on Linux the distributor's signature can provide grounds, so this throws away grounds that are available
- Verify the signature every time in a required check of every Pull Request: an outage at the distributor would fail Pull Requests unrelated to the verification
- Remove AWS CLI from the manifest pin and have a person verify the signature by a manual procedure: it leaves version management through the manifest (ADR-0504 decision 2), and the CI path that installs AWS CLI also leaves the manifest
- Add GnuPG as a tool: it needs a new path that distributes the same version to the three execution environments. Signature verification is left to a ready-made implementation, and this repository holds only the verification of the lock's checksums and the set of platforms

## What is deliberately given up

- The three execution environments being identical
- Being able to run every check without Docker
- Checks launching in the shortest time

## Guarantee scope

- Guaranteed: each tool has a single source of version (the manifest, or the tag of `image:` for decision 10). The definition of the same check is in one place. Tools that need an install run with the same dependencies regardless of the user's environment. The runtime version matches across the three paths (checked at build time). The transitive dependencies of npm-side tools are installed with the versions and integrity of the same lockfile, in the container and on the host path alike (decisions 17 and 18). The transitive dependencies of PyPI-side tools are installed as wheels with the versions and hashes of the same lockfile, in the container and on the host path alike (decisions 15-17)
- Not guaranteed: the three execution environments are identical. Running every check in an environment where Docker is unavailable. When the host path is chosen locally, the version of the runtime that runs npm-side tools matches the manifest's declaration. What the local install (make setup-host-tools-install) verifies against the lock's checksums is only what it newly installs for a platform of mise.lock (linux-x64, linux-arm64, macos-arm64). The same version already installed, and files rewritten after installation, are not verified again. On a platform with no entry in mise.lock (Intel Macs and others), the local install does not install the tools. The checksums of the AWS CLI macOS pkg represent the authenticity of the distributor. The distributor does not publish the pkg's signature or the expected signer; those checksums are values the version manager computed from the distribution when the lock was created, and they trust the distribution at that time.
- Not guaranteed: the premise of the row of an entry point launched on the host is verified at the unit of the tool's package. Whether another subcommand of the same tool uses that premise, or whether the entry point's path always uses the premise, is not verified.

## Verification

- Static Analysis: no per-execution-environment definition exists for the same check (decision 8)
- Static Analysis: each entry point of the operations substrate launched on the host has the marker of a row of decision 4, and the tool it launches has code that uses the premise of that row (decision 4, `make host-entry-lint`)
- Static Analysis: the means by which the CI definition provides tools reads the manifest of decision 1 (decision 2)
- Static Analysis: the base image and upstream images are pinned by digest (decision 10)
- **Image build**: the build fails when the runtime version does not match the manifest's declaration (decision 3)
- **Image build**: the build fails when the checksums of a distribution and the integrity in the lockfile do not match (decisions 2 and 17, `make node-tools-image-check` run by CI)
- Static Analysis: every entry of the PyPI lockfile has a version and a hash (decision 15, `make py-lock-check`)
- Static Analysis: the PyPI lockfile holds only wheels, and no transitive dependency is newer than the supply-chain window (decisions 16 and 18, `make py-lock-check`; a canary runs before the main scan)
- Static Analysis: the npm-side lockfile satisfies the manifest's declaration (decisions 17 and 18, `make node-tools-lock-check`)
- Static Analysis: the supply-chain window applied to lockfile resolution, and the direct dependencies excluded from the window, match the window and tools on the manifest side (decision 18, `make versions-check`)
- Static Analysis: the package manager version the image takes matches the manifest's declaration, and the checksums of the distribution are complete (decision 2, `make pin-pnpm-check`)
- Static Analysis: the version of the version manager itself that CI and the image build install matches the manifest's declaration, and the checksums of the distribution are complete (decision 2, `make pin-mise-check`)
- Static Analysis: mise.lock holds the manifest's tools at the same versions as the declaration, the download source for each platform in lockfile_platforms points to the tool's distributor, and CI and the image build have the setting that installs tools only from mise.lock (decision 2, `make versions-check`)
- Static Analysis: the entry point of the local install has the setting that installs each tool in the manifest only from mise.lock (decision 2, `make versions-check`)
- **Execution**: the two Linux checksums of AWS CLI in mise.lock are the values of distributions whose signature was verified with the distributor's key. It runs on Pull Requests that change the inputs of the verification (the AWS CLI entry, the key, the verification implementation), and fails if the signature or the checksum does not match (decision 2, `make aws-cli-signature-check`). The entry point that recreates the lock goes through the same verification, and does not replace the lock if it fails
- Static Analysis: the declaration that excludes tools from the version manager's install matches the set of npm-side tools in the manifest (decision 1, `make versions-check`)
- **Execution**: the version manager does not take the npm-side tools of the manifest as install targets (decision 1, `make mise-npm-disabled-check` run by CI)
- **Execution**: the host path fails before launching a tool when the copy of the declaration drifts from the lockfile and when the lockfile's integrity does not match, and does not fall back to a tool of the same name on PATH (decision 17, a canary the Go entry point of `make node-tools-lock-check` runs before the main scan)
- Static Analysis: of the prefixes that launch the operations substrate on the host, those that pass the GitHub token remove the token variables from the tool build's environment and pass the token only to the tool launched. Other host prefixes do not pass the token variables (except the unset that removes them from the build's environment). The tool runner's prefix passes the token only to the image build's secret and not into the container's environment (decisions 4 and 12, `make runner-token-lint`)
- Static Analysis: no runner exists without a tool to run (decision 19)

## Consequences

- Docker becomes a local prerequisite. It is not needed to run `terraform`, though (decision 5).
- Reading a check's definition does not tell you the execution environment. Decisions 4 and 7 answer where it runs.
- A change that adds an npm / PyPI tool comes with an image rebuild.
- Among the Security layer of ADR-0501 decision 4, Trivy, and the Secret Scan tool of ADR-0302 decision 2, are single static binaries and fall in the second row of decision 4. Checkov / KICS / Semgrep CE fall in the row that runs in an upstream image.

## Conditions for revisiting

- The CI execution environment no longer beats the container in the time needed to provide tools
- Discrepancies caused by differences among the three execution environments recur
- All npm / PyPI tools become unnecessary
- The path for PyPI tools (decisions 14-16) is wired and can equally reproduce the tools running in upstream images
- The runner's network restriction comes to allow mounting host paths (the copying step becomes unnecessary)
- Credential handoff is standardized in a form that does not add paths even across a container boundary
- The version manager's package ecosystem backend becomes able to read the repository's lockfile and the declaration of install-time scripts (the host path's install can be returned to the version manager)
