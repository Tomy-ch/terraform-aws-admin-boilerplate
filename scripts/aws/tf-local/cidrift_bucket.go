package main

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
)

const (
	bucketType           = "aws_s3_bucket"
	bucketPolicyType     = "aws_s3_bucket_policy"
	bucketEncryptionType = "aws_s3_bucket_server_side_encryption_configuration"

	bucketPolicyAttr     = "policy"
	bucketEncryptionAttr = "server_side_encryption_configuration"
)

// bucketKey の Module は、root module では空です。
type bucketKey struct {
	Module string
	Bucket string
}

// bucketSibling は、refresh した state の、バケットの写しの元になる resource（bucket policy か暗号化の設定）です。
type bucketSibling struct {
	Address string
	Values  map[string]any
}

// bucketSiblings の Buckets は module と bucket 名ごとのバケットの数、Policy と Encryption は同じ組の写しの元、Broken は
// bucket 名を読めないバケットか写しの元を持つ module です。
type bucketSiblings struct {
	Buckets    map[bucketKey]int
	Policy     map[bucketKey][]bucketSibling
	Encryption map[bucketKey][]bucketSibling
	Broken     map[string]bool
}

// collectBucketSiblings は、refresh した state（plan の prior_state）の管理下のバケットと、その bucket policy と暗号化の設定を集めます。
func collectBucketSiblings(m driftStateModule) bucketSiblings {
	out := bucketSiblings{
		Buckets:    map[bucketKey]int{},
		Policy:     map[bucketKey][]bucketSibling{},
		Encryption: map[bucketKey][]bucketSibling{},
		Broken:     map[string]bool{},
	}
	var walk func(m driftStateModule)
	walk = func(m driftStateModule) {
		for _, r := range m.Resources {
			out.add(m.Address, r)
		}
		for _, c := range m.ChildModules {
			walk(c)
		}
	}
	walk(m)

	return out
}

// add は、module の address が module の管理下の resource r が、バケットか写しの元なら集合へ足します。bucket 名か
// 写しの元の address を読めなければ、module を Broken にする。
func (b bucketSiblings) add(module string, r driftStateResource) {
	if r.Mode != "managed" {
		return
	}
	name, _ := r.Values["bucket"].(string)
	k := bucketKey{Module: module, Bucket: name}
	switch r.Type {
	case bucketType:
		if name == "" {
			b.Broken[module] = true

			return
		}
		b.Buckets[k]++
	case bucketPolicyType, bucketEncryptionType:
		if name == "" || r.Address == "" {
			b.Broken[module] = true

			return
		}
		s := bucketSibling{Address: r.Address, Values: r.Values}
		if r.Type == bucketPolicyType {
			b.Policy[k] = append(b.Policy[k], s)
		} else {
			b.Encryption[k] = append(b.Encryption[k], s)
		}
	}
}

// plannedActions は、plan の resource_changes の address ごとの actions を "+" で繋いだものです。同じ address が2度
// 現れたら空にする（読み手は空を変更なしと読まない）。
func plannedActions(changes []plannedChange) map[string]string {
	out := map[string]string{}
	seen := map[string]bool{}
	for _, c := range changes {
		if seen[c.Address] {
			out[c.Address] = ""

			continue
		}
		seen[c.Address] = true
		if c.Change != nil {
			out[c.Address] = strings.Join(c.Change.Actions, "+")
		}
	}

	return out
}

type plannedChange struct {
	Address string `json:"address"`
	Change  *struct {
		Actions []string `json:"actions"`
	} `json:"change"`
}

// bucketCopyStale は、update の項目 r（変わった最上位の属性 attrs）が、バケット（aws_s3_bucket）の写しの古さかを返します
// （ADR-0601 決定12）。変わった属性は policy と server_side_encryption_configuration に限り、同じ module の同じ bucket 名の
// バケットと写しの元（bucket policy・暗号化の設定）がそれぞれ1つずつだけ在り、写しの元の plan がどちらも変更なし（no-op。
// 宣言どおり）で、変わった属性の refresh した値が、対応する写しの元の refresh した値に一致することを求める。写しの元を
// 読めない、写しが空なら外さない。bucket 名が前回と違えば、変わった属性に bucket が入るので外さない。
func bucketCopyStale(r resourceDrift, attrs []string, sib bucketSiblings, planned map[string]string) bool {
	if r.Mode != "managed" || r.Type != bucketType || len(attrs) == 0 {
		return false
	}
	var after map[string]any
	if json.Unmarshal(r.Change.After, &after) != nil {
		return false
	}
	name, _ := after["bucket"].(string)
	k := bucketKey{Module: r.ModuleAddress, Bucket: name}
	if name == "" || sib.Buckets[k] != 1 || sib.Broken[r.ModuleAddress] || len(sib.Policy[k]) != 1 || len(sib.Encryption[k]) != 1 {
		return false
	}
	policy, encryption := sib.Policy[k][0], sib.Encryption[k][0]
	if planned[policy.Address] != "no-op" || planned[encryption.Address] != "no-op" {
		return false
	}

	return !slices.ContainsFunc(attrs, func(a string) bool { return !bucketAttrStale(a, after[a], policy, encryption) })
}

