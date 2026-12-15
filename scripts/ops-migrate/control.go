package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 制御ファイルの版と、ルールの action・phase の語彙（ADR-0606 決定9・10）。
const (
	controlVersion = 1
	actionAllow    = "allow"
	actionDeny     = "deny"
	actionApprove  = "approve"
	actionCount    = "count"
	phasePlan      = "plan"
	phaseApply     = "apply"
)

// control は、制御ファイルの中身です。
type control struct {
	Version int
	Rules   []rule
}

// rule は、制御ファイルの1つのルールです。省いた任意の項目は空です。
type rule struct {
	ID      string
	Match   []string
	Action  string
	Reason  string
	Phase   string
	Env     []string
	Expires string
}

// rawControl と rawRule は、必須の項目の欠けを空の値と見分けるための読みの形です。
type rawControl struct {
	Version *int       `json:"version"`
	Rules   *[]rawRule `json:"rules"`
}

type rawRule struct {
	ID      *string   `json:"id"`
	Match   *[]string `json:"match"`
	Action  *string   `json:"action"`
	Reason  *string   `json:"reason"`
	Phase   *string   `json:"phase"`
	Env     *[]string `json:"env"`
	Expires *string   `json:"expires"`
}

// readControl は、path の制御ファイルを読みます。読めなければ errRead、形が誤っていれば errShape です。
func readControl(path string) (control, error) {
	src, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return control{}, xerrors.Wrapf(errRead, "%v", err)
	}

	return decodeControl(src)
}

// decodeControl は、JSON の制御ファイルを厳しく読みます。宣言の綴りでない鍵、重複した鍵、null、必須の項目の欠け、
// 値の後の余分な内容を errShape で拒みます。
func decodeControl(src []byte) (control, error) {
	if err := scanKeys(json.NewDecoder(bytes.NewReader(src)), "$"); err != nil {
		return control{}, err
	}

	dec := json.NewDecoder(bytes.NewReader(src))
	dec.DisallowUnknownFields()
	var raw rawControl
	if err := dec.Decode(&raw); err != nil {
		return control{}, xerrors.Wrapf(errShape, "%v", err)
	}
	if _, err := dec.Token(); !xerrors.Is(err, io.EOF) {
		return control{}, xerrors.Wrap(errShape, "値の後に余分な内容があります")
	}
	if raw.Version == nil || raw.Rules == nil {
		return control{}, xerrors.Wrap(errShape, "version と rules は必須です")
	}

	c := control{Version: *raw.Version, Rules: make([]rule, 0, len(*raw.Rules))}
	for i, r := range *raw.Rules {
		if r.ID == nil || r.Match == nil || r.Action == nil || r.Reason == nil {
			return control{}, xerrors.Wrapf(errShape, "rules[%d]: id・match・action・reason は必須です", i)
		}
		c.Rules = append(c.Rules, rule{
			ID: *r.ID, Match: *r.Match, Action: *r.Action, Reason: *r.Reason,
			Phase: deref(r.Phase), Env: derefSlice(r.Env), Expires: deref(r.Expires),
		})
	}

	return c, nil
}

// 制御ファイルのオブジェクトが持てる鍵。大文字と小文字を区別した、この綴りだけを受ける。
var (
	controlKeys = map[string]bool{"version": true, "rules": true}
	ruleKeys    = map[string]bool{"id": true, "match": true, "action": true, "reason": true, "phase": true, "env": true, "expires": true}
	rulePath    = regexp.MustCompile(`^\$\.rules\[[0-9]+\]$`)
)

// scanKeys は、dec の次の値を読み、オブジェクトの鍵が宣言の綴りのとおりで重複せず、どこにも null が無いことを
// 確かめます。encoding/json の Decode は、重複した鍵を後勝ちで、大文字と小文字の違う鍵を同じ項目として、null を
// 省いた項目と同じに黙って受けるので、token で別に読む。オブジェクトは最上位と rules の要素にだけ置ける。
func scanKeys(dec *json.Decoder, path string) error {
	tok, err := dec.Token()
	if err != nil {
		return xerrors.Wrapf(errShape, "%s: %v", path, err)
	}
	if tok == nil {
		return xerrors.Wrapf(errShape, "%s: null は書けません", path)
	}
	delim, ok := tok.(json.Delim)
	if !ok {
		return nil
	}

	switch delim {
	case '{':
		var allowed map[string]bool
		switch {
		case path == "$":
			allowed = controlKeys
		case rulePath.MatchString(path):
			allowed = ruleKeys
		default:
			return xerrors.Wrapf(errShape, "%s: オブジェクトは置けません", path)
		}
		seen := map[string]bool{}
		for dec.More() {
			keyTok, err := dec.Token()
			if err != nil {
				return xerrors.Wrapf(errShape, "%s: %v", path, err)
			}
			key, _ := keyTok.(string)
			if !allowed[key] {
				return xerrors.Wrapf(errShape, "%s: 鍵 %q は宣言の鍵ではありません", path, key)
			}
			if seen[key] {
				return xerrors.Wrapf(errShape, "%s: 鍵 %q が重複しています", path, key)
			}
			seen[key] = true
			if err := scanKeys(dec, path+"."+key); err != nil {
				return err
			}
		}
	case '[':
		for i := 0; dec.More(); i++ {
			if err := scanKeys(dec, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	}

	if _, err := dec.Token(); err != nil {
		return xerrors.Wrapf(errShape, "%s: %v", path, err)
	}

	return nil
}

func deref(p *string) string {
	if p == nil {
		return ""
	}

	return *p
}

// derefSlice は、省いた配列を nil に、書いた配列（空を含む）をそのまま返します。空の env は検査が落とす。
func derefSlice(p *[]string) []string {
	if p == nil {
		return nil
	}

	return *p
}
