package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_goworkText(t *testing.T) {
	t.Parallel()

	t.Run("前置きか前の export に GOWORK=off を持つ起動は通し、起動の数を返す", func(t *testing.T) {
		t.Parallel()

		for _, text := range []string{
			"GOWORK=off go -C scripts build ./x",
			"env A=1 GOWORK=off go -C scripts test ./...",
			"@$(GO_TOOL) $(POISON) GOWORK=off go -C scripts test ./...",
			"sh -c 'set -eu; export GOWORK=off; mkdir -p d; go -C scripts build ./x'",
			"cd scripts && GOWORK=off golangci-lint run ./...",
			"if GOWORK=off go -C scripts mod download; then",
			"command GOWORK=off go build ./x",
			"if true; then GOWORK=off go build ./x; fi",
			"for x in a; do GOWORK=off go vet ./...; done",
		} {
			n, f := goworkText("f", 1, text, true)
			assert.Equal(t, 1, n, text)
			assert.Empty(t, f, text)
		}
	})

	t.Run("コマンドの位置に無い go の語は数えない", func(t *testing.T) {
		t.Parallel()

		n, f := goworkText("f", 1, `echo "go mod download failed"`+"\n"+"mode=go build"+"\n"+`echo "then go build ./x" "do GOWORK=off go vet"`, true)
		assert.Zero(t, n)
		assert.Empty(t, f)
		n, _ = goworkText("f", 1, "go env GOMODCACHE", true)
		assert.Zero(t, n, "module を解決しない go env は対象の外")
	})

	t.Run("GOWORK=off を持たない起動は、論理行の番号を付けて落とす", func(t *testing.T) {
		t.Parallel()

		text := "x:\n\tsh -c 'set -eu; \\\n\tgo -C scripts build ./x'\ny:\n\t@go -C scripts vet ./..."
		n, f := goworkText("a.mk", 1, text, true)
		assert.Equal(t, 2, n)
		require.Len(t, f, 2)
		assert.Equal(t, 3, f[0].Line)
		assert.Contains(t, f[0].Message, `"go -C scripts build"`)
		assert.Equal(t, 5, f[1].Line)
	})

	t.Run("export は同じ論理行の前に在るときだけ効き、別の行や後ろの export は効かない", func(t *testing.T) {
		t.Parallel()

		_, f := goworkText("a.mk", 1, "export GOWORK=off\nx:\n\tgo build ./x", true)
		assert.Len(t, f, 1)
		_, f = goworkText("a.mk", 1, "go build ./x; export GOWORK=off", true)
		assert.Len(t, f, 1)
		_, f = goworkText("w", 1, "export GOWORK=off\ngo build ./x", false)
		assert.Empty(t, f, "run: の全体を本文にするときは、前の行の export が効く")
		for _, reset := range []string{"unset GOWORK", "unset -v GOWORK", "GOWORK=on", "GOWORK= ", "export GOWORK=offx"} {
			_, f = goworkText("w", 1, "export GOWORK=off; "+reset+"; go build ./x", false)
			assert.Len(t, f, 1, "export の後で外すか替えれば効かない: "+reset)
		}
		_, f = goworkText("w", 1, "export GOWORK=off; X=GOWORK; go build ./x", false)
		assert.Empty(t, f, "GOWORK を値に持つだけの代入は外していない")
		_, f = goworkText("w", 1, "export GOWORK=off; GOWORK=; go build ./x", false)
		assert.Len(t, f, 1, "空の値の代入は外す")
		_, f = goworkText("w", 1, "export GOWORK=off; env GOWORK=on true; GOWORK=on true; go build ./x", false)
		assert.Empty(t, f, "別のコマンドにだけ渡す前置きは、後ろの go の環境を替えない")
	})

	t.Run("GOWORK=off に似た前置きは通さず、if・command の後ろの起動も数える", func(t *testing.T) {
		t.Parallel()

		for _, text := range []string{"GOWORK=offx go build ./x", "XGOWORK=off go build ./x", "GOWORK=on go build ./x", "if go -C scripts mod download; then", "command go build ./x", "! go vet ./..."} {
			_, f := goworkText("f", 1, text, true)
			assert.Len(t, f, 1, text)
		}
	})
}

func Test_logicalLines(t *testing.T) {
	t.Parallel()

	t.Run("継続を繋いだ行と、その最初の行の番号を返す", func(t *testing.T) {
		t.Parallel()

		bodies, starts := logicalLines("a \\\nb\nc", 10)
		assert.Equal(t, []string{"a  \nb", "c"}, bodies)
		assert.Equal(t, []int{10, 12}, starts)
	})
}

func writeMake(t *testing.T, makefile string, mks map[string]string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	mf := filepath.Join(dir, "Makefile")
	require.NoError(t, os.WriteFile(mf, []byte(makefile), 0o600))
	md := filepath.Join(dir, "makefiles")
	require.NoError(t, os.MkdirAll(md, 0o700))
	for name, body := range mks {
		p := filepath.Join(md, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o700))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}
	return mf, md
}

