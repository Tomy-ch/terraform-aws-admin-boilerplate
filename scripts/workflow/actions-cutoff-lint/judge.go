package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/lintreport"
	"scripts/lib/xerrors"
)

// 1つの job の中の step の結果を集めて判定する step（判定の step）の形。名前が judgeStep で、env の resultsEnv に
// `<名前> <結果>`（部分を持つ job では `<名前> <結果> <選び>`）の行を並べる。
const (
	judgeStep  = "Judge the checks"
	resultsEnv = "RESULTS"
	setupID    = "setup"
	statusID   = "status"
)

var (
	// errNoJudge は、判定の step を持つ job が1つも無いことを表す。照らす相手を失ったまま成功で返さない。
	errNoJudge = xerrors.New("判定の step（" + judgeStep + " と env の " + resultsEnv + "）を持つ job が1件も見つかりません")

	// 結果の欄の形。outcome、出力の status（無ければ missing）、飛ばした step を skipped と読んでから出力の status を読む形、
	// 条件付きの step の skipped を success に読み替える形の4つ。
	resultOutcome     = regexp.MustCompile(`^\$\{\{ steps\.([a-z0-9-]+)\.outcome \}\}$`)
	resultStatus      = regexp.MustCompile(`^\$\{\{ steps\.([a-z0-9-]+)\.outputs\.status \|\| 'missing' \}\}$`)
	resultSkipStatus  = regexp.MustCompile(`^\$\{\{ steps\.([a-z0-9-]+)\.outcome == 'skipped' && 'skipped' \|\| steps\.([a-z0-9-]+)\.outputs\.status \|\| 'missing' \}\}$`)
	resultSkipSuccess = regexp.MustCompile(`^\$\{\{ steps\.([a-z0-9-]+)\.outcome == 'skipped' && 'success' \|\| steps\.([a-z0-9-]+)\.outcome \}\}$`)
	// 出力の status を書く step か。検査の失敗を status=failure に書いて exit 0 する step は、outcome では落ちを読めない。
	writesStatus = regexp.MustCompile(`(?m)echo "status=`)
	// 選びの欄の形。step の if: の末尾の選びの式をそのまま写し、選ばれたかを selected・unselected で返す。
	selection = regexp.MustCompile(`^\$\{\{ (\(needs\.select\.outputs\.run == '' \|\| contains\(fromJSON\(needs\.select\.outputs\.run\), '[a-z0-9-]+:[a-z0-9-]+'\)\)) && 'selected' \|\| 'unselected' \}\}$`)
	// step の if: の中の選びの式。
	stepSelection = regexp.MustCompile(`\(needs\.select\.outputs\.run == '' \|\| contains\(fromJSON\(needs\.select\.outputs\.run\), '[a-z0-9-]+:[a-z0-9-]+'\)\)`)
)

// guard は、runner の封じ込めが成ったことの条件。
const guard = "(steps.harden-runner.outcome == 'success' || steps.harden-runner-retry.outcome == 'success')"

// judgeIf は、判定の step の if: の形。runner の封じ込めが成ったときは、前の step の落ちと取り消しでも走る。
const judgeIf = guard + " && always()"

// partPrefix は、部分の step の if: の、封じ込めの条件の後・選びの式の前の形。前の部分が落ちても、準備が成っていれば走る ——
// 暗黙の success() では、前の部分の落ちが後ろの部分を隠す。
const partPrefix = "!cancelled() && " + setupSuccess + " && "

// setupSuccess は、[partPrefix] が持つ、準備の成否の条件。
const setupSuccess = "steps." + setupID + ".outcome == 'success'"

// judgeStepNode は、判定の照合に要る step の欄。
type judgeStepNode struct {
	line    int
	id      string
	name    string
	cond    string
	uses    string
	run     string
	results string
}

// resultKind は、結果の欄の形。
type resultKind int

const (
	kindOutcome resultKind = iota
	kindStatus
	kindSkipStatus
	kindSkipSuccess
)

// resultRow は、resultsEnv の1行。
type resultRow struct {
	label     string
	ref       string
	kind      resultKind
	selection string
	hasSel    bool
}

