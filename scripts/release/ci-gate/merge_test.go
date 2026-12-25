package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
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

	// pollMerge は、merge commit の木の always と new の run を、それぞれ always と newResult の結論で返す API で、
	// --merge を渡した poll を行う。
	pollMerge := func(t *testing.T, dir, merge, head, newResult string, w *bytes.Buffer) error {
		t.Helper()
		always := done(1, ".github/workflows/always.yaml", "success")
		added := done(2, ".github/workflows/new.yaml", newResult)
		always.HeadSHA, added.HeadSHA = head, head
		list, _ := listSeq(t, runsQuery{headSHA: head, event: "pull_request"}, runs(always, added))
		api, _ := fakeAPI(list)
		return runWith([]string{"poll", "--merge", merge, "--head", head, "--base-ref", prTarget}, hostGit(dir), prEnv(t, head), w, api, newFakeClock().clock())
	}

	// 分岐の時の base の宣言で判定すると、merge commit の workflow が呼ぶ検査 new を待たずに合格する。
	t.Run("poll は分岐の後に base が足した検査の run を待ち、success なら合格する", func(t *testing.T) {
		t.Parallel()
		dir, _, merge, head := mergeRepo(t)
		var w bytes.Buffer
		require.NoError(t, pollMerge(t, dir, merge, head, "success", &w))
		assert.Contains(t, w.String(), "| new | はい | はい | success（試行 1） | ✅ |")
	})

	// base が足した検査を Pull Request が外したと読むと、その検査が skipped のまま合格する。
	t.Run("poll は分岐の後に base が足した検査が skipped なら不合格にする", func(t *testing.T) {
		t.Parallel()
		dir, _, merge, head := mergeRepo(t)
		var w bytes.Buffer
		require.ErrorIs(t, pollMerge(t, dir, merge, head, "skipped", &w), errFailed)
		assert.Contains(t, w.String(), "| new | はい | はい | skipped（試行 1） | ❌ |")
		assert.Contains(t, w.String(), "| always | はい | はい | success（試行 1） | ✅ |")
	})

	t.Run("poll は第2の親が head と違えば問い合わせずに errMerge", func(t *testing.T) {
		t.Parallel()
		dir, oldBase, merge, _ := mergeRepo(t)
		list, n := listSeq(t, runsQuery{}, runs())
		api, _ := fakeAPI(list)
		err := runWith([]string{"poll", "--merge", merge, "--head", oldBase, "--base-ref", prTarget}, hostGit(dir), prEnv(t, oldBase), &bytes.Buffer{}, api, newFakeClock().clock())
		require.ErrorIs(t, err, errMerge)
		assert.Equal(t, 0, *n)
	})

	for name, args := range map[string][]string{
		"--merge と --base を一緒に渡す":     {"changes", "--merge", "m", "--base", "b", "--head", "h", "--base-ref", "release/v0.2.0", "--output", "o"},
		"--merge と --decl-rev を一緒に渡す": {"poll", "--merge", "m", "--decl-rev", "b", "--head", "h", "--base-ref", "release/v0.2.0"},
		"line-poll に --merge を渡す":     {"line-poll", "--merge", "m", "--event", "push", "--ref", "refs/heads/release/v0.2.0"},
		"needs に --merge を渡す":         {"needs", "--merge", "m"},
	} {
		t.Run(name+"なら使い方の誤り", func(t *testing.T) {
			t.Parallel()
			err := run(args, gitReader{}, envOf(map[string]string{"NEEDS": `{"a": {"result": "success"}}`}), &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage)
		})
	}
}

// Pull Request の側の宣言は、merge commit の木から読む。merge が2つの変更を合わせた宣言は、head にも base にも無い。
func Test_planPR_mergeTree(t *testing.T) {
	t.Parallel()
	always := `{"name": "always", "workflow": "always.yaml", "paths": [], "scope": "change", "required": true}`
	extra := func(name string) string {
		return `{"name": "` + name + `", "workflow": "` + name + `.yaml", "paths": [], "scope": "tree", "required": true}`
	}
	tree := func(checks ...string) map[string]string {
		return map[string]string{checksdecl.File: `{"checks": [` + strings.Join(checks, ",") + `]}`, branchdecl.File: branchesFixture}
	}
	g := fakeGit{trees: map[string]map[string]string{
		"base": tree(always, extra("from-base")), "head": tree(always, extra("from-head")), "m": tree(always, extra("from-base"), extra("from-head")),
	}, rng: "base...head", files: []string{"docs/a.md"}}
	d, b, err := readDecls(g.reader(), "base")
	require.NoError(t, err)

	p, err := planPR(options{merge: "m", base: "base", head: "head", baseRef: prTarget}, g.reader(), d, b)
	require.NoError(t, err)
	assert.Equal(t, []string{"always", "from-base", "from-head"}, p.should)
	assert.Empty(t, p.removed, "分岐の後に base が足した検査を、外したと読まない")

	g.trees["m"] = newDeployHead
	p, err = planPR(options{merge: "m", base: "base", head: "head", baseRef: prTarget}, fakeGit{trees: g.trees, rng: g.rng, files: []string{"env/qa/main.tf"}}.reader(), d, b)
	require.NoError(t, err)
	assert.Contains(t, p.should, "plan-qa", "分岐の宣言も merge の木から読む")

	delete(g.trees, "m")
	_, err = planPR(options{merge: "m", base: "base", head: "head", baseRef: prTarget}, g.reader(), d, b)
	require.ErrorIs(t, err, errGit)
}
