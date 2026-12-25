# Running Codex (shared procedure)

This is the procedure for running Codex CLI (a model from a different company than the implementer's) once, as a read-only
stage. It owns the prerequisite check, model selection, extracting the tree Codex reads, the reading-scope rule, starting and
timeout, and cleanup. **What Codex reads and what it returns are owned by the caller** — for the reviews (`/impl-review`,
`/test-review`) by `.claude/skills/impl-review/references/codex-reviewer.md`, and for the planning stage by the body of
`/impl-issue`.

## 1. Prerequisite check

```sh
command -v codex
```

If it is not found, skip the Codex stage and write "未実行（codex が PATH に無い）" in the caller's report.
**Do not install it yourself** (`AGENTS.md` *Introducing tools*) — its absence is a finding to report.

## 2. Model selection (choose by difficulty)

- If the caller names a model with `--codex-model <model>`, use it and do not ask.
- If it is `--codex-model none`, do not use Codex and do not ask. Write "未実行（呼び出し側が使わないと指定）" in the
  report.
- Without an explicit choice, **pick one recommendation from the content of the change, with a reason**, put it as the
  first option, and ask. When to ask is owned by the caller.

| Recommendation | Changes it fits |
| --- | --- |
| `gpt-6.2-astra` (high) | Permission changes such as IAM, Key Policy, Bucket Policy, SCP / changes to an exemption or a verdict of a check (rego, the Go checks in `scripts/`) / changes that cross the boundary of several accounts or use cases / changes that involve changing an ADR decision / large diffs |
| `gpt-6.2-sol` (low) | Documentation only / comments or naming / a small fix closed inside one module / adding tests only |

**When in doubt, recommend `gpt-6.2-astra`.** The cost of a miss is larger than the cost of the heavier model. If even
one high-side criterion fits, recommend the high side, even when part of the change fits the low side.

```text
質問: Codex（別の会社のモデル）をどのモデルで実行しますか？
選択肢:
  - <推奨のモデル>（推奨: <目安のどれに当たったかを1文で>）
  - <もう一方のモデル>
```

Put the chosen model in the report, with the reason for the recommendation (or the fact that the caller specified it).

## 3. The tree Codex reads

`tmp/` is gitignored and can hold unmasked values (plan output, logs). Avoid git worktrees as well — their `.git` points
to the original repository and leads to the stash, unpushed refs and the original `tmp/`. Have Codex read
**a tree with no `.git`, holding only the tracked files of the fixed head, extracted with `git archive`**.

Shell variables do not survive between Bash calls. Do the preparation in **one Bash call**, and write the absolute paths
it prints into later calls and instructions **as literal strings, in single quotes**. `<HEAD_SHA>` is the SHA of the
commit the caller fixed (do not re-read `HEAD` — if a commit lands during preparation, Claude and Codex see different
versions). `<name>` is the caller's name (`impl-review`, for example).

```sh
set -euo pipefail
REPO=$(git rev-parse --show-toplevel)
HEAD_SHA='<HEAD_SHA>'
git -C "$REPO" cat-file -e "$HEAD_SHA^{commit}"
WORK=$(mktemp -d "${TMPDIR:-/tmp}/codex-run.XXXXXX")
echo "WORK=$WORK"
git -C "$REPO" ls-tree -r -z --name-only "$HEAD_SHA" > "$WORK/files.txt"
if grep -zEq '(^|/)tmp/' "$WORK/files.txt"; then echo "head が tmp/ を追跡している" >&2; exit 1; fi
mkdir "$WORK/tree"
git -C "$REPO" archive "$HEAD_SHA" | tar -x -C "$WORK/tree"
if git -C "$WORK/tree" rev-parse --git-dir > /dev/null 2>&1; then echo "木から git のリポジトリへ辿れる" >&2; exit 1; fi
mkdir -p "$REPO/tmp/skills/reviews/codex"
RUN_DIR=$(mktemp -d "$REPO/tmp/skills/reviews/codex/<name>.XXXXXX")
echo "RUN_DIR=$RUN_DIR"
```

- **If the exit code is not 0, do not start Codex.** Remove the tree in §6 and write "未実行（<標準エラーの1行>）" in the
  report. It stops when:
  - A tracked `tmp/` exists anywhere in the tree. gitignore only excludes untracked files, and a `tmp/` committed by
    mistake is extracted into the tree. Read the list with `-z` — the default output quotes non-ASCII paths like
    `"tmp/\…"`, so the line starts with `"` and slips past the check.
  - The tree leads to a git repository (`TMPDIR` points inside the repository). The original repository is readable
    through an ancestor `.git`.
  - `git archive` failed midway (`pipefail` catches it).
- Do not delete anything inside the preparation. Claude Code's safety check stops a deletion that names its target by a
  variable. Delete in §6, writing the path the preparation printed as a literal string. That is why `WORK` is printed
  right after it is created.
- Put the instructions, the result and the log in the **per-run** `RUN_DIR` (gitignored). With a fixed path, two
  parallel runs overwrite each other's instructions and results.
- Files marked `export-ignore` in `.gitattributes` are dropped from the `git archive` tree. If you add such a mark,
  Codex cannot read those files.

**Residual risk: nothing technically stops reading.** `-s read-only` stops writes, but reads reach the whole file system.
Only the instructions (§4) keep Codex to its reading scope. The tree is separated so that reading as instructed does not
hit secrets.

## 4. Reading-scope rule

Always put these two items in the caller's instructions.

```text
- ファイルを一切変更しないでください。コマンドは読み取りだけにしてください。
- 読んでよいのは、いまの作業ディレクトリ（.git の無い木）と、この指示が名指しした木の外のファイル
  だけです。tmp/、.git、それ以外の木の外のファイルは読まないでください。git stash、git log --all
  など、元のリポジトリへ辿る git のコマンドも使わないでください。
```

## 5. Starting

Put the instructions in `prompt.md` in `RUN_DIR` (the caller assembles them). Fill in the paths §3 printed, the model
decided in §2 and the timeout in seconds, each in single quotes.

### Pre-send scan

The tree holds only tracked files, but the instructions and any file copied from outside the tree for Codex to read (the
issue body for `/impl-issue`, for example) can contain **strings that never passed the repository's checks**, such as an
issue body or a PR body. Before starting, run them through the secret scan and the detection of 12-digit numbers (a
suspected AWS account ID). `<files-to-read>` lists the files outside the tree that the instructions name (omit it if
there are none). `<diff-file>` is the review's `diff.patch`, and it goes through the secret scan only (omit it if
there is none).

