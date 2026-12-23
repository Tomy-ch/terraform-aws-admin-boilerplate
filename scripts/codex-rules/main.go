// Package main は、AI エージェントに走らせない・確かめてから走らせる操作の宣言（scripts/lib/agentrules）と make target
// の宣言から、Codex CLI の rules（`.codex/rules/*.rules`）と Claude Code の設定（`.claude/settings.json`）を生成・
// 検証するツール。
//
//	apply   宣言から生成物を作って書く
//	check   書かれた生成物が生成し直したものと同じかを検査する（書き換えなし。無い生成物もずれとして落とす）
//
// **正本は宣言である。** make target は `Makefile` から `include` を辿った各ファイルの `.PHONY: <name> ## <説明>` の
// 行で、読み方は scripts/lib/makedecl が持つ。保護ブランチは `.github/settings/branches.json`（scripts/lib/branchdecl）。
// 生成物を手で書くと、target が足されたときに禁止が黙って欠ける。
//
// Codex の prefix_rule は argv の先頭の字句と完全一致で比べる。`make PROFILE=x <target>`・
// `make -C <dir> <target>`・2つ目以降に置いた target は当たらない。rules と設定は誤って走らせることへの
// 歯止めであり、資格情報を持たせないことに代わる境界ではない。
package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/agentrules"
	"terraform-aws-boilerplate/scripts/lib/atomicwrite"
	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/makedecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	filePerm = 0o644
	dirPerm  = 0o755
)

var (
	errUsage = xerrors.New("usage: codex-rules <apply|check>")
	errDrift = xerrors.New("生成物が宣言からずれています")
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
	recipes, err := makedecl.Recipes(root)
	if err != nil {
		return err
	}
	branches, err := branchdecl.Read(filepath.Join(root, branchdecl.File))
	if err != nil {
		return err
	}
	gen, err := agentrules.Generate(stmts, recipes, branches)
	if err != nil {
		return err
	}
	rels := make([]string, 0, len(gen.Files))
	for rel := range gen.Files {
		rels = append(rels, rel)
	}
	sort.Strings(rels)

	if args[0] == "check" {
		var drifted []string
		for _, rel := range rels {
			got, err := os.ReadFile(filepath.Clean(filepath.Join(root, rel)))
			if err != nil && !os.IsNotExist(err) {
				return xerrors.Wrap(err, rel)
			}
			if string(got) != gen.Files[rel] {
				drifted = append(drifted, rel)
			}
		}
		if len(drifted) > 0 {
			return xerrors.Wrap(errDrift, strings.Join(drifted, "、")+" を make codex-rules-apply で生成し直してください")
		}
		fmt.Fprintf(out, "✅ codex-rules: 生成物 %d 個が宣言どおりです（make target %d 件のうち禁止 %d 件）\n", len(rels), gen.Targets, gen.Forbidden)

		return nil
	}

	writes := map[string]string{}
	for _, rel := range rels {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
			return xerrors.Wrap(err, filepath.Dir(rel))
		}
		writes[path] = gen.Files[rel]
	}
	if err := atomicwrite.Apply(writes, filePerm); err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ codex-rules: 生成物 %d 個を書きました（make target %d 件のうち禁止 %d 件）\n", len(rels), gen.Targets, gen.Forbidden)

	return nil
}
