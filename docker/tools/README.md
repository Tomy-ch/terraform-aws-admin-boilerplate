# Tools container

A container for running the check tools with the same dependencies regardless of the user's environment.

**This is not a deliverable.** What this repository delivers is the Terraform configuration, not a container.
The only source of versions is [`mise.toml`](../../mise.toml), and this directory holds no version
([ADR-0503](../../docs/adr/0503-tool-execution-form.md) decisions 1 and 2).

## Build targets

| Target | Base image | Responsibility |
| --- | --- | --- |
| `go_tools_builder` | `golang:*-bookworm` | The stage that installs mise itself with a pinned version and checksum, and builds the tools that `mise.toml` declares. The version and checksum of mise itself are a copy that `make pin-mise-resolve` writes from `min_version` in `mise.toml` |
| `go_tools` | `golang:*-bookworm` | The serving stage that holds only the built tools. It leaves neither mise itself nor the install cache |
| `node_tools_builder` | `node:*-alpine` | The stage that verifies and installs pnpm, and installs the tools exactly per the lockfile |
| `node_tools` | `node:*-alpine` | The serving stage that holds only the installed tools. It leaves neither pnpm nor curl |
| `uv_dist` | `ghcr.io/astral-sh/uv` | The stage that only passes uv's standalone binary to `python_tools_builder` |
| `python_tools_builder` | `python:*-slim-bookworm` | The stage that installs the tools into a venv exactly per the lockfile, with hash verification |
| `python_tools` | `python:*-slim-bookworm` | The serving stage that holds only the installed venv. It does not leave uv |

The stages are split so that the serving stages leave neither the version manager itself nor the install cache
(ADR-0503 decision 11). Base images are pinned by digest (decision 10 of the same) —— a tag-only reference
silently pulls a different image the moment the tag is moved. The SSOT for digests is
[`docker/images-pin.toml`](../images-pin.toml), and `make pin-images-check` checks for drift.

**If the runtime version a base image provides drifts from the declaration in `mise.toml`, the build fails on the spot**
(decision 3 of the same). It stops, at build time, the versions of the three execution paths (host / CI / container) from silently diverging.

## Tools included

All versions are held by `mise.toml`. Do not copy them here —— that would become a second source.

| Stage | Tools |
| --- | --- |
| `go_tools` | The mise-managed tools except `terraform` —— `tflint` / `trivy` / `gitleaks` / `trufflehog` / `typos` / `editorconfig-checker` / `zizmor` / `conftest` / `opa` / `actionlint` / `shellcheck` / `hadolint` / `golangci-lint` / `govulncheck` / `lefthook` |
| `node_tools` | `markdownlint-cli2` / `@commitlint/cli` |
| `python_tools` | `graphify` (`graphifyy`; not put on the path of required checks) |

**`terraform` is not here.** It is the single static binary that humans and CI invoke most often, and to avoid adding a boundary to
credential passing, the one mise installs on the host is run directly (ADR-0503 decision 5).

**Checkov / KICS / Semgrep CE are not here either.** They are tools the upstream distributes as images, and they run in those images.
Their versions are held by the `image:` tag in `docker-compose.yaml`, and their digests by `docker/images-pin.toml`
(ADR-0503 decisions 4 and 10, ADR-0501 decision 19).

`node_tools` has no mise, and pnpm does the install —— because mise requires the declared node to have been installed
through mise and does not accept the base image's node. **This stage does not read `mise.toml`.**
The implementation that reads the declaration is placed only in [`scripts/lib/misetoml`](../../scripts/README.md), and
every value this stage uses is placed as a copy.

| Copy | Entry that writes it | Entry that guards it |
| --- | --- | --- |
| Tool versions in [`node/package.json`](node/package.json) | `make versions-apply` | `make versions-check` |
| The supply-chain window and the list of direct dependencies excluded from the window in [`node/pnpm-workspace.yaml`](node/pnpm-workspace.yaml) | `make versions-apply` | `make versions-check` |
| [`node/pnpm-lock.yaml`](node/pnpm-lock.yaml) (versions and integrity of transitive dependencies) | `make node-tools-lock` | `make node-tools-lock-check` (consistency with the declaration), `make node-tools-image-check` (integrity verification) |
| The pnpm version and the sha256 of the distribution in the Dockerfile | `make pin-pnpm-resolve` | `make pin-pnpm-check` (version and shape), `make node-tools-image-check` (verification) |

pnpm is fetched as a standalone binary from GitHub Release and placed after its sha256 is verified. The tools are installed from the lockfile
frozen (ADR-0503 decisions 17 and 18). Script execution at install time is declared by
[`node/pnpm-workspace.yaml`](node/pnpm-workspace.yaml), and the declaration is empty ——
the install fails the moment a dependency with a script appears.

The lockfile is generated and verified with the host's pnpm. This image is built from the lockfile,
so the moment the lockfile drifts, the image itself can no longer be built. pnpm is installed by `make setup-host-tools-install`.

