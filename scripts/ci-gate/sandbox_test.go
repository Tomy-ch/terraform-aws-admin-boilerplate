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
	t.Run("needs に宣言の外の job があれば errNeeds", func(t *testing.T) {
		t.Parallel()
		n := sandboxNeeds("success", map[string]string{"decision": "apply"}, "success", "success")
		n["other"] = need{Result: "success"}
		_, err := judgeSandbox(n, sandboxHead)
		require.ErrorIs(t, err, errNeeds)
	})
}
