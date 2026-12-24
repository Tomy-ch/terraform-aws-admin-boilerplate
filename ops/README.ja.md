> このファイルは `README.md`（正本・英語）の日本語の訳です。直接直さず、正本を直してから合わせます。

# ops

Terraform の宣言の外の AWS の操作（[ADR-0606](../docs/adr/0606-out-of-band-aws-operations.md)）の宣言を置く場所です。
機構そのもの（運用機構 `ops-migrate`）は [`scripts/aws/ops-migrate`](../scripts/aws/ops-migrate/) に在ります。

| path | 中身 |
| --- | --- |
| `control.json` | 制御ファイル。機構が生成した argv を照らすルールの並び |

**ルールの意味と形はここに書きません。** 照合の順・アクション・項目・`match` の要素は ADR-0606 決定9・10 が、
制御ファイルで上書きできない組み込みの拒否は同 決定11 が持ちます。

制御ファイルの検査は `make ops-migrate-check` です。何を落とすかは
[`scripts/README.md`](../scripts/README.md) の `ops-migrate` の行と、ADR-0606 の「検証方法」の決定9・10 の行が持ちます。
