package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checkset"
	"scripts/lib/xerrors"
)

// fakeMake は、pass の検査の印を CHECK_SET_DIR に作り、code で終わる make の代わりです。受け取った path と args と
// CHECK_SET_DIR を残す。
type fakeMake struct {
	pass  map[string]bool
	code  int
	err   error
	path  string
	args  []string
	dir   string
	calls int
}

func (f *fakeMake) run(path string, args []string, _, _ io.Writer) (int, error) {
	f.calls++
	f.path, f.args = path, args
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "CHECK_SET_DIR="); ok {
			f.dir = v
		}
	}
	if f.err != nil {
		return 0, f.err
	}
	for _, a := range args {
		if t, ok := strings.CutPrefix(a, "check-set-passed/"); ok && f.pass[t] {
			if err := os.WriteFile(filepath.Join(f.dir, t), nil, 0o600); err != nil {
				return 0, err
			}
		}
	}

	return f.code, nil
}

// allPassed は、組 set の検査をどれも通す偽の make の表を返します。
func allPassed(t *testing.T, set string) map[string]bool {
	t.Helper()
	targets, err := checkset.Targets(set)
	require.NoError(t, err)
	m := map[string]bool{}
	for _, x := range targets {
		m[x] = true
	}

	return m
}

// passedArgsAndLines は、置き場 dir で検査 targets を走らせる子の make の引数と、どれも通ったときの出力を返します。
func passedArgsAndLines(dir string, targets []string) ([]string, string) {
	want := []string{"--no-print-directory", "-k", "CHECK_SET_DIR=" + dir}
	var lines strings.Builder
	for _, x := range targets {
		want = append(want, "check-set-passed/"+x)
		lines.WriteString("✅ " + x + "\n")
	}

	return want, lines.String()
}

