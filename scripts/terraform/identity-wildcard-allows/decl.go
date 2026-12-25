package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"scripts/lib/xerrors"
)

var (
	errShape = xerrors.New("宣言 deployment_identity_wildcard_allows の形が想定と異なります")
	errDrift = xerrors.New("組の表が宣言からずれています")

	exceptionIDRe = regexp.MustCompile(`^[A-Z]+[0-9]+$`)
	groupBasisRe  = regexp.MustCompile(`^直す途中（群([0-9]+)）$`)
)

// s3ObjectBasis は、repository-wide/ADR-0301 決定11 の S3 object の但し書きを根拠にする行の basis。
const s3ObjectBasis = "S3 object"

// causeFormat は、誤りや問題の対象と原因を並べる書式です。
const causeFormat = "%s: %v"

// combo は、確定した行が名指す1つの文の組。condition は null だけを持つ（Condition の有る文は数える対象にならない）。
type combo struct {
	Address   string          `json:"address"`
	Sid       string          `json:"sid"`
	Actions   []string        `json:"actions"`
	Resources []string        `json:"resources"`
	Condition json.RawMessage `json:"condition"`
}

type row struct {
	Address string   `json:"address"`
	Sid     string   `json:"sid"`
	Roots   []string `json:"roots"`
	Basis   string   `json:"basis"`
}

type decl struct {
	Roots         []string                     `json:"roots"`
	RootValues    map[string]map[string]string `json:"root_values"`
	ExceptionRows map[string][]combo           `json:"exception_rows"`
	// ExceptionRowsWithoutCombos は、例外表の行のうち自分の組を持たないものの ID から、組を借りる行の ID への対応。
	// 値が null の行は、Policy Test が拾わない文の行で、組を例外表の第4列に書く。
	ExceptionRowsWithoutCombos *map[string]*string `json:"exception_rows_without_combos"`
	S3ObjectStatements         []combo             `json:"s3_object_statements"`
	GroupsInProgress           []string            `json:"groups_in_progress"`
	Statements                 []row               `json:"statements"`
}

// withoutCombos は、組を持たない行の対応を返します。validate を通った宣言では nil にならない。
func (d decl) withoutCombos() map[string]*string {
	if d.ExceptionRowsWithoutCombos == nil {
		return nil
	}

	return *d.ExceptionRowsWithoutCombos
}

// loadDecl は宣言を読み、この道具が頼る形を検めます。組が1つも無い宣言は、表を空にして通すので拒む。
func loadDecl(root string) (decl, error) {
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(declPath))))
	if err != nil {
		return decl{}, xerrors.Wrapf(err, "%s の読み込み", declPath)
	}

	var file struct {
		PolicyPlan struct {
			Decl *decl `json:"deployment_identity_wildcard_allows"`
		} `json:"policy_plan"`
	}

	if err := json.Unmarshal(raw, &file); err != nil {
		return decl{}, xerrors.Wrapf(errShape, causeFormat, declPath, err)
	}

	d := file.PolicyPlan.Decl
	if d == nil {
		return decl{}, xerrors.Wrapf(errShape, "%s に policy_plan.deployment_identity_wildcard_allows がありません", declPath)
	}

	if err := validate(*d); err != nil {
		return decl{}, err
	}

	return *d, nil
}

func validate(d decl) error {
	if len(d.ExceptionRows) == 0 || len(d.S3ObjectStatements) == 0 {
		return xerrors.Wrap(errShape, "exception_rows と s3_object_statements は、どちらも組を持つこと")
	}

	for id, cs := range d.ExceptionRows {
		if !exceptionIDRe.MatchString(id) {
			return xerrors.Wrapf(errShape, "exception_rows の ID %q は英大文字と数字の形ではありません", id)
		}

		if len(cs) == 0 {
			return xerrors.Wrapf(errShape, "exception_rows の %s が組を持ちません", id)
		}

		for _, c := range cs {
			if err := validateCombo(c); err != nil {
				return xerrors.Wrapf(err, "exception_rows の %s", id)
			}
		}
	}

	if err := validateWithoutCombos(d); err != nil {
		return err
	}

	for _, c := range d.S3ObjectStatements {
		if err := validateCombo(c); err != nil {
			return xerrors.Wrap(err, "s3_object_statements")
		}
	}

	return validateStatements(d)
}

