> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。スキル（役）としては読み込まれません。

# GitHub Actions Pin Upgrade

このスキルは、`.github/workflows/**` と `.github/actions/**` の SHA で固定した GitHub Actions を棚卸しして上げる。**サプライチェーンの隔離の関門**と**自動の一段戻し**を伴う。除外の窓（`PIN_ACTIONS_MIN_AGE_DAYS`、既定は `scripts/lib/cooldown` の `PinWindowDays`）より新しいリリースは決して採用しない。代わりに、窓より既に古い版のうち最も新しいものを固定する。これにより、公開されたばかりの（乗っ取られている恐れのある）版を、上流が検出して取り消す時間を得る前に取り込むことはない。

`images-pin` の兄弟である —— あちらは Docker イメージの digest を固定し、こちらは GitHub Actions の `uses:` を固定する。隔離の考え方は同じだが、扱う SSOT が違う。`mise.toml` の `[tools]` に対する同種の窓は `/tools-upgrade` が持つ。

## このリポジトリでの固定の仕組み

何かをする前にここを読む —— 仕組みが下の各手順を決める。

- 外部への参照はそれぞれ `uses: owner/repo[/sub]@<40-hex-sha> # <tag>` として固定する。**版の正本は末尾コメントのタグ**であって、`@<sha>` の部分ではない。
- `.github/actions-pin.toml` が lockfile である: `"owner/repo@<tag>" = "<sha>"`（`apply` の SSOT。`resolve` が作り直す）。
- `make pin-actions-resolve` —— すべての `uses:` のコメントのタグを読み、`git ls-remote` でコミットの SHA へ解決し（annotated tag はコミットへ剥がす）、隔離を当て、lockfile を書き直す。環境変数 `PIN_ACTIONS_MIN_AGE_DAYS`（既定は `scripts/lib/cooldown` の `PinWindowDays`）が関門を決める。移動タグの最新の SHA が窓の内にあるときは、**既存のピンを保つ**（移動タグに対する、それ自身に組み込まれた一段戻し）。
- **`resolve` が関門に使う経過日数は、リリースの `published_at` と解決したコミットの日付のうち新しい方である**（理由は `scripts/README.md` の `pin-actions/` の行）。このスキルにとっての帰結: **`published_at` が古いことは、もはや候補が十分に経過したことを意味しない** —— リリースの日付が古くても先頭のコミットが新しい移動タグは、やはり隔離される。
- `make pin-actions-apply` —— lockfile から各 `uses:` の `@<sha>` を書き直し、`# <tag>` は保つ。対象のファイルをすべて読み、**何も書く前に**判定を確定させるので、中断しても作業ツリーは手つかずのまま残る。
- `make pin-actions-check` —— 書かずに、ピンが lockfile と一致するかを確かめる（CI / hook）。ずれ以外でも閉じる側に倒れる: 解釈できない lockfile の行、重複したキー、孤立した lockfile のエントリ、ピンを付ける側が書き直せない記法の `uses:` は、どれもエラーである（手順 8 を参照）。
- 走査は `.github/workflows/*.{yml,yaml}` に加え、`.github/actions/**/action.{yml,yaml}` を**再帰的に**覆う。通常の配置より1段深いディレクトリに置いた composite action も、他と同じように固定される。
- **移動する major タグ（`# v6`）は、次の `resolve` で major の内の最新のリリースへ自動で進む。** したがって同じ major の内での更新は `resolve` + `apply` だけである。**major の引き上げには、先にコメントのタグの編集が要る**（`# v6` → `# v7`）。**exact な版のコメント（`# 0.35.0`）は `resolve` で決して動かない。** 上げるにはコメントの編集が要る。

## 使う場面

このスキルを使うのは次のとき。

- 固定した Actions の SHA の定期的な更新（既定の minor のみの mode）
- Actions を新しい major の版へ上げる（`major` 引数）
- GitHub Actions のセキュリティ勧告の後

