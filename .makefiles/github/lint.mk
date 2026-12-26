## GitHub Actions の定義に対する検査
##
## 道具ごとに別々の問いに答える。束ねると、片方が消えたときに気付けない。
##
##   actionlint          走査は .github/workflows だけ
##   actions-shellcheck  composite action の run:。actionlint は action 定義を渡すと
##                       workflow として解釈して構文エラーで落ちるため、ここが埋める
##   zizmor              zizmor.mk が持つ（lint に束ねない理由もそこにある）

.PHONY: actions-lint ## GitHub Actions の定義を検査（actionlint + composite + シェル）
actions-lint: actionlint actions-shellcheck shell-lint shell-brace-lint required-check-lint pr-comment-secret-lint actions-cutoff-lint pr-comment-fence-lint actions-mise-pin-lint go-modules-lint tf-job-lint policy-rego-check oidc-job-lint contents-write-lint notify-channel-lint job-tools-lint release-checks-lint runner-token-lint check-paths-lint push-hook-lint

.PHONY: actionlint ## workflow の構文と run: のシェルを検査
actionlint:
	@$(GO_TOOL) actionlint

.PHONY: actions-shellcheck ## composite action の run: を検査
actions-shellcheck:
	@$(call RUN_SCRIPT,workflow/actions-shellcheck,)

.PHONY: shell-lint ## ファイルとして置かれたシェルスクリプトを検査
shell-lint:
	@$(call RUN_SCRIPT,workflow/shell-lint,)

.PHONY: shell-brace-lint ## make のレシピ・*.sh・workflow の run で、波括弧の無い変数の直後に全角の文字が来る形を検査
shell-brace-lint:
	@$(call RUN_SCRIPT,workflow/shell-brace-lint,)

.PHONY: required-check-lint ## 保護設定が required とした context の報告 job と起動条件を検査
required-check-lint:
	@$(call RUN_SCRIPT,workflow/required-check-lint,)

.PHONY: check-callers-apply ## 検査の宣言（checks.json）から、検査を呼ぶ workflow（手動の検証ほか）の呼び出しの job を印の間へ書く
check-callers-apply:
	@$(call RUN_SCRIPT,repo/check-callers,apply)

.PHONY: check-triggers-apply ## 検査の宣言（checks.json）と分岐の宣言（branches.json）から、各検査の workflow の起動条件・題・concurrency を印の間へ書く
check-triggers-apply:
	@$(call RUN_SCRIPT,repo/check-triggers,apply)

.PHONY: check-triggers-check ## 各検査の workflow の起動条件・題・concurrency が、宣言から生成したものと一致することを検査
check-triggers-check:
	@$(call RUN_SCRIPT,repo/check-triggers,check)

.PHONY: release-checks-lint ## usecase ごとの必須の検査の宣言（release-checks.json）を、usecase・検査・Policy の package・env の呼び出しと突き合わせる
release-checks-lint:
	@$(call RUN_SCRIPT,workflow/release-checks-lint,)

.PHONY: policy-rego-check ## CI の Rego のテストの job が terraform を走らせない形か（届くコードと workflow）を検査
policy-rego-check:
	@$(call RUN_SCRIPT,terraform/policy-rego-check,)

.PHONY: tf-job-lint ## credentials を持たずに terraform を走らせる job の権限・checkout・uses: を検査
tf-job-lint:
	@$(call RUN_SCRIPT,workflow/tf-job-lint,)

.PHONY: job-tools-lint ## job の make の入口が起動する道具を、その job の前の step が供給しているかを検査（.github/job-tools.json）
job-tools-lint:
	@$(call RUN_SCRIPT,workflow/job-tools-lint,)

.PHONY: oidc-job-lint ## OIDC で role を assume する job の environment・役割・起動条件を検査
oidc-job-lint:
	@$(call RUN_SCRIPT,workflow/oidc-job-lint,)

.PHONY: contents-write-lint ## リポジトリへ書き込める token（contents: write）を持つ job の形を検査
contents-write-lint:
	@$(call RUN_SCRIPT,workflow/contents-write-lint,)

.PHONY: notify-channel-lint ## notify.yaml を呼ぶ job が、宣言した系統の secret を渡しているか検査
notify-channel-lint:
	@$(call RUN_SCRIPT,workflow/notify-channel-lint,)

.PHONY: pr-comment-secret-lint ## PR へコメントする job に GITHUB_TOKEN 以外の secret を渡していないか検査
pr-comment-secret-lint:
	@$(call RUN_SCRIPT,workflow/pr-comment-secret-lint,)

.PHONY: actions-cutoff-lint ## 打ち切られた job でも PR に結果が残ることを検査
actions-cutoff-lint:
	@$(call RUN_SCRIPT,workflow/actions-cutoff-lint,)

.PHONY: pr-comment-fence-lint ## PR コメント本文が Markdown を壊さないことを検査
pr-comment-fence-lint:
	@$(call RUN_SCRIPT,workflow/pr-comment-fence-lint,)

.PHONY: actions-mise-pin-lint ## mise 導入 action の版・digest・キャッシュキーの三点一致を検査
actions-mise-pin-lint:
	@$(call RUN_SCRIPT,workflow/actions-mise-pin-lint,)

.PHONY: runner-token-lint ## GitHub の token が運用機構のビルドとコンテナの環境に渡らず、起動した道具と build の secret にだけ渡ることを検査（ADR-0503 決定4・12）
runner-token-lint:
	@$(call RUN_SCRIPT,workflow/runner-token-lint,)

.PHONY: push-hook-lint ## 手元の pre-push が、push の後では遅い検査を push の差分によらず毎回起動する形であることを検査（ADR-0501 決定26）
push-hook-lint:
	@$(call RUN_SCRIPT,workflow/push-hook-lint,)

.PHONY: check-paths-lint ## 検査の宣言の paths が、道具の外の走査器が読む入力を覆い、空の paths が常に走らせる理由を持ち、導く検査の paths が導いたものと一致することを検査（ADR-0603 決定17）
check-paths-lint:
	@$(call RUN_SCRIPT,workflow/check-paths-lint,)

.PHONY: check-paths-apply ## 検査の宣言のうち paths を導く検査（terraform-gates）の scripts/lib の部分を、道具の import の閉包から導いて書く
check-paths-apply:
	@$(call RUN_SCRIPT,workflow/check-paths-lint,-apply)

.PHONY: go-modules-lint ## Go のモジュールの取得が go-modules の action を通り、復元した cache を go.sum と突き合わせることを検査
go-modules-lint:
	@$(call RUN_SCRIPT,workflow/go-modules-lint,)