func Test_checkMakeGowork(t *testing.T) {
	t.Parallel()

	t.Run("Makefile と下の階層の .mk を読み、.mk でないファイルとコメントは読まない", func(t *testing.T) {
		t.Parallel()

		mf, md := writeMake(t, "x:\n\tGOWORK=off go build ./x\n", map[string]string{
			"go/test.mk": "# go test ./... の説明\ny:\n\tgo test ./...\n",
			"README.md":  "\tgo test ./...\n",
		})
		f, err := checkMakeGowork(mf, md)
		require.NoError(t, err)
		require.Len(t, f, 1)
		assert.Equal(t, filepath.Join(md, "go", "test.mk"), f[0].File)
		assert.Equal(t, 3, f[0].Line)
	})

	t.Run("go の起動が1つも無ければ errNoTarget", func(t *testing.T) {
		t.Parallel()

		mf, md := writeMake(t, "x:\n\techo go build\n", map[string]string{"a.mk": "# go build\n"})
		_, err := checkMakeGowork(mf, md)
		require.ErrorIs(t, err, errNoTarget)
	})

	t.Run("Makefile かディレクトリが読めなければ errUnreadable", func(t *testing.T) {
		t.Parallel()

		mf, md := writeMake(t, "x:\n\tGOWORK=off go build ./x\n", nil)
		_, err := checkMakeGowork(filepath.Join(filepath.Dir(mf), "missing"), md)
		require.ErrorIs(t, err, errUnreadable)
		_, err = checkMakeGowork(mf, filepath.Join(md, "missing"))
		require.ErrorIs(t, err, errUnreadable)
	})
}

func Test_stripMakeComments(t *testing.T) {
	t.Parallel()

	t.Run("字下げを含むコメントの行だけを空にし、行の数を保つ", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "a\n\n\nb # c", stripMakeComments("a\n# x\n\t## y\nb # c"))
	})
}

func writeYAML(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f.yaml")
	require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	return p
}

func Test_checkComposeGowork(t *testing.T) {
	t.Parallel()

	t.Run("ツールランナーの environment が GOWORK: off を持てば通す", func(t *testing.T) {
		t.Parallel()
		f, err := checkComposeGowork(writeYAML(t, goodCompose))
		require.NoError(t, err)
		assert.Empty(t, f)
	})

	for name, body := range map[string]string{
		"値が off でない":        strings.Replace(goodCompose, `"off"`, `"on"`, 1),
		"キーが無い":             strings.Replace(goodCompose, "GOWORK", "GOFLAGS", 1),
		"environment が一覧の形": "services:\n  go_tool_runner:\n    environment:\n      - GOWORK=off\n",
		"environment が無い":   "services:\n  go_tool_runner:\n    image: x\n",
		"ほかの service だけが持つ": "services:\n  go_tool_runner:\n    image: x\n  other:\n    environment:\n      GOWORK: \"off\"\n",
	} {
		t.Run(name+"なら違反", func(t *testing.T) {
			t.Parallel()
			f, err := checkComposeGowork(writeYAML(t, body))
			require.NoError(t, err)
			assert.Len(t, f, 1)
		})
	}

	for name, body := range map[string]string{
		"service が無い":  "services:\n  other:\n    image: x\n",
		"YAML として読めない": "services: [",
	} {
		t.Run(name+"なら errUnreadable", func(t *testing.T) {
			t.Parallel()
			_, err := checkComposeGowork(writeYAML(t, body))
			require.ErrorIs(t, err, errUnreadable)
		})
	}

	t.Run("ファイルが無ければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := checkComposeGowork(filepath.Join(t.TempDir(), "missing.yaml"))
		require.ErrorIs(t, err, errUnreadable)
	})
}

func Test_checkStepsGowork(t *testing.T) {
	t.Parallel()

	t.Run("step ごとに run: の全体を本文にし、起動の数と、step の行から数えた違反を返す", func(t *testing.T) {
		t.Parallel()

		n, f := checkStepsGowork("w", []step{
			{line: 10, run: "export GOWORK=off\ngo build ./x"},
			{line: 20, run: "make x\ngo vet ./..."},
			{line: 30, uses: "actions/checkout@abc"},
		})
		assert.Equal(t, 2, n)
		require.Len(t, f, 1)
		assert.Equal(t, 21, f[0].Line)
	})
}

