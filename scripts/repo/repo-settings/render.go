package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"slices"
	"strings"

	"scripts/lib/xerrors"
)

// jsonParseFormat は、JSON を読めなかった誤りの文の書式。
const jsonParseFormat = "JSON の解釈: %v"

const (
	rulePullRequest  = "pull_request"
	ruleStatusChecks = "required_status_checks"
)

var (
	errRegion        = xerrors.New("宣言の生成する区間を1つに定められません")
	errRulesetPolicy = xerrors.New("保護設定の宣言が ADR-0603 の要求を満たしません")
)

// literalKeyChars は、宣言のキーに使える文字。ruleset の API のキーはどれもこの範囲に収まる。
const literalKeyChars = "abcdefghijklmnopqrstuvwxyz0123456789_"

// arrayElement は、[walkValue] の path で配列の要素を表す1段。
const arrayElement = "[]"

// 宣言の生成する区間（配列）の、最上位からの path。
var (
	includePath  = []string{"conditions", "ref_name", "include"}
	contextsPath = []string{"rules", arrayElement, "parameters", ruleStatusChecks}
)

type regionSpan struct {
	start, end int
	indent     string
}

// locateRegion は src の target の配列の位置を返します。
// どの階層でもキーの重複と [literalKeyChars] の外の文字を拒む —— encoding/json は大文字小文字の違うキーも同じ欄へ
// 読み、後の値を黙って採るので、検査した値と GitHub へ送る値が食い違う。
func locateRegion(src []byte, target []string) (regionSpan, error) {
	w := regionWalker{dec: json.NewDecoder(bytes.NewReader(src)), src: src, target: target}
	if err := w.walkValue(nil); err != nil {
		return regionSpan{}, err
	}
	if _, err := w.dec.Token(); !xerrors.Is(err, io.EOF) {
		return regionSpan{}, xerrors.Wrap(errRegion, "値の後に余分な内容があります")
	}
	if len(w.spans) != 1 {
		return regionSpan{}, xerrors.Wrapf(errRegion, "%s が %d 件見つかりました", strings.Join(target, "."), len(w.spans))
	}
	return w.spans[0], nil
}

type regionWalker struct {
	dec    *json.Decoder
	src    []byte
	target []string
	spans  []regionSpan
}

func (w *regionWalker) token() (json.Token, error) {
	tok, err := w.dec.Token()
	if err != nil {
		return nil, xerrors.Wrapf(errRegion, jsonParseFormat, err)
	}
	return tok, nil
}

// walkValue は、path に在る次の値を1つ読みます。
func (w *regionWalker) walkValue(path []string) error {
	keyEnd := int(w.dec.InputOffset())
	tok, err := w.token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	target := slices.Equal(path, w.target)
	if target && delim != '[' {
		return xerrors.Wrapf(errRegion, "%s が配列ではありません", strings.Join(path, "."))
	}
	if !ok {
		return nil
	}
	start := int(w.dec.InputOffset()) - 1
	if delim == '{' {
		err = w.walkObject(path)
	} else {
		err = w.walkArray(path)
	}
	if err != nil {
		return err
	}
	if _, err := w.token(); err != nil {
		return err
	}
	if target {
		w.spans = append(w.spans, regionSpan{start: start, end: int(w.dec.InputOffset()), indent: lineIndent(w.src, keyEnd)})
	}
	return nil
}

func (w *regionWalker) walkObject(path []string) error {
	keys := map[string]bool{}
	for w.dec.More() {
		tok, err := w.token()
		if err != nil {
			return err
		}
		key, _ := tok.(string)
		if strings.Trim(key, literalKeyChars) != "" {
			return xerrors.Wrapf(errRegion, "キー %q（%s）に、英小文字・数字・_ でない文字があります", key, strings.Join(path, "."))
		}
		if keys[key] {
			return xerrors.Wrapf(errRegion, "キー %q が %s で重複しています", key, strings.Join(path, "."))
		}
		keys[key] = true
		if err := w.walkValue(append(slices.Clone(path), key)); err != nil {
			return err
		}
	}
	return nil
}

func (w *regionWalker) walkArray(path []string) error {
	for w.dec.More() {
		if err := w.walkValue(append(slices.Clone(path), arrayElement)); err != nil {
			return err
		}
	}
	return nil
}

func lineIndent(src []byte, offset int) string {
	line := src[bytes.LastIndexByte(src[:offset], '\n')+1 : offset]
	return string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
}

// renderRegion は src の target の区間を value で置き換えた内容を返します。区間の外のバイトは変えません。
func renderRegion(src []byte, target []string, value any) ([]byte, error) {
	span, err := locateRegion(src, target)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent(span.indent, "  ")
	if err := enc.Encode(value); err != nil {
		return nil, xerrors.Wrapf(errRegion, "%s の生成: %v", strings.Join(target, "."), err)
	}
	return slices.Concat(src[:span.start], bytes.TrimRight(buf.Bytes(), "\n"), src[span.end:]), nil
}

// verifyRegions は、書き換えた内容をデコードし直し、対象と required の一覧が include と checks に等しいことを
// 確かめます。区間の位置の計算とは別の経路で、生成の結果を突き合わせる（ADR-0702 決定15）。
func verifyRegions(rendered []byte, include []string, checks []statusCheck) error {
	gotInclude, err := decodeInclude(rendered)
	if err != nil {
		return xerrors.Wrap(err, "書き換えた内容")
	}
	if !slices.Equal(gotInclude, include) {
		return xerrors.Wrapf(errRegion, "書き換えた include %v が、宣言の %v と一致しません", gotInclude, include)
	}
	gotChecks, err := decodeStatusChecks(rendered)
	if err != nil {
		return xerrors.Wrap(err, "書き換えた内容")
	}
	if !slices.Equal(gotChecks, checks) {
		return xerrors.Wrapf(errRegion, "書き換えた required の context %v が、宣言の %v と一致しません", gotChecks, checks)
	}
	return nil
}

