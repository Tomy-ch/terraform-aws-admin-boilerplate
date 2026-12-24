package main

import (
	"context"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/workdir"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	lockPoll  = 200 * time.Millisecond
	lockTries = 600
)

var (
	errExecUsage     = xerrors.New("usage: python-tools exec -in <abs> -lockfile <abs> -venv <abs> -lock <abs> <tool> [args...]")
	errToolName      = xerrors.New("道具の名前にパスを含められません")
	errLockBusy      = xerrors.New("同期の排他を2分取れません。同期が動いていなければ消してください")
	errNoInterpreter = xerrors.New("mise.toml の python の版のインタプリタが PATH にありません（make setup-host-tools-install）")
	errPythonVersion = xerrors.New("インタプリタの版が mise.toml の python と違います")
	errVenv          = xerrors.New("venv を作れませんでした。道具を起動しません")
	errSync          = xerrors.New("lockfile のハッシュ照合つきの同期が落ちました。道具を起動しません")
	errNoTool        = xerrors.New("同期した venv に道具がありません")
	errInterrupted   = xerrors.New("シグナルで中断しました")
)

// runExec は、lockfile を .in の宣言と照合し（lock-check と同じ照合。canary は走らせない）、venv を lockfile へ
// ハッシュ照合つきで同期してから、venv/bin/<tool> を起動します。照合か同期が落ちれば同期も起動もしない。
// PATH は引かない —— 同名の道具へ退くと、lockfile の外の版で道具が動く。
func runExec(ctx context.Context, args []string, d deps) error {
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	fs.SetOutput(d.stderr)
	in := fs.String("in", "", "直接の依存を宣言する .in（絶対パス）")
	lockfile := fs.String("lockfile", "", "同期する pylock.toml（絶対パス）")
	venv := fs.String("venv", "", "道具を入れる venv（絶対パス）")
	lock := fs.String("lock", "", "同期の排他の印にするディレクトリ（絶対パス）")
	if err := fs.Parse(args); err != nil {
		return xerrors.Wrap(errExecUsage, err.Error())
	}
	if !filepath.IsAbs(*in) || !filepath.IsAbs(*lockfile) || !filepath.IsAbs(*venv) || !filepath.IsAbs(*lock) || fs.NArg() == 0 {
		return errExecUsage
	}
	if err := checkLockfileName(*lockfile); err != nil {
		return err
	}
	tool := fs.Arg(0)
	if tool == "" || tool == "." || tool == ".." || strings.ContainsRune(tool, filepath.Separator) {
		return xerrors.Wrap(errToolName, tool)
	}

	inBytes, err := os.ReadFile(*in)
	if err != nil {
		return xerrors.Wrap(err, *in)
	}
	decl, err := parseIn(inBytes)
	if err != nil {
		return xerrors.Wrap(err, *in)
	}
	lockBytes, err := os.ReadFile(*lockfile)
	if err != nil {
		return xerrors.Wrap(err, *lockfile)
	}
	if _, err := verify(lockBytes, decl, d.now()); err != nil {
		return xerrors.Wrap(err, *lockfile+" は .in と照合が合いません。同期も起動もしません（make py-lock）")
	}

	if err := syncLocked(ctx, filepath.Base(*lockfile), lockBytes, *venv, *lock, d); err != nil {
		return err
	}

	bin := filepath.Join(*venv, "bin", tool)
	if info, err := os.Stat(bin); err != nil || info.IsDir() {
		return xerrors.Wrap(errNoTool, bin)
	}

	// 同期の後に届いたシグナルは ctx を閉じるだけで process を止めないので、起動の前に見る。
	if ctx.Err() != nil {
		return errInterrupted
	}

	return d.execTool(bin, append([]string{bin}, fs.Args()[1:]...), os.Environ())
}

// syncLocked は、lock を取ってから venv を用意し、照合した lockfile の中身 lockBytes へハッシュ照合つきで同期し、lock を
// 返してから戻ります。uv には lockBytes を venv の親の下の一時ディレクトリへ名前 name で写したものを渡す —— 元のパスを
// 渡すと、照合の後（lock の待ちの間）に差し替わった lockfile を照合なしで同期する。
// 並行の初回の同期は同じ venv へ書き合うので、直列にする。ctx が終われば uv を止め、lock を返してから errInterrupted で戻る。
func syncLocked(ctx context.Context, name string, lockBytes []byte, venv, lock string, d deps) error {
	exact, minor, err := declaredPython(d)
	if err != nil {
		return err
	}
	release, err := acquireLock(ctx, lock, d)
	if err != nil {
		return err
	}
	defer release()

	if err := ensureVenv(ctx, venv, exact, minor, d); err != nil {
		return err
	}
	staged, cleanup, err := stageLockfile(lockBytes, name, filepath.Dir(venv))
	if err != nil {
		return err
	}
	defer cleanup()

	cmd := d.tool(ctx, "", uvEnv(), stepSync, filepath.Join(venv, "bin", "python"), staged)
	// 道具の stdin（パイプで渡す入力）を uv に読ませない。
	cmd.Stdin = nil
	cmd.Stdout, cmd.Stderr = d.stderr, d.stderr
	code, err := toolrun.Exec(cmd)
	if ctx.Err() != nil {
		return errInterrupted
	}
	if err != nil {
		return xerrors.Wrap(err, "uv pip sync")
	}
	if code != 0 {
		return xerrors.Wrapf(errSync, "exit status %d", code)
	}

	return nil
}

