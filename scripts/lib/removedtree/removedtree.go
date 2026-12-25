// Package removedtree は、取り除く区分をすべて取り除いた後の木で走らせる線の検証の検査を決める。呼び手の workflow
// （[Workflow]）の job と、それを照らす検査と生成器は、ここを通す。
//
// 走らせる検査は、線の検証の検査（[checksdecl.Decl.TreeCheckDecls]）から [Excluded] を引いたもの。除外は
// 理由を持つ閉じた一覧で、線の検証の検査に無い名前を持てば誤りにする。検査を足したら、呼び手が追随するか、
// 除外に理由を書くかのどちらかになる。
package removedtree

import (
	"slices"

	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

const (
	// Check は、取り除いた後の木で線の検証の検査を走らせる検査の名前。
	Check = "removed-tree-verify"
	// Workflow は、その呼び手の workflow のファイル名。
	Workflow = "removed-tree-verify.yaml"
	// Input は、各検査の reusable workflow が持つ、取り除いた後の木で走らせるかの入力の名前。
	Input = "remove_samples"
)

// byRemovedIaCScan は、取り除いた後の木で IaC の走査の4つを既に持つ job を名指す理由。
const byRemovedIaCScan = "sample-remove-scan の removed-iac-scan が取り除いた後の木で持つ"

// Excluded は、取り除いた後の木で呼ばない線の検証の検査と、その理由。
var Excluded = map[string]string{
	"sample-remove-check": "取り除く道具の検査で、取り除いた後の木には無い",
	"sample-remove-scan":  "取り除いた後の木の lint と IaC の走査（removed-tf-lint・removed-iac-scan）を走らせる検査そのもの",
	"sample-remove-tree":  "取り除いた後の木で terraform validate・terraform test・Policy を走らせる検査そのもの",
	Check:                 "この検査そのもの",
	"terraform-gates":     "取り除いた後の木の fmt は sample-remove-check が、静的検査は sample-remove-scan の removed-tf-lint が、validate・test・Policy は sample-remove-tree が持つ。moved-detect は、取り除きが moved を伴わずに宣言を消すので、取り除いた後の木では落ちるのが正しい",
	"infra-code-gate":     "sample-remove-scan の removed-tf-lint が取り除いた後の木で持つ",
	"checkov":             byRemovedIaCScan,
	"kics":                byRemovedIaCScan,
	"semgrep":             byRemovedIaCScan,
	"trivy-config":        byRemovedIaCScan,
	"zizmor":              "結果を SARIF で既定ブランチの code scanning へ送る。取り除いた後の木の結果は送れず、送る workflow を木の検査から呼ぶことを required-check-lint が拒む",
}

// ErrStaleExclusion は、除外が線の検証の検査に無い名前を持つこと。
var ErrStaleExclusion = xerrors.New("❌ 取り除いた後の木の除外が、線の検証の検査に無い名前を持ちます")

// Checks は、取り除いた後の木で走らせる検査の宣言を、宣言の順に返します。[Excluded] の名前のどれかが線の
// 検証の検査に無ければ [ErrStaleExclusion] を返す。
func Checks(d checksdecl.Decl) ([]checksdecl.Check, error) {
	tree := d.TreeCheckDecls()

	var stale []string
	for name := range Excluded {
		if !slices.ContainsFunc(tree, func(c checksdecl.Check) bool { return c.Name == name }) {
			stale = append(stale, name)
		}
	}
	if len(stale) > 0 {
		slices.Sort(stale)
		return nil, xerrors.Wrap(ErrStaleExclusion, checksdecl.JoinNames(stale))
	}

	var out []checksdecl.Check
	for _, c := range tree {
		if _, ok := Excluded[c.Name]; !ok {
			out = append(out, c)
		}
	}
	return out, nil
}
