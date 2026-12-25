package main

import (
	"errors"
	"fmt"
	"go/constant"
	"go/token"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"scripts/lib/tooldir"
	"scripts/lib/xerrors"
)

var errGoExec = xerrors.New("Go の道具が起動するものを導けません")

// modulePath は、scripts/ の Go module の path です。解析はこの module の中の関数だけを辿る。
const modulePath = "scripts"

// absVal は、SSA の値の抽象です。consts は取りうる定数の集合（閉じている）、argv は os.Args から切り出した列、funcs は
// 取りうる関数値です。unknown なら、ほかの欄は意味を持たない。
type absVal struct {
	unknown bool
	consts  map[string]constant.Value
	argv    *argvVal
	funcs   []funcVal
}

// argvVal は os.Args の列です。open なら、elems の後ろに不明な引数が続きうる（長さは不明）。
type argvVal struct {
	elems []string
	open  bool
}

type funcVal struct {
	fn   *ssa.Function
	free []absVal
}

var unknownVal = absVal{unknown: true}

func constVal(c constant.Value) absVal {
	return absVal{consts: map[string]constant.Value{c.ExactString(): c}}
}

func (a absVal) key() string {
	switch {
	case a.unknown:
		return "?"
	case a.argv != nil:
		return fmt.Sprintf("argv%v", a.argv.open) + strings.Join(a.argv.elems, "\x1f")
	case len(a.funcs) > 0:
		var ks []string
		for _, f := range a.funcs {
			var k strings.Builder
			k.WriteString(f.fn.String())
			for _, v := range f.free {
				k.WriteString("|" + v.key())
			}
			ks = append(ks, k.String())
		}
		sort.Strings(ks)
		return "f" + strings.Join(ks, ",")
	}
	ks := make([]string, 0, len(a.consts))
	for k := range a.consts {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return "c" + strings.Join(ks, ",")
}

func union(vals ...absVal) absVal {
	out := absVal{consts: map[string]constant.Value{}}
	for _, v := range vals {
		if v.unknown || v.argv != nil {
			return unknownVal
		}
		for k, c := range v.consts {
			out.consts[k] = c
		}
		out.funcs = append(out.funcs, v.funcs...)
	}
	if len(out.consts) > 0 && len(out.funcs) > 0 {
		return unknownVal
	}
	if len(out.consts) == 0 && len(out.funcs) == 0 {
		return unknownVal
	}
	return out
}

// execSite は、PATH から名前を探して起動する呼び出しの1つです。Names が空なら、名前を閉じた集合に解けなかった。
type execSite struct {
	Pos   string
	Fn    string
	Names []string
	// Search は、PATH から名前を探す API（exec.Command・CommandContext・LookPath）かを表します。syscall.Exec は探さない。
	Search bool
}

// goProgram は、scripts/ の道具の SSA と、関数値を入れる struct の field の flow-insensitive な対応です。
type goProgram struct {
	prog       *ssa.Program
	mains      map[string]*ssa.Package
	fieldFuncs map[string][]funcVal
	// fieldUnknown は、解けない値（引数で受けた関数など）が入りうる field です。その field の読み出しは、既知の候補が
	// あっても解けない関数値として扱い、signature の合う全部の関数を辿らせる。
	fieldUnknown map[string]bool
	module       []*ssa.Function
	// bySig は、module の関数（無名関数を含む）を、受け手を除いた signature で引く対応です。解けない関数値の呼び出しは、
	// signature の合う全部の関数を辿る（取りこぼさない過大近似）。
	bySig map[string][]*ssa.Function
	// callMemo は、呼び出しの結果の抽象の memo です（frame の鍵と結果の位置）。os.Args に依るので、起動ごとに空にする。
	callMemo map[string]absVal
	// closure は、いま解いている道具の import の閉包の module の package です。
	closure map[string]bool
	// argv は、いま解いている起動の os.Args（道具の名前と引数）です。字面で決まらない引数は空。
	argv []string
}

// toolPackage は、dir（scripts/）で、起動の名前 tool の道具の置き場（<区分>/<道具>。lib/tooldir）を返します。区分の下に
// その名前の置き場がちょうど1つでなければ誤り（名前が重ならないことは test-mapping の -layout が照らす）。
func toolPackage(dir, tool string) (string, error) {
	groups, err := os.ReadDir(dir)
	if err != nil {
		return "", xerrors.Wrapf(errGoExec, "%s: %v", tool, err)
	}
	var found []string
	for _, g := range groups {
		rel := g.Name() + "/" + tool
		if g.Type()&fs.ModeSymlink != 0 {
			return "", xerrors.Wrapf(errGoExec, "道具 %s を探す区分 %s がシンボリックリンク", tool, g.Name())
		}
		if !g.IsDir() || g.Name() == "lib" || !tooldir.Valid(rel) {
			continue
		}
		fi, err := os.Stat(filepath.Join(dir, g.Name(), tool))
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return "", xerrors.Wrapf(errGoExec, "道具 %s の候補 %s を確かめられない: %v", tool, rel, err)
		case fi.IsDir():
			found = append(found, rel)
		}
	}
	if len(found) != 1 {
		return "", xerrors.Wrapf(errGoExec, "道具 %s の置き場が区分の下にちょうど1つでない（%d 個: %s）", tool, len(found), strings.Join(found, "・"))
	}
	return found[0], nil
}

