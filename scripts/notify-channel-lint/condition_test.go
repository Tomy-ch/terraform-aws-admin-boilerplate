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
		want       []string
	}{
		{"検出の通知から FS の status の項を消すと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.outputs.trivy-fs-status == 'success' && ", "")
			}, []string{detectionMismatch}},
		{"検出の通知から取り消しでないことの項を消すと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.result != 'cancelled' && ", "")
			}, []string{detectionMismatch}},
		{"検出の通知の if: ごと消すと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string { return replaceOnce(t, trivyDetectionIf, "") },
			[]string{"job notify-detection の if: の項（）が 検出 の通知の形に合いません"}},
		{"検出の通知に項を足すと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.outputs.count != '0' }}", "needs.scan.outputs.count != '0' && false }}")
			}, []string{"&& false"}},
		{"検出の通知が別の検査の status を見ると落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.outputs.trivy-fs-status == 'success'", "needs.scan.outputs.trivy-license-status == 'success'")
			}, []string{detectionMismatch}},
		{"検出の通知の if: を次の行へ続けると落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.outputs.count != '0' }}\n", "needs.scan.outputs.count != '0' }}\n      && false\n")
			}, []string{"job notify-detection の if: を項に割れません", "1行の式で"}},
		{"license の失敗の通知を消すと status の覆いが落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string { return replaceOnce(t, licenseJob, "") },
			[]string{"scan が出す trivy-license-status を見る failure の通知がありません"}},
		{"失敗の通知が見る status を入れ替えると落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return func(body string) string {
					body = replaceOnce(t, "needs.scan.outputs.trivy-fs-status || needs.scan.result", "needs.scan.outputs.SWAP || needs.scan.result")(body)
					body = replaceOnce(t, "needs.scan.outputs.trivy-license-status || needs.scan.result", "needs.scan.outputs.trivy-fs-status || needs.scan.result")(body)
					return replaceOnce(t, "needs.scan.outputs.SWAP", "needs.scan.outputs.trivy-license-status")(body)
				}
			}, []string{"job notify-failure の if: の項", "job notify-failure-license の if: の項"}},
		{"trufflehog の失敗の通知を job の result だけに縮めると落ちる", "secret-scan-schedule.yaml",
			func(t *testing.T) func(string) string { return replaceOnce(t, trufflehogR, "needs.scan.result") },
			[]string{"job notify-failure-trufflehog の if: の項"}},
		{"週次の走査の通知をすべて消しても、呼んだ検査の status の覆いが落ちる", "secret-scan-schedule.yaml",
			func(t *testing.T) func(string) string {
				return func(body string) string {
					i := strings.Index(body, "  notify-failure:")
					require.Positive(t, i)
					return body[:i]
				}
			}, []string{"scan が出す secret-scan-status を見る failure の通知がありません", "scan が出す trufflehog-status を見る failure の通知がありません"}},
		{"status の無い検査の失敗の通知を消すと落ちる", "zizmor-schedule.yaml",
			func(t *testing.T) func(string) string {
				return func(body string) string {
					i := strings.Index(body, "  notify-failure:")
					require.Positive(t, i)
					return body[:i]
				}
			}, []string{"scan の失敗を見る failure の通知がありません"}},
		{"status の無い検出の通知に always() を足すと落ちる", "govulncheck-schedule.yaml",
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "if: ${{ github.event_name == 'schedule' && needs.scan.outputs.count", "if: ${{ always() && github.event_name == 'schedule' && needs.scan.outputs.count")
			}, []string{detectionMismatch}},
		{"失敗の通知の名前と見る status が食い違うと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "  notify-failure-license:", "  notify-failure-fs:")
			}, []string{"job notify-failure-fs の if: の項", "scan が出す trivy-license-status を見る failure の通知がありません"}},
	}
	for _, m := range mutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			res := checkAll(t, realTree(t, m.file, m.mutate(t)))
			require.NotEmpty(t, res.findings)
			for _, w := range m.want {
				assert.Contains(t, messages(res.findings), w)
			}
			for _, f := range res.findings {
				assert.Equal(t, m.file, filepath.Base(f.File), "違反は書き換えた workflow で報告する")
			}
		})
	}

	t.Run("呼んだ workflow の outputs の鍵を引用符で包んでも status として読む", func(t *testing.T) {
		t.Parallel()
		dir := realTree(t, "trivy-fs.yaml", replaceOnce(t, "      trivy-license-status:\n", "      'trivy-license-status':\n"))
		res := checkAll(t, dir)
		assert.Empty(t, res.findings, messages(res.findings))
		raw, err := os.ReadFile(filepath.Join(dir, trivyFSSchedule))
		require.NoError(t, err)
		path := filepath.Join(dir, trivyFSSchedule)
		got := checkSchedule(path, workflow.SplitJobs(strings.Replace(string(raw), licenseJob, "", 1)))
		assert.Contains(t, messages(got.findings), "trivy-license-status を見る failure の通知がありません")
	})

	t.Run("項を並べ替えても通る", func(t *testing.T) {
		t.Parallel()
		reordered := "    if: ${{ needs.scan.outputs.count != '0' && needs.scan.outputs.trivy-fs-status == 'success' && github.event_name == 'schedule' && needs.scan.outputs.count != ''  &&  needs.scan.result != 'cancelled' && always() }}\n"
		res := checkAll(t, realTree(t, trivyFSSchedule, replaceOnce(t, trivyDetectionIf, reordered)))
		assert.Empty(t, res.findings, messages(res.findings))
		assert.Equal(t, 10, res.checked)
	})

	for _, id := range []string{"alert", "notify-weekly", "notify-detection-extra", "notify-failure-"} {
		t.Run("新しい週次の走査で通知の job の名前が規則の外（"+id+"）なら落ちる", func(t *testing.T) {
			t.Parallel()
			dir := realTree(t, "notify.yaml", func(s string) string { return s + "\n" })
			path := filepath.Join(dir, newScheduleFile)
			res := checkSchedule(path, workflow.SplitJobs(newSchedule(id)))
			require.Len(t, res.findings, 2, messages(res.findings))
			assert.Contains(t, res.findings[0].Message, "job "+id+" は notify.yaml を呼びますが、名前が")
			assert.Equal(t, 4, res.findings[0].Line, "違反は job の見出しの行で報告する")
			assert.Contains(t, res.findings[1].Message, "scan の失敗を見る failure の通知がありません")
			assert.Equal(t, 1, res.checked)
		})
	}

	t.Run("新しい週次の走査で規則の名前の通知は照らして通る", func(t *testing.T) {
		t.Parallel()
		dir := realTree(t, "notify.yaml", func(s string) string { return s + "\n" })
		res := checkSchedule(filepath.Join(dir, newScheduleFile), workflow.SplitJobs(newSchedule(failureJob)))
		assert.Empty(t, res.findings, messages(res.findings))
		assert.Equal(t, 1, res.checked)
	})

	t.Run("呼んだ workflow を読めなければ落ちる", func(t *testing.T) {
		t.Parallel()
		res := checkSchedule(filepath.Join(t.TempDir(), newScheduleFile), workflow.SplitJobs(newSchedule(failureJob)))
		require.Len(t, res.findings, 1)
		assert.Contains(t, res.findings[0].Message, "scan が呼ぶ ./.github/workflows/zizmor.yaml の読み取り")
		assert.Equal(t, 2, res.findings[0].Line, "違反は呼んだ job の見出しの行で報告する")
	})

	t.Run("needs が名指す job が無ければ落ちる", func(t *testing.T) {
		t.Parallel()
		dir := realTree(t, "notify.yaml", func(s string) string { return s + "\n" })
		src := strings.Replace(newSchedule(failureJob), "needs: scan", "needs: other", 1)
		res := checkSchedule(filepath.Join(dir, newScheduleFile), workflow.SplitJobs(src))
		assert.Contains(t, messages(res.findings), "needs が名指す job がこの workflow にありません")
	})

	t.Run("needs を複数行に書くと落ちる", func(t *testing.T) {
		t.Parallel()
		dir := realTree(t, "notify.yaml", func(s string) string { return s + "\n" })
		src := strings.Replace(newSchedule(failureJob), "needs: scan", "needs: [scan,\n      other]", 1)
		res := checkSchedule(filepath.Join(dir, newScheduleFile), workflow.SplitJobs(src))
		assert.Contains(t, messages(res.findings), "needs: は `needs: <job>` か")
	})

	t.Run("notify.yaml を呼ばない job だけなら通知は数えず、その失敗の覆いが無いと落ちる", func(t *testing.T) {
		t.Parallel()
		res := checkSchedule("x-schedule.yaml", workflow.SplitJobs("jobs:\n  scan:\n    runs-on: y\n"))
		assert.Zero(t, res.checked)
		require.Len(t, res.findings, 1)
		assert.Contains(t, res.findings[0].Message, "scan の失敗を見る failure の通知がありません")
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
		assert.Contains(t, out, "2 件の違反")
		assert.Contains(t, out, "job notify-failure の if: の項")
		assert.Contains(t, out, "scan の失敗を見る failure の通知がありません")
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

	t.Run("名前から形と検査の名前を決める", func(t *testing.T) {
		t.Parallel()
		for id, want := range map[string][2]string{
			failureJob: {shapeFailure, ""}, "notify-failure-license": {shapeFailure, "license"}, detectionJob: {shapeDetection, ""},
		} {
			shape, check, ok := notifyShape(id)
			assert.True(t, ok, id)
			assert.Equal(t, want, [2]string{shape, check}, id)
		}
	})

	t.Run("規則の外の名前は ok を false で返す", func(t *testing.T) {
		t.Parallel()
		for _, id := range []string{"notify", "notify-failure-", "notify-failures", "notify-detection-x", "alert", "notify-weekly"} {
			_, _, ok := notifyShape(id)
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

func Test_indentOf(t *testing.T) {
	t.Parallel()

	t.Run("先頭の空白の幅を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 4, indentOf("    a: b"))
		assert.Zero(t, indentOf("a"))
	})
}

func Test_jobIf(t *testing.T) {
	t.Parallel()

	t.Run("job の if: の式を ${{ }} を外して返す", func(t *testing.T) {
		t.Parallel()
		expr, line, ok, err := jobIf(workflow.SplitJobs("jobs:\n  n:\n    needs: s\n    if: ${{  a && b  }}\n    uses: x\n").Jobs[0])
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "a && b", expr)
		assert.Equal(t, 4, line)
	})

	t.Run("${{ }} で包まない式もそのまま返す", func(t *testing.T) {
		t.Parallel()
		expr, _, ok, err := jobIf(workflow.SplitJobs("jobs:\n  n:\n    if: a && b\n").Jobs[0])
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "a && b", expr)
	})

	t.Run("次の行へ続く書き方は読まずにエラーを返す", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{
			"jobs:\n  n:\n    if: a\n      && false\n",
			"jobs:\n  n:\n    if: a\n\n      && false\n",
			"jobs:\n  n:\n    if: >-\n      a\n",
			"jobs:\n  n:\n    if: |\n      a\n",
			"jobs:\n  n:\n    if:\n      a\n",
		} {
			_, line, ok, err := jobIf(workflow.SplitJobs(src).Jobs[0])
			require.ErrorIs(t, err, errMultilineIf, src)
			assert.True(t, ok)
			assert.Equal(t, 3, line)
		}
	})

	t.Run("step の if: は job の if: として読まない", func(t *testing.T) {
		t.Parallel()
		_, line, ok, err := jobIf(workflow.SplitJobs("jobs:\n  n:\n    steps:\n      - if: a\n").Jobs[0])
		require.NoError(t, err)
		assert.False(t, ok)
		assert.Equal(t, 2, line, "if: が無ければ job の見出しの行を返す")
	})
}

func Test_continues(t *testing.T) {
	t.Parallel()

	t.Run("空行を飛ばした次の行が鍵より深いかを返す", func(t *testing.T) {
		t.Parallel()
		lines := func(s ...string) []workflow.Line {
			out := make([]workflow.Line, 0, len(s))
			for i, x := range s {
				out = append(out, workflow.Line{Number: i, Text: x})
			}
			return out
		}
		assert.True(t, continues(lines("", "      x")))
		assert.False(t, continues(lines("    uses: x")))
		assert.False(t, continues(nil))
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

	t.Run("割れない式と読めない if: はエラーを返す", func(t *testing.T) {
		t.Parallel()
		_, _, err := ifTerms(workflow.SplitJobs("jobs:\n  n:\n    if: ${{ a || b }}\n").Jobs[0])
		require.ErrorIs(t, err, errTopLevelOr)
		_, _, err = ifTerms(workflow.SplitJobs("jobs:\n  n:\n    if: >-\n      a\n").Jobs[0])
		require.ErrorIs(t, err, errMultilineIf)
	})
}

func Test_jobNeeds(t *testing.T) {
	t.Parallel()

	t.Run("needs の1つの形と列の形を読む", func(t *testing.T) {
		t.Parallel()
		for src, want := range map[string][]string{
			"jobs:\n  n:\n    needs: scan # c\n":   {"scan"},
			"jobs:\n  n:\n    needs: [a, 'b']\n":   {"a", "b"},
			"jobs:\n  n:\n    runs-on: x\n":        nil,
			"jobs:\n  n:\n    needs: s\n    if: x": {"s"},
		} {
			got, err := jobNeeds(workflow.SplitJobs(src).Jobs[0])
			require.NoError(t, err, src)
			assert.Equal(t, want, got, src)
		}
	})

	t.Run("1行で読めない needs はエラーを返す", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{
			"jobs:\n  n:\n    needs:\n      - a\n",
			"jobs:\n  n:\n    needs: [a,\n      b]\n",
			"jobs:\n  n:\n    needs: [a\n",
			"jobs:\n  n:\n    needs: {a: b}\n",
		} {
			_, err := jobNeeds(workflow.SplitJobs(src).Jobs[0])
			require.ErrorIs(t, err, errUnreadableNeeds, src)
		}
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
        outputs:
          deep-status: x
    # sample:end
    outputs:
      a-status:
        description: x
        value: ${{ jobs.j.outputs.a }}

      "count":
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

	t.Run("workflow_call の直下の outputs の鍵だけを読み、深い outputs と job の outputs を読まない", func(t *testing.T) {
		t.Parallel()
		got, err := workflowCallOutputs(callWithOutputs)
		require.NoError(t, err)
		assert.Equal(t, []string{aStatus, "count"}, got)
	})

	t.Run("workflow_call が無ければ空", func(t *testing.T) {
		t.Parallel()
		got, err := workflowCallOutputs("on:\n  push:\njobs:\n  j:\n    outputs:\n      x-status: y\n")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("フローの形の workflow_call と outputs は読めない", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{"on:\n  workflow_call: {outputs: {a-status: x}}\n", "on:\n  workflow_call:\n    outputs: {a-status: x}\n"} {
			_, err := workflowCallOutputs(src)
			require.ErrorIs(t, err, errUnreadableOutput, src)
		}
	})
}

func Test_outputsUnder(t *testing.T) {
	t.Parallel()

	t.Run("直下の outputs の直下の鍵を読み、鍵の桁より浅い行で止まる", func(t *testing.T) {
		t.Parallel()
		lines := strings.Split("    inputs:\n      i:\n    outputs:\n      a:\n        value: x\n      'b':\n  other:\n    outputs:\n      c:\n", "\n")
		got, err := outputsUnder(lines, 2)
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, got)
	})

	t.Run("outputs が無ければ空", func(t *testing.T) {
		t.Parallel()
		got, err := outputsUnder(strings.Split("    inputs:\n      i:\njobs:\n", "\n"), 2)
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}

func Test_childBlock(t *testing.T) {
	t.Parallel()

	t.Run("鍵より深い行が続く範囲を、空行とコメントでは切らずに返す", func(t *testing.T) {
		t.Parallel()
		lines := []string{"    a:", "", "# c", "    b:", "  c:", "    d:"}
		assert.Equal(t, lines[:4], childBlock(lines, 2))
		assert.Equal(t, lines, childBlock(lines, 0))
	})
}

func Test_mappingKeys(t *testing.T) {
	t.Parallel()

	t.Run("最も浅い桁の鍵を、引用符を外して返す", func(t *testing.T) {
		t.Parallel()
		got, err := mappingKeys([]string{"  # c", "  a:", "    deep: x", "  \"b\": x", "  'c' :"})
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b", "c"}, got)
	})

	t.Run("その桁で鍵として読めない行があればエラー", func(t *testing.T) {
		t.Parallel()
		_, err := mappingKeys([]string{"  a:", "  - b"})
		require.ErrorIs(t, err, errUnreadableOutput)
	})
}

func Test_keyName(t *testing.T) {
	t.Parallel()

	t.Run("引用符の有無を問わず鍵の名前を返す", func(t *testing.T) {
		t.Parallel()
		for line, want := range map[string]string{"a:": "a", `"b c":`: "b c", "'d':": "d"} {
			assert.Equal(t, want, keyName(mappingKey.FindStringSubmatch(line)), line)
		}
	})
}

func Test_statusOutputs(t *testing.T) {
	t.Parallel()

	job := func(src string) workflow.Job { return workflow.SplitJobs(src).Jobs[0] }

	t.Run("呼んだ workflow の -status で終わる outputs を昇順で返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "c.yaml"), []byte(strings.Replace(callWithOutputs, "      \"count\":", "      0-status:\n        value: x\n      \"count\":", 1)), 0o600))
		got, err := statusOutputs(dir, job("jobs:\n  scan:\n    uses: './.github/workflows/c.yaml'\n"))
		require.NoError(t, err)
		assert.Equal(t, []string{"0-status", aStatus}, got)
	})

	t.Run("同じリポジトリの workflow を呼ばない job は status を持たない", func(t *testing.T) {
		t.Parallel()
		got, err := statusOutputs(t.TempDir(), job("jobs:\n  scan:\n    uses: actions/x@v1\n    runs-on: y\n"))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("呼んだ先を読めないか、outputs を読めなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := statusOutputs(t.TempDir(), job("jobs:\n  scan:\n    uses: ./.github/workflows/none.yaml\n"))
		require.ErrorIs(t, err, os.ErrNotExist)
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "c.yaml"), []byte("on:\n  workflow_call:\n    outputs: {a-status: x}\n"), 0o600))
		_, err = statusOutputs(dir, job("jobs:\n  scan:\n    uses: ./.github/workflows/c.yaml\n"))
		require.ErrorIs(t, err, errUnreadableOutput)
	})
}

