# ADR-0601: 変更経路を Git に限定し、apply を merge 後の CI/CD で行う

- Status: Accepted
- Date: 2026-10-21
- Scope: repository-wide
- Related: ADR-0102, ADR-0103, ADR-0202, ADR-0301, ADR-0401, ADR-0402, ADR-0501, ADR-0602, ADR-0603, ADR-0604, ADR-0606

## Context

Terraform は、誰がどこから実行しても同じ state を書き換えられる。実行経路を決めないと次が起きる。

- ローカルからの apply と CI からの apply が競合する
- 適用されている構成に対応する commit が特定できない
- レビューを経ていない構成が実環境に存在する
- Git と state と AWS の三者が互いに食い違い、どれが正かを判定できない

ADR-0401 は検証レイヤーを定義したが、検証がどの時点で実行され、何が通ったときに実環境へ反映されるかは決めていない。ADR-0202 は公開契約の安定性を保証するが、その保証は「適用される構成が Git 上の構成と一致する」ことを前提にしている。前提が成立しなければ、契約の保証は実環境に対して意味を持たない。

また、AWS Console や外部システムによる Git 外の変更は、リポジトリ側の設計では防止できない。検出できるかどうかだけが設計の対象になる。

アプリケーションの成果物（コンテナイメージ）の版は、インフラの構成とは別の主体が、別の頻度で変える。利用側のリポジトリの CI（発火側）が成果物を作り、マイグレーション等の単発のタスクを実行し、その成功を確かめてから Service を更新する。ECS では、新しいイメージで単発のタスクを実行するには、そのイメージを指す Task 定義の revision が要る。RunTask の override はコンテナのイメージを変えられない（AWS API Reference の `ContainerOverride`）。版の選択まで Git の経路に載せると、発火側は単発のタスクと Service の更新を1つの発火で続けて行えない。

## Decision

### Desired State

1. インフラの正となる状態を、Git リポジトリ上の Terraform コードが宣言する資源とその属性とする。ただし、実行中のアプリケーションの成果物の版の選択は、発火側が所有する外部の状態として除く。除く属性は決定20 の一覧に限る。また、既に在る組織のアカウントを、使うリージョンで、Amazon Macie の委任管理者からメンバーとして初回に登録することは、宣言の外とする（決定11）。
2. 基本の流れを次とする。

   ```text
   Pull Request（リリース線へ）
       ↓
   Static Analysis / Security / Unit / Contract / Policy
       ↓
   terraform plan
       ↓
   Review
       ↓
   Merge（リリース線）
       ↓
   Pull Request（リリース線からデプロイブランチへ）
       ↓
   同じ検証と terraform plan、Review
       ↓
   Merge（デプロイブランチ）
       ↓
   terraform apply
   ```

3. Pull Request で実行するのは `terraform plan` までとする。例外は決定4 の sandbox への apply だけとする。その apply が当てる木は、リリース線か hotfix の線へ merge され、レビューを経た commit の木とする。ADR-0603 決定31 の検査で、デフォルトブランチからの到達性と、merge の結果の木と head の木の一致を確かめる。同じ head の commit を運ぶ昇格の Pull Request は、決定4 に従って、その commit の sandbox への実 apply の成功を共有できる。各宛先は、その宛先について決定31 の検査と plan を通す。

### 実行の主体

