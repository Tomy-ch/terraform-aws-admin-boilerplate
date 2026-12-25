package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/checktriggers"
)

// withTriggers は、workflow のファイル file の本文 src に、宣言 d と b から生成した区間を置きます。name: の無い本文では、行の位置を
// 変えないように末尾に足す。
func withTriggers(d checksdecl.Decl, b branchdecl.Branches, file, src string) string {
	want, err := checktriggers.Render(d, b, checktriggers.Events())
	if err != nil {
		panic(err)
	}
	r, ok := want[file]
	if !ok {
		panic(file + " の起動条件が生成されない")
	}
	if !strings.HasPrefix(src, "name:") && !strings.Contains(src, "\nname:") {
		src = strings.TrimSuffix(src, "\n") + "\nname: X\n"
	}
	out, err := checktriggers.Replace([]byte(src), r)
	if err != nil {
		panic(err)
	}
	return string(out)
}

const triggerBody = "on:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n"

func triggerInput() gateInput {
	return gateInput{
		decl:     checksdecl.Decl{Checks: []checksdecl.Check{declCheck("a", "a.yaml", checksdecl.ScopeTree, true)}},
		branches: adminOnly, checksPath: "checks.json", workflowsDir: "wf",
	}
}

func Test_generatedTriggers(t *testing.T) {
	t.Parallel()

	t.Run("宣言の検査の workflow の起動条件を作る", func(t *testing.T) {
		t.Parallel()
		got, f := generatedTriggers(triggerInput())
		assert.Empty(t, f)
		require.Len(t, got, 1)
		assert.Contains(t, got["a.yaml"].On, "pull_request:")
	})

	t.Run("作れなければ、宣言のファイルへの違反にする", func(t *testing.T) {
		t.Parallel()
		in := triggerInput()
		in.decl = checksdecl.Decl{}
		got, f := generatedTriggers(in)
		assert.Nil(t, got)
		require.Len(t, f, 1)
		assert.Equal(t, "checks.json", f[0].File)
		assert.Contains(t, f[0].Message, "起動条件を作れません")
	})

	t.Run("1つの workflow を2つの検査が持つことは、ここでは違反にしない", func(t *testing.T) {
		t.Parallel()
		in := triggerInput()
		in.decl.Checks = append(in.decl.Checks, declCheck("b", "a.yaml", checksdecl.ScopeTree, true))
		got, f := generatedTriggers(in)
		assert.Nil(t, got)
		assert.Empty(t, f)
		require.Len(t, sharedWorkflowFindings(in.decl, in.checksPath), 1, "共有の検査が挙げる")
	})
}

func Test_triggerFindings(t *testing.T) {
	t.Parallel()

	in := triggerInput()
	want, _ := generatedTriggers(in)
	good := withTriggers(in.decl, in.branches, "a.yaml", triggerBody)

	t.Run("生成したものと一致すれば違反は無い", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, triggerFindings(in, want, []wfDoc{parsed(t, "wf/a.yaml", good)}, nil))
	})

	t.Run("workflow が無ければ違反にする", func(t *testing.T) {
		t.Parallel()
		got := triggerFindings(in, want, nil, nil)
		require.Len(t, got, 1)
		assert.Equal(t, "wf/a.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "a.yaml がありません")
	})

	t.Run("解釈できなかった workflow は、無いとは報告しない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, triggerFindings(in, want, nil, map[string]bool{"a.yaml": true}))
	})

	t.Run("まとめて起動する検査が自身の push を持てば違反にする", func(t *testing.T) {
		t.Parallel()
		grouped := in
		c := declCheck("g", "g.yaml", checksdecl.ScopeTree, true)
		c.Select = checksdecl.SelectRemoval
		plan := declCheck("p", "p.yaml", checksdecl.ScopeTree, true)
		plan.PlanEnv = "dev"
		grouped.decl.Checks = []checksdecl.Check{c, plan, declCheck("own", "own.yaml", checksdecl.ScopeTree, true)}
		src := strings.Replace(triggerBody, "on:\n", "on:\n  push:\n", 1)
		got := triggerFindings(grouped, nil, []wfDoc{parsed(t, "wf/g.yaml", src), parsed(t, "wf/p.yaml", src), parsed(t, "wf/own.yaml", src), parsed(t, "wf/other.yaml", src)}, nil)
		require.Len(t, got, 2, messages(got))
		for i, file := range []string{"wf/g.yaml", "wf/p.yaml"} {
			assert.Equal(t, file, got[i].File)
			assert.Equal(t, 2, got[i].Line)
			assert.Contains(t, got[i].Message, "この検査は、まとめる workflow が起動します")
		}
		assert.Empty(t, triggerFindings(grouped, nil, []wfDoc{parsed(t, "wf/g.yaml", triggerBody)}, nil))
	})

	t.Run("生成の対象でない workflow に印が残れば違反にする", func(t *testing.T) {
		t.Parallel()
		got := triggerFindings(in, want, []wfDoc{parsed(t, "wf/a.yaml", good), parsed(t, "wf/old.yaml", good)}, nil)
		require.Len(t, got, 1)
		assert.Equal(t, "wf/old.yaml", got[0].File)
		assert.Contains(t, got[0].Message, "宣言から生成されません")
	})
}

