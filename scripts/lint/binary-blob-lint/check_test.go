package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/toolrun"
	"scripts/lib/toolrun/tooltest"
)

const machO64 = "\xcf\xfa\xed\xfe\x0c\x00\x00\x01"

// check は、r の main..topic を実物の git で検査し、出力とエラーを返します。
func check(t *testing.T, r *repo) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := runCheck([]string{"-from", "main", "-to", "topic"}, &out, command, environ, r.dir)

	return out.String(), err
}

func Test_runCheck(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ body, format string }{
		"ELF":    {elf, "ELF"},
		"Mach-O": {machO64, "Mach-O"},
		"PE":     {peHead(), "PE"},
	} {
		t.Run(name+"を足した commit を、パスと形式と blob を挙げて落とす", func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			r.write("scripts/tool", c.body)
			r.commit("add")
			out, err := check(t, r)
			require.ErrorIs(t, err, errFound)
			assert.Contains(t, err.Error(), "1 件")
			assert.Contains(t, out, `"scripts/tool": `+c.format+"（blob "+r.git("rev-parse", "topic:scripts/tool")+"）\n")
		})
	}

	t.Run("途中の commit で足し、後の commit で外したものも落とす", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.write("tool", elf)
		r.commit("add")
		r.git("rm", "-q", "tool")
		r.commit("remove")
		require.NotContains(t, r.git("ls-tree", "--name-only", "topic"), "tool", "head の木には残っていない")
		out, err := check(t, r)
		require.ErrorIs(t, err, errFound)
		assert.Contains(t, out, `"tool": ELF`)
	})

	t.Run("同じパスの中身の違う2つの版は、2件として挙げる", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.write("tool", elf+"1")
		r.commit("v1")
		r.write("tool", elf+"2")
		r.commit("v2")
		out, err := check(t, r)
		require.ErrorIs(t, err, errFound)
		assert.Equal(t, 2, strings.Count(out, `"tool": ELF`), out)
	})

	t.Run("merge commit の中でだけ足したものも落とす", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.write("a.txt", "a\n")
		r.commit("a")
		r.git("switch", "-q", "-c", "side", "main")
		r.write("b.txt", "b\n")
		r.commit("b")
		r.git("switch", "-q", "topic")
		r.git("merge", "-q", "--no-ff", "--no-commit", "side")
		r.write("tool", elf)
		r.commit("merge")
		_, err := check(t, r)
		require.ErrorIs(t, err, errFound)
	})

	t.Run("既存のファイルを実行形式へ書き換えたものも落とす", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.write("base.txt", elf)
		r.commit("modify")
		out, err := check(t, r)
		require.ErrorIs(t, err, errFound)
		assert.Contains(t, out, `"base.txt": ELF`)
	})

	t.Run("通常のファイルだけなら通し、commit と blob の件数を出す", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.write("scripts/run.sh", "#!/bin/sh\necho x\n")
		r.write("docs/空 白.md", "# 見出し\n")
		r.commit("text")
		r.write("empty", "")
		r.write("logo.png", "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
		r.write("mz.txt", "MZ"+strings.Repeat("a", 2*headSize))
		r.write("nul-inside", strings.Repeat("a", 2*headSize)+elf)
		r.commit("others")
		out, err := check(t, r)
		require.NoError(t, err)
		assert.Equal(t, "検査対象: 2 commit が足した 6 blob (main..topic)\n", out)
	})

	t.Run("ベースに既に在る実行形式は、範囲が足したものではないので通す", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.git("switch", "-q", "main")
		r.write("old", elf)
		r.commit("old")
		r.git("switch", "-q", "topic")
		r.git("merge", "-q", "--no-ff", "-m", "catch up", "main")
		r.write("a.txt", "a\n")
		r.commit("a")
		out, err := check(t, r)
		require.NoError(t, err)
		assert.Contains(t, out, "が足した 1 blob")
	})

	t.Run("削除だけの範囲は、足した blob が0件と出して通す", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.git("rm", "-q", "base.txt")
		r.commit("remove")
		out, err := check(t, r)
		require.NoError(t, err)
		assert.Equal(t, "検査対象: 1 commit が足した 0 blob (main..topic)\n", out)
	})

	t.Run("commit が0件の範囲は errNoCommits で、件数を出さない", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		out, err := check(t, r)
		require.ErrorIs(t, err, errNoCommits)
		assert.Contains(t, err.Error(), "base=main head=topic")
		assert.Empty(t, out)
	})

	t.Run("git の一覧も件数も0件なら errNoCommits で、中身を読みに行かない", func(t *testing.T) {
		t.Parallel()
		f := fakeRange(t)
		f.Set(stepCount, "out", "0\n")
		f.Set(stepObjects, "out", "")
		require.ErrorIs(t, runCheck([]string{"-from", "a", "-to", "b"}, new(bytes.Buffer), f.Tool(), environ, t.TempDir()), errNoCommits)
		assert.NotContains(t, f.Args(), stepRead)
	})

	t.Run("切り離した env を git のどの段にも渡す", func(t *testing.T) {
		t.Parallel()
		f := fakeRange(t, tooltest.WithPrelude(`echo "$step ${MARK:-}" >> "$ctl/env.log"`))
		marked := func() ([]string, error) { return append(os.Environ(), "MARK=isolated"), nil }
		require.NoError(t, runCheck([]string{"-from", "a", "-to", "b"}, new(bytes.Buffer), f.Tool(), marked, t.TempDir()))
		want := ""
		for _, step := range []string{stepResolve, stepResolve, stepShallow, stepCount, stepObjects, stepRead} {
			want += step + " isolated\n"
		}
		assert.Equal(t, want, f.Read("env.log"))
	})

	for name, args := range map[string][]string{
		"起点": {"-from", "origin/does-not-exist", "-to", "topic"},
		"終点": {"-from", "main", "-to", "does-not-exist"},
	} {
		t.Run("解決できない"+name+"は errUnresolved", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, runCheck(args, new(bytes.Buffer), command, environ, newRepo(t).dir), errUnresolved)
		})
	}

	for name, c := range map[string]struct {
		args []string
		want error
	}{
		"起点が空":      {[]string{"-from", "", "-to", "HEAD"}, errNoBase},
		"-to が無い":   {[]string{"-from", "main"}, errUsage},
		"余分な引数":     {[]string{"-from", "main", "-to", "topic", "x"}, errUsage},
		"知らない flag": {[]string{"-x"}, errUsage},
	} {
		t.Run(name+"なら git を起動せずに落とす", func(t *testing.T) {
			t.Parallel()
			f := tooltest.New(t)
			require.ErrorIs(t, runCheck(c.args, new(bytes.Buffer), f.Tool(), environ, t.TempDir()), c.want)
			assert.Nil(t, f.Calls())
		})
	}

	t.Run("切り離した env を作れなければ git を起動せずに errGit", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t)
		failing := func() ([]string, error) { return nil, errors.New("x") }
		require.ErrorIs(t, runCheck([]string{"-from", "a", "-to", "b"}, new(bytes.Buffer), f.Tool(), failing, t.TempDir()), errGit)
		assert.Nil(t, f.Calls())
	})

	for name, c := range map[string]struct{ step, suffix, body string }{
		"一覧の git が rc≠0":   {stepObjects, "rc", "128"},
		"一覧が読めない":          {stepObjects, "out", "x\n"},
		"中身の git が rc≠0":   {stepRead, "rc", "128"},
		"中身の出力が空（取り寄せの漏れ）": {stepRead, "out", ""},
	} {
		t.Run(name+"なら errGit で、件数を出さない", func(t *testing.T) {
			t.Parallel()
			f := fakeRange(t)
			f.Set(c.step, c.suffix, c.body)
			var out bytes.Buffer
			require.ErrorIs(t, runCheck([]string{"-from", "a", "-to", "b"}, &out, f.Tool(), environ, t.TempDir()), errGit)
			assert.Empty(t, out.String())
		})
	}
}