func Test_checkActionsGowork(t *testing.T) {
	t.Parallel()

	t.Run("各 action の step を確かめ、action の無いディレクトリとファイルは読まない", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "good"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "good", "action.yaml"), []byte(goodAction), 0o600))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "bad"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "bad", "action.yml"), []byte(strings.Replace(goodAction, "GOWORK=off ", "", 1)), 0o600))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "empty"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "README.md"), []byte("x"), 0o600))

		n, f, err := checkActionsGowork(dir)
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		require.Len(t, f, 1)
		assert.Equal(t, filepath.Join(dir, "bad", "action.yml"), f[0].File)
	})

	t.Run("ディレクトリが無いか、action に runs.steps が無ければ errUnreadable", func(t *testing.T) {
		t.Parallel()

		_, _, err := checkActionsGowork(filepath.Join(t.TempDir(), "missing"))
		require.ErrorIs(t, err, errUnreadable)

		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "x"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "x", "action.yaml"), []byte("runs:\n  using: node24\n"), 0o600))
		_, _, err = checkActionsGowork(dir)
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("action の定義に到達できなければ、無いものとして読み飛ばさず errUnreadable", func(t *testing.T) {
		t.Parallel()

		// 自分を指す symlink は stat が循環で落ちる（実行する利用者の権限に依らない）。
		dir := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "x"), 0o700))
		loop := filepath.Join(dir, "x", "action.yaml")
		require.NoError(t, os.Symlink(loop, loop))
		_, _, err := checkActionsGowork(dir)
		require.ErrorIs(t, err, errUnreadable)
	})
}

// Test_goworkOff_parentWorkspace は、検査が求める GOWORK=off の前置きが、checkout の親に置いた Go workspace を読まず、
// scripts/go.mod を選ぶことを確かめます（ADR-0103 決定14）。前置きが無ければ、親の workspace がビルドを決める。
func Test_goworkOff_parentWorkspace(t *testing.T) {
	t.Parallel()

	goBin, err := exec.LookPath("go")
	require.NoError(t, err, "go が PATH に無い")

	root := t.TempDir()
	scripts := filepath.Join(root, "scripts")
	require.NoError(t, os.MkdirAll(scripts, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "go.mod"), []byte("module example.com/scripts\n\ngo 1.21\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(scripts, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o600))
	// 親の workspace は scripts を use しない。workspace が効けば、scripts の module はビルドの対象の外になる。
	other := filepath.Join(root, "other")
	require.NoError(t, os.MkdirAll(other, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(other, "go.mod"), []byte("module example.com/other\n\ngo 1.21\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.21\n\nuse ./other\n"), 0o600))

	build := func(env ...string) (string, error) {
		cmd := exec.CommandContext(t.Context(), goBin, "-C", "scripts", "build", "-o", filepath.Join(t.TempDir(), "bin"), ".")
		cmd.Dir = root
		cmd.Env = append(append(os.Environ(), "GOFLAGS=", "GOWORK=", "GOTOOLCHAIN=local", "GOPROXY=off"), env...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}

	out, err := build()
	require.Error(t, err, "前置きが無ければ、親の workspace が scripts を外す")
	assert.Contains(t, out, "go.work", "落ちた理由が親の workspace であること")
	out, err = build(goworkOff)
	require.NoError(t, err, "GOWORK=off なら scripts/go.mod でビルドする: %s", out)
}

func Test_exported(t *testing.T) {
	t.Parallel()

	t.Run("最後の export GOWORK=off の後で、unset か、コマンドの位置で GOWORK だけを別の値に替える文が無ければ真", func(t *testing.T) {
		t.Parallel()

		assert.True(t, exported("export GOWORK=off; "))
		assert.True(t, exported("export GOWORK=off; echo GOWORK=on; "), "引数の中の字面は代入でない")
		assert.True(t, exported("export GOWORK=off; GOWORK=off; "))
		assert.True(t, exported("export GOWORK=on; export GOWORK=off; "), "最後の export を見る")
		assert.False(t, exported("echo ok; "))
		assert.False(t, exported("export GOWORK=offx; "))
		assert.False(t, exported("export GOWORK=off; GOWORK=on; "))
		assert.False(t, exported("export GOWORK=off; export GOWORK=; "))
		assert.False(t, exported("export GOWORK=off; unset GOWORK; "))
		assert.False(t, exported("export GOWORK=off; GOWORK=off; GOWORK=on; "), "続く代入も見る")
		assert.False(t, exported("export GOWORK=off; if true; then GOWORK=on; fi; "))
		assert.False(t, exported("export GOWORK=off; X=1 GOWORK=on; "), "代入だけの文")
		assert.True(t, exported("export GOWORK=off; X=1 GOWORK=on true; "), "コマンドにだけ渡す前置き")
	})
}

func Test_goworkAssignment(t *testing.T) {
	t.Parallel()

	t.Run("代入だけの文の GOWORK の値を返し、コマンドを伴う文と GOWORK の無い文は対象の外", func(t *testing.T) {
		t.Parallel()

		for stmt, want := range map[string]string{" GOWORK=on ": "on", "then export GOWORK=": "", "X=1 GOWORK=off": "off"} {
			v, ok := goworkAssignment(stmt)
			assert.True(t, ok, stmt)
			assert.Equal(t, want, v, stmt)
		}
		for _, stmt := range []string{"GOWORK=on go build", "X=1", "echo GOWORK=on", "", "$V=1 GOWORK=on"} {
			_, ok := goworkAssignment(stmt)
			assert.False(t, ok, stmt)
		}
	})
}
