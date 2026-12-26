# ADR-0302: Treat secrets leaking into history as an independent verification layer

- Status: Accepted
- Date: 2026-10-21
- Scope: repository-wide
- Related: ADR-0301, ADR-0401, ADR-0501, ADR-0603, ADR-0602, ADR-0702

## Context

The tools ADR-0501 decision 4 assigned all target errors in Terraform code. A secret entering the repository's history is a failure mode different from all of them, and no tool currently covers it.

In a Terraform repository, this path opens by accident, not as a result of design.

- Committing `terraform.tfstate` by mistake. State holds sensitive values in plain text, so a single leak exposes all of them
- Connection details or credentials written into `*.tfvars`
- Credentials hard-coded into backend or provider configuration
- Files into which the output of `terraform show` or a plan was pasted

ADR-0602 decision 12 removes long-term access keys from CI, and ADR-0203 decision 4 forbids arbitrary JSON input, so **as long as code is written along the design**, the paths by which secrets enter code are narrow. But leaks happen outside the design. What the design narrowed are the intentional paths, not the accidental ones.

Moreover, a secret that has leaked once stays in history even after the file is deleted. The tools of the Security layer in ADR-0501 decision 4 scan the files of the working tree, and deleted past commits are outside their target. **The only tools in place can detect a leak only in the window from the leak until the deletion.**

This repository is a boilerplate. The ones who paste secrets are those who use the template, and this detection does not reach users unless it is included in the template.

## Decision

### Adding the layer

1. Treat "secrets leaking into the repository's history" as an independent failure mode (the Secret Scan layer). It does not need real AWS. This layer does not belong to the test layers of ADR-0401 decision 4, so the tool assignment is held by decision 2 of this ADR, not by the table of ADR-0501 decision 4.

2. This layer places side by side detectors that miss things in different ways, and **does not pass if any one of them detects**. A pass means that none of the detectors detected anything.

   | Tool | Scan target |
   | --- | --- |
   | gitleaks | Commits and history (the range of decision 6) |
   | trufflehog | Commits and history (the range of decision 6) |
   | Trivy secret scanning | Working tree |

   gitleaks catches widely with a net of regular expressions and entropy, Trivy has curated rules with few false positives, and trufflehog has a set of per-issuer detectors. The three miss different things.

   This layer is outside the table of ADR-0501 decision 4, and that decision's "one authority per layer" does not reach it. The purpose of a single authority is to prevent conflicting verdicts on the same finding and scattered suppressions. In this layer verdicts do not conflict: a detection by any detector is a failure. Scattered suppressions are accepted, and they are placed per detector as decision 9 says. Unlike other checks, a missed secret cannot be recovered later (decision 12).

   trufflehog runs without verification, which sends candidates to the issuer's API to confirm validity. The verification destinations differ per detector and cannot be enumerated, and this is incompatible with the configuration that narrows the runner's outbound traffic to a list (ADR-0702 decisions 20-23). Nor is pass or fail split by the result of verification: a candidate judged invalid is still the fact of a leak (decision 4).
3. This layer does not verify the correctness of Terraform code. Therefore it targets the whole repository, not only the places where Terraform code lives.

### fail-closed

4. On detection, do not pass. Do not adopt a configuration that only reports and lets it through.
5. Secret detection is subject to ADR-0501 decision 14 (checks are not skipped unconditionally). Disabling it to make development or testing easier is not allowed.

### Trigger and range of execution

6. The scan range per trigger is as follows.

   | Trigger | Range |
   | --- | --- |
   | Pull Request | The commit range from base to HEAD |
   | Push to a line | The full history reachable from the pushed commit |
   | Scheduled run | The full history (the history reachable from every fetched ref) |
   | Local (after the hook layer is introduced) | The commit range about to be pushed |

   On each trigger, the tools of decision 2 that scan commits and history (gitleaks, trufflehog) scan this range. When the start of the range or the pushed commit cannot be resolved, it does not pass as a scan of zero items; it fails as a failure of the check (decision 4).

   The range for a push to a line is limited to the history reachable from that commit so that the line's pass or fail is decided only by the commits that entered the line. Commits that exist only on branches outside the line are scanned by the scheduled run (decision 8).

7. The local hook stops a secret before a push publishes it, and CI holds the enforcement (ADR-0501 decision 26). The hook scans on every push, whether or not the push leaves a net difference in files, and rejects a push that contains commits outside the scan range. Before the hook layer is introduced, this layer holds with CI alone.
8. The scheduled run targets the full history because updates to detection rules make past commits detectable after the fact. A diff scan on Pull Requests alone cannot find secrets that entered before a rule update.

### Suppression

9. Suppression follows ADR-0501 decision 13. The unit is a fingerprint (path + rule + line) or a path, and disabling per rule or per scanner is not allowed. A suppression is placed in the configuration of the tool that detected it, and one tool's suppression is not reused for another tool's detection. A tool without fingerprint suppression uses the path as the unit. Ignore markers placed on the detected line (gitleaks's `gitleaks:allow`, trufflehog's `trufflehog:ignore`) are disabled when scanning, because a marker carries no reason and grows outside the suppression list.

   A suppression is applied only to the trigger that needs it. A suppression for a detection that remains only in history is placed only on the full-history scan, and does not narrow the commit-range and working-tree scans.
10. Each entry states "why it is not a secret". What cannot be given a reason is not suppressed; the value itself is removed.

### Handling after detection

