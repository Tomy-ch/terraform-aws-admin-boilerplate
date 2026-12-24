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

// listErr は、dir に list を走らせ、終了コード 2 で何も出さなかったことを確かめて、誤りを返します。
func listErr(t *testing.T, dir string) error {
	t.Helper()
	var out bytes.Buffer
	code, err := run([]string{"list"}, dir, lexDecls, &out)
	require.Error(t, err)
	assert.Equal(t, 2, code)
	assert.Empty(t, out.String())
	return err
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
	slack_channel_id = var.channel
	slack_team_id    = var.team
}

resource "aws_route53_zone" "this" {
	name = var.zone_name
}

resource "aws_s3_bucket" "b" {}

data "aws_caller_identity" "current" {}

data "aws_ssoadmin_instances" "this" {}

resource "aws_ecr_repository" "app" {
	name = "app"
}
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
		code, err := run([]string{"list"}, dir, lexDecls, &out)
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, strings.Join([]string{
			"chat-channel\tvar.team, var.channel\tusecases/u/main.tf:15",
			"dns-zone\tvar.zone_name\tusecases/u/main.tf:20",
			"identity-center\taws_ssoadmin_instances.this\tusecases/u/main.tf:28",
			"image-repository\t\"app\"\tusecases/u/main.tf:30",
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
		_, err := run([]string{"list"}, dir, lexDecls, &out)
		require.NoError(t, err)
		assert.Equal(t, "parameter-read\t\"/x\"\tusecases/a/main.tf:1\nparameter-read\t\"/x\"\tusecases/a/main.tf:5\n"+
			"parameter-read\t\"/x\"\tusecases/b/main.tf:1\nparameter-read\t\"/x\"\tusecases/b/main.tf:5\n", out.String())
	})

	t.Run("複数行の式の相手は、空白を1つに詰める", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"usecases/u/main.tf": "data \"aws_ssm_parameter\" \"a\" {\n  name = join(\"/\", [\n    \"a\",\n    \"b\",\n  ])\n}\n"})
		var out bytes.Buffer
		_, err := run([]string{"list"}, dir, lexDecls, &out)
		require.NoError(t, err)
		assert.Equal(t, "parameter-read\tjoin(\"/\", [ \"a\", \"b\", ])\tusecases/u/main.tf:1\n", out.String())
	})

	t.Run("使い方の誤りは終了コード 2 で、何も出さない", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{nil, {"run"}, {"list", "x"}} {
			var out bytes.Buffer
			code, err := run(args, t.TempDir(), lexDecls, &out)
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
		err := listErr(t, dir)
		require.ErrorIs(t, err, errNoRoot)
		assert.Contains(t, err.Error(), "modules")
	})

	t.Run("走査の root がファイルなら errNoRoot", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, nil)
		require.NoError(t, os.Remove(filepath.Join(dir, "env")))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "env"), nil, 0o600))
		require.ErrorIs(t, listErr(t, dir), errNoRoot)
	})

	t.Run(".tf が0件なら errNoInput で、成功で返さない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"usecases/u/README.md": "x\n", "env/dev/.terraform/v.tf": rootTF})
		var out bytes.Buffer
		code, err := run([]string{"list"}, dir, lexDecls, &out)
		require.ErrorIs(t, err, errNoInput)
		assert.Equal(t, 2, code)
		assert.Empty(t, out.String())
	})

	t.Run("接触点が0件なら errNoContacts で、成功で返さない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"usecases/u/main.tf": "resource \"aws_s3_bucket\" \"b\" {}\n"})
		var out bytes.Buffer
		code, err := run([]string{"list"}, dir, lexDecls, &out)
		require.ErrorIs(t, err, errNoContacts)
		assert.Equal(t, 2, code)
		assert.Empty(t, out.String())
	})

	t.Run("読めない入力は errRead で、途中まで出さない", func(t *testing.T) {
		t.Parallel()
		for name, files := range map[string]map[string]string{
			"解釈できない HCL":                   {"env/dev/versions.tf": rootTF, "usecases/u/main.tf": "resource \"x\" {"},
			".tf.json":                     {"env/dev/versions.tf": rootTF, "usecases/u/main.tf.json": "{}"},
			"リテラルでない source":               {"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws = { source = var.s }\n  }\n}\n"},
			"空の source":                    {"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws = { source = \"\" }\n  }\n}\n"},
			"改行を含む source":                 {"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws = { source = \"hashicorp/aws\\nx\" }\n  }\n}\n"},
			"読めない鍵":                        {"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws = { (var.k) = \"x\" }\n  }\n}\n"},
			"object でも文字列でもない要求":           {"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws = var.x\n  }\n}\n"},
			"required_providers の中の block": {"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws {\n      source = \"hashicorp/aws\"\n    }\n  }\n}\n"},
			"ラベルの付いた terraform":            {"env/dev/versions.tf": "terraform \"x\" {\n  backend \"s3\" {}\n}\n"},
			"ラベルが2つの backend":              {"env/dev/versions.tf": "terraform {\n  backend \"s3\" \"x\" {}\n}\n"},
			"名前の無い resource":               {"env/dev/versions.tf": rootTF, "usecases/u/main.tf": "  resource \"aws_ssm_parameter\" {\n  name = \"a\"\n}\n"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				writeTree(t, dir, files)
				require.ErrorIs(t, listErr(t, dir), errRead)
			})
		}
	})

	t.Run("通常のファイルでない .tf は errRead", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"usecases/u/real.txt": rootTF})
		require.NoError(t, os.Symlink(filepath.Join(dir, "usecases/u/real.txt"), filepath.Join(dir, "usecases/u/link.tf")))
		err := listErr(t, dir)
		require.ErrorIs(t, err, errRead)
		assert.Contains(t, err.Error(), "link.tf")
	})

	t.Run("読む権限の無い .tf は errRead", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root はファイルの読み取りの権限を無視する")
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"env/dev/versions.tf": rootTF})
		require.NoError(t, os.Chmod(filepath.Join(dir, "env/dev/versions.tf"), 0o000))
		require.ErrorIs(t, listErr(t, dir), errRead)
	})

	t.Run("コメント・文字列・ヒアドキュメントの中の宣言に似た行は拾わず、字下げした宣言は拾う", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		body := "locals {\n  x = <<EOT\nresource \"aws_route53_zone\" \"h\" {\n  backend \"s3\" {\nEOT\n}\n" +
			"/*\nresource \"aws_route53_zone\" \"c\" {\n*/\n# data \"aws_ssm_parameter\" \"c\" {\n" +
			"  resource \"aws_route53_zone\" \"z\" {\n  name = \"a\"\n}\n" +
			"terraform {\n  required_providers { aws = { source = \"hashicorp/aws\" } }\n}\n"
		writeTree(t, dir, map[string]string{"env/dev/main.tf": body})
		var out bytes.Buffer
		_, err := run([]string{"list"}, dir, lexDecls, &out)
		require.NoError(t, err)
		assert.Equal(t, "dns-zone\t\"a\"\tenv/dev/main.tf:11\nprovider\thashicorp/aws\tenv/dev/main.tf:15\n", out.String())
	})

	t.Run("source を書かない要求は、Terraform と同じく hashicorp/<名前> を補う", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws = { version = \"~> 6.0\" }\n    random = \"~> 3.0\"\n  }\n}\n"})
		var out bytes.Buffer
		_, err := run([]string{"list"}, dir, lexDecls, &out)
		require.NoError(t, err)
		assert.Equal(t, "provider\thashicorp/aws\tenv/dev/versions.tf:3\nprovider\thashicorp/random\tenv/dev/versions.tf:4\n", out.String())
	})

	t.Run("ディレクトリへの symlink は、root でもその下でも飛ばさずに誤りにする", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"env/dev/versions.tf": rootTF, "other/x/main.tf": rootTF})
		require.NoError(t, os.Symlink(filepath.Join(dir, "other/x"), filepath.Join(dir, "usecases/linked")))
		err := listErr(t, dir)
		require.ErrorIs(t, err, errRead)
		assert.Contains(t, err.Error(), "linked")

		dir = t.TempDir()
		writeTree(t, dir, map[string]string{"env/dev/versions.tf": rootTF, "other/m/x.tf": rootTF})
		require.NoError(t, os.Remove(filepath.Join(dir, "modules")))
		require.NoError(t, os.Symlink(filepath.Join(dir, "other/m"), filepath.Join(dir, "modules")))
		require.ErrorIs(t, listErr(t, dir), errNoRoot)
	})

	t.Run("タブを含む欄は errField で、先に並ぶ正しい行も出さない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		// 正しい provider の行が先に並ぶので、確かめる前に書く実装なら、その行が出る。
		writeTree(t, dir, map[string]string{"env/dev/versions.tf": rootTF, "env/stg/backend.tf": "terraform {\n  backend \"s\\t3\" {}\n}\n"})
		require.ErrorIs(t, listErr(t, dir), errField)
	})

	t.Run("宣言の間のコメント・エスケープしたラベルも、構文の木と同じに読む", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"env/dev/versions.tf": "terraform {\n  required_providers {\n    aws /* c\n    */ = { source = \"hashicorp/aws\" }\n  }\n}\n",
			"usecases/u/main.tf": "resource /* c\nc */ \"aws_route53_zone\" /* d */ \"z\" /* e */ {\n  name = \"a\"\n}\n\n" +
				"resource \"\\u0061ws_route53_zone\" \"y\" {\n  name = \"b\"\n}\n",
		})
		var out bytes.Buffer
		_, err := run([]string{"list"}, dir, lexDecls, &out)
		require.NoError(t, err)
		assert.Equal(t, "dns-zone\t\"a\"\tusecases/u/main.tf:1\ndns-zone\t\"b\"\tusecases/u/main.tf:6\nprovider\thashicorp/aws\tenv/dev/versions.tf:3\n", out.String())
	})

	t.Run("後のファイルで宣言の位置が食い違えば errCount で、先に読んだファイルの候補も出さない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"env/dev/versions.tf": rootTF, "usecases/u/main.tf": usecaseTF})
		dropLater := func(rel string, src []byte) ([]decl, error) {
			if rel == "usecases/u/main.tf" {
				return nil, nil
			}
			return lexDecls(rel, src)
		}
		var out bytes.Buffer
		code, err := run([]string{"list"}, dir, dropLater, &out)
		require.ErrorIs(t, err, errCount)
		assert.Equal(t, 2, code)
		assert.Empty(t, out.String())
	})

	t.Run("書き出しに失敗すれば errWrite で、終了コード 2", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"env/dev/versions.tf": rootTF})
		code, err := run([]string{"list"}, dir, lexDecls, failWriter{})
		require.ErrorIs(t, err, errWrite)
		assert.Equal(t, 2, code)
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
		got, err := fileContacts(dir, "env/main.tf", lexDecls)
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
		got, err := fileContacts(dir, "env/main.tf", lexDecls)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("無いファイル・解釈できない HCL・ラベルの数の誤った data は errRead", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"env/broken.tf": "resource \"x\" {",
			"env/label.tf":  "data \"aws_ssm_parameter\" {\n}\n",
		})
		_, err := fileContacts(dir, "env/missing.tf", lexDecls)
		require.ErrorIs(t, err, errRead)
		_, err = fileContacts(dir, "env/broken.tf", lexDecls)
		require.ErrorIs(t, err, errRead)
		_, err = fileContacts(dir, "env/label.tf", lexDecls)
		require.ErrorIs(t, err, errRead)
	})
}

