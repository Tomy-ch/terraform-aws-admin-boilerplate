# account-baseline 手順書

## 1. 設定の概要

アカウントごとに、アカウントとリージョンに1つしか置けない安全側の設定を常駐させる（[`usecases/account-baseline/README.md`](../../usecases/account-baseline/README.md)）。設定は、そのアカウントの workload root が account-baseline を呼び、CI が apply して作る。人が行うのは、その root が account-baseline を呼ぶ変更の merge より前の2つである。

1. AWS Config を置くアカウントで、apply の作成を止めるものが無いことを確かめる
2. セキュリティの代替の連絡先を、Terraform の外の parameter に置く。連絡先は個人の情報なので、リポジトリには置かない

| 実施者 | 担当 |
| --- | --- |
| そのアカウントの profile を持つ人 | 配線の前の確認と、parameter を置くこと |
| リポジトリの管理者 | root が account-baseline を呼ぶ Pull Request と、apply の後の plan の確認 |

各アカウント（admin・security・log-archive・dev・stg・prd）のそれぞれで、そのアカウントの profile で行う。メンバーアカウントへの割当は書き込みの権限を持たないので、メンバーでの 3.2 は、そのアカウントの break-glass の role の profile で行い、使ったことを記録する（[`member-bootstrap.md`](member-bootstrap.md) の 3.5）。この手順書の make の入口は、region を `ENV` の workload root（`env/<ENV>`）の provider の region から読み、その root が無い env では動かない。3.6 の既定の VPC の2つの入口だけは、identity root（`env/<ENV>/identity`）から読む。

そのアカウントの identity root が、workload root より先に apply されていること。CI の plan と apply の role が parameter を読む権限は、identity root の `deployment-identity` が持つ（`usecases/account-baseline/README.md` の「依存するユースケースと判断 Issue」）。

## 2. 設定完了後の状態

- Config を置くアカウントで、Config の service-linked role（`AWSServiceRoleForConfig`）が無く、使うリージョン（provider のリージョンと us-east-1）のそれぞれに configuration recorder と delivery channel が無い。どれも account-baseline の apply が作る
- parameter `/<project>/account-baseline/security-contact` が、そのアカウントの workload root の provider の region に、型 String で在る。値は key `name`・`title`・`email_address`・`phone_number` だけを持つ JSON の object で、それぞれが account-baseline の variable `security_contact` の validation に通る

## 3. 手順

### 3.1 配線の前に、Config の作成を止めるものが無いことを確かめる

1. 次の入口が、1回で2つを確かめ、すべての項目を `✅`・`❌` で出す。1つでも NG なら NG で終わる

   ```sh
   make setup-account-baseline-preflight-check PROFILE=<そのアカウントの profile> ENV=<env>
   ```

   - Config の service-linked role が無いこと。account-baseline はこの role を作るので、在れば作成が落ちる
   - Config を置くリージョン（使うリージョン: env の root の provider のリージョンと us-east-1）のそれぞれに、configuration recorder と delivery channel が無いこと。Security Hub の central configuration や Control Tower などが先に作っていれば、作成が落ちる

   Config を置くリージョンと env は、入口が `usecases/account-baseline` の Terraform（module `config_recorder` の `regions` が引く `modules/default-regions` の `used_by_partition` と、`count`）と、make が渡す env の root の provider のリージョンから毎回読む

2. NG なら配線しない。何が作ったかを確かめ、扱いを決めてから 1 をやり直す。recorder と delivery channel はリージョンに1つしか置けず、account-baseline は既存のものを取り込まない（[`usecases/account-baseline/README.md`](../../usecases/account-baseline/README.md) の故障モードの表）

### 3.2 代替の連絡先の parameter を置く

1. 次の入口で、parameter `/<project>/account-baseline/security-contact` を置く。すべてのアカウントで行う

   ```sh
   make setup-account-baseline-security-contact PROFILE=<そのアカウントの profile> ENV=<env>
   ```

   - 4つの値（氏名・役職・メール・電話番号）を、表示せずに2回ずつ打ち込む。2回が一致しないか、account-baseline の variable `security_contact` の validation（入口が `usecases/account-baseline/variables.tf` から毎回読む）に通らなければ、書かずに終わる。そのときのメッセージは key だけを名指し、値を出さない
   - 書く前に、置くか置き直すかと、変わる key を示し、project の名前の打ち込みを求める。値は示さない
   - 置いた後に読み直し、打ち込んだ値と一致することを確かめる
   - 既に打ち込んだとおりなら書かない。型が String でない parameter が在れば、書かずに終わる。置き直すかは人が決める

