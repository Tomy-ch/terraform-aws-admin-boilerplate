package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
)

var scanBranches = branchdecl.Branches{
	Deploy: []branchdecl.DeployBranch{{Branch: "develop", Env: "dev"}},
	Lines:  branchdecl.Lines{Release: "release/", Hotfix: "hotfix/"},
}

const scanUploadStep = "      - name: Upload\n        if: always()\n        uses: github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567 # v4\n"

// scanTool は、起動 on と、SARIF を送る step を持つ job の本体（if: の行 jobIf と steps）を持つ走査の workflow。
func scanTool(on, jobIf string, steps ...string) string {
	return "on:\n" + on + "jobs:\n  scan:\n    runs-on: x\n" + jobIf + "    steps:\n" + strings.Join(steps, "")
}

const (
	scanDeployPush = "  push:\n    branches:\n      - 'develop'\n  workflow_call:\n"
	scanLinesPush  = "  push:\n    branches:\n      - 'develop'\n      - 'release/**'\n      - 'hotfix/**'\n  schedule:\n    - cron: '0 0 * * 1'\n"
)

// scanCaller は、line-verify.yaml の、file を呼ぶ job（permissions の行 perms）。
func scanCaller(file, perms string) string {
	return "  call-x:\n    uses: ./.github/workflows/" + file + "\n" + perms
}

const scanCallerPerms = "    permissions:\n      contents: read\n      security-events: write\n"

func scanLineVerify(callers ...string) string {
	return "on:\n  push:\njobs:\n" + strings.Join(callers, "") + "  line-gate:\n    runs-on: x\n"
}

// scanDocs は、workflow の名前と本文の組から、scanFindings の docs と byName を作ります。
func scanDocs(t *testing.T, files map[string]string) ([]wfDoc, map[string]wfDoc) {
	t.Helper()
	byName := map[string]wfDoc{}
	docs := make([]wfDoc, 0, len(files))
	for name, src := range files {
		d := parsed(t, "wf/"+name, src)
		docs = append(docs, d)
		byName[name] = d
	}
	return docs, byName
}