func Test_bindStatus(t *testing.T) {
	t.Parallel()

	statuses := []string{"trivy-fs-status", "trivy-license-status"}

	t.Run("検査の名前のある通知はその status を、無い通知は残りの1つを見る", func(t *testing.T) {
		t.Parallel()
		got, err := bindStatus("license", statuses, []string{"license"})
		require.NoError(t, err)
		assert.Equal(t, "trivy-license-status", got)
		got, err = bindStatus("", statuses, []string{"license"})
		require.NoError(t, err)
		assert.Equal(t, "trivy-fs-status", got)
	})

	t.Run("status が無ければ空", func(t *testing.T) {
		t.Parallel()
		got, err := bindStatus("x", nil, []string{"x"})
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("1つに決まらなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := bindStatus("", statuses, nil)
		require.ErrorIs(t, err, errStatusBinding)
		_, err = bindStatus("other", statuses, []string{"other"})
		require.ErrorIs(t, err, errStatusBinding)
	})
}

func Test_statusOf(t *testing.T) {
	t.Parallel()

	t.Run("<検査>-status か -<検査>-status で終わる status だけを検査のものとみなす", func(t *testing.T) {
		t.Parallel()
		assert.True(t, statusOf("trufflehog", "trufflehog-status"))
		assert.True(t, statusOf("license", "trivy-license-status"))
		assert.False(t, statusOf("license", "trivylicense-status"))
		assert.False(t, statusOf("fs", "trivy-license-status"))
	})
}

func Test_claimed(t *testing.T) {
	t.Parallel()

	t.Run("どれかの検査の status かを返す", func(t *testing.T) {
		t.Parallel()
		assert.True(t, claimed("trivy-license-status", []string{"x", "license"}))
		assert.False(t, claimed("trivy-fs-status", []string{"license"}))
	})
}

func Test_failureCandidate(t *testing.T) {
	t.Parallel()

	t.Run("status が無ければ job の result を見る", func(t *testing.T) {
		t.Parallel()
		got := failureCandidate("s", "")
		assert.Equal(t, []string{termAlways, termSchedule, `contains(fromJSON('["failure", "cancelled"]'), needs.s.result)`}, got.terms)
		assert.Equal(t, "s", got.needs)
		assert.Empty(t, got.status)
	})

	t.Run("status があれば取り消し・status・result の順で見る", func(t *testing.T) {
		t.Parallel()
		got := failureCandidate("s", "b-status")
		assert.Equal(t, `contains(fromJSON('["failure", "cancelled"]'), needs.s.result == 'cancelled' && 'cancelled' || needs.s.outputs.b-status || needs.s.result)`, got.terms[2])
		assert.Equal(t, "b-status", got.status)
	})
}

func Test_detectionCandidate(t *testing.T) {
	t.Parallel()

	t.Run("status が無ければ schedule と件数の3項", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{termSchedule, "needs.s.outputs.count != ''", "needs.s.outputs.count != '0'"}, detectionCandidate("s", "").terms)
	})

	t.Run("status があれば、取り消しでないことと status の success を足す", func(t *testing.T) {
		t.Parallel()
		got := detectionCandidate("s", aStatus)
		assert.Equal(t, []string{termAlways, termSchedule, "needs.s.result != 'cancelled'", "needs.s.outputs.a-status == 'success'",
			"needs.s.outputs.count != ''", "needs.s.outputs.count != '0'"}, got.terms)
		assert.Equal(t, aStatus, got.status)
	})
}

