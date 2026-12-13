// Package conftestrule は、Conftest が判定の規則として評価する規則の名前と、`opa parse` の構文木からその名前の規則を
// 読む判定を持ちます。名前の正本は Conftest の policy/engine.go の warningRegex と failureRegex で、版は mise.toml の
// aqua:open-policy-agent/conftest です。
package conftestrule

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// Names は、Conftest が判定に読む規則の名前の接頭辞を、正規表現の選択肢として並べたものです。
const Names = "deny|violation|warn"

// ErrParse は、`opa parse` の出力から規則を読めないことを表します。
var ErrParse = xerrors.New("rego の構文木を読めません")

var name = regexp.MustCompile(`^(?:` + Names + `)(?:_[A-Za-z0-9]+)*$`)

type module struct {
	Package *json.RawMessage `json:"package"`
	Rules   []struct {
		Head struct {
			Ref []struct {
				Type  string `json:"type"`
				Value any    `json:"value"`
			} `json:"ref"`
			Location *struct {
				Row int `json:"row"`
			} `json:"location"`
		} `json:"head"`
	} `json:"rules"`
	Errors []struct {
		Message  string `json:"message"`
		Location *struct {
			Row int `json:"row"`
		} `json:"location"`
	} `json:"errors"`
}

// Rows は、`opa parse --format json --json-include locations` の出力から、トップレベルの規則のうち、名前（参照の頭）が Conftest の判定の
// 規則の名前に当たるものの行（1始まり）を返します。構文の誤り、package の無い出力、規則が1つも無い出力、位置や名前を
// 欠く（空の名前を含む）規則は ErrParse です —— どれも、規則を読まないまま0件と答える形になる。
func Rows(parsed []byte) ([]int, error) {
	var m module
	if err := json.Unmarshal(parsed, &m); err != nil {
		return nil, xerrors.Wrapf(ErrParse, "%v", err)
	}
	if len(m.Errors) > 0 {
		var msgs []string
		for _, e := range m.Errors {
			row := 0
			if e.Location != nil {
				row = e.Location.Row
			}
			msgs = append(msgs, fmt.Sprintf("%d 行: %s", row, e.Message))
		}

		return nil, xerrors.Wrap(ErrParse, strings.Join(msgs, "; "))
	}
	if m.Package == nil {
		return nil, xerrors.Wrap(ErrParse, "package がありません")
	}
	if len(m.Rules) == 0 {
		return nil, xerrors.Wrap(ErrParse, "規則が1つもありません")
	}
	var rows []int
	for i, r := range m.Rules {
		if len(r.Head.Ref) == 0 || r.Head.Location == nil || r.Head.Location.Row < 1 {
			return nil, xerrors.Wrapf(ErrParse, "%d 番目の規則の名前か位置がありません", i+1)
		}
		head, ok := r.Head.Ref[0].Value.(string)
		if r.Head.Ref[0].Type != "var" || !ok || head == "" {
			return nil, xerrors.Wrapf(ErrParse, "%d 番目の規則の名前（参照の頭）が空でない変数ではありません", i+1)
		}
		if name.MatchString(head) {
			rows = append(rows, r.Head.Location.Row)
		}
	}

	return rows, nil
}
