package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"slices"
	"strconv"
	"strings"

	"scripts/lib/xerrors"
)

const (
	partitionsVar      = "partitions"
	regionsField       = "regions"
	partitionIDSuffix  = "PartitionID"
	regionIDSuffix     = "RegionID"
	endpointsSourceTag = "endpoints_gen.go"
)

var (
	errEndpointsSyntax = xerrors.New("endpoints の Go のソースを解析できません")
	errEndpointsShape  = xerrors.New("endpoints の Go のソースが知らない形です")
	errNoPartitions    = xerrors.New("endpoints から partition を1件も読めません")
	errConstMismatch   = xerrors.New("endpoints の partitions の map が、partition と region の ID の const と一致しません")
)

// partitionSet は partition の ID から、その region の ID の集合（昇順）への写像です。
type partitionSet map[string][]string

// parseEndpoints は、`partitions` の map から partition と region の ID を読みます。読んだ集合は、
// 同じファイルの `*PartitionID` と `*RegionID` の const の集合と突き合わせます（ADR-0702 決定15）。
func parseEndpoints(src []byte) (partitionSet, error) {
	f, err := parser.ParseFile(token.NewFileSet(), endpointsSourceTag, src, parser.SkipObjectResolution)
	if err != nil {
		return nil, xerrors.Wrapf(errEndpointsSyntax, "%v", err)
	}
	consts, partitionIDs, regionIDs, err := idConsts(f)
	if err != nil {
		return nil, err
	}
	lit, err := partitionsLiteral(f)
	if err != nil {
		return nil, err
	}
	set, err := partitionsOf(lit, consts)
	if err != nil {
		return nil, err
	}
	if err := checkConsts(set, partitionIDs, regionIDs); err != nil {
		return nil, err
	}

	return set, nil
}

// partitionsOf は、`partitions` の合成リテラル lit の各要素を partition の ID と region の ID の集合へ読みます。
// 要素の形が違うか、同じ partition が2度あれば errEndpointsShape、1件も無ければ errNoPartitions です。
func partitionsOf(lit *ast.CompositeLit, consts map[string]string) (partitionSet, error) {
	set := partitionSet{}
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			return nil, xerrors.Wrapf(errEndpointsShape, "partitions の要素がキーと値の組ではありません")
		}
		id, err := resolveID(kv.Key, consts)
		if err != nil {
			return nil, err
		}
		if _, dup := set[id]; dup {
			return nil, xerrors.Wrapf(errEndpointsShape, "partition %q が2度あります", id)
		}
		regions, err := regionKeys(kv.Value, consts)
		if err != nil {
			return nil, xerrors.Wrapf(err, "partition %q", id)
		}
		set[id] = regions
	}
	if len(set) == 0 {
		return nil, errNoPartitions
	}

	return set, nil
}

// checkConsts は、set の partition の ID と region の ID が、それぞれ const の partitionIDs と regionIDs（どちらも昇順）と
// 一致するかを検めます。外れれば errConstMismatch です。
func checkConsts(set partitionSet, partitionIDs, regionIDs []string) error {
	if got := slices.Sorted(maps.Keys(set)); !slices.Equal(got, partitionIDs) {
		return xerrors.Wrapf(errConstMismatch, "partitions の map %v / const %v", got, partitionIDs)
	}
	var allRegions []string
	for _, rs := range set {
		allRegions = append(allRegions, rs...)
	}
	slices.Sort(allRegions)
	if !slices.Equal(allRegions, regionIDs) {
		return xerrors.Wrapf(errConstMismatch, "regions の map %d 件 / const %d 件", len(allRegions), len(regionIDs))
	}

	return nil
}

// specName は、値の宣言 spec の index 番目の名前です。
type specName struct {
	spec  *ast.ValueSpec
	index int
}

// name は、宣言された名前を返します。
func (n specName) name() string {
	return n.spec.Names[n.index].Name
}

// specNames は、f のトップレベルの tok（const か var）の宣言の名前を、ソースの順に返します。
func specNames(f *ast.File, tok token.Token) []specName {
	var names []specName
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != tok {
			continue
		}
		for _, spec := range gd.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i := range vs.Names {
				names = append(names, specName{spec: vs, index: i})
			}
		}
	}

	return names
}

