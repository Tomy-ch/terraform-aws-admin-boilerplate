package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/testenv"
)

// writeTree は、dir の下に files（相対パス → 中身）を書き、空の roots を作ります。
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for _, r := range roots {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, r), 0o750))
	}
	for rel, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}
}

const rootTF = `terraform {
	required_providers {
		aws = {
			source  = "hashicorp/aws"
			version = "~> 6.0"
		}
	}
	backend "s3" {}
}
`

const usecaseTF = `data "aws_ssm_parameter" "ids" {
	name = "/p/ids"
}

resource "aws_ssm_parameter" "contract" {
	name  = "/${var.project}/contract"
	type  = "String"
	value = "x"
}

resource "aws_iam_openid_connect_provider" "github" {
	url = "https://token.actions.githubusercontent.com"
}

resource "aws_chatbot_slack_channel_configuration" "this" {
	configuration_name = "c"
}

resource "aws_route53_zone" "this" {
	name = var.zone_name
}

resource "aws_s3_bucket" "b" {}

data "aws_caller_identity" "current" {}
`

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("接触点の候補を、種類・相手・ファイル・行の順に TSV で出す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"env/dev/versions.tf":               rootTF,
			"usecases/u/main.tf":                usecaseTF,
			"modules/m/versions.tf":             "terraform {\n  required_providers {\n    aws = { source = \"hashicorp/aws\" }\n  }\n}\n",
			"env/dev/.terraform/modules/x/v.tf": "terraform {\n  backend \"local\" {}\n}\n",
			"usecases/u/README.md":              "backend \"s3\"\n",
			"usecases/u/tests/basic.tftest.hcl": "run \"x\" {}\n",
		})
		var out bytes.Buffer
		code, err := run([]string{"list"}, dir, &out)
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, strings.Join([]string{
			"chat-channel\taws_chatbot_slack_channel_configuration.this\tusecases/u/main.tf:15",
			"dns-zone\tvar.zone_name\tusecases/u/main.tf:19",
			"oidc-provider\t\"https://token.actions.githubusercontent.com\"\tusecases/u/main.tf:11",
			"parameter-read\t\"/p/ids\"\tusecases/u/main.tf:1",
			"parameter-write\t\"/${var.project}/contract\"\tusecases/u/main.tf:5",
			"provider\thashicorp/aws\tenv/dev/versions.tf:3",
			"provider\thashicorp/aws\tmodules/m/versions.tf:3",
			"state-backend\ts3\tenv/dev/versions.tf:8",
		}, "\n")+"\n", out.String())
	})

	t.Run("同じ種類と相手は、ファイルと行の順に並べる", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		p := "data \"aws_ssm_parameter\" \"a\" {\n  name = \"/x\"\n}\n\ndata \"aws_ssm_parameter\" \"b\" {\n  name = \"/x\"\n}\n"
		writeTree(t, dir, map[string]string{"usecases/b/main.tf": p, "usecases/a/main.tf": p})
		var out bytes.Buffer
		_, err := run([]string{"list"}, dir, &out)
		require.NoError(t, err)
		assert.Equal(t, "parameter-read\t\"/x\"\tusecases/a/main.tf:1\nparameter-read\t\"/x\"\tusecases/a/main.tf:5\n"+
			"parameter-read\t\"/x\"\tusecases/b/main.tf:1\nparameter-read\t\"/x\"\tusecases/b/main.tf:5\n", out.String())
	})

	t.Run("複数行の式の相手は、空白を1つに詰める", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"usecases/u/main.tf": "data \"aws_ssm_parameter\" \"a\" {\n  name = join(\"/\", [\n    \"a\",\n    \"b\",\n  ])\n}\n"})
		var out bytes.Buffer
		_, err := run([]string{"list"}, dir, &out)
		require.NoError(t, err)
		assert.Equal(t, "parameter-read\tjoin(\"/\", [ \"a\", \"b\", ])\tusecases/u/main.tf:1\n", out.String())
	})

	t.Run("使い方の誤りは終了コード 2 で、何も出さない", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{nil, {"run"}, {"list", "x"}} {
			var out bytes.Buffer
			code, err := run(args, t.TempDir(), &out)
			require.ErrorIs(t, err, errUsage, args)
			assert.Equal(t, 2, code, args)
			assert.Empty(t, out.String(), args)
		}
	})

	t.Run("走査の root が無ければ errNoRoot", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "usecases"), 0o750))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "env"), 0o750))
		var out bytes.Buffer
		code, err := run([]string{"list"}, dir, &out)
		require.ErrorIs(t, err, errNoRoot)
		assert.Equal(t, 2, code)
		assert.Contains(t, err.Error(), "modules")
	})

	t.Run("走査の root がファイルなら errNoRoot", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, nil)
		require.NoError(t, os.Remove(filepath.Join(dir, "env")))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "env"), nil, 0o600))
		_, err := run([]string{"list"}, dir, &bytes.Buffer{})
		require.ErrorIs(t, err, errNoRoot)
	})

	t.Run(".tf が0件なら errNoInput で、成功で返さない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"usecases/u/README.md": "x\n", "env/dev/.terraform/v.tf": rootTF})
		var out bytes.Buffer
		code, err := run([]string{"list"}, dir, &out)
		require.ErrorIs(t, err, errNoInput)
		assert.Equal(t, 2, code)
		assert.Empty(t, out.String())
	})

	t.Run("接触点が0件なら errNoContacts で、成功で返さない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"usecases/u/main.tf": "resource \"aws_s3_bucket\" \"b\" {}\n"})
		var out bytes.Buffer
		code, err := run([]string{"list"}, dir, &out)
		require.ErrorIs(t, err, errNoContacts)
		assert.Equal(t, 2, code)
		assert.Empty(t, out.String())
	})

	t.Run("読めない入力は errRead で、途中まで出さない", func(t *testing.T) {
		t.Parallel()
		for name, files := range map[string]map[string]string{
			"解釈できない HCL":       {"env/dev/versions.tf": rootTF, "usecases/u/main.tf": "resource \"x\" {"},
			".tf.json":         {"env/dev/versions.tf": rootTF, "usecases/u/main.tf.json": "{}"},
			"source の無い要求":     {"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws = { version = \"~> 6.0\" }\n  }\n}\n"},
			"version だけの古い書き方": {"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws = \"~> 6.0\"\n  }\n}\n"},
			"リテラルでない source":   {"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws = { source = var.s }\n  }\n}\n"},
			"空の source":        {"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws = { source = \"\" }\n  }\n}\n"},
			"ラベルが2つの backend":  {"env/dev/versions.tf": "terraform {\n  backend \"s3\" \"x\" {}\n}\n"},
		} {
			dir := t.TempDir()
			writeTree(t, dir, files)
			var out bytes.Buffer
			code, err := run([]string{"list"}, dir, &out)
			require.ErrorIs(t, err, errRead, name)
			assert.Equal(t, 2, code, name)
			assert.Empty(t, out.String(), name)
		}
	})

	t.Run("通常のファイルでない .tf は errRead", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"usecases/u/real.txt": rootTF})
		require.NoError(t, os.Symlink(filepath.Join(dir, "usecases/u/real.txt"), filepath.Join(dir, "usecases/u/link.tf")))
		_, err := run([]string{"list"}, dir, &bytes.Buffer{})
		require.ErrorIs(t, err, errRead)
		assert.Contains(t, err.Error(), "link.tf")
	})

	t.Run("読む権限の無い .tf は errRead", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root はファイルの読み取りの権限を無視する")
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"env/dev/versions.tf": rootTF})
		require.NoError(t, os.Chmod(filepath.Join(dir, "env/dev/versions.tf"), 0o000))
		_, err := run([]string{"list"}, dir, &bytes.Buffer{})
		require.ErrorIs(t, err, errRead)
	})

	t.Run("行頭の数が AST の数と合わなければ errCount", func(t *testing.T) {
		t.Parallel()
		for name, body := range map[string]string{
			"ヒアドキュメントの中の backend":      "locals {\n  x = <<EOT\n  backend \"s3\" {\nEOT\n}\n" + rootTF,
			"ヒアドキュメントの中の required":     "locals {\n  x = <<EOT\n  required_providers {\nEOT\n}\n" + rootTF,
			"ブロックコメントの中の resource":     rootTF + "/*\nresource \"aws_route53_zone\" \"x\" {\n*/\n",
			"字下げした resource（fmt の外の形）": rootTF + "  resource \"aws_route53_zone\" \"x\" {\n  name = \"a\"\n}\n",
		} {
			dir := t.TempDir()
			writeTree(t, dir, map[string]string{"env/dev/versions.tf": body})
			var out bytes.Buffer
			code, err := run([]string{"list"}, dir, &out)
			require.ErrorIs(t, err, errCount, name)
			assert.Equal(t, 2, code, name)
			assert.Empty(t, out.String(), name)
		}
	})
}

