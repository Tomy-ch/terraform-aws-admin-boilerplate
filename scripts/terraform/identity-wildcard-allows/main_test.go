package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/testenv"
)

const (
	keyCombo  = `{"address": "aws_iam_role_policy.this[\"cleanup\"]", "sid": "ReadKeys", "actions": ["kms:DescribeKey"], "resources": ["arn:{partition}:kms:{region}:{account_id}:key/*"], "condition": null}`
	eastCombo = `{"address": "aws_iam_role_policy.this[\"cleanup\"]", "sid": "ReadEastKeys", "actions": ["kms:DescribeKey"], "resources": ["arn:aws:kms:us-east-1:{account_id}:key/*"], "condition": null}`
	moveCombo = `{"address": "aws_iam_policy.governance_5[0]", "sid": "MoveMemberAccounts", "actions": ["organizations:MoveAccount"], "resources": ["arn:{partition}:organizations::{account_id}:account/*"], "condition": null}`
	planCombo = `{"address": "aws_iam_role_policy.this[\"plan\"]", "sid": "WritePlanOutput", "actions": ["s3:PutObject"], "resources": ["arn:{partition}:s3:::{env}-tfplan/pr/*"], "condition": null}`
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ Markdown の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

// declJSON は、2つの root の宣言。rows・s3 は JSON の断片で、statements は確定した行と直す途中の行を持つ。
func declJSON(rows, s3 string) string {
	return `{"policy_plan": {"deployment_identity_wildcard_allows": {
  "roots": ["env-a-identity", "env-b-identity"],
  "root_values": {
    "env-a-identity": {"partition": "aws", "region": "ap-northeast-1", "account_id": "111111111111", "env": "a"},
    "env-b-identity": {"partition": "aws", "region": "ap-northeast-1", "account_id": "222222222222", "env": "b"}
  },
  "exception_rows": ` + rows + `,
  "exception_rows_without_combos": {"S2": "G2", "S3": null},
  "s3_object_statements": ` + s3 + `,
  "groups_in_progress": ["9"],
  "statements": [
    {"address": "aws_iam_role_policy.this[\"cleanup\"]", "sid": "ReadKeys", "roots": ["env-a-identity", "env-b-identity"], "basis": "R1"},
    {"address": "aws_iam_role_policy.this[\"cleanup\"]", "sid": "ReadEastKeys", "roots": ["env-a-identity"], "basis": "R1"},
    {"address": "aws_iam_policy.governance_5[0]", "sid": "MoveMemberAccounts", "roots": ["env-a-identity"], "basis": "G2"},
    {"address": "aws_iam_role_policy.this[\"plan\"]", "sid": "WritePlanOutput", "roots": ["env-a-identity", "env-b-identity"], "basis": "S3 object"},
    {"address": "aws_iam_policy.boundary[\"x\"]", "sid": "Publish", "roots": ["env-a-identity", "env-b-identity"], "basis": "直す途中（群9）"}
  ]
}}}`
}

var soundDecl = declJSON(`{"R1": [`+keyCombo+`, `+eastCombo+`], "G2": [`+moveCombo+`]}`, `[`+planCombo+`]`)

const exceptionTable = `    | 行 | 対象の role・policy と文 | 用途 | resource 型と補足 |
    | --- | --- | --- | --- |
    | R1 | ` + "`ReadKeys` と `ReadEastKeys`" + ` | 鍵を読む | key |
    | G2 | ` + "`MoveMemberAccounts`" + ` | アカウントを動かす | account |
    | S2 | ` + "`MoveMemberAccounts` の target" + ` | target を動かす | target。組は G2 の組 |
    | S3 | ` + "`UpdateType`" + ` | 型を更新する | type。` + "`cloudformation:UpdateStackSet`、`arn:aws:cloudformation:*::type/x`" + `、条件なし |
`

const s3Table = `    | 文（role または policy） | 理由 | 対象外 |
    | --- | --- | --- |
    | ` + "`WritePlanOutput`（plan の role、`aws_iam_role_policy.this[\"plan\"]`）" + ` | PR ごとに分ける | ` + "`apply/`" + ` |
`

// adrWith は、例外表・候補の表・S3 object の表を持ち、例外表と S3 object の表の直後に区間を置く ADR。exBody・s3Body は区間の中身。
func adrWith(exTable, exBody, s3Body string) string {
	return `# ADR

## Context

前置き。

## Decision

1. 決定13

` + exTable + `
    <!-- BEGIN_WILDCARD_EXCEPTION_COMBOS -->` + exBody + `
    <!-- END_WILDCARD_EXCEPTION_COMBOS -->

    次は候補の表で、組の表に載せない。

    | 行 | 対象の role・policy と文 | 用途 |
    | --- | --- | --- |
    | R2 候補 | ` + "`ReadAliases`" + ` | 読み取り |

` + s3Table + `
    <!-- BEGIN_WILDCARD_S3_OBJECT_COMBOS -->` + s3Body + `
    <!-- END_WILDCARD_S3_OBJECT_COMBOS -->

## 検証方法

本文。
`
}

const generatedExceptions = `

    | Row | Policy (address from github-oidc) | Sid | Action | Resource | Condition |
    | --- | --- | --- | --- | --- | --- |
    | R1 | ` + "`aws_iam_role_policy.this[\"cleanup\"]` | `ReadKeys` | `kms:DescribeKey` | `arn:{partition}:kms:{region}:{account_id}:key/*`" + ` | none |
    | R1 | ` + "`aws_iam_role_policy.this[\"cleanup\"]` | `ReadEastKeys` | `kms:DescribeKey` | `arn:aws:kms:us-east-1:{account_id}:key/*`" + ` | none |
    | G2 | ` + "`aws_iam_policy.governance_5[0]` | `MoveMemberAccounts` | `organizations:MoveAccount` | `arn:{partition}:organizations::{account_id}:account/*`" + ` | none |
`

const generatedS3 = `

    | Policy (address from github-oidc) | Sid | Action | Resource | Condition |
    | --- | --- | --- | --- | --- |
    | ` + "`aws_iam_role_policy.this[\"plan\"]` | `WritePlanOutput` | `s3:PutObject` | `arn:{partition}:s3:::{env}-tfplan/pr/*`" + ` | none |
`

var soundADR = adrWith(exceptionTable, generatedExceptions, generatedS3)

// editorconfig-checker-enable

func writeRepo(t *testing.T, decl, adr string) string {
	t.Helper()

	root := t.TempDir()
	for rel, body := range map[string]string{declPath: decl, adrPath: adr} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
	}

	return root
}

