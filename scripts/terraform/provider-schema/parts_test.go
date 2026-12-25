package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_testPlanLines(t *testing.T) {
	t.Parallel()

	t.Run("Type が test_plan の値だけを順に返す", func(t *testing.T) {
		t.Parallel()
		src := `{"type": "version"}` + "\n" + `{"type": "test_plan", "test_plan": {}}` + "\n" + `{"type": "test_plan"}` + "\n"
		got, err := testPlanLines("p", strings.NewReader(src))
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.NotNil(t, got[0].TestPlan)
		assert.Nil(t, got[1].TestPlan)
	})

	t.Run("空の入力なら空", func(t *testing.T) {
		t.Parallel()
		got, err := testPlanLines("p", strings.NewReader(""))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("JSON として読めなければ errPlanMalformed", func(t *testing.T) {
		t.Parallel()
		_, err := testPlanLines("p", strings.NewReader(`{"type": "test_plan"}`+"\n{"))
		require.ErrorIs(t, err, errPlanMalformed)
	})
}

func Test_resourceSchemasOf(t *testing.T) {
	t.Parallel()

	t.Run("Provider ごとの schema を型ごとに寄せる", func(t *testing.T) {
		t.Parallel()
		got, err := resourceSchemasOf("p", map[string]providerSchema{
			"a": {ResourceSchemas: map[string]resourceSchema{"aws_x": {}, "aws_y": {}}},
			"b": {ResourceSchemas: map[string]resourceSchema{"random_z": {}}},
		})
		require.NoError(t, err)
		assert.Equal(t, map[string]resourceSchema{"aws_x": {}, "aws_y": {}, "random_z": {}}, got)
	})

	t.Run("Provider が無ければ空", func(t *testing.T) {
		t.Parallel()
		got, err := resourceSchemasOf("p", nil)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("同じ型を2つの Provider が持てば errPlanMalformed", func(t *testing.T) {
		t.Parallel()
		_, err := resourceSchemasOf("p", map[string]providerSchema{
			"a": {ResourceSchemas: map[string]resourceSchema{"aws_x": {}}},
			"b": {ResourceSchemas: map[string]resourceSchema{"aws_x": {}}},
		})
		require.ErrorIs(t, err, errPlanMalformed)
	})
}

func Test_uncoveredTypes(t *testing.T) {
	t.Parallel()

	t.Run("managed の変更を数え、schema に無い型を重ねずに現れた順で返す", func(t *testing.T) {
		t.Parallel()
		missing, managed := uncoveredTypes([]resourceChange{
			{Mode: "managed", Type: "aws_b"},
			{Mode: "data", Type: "aws_c"},
			{Mode: "managed", Type: "aws_x"},
			{Mode: "managed", Type: "aws_a"},
			{Mode: "managed", Type: "aws_b"},
		}, map[string]resourceSchema{"aws_x": {}})
		assert.Equal(t, []string{"aws_b", "aws_a"}, missing)
		assert.Equal(t, 4, managed)
	})

	t.Run("managed の変更が無ければ0件", func(t *testing.T) {
		t.Parallel()
		missing, managed := uncoveredTypes([]resourceChange{{Mode: "data", Type: "aws_c"}}, nil)
		assert.Empty(t, missing)
		assert.Zero(t, managed)
	})
}

func Test_planPaths(t *testing.T) {
	t.Parallel()

	t.Run("一覧が無ければ位置引数を返す", func(t *testing.T) {
		t.Parallel()
		got, err := planPaths("", []string{"a.jsonl", "b.jsonl"})
		require.NoError(t, err)
		assert.Equal(t, []string{"a.jsonl", "b.jsonl"}, got)
	})

	t.Run("一覧の空でない行を返す", func(t *testing.T) {
		t.Parallel()
		list := writeFile(t, t.TempDir(), "plans.txt", "a.jsonl\n\nb.jsonl\n")
		got, err := planPaths(list, nil)
		require.NoError(t, err)
		assert.Equal(t, []string{"a.jsonl", "b.jsonl"}, got)
	})

	t.Run("空の一覧なら空", func(t *testing.T) {
		t.Parallel()
		got, err := planPaths(writeFile(t, t.TempDir(), "plans.txt", ""), nil)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("一覧を読めなければ errPlanMalformed", func(t *testing.T) {
		t.Parallel()
		_, err := planPaths(filepath.Join(t.TempDir(), "missing.txt"), nil)
		require.ErrorIs(t, err, errPlanMalformed)
	})
}

func Test_rootEntries(t *testing.T) {
	t.Parallel()

	t.Run("型ごとの書ける引数と非推奨の引数を返す", func(t *testing.T) {
		t.Parallel()
		p := writeFile(t, t.TempDir(), "a.jsonl", planJSONL(providerBody(awsProvider, resourceX, `{"block": {}}`)))
		got, err := rootEntries(p)
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, []string{"legacy", "old"}, got["aws_0"].Deprecated)
		assert.Empty(t, got["aws_1"].Arguments)
	})

	t.Run("開けなければ errPlanMalformed", func(t *testing.T) {
		t.Parallel()
		_, err := rootEntries(filepath.Join(t.TempDir(), "missing.jsonl"))
		require.ErrorIs(t, err, errPlanMalformed)
	})

	t.Run("plan として読めなければその誤り", func(t *testing.T) {
		t.Parallel()
		p := writeFile(t, t.TempDir(), "a.jsonl", `{"type": "version"}`+"\n")
		_, err := rootEntries(p)
		require.ErrorIs(t, err, errPlanMalformed)
	})

	t.Run("どの型も書ける引数を持たなければ errNoArguments", func(t *testing.T) {
		t.Parallel()
		p := writeFile(t, t.TempDir(), "a.jsonl", planJSONL(providerBody(awsProvider, `{"block": {}}`)))
		_, err := rootEntries(p)
		require.ErrorIs(t, err, errNoArguments)
	})
}

func Test_lockVersion(t *testing.T) {
	t.Parallel()

	block := func(t *testing.T, src string) *hclsyntax.Block {
		t.Helper()
		f, diags := hclsyntax.ParseConfig([]byte(src), "l.hcl", hcl.InitialPos)
		require.Empty(t, diags)
		body, ok := f.Body.(*hclsyntax.Body)
		require.True(t, ok)
		require.Len(t, body.Blocks, 1)

		return body.Blocks[0]
	}

	t.Run("version の属性の文字列を返す", func(t *testing.T) {
		t.Parallel()
		got, err := lockVersion(block(t, awsBlock("6.2.0", "h1:a=")))
		require.NoError(t, err)
		assert.Equal(t, "6.2.0", got)
	})

	for name, src := range map[string]string{
		"version が無い":     "provider \"" + awsProvider + "\" {\n  constraints = \">= 6.0.0\"\n}\n",
		"version が参照":     "provider \"" + awsProvider + "\" {\n  version = var.v\n}\n",
		"version が版の形でない": awsBlock("6.2", "h1:a="),
	} {
		t.Run(name+"なら errVersion", func(t *testing.T) {
			t.Parallel()
			_, err := lockVersion(block(t, src))
			require.ErrorIs(t, err, errVersion)
		})
	}
}

func Test_lockVersions(t *testing.T) {
	t.Parallel()

	t.Run("版を重ねずに現れた順で、版ごとの最初の block と Provider の無い lock の数とともに返す", func(t *testing.T) {
		t.Parallel()
		base := t.TempDir()
		writeFile(t, base, "a.hcl", awsLock("6.3.0", "h1:a="))
		writeFile(t, base, "b.hcl", randomBlock)
		writeFile(t, base, "c.hcl", awsBlock("6.2.0", "h1:c="))
		writeFile(t, base, "d.hcl", awsBlock("6.3.0", "h1:d="))
		versions, blocks, absent, err := lockVersions(base, []string{"a.hcl", "b.hcl", "c.hcl", "d.hcl"}, awsProvider)
		require.NoError(t, err)
		assert.Equal(t, []string{"6.3.0", "6.2.0"}, versions)
		assert.Equal(t, map[string][]byte{"6.3.0": []byte(awsBlock("6.3.0", "h1:a=")), "6.2.0": []byte(awsBlock("6.2.0", "h1:c="))}, blocks)
		assert.Equal(t, 1, absent)
	})

	t.Run("lock を読めなければその誤り", func(t *testing.T) {
		t.Parallel()
		_, _, _, err := lockVersions(t.TempDir(), []string{"missing.hcl"}, awsProvider)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "missing.hcl の読み取り")
	})

	t.Run("lock の誤りを返す", func(t *testing.T) {
		t.Parallel()
		base := t.TempDir()
		writeFile(t, base, "a.hcl", awsBlock("6.2", "h1:a="))
		_, _, _, err := lockVersions(base, []string{"a.hcl"}, awsProvider)
		require.ErrorIs(t, err, errVersion)
	})
}
