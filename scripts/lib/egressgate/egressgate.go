// Package egressgate は、昇格の egress の許可の受付（ADR-0603 決定46）が、宛先の出所の検査の job から起動される形かを
// 判定します。
//
// 読み手は2つある。required-check-lint は線の木の workflow がこの形であることを検査し、promotion-egress は判定の時点の
// デプロイブランチの先頭の木がこの形であるとき（受付を起動する基準の木）にだけ、成功を確かめられない root に追加の条件で
// 受け付ける。2つの読み手が別の述語を持つと、lint が通す形を受付が「起動する形」と読まない（またはその逆）ずれが生じるので、
// 述語はここ1か所に置く。
package egressgate

import (
	"fmt"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/xerrors"
)

const (
	// JobPrefix は、受付を置く出所の検査の job の id の頭。後ろに宛先の env が付く（required の context の名前）。
	JobPrefix = "deploy-source-check-"
	// SourceRun は、出所の検査（ADR-0603 決定31）の step の run:。
	SourceRun = "make deploy-source-check RUNNER_MODE=host"
	// Run は、受付の step の run:。
	Run = "make promotion-egress-gate RUNNER_MODE=host"
)

// ErrSyntax は、workflow を YAML として読めないこと。
var ErrSyntax = xerrors.New("workflow を YAML として読めません")

// priorRuns は、同じ job に在れば受付より前に置く step の run:（admin の直列化の受付・prd の順序の受付。ADR-0603 決定40・43）。
var priorRuns = []string{"make promotion-lock-gate RUNNER_MODE=host", "make promotion-order-gate RUNNER_MODE=host"}

// stepKeys は受付の step に置けるキー。if・continue-on-error は受付を飛ばすか失敗を無視し、shell・working-directory は
// make の振る舞いを替える。
var stepKeys = []string{"name", "id", "env", "run"}

// stepEnv は、受付の step の env に要る名前と値。scripts/release/promotion-egress の gate がこの名前で読む。
var stepEnv = [][2]string{
	{"GH_TOKEN", "${{ github.token }}"},
	{"BASE_REF", "${{ github.base_ref }}"},
	{"HEAD_SHA", "${{ github.event.pull_request.head.sha }}"},
	{"PR_NUMBER", "${{ github.event.pull_request.number }}"},
}

// permissions は、受付の job に `read` で要る permissions の鍵と、受付がそれで読むもの。
var permissions = [][2]string{
	{"actions", "受付が宛先の先頭の apply の run と job を読みます"},
	{"pull-requests", "受付が宛先の open な Pull Request を読みます"},
}

// jobKeys は、job に置くと job ごと skip されるか失敗を無視するキー。needs: は、依存が skip されるとこの job も skip され、
// GitHub は skip された required の check を成功と数える。
var jobKeys = []string{"if", "continue-on-error", "needs"}

// Finding は、受付を起動する形から外れた箇所1つ。Line は workflow の行番号（1始まり）。
type Finding struct {
	Line    int
	Message string
}

// File は、env の宛先の gate の workflow のファイル名を返します。
func File(env string) string { return "deploy-gate-" + env + ".yaml" }

// Read は、workflow の本文を読み、env の宛先の出所の検査の job が受付を起動する形かを Check で判定します。YAML として
// 読めなければ ErrSyntax。
func Read(data []byte, env string) ([]Finding, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, xerrors.Wrapf(ErrSyntax, "%v", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return []Finding{{Line: 1, Message: "workflow の最上位が1つの mapping ではありません"}}, nil
	}
	return Check(doc.Content[0], env), nil
}

// Check は、workflow の最上位の mapping root から env の宛先の出所の検査の job を探し、受付を起動する形かを判定します。
// 外れた箇所が無ければ空を返す。
func Check(root *yaml.Node, env string) []Finding {
	id := JobPrefix + env
	k, job := lookup(value(root, "jobs"), id)
	if job == nil {
		return []Finding{{Line: 1, Message: fmt.Sprintf("job `%s` がありません", id)}}
	}
	return CheckJob(job, k.Line, id)
}