// judgeFindings は、workflow（path、中身 raw）の判定の step を持つ job ごとに、step と resultsEnv が食い違わないことを
// 確かめ、所見と、照らした job の数を返します。
//
//   - setup の step と判定の step の間の、id を持つ step の集合が、resultsEnv の行が結果を読む step の集合と一致する
//   - 結果の欄が、決まった形（[resultKind]）のどれかである。選びの欄を持つ行と持たない行を混ぜない
//   - if: に選びの式を持つ step（部分の step）の if: は、封じ込めの条件・`!cancelled()`・準備の成否・選びの式だけの決まった形。
//     部分を持たない job の step は、前の step の結果に依る step（要約・報告）を持ちうるので見ない。走らなかった step は
//     判定が skipped として落とすので、緑にはならない
//   - 選びの欄は、その step の if: の選びの式と同じ式であり、if: に選びの式を持つ step の行は選びの欄を持つ
//   - 結果の欄の形が step に合う（[kindMessages]）
//   - status の step は判定の step より後ろに置く
//   - 判定の step は job に1つで、if: は [judgeIf] か always()。部分の step を持つ job は判定の step を持つ。
//     部分の結果を Pull Request へ書くだけの step は、部分の step に数えない
//
// YAML として読めない workflow は所見にする —— 行で読む走査は通っても、判定の step を照らせない。
func judgeFindings(path, raw string) ([]lintreport.Finding, int) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(raw), &doc); err != nil {
		return []lintreport.Finding{{File: path, Line: 1, Message: fmt.Sprintf("YAML として読めず、判定の step を照らせません: %v", err)}}, 0
	}
	if len(doc.Content) == 0 {
		return nil, 0
	}
	jobs := mapValue(doc.Content[0], "jobs")
	if jobs == nil || jobs.Kind != yaml.MappingNode {
		return nil, 0
	}
	var findings []lintreport.Finding
	checked := 0
	for i := 0; i+1 < len(jobs.Content); i += 2 {
		f, ok := jobFindings(path, jobs.Content[i].Value, jobs.Content[i+1])
		findings = append(findings, f...)
		if ok {
			checked++
		}
	}
	return findings, checked
}

// jobFindings は、workflow path の job id（本体 job）の判定の step の所見と、判定の step をちょうど1つ持つ（照らした）かを
// 返します。
func jobFindings(path, id string, job *yaml.Node) ([]lintreport.Finding, bool) {
	steps := judgeSteps(job)
	var judges []int
	for k, st := range steps {
		if st.name == judgeStep && st.results != "" {
			judges = append(judges, k)
		}
	}
	parted := slices.ContainsFunc(steps, func(st judgeStepNode) bool {
		return st.uses != commentAction && stepSelection.MatchString(st.cond)
	})
	switch {
	case len(judges) == 0 && parted:
		return []lintreport.Finding{{File: path, Line: job.Line, Message: fmt.Sprintf("job `%s` は部分の step を持つのに、判定の step（%s と env の %s）がありません", id, judgeStep, resultsEnv)}}, false
	case len(judges) == 0:
		return nil, false
	case len(judges) > 1:
		return []lintreport.Finding{{File: path, Line: steps[judges[1]].line, Message: fmt.Sprintf("job `%s` が判定の step を %d 個持っています。1つにしてください", id, len(judges))}}, false
	}
	j := judges[0]
	msgs := jobJudgeMessages(steps, j)
	if c := strings.TrimSpace(steps[j].cond); c != judgeIf && c != "always()" {
		msgs = append(msgs, fmt.Sprintf("if: は `%s` か `always()` にします。ほかの形では、前の step の落ちか取り消しで判定が走らないことがあります", judgeIf))
	}
	var out []lintreport.Finding
	for _, m := range msgs {
		out = append(out, lintreport.Finding{File: path, Line: steps[j].line, Message: fmt.Sprintf("job `%s` の判定の step: %s", id, m)})
	}
	return out, true
}

// jobJudgeMessages は、判定の step が steps[j] の job の食い違いを文で返します。
func jobJudgeMessages(steps []judgeStepNode, j int) []string {
	judged, order, out := judgedSteps(steps, j)
	for _, id := range order {
		out = append(out, partIfMessages(judged[id])...)
	}
	for k, st := range steps {
		if st.id == statusID && k < j {
			out = append(out, "id が "+statusID+" の step を判定の step より後ろに置いてください")
		}
	}
	rows, msgs := parseResults(steps[j].results)
	out = append(out, msgs...)
	return append(out, rowMessages(rows, judged, order)...)
}

// judgedSteps は、判定の step が steps[j] の job の、setup と判定の間の id を持つ step を id ごとに、その並びと合わせて
// 返します。setup が判定より前に無ければそれを文で返し、判定より前の step をすべて照らす。
func judgedSteps(steps []judgeStepNode, j int) (map[string]judgeStepNode, []string, []string) {
	var out []string
	s := slices.IndexFunc(steps, func(st judgeStepNode) bool { return st.id == setupID })
	if s < 0 || s > j {
		out = append(out, "判定の step より前に id が "+setupID+" の step がありません")
		s = -1
	}
	judged := map[string]judgeStepNode{}
	var order []string
	for _, st := range steps[s+1 : j] {
		if st.id != "" {
			judged[st.id] = st
			order = append(order, st.id)
		}
	}
	return judged, order, out
}

