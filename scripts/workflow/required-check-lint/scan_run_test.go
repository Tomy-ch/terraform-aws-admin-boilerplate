package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/harden"
)

var scanTreeTool = scanTool(scanTreePush, "", scanUploadStep)

func scanRunOf(t *testing.T, b branchdecl.Branches, src string) (*scanRun, wfDoc, []uploadSite) {
	t.Helper()
	d := parsed(t, "wf/a.yaml", src)
	return &scanRun{prefixes: b.Lines.Prefixes(), actions: actionSet{uploads: map[string]bool{}}}, d, uploadSites(d, nil)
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

// nilIfEmpty は、空の s を nil にします（期待の書き分けを省くため）。
func nilIfEmpty(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return s
}

func Test_scanRun_nestedUploads(t *testing.T) {
	t.Parallel()

	r, _, _ := scanRunOf(t, scanBranches, scanTreeTool)
	d := parsed(t, "wf/a.yaml", "on:\n  push:\njobs:\n  up:\n    uses: ./.github/workflows/up.yaml\n  plain:\n    uses: ./.github/workflows/plain.yaml\n  own:\n    runs-on: x\n")
	r.nestedUploads(d, map[string]bool{"up.yaml": true})
	assert.Equal(t, []string{"wf/a.yaml:4 job `up` が、SARIF を送る reusable workflow up.yaml を呼びます。送る step は、この workflow の job に置きます"}, runHits(r))
}

func Test_scanRun_coverage(t *testing.T) {
	t.Parallel()

	const uncovered = "a.yaml は SARIF を送る step を持ちますが、自身の push が線（release/**・hotfix/**）を path で絞らずに含みません。既定ブランチの code scanning が更新されません"
	cases := map[string]struct {
		branches branchdecl.Branches
		src      string
		want     []string
	}{
		"自身の push が線を覆えば違反なし": {branches: scanBranches, src: scanTreeTool},
		"線が宣言に無ければ、push が在っても宣言の1行目に違反": {
			branches: branchdecl.Branches{Deploy: scanBranches.Deploy}, src: scanTreeTool,
			want: []string{branchdecl.File + ":1 線が宣言に1件もありません。a.yaml が線への push で走るかを検査しないまま通しません"},
		},
		"push が無ければ、1行目に違反": {
			branches: scanBranches, src: scanTool("  workflow_call:\n", "", scanUploadStep),
			want: []string{"wf/a.yaml:1 " + uncovered},
		},
		"push が片方の線だけなら、push の行に違反": {
			branches: scanBranches, src: scanTool("  push:\n    branches:\n      - 'release/**'\n", "", scanUploadStep),
			want: []string{"wf/a.yaml:2 " + uncovered},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, d, _ := scanRunOf(t, c.branches, c.src)
			r.coverage(d)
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

func Test_scanRun_toleranceRules(t *testing.T) {
	t.Parallel()

	step := func(value string) string {
		return strings.Replace(scanUploadStep, "        if: always()\n", "        if: always()\n        continue-on-error: "+value+"\n", 1)
	}
	t.Run("値を決めた式にするか、持たなければ違反でない", func(t *testing.T) {
		t.Parallel()
		r, d, sites := scanRunOf(t, scanBranches, scanTool(scanTreePush, "", scanUploadStep, step(uploadTolerance)))
		require.Len(t, sites, 2)
		r.toleranceRules(d, sites)
		assert.Empty(t, runHits(r))
	})
	t.Run("ほかの値なら、送る step ごとにその行へ違反", func(t *testing.T) {
		t.Parallel()
		r, d, sites := scanRunOf(t, scanBranches, scanTool(scanTreePush, "", step("true"), scanUploadStep, step("${{ github.event_name != 'push' }}")))
		require.Len(t, sites, 3)
		r.toleranceRules(d, sites)
		want := " job `scan` の SARIF を送る step の " + fmt.Sprintf(toleranceFormat, uploadTolerance)
		assert.Equal(t, []string{"wf/a.yaml:14" + want, "wf/a.yaml:21" + want}, runHits(r))
	})
	t.Run("送る composite action を呼ぶ step は、決めた式でも違反。その中の upload-sarif の決めた式は違反でない", func(t *testing.T) {
		t.Parallel()
		acts := scanActions(t, map[string]string{
			"actions/up/action.yaml": scanComposite + "    - uses: github/codeql-action/upload-sarif@v4\n      continue-on-error: " + uploadTolerance + "\n",
		})
		d := parsed(t, "wf/a.yaml", scanTool(scanTreePush, "", "      - uses: ./.github/actions/up\n        continue-on-error: "+uploadTolerance+"\n"))
		r := &scanRun{actions: acts}
		r.toleranceRules(d, uploadSites(d, acts.uploads))
		require.Len(t, r.findings, 1, messages(r.findings))
		assert.Equal(t, "wf/a.yaml", r.findings[0].File)
	})
	t.Run("送る composite action の中の値も、定義のファイルと行を名指して違反", func(t *testing.T) {
		t.Parallel()
		acts := scanActions(t, map[string]string{
			"actions/up/action.yaml": "runs:\n  using: composite\n  steps:\n    - uses: github/codeql-action/upload-sarif@v4\n      continue-on-error: true\n",
		})
		d := parsed(t, "wf/a.yaml", scanTool(scanTreePush, "", "      - uses: ./.github/actions/up\n", "      - uses: ./.github/actions/up\n"))
		r := &scanRun{actions: acts}
		r.toleranceRules(d, uploadSites(d, acts.uploads))
		require.Len(t, r.findings, 1)
		assert.Equal(t, 5, r.findings[0].Line)
		assert.Contains(t, r.findings[0].File, "actions/up/action.yaml")
		assert.Contains(t, r.findings[0].Message, "composite action `.github/actions/up` の、SARIF の送信へ至る step の continue-on-error が")
	})
}

func Test_scanRun_siteRules(t *testing.T) {
	t.Parallel()

	badStep := "      - name: Upload\n        if: github.event_name == 'push'\n        uses: github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567 # v4\n"
	stepIf := " job `scan` の SARIF を送る step の if: が、許した形（" + harden.Guard + "・always() の積）ではありません。線への push の run で送らないまま成功しえます"
	jobIf := " SARIF を送る step を持つ job `scan` の if: が、許した形（" + harden.Guard + "・always() の積）ではありません。線への push の run で送らないまま成功しえます"
	jobPerms := " SARIF を送る step を持つ job `scan` の実効の permissions に `security-events: write` がありません。code scanning へ送れません"
	noWrite := func(wf string) string {
		return strings.Replace(wf, "      security-events: write\n", "      contents: read\n", 1)
	}
	cases := map[string]struct {
		wf   string
		want []string
	}{
		"許した形の if: と security-events: write を持てば違反でない": {wf: scanTreeTool},
		"送る step の if: が許した形でなければ、その行に違反":              {wf: scanTool(scanTreePush, "", badStep), want: []string{"wf/a.yaml:13" + stepIf}},
		"step の違反は step ごとに、job の if: と permissions の違反は job ごとに1度、step の順に出す": {
			wf:   noWrite(scanTool(scanTreePush, "    if: github.ref == 'refs/heads/main'\n", badStep, badStep)),
			want: []string{"wf/a.yaml:14" + stepIf, "wf/a.yaml:11" + jobIf, "wf/a.yaml:7" + jobPerms, "wf/a.yaml:17" + stepIf},
		},
		"送る job の実効の permissions に security-events: write が無ければ、job の行に違反": {
			wf:   noWrite(scanTreeTool),
			want: []string{"wf/a.yaml:7" + jobPerms},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, d, sites := scanRunOf(t, scanBranches, c.wf)
			r.siteRules(d, sites)
			assert.Equal(t, c.want, nilIfEmpty(runHits(r)))
		})
	}
}

func Test_scanRun_stepRules(t *testing.T) {
	t.Parallel()

	missing := "      - name: Upload\n        if: hashFiles('a.sarif') != ''\n        uses: github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567 # v4\n        with:\n          sarif_file: b.sarif\n"
	cases := map[string]struct {
		step string
		want []string
	}{
		"許した形の if: なら違反でない": {step: scanUploadStep},
		"SARIF のファイルが在ることを条件にすれば、if: の行に違反": {step: missing, want: []string{
			"wf/a.yaml:13 job `scan` の SARIF を送る step の if: が、許した形（" + harden.Guard + "・always() の積）ではありません。線への push の run で送らないまま成功しえます"}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, d, sites := scanRunOf(t, scanBranches, scanTool(scanTreePush, "", c.step))
			require.Len(t, sites, 1)
			r.stepRules(d, sites[0])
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
		"job が security-events: write を持てば違反でない": {wf: scanTreeTool},
		"job が permissions を持たず、workflow の permissions が security-events: write を持てば違反でない": {
			wf: "permissions:\n  security-events: write\n" + strings.Replace(scanTreeTool, "    permissions:\n      security-events: write\n", "", 1),
		},
		"job の if: が許した形でなく、permissions も無ければ、2つの違反を if: と job の行に": {
			wf: strings.Replace(scanTool(scanTreePush, "    if: github.ref == 'refs/heads/main'\n", scanUploadStep), "    permissions:\n      security-events: write\n", "", 1),
			want: []string{
				"wf/a.yaml:9 SARIF を送る step を持つ job `scan` の if: が、許した形（" + harden.Guard + "・always() の積）ではありません。線への push の run で送らないまま成功しえます",
				"wf/a.yaml:7 SARIF を送る step を持つ job `scan` の実効の permissions に `security-events: write` がありません。code scanning へ送れません",
			},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, d, sites := scanRunOf(t, scanBranches, c.wf)
			require.Len(t, sites, 1)
			_, top := lookup(d.root, "permissions")
			r.jobRules(d, sites[0].job, top)
			assert.Equal(t, c.want, nilIfEmpty(runHits(r)))
		})
	}
}
