package main

import (
	"context"
	"io"
	"os/exec"

	"scripts/lib/gitrev"
)

// toolFunc は、ディレクトリ dir で段 step の道具を起動するコマンドを作ります。rev は範囲の段だけが使う、
// resolveFrom が解決した完全な sha です。テストは差し替えます。
type toolFunc func(dir string, env []string, step, rev string) *exec.Cmd

// runner は、走査器と git の起動、子プロセスへ渡す env の元、リポジトリ直下、標準入力（push-refs だけが読む。nil は入力なし）です。
type runner struct {
	tool    toolFunc
	git     toolFunc
	environ []string
	root    string
	stdin   io.Reader
}

const (
	stepResolve      = "git-resolve"
	stepNumstatRange = "git-numstat-range"
	stepNumstatHead  = "git-numstat-head"
	stepNumstatLine  = "git-numstat-line"
	stepLsFiles      = "git-ls-files"
	stepUnscanned    = "git-unscanned-count"
	stepInit         = "git-init"
	stepCommitBase   = "git-commit-base"
	stepAddCanary    = "git-add-canary"
	stepCommitCanary = "git-commit-canary"

	stepGitleaksRange   = "gitleaks-range"
	stepGitleaksHistory = "gitleaks-history"
	stepGitleaksLine    = "gitleaks-line"

	stepTrufflehogRange          = "trufflehog-range-text"
	stepTrufflehogRangeJSON      = "trufflehog-range-json"
	stepTrufflehogHistory        = "trufflehog-history-text"
	stepTrufflehogHistoryJSON    = "trufflehog-history-json"
	stepTrufflehogLine           = "trufflehog-line-text"
	stepTrufflehogLineJSON       = "trufflehog-line-json"
	stepTrufflehogFilesystem     = "trufflehog-filesystem-text"
	stepTrufflehogFilesystemJSON = "trufflehog-filesystem-json"

	stepTrivyCanary = "trivy-canary"
	stepTrivyTable  = "trivy-table"
	stepTrivyJSON   = "trivy-json"
	stepTrivySARIF  = "trivy-sarif"
)

// scanMode は、git の履歴を読む走査の範囲です（ADR-0302 決定6）。
//
//   - modeRange: 範囲の起点 rev から HEAD まで（Pull Request・ローカル）
//   - modeLine: HEAD を解決した commit から届く履歴（線への push）
//   - modeHistory: 取得したすべての ref の履歴（定期実行）
type scanMode int

const (
	modeRange scanMode = iota
	modeLine
	modeHistory
)

// 走査器が作業ディレクトリから読む、固定名のファイルです。canary は同じ名前の写しを canary のディレクトリへ置きます。
const (
	gitleaksConfig = ".gitleaks.toml"
	gitleaksIgnore = ".gitleaksignore"
	trivyIgnore    = ".trivyignore.yaml"

	trufflehogRangeExclude   = "tmp/secret-scan/trufflehog-range/exclude-paths.txt"
	trufflehogHistoryExclude = "tmp/secret-scan/trufflehog-history/exclude-paths.txt"
	trufflehogLineExclude    = "tmp/secret-scan/trufflehog-line/exclude-paths.txt"
)

// git の引数です。gitNoHooks は hook を起動させません。
const (
	gitNoHooks      = "core.hooksPath=/dev/null"
	gitNoMerges     = "--no-merges"
	gitNoDeletes    = "--diff-filter=d"
	gitCommitFormat = "--format=commit %H"
	gitNumstat      = "--numstat"
)

// gitleaks の引数です。
const (
	gitleaksRedact         = "--redact"
	gitleaksNoBanner       = "--no-banner"
	gitleaksIgnoreAllow    = "--ignore-gitleaks-allow"
	gitleaksConfigFlag     = "--config"
	gitleaksIgnorePathFlag = "--gitleaks-ignore-path"
	gitleaksReportFormat   = "--report-format"
	gitleaksReportPath     = "--report-path"
)

// trufflehog の引数です。
const (
	trufflehogRepoURL          = "file://."
	trufflehogBranch           = "--branch"
	trufflehogNoVerification   = "--no-verification"
	trufflehogNoUpdate         = "--no-update"
	trufflehogFail             = "--fail"
	trufflehogFailOnScanErrors = "--fail-on-scan-errors"
	trufflehogNoIgnoreTag      = "--no-ignore-tag"
	trufflehogResults          = "--results=verified,unverified,unknown"
	trufflehogExcludePaths     = "--exclude-paths="
	trufflehogJSON             = "--json"
)

// trivy の引数です。
const (
	trivyScanners         = "--scanners"
	trivyExitCode         = "--exit-code"
	trivySkipVersionCheck = "--skip-version-check"
	trivyFormat           = "--format"
	trivyIgnoreFile       = "--ignorefile"
)

