package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/workflow"
)

const (
	trivyFSSchedule   = "trivy-fs-schedule.yaml"
	secretSchedule    = "secret-scan-schedule.yaml"
	newScheduleFile   = "new-schedule.yaml"
	detectionMismatch = "job notify-detection の if: の項"
	aStatus           = "a-status"
	notifyUses        = "    uses: ./.github/workflows/notify.yaml\n    secrets:\n"
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

func failureIf(j, s string) string {
	r := "needs." + j + ".result"
	if s != "" {
		r = "needs." + j + ".result == 'cancelled' && 'cancelled' || needs." + j + ".outputs." + s + " || needs." + j + ".result"
	}
	return "    if: ${{ always() && github.event_name == 'schedule' && contains(fromJSON('[\"failure\", \"cancelled\"]'), " + r + ") }}\n"
}

func notifyJob(id, j, ifLine string) string {
	return "  " + id + ":\n    needs: " + j + "\n" + ifLine + notifyUses + securitySecret
}

func callee(outputs ...string) string {
	var b strings.Builder
	b.WriteString("on:\n  workflow_call:\n")
	if len(outputs) > 0 {
		b.WriteString("    outputs:\n")
		for _, o := range outputs {
			b.WriteString("      " + o + ":\n        value: x\n")
		}
	}
	b.WriteString("\njobs:\n  j:\n    runs-on: y\n")
	return b.String()
}

const trivyDetectionIf = "    if: ${{ always() && github.event_name == 'schedule' && needs.scan.result != 'cancelled' && needs.scan.outputs.trivy-fs-status == 'success' && needs.scan.outputs.count != '' && needs.scan.outputs.count != '0' }}\n"

const govulnDetectionIf = "    if: ${{ github.event_name == 'schedule' && needs.scan.outputs.count != '' && needs.scan.outputs.count != '0' }}\n"

// shapes は、週次の走査を写した workflow の組です。status を2つ出す検査（trivy-fs・secret-scan）、件数だけを
// 出す検査（govulncheck）、何も出さない検査（zizmor・trivy-secret）、検査の workflow を呼ばない job（go-fuzz）を持ちます。
var shapes = map[string]string{
	"trivy-fs.yaml": callee("count", "trivy-fs-status", "trivy-license-status"),
	trivyFSSchedule: "jobs:\n  scan:\n    uses: ./.github/workflows/trivy-fs.yaml\n" +
		notifyJob(detectionJob, "scan", trivyDetectionIf) +
		notifyJob(failureJob, "scan", failureIf("scan", "trivy-fs-status")) +
		notifyJob("notify-failure-license", "scan", failureIf("scan", "trivy-license-status")),
	"secret-scan.yaml": callee("secret-scan-status", "trufflehog-status"),
	secretSchedule: "jobs:\n  scan:\n    uses: ./.github/workflows/secret-scan.yaml\n" +
		notifyJob(failureJob, "scan", failureIf("scan", "secret-scan-status")) +
		notifyJob("notify-failure-trufflehog", "scan", failureIf("scan", "trufflehog-status")),
	"govulncheck.yaml": callee("count"),
	"govulncheck-schedule.yaml": "jobs:\n  scan:\n    uses: ./.github/workflows/govulncheck.yaml\n" +
		notifyJob(detectionJob, "scan", govulnDetectionIf) +
		notifyJob(failureJob, "scan", failureIf("scan", "")),
	"zizmor.yaml":       callee(),
	"trivy-secret.yaml": callee(),
	"trivy-secret-schedule.yaml": "jobs:\n  scan:\n    uses: ./.github/workflows/trivy-secret.yaml\n" +
		notifyJob(failureJob, "scan", failureIf("scan", "")),
	"zizmor-schedule.yaml":  "jobs:\n  scan:\n    uses: ./.github/workflows/zizmor.yaml\n" + notifyJob(failureJob, "scan", failureIf("scan", "")),
	"go-fuzz-schedule.yaml": "jobs:\n  go-fuzz:\n    runs-on: y\n" + notifyJob(failureJob, "go-fuzz", failureIf("go-fuzz", "")),
}

// shapesDecl は、shapes の通知の job の系統の宣言です。
var shapesDecl = func() string {
	var b strings.Builder
	for _, key := range []string{
		"trivy-fs-schedule.yaml:notify-detection", "trivy-fs-schedule.yaml:notify-failure", "trivy-fs-schedule.yaml:notify-failure-license",
		"secret-scan-schedule.yaml:notify-failure", "secret-scan-schedule.yaml:notify-failure-trufflehog",
		"govulncheck-schedule.yaml:notify-detection", "govulncheck-schedule.yaml:notify-failure",
		"zizmor-schedule.yaml:notify-failure", "trivy-secret-schedule.yaml:notify-failure", "go-fuzz-schedule.yaml:notify-failure",
	} {
		b.WriteString(`"job:` + key + `" = "security"` + "\n")
	}
	return b.String()
}()

// dupStatus は、secret-scan の trufflehog の status を `gh-trufflehog-status` にし、`notify-failure-trufflehog` と
// `notify-failure-gh-trufflehog` の2つの通知がどちらもその status を見る形にした上書きです。
func dupStatus() map[string]string {
	return map[string]string{
		"secret-scan.yaml": callee("secret-scan-status", "gh-trufflehog-status"),
		secretSchedule: "jobs:\n  scan:\n    uses: ./.github/workflows/secret-scan.yaml\n" +
			notifyJob(failureJob, "scan", failureIf("scan", "secret-scan-status")) +
			notifyJob("notify-failure-trufflehog", "scan", failureIf("scan", "gh-trufflehog-status")) +
			notifyJob("notify-failure-gh-trufflehog", "scan", failureIf("scan", "gh-trufflehog-status")),
	}
}

func newSchedule(notifyID string) string {
	return "jobs:\n  scan:\n    uses: ./.github/workflows/zizmor.yaml\n" + notifyJob(notifyID, "scan", failureIf("scan", ""))
}

// editorconfig-checker-enable

// mutated は shapes の写しで、name の本文を mutate で書き換えたものです。name が shapes に無いか、mutate が書き換えなかったら
// テストを落とし、変異が空振りしたまま緑にならないようにします。
func mutated(t *testing.T, name string, mutate func(string) string) map[string]string {
	t.Helper()
	files := maps.Clone(shapes)
	body, ok := files[name]
	require.True(t, ok, "%s は shapes にありません", name)
	files[name] = mutate(body)
	require.NotEqual(t, body, files[name], "変異が %s を書き換えていません", name)
	return files
}

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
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

// dropJob は、job id の見出しの行から、次の job の見出しの手前までを消します。
func dropJob(t *testing.T, id string) func(string) string {
	t.Helper()
	return func(body string) string {
		lines := strings.SplitAfter(body, "\n")
		start := slices.Index(lines, "  "+id+":\n")
		require.GreaterOrEqual(t, start, 0, "job %s がありません", id)
		end := start + 1
		for end < len(lines) && (strings.HasPrefix(lines[end], "    ") || strings.TrimSpace(lines[end]) == "") {
			end++
		}
		return strings.Join(slices.Delete(lines, start, end), "")
	}
}

func messages(findings []lintreport.Finding) string {
	var b strings.Builder
	for _, f := range findings {
		b.WriteString(f.File + ": " + f.Message + "\n")
	}
	return b.String()
}

// findingOf は、file の違反のうち message を含むものを1つ返します。無ければテストを落とします。
func findingOf(t *testing.T, findings []lintreport.Finding, file, message string) lintreport.Finding {
	t.Helper()
	for _, f := range findings {
		if filepath.Base(f.File) == file && strings.Contains(f.Message, message) {
			return f
		}
	}
	require.Failf(t, "違反が見つかりません", "%s: %q\n%s", file, message, messages(findings))
	return lintreport.Finding{}
}

func Test_checkSchedule(t *testing.T) {
	t.Parallel()

	t.Run("6つの形の通知10件はどれも形に合う", func(t *testing.T) {
		t.Parallel()
		res := checkAll(t, writeTree(t, shapes))
		assert.Empty(t, res.findings, messages(res.findings))
		assert.Equal(t, 10, res.checked)
	})

	mutants := []struct {
		name, file string
		mutate     func(*testing.T) func(string) string
		want       string
		line       int // 0 なら行を見ない
	}{
		{"検出の通知から FS の status の項を消すと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.outputs.trivy-fs-status == 'success' && ", "")
			}, detectionMismatch, 6},
		{"検出の通知から取り消しでないことの項を消すと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.result != 'cancelled' && ", "")
			}, detectionMismatch, 6},
		{"検出の通知の if: ごと消すと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string { return replaceOnce(t, trivyDetectionIf, "") },
			"job notify-detection の if: の項（）が 検出 の通知の形に合いません", 0},
		{"検出の通知に項を足すと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.outputs.count != '0' }}", "needs.scan.outputs.count != '0' && false }}")
			}, detectionMismatch, 6},
		{"検出の通知が別の検査の status を見ると落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.outputs.trivy-fs-status == 'success'", "needs.scan.outputs.trivy-license-status == 'success'")
			}, detectionMismatch, 6},
		{"検出の通知の if: を次の行へ続けると落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "needs.scan.outputs.count != '0' }}\n", "needs.scan.outputs.count != '0' }}\n      && false\n")
			}, "job notify-detection の if: を項に割れません", 6},
		{"license の失敗の通知を消すと status の覆いが落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string { return dropJob(t, "notify-failure-license") },
			"scan が出す trivy-license-status を見る failure の通知がありません", 1},
		{"失敗の通知の名前と見る status が食い違うと落ちる", trivyFSSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "  notify-failure-license:", "  notify-failure-fs:")
			}, "job notify-failure-fs の if: の項", 0},
		{"trufflehog の失敗の通知を job の result だけに縮めると落ちる", secretSchedule,
			func(t *testing.T) func(string) string {
				return replaceOnce(t, failureIf("scan", "trufflehog-status"), failureIf("scan", ""))
			}, "job notify-failure-trufflehog の if: の項", 0},
		{"status の無い検出の通知に always() を足すと落ちる", "govulncheck-schedule.yaml",
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "if: ${{ github.event_name", "if: ${{ always() && github.event_name")
			}, detectionMismatch, 0},
		{"status の無い検査の失敗の通知に検査の名前を付けると落ちる", "zizmor-schedule.yaml",
			func(t *testing.T) func(string) string {
				return replaceOnce(t, "  notify-failure:", "  notify-failure-license:")
			}, "見る status を1つに決められません", 0},
		{"status の無い検査の失敗の通知を消すと落ちる", "zizmor-schedule.yaml",
			func(t *testing.T) func(string) string { return dropJob(t, failureJob) },
			"scan の失敗を見る failure の通知がありません", 1},
		{"検査の workflow を呼ばない job の失敗の通知を消すと落ちる", "go-fuzz-schedule.yaml",
			func(t *testing.T) func(string) string { return dropJob(t, failureJob) },
			"go-fuzz の失敗を見る failure の通知がありません", 1},
	}
	for _, m := range mutants {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel()
			res := checkAll(t, writeTree(t, mutated(t, m.file, m.mutate(t))))
			f := findingOf(t, res.findings, m.file, m.want)
			if m.line > 0 {
				assert.Equal(t, m.line, f.Line)
			}
			for _, f := range res.findings {
				assert.Equal(t, m.file, filepath.Base(f.File), "違反は書き換えた workflow で報告する")
			}
		})
	}

	t.Run("検査の名前のある通知が if: で見ない needs の job の status は、名前の無い通知が見てよい", func(t *testing.T) {
		t.Parallel()
		files := maps.Clone(shapes)
		files["a.yaml"] = callee("a-license-status")
		files["b.yaml"] = callee("b-license-status")
		files[newScheduleFile] = "jobs:\n  a:\n    uses: ./.github/workflows/a.yaml\n  b:\n    uses: ./.github/workflows/b.yaml\n" +
			strings.Replace(notifyJob("notify-failure-license", "a", failureIf("a", "a-license-status")), "needs: a", "needs: [a, b]", 1) +
			notifyJob(failureJob, "b", failureIf("b", "b-license-status"))
		res := checkAll(t, writeTree(t, files))
		assert.Empty(t, res.findings, messages(res.findings))
	})

	t.Run("同じ status を見る失敗の通知が2つあれば落ちる", func(t *testing.T) {
		t.Parallel()
		files := maps.Clone(shapes)
		maps.Copy(files, dupStatus())
		res := checkAll(t, writeTree(t, files))
		require.Len(t, res.findings, 1, messages(res.findings))
		assert.Contains(t, res.findings[0].Message, "scan が出す gh-trufflehog-status を見る failure の通知が 2 件あります（notify-failure-trufflehog・notify-failure-gh-trufflehog）")
	})

	t.Run("項を並べ替えても通る", func(t *testing.T) {
		t.Parallel()
		reordered := "    if: ${{ needs.scan.outputs.count != '0' && needs.scan.outputs.trivy-fs-status == 'success' && github.event_name == 'schedule' && needs.scan.outputs.count != ''  &&  needs.scan.result != 'cancelled' && always() }}\n"
		res := checkAll(t, writeTree(t, mutated(t, trivyFSSchedule, replaceOnce(t, trivyDetectionIf, reordered))))
		assert.Empty(t, res.findings, messages(res.findings))
		assert.Equal(t, 10, res.checked)
	})

	t.Run("呼んだ workflow の鍵を引用符で包んでも status として読む", func(t *testing.T) {
		t.Parallel()
		files := mutated(t, "trivy-fs.yaml", func(body string) string {
			body = replaceOnce(t, "  workflow_call:\n", "  'workflow_call':\n")(body)
			return replaceOnce(t, "      trivy-license-status:\n", "      \"trivy-license-status\":\n")(body)
		})
		assert.Empty(t, checkAll(t, writeTree(t, files)).findings)
		files[trivyFSSchedule] = dropJob(t, "notify-failure-license")(files[trivyFSSchedule])
		res := checkAll(t, writeTree(t, files))
		findingOf(t, res.findings, trivyFSSchedule, "scan が出す trivy-license-status を見る failure の通知がありません")
	})

	for _, id := range []string{"alert", "notify-weekly", "notify-detection-extra", "notify-failure-"} {
		t.Run("新しい週次の走査で通知の job の名前が規則の外（"+id+"）なら落ちる", func(t *testing.T) {
			t.Parallel()
			files := maps.Clone(shapes)
			files[newScheduleFile] = newSchedule(id)
			res := checkAll(t, writeTree(t, files))
			require.Len(t, res.findings, 2, messages(res.findings))
			f := findingOf(t, res.findings, newScheduleFile, "job "+id+" は notify.yaml を呼びますが、名前が")
			assert.Equal(t, 4, f.Line, "違反は job の見出しの行で報告する")
			findingOf(t, res.findings, newScheduleFile, "scan の失敗を見る failure の通知がありません")
			assert.Equal(t, 11, res.checked)
		})
	}

	t.Run("新しい週次の走査で規則の名前の通知は照らして通る", func(t *testing.T) {
		t.Parallel()
		files := maps.Clone(shapes)
		files[newScheduleFile] = newSchedule(failureJob)
		res := checkAll(t, writeTree(t, files))
		assert.Empty(t, res.findings, messages(res.findings))
		assert.Equal(t, 11, res.checked)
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
		files := maps.Clone(shapes)
		files[newScheduleFile] = strings.Replace(newSchedule(failureJob), "needs: scan", "needs: other", 1)
		findingOf(t, checkAll(t, writeTree(t, files)).findings, newScheduleFile, "needs が名指す job がこの workflow にありません")
	})

	t.Run("needs を複数行に書くと落ちる", func(t *testing.T) {
		t.Parallel()
		files := maps.Clone(shapes)
		files[newScheduleFile] = strings.Replace(newSchedule(failureJob), "needs: scan", "needs: [scan,\n      other]", 1)
		findingOf(t, checkAll(t, writeTree(t, files)).findings, newScheduleFile, "needs: は `needs: <job>` か")
	})

	t.Run("notify.yaml を呼ばない job だけなら通知は数えず、その失敗の覆いが無いと落ちる", func(t *testing.T) {
		t.Parallel()
		res := checkSchedule("x-schedule.yaml", workflow.SplitJobs("jobs:\n  scan:\n    runs-on: y\n"))
		assert.Zero(t, res.checked)
		require.Len(t, res.findings, 1)
		assert.Contains(t, res.findings[0].Message, "scan の失敗を見る failure の通知がありません")
	})
}

