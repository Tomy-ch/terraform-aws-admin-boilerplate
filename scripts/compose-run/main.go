// Package main は、ツールランナー（docker compose の service）のイメージを組んでから、その service で道具を起動する
// ツール（ADR-0503 決定4・8）。
//
//	compose-run -lock <abs> <service> [command...]
//
// make の COMPOSE_RUN（.makefiles/runner.mk）が、RUNNER_MODE=container のときにホストで起動する。
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	lockPoll = 500 * time.Millisecond
	// lockWait は、錠を待つ上限です。キャッシュの効かないイメージの組み立て1回より長く取る。
	lockWait = 30 * time.Minute
	// stopGrace は、中断で組み立てへ SIGTERM を送ってから、出力のパイプを手放すまで待つ時間です。
	stopGrace = 10 * time.Second
	// interruptedExit は、SIGINT で終わったときの慣例の終了コードです。
	interruptedExit = 130
)

var (
	errUsage       = xerrors.New("usage: compose-run -lock <abs> <service> [command...]")
	errLockBusy    = xerrors.New("イメージの組み立ての錠を30分待っても取れません。同じ worktree で docker compose build が動いたままでないか確かめてください")
	errLock        = xerrors.New("イメージの組み立ての錠を取れません")
	errInterrupted = xerrors.New("シグナルで中断しました")
)

type deps struct {
	tool     toolrun.Func
	execTool func(argv, env []string) error
	environ  func() []string
	now      func() time.Time
	sleep    func(time.Duration)
	stderr   io.Writer
}

func main() {
	log.SetFlags(0)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	d := deps{
		tool:     command,
		execTool: execDocker,
		environ:  os.Environ,
		now:      time.Now,
		sleep:    time.Sleep,
		stderr:   os.Stderr,
	}
	code, err := run(ctx, os.Args[1:], d)
	stop()
	if err != nil {
		log.Printf("❌ compose-run: %v", err)
	}
	os.Exit(code)
}

// run は、lock の錠を取って service のイメージを組み、錠を返してから service で command を起動します。組み立てが
// 落ちれば、その出力を stderr へ出し、組み立ての終了コードで戻ります（起動しない）。起動に成功すれば戻りません。
//
// 錠を置くのは、同じ worktree の並行の起動（並行の hook の段、make -j）が同じ名前のイメージを同時に書き出すと、後の側が
// 「already exists」で落ちるためである。
func run(ctx context.Context, args []string, d deps) (int, error) {
	fs := flag.NewFlagSet("compose-run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	lock := fs.String("lock", "", "組み立ての錠にするファイル（絶対パス）")
	if err := fs.Parse(args); err != nil {
		return 2, xerrors.Wrapf(errUsage, "%v", err)
	}
	if !filepath.IsAbs(*lock) || fs.NArg() == 0 {
		return 2, errUsage
	}
	service := fs.Arg(0)

	code, err := buildLocked(ctx, *lock, service, d)
	if err != nil || code != 0 {
		return code, err
	}
	argv := append([]string{"docker", "compose", "run", "--rm", "-T", service}, fs.Args()[1:]...)
	env := runEnv(d.environ())
	if ctx.Err() != nil {
		return interruptedExit, errInterrupted
	}
	if err := d.execTool(argv, env); err != nil {
		return 2, xerrors.Wrap(toolrun.ErrTool, err.Error())
	}

	return 0, nil
}

// runEnv は、environ から GitHub の token の変数を外します。token は docker-compose.yaml がイメージの build の secret に
// だけ渡すもので、起動には要らない（ADR-0503 決定4・12）。
func runEnv(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if name == "GITHUB_TOKEN" || name == "GH_TOKEN" {
			continue
		}
		out = append(out, kv)
	}

	return out
}

// buildLocked は、lock の錠を取ってから service のイメージを組み、錠を返してから戻ります。出力は落ちたときだけ見せる
// （compose の --quiet-build は落ちた段の出力も消す）。錠の fd は組み立ての子にも継がせ、この process だけが先に
// 落ちても、子が生きている間は錠が残るようにする。
func buildLocked(ctx context.Context, lock, service string, d deps) (int, error) {
	f, err := acquireLock(ctx, lock, d)
	if err != nil {
		if xerrors.Is(err, errInterrupted) {
			return interruptedExit, err
		}
		return 2, err
	}
	defer releaseLock(f)

	cmd := d.tool(ctx, "", nil, stepBuild, service)
	cmd.ExtraFiles = []*os.File{f}
	r, err := toolrun.Run(cmd)
	if ctx.Err() != nil {
		return interruptedExit, errInterrupted
	}
	if err != nil {
		return 2, err
	}
	if r.Code != 0 {
		fmt.Fprint(d.stderr, r.Combined)
	}

	return r.Code, nil
}

// acquireLock は、lock のファイルを開き、排他の flock を lockPoll ごとに取りに行きます。lockWait を過ぎれば、それ以上
// 取りに行かず errLockBusy で戻る。錠は、その fd を持つ process がすべて閉じれば OS が外す。
func acquireLock(ctx context.Context, lock string, d deps) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(lock), 0o750); err != nil {
		return nil, xerrors.Wrapf(errLock, "%v", err)
	}
	f, err := os.OpenFile(filepath.Clean(lock), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, xerrors.Wrapf(errLock, "%v", err)
	}
	deadline := d.now().Add(lockWait)
	for first := true; ; first = false {
		if ctx.Err() != nil {
			_ = f.Close()
			return nil, errInterrupted
		}
		if !first && !d.now().Before(deadline) {
			_ = f.Close()
			return nil, xerrors.Wrap(errLockBusy, lock)
		}
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) //nolint:gosec // G115: fd は小さい非負の値
		if err == nil {
			return f, nil
		}
		if !xerrors.Is(err, syscall.EWOULDBLOCK) {
			_ = f.Close()
			return nil, xerrors.Wrapf(errLock, "%s: %v", lock, err)
		}
		d.sleep(min(lockPoll, deadline.Sub(d.now())))
	}
}

// releaseLock は、f を閉じて錠を手放します。LOCK_UN は使わない —— 錠は fd を継いだ子孫と共有しており、外すと、まだ
// 組み立てを続ける子孫がいても次の組み立てが錠を取れる。ファイルは消さない（消すと、別の process が開いた同じ名前の
// 新しいファイルの錠と並び立つ）。
func releaseLock(f *os.File) {
	_ = f.Close()
}

const stepBuild = "build"

func command(ctx context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
	if step != stepBuild {
		panic(fmt.Sprintf("compose-run: 知らない段 %q", step))
	}
	cmd := exec.CommandContext(ctx, "docker", append([]string{"compose", "build", "--progress=plain", "--"}, operands...)...) //nolint:gosec // 起動するのは docker compose build に固定し、service の名前は境の後ろにだけ置く
	cmd.Dir, cmd.Env = dir, env
	// 中断では SIGKILL ではなく SIGTERM を送り、compose が自分の子を止めてから終われるようにする。
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = stopGrace

	return cmd
}

// execDocker は、この process を docker に置き換えます。戻るのは置き換えに失敗したときだけです。
func execDocker(argv, env []string) error {
	bin, err := exec.LookPath("docker")
	if err != nil {
		return err
	}

	return syscall.Exec(bin, argv, env) //nolint:gosec // 起動するのは docker compose run に固定し、道具の引数を渡すのがこの前置きの役目である
}
