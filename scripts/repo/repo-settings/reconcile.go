package main

import (
	"fmt"
	"maps"
	"net/url"
	"reflect"
	"slices"
	"sort"
	"strings"
)

type desired struct {
	// Rulesets は ruleset の宣言の順。
	Rulesets               []desiredRuleset
	Envs                   []desiredEnv
	VulnerabilityReporting bool
	// OwnerID は、記号 [reviewerRepositoryOwner] を解いたリポジトリの所有者の ID。承認者を宣言した environment が
	// 在るときだけ observe が埋める。
	OwnerID int64
}

type desiredRuleset struct {
	Name string
	// Body は宣言そのもの（GitHub へ送る body でもある）。
	Body map[string]any
}

// Patterns が nil なら deployment branch policy を持たない。Reviewers は、リポジトリの所有者だけを承認者とすること。
type desiredEnv struct {
	Name      string
	Patterns  []string
	Reviewers bool
}

type live struct {
	// Rulesets は宣言の名前から、同名でリポジトリが持つ ruleset を引く。実在しない名前は持たない。
	Rulesets map[string]liveRuleset
	// UndeclaredRulesets は、宣言に無い名前でリポジトリが持つ ruleset の名前（昇順）。
	UndeclaredRulesets []string
	Envs               map[string]liveEnv
}

type liveRuleset struct {
	ID   int64
	Body map[string]any
}

type liveEnv struct {
	// CanAdminsBypass は応答に無ければ nil。
	CanAdminsBypass *bool
	// RulesMissing は protection_rules が応答に無いこと。そのとき Reviewers と WaitTimer は観測していない。
	RulesMissing bool
	// ReviewerRule は required_reviewers の規則が応答に在ること。ReviewersMissing は、その規則の reviewers が応答に無いか
	// null であること（承認者を観測していない）。
	ReviewerRule     bool
	ReviewersMissing bool
	// Reviewers は required_reviewers の承認者。応答に type や reviewer.id が無ければ、その欄をゼロ値で持つ。
	Reviewers []liveReviewer
	// PreventSelfReview は required_reviewers の prevent_self_review。規則か欄が応答に無ければ nil。
	PreventSelfReview *bool
	WaitTimer         int
	// Policy は deployment branch policy。持たなければ nil。
	Policy *branchPolicy
	// Patterns は custom の branch policy。名前から id を引く。type が branch でないものは名前に `type:` を前置する。
	Patterns map[string]int64
}

type liveReviewer struct {
	Type string
	ID   int64
}

const reviewerTypeUser = "User"

// differsSuffix は、宣言と実態の値が違う項目の名前の後ろに付ける所見の文。
const differsSuffix = " が宣言と異なります"

// liveVulnerabilityReporting は Private Vulnerability Reporting の実態。Public が偽なら Enabled は観測していない。
type liveVulnerabilityReporting struct {
	Public  bool
	Enabled bool
}

type branchPolicy struct {
	ProtectedBranches    bool `json:"protected_branches"`
	CustomBranchPolicies bool `json:"custom_branch_policies"`
}

var customOnly = branchPolicy{ProtectedBranches: false, CustomBranchPolicies: true}

type diff struct {
	// Rulesets は宣言の ruleset ごとの差分。宣言の順で、差分の無いものも持つ。
	Rulesets []rulesetDiff
	// UndeclaredRulesets は実態にだけ在る ruleset。sync は消さない。
	UndeclaredRulesets []string
	Envs               []envDiff
	// Extra は実態にだけ在る environment。sync は消さない（消すと secret ごと失われる）。
	Extra []string
	// Unobserved は読み取りの権限で観測できず、突合しなかったもの。
	Unobserved []string
}

type rulesetDiff struct {
	Name     string
	Missing  bool
	ID       int64
	Findings []string
	// Exceptions は ADR-0603 決定7 の例外に当たる差分（pull_request のルールの承認者数）。Findings とは分けて報せる。
	Exceptions []string
}

type envDiff struct {
	Name           string
	Put            bool
	AddPatterns    []string
	RemovePatterns []int64
	Findings       []string
}

