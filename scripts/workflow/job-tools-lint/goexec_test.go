package main

import (
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"

	"scripts/lib/testenv"
)

// fixtureTool は、このリポジトリの道具と同じ形（main が run(os.Args[1:], deps) を呼び、run が args[0] で振り分け、外部の
// 起動を struct の関数値の field で受ける）を持つ道具です。
const fixtureTool = `package main

import (
	"context"
	"os"
	"os/exec"
	"syscall"

	"scripts/lib/hook"
)

type runner struct {
	tool func(ctx context.Context, step string) *exec.Cmd
}

func command(ctx context.Context, step string) *exec.Cmd {
	switch step {
	case "fmt":
		return exec.CommandContext(ctx, "terraform", "fmt")
	case "lint":
		return exec.CommandContext(ctx, "tflint")
	}
	return nil
}

func main() { os.Exit(run(os.Args[1:], runner{tool: command})) }

func run(args []string, r runner) int {
	if len(args) == 0 {
		return 2
	}
	switch args[0] {
	case "fmt":
		_ = r.tool(context.Background(), "fmt")
	case "lint":
		_ = r.tool(context.Background(), "lint")
	case "aws":
		runAWS("aws")
	case "dyn":
		_ = exec.Command(args[1])
	case "opaque":
		hook.Run()
	case "self":
		_ = syscall.Exec(os.Args[0], os.Args, nil)
	case "pair":
		_, c := pair()
		c()
	case "iface":
		var s starter = gitStarter{}
		s.Start()
	case "mixed":
		reg.f()
	case "copied":
		rel.g()
	case "typed":
		tc.h()
	case "twogit":
		gitA()
		gitB()
	}
	return 2
}

// hooks の field には、既知の関数（noop）と、引数で受けた関数（setHook）の両方が入る。
type hooks struct{ f func() }

var reg = hooks{f: noop}

func noop() {}

func setHook(f func()) { reg.f = f }

func init() { setHook(hook.Opa) }

// relay の field には、hooks の field の写しが入る。写し元に後から入る値は、索引の1回の走査では運べない。
type relay struct{ g func() }

var rel = relay{g: noop}

func init() { rel.g = reg.f }

// typedCopy の field には、名前つきの関数型に変換した hooks の field の写しが入る（SSA の ChangeType を経る）。
type Hook func()

type typedCopy struct{ h Hook }

var tc = typedCopy{h: Hook(noop)}

func init() { tc.h = Hook(reg.f) }

func gitA() { _ = exec.Command("git", "a") }

func gitB() { _ = exec.Command("git", "b") }

func runAWS(bin string) {
	f := func() { _, _ = exec.LookPath(bin) }
	f()
}

func pair() (int, func()) { return 0, func() { _ = exec.Command("docker") } }

type starter interface{ Start() }

type gitStarter struct{}

func (gitStarter) Start() { _ = exec.Command("git", "status") }
`

// fixtureHook は、関数値を外から受けて呼ぶ lib です。呼ぶ値は解けない（取りこぼさない過大近似の対象）。
const fixtureHook = `package hook

import "os/exec"

var hooks []func()

func Register(f func()) { hooks = append(hooks, f) }

func Run() {
	for _, h := range hooks {
		h()
	}
}

func Opa() { _ = exec.Command("opa", "version") }
`

// fixtureOther は、別の道具です。その関数は fixture の道具の過大近似に入らない（import の閉包の外）。
const fixtureOther = `package main

import "os/exec"

func main() { _ = exec.Command("other-only") }

func Leak() { _ = exec.Command("other-leak") }
`

var (
	fixtureDir  string
	fixtureOnce sync.Once
	fixtureProg *goProgram
	fixtureErr  error
)

// fixtureProgram は、fixture の module を1回だけ組みます。go/packages の読み込みが重いので、テストの間で共有する。共有した
// goProgram は、解くたびに argv・memo・閉包を入れ替え、SSA の method も遅れて組まれるので、これを使うテストは t.Parallel を
// 宣言せず、順に走らせる。
func fixtureProgram(t *testing.T) *goProgram {
	t.Helper()
	fixtureOnce.Do(func() {
		dir, err := os.MkdirTemp("", "job-tools-lint-gofixture-*")
		if err != nil {
			fixtureErr = err
			return
		}
		fixtureDir = dir
		files := map[string]string{
			"go.mod":           "module " + modulePath + "\n\ngo 1.22\n",
			"g/tool/main.go":   fixtureTool,
			"lib/hook/hook.go": fixtureHook,
			"g/other/main.go":  fixtureOther,
		}
		for p, c := range files {
			full := filepath.Join(dir, p)
			if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
				fixtureErr = err
				return
			}
			if err := os.WriteFile(full, []byte(c), 0o600); err != nil {
				fixtureErr = err
				return
			}
		}
		fixtureProg, fixtureErr = loadGoProgram(dir, []string{"tool", "other"})
	})
	require.NoError(t, fixtureErr)
	return fixtureProg
}