func Test_resolve(t *testing.T) {
	t.Parallel()

	t.Run("commit の完全な sha を返す", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		got, err := resolve(command, os.Environ(), r.dir, "topic")
		require.NoError(t, err)
		assert.Equal(t, r.git("rev-parse", "topic"), got)
	})

	t.Run("`-` で始まる rev は git を起動せずに errUnresolved", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t)
		_, err := resolve(f.Tool(), nil, t.TempDir(), "--all")
		require.ErrorIs(t, err, errUnresolved)
		assert.Nil(t, f.Calls())
	})

	t.Run("commit でなければ errUnresolved、git が rc≠0 なら errGit", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t)
		f.Set(stepResolve, "out", shaA+" tree\n")
		_, err := resolve(f.Tool(), nil, t.TempDir(), "x")
		require.ErrorIs(t, err, errUnresolved)
		f.Set(stepResolve, "rc", "128")
		_, err = resolve(f.Tool(), nil, t.TempDir(), "x")
		require.ErrorIs(t, err, errGit)
	})
}

func Test_listObjects(t *testing.T) {
	t.Parallel()

	t.Run("範囲を stdin で渡し、commit の数と object を返す", func(t *testing.T) {
		t.Parallel()
		f := fakeRange(t, tooltest.WithPrelude(`cat > "$ctl/$step.stdin"`))
		commits, objects, err := listObjects(f.Tool(), nil, t.TempDir(), shaB, shaA)
		require.NoError(t, err)
		assert.Equal(t, 1, commits)
		assert.Equal(t, []object{{shaB, "a"}}, objects)
		for _, step := range []string{stepCount, stepObjects} {
			assert.Equal(t, "^"+shaB+"\n"+shaA+"\n", f.Read(step+".stdin"), step)
		}
	})

	t.Run("浅い取得のリポジトリは、両端が解決できても errShallow", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		r.write("tool", elf)
		r.commit("add")
		r.git("rm", "-q", "tool")
		r.commit("remove")
		clone := &repo{t: t, dir: t.TempDir()}
		clone.git("clone", "-q", "--depth=1", "--no-single-branch", "file://"+r.dir, ".")
		_, _, err := listObjects(command, os.Environ(), clone.dir, clone.git("rev-parse", "origin/main"), clone.git("rev-parse", "origin/topic"))
		require.ErrorIs(t, err, errShallow)
	})

	t.Run("浅いかを読めなければ errShallow", func(t *testing.T) {
		t.Parallel()
		f := fakeRange(t)
		f.Set(stepShallow, "out", "--is-shallow-repository\n")
		_, _, err := listObjects(f.Tool(), nil, t.TempDir(), shaB, shaA)
		require.ErrorIs(t, err, errShallow)
	})

	for name, c := range map[string]struct{ step, suffix, body string }{
		"浅いかの git が rc≠0":               {stepShallow, "rc", "128"},
		"数え直しの git が rc≠0":              {stepCount, "rc", "128"},
		"一覧の git が rc≠0":                {stepObjects, "rc", "128"},
		"数え直した数が多い":                     {stepCount, "out", "2\n"},
		"数え直した数が空":                      {stepCount, "out", ""},
		"一覧からパスが消えて blob が commit に見える": {stepObjects, "out", shaA + "\n" + shaB + "\n"},
		"一覧が読めた行の後ろで壊れる":                {stepObjects, "out", shaA + "\n" + shaB + " a\nx\n"},
	} {
		t.Run(name+"なら errGit で、途中まで読めた分を返さない", func(t *testing.T) {
			t.Parallel()
			f := fakeRange(t)
			f.Set(c.step, c.suffix, c.body)
			commits, objects, err := listObjects(f.Tool(), nil, t.TempDir(), shaB, shaA)
			require.ErrorIs(t, err, errGit)
			assert.Zero(t, commits)
			assert.Empty(t, objects)
		})
	}
}