func (d diff) findings() []string {
	var out []string
	for _, r := range d.Rulesets {
		for _, f := range r.Findings {
			out = append(out, fmt.Sprintf("ruleset %s: %s", r.Name, f))
		}
	}
	for _, name := range d.UndeclaredRulesets {
		out = append(out, fmt.Sprintf("ruleset %s: 宣言に無い ruleset が実在します", name))
	}
	for _, e := range d.Envs {
		for _, f := range e.Findings {
			out = append(out, fmt.Sprintf("environment %s: %s", e.Name, f))
		}
	}
	for _, name := range d.Extra {
		out = append(out, fmt.Sprintf("environment %s: 宣言に無い environment が実在します", name))
	}
	return out
}

// exceptions は、ADR-0603 決定7 の例外に当たる ruleset の差分を、findings と同じ形で返します。
func (d diff) exceptions() []string {
	var out []string
	for _, r := range d.Rulesets {
		for _, f := range r.Exceptions {
			out = append(out, fmt.Sprintf("ruleset %s: %s", r.Name, f))
		}
	}
	return out
}

func computeDiff(want desired, got live) diff {
	d := diff{UndeclaredRulesets: got.UndeclaredRulesets}
	for _, w := range want.Rulesets {
		g := got.Rulesets[w.Name]
		rd := diffRuleset(w.Body, g)
		rd.Name = w.Name
		d.Rulesets = append(d.Rulesets, rd)
		if g.Body != nil {
			if _, ok := g.Body["bypass_actors"]; !ok {
				d.Unobserved = append(d.Unobserved, "ruleset "+w.Name+" の bypass_actors（write 権限の無い読み取りには返らない）")
			}
		}
	}
	declared := map[string]bool{}
	for _, e := range want.Envs {
		declared[e.Name] = true
		ed := diffEnv(e, got.Envs, want.OwnerID)
		if len(ed.Findings) > 0 {
			d.Envs = append(d.Envs, ed)
		}
	}
	for name := range got.Envs {
		if !declared[name] {
			d.Extra = append(d.Extra, name)
		}
	}
	sort.Strings(d.Extra)
	return d
}

// diffRuleset は ruleset 1件の差分を計算します。got.Body が nil なら実在しない。宣言が持つキーだけを比べ、応答に
// だけ在るキー（id 等）は見ません。
func diffRuleset(want map[string]any, got liveRuleset) rulesetDiff {
	if got.Body == nil {
		return rulesetDiff{Missing: true, Findings: []string{"宣言の ruleset が実在しません"}}
	}
	rd := rulesetDiff{ID: got.ID}
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		switch k {
		case "rules":
			findings, exceptions := diffRules(want[k], got.Body[k])
			rd.Findings = append(rd.Findings, findings...)
			rd.Exceptions = append(rd.Exceptions, exceptions...)
		case "bypass_actors":
			if v, ok := got.Body[k]; ok && !subsetMatch(want[k], v) {
				rd.Findings = append(rd.Findings, "bypass_actors"+differsSuffix)
			}
		default:
			if !subsetMatch(want[k], got.Body[k]) {
				rd.Findings = append(rd.Findings, k+differsSuffix)
			}
		}
	}
	return rd
}

// diffRules はルールを type で照合して比べます。順序は問いません。
// pull_request のルールの承認者数の相違は、ほかの差分と分けて2つ目の戻り値で返します。
func diffRules(want, got any) ([]string, []string) {
	wantRules, _ := rulesByType(want)
	gotRules, dups := rulesByType(got)
	var out, exceptions []string
	for _, t := range dups {
		out = append(out, "ルール "+t+" が実態に2件以上あります")
	}
	for _, t := range sortedKeys(wantRules) {
		g, ok := gotRules[t]
		if !ok {
			out = append(out, "ルール "+t+" が実在しません")
			continue
		}
		if subsetMatch(wantRules[t], g) {
			continue
		}
		f, e := diffChangedRule(t, wantRules[t], g)
		out = append(out, f...)
		exceptions = append(exceptions, e...)
	}
	for _, t := range sortedKeys(gotRules) {
		if _, ok := wantRules[t]; !ok {
			out = append(out, "宣言に無いルール "+t+" が実在します")
		}
	}
	return out, exceptions
}

// diffChangedRule は、宣言と実態で異なる type t のルールどうしの所見を、ほかの差分（1つ目）と ADR-0603 決定7 の
// 例外に当たる承認者数の相違（2つ目）に分けて返します。どちらも高々1件である。
func diffChangedRule(t string, want, got any) ([]string, []string) {
	approval, others := true, true
	if t == "pull_request" {
		approval, others = splitApprovalCount(want, got)
	}
	var findings, exceptions []string
	if others {
		findings = append(findings, "ルール "+t+differsSuffix+contextDelta(want, got))
	}
	if t == "pull_request" && approval {
		exceptions = append(exceptions, "ルール pull_request の "+approvalCountKey+differsSuffix)
	}
	return findings, exceptions
}

