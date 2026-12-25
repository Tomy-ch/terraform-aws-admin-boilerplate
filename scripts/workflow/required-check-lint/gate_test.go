package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"scripts/lib/branchdecl"
	"scripts/lib/checkcallers"
	"scripts/lib/checksdecl"
	"scripts/lib/checktriggers"
	"scripts/lib/gomodules"
	"scripts/lib/harden"
	"scripts/lib/lintreport"
	"scripts/lib/requiredchecks"
)

func parsed(t *testing.T, file, src string) wfDoc {
	t.Helper()
	d, f := parseWorkflow(Source{File: file, Source: src})
	require.Nil(t, f)
	return d
}

func yamlNode(t *testing.T, src string) *yaml.Node {
	t.Helper()
	var doc yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
	return doc.Content[0]
}

func messages(findings []lintreport.Finding) string {
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		out = append(out, f.Message)
	}
	return strings.Join(out, "\n")
}

func boolPtr(v bool) *bool { return &v }

// recordAdd は、検査の add の形の関数と、それが受けた文言を書式どおりに溜める一覧を返します。
func recordAdd() (func(int, string, ...any), *[]string) {
	got := []string{}
	return func(_ int, format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) }, &got
}

// jobNode は、本体が src の job `j`（1 行目）。
func jobNode(t *testing.T, src string) wfJob {
	t.Helper()
	return wfJob{id: "j", line: 1, node: yamlNode(t, src)}
}

// stepsOf は、steps の一覧の本体 src の各 step。
func stepsOf(t *testing.T, src string) []*yaml.Node {
	t.Helper()
	_, steps := lookup(yamlNode(t, "steps:\n"+src), "steps")
	require.NotNil(t, steps)
	return steps.Content
}

func declCheck(name, workflow, scope string, req bool) checksdecl.Check {
	return checksdecl.Check{Name: name, Workflow: workflow, Paths: []string{}, Scope: scope, Required: boolPtr(req)}
}

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML / シェルの字下げを持つ。撤回: fixture を外部ファイルへ移したとき

// callersSrc は、検査2件を呼ぶ線の検証の workflow。
const callersSrc = `on:
  push:
jobs:
  settle:
    runs-on: x
    permissions:
      contents: none
    steps:
      - run: sleep 60
  # check-callers:begin jobs
  call-a:
    needs: [settle]
    uses: ./.github/workflows/a.yaml
    permissions:
      contents: read

  call-b:
    needs: [settle]
    uses: ./.github/workflows/b.yaml
    permissions:
      contents: read
  # check-callers:end
  line-gate:
    needs:
      # check-callers:begin needs
      - call-a
      - call-b
      # check-callers:end
    if: always()
    runs-on: x
    steps:
      - env:
          NEEDS: ${{ toJSON(needs) }}
        run: make ci-line-gate RUNNER_MODE=host
`

const lineVerifySrc = `on:
  push:
jobs:
  settle:
    runs-on: x
    permissions:
      contents: none
    steps:
      - run: sleep 60
  # check-callers:begin jobs
  call-a:
    needs: [settle]
    uses: ./.github/workflows/a.yaml
    permissions:
      contents: read
  # check-callers:end
  line-gate:
    needs:
      # check-callers:begin needs
      - call-a
      # check-callers:end
    if: always()
    runs-on: x
    steps:
      - env:
          NEEDS: ${{ toJSON(needs) }}
        run: make ci-line-gate RUNNER_MODE=host
`

const scheduledVerifySrc = `on:
  schedule:
    - cron: '7 3 * * *'
  workflow_dispatch:
jobs:
  # check-callers:begin jobs
  call-a:
    uses: ./.github/workflows/a.yaml
    permissions:
      contents: read
  # check-callers:end
  notify-failure:
    needs:
      # check-callers:begin needs
      - call-a
      # check-callers:end
    if: ${{ always() && github.event_name == 'schedule' && (contains(needs.*.result, 'failure') || contains(needs.*.result, 'cancelled')) }}
    uses: ./.github/workflows/notify.yaml
    with:
      failed-job: scheduled-verify
`

// downloadStep は、判定の job が inline で持つ、go-modules の action の download と同じ step（job の steps の字下げ）。
const downloadStep = `      - name: Download Go modules
        shell: bash
        env:
          ATTEMPTS: "4"
          DELAY_SECONDS: "15"
        run: |
          set -euo pipefail
          for attempt in $(seq 1 "$ATTEMPTS"); do
            if GOWORK=off go -C scripts mod download; then
              exit 0
            fi
          done
          exit 1
`

// editorconfig-checker-enable

// download は、downloadStep と同じ正本。
func download() gomodules.Download {
	return gomodules.New(map[string]string{"ATTEMPTS": "4", "DELAY_SECONDS": "15"},
		"set -euo pipefail\nfor attempt in $(seq 1 \"$ATTEMPTS\"); do\n  if GOWORK=off go -C scripts mod download; then\n    exit 0\n  fi\ndone\nexit 1\n")
}

// jobOf は、fixture の src から job id の区間（次の job の手前まで）を返す。
func jobOf(src, id string) string {
	start := strings.Index(src, "\n  "+id+":\n")
	if start < 0 {
		return ""
	}
	rest := src[start+1:]
	next := len(rest)
	for i := 1; i < len(rest); i++ {
		if rest[i-1] == '\n' && strings.HasPrefix(rest[i:], "  ") && !strings.HasPrefix(rest[i:], "   ") {
			next = i
			break
		}
	}
	return rest[:next]
}

func withoutJob(src, id string) string { return strings.Replace(src, jobOf(src, id), "", 1) }

func gateSpecAB() gateSpec {
	return gateSpec{
		file: lineVerifyFile, job: lineGateJob, step: lineStep, wait: checkcallers.SettleJob,
		checks: []checksdecl.Check{declCheck("a", "a.yaml", checksdecl.ScopeTree, true), declCheck("b", "b.yaml", checksdecl.ScopeTree, true)},
	}
}

func Test_gateFindings(t *testing.T) {
	t.Parallel()

	decl := checksdecl.Decl{Checks: []checksdecl.Check{declCheck("a", "a.yaml", checksdecl.ScopeTree, true), declCheck("b", "b.yaml", checksdecl.ScopeChange, true)}}
	valid := func() []Source {
		return []Source{
			{File: "wf/pr-gate.yaml", Source: pollGateSrc},
			{File: "wf/line-verify.yaml", Source: lineVerifySrc},
			{File: "wf/a.yaml", Source: withTriggers(decl, adminOnly, "a.yaml", "on:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n")},
			{File: "wf/b.yaml", Source: withTriggers(decl, adminOnly, "b.yaml", "on:\n  workflow_call:\njobs:\n  b:\n    runs-on: x\n    permissions:\n      contents: read\n")},
			{File: "wf/deploy-gate-admin.yaml", Source: validTree()["wf/deploy-gate-admin.yaml"]},
			{File: "wf/scheduled-verify.yaml", Source: scheduledVerifySrc},
		}
	}
	in := gateInput{
		contexts: []requiredchecks.Context{{Name: "gate", File: "r/lines.json"}, {Name: "line-gate", File: "r/deploy-admin.json"}},
		decl:     decl, branches: adminOnly, checksPath: "checks.json", workflowsDir: "wf", rulesetsDir: "r",
	}

	t.Run("宣言と workflow が一致すれば違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, gateFindings(in, valid()))
	})

	with := func(checks ...checksdecl.Check) gateInput {
		out := in
		out.decl = checksdecl.Decl{Checks: append(slices.Clone(decl.Checks), checks...)}
		return out
	}

	t.Run("起動条件を作れない宣言は、宣言のファイルへの違反にする", func(t *testing.T) {
		t.Parallel()
		c := declCheck("c", "c.yaml", checksdecl.ScopeChange, true)
		c.Paths = []string{"x/**"}
		assert.Contains(t, messages(gateFindings(with(c), valid())), "検査の workflow の起動条件を作れません")
	})

	t.Run("1つの workflow を2つの検査が持てば違反にする", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, messages(gateFindings(with(declCheck("c", "a.yaml", checksdecl.ScopeChange, true)), valid())), "検査 `a` と `c` が同じ workflow `a.yaml` を持っています")
	})

	t.Run("検査がまとめる workflow の名前を使えば違反にする", func(t *testing.T) {
		t.Parallel()
		for _, file := range []string{checktriggers.RemovalWorkflow, checktriggers.PlanWorkflow} {
			got := messages(gateFindings(with(declCheck("c", file, checksdecl.ScopeChange, true)), valid()))
			assert.Contains(t, got, "検査 `c` の workflow `"+file+"` は、検査をまとめる workflow の名前です")
		}
	})

	t.Run("まとめる workflow が宣言の検査を呼ばなければ違反にする", func(t *testing.T) {
		t.Parallel()
		r := declCheck("r1", "r1.yaml", checksdecl.ScopeTree, true)
		r.Select = checksdecl.SelectRemoval
		grouped := with(r)
		src := withTriggers(grouped.decl, adminOnly, checktriggers.RemovalWorkflow, "on:\n  workflow_dispatch:\njobs:\n"+selectJobSrc)
		srcs := append(valid(), Source{File: "wf/removal-gate.yaml", Source: src})
		assert.Contains(t, messages(gateFindings(grouped, srcs)), "job `call-r1` は 1 件必要です（実際: 0）")
	})

	t.Run("部分を持つ検査の workflow が部分を選ばなければ違反にする", func(t *testing.T) {
		t.Parallel()
		parted := in
		a := decl.Checks[0]
		a.Parts = []checksdecl.Part{{Name: "one", Paths: []string{}}}
		parted.decl = checksdecl.Decl{Checks: []checksdecl.Check{a, decl.Checks[1]}}
		assert.Contains(t, messages(gateFindings(parted, valid())), "検査 `a` の部分の選び: 部分 `a:one` を選び、id と run を持つ検査の step がありません")
	})

	t.Run("admin の gate の workflow から egress の受付の step を外せば違反にする", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[4].Source = strings.Replace(srcs[4].Source, "make promotion-egress-gate", "make other", 1)
		require.NotEqual(t, valid()[4].Source, srcs[4].Source)
		got := gateFindings(in, srcs)
		require.NotEmpty(t, got)
		assert.Equal(t, "wf/deploy-gate-admin.yaml", got[0].File)
		assert.Contains(t, messages(got), "egress の許可の受付（ADR-0603 決定46）: ")
		assert.Contains(t, messages(got), "`make promotion-egress-gate RUNNER_MODE=host` の step がちょうど1つ要ります（実際: 0）")
	})

	t.Run("先行を名指す宛先で受付の step が無ければ違反にする", func(t *testing.T) {
		t.Parallel()
		ordered := in
		ordered.branches = adminOnly
		// develop と staging の gate の workflow は置かないので、宣言には先行を名指す production だけを足す。
		ordered.branches.Deploy = append(slices.Clone(adminOnly.Deploy), orderBranches.Deploy[2])
		srcs := append(valid(), Source{File: "wf/" + orderFile, Source: orderWorkflow})
		assert.Empty(t, gateFindings(ordered, srcs))
		srcs[len(srcs)-1].Source = strings.Replace(orderWorkflow, "make promotion-order-gate", "make other", 1)
		assert.Contains(t, messages(gateFindings(ordered, srcs)), "`make promotion-order-gate RUNNER_MODE=host` の step がちょうど1つ要ります（実際: 0）")
	})

	t.Run("解釈できない workflow は違反1件にし、gate の workflow が無いとは報告しない", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[0].Source = "on: [\n"
		got := gateFindings(in, srcs)
		msgs := messages(got)
		assert.Contains(t, msgs, "workflow を解釈できません")
		assert.NotContains(t, msgs, "pr-gate.yaml がありません")
		// 読めない pr-gate.yaml の job は数えられないので、gate の報告 job が0件として現れる。
		assert.Contains(t, msgs, "required context `gate` を報告する job は 1 件必要です（実際: 0）")
	})

	t.Run("gate と線の検証の workflow が無ければそれぞれ報告する", func(t *testing.T) {
		t.Parallel()
		got := gateFindings(in, valid()[2:])
		msgs := messages(got)
		assert.Contains(t, msgs, "pr-gate.yaml がありません")
		assert.Contains(t, msgs, "line-verify.yaml がありません")
		files := map[string]bool{}
		for _, f := range got {
			files[f.File] = true
		}
		assert.True(t, files[filepath.Join("wf", prGateFile)])
		assert.True(t, files[filepath.Join("wf", lineVerifyFile)])
	})

	t.Run("線の ruleset が gate のほかの context を required とすれば違反", func(t *testing.T) {
		t.Parallel()
		extra := in
		extra.contexts = append([]requiredchecks.Context{{Name: "build", File: "r/lines.json"}}, in.contexts...)
		srcs := append(valid(), Source{File: "wf/ci.yaml", Source: "on:\n  pull_request:\njobs:\n  build:\n    runs-on: x\n"})
		got := gateFindings(extra, srcs)
		require.Len(t, got, 2, messages(got))
		assert.Equal(t, filepath.Join("r", linesRulesetFile), got[0].File)
		assert.Contains(t, got[0].Message, "（実際: [build, gate]）")
		assert.Equal(t, "wf/ci.yaml", got[1].File)
		assert.Contains(t, got[1].Message, "検査の宣言に無い workflow が、線への Pull Request で起動しえます")
	})

	t.Run("線の検証の workflow が push のほかのイベントでも起動すれば違反", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[1].Source = strings.Replace(lineVerifySrc, "on:\n  push:\n", "on:\n  push:\n  pull_request:\n", 1)
		got := gateFindings(in, srcs)
		require.Len(t, got, 2, messages(got))
		assert.Equal(t, "wf/line-verify.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "push のほかのイベント（pull_request）")
		assert.Contains(t, got[1].Message, "検査の宣言に無い workflow が、線への Pull Request で起動しえます")
	})

	sched := func(src string) []lintreport.Finding {
		srcs := valid()
		srcs[len(srcs)-1].Source = src
		return gateFindings(in, srcs)
	}

	t.Run("定期の検証の workflow が無ければ違反", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		got := gateFindings(in, srcs[:len(srcs)-1])
		require.Len(t, got, 1, messages(got))
		assert.Equal(t, "wf/scheduled-verify.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "scheduled-verify.yaml がありません")
	})

	t.Run("定期の検証の workflow が schedule を持たなければ違反", func(t *testing.T) {
		t.Parallel()
		got := sched(strings.Replace(scheduledVerifySrc, "  schedule:\n    - cron: '7 3 * * *'\n", "", 1))
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "scheduled-verify.yaml に schedule トリガーがありません")
	})

	t.Run("定期の検証の workflow が push でも起動すれば違反", func(t *testing.T) {
		t.Parallel()
		got := sched(strings.Replace(scheduledVerifySrc, "on:\n", "on:\n  push:\n", 1))
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "schedule と workflow_dispatch のほかのイベント（push）")
	})

	t.Run("線の検証に待ちの job が無ければ違反", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[1].Source = withoutJob(lineVerifySrc, "settle")
		got := gateFindings(in, srcs)
		require.Len(t, got, 1, messages(got))
		assert.Equal(t, lintreport.Finding{File: "wf/line-verify.yaml", Line: 1, Message: "job `settle` は 1 件必要です（実際: 0）"}, got[0])
	})

	t.Run("線の検証に待ちの job が2つあれば違反", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[1].Source = strings.Replace(lineVerifySrc, "  settle:\n", "  settle:\n    runs-on: x\n  settle:\n", 1)
		got := gateFindings(in, srcs)
		require.Len(t, got, 1, messages(got))
		assert.Equal(t, lintreport.Finding{File: "wf/line-verify.yaml", Line: 1, Message: "job `settle` は 1 件必要です（実際: 2）"}, got[0])
	})

	t.Run("線の検証の call-* に if: always() を足せば、区間の違いとして違反", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[1].Source = strings.Replace(lineVerifySrc, "    needs: [settle]\n", "    needs: [settle]\n    if: always()\n", 1)
		require.NotEqual(t, lineVerifySrc, srcs[1].Source)
		got := gateFindings(in, srcs)
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "line-verify.yaml の check-callers の jobs の区間が、checks.json から作ったものと違います")
	})

	t.Run("線の検証の待ちの job が待つだけの形でなければ違反", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[1].Source = strings.Replace(lineVerifySrc, "  settle:\n    runs-on: x\n", "  settle:\n    runs-on: x\n    if: false\n", 1)
		require.NotEqual(t, lineVerifySrc, srcs[1].Source)
		got := gateFindings(in, srcs)
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "job `settle` に if: を置けません")
	})

	t.Run("線の検証の call-* が待ちの job を待たなければ、区間の違いとして違反", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[1].Source = strings.Replace(lineVerifySrc, "    needs: [settle]\n", "", 1)
		got := gateFindings(in, srcs)
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "line-verify.yaml の check-callers の jobs の区間が、checks.json から作ったものと違います")
	})

	t.Run("線の検証の判定の job が待ちの job を needs に持てば違反", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[1].Source = strings.Replace(lineVerifySrc, "      # check-callers:end\n    if: always()", "      # check-callers:end\n      - settle\n    if: always()", 1)
		require.NotEqual(t, lineVerifySrc, srcs[1].Source)
		msgs := messages(gateFindings(in, srcs))
		assert.Contains(t, msgs, "job `line-gate` の needs")
	})

	t.Run("定期の検証の call-* に if: を足せば、区間の違いとして違反", func(t *testing.T) {
		t.Parallel()
		got := sched(strings.Replace(scheduledVerifySrc, "  call-a:\n", "  call-a:\n    if: false\n", 1))
		require.Len(t, got, 1, messages(got))
		assert.Equal(t, lintreport.Finding{File: "wf/scheduled-verify.yaml", Line: 6, Message: "scheduled-verify.yaml の check-callers の jobs の区間が、checks.json から作ったものと違います。make check-callers-apply で書き直します"}, got[0])
	})

	t.Run("定期の検証が tree の検査を呼ばなければ違反", func(t *testing.T) {
		t.Parallel()
		got := sched(withoutJob(scheduledVerifySrc, "call-a"))
		msgs := messages(got)
		assert.Contains(t, msgs, "scheduled-verify.yaml の check-callers の jobs の区間が、checks.json から作ったものと違います。make check-callers-apply で書き直します")
		assert.Contains(t, msgs, "call-* の job は 0 件、checks.json の検査は 1 件です")
	})

	t.Run("定期の検証の通知の job が無ければ違反", func(t *testing.T) {
		t.Parallel()
		got := sched(withoutJob(scheduledVerifySrc, "notify-failure"))
		require.Len(t, got, 2, messages(got))
		assert.Contains(t, got[0].Message, "scheduled-verify.yaml の check-callers の印を読めません: needs の区間がありません")
		assert.Contains(t, got[1].Message, "job `notify-failure` は 1 件必要です（実際: 0）")
	})

	t.Run("tree の検査が0件なら、定期の検証は違反", func(t *testing.T) {
		t.Parallel()
		empty := in
		empty.decl = checksdecl.Decl{Checks: []checksdecl.Check{declCheck("b", "b.yaml", checksdecl.ScopeChange, true)}}
		srcs := valid()
		srcs[1].Source = strings.Replace(withoutJob(lineVerifySrc, "call-a"), "      - call-a\n", "", 1)
		srcs[len(srcs)-1].Source = strings.Replace(withoutJob(scheduledVerifySrc, "call-a"), "      - call-a\n", "", 1)
		var mine []lintreport.Finding
		for _, f := range gateFindings(empty, srcs) {
			if f.File == "wf/scheduled-verify.yaml" {
				mine = append(mine, f)
			}
		}
		require.Len(t, mine, 1, messages(mine))
		assert.Equal(t, "checks.json の tree の検査が0件です。定期の検証が何も走らせません", mine[0].Message)
	})

	t.Run("定期の通知が with を欠けば、gate の入口が通知の違反を返す", func(t *testing.T) {
		t.Parallel()
		got := sched(strings.Replace(scheduledVerifySrc, "    with:\n      failed-job: scheduled-verify\n", "", 1))
		require.Len(t, got, 1, messages(got))
		assert.Equal(t, "wf/scheduled-verify.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "job `notify-failure` に with: がありません")
	})

	t.Run("定期の通知の needs から検査が漏れれば、欠けた ID と件数の差の両方を報告する", func(t *testing.T) {
		t.Parallel()
		got := sched(strings.Replace(scheduledVerifySrc, "      - call-a\n", "", 1))
		require.Len(t, got, 3, messages(got))
		assert.Contains(t, got[0].Message, "scheduled-verify.yaml の check-callers の needs の区間が、checks.json から作ったものと違います")
		assert.Contains(t, got[1].Message, "needs: に `call-a` がありません")
		assert.Contains(t, got[2].Message, "ちょうど 1 件にします（実際: 0 件）")
	})

	t.Run("gate の workflow のトリガーの types が edited を欠けば違反", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[0].Source = replaced(t, ", edited]", "]")
		got := gateFindings(in, srcs)
		require.Len(t, got, 1, messages(got))
		assert.Equal(t, "wf/pr-gate.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "（無いもの: edited）")
	})

	t.Run("検査の workflow の起動条件が生成したものと違えば違反", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[2].Source = strings.Replace(srcs[2].Source, ", edited]", "]", 1)
		require.NotEqual(t, valid()[2].Source, srcs[2].Source)
		got := gateFindings(in, srcs)
		require.Len(t, got, 1, messages(got))
		assert.Equal(t, "wf/a.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "検査の宣言から生成したものと違います")
	})

	t.Run("gate の workflow が問い合わせの step のほかに run: を持てば違反", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[0].Source = replaced(t, "      - name: Judge\n", "      - run: make go-test\n      - name: Judge\n")
		got := gateFindings(in, srcs)
		require.NotEmpty(t, got)
		assert.Equal(t, "wf/pr-gate.yaml", got[0].File)
	})

	t.Run("呼ばれる workflow がすべて解釈できなければ、それぞれを違反にする", func(t *testing.T) {
		t.Parallel()
		srcs := valid()
		srcs[2].Source = "on: [\n"
		srcs[3].Source = "on: [\n"
		got := gateFindings(in, srcs)
		require.Len(t, got, 2, messages(got))
		assert.Equal(t, "wf/a.yaml", got[0].File)
		assert.Equal(t, "wf/b.yaml", got[1].File)
		assert.Contains(t, messages(got), "workflow を解釈できません")
	})
}

