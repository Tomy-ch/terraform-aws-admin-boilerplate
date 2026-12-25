package main

import (
	"go/constant"
	"go/types"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"

	"scripts/lib/xerrors"
)

// execAPI は、PATH から名前を探す呼び出しと、名前の引数の位置です。
var execAPI = map[string]int{
	"os/exec.Command":        0,
	"os/exec.CommandContext": 1,
	"os/exec.LookPath":       0,
	// syscall.Exec は PATH を探さないが、名前が閉じた集合に解けなければ、何を起動するかを dynamic で名指させる。
	"syscall.Exec": 0,
}

// maxFrames は、1つの起動で辿る frame の上限です。
const maxFrames = 20000

// analyze は、道具 tool を args で起動したときに到達する、PATH から名前を探す呼び出しを返します。
// goResult は、1つの起動の導出の結果です。Sites は PATH から名前を探す呼び出し、Unresolved は関数値を解けず signature
// の合う全部の関数を辿った呼び出しの位置です。
type goResult struct {
	Sites      []execSite
	Unresolved []string
}

func (g *goProgram) analyze(tool string, args []string) (goResult, error) {
	pkg, ok := g.mains[tool]
	if !ok {
		return goResult{}, xerrors.Wrapf(errGoExec, "道具 %s の main package がありません", tool)
	}
	mainFn := pkg.Func("main")
	if mainFn == nil {
		return goResult{}, xerrors.Wrapf(errGoExec, "道具 %s に main がありません", tool)
	}
	g.argv = append([]string{tool}, args...)
	g.callMemo = map[string]absVal{}
	g.closure = importClosure(pkg)
	w := &walker{g: g, seen: map[string]bool{}, sites: map[string]execSite{}, unresolved: map[string]bool{}}
	w.push(&frame{fn: mainFn})
	if init := pkg.Func("init"); init != nil {
		w.push(&frame{fn: init})
	}
	for len(w.queue) > 0 {
		if len(w.seen) > maxFrames {
			return goResult{}, xerrors.Wrapf(errGoExec, "道具 %s の解析が %d frame を超えます", tool, maxFrames)
		}
		fr := w.queue[0]
		w.queue = w.queue[1:]
		w.visit(fr)
	}
	out := make([]execSite, 0, len(w.sites))
	for _, s := range w.sites {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Pos < out[j].Pos })
	unresolved := make([]string, 0, len(w.unresolved))
	for p := range w.unresolved {
		unresolved = append(unresolved, p)
	}
	sort.Strings(unresolved)
	return goResult{Sites: out, Unresolved: unresolved}, nil
}

type walker struct {
	g     *goProgram
	seen  map[string]bool
	queue []*frame
	sites map[string]execSite
	// unresolved は、関数値を解けず、signature の合う全部の関数を辿った呼び出しの位置です。
	unresolved map[string]bool
}

func (w *walker) push(fr *frame) {
	if fr.fn == nil || len(fr.fn.Blocks) == 0 {
		return
	}
	k := fr.key()
	if w.seen[k] {
		return
	}
	w.seen[k] = true
	w.queue = append(w.queue, fr)
}

func (w *walker) visit(fr *frame) {
	ev := newEvaluator(w.g, fr)
	for _, b := range reachableBlocks(ev) {
		for _, ins := range b.Instrs {
			call, ok := ins.(ssa.CallInstruction)
			if !ok {
				continue
			}
			w.call(ev, call)
		}
	}
}

func (w *walker) call(ev *evaluator, call ssa.CallInstruction) {
	c := call.Common()
	if _, ok := c.Value.(*ssa.Builtin); ok {
		return
	}
	if c.IsInvoke() {
		for _, fn := range w.implementations(c.Method) {
			w.enter(ev, funcVal{fn: fn}, c.Args, true)
		}
		return
	}
	if mc, ok := c.Value.(*ssa.MakeClosure); ok {
		// その場で作って呼ぶ closure は、作るときの自由変数を束ねて辿る（StaticCallee は束ねを落とす）。
		for _, f := range ev.eval(mc).funcs {
			w.enter(ev, f, c.Args, false)
		}
		return
	}
	if callee := c.StaticCallee(); callee != nil {
		if idx, ok := execAPI[funcName(callee)]; ok {
			w.record(ev, call, c.Args, idx)
			return
		}
		w.enter(ev, funcVal{fn: callee}, c.Args, false)
		return
	}
	v := ev.eval(c.Value)
	if v.unknown || len(v.funcs) == 0 {
		w.enterBySig(ev, call)
		return
	}
	for _, f := range v.funcs {
		w.enter(ev, f, c.Args, false)
	}
}

// enterBySig は、関数値を解けない呼び出し call の位置を記録し、signature の合う import の閉包の全部の関数を辿ります。
func (w *walker) enterBySig(ev *evaluator, call ssa.CallInstruction) {
	c := call.Common()
	w.unresolvedCall(call)
	sig, ok := c.Value.Type().Underlying().(*types.Signature)
	if !ok {
		return
	}
	for _, fn := range w.g.bySig[sigKey(sig)] {
		if w.g.inClosure(fn) {
			w.enter(ev, funcVal{fn: fn}, c.Args, fn.Signature.Recv() != nil)
		}
	}
}

