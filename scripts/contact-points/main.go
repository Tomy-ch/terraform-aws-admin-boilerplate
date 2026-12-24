// Package main は、Terraform のソースから、このリポジトリが外のものと接する点（接触点）の候補を列挙するツール。
// コンテキストマップを作るスキルと、地図と実態のずれを見るスキルが、同じ集合を読むための入口である。
//
//	list  接触点の候補を `<種類>\t<相手>\t<ファイル>:<行>` の形で1行ずつ、種類・相手・ファイル・行の順に出す
//
// 走査するのは usecases/・env/・modules/ の下の `.tf`（`.terraform` の下を除く）。種類の閉じた一覧は kinds が持つ。
// ファイルごとに、構文の木で読んだ宣言の位置を、字句の並びから別に拾った宣言の位置と突き合わせる（ADR-0702 決定15）。
// 走査の root が無い、`.tf` が0件、接触点が0件なら成功で終えない（決定13）。読めない・解釈できないファイル、形の
// 誤った宣言、構文として読まない `.tf.json`、symlink と通常のファイルでないものはエラーにする（決定14）。
//
// 終了コードは、列挙できれば 0、使い方の誤り・走査の誤り・0件・位置の食い違い・書き込みの誤りは 2。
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
	errCount      = xerrors.New("構文の木で読んだ宣言の位置が、字句から拾った位置と合いません")
	errField      = xerrors.New("出力の欄にタブか改行が含まれます")
	errWrite      = xerrors.New("一覧を書き出せません")
)

// roots は、走査する root（リポジトリ直下からの相対）。
var roots = []string{"usecases", "env", "modules"}

// blockKind は、resource か data の block の型1つを、接触点の種類へ写す規則。相手は Attrs の式の字面を `, ` で
// つないだもので、どれも無い block では `<型>.<名前>` の address を相手にする。
type blockKind struct {
	Block string // resource か data
	Type  string
	Kind  string
	Attrs []string
}

// kinds は、resource と data のうち、接触点の候補とする型の閉じた一覧。provider（required_providers）と state の
// 置き場（backend）は terraform block から読むので、ここには無い。
var kinds = []blockKind{
	{Block: "data", Type: "aws_ssm_parameter", Kind: "parameter-read", Attrs: []string{"name"}},
	{Block: "resource", Type: "aws_ssm_parameter", Kind: "parameter-write", Attrs: []string{"name"}},
	{Block: "resource", Type: "aws_iam_openid_connect_provider", Kind: "oidc-provider", Attrs: []string{"url"}},
	{Block: "data", Type: "aws_ssoadmin_instances", Kind: "identity-center"},
	{Block: "resource", Type: "aws_chatbot_slack_channel_configuration", Kind: "chat-channel", Attrs: []string{"slack_team_id", "slack_channel_id"}},
	{Block: "resource", Type: "aws_ecr_repository", Kind: "image-repository", Attrs: []string{"name"}},
	{Block: "resource", Type: "aws_route53_zone", Kind: "dns-zone", Attrs: []string{"name"}},
}

// 種類の名前のうち、terraform block から読むもの。
const (
	kindProvider = "provider"
	kindBackend  = "state-backend"
)

