> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。スキル（役）としては読み込まれません。

# Tool Map

このコマンドは、**プロジェクトの単位**の `.codex/` ディレクトリの下にある設定の項目をすべて棚卸しする（`~/.codex/` は走査しない）。対象は3つの種類 —— コマンド、スキル、エージェント —— で、Markdown の報告を1つ作る。

## 手順 1. 入力を確定する

渡された引数から次の任意の flag を読み取る。flag が無いか不正なら、それぞれ Codex の会話で確かめる。

| flag | 値 | 既定値 |
| --- | --- | --- |
| `--lang` | `en` / `ja` | `ja` |
| `--output` | `inline` / `file` | `inline` |
| `--output-path` | 任意の相対パス | `./TOOL_MAP.md` —— `--output=file` のときだけ使う。**訳は作らない**（生成するファイルであり、ADR-0701 決定7 は生成するファイルを訳の対象から外す） |
| `--include` | `commands,skills,agents` のカンマ区切りの部分集合 | `commands,skills,agents`（3つすべて） |

確定していない選択肢について、ユーザーに訊く。

1. 出力の言語は？ —— `en` / `ja`
2. 出力先は？ —— `inline` / `file`（`file` なら `--output-path` も訊く）
3. どの種類の項目を含めるか？ —— `commands` / `skills` / `agents` / `all`

必要な値がすべて確定するまで、何も走査せず、何も書かない。

## 手順 2. 項目を列挙する

作業ディレクトリの下の、プロジェクトの単位のパスだけを走査する。

| 種類 | パスの glob | 項目のファイル |
| --- | --- | --- |
| commands | 任意のプロジェクトのコマンドのディレクトリ | Markdown のコマンドのファイル |
| skills | `.codex/skills/` | `SKILL.md` ごとに直下の子ディレクトリ1つ |
| agents | `.codex/agents/` | 直下の子の TOML ファイル |

在るディレクトリを `rg --files --hidden` で列挙する。隠れた項目、訳のファイル、項目のファイルを持たないスキルのディレクトリは飛ばす。無い種類は 0 と報告する。

## 手順 3. メタデータを取り出す

各スキルの Markdown の frontmatter と本文、各役の TOML の name、description、developer_instructions、各コマンドのメタデータ（在れば）を読む。名前が無ければ、ディレクトリ名かファイル名の stem で代える。パスはプロジェクトからの相対で記録する。説明は1文かおよそ 120 文字で切る。引数の hint、道具、モデルは宣言されているときだけ記録する。無い値は空のままにする。

## 手順 4. 依存を検出する

依存とは、ある項目が別の項目を名前で起動するか、明示的に参照する相互参照である。本文の中で次のように検出する。

1. **明示の参照**: `$<skill>` の起動、役への名指しの委任、その TOML ファイルへの参照、または別の項目を起動せよという明示の指示。
2. **backtick で囲まれた名前**のうち、走査した別の項目の `name:` に一致するもの。
3. `Chain`、`Calls`、`Depends on`、`Chains into` のような**節の見出し**の後に続く名前の参照。

依存は向きのある辺 `caller → callee` として記録する。各辺に呼び出し側の種類と呼ばれる側の種類の札を付ける（例 `skill → skill`、`skill → command`）。

除くもの:

- 自己参照（項目が自分の名前に触れているもの）。
- 言語が無関係な（`bash`、`sh`、`make`、`sql` など）fence のコードブロックの中の言及。**ただし**、その断片が明らかに起動の例であるなら除かない。
- 名前とたまたま一致した一般的な英単語。一致は backtick で囲まれているか、起動の言い回しのどれかに続いていることを求める。

検出した参照が、走査した集合に無い名前を指しているなら、Notes の節のために**壊れた辺**として記録する。

## 手順 5. 報告を組み立てる

選んだ言語で、次の4つの節を作る。スキルの名前とパスは、言語に関わらずそのまま残す。

### 1. 要約（Summary）

種類ごとに1行の件数。含めた種類だけを示す。

- `Commands: N`
- `Skills:   M`
- `Agents:   K`
- `Total:    N + M + K`

### 2. 棚卸しの表（Inventory Tables）