4. env ごとに、固定名の保護ブランチを1つ、その env のデプロイブランチとして置く。デプロイブランチへの merge の後、CI/CD がその env へ apply する。リリース線と hotfix の線は変更を集める線であり、デプロイブランチを持つ env へ apply しない。デプロイブランチは、宣言がそのブランチに名指す線のどれかがデフォルトブランチである間に、デフォルトブランチから到達できる commit を運ぶ Pull Request の merge だけで変更を受け取る（ADR-0603 決定31）。どの env にどのデプロイブランチを置くかは、分岐のパターンの単一宣言（ADR-0603 決定1）が持つ。

    検証の器（sandbox）はデプロイブランチを置かない。リリース線か hotfix の線からデプロイブランチへの Pull Request で、CI がその head の commit の木を sandbox へ実際に apply する。その成功は merge の条件に数えない（ADR-0603 決定35）。リリースされていない変更を本番の前に実環境へ当てる確かめは、prd の受付が develop か staging の apply の成功を求めることで行う（ADR-0603 決定43）。sandbox は、リリースされていない変更をデプロイブランチへ入れる前に実際に apply して確かめる場所である。成功の確認は次に従う。

    - sandbox への apply を行う workflow 全体を1つの concurrency の group で直列にする。照合はその排他を取った後に行い、同じ排他の下で省略または実 apply を判定する。検証のための複製の作成と破棄（ADR-0401 決定14）は別の group で行う。
    - 照合と実 apply は、その run の Pull Request について ADR-0603 決定31 の検査が成功したことを要する。fork、Dependabot の起動、Dependabot が作成した Pull Request、および head がその線の先頭でなくなった run は、照合の前に拒む。実 apply を行う各 job でも、資格情報の取得前にこれらを拒む。照合には AWS の資格情報を与えず、base の commit の照合コードを使う。
    - 共有できる成功元は、所定の sandbox apply workflow を、同じリポジトリの線から宣言上のデプロイブランチへの昇格の Pull Request が起動した run の、特定の attempt とする。その Pull Request が出所の検査と拒否条件を通り、identity root と workload root が同じ完全な head SHA を checkout し、その木をこの順に実際に apply して、ともに成功したことを確認する。成功元の Pull Request、run、attempt、head SHA を実行記録から追えることを要する。同名の check の成功と、照合による省略を、実 apply の実績に数えない。
    - 照合時点で、その成功元より後に CI が sandbox への実 apply を開始していないことを確かめる。対象には、別の SHA、再実行、開始後に失敗または取り消された apply、片方の root だけに達した apply を含む。
    - 以上を確認できたときは実 apply を省く。履歴を確かめた結果、有効な成功がなければ identity root、workload root の順に実 apply する。必要な記録の欠落、読み取りの失敗、開始順の不明により判定できないときは、照合を失敗させる。
5. 人がローカル環境から本番環境へ直接 apply しない。
6. apply 対象の Terraform コードは、merge された commit と一致しなければならない。決定4 の sandbox への apply では、線へ merge された Pull Request の head の commit がそれに当たる。plan を取得した commit と apply する commit が異なる経路を作らない。
7. 本番相当の環境への適用に、承認を要する機構（environment protection 等）を用いてよい。

### 検証との関係

8. Pull Request 契機で実行するレイヤーは ADR-0401 決定8 に従う。本 ADR はそこへ `terraform plan` と Infracost（ADR-0501 決定24）を加える。
9. AWS credentials を要する検証を、要さない検証より先に実行しない。credentials の取得失敗によって ADR-0401 決定6 のレイヤーが巻き添えで失敗する順序を採らない。`terraform` を AWS credentials 付きで実行する job（`terraform plan` を含む）は、ADR-0103 のコード実行の検出の成功に依存させる。
10. 検証が失敗した Pull Request を merge しない。デプロイブランチへの merge は apply を起動するので、その merge の可否は実環境への適用の可否と同義である。リリース線へ merge した commit は、昇格でそのままデプロイブランチへ入る（決定4）ので、リリース線への merge にも同じ検証を課す。昇格の Pull Request は、線の検証（ADR-0603 決定37）の成功が付いた commit だけを運び、コードの検査を走らせ直さない。昇格の Pull Request は、その CI の plan の行と変わる resource の一覧が、本文に書いた見込みと一致することを確かめて merge する。見込みに無い変更（destroy を含む）と、取り消せない変更を含むときは、merge の前に人が止める。env が admin のデプロイブランチへの昇格には、ADR-0603 決定40・41 の受付を加える。

### Drift

