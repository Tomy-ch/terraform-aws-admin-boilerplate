package main

import (
	"maps"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"terraform-aws-boilerplate/scripts/lib/harden"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/requiredchecks"
	"terraform-aws-boilerplate/scripts/lib/workflow"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// sandbox の apply の照合の job（ADR-0601 決定4。.github/workflows/README.md の「sandbox の apply の job」）の形。
const (
	reuseStepID = "reuse"
	// reuseRecord は、apply の step の名前に続ける、Pull Request の記録。照合（scripts/sandbox-reuse）が job の記録の
	// step の名前から読む。
	reuseRecord = " for pull request ${{ github.event.pull_request.number }} from ${{ github.head_ref }} to ${{ github.base_ref }} at " + sandboxHeadSHA
	// reuseDecision は、apply の job の if: が持つ、照合が apply を指示したことの項の形（id は照合の job）。
	reuseDecision = `needs\.%s\.outputs\.decision\s*==\s*'apply'`
)

var (
	errNeedsShape = xerrors.New("needs: を名前の並びとして読めません")
	// reuseMark は、照合の job を名指す run: の行。
	reuseMark = regexp.MustCompile(`\bmake ci-sandbox-reuse\b`)
	// reusePermissions は、照合の job の permissions。読み取りだけで、id-token を持たない。
	reusePermissions = []string{"actions: read", "contents: read", "deployments: read", "pull-requests: read"}
	// reuseEnv は、照合の step の env:。
	reuseEnv = []string{"GH_TOKEN: ${{ github.token }}", "HEAD_SHA: " + sandboxHeadSHA}
	// reuseBody は、照合の step の run: の本文。
	reuseBody = []string{"make ci-sandbox-reuse RUNNER_MODE=host"}
	// reuseOutput は、照合の job の outputs の1行。値は照合の step の同じ名前の出力である。
	reuseOutput = regexp.MustCompile(`^ {6}([a-z][a-z0-9-]*):[ \t]*\$\{\{ steps\.reuse\.outputs\.([a-z][a-z0-9-]*) \}\}[ \t]*$`)
	// reuseOutputs は、照合の job の outputs に要る出力。apply の job が decision を、判定（scripts/ci-gate の sandbox）が
	// decision と成功元の値を読む。
	reuseOutputs = []string{"decision", "source-run", "source-attempt", "source-sha", "source-pr"}
	setupGoUses  = regexp.MustCompile(`(?i)^ {6}(?:- | {2})uses:[ \t]*["']?actions/setup-go@`)
	// checkoutWith と setupGoWith は、照合の job の checkout と setup-go の with: に置ける key。token などの資格情報を
	// action に渡させない。checkout の persist-credentials は false に限る。
	checkoutWith = []string{"ref", "fetch-depth", "persist-credentials"}
	setupGoWith  = []string{"go-version-file", "cache", "cache-dependency-path"}
)

// runsReuse は、job が照合の job（make ci-sandbox-reuse を走らせる job）かを返します。
func runsReuse(job workflow.Job) bool {
	return slices.ContainsFunc(job.Lines, func(l workflow.Line) bool { return reuseMark.MatchString(l.Text) })
}

// requiresTerm は、if: の式が && で結んだ項の1つとして、そのまま pattern の項を持つかを返します。
func requiresTerm(cond, pattern string) bool {
	cond = strings.TrimSpace(strings.TrimLeft(cond, ">|-+ "))
	cond = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(cond, "${{"), "}}"))
	term := regexp.MustCompile(`^` + pattern + `$`)
	return slices.ContainsFunc(strings.Split(cond, "&&"), func(t string) bool { return term.MatchString(strings.TrimSpace(t)) })
}

