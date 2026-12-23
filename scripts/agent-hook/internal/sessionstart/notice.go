// Package sessionstart は、エージェントのセッションの開始のときに知らせる、いまの checkout の状態の1行を作ります。
//
// 出すのは、worktree か main の checkout か、branch か detached か、base の線、base との前後の commit 数。base は
// 手元の `refs/remotes/origin/` の ref から、分岐の宣言（lib/branchdecl）でリリースの線と読めるもののうち版が最大の
// ものを選ぶ —— セッションの開始は毎回走るので network を使わない。だから base は「ローカル参照」と書き、最新とは
// 言わない。判らない欄は理由を書き、0 で埋めない。
package sessionstart

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// gitTimeout は、git の1回の照会の上限。
const gitTimeout = 3 * time.Second

// gitFunc は、dir で git を args で起動し、標準出力を返します。
type gitFunc func(ctx context.Context, dir string, args ...string) (string, error)

// Notice は、dir の checkout について1行を返します。
func Notice(ctx context.Context, dir string) string {
	return notice(ctx, dir, runGit)
}

func notice(ctx context.Context, dir string, git gitFunc) string {
	fields := []string{checkout(ctx, dir, git), branch(ctx, dir, git)}

	base, err := baseLine(ctx, dir, git)
	if err != nil {
		return strings.Join(append(fields, "base=不明（"+err.Error()+"）"), " ")
	}
	fields = append(fields, "base=origin/"+base+"（ローカル参照）")

	out, err := git(ctx, dir, "rev-list", "--left-right", "--count", "HEAD...refs/remotes/origin/"+base)
	parts := strings.Fields(out)
	if err != nil || len(parts) != 2 {
		return strings.Join(append(fields, "差=不明（git rev-list を読めません）"), " ")
	}

	return strings.Join(append(fields, "進み="+parts[0], "遅れ="+parts[1]), " ")
}

// checkout は、dir が linked worktree か main の checkout かを返します。
func checkout(ctx context.Context, dir string, git gitFunc) string {
	out, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	lines := strings.Fields(out)
	if err != nil || len(lines) != 2 {
		return "checkout=不明（git のリポジトリを読めません）"
	}
	if filepath.Clean(lines[0]) == filepath.Clean(lines[1]) {
		return "checkout=main"
	}

	return "checkout=worktree"
}

// branch は、HEAD の branch か detached かを返します。
func branch(ctx context.Context, dir string, git gitFunc) string {
	out, err := git(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err == nil && strings.TrimSpace(out) != "" {
		return "branch=" + strings.TrimSpace(out)
	}
	sha, err := git(ctx, dir, "rev-parse", "--short", "HEAD")
	if err != nil || strings.TrimSpace(sha) == "" {
		return "branch=不明（HEAD を読めません）"
	}

	return "detached=" + strings.TrimSpace(sha)
}

// baseLine は、手元の origin の ref から、リリースの線のうち版が最大の名前を返します。
func baseLine(ctx context.Context, dir string, git gitFunc) (string, error) {
	top, err := git(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", xerrors.New("git のリポジトリを読めません")
	}
	decl, err := branchdecl.Read(filepath.Join(strings.TrimSpace(top), branchdecl.File))
	if err != nil {
		return "", xerrors.New(branchdecl.File + " を読めません")
	}
	refs, err := git(ctx, dir, "for-each-ref", "--format=%(refname)", "refs/remotes/origin/")
	if err != nil {
		return "", xerrors.New("origin の ref を読めません")
	}
	best, found := "", false
	var bestV branchdecl.Version
	for _, ref := range strings.Fields(refs) {
		name := strings.TrimPrefix(ref, "refs/remotes/origin/")
		role, v, ok := decl.ParseLine(name)
		if !ok || role != branchdecl.RoleRelease {
			continue
		}
		if !found || bestV.Less(v) {
			best, bestV, found = name, v, true
		}
	}
	if !found {
		return "", xerrors.New("手元にリリースの線の ref がありません")
	}

	return best, nil
}

// runGit は gitFunc の実物です。hook が渡す GIT_DIR・GIT_INDEX_FILE を外した env で、上限を付けて起動する。
func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	env, err := gitenv.Env(os.Environ())
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...) //nolint:gosec // G204: args はこのパッケージが組む固定の照会と、宣言から読んだ線の名前
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return "", xerrors.Wrapf(err, "git %s", strings.Join(args, " "))
	}

	return string(out), nil
}
