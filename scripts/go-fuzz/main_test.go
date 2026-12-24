package main

import (
	"bytes"
	"context"
	"errors"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/fakeexec"
	"terraform-aws-boilerplate/scripts/lib/testenv"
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
		code, err := run(context.Background(), []string{"run", "-fuzztime", "5s"}, dir, nil, runGo, &out)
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
		code, err := run(context.Background(), []string{"run"}, dir, nil, runGo, &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, "1m0s", got[6])
	})

	t.Run("失敗した対象があれば、残りも走らせてから 1 と errFailed を返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"lib/a/a_test.go": twoTargets})
		var ran []string
		runGo := func(_ context.Context, _ string, args []string) error {
			ran = append(ran, args[4])
			if args[4] == "^FuzzA$" {
				return errors.New("exit status 1")
			}
			return nil
		}
		code, err := run(context.Background(), []string{"run"}, dir, nil, runGo, &bytes.Buffer{})
		require.ErrorIs(t, err, errFailed)
		assert.Equal(t, 1, code)
		assert.Equal(t, []string{"^FuzzA$", "^FuzzB$"}, ran)
		assert.Contains(t, err.Error(), "./lib/a FuzzA: exit status 1")
	})

	t.Run("対象の数と時間の積が -max-total を超えれば、go を起動せずに 2 と errBudget を返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"lib/a/a_test.go": twoTargets})
		runGo := func(context.Context, string, []string) error { t.Fatal("go を起動しました"); return nil }
		for _, ft := range []string{"61s", "2000000h"} {
			code, err := run(context.Background(), []string{"run", "-fuzztime", ft, "-max-total", "2m"}, dir, nil, runGo, &bytes.Buffer{})
			require.ErrorIs(t, err, errBudget, ft)
			assert.Equal(t, 2, code, ft)
		}
	})

	t.Run("積がちょうど -max-total なら走らせる", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"lib/a/a_test.go": twoTargets})
		n := 0
		runGo := func(context.Context, string, []string) error { n++; return nil }
		code, err := run(context.Background(), []string{"run", "-fuzztime", "60s", "-max-total", "2m"}, dir, nil, runGo, &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, 2, n)
	})

	t.Run("list は -max-total を見ない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"lib/a/a_test.go": twoTargets})
		code, err := run(context.Background(), []string{"list", "-fuzztime", "1h", "-max-total", "1s"}, dir, nil, nil, &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, 0, code)
	})

	t.Run("list は対象を package と名前の順に出し、go を起動しない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"lib/a/a_test.go": twoTargets,
			"lib/b/b_test.go": "package b\n\nimport \"testing\"\n\nfunc FuzzA(f *testing.F) {}\n",
			"lib/0/z_test.go": "package z\n\nimport \"testing\"\n\nfunc FuzzZ(f *testing.F) {}\n",
		})
		runGo := func(context.Context, string, []string) error { t.Fatal("go を起動しました"); return nil }
		var out bytes.Buffer
		code, err := run(context.Background(), []string{"list"}, dir, nil, runGo, &out)
		require.NoError(t, err)
		assert.Equal(t, 0, code)
		assert.Equal(t, "./lib/0 FuzzZ\n./lib/a FuzzA\n./lib/a FuzzB\n./lib/b FuzzA\n", out.String())
	})

	t.Run("対象が0件なら 2 と errNoTargets を返し、go を起動しない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": "package a\n\nimport \"testing\"\n\nfunc TestA(t *testing.T) {}\n"})
		for _, sub := range []string{"list", "run"} {
			runGo := func(context.Context, string, []string) error { t.Fatal("go を起動しました"); return nil }
			code, err := run(context.Background(), []string{sub}, dir, nil, runGo, &bytes.Buffer{})
			require.ErrorIs(t, err, errNoTargets, sub)
			assert.Equal(t, 2, code, sub)
		}
	})

	t.Run("使い方の誤りは 2 と errUsage を返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": twoTargets})
		for _, args := range [][]string{nil, {"fuzz"}, {"run", "extra"}, {"run", "-fuzztime", "0s"}, {"run", "-fuzztime", "-1s"}, {"run", "-fuzztime", "10x"}, {"run", "-unknown"}, {"run", "-max-total", "-1s"}} {
			code, err := run(context.Background(), args, dir, nil, nil, &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage, args)
			assert.Equal(t, 2, code, args)
		}
	})

	t.Run("対象を読めなければ 2 を返す", func(t *testing.T) {
		t.Parallel()
		code, err := run(context.Background(), []string{"list"}, filepath.Join(t.TempDir(), "missing"), nil, nil, &bytes.Buffer{})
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
		got, err := discover(dir, nil)
		require.NoError(t, err)
		assert.Equal(t, []target{{Pkg: "./a/x", Name: "FuzzX"}, {Pkg: "./b", Name: "FuzzY"}, {Pkg: "./b", Name: "FuzzZ"}}, got)
	})

	t.Run("いまの GOOS か build tag でビルドされないテストのファイルは読まない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"a/a_test.go":          twoTargets,
			"a/a_plan9_test.go":    "package a\n\nimport \"testing\"\n\nfunc FuzzPlan9(f *testing.F) {}\n",
			"a/tagged_test.go":     "//go:build never\n\npackage a\n\nimport \"testing\"\n\nfunc FuzzTagged(f *testing.F) {}\n",
			"a/untagged_test.go":   "//go:build !never\n\npackage a\n\nimport \"testing\"\n\nfunc FuzzBuilt(f *testing.F) {}\n",
			"a/broken_ios_test.go": "package broken {",
		})
		got, err := discover(dir, nil)
		require.NoError(t, err)
		assert.Equal(t, []target{{Pkg: "./a", Name: "FuzzA"}, {Pkg: "./a", Name: "FuzzB"}, {Pkg: "./a", Name: "FuzzBuilt"}}, got)
	})

	t.Run("GOFLAGS の build tag を渡すと、その tag のファイルも go test と同じに読む", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"a/a_test.go":   twoTargets,
			"a/int_test.go": "//go:build integration\n\npackage a\n\nimport \"testing\"\n\nfunc FuzzInt(f *testing.F) {}\n",
		})
		got, err := discover(dir, nil)
		require.NoError(t, err)
		assert.Len(t, got, 2)
		got, err = discover(dir, []string{"integration"})
		require.NoError(t, err)
		assert.Equal(t, []target{{Pkg: "./a", Name: "FuzzA"}, {Pkg: "./a", Name: "FuzzB"}, {Pkg: "./a", Name: "FuzzInt"}}, got)
	})

	t.Run("コメントの中の識別子でない func Fuzz の行は数えない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": "package a\n\nimport \"testing\"\n\n/*\nfunc Fuzz.example(\nfunc Fuzz-x(\n*/\n\nfunc FuzzA(f *testing.F) {}\n"})
		got, err := discover(dir, nil)
		require.NoError(t, err)
		assert.Equal(t, []target{{Pkg: "./a", Name: "FuzzA"}}, got)
	})

	t.Run("別名で import した testing と、Fuzz の後が小文字でない名前（記号・数字・小文字でない文字）も対象にする", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"a/a_test.go": "package a\n\nimport tt \"testing\"\n\nfunc Fuzz日本語(f *tt.F) {}\n\nfunc Fuzz_x(f *tt.F) {}\n\nfunc Fuzz(f *tt.F) {}\n\nfunc Fuzz1(f *tt.F) {}\n\nfunc Fuzzy(f *tt.F) {}\n",
		})
		got, err := discover(dir, nil)
		require.NoError(t, err)
		assert.Equal(t, []target{{Pkg: "./a", Name: "Fuzz"}, {Pkg: "./a", Name: "Fuzz1"}, {Pkg: "./a", Name: "Fuzz_x"}, {Pkg: "./a", Name: "Fuzz日本語"}}, got)
	})

	t.Run("数の照合はファイルごとで、同じ package の別のファイルの過不足で相殺しない", func(t *testing.T) {
		t.Parallel()
		// package の全体では AST 3 個・行 3 個で合うが、x は AST 1・行 2、y は AST 2・行 1 で合わない。
		x := "package a\n\nimport \"testing\"\n\nfunc FuzzA(f *testing.F) {}\n\nfunc FuzzB(t *testing.T) {}\n"
		y := "package a\n\nimport \"testing\"\n\nfunc FuzzC(f *testing.F) {}; func FuzzD(f *testing.F) {}\n"
		for name, files := range map[string]map[string]string{
			"両方": {"a/x_test.go": x, "a/y_test.go": y},
			"行より AST が多いファイルだけ": {"a/y_test.go": y},
		} {
			dir := t.TempDir()
			writeTree(t, dir, files)
			_, err := discover(dir, nil)
			require.ErrorIs(t, err, errCount, name)
		}
	})

	t.Run("対象が0件なら errNoTargets", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": "package a\n"})
		_, err := discover(dir, nil)
		require.ErrorIs(t, err, errNoTargets)
	})

	t.Run("テストのファイルが1つも無いディレクトリも errNoTargets", func(t *testing.T) {
		t.Parallel()
		_, err := discover(t.TempDir(), nil)
		require.ErrorIs(t, err, errNoTargets)
	})

	t.Run("func Fuzz の行が、引数が *testing.F でない宣言なら、数が合わず errCount", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": "package a\n\nimport \"testing\"\n\nfunc FuzzA(f *testing.F) {}\n\nfunc FuzzB(t *testing.T) {}\n"})
		_, err := discover(dir, nil)
		require.ErrorIs(t, err, errCount)
	})

	t.Run("解釈できないテストのファイルは errRead", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": twoTargets, "b/b_test.go": "package b\nfunc FuzzB(f *testing.F) {"})
		_, err := discover(dir, nil)
		require.ErrorIs(t, err, errRead)
	})

	t.Run("読めないテストのファイルは errRead", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root は読み取りの権限を外しても読めるので、読めないファイルを作れない")
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a_test.go": twoTargets})
		require.NoError(t, os.Chmod(filepath.Join(dir, "a", "a_test.go"), 0))
		_, err := discover(dir, nil)
		require.ErrorIs(t, err, errRead)
	})
}

