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

func noLock(string) (func(), error) { return func() {}, nil }

func Test_run(t *testing.T) {
	t.Parallel()

	e := env{make: "/usr/bin/make"}
	call := func(t *testing.T, args []string, e env, mk *fakeMake, lock func(string) (func(), error)) (string, int, string, string) {
		t.Helper()
		root := t.TempDir()
		var stdout, stderr bytes.Buffer
		code := run(args, e, root, &stdout, &stderr, deps{runMake: mk.run, lock: lock})

		return root, code, stdout.String(), stderr.String()
	}
	readLog := func(t *testing.T, root, target string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(root, logDir, target+".txt"))
		require.NoError(t, err)

		return string(b)
	}

	t.Run("成功のときは何も出さずに 0 で、ログに子の出力を全部書く", func(t *testing.T) {
		t.Parallel()
		mk := &fakeMake{text: "\x1b[31m所見 3 件\x1b[0m\n"}
		root, code, stdout, stderr := call(t, []string{"-prefix", "ai-", "-target", "go-test"}, e, mk, noLock)

		assert.Equal(t, 0, code)
		assert.Empty(t, stdout)
		assert.Empty(t, stderr)
		assert.Equal(t, "\x1b[31m所見 3 件\x1b[0m\n", readLog(t, root, "go-test"))
		assert.Equal(t, "/usr/bin/make", mk.path)
		assert.Equal(t, []string{"--no-print-directory", "--", "go-test"}, mk.args)
	})

	t.Run("子が落ちたら、ログの場所と子の終了コードを1行出して同じ終了コードで終わる", func(t *testing.T) {
		t.Parallel()
		mk := &fakeMake{text: "失敗の詳細\n", code: 3}
		root, code, stdout, stderr := call(t, []string{"-prefix", "ai-", "-target", "go-test"}, e, mk, noLock)

		assert.Equal(t, 3, code)
		assert.Empty(t, stdout)
		assert.Equal(t, "make go-test が exit 3 で失敗しました。ログ: tmp/ai-logs/go-test.txt\n", stderr)
		assert.Equal(t, "失敗の詳細\n", readLog(t, root, "go-test"))
	})

	t.Run("ログは前回の中身を残さずに上書きし、所有者だけが読める", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, logDir), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(root, logDir, "go-test.txt"), []byte("前回の長い出力\n"), 0o644)) //nolint:gosec // G306: 前回の実行が緩い権限で残した形を作る

		code := run([]string{"-prefix", "ai-", "-target", "go-test"}, e, root, io.Discard, io.Discard, deps{runMake: (&fakeMake{text: "今回\n"}).run, lock: noLock})

		assert.Equal(t, 0, code)
		assert.Equal(t, "今回\n", readLog(t, root, "go-test"))
		info, err := os.Stat(filepath.Join(root, logDir, "go-test.txt"))
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	})

	t.Run("dry-run はログへ回さず、子の出力を stdout へ流す", func(t *testing.T) {
		t.Parallel()
		mk := &fakeMake{text: "echo plan\n"}
		root, code, stdout, stderr := call(t, []string{"-prefix", "ai-", "-target", "go-test"}, env{make: "make", makeflags: "n"}, mk, noLock)

		assert.Equal(t, 0, code)
		assert.Equal(t, "echo plan\n", stdout)
		assert.Empty(t, stderr)
		assert.NoDirExists(t, filepath.Join(root, logDir))
	})

	t.Run("子を起動する前に止めるものは、理由を1行出して 2 で、子を起動しない", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name string
			args []string
			e    env
			want string
		}{
			{name: "対象外の名前", args: []string{"-prefix", "ai-", "-target", "base-branch", "-exclude", "help base-branch"}, e: e, want: "make ai-base-branch: 出力そのものを読む"},
			{name: "パターンの対象外", args: []string{"-prefix", "ai-", "-target", "gate-go", "-exclude", "gate-%"}, e: e, want: "make ai-gate-go: 出力そのものを読む"},
			{name: "ai- を重ねた名前", args: []string{"-prefix", "ai-", "-target", "ai-go-test"}, e: e, want: "静かに走らせられる"},
			{name: "空白を含む名前", args: []string{"-prefix", "ai-", "-target", "lint apply-x"}, e: e, want: "静かに走らせられる"},
			{name: "空の名前", args: []string{"-prefix", "ai-", "-target", ""}, e: e, want: "静かに走らせられる"},
			{name: "MAKE が空", args: []string{"-prefix", "ai-", "-target", "go-test"}, e: env{}, want: "MAKE が空"},
			{name: "知らない flag", args: []string{"-x"}, e: e, want: "使い方"},
			{name: "接頭辞が無い", args: []string{"-target", "go-test"}, e: e, want: "使い方"},
			{name: "接頭辞の形でない", args: []string{"-prefix", "ai", "-target", "go-test"}, e: e, want: "使い方"},
			{name: "余った引数", args: []string{"-prefix", "ai-", "-target", "go-test", "extra"}, e: e, want: "使い方"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				mk := &fakeMake{}
				root, code, _, stderr := call(t, tc.args, tc.e, mk, noLock)

				assert.Equal(t, 2, code)
				assert.Contains(t, stderr, tc.want)
				assert.Equal(t, 0, mk.calls)
				assert.NoDirExists(t, filepath.Join(root, logDir))
			})
		}
	})

	t.Run("同じ target が実行中なら、子を起動せず 2 で実行中と出す", func(t *testing.T) {
		t.Parallel()
		mk := &fakeMake{}
		_, code, _, stderr := call(t, []string{"-prefix", "ai-", "-target", "go-test"}, e, mk, func(string) (func(), error) { return nil, errBusy })

		assert.Equal(t, 2, code)
		assert.Contains(t, stderr, "実行中")
		assert.Equal(t, 0, mk.calls)
	})

	t.Run("ログを開けないときは、子の失敗としてではなくログの問題として 2 で出し、子を起動しない", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.MkdirAll(filepath.Join(root, logDir, "go-test.txt"), 0o700))
		mk := &fakeMake{}
		var stderr bytes.Buffer

		code := run([]string{"-prefix", "ai-", "-target", "go-test"}, e, root, io.Discard, &stderr, deps{runMake: mk.run, lock: noLock})

		assert.Equal(t, 2, code)
		assert.Contains(t, stderr.String(), "ログ tmp/ai-logs/go-test.txt を開けません")
		assert.NotContains(t, stderr.String(), "失敗しました")
		assert.Equal(t, 0, mk.calls)
	})

	t.Run("ログの置き場を作れないときも、子を起動せず 2 で出す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(root, "tmp"), nil, 0o600))
		mk := &fakeMake{}
		var stderr bytes.Buffer

		code := run([]string{"-prefix", "ai-", "-target", "go-test"}, e, root, io.Discard, &stderr, deps{runMake: mk.run, lock: noLock})

		assert.Equal(t, 2, code)
		assert.Contains(t, stderr.String(), "ログの置き場 tmp/ai-logs を作れません")
		assert.Equal(t, 0, mk.calls)
	})

	t.Run("make を起動できないときは 2 で、失敗の1行を出さない", func(t *testing.T) {
		t.Parallel()
		mk := &fakeMake{err: xerrors.Wrapf(errTool, "make: 無い")}
		_, code, _, stderr := call(t, []string{"-prefix", "ai-", "-target", "go-test"}, e, mk, noLock)

		assert.Equal(t, 2, code)
		assert.Contains(t, stderr, "make を起動できません")
		assert.NotContains(t, stderr, "失敗しました")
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
		{name: "ai- を重ねる", in: "ai-go-test"},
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
				assert.NoError(t, err)

				return
			}
			assert.ErrorIs(t, err, errName)
		})
	}
}

func Test_dryRun(t *testing.T) {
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
		{name: "-- の後ろの変数の値は見ない", in: "s -- X=n"},
		{name: "引数を取る flag の引数の n は flag ではない", in: "-Inone"},
		{name: "1語目でない語は - 無しなら flag ではない", in: "s n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, dryRun(tc.in))
		})
	}
}

func Test_shortFlags(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "ks", shortFlags("ks"))
	assert.Equal(t, "k", shortFlags("kInone"))
	assert.Equal(t, "", shortFlags("j4"))
}
