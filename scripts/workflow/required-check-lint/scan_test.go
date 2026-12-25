package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/harden"
	"scripts/lib/lintreport"
)

var scanBranches = branchdecl.Branches{
	Deploy: []branchdecl.DeployBranch{{Branch: "develop", Env: "dev"}},
	Lines:  branchdecl.Lines{Release: "release/", Hotfix: "hotfix/"},
}

const scanUploadStep = "      - name: Upload\n        if: always()\n        uses: github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567 # v4\n"

// scanTool は、起動 on と、SARIF を送る step を持つ job（security-events: write を持つ）の本体（if: の行 jobIf と steps）を
// 持つ走査の workflow。job `scan` は 7 行目、jobIf は 11 行目に来る（on が4行のとき）。
func scanTool(on, jobIf string, steps ...string) string {
	return "on:\n" + on + "jobs:\n  scan:\n    runs-on: x\n    permissions:\n      security-events: write\n" + jobIf + "    steps:\n" + strings.Join(steps, "")
}

const (
	scanDeployPush = "  push:\n    branches:\n      - 'develop'\n  workflow_call:\n"
	scanLinesPush  = "  push:\n    branches:\n      - 'develop'\n      - 'release/**'\n      - 'hotfix/**'\n  schedule:\n    - cron: '0 0 * * 1'\n"
	// scanTreePush は、生成した起動条件の push と同じ、線だけの push。
	scanTreePush = "  push:\n    branches:\n      - 'release/**'\n      - 'hotfix/**'\n"
)

// scanDecl は、tool.yaml と local.yaml を、線の検証が結果を受け取る検査とする宣言。
var scanDecl = checksdecl.Decl{Checks: []checksdecl.Check{
	declCheck("tool", "tool.yaml", checksdecl.ScopeTree, true), declCheck("local", "local.yaml", checksdecl.ScopeTree, true),
	declCheck("change", "change.yaml", checksdecl.ScopeChange, true), declCheck("optional", "optional.yaml", checksdecl.ScopeTree, false),
}}

// scanDocs は、workflow の名前と本文の組から、scanFindings の docs を作ります。
func scanDocs(t *testing.T, files map[string]string) []wfDoc {
	t.Helper()
	docs := make([]wfDoc, 0, len(files))
	for name, src := range files {
		docs = append(docs, parsed(t, "wf/"+name, src))
	}
	return docs
}

