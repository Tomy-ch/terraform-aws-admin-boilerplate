> このファイルは `0003-service-ci-roles.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ADR-0003: サービス基盤のリポジトリの CI の role と boundary を、dev・stg・prd の identity root で払い出す

- Status: Accepted
- Date: 2026-12-12
- Scope: deployment-identity
- Related: repository-wide/ADR-0301, repository-wide/ADR-0602, repository-wide/ADR-0604, repository-wide/ADR-0605, deployment-identity/ADR-0001, deployment-identity/ADR-0101, deployment-identity/ADR-0201, state-backend/ADR-0002, image-registry/ADR-0101

## Context

repository-wide/ADR-0604 (state-split-by-apply-role) 決定14 は、dev・stg・prd のアカウントに、本リポジトリとは別にサービス資源を持つサービス基盤のリポジトリを apply させる。repository-wide/ADR-0602 (bootstrap-and-ci-authentication) 決定20-22 は、その CI の plan の role、apply の backend の role と資源の role、lock の解除の role の4つの role（environment は plan・apply・lock の解除の3つ）と、それぞれの boundary と、サービス基盤のリポジトリが作る role の用途ごとの boundary を、その env の identity root が払い出すと決める。

この usecase は各アカウントの identity root が呼び、本リポジトリの CI の role（deployment-identity/ADR-0001 (ci-roles-in-management-account) 決定1）と、その権限（deployment-identity/ADR-0201 (enumerated-permissions)）を持つ。deployment-identity/ADR-0201 (enumerated-permissions) 決定1 は CI の role に permissions boundary を課さず、決定14・15 は apply の role が作る role に usecase ごとの boundary を課す。

## Decision

1. dev・stg・prd の identity root の本 usecase が、サービス基盤のリポジトリの CI の plan の role、apply の backend の role と資源の role、lock の解除の role を1組ずつ持つ。backend の role は払い出した state と lock と apply の出力を扱い、資源の role はサービス資源を変更する。4つの role はサービス基盤のリポジトリ専用で、本リポジトリの CI の role（deployment-identity/ADR-0001 (ci-roles-in-management-account) 決定1）の登録簿に数えない。deployment-identity/ADR-0201 (enumerated-permissions) 決定1 の「CI の role に permissions boundary を課さない」は本リポジトリの CI の role に限り、4つの role には決定5 の boundary を課す。管理・security・log-archive の identity root には置かない。
2. 信頼条件は deployment-identity/ADR-0101 (trust-by-immutable-environment-subject) 決定1・2 の形とし、既存の OIDC provider を使う。environment 名は役割（plan・apply・lock の解除）から固定して作り、入力にしない。apply の backend の role と資源の role は同じ apply の environment を信頼し、権限の限定は資格情報ごとに置く。リポジトリと所有者の名前と ID は型付きの入力で受け、ワイルドカードを含む値を受けない。
3. plan の role と backend の role にだけ、決定6 の parameter の読み取りを、その ARN に限って与える。plan の role に契約の state と plan に必要なサービス資源の読み取りを与える。plan の role の書き込みは、払い出した plan の出力の Bucket のうち契約で定める object への `s3:PutObject` に限る。backend の role に契約の state と lock の操作、および払い出した apply の出力の Bucket のうち契約で定める object への書き込みを与え、サービス資源の変更を与えない。資源の role には決定4 のサービス資源の読み取りと変更を与え、払い出した state・lock・出力の object の読み書きと、払い出した鍵の暗号操作を与えない。出力を書く role のデータ鍵の生成と復号は、その role が書く出力の object に限って Key Policy で許す。lock の解除の role には、払い出しの契約で特定した lock の object の一覧・読み取り・削除と、その復号だけを与える。払い出した鍵の主体・操作・条件は state-backend/ADR-0002 (service-state-backend) 決定7 に従う。
4. サービス資源の Action は deployment-identity/ADR-0201 と同じく、Provider が呼ぶ API から導いて列挙する。用途を足すときは、本 usecase の変更で Action・Resource・条件と払い出しの契約の版を更新し、対象の3つの env の identity root を先に昇格する。最初の用途は `image-registry` とする。資源の role に、決定7の対象について、repository とその policy・lifecycle、用途ごとの boundary を付けた push の role とその権限の設定、アカウントで共有する1本の鍵の作成・読み取り・Key Policy と回転の設定、契約の完全名の alias の作成に要る操作を与える。鍵の作成は対象リージョン、鍵仕様と作成時の所有条件で限り、作成後の鍵管理と alias の参照先に対する許可は、当該用途の鍵に限る。決定7の新規作成用の接頭辞で許す repository の操作には、作成、tag 付け、作成後の読み取り・管理の別に所有条件を置く。資源の role の `ecr:CreateRepository` には、要求の `aws:RequestTag/<key>` が払い出した値に等しいことを求める。tag 付き作成にも必要な `ecr:TagResource` には、同じ要求条件に加え、資源の `ecr:ResourceTag/<key>` が同じ値に等しいことを求める。これにより所有の対を持たない既存の repository への後付けと所有の値の変更を許さない。`ecr:UntagResource` は与えない。plan の role と資源の role の読み取り、および資源の role の repository policy・lifecycle・repository 設定の操作には、資源が同じ所有の対を持つことを求める。作成時の所有条件は、repository-wide/ADR-0605 決定8 で払い出す所有の tag の key と値が作成の要求に含まれることとする。これはサービス基盤の資源の role に足す条件である。要求に含めてよい tag の key の集合は閉じず、受け側の共通の tag と一緒に送れるようにする。作成後の鍵管理と alias の操作の鍵の側の許可は、鍵仕様と、鍵が同じ所有の tag の対を持つことを条件とし、この対を持たない既存の鍵に対を後付けする権限を与えない。受け側は image-registry/ADR-0201 決定4・5に従い、新設する共有鍵と新規作成用の接頭辞の repository に使う provider の別名にだけ所有の対を足し、その provider で別の用途の資源を作らない。共有鍵は `image-registry` が持つ。受け側の `image-registry` が管理する共有鍵の Key Policy は資源の role の ARN を名指しし、対象リージョンの ECR 経由の `kms:DescribeKey` と、同じ経路で AWS 資源のために行う `kms:CreateGrant` を別の文で許す。決定5の資源の role の boundary にも対応する上限を置く。既存の共有鍵と alias の引継ぎは決定7に従う。registry 単位のスキャン設定は `account-baseline` が持つ。常駐 repository の削除と grant の廃止は資源の role に与えない。
5. 4つの role に、役割ごとの boundary（plan・apply の backend・apply の資源・lock の解除にそれぞれ1つ）を付ける。各 boundary の Allow の上限は、その role の明示の列挙（その role の inline policy の Allow と、Key Policy が role の ARN を名指して許す暗号操作の上限）とする。どの boundary も、本リポジトリの state Bucket・plan の出力の Bucket・apply の出力の Bucket とその object、state の鍵と出力の鍵の ARN を対象とする操作を、読み取りと復号を含めて拒否し、bootstrap の構成物・統制の構成物・アカウントの前提の構成物と本リポジトリの CI の role の変更、boundary の policy の変更と boundary の解除を拒否する。サービス基盤のリポジトリが作る role には、用途ごとの boundary を付けさせる。push の role には、サービス基盤のリポジトリが作る push の role 専用の `<project>-<env>-ci-boundary-image-registry`（deployment-identity/ADR-0201 (enumerated-permissions) 決定15）を指定する。本リポジトリが作る push の role の論理名ごとの boundary は指定させない。資源の role による IAM role の作成・変更は、用途ごとの boundary の ARN を条件 `iam:PermissionsBoundary` に持ち、boundary の解除、別の用途の boundary への差し替え、boundary の policy の変更を許さない。ほかの3つの role に IAM role の作成・変更を与えない。CI の boundary と用途ごとの boundary を1枚にまとめない。各 boundary の長さは、境界の入力で customer managed policy の上限の 90% 以下とする。資源の role の boundary だけは 6,000 文字以下とする（deployment-identity/ADR-0201 決定21）。
6. 認証の後の識別子を、repository-wide/ADR-0605 (cross-account-values-via-shared-parameter) 決定8 の parameter として本 usecase が持つ。
7. 送り側は、サービス基盤のリポジトリが新しく作る image-registry のために、3つの env に共通する専用の `project` token を入力で受ける。token は image-registry の公開契約に従い、本リポジトリの `project` と異なる値とする。送り側は、この token と env から、新規の repository 名の接頭辞、push の role 名の接頭辞、共有鍵を新設するときの alias の完全名を導く。各 env で他の所有者の資源および予約済みの名前の範囲と重ならないことを確かめて払い出す。repository と push の role の名前は、決定6の parameter の用途別の接頭辞に、image-registry の公開契約で有効な repository の論理名を付ける。権限で接頭辞を用いてよいのは、この専用の範囲での作成と、その範囲に作った資源の管理に限る。この接頭辞で許す repository の操作には、決定4の操作別の所有条件を併せて課す。移管する既存の repository の読み取り・管理は、所有を切り替える変更で一件ずつ特定した ARN に限って別に許し、所有の対の後付けを引継ぎの前提にしない。送り側は新規の名前と、その名前での作成・管理に要る権限を同じ払い出しの契約版で渡す。共有鍵を新設するときは、alias を parameter が示す新設用の完全名に限り、鍵本体は決定4に従って操作と対象を限る。本リポジトリから移管する既存の repository、共有鍵、その alias、push の role は改名せず、各 env の所有を切り替える変更で対象を一件ずつ ARN で特定する。移管対象を増やすための接頭辞による一括の例外を作らない。共有鍵を引き継いだ env では、新しく作る常駐の repository にも引き継いだ鍵を使う。
8. 本 usecase の呼び出し元は、サービス基盤のリポジトリへの払い出しの有無を、既定値を持たず null を許さない真偽値の入力 `provision_service` で明示する。`true` は `env` が dev・stg・prd のいずれかで、`service` がリポジトリと所有者の名前と ID、払い出す3つの Bucket の名前と鍵の alias の名前、払い出しの契約を指定する場合に限る。`false` のとき `service` は null に限る。決定1の4つの role、決定5の役割ごとの4枚の CI 用の boundary、決定6の parameter、ならびに払い出し専用の権限の有無は `provision_service` だけで決める。専用の権限は、本リポジトリの apply-identity role の作成・設定権限と、plan role と apply-identity role の読み取り権限とする（deployment-identity/ADR-0201 決定3）。Bucket と鍵の alias の名前は `service` から受ける。払い出す鍵を作る権限は、state-backend/ADR-0002 決定6に従い、鍵を作る時点までに有効にする。
9. dev・stg・prd の identity root は `provision_service` に `true` を、管理・security・log-archive の identity root は `false` を指定する。各 root は同じ値を本 usecase と state-backend の両方に渡す。`true` の root は、同じ root の state-backend の出力 `service_bucket_names` と `service_key_alias_names` を、`service` の対応する名前に渡す。

## 検討した代替案

### 案A: サービス資源の Action の列挙をサービス基盤のリポジトリが持ち、本リポジトリは boundary だけを持つ

用途を足すたびに本リポジトリを変えなくてよい。ただし CI の role の Allow を、サービス基盤のリポジトリが自分で広げられることになる。広げる経路を boundary だけで止めるには、boundary の Allow の上限が実質的に Action の全体になり、repository-wide/ADR-0301 (least-privilege-policy) 決定8 の、Allow の `*` と `service:*` の禁止を boundary の列挙で守る意味が薄れる。

### 案B: CI の boundary と、サービス基盤のリポジトリが作る role の boundary を1枚にする

boundary の数が減る。ただし push の role の上限が CI の role の上限まで広がり、deployment-identity/ADR-0201 (enumerated-permissions) 決定14・15 が usecase ごとに分けた上限を崩す。

### 案C: 移管する既存の資源に、接頭辞の一括の例外を作る

移管の後も接頭辞で資源を分けられる。ただし例外の範囲が、移管しない本リポジトリの資源にも当たりうる。ARN で特定すれば、移管した資源だけを対象にできる。

## 保証範囲

- 保証することは現時点ではない。決定1–9の保証は、検証方法に挙げた検査を配線し、その検査で確認できる範囲で記す。
- サービス基盤のリポジトリが決定4の列挙の内で作る資源の形と保護、および boundary の拒否のほかの経路で同リポジトリの CI role が本リポジトリの state に届かないことは保証しない。権限の変更と鍵の作成を同じ昇格に含めたとき、IAM の反映が初回の `CreateKey` に間に合うこと、初回の apply が完了すること、一定回数の再実行で完了することも保証しない。
- 保証しないこと: apply の job 全体について、払い出した backend の操作とサービス資源の変更が互いに隔離されることは保証しない。同じ保護された apply の environment から、同じ job が backend の role と資源の role の両方を直接引き受けられる。各 role の権限と boundary が限定するのは、その role の資格情報で行う操作である。

## 検証方法

- Policy Test: 4つの role の信頼条件の完全一致とワイルドカードの不在、backend の role と資源の role だけが同じ apply の environment を信頼し plan と lock の解除の role がそれぞれ別の environment を信頼すること、本リポジトリの role と同じリポジトリを信頼しないこと、4つの role それぞれへの役割の boundary の付与、boundary の Deny、backend の role にサービス資源の変更が無く資源の role に払い出した state・lock・出力の object の読み書きと払い出した鍵の暗号操作が無いこと、IAM role の作成・変更が資源の role だけに用途ごとの boundary の ARN を条件に在ること。plan の role 自身の policy が許す変更系の Action が `s3:PutObject` だけで、その Resource が払い出した plan の出力の Bucket の中の object の ARN に限られること。lock の解除の role の `s3:ListBucket` の Resource が払い出した state Bucket の ARN に限られ、`s3:prefix` の `StringEquals` と読み取り・削除の object が同じ lock の object の key の集合でワイルドカードを含まないこと、復号を Key Policy が暗号化コンテキストで同じ object に限ること（決定2・3・5）。`s3:prefix` と読み取り・削除の object が払い出しの契約の lock の key と完全一致することは Unit Test が見る。boundary の Allow の列挙は、その role の inline policy の Allow と役割ごとの KMS の操作の上限を合わせたものと一致することを Unit Test が見る
- Contract Test で `provision_service` の型、既定値がないこと、null を許さないこと、および `env`・`provision_service`・`service` の許される組と拒む組を検査する（決定8）。
- 6つの実 identity root の module 呼び出しを HCL の配線検査で調べる。両 usecase に渡す真偽値を各 root の期待値と照合し、3つの root では `service` の Bucket と alias の名前が同じ root の state-backend の該当する出力を参照することを検査する（決定9）。
- Unit Test で各 identity root の mock plan を検査し、3つの root に4つの role、役割ごとの4つの CI 用の boundary、契約の parameter があり、ほかの3つにはないこと、および parameter の値を確かめる。`true` では `service` の属性が plan 時に未確定でも、これらの構成物の個数が決まることを検査する（決定1・6・8・9）。
- Policy Test で、`true` のとき払い出し専用の管理権限が apply-identity role にあり、専用の読み取り policy が plan role と apply-identity role に付くこと、各文の Action・Resource・Condition が対象を所定の範囲に限ることを検査する。`false` のときは専用の管理文、読み取り policy とその付与がないことを検査する（決定8）。
- 実環境の受け入れ（未配線。dev で行う）: サービス基盤のリポジトリの実際の role で、本リポジトリの state の読み取りと統制の構成物の変更が拒まれること（決定5）
- Policy Test は、新規作成用の repository ARN の範囲について、plan と資源の role の inline policy と各 boundary の生成結果を調べる。各 Allow の Action・Resource・条件が決定4・5・7の組に収まり、必要な組がそろい、`ecr:UntagResource` と所有条件を欠く別の許可がないことを確認する。
- 2026-12-14 の所有者の実際の AWS での実測では、要求と資源の両方に所有の対を求める `ecr:TagResource` で、所有の対付きの新規作成が通り、所有の tag がない既存の repository への同じ対の後付けは拒まれた。`ecr:TagResource` を与えないと対付きの作成は拒まれ、要求の対だけを条件にすると後付けが通った。所有の tag の付け替え・取り外し、所有の tag がない repository の読み取りと lifecycle の書き込みは拒まれた。所有の対とほかの key を併せた作成は通った。

## 見直し条件

- 決定4 の列挙を足す変更の頻度が、サービス基盤のリポジトリの変更を妨げるようになった場合
- サービス基盤のリポジトリが IAM の role を作る用途が `image-registry` の push の role のほかに増えた場合（用途ごとの boundary の置き方）
