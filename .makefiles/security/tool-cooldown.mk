## ツールの更新猶予（cooldown）の検査
##
## **このターゲット群だけはホストで実行する。** 検査の入力が version manager 自身だからである
## —— mise.toml の短縮名がどの backend へ解決されるかは、mise に聞くほかない。ツールランナーの
## 提供段には version manager を残していないため（ADR-0503 決定11）、コンテナ経由では成立しない。
##
## CI でも ADR-0503 決定7 のとおり実行環境へ直接用意するので、同じ経路で動く。
##
## GitHub API は未認証だと 60 req/hour（IP 単位）で1回の実行を賄えないため GITHUB_TOKEN を渡す。
## CI は workflow が渡し、手元では gh から借りる。

.PHONY: tool-cooldown-gate ## 宣言の差分で追加/更新したツールと provider が cooldown を満たすか検査（違反で fail。バイパスの違反は、この差分が足したか変えたものだけ）
# host(toolchain/tool-cooldown): github — GitHub の API で版の齢を引く
tool-cooldown-gate:
	@test -n "$(BASE)" || { echo "❌ BASE が要ります: make tool-cooldown-gate BASE=origin/<make -s base-branch の出力>"; exit 1; }
	@$(call RUN_SCRIPT_HOST_GITHUB,toolchain/tool-cooldown,gate --base=$(BASE) $(COOLDOWN_REPORT))

.PHONY: tool-cooldown-candidate ## 宣言を書き換える前に、TOOL（mise.toml の鍵）の候補の版 VERSION が cooldown を満たすか検査（違反で fail）
## mise.toml の版を上げてから照らすと、mise の shim が新しい版を入れて走らせうる。上げる前の手元から照らす。
## make がコマンドラインの値を recipe の環境へ渡すときに展開しないよう、TOOL と VERSION を unexport する。
## make 3.81 は target ごとの unexport を持たない。
unexport TOOL VERSION
tool-cooldown-candidate: export COOLDOWN_TOOL = $(call literal_value,TOOL)
tool-cooldown-candidate: export COOLDOWN_VERSION = $(call literal_value,VERSION)
# host(toolchain/tool-cooldown): github — GitHub の API で版の齢を引く
tool-cooldown-candidate:
	@test -n "$$COOLDOWN_TOOL" && test -n "$$COOLDOWN_VERSION" || { echo "❌ TOOL と VERSION が要ります: make tool-cooldown-candidate TOOL=go VERSION=<候補の版>"; exit 1; }
	@$(call RUN_SCRIPT_HOST_GITHUB_ARGS,toolchain/tool-cooldown) candidate --tool="$$COOLDOWN_TOOL" --version="$$COOLDOWN_VERSION"

.PHONY: tool-cooldown-audit ## 宣言全件の cooldown 状況を棚卸し（警告のみ・ゲートしない）
## バイパスの期限切れだけは失敗させる。**期限は宣言が変わらなくても訪れる**ため、
## このターゲットは定期実行にも載せる（ADR-0702 決定18）。
# host(toolchain/tool-cooldown): github — GitHub の API で版の齢を引く
tool-cooldown-audit:
	@$(call RUN_SCRIPT_HOST_GITHUB,toolchain/tool-cooldown,audit $(COOLDOWN_REPORT))

.PHONY: tool-cooldown-outdated ## 上流の新版を調べ、窓を満たす更新先を報告（窓ではゲートしない。上流を確認できなければ失敗）
## gate も audit も宣言済みの版の齢しか測らないため、上流に新版が出たことはどちらも見ない。
# host(toolchain/tool-cooldown): github — GitHub の API で上流の版を引く
tool-cooldown-outdated:
	@$(call RUN_SCRIPT_HOST_GITHUB,toolchain/tool-cooldown,outdated $(if $(OUT),--summary-out=$(OUT),))

.PHONY: tool-cooldown-check ## 宣言を読めるかだけを検査（上流に問い合わせない）
## tf-lint が TFLint を起動する前に呼ぶ。読めない記述と許さない取得元は、そこで止まる。
tool-cooldown-check:
	@$(call RUN_SCRIPT,toolchain/tool-cooldown,check)

override AI_QUIET_EXCLUDE += tool-cooldown-audit tool-cooldown-outdated
