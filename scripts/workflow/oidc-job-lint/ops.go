package main

import (
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/cientry"
	"scripts/lib/harden"
	"scripts/lib/lintreport"
	"scripts/lib/workflow"
)

// ops-migrate の job（ADR-0606 決定12。.github/workflows/README.md の「ops-migrate の job」）の形。
//
// 資格情報は ops-migrate が実行 ID を session 名にして引き受けるので、ops の job は ci-aws-credentials を使わず、
// `make ci-ops<mode>-<env>` の入口をちょうど1回走らせる。environment は入口の種別の role の `<env>-<role>` で、
// 承認者を持つ env では、approve の行の再確認を資格情報を持たない `<env>-ops-approve` の job が受ける。
const (
	// opsApproveSuffix は、approve の行の再確認を受ける environment の接尾辞。role を持たないので登録簿の role にない。
	opsApproveSuffix = "-ops-approve"
	// opsActionsRead は、apply の job だけが置ける permissions。自分の run と再確認の run の題と承認を読む。
	opsActionsRead = "actions: read"
)

var opsKinds = []string{cientry.OpsPlan, cientry.OpsApply, cientry.OpsVerify}

// opsEnvKeys は、ops の入口の step が env: に置ける名前。入口（ci.mk の CI_OPS*）が読む値に限る。
var opsEnvKeys = map[string][]string{
	cientry.OpsPlan:   {"CI_ACCOUNT_ID", "CI_OPS_PARTITION", "CI_OPS_REGION", "CI_OPS_EXECUTION_ID", "CI_OPS_LEDGER_BUCKET", "CI_OPS_REGIONS", "CI_OPS_MIGRATION"},
	cientry.OpsApply:  {"CI_ACCOUNT_ID", "CI_OPS_PARTITION", "CI_OPS_REGION", "CI_OPS_EXECUTION_ID", "CI_OPS_LEDGER_BUCKET", "CI_OPS_MANIFEST_KEY", "CI_OPS_DIGEST", "CI_OPS_VERSION_ID", "CI_OPS_APPROVE_RUN_ID", "GITHUB_TOKEN"},
	cientry.OpsVerify: {"CI_ACCOUNT_ID", "CI_OPS_PARTITION", "CI_OPS_REGION", "CI_OPS_EXECUTION_ID", "CI_OPS_LEDGER_BUCKET", "CI_OPS_MANIFEST_KEY", "CI_OPS_LEDGER_KEY_ARN"},
}

var opsWorkflowFile = regexp.MustCompile(`^ops-migrate-(` + envWord + `)\.ya?ml$`)

var opsEntry = func() *regexp.Regexp {
	names := make([]string, len(opsKinds))
	for i, k := range opsKinds {
		names[i] = regexp.QuoteMeta(k)
	}
	return regexp.MustCompile(`\bci-(` + strings.Join(names, "|") + `)-`)
}()

func opsKindOf(job workflow.Job) string {
	for _, l := range job.Lines {
		if !entryLine(l.Text) {
			continue
		}
		if m := opsEntry.FindStringSubmatch(l.Text); m != nil {
			return m[1]
		}
	}
	return ""
}

func opsApproveEnv(name string) (string, bool) {
	env, ok := strings.CutSuffix(name, opsApproveSuffix)
	return env, ok && env != ""
}

func checkOpsJob(file string, job workflow.Job, permissions []string, kind string, w workflowInfo) []lintreport.Finding {
	finding := func(line int, format string, args ...any) lintreport.Finding {
		return lintreport.Finding{File: file, Line: line, Message: fmt.Sprintf("job %s: ", job.ID) + fmt.Sprintf(format, args...)}
	}
	var findings []lintreport.Finding
	for _, v := range permissions {
		if v != contentsRead && !idToken.MatchString(v) && (v != opsActionsRead || kind != cientry.OpsApply) {
			findings = append(findings, finding(job.Number, "ops の job の permissions は contents: read と id-token: write だけにしてください。actions: read は apply の job だけが置けます（%s）", v))
		}
	}
	k := kindOf[kind]
	if keys := triggerNames(w.on); !eventsAllowed(keys, k) {
		findings = append(findings, finding(w.onLine, "ops の job を持つ workflow の起動は workflow_dispatch だけにしてください（%s）", strings.Join(keys, ", ")))
	}
	entries := kindEntries(job, kind)
	if len(entries) != 1 {
		return append(findings, finding(job.Number, "ops の job は make ci-%s-<env> を1回だけ走らせてください（%d 回）", kind, len(entries)))
	}
	entry := entries[0]
	env := entryRuns[kind].FindStringSubmatch(entry.Text)[1]
	findings = append(findings, checkOpsEnvironment(job, env+"-"+k.EnvRole, w.envs, finding)...)
	findings = append(findings, checkOpsLines(job, kind, entry, finding)...)
	findings = append(findings, checkOpsHidden(job, kind, entry, w, finding)...)
	findings = append(findings, checkSteps(job, entry, finding)...)
	return append(findings, checkDetection(job, w.jobs, "", w.envs.download, finding)...)
}

