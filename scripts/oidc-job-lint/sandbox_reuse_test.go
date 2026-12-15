package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/sandboxfixture"
	"terraform-aws-boilerplate/scripts/lib/workflow"
)

func sandboxTree() string { return sandboxfixture.New()[sandboxfixture.SandboxWorkflow] }

// reuseSource は、sandbox の木の照合の job の中だけで from を to に置き換えた workflow を返します。
func reuseSource(t *testing.T, from, to string) string {
	t.Helper()
	src := sandboxTree()
	start := strings.Index(src, "  sandbox-apply-reuse:\n")
	end := strings.Index(src, "  apply-sandbox-identity:\n")
	blk := src[start:end]
	if !strings.Contains(blk, from) {
		t.Fatalf("照合の job に置き換え元 %q がありません", from)
	}
	return src[:start] + strings.Replace(blk, from, to, 1) + src[end:]
}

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
	// block は、木の job id の本体を、別の id で写した job を返す（同じ workflow に実在する job を足すため）。
	block := func(t *testing.T, src, id, next, newID string) string {
		t.Helper()
		start := strings.Index(src, "  "+id+":\n")
		end := strings.Index(src, "  "+next+":\n")
		require.True(t, start >= 0 && end > start, id)
		return strings.Replace(src[start:end], "  "+id+":\n", "  "+newID+":\n", 1)
	}
	checkFor := func(t *testing.T, src, applyID string) []lintreport.Finding {
		t.Helper()
		return checkReuseJob(jobOf(t, src, "sandbox-apply-reuse"), jobOf(t, src, applyID), sandboxInfo(src), formatted)
	}
	withJob := func(t *testing.T, src, job string) string {
		t.Helper()
		return strings.Replace(src, "  sandbox-apply-reuse:\n", job+"  sandbox-apply-reuse:\n", 1)
	}
	identityNeeds := "    needs: [sandbox-source-check, sandbox-infra-code-gate, sandbox-resource-order-check, sandbox-layer-check, sandbox-root-check, sandbox-apply-reuse]\n"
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
		"needs から出所の検査を外す":               {"  sandbox-apply-reuse:\n    needs: [sandbox-source-check]", "  sandbox-apply-reuse:\n    needs: [sandbox-root-check]", "needs は、apply の job の前提の検査の job のうち出所の検査の job（sandbox-source-check）だけ"},
		"needs に木の検査を足す":                 {"  sandbox-apply-reuse:\n    needs: [sandbox-source-check]", "  sandbox-apply-reuse:\n    needs: [sandbox-source-check, sandbox-layer-check]", "出所の検査の job（sandbox-source-check）だけ"},
		"needs を空にする":                    {"  sandbox-apply-reuse:\n    needs: [sandbox-source-check]", "  sandbox-apply-reuse:\n    needs: []", "出所の検査の job（sandbox-source-check）だけ"},
		"checkout を head にする":            {"      - uses: actions/checkout@0000000000000000000000000000000000000000\n        with:\n          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: false\n      - uses: actions/setup-go@0000000000000000000000000000000000000000\n        with:\n          go-version-file: scripts/go.mod\n          cache: false\n" + sandboxfixture.DownloadStep + "      - name: Check for", "      - uses: actions/checkout@0000000000000000000000000000000000000000\n        with:\n          ref: ${{ github.event.pull_request.head.sha }}\n          persist-credentials: false\n      - uses: actions/setup-go@0000000000000000000000000000000000000000\n        with:\n          go-version-file: scripts/go.mod\n          cache: false\n" + sandboxfixture.DownloadStep + "      - name: Check for", "ref: ${{ github.event.pull_request.base.sha }} を置いて"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, check(t, sandboxSource(t, c.from, c.to)), c.want)
		})
	}
	t.Run("apply の job の前提に出所の検査の job が無ければ、照合の needs が空でも違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "    needs: [sandbox-source-check, sandbox-infra-code-gate, sandbox-resource-order-check, sandbox-layer-check, sandbox-root-check, sandbox-apply-reuse, apply-sandbox-identity]",
			"    needs: [sandbox-infra-code-gate, sandbox-resource-order-check, sandbox-layer-check, sandbox-root-check, sandbox-apply-reuse, apply-sandbox-identity]")
		src = strings.Replace(src, "  sandbox-apply-reuse:\n    needs: [sandbox-source-check]", "  sandbox-apply-reuse:\n    needs: []", 1)
		assert.Contains(t, check(t, src), "出所の検査の job（）だけ")
	})
	gatesLine := "    needs: [sandbox-source-check, sandbox-infra-code-gate, sandbox-resource-order-check, sandbox-layer-check, sandbox-root-check, sandbox-apply-reuse, apply-sandbox-identity]"
	for name, to := range map[string]string{
		"apply の job の前提から木の検査を1つ外す": "    needs: [sandbox-source-check, sandbox-infra-code-gate, sandbox-resource-order-check, sandbox-root-check, sandbox-apply-reuse, apply-sandbox-identity]",
	} {
		t.Run(name+"なら、照合器と判定器の宣言とずれるので違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, check(t, sandboxSource(t, gatesLine, to)), "照合器と判定器の宣言（sandbox-infra-code-gate, sandbox-layer-check, sandbox-resource-order-check, sandbox-root-check, sandbox-source-check）と同じに")
		})
	}
	t.Run("前提の検査の job の id を workflow の中だけで改めれば、照合器と判定器の宣言とずれるので違反", func(t *testing.T) {
		t.Parallel()
		src := strings.ReplaceAll(sandboxTree(), "sandbox-layer-check", "sandbox-layers-check")
		assert.Contains(t, check(t, src), "の前提の検査の job（sandbox-infra-code-gate, sandbox-layers-check, sandbox-resource-order-check, sandbox-root-check, sandbox-source-check）を、照合器と判定器の宣言")
	})
	t.Run("apply の job の needs の末尾に、行の読み取りが拾わない形の前提を足せば違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "    needs: [sandbox-source-check, sandbox-infra-code-gate, sandbox-resource-order-check, sandbox-layer-check, sandbox-root-check, sandbox-apply-reuse, apply-sandbox-identity]",
			"    needs:\n      - sandbox-source-check\n      - sandbox-infra-code-gate\n      - sandbox-resource-order-check\n      - sandbox-layer-check\n      - sandbox-root-check\n      - sandbox-apply-reuse\n      - apply-sandbox-identity\n      -\n        extra-check")
		assert.Contains(t, check(t, src), "job apply-sandbox-workload の needs: を、1行の値・フローの並び・1行に1つのブロックの並びのどれかで")
	})
	t.Run("前提の検査の job に strategy: を置けば違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "  sandbox-layer-check:\n", "  sandbox-layer-check:\n    strategy:\n      matrix:\n        part: [a, b]\n")
		got := checkFor(t, src, "apply-sandbox-workload")
		require.Len(t, got, 1, messages(got))
		assert.Equal(t, jobOf(t, src, "sandbox-layer-check").Lines[0].Number, got[0].Line)
		assert.Contains(t, got[0].Message, "前提の検査の job sandbox-layer-check に strategy: を置かないで")
	})

	t.Run("同じ workflow にあるが apply の前提でない出所の検査を照合が待てば違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxTree()
		src = withJob(t, src, block(t, src, "sandbox-source-check", "sandbox-infra-code-gate", "sandbox-source-check-2"))
		src = strings.Replace(src, "  sandbox-apply-reuse:\n    needs: [sandbox-source-check]", "  sandbox-apply-reuse:\n    needs: [sandbox-source-check, sandbox-source-check-2]", 1)
		assert.Contains(t, messages(checkFor(t, src, "apply-sandbox-workload")), "出所の検査の job（sandbox-source-check）だけ")
	})

	t.Run("identity の前提だけに宣言の外の実在する検査を足せば、identity だけが違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxTree()
		src = withJob(t, src, block(t, src, "sandbox-layer-check", "sandbox-root-check", "sandbox-layer-check-2"))
		src = strings.Replace(src, identityNeeds, "    needs: [sandbox-source-check, sandbox-infra-code-gate, sandbox-resource-order-check, sandbox-layer-check, sandbox-layer-check-2, sandbox-root-check, sandbox-apply-reuse]\n", 1)
		got := checkFor(t, src, "apply-sandbox-identity")
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "apply の job apply-sandbox-identity の前提の検査の job（sandbox-infra-code-gate, sandbox-layer-check, sandbox-layer-check-2,")
		assert.Empty(t, checkFor(t, src, "apply-sandbox-workload"))
	})

	t.Run("workload の前提だけから宣言の検査を外せば、workload だけが違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "    needs: [sandbox-source-check, sandbox-infra-code-gate, sandbox-resource-order-check, sandbox-layer-check, sandbox-root-check, sandbox-apply-reuse, apply-sandbox-identity]",
			"    needs: [sandbox-source-check, sandbox-infra-code-gate, sandbox-resource-order-check, sandbox-root-check, sandbox-apply-reuse, apply-sandbox-identity]")
		got := checkFor(t, src, "apply-sandbox-workload")
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "apply の job apply-sandbox-workload の前提の検査の job")
		assert.Empty(t, checkFor(t, src, "apply-sandbox-identity"))
	})

	t.Run("照合の needs に行の読み取りが拾わない木の検査があれば、照合の job の違反が1件", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "  sandbox-apply-reuse:\n    needs: [sandbox-source-check]", "  sandbox-apply-reuse:\n    needs:\n      - sandbox-source-check\n      -\n        sandbox-layer-check")
		reuse := jobOf(t, src, "sandbox-apply-reuse")
		got := checkFor(t, src, "apply-sandbox-workload")
		require.Len(t, got, 1, messages(got))
		assert.Equal(t, reuse.Number, got[0].Line)
		assert.Contains(t, got[0].Message, "job sandbox-apply-reuse の needs: を")
	})

	t.Run("出所の検査が無く照合の needs が空なら、照合の needs と workload の前提の違反が1件ずつ", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "    needs: [sandbox-source-check, sandbox-infra-code-gate, sandbox-resource-order-check, sandbox-layer-check, sandbox-root-check, sandbox-apply-reuse, apply-sandbox-identity]",
			"    needs: [sandbox-infra-code-gate, sandbox-resource-order-check, sandbox-layer-check, sandbox-root-check, sandbox-apply-reuse, apply-sandbox-identity]")
		src = strings.Replace(src, "  sandbox-apply-reuse:\n    needs: [sandbox-source-check]", "  sandbox-apply-reuse:\n    needs: []", 1)
		got := checkFor(t, src, "apply-sandbox-workload")
		require.Len(t, got, 2, messages(got))
		assert.Contains(t, messages(got), "出所の検査の job（）だけ")
		assert.Contains(t, messages(got), "apply の job apply-sandbox-workload の前提の検査の job")
	})

	t.Run("前提の検査の job に name: を置けば違反", func(t *testing.T) {
		t.Parallel()
		src := sandboxSource(t, "  sandbox-layer-check:\n", "  sandbox-layer-check:\n    name: Layer check\n")
		got := checkFor(t, src, "apply-sandbox-workload")
		require.Len(t, got, 1, messages(got))
		assert.Equal(t, jobOf(t, src, "sandbox-layer-check").Lines[0].Number, got[0].Line)
		assert.Contains(t, got[0].Message, "前提の検査の job sandbox-layer-check に name: を置かないで")
	})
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
	t.Run("checkout を拒否の step より前に置けば違反", func(t *testing.T) {
		t.Parallel()
		job := sandboxTree()
		start := strings.Index(job, "  sandbox-apply-reuse:\n")
		blk := job[start:strings.Index(job, "  apply-sandbox-identity:\n")]
		r0 := strings.Index(blk, "      - name: Refuse untrusted Pull Requests\n")
		c0 := strings.Index(blk, "      - uses: actions/checkout@")
		c1 := strings.Index(blk, "      - uses: actions/setup-go@")
		moved := blk[:r0] + blk[c0:c1] + blk[r0:c0] + blk[c1:]
		assert.Contains(t, check(t, strings.Replace(job, blk, moved, 1)), "拒否の2つの step の後ろに置いて")
	})
	for name, c := range map[string]struct{ from, to, want string }{
		"checkout に token を渡す":                      {"          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: false\n      - uses: actions/setup-go", "          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: false\n          token: ${{ secrets.X }}\n      - uses: actions/setup-go", "with: に置ける key は ref・fetch-depth・persist-credentials だけ"},
		"checkout の persist-credentials を true にする": {"          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: false\n      - uses: actions/setup-go", "          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: true\n      - uses: actions/setup-go", "persist-credentials は false に"},
		"setup-go に token を渡す":                      {"          go-version-file: scripts/go.mod\n          cache: false\n" + sandboxfixture.DownloadStep + "      - name: Check for", "          go-version-file: scripts/go.mod\n          cache: false\n          token: ${{ secrets.X }}\n" + sandboxfixture.DownloadStep + "      - name: Check for", "with: に置ける key は go-version-file・cache・cache-dependency-path だけ"},
		"setup-go の許した入力に secret を渡す":               {"          go-version-file: scripts/go.mod\n          cache: false\n" + sandboxfixture.DownloadStep + "      - name: Check for", "          go-version-file: ${{ secrets.X }}\n          cache: false\n" + sandboxfixture.DownloadStep + "      - name: Check for", "with: の go-version-file に式を置かないで"},
		"checkout の persist-credentials を外す":        {"          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: false\n      - uses: actions/setup-go", "          ref: ${{ github.event.pull_request.base.sha }}\n      - uses: actions/setup-go", "persist-credentials: false を置いて"},
		"checkout の ref を別の行に置いた字面だけ残し、実際の値を変える":    {"          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: false\n      - uses: actions/setup-go", "          ref: |-\n            ${{ secrets.X }}\n          persist-credentials: false\n        # ref: ${{ github.event.pull_request.base.sha }}\n      - uses: actions/setup-go", "ref は ${{ github.event.pull_request.base.sha }} にして"},
		"checkout の ref を外し、字面を name にだけ残す":         {"      - uses: actions/checkout@0000000000000000000000000000000000000000\n        with:\n          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: false\n      - uses: actions/setup-go", "      - name: |-\n          ref: ${{ github.event.pull_request.base.sha }}\n        uses: actions/checkout@0000000000000000000000000000000000000000\n        with:\n          persist-credentials: false\n      - uses: actions/setup-go", "with: に ref: ${{ github.event.pull_request.base.sha }} を置いて"},
		"checkout の fetch-depth に式を置く":              {"          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: false\n      - uses: actions/setup-go", "          ref: ${{ github.event.pull_request.base.sha }}\n          fetch-depth: ${{ secrets.X }}\n          persist-credentials: false\n      - uses: actions/setup-go", "with: の fetch-depth に式を置かないで"},
		"checkout に env を置く":                        {"          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: false\n      - uses: actions/setup-go", "          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: false\n        env:\n          X: y\n      - uses: actions/setup-go", "置けるキーは name・uses・with だけ"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, check(t, reuseSource(t, c.from, c.to)), c.want)
		})
	}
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
		"env に BASH_ENV を足す":           {"          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n        run: |\n          make ci-sandbox-reuse", "          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n          BASH_ENV: /tmp/x\n        run: |\n          make ci-sandbox-reuse", "env: は"},
		"HEAD_SHA を base の commit にする": {"          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n        run: |\n          make ci-sandbox-reuse", "          HEAD_SHA: ${{ github.event.pull_request.base.sha }}\n        run: |\n          make ci-sandbox-reuse", "env: は"},
		"照合の後に後続のコマンドを置く":              {"          make ci-sandbox-reuse RUNNER_MODE=host\n", "          make ci-sandbox-reuse RUNNER_MODE=host || true\n", "run: は make ci-sandbox-reuse RUNNER_MODE=host の1行だけ"},
		"照合の前に apply の指示を書く":           {"          make ci-sandbox-reuse RUNNER_MODE=host\n", "          echo decision=apply >> \"$GITHUB_OUTPUT\"\n          make ci-sandbox-reuse RUNNER_MODE=host\n", "run: は make ci-sandbox-reuse RUNNER_MODE=host の1行だけ"},
		"照合せずに apply を指示する":            {"          make ci-sandbox-reuse RUNNER_MODE=host\n", "          echo decision=apply >> \"$GITHUB_OUTPUT\"\n", "run: は make ci-sandbox-reuse RUNNER_MODE=host の1行だけ"},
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
		"decision を外す":       {"      decision: ${{ steps.reuse.outputs.decision }}\n", "", "outputs に decision: ${{ steps.reuse.outputs.decision }} を置いてください。apply の job と判定がそれを読みます"},
		"source-run を外す":     {"      source-run: ${{ steps.reuse.outputs.source-run }}\n", "", "outputs に source-run: ${{ steps.reuse.outputs.source-run }} を置いてください。判定がそれを読みます"},
		"source-attempt を外す": {"      source-attempt: ${{ steps.reuse.outputs.source-attempt }}\n", "", "outputs に source-attempt:"},
		"source-sha を外す":     {"      source-sha: ${{ steps.reuse.outputs.source-sha }}\n", "", "outputs に source-sha:"},
		"source-pr を外す":      {"      source-pr: ${{ steps.reuse.outputs.source-pr }}\n", "", "outputs に source-pr:"},
		"decision に固定の値を置く":  {"      decision: ${{ steps.reuse.outputs.decision }}\n", "      decision: reuse\n", "同じ名前の出力だけ"},
		"別の名前の出力を写す":         {"      decision: ${{ steps.reuse.outputs.decision }}\n", "      decision: ${{ steps.reuse.outputs.observed }}\n", "同じ名前の出力だけ"},
		"別の step の出力を写す":     {"      decision: ${{ steps.reuse.outputs.decision }}\n", "      decision: ${{ steps.other.outputs.decision }}\n", "同じ名前の出力だけ"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, check(t, sandboxSource(t, c.from, c.to)), c.want)
		})
	}
}

