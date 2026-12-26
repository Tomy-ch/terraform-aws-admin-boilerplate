package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/xerrors"
)

const commitMsg = "commit-msg:\n  commands:\n    m:\n      run: x\n"

// covering は、違反の無い設定です。
func covering() string {
	var b strings.Builder
	b.WriteString(commitMsg + "pre-push:\n  parallel: true\n  commands:\n")
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		b.WriteString("    " + name + ":\n      files: echo .lefthook.yaml\n")
		if entries[name] {
			b.WriteString("      use_stdin: true\n")
		}
		b.WriteString("      run: \"make " + name + " # {files}\"\n")
	}

	return b.String()
}

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), ".lefthook.yaml")
	require.NoError(t, os.WriteFile(p, []byte(body), 0o600))

	return p
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("決まった形なら通し、件数を出す", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, run([]string{"-config", write(t, covering())}, &out))
		assert.Contains(t, out.String(), "pre-push の 13 件")
	})

	const scan = "    secret-scan:\n      files: echo .lefthook.yaml\n      run: \"make secret-scan # {files}\"\n"
	for name, c := range map[string]struct{ old, repl, want string }{
		"run が一覧を使わない":         {`"make secret-scan # {files}"`, "make secret-scan", "secret-scan の run が"},
		"run が別の target を呼ぶ":   {`"make secret-scan # {files}"`, `"make typos # {files}"`, "secret-scan の run が"},
		"files が無い":            {scan, "    secret-scan:\n      run: \"make secret-scan # {files}\"\n", "secret-scan の files が"},
		"files が空を返しうる命令":      {scan, strings.Replace(scan, "echo .lefthook.yaml", "git diff --name-only", 1), "secret-scan の files が"},
		"glob で絞る":             {scan, scan + "      glob: \"*.go\"\n", "secret-scan の glob は"},
		"skip で飛ばす":            {scan, scan + "      skip: true\n", "secret-scan の skip は"},
		"項目が足りない":              {scan, "", "pre-push に secret-scan がありません"},
		"項目の中身が無い":             {scan, "    secret-scan:\n", "secret-scan の中身がありません"},
		"一覧に無い項目":              {scan, scan + "    typos:\n      run: make typos\n", "typos は、push の前に要る検査の一覧にありません"},
		"ref を読む項目に stdin が無い": {"      use_stdin: true\n", "", "push-refs の use_stdin が"},
		"stdin を渡さない":          {"use_stdin: true", "use_stdin: false", "push-refs の use_stdin が"},
		"stdin の旗が文字列":         {"use_stdin: true", `use_stdin: "true"`, "push-refs の use_stdin が"},
		"段の skip":              {"  parallel: true\n", "  parallel: true\n  skip: true\n", "pre-push の skip は"},
		"段の files":             {"  parallel: true\n", "  files: echo\n", "pre-push の files は"},
		"pre-commit を置く":       {commitMsg, commitMsg + "pre-commit:\n  commands: {}\n", "最上位の pre-commit は"},
		"別の設定を足す":              {commitMsg, commitMsg + "extends:\n  - other.yaml\n", "最上位の extends は"},
	} {
		t.Run(name+"なら、そこを名指して errFindings", func(t *testing.T) {
			t.Parallel()
			require.Contains(t, covering(), c.old)
			var out bytes.Buffer
			err := run([]string{"-config", write(t, strings.Replace(covering(), c.old, c.repl, 1))}, &out)
			require.ErrorIs(t, err, errFindings)
			assert.Contains(t, out.String(), c.want)
			assert.Contains(t, err.Error(), "1 件")
			assert.NotContains(t, out.String(), "✅")
		})
	}

	for name, c := range map[string]struct{ body, want string }{
		"空の設定":         {"", "pre-push がありません"},
		"pre-push が無い": {commitMsg, "pre-push がありません"},
		"pre-push が空":  {"pre-push:\n", "pre-push がありません"},
		"commands が無い": {"pre-push:\n  parallel: true\n", "pre-push に commands がありません"},
		"commands が0件": {"pre-push:\n  commands: {}\n", "pre-push に secret-scan がありません"},
	} {
		t.Run(name+"なら errFindings", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.ErrorIs(t, run([]string{"-config", write(t, c.body)}, &out), errFindings)
			assert.Contains(t, out.String(), c.want)
		})
	}

	t.Run("設定が無い・解釈できない・鍵が重なるなら errUnreadable", func(t *testing.T) {
		t.Parallel()
		for _, p := range []string{filepath.Join(t.TempDir(), "absent.yaml"), write(t, "pre-push: ["), write(t, "- a\n"), write(t, covering()+"pre-push:\n"), write(t, covering()+"---\npre-push:\n"), write(t, covering()+"---\n[")} {
			require.ErrorIs(t, run([]string{"-config", p}, &bytes.Buffer{}), errUnreadable)
		}
	})

	t.Run("知らない flag と位置引数は errUsage", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run([]string{"-no-such-flag"}, &bytes.Buffer{}), errUsage)
		require.ErrorIs(t, run([]string{"x"}, &bytes.Buffer{}), errUsage)
	})
}

