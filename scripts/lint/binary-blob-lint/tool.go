package main

import (
	"context"
	"os/exec"

	"scripts/lib/toolrun"
)

type toolFunc = toolrun.Func

const (
	stepResolve = "resolve"
	stepShallow = "shallow"
	stepCount   = "count"
	stepObjects = "objects"
	stepRead    = "read"
)

// command は toolFunc の実物です。引数は段ごとに固定で、rev と object の名前はどれも stdin で渡します。知らない段は
// 失敗するコマンドにします。
func command(ctx context.Context, dir string, env []string, step string, _ ...string) *exec.Cmd {
	var cmd *exec.Cmd
	switch step {
	case stepResolve:
		cmd = exec.CommandContext(ctx, "git", "-c", "core.hooksPath=/dev/null", "cat-file", "--batch-check=%(objectname) %(objecttype)")
	case stepShallow:
		cmd = exec.CommandContext(ctx, "git", "-c", "core.hooksPath=/dev/null", "rev-parse", "--is-shallow-repository")
	case stepCount:
		cmd = exec.CommandContext(ctx, "git", "-c", "core.hooksPath=/dev/null", "rev-list", "--count", "--stdin")
	case stepObjects:
		cmd = exec.CommandContext(ctx, "git", "-c", "core.hooksPath=/dev/null", "rev-list", "--objects", "--stdin")
	case stepRead:
		cmd = exec.CommandContext(ctx, "git", "-c", "core.hooksPath=/dev/null", "cat-file", "--batch=%(objectname) %(objecttype) %(objectsize)")
	default:
		cmd = exec.CommandContext(ctx, "false")
	}
	cmd.Dir = dir
	cmd.Env = env

	return cmd
}
