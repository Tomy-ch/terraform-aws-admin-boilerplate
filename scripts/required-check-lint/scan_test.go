package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/harden"
	"terraform-aws-boilerplate/scripts/lib/lintreport"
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
)

// scanCaller は、line-verify.yaml の、file を呼ぶ job（permissions の行 perms）。
func scanCaller(file, perms string) string {
	return "  call-x:\n    uses: ./.github/workflows/" + file + "\n" + perms
}

const scanCallerPerms = "    permissions:\n      contents: read\n      security-events: write\n"

// scanLineVerify は、線を push の branches に持つ line-verify.yaml。最初の呼ぶ job は 7 行目に来る。
func scanLineVerify(callers ...string) string {
	return "on:\n  push:\n    branches:\n      - 'release/**'\n      - 'hotfix/**'\njobs:\n" + strings.Join(callers, "") + "  line-gate:\n    runs-on: x\n"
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

	actions := map[string]bool{".github/actions/up": true}
	find := func(t *testing.T, files map[string]string) []scanHit {
		t.Helper()
		docs, byName := scanDocs(t, files)
		got := scanFindings(scanBranches, "wf", docs, byName, nil, actions)
		out := make([]scanHit, 0, len(got))
		for _, f := range got {
			assert.True(t, strings.HasPrefix(f.Message, scanPrefix), f.Message)
			out = append(out, scanHit{file: f.File, line: f.Line, message: f.Message})
		}
		return out
	}
	one := func(t *testing.T, files map[string]string) scanHit {
		t.Helper()
		got := find(t, files)
		require.Len(t, got, 1, got)
		return got[0]
	}
	called := func(tool string) map[string]string {
		return map[string]string{"tool.yaml": tool, lineVerifyFile: scanLineVerify(scanCaller("tool.yaml", scanCallerPerms))}
	}

	t.Run("デプロイブランチだけの push の workflow を線の検証が送れる形で呼べば違反なし", func(t *testing.T) {
		t.Parallel()
		guarded := strings.Replace(scanUploadStep, "if: always()", "if: "+harden.Guard+" && always() && hashFiles('out/r.sarif') != ''", 1)
		assert.Empty(t, find(t, map[string]string{
			"tool.yaml":         scanTool(scanDeployPush, "    if: ${{ always() }}\n", guarded),
			"local.yaml":        scanTool(scanDeployPush, "", "      - uses: ./.github/actions/up\n"),
			lineVerifyFile:      scanLineVerify(scanCaller("tool.yaml", scanCallerPerms), strings.Replace(scanCaller("local.yaml", scanCallerPerms), "call-x", "call-y", 1)),
			"scorecard.yaml":    scanTool(scanLinesPush, "    if: ${{ github.event_name == 'schedule' }}\n", scanUploadStep),
			"no-sarif.yaml":     scanTool("  push:\n    branches:\n      - 'develop'\n", "    if: ${{ github.event_name == 'push' }}\n", "      - run: make x\n"),
			"all-branches.yaml": scanTool("  push:\n", "", scanUploadStep),
			"pr-gate.yaml":      "on:\n  pull_request:\njobs:\n  call-tool:\n    uses: ./.github/workflows/tool.yaml\n",
		}))
	})

	t.Run("SARIF を送る step の無い workflow は、線で走らなくても対象にしない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, find(t, map[string]string{
			"tool.yaml":    scanTool(scanDeployPush, "", "      - uses: actions/upload-artifact@0123456789abcdef0123456789abcdef01234567\n", "      - uses: ./.github/actions/other\n"),
			lineVerifyFile: scanLineVerify(),
		}))
	})

	t.Run("push が線を含まず線の検証からも呼ばれなければ、push の行を名指して違反", func(t *testing.T) {
		t.Parallel()
		got := one(t, map[string]string{
			"tool.yaml":    scanTool(scanDeployPush, "", scanUploadStep),
			lineVerifyFile: scanLineVerify(scanCaller("other.yaml", scanCallerPerms)),
		})
		assert.Equal(t, scanHit{file: "wf/tool.yaml", line: 2, message: scanPrefix + "tool.yaml は SARIF を送る step を持ちますが、自身の push が線（release/**・hotfix/**）を path で絞らずに含まず、line-verify.yaml からも呼ばれません。既定ブランチの code scanning が更新されません"}, got)
	})

	t.Run("送る composite action を使う workflow も、線で走らなければ違反", func(t *testing.T) {
		t.Parallel()
		got := one(t, map[string]string{
			"tool.yaml":    scanTool(scanDeployPush, "", "      - uses: ./.github/actions/up/\n"),
			lineVerifyFile: scanLineVerify(),
		})
		assert.Contains(t, got.message, "tool.yaml は SARIF を送る step を持ちますが")
	})

	t.Run("push の無い workflow が線の検証から呼ばれなければ、1 行目を名指して違反", func(t *testing.T) {
		t.Parallel()
		got := one(t, map[string]string{
			"tool.yaml":    scanTool("  workflow_call:\n", "", scanUploadStep),
			lineVerifyFile: scanLineVerify(),
		})
		assert.Equal(t, 1, got.line)
		assert.Contains(t, got.message, "line-verify.yaml からも呼ばれません")
	})

	t.Run("line-verify.yaml が無ければ、push が線を含まない workflow は違反", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, one(t, map[string]string{"tool.yaml": scanTool(scanDeployPush, "", scanUploadStep)}).message, "line-verify.yaml からも呼ばれません")
	})

	t.Run("読めなかった line-verify.yaml は、ほかの検査に任せて重ねて報せない", func(t *testing.T) {
		t.Parallel()
		docs, byName := scanDocs(t, map[string]string{"tool.yaml": scanTool(scanDeployPush, "", scanUploadStep)})
		assert.Empty(t, scanFindings(scanBranches, "wf", docs, byName, map[string]bool{lineVerifyFile: true}, nil))
	})

	t.Run("線が宣言に1件も無ければ、通さずに違反にする", func(t *testing.T) {
		t.Parallel()
		docs, byName := scanDocs(t, map[string]string{"tool.yaml": scanTool("  push:\n", "", scanUploadStep)})
		got := scanFindings(branchdecl.Branches{Deploy: scanBranches.Deploy}, "wf", docs, byName, nil, nil)
		require.Len(t, got, 1)
		assert.Equal(t, branchdecl.File, got[0].File)
		assert.Contains(t, got[0].Message, "線が宣言に1件もありません")
	})

	t.Run("line-verify.yaml の push が線を含まなければ、呼ばれていても自身の push が線を含まない workflow は違反", func(t *testing.T) {
		t.Parallel()
		for name, on := range map[string]string{
			"デプロイブランチだけ": "on:\n  push:\n    branches:\n      - 'develop'\n",
			"片方の線だけ":     "on:\n  push:\n    branches:\n      - 'release/**'\n",
			"path で絞る":   "on:\n  push:\n    paths:\n      - 'x'\n",
			"push が無い":   "on:\n  workflow_dispatch:\n",
		} {
			lv := on + "jobs:\n" + scanCaller("tool.yaml", scanCallerPerms)
			got := one(t, map[string]string{"tool.yaml": scanTool(scanDeployPush, "", scanUploadStep), lineVerifyFile: lv})
			assert.Equal(t, "wf/tool.yaml", got.file, name)
			assert.Contains(t, got.message, "line-verify.yaml から呼ばれますが、line-verify.yaml の push が線（release/**・hotfix/**）を path で絞らずに含まず、自身の push も含みません", name)
		}
	})

	t.Run("呼ぶ job が security-events: write を持たなければ、line-verify.yaml の job を名指して違反", func(t *testing.T) {
		t.Parallel()
		for name, perms := range map[string]string{
			"permissions が無い":         "",
			"read しか無い":               "    permissions:\n      security-events: read\n",
			"security-events が無い":     "    permissions:\n      contents: read\n",
			"permissions がスカラーの read": "    permissions: read-all\n",
		} {
			got := one(t, map[string]string{
				"tool.yaml":    scanTool(scanDeployPush, "", scanUploadStep),
				lineVerifyFile: scanLineVerify(scanCaller("tool.yaml", perms)),
			})
			assert.Equal(t, scanHit{file: "wf/line-verify.yaml", line: 7, message: scanPrefix + "tool.yaml を呼ぶ job `call-x` の permissions に `security-events: write` を置いてください。呼ばれた run が code scanning へ送れません"}, got, name)
		}
	})

	t.Run("送る job の実効の permissions が security-events: write を持たなければ、その job を名指して違反", func(t *testing.T) {
		t.Parallel()
		for name, tool := range map[string]string{
			"job が read だけ":            strings.Replace(scanTool(scanDeployPush, "", scanUploadStep), "security-events: write", "security-events: read", 1),
			"job が持たず workflow も持たない":  strings.Replace(scanTool(scanDeployPush, "", scanUploadStep), "    permissions:\n      security-events: write\n", "", 1),
			"job が持たず workflow が read": "permissions:\n  contents: read\n" + strings.Replace(scanTool(scanDeployPush, "", scanUploadStep), "    permissions:\n      security-events: write\n", "", 1),
		} {
			got := one(t, called(tool))
			assert.Equal(t, "wf/tool.yaml", got.file, name)
			assert.Contains(t, got.message, "SARIF を送る step を持つ job `scan` の実効の permissions に `security-events: write` がありません", name)
		}
	})

	t.Run("送る job が permissions を持たなくても、workflow の permissions が与えれば違反なし", func(t *testing.T) {
		t.Parallel()
		tool := "permissions:\n  security-events: write\n" + strings.Replace(scanTool(scanDeployPush, "", scanUploadStep), "    permissions:\n      security-events: write\n", "", 1)
		assert.Empty(t, find(t, called(tool)))
	})

	t.Run("線の検証から呼ばれる workflow の送る step の if: が許した形でなければ、step の if: の行を名指して違反", func(t *testing.T) {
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
			got := one(t, called(scanTool(scanDeployPush, "", "      - run: make x\n", step)))
			assert.Equal(t, "wf/tool.yaml", got.file, cond)
			assert.Equal(t, 14, got.line, cond)
			assert.Contains(t, got.message, "job `scan` の SARIF を送る step の if: が、許した形", cond)
		}
	})

	t.Run("送る step を持つ job の if: が許した形でなければ、job の if: の行を名指して違反", func(t *testing.T) {
		t.Parallel()
		got := one(t, called(scanTool(scanDeployPush, "    if: ${{ github.event_name == 'push' }}\n", scanUploadStep)))
		assert.Equal(t, 11, got.line)
		assert.Contains(t, got.message, "SARIF を送る step を持つ job `scan` の if: が、許した形")
	})

	t.Run("送る composite action の step の if: も同じ形を課す", func(t *testing.T) {
		t.Parallel()
		got := one(t, called(scanTool(scanDeployPush, "", "      - if: ${{ false }}\n        uses: ./.github/actions/up\n")))
		assert.Contains(t, got.message, "job `scan` の SARIF を送る step の if:")
	})

	t.Run("送る step を持たない別の job の if: と permissions は見ない", func(t *testing.T) {
		t.Parallel()
		src := scanTool(scanDeployPush, "", scanUploadStep) + "  comment:\n    if: ${{ github.event_name == 'pull_request' }}\n    runs-on: x\n    steps:\n      - run: make y\n"
		assert.Empty(t, find(t, called(src)))
	})

	t.Run("送る step が2つ目の job にあっても、その job の if: と permissions と step の if: を見る", func(t *testing.T) {
		t.Parallel()
		step := strings.Replace(scanUploadStep, "if: always()", "if: github.event_name == 'push'", 1)
		src := "on:\n" + scanDeployPush + "jobs:\n  first:\n    runs-on: x\n    steps:\n      - run: make x\n" +
			"  second:\n    if: github.ref == 'refs/heads/develop'\n    runs-on: x\n    steps:\n" + step
		got := messages(scanFindingsOf(t, called(src), actions))
		assert.Contains(t, got, "job `second` の SARIF を送る step の if:")
		assert.Contains(t, got, "SARIF を送る step を持つ job `second` の if:")
		assert.Contains(t, got, "SARIF を送る step を持つ job `second` の実効の permissions")
		assert.NotContains(t, got, "`first`")
	})

	t.Run("自身の push が線を含み呼ばれない workflow は、if: と permissions を対象にしない", func(t *testing.T) {
		t.Parallel()
		step := strings.Replace(scanUploadStep, "if: always()", "if: github.event_name == 'push'", 1)
		tool := strings.Replace(scanTool(scanLinesPush, "", step), "security-events: write", "contents: read", 1)
		assert.Empty(t, find(t, map[string]string{"tool.yaml": tool, lineVerifyFile: scanLineVerify()}))
	})

	t.Run("upload-sarif の名前は大文字小文字と版の指定に依らず数える", func(t *testing.T) {
		t.Parallel()
		step := strings.Replace(scanUploadStep, "github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567", "GitHub/CodeQL-Action/upload-sarif", 1)
		assert.Contains(t, one(t, map[string]string{"tool.yaml": scanTool(scanDeployPush, "", step), lineVerifyFile: scanLineVerify()}).message, "line-verify.yaml からも呼ばれません")
	})

	t.Run("線の検証が呼ぶ workflow が送る reusable workflow を入れ子で呼べば、その job を名指して違反", func(t *testing.T) {
		t.Parallel()
		wrapper := "on:\n  workflow_call:\njobs:\n  ok:\n    runs-on: x\n    steps:\n      - run: make x\n  inner:\n    uses: ./.github/workflows/tool.yaml\n"
		got := one(t, map[string]string{
			"tool.yaml":    scanTool(scanLinesPush, "", scanUploadStep),
			"wrapper.yaml": wrapper,
			"mid.yaml":     "on:\n  workflow_call:\njobs:\n  deeper:\n    uses: ./.github/workflows/tool.yaml\n",
			lineVerifyFile: scanLineVerify(scanCaller("wrapper.yaml", scanCallerPerms)),
		})
		assert.Equal(t, scanHit{file: "wf/wrapper.yaml", line: 8, message: scanPrefix + "line-verify.yaml から呼ばれる wrapper.yaml の job `inner` が、SARIF を送る reusable workflow を入れ子で呼びます。入れ子の送信は扱えません。line-verify.yaml から直接呼んでください"}, got)
	})

	t.Run("2段の入れ子でも、線の検証が呼ぶ workflow の job を名指して違反", func(t *testing.T) {
		t.Parallel()
		got := one(t, map[string]string{
			"tool.yaml":    scanTool(scanLinesPush, "", scanUploadStep),
			"mid.yaml":     "on:\n  workflow_call:\njobs:\n  deeper:\n    uses: ./.github/workflows/tool.yaml\n",
			"wrapper.yaml": "on:\n  workflow_call:\njobs:\n  inner:\n    uses: ./.github/workflows/mid.yaml\n",
			lineVerifyFile: scanLineVerify(scanCaller("wrapper.yaml", scanCallerPerms)),
		})
		assert.Equal(t, "wf/wrapper.yaml", got.file)
		assert.Contains(t, got.message, "job `inner` が、SARIF を送る reusable workflow を入れ子で呼びます")
	})
}

