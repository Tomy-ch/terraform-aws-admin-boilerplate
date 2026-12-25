package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/xerrors"
)

// 統制の policy の本文を jsonencode する前の構造（deployment-identity の terraform_data.policy_structures）。本文は1要素でも
// plan で決まらないと全体が決まらないが、構造は要素ごとに決まらない位置が plan に残る。本文が決まらない policy は、
// 決まらないのが Statement の Resource の要素だけで、文ごとのその数が同じ plan で作る組織の資源の数を超えないときに限り、
// 決まらない要素を除いた構造を本文の代わりに使う。

const typeTerraformData = "terraform_data"

// declaredPolicyPrefix は、policy_structures の key に続けて、宣言の policy を指す理由の頭にする。
const declaredPolicyPrefix = "宣言の policy "

// createdOrganizationTypes は、作ると ARN が plan で決まらない組織の資源の型。
var createdOrganizationTypes = []string{"aws_organizations_organizational_unit", "aws_organizations_account", "aws_organizations_policy"}

// createdOrganizationResources は、changes のうち作る（actions に create を含む）組織の資源の数。
func createdOrganizationResources(changes []planChange) int {
	var n int

	for _, c := range changes {
		if slices.Contains(createdOrganizationTypes, c.typ) && slices.Contains(c.actions, "create") {
			n++
		}
	}

	return n
}

// structurePolicy は、構造を持つと宣言した policy の address と、その policy を付ける CI の role（names の role の
// 接尾辞。plan・apply_identity など）。
type structurePolicy struct {
	address string
	roles   []string
}

// structureDecl は、宣言 policy_plan.deployment_identity.policy_structures。structure は構造の resource の address、
// policies は構造の input の key から policy への対応。plan と state から構造の対象を推さず、この宣言で決める。
type structureDecl struct {
	structure string
	policies  map[string]structurePolicy
	// allowDeferral が偽なら、本文が決まらない policy は評価できない。真なら構造による代わりの評価を許す。
	// CI が許可を渡す条件は deployment-identity/ADR-0201 決定23 の6。
	allowDeferral bool
}

// readStructureDecl は、decl の policy_plan.deployment_identity.policy_structures を読みます。宣言が無い、形が違う
// ときは errPlanPermDecl。policies は空でもよい（構造を持つ policy が無い）。
func readStructureDecl(decl []byte) (structureDecl, error) {
	top, ok := decodeObject(decl)
	if !ok {
		return structureDecl{}, xerrors.Wrap(errPlanPermDecl, "JSON の object ではない")
	}

	raw, ok := at(top, "policy_plan", "deployment_identity", "policy_structures").(map[string]any)
	if !ok {
		return structureDecl{}, xerrors.Wrap(errPlanPermDecl, "policy_plan.deployment_identity.policy_structures が object ではない")
	}

	structure, _ := raw["structure"].(string)
	policies, ok := raw["policies"].(map[string]any)

	if structure == "" || !ok {
		return structureDecl{}, xerrors.Wrap(errPlanPermDecl, "policy_structures の structure が文字列でないか、policies が object ではない")
	}

	out := structureDecl{structure: structure, policies: map[string]structurePolicy{}}

	for key, v := range policies {
		m, _ := v.(map[string]any)
		address, _ := m["address"].(string)
		roles, rolesOK := stringList(m["roles"])

		if address == "" || !rolesOK || len(roles) == 0 {
			return structureDecl{}, xerrors.Wrapf(errPlanPermDecl, "policy_structures の policies の %s に address か空でない roles が無い", key)
		}

		if !structureKeyPattern.MatchString(key) {
			return structureDecl{}, xerrors.Wrapf(errPlanPermDecl, "policy_structures の policies の key %q が resource の名前の形（英小文字・数字・_）ではない", key)
		}

		// key は構造の input の key で、Terraform の policy の resource の名前と同じ。address の取り違えを、付与とは別の
		// 根拠（名前）で落とす。
		if !strings.HasSuffix(address, "."+typeManagedPolicy+"."+key+"[0]") && !strings.HasSuffix(address, "."+typeManagedPolicy+"."+key) {
			return structureDecl{}, xerrors.Wrapf(errPlanPermDecl, "policy_structures の policies の %s の address が %s.%s ではない", key, typeManagedPolicy, key)
		}

		out.policies[key] = structurePolicy{address: address, roles: roles}
	}

	// key と address の名前を結ぶので、2つの key が同じ address を持つことはない。
	return out, nil
}