11. Drift Detection を deployment 機構の代替として使用しない。通常の変更反映は Git → CI/CD → AWS の経路のみで行う。例外は、決定20 の一覧の属性を発火側が変えることと、既に在る組織のアカウントを、使うリージョン（repository-wide/ADR-0209 決定8）で、Amazon Macie の委任管理者からメンバーとして初回に登録することと、既に在るアカウントの、repository-wide/ADR-0209 の集合のリージョンの既定の VPC を、依存の無い組に限り、所有者が ADR-0702 決定27 の書き込みの入口で一度だけ消すこと（account-baseline/ADR-0106 決定2）と、どの root の宣言にも無い資源と state から外した資源への書き込みを、承認した manifest の行だけとして ADR-0606 の機構で行うこと（その経路と記録と照合は ADR-0606 が持つ）だけとする。Macie の登録は、その登録を Terraform の宣言として持てない場合に限り、所有者が ADR-0702 決定27 の書き込みの入口で、まだ登録されていない組にだけ行う。メンバーの停止・関連づけの解除・削除は、この例外に含めない。既定の VPC の削除は、作り直しとほかの資源の削除を含めない。
12. Drift Detection を、宣言か state に在る resource についての次の検出に用いる。

    - AWS Console からの手動変更
    - 外部システムによる変更
    - AWS 側で変更された属性
    - Terraform 管理外の変更のうち、管理下の resource の属性か、一覧を排他的に持つ resource に現れるもの
    - 管理下の resource の、Terraform の外での削除

    検出は、env のデプロイブランチの先頭の木に対する plan で行い、宣言との差と前回の state との差の両方を drift とする。決定20 の一覧の属性の変化は発火側の正規の変更であり、検出の対象としない。外すのは一覧の resource type と属性の組だけで、同じ resource のほかの属性は外さない。その属性が指す先の中身は除かない。中身の検出は決定23 による。role（`aws_iam_role`）の `inline_policy` と `managed_policy_arns` は、同じ module の inline policy（`aws_iam_role_policy`）と付与（`aws_iam_role_policy_attachment`）の Terraform 自身の写しであり、refresh した値が、同じ plan で refresh したそれらの resource の集合とちょうど一致し、前回の state の値の inline policy の名前と付与の ARN がどれもその集合に在り、同じ module に同じ名前の role が1つだけのときの前回の state との差は、写しの古さとして検出の対象としない。実態の変化は、それらの resource と、一覧を排他的に持つ resource の側の差として検出する。drift の検出の plan は、決定23 の `check` block の結果を読まない。決定11 の Macie のメンバーの登録は、宣言にも state にも無いので、drift の検出の対象にならない。その状態は、所有者が ADR-0702 決定26 の読み取りの入口で確かめる。

13. drift の解消も Git を経由する。Git 側を実態へ合わせるか、実態を Git の宣言へ戻すかのいずれかを Pull Request として提出する。検出箇所へ直接 apply して差分を黙らせない。
14. drift の自動修復を行わない。検出は通知であり、適用の起動条件としない。

### 本 ADR で決定しない事項

15. state backend の選定は本 ADR の対象外とし、別 ADR で決定する。state の分割単位は ADR-0604 が決める。環境（dev / stg / prd 等）の表現方法は ADR-0102 決定11-12 が決める。
16. 本 ADR が前提とするのは、apply が排他制御（lock）のもとで実行されることのみとする。この前提を満たさない backend を採用する場合、決定6 の保証は成立しない。

### apply の失敗

