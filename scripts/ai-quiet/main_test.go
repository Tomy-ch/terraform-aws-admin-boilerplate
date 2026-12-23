package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// testLogDir は、テストが渡すログの置き場（.makefiles/agents/quiet.mk の AI_LOG_DIR と同じ）。
const testLogDir = "tmp/ai-logs"

type fakeMake struct {
	text  string
	code  int
	err   error
	path  string
	args  []string
	calls int
}

func (f *fakeMake) run(path string, args []string, out io.Writer) (int, error) {
	f.calls++
	f.path, f.args = path, args
	if _, err := io.WriteString(out, f.text); err != nil {
		return 0, err
	}

	return f.code, f.err
}

// fakeLock は、受け取ったパスと、外した回数を残す。
type fakeLock struct {
	paths    []string
	unlocked int
	err      error
}

func (l *fakeLock) lock(path string) (func(), error) {
	l.paths = append(l.paths, path)
	if l.err != nil {
		return nil, l.err
	}

	return func() { l.unlocked++ }, nil
}

func Test_run(t *testing.T) {
	t.Parallel()

	e := env{make: "/usr/bin/make"}
	type result struct {
		root           string
		err            error
		stdout, stderr string
	}
	call := func(t *testing.T, root string, args []string, e env, mk *fakeMake, l *fakeLock) result {
		t.Helper()
		if root == "" {
			root = t.TempDir()
		}
		var stdout, stderr bytes.Buffer
		err := run(args, e, root, &stdout, &stderr, deps{runMake: mk.run, lock: l.lock})

		return result{root: root, err: err, stdout: stdout.String(), stderr: stderr.String()}
	}
	readLog := func(t *testing.T, root, target string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, testLogDir, target+".txt"))
		require.NoError(t, err)

		return string(b)
	}
	// args は、宣言が必ず持つ対象外（help）を渡した引数。後ろに足した -exclude が勝つ。
	args := func(target string, extra ...string) []string {
		return append([]string{"-prefix", "ai-", "-log-dir", testLogDir, "-target", target, "-exclude", "help"}, extra...)
	}

	t.Run("成功のときは何も出さず、ログに子の出力を全部書く", func(t *testing.T) {
		t.Parallel()
		mk := &fakeMake{text: "\x1b[31m所見 3 件\x1b[0m\n"}
		r := call(t, "", args("go-test"), e, mk, &fakeLock{})

		require.NoError(t, r.err)
		assert.Equal(t, 0, exitCode(r.err))
		assert.Empty(t, r.stdout)
		assert.Empty(t, r.stderr)
		assert.Equal(t, "\x1b[31m所見 3 件\x1b[0m\n", readLog(t, r.root, "go-test"))
		assert.Equal(t, "/usr/bin/make", mk.path)
		assert.Equal(t, []string{"--no-print-directory", "--", "go-test"}, mk.args)
	})

	t.Run("ログは -log-dir に渡した置き場へ書き、失敗の1行もその場所を指す", func(t *testing.T) {
		t.Parallel()
		r := call(t, "", args("go-test", "-log-dir", "tmp/other"), e, &fakeMake{text: "出力\n", code: 3}, &fakeLock{})

		require.ErrorIs(t, r.err, errChild)
		b, err := os.ReadFile(filepath.Join(r.root, "tmp", "other", "go-test.txt"))
		require.NoError(t, err)
		assert.Equal(t, "出力\n", string(b))
		assert.NoDirExists(t, filepath.Join(r.root, testLogDir))
		assert.Equal(t, "make go-test が exit 3 で失敗しました。ログ: tmp/other/go-test.txt\n", r.stderr)
	})

	t.Run("ロックは target ごとにログと別の置き場で取り、終われば外す", func(t *testing.T) {
		t.Parallel()
		l := &fakeLock{}
		r := call(t, "", args("go-test"), e, &fakeMake{}, l)

		require.NoError(t, r.err)
		assert.Equal(t, []string{filepath.Join(r.root, lockDir, "go-test.lock")}, l.paths)
		assert.Equal(t, 1, l.unlocked)
	})

	t.Run("子が落ちたら、ログの場所と子の終了コードを1行出し、errChild でその終了コードを運ぶ", func(t *testing.T) {
		t.Parallel()
		l := &fakeLock{}
		r := call(t, "", args("go-test"), e, &fakeMake{text: "失敗の詳細\n", code: 3}, l)

		require.ErrorIs(t, r.err, errChild)
		assert.Equal(t, 3, exitCode(r.err))
		assert.Equal(t, "make go-test が exit 3 で失敗しました。ログ: tmp/ai-logs/go-test.txt\n", r.stderr)
		assert.Equal(t, "失敗の詳細\n", readLog(t, r.root, "go-test"))
		assert.Equal(t, 1, l.unlocked, "落ちてもロックを外す")
	})

	t.Run("ログは前回の中身を残さずに上書きし、所有者だけが読める権限に直す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, testLogDir), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(root, testLogDir, "go-test.txt"), []byte("前回の長い出力\n"), 0o644)) //nolint:gosec // G306: 前回の実行が緩い権限で残した形を作る

		r := call(t, root, args("go-test"), e, &fakeMake{text: "今回\n"}, &fakeLock{})

		require.NoError(t, r.err)
		assert.Equal(t, "今回\n", readLog(t, root, "go-test"))
		info, err := os.Stat(filepath.Join(root, testLogDir, "go-test.txt"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})

	t.Run("dry-run はログへ回さず、ロックも取らず、子の出力を stdout へ流す", func(t *testing.T) {
		t.Parallel()
		mk := &fakeMake{text: "echo plan\n"}
		l := &fakeLock{}
		r := call(t, "", args("go-test"), env{make: "make", makeflags: "n"}, mk, l)

		require.NoError(t, r.err)
		assert.Equal(t, "echo plan\n", r.stdout)
		assert.Empty(t, r.stderr)
		assert.Equal(t, []string{"--no-print-directory", "--", "go-test"}, mk.args)
		assert.NoDirExists(t, filepath.Join(r.root, testLogDir))
		assert.Empty(t, l.paths)
	})

	t.Run("dry-run で子が落ちたら、失敗の1行を出さずに子の終了コードを運ぶ", func(t *testing.T) {
		t.Parallel()
		r := call(t, "", args("go-test"), env{make: "make", makeflags: "n"}, &fakeMake{code: 2}, &fakeLock{})

		require.ErrorIs(t, r.err, errChild)
		assert.Equal(t, 2, exitCode(r.err))
		assert.Empty(t, r.stderr)
	})

	t.Run("dry-run でも make を起動できなければ errTool で、ログを作らない", func(t *testing.T) {
		t.Parallel()
		r := call(t, "", args("go-test"), env{make: "make", makeflags: "n"}, &fakeMake{err: xerrors.Wrapf(errTool, "無い")}, &fakeLock{})

		require.ErrorIs(t, r.err, errTool)
		assert.Equal(t, 2, exitCode(r.err))
		assert.NoDirExists(t, filepath.Join(r.root, testLogDir))
	})

	t.Run("子を起動する前に止めるものは、理由を1行出してそのセンチネルを返し、子もロックも置き場も作らない", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name    string
			args    []string
			e       env
			want    error
			wantMsg string
		}{
			{name: "対象外の名前", args: args("base-branch", "-exclude", "help base-branch"), e: e, want: errExcluded, wantMsg: "make ai-base-branch: "},
			{name: "パターンの対象外", args: args("gate-go", "-exclude", "gate-%"), e: e, want: errExcluded, wantMsg: "make ai-gate-go: "},
			{name: "対象外が空", args: args("go-test", "-exclude", " "), e: e, want: errUsage, wantMsg: "-exclude が空"},
			{name: "対象外を渡さない", args: []string{"-prefix", "ai-", "-log-dir", testLogDir, "-target", "go-test"}, e: e, want: errUsage, wantMsg: "-exclude が空"},
			{name: "ログの置き場を渡さない", args: []string{"-prefix", "ai-", "-target", "go-test", "-exclude", "help"}, e: e, want: errUsage, wantMsg: "-log-dir は"},
			{name: "ログの置き場が tmp の外", args: args("go-test", "-log-dir", "logs"), e: e, want: errUsage, wantMsg: "-log-dir は"},
			{name: "ログの置き場が上へ出る", args: args("go-test", "-log-dir", "tmp/../x"), e: e, want: errUsage, wantMsg: "-log-dir は"},
			{name: "ログの置き場が tmp そのもの", args: args("go-test", "-log-dir", "tmp"), e: e, want: errUsage, wantMsg: "-log-dir は"},
			{name: "ログの置き場が tmp と接頭辞を共有する兄弟", args: args("go-test", "-log-dir", "tmpx/ai-logs"), e: e, want: errUsage, wantMsg: "-log-dir は"},
			{name: "ログの置き場が絶対パス", args: args("go-test", "-log-dir", "/tmp/ai"), e: e, want: errUsage, wantMsg: "-log-dir は"},
			{name: "接頭辞を重ねた名前", args: args("ai-go-test"), e: e, want: errName, wantMsg: `"ai-go-test"`},
			{name: "空白を含む名前", args: args("lint apply-x"), e: e, want: errName, wantMsg: `"lint apply-x"`},
			{name: "空の名前", args: args(""), e: e, want: errName, wantMsg: `""`},
			{name: "MAKE が空", args: args("go-test"), e: env{}, want: errNoMake, wantMsg: "make ai-go-test: "},
			{name: "知らない flag", args: []string{"-x"}, e: e, want: errUsage, wantMsg: "使い方"},
			{name: "余った引数", args: args("go-test", "extra"), e: e, want: errUsage, wantMsg: "使い方"},
			{name: "接頭辞が無い", args: []string{"-log-dir", testLogDir, "-target", "go-test", "-exclude", "help"}, e: e, want: errUsage, wantMsg: "使い方"},
			{name: "接頭辞の形でない", args: []string{"-prefix", "ai", "-log-dir", testLogDir, "-target", "go-test", "-exclude", "help"}, e: e, want: errUsage, wantMsg: "使い方"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				mk := &fakeMake{}
				l := &fakeLock{}
				r := call(t, "", tc.args, tc.e, mk, l)

				require.ErrorIs(t, r.err, tc.want)
				assert.Equal(t, 2, exitCode(r.err))
				assert.Contains(t, r.stderr, tc.wantMsg)
				assert.Equal(t, 1, bytes.Count([]byte(r.stderr), []byte("\n")), "理由は1行")
				assert.Equal(t, 0, mk.calls)
				assert.Empty(t, l.paths)
				assert.NoDirExists(t, filepath.Join(r.root, testLogDir))
			})
		}
	})

	t.Run("ロックを取れなければ、そのエラーで止め、子を起動しない", func(t *testing.T) {
		t.Parallel()
		for name, lockErr := range map[string]error{
			"同じ target が実行中": errBusy,
			"ロックのファイルを開けない":  xerrors.New("開けない"),
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				mk := &fakeMake{}
				r := call(t, "", args("go-test"), e, mk, &fakeLock{err: lockErr})

				require.ErrorIs(t, r.err, lockErr)
				assert.Equal(t, 2, exitCode(r.err))
				assert.Contains(t, r.stderr, "make ai-go-test: ")
				assert.Equal(t, 0, mk.calls)
			})
		}
	})

	t.Run("同じ target が実行中なら、前の実行のログを1バイトも変えない", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, testLogDir), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(root, testLogDir, "go-test.txt"), []byte("先の実行の出力\n"), 0o600))
		r := call(t, root, args("go-test"), e, &fakeMake{text: "後の出力\n"}, &fakeLock{err: errBusy})

		require.ErrorIs(t, r.err, errBusy)
		assert.Equal(t, "先の実行の出力\n", readLog(t, root, "go-test"))
	})

	t.Run("接頭辞は渡されたものを使い、それを重ねた名前を拒む", func(t *testing.T) {
		t.Parallel()
		ok := call(t, "", []string{"-prefix", "q-", "-log-dir", testLogDir, "-target", "ai-lint", "-exclude", "help"}, e, &fakeMake{}, &fakeLock{})
		require.NoError(t, ok.err, "別の接頭辞なら ai- で始まる名前も1つの target")

		ng := call(t, "", []string{"-prefix", "q-", "-log-dir", testLogDir, "-target", "q-lint", "-exclude", "help"}, e, &fakeMake{}, &fakeLock{})
		require.ErrorIs(t, ng.err, errName)
		assert.Contains(t, ng.stderr, "make q-")
	})

	t.Run("ログを開けないときは、子の失敗ではなく errLog で、子を起動しない", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, testLogDir, "go-test.txt"), 0o700))
		mk := &fakeMake{}
		r := call(t, root, args("go-test"), e, mk, &fakeLock{})

		require.ErrorIs(t, r.err, errLog)
		require.NotErrorIs(t, r.err, errChild)
		assert.Contains(t, r.stderr, "tmp/ai-logs/go-test.txt")
		assert.Equal(t, 0, mk.calls)
	})

	t.Run("ログが symlink なら辿らずに errLog で、指す先を書き換えない", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		outside := filepath.Join(t.TempDir(), "outside.txt")
		require.NoError(t, os.WriteFile(outside, []byte("守る中身\n"), 0o600))
		require.NoError(t, os.MkdirAll(filepath.Join(root, testLogDir), 0o700))
		require.NoError(t, os.Symlink(outside, filepath.Join(root, testLogDir, "go-test.txt")))
		mk := &fakeMake{text: "上書き\n"}
		r := call(t, root, args("go-test"), e, mk, &fakeLock{})

		require.ErrorIs(t, r.err, errLog)
		assert.Equal(t, 0, mk.calls)
		b, err := os.ReadFile(outside)
		require.NoError(t, err)
		assert.Equal(t, "守る中身\n", string(b))
	})

	t.Run("ログやロックの置き場が symlink なら辿らずに errLog で、指す先に書かない", func(t *testing.T) {
		t.Parallel()
		for _, dir := range []string{testLogDir, lockDir} {
			t.Run(dir, func(t *testing.T) {
				t.Parallel()
				root := t.TempDir()
				outside := t.TempDir()
				require.NoError(t, os.MkdirAll(filepath.Join(root, "tmp"), 0o700))
				require.NoError(t, os.Symlink(outside, filepath.Join(root, dir)))
				mk := &fakeMake{text: "x\n"}
				r := call(t, root, args("go-test"), e, mk, &fakeLock{})

				require.ErrorIs(t, r.err, errLog)
				assert.Equal(t, 0, mk.calls)
				entries, err := os.ReadDir(outside)
				require.NoError(t, err)
				assert.Empty(t, entries)
			})
		}
	})

	t.Run("置き場を作れないときも errLog で、子を起動しない", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "tmp"), nil, 0o600))
		mk := &fakeMake{}
		r := call(t, root, args("go-test"), e, mk, &fakeLock{})

		require.ErrorIs(t, r.err, errLog)
		assert.Equal(t, 0, mk.calls)
	})

	t.Run("make を起動できないときは errTool で、失敗の1行を出さない", func(t *testing.T) {
		t.Parallel()
		r := call(t, "", args("go-test"), e, &fakeMake{err: xerrors.Wrapf(errTool, "無い")}, &fakeLock{})

		require.ErrorIs(t, r.err, errTool)
		assert.Equal(t, 2, exitCode(r.err))
		assert.NotContains(t, r.stderr, "失敗しました")
	})
}