func Test_parseObjects(t *testing.T) {
	t.Parallel()

	t.Run("sha だけの行を commit と数え、空白の続く行をパスと読む", func(t *testing.T) {
		t.Parallel()
		commits, objects, err := parseObjects(shaA + "\n" + shaB + "\n" + shaA + " \n" + shaB + " a b/c\n")
		require.NoError(t, err)
		assert.Equal(t, 2, commits)
		assert.Equal(t, []object{{shaA, ""}, {shaB, "a b/c"}}, objects)
	})

	t.Run("空の出力は commit も object も0件", func(t *testing.T) {
		t.Parallel()
		commits, objects, err := parseObjects("")
		require.NoError(t, err)
		assert.Zero(t, commits)
		assert.Empty(t, objects)
	})

	t.Run("sha で始まらない行は errGit", func(t *testing.T) {
		t.Parallel()
		for _, out := range []string{"warning: x\n", "\n", "?" + shaA + "\n"} {
			_, _, err := parseObjects(out)
			require.ErrorIs(t, err, errGit, "%q", out)
		}
	})
}

func Test_readObjects(t *testing.T) {
	t.Parallel()

	objects := []object{{shaA, "a"}}

	t.Run("object が0件なら git を起動しない", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t)
		blobs, found, err := readObjects(f.Tool(), nil, t.TempDir(), nil)
		require.NoError(t, err)
		assert.Zero(t, blobs)
		assert.Empty(t, found)
		assert.Nil(t, f.Calls())
	})

	t.Run("sha を1行ずつ stdin で渡す", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t, tooltest.WithPrelude(`cat > "$ctl/stdin.txt"`))
		f.Set(stepRead, "out", shaA+" blob 1\nx\n"+shaB+" tree 0\n\n")
		blobs, _, err := readObjects(f.Tool(), nil, t.TempDir(), []object{{shaA, "a"}, {shaB, "b"}})
		require.NoError(t, err)
		assert.Equal(t, 1, blobs)
		assert.Equal(t, shaA+"\n"+shaB+"\n", f.Read("stdin.txt"))
	})

	t.Run("読めない見出しの後ろに長い出力が続いても、止まらずに errGit", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t)
		f.Set(stepRead, "out", "x\n"+strings.Repeat("a", 1<<20))
		_, _, err := readObjects(f.Tool(), nil, t.TempDir(), objects)
		require.ErrorIs(t, err, errGit)
	})

	t.Run("git が rc≠0 なら、読めた分に依らず stderr を添えて errGit", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t)
		f.Set(stepRead, "out", shaA+" blob 1\nx\n")
		f.Set(stepRead, "err", "fatal: x\n")
		f.Set(stepRead, "rc", "128")
		_, _, err := readObjects(f.Tool(), nil, t.TempDir(), objects)
		require.ErrorIs(t, err, errGit)
		assert.Contains(t, err.Error(), "fatal: x")
	})

	t.Run("起動できなければ errTool", func(t *testing.T) {
		t.Parallel()
		_, _, err := readObjects(tooltest.Missing, nil, t.TempDir(), objects)
		require.ErrorIs(t, err, toolrun.ErrTool)
	})
}