func Test_sourceContacts(t *testing.T) {
	t.Parallel()

	t.Run("字句の経路が宣言を拾い損ねれば、構文の木の側が拾っていても errCount", func(t *testing.T) {
		t.Parallel()
		none := func(string, []byte) ([]decl, error) { return nil, nil }
		_, err := sourceContacts("x.tf", []byte(rootTF), none)
		require.ErrorIs(t, err, errCount)
		assert.Contains(t, err.Error(), "x.tf")
	})

	t.Run("字句の経路の誤りはそのまま返す", func(t *testing.T) {
		t.Parallel()
		boom := func(rel string, _ []byte) ([]decl, error) { return nil, readErr(rel, errors.New("boom")) }
		_, err := sourceContacts("x.tf", []byte(rootTF), boom)
		require.ErrorIs(t, err, errRead)
	})

	t.Run("両方の経路が合えば候補を返す", func(t *testing.T) {
		t.Parallel()
		got, err := sourceContacts("x.tf", []byte(rootTF), lexDecls)
		require.NoError(t, err)
		assert.Equal(t, []contact{
			{Kind: kindProvider, Counterpart: "hashicorp/aws", File: "x.tf", Line: 3},
			{Kind: kindBackend, Counterpart: "s3", File: "x.tf", Line: 8},
		}, got)
	})
}