func Test_exitCode(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		err  error
		want int
	}{
		{name: "nil は 0", err: nil, want: 0},
		{name: "子の失敗は子の終了コード", err: &childError{code: 7}, want: 7},
		{name: "包んだ子の失敗も子の終了コード", err: xerrors.Wrapf(&childError{code: 4}, "包む"), want: 4},
		{name: "それ以外は 2", err: errName, want: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, exitCode(tc.err))
		})
	}
}

func Test_childError_Error(t *testing.T) {
	t.Parallel()

	t.Run("終了コードを文に含め、errChild として判定できる", func(t *testing.T) {
		t.Parallel()
		err := &childError{code: 5}

		assert.Contains(t, err.Error(), "exit 5")
		assert.ErrorIs(t, err, errChild)
	})
}

func Test_childError_Unwrap(t *testing.T) {
	t.Parallel()

	t.Run("errChild を返す", func(t *testing.T) {
		t.Parallel()
		assert.Same(t, errChild, (&childError{code: 1}).Unwrap())
	})
}

func Test_realDir(t *testing.T) {
	t.Parallel()

	t.Run("各段が実のディレクトリなら通す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, "tmp", "a"), 0o700))
		require.NoError(t, realDir(root, "tmp/a"))
	})

	t.Run("途中の段が symlink なら errLog", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, "real", "a"), 0o700))
		require.NoError(t, os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "tmp")))
		require.ErrorIs(t, realDir(root, "tmp/a"), errLog)
	})

	t.Run("ファイルなら errLog", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "tmp"), nil, 0o600))
		require.ErrorIs(t, realDir(root, "tmp"), errLog)
	})

	t.Run("無ければ段ごとに作る", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, realDir(root, "tmp/a"))
		assert.DirExists(t, filepath.Join(root, "tmp", "a"))
	})

	t.Run("途中の段が symlink なら、指す先に何も作らない", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		outside := t.TempDir()
		require.NoError(t, os.Symlink(outside, filepath.Join(root, "tmp")))

		require.ErrorIs(t, realDir(root, "tmp/ai-logs"), errLog)
		assert.NoDirExists(t, filepath.Join(outside, "ai-logs"))
	})
}

