package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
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
		src = strings.ReplaceAll(src, from, to)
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
		"make の引数の順を変えた plan の job が受付を待たない": {
			from: "    needs: [deploy-source-check-admin, detect-infra-code]\n    steps:\n      - run: make ci-plan-admin-identity RUNNER_MODE=host", to: "    needs: detect-infra-code\n    steps:\n      - run: make RUNNER_MODE=host ci-plan-admin-identity", want: "plan の job `run-plan-admin-identity` の needs に",
		},
		"ready_for_review を外す": {
			from: ", ready_for_review", to: "", want: "（無いもの: ready_for_review）",
		},
		"converted_to_draft を外す": {
			from: ", converted_to_draft", to: "", want: "（無いもの: converted_to_draft）",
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
		assert.Contains(t, got, "plan の job `run-plan-admin-workload` の needs に")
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
			from: "          PROMOTION_LOCK_FILE: ${{ runner.temp }}/promotion-lock/promotion-lock.json\n", to: "          OTHER: x\n", want: "名前が `promotion-lock.json` のファイルを指す `PROMOTION_LOCK_FILE`",
		},
		"受付の step を外す": {
			from: "        run: make promotion-lock-gate RUNNER_MODE=host\n", to: "        run: make other RUNNER_MODE=host\n", want: "`make promotion-lock-gate RUNNER_MODE=host` の step がありません",
		},
		"受付の出力先と artifact の path を、同じ別の名前にする": {
			from: "          PROMOTION_LOCK_FILE: ${{ runner.temp }}/promotion-lock/promotion-lock.json\n", to: "          PROMOTION_LOCK_FILE: other.json\n", want: "名前が `promotion-lock.json` のファイルを指す",
		},
		"受付の出力先と artifact の path の両方を、同じ別の名前にする": {
			from: "${{ runner.temp }}/promotion-lock/promotion-lock.json", to: "other.json", want: "名前が `promotion-lock.json` のファイルを指す",
		},
		"artifact の path だけを null にする": {
			from: "          path: ${{ runner.temp }}/promotion-lock/promotion-lock.json\n", to: "          path: null\n", want: "受付の artifact の path は",
		},
		"受付の出力先を null にする": {
			from: "          PROMOTION_LOCK_FILE: ${{ runner.temp }}/promotion-lock/promotion-lock.json\n", to: "          PROMOTION_LOCK_FILE: null\n", want: "名前が `promotion-lock.json` のファイルを指す",
		},
		"artifact の with を外す": {
			from: "        with:\n          name: promotion-lock-${{ github.run_attempt }}\n          path: ${{ runner.temp }}/promotion-lock/promotion-lock.json\n          if-no-files-found: error\n", to: "", want: "受付の artifact の name は",
		},
		"受付の step が2つ": {
			from: "        run: make promotion-lock-gate RUNNER_MODE=host\n", to: "        run: make promotion-lock-gate RUNNER_MODE=host\n      - run: make promotion-lock-gate RUNNER_MODE=host\n", want: "の step が2つあります",
		},
		"artifact の step に if を置く": {
			from: "        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7\n", to: "        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7\n        if: false\n", want: "受付の artifact の step に if: を置けません",
		},
		"artifact の step に continue-on-error を置く": {
			from: "        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7\n", to: "        uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9 # v7\n        continue-on-error: true\n", want: "受付の artifact の step に continue-on-error: を置けません",
		},
		"artifact の step が2つ": {
			from: "          if-no-files-found: error\n", to: "          if-no-files-found: error\n      - uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9\n        with:\n          name: promotion-lock-${{ github.run_attempt }}\n          path: ${{ runner.temp }}/promotion-lock/promotion-lock.json\n          if-no-files-found: error\n", want: "ちょうど1つ要ります（実際: 2）",
		},
		"artifact の step を受付の step の前に置く": {
			from: "      - run: make deploy-source-check RUNNER_MODE=host\n", to: "      - run: make deploy-source-check RUNNER_MODE=host\n      - uses: actions/upload-artifact@cf430e030ddbb5b0abf93d22962f4752f3646cd9\n        with:\n          name: x\n", want: "受付の step の後に置いてください",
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

	for name, step := range map[string]string{
		"pr": "pr", "head-sha": "head_sha", "base-sha": "base_sha", "apply-run-id": "apply_run_id",
		"apply-run-attempt": "apply_run_attempt", "apply-head-sha": "apply_head_sha", "mode": "mode",
	} {
		t.Run("output の "+name+" を外すと、その名前の違反（集約の経路でも）", func(t *testing.T) {
			t.Parallel()
			line := "      " + name + ": ${{ steps.promotion-lock.outputs." + step + " }}\n"
			d := lockDoc(t, line, "")
			var got []string
			lockOutputFindings(d.jobs[0], func(_ int, format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) })
			require.Len(t, got, 1)
			assert.Contains(t, got[0], "`"+name+"`")
			assert.Contains(t, messages(lockFindings([]wfDoc{d})), "outputs の `"+name+"`")
		})
	}

	t.Run("output が別の step を写せば違反", func(t *testing.T) {
		t.Parallel()
		var got []string
		lockOutputFindings(lockDoc(t, "steps.promotion-lock.outputs.apply_run_id", "steps.other.outputs.apply_run_id").jobs[0], func(_ int, format string, args ...any) { got = append(got, fmt.Sprintf(format, args...)) })
		assert.Len(t, got, 1)
	})
}

