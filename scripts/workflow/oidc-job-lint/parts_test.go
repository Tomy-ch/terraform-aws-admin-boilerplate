package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
	"scripts/lib/cientry"
	"scripts/lib/gomodules"
	"scripts/lib/lintreport"
	"scripts/lib/workflow"

	"gopkg.in/yaml.v3"
)

// topOf は、src を YAML として読んだ最上位の node と、src の行を返します。
func topOf(t *testing.T, src string) (*yaml.Node, []string) {
	t.Helper()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
	require.Len(t, doc.Content, 1)
	return doc.Content[0], strings.Split(src, "\n")
}

// stepWithID は、src の job id の step のうち、id の step id を持つものを返します。
func stepWithID(t *testing.T, src, job, id string) workflow.Step {
	t.Helper()
	steps := workflow.SplitSteps(jobOf(t, src, job))
	i := slices.IndexFunc(steps, func(s workflow.Step) bool { return hasStepID(s, id) })
	require.GreaterOrEqual(t, i, 0, id)
	return steps[i]
}

// stepsOf は、body を job の本文とする job の step を返します。
func stepsOf(t *testing.T, body string) []workflow.Step {
	t.Helper()
	return workflow.SplitSteps(bodyJob(t, body))
}

func Test_requiredWorkflows(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, content string) string {
		t.Helper()
		file := filepath.Join(t.TempDir(), "checks.json")
		require.NoError(t, os.WriteFile(file, []byte(content), 0o600))
		return file
	}

	t.Run("required: true の検査の workflow の名前だけを返す", func(t *testing.T) {
		t.Parallel()
		got, err := requiredWorkflows(write(t, checksDecl))
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{"gates.yaml": true}, got)
	})

	t.Run("宣言を読めなければ checksdecl.ErrDecl を返す", func(t *testing.T) {
		t.Parallel()
		_, err := requiredWorkflows(filepath.Join(t.TempDir(), "missing.json"))
		require.ErrorIs(t, err, checksdecl.ErrDecl)
	})

	t.Run("required: true の検査が無ければ checksdecl.ErrNoChecks を返す", func(t *testing.T) {
		t.Parallel()
		_, err := requiredWorkflows(write(t, `{"checks": [{"name": "gates", "workflow": "gates.yaml", "paths": [], "scope": "tree", "required": false}]}`))
		require.ErrorIs(t, err, checksdecl.ErrNoChecks)
	})
}

func Test_readWorkflowSources(t *testing.T) {
	t.Parallel()

	t.Run("直下の .yaml と .yml だけを名前の順に読む", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		for name, content := range map[string]string{"b.yml": "b", "a.yaml": "a", "c.txt": "c"} {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
		}
		require.NoError(t, os.Mkdir(filepath.Join(dir, "d.yaml"), 0o750))
		files, sources, err := readWorkflowSources(dir)
		require.NoError(t, err)
		assert.Equal(t, []string{dir + "/a.yaml", dir + "/b.yml"}, files)
		assert.Equal(t, map[string]string{dir + "/a.yaml": "a", dir + "/b.yml": "b"}, sources)
	})

	t.Run("ディレクトリが無ければ fs.ErrNotExist を返す", func(t *testing.T) {
		t.Parallel()
		_, _, err := readWorkflowSources(filepath.Join(t.TempDir(), "missing"))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})

	t.Run("選んだ workflow を読めなければ走査を止め、そのパスを添えた fs.ErrNotExist を返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("a"), 0o600))
		require.NoError(t, os.Symlink("missing", filepath.Join(dir, "b.yaml")))
		files, sources, err := readWorkflowSources(dir)
		require.ErrorIs(t, err, fs.ErrNotExist)
		assert.Contains(t, err.Error(), dir+"/b.yaml")
		assert.Nil(t, files)
		assert.Nil(t, sources)
	})
}

func Test_checkWorkflows(t *testing.T) {
	t.Parallel()

	t.Run("workflow ごとの検査を files の順に集め、対象の job を数える", func(t *testing.T) {
		t.Parallel()
		files := []string{deployGateAdminFile, "apply.yml"}
		sources := map[string]string{deployGateAdminFile: planWorkflow, "apply.yml": applyWorkflow}
		targets, findings, groups, prGates := checkWorkflows(files, sources, envs, map[string]bool{}, applyGates)
		assert.Equal(t, 2, targets)
		_, planFindings := check(deployGateAdminFile, planWorkflow, envs)
		_, applyFindings := check("apply.yml", applyWorkflow, envs)
		assert.Equal(t, append(planFindings, applyFindings...), findings)
		assert.Equal(t, append(groupRecords(deployGateAdminFile, planWorkflow), groupRecords("apply.yml", applyWorkflow)...), groups)
		for _, g := range applyGates {
			assert.Zero(t, prGates[g.noun], g.noun)
		}
	})

	t.Run("必須検査の workflow の検査を走らせる job を検査ごとに数える", func(t *testing.T) {
		t.Parallel()
		_, _, _, prGates := checkWorkflows([]string{"gates.yaml"}, map[string]string{"gates.yaml": gatesWorkflow}, envs, map[string]bool{"gates.yaml": true}, applyGates)
		for _, g := range applyGates {
			assert.Equal(t, 1, prGates[g.noun], g.noun)
		}
	})
}

func Test_requiredGateFindings(t *testing.T) {
	t.Parallel()

	required := map[string]bool{"gates.yaml": true}

	t.Run("必須検査の workflow の job を検査ごとに数え、違反が無ければ空", func(t *testing.T) {
		t.Parallel()
		prGates := map[string]int{}
		assert.Empty(t, requiredGateFindings("gates.yaml", gatesWorkflow, required, applyGates, prGates))
		for _, g := range applyGates {
			assert.Equal(t, 1, prGates[g.noun], g.noun)
		}
	})

	t.Run("検査ごとに同じ文で出る job 単位の違反を1件にまとめる", func(t *testing.T) {
		t.Parallel()
		src := replaced(t, gatesWorkflow, "    runs-on: ubuntu-24.04\n", "    if: ${{ true }}\n    runs-on: ubuntu-24.04\n")
		findings := requiredGateFindings("gates.yaml", src, required, applyGates, map[string]int{})
		assert.Equal(t, 1, strings.Count(messages(findings), "if: を置かないでください"))
	})

	t.Run("必須検査でない workflow は数えず、違反も無い", func(t *testing.T) {
		t.Parallel()
		prGates := map[string]int{}
		assert.Empty(t, requiredGateFindings("other.yaml", gatesWorkflow, required, applyGates, prGates))
		for _, g := range applyGates {
			assert.Zero(t, prGates[g.noun], g.noun)
		}
	})
}

func Test_missingRequired(t *testing.T) {
	t.Parallel()

	t.Run("sources に無い必須検査の workflow を名前の順に違反にする", func(t *testing.T) {
		t.Parallel()
		got := missingRequired("checks.json", "wf", map[string]bool{"c.yaml": true, "a.yaml": true, "b.yaml": true}, map[string]string{"wf/b.yaml": ""})
		assert.Equal(t, []lintreport.Finding{
			{File: "checks.json", Line: 1, Message: "required の検査の workflow `a.yaml` が wf にありません"},
			{File: "checks.json", Line: 1, Message: "required の検査の workflow `c.yaml` が wf にありません"},
		}, got)
	})

	t.Run("すべて在れば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, missingRequired("checks.json", "wf", map[string]bool{"a.yaml": true}, map[string]string{"wf/a.yaml": ""}))
	})
}