// toolPatterns は、起動の名前 tools のそれぞれの置き場を引き、go の package の pattern（./<区分>/<道具>）にします。
func toolPatterns(dir string, tools []string) ([]string, error) {
	patterns := make([]string, 0, len(tools))
	for _, t := range tools {
		rel, err := toolPackage(dir, t)
		if err != nil {
			return nil, err
		}
		patterns = append(patterns, "./"+rel)
	}
	return patterns, nil
}

// loadGoProgram は、dir（scripts/）の、名指した道具の main package と、その依存を SSA に組みます。
func loadGoProgram(dir string, tools []string) (*goProgram, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo |
			packages.NeedDeps | packages.NeedImports,
		Dir: dir,
		Env: append(os.Environ(), "GOWORK=off"), // 同じ名前は後の値が勝つ
	}
	patterns, err := toolPatterns(dir, tools)
	if err != nil {
		return nil, err
	}
	pkgs, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, xerrors.Wrapf(errGoExec, "%v", err)
	}
	if err := packageErrors(pkgs); err != nil {
		return nil, err
	}
	prog, ssaPkgs := ssautil.AllPackages(pkgs, ssa.InstantiateGenerics)
	prog.Build()
	g := &goProgram{prog: prog, mains: map[string]*ssa.Package{}, fieldFuncs: map[string][]funcVal{}, fieldUnknown: map[string]bool{}, callMemo: map[string]absVal{}}
	for i, p := range pkgs {
		if ssaPkgs[i] == nil || p.Name != "main" {
			return nil, xerrors.Wrapf(errGoExec, "%s は main package ではありません", p.PkgPath)
		}
		g.mains[tooldir.Name(strings.TrimPrefix(p.PkgPath, modulePath+"/"))] = ssaPkgs[i]
	}
	for fn := range ssautil.AllFunctions(prog) {
		if fn.Pkg != nil && inModule(fn.Pkg.Pkg.Path()) {
			g.module = append(g.module, fn)
		}
	}
	sort.Slice(g.module, func(i, j int) bool { return g.module[i].String() < g.module[j].String() })
	g.bySig = map[string][]*ssa.Function{}
	for _, fn := range g.module {
		// method は、method 値として関数値になりうるので、受け手を除いた signature でも引けるようにする
		k := sigKey(fn.Signature)
		g.bySig[k] = append(g.bySig[k], fn)
	}
	g.indexFieldFuncs()
	return g, nil
}

// packageErrors は、読み込んだ package とその依存の誤りを、1つの誤りにまとめて返します。誤りが無ければ nil。
func packageErrors(pkgs []*packages.Package) error {
	var loadErrs []string
	packages.Visit(pkgs, nil, func(p *packages.Package) {
		for _, e := range p.Errors {
			loadErrs = append(loadErrs, e.Error())
		}
	})
	if len(loadErrs) > 0 {
		return xerrors.Wrapf(errGoExec, "%s", strings.Join(loadErrs, "; "))
	}
	return nil
}

func inModule(path string) bool {
	return path == modulePath || strings.HasPrefix(path, modulePath+"/")
}

