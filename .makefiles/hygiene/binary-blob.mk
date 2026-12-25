## 実行形式の混入の検査（scripts/lint/binary-blob-lint）
##
## 見るのは head の木ではなく、Pull Request がベースの上へ積んだ commit が足した blob である。何を落とすかは
## scripts/README.md の binary-blob-lint 行が持つ。範囲の両端の渡し方と、空の起点の解決は commitlint-range と同じ
## （.makefiles/github/commitlint.mk）。

.PHONY: binary-blob-lint ## Pull Request が積んだ commit の範囲に、実行形式（ELF・Mach-O・PE）の blob が無いことを検査
binary-blob-lint: export RANGE_FROM = $(call literal_value,COMMITLINT_FROM)
binary-blob-lint: export RANGE_TO = $(call literal_value,COMMITLINT_TO)
binary-blob-lint:
	@$(RANGE_FROM_RESOLVE) && $(call RUN_SCRIPT,lint/binary-blob-lint,"$$@") binary-blob-lint check -from "$$RANGE_FROM" -to "$$RANGE_TO"
