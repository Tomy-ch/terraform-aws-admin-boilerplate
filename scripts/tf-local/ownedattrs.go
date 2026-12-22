package main

import (
	"encoding/json"
	"path/filepath"

	"terraform-aws-boilerplate/scripts/lib/ownedattrs"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ownedAttrsJSON は、ADR-0601 決定20 の一覧を、層の検査（conftest/hcl/layer の LY311・LY312）の data の JSON
// `{"owned_attributes": [{"type", "attribute"}]}` にして返します。一覧を読めなければ（表が無い・2つ以上・行が無い・
// 形が違う）、ownedattrs の誤りをそのまま返し、JSON を出しません。
func ownedAttrsJSON(d deps) (string, error) {
	src, err := d.readFile(filepath.Join(d.root, ownedattrs.File))
	if err != nil {
		return "", xerrors.Wrap(ownedattrs.ErrRead, err.Error())
	}

	pairs, err := ownedattrs.Parse(src)
	if err != nil {
		return "", err
	}

	type row struct {
		Type      string `json:"type"`
		Attribute string `json:"attribute"`
	}

	rows := make([]row, 0, len(pairs))
	for _, p := range pairs {
		rows = append(rows, row{Type: p.Type, Attribute: p.Attr})
	}

	b, err := json.Marshal(map[string][]row{"owned_attributes": rows})
	if err != nil {
		return "", xerrors.Wrap(ownedattrs.ErrMalformed, err.Error())
	}

	return string(b), nil
}