var analyzeMu sync.Mutex

func analyzeNames(t *testing.T, args ...string) (map[string]bool, goResult) {
	t.Helper()
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	res, err := fixtureProgram(t).analyze("tool", args)
	require.NoError(t, err)
	out := map[string]bool{}
	for _, s := range res.Sites {
		if !s.Search {
			continue
		}
		for _, n := range s.Names {
			out[n] = true
		}
		if len(s.Names) == 0 {
			out["?"+s.Fn] = true
		}
	}
	return out, res
}

func Test_goProgram_analyze(t *testing.T) {
	cases := map[string]struct {
		sub  string
		want []string
	}{
		"field の関数値と定数の段で枝を絞る":              {"fmt", []string{"terraform"}},
		"別のサブコマンドは別の枝":                      {"lint", []string{"tflint"}},
		"closure の自由変数に引数の定数を束ねる":           {"aws", []string{"aws"}},
		"名前が解けない起動は、名前の無い起動として返す":           {"dyn", []string{"?tool.run"}},
		"複数の戻り値の closure を辿る":               {"pair", []string{"docker"}},
		"interface の method を module の型で解く": {"iface", []string{"git"}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, _ := analyzeNames(t, tc.sub)
			assert.Equal(t, tc.want, sortedKeys(got))
		})
	}

	t.Run("サブコマンドを決めなければ、全部の枝を辿る", func(t *testing.T) {
		got, _ := analyzeNames(t)
		for _, n := range []string{"terraform", "tflint", "aws", "docker", "git", "opa"} {
			assert.True(t, got[n], n)
		}
	})

	// 退化した入力: 関数値を解けない呼び出し（外から登録された hook）。signature の合う import の閉包の全部の関数を
	// 辿るので、その先の起動（opa）を取りこぼさない。ほかの道具の関数（other-leak）は辿らない。
	t.Run("解けない関数値の先の起動を取りこぼさない", func(t *testing.T) {
		got, res := analyzeNames(t, "opaque")
		assert.True(t, got["opa"], "signature の合う関数の起動")
		assert.False(t, got["other-leak"], "import の閉包の外")
		assert.False(t, got["other-only"])
		assert.NotEmpty(t, res.Unresolved, "解けない呼び出しの位置を返す")
	})

	// 退化した入力: 同じ field に既知の関数と解けない関数の両方が入る。既知の候補だけで閉じず、signature の合う全部の
	// 関数を辿るので、解けない側の先の起動（opa）を取りこぼさない。
	t.Run("既知と解けない値が混ざる field の先の起動を取りこぼさない", func(t *testing.T) {
		got, _ := analyzeNames(t, "mixed")
		assert.True(t, got["opa"])
	})

	t.Run("field から field へ写した関数値の先の起動を取りこぼさない", func(t *testing.T) {
		got, _ := analyzeNames(t, "copied")
		assert.True(t, got["opa"])
	})

	t.Run("型の変換を経た field の写しの先の起動を取りこぼさない", func(t *testing.T) {
		got, _ := analyzeNames(t, "typed")
		assert.True(t, got["opa"])
	})

	t.Run("syscall.Exec は PATH を探さない", func(t *testing.T) {
		_, res := analyzeNames(t, "self")
		var found bool
		for _, s := range res.Sites {
			if strings.Contains(s.Pos, "g/tool/main.go") && !s.Search {
				found = true
			}
		}
		assert.True(t, found)
	})

	t.Run("無い道具", func(t *testing.T) {
		analyzeMu.Lock()
		defer analyzeMu.Unlock()
		_, err := fixtureProgram(t).analyze("missing", nil)
		require.ErrorIs(t, err, errGoExec)
	})
}