17. identity root の apply で、apply を行う role 自身の inline policy の作成・更新、その role への管理 policy の新規付与、またはその role に付いている customer managed policy の本文の更新が、その role に許可を加えたときは、CI は同じ job の同じ attempt で1回に限り、plan からやり直してよい。初回の apply のすべてのエラーが、identity-based policy の Allow が無いことを理由とする拒否であり、拒まれた操作ごとに、その操作の開始より前に対応する権限変更が完了したことを、初回の plan と apply の記録で確かめる。拒まれた Action、対象 resource および許可の条件に使う要求値について、その変更による許可が変更前にはなく、変更後にはあることを確かめる。管理 policy を作って付けるため初回の plan で ARN が決まらないときは、構成の参照と作成の完了記録から同じ policy の instance と ARN を特定し、その付与の完了を確かめる。待機の後、同じ env の同じ root について、決定6 の同じ commit が対象の線の先頭にあることを確かめ、現在の state から plan を取り直す。新しい plan の state で許可の根拠となった本文とその role への適用を再確認し、その入口が要する検査を新しい plan に掛ける。新しい plan の書き込みは、初回の plan にあり、初回の apply で完了していない同じ resource instance の同じ作成または更新の部分集合に限る。書き込み先と変更内容が初回の範囲に収まり、初回に決まっていた値が保たれ、初回に未確定だった書き込み入力を初回の参照先と照合できることを確かめる。新しい plan の drift は、初回の apply に同じ操作の完了の記録がちょうど1つある書き込みが別の resource の計算された属性に写ったものと、初回の apply で作成を完了した resource の空の tag の表し方（null と空の map）の違いに限って許す。写る先は次に限る。inline policy の作成・更新と管理 policy の付与の作成は、その付け先の role（inline policy の名前と本文の組、付いた管理 policy の ARN）に写る。管理 policy の付与の作成は、その role の一覧を排他的に持つ resource（付いた管理 policy の ARN）と、その管理 policy（付与の数）にも写る。Key Policy の作成・更新は、その鍵（Key Policy の本文）に写る。写った値は、初回の plan の変更後の値と一致することを確かめる。それは、inline policy の名前と本文、付与の ARN（初回の plan で決まっていなければ、構成の参照と作成の完了の記録から決めたもの。新しい plan の state でも同じであること）、または Key Policy の本文である。一覧は要素を減らさないことを確かめる。一覧を排他的に持つ resource の一覧は、1つ以上増えることも確かめる。付与の数は、初回の apply で作成を完了した管理 policy で、0 から、完了した付与の付け先の role の数になることを確かめる。それ以外の drift、output の変更、provider の action、取り込み、移動、手放し、削除または置換があればやり直しの apply を行わない。各 apply は決定16 の排他のもとで行う。条件を確かめられないとき、またはやり直しが失敗したときは、その job を失敗とする。決定4 の sandbox では、その失敗を昇格の Pull Request の検査に返す。

    デプロイブランチへの merge の後の apply が、commit の宣言を AWS に対して評価した後に失敗した場合は、前段の判定とやり直しを終えた結果で revert の要否を決める。その状態からの回復は Git の経路で行う。CI は最後に成功した apply の commit を apply し直さない（決定6）。CI が用意するのは、最後に成功した apply の commit へ宣言を戻す revert のブランチまでとし、Pull Request を開いて merge するのは人である（決定10）。revert のブランチは、失敗した apply の merge が運んだリリース線の commit から切り、リリース線へ向ける。デプロイブランチの上では revert しない。そこでだけ戻すと、次にリリース線から運ぶ merge が戻した変更を運び直さず、2本の木が分かれる。リリース線へ merge した revert は、決定4 の経路でデプロイブランチへ運ぶ。この経路でコードの修正を admin へ運ぶとき、先行する apply が失敗したままなら、その回復の昇格の受付に ADR-0603 決定41 の所有者の承認を要する。
18. revert のブランチを用意するために CI が持つリポジトリへの書き込みの資格情報は、その run の間だけ有効な `GITHUB_TOKEN` の `contents: write` に限る。それを持つ job は判定を持たず、道具を導入せず、決まった commit の revert と push だけを行う。戻すかどうかと戻す範囲は、読み取りの権限だけを持つ job が決める。
19. apply の失敗は、revert が merge されるまで後続の apply を止めない。apply は常にデプロイブランチの先頭の木全体を適用するので、後続の apply が成功すれば実環境は Git と一致する。後続の apply はそのブランチへの merge でだけ起きるので、止める必要があるときは、人がそこへの merge を止める。ただし env が admin のデプロイブランチでは、先頭の apply の失敗後、同じ先頭の最新の試行が成功するまで、新しい昇格の受付を失敗させる。例外は ADR-0603 決定41 で所有者が名指した1回の回復の昇格に限る。承認の workflow は所有者が起動し、エージェントは起動しない。

### 発火側が所有する状態

20. Desired State から除く属性を、次の一覧に限る。一覧に無い属性を `lifecycle.ignore_changes` に入れない。属性の全体を表す `all` を用いない。一覧への追加と変更は、本 ADR の変更とする。

    | resource type | 属性 | 発火側が行う操作 |
    | --- | --- | --- |
    | `aws_ecs_service` | `task_definition` | 成果物の版を差し替えた Task 定義の revision の登録と、Service の更新 |
    | `aws_organizations_organization` | `aws_service_access_principals` | 各サービスの側で組織への信頼アクセスを有効にする（人。organization-baseline/ADR-0001） |

    `aws_organizations_organization` の行の操作は人が行い、決定21-23 は当たらない。有効にしたサービスの一覧は、Terraform が宣言しない。