// checkOpsEnvironment は、job の environment が字面で want に一致し、宣言に在ることを検査します。role の信頼条件は
// environment の名前で job を限る（ADR-0602 決定14）。
func checkOpsEnvironment(job workflow.Job, want string, envs environments, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	env, at := environment(job)
	switch {
	case env == "":
		return []lintreport.Finding{finding(job.Number, "environment を字面で %s と宣言してください。role の信頼条件は environment の名前で job を限ります（ADR-0602 決定14）", want)}
	case env != want:
		return []lintreport.Finding{finding(at, "environment %s が、入口の role の %s と一致しません", env, want)}
	case !slices.Contains(envs.names, env):
		return []lintreport.Finding{finding(at, "environment %s が environments.json にありません", env)}
	}
	return nil
}

// checkOpsLines は、job が ops の入口のほかに CI の入口・資格情報の入口・拒否の確認・terraform を走らせないことを
// 検査します。資格情報は ops-migrate が実行 ID を session 名にして引き受ける（ADR-0606 決定12）。
func checkOpsLines(job workflow.Job, kind string, entry workflow.Line, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, l := range job.Lines {
		if commentLine.MatchString(l.Text) || nameLine.MatchString(l.Text) || l.Number == entry.Number {
			continue
		}
		switch {
		case credentials.MatchString(l.Text) || deniedLine.MatchString(l.Text):
			findings = append(findings, finding(l.Number, "ops の job で make ci-aws-credentials と make ci-assume-denied を使わないでください。role は ops-migrate が実行 ID を session 名にして引き受けます"))
		case entryLine(l.Text):
			findings = append(findings, finding(l.Number, "ops の job は make ci-%s-<env> のほかに CI の入口を走らせないでください", kind))
		case runsTerraform.MatchString(l.Text):
			findings = append(findings, finding(l.Number, "ops の job で terraform を走らせないでください"))
		}
	}
	return findings
}

func checkOpsHidden(job workflow.Job, kind string, entry workflow.Line, w workflowInfo, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	findings := makeOverrideFindings(append(slices.Clone(w.preamble), job.Lines...),
		"MAKEFLAGS と MAKEFILES を渡さないでください。-n や -i、先に読む makefile は何も実行せずに成功させます",
		"PATH を替えないでください。make と ops-migrate を別のものに差し替えます", finding)
	findings = append(findings, preambleDefaultsFindings(w.preamble, "ops の job を持つ workflow に defaults: と env: を置かないでください。run: の shell・場所・道具を替えます", finding)...)
	findings = append(findings, forbiddenJobKeys(job, "ops の job に %s: を置かないでください", finding)...)
	generated := harden.GeneratedLines(job)
	for _, step := range workflow.SplitSteps(job) {
		findings = append(findings, opsStepFindings(step, kind, entry, generated, finding)...)
	}
	return findings
}

// opsStepFindings は、ops の job の step の違反を返します。run: を持たない step は env: に名前を置けず、run: を持つ step は
// egress が生成したもの（generated）のほかは入口 entry の step に限り、その env: は opsEnvKeys の名前に限り、
// if:・continue-on-error:・shell:・working-directory: を持たない。
func opsStepFindings(step workflow.Step, kind string, entry workflow.Line, generated map[int]bool, finding func(int, string, ...any) lintreport.Finding) []lintreport.Finding {
	runs, ok := stepRunLine(step)
	if !ok {
		return stepEnvFindings(step, nil, finding)
	}
	if generated[runs.Number] {
		return nil
	}
	if runs.Number != entry.Number {
		return []lintreport.Finding{finding(runs.Number, "ops の job の run: は make ci-%s-<env> だけにしてください。ほかの run: は後続の step の PATH と環境を替えるか、資格情報を読みます", kind)}
	}
	findings := stepEnvFindings(step, opsEnvKeys[kind], finding)
	for _, l := range step.Lines {
		if skipsOrRelocates(l.Text) {
			findings = append(findings, finding(l.Number, "ops の入口の step に if:・continue-on-error:・shell:・working-directory: を置かないでください。skip も失敗も成功として報告され、別の Makefile を走らせます"))
		}
	}
	return findings
}

