package checktriggers

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/removedtree" // remover:line
)

func branches() branchdecl.Branches {
	return branchdecl.Branches{
		Deploy: []branchdecl.DeployBranch{{Branch: "develop", Env: "dev", From: []string{"hotfix/"}}},
		Lines:  branchdecl.Lines{Release: "release/", Hotfix: "hotfix/"},
	}
}

func check(name string, edit func(*checksdecl.Check)) checksdecl.Check {
	yes := true
	c := checksdecl.Check{Name: name, Workflow: name + ".yaml", Paths: []string{}, Scope: checksdecl.ScopeTree, Required: &yes}
	if edit != nil {
		edit(&c)
	}
	return c
}

func decl(cs ...checksdecl.Check) checksdecl.Decl { return checksdecl.Decl{Checks: cs} }

const bothLines = "    branches:\n      - 'release/**'\n      - 'hotfix/**'\n"

const prHead = "  pull_request:\n    types: [opened, synchronize, reopened]\n"

func TestEvents(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []Event{PullRequest, Push}, Events())
}

func TestRender(t *testing.T) {
	t.Parallel()

	all := decl(
		check("always", nil),
		check("paths", func(c *checksdecl.Check) { c.Paths = []string{"a/**", ".github/**"} }),
		check("optional", func(c *checksdecl.Check) { no := false; c.Paths = []string{".github/**"}; c.Required = &no }),
		check("change", func(c *checksdecl.Check) { c.Scope = checksdecl.ScopeChange }),
		check("plan-a", func(c *checksdecl.Check) {
			c.PlanEnv = "dev"
			c.Contexts = []string{"plan-a"}
			c.Workflow = "terraform-plan.yaml"
			c.Paths = []string{".github/workflows/terraform-plan.yaml", ".github/workflows/" + PlanWorkflow, "env/a.tf"}
		}),
		check("plan-b", func(c *checksdecl.Check) {
			c.PlanEnv = "dev"
			c.Contexts = []string{"plan-b"}
			c.Paths = []string{".github/workflows/plan-b.yaml", ".github/workflows/" + PlanWorkflow, "env/a.tf"}
		}),
		check("line", func(c *checksdecl.Check) { c.Bases = []string{checksdecl.BaseLine}; c.Scope = checksdecl.ScopePR }),
		check("deploy", func(c *checksdecl.Check) { c.Bases = []string{checksdecl.BaseDeploy}; c.Paths = []string{"env/**"} }),
		check("sel-a", func(c *checksdecl.Check) { c.Select = checksdecl.SelectRemoval }),
		check("sel-b", func(c *checksdecl.Check) { c.Select = checksdecl.SelectRemoval }),
	)
	on := func(m map[string]Regions) map[string]string {
		out := map[string]string{}
		for k, v := range m {
			out[k] = v.On
		}
		return out
	}

	t.Run("pull_request は線宛だけで、plan と select の検査はそれぞれ1つの workflow にまとめ、plan はその env へ運ぶ線だけ、デプロイブランチだけの検査は出ない", func(t *testing.T) {
		t.Parallel()
		got, err := Render(all, branches(), []Event{PullRequest})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{
			"always.yaml":   prHead + bothLines,
			"paths.yaml":    prHead + bothLines + "    paths:\n      - 'a'\n      - 'a/**'\n      - '.github'\n      - '.github/**'\n",
			"optional.yaml": prHead + bothLines + "    paths:\n      - '.github'\n      - '.github/**'\n",
			"change.yaml":   prHead + bothLines,
			PlanWorkflow: prHead + "    branches:\n      - 'hotfix/**'\n    paths:\n      - '.github/workflows/plan-gate.yaml'\n" +
				"      - '.github/workflows/terraform-plan.yaml'\n      - 'env/a.tf'\n      - '.github/workflows/plan-b.yaml'\n",
			"line.yaml":     prHead + bothLines,
			RemovalWorkflow: prHead + bothLines,
		}, on(got))
		for file, r := range got {
			assert.Equal(t, runTitle, r.Title, file)
		}
		assert.Equal(t, "concurrency:\n  group: always-${{ github.workflow }}-${{ (github.event_name == 'pull_request' || github.event_name == 'push') && github.ref || github.run_id }}\n  cancel-in-progress: true\n", got["always.yaml"].Concurrency)
	})

	t.Run("push は木の検査だけを、bases でも path でも絞らずに、どの線でも起動する", func(t *testing.T) {
		t.Parallel()
		got, err := Render(all, branches(), []Event{Push})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{
			"always.yaml":   "  push:\n" + bothLines,
			"paths.yaml":    "  push:\n" + bothLines,
			"deploy.yaml":   "  push:\n" + bothLines,
			RemovalWorkflow: "  push:\n" + bothLines,
		}, on(got))
	})

	t.Run("2つのイベントは、渡した順に同じ区間へ並ぶ", func(t *testing.T) {
		t.Parallel()
		got, err := Render(decl(check("a", nil)), branches(), []Event{PullRequest, Push})
		require.NoError(t, err)
		assert.Equal(t, prHead+bothLines+"  push:\n"+bothLines, got["a.yaml"].On)
	})

	t.Run("select の検査が無ければ、まとめる workflow は出ない", func(t *testing.T) {
		t.Parallel()
		got, err := Render(decl(check("a", nil)), branches(), Events())
		require.NoError(t, err)
		assert.NotContains(t, got, RemovalWorkflow)
	})

	for name, tc := range map[string]struct {
		d      checksdecl.Decl
		events []Event
		want   error
	}{
		"検査が0件":   {decl(), Events(), ErrEmpty},
		"イベントが0件": {decl(check("a", nil)), nil, ErrEmpty},
		"あるイベントで起動する検査が0件":         {decl(check("a", func(c *checksdecl.Check) { c.Scope = checksdecl.ScopeChange })), []Event{PullRequest, Push}, ErrEmpty},
		"知らないイベント":                 {decl(check("a", nil)), []Event{"schedule"}, ErrPlace},
		"写せない path":                {decl(check("a", func(c *checksdecl.Check) { c.Paths = []string{"a?", ".github/**"} })), Events(), ErrPath},
		"自分の workflow を含まない paths": {decl(check("a", func(c *checksdecl.Check) { c.Paths = []string{"x/**", ".github/workflows/b.yaml"} })), Events(), ErrOwnPath},
		"検査の名前のファイルしか含まない paths":   {decl(check("a", func(c *checksdecl.Check) { c.Workflow = "b.yaml"; c.Paths = []string{".github/workflows/a.yaml"} })), Events(), ErrOwnPath},
		"env の無い plan":             {decl(check("a", func(c *checksdecl.Check) { c.PlanEnv = "none" })), Events(), checksdecl.ErrPlanEnv},
		"2つの検査が同じ workflow":        {decl(check("a", nil), check("b", func(c *checksdecl.Check) { c.Workflow = "a.yaml" })), Events(), ErrShared},
	} {
		t.Run(name+"なら失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := Render(tc.d, branches(), tc.events)
			require.ErrorIs(t, err, tc.want)
		})
	}

	// remover:begin
	t.Run("取り除いた後の木の除外が古ければ失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := Render(decl(check(removedtree.Check, nil)), branches(), Events())
		require.ErrorIs(t, err, removedtree.ErrStaleExclusion)
	})
	// remover:end
}