func Test_forbiddenJobKeys(t *testing.T) {
	t.Parallel()

	t.Run("job の直下の hiddenJobKeys のキーを hiddenJobKeys の順に違反にする", func(t *testing.T) {
		t.Parallel()
		job := bodyJob(t, "    env:\n      X: y\n    container: x\n    runs-on: u\n")
		assert.Equal(t, []lintreport.Finding{formatted(7, "置かない %s", "container"), formatted(5, "置かない %s", "env")}, forbiddenJobKeys(job, "置かない %s", formatted))
	})

	t.Run("どれも無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, forbiddenJobKeys(bodyJob(t, "    runs-on: u\n"), "置かない %s", formatted))
	})
}

func Test_preambleDefaultsFindings(t *testing.T) {
	t.Parallel()

	t.Run("defaults: と env: の行ごとに message の違反を返す", func(t *testing.T) {
		t.Parallel()
		got := preambleDefaultsFindings(lines("on: push", "defaults:", "env:", "  X: y"), "m 100%", formatted)
		assert.Equal(t, []lintreport.Finding{formatted(2, "%s", "m 100%"), formatted(3, "%s", "m 100%")}, got)
	})

	t.Run("どちらも無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, preambleDefaultsFindings(lines("on: push", "permissions: {}"), "m", formatted))
	})
}

func Test_makeOverrideFindings(t *testing.T) {
	t.Parallel()

	t.Run("MAKEFLAGS・PATH・GITHUB_ENV の行を行の順に違反にし、コメントは読まない", func(t *testing.T) {
		t.Parallel()
		got := makeOverrideFindings(lines("# MAKEFLAGS=-n", "  MAKEFLAGS: -n", "  PATH: /tmp", "  run: echo x >> $GITHUB_ENV", "  run: make x"), "M", "P", formatted)
		assert.Equal(t, []lintreport.Finding{
			formatted(2, "M"),
			formatted(3, "P"),
			formatted(4, "GITHUB_PATH と GITHUB_ENV に書かないでください。後続の step の PATH と環境を替えます"),
		}, got)
	})

	t.Run("どれも無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, makeOverrideFindings(lines("  run: make x"), "M", "P", formatted))
	})
}

func Test_skipsOrRelocates(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]bool{
		"        if: x":                   true,
		"      - continue-on-error: true": true,
		"        shell: bash":             true,
		"        working-directory: x":    true,
		"        run: x":                  false,
		"    if: x":                       false,
	} {
		t.Run(text+" を判定する", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, skipsOrRelocates(text))
		})
	}
}

func Test_longKeyFindings(t *testing.T) {
	t.Parallel()

	t.Run("長期のアクセスキーを参照する行だけを違反にし、コメントは読まない", func(t *testing.T) {
		t.Parallel()
		got := longKeyFindings("f.yaml", "a: 1\nb: ${{ secrets.AWS_ACCESS_KEY_ID }}\n# AWS_SECRET_ACCESS_KEY\n")
		require.Len(t, got, 1)
		assert.Equal(t, "f.yaml", got[0].File)
		assert.Equal(t, 2, got[0].Line)
		assert.Contains(t, got[0].Message, "長期のアクセスキー")
	})

	t.Run("参照が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, longKeyFindings("f.yaml", "a: 1\n"))
	})
}

func Test_checkOneJob(t *testing.T) {
	t.Parallel()

	planInfo := func() workflowInfo {
		w := infoOf(planWorkflow)
		w.envs = envs
		return w
	}

	t.Run("対象の job は checkJob で見て、読めた対象として数える", func(t *testing.T) {
		t.Parallel()
		w := planInfo()
		job := jobOf(t, planWorkflow, "plan-admin-identity")
		read, target, findings := checkOneJob(deployGateAdminFile, job, w)
		assert.True(t, read)
		assert.True(t, target)
		assert.Equal(t, checkJob(deployGateAdminFile, job, planPerms, envs, w), findings)
	})

	t.Run("id-token を持たない job は対象でなく、読めた行にも数えない", func(t *testing.T) {
		t.Parallel()
		job := jobOf(t, planWorkflow, "infra-code-gate")
		read, target, findings := checkOneJob(deployGateAdminFile, job, planInfo())
		assert.False(t, read)
		assert.False(t, target)
		assert.Equal(t, checkUntargetedJob(deployGateAdminFile, job, envs), findings)
	})

	t.Run("読めない permissions の job は読めた行に数え、対象にしない", func(t *testing.T) {
		t.Parallel()
		job := bodyJob(t, "    permissions: write-all\n    steps:\n      - run: make x\n")
		read, target, findings := checkOneJob("w.yaml", job, planInfo())
		assert.True(t, read)
		assert.False(t, target)
		assert.Contains(t, messages(findings), "job x の permissions を読めません")
	})

	t.Run("id-token: write を渡して workflow を呼ぶ job は checkCaller で見て、対象にしない", func(t *testing.T) {
		t.Parallel()
		w := infoOf(callerWorkflow)
		w.envs = envs
		job := jobOf(t, callerWorkflow, "call-plan")
		read, target, findings := checkOneJob("c.yaml", job, w)
		assert.True(t, read)
		assert.False(t, target)
		assert.Equal(t, checkCaller("c.yaml", job, planPerms, w), findings)
	})

	t.Run("再確認の environment の job は checkOpsApprove で見る", func(t *testing.T) {
		t.Parallel()
		w := opsInfo(opsWorkflow)
		job := jobOf(t, opsWorkflow, "approve")
		read, target, findings := checkOneJob(w.file, job, w)
		assert.False(t, read)
		assert.False(t, target)
		assert.Equal(t, checkOpsApprove(w.file, job, w.envs, w), findings)
	})

	t.Run("ops の job は checkOpsJob で見て、対象として数える", func(t *testing.T) {
		t.Parallel()
		w := opsInfo(opsWorkflow)
		job := jobOf(t, opsWorkflow, "plan")
		read, target, findings := checkOneJob(w.file, job, w)
		assert.True(t, read)
		assert.True(t, target)
		assert.Equal(t, checkOpsJob(w.file, job, planPerms, cientry.OpsPlan, w), findings)
	})
}

func Test_checkUntargetedJob(t *testing.T) {
	t.Parallel()

	t.Run("CI の入口を走らせて id-token の行を持たない job は違反", func(t *testing.T) {
		t.Parallel()
		job := bodyJob(t, "    environment: admin-plan\n    steps:\n      - run: make ci-plan-admin-identity RUNNER_MODE=host\n")
		got := checkUntargetedJob("w.yaml", job, envs)
		require.Len(t, got, 1)
		assert.Equal(t, job.Number, got[0].Line)
		assert.Contains(t, got[0].Message, "（7 行目）、job の permissions に id-token: write がありません")
	})

	t.Run("宣言に無い environment は違反", func(t *testing.T) {
		t.Parallel()
		got := checkUntargetedJob("w.yaml", bodyJob(t, "    environment: nope\n    steps:\n      - run: echo\n"), envs)
		assert.Contains(t, messages(got), "environment nope が environments.json にありません")
	})

	t.Run("入口を走らせず宣言に在る environment なら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkUntargetedJob("w.yaml", bodyJob(t, "    environment: admin-plan\n    steps:\n      - run: echo\n"), envs))
	})
}

func Test_jobPermissionFindings(t *testing.T) {
	t.Parallel()

	job := bodyJob(t, "    runs-on: u\n")

	t.Run("contents: read と id-token: write のほかの値ごとに違反にする", func(t *testing.T) {
		t.Parallel()
		got := jobPermissionFindings(job, []string{"contents: read", "id-token: write", "actions: read"}, formatted)
		assert.Equal(t, []lintreport.Finding{formatted(job.Number, "permissions は contents: read と id-token: write だけにしてください（%s）", "actions: read")}, got)
	})

	t.Run("2つだけなら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, jobPermissionFindings(job, planPerms, formatted))
	})
}