func Test_scanFindings(t *testing.T) {
	t.Parallel()

	actions := actionSet{uploads: map[string]bool{".github/actions/up": true}}
	find := func(t *testing.T, files map[string]string) []scanHit {
		t.Helper()
		return scanHitsOf(t, files, actions)
	}
	one := func(t *testing.T, files map[string]string) scanHit {
		t.Helper()
		got := find(t, files)
		require.Len(t, got, 1, got)
		return got[0]
	}
	tree := func(tool string) map[string]string {
		return map[string]string{"tool.yaml": tool}
	}

	t.Run("線への push で送れる形の木の検査と、線を含む push の workflow は違反なし", func(t *testing.T) {
		t.Parallel()
		guarded := strings.Replace(scanUploadStep, "if: always()", "if: "+harden.Guard+" && always() && hashFiles('out/r.sarif') != ''", 1)
		assert.Empty(t, find(t, map[string]string{
			"tool.yaml":         scanTool(scanTreePush, "    if: ${{ always() }}\n", guarded),
			"local.yaml":        scanTool(scanTreePush, "", "      - uses: ./.github/actions/up\n"),
			"scorecard.yaml":    scanTool(scanLinesPush, "    if: ${{ github.event_name == 'schedule' }}\n", scanUploadStep),
			"no-sarif.yaml":     scanTool("  push:\n    branches:\n      - 'develop'\n", "    if: ${{ github.event_name == 'push' }}\n", "      - run: make x\n"),
			"all-branches.yaml": scanTool("  push:\n", "", scanUploadStep),
		}))
	})

	t.Run("起動が schedule と workflow_dispatch だけの SARIF を送る workflow は対象にしない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, find(t, map[string]string{
			"weekly.yaml": scanTool("  schedule:\n    - cron: '0 0 * * 1'\n  workflow_dispatch:\n", "", scanUploadStep),
		}))
	})

	t.Run("schedule に workflow_call を足した SARIF を送る workflow は、線で走らなければ違反", func(t *testing.T) {
		t.Parallel()
		got := one(t, map[string]string{
			"weekly.yaml": scanTool("  schedule:\n    - cron: '0 0 * * 1'\n  workflow_call:\n", "", scanUploadStep),
		})
		assert.Equal(t, "wf/weekly.yaml", got.file)
		assert.Contains(t, got.message, "weekly.yaml は SARIF を送る step を持ちますが")
	})

	t.Run("workflow_dispatch だけの SARIF を送る workflow は、線で走らなければ違反", func(t *testing.T) {
		t.Parallel()
		got := one(t, map[string]string{
			"manual.yaml": scanTool("  workflow_dispatch:\n", "", scanUploadStep),
		})
		assert.Contains(t, got.message, "manual.yaml は SARIF を送る step を持ちますが")
	})

	t.Run("SARIF を送る step の無い workflow は、線で走らなくても対象にしない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, find(t, map[string]string{
			"tool.yaml": scanTool(scanDeployPush, "", "      - uses: actions/upload-artifact@0123456789abcdef0123456789abcdef01234567\n", "      - uses: ./.github/actions/other\n"),
		}))
	})

	t.Run("push が線を含まなければ、push の行を名指して違反", func(t *testing.T) {
		t.Parallel()
		got := one(t, map[string]string{
			"tool.yaml": scanTool(scanDeployPush, "", scanUploadStep),
		})
		assert.Equal(t, scanHit{file: "wf/tool.yaml", line: 2, message: scanPrefix + "tool.yaml は SARIF を送る step を持ちますが、自身の push が線（release/**・hotfix/**）を path で絞らずに含みません。既定ブランチの code scanning が更新されません"}, got)
	})

	t.Run("送る composite action を使う workflow も、線で走らなければ違反", func(t *testing.T) {
		t.Parallel()
		got := one(t, map[string]string{
			"tool.yaml": scanTool(scanDeployPush, "", "      - uses: ./.github/actions/up/\n"),
		})
		assert.Contains(t, got.message, "tool.yaml は SARIF を送る step を持ちますが")
	})

	t.Run("push の無い workflow は、ほかの workflow から線で呼ばれても、1 行目を名指して違反", func(t *testing.T) {
		t.Parallel()
		got := one(t, map[string]string{
			"tool.yaml":   scanTool("  workflow_call:\n", "", scanUploadStep),
			"caller.yaml": "on:\n  push:\njobs:\n  c:\n    uses: ./.github/workflows/tool.yaml\n",
		})
		assert.Equal(t, "wf/tool.yaml", got.file)
		assert.Equal(t, 1, got.line)
		assert.Contains(t, got.message, "自身の push が線（release/**・hotfix/**）を path で絞らずに含みません")
	})

	t.Run("線が宣言に1件も無ければ、通さずに違反にする", func(t *testing.T) {
		t.Parallel()
		docs := scanDocs(t, map[string]string{"tool.yaml": scanTool("  push:\n", "", scanUploadStep)})
		got := scanFindings(branchdecl.Branches{Deploy: scanBranches.Deploy}, scanDecl, docs, actionSet{})
		require.Len(t, got, 1)
		assert.Equal(t, branchdecl.File, got[0].File)
		assert.Contains(t, got[0].Message, "線が宣言に1件もありません")
	})

	t.Run("送る job の実効の permissions が security-events: write を持たなければ、その job を名指して違反", func(t *testing.T) {
		t.Parallel()
		for name, tool := range map[string]string{
			"job が read だけ":            strings.Replace(scanTool(scanTreePush, "", scanUploadStep), "security-events: write", "security-events: read", 1),
			"job が持たず workflow も持たない":  strings.Replace(scanTool(scanTreePush, "", scanUploadStep), "    permissions:\n      security-events: write\n", "", 1),
			"job が持たず workflow が read": "permissions:\n  contents: read\n" + strings.Replace(scanTool(scanTreePush, "", scanUploadStep), "    permissions:\n      security-events: write\n", "", 1),
		} {
			got := one(t, tree(tool))
			assert.Equal(t, "wf/tool.yaml", got.file, name)
			assert.Contains(t, got.message, "SARIF を送る step を持つ job `scan` の実効の permissions に `security-events: write` がありません", name)
		}
	})

	t.Run("送る job が permissions を持たなくても、workflow の permissions が与えれば違反なし", func(t *testing.T) {
		t.Parallel()
		tool := "permissions:\n  security-events: write\n" + strings.Replace(scanTool(scanTreePush, "", scanUploadStep), "    permissions:\n      security-events: write\n", "", 1)
		assert.Empty(t, find(t, tree(tool)))
	})

	t.Run("木の検査の workflow の送る step の if: が許した形でなければ、step の if: の行を名指して違反", func(t *testing.T) {
		t.Parallel()
		for _, cond := range []string{
			"always() && github.event_name == 'push'",
			"${{ github.ref == 'refs/heads/develop' }}",
			"github.event.pull_request.head.repo.fork == false",
			"github.workflow_ref != ''",
			"${{ false }}",
			"always() || false",
			"always() &&",
			"''",
			"hashFiles('a', 'b') != ''",
			"hashFiles('a') == ''",
			"success()",
			"(steps.harden-runner.outcome == 'success')",
		} {
			step := strings.Replace(scanUploadStep, "if: always()", "if: "+cond, 1)
			got := one(t, tree(scanTool(scanTreePush, "", "      - run: make x\n", step)))
			assert.Equal(t, "wf/tool.yaml", got.file, cond)
			assert.Equal(t, 14, got.line, cond)
			assert.Contains(t, got.message, "job `scan` の SARIF を送る step の if: が、許した形", cond)
		}
	})

	t.Run("送る step を持つ job の if: が許した形でなければ、job の if: の行を名指して違反", func(t *testing.T) {
		t.Parallel()
		got := one(t, tree(scanTool(scanTreePush, "    if: ${{ github.event_name == 'push' }}\n", scanUploadStep)))
		assert.Equal(t, 11, got.line)
		assert.Contains(t, got.message, "SARIF を送る step を持つ job `scan` の if: が、許した形")
	})

	t.Run("送る composite action の step の if: も同じ形を課す", func(t *testing.T) {
		t.Parallel()
		got := one(t, tree(scanTool(scanTreePush, "", "      - if: ${{ false }}\n        uses: ./.github/actions/up\n")))
		assert.Contains(t, got.message, "job `scan` の SARIF を送る step の if:")
	})

	t.Run("送る step を持たない別の job の if: と permissions は見ない", func(t *testing.T) {
		t.Parallel()
		src := scanTool(scanTreePush, "", scanUploadStep) + "  comment:\n    if: ${{ github.event_name == 'pull_request' }}\n    runs-on: x\n    steps:\n      - run: make y\n"
		assert.Empty(t, find(t, tree(src)))
	})

	t.Run("送る step が2つ目の job にあっても、その job の if: と permissions と step の if: を見る", func(t *testing.T) {
		t.Parallel()
		step := strings.Replace(scanUploadStep, "if: always()", "if: github.event_name == 'push'", 1)
		src := "on:\n" + scanTreePush + "jobs:\n  first:\n    runs-on: x\n    steps:\n      - run: make x\n" +
			"  second:\n    if: github.ref == 'refs/heads/develop'\n    runs-on: x\n    steps:\n" + step
		got := messages(scanFindingsOf(t, tree(src), actions))
		assert.Contains(t, got, "job `second` の SARIF を送る step の if:")
		assert.Contains(t, got, "SARIF を送る step を持つ job `second` の if:")
		assert.Contains(t, got, "SARIF を送る step を持つ job `second` の実効の permissions")
		assert.NotContains(t, got, "`first`")
	})

	t.Run("線の検証が結果を受け取らない workflow は、if: と permissions を対象にしない", func(t *testing.T) {
		t.Parallel()
		step := strings.Replace(scanUploadStep, "if: always()", "if: github.event_name == 'push'", 1)
		tool := strings.Replace(scanTool(scanLinesPush, "", step), "security-events: write", "contents: read", 1)
		assert.Empty(t, find(t, map[string]string{"other.yaml": tool, "change.yaml": tool, "optional.yaml": tool}))
	})

	t.Run("木の検査の workflow が、送る reusable workflow を入れ子で呼べば違反", func(t *testing.T) {
		t.Parallel()
		inner := scanTool(scanTreePush+"  workflow_call:\n", "", strings.Replace(scanUploadStep, "if: always()", "if: github.event_name == 'schedule'", 1))
		call := func(event, name string) string {
			return "on:\n  " + event + ":\njobs:\n  c:\n    uses: ./.github/workflows/" + name + "\n"
		}
		got := one(t, map[string]string{"tool.yaml": call("push", "mid.yaml"), "mid.yaml": call("workflow_call", "inner.yaml"), "inner.yaml": inner})
		assert.Equal(t, "wf/tool.yaml", got.file)
		assert.Equal(t, 4, got.line)
		assert.Contains(t, got.message, "job `c` が、SARIF を送る reusable workflow mid.yaml を呼びます")
	})

	t.Run("upload-sarif の名前は大文字小文字と版の指定に依らず数える", func(t *testing.T) {
		t.Parallel()
		step := strings.Replace(scanUploadStep, "github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567", "GitHub/CodeQL-Action/upload-sarif", 1)
		assert.Contains(t, one(t, map[string]string{"tool.yaml": scanTool(scanDeployPush, "", step)}).message, "tool.yaml は SARIF を送る step を持ちますが")
	})

	t.Run("送る step の hashFiles のパスが with.sarif_file と違えば、if: の行を名指して違反", func(t *testing.T) {
		t.Parallel()
		step := "      - if: always() && hashFiles('out/typo.sarif') != ''\n        uses: github/codeql-action/upload-sarif@v4\n        with:\n          sarif_file: out/r.sarif\n"
		got := one(t, tree(scanTool(scanTreePush, "", step)))
		assert.Equal(t, scanHit{file: "wf/tool.yaml", line: 12, message: scanPrefix + "job `scan` の SARIF を送る step の if: の hashFiles('out/typo.sarif') が、送るファイル（with.sarif_file: out/r.sarif）と違います。送らないまま成功しえます"}, got)
	})

	t.Run("hashFiles のパスが sarif_file と同じか、sarif_file が式なら違反なし", func(t *testing.T) {
		t.Parallel()
		for _, with := range []string{"sarif_file: ./out/r.sarif", "sarif_file: ${{ env.F }}", "category: x"} {
			step := "      - if: always() && hashFiles('out/r.sarif') != ''\n        uses: github/codeql-action/upload-sarif@v4\n        with:\n          " + with + "\n"
			assert.Empty(t, find(t, tree(scanTool(scanTreePush, "", step))), with)
		}
	})

	t.Run("送る composite action の中で、送信へ至る step の if: が許した形でなければ、定義のファイルと行を名指して違反", func(t *testing.T) {
		t.Parallel()
		for name, c := range map[string]struct {
			up, wrap, wantFile, wantKey string
			wantLine                    int
		}{
			"内側の送る step が false": {
				up: "    - if: ${{ false }}\n      uses: github/codeql-action/upload-sarif@v4\n", wrap: "    - if: always()\n      uses: ./.github/actions/up\n",
				wantFile: "actions/up/action.yaml", wantKey: ".github/actions/up", wantLine: 4,
			},
			"途中の composite action を呼ぶ step が false": {
				up: "    - if: always()\n      uses: github/codeql-action/upload-sarif@v4\n", wrap: "    - if: ${{ false }}\n      uses: ./.github/actions/up\n",
				wantFile: "actions/wrap/action.yaml", wantKey: ".github/actions/wrap", wantLine: 7,
			},
		} {
			acts := scanActions(t, map[string]string{
				"actions/up/action.yaml":   scanComposite + c.up,
				"actions/wrap/action.yaml": scanComposite + "    - run: echo\n      shell: bash\n      if: ${{ false }}\n" + c.wrap,
			})
			docs := scanDocs(t, tree(scanTool(scanTreePush, "", "      - uses: ./.github/actions/wrap\n")))
			got := scanFindings(scanBranches, scanDecl, docs, acts)
			require.Len(t, got, 1, name)
			assert.True(t, strings.HasSuffix(got[0].File, c.wantFile), got[0].File)
			assert.Equal(t, c.wantLine, got[0].Line, name)
			assert.Contains(t, got[0].Message, "composite action `"+c.wantKey+"` の、SARIF の送信へ至る step の if: が、許した形", name)
		}
	})

	t.Run("送る composite action の中の hashFiles のパスが sarif_file と違えば、定義の行を名指して違反", func(t *testing.T) {
		t.Parallel()
		acts := scanActions(t, map[string]string{
			"actions/up/action.yaml": scanComposite + "    - if: hashFiles('a.sarif') != ''\n      uses: github/codeql-action/upload-sarif@v4\n      with:\n        sarif_file: b.sarif\n",
		})
		docs := scanDocs(t, tree(scanTool(scanTreePush, "", "      - uses: ./.github/actions/up\n")))
		got := scanFindings(scanBranches, scanDecl, docs, acts)
		require.Len(t, got, 1)
		assert.Equal(t, 4, got[0].Line)
		assert.Contains(t, got[0].Message, "composite action `.github/actions/up` の SARIF を送る step の if: の hashFiles('a.sarif') が、送るファイル（with.sarif_file: b.sarif）と違います")
	})

	t.Run("線の検証が結果を受け取らない workflow の composite action の中の if: は見ない", func(t *testing.T) {
		t.Parallel()
		acts := scanActions(t, map[string]string{"actions/up/action.yaml": scanComposite + "    - if: ${{ false }}\n      uses: github/codeql-action/upload-sarif@v4\n"})
		docs := scanDocs(t, map[string]string{"other.yaml": scanTool(scanLinesPush, "", "      - uses: ./.github/actions/up\n")})
		assert.Empty(t, scanFindings(scanBranches, scanDecl, docs, acts))
	})
}

