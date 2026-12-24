> このファイルは `0605-cross-account-values-via-shared-parameter.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0605: アカウントをまたぐ識別子と、同一アカウントのリポジトリ間の払い出し値の受け渡しを定める

- Status: Accepted
- Date: 2026-11-27
- Scope: repository-wide
- Related: ADR-0102, ADR-0301, ADR-0401, ADR-0402, ADR-0602, ADR-0604

## Context

ADR-0102 決定16 は、root をまたぐ識別子の受け渡しを remote state か SSM Parameter で行い、どちらを使うかと受け側の権限を ADR-0301 に委ねる。ADR-0604 は state を apply する role ごとに分け、state の Bucket と鍵は、そのアカウントの CI の role だけが読める。

メンバーアカウントの root は、自分のアカウントの外の識別子を要る。

- 組織の ID と管理アカウントの ID。例: 組織の trail の配信を受ける Bucket Policy と Key Policy の条件
- ほかのメンバーアカウントの ID。例: Config の配信元のアカウント、log-archive のアカウントの Bucket の名前と鍵の alias の ARN

アカウントの ID の一覧の正本は、管理アカウントの identity root の `organization-baseline` の出力である。アカウントの ID はリポジトリに書かない（bootstrap の手順は、記録の中のアカウントの ID を伏せる）。

次の事実がある。

- Organizations の DescribeOrganization は、メンバーアカウントからも呼べる。組織の ID・ARN と管理アカウントの ID を返す（AWS Organizations API Reference）。アカウントの一覧（ListAccounts）は、管理アカウントか委任管理者からしか呼べない
- Systems Manager の advanced tier の parameter は、AWS RAM で組織か OU へ共有できる。共有の宛先は読み取りだけの permission を受け、値を変えられない。RAM の組織との共有を有効にしてからでないと、組織を宛先にできない（Systems Manager User Guide「Working with shared parameters」）

dev・stg・prd のアカウントには、本リポジトリの identity root が Bucket・鍵・role を払い出した後、それを使ってサービス基盤のリポジトリも apply する（ADR-0604 (state-split-by-apply-role) 決定14）。サービス基盤のリポジトリの CI は、認証と backend の初期化に、それらの識別子を要る。認証の前の値は AWS から読めない。

## Decision

1. メンバーアカウントの root は、組織の ID・ARN と管理アカウントの ID を、自分のアカウントで data source（DescribeOrganization）から読む。値を写さない。
2. メンバーアカウントの root がほかのアカウントの ID を要るときは、管理アカウントの identity root が持つ parameter を、その ARN で data source から読む。parameter は次の形に限る。
   - `organization-baseline` が持ち、値はメンバーアカウントの env から ID への JSON の object とする。正本の出力から組み、人が値を書かない
   - advanced tier の String とする。値は秘密ではないので、鍵の共有を伴う SecureString にしない
   - AWS RAM で組織を宛先に共有する。共有は組織の外の principal を許さない（`allow_external_principals = false`）。permission は読み取りだけの既定に任せる
3. メンバーアカウントの CI の role に、管理アカウントの state の読み取りを与えない（ADR-0301 決定18、ADR-0604）。
4. RAM の組織との共有の有効化は Terraform に持たせず、人の手順にする。組織の信頼アクセスをサービスの側で有効にする扱い（ADR-0601 の `aws_service_access_principals` の行）と同じにする。手順の入口は、確認の入口と対で置く（ADR-0702）。
5. 受け側の CI の plan と apply の role には、共有の parameter の ARN に限った `ssm:GetParameter` だけを与える。parameter の名前は送り側の公開契約が固定し、受け側は管理アカウントの ID（決定1）とその名前から ARN を組む。

### 同一アカウントのリポジトリの間

6. 決定1-5 はアカウントの間に、決定6-9 は同じアカウントへ apply する2つのリポジトリの間に当てる。送り側はその env の identity root、受け側はサービス基盤のリポジトリとする。受け側の CI の role に、本リポジトリの state の読み取りを与えない（決定3、ADR-0604 (state-split-by-apply-role) 決定16）。
7. 人が送り側の設定の入口を実行する。入口は、対象のアカウントの ID、当該 environment から引き受ける CI の role の ARN、払い出した state Bucket の名前、state の鍵の ARN、払い出しの契約の版を、送り側の出力（またはそれから組んだ決定8 の parameter）から受け側の対応する保護された environment の secret に設定する。plan と lock の解除の environment では `AWS_ROLE_ARN` にそれぞれの role の ARN を置く。apply の environment では `AWS_ROLE_ARN` に backend の role の ARN を、`AWS_RESOURCE_ROLE_ARN` に資源の role の ARN を置く。人は実値を手で写さない。確認の入口は、送り側が管理する secret の名前が各 environment にそろい、今回の書き込みに対応する更新が各項目について確認できることを見る。名前と更新の記録から値の一致は判定しない。本リポジトリの CI に、受け側のリポジトリの設定を書く資格情報を持たせない。
8. 送り側は、名前を固定した同じアカウントの standard tier の String の parameter に、送り側の出力から組んだ版つきの JSON を置く。値は、OIDC provider の ARN、push の role の boundary の ARN、出力を置く Bucket の識別子、対象のアカウントの ID、plan・apply の backend・apply の資源・lock の解除の4つの役割に対応する role ARN、払い出した state Bucket の名前、state の鍵の ARN、払い出しの契約の版を含む。さらに、サービス基盤のリポジトリに新規作成用として割り当てた image-registry の `project` token と、その token と対象の env から image-registry の公開契約に従って導いた repository 名の接頭辞（末尾の `/` を含む）、push の role 名の接頭辞（末尾の `-ecr-publish-` を含む）、共有鍵を新設するときの alias の完全名を含む。さらに、共有鍵を新設するときと、新規作成用に割り当てた接頭辞の repository を作るときに、作成の要求に付ける共通の所有の tag の key と値を含む。key は `<送り側の project token>:registry-owner`、値はサービス基盤のリポジトリに割り当てた image-registry の project token とし、送り側は権限の条件と parameter に同じ対を用いる。これらの名前は、送り側が新規作成用の権限の対象を組むのと同じ値から組む。移管で引き継ぐ資源は deployment-identity/ADR-0003 決定7 に従って特定する。決定7と共通する項目は同じ出力から組む。実値を公開リポジトリの追跡ファイルや公開される実行記録に書かない。RAM の共有を作らない。受け側の CI では plan の role と apply の backend の role にだけ、この parameter の ARN に限った `ssm:GetParameter` を与える。
9. 受け側の CI は、plan・apply・lock の解除に対応する保護された environment から認証する。それぞれの role が信頼する environment は ADR-0602 (bootstrap-and-ci-authentication) 決定21 に従う。認証後の照合と資格情報の使用は次のとおりとする。
   - plan は backend の初期化前に、STS が返すアカウント ID を `AWS_ACCOUNT_ID` と比べる。決定8の固定名の parameter を読み、`AWS_ACCOUNT_ID`、`AWS_ROLE_ARN`、`TF_STATE_BUCKET`、`TF_STATE_KEY_ARN`、`SERVICE_CONTRACT_VERSION` を、それぞれ parameter のアカウント ID、plan の role ARN、state Bucket の名前、state の鍵の ARN、契約の版と比べる。契約の版が受け側で扱えることも確かめる。必要な値を取得できない場合、不一致の場合、版を扱えない場合は backend を初期化せず、plan に進まない。
   - apply の job は、同じ保護された apply の environment から、`AWS_ROLE_ARN` の backend の role と `AWS_RESOURCE_ROLE_ARN` の資源の role をそれぞれ直接引き受ける。backend の初期化前に、backend と provider に使う資格情報をそれぞれ指定して STS に問い合わせ、各応答のアカウント ID を `AWS_ACCOUNT_ID` と比べ、各応答の assumed-role の主体が対応する secret の IAM role のセッションであることを、partition・アカウント ID・role 名で照合する。2つの引受先は異なる role とする。backend の資格情報で決定8の固定名の parameter を読み、`AWS_ACCOUNT_ID`、`AWS_ROLE_ARN`、`AWS_RESOURCE_ROLE_ARN`、`TF_STATE_BUCKET`、`TF_STATE_KEY_ARN`、`SERVICE_CONTRACT_VERSION` を、順に parameter のアカウント ID、backend の role ARN、資源の role ARN、state Bucket の名前、state の鍵の ARN、契約の版と比べ、受け側がその版を扱えることを確かめる。いずれかの引き受けまたは照合に必要な値の取得に失敗した場合、不一致の場合、版を扱えない場合は、backend の初期化にも apply にも進まない。照合の後は、backend の初期化、apply 中の state・lock の操作、apply の出力の書き込みに backend の資格情報を使い、サービス資源を扱う provider には資源の資格情報を指定する。同じ apply の実行中もこの対応を保つ。
   - lock の解除は、backend の初期化および lock の object の一覧・読み取り・削除に先立ち、STS が返すアカウント ID を `AWS_ACCOUNT_ID` と比べる。取得できない場合または不一致の場合は、これらの操作に進まない。この role は parameter を読まない。role ARN、state Bucket の名前、state の鍵の ARN、契約の版について、送り側の出力との一致は照合しない。操作を許す範囲は deployment-identity/ADR-0003 (service-ci-roles) 決定3・5 と state-backend/ADR-0002 (service-state-backend) 決定4 が定める。

### アカウントをまたぐ鍵の ARN

10. log-archive の鍵の ARN は parameter に載せない。受け側は、log-archive のアカウントの ID（決定2）と送り側の公開名から組んだ固定の alias の ARN を `data.aws_kms_key` に渡して読む。audit-evidence の保管庫の鍵（audit-evidence/ADR-0201 決定5、deployment-identity/ADR-0201 決定17）と、ops-migrate の記録の鍵（deployment-identity/ADR-0201 決定24）が、この経路を使う。鍵の ARN は AWS が受け側の読みで返す値であり、写すと送り側の apply の後でしか直らないからである（案D と同じ理由）。読みの権限は、送り側の Key Policy が受け側のアカウントに `kms:RequestAlias` を alias に限って許す `kms:DescribeKey` と、受け側の CI の role の同じ形の `kms:DescribeKey` である。管理アカウントの identity root は、ops-migrate の記録鍵の alias の ARN を組む log-archive のアカウントの ID を、同じ root の organization-baseline が書くアカウントの ID の一覧の parameter から、data source で読む（前回の apply の値）。組織の変更が残る plan でも鍵を読むためである。読みは段2（deployment-identity/ADR-0201 決定24）だけに置き、段1 では parameter の存在を求めない。読んだ ID は鍵を探すことにだけ使い、記録の Bucket・暗号化の文脈・返った鍵の ARN の照合には organization-baseline の output の ID を使う。二つが違えば、記録の鍵を名指す inline policy を書き込む前に止まる（両方が plan で決まれば plan で止まる）。

### アカウントの ID の一覧の parameter が消えたとき

11. 決定2 の parameter の実体が消え、管理アカウントの identity root の state が parameter を持ったままのときに限り（管理アカウントのデプロイブランチの先頭の最新の apply が、identity root と workload root とも成功していることで確かめる）、人が書き込みの入口（ADR-0702 (repository-operations-substrate) 決定26・27）で、parameter だけを一度置き直す。parameter を読む root の plan が落ち、parameter を作り直す管理アカウントの identity root の apply も、Pull Request と昇格の required check の plan が同じ読みで落ちて届かないためである。これを決定2（値を正本の出力から組む）と ADR-0601 (change-delivery-path) 決定13（drift の解消は Git を経る）の例外とし、次に限る。
    - 書くのはこの parameter だけとする。RAM の共有と association、ほかの資源は書かない。parameter が在れば書かない。
    - 値は、organization-baseline が宣言するメンバーアカウントの env ごとに、宣言の OU の直下に ACTIVE で在り名前が `<project>-<env>` のアカウントがちょうど1つのときの ID から、決定2 と同じ形に組む。1つの env でも決まらなければ書かない。名前・型・tier・説明は宣言と同じにする。
    - 置き直した後、管理アカウントのデプロイブランチへの昇格の apply で、parameter の値と共有を宣言にそろえる。昇格の Pull Request の plan で、parameter が作り直されないことを確かめてから merge する。
    - parameter は `prevent_destroy` を持ち、宣言が残る間に Terraform が計画する parameter の削除と作り直しを止める。apply の途中の失敗で state から parameter が外れる経路を作らないためである。

## 検討した代替案

### 案A: GitHub の environment の secret を `TF_VAR_*` で渡す

人が値を environment ごとに写し、CI の workflow が渡す。アカウントが増えるたびに人の手順が増え、写した値が正本と一致することを plan で確かめられない。手元の plan にも同じ値が要る。

### 案B: 管理アカウントの state を `terraform_remote_state` で読む

受け側の CI の role に、管理アカウントの state の Bucket と鍵の読み取りが要る。state の全体（統制の構成物の属性を含む）を、別のアカウントの role が読めることになる（ADR-0301 決定18、ADR-0604）。

### 案C: env の `.tf` にアカウントの ID を書く

アカウントの ID を伏せる扱いに反する。正本と一致することも確かめられない。

### 案D: 共有の parameter に、組織の ID と管理アカウントの ID も載せる

経路は1つになるが、AWS が受け側のアカウントで返す値（決定1）の写しになる。写しは送り側の apply の後でしか直らない。

### 評価

| 評価軸 | 案A | 案B | 案C | 案D | 採用案 |
| --- | --- | --- | --- | --- | --- |
| Security | 中（secret の写し） | 低（state の全体を読める） | 低（ID がリポジトリに残る） | 高 | 高 |
| Testability | 低（一致を確かめられない） | 中 | 低 | 高 | 高（正本の出力から組む値を Unit Test が固定する） |
| Contract Clarity | 低 | 低（state の内部に依存する） | 中 | 中（同じ値の経路が2つ） | 高 |
| Maintainability | 低（アカウントごとに人の手順） | 中 | 低 | 高 | 高 |
| Scope Control | 中 | 低 | 中 | 高 | 高 |

評価軸の定義は repository-wide/ADR-0101 を参照する。

## 意図的に捨てるもの

- 管理アカウントの apply の前に、メンバーアカウントが新しいアカウントの ID を読めること。parameter は管理アカウントの apply が書く。
- RAM の組織との共有を Terraform で持つこと。
- 1つの parameter を advanced tier に置く費用（parameter ごとに月額がかかり、受け側の API の呼び出しも課金される）。
- 同じアカウントのリポジトリの間で、認証前に受け側の environment の値を AWS 上の正本と照合すること。認証後に照合する項目と停止する操作は決定9が役割ごとに定める。照合は、送り側の出力自体が意図した払い出し先を表すことまでは確かめない。

## 保証範囲

- 保証すること
  - 共有が組織の外の principal を許さないこと
  - parameter の値が正本の出力から組まれること。決定11 で置き直した値は、その後の管理アカウントの identity root の apply が書き直すまで除く
- 保証しないこと
  - RAM の組織との共有が有効であること。人の手順と、その確認の入口が見る
  - 受け側が読んだ値と、管理アカウントの state の現在の値が一致すること。parameter は管理アカウントの apply が書くので、その apply の前の値を読むことがある
  - 決定11 で置き直した値が、管理アカウントの state のアカウントの ID と一致すること。log-archive の ID の不一致は決定10 の照合が止める。ほかの env の不一致は、その後の管理アカウントの identity root の apply が宣言の値で書き直すまで残り、その間にメンバーアカウントの root が apply すれば、置き直した値を使う
  - 管理アカウントの identity root の state から parameter が外れたときの回復。決定11 の入口は戻さない
  - 決定6-9 の払い出し値、読み取り権限、受け側の environment の実値と送り側の出力との一致。払い出しの検査と受け側の CI の照合は未配線である。決定7の確認の入口が見るのは項目の配置と更新までとする。決定9の照合が確かめるのは、受け側の設定が決定8 の parameter の公表する役割ごとの値と一致することまでである。parameter の値が送り側の出力と一致することは、送り側の Unit Test（検証方法）が持つ。決定9の配線後も、lock の解除で照合するのはアカウント ID だけである。権限が操作対象を限定することから、誤った設定値を lock の変更前に必ず検出できるとは保証しない。

## 検証方法

- Policy Test: `plan.ram_resource_share`（`PLAN-RAM-01`）が、入力のすべての共有の `allow_external_principals` が plan で `false` に決まることを見る
- Unit Test: `organization-baseline` の `internal/account-ids` が、parameter の名前・型・tier・値と、共有と宛先を固定する。`deployment-identity` の Unit Test が、管理アカウントの CI の role の parameter と共有の権限を固定する
- 人の手順: RAM の組織との共有の有効化と確認（`docs/setup/organization-baseline.md` 3.11）
- Unit Test: 決定11 の書き込みの入口（`scripts/aws/setup`）が、parameter が在って宣言と違うとき・env のアカウントが決まらないとき（無い、宣言の OU の外に在る、ACTIVE でない、同じ名前が2つ）・確認の入力が違うときに書かないこと、在って宣言と同じなら書かずに成功すること、値の形を確かめる。同じテストが `organization-baseline` の `internal/account-ids` の宣言を読み、入口の名前・型・tier・説明が宣言と同じであることと、parameter が `prevent_destroy` を持つことを確かめる
- 人の手順: 決定11 の前に、管理アカウントのデプロイブランチの先頭の最新の apply の成功を確かめる。決定11 の後に、昇格の Pull Request の管理アカウントの identity root の plan で、parameter が作り直されないこと（no-op か、宣言へ戻す update）と RAM の共有の action を確かめ、apply の成功と、メンバーアカウントの identity root と workload root の plan が共有の parameter を読めることを確かめる（`docs/setup/organization-baseline.md`）
- Unit Test（`deployment-identity`。未配線）は、決定8の parameter の名前・型・tier、JSON の全項目と4つの役割別 ARN の対応、契約の版、決定7に渡す公開出力と共通する各項目の一致を確かめる。この一致が、決定9の照合が前提にする「parameter の値が送り側の出力と一致すること」を持つ。受け側の plan の role と apply の backend の role に与える `ssm:GetParameter` の Resource が当該 ARN に限られ、apply の資源の role と lock の解除の role にその許可がないことを確かめる。lock 操作の権限範囲は deployment-identity/ADR-0003 (service-ci-roles) と state-backend/ADR-0002 (service-state-backend) の Policy Test が扱う。
- 受け側の CI の検査（サービス基盤のリポジトリが持つ。未配線）は、plan・apply のそれぞれについて、対応する値なら初期化に進み、決定9の比較項目を一つずつ違えた場合、必要な値を取得できない場合、値が一致しても契約の版を扱えない場合には backend の初期化に進まないことを確かめる。apply では、2つの資格情報が同じ role の場合、互いに逆の role の場合、どちらかの STS の主体が対応する secret の role でない場合にも、backend の初期化に進まないことを確かめる。lock の解除では、STS のアカウント ID の取得失敗または不一致で、backend の初期化にも lock の一覧・読み取り・削除にも進まないことを確かめる。
- 人の手順（未配線）は、設定の入口が送り側の出力（またはそれから組んだ決定8 の parameter）を対応する environment と役割の secret に渡すこと（apply の environment には2つの role の ARN）、確認の入口が各項目の配置と今回の書き込みに対応する更新を確認することを扱う。実行記録には実値を出さない。

## 影響

- 管理アカウントの CI の plan と apply-identity の role に、parameter と共有の読み書きが入る。
- 新しく使う管理アカウントでは、段4 の apply が共有の宛先の作成で止まる。StackSets の信頼アクセスと同じく、人の手順の後にやり直す。
- メンバーアカウントの root は、自分の env の配線で、決定1 と決定2 の data source を読む。

## 見直し条件

- アカウントの ID のほかに、アカウントをまたいで配る識別子が要るとき（同じ経路に載せるか、parameter を分けるか）
- RAM の組織との共有を Terraform で持てる権限の形を、統制の構成物として採るとき
- 受け側の数が増え、advanced tier の費用が無視できなくなったとき
