// Package main は、ツールランナー（docker compose の service）のイメージを用意して、その service で道具を起動する
// ツール（ADR-0503 決定4・8）。
//
//	compose-run run <service> [command...]
//	compose-run check-build -target <段> -tag <ref> [-iidfile <path>] <service>
//	compose-run prune
//
// イメージの名前は、組み立ての入力のハッシュを持つ（localhost/tool-image/<target>:<key>）。同じ入力の worktree は同じ
// イメージを使い、在れば組まない。組み立てへ渡すのはハッシュに入れたファイルだけなので、入れ忘れた入力は COPY が落ちる。
//
//   - run は make の COMPOSE_RUN（.makefiles/runner.mk）が、RUNNER_MODE=container のときにホストで起動する。
//   - check-build は、run と同じ読み取りと文脈で、層の cache を使わずに組む。CI が起動する。
//   - prune は、run が記録したイメージのうち、しばらく使われていないものを消す。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"scripts/lib/toolrun"
	"scripts/lib/xerrors"
)

// interruptedExit は、SIGINT で終わったときの慣例の終了コードです。
const interruptedExit = 130

var (
	errUsage       = xerrors.New("usage: compose-run run <service> [command...] | check-build -target <段> -tag <ref> [-iidfile <path>] <service> | prune")
	errTarget      = xerrors.New("service が組む段が、検査する段と違います")
	errInterrupted = xerrors.New("シグナルで中断しました")
)

type deps struct {
	root     string
	tool     toolrun.Func
	execTool func(argv, env []string) error
	environ  func() []string
	cacheDir func() (string, error)
	now      func() time.Time
	sleep    func(time.Duration)
	stdout   io.Writer
	stderr   io.Writer
}

func main() {
	log.SetFlags(0)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	d := deps{
		root:     ".",
		tool:     command,
		execTool: execDocker,
		environ:  os.Environ,
		cacheDir: os.UserCacheDir,
		now:      time.Now,
		sleep:    time.Sleep,
		stdout:   os.Stdout,
		stderr:   os.Stderr,
	}
	code, err := run(ctx, os.Args[1:], d)
	stop()
	if err != nil {
		log.Printf("❌ compose-run: %v", err)
	}
	os.Exit(code)
}

// run は、サブコマンドを起動し、終了コードを返します。中断は interruptedExit、ほかのエラーは 2 です。
func run(ctx context.Context, args []string, d deps) (int, error) {
	if len(args) == 0 {
		return 2, errUsage
	}
	var code int
	var err error
	switch rest := args[1:]; args[0] {
	case "run":
		code, err = runService(ctx, rest, d)
	case "check-build":
		code, err = runCheckBuild(ctx, rest, d)
	case "prune":
		err = runPrune(ctx, rest, d)
	default:
		err = errUsage
	}
	if ctx.Err() != nil && (err != nil || code != 0) {
		return interruptedExit, errInterrupted
	}
	if err != nil {
		return 2, err
	}

	return code, nil
}

// runService は、service のイメージを用意してから、その service で command を起動します。組み立てが落ちれば、その出力を
// stderr へ出し、組み立ての終了コードで戻ります（起動しない）。起動に成功すれば戻りません。
//
// 使用中の錠は、イメージが在るかを見る前に取り、docker へ継がせて道具の終わりまで持つ。後から取ると、在ると確かめた
// 直後に prune が消しうる。
func runService(ctx context.Context, args []string, d deps) (int, error) {
	service, command, ok := cutService(args)
	if !ok {
		return 0, errUsage
	}
	img, err := resolveImage(ctx, service, d)
	if err != nil {
		return 0, err
	}
	st, err := openStore(d)
	if err != nil {
		return 0, err
	}
	use, err := st.hold(ctx, img, d)
	if err != nil {
		return 0, err
	}
	defer releaseLock(use)

	code, err := ensureImage(ctx, st, img, d)
	if err != nil || code != 0 {
		return code, err
	}
	override, err := st.writeOverride(service, img)
	if err != nil {
		return 0, err
	}
	argv := append([]string{"docker", "compose", "-f", composeFile, "-f", override, "run", "--rm", "-T", service}, command...)
	env := runEnv(d.environ())
	if ctx.Err() != nil {
		return 0, errInterrupted
	}
	// 複製した fd は close-on-exec を持たないので、置き換えた後の docker が錠を持ち続ける。
	if _, err := syscall.Dup(int(use.Fd())); err != nil {
		return 0, xerrors.Wrapf(errLock, "%v", err)
	}
	if err := d.execTool(argv, env); err != nil {
		return 0, xerrors.Wrap(toolrun.ErrTool, err.Error())
	}

	return 0, nil
}