// partIfMessages は、step st が部分の step（if: に選びの式を持つ）なら、その if: が決まった形でないことを文で返します。
func partIfMessages(st judgeStepNode) []string {
	c := strings.TrimSpace(st.cond)
	sel := stepSelection.FindString(c)
	if sel == "" || strings.TrimPrefix(c, guard+" && ") == partPrefix+sel {
		return nil
	}
	return []string{fmt.Sprintf("部分の step `%s` の if: は `%s && %s<選びの式>`（`%s && ` は省いてよい）にします。ほかの条件を足すと、選びが空でも走らないことがあります", st.id, guard, partPrefix, guard)}
}

// rowMessages は、RESULTS の行 rows と、判定の対象の step judged（並び order）の食い違いを文で返します。
func rowMessages(rows []resultRow, judged map[string]judgeStepNode, order []string) []string {
	var out []string
	read := map[string]bool{}
	for _, r := range rows {
		if read[r.ref] {
			out = append(out, fmt.Sprintf("step `%s` の結果を2度読んでいます", r.ref))
		}
		read[r.ref] = true
		st, ok := judged[r.ref]
		if !ok {
			out = append(out, fmt.Sprintf("行 `%s` が、setup と判定の間に無い step `%s` の結果を読んでいます", r.label, r.ref))
			continue
		}
		out = append(out, selectionMessages(r, st)...)
		out = append(out, kindMessages(r, st)...)
	}
	for _, id := range order {
		if !read[id] {
			out = append(out, fmt.Sprintf("step `%s` の結果を %s の行が読んでいません", id, resultsEnv))
		}
	}
	return out
}

// selectionMessages は、行 r の選びの欄と、それが結果を読む step st の if: の選びの式の食い違いを返します。
func selectionMessages(r resultRow, st judgeStepNode) []string {
	want := stepSelection.FindAllString(st.cond, -1)
	switch {
	case len(want) > 1:
		return []string{fmt.Sprintf("step `%s` の if: が選びの式を2つ持っています", st.id)}
	case len(want) == 1 && !r.hasSel:
		return []string{fmt.Sprintf("行 `%s` に、step `%s` の if: の選びの式 `%s` を写した選びの欄がありません", r.label, st.id, want[0])}
	case len(want) == 1 && r.selection != want[0]:
		return []string{fmt.Sprintf("行 `%s` の選びの欄 `%s` が、step `%s` の if: の選びの式 `%s` と違います", r.label, r.selection, st.id, want[0])}
	case len(want) == 1 && !strings.HasSuffix(strings.TrimSpace(st.cond), "&& "+want[0]):
		return []string{fmt.Sprintf("step `%s` の if: は、選びの式を末尾に && で置いてください", st.id)}
	case len(want) == 0 && r.hasSel && r.selection != "selected":
		return []string{fmt.Sprintf("行 `%s` の step `%s` は if: に選びの式を持たないので、選びの欄は selected にします", r.label, st.id)}
	}
	return nil
}

// parseResults は、resultsEnv の本文を行に分けて読みます。読めない行と、選びの欄の有無が揃わないことを文で返す。
func parseResults(body string) ([]resultRow, []string) {
	var (
		rows []resultRow
		out  []string
	)
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		r, msg := parseRow(l)
		if msg != "" {
			out = append(out, msg)
			continue
		}
		rows = append(rows, r)
	}
	if len(rows) == 0 && len(out) == 0 {
		out = append(out, resultsEnv+" に行がありません")
	}
	with := 0
	for _, r := range rows {
		if r.hasSel {
			with++
		}
	}
	if with != 0 && with != len(rows) {
		out = append(out, fmt.Sprintf("%s の行のうち %d 行だけが選びの欄を持っています。持つなら全部の行に置いてください", resultsEnv, with))
	}
	return rows, out
}