// checkSandboxReuse は、sandbox の apply の job が、同じ workflow の照合の job をちょうど1つ needs に持ち、if: で照合の
// 成功と apply の指示を要求し、apply の step の名前に Pull Request の記録を持つことと、照合の job の形を検査します
// （ADR-0601 決定4）。照合の job は資格情報を持たず、拒否の step の後に base の commit の照合器を走らせる。
func checkSandboxReuse(job workflow.Job, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var reuses []workflow.Job
	for _, n := range needs(job) {
		if i := slices.IndexFunc(w.jobs, func(j workflow.Job) bool { return j.ID == n }); i >= 0 && runsReuse(w.jobs[i]) {
			reuses = append(reuses, w.jobs[i])
		}
	}
	if len(reuses) != 1 {
		return []lintreport.Finding{finding(job.Number, "sandbox の apply の job の needs に、make ci-sandbox-reuse を走らせる照合の job をちょうど1つ置いてください（%d 件）。照合を経ずに同じ commit を当て直します", len(reuses))}
	}
	reuse := reuses[0]
	var findings []lintreport.Finding
	if cond, at, ok := ifCondition(job); !ok || !requiresSuccess(cond, reuse.ID) || !requiresTerm(cond, strings.ReplaceAll(reuseDecision, "%s", regexp.QuoteMeta(reuse.ID))) {
		if !ok {
			at = job.Number
		}
		findings = append(findings, finding(at, "sandbox の apply の job の if: に needs.%[1]s.result == 'success' と needs.%[1]s.outputs.decision == 'apply' を含めてください。照合が apply を指示した run だけが当てます", reuse.ID))
	}
	findings = append(findings, checkRecordName(job, finding)...)
	return append(findings, checkReuseJob(reuse, job, w, finding)...)
}

// checkRecordName は、apply の step（make ci-apply-<env>-<root> を走らせる step）の名前が、Apply the <root> root の後に
// Pull Request の記録（[reuseRecord]）を続けたものであることを検査します。
func checkRecordName(job workflow.Job, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	rootName := "workload"
	if strings.HasSuffix(entryRoot(job, ciApply), "-identity") {
		rootName = "identity"
	}
	want := "Apply the " + rootName + " root" + reuseRecord
	for _, step := range workflow.SplitSteps(job) {
		runs, ok := stepRunLine(step)
		if !ok || !ciEntry.MatchString(runs.Text) {
			continue
		}
		read, err := readStep(step)
		if err != nil {
			return []lintreport.Finding{finding(step.Number, "apply の step を YAML として読めません（%v）", err)}
		}
		names := read.values("name")
		if len(names) != 1 || names[0].Kind != yaml.ScalarNode || names[0].Value != want {
			return []lintreport.Finding{finding(step.Number, "apply の step の名前を `%s` にしてください。照合は job の記録の step の名前から Pull Request を読みます", want)}
		}
		return nil
	}
	return []lintreport.Finding{finding(job.Number, "apply の step（make ci-apply-*）がありません")}
}