func Test_credentialLines(t *testing.T) {
	t.Parallel()

	t.Run("コメントと name: の行を除いた make ci-aws-credentials の行を返す", func(t *testing.T) {
		t.Parallel()
		job := workflow.Job{Lines: lines("      # make ci-aws-credentials", "      - name: make ci-aws-credentials", "        run: make ci-aws-credentials CI_ENV=admin CI_ROLE=plan", "        run: make ci-plan-admin-identity")}
		assert.Equal(t, []workflow.Line{{Number: 3, Text: "        run: make ci-aws-credentials CI_ENV=admin CI_ROLE=plan"}}, credentialLines(job))
	})
}

func Test_checkGateWait(t *testing.T) {
	t.Parallel()

	t.Run("委ねられない job は、同じ workflow の検出の job を待つ規則で見る", func(t *testing.T) {
		t.Parallel()
		src := replaced(t, planWorkflow, "    needs: infra-code-gate\n", "")
		job := jobOf(t, src, "plan-admin-identity")
		w := infoOf(src)
		got := checkGateWait(job, w, "", gomodules.Download{}, formatted)
		assert.Equal(t, checkDetection(job, w.jobs, "", gomodules.Download{}, formatted), got)
		assert.Contains(t, messages(got), "needs に、make infra-code-gate を走らせる job")
	})

	t.Run("呼び出し元が検出を待てば委ねて、違反を返さない", func(t *testing.T) {
		t.Parallel()
		w := infoOf(calledPlanWorkflow)
		w.file = "plan.yaml"
		w.envs.delegations = map[string]delegation{"plan.yaml": {callers: 1}}
		assert.Empty(t, checkGateWait(jobOf(t, calledPlanWorkflow, "plan-admin-identity"), w, "", gomodules.Download{}, formatted))
	})

	t.Run("委ねられない理由があれば、それも違反にする", func(t *testing.T) {
		t.Parallel()
		w := infoOf(calledPlanWorkflow)
		w.file = "plan.yaml"
		job := jobOf(t, calledPlanWorkflow, "plan-admin-identity")
		got := checkGateWait(job, w, "", gomodules.Download{}, formatted)
		require.NotEmpty(t, got)
		assert.Equal(t, formatted(job.Number, "検出の待ちを呼び出し元へ委ねられません（%s）", "この workflow を呼ぶ job がありません"), got[0])
	})
}

func Test_refusalOf(t *testing.T) {
	t.Parallel()

	for kind, want := range map[string]string{
		cientry.Plan:   refuseUntrusted,
		cientry.Drift:  refuseOffDefault,
		cientry.Apply:  refuseStale,
		cientry.Unlock: refuseStale,
		cientry.Hold:   refuseStale,
	} {
		t.Run("種別 "+kind+" の拒否の step の id を返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, refusalOf(kind))
		})
	}
}

func Test_checkKind(t *testing.T) {
	t.Parallel()

	job := jobOf(t, planWorkflow, "plan-admin-identity")
	cred := credOf(job)
	w := infoOf(planWorkflow)
	for kind, want := range map[string][]lintreport.Finding{
		cientry.Plan:     checkPlan(job, cred, w, formatted),
		cientry.Drift:    checkDrift(job, cred, w, formatted),
		cientry.Unlock:   checkUnlock(job, cred, w, formatted),
		cientry.Hold:     checkHold(job, cred, w, formatted),
		cientry.Reimport: checkReimport(job, cred, w, formatted),
		cientry.Apply:    checkApply(job, cred, w, formatted),
		"":               checkApply(job, cred, w, formatted),
	} {
		t.Run("種別 "+kind+" の規則で見る", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, checkKind(job, cred, kind, w, formatted))
		})
	}
}

func Test_secretItemFindings(t *testing.T) {
	t.Parallel()

	t.Run("続く深い行を項目として数え、同じ名前で渡さない項目を違反にする", func(t *testing.T) {
		t.Parallel()
		n, got := secretItemFindings("c.yaml", "j", lines("      A: ${{ secrets.A }}", "      B: ${{ secrets.C }}", "    runs-on: x", "      D: x"))
		assert.Equal(t, 2, n)
		assert.Equal(t, []lintreport.Finding{{File: "c.yaml", Line: 2, Message: "job j: secrets: の項目は `<名前>: ${{ secrets.<同じ名前> }}` にしてください（B: ${{ secrets.C }}）"}}, got)
	})

	t.Run("深い行が無ければ0件", func(t *testing.T) {
		t.Parallel()
		n, got := secretItemFindings("c.yaml", "j", lines("    runs-on: x"))
		assert.Zero(t, n)
		assert.Empty(t, got)
	})
}

func Test_refusalStepFindings(t *testing.T) {
	t.Parallel()

	t.Run("決まった形の refuse-untrusted の step は違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, refusalStepFindings(stepWithID(t, planWorkflow, "plan-admin-identity", refuseUntrusted), refuseUntrusted, formatted))
	})

	t.Run("env: に比べる値でない名前を置けば違反", func(t *testing.T) {
		t.Parallel()
		src := replaced(t, planWorkflow, "          ACTOR: ${{ github.actor }}\n", "          ACTOR: ${{ github.actor }}\n          BASH_ENV: x\n")
		assert.Contains(t, messages(refusalStepFindings(stepWithID(t, src, "plan-admin-identity", refuseUntrusted), refuseUntrusted, formatted)), "比べる値と ACCOUNT_ID だけです（BASH_ENV）")
	})

	t.Run("env: が無ければ、env: の数と欠けた値を違反にする", func(t *testing.T) {
		t.Parallel()
		src := replaced(t, planWorkflow, untrustedEnv+"\n", "")
		got := messages(refusalStepFindings(stepWithID(t, src, "plan-admin-identity", refuseUntrusted), refuseUntrusted, formatted))
		assert.Contains(t, got, "env: をちょうど1つ置いてください（0 件）")
		assert.Contains(t, got, "`ACTOR: ${{ github.actor }}` をちょうど1つ")
	})
}

func Test_collectRefusalEnv(t *testing.T) {
	t.Parallel()

	envNode := func(t *testing.T, src string) (stepNode, *yaml.Node) {
		t.Helper()
		read, err := readStep(stepWithID(t, src, "plan-admin-identity", refuseUntrusted))
		require.NoError(t, err)
		envs := read.values("env")
		require.Len(t, envs, 1)
		return read, envs[0]
	}

	t.Run("名前ごとの行を集め、比べる値だけなら違反0件", func(t *testing.T) {
		t.Parallel()
		read, env := envNode(t, planWorkflow)
		values := map[string][]string{}
		assert.Empty(t, collectRefusalEnv(read, env, refuseUntrusted, values, formatted))
		assert.Equal(t, []string{"ACTOR: ${{ github.actor }}"}, values["ACTOR"])
		assert.Len(t, values, 3)
	})

	t.Run("文字列として読めない値は印の文言に替える", func(t *testing.T) {
		t.Parallel()
		read, env := envNode(t, replaced(t, planWorkflow, "ACTOR: ${{ github.actor }}", "ACTOR: 1"))
		values := map[string][]string{}
		_ = collectRefusalEnv(read, env, refuseUntrusted, values, formatted)
		assert.Equal(t, []string{"ACTOR: （文字列として読めない値）"}, values["ACTOR"])
	})

	t.Run("比べる値と ACCOUNT_ID のほかの名前を違反にする", func(t *testing.T) {
		t.Parallel()
		src := replaced(t, planWorkflow, "          ACTOR: ${{ github.actor }}\n", "          ACTOR: ${{ github.actor }}\n          X: y\n")
		read, env := envNode(t, src)
		got := collectRefusalEnv(read, env, refuseUntrusted, map[string][]string{}, formatted)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "（X）")
	})
}

