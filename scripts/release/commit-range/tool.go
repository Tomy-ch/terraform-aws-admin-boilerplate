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

const (
	// noHooks は、git に hook を起動させない設定です。
	noHooks = "core.hooksPath=/dev/null"
	// noReplace は、手元の置換 ref（refs/replace）で、履歴に残る object と別の中身を読ませないための option です。
	noReplace = "--no-replace-objects"

	revList   = "rev-list"
	fromStdin = "--stdin"
)

// command は toolFunc の実物です。引数は段ごとに固定で、rev と object の名前はどれも stdin で渡します。知らない段は失敗する
// コマンドにします。
func command(ctx context.Context, dir string, env []string, step string, _ ...string) *exec.Cmd {
	var cmd *exec.Cmd
	switch step {
	case stepResolve:
		cmd = exec.CommandContext(ctx, "git", "-c", noHooks, "cat-file", "--batch-check=%(objectname) %(objecttype)")
	case stepCount:
		cmd = exec.CommandContext(ctx, "git", "-c", noHooks, revList, "--count", "--no-merges", fromStdin)
	case stepCountAll:
		cmd = exec.CommandContext(ctx, "git", "-c", noHooks, noReplace, revList, "--count", fromStdin)
	case stepShallow:
		cmd = exec.CommandContext(ctx, "git", "-c", noHooks, "rev-parse", "--is-shallow-repository")
	case stepObjects:
		cmd = exec.CommandContext(ctx, "git", "-c", noHooks, noReplace, revList, "--objects", fromStdin)
	case stepRead:
		cmd = exec.CommandContext(ctx, "git", "-c", noHooks, noReplace, "cat-file", "--batch=%(objectname) %(objecttype) %(objectsize)")
	default:
		cmd = exec.CommandContext(ctx, "false")
	}
	cmd.Dir = dir
	cmd.Env = env

	return cmd
}
