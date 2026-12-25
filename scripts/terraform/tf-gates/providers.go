package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"scripts/lib/tflock"
	"scripts/lib/xerrors"
)

// copyLockPerm は、root でないディレクトリに置く lock の写しの権限です。写しは追跡せず、同じ利用者の terraform だけが読みます。
const copyLockPerm fs.FileMode = 0o600

// msgSourceUnreadable は、required_providers の要求の source を文字列として読めないときの文面です（ファイル名、local の名前）。
const msgSourceUnreadable = "%s: required_providers の %s の source を読めません"

// errProviders は、ディレクトリの required_providers を読めないか、正本と合わないときのエラーです。
var errProviders = xerrors.New("required_providers が provider の版の正本と合いません")

// requiredProviders は、dir の `.tf` の terraform block が required_providers で要求する provider の完全な名前を、
// 重複を除いて辞書順で返します。source の host を省いた形は Terraform Registry の名前として読みます。
func requiredProviders(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", dir)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".tf.json") {
			return nil, xerrors.Wrapf(errProviders, "%s: JSON の構成は読みません", filepath.Join(dir, e.Name()))
		}
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".tf") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		src, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s", p)
		}
		addrs, err := requiredIn(src, p)
		if err != nil {
			return nil, err
		}
		for _, a := range addrs {
			seen[a] = true
		}
	}
	out := make([]string, 0, len(seen))
	for a := range seen {
		out = append(out, a)
	}
	slices.Sort(out)

	return out, nil
}

func requiredIn(src []byte, name string) ([]string, error) {
	body, err := parseTFBody(src, name)
	if err != nil {
		return nil, err
	}
	var addrs []string
	err = forEachProviderEntry(body, name, func(local string, e providerEntry) error {
		if parts := strings.Split(e.source, "/"); len(parts) < 2 || len(parts) > 3 || slices.Contains(parts, "") {
			return xerrors.Wrapf(errProviders, "%s: required_providers の %s の source %q は [host/]namespace/type ではありません", name, local, e.source)
		}
		addrs = append(addrs, providerAddr(e.source))
		return nil
	})
	if err != nil {
		return nil, err
	}

	return addrs, nil
}

// parseTFBody は、name の `.tf` の中身 src を HCL の本体として読みます。読めなければ [errProviders] です。
func parseTFBody(src []byte, name string) (*hclsyntax.Body, error) {
	file, diags := hclsyntax.ParseConfig(src, name, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, xerrors.Wrapf(errProviders, "%s: %s", name, diags.Error())
	}
	body, ok := file.Body.(*hclsyntax.Body)
	if !ok {
		return nil, xerrors.Wrapf(errProviders, "%s", name)
	}

	return body, nil
}

// forEachProviderEntry は、body の terraform block の required_providers の要求を1つずつ読み、local の名前と
// ともに fn へ渡します。読めない要求か fn のエラーで止め、そのエラーを返します。name は誤りの文面に使うファイル名です。
func forEachProviderEntry(body *hclsyntax.Body, name string, fn func(local string, e providerEntry) error) error {
	for _, tf := range body.Blocks {
		if tf.Type != "terraform" {
			continue
		}
		for _, rp := range tf.Body.Blocks {
			if rp.Type != "required_providers" {
				continue
			}
			if err := forEachRequiredProvider(rp.Body.Attributes, name, fn); err != nil {
				return err
			}
		}
	}

	return nil
}

// forEachRequiredProvider は、1つの required_providers block の要求 attrs を1つずつ読み、local の名前とともに fn へ
// 渡します。読めない要求か fn のエラーで止め、そのエラーを返します。
func forEachRequiredProvider(attrs hclsyntax.Attributes, name string, fn func(local string, e providerEntry) error) error {
	for local, attr := range attrs {
		e, err := readEntry(local, attr, name)
		if err != nil {
			return err
		}
		if err := fn(local, e); err != nil {
			return err
		}
	}

	return nil
}

// providerEntry は required_providers の1つの要求です。aliases は configuration_aliases の `<local>.<alias>` です。
type providerEntry struct {
	source  string
	aliases []string
}

// readEntry は required_providers の1つの要求を、項目ごとに読みます。configuration_aliases は provider への参照なので、
// 要求の全体を値として評価すると読めません。source は文字列の値、configuration_aliases は `<local>.<alias>` の参照の
// 並びだけを受け、ほかの項目（version）は読みません。
func readEntry(local string, attr *hclsyntax.Attribute, name string) (providerEntry, error) {
	obj, ok := attr.Expr.(*hclsyntax.ObjectConsExpr)
	if !ok {
		return providerEntry{}, xerrors.Wrapf(errProviders, msgSourceUnreadable, name, local)
	}
	var e providerEntry
	hasSource := false
	for _, item := range obj.Items {
		switch entryKey(item.KeyExpr) {
		case "source":
			val, diags := item.ValueExpr.Value(nil)
			if diags.HasErrors() || !val.IsKnown() || val.IsNull() || val.Type() != cty.String {
				return providerEntry{}, xerrors.Wrapf(errProviders, msgSourceUnreadable, name, local)
			}
			e.source, hasSource = val.AsString(), true
		case "configuration_aliases":
			aliases, err := readAliases(local, item.ValueExpr, name)
			if err != nil {
				return providerEntry{}, err
			}
			e.aliases = aliases
		}
	}
	if !hasSource {
		return providerEntry{}, xerrors.Wrapf(errProviders, msgSourceUnreadable, name, local)
	}

	return e, nil
}

