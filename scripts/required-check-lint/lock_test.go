package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

// lockWorkflow は、受付の配線がそろった deploy-gate-admin.yaml の形。
const lockWorkflow = `name: Deploy Gate (admin)
on:
  pull_request:
    types: [opened, synchronize, reopened, edited, ready_for_review, converted_to_draft]
    branches: ['admin']
jobs:
  deploy-source-check-admin:
    runs-on: ubuntu-24.04
    outputs:
      pr: ${{ steps.promotion-lock.outputs.pr }}
      head-sha: ${{ steps.promotion-lock.outputs.head_sha }}
      base-sha: ${{ steps.promotion-lock.outputs.base_sha }}
      apply-run-id: ${{ steps.promotion-lock.outputs.apply_run_id }}
      apply-run-attempt: ${{ steps.promotion-lock.outputs.apply_run_attempt }}
      apply-head-sha: ${{ steps.promotion-lock.outputs.apply_head_sha }}
      mode: ${{ steps.promotion-lock.outputs.mode }}
    steps:
      - run: make deploy-source-check RUNNER_MODE=host
      - name: Admit
        id: promotion-lock
        env:
          PROMOTION_LOCK_FILE: ${{ runner.temp }}/promotion-lock/promotion-lock.json
        run: make promotion-lock-gate RUNNER_MODE=host
      - name: Upload
        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7
        with:
          name: promotion-lock-${{ github.run_attempt }}
          path: ${{ runner.temp }}/promotion-lock/promotion-lock.json
          if-no-files-found: error
  run-plan-admin-identity:
    needs: [deploy-source-check-admin, detect-infra-code]
    steps:
      - run: make ci-plan-admin-identity RUNNER_MODE=host
  run-plan-admin-workload:
    needs: [deploy-source-check-admin, detect-infra-code]
    steps:
      - run: make ci-plan-admin-workload RUNNER_MODE=host
`

// editorconfig-checker-enable

func lockDoc(t *testing.T, from, to string) wfDoc {
	t.Helper()
	src := lockWorkflow
	if from != "" {
		require.Contains(t, src, from)
		src = strings.Replace(src, from, to, 1)
	}
	return parsed(t, "wf/deploy-gate-admin.yaml", src)
}

func Test_lockFindings(t *testing.T) {
	t.Parallel()

	t.Run("受付の配線がそろっていれば違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, messages(lockFindings([]wfDoc{lockDoc(t, "", "")})))
	})

	t.Run("deploy-gate-admin.yaml でない workflow は見ない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, lockFindings([]wfDoc{parsed(t, "wf/deploy-gate-stg.yaml", strings.Replace(lockWorkflow, "promotion-lock-gate", "x", 1))}))
	})

	for name, c := range map[string]struct{ from, to, want string }{
		"受付の step に if: を置く": {
			from: "      - name: Admit\n", to: "      - name: Admit\n        if: false\n", want: "if: を置けません",
		},
		"plan の job が受付を待たない": {
			from: "    needs: [deploy-source-check-admin, detect-infra-code]\n    steps:\n      - run: make ci-plan-admin-identity", to: "    needs: detect-infra-code\n    steps:\n      - run: make ci-plan-admin-identity", want: "plan の job `run-plan-admin-identity` の needs に",
		},
		"plan の job が needs を持たない": {
			from: "    needs: [deploy-source-check-admin, detect-infra-code]\n    steps:\n      - run: make ci-plan-admin-workload", to: "    steps:\n      - run: make ci-plan-admin-workload", want: "plan の job `run-plan-admin-workload` の needs に",
		},
		"ready_for_review を外す": {
			from: ", ready_for_review", to: "", want: "ready_for_review",
		},
		"converted_to_draft を外す": {
			from: ", converted_to_draft", to: "", want: "converted_to_draft",
		},
	} {
		t.Run(name+"と違反", func(t *testing.T) {
			t.Parallel()
			assert.Contains(t, messages(lockFindings([]wfDoc{lockDoc(t, c.from, c.to)})), c.want)
		})
	}

	t.Run("受付の job が無ければ違反", func(t *testing.T) {
		t.Parallel()
		d := lockDoc(t, "  deploy-source-check-admin:\n", "  other:\n")
		assert.Contains(t, messages(lockFindings([]wfDoc{d})), "job `deploy-source-check-admin` がありません")
	})

	t.Run("受付の step と artifact を外し、plan を検出だけに戻した形を落とす", func(t *testing.T) {
		t.Parallel()
		src := lockWorkflow
		i, j := strings.Index(src, "      - name: Admit\n"), strings.Index(src, "  run-plan-admin-identity:\n")
		src = src[:i] + src[j:]
		src = strings.ReplaceAll(src, "needs: [deploy-source-check-admin, detect-infra-code]", "needs: detect-infra-code")
		got := messages(lockFindings([]wfDoc{parsed(t, "wf/deploy-gate-admin.yaml", src)}))
		assert.Contains(t, got, "の step がありません")
		assert.Contains(t, got, "plan の job `run-plan-admin-identity` の needs に")
	})
}

