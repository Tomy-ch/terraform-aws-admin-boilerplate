// Package sessionstart は、エージェントのセッションの開始のときに知らせる、いまの checkout の状態の1行を作ります。
//
// 出すのは、worktree か main の checkout か、branch か detached か、base の線、base との前後の commit 数。base は
// 手元の `refs/remotes/origin/` の ref から、分岐の宣言（lib/branchdecl）でリリースの線と読めるもののうち版が最大の
// ものを選ぶ —— セッションの開始は毎回走るので network を使わない。だから base は「ローカル参照」と書き、最新とは
// 言わない。判らない欄は理由を書き、0 で埋めない。全体に1つの期限（noticeTimeout）を掛ける。
package sessionstart

import (
	"context"
	"errors"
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
	// ErrTimeout は、期限の内に読み終えなかったこと。
	ErrTimeout = xerrors.New("期限の内に読めません")
	// ErrCanceled は、呼び手が読み終える前に取り消したこと。
	ErrCanceled = xerrors.New("呼び手が取り消しました")
	// ErrBranch は、HEAD が branch を指すかを読めないこと。
	ErrBranch = xerrors.New("HEAD の branch を読めません")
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
	gitDir, commonDir, top string
	shallow                bool
}

// Notice は、dir の checkout について1行を返します。
func Notice(ctx context.Context, dir string) string {
	return noticeWithin(ctx, dir, noticeTimeout, gitenv.EnvContext)
}

// envFunc は、hook が渡す GIT_DIR・GIT_INDEX_FILE を外した env を、ctx の期限の内で返します。
type envFunc func(ctx context.Context, environ []string) ([]string, error)

// noticeWithin は、全体の期限を timeout にした Notice です。env の照会もその期限の内に置く。
func noticeWithin(ctx context.Context, dir string, timeout time.Duration, envFn envFunc) string {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	env, err := envFn(ctx, os.Environ())
	if err != nil {
		return "checkout=不明（" + reason(ctx, err).Error() + "）"
	}

	return notice(ctx, dir, func(ctx context.Context, dir string, args ...string) (string, error) {
		return runGit(ctx, dir, env, args...)
	})
}

func notice(ctx context.Context, dir string, git gitFunc) string {
	st, err := readState(ctx, dir, git)
	if err != nil {
		return "checkout=不明（" + reason(ctx, err).Error() + "）"
	}
	fields := []string{checkoutField(st), branchField(ctx, dir, git)}

	base, err := baseLine(ctx, dir, st.top, git)
	if err != nil {
		return strings.Join(append(fields, "base=不明（"+reason(ctx, err).Error()+"）"), " ")
	}
	fields = append(fields, "base=origin/"+base+"（ローカル参照）")

	ahead, behind, err := counts(ctx, dir, base, st.shallow, git)
	if err != nil {
		return strings.Join(append(fields, "差=不明（"+reason(ctx, err).Error()+"）"), " ")
	}

	return strings.Join(append(fields, "進み="+ahead, "遅れ="+behind), " ") + mainBehind(st, base, behind)
}

// mainBehind は、main の checkout が base より遅れているときに、その意味を言う1文を返します。遅れていなければ空。本体から
// 起動した窓の hook の binary はこの checkout の source から作るので、build し直しても遅れた source の規則のままである。
func mainBehind(st state, base, behind string) string {
	if checkoutField(st) != "checkout=main" || behind == "0" {
		return ""
	}

	return "\n本体の checkout が origin/" + base + " より " + behind + " commit 遅れています。この checkout から起動した窓の hook は、遅れた source の規則で判定します。本体を進めるのは所有者です。"
}

// reason は、ctx の期限が切れていれば ErrTimeout を、取り消されていれば ErrCanceled を、どちらでもなければ err を
// 返します。期限切れを、読めない理由と取り違えて書かないため。
func reason(ctx context.Context, err error) error {
	switch cerr := ctx.Err(); {
	case errors.Is(cerr, context.DeadlineExceeded):
		return ErrTimeout
	case cerr != nil:
		return ErrCanceled
	}

	return err
}

// readState は、git-dir・common-dir・toplevel・浅い履歴かを1回の rev-parse で読みます。HEAD を引数に取ると最初の
// commit の前の branch で落ちるので、ここでは読まない。パスは空白を含みうるので、行で分ける。
func readState(ctx context.Context, dir string, git gitFunc) (state, error) {
	out, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-toplevel",
		"--is-shallow-repository")
	if err != nil {
		return state{}, ErrRepo
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != 4 || (lines[3] != "true" && lines[3] != "false") {
		return state{}, ErrRepo
	}

	return state{gitDir: lines[0], commonDir: lines[1], top: lines[2], shallow: lines[3] == "true"}, nil
}

// checkoutField は、linked worktree か main の checkout かを返します。
func checkoutField(st state) string {
	if filepath.Clean(st.gitDir) == filepath.Clean(st.commonDir) {
		return "checkout=main"
	}

	return "checkout=worktree"
}

// branchField は、HEAD の branch か detached かを返します。symbolic-ref は HEAD が branch を指さないときだけ
// 終了コード 1 を返すので、それ以外の失敗（期限切れなど）を detached と読まない。
func branchField(ctx context.Context, dir string, git gitFunc) string {
	out, err := git(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err == nil && strings.TrimSpace(out) != "" {
		return "branch=" + strings.TrimSpace(out)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return "branch=不明（" + reason(ctx, ErrBranch).Error() + "）"
	}
	sha, err := git(ctx, dir, "rev-parse", "--short", "HEAD")
	if err != nil || strings.TrimSpace(sha) == "" {
		return "detached=不明（" + reason(ctx, ErrHead).Error() + "）"
	}

	return "detached=" + strings.TrimSpace(sha)
}

// baseLine は、手元の origin の ref から、リリースの線のうち版が最大の名前を返します。
func baseLine(ctx context.Context, dir, top string, git gitFunc) (string, error) {
	decl, err := readDecl(ctx, filepath.Join(top, branchdecl.File), branchdecl.Read)
	if err != nil {
		return "", err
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

// readDecl は、分岐の宣言を ctx の期限の内で読みます。通常のファイルでなければ読まない。read は同じパスを開き直す
// ので、確かめた後に FIFO へ置き換わっても戻れるよう、待つ側で期限を掛ける。
func readDecl(ctx context.Context, p string, read func(string) (branchdecl.Branches, error)) (branchdecl.Branches, error) {
	if info, err := os.Lstat(p); err != nil || !info.Mode().IsRegular() {
		return branchdecl.Branches{}, ErrDecl
	}
	type result struct {
		decl branchdecl.Branches
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		d, err := read(p)
		ch <- result{d, err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			return branchdecl.Branches{}, ErrDecl
		}

		return r.decl, nil
	case <-ctx.Done():
		return branchdecl.Branches{}, reason(ctx, ErrDecl)
	}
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

// runGit は gitFunc の実物です。
func runGit(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...) //nolint:gosec // G204: args はこのパッケージが組む固定の照会と、宣言から読んだ線の名前
	cmd.Dir = dir
	cmd.Env = env
	// ctx で git を止めても、出力を継いだ子孫がパイプを開いたままなら Output は待ち続ける。
	cmd.WaitDelay = 200 * time.Millisecond
	out, err := cmd.Output()
	if err != nil {
		return "", xerrors.Wrapf(err, "git %s", strings.Join(args, " "))
	}

	return string(out), nil
}
