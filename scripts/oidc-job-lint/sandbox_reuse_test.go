package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"terraform-aws-boilerplate/scripts/lib/sandboxfixture"
	"terraform-aws-boilerplate/scripts/lib/workflow"
)

// reuseStepRun は、sandbox の木の照合の step の run: の本文。
const reuseStepRun = "          if [ -e scripts/sandbox-reuse/main.go ]; then\n            make ci-sandbox-reuse RUNNER_MODE=host\n          else\n            echo \"decision=apply\" >> \"$GITHUB_OUTPUT\"\n            echo \"observed=old-base\" >> \"$GITHUB_OUTPUT\"\n          fi\n"

func sandboxTree() string { return sandboxfixture.New()[sandboxfixture.SandboxWorkflow] }

func Test_runsReuse(t *testing.T) {
	t.Parallel()

	t.Run("make ci-sandbox-reuse を持つ job は照合の job", func(t *testing.T) {
		t.Parallel()
		assert.True(t, runsReuse(jobOf(t, sandboxTree(), "sandbox-apply-reuse")))
	})
	t.Run("ほかの job は照合の job でない", func(t *testing.T) {
		t.Parallel()
		assert.False(t, runsReuse(jobOf(t, sandboxTree(), "sandbox-source-check")))
		assert.False(t, runsReuse(jobOf(t, sandboxTree(), "apply-sandbox-identity")))
	})
}

func Test_requiresTerm(t *testing.T) {
	t.Parallel()

	pattern := `needs\.r\.outputs\.decision\s*==\s*'apply'`
	for name, c := range map[string]struct {
		cond string
		want bool
	}{
		"&& の項の1つとして持つ": {"${{ needs.a.result == 'success' && needs.r.outputs.decision == 'apply' }}", true},
		"項が1つだけ":        {"${{ needs.r.outputs.decision == 'apply' }}", true},
		"項が無い":          {"${{ needs.a.result == 'success' }}", false},
		"|| の中に包む":      {"${{ needs.r.outputs.decision == 'apply' || true }}", false},
		"括弧で包む":         {"${{ (needs.r.outputs.decision == 'apply') }}", false},
		"値が reuse":      {"${{ needs.r.outputs.decision == 'reuse' }}", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, requiresTerm(c.cond, pattern))
		})
	}
}

func Test_checkSandboxReuse(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, src, id string) string {
		t.Helper()
		return messages(checkSandboxReuse(jobOf(t, src, id), sandboxInfo(src), formatted))
	}

	t.Run("sandbox の木の2つの apply の job は違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, check(t, sandboxTree(), "apply-sandbox-identity"))
		assert.Empty(t, check(t, sandboxTree(), "apply-sandbox-workload"))
	})

	for name, c := range map[string]struct{ from, to, want string }{
		"needs から照合の job を外す": {", sandbox-root-check, sandbox-apply-reuse]\n", ", sandbox-root-check]\n", "照合の job をちょうど1つ置いて"},
		"if: から照合の成功を外す":      {"needs.sandbox-apply-reuse.result == 'success' && needs.sandbox-apply-reuse.outputs.decision == 'apply' && (startsWith(github.head_ref, 'release/') || startsWith(github.head_ref, 'hotfix/')) }} # branch-set: lines\n    runs-on: ubuntu-24.04\n    environment: sandbox-apply-identity", "needs.sandbox-apply-reuse.outputs.decision == 'apply' && (startsWith(github.head_ref, 'release/') || startsWith(github.head_ref, 'hotfix/')) }} # branch-set: lines\n    runs-on: ubuntu-24.04\n    environment: sandbox-apply-identity", "needs.sandbox-apply-reuse.result == 'success' と needs.sandbox-apply-reuse.outputs.decision == 'apply' を含めて"},
		"if: から apply の指示を外す": {"needs.sandbox-apply-reuse.result == 'success' && needs.sandbox-apply-reuse.outputs.decision == 'apply' && (startsWith(github.head_ref, 'release/') || startsWith(github.head_ref, 'hotfix/')) }} # branch-set: lines\n    runs-on: ubuntu-24.04\n    environment: sandbox-apply-identity", "needs.sandbox-apply-reuse.result == 'success' && (startsWith(github.head_ref, 'release/') || startsWith(github.head_ref, 'hotfix/')) }} # branch-set: lines\n    runs-on: ubuntu-24.04\n    environment: sandbox-apply-identity", "outputs.decision == 'apply' を含めて"},
		"if: の指示を reuse にする":  {"needs.sandbox-apply-reuse.outputs.decision == 'apply' && (startsWith(github.head_ref, 'release/') || startsWith(github.head_ref, 'hotfix/')) }} # branch-set: lines\n    runs-on: ubuntu-24.04\n    environment: sandbox-apply-identity", "needs.sandbox-apply-reuse.outputs.decision == 'reuse' && (startsWith(github.head_ref, 'release/') || startsWith(github.head_ref, 'hotfix/')) }} # branch-set: lines\n    runs-on: ubuntu-24.04\n    environment: sandbox-apply-identity", "outputs.decision == 'apply' を含めて"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, check(t, sandboxSource(t, c.from, c.to), "apply-sandbox-identity"), c.want)
		})
	}

	t.Run("if: が無ければ違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxTree()
		job := jobOf(t, src, "apply-sandbox-identity")
		var lines []workflow.Line
		for _, l := range job.Lines {
			if !strings.HasPrefix(l.Text, "    if:") {
				lines = append(lines, l)
			}
		}
		job.Lines = lines
		assert.Contains(t, messages(checkSandboxReuse(job, sandboxInfo(src), formatted)), "outputs.decision == 'apply' を含めて")
	})
}

