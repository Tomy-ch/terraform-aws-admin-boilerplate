// release-checks-lint は、Release の記録が usecase ごとに求める必須の検査の宣言（`.github/settings/release-checks.json`）
// を、木の実物と突き合わせます（ADR-0702 決定13-16）。
//
// 解いている問題:
//
// Release の記録は、宣言に載った usecase・検査・Policy の package だけを見ます。足した usecase や検査や package を
// 宣言へ振り忘れると、記録はそれを見ないまま緑を返します。この lint は、次をそれぞれ宣言のどちらかの側（対象か、
// 理由を付けた対象外）にちょうど1回ずつ振っていることを確かめます。
//
//   - `usecases/` の下のディレクトリ
//   - `checks.json` の、線の検証が走らせる検査（scope が tree で required、plan_env を持たない。checksdecl.TreeChecks）
//   - `conftest/plan` の、規則（行頭の `deny contains`）を持つ package
//
// あわせて、対象の usecase がそれぞれ env の root から呼ばれていることを確かめます（記録の plan の行の母集団）。
package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/policyresult"
	"terraform-aws-boilerplate/scripts/lib/releasecheckdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	usecasesDir = "usecases"
	policyDir   = "conftest/plan"
)

var (
	errViolations = xerrors.New("宣言と木が食い違っています")
	errEmpty      = xerrors.New("突き合わせる対象がありません")
)

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:], os.Stdout, "."); err != nil {
		if xerrors.Is(err, errEmpty) {
			log.Printf("❌ release-checks-lint: %v", err)
			os.Exit(2)
		}
		log.Fatalf("❌ release-checks-lint: %v", err)
	}
}

// run は、root（リポジトリ直下）の宣言と木を突き合わせ、違反を out へ書きます。
func run(args []string, out io.Writer, root string) error {
	fsys := os.DirFS(root)

	fset := flag.NewFlagSet("release-checks-lint", flag.ContinueOnError)
	fset.SetOutput(out)
	if err := fset.Parse(args); err != nil {
		return err
	}
	if fset.NArg() > 0 {
		return xerrors.New("usage: release-checks-lint")
	}

	raw, err := fs.ReadFile(fsys, releasecheckdecl.File)
	if err != nil {
		return xerrors.Wrapf(err, "%s の読み取り", releasecheckdecl.File)
	}
	d, err := releasecheckdecl.Parse(raw)
	if err != nil {
		return err
	}

	rawChecks, err := fs.ReadFile(fsys, checksdecl.File)
	if err != nil {
		return xerrors.Wrapf(err, "%s の読み取り", checksdecl.File)
	}
	checks, err := checksdecl.Parse(rawChecks)
	if err != nil {
		return xerrors.Wrapf(err, "%s", checksdecl.File)
	}

	dirs, err := usecaseDirs(fsys)
	if err != nil {
		return err
	}

	pkgs, err := rulePackages(filepath.Join(root, policyDir))
	if err != nil {
		return err
	}

	roots, err := releasecheckdecl.CallingRoots(fsys)
	if err != nil {
		if xerrors.Is(err, releasecheckdecl.ErrNoCalls) {
			return xerrors.Wrap(errEmpty, err.Error())
		}
		return err
	}

	findings := slices.Concat(checkUsecases(d, dirs, roots), checkChecks(d, checks), checkPackages(d, pkgs))

	if len(findings) > 0 {
		lintreport.Sort(findings)
		fmt.Fprintln(out, lintreport.Format(findings))
		return errViolations
	}

	fmt.Fprintf(out, "✅ release-checks-lint: usecase %d 件（対象 %d・対象外 %d）、検査 %d 件、package %d 件を、宣言のどちらかの側へ振っています\n",
		len(dirs), len(d.Usecases), len(d.ExcludedUsecases), len(checks.TreeChecks()), len(pkgs))

	return nil
}

// usecaseDirs は、usecases の直下のディレクトリの名前を返します。0件は errEmpty。
func usecaseDirs(fsys fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(fsys, usecasesDir)
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s の読み取り", usecasesDir)
	}

	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}

	if len(out) == 0 {
		return nil, xerrors.Wrapf(errEmpty, "%s の下にディレクトリがありません", usecasesDir)
	}

	return out, nil
}

// rulePackages は、Policy の木（dir）の、規則を持つ package の名前を辞書順で返します。規則が1つも無い木は、
// policyresult.Rules が誤りとして返す。
func rulePackages(dir string) ([]string, error) {
	rules, err := policyresult.Rules(dir, os.ReadFile)
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s の読み取り", policyDir)
	}

	var out []string
	for _, p := range slices.Sorted(maps.Keys(rules)) {
		if rules[p] > 0 {
			out = append(out, p)
		}
	}

	return out, nil
}

func finding(msg string, args ...any) lintreport.Finding {
	return lintreport.Finding{File: releasecheckdecl.File, Line: 1, Message: fmt.Sprintf(msg, args...)}
}

func checkUsecases(d releasecheckdecl.Decl, dirs []string, roots map[string][]string) []lintreport.Finding {
	var out []lintreport.Finding
	for _, dir := range dirs {
		_, target := d.Usecases[dir]
		_, excluded := d.ExcludedUsecases[dir]
		if !target && !excluded {
			out = append(out, finding("usecase %s が usecases にも excluded_usecases にもありません", dir))
		}
	}

	for _, name := range slices.Concat(d.TargetNames(), slices.Sorted(maps.Keys(d.ExcludedUsecases))) {
		if !slices.Contains(dirs, name) {
			out = append(out, finding("usecase %s のディレクトリ %s/%s がありません", name, usecasesDir, name))
		}
	}

	for _, name := range d.TargetNames() {
		if len(roots[name]) == 0 {
			out = append(out, finding("対象の usecase %s を module の source に名指す env の root がありません", name))
		}
	}

	return out
}

func checkChecks(d releasecheckdecl.Decl, checks checksdecl.Decl) []lintreport.Finding {
	tree := checks.TreeChecks()

	var out []lintreport.Finding
	for _, c := range tree {
		_, other := d.OtherChecks[c]
		if !slices.Contains(d.CommonChecks, c) && !other {
			out = append(out, finding("検査 %s（線の検証が走らせる検査）が common_checks にも other_checks にもありません", c))
		}
	}

	for _, c := range slices.Concat(d.CommonChecks, slices.Sorted(maps.Keys(d.OtherChecks))) {
		if !slices.Contains(tree, c) {
			out = append(out, finding("検査 %s は %s の、線の検証が走らせる検査（scope が tree で required、plan_env を持たない）にありません", c, checksdecl.File))
		}
	}

	return out
}

func checkPackages(d releasecheckdecl.Decl, pkgs []string) []lintreport.Finding {
	owners := d.PackageOwners()

	var out []lintreport.Finding
	for _, p := range pkgs {
		_, owned := owners[p]
		_, excluded := d.ExcludedPackages[p]
		if !slices.Contains(d.CommonPackages, p) && !owned && !excluded {
			out = append(out, finding("package %s が common_packages にも usecases にも excluded_packages にもありません", p))
		}
	}

	declared := slices.Concat(d.CommonPackages, slices.Sorted(maps.Keys(owners)), slices.Sorted(maps.Keys(d.ExcludedPackages)))
	for _, p := range declared {
		if !slices.Contains(pkgs, p) {
			out = append(out, finding("package %s が %s の規則を持つ package にありません", p, policyDir))
		}
	}

	return out
}