func Test_loadGoProgram(t *testing.T) {
	g := fixtureProgram(t)
	assert.Contains(t, g.mains, "tool")
	assert.NotEmpty(t, g.module)

	t.Run("main でない package は落ちる", func(t *testing.T) {
		_ = g
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+modulePath+"\n\ngo 1.22\n"), 0o600))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "g", "notmain"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "g", "notmain", "p.go"), []byte("package notmain\n"), 0o600))
		_, err := loadGoProgram(dir, []string{"notmain"})
		require.ErrorIs(t, err, errGoExec)
		assert.Contains(t, err.Error(), "main package ではありません", "置き場は引けて、main でないことで落ちる")
	})

	t.Run("読めない package は落ちる", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+modulePath+"\n\ngo 1.22\n"), 0o600))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "g", "bad"), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "g", "bad", "main.go"), []byte("package main\nfunc main() { undefined() }\n"), 0o600))
		_, err := loadGoProgram(dir, []string{"bad"})
		require.ErrorIs(t, err, errGoExec)
		assert.Contains(t, err.Error(), "undefined", "置き場は引けて、読み込みの誤りで落ちる")
	})
}

func Test_constVal(t *testing.T) {
	t.Parallel()
	v := constVal(constant.MakeString("x"))
	assert.False(t, v.unknown)
	assert.Len(t, v.consts, 1)
}

func Test_absVal_key(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "?", unknownVal.key())
	a := union(constVal(constant.MakeString("b")), constVal(constant.MakeString("a")))
	b := union(constVal(constant.MakeString("a")), constVal(constant.MakeString("b")))
	assert.Equal(t, a.key(), b.key(), "順に依らない")
	assert.NotEqual(t, absVal{argv: &argvVal{elems: []string{"x"}}}.key(), absVal{argv: &argvVal{elems: []string{"x"}, open: true}}.key())
}

func Test_union(t *testing.T) {
	t.Parallel()
	s := constVal(constant.MakeString("a"))
	assert.Len(t, union(s, constVal(constant.MakeString("b"))).consts, 2)
	assert.True(t, union(s, unknownVal).unknown, "不明が混ざれば不明")
	assert.True(t, union(s, absVal{funcs: []funcVal{{}}}).unknown, "定数と関数値の混在は不明")
	assert.True(t, union().unknown, "空は不明")
	assert.True(t, union(absVal{argv: &argvVal{}}).unknown)
}

func Test_inModule(t *testing.T) {
	t.Parallel()
	assert.True(t, inModule(modulePath))
	assert.True(t, inModule(modulePath+"/lib/x"))
	assert.False(t, inModule(modulePath+"x"))
	assert.False(t, inModule("os/exec"))
}

func Test_fieldKey(t *testing.T) {
	g := fixtureProgram(t)
	rt := g.mains["tool"].Type("runner").Type()
	assert.Equal(t, fieldKey(rt, 0), fieldKey(types.NewPointer(rt), 0), "ポインタは指す先の型で引く")
	assert.NotEqual(t, fieldKey(rt, 0), fieldKey(rt, 1))
}

func Test_goProgram_indexFieldFuncs(t *testing.T) {
	g := fixtureProgram(t)
	rt := g.mains["tool"].Type("runner").Type()
	fs := g.fieldFuncs[fieldKey(rt, 0)]
	require.NotEmpty(t, fs)
	var names []string
	for _, f := range fs {
		names = append(names, f.fn.Name())
	}
	assert.Contains(t, names, "command")
}

func Test_packageErrors(t *testing.T) {
	t.Parallel()
	require.NoError(t, packageErrors([]*packages.Package{{PkgPath: "a"}}))
	err := packageErrors([]*packages.Package{{
		PkgPath: "a",
		Errors:  []packages.Error{{Msg: "top"}},
		Imports: map[string]*packages.Package{"b": {PkgPath: "b", Errors: []packages.Error{{Msg: "dep"}}}},
	}})
	require.ErrorIs(t, err, errGoExec)
	assert.Contains(t, err.Error(), "top")
	assert.Contains(t, err.Error(), "dep", "依存の誤りも数える")
}

// fieldFuncNames は、field の索引を、field ごとの関数の名前の並びにします。
func fieldFuncNames(m map[string][]funcVal) map[string][]string {
	out := map[string][]string{}
	for k, fs := range m {
		for _, f := range fs {
			out[k] = append(out[k], f.fn.String())
		}
	}
	return out
}