// providerAddr は、provider の source の形（[host[:port]/]namespace/type）。host はラベルを `.` でつないだ2つ以上の名前、
// namespace と type は英数字とハイフンで、ハイフンで始まらず終わらない（Terraform の provider のアドレスの規則）。
var providerAddr = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)+(?::[0-9]+)?/)?` +
	`[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?/[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?$`)

// contact は接触点の候補1つ。
type contact struct {
	Kind        string
	Counterpart string
	File        string // リポジトリ直下からの `/` 区切りの相対パス
	Line        int
}

func main() {
	log.SetFlags(0)
	code, err := run(os.Args[1:], ".", lexDecls, os.Stdout)
	if err != nil {
		log.Print("❌ contact-points: ", err)
	}
	os.Exit(code)
}

// run は、base をリポジトリ直下として args の操作を行います。lex は字句の経路（main は lexDecls を渡す）。すべての候補を読み、欄を確かめてから、まとめて1度だけ
// 書きます（途中まで書いた一覧を残さない）。
func run(args []string, base string, lex lexFunc, out io.Writer) (int, error) {
	if len(args) != 1 || args[0] != "list" {
		return 2, errUsage
	}
	files, err := listTF(base)
	if err != nil {
		return 2, err
	}
	var all []contact
	for _, f := range files {
		cs, err := fileContacts(base, f, lex)
		if err != nil {
			return 2, err
		}
		all = append(all, cs...)
	}
	if len(all) == 0 {
		return 2, xerrors.Wrapf(errNoContacts, "%s の下の .tf %d 件", strings.Join(roots, "・"), len(files))
	}
	slices.SortFunc(all, compareContact)
	var b strings.Builder
	for _, c := range all {
		if err := checkFields(c); err != nil {
			return 2, err
		}
		fmt.Fprintf(&b, "%s\t%s\t%s:%d\n", c.Kind, c.Counterpart, c.File, c.Line)
	}
	if _, err := io.WriteString(out, b.String()); err != nil {
		return 2, xerrors.Wrapf(errWrite, "%v", err)
	}

	return 0, nil
}

// checkFields は、c の欄が TSV の1行を壊さないことを確かめます。
func checkFields(c contact) error {
	for _, f := range []string{c.Kind, c.Counterpart, c.File} {
		if f == "" || strings.ContainsAny(f, "\t\r\n") {
			return xerrors.Wrapf(errField, "%s:%d の %q", c.File, c.Line, f)
		}
	}

	return nil
}

// listTF は、roots の下の `.tf` を、base からの `/` 区切りの相対パスで辞書順に返します。
func listTF(base string) ([]string, error) {
	var files []string
	for _, root := range roots {
		dir := filepath.Join(base, root)
		info, err := os.Lstat(dir)
		switch {
		case err != nil:
			return nil, xerrors.Wrapf(errNoRoot, "%s: %v", root, err)
		case !info.IsDir():
			return nil, xerrors.Wrapf(errNoRoot, "%s はディレクトリではありません（symlink を含む）", root)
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

// tfFile は、p が読む対象の `.tf` なら base からの相対パスを返します。symlink と通常のファイルでないものは、拡張子に
// よらず errRead です（ディレクトリへの symlink は WalkDir が降りないので、黙って外すと、その下の分だけ対象が縮む）。
// `.tf.json` も読めない入力として errRead です。
func tfFile(base, p string, d fs.DirEntry) (string, error) {
	name := d.Name()
	switch {
	case !d.Type().IsRegular():
		return "", readErr(p, xerrors.New("symlink か通常のファイルではありません"))
	case strings.HasSuffix(name, ".tf.json"):
		return "", readErr(p, xerrors.New("JSON の構文の Terraform は読みません"))
	case !strings.HasSuffix(name, ".tf"):
		return "", nil
	}
	rel, err := filepath.Rel(base, p)
	if err != nil {
		return "", readErr(p, err)
	}

	return filepath.ToSlash(rel), nil
}

// decl は、突き合わせに使う宣言1つの種類と行。
type decl struct {
	What string // backend・required_providers・provider・<block> <型>
	Line int
}

// lexFunc は、ファイル rel の中身 src から、字句の経路で突き合わせに使う宣言を拾います。main は lexDecls を渡し、
// テストは照合の伝わり方を見るために差し替えます。
type lexFunc func(rel string, src []byte) ([]decl, error)

// fileContacts は、base の下のファイル rel を読み、sourceContacts で接触点の候補を返します。
func fileContacts(base, rel string, lex lexFunc) ([]contact, error) {
	src, err := os.ReadFile(filepath.Clean(filepath.Join(base, filepath.FromSlash(rel))))
	if err != nil {
		return nil, readErr(rel, err)
	}

	return sourceContacts(rel, src, lex)
}

// sourceContacts は、ファイル rel の中身 src の接触点の候補を返します。構文の木の宣言の位置が、lex が字句から
// 拾った宣言の位置と合わなければ errCount です。
func sourceContacts(rel string, src []byte, lex lexFunc) ([]contact, error) {
	file, diags := hclsyntax.ParseConfig(src, rel, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, readErr(rel, diags)
	}
	body, ok := file.Body.(*hclsyntax.Body)
	if !ok {
		return nil, readErr(rel, xerrors.New("HCL の native の構文ではありません"))
	}
	var cs []contact
	var decls []decl
	for _, b := range body.Blocks {
		switch b.Type {
		case "terraform":
			got, ds, err := terraformContacts(rel, b)
			if err != nil {
				return nil, err
			}
			cs, decls = append(cs, got...), append(decls, ds...)
		case "resource", "data":
			if len(b.Labels) != 2 {
				return nil, readErr(rel, xerrors.Newf("%d 行目の %s のラベルが2つではありません", b.TypeRange.Start.Line, b.Type))
			}
			if c, ok := blockContact(rel, src, b); ok {
				cs = append(cs, c)
				decls = append(decls, decl{What: b.Type + " " + b.Labels[0], Line: b.TypeRange.Start.Line})
			}
		}
	}
	lexed, err := lex(rel, src)
	if err != nil {
		return nil, err
	}
	if err := compareDecls(rel, decls, lexed); err != nil {
		return nil, err
	}

	return cs, nil
}

// terraformContacts は、terraform block の backend と required_providers の要求を接触点として、突き合わせに使う宣言と
// ともに返します。ラベルの数の誤った block と、required_providers の中の block は errRead です。
func terraformContacts(rel string, tf *hclsyntax.Block) ([]contact, []decl, error) {
	if len(tf.Labels) != 0 {
		return nil, nil, readErr(rel, xerrors.Newf("%d 行目の terraform にラベルがあります", tf.TypeRange.Start.Line))
	}
	var cs []contact
	var ds []decl
	for _, b := range tf.Body.Blocks {
		line := b.TypeRange.Start.Line
		switch b.Type {
		case "backend":
			if len(b.Labels) != 1 {
				return nil, nil, readErr(rel, xerrors.Newf("%d 行目の backend のラベルが1つではありません", line))
			}
			cs = append(cs, contact{Kind: kindBackend, Counterpart: b.Labels[0], File: rel, Line: line})
			ds = append(ds, decl{What: "backend", Line: line})
		case "required_providers":
			if len(b.Labels) != 0 || len(b.Body.Blocks) != 0 {
				return nil, nil, readErr(rel, xerrors.Newf("%d 行目の required_providers にラベルか block があります", line))
			}
			ds = append(ds, decl{What: "required_providers", Line: line})
			for local, attr := range b.Body.Attributes {
				source, err := providerSource(local, attr)
				if err != nil {
					return nil, nil, readErr(rel, err)
				}
				at := attr.NameRange.Start.Line
				cs = append(cs, contact{Kind: kindProvider, Counterpart: source, File: rel, Line: at})
				ds = append(ds, decl{What: kindProvider, Line: at})
			}
		}
	}

	return cs, ds, nil
}

// providerSource は、required_providers の要求 local の source を返します。要求は object か、version だけの文字列の
// 古い書き方で、source を書かなければ Terraform と同じく `hashicorp/<local>` を補います。object の鍵は識別子か文字列の
// リテラルで、source は [host/]namespace/type の形の文字列のリテラルであること。
func providerSource(local string, attr *hclsyntax.Attribute) (string, error) {
	source := impliedSource(local)
	switch e := attr.Expr.(type) {
	case *hclsyntax.ObjectConsExpr:
		for _, item := range e.Items {
			key, err := objectKey(item.KeyExpr)
			if err != nil {
				return "", xerrors.Newf("required_providers の %s の鍵を読めません: %v", local, err)
			}
			if key != "source" {
				continue
			}
			v, diags := item.ValueExpr.Value(nil)
			if diags.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.String {
				return "", xerrors.Newf("required_providers の %s の source が文字列のリテラルではありません", local)
			}
			source = v.AsString()
		}
	default:
		v, diags := attr.Expr.Value(nil)
		if diags.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.String {
			return "", xerrors.Newf("required_providers の %s が object でも文字列のリテラルでもありません", local)
		}
	}
	if !providerAddr.MatchString(source) {
		return "", xerrors.Newf("required_providers の %s の source %q は [host/]namespace/type ではありません", local, source)
	}

	return source, nil
}

// impliedSource は、source を書かない要求 local に Terraform が補う source です。組み込みの terraform だけは
// `terraform.io/builtin/terraform` になります。
func impliedSource(local string) string {
	if local == "terraform" {
		return "terraform.io/builtin/terraform"
	}

	return "hashicorp/" + local
}

// objectKey は、object の鍵の名前を返します。識別子か文字列のリテラルでなければ誤りです。
func objectKey(expr hclsyntax.Expression) (string, error) {
	if k := hcl.ExprAsKeyword(expr); k != "" {
		return k, nil
	}
	v, diags := expr.Value(nil)
	if diags.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.String {
		return "", xerrors.New("識別子でも文字列のリテラルでもありません")
	}

	return v.AsString(), nil
}

// blockContact は、ラベルが2つの b が kinds のどれかなら、その接触点を返します。
func blockContact(rel string, src []byte, b *hclsyntax.Block) (contact, bool) {
	for _, k := range kinds {
		if b.Type != k.Block || b.Labels[0] != k.Type {
			continue
		}
		var parts []string
		for _, name := range k.Attrs {
			if attr, ok := b.Body.Attributes[name]; ok {
				parts = append(parts, strings.Join(strings.Fields(string(attr.Expr.Range().SliceBytes(src))), " "))
			}
		}
		counterpart := strings.Join(parts, ", ")
		if counterpart == "" {
			counterpart = b.Labels[0] + "." + b.Labels[1]
		}
		return contact{Kind: k.Kind, Counterpart: counterpart, File: rel, Line: b.TypeRange.Start.Line}, true
	}

	return contact{}, false
}

// compareDecls は、構文の木の宣言 ast と字句の宣言 lexed が、種類と行の集合として一致することを確かめます。
func compareDecls(rel string, ast, lexed []decl) error {
	cmp := func(a, b decl) int {
		if c := strings.Compare(a.What, b.What); c != 0 {
			return c
		}
		return a.Line - b.Line
	}
	a, l := slices.Clone(ast), slices.Clone(lexed)
	slices.SortFunc(a, cmp)
	slices.SortFunc(l, cmp)
	if !slices.Equal(a, l) {
		return xerrors.Wrapf(errCount, "%s: 構文の木 %v、字句 %v", rel, a, l)
	}

	return nil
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