func Test_parseWorkflow(t *testing.T) {
	t.Parallel()

	t.Run("イベントと job を宣言の順に読む", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "a.yaml", "on:\n  push:\n  pull_request:\njobs:\n  x:\n    runs-on: a\n  y:\n    runs-on: b\n")
		require.Len(t, d.events, 2)
		assert.Equal(t, "push", d.events[0].name)
		assert.Equal(t, 2, d.events[0].line)
		require.Len(t, d.jobs, 2)
		assert.Equal(t, "y", d.jobs[1].id)
		assert.Equal(t, 7, d.jobs[1].line)
	})

	for name, c := range map[string]struct {
		src  string
		line int
		want string
	}{
		"YAML でない":            {"on: [\n", 1, "workflow を解釈できません"},
		"空の文書":                {"", 1, "最上位が mapping ではありません"},
		"最上位が配列":              {"- a\n", 1, "最上位が mapping ではありません"},
		"on: が無い":             {"jobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n", 1, "on: がありません"},
		"on: の値が読めない":         {"on:\n  - [a]\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n", 1, "イベント名ではありません"},
		"jobs: が無い":           {"on: push\n", 1, "jobs: がありません"},
		"jobs: が mapping でない": {"on: push\njobs: []\n", 2, "jobs: が mapping ではありません"},
		"job の値が mapping でない": {"on: push\njobs:\n  a: x\n", 3, "「id: mapping」の形ではありません"},
		"job のマージキーが name と secrets を足す": {
			"x-job: &j\n  name: Gate\n  secrets: inherit\non: push\njobs:\n  a:\n    <<: *j\n    runs-on: x\n", 7, "マージキー（<<）は使えません",
		},
		"job の値が別名": {"x-job: &j\n  runs-on: x\non: push\njobs:\n  a: *j\n", 5, "別名（*）は使えません"},
		"最上位のマージキーが concurrency を足す": {"x: &x\n  concurrency: g\non: push\n<<: *x\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n", 4, "マージキー（<<）は使えません"},
		"最上位のマージキーが on を足す":          {"x: &x\n  on: push\n<<: *x\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n", 3, "マージキー（<<）は使えません"},
		"pull_request の値が別名":         {"x-pr: &pr\n  paths: [x]\non:\n  pull_request: *pr\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n", 4, "別名（*）は使えません"},
		"pull_request のマージキー":        {"x-pr: &pr\n  paths: [x]\non:\n  pull_request:\n    <<: *pr\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n", 5, "マージキー（<<）は使えません"},
		"step の値が別名":                 {"x: &x echo\non: push\njobs:\n  a:\n    steps:\n      - run: *x\n", 6, "別名（*）は使えません"},
		"スカラーでないキー":                  {"on: push\njobs:\n  a:\n    ? [b]\n    : x\n", 4, "スカラーでないキーは使えません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, f := parseWorkflow(Source{File: "a.yaml", Source: c.src})
			require.NotNil(t, f)
			assert.Equal(t, "a.yaml", f.File)
			assert.Equal(t, c.line, f.Line)
			assert.Contains(t, f.Message, c.want)
		})
	}
}

func Test_lookup(t *testing.T) {
	t.Parallel()

	m := yamlNode(t, "a: 1\nb:\n  c: 2\n")

	t.Run("key と値の node を返す", func(t *testing.T) {
		t.Parallel()
		k, v := lookup(m, "b")
		require.NotNil(t, k)
		assert.Equal(t, 2, k.Line)
		assert.Equal(t, yaml.MappingNode, v.Kind)
	})

	t.Run("無い key は両方 nil", func(t *testing.T) {
		t.Parallel()
		k, v := lookup(m, "c")
		assert.Nil(t, k)
		assert.Nil(t, v)
	})

	t.Run("mapping でなければ両方 nil", func(t *testing.T) {
		t.Parallel()
		k, v := lookup(yamlNode(t, "- a\n"), "a")
		assert.Nil(t, k)
		assert.Nil(t, v)
		k, v = lookup(nil, "a")
		assert.Nil(t, k)
		assert.Nil(t, v)
	})
}

func Test_readEvents(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"単一値":   {"pull_request", []string{"pull_request"}},
		"配列":    {"[push, workflow_call]", []string{"push", "workflow_call"}},
		"マッピング": {"push:\n  branches: [a]\nworkflow_call:\n", []string{"push", "workflow_call"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := readEvents(yamlNode(t, c.src))
			require.NoError(t, err)
			names := make([]string, 0, len(got))
			for _, e := range got {
				names = append(names, e.name)
			}
			assert.Equal(t, c.want, names)
		})
	}

	t.Run("マッピング記法だけがイベントの値を持つ", func(t *testing.T) {
		t.Parallel()
		got, err := readEvents(yamlNode(t, "push:\n  branches: [a]\n"))
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, yaml.MappingNode, got[0].value.Kind)
		got, err = readEvents(yamlNode(t, "[push]"))
		require.NoError(t, err)
		assert.Nil(t, got[0].value)
	})

	for name, src := range map[string]string{
		"配列の要素がスカラーでない":    "[[push]]",
		"マッピングのキーがスカラーでない": "? [push]\n: x\n",
	} {
		t.Run(name+"ならエラー", func(t *testing.T) {
			t.Parallel()
			_, err := readEvents(yamlNode(t, src))
			require.ErrorIs(t, err, errEvents)
		})
	}

	t.Run("単一値・配列・マッピングのどれでもなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := readEvents(&yaml.Node{Kind: yaml.AliasNode})
		require.ErrorIs(t, err, errEvents)
	})
}

func Test_opaqueNode(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src  string
		line int
		what string
	}{
		"マージキーも別名も無ければ0":         {"a: &x [b]\nc:\n  - d: e\n", 0, ""},
		"深い mapping のマージキーの行を返す": {"a:\n  b:\n    - c: 1\n      <<: {d: 2}\n", 4, "マージキー（<<）"},
		"配列の要素の別名の行を返す":          {"a: &x 1\nb:\n  - *x\n", 3, "別名（*）"},
		"スカラーでないキーの行を返す":         {"? [a]\n: x\n", 1, "スカラーでないキー"},
		"文書の順で最初のものを返す":          {"a: &x 1\nb: *x\n<<: {c: 1}\n", 2, "別名（*）"},
		"引用符付きの << はマージキーではない":   {"'<<': x\n", 0, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			line, what := opaqueNode(yamlNode(t, c.src))
			assert.Equal(t, c.line, line)
			assert.Equal(t, c.what, what)
		})
	}
}

func Test_emptyEvent(t *testing.T) {
	t.Parallel()

	t.Run("配列や単一値の記法で値の node が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.True(t, emptyEvent(nil))
	})

	for name, c := range map[string]struct {
		src  string
		want bool
	}{
		"空の値は空":      {"e:\n", true},
		"~ は空":       {"e: ~\n", true},
		"null は空":    {"e: null\n", true},
		"マッピングは空でない": {"e: {}\n", false},
		"空でないスカラーは空でない":    {"e: x\n", false},
		"別名は中身を読めないので空でない": {"a: &x {}\ne: *x\n", false},
		"配列は空でない":          {"e: []\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, v := lookup(yamlNode(t, c.src), "e")
			require.NotNil(t, v)
			assert.Equal(t, c.want, emptyEvent(v))
		})
	}
}

func Test_wfDoc_event(t *testing.T) {
	t.Parallel()

	d := parsed(t, "a.yaml", "on:\n  push:\n  pull_request:\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n")

	t.Run("在るイベントはその行とともに返す", func(t *testing.T) {
		t.Parallel()
		e, ok := d.event("pull_request")
		require.True(t, ok)
		assert.Equal(t, 3, e.line)
	})

	t.Run("無いイベントは偽を返す", func(t *testing.T) {
		t.Parallel()
		_, ok := d.event("workflow_call")
		assert.False(t, ok)
	})
}

func Test_wfJob_get(t *testing.T) {
	t.Parallel()

	t.Run("job の直下の key と値の node を返す", func(t *testing.T) {
		t.Parallel()
		j := parsed(t, "a.yaml", "on: push\njobs:\n  a:\n    if: always()\n    steps:\n      - if: x\n").jobs[0]
		k, v := j.get("if")
		require.NotNil(t, k)
		assert.Equal(t, 4, k.Line)
		assert.Equal(t, "always()", v.Value)
	})

	t.Run("step の key は job の直下の key として返さない", func(t *testing.T) {
		t.Parallel()
		k, _ := parsed(t, "a.yaml", "on: push\njobs:\n  a:\n    steps:\n      - if: x\n").jobs[0].get("if")
		assert.Nil(t, k)
	})
}

func Test_treeChecks(t *testing.T) {
	t.Parallel()

	d := checksdecl.Decl{Checks: []checksdecl.Check{
		declCheck("t1", "t1.yaml", checksdecl.ScopeTree, true),
		declCheck("c", "c.yaml", checksdecl.ScopeChange, true),
		declCheck("opt", "opt.yaml", checksdecl.ScopeTree, false),
		declCheck("t2", "t2.yaml", checksdecl.ScopeTree, true),
	}}
	plan := declCheck("plan", "plan.yaml", checksdecl.ScopeTree, true)
	plan.PlanEnv = "admin"
	d.Checks = append(d.Checks, plan)

	t.Run("scope が tree で required の検査を宣言の順に返し、plan_env を持つものは外す", func(t *testing.T) {
		t.Parallel()
		got := treeChecks(d)
		require.Len(t, got, 2)
		assert.Equal(t, "t1", got[0].Name)
		assert.Equal(t, "t2", got[1].Name)
	})

	t.Run("検査の無い宣言からは何も返さない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, treeChecks(checksdecl.Decl{}))
	})
}

// adminOnly は、env を持つデプロイブランチが admin だけの宣言。deploy-admin.json の required は、その全宛先に当たる。
var adminOnly = branchdecl.Branches{Deploy: []branchdecl.DeployBranch{{Branch: "admin", Env: "admin"}}, Lines: branchdecl.Lines{Release: "release/", Hotfix: "hotfix/"}}

// adminSecurity は、env を持つデプロイブランチが admin と security（env sec）の宣言。
var adminSecurity = branchdecl.Branches{Deploy: []branchdecl.DeployBranch{
	{Branch: "admin", Env: "admin"}, {Branch: "security", Env: "sec"}, {Branch: "main"},
}}

func Test_directFindings(t *testing.T) {
	t.Parallel()

	ok := parsed(t, "wf/ci.yaml", "on:\n  pull_request:\njobs:\n  build:\n    runs-on: x\n")

	t.Run("報告する job がちょうど1つなら違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, directFindings([]requiredchecks.Context{{Name: "build", File: "r.json"}}, []wfDoc{ok}, adminOnly))
	})

	t.Run("複数の ruleset が名指す context は1度だけ数える", func(t *testing.T) {
		t.Parallel()
		got := directFindings([]requiredchecks.Context{{Name: "build", File: "a.json"}, {Name: "build", File: "b.json"}}, []wfDoc{ok}, adminOnly)
		assert.Empty(t, got)
	})

	for name, c := range map[string]struct {
		docs []wfDoc
		want string
	}{
		"報告する job が無い":       {nil, "（実際: 0）"},
		"2つの workflow が報告する": {[]wfDoc{ok, parsed(t, "wf/other.yaml", "on:\n  pull_request:\njobs:\n  build:\n    runs-on: x\n")}, "（実際: 2）"},
	} {
		t.Run(name+"なら、最初に名指した ruleset へ報告する", func(t *testing.T) {
			t.Parallel()
			got := directFindings([]requiredchecks.Context{{Name: "build", File: "a.json"}, {Name: "build", File: "b.json"}}, c.docs, adminOnly)
			require.Len(t, got, 1)
			assert.Equal(t, "a.json", got[0].File)
			assert.Contains(t, got[0].Message, c.want)
		})
	}

	gated := parsed(t, "wf/ci.yaml", "on:\n  pull_request:\n    branches: # branch-set: ruleset\n      - 'a'\njobs:\n  build:\n    runs-on: x\n")

	t.Run("線の ruleset の context は印 gate を求める", func(t *testing.T) {
		t.Parallel()
		got := directFindings([]requiredchecks.Context{{Name: "build", File: "r/lines.json"}}, []wfDoc{gated}, adminOnly)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "`# branch-set: gate` にします")
	})

	t.Run("デプロイブランチの ruleset の context は印 deploy-env を求める", func(t *testing.T) {
		t.Parallel()
		typed := parsed(t, "wf/ci.yaml", "on:\n  pull_request:\n    types: [opened, synchronize, reopened, edited]\n    branches: # branch-set: gate\n      - 'a'\njobs:\n  build:\n    runs-on: x\n")
		got := directFindings([]requiredchecks.Context{{Name: "build", File: "r/deploy-admin.json"}, {Name: "build", File: "r/deploy-security.json"}}, []wfDoc{typed}, adminSecurity)
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "`# branch-set: deploy-env` にします（実際: gate）")
	})

	// both は、env を持つデプロイブランチのすべて（adminSecurity の admin と security）の ruleset が required とする context。
	both := func(names ...string) []requiredchecks.Context {
		var out []requiredchecks.Context
		for _, n := range names {
			out = append(out, requiredchecks.Context{Name: n, File: "r/deploy-admin.json"}, requiredchecks.Context{Name: n, File: "r/deploy-security.json"})
		}
		return out
	}

	t.Run("すべてのデプロイブランチの ruleset が名指す context の workflow は、branches を持たなくても違反0件", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/ci.yaml", "on:\n  pull_request:\n    types: [opened, synchronize, reopened, edited]\njobs:\n  build:\n    runs-on: x\n")
		assert.Empty(t, directFindings(both("build"), []wfDoc{d}, adminSecurity))
	})

	// env を持つデプロイブランチが1つだけでも、branches の無い workflow はデプロイブランチでない base の Pull Request でも
	// 起動し、出所の検査は「対象外」で成功する。
	t.Run("env を持つデプロイブランチが1つだけでも、その ruleset だけが名指す context の workflow に branches が無ければ違反", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/ci.yaml", "on:\n  pull_request:\n    types: [opened, synchronize, reopened, edited]\njobs:\n  build:\n    runs-on: x\n")
		got := messages(directFindings([]requiredchecks.Context{{Name: "build", File: "r/deploy-admin.json"}}, []wfDoc{d}, adminOnly))
		assert.Contains(t, got, "の workflow の pull_request に branches がありません")
	})

	t.Run("env を持つデプロイブランチが1つだけでも、その ruleset だけが名指す context の workflow が push でも起動すれば違反", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/ci.yaml", "on:\n  push:\n  pull_request:\n    types: [opened, synchronize, reopened, edited]\n    branches: # branch-set: deploy-env\n      - 'admin'\njobs:\n  build:\n    runs-on: x\n")
		got := messages(directFindings([]requiredchecks.Context{{Name: "build", File: "r/deploy-admin.json"}}, []wfDoc{d}, adminOnly))
		assert.Contains(t, got, "の workflow が push でも起動します")
	})

	deployOn := func(types string) string {
		return "on:\n  pull_request:\n" + types + "    branches: # branch-set: deploy-env\n      - 'admin'\njobs:\n  build:\n    runs-on: x\n  plan:\n    runs-on: x\n"
	}
	deployContexts := []requiredchecks.Context{{Name: "build", File: "r/deploy-admin.json"}, {Name: "plan", File: "r/deploy-admin.json"}}

	t.Run("デプロイブランチの ruleset の context の workflow の types が4つを含めば違反0件", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/deploy.yaml", deployOn("    types: [opened, synchronize, reopened, edited]\n"))
		assert.Empty(t, directFindings(deployContexts, []wfDoc{d}, adminOnly))
	})

	for name, c := range map[string]struct {
		types string
		line  int
		want  string
	}{
		"types が無い":  {"", 2, "（無いもの: opened, synchronize, reopened, edited）"},
		"edited が無い": {"    types: [opened, synchronize, reopened]\n", 3, "（無いもの: edited）"},
		"types が単一値": {"    types: edited\n", 3, "（無いもの: opened, synchronize, reopened）"},
	} {
		t.Run("デプロイブランチの ruleset の context の workflow の"+name+"なら、workflow ごとに1件の違反", func(t *testing.T) {
			t.Parallel()
			got := directFindings(deployContexts, []wfDoc{parsed(t, "wf/deploy.yaml", deployOn(c.types))}, adminOnly)
			require.Len(t, got, 1, messages(got))
			assert.Equal(t, "wf/deploy.yaml", got[0].File)
			assert.Equal(t, c.line, got[0].Line)
			assert.Contains(t, got[0].Message, "deploy.yaml の Pull Request のトリガーの types は opened, synchronize, reopened, edited を含めます")
			assert.Contains(t, got[0].Message, c.want)
		})
	}

	t.Run("pull_request の無い workflow には types の違反を重ねない", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/ci.yaml", "on:\n  push:\njobs:\n  build:\n    runs-on: x\n")
		got := directFindings([]requiredchecks.Context{{Name: "build", File: "r/deploy-admin.json"}}, []wfDoc{d}, adminOnly)
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "pull_request トリガーがありません")
	})

	t.Run("線の ruleset の context の workflow には types を課さない", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/ci.yaml", "on:\n  pull_request:\n    branches: # branch-set: gate\n      - 'a'\njobs:\n  build:\n    runs-on: x\n")
		assert.Empty(t, directFindings([]requiredchecks.Context{{Name: "build", File: "r/lines.json"}}, []wfDoc{d}, adminOnly))
	})

	for name, on := range map[string]string{
		"配列記法":  "on: [pull_request]\n",
		"単一値記法": "on: pull_request\n",
	} {
		t.Run("デプロイブランチの ruleset の context の workflow が"+name+"の pull_request なら、types の違反", func(t *testing.T) {
			t.Parallel()
			d := parsed(t, "wf/deploy.yaml", on+"jobs:\n  build:\n    runs-on: x\n")
			got := directFindings(both("build"), []wfDoc{d}, adminSecurity)
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, "（無いもの: opened, synchronize, reopened, edited）")
		})
	}

	t.Run("デプロイブランチの ruleset の context を別々の workflow が報告すれば、types の違反は workflow ごとに1件", func(t *testing.T) {
		t.Parallel()
		a := parsed(t, "wf/a.yaml", "on:\n  pull_request:\njobs:\n  build:\n    runs-on: x\n")
		b := parsed(t, "wf/b.yaml", "on:\n  pull_request:\njobs:\n  plan:\n    runs-on: x\n")
		got := directFindings(both("build", "plan"), []wfDoc{a, b}, adminSecurity)
		require.Len(t, got, 2, messages(got))
		assert.ElementsMatch(t, []string{"wf/a.yaml", "wf/b.yaml"}, []string{got[0].File, got[1].File})
	})

	t.Run("線の検証の workflow がデプロイブランチの ruleset の context を報告しても types を課さない", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/"+lineVerifyFile, "on:\n  pull_request:\njobs:\n  build:\n    runs-on: x\n")
		for _, f := range directFindings([]requiredchecks.Context{{Name: "build", File: "r/deploy-admin.json"}}, []wfDoc{d}, adminOnly) {
			assert.NotContains(t, f.Message, "の types は")
		}
	})

	t.Run("対象の集合が違う ruleset が同じ context を required とすれば違反", func(t *testing.T) {
		t.Parallel()
		got := directFindings([]requiredchecks.Context{{Name: "build", File: "r/lines.json"}, {Name: "build", File: "r/deploy-admin.json"}}, []wfDoc{ok}, adminOnly)
		require.Len(t, got, 1)
		assert.Equal(t, "r/lines.json", got[0].File)
		assert.Contains(t, got[0].Message, "対象の集合が違う ruleset")
	})

	t.Run("報告する job 自身の違反も返す", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/ci.yaml", "on:\n  pull_request:\njobs:\n  build:\n    name: Build\n    runs-on: x\n")
		got := directFindings([]requiredchecks.Context{{Name: "build", File: "r.json"}}, []wfDoc{d}, adminOnly)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "name: を置かないでください")
	})

	// 宛先1つの ruleset が required とする context は、その宛先だけで起動する workflow が報告する。全宛先で起動すると、
	// ほかの宛先の run で skip された同じ名前の check が、同じ commit の required を成功として満たす。
	onlyDev := []requiredchecks.Context{{Name: "plan-dev-identity", File: "r/deploy-develop.json"}}
	devOf := func(mark, types string) wfDoc {
		return parsed(t, "wf/deploy-gate-dev.yaml", "on:\n  pull_request:\n"+types+"    branches: # branch-set: "+mark+"\n      - 'develop'\njobs:\n  plan-dev-identity:\n    runs-on: x\n")
	}
	const devTypes = "    types: [opened, synchronize, reopened, edited]\n"
	devDecl := branchdecl.Branches{Deploy: []branchdecl.DeployBranch{{Branch: "admin", Env: "admin"}, {Branch: "develop", Env: "dev"}}}

	t.Run("宛先1つの ruleset の context は、印 deploy-env:<env> なら違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, messages(directFindings(onlyDev, []wfDoc{devOf("deploy-env:dev", devTypes)}, devDecl)))
	})

	for name, mark := range map[string]string{"全宛先の deploy-env": "deploy-env", "ほかの env": "deploy-env:admin", "線の gate": "gate"} {
		t.Run("宛先1つの ruleset の context の印が"+name+"なら違反", func(t *testing.T) {
			t.Parallel()
			got := directFindings(onlyDev, []wfDoc{devOf(mark, devTypes)}, devDecl)
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, "`# branch-set: deploy-env:dev` にします（実際: "+mark+"）")
		})
	}

	// branches が無いか、ほかのイベントでも起動すると、同じ head の commit のほかの宛先の run がこの宛先の名前の check を付ける。
	t.Run("宛先1つの ruleset の context の workflow に branches が無ければ違反", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{
			"on:\n  pull_request:\n" + devTypes + "jobs:\n  plan-dev-identity:\n    runs-on: x\n",
			"on:\n  pull_request:\njobs:\n  plan-dev-identity:\n    runs-on: x\n",
		} {
			got := messages(directFindings(onlyDev, []wfDoc{parsed(t, "wf/x.yaml", src)}, devDecl))
			assert.Contains(t, got, "の workflow の pull_request に branches がありません。印 `# branch-set: deploy-env:dev` で宛先1つに限ります", src)
		}
	})

	t.Run("宛先1つの ruleset の context の workflow が pull_request のほかでも起動すれば違反", func(t *testing.T) {
		t.Parallel()
		d := devOf("deploy-env:dev", devTypes)
		src := strings.Join(d.lines, "\n")
		src = strings.Replace(src, "on:\n", "on:\n  push:\n  workflow_dispatch:\n", 1)
		got := messages(directFindings(onlyDev, []wfDoc{parsed(t, "wf/x.yaml", src)}, devDecl))
		assert.Contains(t, got, "の workflow が push でも起動します")
		assert.Contains(t, got, "の workflow が workflow_dispatch でも起動します")
	})

	t.Run("宛先1つの ruleset の context を line-verify.yaml が報告すれば違反", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/"+lineVerifyFile, "on:\n  push:\n    branches: # branch-set: lines\n      - 'rel/**'\njobs:\n  plan-dev-identity:\n    runs-on: x\n")
		assert.Contains(t, messages(directFindings(onlyDev, []wfDoc{d}, devDecl)), "を line-verify.yaml が報告しています")
	})

	t.Run("全宛先の context の workflow は branches を省いてもよい", func(t *testing.T) {
		t.Parallel()
		all := []requiredchecks.Context{{Name: "plan-dev-identity", File: "r/deploy-develop.json"}, {Name: "plan-dev-identity", File: "r/deploy-admin.json"}}
		d := parsed(t, "wf/x.yaml", "on:\n  pull_request:\n"+devTypes+"jobs:\n  plan-dev-identity:\n    runs-on: x\n")
		assert.Empty(t, messages(directFindings(all, []wfDoc{d}, devDecl)))
	})

	t.Run("宛先1つの ruleset の context の workflow にも types の edited を課す", func(t *testing.T) {
		t.Parallel()
		got := messages(directFindings(onlyDev, []wfDoc{devOf("deploy-env:dev", "    types: [opened, synchronize, reopened]\n")}, devDecl))
		assert.Contains(t, got, "edited")
	})

	// 同じ head の commit の昇格で、宛先 dev の出所の検査が木の不一致で落ちても、宛先 admin の workflow の成功が dev の
	// 名前で報告されなければ、dev の required は落ちたままである。admin の workflow が dev の名前の job を持つ形を落とす。
	t.Run("宛先の出所の検査の context を、ほかの宛先の workflow も報告すれば違反", func(t *testing.T) {
		t.Parallel()
		ctx := []requiredchecks.Context{{Name: "deploy-source-check-dev", File: "r/deploy-develop.json"}, {Name: "deploy-source-check-admin", File: "r/deploy-admin.json"}}
		wf := func(file, env, branch string, jobs ...string) wfDoc {
			var src strings.Builder
			src.WriteString("on:\n  pull_request:\n" + devTypes + "    branches: # branch-set: deploy-env:" + env + "\n      - '" + branch + "'\njobs:\n")
			for _, j := range jobs {
				src.WriteString("  " + j + ":\n    runs-on: x\n")
			}
			return parsed(t, file, src.String())
		}
		dev := wf("wf/deploy-gate-dev.yaml", "dev", "develop", "deploy-source-check-dev")
		assert.Empty(t, messages(directFindings(ctx, []wfDoc{dev, wf("wf/deploy-gate-admin.yaml", "admin", "admin", "deploy-source-check-admin")}, devDecl)))
		got := messages(directFindings(ctx, []wfDoc{dev, wf("wf/deploy-gate-admin.yaml", "admin", "admin", "deploy-source-check-admin", "deploy-source-check-dev")}, devDecl))
		assert.Contains(t, got, "required context `deploy-source-check-dev` を報告する job は 1 件必要です（実際: 2）")
		assert.Contains(t, got, "required context `deploy-source-check-dev` の pull_request の branches の印は `# branch-set: deploy-env:dev` にします（実際: deploy-env:admin）")
	})

	t.Run("required とする宛先を印の集合で表せなければ違反", func(t *testing.T) {
		t.Parallel()
		three := branchdecl.Branches{Deploy: append(slices.Clone(devDecl.Deploy), branchdecl.DeployBranch{Branch: "security", Env: "sec"})}
		ctx := append(slices.Clone(onlyDev), requiredchecks.Context{Name: "plan-dev-identity", File: "r/deploy-admin.json"})
		got := messages(directFindings(ctx, []wfDoc{devOf("deploy-env", devTypes)}, three))
		assert.Contains(t, got, "required context `plan-dev-identity` を required とするデプロイブランチ [admin, develop] は")
	})
}

