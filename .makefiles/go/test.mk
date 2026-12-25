## 運用機構（scripts/）の Go に対する検査

# カバレッジの下限。運用機構はそれ自体がゲートであり、**テストが薄いことは「検査が働いていない」
# ことと見分けがつかない**（ADR-0702 決定16）。したがって下限割れは警告ではなく失敗にする。
COVERAGE_THRESHOLD ?= 95

# テストは、git の位置の変数が壊れた外側を指す環境で走らせる。TestMain で RunGitIsolated を呼ばずに git を
# 起動するパッケージは、そこで落ちる（scripts/README.md の Test Strategy）。
GO_TEST_GIT_POISON := env GIT_DIR=/dev/null/git-isolation-required GIT_INDEX_FILE=/dev/null/git-isolation-required

.PHONY: go-test ## 運用機構のテストを実行
go-test:
	@$(GO_TOOL) $(GO_TEST_GIT_POISON) GOWORK=off go -C scripts test ./...

# fuzz の対象1つあたりの時間（Go の時間の形）と、対象の数との積の上限（週次の job の上限 30 分から、失敗の入力を上げる
# 時間を残す）。
GO_FUZZ_TIME ?= 60s
GO_FUZZ_MAX_TOTAL ?= 25m

.PHONY: go-fuzz ## 運用機構の読み手の fuzz の対象を、それぞれ GO_FUZZ_TIME（既定 60s）ずつ走らせる（週次の go-fuzz-schedule.yaml）
##
## 対象の列挙と起動は scripts/lint/go-fuzz が持つ。対象が0件なら失敗で終える。
go-fuzz:
	@$(call RUN_SCRIPT,lint/go-fuzz,run -fuzztime $(GO_FUZZ_TIME) -max-total $(GO_FUZZ_MAX_TOTAL))

.PHONY: go-test-cover ## カバレッジ付きでテストを実行
go-test-cover:
	@$(GO_TOOL) $(GO_TEST_GIT_POISON) GOWORK=off go -C scripts test -race -coverprofile=../coverage.out -covermode=atomic -count=1 ./...

.PHONY: cover-gate ## 総カバレッジが下限以上かを検査
##
## 判定は scripts/lint/cover-gate（テストの当たる Go 側）が持つ。ここが渡すのは下限値だけである。
## awk のパイプラインで書くと、数値でないパーセンテージが 0 へ強制され、壊れたプロファイルが
## 「カバレッジ不足」として報告される —— 道具の失敗が、検査対象の失敗に化ける。
cover-gate:
	@$(call RUN_SCRIPT,lint/cover-gate,-profile coverage.out -threshold $(COVERAGE_THRESHOLD))

.PHONY: test-mapping ## 関数・メソッドとテストが 1:1 で対応していることを検査
##
## 規約の正本は .claude/skills/scaffold-test。何を見るかは scripts/README.md の test-mapping 行。
test-mapping:
	@$(call RUN_SCRIPT,lint/test-mapping,-layout)

.PHONY: go-tidy-check ## go.mod / go.sum が整っていることを検査
go-tidy-check:
	@$(GO_TOOL) sh -c 'GOWORK=off go -C scripts mod tidy && git diff --exit-code scripts/go.mod scripts/go.sum'

.PHONY: go-test-fails ## go test のログから失敗だけを抜き出す（LOG= でログ指定、LOG=- で標準入力）
##
## どの行を落とすかは scripts/lint/go-test-fails が持つ。標準入力を読むので、ホストで起動する（今までのレシピと同じ）。
LOG ?= /dev/stdin

# host(lint/go-test-fails): terminal — LOG=- で端末の標準入力を読む
go-test-fails:
	@$(call RUN_SCRIPT_HOST,lint/go-test-fails,-log "$(LOG)" -strip "$(CURDIR)/")

override AI_QUIET_EXCLUDE += go-test-fails