// validateWithoutCombos は、組を持たない行が exception_rows と重ならず、借りる先が組を持つ行であるかを検めます。
func validateWithoutCombos(d decl) error {
	if d.ExceptionRowsWithoutCombos == nil {
		return xerrors.Wrap(errShape, "exception_rows_without_combos がありません（組を持たない行が無ければ {}）")
	}

	for id, ref := range d.withoutCombos() {
		if !exceptionIDRe.MatchString(id) {
			return xerrors.Wrapf(errShape, "exception_rows_without_combos の ID %q は英大文字と数字の形ではありません", id)
		}

		if _, ok := d.ExceptionRows[id]; ok {
			return xerrors.Wrapf(errShape, "%s が exception_rows と exception_rows_without_combos の両方にあります", id)
		}

		if ref == nil {
			continue
		}

		if _, ok := d.ExceptionRows[*ref]; !ok {
			return xerrors.Wrapf(errShape, "exception_rows_without_combos の %s が借りる %s は、組を持つ exception_rows の行ではありません", id, *ref)
		}
	}

	return nil
}

// validateStatements は、行の roots と basis が宣言の中だけを名指すかを検めます。外を名指す行は、propose で照らされないか、確定していない根拠の案になる。
func validateStatements(d decl) error {
	if len(d.Roots) == 0 || len(d.Statements) == 0 {
		return xerrors.Wrap(errShape, "roots と statements は、どちらも空でないこと")
	}

	for _, r := range d.Roots {
		if _, ok := d.RootValues[r]; !ok {
			return xerrors.Wrapf(errShape, "root_values に root %s がありません", r)
		}
	}

	for _, s := range d.Statements {
		if err := validateStatementRow(s, d); err != nil {
			return err
		}
	}

	return nil
}

// validateStatementRow は、行 s の roots が空でなく宣言の roots の中だけを名指し、basis が exception_rows の ID、S3 object、
// groups_in_progress の群のどれかであるかを検めます。外れれば errShape です。
func validateStatementRow(s row, d decl) error {
	if len(s.Roots) == 0 {
		return xerrors.Wrapf(errShape, "行 %s の %s の roots が空です", s.Address, s.Sid)
	}

	for _, r := range s.Roots {
		if !slices.Contains(d.Roots, r) {
			return xerrors.Wrapf(errShape, "行 %s の %s の root %s が roots にありません", s.Address, s.Sid, r)
		}
	}

	_, exception := d.ExceptionRows[s.Basis]
	m := groupBasisRe.FindStringSubmatch(s.Basis)

	if !exception && s.Basis != s3ObjectBasis && (m == nil || !slices.Contains(d.GroupsInProgress, m[1])) {
		return xerrors.Wrapf(errShape, "行 %s の %s の basis %q は、exception_rows の ID、S3 object、groups_in_progress の群のどれでもありません", s.Address, s.Sid, s.Basis)
	}

	return nil
}

func validateCombo(c combo) error {
	if c.Address == "" || c.Sid == "" || len(c.Actions) == 0 || len(c.Resources) == 0 {
		return xerrors.Wrapf(errShape, "組 %s の %s は address・sid・actions・resources を持つこと", c.Address, c.Sid)
	}

	if string(bytes.TrimSpace(c.Condition)) != "null" {
		return xerrors.Wrapf(errShape, "組 %s の %s の condition は null だけを持つこと", c.Address, c.Sid)
	}

	// 根拠の表が Sid として読める形でなければ、表と組を結べない。
	if m := sidTokenRe.FindStringSubmatch("`" + c.Sid + "`"); m == nil || m[1] != c.Sid {
		return xerrors.Wrapf(errShape, "組 %s の Sid %q は、英大文字で始まる語か英大文字を含む語であること", c.Address, c.Sid)
	}

	return nil
}
