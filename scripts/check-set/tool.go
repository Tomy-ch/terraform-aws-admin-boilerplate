package main

import (
	"context"
	"errors"
	"os"
	"os/exec"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// errTool は、make を起動できない、またはシグナルで終わったことを表します。
var errTool = xerrors.New("make を起動できません")

// runMake は、path の make を args で走らせ、stdout と stderr をそのまま出して、終了コードを返します。環境は引き継ぐ
// （呼び手の make の MAKEFLAGS が、コマンドラインの変数を子の make へ渡す）。
func runMake(path string, args []string) (int, error) {
	cmd := exec.CommandContext(context.Background(), path, args...) //nolint:gosec // G204: path は呼び手の make の $(MAKE)、args は宣言の組の検査の名前と固定の option
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &exitErr) && exitErr.ProcessState != nil && exitErr.Exited():
		return exitErr.ExitCode(), nil
	default:
		return 0, xerrors.Wrapf(errTool, "%s: %v", path, err)
	}
}
