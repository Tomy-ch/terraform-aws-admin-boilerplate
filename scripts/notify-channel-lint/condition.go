package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
)

var (
	errNoScheduleNotify = xerrors.New("*-schedule.yaml に notify.yaml を呼ぶ job が1件も見つかりません")
	errTopLevelOr       = xerrors.New("積の外に || があります")
	errUnbalanced       = xerrors.New("括弧か引用符が閉じていません")
	errNeedsNotJob      = xerrors.New("needs が名指す job がこの workflow にありません")

	jobIfLine      = regexp.MustCompile(`^ {4}if:\s*(.*?)\s*$`)
	wrappedExpr    = regexp.MustCompile(`^\$\{\{\s*(.*?)\s*\}\}$`)
	needsLine      = regexp.MustCompile(`^ {4}needs:\s*(.*?)\s*(?:#.*)?$`)
	jobUsesLine    = regexp.MustCompile(`^ {4}uses:\s*['"]?([^'"\s#]+)['"]?\s*(?:#.*)?$`)
	identifier     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	callKey        = regexp.MustCompile(`^(\s*)workflow_call:\s*(?:#.*)?$`)
	mappingKey     = regexp.MustCompile(`^(\s*)([A-Za-z0-9_-]+):`)
	blankOrComment = regexp.MustCompile(`^\s*(?:#.*)?$`)
)

// isScheduleFile は、path が週次の走査の workflow（`<x>-schedule.yaml` / `.yml`）かを返します。
func isScheduleFile(path string) bool {
	base := filepath.Base(path)
	stem := strings.TrimSuffix(strings.TrimSuffix(base, ".yaml"), ".yml")
	return stem != base && strings.HasSuffix(stem, scheduleSuffix)
}

// notifyShape は、通知の job の名前から形（failure か検出か）を返します。規則の外の名前なら ok は false です。
func notifyShape(id string) (shape string, ok bool) {
	switch {
	case id == failureJob || strings.HasPrefix(id, failureJob+"-"):
		return shapeFailure, true
	case id == detectionJob:
		return shapeDetection, true
	}
	return "", false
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

// jobIf は、job の `if:` の式を `${{ }}` を外して返します。`if:` が無ければ ok は false です。
func jobIf(job workflow.Job) (expr string, line int, ok bool) {
	for _, ln := range job.Lines {
		m := jobIfLine.FindStringSubmatch(ln.Text)
		if m == nil {
			continue
		}
		if w := wrappedExpr.FindStringSubmatch(m[1]); w != nil {
			return w[1], ln.Number, true
		}
		return m[1], ln.Number, true
	}
	return "", job.Number, false
}

// jobNeeds は、job の `needs:` が名指す job を返します。`needs: x` と `needs: [x, y]` を読みます。
func jobNeeds(job workflow.Job) []string {
	for _, ln := range job.Lines {
		m := needsLine.FindStringSubmatch(ln.Text)
		if m == nil {
			continue
		}
		var out []string
		for item := range strings.SplitSeq(strings.Trim(m[1], "[]"), ",") {
			if id := strings.Trim(strings.TrimSpace(item), `'"`); identifier.MatchString(id) {
				out = append(out, id)
			}
		}
		return out
	}
	return nil
}

// workflowCallOutputs は、workflow の本文から `workflow_call:` の `outputs:` の鍵を返します。
func workflowCallOutputs(source string) []string {
	lines := strings.Split(source, "\n")
	for i, ln := range lines {
		m := callKey.FindStringSubmatch(ln)
		if m == nil {
			continue
		}
		return outputsUnder(lines[i+1:], len(m[1]))
	}
	return nil
}

// outputsUnder は、桁 indent の鍵の下に続く行 lines から、`outputs:` の直下の鍵を返します。
func outputsUnder(lines []string, indent int) []string {
	outputsIndent, keyIndent := -1, -1
	var keys []string
	for _, ln := range lines {
		if blankOrComment.MatchString(ln) {
			continue
		}
		width := len(ln) - len(strings.TrimLeft(ln, " "))
		m := mappingKey.FindStringSubmatch(ln)
		switch {
		case width <= indent, outputsIndent >= 0 && width <= outputsIndent:
			return keys
		case outputsIndent < 0:
			if m != nil && m[2] == "outputs" {
				outputsIndent = width
			}
		case keyIndent < 0 || width == keyIndent:
			keyIndent = width
			if m != nil {
				keys = append(keys, m[2])
			}
		}
	}
	return keys
}

// statusOutputs は、呼んだ job（jobID）が uses で呼ぶ workflow の、`-status` で終わる outputs を返します。
// 呼んだ job が workflow を呼ばなければ空です。呼んだ先を読めなければエラーです。
func statusOutputs(dir string, jobs map[string]workflow.Job, jobID string) ([]string, error) {
	job, ok := jobs[jobID]
	if !ok {
		return nil, xerrors.Wrapf(errNeedsNotJob, "%s", jobID)
	}
	for _, ln := range job.Lines {
		m := jobUsesLine.FindStringSubmatch(ln.Text)
		if m == nil || !strings.HasPrefix(m[1], localWorkflowDir) {
			continue
		}
		path := filepath.Join(dir, strings.TrimPrefix(m[1], localWorkflowDir))
		raw, err := os.ReadFile(filepath.Clean(path))
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s が呼ぶ %s の読み取り", jobID, m[1])
		}
		var statuses []string
		for _, key := range workflowCallOutputs(string(raw)) {
			if strings.HasSuffix(key, statusSuffix) {
				statuses = append(statuses, key)
			}
		}
		sort.Strings(statuses)
		return statuses, nil
	}
	return nil, nil
}