func Test_goProgram_indexStore(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	g := fixtureProgram(t)
	// 読み込みのときと同じ空の索引・memo・閉包から、全部の命令を1つずつ索引に入れ直す。
	cp := *g
	cp.fieldFuncs = map[string][]funcVal{}
	cp.fieldUnknown = map[string]bool{}
	cp.callMemo = map[string]absVal{}
	cp.closure = nil
	cp.argv = nil
	for _, fn := range cp.module {
		ev := newEvaluator(&cp, &frame{fn: fn})
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				cp.indexStore(ev, ins)
			}
		}
	}
	assert.Equal(t, fieldFuncNames(g.fieldFuncs), fieldFuncNames(cp.fieldFuncs))
	assert.Equal(t, g.fieldUnknown, cp.fieldUnknown)
	assert.Contains(t, fieldFuncNames(cp.fieldFuncs)[fieldKey(g.mains["tool"].Type("runner").Type(), 0)], modulePath+"/g/tool.command", "関数を入れる field")
	assert.True(t, cp.fieldUnknown[fieldKey(g.mains["tool"].Type("relay").Type(), 0)], "field から field への写しは不明")
}

func Test_frame_key(t *testing.T) {
	g := fixtureProgram(t)
	fn := g.mains["tool"].Func("command")
	a := &frame{fn: fn, params: map[*ssa.Parameter]absVal{fn.Params[1]: constVal(constant.MakeString("fmt"))}}
	b := &frame{fn: fn, params: map[*ssa.Parameter]absVal{fn.Params[1]: constVal(constant.MakeString("lint"))}}
	assert.NotEqual(t, a.key(), b.key(), "束ねた引数ごとに別の frame")
	assert.Equal(t, a.key(), (&frame{fn: fn, params: a.params}).key())
}

func Test_newEvaluator(t *testing.T) {
	t.Parallel()
	e := newEvaluator(&goProgram{}, &frame{})
	assert.NotNil(t, e.memo)
	assert.NotNil(t, e.doing)
}

// evalIn は、fixture の関数 fn の中で、pred に当たる最初の値を、params を束ねて評価します。
func evalIn(t *testing.T, fn string, params map[int]absVal, pred func(ssa.Value) bool) absVal {
	t.Helper()
	return evalWith(t, fn, params, pred, (*evaluator).eval)
}

// evalWith は、evalIn と同じ値を見つけ、その評価を eval に任せます。
func evalWith(t *testing.T, fn string, params map[int]absVal, pred func(ssa.Value) bool, eval func(*evaluator, ssa.Value) absVal) absVal {
	t.Helper()
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	g := fixtureProgram(t)
	g.argv = []string{"tool", "fmt"}
	g.callMemo = map[string]absVal{}
	g.closure = importClosure(g.mains["tool"])
	f := g.mains["tool"].Func(fn)
	require.NotNil(t, f)
	fr := &frame{fn: f, params: map[*ssa.Parameter]absVal{}}
	for i, v := range params {
		fr.params[f.Params[i]] = v
	}
	e := newEvaluator(g, fr)
	for _, b := range f.Blocks {
		for _, ins := range b.Instrs {
			if v, ok := ins.(ssa.Value); ok && pred(v) {
				return eval(e, v)
			}
		}
	}
	require.Fail(t, "値が見つかりません")
	return unknownVal
}

func Test_evaluator_eval(t *testing.T) {
	argv := absVal{argv: &argvVal{elems: []string{"fmt"}, open: true}}
	got := evalIn(t, "run", map[int]absVal{0: argv}, func(v ssa.Value) bool {
		b, ok := v.(*ssa.BinOp)
		return ok && strings.Contains(b.String(), `"fmt"`)
	})
	v, ok := boolOf(got)
	require.True(t, ok, "args[0] == \"fmt\" は argv で決まる")
	assert.True(t, v)
}

func Test_evaluator_eval1(t *testing.T) {
	got := evalIn(t, "runAWS", map[int]absVal{0: constVal(constant.MakeString("aws"))}, func(v ssa.Value) bool { _, ok := v.(*ssa.MakeClosure); return ok })
	require.Len(t, got.funcs, 1, "closure は関数値")
	require.Len(t, got.funcs[0].free, 1)
	assert.Contains(t, got.funcs[0].free[0].consts, `"aws"`, "自由変数に束ねた値")
}

// strConst と intConst は、評価の単体のテストに渡す SSA の定数です。
func strConst(s string) *ssa.Const {
	return ssa.NewConst(constant.MakeString(s), types.Typ[types.String])
}

func intConst(n int64) *ssa.Const { return ssa.NewConst(constant.MakeInt64(n), types.Typ[types.Int]) }

