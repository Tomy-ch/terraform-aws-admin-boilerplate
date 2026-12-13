package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// 統制の policy の本文を jsonencode する前の構造（deployment-identity の terraform_data.policy_structures）。本文は1要素でも
// plan で決まらないと全体が決まらないが、構造は要素ごとに決まらない位置が plan に残る。本文が決まらない policy は、
// 決まらないのが Statement の Resource の要素だけで、その数が同じ plan で作る組織の資源の数を超えないときに限り、
// 決まらない要素を除いた構造を本文の代わりに使う（deployment-identity/ADR-0201 決定4）。
const (
	typeTerraformData = "terraform_data"
	structuresName    = "terraform_data.policy_structures[0]"
)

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

// policyStructure は、managed policy の変更 c の構造の変更と、構造の input の key。構造は c と同じ module の
// terraform_data.policy_structures[0] で、key は c の resource の名前（aws_iam_policy.<名前>[0] の <名前>）。
// 無ければ ok が偽。構造の input にその key が無い policy は、構造を持たない（呼び手が見る）。
func policyStructure(changes []planChange, c planChange) (planChange, string, bool) {
	i := strings.LastIndex(c.address, typeManagedPolicy+".")
	if c.typ != typeManagedPolicy || i < 0 {
		return planChange{}, "", false
	}

	prefix := c.address[:i]
	key := strings.TrimSuffix(c.address[i+len(typeManagedPolicy)+1:], "[0]")

	for _, s := range changes {
		if s.typ == typeTerraformData && s.address == prefix+structuresName {
			return s, key, true
		}
	}

	return planChange{}, "", false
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

	kept := make([]any, 0, len(statements))
	pending := 0

	for i, raw := range statements {
		st, ok := raw.(map[string]any)
		if !ok {
			return "", 0, fmt.Sprintf("%s の構造の文 %d が object ではない", address, i)
		}

		u := elementAt(unknownStatements, i)
		if u == true {
			return "", 0, fmt.Sprintf("%s の構造の文 %d が plan で決まらない", address, i)
		}

		resources, dropped, reason := knownResources(st, asMap(u), address, i)
		if reason != "" {
			return "", 0, reason
		}

		if dropped > created {
			return "", 0, fmt.Sprintf("%s の構造の文 %d の決まらない Resource が %d 個で、この plan で作る組織の資源の %d 個を超える", address, i, dropped, created)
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