func Test_uniqueWorkflows(t *testing.T) {
	t.Parallel()
	require.NoError(t, uniqueWorkflows(decl(check("a", nil), check("b", nil))))
	for _, file := range []string{RemovalWorkflow, PlanWorkflow} {
		err := uniqueWorkflows(decl(check("a", func(c *checksdecl.Check) { c.Workflow = file })))
		require.ErrorIs(t, err, ErrShared, file)
	}
}

func Test_triggers(t *testing.T) {
	t.Parallel()
	got, err := triggers(decl(check("a", func(c *checksdecl.Check) { c.Paths = []string{".github/workflows/a.yaml"} })), branches(), PullRequest)
	require.NoError(t, err)
	assert.Equal(t, map[string]trigger{"a.yaml": {event: PullRequest, branches: []string{"release/**", "hotfix/**"}, paths: []string{".github/workflows/a.yaml"}}}, got)
}

func Test_ownPaths(t *testing.T) {
	t.Parallel()
	planPaths := func(ps ...string) checksdecl.Check {
		return check("p", func(c *checksdecl.Check) { c.PlanEnv = "dev"; c.Paths = ps })
	}
	for name, c := range map[string]struct {
		c       checksdecl.Check
		wantErr bool
	}{
		"paths が空なら確かめない":                                {check("a", nil), false},
		"自分の workflow を含めば通す":                            {check("a", func(c *checksdecl.Check) { c.Paths = []string{".github/workflows/a.yaml"} }), false},
		"自分の workflow を含まなければ ErrOwnPath":                {check("a", func(c *checksdecl.Check) { c.Paths = []string{"x/**"} }), true},
		"まとめる workflow と自分の workflow を含めば通す":             {planPaths(".github/workflows/p.yaml", ".github/workflows/"+PlanWorkflow), false},
		"glob で両方を覆えば通す":                                 {planPaths(".github/workflows/**"), false},
		"まとめる workflow を含まなければ ErrOwnPath":               {planPaths(".github/workflows/p.yaml"), true},
		"自分の workflow を欠き、まとめる workflow だけなら ErrOwnPath": {planPaths(".github/workflows/" + PlanWorkflow), true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := ownPaths(c.c)
			if c.wantErr {
				require.ErrorIs(t, err, ErrOwnPath)
				return
			}
			require.NoError(t, err)
		})
	}
}