// checkReuseJob は、照合の job の形を検査します。permissions は読み取りだけ（[reusePermissions]）で、environment と
// skip・失敗の無視を持たず、needs は apply の job の前提の検査の job のうち出所の検査の job（make deploy-source-check）
// だけである（ADR-0601 決定4 が照合の前に求めるのは出所の検査。木の検査の成功は、apply の job が求め、省く run では照合が
// 成功元の attempt に求める）。step は、egress が生成した
// bullfrog の三つ組、拒否の2つ、base の commit の checkout、setup-go、go-modules と同じ download、照合の step だけを
// 置ける。拒否の step は照合の step より前に在る。
func checkReuseJob(reuse, apply workflow.Job, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	values, at, ok := permissionsBlock(reuse.Lines, "    ")
	got := slices.Clone(values)
	slices.Sort(got)
	if !ok || !slices.Equal(got, reusePermissions) {
		if !ok {
			at = reuse.Number
		}
		findings = append(findings, finding(at, "照合の job %s の permissions は %s だけにしてください。照合は Actions・deployment・Pull Request の記録を読むだけで、資格情報を取りません", reuse.ID, strings.Join(reusePermissions, "・")))
	}
	for _, key := range []string{"environment", "if", "continue-on-error", "container", "services", "defaults", "env", "concurrency", "strategy"} {
		if _, l, ok := jobKey(reuse, key); ok {
			findings = append(findings, finding(l, "照合の job %s に %s: を置かないでください", reuse.ID, key))
		}
	}
	for _, j := range []workflow.Job{apply, reuse} {
		if got, err := yamlNeeds(j); err != nil || !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(needs(j)))) {
			findings = append(findings, finding(j.Number, "job %s の needs: を、1行の値・フローの並び・1行に1つのブロックの並びのどれかで書いてください。読めない書き方の前提は、照合器と判定器の宣言との照合から漏れます", j.ID))
		}
	}
	var gates, sources []string
	for _, n := range needs(apply) {
		i := slices.IndexFunc(w.jobs, func(j workflow.Job) bool { return j.ID == n })
		if i < 0 || runsReuse(w.jobs[i]) || upstreamApply(apply, w.jobs[i]) {
			continue
		}
		gates = append(gates, n)
		if runsGate(w.jobs[i], sourceGate) {
			sources = append(sources, n)
		}
		for _, key := range []string{"name", "strategy"} {
			if _, l, ok := jobKey(w.jobs[i], key); ok {
				findings = append(findings, finding(l, "前提の検査の job %s に %s: を置かないでください。照合器は成功元の attempt の job を id と同じ表示の名前で探します", n, key))
			}
		}
	}
	// 省く run の木の検査は、照合器が成功元の attempt でこの宣言の job に求める。apply の前提とずれると、照合器が見ない
	// 検査を省く run が素通りする。
	if got, want := slices.Sorted(slices.Values(gates)), slices.Sorted(slices.Values(requiredchecks.SandboxGateJobs)); !slices.Equal(got, want) {
		findings = append(findings, finding(apply.Number, "apply の job %s の前提の検査の job（%s）を、照合器と判定器の宣言（%s）と同じにしてください", apply.ID, strings.Join(got, ", "), strings.Join(want, ", ")))
	}
	if got, want := slices.Sorted(slices.Values(needs(reuse))), slices.Sorted(slices.Values(sources)); len(want) == 0 || !slices.Equal(got, want) {
		findings = append(findings, finding(reuse.Number, "照合の job %s の needs は、apply の job の前提の検査の job のうち出所の検査の job（%s）だけにしてください。出所の検査を経ずに照合するか、木の検査を照合の前に待ちます", reuse.ID, strings.Join(want, ", ")))
	}
	findings = append(findings, checkoutAt(reuse, sandboxBaseSHA, finding)...)
	findings = append(findings, checkReuseSteps(reuse, w, finding)...)
	return append(findings, checkReuseOutputs(reuse, finding)...)
}

// checkReuseSteps は、照合の job の step の並びと、照合の step の中身を検査します。
func checkReuseSteps(reuse workflow.Job, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	generated := maps.Clone(harden.GeneratedLines(reuse))
	if generated == nil {
		generated = map[int]bool{}
	}
	var reuseStep *workflow.Step
	for _, step := range workflow.SplitSteps(reuse) {
		if hasStepID(step, reuseStepID) {
			if reuseStep != nil {
				findings = append(findings, finding(step.Number, "照合の job %s の照合の step（id: %s）を1つにしてください", reuse.ID, reuseStepID))
			}
			s := step
			reuseStep = &s
		}
	}
	if reuseStep == nil {
		return append(findings, finding(reuse.Number, "照合の job %s に、id: %s で make ci-sandbox-reuse を走らせる step を置いてください", reuse.ID, reuseStepID))
	}
	runs, _ := stepRunLine(*reuseStep)
	findings = append(findings, checkRefusal(reuse, runs, refuseUntrusted, finding)...)
	findings = append(findings, checkRefusal(reuse, runs, refuseStale, finding)...)
	findings = append(findings, checkSandboxRefusal(reuse, finding)...)
	// 拒否の2つの step の後ろに、bullfrog の三つ組のほかの step を置く。拒否より前の action は、拒むべき run でも走る。
	lastRefusal := 0
	for _, step := range workflow.SplitSteps(reuse) {
		if hasStepID(step, refuseUntrusted) || hasStepID(step, refuseStale) {
			lastRefusal = max(lastRefusal, step.Number)
		}
	}
	for _, step := range workflow.SplitSteps(reuse) {
		r, hasRun := stepRunLine(step)
		harden := (hasRun && generated[r.Number]) || (!hasRun && slices.ContainsFunc(step.Lines, func(l workflow.Line) bool { return generated[l.Number] }))
		refusal := hasStepID(step, refuseUntrusted) || hasStepID(step, refuseStale)
		if !harden && !refusal && step.Number < lastRefusal {
			findings = append(findings, finding(step.Number, "照合の job %s の step を、拒否の2つの step の後ろに置いてください。拒否より前の step は、拒むべき run でも走ります", reuse.ID))
		}
		switch {
		case step.Number == reuseStep.Number:
			findings = append(findings, checkReuseStep(step, reuse.ID, finding)...)
		case refusal, harden:
		case w.envs.download.MatchStep(step):
		case slices.ContainsFunc(step.Lines, func(l workflow.Line) bool { return checkoutUses.MatchString(l.Text) }):
			findings = append(findings, checkActionWith(step, reuse.ID, "actions/checkout", checkoutWith, finding)...)
		case slices.ContainsFunc(step.Lines, func(l workflow.Line) bool { return setupGoUses.MatchString(l.Text) }):
			findings = append(findings, checkActionWith(step, reuse.ID, "actions/setup-go", setupGoWith, finding)...)
		default:
			findings = append(findings, finding(step.Number, "照合の job %s に置ける step は、bullfrog の三つ組・拒否の2つ・checkout・setup-go・Go のモジュールの download・照合の step だけです。ほかの step は照合の入力と環境を替えます", reuse.ID))
		}
	}
	return findings
}

