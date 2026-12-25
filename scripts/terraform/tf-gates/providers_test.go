package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/testenv"
	"scripts/lib/tflock"
)

func Test_requiredProviders(t *testing.T) {
	t.Parallel()

	t.Run("ディレクトリの .tf の required_providers を、重複を除いて辞書順で返す", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{
			"versions.tf":  awsRequired,
			"other.tf":     "terraform {\n  required_providers {\n    aws = { source = \"HashiCorp/AWS\" }\n    r = { source = \"example.com/x/random\" }\n  }\n}\n",
			"main.tf":      "resource \"aws_s3_bucket\" \"b\" {}\n",
			"x.tftest.hcl": "run \"x\" {}\n",
		})
		got, err := requiredProviders(dir)
		require.NoError(t, err)
		assert.Equal(t, []string{"example.com/x/random", "registry.terraform.io/hashicorp/aws"}, got)
	})

	t.Run("required_providers が無ければ空", func(t *testing.T) {
		t.Parallel()
		got, err := requiredProviders(tree(t, map[string]string{"main.tf": "terraform {\n  required_version = \">= 1.0\"\n}\n"}))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run(".tf が1つも無ければ空", func(t *testing.T) {
		t.Parallel()
		got, err := requiredProviders(tree(t, map[string]string{"README.md": ""}))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run(".tf で終わるディレクトリは読まない", func(t *testing.T) {
		t.Parallel()
		got, err := requiredProviders(tree(t, map[string]string{"x.tf/versions.tf": awsRequired}))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("複数の .tf と terraform block の要求を集め、同じ provider は1件に畳む", func(t *testing.T) {
		t.Parallel()
		got, err := requiredProviders(tree(t, map[string]string{"a.tf": awsRequired + awsRequired, "b.tf": awsRequired}))
		require.NoError(t, err)
		assert.Equal(t, []string{"registry.terraform.io/hashicorp/aws"}, got)
	})

	t.Run(".tf.json があれば errProviders", func(t *testing.T) {
		t.Parallel()
		_, err := requiredProviders(tree(t, map[string]string{"main.tf": "", "versions.tf.json": "{}"}))
		require.ErrorIs(t, err, errProviders)
	})

	t.Run("読めない .tf はエラー", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root はファイルの読み取りの権限を無視する")
		dir := tree(t, map[string]string{"versions.tf": awsRequired})
		require.NoError(t, os.Chmod(filepath.Join(dir, "versions.tf"), 0o000))
		_, err := requiredProviders(dir)
		require.Error(t, err)
	})

	t.Run("無いディレクトリはエラー", func(t *testing.T) {
		t.Parallel()
		_, err := requiredProviders(filepath.Join(t.TempDir(), "no-such"))
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_requiredIn(t *testing.T) {
	t.Parallel()

	for name, src := range map[string]string{
		"HCL として壊れている":  "terraform {\n",
		"source の無い要求":  "terraform {\n  required_providers {\n    aws = { version = \"6.0.0\" }\n  }\n}\n",
		"文字列だけの古い書き方":   "terraform {\n  required_providers {\n    aws = \"6.0.0\"\n  }\n}\n",
		"評価できない source": "terraform {\n  required_providers {\n    aws = { source = var.x }\n  }\n}\n",
		"数の source":     "terraform {\n  required_providers {\n    aws = { source = 1 }\n  }\n}\n",
	} {
		t.Run(name+"は errProviders", func(t *testing.T) {
			t.Parallel()
			_, err := requiredIn([]byte(src), "x.tf")
			require.ErrorIs(t, err, errProviders)
		})
	}

	t.Run("terraform block の外の required_providers は読まない", func(t *testing.T) {
		t.Parallel()
		got, err := requiredIn([]byte("locals {\n  x = 1\n}\n"), "x.tf")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("configuration_aliases を持つ要求の source を読む", func(t *testing.T) {
		t.Parallel()
		got, err := requiredIn([]byte(requiredBlock(`{ source = "hashicorp/aws", configuration_aliases = [aws.shared_key] }`)), "x.tf")
		require.NoError(t, err)
		assert.Equal(t, []string{"registry.terraform.io/hashicorp/aws"}, got)
	})
}

func Test_providerAddr(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ in, want string }{
		"host を省いた形は Terraform Registry の名前にする": {"HashiCorp/aws", "registry.terraform.io/hashicorp/aws"},
		"host を持つ形は小文字にするだけ":                    {"Example.com/x/y", "example.com/x/y"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, providerAddr(c.in))
		})
	}
}

func Test_planLock(t *testing.T) {
	t.Parallel()

	c := canonical{decls: []tflock.Decl{{Name: "aws", Source: "hashicorp/aws", Version: "6.73.0"}}, content: []byte(testLock)}

	t.Run("正本と同じ集合を要求するディレクトリには置くと決める", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{"versions.tf": awsRequired})
		got, err := planLock(dir, c)
		require.NoError(t, err)
		assert.Equal(t, lockPlan{path: filepath.Join(dir, tflock.LockFile), place: true}, got)
		assert.NoFileExists(t, filepath.Join(dir, tflock.LockFile), "決めるだけで書かない")
	})

	t.Run("provider を要求しないディレクトリには置かないと決める", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{"main.tf": "", tflock.LockFile: "stale"})
		got, err := planLock(dir, c)
		require.NoError(t, err)
		assert.False(t, got.place)
		assert.Equal(t, "stale", readFile(t, filepath.Join(dir, tflock.LockFile)), "決めるだけで消さない")
	})

	for name, c2 := range map[string]struct {
		files map[string]string
		c     canonical
	}{
		"正本に無い provider を要求する": {map[string]string{"versions.tf": strings.Replace(awsRequired, "hashicorp/aws", "hashicorp/random", 1)}, c},
		"正本の一部だけを要求する":         {map[string]string{"versions.tf": awsRequired}, canonical{decls: append(append([]tflock.Decl{}, c.decls...), tflock.Decl{Name: "r", Source: "hashicorp/random", Version: "3.0.0"}), content: c.content}},
		"要求を読めない":              {map[string]string{"versions.tf": "terraform {\n"}, c},
	} {
		t.Run(name+"なら errProviders で、既存の lock も変えない", func(t *testing.T) {
			t.Parallel()
			files := map[string]string{tflock.LockFile: "stale"}
			for k, v := range c2.files {
				files[k] = v
			}
			dir := tree(t, files)
			_, err := planLock(dir, c2.c)
			require.ErrorIs(t, err, errProviders)
			assert.Equal(t, "stale", readFile(t, filepath.Join(dir, tflock.LockFile)))
		})
	}
}

func Test_applyLock(t *testing.T) {
	t.Parallel()

	t.Run("置くなら正本の lock を書く", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{tflock.LockFile: "stale"})
		require.NoError(t, applyLock(lockPlan{path: filepath.Join(dir, tflock.LockFile), place: true}, []byte(testLock)))
		assert.Equal(t, testLock, readFile(t, filepath.Join(dir, tflock.LockFile)))
	})

	t.Run("置かないなら前の lock を消し、無くてもよい", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{tflock.LockFile: "stale"})
		p := lockPlan{path: filepath.Join(dir, tflock.LockFile)}
		require.NoError(t, applyLock(p, []byte(testLock)))
		assert.NoFileExists(t, p.path)
		require.NoError(t, applyLock(p, []byte(testLock)))
	})

	t.Run("書けなければエラー", func(t *testing.T) {
		t.Parallel()
		require.Error(t, applyLock(lockPlan{path: filepath.Join(t.TempDir(), "no-such", tflock.LockFile), place: true}, []byte(testLock)))
	})

	t.Run("消せなければエラー", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{tflock.LockFile + "/x": ""})
		require.Error(t, applyLock(lockPlan{path: filepath.Join(dir, tflock.LockFile)}, []byte(testLock)))
	})
}