func Test_put(t *testing.T) {
	t.Parallel()
	sel := check("s", func(c *checksdecl.Check) { c.Select = checksdecl.SelectRemoval })
	plan := check("p", func(c *checksdecl.Check) { c.PlanEnv = "dev" })
	own := ".github/workflows/" + PlanWorkflow

	t.Run("起動するブランチが無ければ足さず、ブランチは和を取る", func(t *testing.T) {
		t.Parallel()
		out := map[string]trigger{}
		put(out, sel, trigger{event: Push, branches: []string{"a"}})
		put(out, sel, trigger{event: Push, branches: []string{"b", "a"}})
		put(out, check("none", nil), trigger{event: Push})
		assert.Equal(t, map[string]trigger{RemovalWorkflow: {event: Push, branches: []string{"a", "b"}}}, out)
	})

	t.Run("まとめる workflow の paths は、自分のファイルと和を取る", func(t *testing.T) {
		t.Parallel()
		out := map[string]trigger{}
		put(out, plan, trigger{branches: []string{"a"}, paths: []string{"x", "y"}})
		put(out, plan, trigger{branches: []string{"b"}, paths: []string{"z", "x"}})
		assert.Equal(t, map[string]trigger{PlanWorkflow: {branches: []string{"a", "b"}, paths: []string{own, "x", "y", "z"}}}, out)
	})

	for name, order := range map[string][2]trigger{
		"先": {{branches: []string{"a"}}, {branches: []string{"b"}, paths: []string{"x"}}},
		"後": {{branches: []string{"a"}, paths: []string{"x"}}, {branches: []string{"b"}}},
	} {
		t.Run("path で絞らない検査が"+name+"に在れば、まとめる workflow も絞らない", func(t *testing.T) {
			t.Parallel()
			out := map[string]trigger{}
			put(out, plan, order[0])
			put(out, plan, order[1])
			assert.Equal(t, map[string]trigger{PlanWorkflow: {branches: []string{"a", "b"}}}, out)
		})
	}
}

func TestGroupWorkflow(t *testing.T) {
	t.Parallel()
	assert.Empty(t, GroupWorkflow(check("a", nil)))
	assert.Equal(t, RemovalWorkflow, GroupWorkflow(checksdecl.Check{Select: checksdecl.SelectRemoval}))
	assert.Equal(t, PlanWorkflow, GroupWorkflow(checksdecl.Check{PlanEnv: "dev"}))
}

func Test_layout_topKey(t *testing.T) {
	t.Parallel()
	r := layout{nameAt: -1, onAt: -1, jobsAt: -1}
	require.NoError(t, r.topKey("permissions:", 0))
	require.NoError(t, r.topKey("name: X", 0))
	require.NoError(t, r.topKey(onLine, 1))
	require.NoError(t, r.topKey(jobsLine, 2))
	assert.Equal(t, layout{onAt: 1, jobsAt: 2}, r)
	require.ErrorIs(t, r.topKey("name: Y", 3), ErrMarkers)
	require.ErrorIs(t, r.topKey(onLine, 3), ErrMarkers)
	require.ErrorIs(t, r.topKey(jobsLine, 3), ErrMarkers)
}

