## Terraform のソースから、このリポジトリが外のものと接する点（接触点）の候補を列挙する
##
## 列挙と数の突き合わせ（ADR-0702 決定13-15）は scripts/repo/contact-points が持つ。ここは起動するだけである。
## 判定はせず、どの検査の組にも入れない。

.PHONY: contact-points ## Terraform のソースから接触点の候補（provider・state の置き場・共有の parameter ほか）を TSV で出す（0件なら失敗）
contact-points:
	@$(call RUN_SCRIPT,repo/contact-points,list)