const approvalCountKey = "required_approving_review_count"

// splitApprovalCount は pull_request のルールどうしについて、ADR-0603 決定7 の例外に当たる承認者数のずれかと、
// それ以外の相違があるかを返します。例外に当たるのは、宣言と実態の承認者数がともに数で、実態が宣言より少ない
// ときだけです。実態が多い、承認者数を持たない、数でないときは、承認者数の相違もそれ以外の相違に数えます。
func splitApprovalCount(want, got any) (approval, others bool) {
	w, _ := want.(map[string]any)
	wp, _ := w["parameters"].(map[string]any)
	g, _ := got.(map[string]any)
	gp, _ := g["parameters"].(map[string]any)
	wv, wok := wp[approvalCountKey].(float64)
	gv, gok := gp[approvalCountKey].(float64)
	if !wok || !gok || gv >= wv {
		return false, !subsetMatch(want, got)
	}
	rest := maps.Clone(wp)
	delete(rest, approvalCountKey)
	stripped := maps.Clone(w)
	stripped["parameters"] = rest
	return true, !subsetMatch(stripped, got)
}

// contextDelta は、required_status_checks のルールどうしの context の過不足を文にします。
// 過不足が無ければ（他のパラメータだけが違えば）空を返します。
func contextDelta(want, got any) string {
	wantSet, gotSet := statusContexts(want), statusContexts(got)
	var missing, extra []string
	for c := range wantSet {
		if !gotSet[c] {
			missing = append(missing, c)
		}
	}
	for c := range gotSet {
		if !wantSet[c] {
			extra = append(extra, c)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	var parts []string
	if len(missing) > 0 {
		parts = append(parts, "実態に無い context: "+strings.Join(missing, ", "))
	}
	if len(extra) > 0 {
		parts = append(parts, "宣言に無い context: "+strings.Join(extra, ", "))
	}
	if len(parts) == 0 {
		return ""
	}
	return "（" + strings.Join(parts, "。") + "）"
}

func statusContexts(rule any) map[string]bool {
	out := map[string]bool{}
	r, _ := rule.(map[string]any)
	params, _ := r["parameters"].(map[string]any)
	checks, _ := params["required_status_checks"].([]any)
	for _, item := range checks {
		check, _ := item.(map[string]any)
		if c, ok := check["context"].(string); ok {
			out[c] = true
		}
	}
	return out
}

// rulesByType はルールの列を type から引ける形にし、2件以上在った type を返します。
// 宣言の側の重複は checkRuleset が先に拒む。
func rulesByType(v any) (map[string]any, []string) {
	out := map[string]any{}
	var dups []string
	list, _ := v.([]any)
	for _, item := range list {
		rule, _ := item.(map[string]any)
		t, _ := rule["type"].(string)
		if _, ok := out[t]; ok {
			dups = append(dups, t)
		}
		out[t] = rule
	}
	return out, dups
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// subsetMatch は、want が持つものがすべて got に在るかを返します。
// object は want のキーだけを見る。配列は長さが等しく、要素が順序を問わず1対1で当たることを要求する。
func subsetMatch(want, got any) bool {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return false
		}
		for k, wv := range w {
			gv, ok := g[k]
			if !ok || !subsetMatch(wv, gv) {
				return false
			}
		}
		return true
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return false
		}
		return assignAll(w, g, make([]bool, len(g)))
	default:
		return reflect.DeepEqual(want, got)
	}
}

// assignAll は want の要素を got の未使用の要素へ1対1で割り当てられるかを、後戻りしながら探します。
// 先に当たった要素を取るだけでは、部分一致が重なるときに割り当てがあっても見落とす。
func assignAll(want, got []any, used []bool) bool {
	for wi, wv := range want {
		for i, gv := range got {
			if used[i] || !subsetMatch(wv, gv) {
				continue
			}
			used[i] = true
			if assignAll(want[wi+1:], got, used) {
				return true
			}
			used[i] = false
		}
		return false
	}
	return true
}