func Test_classifyJobs(t *testing.T) {
	t.Parallel()

	t.Run("通知とそれ以外に分け、検査の名前と status を集める", func(t *testing.T) {
		t.Parallel()
		split := workflow.SplitJobs("jobs:\n  scan:\n    runs-on: y\n  notify-failure-x:\n    uses: ./.github/workflows/notify.yaml\n  alert:\n    uses: ./.github/workflows/notify.yaml\n")
		sj, findings := classifyJobs("p", t.TempDir(), split.Jobs)
		assert.Empty(t, findings)
		require.Len(t, sj.notify, 2)
		assert.Equal(t, []string{"x"}, sj.checks)
		assert.Equal(t, map[string][]string{"scan": nil}, sj.statusesOf)
	})

	t.Run("呼んだ先を読めなければ、その job の行で報告する", func(t *testing.T) {
		t.Parallel()
		split := workflow.SplitJobs("jobs:\n  scan:\n    uses: ./.github/workflows/none.yaml\n")
		_, findings := classifyJobs("p", t.TempDir(), split.Jobs)
		require.Len(t, findings, 1)
		assert.Equal(t, 2, findings[0].Line)
	})
}

func Test_jobCandidates(t *testing.T) {
	t.Parallel()

	sj := scheduleJobs{statusesOf: map[string][]string{"a": nil, "b": {"x-status", "y-status"}}, checks: []string{"y"}}

	t.Run("needs ごとに、名前が決める status の候補を集める", func(t *testing.T) {
		t.Parallel()
		job := workflow.SplitJobs("jobs:\n  n:\n    needs: [a, b]\n").Jobs[0]
		got, err := jobCandidates(shapeFailure, "", job, sj)
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, failureCandidate("a", ""), got[0])
		assert.Equal(t, failureCandidate("b", "x-status"), got[1])
		got, err = jobCandidates(shapeDetection, "y", job, sj)
		require.NoError(t, err)
		assert.Equal(t, detectionCandidate("b", "y-status"), got[1])
	})

	t.Run("needs の job が無いか、status が決まらないか、needs を読めなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := jobCandidates(shapeFailure, "", workflow.SplitJobs("jobs:\n  n:\n    needs: c\n").Jobs[0], sj)
		require.ErrorIs(t, err, errNeedsNotJob)
		_, err = jobCandidates(shapeFailure, "z", workflow.SplitJobs("jobs:\n  n:\n    needs: b\n").Jobs[0], sj)
		require.ErrorIs(t, err, errStatusBinding)
		_, err = jobCandidates(shapeFailure, "", workflow.SplitJobs("jobs:\n  n:\n    needs:\n      - a\n").Jobs[0], sj)
		require.ErrorIs(t, err, errUnreadableNeeds)
	})
}