// checkActionWith は、照合の job の action の step が、uses: と with: と name: だけを持ち、with: の key が allowed だけで、
// checkout の persist-credentials が false であることを、YAML の構造で検査します。
func checkActionWith(step workflow.Step, jobID, action string, allowed []string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	read, err := readStep(step)
	if err != nil {
		return []lintreport.Finding{finding(step.Number, "照合の job %s の %s の step を YAML として読めません（%v）", jobID, action, err)}
	}
	var findings []lintreport.Finding
	for i := 0; i+1 < len(read.mapping.Content); i += 2 {
		if k := read.mapping.Content[i]; k.Kind != yaml.ScalarNode || !slices.Contains([]string{"name", "uses", "with"}, k.Value) {
			findings = append(findings, finding(read.line(k), "照合の job %s の %s の step に置けるキーは name・uses・with だけです（%s）", jobID, action, k.Value))
		}
	}
	persisted, ref := false, false
	for _, with := range read.values("with") {
		if with.Kind != yaml.MappingNode {
			findings = append(findings, finding(read.line(with), "照合の job %s の %s の with: を読めません", jobID, action))
			continue
		}
		for i := 0; i+1 < len(with.Content); i += 2 {
			k, v := with.Content[i], with.Content[i+1]
			switch {
			case k.Kind != yaml.ScalarNode || !slices.Contains(allowed, k.Value):
				findings = append(findings, finding(read.line(k), "照合の job %s の %s の with: に置ける key は %s だけです（%s）。資格情報を action に渡させません", jobID, action, strings.Join(allowed, "・"), k.Value))
			case k.Value == "persist-credentials":
				persisted = v.Kind == yaml.ScalarNode && v.Value == "false"
				if !persisted {
					findings = append(findings, finding(read.line(k), "照合の job %s の actions/checkout の persist-credentials は false にしてください", jobID))
				}
			case k.Value == "ref":
				ref = true
				if v.Kind != yaml.ScalarNode || v.Value != sandboxBaseSHA {
					findings = append(findings, finding(read.line(k), "照合の job %s の actions/checkout の ref は %s にしてください。照合器は base の commit のものを使います", jobID, sandboxBaseSHA))
				}
			case v.Kind != yaml.ScalarNode || strings.Contains(v.Value, "${{"):
				findings = append(findings, finding(read.line(k), "照合の job %s の %s の with: の %s に式を置かないでください。secret などの資格情報を action に渡させません", jobID, action, k.Value))
			}
		}
	}
	if action == "actions/checkout" && !persisted {
		findings = append(findings, finding(step.Number, "照合の job %s の actions/checkout に persist-credentials: false を置いてください。token を作業ツリーに残しません", jobID))
	}
	if action == "actions/checkout" && !ref {
		findings = append(findings, finding(step.Number, "照合の job %s の actions/checkout の with: に ref: %s を置いてください。照合器は base の commit のものを使います", jobID, sandboxBaseSHA))
	}
	return findings
}

