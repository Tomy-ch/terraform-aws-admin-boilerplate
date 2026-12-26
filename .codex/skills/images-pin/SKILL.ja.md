> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。スキル（役）としては読み込まれません。

# Docker Base Image Pin Refresh

このスキルは、`docker/*/Dockerfile` の `FROM` のベースイメージ**と `docker-compose*.yaml` の `image:` のサービスイメージ**の **digest の pin** を棚卸しして更新する。**サプライチェーンの cooldown の関門**を伴う。image-config の `created` の時刻が除外の窓（`PIN_IMAGES_MIN_AGE_DAYS`、既定は `scripts/lib/cooldown` の `PinWindowDays`）より新しい digest は、決して採用しない。こうして、出たばかりの（侵害されているかもしれない）再ビルドを、上流が検出して取り消す時間を持つ前に取り込むことは無い。

これは `actions-pin` の兄弟である —— あちらは GitHub Actions の `uses:` を commit の SHA へ pin し、こちらは Docker のベースイメージを digest へ pin する。cooldown の考え方は同じだが、扱う SSOT が違う。

**タグはこのスキルのものではない。** `docker/tools/Dockerfile` の `golang:1.27.1-bookworm` /
`node:24.21.0-alpine` は `mise.toml` の `[tools]` の写しであり、**`make versions-check` が揃って
いることを検査する**（`scripts/toolchain/versions`）。版を上げるのは `$go-upgrade` と `$tools-upgrade` の
仕事で、どちらも `mise.toml` を直して `make versions-apply` を走らせる —— このスキルは触らない。
ここが触るのはタグの後ろの `@sha256:...` だけである。

**Go の版上げとは結合している。** タグが変わると digest が古いまま残り、貼り直そうとすると
新しいタグに既存ピンがなく digest が窓内なら rule 3 に当たる。タグの変更は `$go-upgrade` が扱う。

## このリポジトリでの pin の仕組み

何かをする前にこれを読む —— 仕組みが下のすべての段を決める。実行時に実物の `scripts/toolchain/pin-images/main.go` と `.makefiles/docker/pin.mk` を読む。この節は要約であり、正はコードである。

- 扱う参照は2種類で、どちらも `image:tag@sha256:<hex>` へ pin する。Dockerfile の `FROM image:tag@sha256:<hex> [AS <stage>]` と、compose のサービスの `image: image:tag@sha256:<hex>` である（各行の `AS <stage>` と行末のコメントは保たれる）。**タグが版の正**であり、`@sha256` の digest は不変性の錠である。
- `docker/images-pin.toml` が lockfile である: `"image:tag" = "sha256:<hex>"`（`apply` の SSOT で、`resolve` が作り直す）。これは**1つの平らな map** である —— Dockerfile と compose のイメージが同居し、どのファイルから来たかに関わらず `image:tag` を鍵にする。見出しは `Docker base image / docker compose image の pin 対象 digest（SSOT）` である。
- `make pin-images-resolve` —— `docker/*/Dockerfile` のすべての `FROM` **と `docker-compose*.yaml` のすべての `image:`** を集め、各 `image:tag` の現在の digest を `docker buildx imagetools inspect` で解決し、cooldown を当てて lockfile を書き直す。関門は環境変数 `PIN_IMAGES_MIN_AGE_DAYS`（既定は `scripts/lib/cooldown` の `PinWindowDays`）が決める。
- `make pin-images-apply` —— 各 `FROM` / compose の `image:` を lockfile から `image:tag@<digest>` へ pin する。**fail-closed**: lockfile に無いイメージをタグだけへ正規化しない（digest を剥がさない）—— `未登録` のエラーとして報告し、非ゼロで終わる。lockfile が唯一の正である: 参照は、そこに登録されたイメージだけを指してよい。
- `make pin-images-check` —— すべての `FROM` / compose の `image:` が digest で pin され、かつ lockfile に登録されていることを、書き込まずに確かめる（CI / hook）。ネットワークを使わない（lockfile と Dockerfile と compose のファイルだけを読む）。fail-closed: `未固定`（タグだけで digest が無い）、`未登録`（digest はあるが lockfile に無い）、ずれ（digest ≠ lockfile）で非ゼロで終わり、`❌ image 参照が未固定か lockfile と不一致です …` と報告する。CI の関門は `.github/workflows/repo-lint.yaml` の `pin-images-check` の部分である。

## cooldown と隔離の規則（このスキルの核）

各 `image:tag` について（`N` = 除外の日数、締め切り = `now - N days`）。

