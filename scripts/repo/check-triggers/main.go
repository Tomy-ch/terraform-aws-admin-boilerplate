// Package main は、検査の宣言（.github/settings/checks.json）と分岐の宣言（.github/settings/branches.json）から、各検査の
// workflow の起動条件を書き換え、照合するツール。生成の規則と印は scripts/lib/checktriggers が持つ。
//
//	apply  各 workflow の印の間を書き換える。印が無ければ on: の直後に置く
//	check  各 workflow の印の間が生成したものと一致し、宣言と GitHub の paths の判定が追跡しているファイルで一致することを確かめる
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"scripts/lib/atomicwrite"
	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/checktriggers"
	"scripts/lib/xerrors"
)

const (
	toolName     = "check-triggers"
	workflowsDir = ".github/workflows"
	filePerm     = 0o644
	readFailed   = "%s を読めません"
)

var (
	errUsage = xerrors.New("usage: check-triggers <apply|check>")
	errDrift = xerrors.New("workflow の起動条件が宣言から生成したものとずれています（make check-triggers-apply）")
	errPaths = xerrors.New("宣言の path と GitHub の paths の判定が食い違います")
	errFiles = xerrors.New("追跡しているファイルを読めません")
)

// listFunc は、root の木の追跡しているファイルを返す。
type listFunc func(root string) ([]string, error)

// convertFunc は、宣言の path の並びを GitHub の paths の並びへ写す。
type convertFunc func(decl []string) ([]string, error)

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:], ".", gitLsFiles, os.Stdout); err != nil {
		log.Fatalf("❌ %s: %v", toolName, err)
	}
}

func gitLsFiles(root string) ([]string, error) {
	cmd := exec.CommandContext(context.Background(), "git", "ls-files", "-z")
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, xerrors.Wrapf(errFiles, "git ls-files: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	files := strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 })
	if len(files) == 0 {
		return nil, xerrors.Wrap(errFiles, "追跡しているファイルがありません")
	}
	return files, nil
}

func run(args []string, root string, list listFunc, out io.Writer) error {
	if len(args) != 1 || (args[0] != "apply" && args[0] != "check") {
		return errUsage
	}
	fsys := os.DirFS(root)
	raw, err := fs.ReadFile(fsys, checksdecl.File)
	if err != nil {
		return xerrors.Wrap(err, "検査の宣言を読めません")
	}
	d, err := checksdecl.Parse(raw)
	if err != nil {
		return xerrors.Wrapf(err, "%s", checksdecl.File)
	}
	b, err := branchdecl.Read(filepath.Join(root, branchdecl.File))
	if err != nil {
		return xerrors.Wrapf(err, "%s", branchdecl.File)
	}
	want, err := checktriggers.Render(d, b, checktriggers.Events())
	if err != nil {
		return err
	}
	if args[0] == "check" {
		started, err := startedChecks(d, b)
		if err != nil {
			return err
		}
		return check(fsys, root, started, want, checktriggers.GitHubPaths, list, out)
	}
	return apply(fsys, root, want, out)
}

// apply は、すべての workflow を読み切って作り終えてから、まとめて書きます。
func apply(fsys fs.FS, root string, want map[string]checktriggers.Regions, out io.Writer) error {
	changes := map[string]string{}
	for _, file := range slices.Sorted(maps.Keys(want)) {
		src, err := fs.ReadFile(fsys, path.Join(workflowsDir, file))
		if err != nil {
			return xerrors.Wrapf(err, readFailed, file)
		}
		next, err := checktriggers.Replace(src, want[file])
		if err != nil {
			return xerrors.Wrapf(err, "%s", file)
		}
		if !bytes.Equal(next, src) {
			changes[filepath.Join(root, workflowsDir, file)] = string(next)
		}
	}
	if err := atomicwrite.Apply(changes, filePerm); err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ %s: workflow %d 件を確かめ、%d 件を書き換えました\n", toolName, len(want), len(changes))
	return nil
}

// check は、ずれた workflow をすべて out へ書いてから誤りを返します。
func check(fsys fs.FS, root string, d checksdecl.Decl, want map[string]checktriggers.Regions, convert convertFunc, list listFunc, out io.Writer) error {
	drift := 0
	for _, file := range slices.Sorted(maps.Keys(want)) {
		src, err := fs.ReadFile(fsys, path.Join(workflowsDir, file))
		if err != nil {
			return xerrors.Wrapf(err, readFailed, file)
		}
		got, err := checktriggers.Extract(src)
		switch {
		case err != nil:
			fmt.Fprintf(out, "%s/%s: %v\n", workflowsDir, file, err)
			drift++
		case got != want[file]:
			fmt.Fprintf(out, "%s/%s: 印の間が生成したものと違います\n", workflowsDir, file)
			drift++
		}
	}
	stale, err := staleRegions(fsys, want)
	if err != nil {
		return err
	}
	for _, file := range stale {
		fmt.Fprintf(out, "%s/%s: 宣言から起動しない workflow に印が残っています\n", workflowsDir, file)
	}
	drift += len(stale)
	files, err := list(root)
	if err != nil {
		return err
	}
	if err := checkPaths(d, convert, files, out); err != nil {
		return err
	}
	if drift > 0 {
		return xerrors.Wrapf(errDrift, "%d 件", drift)
	}
	fmt.Fprintf(out, "✅ %s: workflow %d 件の起動条件が宣言と一致し、ファイル %d 件で paths の判定が一致しました\n", toolName, len(want), len(files))
	return nil
}

func staleRegions(fsys fs.FS, want map[string]checktriggers.Regions) ([]string, error) {
	paths, err := fs.Glob(fsys, path.Join(workflowsDir, "*.y*ml"))
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", workflowsDir)
	}
	var out []string
	for _, p := range paths {
		file := path.Base(p)
		if _, ok := want[file]; ok {
			continue
		}
		src, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, xerrors.Wrapf(err, readFailed, file)
		}
		if checktriggers.HasMarker(src) {
			out = append(out, file)
		}
	}
	return out, nil
}

// startedChecks は、宣言 d の検査を、線宛の Pull Request で起動するものだけに絞ります。
func startedChecks(d checksdecl.Decl, b branchdecl.Branches) (checksdecl.Decl, error) {
	var out checksdecl.Decl
	for _, c := range d.Checks {
		ok, err := checktriggers.StartsOnPullRequest(c, b)
		if err != nil {
			return checksdecl.Decl{}, xerrors.Wrapf(err, "%s", c.Name)
		}
		if ok {
			out.Checks = append(out.Checks, c)
		}
	}
	return out, nil
}

// checkPaths は、検査ごとに、宣言の path と、convert が写した GitHub の paths の判定が files で一致することを確かめ、食い違いを
// すべて out へ書いてから誤りを返します。
func checkPaths(d checksdecl.Decl, convert convertFunc, files []string, out io.Writer) error {
	n := 0
	for _, c := range d.Checks {
		if len(c.Paths) == 0 {
			continue
		}
		paths, err := convert(c.Paths)
		if err != nil {
			return xerrors.Wrapf(err, "%s", c.Name)
		}
		bad := checktriggers.Mismatches(c.Paths, paths, files)
		for _, f := range bad {
			fmt.Fprintf(out, "%s: %s の判定が食い違います\n", c.Name, f)
		}
		n += len(bad)
	}
	if n > 0 {
		return xerrors.Wrapf(errPaths, "%d 件", n)
	}
	return nil
}