`python_tools` has no mise either, and uv does the install. As with node, mise does not accept the base image's Python.
The stage for PyPI tools is placed on glibc (bookworm), not alpine —— on musl, aarch64 wheels are not all available,
and it cannot be resolved with wheels alone (ADR-0503 decision 16). uv is taken from the image the upstream distributes, and its digest is held by
[`docker/images-pin.toml`](../images-pin.toml). uv is not allowed to fetch Python
(`UV_PYTHON_DOWNLOADS=never`), and the base image's Python is used.

| Copy | Entry that writes it | Entry that guards it |
| --- | --- | --- |
| Tool versions in [`python/graphify.in`](../../python/graphify.in) | `make versions-apply` | `make versions-check` |
| [`python/pylock.graphify.toml`](../../python/pylock.graphify.toml) (versions of transitive dependencies, file names, hashes, and publication times of distributions) | `make py-lock` | `make py-lock-check` (wheels only, hashes, consistency with the declaration, the window for transitive dependencies), `make python-tools-image-check` (hash verification) |
| The Python and uv image tags in the Dockerfile | `make versions-apply` | `make versions-check` |

The lockfile is in the PEP 751 form, with a file name, hash, and publication time per distribution (ADR-0503 decision 15).
At resolution, `--only-binary :all:` rejects anything other than wheels, and the supply-chain window is applied to transitive dependencies. The window for direct dependencies
is applied by tool-cooldown against `mise.toml`, and is not applied twice (decision 18 of the same). Syncing is done with `--require-hashes` and
`--no-build` (decisions 16 and 17 of the same; uv does not accept `--no-build` together with `--only-binary`). The lockfile is generated with the host's uv, and verification reads
only the lockfile without querying PyPI. uv and Python are installed by `make setup-host-tools-install`.

## docker-compose services

| Service | Stage | Purpose |
| --- | --- | --- |
| `go_tool_runner` | `go_tools` | Called by `$(GO_TOOL)` as a prefix |
| `node_tool_runner` | `node_tools` | Called by `$(NODE_TOOL)` as a prefix |
| `python_tool_runner` | `python_tools` | Called by `$(PY_TOOL)` as a prefix |

`go_tool_runner` carries the Go module cache (`/tmp/go-mod`) and build cache (`/tmp/go-build`) across `docker compose run --rm` invocations in named volumes. The volumes are separated per compose project (by default the checkout's directory name), and checkouts in directories with the same name share them. Sharing with another user (UID) can fail because the cache cannot be written, so to separate them, change `COMPOSE_PROJECT_NAME`. On every start, if the cache exists, the container checks the extracted contents against the hashes from fetch time with `go mod verify` before starting the command. If the cache is empty, it does not check, so tools that do not use go can start without network access. If a dependency is missing from the cache (such as when a checkout that added a dependency uses the earlier volume), `verify` fetches it and network access is needed; without network access, even tools that do not use go fail before starting. In that case, run once with network access, or delete the volume. Test successes are not reused, by `GOFLAGS=-count=1`. To recreate the volumes, delete them with `docker compose down -v`. The image holds the permissions of the locations, and a volume is created from the location of the image it is first attached to. A volume created with an earlier image, if empty, receives the location's permissions the next time it is attached with a newer image.

The images of these services are shared between checkouts. make names an image after a hash of its inputs (the Dockerfile and the files it copies) and builds it only when that name does not exist, so after an input changes, the tools do not run in the earlier image. Without a layer cache, the build fetches the tools and needs network access. Starting a service with `docker compose` alone fails, because compose cannot tell which inputs an image was built from (`context` names a place that does not exist).

The hash does not cover what the Dockerfile fetches without a pin: OS packages. To take newer ones, delete the image with `docker image rm` and the layer cache with `docker builder prune`, then run a target. Images are not removed by `docker compose down`; `make tool-image-prune` removes those not used for 14 days.

## How to run

**Do not invoke it directly.** The `make` targets switch the prefix according to `RUNNER_MODE`
(ADR-0503 decisions 8 and 9).

```sh
make md-lint                    # RUNNER_MODE=container（既定）—— コンテナで実行
make md-lint RUNNER_MODE=host   # ホストで実行。npm の道具はこの lockfile から docker/tools/node へ入れる
```

The check definitions are held in one place by `.makefiles/`, and differences in execution environment are expressed only by the prefix. **Do not create
per-environment definitions for the same check.**

## Adding a tool

1. Declare the version in `[tools]` of `mise.toml` (it is the only source).
2. Confirm that the relevant stage of the `Dockerfile` is shaped to include that tool.
3. The supply-chain cooldown applies (`make tool-cooldown-gate`). A just-published version falls in the window.

This set of installs installs only from the sources and checksums in `mise.lock` with `MISE_LOCKED`, and does not query the GitHub API for
versions or sources (ADR-0503 decision 2). A tool not in the lock, or a version different from the declaration, fails without being installed. When passing a token,
pass it as a secret, not a build argument (ADR-0503 decision 12) —— build arguments remain in the image history.