// argvEvaluator は、引数 p に os.Args の列 elems（open なら後ろに不明な引数が続く）を束ねた evaluator を返します。
func argvEvaluator(elems []string, open bool) (*evaluator, *ssa.Parameter) {
	p := &ssa.Parameter{}
	fr := &frame{params: map[*ssa.Parameter]absVal{p: {argv: &argvVal{elems: elems, open: open}}}}
	return newEvaluator(&goProgram{}, fr), p
}

func Test_evaluator_evalMakeClosure(t *testing.T) {
	got := evalWith(t, "runAWS", map[int]absVal{0: constVal(constant.MakeString("aws"))}, func(v ssa.Value) bool { _, ok := v.(*ssa.MakeClosure); return ok },
		func(e *evaluator, v ssa.Value) absVal { return e.evalMakeClosure(v.(*ssa.MakeClosure)) })
	require.Len(t, got.funcs, 1, "closure は関数値")
	require.Len(t, got.funcs[0].free, 1)
	assert.Contains(t, got.funcs[0].free[0].consts, `"aws"`, "自由変数に束ねた値")

	e := newEvaluator(&goProgram{}, &frame{})
	assert.True(t, e.evalMakeClosure(&ssa.MakeClosure{Fn: strConst("x")}).unknown, "関数でない値は解けない")
}

func Test_evaluator_evalConvert(t *testing.T) {
	t.Parallel()
	e := newEvaluator(&goProgram{}, &frame{})
	got := e.evalConvert(&ssa.Convert{X: strConst("a")})
	assert.Equal(t, constVal(constant.MakeString("a")).key(), got.key(), "文字列の定数はそのまま")
	assert.True(t, e.evalConvert(&ssa.Convert{X: intConst(1)}).unknown, "文字列でない定数")
	assert.True(t, e.evalConvert(&ssa.Convert{X: &ssa.Parameter{}}).unknown, "決まらない値")
}

func Test_evaluator_evalSlice(t *testing.T) {
	t.Parallel()
	e, p := argvEvaluator([]string{"tool", "fmt"}, true)

	got := e.evalSlice(&ssa.Slice{X: p, Low: intConst(1)})
	require.NotNil(t, got.argv)
	assert.Equal(t, []string{"fmt"}, got.argv.elems)
	assert.True(t, got.argv.open, "後ろの不明な引数を引き継ぐ")

	all := e.evalSlice(&ssa.Slice{X: p})
	require.NotNil(t, all.argv)
	assert.Equal(t, []string{"tool", "fmt"}, all.argv.elems, "下限の無い形は全部")

	for name, s := range map[string]*ssa.Slice{
		"上限を持つ":       {X: p, High: intConst(1)},
		"下限が決まらない":    {X: p, Low: &ssa.Parameter{}},
		"下限が列の長さを超える": {X: p, Low: intConst(3)},
		"列でない値":       {X: strConst("x")},
	} {
		assert.True(t, e.evalSlice(s).unknown, name)
	}
}

func Test_evaluator_evalAlloc(t *testing.T) {
	got := evalWith(t, "runAWS", map[int]absVal{0: constVal(constant.MakeString("aws"))}, func(v ssa.Value) bool { _, ok := v.(*ssa.Alloc); return ok },
		func(e *evaluator, v ssa.Value) absVal { return e.evalAlloc(v.(*ssa.Alloc)) })
	assert.Contains(t, got.consts, `"aws"`, "置き場に入れた値")

	e := newEvaluator(&goProgram{}, &frame{})
	assert.True(t, e.evalAlloc(&ssa.Alloc{}).unknown, "何も入れない置き場は解けない")
}

func Test_evaluator_evalArgvIndex(t *testing.T) {
	t.Parallel()

	t.Run("字面で決まる要素はその値を返す", func(t *testing.T) {
		t.Parallel()
		e, p := argvEvaluator([]string{"tool", ""}, true)
		got := e.evalArgvIndex(&ssa.IndexAddr{X: p, Index: intConst(0)})
		assert.Equal(t, constVal(constant.MakeString("tool")).key(), got.key())
	})

	for name, index := range map[string]func(p *ssa.Parameter) *ssa.IndexAddr{
		"字面で決まらない要素は解けない": func(p *ssa.Parameter) *ssa.IndexAddr { return &ssa.IndexAddr{X: p, Index: intConst(1)} },
		"範囲の外の位置は解けない":    func(p *ssa.Parameter) *ssa.IndexAddr { return &ssa.IndexAddr{X: p, Index: intConst(2)} },
		"負の位置は解けない":       func(p *ssa.Parameter) *ssa.IndexAddr { return &ssa.IndexAddr{X: p, Index: intConst(-1)} },
		"決まらない位置は解けない":    func(p *ssa.Parameter) *ssa.IndexAddr { return &ssa.IndexAddr{X: p, Index: &ssa.Parameter{}} },
		"列でない値は解けない": func(*ssa.Parameter) *ssa.IndexAddr {
			return &ssa.IndexAddr{X: strConst("x"), Index: intConst(0)}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, p := argvEvaluator([]string{"tool", ""}, true)
			assert.True(t, e.evalArgvIndex(index(p)).unknown)
		})
	}
}

