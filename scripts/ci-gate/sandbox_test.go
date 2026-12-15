package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	sandboxHead  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	sandboxOther = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// sandboxNeeds は、照合の job の結果と出力、identity と workload の apply の job の結果から needs を組みます。
func sandboxNeeds(reuse string, outputs map[string]string, id, wl string) map[string]need {
	return map[string]need{
		reuseJob:    {Result: reuse, Outputs: outputs},
		identityJob: {Result: id},
		workloadJob: {Result: wl},
	}
}

// reuseOutputs は、省く指示の完全な出力。
func reuseOutputs() map[string]string {
	return map[string]string{"decision": "reuse", "source-run": "100", "source-attempt": "2", "source-pr": "42", "source-sha": sandboxHead}
}

func Test_judgeSandbox(t *testing.T) {
	t.Parallel()

	t.Run("照合が apply を指示し、2つの apply が成功すれば合格", func(t *testing.T) {
		t.Parallel()
		rows, err := judgeSandbox(sandboxNeeds("success", map[string]string{"decision": "apply"}, "success", "success"), sandboxHead)
		require.NoError(t, err)
		require.Len(t, rows, 3)
		for _, r := range rows {
			assert.True(t, r.OK, r.Name)
		}
	})

	t.Run("照合が成功元を特定して省き、2つの apply が skipped なら合格し、成功元を表に残す", func(t *testing.T) {
		t.Parallel()
		rows, err := judgeSandbox(sandboxNeeds("success", reuseOutputs(), "skipped", "skipped"), sandboxHead)
		require.NoError(t, err)
		assert.Equal(t, "success decision=reuse source-run=100 source-attempt=2 source-pr=42 source-sha="+sandboxHead, rows[0].Result)
	})

	for name, c := range map[string]struct {
		reuse   string
		outputs map[string]string
		id, wl  string
	}{
		"照合が失敗":                         {"failure", map[string]string{"decision": "apply"}, "skipped", "skipped"},
		"照合が取り消された":                     {"cancelled", nil, "skipped", "skipped"},
		"照合が skipped":                   {"skipped", nil, "skipped", "skipped"},
		"apply の指示に identity が skipped": {"success", map[string]string{"decision": "apply"}, "skipped", "skipped"},
		"apply の指示に workload が失敗":       {"success", map[string]string{"decision": "apply"}, "success", "failure"},
		"apply の指示に workload が取り消された":   {"success", map[string]string{"decision": "apply"}, "success", "cancelled"},
		"省く指示に identity が成功":            {"success", reuseOutputs(), "success", "skipped"},
		"省く指示に workload が失敗":            {"success", reuseOutputs(), "skipped", "failure"},
		"decision が無い":                  {"success", map[string]string{}, "success", "success"},
		"decision が未知の値":                {"success", map[string]string{"decision": "maybe"}, "success", "success"},
	} {
		t.Run(name+"なら不合格", func(t *testing.T) {
			t.Parallel()
			_, err := judgeSandbox(sandboxNeeds(c.reuse, c.outputs, c.id, c.wl), sandboxHead)
			require.ErrorIs(t, err, errSandbox)
		})
	}

	for name, mutate := range map[string]func(map[string]string){
		"source-run が無い":        func(o map[string]string) { delete(o, "source-run") },
		"source-attempt が数字でない": func(o map[string]string) { o["source-attempt"] = "x" },
		"source-pr が 0":         func(o map[string]string) { o["source-pr"] = "0" },
		"source-sha が短い":        func(o map[string]string) { o["source-sha"] = "abc" },
		"source-sha が head と違う": func(o map[string]string) { o["source-sha"] = sandboxOther },
	} {
		t.Run("省く指示の"+name+"なら不合格", func(t *testing.T) {
			t.Parallel()
			o := reuseOutputs()
			mutate(o)
			_, err := judgeSandbox(sandboxNeeds("success", o, "skipped", "skipped"), sandboxHead)
			require.ErrorIs(t, err, errSandbox)
		})
	}

	t.Run("needs に照合の job が無ければ errNeeds", func(t *testing.T) {
		t.Parallel()
		n := sandboxNeeds("success", map[string]string{"decision": "apply"}, "success", "success")
		delete(n, reuseJob)
		_, err := judgeSandbox(n, sandboxHead)
		require.ErrorIs(t, err, errNeeds)
	})
	// 前提の検査の job の id は、実装の gateJobs から作らずに書く（実装から1つ消えても、このテストが縮まないように）。
	gates := []string{"sandbox-source-check", "sandbox-infra-code-gate", "sandbox-resource-order-check", "sandbox-layer-check", "sandbox-root-check"}
	withGates := func(n map[string]need, result string) map[string]need {
		for _, g := range gates {
			n[g] = need{Result: result}
		}
		return n
	}
	forms := map[string]func() map[string]need{
		"省いた形": func() map[string]need { return sandboxNeeds("success", reuseOutputs(), "skipped", "skipped") },
		"apply した形": func() map[string]need {
			return sandboxNeeds("success", map[string]string{"decision": "apply"}, "success", "success")
		},
	}

	t.Run("前提の検査の job をすべて持ち、どれも success なら、省いた形も合格し、検査を表に並べる", func(t *testing.T) {
		t.Parallel()
		rows, err := judgeSandbox(withGates(forms["省いた形"](), "success"), sandboxHead)
		require.NoError(t, err)
		want := make([]row, 0, len(gates))
		for _, g := range gates {
			want = append(want, row{Name: g, Required: true, Should: true, Result: "success", OK: true})
		}
		require.Len(t, rows, 3+len(gates))
		assert.Equal(t, want, rows[3:])
	})

	for _, g := range gates {
		for _, result := range []string{"failure", "cancelled", "skipped", "", "neutral", "Success"} {
			for form, base := range forms {
				t.Run("前提の検査 "+g+" だけが "+result+" なら、"+form+"でも不合格", func(t *testing.T) {
					t.Parallel()
					n := withGates(base(), "success")
					n[g] = need{Result: result}
					rows, err := judgeSandbox(n, sandboxHead)
					require.ErrorIs(t, err, errSandbox)
					for _, r := range rows[3:] {
						assert.Equal(t, r.Name != g, r.OK, r.Name)
						if r.Name == g {
							assert.Equal(t, row{Name: g, Required: true, Should: true, Result: result, OK: false}, r)
						}
					}
				})
			}
		}

		t.Run("前提の検査 "+g+" だけが欠ければ errNeeds", func(t *testing.T) {
			t.Parallel()
			n := withGates(forms["省いた形"](), "success")
			delete(n, g)
			_, err := judgeSandbox(n, sandboxHead)
			require.ErrorIs(t, err, errNeeds)
		})
	}

	t.Run("needs に宣言の外の job があれば errNeeds", func(t *testing.T) {
		t.Parallel()
		n := sandboxNeeds("success", map[string]string{"decision": "apply"}, "success", "success")
		n["other"] = need{Result: "success"}
		_, err := judgeSandbox(n, sandboxHead)
		require.ErrorIs(t, err, errNeeds)
	})
}

func Test_judgeSandboxResult(t *testing.T) {
	t.Parallel()

	t.Run("照合と2つの apply の job だけを表にし、前提の検査の job の結果を読まない", func(t *testing.T) {
		t.Parallel()
		n := sandboxNeeds("success", map[string]string{"decision": "apply"}, "success", "success")
		n[gateJobs[0]] = need{Result: "failure"}
		rows, err := judgeSandboxResult(n, sandboxHead)
		require.NoError(t, err)
		assert.Equal(t, []string{reuseJob, identityJob, workloadJob}, []string{rows[0].Name, rows[1].Name, rows[2].Name})
		assert.Len(t, rows, 3)
	})

	t.Run("省く指示に apply の job が成功していれば不合格", func(t *testing.T) {
		t.Parallel()
		_, err := judgeSandboxResult(sandboxNeeds("success", reuseOutputs(), "success", "success"), sandboxHead)
		require.ErrorIs(t, err, errSandbox)
	})
}