func readADR(t *testing.T, root string) string {
	t.Helper()

	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(adrPath)))
	require.NoError(t, err)

	return string(b)
}

func Test_run(t *testing.T) {
	t.Parallel()

	for _, args := range [][]string{nil, {"sync"}, {"check", "x"}, {"propose"}, {"propose", "-in", "d"}, {"apply", "-inputs", "d"}} {
		t.Run(strings.Join(append([]string{"使い方の誤り"}, args...), " "), func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, run(args, t.TempDir(), &bytes.Buffer{}), errUsage)
		})
	}

	t.Run("check は宣言と一致する区間を通し、件数を出す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		require.NoError(t, run([]string{"check"}, writeRepo(t, soundDecl, soundADR), &out))
		assert.Contains(t, out.String(), "例外の行 2、組 3、S3 object の組 1")
	})
}

func Test_sync(t *testing.T) {
	t.Parallel()

	t.Run("check は空の区間をずれとして落とし、ファイルを書かない", func(t *testing.T) {
		t.Parallel()

		empty := adrWith(exceptionTable, "", "")
		root := writeRepo(t, soundDecl, empty)
		require.ErrorIs(t, sync(root, true, &bytes.Buffer{}), errDrift)
		assert.Equal(t, empty, readADR(t, root))
	})

	t.Run("apply は区間の中だけを書き、2回目は同じバイト列で、その後の check は通る", func(t *testing.T) {
		t.Parallel()

		root := writeRepo(t, soundDecl, adrWith(exceptionTable, strings.Replace(generatedExceptions, "`kms:DescribeKey`", "`kms:Old`", 1), ""))
		require.NoError(t, sync(root, false, &bytes.Buffer{}))
		assert.Equal(t, soundADR, readADR(t, root))
		require.NoError(t, sync(root, false, &bytes.Buffer{}))
		assert.Equal(t, soundADR, readADR(t, root))
		require.NoError(t, sync(root, true, &bytes.Buffer{}))
	})

	t.Run("訳が在れば、apply は正本と同じ組の表を訳の区間にも書き、check は訳のずれも落とす", func(t *testing.T) {
		t.Parallel()

		empty := adrWith(exceptionTable, "", "")
		// 訳は見出しが訳されていても、印の対の並びが正本と同じなら区間を書ける。
		jaEmpty := "> 訳の注記\n\n" + strings.Replace(empty, decisionHeading, "## 決定", 1)
		root := writeRepo(t, soundDecl, soundADR)
		jaFile := filepath.Join(root, filepath.FromSlash(adrTranslationPath))
		require.NoError(t, os.WriteFile(jaFile, []byte(jaEmpty), 0o600))

		err := sync(root, true, &bytes.Buffer{})
		require.ErrorIs(t, err, errDrift)
		assert.Contains(t, err.Error(), adrTranslationPath)

		require.NoError(t, sync(root, false, &bytes.Buffer{}))
		ja, err := os.ReadFile(jaFile)
		require.NoError(t, err)
		assert.Equal(t, "> 訳の注記\n\n"+strings.Replace(soundADR, decisionHeading, "## 決定", 1), string(ja))
		assert.Equal(t, soundADR, readADR(t, root))
		require.NoError(t, sync(root, true, &bytes.Buffer{}))
	})

	t.Run("訳の区間の数が正本と合わなければ、どちらも書かずに誤りを返す", func(t *testing.T) {
		t.Parallel()

		root := writeRepo(t, soundDecl, soundADR)
		jaFile := filepath.Join(root, filepath.FromSlash(adrTranslationPath))
		require.NoError(t, os.WriteFile(jaFile, []byte("<!-- BEGIN_WILDCARD_S3_OBJECT_COMBOS -->\n<!-- END_WILDCARD_S3_OBJECT_COMBOS -->\n"), 0o600))

		require.ErrorIs(t, sync(root, false, &bytes.Buffer{}), errRegion)
		assert.Equal(t, soundADR, readADR(t, root))
	})

	t.Run("訳の区間の数が同じでも並びが正本と逆なら、正本の更新が要ってもどちらも書かずに誤りを返す", func(t *testing.T) {
		t.Parallel()

		empty := adrWith(exceptionTable, "", "")
		root := writeRepo(t, soundDecl, empty)
		jaFile := filepath.Join(root, filepath.FromSlash(adrTranslationPath))
		reversed := "<!-- BEGIN_WILDCARD_S3_OBJECT_COMBOS -->\n<!-- END_WILDCARD_S3_OBJECT_COMBOS -->\n" +
			"<!-- BEGIN_WILDCARD_EXCEPTION_COMBOS -->\n<!-- END_WILDCARD_EXCEPTION_COMBOS -->\n"
		require.NoError(t, os.WriteFile(jaFile, []byte(reversed), 0o600))

		require.ErrorIs(t, sync(root, false, &bytes.Buffer{}), errRegion)
		assert.Equal(t, empty, readADR(t, root))
		got, err := os.ReadFile(jaFile)
		require.NoError(t, err)
		assert.Equal(t, reversed, string(got))
	})

	t.Run("正本の区間の更新が要っても訳の区間の並びが合わなければ、正本も書かずに誤りを返す", func(t *testing.T) {
		t.Parallel()

		empty := adrWith(exceptionTable, "", "")
		root := writeRepo(t, soundDecl, empty)
		jaFile := filepath.Join(root, filepath.FromSlash(adrTranslationPath))
		require.NoError(t, os.WriteFile(jaFile, []byte("<!-- BEGIN_WILDCARD_S3_OBJECT_COMBOS -->\n<!-- END_WILDCARD_S3_OBJECT_COMBOS -->\n"), 0o600))

		require.ErrorIs(t, sync(root, false, &bytes.Buffer{}), errRegion)
		assert.Equal(t, empty, readADR(t, root))
	})

	t.Run("正本と訳の両方の区間が古ければ、apply は訳へ生成し直した正本の区間を写す", func(t *testing.T) {
		t.Parallel()

		empty := adrWith(exceptionTable, "", "")
		root := writeRepo(t, soundDecl, empty)
		jaFile := filepath.Join(root, filepath.FromSlash(adrTranslationPath))
		require.NoError(t, os.WriteFile(jaFile, []byte("> 訳の注記\n\n"+empty), 0o600))

		require.NoError(t, sync(root, false, &bytes.Buffer{}))
		assert.Equal(t, soundADR, readADR(t, root))
		ja, err := os.ReadFile(jaFile)
		require.NoError(t, err)
		assert.Equal(t, "> 訳の注記\n\n"+soundADR, string(ja))
	})

	t.Run("訳が在るのに読めなければ、不在とせずに訳を名指して誤りを返す", func(t *testing.T) {
		t.Parallel()

		root := writeRepo(t, soundDecl, soundADR)
		jaFile := filepath.Join(root, filepath.FromSlash(adrTranslationPath))
		testenv.RequireNonRoot(t, "読めないファイルを root は読めてしまう")
		require.NoError(t, os.WriteFile(jaFile, []byte("> 訳の注記\n\n"+soundADR), 0o000))
		t.Cleanup(func() { _ = os.Chmod(jaFile, 0o600) })

		err := sync(root, true, &bytes.Buffer{})
		require.ErrorIs(t, err, os.ErrPermission)
		assert.Contains(t, err.Error(), adrTranslationPath)
	})

	t.Run("宣言の組を変えると check が落ちる", func(t *testing.T) {
		t.Parallel()

		wider := strings.Replace(soundDecl, `["organizations:MoveAccount"]`, `["organizations:MoveAccount", "organizations:CloseAccount"]`, 1)
		require.ErrorIs(t, sync(writeRepo(t, wider, soundADR), true, &bytes.Buffer{}), errDrift)
	})

	t.Run("宣言に組を持たない行が無いのに、例外表に組の無い行が残れば check が落ちる", func(t *testing.T) {
		t.Parallel()

		none := strings.Replace(soundDecl, `"exception_rows_without_combos": {"S2": "G2", "S3": null},`, `"exception_rows_without_combos": {},`, 1)
		require.ErrorIs(t, sync(writeRepo(t, none, soundADR), true, &bytes.Buffer{}), errEvidence)
	})

	t.Run("ADR が無ければ読み込みのエラー", func(t *testing.T) {
		t.Parallel()

		root := writeRepo(t, soundDecl, soundADR)
		require.NoError(t, os.Remove(filepath.Join(root, filepath.FromSlash(adrPath))))
		require.ErrorIs(t, sync(root, true, &bytes.Buffer{}), os.ErrNotExist)
	})
}