func Test_layout_verify(t *testing.T) {
	t.Parallel()
	none := span{-1, -1}
	lines := strings.SplitAfter("on:\n# b\n  push:\n# e\n# b\nconcurrency: a\n# e\n# b\nrun-name: x\n# e\njobs:\n", "\n")
	require.NoError(t, layout{on: span{1, 3}, concurrency: span{4, 6}, title: span{7, 9}}.verify(lines))
	require.NoError(t, layout{on: none, concurrency: none, title: none}.verify(lines), "印が無い")
	for name, l := range map[string]layout{
		"on と concurrency の重なり": {on: span{1, 4}, concurrency: span{3, 6}, title: none},
		"on の中の知らない key":        {on: span{1, 6}, concurrency: none, title: none},
		"concurrency が囲む on":    {on: none, concurrency: span{1, 6}, title: none},
		"concurrency と題の重なり":    {on: none, concurrency: span{4, 8}, title: span{7, 9}},
		"題が囲む concurrency":      {on: none, concurrency: none, title: span{4, 9}},
	} {
		t.Run(name+"は ErrMarkers", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, l.verify(lines), ErrMarkers)
		})
	}
	blank := strings.SplitAfter("on:\n# b\n\n# b\n\n# e\n\n# e\njobs:\n", "\n")
	for name, l := range map[string]layout{
		"on と題":            {on: span{1, 5}, concurrency: none, title: span{3, 7}},
		"on と concurrency": {on: span{1, 5}, concurrency: span{3, 7}, title: none},
		"題と concurrency":   {on: none, concurrency: span{3, 7}, title: span{1, 5}},
	} {
		t.Run(name+"の区間は、中が空でも重なれば ErrMarkers", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, l.verify(blank), ErrMarkers)
		})
	}
}

func Test_span_overlaps(t *testing.T) {
	t.Parallel()
	assert.True(t, span{0, 3}.overlaps(span{2, 5}))
	assert.True(t, span{2, 5}.overlaps(span{0, 3}))
	assert.False(t, span{0, 2}.overlaps(span{3, 5}))
	assert.False(t, span{-1, -1}.overlaps(span{0, 3}))
	assert.False(t, span{0, 3}.overlaps(span{-1, -1}))
}

func TestParseTitle(t *testing.T) {
	t.Parallel()

	t.Run("番号と base を読む", func(t *testing.T) {
		t.Parallel()
		n, base, ok := ParseTitle("pr=2626 base=release/v1.0.0 action=ready_for_review")
		assert.True(t, ok)
		assert.Equal(t, 2626, n)
		assert.Equal(t, "release/v1.0.0", base)
	})

	for name, title := range map[string]string{
		"空":            "",
		"workflow の名前": "Go Test",
		"action が無い":   "pr=1 base=main",
		"base が空":      "pr=1 base= action=opened",
		"番号が0":         "pr=0 base=main action=opened",
		"番号の前に0が付く":    "pr=01 base=main action=opened",
		"番号が大きすぎる":     "pr=99999999999999999999 base=main action=opened",
		"前に字が在る":       "x pr=1 base=main action=opened",
		"後ろに字が在る":      "pr=1 base=main action=opened x",
		"後ろに改行が在る":     "pr=1 base=main action=opened\n",
	} {
		t.Run(name+"なら読まない", func(t *testing.T) {
			t.Parallel()
			_, _, ok := ParseTitle(title)
			assert.False(t, ok)
		})
	}

	t.Run("生成する run-name の format が作る題を読める", func(t *testing.T) {
		t.Parallel()
		_, rest, ok := strings.Cut(runTitle, "format('")
		require.True(t, ok)
		format, _, ok := strings.Cut(rest, "', github.event.pull_request.number, github.base_ref, github.event.action)")
		require.True(t, ok)
		n, base, ok := ParseTitle(strings.NewReplacer("{0}", "7", "{1}", "hotfix/x", "{2}", "synchronize").Replace(format))
		assert.True(t, ok)
		assert.Equal(t, 7, n)
		assert.Equal(t, "hotfix/x", base)
	})
}

func Test_content(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]struct {
		body  string
		depth int
	}{"  a: 1\n": {"a: 1", 2}, "a:": {"a:", 0}, "   \n": {"", 3}, "\n": {"", 0}, "    # c\n": {"", 0}} {
		body, depth := content(line)
		assert.Equal(t, want.body, body, line)
		assert.Equal(t, want.depth, depth, line)
	}
}

func Test_union(t *testing.T) {
	t.Parallel()
	a := make([]string, 1, 4)
	a[0] = "a"
	assert.Equal(t, []string{"a", "c", "b"}, union(a, []string{"c", "a", "b", "c"}))
	assert.Equal(t, []string{"a", "", "", ""}, a[:4], "渡した配列へ書かない")
}