// scanHit は、Finding を比べやすくした写し。
type scanHit struct {
	file    string
	line    int
	message string
}

// scanBody は、SARIF を送る step を持つ、呼ばれる workflow の本文。
const scanBody = "on:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n    permissions:\n      security-events: write\n    steps:\n" +
	"      - if: always()\n        uses: github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567\n"

// scanTree は、validTree の a.yaml（木の検査）を SARIF を送る workflow にした木に、files を重ねたもの（値が空のファイルは
// 消す）。
func scanTree(files map[string]string) map[string]string {
	tree := validTree()
	tree["wf/a.yaml"] = withTriggers(treeDecl, treeBranches, "a.yaml", scanBody)
	tree = withCallers(tree)
	for k, v := range files {
		if v == "" {
			delete(tree, k)
			continue
		}
		tree[k] = v
	}
	return tree
}

// scanHitsOf は、files の workflow を actions で走査した違反を、どれも [scanPrefix] で始まることを確かめて scanHit で返します。
func scanHitsOf(t *testing.T, files map[string]string, actions actionSet) []scanHit {
	t.Helper()
	got := scanFindingsOf(t, files, actions)
	out := make([]scanHit, 0, len(got))
	for _, f := range got {
		assert.True(t, strings.HasPrefix(f.Message, scanPrefix), f.Message)
		out = append(out, scanHit{file: f.File, line: f.Line, message: f.Message})
	}
	return out
}

func scanFindingsOf(t *testing.T, files map[string]string, actions actionSet) []lintreport.Finding {
	t.Helper()
	docs := scanDocs(t, files)
	return scanFindings(scanBranches, scanDecl, docs, actions)
}

// scanComposite は、composite action の定義の先頭3行。続く step は 4 行目から始まる。
const scanComposite = "runs:\n  using: composite\n  steps:\n"

// scanActions は、files（actions/ の下の定義）を一時の木に置き、readUploadActions で読んだものを返します。
func scanActions(t *testing.T, files map[string]string) actionSet {
	t.Helper()
	files["wf/x.yaml"] = "on: push\n"
	got, err := readUploadActions(writeFixture(t, files) + "/wf")
	require.NoError(t, err)
	return got
}
