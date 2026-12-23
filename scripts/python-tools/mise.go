package main

import (
	"path/filepath"
	"regexp"

	"terraform-aws-boilerplate/scripts/lib/misetoml"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var errMisePython = xerrors.New("mise.toml の python の版を読めません")

// pythonVersionRe は、mise.toml の python に求める完全な版 `<major>.<minor>.<patch>` です。
var pythonVersionRe = regexp.MustCompile(`^([0-9]+)\.([0-9]+)\.[0-9]+$`)

// declaredPython は、作業ディレクトリの mise.toml が宣言する python の完全な版と、その major.minor を返します。
func declaredPython(d deps) (exact, minor string, err error) {
	wd, err := d.wd()
	if err != nil {
		return "", "", xerrors.Wrap(err, "作業ディレクトリの取得")
	}
	entries, err := misetoml.ParseFile(filepath.Join(wd, "mise.toml"))
	if err != nil {
		return "", "", err
	}
	v, ok := misetoml.Lookup(entries, "python")
	if !ok {
		return "", "", xerrors.Wrap(errMisePython, "[tools] に python がありません")
	}
	m := pythonVersionRe.FindStringSubmatch(v)
	if m == nil {
		return "", "", xerrors.Wrap(errMisePython, v)
	}

	return v, m[1] + "." + m[2], nil
}