1. **熟成済み → 採用する。** 現在の digest の image-config の `created` が締め切りより古ければ、lockfile へ書く。`apply` がそれを pin する。
2. **出来立てで、前の錠がある → 前のものを保つ。** 現在の digest が窓の中でも、lockfile にこの `image:tag` の項目が既にあれば、既存の（より古く、確かめ済みの）pin を保ち、隔離を報告する。
3. **出来立てで、前の錠が無い（bootstrap）→ 拒む（非ゼロ）。** 現在の digest が窓の中で、前の錠の項目が無ければ、戻れる熟成済みで確かめ済みの digest が無い —— 出来立てを採用することも、イメージをタグだけ（pin なし）で残すことも、どちらも確かめていないベースイメージを出荷することを意味する。そのため `resolve` はタグだけで残さない: 非ゼロで終わり、イメージとその採用可能日（`created + N days`）を報告する。そのようなイメージは、熟成した後に意図して採用するか、`days=0` で bootstrap して（危険を受け入れて）採用するかだけにする。

`actions-pin` と違う理由: Git のタグ / リリースは列挙できる不変の履歴を持つので、`actions-pin` は古い正確な版へ戻れる。**可変のイメージのタグは問い合わせられる履歴を持たない** —— レジストリが答えるのは「このタグが*いま*何を指しているか」だけである。そのため戻り先は、道具自身の前の錠の項目だけである（rule 2）。初めての pin では戻る先が無い。熟成した戻り先の無い出来立てのイメージこそ危険な場合（確かめていない、侵害されているかもしれない再ビルド）なので、rule 3 は pin することもタグだけで出荷することもせず、fail-closed にする。

公式のイメージはしばしば再ビルドされる（ベース OS の CVE の修正）ので、現在の digest が出来立てなのはよくある。rule 2（前の熟成済みの pin を保つ）は想定どおりでエラーではない —— 実行を落とすのは rule 3（戻れる前の pin が無い）だけである。

## 使う場面

- ベースイメージの digest の pin の、定期の更新。
- ベースイメージやレジストリのサプライチェーンの勧告の後。
- 前回の実行が隔離したまま残したイメージを、窓を過ぎて熟成した後に pin するとき。

使わない場面:

- イメージの**版/タグ**（Go / node のランタイム）を上げる — `$go-upgrade` か `$tools-upgrade`。どちらも `mise.toml` を直して `make versions-apply` を走らせる。
- GitHub Actions の `uses:` の pin — `$actions-pin` を使う。
- Dockerfile の lint の所見 — `make docker-lint` を使う。

## 引数

起動の引数を解析する（順序は問わない）。

| 字句 | 意味 | 既定 |
| --- | --- | --- |
| 裸の整数、または `days=N`（または `--days N`） | 除外の窓の日数 = `PIN_IMAGES_MIN_AGE_DAYS`。 | `scripts/lib/cooldown` の `PinWindowDays` |

例: `$images-pin`（既定の窓）· `$images-pin 30`（30日）· `$images-pin days=7`。

除外の日数は非負の整数でなければならない。`0` は cooldown を無効にする（出たばかりの digest でも採用する）—— ユーザーが明示的に `0` を渡したときだけ従い、サプライチェーンの危険を示す。

## 変更してよい範囲

`AGENTS.md` の *変更してよい範囲* はリポジトリ直下の設定ファイルを「指示なしに触らない」側に置いている。このスキルの起動がその指示に当たる（`AGENTS.md` *スキルの起動による指示*）。触れてよいのは次だけ。

- `docker/*/Dockerfile` — `FROM` 行の `@sha256:...`（`make pin-images-apply` が書く）
- `docker-compose*.yaml` — サービスの `image:` 行の `@sha256:...`（同上。**いまこのリポジトリの compose に `image:` は1件も無い** —— すべて `build:` なので、この経路は現状ゼロ件で通る）
- `docker/images-pin.toml` — lockfile（`make pin-images-resolve` が書く）

**解除されないもの**（`AGENTS.md` *保護された文書* と *トリップワイヤ* 4）。

- `AGENTS.md` / `LICENSE` / Accepted ADR の本文
- 生成物 —— terraform-docs の生成区間、`.terraform.lock.hcl`、tfautomv の出力、`.github/actions-pin.toml`、`make egress-apply` / `versions-apply` が書くインラインブロック
- digest の更新と無関係なファイル。`FROM` / compose `image:` の**タグ**、`RUN` / `COPY`、compose の他のキー、`scripts/toolchain/pin-images` 自体を**変えない** —— タグの版上げが要るなら、報告して止まる

## 実行の手順

### 0. 事前確認: レジストリへの到達

