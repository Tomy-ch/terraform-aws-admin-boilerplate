package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gopkg.in/yaml.v3"
)

func Test_callerJob(t *testing.T) {
	t.Parallel()

	t.Run("jobs: の job の mapping を返す", func(t *testing.T) {
		t.Parallel()
		job, problem := callerJob("jobs:\n  a:\n    needs: d\n", "a")
		assert.Empty(t, problem)
		require.NotNil(t, job)
		assert.Equal(t, yaml.MappingNode, job.Kind)
	})

	for name, c := range map[string]struct{ src, want string }{
		"YAML として読めない":      {"jobs: [\n", "workflow を YAML として読めません"},
		"2つの文書":             {"jobs: {}\n---\na: b\n", "workflow を1つの YAML の文書として読めません"},
		"最上位が列":             {"- a\n", "workflow の最上位が mapping ではありません"},
		"jobs: が無い":         {"on: push\n", "jobs: をちょうど1つ持つ workflow ではありません"},
		"job が無い":           {"jobs:\n  b: {}\n", "job a をちょうど1つの mapping として読めません"},
		"job が mapping でない": {"jobs:\n  a: x\n", "job a をちょうど1つの mapping として読めません"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()
			job, problem := callerJob(c.src, "a")
			assert.Nil(t, job)
			assert.Contains(t, problem, c.want)
		})
	}
}

func Test_needsNames(t *testing.T) {
	t.Parallel()

	jobNode := func(t *testing.T, src string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
		return doc.Content[0]
	}

	for name, c := range map[string]struct {
		src  string
		want []string
	}{
		"名前":        {"needs: a\n", []string{"a"}},
		"名前の列":      {"needs: [a, b]\n", []string{"a", "b"}},
		"needs が無い": {"runs-on: x\n", nil},
	} {
		t.Run(name+"の needs を返す", func(t *testing.T) {
			t.Parallel()
			names, problem := needsNames(jobNode(t, c.src))
			assert.Empty(t, problem)
			assert.Equal(t, c.want, names)
		})
	}

	for name, c := range map[string]struct{ src, want string }{
		"2つの needs:":      {"needs: a\nneeds: b\n", "needs: を2つ持ちます"},
		"mapping の needs": {"needs: {a: b}\n", "needs: を名前の列として読めません"},
		"入れ子の列":           {"needs: [[a]]\n", "needs: を名前の列として読めません"},
	} {
		t.Run(name+"なら理由を返す", func(t *testing.T) {
			t.Parallel()
			names, problem := needsNames(jobNode(t, c.src))
			assert.Nil(t, names)
			assert.Equal(t, c.want, problem)
		})
	}
}

func Test_popBracket(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		open string
		c    byte
		want string
		ok   bool
	}{
		"丸括弧を閉じる":        {"(", ')', "", true},
		"最後の括弧だけを閉じる":    {"[(", ')', "[", true},
		"丸括弧に角括弧は対にならない": {"(", ']', "", false},
		"開いた括弧が無い":       {"", ')', "", false},
		"添字の角括弧を閉じる":     {"([", ']', "(", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := popBracket([]byte(c.open), c.c)
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.want, string(got))
		})
	}
}