// checkReuseStep は、照合の step のキーと env: と run: の本文が決まった形であることを、YAML の構造で検査します。
func checkReuseStep(step workflow.Step, jobID string, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	read, err := readStep(step)
	if err != nil {
		return []lintreport.Finding{finding(step.Number, "照合の job %s の照合の step を YAML として読めません（%v）", jobID, err)}
	}
	var findings []lintreport.Finding
	for i := 0; i+1 < len(read.mapping.Content); i += 2 {
		if k := read.mapping.Content[i]; k.Kind != yaml.ScalarNode || !slices.Contains(refusalKeys, k.Value) {
			findings = append(findings, finding(read.line(k), "照合の step に置けるキーは %s だけです（%s）。ほかのキーは照合を skip するか失敗を無視させます", strings.Join(refusalKeys, "・"), k.Value))
		}
	}
	var env []string
	if envs := read.values("env"); len(envs) == 1 && envs[0].Kind == yaml.MappingNode {
		for i := 0; i+1 < len(envs[0].Content); i += 2 {
			env = append(env, envs[0].Content[i].Value+": "+envs[0].Content[i+1].Value)
		}
	}
	if !slices.Equal(slices.Sorted(slices.Values(env)), reuseEnv) {
		findings = append(findings, finding(step.Number, "照合の step の env: は `%s` だけにしてください", strings.Join(reuseEnv, "`・`")))
	}
	_, body := runBody(step, reuseStepID, finding)
	var got []string
	for _, l := range body {
		got = append(got, strings.TrimSpace(l.Text))
	}
	want := make([]string, 0, len(reuseBody))
	for _, l := range reuseBody {
		want = append(want, strings.TrimSpace(l))
	}
	if !slices.Equal(got, want) {
		findings = append(findings, finding(step.Number, "照合の step の run: は make ci-sandbox-reuse RUNNER_MODE=host の1行だけにしてください"))
	}
	return findings
}

// checkReuseOutputs は、照合の job の outputs が照合の step の同じ名前の出力だけを持ち、[reuseOutputs] をすべて持つことを
// 検査します。
func checkReuseOutputs(reuse workflow.Job, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	in := false
	seen := map[string]bool{}
	var findings []lintreport.Finding
	for _, l := range reuse.Lines {
		switch {
		case l.Text == "    outputs:":
			in = true
			continue
		case in && !strings.HasPrefix(l.Text, "      "):
			in = false
		}
		if !in || strings.TrimSpace(l.Text) == "" {
			continue
		}
		m := reuseOutput.FindStringSubmatch(l.Text)
		if m == nil || m[1] != m[2] {
			findings = append(findings, finding(l.Number, "照合の job %s の outputs は、照合の step（id: %s）の同じ名前の出力だけにしてください", reuse.ID, reuseStepID))
			continue
		}
		seen[m[1]] = true
	}
	for _, name := range reuseOutputs {
		if !seen[name] {
			reader := "判定"
			if name == "decision" {
				reader = "apply の job と判定"
			}
			findings = append(findings, finding(reuse.Number, "照合の job %s の outputs に %s: ${{ steps.reuse.outputs.%s }} を置いてください。%sがそれを読みます", reuse.ID, name, name, reader))
		}
	}
	return findings
}

// yamlNeeds は、job の本体の行を YAML として読み、needs: の名前を返します。needs が無ければ空。名前の文字列でない要素や、
// 本体を1つの mapping として読めない形はエラーにする。
func yamlNeeds(job workflow.Job) ([]string, error) {
	texts := make([]string, 0, len(job.Lines))
	for _, l := range job.Lines {
		texts = append(texts, l.Text)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(texts, "\n")), &doc); err != nil {
		return nil, xerrors.Wrap(err, "YAML")
	}
	// job の行は、id の行を除いた本体（mapping）である。
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errNeedsShape
	}
	body := doc.Content[0]
	for i := 0; i+1 < len(body.Content); i += 2 {
		if body.Content[i].Value != "needs" {
			continue
		}
		v := body.Content[i+1]
		switch v.Kind {
		case yaml.ScalarNode:
			return []string{v.Value}, nil
		case yaml.SequenceNode:
			out := make([]string, 0, len(v.Content))
			for _, item := range v.Content {
				if item.Kind != yaml.ScalarNode {
					return nil, errNeedsShape
				}
				out = append(out, item.Value)
			}
			return out, nil
		default:
			return nil, errNeedsShape
		}
	}
	return nil, nil
}