func Test_checkActionWith(t *testing.T) {
	t.Parallel()

	step := func(t *testing.T, src, uses string) workflow.Step {
		t.Helper()
		for _, st := range workflow.SplitSteps(jobOf(t, src, "sandbox-apply-reuse")) {
			if strings.Contains(st.Lines[0].Text, uses) {
				return st
			}
		}
		t.Fatalf("%s の step がありません", uses)
		return workflow.Step{}
	}
	t.Run("sandbox の木の checkout と setup-go は違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkActionWith(step(t, sandboxTree(), "actions/checkout@"), "j", "actions/checkout", checkoutWith, formatted))
		assert.Empty(t, checkActionWith(step(t, sandboxTree(), "actions/setup-go@"), "j", "actions/setup-go", setupGoWith, formatted))
	})
	t.Run("with: が mapping でなければ違反", func(t *testing.T) {
		t.Parallel()
		src := reuseSource(t, "        with:\n          ref: ${{ github.event.pull_request.base.sha }}\n          persist-credentials: false\n", "        with: x\n")
		assert.Contains(t, messages(checkActionWith(step(t, src, "actions/checkout@"), "j", "actions/checkout", checkoutWith, formatted)), "with: を読めません")
	})
	t.Run("YAML として読めなければ違反", func(t *testing.T) {
		t.Parallel()
		src := reuseSource(t, "          persist-credentials: false\n      - uses: actions/setup-go", "          persist-credentials: [\n      - uses: actions/setup-go")
		assert.Contains(t, messages(checkActionWith(step(t, src, "actions/checkout@"), "j", "actions/checkout", checkoutWith, formatted)), "YAML として読めません")
	})
}

