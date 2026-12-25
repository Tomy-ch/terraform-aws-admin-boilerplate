## リリースタグの設定とリリースノートの設定コマンド
# 手順の実体は scripts/release/release。取り消しの効かない操作を含み、分岐を実地で確かめるには
# 本当にリリースするしかないため、手順と中止条件をシェルに置かない。
# git / gh はホストの認証情報を使うのでツールランナーは経由しない。
# タグの前に、基点の先頭の commit を固定し、scheduled-verify を基点で、drift を既定のブランチで起動して待ち（約20〜30分）、
# 管理側の usecase ごとの必須の検査の記録が達成でなければタグを打たない（ADR-0601 決定25。手順は docs/setup/release.md）。
# タグと Release の後に、同じ commit から NEXT の種別で上げた次の release の線を切り、既定のブランチにする（NEXT=none は切らない）。
# 線は GitHub の refs API で新しく作る（既に在る ref は更新しない）。

.PHONY: tag-patch ## 必須の検査の記録が達成ならリリースタグ(vX.Y.Z+1)を作成し、次の線を切る (NEXT=patch|minor|major|none)
.PHONY: tag-minor ## 必須の検査の記録が達成ならリリースタグ(vX.Y+1.0)を作成し、次の線を切る (NEXT=patch|minor|major|none)
.PHONY: tag-major ## 必須の検査の記録が達成ならリリースタグ(vX+1.0.0)を作成し、次の線を切る (NEXT=patch|minor|major|none)
.PHONY: tag-version ## 必須の検査の記録が達成なら指定の版でリリースタグを作成し、次の線を切る (VERSION=vX.Y.Z NEXT=patch|minor|major|none。タグが無い初回はこちら)
.PHONY: tag-resume ## 打ったタグの Release と記録の asset の欠けを足す (VERSION=vX.Y.Z。タグは打ち直さない)
.PHONY: tag-line-resume ## 公開したタグの次の線の欠けた段を足す (VERSION=vX.Y.Z NEXT=patch|minor|major。タグは打ち直さない)

# host(release/release): git,github — ホストの認証で tag を push し、gh で release を作る
RELEASE_TOOL = $(call RUN_SCRIPT_HOST,release/release,$(1))

# 環境に残った VERSION・NEXT で取り消しの効かないタグを打ったり線を切ったりしないため、コマンドラインの値だけを、make で
# 展開せずにそのまま渡す。RELEASE_NEXT・RELEASE_TAG_VERSION をコマンドラインで与えても、override がそれを退ける。
# コマンドラインの NEXT・VERSION そのものは、make が展開した値になるので recipe の環境へ渡さない。GNU Make 3.81 は
# 対象ごとの `override export`・`unexport` を読めないので、export と unexport は全体に置く。
export RELEASE_NEXT RELEASE_TAG_VERSION
unexport NEXT VERSION
tag-patch tag-minor tag-major tag-version tag-line-resume: override RELEASE_NEXT = $(if $(filter command line,$(origin NEXT)),$(value NEXT))
tag-version tag-resume tag-line-resume: override RELEASE_TAG_VERSION = $(if $(filter command line,$(origin VERSION)),$(value VERSION))

tag-patch:
	@$(call RELEASE_TOOL,tag -bump patch -next "$$RELEASE_NEXT")

tag-minor:
	@$(call RELEASE_TOOL,tag -bump minor -next "$$RELEASE_NEXT")

tag-major:
	@$(call RELEASE_TOOL,tag -bump major -next "$$RELEASE_NEXT")

tag-version:
	@$(call RELEASE_TOOL,tag -version "$$RELEASE_TAG_VERSION" -next "$$RELEASE_NEXT")

tag-resume:
	@$(call RELEASE_TOOL,tag -resume "$$RELEASE_TAG_VERSION")

tag-line-resume:
	@$(call RELEASE_TOOL,tag -resume-line "$$RELEASE_TAG_VERSION" -next "$$RELEASE_NEXT")
