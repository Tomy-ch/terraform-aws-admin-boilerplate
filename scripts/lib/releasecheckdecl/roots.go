package releasecheckdecl

import (
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"scripts/lib/xerrors"
)

var (
	// ErrNoCalls は、env の下に usecase を呼ぶ module の呼び出しが1つも無いこと。走査が何も見なかったことを、
	// 呼び出しの無い usecase の違反と区別する。
	ErrNoCalls = xerrors.New("env の下に usecase を呼ぶ module の呼び出しがありません")
	// ErrModuleSource は、module の source を解釈できないこと。読み飛ばすと、その呼び出しが黙って数えから外れる。
	ErrModuleSource = xerrors.New("module の source を解釈できません")
)

// CallingRoots は、fsys（リポジトリ直下）の env の下の `.tf` を HCL として読み、usecase の名前ごとに、それを
// module の source に名指す root のディレクトリ（`env/admin/identity` の形）を辞書順で返す。
//
// source は文字列の literal でなければならず（Terraform もそれ以外を受けない）、`./`・`../` で始まる相対パスは
// その `.tf` のディレクトリから解いて、`usecases/<名前>` にちょうど当たるものだけを数える。相対パスでない source
// （registry・git ほか）は usecase の呼び出しではない。tests と .terraform の下は読まない。呼び出しが1つも無ければ
// ErrNoCalls、HCL を読めないか source が literal でなければ ErrModuleSource。
func CallingRoots(fsys fs.FS) (map[string][]string, error) {
	s := callScanner{fsys: fsys, found: map[string]map[string]bool{}}
	if err := fs.WalkDir(fsys, "env", s.visit); err != nil {
		return nil, xerrors.Wrapf(err, "env の走査")
	}

	if len(s.found) == 0 {
		return nil, ErrNoCalls
	}

	out := map[string][]string{}
	for name, dirs := range s.found {
		out[name] = slices.Sorted(maps.Keys(dirs))
	}

	return out, nil
}

// callScanner は、CallingRoots が env の下を歩く間に、usecase の名前ごとに呼び出す root のディレクトリを集める。
type callScanner struct {
	fsys  fs.FS
	found map[string]map[string]bool
}

// visit は、fs.WalkDir が渡す1つの項目を読む。tests と .terraform の下を飛ばし、`.tf` の module の source を数える。
func (s *callScanner) visit(p string, d fs.DirEntry, err error) error {
	if err != nil {
		return err
	}

	if d.IsDir() {
		if d.Name() == ".terraform" || d.Name() == "tests" {
			return fs.SkipDir
		}

		return nil
	}

	if path.Ext(p) != ".tf" {
		return nil
	}

	sources, err := moduleSources(s.fsys, p)
	if err != nil {
		return err
	}

	s.add(path.Dir(p), sources)

	return nil
}

// add は、dir の `.tf` が名指す sources のうち usecase に当たるものを、その usecase を呼ぶ root として控える。
func (s *callScanner) add(dir string, sources []string) {
	for _, src := range sources {
		name, ok := usecaseOf(dir, src)
		if !ok {
			continue
		}

		if s.found[name] == nil {
			s.found[name] = map[string]bool{}
		}

		s.found[name][dir] = true
	}
}

// moduleSources は、p の最上位の module ブロックの source を返す。
func moduleSources(fsys fs.FS, p string) ([]string, error) {
	src, err := fs.ReadFile(fsys, p)
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s の読み取り", p)
	}

	parsed, diags := hclsyntax.ParseConfig(src, p, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, xerrors.Wrapf(ErrModuleSource, "%s: %s", p, diags.Error())
	}

	body, ok := parsed.Body.(*hclsyntax.Body)
	if !ok {
		return nil, xerrors.Wrapf(ErrModuleSource, "%s: 本体を読めません", p)
	}

	var out []string
	for _, b := range body.Blocks {
		if b.Type != "module" {
			continue
		}

		attr, ok := b.Body.Attributes["source"]
		if !ok {
			return nil, xerrors.Wrapf(ErrModuleSource, "%s:%d: module %v に source がありません", p, b.DefRange().Start.Line, b.Labels)
		}

		s, ok := stringLiteral(attr.Expr)
		if !ok {
			return nil, xerrors.Wrapf(ErrModuleSource, "%s:%d: module %v の source が文字列の literal ではありません", p, attr.SrcRange.Start.Line, b.Labels)
		}

		out = append(out, s)
	}

	return out, nil
}

// usecaseOf は、dir から書いた相対パスの source が `usecases/<名前>` にちょうど当たれば、その名前を返す。
func usecaseOf(dir, source string) (string, bool) {
	if !strings.HasPrefix(source, "./") && !strings.HasPrefix(source, "../") {
		return "", false
	}

	name, ok := strings.CutPrefix(path.Clean(path.Join(dir, source)), "usecases/")
	if !ok || name == "" || strings.Contains(name, "/") {
		return "", false
	}

	return name, true
}

// stringLiteral は、expr が補間も式も持たない引用の文字列そのものなら、その値を返す。評価して文字列になる式
// （条件式や関数）は literal と読まない。
func stringLiteral(expr hclsyntax.Expression) (string, bool) {
	tpl, ok := expr.(*hclsyntax.TemplateExpr)
	if !ok || len(tpl.Parts) != 1 {
		return "", false
	}

	lit, ok := tpl.Parts[0].(*hclsyntax.LiteralValueExpr)
	if !ok || lit.Val.Type() != cty.String || lit.Val.IsNull() {
		return "", false
	}

	return lit.Val.AsString(), true
}
