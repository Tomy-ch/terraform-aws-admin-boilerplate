package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// repo は t.TempDir に建てた git のリポジトリです。
type repo struct {
	t   *testing.T
	dir string
}

// newRepo は、main に base.txt を持つ commit を1つ置いたリポジトリを建て、topic へ切り替えます。
func newRepo(t *testing.T) *repo {
	t.Helper()
	r := &repo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.write("base.txt", "base\n")
	r.commit("base")
	r.git("switch", "-q", "-c", "topic")

	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.CommandContext(r.t.Context(), "git", append([]string{
		"-C", r.dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid",
		"-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null", "-c", "core.autocrlf=false",
	}, args...)...)
	out, err := cmd.CombinedOutput()
	require.NoError(r.t, err, string(out))

	return strings.TrimSpace(string(out))
}

func (r *repo) write(name, body string) {
	r.t.Helper()
	p := filepath.Join(r.dir, name)
	require.NoError(r.t, os.MkdirAll(filepath.Dir(p), 0o750))
	require.NoError(r.t, os.WriteFile(p, []byte(body), 0o600))
}

// commit は、作業ツリーの変更をすべて載せて commit します。変更が無くても commit します。
func (r *repo) commit(msg string) {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", msg)
}

func environ() ([]string, error) { return os.Environ(), nil }