func Test_parseBatch(t *testing.T) {
	t.Parallel()

	objects := []object{{shaA, "a"}, {shaB, "b"}}

	t.Run("blob だけを数え、実行形式の blob を挙げる", func(t *testing.T) {
		t.Parallel()
		blobs, found, err := parseBatch(strings.NewReader(shaA+" tree 8\n"+elf+"\n"+shaB+" blob 8\n"+elf+"\n"), objects)
		require.NoError(t, err)
		assert.Equal(t, 1, blobs)
		assert.Equal(t, []finding{{object{shaB, "b"}, "ELF"}}, found)
	})

	for name, out := range map[string]string{
		"object が欠ける":  shaA + " blob 1\nx\n",
		"object が在らない": shaA + " missing\n" + shaB + " blob 1\nx\n",
		"順が違う":         shaB + " blob 1\nx\n" + shaA + " blob 1\nx\n",
		"余りが在る":        shaA + " blob 1\nx\n" + shaB + " blob 1\nx\n" + shaA + " blob 1\nx\n",
		"中身の途中で終わる":    shaA + " blob 1\nx\n" + shaB + " blob 9\nx\n",
	} {
		t.Run(name+"なら errGit", func(t *testing.T) {
			t.Parallel()
			_, _, err := parseBatch(strings.NewReader(out), objects)
			require.ErrorIs(t, err, errGit)
		})
	}

	t.Run("すべて読んだ直後の EOF でないエラーは errGit", func(t *testing.T) {
		t.Parallel()
		r := io.MultiReader(strings.NewReader(shaA+" blob 1\nx\n"), iotest.ErrReader(errors.New("x")))
		_, _, err := parseBatch(r, []object{{shaA, "a"}})
		require.ErrorIs(t, err, errGit)
	})
}

func FuzzParseObjects(f *testing.F) {
	for _, s := range []string{"", shaA + "\n" + shaB + " a b\n", shaA + "\nx\n", shaA, shaA + " \n\n", shaA + "\r\n"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, out string) {
		commits, objects, err := parseObjects(out)
		if err != nil {
			require.ErrorIs(t, err, errGit)

			return
		}
		assert.Len(t, slices.Collect(strings.Lines(out)), commits+len(objects), "行を取りこぼさない")
	})
}

