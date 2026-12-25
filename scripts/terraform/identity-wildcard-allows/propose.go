package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"scripts/lib/xerrors"
)

var errInput = xerrors.New("identity root の plan を読めません")

const (
	policyPrefix = "module.deployment_identity.module.github_oidc."
	delimiters   = ":/-.*"
)

// statement は、plan の policy 文書の1文のうち、組と比べる欄だけを持つ。
type statement struct {
	Sid         string          `json:"Sid"`
	Effect      string          `json:"Effect"`
	Action      json.RawMessage `json:"Action"`
	NotAction   json.RawMessage `json:"NotAction"`
	Resource    json.RawMessage `json:"Resource"`
	NotResource json.RawMessage `json:"NotResource"`
	Condition   json.RawMessage `json:"Condition"`
}

type planFile struct {
	ResourceChanges *[]struct {
		Address string `json:"address"`
		Type    string `json:"type"`
		Change  struct {
			Actions []string       `json:"actions"`
			After   map[string]any `json:"after"`
		} `json:"change"`
	} `json:"resource_changes"`
}

// readStatements は、root の plan の github-oidc の policy の文を、相対の address と Sid ごとに返します。
func readStatements(dir, root string) (map[string][]statement, error) {
	path := filepath.Join(dir, root+".json")

	tree, err := os.OpenRoot(dir)
	if err != nil {
		return nil, xerrors.Wrapf(errInput, causeFormat, dir, err)
	}
	defer func() { _ = tree.Close() }()

	raw, err := tree.ReadFile(root + ".json")
	if err != nil {
		return nil, xerrors.Wrapf(errInput, causeFormat, path, err)
	}

	var plan planFile
	if err := json.Unmarshal(raw, &plan); err != nil {
		return nil, xerrors.Wrapf(errInput, causeFormat, path, err)
	}

	if plan.ResourceChanges == nil {
		return nil, xerrors.Wrapf(errInput, "%s に resource_changes がありません", path)
	}

	out := map[string][]statement{}

	for _, rc := range *plan.ResourceChanges {
		if !hasOIDCPolicyDocument(rc.Type, rc.Address, rc.Change.Actions) {
			continue
		}

		sts, err := policyStatements(path, rc.Address, rc.Change.After)
		if err != nil {
			return nil, err
		}

		addr := strings.TrimPrefix(rc.Address, policyPrefix)
		for _, st := range sts {
			key := addr + "\x00" + st.Sid
			out[key] = append(out[key], st)
		}
	}

	return out, nil
}

// hasOIDCPolicyDocument は、resource_changes の1件が、github-oidc の下の policy で、変更の後に policy の文書を持つかを返します。
// 消す変更と管理から外す変更だけは、文書を持たない。
func hasOIDCPolicyDocument(typ, address string, actions []string) bool {
	if (typ != "aws_iam_policy" && typ != "aws_iam_role_policy") || !strings.HasPrefix(address, policyPrefix) {
		return false
	}

	return !slices.Equal(actions, []string{"delete"}) && !slices.Equal(actions, []string{"forget"})
}

// policyStatements は、plan の path の address の変更の後の値 after から policy の文書を読み、その文を返します。
// 文書が文字列でないか、JSON として読めないか、Statement が1つ以上の文でなければ errInput です。
func policyStatements(path, address string, after map[string]any) ([]statement, error) {
	doc, ok := after["policy"].(string)
	if !ok {
		return nil, xerrors.Wrapf(errInput, "%s: %s の policy が文字列として読めません", path, address)
	}

	var parsed struct {
		Statement json.RawMessage `json:"Statement"`
	}
	if err := json.Unmarshal([]byte(doc), &parsed); err != nil {
		return nil, xerrors.Wrapf(errInput, "%s: %s の policy: %v", path, address, err)
	}

	var sts []statement
	if err := unmarshalOneOrMany(parsed.Statement, &sts); err != nil || len(sts) == 0 || string(parsed.Statement) == "null" {
		return nil, xerrors.Wrapf(errInput, "%s: %s の Statement を文として読めません", path, address)
	}

	return sts, nil
}

func unmarshalOneOrMany[T any](raw json.RawMessage, out *[]T) error {
	if len(raw) > 0 && raw[0] == '[' {
		return json.Unmarshal(raw, out)
	}

	var one T
	if err := json.Unmarshal(raw, &one); err != nil {
		return err
	}

	*out = []T{one}

	return nil
}

// template は、ARN の root ごとの値を記号へ戻します。値は区切り（`:` `/` `-` `.` `*` と両端）に挟まれた所だけを、長い値から
// 置き換え、partition は ARN の2つ目の欄だけを置き換える。戻した結果を同じ値で展開して元に戻らなければ、案として出さない（曖昧）。
// 区切りに挟まれた同じ綴りの固定の語は記号になりうるので、案を採るかは人が決める。
func template(arn string, values map[string]string) (string, bool) {
	keys := make([]string, 0, len(values))
	for k := range values {
		if k != "partition" {
			keys = append(keys, k)
		}
	}

	sort.Slice(keys, func(i, j int) bool {
		if len(values[keys[i]]) != len(values[keys[j]]) {
			return len(values[keys[i]]) > len(values[keys[j]])
		}

		return keys[i] < keys[j]
	})

	t := arn
	if p, ok := values["partition"]; ok {
		t = strings.Replace(t, "arn:"+p+":", "arn:{partition}:", 1)
	}

	for _, k := range keys {
		if values[k] != "" {
			t = replaceBounded(t, values[k], "{"+k+"}")
		}
	}

	return t, expand(t, values) == arn
}