func Test_skipDir(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{"testdata": true, ".git": true, "_skip": true, "lib": false, "test-data": false} {
		assert.Equal(t, want, skipDir(name), name)
	}
}

func Test_fileTargets(t *testing.T) {
	t.Parallel()
	bc := build.Default

	t.Run("テストでないファイルと、ビルドされないテストのファイルは、対象なしで誤りも返さない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"a/a.go": "package broken {", "a/a_plan9_test.go": "package broken {"})
		for _, rel := range []string{"a/a.go", "a/a_plan9_test.go"} {
			got, err := fileTargets(dir, filepath.Join(dir, rel), &bc)
			require.NoError(t, err, rel)
			assert.Empty(t, got, rel)
		}
	})

	t.Run("対象を、scripts からの相対の package と名前で、宣言の順に返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{"lib/a/a_test.go": twoTargets})
		got, err := fileTargets(dir, filepath.Join(dir, "lib/a/a_test.go"), &bc)
		require.NoError(t, err)
		assert.Equal(t, []target{{Pkg: "./lib/a", Name: "FuzzB"}, {Pkg: "./lib/a", Name: "FuzzA"}}, got)
	})

	t.Run("数が合わなければ errCount、解釈できなければ errRead", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		writeTree(t, dir, map[string]string{
			"a/count_test.go": "package a\n\nimport \"testing\"\n\nfunc FuzzA(t *testing.T) {}\n",
			"a/parse_test.go": "package a\nfunc FuzzB(f *testing.F) {",
		})
		_, err := fileTargets(dir, filepath.Join(dir, "a/count_test.go"), &bc)
		require.ErrorIs(t, err, errCount)
		_, err = fileTargets(dir, filepath.Join(dir, "a/parse_test.go"), &bc)
		require.ErrorIs(t, err, errRead)
	})
}