// CheckJob は、出所の検査の job（id、mapping の node と、その鍵の行）が、受付を起動する形かを判定します。次をすべて
// 満たすときに空を返す。
//
//   - job が if:・continue-on-error:・needs: と、マージキー・別名と、同じ mapping の中の同じキーを持たない
//   - job の permissions に `actions: read` と `pull-requests: read` が在る
//   - 受付の入口だけを実行する step がちょうど1つ在り、出所の検査の step と、同じ job に在る admin・prd の受付の step の後の、
//     job の最後の step である
//   - その step が name・id・env・run だけを持ち、env が決まった4つの名前と値だけを持つ
func CheckJob(job *yaml.Node, line int, id string) []Finding {
	var out []Finding
	add := func(l int, format string, args ...any) {
		out = append(out, Finding{Line: l, Message: fmt.Sprintf(format, args...)})
	}
	if job == nil || job.Kind != yaml.MappingNode {
		add(line, "job `%s` が mapping ではありません", id)
		return out
	}
	if l := opaque(job); l != 0 {
		add(l, "job `%s` にマージキーか別名を置けません。取り込んだ先のキーは、この検査から見えません", id)
		return out
	}
	if l := duplicated(job); l != 0 {
		add(l, "job `%s` の同じ mapping に同じキーが2つあります。この検査が読む値と、実行される値が食い違えます", id)
		return out
	}
	out = append(out, jobKeyFindings(job, line, id)...)
	steps := value(job, "steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		add(line, "job `%s` に steps の一覧がありません", id)
		return out
	}
	source, lastPrior, gates := stepPositions(steps)
	if len(gates) != 1 {
		add(line, "job `%s` に `%s` の step がちょうど1つ要ります（実際: %d）", id, Run, len(gates))
	}
	return append(out, gateFindings(steps, gates, source, lastPrior)...)
}

// jobKeyFindings は、job（id、鍵の行 line）が skip か失敗の無視を招くキーを持つ箇所と、permissions に要る `read` を欠く
// 箇所を返します。
func jobKeyFindings(job *yaml.Node, line int, id string) []Finding {
	var out []Finding
	for _, key := range jobKeys {
		if k, _ := lookup(job, key); k != nil {
			out = append(out, Finding{Line: k.Line, Message: fmt.Sprintf("job `%s` に %s: を置けません。job ごと skip されるか失敗が無視され、受付を走らせないまま required を満たします", id, key)})
		}
	}
	for _, p := range permissions {
		if _, v := lookup(value(job, "permissions"), p[0]); v == nil || v.Kind != yaml.ScalarNode || strings.TrimSpace(v.Value) != "read" {
			out = append(out, Finding{Line: line, Message: fmt.Sprintf("job `%s` の permissions に `%s: read` を置いてください。%s", id, p[0], p[1])})
		}
	}
	return out
}

// stepPositions は、steps の一覧のうち、最初の出所の検査の step の位置（無ければ -1）、最後の admin・prd の受付の step の
// 位置（無ければ -1）、受付の step の位置の一覧を返します。
func stepPositions(steps *yaml.Node) (int, int, []int) {
	source, lastPrior := -1, -1
	var gates []int
	for i, st := range steps.Content {
		switch runOf(st) {
		case SourceRun:
			if source < 0 {
				source = i
			}
		case Run:
			gates = append(gates, i)
		default:
			if slices.Contains(priorRuns, runOf(st)) {
				lastPrior = i
			}
		}
	}
	return source, lastPrior, gates
}

