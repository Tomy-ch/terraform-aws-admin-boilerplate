> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# project-token

project の token が含んではならない、クラウドの種類を表す語の一覧を出力する一般 module（ADR-0102 決定12、[ADR-0210](../../docs/adr/0210-project-token-names-role-not-cloud.md)）。resource と provider を持たない。project の token を受ける usecase の root が呼び、公開 variable の `validation` でこの一覧を読む。

## 持つもの

| 出力 | 値 | 使う側 |
| --- | --- | --- |
| `cloud_words` | クラウドの種類を表す13語の list。`aws`・`amazon`・`gcp`・`google`・`azure`・`microsoft`・`oracle`・`alibaba`・`aliyun`・`alicloud`・`ibm`・`tencent`・`huawei` | `variable "project"` を持つ usecase の root と、別のリポジトリの token を受ける入力（`deployment-identity` の `service.registry_project`、`image-registry` の `project_repositories` のキー） |

語は、Terraform Registry に事業者自身が publisher の provider を持つパブリッククラウドについて、その略称・事業者名・provider の名前である（ADR-0210 決定2）。Registry の tier（official・partner・community）は問わない。`azurerm`・`tencentcloud`・`huaweicloud` の provider の名前は、それぞれ `azure`・`tencent`・`huawei` を含むので、語として別に置かない。

照合は部分一致である（ADR-0210 決定3）。token は区切りの文字を持たないので、語の境目で照らせない。拒む語を部分に含む普通の語の token（`laws`・`paws`・`draws` など）も拒む。

## 持たないもの

- `oci`。`social`・`associate`・`society` など、普通の英単語に広く現れる。Oracle Cloud は `oracle` で拒む（ADR-0210 決定2）
- 利用者の入力。一覧を入力にしない（ADR-0204 決定2）
- 照合の式。usecase の root の `validation` が `alltrue([for w in module.project_token.cloud_words : contains([false], strcontains(var.project, w))])` の形で持ち、その形は層の検査の `LY601` が見る（ADR-0210 決定5）。否定を `!` で書かないのは、単項の式の中身が層の検査の入力に現れないためである

## 保証しないもの

- 一覧が、すべてのクラウドの名前を含むこと
- 頭文字などの略した文字でクラウドを表す token を拒むこと

## 版

- Terraform は `>= 1.6.0, < 2.0.0`。provider を持たない。下限は `terraform test` の要求である（1.6.0 から）。読む側の usecase は、`validation` がこの module の出力を読むので 1.9.0 以上を要る

## 公式実装の参照（ADR-0206 決定7・8）

参照日: 2026-12-23

- 参照した一次資料: Terraform の CHANGELOG の v1.9.0（input variable の validation がほかの object を参照できる）と v1.5.0（`strcontains` 関数）、Terraform の文書の `strcontains` 関数、Terraform Registry の provider の API（`/v1/providers/<namespace>/<name>`）の `hashicorp/aws`・`hashicorp/google`・`hashicorp/azurerm`・`oracle/oci`・`aliyun/alicloud`・`IBM-Cloud/ibm`・`tencentcloudstack/tencentcloud`・`huaweicloud/huaweicloud`
- 命名の規則を持つ Registry module は使わない。一覧は ADR の決定の写しで、外部の module を採らない（ADR-0205 決定2）
- AWS Provider v6.73.0: この module は provider を持たず、Provider の文書から取った知見は無い

採用した知見:

- 事業者自身が publisher の Registry の provider の名前を、語を選ぶ根拠にする
- usecase の `validation` から module の出力を読む（Terraform 1.9.0 から）
- 照合に `strcontains` を使う（Terraform 1.5.0 から）

採用しなかった知見と理由:

- `oracle/oci` の provider の名前の `oci` を語に置くこと: 普通の英単語に広く現れ、役割の名前を広く拒む（ADR-0210 決定2）