// cutService は、run の引数を service と、その中で起動する command に分けます。
func cutService(args []string) (string, []string, bool) {
	for i, service := range args {
		return service, args[i+1:], service != "" && !strings.HasPrefix(service, "-")
	}

	return "", nil, false
}

// runCheckBuild は、service のイメージを層の cache を使わずに組み、出力をそのまま見せて、組み立ての終了コードを返します。
// service が組む段が -target と違えば errTarget にする。段を compose だけから取ると、別の段を組んで通る。
func runCheckBuild(ctx context.Context, args []string, d deps) (int, error) {
	fset := flag.NewFlagSet("compose-run check-build", flag.ContinueOnError)
	fset.SetOutput(io.Discard)
	target := fset.String("target", "", "service が組むはずの段")
	tag := fset.String("tag", "", "組んだイメージに付ける名前")
	iid := fset.String("iidfile", "", "組んだイメージの ID を書くファイル")
	if err := fset.Parse(args); err != nil {
		return 0, xerrors.Wrapf(errUsage, "%v", err)
	}
	if *target == "" || *tag == "" || fset.NArg() != 1 {
		return 0, errUsage
	}
	img, err := resolveImage(ctx, fset.Arg(0), d)
	if err != nil {
		return 0, err
	}
	if img.target != *target {
		return 0, xerrors.Wrapf(errTarget, "%s: %s（検査するのは %s）", fset.Arg(0), img.target, *target)
	}
	operands := append(img.buildArgs(*tag, d.environ()), "--no-cache")
	if *iid != "" {
		operands = append(operands, "--iidfile="+*iid)
	}
	cmd, err := img.buildCommand(ctx, d, operands)
	if err != nil {
		return 0, err
	}
	cmd.Stdout, cmd.Stderr = d.stdout, d.stderr

	return toolrun.Exec(cmd)
}

// runEnv は、environ から GitHub の token の変数を外します。token はイメージの build の secret にだけ渡すもので、
// 起動には要らない（ADR-0503 決定4・12）。
func runEnv(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		switch name, _, _ := strings.Cut(kv, "="); name {
		case "GITHUB_TOKEN", "GH_TOKEN":
		default:
			out = append(out, kv)
		}
	}

	return out
}

// execDocker は、この process を docker に置き換えます。戻るのは置き換えに失敗したときだけです。
func execDocker(argv, env []string) error {
	bin, err := exec.LookPath("docker")
	if err != nil {
		return err
	}

	return syscall.Exec(bin, argv, env) //nolint:gosec // 起動するのは docker compose run に固定し、道具の引数を渡すのがこの前置きの役目である
}

// runPrune は、記録したイメージのうち pruneAfter 以上使われていないものを消し、件数を出します。使用中の錠を取れない
// もの、コンテナが使っているもの、記録の無いものは残す。
func runPrune(ctx context.Context, args []string, d deps) error {
	if len(args) != 0 {
		return errUsage
	}
	st, err := openStore(d)
	if err != nil {
		return err
	}
	refs, err := st.recorded()
	if err != nil {
		return err
	}
	count := map[pruned]int{}
	var failures []error
	for _, r := range refs {
		if ctx.Err() != nil {
			return errInterrupted
		}
		got, err := pruneOne(ctx, st, r, d)
		if err != nil {
			failures = append(failures, err)

			continue
		}
		count[got]++
	}
	fmt.Fprintf(d.stdout, "tool-image-prune: %d 件を消しました。使用中か、最後の起動から %d 日以内の記録 %d 件は残しました\n", count[pruneRemoved], int(pruneAfter.Hours()/24), count[pruneKept])

	return errors.Join(failures...)
}
