package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/harden"
)

// scanCalled は、workflow_call だけで起動し、SARIF を送る step を持つ workflow。
var scanCalled = scanTool("  workflow_call:\n", "", scanUploadStep)

// scanRunOf は、files の木から宣言 b で [scanRun] を作ります。
func scanRunOf(t *testing.T, b branchdecl.Branches, files map[string]string) (*scanRun, map[string]wfDoc) {
	t.Helper()
	docs, byName := scanDocs(t, files)
	return newScanRun(b, "wf", docs, byName, actionSet{uploads: map[string]bool{}}), byName
}

// runMessages は、r が集めた違反の本文（接頭辞を除く）を返します。
func runMessages(r *scanRun) []string {
	out := make([]string, 0, len(r.findings))
	for _, f := range r.findings {
		out = append(out, strings.TrimPrefix(f.Message, scanPrefix))
	}
	return out
}

func Test_newScanRun(t *testing.T) {
	t.Parallel()

	t.Run("線を push に持つ line-verify.yaml の呼び出しと、SARIF を送る workflow を読む", func(t *testing.T) {
		t.Parallel()
		r, _ := scanRunOf(t, scanBranches, map[string]string{
			"line-verify.yaml": scanLineVerify(scanCaller("a.yaml", scanCallerPerms)),
			"a.yaml":           scanCalled,
		})
		assert.True(t, r.lvCovers)
		assert.Equal(t, []string{"a.yaml"}, keysOf(r.callers))
		assert.Len(t, r.sites["a.yaml"], 1)
		assert.True(t, r.uploads["a.yaml"])
		assert.Equal(t, "wf/line-verify.yaml", r.lvFile)
		assert.Empty(t, r.findings)
	})

	t.Run("line-verify.yaml が無ければ線を覆うとしない", func(t *testing.T) {
		t.Parallel()
		r, _ := scanRunOf(t, scanBranches, map[string]string{"a.yaml": scanCalled})
		assert.False(t, r.lvCovers)
		assert.Empty(t, r.callers)
	})

	t.Run("線が宣言に無ければ線を覆うとしない", func(t *testing.T) {
		t.Parallel()
		r, _ := scanRunOf(t, branchdecl.Branches{Deploy: scanBranches.Deploy}, map[string]string{
			"line-verify.yaml": scanLineVerify(scanCaller("a.yaml", scanCallerPerms)),
			"a.yaml":           scanCalled,
		})
		assert.False(t, r.lvCovers)
	})

	t.Run("SARIF を送る reusable workflow を呼ぶ workflow も送る側に数える", func(t *testing.T) {
		t.Parallel()
		r, _ := scanRunOf(t, scanBranches, map[string]string{
			"a.yaml": scanCalled,
			"b.yaml": "on:\n  workflow_call:\njobs:\n  nest:\n    uses: ./.github/workflows/a.yaml\n",
		})
		assert.True(t, r.uploads["b.yaml"])
		assert.Empty(t, r.sites["b.yaml"])
	})
}

// keysOf は、m の鍵を返します（1件の比較にだけ使う）。
func keysOf(m map[string]wfJob) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func Test_scanRun_add(t *testing.T) {
	t.Parallel()

	t.Run("接頭辞を付けて、ファイルと行と書式の結果を足す", func(t *testing.T) {
		t.Parallel()
		r := &scanRun{}
		r.add("wf/a.yaml", 3, "x %s %d", "y", 2)
		require.Len(t, r.findings, 1)
		assert.Equal(t, "wf/a.yaml", r.findings[0].File)
		assert.Equal(t, 3, r.findings[0].Line)
		assert.Equal(t, scanPrefix+"x y 2", r.findings[0].Message)
	})
}

func Test_scanRun_nestedUploads(t *testing.T) {
	t.Parallel()

	nest := "on:\n  workflow_call:\njobs:\n  nest:\n    uses: ./.github/workflows/a.yaml\n"
	plain := "on:\n  workflow_call:\njobs:\n  nest:\n    uses: ./.github/workflows/c.yaml\n"
	cases := map[string]struct {
		lvCalls, b string
		want       []string
	}{
		"呼ばれる workflow が送る reusable workflow を呼べば違反": {lvCalls: "b.yaml", b: nest, want: []string{
			"line-verify.yaml から呼ばれる b.yaml の job `nest` が、SARIF を送る reusable workflow を入れ子で呼びます。入れ子の送信は扱えません。line-verify.yaml から直接呼んでください"}},
		"line-verify.yaml から呼ばれなければ見ない":     {lvCalls: "a.yaml", b: nest},
		"呼ぶ reusable workflow が送らなければ違反でない": {lvCalls: "b.yaml", b: plain},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, byName := scanRunOf(t, scanBranches, map[string]string{
				"line-verify.yaml": scanLineVerify(scanCaller(c.lvCalls, scanCallerPerms)),
				"a.yaml":           scanCalled,
				"b.yaml":           c.b,
				"c.yaml":           "on:\n  workflow_call:\njobs:\n  c:\n    runs-on: x\n",
			})
			r.nestedUploads(byName["b.yaml"], "b.yaml")
			assert.Equal(t, c.want, nilIfEmpty(runMessages(r)))
			if len(c.want) == 1 {
				assert.Equal(t, 4, r.findings[0].Line)
			}
		})
	}
}

