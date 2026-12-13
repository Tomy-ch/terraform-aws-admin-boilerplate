package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/fakeexec"
)

func Test_opaVersion(t *testing.T) {
	t.Run("opa version の出力を返す", func(t *testing.T) {
		fakeTools(t, "[]")
		got, err := opaVersion(context.Background(), t.TempDir())
		require.NoError(t, err)
		assert.Equal(t, opaOut, got)
	})
}

func Test_conftestVersion(t *testing.T) {
	t.Run("conftest --version の出力を返す", func(t *testing.T) {
		fakeTools(t, "[]")
		got, err := conftestVersion(context.Background(), t.TempDir())
		require.NoError(t, err)
		assert.Equal(t, conftestOut, got)
	})
}

func Test_opaTest(t *testing.T) {
	t.Run("決めた入力・出力の形式・上限と選択式で opa test を起動し、0 以外の終了コードでも出力を返す", func(t *testing.T) {
		log := fakeTools(t, report(pass("test_pass_a")))
		t.Setenv("FAKE_OPA_EXIT", "2")
		dir := t.TempDir()
		got, err := opaTest(context.Background(), dir, "60s", `^data\..*[a]$`)
		require.NoError(t, err)
		assert.Equal(t, report(pass("test_pass_a")), string(got))
		raw, err := os.ReadFile(filepath.Clean(log))
		require.NoError(t, err)
		assert.Equal(t, `test conftest/plan conftest/hcl/layer/decl.json -f json --timeout 60s --run ^data\..*[a]$`, strings.TrimSpace(string(raw)))
	})
}

func Test_opaParse(t *testing.T) {
	t.Run("本文を stdin で渡し、決めた形式で opa parse を起動して出力を返す", func(t *testing.T) {
		log := fakeTools(t, "[]")
		got, err := opaParse(context.Background(), t.TempDir(), "package p_test\n")
		require.NoError(t, err)
		assert.Equal(t, parseOK, string(got))
		args, err := os.ReadFile(filepath.Clean(log + ".parse"))
		require.NoError(t, err)
		assert.Equal(t, "parse --format json --json-include locations,-comments /dev/stdin", strings.TrimSpace(string(args)))
		stdin, err := os.ReadFile(filepath.Clean(log + ".stdin"))
		require.NoError(t, err)
		assert.Equal(t, "package p_test\n", string(stdin))
	})
}

func Test_output(t *testing.T) {
	t.Run("道具が無ければ errTool", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		_, err := output(exec.CommandContext(context.Background(), "opa", "version"), t.TempDir(), nil)
		require.ErrorIs(t, err, errTool)
	})

	t.Run("シグナルで終わったら errTool", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "opa"), []byte("#!/bin/sh\nkill -9 $$\n"), 0o700))
		t.Setenv("PATH", dir)
		_, err := output(exec.CommandContext(context.Background(), "opa", "version"), t.TempDir(), nil)
		require.ErrorIs(t, err, errTool)
	})

	t.Run("作業ディレクトリで起動する", func(t *testing.T) {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "opa"), []byte("#!/bin/sh\npwd\n"), 0o700))
		t.Setenv("PATH", dir)
		work, err := filepath.EvalSymlinks(t.TempDir())
		require.NoError(t, err)
		got, err := output(exec.CommandContext(context.Background(), "opa", "version"), work, nil)
		require.NoError(t, err)
		assert.Equal(t, work, strings.TrimSpace(string(got)))
	})

	t.Run("stdin を渡す。nil なら何も渡さない", func(t *testing.T) {
		dir := t.TempDir()
		fakeexec.Write(t, filepath.Join(dir, "opa"), "#!/bin/sh\nread -r l; printf '%s' \"$l\"\n", 0o700)
		t.Setenv("PATH", dir)
		got, err := output(exec.CommandContext(context.Background(), "opa", "version"), t.TempDir(), strings.NewReader("in"))
		require.NoError(t, err)
		assert.Equal(t, "in", string(got))
		got, err = output(exec.CommandContext(context.Background(), "opa", "version"), t.TempDir(), nil)
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}