// candidate は、形が許す項の集合の1つと、それが名指す status（無ければ空）です。
type candidate struct {
	terms  []string
	needs  string
	status string
}

// failureCandidates は、needs の job j の failure の通知が取りうる項の集合を返します。
// status を持つ workflow なら status ごとに1つ、持たなければ job の result を見る1つです。
func failureCandidates(j string, statuses []string) []candidate {
	if len(statuses) == 0 {
		return []candidate{{terms: []string{termAlways, termSchedule, fmt.Sprintf(failureOrCancel, needsRef(j, "result"))}, needs: j}}
	}
	out := make([]candidate, 0, len(statuses))
	for _, s := range statuses {
		r := fmt.Sprintf("needs.%[1]s.result == 'cancelled' && 'cancelled' || needs.%[1]s.outputs.%[2]s || needs.%[1]s.result", j, s)
		out = append(out, candidate{terms: []string{termAlways, termSchedule, fmt.Sprintf(failureOrCancel, r)}, needs: j, status: s})
	}
	return out
}

// detectionCandidates は、needs の job j の検出の通知が取りうる項の集合を返します。
// status を持つ workflow なら、取り消しでないことと、その status が success であることを足します。
func detectionCandidates(j string, statuses []string) []candidate {
	count := []string{needsRef(j, "outputs.count") + " != ''", needsRef(j, "outputs.count") + " != '0'"}
	if len(statuses) == 0 {
		return []candidate{{terms: append([]string{termSchedule}, count...), needs: j}}
	}
	out := make([]candidate, 0, len(statuses))
	for _, s := range statuses {
		terms := make([]string, 0, 4+len(count))
		terms = append(terms, termAlways, termSchedule, needsRef(j, "result")+" != 'cancelled'", needsRef(j, "outputs."+s)+" == 'success'")
		out = append(out, candidate{terms: append(terms, count...), needs: j, status: s})
	}
	return out
}

