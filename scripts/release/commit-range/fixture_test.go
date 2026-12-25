package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"scripts/lib/toolrun/tooltest"
)

const (
	elf  = "\x7fELF\x02\x01\x01\x00"
	shaA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	shaB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// repo は t.TempDir に建てた git のリポジトリです。
type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	r := &repo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.commit("base")
	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.CommandContext(r.t.Context(), "git", append([]string{
		"-C", r.dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null",
	}, args...)...)
	out, err := cmd.CombinedOutput()
	require.NoError(r.t, err, string(out))
	return strings.TrimSpace(string(out))
}

func (r *repo) commit(msg string) {
	r.t.Helper()
	r.git("commit", "-q", "--allow-empty", "-m", msg)
}

func noEnv() ([]string, error) { return nil, nil }

// newTopic は、main に base.txt を持つ commit を置いたリポジトリを建て、topic へ切り替えます。
func newTopic(t *testing.T) *repo {
	t.Helper()
	r := newRepo(t)
	r.write("base.txt", "base\n")
	r.commitAll("base.txt")
	r.git("switch", "-q", "-c", "topic")

	return r
}

func (r *repo) write(name, body string) {
	r.t.Helper()
	p := filepath.Join(r.dir, name)
	require.NoError(r.t, os.MkdirAll(filepath.Dir(p), 0o750))
	require.NoError(r.t, os.WriteFile(p, []byte(body), 0o600))
}

// commitAll は、作業ツリーの変更をすべて載せて commit します。
func (r *repo) commitAll(msg string) {
	r.t.Helper()
	r.git("add", "-A")
	r.commit(msg)
}

// fakeRange は、1件の commit（shaA）が通常の blob を1件（shaB）足した範囲を返す偽の git です。
func fakeRange(t *testing.T, opts ...tooltest.Option) *tooltest.Fake {
	t.Helper()
	f := tooltest.New(t, opts...)
	f.Set(stepResolve, "out", shaA+" commit\n")
	f.Set(stepShallow, "out", "false\n")
	f.Set(stepCountAll, "out", "1\n")
	f.Set(stepObjects, "out", shaA+"\n"+shaB+" a\n")
	f.Set(stepRead, "out", shaB+" blob 1\nx\n")

	return f
}
