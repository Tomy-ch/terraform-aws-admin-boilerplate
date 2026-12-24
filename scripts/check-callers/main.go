// Package main は、検査の宣言（.github/settings/checks.json）から、gate・線の検証・定期の検証の workflow の呼び出しの
// job と集める job の needs を書き換えるツール。生成の規則と印は scripts/lib/checkcallers が持ち、照合は
// required-check-lint が同じ規則で行う。
//
//	apply  3つの workflow の印の間を書き換える（ネットワークを使わない）
package main

import (
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path"
	"path/filepath"

	"terraform-aws-boilerplate/scripts/lib/atomicwrite"
	"terraform-aws-boilerplate/scripts/lib/checkcallers"
	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	toolName     = "check-callers"
	workflowsDir = ".github/workflows"
	filePerm     = 0o644
)

var errUsage = xerrors.New("usage: check-callers apply")

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:], ".", os.Stdout); err != nil {
		log.Fatalf("❌ %s: %v", toolName, err)
	}
}

// run は引数を解釈し、root の木の workflow を書き換えます。書き換えはすべて読み切って作り終えてから、まとめて行う。
func run(args []string, root string, out io.Writer) error {
	if len(args) != 1 || args[0] != "apply" {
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
	read := func(w string) ([]byte, error) { return fs.ReadFile(fsys, path.Join(workflowsDir, w)) }
	changes := map[string]string{}
	targets := 0
	for _, t := range checkcallers.Targets() {
		if !t.Applies(d) {
			continue
		}
		targets++
		src, err := fs.ReadFile(fsys, path.Join(workflowsDir, t.File))
		if err != nil {
			return xerrors.Wrapf(err, "%s を読めません", t.File)
		}
		r, err := checkcallers.Render(t, d, read)
		if err != nil {
			return err
		}
		next, err := t.Replace(src, r)
		if err != nil {
			return xerrors.Wrapf(err, "%s", t.File)
		}
		if string(next) != string(src) {
			changes[filepath.Join(root, workflowsDir, t.File)] = string(next)
		}
	}
	if err := atomicwrite.Apply(changes, filePerm); err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ %s: workflow %d 件を確かめ、%d 件を書き換えました\n", toolName, targets, len(changes))
	return nil
}
