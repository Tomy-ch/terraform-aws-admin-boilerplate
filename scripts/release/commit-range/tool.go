package main

import (
	"context"
	"os/exec"

	"scripts/lib/toolrun"
)

type toolFunc = toolrun.Func

const (
	stepResolve  = "resolve"
	stepCount    = "count"
	stepCountAll = "count-all"
	stepShallow  = "shallow"
	stepObjects  = "objects"
	stepRead     = "read"
)

// noHooks は、git に hook を起動させない設定です。
const noHooks = "core.hooksPath=/dev/null"

// command は toolFunc の実物です。引数は段ごとに固定で、rev と object の名前はどれも stdin で渡します。知らない段は失敗する
// コマンドにします。
func command(ctx context.Context, dir string, env []string, step string, _ ...string) *exec.Cmd {
	var cmd *exec.Cmd
	switch step {
	case stepResolve:
		cmd = exec.CommandContext(ctx, "git", "-c", noHooks, "cat-file", "--batch-check=%(objectname) %(objecttype)")
	case stepCount:
		cmd = exec.CommandContext(ctx, "git", "-c", noHooks, "rev-list", "--count", "--no-merges", "--stdin")
	case stepCountAll:
		cmd = exec.CommandContext(ctx, "git", "-c", noHooks, "rev-list", "--count", "--stdin")
	case stepShallow:
		cmd = exec.CommandContext(ctx, "git", "-c", noHooks, "rev-parse", "--is-shallow-repository")
	case stepObjects:
		cmd = exec.CommandContext(ctx, "git", "-c", noHooks, "rev-list", "--objects", "--stdin")
	case stepRead:
		cmd = exec.CommandContext(ctx, "git", "-c", noHooks, "cat-file", "--batch=%(objectname) %(objecttype) %(objectsize)")
	default:
		cmd = exec.CommandContext(ctx, "false")
	}
	cmd.Dir = dir
	cmd.Env = env

	return cmd
}