func Test_lockStepFindings(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ from, to, want string }{
		"artifact の名前から attempt を外す": {
			from: "name: promotion-lock-${{ github.run_attempt }}", to: "name: promotion-lock", want: "受付の artifact の name は",
		},
		"artifact の path が受付の出力先と違う": {
			from: "          path: ${{ runner.temp }}/promotion-lock/promotion-lock.json", to: "          path: other.json", want: "受付の artifact の path は",
		},
		"if-no-files-found を外す": {
			from: "          if-no-files-found: error\n", to: "", want: "if-no-files-found は error",
		},
		"artifact の step を外す": {
			from: "      - name: Upload\n        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7\n", to: "      - name: Upload\n        uses: actions/cache@0000000000000000000000000000000000000000\n", want: "actions/upload-artifact の step がちょうど1つ要ります（実際: 0）",
		},
		"受付の step の id を変える": {
			from: "        id: promotion-lock\n", to: "        id: other\n", want: "の step の id を `promotion-lock` に",
		},
		"受付の step の出力先の env を外す": {
			from: "          PROMOTION_LOCK_FILE: ${{ runner.temp }}/promotion-lock/promotion-lock.json\n", to: "          OTHER: x\n", want: "の env に `PROMOTION_LOCK_FILE` を置いて",
		},
		"受付の step を外す": {
			from: "        run: make promotion-lock-gate RUNNER_MODE=host\n", to: "        run: make other RUNNER_MODE=host\n", want: "`make promotion-lock-gate RUNNER_MODE=host` の step がありません",
		},
		"受付の step に continue-on-error を置く": {
			from: "        id: promotion-lock\n", to: "        id: promotion-lock\n        continue-on-error: true\n", want: "continue-on-error: を置けません",
		},
	} {
		t.Run(name+"と違反", func(t *testing.T) {
			t.Parallel()
			d := lockDoc(t, c.from, c.to)
			var got []string
			lockStepFindings(d.jobs[0], func(_ int, format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) })
			assert.True(t, containsSub(got, c.want), "%v に %q が無い", got, c.want)
		})
	}

	t.Run("配線がそろっていれば違反なし", func(t *testing.T) {
		t.Parallel()
		var got []string
		lockStepFindings(lockDoc(t, "", "").jobs[0], func(_ int, format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) })
		assert.Empty(t, got)
	})
}

func Test_lockOutputFindings(t *testing.T) {
	t.Parallel()

	t.Run("outputs が受付の step の output を写していれば違反なし", func(t *testing.T) {
		t.Parallel()
		var got []string
		lockOutputFindings(lockDoc(t, "", "").jobs[0], func(_ int, format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) })
		assert.Empty(t, got)
	})

	for name, c := range map[string]struct{ from, to string }{
		"output を1つ外す":        {from: "      mode: ${{ steps.promotion-lock.outputs.mode }}\n", to: ""},
		"output が別の step を写す": {from: "steps.promotion-lock.outputs.apply_run_id", to: "steps.other.outputs.apply_run_id"},
	} {
		t.Run(name+"と違反", func(t *testing.T) {
			t.Parallel()
			var got []string
			lockOutputFindings(lockDoc(t, c.from, c.to).jobs[0], func(_ int, format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) })
			assert.Len(t, got, 1)
		})
	}
}

func Test_runsPlan(t *testing.T) {
	t.Parallel()

	d := lockDoc(t, "", "")
	t.Run("make ci-plan-admin-* を走らせる job は plan の job", func(t *testing.T) {
		t.Parallel()
		assert.True(t, runsPlan(d.jobs[1]))
	})
	t.Run("受付の job は plan の job でない", func(t *testing.T) {
		t.Parallel()
		assert.False(t, runsPlan(d.jobs[0]))
	})
}

func containsSub(xs []string, sub string) bool {
	for _, x := range xs {
		if strings.Contains(x, sub) {
			return true
		}
	}
	return false
}