func Test_listTF(t *testing.T) {
	t.Parallel()

	t.Run(".tf だけを、.terraform の下を除いて辞書順に返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"usecases/b/main.tf": "", "env/a/main.tf": "", "modules/m/x.tf": "",
			"usecases/b/README.md": "", "env/a/.terraform/v.tf": "", "usecases/b/tests/t.tftest.hcl": "",
		})
		got, err := listTF(dir)
		require.NoError(t, err)
		assert.Equal(t, []string{"env/a/main.tf", "modules/m/x.tf", "usecases/b/main.tf"}, got)
	})

	t.Run("root が無ければ errNoRoot、.tf が0件なら errNoInput", func(t *testing.T) {
		t.Parallel()
		_, err := listTF(t.TempDir())
		require.ErrorIs(t, err, errNoRoot)
		dir := t.TempDir()
		writeTree(t, dir, nil)
		_, err = listTF(dir)
		require.ErrorIs(t, err, errNoInput)
	})

	t.Run("降りられないディレクトリは errRead", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root はディレクトリの読み取りの権限を無視する")
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"env/a/main.tf": ""})
		locked := filepath.Join(dir, "env/a")
		require.NoError(t, os.Chmod(locked, 0o000))
		t.Cleanup(func() { _ = os.Chmod(locked, 0o750) })
		_, err := listTF(dir)
		require.ErrorIs(t, err, errRead)
	})
}

