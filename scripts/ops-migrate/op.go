package main

import (
	"bytes"
	"encoding/json"
	"math"
	"sort"
	"strconv"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 再開の型（ADR-0606 決定14）。書き込みの操作だけが持つ。
const (
	resumeToken         = "token"
	resumePostcondition = "postcondition"
	resumeReplan        = "replan"
)

// paramKind は、操作の引数の値の型です。
type paramKind int

const (
	paramString paramKind = iota
	paramInt
	// paramJSON は構造の値で、鍵の順に並べた空白の無い JSON にする。
	paramJSON
)

// paramSpec は、操作の1つの引数です。name は CLI の完全な option の名前から `--` を外したもの。
type paramSpec struct {
	name     string
	kind     paramKind
	required bool
}

// opSpec は、型付きの操作1つの宣言です。write でない操作は読み取りの閉じた一覧に入り、plan の段で許せる。targets は、
// 要求の対象を名指す引数の名前で、照合（verify）が行と CloudTrail の event を対象まで照らすのに使う。
type opSpec struct {
	write   bool
	resume  string
	params  []paramSpec
	targets []string
}

// opCatalog は、型付きの操作の閉じた一覧です（サービスと操作 → 宣言）。
var opCatalog = map[[2]string]opSpec{
	{"kms", "describe-key"}: {params: []paramSpec{{"key-id", paramString, true}}, targets: []string{"key-id"}},
	{"kms", "list-aliases"}: {params: []paramSpec{{"key-id", paramString, false}}, targets: []string{"key-id"}},
	{"kms", "delete-alias"}: {
		write: true, resume: resumePostcondition,
		params: []paramSpec{{"alias-name", paramString, true}}, targets: []string{"alias-name"},
	},
	{"kms", "schedule-key-deletion"}: {
		write: true, resume: resumePostcondition,
		params:  []paramSpec{{"key-id", paramString, true}, {"pending-window-in-days", paramInt, false}},
		targets: []string{"key-id"},
	},
	{"sns", "get-topic-attributes"}: {params: []paramSpec{{"topic-arn", paramString, true}}, targets: []string{"topic-arn"}},
	{"sns", "delete-topic"}: {
		write: true, resume: resumePostcondition,
		params: []paramSpec{{"topic-arn", paramString, true}}, targets: []string{"topic-arn"},
	},
	{"s3api", "list-object-versions"}: {
		params:  []paramSpec{{"bucket", paramString, true}, {"prefix", paramString, false}},
		targets: []string{"bucket", "prefix"},
	},
}

// operation は、型付きの操作です。Args の鍵は paramSpec の name です。
type operation struct {
	Service   string         `json:"service"`
	Operation string         `json:"operation"`
	Args      map[string]any `json:"args"`
}

// generateArgv は、op から argv を一通りに生成します。option は完全な名前だけを名前の順に並べ、省略・重複・`=` の
// 形を作らない。一覧に無い操作は errUnknownOp、宣言に無い引数・必須の欠け・型の違いは errOpArgs です。
func generateArgv(op operation) ([]string, error) {
	spec, ok := opCatalog[[2]string{op.Service, op.Operation}]
	if !ok {
		return nil, xerrors.Wrapf(errUnknownOp, "%s %s", op.Service, op.Operation)
	}

	params := map[string]paramSpec{}
	for _, p := range spec.params {
		params[p.name] = p
		if _, has := op.Args[p.name]; p.required && !has {
			return nil, xerrors.Wrapf(errOpArgs, "%s %s: 必須の引数 %s がありません", op.Service, op.Operation, p.name)
		}
	}

	names := make([]string, 0, len(op.Args))
	for name := range op.Args {
		if _, ok := params[name]; !ok {
			return nil, xerrors.Wrapf(errOpArgs, "%s %s: 引数 %s は宣言にありません", op.Service, op.Operation, name)
		}
		names = append(names, name)
	}
	sort.Strings(names)

	argv := []string{op.Service, op.Operation}
	for _, name := range names {
		v, err := renderValue(params[name].kind, op.Args[name])
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s %s: 引数 %s", op.Service, op.Operation, name)
		}
		argv = append(argv, "--"+name, v)
	}

	return argv, nil
}

// renderValue は、引数の値を argv の1要素にします。型が違えば errOpArgs です。
func renderValue(kind paramKind, v any) (string, error) {
	switch kind {
	case paramString:
		if s, ok := v.(string); ok {
			return s, nil
		}
	case paramInt:
		switch n := v.(type) {
		case int:
			return strconv.Itoa(n), nil
		case int64:
			return strconv.FormatInt(n, 10), nil
		case float64:
			if n == math.Trunc(n) && math.Abs(n) < 1<<53 {
				return strconv.FormatInt(int64(n), 10), nil
			}
		}
	case paramJSON:
		b, err := canonicalJSON(v)
		if err != nil {
			return "", xerrors.Wrapf(errOpArgs, "%v", err)
		}

		return string(b), nil
	}

	return "", xerrors.Wrapf(errOpArgs, "値 %v（%T）は型が違います", v, v)
}

// canonicalJSON は、v を空白の無い JSON にします。map の鍵は順に並び、構造体の鍵は宣言の順に並ぶ。HTML の文字は
// 書き換えない。
func canonicalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, xerrors.Wrapf(errEncode, "%v", err)
	}

	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}
