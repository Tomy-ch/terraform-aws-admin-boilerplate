package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

// mergeRepo は、base の commit から topic を切り、base 側で検査 new を足して進めた後に、GitHub の merge commit と同じく
// base の先頭へ topic を merge した実物のリポジトリを返す。
func mergeRepo(t *testing.T) (dir, oldBase, merge, head string) {
	t.Helper()
	dir, oldBase = commitRepo(t, map[string]string{checksdecl.File: repoDecl, branchdecl.File: branchesFixture, "README.md": "x\n"})
	gitIn(t, dir, "checkout", "-q", "-b", "topic")
	writeFile(t, dir, "docs/a.md", "a\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "topic")
	head = gitIn(t, dir, "rev-parse", "HEAD")
	gitIn(t, dir, "checkout", "-q", oldBase)
	writeFile(t, dir, checksdecl.File, addedDecl)
	gitIn(t, dir, "commit", "-qam", "base adds a check")
	gitIn(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "topic")
	merge = gitIn(t, dir, "rev-parse", "HEAD")
	return dir, oldBase, merge, head
}

func Test_prBase(t *testing.T) {
	t.Parallel()

	t.Run("merge commit の第1の親を返す", func(t *testing.T) {
		t.Parallel()
		dir, _, merge, head := mergeRepo(t)
		got, err := prBase(hostGit(dir), merge, head)
		require.NoError(t, err)
		assert.Equal(t, gitIn(t, dir, "rev-parse", merge+"^1"), got)
	})

	// 第2の親が head でない merge commit は、別の Pull Request か古い head の木で、その workflow の定義で判定できない。
	t.Run("第2の親が head と違えば errMerge", func(t *testing.T) {
		t.Parallel()
		dir, oldBase, merge, _ := mergeRepo(t)
		_, err := prBase(hostGit(dir), merge, oldBase)
		require.ErrorIs(t, err, errMerge)
	})

	t.Run("merge commit でなければ errMerge", func(t *testing.T) {
		t.Parallel()
		dir, _, _, head := mergeRepo(t)
		_, err := prBase(hostGit(dir), head, head)
		require.ErrorIs(t, err, errMerge)
	})

	t.Run("親が3つの merge commit は errMerge", func(t *testing.T) {
		t.Parallel()
		dir, _, merge, head := mergeRepo(t)
		gitIn(t, dir, "checkout", "-q", "-b", "third", merge+"^1")
		writeFile(t, dir, "c.md", "c\n")
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "commit", "-q", "-m", "third")
		third := gitIn(t, dir, "rev-parse", "HEAD")
		gitIn(t, dir, "checkout", "-q", merge+"^1")
		gitIn(t, dir, "merge", "-q", "--no-ff", "-m", "octopus", head, third)
		_, err := prBase(hostGit(dir), gitIn(t, dir, "rev-parse", "HEAD"), head)
		require.ErrorIs(t, err, errMerge)
	})

	t.Run("merge commit を読めなければ errGit", func(t *testing.T) {
		t.Parallel()
		dir, _, _, head := mergeRepo(t)
		_, err := prBase(hostGit(dir), "0000000000000000000000000000000000000001", head)
		require.ErrorIs(t, err, errGit)
	})

	t.Run("head が無ければ使い方の誤り", func(t *testing.T) {
		t.Parallel()
		_, err := prBase(gitReader{}, "m", "")
		require.ErrorIs(t, err, errUsage)
	})

	t.Run("親を読めなければ誤りを返す", func(t *testing.T) {
		t.Parallel()
		errBoom := xerrors.New("boom")
		_, err := prBase(gitReader{parents: func(string) ([]string, error) { return nil, errBoom }}, "m", "h")
		require.ErrorIs(t, err, errBoom)
	})
}