11. When a leaked secret is detected, **the first move is to revoke (rotate) the credential.** Removing it from history is not the first move.
12. The reason for decision 11 is that, once the commit has been pushed, rewriting history cannot undo the fact of the leak. Removal stops continued exposure but does not invalidate exposure that has already happened. Only revocation does that.
13. Rewriting history is a decision independent of revocation. Executing it rests on a human decision (the trip-wires of AGENTS.md). An agent does not rewrite history on its own judgment.
14. Do not confuse prevention with detection. Not tracking state through `.gitignore` is prevention, and this layer is the detection that prevention has broken. Do not skip detection because prevention exists.

## Alternatives considered

### Option A: Substitute Trivy secret scanning

No tool is added. However, its scan target is the files of the working tree, so it cannot detect secrets that remain in deleted commits. The detectable window is limited to the time from the leak until the deletion, and the most dangerous state (deleted but remaining in history) falls outside the target.

### Option B: Detect but let it through, reporting only

The friction at introduction is small. However, unlike other check results, a leaked secret gets worse with time (exposure starts the moment it is pushed). An operation that handles reports after the fact extends the exposure time by exactly that much.

### Option C: Leave it to GitHub's secret scanning

No additional wiring is needed, and its accuracy on known provider formats is high. However, detection happens after the push and cannot stop the leak. Also, the platform decides the target patterns, so values specific to this repository (backend configuration, the conventional key names in tfvars) cannot be included in the target. Using it alongside is not prevented, but it does not substitute for this layer.

### Option D: Scan commits and history with gitleaks alone

There is one place for suppressions, and fewer tools. However, only one detector scans history, and secrets in formats its detector set does not target are found neither in history nor in the working tree until the rules are updated. A missed leak cannot be recovered later (decision 12), so overlapping detectors are preferred even though the places for suppressions are spread out.

### Evaluation

| Axis | Option A: substitute Trivy | Option B: report only | Option C: delegate to the platform | Option D: gitleaks only | Adopted: fail-closed with several detectors |
| --- | --- | --- | --- | --- | --- |
| Security | Low (history out of target) | Low (exposure time extends) | Medium (detection after push) | Medium (one detector set) | High |
| Testability | Medium | Medium | Low (detection conditions cannot be controlled) | High | High |
| Contract Clarity | Medium | Medium | Medium | High (one place for suppressions) | Medium (suppressions split per tool) |
| Scope Control | High (no tool added) | Medium | High | Medium (one tool added) | Low (two tools added) |
| Friction at introduction | Low | Low | Low | High (deliberate) | High (deliberate) |

## What is deliberately given up

- Keeping the total number of tools within the initial adoption
- A means to let a false positive through on the spot
- An operation that handles detections after the fact
- A single place for suppressions (they split per detector)
- Confirming whether a detected credential is valid (trufflehog's verification)

## Guarantee scope

- Guaranteed: for secrets in formats the detection rules target, a leak is stopped within the range of a Pull Request. Past commits are re-evaluated after a rule update
- Not guaranteed: detection of secrets in formats no detector's rules target. Judging whether a detected credential is valid. Being able to make the exposure of an already pushed secret as if it never happened

## Verification

- Static Analysis: the Secret Scan job exists and is configured not to let a Pull Request through on failure (decision 4)
- Static Analysis: Trivy secret scanning can detect a fake secret created at run time before the main scan (decision 2; `make trivy-secret` runs this canary before the main scan)
- Static Analysis: gitleaks, with the same arguments, configuration and suppressions as the main scan, can detect a fake credential created at run time and committed to a temporary repository, in each of the commit range, the history reachable from the pushed commit, and the full history (decisions 2 and 6; `make secret-scan` runs this canary before the main scan). gitleaks returns detection and abnormal termination with the same exit code, so the exit code alone cannot confirm that the detector worked
- Static Analysis: trufflehog, with the same arguments as the main scan, can detect without verification a fake credential created at run time and committed to a temporary repository (decision 2; `make trufflehog-scan` runs this canary before the main scan)
- Unit Test (`scripts/lint/secret-scan`): the commit-range scan, when the start of the range is empty and when it cannot be resolved, does not pass without starting the detectors (decision 6)
- Unit Test (`scripts/lint/secret-scan`): the push-to-a-line scan, when the pushed commit cannot be resolved, does not pass without starting the detectors (decision 6)
- Static Analysis: suppression entries are per fingerprint or per path and carry a reason (decisions 9 and 10; `make secret-suppression-lint`). Widening a suppression leaves the scan green, so the unit and the reason are inspected separately from the scan. What is inspected is only that the reason field includes a withdrawal condition; the correctness of the reason is not checked
- Static Analysis: the scheduled job targets the full history (decisions 6 and 8)

## Consequences

- Two more tools are pinned (gitleaks, trufflehog; ADR-0501 decision 19).
- Running Trivy requires specifying the scanner.
- Suppressions split into per-detector configuration files. When the same value hits several detectors, a reason is written for each.
- trufflehog's license is AGPL-3.0. This repository only fetches and runs an unmodified binary and does not distribute it (the tool runner's image is not a deliverable). It is used under this premise.
- When a leaked secret is detected, the response starts with revoking the credential. Rewriting history is decided separately from that.

## Conditions for revisiting

- When detected leaks stay at zero and the scheduled full-history scan no longer justifies its cost
- When any tool of decision 2 is no longer maintained
- When the findings of the two detectors consistently match and overlapping detectors turns out not to reduce misses
- When trufflehog is modified, or an image containing it is distributed (the license premise in Consequences breaks)
- When Terraform makes a configuration that does not include sensitive values in plain text in state and plans the standard