func Test_directJobFindings(t *testing.T) {
	t.Parallel()

	findSet := func(t *testing.T, file, set, src string) []lintreport.Finding {
		t.Helper()
		d := parsed(t, file, src)
		for _, j := range d.jobs {
			if j.id == "build" {
				return directJobFindings("build", set, false, d, j, canonicalSet(adminOnly))
			}
		}
		require.FailNow(t, "job build がありません")
		return nil
	}
	find := func(t *testing.T, file, src string) []lintreport.Finding {
		t.Helper()
		return findSet(t, file, setAny, src)
	}
	marked := func(set string) string {
		return "on:\n  pull_request:\n    branches: # branch-set: " + set + "\n      - 'admin'\njobs:\n  build:\n    runs-on: x\n"
	}

	for name, src := range map[string]string{
		"フィルタ無し":            "on:\n  pull_request:\njobs:\n  build:\n    runs-on: x\n",
		"配列記法":              "on: [pull_request]\njobs:\n  build:\n    runs-on: x\n",
		"印の付いた branches":    marked("deploy"),
		"types は絞り込みとみなさない": "on:\n  pull_request:\n    types: [opened]\njobs:\n  build:\n    runs-on: x\n",
		"値が null":           "on:\n  pull_request: ~\njobs:\n  build:\n    runs-on: x\n",
		"値が空のマッピング":         "on:\n  pull_request: {}\njobs:\n  build:\n    runs-on: x\n",
	} {
		t.Run(name+"なら違反0件", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, find(t, "ci.yaml", src))
		})
	}

	t.Run("印の集合が ruleset の対象の集合と一致すれば違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, findSet(t, "ci.yaml", setGate, marked(setGate)))
		assert.Empty(t, findSet(t, "ci.yaml", setDeployEnv, marked(setDeployEnv)))
	})

	for name, set := range map[string]string{
		"印の集合で表せない ruleset": setNone,
		"線の ruleset":        setGate,
		"デプロイブランチの ruleset": setDeployEnv,
	} {
		t.Run("branches が無ければ、"+name+"の context でも違反0件", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, findSet(t, "ci.yaml", set, "on:\n  pull_request:\njobs:\n  build:\n    runs-on: x\n"))
		})
	}

	for name, c := range map[string]struct {
		set, src, want string
	}{
		"線の ruleset の context の印が ruleset": {setGate, marked("ruleset"), "`# branch-set: gate` にします（実際: ruleset）"},
		"デプロイブランチの context の印が deploy":     {setDeployEnv, marked("deploy"), "`# branch-set: deploy-env` にします（実際: deploy）"},
		"集合で表せない ruleset の context の印":     {setNone, marked(setGate), "印の集合で表せません"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			got := findSet(t, "ci.yaml", c.set, c.src)
			require.Len(t, got, 1)
			assert.Equal(t, 3, got[0].Line)
			assert.Contains(t, got[0].Message, c.want)
		})
	}

	for name, c := range map[string]struct {
		src  string
		line int
		want string
	}{
		"reusable workflow を呼ぶ job":  {"on:\n  pull_request:\njobs:\n  build:\n    uses: ./.github/workflows/x.yaml\n", 5, "reusable workflow を呼んでいます"},
		"workflow_call を持つ workflow": {"on:\n  pull_request:\n  workflow_call:\njobs:\n  build:\n    runs-on: x\n", 3, "workflow_call を持っています"},
		"job の name:":                {"on:\n  pull_request:\njobs:\n  build:\n    name: Build\n    runs-on: x\n", 5, "name: を置かないでください"},
		"pull_request が無い":           {"on:\n  push:\njobs:\n  build:\n    runs-on: x\n", 1, "pull_request トリガーがありません"},
		"paths":                      {"on:\n  pull_request:\n    paths:\n      - x\njobs:\n  build:\n    runs-on: x\n", 3, "`paths` が残っています"},
		"paths-ignore":               {"on:\n  pull_request:\n    paths-ignore:\n      - x\njobs:\n  build:\n    runs-on: x\n", 3, "`paths-ignore` が残っています"},
		"branches-ignore は印があっても":    {"on:\n  pull_request:\n    branches-ignore: # branch-set: deploy\n      - x\njobs:\n  build:\n    runs-on: x\n", 3, "`branches-ignore` が残っています"},
		"印の無い branches":              {"on:\n  pull_request:\n    branches:\n      - main\njobs:\n  build:\n    runs-on: x\n", 3, "印 `# branch-set: <集合>`"},
		"印がほかの行にある branches":         {"on:\n  pull_request:\n    branches:\n      - main # branch-set: deploy\njobs:\n  build:\n    runs-on: x\n", 3, "印 `# branch-set: <集合>`"},
		"pull_request の値が空でないスカラー":   {"on:\n  pull_request: x\njobs:\n  build:\n    runs-on: x\n", 2, "pull_request の値を読めません"},
	} {
		t.Run(name+"は違反", func(t *testing.T) {
			t.Parallel()
			got := find(t, "ci.yaml", c.src)
			require.Len(t, got, 1)
			assert.Equal(t, "ci.yaml", got[0].File)
			assert.Equal(t, c.line, got[0].Line)
			assert.Contains(t, got[0].Message, "required context `build`")
			assert.Contains(t, got[0].Message, c.want)
		})
	}

	t.Run("線の検証の workflow は pull_request を求めない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, find(t, "wf/"+lineVerifyFile, "on:\n  push:\njobs:\n  build:\n    runs-on: x\n"))
	})

	t.Run("線の検証の workflow でも uses: と name: は違反", func(t *testing.T) {
		t.Parallel()
		got := find(t, "wf/"+lineVerifyFile, "on:\n  push:\njobs:\n  build:\n    name: B\n    uses: ./x.yaml\n")
		require.Len(t, got, 2)
		assert.Contains(t, got[0].Message, "reusable workflow を呼んでいます")
		assert.Contains(t, got[1].Message, "name: を置かないでください")
	})
}

func Test_gateWorkflowFindings(t *testing.T) {
	t.Parallel()

	t.Run("call-* と判定の job が宣言と一致すれば違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, gateWorkflowFindings(gateSpecAB(), parsed(t, "line-verify.yaml", callersSrc), "checks.json", nil))
	})

	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"call-* が0件": {
			withoutJob(withoutJob(callersSrc, "call-a"), "call-b"),
			[]string{"検査 `a` を呼ぶ job `call-a` がありません", "検査 `b` を呼ぶ job `call-b` がありません", "call-* の job は 0 件、checks.json の検査は 2 件です"},
		},
		"宣言に無い検査を呼ぶ": {
			strings.Replace(callersSrc, "  line-gate:\n", "  call-z:\n    uses: ./.github/workflows/z.yaml\n  line-gate:\n", 1),
			[]string{"job `call-z` は checks.json に無い検査を呼んでいます", "call-* の job は 3 件、checks.json の検査は 2 件です"},
		},
		"uses が別の workflow": {
			strings.Replace(callersSrc, "./.github/workflows/b.yaml", "./.github/workflows/a.yaml", 1),
			[]string{"job `call-b` の uses: は `./.github/workflows/b.yaml` にします"},
		},
		"uses が無い": {
			strings.Replace(callersSrc, "    uses: ./.github/workflows/b.yaml\n", "    runs-on: x\n", 1),
			[]string{"job `call-b` の uses: は `./.github/workflows/b.yaml` にします"},
		},
		"判定の job が無い": {
			withoutJob(callersSrc, "line-gate"),
			[]string{"job `line-gate` は 1 件必要です（実際: 0）"},
		},
		"判定の job が2件": {
			callersSrc + jobOf(callersSrc, "line-gate"),
			[]string{"job `line-gate` は 1 件必要です（実際: 2）"},
		},
		"最上位に env: がある": {
			strings.Replace(callersSrc, "jobs:\n", "env:\n  MAKEFLAGS: -n\njobs:\n", 1),
			[]string{"line-verify.yaml の最上位に env: を置けません"},
		},
		"最上位に defaults: がある": {
			strings.Replace(callersSrc, "jobs:\n", "defaults:\n  run:\n    shell: sh\njobs:\n", 1),
			[]string{"line-verify.yaml の最上位に defaults: を置けません"},
		},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			got := gateWorkflowFindings(gateSpecAB(), parsed(t, "line-verify.yaml", c.src), "checks.json", nil)
			require.Len(t, got, len(c.want))
			for i, w := range c.want {
				assert.Contains(t, got[i].Message, w)
			}
		})
	}

	t.Run("同じ id の call-* が2つあれば件数の差として現れる", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(callersSrc, "  line-gate:\n", jobOf(callersSrc, "call-a")+"  line-gate:\n", 1)
		got := gateWorkflowFindings(gateSpecAB(), parsed(t, "line-verify.yaml", src), "checks.json", nil)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "call-* の job は 3 件、checks.json の検査は 2 件です")
	})

}

// regionSpec は、gateSpecAB に check-callers の対象（line-verify.yaml）と宣言を持たせたもの。
func regionSpec() gateSpec {
	s := gateSpecAB()
	s.callers, s.decl = callerTarget(lineVerifyFile), checksdecl.Decl{Checks: s.checks}
	return s
}

// regionCalled は、callersSrc の区間を作る呼ばれる workflow。
func regionCalled(t *testing.T) map[string]wfDoc {
	t.Helper()
	return map[string]wfDoc{
		"a.yaml": parsed(t, "a.yaml", "on:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n"),
		"b.yaml": parsed(t, "b.yaml", "on:\n  workflow_call:\njobs:\n  b:\n    runs-on: x\n    permissions:\n      contents: read\n"),
	}
}

func Test_regionFindings(t *testing.T) {
	t.Parallel()

	const jobsMismatch = "line-verify.yaml の check-callers の jobs の区間が、checks.json から作ったものと違います。make check-callers-apply で書き直します"
	const needsMismatch = "line-verify.yaml の check-callers の needs の区間が、checks.json から作ったものと違います。make check-callers-apply で書き直します"

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("区間が宣言から作ったものと同じなら違反なし", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, regionFindings(regionSpec(), parsed(t, "line-verify.yaml", callersSrc), "checks.json", regionCalled(t)))
		})

		t.Run("呼ばれる workflow が無ければ、ほかの検査に任せて区間の違反にしない", func(t *testing.T) {
			t.Parallel()
			called := regionCalled(t)
			delete(called, "b.yaml")
			assert.Empty(t, regionFindings(regionSpec(), parsed(t, "line-verify.yaml", callersSrc), "checks.json", called))
		})

		t.Run("検査が0件なら区間を作らない", func(t *testing.T) {
			t.Parallel()
			s := regionSpec()
			s.checks, s.decl = nil, checksdecl.Decl{}
			assert.Empty(t, regionFindings(s, parsed(t, "line-verify.yaml", callersSrc), "checks.json", regionCalled(t)))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			old, new string
			want     []lintreport.Finding
		}{
			"呼ぶ workflow を替える": {
				"uses: ./.github/workflows/a.yaml\n", "uses: ./.github/workflows/b.yaml\n",
				[]lintreport.Finding{{File: "line-verify.yaml", Line: 10, Message: jobsMismatch}},
			},
			"with: を足す": {
				"uses: ./.github/workflows/a.yaml\n", "uses: ./.github/workflows/a.yaml\n    with:\n      x: y\n",
				[]lintreport.Finding{{File: "line-verify.yaml", Line: 10, Message: jobsMismatch}},
			},
			"権限を変える": {
				"      contents: read\n\n", "      contents: write\n\n",
				[]lintreport.Finding{{File: "line-verify.yaml", Line: 10, Message: jobsMismatch}},
			},
			"集める job の needs から呼び出しを外す": {
				"      - call-b\n", "",
				[]lintreport.Finding{{File: "line-verify.yaml", Line: 25, Message: needsMismatch}},
			},
		} {
			t.Run(name+"と、印の行を名指して落とす", func(t *testing.T) {
				t.Parallel()
				src := strings.Replace(callersSrc, c.old, c.new, 1)
				require.NotEqual(t, callersSrc, src)
				assert.Equal(t, c.want, regionFindings(regionSpec(), parsed(t, "line-verify.yaml", src), "checks.json", regionCalled(t)))
			})
		}

		t.Run("印を読めなければ落とす", func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(callersSrc, "      # check-callers:begin needs\n", "", 1)
			got := regionFindings(regionSpec(), parsed(t, "line-verify.yaml", src), "checks.json", regionCalled(t))
			require.Len(t, got, 1)
			assert.Contains(t, got[0].Message, "line-verify.yaml の check-callers の印を読めません")
		})

		t.Run("呼ばれる workflow から区間を作れなければ落とす", func(t *testing.T) {
			t.Parallel()
			called := regionCalled(t)
			called["b.yaml"] = parsed(t, "b.yaml", "on:\n  workflow_call:\njobs:\n  b:\n    runs-on: x\n")
			got := regionFindings(regionSpec(), parsed(t, "line-verify.yaml", callersSrc), "checks.json", called)
			require.Len(t, got, 1)
			assert.Contains(t, got[0].Message, "line-verify.yaml の check-callers の区間を checks.json から作れません")
		})
	})
}

func Test_callerSetFindings_check_callers(t *testing.T) {
	t.Parallel()

	t.Run("区間の外の call-* の job は件数の差として落とす", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(callersSrc, "  line-gate:\n", "  call-x:\n    uses: ./.github/workflows/a.yaml\n  line-gate:\n", 1)
		got, _ := callerSetFindings(regionSpec(), parsed(t, "line-verify.yaml", src), "checks.json", regionCalled(t), classifyGateJobs(regionSpec(), parsed(t, "line-verify.yaml", src)).callers)
		assert.Equal(t, []lintreport.Finding{
			{File: "line-verify.yaml", Line: 23, Message: "job `call-x` が check-callers の jobs の区間（10-22 行目）の外にあります"},
			{File: "line-verify.yaml", Line: 1, Message: "call-* の job は 3 件、checks.json の検査は 2 件です。call-* の job は check-callers の区間の外に置けません"},
		}, got)
	})

	t.Run("印と本文を YAML の文字列の中へ置き、実の job と needs を区間の外に書けば、件数と字面が合っても落とす", func(t *testing.T) {
		t.Parallel()
		begin := strings.Index(callersSrc, "  # check-callers:begin jobs\n")
		end := strings.Index(callersSrc, "  # check-callers:end\n") + len("  # check-callers:end\n")
		jobsRegion := callersSrc[begin:end]
		body := strings.TrimSuffix(strings.TrimPrefix(jobsRegion, "  # check-callers:begin jobs\n"), "  # check-callers:end\n")
		needsRegion := "      # check-callers:begin needs\n      - call-a\n      - call-b\n      # check-callers:end\n"
		src := strings.Replace(callersSrc, jobsRegion, strings.Replace(body, "a.yaml", "b.yaml", 1), 1)
		src = strings.Replace(src, needsRegion, "      - call-a\n      - call-b\n", 1)
		src = strings.Replace(src, "jobs:\n", "x: |\n"+jobsRegion+needsRegion+"jobs:\n", 1)
		d := parsed(t, "line-verify.yaml", src)
		got, _ := callerSetFindings(regionSpec(), d, "checks.json", regionCalled(t), classifyGateJobs(regionSpec(), d).callers)
		msgs := messages(got)
		require.Len(t, got, 4, msgs)
		assert.Contains(t, msgs, "job `call-a` が check-callers の jobs の区間（4-16 行目）の外にあります")
		assert.Contains(t, msgs, "job `call-b` が check-callers の jobs の区間（4-16 行目）の外にあります")
		assert.Contains(t, msgs, "job `line-gate` の needs の `call-a` が check-callers の needs の区間（17-20 行目）の外にあります")
		assert.Contains(t, msgs, "job `line-gate` の needs の `call-b` が check-callers の needs の区間（17-20 行目）の外にあります")
	})

	t.Run("区間が宣言どおりなら、呼び出しの job ごとの形を見ない", func(t *testing.T) {
		t.Parallel()
		got, ids := callerSetFindings(regionSpec(), parsed(t, "line-verify.yaml", callersSrc), "checks.json", regionCalled(t), classifyGateJobs(regionSpec(), parsed(t, "line-verify.yaml", callersSrc)).callers)
		assert.Empty(t, got)
		assert.Equal(t, []string{"call-a", "call-b"}, ids)
	})
}

func Test_placementFindings(t *testing.T) {
	t.Parallel()

	t.Run("区間の中の job と needs は違反なし", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "line-verify.yaml", callersSrc)
		assert.Empty(t, placementFindings(regionSpec(), d, classifyGateJobs(regionSpec(), d).callers))
	})

	t.Run("集める job の needs の call-* が区間の外の行に在れば落とす", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(callersSrc, "    needs:\n", "    needs:\n      - call-a\n", 1)
		d := parsed(t, "line-verify.yaml", src)
		assert.Equal(t, []lintreport.Finding{{File: "line-verify.yaml", Line: 25,
			Message: "job `line-gate` の needs の `call-a` が check-callers の needs の区間（26-29 行目）の外にあります"}},
			placementFindings(regionSpec(), d, classifyGateJobs(regionSpec(), d).callers))
	})

	t.Run("集める job の needs が flow の並びで区間の外なら、項ごとに落とす", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(callersSrc, "    needs:\n      # check-callers:begin needs\n      - call-a\n      - call-b\n      # check-callers:end\n",
			"    needs: [call-a, call-b]\n    x:\n      # check-callers:begin needs\n      # check-callers:end\n", 1)
		d := parsed(t, "line-verify.yaml", src)
		got := placementFindings(regionSpec(), d, classifyGateJobs(regionSpec(), d).callers)
		require.Len(t, got, 2, messages(got))
		assert.Equal(t, []string{
			"job `line-gate` の needs の `call-a` が check-callers の needs の区間（26-27 行目）の外にあります",
			"job `line-gate` の needs の `call-b` が check-callers の needs の区間（26-27 行目）の外にあります",
		}, []string{got[0].Message, got[1].Message})
	})

	t.Run("区間が空で needs が null なら配置の違反にせず、needs の欠けは集める job の規則が落とす", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(callersSrc, "    needs:\n      # check-callers:begin needs\n      - call-a\n      - call-b\n      # check-callers:end\n",
			"    needs:\n      # check-callers:begin needs\n      # check-callers:end\n", 1)
		d := parsed(t, "line-verify.yaml", src)
		assert.Empty(t, placementFindings(regionSpec(), d, classifyGateJobs(regionSpec(), d).callers))
		msgs := messages(gateWorkflowFindings(regionSpec(), d, "checks.json", regionCalled(t)))
		assert.Contains(t, msgs, "line-verify.yaml の check-callers の needs の区間が、checks.json から作ったものと違います")
		assert.Contains(t, msgs, "needs: に `call-a` がありません")
	})

	t.Run("集める job の needs が並びでなければ落とす", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(callersSrc, "    needs:\n      # check-callers:begin needs\n      - call-a\n      - call-b\n      # check-callers:end\n",
			"    needs: settle\n    x:\n      # check-callers:begin needs\n      # check-callers:end\n", 1)
		d := parsed(t, "line-verify.yaml", src)
		got := placementFindings(regionSpec(), d, classifyGateJobs(regionSpec(), d).callers)
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "job `line-gate` の needs: が並びでなく")
	})

	t.Run("集める job を持たない workflow は needs を見ない", func(t *testing.T) {
		t.Parallel()
		s := regionSpec()
		s.callers = &checkcallers.Target{File: "line-verify.yaml"}
		src := strings.Replace(callersSrc, "    needs:\n", "    needs:\n      - call-a\n", 1)
		d := parsed(t, "line-verify.yaml", src)
		assert.Empty(t, placementFindings(s, d, classifyGateJobs(s, d).callers))
	})
}

