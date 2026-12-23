package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/testenv"

	"terraform-aws-boilerplate/scripts/lib/fakeexec"
)

var testNow = time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

// childCall は、偽の runChild が受けた起動の1回。
type childCall struct {
	name string
	args []string
}

// fixture は、gate と status の外界を差し替えたもの。
type fixture struct {
	d     deps
	out   *bytes.Buffer
	calls *[]childCall
}

// newFixture は、16 CPU・load の値 load・CI の変数 ci（nil なら立っていない）・6件の動いている worktree の
// 外界を作ります。workflows が true なら、任せる先の workflow を置く。
func newFixture(t *testing.T, load float64, loadErr error, ci *string, workflows bool) fixture {
	t.Helper()

	root, common := repoFixture(t, "a", "b", "c", "d", "e")
	touch(t, filepath.Join(common, "index"), testNow)

	for _, n := range []string{"a", "b", "c", "d", "e"} {
		touch(t, filepath.Join(common, "worktrees", n, "index"), testNow)
	}

	if workflows {
		dir := filepath.Join(root, ".github", "workflows")
		require.NoError(t, os.MkdirAll(dir, 0o755))

		for _, wf := range []string{"go-test.yaml", "terraform-gates.yaml"} {
			require.NoError(t, os.WriteFile(filepath.Join(dir, wf), nil, 0o644))
		}
	}

	out := &bytes.Buffer{}
	calls := &[]childCall{}

	return fixture{
		d: deps{
			root: root,
			lookupEnv: func(k string) (string, bool) {
				if k == "CI" && ci != nil {
					return *ci, true
				}

				return "", false
			},
			load: func() (float64, error) { return load, loadErr },
			cpus: 16,
			now:  testNow,
			out:  out,
			runChild: func(name string, args []string) error {
				*calls = append(*calls, childCall{name, args})

				return nil
			},
		},
		out:   out,
		calls: calls,
	}
}

func strPtr(s string) *string { return &s }

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("status は帯と根拠の2行を出し、子を起動しない", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		require.NoError(t, run([]string{"status"}, f.d))
		assert.Equal(t,
			"load-band: 帯は limited です\n"+
				"reason=load-threshold band=limited load1=12 cpus=16 ratio=0.75 limited_at=0.75 defer_at=1 active=6 window=1h0m0s jobs=none\n",
			f.out.String())
		assert.Empty(t, *f.calls)
	})

	t.Run("status は load が読めなくても normal と理由を出す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 0, errLoadFormat, nil, true)
		require.NoError(t, run([]string{"status"}, f.d))
		assert.Contains(t, f.out.String(), "load-band: 帯は normal です\n")
		assert.Contains(t, f.out.String(), "reason=load-unreadable(")
		assert.Contains(t, f.out.String(), "load1=unknown")
	})

	usage := []struct {
		name string
		args []string
	}{
		{"引数が無ければ誤り", nil},
		{"知らない下位コマンドは誤り", []string{"stat"}},
		{"status に余計な引数があれば誤り", []string{"status", "x"}},
	}

	for _, tc := range usage {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 0, nil, nil, true)
			require.ErrorIs(t, run(tc.args, f.d), errUsage)
			assert.Empty(t, *f.calls)
		})
	}

	t.Run("gate へ渡す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 0, nil, nil, true)
		require.NoError(t, run([]string{"gate", "-make", "make", "go-test"}, f.d))
		assert.Equal(t, []childCall{{"make", []string{"go-test"}}}, *f.calls)
	})
}