func Test_checkNotifyJob(t *testing.T) {
	t.Parallel()

	split := workflow.SplitJobs("jobs:\n" +
		"  notify-failure:\n    needs: scan\n    if: ${{ always() && github.event_name == 'schedule' && contains(fromJSON('[\"failure\", \"cancelled\"]'), needs.scan.result) }}\n" +
		"  notify-detection:\n    if: ${{ a || b }}\n" +
		"  notify-failure-x:\n    if: ${{ always() }}\n" +
		"  notify-detection-y:\n    needs: scan\n")
	sj := scheduleJobs{statusesOf: map[string][]string{"scan": nil}}

	t.Run("failure の形に合えば違反は無く、見ている job を返す", func(t *testing.T) {
		t.Parallel()
		key, findings := checkNotifyJob("p", split.Jobs[0], sj)
		assert.Empty(t, findings)
		assert.Equal(t, "scan\x00", key)
	})

	t.Run("割れない if: は if: の行で報告する", func(t *testing.T) {
		t.Parallel()
		_, findings := checkNotifyJob("p", split.Jobs[1], sj)
		require.Len(t, findings, 1)
		assert.Equal(t, 6, findings[0].Line)
		assert.Contains(t, findings[0].Message, "job notify-detection の if: を項に割れません")
	})

	t.Run("needs の無い通知は照らせないと報告する", func(t *testing.T) {
		t.Parallel()
		_, findings := checkNotifyJob("p", split.Jobs[2], sj)
		require.Len(t, findings, 1)
		assert.Contains(t, findings[0].Message, "needs で呼んだ job を名指していない")
	})

	t.Run("規則の外の名前は job の見出しの行で報告する", func(t *testing.T) {
		t.Parallel()
		_, findings := checkNotifyJob("p", split.Jobs[3], sj)
		require.Len(t, findings, 1)
		assert.Equal(t, 9, findings[0].Line)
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

	t.Run("status ごとに、status が無ければ job ごとに、ちょうど1つの failure の通知を求める", func(t *testing.T) {
		t.Parallel()
		statusesOf := map[string][]string{"s": {aStatus, "b-status", "c-status"}, "t": nil, "u": nil}
		covered := map[string][]string{"s\x00a-status": {"n1"}, "s\x00c-status": {"n2", "n3"}, "u\x00": {"n4"}}
		got := coverageFindings("p", statusesOf, covered)
		require.Len(t, got, 3)
		assert.Contains(t, got[0].Message, "s が出す b-status を見る failure の通知がありません")
		assert.Contains(t, got[1].Message, "s が出す c-status を見る failure の通知が 2 件あります（n2・n3）")
		assert.Contains(t, got[2].Message, "t の失敗を見る failure の通知がありません")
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
