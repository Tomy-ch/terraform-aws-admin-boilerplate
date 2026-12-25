# Codex reviewer (the Codex stage of `/impl-review` and `/test-review`)

`/impl-review` and `/test-review` run Codex CLI as one **additional finder** beside the Claude finders
(`adversarial-reviewer`). How to run it (prerequisite check, model criteria, tree extraction, reading scope, starting and
timeout, cleanup) is owned by `.claude/skills/impl-review/references/codex-run.md`. This document owns the parts specific
to review — when to run it, how to hand over the diff and the lenses, how to treat the findings, and the report. Only the
choice of which lens sections to hand over sits in each skill's body. Do not copy this into the two skills.

## Why add it

Whichever Claude model is chosen in Step 0, the finders, the verifiers and the implementer share one company's training,
and their habits of missing things can overlap. **Adding a model from a different company than the implementer's as a
finder reduces that overlap of bias.** Codex is a finder, not a judge — its findings go through `review-verifier` just
like the Claude finders' findings, and are never adopted as is.

## 1. When to run it, and when to ask for the model

Codex reads **only the committed head** (`codex-run.md` §3). It cannot read working-tree changes.

- **Ask for the model only once, for a scope Codex runs on.** If `--codex-model <model>` / `none` is passed, do not ask
  (`codex-run.md` §2). If `codex` is not on PATH, do not ask (§1 of the same).
- If Codex runs on the default scope (branch comparison, specific paths), put the model question in the same
  `AskUserQuestion` as the scope question. Derive the recommendation from the diff of that default scope. If another
  scope is chosen and the criteria verdict changes, ask again before starting.
- **If the default scope is the working-tree diff, do not add the model question.** Before the first question, say in
  one line: "Codex reads only committed content. To run Codex too, commit and start again." Ask for the model before
  starting only when a scope Codex runs on is chosen. For a run that proceeds on the working-tree diff, write
  "未実行（作業ツリーの差分。commit してから走らせ直す）" in the report.
- Even for a branch comparison or specific paths, if the target files have uncommitted changes
  (`git status --porcelain -- <target>` is not empty), the tree does not contain them. Do not silently have Codex read stale
  content; report it as not run in the same way.
- **In `/test-review`, decide the recommendation by the area of the subject the tests pin.** Even when the change is
  tests only, if those tests pin a permission or a check's verdict, it fits the high side of `codex-run.md` §2. Lean to
  the low side as "adding tests only" only when the subject pinned fits none of the high-side criteria.

## 2. Preparing the diff and the lenses

Fix `<HEAD_SHA>` as `git rev-parse HEAD` at the moment the scope is confirmed. Cut the diff handed to the Claude finders
at this SHA too — so that both see the same version.

1. Run the preparation of `codex-run.md` §3 (`<name>` is the skill name). It prints `WORK` and `RUN_DIR`.
2. Write `head.md` and `tail.md` into `RUN_DIR` with Write (§3).
3. Run the following preparation in one Bash call. Fill in `<BASE>`, `<target>`, `<heading>` and the paths step 1 printed.

```sh
set -euo pipefail
REPO=$(git rev-parse --show-toplevel)
HEAD_SHA='<HEAD_SHA>'; WORK='<WORK>'; RUN_DIR='<RUN_DIR>'
git -C "$REPO" diff -z --name-only "origin/<BASE>...$HEAD_SHA" > "$RUN_DIR/changed.txt"
if grep -zEq '(^|/)tmp/' "$RUN_DIR/changed.txt"; then echo "差分が tmp/ に触れている" >&2; exit 1; fi
git -C "$REPO" diff "origin/<BASE>...$HEAD_SHA" -- <target> > "$WORK/diff.patch"
section() { awk -v h="$2" 'index($0, h) == 1 { p = 1; print; next } p && /^## / { exit } p' "$1"; }
: > "$RUN_DIR/lens.md"
for h in '<heading>' '<heading>'; do
  section "$WORK/tree/.claude/skills/<skill>/SKILL.md" "$h" > "$RUN_DIR/lens.part"
  if [ ! -s "$RUN_DIR/lens.part" ]; then echo "観点の節を抜き出せない: $h" >&2; exit 1; fi
  cat "$RUN_DIR/lens.part" >> "$RUN_DIR/lens.md"
done
cat "$RUN_DIR/head.md" "$RUN_DIR/lens.md" "$RUN_DIR/tail.md" > "$RUN_DIR/prompt.md"
```

- **If the diff touches `tmp/`, do not start Codex.** A value committed to the base by mistake and removed at the head is
  absent from the tree, but it travels in plain text as a removed line of the diff. Remove the tree in `codex-run.md` §6
  and report it as not run.
- `<target>` is the target the skill narrowed from the scope. `/test-review` narrows it to the target test files and their
  subjects — handing over the whole diff would also let Codex read values outside the list. `/impl-review` uses `.`
  (the whole diff). For a specific-paths scope, do not create `diff.patch`; write the list of paths in `head.md`.