含めた種類ごとに表を1つ、commands → skills → agents の順で置く。項目が 0 件の種類は表を省く（Summary には 0 と書く）。

- **Commands の表**: Name | Description | Args | Allowed Tools | Model | Dependencies | Path
- **Skills の表**: Name | Description | Dependencies | Path
- **Agents の表**: Name | Description | Tools | Model | Dependencies | Path

`Dependencies` は `<callee-name> (<callee-type>)` の項目のカンマ区切りの一覧で、無ければ空にする。

### 3. 依存の図（Dependency Graph）

Mermaid の `graph LR` の図。読み手が区別できるよう、各ノードに種類に応じた class を当てる。

```mermaid
graph LR
  classDef cmd fill:#cce5ff,stroke:#3b82f6
  classDef skl fill:#d4edda,stroke:#22c55e
  classDef agt fill:#fff3cd,stroke:#f59e0b
  %% nodes (include isolated entries so standalone tools appear)
  %% edges: caller --> callee
  %% class assignments
```

ノードの id には項目の名前を使う（Mermaid で許されない文字は `_` に置き換える）。

### 4. 注記（Notes）

次を挙げる短い散文の節。

- **葉の項目**（出る辺も入る辺も無い）。
- **ハブの項目**（2つ以上から依存されている）。
- **壊れた辺**（走査に無い名前への参照）。
- **種類をまたぐ連鎖**（例 コマンドを起動するスキル —— あり得るが珍しい）。
- **空の種類**（例「プロジェクトの単位のエージェントは見つからなかった」）。

### 言語

- `en`: 節の見出し、散文、表の見出しを英語にする。
- `ja`: 節の見出し、散文、表の見出しを日本語にする。

## 手順 6. 出す

- `inline`: 報告の全体を応答に含めて終える。
- `file`: 報告を `--output-path` へ書き、短い確認（1行の要約 + ファイルのパス）で応答する。報告の全体を応答に重ねて載せない。

## 手順 7. Markdown の lint で確かめる（`--output=file` のときだけ）

ファイル出力では、確認した出力先だけを `MD_GLOBS` に指定し、最後に `make ai-md-fix` と `make ai-md-lint` を順に1回ずつ走らせる。結果を全部読み、残った違反は手で直し、その修正は「CI で確かめる」と報告する。予期しない副作用も報告する。`tmp/` は手元でも CI でも lint の除外なので、その下へ書いたなら、この段を飛ばし、lint していないと述べる。検査を手元で走らせるかは、`AGENTS.md` の *使うコマンド* が決める。

`--output=inline` なら、この手順を飛ばす（ファイルを書いていない）。

## 制約

- このコマンドは**既定では読み取り専用**である。書き込みは、ユーザーが明示的に `--output=file` を選んだときだけ、確かめた出力先のパスにだけ許される。
- 走査の範囲は**プロジェクトの単位だけ**である。`~/.codex/` の下は何も読まず、何も列挙しない。
- プラグインが提供する項目は範囲外である。
- 走査した項目を変えない。このコマンドは調べるだけである。
- コマンドのディレクトリ、`.codex/skills/`、`.codex/agents/` のどれかが無ければ、エラーにせず、その項目数を 0 として扱い、報告に書く。

## 確認の一覧

完了を報告する前に、次を確かめる。

- [ ] 必要な入力がすべて確定した（渡された引数か Codex の会話で）
- [ ] プロジェクトの単位の .codex/{commands,skills,agents}/ だけを走査した
- [ ] スキルの走査から `*.ja.md` のファイルを除いた
- [ ] 項目ごとに Markdown のメタデータか TOML を読み取った（name、description、種類に固有の欄）
- [ ] 文書にした規則に沿って依存を検出した（自己参照を除き、壊れた辺を記録した）
- [ ] 報告が Summary、Inventory Tables、Dependency Graph（Mermaid）、Notes を持つ
- [ ] 単独の項目が図の中で孤立したノードとして現れる
- [ ] `--output=file` なら、ファイルを書いた。そのうえで、それに `make ai-md-lint` を1回走らせて後の直しを「CI で確かめる」と報告したか、`tmp/` の下なら lint していないと報告した
- [ ] `--output=file` なら、確かめた出力先の外のパスを変えていない