func Test_gate(t *testing.T) {
	t.Parallel()

	t.Run("normal の帯では元の make を1回起動する", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 11.99, nil, nil, true)
		require.NoError(t, gate([]string{"-make", "/usr/bin/make", "tf-validate-test"}, f.d))
		assert.Equal(t, []childCall{{"/usr/bin/make", []string{"-k", "tf-validate", "tf-test", "tf-policy", "check-plan-expected"}}}, *f.calls)
		assert.True(t, strings.HasPrefix(f.out.String(), "load-band: tf-validate-test を手元で実行します\nreason=load-threshold band=normal "))
	})

	t.Run("limited の帯では tf-validate-test に TF_GATES_JOBS を足す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		require.NoError(t, gate([]string{"-make", "make", "tf-validate-test"}, f.d))
		assert.Equal(t, []childCall{{"make", []string{"-k", "tf-validate", "tf-test", "tf-policy", "check-plan-expected", "TF_GATES_JOBS=2"}}}, *f.calls)
		assert.Contains(t, f.out.String(), "（負荷が高いので並列度を絞ります）\n")
		assert.Contains(t, f.out.String(), " active=6 window=1h0m0s jobs=2\n")
	})

	t.Run("limited の帯でも並列度のつまみの無い検査は元の引数のまま", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 15.99, nil, nil, true)
		require.NoError(t, gate([]string{"-make", "make", "go-test"}, f.d))
		assert.Equal(t, []childCall{{"make", []string{"go-test"}}}, *f.calls)
		assert.Contains(t, f.out.String(), " jobs=none\n")
	})

	t.Run("limited の帯で worktree を数えられなければ並列度 1", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 12, nil, nil, true)
		testenv.RemoveUnder(t, f.d.root, ".git")
		require.NoError(t, gate([]string{"-make", "make", "tf-validate-test"}, f.d))
		assert.Equal(t, "TF_GATES_JOBS=1", (*f.calls)[0].args[len((*f.calls)[0].args)-1])
		assert.Contains(t, f.out.String(), " active=unknown(")
	})

	t.Run("defer の帯では子を起動せず、任せた先と根拠を出して成功で返す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, true)
		require.NoError(t, gate([]string{"-make", "make", "layer-check"}, f.d))
		assert.Empty(t, *f.calls)
		assert.Equal(t,
			"load-band: layer-check を CI（terraform-gates.yaml）に任せました。手元では実行していません\n"+
				"reason=load-threshold band=defer load1=16 cpus=16 ratio=1 limited_at=0.75 defer_at=1 active=6 window=1h0m0s jobs=none\n",
			f.out.String())
	})

	t.Run("defer の帯で任せる先の workflow が無ければ、任せずに誤りで止める", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 16, nil, nil, false)
		require.ErrorIs(t, gate([]string{"-make", "make", "go-test"}, f.d), errWorkflowMissing)
		assert.Empty(t, *f.calls)
		assert.NotContains(t, f.out.String(), "任せました")
	})

	t.Run("load が読めなければ、高負荷でも手元で起動する", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 246, errLoadUnsupported, nil, true)
		require.NoError(t, gate([]string{"-make", "make", "go-test"}, f.d))
		assert.Equal(t, []childCall{{"make", []string{"go-test"}}}, *f.calls)
		assert.Contains(t, f.out.String(), "reason=load-unreadable(")
	})

	for _, v := range []string{"true", "", "false"} {
		t.Run("CI が立っていれば（値 "+v+"）飽和していても帯を見ずに起動する", func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 246, nil, strPtr(v), false)
			require.NoError(t, gate([]string{"-make", "make", "root-check"}, f.d))
			assert.Equal(t, []childCall{{"make", []string{"-k", "root-check"}}}, *f.calls)
			assert.Equal(t, "load-band: CI の中なので、帯を見ずに root-check を実行します\nreason=ci\n", f.out.String())
		})
	}

	t.Run("子の失敗をそのまま返す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 0, nil, nil, true)
		boom := errors.New("boom")
		f.d.runChild = func(string, []string) error { return boom }
		require.ErrorIs(t, gate([]string{"-make", "make", "go-test"}, f.d), boom)
	})

	t.Run("CI の中でも子の失敗をそのまま返す", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 0, nil, strPtr("true"), true)
		boom := errors.New("boom")
		f.d.runChild = func(string, []string) error { return boom }
		require.ErrorIs(t, gate([]string{"-make", "make", "go-test"}, f.d), boom)
	})

	writeFail := []struct {
		name string
		load float64
		ci   *string
	}{
		{"normal", 0, nil},
		{"limited", 12, nil},
		{"CI", 0, strPtr("true")},
	}

	for _, tc := range writeFail {
		t.Run(tc.name+" で判定の行を書けなければ、子を起動せず誤り", func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, tc.load, nil, tc.ci, true)
			f.d.out = failWriter{}
			require.Error(t, gate([]string{"-make", "make", "go-test"}, f.d))
			assert.Empty(t, *f.calls)
		})
	}

	t.Run("知らない検査は誤りで、子を起動しない", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 0, nil, nil, true)
		require.ErrorIs(t, gate([]string{"-make", "make", "tf-fmt-check"}, f.d), errUnknownCheck)
		assert.Empty(t, *f.calls)
	})

	usage := []struct {
		name string
		args []string
	}{
		{"-make が無ければ誤り", []string{"go-test"}},
		{"検査が無ければ誤り", []string{"-make", "make"}},
		{"検査が2つなら誤り", []string{"-make", "make", "go-test", "tf-lint"}},
		{"知らないフラグは誤り", []string{"-x", "-make", "make", "go-test"}},
	}

	for _, tc := range usage {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			f := newFixture(t, 0, nil, nil, true)
			require.ErrorIs(t, gate(tc.args, f.d), errUsage)
			assert.Empty(t, *f.calls)
		})
	}

	t.Run("すべての検査に任せる先と起動する make がある", func(t *testing.T) {
		t.Parallel()

		for name, c := range checks {
			assert.NotEmpty(t, c.goals, name)
			assert.Contains(t, []string{"go-test.yaml", "terraform-gates.yaml"}, c.workflow, name)
		}
	})
}

