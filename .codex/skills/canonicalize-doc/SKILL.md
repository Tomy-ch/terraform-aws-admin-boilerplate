---
name: canonicalize-doc
description: >-
  Create or align English-canonical Markdown and Japanese translation pairs under ADR-0701. Use when adding or editing a document, migrating a Japanese-only document, or fixing drift on either side of a pair (「訳を作って」「対を合わせて」「英語の正本にして」). Excludes exempt documents, changes to ADR decisions, and decisions about document content. Use sync-readme for README listings.
---

# Canonicalize Doc

英語の正本と日本語の訳の対を作る・合わせる。起動時に
[ADR-0701](../../../docs/adr/0701-documentation-ownership-and-language.md) 決定6-9 を読む。
このスキルは対を揃える手順と、機械検査が扱わない意味の読み合わせを持つ。

## 対の形

`make doc-pair-lint` の検査範囲は [scripts/README.md](../../../scripts/README.md) の doc-pair-lint 行を参照する。

- 訳は正本と同じディレクトリに `<name>.ja.md` として置く。正本から訳へのリンクは置かない。
- 訳の最初の空でない行に、正本の実際のファイル名を入れた引用の注記を置く。

  ```markdown
  > このファイルは `SKILL.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。
  ```

  スキル・エージェントの定義の訳では、注記の末尾に「スキル（役）としては読み込まれません。」を足す。
- **訳に frontmatter を置かない。** Claude Code が `.claude/agents/` の frontmatter 付きの `.ja.md` を役として
  読み込むことが確認されている。スキル・役の `name` と英語の `description` は正本の frontmatter に置く。
- 見出しレベルの並び、コードブロックの言語指定と中身のバイト、リンク先の並び、生成区間の境界と中身、
  `sample:` など検査対象の印を 1:1 で保つ。コードブロック内のコメントもそのまま写す。
- 免除と未訳の猶予は `.agents/doc-pair/doc-pair.toml` を参照する。免除された文書は対象外とする。

## When to Use

- 文書を加えたときや正本を直したとき、同じ変更で訳を作る・合わせる。
- 日本語の1本で運用してきた文書を対に移行する。
- 検査やレビューで対の構造や意味のずれが見つかったとき、差分を合わせる。

## Do NOT

- 文書の内容を決めない。何をどこへ書くかは ADR-0701 決定2 の所有表を参照する。README の一覧は `$sync-readme` が扱う。
- ADR の決定の番号・数・意味を変えない。決定の変更には ADR-0001 決定2 の人の判断が要る。
- 生成区間の中身を修正しない。生成器の出力を対で揃える（ADR-0701 決定4）。

## First Step: Confirm Input

起動時に次の2点をユーザーに確認する。引数や直前のメッセージに候補があれば添える。

1. **対象**。ファイルのパスを確認する。ディレクトリを指定されたら、対象のパスを列挙して示す。
2. **向き**。
   - `migrate`。日本語の1本を訳へ移し、英語の正本を書く。
   - `sync`。英語の正本に合わせて日本語の訳を作る・更新する。
   - `sync-from-translation`。訳だけに入った変更を正本へ反映し、その正本に訳を合わせる。

対象と向きが確定してから対象文書を読み書きする。

## 変更してよい範囲

編集は次の範囲に限る。

- 確認した対の2ファイル。`migrate` で移す訳を含む。
- `.agents/doc-pair/doc-pair.toml` のうち、確認した範囲の移行を終えた区分の猶予の行。
- `AGENTS.md` と Accepted ADR の翻訳は 2026-12-24 の所有者承認の範囲に限る。意味を変える編集は別途承認を要する。

## Execution Steps

### 1. 読む

現存する対象を全文読む。`migrate` なら日本語の1本、`sync` と `sync-from-translation` なら正本と既存の訳を読む。
`*.ja.md` を読めるのは、この実行中に確認した対を扱うときだけである。ディレクトリを指定された場合も対ごとに扱う。

### 2. migrate なら先に移す

```sh
git mv path/to/X.md path/to/X.ja.md
```

日本語の履歴が訳の側へつながるよう、先に `git mv` する。続いて訳の先頭に注記を置き、frontmatter があれば外す。
スキル・役の frontmatter は次の段で正本へ移す。

コミットの前に `git add X.ja.md` で注記と frontmatter の変更も登録する。**通常は移動と注記の整備だけを先に1つのコミットにする。**
同じコミットで元のパスに英語の正本を作ると、Git の通常の差分では元のパスが変更、訳のパスが新規追加になり、
訳の履歴を改名として辿れなくなる。

スキル（`SKILL.md`）と Markdown の役の定義は、移動と英語の正本を同じコミットにまとめる。
正本を欠く状態は pre-commit で動く `make skill-lint` が落とす。この場合、訳の履歴は改名として辿れない。

### 3. 書く

- `migrate`。移した日本語をもとに英語の正本を書く。スキル・役の `name` と英語の `description` は正本に置く。
- `sync`。正本の差分を訳へ反映し、既存の訳の他の箇所は保つ。訳が無ければ正本の全体から作る。
- `sync-from-translation`。訳の差分が含む内容を英語の正本に写してから、正本に沿って訳を整える。
- 対の形に加え、リストの入れ子と表の列を保つ。識別子、ファイルパス、コマンド、コード、ADR-0701 決定8 の用語を保つ。
- ADR の決定番号と参照（ADR-NNNN、`<scope>/ADR-NNNN`）は両側で同じ番号を同じ場所に置く。
- 英語は簡潔な平叙文で書く。1文に1つの主張を置く。意味を足さず、落とさず、弱めない。「〜しない」は "do not"、
  「〜する」は命令形か現在形の断定で書く。"should" や "may want to" に和らげない。太字の強調は原文の位置に保つ。
- 用語は既存の英語の正本に揃える（正本 canonical、訳 translation、決定 decision、停止点 stop point、トリップワイヤ trip-wire、
  ユースケース use case、公開契約 public contract、生成区間 generated region、印 marker、検査 check、宣言 declaration、未配線 not wired など）。
  迷ったら、次の検索で英語の正本での使い方を確かめる。新しい訳語は報告に書く。

  ```sh
  rg -i '<候補>' -g '*.md' -g '!*.ja.md'
  ```

- 見出しは短い名詞句か命令形にする。同じ見出しが複数の文書に出る場合は、同じ英語を使う。`AGENTS.md` の節は英語の正本の見出し名で指す。
- 訳の中の文書リンクは、正本と同じ指し先にする（ADR-0701 決定7）。訳の側だけ Y.ja.md へ向けない。
- 取り除きの replace 区間にある `=` の行（取り除いた後に戻る行）は、印の種類・名前空間・並びを保ち、`=` の後ろの本文だけを訳す。
  本文は正本で英語、訳で日本語にする。正本に日本語の本文を写すと、取り除いた後の英語の文書に日本語の文が残る。
  本文に印の形（`# <名前空間>:<語>` など）を書かない。