// checkOpsApprove は、approve の行の再確認の environment（`<env>-ops-approve`）を使う job を検査します。再確認は承認だけを
// 受け、資格情報を持たず、CI の入口を走らせない。apply は、この job の run の題と承認を照らす（ADR-0606 決定12）。
func checkOpsApprove(file string, job workflow.Job, envs environments, w workflowInfo) []lintreport.Finding {
	finding := func(line int, format string, args ...any) lintreport.Finding {
		return lintreport.Finding{File: file, Line: line, Message: fmt.Sprintf("job %s: ", job.ID) + fmt.Sprintf(format, args...)}
	}
	env, at := environment(job)
	var findings []lintreport.Finding
	if hasTokenLine(job) {
		findings = append(findings, finding(at, "environment %s の job に id-token を置かないでください。approve の行の再確認は資格情報を持ちません", env))
	}
	switch values, pat, ok := permissionsBlock(job.Lines, "    "); {
	case !ok || unreadable(values) || !slices.Contains(values, contentsRead):
		findings = append(findings, finding(job.Number, "environment %s の job の permissions を contents: read の1行で書いてください。workflow の permissions を引き継がせません", env))
	default:
		for _, v := range values {
			if v != contentsRead && !idToken.MatchString(v) {
				findings = append(findings, finding(pat, "environment %s の job の permissions は contents: read だけにしてください（%s）", env, v))
			}
		}
	}
	if jobEntryLines(job) > 0 {
		findings = append(findings, finding(at, "environment %s の job で CI の入口を走らせないでください", env))
	}
	if keys := triggerNames(w.on); !slices.Equal(keys, []string{cientry.EventWorkflowDispatch}) {
		findings = append(findings, finding(w.onLine, "ops の job を持つ workflow の起動は workflow_dispatch だけにしてください（%s）", strings.Join(keys, ", ")))
	}
	if !slices.Contains(envs.names, env) {
		findings = append(findings, finding(at, "environment %s が environments.json にありません", env))
	}
	return findings
}

var opsRoleNames = map[string]string{cientry.OpsPlan: "plan", cientry.OpsApply: "apply", cientry.OpsVerify: "verify", opsApproveSuffix: "approve"}

// checkOpsWorkflow は、ops の job を持つ workflow が、1つの env の ops の入口と再確認だけを持ち、役割の job の数が
// その env の承認の形に合う（[checkOpsRoleCounts]）ことを検査します。別の env や別の種別の入口を混ぜると、
// environment の承認者と起動の制限が workflow ごとに決まらなくなる。
// ファイルの名前が `ops-migrate-<env>.yaml` の workflow と、ops の job か ops の environment を使う job を1つでも持つ
// workflow を、ops の workflow とする。前者は役割の job がすべて消えても ops の workflow のままで、入口と再確認の env は
// ファイルの名前の env に限る。
func checkOpsWorkflow(file string, jobs []workflow.Job) []lintreport.Finding {
	fileEnv := ""
	if m := opsWorkflowFile.FindStringSubmatch(filepath.Base(file)); m != nil {
		fileEnv = m[1]
	}
	envs, roles, found := collectOps(jobs)
	if fileEnv == "" && !found {
		return nil
	}
	findings := checkOpsRoleCounts(file, workflowEnv(fileEnv, envs), roles)
	findings = append(findings, otherEntryFindings(file, jobs)...)
	findings = append(findings, otherEnvFindings(file, fileEnv, envs)...)
	return append(findings, mixedEnvFindings(file, envs)...)
}

// collectOps は、jobs の ops の入口と再確認の env ごとの行（入口はその行、再確認は job の行）と、役割（ops の種別と
// opsApproveSuffix）ごとの job の数と、ops の job か ops の environment を使う job が1つでも在るかを返します。
func collectOps(jobs []workflow.Job) (map[string]int, map[string]int, bool) {
	envs := map[string]int{}
	roles := map[string]int{}
	ops := false
	for _, job := range jobs {
		if kind := opsKindOf(job); kind != "" {
			ops = true
			roles[kind]++
			for _, l := range kindEntries(job, kind) {
				envs[entryRuns[kind].FindStringSubmatch(l.Text)[1]] = l.Number
			}
		}
		if opsEnvironmentJob(job, envs, roles) {
			ops = true
		}
	}
	return envs, roles, ops
}

// opsEnvironmentJob は、job の字面の environment が ops の environment（再確認の `<env>-ops-approve` か ops の role の
// `<env>-<role>`）かを返します。再確認の environment なら、その env を envs へ、job の数を roles へ足す。
func opsEnvironmentJob(job workflow.Job, envs, roles map[string]int) bool {
	name, _ := environment(job)
	if name == "" {
		return false
	}
	ops := false
	if env, ok := opsApproveEnv(name); ok {
		ops = true
		roles[opsApproveSuffix]++
		envs[env] = job.Number
	}
	if _, role, ok := cientry.SplitEnvironment(name); ok && slices.Contains(cientry.OpsRoles(), role) {
		ops = true
	}
	return ops
}