func Test_waitFindings(t *testing.T) {
	t.Parallel()

	const good = "  settle:\n    runs-on: x\n    timeout-minutes: 5\n    permissions:\n      contents: none\n    steps:\n      - name: Wait\n        run: sleep 60\n"
	wait := func(t *testing.T, job string) (wfDoc, wfJob) {
		t.Helper()
		d := parsed(t, "line-verify.yaml", "on:\n  push:\njobs:\n"+job)
		return d, d.jobs[0]
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("権限の無い sleep の step だけの job は違反なし", func(t *testing.T) {
			t.Parallel()
			d, j := wait(t, good)
			assert.Empty(t, waitFindings(d, j))
		})

		t.Run("egress が生成した三つ組の後ろの sleep の step だけの job は違反なし", func(t *testing.T) {
			t.Parallel()
			triple := strings.Join(harden.Render("        uses: bullfrogsec/bullfrog@x # v0.11.1", nil), "\n") + "\n"
			d, j := wait(t, strings.Replace(good, "    steps:\n", "    steps:\n"+triple, 1))
			assert.Empty(t, waitFindings(d, j))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct{ old, new, want string }{
			"needs を置く":              {"    runs-on: x\n", "    runs-on: x\n    needs: other\n", "job `settle` に needs: を置けません"},
			"if を置く":                 {"    runs-on: x\n", "    runs-on: x\n    if: false\n", "job `settle` に if: を置けません"},
			"continue-on-error を置く":  {"    runs-on: x\n", "    runs-on: x\n    continue-on-error: true\n", "job `settle` に continue-on-error: を置けません"},
			"権限を持つ":                  {"      contents: none\n", "      contents: read\n", "job `settle` の permissions は、権限を1行ずつ `none` で書きます"},
			"権限を空の mapping にする":      {"    permissions:\n      contents: none\n", "    permissions: {}\n", "job `settle` の permissions は、権限を1行ずつ `none` で書きます"},
			"permissions を欠く":        {"    permissions:\n      contents: none\n", "", "job `settle` の permissions は、権限を1行ずつ `none` で書きます"},
			"sleep でない step を足す":     {"        run: sleep 60\n", "        run: sleep 60\n      - run: echo x >> \"$GITHUB_OUTPUT\"\n", "の step は、egress の生成した三つ組のほかに `name` と `run: sleep <秒>` だけを持つものにします"},
			"sleep の step に env を足す": {"        run: sleep 60\n", "        run: sleep 60\n        env:\n          X: y\n", "の step は、egress の生成した三つ組のほかに"},
			"sleep の後ろにコマンドを続ける":     {"        run: sleep 60\n", "        run: sleep 60 && true\n", "の step は、egress の生成した三つ組のほかに"},
			"sleep の step が2つ":       {"        run: sleep 60\n", "        run: sleep 60\n      - run: sleep 1\n", "job `settle` に `sleep <秒>` の step は 1 件必要です（実際: 2）"},
			"steps が無い":              {"    steps:\n      - name: Wait\n        run: sleep 60\n", "", "job `settle` に steps の一覧がありません"},
		} {
			t.Run(name+"と落とす", func(t *testing.T) {
				t.Parallel()
				src := strings.Replace(good, c.old, c.new, 1)
				require.NotEqual(t, good, src)
				d, j := wait(t, src)
				assert.Contains(t, messages(waitFindings(d, j)), c.want)
			})
		}

		t.Run("行で分けると見えない書き方の step を三つ組の前に置けば、三つ組を飛ばさずに落とす", func(t *testing.T) {
			t.Parallel()
			triple := strings.Join(harden.Render("        uses: bullfrogsec/bullfrog@x # v0.11.1", nil), "\n") + "\n"
			hidden := "      -\n        run: echo x\n"
			d, j := wait(t, strings.Replace(good, "    steps:\n", "    steps:\n"+hidden+triple, 1))
			got := waitFindings(d, j)
			require.NotEmpty(t, got)
			assert.Equal(t, 11, got[0].Line, messages(got))
			assert.Contains(t, got[0].Message, "の step は、egress の生成した三つ組のほかに")
		})

		t.Run("sleep の step が無ければ落とす", func(t *testing.T) {
			t.Parallel()
			d, j := wait(t, strings.Replace(good, "      - name: Wait\n        run: sleep 60\n", "      - name: Wait\n        run: echo\n", 1))
			msgs := messages(waitFindings(d, j))
			assert.Contains(t, msgs, "job `settle` に `sleep <秒>` の step は 1 件必要です（実際: 0）")
		})
	})
}

func Test_generatedTriple(t *testing.T) {
	t.Parallel()

	triple := strings.Join(harden.Render("        uses: bullfrogsec/bullfrog@x # v0.11.1", nil), "\n") + "\n"
	job := func(t *testing.T, steps string) (wfDoc, wfJob, *yaml.Node) {
		t.Helper()
		d := parsed(t, "w.yaml", "on:\n  push:\njobs:\n  settle:\n    runs-on: x\n    steps:\n"+steps)
		_, s := d.jobs[0].get("steps")
		return d, d.jobs[0], s
	}
	d, j, s := job(t, triple+"      - run: sleep 60\n")
	assert.Equal(t, 3, generatedTriple(d, j, s), "先頭が三つ組なら3つ飛ばす")
	d, j, s = job(t, "      - run: sleep 60\n      - run: sleep 1\n      - run: sleep 2\n")
	assert.Equal(t, 0, generatedTriple(d, j, s), "三つ組が無ければ飛ばさない")
	d, j, s = job(t, "      -\n        run: echo x\n"+triple)
	require.NotEmpty(t, hardenLines(d, j.id), "行で分けた先頭は三つ組として検出される")
	assert.Equal(t, 0, generatedTriple(d, j, s), "行で分けると見えない step が前に在れば飛ばさない")
}

func Test_allNone(t *testing.T) {
	t.Parallel()
	assert.True(t, allNone(yamlNode(t, "contents: none\nactions: none\n")))
	assert.False(t, allNone(yamlNode(t, "contents: none\nactions: read\n")))
	assert.False(t, allNone(yamlNode(t, "{}\n")), "空の mapping")
	assert.False(t, allNone(yamlNode(t, "read-all\n")), "mapping でない")
	assert.False(t, allNone(nil))
}

func Test_onlyKeys(t *testing.T) {
	t.Parallel()
	m := yamlNode(t, "name: a\nrun: b\n")
	assert.True(t, onlyKeys(m, "name", "run"))
	assert.False(t, onlyKeys(m, "run"))
}

func Test_regionCallerFindings(t *testing.T) {
	t.Parallel()

	t.Run("区間・配置・件数が合えば、呼ばれる側の検査の指摘を宣言の順に返す", func(t *testing.T) {
		t.Parallel()
		s := regionSpec()
		s.calledShape = func(d wfDoc) []lintreport.Finding {
			return []lintreport.Finding{{File: d.file, Line: 1, Message: "形が違います"}}
		}
		d := parsed(t, "line-verify.yaml", callersSrc)
		assert.Equal(t, []lintreport.Finding{
			{File: "a.yaml", Line: 1, Message: "形が違います"},
			{File: "b.yaml", Line: 1, Message: "形が違います"},
		}, regionCallerFindings(s, d, "checks.json", regionCalled(t), classifyGateJobs(s, d).callers))
	})

	t.Run("呼ばれる側が無ければ、その呼ばれる側の検査を呼ばない", func(t *testing.T) {
		t.Parallel()
		s := regionSpec()
		var seen []string
		s.calledShape = func(d wfDoc) []lintreport.Finding { seen = append(seen, d.file); return nil }
		called := regionCalled(t)
		delete(called, "b.yaml")
		d := parsed(t, "line-verify.yaml", callersSrc)
		assert.Empty(t, regionCallerFindings(s, d, "checks.json", called, classifyGateJobs(s, d).callers))
		assert.Equal(t, []string{"a.yaml"}, seen)
	})

	t.Run("件数が合わなければ落とす", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "line-verify.yaml", callersSrc)
		got := regionCallerFindings(regionSpec(), d, "checks.json", regionCalled(t), classifyGateJobs(regionSpec(), d).callers[:1])
		assert.Equal(t, []lintreport.Finding{{File: "line-verify.yaml", Line: 1,
			Message: "call-* の job は 1 件、checks.json の検査は 2 件です。call-* の job は check-callers の区間の外に置けません"}}, got)
	})
}

func Test_jobPlacement(t *testing.T) {
	t.Parallel()
	d := parsed(t, "line-verify.yaml", callersSrc)
	callers := classifyGateJobs(regionSpec(), d).callers
	assert.Empty(t, jobPlacement(d, callers))
	outside := append(append([]wfJob{}, callers...), wfJob{id: "call-x", line: 23})
	assert.Equal(t, []lintreport.Finding{{File: "line-verify.yaml", Line: 23, Message: "job `call-x` が check-callers の jobs の区間（10-22 行目）の外にあります"}}, jobPlacement(d, outside))
	assert.Empty(t, jobPlacement(parsed(t, "line-verify.yaml", "on: push\njobs:\n  call-x:\n    uses: x\n"), []wfJob{{id: "call-x", line: 3}}), "区間が無ければ見ない（印の欠けは区間の照合が落とす）")
}

func Test_needsPlacement(t *testing.T) {
	t.Parallel()
	gate := func(t *testing.T, src string) (wfDoc, wfJob) {
		t.Helper()
		d := parsed(t, "line-verify.yaml", src)
		for _, j := range d.jobs {
			if j.id == "line-gate" {
				return d, j
			}
		}
		t.Fatal("line-gate が無い")
		return wfDoc{}, wfJob{}
	}
	d, j := gate(t, callersSrc)
	assert.Empty(t, needsPlacement(d, j))
	d, j = gate(t, strings.Replace(callersSrc, "    needs:\n", "    needs:\n      - call-a\n", 1))
	assert.Equal(t, []lintreport.Finding{{File: "line-verify.yaml", Line: 25,
		Message: "job `line-gate` の needs の `call-a` が check-callers の needs の区間（26-29 行目）の外にあります"}}, needsPlacement(d, j))
	d, j = gate(t, strings.Replace(callersSrc, "    needs:\n      # check-callers:begin needs\n      - call-a\n      - call-b\n      # check-callers:end\n",
		"    needs:\n      # check-callers:begin needs\n      # check-callers:end\n", 1))
	assert.Empty(t, needsPlacement(d, j), "null の needs は並びとみなす")
	d, j = gate(t, strings.Replace(callersSrc, "    needs:\n      # check-callers:begin needs\n      - call-a\n      - call-b\n      # check-callers:end\n",
		"    needs: !!null [call-a]\n    x:\n      # check-callers:begin needs\n      # check-callers:end\n", 1))
	got := needsPlacement(d, j)
	require.Len(t, got, 1, messages(got))
	assert.Contains(t, got[0].Message, "job `line-gate` の needs の `call-a` が check-callers の needs の区間", "null の tag を付けた並びも項ごとに照らす")
}

func Test_regionSpan(t *testing.T) {
	t.Parallel()
	lines := strings.Split("jobs:\n  # check-callers:begin jobs\n  a:\n  # check-callers:end\n  # check-callers:begin needs\n", "\n")
	b, e, ok := regionSpan(lines, "jobs")
	assert.Equal(t, []any{2, 4, true}, []any{b, e, ok})
	_, _, ok = regionSpan(lines, "needs")
	assert.False(t, ok, "end の無い begin")
	_, _, ok = regionSpan(lines[:1], "jobs")
	assert.False(t, ok, "印の無い本文")
	b, e, ok = regionSpan(strings.Split("  # check-callers:begin jobs\n  # check-callers:begin jobs\n  # check-callers:end\n", "\n"), "jobs")
	assert.Equal(t, []any{1, 3, true}, []any{b, e, ok}, "begin が2つなら最初の begin から")
}

func Test_markerLine(t *testing.T) {
	t.Parallel()
	lines := []string{"jobs:", "  # check-callers:begin jobs", "      # check-callers:begin needs"}
	assert.Equal(t, 2, markerLine(lines, "jobs"))
	assert.Equal(t, 3, markerLine(lines, "needs"))
	assert.Equal(t, 1, markerLine(lines[:1], "jobs"))
}

func Test_callerTarget(t *testing.T) {
	t.Parallel()
	for _, f := range []string{lineVerifyFile, scheduledVerifyFile} {
		got := callerTarget(f)
		require.NotNil(t, got, f)
		assert.Equal(t, f, got.File)
	}
	assert.Nil(t, callerTarget("other.yaml"))
	assert.Nil(t, callerTarget(prGateFile), "gate は検査を呼ばない")
}

func Test_typesFindings(t *testing.T) {
	t.Parallel()

	find := func(t *testing.T, on string) []lintreport.Finding {
		t.Helper()
		return typesFindings(parsed(t, "wf/"+prGateFile, on+"jobs:\n  gate:\n    runs-on: x\n"), baseTypes)
	}

	for name, on := range map[string]string{
		"4つの types を並べる":    "on:\n  pull_request:\n    types: [opened, synchronize, reopened, edited]\n",
		"ほかの types を足してもよい": "on:\n  pull_request:\n    types: [edited, labeled, reopened, synchronize, opened]\n",
	} {
		t.Run(name+"なら違反0件", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, find(t, on))
		})
	}

	for name, c := range map[string]struct {
		on   string
		line int
		want string
	}{
		"types が無い（GitHub の既定は edited を含まない）": {"on:\n  pull_request:\n", 2, "（無いもの: opened, synchronize, reopened, edited）"},
		"edited が無い":      {"on:\n  pull_request:\n    types: [opened, synchronize, reopened]\n", 3, "（無いもの: edited）"},
		"単一値の types":      {"on:\n  pull_request:\n    types: edited\n", 3, "（無いもの: opened, synchronize, reopened）"},
		"起動するイベントが無い":     {"on:\n  push:\n", 1, "（無いもの: opened, synchronize, reopened, edited）"},
		"配列記法のイベント":       {"on: [pull_request]\n", 1, "（無いもの: opened, synchronize, reopened, edited）"},
		"types が null":    {"on:\n  pull_request:\n    types: ~\n", 3, "（無いもの: opened, synchronize, reopened, edited）"},
		"types が空配列":      {"on:\n  pull_request:\n    types: []\n", 3, "（無いもの: opened, synchronize, reopened, edited）"},
		"types が mapping": {"on:\n  pull_request:\n    types:\n      edited: x\n", 3, "（無いもの: opened, synchronize, reopened, edited）"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			got := find(t, c.on)
			require.Len(t, got, 1)
			assert.Equal(t, "wf/"+prGateFile, got[0].File)
			assert.Equal(t, c.line, got[0].Line)
			assert.Contains(t, got[0].Message, "pr-gate.yaml の Pull Request のトリガーの types は opened, synchronize, reopened, edited を含めます")
			assert.Contains(t, got[0].Message, c.want)
		})
	}
}

func Test_hardenLines(t *testing.T) {
	t.Parallel()

	triple := strings.Join(harden.Render("        uses: "+harden.Action+"@x", nil), "\n") + "\n"
	src := "on: push\njobs:\n  other:\n    runs-on: x\n  gate:\n    runs-on: x\n    steps:\n" + triple + "      - run: make ci-line-gate RUNNER_MODE=host\n"
	d := parsed(t, "g.yaml", src)

	t.Run("job の先頭の生成した三つ組の行を返す", func(t *testing.T) {
		t.Parallel()
		got := hardenLines(d, "gate")
		recoveryRun := 8 + len(harden.Head()) + len(harden.Recovery())
		assert.True(t, got[recoveryRun], "回復の step の run: の行")
		assert.False(t, got[len(strings.Split(src, "\n"))-1], "判定の step の run: の行")
	})

	t.Run("三つ組の無い job と無い job は空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, hardenLines(d, "other"))
		assert.Empty(t, hardenLines(d, "missing"))
	})
}

func Test_rulesetSet(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		file, want string
	}{
		"線の ruleset は gate":              {"r/lines.json", setGate},
		"デプロイブランチの ruleset は deploy-env": {"r/deploy-admin.json", setDeployEnv},
		"common の ruleset は集合を持たない":      {"r/common.json", setNone},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, rulesetSet(c.file))
		})
	}
}

func Test_linesRulesetFindings(t *testing.T) {
	t.Parallel()

	in := func(contexts ...requiredchecks.Context) gateInput {
		return gateInput{contexts: contexts, rulesetsDir: "r"}
	}

	t.Run("線の ruleset の required が gate だけなら違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, linesRulesetFindings(in(requiredchecks.Context{Name: "gate", File: "r/lines.json"}, requiredchecks.Context{Name: "x", File: "r/deploy-a.json"})))
	})

	for name, c := range map[string]struct {
		contexts []requiredchecks.Context
		want     string
	}{
		"線の ruleset に required が無い": {[]requiredchecks.Context{{Name: "x", File: "r/deploy-a.json"}}, "（実際: []）"},
		"gate でない context":          {[]requiredchecks.Context{{Name: "line-gate", File: "r/lines.json"}}, "（実際: [line-gate]）"},
		"gate のほかに context がある":     {[]requiredchecks.Context{{Name: "gate", File: "r/lines.json"}, {Name: "x", File: "r/lines.json"}}, "（実際: [gate, x]）"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			got := linesRulesetFindings(in(c.contexts...))
			require.Len(t, got, 1)
			assert.Equal(t, filepath.Join("r", linesRulesetFile), got[0].File)
			assert.Contains(t, got[0].Message, "`gate` の1つだけにします")
			assert.Contains(t, got[0].Message, c.want)
		})
	}
}

func Test_unwrapExpr(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		in, want string
	}{
		"前後の空白を除く":         {"  always()  ", "always()"},
		"全体を囲む ${{ }} を除く": {"${{ always() }}", "always()"},
		"囲みの内側の空白が無くても除く":  {" ${{a}} ", "a"},
		"空の値は空のまま":         {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, unwrapExpr(c.in))
		})
	}

	t.Run("2つの式を繋いだ値は、どちらか一方の式に縮めない", func(t *testing.T) {
		t.Parallel()
		got := unwrapExpr("${{ always() }} && ${{ failure() }}")
		assert.NotEqual(t, "always()", got)
		assert.NotEqual(t, "failure()", got)
	})
}

func Test_stepFindings(t *testing.T) {
	t.Parallel()

	judgeStep := "      - env:\n          NEEDS: ${{ toJSON(needs) }}\n        run: make ci-line-gate RUNNER_MODE=host\n"
	triple := strings.Join(harden.Render("        uses: "+harden.Action+"@x", nil), "\n") + "\n"
	find := func(t *testing.T, body string, s stepSpec) []lintreport.Finding {
		t.Helper()
		d := parsed(t, "g.yaml", "on: push\njobs:\n  gate:\n    runs-on: x\n"+body)
		return stepFindings("gate", d, d.jobs[0], s)
	}
	steps := func(extra ...string) string { return "    steps:\n" + strings.Join(extra, "") }

	t.Run("inline の無い stepSpec は、正本と同じ download の step も run: として拒む", func(t *testing.T) {
		t.Parallel()
		f := find(t, steps(downloadStep, judgeStep), lineStep)
		assert.Contains(t, messages(f), "判定の step より前の step に run: を置けません")
	})

	t.Run("inline を持つ stepSpec は、正本と同じ download の step を認める", func(t *testing.T) {
		t.Parallel()
		spec := lineStep
		spec.inline = download()
		assert.Empty(t, messages(find(t, steps(downloadStep, judgeStep), spec)))
	})

	t.Run("違反は違反の key の行と、step の行に付く", func(t *testing.T) {
		t.Parallel()
		got := find(t, "    env:\n      A: b\n"+steps("      - shell: sh\n        env:\n          NEEDS: x\n        run: make ci-line-gate RUNNER_MODE=host\n"), lineStep)
		lines := make([]int, 0, len(got))
		for _, f := range got {
			lines = append(lines, f.Line)
		}
		assert.ElementsMatch(t, []int{5, 8, 8}, lines)
	})

	t.Run("run: が違えば run: の行、判定の step が無ければ job の行に付く", func(t *testing.T) {
		t.Parallel()
		got := find(t, steps("      - env:\n          NEEDS: ${{ toJSON(needs) }}\n        run: make ci-line-gate RUNNER_MODE=host || true\n"), lineStep)
		require.Len(t, got, 1)
		assert.Equal(t, 8, got[0].Line)
		got = find(t, steps("      - uses: actions/checkout@x\n"), lineStep)
		require.Len(t, got, 1)
		assert.Equal(t, 3, got[0].Line)
	})

	for name, c := range map[string]struct {
		body string
		spec stepSpec
	}{
		"判定の step が1つ":                   {steps("      - uses: actions/checkout@x\n", judgeStep), lineStep},
		"判定の step の後ろの step は run: を持てる": {steps(judgeStep, "      - continue-on-error: true\n        run: sleep 1\n"), lineStep},
		"run: の前後の空白は字面の差にしない":           {steps("      - env:\n          NEEDS: ${{ toJSON(needs) }}\n        run: |\n          make ci-line-gate RUNNER_MODE=host\n"), lineStep},
		"前に生成した bullfrog の三つ組がある":        {steps(triple, "      - uses: actions/checkout@x\n", judgeStep), lineStep},
	} {
		t.Run(name+"なら違反0件", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, find(t, c.body, c.spec))
		})
	}

	for name, c := range map[string]struct {
		body string
		spec stepSpec
		want []string
	}{
		"steps が無い":                     {"", lineStep, []string{"steps の一覧がありません"}},
		"steps が一覧でない":                  {"    steps: x\n", lineStep, []string{"steps の一覧がありません"}},
		"判定の step が無い":                  {steps("      - uses: actions/checkout@x\n"), lineStep, []string{"（実際: 0）"}},
		"判定の step が2つ":                  {steps(judgeStep, judgeStep), lineStep, []string{"（実際: 2）"}},
		"別の入口を起動する step が並ぶ":            {steps(judgeStep, "      - run: make ci-needs-judge RUNNER_MODE=host\n"), lineStep, []string{"（実際: 2）"}},
		"|| で失敗を打ち消す":                   {steps(strings.Replace(judgeStep, "RUNNER_MODE=host", "RUNNER_MODE=host || true", 1)), lineStep, []string{"run: は `make ci-line-gate RUNNER_MODE=host` にします"}},
		"; で後続を足す":                      {steps(strings.Replace(judgeStep, "RUNNER_MODE=host", "RUNNER_MODE=host; exit 0", 1)), lineStep, []string{"run: は `make ci-line-gate RUNNER_MODE=host` にします"}},
		"別の入口を判定に使う":                    {steps(strings.Replace(judgeStep, "ci-line-gate", "ci-needs-judge", 1)), lineStep, []string{"run: は `make ci-line-gate RUNNER_MODE=host` にします"}},
		"判定の step が continue-on-error":  {steps("      - continue-on-error: true\n        " + strings.TrimPrefix(judgeStep, "      - ")), lineStep, []string{"continue-on-error: を置けません"}},
		"判定の step が if:":                {steps("      - if: false\n        " + strings.TrimPrefix(judgeStep, "      - ")), lineStep, []string{"if: を置けません"}},
		"判定の step が shell:":             {steps("      - shell: bash -c 'exit 0' {0}\n        " + strings.TrimPrefix(judgeStep, "      - ")), lineStep, []string{"判定の step に shell: を置けません"}},
		"判定の step が working-directory:": {steps("      - working-directory: x\n        " + strings.TrimPrefix(judgeStep, "      - ")), lineStep, []string{"判定の step に working-directory: を置けません"}},
		"判定の step が id:":                {steps("      - id: judge\n        " + strings.TrimPrefix(judgeStep, "      - ")), lineStep, []string{"判定の step に id: を置けません"}},
		"判定の step の env に MAKEFLAGS":    {steps(strings.Replace(judgeStep, "        run:", "          MAKEFLAGS: -n\n        run:", 1)), lineStep, []string{"env に `MAKEFLAGS` を置けません"}},
		"判定の step の env に BASE_SHA":     {steps("      - env:\n          NEEDS: ${{ toJSON(needs) }}\n          BASE_SHA: a\n        run: make ci-line-gate RUNNER_MODE=host\n"), lineStep, []string{"env に `BASE_SHA` を置けません"}},
		"判定の step の env が mapping でない":  {steps("      - env: x\n        run: make ci-line-gate RUNNER_MODE=host\n"), lineStep, []string{"env: を読めません", "NEEDS は `${{ toJSON(needs) }}` にします"}},
		"job が continue-on-error":       {"    continue-on-error: true\n" + steps(judgeStep), lineStep, []string{"job `gate` に continue-on-error を置けません"}},
		"job が env:":                    {"    env:\n      MAKEFLAGS: -n\n" + steps(judgeStep), lineStep, []string{"job `gate` に env: を置けません"}},
		"job が defaults:":               {"    defaults:\n      run:\n        shell: sh\n" + steps(judgeStep), lineStep, []string{"job `gate` に defaults: を置けません"}},
		"job が container:":              {"    container: alpine\n" + steps(judgeStep), lineStep, []string{"job `gate` に container: を置けません"}},
		"判定の step より前の run:":            {steps("      - run: echo MAKEFLAGS=-n >> \"$GITHUB_ENV\"\n", judgeStep), lineStep, []string{"判定の step より前の step に run: を置けません"}},
		"三つ組より前の run:":                  {steps("      - run: echo x\n", triple, judgeStep), lineStep, []string{"判定の step より前の step に run: を置けません", "判定の step より前の step に run: を置けません"}},
		"生成と違う回復の step の run:":          {steps(strings.Replace(triple, harden.RecoveryScript()[1], harden.RecoveryScript()[1]+" && echo MAKEFLAGS=-n >> \"$GITHUB_ENV\"", 1), judgeStep), lineStep, []string{"判定の step より前の step に run: を置けません"}},
		"NEEDS が無い":                     {steps("      - run: make ci-line-gate RUNNER_MODE=host\n"), lineStep, []string{"NEEDS は `${{ toJSON(needs) }}` にします"}},
		"NEEDS が別の値":                    {steps(strings.Replace(judgeStep, "toJSON(needs)", "'{}'", 1)), lineStep, []string{"NEEDS は `${{ toJSON(needs) }}` にします"}},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			got := find(t, c.body, c.spec)
			require.Len(t, got, len(c.want), messages(got))
			for i, w := range c.want {
				assert.Equal(t, "g.yaml", got[i].File)
				assert.Contains(t, got[i].Message, w)
			}
		})
	}
}