// replaceBounded は、s の中の old のうち、前後が区切りか両端であるものだけを repl に置き換えます。
func replaceBounded(s, old, repl string) string {
	var b strings.Builder

	last := 0
	for pos := 0; pos <= len(s)-len(old); {
		j := strings.Index(s[pos:], old)
		if j < 0 {
			break
		}

		i, end := pos+j, pos+j+len(old)
		if (i == 0 || strings.IndexByte(delimiters, s[i-1]) >= 0) && (end == len(s) || strings.IndexByte(delimiters, s[end]) >= 0) {
			b.WriteString(s[last:i] + repl)
			last, pos = end, end
		} else {
			pos = i + 1
		}
	}

	b.WriteString(s[last:])

	return b.String()
}

func expand(t string, values map[string]string) string {
	for k, v := range values {
		t = strings.ReplaceAll(t, "{"+k+"}", v)
	}

	return t
}

// observed は、root の文から、Resource を記号へ戻した組の案を作ります。
func observed(st statement, address string, values map[string]string) (combo, error) {
	c, err := raw(st, address)
	if err != nil {
		return combo{}, err
	}

	for i, r := range c.Resources {
		t, ok := template(r, values)
		if !ok {
			return combo{}, xerrors.Newf("Resource %s を記号へ一意に戻せません", r)
		}

		c.Resources[i] = t
	}

	slices.Sort(c.Resources)
	c.Resources = slices.Compact(c.Resources)

	return c, nil
}

func sameCombo(a, b combo) bool {
	return slices.Equal(a.Actions, b.Actions) && slices.Equal(a.Resources, b.Resources) &&
		strings.TrimSpace(string(a.Condition)) == strings.TrimSpace(string(b.Condition))
}

func declaredCombo(d decl, r row) (combo, bool) {
	cs := d.S3ObjectStatements
	if r.Basis != s3ObjectBasis {
		cs = d.ExceptionRows[r.Basis]
	}

	for _, c := range cs {
		if c.Address == r.Address && c.Sid == r.Sid {
			return c, true
		}
	}

	return combo{}, false
}

// propose は、確定した行は宣言の組を root ごとに展開して plan の文と比べた差を、直す途中の行は plan の文を記号へ戻した組の案を出します。
// 宣言は書かない。案を採るかは人が決める。
func propose(root, inputs string, out io.Writer) error {
	d, err := loadDecl(root)
	if err != nil {
		return err
	}

	plans := map[string]map[string][]statement{}

	for _, r := range d.Roots {
		sts, err := readStatements(inputs, r)
		if err != nil {
			return err
		}

		plans[r] = sts
	}

	var diffs, candidates []string

	for _, r := range d.Statements {
		if confirmedRow(d, r) {
			for _, problem := range compareRow(d, plans, r) {
				diffs = append(diffs, fmt.Sprintf("- %s の %s（basis %s）: %s", r.Address, r.Sid, r.Basis, problem))
			}

			continue
		}

		got, problem := observeRow(d, plans, r)
		if problem != "" {
			diffs = append(diffs, fmt.Sprintf("- %s の %s（%s）: %s", r.Address, r.Sid, r.Basis, problem))

			continue
		}

		line, _ := json.Marshal(got)
		candidates = append(candidates, fmt.Sprintf("- %s の %s（%s）: %s", r.Address, r.Sid, r.Basis, line))
	}

	var b strings.Builder

	fmt.Fprintf(&b, "# 宣言 deployment_identity_wildcard_allows と identity root の plan（%d root）\n\n", len(d.Roots))
	listOr := func(xs []string, none string) string {
		if len(xs) == 0 {
			return none + "\n"
		}

		return strings.Join(xs, "\n") + "\n"
	}

	b.WriteString("## 確定した行の、宣言との差\n\n" + listOr(diffs, "差はありません。") + "\n")
	b.WriteString("## 直す途中の行の、組の案（採るときは、例外表の行か S3 object を人が決めて宣言へ移す）\n\n" + listOr(candidates, "案はありません。"))

	_, err = io.WriteString(out, b.String())

	return err
}

func confirmedRow(d decl, r row) bool {
	if r.Basis == s3ObjectBasis {
		return true
	}

	_, ok := d.ExceptionRows[r.Basis]

	return ok
}