func Test_scanFindings(t *testing.T) {
	t.Parallel()

	run := func(t *testing.T, files map[string]string) string {
		t.Helper()
		docs, byName := scanDocs(t, files)
		got := scanFindings(scanBranches, "wf", docs, byName, nil)
		for _, f := range got {
			assert.True(t, strings.HasPrefix(f.Message, scanPrefix), f.Message)
		}
		return messages(got)
	}

	t.Run("デプロイブランチだけの push の workflow を線の検証が送れる形で呼べば違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, run(t, map[string]string{
			"tool.yaml":         scanTool(scanDeployPush, "", scanUploadStep),
			lineVerifyFile:      scanLineVerify(scanCaller("tool.yaml", scanCallerPerms)),
			"scorecard.yaml":    scanTool(scanLinesPush, "    if: ${{ github.event_name == 'schedule' }}\n", scanUploadStep),
			"no-sarif.yaml":     scanTool("  push:\n    branches:\n      - 'develop'\n", "    if: ${{ github.event_name == 'push' }}\n", "      - run: make x\n"),
			"all-branches.yaml": scanTool("  push:\n", "", scanUploadStep),
		}))
	})

	t.Run("SARIF を送る step の無い workflow は、線で走らなくても対象にしない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, run(t, map[string]string{
			"tool.yaml":    scanTool(scanDeployPush, "", "      - uses: actions/upload-artifact@0123456789abcdef0123456789abcdef01234567\n"),
			lineVerifyFile: scanLineVerify(),
		}))
	})

	t.Run("push が線を含まず線の検証からも呼ばれなければ、push の行を名指して違反", func(t *testing.T) {
		t.Parallel()
		docs, byName := scanDocs(t, map[string]string{
			"tool.yaml":    scanTool(scanDeployPush, "", scanUploadStep),
			lineVerifyFile: scanLineVerify(scanCaller("other.yaml", scanCallerPerms)),
		})
		got := scanFindings(scanBranches, "wf", docs, byName, nil)
		require.Len(t, got, 1)
		assert.Equal(t, "wf/tool.yaml", got[0].File)
		assert.Equal(t, 2, got[0].Line)
		assert.Contains(t, got[0].Message, "自身の push が線（release/**・hotfix/**）を path で絞らずに含まず、line-verify.yaml からも呼ばれません")
	})

	t.Run("push の無い workflow が線の検証から呼ばれなければ違反", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, run(t, map[string]string{
			"tool.yaml":    scanTool("  workflow_call:\n", "", scanUploadStep),
			lineVerifyFile: scanLineVerify(),
		}), "tool.yaml は github/codeql-action/upload-sarif の step を持ちますが")
	})

	t.Run("line-verify.yaml が無ければ、push が線を含まない workflow は違反", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, run(t, map[string]string{
			"tool.yaml": scanTool(scanDeployPush, "", scanUploadStep),
		}), "line-verify.yaml からも呼ばれません")
	})

	t.Run("読めなかった line-verify.yaml は、ほかの検査に任せて重ねて報せない", func(t *testing.T) {
		t.Parallel()
		docs, byName := scanDocs(t, map[string]string{"tool.yaml": scanTool(scanDeployPush, "", scanUploadStep)})
		assert.Empty(t, scanFindings(scanBranches, "wf", docs, byName, map[string]bool{lineVerifyFile: true}))
	})

	t.Run("線が宣言に1件も無ければ、通さずに違反にする", func(t *testing.T) {
		t.Parallel()
		docs, byName := scanDocs(t, map[string]string{"tool.yaml": scanTool("  push:\n", "", scanUploadStep)})
		got := scanFindings(branchdecl.Branches{Deploy: scanBranches.Deploy}, "wf", docs, byName, nil)
		require.Len(t, got, 1)
		assert.Equal(t, branchdecl.File, got[0].File)
		assert.Contains(t, got[0].Message, "線が宣言に1件もありません")
	})

	t.Run("呼ぶ job が security-events: write を持たなければ、line-verify.yaml の job を名指して違反", func(t *testing.T) {
		t.Parallel()
		for name, perms := range map[string]string{
			"permissions が無い":     "",
			"read しか無い":           "    permissions:\n      security-events: read\n",
			"security-events が無い": "    permissions:\n      contents: read\n",
		} {
			docs, byName := scanDocs(t, map[string]string{
				"tool.yaml":    scanTool(scanDeployPush, "", scanUploadStep),
				lineVerifyFile: scanLineVerify(scanCaller("tool.yaml", perms)),
			})
			got := scanFindings(scanBranches, "wf", docs, byName, nil)
			require.Len(t, got, 1, name)
			assert.Equal(t, "wf/line-verify.yaml", got[0].File, name)
			assert.Equal(t, 4, got[0].Line, name)
			assert.Contains(t, got[0].Message, "tool.yaml を呼ぶ job `call-x` の permissions に `security-events: write` を置いてください", name)
		}
	})

	t.Run("線の検証から呼ばれる workflow の送る step の if: がイベントか ref に依れば、step の if: の行を名指して違反", func(t *testing.T) {
		t.Parallel()
		for _, cond := range []string{
			"always() && github.event_name == 'push'",
			"${{ github.ref == 'refs/heads/develop' }}",
			"github.event.pull_request.head.repo.fork == false",
			"startsWith(github.head_ref, 'x')",
			"github.base_ref != ''",
			"github.ref_name == 'develop'",
			"GitHub.Event_Name == 'push'",
			"github['event_name'] == 'push'",
		} {
			step := strings.Replace(scanUploadStep, "if: always()", "if: "+cond, 1)
			docs, byName := scanDocs(t, map[string]string{
				"tool.yaml":    scanTool(scanDeployPush, "", "      - run: make x\n", step),
				lineVerifyFile: scanLineVerify(scanCaller("tool.yaml", scanCallerPerms)),
			})
			got := scanFindings(scanBranches, "wf", docs, byName, nil)
			require.Len(t, got, 1, cond)
			assert.Equal(t, "wf/tool.yaml", got[0].File, cond)
			assert.Equal(t, 12, got[0].Line, cond)
			assert.Contains(t, got[0].Message, "job `scan` の github/codeql-action/upload-sarif の step の if: がイベントか ref に依ります", cond)
		}
	})

	t.Run("送る step を持つ job の if: がイベントに依れば、job の if: の行を名指して違反", func(t *testing.T) {
		t.Parallel()
		docs, byName := scanDocs(t, map[string]string{
			"tool.yaml":    scanTool(scanDeployPush, "    if: ${{ github.event_name == 'push' }}\n", scanUploadStep),
			lineVerifyFile: scanLineVerify(scanCaller("tool.yaml", scanCallerPerms)),
		})
		got := scanFindings(scanBranches, "wf", docs, byName, nil)
		require.Len(t, got, 1)
		assert.Equal(t, 9, got[0].Line)
		assert.Contains(t, got[0].Message, "step を持つ job `scan` の if: がイベントか ref に依ります")
	})

	t.Run("送る step を持たない別の job の if: のイベントの条件は見ない", func(t *testing.T) {
		t.Parallel()
		src := scanTool(scanDeployPush, "", scanUploadStep) + "  comment:\n    if: ${{ github.event_name == 'pull_request' }}\n    runs-on: x\n    steps:\n      - run: make y\n"
		assert.Empty(t, run(t, map[string]string{
			"tool.yaml":    src,
			lineVerifyFile: scanLineVerify(scanCaller("tool.yaml", scanCallerPerms)),
		}))
	})

	t.Run("送る step が2つ目の job にあっても、その job の if: と step の if: を見る", func(t *testing.T) {
		t.Parallel()
		step := strings.Replace(scanUploadStep, "if: always()", "if: github.event_name == 'push'", 1)
		src := "on:\n" + scanDeployPush + "jobs:\n  first:\n    runs-on: x\n    steps:\n      - run: make x\n" +
			"  second:\n    if: github.ref == 'refs/heads/develop'\n    runs-on: x\n    steps:\n" + step
		got := run(t, map[string]string{
			"tool.yaml":    src,
			lineVerifyFile: scanLineVerify(scanCaller("tool.yaml", scanCallerPerms)),
		})
		assert.Contains(t, got, "job `second` の github/codeql-action/upload-sarif の step の if:")
		assert.Contains(t, got, "step を持つ job `second` の if:")
	})

	t.Run("自身の push が線を含み呼ばれない workflow は、送る step の if: がイベントに依っても対象にしない", func(t *testing.T) {
		t.Parallel()
		step := strings.Replace(scanUploadStep, "if: always()", "if: github.event_name == 'push'", 1)
		assert.Empty(t, run(t, map[string]string{
			"tool.yaml":    scanTool(scanLinesPush, "", step),
			lineVerifyFile: scanLineVerify(),
		}))
	})

	t.Run("upload-sarif の名前は大文字小文字と版の指定に依らず数える", func(t *testing.T) {
		t.Parallel()
		step := strings.Replace(scanUploadStep, "github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567", "GitHub/CodeQL-Action/upload-sarif", 1)
		assert.Contains(t, run(t, map[string]string{
			"tool.yaml":    scanTool(scanDeployPush, "", step),
			lineVerifyFile: scanLineVerify(),
		}), "line-verify.yaml からも呼ばれません")
	})
}