func Test_refusalEnvShapeFindings(t *testing.T) {
	t.Parallel()

	step := workflow.Step{Number: 9}
	full := func() map[string][]string {
		values := map[string][]string{}
		for _, want := range refusalEnv(refuseUntrusted) {
			key, _, _ := strings.Cut(want, ":")
			values[key] = []string{want}
		}
		return values
	}

	t.Run("比べる値をちょうど1つずつ持てば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, refusalEnvShapeFindings(step, refuseUntrusted, full(), formatted))
	})

	t.Run("欠けた値と2つ置いた値を違反にする", func(t *testing.T) {
		t.Parallel()
		values := full()
		delete(values, "ACTOR")
		values["REPO_ID"] = append(values["REPO_ID"], "REPO_ID: x")
		assert.Equal(t, []lintreport.Finding{
			formatted(9, "step %s の env: に `%s` をちょうど1つ、文字列の値で置いてください。拒否の run: は env: の値を比べます", refuseUntrusted, "REPO_ID: ${{ github.repository_id }}"),
			formatted(9, "step %s の env: に `%s` をちょうど1つ、文字列の値で置いてください。拒否の run: は env: の値を比べます", refuseUntrusted, "ACTOR: ${{ github.actor }}"),
		}, refusalEnvShapeFindings(step, refuseUntrusted, values, formatted))
	})

	t.Run("ACCOUNT_ID が決まった1つでなければ違反", func(t *testing.T) {
		t.Parallel()
		values := full()
		values["ACCOUNT_ID"] = []string{"ACCOUNT_ID: x"}
		assert.Equal(t, []lintreport.Finding{formatted(9, "step %s の env: の ACCOUNT_ID は `%s` の1つにしてください", refuseUntrusted, refusalAccountEnv)}, refusalEnvShapeFindings(step, refuseUntrusted, values, formatted))
	})
}

func Test_canonicalFinding(t *testing.T) {
	t.Parallel()

	t.Run("行と組んだ文言の違反を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, lintreport.Finding{Line: 3, Message: "a b"}, canonicalFinding(3, "a %s", "b"))
	})
}

func Test_canonicalTop(t *testing.T) {
	t.Parallel()

	t.Run("1つの文書の mapping なら最上位を返し、違反は無い", func(t *testing.T) {
		t.Parallel()
		top, findings := canonicalTop("on: push\njobs: {}\n")
		require.NotNil(t, top)
		assert.Equal(t, yaml.MappingNode, top.Kind)
		assert.Empty(t, findings)
	})

	for name, c := range map[string]struct {
		src  string
		line int
		want string
	}{
		"BOM":       {string(rune(0xfeff)) + "on: push\n", 1, "BOM を置かないでください"},
		"CR":        {"on: push\njobs: {}\r\n", 2, "CR・NEL・LS・PS を置かないでください"},
		"読めない YAML": {"on: [\n", 1, "YAML として読めません"},
		"2つ目の文書":    {"on: push\n---\na: b\n", 2, "2つ目の文書を置かないでください"},
		"列の最上位":     {"- a\n", 1, "最上位が mapping ではありません"},
	} {
		t.Run(name+"なら nil と違反を返す", func(t *testing.T) {
			t.Parallel()
			top, findings := canonicalTop(c.src)
			assert.Nil(t, top)
			require.Len(t, findings, 1)
			assert.Equal(t, c.line, findings[0].Line)
			assert.Contains(t, findings[0].Message, c.want)
		})
	}
}

func Test_walkCanonical(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ src, want string }{
		"複数行のフロー形式の列":      {"a: [x,\n  y]\n", "フロー形式の列を1行に収めてください"},
		"列の要素の閉じない引用符":     {"a:\n  - 'x\n    y'\n", "列の値は、引用符を同じ行で閉じてください"},
		"深い mapping の重複キー": {"a:\n  b: 1\n  b: 2\n", "同じ mapping にキー \"b\" を2つ置かないでください"},
	} {
		t.Run(name+"を違反にする", func(t *testing.T) {
			t.Parallel()
			top, lines := topOf(t, c.src)
			var findings []lintreport.Finding
			walkCanonical(top, lines, &findings)
			assert.Contains(t, messages(findings), c.want)
		})
	}

	t.Run("行の検査が読む形なら違反0件", func(t *testing.T) {
		t.Parallel()
		top, lines := topOf(t, "a:\n  - x\n  - 'y'\nb: {c: d}\n")
		var findings []lintreport.Finding
		walkCanonical(top, lines, &findings)
		assert.Empty(t, findings)
	})
}

func Test_walkCanonicalMapping(t *testing.T) {
	t.Parallel()

	t.Run("複数行のフロー形式の mapping を違反にする", func(t *testing.T) {
		t.Parallel()
		top, lines := topOf(t, "a: {b: 1,\n  c: 2}\n")
		var findings []lintreport.Finding
		walkCanonicalMapping(top, lines, &findings)
		assert.Contains(t, messages(findings), "フロー形式の mapping を1行に収めてください")
	})

	t.Run("同じ mapping の2つ目のキーを違反にする", func(t *testing.T) {
		t.Parallel()
		top, lines := topOf(t, "a: 1\nb: 2\na: 3\n")
		var findings []lintreport.Finding
		walkCanonicalMapping(top, lines, &findings)
		assert.Equal(t, []lintreport.Finding{canonicalFinding(3, "同じ mapping にキー %q を2つ置かないでください", "a")}, findings)
	})
}

func Test_mappingEntryFindings(t *testing.T) {
	t.Parallel()

	top, lines := topOf(t, "a:\n  x\n")
	k, v := top.Content[0], top.Content[1]

	t.Run("ブロック形式の mapping の値は valueProblem で見る", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []lintreport.Finding{canonicalFinding(2, valueFirstLineFormat, "a", "キーと同じ行に書いてください")}, mappingEntryFindings(k, v, false, false, lines))
	})

	t.Run("フロー形式の mapping の値は inlineProblem で見る", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, mappingEntryFindings(k, v, true, false, lines))
	})

	t.Run("前の組に同じ名前のキーが在れば違反", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []lintreport.Finding{canonicalFinding(1, "同じ mapping にキー %q を2つ置かないでください", "a")}, mappingEntryFindings(k, v, true, true, lines))
	})
}

// canonicalSource は、mapping の job a と、scalar の job b を持つ workflow。
const canonicalSource = "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: echo\n      - name: n\n        run: echo\n  b: x\n"

func Test_canonicalJobs(t *testing.T) {
	t.Parallel()

	t.Run("mapping の job の id と step の始まりの行を返す", func(t *testing.T) {
		t.Parallel()
		top, lines := topOf(t, canonicalSource)
		var findings []lintreport.Finding
		ids, starts := canonicalJobs(top, lines, &findings)
		assert.Equal(t, []string{"a"}, ids)
		assert.Equal(t, map[string][]int{"a": {6, 7}}, starts)
		assert.Empty(t, findings)
	})

	t.Run("jobs: が mapping でなければ何も返さない", func(t *testing.T) {
		t.Parallel()
		top, lines := topOf(t, "on: push\njobs: x\n")
		var findings []lintreport.Finding
		ids, starts := canonicalJobs(top, lines, &findings)
		assert.Empty(t, ids)
		assert.Empty(t, starts)
	})
}

