package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/workflow"
)

const (
	realWorkflows     = "../../.github/workflows"
	trivyFSSchedule   = "trivy-fs-schedule.yaml"
	newScheduleFile   = "new-schedule.yaml"
	detectionMismatch = "job notify-detection の if: の項"
	aStatus           = "a-status"
)

// realTree は、リポジトリの実物の workflow を一時ディレクトリへ写し、mutate で1本を書き換えます。
// mutate が書き換えなかったら（置き換えの字面が実物から消えたら）テストを落とし、変異が空振りしたまま緑にならないようにします。
func realTree(t *testing.T, name string, mutate func(string) string) string {
	t.Helper()
	dir := t.TempDir()
	entries, err := os.ReadDir(realWorkflows)
	require.NoError(t, err)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(realWorkflows, e.Name()))
		require.NoError(t, err)
		body := string(raw)
		if e.Name() == name {
			mutated := mutate(body)
			require.NotEqual(t, body, mutated, "変異が %s を書き換えていません", name)
			body = mutated
		}
		require.NoError(t, os.WriteFile(filepath.Join(dir, e.Name()), []byte(body), 0o600))
	}
	return dir
}

// checkAll は、dir の週次の走査の workflow をすべて照らします。
func checkAll(t *testing.T, dir string) scheduleCheck {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var all scheduleCheck
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if !isScheduleFile(path) {
			continue
		}
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		res := checkSchedule(path, workflow.SplitJobs(string(raw)))
		all.findings = append(all.findings, res.findings...)
		all.checked += res.checked
	}
	return all
}

func replaceOnce(t *testing.T, old, repl string) func(string) string {
	t.Helper()
	return func(body string) string {
		require.Equal(t, 1, strings.Count(body, old), "置き換える字面 %q は1か所でなければなりません", old)
		return strings.Replace(body, old, repl, 1)
	}
}

func messages(findings []lintreport.Finding) string {
	var b strings.Builder
	for _, f := range findings {
		b.WriteString(f.File + ": " + f.Message + "\n")
	}
	return b.String()
}

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

const trivyDetectionIf = "    if: ${{ always() && github.event_name == 'schedule' && needs.scan.result != 'cancelled' && needs.scan.outputs.trivy-fs-status == 'success' && needs.scan.outputs.count != '' && needs.scan.outputs.count != '0' }}\n"

const trufflehogR = "needs.scan.result == 'cancelled' && 'cancelled' || needs.scan.outputs.trufflehog-status || needs.scan.result"

const licenseJob = `  # The license job never fails on a finding, so reaching here means the scanner
  # itself broke — exactly the silent weekly breakage this notification exists for.
  notify-failure-license:
    needs: scan
    if: ${{ always() && github.event_name == 'schedule' && contains(fromJSON('["failure", "cancelled"]'), needs.scan.result == 'cancelled' && 'cancelled' || needs.scan.outputs.trivy-license-status || needs.scan.result) }}
    uses: ./.github/workflows/notify.yaml
    with:
      failed-job: trivy-license
    secrets:
      slack-webhook-url: ${{ secrets.SLACK_WEBHOOK_URL_SECURITY }}
`

// newSchedule は、status を出さない検査の workflow を呼ぶ週次の走査で、notify.yaml を job notifyID が呼ぶものです。
func newSchedule(notifyID string) string {
	return "jobs:\n  scan:\n    uses: ./.github/workflows/zizmor.yaml\n  " + notifyID + ":\n    needs: scan\n" +
		"    if: ${{ always() && github.event_name == 'schedule' && contains(fromJSON('[\"failure\", \"cancelled\"]'), needs.scan.result) }}\n" +
		"    uses: ./.github/workflows/notify.yaml\n"
}

// editorconfig-checker-enable

