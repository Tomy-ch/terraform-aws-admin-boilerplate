// Package main は、PyPI 側の道具（python/ の lockfile が固定する道具）をホストで扱うツール（ADR-0503 決定14-18）。
//
//	lock -in <in> -out <lockfile>                         uv で .in から lockfile を作り、照合を通してから置き換える
//	lock-check -in <in> -lockfile <lockfile>              canary の後に、lockfile が wheel だけ・ハッシュつき・宣言どおり・窓の外かを検証する
//	exec -lockfile <abs> -venv <abs> -lock <abs> <tool>   venv をハッシュ照合つきで lockfile に同期してから、venv の道具を起動する
//
// lock と exec はホストで起動する（make の RUN_SCRIPT_HOST）。lock-check は uv もネットワークも使わない。
package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"scripts/lib/toolrun"
	"scripts/lib/xerrors"
)

var errUsage = xerrors.New("usage: python-tools <lock|lock-check|exec> [flags]")

type deps struct {
	tool     toolFunc
	execTool func(bin string, argv, env []string) error
	lookPath func(file string) (string, error)
	wd       func() (string, error)
	now      func() time.Time
	sleep    func(time.Duration)
	stderr   io.Writer
}

func main() {
	log.SetFlags(0)

	// SIGINT・SIGTERM で ctx が終わり、起動中の uv を止め、lock と一時ディレクトリを片付けてから終わる。
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	d := deps{
		tool:     command,
		execTool: execProcess,
		lookPath: exec.LookPath,
		wd:       os.Getwd,
		now:      time.Now,
		sleep:    time.Sleep,
		stderr:   os.Stderr,
	}
	err := run(ctx, os.Args[1:], d)
	stop()
	if err != nil {
		log.Printf("❌ python-tools: %v", err)
		os.Exit(exitCode(err))
	}
}

func run(ctx context.Context, args []string, d deps) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "lock":
		return runLock(ctx, args[1:], d)
	case "lock-check":
		return runLockCheck(args[1:], d)
	case "exec":
		return runExec(ctx, args[1:], d)
	default:
		return xerrors.Wrap(errUsage, args[0])
	}
}

// exitCode は、中断を 130 で返し、ほかは lib/toolrun の取り決めで、lockfile が要件を満たさないことと canary が
// 落ちたことを 1、検査を成り立たせられなかったこと（読めない行・0件・uv の失敗など）を 2 で返します。
func exitCode(err error) int {
	if xerrors.Is(err, errInterrupted) {
		return interruptedExit
	}

	return toolrun.ExitCode(err,
		errPackageField, errNoWheels, errNotWheel, errNoHash, errNoUploadTime, errLockDrift, errRequirementsDrift, errTooNew, errCanaryMissed)
}

// interruptedExit は、SIGINT で終わったときの慣例の終了コードです。
const interruptedExit = 130

// stopGrace は、中断で子へ SIGTERM を送ってから、出力のパイプを手放すまで待つ時間です。
const stopGrace = 10 * time.Second

type toolFunc = toolrun.Func

// uvNoConfig は、uv にリポジトリや利用者の設定ファイルを読ませない option です。どの段の uv にも渡す。
const uvNoConfig = "--no-config"

const (
	stepCompile   = "compile"
	stepVenv      = "venv"
	stepSync      = "sync"
	stepPyVersion = "py-version"
)

// command は段 step のコマンドを作ります。operands の並びは段ごとに固定です。
//
//	compile:    <in> <out> <python の major.minor> <窓の境の時刻> [<窓から外す名前>=<時刻>...]
//	venv:       <インタプリタ> <venv>
//	sync:       <venv の python> <lockfile>
//	py-version: <インタプリタ>
func command(ctx context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
	var cmd *exec.Cmd
	switch {
	case step == stepCompile && len(operands) >= 4:
		fixed := []string{"pip", "compile", uvNoConfig, "--format", "pylock.toml", "--universal", "--only-binary", ":all:", "--no-header",
			"--python-version", operands[2], "--exclude-newer", operands[3]}
		args := make([]string, 0, len(fixed)+2*len(operands[4:])+4)
		args = append(args, fixed...)
		for _, p := range operands[4:] {
			args = append(args, "--exclude-newer-package", p)
		}
		args = append(args, "-o", operands[1], "--", operands[0])
		cmd = exec.CommandContext(ctx, "uv", args...) //nolint:gosec // G204: option の値は mise.toml の版から作った major.minor と、この道具が作る時刻と、.in から読んだ名前で、パスは -o と境の後ろだけに置く。道具と option の名前はリテラル。gosec が境の後ろの operand を区別できるようになれば外す
	case step == stepVenv && len(operands) == 2:
		cmd = exec.CommandContext(ctx, "uv", "venv", uvNoConfig, "--clear", "--no-project", "--python", operands[0], "--", operands[1]) //nolint:gosec // G204: インタプリタは PATH から引いて版を確かめたもの、venv は呼び手が渡す絶対パスで、境の後ろに置く。道具と option はリテラル。gosec が境の後ろの operand を区別できるようになれば外す
	case step == stepSync && len(operands) == 2:
		cmd = exec.CommandContext(ctx, "uv", "pip", "sync", uvNoConfig, "--require-hashes", "--no-build", "--python", operands[0], "--", operands[1]) //nolint:gosec // G204: python は venv の下のもの、lockfile は呼び手が渡す PEP 751 の名前の絶対パスで、境の後ろに置く。道具と option はリテラル。gosec が境の後ろの operand を区別できるようになれば外す
	case step == stepPyVersion && len(operands) == 1:
		cmd = exec.CommandContext(ctx, operands[0], "-I", "-c", "import platform; print(platform.python_version())") //nolint:gosec // G204: 起動するのは PATH から引いた python<major.minor> か venv の python で、引数はリテラル。版を確かめるためにそのインタプリタ自身を起動するのがこの段の役目である
	default:
		panic(fmt.Sprintf("python-tools: 知らない段か operand の数の誤り %q（%d 個）", step, len(operands)))
	}
	cmd.Dir, cmd.Env = dir, env
	stopGently(cmd)

	return cmd
}

// uvEnv は、uv に Python を取らせない環境です。Python は mise.toml の版のものだけを使う。
func uvEnv() []string {
	return append(os.Environ(), "UV_PYTHON_DOWNLOADS=never")
}

// stopGently は、ctx が終わったときに子へ SIGKILL ではなく SIGTERM を送らせます。
func stopGently(cmd *exec.Cmd) {
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopGrace
}

// execProcess は、この process を bin に置き換えます。戻るのは置き換えに失敗したときだけです。
func execProcess(bin string, argv, env []string) error {
	return syscall.Exec(bin, argv, env) //nolint:gosec // bin は venv の bin の下の道具に限り（runExec が確かめる）、引数を道具へ渡すのがこの前置きの役目である。PyPI の道具を固定の引数でしか起動しなくなれば外す
}