// compareRow は、確定した行の宣言の組を各 root の値で展開し、その root の plan の文と比べた差を返します。
// plan の側を記号へ戻して比べない（固定の値と記号を取り違える）。
func compareRow(d decl, plans map[string]map[string][]statement, r row) []string {
	want, ok := declaredCombo(d, r)
	if !ok {
		return []string{"宣言に組がありません"}
	}

	var problems []string

	for _, root := range r.Roots {
		sts := plans[root][r.Address+"\x00"+r.Sid]
		if len(sts) != 1 {
			problems = append(problems, fmt.Sprintf("%s の文が %d 件です（1件を期待）", root, len(sts)))

			continue
		}

		got, err := raw(sts[0], r.Address)
		if err != nil {
			problems = append(problems, fmt.Sprintf(causeFormat, root, err))

			continue
		}

		exp := combo{Address: want.Address, Sid: want.Sid, Condition: json.RawMessage("null")}
		for _, a := range want.Actions {
			exp.Actions = append(exp.Actions, strings.ToLower(a))
		}

		for _, t := range want.Resources {
			exp.Resources = append(exp.Resources, expand(t, d.RootValues[root]))
		}

		slices.Sort(exp.Actions)
		slices.Sort(exp.Resources)
		exp.Actions = slices.Compact(exp.Actions)
		exp.Resources = slices.Compact(exp.Resources)

		if !sameCombo(exp, got) {
			line, _ := json.Marshal(got)
			problems = append(problems, fmt.Sprintf("%s の plan の文が組と違います。plan: %s", root, line))
		}
	}

	return problems
}

// raw は、文を記号へ戻さずに比べる形にします。
func raw(st statement, address string) (combo, error) {
	if len(st.NotAction) > 0 || len(st.NotResource) > 0 {
		return combo{}, xerrors.Wrapf(errInput, "%s は NotAction か NotResource を持ち、組にできません", st.Sid)
	}

	var actions, resources []string
	if err := unmarshalOneOrMany(st.Action, &actions); err != nil || len(actions) == 0 || slices.Contains(actions, "") {
		return combo{}, xerrors.Wrapf(errInput, "%s の Action: %v", st.Sid, err)
	}

	if err := unmarshalOneOrMany(st.Resource, &resources); err != nil || len(resources) == 0 || slices.Contains(resources, "") {
		return combo{}, xerrors.Wrapf(errInput, "%s の Resource: %v", st.Sid, err)
	}

	for i := range actions {
		actions[i] = strings.ToLower(actions[i])
	}

	slices.Sort(actions)
	slices.Sort(resources)
	actions = slices.Compact(actions)
	resources = slices.Compact(resources)

	// キーの無い Condition だけを null にする。null の値を持つキーは、Policy Test がキーの欠けとして扱わない。
	cond := json.RawMessage("null")
	if len(st.Condition) > 0 {
		cond = st.Condition
	}

	if string(st.Condition) == "null" {
		cond = json.RawMessage(`"Condition のキーが null の値を持ちます"`)
	}

	if st.Effect != "Allow" {
		cond = json.RawMessage(`"Effect が Allow ではありません"`)
	}

	return combo{Address: address, Sid: st.Sid, Actions: actions, Resources: resources, Condition: cond}, nil
}

// prefixed は、Policy Test が数える接頭辞の ARN か（単独の * でなく * を含み、region の欄だけが * のものを除く）を返します。
func prefixed(r string) bool {
	if r == "*" || !strings.Contains(r, "*") {
		return false
	}

	parts := strings.Split(r, ":")
	regionOnly := len(parts) >= 6 && parts[0] == "arn" && parts[3] == "*" &&
		!strings.Contains(strings.Join(append(slices.Clone(parts[:3]), parts[4]), ":"), "*") &&
		!strings.Contains(strings.Join(parts[5:], ":"), "*")

	return !regionOnly
}

// observeRow は、行の全 root の文から組の案を作ります。root の間で組が違うか、文がちょうど1つでなければ、理由を返す。
func observeRow(d decl, plans map[string]map[string][]statement, r row) (combo, string) {
	var first combo

	for i, root := range r.Roots {
		sts := plans[root][r.Address+"\x00"+r.Sid]
		if len(sts) != 1 {
			return combo{}, fmt.Sprintf("%s の文が %d 件です（1件を期待）", root, len(sts))
		}

		// 数えるかは、記号へ戻す前の ARN で決める（戻すと ARN の欄の数が変わりうる）。
		plain, err := raw(sts[0], r.Address)
		if err != nil {
			return combo{}, fmt.Sprintf(causeFormat, root, err)
		}

		if string(plain.Condition) != "null" {
			return combo{}, root + " の文が Condition の無い Allow ではありません（組にできない）"
		}

		if !slices.ContainsFunc(plain.Resources, prefixed) {
			return combo{}, root + " の文が接頭辞の ARN を持ちません（宣言から外す行）"
		}

		c, err := observed(sts[0], r.Address, d.RootValues[root])
		if err != nil {
			return combo{}, fmt.Sprintf(causeFormat, root, err)
		}

		if i == 0 {
			first = c
		} else if !sameCombo(first, c) {
			return combo{}, fmt.Sprintf("root の間で組が違います（%s と %s）", r.Roots[0], root)
		}
	}

	return first, ""
}
