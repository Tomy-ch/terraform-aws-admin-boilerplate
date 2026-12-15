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

const (
	controlVersion = 1
	actionAllow    = "allow"
	actionDeny     = "deny"
	actionApprove  = "approve"
	actionCount    = "count"
	phasePlan      = "plan"
	phaseApply     = "apply"
)

type control struct {
	Version int
	Rules   []rule
}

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

func readControl(path string) (control, error) {
	src, err := readFile(path)
	if err != nil {
		return control{}, err
	}

	return decodeControl(src)
}

// readFile は、入力のファイルを、そのディレクトリを根にした os.Root の中で読みます。読めなければ errRead です。
func readFile(path string) ([]byte, error) {
	file := filepath.Clean(path)
	root, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		return nil, xerrors.Wrapf(errRead, "%v", err)
	}
	defer func() { _ = root.Close() }()
	src, err := root.ReadFile(filepath.Base(file))
	if err != nil {
		return nil, xerrors.Wrapf(errRead, "%v", err)
	}

	return src, nil
}

func decodeControl(src []byte) (control, error) {
	if err := scanKeys(json.NewDecoder(bytes.NewReader(src)), "$", controlKeysAt); err != nil {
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

// controlKeysAt は、制御ファイルの path のオブジェクトが持てる鍵を返します。オブジェクトを置けない path は偽です。
func controlKeysAt(path string) (map[string]bool, bool) {
	switch {
	case path == "$":
		return controlKeys, true
	case rulePath.MatchString(path):
		return ruleKeys, true
	}

	return nil, false
}

// `encoding/json` の `Decode` は重複キーを後勝ちで処理し、構造体のフィールド名を大文字小文字を区別せず照合する。ポインタ項目の `null` と省略も区別できないため、デコード前にトークンを検査する。
// keysAt は、path のオブジェクトが持てる鍵を返し、オブジェクトを置けない path では偽を返す。
func scanKeys(dec *json.Decoder, path string, keysAt func(string) (map[string]bool, bool)) error {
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
		allowed, ok := keysAt(path)
		if !ok {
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
			if err := scanKeys(dec, path+"."+key, keysAt); err != nil {
				return err
			}
		}
	case '[':
		for i := 0; dec.More(); i++ {
			if err := scanKeys(dec, fmt.Sprintf("%s[%d]", path, i), keysAt); err != nil {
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

// `env` の省略は全環境を表すため、明示した空配列と区別する。
func derefSlice(p *[]string) []string {
	if p == nil {
		return nil
	}

	return *p
}