func Test_checkRecordName(t *testing.T) {
	t.Parallel()

	t.Run("sandbox の木の apply の step の名前は違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkRecordName(jobOf(t, sandboxTree(), "apply-sandbox-identity"), formatted))
		assert.Empty(t, checkRecordName(jobOf(t, sandboxTree(), "apply-sandbox-workload"), formatted))
	})
	for name, c := range map[string]struct{ from, to string }{
		"記録を外す":                    {"      - name: Apply the identity root for pull request ${{ github.event.pull_request.number }} from ${{ github.head_ref }} to ${{ github.base_ref }} at ${{ github.event.pull_request.head.sha }}\n", "      - name: Apply the identity root\n"},
		"head の commit を base にする": {"Apply the identity root for pull request ${{ github.event.pull_request.number }} from ${{ github.head_ref }} to ${{ github.base_ref }} at ${{ github.event.pull_request.head.sha }}", "Apply the identity root for pull request ${{ github.event.pull_request.number }} from ${{ github.head_ref }} to ${{ github.base_ref }} at ${{ github.event.pull_request.base.sha }}"},
		"番号の前に # を置く（YAML のコメントになる）": {"Apply the identity root for pull request ${{", "Apply the identity root for pull request #${{"},
		"別の root の名前にする":             {"      - name: Apply the identity root for", "      - name: Apply the workload root for"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			src := sandboxSource(t, c.from, c.to)
			assert.Contains(t, messages(checkRecordName(jobOf(t, src, "apply-sandbox-identity"), formatted)), "apply の step の名前を `Apply the identity root for pull request")
		})
	}
	t.Run("apply の step が無ければ違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "        run: make ci-apply-sandbox-identity RUNNER_MODE=host\n", "        run: echo x\n")
		assert.Contains(t, messages(checkRecordName(jobOf(t, src, "apply-sandbox-identity"), formatted)), "apply の step（make ci-apply-*）がありません")
	})
	t.Run("apply の step を YAML として読めなければ違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "        run: make ci-apply-sandbox-identity RUNNER_MODE=host\n", "        run: make ci-apply-sandbox-identity RUNNER_MODE=host\n        run: [\n")
		assert.Contains(t, messages(checkRecordName(jobOf(t, src, "apply-sandbox-identity"), formatted)), "apply の step を YAML として読めません")
	})
}

