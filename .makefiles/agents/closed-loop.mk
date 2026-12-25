# エージェントの作業の観測の循環（ADR-0703）の入口。送出の本体は scripts/agent/closed-loop が持つ。closed-loop-send は、
# SessionStart の hook（agent-hook closed-loop）も、待たずに切り離して起動する。
#
# どれもホストで走らせる。読む transcript はホストのエージェントの置き場に在り、送出は利用者の gh の認証を使う。
# send は token を渡さず、gh が自分で持つ github.com の認証を使う（closed-loop が gh の宛先を github.com に固定する）。
# ビルドには GITHUB_TOKEN・GH_TOKEN・MAKEFLAGS・MFLAGS を渡さない（RUN_SCRIPT_HOST_ARGS）。
# weekly は workflow が渡す GH_TOKEN を、起動する道具にだけ渡し、ビルドには渡さない（RUN_SCRIPT_HOST_GITHUB）。

.PHONY: closed-loop-report ## この clone の窓の、送出の状態と、段の間の秒数と、所見（閉じていない、打刻が前後しているなど）を出す（何も書かない）
# host(agent/closed-loop): host-state — git の共通ディレクトリの下の、ホストのエージェントの作業の打刻を読む
closed-loop-report:
	@$(call RUN_SCRIPT_HOST,agent/closed-loop,report)

.PHONY: closed-loop-send-dry ## closed-loop-send が送る予定の宛先と label の候補と題と本文を出す（gh を起動せず、何も書かない）
# host(agent/closed-loop): host-state — ホストのエージェントの作業記録（transcript）を読む
closed-loop-send-dry:
	@$(call RUN_SCRIPT_HOST,agent/closed-loop,send-dry)

.PHONY: closed-loop-send ## 閉じて未送出の窓を、origin の issue tracker へ Feedback Issue として送る（結果は git の共通ディレクトリの下の closed-loop/send.log）
# host(agent/closed-loop): github — 利用者の gh の github.com の認証で Issue を作る
closed-loop-send:
	@$(call RUN_SCRIPT_HOST_ARGS,agent/closed-loop) send

# 名前は shell の本文に埋めず、環境変数で渡す。closed-loop が閉じた一覧と照らす。
# エージェントの sandbox の中では OS の一時ディレクトリと Go のビルドキャッシュに書けず、ビルドが落ちるので、作業場所は常に、
# キャッシュは書けないときだけ、リポジトリの中に置く。
.PHONY: closed-loop-mark ## 動かしている session の開いた窓に段の時刻を打刻する（NAME=<.agents/closed-loop/config.json の段の名前>。開いた窓が無ければ何もしない）
closed-loop-mark: export CLOSED_LOOP_MARK = $(call literal_value,NAME)
closed-loop-mark: export GOTMPDIR = $(CURDIR)/$(SCRIPT_BIN)
# host(agent/closed-loop): agent-hook — git の post-commit の hook から commit のたびに起動する
closed-loop-mark:
	@test -w "$$(go env GOCACHE)" || export GOCACHE="$(CURDIR)/tmp/go-build"; $(call RUN_SCRIPT_HOST,agent/closed-loop,mark)

.PHONY: closed-loop-weekly ## origin の feedback の Issue を分類ごとに集計して Markdown の表を出す（Issue を読むだけ。週次の workflow が Job Summary へ写す）。期間は FROM=・TO=（YYYY-MM-DD。JST の完了した日で両端を含む。既定は直近に完了した月曜から日曜）
# make がコマンドラインの値を recipe の環境へ渡すときに展開しないよう、FROM と TO を unexport する。
unexport FROM TO
closed-loop-weekly: export CLOSED_LOOP_FROM = $(call literal_value,FROM)
closed-loop-weekly: export CLOSED_LOOP_TO = $(call literal_value,TO)
# host(agent/closed-loop): github — workflow が渡す token で gh を起動し、Issue を読む
closed-loop-weekly:
	@$(call RUN_SCRIPT_HOST_GITHUB,agent/closed-loop,weekly,GH_TOKEN)

override AI_QUIET_EXCLUDE += closed-loop-report closed-loop-send-dry closed-loop-weekly