// otherEntryFindings は、ops の workflow の jobs の、ops の種別でない CI の入口の行ごとの違反を返します。
func otherEntryFindings(file string, jobs []workflow.Job) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, job := range jobs {
		for _, l := range job.Lines {
			if entryLine(l.Text) && !opsEntry.MatchString(l.Text) {
				findings = append(findings, lintreport.Finding{File: file, Line: l.Number, Message: fmt.Sprintf("job %s: ops の job を持つ workflow に、ほかの種別の CI の入口を置かないでください", job.ID)})
			}
		}
	}
	return findings
}

// otherEnvFindings は、ファイルの名前の env fileEnv が在り、入口と再確認の env（envs）にそれと違う env が在れば、その
// 違反を返します。
func otherEnvFindings(file, fileEnv string, envs map[string]int) []lintreport.Finding {
	if fileEnv == "" {
		return nil
	}
	var other []string
	for e := range envs {
		if e != fileEnv {
			other = append(other, e)
		}
	}
	if len(other) == 0 {
		return nil
	}
	slices.Sort(other)
	return []lintreport.Finding{{File: file, Line: 1, Message: fmt.Sprintf("%s は env %s の入口と再確認だけを持ってください（%s）", filepath.Base(file), fileEnv, strings.Join(other, ", "))}}
}

// mixedEnvFindings は、入口と再確認の env（envs）が2つ以上なら、その違反を返します。
func mixedEnvFindings(file string, envs map[string]int) []lintreport.Finding {
	if len(envs) <= 1 {
		return nil
	}
	names := slices.Sorted(maps.Keys(envs))
	return []lintreport.Finding{{File: file, Line: 1, Message: fmt.Sprintf("ops の job を持つ workflow は1つの env の入口と再確認だけを持ってください（%s）", strings.Join(names, ", "))}}
}

// workflowEnv は、ops の workflow の env を返します。ファイルの名前の env が在ればそれを、無ければ入口と再確認の env が
// 1つに決まるときだけそれを返す。
func workflowEnv(fileEnv string, envs map[string]int) string {
	if fileEnv != "" {
		return fileEnv
	}
	if len(envs) == 1 {
		for e := range envs {
			return e
		}
	}
	return ""
}

// checkOpsRoleCounts は、ops の workflow が plan・apply・verify の job をちょうど1つずつ持ち、approve の job を、
// 承認者を持つ env では1つ、デプロイブランチの merge を承認とする env（[cientry.OpsMergeApproved]）では持たないことを
// 検査します（ADR-0606 決定12）。役割の欠けた workflow は、その mode を黙って何もせずに通す。env が決まらない
// workflow は、承認者を持つ env の形で数える。
func checkOpsRoleCounts(file, env string, roles map[string]int) []lintreport.Finding {
	var findings []lintreport.Finding
	merge := env != "" && cientry.OpsMergeApproved(env)
	for _, key := range []string{cientry.OpsPlan, opsApproveSuffix, cientry.OpsApply, cientry.OpsVerify} {
		want := 1
		if key == opsApproveSuffix && merge {
			want = 0
		}
		n := roles[key]
		switch {
		case n == want:
		case merge:
			findings = append(findings, lintreport.Finding{File: file, Line: 1, Message: fmt.Sprintf("env %s の ops の workflow は plan・apply・verify の job をちょうど1つずつ持ち、approve の job を持たないでください。env %s はデプロイブランチの merge を承認とします（%s の job が %d 件）", env, env, opsRoleNames[key], n)})
		default:
			findings = append(findings, lintreport.Finding{File: file, Line: 1, Message: fmt.Sprintf("ops の workflow は plan・approve・apply・verify の job をちょうど1つずつ持ってください（%s の job が %d 件）", opsRoleNames[key], n)})
		}
	}
	return findings
}

// checkDeclaredEnvironment は、資格情報を取らない job の environment が、字面で宣言に在ることを検査します。宣言に無い
// environment は、最初の起動で保護の無いまま作られる。
func checkDeclaredEnvironment(file string, job workflow.Job, envs environments) []lintreport.Finding {
	name, at := environment(job)
	if name == "" {
		if _, _, ok := jobKey(job, "environment"); ok {
			return []lintreport.Finding{{File: file, Line: at, Message: fmt.Sprintf("job %s: environment を字面で宣言してください。式の environment は宣言と照らせません", job.ID)}}
		}
		return nil
	}
	if !slices.Contains(envs.names, name) {
		return []lintreport.Finding{{File: file, Line: at, Message: fmt.Sprintf("job %s: environment %s が environments.json にありません", job.ID, name)}}
	}
	return nil
}