func Test_evaluator_evalUnOp(t *testing.T) {
	got := evalIn(t, "main", nil, func(v ssa.Value) bool { _, ok := v.(*ssa.UnOp); return ok })
	require.NotNil(t, got.argv, "os.Args の読み出しは argv")
	assert.Equal(t, []string{"tool", "fmt"}, got.argv.elems)
	assert.True(t, got.argv.open)
}

func Test_evaluator_fieldFuncsOf(t *testing.T) {
	g := fixtureProgram(t)
	rt := g.mains["tool"].Type("runner").Type()
	e := newEvaluator(g, &frame{})
	assert.NotEmpty(t, e.fieldFuncsOf(rt, 0, rt.Underlying().(interface{ Field(int) *types.Var }).Field(0).Type()).funcs)
}

func Test_evaluator_evalBinOp(t *testing.T) {
	got := evalIn(t, "command", map[int]absVal{1: constVal(constant.MakeString("lint"))}, func(v ssa.Value) bool {
		b, ok := v.(*ssa.BinOp)
		return ok && strings.Contains(b.String(), `"fmt"`)
	})
	v, ok := boolOf(got)
	require.True(t, ok)
	assert.False(t, v, "束ねた段で比較が決まる")
	unknown := evalIn(t, "command", nil, func(v ssa.Value) bool {
		b, ok := v.(*ssa.BinOp)
		return ok && strings.Contains(b.String(), `"fmt"`)
	})
	assert.True(t, unknown.unknown, "段が不明なら比較も不明")
}

func Test_binOpConst(t *testing.T) {
	t.Parallel()
	a, b, one := constant.MakeString("a"), constant.MakeString("b"), constant.MakeInt64(1)

	c, ok := binOpConst(token.EQL, a, b)
	require.True(t, ok)
	assert.False(t, constant.BoolVal(c))
	c, ok = binOpConst(token.LSS, a, b)
	require.True(t, ok)
	assert.True(t, constant.BoolVal(c))
	c, ok = binOpConst(token.ADD, a, b)
	require.True(t, ok)
	assert.Equal(t, "ab", constant.StringVal(c), "文字列の連結")

	_, ok = binOpConst(token.EQL, a, one)
	assert.False(t, ok, "種類の違う比較")
	_, ok = binOpConst(token.ADD, one, one)
	assert.False(t, ok, "文字列でない +")
	_, ok = binOpConst(token.SUB, one, one)
	assert.False(t, ok, "ほかの演算")
}

func Test_evaluator_evalCall(t *testing.T) {
	got := evalIn(t, "run", nil, func(v ssa.Value) bool {
		c, ok := v.(*ssa.Call)
		if !ok {
			return false
		}
		b, ok := c.Call.Value.(*ssa.Builtin)
		return ok && b.Name() == "len"
	})
	assert.True(t, got.unknown, "argv の長さは不明（サブコマンドより後ろの引数を知らない）")
}

func Test_evaluator_callResult(t *testing.T) {
	got := evalIn(t, "run", nil, func(v ssa.Value) bool {
		x, ok := v.(*ssa.Extract)
		return ok && x.Index == 1
	})
	require.Len(t, got.funcs, 1, "pair の2つ目の結果の closure")
}

func Test_intOf(t *testing.T) {
	t.Parallel()
	n, ok := intOf(constVal(constant.MakeInt64(3)))
	assert.True(t, ok)
	assert.Equal(t, 3, n)
	_, ok = intOf(constVal(constant.MakeString("3")))
	assert.False(t, ok)
	_, ok = intOf(unknownVal)
	assert.False(t, ok)
}