使わない場面:

- `mise.toml` の道具の版 — `/tools-upgrade`
- Go のランタイム — `/go-upgrade`
- 勧告が名指しした Go モジュール — `/dep-vuln-upgrade`
- ローカルの composite action（`uses: ./...`）—— `@ref` を持たず、固定しない

## 引数

起動の引数を解析する（順序は問わない）。引数が振る舞いを決めるので、方針を対話で訊かない。

| トークン | 意味 | 既定 |
| --- | --- | --- |
| `major`（または `--major`） | 新しい **major** の版へも上げる。無ければ → **minor のみ**（今の major の内に留まる）。 | minor のみ |
| 素の整数、または `days=N`（または `--days N`） | 除外の窓の日数 = `PIN_ACTIONS_MIN_AGE_DAYS`。スキルの一段戻しの計算に使い、`make pin-actions-resolve` にも渡す。 | `scripts/lib/cooldown` の `PinWindowDays` |

例: `/actions-pin`（minor、既定の窓）· `/actions-pin major`（minor と major、既定の窓）· `/actions-pin major 30`（major、30日）· `/actions-pin 21`（minor、21日）。

除外の日数は 0 以上の整数でなければならない。`0` は隔離を無効にする（出たばかりのリリースも採用する）—— ユーザーが明示的に `0` を渡したときだけ従い、サプライチェーンのリスクを示す。

## 変更してよい範囲

`AGENTS.md` の *変更してよい範囲* は `.github/` を「指示なしに触らない」側に置いている。このスキルの起動がその指示に当たる（`AGENTS.md` *スキルの起動による指示*）。触れてよいのは次だけ。

- `.github/workflows/*.{yml,yaml}` — `uses:` の末尾コメントのタグと `@<sha>`（`make pin-actions-apply` が書く）
- `.github/actions/*/action.{yml,yaml}` — 同上
- `.github/actions-pin.toml` — lockfile（`make pin-actions-resolve` が書く）

**解除されないもの**（`AGENTS.md` *保護された文書* と *トリップワイヤ* 4）。

- `AGENTS.md` / `LICENSE` / Accepted ADR の本文
- 生成物 —— terraform-docs の生成区間、`.terraform.lock.hcl`、tfautomv の出力、`docker/images-pin.toml`、`make egress-apply` / `versions-apply` が書くインラインブロック
- ピンの更新と無関係なファイル。`with:` の入力、ステップのロジック、`scripts/toolchain/pin-actions` を**変えない** —— 版上げが入力の変更を要するなら、報告して止まる

## 対象を選ぶ規則（このスキルの核）

各 action について、**対象の major** `M` は、minor のみの mode では今の major、`major` mode では手に入る最新の major である。`M` のピンを次のように選ぶ（`N` = 除外の日数、cutoff = `now - N days`）。

1. **移動タグ、経過済み** —— 移動する major タグ `vM` があり、その最新の解決先の SHA が cutoff より古いなら → `# vM` を固定する（優先: 以後の実行でも自動で進み続ける）。
2. **経過済みの1つ前の exact へ一段戻す** —— そうでなければ（`vM` の先頭が窓の内にある、または移動する `vM` タグが無い）→ `published_at` が cutoff より古い exact なリリース `vM.x.y` のうち最も新しいものを選び、`# vM.x.y` を固定する。これが「1つ前の版を使う」振る舞いである —— 隔離を守りつつ、いま `M` へ届く。
3. **保留** —— `M` に cutoff より古いリリースが1つも無ければ（たとえば `M` が出たばかりで `vM.0.0` しかなく、まだ新しい）→ action を変えずに残し、保留として報告する。

規則についての注記。

