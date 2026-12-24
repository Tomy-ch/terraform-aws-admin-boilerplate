// Package main は、Claude Code と Codex の hook から起動する道具。stdin の hook の入力を1度だけ読み、下位コマンドへ渡す。
// どの hook からどの下位コマンドを起動するかは、hook の表（scripts/lib/agentrules の HookTable）が持つ。
//
//	agent-hook command-guard [-agent claude] -contract <版>     Bash のコマンドを宣言（scripts/lib/agentrules）と照らす
//	agent-hook session-start -agent <エージェント>               checkout の状態の1行を文脈へ渡す
//	agent-hook doc-router -agent <エージェント>                  編集先を統べる文書を、書く前に文脈へ渡す
//	agent-hook closed-loop -agent <エージェント>                 作業の窓を打刻し、SessionStart では送出を切り離して起動する
//	agent-hook identity [-root <dir>]                         binary の入力の hash を出す（build の入口が埋め込む値）
//
// command-guard は、deny なら stderr に1行を出して exit 2、ask なら確認を求める JSON を stdout に出して exit 0、当たら
// なければ何も出さずに exit 0 で終わる。binary が source と合わないか、設定の契約の版が違うときも、binary の表で判定し、
// 古いことを知らせる1行を添える（deny は stderr、ask と当たらないときは JSON の additionalContext）。入力の異常・使い方の
// 誤り・binary の入力の source を読めない・期限切れ・panic は、種類だけの固定の1行を stderr に出して exit 1 で終わる（起動部がそれを exit 2 に変えて、
// その呼び出しを止める。scripts/agent-hook/launch.sh）。誤りの文に入力の断片と path は出さない。
//
// session-start と doc-router は、どの誤りでも exit 0 で、種類だけの固定の1行を文脈に渡す（知らせの hook が落ちても作業を
// 止めず、黙りもしない）。closed-loop は、どの誤りでも exit 0 で stdout に何も出さず、種類だけの固定の1行を stderr に出す。
//
// 下位コマンドは handlers に行を足して増やす。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/agent-hook/internal/hookpayload"
	"terraform-aws-boilerplate/scripts/agent-hook/internal/sessionstart"
	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/closedloop"
	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 終了値。
const (
	exitOK    = 0
	exitError = 1
	exitDeny  = 2
)

// 固定の1行。
const (
	msgUsage   = "agent-hook: 使い方の誤り（agent-hook <command-guard|session-start|doc-router|closed-loop|identity|rebuild|fetch-release> ...）"
	msgPayload = "agent-hook: hook の入力が読めません"
	msgStale   = "agent-hook: binary が source と合いません。make agent-hook-build を走らせてください"
	// msgRebuild は、古い binary が作り直しを起動したときの知らせ。
	msgRebuild = "agent-hook: binary が source と合いません。裏で作り直しています（次の呼び出しから新しい binary で判定します。make agent-hook-build は打たないでください）"
	msgSource  = "agent-hook: binary の入力の source を読めません"
	// msgGuardStale と msgGuardContract は、command-guard が binary の表で判定したうえで添える1行。
	msgGuardStale = "agent-hook: binary が source と合わず、古い binary の表で判定しました。make agent-hook-build を走らせてください"
	// msgGuardRebuild は、古い binary が作り直しを起動したときの command-guard の知らせ。手で build を打つと作り直しと重なる。
	msgGuardRebuild  = "agent-hook: binary が source と合わず、古い binary の表で判定しました。裏で作り直しています（次の呼び出しから新しい binary で判定します。make agent-hook-build は打たないでください）"
	msgGuardContract = "agent-hook: 設定と binary の版が合わず、binary の表で判定しました。make agent-rules-apply と make agent-hook-build を走らせてください"
	msgProject       = "agent-hook: 木の直下（CLAUDE_PROJECT_DIR）を取れません"
	msgInternal      = "agent-hook: 内部の誤り"
	msgDeadline      = "agent-hook: hook の期限までに終えられません"
	msgLookup        = "agent-hook: 作業ツリーの直下を問えません"
)

var (
	// errNoToplevel は、git が、ディレクトリは作業ツリーの中に無いと答えたこと。
	errNoToplevel = xerrors.New("git の作業ツリーの中に無いディレクトリです")
	// errLookup は、作業ツリーの直下を問えなかったこと（期限・git の起動の失敗）。木の外かどうかは分からない。
	errLookup = xerrors.New("git の作業ツリーの直下を問えません")
)

// hookDeadline は、hook の入力を読む下位コマンドの既定の全体の期限。起動する git にも渡す。
const hookDeadline = 8 * time.Second