21. 除いた属性が指す先の中身は、Terraform が宣言する。発火側が登録する revision は、Terraform が最後に登録した revision から、成果物の版（コンテナイメージの digest）だけを差し替えたものとする。決定20 の一覧を使う use-case は、元にする revision の識別子を出力として発火側へ渡し、Terraform の宣言の変更が実行中の Service へ届く経路（発火側の次の更新）を、公開契約として README に持つ。
22. 発火側の資格情報は、決定20 の操作と、成果物の push と、デプロイの前のスキャン結果の読み取りに要るものに限る。Task 定義へ渡せる Role を当該 use-case の Task Role と Execution Role に限り、渡し先を ECS のタスクに限る。Service の更新を当該 use-case の Service に限る。
23. 発火側が登録した revision の中身と Terraform の宣言との差は、plan に現れない。これを、当該 use-case の `check` block と、AWS Config の評価による Security Hub の ECS のコントロールで、事後に検出する。Config を常駐させない環境では `check` block だけが残る。

### 管理アカウントへの昇格の受理

24. 管理アカウントへの通常昇格は、promotion-lock が指定した先行 identity apply について、deployment-identity/ADR-0201 決定26の5と候補自身の plan の権限検査が必須の `plan-admin-identity` で成功した場合に限り受理する。先行 apply 直後の照合の失敗・未実行・中断は、対象を変更する理由にも、5を免除する理由にもならない。先行 apply 失敗後に所有者が1回に限り解除する回復の昇格は、決定26の6に従う。排他と merge 直前の照合は promotion-lock の決定が所有する。これらの受理条件を機械的に強制してから構造による延期を有効にする。

## 検討した代替案

### 案A: ローカルからの apply を許容する

緊急時の反映が速く、CI の配線に依存しない。ただし適用された構成に対応する commit が特定できず、レビューを経ない構成が実環境に存在し得る。ADR-0202 の公開契約の保証が、実環境に対して意味を持たなくなる。

### 案B: Pull Request 上で apply まで行い、merge を事後手続きとする

実環境での結果を merge 前に確認できる。ただし main に存在しない構成が実環境へ適用され、Git が Desired State である前提が崩れる。Pull Request を閉じた場合に実環境へ何が残るかが定義できない。

### 案C: drift を検出したら自動的に修復する

Git と実態の乖離が自動的に収束する。ただし drift の原因（意図的な緊急対応か、外部システムの正当な変更か、攻撃か）を判定せずに上書きすることになり、インシデント対応中の変更を巻き戻し得る。検出と適用を分離しないため、Drift Detection が deployment 機構になる。

### 案D: apply の失敗の後、CI が最後に成功した commit を apply し直す

実環境を速く直前の状態へ近づけられる。ただし apply する commit がデプロイブランチの先頭と一致しなくなり、決定6 と古い commit の拒否（ADR-0602 決定14）に反する。Terraform は部分的に適用された変更を取り消す手段を持たないので、直前の commit の apply も同じ理由で失敗しうる。

### 案E: CI が revert の Pull Request まで作る

人の手順が1つ減る。ただし GitHub Actions に Pull Request の作成を許す設定は承認も同時に許し、長期の資格情報（fine-grained PAT）は ADR-0602 の「CI が長期の資格情報を保持しない」に反する。どちらも、承認者数の要件を CI が満たしうる状態を作る。

### 案F: リリース線への merge で apply する

デプロイブランチを置かずに済む。ただし変更を集めることと実環境へ当てることを分けられず、止めるにはデフォルトブランチを動かすしかない。リリース線は版ごとに名前が変わるので、apply の environment を固定名へ狭められず、保護パターンに当たる新しいブランチから apply 系の environment に届く。

### 案G: feature のブランチをデプロイブランチへ直接 merge する

リリース線を待たずに当てられる。ただし同じ変更がリリース線とデプロイブランチへ別々に merge され、2本の木が分かれる。どちらの木が Desired State か（決定1）が決まらなくなる。hotfix の線から直接入れる形も同じである。

### 案H: 成果物の版を env の値として Git に置き、CI の apply が反映する

決定1・11 を例外なしに保てる。実行中の版に対応する commit が常に1つあり、plan と Policy Test が実際にデプロイされる Task 定義に掛かる。ただし、マイグレーション等の単発のタスクを Service の更新より先に実行するには、単発のタスクの版と Service の版を別の値にし、env ごとに2回の変更の経路（リリース線とデプロイブランチへの merge と apply）を通す必要がある。発火側は単発のタスクと Service の更新を1つの発火で続けて行えない。

