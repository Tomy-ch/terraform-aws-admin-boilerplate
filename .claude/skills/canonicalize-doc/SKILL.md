---
name: canonicalize-doc
description: >-
  Create or sync the English-canonical `X.md` / Japanese-translation `X.ja.md` pair that ADR-0701 決定6-7 require for every Markdown document — ADRs, READMEs, `docs/**`, skills, agent definitions, `AGENTS.md`. Two directions: migrate (move today's Japanese into `X.ja.md` with `git mv`, then write the English `X.md`) and sync (the canonical changed; bring `X.ja.md` back in line). It keeps headings, code blocks, link targets, generated regions and markers 1:1, writes the translation note and no frontmatter on the translation, and finishes only when `make doc-pair-lint` passes. Use it whenever a document is added or edited (the same change must update both sides), when an area of the tree is being migrated to pairs, or on 「訳を作って」「対を合わせて」「英語の正本にして」「canonicalize-doc」. It is also the one exception to "never read `*.ja.md`": it may read the single pair it was pointed at, for the duration of the run. Do NOT use it to decide what a document says (the owning document per ADR-0701 決定2; README listings are `sync-readme`), to change a decision while translating an ADR (that is a stop point under ADR-0001 決定2), or for documents the exemption list in the doc-pair declaration names.
---

# Canonicalize Doc

文書の英語の正本 `X.md` と、日本語の訳 `X.ja.md` の対を作る・合わせる。規則の正本は
[ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) 決定6-9 であり、ここへ写さない。
ここが持つのは手順と、検査が見ない部分（訳の文の意味）をどう守るかだけである。

## 対の形（検査が見るもの）

`make doc-pair-lint` が照らす。何を照らすかは `scripts/README.md` の doc-pair-lint 行が持つ。手で守るのは
次の形で、どれかが崩れると検査が落ちる。

- 訳は正本と同じディレクトリに `<name>.ja.md` として置く。正本は訳へリンクしない。
- 訳の最初の空でない行は、正本を名指す引用の注記である。

  ```markdown
  > このファイルは `SKILL.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。
  ```

  スキル・エージェントの定義の訳は、末尾に「スキル（役）としては読み込まれません。」を足す。
- **訳は frontmatter を持たない。** `.claude/agents/` の `.ja.md` は、frontmatter があると Claude Code が
  役として読み込む（実測）。スキルの `name` / `description` は英語で、正本の frontmatter にだけ置く。
- 見出しのレベルの列、コードブロック（言語の札と中身のバイト）、リンク先の列、生成区間とその中身、
  `sample:` の印は、正本と訳で同じにする。**コードブロックは訳さない** —— 中のコメントも、そのまま写す。
- 訳を持たない文書（免除）と、移行中の未訳の区分は、doc-pair の宣言（`.agents/doc-pair/doc-pair.toml`）が持つ。

## When to Use

- 文書を足す・直す変更の中で、もう片方を合わせる（ADR-0701 決定7: 同じ変更で両側を変える。正本が先）。
- 移行: まだ日本語の1本しか無い文書を、英語の正本と日本語の訳の対にする。
- 対がずれた（doc-pair-lint が落ちた、レビューで意味のずれが見つかった）ので合わせ直す。

Do NOT use it for:

- 文書の**内容**を決めること。何をどこへ書くかは ADR-0701 決定2 の所有表が持ち、README の一覧は
  `sync-readme` が持つ。ここが行うのは言語の写しだけである。
- ADR を訳すついでに決定を変えること。決定の番号・数・意味は 1:1 に保つ。意味を変えたくなったら、
  それは ADR の改めであり停止点である（ADR-0001 決定2）。
- 生成区間の中身を直すこと（生成器が持つ。ADR-0701 決定4）。

## First Step: Confirm Input

起動直後に `AskUserQuestion` で2つを確かめる。引数や直前のメッセージに候補があれば添える。

1. **対象** —— 文書のパス（1件、またはディレクトリ。ディレクトリなら、その下の対象を列挙して見せる）。
2. **向き** ——
   - `migrate`: 日本語の1本しか無い。日本語を `X.ja.md` へ移し、英語の `X.md` を書く。
   - `sync`: 正本（英語）が変わった。訳を合わせる。
   - `sync-from-translation`: 訳の側だけが直された（本来は正本が先）。正本へ写したうえで訳を整える。

確定するまで、対象を読み書きしない。

## 変更してよい範囲

- 確認した対の2ファイル（`migrate` では `git mv` で生まれる `X.ja.md` を含む）。
- doc-pair の宣言の、その区分の移行中の行（区分を訳し終えたら外す）。
- それ以外は触れない。`AGENTS.md` と Accepted ADR を訳すことは所有者が承認している（2026-12-24）が、
  意味を変える編集は承認の外である。

## Execution Steps

### 1. 読む

対象を全文読む。`sync` なら正本と訳の両方、`migrate` なら日本語の1本。**この実行で読んでよい `.ja.md` は、
指された対の1つだけである**（`AGENTS.md` の言語の節）。

### 2. migrate なら、まず移す

```sh
git mv path/to/X.md path/to/X.ja.md
```

`git mv` を使うのは、日本語の履歴を訳の側に残すためである。そのうえで `X.ja.md` の先頭に注記を置き、frontmatter が
あれば外す（スキル・役なら、frontmatter は次の段で正本へ写す）。

**移しと注記だけを先に1つの commit にする**（`git add X.ja.md` してから commit）—— 同じ commit で `X.md` を作り直すと、
git は `X.md` の変更と `X.ja.md` の新規として記録し、rename として辿れない。ただしスキル（`SKILL.md`）と役の定義は
例外で、移しと英語の正本を同じ commit にする —— 正本を欠いたスキル・役はエージェントに読み込まれず（Codex のスキルと
両環境の役は `make skill-lint` も落とす。pre-commit でも走る）、移しだけの commit を置けない。その場合、訳の履歴は
rename として辿れない。

### 3. 書く

- `migrate`: `X.ja.md` から英語の `X.md` を書く。スキル・役なら frontmatter（`name`、英語の
  `description`）を正本に置く。
- `sync`: 正本の差分を訳へ写す。訳の他の部分は書き換えない。
- 見出しの構造、リストの入れ子、表の列、リンク先、コードブロック、生成区間、印をそのまま保つ。
- 訳さないもの: 識別子、ファイルパス、コマンド、コード、ADR-0701 決定8 が英語のまま置くと定めたもの。
- ADR の決定の番号、`ADR-NNNN` の参照、`<scope>/ADR-NNNN` の参照は、両側で同じ番号を同じ場所に置く。
- 英語は簡潔な平叙文にする。1文に1つの主張。意味を足さず、落とさず、弱めない（「〜しない」は "do not"、「〜する」は命令形か
  現在形の断定にし、"should" や "may want to" に和らげない）。太字の強調は原文の位置に保つ。
- 用語は、既に英語の正本がある語の訳語に揃える（正本 canonical、訳 translation、決定 decision、停止点 stop point、トリップワイヤ
  trip-wire、ユースケース use case、公開契約 public contract、生成区間 generated region、印 marker、検査 check、宣言 declaration、
  未配線 not wired など）。迷ったら `rg -i '<候補>' -g '*.md' -g '!*.ja.md'` で英語の正本の使い方を見る。新しい訳語は報告に書く。
- 見出しは名詞句か命令形で短くし、同じ見出しが複数の文書に出るなら（ADR の節の名前など）どの文書でも同じ英語にする。
  AGENTS.md の節は英語の正本の見出しの名前で指す。
- 訳の中のリンクは、正本と同じ指し先にする（ADR-0701 決定7: 訳は正本と同じリンク先を持つ）。訳の側だけ `Y.ja.md` へ向けない。
- 取り除きの replace の区間の `=` の行（取り除いた後に戻る行）は、印の種類・名前空間・並びを保ち、`=` の後ろの本文だけを訳す。
  正本では英語、訳では日本語にする —— 本文を日本語のまま正本に写すと、取り除いた後の英語の正本に日本語の1文が戻る。本文に
  印の形（`# <名前空間>:<語>` など）を書かない。
- 注記はどの種類の文書でも省かない（README・`docs/**` も）。

### 4. 確かめる

検査は git が追跡するファイルを読む。正本と訳の両方を `git add` してから走らせる —— 訳だけを足して正本を足していなければ
「正本の無い訳」として落ち、正本だけが追跡されて訳を足していなければ、訳は照らされない（猶予の外なら「訳がありません」）。

```sh
make ai-doc-pair-lint
make ai-md-lint
```

ADR を触ったなら `make ai-adr-lint`、スキル・役を触ったなら `make ai-skill-lint` も走らせる。どれも
exit code で確かめる。検査が見ない訳の文の意味の一致は、正本と訳を節ごとに並べて読み、ずれを報告する。

### 5. 報告する

対にした・合わせたファイル、外した移行中の行、検査の結果（コマンドと exit code）、意味の読み合わせで
直したところ・直せなかったところ。

## Checklist

- [ ] 対象と向きを `AskUserQuestion` で確かめた。
- [ ] `migrate` では `git mv` で日本語を `X.ja.md` へ移し、注記などの変更を `git add X.ja.md` で足した。移しと注記だけを
  先に1つの commit にした（スキルと役の定義は、英語の正本も同じ commit にした）。
- [ ] 検査の前に、正本と訳の両方を `git add` した。
- [ ] 訳の先頭に注記があり、訳に frontmatter が無い。
- [ ] 見出し・コードブロック・リンク先・生成区間・印が 1:1 で、`make ai-doc-pair-lint` が exit 0。
- [ ] ADR なら、決定の番号と意味を変えていない。`make ai-adr-lint` が exit 0。
- [ ] 指された対の外の `.ja.md` を読んでいない。対の外のファイルを書き換えていない。