2. 連絡先を変えるときも、1 をやり直す。parameter が在れば、変わる key を示して置き直す。workload root の次の apply が、アカウントの代替の連絡先を置き直す

値は parameter にだけ置く。リポジトリ、Pull Request、issue、CI のログに書かない。入口は値を出力にもエラーにも出さず、aws へは引数でなく、所有者だけが読める一時ファイルで渡す。

型は String とする。CI の plan と apply の role は、この parameter を `ssm:GetParameter` で読む（`deployment-identity`）。env の root は値を account-baseline の `security_contact` へ渡し、variable は `sensitive` なので plan の表示には出ないが、Terraform の state には平文で残る。state の保護は state の Bucket と鍵が持つ（[`usecases/state-backend/README.md`](../../usecases/state-backend/README.md)）。

### 3.3 VPC Block Public Access の作成が taint されたときに、state を取り込み直す <!-- v1.0.0 で削除: #141 -->

初めて VPC Block Public Access を設定するアカウントとリージョンでは、AWS 側の設定は進むのに、provider の待ちが作成を失敗にして taint することがある。apply の診断の行は `kind=bpa-default-state` で、その後の `回復:` の行が、この節の入口と region を名指す。原因と回復の要否の判断は [`usecases/account-baseline/README.md`](../../usecases/account-baseline/README.md) の故障モードの表が持つ。 <!-- v1.0.0 で削除: #141 -->

メンバーのアカウントでは、使うリージョンの外への要求を SCP（`deny-enable-region`）が拒む。break-glass の role はその例外なので（organization-baseline/ADR-0101 決定9 の但し書き）、使うリージョンの外のリージョンもこの入口で取り込み直せる。 <!-- v1.0.0 で削除: #141 -->

1. CI の apply を走らせ直さない。taint された resource の replace は、削除の側で provider の既定のリージョンの設定を外す。replace は `PLAN-STATE-*` が止める <!-- v1.0.0 で削除: #141 -->
2. その env の CI の apply が走っていないことを確かめ、デプロイブランチか線に含まれる commit を checkout してから、`回復:` の行が名指す入口を、そのアカウントの break-glass の role の profile（[`organization-baseline.md`](organization-baseline.md) の 3.14）で実行する <!-- v1.0.0 で削除: #141 -->

   ```sh
   make local-bpa-reimport-<env> REGIONS=<region>,<region>
   ```

   - 呼び出し元と作業ツリーと HEAD を、手元の apply の入口（`make local-plan-<env>-*`）と同じく確かめてから init する
   - 名指した region のそれぞれで、AWS 側の設定が宣言の mode（`block-bidirectional`）で `update-complete` であることを読み取りで確かめる。1つでも違えば state に触らずに止まる。反映を待ってからやり直す
   - region のそれぞれで、resource が state に在れば外し、`<region>@<region>` で import する。region を付けない import は provider の既定のリージョンを state に書く
   - 取り込んだ state の id と region がその region で、mode が宣言のとおりであることを確かめる
3. CI の apply を走らせ直す前に、workload root の plan で、取り込み直した resource の replace が消え、残りの変更が、止まった apply が作るはずだった resource の作成だけであることを確かめる。admin・security・log-archive は `make local-plan-<env>-workload` で、手元の plan の入口を持たない dev・stg・prd は drift の run（`gh workflow run terraform-drift.yaml`）の `drift-<env>-workload` の job summary で見る <!-- v1.0.0 で削除: #141 -->
   - drift の run では、job の成否ではなく job summary の中身で読む。変わる resource の一覧は、plan の変更の行と、state と読み直した実態の差の行を、分けずに並べる。plan の側の件数は plan の要約の行が持つ。一覧に VPC Block Public Access の replace の行が無く、plan の要約が `No changes.` か作成だけであればよい <!-- v1.0.0 で削除: #141 -->
   - 初めての apply の直後は、作成したときの state と読み直した実態の差（属性の名前が付いた `update` の行。`tags` や `recording_group` など）で判定が drift になり、job が赤になることがある。同じ resource に plan の変更の行が無ければ、この差は宣言との差ではなく、手順4 の apply が state を書き直すと消える <!-- v1.0.0 で削除: #141 -->
