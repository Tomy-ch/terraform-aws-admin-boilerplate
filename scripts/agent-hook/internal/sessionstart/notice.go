// Package sessionstart は、エージェントのセッションの開始のときに知らせる、いまの checkout の状態の1行を作ります。
//
// 出すのは、worktree か main の checkout か、branch か detached か、base の線、base との前後の commit 数。base は
// 手元の `refs/remotes/origin/` の ref から、分岐の宣言（lib/branchdecl）でリリースの線と読めるもののうち版が最大の
// ものを選ぶ —— セッションの開始は毎回走るので network を使わない。だから base は「ローカル参照」と書き、最新とは
// 言わない。判らない欄は理由を書き、0 で埋めない。全体に1つの期限（noticeTimeout）を掛ける。
package sessionstart

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// noticeTimeout は、1行を作るまでの全体の上限。
const noticeTimeout = 3 * time.Second

var (
	// ErrRepo は、git のリポジトリとして読めないこと。
	ErrRepo = xerrors.New("git のリポジトリを読めません")
	// ErrHead は、detached の HEAD の commit を読めないこと。
	ErrHead = xerrors.New("HEAD を読めません")
	// ErrDecl は、分岐の宣言を読めないこと。
	ErrDecl = xerrors.New(branchdecl.File + " を読めません")
	// ErrRefs は、origin の ref を読めないこと。
	ErrRefs = xerrors.New("origin の ref を読めません")
	// ErrNoReleaseRef は、手元にリリースの線の ref が無いこと。
	ErrNoReleaseRef = xerrors.New("手元にリリースの線の ref がありません")
	// ErrShallow は、浅い履歴で、分岐点まで辿れるとは限らないこと。
	ErrShallow = xerrors.New("浅い履歴")
	// ErrCount は、前後の commit 数を読めないこと。
	ErrCount = xerrors.New("git rev-list を読めません")
)

// gitFunc は、dir で git を args で起動し、標準出力を返します。
type gitFunc func(ctx context.Context, dir string, args ...string) (string, error)

// state は、1回の rev-parse で読む checkout の状態。
type state struct {
	gitDir, commonDir, top, head string
	shallow                      bool
}

// Notice は、dir の checkout について1行を返します。
func Notice(ctx context.Context, dir string) string {
	ctx, cancel := context.WithTimeout(ctx, noticeTimeout)
	defer cancel()
	env, err := isolatedEnv(ctx, gitenv.Env)
	if err != nil {
		return "checkout=不明（" + err.Error() + "）"
	}

	return notice(ctx, dir, func(ctx context.Context, dir string, args ...string) (string, error) {
		return runGit(ctx, dir, env, args...)
	})
}

func notice(ctx context.Context, dir string, git gitFunc) string {
	st, err := readState(ctx, dir, git)
	if err != nil {
		return "checkout=不明（" + err.Error() + "）"
	}
	fields := []string{checkoutField(st), branchField(ctx, dir, st, git)}

	base, err := baseLine(ctx, dir, st.top, git)
	if err != nil {
		return strings.Join(append(fields, "base=不明（"+err.Error()+"）"), " ")
	}
	fields = append(fields, "base=origin/"+base+"（ローカル参照）")

	ahead, behind, err := counts(ctx, dir, base, st.shallow, git)
	if err != nil {
		return strings.Join(append(fields, "差=不明（"+err.Error()+"）"), " ")
	}

	return strings.Join(append(fields, "進み="+ahead, "遅れ="+behind), " ")
}

// readState は、git-dir・common-dir・toplevel・浅い履歴か・HEAD の短い名前を1回の rev-parse で読みます。
// パスは空白を含みうるので、行で分ける。
func readState(ctx context.Context, dir string, git gitFunc) (state, error) {
	out, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-toplevel",
		"--is-shallow-repository", "--abbrev-ref", "HEAD")
	if err != nil {
		return state{}, ErrRepo
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 5 || (lines[3] != "true" && lines[3] != "false") || lines[4] == "" {
		return state{}, ErrRepo
	}

	return state{gitDir: lines[0], commonDir: lines[1], top: lines[2], shallow: lines[3] == "true", head: lines[4]}, nil
}

// checkoutField は、linked worktree か main の checkout かを返します。
func checkoutField(st state) string {
	if filepath.Clean(st.gitDir) == filepath.Clean(st.commonDir) {
		return "checkout=main"
	}

	return "checkout=worktree"
}

// branchField は、HEAD の branch か detached かを返します。--abbrev-ref は detached の HEAD を "HEAD" と答える。
func branchField(ctx context.Context, dir string, st state, git gitFunc) string {
	if st.head != "HEAD" {
		return "branch=" + st.head
	}
	sha, err := git(ctx, dir, "rev-parse", "--short", "HEAD")
	if err != nil || strings.TrimSpace(sha) == "" {
		return "detached=不明（" + ErrHead.Error() + "）"
	}

	return "detached=" + strings.TrimSpace(sha)
}

// baseLine は、手元の origin の ref から、リリースの線のうち版が最大の名前を返します。
func baseLine(ctx context.Context, dir, top string, git gitFunc) (string, error) {
	decl, err := branchdecl.Read(filepath.Join(top, branchdecl.File))
	if err != nil {
		return "", ErrDecl
	}
	refs, err := git(ctx, dir, "for-each-ref", "--format=%(refname)", "refs/remotes/origin/")
	if err != nil {
		return "", ErrRefs
	}
	best, found := "", false
	var bestV branchdecl.Version
	for _, ref := range strings.Split(refs, "\n") {
		name, ok := strings.CutPrefix(ref, "refs/remotes/origin/")
		if !ok {
			continue
		}
		role, v, ok := decl.ParseLine(name)
		if !ok || role != branchdecl.RoleRelease {
			continue
		}
		if !found || bestV.Less(v) {
			best, bestV, found = name, v, true
		}
	}
	if !found {
		return "", ErrNoReleaseRef
	}

	return best, nil
}

var countRe = regexp.MustCompile(`^(\d+)\t(\d+)\n?$`)

// counts は、HEAD と base の前後の commit 数を返します。浅い履歴では分岐点の外を数えうるので返さない。
func counts(ctx context.Context, dir, base string, shallow bool, git gitFunc) (string, string, error) {
	if shallow {
		return "", "", ErrShallow
	}
	out, err := git(ctx, dir, "rev-list", "--left-right", "--count", "HEAD...refs/remotes/origin/"+base)
	m := countRe.FindStringSubmatch(out)
	if err != nil || m == nil {
		return "", "", ErrCount
	}

	return m[1], m[2], nil
}

// isolatedEnv は、hook が渡す GIT_DIR・GIT_INDEX_FILE を外した env を、ctx の期限の内で返します。gitenv.Env は
// git を期限なしで起動するので、待つ側で期限を掛ける。
func isolatedEnv(ctx context.Context, envFn func([]string) ([]string, error)) ([]string, error) {
	type result struct {
		env []string
		err error
	}
	ch := make(chan result, 1)
	go func() {
		env, err := envFn(os.Environ())
		ch <- result{env, err}
	}()
	select {
	case r := <-ch:
		return r.env, r.err
	case <-ctx.Done():
		return nil, xerrors.Wrapf(ctx.Err(), "git の env を作れません")
	}
}

// runGit は gitFunc の実物です。
func runGit(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...) //nolint:gosec // G204: args はこのパッケージが組む固定の照会と、宣言から読んだ線の名前
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.Output()
	if err != nil {
		return "", xerrors.Wrapf(err, "git %s", strings.Join(args, " "))
	}

	return string(out), nil
}
