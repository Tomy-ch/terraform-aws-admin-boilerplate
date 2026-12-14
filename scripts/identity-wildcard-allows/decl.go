package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errShape = xerrors.New("宣言 deployment_identity_wildcard_allows の形が想定と異なります")
	errDrift = xerrors.New("組の表が宣言からずれています")

	exceptionIDRe = regexp.MustCompile(`^[A-Z]+[0-9]+$`)
)

// s3ObjectBasis は、repository-wide/ADR-0301 決定11 の S3 object の但し書きを根拠にする行の basis。
const s3ObjectBasis = "S3 object"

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
	Roots              []string                     `json:"roots"`
	RootValues         map[string]map[string]string `json:"root_values"`
	ExceptionRows      map[string][]combo           `json:"exception_rows"`
	S3ObjectStatements []combo                      `json:"s3_object_statements"`
	GroupsInProgress   []string                     `json:"groups_in_progress"`
	Statements         []row                        `json:"statements"`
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

	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&file); err != nil {
		return decl{}, xerrors.Wrapf(errShape, "%s: %v", declPath, err)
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

	for _, c := range d.S3ObjectStatements {
		if err := validateCombo(c); err != nil {
			return xerrors.Wrap(err, "s3_object_statements")
		}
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

	return nil
}
