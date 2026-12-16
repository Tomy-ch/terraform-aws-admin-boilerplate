package main

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_generateArgv(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		op   operation
		want []string
	}{
		"kms describe-key は --key-id を付ける": {
			operation{"kms", "describe-key", map[string]any{"key-id": "k"}},
			[]string{"kms", "describe-key", "--key-id", "k"},
		},
		"kms list-aliases は任意の引数を省ける": {
			operation{"kms", "list-aliases", nil},
			[]string{"kms", "list-aliases"},
		},
		"kms delete-alias は --alias-name を付ける": {
			operation{"kms", "delete-alias", map[string]any{"alias-name": "alias/a"}},
			[]string{"kms", "delete-alias", "--alias-name", "alias/a"},
		},
		"kms schedule-key-deletion は option を名前の順に並べる": {
			operation{"kms", "schedule-key-deletion", map[string]any{"pending-window-in-days": 7, "key-id": "k"}},
			[]string{"kms", "schedule-key-deletion", "--key-id", "k", "--pending-window-in-days", "7"},
		},
		"sns get-topic-attributes は --topic-arn を付ける": {
			operation{"sns", "get-topic-attributes", map[string]any{"topic-arn": "t"}},
			[]string{"sns", "get-topic-attributes", "--topic-arn", "t"},
		},
		"sns delete-topic は --topic-arn を付ける": {
			operation{"sns", "delete-topic", map[string]any{"topic-arn": "t"}},
			[]string{"sns", "delete-topic", "--topic-arn", "t"},
		},
		"s3api list-object-versions は option を名前の順に並べる": {
			operation{"s3api", "list-object-versions", map[string]any{"prefix": "p/", "bucket": "b"}},
			[]string{"s3api", "list-object-versions", "--bucket", "b", "--prefix", "p/"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := generateArgv(c.op)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	t.Run("同じ操作から何度生成しても同じ argv になる", func(t *testing.T) {
		t.Parallel()

		op := operation{"s3api", "list-object-versions", map[string]any{"prefix": "p/", "bucket": "b"}}
		first, err := generateArgv(op)
		require.NoError(t, err)
		for range 20 {
			again, err := generateArgv(op)
			require.NoError(t, err)
			assert.Equal(t, first, again)
		}
	})

	t.Run("一覧に無い操作は errUnknownOp", func(t *testing.T) {
		t.Parallel()

		_, err := generateArgv(operation{"ssm", "send-command", nil})
		require.ErrorIs(t, err, errUnknownOp)
	})

	for name, op := range map[string]operation{
		"必須の引数の欠け": {"kms", "describe-key", nil},
		"宣言に無い引数":  {"kms", "describe-key", map[string]any{"key-id": "k", "cli-input-json": "{}"}},
		"型の違う値":    {"kms", "schedule-key-deletion", map[string]any{"key-id": "k", "pending-window-in-days": "7"}},
	} {
		t.Run(name+"は errOpArgs", func(t *testing.T) {
			t.Parallel()

			_, err := generateArgv(op)
			require.ErrorIs(t, err, errOpArgs)
		})
	}

	for key, want := range map[[2]string]struct {
		write  bool
		resume string
	}{
		{"kms", "describe-key"}:           {false, ""},
		{"kms", "list-aliases"}:           {false, ""},
		{"kms", "delete-alias"}:           {true, resumePostcondition},
		{"kms", "schedule-key-deletion"}:  {true, resumePostcondition},
		{"sns", "get-topic-attributes"}:   {false, ""},
		{"sns", "delete-topic"}:           {true, resumePostcondition},
		{"s3api", "list-object-versions"}: {false, ""},
	} {
		t.Run(key[0]+" "+key[1]+" の書き込みと再開の型の宣言", func(t *testing.T) {
			t.Parallel()

			spec, ok := opCatalog[key]
			require.True(t, ok)
			assert.Equal(t, want.write, spec.write)
			assert.Equal(t, want.resume, spec.resume)
		})
	}

	t.Run("型付きの操作の一覧は期待した7つだけ", func(t *testing.T) {
		t.Parallel()

		assert.Len(t, opCatalog, 7)
	})
}

func Test_renderValue(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		kind paramKind
		v    any
		want string
	}{
		"文字列はそのまま":              {paramString, "a b", "a b"},
		"int は10進にする":           {paramInt, 7, "7"},
		"int64 は10進にする":         {paramInt, int64(30), "30"},
		"整数の float64（JSON の読み）": {paramInt, float64(7), "7"},
		"2の53乗より1小さい float64":   {paramInt, float64(1<<53 - 1), "9007199254740991"},
		"構造の値は鍵の順の空白の無い JSON":   {paramJSON, map[string]any{"b": 1, "a": []any{"<x>", 2}}, `{"a":["<x>",2],"b":1}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := renderValue(c.kind, c.v)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	for name, c := range map[string]struct {
		kind paramKind
		v    any
	}{
		"文字列でない文字列の引数":   {paramString, 1},
		"小数の int の引数":    {paramInt, 7.5},
		"2の53乗の float64": {paramInt, float64(1 << 53)},
		"無限大":            {paramInt, math.Inf(1)},
		"文字列の int の引数":   {paramInt, "7"},
		"JSON にできない構造の値": {paramJSON, map[string]any{"f": func() {}}},
		"知らない型":          {paramKind(99), "x"},
	} {
		t.Run(name+"は errOpArgs", func(t *testing.T) {
			t.Parallel()

			_, err := renderValue(c.kind, c.v)
			require.ErrorIs(t, err, errOpArgs)
		})
	}
}

func Test_canonicalJSON(t *testing.T) {
	t.Parallel()

	t.Run("map の鍵を並べ、空白と末尾の改行を持たず、HTML の文字を書き換えない", func(t *testing.T) {
		t.Parallel()

		got, err := canonicalJSON(map[string]any{"z": "<&>", "a": map[string]any{"y": 1, "b": nil}})
		require.NoError(t, err)
		assert.JSONEq(t, `{"a":{"b":null,"y":1},"z":"<&>"}`, string(got))
		assert.Equal(t, `{"a":{"b":null,"y":1},"z":"<&>"}`, string(got))
	})

	t.Run("JSON にできない値は errEncode", func(t *testing.T) {
		t.Parallel()

		_, err := canonicalJSON(make(chan int))
		require.ErrorIs(t, err, errEncode)
	})
}
