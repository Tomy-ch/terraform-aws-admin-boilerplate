package main

import (
	"go/constant"
	"go/types"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/go/ssa"
)

// testWalker は、fixture の道具を tool fmt として解く walker を作ります。呼び手は analyzeMu を握る。
func testWalker(t *testing.T) *walker {
	t.Helper()
	g := fixtureProgram(t)
	g.argv = []string{"tool", "fmt"}
	g.callMemo = map[string]absVal{}
	g.closure = importClosure(g.mains["tool"])
	return &walker{g: g, seen: map[string]bool{}, sites: map[string]execSite{}, unresolved: map[string]bool{}}
}

// callIn は、fixture の関数 fn の中で、pred に当たる最初の呼び出しを返します。
func callIn(t *testing.T, g *goProgram, fn string, pred func(ssa.CallInstruction) bool) ssa.CallInstruction {
	t.Helper()
	f := g.mains["tool"].Func(fn)
	require.NotNil(t, f)
	for _, b := range f.Blocks {
		for _, ins := range b.Instrs {
			if c, ok := ins.(ssa.CallInstruction); ok && pred(c) {
				return c
			}
		}
	}
	require.Fail(t, "呼び出しが見つかりません")
	return nil
}

func Test_walker_push(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	w := testWalker(t)
	fn := w.g.mains["tool"].Func("command")
	w.push(&frame{fn: fn})
	w.push(&frame{fn: fn})
	assert.Len(t, w.queue, 1, "同じ frame は1回だけ")
	w.push(&frame{fn: fn, params: map[*ssa.Parameter]absVal{fn.Params[1]: constVal(constant.MakeString("x"))}})
	assert.Len(t, w.queue, 2, "束ねが違えば別の frame")
	w.push(&frame{fn: &ssa.Function{}})
	assert.Len(t, w.queue, 2, "本体の無い関数は辿らない")
}

func Test_walker_visit(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	w := testWalker(t)
	fn := w.g.mains["tool"].Func("command")
	w.visit(&frame{fn: fn, params: map[*ssa.Parameter]absVal{fn.Params[1]: constVal(constant.MakeString("lint"))}})
	var names []string
	for _, s := range w.sites {
		names = append(names, s.Names...)
	}
	assert.Equal(t, []string{"tflint"}, names, "到達する基本ブロックの起動だけ")
}

func Test_walker_call(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	w := testWalker(t)
	g := w.g
	ev := newEvaluator(g, &frame{fn: g.mains["tool"].Func("run")})

	t.Run("interface の呼び出しは実装を辿る", func(t *testing.T) {
		w.queue = nil
		w.call(ev, callIn(t, g, "run", func(c ssa.CallInstruction) bool { return c.Common().IsInvoke() }))
		require.Len(t, w.queue, 1)
		assert.Equal(t, "Start", w.queue[0].fn.Name())
	})

	t.Run("組み込みは辿らない", func(t *testing.T) {
		w.queue = nil
		w.call(ev, callIn(t, g, "run", func(c ssa.CallInstruction) bool { _, ok := c.Common().Value.(*ssa.Builtin); return ok }))
		assert.Empty(t, w.queue)
	})

	t.Run("exec の API は記録する", func(t *testing.T) {
		w.sites = map[string]execSite{}
		w.call(ev, callIn(t, g, "run", func(c ssa.CallInstruction) bool {
			f := c.Common().StaticCallee()
			return f != nil && funcName(f) == "os/exec.Command"
		}))
		assert.Len(t, w.sites, 1)
	})
}

func Test_walker_enter(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	w := testWalker(t)
	g := w.g
	ev := newEvaluator(g, &frame{fn: g.mains["tool"].Func("run")})
	w.enter(ev, funcVal{fn: g.mains["tool"].Func("runAWS")}, []ssa.Value{ssa.NewConst(constant.MakeString("aws"), types.Typ[types.String])}, false)
	require.Len(t, w.queue, 1)
	for _, v := range w.queue[0].params {
		assert.Contains(t, v.consts, `"aws"`, "引数を束ねる")
	}
	w.queue = nil
	os := g.prog.ImportedPackage("os")
	require.NotNil(t, os)
	w.enter(ev, funcVal{fn: os.Func("Exit")}, nil, false)
	assert.Empty(t, w.queue, "module の外の関数は辿らない")
}

func Test_walker_enterBySig(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	w := testWalker(t)
	g := w.g
	hook := g.prog.ImportedPackage(modulePath + "/lib/hook")
	require.NotNil(t, hook)
	run := hook.Func("Run")
	var call ssa.CallInstruction
	for _, b := range run.Blocks {
		for _, ins := range b.Instrs {
			if c, ok := ins.(ssa.CallInstruction); ok && c.Common().StaticCallee() == nil && !c.Common().IsInvoke() {
				call = c
			}
		}
	}
	require.NotNil(t, call)
	w.enterBySig(newEvaluator(g, &frame{fn: run}), call)
	assert.Len(t, w.unresolved, 1, "解けない呼び出しの位置を記録する")
	var names []string
	for _, fr := range w.queue {
		names = append(names, fr.fn.Name())
	}
	assert.Contains(t, names, "Opa", "signature の合う import の閉包の関数を辿る")
	assert.NotContains(t, names, "Leak", "ほかの道具の関数は辿らない")
}