// bucketAttrStale は、バケットの属性 a の refresh した値 copied が、対応する写しの元（policy か encryption）の写しの古さかを
// 返します（bucketCopyStale）。a が policy と server_side_encryption_configuration でなければ偽です。
func bucketAttrStale(a string, copied any, policy, encryption bucketSibling) bool {
	switch a {
	case bucketPolicyAttr:
		return policyCopyMatches(copied, policy)
	case bucketEncryptionAttr:
		return encryptionCopyMatches(copied, encryption)
	}

	return false
}

// policyCopyMatches は、バケットの policy の写し copied が、bucket policy の本文と JSON の値として一致するかを返します。
func policyCopyMatches(copied any, s bucketSibling) bool {
	got, ok := copied.(string)
	want, okWant := s.Values["policy"].(string)
	if !ok || !okWant || !retryJSONObject(want) {
		return false
	}

	return canonicalJSON(got) == canonicalJSON(want)
}

// encryptionRuleKeys は、バケットの暗号化の写しの rule が持つ欄です。写しはこの欄だけを持つ。
var encryptionRuleKeys = []string{"apply_server_side_encryption_by_default", "bucket_key_enabled"}

// encryptionCopyMatches は、バケットの server_side_encryption_configuration の写し copied（要素1つの list の中の rule の
// list）が、暗号化の設定の rule の集合と一致するかを返します。rule は写しが持つ欄（encryptionRuleKeys）で比べ、写しに
// それ以外の欄があれば一致としない。
func encryptionCopyMatches(copied any, s bucketSibling) bool {
	outer, ok := copied.([]any)
	if !ok || len(outer) != 1 {
		return false
	}
	conf, ok := outer[0].(map[string]any)
	if !ok || len(conf) != 1 {
		return false
	}
	got, ok := encryptionRules(conf["rule"], true)
	want, okWant := encryptionRules(s.Values["rule"], false)

	return ok && okWant && len(got) > 0 && reflect.DeepEqual(got, want)
}

// encryptionRules は、rule の list を、encryptionRuleKeys の欄だけを持つ正規化した JSON の並び（名前の順）にします。
// encryptionRuleKeys の欄が欠けるか、欄の値が provider の state の形（encryptionRuleValid）でない rule は読めないとする。
// strict なら、その欄の外を持つ rule も読めないとする。
func encryptionRules(v any, strict bool) ([]string, bool) {
	rules, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(rules))
	for _, e := range rules {
		rule, ok := e.(map[string]any)
		if !ok {
			return nil, false
		}
		picked := map[string]any{}
		for key, val := range rule {
			if slices.Contains(encryptionRuleKeys, key) {
				picked[key] = val
			} else if strict {
				return nil, false
			}
		}
		if !encryptionRuleValid(picked) {
			return nil, false
		}
		b, err := json.Marshal(picked)
		if err != nil {
			return nil, false
		}
		out = append(out, string(b))
	}
	slices.Sort(out)

	return out, true
}

// encryptionRuleValid は、rule の欄が provider の state の形かを返します。bucket_key_enabled は真偽値、
// apply_server_side_encryption_by_default は要素1つの list で、その要素は kms_master_key_id（文字列）と sse_algorithm（空でない
// 文字列）だけを持つ。
func encryptionRuleValid(rule map[string]any) bool {
	if _, ok := rule["bucket_key_enabled"].(bool); !ok {
		return false
	}
	byDefault, ok := rule["apply_server_side_encryption_by_default"].([]any)
	if !ok || len(byDefault) != 1 {
		return false
	}
	d, ok := byDefault[0].(map[string]any)
	if !ok || len(d) != 2 {
		return false
	}
	_, okKey := d["kms_master_key_id"].(string)
	alg, okAlg := d["sse_algorithm"].(string)

	return okKey && okAlg && alg != ""
}