- **minor のみ**の mode では `M` は今の major なので、通常は手順 1 が当てはまり、`make pin-actions-resolve` が仕事をする（major の内の先頭が新しいときは既存のピンを保つ —— 手順 2 と同じ効果）。スキルがコメントのタグを編集するのは、exact な版への一段戻しを強いなければならないとき（出たばかりの patch が先頭を新しくした）か、exact で固定した action の patch の系列を上げるときだけである。
- **major** mode では `M` は lockfile にキーの無い新しい major なので、新しい `vM` の先頭は `resolve` に **skip** される（→ `apply` で「missing」）。新しい major をいま採用できるようにするのは手順 2（exact への一段戻し）であり、そうでなければ手順 3 が保留する。
- exact への一段戻し（手順 2）は、移動する major の慣習から外れる。`vM` が経過したら `# vM` へ戻せることを commit に記録する。**移動タグを publish しない発行元もある** —— その場合は手順 2 が恒久の形になる。
- **`published_at` が候補を選び、`resolve` が採用するかを決める。** リリースを `published_at` で並べる（手順 2）のは、どのタグを提案するかを選ぶ方法として今も正しい。だが、その後に当てる関門は `published_at` と解決したコミットの日付のうち新しい方を使う。リリースは古いが先頭のコミットが新しい移動する `vM` は、リリースの一覧では経過済みに見えても、`resolve` の時点で手順 1 に落ちる —— `resolve` は既存のピンを保ち、`解決先が N 日 (<M) のため既存ピンを維持` を出す。既存ピンが無ければ採用せず skip する。これはエラーではなく、規則 1 → 規則 2 への切り替えが遅れて働いたものとして扱う。

## 実行の手順

### 0. 事前の確認: トークン

`resolve` は Release の日付を GitHub API から取る。トークンが無いと匿名の 60 req/h に当たり、10 件の action を解決するだけで枯れる。

```sh
export GITHUB_TOKEN="$(gh auth token)"
```

`make pin-actions-*` は `RUN_SCRIPT` 経由でツールランナーの中に build して実行する（`.makefiles/runner.mk`）。vendoring はしていないので、事前の同期は要らない。`RUNNER_MODE=host` を付ければ mise が入れた Go をそのまま使う。

### 1. 引数を解析して棚卸しする

引数（上）を `<MODE>`（minor / major）と `<N>`（除外の日数）へ解析する。そのうえで次を行う。

- `.github/actions-pin.toml` を読み、今の `tag → sha` の組を得る。
- `.github/workflows/` と `.github/actions/` にわたって `uses:` を grep し、外部の action ごとに、それが在るファイルの場所と今のコメントのタグを対応づける（複数のファイルから参照される action に注意する）。

### 2. リリースを問い合わせ、対象のピンを計算する

外部の action ごとに、日付付きのリリースの一覧を取る（`gh api repos/<owner>/<repo>/releases -q '.[] | "\(.tag_name)\t\(.published_at)\t\(.prerelease)"'`。pre-release は飛ばす）。`<MODE>` に従って対象の major `M` を決め、対象を選ぶ規則を当てて、次のどれかを計算する: `# vM` を固定 / exact な `# vM.x.y` を固定（一段戻し）/ 保留。major をまたぐ**タグの形式の変化**を考慮する（上流で観測された例: ある action は major をまたぐ際に `0.35.0` → `v0.36.0` と `v` 接頭辞を付け始めた。これはこのリポジトリが使っている action の話ではない）—— コメントのタグは上流のタグの文字列と完全に一致しなければならず、そうでなければ `resolve` が `ref not found` で落ちる。手順 1 の候補では、移動する `vM` タグが実際に在ることも確かめる（`git ls-remote … vM`）。無ければ手順 2 へ落とす。

### 3. major の引き上げでは `with:` を確かめる

`resolve` / `apply` / `actionlint` は構文を捕まえるが、入力の意味の変化は捕まえ**ない**。**major が変わる** action ごとに、そのリリースノート / `action.yml` を読み、このリポジトリが使うすべての `with:` の区画と照らす。**上流で観測された例**（いずれもこのリポジトリが使っている action ではなく、壊れ方の形を示すためのもの）: 入力名の改名（`git-token` → `branch-token`）、既定の除外範囲の変更（dotfile を除くようになる）、対になる action の下限の引き上げ。このリポジトリの実際の入力が互換のままなら → 引き上げを保つ。入力を壊す変更が当たるなら → **その action を保留し、要る変更を報告する**。自動では当てない。（major の内での minor のみの更新は、この確認を飛ばす。）

