package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"time"

	"scripts/lib/gitenv"
	"scripts/lib/xerrors"
)

const gitTimeout = 60 * time.Second

// noRenames は、rename を削除と追加に分ける git diff の flag。
const noRenames = "--no-renames"

var (
	// errGit は、git から差分か宣言を取れないことを表す。浅い clone で merge-base が無いときもここに来る。
	errGit       = xerrors.New("git から読めません")
	errDiffCount = xerrors.New("変更したファイルの件数が食い違います")
)

// gitReader は、ci-gate が git から読むもの。patch は範囲 rng の文脈の無い差分（[patchArgs]）を返す。
type gitReader struct {
	show      func(rev, path string) ([]byte, error)
	diff      func(args ...string) ([]byte, error)
	mergeBase func(a, b string) (string, error)
	patch     func(rng string) ([]byte, error)
	parents   func(rev string) ([]string, error)
}

func patchArgs(rng string) []string {
	return []string{"-c", "core.quotePath=false", "diff", noRenames, "-U0", "--no-color", "--no-ext-diff", "--no-textconv", "--full-index", "--src-prefix=a/", "--dst-prefix=b/", rng}
}

// hostGit は、dir のリポジトリを実物の git で読む gitReader を返す。
func hostGit(dir string) gitReader {
	return gitReader{
		show: func(rev, path string) ([]byte, error) { return git(dir, "show", rev+":"+path) },
		diff: func(args ...string) ([]byte, error) { return git(dir, append([]string{"diff"}, args...)...) },
		parents: func(rev string) ([]string, error) {
			out, err := git(dir, "rev-list", "--parents", "-n", "1", rev)
			if err != nil {
				return nil, err
			}
			fields := strings.Fields(string(out))
			if len(fields) == 0 {
				return nil, xerrors.Wrapf(errGit, "git rev-list --parents %s が何も返しません", rev)
			}
			return fields[1:], nil
		},
		mergeBase: func(a, b string) (string, error) {
			out, err := git(dir, "merge-base", a, b)
			return strings.TrimSpace(string(out)), err
		},
		patch: func(rng string) ([]byte, error) { return git(dir, patchArgs(rng)...) },
	}
}

func git(dir string, args ...string) ([]byte, error) {
	env, err := gitenv.Env(os.Environ())
	if err != nil {
		return nil, xerrors.Wrapf(errGit, "%v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // 引数はこの道具が組み立てる git の部分コマンド
	cmd.Env = env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrapf(errGit, "git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// changedFiles は、base と head の merge-base から head までに変わったファイルを返す（Pull Request の差分と同じ基点）。
// rename は削除と追加に分ける —— 新しい名前だけを見ると、検査の入力から外へ動かした変更でその検査が走らない。
func changedFiles(g gitReader, base, head string) ([]string, error) {
	rng := base + "..." + head
	names, err := g.diff(noRenames, "--name-only", "-z", rng)
	if err != nil {
		return nil, err
	}
	stat, err := g.diff(noRenames, "--numstat", "-z", rng)
	if err != nil {
		return nil, err
	}
	files := splitZ(names)
	if n := len(splitZ(stat)); n != len(files) {
		return nil, xerrors.Wrapf(errDiffCount, "--name-only %d 件 / --numstat %d 件", len(files), n)
	}
	return files, nil
}

func splitZ(b []byte) []string {
	var out []string
	for _, s := range strings.Split(string(b), "\x00") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}
