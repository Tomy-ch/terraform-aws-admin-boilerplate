// Package main は、Terraform のソースから、このリポジトリが外のものと接する点（接触点）の候補を列挙するツール。
// コンテキストマップを作るスキルと、地図と実態のずれを見るスキルが、同じ集合を読むための入口である。
//
//	list  接触点の候補を `<種類>\t<相手>\t<ファイル>:<行>` の形で1行ずつ、種類・相手・ファイル・行の順に出す
//
// 走査するのは usecases/・env/・modules/ の下の `.tf`（`.terraform` の下を除く）。種類の閉じた一覧は kinds が持つ。
// ファイルごとに、AST で読んだ block の数を、行頭の正規表現で数えた数と突き合わせる（ADR-0702 決定15）。走査の root が
// 無い、`.tf` が0件、接触点が0件なら成功で終えない（決定13）。読めない・解釈できないファイルと、構文として読まない
// `.tf.json`・通常のファイルでない `.tf` はエラーにする（決定14）。
//
// 終了コードは、列挙できれば 0、使い方の誤り・走査の誤り・0件・数の食い違いは 2。
package main

import (
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errUsage      = xerrors.New("usage: contact-points list")
	errNoRoot     = xerrors.New("走査の root がありません")
	errNoInput    = xerrors.New("走査の root の下に .tf がありません")
	errNoContacts = xerrors.New("接触点の候補が1つもありません")
	errRead       = xerrors.New("Terraform のファイルを読めません")
	errCount      = xerrors.New("AST で読んだ block の数が、行頭の数と合いません")
)

// roots は、走査する root（リポジトリ直下からの相対）。
var roots = []string{"usecases", "env", "modules"}

// blockKind は、resource か data の block の型1つを、接触点の種類へ写す規則。相手は Attr の式の字面で、Attr が無い
// block では `<型>.<名前>` の address を相手にする。
type blockKind struct {
	Block string // resource か data
	Type  string
	Kind  string
	Attr  string
}

// kinds は、resource と data のうち、接触点の候補とする型の閉じた一覧。provider（required_providers）と state の
// 置き場（backend）は terraform block から読むので、ここには無い。
var kinds = []blockKind{
	{Block: "data", Type: "aws_ssm_parameter", Kind: "parameter-read", Attr: "name"},
	{Block: "resource", Type: "aws_ssm_parameter", Kind: "parameter-write", Attr: "name"},
	{Block: "resource", Type: "aws_iam_openid_connect_provider", Kind: "oidc-provider", Attr: "url"},
	{Block: "resource", Type: "aws_chatbot_slack_channel_configuration", Kind: "chat-channel", Attr: "slack_team_id"},
	{Block: "resource", Type: "aws_route53_zone", Kind: "dns-zone", Attr: "name"},
}

// 種類の名前のうち、terraform block から読むもの。
const (
	kindProvider = "provider"
	kindBackend  = "state-backend"
)

// 行頭の数え（AST とは別の経路）。terraform fmt の木では、トップレベルの block は行頭に在り、入れ子は字下げされる。
// ヒアドキュメントやブロックコメントの中の一致は数え過ぎになり、errCount で落ちる（通す向きには壊れない）。
var (
	backendLine  = regexp.MustCompile(`(?m)^[ \t]+backend[ \t]+"`)
	requiredLine = regexp.MustCompile(`(?m)^[ \t]+required_providers[ \t]*\{`)
	kindLine     = regexp.MustCompile(`(?m)^(?:` + kindAlternation() + `)`)
)

// contact は接触点の候補1つ。
type contact struct {
	Kind        string
	Counterpart string
	File        string // リポジトリ直下からの `/` 区切りの相対パス
	Line        int
}

func main() {
	log.SetFlags(0)
	code, err := run(os.Args[1:], ".", os.Stdout)
	if err != nil {
		log.Print("❌ contact-points: ", err)
	}
	os.Exit(code)
}