### 4. 一段戻しができないところで選別する

ここでの隔離の通常の答えは**一段戻し**（規則 2）である: 既に経過した exact な版のうち最も新しいものを固定する。これには証拠集めが要らない —— 窓が既に通したものを採用するからである。選別が属するのは、一段戻しを選べない場合である。

- **規則 3 の保留** —— 対象の major に cutoff より古いリリースが無く、選択は待つか新しいものを取るかである。戻れる、確かめ済みの代わりが無い。
- **修正が新しい先頭にしか無い勧告** —— 待つことは脆弱なままでいることを意味する。
- **`with:` の確認（手順 3）が保留した action** —— その後でユーザーが、新しい版がそれ自体として安全かを訊いた場合。

これらについては **`/supply-chain-triage`** を連ねる。エコシステムは `github-actions`、それに action、候補のタグ、そして基準として **`.github/actions-pin.toml` に今記録されている SHA** を渡す —— lockfile の SHA は workflow が今日走らせているものなので、差分のもう一方の端として正しい。Actions の選別は4つのエコシステムの中で最も強い: 成果物が実際のコミットの範囲なので、発行者、タグとコミットの対応、差分、入力の面のどれにも直接答えられる。

選別は報告だけである。コメントのタグ、lockfile、`uses:` の行を決して編集せず、`resolve` / `apply` を決して走らせない。帯を手順 5 の計画へ持ち込み、保留か採用かの選択がその証拠とともに見えるようにする。決定は `AskUserQuestion` に残る。

### 5. 計画を示して確かめる

日本語の要約を出す: 当てる引き上げ（移動する `# vM` / exact への一段戻し `# vM.x.y`。それぞれ選んだ版とその経過日数を添える）、保留したもの（理由を添える: まだ新しい新 major / 壊す `with:` / 経過したリリースが無い）、変わらないもの。そのうえで、具体的な組を `AskUserQuestion` で確かめる（独立した引き上げを複数差し出すときは `multiSelect: true`）。こうして、一段戻しと保留の判断が、何かを書く前に見えるようにする。

### 6. コメントのタグを編集する

承認された引き上げごとに、該当する `uses:` の行の末尾コメントのタグを、計算した対象（`# v7`、または exact な `# v4.1.0`）へ編集する。`@<sha>` はそのままにする（`apply` が書き直す）。同じ `uses:` の行で複数のファイルに現れる action なら、ファイルごとの一括置換でよい。1つのファイルの中で別々の action が同じ古いコメントを共有しているなら（たとえば `# v3` の行が3つ）、一意な `uses:` の行全体で照合し、意図した1つだけを変える。保留したもの / 変わらないものは触らない。

### 7. 解決 → 適用

```sh
export GITHUB_TOKEN="$(gh auth token)"
make pin-actions-resolve PIN_ACTIONS_MIN_AGE_DAYS=<N>   # the parsed exclusion days
make ai-pin-actions-apply
```

`resolve` は参照されているすべてのタグを解決し直し（今の major の action も、major の内で経過した最新の SHA を得る）、major の内の先頭が窓の内にあるものについて `<key>: 解決先が N 日 (<M) のため既存ピンを維持` を出す —— 想定どおりであり、失敗ではない。