func Test_checkSchedule(t *testing.T) {
	t.Parallel()

	t.Run("実物の週次の走査の通知10件はどれも形に合う", func(t *testing.T) {
		t.Parallel()
		res := checkAll(t, realTree(t, "notify.yaml", func(s string) string { return s + "\n" }))
		assert.Empty(t, res.findings, messages(res.findings))
		assert.Equal(t, 10, res.checked)
	})

	mutants := []struct {
		name, file string
		mutate     func(*testing.T) func(string) string
		want       string
	}{
		{"検出の通知から FS の status の項を消すと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.outputs.trivy-fs-status == 'success' && ", "")
			}, detectionMismatch},
		{"検出の通知から取り消しでないことの項を消すと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.result != 'cancelled' && ", "")
			}, detectionMismatch},
		{"検出の通知の if: ごと消すと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string { return replaceOnce(t, trivyDetectionIf, "") },
			"job notify-detection の if: の項（）が 検出 の通知の形に合いません"},
		{"検出の通知に項を足すと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.outputs.count != '0' }}", "needs.scan.outputs.count != '0' && false }}")
			}, "&& false"},
		{"license の失敗の通知を消すと status の覆いが落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string { return replaceOnce(t, licenseJob, "") },
			"scan が出す trivy-license-status を見る failure の通知がありません"},
		{"trufflehog の失敗の通知を job の result だけに縮めると落ちる", "secret-scan-schedule.yaml",
			func(t *testing.T) func(string) string { return replaceOnce(t, trufflehogR, "needs.scan.result") },
			"job notify-failure-trufflehog の if: の項"},
		{"status の無い検出の通知に always() を足すと落ちる", "govulncheck-schedule.yaml",
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "if: ${{ github.event_name == 'schedule' && needs.scan.outputs.count", "if: ${{ always() && github.event_name == 'schedule' && needs.scan.outputs.count")
			}, detectionMismatch},
		{"同じ status を見る失敗の通知が2つあれば落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.outputs.trivy-license-status", "needs.scan.outputs.trivy-fs-status")
			}, "trivy-fs-status を見る failure の通知が 2 件あります（notify-failure・notify-failure-license）"},
	}
	for _, m := range mutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			res := checkAll(t, realTree(t, m.file, m.mutate(t)))
			require.NotEmpty(t, res.findings)
			assert.Contains(t, messages(res.findings), m.want)
			for _, f := range res.findings {
				assert.Equal(t, m.file, filepath.Base(f.File), "違反は書き換えた workflow で報告する")
			}
		})
	}

	t.Run("項を並べ替えても通る", func(t *testing.T) {
		t.Parallel()
		reordered := "    if: ${{ needs.scan.outputs.count != '0' && needs.scan.outputs.trivy-fs-status == 'success' && github.event_name == 'schedule' && needs.scan.outputs.count != ''  &&  needs.scan.result != 'cancelled' && always() }}\n"
		res := checkAll(t, realTree(t, trivyFSSchedule, replaceOnce(t, trivyDetectionIf, reordered)))
		assert.Empty(t, res.findings, messages(res.findings))
		assert.Equal(t, 10, res.checked)
	})

	for _, id := range []string{"alert", "notify-weekly", "notify-detection-extra"} {
		t.Run("新しい週次の走査で通知の job の名前が規則の外（"+id+"）なら落ちる", func(t *testing.T) {
			t.Parallel()
			dir := realTree(t, "notify.yaml", func(s string) string { return s + "\n" })
			path := filepath.Join(dir, newScheduleFile)
			require.NoError(t, os.WriteFile(path, []byte(newSchedule(id)), 0o600))
			raw, err := os.ReadFile(path)
			require.NoError(t, err)
			res := checkSchedule(path, workflow.SplitJobs(string(raw)))
			require.Len(t, res.findings, 1)
			assert.Contains(t, res.findings[0].Message, "job "+id+" は notify.yaml を呼びますが、名前が")
			assert.Equal(t, 4, res.findings[0].Line, "違反は job の見出しの行で報告する")
			assert.Equal(t, 1, res.checked)
		})
	}

	t.Run("新しい週次の走査で規則の名前の通知は照らして通る", func(t *testing.T) {
		t.Parallel()
		dir := realTree(t, "notify.yaml", func(s string) string { return s + "\n" })
		path := filepath.Join(dir, newScheduleFile)
		res := checkSchedule(path, workflow.SplitJobs(newSchedule(failureJob)))
		assert.Empty(t, res.findings, messages(res.findings))
		assert.Equal(t, 1, res.checked)
	})

	t.Run("呼んだ workflow を読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), newScheduleFile)
		res := checkSchedule(path, workflow.SplitJobs(newSchedule(failureJob)))
		require.Len(t, res.findings, 1)
		assert.Contains(t, res.findings[0].Message, "scan が呼ぶ ./.github/workflows/zizmor.yaml の読み取り")
	})

	t.Run("needs が名指す job が無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(newSchedule(failureJob), "needs: scan", "needs: other", 1)
		res := checkSchedule(filepath.Join(t.TempDir(), newScheduleFile), workflow.SplitJobs(src))
		require.Len(t, res.findings, 1)
		assert.Contains(t, res.findings[0].Message, "needs が名指す job がこの workflow にありません")
	})

	t.Run("notify.yaml を呼ばない job は数えない", func(t *testing.T) {
		t.Parallel()
		res := checkSchedule("x-schedule.yaml", workflow.SplitJobs("jobs:\n  scan:\n    runs-on: y\n"))
		assert.Empty(t, res.findings)
		assert.Zero(t, res.checked)
	})
}