`make pin-images-*` は `RUN_SCRIPT_HOST` で走る —— コンテナ経由ではなく**ホストの docker** を使う必要があるためである（`.makefiles/docker/pin.mk`）。vendoring はしていないので、事前の同期は要らない。

`resolve` は `docker buildx imagetools inspect` を呼び、レジストリへ出る。Docker Hub の**匿名の pull のレート制限**は、立て続けに引くと `429 Too Many Requests` を返す。`resolve` が 429 で落ちたら、ユーザーに認証してもらい（制限が上がる）—— 自分の端末で `docker login` を走らせるよう頼む —— 再試行する。`apply` / `check` はネットワークを使わないので影響を受けない。

### 1. 引数の解析と棚卸し

引数を `<N>`（除外の日数）へ解析する。次に、

- `docker/images-pin.toml` を読み、現在の `image:tag → digest` の組を得る。
- `docker/*/Dockerfile` の `FROM` **と `docker-compose*.yaml` の `image:`** を rg で探し、各イメージをそのファイルの位置とタグへ対応させる（複数のステージ / ファイルから参照されるイメージに注意する —— たとえば `golang:*-alpine` は複数のステージに現れる。compose のサービスはそれぞれ1つの `image:` を持つ）。

### 2. 解決

```sh
make pin-images-resolve PIN_IMAGES_MIN_AGE_DAYS=<N>   # the parsed exclusion days
```

`resolve` はすべての `image:tag` を解決し直す。rule 2 は `⚠️ ... のため既存ピンを維持` を出し、前の熟成済みの pin を保つ —— 想定どおりで、失敗ではない。rule 3（出来立てで前の錠が無い）は**硬い失敗**である: `resolve` は `❌ 退行先の無い出来立て image は採用できません ...` で非ゼロで終わり、該当の `image:tag` を並べる。隔離された（rule 2 の）イメージをそれぞれ書き留める。rule 3 の失敗は、採用可能日（`created + N days`）を添えてユーザーへ示し、止まる —— 押し通さない。ユーザーは熟成を待って再実行するか、採用が意図したもので危険を受け入れるなら `days=0` で再実行する。

### 3. rule 3 の拒否を調べる（判断が要るときだけ）

**rule 2** の保留は調べなくてよい: 関門は熟成済みで確かめ済みの digest を保っており、待ちになっているものは無く、イメージが熟成したら再実行することが答えのすべてである。そこで調査を使わない。

**rule 3** の拒否は違う。戻れる熟成済みの digest が無いので実行は止まり、進む道は `created + N days` まで待つか、意図した `days=0` の bootstrap だけである —— そして設計文書は、後者を目隠しで選ぶことを退けている（窓は代理であり、窓と証拠の両方を飛ばすことは何も守らない組み合わせである）。ユーザーが待たずにいま判断したいときは、**`$supply-chain-triage`** を連ねる。エコシステムに `docker-image`、`image:tag`、候補に現在の digest、前の錠の項目があれば基準にそれを渡す。

ここで返せるものについて正直である。可変のタグは問い合わせられる履歴を持たず、再ビルドはソースの差分を公開しないので、これは4つのエコシステムで最も薄い。在る証拠は **SBOM のパッケージの差分**（どの OS のパッケージが実際に動いたか —— 再ビルドの実の中身）、image-config の差分（セキュリティの再ビルドで `Entrypoint` / `Cmd` / `User` / `Env` は動いてはならない）、そして発行者が出していれば provenance / OCI の source のラベルである。答えられない軸が2つになるのはよくあり、そのとき判定は INSUFFICIENT-EVIDENCE になる —— cooldown が既に出した答えと同じである。それでも rule 3 の判断には正しい出力である: 待つことが単に不便なのではなく守りになっていると言うからである。

調査は報告だけである。`resolve` / `apply` を走らせず、lockfile や `FROM` / `image:` の行を直さず、ユーザーの代わりに `days=0` を渡さない。

### 4. 適用

```sh
make ai-pin-images-apply
```

lockfile からすべての `FROM` / compose の `image:` を pin する（熟成済みのイメージは `@sha256:...` を得るか更新する）。fail-closed: lockfile に登録されていないイメージをタグだけへ剥がさない —— `apply` はそれを `未登録` として報告し、非ゼロで終わる。これが出たなら、あるイメージが `resolve` を通らずに `FROM` / `image:` へ入ったということである。resolve を再実行する（または紛れ込んだ参照を取り除く）。

### 5. 検証

ピンの適用直後に、照合を1回走らせる。

```sh
make ai-pin-images-check     # FROM + compose image: match lockfile (network-free)
```