func Test_walker_enterCallbacks(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	w := testWalker(t)
	g := w.g
	ev := newEvaluator(g, &frame{fn: g.mains["tool"].Func("run")})
	w.enterCallbacks(ev, []ssa.Value{g.mains["tool"].Func("gitA"), ssa.NewConst(constant.MakeString("x"), types.Typ[types.String])})
	require.Len(t, w.queue, 1, "関数値に解ける引数だけを辿る")
	assert.Equal(t, "gitA", w.queue[0].fn.Name())
	assert.Empty(t, w.queue[0].params, "引数を束ねない")
}

func Test_walker_record(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	w := testWalker(t)
	g := w.g
	fn := g.mains["tool"].Func("run")
	ev := newEvaluator(g, &frame{fn: fn})
	c := callIn(t, g, "run", func(c ssa.CallInstruction) bool {
		f := c.Common().StaticCallee()
		return f != nil && funcName(f) == "os/exec.Command"
	})
	w.record(ev, c, c.Common().Args, 0)
	w.record(ev, c, c.Common().Args, 0)
	require.Len(t, w.sites, 1, "同じ位置と名前は1件")
	for _, s := range w.sites {
		assert.Empty(t, s.Names, "args[1] は解けない")
		assert.True(t, s.Search)
		assert.Equal(t, "tool.run", s.Fn)
	}
}

func Test_walker_unresolvedCall(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	w := testWalker(t)
	g := w.g
	hook := g.prog.ImportedPackage(modulePath + "/lib/hook")
	require.NotNil(t, hook)
	var call ssa.CallInstruction
	for _, b := range hook.Func("Run").Blocks {
		for _, ins := range b.Instrs {
			if c, ok := ins.(ssa.CallInstruction); ok && c.Common().StaticCallee() == nil && !c.Common().IsInvoke() {
				call = c
			}
		}
	}
	require.NotNil(t, call)
	w.unresolvedCall(call)
	assert.Len(t, w.unresolved, 1)
}

func Test_walker_implementations(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	w := testWalker(t)
	starter := w.g.mains["tool"].Type("starter").Type().Underlying().(*types.Interface)
	fns := w.implementations(starter.Method(0))
	require.Len(t, fns, 1)
	assert.Equal(t, "Start", fns[0].Name())
}

func Test_funcName(t *testing.T) {
	g := fixtureProgram(t)
	assert.Equal(t, modulePath+"/g/tool.command", funcName(g.mains["tool"].Func("command")))
	assert.Empty(t, funcName(&ssa.Function{}), "package の無い関数")
}

func Test_trimPos(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "scripts/x/y.go:1:2", trimPos("/home/r/scripts/x/y.go:1:2"))
	assert.Equal(t, "other.go:1", trimPos("other.go:1"))
}

func Test_shortFn(t *testing.T) {
	g := fixtureProgram(t)
	assert.Equal(t, "tool.command", shortFn(g.mains["tool"].Func("command")))
	assert.Empty(t, shortFn(nil))
	m := g.prog.MethodValue(g.prog.MethodSets.MethodSet(g.mains["tool"].Type("gitStarter").Type()).Lookup(g.mains["tool"].Pkg, "Start"))
	assert.Equal(t, "(tool.gitStarter).Start", shortFn(m), "受け手の型からも module の path を外す")
	hook := g.prog.ImportedPackage(modulePath + "/lib/hook")
	require.NotNil(t, hook)
	assert.Equal(t, "lib/hook.Register", shortFn(hook.Func("Register")), "lib は区分でないので lib/ を残す")
}

func Test_trimGroup(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ in, want string }{
		"道具の関数は区分を外す":                 {"scripts/aws/tf-local.appliedCommand", "tf-local.appliedCommand"},
		"無名関数も同じ":                     {"scripts/aws/tf-local.run$1", "tf-local.run$1"},
		"値の受け手":                       {"(scripts/aws/tf-local.step).run", "(tf-local.step).run"},
		"ポインタの受け手":                    {"(*scripts/aws/tf-local.step).run", "(*tf-local.step).run"},
		"lib の package は残す":           {"scripts/lib/hook.Register", "lib/hook.Register"},
		"lib の下の2段の package の途中を削らない": {"scripts/lib/toolrun/tooltest.F", "lib/toolrun/tooltest.F"},
		"lib の下の2段の受け手も削らない":          {"(*scripts/lib/toolrun/tooltest.T).M", "(*lib/toolrun/tooltest.T).M"},
		"module の外の関数はそのまま":           {"os/exec.Command", "os/exec.Command"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, trimGroup(tc.in))
		})
	}
}
