# project-token

A general module that outputs the list of words naming a kind of cloud, which a project token must not contain (ADR-0102 decision 12, [ADR-0210](../../docs/adr/0210-project-token-names-role-not-cloud.md)). It has no resource and no provider. A usecase root that receives a project token calls it, and reads this list in the `validation` of a public variable.

## What it owns

| Output | Value | Consumer |
| --- | --- | --- |
| `cloud_words` | A list of the 13 words naming a kind of cloud. `aws`, `amazon`, `gcp`, `google`, `azure`, `microsoft`, `oracle`, `alibaba`, `aliyun`, `alicloud`, `ibm`, `tencent`, `huawei` | A usecase root that has `variable "project"`, and inputs that receive another repository's token (`service.registry_project` of `deployment-identity`, and the keys of `project_repositories` of `image-registry`) |

The words are the abbreviation, the vendor name, and the provider name of each public cloud whose vendor publishes its own provider on the Terraform Registry (ADR-0210 decision 2). The Registry tier (official, partner, community) does not matter. The provider names `azurerm`, `tencentcloud`, and `huaweicloud` contain `azure`, `tencent`, and `huawei` respectively, so they are not placed as separate words.

Matching is by substring (ADR-0210 decision 3). A token has no separator character, so matching cannot be done at word boundaries. A token that is an ordinary word containing a rejected word as a part (`laws`, `paws`, `draws`, and so on) is also rejected.

## What it does not own

- `oci`. It appears widely in ordinary English words such as `social`, `associate`, and `society`. Oracle Cloud is rejected by `oracle` (ADR-0210 decision 2)
- User input. The list is not an input (ADR-0204 decision 2)
- The matching expression. The `validation` of the usecase root holds it in the form `alltrue([for w in module.project_token.cloud_words : contains([false], strcontains(var.project, w))])`, and the layer check `LY601` inspects that form (ADR-0210 decision 5). Negation is not written with `!` because the operand of a unary expression does not appear in the input of the layer check

## What it does not guarantee

- That the list contains the names of all clouds
- That it rejects a token that names a cloud by an abbreviation such as initials

## Versions

- Terraform is `>= 1.6.0, < 2.0.0`. It has no provider. The lower bound is the requirement of `terraform test` (from 1.6.0). A consuming usecase requires 1.9.0 or later, because its `validation` reads this module's output

## Official implementation reference (ADR-0206 decisions 7 and 8)

Reference date: 2026-12-23

- Primary sources consulted: the Terraform CHANGELOG for v1.9.0 (input variable validation can refer to other objects) and v1.5.0 (the `strcontains` function), the Terraform documentation of the `strcontains` function, and the Terraform Registry provider API (`/v1/providers/<namespace>/<name>`) for `hashicorp/aws`, `hashicorp/google`, `hashicorp/azurerm`, `oracle/oci`, `aliyun/alicloud`, `IBM-Cloud/ibm`, `tencentcloudstack/tencentcloud`, and `huaweicloud/huaweicloud`
- No Registry module that holds naming rules is used. The list is a copy of the ADR's decision, and no external module is adopted (ADR-0205 decision 2)
- AWS Provider v6.73.0: this module has no provider, and no finding was taken from the Provider documentation

Adopted findings:

- Use the names of Registry providers whose vendor is the publisher as the basis for choosing the words
- Read the module's output from the usecase's `validation` (from Terraform 1.9.0)
- Use `strcontains` for matching (from Terraform 1.5.0)

Findings not adopted and reasons:

- Placing `oci`, the provider name of `oracle/oci`, as a word: it appears widely in ordinary English words and would broadly reject role names (ADR-0210 decision 2)