4. CI の apply を、手順3で確かめた木と同じ commit で走らせ直す。失敗した apply の run を走らせ直すか、その commit を昇格する。別の commit を昇格するなら、その昇格の Pull Request の plan で手順3を確かめ直す。成功した後に drift の run を起こし、その env の `drift-<env>-workload` の job が成功で、判定が clean（0 件）であることを確かめる <!-- v1.0.0 で削除: #141 -->

途中で落ちても、2 をやり直せばよい。state から外したが import できていない region は、import だけをする。 <!-- v1.0.0 で削除: #141 -->

### 3.6 既定の VPC を一度だけ消す

各アカウントの、既定で有効な全リージョン（`usecases/account-baseline` の module `regional_controls` の `regions` が引く集合）の既定の VPC を、依存の無いものだけ一度だけ消す（[account-baseline/ADR-0105](../../usecases/account-baseline/docs/adr/0105-no-default-vpc.md) 決定2、[ADR-0601](../adr/0601-change-delivery-path.md) 決定11 の例外）。所有者が行う。メンバーアカウントでは、立ち上げの間（[`member-bootstrap.md`](member-bootstrap.md) の 3.3 の6）に、そのアカウントの break-glass の role の profile で行い、使った日と目的を Pull Request に書く。使うリージョンの外への要求を SCP が拒み、例外になる人の主体は、立ち上げの中のアカウントの break-glass の role だけである（[organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md) 決定9）。
v1.0.0 までは、立ち上げを閉じたアカウントの break-glass の role も例外である。 <!-- v1.0.0 で削除: #141 -->
管理アカウントでは、EC2 に書ける profile で行う。

1. 確かめだけを打ち、リージョンごとに「無い」「消す」「書かない（依存の数）」「読めない」を見る。この入口は書かない

   ```sh
   make setup-account-baseline-default-vpc-check PROFILE=<profile> ENV=<env>
   ```

   - 依存として数えるのは、ENI・instance・VPC endpoint・NAT gateway・peering（要求側と受け側）・既定でない subnet・既定でない security group・既定でない network ACL・VPN gateway の接続・Transit Gateway の接続・egress-only IGW・flow log・main でない経路表（関連付けの無いものを含む）・2つ目からの IGW と、main の経路表の local と既定の経路（IGW へ）のほかの経路である。どれかが在るリージョンは「書かない」
   - 入口は、region を、そのアカウントの identity root（`env/<env>/identity`。管理アカウントは `env/admin/identity`）の provider から読む。workload root は立ち上げを閉じた後に足すので、立ち上げの間は無い
   - 資格情報のアカウントが、管理アカウントが共有するアカウントの ID の一覧（parameter `/<project>/organization-baseline/account-ids`）の `ENV` の ID（admin は管理アカウント）でなければ、EC2 を読まずに止まる。profile は、その parameter を `ssm:GetParameter` で読めること。一覧で2つの env が同じアカウントに解けるときも止まる
   - 「書かない」か「読めない」リージョンが在れば NG で終わる。どちらも消さない
   - 既定の subnet を暗黙に使う起動設定（launch template ほか）は、この数には現れない。使っていないことを、利用者に確かめる

2. 「書かない」のリージョンは、依存を外して（サービスが管理する ENI は親のサービスで外す）から 1 をやり直す
3. 消す。入口は「消す」のリージョンを示し、project の名前の打ち込みを受けてから、リージョンごとに読み直して同じなら、既定の subnet・IGW（外してから）・既定の VPC の順に消し、読み直して無いことを確かめる

   ```sh
   make setup-account-baseline-default-vpc-delete PROFILE=<profile> ENV=<env>
   ```

   - 読み直すと変わっていたリージョンは書かずに `❌` にする
   - 書き込みが途中で失敗したら止め、残りのリージョンを出す。1 で残りを確かめてからやり直す。IGW を外した後の削除が失敗したときは、外した IGW の ID を出す。外した IGW は 1 では見えないので、その ID の IGW を人が消す
   - 消してあるリージョンは何もしない。作り直しても、元の VPC と subnet の ID には戻らない

4. 1 をもう一度打ち、すべてのリージョンが「無い」ことを確かめる