func Test_impliedSource(t *testing.T) {
	t.Parallel()

	t.Run("組み込みの terraform だけ terraform.io/builtin、ほかは hashicorp を補う", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "terraform.io/builtin/terraform", impliedSource("terraform"))
		assert.Equal(t, "hashicorp/aws", impliedSource("aws"))
	})
}

func Test_terraformContacts(t *testing.T) {
	t.Parallel()

	t.Run("backend と required_providers の要求を、突き合わせの宣言とともに返す", func(t *testing.T) {
		t.Parallel()
		src := "terraform {\n  required_providers {\n    aws = { source = \"hashicorp/aws\" }\n  }\n  required_providers {\n  }\n  backend \"s3\" {}\n}\n"
		got, ds, err := terraformContacts("x.tf", parseBlock(t, src))
		require.NoError(t, err)
		assert.Equal(t, []contact{
			{Kind: kindProvider, Counterpart: "hashicorp/aws", File: "x.tf", Line: 3},
			{Kind: kindBackend, Counterpart: "s3", File: "x.tf", Line: 7},
		}, got)
		assert.Equal(t, []decl{{What: "required_providers", Line: 2}, {What: kindProvider, Line: 3}, {What: "required_providers", Line: 5}, {What: "backend", Line: 7}}, ds)
	})

	t.Run("ラベルの誤り・required_providers の中の block・null や数の source は errRead", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{
			"terraform \"x\" {\n}\n",
			"terraform {\n  backend {}\n}\n",
			"terraform {\n  required_providers \"x\" {\n  }\n}\n",
			"terraform {\n  required_providers {\n    aws {}\n  }\n}\n",
			"terraform {\n  required_providers {\n    aws = { source = null }\n  }\n}\n",
			"terraform {\n  required_providers {\n    aws = { source = 1 }\n  }\n}\n",
			"terraform {\n  required_providers {\n    aws = null\n  }\n}\n",
		} {
			t.Run(src, func(t *testing.T) {
				t.Parallel()
				_, _, err := terraformContacts("x.tf", parseBlock(t, src))
				require.ErrorIs(t, err, errRead)
			})
		}
	})
}