func Test_canonicalJob(t *testing.T) {
	t.Parallel()

	jobNode := func(t *testing.T, src string) (*yaml.Node, []string) {
		t.Helper()
		top, lines := topOf(t, src)
		jobs, _ := mappingValue(top, "jobs")
		job, _ := mappingValue(jobs, "a")
		return job, lines
	}

	t.Run("step の始まりの行を返す", func(t *testing.T) {
		t.Parallel()
		job, lines := jobNode(t, canonicalSource)
		var findings []lintreport.Finding
		assert.Equal(t, []int{6, 7}, canonicalJob(job, lines, &findings))
		assert.Empty(t, findings)
	})

	t.Run("job の中の深い値のブロックスカラーと、桁の違うキーを違反にする", func(t *testing.T) {
		t.Parallel()
		job, lines := jobNode(t, replaced(t, canonicalSource, "    runs-on: x\n", "    runs-on: x\n    env:\n      X: |\n        y\n"))
		var findings []lintreport.Finding
		canonicalJob(job, lines, &findings)
		assert.Contains(t, messages(findings), "ブロックスカラーで書かないでください")
	})
}

func Test_canonicalSteps(t *testing.T) {
	t.Parallel()

	stepsNode := func(t *testing.T, src string) (*yaml.Node, []string) {
		t.Helper()
		top, lines := topOf(t, src)
		steps, _ := mappingValue(top, "steps")
		return steps, lines
	}

	t.Run("mapping の step の始まりの行を返し、形の違う step を違反にする", func(t *testing.T) {
		t.Parallel()
		steps, lines := stepsNode(t, "steps:\n      - {}\n      - run: a\n      -\n        run: b\n")
		var findings []lintreport.Finding
		assert.Equal(t, []int{3, 5}, canonicalSteps(steps, lines, &findings))
		got := messages(findings)
		assert.Contains(t, got, "step は `      - <キー>: ` の mapping で書いてください")
		assert.Contains(t, got, "step は `      - <キー>: ` で始めてください")
	})
}

func Test_markStepSubColumns(t *testing.T) {
	t.Parallel()

	t.Run("env: と with: の直下のキーの桁を見て、ほかの mapping は見ない", func(t *testing.T) {
		t.Parallel()
		top, _ := topOf(t, "run: x\nenv:\n   X: y\nwith:\n  a: b\nother:\n  c: d\n")
		var findings []lintreport.Finding
		markStepSubColumns(top, &findings)
		assert.Equal(t, []lintreport.Finding{
			canonicalFinding(3, "キー %q を %d 桁目に置いてください（%d 桁目）。行の検査は決まった桁で読みます", "X", stepSubColumn, 4),
			canonicalFinding(5, "キー %q を %d 桁目に置いてください（%d 桁目）。行の検査は決まった桁で読みます", "a", stepSubColumn, 3),
		}, findings)
	})
}

func Test_stepDeepBlocks(t *testing.T) {
	t.Parallel()

	t.Run("env: と with: のほかの step の値の中のブロックスカラーだけを違反にする", func(t *testing.T) {
		t.Parallel()
		top, _ := topOf(t, "- x:\n    k: |\n      v\n  env:\n    A: |\n      y\n  name: |\n    n\n")
		var findings []lintreport.Finding
		stepDeepBlocks(top, &findings)
		require.Len(t, findings, 1)
		assert.Equal(t, 2, findings[0].Line)
	})
}

func Test_splitMismatch(t *testing.T) {
	t.Parallel()

	src := "on: push\njobs:\n  a:\n    steps:\n      - run: x\n"

	t.Run("行の検査と YAML の読みが一致すれば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, splitMismatch(src, []string{"a"}, map[string][]int{"a": {5}}))
	})

	t.Run("job の id の並びが違えば違反", func(t *testing.T) {
		t.Parallel()
		got := splitMismatch(src, []string{"x"}, map[string][]int{"a": {5}})
		assert.Equal(t, []lintreport.Finding{canonicalFinding(1, "job を、行の検査は %v、YAML は %v と読みます。行の検査が読む形で書いてください", []string{"a"}, []string{"x"})}, got)
	})

	t.Run("step の始まりの行が違えば違反", func(t *testing.T) {
		t.Parallel()
		got := splitMismatch(src, []string{"a"}, map[string][]int{"a": {4}})
		require.Len(t, got, 1)
		assert.Equal(t, 3, got[0].Line)
		assert.Contains(t, got[0].Message, "job a の step を、行の検査は [5] 行目から、YAML は [4] 行目から")
	})
}

func Test_quotedValueProblem(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		`'x' # c`: "",
		`"x"`:     "",
		`'x' y`:   unclosedQuoteProblem,
		`'x`:      unclosedQuoteProblem,
	} {
		t.Run(text+" を判定する", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, quotedValueProblem([]rune(text)))
		})
	}
}

func Test_blockGroup(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		lines []workflow.Line
		group string
		found bool
	}{
		"group の引用符を外す":       {lines("  cancel-in-progress: false", "  group: 'g'"), "g", true},
		"空の行とコメントを読み飛ばす":      {lines("", "  # c", "  group: g"), "g", true},
		"mapping が終われば見つからない": {lines("x: y", "  group: g"), "", false},
		"group が無ければ見つからない":   {lines("  cancel-in-progress: false"), "", false},
		"深い桁の group は数えない":    {lines("    group: g"), "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			group, found := blockGroup(c.lines, "")
			assert.Equal(t, c.group, group)
			assert.Equal(t, c.found, found)
		})
	}
}

func Test_detectionNeeds_add(t *testing.T) {
	t.Parallel()

	plan := jobOf(t, planWorkflow, "plan-admin-identity")
	gateJob := func(t *testing.T, run string) workflow.Job {
		t.Helper()
		return bodyJob(t, "    steps:\n      - run: "+run+"\n")
	}

	t.Run("検出の job を detectors に足す", func(t *testing.T) {
		t.Parallel()
		var dn detectionNeeds
		assert.True(t, dn.add(plan, gateJob(t, "make infra-code-gate"), false, "", gomodules.Download{}))
		assert.Len(t, dn.detectors, 1)
	})

	t.Run("applyGates の検査の job を checks にその規則と足す", func(t *testing.T) {
		t.Parallel()
		var dn detectionNeeds
		assert.True(t, dn.add(plan, gateJob(t, "make layer-check RUNNER_MODE=host"), false, "", gomodules.Download{}))
		require.Len(t, dn.checks, 1)
		assert.Equal(t, layerGate.noun, dn.checks[0].gate.noun)
	})

	t.Run("drift の木の job は drift の job のときだけ targets に足す", func(t *testing.T) {
		t.Parallel()
		target := gateJob(t, "make ci-target-drift CI_ENV=admin RUNNER_MODE=host")
		var dn detectionNeeds
		assert.False(t, dn.add(plan, target, false, "", gomodules.Download{}))
		assert.True(t, dn.add(plan, target, true, "", gomodules.Download{}))
		assert.Len(t, dn.targets, 1)
	})

	t.Run("deploy-gate の plan の job の受付の job を checks に download と足す", func(t *testing.T) {
		t.Parallel()
		src := lockPlanOf(goodLock...)
		download := gomodules.Download{}
		var dn detectionNeeds
		assert.True(t, dn.add(jobOf(t, src, "plan-admin-identity"), jobOf(t, src, "deploy-source-check-admin"), false, "admin", download))
		require.Len(t, dn.checks, 1)
		assert.Equal(t, lockGate.noun, dn.checks[0].gate.noun)
	})

	t.Run("どの形でもない job は足さずに偽を返す", func(t *testing.T) {
		t.Parallel()
		var dn detectionNeeds
		assert.False(t, dn.add(plan, gateJob(t, "echo"), false, "", gomodules.Download{}))
		assert.Equal(t, detectionNeeds{}, dn)
	})
}