func Test_checkTarget(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		in   string
		ok   bool
	}{
		{name: "ふつうの名前", in: "tf-validate-test", ok: true},
		{name: "点と下線と +", in: "a.b_c+d", ok: true},
		{name: "空", in: ""},
		{name: "先頭の -（make の option になる）", in: "-k"},
		{name: "接頭辞を重ねる", in: "ai-go-test"},
		{name: "/ を含む", in: "check-set-passed/x"},
		{name: "= を含む（変数の代入になる）", in: "A=b"},
		{name: "空白を含む（2つの target に分かれる）", in: "lint apply-x"},
		{name: "% を含む", in: "gate-%"},
		{name: "単引用符を含む", in: "a'b"},
		{name: "$ を含む", in: "a$(x)"},
		{name: "先頭の点", in: ".ai-quiet-always"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := checkTarget(tc.in, "ai-")
			if tc.ok {
				require.NoError(t, err)

				return
			}
			require.ErrorIs(t, err, errName)
		})
	}
}

func Test_noExec(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, in string
		want     bool
	}{
		{name: "空", in: ""},
		{name: "1語目にまとめた n", in: "kn --jobserver-fds=3,4 -j", want: true},
		{name: "1語目の n だけ", in: "n", want: true},
		{name: "- 付きの n", in: "-n", want: true},
		{name: "長い名前", in: " --just-print", want: true},
		{name: "--dry-run", in: "--dry-run", want: true},
		{name: "--recon", in: "--recon", want: true},
		{name: "-s だけ", in: "s"},
		{name: "--no-print-directory は n を含むが dry-run ではない", in: " --no-print-directory -- V=a\\ b"},
		{name: "-- の後ろは = を含まない語でも見ない", in: "s -- n"},
		{name: "-- の後ろの - 付きの語も見ない", in: "s -- -n"},
		{name: "1語目が - 無しの代入は flag ではない", in: "X=n"},
		{name: "引数を取る flag の引数の n は flag ではない", in: "-Inone"},
		{name: "1語目の引数を取る flag の後ろの n は見ない", in: "kWnone"},
		{name: "1語目でない語は - 無しなら flag ではない", in: "s n"},
		{name: "question（-q）も実行しないモード", in: "q", want: true},
		{name: "touch（-t）も実行しないモード", in: "-t", want: true},
		{name: "--question", in: "--question", want: true},
		{name: "--touch", in: "--touch", want: true},
		{name: "3.81 が -- 無しで末尾に置いた変数の値の -n は見ない", in: "s MSG=x\\ -n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, noExec(tc.in))
		})
	}
}

func Test_shortFlags(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, in, want string
	}{
		{name: "引数を取る flag が無ければそのまま", in: "ks", want: "ks"},
		{name: "引数を取る flag から後ろを落とす", in: "kInone", want: "k"},
		{name: "先頭が引数を取る flag なら空", in: "j4", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, shortFlags(tc.in))
		})
	}
}