// needsRef は、needs の job j の field（`result`・`outputs.<名前>`）を指す式を返します。
func needsRef(j, field string) string {
	return "needs." + j + "." + field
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

// checkSchedule は、週次の走査の workflow 1本の通知の job の名前と `if:` を照らし、status ごとの覆いを数えます。
func checkSchedule(path string, split workflow.Split) scheduleCheck {
	dir := filepath.Dir(path)
	jobs := make(map[string]workflow.Job, len(split.Jobs))
	for _, job := range split.Jobs {
		jobs[job.ID] = job
	}

	var res scheduleCheck
	covered := map[string][]string{} // "<needs の job>\x00<status>" → それを見る failure の通知
	statusesOf := map[string][]string{}
	for _, job := range split.Jobs {
		if !callsNotify(job) {
			continue
		}
		res.checked++
		used, findings := checkNotifyJob(path, dir, job, jobs, statusesOf)
		res.findings = append(res.findings, findings...)
		for _, key := range used {
			covered[key] = append(covered[key], job.ID)
		}
	}
	res.findings = append(res.findings, coverageFindings(path, statusesOf, covered)...)
	return res
}

// checkNotifyJob は、通知の job 1つの名前と `if:` を照らし、合った failure の候補が名指す status の鍵を返します。
// statusesOf は needs の job ごとの status の outputs の覚えで、ここで埋めます。
func checkNotifyJob(path, dir string, job workflow.Job, jobs map[string]workflow.Job, statusesOf map[string][]string) ([]string, []lintreport.Finding) {
	shape, ok := notifyShape(job.ID)
	if !ok {
		return nil, []lintreport.Finding{{File: path, Line: job.Number, Message: fmt.Sprintf(
			"job %s は notify.yaml を呼びますが、名前が %s・%s-<検査>・%s のどれでもありません。どの起動条件で照らすかを決められません",
			job.ID, failureJob, failureJob, detectionJob)}}
	}
	terms, line, err := ifTerms(job)
	if err != nil {
		return nil, []lintreport.Finding{{File: path, Line: line, Message: fmt.Sprintf("job %s の if: を項に割れません: %v", job.ID, err)}}
	}
	candidates, err := jobCandidates(dir, shape, job, jobs, statusesOf)
	if err != nil {
		return nil, []lintreport.Finding{{File: path, Line: job.Number, Message: fmt.Sprintf("job %s: %v", job.ID, err)}}
	}
	for _, c := range candidates {
		if !sameSet(terms, c.terms) {
			continue
		}
		if shape == shapeFailure && c.status != "" {
			return []string{c.needs + "\x00" + c.status}, nil
		}
		return nil, nil
	}
	return nil, []lintreport.Finding{{File: path, Line: line, Message: mismatchMessage(job.ID, shape, terms, candidates)}}
}

// ifTerms は、job の `if:` の積の項を返します。`if:` が無ければ項は空です。
func ifTerms(job workflow.Job) ([]string, int, error) {
	expr, line, ok := jobIf(job)
	if !ok {
		return nil, line, nil
	}
	terms, err := splitAnd(expr)
	return terms, line, err
}

// jobCandidates は、job の needs ごとに、形 shape が許す項の集合を集めます。
func jobCandidates(dir, shape string, job workflow.Job, jobs map[string]workflow.Job, statusesOf map[string][]string) ([]candidate, error) {
	var out []candidate
	for _, j := range jobNeeds(job) {
		statuses, err := statusOutputs(dir, jobs, j)
		if err != nil {
			return nil, err
		}
		statusesOf[j] = statuses
		out = append(out, shapeCandidates(shape, j, statuses)...)
	}
	return out, nil
}

func shapeCandidates(shape, j string, statuses []string) []candidate {
	if shape == shapeFailure {
		return failureCandidates(j, statuses)
	}
	return detectionCandidates(j, statuses)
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

// coverageFindings は、呼んだ workflow の status ごとに、それを見る failure の通知がちょうど1つあるかを照らします。
func coverageFindings(path string, statusesOf, covered map[string][]string) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, j := range sortedJobKeys(statusesOf) {
		for _, s := range statusesOf[j] {
			switch by := covered[j+"\x00"+s]; len(by) {
			case 1:
			case 0:
				findings = append(findings, lintreport.Finding{File: path, Line: 1, Message: fmt.Sprintf(
					"%s が出す %s を見る failure の通知がありません。その検査だけが落ちた週に誰にも届きません", j, s)})
			default:
				findings = append(findings, lintreport.Finding{File: path, Line: 1, Message: fmt.Sprintf(
					"%s が出す %s を見る failure の通知が %d 件あります（%s）。1件にしてください", j, s, len(by), strings.Join(by, "・"))})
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
