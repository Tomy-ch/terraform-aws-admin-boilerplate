## PyPI 側の道具と、その lockfile（ADR-0503 決定14-17）
##
## lockfile の生成は**ホストの uv で実行する**（理由は同 決定4）。uv と Python は make host-tools-install が
## mise.toml の版で入れる。照合は PyPI を引かずに lockfile だけを読む。

.PHONY: py-lock ## python/ の宣言から lockfile を作り直す（PyPI を引くので手元で走らせる）
.PHONY: py-lock-check ## python/ の lockfile が wheel だけ・ハッシュつき・宣言どおり・供給網の窓の外か検証（書き換えなし・CI/hook用）
.PHONY: python-tools-image-check ## python_tools のイメージを組み、lockfile のハッシュ照合つきの同期を実際に通す
.PHONY: graphify ## Terraform の構成の知識グラフを tmp/graphify/ へ作る（LLM を呼ばない。必須の検査ではない）
.PHONY: graphify-query ## make graphify が作った知識グラフへ問う（Q='問い'。LLM を呼ばない）

py-lock:
	@$(call RUN_SCRIPT_HOST,python-tools,lock -in python/graphify.in -out python/pylock.graphify.toml)

## 照合の前に、壊した写しが照合で落ちることを同じ起動の中で確かめる（scripts/python-tools）。
py-lock-check:
	@$(call RUN_SCRIPT_HOST,python-tools,lock-check -in python/graphify.in -lockfile python/pylock.graphify.toml)

## 出力とキャッシュは tmp/graphify/graphify-out/ の下に置く。--code-only は AST だけで抽出し、LLM を呼ばない。
graphify:
	@$(PY_TOOL) graphify extract . --code-only --out tmp/graphify

## py-lock-check は lockfile の形と窓までしか見ない。配布物のハッシュの照合は、同期したときにだけ走る。
## キャッシュした層では同期が走らないので --no-cache で組む。
## build の名前解決はホストの resolver を使う（--network=host）。CI の runner では build のコンテナの既定の resolver が
## 名前を引けず、glibc の段の uv が wheel を取れずに落ちる。
python-tools-image-check:
	@docker build --no-cache --network=host --target python_tools -f docker/tools/Dockerfile -t python-tools-image-check .

## Q は空白や $ を含みうるので、make にも sh -c の本文にも展開させず、環境から引数として渡す（versions.mk の BASE と同じ）。
unexport Q
graphify-query: export GRAPHIFY_QUERY = $(call literal_value,Q)
graphify-query:
	@test -n "$$GRAPHIFY_QUERY" || { echo "❌ graphify-query: Q='問い' を渡してください" >&2; exit 2; }
	@test -f tmp/graphify/graphify-out/graph.json || { echo "❌ graphify-query: 知識グラフがありません。先に make graphify を走らせてください" >&2; exit 2; }
	@$(PY_TOOL) graphify query "$$GRAPHIFY_QUERY" --graph tmp/graphify/graphify-out/graph.json
