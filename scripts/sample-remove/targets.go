package main

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// policyDir は、policy-rego が Rego のテストを走らせる木です。
const policyDir = "conftest/plan"

var (
	// errUnsupportedTarget は、印のあるファイルが、取り除いた後の木で検査を選べない置き場にあることを表す。
	// 黙って飛ばすと、そのファイルを取り除いた後の形が、どの検査にも掛からない。
	errUnsupportedTarget = xerrors.New("❌ 取り除いた後の木で検査を選べない置き場に、印のあるファイルがあります")
	// errNoPackage は、印のある Rego のファイルから package を読めないことを表す。
	errNoPackage = xerrors.New("❌ 印のある Rego のファイルに package がありません")
	errWrite     = xerrors.New("❌ 結果を書けません")
)

// tfUnits は、Terraform の検査の単位の置き場です。印のある .tf と .tftest.hcl は、その単位（`usecases/<name>` など）ごと
// 検査する。単位の中の internal の module と reference と tests が、取り除いた後の形を一緒に読むからである。
var tfUnits = []string{"usecases", "modules", "env"}

var regoPackage = regexp.MustCompile(`^package[ \t]+([A-Za-z0-9_.]+)`)

// targets は、取り除いた後の木で走らせる検査の対象です。
type targets struct {
	// tfDirs は、印のある .tf・.tftest.hcl を含む検査の単位のディレクトリ。辞書順で重複が無い。空でなければ、呼び手は
	// 木の全体で Terraform の検査を走らせる（module は lock を持たず、印のある単位を呼ぶ root も取り除いた後の形を読む）。
	tfDirs []string
	// regoPackages は、印のある conftest/plan の Rego のファイルのテストの package。辞書順で重複が無い。
	regoPackages []string
}

// scope は、p の印のあるファイルから、取り除いた後の木で走らせる検査の対象を決めます。
// 読むのは取り除く前の内容です（取り除いた後に package の行が消えることはないが、前の内容で決めれば、印のある
// ファイルの置き場だけから決まる）。
func scope(root string, p plan) (targets, error) {
	var t targets
	for _, f := range p.markedFiles {
		switch {
		case strings.HasSuffix(f, ".tf"), strings.HasSuffix(f, ".tftest.hcl"):
			dir, err := tfUnit(f)
			if err != nil {
				return targets{}, err
			}
			t.tfDirs = append(t.tfDirs, dir)
		case strings.HasSuffix(f, ".rego"):
			if !strings.HasPrefix(f, policyDir+"/") {
				return targets{}, xerrors.Wrapf(errUnsupportedTarget, "%s（Rego は %s の下だけ）", f, policyDir)
			}
			pkg, err := packageOf(root, f)
			if err != nil {
				return targets{}, err
			}
			// テストは、Policy の package に `_test` を付けた package に置く（conftest/plan の規約）。Policy の
			// ファイルに印があれば、そのテストの package を走らせる。
			if !strings.HasSuffix(f, "_test.rego") {
				pkg += "_test"
			}
			t.regoPackages = append(t.regoPackages, pkg)
		}
	}
	slices.Sort(t.tfDirs)
	t.tfDirs = slices.Compact(t.tfDirs)
	slices.Sort(t.regoPackages)
	t.regoPackages = slices.Compact(t.regoPackages)
	return t, nil
}

// tfUnit は、f の属する検査の単位（`usecases/<name>`・`modules/<name>`・`env/<name>`）を返します。
func tfUnit(f string) (string, error) {
	parts := strings.Split(f, "/")
	if len(parts) >= 3 && slices.Contains(tfUnits, parts[0]) {
		return path.Join(parts[0], parts[1]), nil
	}
	return "", xerrors.Wrapf(errUnsupportedTarget, "%s（Terraform は %s の下だけ）", f, strings.Join(tfUnits, "・"))
}

func packageOf(root, f string) (string, error) {
	b, err := os.ReadFile(filepath.Clean(filepath.Join(root, f)))
	if err != nil {
		return "", xerrors.Wrapf(errRead, "%s: %v", f, err)
	}
	for line := range strings.SplitSeq(string(b), "\n") {
		if m := regoPackage.FindStringSubmatch(strings.TrimSpace(line)); m != nil {
			return m[1], nil
		}
	}
	return "", xerrors.Wrap(errNoPackage, f)
}

// writeTargets は、t を GitHub Actions の step の出力の形（`tf_dirs=<空白区切り>`・`rego_packages=<カンマ区切り>`）で
// out へ追記し、件数を w へ出します。0件の出力も書く（後の step は空の値で飛ばす）。
func writeTargets(w io.Writer, out string, t targets) error {
	f, err := os.OpenFile(out, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // G304: out は GITHUB_OUTPUT（ランナー提供）
	if err != nil {
		return xerrors.Wrapf(errWrite, "%s: %v", out, err)
	}
	_, werr := fmt.Fprintf(f, "tf_dirs=%s\nrego_packages=%s\n", strings.Join(t.tfDirs, " "), strings.Join(t.regoPackages, ","))
	cerr := f.Close()
	if err := xerrors.Join(werr, cerr); err != nil {
		return xerrors.Wrapf(errWrite, "%s: %v", out, err)
	}
	fmt.Fprintf(w, "✅ sample-remove targets: Terraform の単位 %d 件 %v、Rego の package %d 件 %v\n",
		len(t.tfDirs), t.tfDirs, len(t.regoPackages), t.regoPackages)
	return nil
}