func Test_detectionNeeds_gateJobFindings(t *testing.T) {
	t.Parallel()

	gate := jobOf(t, planWorkflow, "infra-code-gate")

	t.Run("規則を満たす検出の job なら空", func(t *testing.T) {
		t.Parallel()
		dn := detectionNeeds{detectors: []workflow.Job{gate}}
		assert.Empty(t, dn.gateJobFindings(formatted))
	})

	t.Run("検出の job の if: を違反にする", func(t *testing.T) {
		t.Parallel()
		src := replaced(t, planWorkflow, "  infra-code-gate:\n    runs-on: ubuntu-24.04\n", "  infra-code-gate:\n    if: ${{ always() }}\n    runs-on: ubuntu-24.04\n")
		dn := detectionNeeds{detectors: []workflow.Job{jobOf(t, src, "infra-code-gate")}}
		assert.Contains(t, messages(dn.gateJobFindings(formatted)), "検出の job infra-code-gate に if:")
	})
}

func Test_detectionNeeds_ifFindings(t *testing.T) {
	t.Parallel()

	dn := detectionNeeds{
		detectors: []workflow.Job{{ID: "g"}},
		checks:    []gatedJob{{job: workflow.Job{ID: "c"}, gate: layerGate}},
		upstream:  []workflow.Job{{ID: "u"}},
	}

	t.Run("すべての成功を含めば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, dn.ifFindings("${{ needs.g.result == 'success' && needs.c.result == 'success' && needs.u.result == 'success' }}", 3, formatted))
	})

	t.Run("status の関数と、欠けた成功を違反にする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []lintreport.Finding{
			formatted(3, "job の if: に status の関数・|| ・! を置かないでください。検出の失敗を越えて走ります"),
			formatted(3, needsSuccessFormat, "g"),
			formatted(3, needsSuccessFormat, "c"),
			formatted(3, needsSuccessFormat, "u"),
		}, dn.ifFindings("${{ always() }}", 3, formatted))
	})
}

func Test_stepHandoffFindings(t *testing.T) {
	t.Parallel()

	stepWith := func(t *testing.T, kvs [][2]string) workflow.Step {
		t.Helper()
		var b strings.Builder
		b.WriteString("    steps:\n      - env:\n")
		for _, kv := range kvs {
			b.WriteString("          " + kv[0] + ": " + kv[1] + "\n")
		}
		b.WriteString("        run: make ci-plan-admin-identity RUNNER_MODE=host\n")
		steps := stepsOf(t, b.String())
		require.Len(t, steps, 1)
		return steps[0]
	}

	t.Run("lockHandoff の名前を決めた値で1つずつ持てば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, stepHandoffFindings(stepWith(t, lockHandoff("admin")), "admin", formatted))
	})

	t.Run("欠けた名前と違う値を違反にする", func(t *testing.T) {
		t.Parallel()
		kvs := lockHandoff("admin")
		kvs[1][1] = "x"
		got := stepHandoffFindings(stepWith(t, kvs[1:]), "admin", formatted)
		require.Len(t, got, 2)
		assert.Contains(t, got[0].Message, "CI_LOCK_RUN_ID")
		assert.Contains(t, got[1].Message, "CI_LOCK_RUN_ATTEMPT")
	})
}

func Test_gateGenerated(t *testing.T) {
	t.Parallel()

	t.Run("生成した行も inline の step も無ければ空の集合を返す", func(t *testing.T) {
		t.Parallel()
		got := gateGenerated(jobOf(t, planWorkflow, "infra-code-gate"), detectionGate)
		require.NotNil(t, got)
		assert.Empty(t, got)
	})

	t.Run("inline の step の行を含める", func(t *testing.T) {
		t.Parallel()
		action := filepath.Join(t.TempDir(), "action.yml")
		require.NoError(t, os.WriteFile(action, []byte(goModulesYAML), 0o600))
		download, err := gomodules.Read(action)
		require.NoError(t, err)
		job := bodyJob(t, "    steps:\n"+strings.Join(downloadSteps, "\n")+"\n      - run: make infra-code-gate\n")
		g := detectionGate
		g.inline = download
		got := gateGenerated(job, g)
		assert.True(t, got[workflow.SplitSteps(job)[0].Number])
		assert.False(t, got[workflow.SplitSteps(job)[1].Number])
	})
}

func Test_gateLineFindings(t *testing.T) {
	t.Parallel()

	job := bodyJob(t, "    if: x\n    # if: y\n    env:\n      MAKEFLAGS: -n\n    steps:\n      - run: make infra-code-gate\n")

	t.Run("skip のキーと MAKEFLAGS を違反にし、コメントは読まない", func(t *testing.T) {
		t.Parallel()
		got := gateLineFindings(job, detectionGate, map[int]bool{}, formatted)
		assert.Equal(t, []int{5, 7, 8}, findingLines(got, ""))
	})

	t.Run("generated の行の skip のキーは見逃す", func(t *testing.T) {
		t.Parallel()
		got := gateLineFindings(job, detectionGate, map[int]bool{5: true, 7: true}, formatted)
		assert.Equal(t, []int{8}, findingLines(got, ""))
	})
}

func Test_gateStepFindings(t *testing.T) {
	t.Parallel()

	job := bodyJob(t, "    steps:\n      - run: echo x\n      - run: make infra-code-gate\n")

	t.Run("検査のほかの run: を違反にする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []lintreport.Finding{formatted(6, "%s %s の run: は %s だけにしてください。ほかの run: は後続の step の PATH と環境を替えます", detectionGate.label, "x", detectionGate.check)}, gateStepFindings(job, detectionGate, map[int]bool{}, formatted))
	})

	t.Run("generated の run: は見逃す", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, gateStepFindings(job, detectionGate, map[int]bool{6: true}, formatted))
	})

	t.Run("env を持つ検査は step の env: の名前も見る", func(t *testing.T) {
		t.Parallel()
		envJob := bodyJob(t, "    steps:\n      - env:\n          X: y\n        run: make deploy-source-check RUNNER_MODE=host\n")
		assert.NotEmpty(t, gateStepFindings(envJob, sourceGate, map[int]bool{}, formatted))
	})
}

func Test_hiddenStepFindings(t *testing.T) {
	t.Parallel()

	job := jobOf(t, planWorkflow, "plan-admin-identity")
	cred := credOf(job)
	stepRun := func(t *testing.T, step workflow.Step) workflow.Line {
		t.Helper()
		runs, ok := stepRunLine(step)
		require.True(t, ok)
		return runs
	}

	t.Run("資格情報・入口・plan の job の拒否の確認・拒否の step は違反0件", func(t *testing.T) {
		t.Parallel()
		for _, step := range workflow.SplitSteps(job) {
			if runs, ok := stepRunLine(step); ok {
				assert.Empty(t, hiddenStepFindings(job, step, runs, cred, refuseUntrusted, formatted), runs.Text)
			}
		}
	})

	t.Run("ほかの run: を違反にする", func(t *testing.T) {
		t.Parallel()
		step := stepsOf(t, "    steps:\n      - run: echo x\n")[0]
		got := hiddenStepFindings(job, step, stepRun(t, step), cred, refuseUntrusted, formatted)
		assert.Contains(t, messages(got), "資格情報を取る job の run: は")
	})

	t.Run("apply の job の拒否の確認を違反にする", func(t *testing.T) {
		t.Parallel()
		step := stepsOf(t, "    steps:\n      - run: make ci-assume-denied CI_ENV=admin RUNNER_MODE=host\n")[0]
		got := hiddenStepFindings(job, step, stepRun(t, step), cred, refuseStale, formatted)
		assert.Contains(t, messages(got), "make ci-assume-denied は plan と drift の job にだけ置いてください")
	})
}

