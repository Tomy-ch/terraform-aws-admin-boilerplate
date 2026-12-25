## Markdown の体裁の検査
##
## 除外は .markdownlint-cli2.yaml の ignores: に集約する（エディタ拡張と同じ結果にするため）。

MD_GLOBS := "**/*.md"

.PHONY: md-lint ## Markdown の体裁を検査
md-lint:
	@$(NODE_TOOL) markdownlint-cli2 $(MD_GLOBS)

.PHONY: md-fix ## Markdown の体裁を自動修正
md-fix:
	@$(NODE_TOOL) markdownlint-cli2 --fix $(MD_GLOBS)

.PHONY: adr-lint ## ADR の構造と、外から ADR を指すリンクを検査
adr-lint:
	@$(call RUN_SCRIPT,lint/adr-lint,)

.PHONY: skill-lint ## スキルと役が名指しした make target と、スキルが名指ししたスキル / パスの実在を検査
skill-lint:
	@$(call RUN_SCRIPT,lint/skill-lint,)

.PHONY: doc-router-lint ## 編集先を統べる文書を引く表（.agents/doc-router/routes.conf）の行が壊れていないかを検査
doc-router-lint:
	@$(call RUN_SCRIPT,lint/doc-router-lint,)

.PHONY: doc-pair-lint ## Markdown の文書が英語の正本と日本語の訳（X.ja.md）の対として揃い、構造が一致するかを検査
doc-pair-lint:
	@$(call RUN_SCRIPT,lint/doc-pair-lint,)

.PHONY: ref-record-lint ## ユースケースと一般 module の README が公式実装の参照記録を持つかを検査
ref-record-lint:
	@$(call RUN_SCRIPT,lint/ref-record-lint,)

# v1.0.0 で削除: #141
.PHONY: plan-ref-lint ## 計画文書の外の追跡ファイルが、v1.0.0 で消す計画文書を参照しないかを検査
plan-ref-lint:
	@$(call RUN_SCRIPT,lint/plan-ref-lint,)
