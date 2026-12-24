package main

import (
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/adrdoc"
	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// gateCheck は、検出を走らせる検査の、検査の宣言（checks.json）での名前です。gate はその paths に当たる変更でだけ
// 検査を呼ぶので、検出が読む入力はどれも paths に当たらなければならない（ADR-0603 決定17）。
const gateCheck = "infra-code-gate"

// icVars は、検出の入口（.makefiles/terraform/infra-code.mk）が、Conftest・hcl-input・hcl-tally・count と Rego のテストに
// 読ませるディレクトリを持つ変数です。
var icVars = []string{"IC_ROOTS", "IC_POLICY", "IC_FIXTURES"}

// icBaseVar は、検出の入口が IC_ROOTS を解く基点の変数です。icVars はリポジトリの直下から解くので、基点が `.` でなければ
// 読む場所を決められない。
const icBaseVar = "IC_BASE"

// runInputs は、検出の job が道具を入れるときに読む、版の宣言と action です。setup-mise は go を入れるとき go-modules を呼ぶ。
var runInputs = []string{"mise.lock", ".github/actions/setup-mise/", ".github/actions/go-modules/"}

type inputKind int

const (
	inputFile         inputKind = iota // target のファイル
	inputTree                          // target のディレクトリの下のどの深さのファイルも
	inputAnywhere                      // どこに置いた、名前が target で終わるどのファイルも
	inputAnywhereTree                  // どこに置いたディレクトリ target の下のどの深さのファイルも
)

// readInput は、検出が読む入力1つです。
type readInput struct {
	name   string
	kind   inputKind
	target string
}

// pathInput は、path p の入力を返します。末尾が `/` ならディレクトリで、その下のどの深さのファイルの変化も入力とする。
func pathInput(p string) readInput {
	if dir, ok := strings.CutSuffix(p, "/"); ok {
		return readInput{name: p, kind: inputTree, target: dir}
	}
	return readInput{name: p, kind: inputFile, target: p}
}

// trackedInputs は、count が `git ls-files` の全体から読むものです。どこに足した構成ファイルと `.terraform` の下の
// ファイルも、判定を変える。
func trackedInputs() []readInput {
	out := make([]readInput, 0, len(countedSuffixes)+1)
	for _, s := range countedSuffixes {
		out = append(out, readInput{name: "追跡している *" + s, kind: inputAnywhere, target: s})
	}
	return append(out, readInput{name: "追跡している .terraform/ の下", kind: inputAnywhereTree, target: ".terraform"})
}

// covered は、paths のどれかが入力 in を覆うかを返します。ディレクトリとどこにでも置けるものは、どの深さの、どの名前にも
// 当たると形で決まる glob（lib/checksdecl の Covers*）だけを覆いとする —— 見本の深さや名前にだけ当たる glob を通さない。
func covered(paths []string, in readInput) bool {
	switch in.kind {
	case inputFile:
		return slices.ContainsFunc(paths, func(g string) bool { return checksdecl.MatchGlob(g, in.target) })
	case inputTree:
		return slices.ContainsFunc(paths, func(g string) bool { return checksdecl.CoversTree(g, in.target) })
	case inputAnywhere:
		return in.target != "" && slices.ContainsFunc(paths, func(g string) bool { return checksdecl.CoversSuffix(g, in.target) })
	case inputAnywhereTree:
		return slices.ContainsFunc(paths, func(g string) bool { return checksdecl.CoversAnywhereTree(g, in.target) })
	}
	return false
}

// declInputs は、検出（make infra-code-gate）が読む入力を返します。code owner の対象（codeownerTargets と、道具と
// workflow から導いた derived）、読み込んだ make の定義、files に渡した宣言、workflow を探すディレクトリ、許可リストの
// 項目のソースの所在と ADR の置き場所、icVars のディレクトリ、count が追跡の全体から読むもの、runInputs を返す。
// icVars の変数が無いか字面で決まらないとき、icBaseVar が無いか `.` でないとき、どれかを target ごとに上書きするときは
// errMakeDefs にする —— 読む場所を
// 決められないまま覆いを確かめない。
func declInputs(repo string, d *declaration, defs *makeDefs, derived []string, files ...string) ([]readInput, error) {
	bases := defs.vars[icBaseVar]
	if len(bases) == 0 {
		return nil, xerrors.Wrapf(errMakeDefs, "検出が読む場所の基点の変数 %s がありません", icBaseVar)
	}
	for _, b := range bases {
		if strings.TrimSpace(b) != "." {
			return nil, xerrors.Wrapf(errMakeDefs, "検出が読む場所の基点の変数 %s の値 %q が . ではありません", icBaseVar, b)
		}
	}
	// target ごとの値は、その target と前提の recipe で全体の値を上書きする。読む場所は全体の値からしか決めない。
	watched := append([]string{icBaseVar}, icVars...)
	for _, t := range slices.Sorted(maps.Keys(defs.rules)) {
		for _, tv := range defs.rules[t].targetVars {
			m := assignLine.FindStringSubmatch(strings.TrimSpace(tv))
			if m != nil && slices.Contains(watched, m[1]) {
				return nil, xerrors.Wrapf(errMakeDefs, "target %s が検出が読む場所の変数 %s を target ごとに上書きします", t, m[1])
			}
		}
	}
	var out []readInput
	for _, p := range slices.Concat(codeownerTargets, derived, files, defs.files, runInputs, []string{gateWorkflowDir + "/"}) {
		out = append(out, pathInput(p))
	}
	for _, it := range d.Allowlist {
		if it.Owner != "repository" {
			continue
		}
		// 実在しないソースの所在と読めない ADR の identity は checkDeclaration が違反にする。
		if info, err := os.Stat(filepath.Join(repo, filepath.FromSlash(it.Source))); it.Source != "" && err == nil {
			p := path.Clean(it.Source)
			if info.IsDir() {
				p += "/"
			}
			out = append(out, pathInput(p))
		}
		if scope, _, ok := strings.Cut(it.ADR, "/"); ok && scope != "" {
			out = append(out, pathInput(filepath.ToSlash(adrdoc.Dir(scope))+"/"))
		}
	}
	for _, name := range icVars {
		values := defs.vars[name]
		if len(values) == 0 {
			return nil, xerrors.Wrapf(errMakeDefs, "検出が読む場所の変数 %s がありません", name)
		}
		for _, v := range values {
			fields := strings.Fields(v)
			if len(fields) == 0 || strings.Contains(v, "$") {
				return nil, xerrors.Wrapf(errMakeDefs, "検出が読む場所の変数 %s の値 %q が字面で決まりません", name, v)
			}
			for _, f := range fields {
				out = append(out, pathInput(path.Clean(f)+"/"))
			}
		}
	}
	return append(out, trackedInputs()...), nil
}

// coverageFindings は、検査の宣言 decl の検査 gateCheck の paths が、inputs のどの入力も覆うことを検査します。
// paths が空の検査は常に走るので覆う。検査が宣言に無ければ違反にする —— 覆いを確かめる相手が無い。
func coverageFindings(checksPath string, decl checksdecl.Decl, inputs []readInput) []lintreport.Finding {
	i := slices.IndexFunc(decl.Checks, func(c checksdecl.Check) bool { return c.Name == gateCheck })
	if i < 0 {
		return []lintreport.Finding{{File: checksPath, Line: 1, Message: fmt.Sprintf("検査 %s がありません。検出が読む入力の変化で検出が走ることを確かめられません（ADR-0603 決定17）", gateCheck)}}
	}
	paths := decl.Checks[i].Paths
	if len(paths) == 0 {
		return nil
	}
	var findings []lintreport.Finding
	seen := map[string]bool{}
	for _, in := range inputs {
		if seen[in.name] {
			continue
		}
		seen[in.name] = true
		if !covered(paths, in) {
			findings = append(findings, lintreport.Finding{File: checksPath, Line: 1, Message: fmt.Sprintf(
				"検出が読む %s の変化が、検査 %s の paths のどれにも、どの深さでも当たりません。その変更で gate が検出を呼びません（ADR-0603 決定17）", in.name, gateCheck)})
		}
	}
	return findings
}