// nilIfEmpty は、空の s を nil にします（期待の書き分けを省くため）。
func nilIfEmpty(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return s
}

func Test_scanRun_coverage(t *testing.T) {
	t.Parallel()

	uncovered := "on:\n  push:\n    branches:\n      - 'main'\njobs:\n" + scanCaller("a.yaml", scanCallerPerms)
	covered := scanLineVerify(scanCaller("a.yaml", scanCallerPerms))
	both := scanTool(scanLinesCallPush, "", scanUploadStep)
	cases := map[string]struct {
		branches branchdecl.Branches
		files    map[string]string
		ok       bool
		want     []string
	}{
		"呼ばれ、line-verify.yaml が線を覆えば、呼ぶ job を返す": {
			branches: scanBranches,
			files:    map[string]string{"line-verify.yaml": covered, "a.yaml": scanCalled},
			ok:       true,
		},
		"line-verify.yaml と自身の push の両方が線を覆えば、line-verify.yaml の呼び出しを採る": {
			branches: scanBranches,
			files:    map[string]string{"line-verify.yaml": covered, "a.yaml": both},
			ok:       true,
		},
		"呼ばれず、自身の push が線を覆えば、違反なしで呼び出しの規則へ進まない": {
			branches: scanBranches,
			files:    map[string]string{"a.yaml": scanTool(scanLinesPush, "", scanUploadStep)},
		},
		"呼ばれるが line-verify.yaml が線を覆わず、自身の push が覆えば、違反なしで呼び出しの規則へ進まない": {
			branches: scanBranches,
			files:    map[string]string{"line-verify.yaml": uncovered, "a.yaml": both},
		},
		"線が宣言に無ければ、宣言の1行目に違反": {
			branches: branchdecl.Branches{Deploy: scanBranches.Deploy},
			files:    map[string]string{"a.yaml": scanCalled},
			want:     []string{branchdecl.File + ":1 線が宣言に1件もありません。a.yaml が線への push で走るかを検査しないまま通しません"},
		},
		"呼ばれるが line-verify.yaml が線を覆わず、自身の push も無ければ、1行目に違反": {
			branches: scanBranches,
			files:    map[string]string{"line-verify.yaml": uncovered, "a.yaml": scanCalled},
			want:     []string{"wf/a.yaml:1 a.yaml は SARIF を送る step を持ち、line-verify.yaml から呼ばれますが、line-verify.yaml の push が線（release/**・hotfix/**）を path で絞らずに含まず、自身の push も含みません。既定ブランチの code scanning が更新されません"},
		},
		"呼ばれず、自身の push が線を覆わなければ、push の行に違反": {
			branches: scanBranches,
			files:    map[string]string{"a.yaml": scanTool(scanDeployPush, "", scanUploadStep)},
			want:     []string{"wf/a.yaml:2 a.yaml は SARIF を送る step を持ちますが、自身の push が線（release/**・hotfix/**）を path で絞らずに含まず、line-verify.yaml からも呼ばれません。既定ブランチの code scanning が更新されません"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, byName := scanRunOf(t, c.branches, c.files)
			caller, ok := r.coverage(byName["a.yaml"], "a.yaml")
			assert.Equal(t, c.ok, ok)
			if c.ok {
				assert.Equal(t, "call-x", caller.id)
			}
			assert.Equal(t, c.want, nilIfEmpty(runHits(r)))
		})
	}
}

// runHits は、r が集めた違反を `<ファイル>:<行> <本文（接頭辞を除く）>` で返します。
func runHits(r *scanRun) []string {
	out := make([]string, 0, len(r.findings))
	for _, f := range r.findings {
		out = append(out, fmt.Sprintf("%s:%d %s", f.File, f.Line, strings.TrimPrefix(f.Message, scanPrefix)))
	}
	return out
}

func Test_scanRun_callerPermission(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		lv   string
		want []string
	}{
		"呼ぶ job が security-events: write を持てば違反でない": {lv: scanLineVerify(scanCaller("a.yaml", scanCallerPerms))},
		"呼ぶ job が permissions を持たず、line-verify.yaml の permissions が security-events: write を持てば違反でない": {
			lv: "permissions:\n  security-events: write\n" + scanLineVerify(scanCaller("a.yaml", "")),
		},
		"呼ぶ job にも line-verify.yaml にも permissions が無ければ、呼ぶ job の行に違反": {
			lv:   scanLineVerify(scanCaller("a.yaml", "")),
			want: []string{"wf/line-verify.yaml:7 a.yaml を呼ぶ job `call-x` の permissions に `security-events: write` を置いてください。呼ばれた run が code scanning へ送れません"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, _ := scanRunOf(t, scanBranches, map[string]string{"line-verify.yaml": c.lv, "a.yaml": scanCalled})
			r.callerPermission("a.yaml", r.callers["a.yaml"])
			assert.Equal(t, c.want, nilIfEmpty(runHits(r)))
		})
	}
}