func Test_judgeFindings(t *testing.T) {
	t.Parallel()

	judge := func(t *testing.T, body string) wfJob {
		t.Helper()
		return parsed(t, "g.yaml", "on: push\njobs:\n  gate:\n"+body).jobs[0]
	}
	want := []string{"call-x", "call-a"}

	for name, body := range map[string]string{
		"配列の needs と always()":       "    needs: [call-x, call-a]\n    if: always()\n",
		"${{ always() }} も always()": "    needs: [call-a, call-x]\n    if: ${{ always() }}\n",
	} {
		t.Run(name+"なら違反0件", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, judgeFindings("gate", "g.yaml", judge(t, body), want))
		})
	}

	t.Run("単一値の needs を読む", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, judgeFindings("gate", "g.yaml", judge(t, "    needs: call-a\n    if: always()\n"), []string{"call-a"}))
	})

	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"if: が無い":            {"    needs: [call-x, call-a]\n", []string{"if: がありません"}},
		"if: が always() でない": {"    needs: [call-x, call-a]\n    if: success()\n", []string{"if: は always() にします"}},
		"always() にほかの条件を足す": {"    needs: [call-x, call-a]\n    if: always() && github.event_name == 'push'\n", []string{"if: は always() にします"}},
		"needs が無い":          {"    if: always()\n", []string{"needs: がありません"}},
		"needs が読めない":        {"    needs: {a: b}\n    if: always()\n", []string{"needs: を job の id の一覧として読めません"}},
		"needs が欠ける":         {"    needs: [call-x]\n    if: always()\n", []string{"needs: に `call-a` がありません", "needs: は 1 件、宣言から導かれる job は 2 件です"}},
		"needs が余る":          {"    needs: [call-x, call-a, call-z]\n    if: always()\n", []string{"`call-z` は宣言から導かれない job です", "needs: は 3 件、宣言から導かれる job は 2 件です"}},
		"needs が重複する":        {"    needs: [call-x, call-a, call-a]\n    if: always()\n", []string{"needs: は 3 件、宣言から導かれる job は 2 件です"}},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			got := judgeFindings("gate", "g.yaml", judge(t, c.body), want)
			require.Len(t, got, len(c.want))
			for i, w := range c.want {
				assert.Equal(t, "g.yaml", got[i].File)
				assert.Contains(t, got[i].Message, "job `gate` ")
				assert.Contains(t, got[i].Message, w)
			}
		})
	}
}

func Test_isAlways(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src  string
		want bool
	}{
		"always() そのもの":              {"always()", true},
		"引用符の中の前後の空白は問わない":           {"' always() '", true},
		"${{ }} で囲んだ always()":       {"${{ always() }}", true},
		"空白の無い ${{ }} の always()":    {"${{always()}}", true},
		"二重引用符の中の ${{ }} の always()": {"\"${{ always() }} \"", true},
		"別の関数":                      {"success()", false},
		"always() に条件を足す":           {"always() && true", false},
		"${{ always() }} の後ろに条件を足す": {"${{ always() }} && true", false},
		"${{ }} の中で条件を足す":           {"${{ always() || failure() }}", false},
		"配列":                        {"[always()]", false},
		"取り消しだけを除く式":                {"${{ !cancelled() }}", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, isAlways(yamlNode(t, "v: "+c.src).Content[1]))
		})
	}

	t.Run("nil は always() ではない", func(t *testing.T) {
		t.Parallel()
		assert.False(t, isAlways(nil))
	})
}

func Test_needsOf(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src    string
		want   []string
		wantOK bool
	}{
		"単一値":         {"a", []string{"a"}, true},
		"配列":          {"[a, b]", []string{"a", "b"}, true},
		"空の配列":        {"[]", []string{}, true},
		"空（印のコメントだけ）": {"\n  # check-callers:begin needs\n  # check-callers:end\n", []string{}, true},
		"配列の要素が配列":    {"[[a]]", nil, false},
		"マッピング":       {"{a: b}", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := needsOf(yamlNode(t, "v: "+c.src).Content[1])
			assert.Equal(t, c.wantOK, ok)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_lineVerifyTriggerFindings(t *testing.T) {
	t.Parallel()

	find := func(t *testing.T, on string) []lintreport.Finding {
		t.Helper()
		return lineVerifyTriggerFindings(parsed(t, lineVerifyFile, on+"jobs:\n  line-gate:\n    runs-on: x\n"))
	}

	for name, on := range map[string]string{
		"push だけ":        "on:\n  push:\n",
		"印の付いた branches": "on:\n  push:\n    branches: # branch-set: lines\n      - 'main'\n",
		"単一値の push":      "on: push\n",
		"push の値が null":  "on:\n  push: ~\n",
	} {
		t.Run(name+"なら違反0件", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, find(t, on))
		})
	}

	for name, c := range map[string]struct {
		on   string
		want []string
	}{
		"pull_request でも起動する":     {"on:\n  push:\n  pull_request:\n", []string{"push のほかのイベント（pull_request）"}},
		"push が無い":                {"on:\n  workflow_dispatch:\n", []string{"push のほかのイベント（workflow_dispatch）", "push トリガーがありません"}},
		"push を paths で絞る":        {"on:\n  push:\n    paths:\n      - x\n", []string{"`paths` があります"}},
		"push を paths-ignore で絞る": {"on:\n  push:\n    paths-ignore:\n      - x\n", []string{"`paths-ignore` があります"}},
		"push の値が空でないスカラー":        {"on:\n  push: x\n", []string{"push の値を読めません"}},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			got := find(t, c.on)
			require.Len(t, got, len(c.want))
			for i, w := range c.want {
				assert.Contains(t, got[i].Message, w)
			}
		})
	}
}

func Test_calledFindings(t *testing.T) {
	t.Parallel()

	ok := parsed(t, "wf/a.yaml", "on:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n")
	skips := parsed(t, "wf/a.yaml", "on:\n  workflow_call:\njobs:\n  a:\n    if: x\n    runs-on: x\n")
	in := gateInput{
		decl:       checksdecl.Decl{Checks: []checksdecl.Check{declCheck("a", "a.yaml", checksdecl.ScopeTree, true), declCheck("a2", "a.yaml", checksdecl.ScopeChange, true)}},
		checksPath: "checks.json", workflowsDir: "wf",
	}

	t.Run("同じ workflow を名指す検査が2つあっても1度だけ検査する", func(t *testing.T) {
		t.Parallel()
		got := calledFindings(in, nil, map[string]wfDoc{"a.yaml": skips}, nil)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "が always() ではありません")
	})

	t.Run("workflow が無ければ宣言の側へ報告する", func(t *testing.T) {
		t.Parallel()
		got := calledFindings(in, nil, map[string]wfDoc{}, nil)
		require.Len(t, got, 1)
		assert.Equal(t, "checks.json", got[0].File)
		assert.Contains(t, got[0].Message, "検査 `a` の workflow `a.yaml` が wf にありません")
	})

	t.Run("解釈できなかった workflow は無いとは報告しない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, calledFindings(in, nil, map[string]wfDoc{}, map[string]bool{"a.yaml": true}))
	})

	t.Run("線の検証が呼ぶ検査に workflow_call が無ければ違反", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/a.yaml", "on:\n  pull_request:\njobs:\n  a:\n    runs-on: x\n")
		got := calledFindings(in, nil, map[string]wfDoc{"a.yaml": d}, nil)
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "に workflow_call トリガーがありません")
	})

	t.Run("起動条件を生成しない workflow だけ、最上位の concurrency を違反にする", func(t *testing.T) {
		t.Parallel()
		docs := map[string]wfDoc{"a.yaml": parsed(t, "wf/a.yaml", "on: workflow_call\nconcurrency:\n  group: x\njobs:\n  a:\n    runs-on: x\n")}
		got := calledFindings(in, map[string]checktriggers.Regions{"b.yaml": {}}, docs, nil)
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "最上位に concurrency を持っています")
		assert.Empty(t, calledFindings(in, map[string]checktriggers.Regions{"a.yaml": {}}, docs, nil))
		assert.Empty(t, calledFindings(in, nil, docs, nil), "生成できなかったときは見ない")
	})

	t.Run("workflow_call だけで起動する workflow は違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, calledFindings(in, nil, map[string]wfDoc{"a.yaml": ok}, nil))
	})
}

func Test_calledConcurrencyFindings(t *testing.T) {
	t.Parallel()
	const jobs = "jobs:\n  a:\n    runs-on: x\n"
	assert.Empty(t, calledConcurrencyFindings(parsed(t, "a.yaml", "on: workflow_call\n"+jobs)))
	assert.Empty(t, calledConcurrencyFindings(parsed(t, "a.yaml", "on:\n  workflow_call:\n  push:\nconcurrency:\n  group: x\n"+jobs)), "自身の push の run をまとめる")
	got := calledConcurrencyFindings(parsed(t, "a.yaml", "on: workflow_call\nconcurrency:\n  group: x\n"+jobs))
	require.Len(t, got, 1)
	assert.Equal(t, 2, got[0].Line)
}

func Test_calledWorkflowFindings(t *testing.T) {
	t.Parallel()

	const job = "jobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n"

	for name, src := range map[string]string{
		"workflow_call だけで起動し、job の if: と concurrency を持たない": "on:\n  workflow_call:\n" + job,
		"step の if: は問わない":                       "on:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n    steps:\n      - if: github.event_name == 'pull_request'\n",
		"job の if: が always()":                   "on: workflow_call\njobs:\n  a:\n    if: always()\n    runs-on: x\n",
		"job の if: が ${{ always() }}":            "on: workflow_call\njobs:\n  a:\n    if: ${{ always() }}\n    runs-on: x\n",
		"push・schedule・workflow_dispatch でも起動する": "on:\n  workflow_call:\n  push:\n  schedule:\n    - cron: '0 0 * * 1'\n  workflow_dispatch:\n" + job,
	} {
		t.Run(name+"なら違反0件", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, calledWorkflowFindings(parsed(t, "a.yaml", src), true))
		})
	}

	for name, c := range map[string]struct {
		src  string
		line int
		want string
	}{
		"workflow_call が無い":                     {"on:\n  push:\n" + job, 1, "workflow_call トリガーがありません"},
		"job の if: が always() でない":              {"on: workflow_call\njobs:\n  a:\n    if: x\n    runs-on: x\n", 4, "job `a` の if: が always() ではありません"},
		"job の if: が always() に条件を足す":           {"on: workflow_call\njobs:\n  a:\n    if: always() && github.event_name == 'pull_request'\n    runs-on: x\n", 4, "job `a` の if: が always() ではありません"},
		"job の if: が !cancelled()":              {"on: workflow_call\njobs:\n  a:\n    if: ${{ !cancelled() }}\n    runs-on: x\n", 4, "job `a` の if: が always() ではありません"},
		"job の if: が ${{ always() }} の後ろに条件を足す": {"on: workflow_call\njobs:\n  a:\n    if: ${{ always() }} && x\n    runs-on: x\n", 4, "job `a` の if: が always() ではありません"},
		"job の if: の値がスカラーでない":                  {"on: workflow_call\njobs:\n  a:\n    if: [always()]\n    runs-on: x\n", 4, "job `a` の if: が always() ではありません"},
		"job が無い":                     {"on: workflow_call\njobs: {}\n", 1, "に job が1つもありません"},
		"job の continue-on-error":     {"on: workflow_call\njobs:\n  a:\n    continue-on-error: true\n    runs-on: x\n", 4, "job `a` が continue-on-error を持っています"},
		"job の concurrency の mapping": {"on: workflow_call\njobs:\n  a:\n    concurrency:\n      group: x\n    runs-on: x\n", 4, "job `a` が concurrency を持っています"},
		"job の concurrency の単一値":      {"on: workflow_call\njobs:\n  a:\n    concurrency: x-${{ github.job }}\n    runs-on: x\n", 4, "job `a` が concurrency を持っています"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			got := calledWorkflowFindings(parsed(t, "a.yaml", c.src), true)
			require.Len(t, got, 1, messages(got))
			assert.Equal(t, "a.yaml", got[0].File)
			assert.Equal(t, c.line, got[0].Line)
			assert.Contains(t, got[0].Message, c.want)
		})
	}

	t.Run("線の検証が呼ばない検査は、workflow_call を持たなくてよい", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, calledWorkflowFindings(parsed(t, "a.yaml", "on:\n  pull_request:\n"+job), false))
	})

	t.Run("自身で起動するだけの検査でも、job の if: は違反", func(t *testing.T) {
		t.Parallel()
		got := calledWorkflowFindings(parsed(t, "a.yaml", "on:\n  pull_request:\njobs:\n  a:\n    if: false\n    runs-on: x\n"), false)
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "job `a` の if: が always() ではありません")
	})

	t.Run("workflow の concurrency は [calledFindings] に任せる", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, calledWorkflowFindings(parsed(t, "a.yaml", "on: workflow_call\nconcurrency:\n  group: x\n"+job), true))
	})
}

func Test_mayEqualContext(t *testing.T) {
	t.Parallel()

	contexts := map[string]bool{"gate": true, "deploy-source-check-dev": true}
	for name, want := range map[string]bool{
		"deploy-source-check-${{ x }}": true,
		"${{ x }}":                     true,
		"g${{ x }}e":                   true,
		"tf-policy-rego (${{ x }})":    false,
		"gate-${{ x }}":                false,
		"gate":                         false,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, mayEqualContext(name, contexts))
		})
	}
}

func Test_collisionFindings(t *testing.T) {
	t.Parallel()

	jobs := func(t *testing.T, file string, ids ...string) wfDoc {
		t.Helper()
		var src strings.Builder
		src.WriteString("on: push\njobs:\n")
		for _, id := range ids {
			src.WriteString("  " + id + ":\n    runs-on: x\n")
		}
		return parsed(t, file, src.String())
	}
	contexts := map[string]bool{"call-x": true, "gate": true}

	// 宛先 B の workflow の別の id の job が、name: で宛先 A の required の名前を報告すると、A の失敗を B の成功が覆いうる。
	t.Run("ほかの job が name: で required context と同じ名前を報告すれば違反", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/deploy-gate-admin.yaml", "on:\n  pull_request:\njobs:\n  extra:\n    name: deploy-source-check-dev\n    runs-on: x\n")
		got := collisionFindings([]wfDoc{d}, map[string]bool{"deploy-source-check-dev": true})
		require.Len(t, got, 1, messages(got))
		assert.Equal(t, "wf/deploy-gate-admin.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "job `extra` の name: `deploy-source-check-dev` が ruleset の required context と同じ名前です")
	})

	t.Run("直接起動する workflow の job の name: が式を含めば違反", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/x.yaml", "on:\n  pull_request:\njobs:\n  extra:\n    name: deploy-source-check-${{ github.base_ref }}\n    runs-on: x\n")
		got := collisionFindings([]wfDoc{d}, map[string]bool{"deploy-source-check-dev": true})
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "job `extra` の name: が式を含みます")
	})

	// 呼ばれた job は `<caller> / <name>` で報告されるので、required context と衝突しない。
	t.Run("workflow_call だけで起動する workflow の job の name: は、required と同じ名前でも式を含んでも違反にしない", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/called.yaml", "on:\n  workflow_call:\njobs:\n  verify:\n    name: gate\n    runs-on: x\n  shard:\n    name: s-${{ matrix.n }}\n    runs-on: x\n")
		assert.Empty(t, collisionFindings([]wfDoc{d}, map[string]bool{"gate": true}))
	})

	t.Run("required context と違う name: は違反にしない", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/x.yaml", "on:\n  pull_request:\njobs:\n  extra:\n    name: Extra\n    runs-on: x\n")
		assert.Empty(t, collisionFindings([]wfDoc{d}, map[string]bool{"deploy-source-check-dev": true}))
	})

	t.Run("gate と line-gate がそれぞれの workflow に在り、call-* が context と重ならなければ違反0件", func(t *testing.T) {
		t.Parallel()
		docs := []wfDoc{jobs(t, "wf/"+prGateFile, "gate", "call-a"), jobs(t, "wf/"+lineVerifyFile, "line-gate", "call-a")}
		assert.Empty(t, collisionFindings(docs, contexts))
	})

	for name, c := range map[string]struct {
		doc  func(t *testing.T) wfDoc
		want string
	}{
		"gate が pr-gate.yaml の外にある":          {func(t *testing.T) wfDoc { return jobs(t, "wf/ci.yaml", "gate") }, "`gate` は pr-gate.yaml の外に置けません"},
		"line-gate が line-verify.yaml の外にある": {func(t *testing.T) wfDoc { return jobs(t, "wf/"+prGateFile, "line-gate") }, "`line-gate` は line-verify.yaml の外に置けません"},
		"call-* が context と同じ名前":             {func(t *testing.T) wfDoc { return jobs(t, "wf/ci.yaml", "call-x") }, "`call-x` が ruleset の required context と同じ名前です"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			got := collisionFindings([]wfDoc{c.doc(t)}, contexts)
			require.Len(t, got, 1)
			assert.Equal(t, 3, got[0].Line)
			assert.Contains(t, got[0].Message, c.want)
		})
	}

	t.Run("call- で始まらない job は context と同じ名前でも衝突にしない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, collisionFindings([]wfDoc{jobs(t, "wf/ci.yaml", "x")}, map[string]bool{"x": true}))
	})
}

// planDecl は、env dev の plan の context を2つ持つ検査の宣言。
var planDecl = checksdecl.Decl{Checks: []checksdecl.Check{
	{Name: "terraform-plan-dev", Workflow: "terraform-plan-dev.yaml", PlanEnv: "dev", Contexts: []string{"plan-dev-identity", "plan-dev-workload"}},
}}

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

// planWorkflow は、検出の job・plan の本体・判定の job を root ごとに持つ、宛先1つの plan の workflow。
const planWorkflow = `on:
  pull_request:
    types: [opened, synchronize, reopened, edited]
    branches: # branch-set: deploy-env:dev
      - 'develop'
jobs:
  detect-infra-code:
    runs-on: x
    steps:
      - run: make -k infra-code-gate RUNNER_MODE=host
  run-plan-dev-identity:
    needs: detect-infra-code
    if: ${{ needs.detect-infra-code.result == 'success' }}
    runs-on: x
    steps:
      - run: make ci-plan-dev-identity RUNNER_MODE=host
  plan-dev-identity:
    needs: [run-plan-dev-identity]
    if: ${{ always() }}
    runs-on: x
    permissions:
      contents: read
    steps:
      - name: Judge the identity plan
        env:
          NEEDS: ${{ toJSON(needs) }}
        run: make ci-needs-judge RUNNER_MODE=host
  run-plan-dev-workload:
    needs: detect-infra-code
    if: ${{ needs.detect-infra-code.result == 'success' }}
    runs-on: x
    steps:
      - run: make ci-plan-dev-workload RUNNER_MODE=host
  plan-dev-workload:
    needs: [run-plan-dev-workload]
    if: ${{ always() }}
    runs-on: x
    permissions:
      contents: read
    steps:
      - name: Judge the workload plan
        env:
          NEEDS: ${{ toJSON(needs) }}
        run: make ci-needs-judge RUNNER_MODE=host
`

// editorconfig-checker-enable