func Test_run_schedule(t *testing.T) {
	t.Parallel()

	t.Run("週次の走査の通知が0件なら成功で返さない", func(t *testing.T) {
		t.Parallel()
		wf, path := rawFixture(t, channels+`"job:a.yaml:n" = "deploy-critical"`+"\n", map[string]string{"a.yaml": caller("n", criticalSecret)})
		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"-workflows", wf, "-decl", path}, &out), errNoScheduleNotify)
	})

	t.Run("週次の走査の起動条件の違反は系統の違反と合わせて報告する", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{"zizmor.yaml": "on:\n  workflow_call:\n\njobs:\n  x:\n    runs-on: y\n",
			"a-schedule.yaml": strings.Replace(newSchedule(failureJob), "always() && ", "", 1) + "    secrets:\n" + securitySecret}
		out, err := lint(t, channels+`"job:a-schedule.yaml:notify-failure" = "security"`+"\n", files)
		require.ErrorIs(t, err, errViolations)
		assert.Contains(t, out, "1 件の違反")
		assert.Contains(t, out, "job notify-failure の if: の項")
	})

	t.Run("実物の木で週次の走査の10件の起動条件を確認する", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, run([]string{"-workflows", realWorkflows, "-decl", "../../.github/notify-channels.toml"}, &out))
		assert.Contains(t, out.String(), "うち週次の走査の 10 件の起動条件を確認しました")
	})
}

func Test_isScheduleFile(t *testing.T) {
	t.Parallel()

	t.Run("-schedule で終わる yaml と yml だけを週次の走査とみなす", func(t *testing.T) {
		t.Parallel()
		assert.True(t, isScheduleFile("dir/trivy-fs-schedule.yaml"))
		assert.True(t, isScheduleFile("x-schedule.yml"))
		assert.False(t, isScheduleFile("trivy-fs.yaml"))
		assert.False(t, isScheduleFile("schedule-x.yaml"))
		assert.False(t, isScheduleFile("x-schedule.json"))
		assert.False(t, isScheduleFile("x-schedule"))
	})
}

