## ホストで実行する道具の導入。**`mise install` は mise.toml の全エントリ（disable_tools を除く）を入れる** —— ここが
## 入れるのはその部分集合、手元での実行がホストである道具だけである。
##
## terraform は ADR-0503 決定4 の表の「ホスト」行に当たり、理由は同 ADR 決定5 が持つ。pnpm は同表の
## lockfile 行で、理由は同 決定4 が持つ。AWS CLI は同表に行が無く、理由は ADR-0504 が持つ。
## RUNNER_MODE=host の npm の道具も、この pnpm が lockfile から入れる（.makefiles/runner.mk の
## NODE_TOOL）。uv は同表の lockfile 行で、RUNNER_MODE=host の PyPI の道具は、この uv が lockfile から
## mise.toml の Python の venv へ入れる（同 PY_TOOL）。検査ツールは同表の第2行（既定の経路はコンテナ）なので含めない。

.PHONY: setup-host-tools-install ## ホストで実行する道具を mise.toml の版で導入

setup-host-tools-install:
	@command -v mise >/dev/null 2>&1 \
		|| { echo "❌ mise が PATH にありません。README「使い方」を見てください。"; exit 1; }
	@MISE_LOCKED=1 mise install "aqua:hashicorp/terraform@1.17.3"
	@MISE_LOCKED=1 mise install "aqua:aws/aws-cli@2.36.40"
	@MISE_LOCKED=1 mise install "aqua:pnpm/pnpm@12.30.1"
	@MISE_LOCKED=1 mise install "python@3.14.10"
	@MISE_LOCKED=1 mise install "aqua:astral-sh/uv@0.14.0"
	@mise reshim
	@echo "✅ ホストで実行する道具を導入しました。"