- Extract the lenses from the `SKILL.md` inside the extracted tree, that is, the `<HEAD_SHA>` version. Do not mix in
  uncommitted changes from the original working tree.
- **Check each section, one at a time, for being non-empty.** If one heading is renamed, that lens goes missing while the
  other sections keep `lens.md` non-empty. Each skill names the headings to hand over (with one heading, the `for` list
  has one word too).
- If the exit code is not 0, do not start Codex. Remove the tree in `codex-run.md` §6 and report
  "未実行（<標準エラーの1行>）".

## 3. The instruction file

`prompt.md` is `head.md`, `lens.md` and `tail.md` joined in that order.

1. `head.md` — the `Preamble` below, the target, and the intent of the change
   - Target: for a branch comparison, "the diff is `<WORK>/diff.patch`"; for specific paths, the list of those paths. If
     the skill narrowed the target from the scope (the target test files and their subjects for `/test-review`),
     **hand over that list too, and keep Codex from looking outside it.**
   - Intent of the change: 1-3 sentences from the PR title and body and the commit subjects. Attach it as "the
     implementer's claim".
2. `lens.md` — the relevant sections of each skill's body, **extracted, not copied** (§2). The body is the canonical
   definition; a summary written here would be a second definition.
3. `tail.md` — the two items of `codex-run.md` §4, the `Output rules` below, and the one-sentence "failure scenario" each
   skill specifies

Preamble:

```text
あなたは独立したレビュアーです。実装者は別のモデルであり、その説明・コメント・commit message を
信用せず、コードと文書から自分で確かめてください。いまの作業ディレクトリは、レビュー対象の head を
取り出した木です（.git はありません）。規約の正本は木の直下の AGENTS.md と docs/adr/README.md です。
変更が触れる ADR は docs/adr/ と usecases/<use-case>/docs/adr/ から開いて読んでください。

この後に、このリポジトリのレビュースキルが定める観点の節を、そのまま埋めます。subagent の起動や
モデルの指定など段取りの記述は無視し、観点の定義として使ってください。
```

Output rules:

```text
- 各指摘に、重大度（high / medium / low）、場所（path:行）、根拠（何を読んでそう判断したか）、
  失敗の筋書き（下に指定する形）を書いてください。
- 確かめきれないものは「未確認」と明記してください。
- 好みや言い回しの指摘は出さないでください。
- 出力は日本語で、番号付きの指摘の一覧だけを返してください。指摘が無ければ「指摘なし」とだけ
  書いてください。
```

The pre-send scan, starting, verdict and cleanup follow `codex-run.md` §5 and §6. The scan covers `prompt.md` (because the
intent of the change copies the PR body) and, if created, `<WORK>/diff.patch` (listed under `<diff-file>`). The "form
asked for" in the §5 verdict is a numbered list of findings or "指摘なし" ("差分を取得できませんでした" is a failure).
Start Codex **in the same message** that starts the Claude finders, and wait for it to finish before moving to the
verifier stage. On a failure or a timeout, **continue with the Claude finders' results only. Never drop it silently** —
the report's `Codex:` line states what that run lacked.

## 4. Treating the findings

1. Split the result file into one finding per number and mark its origin `Codex`. If it says "指摘なし", there are 0.
   Drop findings that point outside the target handed over in §3, and keep their count in the report as "out of scope".
2. Assign each to one of the skill's lenses. Use the skill's own report order and severity scale — Codex's high / medium /
   low is material for mapping onto the assigned scale.
3. Run them through the same dedup as the Claude finders' findings. When both raise the same fact, fold it into one and
   mark its origin `両方`. **Two independent finders reaching the same defect is evidence that raises confidence.**
4. Hand them to `review-verifier` **exactly as** the Claude finders' findings (same model, same skepticism rules). Hand
   over the findings Codex marked "未確認" too — checking them is the verifier's job.
5. Treat CONFIRMED / PLAUSIBLE / REFUTED by each skill's rules. Do not loosen or tighten the bar because a finding came
   from Codex.

## 5. What goes in the report

Add the following at the top of each skill's report.

```text
Codex: <model>（<推奨の理由 / 呼び出し側の指定>） / 完了・指摘 <n> 件（範囲外 <k> 件を除く） | 未実行（<理由>） | 失敗（<理由>） | 時間切れ
finder の由来: Claude のレンズ <a> 件 / Codex <b> 件 / 両方 <c> 件（dedup 後）
verifier の判定（由来別）: CONFIRMED Claude <x>・Codex <y>・両方 <z> / PLAUSIBLE ... / REFUTED ...
```

Attach `由来: <レンズ名> / Codex / 両方` to each finding. Origins are counted separately so that, over repeated runs, you
can judge whether the Codex stage pays off — whether it produces CONFIRMED findings that Claude alone did not.
