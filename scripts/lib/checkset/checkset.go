// Package checkset は、CI の job が呼ぶ検査の組（make のターゲットの一覧）を1か所で持ちます。make の入口（.makefiles/
// terraform/check-sets.mk）は check-set を通してこの一覧を走らせ、oidc-job-lint はこの一覧を読んで、組の入口の行が
// どの検査を走らせるかを数えます。
package checkset

import (
	"slices"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ErrUnknown は、名指した組が無いことを表します。
var ErrUnknown = xerrors.New("検査の組がありません")

// sets は、組の名前（make の入口のターゲット）から、走らせる検査の make のターゲットへの対応です。
var sets = map[string][]string{
	// TFLint と、同じ層の Conftest の検査と、Terraform の外の AWS の操作の制御ファイルの検査（ADR-0501 決定4、ADR-0606 決定9-11）。
	// moved-detect は検査する commit の最初の親と比べるので、組に入れない（呼び手が別に走らせる）。
	"tf-static-check": {"tf-lint", "resource-order-check", "layer-check", "root-check", "moved-verify", "ops-migrate-check"},
	// tf-init を共有するので、1回の make で走らせる。
	"tf-validate-test": {"tf-validate", "tf-test", "check-plan-expected"},
	// Security の4つの道具（ADR-0501 決定6）。
	"iac-scan": {"checkov", "kics", "semgrep", "trivy-config"},
}

// Targets は、組 name の検査の make のターゲットを、宣言の順で返します。組が無ければ ErrUnknown です。
func Targets(name string) ([]string, error) {
	t, ok := sets[name]
	if !ok {
		return nil, xerrors.Wrapf(ErrUnknown, "%q", name)
	}

	return slices.Clone(t), nil
}

// ChildArgs は、targets の検査を走らせる子の make の引数を返します。dir は、検査ごとの合否の印を置くディレクトリです。各検査は
// check-set-passed/<target> のゴールとして1回の子の make に渡す（共有の前提を1回だけ走らせ、-k で全部の検査の合否を取る）。
// check-set と、その子の make を展開する job-tools-lint が同じ形を使います。
func ChildArgs(dir string, targets []string) []string {
	args := make([]string, 0, 3+len(targets))
	args = append(args, "--no-print-directory", "-k", "CHECK_SET_DIR="+dir)
	for _, t := range targets {
		args = append(args, "check-set-passed/"+t)
	}
	return args
}
