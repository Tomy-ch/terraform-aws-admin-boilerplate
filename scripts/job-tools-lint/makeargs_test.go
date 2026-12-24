package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func point(run string, block bool, env map[string]string) runPoint {
	return runPoint{
		Job:      &wfJob{File: "w.yaml", ID: "j"},
		Step:     &wfStep{Run: run, RunLine: 10, RunBlock: block},
		Supplied: map[string]bool{},
		Env:      env,
	}
}

func Test_makeEnv(t *testing.T) {
	t.Parallel()
	got := makeEnv(map[string]string{"RUNNER_MODE": "host", "TOKEN": "${{ secrets.X }}"})
	assert.Equal(t, map[string]string{"RUNNER_MODE": "host", "TOKEN": "job-tools-lint-expr-TOKEN"}, got)
}

func Test_stepMakes(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("option・変数・入口・前置き・env を読み、行を workflow の行にする", func(t *testing.T) {
			t.Parallel()
			ms, err := stepMakes(point("set +e\nX=1 make -k -s layer-check RUNNER_MODE=host V=\"$a\" 2>&1 | tee l", true, map[string]string{"E": "e"}))
			require.NoError(t, err)
			require.Len(t, ms, 1)
			m := ms[0]
			assert.Equal(t, []string{"-k", "-s", "layer-check", "RUNNER_MODE=host", "V=" + dynamicArg + "V"}, m.Inv.Args)
			assert.Equal(t, []string{"layer-check"}, m.Goals)
			assert.Equal(t, map[string]string{"E": "e", "X": "1"}, m.Inv.Env)
			assert.Equal(t, 12, m.Line)
		})

		t.Run("env・command・exec の後ろの make を読む", func(t *testing.T) {
			t.Parallel()
			ms, err := stepMakes(point("env A=1 make a\ncommand make b\nexec make c", false, nil))
			require.NoError(t, err)
			require.Len(t, ms, 3)
			assert.Equal(t, "1", ms[0].Inv.Env["A"], "env の代入は make の env")
			assert.Equal(t, []string{"b"}, ms[1].Goals)
			assert.Equal(t, []string{"c"}, ms[2].Goals)
		})

		t.Run("command -v make は問い合わせで、起動ではない", func(t *testing.T) {
			t.Parallel()
			ms, err := stepMakes(point("command -v make\ncommand -p -v make", false, nil))
			require.NoError(t, err)
			assert.Empty(t, ms)
		})

		t.Run("make の無い本文は0件", func(t *testing.T) {
			t.Parallel()
			ms, err := stepMakes(point("echo make x", false, nil))
			require.NoError(t, err)
			assert.Empty(t, ms)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		cases := map[string]string{
			"入口が変数":    `make "$target" RUNNER_MODE=host`,
			"-C は読めない": "make -C x y",
			"-f は読めない": "make -f x y",
			// G204 の抑止の理由が言う「option は閉じた一覧で読む」を固定する。一覧の外の option は、Makefile を
			// 変えないものでも拒む。
			"一覧の外の -j":          "make -j4 y",
			"一覧の外の -n":          "make -n y",
			"一覧の外の --eval":      "make --eval=x y",
			"読めない前置きの引数の make":  "sudo make y",
			"timeout の引数の make": "timeout 60 make y",
			"env の語が決まらない":      `env "$x" make y`,
			"env -i の後ろの make":  "env -i make y",
			"変数を消す置換の後ろの make":  `env $(env | sed -n 's/^\(AWS_[A-Za-z0-9_]*\)=.*/-u \1/p') make y`,
			"ほかの置換の後ろの make":    "env $(printf make) fmt",
			"入口が無い":             "make RUNNER_MODE=host",
			"前置きの値が決まらない":       `X="$y" make a`,
			"読めない引数":            "make a@b",
			"shell として読めない":     "make a 'b",
		}
		for name, src := range cases {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, err := stepMakes(point(src, false, nil))
				require.ErrorIs(t, err, errMakeArgs)
			})
		}
	})
}