### 案I: 発火側が版を SSM Parameter へ書き、Terraform が読んで CI が apply する

`ignore_changes` が要らず、Service を変えるのは常に Terraform である。ただし Git は版を持たず（決定1）、plan の時点で読む値が apply までに変わりうる（決定6）。単発のタスクの順序のために案H と同じく2回の apply が要り、発火側が apply の workflow を起動する資格情報も要る。案H と本決定の欠点を併せ持つ。

### 評価

| 評価軸 | 案A: ローカル apply | 案B: merge 前 apply | 案C: 自動修復 | 採用案: merge 後 apply |
| --- | --- | --- | --- | --- |
| Security | 低（未レビュー構成が通る） | 中 | 低（判定なしの上書き） | 高 |
| Testability | 低（検証の通過が前提でない） | 中 | 中 | 高（merge が検証通過と同義） |
| Contract Clarity | 低（適用 commit が不定） | 低（Git が正でなくなる） | 中 | 高 |
| Scope Control | 低 | 中 | 低（Drift が deployment 化） | 高 |
| Reproducibility | 低 | 中 | 中 | 高 |
| 反映の即時性 | 高 | 高 | 高 | 低（意図的） |

## 意図的に捨てるもの

- 緊急時にローカルから即座に適用できること
- merge 前に実環境での適用結果を確認できること
- AWS 側で行われた手動変更がそのまま維持されること
- drift の自動的な収束
- リリース線への merge が、そのまま実環境へ届くこと。当てるのは、リリース線からデプロイブランチへの Pull Request の merge である
- hotfix の修正を、リリース線を経ずに当てること。hotfix の間（デフォルトブランチがリリース線でない間）は、デプロイブランチへ昇格できない
- 1つの env へ、複数のブランチから apply すること
- 実行中のアプリケーションの成果物の版を Git が知っていること。版の記録は、発火側のパイプラインと ECS の Service の履歴が持つ
- Terraform の apply の時点で、Task 定義の変更が実行中の Service へ届くこと。届くのは発火側の次の更新の時点である（決定21）

## 保証範囲

- 保証すること: 決定20 の一覧の属性を除き、実環境へ適用された構成が、デプロイブランチ上の commit に対応し、その木がリリース線でレビューされた commit の木と一致すること（ADR-0603 決定31 の検査が通った merge に限る）。適用が検証を通過した構成であること
- 保証しないこと: Git 外で行われた変更が発生しないこと（検出のみを保証する）。検出から解消までの間、実態が Git と一致していること
- 保証しないこと: apply の失敗から revert の merge まで、または後続の apply の成功までの間、実態が Git と一致していること。revert の apply が成功すること
- 保証しないこと: sandbox への apply の成功が示すのは、その head の木を、実 apply 時点の sandbox の状態に対して適用できたことである。照合で成功を受け取った場合は、照合時点まで、その実 apply より後に CI が sandbox への実 apply を開始していないことも示す。照合後には別の線の apply が共通の sandbox を上書きし得る。CI の外からの変更、merge 時点の sandbox の状態、同じ SHA について実 apply の回数が常に1回になることは保証しない（決定4）
- 保証しないこと: Terraform の外で作られ、宣言にも state にも無い resource（import 漏れを含む）を、drift として検出すること。plan はそれを扱わない
- 保証しないこと: drift の定期実行が走ること。GitHub の schedule は遅延し、落とされ、public のリポジトリでは 60 日の無活動で無効になる。失敗と取り消しは通知する
- 保証しないこと: 実行中の Task 定義の revision が、Terraform が登録した revision であること。発火側が登録した revision の中身が Terraform の宣言と一致すること（事後の検出のみ。決定23）
- 保証しないこと: Terraform の宣言の変更が、発火側の次の更新より前に、実行中の Service へ届くこと（決定21）

## 検証方法