func Test_planJudgeFindings(t *testing.T) {
	t.Parallel()

	doc := func(t *testing.T, from, to string) wfDoc {
		t.Helper()
		src := planWorkflow
		if from != "" {
			require.Contains(t, src, from)
			src = strings.Replace(src, from, to, 1)
		}
		return parsed(t, "wf/deploy-gate-dev.yaml", src)
	}

	t.Run("判定の job が本体だけを待ち、make ci-needs-judge だけで判定すれば違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, messages(planJudgeFindings(planDecl, "checks.json", []wfDoc{doc(t, "", "")}, gomodules.Download{})))
	})

	t.Run("plan_env を持たない検査の contexts は判定の対象にせず、Pull Request の本体を宣言の外として落とす", func(t *testing.T) {
		t.Parallel()
		decl := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "x", Workflow: "x.yaml", Contexts: []string{"plan-dev-identity"}}}}
		got := messages(planJudgeFindings(decl, "checks.json", []wfDoc{doc(t, "run: make ci-needs-judge RUNNER_MODE=host\n  run-plan-dev-workload", "run: echo\n  run-plan-dev-workload")}, gomodules.Download{}))
		assert.Contains(t, got, "job `run-plan-dev-identity` は Pull Request で make ci-plan-dev-identity を走らせますが、checks.json の plan_env を持つ検査の contexts に `plan-dev-identity` がありません")
		assert.NotContains(t, got, "判定の step")
	})

	// 宣言から1つの root の context が落ちると、その root の plan は赤でも merge を止めない。
	t.Run("宣言から root の context が落ちれば、その本体を違反にする", func(t *testing.T) {
		t.Parallel()
		decl := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "terraform-plan-dev", Workflow: "terraform-plan-dev.yaml", PlanEnv: "dev", Contexts: []string{"plan-dev-identity"}}}}
		got := planJudgeFindings(decl, "checks.json", []wfDoc{doc(t, "", "")}, gomodules.Download{})
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "job `run-plan-dev-workload` は Pull Request で make ci-plan-dev-workload を走らせますが")
	})

	// ほかの workflow の本体は、宛先の workflow の判定の job が待たないので、赤でも merge を止めない。
	t.Run("宣言の context の本体が、判定の job の無い別の workflow にもあれば違反", func(t *testing.T) {
		t.Parallel()
		other := parsed(t, "wf/extra.yaml", "on:\n  pull_request:\njobs:\n  extra-plan:\n    runs-on: x\n    steps:\n      - run: make ci-plan-dev-workload RUNNER_MODE=host\n")
		got := messages(planJudgeFindings(planDecl, "checks.json", []wfDoc{doc(t, "", ""), other}, gomodules.Download{}))
		assert.Contains(t, got, "job `extra-plan` は Pull Request で make ci-plan-dev-workload を走らせますが、同じ workflow に判定の job `plan-dev-workload` がありません")
	})

	t.Run("RUNNER_MODE=host を前に置く本体も、宣言から落ちた context として落とす", func(t *testing.T) {
		t.Parallel()
		decl := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "terraform-plan-dev", Workflow: "terraform-plan-dev.yaml", PlanEnv: "dev", Contexts: []string{"plan-dev-identity"}}}}
		d := doc(t, "      - run: make ci-plan-dev-workload RUNNER_MODE=host\n", "      - run: make RUNNER_MODE=host ci-plan-dev-workload\n")
		got := planJudgeFindings(decl, "checks.json", []wfDoc{d}, gomodules.Download{})
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "job `run-plan-dev-workload` は Pull Request で make ci-plan-dev-workload を走らせますが、checks.json の plan_env を持つ検査の contexts に `plan-dev-workload` がありません")
	})

	t.Run("plan-gate.yaml が呼ぶ workflow（pull_request で起動しない）の plan は、宣言の context を求めない", func(t *testing.T) {
		t.Parallel()
		decl := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "terraform-plan-dev", Workflow: "terraform-plan-dev.yaml", PlanEnv: "dev"}}}
		called := parsed(t, "wf/terraform-plan-dev.yaml", "on:\n  workflow_call:\njobs:\n  dev-identity:\n    runs-on: x\n    steps:\n      - run: make ci-plan-dev-identity RUNNER_MODE=host\n")
		assert.Empty(t, planJudgeFindings(decl, "checks.json", []wfDoc{called}, gomodules.Download{}))
	})

	t.Run("context が plan-<plan_env>-<root> の形でなければ違反", func(t *testing.T) {
		t.Parallel()
		for _, ctx := range []string{"plan-stg-identity", "dev-identity", "plan-dev-"} {
			decl := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "terraform-plan-dev", Workflow: "terraform-plan-dev.yaml", PlanEnv: "dev", Contexts: []string{ctx}}}}
			got := messages(planJudgeFindings(decl, "checks.json", nil, gomodules.Download{}))
			assert.Contains(t, got, "検査 `terraform-plan-dev` の context `"+ctx+"` は `plan-dev-<root>` の形にします", ctx)
		}
	})

	// 入口の名前を表示するだけの job を本体と数えると、判定は表示の成功を待つ。
	t.Run("入口の名前を引数や表示に持つだけの job は本体に数えない", func(t *testing.T) {
		t.Parallel()
		for _, run := range []string{"echo make ci-plan-dev-identity RUNNER_MODE=host", "make ci-plan-dev-identity RUNNER_MODE=host || true", "make -n ci-plan-dev-identity RUNNER_MODE=host"} {
			got := messages(planJudgeFindings(planDecl, "checks.json", []wfDoc{doc(t, "      - run: make ci-plan-dev-identity RUNNER_MODE=host\n", "      - run: "+run+"\n")}, gomodules.Download{}))
			assert.Contains(t, got, "make ci-plan-dev-identity を走らせる plan の job（本体）が 1 件必要です（実際: 0）", run)
		}
	})

	for name, c := range map[string]struct{ from, to, want string }{
		// 検出の job が落ちると本体は skip され、本体だけを待つ判定は落ちる。検出の job を待たせても判定は変わらないが、
		// 過不足の検査は本体だけを求める。
		"needs に検出の job を足す":          {"    needs: [run-plan-dev-identity]\n", "    needs: [run-plan-dev-identity, detect-infra-code]\n", "の needs: の `detect-infra-code` は宣言から導かれない job です"},
		"needs から本体を外す":               {"    needs: [run-plan-dev-identity]\n", "    needs: [detect-infra-code]\n", "の needs: に `run-plan-dev-identity` がありません"},
		"needs に別の root の本体を置く":       {"    needs: [run-plan-dev-identity]\n", "    needs: [run-plan-dev-workload]\n", "の needs: に `run-plan-dev-identity` がありません"},
		"if: が always() でない":          {"    needs: [run-plan-dev-identity]\n    if: ${{ always() }}\n", "    needs: [run-plan-dev-identity]\n    if: ${{ !cancelled() }}\n", "の if: は always() にします"},
		"判定の job に if: が無い":           {"    needs: [run-plan-dev-identity]\n    if: ${{ always() }}\n", "    needs: [run-plan-dev-identity]\n", "に if: がありません"},
		"判定の step が別の入口を起動する":         {"        run: make ci-needs-judge RUNNER_MODE=host\n  run-plan-dev-workload", "        run: make ci-line-gate RUNNER_MODE=host\n  run-plan-dev-workload", "の判定の step の run: は `make ci-needs-judge RUNNER_MODE=host` にします"},
		"判定の step が NEEDS を渡さない":      {"          NEEDS: ${{ toJSON(needs) }}\n        run: make ci-needs-judge RUNNER_MODE=host\n  run-plan-dev-workload", "          NEEDS: x\n        run: make ci-needs-judge RUNNER_MODE=host\n  run-plan-dev-workload", "の env の NEEDS は"},
		"判定の step に if: を置く":          {"      - name: Judge the identity plan\n", "      - name: Judge the identity plan\n        if: false\n", "の判定の step に if: を置けません"},
		"判定の step より前に run: を足す":      {"      - name: Judge the identity plan\n", "      - run: echo x >> \"$GITHUB_ENV\"\n      - name: Judge the identity plan\n", "判定の step より前の step に run: を置けません"},
		"判定の job に continue-on-error": {"  plan-dev-identity:\n", "  plan-dev-identity:\n    continue-on-error: true\n", "continue-on-error を置けません"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, messages(planJudgeFindings(planDecl, "checks.json", []wfDoc{doc(t, c.from, c.to)}, gomodules.Download{})), c.want)
		})
	}

	// 本体が無い判定の job は、何も見ずに合格を報告する。
	t.Run("同じ workflow に本体が無ければ違反", func(t *testing.T) {
		t.Parallel()
		got := messages(planJudgeFindings(planDecl, "checks.json", []wfDoc{doc(t, "      - run: make ci-plan-dev-identity RUNNER_MODE=host\n", "      - run: echo\n")}, gomodules.Download{}))
		assert.Contains(t, got, "job `plan-dev-identity` の workflow に、make ci-plan-dev-identity を走らせる plan の job（本体）が 1 件必要です（実際: 0）")
	})

	t.Run("本体が2つ在れば違反", func(t *testing.T) {
		t.Parallel()
		got := messages(planJudgeFindings(planDecl, "checks.json", []wfDoc{doc(t, "      - run: make ci-plan-dev-workload RUNNER_MODE=host\n", "      - run: make ci-plan-dev-identity RUNNER_MODE=host\n")}, gomodules.Download{}))
		assert.Contains(t, got, "make ci-plan-dev-identity を走らせる plan の job（本体）が 1 件必要です（実際: 2）")
	})

	// 判定の job が自分で plan を走らせると、本体の skip を待たずに成功を報告する。
	t.Run("判定の job が自分で plan を走らせれば、本体に数えずに違反", func(t *testing.T) {
		t.Parallel()
		self := doc(t, "        run: make ci-needs-judge RUNNER_MODE=host\n  run-plan-dev-workload", "        run: make ci-plan-dev-identity RUNNER_MODE=host\n  run-plan-dev-workload")
		got := messages(planJudgeFindings(planDecl, "checks.json", []wfDoc{self}, gomodules.Download{}))
		assert.Contains(t, got, "job `plan-dev-identity` の steps に make の入口を起動する step は 1 件必要です（実際: 0）")
		assert.NotContains(t, got, "（本体）が 1 件必要です")
	})

	t.Run("入口の名前の前方だけ一致する job は本体に数えない", func(t *testing.T) {
		t.Parallel()
		got := messages(planJudgeFindings(planDecl, "checks.json", []wfDoc{doc(t, "      - run: make ci-plan-dev-identity RUNNER_MODE=host\n", "      - run: make ci-plan-dev-identity-x RUNNER_MODE=host\n")}, gomodules.Download{}))
		assert.Contains(t, got, "（実際: 0）")
	})
}

func Test_wantSet(t *testing.T) {
	t.Parallel()

	three := branchdecl.Branches{Deploy: []branchdecl.DeployBranch{
		{Branch: "admin", Env: "admin"}, {Branch: "security", Env: "sec"}, {Branch: "develop", Env: "dev"}, {Branch: "main"},
	}}
	cases := map[string]struct {
		files   []string
		want    string
		wantMsg string
	}{
		"env を持つデプロイブランチのすべてなら deploy-env": {[]string{"r/deploy-admin.json", "r/deploy-security.json", "r/deploy-develop.json"}, setDeployEnv, ""},
		"1つのデプロイブランチなら deploy-env:<env>":   {[]string{"r/deploy-develop.json"}, "deploy-env:dev", ""},
		"同じ ruleset が2度名指しても1つ":            {[]string{"r/deploy-develop.json", "r/deploy-develop.json"}, "deploy-env:dev", ""},
		"線の ruleset なら gate":               {[]string{"r/lines.json"}, setGate, ""},
		"ほかの ruleset なら branches を置けない":    {[]string{"r/common.json"}, setNone, ""},
		"すべてでも1つでもなければ表せない":                {[]string{"r/deploy-admin.json", "r/deploy-develop.json"}, "", "を required とするデプロイブランチ [admin, develop] は、env を持つデプロイブランチのすべてでも1つでもなく、印の集合で表せません"},
		"env を持たないデプロイブランチは表せない":           {[]string{"r/deploy-main.json"}, "", "を required とする ruleset のブランチ main が、branches.json の env を持つデプロイブランチにありません"},
		"宣言に無いブランチは表せない":                   {[]string{"r/deploy-gone.json"}, "", "を required とする ruleset のブランチ gone が、branches.json の env を持つデプロイブランチにありません"},
		"線とデプロイブランチの ruleset が混ざれば揃えられない":  {[]string{"r/lines.json", "r/deploy-develop.json"}, "", "を、対象の集合が違う ruleset が required としています"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, msg := wantSet(c.files, three)
			assert.Equal(t, c.want, got)
			if c.wantMsg == "" {
				assert.Empty(t, msg)
				return
			}
			assert.Contains(t, msg, c.wantMsg)
		})
	}
}

func Test_deployBranchOf(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "develop", deployBranchOf("r/deploy-develop.json"))
	assert.Equal(t, "log-archive", deployBranchOf(".github/settings/rulesets/deploy-log-archive.json"))
}

func Test_deploySet(t *testing.T) {
	t.Parallel()

	for set, want := range map[string]bool{
		"deploy-env": true, "deploy-env:dev": true, "deploy-env:": false, "gate": false, "deploy": false, "": false,
	} {
		t.Run(set, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, deploySet(set))
		})
	}
}

func Test_canonicalSet(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		b    branchdecl.Branches
		set  string
		want string
	}{
		"env を持つデプロイブランチが1つなら、その env の集合は deploy-env と読む": {adminOnly, "deploy-env:admin", setDeployEnv},
		"1つでもほかの env の集合はそのまま":                            {adminOnly, "deploy-env:dev", "deploy-env:dev"},
		"2つ以上なら deploy-env:<env> はそのまま":                   {adminSecurity, "deploy-env:admin", "deploy-env:admin"},
		"deploy-env:<env> でない集合はそのまま":                     {adminOnly, setGate, setGate},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, canonicalSet(c.b)(c.set))
		})
	}
}

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

// sourceWorkflow は、出所の検査の job を1つ持つ workflow。
const sourceWorkflow = `on:
  pull_request:
jobs:
  deploy-source-check-dev:
    runs-on: x
    steps:
      - uses: actions/checkout@0000000000000000000000000000000000000000
        with:
          ref: ${{ github.event.pull_request.base.sha }}
      - name: Check the source of the deploy branch
        env:
          GH_TOKEN: ${{ github.token }}
          BASE_REF: ${{ github.base_ref }}
          BASE_SHA: ${{ github.event.pull_request.base.sha }}
          HEAD_SHA: ${{ github.event.pull_request.head.sha }}
          DEFAULT_BRANCH: ${{ github.event.repository.default_branch }}
        run: make deploy-source-check RUNNER_MODE=host
`

// editorconfig-checker-enable

func Test_sourceJobFindings(t *testing.T) {
	t.Parallel()

	ctx := []requiredchecks.Context{{Name: "deploy-source-check-dev", File: "r/deploy-develop.json"}}
	doc := func(t *testing.T, from, to string) wfDoc {
		t.Helper()
		src := sourceWorkflow
		if from != "" {
			require.Contains(t, src, from)
			src = strings.Replace(src, from, to, 1)
		}
		return parsed(t, "wf/deploy-gate-dev.yaml", src)
	}

	t.Run("base の commit で make deploy-source-check を無条件に走らせれば違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, messages(sourceJobFindings(ctx, []wfDoc{doc(t, "", "")})))
	})

	// skip された出所の検査は、出所を調べないまま required を満たす。
	for name, c := range map[string]struct{ from, to, want string }{
		"job に needs を置く":                    {"    runs-on: x\n", "    needs: other\n    runs-on: x\n", "に needs: を置けません"},
		"job に if を置く":                       {"    runs-on: x\n", "    if: ${{ github.base_ref == 'develop' }}\n    runs-on: x\n", "に if: を置けません"},
		"job に continue-on-error を置く":        {"    runs-on: x\n", "    continue-on-error: true\n    runs-on: x\n", "に continue-on-error: を置けません"},
		"判定の step に if を置く":                  {"      - name: Check the source of the deploy branch\n", "      - name: Check the source of the deploy branch\n        if: false\n", "の step に if: を置けません"},
		"判定の step に continue-on-error を置く":   {"      - name: Check the source of the deploy branch\n", "      - name: Check the source of the deploy branch\n        continue-on-error: true\n", "の step に continue-on-error: を置けません"},
		"判定の step に後続のコマンドを置く":               {"run: make deploy-source-check RUNNER_MODE=host", "run: make deploy-source-check RUNNER_MODE=host || true", "だけを走らせる step が 1 件必要です（実際: 0）"},
		"判定の step を2つ置く":                     {"      - name: Check the source of the deploy branch\n", "      - run: make deploy-source-check RUNNER_MODE=host\n      - name: Check the source of the deploy branch\n", "（実際: 2）"},
		"head の commit を checkout する":        {"ref: ${{ github.event.pull_request.base.sha }}", "ref: ${{ github.event.pull_request.head.sha }}", "の actions/checkout を、if: も continue-on-error: も持たずにちょうど1つ置きます"},
		"checkout に ref が無い":                 {"        with:\n          ref: ${{ github.event.pull_request.base.sha }}\n", "", "の actions/checkout を、if: も continue-on-error: も持たずにちょうど1つ置きます"},
		"判定の前に head の commit を checkout し直す": {"      - name: Check the source of the deploy branch\n", "      - uses: actions/checkout@0000000000000000000000000000000000000000\n        with:\n          ref: ${{ github.event.pull_request.head.sha }}\n      - name: Check the source of the deploy branch\n", "（実際の checkout: 2）"},
		"base の checkout に if を置く":           {"        with:\n          ref: ${{ github.event.pull_request.base.sha }}\n", "        if: false\n        with:\n          ref: ${{ github.event.pull_request.base.sha }}\n", "の actions/checkout を、if: も continue-on-error: も持たずにちょうど1つ置きます"},
		"BASE_REF に別の値を渡す":                   {"BASE_REF: ${{ github.base_ref }}", "BASE_REF: main", "の step の env は、BASE_REF: ${{ github.base_ref }}"},
		"env から HEAD_SHA を外す":                {"          HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n", "", "の step の env は"},
		"env に名前を足す":                         {"          DEFAULT_BRANCH: ${{ github.event.repository.default_branch }}\n", "          DEFAULT_BRANCH: ${{ github.event.repository.default_branch }}\n          MAKEFLAGS: -i\n", "の step の env は"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, messages(sourceJobFindings(ctx, []wfDoc{doc(t, c.from, c.to)})), c.want)
		})
	}

	t.Run("base の checkout を判定の step の後に置けば違反", func(t *testing.T) {
		t.Parallel()
		co := "      - uses: actions/checkout@0000000000000000000000000000000000000000\n        with:\n          ref: ${{ github.event.pull_request.base.sha }}\n"
		src := strings.Replace(sourceWorkflow, co, "", 1) + co
		assert.Contains(t, messages(sourceJobFindings(ctx, []wfDoc{parsed(t, "wf/x.yaml", src)})), "判定の step より前に")
	})

	// job や workflow から継承した env（MAKEFLAGS=-n など）は、step の env が正しくても make を走らせずに成功させうる。
	for name, c := range map[string]struct{ from, to, want string }{
		"job に env を置く":               {"    runs-on: x\n", "    env:\n      MAKEFLAGS: -n\n    runs-on: x\n", "に env: を置けません"},
		"job に defaults を置く":          {"    runs-on: x\n", "    defaults:\n      run:\n        working-directory: x\n    runs-on: x\n", "に defaults: を置けません"},
		"job に container を置く":         {"    runs-on: x\n", "    container: alpine\n    runs-on: x\n", "に container: を置けません"},
		"workflow の最上位に env を置く":      {"jobs:\n", "env:\n  MAKEFLAGS: -n\njobs:\n", "の workflow の最上位に env: を置けません"},
		"workflow の最上位に defaults を置く": {"jobs:\n", "defaults:\n  run:\n    working-directory: x\njobs:\n", "の workflow の最上位に defaults: を置けません"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, messages(sourceJobFindings(ctx, []wfDoc{doc(t, c.from, c.to)})), c.want)
		})
	}

	t.Run("steps が無ければ違反", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/x.yaml", "on:\n  pull_request:\njobs:\n  deploy-source-check-dev:\n    runs-on: x\n")
		assert.Contains(t, messages(sourceJobFindings(ctx, []wfDoc{d})), "に steps がありません")
	})

	t.Run("ほかの宛先の出所の検査の context も同じ形を求める", func(t *testing.T) {
		t.Parallel()
		d := doc(t, "  deploy-source-check-dev:\n    runs-on: x\n", "  deploy-source-check-prd:\n    needs: other\n    runs-on: x\n")
		got := messages(sourceJobFindings([]requiredchecks.Context{{Name: "deploy-source-check-prd", File: "r/deploy-production.json"}}, []wfDoc{d}))
		assert.Contains(t, got, "出所の検査の job `deploy-source-check-prd` に needs: を置けません")
	})

	t.Run("required でない名前の job と、出所の検査でない required は対象にしない", func(t *testing.T) {
		t.Parallel()
		d := doc(t, "    steps:\n", "    needs: other\n    steps:\n")
		assert.Empty(t, sourceJobFindings([]requiredchecks.Context{{Name: "deploy-source-check-prd", File: "r/deploy-production.json"}, {Name: "line-gate", File: "r/deploy-develop.json"}}, []wfDoc{d}))
	})

	// 宛先を区別しない共通の名前は出所の検査の context ではない。ruleset に戻されたときは、報告元の数の検査と
	// repo-settings-check の生成との差が落とす。
	t.Run("接頭辞の無い deploy-source-check は出所の検査として照らさない", func(t *testing.T) {
		t.Parallel()
		d := doc(t, "  deploy-source-check-dev:\n    runs-on: x\n", "  deploy-source-check:\n    needs: other\n    runs-on: x\n")
		assert.Empty(t, sourceJobFindings([]requiredchecks.Context{{Name: "deploy-source-check", File: "r/deploy-develop.json"}}, []wfDoc{d}))
	})
}

func Test_planEntries(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		steps string
		want  []string
	}{
		"入口をそのまま起動する行を返す":                   {"      - run: make ci-plan-dev-identity RUNNER_MODE=host\n", []string{"plan-dev-identity"}},
		"RUNNER_MODE=host を前に置く入口も返す":       {"      - run: make RUNNER_MODE=host ci-plan-dev-workload\n", []string{"plan-dev-workload"}},
		"RUNNER_MODE=host を前後に置く入口も返す":      {"      - run: make RUNNER_MODE=host ci-plan-dev-workload RUNNER_MODE=host\n", []string{"plan-dev-workload"}},
		"RUNNER_MODE=host の無い入口は返さない":       {"      - run: make ci-plan-dev-workload\n", nil},
		"複数行の run: の中の行は返さない":               {"      - run: |\n          set -e\n          make ci-plan-dev-workload RUNNER_MODE=host\n", nil},
		"if: を持つ step は返さない":                {"      - run: make ci-plan-dev-identity RUNNER_MODE=host\n        if: false\n", nil},
		"continue-on-error: を持つ step は返さない": {"      - run: make ci-plan-dev-identity RUNNER_MODE=host\n        continue-on-error: true\n", nil},
		"表示の引数の入口は返さない":                     {"      - run: echo make ci-plan-dev-identity RUNNER_MODE=host\n", nil},
		"後続のコマンドを持つ行は返さない":                  {"      - run: make ci-plan-dev-identity RUNNER_MODE=host || true\n", nil},
		"RUNNER_MODE が違えば返さない":              {"      - run: make ci-plan-dev-identity RUNNER_MODE=container\n", nil},
		"apply の入口は返さない":                    {"      - run: make ci-apply-dev-identity RUNNER_MODE=host\n", nil},
		"name: の入口は返さない":                    {"      - name: make ci-plan-dev-identity RUNNER_MODE=host\n        run: echo\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			j := parsed(t, "x.yaml", "on:\n  push:\njobs:\n  a:\n    runs-on: x\n    steps:\n"+c.steps).jobs[0]
			assert.Equal(t, c.want, planEntries(j))
		})
	}

	t.Run("steps の無い job は何も返さない", func(t *testing.T) {
		t.Parallel()
		j := parsed(t, "x.yaml", "on:\n  push:\njobs:\n  a:\n    uses: ./.github/workflows/x.yaml\n").jobs[0]
		assert.Empty(t, planEntries(j))
	})
}