// scanHit は、Finding を比べやすくした写し。
type scanHit struct {
	file    string
	line    int
	message string
}

// scanTree は、validTree の a.yaml を SARIF を送る workflow にし、line-verify.yaml が線への push でそれを送れる形で呼ぶ木に、
// files を重ねたもの（値が空のファイルは消す）。
func scanTree(files map[string]string) map[string]string {
	tree := validTree()
	tree["wf/a.yaml"] = "on:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n    permissions:\n      security-events: write\n    steps:\n" +
		"      - if: always()\n        uses: github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567\n"
	tree["wf/line-verify.yaml"] = strings.Replace(strings.Replace(tree["wf/line-verify.yaml"],
		"      - 'main'\n", "      - 'release/**'\n      - 'hotfix/**'\n", 1),
		"    uses: ./.github/workflows/a.yaml\n", "    uses: ./.github/workflows/a.yaml\n    permissions:\n      security-events: write\n", 1)
	for k, v := range files {
		if v == "" {
			delete(tree, k)
			continue
		}
		tree[k] = v
	}
	return tree
}

func scanFindingsOf(t *testing.T, files map[string]string, actions map[string]bool) []lintreport.Finding {
	t.Helper()
	docs, byName := scanDocs(t, files)
	return scanFindings(scanBranches, "wf", docs, byName, nil, actions)
}