// gateFindings は、steps の gates の位置の受付の step が、出所の検査（source）と admin・prd の受付（lastPrior）の後の
// 最後の step でない箇所と、stepFindings の箇所を返します。
func gateFindings(steps *yaml.Node, gates []int, source, lastPrior int) []Finding {
	var out []Finding
	for _, i := range gates {
		st := steps.Content[i]
		_, r := lookup(st, "run")
		if source < 0 || i < source {
			out = append(out, Finding{Line: r.Line, Message: fmt.Sprintf("`%s` の step は、`%s` の step の後に置いてください", Run, SourceRun)})
		}
		if i < lastPrior {
			out = append(out, Finding{Line: r.Line, Message: fmt.Sprintf("`%s` の step は、同じ job の admin・prd の受付の step の後に置いてください", Run)})
		}
		if i != len(steps.Content)-1 {
			out = append(out, Finding{Line: r.Line, Message: fmt.Sprintf("`%s` の step は、job の最後の step に置いてください。失敗したとき、後ろの step（受付の記録の upload など）が走りません", Run)})
		}
		out = append(out, stepFindings(st, r.Line)...)
	}
	return out
}

// stepFindings は、受付の step のキーと env を検査します。
func stepFindings(st *yaml.Node, line int) []Finding {
	var out []Finding
	for i := 0; i+1 < len(st.Content); i += 2 {
		if k := st.Content[i]; !slices.Contains(stepKeys, k.Value) {
			out = append(out, Finding{Line: k.Line, Message: fmt.Sprintf("`%s` の step に %s: を置けません。受付を走らせないまま required を満たすか、make の振る舞いを替えます", Run, k.Value)})
		}
	}
	env := value(st, "env")
	want := map[string]bool{}
	for _, kv := range stepEnv {
		want[kv[0]] = true
		if _, v := lookup(env, kv[0]); v == nil || v.Kind != yaml.ScalarNode || strings.TrimSpace(v.Value) != kv[1] {
			out = append(out, Finding{Line: line, Message: fmt.Sprintf("`%s` の step の env の `%s` を `%s` にしてください", Run, kv[0], kv[1])})
		}
	}
	if env != nil && env.Kind == yaml.MappingNode {
		for i := 0; i+1 < len(env.Content); i += 2 {
			if k := env.Content[i]; !want[k.Value] {
				out = append(out, Finding{Line: k.Line, Message: fmt.Sprintf("`%s` の step の env に `%s` を置けません。make の振る舞いを替えます", Run, k.Value)})
			}
		}
	}
	return out
}

// opaque は、node の下にマージキー（<<）か別名があれば、その行を返します。無ければ 0。
func opaque(n *yaml.Node) int {
	if n.Kind == yaml.AliasNode {
		return n.Line
	}
	for i, c := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 && c.Value == "<<" {
			return c.Line
		}
		if l := opaque(c); l != 0 {
			return l
		}
	}
	return 0
}

// duplicated は、node の下の mapping に同じキーが2つあれば、2つ目の行を返します。無ければ 0。yaml.Node へ読むときは、
// 重複を誤りにしない。
func duplicated(n *yaml.Node) int {
	if n.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i+1 < len(n.Content); i += 2 {
			k := n.Content[i]
			if seen[k.Value] {
				return k.Line
			}
			seen[k.Value] = true
		}
	}
	for _, c := range n.Content {
		if l := duplicated(c); l != 0 {
			return l
		}
	}
	return 0
}

// runOf は、step の run: の値（前後の空白を除く）を返します。run: が無いか文字列でなければ空。
func runOf(st *yaml.Node) string {
	_, r := lookup(st, "run")
	if r == nil || r.Kind != yaml.ScalarNode {
		return ""
	}
	return strings.TrimSpace(r.Value)
}

// lookup は、mapping の node m の key の鍵と値の node を返します。m が mapping でないか key が無ければ両方 nil。
func lookup(m *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if k := m.Content[i]; k.Kind == yaml.ScalarNode && k.Value == key {
			return k, m.Content[i+1]
		}
	}
	return nil, nil
}

func value(m *yaml.Node, key string) *yaml.Node {
	_, v := lookup(m, key)
	return v
}