// fieldKey は、struct の型と field の位置の鍵です。
func fieldKey(t types.Type, idx int) string {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	return types.TypeString(t, nil) + "#" + strconv.Itoa(idx)
}

// indexFieldFuncs は、module の中で struct の func 型の field に入れる値（関数・closure・関数を返す呼び出し）を、
// field ごとに集めます。flow-insensitive で、どの経路で入れたかは問わない。
func (g *goProgram) indexFieldFuncs() {
	for _, fn := range g.module {
		ev := newEvaluator(g, &frame{fn: fn})
		for _, b := range fn.Blocks {
			for _, ins := range b.Instrs {
				g.indexStore(ev, ins)
			}
		}
	}
}

// indexStore は、命令 ins が struct の func 型の field に値を入れる Store なら、入れる関数値を field の索引に足します。
// 関数値に解けなければ、その field を不明とする。
func (g *goProgram) indexStore(ev *evaluator, ins ssa.Instruction) {
	st, ok := ins.(*ssa.Store)
	if !ok {
		return
	}
	fa, ok := st.Addr.(*ssa.FieldAddr)
	if !ok {
		return
	}
	if _, isFunc := st.Val.Type().Underlying().(*types.Signature); !isFunc {
		return
	}
	k := fieldKey(fa.X.Type(), fa.Field)
	v := ev.eval(st.Val)
	// field から field への写しは、写し元に後から入る値を、索引の1回の走査では運べない。写し先を不明とする。
	if dependsOnField(st.Val, map[ssa.Value]bool{}) || v.unknown || len(v.funcs) == 0 {
		g.fieldUnknown[k] = true
		return
	}
	g.fieldFuncs[k] = append(g.fieldFuncs[k], v.funcs...)
}

// frame は、関数を、引数と closure の自由変数の抽象を束ねて読む単位です。
type frame struct {
	fn     *ssa.Function
	params map[*ssa.Parameter]absVal
	free   map[*ssa.FreeVar]absVal
}

func (f *frame) key() string {
	var ks []string
	for i, p := range f.fn.Params {
		if v, ok := f.params[p]; ok {
			ks = append(ks, fmt.Sprintf("p%d=%s", i, v.key()))
		}
	}
	for i, p := range f.fn.FreeVars {
		if v, ok := f.free[p]; ok {
			ks = append(ks, fmt.Sprintf("v%d=%s", i, v.key()))
		}
	}
	return f.fn.String() + "(" + strings.Join(ks, ";") + ")"
}

type evaluator struct {
	g     *goProgram
	fr    *frame
	memo  map[ssa.Value]absVal
	doing map[ssa.Value]bool
	depth int
}

func newEvaluator(g *goProgram, fr *frame) *evaluator {
	return &evaluator{g: g, fr: fr, memo: map[ssa.Value]absVal{}, doing: map[ssa.Value]bool{}}
}

// eval は、値の抽象を求めます。循環（phi のループ）と、解けない形は unknown です。
func (e *evaluator) eval(v ssa.Value) absVal {
	if r, ok := e.memo[v]; ok {
		return r
	}
	if e.doing[v] {
		return unknownVal
	}
	e.doing[v] = true
	r := e.eval1(v)
	delete(e.doing, v)
	e.memo[v] = r
	return r
}

func (e *evaluator) eval1(v ssa.Value) absVal {
	switch x := v.(type) {
	case *ssa.Const:
		if x.Value == nil {
			return unknownVal
		}
		return constVal(x.Value)
	case *ssa.Parameter:
		if a, ok := e.fr.params[x]; ok {
			return a
		}
		return unknownVal
	case *ssa.FreeVar:
		if a, ok := e.fr.free[x]; ok {
			return a
		}
		return unknownVal
	case *ssa.Function:
		return absVal{funcs: []funcVal{{fn: x}}}
	case *ssa.MakeClosure:
		return e.evalMakeClosure(x)
	case *ssa.Phi:
		vals := make([]absVal, 0, len(x.Edges))
		for _, ed := range x.Edges {
			vals = append(vals, e.eval(ed))
		}
		return union(vals...)
	case *ssa.ChangeType:
		return e.eval(x.X)
	case *ssa.Convert:
		return e.evalConvert(x)
	case *ssa.MakeInterface:
		return e.eval(x.X)
	case *ssa.UnOp:
		return e.evalUnOp(x)
	case *ssa.Slice:
		return e.evalSlice(x)
	case *ssa.BinOp:
		return e.evalBinOp(x)
	case *ssa.Call:
		return e.evalCall(x)
	case *ssa.Field:
		return e.fieldFuncsOf(x.X.Type(), x.Field, x.Type())
	case *ssa.Alloc:
		return e.evalAlloc(x)
	case *ssa.Extract:
		if call, ok := x.Tuple.(*ssa.Call); ok {
			return e.callResult(call, x.Index)
		}
	}
	return unknownVal
}

