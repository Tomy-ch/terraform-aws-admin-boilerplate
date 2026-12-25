## ホストで起動する運用機構の入口の区分の印の検査（ADR-0503 決定4、scripts/workflow/host-entry-lint）
##
## 印の形と区分の語彙、何を誤りにするかは scripts/README.md の host-entry-lint 行が持つ。

.PHONY: host-entry-lint ## ホストで起動する入口が決定4 の区分の印を持ち、道具がその区分の前提を使うコードを持つかを検査
host-entry-lint:
	@$(call RUN_SCRIPT,workflow/host-entry-lint,check)