func Test_tfFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{"env/a.tf": "", "env/b.md": "", "env/c.tf.json": "{}"})
	require.NoError(t, os.Symlink(filepath.Join(dir, "env/a.tf"), filepath.Join(dir, "env/d.tf")))
	entries, err := os.ReadDir(filepath.Join(dir, "env"))
	require.NoError(t, err)
	got := map[string]string{}
	errs := map[string]error{}
	for _, e := range entries {
		got[e.Name()], errs[e.Name()] = tfFile(dir, filepath.Join(dir, "env", e.Name()), e)
	}

	t.Run("通常の .tf は相対パス、ほかの拡張子は空で誤りも返さない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "env/a.tf", got["a.tf"])
		require.NoError(t, errs["a.tf"])
		assert.Empty(t, got["b.md"])
		require.NoError(t, errs["b.md"])
	})

	t.Run(".tf.json と通常のファイルでない .tf は errRead", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, errs["c.tf.json"], errRead)
		require.ErrorIs(t, errs["d.tf"], errRead)
		assert.Empty(t, got["c.tf.json"])
		assert.Empty(t, got["d.tf"])
	})
}

func Test_fileContacts(t *testing.T) {
	t.Parallel()

	t.Run("terraform block と一覧の型の候補を、宣言の順に返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"env/main.tf": "resource \"aws_route53_zone\" \"z\" {\n  name = \"a\"\n}\n\n" + rootTF})
		got, err := fileContacts(dir, "env/main.tf")
		require.NoError(t, err)
		assert.Equal(t, []contact{
			{Kind: "dns-zone", Counterpart: `"a"`, File: "env/main.tf", Line: 1},
			{Kind: kindProvider, Counterpart: "hashicorp/aws", File: "env/main.tf", Line: 7},
			{Kind: kindBackend, Counterpart: "s3", File: "env/main.tf", Line: 12},
		}, got)
	})

	t.Run("候補の無いファイルは空で、誤りも返さない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"env/main.tf": "locals {}\n"})
		got, err := fileContacts(dir, "env/main.tf")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("無いファイル・解釈できない HCL は errRead、数が合わなければ errCount", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"env/broken.tf": "resource \"x\" {",
			"env/count.tf":  "locals {\n  x = <<EOT\n  backend \"s3\" {\nEOT\n}\n",
		})
		_, err := fileContacts(dir, "env/missing.tf")
		require.ErrorIs(t, err, errRead)
		_, err = fileContacts(dir, "env/broken.tf")
		require.ErrorIs(t, err, errRead)
		_, err = fileContacts(dir, "env/count.tf")
		require.ErrorIs(t, err, errCount)
		assert.Contains(t, err.Error(), "backend の AST 0 個、行頭 1 個")
	})
}