// command は toolFunc の実物です。引数は段ごとに固定で、範囲と線と push の段だけが rev を置きます。rev が完全な sha の形で
// なければ、これらの段は道具を起動せずに落ちます。知らない段も同じです。
//
// gitleaks の設定と抑止は明示で渡します。省くと gitleaks は環境変数 GITLEAKS_CONFIG と走査先の .gitleaks.toml を
// 探し、本走査の設定が環境で黙って差し替わります。`--ignore-gitleaks-allow` と trufflehog の `--no-ignore-tag` は、
// 行に置く無視の印を効かせません（ADR-0302 決定9）。trufflehog は候補を発行元の API へ送って確かめず
// （`--no-verification`。同 決定2）、`--fail-on-scan-errors` を外しません —— 外すと、範囲の起点が解決できないときも
// 0件の走査として 0 で終わります。
func command(dir string, env []string, step, rev string) *exec.Cmd {
	ctx := context.Background()
	var cmd *exec.Cmd
	ranged := step == stepNumstatRange || step == stepGitleaksRange || step == stepTrufflehogRange || step == stepTrufflehogRangeJSON ||
		step == stepNumstatLine || step == stepGitleaksLine || step == stepTrufflehogLine || step == stepTrufflehogLineJSON ||
		step == stepUnscanned
	if ranged && !gitrev.IsHash(rev) {
		step = ""
	}
	switch step {
	case stepResolve:
		cmd = exec.CommandContext(ctx, "git", "-c", gitNoHooks, "cat-file", "--batch-check=%(objectname) %(objecttype)")
	case stepNumstatRange:
		//nolint:gosec // G204: rev は resolveFrom が git で commit へ解決し、gitrev.IsHash で確かめた完全な sha だけ（上の分岐）
		cmd = exec.CommandContext(ctx, "git", "-c", gitNoHooks, "log", gitNoMerges, "-M", gitNoDeletes, gitCommitFormat, gitNumstat, "-z", rev+"..HEAD")
	case stepNumstatHead:
		cmd = exec.CommandContext(ctx, "git", "-c", gitNoHooks, "log", gitNoMerges, "-M", gitNoDeletes, gitCommitFormat, gitNumstat, "-z", "HEAD")
	case stepNumstatLine:
		//nolint:gosec // G204: rev は resolveFrom が git で commit へ解決し、gitrev.IsHash で確かめた完全な sha だけ（上の分岐）
		cmd = exec.CommandContext(ctx, "git", "-c", gitNoHooks, "log", gitNoMerges, "-M", gitNoDeletes, gitCommitFormat, gitNumstat, "-z", rev)
	case stepLsFiles:
		cmd = exec.CommandContext(ctx, "git", "-c", gitNoHooks, "-c", "core.quotepath=false", "ls-files", "-z", "-co", "--exclude-standard")
	case stepUnscanned:
		//nolint:gosec // G204: rev は resolveFrom が git で commit へ解決し、gitrev.IsHash で確かめた完全な sha だけ（上の分岐）
		cmd = exec.CommandContext(ctx, "git", "-c", gitNoHooks, "rev-list", "--count", rev, "--not", "HEAD", "--remotes=origin")
	case stepInit:
		cmd = exec.CommandContext(ctx, "git", "-c", gitNoHooks, "init", "-q")
	case stepCommitBase:
		cmd = exec.CommandContext(ctx, "git", "-c", gitNoHooks, "-c", "user.name=canary", "-c", "user.email=canary@example.invalid", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "base")
	case stepAddCanary:
		cmd = exec.CommandContext(ctx, "git", "-c", gitNoHooks, "add", "--", canaryCredentials)
	case stepCommitCanary:
		cmd = exec.CommandContext(ctx, "git", "-c", gitNoHooks, "-c", "user.name=canary", "-c", "user.email=canary@example.invalid", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "canary")
	case stepGitleaksRange:
		//nolint:gosec // G204: rev は resolveFrom が git で commit へ解決し、gitrev.IsHash で確かめた完全な sha だけ（上の分岐）
		cmd = exec.CommandContext(ctx, "gitleaks", "git", gitleaksRedact, gitleaksNoBanner, gitleaksIgnoreAllow, gitleaksConfigFlag, gitleaksConfig, gitleaksIgnorePathFlag, ".", gitleaksReportFormat, "json", gitleaksReportPath, "-", "--log-opts="+rev+"..HEAD", ".")
	case stepGitleaksHistory:
		cmd = exec.CommandContext(ctx, "gitleaks", "git", gitleaksRedact, gitleaksNoBanner, gitleaksIgnoreAllow, gitleaksConfigFlag, gitleaksConfig, gitleaksIgnorePathFlag, ".", gitleaksReportFormat, "json", gitleaksReportPath, "-", ".")
	case stepGitleaksLine:
		//nolint:gosec // G204: rev は resolveFrom が git で commit へ解決し、gitrev.IsHash で確かめた完全な sha だけ（上の分岐）
		cmd = exec.CommandContext(ctx, "gitleaks", "git", gitleaksRedact, gitleaksNoBanner, gitleaksIgnoreAllow, gitleaksConfigFlag, gitleaksConfig, gitleaksIgnorePathFlag, ".", gitleaksReportFormat, "json", gitleaksReportPath, "-", "--log-opts="+rev, ".")
	case stepTrufflehogRange:
		//nolint:gosec // G204: rev は resolveFrom が git で commit へ解決し、gitrev.IsHash で確かめた完全な sha だけ（上の分岐）
		cmd = exec.CommandContext(ctx, "trufflehog", "git", trufflehogRepoURL, "--since-commit", rev, trufflehogBranch, "HEAD", trufflehogNoVerification, trufflehogNoUpdate, trufflehogFail, trufflehogFailOnScanErrors, trufflehogNoIgnoreTag, trufflehogResults, trufflehogExcludePaths+trufflehogRangeExclude)
	case stepTrufflehogRangeJSON:
		//nolint:gosec // G204: rev は resolveFrom が git で commit へ解決し、gitrev.IsHash で確かめた完全な sha だけ（上の分岐）
		cmd = exec.CommandContext(ctx, "trufflehog", "git", trufflehogRepoURL, "--since-commit", rev, trufflehogBranch, "HEAD", trufflehogNoVerification, trufflehogNoUpdate, trufflehogFail, trufflehogFailOnScanErrors, trufflehogNoIgnoreTag, trufflehogResults, trufflehogExcludePaths+trufflehogRangeExclude, trufflehogJSON)
	case stepTrufflehogHistory:
		cmd = exec.CommandContext(ctx, "trufflehog", "git", trufflehogRepoURL, trufflehogNoVerification, trufflehogNoUpdate, trufflehogFail, trufflehogFailOnScanErrors, trufflehogNoIgnoreTag, trufflehogResults, trufflehogExcludePaths+trufflehogHistoryExclude)
	case stepTrufflehogHistoryJSON:
		cmd = exec.CommandContext(ctx, "trufflehog", "git", trufflehogRepoURL, trufflehogNoVerification, trufflehogNoUpdate, trufflehogFail, trufflehogFailOnScanErrors, trufflehogNoIgnoreTag, trufflehogResults, trufflehogExcludePaths+trufflehogHistoryExclude, trufflehogJSON)
	case stepTrufflehogLine:
		//nolint:gosec // G204: rev は resolveFrom が git で commit へ解決し、gitrev.IsHash で確かめた完全な sha だけ（上の分岐）
		cmd = exec.CommandContext(ctx, "trufflehog", "git", trufflehogRepoURL, trufflehogBranch, rev, trufflehogNoVerification, trufflehogNoUpdate, trufflehogFail, trufflehogFailOnScanErrors, trufflehogNoIgnoreTag, trufflehogResults, trufflehogExcludePaths+trufflehogLineExclude)
	case stepTrufflehogLineJSON:
		//nolint:gosec // G204: rev は resolveFrom が git で commit へ解決し、gitrev.IsHash で確かめた完全な sha だけ（上の分岐）
		cmd = exec.CommandContext(ctx, "trufflehog", "git", trufflehogRepoURL, trufflehogBranch, rev, trufflehogNoVerification, trufflehogNoUpdate, trufflehogFail, trufflehogFailOnScanErrors, trufflehogNoIgnoreTag, trufflehogResults, trufflehogExcludePaths+trufflehogLineExclude, trufflehogJSON)
	case stepTrufflehogFilesystem:
		cmd = exec.CommandContext(ctx, "trufflehog", "filesystem", ".", trufflehogNoVerification, trufflehogNoUpdate, trufflehogFail, trufflehogFailOnScanErrors, trufflehogNoIgnoreTag, trufflehogResults)
	case stepTrufflehogFilesystemJSON:
		cmd = exec.CommandContext(ctx, "trufflehog", "filesystem", ".", trufflehogNoVerification, trufflehogNoUpdate, trufflehogFail, trufflehogFailOnScanErrors, trufflehogNoIgnoreTag, trufflehogResults, trufflehogJSON)
	case stepTrivyCanary:
		cmd = exec.CommandContext(ctx, "trivy", "fs", trivyScanners, "secret", trivyExitCode, "0", trivySkipVersionCheck, "--quiet", trivyFormat, "json", ".")
	case stepTrivyTable:
		cmd = exec.CommandContext(ctx, "trivy", "fs", trivyScanners, "secret", trivyExitCode, "1", trivyIgnoreFile, trivyIgnore, trivySkipVersionCheck, trivyFormat, "table", ".")
	case stepTrivyJSON:
		cmd = exec.CommandContext(ctx, "trivy", "fs", trivyScanners, "secret", trivyExitCode, "1", trivyIgnoreFile, trivyIgnore, trivySkipVersionCheck, trivyFormat, "json", ".")
	case stepTrivySARIF:
		cmd = exec.CommandContext(ctx, "trivy", "fs", trivyScanners, "secret", trivyExitCode, "1", trivyIgnoreFile, trivyIgnore, trivySkipVersionCheck, trivyFormat, "sarif", ".")
	default:
		cmd = exec.CommandContext(ctx, "false")
	}
	cmd.Dir = dir
	cmd.Env = env

	return cmd
}