func Test_scanRun_siteRules(t *testing.T) {
	t.Parallel()

	badStep := "      - name: Upload\n        if: github.event_name == 'push'\n        uses: github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567 # v4\n"
	stepIf := " job `scan` の SARIF を送る step の if: が、許した形（" + harden.Guard + "・always()・hashFiles('<path>') != '' の積）ではありません。line-verify.yaml から呼ばれた run で送らないまま成功しえます"
	jobIf := " SARIF を送る step を持つ job `scan` の if: が、許した形（" + harden.Guard + "・always()・hashFiles('<path>') != '' の積）ではありません。line-verify.yaml から呼ばれた run で送らないまま成功しえます"
	jobPerms := " SARIF を送る step を持つ job `scan` の実効の permissions に `security-events: write` がありません。code scanning へ送れません"
	noWrite := func(wf string) string {
		return strings.Replace(wf, "      security-events: write\n", "      contents: read\n", 1)
	}
	cases := map[string]struct {
		wf   string
		want []string
	}{
		"許した形の if: と security-events: write を持てば違反でない": {wf: scanCalled},
		"送る step の if: が許した形でなければ、その行に違反":              {wf: scanTool("  workflow_call:\n", "", badStep), want: []string{"wf/a.yaml:10" + stepIf}},
		"step の違反は step ごとに、job の if: と permissions の違反は job ごとに1度、step の順に出す": {
			wf:   noWrite(scanTool("  workflow_call:\n", "    if: github.ref == 'refs/heads/main'\n", badStep, badStep)),
			want: []string{"wf/a.yaml:11" + stepIf, "wf/a.yaml:8" + jobIf, "wf/a.yaml:4" + jobPerms, "wf/a.yaml:14" + stepIf},
		},
		"送る job の実効の permissions に security-events: write が無ければ、job の行に違反": {
			wf:   noWrite(scanCalled),
			want: []string{"wf/a.yaml:4" + jobPerms},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, byName := scanRunOf(t, scanBranches, map[string]string{"a.yaml": c.wf})
			r.siteRules(byName["a.yaml"], r.sites["a.yaml"])
			assert.Equal(t, c.want, nilIfEmpty(runHits(r)))
		})
	}
}

func Test_scanRun_stepRules(t *testing.T) {
	t.Parallel()

	mismatch := "      - name: Upload\n        if: hashFiles('a.sarif') != ''\n        uses: github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567 # v4\n        with:\n          sarif_file: b.sarif\n"
	cases := map[string]struct {
		step string
		want []string
	}{
		"許した形の if: なら違反でない": {step: scanUploadStep},
		"hashFiles のパスが送るファイルと違えば、if: の行に違反": {step: mismatch, want: []string{
			"wf/a.yaml:10 job `scan` の SARIF を送る step の if: の hashFiles('a.sarif') が、送るファイル（with.sarif_file: b.sarif）と違います。送らないまま成功しえます"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, byName := scanRunOf(t, scanBranches, map[string]string{"a.yaml": scanTool("  workflow_call:\n", "", c.step)})
			require.Len(t, r.sites["a.yaml"], 1)
			r.stepRules(byName["a.yaml"], r.sites["a.yaml"][0])
			assert.Equal(t, c.want, nilIfEmpty(runHits(r)))
		})
	}
}

func Test_scanRun_jobRules(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		wf   string
		want []string
	}{
		"job が security-events: write を持てば違反でない": {wf: scanCalled},
		"job が permissions を持たず、workflow の permissions が security-events: write を持てば違反でない": {
			wf: "permissions:\n  security-events: write\n" + strings.Replace(scanCalled, "    permissions:\n      security-events: write\n", "", 1),
		},
		"job の if: が許した形でなく、permissions も無ければ、2つの違反を if: と job の行に": {
			wf: strings.Replace(scanTool("  workflow_call:\n", "    if: github.ref == 'refs/heads/main'\n", scanUploadStep), "    permissions:\n      security-events: write\n", "", 1),
			want: []string{
				"wf/a.yaml:6 SARIF を送る step を持つ job `scan` の if: が、許した形（" + harden.Guard + "・always()・hashFiles('<path>') != '' の積）ではありません。line-verify.yaml から呼ばれた run で送らないまま成功しえます",
				"wf/a.yaml:4 SARIF を送る step を持つ job `scan` の実効の permissions に `security-events: write` がありません。code scanning へ送れません",
			},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, byName := scanRunOf(t, scanBranches, map[string]string{"a.yaml": c.wf})
			d := byName["a.yaml"]
			require.Len(t, r.sites["a.yaml"], 1)
			_, top := lookup(d.root, "permissions")
			r.jobRules(d, r.sites["a.yaml"][0].job, top)
			assert.Equal(t, c.want, nilIfEmpty(runHits(r)))
		})
	}
}