// structureKeyPattern は、構造の key（= policy の resource の名前）の形。
var structureKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// structurePlanReason は、宣言を起点に、plan の構造の resource と input の key の集合、宣言の policy の在りかを照らし、
// 合わなければ理由を返す。宣言の policy が無いのに構造の resource が plan に在る場合も合わない。
func structurePlanReason(changes []planChange, d structureDecl, n names) string {
	s, found := findChange(changes, d.structure)

	if len(d.policies) == 0 {
		if found && s.after != nil {
			return "構造（" + d.structure + "）が plan に在るのに、構造を持つ policy の宣言が無い"
		}

		return ""
	}

	if !found || s.after == nil {
		return "構造（" + d.structure + "）が plan に無いか、削除される"
	}

	input, ok := at(s.after, "input").(map[string]any)
	if !ok || at(s.unknown, "input") == true {
		return "構造（" + d.structure + "）の input が plan で決まる object ではない"
	}

	keys := structureInputKeys(input, at(s.unknown, "input"))
	declared := slices.Sorted(maps.Keys(d.policies))

	if !slices.Equal(keys, declared) {
		return fmt.Sprintf("構造の input の key %v が、宣言の policy %v と合わない", keys, declared)
	}

	for _, key := range declared {
		if reason := declaredPolicyReason(changes, key, d.policies[key], n); reason != "" {
			return reason
		}
	}

	return ""
}

// structureInputKeys は、構造の input の決まる値 input と決まらない位置 unknown の key の和（並べ替えたもの）。決まらない値
// だけを持つ key も数える。
func structureInputKeys(input map[string]any, unknown any) []string {
	keySet := map[string]bool{}
	for k := range input {
		keySet[k] = true
	}

	for k := range asMap(unknown) {
		keySet[k] = true
	}

	return slices.Sorted(maps.Keys(keySet))
}

// declaredPolicyReason は、宣言の policy key（p）が plan で消えない aws_iam_policy で、宣言の role の付与に在ることを
// 照らし、合わなければ理由を返す。
func declaredPolicyReason(changes []planChange, key string, p structurePolicy, n names) string {
	c, ok := findChange(changes, p.address)
	if !ok || c.after == nil {
		return declaredPolicyPrefix + key + "（" + p.address + "）が plan に無いか、削除される"
	}

	if c.typ != typeManagedPolicy {
		return declaredPolicyPrefix + key + "（" + p.address + "）が " + typeManagedPolicy + " ではない"
	}

	return declaredAttachment(changes, c, key, p, n)
}

// declaredAttachment は、宣言の role ごとに、その role の排他の付与の policy_arns が、宣言の policy の ARN を持つことを
// 照らす。持たなければ理由を返す（role の文書を組むとき、宣言と別の policy を選ばないように）。
func declaredAttachment(changes []planChange, c planChange, key string, p structurePolicy, n names) string {
	arn := managedPolicyARN(c, n.account)

	for _, role := range p.roles {
		if !slices.Contains(n.ciRoles(), role) {
			return declaredPolicyPrefix + key + " の role " + role + " が CI の role ではない"
		}

		roleName := n.roleName(role)
		attachments := only(changes, typeRoleAttachments, "role_name", roleName)

		if len(attachments) != 1 {
			return fmt.Sprintf("宣言の policy %s の role %s の %s が %d 個（1個を期待）", key, roleName, typeRoleAttachments, len(attachments))
		}

		// policy_arns が plan で決まらない role は、role の文書を組む段（roleDocuments）が決められない理由に残す。
		arns, ok := attachments[0].stringsOf("policy_arns")
		if !ok {
			continue
		}

		if arn == "" || !slices.Contains(arns, arn) {
			return declaredPolicyPrefix + key + " が、role " + roleName + " の付与（policy_arns）に無い"
		}
	}

	return ""
}

func stringList(v any) ([]string, bool) {
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}

	out := make([]string, 0, len(list))

	for _, e := range list {
		s, ok := e.(string)
		if !ok || s == "" {
			return nil, false
		}

		out = append(out, s)
	}

	return out, true
}

// declaredStructure は、managed policy の変更 c が構造を持つと宣言されていれば、その構造の input の key を返す。
func (d structureDecl) declaredStructure(c planChange) (string, bool) {
	for key, p := range d.policies {
		if p.address == c.address {
			return key, true
		}
	}

	return "", false
}

func findChange(changes []planChange, address string) (planChange, bool) {
	for _, c := range changes {
		if c.address == address {
			return c, true
		}
	}

	return planChange{}, false
}

// structureInput は、構造の変更 s の input の key の値と、その決まらない位置。input が object でなければ ok が偽。
func structureInput(s planChange, key string) (map[string]any, any, bool) {
	if s.after == nil {
		return nil, nil, false
	}

	input, ok := at(s.after, "input", key).(map[string]any)
	if !ok {
		return nil, nil, false
	}

	return input, at(s.unknown, "input", key), true
}

// sameDocument は、本文の JSON と構造が同じ値であること。
func sameDocument(doc string, input map[string]any) bool {
	var a any
	if err := json.Unmarshal([]byte(doc), &a); err != nil {
		return false
	}

	raw, err := json.Marshal(input)
	if err != nil {
		return false
	}

	var b any
	if err := json.Unmarshal(raw, &b); err != nil {
		return false
	}

	return reflect.DeepEqual(a, b)
}

