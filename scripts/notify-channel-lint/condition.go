package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/workflow"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 週次の走査（`<x>-schedule.yaml`）の通知の job の `if:` を、.github/workflows/README.md の「通知の起動条件」の
// 形と照らします。式は積の項の集合として比べるので、項の並べ替えは通し、項を消すか足す変更は落とします。

const (
	scheduleSuffix   = "-schedule"
	failureJob       = "notify-failure"
	detectionJob     = "notify-detection"
	statusSuffix     = "-status"
	termAlways       = "always()"
	termSchedule     = "github.event_name == 'schedule'"
	failureOrCancel  = `contains(fromJSON('["failure", "cancelled"]'), %s)`
	shapeFailure     = "failure"
	shapeDetection   = "検出"
	localWorkflowDir = "./.github/workflows/"
	fieldResult      = "result"
	notifyFile       = "notify.yaml"
)

var (
	errNoScheduleNotify = xerrors.New("*-schedule.yaml に notify.yaml を呼ぶ job が1件も見つかりません")
	errTopLevelOr       = xerrors.New("積の外に || があります")
	errUnbalanced       = xerrors.New("括弧か引用符が閉じていません")
	errNeedsNotJob      = xerrors.New("needs が名指す job がこの workflow にありません")
	errMultilineIf      = xerrors.New("if: は1行の式で書いてください。続きの行と >-・| の書き方は読めません")
	errUnreadableNeeds  = xerrors.New("needs: は `needs: <job>` か `needs: [<job>, ...]` の1行で書いてください")
	errUnreadableOutput = xerrors.New("workflow_call の outputs を読めません。鍵を1行に1つ、ブロックの形で書いてください")
	errStatusBinding    = xerrors.New("通知の job の名前から、見る status を1つに決められません")

	jobIfLine      = regexp.MustCompile(`^ {4}if:[ \t]*(.*?)[ \t]*$`)
	wrappedExpr    = regexp.MustCompile(`^\$\{\{\s*(.*?)\s*\}\}$`)
	needsLine      = regexp.MustCompile(`^ {4}needs:[ \t]*(.*?)[ \t]*(?:#.*)?$`)
	jobUsesLine    = regexp.MustCompile(`^ {4}uses:\s*['"]?([^'"\s#]+)['"]?\s*(?:#.*)?$`)
	identifier     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	onKey          = regexp.MustCompile(`^(?:on|'on'|"on")[ \t]*:[ \t]*(?:#.*)?$`)
	callKey        = regexp.MustCompile(`^(\s*)(?:workflow_call|'workflow_call'|"workflow_call")[ \t]*:[ \t]*(.*?)[ \t]*$`)
	mappingKey     = regexp.MustCompile(`^\s*(?:"([^"]+)"|'([^']+)'|([A-Za-z0-9_-]+))[ \t]*:(?:[ \t]+(.*?))?[ \t]*$`)
	blankOrComment = regexp.MustCompile(`^\s*(?:#.*)?$`)
)

// isScheduleFile は、path が週次の走査の workflow（`<x>-schedule.yaml` / `.yml`）かを返します。
func isScheduleFile(path string) bool {
	base := filepath.Base(path)
	stem := strings.TrimSuffix(strings.TrimSuffix(base, ".yaml"), ".yml")
	return stem != base && strings.HasSuffix(stem, scheduleSuffix)
}

// notifyShape は、通知の job の名前から形（failure か検出か）と、`notify-failure-<検査>` の検査の名前を返します。
// 規則の外の名前なら ok は false です。
func notifyShape(id string) (shape, check string, ok bool) {
	switch {
	case id == failureJob, id == detectionJob:
		if id == failureJob {
			return shapeFailure, "", true
		}
		return shapeDetection, "", true
	case strings.HasPrefix(id, failureJob+"-") && len(id) > len(failureJob)+1:
		return shapeFailure, strings.TrimPrefix(id, failureJob+"-"), true
	}
	return "", "", false
}

// splitAnd は、式を括弧と引用符の外にある && で項に割り、各項を normalizeTerm で詰めて返します。
func splitAnd(expr string) ([]string, error) {
	var terms []string
	depth, start := 0, 0
	inQuote := false
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		switch {
		case c == '\'':
			inQuote = !inQuote
		case inQuote:
		case c == '(':
			depth++
		case c == ')':
			depth--
		case depth == 0 && strings.HasPrefix(expr[i:], "||"):
			return nil, errTopLevelOr
		case depth == 0 && strings.HasPrefix(expr[i:], "&&"):
			terms = append(terms, normalizeTerm(expr[start:i]))
			start = i + 2
			i++
		}
		if depth < 0 {
			return nil, errUnbalanced
		}
	}
	if depth != 0 || inQuote {
		return nil, errUnbalanced
	}
	return append(terms, normalizeTerm(expr[start:])), nil
}

