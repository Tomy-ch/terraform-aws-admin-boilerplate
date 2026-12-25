> このファイルは `local-aws-terraform.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# AWS と Terraform（worker）

Provider の schema の確かめ方は `AGENTS.md` *正典となる文書* と ADR-0501 決定21、テストの層は ADR-0401 決定4、
実 AWS の優先順位は `AGENTS.md` *使うコマンド* が持つ。ここに書くのは、クラスタでの分担と、踏んだ落とし穴である。

## 1. 分担

- **worker は AWS に書かない。** apply も break-glass もしない。読み取りが要るときは、コマンドを統括に送る（統括が
  read-only で打つ）。break-glass が要る読み取りは所有者の段になる。
- 所有者の段の下書き（統括へ渡す手順）では、次を守る。
  - 成否の判定に make の出力の特定の行を使わない。判定の行が出ないときに越えられる形（時刻・パスの欄）にしておく。
  - break-glass でしか復号できない記録の本文を、read-only で読める前提を置かない。確かめは head-object（版・保持・
    KMS）、plan の診断の行、digest の控えで行う。
- 失われた値を書き戻す setup の入口（AWS に書く入口）は、先に読み取りで状態を判定し、書き込みは上書きしない形に
  する（ssm put-parameter に `--overwrite` を付けない）。候補が1つに絞れないときは書かずに落とす。消えた原因の側には
  `prevent_destroy` を足す。

## 2. Terraform

- 宣言の値の一覧（NotAction・鍵の利用者など）を変えるときは、写しの全部（policies・access・
  `conftest/plan/decl.json`・tftest）と件数の期待値を一緒に直す。
- 公開の出力を消すのは破壊的変更である。experimental の usecase は ADR-0102 決定21 で免除されるが、stable は
  v1.0.0 の後に入れられない。
- 出力を消しても、手順書がその resource を名前で読んでいるなら、名前の Unit Test に名前の assert を足して固定する。
  README の Contract の行も、指すテストのファイルと件数を一緒に直す。
- variable の validation がほかの object を読むのは Terraform 1.9.0 から、`strcontains` は 1.5.0 から。usecase の
  `required_version` が低いままでも手元では通るので、参照したらその usecase の `versions.tf` と README の版の行を
  上げ、公開契約の破壊的変更として本文とリリースノートの担当へ載せる。
- 付与の `policy_arn` は `each.value` でなく、管理 policy の instance への直の参照で書く（`scripts/aws/tf-local` の Go の
  テストが形を検査する）。
- 権限と、その権限で作る resource は、同じ PR・同じ昇格に入れてよい。IAM の反映の遅れで初回の apply が AccessDenied
  で落ちたら、失敗した job を走らせ直す（CloudTrail の拒否の時刻が同じ apply の権限の更新の直後なら反映待ち、
  走らせ直しも落ちるなら権限の不足）。権限が実際の要求の形（ARN・条件キーの多値）に合うかは、昇格の前に
  simulate-principal-policy で確かめる手順を本文に置く。手順の正本は `docs/setup/bootstrap.md`。
- simulate がすべて allowed でも実際の呼び出しが拒まれることがある（条件キーが一部の resource の評価にしか付かない
  など）。simulate は値をすべての resource に渡すので、この違いは見えない。
- Terraform を上げると、`scripts/aws/tf-local` の lock の形の見張りが落ちる（意図した見張り）。上流の
  `internal/states/statemgr/locker.go` と s3 の backend の差分を比べてから定数を上げる。
- HashiCorp の SHA256SUMS の署名は、ホストに gpg が無くても検証できる。`scripts/go.mod` が既に依存する
  ProtonMail/go-crypto の `openpgp.CheckDetachedSignature` を使う使い捨ての Go の module で照らし、主鍵の fingerprint を
  公式の頁の値と突き合わせる。

## 3. Policy（Rego）の書き方

- **boundary・policy の上限は、「許すのはこの形だけ」の肯定の検査で書く。** 否定の検査は思いついた悪い形しか落とさず、
  ワイルドカード、条件の欠落、Action の足しすぎ、NotAction・NotResource が黙って通る。
  - 許す文の形を全部名指す: Action の集合の完全一致、Resource は1つで完全な形、Condition の演算子と key と値、
    NotAction・NotResource の不在。
  - 語彙は既存の定数を参照し、写しを作らない。
  - 負例は1つの性質だけを崩し、残りは正しい形に保つ。規則の条件を1つずつ外す変異で、対応する負例が落ちることを
    確かめる。
- **plan の規則で、書かない欄を `== null` と比べない。** 実の AWS Provider は、state から読み戻した値で書かない欄を
  空の値（`""`・`0`・`{}`）で出す。作成の plan でも、set の block の要素の文字列の欄は `""` で出る。mock の plan は
  どれも `null`。「持たない」を期待する欄は、null と空の値を同じに読む helper を欄を名指して使い、Unit Test に mock の
  形・実の作成の形・在る資源の形の3つの入力を置く。
- Rego の宣言から例外の経路を外したら fixture を見直す。外した経路に頼る fixture が落ちる。
- 実環境の受け入れのために実物の制御ファイルを読むテストを足すときは、受け入れの規則が「揃って在る」「揃って無い」の
  両方で通り、片方だけなら落ちる形にする。後片付けの PR がテストを書き換えずに通り、外し忘れも落ちる。

## 4. ops-migrate の移行のファイル

- 移行のファイルの ARN のアカウントは `${account_id}` で書く。`ops/control.json` の `re:` の式は要素の全体に当たる。
- 試験のために足したルールとファイルを外す PR は、足した PR の前の commit との `git diff -- ops/` が空になることで
  戻し切ったと確かめる。
- 後片付けで移行のファイルを残すか外すかは、`scripts/aws/ops-migrate` のテストがパスを指定して読むかで決める。読むものは
  ルールと権限だけ外して残し、読まれないものは外す。残す理由を本文に書く。

## 5. AWS の CLI と JSON

- AWS CLI の JSON を Go で照合するときは、欄を string・bool で受けると欠落・null・空が同じ値に潰れる。`*string`・
  `*bool` で受けて欠落と null を拒み、空と欠落を区別するテストを置く。
- aws-cli の引数の検査は、省略形・`=` の形・`--cli-input-json`・`file://`・alias を受けることを前提にする。`--debug`
  の出力には session token が出る。確かめは偽の endpoint で行う。
