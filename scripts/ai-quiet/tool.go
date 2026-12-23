package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	// errTool は、make を起動できないことを表します。
	errTool = xerrors.New("make を起動できません")
	// errBusy は、同じ worktree で同じ target が走っていることを表します。待たずに落とすのは、待った後のログが、
	// 呼び手が見たい実行のものか分からないため。
	errBusy = xerrors.New("同じ target が実行中です")
)

// runMake は、path の make を args で走らせ、標準出力と標準エラーを out へ書いて、終了コードを返します。シグナルで
// 終わったら 128 にシグナルの番号を足した値を返す（shell と同じ）。標準入力は /dev/null。
func runMake(path string, args []string, out io.Writer) (int, error) {
	cmd := exec.CommandContext(context.Background(), path, args...) //nolint:gosec // G204: path は呼び手の make の $(MAKE)、args は検査済みの target の名前と固定の option
	cmd.Stdout = out
	cmd.Stderr = out
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &exitErr) && exitErr.ProcessState != nil && exitErr.Exited():
		return exitErr.ExitCode(), nil
	case errors.As(err, &exitErr) && exitErr.ProcessState != nil:
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal()), nil
		}

		return 0, xerrors.Wrapf(errTool, "%s: %v", path, err)
	default:
		return 0, xerrors.Wrapf(errTool, "%s: %v", path, err)
	}
}

// lockFile は、path の排他のロックを待たずに取り、外す関数を返します。ロックはプロセスが終われば外れるので、落ちた
// 実行がロックを残さない。
func lockFile(path string) (func(), error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600) //nolint:gosec // G304: path は検査済みの target の名前から組んだ tmp/ai-locks の下
	if err != nil {
		return nil, xerrors.Wrapf(err, "ロック %s を開けません", path)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil { //nolint:gosec // G115: fd は小さい非負の値
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errBusy
		}

		return nil, xerrors.Wrapf(err, "ロック %s を取れません", path)
	}

	return func() { _ = f.Close() }, nil
}