// structuredDocument は、本文の決まらない policy の代わりに、構造から決まらない要素を除いた本文と、除いた要素の数を返す。
// 決まらないのが Statement の Resource の配列の要素のほかに在る、文ごとの決まらない要素の数が created を超える、構造が
// 読めない、のどれかなら理由を返す。address は理由に出す policy の address。
func structuredDocument(input map[string]any, unknown any, created int, address string) (string, int, string) {
	if unknown == true {
		return "", 0, address + " の構造が plan で決まらない"
	}

	for k, v := range asMap(unknown) {
		if k != "Statement" && anyTrue(v) {
			return "", 0, fmt.Sprintf("%s の構造の %s が plan で決まらない", address, k)
		}
	}

	statements, ok := input["Statement"].([]any)
	if !ok {
		return "", 0, address + " の構造の Statement が配列ではない"
	}

	unknownStatements := at(unknown, "Statement")
	if unknownStatements == true {
		return "", 0, address + " の構造の Statement が plan で決まらない"
	}

	kept, pending, reason := structuredStatements(statements, unknownStatements, created, address)
	if reason != "" {
		return "", 0, reason
	}

	doc := map[string]any{"Statement": kept}
	if v, ok := input["Version"]; ok {
		doc["Version"] = v
	}

	raw, err := json.Marshal(doc)
	if err != nil {
		return "", 0, address + " の構造を JSON にできない"
	}

	return string(raw), pending, ""
}

// structuredStatements は、構造の文 statements から Resource の決まらない要素を除いた文と、除いた要素の数の合計。決まる
// 要素が1つも残らない文は落とす。unknownStatements は文の決まらない位置。文が読めないか、文が丸ごと決まらないか、文ごとの
// 決まらない要素の数が created を超えれば理由を返す。
func structuredStatements(statements []any, unknownStatements any, created int, address string) ([]any, int, string) {
	kept := make([]any, 0, len(statements))
	pending := 0

	for i, raw := range statements {
		st, ok := raw.(map[string]any)
		if !ok {
			return nil, 0, fmt.Sprintf("%s の構造の文 %d が object ではない", address, i)
		}

		u := elementAt(unknownStatements, i)
		if u == true {
			return nil, 0, fmt.Sprintf("%s の構造の文 %d が plan で決まらない", address, i)
		}

		resources, dropped, reason := knownResources(st, asMap(u), address, i)
		if reason != "" {
			return nil, 0, reason
		}

		if dropped > created {
			return nil, 0, fmt.Sprintf("%s の構造の文 %d の決まらない Resource が %d 個で、この plan で作る組織の資源の %d 個を超える", address, i, dropped, created)
		}

		pending += dropped

		if dropped > 0 && len(resources) == 0 {
			continue
		}

		if dropped > 0 {
			st = cloneWith(st, "Resource", resources)
		}

		kept = append(kept, st)
	}

	return kept, pending, ""
}

// knownResources は、文 st の Resource のうち決まる要素と、除いた決まらない要素の数。u は文の決まらない位置。
// Resource のほかの位置が決まらない、Resource が配列でないのに決まらない、のどちらかなら理由を返す。
func knownResources(st, u map[string]any, address string, i int) ([]any, int, string) {
	for k, v := range u {
		if k != "Resource" && anyTrue(v) {
			return nil, 0, fmt.Sprintf("%s の構造の文 %d の %s が plan で決まらない", address, i, k)
		}
	}

	ru := u["Resource"]
	if !anyTrue(ru) {
		list, _ := st["Resource"].([]any)

		return list, 0, ""
	}

	flags, ok := ru.([]any)
	list, isList := st["Resource"].([]any)

	if !ok || !isList || len(flags) != len(list) {
		return nil, 0, fmt.Sprintf("%s の構造の文 %d の Resource が、要素ごとに決まる配列ではない", address, i)
	}

	known := make([]any, 0, len(list))
	dropped := 0

	for j, f := range flags {
		switch f {
		case true:
			dropped++
		case false:
			known = append(known, list[j])
		default:
			return nil, 0, fmt.Sprintf("%s の構造の文 %d の Resource の要素 %d が、要素ごとに決まる値ではない", address, i, j)
		}
	}

	return known, dropped, ""
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)

	return m
}

func elementAt(v any, i int) any {
	list, ok := v.([]any)
	if !ok || i >= len(list) {
		return nil
	}

	return list[i]
}

func cloneWith(m map[string]any, key string, value any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}

	out[key] = value

	return out
}

// pendingElements は、CI の role の文書を構造から組んだときに除いた要素の数の和。
func pendingElements(policies map[string]rolePolicies, n names) int {
	var total int

	for _, role := range n.ciRoles() {
		total += policies[role].pending
	}

	return total
}
