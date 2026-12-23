// Package main は、Claude Code の hook から起動する道具。stdin の hook の入力を1度だけ読み、下位コマンドへ渡す。
//
//	agent-hook command-guard -contract <版>   Bash のコマンドを宣言（scripts/lib/agentrules）と照らす
//	agent-hook identity [-root <dir>]         binary の入力の hash を出す（build の入口が埋め込む値）
//
// command-guard は、deny なら stderr に1行を出して exit 2、ask なら確認を求める JSON を stdout に出して exit 0、当たら
// なければ何も出さずに exit 0 で終わる。入力の異常・版の不一致・使い方の誤り・panic は、種類だけの固定の1行を stderr に
// 出して exit 1 で終わる（Claude Code は止めずに続け、静的な規則だけが効く）。誤りの文に入力の断片と path は出さない。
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
	"terraform-aws-boilerplate/scripts/lib/agentrules"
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
	msgUsage    = "agent-hook: 使い方の誤り（agent-hook <command-guard|identity> ...）"
	msgPayload  = "agent-hook: hook の入力が読めません"
	msgStale    = "agent-hook: binary が source と合いません。make agent-hook-build を走らせてください"
	msgContract = "agent-hook: 設定と binary の版が合いません。make agent-rules-apply と make agent-hook-build を走らせてください"
	msgProject  = "agent-hook: 木の直下（CLAUDE_PROJECT_DIR）を取れません"
	msgInternal = "agent-hook: 内部の誤り"
)

// errNoToplevel は、ディレクトリが git の作業ツリーの中に無いこと。
var errNoToplevel = xerrors.New("git の作業ツリーの直下を取れません")

// hookDeadline は、command-guard の全体の期限。hook の表の timeout（10 秒）より短くし、起動する git にも渡す。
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
}

// handler は1つの下位コマンド。payload が true なら、stdin の hook の入力を読んで渡す。
type handler struct {
	payload bool
	run     func(args []string, p hookpayload.Payload, e env) int
}

// handlers は、下位コマンドの表。
var handlers = map[string]handler{
	"command-guard": {payload: true, run: runCommandGuard},
	"identity":      {run: runIdentity},
}

func main() {
	os.Exit(execute(os.Args[1:], env{
		stdin: os.Stdin, stdout: os.Stdout, stderr: os.Stderr, getenv: os.Getenv, lookup: newGitLookup, buildID: buildID,
	}))
}

// execute は、下位コマンドを選んで走らせ、終了値を返します。panic は固定の1行と exit 1 にする。
func execute(args []string, e env) (code int) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintln(e.stderr, msgInternal)
			code = exitError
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
	var p hookpayload.Payload
	if h.payload {
		b, err := io.ReadAll(e.stdin)
		if err == nil {
			p, err = hookpayload.Parse(b)
		}
		if err != nil {
			fmt.Fprintln(e.stderr, msgPayload)

			return exitError
		}
	}

	return h.run(args[1:], p, e)
}

// newFlags は、出力を捨て、誤りで止まらない flag の集合を返します。
func newFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	return fs
}

// runCommandGuard は、Bash のコマンドを判定します。
func runCommandGuard(args []string, p hookpayload.Payload, e env) int {
	fs := newFlags("command-guard")
	contract := fs.String("contract", "", "")
	if fs.Parse(args) != nil || *contract == "" || fs.NArg() != 0 {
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
	ctx, cancel := context.WithTimeout(context.Background(), hookDeadline)
	defer cancel()
	toplevel := e.lookup(ctx)
	if top, err := toplevel(project); err == nil {
		project = top
	}
	if checkIdentity(project, e.buildID) != nil {
		fmt.Fprintln(e.stderr, msgStale)

		return exitError
	}
	if checkContract(*contract) != nil {
		fmt.Fprintln(e.stderr, msgContract)

		return exitError
	}
	tree, err := toplevel(p.Cwd)
	if err != nil {
		tree = ""
	}
	dec := guard{project: project, tree: tree, cwd: p.Cwd, toplevel: toplevel}.decide(command, p.Cwd)

	return report(dec, e)
}

// report は、判定を Claude Code へ返す形にします。
func report(dec agentrules.Decision, e env) int {
	switch dec.Verdict {
	case agentrules.Deny:
		fmt.Fprintf(e.stderr, "command-guard: %s: %s（%s）\n", dec.ID, dec.Reason, dec.Basis)

		return exitDeny
	case agentrules.Ask:
		out := map[string]any{"hookSpecificOutput": map[string]string{
			"hookEventName":            "PreToolUse",
			"permissionDecision":       "ask",
			"permissionDecisionReason": "command-guard: " + dec.ID + ": " + dec.Reason,
		}}
		b, err := json.Marshal(out)
		if err != nil {
			panic(err)
		}
		fmt.Fprintln(e.stdout, string(b))

		return exitOK
	default:
		return exitOK
	}
}

// runIdentity は、-root の木の binary の入力の hash を出します。
func runIdentity(args []string, _ hookpayload.Payload, e env) int {
	fs := newFlags("identity")
	root := fs.String("root", ".", "")
	if fs.Parse(args) != nil || fs.NArg() != 0 {
		fmt.Fprintln(e.stderr, msgUsage)

		return exitError
	}
	h, err := sourceHash(*root)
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
		r := lookupResult{err: errNoToplevel}
		if envErr == nil {
			r.top, r.err = gitToplevel(ctx, environ, dir)
		}
		cache[dir] = r

		return r.top, r.err
	}
}

// gitToplevel は、dir の git の作業ツリーの直下を返します。git は environ（外側のリポジトリから切り離した env）と ctx の
// 期限で起動する。
func gitToplevel(ctx context.Context, environ []string, dir string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel")
	cmd.Dir = dir
	cmd.Env = environ
	out, err := cmd.Output()
	if err != nil {
		return "", errNoToplevel
	}

	return strings.TrimSpace(string(out)), nil
}