func FuzzParseBatch(f *testing.F) {
	for _, s := range []string{
		"", shaA + " blob 1\nx\n", shaA + " blob 8\n" + elf + "\n", shaA + " blob 9\nx\n", shaA + " blob -1\n",
		shaA + " blob 9223372036854775807\nx\n", shaA + " blob 1\nx\nx", shaA + " missing\n",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, out string) {
		blobs, found, err := parseBatch(strings.NewReader(out), []object{{shaA, "a"}})
		if err != nil {
			require.ErrorIs(t, err, errGit)

			return
		}
		assert.LessOrEqual(t, blobs, 1)
		assert.LessOrEqual(t, len(found), blobs)
	})
}

func Test_parseHeader(t *testing.T) {
	t.Parallel()

	t.Run("種類と長さを返す", func(t *testing.T) {
		t.Parallel()
		kind, size, err := parseHeader(shaA+" blob 12\n", shaA)
		require.NoError(t, err)
		assert.Equal(t, "blob", kind)
		assert.Equal(t, int64(12), size)
	})

	for name, header := range map[string]string{
		"別の sha":  shaB + " blob 1\n",
		"missing": shaA + " missing\n",
		"commit":  shaA + " commit 1\n",
		"長さが数でない": shaA + " blob x\n",
		"長さが負":    shaA + " blob -1\n",
		"欄が余る":    shaA + " blob 1 1\n",
	} {
		t.Run(name+"は errGit", func(t *testing.T) {
			t.Parallel()
			_, _, err := parseHeader(header, shaA)
			require.ErrorIs(t, err, errGit)
		})
	}
}

func Test_readHead(t *testing.T) {
	t.Parallel()

	for name, size := range map[string]int{"空": 0, "先頭より短い": headSize - 1, "ちょうど": headSize, "先頭より長い": 10 * headSize} {
		t.Run(name+"の中身は先頭までを返し、次の見出しまで読み進める", func(t *testing.T) {
			t.Parallel()
			body := strings.Repeat("a", size)
			r := bufio.NewReader(strings.NewReader(body + "\nnext"))
			head, err := readHead(r, int64(size))
			require.NoError(t, err)
			assert.Equal(t, body[:min(size, headSize)], string(head))
			rest, err := r.ReadString(0)
			require.Error(t, err)
			assert.Equal(t, "next", rest)
		})
	}

	for name, c := range map[string]struct {
		out  string
		size int64
	}{
		"先頭の途中で終わる":    {"abc", 4},
		"先頭の後ろの途中で終わる": {strings.Repeat("a", headSize+1), headSize + 2},
		"区切りの改行が無い":    {"abc", 3},
		"区切りが改行でない":    {"abcd", 3},
	} {
		t.Run(name+"なら errGit", func(t *testing.T) {
			t.Parallel()
			_, err := readHead(bufio.NewReader(strings.NewReader(c.out)), c.size)
			require.ErrorIs(t, err, errGit)
		})
	}
}

func Test_gitOutput(t *testing.T) {
	t.Parallel()

	t.Run("stdout だけを返す", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t)
		f.Set(stepObjects, "out", "OUT\n")
		f.Set(stepObjects, "err", "ERR\n")
		got, err := gitOutput(f.Tool(), nil, t.TempDir(), stepObjects, "")
		require.NoError(t, err)
		assert.Equal(t, "OUT\n", got)
	})

	t.Run("rc≠0 なら段と rc と stderr を添え、stdout は添えずに errGit", func(t *testing.T) {
		t.Parallel()
		f := tooltest.New(t)
		f.Set(stepObjects, "out", "OUT\n")
		f.Set(stepObjects, "err", "fatal: bad\n")
		f.Set(stepObjects, "rc", "128")
		_, err := gitOutput(f.Tool(), nil, t.TempDir(), stepObjects, "")
		require.ErrorIs(t, err, errGit)
		assert.Contains(t, err.Error(), "git（objects）が rc=128")
		assert.Contains(t, err.Error(), "fatal: bad")
		assert.NotContains(t, err.Error(), "OUT")
	})

	t.Run("起動できなければ errTool", func(t *testing.T) {
		t.Parallel()
		_, err := gitOutput(tooltest.Missing, nil, t.TempDir(), stepObjects, "")
		require.ErrorIs(t, err, toolrun.ErrTool)
	})
}