// evalMakeClosure は、closure を、自由変数に束ねる値の抽象つきの関数値に解きます。
func (e *evaluator) evalMakeClosure(x *ssa.MakeClosure) absVal {
	fn, ok := x.Fn.(*ssa.Function)
	if !ok {
		return unknownVal
	}
	fv := funcVal{fn: fn}
	for _, b := range x.Bindings {
		fv.free = append(fv.free, e.eval(b))
	}
	return absVal{funcs: []funcVal{fv}}
}

// evalConvert は、型の変換を、変換する値が文字列の定数の集合のときだけ同じ集合に解きます。ほかは unknown。
func (e *evaluator) evalConvert(x *ssa.Convert) absVal {
	a := e.eval(x.X)
	if a.unknown || len(a.consts) == 0 {
		return unknownVal
	}
	out := absVal{consts: map[string]constant.Value{}}
	for _, c := range a.consts {
		if c.Kind() != constant.String {
			return unknownVal
		}
		out.consts[c.ExactString()] = c
	}
	return out
}

// evalSlice は、os.Args の列の x[lo:] の形を、lo から後ろの列に解きます。上限を持つ形と、lo が決まらないか列の長さを
// 超える形は unknown。
func (e *evaluator) evalSlice(x *ssa.Slice) absVal {
	a := e.eval(x.X)
	if a.argv == nil || x.High != nil || x.Max != nil {
		return unknownVal
	}
	lo := 0
	if x.Low != nil {
		n, ok := intOf(e.eval(x.Low))
		if !ok {
			return unknownVal
		}
		lo = n
	}
	if lo > len(a.argv.elems) {
		return unknownVal
	}
	return absVal{argv: &argvVal{elems: a.argv.elems[lo:], open: a.argv.open}}
}

// evalAlloc は、closure が捕まえる変数の置き場を、入れた値の和に解きます。置き場を読み書きする命令のほかに使われるか、
// 何も入れなければ unknown。
func (e *evaluator) evalAlloc(x *ssa.Alloc) absVal {
	var vals []absVal
	for _, r := range *x.Referrers() {
		switch st := r.(type) {
		case *ssa.Store:
			if st.Addr != x {
				return unknownVal
			}
			vals = append(vals, e.eval(st.Val))
		case *ssa.UnOp, *ssa.MakeClosure, *ssa.DebugRef:
		default:
			return unknownVal
		}
	}
	if len(vals) == 0 {
		return unknownVal
	}
	return union(vals...)
}

func (e *evaluator) evalUnOp(x *ssa.UnOp) absVal {
	if x.Op != token.MUL {
		if x.Op == token.NOT {
			a := e.eval(x.X)
			if b, ok := boolOf(a); ok {
				return constVal(constant.MakeBool(!b))
			}
		}
		return unknownVal
	}
	switch addr := x.X.(type) {
	case *ssa.Global:
		if addr.Pkg != nil && addr.Pkg.Pkg.Path() == "os" && addr.Name() == "Args" {
			return absVal{argv: &argvVal{elems: e.g.argv, open: true}}
		}
	case *ssa.IndexAddr:
		return e.evalArgvIndex(addr)
	case *ssa.FieldAddr:
		return e.fieldFuncsOf(addr.X.Type(), addr.Field, x.Type())
	case *ssa.Alloc, *ssa.FreeVar:
		// 捕まえた変数の読み出し。置き場の値（Alloc の eval）か、束ねた自由変数の値。
		return e.eval(addr)
	}
	return unknownVal
}

