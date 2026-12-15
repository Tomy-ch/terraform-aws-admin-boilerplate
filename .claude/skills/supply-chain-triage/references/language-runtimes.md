# Evidence collection — language runtimes（`core:go` / `core:node`）

Read this together with the axis definitions in `SKILL.md`. The candidate here is a runtime declared
as a `core:` key in `mise.toml`, caught by `make tool-cooldown-candidate` (before `mise.toml` is
edited) or `make tool-cooldown-gate` (on the pull request). The window counts from the date on
go.dev's release page (the next day, 00:00 UTC) for Go and from the `nodejs/node` Release for Node
（`scripts/README.md` の `tool-cooldown/` の行）.

What sets runtimes apart from modules and packages:

- **The artifact is a prebuilt toolchain that runs everything else.** A compromised runtime does not
  need an install hook; it is the compiler and the interpreter. The baseline is therefore always
  the version in `mise.toml`, and the move is usually a patch release on the same minor line.
- **The publisher is a project, not an account.** Releases are cut by a small, named release team on
  a fixed cadence. A release outside that team or that cadence is the P finding.
- **A missing publish time is not a window question.** If `tool-cooldown` could not read the
  publish time, a bypass does not apply and no triage score changes that — the source has to be
  restored first. Triage here answers only "the version is inside the window".

Never execute the candidate: do not install it with mise, do not run a downloaded `go` / `node`
binary, do not build Go from source (`gorebuild` included — it runs the candidate's build).
Download and read only.

Set up:

```sh
RT=<go|node>
CAND=<candidate>       # e.g. 1.27.5 / 26.14.0
BASE=<baseline>        # the version in mise.toml
WORK="$SCRATCH/rt-$RT-$CAND"; mkdir -p "$WORK"; cd "$WORK"
```

## Go

### Axis P — publisher

```sh
curl -fsSL https://go.dev/doc/devel/release | grep -nE "go$CAND|go$BASE" | head
gh api "repos/golang/go/commits/go$CAND" -q '{author: .commit.author.name, committer: .commit.committer.name, date: .commit.committer.date}'
gh api "repos/golang/go/commits/go$BASE" -q '{author: .commit.author.name, committer: .commit.committer.name}'
```

- The release commit is the `[release-branch.goX.Y] goX.Y.Z` version bump, authored and committed by
  the release automation (`Gopher Robot`). The same identity as the baseline's is continuity; a human
  or unfamiliar name on the release commit is the finding.
- Minor releases land on a monthly rhythm, often with security fixes pre-announced on the
  golang-announce list. An unannounced release out of rhythm is not a compromise by itself — read D.

### Axis A — artifact versus source

```sh
curl -fsSL 'https://go.dev/dl/?mode=json&include=all' | jq --arg v "go$CAND" '.[] | select(.version == $v) | .files[] | {filename, sha256}' | head -40
curl -fsS "https://sum.golang.org/lookup/golang.org/toolchain@v0.0.1-go$CAND.linux-amd64"
gh api "repos/golang/go/git/ref/tags/go$CAND" -q .object.sha
gh api "repos/golang/go/compare/release-branch.go${CAND%.*}...go$CAND" -q '.status, .behind_by'
```

- The `sha256` in the go.dev list comes from the same origin as the download. It proves integrity in
  transit, not provenance. Do not score A on it alone.
- The toolchain distributed through the module proxy (`golang.org/toolchain`) is recorded in
  `sum.golang.org`, which proves those zips were not swapped after publication — the same narrow
  claim as for modules (`references/go-modules.md` Axis A).
- The tag must point at a commit on `release-branch.goX.Y`: the compare status is `behind` or
  `identical`. `diverged` or `ahead` means the tag is off the branch, which is a `3`.
- Go's toolchains are built reproducibly, but verifying that means rebuilding, which this skill
  does not do. Say so rather than scoring it.

### Axis D — what actually changed

```sh
gh api "repos/golang/go/compare/go$BASE...go$CAND" -q '.commits[] | .commit.message | split("\n")[0]' | head -60
gh api "repos/golang/go/compare/go$BASE...go$CAND" -q '.files[] | .filename' | head -80
```

- A minor release is a list of cherry-picks, each `[release-branch.goX.Y]` with a `Fixes #N`/
  `Updates #N` line. Match them against the release page's line for the candidate and its milestone
  (`https://github.com/golang/go/issues?q=milestone:Go$CAND`). A commit with no issue, or a change
  under `src/cmd/dist`, `src/cmd/go/internal/toolchain`, `misc/` or the release scripts that the
  notes do not mention, is the D finding.

### Axis S — surface

A minor release adds no dependencies. Check that `src/go.mod` / `src/cmd/go.mod` moved only by the
vendored `golang.org/x/*` bumps the notes name:

```sh
gh api "repos/golang/go/compare/go$BASE...go$CAND" -q '.files[] | select(.filename | test("go\\.(mod|sum)$|/vendor/")) | .filename'
```

## Node

### Axis P — publisher

```sh
gh api "repos/nodejs/node/releases/tags/v$CAND" -q '{author: .author.login, published_at, target: .target_commitish}'
gh api "repos/nodejs/node/releases/tags/v$BASE" -q '{author: .author.login}'
curl -fsSL https://raw.githubusercontent.com/nodejs/node/main/README.md | sed -n '/^### Release keys/,/^### /p' | head -40
```

- The Release author must be one of the releasers listed under *Release keys* in the README. A name
  outside that list is a `3`.

### Axis A — artifact versus source

```sh
curl -fsSLo "$WORK/pubring.kbx" https://github.com/nodejs/release-keys/raw/HEAD/gpg/pubring.kbx
curl -fsSLo "$WORK/SHASUMS256.txt.asc" "https://nodejs.org/dist/v$CAND/SHASUMS256.txt.asc"
gpgv --keyring="$WORK/pubring.kbx" --output "$WORK/SHASUMS256.txt" < "$WORK/SHASUMS256.txt.asc"
```

- `SHASUMS256.txt.asc` is signed by a releaser's key. A good signature from a key in the
  `nodejs/release-keys` keyring ties the checksums to the release team; record which key signed. A
  bad signature, or a signer outside the keyring, is a `3`. If `gpgv` is not on PATH, A is `?`.
- The signature ties the artifact to the release team, not to a source commit. Check that the tag
  points at a commit on the `vN.x` release line as well:
  `gh api "repos/nodejs/node/compare/v${CAND%%.*}.x...v$CAND" -q .status` is `behind` or `identical`.

### Axis D — what actually changed

```sh
gh api "repos/nodejs/node/compare/v$BASE...v$CAND" -q '.commits | length'
gh api "repos/nodejs/node/releases/tags/v$CAND" -q .body | head -120
gh api "repos/nodejs/node/compare/v$BASE...v$CAND" -q '.files[] | .filename' | grep -E '^(deps/|tools/|\.github/)' | head -40
```

- Read the release notes against the commit list. Updates under `deps/` (V8, OpenSSL, npm, undici)
  are normal; a `deps/` change the notes do not name, or a change under `tools/` touching the
  release or signing scripts, is the D finding.

### Axis S — surface

Node bundles npm and corepack. A release that changes the bundled `deps/npm` or `deps/corepack`
version is a surface change; check that the notes name it.

## What this cannot answer

- Whether the binaries were built from the tagged source — neither project publishes provenance for
  the downloads that mise uses, and rebuilding is out of scope. A is answered for "who signed / was
  it swapped after publication", not for "built from this commit".
- A runtime that is not `go` or `node` has no recipe here. `tool-cooldown` fails it as unresolved,
  so a triage is never the thing that lets it in.