func Test_checkReuseJob(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, src string) string {
		t.Helper()
		return messages(checkReuseJob(jobOf(t, src, "sandbox-apply-reuse"), jobOf(t, src, "apply-sandbox-workload"), sandboxInfo(src), formatted))
	}
	t.Run("sandbox の木の照合の job は違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, check(t, sandboxTree()))
	})
	for name, c := range map[string]struct{ from, to, want string }{
		"permissions に id-token を足す":     {"      pull-requests: read\n    outputs:", "      pull-requests: read\n      id-token: write\n    outputs:", "permissions は actions: read・contents: read・deployments: read・pull-requests: read だけ"},
		"permissions から deployments を外す": {"      deployments: read\n      pull-requests: read\n    outputs:", "      pull-requests: read\n    outputs:", "permissions は"},
		"permissions を書き込みにする":           {"      pull-requests: read\n    outputs:", "      pull-requests: write\n    outputs:", "permissions は"},
		"environment を置く":                {"  sandbox-apply-reuse:\n", "  sandbox-apply-reuse:\n    environment: sandbox-apply\n", "environment: を置かないで"},
		"if: を置く":                        {"  sandbox-apply-reuse:\n", "  sandbox-apply-reuse:\n    if: ${{ always() }}\n", "if: を置かないで"},
		"continue-on-error を置く":          {"  sandbox-apply-reuse:\n", "  sandbox-apply-reuse:\n    continue-on-error: true\n", "continue-on-error: を置かないで"},
		"needs から出所の検査を外す":               {"  sandbox-apply-reuse:\n    needs: [sandbox-source-check, ", "  sandbox-apply-reuse:\n    needs: [", "needs は、apply の job の前提の検査の job"},
		"checkout を head にする":            {"      - uses: actions/checkout@0000000000000000000000000000000000000000\n        with:\n          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: false\n      - uses: actions/setup-go@0000000000000000000000000000000000000000\n        with:\n          go-version-file: scripts/go.mod\n          cache: false\n" + sandboxfixture.DownloadStep + "      - name: Check for", "      - uses: actions/checkout@0000000000000000000000000000000000000000\n        with:\n          ref: ${{ github.event.pull_request.head.sha }}\n          persist-credentials: false\n      - uses: actions/setup-go@0000000000000000000000000000000000000000\n        with:\n          go-version-file: scripts/go.mod\n          cache: false\n" + sandboxfixture.DownloadStep + "      - name: Check for", "ref: ${{ github.event.pull_request.base.sha }} を置いて"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, check(t, sandboxSource(t, c.from, c.to)), c.want)
		})
	}
	t.Run("permissions が無ければ違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "    permissions:\n      contents: read\n      actions: read\n      deployments: read\n      pull-requests: read\n", "")
		assert.Contains(t, check(t, src), "permissions は")
	})
}

func Test_checkReuseSteps(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, src string) string {
		t.Helper()
		return messages(checkReuseSteps(jobOf(t, src, "sandbox-apply-reuse"), sandboxInfo(src), formatted))
	}
	t.Run("sandbox の木の照合の job の step は違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, check(t, sandboxTree()))
	})
	t.Run("照合の step より前に別の run: を置けば違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "      - name: Check for a trusted success", "      - run: echo x >> \"$GITHUB_ENV\"\n      - name: Check for a trusted success")
		assert.Contains(t, check(t, src), "置ける step は")
	})
	t.Run("照合の step が無ければ違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "        id: reuse\n", "        id: other\n")
		assert.Contains(t, check(t, src), "id: reuse で make ci-sandbox-reuse を走らせる step を置いて")
	})
	t.Run("照合の step が2つあれば違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "      - name: Check for a trusted success of the same commit\n", "      - id: reuse\n        run: make ci-sandbox-reuse RUNNER_MODE=host\n      - name: Check for a trusted success of the same commit\n")
		assert.Contains(t, check(t, src), "照合の step（id: reuse）を1つに")
	})
	t.Run("拒否の step を照合の step の後に置けば違反", func(t *testing.T) {
		t.Parallel()
		start := strings.Index(sandboxTree(), "  sandbox-apply-reuse:\n")
		reuseJob := sandboxTree()[start:strings.Index(sandboxTree(), "  apply-sandbox-identity:\n")]
		i0 := strings.Index(reuseJob, "      - name: Refuse untrusted Pull Requests\n")
		i1 := strings.Index(reuseJob, "      - uses: actions/checkout@")
		moved := reuseJob[:i0] + reuseJob[i1:] + reuseJob[i0:i1]
		src := strings.Replace(sandboxTree(), reuseJob, moved, 1)
		assert.Contains(t, check(t, src), "id が refuse-untrusted の step を置いて")
	})
	t.Run("refuse-stale の本文を変えれば違反", func(t *testing.T) {
		t.Parallel()
		job := sandboxTree()
		start := strings.Index(job, "  sandbox-apply-reuse:\n")
		end := strings.Index(job, "  apply-sandbox-identity:\n")
		blk := job[start:end]
		changed := strings.Replace(blk, `          test "$SHA" = "$head" || exit 1`, `          test "$SHA" = "$head" || true`, 1)
		assert.Contains(t, check(t, strings.Replace(job, blk, changed, 1)), "refuse-stale")
	})
}