func Test_sourceEnvFindings(t *testing.T) {
	t.Parallel()

	step := func(t *testing.T, env string) *yaml.Node {
		t.Helper()
		var n yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(env+"run: make deploy-source-check RUNNER_MODE=host\n"), &n))
		return n.Content[0]
	}
	const full = "env:\n  GH_TOKEN: ${{ github.token }}\n  BASE_REF: ${{ github.base_ref }}\n  BASE_SHA: ${{ github.event.pull_request.base.sha }}\n  HEAD_SHA: ${{ github.event.pull_request.head.sha }}\n  DEFAULT_BRANCH: ${{ github.event.repository.default_branch }}\n"

	t.Run("Pull Request の4つの値と token だけなら違反0件", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, sourceEnvFindings("x.yaml", "deploy-source-check-dev", step(t, full)))
	})

	// BASE_REF がデプロイブランチでなければ、出所の検査は「対象外」として調べずに成功する。
	for name, env := range map[string]string{
		"env が無い":                 "",
		"BASE_REF の値が違う":          strings.Replace(full, "${{ github.base_ref }}", "develop", 1),
		"DEFAULT_BRANCH が無い":      strings.Replace(full, "  DEFAULT_BRANCH: ${{ github.event.repository.default_branch }}\n", "", 1),
		"GH_TOKEN が無い":            strings.Replace(full, "  GH_TOKEN: ${{ github.token }}\n", "", 1),
		"名前を足す":                   full + "  MAKEFLAGS: -i\n",
		"引用した BASE_REF の末尾に空白を置く": strings.Replace(full, "BASE_REF: ${{ github.base_ref }}", `BASE_REF: "${{ github.base_ref }} "`, 1),
		"env が mapping でない":       "env: x\n",
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			got := sourceEnvFindings("x.yaml", "deploy-source-check-dev", step(t, env))
			require.Len(t, got, 1)
			assert.Contains(t, got[0].Message, "出所の検査の job `deploy-source-check-dev` の `make deploy-source-check RUNNER_MODE=host` の step の env は、BASE_REF: ${{ github.base_ref }}、")
		})
	}
}

func Test_oneDeployBranch(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		files []string
		want  bool
	}{
		"デプロイブランチの ruleset 1つなら真":    {[]string{"r/deploy-develop.json"}, true},
		"同じ ruleset が2度名指しても真":       {[]string{"r/deploy-develop.json", "r/deploy-develop.json"}, true},
		"デプロイブランチの ruleset 2つなら偽":    {[]string{"r/deploy-develop.json", "r/deploy-admin.json"}, false},
		"線の ruleset なら偽":             {[]string{"r/lines.json"}, false},
		"線とデプロイブランチの ruleset が混ざれば偽": {[]string{"r/lines.json", "r/deploy-develop.json"}, false},
		"ruleset が無ければ偽":             {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, oneDeployBranch(c.files))
		})
	}
}

func Test_jobName(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		job  string
		want string
	}{
		"name: の値を返す":       {"    name: deploy-source-check-dev\n    runs-on: x\n", "deploy-source-check-dev"},
		"name: が無ければ空":      {"    runs-on: x\n", ""},
		"name: がスカラーでなければ空": {"    name: [a]\n    runs-on: x\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			j := parsed(t, "x.yaml", "on:\n  push:\njobs:\n  a:\n"+c.job).jobs[0]
			assert.Equal(t, c.want, jobName(j))
		})
	}
}

func Test_notifyFailureFindings(t *testing.T) {
	t.Parallel()

	job := func(t *testing.T, body string) wfJob {
		t.Helper()
		d := parsed(t, "wf/s.yaml", "on:\n  schedule:\njobs:\n  notify-failure:\n"+body)
		require.Len(t, d.jobs, 1)
		return d.jobs[0]
	}
	const okIf = "    if: ${{ always() && github.event_name == 'schedule' && (contains(needs.*.result, 'failure') || contains(needs.*.result, 'cancelled')) }}\n"
	const okUses = "    uses: ./.github/workflows/notify.yaml\n    with:\n      failed-job: s\n"

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("すべての call-* を待ち、定期の失敗と取り消しを拾えば違反0件", func(t *testing.T) {
			t.Parallel()
			got := notifyFailureFindings("wf/s.yaml", job(t, "    needs: [call-a, call-b]\n"+okIf+okUses), []string{"call-a", "call-b"})
			assert.Empty(t, got, messages(got))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			body string
			want string
		}{
			"needs から call-* が漏れれば違反":     {body: "    needs: [call-a]\n" + okIf + okUses, want: "needs: に `call-b` がありません"},
			"needs が無ければ違反":               {body: okIf + okUses, want: "に needs: がありません"},
			"needs に余分な job があれば違反":       {body: "    needs: [call-a, call-b, other]\n" + okIf + okUses, want: "ちょうど 2 件にします（実際: 3 件）"},
			"if: が無ければ違反":                 {body: "    needs: [call-a, call-b]\n" + okUses, want: "に if: がありません"},
			"if: が定期の起動に限らなければ違反":         {body: "    needs: [call-a, call-b]\n    if: ${{ failure() }}\n" + okUses, want: "の if: は"},
			"uses: が notify.yaml でなければ違反": {body: "    needs: [call-a, call-b]\n" + okIf + "    uses: ./.github/workflows/other.yaml\n    with:\n      failed-job: s\n", want: "の uses: は `./.github/workflows/notify.yaml` にします"},
			"with: が無ければ違反":               {body: "    needs: [call-a, call-b]\n" + okIf + "    uses: ./.github/workflows/notify.yaml\n", want: "に with: がありません"},
			"failed-job が空なら違反":           {body: "    needs: [call-a, call-b]\n" + okIf + "    uses: ./.github/workflows/notify.yaml\n    with:\n      failed-job: ''\n", want: "空でない文字列のリテラル"},
			"failed-job が式なら違反":           {body: "    needs: [call-a, call-b]\n" + okIf + "    uses: ./.github/workflows/notify.yaml\n    with:\n      failed-job: ${{ '' }}\n", want: "空でない文字列のリテラル"},
			"failed-job が null なら違反":      {body: "    needs: [call-a, call-b]\n" + okIf + "    uses: ./.github/workflows/notify.yaml\n    with:\n      failed-job: null\n", want: "空でない文字列のリテラル"},
			"detected を同時に渡せば違反":          {body: "    needs: [call-a, call-b]\n" + okIf + okUses + "      detected: x\n", want: "`detected` を渡せません"},
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got := notifyFailureFindings("wf/s.yaml", job(t, tt.body), []string{"call-a", "call-b"})
				require.NotEmpty(t, got)
				assert.Contains(t, messages(got), tt.want)
			})
		}
	})
}

func Test_scheduledTriggerFindings(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("schedule と workflow_dispatch だけなら違反0件", func(t *testing.T) {
			t.Parallel()
			got := scheduledTriggerFindings(parsed(t, "wf/scheduled-verify.yaml", scheduledVerifySrc))
			assert.Empty(t, got, messages(got))
		})

		for name, cron := range map[string]string{"二重引用符": `"7 3 * * *"`, "引用符なし": `7 3 * * *`} {
			t.Run("cron が"+name+"でも違反0件", func(t *testing.T) {
				t.Parallel()
				got := scheduledTriggerFindings(parsed(t, "wf/scheduled-verify.yaml", strings.Replace(scheduledVerifySrc, "'7 3 * * *'", cron, 1)))
				assert.Empty(t, got, messages(got))
			})
		}

		t.Run("境界の 59 23 * * * は違反0件", func(t *testing.T) {
			t.Parallel()
			got := scheduledTriggerFindings(parsed(t, "wf/scheduled-verify.yaml", strings.Replace(scheduledVerifySrc, "7 3 * * *", "59 23 * * *", 1)))
			assert.Empty(t, got, messages(got))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("schedule が無ければ違反", func(t *testing.T) {
			t.Parallel()
			got := scheduledTriggerFindings(parsed(t, "wf/scheduled-verify.yaml", "on:\n  workflow_dispatch:\njobs:\n  a:\n    runs-on: x\n    permissions:\n      contents: read\n"))
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, "schedule トリガーがありません")
		})

		t.Run("cron が1日1回でなければ違反", func(t *testing.T) {
			t.Parallel()
			got := scheduledTriggerFindings(parsed(t, "wf/scheduled-verify.yaml", strings.Replace(scheduledVerifySrc, "'7 3 * * *'", "'7 3 1 1 *'", 1)))
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, "1日1回の cron")
		})

		t.Run("分か時が範囲の外なら違反", func(t *testing.T) {
			t.Parallel()
			for _, cron := range []string{"60 3 * * *", "7 24 * * *"} {
				got := scheduledTriggerFindings(parsed(t, "wf/scheduled-verify.yaml", strings.Replace(scheduledVerifySrc, "7 3 * * *", cron, 1)))
				require.Len(t, got, 1, cron+": "+messages(got))
				assert.Contains(t, got[0].Message, "1日1回の cron")
			}
		})

		for name, schedule := range map[string]string{
			"schedule がマッピングなら違反":           "  schedule:\n    cron: '7 3 * * *'\n",
			"schedule が空の列なら違反":             "  schedule: []\n",
			"schedule の要素が cron 以外の鍵を持てば違反": "  schedule:\n    - cron: '7 3 * * *'\n      timezone: Asia/Tokyo\n",
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				src := strings.Replace(scheduledVerifySrc, "  schedule:\n    - cron: '7 3 * * *'\n", schedule, 1)
				got := scheduledTriggerFindings(parsed(t, "wf/scheduled-verify.yaml", src))
				require.Len(t, got, 1, messages(got))
				assert.Contains(t, got[0].Message, "1日1回の cron")
			})
		}

		t.Run("cron が2つなら違反", func(t *testing.T) {
			t.Parallel()
			got := scheduledTriggerFindings(parsed(t, "wf/scheduled-verify.yaml", strings.Replace(scheduledVerifySrc, "    - cron: '7 3 * * *'\n", "    - cron: '7 3 * * *'\n    - cron: '7 15 * * *'\n", 1)))
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, "ちょうど1つ")
		})

		t.Run("workflow_dispatch が無ければ違反", func(t *testing.T) {
			t.Parallel()
			got := scheduledTriggerFindings(parsed(t, "wf/scheduled-verify.yaml", strings.Replace(scheduledVerifySrc, "  workflow_dispatch:\n", "", 1)))
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, "workflow_dispatch トリガーがありません")
		})

		t.Run("pull_request でも起動すれば違反", func(t *testing.T) {
			t.Parallel()
			got := scheduledTriggerFindings(parsed(t, "wf/scheduled-verify.yaml", strings.Replace(scheduledVerifySrc, "on:\n", "on:\n  pull_request:\n", 1)))
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, "ほかのイベント（pull_request）")
		})
	})
}

func Test_dailySchedule(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		src  string
		want bool
	}{
		"1日1回の cron がちょうど1つなら真": {src: "- cron: '7 3 * * *'\n", want: true},
		"境界の 0 0 と 59 23 は真":    {src: "- cron: '59 23 * * *'\n", want: true},
		"引用符なしでも真":              {src: "- cron: 0 0 * * *\n", want: true},
		"日を指定した cron は偽":        {src: "- cron: '7 3 1 * *'\n", want: false},
		"分が範囲の外なら偽":             {src: "- cron: '60 3 * * *'\n", want: false},
		"時が範囲の外なら偽":             {src: "- cron: '7 24 * * *'\n", want: false},
		"cron が2つなら偽":           {src: "- cron: '7 3 * * *'\n- cron: '7 15 * * *'\n", want: false},
		"空の列なら偽":                {src: "[]\n", want: false},
		"マッピングなら偽":              {src: "cron: '7 3 * * *'\n", want: false},
		"要素が cron 以外の鍵も持てば偽":    {src: "- cron: '7 3 * * *'\n  timezone: x\n", want: false},
		"要素の鍵が cron でなければ偽":     {src: "- at: '7 3 * * *'\n", want: false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, dailySchedule(yamlNode(t, tt.src)))
		})
	}

	t.Run("値が無ければ偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, dailySchedule(nil))
	})
}

func Test_callerJobFindings(t *testing.T) {
	t.Parallel()

	job := func(t *testing.T, uses string) wfJob {
		t.Helper()
		return parsed(t, "w.yaml", "on:\n  workflow_call:\njobs:\n  call-a:\n    uses: "+uses+"\n").jobs[0]
	}
	c := declCheck("a", "a.yaml", checksdecl.ScopeTree, true)
	called := map[string]wfDoc{"a.yaml": parsed(t, "a.yaml", "on:\n  workflow_call:\njobs: {}\n")}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("形の検査が無ければ、宣言の workflow を名指す uses: だけを見る", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, callerJobFindings(gateSpec{}, "w.yaml", job(t, "./.github/workflows/a.yaml"), c, called))
		})

		t.Run("形の検査を差し替えたら、それと呼ばれる側の検査を使う", func(t *testing.T) {
			t.Parallel()
			var calls []string
			s := gateSpec{
				callerShape: func(string, wfJob) []lintreport.Finding { calls = append(calls, "caller"); return nil },
				calledShape: func(d wfDoc) []lintreport.Finding { calls = append(calls, "called:"+d.file); return nil },
			}
			assert.Empty(t, callerJobFindings(s, "w.yaml", job(t, "./.github/workflows/a.yaml"), c, called))
			assert.Equal(t, []string{"caller", "called:a.yaml"}, calls)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("呼ばれる workflow が無ければ呼ばれる側の検査を呼ばない", func(t *testing.T) {
			t.Parallel()
			called := false
			s := gateSpec{calledShape: func(wfDoc) []lintreport.Finding { called = true; return nil }}
			assert.Empty(t, callerJobFindings(s, "w.yaml", job(t, "./.github/workflows/a.yaml"), c, map[string]wfDoc{}))
			assert.False(t, called)
		})

		t.Run("uses: が宣言の workflow でなければ落とす", func(t *testing.T) {
			t.Parallel()
			got := callerJobFindings(gateSpec{}, "w.yaml", job(t, "./.github/workflows/b.yaml"), c, called)
			assert.Contains(t, messages(got), "job `call-a` の uses: は `./.github/workflows/a.yaml` にします")
		})

		t.Run("差し替えた形の検査の指摘を返す", func(t *testing.T) {
			t.Parallel()
			s := gateSpec{callerShape: func(f string, j wfJob) []lintreport.Finding {
				return []lintreport.Finding{{File: f, Line: j.line, Message: "形が違います"}}
			}}
			got := callerJobFindings(s, "w.yaml", job(t, "./.github/workflows/a.yaml"), c, called)
			assert.Equal(t, "形が違います", messages(got))
		})
	})
}

func Test_envOfLines(t *testing.T) {
	t.Parallel()

	t.Run("名前と値の行を名前から値へ読み、値の中の区切りは値に残す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, map[string]string{"A": "${{ x }}", "B": "c: d"}, envOfLines([]string{"A: ${{ x }}", "B: c: d"}))
	})
	t.Run("行が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, envOfLines(nil))
	})
}

func Test_classifyGateJobs(t *testing.T) {
	t.Parallel()

	src := "on:\n  workflow_call:\njobs:\n  settle:\n    runs-on: x\n  gate:\n    runs-on: x\n  notify-failure:\n    runs-on: x\n  setup:\n    runs-on: x\n  call-a:\n    uses: ./a.yaml\n  other:\n    runs-on: x\n"
	ids := func(js []wfJob) []string {
		out := []string{}
		for _, j := range js {
			out = append(out, j.id)
		}
		return out
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("判定の job を持つ形では待ち・判定・call-* に分け、ほかの job は数えない", func(t *testing.T) {
			t.Parallel()
			g := classifyGateJobs(gateSpec{job: "gate", wait: "settle"}, parsed(t, "w.yaml", src))
			assert.Equal(t, []string{"settle"}, ids(g.waits))
			assert.Equal(t, []string{"gate"}, ids(g.judges))
			assert.Equal(t, []string{"call-a"}, ids(g.callers))
			assert.Empty(t, ids(g.notifies))
			assert.Empty(t, ids(g.setups))
		})

		t.Run("定期の形では通知を分け、判定の job を数えない", func(t *testing.T) {
			t.Parallel()
			g := classifyGateJobs(gateSpec{job: "gate", scheduled: true}, parsed(t, "w.yaml", src))
			assert.Equal(t, []string{"notify-failure"}, ids(g.notifies))
			assert.Empty(t, ids(g.judges))
			assert.Empty(t, ids(g.waits))
		})

		t.Run("取り除きの job を持つ形では、その job を分ける", func(t *testing.T) {
			t.Parallel()
			g := classifyGateJobs(gateSpec{setup: "setup"}, parsed(t, "w.yaml", src))
			assert.Equal(t, []string{"setup"}, ids(g.setups))
			assert.Equal(t, []string{"call-a"}, ids(g.callers))
		})
	})
}

func Test_callerSetFindings(t *testing.T) {
	t.Parallel()

	doc := func(t *testing.T, jobs string) (wfDoc, []wfJob) {
		t.Helper()
		d := parsed(t, "w.yaml", "on:\n  workflow_call:\njobs:\n"+jobs)
		return d, classifyGateJobs(gateSpec{}, d).callers
	}
	s := gateSpec{checks: []checksdecl.Check{declCheck("a", "a.yaml", checksdecl.ScopeTree, true)}}
	called := map[string]wfDoc{"a.yaml": parsed(t, "a.yaml", "on:\n  workflow_call:\njobs: {}\n")}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言の検査をちょうど呼べば指摘なしで job の id の並びを返す", func(t *testing.T) {
			t.Parallel()
			d, callers := doc(t, "  call-a:\n    uses: ./.github/workflows/a.yaml\n")
			got, ids := callerSetFindings(s, d, "checks.json", called, callers)
			assert.Empty(t, got)
			assert.Equal(t, []string{"call-a"}, ids)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言に無い検査を呼べば落とし、件数の食い違いも挙げる", func(t *testing.T) {
			t.Parallel()
			d, callers := doc(t, "  call-a:\n    uses: ./.github/workflows/a.yaml\n  call-b:\n    uses: ./.github/workflows/b.yaml\n")
			got, _ := callerSetFindings(s, d, "checks.json", called, callers)
			assert.Contains(t, messages(got), "job `call-b` は checks.json に無い検査を呼んでいます")
			assert.Contains(t, messages(got), "call-* の job は 2 件、checks.json の検査は 1 件です")
		})

		t.Run("宣言の検査を呼ぶ job が無ければ落とす", func(t *testing.T) {
			t.Parallel()
			d, callers := doc(t, "  other:\n    runs-on: x\n")
			got, _ := callerSetFindings(s, d, "checks.json", called, callers)
			assert.Contains(t, messages(got), "checks.json の検査 `a` を呼ぶ job `call-a` がありません")
		})
	})
}

func Test_fixedJobFindings(t *testing.T) {
	t.Parallel()

	d := parsed(t, "w.yaml", "on:\n  workflow_call:\njobs: {}\n")

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("取り除きの job がちょうど1つなら、判定の job を求めない", func(t *testing.T) {
			t.Parallel()
			g := gateJobs{setups: []wfJob{{id: "setup"}}}
			assert.Empty(t, fixedJobFindings(gateSpec{setup: "setup", job: "gate"}, d, g, nil))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, c := range []struct {
			name string
			s    gateSpec
			g    gateJobs
			want string
		}{
			{"取り除きの job が無ければ落とす", gateSpec{setup: "setup"}, gateJobs{}, "job `setup` は 1 件必要です（実際: 0）"},
			{"通知の job が2つなら落とす", gateSpec{scheduled: true}, gateJobs{notifies: []wfJob{{id: "n"}, {id: "n"}}}, "job `notify-failure` は 1 件必要です（実際: 2）"},
			{"判定の job が無ければ落とす", gateSpec{job: "gate"}, gateJobs{}, "job `gate` は 1 件必要です（実際: 0）"},
			{"待ちの job が無ければ落とす", gateSpec{job: "gate", wait: "settle"}, gateJobs{}, "job `settle` は 1 件必要です（実際: 0）"},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				assert.Contains(t, messages(fixedJobFindings(c.s, d, c.g, nil)), c.want)
			})
		}
	})
}

func Test_groupContexts(t *testing.T) {
	t.Parallel()

	t.Run("名前を最初に現れた順に返し、最初の context と宣言のファイルの一覧を添える", func(t *testing.T) {
		t.Parallel()
		order, first, files := groupContexts([]requiredchecks.Context{{Name: "a", File: "f1"}, {Name: "b", File: "f1"}, {Name: "a", File: "f2"}})
		assert.Equal(t, []string{"a", "b"}, order)
		assert.Equal(t, requiredchecks.Context{Name: "a", File: "f1"}, first["a"])
		assert.Equal(t, []string{"f1", "f2"}, files["a"])
		assert.Equal(t, []string{"f1"}, files["b"])
	})

	t.Run("context が無ければ名前も無い", func(t *testing.T) {
		t.Parallel()
		order, first, files := groupContexts(nil)
		assert.Empty(t, order)
		assert.Empty(t, first)
		assert.Empty(t, files)
	})
}

func Test_directReporterFindings(t *testing.T) {
	t.Parallel()

	src := "on:\n  pull_request:\njobs:\n  x:\n    runs-on: u\n"
	docs := func(t *testing.T) []wfDoc {
		t.Helper()
		return []wfDoc{parsed(t, "wf/a.yaml", src), parsed(t, "wf/b.yaml", src), parsed(t, "wf/line-verify.yaml", src)}
	}

	t.Run("名前の job を数え、deploy-env の集合なら workflow ごとに1度 types を課す（線の検証を除く）", func(t *testing.T) {
		t.Parallel()
		typed := map[string]bool{}
		got, n := directReporterFindings("x", setDeployEnv, false, docs(t), branchdecl.Branches{}, typed)
		assert.Equal(t, 3, n)
		require.Len(t, got, 2, messages(got))
		assert.Equal(t, "wf/a.yaml", got[0].File)
		assert.Equal(t, "wf/b.yaml", got[1].File)
		assert.Contains(t, got[0].Message, "の Pull Request のトリガーの types は")
		assert.Equal(t, map[string]bool{"wf/a.yaml": true, "wf/b.yaml": true}, typed)

		again, _ := directReporterFindings("x", setDeployEnv, false, docs(t), branchdecl.Branches{}, typed)
		assert.Empty(t, again)
	})

	t.Run("deploy-env の集合でなければ types を課さない", func(t *testing.T) {
		t.Parallel()
		got, n := directReporterFindings("x", setGate, false, docs(t), branchdecl.Branches{}, map[string]bool{})
		assert.Equal(t, 3, n)
		assert.Empty(t, got)
	})

	t.Run("名前の job が無ければ0件", func(t *testing.T) {
		t.Parallel()
		got, n := directReporterFindings("y", setDeployEnv, false, docs(t), branchdecl.Branches{}, map[string]bool{})
		assert.Equal(t, 0, n)
		assert.Empty(t, got)
	})
}