// parseBlock は、src の最初のトップレベルの block を返します。
func parseBlock(t *testing.T, src string) *hclsyntax.Block {
	t.Helper()
	f, diags := hclsyntax.ParseConfig([]byte(src), "x.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors(), diags.Error())
	body, ok := f.Body.(*hclsyntax.Body)
	require.True(t, ok)
	require.NotEmpty(t, body.Blocks)
	return body.Blocks[0]
}

// failWriter は、書き込みを常に失敗させます。
type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func Test_readErr(t *testing.T) {
	t.Parallel()

	t.Run("パスと原因を添えた errRead を返す", func(t *testing.T) {
		t.Parallel()
		err := readErr("env/a.tf", errors.New("boom"))
		require.ErrorIs(t, err, errRead)
		assert.Contains(t, err.Error(), "env/a.tf: boom")
	})
}

func Test_providerSource(t *testing.T) {
	t.Parallel()
	read := func(t *testing.T, entry string) (string, error) {
		t.Helper()
		b := parseBlock(t, "required_providers {\n  aws = "+entry+"\n}\n")
		return providerSource("aws", b.Body.Attributes["aws"])
	}

	t.Run("source を読み、引用符の鍵とほかの鍵も受ける。書かなければ hashicorp/<名前> を補う", func(t *testing.T) {
		t.Parallel()
		for entry, want := range map[string]string{
			`{ source = "example/aws" }`:                              "example/aws",
			`{ version = "~> 6.0", "source" = "example.com/ns/aws" }`: "example.com/ns/aws",
			`{ version = "~> 6.0" }`:                                  "hashicorp/aws",
			`{ source = "example.com:8443/acme/aws" }`:                "example.com:8443/acme/aws",
			`"~> 6.0"`: "hashicorp/aws",
		} {
			got, err := read(t, entry)
			require.NoError(t, err, entry)
			assert.Equal(t, want, got, entry)
		}
	})

	t.Run("source を書かない組み込みの terraform は terraform.io/builtin/terraform", func(t *testing.T) {
		t.Parallel()
		b := parseBlock(t, "required_providers {\n  terraform = {}\n}\n")
		got, err := providerSource("terraform", b.Body.Attributes["terraform"])
		require.NoError(t, err)
		assert.Equal(t, "terraform.io/builtin/terraform", got)
	})

	t.Run("読めない鍵・リテラルでない値・形の誤った source は誤り", func(t *testing.T) {
		t.Parallel()
		for _, entry := range []string{
			`{ (var.k) = "x" }`, `{ source = var.s }`, `{ source = "" }`, `{ source = "aws" }`,
			`{ source = "a/b/c/d" }`, `{ source = "hashicorp/a ws" }`, `{ source = "hashicorp/a_ws" }`,
			`{ source = "hashicorp/.." }`, `{ source = "registry:8443/acme/aws" }`, `{ source = "registry/acme/aws" }`, `{ source = "-x/aws" }`, `{ source = "x/aws-" }`, `{ source = "ex..com/x/aws" }`, `var.x`, `1`,
		} {
			_, err := read(t, entry)
			require.Error(t, err, entry)
		}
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
		_, err := run([]string{"list"}, dir, lexDecls, &out)
		require.NoError(t, err)
		assert.Equal(t, "provider\thashicorp/aws\tenv/dev/versions.tf:3\nstate-backend\ts3\tenv/dev/versions.tf:8\n", out.String())
	})

	t.Run("相手は一覧の属性の順に、在るものだけをつなぎ、どれも無ければ address", func(t *testing.T) {
		t.Parallel()
		for src, want := range map[string]string{
			"resource \"aws_chatbot_slack_channel_configuration\" \"c\" {\n  slack_channel_id = var.ch\n  slack_team_id = var.team\n}\n": "var.team, var.ch",
			"resource \"aws_chatbot_slack_channel_configuration\" \"c\" {\n  slack_channel_id = var.ch\n}\n":                             "var.ch",
			"resource \"aws_chatbot_slack_channel_configuration\" \"c\" {\n}\n":                                                          "aws_chatbot_slack_channel_configuration.c",
		} {
			t.Run(want, func(t *testing.T) {
				t.Parallel()
				c, ok := blockContact("x.tf", []byte(src), parseBlock(t, src))
				require.True(t, ok)
				assert.Equal(t, contact{Kind: "chat-channel", Counterpart: want, File: "x.tf", Line: 1}, c)
			})
		}
	})

	t.Run("一覧の外の型は false", func(t *testing.T) {
		t.Parallel()
		src := "resource \"aws_kms_key\" \"k\" {}\n"
		_, ok := blockContact("x.tf", []byte(src), parseBlock(t, src))
		assert.False(t, ok)
	})
}

func Test_checkFields(t *testing.T) {
	t.Parallel()

	t.Run("タブも改行も無く空でない欄は通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkFields(contact{Kind: "k", Counterpart: "c", File: "f.tf", Line: 1}))
	})

	t.Run("タブ・LF・CR を含む欄と空の欄は errField", func(t *testing.T) {
		t.Parallel()
		for name, c := range map[string]contact{
			"相手のタブ":   {Kind: "k", Counterpart: "a\tb", File: "f.tf"},
			"相手の LF":  {Kind: "k", Counterpart: "a\nb", File: "f.tf"},
			"相手の CR":  {Kind: "k", Counterpart: "a\rb", File: "f.tf"},
			"ファイルのタブ": {Kind: "k", Counterpart: "c", File: "f\t.tf"},
			"空の種類":    {Kind: "", Counterpart: "c", File: "f.tf"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, checkFields(c), errField)
			})
		}
	})
}