func Test_run_merge(t *testing.T) {
	t.Parallel()

	t.Run("changes は merge commit の第1の親の宣言で選び、分岐の後に base が足した検査を呼ぶ", func(t *testing.T) {
		t.Parallel()
		dir, _, merge, head := mergeRepo(t)
		out := filepath.Join(t.TempDir(), "out")
		var w bytes.Buffer
		require.NoError(t, run([]string{"changes", "--merge", merge, "--head", head, "--base-ref", "release/v0.2.0", "--output", out}, hostGit(dir), envOf(nil), &w))
		got, err := os.ReadFile(out) //nolint:gosec // t.TempDir の下
		require.NoError(t, err)
		assert.Equal(t, "run=[\"always\",\"new\"]\n", string(got))
	})

	// 分岐の時の base の宣言で判定すると、merge commit の workflow が呼ぶ検査 new を知らずに needs の余分として落ちる。
	t.Run("judge は分岐の後に base が足した検査の job を求め、success なら合格する", func(t *testing.T) {
		t.Parallel()
		dir, oldBase, merge, head := mergeRepo(t)
		needs := `{"changes": {"result": "success", "outputs": {"run": "[\"always\",\"new\"]"}}, "call-always": {"result": "success"}, "call-go": {"result": "skipped"}, "call-new": {"result": "success"}}`
		var w bytes.Buffer
		require.NoError(t, run([]string{"judge", "--merge", merge, "--head", head, "--base-ref", "release/v0.2.0"}, hostGit(dir), envOf(map[string]string{"NEEDS": needs}), &w))
		err := run([]string{"judge", "--decl-rev", oldBase, "--base", oldBase, "--head", head, "--base-ref", "release/v0.2.0"}, hostGit(dir), envOf(map[string]string{"NEEDS": needs}), &bytes.Buffer{})
		require.ErrorIs(t, err, errNeeds)
	})

	// base が足した検査を Pull Request が外したと読むと、その検査が skipped のまま合格する。
	t.Run("judge は分岐の後に base が足した検査が skipped なら不合格にする", func(t *testing.T) {
		t.Parallel()
		dir, _, merge, head := mergeRepo(t)
		needs := `{"changes": {"result": "success", "outputs": {"run": "[\"always\",\"new\"]"}}, "call-always": {"result": "success"}, "call-go": {"result": "skipped"}, "call-new": {"result": "skipped"}}`
		var w bytes.Buffer
		err := run([]string{"judge", "--merge", merge, "--head", head, "--base-ref", "release/v0.2.0"}, hostGit(dir), envOf(map[string]string{"NEEDS": needs}), &w)
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, w.String(), "| new | はい | はい | skipped | ❌ |")
		assert.Contains(t, w.String(), "| changes | はい | はい | success | ✅ |")
	})

	t.Run("judge は第2の親が head と違えば errMerge", func(t *testing.T) {
		t.Parallel()
		dir, oldBase, merge, _ := mergeRepo(t)
		var w bytes.Buffer
		err := run([]string{"judge", "--merge", merge, "--head", oldBase, "--base-ref", "release/v0.2.0"}, hostGit(dir), envOf(map[string]string{"NEEDS": `{"changes": {"result": "success"}}`}), &w)
		require.ErrorIs(t, err, errMerge)
	})

	for name, args := range map[string][]string{
		"--merge と --base を一緒に渡す":     {"changes", "--merge", "m", "--base", "b", "--head", "h", "--base-ref", "release/v0.2.0", "--output", "o"},
		"--merge と --decl-rev を一緒に渡す": {"judge", "--merge", "m", "--decl-rev", "b", "--head", "h", "--base-ref", "release/v0.2.0"},
		"line に --merge を渡す":          {"line", "--merge", "m", "--event", "push", "--ref", "refs/heads/release/v0.2.0"},
		"needs に --merge を渡す":         {"needs", "--merge", "m"},
	} {
		t.Run(name+"なら使い方の誤り", func(t *testing.T) {
			t.Parallel()
			err := run(args, gitReader{}, envOf(map[string]string{"NEEDS": `{"a": {"result": "success"}}`}), &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage)
		})
	}
}

func Test_run_mergeBaseDecl(t *testing.T) {
	t.Parallel()
	prArgs := []string{"changes", "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0", "--output", "out"}
	errBoom := xerrors.New("boom")

	// merge-base の宣言を読めないまま空の宣言で判定すると、base の検査がすべて「分岐の後に足した」になり、外した検査を求める。
	for name, c := range map[string]struct {
		mb    map[string]string
		mbErr error
		want  error
	}{
		"merge-base を取れない":     {nil, errBoom, errBoom},
		"merge-base に宣言が無い":    {map[string]string{}, nil, errGit},
		"merge-base の宣言が壊れている": {map[string]string{checksdecl.File: "{"}, nil, checksdecl.ErrDecl},
		"merge-base の宣言に検査が無い": {map[string]string{checksdecl.File: `{"checks": []}`}, nil, checksdecl.ErrNoChecks},
	} {
		t.Run(name+"なら誤りにする", func(t *testing.T) {
			t.Parallel()
			g := repoOf(repoDecl, map[string]string{"a.md": "x\n"})
			g.mb, g.mbErr = "mb", c.mbErr
			if c.mb != nil {
				g.trees["mb"] = c.mb
			}
			out := filepath.Join(t.TempDir(), "out")
			args := append(slices.Clone(prArgs[:len(prArgs)-1]), out)
			err := run(args, g.reader(), envOf(nil), &bytes.Buffer{})
			require.ErrorIs(t, err, c.want)
			assert.NoFileExists(t, out)
		})
	}
}
