package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// gitTimeout は、staged のファイルの一覧を取る git の上限。
const gitTimeout = 30 * time.Second

var (
	errCheckUndeclared = xerrors.New("❌ 任せる先の検査が .github/settings/checks.json にありません。CI に任せずに止めます")
	errWorkflowMissing = xerrors.New("❌ 任せる先の workflow がありません。CI に任せずに止めます")
)

// ciCovers は、PR の CI の検査 ciName が、files のどれかの変更で走るかを返し、その workflow のファイル名も返します。
// 走るかは gate（ci-gate）と同じ checksdecl の paths の照合で決める。base の役割と plan_env は見ない ——
// gate 越しにする検査はどちらも持たない。宣言に検査が無いか、workflow のファイルが無ければ誤りにする。
func ciCovers(root, ciName string, files []string) (bool, string, error) {
	raw, err := readRegular(root, checksdecl.File, maxDecl)
	if err != nil {
		return false, "", err
	}

	decl, err := checksdecl.Parse(raw)
	if err != nil {
		return false, "", err
	}

	for _, c := range decl.Checks {
		if c.Name != ciName {
			continue
		}

		wf := filepath.Join(".github", "workflows", c.Workflow)

		info, err := lstatUnder(root, wf)
		if err != nil {
			return false, "", xerrors.Wrap(xerrors.Wrap(errWorkflowMissing, wf), err.Error())
		}

		if !info.Mode().IsRegular() {
			return false, "", xerrors.Wrap(errWorkflowMissing, wf+" は通常のファイルではありません")
		}

		if len(c.Paths) == 0 {
			return true, c.Workflow, nil
		}

		for _, f := range files {
			for _, p := range c.Paths {
				if checksdecl.MatchGlob(p, f) {
					return true, c.Workflow, nil
				}
			}
		}

		return false, c.Workflow, nil
	}

	return false, "", xerrors.Wrap(errCheckUndeclared, ciName)
}

// stagedFiles は、root で commit しようとしているファイル（index と HEAD の差）の一覧を返します。改名は元と先の両方を
// 返す（CI の差分と同じ --no-renames。元の位置の宣言が消えたことを見落とさない）。hook が渡す
// GIT_INDEX_FILE を使うので、env は切り離さない（`git commit <path>` の一時の index を読むため）。
func stagedFiles(root string) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "diff", "--cached", "--name-only", "--no-renames", "-z")
	cmd.Dir = root

	out, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrap(err, "git diff --cached")
	}

	var files []string

	for _, f := range bytes.Split(out, []byte{0}) {
		if len(f) > 0 {
			files = append(files, string(f))
		}
	}

	return files, nil
}

// lstatUnder は、root を開いた [os.Root] の中で name を Lstat します。symlink は辿らない。
func lstatUnder(root, name string) (os.FileInfo, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, xerrors.Wrap(err, root)
	}
	defer func() { _ = r.Close() }()

	return r.Lstat(name)
}