// idConsts は、`*PartitionID` と `*RegionID` の const を名前から値へ引ける形で返します。値は文字列の
// リテラルに限ります。
func idConsts(f *ast.File) (map[string]string, []string, []string, error) {
	consts := map[string]string{}
	var partitionIDs, regionIDs []string
	for _, n := range specNames(f, token.CONST) {
		name := n.name()
		isPartition := strings.HasSuffix(name, partitionIDSuffix)
		if !isPartition && !strings.HasSuffix(name, regionIDSuffix) {
			continue
		}
		value, err := constValue(n)
		if err != nil {
			return nil, nil, nil, err
		}
		consts[name] = value
		if isPartition {
			partitionIDs = append(partitionIDs, value)
		} else {
			regionIDs = append(regionIDs, value)
		}
	}
	slices.Sort(partitionIDs)
	slices.Sort(regionIDs)

	return consts, partitionIDs, regionIDs, nil
}

// constValue は、const の名前 n の値の文字列のリテラルを返します。宣言の値が名前と揃っていないか、値が文字列の
// リテラルでなければ errEndpointsShape です。
func constValue(n specName) (string, error) {
	if len(n.spec.Values) != len(n.spec.Names) {
		return "", xerrors.Wrapf(errEndpointsShape, "const %s に値がありません", n.name())
	}
	value, err := stringLiteral(n.spec.Values[n.index])
	if err != nil {
		return "", xerrors.Wrapf(err, "const %s", n.name())
	}

	return value, nil
}

func partitionsLiteral(f *ast.File) (*ast.CompositeLit, error) {
	var found *ast.CompositeLit
	for _, n := range specNames(f, token.VAR) {
		if n.name() != partitionsVar {
			continue
		}
		if found != nil || n.index >= len(n.spec.Values) {
			return nil, xerrors.Wrapf(errEndpointsShape, "var %s が1つの合成リテラルではありません", partitionsVar)
		}
		lit, ok := n.spec.Values[n.index].(*ast.CompositeLit)
		if !ok {
			return nil, xerrors.Wrapf(errEndpointsShape, "var %s が合成リテラルではありません", partitionsVar)
		}
		found = lit
	}
	if found == nil {
		return nil, xerrors.Wrapf(errEndpointsShape, "var %s がありません", partitionsVar)
	}

	return found, nil
}

// regionKeys は、partition の値の `regions` の map のキーを返します。
func regionKeys(value ast.Expr, consts map[string]string) ([]string, error) {
	regionsLit, err := regionsLiteral(value)
	if err != nil {
		return nil, err
	}

	regions := make([]string, 0, len(regionsLit.Elts))
	for _, elt := range regionsLit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			return nil, xerrors.Wrapf(errEndpointsShape, "%s の要素がキーと値の組ではありません", regionsField)
		}
		id, err := resolveID(kv.Key, consts)
		if err != nil {
			return nil, err
		}
		if slices.Contains(regions, id) {
			return nil, xerrors.Wrapf(errEndpointsShape, "region %q が2度あります", id)
		}
		regions = append(regions, id)
	}
	slices.Sort(regions)

	return regions, nil
}

// regionsLiteral は、partition の値 value の `regions` の欄の合成リテラルを返します。value か欄が合成リテラルでないか、
// 欄が無いか2度あれば errEndpointsShape です。
func regionsLiteral(value ast.Expr) (*ast.CompositeLit, error) {
	lit, ok := value.(*ast.CompositeLit)
	if !ok {
		return nil, xerrors.Wrapf(errEndpointsShape, "partition の値が合成リテラルではありません")
	}
	var regionsLit *ast.CompositeLit
	for _, elt := range lit.Elts {
		kv, ok := elt.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if key, ok := kv.Key.(*ast.Ident); !ok || key.Name != regionsField {
			continue
		}
		if regionsLit != nil {
			return nil, xerrors.Wrapf(errEndpointsShape, "%s が2度あります", regionsField)
		}
		if regionsLit, ok = kv.Value.(*ast.CompositeLit); !ok {
			return nil, xerrors.Wrapf(errEndpointsShape, "%s が合成リテラルではありません", regionsField)
		}
	}
	if regionsLit == nil {
		return nil, xerrors.Wrapf(errEndpointsShape, "%s がありません", regionsField)
	}

	return regionsLit, nil
}

func resolveID(expr ast.Expr, consts map[string]string) (string, error) {
	if ident, ok := expr.(*ast.Ident); ok {
		value, found := consts[ident.Name]
		if !found {
			return "", xerrors.Wrapf(errEndpointsShape, "ID の const %s がありません", ident.Name)
		}

		return value, nil
	}

	return stringLiteral(expr)
}

func stringLiteral(expr ast.Expr) (string, error) {
	lit, ok := expr.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", xerrors.Wrapf(errEndpointsShape, "文字列のリテラルではありません")
	}
	value, err := strconv.Unquote(lit.Value)
	if err != nil {
		return "", xerrors.Wrapf(errEndpointsShape, "%v", err)
	}

	return value, nil
}