```sh
set -euo pipefail
REPO=$(git rev-parse --show-toplevel)
command -v gitleaks > /dev/null
for f in '<RUN_DIR>/prompt.md' <files-to-read> <diff-file>; do
  gitleaks dir --no-banner --redact --exit-code 1 --ignore-gitleaks-allow --config "$REPO/.gitleaks.toml" "$f" || { echo "秘密の走査が検出したか、走査が失敗した: $f" >&2; exit 1; }
done
for f in '<RUN_DIR>/prompt.md' <files-to-read>; do
  rc=0; grep -Eq '(^|[^0-9])[0-9]{12}([^0-9]|$)' "$f" || rc=$?
  case $rc in
    0) echo "12桁の数字が在る: $f" >&2; exit 1 ;;
    1) ;;
    *) echo "12桁の数字の検出が失敗した: $f" >&2; exit 1 ;;
  esac
done
```

- **If the exit code is not 0, do not start Codex.** A detection, a missing `gitleaks` and a failed scan all stop it the
  same way — do not send what could not be checked. Remove the tree in §6 and write "未実行（<標準エラーの1行>）" in the
  report. Return the judgment of what to mask to a human (the caller states the detection in that run's report).
- `--redact` keeps the detected value itself out of the output.
- `--ignore-gitleaks-allow` disables any `gitleaks:allow` marker placed on a line ([ADR-0302](../../../../docs/adr/0302-secret-leak-detection.md) decision 9).
  Anyone can write an issue body, so do not send a marked line as is.
- Read `grep`'s no-match (1) and read failure (2 or more) separately. Placed in an `if` condition, a failure blends into
  no-match and a file that could not be checked is sent.
- Run the secret scan on the diff file as well. The review runs right after the commit, before the pre-push scan
  (`make secret-scan`), so content not yet on origin has passed no scan. That content of the tree is in the diff. Do not
  run the 12-digit detection on it — tracked files hold 12-digit IDs as test fixtures, and the tree holds the same values.

### Start command

```sh
cd '<WORK>/tree' && perl -e 'my $t = shift; $t =~ /^[1-9][0-9]*$/ or die "時間切れの秒数が不正: $t\n"; my $p = fork // die; if (!$p) { setpgrp(0, 0); exec @ARGV or die } $SIG{ALRM} = sub { kill "TERM", -$p; sleep 5; kill "KILL", -$p; exit 142 }; alarm $t; waitpid($p, 0); my $s = $?; alarm 0; kill "TERM", -$p; exit($s & 127 ? 128 + ($s & 127) : $s >> 8)' \
  '<seconds>' codex exec --skip-git-repo-check -m '<model>' -s read-only -c approval_policy='"never"' \
  -o '<RUN_DIR>/out.md' - < '<RUN_DIR>/prompt.md' > '<RUN_DIR>/log.txt' 2>&1; rc=$?; echo "codex exit=$rc"; exit $rc
```

- `--skip-git-repo-check` is required. The tree has no `.git`. In codex-cli 0.174.0, `codex exec --help` describes this
  flag as "Allow running Codex outside a Git repository".
- `codex exec review --base` cannot be combined with custom instructions (confirmed with codex-cli 0.174.0). The
  instructions go through the standard input of `codex exec`.
- `perl` starts codex in a **new process group** and stops the whole group once `<seconds>` has passed. Stopping only the
  codex process leaves the commands it started running in the tree. On a normal exit too, it stops whatever remains in
  the group. `perl` ships with macOS.
- `<seconds>` is the timeout in seconds, decided by the caller. Without one, use `900` (15 minutes). If it is not a positive
  integer, `perl` exits with 255 without starting codex, which counts as a failure in the table below.
- Start it with Bash's `run_in_background` and wait for the completion notice.

The verdict is decided uniquely by the exit code and the result.

| `codex exit` | `out.md` | Verdict |
| --- | --- | --- |
| 142 | Any | Timeout |
| 0 | The form the caller asked for | Done |
| 0 | Missing, empty, or not the form asked for | Failure |
| Anything else | Any | Failure |

Report a failure or a timeout with the path of the log. **Never count a run that could not inspect as "done".** What to do
next (continue with Claude only, rerun with Claude) is owned by the caller.

## 6. Cleanup

Remove the tree whether the run succeeded or not. First confirm that everything has stopped.

```sh
pgrep -fl '<RUN_DIR>'; lsof +D '<WORK>/tree'
```

If neither prints anything, remove it. If either prints something, do not remove it, and report the processes and paths.

```sh
rm -rf '<WORK>'
```

The instructions, the result and the log remain in `RUN_DIR` (gitignored).
