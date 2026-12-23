# エージェントの作業の観測の循環（ADR-0703）の手での入口。送出の本体は scripts/closed-loop が持つ。
#
# どれもホストで走らせる。読む transcript はホストのエージェントの置き場に在り、送出は利用者の gh の認証を使う。
# send は token を渡さず、gh が自分で持つ github.com の認証を使う（closed-loop が gh の宛先を github.com に固定する）。
# ビルドの前に GITHUB_TOKEN・GH_TOKEN・MAKEFLAGS・MFLAGS を外す（RUN_SCRIPT_HOST_GITHUB のビルドと同じ外し方）。
# weekly は workflow が渡す GH_TOKEN を、起動する道具にだけ渡し、ビルドには渡さない（RUN_SCRIPT_HOST_GITHUB）。

.PHONY: closed-loop-report ## 閉じて未送出の窓について、送る予定の Feedback Issue の題と本文を出す（gh を起動せず、何も書かない）
closed-loop-report:
	@$(call RUN_SCRIPT_HOST,closed-loop,report)

.PHONY: closed-loop-send ## 閉じて未送出の窓を、origin の issue tracker へ Feedback Issue として送る（結果は tmp/closed-loop/send.log）
closed-loop-send:
	@sh -c 'set -eu; export GOWORK=off; mkdir -p $(SCRIPT_BIN); \
		d=$$(mktemp -d "$$PWD/$(SCRIPT_BIN)/.run.closed-loop.tmp.XXXXXX"); \
		(unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go -C scripts build -o "$$d/closed-loop" ./closed-loop) || { rc=$$?; rmdir "$$d" || true; exit $$rc; }; \
		if id=$$( (unset GITHUB_TOKEN GH_TOKEN MAKEFLAGS MFLAGS && go tool buildid "$$d/closed-loop")) && id=$$(printf "%s" "$$id" | sed "s|/|_|g") && [ -n "$$id" ]; then t="$$PWD/$(SCRIPT_BIN)/.run.closed-loop.$$id"; \
		if mkdir "$$t" 2>/dev/null; then if mv -f "$$d/closed-loop" "$$t/closed-loop"; then rmdir "$$d" || true; d="$$t"; fi; \
		elif [ -x "$$t/closed-loop" ]; then rm -rf "$$d" || true; touch "$$t" || true; d="$$t"; fi; fi; \
		find "$$PWD/$(SCRIPT_BIN)" -maxdepth 1 -type d -name ".run.closed-loop.*" ! -path "$$d" -mmin +60 -exec rm -rf {} + 2>/dev/null || true; \
		exec "$$d/closed-loop" send'

# 名前は shell の本文に埋めず、環境変数で渡す。closed-loop が閉じた一覧と照らす。
.PHONY: closed-loop-mark ## いまの窓に段の時刻を打刻する（NAME=<.agents/closed-loop/config.json の段の名前>。開いた窓が無ければ何もしない）
closed-loop-mark: export CLOSED_LOOP_MARK = $(NAME)
closed-loop-mark:
	@$(call RUN_SCRIPT_HOST,closed-loop,mark)

.PHONY: closed-loop-weekly ## origin の feedback の Issue を分類ごとに集計して Markdown の表を出す（Issue を読むだけ。週次の workflow が Job Summary へ写す）
closed-loop-weekly:
	@$(call RUN_SCRIPT_HOST_GITHUB,closed-loop,weekly,GH_TOKEN)

override AI_QUIET_EXCLUDE += closed-loop-report closed-loop-weekly