func Test_readErr(t *testing.T) {
	t.Parallel()
	err := readErr("a/b_test.go", errors.New("boom"))
	require.ErrorIs(t, err, errRead)
	assert.Contains(t, err.Error(), "a/b_test.go: boom")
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
			got[fn.Name.Name] = takesF(fn, map[string]bool{"testing": true})
		}
	}
	assert.Equal(t, map[string]bool{
		"FuzzOK": true, "FuzzT": false, "FuzzValue": false, "FuzzTwo": false,
		"FuzzNames": false, "FuzzNone": false, "FuzzAlias": false, "FuzzLocal": false,
	}, got, "names に無い別名の F は数えない")
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == "FuzzAlias" {
			assert.True(t, takesF(fn, map[string]bool{"t2": true}), "names に在る別名の F は数える")
		}
	}
}

func Test_buildTags(t *testing.T) {
	t.Parallel()
	for goflags, want := range map[string][]string{
		"":                                nil,
		"-mod=readonly":                   nil,
		"-tags=a,b":                       {"a", "b"},
		"--tags=a":                        {"a"},
		"-tags a,b -mod=mod":              {"a", "b"},
		"-tags=a -tags=c":                 {"c"},
		"-tags":                           nil,
		"-race -tags=integration -v=true": {"integration"},
	} {
		assert.Equal(t, want, buildTags(goflags), goflags)
	}
}