// stageLockfile は、b を parent の下に作る一時ディレクトリへ名前 name で書き、そのパスと後片付けを返します。
func stageLockfile(b []byte, name, parent string) (string, func(), error) {
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return "", nil, xerrors.Wrap(err, parent)
	}
	dir, cleanup, err := workdir.Temp(parent, "sync.")
	if err != nil {
		return "", nil, xerrors.Wrap(err, "同期の一時ディレクトリ")
	}
	if err := writeIn(dir, name, b); err != nil {
		cleanup()

		return "", nil, err
	}

	return filepath.Join(dir, name), cleanup, nil
}

// ensureVenv は、venv の python が mise.toml の版でなければ、PATH の python<major.minor> から venv を作り直します。
// インタプリタは絶対パスで uv へ渡す —— uv に探させると、PATH の別の壊れた python で探索が落ちる。
func ensureVenv(ctx context.Context, venv, exact, minor string, d deps) error {
	py := filepath.Join(venv, "bin", "python")
	if _, err := os.Stat(py); err == nil {
		if got, err := pythonVersion(ctx, py, d); err == nil && got == exact {
			return nil
		}
		if ctx.Err() != nil {
			return errInterrupted
		}
	}
	interp, err := d.lookPath("python" + minor)
	if err != nil {
		return xerrors.Wrapf(errNoInterpreter, "python%s: %v", minor, err)
	}
	got, err := pythonVersion(ctx, interp, d)
	if err != nil {
		return err
	}
	if got != exact {
		return xerrors.Wrapf(errPythonVersion, "%s は %s、宣言は %s", interp, got, exact)
	}
	if err := os.MkdirAll(filepath.Dir(venv), 0o750); err != nil {
		return xerrors.Wrap(err, "venv の親ディレクトリ")
	}
	cmd := d.tool(ctx, "", uvEnv(), stepVenv, interp, venv)
	cmd.Stdin = nil
	cmd.Stdout, cmd.Stderr = d.stderr, d.stderr
	code, err := toolrun.Exec(cmd)
	if ctx.Err() != nil {
		return errInterrupted
	}
	if err != nil {
		return xerrors.Wrap(err, "uv venv")
	}
	if code != 0 {
		return xerrors.Wrapf(errVenv, "exit status %d", code)
	}
	if got, err = pythonVersion(ctx, py, d); err != nil {
		return err
	}
	if got != exact {
		return xerrors.Wrapf(errPythonVersion, "作った venv の python は %s、宣言は %s", got, exact)
	}

	return nil
}

// pythonVersion は、インタプリタ py が報告する完全な版を返します。
func pythonVersion(ctx context.Context, py string, d deps) (string, error) {
	cmd := d.tool(ctx, "", nil, stepPyVersion, py)
	cmd.Stdin = nil
	r, err := toolrun.Run(cmd)
	if ctx.Err() != nil {
		return "", errInterrupted
	}
	if err != nil {
		return "", xerrors.Wrap(err, py)
	}
	if r.Code != 0 {
		return "", xerrors.Wrapf(errPythonVersion, "%s が版を報告できません（exit status %d）: %s", py, r.Code, strings.TrimSpace(r.Combined))
	}

	return strings.TrimSpace(r.Stdout), nil
}

// acquireLock は、lock のディレクトリを lockPoll ごとに最大 lockTries 回作ろうとし、取れなければ errLockBusy を、
// ctx が終われば errInterrupted を返します。返す release は lock を消し、何度呼んでもよい。
func acquireLock(ctx context.Context, lock string, d deps) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(lock), 0o750); err != nil {
		return nil, xerrors.Wrap(err, "lock の親ディレクトリ")
	}
	for n := 0; ; n++ {
		if ctx.Err() != nil {
			return nil, errInterrupted
		}
		err := os.Mkdir(lock, 0o750)
		if err == nil {
			var once sync.Once

			return func() { once.Do(func() { _ = os.Remove(lock) }) }, nil
		}
		if !os.IsExist(err) {
			return nil, xerrors.Wrap(err, lock)
		}
		if n+1 >= lockTries {
			return nil, xerrors.Wrap(errLockBusy, lock)
		}
		d.sleep(lockPoll)
	}
}
