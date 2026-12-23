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

// errTrivyPaths は、trivyCheck が常に走らないこと —— paths が空でも `**` を持つのでもないことを表す。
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
// すべてを読み、本走査と canary は trivyIgnore も読むので、これらを覆う paths は空か `**` だけである。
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
	fmt.Fprintf(stderr, "✅ trivy-paths: 検査 %s は常に走り、Trivy の config の走査が読むファイルの種類 %d 件と %s を覆います\n", trivyCheck, len(trivyScanned), trivyIgnore)

	return nil
}

// trivyCoverage は、検査 trivyCheck が常に走ること —— paths が空か、すべての path に当たる `**` を持つこと —— を確かめ
// ます。走査は types の拡張子の無いファイルを含むリポジトリの全体と trivyIgnore を読むので、それより狭い paths は、
// 見本の名前を並べたものでも、走査の結果を変える変更で検査を呼ばない（ADR-0603 決定17）。検査が宣言に無いか、種類が
// 0件なら errTrivyPaths —— 確かめる相手が無い。
func trivyCoverage(decl checksdecl.Decl, types []trivyType) error {
	if len(types) == 0 {
		return xerrors.Wrap(errTrivyPaths, "走査が読むファイルの種類が0件です")
	}
	i := slices.IndexFunc(decl.Checks, func(c checksdecl.Check) bool { return c.Name == trivyCheck })
	if i < 0 {
		return xerrors.Wrapf(errTrivyPaths, "%s に検査 %s がありません", checksdecl.File, trivyCheck)
	}
	paths := decl.Checks[i].Paths
	if len(paths) == 0 || slices.Contains(paths, "**") {
		return nil
	}
	names := make([]string, 0, len(types))
	for _, t := range types {
		names = append(names, t.name)
	}

	return xerrors.Wrapf(errTrivyPaths, "検査 %s の paths を空か ** にしてください。走査はリポジトリの全体（%s）と %s を読みます", trivyCheck, strings.Join(names, "・"), trivyIgnore)
}
