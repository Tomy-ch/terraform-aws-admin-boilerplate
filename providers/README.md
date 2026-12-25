# providers

The canonical source of provider versions (ADR-0205 decision 9).

| File | Role |
| --- | --- |
| `providers.toml` | Declaration that pins each provider's source and version to one. Written by humans. Only an exact version (`X.Y.Z`) is accepted |
| `.terraform.lock.hcl` | Generated artifact that `terraform providers lock` writes from `providers.toml`. Do not edit by hand |

The `.terraform.lock.hcl` of each root (`env/<x>`, `env/<x>/identity`, `usecases/<x>/reference`) is a byte-for-byte copy of this lock. Init of non-root modules (`make tf-init`) copies this lock into directories whose `required_providers` require the same set as the canonical source, and inits every directory with `-lockfile=readonly`.

## Upgrading a version

Change `version` in `providers.toml`, and regenerate the canonical lock and the root locks with the following single command.

```sh
make tf-providers-lock
```

The platforms the lock is written for are derived from `lockfile_platforms` in `mise.toml`.

## What is guaranteed

- Each root lock has the same content as the canonical lock (`make tf-lock-check`; `make tf-init` runs it first)
- Under the scan roots (`usecases`, `modules`, `env`), the locks git tracks are limited to those of roots, and every root's lock is tracked (same as above)
- The canonical lock has the same set of providers and versions as `providers.toml`, and has `h1:` and `zh:` per platform (same as above)
- Init of non-root modules uses the canonical versions (the Go tests of `scripts/terraform/tf-gates`)
- The versions the canonical source pins have passed the waiting period after publication (the registry window) (`make tool-cooldown-gate`; the required `tool-cooldown`)

## What is not guaranteed

- Checking which platform each `h1:` is the checksum for. Only that the count matches `lockfile_platforms` and the shape of the values are checked
- Bringing back into the canonical source the result of a human running `terraform init -upgrade` or `terraform providers lock` in a root. The drift is failed by `make tf-lock-check`, so re-copy with `make tf-lock-apply` or regenerate with `make tf-providers-lock`
