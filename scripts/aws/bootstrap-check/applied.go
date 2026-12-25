package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"slices"

	"scripts/lib/xerrors"
)

// applied-permissions は、identity root の apply の後に、統制の policy の構造（terraform_data.policy_structures）の
// policy ごとに、実際の既定の版の本文が構造と同じ値で、state の付与先の role に付いていることを確かめる。plan の時点で
// 作る組織の資源の ARN が決まらず、PR の確かめが本文の一部だけを見た分を、apply の後に照らす。apply は済んでいるので、不一致は「権限が実際とずれている」として出す。

// typeRoleAttachment は、role への個別の managed policy の付与。
const typeRoleAttachment = "aws_iam_role_policy_attachment"

var errAppliedInput = xerrors.New("apply の後の state の JSON を読めません")

type appliedOptions struct {
	state   string
	decl    string
	project string
	region  string
}

func parseAppliedArgs(args []string) (appliedOptions, error) {
	fs := flag.NewFlagSet("applied-permissions", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var o appliedOptions

	fs.StringVar(&o.state, "state", "", "")
	fs.StringVar(&o.decl, "decl", "", "")
	fs.StringVar(&o.project, "project", "", "")
	fs.StringVar(&o.region, "region", "", "")

	if err := fs.Parse(args); err != nil {
		return appliedOptions{}, xerrors.Wrap(errUsage, err.Error())
	}

	if fs.NArg() != 0 || o.state == "" || o.decl == "" || o.project == "" || o.region == "" {
		return appliedOptions{}, errUsage
	}

	return o, nil
}

// stateResource は、`terraform show -json` の state の managed resource の1件。
type stateResource struct {
	address string
	typ     string
	values  map[string]any
}

// readStateResources は、state の JSON の values の root_module と、子の module（入れ子を含む）の managed resource。
func readStateResources(data []byte) ([]stateResource, error) {
	top, ok := decodeObject(data)
	if !ok {
		return nil, errAppliedInput
	}

	root, ok := at(top, "values", "root_module").(map[string]any)
	if !ok {
		return nil, xerrors.Wrap(errAppliedInput, "values.root_module がありません")
	}

	var out []stateResource

	if err := collectStateResources(root, &out); err != nil {
		return nil, err
	}

	return out, nil
}

// collectStateResources は、module m の managed resource と、子の module（入れ子を含む）のそれを、この順に out へ足す。
// 在る欄は読み切る。読めない欄や要素を捨てると、照合する resource の不在と区別できない。
func collectStateResources(m map[string]any, out *[]stateResource) error {
	resources, err := moduleStateResources(m)
	if err != nil {
		return err
	}

	*out = append(*out, resources...)

	children, ok := m["child_modules"].([]any)
	if raw, present := m["child_modules"]; present && !ok {
		return xerrors.Wrapf(errAppliedInput, "child_modules が配列ではない（%T）", raw)
	}

	for i, c := range children {
		cm, ok := c.(map[string]any)
		if !ok {
			return xerrors.Wrapf(errAppliedInput, "child_modules の %d 番目が object ではない", i)
		}

		if err := collectStateResources(cm, out); err != nil {
			return err
		}
	}

	return nil
}

// moduleStateResources は、module m の resources のうち managed のもの（子の module を含まない）。
func moduleStateResources(m map[string]any) ([]stateResource, error) {
	list, ok := m["resources"].([]any)
	if raw, present := m["resources"]; present && !ok {
		return nil, xerrors.Wrapf(errAppliedInput, "resources が配列ではない（%T）", raw)
	}

	var out []stateResource

	for i, raw := range list {
		r, managed, err := stateResourceOf(i, raw)
		if err != nil {
			return nil, err
		}

		if managed {
			out = append(out, r)
		}
	}

	return out, nil
}

// stateResourceOf は、resources の i 番目の要素 raw を読む。managed でなければ false を返す。
func stateResourceOf(i int, raw any) (stateResource, bool, error) {
	r, ok := raw.(map[string]any)
	if !ok {
		return stateResource{}, false, xerrors.Wrapf(errAppliedInput, "resources の %d 番目が object ではない", i)
	}

	address, _ := r["address"].(string)
	typ, _ := r["type"].(string)
	mode, _ := r["mode"].(string)

	if address == "" || typ == "" || mode == "" {
		return stateResource{}, false, xerrors.Wrapf(errAppliedInput, "resources の %d 番目の address・type・mode が文字列ではない", i)
	}

	if mode != "managed" {
		return stateResource{}, false, nil
	}

	values, ok := r["values"].(map[string]any)
	if !ok {
		return stateResource{}, false, xerrors.Wrapf(errAppliedInput, "%s の values が object ではない", address)
	}

	return stateResource{address: address, typ: typ, values: values}, true, nil
}

// appliedFinding は、照らした1件の結果。
type appliedFinding struct {
	line string
	ng   bool
}

func checkAppliedPermissions(o appliedOptions, out io.Writer, d deps) error {
	if _, err := awsProfile(d.getenv); err != nil {
		return err
	}

	raw, err := d.readFile(o.state)
	if err != nil {
		return xerrors.Wrap(errAppliedInput, o.state)
	}

	resources, err := readStateResources(raw)
	if err != nil {
		return err
	}

	declRaw, err := d.readFile(o.decl)
	if err != nil {
		return xerrors.Wrap(errPlanPermDecl, o.decl)
	}

	structures, err := readStructureDecl(declRaw)
	if err != nil {
		return err
	}

	q := newQuery(d.aws, o.region)
	q.terse = true

	n := newNames(verifyOptions{project: o.project, region: o.region}, "")

	findings, err := appliedFindings(q, resources, structures, n)
	if err != nil {
		return err
	}

	ng := 0

	for _, f := range findings {
		mark := "ok  "
		if f.ng {
			mark = "NG  "
			ng++
		}

		fmt.Fprintln(out, mark+f.line)
	}

	fmt.Fprintf(out, "# 結果: %d 件のうち NG %d 件\n", len(findings), ng)

	if ng > 0 {
		fmt.Fprintln(out, "# apply は済みました。CI の role の実際の権限が、apply した構造とずれています（種類は上の NG の行）")

		return errMismatch
	}

	return nil
}

// appliedFindings は、宣言（policy_structures）の policy ごとに、実際の本文と付与を照らす。宣言の policy が1つも無ければ、
// 構造の resource が state に無いことを照らす。構造の resource・key の欠落と、宣言に無い key も NG にする。
func appliedFindings(q *query, resources []stateResource, structures structureDecl, n names) ([]appliedFinding, error) {
	idx := slices.IndexFunc(resources, func(r stateResource) bool { return r.address == structures.structure })

	if len(structures.policies) == 0 {
		if idx >= 0 {
			return []appliedFinding{{line: "構造を持つ policy の宣言が無いのに、構造（" + structures.structure + "）が state に在る", ng: true}}, nil
		}

		return []appliedFinding{{line: "構造を持つ policy の宣言が無く、構造（" + structures.structure + "）も state に無い"}}, nil
	}

	if idx < 0 {
		return []appliedFinding{{line: "構造の resource が state に無い", ng: true}}, nil
	}

	input, ok := resources[idx].values["input"].(map[string]any)
	if !ok {
		return []appliedFinding{{line: "構造の input が object ではない", ng: true}}, nil
	}

	var findings []appliedFinding

	keys := make([]string, 0, len(structures.policies))
	for k := range structures.policies {
		keys = append(keys, k)
	}

	slices.Sort(keys)

	for _, key := range keys {
		doc, ok := input[key].(map[string]any)
		if !ok {
			findings = append(findings, appliedFinding{line: "構造に、宣言した policy " + key + " が無い", ng: true})

			continue
		}

		f, err := appliedPolicy(q, resources, key, structures.policies[key], doc, n)
		if err != nil {
			return nil, err
		}

		findings = append(findings, f...)
	}

	for key := range input {
		if _, declared := structures.policies[key]; !declared {
			findings = append(findings, appliedFinding{line: "構造に、宣言に無い policy " + key + " がある", ng: true})
		}
	}

	return findings, nil
}

// policyLine は、policy name についての1行（`policy <name>: <text>`）。
func policyLine(name, text string) string {
	return "policy " + name + ": " + text
}

// rolePolicyLine は、role に付く policy name についての1行（`role <role> の policy <name>: <text>`）。
func rolePolicyLine(role, name, text string) string {
	return "role " + role + " の policy " + name + ": " + text
}

// appliedPolicy は、宣言の policy の、実際の既定の版の本文と、宣言の role への付与（state の付与先と、実際の付与の
// 完全な ARN）を照らす。
func appliedPolicy(q *query, resources []stateResource, key string, p structurePolicy, doc map[string]any, n names) ([]appliedFinding, error) {
	idx := slices.IndexFunc(resources, func(r stateResource) bool { return r.address == p.address })
	if idx < 0 {
		return []appliedFinding{{line: policyLine(key, "宣言に在るのに state に policy が無い"), ng: true}}, nil
	}

	arn, _ := resources[idx].values["arn"].(string)
	name, _ := resources[idx].values["name"].(string)

	v, reason, err := q.object("iam", "get-policy", "--policy-arn", arn)
	if err != nil {
		return nil, err
	}

	if reason != "" {
		return []appliedFinding{{line: policyLine(name, "実際の policy を読めない（"+reason+"）"), ng: true}}, nil
	}

	version, _ := at(v, "Policy", "DefaultVersionId").(string)

	pv, reason, err := q.object("iam", "get-policy-version", "--policy-arn", arn, "--version-id", version)
	if err != nil {
		return nil, err
	}

	if reason != "" {
		return []appliedFinding{{line: policyLine(name, "実際の既定の版を読めない（"+reason+"）"), ng: true}}, nil
	}

	live, err := json.Marshal(at(pv, "PolicyVersion", "Document"))
	if err != nil {
		return nil, xerrors.Wrap(errAppliedInput, "実際の本文を JSON にできない")
	}

	findings := []appliedFinding{{line: policyLine(name, "実際の既定の版の本文が構造と同じ")}}
	if !sameDocument(string(live), doc) {
		findings = []appliedFinding{{line: policyLine(name, "種類=本文が構造と違う（実際の既定の版）"), ng: true}}
	}

	expected := make([]string, 0, len(p.roles))
	for _, r := range p.roles {
		expected = append(expected, n.roleName(r))
	}

	findings = append(findings, undeclaredAttachmentFindings(resources, arn, name, expected)...)

	attached, err := expectedAttachmentFindings(q, resources, arn, name, expected)
	if err != nil {
		return nil, err
	}

	return append(findings, attached...), nil
}

// undeclaredAttachmentFindings は、policy arn（名前 name）を、宣言の role（expected）の外の role へ付ける state の付与先
// （排他の付与と個別の attachment）を、resources の順に NG の行にしたもの。
func undeclaredAttachmentFindings(resources []stateResource, arn, name string, expected []string) []appliedFinding {
	var findings []appliedFinding

	for _, r := range resources {
		arns, _ := r.values["policy_arns"].([]any)
		role, _ := r.values["role_name"].(string)

		if r.typ == typeRoleAttachments && slices.Contains(arns, any(arn)) && !slices.Contains(expected, role) {
			findings = append(findings, appliedFinding{line: rolePolicyLine(role, name, "種類=宣言に無い role の state の付与先"), ng: true})
		}

		// 個別の attachment も付与先として数える。
		single, _ := r.values["policy_arn"].(string)
		singleRole, _ := r.values["role"].(string)

		if r.typ == typeRoleAttachment && single == arn && !slices.Contains(expected, singleRole) {
			findings = append(findings, appliedFinding{line: rolePolicyLine(singleRole, name, "種類=宣言に無い role の state の付与先（個別の attachment）"), ng: true})
		}
	}

	return findings
}

// expectedAttachmentFindings は、宣言の role（expected）ごとに、policy arn（名前 name）が state の付与先に在り、実際にも
// 付いているかを照らした行。
func expectedAttachmentFindings(q *query, resources []stateResource, arn, name string, expected []string) ([]appliedFinding, error) {
	var findings []appliedFinding

	for _, role := range expected {
		inState := slices.ContainsFunc(resources, func(r stateResource) bool {
			arns, _ := r.values["policy_arns"].([]any)
			rn, _ := r.values["role_name"].(string)

			return r.typ == typeRoleAttachments && rn == role && slices.Contains(arns, any(arn))
		})
		if !inState {
			findings = append(findings, appliedFinding{line: rolePolicyLine(role, name, "種類=state の付与先に無い"), ng: true})

			continue
		}

		attached, reason, err := attachedARNs(q, role)
		if err != nil {
			return nil, err
		}

		switch {
		case reason != "":
			findings = append(findings, appliedFinding{line: rolePolicyLine(role, name, "付与を読めない（"+reason+"）"), ng: true})
		case !slices.Contains(attached, arn):
			findings = append(findings, appliedFinding{line: rolePolicyLine(role, name, "種類=実際の付与が無い"), ng: true})
		default:
			findings = append(findings, appliedFinding{line: "role " + role + " に policy " + name + " が付いている"})
		}
	}

	return findings, nil
}

// attachedARNs は、role に実際に付く managed policy の完全な ARN。読めなければ理由を返す。
func attachedARNs(q *query, roleName string) ([]string, string, error) {
	v, reason, err := q.object("iam", "list-attached-role-policies", flagRoleName, roleName)
	if err != nil || reason != "" {
		return nil, reason, err
	}

	list, ok := items(get(v, "AttachedPolicies"))
	if !ok {
		return nil, reasonUnreadable, nil
	}

	out := make([]string, 0, len(list))

	for _, e := range list {
		arn, _ := at(e, "PolicyArn").(string)
		if arn == "" {
			return nil, reasonUnreadable, nil
		}

		out = append(out, arn)
	}

	return out, "", nil
}
