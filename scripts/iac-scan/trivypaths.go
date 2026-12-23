package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// trivyCheck は、Trivy の config の走査を走らせる検査の、検査の宣言（checks.json）での名前です。
const trivyCheck = "trivy-config"

// errTrivyPaths は、trivyCheck の paths が、Trivy の config の走査が読むファイルを覆わないことを表す。
var errTrivyPaths = xerrors.New("Trivy の config の走査が読むファイルを、検査の paths が覆いません")

// trivyType は、Trivy の config の走査が読むファイルの種類1つと、その名前の見本です。
type trivyType struct {
	name  string
	files []string
}

// trivyScanned は、`trivy config .`（mise.toml が pin する Trivy 0.77.0。--misconfig-scanners を渡さない既定）が、
// リポジトリのどこに置いても読むファイルの名前の見本です。既定の走査器は analyzer.TypeConfigFiles から YAML と JSON を
// 除いたもの（pkg/flag/misconf_flags.go、pkg/fanal/analyzer/const.go）で、名前の規則は pkg/iac/detection/detect.go と
// pkg/fanal/analyzer/config/{ansible,dockerfile,terraform} の Required が持つ。Ansible の走査器は拡張子の無いファイル
// すべてを読むので、これを覆う paths は `**` だけである。
var trivyScanned = []trivyType{
	{"terraform", []string{"x.tf", "x.tf.json", "x.tfvars", "x.tofu", "x.tofu.json", ".terraform/modules/modules.json"}},
	{"dockerfile", []string{"Dockerfile", "Containerfile", "Dockerfile.dev", "Containerfile.dev", "x.Dockerfile", "x.dockerfile", "x.containerfile"}},
	{"kubernetes・cloudformation・helm（YAML）", []string{"x.yaml", "x.yml"}},
	{"kubernetes・cloudformation・azure-arm・terraform の plan（JSON）", []string{"x.json"}},
	{"helm", []string{"Chart.yaml", "values.schema.json", "x.tpl", ".helmignore", "NOTES.txt", "x.tgz", "x.tar.gz"}},
	{"terraform の plan の snapshot", []string{"tfplan", "x.tfplan"}},
	{"ansible", []string{"ansible.cfg", "x.ini", "Makefile", "x"}},
}

// runTrivyPaths は、検査の宣言を読み、trivyCoverage で確かめます。
//
//	iac-scan trivy-paths [-base <dir>]
func runTrivyPaths(args []string, stderr io.Writer) error {
	fs := flag.NewFlagSet("iac-scan trivy-paths", flag.ContinueOnError)
	fs.SetOutput(stderr)
	base := fs.String("base", ".", "リポジトリの root")
	if err := fs.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if fs.NArg() != 0 {
		return xerrors.Wrapf(errUsage, "余分な引数 %q", fs.Args())
	}
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(*base, checksdecl.File)))
	if err != nil {
		return xerrors.Wrapf(errInput, "%s: %v", checksdecl.File, err)
	}
	decl, err := checksdecl.Parse(raw)
	if err != nil {
		return xerrors.Join(errInput, xerrors.Wrap(err, checksdecl.File))
	}
	if err := trivyCoverage(decl, trivyScanned); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "✅ trivy-paths: 検査 %s の paths が、Trivy の config の走査が読むファイルの種類 %d 件を覆います\n", trivyCheck, len(trivyScanned))

	return nil
}

// trivyCoverage は、検査 trivyCheck の paths が、types のどの名前の見本も、どのディレクトリの下に置いたものも覆うことを
// 確かめます（lib/checksdecl の CoversAnywhere）。gate は paths に当たる変更でだけ検査を呼ぶので、覆わない種類の
// ファイルの変更は走査を走らせずに通る（ADR-0603 決定17）。paths が空の検査は常に走るので覆う。検査が宣言に無いか、
// 種類が0件なら errTrivyPaths —— 覆いを確かめる相手が無い。
func trivyCoverage(decl checksdecl.Decl, types []trivyType) error {
	if len(types) == 0 {
		return xerrors.Wrap(errTrivyPaths, "走査が読むファイルの種類が0件です")
	}
	i := slices.IndexFunc(decl.Checks, func(c checksdecl.Check) bool { return c.Name == trivyCheck })
	if i < 0 {
		return xerrors.Wrapf(errTrivyPaths, "%s に検査 %s がありません", checksdecl.File, trivyCheck)
	}
	paths := decl.Checks[i].Paths
	if len(paths) == 0 {
		return nil
	}
	var missing []string
	for _, t := range types {
		for _, f := range t.files {
			if !slices.ContainsFunc(paths, func(g string) bool { return checksdecl.CoversAnywhere(g, f) }) {
				missing = append(missing, t.name+" の "+f)
			}
		}
	}
	if len(missing) > 0 {
		return xerrors.Wrapf(errTrivyPaths, "検査 %s の paths が、どこに置いた %s も覆いません", trivyCheck, strings.Join(missing, "・"))
	}

	return nil
}