- Static Analysis: apply を行う workflow の契機が、デプロイブランチへの push と、ref や commit を入力に取らない手動の起動に限定されていること（ADR-0602 決定14）。push のブランチが宣言から生成されたものと一致すること（make repo-settings-check）
- 整合の検査（宛先ごとの required の `deploy-source-check-<宛先>`、ADR-0603 決定35）: デプロイブランチへ入る Pull Request について、デフォルトブランチが宣言の線であり、head がデフォルトブランチから到達でき、merge の結果の木が head の木と一致すること（決定4、ADR-0603 決定31）
- 運用機構（make repo-settings-check）: 宣言で、デプロイブランチを持つ env がそれぞれちょうど1つのデプロイブランチを持ち、デプロイブランチが受け取る線が宣言の線であること（決定4）
- Static Analysis で、Pull Request 契機の workflow に含まれる apply が決定3 の sandbox の例外に限られることを確かめる。
- Static Analysis で、所定の昇格 Pull Request を受ける sandbox workflow 全体が1つの排他を持ち、照合が出所の検査の job の成功に、実 apply が出所の検査を含むすべての前提 job の成功に依存し、照合が成功元とする attempt のすべての前提 job の成功を求めることを確かめる。照合は base SHA のコードを読み取り権限だけで実行し、照合前と各 root の資格情報取得前に決定4 の拒否を行うことを確かめる。実 apply は照合が成功して実行を指示した場合に限り、両 root が PR の同じ完全な head SHA を checkout し、identity の成功に続いて workload を実行することを確かめる。
- `make oidc-job-lint` で、検証のための複製を作成・破棄する job の concurrency の group が sandbox apply の group と異なることを確かめる。
- 照合器の単体テストで、成功元の PR・workflow・run・attempt・実 apply の SHA と順序、全 SHA を通じた後続の実 apply の有無を照合することを確かめる。後続の失敗・取消し・片側実行、古い run の再実行、省略した run、読み取りの失敗・記録の欠落を含め、実 apply・省略・照合失敗の各結果を検査する（決定4）。
- Static Analysis: 検証ジョブの実行順序が決定9 を満たすこと
- Static Analysis（make oidc-job-lint）: plan の job を持つ root ごとに drift の job がちょうど1つあり、schedule と入力の無い手動の起動だけで起動し、資格情報を取る前に env のデプロイブランチの先頭の commit を checkout し、結果を GitHub の issue と通知に残すこと（報告の job と失敗・drift の通知の job の存在と `if:` の形）
- Static Analysis: リポジトリへの書き込みの資格情報（`contents: write`）を持つ job が、決定18 の形に限られること（`make contents-write-lint`）
- Static Analysis（HCL）: `lifecycle.ignore_changes` が、決定20 の一覧の resource type と属性の組にだけ現れ、`all` を含まないこと
- Policy Test: 発火側の role の `iam:PassRole` の Resource が当該 use-case の Task Role と Execution Role に限られ、`iam:PassedToService` の条件で ECS のタスクに限られること。`ecs:UpdateService` の Resource が当該 Service に限られること（決定22）
- Contract Test: 決定20 の一覧を使う use-case が、発火側が元にする revision の識別子を出力すること（決定21）
- 実環境（sandbox）: 決定20 の一覧を使う use-case で、Terraform が Task 定義を変えた後、発火側の更新を経て、その変更が実行中のタスクへ届くこと（決定21）
- Unit Test（scripts/tf-local・scripts/lib/ownedattrs）: 外す組が決定20 の表から読まれ、表の外の属性と、同じ resource のほかの属性を外さないこと
- Unit Test（scripts/tf-local）: role の `inline_policy` と `managed_policy_arns` だけが変わった drift を、同じ plan で refresh した同じ module の inline policy と付与の集合にちょうど一致するときに限って外し、子の resource が state に無い、本文が違う（本文は空白・キーの順・数の書き方によらず、値で比べる）、要素の過不足、前回の値にだけ在る inline policy の名前・付与の ARN、ほかの属性が混ざる、同じ module の同名の role、読めない子の場合は外さず、子の resource と一覧を排他的に持つ resource の側の drift は残すこと（決定12）
- Unit Test（scripts/tf-local）で、自分の inline policy の作成・更新、自分への管理 policy の新規付与、自分に付いている customer managed policy の本文の更新について、各拒否に対応する許可の追加と、権限変更の完了から拒まれた操作の開始までの順序を確かめる。初回に ARN が未確定の policy の作成と付与、`iam:PolicyARN` を条件とする `iam:AttachRolePolicy`、役割ごとの `iam:PermissionsBoundary` を条件とする `iam:CreateRole`、条件を持たない `iam:CreatePolicy` を含める。別の role・policy・instance、付与を伴わない作成、本文を変えない更新、別の対象や条件値、既にあった Allow、評価できない要求、明示の Deny、別種のエラーの混在、診断または完了記録の欠落・重複、並行して先に始まった操作では、待機に進まないことを確かめる。
- Unit Test（scripts/tf-local）で、再 plan の state に初回の権限変更が残り、書き込みが初回に未完了の作成・更新の部分集合である場合に限り、新しい plan を apply することを確かめる。拒否に続いて未着手だった変更、残りが空の場合、初回の参照と完了記録に一致する ARN の確定を含める。完了済みの変更の再出現、書き込み先・操作・既知値の変化、更新で書き換える属性の増加、未確定値の照合不能、初回の apply の書き込みで説明できない drift（書き込みの無い role、ほかの属性の変化、本文の違い、完了していない付与の ARN、要素の減少、増えない一覧、0 から始まらないか完了した付与の数と合わない付与の数、作成していない管理 policy の付与の数、別の鍵の Key Policy と完了していない Key Policy、作成していない resource の tag の変化と値の入った tag、読めない形）、output の変更、provider の action、取り込み・移動・手放し・削除・置換では apply に進まないことを確かめる。作成を完了した role と管理 policy の写しと空の tag の表し方、着手されなかった一覧を排他的に持つ resource の付与の ARN、鍵の Key Policy の写しを含む、説明できる drift だけのときは部分集合の照合へ進み、説明できない drift の理由には address（key を伏せる）と変わった最上位の属性の名前を値を出さずに入れることと、開始だけで終わった書き込みを説明の元にしないことを確かめる。
- Unit Test（scripts/tf-local）で、決定17 のやり直しが apply の入口の identity root に限られ、待機後も同じ commit が先頭にあり、期限内に新しい plan の検査をすべて通った場合にだけ、同じ job の同じ attempt で1回行われることを確かめる。workload root、先頭の変更、期限切れ、検査の欠落、2回目の失敗を含める。初回と最終の結果が記録に残り、finish が apply の job の outputs の `failure` を最終の結果で書くことを確かめる。workload の開始と sandbox の成功の照合は上の Static Analysis が確かめる identity root の apply の job の成功を、デプロイブランチの revert の判定はその outputs を読む。

