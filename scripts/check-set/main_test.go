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

	"terraform-aws-boilerplate/scripts/lib/checkset"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// fakeMake は、pass の検査の印を CHECK_SET_DIR に作り、code で終わる make の代わりです。受け取った path と args を残す。
type fakeMake struct {
	pass  map[string]bool
	code  int
	err   error
	path  string
	args  []string
	calls int
}

func (f *fakeMake) run(path string, args []string, _, _ io.Writer) (int, error) {
	f.calls++
	f.path, f.args = path, args
	if f.err != nil {
		return 0, f.err
	}
	dir := ""
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "CHECK_SET_DIR="); ok {
			dir = v
		}
	}
	for _, a := range args {
		if t, ok := strings.CutPrefix(a, "check-set-passed/"); ok && f.pass[t] {
			if err := os.WriteFile(filepath.Join(dir, t), nil, 0o600); err != nil {
				return 0, err
			}
		}
	}

	return f.code, nil
}

func Test_run(t *testing.T) {
	t.Parallel()

	all := func(t *testing.T, set string) map[string]bool {
		t.Helper()
		targets, err := checkset.Targets(set)
		require.NoError(t, err)
		m := map[string]bool{}
		for _, x := range targets {
			m[x] = true
		}

		return m
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("組の検査を1回の子の make で -k に走らせ、検査ごとに ✅ の行を出す", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			mk := &fakeMake{pass: all(t, "tf-validate-test")}
			var w bytes.Buffer
			require.NoError(t, run([]string{"run", "-set", "tf-validate-test", "-make", "/usr/bin/make", "-out", "tmp/check-set"}, &w, root, "", mk.run))
			assert.Equal(t, 1, mk.calls)
			assert.Equal(t, "/usr/bin/make", mk.path)
			require.Len(t, mk.args, 6)
			assert.Equal(t, []string{"--no-print-directory", "-k"}, mk.args[:2])
			dir, ok := strings.CutPrefix(mk.args[2], "CHECK_SET_DIR=")
			require.True(t, ok, mk.args[2])
			assert.True(t, strings.HasPrefix(dir, filepath.Join(root, "tmp/check-set", "tf-validate-test-")), dir)
			assert.Equal(t, []string{"check-set-passed/tf-validate", "check-set-passed/tf-test", "check-set-passed/check-plan-expected"}, mk.args[3:])
			assert.Equal(t, "✅ tf-validate\n✅ tf-test\n✅ check-plan-expected\n", w.String())
			assert.NoDirExists(t, dir, "起動の後に自分の置き場を片付ける")
		})

		t.Run("引数を取る flag と変数だけの MAKEFLAGS なら走らせる", func(t *testing.T) {
			t.Parallel()
			mk := &fakeMake{pass: all(t, "iac-scan")}
			require.NoError(t, run([]string{"run", "-set", "iac-scan", "-make", "make", "-out", "tmp/check-set"}, &bytes.Buffer{}, t.TempDir(), "k -j4 -I/usr/include/intq --jobserver-auth=3,4 -- RUNNER_MODE=host X=intq", mk.run))
			assert.Equal(t, 1, mk.calls)
		})

		t.Run("前の起動や同時の別の起動の置き場の印を読まない", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			stale := filepath.Join(root, "tmp/check-set/tf-validate-test")
			require.NoError(t, os.MkdirAll(stale, 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(stale, "tf-test"), nil, 0o600))
			pass := all(t, "tf-validate-test")
			delete(pass, "tf-test")
			mk := &fakeMake{pass: pass}
			var w bytes.Buffer
			err := run([]string{"run", "-set", "tf-validate-test", "-make", "make", "-out", "tmp/check-set"}, &w, root, "", mk.run)
			require.ErrorIs(t, err, errFailed, "make が 0 で終わっても、印の無い検査で落ちる")
			assert.Equal(t, "✅ tf-validate\n❌ tf-test\n✅ check-plan-expected\n", w.String())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, args := range map[string][]string{
			"サブコマンドが無い":     {},
			"サブコマンドが違う":     {"list", "-set", "iac-scan", "-make", "make", "-out", "tmp/o"},
			"-set が無い":      {"run", "-make", "make", "-out", "tmp/o"},
			"-make が無い":     {"run", "-set", "iac-scan", "-out", "tmp/o"},
			"-out が無い":      {"run", "-set", "iac-scan", "-make", "make"},
			"余分な引数がある":      {"run", "-set", "iac-scan", "-make", "make", "-out", "tmp/o", "x"},
			"知らない flag がある": {"run", "-x"},
		} {
			t.Run(name+"なら、make を起動せずに使い方の誤りで落ちる", func(t *testing.T) {
				t.Parallel()
				mk := &fakeMake{}
				err := run(args, &bytes.Buffer{}, t.TempDir(), "", mk.run)
				require.ErrorIs(t, err, errUsage)
				assert.Zero(t, mk.calls)
			})
		}

		for _, flags := range []string{"i", "ki", "-i", "-n", "--dry-run", "--just-print", "--recon", "--touch", "--question", "--ignore-errors", "t", "q"} {
			t.Run("MAKEFLAGS が "+flags+" なら、make を起動せずに落ちる", func(t *testing.T) {
				t.Parallel()
				mk := &fakeMake{pass: all(t, "iac-scan")}
				err := run([]string{"run", "-set", "iac-scan", "-make", "make", "-out", "tmp/o"}, &bytes.Buffer{}, t.TempDir(), flags, mk.run)
				require.ErrorIs(t, err, errMakeFlags)
				assert.Zero(t, mk.calls)
			})
		}

		t.Run("組が無ければ、make を起動せずに落ちる", func(t *testing.T) {
			t.Parallel()
			mk := &fakeMake{}
			err := run([]string{"run", "-set", "nope", "-make", "make", "-out", "tmp/o"}, &bytes.Buffer{}, t.TempDir(), "", mk.run)
			require.ErrorIs(t, err, checkset.ErrUnknown)
			assert.Zero(t, mk.calls)
		})

		t.Run("置き場が tmp/ の下でなければ、make を起動せずに落ちる", func(t *testing.T) {
			t.Parallel()
			mk := &fakeMake{}
			err := run([]string{"run", "-set", "iac-scan", "-make", "make", "-out", "../o"}, &bytes.Buffer{}, t.TempDir(), "", mk.run)
			require.ErrorIs(t, err, errOut)
			assert.Zero(t, mk.calls)
		})

		t.Run("make を起動できなければ、その誤りで落ちて行を出さない", func(t *testing.T) {
			t.Parallel()
			mk := &fakeMake{err: xerrors.Wrap(errTool, "x")}
			var w bytes.Buffer
			err := run([]string{"run", "-set", "iac-scan", "-make", "make", "-out", "tmp/o"}, &w, t.TempDir(), "", mk.run)
			require.ErrorIs(t, err, errTool)
			assert.Empty(t, w.String())
		})

		t.Run("どの検査にも印があっても、子の make が 0 以外で終われば落ちる", func(t *testing.T) {
			t.Parallel()
			mk := &fakeMake{pass: all(t, "iac-scan"), code: 2}
			err := run([]string{"run", "-set", "iac-scan", "-make", "make", "-out", "tmp/o"}, &bytes.Buffer{}, t.TempDir(), "", mk.run)
			require.ErrorIs(t, err, errFailed)
			assert.ErrorContains(t, err, "終了コード 2")
		})

		t.Run("印の無い検査があれば、その検査を ❌ で名指して落ちる", func(t *testing.T) {
			t.Parallel()
			pass := all(t, "iac-scan")
			delete(pass, "kics")
			mk := &fakeMake{pass: pass, code: 2}
			var w bytes.Buffer
			err := run([]string{"run", "-set", "iac-scan", "-make", "make", "-out", "tmp/o"}, &w, t.TempDir(), "", mk.run)
			require.ErrorIs(t, err, errFailed)
			assert.ErrorContains(t, err, "kics")
			assert.Equal(t, "✅ checkov\n❌ kics\n✅ semgrep\n✅ trivy-config\n", w.String())
		})
	})
}

