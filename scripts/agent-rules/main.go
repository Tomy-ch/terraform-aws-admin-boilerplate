// Package main は、AI エージェントに走らせない・確かめてから走らせる操作の宣言（scripts/lib/agentrules）と make target
// の宣言から、Codex CLI の rules（`.codex/rules/*.rules`）と hook（`.codex/hooks.json`）と Claude Code の設定
// （`.claude/settings.json`）を生成・検証するツール。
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
	dirPerm  = 0o750
)

var (
	errUsage = xerrors.New("usage: agent-rules <apply|check>")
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
	gen, err := generate(root)
	if err != nil {
		return err
	}
	rels := make([]string, 0, len(gen.Files))
	for rel := range gen.Files {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	extras, err := extraRules(root, gen.Files)
	if err != nil {
		return err
	}
	if args[0] == "check" {
		return check(root, gen, rels, extras, out)
	}

	return apply(root, gen, rels, extras, out)
}

// generate は、root の木の make の宣言と recipe、保護ブランチの宣言から、生成物を作ります。
func generate(root string) (agentrules.Output, error) {
	stmts, err := makedecl.Read(root)
	if err != nil {
		return agentrules.Output{}, err
	}
	recipes, err := makedecl.Recipes(root)
	if err != nil {
		return agentrules.Output{}, err
	}
	branches, err := branchdecl.Read(filepath.Join(root, branchdecl.File))
	if err != nil {
		return agentrules.Output{}, err
	}

	return agentrules.Generate(stmts, recipes, branches)
}

// check は、書かれた生成物 rels が gen と同じで、生成物でない rules（extras）が無いかを確かめます。ずれは errDrift。
func check(root string, gen agentrules.Output, rels, extras []string, out io.Writer) error {
	drifted := extras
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
		return xerrors.Wrap(errDrift, strings.Join(drifted, "、")+" を make agent-rules-apply で生成し直してください")
	}
	fmt.Fprintf(out, "✅ agent-rules: 生成物 %d 個が宣言どおりです（make target %d 件のうち禁止 %d 件）\n", len(rels), gen.Targets, gen.Forbidden)

	return nil
}

// apply は、生成物 rels を gen の中身で書き、生成物でない rules（extras）を消します。
func apply(root string, gen agentrules.Output, rels, extras []string, out io.Writer) error {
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
	for _, rel := range extras {
		if err := os.Remove(filepath.Join(root, rel)); err != nil {
			return xerrors.Wrap(err, rel)
		}
	}
	fmt.Fprintf(out, "✅ agent-rules: 生成物 %d 個を書きました（make target %d 件のうち禁止 %d 件）\n", len(rels), gen.Targets, gen.Forbidden)

	return nil
}

// rulesDir は、生成器だけが書く Codex の rules の置き場。
const rulesDir = ".codex/rules"

// extraRules は、rulesDir の直下の `*.rules` のうち、生成物でないものの path を返します。宣言から消えた rules が残ると、
// 古い禁止が効き続け、生成物だけを比べる検査はそれを見ない。
func extraRules(root string, files map[string]string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, rulesDir))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}

		return nil, xerrors.Wrap(err, rulesDir)
	}
	var out []string
	for _, e := range entries {
		rel := rulesDir + "/" + e.Name()
		if strings.HasSuffix(e.Name(), ".rules") && !e.IsDir() {
			if _, ok := files[rel]; !ok {
				out = append(out, rel)
			}
		}
	}

	return out, nil
}