## 影響

- 反映の最短時間は、レビューと merge を含む時間になる。
- 実環境で先に手を入れて後から Git へ写す運用は、drift として検出され、Pull Request として処理される。
- state backend を決める ADR が別途必要になる（決定15）。
- 実環境へ当てるたびに、リリース線からデプロイブランチへの Pull Request が要る。apply の失敗の回復は、リリース線への revert とその昇格の2つの merge になる。
- アプリケーションの成果物の版の更新は、Pull Request を要さない。その代わり、発火側の資格情報が本番で動くコードを決める資格情報になる。その範囲を決定22 が限る。
- 決定17 の拒否に当たると、identity root の apply の job が待機と再計画の間も workflow の排他を持つ。その間、同じ排他を取る後続の run は待つ。待機を経ても IAM が要求を拒むことがある。その場合も初回に成功した変更は実環境に残り、デプロイブランチでは最終失敗の後に revert の要否を判定する。

## 見直し条件

- 検証の所要時間が、インシデント対応で許容できる時間を超えた場合
- 環境の数が増え、単一の apply 経路では表現できなくなった場合
- state backend の決定が、決定16 の前提（排他制御）を満たせない方向へ動いた場合
- GitHub が、Pull Request の作成だけを許し承認を許さない権限を `GITHUB_TOKEN` に与えた場合（決定17 の「人が開く」を見直す）
- sandbox の例外（決定3・4・6）を、ほかの env へ広げる必要が生じたとき。または、リリースされていない変更を sandbox で確かめる必要が無くなったとき
- hotfix の間に、デプロイブランチへ当てる必要が生じたとき（決定4。hotfix の間はデフォルトブランチがリリース線でない）
- 決定21 の経路（Terraform の宣言の変更が、発火側の次の更新で実行中の Service へ届くこと）が成り立たないと分かったとき。案H を再検討する
- RunTask がコンテナのイメージを override できるようになったとき（Context。発火側が revision を登録する理由が消える）
- AWS Provider が、組織のメンバーの Macie の登録を読み戻して置換を出さずに持てるようになったとき（決定11 の Macie の例外を外し、宣言へ移す）