func Test_notifyShape(t *testing.T) {
	t.Parallel()

	t.Run("名前から形を決め、規則の外の名前は ok を false で返す", func(t *testing.T) {
		t.Parallel()
		for id, want := range map[string]string{"notify-failure": shapeFailure, "notify-failure-license": shapeFailure, "notify-detection": shapeDetection} {
			got, ok := notifyShape(id)
			assert.True(t, ok, id)
			assert.Equal(t, want, got, id)
		}
		for _, id := range []string{"notify", "notify-failures", "notify-detection-x", "alert", "notify-weekly"} {
			_, ok := notifyShape(id)
			assert.False(t, ok, id)
		}
	})
}

func Test_splitAnd(t *testing.T) {
	t.Parallel()

	t.Run("括弧と引用符の外の && でだけ割り、空白を詰める", func(t *testing.T) {
		t.Parallel()
		got, err := splitAnd("always()  &&  contains(fromJSON('[\"a\", \"b\"]'), x == 'c' && 'c' || y) && z == 'p && q || r'")
		require.NoError(t, err)
		assert.Equal(t, []string{"always()", "contains(fromJSON('[\"a\", \"b\"]'), x == 'c' && 'c' || y)", "z == 'p && q || r'"}, got)
	})

	t.Run("積の外の || は落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := splitAnd("a && b || c")
		require.ErrorIs(t, err, errTopLevelOr)
	})

	t.Run("閉じない括弧と引用符と、余分な閉じ括弧は落ちる", func(t *testing.T) {
		t.Parallel()
		for _, expr := range []string{"contains(a && b", "a == 'x", "a) && (b"} {
			_, err := splitAnd(expr)
			require.ErrorIs(t, err, errUnbalanced, expr)
		}
	})
}

func Test_normalizeTerm(t *testing.T) {
	t.Parallel()

	t.Run("引用符の外の空白だけを1つに詰める", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "a == 'x  y' && b", normalizeTerm("  a \t==  'x  y'   &&  b  "))
	})
}

func Test_jobIf(t *testing.T) {
	t.Parallel()

	t.Run("job の if: の式を ${{ }} を外して返す", func(t *testing.T) {
		t.Parallel()
		job := workflow.SplitJobs("jobs:\n  n:\n    needs: s\n    if: ${{  a && b  }}\n").Jobs[0]
		expr, line, ok := jobIf(job)
		assert.True(t, ok)
		assert.Equal(t, "a && b", expr)
		assert.Equal(t, 4, line)
	})

	t.Run("${{ }} で包まない式もそのまま返す", func(t *testing.T) {
		t.Parallel()
		expr, _, ok := jobIf(workflow.SplitJobs("jobs:\n  n:\n    if: a && b\n").Jobs[0])
		assert.True(t, ok)
		assert.Equal(t, "a && b", expr)
	})

	t.Run("step の if: は job の if: として読まない", func(t *testing.T) {
		t.Parallel()
		_, line, ok := jobIf(workflow.SplitJobs("jobs:\n  n:\n    steps:\n      - if: a\n").Jobs[0])
		assert.False(t, ok)
		assert.Equal(t, 2, line, "if: が無ければ job の見出しの行を返す")
	})
}

func Test_ifTerms(t *testing.T) {
	t.Parallel()

	t.Run("if: の積の項を返し、if: が無ければ空を返す", func(t *testing.T) {
		t.Parallel()
		terms, _, err := ifTerms(workflow.SplitJobs("jobs:\n  n:\n    if: ${{ a && b }}\n").Jobs[0])
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, terms)
		terms, line, err := ifTerms(workflow.SplitJobs("jobs:\n  n:\n    needs: s\n").Jobs[0])
		require.NoError(t, err)
		assert.Empty(t, terms)
		assert.Equal(t, 2, line)
	})

	t.Run("割れない式はエラーを返す", func(t *testing.T) {
		t.Parallel()
		_, _, err := ifTerms(workflow.SplitJobs("jobs:\n  n:\n    if: ${{ a || b }}\n").Jobs[0])
		require.ErrorIs(t, err, errTopLevelOr)
	})
}