func diffEnv(want desiredEnv, gotEnvs map[string]liveEnv, owner int64) envDiff {
	ed := envDiff{Name: want.Name}
	got, ok := gotEnvs[want.Name]
	if !ok {
		ed.Put = true
		ed.AddPatterns = append([]string{}, want.Patterns...)
		ed.Findings = append(ed.Findings, "実在しません")
		return ed
	}
	switch {
	case got.CanAdminsBypass == nil:
		ed.Put = true
		ed.Findings = append(ed.Findings, "can_admins_bypass が応答にありません")
	case *got.CanAdminsBypass:
		ed.Put = true
		ed.Findings = append(ed.Findings, "管理者による保護の迂回が有効です")
	}
	if got.RulesMissing {
		ed.Put = true
		ed.Findings = append(ed.Findings, "protection_rules が応答にありません")
	}
	if f := diffReviewers(want.Reviewers, got, owner); len(f) > 0 {
		ed.Put = true
		ed.Findings = append(ed.Findings, f...)
	}
	if got.WaitTimer > 0 {
		ed.Put = true
		ed.Findings = append(ed.Findings, "待機時間が設定されています")
	}
	if want.Patterns == nil {
		if got.Policy != nil {
			ed.Put = true
			ed.Findings = append(ed.Findings, "宣言に無い deployment branch policy があります")
		}
		return ed
	}
	if got.Policy == nil || *got.Policy != customOnly {
		ed.Put = true
		ed.Findings = append(ed.Findings, "deployment branch policy が宣言のパターンだけを許す形ではありません")
	}
	diffPatterns(&ed, want.Patterns, got.Patterns)
	return ed
}

// diffPatterns は、宣言のパターン want と実態のパターン got（名前から id を引く）の過不足を ed へ足します。足りない
// ものは宣言の順に、余分なものは名前の昇順に並べる。
func diffPatterns(ed *envDiff, want []string, got map[string]int64) {
	wantSet := map[string]bool{}
	for _, p := range want {
		wantSet[p] = true
		if _, ok := got[p]; !ok {
			ed.AddPatterns = append(ed.AddPatterns, p)
			ed.Findings = append(ed.Findings, "パターン "+p+" がありません")
		}
	}
	for _, name := range slices.Sorted(maps.Keys(got)) {
		if !wantSet[name] {
			ed.RemovePatterns = append(ed.RemovePatterns, got[name])
			ed.Findings = append(ed.Findings, "宣言に無いパターン "+name+" があります")
		}
	}
}

// diffReviewers は承認者の差分を返します。want が偽なら承認者を1件も持たないことを、真なら承認者がちょうど所有者
// （owner。type が User）1件で、prevent_self_review が偽であることを求める —— 承認者は所有者だけなので、自分の起動した
// run を承認できなければ誰も承認できない。protection_rules を観測していなければ、そのずれ（[diffEnv]）に任せる。承認者の規則が
// 在って承認者を読めない応答は、どちらの宣言でもずれとする（承認者が無いとは読まない）。
func diffReviewers(want bool, got liveEnv, owner int64) []string {
	if !want {
		switch {
		case len(got.Reviewers) > 0:
			return []string{"承認者が設定されています"}
		case got.ReviewersMissing:
			return []string{"承認者の規則があります（承認者を応答から読めません）"}
		case got.ReviewerRule:
			return []string{"承認者の規則があります"}
		}
		return nil
	}
	if got.RulesMissing {
		return nil
	}
	if got.ReviewersMissing {
		return []string{"承認者を応答から読めません"}
	}
	if len(got.Reviewers) == 0 {
		return []string{"承認者が設定されていません"}
	}
	var out []string
	if owner == 0 || len(got.Reviewers) != 1 || got.Reviewers[0] != (liveReviewer{Type: reviewerTypeUser, ID: owner}) {
		out = append(out, "承認者がリポジトリの所有者だけではありません")
	}
	switch {
	case got.PreventSelfReview == nil:
		out = append(out, "prevent_self_review が応答にありません")
	case *got.PreventSelfReview:
		out = append(out, "起動した本人の承認を禁じています")
	}
	return out
}

type vulnerabilityReportingDiff struct {
	Findings []string
	// Unobserved は突合しなかった理由。空なら突合した。
	Unobserved string
	// Method は差分を解消する要求。空なら送る要求は無い。
	Method string
	// Unavailable は、宣言が有効にするのに、リポジトリが PVR を提供しないこと。
	Unavailable bool
}

const vulnerabilityReportingName = "Private Vulnerability Reporting"