func Test_directShapeFindings(t *testing.T) {
	t.Parallel()

	t.Run("uses・workflow_call・name を、この順に報せる", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/a.yaml", "on:\n  workflow_call:\njobs:\n  x:\n    name: X\n    uses: ./a.yaml\n")
		add, got := recordAdd()
		directShapeFindings(d, d.jobs[0], add)
		require.Len(t, *got, 3)
		assert.Contains(t, (*got)[0], "reusable workflow を呼んでいます")
		assert.Contains(t, (*got)[1], "workflow_call を持っています")
		assert.Contains(t, (*got)[2], "name: を置かないでください")
	})

	t.Run("どれも無ければ違反なし", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/a.yaml", "on:\n  pull_request:\njobs:\n  x:\n    runs-on: u\n")
		add, got := recordAdd()
		directShapeFindings(d, d.jobs[0], add)
		assert.Empty(t, *got)
	})
}

func Test_prOnlyFindings(t *testing.T) {
	t.Parallel()

	t.Run("pull_request でないイベントをそれぞれ報せる", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/a.yaml", "on:\n  pull_request:\n  push:\n  workflow_dispatch:\njobs:\n  x:\n    runs-on: u\n")
		add, got := recordAdd()
		prOnlyFindings(d, add)
		require.Len(t, *got, 2)
		assert.Contains(t, (*got)[0], "push でも起動します")
		assert.Contains(t, (*got)[1], "workflow_dispatch でも起動します")
	})

	t.Run("pull_request だけなら違反なし", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/a.yaml", "on:\n  pull_request:\njobs:\n  x:\n    runs-on: u\n")
		add, got := recordAdd()
		prOnlyFindings(d, add)
		assert.Empty(t, *got)
	})
}

func Test_directPRFindings(t *testing.T) {
	t.Parallel()

	identity := func(s string) string { return s }
	check := func(t *testing.T, pr, set string, single bool) []string {
		t.Helper()
		d := parsed(t, "wf/a.yaml", "on:\n  pull_request:"+pr+"jobs:\n  x:\n    runs-on: u\n")
		e, ok := d.event("pull_request")
		require.True(t, ok)
		add, got := recordAdd()
		directPRFindings(set, single, d, e, identity, add)
		return *got
	}

	t.Run("値が空なら、宛先1つのときだけ branches の欠けを報せる", func(t *testing.T) {
		t.Parallel()
		got := check(t, "\n", setGate, true)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "branches がありません。印 `# branch-set: gate`")
		assert.Empty(t, check(t, "\n", setGate, false))
	})

	t.Run("値がマッピングでなければ読めないと報せる", func(t *testing.T) {
		t.Parallel()
		got := check(t, " [a]\n", setGate, false)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "pull_request の値を読めません")
	})

	t.Run("paths 系と branches-ignore をそれぞれ報せる", func(t *testing.T) {
		t.Parallel()
		got := check(t, "\n    paths: [a]\n    paths-ignore: [b]\n    branches-ignore: [c]\n", setGate, false)
		require.Len(t, got, 3)
		for i, key := range []string{"paths", "paths-ignore", "branches-ignore"} {
			assert.Contains(t, got[i], "`"+key+"` が残っています")
		}
	})

	t.Run("branches の無いマッピングは、宛先1つのときだけ違反", func(t *testing.T) {
		t.Parallel()
		got := check(t, "\n    types: [opened]\n", setGate, true)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "branches がありません")
		assert.Empty(t, check(t, "\n    types: [opened]\n", setGate, false))
	})

	t.Run("branches の印を検査し、印が合えば違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, check(t, "\n    branches: # branch-set: gate\n      - main\n", setGate, true))
		got := check(t, "\n    branches:\n      - main\n", setGate, true)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "生成した一覧ではありません")
	})
}

func Test_branchMarkerFindings(t *testing.T) {
	t.Parallel()

	branchesKey := func(t *testing.T, line string) (wfDoc, *yaml.Node) {
		t.Helper()
		d := parsed(t, "wf/a.yaml", "on:\n  pull_request:\n    branches:"+line+"\n      - main\njobs:\n  x:\n    runs-on: u\n")
		e, ok := d.event("pull_request")
		require.True(t, ok)
		k, _ := lookup(e.value, "branches")
		require.NotNil(t, k)
		return d, k
	}
	run := func(t *testing.T, line, set string, canon func(string) string) []string {
		t.Helper()
		d, k := branchesKey(t, line)
		add, got := recordAdd()
		branchMarkerFindings(set, d, k, canon, add)
		return *got
	}
	identity := func(s string) string { return s }

	for name, c := range map[string]struct{ line, set, want string }{
		"印が無い":           {line: "", set: setGate, want: "生成した一覧ではありません"},
		"branches を置けない": {line: " # branch-set: gate", set: setNone, want: "印の集合で表せません"},
		"印の集合が違う":        {line: " # branch-set: other", set: setGate, want: "印は `# branch-set: gate` にします（実際: other）"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			got := run(t, c.line, c.set, identity)
			require.Len(t, got, 1)
			assert.Contains(t, got[0], c.want)
		})
	}

	t.Run("集合を問わないか、正規の名前が合えば違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, run(t, " # branch-set: other", setAny, identity))
		assert.Empty(t, run(t, " # branch-set: alias", setGate, func(string) string { return setGate }))
	})

	t.Run("キーの行が本文の外なら印が無いとみなす", func(t *testing.T) {
		t.Parallel()
		d, _ := branchesKey(t, " # branch-set: gate")
		add, got := recordAdd()
		branchMarkerFindings(setGate, d, &yaml.Node{Line: len(d.lines) + 1}, identity, add)
		require.Len(t, *got, 1)
		assert.Contains(t, (*got)[0], "生成した一覧ではありません")
	})
}

func Test_notifyNeedsFindings(t *testing.T) {
	t.Parallel()

	want := []string{"call-a", "call-b"}
	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"needs が無い":   {src: "uses: x\n", want: []string{"needs: がありません"}},
		"needs を読めない": {src: "needs: {a: b}\n", want: []string{"needs: を読めません"}},
		"needs が欠ける":  {src: "needs: [call-a]\n", want: []string{"`call-b` がありません", "ちょうど 2 件にします（実際: 1 件）"}},
		"needs が重なる":  {src: "needs: [call-a, call-b, call-a]\n", want: []string{"ちょうど 2 件にします（実際: 3 件）"}},
	} {
		t.Run(name+"と違反", func(t *testing.T) {
			t.Parallel()
			add, got := recordAdd()
			notifyNeedsFindings(jobNode(t, c.src), want, add)
			require.Len(t, *got, len(c.want), *got)
			for i, w := range c.want {
				assert.Contains(t, (*got)[i], w)
			}
		})
	}

	t.Run("すべての call-* をちょうど待てば違反なし", func(t *testing.T) {
		t.Parallel()
		add, got := recordAdd()
		notifyNeedsFindings(jobNode(t, "needs: [call-b, call-a]\n"), want, add)
		assert.Empty(t, *got)
	})
}

func Test_notifyWithFindings(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ src, want string }{
		"with が無い":           {src: "uses: x\n", want: "with: がありません"},
		"failed-job が式":      {src: "with:\n  failed-job: ${{ x }}\n", want: "空でない文字列のリテラルで渡します"},
		"failed-job が文字列でない": {src: "with:\n  failed-job: 1\n", want: "空でない文字列のリテラルで渡します"},
		"failed-job が無い":     {src: "with:\n  other: x\n", want: "空でない文字列のリテラルで渡します"},
		"成功のモードの入力を渡す":       {src: "with:\n  failed-job: x\n  succeeded-job: y\n", want: "`succeeded-job` を渡せません"},
		"検出のモードの入力を渡す":       {src: "with:\n  failed-job: x\n  detected: y\n", want: "`detected` を渡せません"},
	} {
		t.Run(name+"と違反", func(t *testing.T) {
			t.Parallel()
			add, got := recordAdd()
			notifyWithFindings(jobNode(t, c.src), add)
			require.Len(t, *got, 1, *got)
			assert.Contains(t, (*got)[0], c.want)
		})
	}

	t.Run("failed-job だけを文字列で渡せば違反なし", func(t *testing.T) {
		t.Parallel()
		add, got := recordAdd()
		notifyWithFindings(jobNode(t, "with:\n  failed-job: x\n"), add)
		assert.Empty(t, *got)
	})
}

func Test_judgeJobKeyFindings(t *testing.T) {
	t.Parallel()

	t.Run("continue-on-error・env・defaults・container をそれぞれ報せる", func(t *testing.T) {
		t.Parallel()
		add, got := recordAdd()
		judgeJobKeyFindings(jobNode(t, "continue-on-error: true\nenv: {}\ndefaults: {}\ncontainer: x\n"), add)
		require.Len(t, *got, 4)
		assert.Contains(t, (*got)[0], "continue-on-error を置けません")
		for i, key := range []string{"env", "defaults", "container"} {
			assert.Contains(t, (*got)[i+1], "に "+key+": を置けません")
		}
	})

	t.Run("どれも無ければ違反なし", func(t *testing.T) {
		t.Parallel()
		add, got := recordAdd()
		judgeJobKeyFindings(jobNode(t, "runs-on: x\n"), add)
		assert.Empty(t, *got)
	})
}

func Test_judgeStepIndex(t *testing.T) {
	t.Parallel()

	t.Run("make の入口を起動する step の数と、最後の位置を返す", func(t *testing.T) {
		t.Parallel()
		at, n := judgeStepIndex(stepsOf(t, "- run: make ci-line-gate RUNNER_MODE=host\n- run: echo\n- run: make ci-needs-judge RUNNER_MODE=host\n- run: [make ci-line-gate]\n"))
		assert.Equal(t, 2, at)
		assert.Equal(t, 2, n)
	})

	t.Run("無ければ位置は -1", func(t *testing.T) {
		t.Parallel()
		at, n := judgeStepIndex(stepsOf(t, "- run: echo\n- uses: x\n"))
		assert.Equal(t, -1, at)
		assert.Equal(t, 0, n)
	})
}

func Test_preJudgeRunFindings(t *testing.T) {
	t.Parallel()

	t.Run("run: を持つ step を報せる", func(t *testing.T) {
		t.Parallel()
		add, got := recordAdd()
		preJudgeRunFindings(nil, stepsOf(t, "- uses: x\n- run: echo\n"), gomodules.Download{}, add)
		require.Len(t, *got, 1)
		assert.Contains(t, (*got)[0], "判定の step より前の step に run: を置けません")
	})

	t.Run("egress が生成した行の run: と、正本の download と同じ step は見逃す", func(t *testing.T) {
		t.Parallel()
		steps := stepsOf(t, "      - run: echo\n"+downloadStep)
		add, got := recordAdd()
		preJudgeRunFindings(map[int]bool{2: true}, steps, download(), add)
		assert.Empty(t, *got)
	})
}

func Test_judgeStepFindings(t *testing.T) {
	t.Parallel()

	const ok = "name: J\nenv:\n  NEEDS: ${{ toJSON(needs) }}\nrun: make ci-needs-judge RUNNER_MODE=host\n"
	for name, c := range map[string]struct{ from, to, want string }{
		"run に後続のコマンドがある":  {from: "RUNNER_MODE=host\n", to: "RUNNER_MODE=host || true\n", want: "run: は `make ci-needs-judge RUNNER_MODE=host` にします"},
		"置けない key がある":     {from: "name: J\n", to: "name: J\nif: x\n", want: "if: を置けません。置ける key は name, env, run です"},
		"env に余分な key がある": {from: "env:\n", to: "env:\n  X: y\n", want: "env に `X` を置けません"},
	} {
		t.Run(name+"と違反", func(t *testing.T) {
			t.Parallel()
			add, got := recordAdd()
			judgeStepFindings(yamlNode(t, strings.Replace(ok, c.from, c.to, 1)), judgeStep, add)
			require.Len(t, *got, 1, *got)
			assert.Contains(t, (*got)[0], c.want)
		})
	}

	t.Run("決まった形なら違反なし", func(t *testing.T) {
		t.Parallel()
		add, got := recordAdd()
		judgeStepFindings(yamlNode(t, ok), judgeStep, add)
		assert.Empty(t, *got)
	})
}

func Test_judgeEnvFindings(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"env が無い":             {src: "run: x\n", want: []string{"env の NEEDS は"}},
		"env がマッピングでない":       {src: "env: x\n", want: []string{"env: を読めません", "env の NEEDS は"}},
		"env に余分な key がある":    {src: "env:\n  NEEDS: ${{ toJSON(needs) }}\n  X: y\n", want: []string{"env に `X` を置けません"}},
		"NEEDS が needs を渡さない": {src: "env:\n  NEEDS: x\n", want: []string{"env の NEEDS は"}},
	} {
		t.Run(name+"と違反", func(t *testing.T) {
			t.Parallel()
			add, got := recordAdd()
			judgeEnvFindings(yamlNode(t, c.src), judgeStep, add)
			require.Len(t, *got, len(c.want), *got)
			for i, w := range c.want {
				assert.Contains(t, (*got)[i], w)
			}
		})
	}
}

func Test_planContexts(t *testing.T) {
	t.Parallel()

	t.Run("plan_env を持つ検査の plan-<env>-<root> の context を集め、形の違うものを報せる", func(t *testing.T) {
		t.Parallel()
		decl := checksdecl.Decl{Checks: []checksdecl.Check{
			{Name: "p", PlanEnv: "dev", Contexts: []string{"plan-dev-a", "plan-stg-b", "plan-dev-"}},
			{Name: "q", Contexts: []string{"plan-dev-z"}},
		}}
		got, findings := planContexts(decl, "checks.json")
		assert.Equal(t, map[string]bool{"plan-dev-a": true}, got)
		require.Len(t, findings, 2)
		assert.Equal(t, "checks.json", findings[0].File)
		assert.Contains(t, findings[0].Message, "context `plan-stg-b` は `plan-dev-<root>` の形にします")
		assert.Contains(t, findings[1].Message, "context `plan-dev-` は")
	})

	t.Run("検査が無ければ空", func(t *testing.T) {
		t.Parallel()
		got, findings := planContexts(checksdecl.Decl{}, "checks.json")
		assert.Empty(t, got)
		assert.Empty(t, findings)
	})
}

func Test_unjudgedPlanFindings(t *testing.T) {
	t.Parallel()

	ctxs := map[string]bool{"plan-dev-identity": true, "plan-dev-workload": true}
	body := func(t *testing.T, src string) (wfDoc, wfJob) {
		t.Helper()
		d := parsed(t, "wf/deploy-gate-dev.yaml", src)
		j := lastJob(d, "run-plan-dev-identity")
		require.NotNil(t, j)
		return d, *j
	}

	t.Run("plan の context が宣言に無ければ違反", func(t *testing.T) {
		t.Parallel()
		d, j := body(t, planWorkflow)
		got := unjudgedPlanFindings(d, j, map[string]bool{}, "checks.json")
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "checks.json の plan_env を持つ検査の contexts に `plan-dev-identity` がありません")
	})

	t.Run("同じ workflow に判定の job が無ければ違反", func(t *testing.T) {
		t.Parallel()
		d, j := body(t, withoutJob(planWorkflow, "plan-dev-identity"))
		got := unjudgedPlanFindings(d, j, ctxs, "checks.json")
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "同じ workflow に判定の job `plan-dev-identity` がありません")
	})

	t.Run("宣言にあり判定の job もあれば違反なし", func(t *testing.T) {
		t.Parallel()
		d, j := body(t, planWorkflow)
		assert.Empty(t, unjudgedPlanFindings(d, j, ctxs, "checks.json"))
	})
}

func Test_planJudgeJobFindings(t *testing.T) {
	t.Parallel()

	judge := func(t *testing.T, src string) []lintreport.Finding {
		t.Helper()
		d := parsed(t, "wf/deploy-gate-dev.yaml", src)
		j := lastJob(d, "plan-dev-identity")
		require.NotNil(t, j)
		return planJudgeJobFindings(d, *j, gomodules.Download{})
	}

	t.Run("本体だけを待つ判定の job なら違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, messages(judge(t, planWorkflow)))
	})

	t.Run("本体が無ければ、その数だけを報せる", func(t *testing.T) {
		t.Parallel()
		got := judge(t, withoutJob(planWorkflow, "run-plan-dev-identity"))
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "本体）が 1 件必要です（実際: 0）")
	})

	t.Run("判定の job の if: と判定の step も検査する", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(planWorkflow, "    if: ${{ always() }}\n", "    if: ${{ success() }}\n", 1)
		src = strings.Replace(src, "        run: make ci-needs-judge RUNNER_MODE=host\n", "        run: make ci-needs-judge RUNNER_MODE=host || true\n", 1)
		got := messages(judge(t, src))
		assert.Contains(t, got, "の if: は always() にします")
		assert.Contains(t, got, "の判定の step の run: は")
	})
}

func Test_sourceJobShapeFindings(t *testing.T) {
	t.Parallel()

	shape := func(t *testing.T, src string) []lintreport.Finding {
		t.Helper()
		d := parsed(t, "wf/deploy-gate-dev.yaml", src)
		return sourceJobShapeFindings(d, d.jobs[0])
	}

	t.Run("base の commit で判定の step を1つ走らせれば違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, messages(shape(t, sourceWorkflow)))
	})

	t.Run("steps が無ければ、それだけを報せる", func(t *testing.T) {
		t.Parallel()
		got := shape(t, "on:\n  pull_request:\njobs:\n  deploy-source-check-dev:\n    runs-on: x\n")
		require.Len(t, got, 1)
		assert.Equal(t, "出所の検査の job `deploy-source-check-dev` に steps がありません", got[0].Message)
	})

	t.Run("判定の step より後の base の checkout は数えても base とみなさない", func(t *testing.T) {
		t.Parallel()
		checkout := "      - uses: actions/checkout@0000000000000000000000000000000000000000\n        with:\n          ref: ${{ github.event.pull_request.base.sha }}\n"
		src := strings.Replace(sourceWorkflow, checkout, "", 1) + checkout
		got := shape(t, src)
		require.Len(t, got, 1, messages(got))
		assert.Contains(t, got[0].Message, "（実際の checkout: 1）")
	})

	t.Run("判定の step の条件と env を、その step ごとに報せる", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(sourceWorkflow, "        run: make deploy-source-check", "        if: false\n        run: make deploy-source-check", 1)
		src = strings.Replace(src, "BASE_REF: ${{ github.base_ref }}", "BASE_REF: main", 1)
		got := messages(shape(t, src))
		assert.Contains(t, got, "の `make deploy-source-check RUNNER_MODE=host` の step に if: を置けません")
		assert.Contains(t, got, "の step の env は、")
	})
}

func Test_sourceJobKeyFindings(t *testing.T) {
	t.Parallel()

	t.Run("job の条件と環境の key と、workflow の最上位の env・defaults を報せる", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/a.yaml", "on:\n  pull_request:\nenv: {}\ndefaults: {}\ncontainer: x\njobs:\n  j:\n    needs: a\n    if: x\n    continue-on-error: true\n    env: {}\n    defaults: {}\n    container: x\n")
		add, got := recordAdd()
		sourceJobKeyFindings(d, d.jobs[0], add)
		assert.Equal(t, []string{
			"に needs: を置けません。skip されたか失敗を無視した job が、出所を調べないまま required を満たします",
			"に if: を置けません。skip されたか失敗を無視した job が、出所を調べないまま required を満たします",
			"に continue-on-error: を置けません。skip されたか失敗を無視した job が、出所を調べないまま required を満たします",
			"に env: を置けません。判定の step の make の振る舞いを替えます",
			"の workflow の最上位に env: を置けません。判定の step の make の振る舞いを替えます",
			"に defaults: を置けません。判定の step の make の振る舞いを替えます",
			"の workflow の最上位に defaults: を置けません。判定の step の make の振る舞いを替えます",
			"に container: を置けません。判定の step の make の振る舞いを替えます",
		}, *got)
	})

	t.Run("どれも無ければ違反なし", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/a.yaml", sourceWorkflow)
		add, got := recordAdd()
		sourceJobKeyFindings(d, d.jobs[0], add)
		assert.Empty(t, *got)
	})
}

func Test_sourceRunStepFindings(t *testing.T) {
	t.Parallel()

	t.Run("if: と continue-on-error: をそれぞれ報せる", func(t *testing.T) {
		t.Parallel()
		add, got := recordAdd()
		sourceRunStepFindings(yamlNode(t, "if: x\ncontinue-on-error: true\nrun: make deploy-source-check RUNNER_MODE=host\n"), add)
		assert.Equal(t, []string{
			"の `make deploy-source-check RUNNER_MODE=host` の step に if: を置けません",
			"の `make deploy-source-check RUNNER_MODE=host` の step に continue-on-error: を置けません",
		}, *got)
	})

	t.Run("どちらも無ければ違反なし", func(t *testing.T) {
		t.Parallel()
		add, got := recordAdd()
		sourceRunStepFindings(yamlNode(t, "run: make deploy-source-check RUNNER_MODE=host\n"), add)
		assert.Empty(t, *got)
	})
}

func Test_sourceCheckout(t *testing.T) {
	t.Parallel()

	const base = "uses: actions/checkout@x\nwith:\n  ref: ${{ github.event.pull_request.base.sha }}\n"
	for name, c := range map[string]struct {
		src            string
		beforeCheck    bool
		checkout, base bool
	}{
		"判定の前の base の checkout":          {src: base, beforeCheck: true, checkout: true, base: true},
		"判定の後の base の checkout":          {src: base, beforeCheck: false, checkout: true},
		"head の checkout":                {src: strings.Replace(base, "base.sha", "head.sha", 1), beforeCheck: true, checkout: true},
		"ref の無い checkout":               {src: "uses: actions/checkout@x\n", beforeCheck: true, checkout: true},
		"if: を持つ base の checkout":        {src: base + "if: x\n", beforeCheck: true, checkout: true},
		"continue-on-error を持つ checkout": {src: base + "continue-on-error: true\n", beforeCheck: true, checkout: true},
		"checkout でない step":              {src: "uses: actions/cache@x\nwith:\n  ref: ${{ github.event.pull_request.base.sha }}\n", beforeCheck: true},
		"uses の無い step":                  {src: "run: echo\n", beforeCheck: true},
	} {
		t.Run(name+"を見分ける", func(t *testing.T) {
			t.Parallel()
			checkout, isBase := sourceCheckout(yamlNode(t, c.src), c.beforeCheck)
			assert.Equal(t, c.checkout, checkout)
			assert.Equal(t, c.base, isBase)
		})
	}
}