func Test_prepare(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("起動ごとに別の空の置き場を作り、後片付けは自分の置き場だけを消す", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			a, cleanA, err := prepare(root, "tmp/c", "s")
			require.NoError(t, err)
			b, cleanB, err := prepare(root, "tmp/c", "s")
			require.NoError(t, err)
			assert.NotEqual(t, a, b)
			for _, d := range []string{a, b} {
				assert.True(t, strings.HasPrefix(d, filepath.Join(root, "tmp/c", "s-")), d)
				entries, err := os.ReadDir(d)
				require.NoError(t, err)
				assert.Empty(t, entries)
			}
			cleanA()
			assert.NoDirExists(t, a)
			assert.DirExists(t, b)
			cleanB()
			assert.NoDirExists(t, b)
			assert.DirExists(t, filepath.Join(root, "tmp/c"))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, out := range []string{"/tmp/c", ".", "", "..", "../c", "tmp/../../c", "c", "tmp"} {
			t.Run(out+" は tmp/ の下でないので落とす", func(t *testing.T) {
				t.Parallel()
				_, _, err := prepare(t.TempDir(), out, "s")
				require.ErrorIs(t, err, errOut)
			})
		}

		t.Run("置き場の親を作れなければ落とす", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, "tmp"), 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(root, "tmp", "f"), nil, 0o600))
			_, _, err := prepare(root, "tmp/f", "s")
			require.ErrorIs(t, err, errOut)
		})
	})
}

func Test_checkMakeFlags(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, flags := range []string{"", " ", "k", "ks", "k -j4", " -j -l2 -I/usr/include/intq -C/x/intq --jobserver-auth=3,4 --no-print-directory", "k -- X=-i Y=intq", "RUNNER_MODE=host",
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

		for _, flags := range []string{"i", "ki", "n", "kt", "q", "k -i", "-n", "--ignore-errors", "--just-print", "--dry-run", "--recon", "--touch", "--question", "k --dry-run -- X=1",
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

		t.Run("すべてに印があっても、make が 0 以外で終われば落とす", func(t *testing.T) {
			t.Parallel()
			var w bytes.Buffer
			err := report(&w, mark(t, "a"), []string{"a"}, 2)
			require.ErrorIs(t, err, errFailed)
			assert.ErrorContains(t, err, "終了コード 2")
		})

		t.Run("検査が0件なら通さない", func(t *testing.T) {
			t.Parallel()
			err := report(&bytes.Buffer{}, t.TempDir(), nil, 0)
			require.ErrorIs(t, err, errFailed)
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
		"使い方の誤りは 2":        {errUsage, 2},
		"組が無いのは 2":         {xerrors.Wrap(checkset.ErrUnknown, "x"), 2},
		"make を起動できないのは 2": {xerrors.Wrap(errTool, "x"), 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, exitCode(c.err))
		})
	}
}