func Test_runsPlan(t *testing.T) {
	t.Parallel()

	d := lockDoc(t, "", "")
	t.Run("make ci-plan-admin-* を走らせる job は plan の job", func(t *testing.T) {
		t.Parallel()
		assert.True(t, runsPlan(d.jobs[1]))
	})
	t.Run("if: を持つ step の plan も plan の job とみなす", func(t *testing.T) {
		t.Parallel()
		src := lockWorkflow + "  extra-plan:\n    steps:\n      - if: ${{ true }}\n        run: make ci-plan-admin-identity RUNNER_MODE=host\n"
		d := parsed(t, "wf/deploy-gate-admin.yaml", src)
		assert.True(t, runsPlan(d.jobs[len(d.jobs)-1]))
		assert.Contains(t, messages(lockFindings([]wfDoc{d})), "plan の job `extra-plan` の needs に")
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

func Test_lockNeedsFindings(t *testing.T) {
	t.Parallel()

	t.Run("plan の job がどれも受付を待てば違反なし", func(t *testing.T) {
		t.Parallel()
		add, got := recordAdd()
		lockNeedsFindings(lockDoc(t, "", "").jobs, add)
		assert.Empty(t, *got)
	})

	t.Run("受付を待たない plan の job をそれぞれ報せ、plan でない job は見ない", func(t *testing.T) {
		t.Parallel()
		d := lockDoc(t, "    needs: [deploy-source-check-admin, detect-infra-code]\n", "    needs: detect-infra-code\n")
		d.jobs = append(d.jobs, jobNode(t, "steps:\n  - run: make other RUNNER_MODE=host\n"))
		add, got := recordAdd()
		lockNeedsFindings(d.jobs, add)
		assert.Equal(t, []string{
			"plan の job `run-plan-admin-identity` の needs に `deploy-source-check-admin` を置いてください。受付の前に plan を始めます",
			"plan の job `run-plan-admin-workload` の needs に `deploy-source-check-admin` を置いてください。受付の前に plan を始めます",
		}, *got)
	})
}

func Test_lockOrderFindings(t *testing.T) {
	t.Parallel()

	t.Run("2つ目の受付の step と、その前の artifact の step を報せる", func(t *testing.T) {
		t.Parallel()
		add, got := recordAdd()
		lockOrderFindings(&yaml.Node{Line: 3}, true, true, add)
		assert.Equal(t, []string{
			"`make promotion-lock-gate RUNNER_MODE=host` の step が2つあります",
			"受付の artifact を上げる step は、受付の step の後に置いてください",
		}, *got)
	})

	t.Run("最初の受付の step で、前に artifact の step が無ければ違反なし", func(t *testing.T) {
		t.Parallel()
		add, got := recordAdd()
		lockOrderFindings(&yaml.Node{Line: 3}, false, false, add)
		assert.Empty(t, *got)
	})
}

func Test_lockRunStepFindings(t *testing.T) {
	t.Parallel()

	const ok = "id: promotion-lock\nenv:\n  PROMOTION_LOCK_FILE: /t/promotion-lock.json\nrun: make promotion-lock-gate RUNNER_MODE=host\n"
	check := func(t *testing.T, src, file string) (string, []string) {
		t.Helper()
		st := yamlNode(t, src)
		_, r := lookup(st, "run")
		add, got := recordAdd()
		return lockRunStepFindings(st, r, file, add), *got
	}

	t.Run("決まった形なら違反なしで、出力先を返す", func(t *testing.T) {
		t.Parallel()
		file, got := check(t, ok, "")
		assert.Equal(t, "/t/promotion-lock.json", file)
		assert.Empty(t, got)
	})

	t.Run("id の違いと if・continue-on-error を報せる", func(t *testing.T) {
		t.Parallel()
		file, got := check(t, strings.Replace(ok, "id: promotion-lock\n", "id: other\nif: x\ncontinue-on-error: true\n", 1), "")
		assert.Equal(t, "/t/promotion-lock.json", file)
		require.Len(t, got, 3)
		assert.Contains(t, got[0], "の step の id を `promotion-lock` に")
		assert.Contains(t, got[1], "の step に if: を置けません")
		assert.Contains(t, got[2], "の step に continue-on-error: を置けません")
	})

	t.Run("出力先の名前が違えば報せて空を返す", func(t *testing.T) {
		t.Parallel()
		file, got := check(t, strings.Replace(ok, "/t/promotion-lock.json", "/t/other.json", 1), "/a/promotion-lock.json")
		assert.Empty(t, file)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "名前が `promotion-lock.json` のファイルを指す `PROMOTION_LOCK_FILE`")
	})

	t.Run("env が文字列の出力先を持たなければ、前の出力先を引き継ぐ", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(ok, "  PROMOTION_LOCK_FILE: /t/promotion-lock.json\n", "  PROMOTION_LOCK_FILE: null\n", 1)
		file, got := check(t, src, "/a/promotion-lock.json")
		assert.Equal(t, "/a/promotion-lock.json", file)
		assert.Empty(t, got)

		file, got = check(t, src, "")
		assert.Empty(t, file)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "名前が `promotion-lock.json` のファイルを指す")
	})
}