OK / FAIL を報告する。Dockerfile を変えたなら、`docker-lint` は CI に委ね、「CI で確かめる」と報告する。compose のファイルは見ない。検査を手元で走らせるかは、`AGENTS.md` の *使うコマンド* が決める。失敗しても自動で巻き戻さない。ユーザーが決める。

### 6. 最後の報告

日本語でまとめる: 新たに pin した / digest を更新したイメージ（digest の経過日数つき）、前の熟成済みの pin に保ったイメージ（rule 2、理由つき）、rule 3 の硬い失敗（出来立てで前の錠が無い —— 採用可能日、手順 3 を走らせたならその調査の帯、ユーザーが待つことを選んだか `days=0` で bootstrap したかを添える）、そして検証の結果。rule 2 で保留したイメージを並べ、熟成したら再実行することをユーザーが分かるようにする。commit・stage・push はしない —— ユーザーが手で `$commit` を走らせる（この変更の接頭辞は `CI:` か `Build:`）。

## 注記

- **動きの速いタグは止まることがある。** タグが `N` 日より短い間隔で再ビルドされると、現在の digest は常に出来立てで、pin は最後の熟成済みのものから先へ進まない。それは受け入れた cooldown の費用である。セキュリティの修正をもっと早く採る必要があるときだけ、意図して `N` を下げ（危険を書き留める）—— そしてそうするときは、急ぎだけを理由に上書きせず、先に digest を調べる（手順 3）。
- **証拠が薄いのはエコシステムの性質であり、調査の欠けではない。** 再ビルドには読むソースの差分が無いので、ここでの `$supply-chain-triage` は SBOM のパッケージの差分と image config に頼り、しばしば INSUFFICIENT-EVIDENCE を返す。rule 2 と rule 3 は、まさにこのエコシステムが直接答えられないから在る。だからその窓は、より短い `RegistryWindowDays` ではなく `PinWindowDays` である（どちらも `scripts/lib/cooldown` に在る）。
- **マルチアーキテクチャの digest。** `resolve` は最上位の image-index の digest を pin し（Docker はそこからプラットフォームごとの manifest を解決する）、経過の確かめにはプラットフォームごとの `created` のうち最も早いものを読む。
- **強制。** ローカルは lefthook の `pin-images-check`（glob は `docker/**/Dockerfile` + `docker-compose.yaml` + `docker/images-pin.toml`）、CI は `.github/workflows/repo-lint.yaml` の `pin-images-check` の部分。**こちらは merge を実際に塞ぐ** —— `.github/settings/checks.json` の `required: true` の検査 `repo-lint` が部分 `pin-images-check` を持ち、Pull Request の `gate` と線の検証の `line-gate` がその結果で判定する。走らせるかどうかは gate が `checks.json` の部分の `paths` で決め、この workflow は `pull_request` で起動しない（ADR-0603 決定16-17）。
- **冪等性**: 2回目の `apply` は何もせず、`pin-images-check` は通る。
- このスキルは自動で push しない。

## 確認の一覧

完了を報告する前に確かめる。

- [ ] 除外の日数 `<N>` を解析した（既定は `scripts/lib/cooldown` の `PinWindowDays`）
- [ ] レジストリへ到達できる（429 なら `docker login`）
- [ ] `images-pin.toml` と `FROM` / compose の `image:` の grep から現在の pin を棚卸しした
- [ ] `make pin-images-resolve PIN_IMAGES_MIN_AGE_DAYS=<N>` を走らせた。rule 2 で保留したイメージを理由つきで書き留めた。rule 3 の硬い失敗は（イメージと採用可能日を）示し、押し通していない
- [ ] rule 3 の拒否は、ユーザーが待たずにいま判断したいときだけ `$supply-chain-triage` で調べた（rule 2 の保留は設計どおり調べない）。`days=0` の bootstrap はその証拠を先に得てから行い、急ぎだけを理由にしていない
- [ ] `make ai-pin-images-apply` を走らせた（`未登録` のエラーが無い。すべての `FROM` / compose の `image:` が lockfile に登録されている）
- [ ] `make ai-pin-images-check` を走らせて結果を報告し、Dockerfile を変えたなら `docker-lint` を「CI で確かめる」と報告した。
- [ ] `FROM` / compose の `image:` の**タグ**を変えていない（digest だけ）。管理するすべての `FROM` / compose の `image:` が digest で pin され（タグだけのものが無い）、lockfile に登録されている
- [ ] rule 2 で保留したイメージを、熟成した後の再実行のために並べた
- [ ] commit・stage・push をしていない