func Test_run(t *testing.T) {
	t.Parallel()

	args := func(set string, extra ...string) []string {
		return append([]string{"run", "-set", set, "-make", "make"}, extra...)
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, set := range []string{"tf-static-check", "tf-validate-test", "iac-scan"} {
			t.Run(set+" の検査を宣言の順に1回の子の make で -k に走らせ、検査ごとに ✅ の行を出して置き場を片付ける", func(t *testing.T) {
				t.Parallel()
				targets, err := checkset.Targets(set)
				require.NoError(t, err)
				parent := t.TempDir()
				mk := &fakeMake{pass: allPassed(t, set)}
				var w bytes.Buffer
				require.NoError(t, run([]string{"run", "-set", set, "-make", "/usr/bin/make"}, &w, parent, "", checkset.Targets, mk.run))
				assert.Equal(t, 1, mk.calls)
				assert.Equal(t, "/usr/bin/make", mk.path)
				assert.True(t, strings.HasPrefix(mk.dir, filepath.Join(parent, "check-set-"+set+"-")), mk.dir)
				want, lines := passedArgsAndLines(mk.dir, targets)
				assert.Equal(t, want, mk.args)
				assert.Equal(t, lines, w.String())
				assert.NoDirExists(t, mk.dir, "起動の後に自分の置き場を片付ける")
			})
		}

		t.Run("引数を取る flag と変数だけの MAKEFLAGS なら走らせる", func(t *testing.T) {
			t.Parallel()
			mk := &fakeMake{pass: allPassed(t, "iac-scan")}
			require.NoError(t, run(args("iac-scan"), &bytes.Buffer{}, t.TempDir(), "k -j4 -I/usr/include/intq --jobserver-auth=3,4 -- RUNNER_MODE=host X=intq", checkset.Targets, mk.run))
			assert.Equal(t, 1, mk.calls)
		})

		t.Run("前の起動や同時の別の起動の置き場の印を読まない", func(t *testing.T) {
			t.Parallel()
			parent := t.TempDir()
			// 前の起動が残した置き場（同じ組の名前の接頭辞を持つ）。
			stale := filepath.Join(parent, "check-set-tf-validate-test-1")
			require.NoError(t, os.MkdirAll(stale, 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(stale, "tf-test"), nil, 0o600))
			pass := allPassed(t, "tf-validate-test")
			delete(pass, "tf-test")
			mk := &fakeMake{pass: pass}
			var w bytes.Buffer
			err := run(args("tf-validate-test"), &w, parent, "", checkset.Targets, mk.run)
			require.ErrorIs(t, err, errFailed, "make が 0 で終わっても、印の無い検査で落ちる")
			assert.Equal(t, "✅ tf-validate\n❌ tf-test\n✅ check-plan-expected\n", w.String())
			assert.DirExists(t, stale, "別の起動の置き場を消さない")
		})

		t.Run("同じ親と組で重なった2つの起動は、別の置き場を使い、互いの印を読まず消さない", func(t *testing.T) {
			t.Parallel()
			parent := t.TempDir()
			inner := &fakeMake{pass: map[string]bool{"tf-validate": true}}
			var innerOut bytes.Buffer
			var innerErr error
			outer := &fakeMake{pass: allPassed(t, "tf-validate-test")}
			nested := func(path string, a []string, so, se io.Writer) (int, error) {
				code, err := outer.run(path, a, so, se)
				// 1回目の印が置き場に在る間に、2回目を起動する。
				innerErr = run(args("tf-validate-test"), &innerOut, parent, "", checkset.Targets, inner.run)
				for x := range outer.pass {
					assert.FileExists(t, filepath.Join(outer.dir, x), "2回目の後片付けが1回目の印を消さない")
				}

				return code, err
			}
			var w bytes.Buffer
			require.NoError(t, run(args("tf-validate-test"), &w, parent, "", checkset.Targets, nested))
			assert.Equal(t, "✅ tf-validate\n✅ tf-test\n✅ check-plan-expected\n", w.String())
			require.ErrorIs(t, innerErr, errFailed, "1回目の印で2回目の未通過の検査が通らない")
			assert.Equal(t, "✅ tf-validate\n❌ tf-test\n❌ check-plan-expected\n", innerOut.String())
			assert.NotEqual(t, outer.dir, inner.dir)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, a := range map[string][]string{
			"サブコマンドが無い":     {},
			"サブコマンドが違う":     {"list", "-set", "iac-scan", "-make", "make"},
			"-set が無い":      {"run", "-make", "make"},
			"-make が無い":     {"run", "-set", "iac-scan"},
			"余分な引数がある":      args("iac-scan", "x"),
			"知らない flag がある": args("iac-scan", "-x"),
		} {
			t.Run(name+"なら、make を起動せずに使い方の誤りで落ちる", func(t *testing.T) {
				t.Parallel()
				mk := &fakeMake{pass: allPassed(t, "iac-scan")}
				err := run(a, &bytes.Buffer{}, t.TempDir(), "", checkset.Targets, mk.run)
				require.ErrorIs(t, err, errUsage)
				assert.Zero(t, mk.calls)
			})
		}

		for _, flags := range []string{"i", "ki", "-i", "-n", "-ki", "-sq", "--dry-run", "--just-print", "--recon", "--touch", "--question", "--ignore-errors", "t", "q"} {
			t.Run("MAKEFLAGS が "+flags+" なら、make を起動せずに落ちる", func(t *testing.T) {
				t.Parallel()
				mk := &fakeMake{pass: allPassed(t, "iac-scan")}
				err := run(args("iac-scan"), &bytes.Buffer{}, t.TempDir(), flags, checkset.Targets, mk.run)
				require.ErrorIs(t, err, errMakeFlags)
				assert.Zero(t, mk.calls)
			})
		}

		t.Run("組が無ければ、make を起動せずに落ちる", func(t *testing.T) {
			t.Parallel()
			mk := &fakeMake{}
			err := run(args("nope"), &bytes.Buffer{}, t.TempDir(), "", checkset.Targets, mk.run)
			require.ErrorIs(t, err, checkset.ErrUnknown)
			assert.Zero(t, mk.calls)
		})

		t.Run("組の検査が0件なら、make を起動せずに終了コード 2 で落ちる", func(t *testing.T) {
			t.Parallel()
			mk := &fakeMake{}
			var w bytes.Buffer
			err := run(args("empty"), &w, t.TempDir(), "", func(string) ([]string, error) { return []string{}, nil }, mk.run)
			require.ErrorIs(t, err, errEmpty)
			assert.Equal(t, 2, exitCode(err))
			assert.Zero(t, mk.calls)
			assert.Empty(t, w.String())
		})

		t.Run("置き場を作れなければ、make を起動せずに落ちる", func(t *testing.T) {
			t.Parallel()
			mk := &fakeMake{}
			err := run(args("iac-scan"), &bytes.Buffer{}, filepath.Join(t.TempDir(), "missing"), "", checkset.Targets, mk.run)
			require.ErrorIs(t, err, errOut)
			assert.Zero(t, mk.calls)
		})

		t.Run("make を起動できなければ、その誤りで落ちて行を出さず、置き場を片付ける", func(t *testing.T) {
			t.Parallel()
			mk := &fakeMake{err: xerrors.Wrap(errTool, "x")}
			var w bytes.Buffer
			err := run(args("iac-scan"), &w, t.TempDir(), "", checkset.Targets, mk.run)
			require.ErrorIs(t, err, errTool)
			assert.Empty(t, w.String())
			require.NotEmpty(t, mk.dir)
			assert.NoDirExists(t, mk.dir)
		})

		t.Run("どの検査にも印があっても、子の make が 0 以外で終われば、各行は ✅ のまま組として落ちる", func(t *testing.T) {
			t.Parallel()
			mk := &fakeMake{pass: allPassed(t, "iac-scan"), code: 2}
			var w bytes.Buffer
			err := run(args("iac-scan"), &w, t.TempDir(), "", checkset.Targets, mk.run)
			require.ErrorIs(t, err, errFailed)
			assert.ErrorContains(t, err, "終了コード 2")
			assert.Equal(t, "✅ checkov\n✅ kics\n✅ semgrep\n✅ trivy-config\n", w.String())
			assert.NoDirExists(t, mk.dir)
		})

		t.Run("印の無い検査が2つあれば、両方を ❌ で名指し、エラーに両方と終了コードを残して置き場を片付ける", func(t *testing.T) {
			t.Parallel()
			pass := allPassed(t, "iac-scan")
			delete(pass, "checkov")
			delete(pass, "trivy-config")
			mk := &fakeMake{pass: pass, code: 2}
			var w bytes.Buffer
			err := run(args("iac-scan"), &w, t.TempDir(), "", checkset.Targets, mk.run)
			require.ErrorIs(t, err, errFailed)
			assert.ErrorContains(t, err, "checkov・trivy-config（make の終了コード 2）")
			assert.Equal(t, "❌ checkov\n✅ kics\n✅ semgrep\n❌ trivy-config\n", w.String())
			assert.NoDirExists(t, mk.dir)
		})
	})
}

func Test_checkMakeFlags(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, flags := range []string{"", " ", "k", "ks", "k -j4", " -j -l2 -I/usr/include/intq -C/x/intq --jobserver-auth=3,4 --no-print-directory", "k -- X=-i Y=intq", "RUNNER_MODE=host",
			// - 付きの語で、引数を取る flag の後ろはその引数である。
			"-kI/x/intq", "-sj4", "-Onone",
			// -- の後ろの、値の中のエスケープした空白で分かれた語は見ない。
			`k -- X=a\ -i`,
			// GNU Make 3.81 で観測した形（-j の併用、引数を取る flag の値が別の語になる形）。
			" --no-print-directory -k --jobserver-fds=3,4 -j -- FOO=1", "kI /tmp", "l 2 -k", " --jobserver-fds=3,4 -j"} {
			t.Run(flags+" は通す", func(t *testing.T) {
				t.Parallel()
				require.NoError(t, checkMakeFlags(flags))
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, flags := range []string{"i", "ki", "n", "kt", "q", "k -i", "-n", "-ki", "-sn", "-kiI/x", "-kI/x -t", "--ignore-errors", "--just-print", "--dry-run", "--recon", "--touch", "--question", "k --dry-run -- X=1",
			// GNU Make 3.81 で観測した、-j の併用で短い flag が - 付きの別の語に散らばる形。
			" --no-print-directory -k --jobserver-fds=3,4 -j -i -- FOO=1",
			// 3.81 は短い flag が無いと -- を置かないので、値の中のエスケープした空白の後ろを flag と読む。安全側の誤りとして受け入れる。
			`Y=a\ -i`} {
			t.Run(flags+" は落とす", func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, checkMakeFlags(flags), errMakeFlags)
			})
		}
	})
}