func Test_runLine(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 13, runLine(&wfStep{RunLine: 10, RunBlock: true}, 3), "ブロックの本文は run: の次の行から")
	assert.Equal(t, 10, runLine(&wfStep{RunLine: 10}, 1), "plain の値は run: と同じ行から")
}

func Test_checkChildArgs(t *testing.T) {
	t.Parallel()
	require.NoError(t, checkChildArgs([]string{"--no-print-directory", "-k", "-j2", "-j", "V=1", "a", "check-set-passed/b"}))
	for _, bad := range [][]string{{"PATH:=x"}, {"V?=1"}, {"-C", "d"}, {"-n"}, {"a@b"}} {
		require.ErrorIs(t, checkChildArgs(bad), errMakeArgs, "%v", bad)
	}
}

func Test_stepMakeOf(t *testing.T) {
	t.Parallel()

	t.Run("make の起動を、行と入口と env つきで返す", func(t *testing.T) {
		t.Parallel()
		p := point("X=1 make -k a V=1", false, map[string]string{"E": "e"})
		m, err := stepMakeOf(p, call0(t, p.Step.Run))
		require.NoError(t, err)
		require.NotNil(t, m)
		assert.Equal(t, []string{"a"}, m.Goals)
		assert.Equal(t, []string{"-k", "a", "V=1"}, m.Inv.Args)
		assert.Equal(t, map[string]string{"E": "e", "X": "1"}, m.Inv.Env)
		assert.Equal(t, 10, m.Line)
	})

	t.Run("make でない起動と問い合わせは nil", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{"echo make x", "command -v make"} {
			p := point(src, false, nil)
			m, err := stepMakeOf(p, call0(t, src))
			require.NoError(t, err, src)
			assert.Nil(t, m, src)
		}
	})

	t.Run("Job を持たない起動でも、誤りでなければ位置を読まない", func(t *testing.T) {
		t.Parallel()
		for src, isMake := range map[string]bool{"command -v make": false, "echo x": false, "make a": true} {
			p := point(src, false, nil)
			p.Job = nil
			m, err := stepMakeOf(p, call0(t, src))
			require.NoError(t, err, src)
			assert.Equal(t, isMake, m != nil, src)
		}
	})

	t.Run("読めない形は位置つきで落ちる", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{"make RUNNER_MODE=host", `X="$y" make a`, "sudo make y", "env -i make y"} {
			p := point(src, false, nil)
			_, err := stepMakeOf(p, call0(t, src))
			require.ErrorIs(t, err, errMakeArgs, src)
			assert.Contains(t, err.Error(), "w.yaml:10", src)
		}
	})
}

func Test_stepMakeArgs(t *testing.T) {
	t.Parallel()

	t.Run("option・変数・入口を Args に足し、入口を返す", func(t *testing.T) {
		t.Parallel()
		inv := makeInvocation{}
		goals, err := stepMakeArgs(call0(t, `make -s a V="$x" W=1 b`), &inv, func() string { return "w" })
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, goals)
		assert.Equal(t, []string{"-s", "a", "V=" + dynamicArg + "V", "W=1", "b"}, inv.Args)
	})

	t.Run("入口が無ければ空", func(t *testing.T) {
		t.Parallel()
		inv := makeInvocation{}
		goals, err := stepMakeArgs(call0(t, "make V=1"), &inv, func() string { return "w" })
		require.NoError(t, err)
		assert.Empty(t, goals)
	})

	t.Run("読めない引数は where を添えて落ちる", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{`make "$t"`, "make -C x y", "make a@b"} {
			inv := makeInvocation{}
			_, err := stepMakeArgs(call0(t, src), &inv, func() string { return "here:1" })
			require.ErrorIs(t, err, errMakeArgs, src)
			assert.Contains(t, err.Error(), "here:1", src)
		}
	})
}