**lockfile の差分で、指し直されたタグを見張る。** 移動する major タグ（`# v6`）が新しい SHA へ進むのは正当である。**exact な**コメントのタグ（`# v4.1.0`）は進んではならない: `resolve` が exact なタグに、lockfile が既に記録しているのと違う SHA を与えたなら、版の参照は同じままで、その下のコードが変わったということである。それはタグの指し直しであり、`tj-actions/changed-files` の乗っ取りの形であって、ピンの更新ではなくセキュリティの事象である。止まり、`apply` せず、何かが書かれる前にそれを選別する（`/supply-chain-triage`、基準 = lockfile の前の SHA）—— 古い SHA と新しい SHA が、上流への報告を動けるものにする。`resolve` が `ref "vN" が見つかりません` で中断したなら、移動する major タグは存在しない —— その action は手順 2 の exact なピンであるべきだった。直して走らせ直す。vendor の不整合で中断したなら、手順 0 の `go mod vendor` を走らせる。

### 8. 確かめる

```sh
make ai-pin-actions-check     # pins match lockfile
```

OK / FAIL を報告する。`actions-lint` は CI に任せ（検査を手元で走らせるかは、`AGENTS.md` の *使うコマンド* が決める）、「CI で確かめる」と報告する。失敗しても自動で巻き戻さ**ない** —— ユーザーが決める。

`pin-actions-check`（と、同じ判定を共有する `apply`）は、通常のずれに加えて4つの条件で閉じる側に倒れる。どれもリポジトリの状態の問題であって上流の問題ではなく、どれも手元で直す。

| 失敗 | 意味 | 直し方 |
| --- | --- | --- |
| `lockfile に解釈できない行があります`（行番号付き） | `.github/actions-pin.toml` の行が、空行でもコメントでも `"key" = "<40-hex>"` の代入でもない。 | `make pin-actions-resolve` を走らせるか、報告された行を消す。 |
| `lockfile にキーの重複があります` | 同じ `owner/repo@tag` が2回代入されている。多くは lockfile のマージの衝突を機械的に解いた残りである。 | `make pin-actions-resolve` を走らせるか、重複した行を消す。 |
| `lockfile に参照されていないエントリがあります` | lockfile のキーが、どの `uses:` とも一致しなくなっている —— 典型的には workflow を消したときの置き去りである。lockfile が生きた棚卸しを写さなくなり、その差分を見れば足りるという前提が崩れる。 | `make pin-actions-resolve` を走らせる（走査からファイルを書き直す）か、孤立した行を消す。 |
| `固定対象として解釈できない記法の uses: があります` | ピンを付ける側が書き直せない `uses:` で、その参照は決して固定されない。ここに至る形は4つある: YAML の flow mapping（`- {name: Checkout, uses: actions/checkout@v4}`）、引用されたキー（`"uses": ...`）、値を次の行に置く block scalar（`uses: >-`）、YAML の alias（`uses: *anchor`）。メッセージが問題の値を名指す。 | そのステップを素の block 記法で書き直す（`- uses: owner/repo@sha # tag` を独立した行に）。検査を抑止しない。 |

block scalar の中のテキストは除外されるので、文字列 `uses: owner/repo@ref` を出すだけの `run:` のスクリプトは検査に掛からない。

### 9. 最終の報告

まとめる: 上げた action（移動 / exact への一段戻し）、SHA を更新した action、保留した action（理由と、選別の帯とそれを決めた軸があればそれも）、手順 7 で見つけた指し直された exact なタグ、確かめた結果。経過したら見直せるよう、持ち込んだ exact な版のピンを列挙する。commit も stage も push もし**ない** —— ユーザーが手で `/commit` を走らせる（これらの変更の接頭辞は `CI:`）。

## 注記