func Test_splitTags(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"a", "b", "c"}, splitTags("a,b c"))
	assert.Empty(t, splitTags(""))
}

func Test_isFuzzName(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]bool{
		"Fuzz": true, "FuzzA": true, "Fuzz_a": true, "Fuzz1": true, "Fuzz日本語": true,
		"Fuzzy": false, "Fuzzé": false, "fuzzA": false, "TestA": false, "Fuz": false,
	} {
		assert.Equal(t, want, isFuzzName(name), name)
	}
}

func Test_testingNames(t *testing.T) {
	t.Parallel()
	src := "package a\n\nimport (\n\t\"testing\"\n\tt2 \"testing\"\n\t. \"testing\"\n\t_ \"testing\"\n\tother \"fmt\"\n)\n"
	f, err := parser.ParseFile(token.NewFileSet(), "a_test.go", src, parser.ImportsOnly)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"testing": true, "t2": true}, testingNames(f))
}

// Test_goRunner は PATH を差し替えるので、t.Parallel を宣言しない（t.Setenv と両立しない）。
func Test_goRunner(t *testing.T) {
	bin := t.TempDir()
	fakeexec.Write(t, filepath.Join(bin, "go"), "#!/bin/sh\n"+
		"printf '%s|%s|%s\\n' \"$PWD\" \"$GOWORK\" \"$*\" > \"$FAKE_GO_LOG\"\n"+
		"[ \"$1\" = fail ] && exit 3\nexit 0\n", 0o700)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GOWORK", "auto") // 親の値を off 以外にして、goRunner の上書きを見る

	t.Run("go を dir で GOWORK=off にして起動し、成功なら nil を返す", func(t *testing.T) {
		dir := t.TempDir()
		log := filepath.Join(t.TempDir(), "log")
		t.Setenv("FAKE_GO_LOG", log)
		require.NoError(t, goRunner(context.Background(), dir, []string{"test", "-run", "^$", "./a"}))
		got, err := os.ReadFile(log)
		require.NoError(t, err)
		resolved, err := filepath.EvalSymlinks(dir)
		require.NoError(t, err)
		assert.Equal(t, resolved+"|off|test -run ^$ ./a\n", string(got))
	})

	t.Run("go が失敗で終われば、起動した引数を添えたエラーを返す", func(t *testing.T) {
		t.Setenv("FAKE_GO_LOG", filepath.Join(t.TempDir(), "log"))
		err := goRunner(context.Background(), t.TempDir(), []string{"fail", "x"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "go fail x")
		assert.Contains(t, err.Error(), "exit status 3")
	})
}
