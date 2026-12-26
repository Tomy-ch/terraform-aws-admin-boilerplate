## commit message の検査
##
## 規約の正本は commitlint.config.js。ここが持つのは起動だけである。
## 機械が課すのは type の enum と type / subject の空チェックだけで、文体と長さはレビューで見る。

.PHONY: commitlint ## 直近の commit message を検査
commitlint:
	@git log -1 --format=%B | $(NODE_TOOL) commitlint

.PHONY: commitlint-msg ## 標準入力の commit message を検査（lefthook の commit-msg が呼ぶ）
commitlint-msg:
	@$(NODE_TOOL) commitlint

.PHONY: commitlint-range ## Pull Request がベースの上へ積んだ範囲を検査
## 範囲の起点は origin/<base> の**現在の先端**とする。Pull Request のイベントが示すベースの断面を
## 使うと、ベースがその後動いた場合に**自分が作成していない古い commit**が範囲へ残り、持っていない
## 履歴で落ちる。
##
## 完全な履歴の取得が要る。浅い取得では範囲の両端が解決できない。
##
## 起点は CI が渡す。渡されない手元では空にし、recipe が RANGE_FROM_RESOLVE で最新のリリースラインを入れる。
## **既定値を固定のブランチ名にしない** —— 存在しない ref を既定にすると、範囲が 0 件になった
## 理由が「積んだ commit が無い」なのか「ref が解決できない」なのか区別できなくなる。
COMMITLINT_FROM ?= $(if $(GITHUB_BASE_REF),origin/$(call literal_value,GITHUB_BASE_REF),)
COMMITLINT_TO ?= HEAD

## RANGE_FROM が空のとき、make base-branch と同じ解決（scripts/release/base-branch）をホストで走らせ、origin/<線> を入れる。
## ローカルの refs/remotes/origin/HEAD は clone の時点の線を指したまま更新されないので読まない。線の名前は origin から
## 引くが、その先端は手元の追跡 ref から解決するので、git fetch origin が前提になる。解決が落ちれば recipe ごと落ちる。
## 最新の線へ出す変更を前提にした既定で、古い線への hotfix では COMMITLINT_FROM を渡す。
## 変数の値に入れて $(shell) で解かないのは、job-tools-lint が make -n の展開の前に、変数の値の $(MAKE) を落とすため。
# host(release/base-branch): git — COMMITLINT_FROM が空の手元で、ホストの認証で origin の線を git で引く
RANGE_FROM_RESOLVE = { [ -n "$$RANGE_FROM" ] || RANGE_FROM="origin/$$($(call RUN_SCRIPT_HOST,release/base-branch,))"; }

## 範囲の件数の判定は scripts/release/commit-range が持つ。
## 引数は sh -c の位置引数で渡す（RUN_SCRIPT の $(2) は単一引用符の内側に入る）。範囲の両端は make の展開で
## レシピのシェルの文字列へ埋めず、env（RANGE_FROM・RANGE_TO）から読む。ref の名前は $ や " を含みうる。
commitlint-range commitlint-push: export RANGE_FROM = $(call literal_value,COMMITLINT_FROM)
commitlint-range commitlint-push: export RANGE_TO = $(call literal_value,COMMITLINT_TO)
commitlint-range:
	@$(RANGE_FROM_RESOLVE) && \
	$(call RUN_SCRIPT,release/commit-range,"$$@") commit-range check -from "$$RANGE_FROM" -to "$$RANGE_TO" && \
	$(NODE_TOOL) commitlint --from "$$RANGE_FROM" --to "$$RANGE_TO"

## tag や ref の削除だけの push では範囲が0件のことがあるので、commit-range がそう判定した終了コード（3）のときだけ、commitlint を起動せずに通す。
.PHONY: commitlint-push ## push する範囲の commit message を検査（lefthook の pre-push が呼ぶ。commit が0件の範囲は通す）
commitlint-push:
	@$(RANGE_FROM_RESOLVE) || exit; rc=0; \
	$(call RUN_SCRIPT,release/commit-range,"$$@") commit-range check -allow-empty -from "$$RANGE_FROM" -to "$$RANGE_TO" || rc=$$?; \
	if [ "$$rc" -eq 3 ]; then exit 0; fi; \
	if [ "$$rc" -ne 0 ]; then exit "$$rc"; fi; \
	$(NODE_TOOL) commitlint --from "$$RANGE_FROM" --to "$$RANGE_TO"
