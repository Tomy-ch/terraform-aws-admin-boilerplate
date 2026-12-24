package main

import (
	"bytes"
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeTree は、dir の下に files（相対のパスから中身）を書きます。
func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(dir, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}
}

const twoTargets = "package a\n\nimport \"testing\"\n\nfunc FuzzB(f *testing.F) {}\n\nfunc FuzzA(f *testing.F) {}\n"

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("run は対象ごとに go test -fuzz を順に起動し、すべて通れば 0 を返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"lib/a/a_test.go": twoTargets})
		var calls [][]string
		runGo := func(_ context.Context, d string, args []string) error {
			assert.Equal(t, dir, d)
			calls = append(calls, args)
			return nil
		}
		var out bytes.Buffer
		code, err := run(context.Background(), []string{"run", "-fuzztime", "5s"}, dir, runGo, &out)
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, [][]string{
			{"test", "-run", "^$", "-fuzz", "^FuzzA$", "-fuzztime", "5s", "./lib/a"},
			{"test", "-run", "^$", "-fuzz", "^FuzzB$", "-fuzztime", "5s", "./lib/a"},
		}, calls)
		assert.Contains(t, out.String(), "fuzz の対象 2 個")
	})

	t.Run("既定の時間は60秒", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": "package a\n\nimport \"testing\"\n\nfunc FuzzA(f *testing.F) {}\n"})
		var got []string
		runGo := func(_ context.Context, _ string, args []string) error { got = args; return nil }
		code, err := run(context.Background(), []string{"run"}, dir, runGo, &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, "1m0s", got[6])
	})

	t.Run("失敗した対象があれば、残りも走らせてから 1 と errFailed を返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"lib/a/a_test.go": twoTargets})
		n := 0
		runGo := func(_ context.Context, _ string, args []string) error {
			n++
			if args[4] == "^FuzzA$" {
				return errors.New("exit status 1")
			}
			return nil
		}
		code, err := run(context.Background(), []string{"run"}, dir, runGo, &bytes.Buffer{})
		require.ErrorIs(t, err, errFailed)
		assert.Equal(t, 1, code)
		assert.Equal(t, 2, n)
		assert.Contains(t, err.Error(), "./lib/a FuzzA")
	})

	t.Run("list は対象を package と名前の順に出し、go を起動しない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"lib/a/a_test.go": twoTargets})
		runGo := func(context.Context, string, []string) error { t.Fatal("go を起動しました"); return nil }
		var out bytes.Buffer
		code, err := run(context.Background(), []string{"list"}, dir, runGo, &out)
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, "./lib/a FuzzA\n./lib/a FuzzB\n", out.String())
	})

	t.Run("対象が0件なら 2 と errNoTargets を返し、go を起動しない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n"})
		for _, sub := range []string{"list", "run"} {
			runGo := func(context.Context, string, []string) error { t.Fatal("go を起動しました"); return nil }
			code, err := run(context.Background(), []string{sub}, dir, runGo, &bytes.Buffer{})
			require.ErrorIs(t, err, errNoTargets, sub)
			assert.Equal(t, 2, code, sub)
		}
	})

	t.Run("使い方の誤りは 2 と errUsage を返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": twoTargets})
		for _, args := range [][]string{nil, {"fuzz"}, {"run", "extra"}, {"run", "-fuzztime", "0s"}, {"run", "-fuzztime", "-1s"}, {"run", "-fuzztime", "10x"}, {"run", "-unknown"}} {
			code, err := run(context.Background(), args, dir, nil, &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage, args)
			assert.Equal(t, 2, code, args)
		}
	})

	t.Run("対象を読めなければ 2 を返す", func(t *testing.T) {
		t.Parallel()
		code, err := run(context.Background(), []string{"list"}, filepath.Join(t.TempDir(), "missing"), nil, &bytes.Buffer{})
		require.ErrorIs(t, err, errRead)
		assert.Equal(t, 2, code)
	})
}