func Test_pushCoversLines(t *testing.T) {
	t.Parallel()

	prefixes := []string{"release/", "hotfix/"}
	for name, c := range map[string]struct {
		on   string
		want bool
	}{
		"push の値が空":                 {on: "  push:\n", want: true},
		"push の配列の記法":               {on: "[push, workflow_call]\n", want: true},
		"branches が両方の線を含む":         {on: "  push:\n    branches:\n      - 'develop'\n      - 'release/**'\n      - 'hotfix/**'\n", want: true},
		"branches が ** を含む":         {on: "  push:\n    branches:\n      - '**'\n", want: true},
		"branches を持たず tags も持たない":  {on: "  push:\n    types: [x]\n", want: true},
		"push が無い":                  {on: "  workflow_call:\n", want: false},
		"branches が片方の線だけ":          {on: "  push:\n    branches:\n      - 'release/**'\n", want: false},
		"branches がデプロイブランチだけ":      {on: "  push:\n    branches:\n      - 'develop'\n", want: false},
		"線の pattern が深さを限る":         {on: "  push:\n    branches:\n      - 'release/*'\n      - 'hotfix/*'\n", want: false},
		"paths で絞る":                 {on: "  push:\n    branches:\n      - 'release/**'\n      - 'hotfix/**'\n    paths:\n      - 'x'\n", want: false},
		"paths-ignore で絞る":          {on: "  push:\n    paths-ignore:\n      - 'x'\n", want: false},
		"branches-ignore を持つ":       {on: "  push:\n    branches-ignore:\n      - 'x'\n", want: false},
		"tags だけを持つ":                {on: "  push:\n    tags:\n      - 'v*'\n", want: false},
		"tags-ignore だけを持つ":         {on: "  push:\n    tags-ignore:\n      - 'v*'\n", want: false},
		"branches に否定の pattern がある": {on: "  push:\n    branches:\n      - 'release/**'\n      - 'hotfix/**'\n      - '!release/x'\n", want: false},
		"branches が一覧でない":           {on: "  push:\n    branches: 'release/**'\n", want: false},
		"push の値がマッピングでも空でもない":      {on: "  push: x\n", want: false},
		"branches の要素がスカラーでない":      {on: "  push:\n    branches:\n      - [a]\n      - 'release/**'\n      - 'hotfix/**'\n", want: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "on:\n" + c.on + "jobs:\n  x:\n    runs-on: x\n"
			if strings.HasPrefix(c.on, "[") {
				src = "on: " + c.on + "jobs:\n  x:\n    runs-on: x\n"
			}
			assert.Equal(t, c.want, pushCoversLines(parsed(t, "wf/x.yaml", src), prefixes))
		})
	}
}

func Test_lineGlobs(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"release/**", "hotfix/**"}, lineGlobs([]string{"release/", "hotfix/"}))
	assert.Empty(t, lineGlobs(nil))
}