func Test_objectKey(t *testing.T) {
	t.Parallel()
	parse := func(t *testing.T, src string) hclsyntax.Expression {
		t.Helper()
		e, diags := hclsyntax.ParseExpression([]byte(src), "x", hcl.InitialPos)
		require.False(t, diags.HasErrors())
		return e
	}

	t.Run("識別子と文字列のリテラルの鍵は名前を返す", func(t *testing.T) {
		t.Parallel()
		for src, want := range map[string]string{"source": "source", `"source"`: "source"} {
			got, err := objectKey(parse(t, src))
			require.NoError(t, err, src)
			assert.Equal(t, want, got, src)
		}
	})

	t.Run("参照と数の鍵は誤り", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{"var.k", "1"} {
			_, err := objectKey(parse(t, src))
			require.Error(t, err, src)
		}
	})
}

func Test_compareDecls(t *testing.T) {
	t.Parallel()

	t.Run("並びが違っても、種類と行の集合が同じなら通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, compareDecls("x.tf", []decl{{"backend", 3}, {"provider", 2}}, []decl{{"provider", 2}, {"backend", 3}}))
		require.NoError(t, compareDecls("x.tf", []decl{{"provider", 9}, {"provider", 2}}, []decl{{"provider", 2}, {"provider", 9}}))
	})

	t.Run("数が同じでも行が違えば errCount", func(t *testing.T) {
		t.Parallel()
		err := compareDecls("x.tf", []decl{{"resource aws_route53_zone", 3}}, []decl{{"resource aws_route53_zone", 9}})
		require.ErrorIs(t, err, errCount)
		assert.Contains(t, err.Error(), "x.tf")
	})

	t.Run("数と行が同じでも種類が違えば errCount", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, compareDecls("x.tf", []decl{{"backend", 3}}, []decl{{"provider", 3}}), errCount)
	})

	t.Run("片方にだけある宣言は errCount", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, compareDecls("x.tf", []decl{{"backend", 3}}, nil), errCount)
		require.ErrorIs(t, compareDecls("x.tf", nil, []decl{{"backend", 3}}), errCount)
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