// normalizeTerm は、引用符の外の空白の並びを1つに詰め、両端の空白を落とします。
func normalizeTerm(term string) string {
	var b strings.Builder
	inQuote, space := false, false
	for _, r := range strings.TrimSpace(term) {
		if r == '\'' {
			inQuote = !inQuote
		}
		if !inQuote && (r == ' ' || r == '\t') {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

// indentOf は、行の先頭の空白の幅を返します。
func indentOf(line string) int {
	return len(line) - len(strings.TrimLeft(line, " "))
}

// jobIf は、job の `if:` の式を `${{ }}` を外して返します。`if:` が無ければ ok は false です。
// 式が次の行へ続く書き方（字下げの深い続きの行、`>-`・`|`、値の無い `if:`）は、YAML が返す式と先頭の行が
// 食い違うので errMultilineIf を返します。
func jobIf(job workflow.Job) (expr string, line int, ok bool, err error) {
	for i, ln := range job.Lines {
		m := jobIfLine.FindStringSubmatch(ln.Text)
		if m == nil {
			continue
		}
		if m[1] == "" || strings.HasPrefix(m[1], ">") || strings.HasPrefix(m[1], "|") || continues(job.Lines[i+1:]) {
			return "", ln.Number, true, errMultilineIf
		}
		if w := wrappedExpr.FindStringSubmatch(m[1]); w != nil {
			return w[1], ln.Number, true, nil
		}
		return m[1], ln.Number, true, nil
	}
	return "", job.Number, false, nil
}

// continues は、job の鍵の行の後に続く行 rest の、空行とコメントの行を飛ばした次の行が、鍵より深い字下げかを返します。
func continues(rest []workflow.Line) bool {
	for _, ln := range rest {
		if blankOrComment.MatchString(ln.Text) {
			continue
		}
		return indentOf(ln.Text) > 4
	}
	return false
}

// jobNeeds は、job の `needs:` が名指す job を返します。`needs: x` と `needs: [x, y]` の1行だけを読み、
// それ以外の書き方は errUnreadableNeeds を返します。
func jobNeeds(job workflow.Job) ([]string, error) {
	for i, ln := range job.Lines {
		m := needsLine.FindStringSubmatch(ln.Text)
		if m == nil {
			continue
		}
		value := m[1]
		if value == "" || continues(job.Lines[i+1:]) {
			return nil, errUnreadableNeeds
		}
		if strings.HasPrefix(value, "[") != strings.HasSuffix(value, "]") {
			return nil, errUnreadableNeeds
		}
		var out []string
		for item := range strings.SplitSeq(strings.Trim(value, "[]"), ",") {
			id := strings.Trim(strings.TrimSpace(item), `'"`)
			if !identifier.MatchString(id) {
				return nil, errUnreadableNeeds
			}
			out = append(out, id)
		}
		return out, nil
	}
	return nil, nil
}

// workflowCallOutputs は、workflow の本文から、トップレベルの `on:` の直下の `workflow_call.outputs` の鍵を返します。workflow_call が無いか、
// outputs を持たなければ空です。読めない形は errUnreadableOutput を返します。
func workflowCallOutputs(source string) ([]string, error) {
	lines := strings.Split(source, "\n")
	start := slices.IndexFunc(lines, onKey.MatchString)
	if start < 0 {
		return nil, nil
	}
	block := childBlock(lines[start+1:], 0)
	childIndent := -1
	for i, ln := range block {
		if blankOrComment.MatchString(ln) {
			continue
		}
		if childIndent < 0 {
			childIndent = indentOf(ln)
		}
		m := callKey.FindStringSubmatch(ln)
		if m == nil || len(m[1]) != childIndent {
			continue
		}
		if m[2] != "" && !strings.HasPrefix(m[2], "#") {
			return nil, errUnreadableOutput
		}
		return outputsUnder(block[i+1:], childIndent)
	}
	return nil, nil
}

// outputsUnder は、桁 indent の鍵の下に続く行 lines から、その直下の `outputs:` の直下の鍵を返します。
func outputsUnder(lines []string, indent int) ([]string, error) {
	block := childBlock(lines, indent)
	childIndent := -1
	for i, ln := range block {
		if blankOrComment.MatchString(ln) {
			continue
		}
		if childIndent < 0 {
			childIndent = indentOf(ln)
		}
		if indentOf(ln) != childIndent {
			continue
		}
		m := mappingKey.FindStringSubmatch(ln)
		if m == nil || keyName(m) != "outputs" {
			continue
		}
		if m[4] != "" && !strings.HasPrefix(m[4], "#") {
			return nil, errUnreadableOutput
		}
		return mappingKeys(childBlock(block[i+1:], childIndent))
	}
	return nil, nil
}

// childBlock は、桁 indent の鍵の直後から、その鍵より深い行が続く範囲を返します。空行とコメントの行では切りません。
func childBlock(lines []string, indent int) []string {
	for i, ln := range lines {
		if !blankOrComment.MatchString(ln) && indentOf(ln) <= indent {
			return lines[:i]
		}
	}
	return lines
}

// mappingKeys は、ブロック block の最も浅い桁の鍵を返します。その桁で鍵として読めない行と、エスケープを含む引用符の鍵
// （YAML が別の字面に戻すので、名前を字面から決められない）があれば errUnreadableOutput です。
func mappingKeys(block []string) ([]string, error) {
	keyIndent := -1
	var keys []string
	for _, ln := range block {
		if blankOrComment.MatchString(ln) {
			continue
		}
		if keyIndent < 0 {
			keyIndent = indentOf(ln)
		}
		if indentOf(ln) != keyIndent {
			continue
		}
		m := mappingKey.FindStringSubmatch(ln)
		if m == nil || strings.Contains(m[1], `\`) || strings.Contains(m[2], "''") {
			return nil, errUnreadableOutput
		}
		keys = append(keys, keyName(m))
	}
	return keys, nil
}

// keyName は、mappingKey の一致から、引用符を外した鍵の名前を返します。
func keyName(m []string) string {
	for _, k := range m[1:4] {
		if k != "" {
			return k
		}
	}
	return ""
}

// statusOutputs は、job が uses で呼ぶ workflow の、`-status` で終わる outputs を昇順で返します。
// job が同じリポジトリの workflow を呼ばなければ空です。呼んだ先を読めなければエラーです。
func statusOutputs(dir string, job workflow.Job) ([]string, error) {
	for _, ln := range job.Lines {
		m := jobUsesLine.FindStringSubmatch(ln.Text)
		if m == nil || !strings.HasPrefix(m[1], localWorkflowDir) {
			continue
		}
		path := filepath.Join(dir, strings.TrimPrefix(m[1], localWorkflowDir))
		raw, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s が呼ぶ %s の読み取り", job.ID, m[1])
		}
		outputs, err := workflowCallOutputs(string(raw))
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s が呼ぶ %s", job.ID, m[1])
		}
		var statuses []string
		for _, key := range outputs {
			if strings.HasSuffix(key, statusSuffix) {
				statuses = append(statuses, key)
			}
		}
		sort.Strings(statuses)
		return statuses, nil
	}
	return nil, nil
}

// bindStatus は、通知の job が見る status を名前から1つに決めます。`notify-failure-<検査>` は `<検査>-status` か
// `-<検査>-status` で終わる status を、`notify-failure`・`notify-detection` は、どの `<検査>` にも当たらない残りの
// status を見ます。`notify-failure-<検査>` には当たる status が要り、ほかは status が無ければ空です。
func bindStatus(check string, statuses, checks []string) (string, error) {
	if len(statuses) == 0 && check == "" {
		return "", nil
	}
	var picked []string
	for _, s := range statuses {
		if check != "" && statusOf(check, s) || check == "" && !claimed(s, checks) {
			picked = append(picked, s)
		}
	}
	if len(picked) != 1 {
		return "", xerrors.Wrapf(errStatusBinding, "候補 %d 件（%s）", len(picked), strings.Join(picked, "・"))
	}
	return picked[0], nil
}

// statusOf は、status s が検査 check のものか（`<check>-status` か `-<check>-status` で終わるか）を返します。
func statusOf(check, s string) bool {
	return s == check+statusSuffix || strings.HasSuffix(s, "-"+check+statusSuffix)
}

func claimed(s string, checks []string) bool {
	for _, c := range checks {
		if statusOf(c, s) {
			return true
		}
	}
	return false
}

// needsRef は、needs の job j の field（`result`・`outputs.<名前>`）を指す式を返します。
func needsRef(j, field string) string {
	return "needs." + j + "." + field
}

// candidate は、形が許す項の集合と、それが名指す needs の job と status（無ければ空）です。
type candidate struct {
	terms  []string
	needs  string
	status string
}

// failureCandidate は、needs の job j の failure の通知の項の集合を返します。status s が空なら job の result を、
// あれば取り消し・status・result の順に見ます。
func failureCandidate(j, s string) candidate {
	r := needsRef(j, fieldResult)
	if s != "" {
		r = fmt.Sprintf("%s == 'cancelled' && 'cancelled' || %s || %s", needsRef(j, fieldResult), needsRef(j, "outputs."+s), needsRef(j, fieldResult))
	}
	return candidate{terms: []string{termAlways, termSchedule, fmt.Sprintf(failureOrCancel, r)}, needs: j, status: s}
}

// detectionCandidate は、needs の job j の検出の通知の項の集合を返します。status s があれば、取り消しでないことと
// その status が success であることを足します。
func detectionCandidate(j, s string) candidate {
	count := []string{needsRef(j, "outputs.count") + " != ''", needsRef(j, "outputs.count") + " != '0'"}
	if s == "" {
		return candidate{terms: append([]string{termSchedule}, count...), needs: j}
	}
	terms := make([]string, 0, 4+len(count))
	terms = append(terms, termAlways, termSchedule, needsRef(j, fieldResult)+" != 'cancelled'", needsRef(j, "outputs."+s)+" == 'success'")
	return candidate{terms: append(terms, count...), needs: j, status: s}
}

// sameSet は、2つの項の並びが重複を含めて同じ集合かを返します。
func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := slicesSorted(a), slicesSorted(b)
	for i := range x {
		if x[i] != y[i] {
			return false
		}
	}
	return true
}

func slicesSorted(s []string) []string {
	out := append([]string(nil), s...)
	sort.Strings(out)
	return out
}

// scheduleCheck は、1つの `<x>-schedule.yaml` の通知の job を照らした結果です。
type scheduleCheck struct {
	findings []lintreport.Finding
	checked  int
}

// scheduleJobs は、週次の走査の workflow 1本の job を、通知の job と、通知に見られる側の job に分けたものです。
type scheduleJobs struct {
	notify     []workflow.Job
	statusesOf map[string][]string // 通知でない job → 呼んだ workflow の status（無ければ空）
	checksOf   map[string][]string // 通知でない job → その status に if: が当たった `notify-failure-<検査>` の検査の名前
}

// checkSchedule は、週次の走査の workflow 1本の通知の job の名前と `if:` を照らし、通知でない job ごとに、
// その失敗（status があれば status ごと）をちょうど1つの failure の通知が見ることを照らします。
func checkSchedule(path string, split workflow.Split) scheduleCheck {
	sj, findings := classifyJobs(path, filepath.Dir(path), split.Jobs)
	res := scheduleCheck{findings: findings, checked: len(sj.notify)}
	covered := map[string][]string{} // "<job>\x00<status>" → それを見る failure の通知
	// 検査の名前のある通知を先に照らし、if: が当たった status だけを、名前の無い通知の割当から外す。
	ordered := slices.Clone(sj.notify)
	slices.SortStableFunc(ordered, func(a, b workflow.Job) int { return boolOrder(checkOf(a.ID) == "") - boolOrder(checkOf(b.ID) == "") })
	for _, job := range ordered {
		key, f := checkNotifyJob(path, job, sj)
		res.findings = append(res.findings, f...)
		if key == "" {
			continue
		}
		covered[key] = append(covered[key], job.ID)
		if check := checkOf(job.ID); check != "" {
			j, _, _ := strings.Cut(key, "\x00")
			sj.checksOf[j] = append(sj.checksOf[j], check)
		}
	}
	res.findings = append(res.findings, coverageFindings(path, sj.statusesOf, covered)...)
	return res
}

// checkOf は、通知の job の名前 `notify-failure-<検査>` の検査の名前を返します。無ければ空です。
func checkOf(id string) string {
	_, check, _ := notifyShape(id)
	return check
}

func boolOrder(b bool) int {
	if b {
		return 1
	}
	return 0
}

// classifyJobs は、job を通知とそれ以外に分け、通知でない job が呼ぶ workflow の status を読みます。
func classifyJobs(path, dir string, jobs []workflow.Job) (scheduleJobs, []lintreport.Finding) {
	sj := scheduleJobs{statusesOf: map[string][]string{}, checksOf: map[string][]string{}}
	var findings []lintreport.Finding
	for _, job := range jobs {
		if callsNotify(job) {
			sj.notify = append(sj.notify, job)
			continue
		}
		statuses, err := statusOutputs(dir, job)
		if err != nil {
			findings = append(findings, lintreport.Finding{File: path, Line: job.Number, Message: err.Error()})
		}
		sj.statusesOf[job.ID] = statuses
	}
	return sj, findings
}

// checkNotifyJob は、通知の job 1つの名前と `if:` を照らします。failure の形に合えば、見ている
// "<job>\x00<status>" を返します。
func checkNotifyJob(path string, job workflow.Job, sj scheduleJobs) (string, []lintreport.Finding) {
	fail := func(line int, msg string) (string, []lintreport.Finding) {
		return "", []lintreport.Finding{{File: path, Line: line, Message: msg}}
	}
	shape, check, ok := notifyShape(job.ID)
	if !ok {
		return fail(job.Number, fmt.Sprintf(
			"job %s は notify.yaml を呼びますが、名前が %s・%s-<検査>・%s のどれでもありません。どの起動条件で照らすかを決められません",
			job.ID, failureJob, failureJob, detectionJob))
	}
	terms, line, err := ifTerms(job)
	if err != nil {
		return fail(line, fmt.Sprintf("job %s の if: を項に割れません: %v", job.ID, err))
	}
	candidates, err := jobCandidates(shape, check, job, sj)
	if err != nil {
		return fail(job.Number, fmt.Sprintf("job %s: %v", job.ID, err))
	}
	for _, c := range candidates {
		if !sameSet(terms, c.terms) {
			continue
		}
		if shape == shapeFailure {
			return c.needs + "\x00" + c.status, nil
		}
		return "", nil
	}
	return fail(line, mismatchMessage(job.ID, shape, terms, candidates))
}

// ifTerms は、job の `if:` の積の項を返します。`if:` が無ければ項は空です。
func ifTerms(job workflow.Job) ([]string, int, error) {
	expr, line, ok, err := jobIf(job)
	if !ok || err != nil {
		return nil, line, err
	}
	terms, err := splitAnd(expr)
	return terms, line, err
}

// jobCandidates は、job の needs ごとに、形 shape と名前が決める status の項の集合を集めます。
func jobCandidates(shape, check string, job workflow.Job, sj scheduleJobs) ([]candidate, error) {
	needs, err := jobNeeds(job)
	if err != nil {
		return nil, err
	}
	out := make([]candidate, 0, len(needs))
	var bindErr error
	for _, j := range needs {
		statuses, ok := sj.statusesOf[j]
		if !ok {
			return nil, xerrors.Wrapf(errNeedsNotJob, "%s", j)
		}
		s, err := bindStatus(check, statuses, sj.checksOf[j])
		if err != nil {
			// 別の needs の job で名前が当たれば、そちらの候補で照らす。どれにも当たらないときだけ報告する。
			bindErr = xerrors.Wrapf(err, "%s が出す status", j)
			continue
		}
		if shape == shapeFailure {
			out = append(out, failureCandidate(j, s))
		} else {
			out = append(out, detectionCandidate(j, s))
		}
	}
	if len(out) == 0 && bindErr != nil {
		return nil, bindErr
	}
	return out, nil
}

func mismatchMessage(id, shape string, terms []string, candidates []candidate) string {
	if len(candidates) == 0 {
		return fmt.Sprintf("job %s は needs で呼んだ job を名指していないので、%s の通知の起動条件を照らせません", id, shape)
	}
	alts := make([]string, 0, len(candidates))
	for _, c := range candidates {
		alts = append(alts, strings.Join(c.terms, " && "))
	}
	return fmt.Sprintf("job %s の if: の項（%s）が %s の通知の形に合いません。README.md の「通知の起動条件」の形は次のどれかです: %s",
		id, strings.Join(terms, " && "), shape, strings.Join(alts, " / "))
}

// coverageFindings は、通知でない job ごとに、その失敗（status があれば status ごと）を見る failure の通知が
// ちょうど1つあるかを照らします。
func coverageFindings(path string, statusesOf, covered map[string][]string) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, j := range sortedJobKeys(statusesOf) {
		statuses := statusesOf[j]
		if len(statuses) == 0 {
			statuses = []string{""}
		}
		for _, s := range statuses {
			what := j + " の失敗を見る"
			if s != "" {
				what = j + " が出す " + s + " を見る"
			}
			switch by := covered[j+"\x00"+s]; len(by) {
			case 1:
			case 0:
				findings = append(findings, lintreport.Finding{File: path, Line: 1, Message: what + " failure の通知がありません。その検査が落ちた週に誰にも届きません"})
			default:
				findings = append(findings, lintreport.Finding{File: path, Line: 1, Message: fmt.Sprintf(
					"%s failure の通知が %d 件あります（%s）。1件にしてください", what, len(by), strings.Join(by, "・"))})
			}
		}
	}
	return findings
}

func sortedJobKeys(m map[string][]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