func Test_lockUploadFindings(t *testing.T) {
	t.Parallel()

	const ok = "uses: actions/upload-artifact@x\nwith:\n  name: promotion-lock-${{ github.run_attempt }}\n  path: /t/promotion-lock.json\n  if-no-files-found: error\n"
	check := func(t *testing.T, src, file string) []string {
		t.Helper()
		st := yamlNode(t, src)
		_, u := lookup(st, "uses")
		add, got := recordAdd()
		lockUploadFindings(st, u, file, add)
		return *got
	}

	t.Run("決まった形で受付の出力先を上げれば違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, check(t, ok, "/t/promotion-lock.json"))
	})

	t.Run("受付の出力先が無ければ path を報せる", func(t *testing.T) {
		t.Parallel()
		got := check(t, ok, "")
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "受付の artifact の path は")
	})

	t.Run("name・if-no-files-found・if・continue-on-error を報せる", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(ok, "promotion-lock-${{ github.run_attempt }}", "x", 1)
		src = strings.Replace(src, "  if-no-files-found: error\n", "", 1) + "if: x\ncontinue-on-error: true\n"
		got := check(t, src, "/t/promotion-lock.json")
		require.Len(t, got, 4)
		assert.Contains(t, got[0], "受付の artifact の name は")
		assert.Contains(t, got[1], "if-no-files-found は error")
		assert.Contains(t, got[2], "受付の artifact の step に if: を置けません")
		assert.Contains(t, got[3], "受付の artifact の step に continue-on-error: を置けません")
	})
}