func Test_terraformContacts(t *testing.T) {
	t.Parallel()

	t.Run("backend と required_providers の要求を返し、それぞれの block の数を数える", func(t *testing.T) {
		t.Parallel()
		src := "terraform {\n  required_providers {\n    aws = { source = \"hashicorp/aws\" }\n  }\n  required_providers {\n  }\n  backend \"s3\" {}\n}\n"
		f, diags := hclsyntax.ParseConfig([]byte(src), "x.tf", hcl.InitialPos)
		require.False(t, diags.HasErrors())
		tf := f.Body.(*hclsyntax.Body).Blocks[0]
		got, nb, np, err := terraformContacts("x.tf", tf)
		require.NoError(t, err)
		assert.Equal(t, []contact{
			{Kind: kindProvider, Counterpart: "hashicorp/aws", File: "x.tf", Line: 3},
			{Kind: kindBackend, Counterpart: "s3", File: "x.tf", Line: 7},
		}, got)
		assert.Equal(t, 1, nb)
		assert.Equal(t, 2, np)
	})
}

func Test_readErr(t *testing.T) {
	t.Parallel()
	err := readErr("env/a.tf", errors.New("boom"))
	require.ErrorIs(t, err, errRead)
	assert.Contains(t, err.Error(), "env/a.tf: boom")
}

func Test_providerSource(t *testing.T) {
	t.Parallel()

	t.Run("引用符で囲んだ鍵の source も読み、ほかの鍵は飛ばす", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws = {\n      (var.k) = \"x\"\n      version = \"~> 6.0\"\n      \"source\" = \"hashicorp/aws\"\n    }\n  }\n}\n"})
		var out bytes.Buffer
		_, err := run([]string{"list"}, dir, &out)
		require.NoError(t, err)
		assert.Equal(t, "provider\thashicorp/aws\tenv/dev/versions.tf:3\n", out.String())
	})
}

func Test_blockContact(t *testing.T) {
	t.Parallel()

	t.Run("一覧の外の型と、block と型の組が違うものは接触点にしない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"env/dev/versions.tf": rootTF,
			"usecases/u/main.tf":  "data \"aws_route53_zone\" \"z\" {\n  name = \"a\"\n}\n\nresource \"aws_kms_key\" \"k\" {}\n",
		})
		var out bytes.Buffer
		_, err := run([]string{"list"}, dir, &out)
		require.NoError(t, err)
		assert.NotContains(t, out.String(), "usecases/u/main.tf")
	})
}

func Test_kindAlternation(t *testing.T) {
	t.Parallel()

	t.Run("block と型の組ごとの行頭だけに当たる", func(t *testing.T) {
		t.Parallel()
		assert.True(t, kindLine.MatchString("resource \"aws_route53_zone\" \"x\" {"))
		assert.True(t, kindLine.MatchString("data \"aws_ssm_parameter\" \"x\" {"))
		assert.False(t, kindLine.MatchString("data \"aws_route53_zone\" \"x\" {"))
		assert.False(t, kindLine.MatchString("resource \"aws_route53_zone_association\" \"x\" {"))
		assert.False(t, kindLine.MatchString("  resource \"aws_route53_zone\" \"x\" {"))
	})
}

func Test_compareContact(t *testing.T) {
	t.Parallel()

	t.Run("種類・相手・ファイル・行の順に比べる", func(t *testing.T) {
		t.Parallel()
		base := contact{Kind: "b", Counterpart: "b", File: "b", Line: 2}
		for _, c := range []struct {
			other contact
			want  int
		}{
			{contact{Kind: "a", Counterpart: "z", File: "z", Line: 9}, 1},
			{contact{Kind: "b", Counterpart: "a", File: "z", Line: 9}, 1},
			{contact{Kind: "b", Counterpart: "b", File: "a", Line: 9}, 1},
			{contact{Kind: "b", Counterpart: "b", File: "b", Line: 1}, 1},
			{contact{Kind: "b", Counterpart: "b", File: "b", Line: 2}, 0},
			{contact{Kind: "b", Counterpart: "b", File: "b", Line: 3}, -1},
		} {
			got := compareContact(base, c.other)
			assert.Equal(t, c.want, sign(got), c.other)
		}
	})
}

func sign(n int) int {
	switch {
	case n > 0:
		return 1
	case n < 0:
		return -1
	}
	return 0
}