func Test_jobNeeds(t *testing.T) {
	t.Parallel()

	t.Run("needs の1つの形と列の形を読む", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"scan"}, jobNeeds(workflow.SplitJobs("jobs:\n  n:\n    needs: scan # c\n").Jobs[0]))
		assert.Equal(t, []string{"a", "b"}, jobNeeds(workflow.SplitJobs("jobs:\n  n:\n    needs: [a, 'b']\n").Jobs[0]))
		assert.Empty(t, jobNeeds(workflow.SplitJobs("jobs:\n  n:\n    runs-on: x\n").Jobs[0]))
	})
}

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

const callWithOutputs = `on:
  workflow_dispatch:
  workflow_call:
    # sample:begin
    inputs:
      remove_samples:
        type: boolean
    # sample:end
    outputs:
      a-status:
        description: x
        value: ${{ jobs.j.outputs.a }}

      count:
        value: ${{ jobs.j.outputs.count }}
    secrets:
      token:
        required: true

jobs:
  j:
    outputs:
      not-this-status: x
`

// editorconfig-checker-enable

func Test_workflowCallOutputs(t *testing.T) {
	t.Parallel()

	t.Run("workflow_call の outputs の鍵だけを読み、job の outputs を読まない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{aStatus, "count"}, workflowCallOutputs(callWithOutputs))
	})

	t.Run("workflow_call が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, workflowCallOutputs("on:\n  push:\njobs:\n  j:\n    outputs:\n      x-status: y\n"))
	})
}

func Test_outputsUnder(t *testing.T) {
	t.Parallel()

	t.Run("outputs の直下の鍵を読み、鍵の桁より浅い行で止まる", func(t *testing.T) {
		t.Parallel()
		lines := strings.Split("    inputs:\n      i:\n    outputs:\n      a:\n        value: x\n      b:\n  other:\n    outputs:\n      c:\n", "\n")
		assert.Equal(t, []string{"a", "b"}, outputsUnder(lines, 2))
	})

	t.Run("outputs が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, outputsUnder(strings.Split("    inputs:\n      i:\njobs:\n", "\n"), 2))
	})
}