// evalArgvIndex は、os.Args の列の要素の読み出しを、字面で決まる要素の文字列の定数に解きます。列でない値、決まらないか
// 範囲の外の位置、字面で決まらない要素は unknown。
func (e *evaluator) evalArgvIndex(addr *ssa.IndexAddr) absVal {
	a := e.eval(addr.X)
	if a.argv == nil {
		return unknownVal
	}
	n, ok := intOf(e.eval(addr.Index))
	if !ok || n < 0 || n >= len(a.argv.elems) {
		return unknownVal
	}
	if a.argv.elems[n] == "" {
		return unknownVal
	}
	return constVal(constant.MakeString(a.argv.elems[n]))
}

// fieldFuncsOf は、func 型の field の読み出しを、その field に入れられうる関数値の集合に解きます。
func (e *evaluator) fieldFuncsOf(t types.Type, idx int, ft types.Type) absVal {
	if _, ok := ft.Underlying().(*types.Signature); !ok {
		return unknownVal
	}
	if e.g.fieldUnknown[fieldKey(t, idx)] {
		return unknownVal
	}
	var fs []funcVal
	for _, f := range e.g.fieldFuncs[fieldKey(t, idx)] {
		if e.g.closure == nil || e.g.inClosure(f.fn) {
			fs = append(fs, f)
		}
	}
	if len(fs) == 0 {
		return unknownVal
	}
	return absVal{funcs: fs}
}

func (e *evaluator) evalBinOp(x *ssa.BinOp) absVal {
	l, r := e.eval(x.X), e.eval(x.Y)
	if l.unknown || r.unknown || len(l.consts) == 0 || len(r.consts) == 0 {
		return unknownVal
	}
	out := absVal{consts: map[string]constant.Value{}}
	for _, a := range l.consts {
		for _, b := range r.consts {
			c, ok := binOpConst(x.Op, a, b)
			if !ok {
				return unknownVal
			}
			out.consts[c.ExactString()] = c
		}
	}
	return out
}

// binOpConst は、定数 a と b の二項演算 op の結果を返します。比較は同じ種類の定数どうし、+ は文字列どうしの連結だけを
// 解き、ほかは false を返す。
func binOpConst(op token.Token, a, b constant.Value) (constant.Value, bool) {
	switch op {
	case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		if a.Kind() != b.Kind() {
			return nil, false
		}
		return constant.MakeBool(constant.Compare(a, op, b)), true
	case token.ADD:
		if a.Kind() == constant.String && b.Kind() == constant.String {
			return constant.MakeString(constant.StringVal(a) + constant.StringVal(b)), true
		}
	}
	return nil, false
}

// evalCall は、呼び出しの結果を求めます。len(argv) は長さ、module の関数は、引数を束ねて return の値を求める。
func (e *evaluator) evalCall(x *ssa.Call) absVal {
	c := x.Common()
	if b, ok := c.Value.(*ssa.Builtin); ok {
		if b.Name() == "len" && len(c.Args) == 1 {
			if a := e.eval(c.Args[0]); a.argv != nil && !a.argv.open {
				return constVal(constant.MakeInt64(int64(len(a.argv.elems))))
			}
		}
		return unknownVal
	}
	if _, isTuple := x.Type().(*types.Tuple); isTuple {
		return unknownVal
	}
	return e.callResult(x, 0)
}

// callResult は、module の関数の呼び出しの、index 番目の結果を、引数を束ねて return の値から求めます。
func (e *evaluator) callResult(x *ssa.Call, index int) absVal {
	c := x.Common()
	if c.IsInvoke() || e.depth > 6 {
		return unknownVal
	}
	callee := c.StaticCallee()
	if callee == nil || callee.Pkg == nil || !inModule(callee.Pkg.Pkg.Path()) || len(callee.Blocks) == 0 {
		return unknownVal
	}
	fr := &frame{fn: callee, params: map[*ssa.Parameter]absVal{}}
	for i, p := range callee.Params {
		if i < len(c.Args) {
			fr.params[p] = e.eval(c.Args[i])
		}
	}
	memoKey := fr.key() + "#" + strconv.Itoa(index)
	if r, ok := e.g.callMemo[memoKey]; ok {
		return r
	}
	e.g.callMemo[memoKey] = unknownVal // 再帰は unknown
	sub := newEvaluator(e.g, fr)
	sub.depth = e.depth + 1
	var rets []absVal
	for _, b := range reachableBlocks(sub) {
		if r, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return); ok && index < len(r.Results) {
			rets = append(rets, sub.eval(r.Results[index]))
		}
	}
	r := unknownVal
	if len(rets) > 0 {
		r = union(rets...)
	}
	e.g.callMemo[memoKey] = r
	return r
}

