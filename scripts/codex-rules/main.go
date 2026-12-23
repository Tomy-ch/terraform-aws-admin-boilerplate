// Package main は、Codex CLI が走らせてはならない make target を、make target の宣言から
// `.codex/rules/make-targets.rules` へ生成・検証するツール。
//
//	apply   宣言から rules を生成して書く
//	check   書かれた rules が生成し直したものと同じかを検査する（書き換えなし）
//
// **正本は make target の宣言である。** `Makefile` から `include` を辿った各ファイルの
// `.PHONY: <name> ## <説明>` の行で、読み方は scripts/lib/makedecl が持つ。rules を手で書くと、
// target が足されたときに禁止が黙って欠ける。
//
// Codex の prefix_rule は argv の先頭の字句と完全一致で比べる。`make PROFILE=x <target>`・
// `make -C <dir> <target>`・2つ目以降に置いた target は当たらない。rules は誤って走らせることへの
// 歯止めであり、資格情報を持たせないことに代わる境界ではない。
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/atomicwrite"
	"terraform-aws-boilerplate/scripts/lib/makedecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	rulesFile = ".codex/rules/make-targets.rules"
	filePerm  = 0o644
	dirPerm   = 0o755
)

var (
	errUsage = xerrors.New("usage: codex-rules <apply|check>")
	errDrift = xerrors.New("Codex の rules が make target の宣言からずれています")
)

func main() {
	log.SetFlags(0)

	if err := run(os.Args[1:], ".", os.Stdout); err != nil {
		log.Fatalf("%v", err)
	}
}

func run(args []string, root string, out io.Writer) error {
	if len(args) != 1 || (args[0] != "apply" && args[0] != "check") {
		return errUsage
	}

	stmts, err := makedecl.Read(root)
	if err != nil {
		return err
	}
	info, err := agentrules.ReadMake(stmts)
	if err != nil {
		return err
	}
	forbidden, err := agentrules.ForbiddenTargets(info)
	if err != nil {
		return err
	}
	want := agentrules.RenderMakeTargets(forbidden, info.Prefix)
	path := filepath.Join(root, rulesFile)

	if args[0] == "check" {
		got, err := os.ReadFile(filepath.Clean(path))
		if err != nil && !os.IsNotExist(err) {
			return xerrors.Wrap(err, rulesFile)
		}
		if string(got) != want {
			return xerrors.Wrap(errDrift, rulesFile+" を make codex-rules-apply で生成し直してください")
		}
		fmt.Fprintf(out, "✅ codex-rules: %s が宣言 %d 件のうち禁止 %d 件と一致しています\n", rulesFile, info.TargetCount(), len(forbidden))

		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return xerrors.Wrap(err, filepath.Dir(rulesFile))
	}
	if err := atomicwrite.Apply(map[string]string{path: want}, filePerm); err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ codex-rules: 宣言 %d 件のうち禁止 %d 件を %s へ書きました\n", info.TargetCount(), len(forbidden), rulesFile)

	return nil
}