func TestStartsOnPullRequest(t *testing.T) {
	t.Parallel()
	for base, want := range map[string]bool{checksdecl.BaseLine: true, checksdecl.BaseDeploy: false} {
		got, err := StartsOnPullRequest(check("a", func(c *checksdecl.Check) { c.Bases = []string{base} }), branches())
		require.NoError(t, err)
		assert.Equal(t, want, got, base)
	}
	_, err := StartsOnPullRequest(check("a", func(c *checksdecl.Check) { c.PlanEnv = "none" }), branches())
	require.ErrorIs(t, err, checksdecl.ErrPlanEnv)
}

func Test_lineBranches(t *testing.T) {
	t.Parallel()
	got, err := lineBranches(check("a", func(c *checksdecl.Check) {
		c.Paths = []string{"x"}
		c.Select = checksdecl.SelectRemoval
	}), branches())
	require.NoError(t, err)
	assert.Equal(t, []string{"release/**", "hotfix/**"}, got, "paths と select は宛先に効かない")
}

func Test_globs(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"release/**"}, globs([]string{"release/"}))
}

func Test_trigger_render(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "  push:\n    branches:\n      - 'it''s'\n", trigger{event: Push, branches: []string{"it's"}}.render())
}

func Test_concurrency(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "concurrency:\n  group: a-${{ github.workflow }}-${{ (github.event_name == 'pull_request' || github.event_name == 'push') && github.ref || github.run_id }}${{ inputs.v && '-v' || '' }}\n  cancel-in-progress: true\n", concurrency("a.yaml", "v"))
}

// remover:begin

func Test_addVariants(t *testing.T) {
	t.Parallel()

	t.Run("取り除いた後の木の検査が無い宣言では何も足さない", func(t *testing.T) {
		t.Parallel()
		got := map[string]string{}
		require.NoError(t, addVariants(got, decl(check("a", nil))))
		assert.Empty(t, got)
	})

	t.Run("取り除いた後の木でも呼ぶ検査だけが、その入力で分かれる", func(t *testing.T) {
		t.Parallel()
		cs := []checksdecl.Check{check("a", nil)}
		for name := range removedtree.Excluded {
			cs = append(cs, check(name, nil))
		}
		got := map[string]string{}
		require.NoError(t, addVariants(got, decl(cs...)))
		assert.Equal(t, map[string]string{"a.yaml": removedtree.Input}, got)

		rendered, err := Render(decl(cs...), branches(), Events())
		require.NoError(t, err)
		for file, r := range rendered {
			assert.Equal(t, file == "a.yaml", strings.Contains(r.Concurrency, "inputs."+removedtree.Input), file)
		}
	})
}

// remover:end

const (
	bare   = "name: X\n\non:\n  workflow_call:\n\npermissions:\n  contents: read\n\n# jobs の説明\njobs:\n  a: {}\n"
	marked = "name: X\n" + TitleBeginMarker + "\nrun-name: x\n" + TitleEndMarker + "\n\non:\n" + BeginMarker + "\n  push:\n" + EndMarker + "\n  workflow_call:\n\npermissions:\n  contents: read\n\n" +
		ConcurrencyBeginMarker + "\nconcurrency:\n  group: a\n" + ConcurrencyEndMarker + "\n\n# jobs の説明\njobs:\n  a: {}\n"
)

var body = Regions{On: "  push:\n", Title: "run-name: x\n", Concurrency: "concurrency:\n  group: a\n"}