func Test_discover(t *testing.T) {
	t.Parallel()

	t.Run("対象を package と名前の順に返し、testdata・. と _ で始まるディレクトリ・テストでないファイル・メソッドは読まない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"b/b_test.go":            "package b\n\nimport \"testing\"\n\nfunc FuzzZ(f *testing.F) {}\n\nfunc FuzzY(f *testing.F) {}\n",
			"a/x/x_test.go":          "package x\n\nimport \"testing\"\n\ntype s struct{}\n\nfunc (s) Fuzz(f *testing.F) {}\n\nfunc FuzzX(f *testing.F) {}\n",
			"a/x/testdata/t_test.go": "package broken {",
			".hidden/h_test.go":      "package broken {",
			"_skip/s_test.go":        "package broken {",
			"c/c.go":                 "package c\n\nimport \"testing\"\n\nfunc FuzzNotATest(f *testing.F) {}\n",
		})
		got, err := discover(dir)
		require.NoError(t, err)
		assert.Equal(t, []target{{Pkg: "./a/x", Name: "FuzzX"}, {Pkg: "./b", Name: "FuzzY"}, {Pkg: "./b", Name: "FuzzZ"}}, got)
	})

	t.Run("対象が0件なら errNoTargets", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": "package a\n"})
		_, err := discover(dir)
		require.ErrorIs(t, err, errNoTargets)
	})

	t.Run("テストのファイルが1つも無いディレクトリも errNoTargets", func(t *testing.T) {
		t.Parallel()
		_, err := discover(t.TempDir())
		require.ErrorIs(t, err, errNoTargets)
	})

	t.Run("func Fuzz の行が、引数が *testing.F でない宣言なら、数が合わず errCount", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": "package a\n\nimport \"testing\"\n\nfunc FuzzA(f *testing.F) {}\n\nfunc FuzzB(t *testing.T) {}\n"})
		_, err := discover(dir)
		require.ErrorIs(t, err, errCount)
	})

	t.Run("解釈できないテストのファイルは errRead", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": twoTargets, "b/b_test.go": "package b\nfunc FuzzB(f *testing.F) {"})
		_, err := discover(dir)
		require.ErrorIs(t, err, errRead)
	})

	t.Run("読めないテストのファイルは errRead", func(t *testing.T) {
		t.Parallel()
		if os.Geteuid() == 0 {
			t.Skip("root は読み取りの権限を外しても読めるので、読めないファイルを作れない")
		}
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": twoTargets})
		require.NoError(t, os.Chmod(filepath.Join(dir, "a", "a_test.go"), 0))
		_, err := discover(dir)
		require.ErrorIs(t, err, errRead)
	})
}

func Test_takesF(t *testing.T) {
	t.Parallel()
	src := "package a\n\nimport (\n\t\"testing\"\n\tt2 \"testing\"\n)\n\n" +
		"func FuzzOK(f *testing.F) {}\n" +
		"func FuzzT(t *testing.T) {}\n" +
		"func FuzzValue(f testing.F) {}\n" +
		"func FuzzTwo(f *testing.F, g int) {}\n" +
		"func FuzzNames(f, g *testing.F) {}\n" +
		"func FuzzNone() {}\n" +
		"func FuzzAlias(f *t2.F) {}\n" +
		"func FuzzLocal(f *F) {}\n"
	f, err := parser.ParseFile(token.NewFileSet(), "a_test.go", src, 0)
	require.NoError(t, err)
	got := map[string]bool{}
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok {
			got[fn.Name.Name] = takesF(fn)
		}
	}
	assert.Equal(t, map[string]bool{
		"FuzzOK": true, "FuzzT": false, "FuzzValue": false, "FuzzTwo": false,
		"FuzzNames": false, "FuzzNone": false, "FuzzAlias": false, "FuzzLocal": false,
	}, got)
}

func Test_goRunner(t *testing.T) {
	t.Parallel()

	t.Run("go を dir で起動し、成功なら nil を返す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, goRunner(context.Background(), t.TempDir(), []string{"env", "GOWORK"}))
	})

	t.Run("go が失敗で終われば、起動した引数を添えたエラーを返す", func(t *testing.T) {
		t.Parallel()
		err := goRunner(context.Background(), t.TempDir(), []string{"no-such-subcommand"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "go no-such-subcommand")
	})
}