// env は、下位コマンドが読む外界。
type env struct {
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	getenv func(string) string
	// lookup は、ctx の期限の中でディレクトリの git の木の直下を返す関数を作る。
	lookup func(ctx context.Context) func(dir string) (string, error)
	// buildID は、binary に埋め込んだ入力の hash。
	buildID string
	// deadline は、下位コマンドの全体の期限の上書き（0 なら上書きしない。deadlineFor）。
	deadline time.Duration
	// notice は、ディレクトリの checkout の状態の1行を返す（sessionstart.Notice）。
	notice func(ctx context.Context, dir string) string
	// onEvent は、ctx の期限の中で、木 repo の打刻の置き場へ hook の事象を反映する（closedloop.Store.OnEvent）。
	onEvent func(ctx context.Context, repo string, ev closedloop.Event) error
	// spawnSend は、木 repo の送出を、待たずに切り離して起動する。
	spawnSend func(ctx context.Context, repo string) error
	// executable は、いま走っている binary の path を返す（os.Executable）。
	executable func() (string, error)
	// spawnBackground は、いま走っている binary を args で、待たずに切り離して起動する（作り直しと fetch）。
	spawnBackground func(ctx context.Context, args ...string) error
	// build は、木 root の binary を作り直す（make agent-hook-build）。
	build func(ctx context.Context, root string) error
	// fetch は、木 root で、origin のリリースの線の ref を取り直す。
	fetch func(ctx context.Context, root string) error
}

// handler は1つの下位コマンド。payload が true なら、stdin の hook の入力を読んで渡す。fail は、hook の入力を読めないときと
// panic の知らせ方（nil なら固定の1行を stderr に出して exit 1）。
type handler struct {
	payload bool
	run     func(ctx context.Context, args []string, p hookpayload.Payload, e env) int
	fail    func(e env, msg string) int
	// deadline は、この下位コマンドの全体の期限（0 なら hookDeadline）。
	deadline time.Duration
}

// failWith は、h の知らせ方で msg を知らせ、終了値を返します。
func (h handler) failWith(e env, msg string) int {
	if h.fail != nil {
		return h.fail(e, msg)
	}
	fmt.Fprintln(e.stderr, msg)

	return exitError
}

// handlers は、下位コマンドの表。
var handlers = map[string]handler{
	"command-guard": {payload: true, run: runCommandGuard},
	"session-start": {payload: true, run: runSessionStart, fail: contextFail(eventSessionStart)},
	"doc-router":    {payload: true, run: runDocRouter, fail: contextFail(eventPreToolUse)},
	"closed-loop":   {payload: true, run: runClosedLoop, fail: quietFail, deadline: closedLoopDeadline},
	"identity":      {run: runIdentity},
	"rebuild":       {run: runRebuild},
	"fetch-release": {run: runFetchRelease},
}

func main() {
	os.Exit(execute(os.Args[1:], env{
		stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr, getenv: os.Getenv, lookup: newGitLookup, buildID: buildID,
		notice: sessionstart.Notice, onEvent: storeEvent, spawnSend: spawnSend,
		executable: os.Executable, spawnBackground: spawnBackground, build: buildTree, fetch: fetchRelease,
	}))
}

// execute は、下位コマンドを選んで走らせ、終了値を返します。panic は、下位コマンドの知らせ方で固定の1行にする。
func execute(args []string, e env) (code int) {
	var h handler
	defer func() {
		if r := recover(); r != nil {
			code = h.failWith(e, msgInternal)
		}
	}()
	if len(args) == 0 {
		fmt.Fprintln(e.stderr, msgUsage)

		return exitError
	}
	h, ok := handlers[args[0]]
	if !ok {
		fmt.Fprintln(e.stderr, msgUsage)

		return exitError
	}
	ctx := context.Background()
	var p hookpayload.Payload
	if h.payload {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, deadlineFor(h, e))
		defer cancel()
		b, err := readAll(ctx, e.stdin)
		if xerrors.Is(err, context.DeadlineExceeded) {
			return h.failWith(e, msgDeadline)
		}
		if err == nil {
			p, err = hookpayload.Parse(b)
		}
		if err != nil {
			return h.failWith(e, msgPayload)
		}
	}

	return h.run(ctx, args[1:], p, e)
}

// deadlineFor は、下位コマンド h の全体の期限を返します。外界の指定（テスト）、下位コマンドの期限、hookDeadline の順。
func deadlineFor(h handler, e env) time.Duration {
	switch {
	case e.deadline != 0:
		return e.deadline
	case h.deadline != 0:
		return h.deadline
	default:
		return hookDeadline
	}
}

// readAll は、r を読み終えるか ctx の期限を過ぎるまで読みます。期限を過ぎれば context.DeadlineExceeded。
func readAll(ctx context.Context, r io.Reader) ([]byte, error) {
	type result struct {
		b   []byte
		err error
	}
	ch := make(chan result, 1)
	go func() {
		b, err := io.ReadAll(r)
		ch <- result{b, err}
	}()
	select {
	case res := <-ch:
		return res.b, res.err
	case <-ctx.Done():
		return nil, xerrors.Wrap(ctx.Err(), "stdin")
	}
}

// newFlags は、出力を捨て、誤りで止まらない flag の集合を返します。
func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	return fs
}

