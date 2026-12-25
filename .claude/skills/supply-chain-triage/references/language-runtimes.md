# Evidence collection — language runtimes (`core:go` / `core:node` / `core:python`)

Read this together with the axis definitions in `SKILL.md`. The candidate here is a runtime declared
as a `core:` key in `mise.toml`, caught by `make tool-cooldown-candidate` (before `mise.toml` is
edited) or `make tool-cooldown-gate` (on the pull request). The window counts from the date on
go.dev's release page (the next day, 00:00 UTC) for Go, from the `nodejs/node` Release for Node, and
from the `release_date` of python.org's release record for Python
(the `tool-cooldown/` row of `scripts/README.md`).

What sets runtimes apart from modules and packages:

- **The artifact is a prebuilt toolchain that runs everything else.** A compromised runtime does not
  need an install hook; it is the compiler and the interpreter. The baseline is therefore always
  the version the caller keeps, and the move is usually a patch release on the same minor line.
- **The publisher is a project, not an account.** Releases are cut by a small, named release team on
  a fixed cadence. A release outside that team or that cadence is the P finding.
- **A missing publish time is not a window question.** If `tool-cooldown` could not read the
  publish time, a bypass does not apply and no triage score changes that — the source has to be
  restored first. Triage here answers only "the version is inside the window".

