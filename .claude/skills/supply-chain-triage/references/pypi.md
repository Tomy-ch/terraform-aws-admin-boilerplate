# Evidence collection — PyPI (uv)

Read this together with the axis definitions in `SKILL.md`. The PyPI side of this repository is the
`python_tools` image and the host venv: [`python/graphify.in`](../../../../python/graphify.in) holds
the direct dependency, whose version is a copy of `mise.toml`, and
[`python/pylock.graphify.toml`](../../../../python/pylock.graphify.toml) pins every transitive
dependency by version, wheel filename, sha256 and upload time. Two windows meet here, and which one
caught the candidate decides what the triage is for:

| Caught by | What it covers | What a triage feeds |
| --- | --- | --- |
| `make tool-cooldown-gate` | the direct dependency, declared as a `pypi:` key in `mise.toml` | the `reason` of a dated `.github/tool-cooldown-bypass.toml` entry |
| the transitive window of `make py-lock` (`--exclude-newer`), re-checked offline by `make py-lock-check` | the transitive dependencies resolved into the lockfile | nothing to override — see the wall below |

**The transitive window has no per-version exemption in this repository.** `make py-lock` exempts
only the direct dependencies read from `python/graphify.in`, and `make py-lock-check` fails a
transitive wheel uploaded inside the window. A LOW score on a transitive candidate means "safe to
take once it ages", not "take it now".

Never install the candidate: no `pip install`, `uv pip install`, `uv tool install` or `pipx`. Only
wheels are accepted here, so no build backend runs, but importing the package runs its code. Read the
metadata and unzip the wheel instead.

Set up:

```sh
PKG=<package>          # e.g. graphifyy
CAND=<candidate>       # e.g. 0.9.131
BASE=<baseline>        # the version in python/pylock.graphify.toml
WORK="$SCRATCH/pypi-$PKG"; mkdir -p "$WORK"; cd "$WORK"
curl -fsSL "https://pypi.org/pypi/$PKG/json" > meta.json
jq -r --arg c "$CAND" --arg b "$BASE" '[$c, $b][] as $v | "\($v) \(.releases[$v] | map(.upload_time_iso_8601) | min)"' meta.json
```

## Axis P — publisher

PyPI's JSON does not name the uploader. The publisher is visible only through the provenance of a
Trusted Publisher upload (PEP 740), per file:

```sh
FILE=$(jq -r --arg v "$CAND" '.releases[$v][] | select(.packagetype == "bdist_wheel") | .filename' meta.json | head -1)
# 404 は「provenance を持たない」の意味である（取得の失敗ではない）
curl -fsS "https://pypi.org/integrity/$PKG/$CAND/$FILE/provenance" -o prov.json \
  && jq '.attestation_bundles[].publisher' prov.json || echo "no provenance"
```

- Compare the publisher (repository and workflow) with the baseline's. A different repository or
  workflow on the candidate is the finding.
- No provenance on either version leaves the axis `?`, not `0`.

## Axis A — artifact versus source

- A provenance bundle names the source repository and commit that built the wheel. Confirm the
  commit is on the upstream default branch (`gh api repos/<owner>/<repo>/compare/<default>...<sha>`).
- Without provenance, compare the wheel's contents with the tagged source (Axis D). If neither is
  possible, the axis is `?`.
- The lockfile's sha256 proves the bytes did not change after the lock was written; it says nothing
  about how they were produced.

## Axis D — what actually changed

```sh
for v in "$BASE" "$CAND"; do
  url=$(jq -r --arg v "$v" '.releases[$v][] | select(.packagetype == "bdist_wheel") | .url' meta.json | head -1)
  mkdir -p "$v" && curl -fsSLo "$v.whl" "$url" && unzip -q -o "$v.whl" -d "$v"
done
diff -ruN "$BASE" "$CAND" > range.diff; wc -l range.diff
grep -nE '^\+.*(subprocess|os\.system|eval\(|exec\(|base64|urllib|requests\.|socket|https?://[0-9]+\.|GITHUB_TOKEN|\.pth)' range.diff | head -40
```

- The wheel is what runs. A change in shipped files with no matching change in the upstream source
  for the same range is the highest-signal finding — score `3`.
- A new top-level `*.pth` file runs on every interpreter start in the venv; treat it as a `3` until
  explained.
- graphify reads repository files and needs no network for the AST extraction this repository uses;
  a new outbound call is disproportionate.

## Axis S — dependency and capability surface

```sh
for v in "$BASE" "$CAND"; do
  sed -n '/^Requires-Dist:/p' "$v"/*.dist-info/METADATA > "$v.requires.txt"
  cat "$v"/*.dist-info/entry_points.txt > "$v.entry.txt" 2>/dev/null || : > "$v.entry.txt"
done
diff "$BASE.requires.txt" "$CAND.requires.txt"; diff "$BASE.entry.txt" "$CAND.entry.txt"
```

- New dependencies are new candidates. Each one enters the lockfile and is caught by the same
  transitive window; name them in the report.
- A dependency that ships only an sdist fails `make py-lock` by design (`--only-binary :all:`); report
  it as the reason the lock cannot move, not as something to work around.

## Reporting notes

- **Exposure**: on the host the tool runs from `tmp/python-tools/venv` with the developer's
  privileges on a workstation holding repo write access; in the container it runs with the repository
  mounted. Report it as dev-time with repository write access in reach, not as build-time only.
- When `make py-lock` was refused, say which package and version uv named, and that the answer is
  to wait for the window or to pin the direct dependency to a version whose tree is aged.