func diffVulnerabilityReporting(want bool, got liveVulnerabilityReporting) vulnerabilityReportingDiff {
	if !got.Public {
		if want {
			return vulnerabilityReportingDiff{Findings: []string{"公開でないリポジトリでは使えません"}, Unavailable: true}
		}
		return vulnerabilityReportingDiff{Unobserved: vulnerabilityReportingName + "（公開でないリポジトリには提供されない）"}
	}
	if got.Enabled == want {
		return vulnerabilityReportingDiff{}
	}
	method := "DELETE"
	if want {
		method = "PUT"
	}
	return vulnerabilityReportingDiff{Findings: []string{fmt.Sprintf("enabled が宣言の %t と異なります", want)}, Method: method}
}

type request struct {
	Method string
	Path   string
	Body   any
}

const (
	onlyRuleset                = "ruleset"
	onlyEnvironments           = "environments"
	onlyVulnerabilityReporting = "vulnerability-reporting"
)

// planRequests は ruleset か environment の差分を、only が指す側について、それを解消する要求列へ変えます。
// 差分が無いか、only がその2つのどちらでもなければ空を返します。ruleset は宣言の順に、無ければ POST、ずれていれば
// PUT を組みます。宣言に無い ruleset と environment を消す要求は組みません。
func planRequests(d diff, want desired, repo, only string) []request {
	base := reposPrefix + repo
	switch only {
	case onlyRuleset:
		return rulesetRequests(d, want, base)
	case onlyEnvironments:
		return envRequests(d, want, base)
	default:
		return nil
	}
}

// rulesetRequests は、ruleset の差分を宣言の順に、無ければ POST、ずれていれば PUT の要求へ変えます。base は
// リポジトリの API の path である。
func rulesetRequests(d diff, want desired, base string) []request {
	var out []request
	bodies := map[string]map[string]any{}
	for _, r := range want.Rulesets {
		bodies[r.Name] = r.Body
	}
	for _, rd := range d.Rulesets {
		switch {
		case rd.Missing:
			out = append(out, request{Method: "POST", Path: base + "/rulesets", Body: bodies[rd.Name]})
		case len(rd.Findings) > 0 || len(rd.Exceptions) > 0:
			out = append(out, request{Method: "PUT", Path: fmt.Sprintf("%s/rulesets/%d", base, rd.ID), Body: bodies[rd.Name]})
		}
	}
	return out
}

// envRequests は、environment の差分ごとに、本体の PUT、余分なパターンの DELETE、足りないパターンの POST の順で
// 要求を組みます。base はリポジトリの API の path である。
func envRequests(d diff, want desired, base string) []request {
	var out []request
	patterns := map[string][]string{}
	gated := map[string]bool{}
	for _, e := range want.Envs {
		patterns[e.Name] = e.Patterns
		gated[e.Name] = e.Reviewers
	}
	for _, ed := range d.Envs {
		envPath := base + "/environments/" + url.PathEscape(ed.Name)
		if ed.Put {
			out = append(out, envPutRequest(envPath, patterns[ed.Name] != nil, gated[ed.Name], want.OwnerID))
		}
		for _, id := range ed.RemovePatterns {
			out = append(out, request{Method: "DELETE", Path: fmt.Sprintf("%s/deployment-branch-policies/%d", envPath, id)})
		}
		for _, p := range ed.AddPatterns {
			out = append(out, request{Method: "POST", Path: envPath + "/deployment-branch-policies", Body: map[string]any{
				"name": p,
				"type": "branch",
			}})
		}
	}
	return out
}

// envPutRequest は、environment の本体を宣言の形へ書き換える PUT を組みます。custom は宣言のパターンだけを許す
// policy を、gated はリポジトリの所有者 owner を承認者に持つことを表す。承認者を持たない environment は null を
// 送り、実在の承認者を外す。
func envPutRequest(envPath string, custom, gated bool, owner int64) request {
	var policy *branchPolicy
	if custom {
		policy = &customOnly
	}
	var reviewers any
	if gated {
		reviewers = []map[string]any{{"type": reviewerTypeUser, "id": owner}}
	}
	return request{Method: "PUT", Path: envPath, Body: map[string]any{
		"wait_timer":               0,
		"prevent_self_review":      false,
		"reviewers":                reviewers,
		"deployment_branch_policy": policy,
		"can_admins_bypass":        false,
	}}
}