var broken = map[string]string{
	"end の無い on の begin":             strings.Replace(marked, EndMarker+"\n", "", 1),
	"begin の無い on の end":             strings.Replace(marked, BeginMarker+"\n", "", 1),
	"end の無い concurrency の begin":    strings.Replace(marked, ConcurrencyEndMarker+"\n", "", 1),
	"2組目の on":                        strings.Replace(marked, EndMarker+"\n", EndMarker+"\n"+BeginMarker+"\n"+EndMarker+"\n", 1),
	"on: の外の on の印":                  strings.Replace(bare, "  contents: read\n", "  contents: read\n"+BeginMarker+"\n"+EndMarker+"\n", 1),
	"字下げの違う印":                        strings.Replace(marked, BeginMarker, "  "+BeginMarker, 1),
	"後ろに字面の続く印":                      strings.Replace(marked, BeginMarker, BeginMarker+" x", 1),
	"on: が無い":                        strings.Replace(marked, "on:\n", "", 1),
	"jobs: が無い":                      strings.Replace(marked, "jobs:\n", "", 1),
	"CRLF の印":                        strings.Replace(marked, BeginMarker+"\n", BeginMarker+"\r\n", 1),
	"交差した印":                          strings.NewReplacer(EndMarker+"\n", ConcurrencyBeginMarker+"\n"+EndMarker+"\n", ConcurrencyBeginMarker+"\n", "").Replace(marked),
	"jobs: を囲む concurrency の印":       strings.Replace(marked, ConcurrencyEndMarker+"\n\n# jobs の説明\njobs:\n  a: {}\n", "jobs:\n  a: {}\n"+ConcurrencyEndMarker+"\n", 1),
	"ほかのイベントを囲む on の印":               strings.Replace(marked, EndMarker+"\n  workflow_call:\n", "  workflow_call:\n"+EndMarker+"\n", 1),
	"値を挟まずに交差した印":                    "name: X\non:\n" + BeginMarker + "\n  push:\n" + ConcurrencyBeginMarker + "\n" + EndMarker + "\nconcurrency: a\n" + ConcurrencyEndMarker + "\njobs:\n",
	"concurrency の区間が on の区間を囲む":     "name: X\n" + ConcurrencyBeginMarker + "\non:\n" + BeginMarker + "\n  push:\n" + EndMarker + "\nconcurrency: a\n" + ConcurrencyEndMarker + "\njobs:\n",
	"concurrency の区間が on の区間の中から始まる": "name: X\non:\n" + ConcurrencyBeginMarker + "\n" + BeginMarker + "\n  push:\n" + EndMarker + "\nconcurrency: a\n" + ConcurrencyEndMarker + "\njobs:\n",
	"on の区間が concurrency の区間を囲む":     "name: X\non:\n" + BeginMarker + "\n" + ConcurrencyBeginMarker + "\n" + ConcurrencyEndMarker + "\n  push:\n" + EndMarker + "\njobs:\n",
	"ほかのイベントの子から始まる on の区間":          "name: X\non:\n  workflow_call:\n" + BeginMarker + "\n    inputs: {}\n  push:\n" + EndMarker + "\njobs:\n",
	"on の区間の値の続きが印の外に在る":             strings.Replace(marked, EndMarker+"\n", EndMarker+"\n\n    # c\n    paths: [x]\n", 1),
	"concurrency の値の続きが印の外に在る":       strings.Replace(marked, ConcurrencyEndMarker+"\n", ConcurrencyEndMarker+"\n  cancel-in-progress: false\n", 1),
	"jobs: が2つ":                      marked + "jobs:\n",
	"on: が2つ":                        marked + "on:\n",
	"name: が2つ":                      marked + "name: Y\n",
	"2組目の題":                          strings.Replace(marked, TitleEndMarker+"\n", TitleEndMarker+"\n"+TitleBeginMarker+"\n"+TitleEndMarker+"\n", 1),
	"end の無い題の begin":                strings.Replace(marked, TitleEndMarker+"\n", "", 1),
	"begin の無い題の end":                strings.Replace(marked, TitleBeginMarker+"\n", "", 1),
	"題の区間に知らない key":                  strings.Replace(marked, "run-name: x\n", "run-name: x\nenv: {}\n", 1),
	"題の値の続きが印の外に在る":                  strings.Replace(marked, TitleEndMarker+"\n", TitleEndMarker+"\n  y\n", 1),
	"題の区間が on の区間を囲む":                strings.NewReplacer(TitleEndMarker+"\n", "", "\n  workflow_call:", "\n"+TitleEndMarker+"\n  workflow_call:").Replace(marked),
}

var halves = map[string]string{
	"on":               strings.Replace(marked, ConcurrencyBeginMarker+"\nconcurrency:\n  group: a\n"+ConcurrencyEndMarker+"\n\n", "", 1),
	"concurrency":      strings.Replace(marked, BeginMarker+"\n  push:\n"+EndMarker+"\n", "", 1),
	"on と concurrency": strings.Replace(marked, TitleBeginMarker+"\nrun-name: x\n"+TitleEndMarker+"\n", "", 1),
}

func Test_locate(t *testing.T) {
	t.Parallel()

	t.Run("印の無い本文は、name: と on: と jobs: の位置だけを持つ", func(t *testing.T) {
		t.Parallel()
		got, err := locate(strings.SplitAfter(bare, "\n"))
		require.NoError(t, err)
		assert.Equal(t, layout{nameAt: 0, onAt: 2, jobsAt: 9, on: span{-1, -1}, title: span{-1, -1}, concurrency: span{-1, -1}}, got)
	})

	for name, src := range broken {
		t.Run(name+"なら失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := locate(strings.SplitAfter(src, "\n"))
			require.ErrorIs(t, err, ErrMarkers)
		})
	}
}