- **隔離への既定の応答は一段戻しであって、保留ではない。** 保留は、対象の major に経過したリリースが無いときだけ起こる。引数はこの振る舞いを前提に設計されている。選別がここで規則ではなく例外である理由もこれである: 経過した exact な版は窓が既に与えた証拠であり、確かめ済みの代わりがコメントのタグの編集1つで手に入るとき、新しい先頭について証拠を集めても何も得られない。
- **タグは名前であって、同一性ではない。** lockfile が在るのはタグが指し直されうるからである。SHA が動いた exact なタグは、それが捕まえるために作られた場合である（手順 7）。更新ではなくセキュリティの事象として扱う。
- **隔離と新しい major**: 関門は SHA の経過日数で決まり、新しい major には前の lockfile のエントリが無いので、新しい major の移動タグは経過するまで `resolve` に skip される —— 手順 2 が代わりに経過した exact な版を固定するのは、まさにこのためである。
- **すべての action が移動する major タグを持つわけではない。** `# vM` が解決すると見なす前に、必ず `vM` タグを `git ls-remote` する —— 無ければ恒久の exact ピンになる。いまこのリポジトリが固定している 10 件のうち、`# vN` の移動タグと `# vN.x.y` の exact が混在しているのはこの事情による。
- **`actionlint` ≠ 意味の安全。** それは workflow の構文を確かめるのであって、上げた action の入力や振る舞いが今の使い方とまだ合うかは確かめない。major の引き上げでは `with:` の確認（手順 3）が必須である。
- **annotated tag の剥がし**: `resolve` は剥がしたコミットの SHA（`refs/tags/vM^{}`）を返すので、lockfile の SHA は素朴な `git ls-remote vM` の行と違うことがある。
- **リリースの日付は、それが名指すコードの経過日数ではない。** 隔離は `published_at` と解決したコミットの日付のうち新しい方を取る。これは日付が正直であることを証明するのではなく、自動化された乗っ取りに対して時間を稼ぐものである。指し直しそのものを捕まえるのは、今も手順 7 の仕事である。根拠は `scripts/README.md` の `pin-actions/` の行。
- **`GITHUB_TOKEN`**: `resolve` はリリースの日付を GitHub API へ問い合わせる。トークンが無いと匿名の 60 req/h の上限に当たる。`gh auth token` を export する。
- **冪等性**: 2回目の実行では、すべてが固定済みと出て、`pin-actions-check` が通る。
- このスキルは決して自動で push しない。

## 確認の一覧

完了を報告する前に確かめる。

- [ ] 引数を mode（minor / major）と除外の日数 `<N>`（既定は `scripts/lib/cooldown` の `PinWindowDays`）へ解析した
- [ ] `GITHUB_TOKEN` を export した
- [ ] 今のピンを `actions-pin.toml` と `uses:` の grep から棚卸しした
- [ ] action ごとに: mode で対象の major を決め、そのうえで対象を選ぶ規則を当てた（経過した移動する `# vM` → exact への一段戻し → 保留）
- [ ] タグの形式の変化（たとえば `v` 接頭辞の追加）と移動タグの存在を考慮した
- [ ] major が変わる action ごとに: `with:` の互換を確かめ、壊すものは保留して報告した
- [ ] 規則 3 の保留（と、勧告が理由の新しい先頭）を、lockfile の SHA を基準に `/supply-chain-triage` で選別した。一段戻しは設計どおり選別していない
- [ ] SHA が動いた **exact な**タグが無いか lockfile の差分を確かめた（指し直されたタグ → `apply` の前に止まり、選別し、報告する）
- [ ] リリースが経過済みに見えたタグへの `resolve` の隔離の注記を、エラーではなくコミットの日付の関門が働いたものと認めた
- [ ] 計画（引き上げ / 一段戻し / 理由付きの保留、選別の帯があればそれも）を示し、`AskUserQuestion` で確かめた
- [ ] コメントのタグは承認された引き上げだけを編集した。保留したもの / 変わらないものは触っていない
- [ ] `make pin-actions-resolve PIN_ACTIONS_MIN_AGE_DAYS=<N>` + `make ai-pin-actions-apply` を走らせた
- [ ] `make ai-pin-actions-check` を走らせて報告し、`actions-lint` を「CI で確かめる」と報告した
- [ ] 持ち込んだ exact な版の一段戻しのピンを、後で見直すために列挙した
- [ ] commit / stage / push をしていない