// run は、base をリポジトリ直下として args の操作を行います。
func run(args []string, base string, out io.Writer) (int, error) {
	if len(args) != 1 || args[0] != "list" {
		return 2, errUsage
	}
	files, err := listTF(base)
	if err != nil {
		return 2, err
	}
	var all []contact
	for _, f := range files {
		cs, err := fileContacts(base, f)
		if err != nil {
			return 2, err
		}
		all = append(all, cs...)
	}
	if len(all) == 0 {
		return 2, xerrors.Wrapf(errNoContacts, "%s の下の .tf %d 件", strings.Join(roots, "・"), len(files))
	}
	slices.SortFunc(all, compareContact)
	for _, c := range all {
		fmt.Fprintf(out, "%s\t%s\t%s:%d\n", c.Kind, c.Counterpart, c.File, c.Line)
	}

	return 0, nil
}

// listTF は、roots の下の `.tf` を、base からの `/` 区切りの相対パスで辞書順に返します。
func listTF(base string) ([]string, error) {
	var files []string
	for _, root := range roots {
		dir := filepath.Join(base, root)
		info, err := os.Stat(dir)
		switch {
		case err != nil:
			return nil, xerrors.Wrapf(errNoRoot, "%s: %v", root, err)
		case !info.IsDir():
			return nil, xerrors.Wrapf(errNoRoot, "%s はディレクトリではありません", root)
		}
		err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return readErr(p, err)
			}
			if d.IsDir() {
				if d.Name() == ".terraform" {
					return filepath.SkipDir
				}
				return nil
			}
			f, err := tfFile(base, p, d)
			if f != "" {
				files = append(files, f)
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	if len(files) == 0 {
		return nil, xerrors.Wrapf(errNoInput, "%s", strings.Join(roots, "・"))
	}
	slices.Sort(files)

	return files, nil
}

// tfFile は、p が読む対象の `.tf` なら base からの相対パスを返します。`.tf.json` と、通常のファイルでない `.tf` は
// 読めない入力として errRead を返します（黙って外すと、その分だけ対象が縮む）。
func tfFile(base, p string, d fs.DirEntry) (string, error) {
	name := d.Name()
	switch {
	case strings.HasSuffix(name, ".tf.json"):
		return "", readErr(p, xerrors.New("JSON の構文の Terraform は読みません"))
	case !strings.HasSuffix(name, ".tf"):
		return "", nil
	case !d.Type().IsRegular():
		return "", readErr(p, xerrors.New("通常のファイルではありません"))
	}
	rel, err := filepath.Rel(base, p)
	if err != nil {
		return "", readErr(p, err)
	}

	return filepath.ToSlash(rel), nil
}

// fileContacts は、base の下のファイル rel の接触点の候補を返します。AST の block の数が行頭の数と合わなければ
// errCount です。
func fileContacts(base, rel string) ([]contact, error) {
	src, err := os.ReadFile(filepath.Clean(filepath.Join(base, filepath.FromSlash(rel))))
	if err != nil {
		return nil, readErr(rel, err)
	}
	file, diags := hclsyntax.ParseConfig(src, rel, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, readErr(rel, diags)
	}
	body, ok := file.Body.(*hclsyntax.Body)
	if !ok {
		return nil, readErr(rel, xerrors.New("HCL の native の構文ではありません"))
	}
	var cs []contact
	var backends, providerBlocks, typed int
	for _, b := range body.Blocks {
		if b.Type == "terraform" {
			got, nb, nr, err := terraformContacts(rel, b)
			if err != nil {
				return nil, err
			}
			cs, backends, providerBlocks = append(cs, got...), backends+nb, providerBlocks+nr
			continue
		}
		if c, ok := blockContact(rel, src, b); ok {
			cs = append(cs, c)
			typed++
		}
	}
	for _, chk := range []struct {
		what string
		ast  int
		re   *regexp.Regexp
	}{{"backend", backends, backendLine}, {"required_providers", providerBlocks, requiredLine}, {"resource・data", typed, kindLine}} {
		if lines := len(chk.re.FindAll(src, -1)); lines != chk.ast {
			return nil, xerrors.Wrapf(errCount, "%s: %s の AST %d 個、行頭 %d 個", rel, chk.what, chk.ast, lines)
		}
	}

	return cs, nil
}

// terraformContacts は、terraform block の backend と required_providers の要求を接触点として返します。backend と
// required_providers の block の数も返します。
func terraformContacts(rel string, tf *hclsyntax.Block) ([]contact, int, int, error) {
	var cs []contact
	var backends, providerBlocks int
	for _, b := range tf.Body.Blocks {
		switch b.Type {
		case "backend":
			backends++
			if len(b.Labels) != 1 {
				return nil, 0, 0, readErr(rel, xerrors.Newf("%d 行目の backend のラベルが1つではありません", b.TypeRange.Start.Line))
			}
			cs = append(cs, contact{Kind: kindBackend, Counterpart: b.Labels[0], File: rel, Line: b.TypeRange.Start.Line})
		case "required_providers":
			providerBlocks++
			for local, attr := range b.Body.Attributes {
				source, err := providerSource(local, attr)
				if err != nil {
					return nil, 0, 0, readErr(rel, err)
				}
				cs = append(cs, contact{Kind: kindProvider, Counterpart: source, File: rel, Line: attr.NameRange.Start.Line})
			}
		}
	}

	return cs, backends, providerBlocks, nil
}

// providerSource は、required_providers の要求 local の source を返します。要求は object で、source は文字列の
// リテラルであること（version だけの文字列の古い書き方は、相手の名前が書かれていないので読めない入力とする）。
func providerSource(local string, attr *hclsyntax.Attribute) (string, error) {
	obj, ok := attr.Expr.(*hclsyntax.ObjectConsExpr)
	if !ok {
		return "", xerrors.Newf("required_providers の %s が object ではありません", local)
	}
	for _, item := range obj.Items {
		key, ok := hcl.ExprAsKeyword(item.KeyExpr), true
		if key == "" {
			v, diags := item.KeyExpr.Value(nil)
			ok = !diags.HasErrors() && v.IsKnown() && !v.IsNull() && v.Type() == cty.String
			if ok {
				key = v.AsString()
			}
		}
		if !ok || key != "source" {
			continue
		}
		v, diags := item.ValueExpr.Value(nil)
		if diags.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.String || v.AsString() == "" {
			return "", xerrors.Newf("required_providers の %s の source が文字列のリテラルではありません", local)
		}
		return v.AsString(), nil
	}

	return "", xerrors.Newf("required_providers の %s に source がありません", local)
}

// blockContact は、b が kinds のどれかなら、その接触点を返します。
func blockContact(rel string, src []byte, b *hclsyntax.Block) (contact, bool) {
	if len(b.Labels) != 2 {
		return contact{}, false
	}
	for _, k := range kinds {
		if b.Type != k.Block || b.Labels[0] != k.Type {
			continue
		}
		counterpart := b.Labels[0] + "." + b.Labels[1]
		if attr, ok := b.Body.Attributes[k.Attr]; ok {
			counterpart = strings.Join(strings.Fields(string(attr.Expr.Range().SliceBytes(src))), " ")
		}
		return contact{Kind: k.Kind, Counterpart: counterpart, File: rel, Line: b.TypeRange.Start.Line}, true
	}

	return contact{}, false
}

// kindAlternation は、kinds の block と型の組を、行頭の正規表現の選択肢に並べます。
func kindAlternation() string {
	alts := make([]string, 0, len(kinds))
	for _, k := range kinds {
		alts = append(alts, regexp.QuoteMeta(k.Block)+`[ \t]+"`+regexp.QuoteMeta(k.Type)+`"`)
	}

	return strings.Join(alts, "|")
}

// compareContact は、種類・相手・ファイル・行の順に並べます。
func compareContact(a, b contact) int {
	for _, c := range []int{strings.Compare(a.Kind, b.Kind), strings.Compare(a.Counterpart, b.Counterpart), strings.Compare(a.File, b.File)} {
		if c != 0 {
			return c
		}
	}

	return a.Line - b.Line
}

// readErr は、p を読めない・解釈できないことを、原因を添えた errRead で返します。
func readErr(p string, err error) error {
	return xerrors.Wrapf(errRead, "%s: %v", p, err)
}