// lintShapes は、shapes を files で上書きした workflow の組と、宣言 decl で run を走らせます。shapesDecl のうち、
// 上書きで消えた job の行は外し、呼び出しの無い宣言の違反が件数に混ざらないようにします。
func lintShapes(t *testing.T, decl string, files map[string]string) (string, error) {
	t.Helper()
	all := maps.Clone(shapes)
	maps.Copy(all, files)
	var kept strings.Builder
	for line := range strings.Lines(shapesDecl) {
		file, job, _ := strings.Cut(strings.TrimPrefix(strings.SplitN(line, `"`, 3)[1], "job:"), ":")
		if strings.Contains(all[file], "\n  "+job+":\n") {
			kept.WriteString(line)
		}
	}
	return lint(t, channels+kept.String()+decl, all)
}

func Test_run_schedule(t *testing.T) {
	t.Parallel()

	t.Run("6つの形の通知10件の起動条件を確認して通る", func(t *testing.T) {
		t.Parallel()
		out, err := lintShapes(t, "", nil)
		require.NoError(t, err)
		assert.Contains(t, out, "job 10 件の系統と、うち週次の走査の 10 件の起動条件を確認しました")
	})

	t.Run("週次の走査の通知が0件なら成功で返さない", func(t *testing.T) {
		t.Parallel()
		wf, path := rawFixture(t, channels+`"job:a.yaml:n" = "deploy-critical"`+"\n", map[string]string{"a.yaml": caller("n", criticalSecret)})
		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"-workflows", wf, "-decl", path}, &out), errNoScheduleNotify)
	})

	gateCases := []struct {
		name  string
		decl  string
		files map[string]string
		want  []string
	}{
		{"issue の変異（FS の status の項を消す）はゲートを落とす", "",
			map[string]string{trivyFSSchedule: strings.Replace(shapes[trivyFSSchedule], "needs.scan.outputs.trivy-fs-status == 'success' && ", "", 1)},
			[]string{": 1 件の違反", detectionMismatch}},
		{"issue の変異（取り消しでないことの項を消す）はゲートを落とす", "",
			map[string]string{trivyFSSchedule: strings.Replace(shapes[trivyFSSchedule], "needs.scan.result != 'cancelled' && ", "", 1)},
			[]string{": 1 件の違反", detectionMismatch}},
		{"issue の変異（if: ごと消す）はゲートを落とす", "",
			map[string]string{trivyFSSchedule: strings.Replace(shapes[trivyFSSchedule], trivyDetectionIf, "", 1)},
			[]string{": 1 件の違反", detectionMismatch}},
		{"規則の外の名前の通知はゲートを落とす", `"job:new-schedule.yaml:alert" = "security"` + "\n",
			map[string]string{newScheduleFile: newSchedule("alert")},
			[]string{": 2 件の違反", "job alert は notify.yaml を呼びますが", "scan の失敗を見る failure の通知がありません"}},
		{"通知をすべて消した週次の走査は、ほかの週次の走査が正しくてもゲートを落とす", "",
			map[string]string{secretSchedule: "jobs:\n  scan:\n    uses: ./.github/workflows/secret-scan.yaml\n"},
			[]string{": 2 件の違反", "scan が出す secret-scan-status を見る failure の通知がありません", "scan が出す trufflehog-status を見る failure の通知がありません"}},
		{"2つ目の job だけが通知に見られていなければゲートを落とす", "",
			map[string]string{"zizmor-schedule.yaml": shapes["zizmor-schedule.yaml"] + "  extra:\n    runs-on: y\n"},
			[]string{": 1 件の違反", "extra の失敗を見る failure の通知がありません"}},
		{"同じ status を見る正しい形の通知が2つあればゲートを落とす", `"job:secret-scan-schedule.yaml:notify-failure-gh-trufflehog" = "security"` + "\n",
			dupStatus(), []string{": 1 件の違反", "gh-trufflehog-status を見る failure の通知が 2 件あります"}},
		{"エスケープした on の鍵で status を隠すとゲートを落とす", "",
			map[string]string{"trivy-fs.yaml": strings.Replace(shapes["trivy-fs.yaml"], "on:\n", "\"\\x6fn\":\n", 1)},
			[]string{": 5 件の違反", "workflow_call の outputs を読めません", "scan の失敗を見る failure の通知がありません"}},
		{"フローの形の outputs はゲートを落とす", "",
			map[string]string{"zizmor.yaml": "on:\n  workflow_call:\n    outputs: {a-status: x}\n\njobs:\n  j:\n    runs-on: y\n"},
			[]string{": 1 件の違反", "workflow_call の outputs を読めません"}},
		{"起動条件の違反は系統の違反と合わせて報告する", "",
			map[string]string{"zizmor-schedule.yaml": strings.Replace(strings.Replace(shapes["zizmor-schedule.yaml"], "always() && ", "", 1), "SLACK_WEBHOOK_URL_SECURITY", "SLACK_WEBHOOK_URL_DEPLOY_CRITICAL", 1)},
			[]string{": 3 件の違反", "secrets.SLACK_WEBHOOK_URL_SECURITY を渡してください", "job notify-failure の if: の項", "scan の失敗を見る failure の通知がありません"}},
	}
	for _, c := range gateCases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out, err := lintShapes(t, c.decl, c.files)
			require.ErrorIs(t, err, errViolations)
			for _, w := range c.want {
				assert.Contains(t, out, w)
			}
		})
	}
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
		assert.False(t, continues(lines("      # c", "    uses: x")), "深く字下げしたコメントは続きの行ではない")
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
    # remover:begin
    inputs:
      remove_samples:
        type: boolean
        outputs:
          deep-status: x
    # remover:end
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

	t.Run("on: の外にある workflow_call の字面は読まない", func(t *testing.T) {
		t.Parallel()
		src := "env:\n  NOTE: |\n    'workflow_call':\n      outputs:\n        x: y\n" + callWithOutputs
		got, err := workflowCallOutputs(src)
		require.NoError(t, err)
		assert.Equal(t, []string{aStatus, "count"}, got)
	})

	t.Run("エスケープを含む引用符のトップレベルの鍵は、on: の無いことにせず読めない", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{"\"\\x6fn\":\n  workflow_call:\n    outputs:\n      a-status:\n", "'o''n':\n  workflow_call:\n"} {
			_, err := workflowCallOutputs(src)
			require.ErrorIs(t, err, errUnreadableOutput, src)
		}
	})

	t.Run("on: の直下より深い workflow_call は読まない", func(t *testing.T) {
		t.Parallel()
		got, err := workflowCallOutputs("on:\n  push:\n    workflow_call:\n      outputs:\n        a-status: x\n")
		require.NoError(t, err)
		assert.Empty(t, got)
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

	t.Run("その桁で鍵として読めない行と、エスケープを含む引用符の鍵はエラー", func(t *testing.T) {
		t.Parallel()
		for _, block := range [][]string{{"  a:", "  - b"}, {`  "a-st\x61tus":`}, {"  'it''s-status':"}} {
			_, err := mappingKeys(block)
			require.ErrorIs(t, err, errUnreadableOutput, block)
		}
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

	t.Run("status が無ければ、検査の名前の無い通知は空", func(t *testing.T) {
		t.Parallel()
		got, err := bindStatus("", nil, nil)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("status が無いのに検査の名前のある通知はエラー", func(t *testing.T) {
		t.Parallel()
		_, err := bindStatus("x", nil, []string{"x"})
		require.ErrorIs(t, err, errStatusBinding)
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
		split := workflow.SplitJobs("jobs:\n  scan:\n    runs-on: y\n  notify-failure-x:\n    needs: scan\n    uses: ./.github/workflows/notify.yaml\n  alert:\n    needs: scan\n    uses: ./.github/workflows/notify.yaml\n")
		sj, findings := classifyJobs("p", t.TempDir(), split.Jobs)
		assert.Empty(t, findings)
		require.Len(t, sj.notify, 2)
		assert.Empty(t, sj.checksOf, "検査の名前は、if: が当たったときに checkSchedule が集める")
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

	sj := scheduleJobs{
		statusesOf: map[string][]string{"a": nil, "b": {"x-status", "y-status"}, "inv": {"inventory-license-status"}},
		checksOf:   map[string][]string{"b": {"y"}, "scan": {"license"}},
	}

	t.Run("needs ごとに、名前が決める status の候補を集める", func(t *testing.T) {
		t.Parallel()
		job := workflow.SplitJobs("jobs:\n  n:\n    needs: [a, b]\n").Jobs[0]
		got, err := jobCandidates(shapeFailure, "", job, sj)
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, failureCandidate("a", ""), got[0])
		assert.Equal(t, failureCandidate("b", "x-status"), got[1])
	})

	t.Run("別の needs の job で名前が当たれば、当たらない needs を外して候補を残す", func(t *testing.T) {
		t.Parallel()
		got, err := jobCandidates(shapeFailure, "y", workflow.SplitJobs("jobs:\n  n:\n    needs: [a, b]\n").Jobs[0], sj)
		require.NoError(t, err)
		assert.Equal(t, []candidate{failureCandidate("b", "y-status")}, got)
	})

	t.Run("別の job を待つ通知の検査の名前は、この job の status の割当に効かない", func(t *testing.T) {
		t.Parallel()
		got, err := jobCandidates(shapeFailure, "", workflow.SplitJobs("jobs:\n  n:\n    needs: inv\n").Jobs[0], sj)
		require.NoError(t, err)
		assert.Equal(t, []candidate{failureCandidate("inv", "inventory-license-status")}, got)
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

func Test_checkOf(t *testing.T) {
	t.Parallel()

	t.Run("notify-failure-<検査> の検査の名前を返し、ほかは空", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "license", checkOf("notify-failure-license"))
		assert.Empty(t, checkOf(failureJob))
		assert.Empty(t, checkOf("alert"))
	})
}

func Test_boolOrder(t *testing.T) {
	t.Parallel()

	t.Run("true を後ろに並べる順を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 1, boolOrder(true))
		assert.Zero(t, boolOrder(false))
	})
}

func Test_needsRef(t *testing.T) {
	t.Parallel()

	t.Run("needs の job の欄を指す式を組む", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "needs.scan.outputs.a-status", needsRef("scan", "outputs.a-status"))
	})
}