func Test_measure(t *testing.T) {
	t.Parallel()

	t.Run("load・CPU・動いている worktree を集める", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 7, nil, nil, true)
		m := measure(f.d)
		require.NoError(t, m.loadErr)
		require.NoError(t, m.actErr)
		assert.InDelta(t, 7, m.load, 1e-9)
		assert.Equal(t, 16, m.cpus)
		assert.Equal(t, 6, m.active)
	})

	t.Run("読めなかったものは誤りとして持つ", func(t *testing.T) {
		t.Parallel()

		f := newFixture(t, 0, errLoadFormat, nil, true)
		testenv.RemoveUnder(t, f.d.root, ".git")
		m := measure(f.d)
		require.ErrorIs(t, m.loadErr, errLoadFormat)
		require.Error(t, m.actErr)
	})
}

func Test_activeOrUnknown(t *testing.T) {
	t.Parallel()

	t.Run("数えられたならその数", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 6, activeOrUnknown(measurement{active: 6}))
	})

	t.Run("数えられなければ -1", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, -1, activeOrUnknown(measurement{active: 6, actErr: errGitPointer}))
	})
}

func Test_reasonLine(t *testing.T) {
	t.Parallel()

	t.Run("並列度を変えていなければ jobs=none", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t,
			"reason=load-threshold band=normal load1=7.5 cpus=16 ratio=0.4688 limited_at=0.75 defer_at=1 active=6 window=1h0m0s jobs=none",
			reasonLine(bandNormal, measurement{load: 7.5, cpus: 16, active: 6}, 0))
	})

	t.Run("並列度を変えたなら jobs に値", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, reasonLine(bandLimited, measurement{load: 12, cpus: 16, active: 6}, 2), " jobs=2")
	})

	t.Run("CPU の数が 0 なら ratio は unknown", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, reasonLine(bandNormal, measurement{load: 12}, 0), " ratio=unknown ")
	})
}

// failWriter は、書き込みを必ず失敗させる。
type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func Test_printLines(t *testing.T) {
	t.Parallel()

	t.Run("1行ずつ改行を付けて書く", func(t *testing.T) {
		t.Parallel()

		var b bytes.Buffer
		require.NoError(t, printLines(&b, "a", "b"))
		assert.Equal(t, "a\nb\n", b.String())
	})

	t.Run("書けなければ誤り", func(t *testing.T) {
		t.Parallel()
		require.Error(t, printLines(failWriter{}, "a"))
	})
}

func Test_failWriter_Write(t *testing.T) {
	t.Parallel()

	t.Run("必ず失敗する", func(t *testing.T) {
		t.Parallel()

		_, err := failWriter{}.Write([]byte("x"))
		require.Error(t, err)
	})
}

func Test_runChild(t *testing.T) {
	t.Parallel()

	t.Run("成功した子は nil", func(t *testing.T) {
		t.Parallel()

		bin := filepath.Join(t.TempDir(), "ok")
		fakeexec.Write(t, bin, "#!/bin/sh\nexit 0\n", 0o755)
		require.NoError(t, runChild(bin, []string{"a"}))
	})

	t.Run("子の終了コードを ExitError で返す", func(t *testing.T) {
		t.Parallel()

		bin := filepath.Join(t.TempDir(), "ng")
		fakeexec.Write(t, bin, "#!/bin/sh\nexit 3\n", 0o755)

		var exitErr *exec.ExitError
		require.ErrorAs(t, runChild(bin, nil), &exitErr)
		assert.Equal(t, 3, exitErr.ExitCode())
	})

	t.Run("起動できなければ誤り", func(t *testing.T) {
		t.Parallel()
		require.Error(t, runChild(filepath.Join(t.TempDir(), "missing"), nil))
	})
}