func Test_hiddenStepKeyFindings(t *testing.T) {
	t.Parallel()

	step := stepsOf(t, "    steps:\n      - run: x\n        if: a\n        shell: bash\n")[0]

	t.Run("入口の step の if: と shell: を違反にする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []int{7, 8}, findingLines(hiddenStepKeyFindings(step, true, formatted), "資格情報を取る step と CI の入口の step"))
	})

	t.Run("拒否の step は shell: だけを違反にする", func(t *testing.T) {
		t.Parallel()
		got := hiddenStepKeyFindings(step, false, formatted)
		assert.Equal(t, []int{8}, findingLines(got, "拒否の step に shell:"))
		assert.Len(t, got, 1)
	})
}

func Test_envScan_read(t *testing.T) {
	t.Parallel()

	t.Run("env: の行から名前の桁の行を読み、ブロックスカラーの続きと env: の外は返さない", func(t *testing.T) {
		t.Parallel()
		var scan envScan
		type result struct {
			kind envKind
			key  string
			ok   bool
		}
		var got []result
		for _, l := range lines("        env:", "          A: x", "          B: |", "            cont", "          C", "        run: y", "          D: z") {
			e, ok := scan.read(l)
			got = append(got, result{e.kind, e.key, ok})
		}
		assert.Equal(t, []result{
			{envBlock, "", true},
			{envEntry, "A", true},
			{envEntry, "B", true},
			{0, "", false},
			{envUnreadable, "", true},
			{0, "", false},
			{0, "", false},
		}, got)
	})

	t.Run("同じ行に値を持つ env: は envFlow", func(t *testing.T) {
		t.Parallel()
		var scan envScan
		e, ok := scan.read(workflow.Line{Number: 1, Text: "        env: {A: x}"})
		assert.True(t, ok)
		assert.Equal(t, envFlow, e.kind)
	})
}

func Test_usesCount(t *testing.T) {
	t.Parallel()

	t.Run("コメントでない uses: の行を数える", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 2, usesCount(lines("      - uses: a", "      # - uses: b", "        uses: c", "        run: d")))
	})
}

func Test_stepUsesFindings(t *testing.T) {
	t.Parallel()

	cred := workflow.Line{Number: 100}

	t.Run("persist-credentials: false を持たない checkout を違反にする", func(t *testing.T) {
		t.Parallel()
		step := stepsOf(t, "    steps:\n      - uses: actions/checkout@x\n")[0]
		assert.Equal(t, []lintreport.Finding{formatted(step.Number, "actions/checkout に persist-credentials: false を置いてください")}, stepUsesFindings(step, cred, formatted))
	})

	t.Run("persist-credentials: false を持つ checkout は違反0件", func(t *testing.T) {
		t.Parallel()
		step := stepsOf(t, "    steps:\n      - uses: actions/checkout@x\n        with:\n          persist-credentials: false\n")[0]
		assert.Empty(t, stepUsesFindings(step, cred, formatted))
	})

	t.Run("資格情報の後の uses: を違反にする", func(t *testing.T) {
		t.Parallel()
		step := stepsOf(t, "    steps:\n      - uses: evil/x@v1\n")[0]
		assert.Contains(t, messages(stepUsesFindings(step, workflow.Line{Number: 1}, formatted)), "資格情報を取った後の step で action を呼ばないでください")
	})

	t.Run("読めない uses: を違反にする", func(t *testing.T) {
		t.Parallel()
		step := stepsOf(t, "    steps:\n      - \"uses\": evil/x@v1\n")[0]
		assert.Contains(t, messages(stepUsesFindings(step, cred, formatted)), "uses: を読み取れません")
	})
}

func Test_blockEnvName(t *testing.T) {
	t.Parallel()

	t.Run("深い行の最後の name: の値と行を返す", func(t *testing.T) {
		t.Parallel()
		name, line := blockEnvName(lines("      name: admin-plan", "      url: x", "    runs-on: y", "      name: z"), "", 9)
		assert.Equal(t, "admin-plan", name)
		assert.Equal(t, 1, line)
	})

	t.Run("name: が無ければ渡した値をそのまま返す", func(t *testing.T) {
		t.Parallel()
		name, line := blockEnvName(lines("      url: x"), "", 9)
		assert.Empty(t, name)
		assert.Equal(t, 9, line)
	})
}

func Test_triggerBlock(t *testing.T) {
	t.Parallel()

	t.Run("起動条件ごとの本文を返し、同じ行の値はその行を本文に残す", func(t *testing.T) {
		t.Parallel()
		ls := lines("  push:", "    branches: [x]", "", "  workflow_dispatch: {}", "permissions:", "  contents: read")
		assert.Equal(t, map[string][]workflow.Line{
			"push":              {ls[1]},
			"workflow_dispatch": {ls[3]},
		}, triggerBlock(ls))
	})
}

func Test_blockLines(t *testing.T) {
	t.Parallel()

	t.Run("indent で始まる間の、空でもコメントでもない行を返す", func(t *testing.T) {
		t.Parallel()
		ls := lines("  a", "", "# c", "  b", "c", "  d")
		assert.Equal(t, []workflow.Line{ls[0], ls[3]}, blockLines(ls, "  "))
	})
}

func Test_listItems(t *testing.T) {
	t.Parallel()

	t.Run("項目でない行までの並びの項目を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a", "b"}, listItems(lines("      - a", "", "      # c", "      - b", "    runs-on: x", "      - c")))
	})
}

func Test_checkNotifyFailure(t *testing.T) {
	t.Parallel()

	byIDOf := func(src string) map[string]workflow.Job {
		byID := map[string]workflow.Job{}
		for _, j := range workflow.SplitJobs(src).Jobs {
			byID[j.ID] = j
		}
		return byID
	}

	t.Run("needs にすべての apply の job を持てば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkNotifyFailure(byIDOf(applyWorkflow), []string{"apply-admin-identity"}, formatted))
	})

	t.Run("needs に無い apply の job を違反にする", func(t *testing.T) {
		t.Parallel()
		byID := byIDOf(applyWorkflow)
		assert.Equal(t, []lintreport.Finding{formatted(byID["notify-failure"].Number, "notify-failure の needs に %s がありません", "apply-x")}, checkNotifyFailure(byID, []string{"apply-admin-identity", "apply-x"}, formatted))
	})

	t.Run("notify-failure の job が無ければ違反", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []lintreport.Finding{formatted(1, "apply の job を持つ workflow に notify-failure の job がありません")}, checkNotifyFailure(map[string]workflow.Job{}, []string{"a"}, formatted))
	})
}

func Test_lastJobIf(t *testing.T) {
	t.Parallel()

	t.Run("最後の if: の後ろの字面を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, " b", lastJobIf(workflow.Job{Lines: lines("    if: a", "      if: x", "    if: b")}))
	})

	t.Run("if: が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, lastJobIf(workflow.Job{Lines: lines("    runs-on: x")}))
	})
}

func Test_revertResultsFindings(t *testing.T) {
	t.Parallel()

	t.Run("渡す job と workflow の名前を返す", func(t *testing.T) {
		t.Parallel()
		passed, name, findings := revertResultsFindings(jobOf(t, applyWorkflow, "revert-plan"), formatted)
		assert.Equal(t, []string{"apply-admin-identity"}, passed)
		assert.Equal(t, "apply.yml", name)
		assert.Empty(t, findings)
	})

	t.Run("別の job の結果を参照する項を違反にする", func(t *testing.T) {
		t.Parallel()
		src := replaced(t, applyWorkflow, "${{ needs.apply-admin-identity.outputs.failure }}", "${{ needs.apply-other.outputs.failure }}")
		passed, _, findings := revertResultsFindings(jobOf(t, src, "revert-plan"), formatted)
		assert.Equal(t, []string{"apply-admin-identity"}, passed)
		assert.Contains(t, messages(findings), "APPLY_REVERT_RESULTS の apply-admin-identity が、別の job の結果を参照しています")
	})
}