func Test_entries(t *testing.T) {
	t.Parallel()

	t.Run("push の前に要る検査を、1つも落とさず足さない（ADR-0501 決定26）", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"actions-mise-pin-lint", "commitlint-push", "contents-write-lint", "egress-check", "oidc-job-lint", "pin-actions-check", "pr-comment-secret-lint",
			"push-refs", "runner-token-lint", "secret-scan", "secret-suppression-lint", "tf-job-lint", "trufflehog-scan",
		}, slices.Sorted(maps.Keys(entries)))
	})
}

func Test_decode(t *testing.T) {
	t.Parallel()

	t.Run("空の設定は nil で、誤りにしない", func(t *testing.T) {
		t.Parallel()
		cfg, err := decode(nil)
		require.NoError(t, err)
		assert.Nil(t, cfg)
	})

	t.Run("2つ目の文書が在れば、正しくても落とす", func(t *testing.T) {
		t.Parallel()
		_, err := decode([]byte("a: 1\n---\nb: 1\n"))
		require.ErrorContains(t, err, "文書が1つではありません")
	})
}

func Test_otherConfigs(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"lefthook.yml", "lefthook.yaml", ".lefthook.yml", "lefthook-local.yml", ".lefthook-local.toml", ".config/lefthook.json"} {
		t.Run(name+" が在れば、名指して errFindings", func(t *testing.T) {
			t.Parallel()
			p := write(t, covering())
			other := filepath.Join(filepath.Dir(p), name)
			require.NoError(t, os.MkdirAll(filepath.Dir(other), 0o700))
			require.NoError(t, os.WriteFile(other, nil, 0o600))
			got, err := otherConfigs(p)
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.Contains(t, got[0], other+" が在ります")
			require.ErrorIs(t, run([]string{"-config", p}, &bytes.Buffer{}), errFindings)
		})
	}

	t.Run("名前の似たファイルは数えない", func(t *testing.T) {
		t.Parallel()
		p := write(t, covering())
		for _, name := range []string{"lefthook-notes.md", ".lefthook.yaml.bak"} {
			require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(p), name), nil, 0o600))
		}
		got, err := otherConfigs(p)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run(".config がファイルなら、読む設定は無い", func(t *testing.T) {
		t.Parallel()
		p := write(t, covering())
		require.NoError(t, os.WriteFile(filepath.Join(filepath.Dir(p), ".config"), nil, 0o600))
		got, err := otherConfigs(p)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("ディレクトリを読めなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := otherConfigs(filepath.Join(t.TempDir(), "absent", ".lefthook.yaml"))
		require.ErrorIs(t, err, errUnreadable)
	})
}

func Test_judge(t *testing.T) {
	t.Parallel()

	t.Run("違反を名前の順に並べる", func(t *testing.T) {
		t.Parallel()
		got := judge(map[string]any{"remotes": 1, "extends": 1})
		require.Len(t, got, 3)
		assert.Contains(t, got[0], "extends")
		assert.Contains(t, got[1], "remotes")
	})
}

func Test_judgeCommand(t *testing.T) {
	t.Parallel()

	t.Run("足りない鍵と余る鍵を、どちらも挙げる", func(t *testing.T) {
		t.Parallel()
		got := judgeCommand("egress-check", map[string]any{"run": "make egress-check # {files}", "tags": "x"})
		require.Len(t, got, 2)
		assert.Contains(t, got[0], "egress-check の files が")
		assert.Contains(t, got[1], "egress-check の tags は")
	})
}

func Test_exitCode(t *testing.T) {
	t.Parallel()

	t.Run("違反だけが 1 で、検査の不全は 2", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 1, exitCode(xerrors.Wrap(errFindings, "x")))
		assert.Equal(t, 2, exitCode(errUnreadable))
		assert.Equal(t, 2, exitCode(errUsage))
	})
}
