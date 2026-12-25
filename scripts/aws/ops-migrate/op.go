package main

import (
	"bytes"
	"encoding/json"
	"math"
	"sort"
	"strconv"

	"scripts/lib/xerrors"
)

// 再開の型（ADR-0606 決定14）。書き込みの操作だけが持つ。
const (
	resumeToken         = "token"
	resumePostcondition = "postcondition"
	resumeReplan        = "replan"
)

type paramKind int

const (
	paramString paramKind = iota
	paramInt
	// paramJSON は構造の値で、鍵の順に並べた空白の無い JSON にする。
	paramJSON
)

// `name` には CLI オプションの完全名を `--` を外して指定する。
type paramSpec struct {
	name     string
	kind     paramKind
	required bool
}

// `write` が偽の操作は plan で許可できる読み取りの一覧に入る。`targets` には、CloudTrail の event と行の要求先を照合するための引数名を指定する。
type opSpec struct {
	write   bool
	resume  string
	params  []paramSpec
	targets []string
}

// 複数の操作が名指す引数の名前。
const (
	paramKeyID    = "key-id"
	paramTopicARN = "topic-arn"
)

// opDescribeKey は、鍵の状態を読む kms の操作の名前です。書き込みの前提と後の確かめの読み取りが使う。
const opDescribeKey = "describe-key"

var opCatalog = map[[2]string]opSpec{
	{"kms", opDescribeKey}:  {params: []paramSpec{{paramKeyID, paramString, true}}, targets: []string{paramKeyID}},
	{"kms", "list-aliases"}: {params: []paramSpec{{paramKeyID, paramString, false}}, targets: []string{paramKeyID}},
	{"kms", "delete-alias"}: {
		write: true, resume: resumePostcondition,
		params: []paramSpec{{"alias-name", paramString, true}}, targets: []string{"alias-name"},
	},
	{"kms", "schedule-key-deletion"}: {
		write: true, resume: resumePostcondition,
		params:  []paramSpec{{paramKeyID, paramString, true}, {"pending-window-in-days", paramInt, false}},
		targets: []string{paramKeyID},
	},
	{"sns", "get-topic-attributes"}: {params: []paramSpec{{paramTopicARN, paramString, true}}, targets: []string{paramTopicARN}},
	{"sns", "delete-topic"}: {
		write: true, resume: resumePostcondition,
		params: []paramSpec{{paramTopicARN, paramString, true}}, targets: []string{paramTopicARN},
	},
	{"s3api", "list-object-versions"}: {
		params:  []paramSpec{{"bucket", paramString, true}, {"prefix", paramString, false}},
		targets: []string{"bucket", "prefix"},
	},
}

// `Args` のキーには `paramSpec.name` を使う。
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
