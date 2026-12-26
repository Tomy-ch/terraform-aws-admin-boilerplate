## PyPI 側の道具と、その lockfile（ADR-0503 決定14-17）
##
## lockfile の生成は**ホストの uv で実行する**（理由は同 決定4）。uv と Python は make setup-host-tools-install が
## mise.toml の版で入れる。照合は PyPI を引かずに lockfile だけを読む。

.PHONY: py-lock ## python/ の宣言から lockfile を作り直す（PyPI を引くので手元で走らせる）
.PHONY: py-lock-check ## python/ の lockfile が wheel だけ・ハッシュつき・宣言どおり・供給網の窓の外か検証（書き換えなし・CI用）
.PHONY: python-tools-image-check ## python_tools のイメージを組み、lockfile のハッシュ照合つきの同期を実際に通す
.PHONY: graphify-update ## 手元の木から Terraform の構成の知識グラフを tmp/graphify/ へ作る（LLM を呼ばない。必須の検査ではない）
.PHONY: graphify-query ## 知識グラフへ問う（Q='問い'。既定は make graphify-update の出力、GRAPH=<graph.json> で make graphify-fetch の取得分。LLM を呼ばない）
.PHONY: graphify-fetch ## 作業のベースの公開ブランチの共有グラフを取得し、取得元のブランチ・生成元の commit・手元の HEAD との関係（一致・古い・先行・分岐・不明）を出す（GRAPHIFY_BRANCH で明示。照合の手順は /graphify）
.PHONY: graphify-source-branch ## make graphify-fetch が取得元にする公開ブランチの名前だけを出す（GRAPHIFY_BRANCH で明示）
.PHONY: graphify-publish ## 知識グラフと生成元の情報（provenance.json）を tmp/graphify/publish/ へ書く（公開の workflow 用。公開ブランチの ref 以外では落とす）

# host(toolchain/python-tools): lockfile — uv で lockfile を生成する。イメージはこの lockfile から組むので、イメージに頼らない
py-lock:
	@$(call RUN_SCRIPT_HOST,toolchain/python-tools,lock -in python/graphify.in -out python/pylock.graphify.toml)

## 照合の前に、壊した写しが照合で落ちることを同じ起動の中で確かめる（scripts/toolchain/python-tools）。
# host(toolchain/python-tools): lockfile — uv で lockfile を照合する。イメージはこの lockfile から組むので、イメージに頼らない
py-lock-check:
	@$(call RUN_SCRIPT_HOST,toolchain/python-tools,lock-check -in python/graphify.in -lockfile python/pylock.graphify.toml)

## 出力とキャッシュは tmp/graphify/graphify-out/ の下に置く。--code-only は AST だけで抽出し、LLM を呼ばない。
graphify-update:
	@$(PY_TOOL) graphify extract . --code-only --out tmp/graphify

## py-lock-check は lockfile の形と窓までしか見ない。配布物のハッシュの照合は、同期したときにだけ走る。
## キャッシュした層では同期が走らないので、層の cache を使わずに組む。渡す文脈は、ツールランナーの起動と同じ読み取りが
## 選んだファイルだけである。
## 組んだイメージで git を起動する。graphify は git が無いと黙って別の選び方へ退くので、ここで落とす。起動するのは
## タグではなく、この build が書いたイメージの ID である（別の作業ツリーの build がタグを付け替えても、別のイメージを見ない）。
# host(toolchain/compose-run): docker — ツールランナーの起動と同じ文脈で、イメージを組む
python-tools-image-check:
	@mkdir -p tmp
	@$(call RUN_SCRIPT_HOST,toolchain/compose-run,check-build -target python_tools -tag python-tools-image-check -iidfile tmp/python-tools-image-check.iid python_tool_runner)
	@docker run --rm "$$(sed -n 1p tmp/python-tools-image-check.iid)" git --version

## Q と GRAPH は空白や $ を含みうるので、make にも sh -c の本文にも展開させず、環境から引数として渡す（versions.mk の BASE と同じ）。
unexport Q GRAPH
graphify-query: export GRAPHIFY_QUERY = $(call literal_value,Q)
graphify-query: export GRAPHIFY_GRAPH = $(or $(call literal_value,GRAPH),tmp/graphify/graphify-out/graph.json)
graphify-query:
	@test -n "$$GRAPHIFY_QUERY" || { echo "❌ graphify-query: Q='問い' を渡してください" >&2; exit 2; }
	@test -f "$$GRAPHIFY_GRAPH" || { echo "❌ graphify-query: 知識グラフ $$GRAPHIFY_GRAPH がありません。make graphify-update か make graphify-fetch を先に走らせてください" >&2; exit 2; }
	@$(PY_TOOL) graphify query "$$GRAPHIFY_QUERY" --graph "$$GRAPHIFY_GRAPH"

override AI_QUIET_EXCLUDE += graphify-query

## GRAPHIFY_BRANCH は make にも sh -c の本文にも展開させず、別の名前の環境から引数として渡す（Q と同じ）。
unexport GRAPHIFY_BRANCH
graphify-fetch graphify-source-branch: export GRAPHIFY_SHARE_BRANCH = $(call literal_value,GRAPHIFY_BRANCH)
# host(toolchain/graphify-share): git,github — 利用者の認証のまま git と gh を使う
graphify-fetch:
	@$(call RUN_SCRIPT_HOST_ARGS,toolchain/graphify-share) fetch -branch "$$GRAPHIFY_SHARE_BRANCH"

# host(toolchain/graphify-share): git,github — 利用者の認証のまま git と gh を使う
graphify-source-branch:
	@$(call RUN_SCRIPT_HOST_ARGS,toolchain/graphify-share) source-branch -branch "$$GRAPHIFY_SHARE_BRANCH"

override AI_QUIET_EXCLUDE += graphify-fetch graphify-source-branch

graphify-publish: graphify-update
	@$(call RUN_SCRIPT,toolchain/graphify-share,publish -graph tmp/graphify/graphify-out/graph.json -out tmp/graphify/publish -in $(PYTHON_TOOLS_IN))