func Test_boolOf(t *testing.T) {
	t.Parallel()
	v, ok := boolOf(constVal(constant.MakeBool(true)))
	assert.True(t, ok)
	assert.True(t, v)
	_, ok = boolOf(union(constVal(constant.MakeBool(true)), constVal(constant.MakeBool(false))))
	assert.False(t, ok, "両方を取りうる")
	_, ok = boolOf(constVal(constant.MakeInt64(1)))
	assert.False(t, ok)
}

func Test_reachableBlocks(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	g := fixtureProgram(t)
	g.callMemo = map[string]absVal{}
	fn := g.mains["tool"].Func("command")
	all := reachableBlocks(newEvaluator(g, &frame{fn: fn}))
	bound := reachableBlocks(newEvaluator(g, &frame{fn: fn, params: map[*ssa.Parameter]absVal{fn.Params[1]: constVal(constant.MakeString("fmt"))}}))
	assert.Less(t, len(bound), len(all), "段が決まれば、決まる側だけを辿る")
	assert.Empty(t, reachableBlocks(newEvaluator(g, &frame{fn: &ssa.Function{}})))
}

func Test_successors(t *testing.T) {
	t.Parallel()
	e := newEvaluator(&goProgram{}, &frame{})
	then, els := &ssa.BasicBlock{Index: 1}, &ssa.BasicBlock{Index: 2}
	branch := func(cond ssa.Value) *ssa.BasicBlock {
		return &ssa.BasicBlock{Instrs: []ssa.Instruction{&ssa.If{Cond: cond}}, Succs: []*ssa.BasicBlock{then, els}}
	}
	assert.Equal(t, []*ssa.BasicBlock{then}, successors(e, branch(ssa.NewConst(constant.MakeBool(true), types.Typ[types.Bool]))), "真に決まれば then だけ")
	assert.Equal(t, []*ssa.BasicBlock{els}, successors(e, branch(ssa.NewConst(constant.MakeBool(false), types.Typ[types.Bool]))), "偽に決まれば else だけ")
	assert.Equal(t, []*ssa.BasicBlock{then, els}, successors(e, branch(&ssa.Parameter{})), "決まらなければ両方")
	jump := &ssa.BasicBlock{Instrs: []ssa.Instruction{&ssa.Jump{}}, Succs: []*ssa.BasicBlock{then}}
	assert.Equal(t, []*ssa.BasicBlock{then}, successors(e, jump), "if でなければ全部の後続")
	assert.Empty(t, successors(e, &ssa.BasicBlock{Succs: []*ssa.BasicBlock{then}}), "命令の無いブロック")
}

func Test_sigKey(t *testing.T) {
	g := fixtureProgram(t)
	cmd := g.mains["tool"].Func("command")
	rt := g.mains["tool"].Type("runner").Type()
	field := rt.Underlying().(interface{ Field(int) *types.Var }).Field(0).Type()
	assert.Equal(t, sigKey(cmd.Signature), sigKey(field.Underlying().(*types.Signature)), "引数の名前に依らない")
	assert.NotEqual(t, sigKey(cmd.Signature), sigKey(g.mains["tool"].Func("main").Signature))
}

func Test_importClosure(t *testing.T) {
	g := fixtureProgram(t)
	got := importClosure(g.mains["tool"])
	keys := sortedKeys(got)
	sort.Strings(keys)
	assert.Equal(t, []string{modulePath + "/g/tool", modulePath + "/lib/hook"}, keys, "module の外と、ほかの道具を含まない")
}

func Test_goProgram_inClosure(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	g := fixtureProgram(t)
	g.closure = importClosure(g.mains["tool"])
	assert.True(t, g.inClosure(g.mains["tool"].Func("pair")))
	assert.False(t, g.inClosure(g.mains["other"].Func("Leak")))
	for _, anon := range g.mains["tool"].Func("pair").AnonFuncs {
		assert.True(t, g.inClosure(anon), "無名関数は外側の関数の package で判定する")
	}
}

// toolStores は、fixture の道具の package の関数の Store 命令をすべて返します。
func toolStores(g *goProgram) []*ssa.Store {
	var out []*ssa.Store
	for _, fn := range g.module {
		if fn.Pkg != g.mains["tool"] {
			continue
		}
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				if st, ok := ins.(*ssa.Store); ok {
					out = append(out, st)
				}
			}
		}
	}
	return out
}

