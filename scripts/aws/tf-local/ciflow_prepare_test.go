package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/bootstrapclose"
)

const prepareRegion = "ap-northeast-1"

// backendState は、ciResolveBackend へ渡す、region と資格情報の profile と全文の置き場を決めた ciState を返します。
func backendState(t *testing.T, mode string) ciState {
	t.Helper()

	return ciState{Mode: mode, Project: "tabp", Profile: "p", Region: prepareRegion, Out: filepath.Join(t.TempDir(), "out.txt")}
}

func Test_ciPrepareClose(t *testing.T) {
	t.Parallel()

	t.Run("identity root の apply は root の宣言の管理アカウントで決める", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)
		s := ciState{Mode: ciModeApply}
		require.NoError(t, ciPrepareClose(f.d, &s, "identity"))
		assert.True(t, s.Close)
	})

	t.Run("identity root でも plan は root の宣言を読まない", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)
		require.NoError(t, os.Remove(filepath.Join(f.d.root, bootstrapclose.DeclFile)))
		s := ciState{Mode: ciModePlan}
		require.NoError(t, ciPrepareClose(f.d, &s, "identity"))
		assert.Equal(t, closeRequired(ciModePlan, "identity", ""), s.Close)
	})

	t.Run("workload root の apply は root の宣言を読まず、段を要らない", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)
		require.NoError(t, os.Remove(filepath.Join(f.d.root, bootstrapclose.DeclFile)))
		s := ciState{Mode: ciModeApply}
		require.NoError(t, ciPrepareClose(f.d, &s, "workload"))
		assert.False(t, s.Close)
	})

	t.Run("identity root の apply で root の宣言を読めなければ誤り", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)
		require.NoError(t, os.Remove(filepath.Join(f.d.root, bootstrapclose.DeclFile)))
		s := ciState{Mode: ciModeApply}
		require.ErrorIs(t, ciPrepareClose(f.d, &s, "identity"), bootstrapclose.ErrInput)
		assert.False(t, s.Close)
	})
}

func Test_ciRemovePrevious(t *testing.T) {
	t.Parallel()

	t.Run("前の全文と JSON と plan と、権限の段を要るなら前の bootstrap-check を消す", func(t *testing.T) {
		t.Parallel()
		root, dir := t.TempDir(), t.TempDir()
		bin := filepath.Join(root, filepath.FromSlash(bootstrapCheckBin))
		require.NoError(t, os.MkdirAll(filepath.Dir(bin), 0o700))
		s := ciState{Out: filepath.Join(dir, "out.txt"), JSON: filepath.Join(dir, "plan.json"), TFPlan: filepath.Join(dir, "tfplan"), Permissions: true}
		for _, p := range []string{s.Out, s.JSON, s.TFPlan, bin} {
			require.NoError(t, os.WriteFile(p, []byte("x"), 0o600))
		}
		require.NoError(t, ciRemovePrevious(deps{root: root}, s))
		for _, p := range []string{s.Out, s.JSON, s.TFPlan, bin} {
			assert.NoFileExists(t, p)
		}
	})

	t.Run("権限の段を要らなければ bootstrap-check を残す", func(t *testing.T) {
		t.Parallel()
		root, dir := t.TempDir(), t.TempDir()
		bin := filepath.Join(root, filepath.FromSlash(bootstrapCheckBin))
		require.NoError(t, os.MkdirAll(filepath.Dir(bin), 0o700))
		require.NoError(t, os.WriteFile(bin, []byte("x"), 0o600))
		s := ciState{Out: filepath.Join(dir, "out.txt"), JSON: filepath.Join(dir, "plan.json"), TFPlan: filepath.Join(dir, "tfplan")}
		require.NoError(t, ciRemovePrevious(deps{root: root}, s))
		assert.FileExists(t, bin)
	})

	t.Run("前の全文を消せなければ errCIState", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		out := filepath.Join(dir, "out.txt")
		require.NoError(t, os.MkdirAll(filepath.Join(out, "child"), 0o700))
		require.ErrorIs(t, ciRemovePrevious(deps{root: t.TempDir()}, ciState{Out: out}), errCIState)
	})

	t.Run("前の bootstrap-check を消せなければ errCIState", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		bin := filepath.Join(root, filepath.FromSlash(bootstrapCheckBin))
		require.NoError(t, os.MkdirAll(filepath.Join(bin, "x"), 0o700))
		require.ErrorIs(t, ciRemovePrevious(deps{root: root}, ciState{Permissions: true}), errCIState)
	})
}