func Test_checkReuseStep(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, src string) string {
		t.Helper()
		for _, step := range workflow.SplitSteps(jobOf(t, src, "sandbox-apply-reuse")) {
			if hasStepID(step, reuseStepID) {
				return messages(checkReuseStep(step, "sandbox-apply-reuse", formatted))
			}
		}
		t.Fatal("照合の step がありません")
		return ""
	}
	t.Run("sandbox の木の照合の step は違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, check(t, sandboxTree()))
	})
	for name, c := range map[string]struct{ from, to, want string }{
		"if: を置く":                      {"        id: reuse\n", "        id: reuse\n        if: false\n", "照合の step に置けるキーは"},
		"continue-on-error を置く":        {"        id: reuse\n", "        id: reuse\n        continue-on-error: true\n", "照合の step に置けるキーは"},
		"env に BASH_ENV を足す":           {"          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n        run: |\n          if [ -e scripts/sandbox-reuse", "          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n          BASH_ENV: /tmp/x\n        run: |\n          if [ -e scripts/sandbox-reuse", "env: は"},
		"HEAD_SHA を base の commit にする": {"          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n        run: |\n          if [ -e scripts/sandbox-reuse", "          HEAD_SHA: ${{ github.event.pull_request.base.sha }}\n        run: |\n          if [ -e scripts/sandbox-reuse", "env: は"},
		"古い base の分岐を常に apply にする":     {reuseStepRun, "          echo \"decision=apply\" >> \"$GITHUB_OUTPUT\"\n", "run: は、base の木に照合器が在れば"},
		"照合の後に後続のコマンドを置く":              {"            make ci-sandbox-reuse RUNNER_MODE=host\n", "            make ci-sandbox-reuse RUNNER_MODE=host || true\n", "run: は、base の木に照合器が在れば"},
		"古い base の分岐で reuse を書く":       {"            echo \"decision=apply\" >> \"$GITHUB_OUTPUT\"\n", "            echo \"decision=reuse\" >> \"$GITHUB_OUTPUT\"\n", "run: は、base の木に照合器が在れば"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, check(t, sandboxSource(t, c.from, c.to)), c.want)
		})
	}
	t.Run("YAML として読めなければ違反", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, check(t, sandboxSource(t, "        id: reuse\n", "        id: reuse\n        env: [\n")), "YAML として読めません")
	})
}

func Test_checkReuseOutputs(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, src string) string {
		t.Helper()
		return messages(checkReuseOutputs(jobOf(t, src, "sandbox-apply-reuse"), formatted))
	}
	t.Run("sandbox の木の照合の job の outputs は違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, check(t, sandboxTree()))
	})
	for name, c := range map[string]struct{ from, to, want string }{
		"decision を外す":      {"      decision: ${{ steps.reuse.outputs.decision }}\n", "", "outputs に decision:"},
		"decision に固定の値を置く": {"      decision: ${{ steps.reuse.outputs.decision }}\n", "      decision: reuse\n", "同じ名前の出力だけ"},
		"別の名前の出力を写す":        {"      decision: ${{ steps.reuse.outputs.decision }}\n", "      decision: ${{ steps.reuse.outputs.observed }}\n", "同じ名前の出力だけ"},
		"別の step の出力を写す":    {"      decision: ${{ steps.reuse.outputs.decision }}\n", "      decision: ${{ steps.other.outputs.decision }}\n", "同じ名前の出力だけ"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, check(t, sandboxSource(t, c.from, c.to)), c.want)
		})
	}
}