// entryAttr は src の required_providers の local の要求を返す。
func entryAttr(t *testing.T, src, local string) *hclsyntax.Attribute {
	t.Helper()
	file, diags := hclsyntax.ParseConfig([]byte(src), "x.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors(), diags.Error())
	body, ok := file.Body.(*hclsyntax.Body)
	require.True(t, ok)
	attr := body.Blocks[0].Body.Blocks[0].Body.Attributes[local]
	require.NotNil(t, attr)
	return attr
}

func requiredBlock(entry string) string {
	return "terraform {\n  required_providers {\n    aws = " + entry + "\n  }\n}\n"
}

func Test_readEntry(t *testing.T) {
	t.Parallel()

	t.Run("source と configuration_aliases を読み、version は読まない", func(t *testing.T) {
		t.Parallel()
		e, err := readEntry("aws", entryAttr(t, requiredBlock(`{ source = "hashicorp/aws", version = ">= 6.0.0", configuration_aliases = [aws.shared_key, aws.east] }`), "aws"), "x.tf")
		require.NoError(t, err)
		assert.Equal(t, providerEntry{source: "hashicorp/aws", aliases: []string{"aws.shared_key", "aws.east"}}, e)
	})

	t.Run("引用符付きの項目の名前も読む", func(t *testing.T) {
		t.Parallel()
		e, err := readEntry("aws", entryAttr(t, requiredBlock(`{ "source" = "hashicorp/aws", "configuration_aliases" = [aws.shared_key] }`), "aws"), "x.tf")
		require.NoError(t, err)
		assert.Equal(t, providerEntry{source: "hashicorp/aws", aliases: []string{"aws.shared_key"}}, e)
	})

	t.Run("configuration_aliases が無ければ別名は空", func(t *testing.T) {
		t.Parallel()
		e, err := readEntry("aws", entryAttr(t, requiredBlock(`{ source = "hashicorp/aws" }`), "aws"), "x.tf")
		require.NoError(t, err)
		assert.Empty(t, e.aliases)
	})

	for name, entry := range map[string]string{
		"source の無い要求":  `{ version = "6.0.0" }`,
		"文字列だけの古い書き方":   `"6.0.0"`,
		"評価できない source": `{ source = var.x }`,
		"null の source": `{ source = null }`,
		"読めない別名":        `{ source = "hashicorp/aws", configuration_aliases = [aws] }`,
	} {
		t.Run(name+"は errProviders", func(t *testing.T) {
			t.Parallel()
			_, err := readEntry("aws", entryAttr(t, requiredBlock(entry), "aws"), "x.tf")
			require.ErrorIs(t, err, errProviders)
		})
	}
}

func Test_readAliases(t *testing.T) {
	t.Parallel()

	alias := func(t *testing.T, list string) hcl.Expression {
		t.Helper()
		expr, diags := hclsyntax.ParseExpression([]byte(list), "x.tf", hcl.InitialPos)
		require.False(t, diags.HasErrors(), diags.Error())
		return expr
	}

	t.Run("<local>.<別名> の並びを、その順で返す", func(t *testing.T) {
		t.Parallel()
		got, err := readAliases("aws", alias(t, "[aws.b, aws.a]"), "x.tf")
		require.NoError(t, err)
		assert.Equal(t, []string{"aws.b", "aws.a"}, got)
	})

	for name, list := range map[string]string{
		"並びでない":            "aws.a",
		"別名の無い参照":          "[aws]",
		"別の provider への参照": "[google.a]",
		"3段の参照":            "[aws.a.b]",
		"添字の参照":            `[aws["a"]]`,
		"文字列":              `["aws.a"]`,
	} {
		t.Run(name+"は errProviders", func(t *testing.T) {
			t.Parallel()
			_, err := readAliases("aws", alias(t, list), "x.tf")
			require.ErrorIs(t, err, errProviders)
		})
	}
}

func Test_configurationAliases(t *testing.T) {
	t.Parallel()

	t.Run("ディレクトリの .tf の別名を、重複を除いて辞書順で返す", func(t *testing.T) {
		t.Parallel()
		d := tree(t, map[string]string{
			"a.tf":      requiredBlock(`{ source = "hashicorp/aws", configuration_aliases = [aws.z, aws.a] }`),
			"b.tf":      requiredBlock(`{ source = "hashicorp/aws", configuration_aliases = [aws.a] }`),
			"c.tf.json": "{}",
			"note.md":   "configuration_aliases",
		})
		got, err := configurationAliases(d)
		require.NoError(t, err)
		assert.Equal(t, []string{"aws.a", "aws.z"}, got)
	})

	t.Run("別名を宣言しなければ空", func(t *testing.T) {
		t.Parallel()
		got, err := configurationAliases(tree(t, map[string]string{"main.tf": requiredBlock(`{ source = "hashicorp/aws" }`)}))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("壊れた HCL と読めない別名は errProviders", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{"terraform {\n", requiredBlock(`{ source = "hashicorp/aws", configuration_aliases = "aws.a" }`)} {
			_, err := configurationAliases(tree(t, map[string]string{"main.tf": src}))
			require.ErrorIs(t, err, errProviders)
		}
	})

	t.Run("ディレクトリを読めなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := configurationAliases(filepath.Join(t.TempDir(), "none"))
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_entryKey(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ src, want string }{
		"裸の識別子":      {src: "source", want: "source"},
		"引用符付きの文字列":  {src: `"source"`, want: "source"},
		"数":          {src: "1", want: ""},
		"参照の式":       {src: "var.x", want: ""},
		"テンプレートの文字列": {src: `"${var.x}"`, want: ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			expr, diags := hclsyntax.ParseExpression([]byte(c.src), "x.tf", hcl.InitialPos)
			require.False(t, diags.HasErrors(), diags.Error())
			assert.Equal(t, c.want, entryKey(expr))
		})
	}
}

func Test_parseTFBody(t *testing.T) {
	t.Parallel()

	t.Run("HCL の本体を返す", func(t *testing.T) {
		t.Parallel()
		body, err := parseTFBody([]byte(requiredBlock(`{ source = "hashicorp/aws" }`)), "x.tf")
		require.NoError(t, err)
		require.Len(t, body.Blocks, 1)
		assert.Equal(t, "terraform", body.Blocks[0].Type)
	})

	t.Run("壊れた HCL は、ファイル名を名指す errProviders", func(t *testing.T) {
		t.Parallel()
		_, err := parseTFBody([]byte("terraform {\n"), "x.tf")
		require.ErrorIs(t, err, errProviders)
		assert.Contains(t, err.Error(), "x.tf: ")
	})
}

func Test_forEachProviderEntry(t *testing.T) {
	t.Parallel()

	body := func(t *testing.T, src string) *hclsyntax.Body {
		t.Helper()
		b, err := parseTFBody([]byte(src), "x.tf")
		require.NoError(t, err)
		return b
	}

	t.Run("terraform block の required_providers の要求だけを、local の名前とともに渡す", func(t *testing.T) {
		t.Parallel()
		src := requiredBlock(`{ source = "hashicorp/aws", configuration_aliases = [aws.a] }`) +
			"locals {\n  required_providers = 1\n}\n"
		got := map[string]providerEntry{}
		err := forEachProviderEntry(body(t, src), "x.tf", func(local string, e providerEntry) error {
			got[local] = e
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, map[string]providerEntry{"aws": {source: "hashicorp/aws", aliases: []string{"aws.a"}}}, got)
	})

	t.Run("読めない要求は errProviders で、fn を呼ばない", func(t *testing.T) {
		t.Parallel()
		called := false
		err := forEachProviderEntry(body(t, requiredBlock(`{ version = "6.0.0" }`)), "x.tf", func(string, providerEntry) error {
			called = true
			return nil
		})
		require.ErrorIs(t, err, errProviders)
		assert.False(t, called)
	})

	t.Run("fn のエラーで止め、そのエラーを返す", func(t *testing.T) {
		t.Parallel()
		errStop := errors.New("stop")
		src := requiredBlock(`{ source = "hashicorp/aws" }`) + requiredBlock(`{ source = "example/aws" }`)
		var got []providerEntry
		err := forEachProviderEntry(body(t, src), "x.tf", func(_ string, e providerEntry) error {
			got = append(got, e)
			return errStop
		})
		require.ErrorIs(t, err, errStop)
		assert.Equal(t, []providerEntry{{source: "hashicorp/aws"}}, got, "先頭の terraform block の要求だけを渡して止める")
	})
}

func Test_forEachRequiredProvider(t *testing.T) {
	t.Parallel()

	attrs := func(t *testing.T, src string) hclsyntax.Attributes {
		t.Helper()
		b, err := parseTFBody([]byte("required_providers {\n"+src+"}\n"), "x.tf")
		require.NoError(t, err)
		require.Len(t, b.Blocks, 1)
		return b.Blocks[0].Body.Attributes
	}

	t.Run("block の要求をすべて、local の名前とともに渡す", func(t *testing.T) {
		t.Parallel()
		src := "aws = { source = \"hashicorp/aws\", configuration_aliases = [aws.a] }\nrandom = { source = \"hashicorp/random\" }\n"
		got := map[string]providerEntry{}
		var locals []string
		err := forEachRequiredProvider(attrs(t, src), "x.tf", func(local string, e providerEntry) error {
			got[local] = e
			locals = append(locals, local)
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, map[string]providerEntry{
			"aws":    {source: "hashicorp/aws", aliases: []string{"aws.a"}},
			"random": {source: "hashicorp/random"},
		}, got)
		assert.ElementsMatch(t, []string{"aws", "random"}, locals, "要求はそれぞれ1回だけ渡す")
	})

	t.Run("要求の無い block は fn を呼ばない", func(t *testing.T) {
		t.Parallel()
		called := false
		err := forEachRequiredProvider(attrs(t, ""), "x.tf", func(string, providerEntry) error {
			called = true
			return nil
		})
		require.NoError(t, err)
		assert.False(t, called)
	})

	t.Run("読めない要求は errProviders で、fn を呼ばない", func(t *testing.T) {
		t.Parallel()
		called := false
		err := forEachRequiredProvider(attrs(t, "aws = { version = \"6.0.0\" }\n"), "x.tf", func(string, providerEntry) error {
			called = true
			return nil
		})
		require.ErrorIs(t, err, errProviders)
		assert.False(t, called)
	})

	t.Run("fn のエラーで止め、そのエラーを返す", func(t *testing.T) {
		t.Parallel()
		errStop := errors.New("stop")
		src := "aws = { source = \"hashicorp/aws\" }\nrandom = { source = \"hashicorp/random\" }\n"
		calls := 0
		err := forEachRequiredProvider(attrs(t, src), "x.tf", func(string, providerEntry) error {
			calls++
			return errStop
		})
		require.ErrorIs(t, err, errStop)
		assert.Equal(t, 1, calls)
	})
}

func Test_fileAliases(t *testing.T) {
	t.Parallel()

	t.Run("ファイルの要求の別名を返す", func(t *testing.T) {
		t.Parallel()
		d := tree(t, map[string]string{"a.tf": requiredBlock(`{ source = "hashicorp/aws", configuration_aliases = [aws.z, aws.a] }`)})
		got, err := fileAliases(filepath.Join(d, "a.tf"))
		require.NoError(t, err)
		assert.Equal(t, []string{"aws.z", "aws.a"}, got)
	})

	t.Run("壊れた HCL は errProviders", func(t *testing.T) {
		t.Parallel()
		d := tree(t, map[string]string{"a.tf": "terraform {\n"})
		_, err := fileAliases(filepath.Join(d, "a.tf"))
		require.ErrorIs(t, err, errProviders)
	})

	t.Run("ファイルを読めなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := fileAliases(filepath.Join(t.TempDir(), "none.tf"))
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}