func Test_ignoringFlag(t *testing.T) {
	t.Parallel()

	t.Run("長い flag は、名前か名前= で始まる語を真とする", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ignoringFlag(1, "--dry-run"))
		assert.True(t, ignoringFlag(1, "--touch=x"))
		assert.False(t, ignoringFlag(1, "--dry-runner"))
		assert.False(t, ignoringFlag(0, "--no-print-directory"))
	})

	t.Run("短い flag は、引数ではない文字に当たれば真とする", func(t *testing.T) {
		t.Parallel()
		assert.True(t, ignoringFlag(0, "ki"))
		assert.True(t, ignoringFlag(2, "-sn"))
		assert.False(t, ignoringFlag(1, "-kI/x/intq"))
		assert.False(t, ignoringFlag(1, "intq"))
	})
}

func Test_shortFlags(t *testing.T) {
	t.Parallel()

	t.Run("- 付きの語は、引数を取る flag の手前までを返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "ks", shortFlags(3, "-ks"))
		assert.Equal(t, "k", shortFlags(3, "-kI/x"))
		assert.Empty(t, shortFlags(3, "-j4"))
	})

	t.Run("- の無い1語目はそのまま返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "ki", shortFlags(0, "ki"))
	})

	t.Run("- の無い2語目以降と、- だけの語は空を返す", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, shortFlags(1, "ki"))
		assert.Empty(t, shortFlags(1, "-"))
	})
}