// entryKey は要求の項目の名前です。裸の識別子と引用符付きの文字列のどちらでも書けます。どちらでもなければ空です。
func entryKey(expr hcl.Expression) string {
	if kw := hcl.ExprAsKeyword(expr); kw != "" {
		return kw
	}
	val, diags := expr.Value(nil)
	if diags.HasErrors() || !val.IsKnown() || val.IsNull() || val.Type() != cty.String {
		return ""
	}

	return val.AsString()
}

func readAliases(local string, expr hcl.Expression, name string) ([]string, error) {
	items, diags := hcl.ExprList(expr)
	if diags.HasErrors() {
		return nil, xerrors.Wrapf(errProviders, "%s: required_providers の %s の configuration_aliases が並びではありません", name, local)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		tr, diags := hcl.AbsTraversalForExpr(item)
		if diags.HasErrors() || len(tr) != 2 || tr.RootName() != local {
			return nil, xerrors.Wrapf(errProviders, "%s: required_providers の %s の configuration_aliases は %s.<別名> の並びにしてください", name, local, local)
		}
		attr, ok := tr[1].(hcl.TraverseAttr)
		if !ok {
			return nil, xerrors.Wrapf(errProviders, "%s: required_providers の %s の configuration_aliases は %s.<別名> の並びにしてください", name, local, local)
		}
		out = append(out, local+"."+attr.Name)
	}

	return out, nil
}

// configurationAliases は、dir の `.tf` の terraform block の required_providers が宣言する configuration_aliases を、
// `<local>.<alias>` の形で、重複を除いて辞書順で返します。
func configurationAliases(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", dir)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".tf") {
			continue
		}
		aliases, err := fileAliases(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		for _, a := range aliases {
			seen[a] = true
		}
	}
	out := make([]string, 0, len(seen))
	for a := range seen {
		out = append(out, a)
	}
	slices.Sort(out)

	return out, nil
}

// fileAliases は、`.tf` のファイル p の terraform block の required_providers が宣言する configuration_aliases を、
// `<local>.<alias>` の形で返します。順は決めません。
func fileAliases(p string) ([]string, error) {
	src, err := os.ReadFile(filepath.Clean(p))
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s", p)
	}
	body, err := parseTFBody(src, p)
	if err != nil {
		return nil, err
	}
	var out []string
	err = forEachProviderEntry(body, p, func(_ string, e providerEntry) error {
		out = append(out, e.aliases...)
		return nil
	})
	if err != nil {
		return nil, err
	}

	return out, nil
}

// providerAddr は source を `host/namespace/type` の小文字の形にします。
func providerAddr(source string) string {
	s := strings.ToLower(source)
	if strings.Count(s, "/") == 1 {
		return tflock.Registry + "/" + s
	}

	return s
}

// lockPlan は、root でないディレクトリ1つに正本の lock を置くか消すかです。
type lockPlan struct {
	path  string
	place bool
}

// planLock は、root でないディレクトリ dir に正本の lock を置くか消すかを決めます。provider を要求しないディレクトリには
// 置かず、前の起動が置いた lock を消します（readonly の init は、要らない provider の entry も変更として落とす）。
// 要求する provider の集合が正本と違えば errProviders です —— 写しの絞り込みは持たない。
func planLock(dir string, c canonical) (lockPlan, error) {
	req, err := requiredProviders(dir)
	if err != nil {
		return lockPlan{}, err
	}
	p := lockPlan{path: filepath.Join(dir, tflock.LockFile), place: len(req) > 0}
	if !p.place {
		return p, nil
	}
	want := make([]string, 0, len(c.decls))
	for _, d := range c.decls {
		want = append(want, providerAddr(d.Source))
	}
	slices.Sort(want)
	if !slices.Equal(req, want) {
		return lockPlan{}, xerrors.Wrapf(errProviders, "%s は %s を要求し、正本は %s を固定します", dir, strings.Join(req, " "), strings.Join(want, " "))
	}

	return p, nil
}

// applyLock は、planLock が決めたとおりに lock を置くか消します。
func applyLock(p lockPlan, content []byte) error {
	if p.place {
		if err := os.WriteFile(p.path, content, copyLockPerm); err != nil {
			return xerrors.Wrapf(err, "%s の書き込み", p.path)
		}

		return nil
	}
	if err := os.Remove(p.path); err != nil && !xerrors.Is(err, fs.ErrNotExist) {
		return xerrors.Wrapf(err, "%s の削除", p.path)
	}

	return nil
}