func Test_span_mark(t *testing.T) {
	t.Parallel()
	s := span{-1, -1}
	assert.False(t, s.mark("e", 0, "b", "e", true))
	assert.False(t, s.mark("b", 1, "b", "e", false))
	assert.True(t, s.mark("b", 2, "b", "e", true))
	assert.True(t, s.mark("e", 3, "b", "e", true))
	assert.False(t, s.mark("e", 4, "b", "e", true))
	assert.Equal(t, span{2, 3}, s)
}

func Test_span_open(t *testing.T) {
	t.Parallel()
	assert.True(t, span{0, -1}.open())
	assert.False(t, span{-1, -1}.open())
	assert.False(t, span{0, 1}.open())
}

func Test_span_absent(t *testing.T) {
	t.Parallel()
	assert.True(t, span{-1, -1}.absent())
	assert.False(t, span{0, 1}.absent())
}

func Test_span_enclosed(t *testing.T) {
	t.Parallel()
	lines := strings.SplitAfter("b\n  push:\n    x: 1\n# e\n\n# c\n  y:\n", "\n")
	require.NoError(t, span{0, 3}.enclosed(lines, 2, "push"))
	require.NoError(t, span{-1, -1}.enclosed(lines, 2))
	require.NoError(t, span{0, 4}.enclosed(strings.SplitAfter("b\n\n# c\n  push:\n# e\n", "\n"), 2, "push"), "区間の中の空行とコメント")
	require.ErrorIs(t, span{0, 3}.enclosed(lines, 2, "pull_request"), ErrMarkers, "知らない key")
	require.ErrorIs(t, span{0, 3}.enclosed(lines, 4, "push", "x"), ErrMarkers, "浅い key")
	require.ErrorIs(t, span{0, 2}.enclosed(strings.SplitAfter("b\n  push:\n# e\n   z: 1\n", "\n"), 2, "push"), ErrMarkers, "印の外の続き")
}

func TestHasMarker(t *testing.T) {
	t.Parallel()
	assert.False(t, HasMarker([]byte(bare)))
	assert.True(t, HasMarker([]byte("    "+ConcurrencyEndMarker)))
	assert.True(t, HasMarker([]byte("x "+EndMarker)))
}

func TestOnRegion(t *testing.T) {
	t.Parallel()

	t.Run("印の行の位置を1起点で返す", func(t *testing.T) {
		t.Parallel()
		begin, end, ok, err := OnRegion([]byte(marked))
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, [2]int{7, 9}, [2]int{begin, end})
	})

	t.Run("印が1つも無ければ、on: の無い本文でも誤りにしない", func(t *testing.T) {
		t.Parallel()
		_, _, ok, err := OnRegion([]byte("a: b\n"))
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("印の対が崩れていれば失敗する", func(t *testing.T) {
		t.Parallel()
		_, _, _, err := OnRegion([]byte(broken["2組目の on"]))
		require.ErrorIs(t, err, ErrMarkers)
	})
}

func TestExtract(t *testing.T) {
	t.Parallel()

	t.Run("3つの区間の本文を返す", func(t *testing.T) {
		t.Parallel()
		got, err := Extract([]byte(marked))
		require.NoError(t, err)
		assert.Equal(t, body, got)
	})

	t.Run("印が1つも無いことを、崩れた印と区別する", func(t *testing.T) {
		t.Parallel()
		_, err := Extract([]byte(bare))
		require.ErrorIs(t, err, ErrNoMarkers)
		require.NotErrorIs(t, err, ErrMarkers)
	})

	for name, src := range halves {
		t.Run(name+"の区間だけなら失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := Extract([]byte(src))
			require.ErrorIs(t, err, ErrMarkers)
		})
	}

	for name, src := range broken {
		t.Run(name+"なら失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := Extract([]byte(src))
			require.ErrorIs(t, err, ErrMarkers)
		})
	}
}