- 注記はどの種類の文書でも省かない。README や docs/ 以下の文書でも保つ。

### 4. 確かめる

文書の対の検査は Git が追跡するパスを対象にする。検査の前に、正本と訳の両方を `git add` する。
訳だけが追跡されていると、正本のファイルが作業ツリーにあっても「正本がありません」と判定される。
正本だけが追跡されていると、作業ツリーにある未登録の訳は検査されない。
正本が免除にも未訳の猶予にも当たらなければ、「訳がありません」と判定される。
新しい対の構造は両方を登録して初めて検査される。

```sh
make ai-doc-pair-lint
make ai-md-lint
```

ADR を触ったなら `make ai-adr-lint`、スキル・役を触ったなら `make ai-skill-lint` も実行する。
各検査の終了コードを確かめる。意味は正本と訳を節ごとに読み合わせ、ずれを直す。判断が必要なずれは報告する。

### 5. 報告する

対にした・合わせたファイル、外した猶予の行、検査コマンドと終了コード、読み合わせで直した箇所と残った箇所を報告する。

## Checklist

- [ ] ユーザーに対象と向きを確認した。
- [ ] `migrate` では `git mv` で日本語を訳の側へ移し、注記などの変更を `git add X.ja.md` で登録した。
  通常は移動と注記の整備を先にコミットし、スキルと Markdown の役の定義は英語の正本も同じコミットにまとめた。
- [ ] 検査の前に、正本と訳の両方を `git add` した。
- [ ] 訳の先頭に正本を名指す注記があり、frontmatter が無い。
- [ ] 見出し・コードブロック・リンク先・生成区間・印が 1:1 で、`make ai-doc-pair-lint` と `make ai-md-lint` が exit 0。
- [ ] ADR の決定の番号・数・意味を保ち、該当する場合は `make ai-adr-lint` が exit 0。
- [ ] スキル・役を触った場合は `make ai-skill-lint` が exit 0。
- [ ] 読んだ訳は確認した対のものに限り、書いたファイルは許可範囲内に収まる。