// parseRow は、RESULTS の空でない1行 l を読みます。読めなければ、その理由の文を返す。
func parseRow(l string) (resultRow, string) {
	label, rest, ok := strings.Cut(l, " ")
	if !ok {
		return resultRow{}, fmt.Sprintf("行 `%s` に結果の欄がありません", l)
	}
	value, sel := splitResult(rest)
	ref, kind, ok := resultRef(value)
	if !ok {
		return resultRow{}, fmt.Sprintf("行 `%s` の結果の欄 `%s` が決まった形（outcome・outputs.status || 'missing'・skipped の読み替え）ではありません", label, value)
	}
	r := resultRow{label: label, ref: ref, kind: kind}
	switch sel {
	case "":
	case "selected":
		r.selection, r.hasSel = sel, true
	default:
		m := selection.FindStringSubmatch(sel)
		if m == nil {
			return resultRow{}, fmt.Sprintf("行 `%s` の選びの欄 `%s` を読めません", label, sel)
		}
		r.selection, r.hasSel = m[1], true
	}
	return r, ""
}

// splitResult は、行の名前の後ろを、結果の欄と選びの欄に分けます。どちらの欄も `${{ … }}` か空白を含まない語。
func splitResult(rest string) (value, sel string) {
	rest = strings.TrimSpace(rest)
	if strings.HasPrefix(rest, "${{") {
		end := strings.Index(rest, "}}")
		if end < 0 {
			return rest, ""
		}
		return rest[:end+2], strings.TrimSpace(rest[end+2:])
	}
	value, sel, _ = strings.Cut(rest, " ")
	return value, strings.TrimSpace(sel)
}

// resultRef は、結果の欄 value が読む step の id と欄の形を返します。決まった形でなければ ok が false。
func resultRef(value string) (string, resultKind, bool) {
	if m := resultOutcome.FindStringSubmatch(value); m != nil {
		return m[1], kindOutcome, true
	}
	if m := resultStatus.FindStringSubmatch(value); m != nil {
		return m[1], kindStatus, true
	}
	if m := resultSkipStatus.FindStringSubmatch(value); m != nil && m[1] == m[2] {
		return m[1], kindSkipStatus, true
	}
	if m := resultSkipSuccess.FindStringSubmatch(value); m != nil && m[1] == m[2] {
		return m[1], kindSkipSuccess, true
	}
	return "", 0, false
}

// kindMessages は、行 r の結果の欄の形が、それが結果を読む step st に合わないことを返します。出力の status を書く step は
// status の形で読む。選びの欄（式）を持つ行は、飛ばした step を success に読み替えず、status を書く step は飛ばしたことを
// skipped と読んでから status を読む —— 選ばれずに飛ばした step の status は空で、missing と読むと正しく絞った run が落ちる。
func kindMessages(r resultRow, st judgeStepNode) []string {
	status := writesStatus.MatchString(st.run)
	selected := r.hasSel && r.selection != "selected"
	switch {
	case status && r.kind != kindStatus && r.kind != kindSkipStatus:
		return []string{fmt.Sprintf("行 `%s` の step `%s` は出力の status を書くので、結果の欄は outputs.status を読む形にします", r.label, st.id)}
	case !status && (r.kind == kindStatus || r.kind == kindSkipStatus):
		return []string{fmt.Sprintf("行 `%s` の step `%s` は出力の status を書かないので、結果の欄は outcome を読む形にします", r.label, st.id)}
	case r.hasSel && r.kind == kindSkipSuccess:
		return []string{fmt.Sprintf("行 `%s` は選びの欄を持つので、飛ばした step を success に読み替えません", r.label)}
	case selected && r.kind == kindStatus:
		return []string{fmt.Sprintf("行 `%s` は選びの欄を持つので、飛ばしたことを skipped と読んでから status を読む形にします", r.label)}
	}
	return nil
}

// judgeSteps は、job の steps を、照合に要る欄だけ読んで並べます。
func judgeSteps(job *yaml.Node) []judgeStepNode {
	steps := mapValue(job, "steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		return nil
	}
	out := make([]judgeStepNode, 0, len(steps.Content))
	for _, st := range steps.Content {
		n := judgeStepNode{line: st.Line}
		n.id = scalar(st, "id")
		n.name = scalar(st, "name")
		n.cond = scalar(st, "if")
		n.uses = scalar(st, "uses")
		n.run = scalar(st, "run")
		env := mapValue(st, "env")
		n.results = scalar(env, resultsEnv)
		out = append(out, n)
	}
	return out
}

// scalar は、mapping m の key の値がスカラーならその字面を、そうでなければ空を返します。
func scalar(m *yaml.Node, key string) string {
	if v := mapValue(m, key); v != nil && v.Kind == yaml.ScalarNode {
		return v.Value
	}
	return ""
}

// mapValue は、mapping m の key の値を返します。無ければ nil。
func mapValue(m *yaml.Node, key string) *yaml.Node {
	if m == nil || m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}