func TestReplace(t *testing.T) {
	t.Parallel()

	t.Run("印が無ければ、name: と on: の直後と jobs: の説明の前に印ごと置き、2度目は変えない", func(t *testing.T) {
		t.Parallel()
		got, err := Replace([]byte(bare), body)
		require.NoError(t, err)
		assert.Equal(t, marked, string(got))
		again, err := Replace(got, body)
		require.NoError(t, err)
		assert.Equal(t, marked, string(again))
	})

	for name, src := range halves {
		t.Run(name+"の区間だけが在れば、欠けた方だけを置く", func(t *testing.T) {
			t.Parallel()
			got, err := Replace([]byte(src), body)
			require.NoError(t, err)
			assert.Equal(t, marked, string(got))
		})
	}

	for name, src := range broken {
		t.Run(name+"なら書き換えない", func(t *testing.T) {
			t.Parallel()
			_, err := Replace([]byte(src), body)
			require.ErrorIs(t, err, ErrMarkers)
		})
	}

	t.Run("空の区間へも置く", func(t *testing.T) {
		t.Parallel()
		empty, err := Replace([]byte(bare), Regions{})
		require.NoError(t, err)
		got, err := Replace(empty, body)
		require.NoError(t, err)
		assert.Equal(t, marked, string(got))
	})

	t.Run("印の間だけを置き換える", func(t *testing.T) {
		t.Parallel()
		got, err := Replace([]byte(marked), Regions{On: "  pull_request:\n", Title: "run-name: y\n", Concurrency: "concurrency: b\n"})
		require.NoError(t, err)
		assert.Equal(t, strings.NewReplacer("  push:\n", "  pull_request:\n", "run-name: x\n", "run-name: y\n", "concurrency:\n  group: a\n", "concurrency: b\n").Replace(marked), string(got))
	})

	for name, src := range map[string]string{
		"区間の外に同じイベントが在る":        strings.Replace(bare, "on:\n", "on:\n  push:\n", 1),
		"on: の子の字下げが4つ":         strings.Replace(bare, "  workflow_call:\n", "    workflow_call:\n", 1),
		"区間の外に concurrency が在る": "concurrency: z\n" + bare,
		"区間の外に run-name が在る":    "run-name: z\n" + bare,
	} {
		t.Run(name+"なら失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := Replace([]byte(src), body)
			require.ErrorIs(t, err, ErrPlace)
		})
	}

	t.Run("印が崩れていれば失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := Replace([]byte(broken["on: が無い"]), body)
		require.ErrorIs(t, err, ErrMarkers)
	})

	t.Run("題の区間の直後に jobs: が在っても、その間に concurrency の区間を置く", func(t *testing.T) {
		t.Parallel()
		title := TitleBeginMarker + "\nrun-name: x\n" + TitleEndMarker + "\n"
		on := "on:\n  " + strings.TrimSpace(BeginMarker) + "\n  push:\n  " + strings.TrimSpace(EndMarker) + "\n"
		for name, comment := range map[string]string{"コメントが無い": "", "コメントが在る": "# 説明\n"} {
			got, err := Replace([]byte(on+"name: X\n"+title+comment+"jobs:\n  a: {}\n"), body)
			require.NoError(t, err, name)
			assert.Equal(t, on+"name: X\n"+title+ConcurrencyBeginMarker+"\n"+body.Concurrency+ConcurrencyEndMarker+"\n\n"+comment+"jobs:\n  a: {}\n", string(got), name)
		}
	})

	t.Run("name: が無ければ、題の区間が既に在るときだけ置き換える", func(t *testing.T) {
		t.Parallel()
		_, err := Replace([]byte(strings.Replace(bare, "name: X\n", "", 1)), body)
		require.ErrorIs(t, err, ErrMarkers)
		src := strings.Replace(marked, "name: X\n", "", 1)
		got, err := Replace([]byte(src), body)
		require.NoError(t, err)
		assert.Equal(t, src, string(got))
	})
}

// FuzzExtract は、どの入力でも panic しないことと、読めた本文を Replace で置き直しても変わらないこと、Replace が書いた本文から
// 置いた区間を読み戻せることを固定する。
func FuzzExtract(f *testing.F) {
	f.Add(bare)
	f.Add(marked)
	for _, m := range []map[string]string{broken, halves} {
		for _, s := range m {
			f.Add(s)
		}
	}
	f.Fuzz(func(t *testing.T, src string) {
		if r, err := Extract([]byte(src)); err == nil {
			if got, err := Replace([]byte(src), r); err == nil {
				assert.Equal(t, src, string(got))
			}
		}
		if got, err := Replace([]byte(src), body); err == nil {
			r, err := Extract(got)
			require.NoError(t, err)
			assert.Equal(t, body, r)
		}
	})
}