// runCommandGuard は、Bash のコマンドを判定します。
func runCommandGuard(ctx context.Context, args []string, p hookpayload.Payload, e env) int {
	fs := newFlags("command-guard")
	contract := fs.String("contract", "", "")
	agent := fs.String("agent", agentrules.AgentClaude, "")
	if fs.Parse(args) != nil || *contract == "" || *agent != agentrules.AgentClaude || fs.NArg() != 0 {
		fmt.Fprintln(e.stderr, msgUsage)

		return exitError
	}
	switch p.ToolName {
	case "":
		fmt.Fprintln(e.stderr, msgPayload)

		return exitError
	case "Bash":
	default:
		return exitOK
	}
	command, err := p.BashCommand()
	if err != nil || p.RequireTool() != nil {
		fmt.Fprintln(e.stderr, msgPayload)

		return exitError
	}
	project := e.getenv("CLAUDE_PROJECT_DIR")
	if project == "" {
		fmt.Fprintln(e.stderr, msgProject)

		return exitError
	}
	toplevel := e.lookup(ctx)
	if top, err := toplevel(project); err == nil {
		project = top
	}
	var notice string
	if err := checkIdentity(ctx, project, e.buildID); err != nil {
		switch {
		case ctx.Err() != nil:
			fmt.Fprintln(e.stderr, msgDeadline)

			return exitError
		case !xerrors.Is(err, errStaleBinary):
			fmt.Fprintln(e.stderr, msgSource)

			return exitError
		}
		notice = healStale(ctx, e, project, msgGuardStale, msgGuardRebuild)
	}
	if checkContract(*contract) != nil {
		notice = msgGuardContract
	}
	tree, treeErr := toplevel(p.Cwd)
	g := guard{
		project: project, tree: tree, treeErr: treeErr, cwd: p.Cwd, toplevel: toplevel,
		expired: func() bool { return ctx.Err() != nil },
	}
	dec := g.decide(command, p.Cwd)

	return report(dec, notice, e)
}

// report は、判定を Claude Code へ返す形にします。notice が空でなければ、判定に添えて知らせる。
func report(dec agentrules.Decision, notice string, e env) int {
	out := map[string]string{"hookEventName": eventPreToolUse}
	switch dec.Verdict {
	case agentrules.Deny:
		fmt.Fprintf(e.stderr, "command-guard: %s: %s（%s）\n", dec.ID, dec.Reason, dec.Basis)
		if notice != "" {
			fmt.Fprintln(e.stderr, notice)
		}

		return exitDeny
	case agentrules.Ask:
		out["permissionDecision"] = "ask"
		out["permissionDecisionReason"] = "command-guard: " + dec.ID + ": " + dec.Reason
	default:
		if notice == "" {
			return exitOK
		}
	}
	if notice != "" {
		out["additionalContext"] = notice
	}
	b, err := json.Marshal(map[string]any{"hookSpecificOutput": out})
	if err != nil {
		panic(err)
	}
	fmt.Fprintln(e.stdout, string(b))

	return exitOK
}

// runIdentity は、-root の木の binary の入力の hash を出します。
func runIdentity(ctx context.Context, args []string, _ hookpayload.Payload, e env) int {
	fs := newFlags("identity")
	root := fs.String("root", ".", "")
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		fmt.Fprintln(e.stderr, msgUsage)

		return exitError
	}
	h, err := sourceHash(ctx, *root)
	if err != nil {
		fmt.Fprintln(e.stderr, msgInternal)

		return exitError
	}
	fmt.Fprintln(e.stdout, h)

	return exitOK
}

// lookupResult は、1つのディレクトリへの問い合わせの結果。
type lookupResult struct {
	top string
	err error
}

// newGitLookup は、ctx の期限の中で、ディレクトリの git の作業ツリーの直下を問う関数を返します。git へ渡す env は1度だけ
// 作り、同じディレクトリは1度だけ問う。
func newGitLookup(ctx context.Context) func(dir string) (string, error) {
	var environ []string
	var envErr error
	envDone := false
	cache := map[string]lookupResult{}

	return func(dir string) (string, error) {
		if r, ok := cache[dir]; ok {
			return r.top, r.err
		}
		if !envDone {
			environ, envErr = gitenv.EnvContext(ctx, os.Environ())
			envDone = true
		}
		r := lookupResult{err: errLookup}
		if envErr == nil {
			r.top, r.err = gitToplevel(ctx, environ, dir)
		}
		cache[dir] = r

		return r.top, r.err
	}
}

// gitToplevel は、dir の git の作業ツリーの直下を返します。git は environ（外側のリポジトリから切り離した env）と ctx の
// 期限で起動する。git が作業ツリーの外と答えたとき（終了値 128 と not a git repository）だけ errNoToplevel、ほかの失敗は
// errLookup。
func gitToplevel(ctx context.Context, environ []string, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	cmd.Env = environ
	out, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return "", errLookup
	case xerrors.As(err, &exit) && exit.ExitCode() == 128 && strings.Contains(string(exit.Stderr), "not a git repository"):
		return "", errNoToplevel
	case err != nil:
		return "", errLookup
	}

	return strings.TrimSpace(string(out)), nil
}