func Test_statusOutputs(t *testing.T) {
	t.Parallel()

	jobsOf := func(src string) map[string]workflow.Job {
		m := map[string]workflow.Job{}
		for _, j := range workflow.SplitJobs(src).Jobs {
			m[j.ID] = j
		}
		return m
	}

	t.Run("呼んだ workflow の -status で終わる outputs を昇順で返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "c.yaml"), []byte(strings.Replace(callWithOutputs, "      count:", "      0-status:\n        value: x\n      count:", 1)), 0o600))
		got, err := statusOutputs(dir, jobsOf("jobs:\n  scan:\n    uses: './.github/workflows/c.yaml'\n"), "scan")
		require.NoError(t, err)
		assert.Equal(t, []string{"0-status", aStatus}, got)
	})

	t.Run("workflow を呼ばない job は status を持たない", func(t *testing.T) {
		t.Parallel()
		got, err := statusOutputs(t.TempDir(), jobsOf("jobs:\n  scan:\n    uses: actions/x@v1\n    runs-on: y\n"), "scan")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("名指した job が無いか、呼んだ先を読めなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := statusOutputs(t.TempDir(), jobsOf("jobs:\n  scan:\n    runs-on: y\n"), "other")
		require.ErrorIs(t, err, errNeedsNotJob)
		_, err = statusOutputs(t.TempDir(), jobsOf("jobs:\n  scan:\n    uses: ./.github/workflows/none.yaml\n"), "scan")
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_failureCandidates(t *testing.T) {
	t.Parallel()

	t.Run("status が無ければ job の result を見る1つを返す", func(t *testing.T) {
		t.Parallel()
		got := failureCandidates("s", nil)
		require.Len(t, got, 1)
		assert.Equal(t, []string{termAlways, termSchedule, `contains(fromJSON('["failure", "cancelled"]'), needs.s.result)`}, got[0].terms)
		assert.Equal(t, "s", got[0].needs)
		assert.Empty(t, got[0].status)
	})

	t.Run("status ごとに、取り消し・status・result の順で見る1つを返す", func(t *testing.T) {
		t.Parallel()
		got := failureCandidates("s", []string{aStatus, "b-status"})
		require.Len(t, got, 2)
		assert.Equal(t, `contains(fromJSON('["failure", "cancelled"]'), needs.s.result == 'cancelled' && 'cancelled' || needs.s.outputs.b-status || needs.s.result)`, got[1].terms[2])
		assert.Equal(t, "b-status", got[1].status)
	})
}

func Test_detectionCandidates(t *testing.T) {
	t.Parallel()

	t.Run("status が無ければ schedule と件数の3項", func(t *testing.T) {
		t.Parallel()
		got := detectionCandidates("s", nil)
		require.Len(t, got, 1)
		assert.Equal(t, []string{termSchedule, "needs.s.outputs.count != ''", "needs.s.outputs.count != '0'"}, got[0].terms)
	})

	t.Run("status があれば、取り消しでないことと status の success を足す", func(t *testing.T) {
		t.Parallel()
		got := detectionCandidates("s", []string{aStatus})
		require.Len(t, got, 1)
		assert.Equal(t, []string{termAlways, termSchedule, "needs.s.result != 'cancelled'", "needs.s.outputs.a-status == 'success'",
			"needs.s.outputs.count != ''", "needs.s.outputs.count != '0'"}, got[0].terms)
		assert.Equal(t, aStatus, got[0].status)
	})
}

func Test_shapeCandidates(t *testing.T) {
	t.Parallel()

	t.Run("形に応じて failure か検出の候補を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, failureCandidates("s", nil), shapeCandidates(shapeFailure, "s", nil))
		assert.Equal(t, detectionCandidates("s", nil), shapeCandidates(shapeDetection, "s", nil))
	})
}

func Test_jobCandidates(t *testing.T) {
	t.Parallel()

	t.Run("needs ごとに候補を集め、status の覚えを埋める", func(t *testing.T) {
		t.Parallel()
		split := workflow.SplitJobs("jobs:\n  a:\n    runs-on: x\n  b:\n    runs-on: x\n  n:\n    needs: [a, b]\n")
		jobs := map[string]workflow.Job{}
		for _, j := range split.Jobs {
			jobs[j.ID] = j
		}
		statusesOf := map[string][]string{}
		got, err := jobCandidates(t.TempDir(), shapeFailure, split.Jobs[2], jobs, statusesOf)
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, "a", got[0].needs)
		assert.Equal(t, "b", got[1].needs)
		assert.Contains(t, statusesOf, "a")
		assert.Contains(t, statusesOf, "b")
	})

	t.Run("needs の job が無ければエラー", func(t *testing.T) {
		t.Parallel()
		split := workflow.SplitJobs("jobs:\n  n:\n    needs: a\n")
		_, err := jobCandidates(t.TempDir(), shapeFailure, split.Jobs[0], map[string]workflow.Job{}, map[string][]string{})
		require.ErrorIs(t, err, errNeedsNotJob)
	})
}

func Test_checkNotifyJob(t *testing.T) {
	t.Parallel()

	split := workflow.SplitJobs("jobs:\n  scan:\n    runs-on: x\n" +
		"  notify-failure:\n    needs: scan\n    if: ${{ always() && github.event_name == 'schedule' && contains(fromJSON('[\"failure\", \"cancelled\"]'), needs.scan.result) }}\n" +
		"  notify-detection:\n    if: ${{ a || b }}\n" +
		"  notify-failure-x:\n    if: ${{ always() }}\n")
	jobs := map[string]workflow.Job{}
	for _, j := range split.Jobs {
		jobs[j.ID] = j
	}

	t.Run("形に合えば違反は無く、status の無い候補は覆いの鍵を返さない", func(t *testing.T) {
		t.Parallel()
		used, findings := checkNotifyJob("p", t.TempDir(), split.Jobs[1], jobs, map[string][]string{})
		assert.Empty(t, findings)
		assert.Empty(t, used)
	})

	t.Run("割れない if: は if: の行で報告する", func(t *testing.T) {
		t.Parallel()
		_, findings := checkNotifyJob("p", t.TempDir(), split.Jobs[2], jobs, map[string][]string{})
		require.Len(t, findings, 1)
		assert.Equal(t, 8, findings[0].Line)
		assert.Contains(t, findings[0].Message, "job notify-detection の if: を項に割れません")
	})

	t.Run("needs の無い通知は照らせないと報告する", func(t *testing.T) {
		t.Parallel()
		_, findings := checkNotifyJob("p", t.TempDir(), split.Jobs[3], jobs, map[string][]string{})
		require.Len(t, findings, 1)
		assert.Contains(t, findings[0].Message, "needs で呼んだ job を名指していない")
	})
}

func Test_mismatchMessage(t *testing.T) {
	t.Parallel()

	t.Run("実際の項と、形が許す項の集合を並べる", func(t *testing.T) {
		t.Parallel()
		msg := mismatchMessage("n", shapeFailure, []string{"a", "b"}, []candidate{{terms: []string{"x", "y"}}, {terms: []string{"z"}}})
		assert.Equal(t, "job n の if: の項（a && b）が failure の通知の形に合いません。README.md の「通知の起動条件」の形は次のどれかです: x && y / z", msg)
	})

	t.Run("候補が無ければ needs が無いと報告する", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, mismatchMessage("n", shapeDetection, nil, nil), "job n は needs で呼んだ job を名指していないので、検出 の通知")
	})
}