func Test_yamlNeeds(t *testing.T) {
	t.Parallel()

	job := func(body string) workflow.Job {
		var j workflow.Job
		for i, l := range strings.Split(body, "\n") {
			j.Lines = append(j.Lines, workflow.Line{Number: i + 1, Text: l})
		}
		return j
	}
	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"1行の値":   {"    needs: a\n    runs-on: x", []string{"a"}},
		"フローの並び": {"    needs: [a, b]", []string{"a", "b"}},
		"項目が複数行に渡るブロックの並び": {"    needs:\n      - a\n      -\n        b", []string{"a", "b"}},
		"needs が無ければ空":     {"    runs-on: x", nil},
	} {
		t.Run(name+"を読む", func(t *testing.T) {
			t.Parallel()
			got, err := yamlNeeds(job(c.body))
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
	for name, body := range map[string]string{
		"名前でない要素":         "    needs: [a, {b: c}]",
		"mapping の値":      "    needs: {a: b}",
		"YAML として読めない":    "    needs: [a\n",
		"本体が mapping でない": "    - a",
		"本体が空":            "",
	} {
		t.Run(name+"ならエラー", func(t *testing.T) {
			t.Parallel()
			_, err := yamlNeeds(job(body))
			require.Error(t, err)
			if name != "YAML として読めない" {
				require.ErrorIs(t, err, errNeedsShape)
			}
		})
	}
}