func Test_isFieldLoad(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	g := fixtureProgram(t)
	loads := 0
	for _, st := range toolStores(g) {
		if _, isField := st.Addr.(*ssa.FieldAddr); isField && isFieldLoad(st.Val) {
			loads++
		}
	}
	assert.Positive(t, loads, "rel.g = reg.f は field の写し")
	assert.False(t, isFieldLoad(g.mains["tool"].Func("noop")), "関数そのものは field の読み出しではない")
}

func Test_dependsOnField(t *testing.T) {
	analyzeMu.Lock()
	defer analyzeMu.Unlock()
	g := fixtureProgram(t)
	found := slices.ContainsFunc(toolStores(g), func(st *ssa.Store) bool {
		_, isCT := st.Val.(*ssa.ChangeType)
		return isCT && dependsOnField(st.Val, map[ssa.Value]bool{})
	})
	assert.True(t, found, "tc.h = Hook(reg.f) は、変換を経て field に依る")
	assert.False(t, dependsOnField(g.mains["tool"].Func("noop"), map[ssa.Value]bool{}))
}

func Test_toolPackage(t *testing.T) {
	t.Parallel()
	mk := func(t *testing.T, dirs ...string) string {
		t.Helper()
		root := t.TempDir()
		for _, d := range dirs {
			require.NoError(t, os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o750))
		}
		return root
	}

	t.Run("区分の下のちょうど1つの置き場を返す", func(t *testing.T) {
		t.Parallel()
		rel, err := toolPackage(mk(t, "g/tool", "g/other", "h/x"), "tool")
		require.NoError(t, err)
		assert.Equal(t, "g/tool", rel)
	})

	t.Run("木のパスに glob の文字があっても置き場を引く", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "project[dev]")
		require.NoError(t, os.MkdirAll(filepath.Join(root, "g", "tool"), 0o750))
		rel, err := toolPackage(root, "tool")
		require.NoError(t, err)
		assert.Equal(t, "g/tool", rel)
	})

	t.Run("lib の下の同じ名前は道具と数えない", func(t *testing.T) {
		t.Parallel()
		rel, err := toolPackage(mk(t, "g/hook", "lib/hook"), "hook")
		require.NoError(t, err)
		assert.Equal(t, "g/hook", rel)
	})

	for name, dirs := range map[string][]string{
		"無い":          {"g/other"},
		"2つの区分に在る":    {"g/tool", "h/tool"},
		"平らな置き場だけ":    {"tool/x"},
		"lib の下だけに在る": {"lib/tool"},
	} {
		t.Run("誤り: "+name, func(t *testing.T) {
			t.Parallel()
			_, err := toolPackage(mk(t, dirs...), "tool")
			require.ErrorIs(t, err, errGoExec)
		})
	}

	t.Run("誤り: 別の区分の候補を確かめられなければ一意と判定しない", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root は権限を落としたディレクトリも読めるので、確かめられない候補を作れない")
		root := mk(t, "g/tool", "h")
		require.NoError(t, os.Chmod(filepath.Join(root, "h"), 0o000))
		t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "h"), 0o750) })
		_, err := toolPackage(root, "tool")
		require.ErrorIs(t, err, errGoExec)
		assert.Contains(t, err.Error(), "確かめられない")
	})

	t.Run("誤り: シンボリックリンクの区分は読み飛ばさない", func(t *testing.T) {
		t.Parallel()
		root := mk(t, "g/tool")
		require.NoError(t, os.Symlink("g", filepath.Join(root, "h")))
		_, err := toolPackage(root, "tool")
		require.ErrorIs(t, err, errGoExec)
		assert.Contains(t, err.Error(), "シンボリックリンク")
	})

	t.Run("誤り: ディレクトリでないものは置き場と数えない", func(t *testing.T) {
		t.Parallel()
		root := mk(t, "g")
		require.NoError(t, os.WriteFile(filepath.Join(root, "g", "tool"), nil, 0o600))
		_, err := toolPackage(root, "tool")
		require.ErrorIs(t, err, errGoExec)
	})
}

func Test_toolPatterns(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, d := range []string{"g/a", "h/b"} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o750))
	}

	t.Run("名前ごとに置き場の pattern を返す", func(t *testing.T) {
		t.Parallel()
		got, err := toolPatterns(root, []string{"a", "b"})
		require.NoError(t, err)
		assert.Equal(t, []string{"./g/a", "./h/b"}, got)
	})

	t.Run("引けない名前が1つでもあれば誤り", func(t *testing.T) {
		t.Parallel()
		_, err := toolPatterns(root, []string{"a", "missing"})
		require.ErrorIs(t, err, errGoExec)
	})
}