Never execute the candidate: do not install it with mise, do not run a downloaded `go` / `node` / `python`
binary, do not build Go from source (`gorebuild` included — it runs the candidate's build).
Download and read only.

Set up:

```sh
RT=<go|node|python>
PLATFORM=<os-arch>     # the host mise installs for: go darwin-arm64 / linux-amd64, node darwin-arm64 / linux-x64
CAND=<candidate>       # e.g. 1.27.5 / 26.14.0
BASE=<baseline>        # see below — never read it from a mise.toml that already carries CAND
WORK="$SCRATCH/rt-$RT-$CAND"; mkdir -p "$WORK"
git show "<base-ref>:mise.toml" | grep -nE "^\"?(core:)?$RT\"? *="   # from the repository root
```

The baseline is the pin before the move: the `mise.toml` on the working branch when
`make tool-cooldown-candidate` held the candidate (it runs before the edit), or the `mise.toml` at the
base revision when the pull request's `make tool-cooldown-gate` held it. If the base has no
declaration for the runtime, there is no baseline, and D is `?`.

Read the diff from a local clone of the source, not the API's compare view, which truncates. The
clones are partial and read only; nothing in them is built or run.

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
FILE="go$CAND.$PLATFORM.tar.gz"   # what mise fetches on this host
curl -fsSL 'https://go.dev/dl/?mode=json&include=all' | jq -r --arg f "$FILE" '.[].files[] | select(.filename == $f) | .sha256' > "$WORK/want.sha256"
curl -fsSLo "$WORK/$FILE" "https://dl.google.com/go/$FILE"
shasum -a 256 "$WORK/$FILE"; cat "$WORK/want.sha256"
curl -fsS "https://sum.golang.org/lookup/golang.org/toolchain@v0.0.1-go$CAND.$PLATFORM"
gh api "repos/golang/go/compare/release-branch.go${CAND%.*}...go$CAND" -q '.status, .behind_by'
```

- The downloaded archive must hash to the go.dev list's `sha256`. That list comes from the same
  origin as the download, so a match proves the bytes mise would install are the bytes Google
  lists, not where they came from. Do not score A on it alone.
- The toolchain distributed through the module proxy (`golang.org/toolchain`) is recorded in
  `sum.golang.org`, which proves that zip was not swapped after publication — the same narrow claim
  as for modules (`references/go-modules.md` Axis A). It is a different package of the same
  release, not the archive above.
- The tag must point at a commit on `release-branch.goX.Y`: the compare status is `behind` or
  `identical`. `diverged` or `ahead` means the tag is off the branch, which is a `3`.
- Go's toolchains are built reproducibly, but verifying that means rebuilding, which this skill
  does not do. Say so rather than scoring it.

### Axis D — what actually changed

```sh
git clone -q --filter=blob:none --no-checkout --single-branch -b "release-branch.go${CAND%.*}" https://go.googlesource.com/go "$WORK/go"
cd "$WORK/go"
git log --oneline "go$BASE..go$CAND"
git diff --stat "go$BASE" "go$CAND" | tail -5
git diff "go$BASE" "go$CAND" > "$WORK/go.diff" && wc -l "$WORK/go.diff"   # a non-zero exit means D is ?
```

- Read `go.diff` in full, vendored trees included; it is the evidence D is scored on. If `git diff`
  failed (a tag that does not resolve, a blob that could not be fetched), or the diff is too large to
  read, D is `?`, not `0`.
  Search it for the compromise signatures in `SKILL.md` as well.
- A minor release is a list of cherry-picks, each `[release-branch.goX.Y]` with a `Fixes #N`/
  `Updates #N` line. Match them against the release page's line for the candidate and its milestone
  (`https://github.com/golang/go/issues?q=milestone:Go$CAND`). A commit with no issue, or a change
  under `src/cmd/dist`, `src/cmd/go/internal/toolchain`, `misc/` or the release scripts that the
  notes do not mention, is the D finding.

### Axis S — surface

A minor release adds no dependencies. Check that `src/go.mod` / `src/cmd/go.mod` moved only by the
vendored `golang.org/x/*` bumps the notes name:

```sh
git diff --stat "go$BASE" "go$CAND" -- 'src/go.mod' 'src/cmd/go.mod' 'src/vendor' 'src/cmd/vendor'
```

## Node

### Axis P — publisher (Node)

```sh
gh api "repos/nodejs/node/releases/tags/v$CAND" -q '{author: .author.login, published_at}'
AT=<published_at of the candidate>
gh api --paginate "repos/nodejs/node/releases?per_page=100" -q '.[] | select(.draft == false and (.published_at | type) == "string" and (.tag_name | startswith("v'"${CAND%%.*}"'.")) and .published_at < "'"$AT"'") | .author.login'   # a non-zero exit means P is ?
```

- The Release author should be one who cut a release on the same major line before the candidate.
  A login that never did is the finding; read A before scoring it, because the signing key is what
  ties a person to the release team. If `gh api` exits non-zero, the partial list is not evidence
  and P is `?`.

### Axis A — artifact versus source (Node)

```sh
FILE="node-v$CAND-$PLATFORM.tar.gz"   # what mise fetches on this host
curl -fsSLo "$WORK/pubring.kbx" https://github.com/nodejs/release-keys/raw/HEAD/gpg/pubring.kbx
curl -fsSLo "$WORK/SHASUMS256.txt.asc" "https://nodejs.org/dist/v$CAND/SHASUMS256.txt.asc"
curl -fsSLo "$WORK/$FILE" "https://nodejs.org/dist/v$CAND/$FILE"
gpgv --keyring="$WORK/pubring.kbx" --output "$WORK/SHASUMS256.txt" < "$WORK/SHASUMS256.txt.asc"
cd "$WORK" && grep " $FILE\$" SHASUMS256.txt | shasum -a 256 -c -
```

- `SHASUMS256.txt.asc` is signed by a releaser's key. A good signature from a key in the
  `nodejs/release-keys` keyring, plus the archive matching its line, ties the bytes mise would
  install to the release team; record which key signed. A bad signature, a signer outside the
  keyring, or a mismatched archive is a `3`. If `gpgv` is not on PATH, A is `?`.
- The signature ties the artifact to the release team, not to a source commit. Check that the tag
  points at a commit on the `vN.x` release line as well:
  `gh api "repos/nodejs/node/compare/v${CAND%%.*}.x...v$CAND" -q .status` is `behind` or `identical`.

### Axis D — what actually changed (Node)

```sh
git clone -q --filter=blob:none --no-checkout --single-branch -b "v${CAND%%.*}.x" https://github.com/nodejs/node "$WORK/node"
cd "$WORK/node"
gh api "repos/nodejs/node/releases/tags/v$CAND" -q .body > "$WORK/notes.md"
git log --oneline "v$BASE..v$CAND"
git diff --stat "v$BASE" "v$CAND" | tail -5
git diff "v$BASE" "v$CAND" > "$WORK/node.diff" && wc -l "$WORK/node.diff"   # a non-zero exit means D is ?
```

- Read `node.diff` and `notes.md` in full, `deps/` included. If `git diff` failed, or the diff is
  too large to read (a minor release with a V8 or OpenSSL update usually is), D is `?`, not `0`.
- Read the release notes against the commit list. Updates under `deps/` (V8, OpenSSL, npm, undici)
  are normal; a `deps/` change the notes do not name, or a change under `tools/` touching the
  release or signing scripts, is the D finding.

### Axis S — surface (Node)

Node bundles npm and corepack. A release that changes the bundled `deps/npm` or `deps/corepack`
version is a surface change; check that the notes name it.

## Python

mise installs Python from the prebuilt python-build-standalone archives
(the url of `tools.python` in `mise.lock`), while the window counts from python.org's release record. The
two are different artifacts: the CPython release is the source, the archive is a third-party build
of it.

```sh
curl -fsS "https://www.python.org/api/v2/downloads/release/?name=Python%20$CAND" \
  | jq '.[] | {name, is_published, pre_release, release_date, release_notes_url}'
```

- **P**: CPython releases are cut by the release manager of that minor line. A release cut or signed
  by someone else is the finding. The python-build-standalone archive carries a
  GitHub artifact attestation (`provenance` in `mise.lock`); confirm it names the
  `astral-sh/python-build-standalone` repository.
- **D**: the changelog is `release_notes_url`. A patch release that is not a scheduled bugfix or a
  security release named in the changelog is a `2` until explained.
- **A**: the archive is a third-party build, not the CPython source tarball. Beyond the attestation
  above, nothing ties its bytes to the CPython source, and the axis is `?`.

## What this cannot answer

- Whether the binaries were built from the tagged source — neither project publishes provenance for
  the downloads that mise uses, and rebuilding is out of scope. A is answered for "who signed / was
  it swapped after publication", not for "built from this commit".
- A runtime that is not `go` or `node` has no recipe here. `tool-cooldown` fails it as unresolved,
  so a triage is never the thing that lets it in.