func Test_generatedFindings(t *testing.T) {
	t.Parallel()

	in := triggerInput()
	want, _ := generatedTriggers(in)
	good := withTriggers(in.decl, in.branches, "a.yaml", triggerBody)

	for name, c := range map[string]struct{ from, to, want string }{
		"印が無い":                      {good, triggerBody, "生成した起動条件を読めません"},
		"end の印が無い":                 {checktriggers.EndMarker + "\n", "", "生成した起動条件を読めません"},
		"on の区間が違う":                 {", reopened]", "]", "生成したものと違います"},
		"題の区間が違う":                   {"pr={0} base={1}", "pr={0}", "生成したものと違います"},
		"題の印が無い":                    {checktriggers.TitleBeginMarker + "\n", "", "生成した起動条件を読めません"},
		"concurrency が違う":           {"cancel-in-progress: true", "cancel-in-progress: false", "生成したものと違います"},
		"印の外の pull_request_target":  {"  workflow_call:\n", "  workflow_call:\n  pull_request_target:\n", "pull_request_target が check-triggers の印の間"},
		"印より前の pull_request_target": {"on:\n", "on:\n  pull_request_target:\n", "の外にあります"},
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			require.Contains(t, good, c.from)
			got := generatedFindings(parsed(t, "wf/a.yaml", strings.Replace(good, c.from, c.to, 1)), want["a.yaml"])
			require.Len(t, got, 1, messages(got))
			assert.Contains(t, got[0].Message, c.want)
		})
	}

	t.Run("印の間が空で、印の外に pull_request があれば、両方を挙げる", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(good, want["a.yaml"].On, "", 1)
		src = strings.Replace(src, "  workflow_call:\n", "  workflow_call:\n  pull_request:\n", 1)
		got := generatedFindings(parsed(t, "wf/a.yaml", src), want["a.yaml"])
		require.Len(t, got, 2, messages(got))
		assert.Contains(t, got[0].Message, "生成したものと違います")
		assert.Contains(t, got[1].Message, "pull_request が check-triggers の印の間")
	})
}

func Test_docSource(t *testing.T) {
	t.Parallel()
	assert.Equal(t, triggerBody, string(docSource(parsed(t, "wf/a.yaml", triggerBody))))
}

func Test_callable(t *testing.T) {
	t.Parallel()
	d := checksdecl.Decl{Checks: []checksdecl.Check{declCheck("a", "a.yaml", checksdecl.ScopeTree, true), declCheck("b", "b.yaml", checksdecl.ScopeChange, true)}}
	assert.Equal(t, map[string]bool{"a.yaml": true}, callable(d))
	assert.Equal(t, map[string]bool{"a.yaml": true, "r1.yaml": true, "r2.yaml": true, "p1.yaml": true}, callable(groupDecl()), "まとめる workflow が呼ぶ検査も含む")
}