// enter は、module の関数なら引数を束ねて辿ります。module の外の関数は辿らず、引数に渡す module の関数値だけを
// （呼び返されうるので）束ねずに辿る。
func (w *walker) enter(ev *evaluator, f funcVal, args []ssa.Value, invoke bool) {
	inside := f.fn.Pkg != nil && inModule(f.fn.Pkg.Pkg.Path())
	anon := f.fn.Pkg == nil && f.fn.Parent() != nil && f.fn.Parent().Pkg != nil && inModule(f.fn.Parent().Pkg.Pkg.Path())
	if !inside && !anon {
		w.enterCallbacks(ev, args)
		return
	}
	fr := &frame{fn: f.fn, params: map[*ssa.Parameter]absVal{}, free: map[*ssa.FreeVar]absVal{}}
	offset := 0
	if invoke {
		offset = 1 // 受け手は束ねない
	}
	for i, a := range args {
		pi := i + offset
		if pi < len(f.fn.Params) {
			fr.params[f.fn.Params[pi]] = ev.eval(a)
		}
	}
	for i, fv := range f.fn.FreeVars {
		if i < len(f.free) {
			fr.free[fv] = f.free[i]
		}
	}
	w.push(fr)
}

// enterCallbacks は、module の外の関数に渡す引数 args のうち、関数値に解けるものを、引数を束ねずに辿ります。
func (w *walker) enterCallbacks(ev *evaluator, args []ssa.Value) {
	for _, a := range args {
		for _, fv := range ev.eval(a).funcs {
			w.enter(ev, fv, nil, false)
		}
	}
}

func (w *walker) record(ev *evaluator, call ssa.CallInstruction, args []ssa.Value, idx int) {
	pos := w.g.prog.Fset.Position(call.Pos()).String()
	site := execSite{Pos: trimPos(pos), Fn: shortFn(call.Parent()), Search: funcName(call.Common().StaticCallee()) != "syscall.Exec"}
	if idx < len(args) {
		v := ev.eval(args[idx])
		if !v.unknown && len(v.consts) > 0 {
			for _, c := range v.consts {
				if c.Kind() != constant.String {
					site.Names = nil
					break
				}
				site.Names = append(site.Names, constant.StringVal(c))
			}
		}
	}
	sort.Strings(site.Names)
	k := site.Pos + "\x00" + strings.Join(site.Names, ",")
	if _, ok := w.sites[k]; ok {
		return
	}
	w.sites[k] = site
}

func (w *walker) unresolvedCall(call ssa.CallInstruction) {
	fn := call.Parent()
	if fn == nil || fn.Pkg == nil || !inModule(fn.Pkg.Pkg.Path()) {
		return
	}
	w.unresolved[trimPos(w.g.prog.Fset.Position(call.Pos()).String())] = true
}

// implementations は、interface の method を、module の具体型の method の集合に解きます（CHA）。
func (w *walker) implementations(m *types.Func) []*ssa.Function {
	iface, ok := m.Type().(*types.Signature).Recv().Type().Underlying().(*types.Interface)
	if !ok {
		return nil
	}
	var out []*ssa.Function
	for _, fn := range w.g.module {
		if fn.Signature.Recv() == nil || fn.Name() != m.Name() || !w.g.inClosure(fn) {
			continue
		}
		rt := fn.Signature.Recv().Type()
		if types.Implements(rt, iface) {
			out = append(out, fn)
		}
	}
	return out
}

func funcName(fn *ssa.Function) string {
	if fn.Pkg == nil || fn.Signature.Recv() != nil {
		return ""
	}
	return fn.Pkg.Pkg.Path() + "." + fn.Name()
}

func trimPos(p string) string {
	if i := strings.Index(p, "/scripts/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// importClosure は、main package から import で辿れる module の package の集合です。解けない関数値・interface・field の
// 候補は、この閉包の関数に限る（ほかの道具の関数は、この道具のプロセスに無い）。
func importClosure(pkg *ssa.Package) map[string]bool {
	out := map[string]bool{}
	var visit func(p *types.Package)
	visit = func(p *types.Package) {
		if out[p.Path()] || !inModule(p.Path()) {
			return
		}
		out[p.Path()] = true
		for _, imp := range p.Imports() {
			visit(imp)
		}
	}
	visit(pkg.Pkg)
	return out
}

func (g *goProgram) inClosure(fn *ssa.Function) bool {
	for fn.Parent() != nil {
		fn = fn.Parent()
	}
	return fn.Pkg != nil && g.closure[fn.Pkg.Pkg.Path()]
}

// shortFn は、関数の名前を、module の path と道具の区分を外した形（tf-local.appliedCommand、無名関数は $1 を付ける）に
// します。道具は起動の名前（置き場の basename）で名指す。lib の package は区分でないので lib/ を残す。
func shortFn(fn *ssa.Function) string {
	if fn == nil {
		return ""
	}
	return trimGroup(fn.String())
}

// trimGroup は、関数の名前 name の、module の path を接頭辞に持つ package の path から module の path を外し、道具の
// package なら区分も外します。module の外の package（os/exec）には触れない。
func trimGroup(name string) string {
	name = toolGroup.ReplaceAllStringFunc(name, func(m string) string {
		sub := toolGroup.FindStringSubmatch(m)
		if sub[2] == "lib" {
			return m
		}
		return sub[1] + sub[3]
	})
	return strings.ReplaceAll(name, modulePath+"/", "")
}

// toolGroup は、関数の名前の中の、package の path の頭（名前の先頭か、受け手の型の ( や * の後）にある
// scripts/<区分>/<道具>. の形です。区分が lib なら道具の package ではないので、trimGroup が外さない。
var toolGroup = regexp.MustCompile(`(^|[(*])` + modulePath + `/([a-z0-9][a-z0-9-]*)/([a-z0-9][a-z0-9-]*\.)`)