type rulesetRule struct {
	Type       string         `json:"type"`
	Parameters map[string]any `json:"parameters"`
}

// githubActionsAppID は、GitHub Actions の app の ID（`gh api /apps/github-actions`）。
const githubActionsAppID = 15368

// requiredRules は、どの ruleset も自分で持たなければならないルール（ADR-0603 決定23・26・35）。
var requiredRules = []string{"deletion", "non_fast_forward", rulePullRequest, ruleStatusChecks}

// rulesetPolicyDecl は、[checkRuleset] が見る ruleset の宣言の欄。
type rulesetPolicyDecl struct {
	Name        string `json:"name"`
	Target      string `json:"target"`
	Enforcement string `json:"enforcement"`
	Conditions  struct {
		RefName struct {
			Exclude *[]string `json:"exclude"`
		} `json:"ref_name"`
	} `json:"conditions"`
	BypassActors *[]any        `json:"bypass_actors"`
	Rules        []rulesetRule `json:"rules"`
}

// checkRuleset は、人が書く宣言が ADR-0603 決定21-23・26・35 の検査項目を満たすかを確かめます。
// enforcement・target・exclude も課す —— 緩めると、保護対象にどのルールも効かなくなる。
// name は突合のキーなので、ファイル名から .json を除いた名前と一致させる。
func checkRuleset(src []byte, spec rulesetSpec) error {
	var decl rulesetPolicyDecl
	if err := json.Unmarshal(src, &decl); err != nil {
		return xerrors.Wrapf(errRulesetPolicy, jsonParseFormat, err)
	}
	problems := rulesetShapeProblems(decl, spec.name)
	rules, dups := rulesetRulesByType(decl.Rules)
	problems = append(problems, dups...)
	for _, t := range requiredRules {
		if _, ok := rules[t]; !ok {
			problems = append(problems, "ルール "+t+" がありません")
		}
	}
	if pr, ok := rules[rulePullRequest]; ok {
		problems = append(problems, pullRequestProblems(pr)...)
	}
	if rsc, ok := rules[ruleStatusChecks]; ok {
		problems = append(problems, statusCheckProblems(rsc, spec.role)...)
	}
	if len(problems) > 0 {
		return xerrors.Wrapf(errRulesetPolicy, "%s", strings.Join(problems, "; "))
	}
	return nil
}

// rulesetShapeProblems は、rules のほかの欄（name・target・enforcement・exclude・bypass_actors）が要求を満たさない
// ものを、その順に返します。name は want と等しいことを課す。
func rulesetShapeProblems(decl rulesetPolicyDecl, want string) []string {
	var problems []string
	if decl.Name != want {
		problems = append(problems, fmt.Sprintf("name が %q ではありません", want))
	}
	if decl.Target != "branch" {
		problems = append(problems, `target が "branch" ではありません`)
	}
	if decl.Enforcement != "active" {
		problems = append(problems, `enforcement が "active" ではありません`)
	}
	if e := decl.Conditions.RefName.Exclude; e == nil || len(*e) != 0 {
		problems = append(problems, "conditions.ref_name.exclude が空の配列ではありません")
	}
	if decl.BypassActors == nil || len(*decl.BypassActors) != 0 {
		problems = append(problems, "bypass_actors が空の配列ではありません")
	}
	return problems
}

// rulesetRulesByType は、ルールの parameters を type から引ける形にし、2件以上在った type の所見を返します。同じ
// type が重なれば後のものを引く。
func rulesetRulesByType(list []rulesetRule) (map[string]map[string]any, []string) {
	rules := map[string]map[string]any{}
	var problems []string
	for _, r := range list {
		if _, dup := rules[r.Type]; dup {
			problems = append(problems, "ルール "+r.Type+" が2件以上あります")
		}
		rules[r.Type] = r.Parameters
	}
	return rules, problems
}

// statusCheckProblems は、required_status_checks のルールの parameters rsc が、区分 role の要求を満たさない欄を返します
// （ADR-0603 決定35）。作成時に課さないのは線だけで、デプロイブランチには作成時も課し、宛先の先頭への追従（strict）は
// 求めない。省略も拒む。context の一覧は生成する区間なので、ここでは見ない。
func statusCheckProblems(rsc map[string]any, role string) []string {
	var problems []string
	if onLine := role == roleLine; rsc["do_not_enforce_on_create"] != onLine {
		problems = append(problems, fmt.Sprintf("required_status_checks の do_not_enforce_on_create が %t ではありません", onLine))
	}
	if role == roleDeploy && rsc["strict_required_status_checks_policy"] != false {
		problems = append(problems, "required_status_checks の strict_required_status_checks_policy が false ではありません")
	}
	return problems
}

// pullRequestProblems は、pull_request のルールの parameters pr が ADR-0603 の要求を満たさない欄を返します。
func pullRequestProblems(pr map[string]any) []string {
	var problems []string
	if pr["required_review_thread_resolution"] != true {
		problems = append(problems, "pull_request の required_review_thread_resolution が true ではありません")
	}
	if pr["require_code_owner_review"] != true {
		problems = append(problems, "pull_request の require_code_owner_review が true ではありません")
	}
	if !reflect.DeepEqual(pr["allowed_merge_methods"], []any{"merge"}) {
		problems = append(problems, `pull_request の allowed_merge_methods が ["merge"] ではありません`)
	}
	if n, ok := pr["required_approving_review_count"].(float64); !ok || n != math.Trunc(n) || n < 1 {
		problems = append(problems, "pull_request の required_approving_review_count が1以上の整数ではありません")
	}
	return problems
}