func Test_report(t *testing.T) {
	t.Parallel()

	mark := func(t *testing.T, names ...string) string {
		t.Helper()
		dir := t.TempDir()
		for _, n := range names {
			require.NoError(t, os.WriteFile(filepath.Join(dir, n), nil, 0o600))
		}

		return dir
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("すべてに印があり make が 0 で終われば通す", func(t *testing.T) {
			t.Parallel()
			var w bytes.Buffer
			require.NoError(t, report(&w, mark(t, "a", "b"), []string{"a", "b"}, 0))
			assert.Equal(t, "✅ a\n✅ b\n", w.String())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("印の無い検査は、make が 0 で終わっても落とす", func(t *testing.T) {
			t.Parallel()
			var w bytes.Buffer
			err := report(&w, mark(t, "a"), []string{"a", "b"}, 0)
			require.ErrorIs(t, err, errFailed)
			assert.Equal(t, "✅ a\n❌ b\n", w.String())
		})

		t.Run("すべてに印があっても、make が 0 以外で終われば、行は ✅ のまま落とす", func(t *testing.T) {
			t.Parallel()
			var w bytes.Buffer
			err := report(&w, mark(t, "a"), []string{"a"}, 2)
			require.ErrorIs(t, err, errFailed)
			assert.ErrorContains(t, err, "終了コード 2")
			assert.Equal(t, "✅ a\n", w.String())
		})

		t.Run("検査が0件なら通さない", func(t *testing.T) {
			t.Parallel()
			var w bytes.Buffer
			err := report(&w, t.TempDir(), nil, 0)
			require.ErrorIs(t, err, errEmpty)
			assert.Empty(t, w.String())
		})
	})
}

func Test_exitCode(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"成功は 0":            {nil, 0},
		"落ちた検査は 1":         {xerrors.Wrap(errFailed, "x"), 1},
		"置き場を用意できないのは 2":   {xerrors.Wrap(errOut, "x"), 2},
		"組の検査が0件なのは 2":     {xerrors.Wrap(errEmpty, "x"), 2},
		"使い方の誤りは 2":        {errUsage, 2},
		"MAKEFLAGS の拒否は 2": {xerrors.Wrap(errMakeFlags, "x"), 2},
		"組が無いのは 2":         {xerrors.Wrap(checkset.ErrUnknown, "x"), 2},
		"make を起動できないのは 2": {xerrors.Wrap(errTool, "x"), 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, exitCode(c.err))
		})
	}
}