func Test_ciWriteHeader(t *testing.T) {
	t.Parallel()

	t.Run("header の1行を全文の先頭に書き、stdout にも出す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		header := filepath.Join(dir, "header")
		require.NoError(t, os.WriteFile(header, []byte("  commit: abc  \n\n"), 0o600))
		out := filepath.Join(dir, "sub", "out.txt")
		var stdout bytes.Buffer
		require.NoError(t, ciWriteHeader(deps{readFile: os.ReadFile}, &stdout, out, header))
		assert.Equal(t, "commit: abc\n", readKnob(t, filepath.Dir(out), "out.txt"))
		assert.Equal(t, "commit: abc\n", stdout.String())
	})

	t.Run("header が空なら errCIHeader で、全文を書かない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		header := filepath.Join(dir, "header")
		require.NoError(t, os.WriteFile(header, []byte(" \n"), 0o600))
		out := filepath.Join(dir, "out.txt")
		require.ErrorIs(t, ciWriteHeader(deps{readFile: os.ReadFile}, &bytes.Buffer{}, out, header), errCIHeader)
		assert.NoFileExists(t, out)
	})

	t.Run("header を読めなければ errCIHeader", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		err := ciWriteHeader(deps{readFile: os.ReadFile}, &bytes.Buffer{}, filepath.Join(dir, "out.txt"), filepath.Join(dir, "missing"))
		require.ErrorIs(t, err, errCIHeader)
	})

	t.Run("全文を書けなければ errCIState", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		header := filepath.Join(dir, "header")
		require.NoError(t, os.WriteFile(header, []byte("commit: abc\n"), 0o600))
		out := filepath.Join(dir, "out.txt")
		require.NoError(t, os.MkdirAll(out, 0o700))
		require.ErrorIs(t, ciWriteHeader(deps{readFile: os.ReadFile}, &bytes.Buffer{}, out, header), errCIState)
	})

	t.Run("stdout へ書けなければ誤り", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		header := filepath.Join(dir, "header")
		require.NoError(t, os.WriteFile(header, []byte("commit: abc\n"), 0o600))
		err := ciWriteHeader(deps{readFile: os.ReadFile}, failingWriter{}, filepath.Join(dir, "out.txt"), header)
		require.ErrorIs(t, err, errWrite)
	})
}

func Test_ciResolveBackend(t *testing.T) {
	t.Parallel()

	t.Run("aws で account と鍵を引き、init の値と全文の bucket を決める", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)
		s := backendState(t, ciModePlan)
		require.NoError(t, ciResolveBackend(f.d, &s, t.TempDir(), "admin", "identity"))
		assert.Equal(t, account, s.Account)
		assert.Equal(t, []string{"-backend-config=bucket=tabp-admin-tfstate-123456789012-ap-northeast-1-an", "-backend-config=kms_key_id=" + stateKeyARN}, s.InitArgs)
		assert.NotEmpty(t, s.OutBucket)
		assert.Contains(t, readKnob(t, f.k, "encryption.log"), `"ExpectedBucketOwner":"123456789012"`)
	})

	t.Run("渡された作業ディレクトリで aws を起動し、そのディレクトリを消さない", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, nil)
		s := backendState(t, ciModePlan)
		work := t.TempDir()
		require.NoError(t, ciResolveBackend(f.d, &s, work, "admin", "identity"))
		assert.DirExists(t, work)
		assert.FileExists(t, filepath.Join(work, inputFile))
		assert.Contains(t, readKnob(t, f.k, "calls.log"), stepCallerIdentity+" "+filepath.Base(work)+" ")
	})

	t.Run("caller identity を引けなければ、後の aws を起動しない", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, map[string]string{stepCallerIdentity + ".rc": "254"})
		s := backendState(t, ciModePlan)
		require.ErrorIs(t, ciResolveBackend(f.d, &s, t.TempDir(), "admin", "identity"), errLocalAWS)
		assert.NotContains(t, f.calls(), stepListAliases)
		assert.Empty(t, s.InitArgs)
	})

	t.Run("state の鍵の alias が無ければ errStateKeyMissing で、init の値を決めない", func(t *testing.T) {
		t.Parallel()
		f := newFlow(t, map[string]string{stepListAliases + ".out": aliasesJSON(managedAlias)})
		s := backendState(t, ciModePlan)
		require.ErrorIs(t, ciResolveBackend(f.d, &s, t.TempDir(), "admin", "identity"), errStateKeyMissing)
		assert.Empty(t, s.InitArgs)
	})
}

func Test_ciBuckets(t *testing.T) {
	t.Parallel()

	t.Run("plan の入口は state の bucket を返し、全文の bucket を決める", func(t *testing.T) {
		t.Parallel()
		s := ciState{Mode: ciModePlan, Project: "tabp", Account: account, Region: prepareRegion}
		bucket, err := ciBuckets(&s, "admin", "identity")
		require.NoError(t, err)
		assert.Equal(t, "tabp-admin-tfstate-123456789012-ap-northeast-1-an", bucket)
		want, err := bucketName("tabp", "admin", ciOutputBucketKind(ciModePlan, "identity"), account, prepareRegion)
		require.NoError(t, err)
		assert.Equal(t, want, s.OutBucket)
	})

	t.Run("hold と reimport の入口は全文の bucket を持たない", func(t *testing.T) {
		t.Parallel()
		for _, mode := range []string{ciModeHold, ciModeReimport} {
			s := ciState{Mode: mode, Project: "tabp", Account: account, Region: prepareRegion}
			bucket, err := ciBuckets(&s, "admin", "identity")
			require.NoError(t, err)
			assert.NotEmpty(t, bucket)
			assert.Empty(t, s.OutBucket, mode)
		}
	})

	t.Run("project の形が違えば errToken", func(t *testing.T) {
		t.Parallel()
		s := ciState{Mode: ciModePlan, Project: "Bad_Project", Account: account, Region: prepareRegion}
		_, err := ciBuckets(&s, "admin", "identity")
		require.ErrorIs(t, err, errToken)
		assert.Empty(t, s.OutBucket)
	})
}