func Test_continuedValue(t *testing.T) {
	t.Parallel()

	t.Run("最初の行と、深いか空白だけの続きの行をつなぐ", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "  K: >-\n    a\n\n    b", continuedValue(lines("  K: >-", "    a", "", "    b", "  L: x"), "  "))
	})
}

func Test_rootWalk_visit(t *testing.T) {
	t.Parallel()

	t.Run("配置の root を名前にし、配置の外と symlink を違反にし、.terraform の下を辿らない", func(t *testing.T) {
		t.Parallel()
		dir := rootsWith(t, "admin", "admin/identity", "x/y/z", "admin/.terraform/m")
		require.NoError(t, os.Symlink(filepath.Join(dir, "admin"), filepath.Join(dir, "link")))
		walk := rootWalk{rootsDir: dir}
		require.NoError(t, filepath.WalkDir(dir, walk.visit))
		assert.Equal(t, []string{"admin-workload", "admin-identity"}, walk.roots)
		require.Len(t, walk.findings, 2)
		assert.Equal(t, "root を置くディレクトリの symlink は読みません", walk.findings[0].Message)
		assert.Contains(t, walk.findings[1].Message, "root x/y/z が ADR-0604 決定5 の配置")
	})

	t.Run("辿る誤りをそのまま返す", func(t *testing.T) {
		t.Parallel()
		errWalk := errors.New("walk")
		walk := rootWalk{rootsDir: "r"}
		require.ErrorIs(t, walk.visit("r/x", nil, errWalk), errWalk)
	})
}

func Test_rootOf(t *testing.T) {
	t.Parallel()

	dir := rootsWith(t, "admin", "admin/identity", "a/b/c")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "empty"), 0o750))

	for rel, want := range map[string]string{"admin": "admin-workload", "admin/identity": "admin-identity", "empty": ""} {
		t.Run(rel+" の root の名前を返す", func(t *testing.T) {
			t.Parallel()
			root, findings, err := rootOf(dir, filepath.Join(dir, rel))
			require.NoError(t, err)
			assert.Equal(t, want, root)
			assert.Empty(t, findings)
		})
	}

	t.Run("配置の外の root は違反", func(t *testing.T) {
		t.Parallel()
		root, findings, err := rootOf(dir, filepath.Join(dir, "a/b/c"))
		require.NoError(t, err)
		assert.Empty(t, root)
		assert.Contains(t, messages(findings), "root a/b/c が ADR-0604 決定5 の配置")
	})
}

func Test_rootPathFindings(t *testing.T) {
	t.Parallel()

	sorted := func(sources map[string]string) []string {
		files := make([]string, 0, len(sources))
		for f := range sources {
			files = append(files, f)
		}
		slices.Sort(files)
		return files
	}

	t.Run("経路がそろった root は違反0件", func(t *testing.T) {
		t.Parallel()
		sources := rootJobs("admin-identity")
		assert.Empty(t, rootPathFindings("env", "admin-identity", sorted(sources), sources))
	})

	t.Run("apply の job が無い root を違反にする", func(t *testing.T) {
		t.Parallel()
		sources := rootJobs("admin-identity")
		delete(sources, "apply.yaml")
		assert.Equal(t, []lintreport.Finding{{File: "env", Line: 1, Message: "root admin-identity を apply する job が 0 件です（1件を期待）"}}, rootPathFindings("env", "admin-identity", sorted(sources), sources))
	})
}

func Test_countRootJobs(t *testing.T) {
	t.Parallel()

	sources := rootJobs("admin-identity")
	sources["scheduled.yaml"] = "on:\n  schedule:\njobs:\n  p:\n" + rootPerm + "    steps:\n      - run: make ci-plan-admin-identity RUNNER_MODE=host\n"
	files := []string{"apply.yaml", deployGateAdminFile, "drift.yaml", "hold.yaml", "scheduled.yaml", "unlock.yaml"}

	t.Run("root の入口を走らせる対象の job を数える", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 2, countRootJobs("admin-identity", cientry.Plan, false, files, sources))
		assert.Equal(t, 1, countRootJobs("admin-identity", cientry.Apply, false, files, sources))
		assert.Zero(t, countRootJobs("admin-workload", cientry.Apply, false, files, sources))
	})

	t.Run("pullRequestOnly なら pull_request で起動する workflow だけを数える", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 1, countRootJobs("admin-identity", cientry.Plan, true, files, sources))
	})
}

func Test_targetEnvFindings(t *testing.T) {
	t.Parallel()

	target := jobOf(t, driftWorkflow, "drift-target-admin")

	t.Run("CI_ENV が drift の job の env と同じなら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, targetEnvFindings(target, "admin", formatted))
	})

	t.Run("CI_ENV が違えば違反", func(t *testing.T) {
		t.Parallel()
		got := targetEnvFindings(target, "dev", formatted)
		require.Len(t, got, 1)
		assert.Equal(t, "job drift-target-admin の CI_ENV=admin が、drift の job の env dev と違います", got[0].Message)
	})
}

func Test_driftIfFindings(t *testing.T) {
	t.Parallel()

	t.Run("昇格の済みと両方の成功を含めば空", func(t *testing.T) {
		t.Parallel()
		job := jobOf(t, driftWorkflow, "drift-admin-identity")
		assert.Empty(t, driftIfFindings(job, "drift-target-admin", "drift-infra-code-gate-admin", "admin-identity", formatted))
	})

	t.Run("if: が無ければ job の行で欠けたものを違反にする", func(t *testing.T) {
		t.Parallel()
		job := bodyJob(t, "    runs-on: x\n")
		got := driftIfFindings(job, "drift-target-admin", "drift-infra-code-gate-admin", "admin-identity", formatted)
		assert.Equal(t, []int{job.Number, job.Number, job.Number}, findingLines(got, ""))
		assert.Contains(t, got[0].Message, "needs.drift-target-admin.outputs.promoted-admin-identity == 'true'")
	})

	t.Run("status の関数を違反にする", func(t *testing.T) {
		t.Parallel()
		src := replaced(t, driftWorkflow, "    if: ${{ needs.drift-target-admin.result == 'success'", "    if: ${{ always() && needs.drift-target-admin.result == 'success'")
		got := driftIfFindings(jobOf(t, src, "drift-admin-identity"), "drift-target-admin", "drift-infra-code-gate-admin", "admin-identity", formatted)
		assert.Contains(t, messages(got), "status の関数・|| ・! を置かないでください")
	})
}

func Test_checkDriftNotify(t *testing.T) {
	t.Parallel()

	byID := map[string]workflow.Job{}
	for _, j := range workflow.SplitJobs(driftWorkflow).Jobs {
		byID[j.ID] = j
	}

	t.Run("決まった形の通知の job は違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkDriftNotify(byID, "notify-drift", driftNotifyIf, formatted))
	})

	t.Run("通知の job が無ければ違反", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []lintreport.Finding{formatted(1, "drift の job を持つ workflow に %s の job がありません", "notify-x")}, checkDriftNotify(byID, "notify-x", driftNotifyIf, formatted))
	})

	t.Run("if: が決めた形でなければ違反", func(t *testing.T) {
		t.Parallel()
		got := checkDriftNotify(byID, "notify-drift", driftFailureIf, formatted)
		assert.Equal(t, []lintreport.Finding{formatted(byID["notify-drift"].Number+2, "%s の if: は ${{ %s }} だけにしてください", "notify-drift", driftFailureIf)}, got)
	})
}