func intOf(a absVal) (int, bool) {
	if a.unknown || len(a.consts) != 1 {
		return 0, false
	}
	for _, c := range a.consts {
		if c.Kind() != constant.Int {
			return 0, false
		}
		n, ok := constant.Int64Val(c)
		return int(n), ok
	}
	return 0, false
}

func boolOf(a absVal) (bool, bool) {
	if a.unknown || len(a.consts) != 1 {
		return false, false
	}
	for _, c := range a.consts {
		if c.Kind() != constant.Bool {
			return false, false
		}
		return constant.BoolVal(c), true
	}
	return false, false
}

// reachableBlocks は、frame の束ねで分岐の条件が決まる if を、決まる側だけ辿って、到達する基本ブロックを返します。
func reachableBlocks(e *evaluator) []*ssa.BasicBlock {
	fn := e.fr.fn
	if len(fn.Blocks) == 0 {
		return nil
	}
	seen := map[*ssa.BasicBlock]bool{}
	var out []*ssa.BasicBlock
	queue := []*ssa.BasicBlock{fn.Blocks[0]}
	if fn.Recover != nil {
		queue = append(queue, fn.Recover)
	}
	for len(queue) > 0 {
		b := queue[0]
		queue = queue[1:]
		if seen[b] {
			continue
		}
		seen[b] = true
		out = append(out, b)
		queue = append(queue, successors(e, b)...)
	}
	return out
}

// successors は、基本ブロック b の後に辿るブロックを返します。b の終わりの if の条件が frame の束ねで決まれば、決まる側だけ
// を返す。命令の無いブロックは何も返さない。
func successors(e *evaluator, b *ssa.BasicBlock) []*ssa.BasicBlock {
	if len(b.Instrs) == 0 {
		return nil
	}
	if iff, ok := b.Instrs[len(b.Instrs)-1].(*ssa.If); ok {
		if v, known := boolOf(e.eval(iff.Cond)); known {
			if v {
				return b.Succs[:1]
			}
			return b.Succs[1:2]
		}
	}
	return b.Succs
}

// sigKey は、受け手を除いた signature の鍵です。
func sigKey(sig *types.Signature) string {
	var b strings.Builder
	b.WriteString("func(")
	for i := 0; i < sig.Params().Len(); i++ {
		b.WriteString(types.TypeString(sig.Params().At(i).Type(), nil) + ",")
	}
	fmt.Fprintf(&b, "%v)(", sig.Variadic())
	for i := 0; i < sig.Results().Len(); i++ {
		b.WriteString(types.TypeString(sig.Results().At(i).Type(), nil) + ",")
	}
	b.WriteString(")")
	return b.String()
}

// dependsOnField は、値が、型の変換・interface への包み・phi を経て、struct の field の読み出しに依るかを返します。
func dependsOnField(v ssa.Value, seen map[ssa.Value]bool) bool {
	if seen[v] {
		return false
	}
	seen[v] = true
	if isFieldLoad(v) {
		return true
	}
	switch x := v.(type) {
	case *ssa.ChangeType:
		return dependsOnField(x.X, seen)
	case *ssa.Convert:
		return dependsOnField(x.X, seen)
	case *ssa.MakeInterface:
		return dependsOnField(x.X, seen)
	case *ssa.Phi:
		for _, e := range x.Edges {
			if dependsOnField(e, seen) {
				return true
			}
		}
	}
	return false
}

// isFieldLoad は、値が struct の field の読み出し（Field か、FieldAddr の load）かを返します。
func isFieldLoad(v ssa.Value) bool {
	switch x := v.(type) {
	case *ssa.Field:
		return true
	case *ssa.UnOp:
		_, ok := x.X.(*ssa.FieldAddr)
		return x.Op == token.MUL && ok
	}
	return false
}