func Test_coverageFindings(t *testing.T) {
	t.Parallel()

	t.Run("status ごとにちょうど1つの failure の通知を求める", func(t *testing.T) {
		t.Parallel()
		statusesOf := map[string][]string{"s": {aStatus, "b-status", "c-status"}, "t": nil}
		covered := map[string][]string{"s\x00a-status": {"n1"}, "s\x00c-status": {"n2", "n3"}}
		got := coverageFindings("p", statusesOf, covered)
		require.Len(t, got, 2)
		assert.Contains(t, got[0].Message, "s が出す b-status を見る failure の通知がありません")
		assert.Contains(t, got[1].Message, "s が出す c-status を見る failure の通知が 2 件あります（n2・n3）")
	})
}

func Test_sameSet(t *testing.T) {
	t.Parallel()

	t.Run("並びを問わず、重複も含めて同じかを返す", func(t *testing.T) {
		t.Parallel()
		assert.True(t, sameSet([]string{"a", "b"}, []string{"b", "a"}))
		assert.False(t, sameSet([]string{"a", "a"}, []string{"a", "b"}))
		assert.False(t, sameSet([]string{"a"}, []string{"a", "b"}))
		assert.True(t, sameSet(nil, []string{}))
	})
}

func Test_slicesSorted(t *testing.T) {
	t.Parallel()

	t.Run("元を変えずに昇順の写しを返す", func(t *testing.T) {
		t.Parallel()
		in := []string{"b", "a"}
		assert.Equal(t, []string{"a", "b"}, slicesSorted(in))
		assert.Equal(t, []string{"b", "a"}, in)
	})
}

func Test_sortedJobKeys(t *testing.T) {
	t.Parallel()

	t.Run("鍵を昇順で返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a", "b"}, sortedJobKeys(map[string][]string{"b": nil, "a": nil}))
	})
}

func Test_needsRef(t *testing.T) {
	t.Parallel()

	t.Run("needs の job の欄を指す式を組む", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "needs.scan.outputs.a-status", needsRef("scan", "outputs.a-status"))
	})
}
