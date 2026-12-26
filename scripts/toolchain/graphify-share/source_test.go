package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"scripts/lib/fakeexec"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeCommand struct {
	out   string
	err   error
	calls [][]string
}

func (f *fakeCommand) run(_ context.Context, args ...string) ([]byte, error) {
	f.calls = append(f.calls, args)
	if f.err != nil {
		return nil, f.err
	}

	return []byte(f.out), nil
}

func gitRepo(t *testing.T) string {
	t.Helper()

	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "feature/a"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // テストの固定値
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}

	return dir
}

var testRepo = repoRef{host: "github.com", owner: "o", name: "r"}

func Test_gitOutput(t *testing.T) {
	t.Parallel()

	t.Run("標準出力を返す", func(t *testing.T) {
		t.Parallel()

		dir := gitRepo(t)
		out, err := gitOutput(t.Context(), "-C", dir, "branch", "--show-current")
		require.NoError(t, err)
		assert.Equal(t, "feature/a\n", string(out))
	})

	t.Run("失敗は起動した引数を添えて返す", func(t *testing.T) {
		t.Parallel()

		_, err := gitOutput(t.Context(), "-C", t.TempDir(), "rev-parse", "--verify", "no-such-ref")
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr)
		assert.Contains(t, err.Error(), "git -C")
	})
}

// fakeGH は、PATH の先頭に置く偽の gh。引数をファイルへ書き、決めた出力と終了コードを返す。
func fakeGH(t *testing.T, stdout string, code int) string {
	t.Helper()

	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + argsFile + "'\nprintf '%s' '" + stdout + "'\nexit " + string(rune('0'+code)) + "\n"
	fakeexec.Write(t, filepath.Join(dir, "gh"), script, 0o700)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	return argsFile
}

func Test_ghOutput(t *testing.T) { //nolint:paralleltest // PATH を差し替える
	t.Run("引数をそのまま渡し、標準出力を返す", func(t *testing.T) {
		argsFile := fakeGH(t, `[]`, 0)
		out, err := ghOutput(t.Context(), "pr", "list", "--head", "feature/a")
		require.NoError(t, err)
		assert.Equal(t, "[]", string(out))

		got, err := os.ReadFile(argsFile) //nolint:gosec // テストの一時ファイル
		require.NoError(t, err)
		assert.Equal(t, "pr\nlist\n--head\nfeature/a\n", string(got))
	})

	t.Run("0 以外の終了はエラーにする", func(t *testing.T) {
		fakeGH(t, "", 1)
		_, err := ghOutput(t.Context(), "run", "list")
		var exitErr *exec.ExitError
		require.ErrorAs(t, err, &exitErr)
		assert.Equal(t, 1, exitErr.ExitCode())
		assert.Contains(t, err.Error(), "gh run list")
	})
}

func Test_github_currentBranch(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		out  string
		want string
	}{
		"ブランチ名の前後の空白を落とす":     {out: "feature/a\n", want: "feature/a"},
		"detached HEAD は空文字列": {out: "\n", want: ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			git := &fakeCommand{out: tc.out}
			got, err := github{git: git.run}.currentBranch(t.Context())
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, [][]string{{"branch", "--show-current"}}, git.calls)
		})
	}

	t.Run("git の失敗を返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("boom")
		_, err := github{git: (&fakeCommand{err: boom}).run}.currentBranch(t.Context())
		require.ErrorIs(t, err, boom)
	})
}

func Test_github_prBases(t *testing.T) {
	t.Parallel()

	t.Run("fork からの PR を除いた base を返し、head を最後の引数に置く", func(t *testing.T) {
		t.Parallel()

		gh := &fakeCommand{out: `[{"baseRefName":"release/v1.0.0","isCrossRepository":false},{"baseRefName":"production","isCrossRepository":true}]`}
		got, err := github{gh: gh.run, repo: testRepo}.prBases(t.Context(), "feature/a")
		require.NoError(t, err)
		assert.Equal(t, []string{"release/v1.0.0"}, got)
		assert.Equal(t, [][]string{{"pr", "list", "-R", "github.com/o/r", "--state", "open", "--limit", "100",
			"--json", "baseRefName,isCrossRepository", "--head", "feature/a"}}, gh.calls)
	})

	t.Run("上限より1件少なければ読み切れたものとして返す", func(t *testing.T) {
		t.Parallel()

		body := "[" + strings.Repeat(`{"baseRefName":"feature/x","isCrossRepository":true},`, prLimit-2) +
			`{"baseRefName":"release/v1.0.0","isCrossRepository":false}]`

		got, err := github{gh: (&fakeCommand{out: body}).run}.prBases(t.Context(), "feature/a")
		require.NoError(t, err)
		assert.Equal(t, []string{"release/v1.0.0"}, got)
	})

	malformed := map[string]string{
		"一覧が null":      `null`,
		"base の名前が欠ける":  `[{"isCrossRepository":false}]`,
		"base の名前が空":    `[{"baseRefName":"","isCrossRepository":false}]`,
		"リポジトリの同一性が欠ける": `[{"baseRefName":"release/v1.0.0"}]`,
	}
	for name, out := range malformed {
		t.Run(name+"なら読めない応答として落とし、追跡先へ進ませない", func(t *testing.T) {
			t.Parallel()

			_, err := github{gh: (&fakeCommand{out: out}).run}.prBases(t.Context(), "feature/a")
			require.ErrorIs(t, err, errBadResponse)
		})
	}

	t.Run("PR が無ければ空", func(t *testing.T) {
		t.Parallel()

		got, err := github{gh: (&fakeCommand{out: `[]`}).run}.prBases(t.Context(), "feature/a")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("上限ちょうどの件数は読み切れたか分からないので落とす", func(t *testing.T) {
		t.Parallel()

		body := "[" + strings.Repeat(`{"baseRefName":"feature/x","isCrossRepository":true},`, prLimit-1) +
			`{"baseRefName":"feature/x","isCrossRepository":true}]`

		_, err := github{gh: (&fakeCommand{out: body}).run}.prBases(t.Context(), "feature/a")
		require.ErrorIs(t, err, errTooManyPRs)
	})

	t.Run("読めない応答は PR が無いことにしない", func(t *testing.T) {
		t.Parallel()

		_, err := github{gh: (&fakeCommand{out: `not json`}).run}.prBases(t.Context(), "feature/a")
		require.ErrorIs(t, err, errBadResponse)
	})

	t.Run("gh の失敗を返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("boom")
		_, err := github{gh: (&fakeCommand{err: boom}).run}.prBases(t.Context(), "feature/a")
		require.ErrorIs(t, err, boom)
	})
}

func Test_repoRef_String(t *testing.T) {
	t.Parallel()

	t.Run("host があれば HOST/OWNER/REPO", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "github.com/o/r", testRepo.String())
	})

	t.Run("host が無ければ OWNER/REPO", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "o/r", repoRef{owner: "o", name: "r"}.String())
	})
}

func Test_repoRef_apiArgs(t *testing.T) {
	t.Parallel()

	t.Run("host があれば --hostname を付ける", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"api", "--hostname", "github.com"}, testRepo.apiArgs())
	})

	t.Run("host が無ければ gh の既定の host", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"api"}, repoRef{owner: "o", name: "r"}.apiArgs())
	})
}

func Test_parseRemote(t *testing.T) {
	t.Parallel()

	ok := map[string]repoRef{
		"https://github.com/o/r.git":           testRepo,
		"https://github.com/o/r\n":             testRepo,
		"https://github.com/o/r.git/":          testRepo,
		"https://token@github.com/o/r":         testRepo,
		"https://ghe.example.com:8443/o/r":     {host: "ghe.example.com", owner: "o", name: "r"},
		"git@github.com:o/r.git":               testRepo,
		"github.com:o/r.git":                   testRepo,
		"ssh://git@github.com/o/r.git":         testRepo,
		"ssh://git@ssh.github.com:443/o/r.git": testRepo,
		"git@github-work:o/r.git":              {owner: "o", name: "r"},
		"ssh://git@ghe-alias:2222/o/r":         {owner: "o", name: "r"},
		"http://ghe.example.com/o/r":           {host: "ghe.example.com", owner: "o", name: "r"},
	}
	for url, want := range ok {
		t.Run("受け付ける形 "+url, func(t *testing.T) {
			t.Parallel()

			got, err := parseRemote(url)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}

	for _, url := range []string{"", "/srv/git/r.git", "https://github.com/o", "https:///o/r.git", "https://userinfo-marker@github.com/o/r/extra", "file:///tmp/o/r", "git@github.com:/r", "./a:o/r"} {
		t.Run(url+" は読めず、URL をエラーに出さない", func(t *testing.T) {
			t.Parallel()

			_, err := parseRemote(url)
			require.ErrorIs(t, err, errOrigin)
			assert.NotContains(t, err.Error(), "userinfo-marker")
		})
	}
}

func Test_github_originRepo(t *testing.T) {
	t.Parallel()

	t.Run("origin の URL から照会先を決める", func(t *testing.T) {
		t.Parallel()

		git := &fakeCommand{out: "git@github.com:o/r.git\n"}
		got, err := github{git: git.run}.originRepo(t.Context())
		require.NoError(t, err)
		assert.Equal(t, testRepo, got)
		assert.Equal(t, [][]string{{"remote", "get-url", "origin"}}, git.calls)
	})

	t.Run("git の失敗を返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("boom")
		_, err := github{git: (&fakeCommand{err: boom}).run}.originRepo(t.Context())
		require.ErrorIs(t, err, boom)
	})
}

func Test_github_upstream(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		out  string
		want string
	}{
		"origin の追跡先の短い名前を返す": {out: "refs/heads/feature/a\trefs/remotes/origin/release/v1.0.0\n", want: "release/v1.0.0"},
		"origin 以外の追跡先は空":     {out: "refs/heads/feature/a\trefs/remotes/fork/release/v1.0.0\n", want: ""},
		"ローカルの追跡先は空":          {out: "refs/heads/feature/a\trefs/heads/release/v1.0.0\n", want: ""},
		"追跡先が無ければ空":           {out: "refs/heads/feature/a\t\n", want: ""},
		"ブランチが無ければ空":          {out: "", want: ""},
		"配下のブランチの追跡先は使わない":    {out: "refs/heads/feature/a/x\trefs/remotes/origin/production\n", want: ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			git := &fakeCommand{out: tc.out}
			got, err := github{git: git.run}.upstream(t.Context(), "feature/a")
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, [][]string{{"for-each-ref", "--format=%(refname)%09%(upstream)", "refs/heads/feature/a"}}, git.calls)
		})
	}

	t.Run("git の失敗を返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("boom")
		_, err := github{git: (&fakeCommand{err: boom}).run}.upstream(t.Context(), "feature/a")
		require.ErrorIs(t, err, boom)
	})
}

// eventGH は、gh run list の --event ごとの応答を返す偽の gh。
func eventGH(byEvent map[string]string, calls *[][]string) commandFunc {
	return func(_ context.Context, args ...string) ([]byte, error) {
		*calls = append(*calls, args)
		for i, a := range args {
			if a == "--event" {
				if out, ok := byEvent[args[i+1]]; ok {
					return []byte(out), nil
				}

				return []byte("[]"), nil
			}
		}

		return []byte("[]"), nil
	}
}

func runJSON(id int64, event string) string {
	return `{"databaseId":` + strconv.FormatInt(id, 10) + `,"attempt":1,"headSha":"` + shaA + `","event":"` + event + `","headBranch":"production"}`
}

func runList(event string, from, to int64) string {
	var items []string
	for id := from; id >= to; id-- {
		items = append(items, runJSON(id, event))
	}

	return "[" + strings.Join(items, ",") + "]"
}

func runIDs(runs []workflowRun) []int64 {
	ids := make([]int64, 0, len(runs))
	for _, r := range runs {
		ids = append(ids, r.ID)
	}

	return ids
}

func Test_artifactName(t *testing.T) {
	t.Parallel()

	t.Run("試行ごとに違う名前を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "graphify-1", artifactName(1))
		assert.Equal(t, "graphify-12", artifactName(12))
	})
}

func Test_byID(t *testing.T) {
	t.Parallel()

	t.Run("ID の小さい方を先にする", func(t *testing.T) {
		t.Parallel()
		assert.Negative(t, byID(workflowRun{ID: 1}, workflowRun{ID: 2}))
		assert.Zero(t, byID(workflowRun{ID: 2}, workflowRun{ID: 2}))
		assert.Positive(t, byID(workflowRun{ID: 2}, workflowRun{ID: 1}))
	})
}

func Test_github_publishedRuns(t *testing.T) {
	t.Parallel()

	list := func(t *testing.T, byEvent map[string]string) ([]workflowRun, bool) {
		t.Helper()

		var calls [][]string
		got, truncated, err := github{gh: eventGH(byEvent, &calls), repo: testRepo}.publishedRuns(t.Context(), "production")
		require.NoError(t, err)

		return got, truncated
	}

	t.Run("起動の種類ごとに照会し、種類をまたいで新しい順に返す", func(t *testing.T) {
		t.Parallel()

		got, truncated := list(t, map[string]string{
			"push":              `[` + runJSON(40, "push") + `,` + runJSON(43, "push") + `]`,
			"workflow_dispatch": `[` + runJSON(42, "workflow_dispatch") + `]`,
		})
		assert.False(t, truncated)
		assert.Equal(t, []int64{43, 42, 40}, runIDs(got))
	})

	t.Run("どちらにも実行が無ければ空", func(t *testing.T) {
		t.Parallel()

		got, truncated := list(t, nil)
		assert.False(t, truncated)
		assert.Empty(t, got)
	})

	t.Run("上限より1件少なければ、読み切れたものとして全部返す", func(t *testing.T) {
		t.Parallel()

		got, truncated := list(t, map[string]string{
			"push":              runList("push", 1000+runLimit-2, 1000),
			"workflow_dispatch": runList("workflow_dispatch", 5, 5),
		})
		assert.False(t, truncated)
		assert.Len(t, got, runLimit)
		assert.Equal(t, int64(5), got[len(got)-1].ID)
	})

	t.Run("上限に達した種類の最も古い実行より古いものは返さない", func(t *testing.T) {
		t.Parallel()

		got, truncated := list(t, map[string]string{
			"push":              runList("push", 1000+runLimit-1, 1000),
			"workflow_dispatch": `[` + runJSON(2000, "workflow_dispatch") + `,` + runJSON(999, "workflow_dispatch") + `]`,
		})
		assert.True(t, truncated)
		assert.Len(t, got, runLimit+1)
		assert.Equal(t, int64(2000), got[0].ID)
		assert.Equal(t, int64(1000), got[len(got)-1].ID)
	})

	t.Run("手動の起動だけが上限に達しても、打ち切りとする", func(t *testing.T) {
		t.Parallel()

		got, truncated := list(t, map[string]string{
			"push":              `[` + runJSON(2000, "push") + `,` + runJSON(999, "push") + `]`,
			"workflow_dispatch": runList("workflow_dispatch", 1000+runLimit-1, 1000),
		})
		assert.True(t, truncated)
		assert.Equal(t, int64(1000), got[len(got)-1].ID)
	})

	for name, oldest := range map[string]struct{ push, dispatch int64 }{
		"push の方が新しい": {push: 5000, dispatch: 1000},
		"手動の起動の方が新しい": {push: 1000, dispatch: 5000},
	} {
		t.Run("両方の種類が上限に達し、読めた最も古い実行は"+name+"なら、新しい方より古いものは返さない", func(t *testing.T) {
			t.Parallel()

			got, truncated := list(t, map[string]string{
				"push":              runList("push", oldest.push+runLimit-1, oldest.push),
				"workflow_dispatch": runList("workflow_dispatch", oldest.dispatch+runLimit-1, oldest.dispatch),
			})
			assert.True(t, truncated)
			assert.Len(t, got, runLimit)
			assert.Equal(t, int64(5000), got[len(got)-1].ID)
		})
	}

	t.Run("応答の並びに依らず、最も古い実行で切る", func(t *testing.T) {
		t.Parallel()

		items := []string{runJSON(1000, "push")}
		for id := int64(1000 + runLimit - 1); id > 1000; id-- {
			items = append(items, runJSON(id, "push"))
		}

		got, truncated := list(t, map[string]string{
			"push":              "[" + strings.Join(items, ",") + "]",
			"workflow_dispatch": `[` + runJSON(999, "workflow_dispatch") + `]`,
		})
		assert.True(t, truncated)
		assert.Len(t, got, runLimit)
		assert.Equal(t, int64(1000), got[len(got)-1].ID)
	})

	t.Run("片方の種類の失敗を返す", func(t *testing.T) {
		t.Parallel()

		var calls [][]string
		_, _, err := github{gh: eventGH(map[string]string{"workflow_dispatch": `{`}, &calls), repo: testRepo}.publishedRuns(t.Context(), "production")
		require.ErrorIs(t, err, errBadResponse)
	})
}

func Test_github_runsBy(t *testing.T) {
	t.Parallel()

	t.Run("成功した実行を、起動の種類とブランチと上限を付けて照会する", func(t *testing.T) {
		t.Parallel()

		gh := &fakeCommand{out: `[` + runJSON(42, "push") + `]`}
		got, err := github{gh: gh.run, repo: testRepo}.runsBy(t.Context(), "production", "push")
		require.NoError(t, err)
		assert.Equal(t, []workflowRun{{ID: 42, Attempt: 1, HeadSHA: shaA, Event: "push", HeadBranch: "production"}}, got)
		assert.Equal(t, [][]string{{"run", "list", "-R", "github.com/o/r", "--workflow", workflowFile, "--status", "success",
			"--event", "push", "--limit", "100", "--json", "databaseId,attempt,headSha,event,headBranch", "--branch", "production"}}, gh.calls)
	})

	bad := map[string]string{
		"読めない応答":             `{`,
		"null":               `null`,
		"実行 ID が欠ける":         `[{"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"production"}]`,
		"試行が欠ける":             `[{"databaseId":42,"headSha":"` + shaA + `","event":"push","headBranch":"production"}]`,
		"commit が欠ける":        `[{"databaseId":42,"attempt":1,"event":"push","headBranch":"production"}]`,
		"commit が短い":         `[{"databaseId":42,"attempt":1,"headSha":"abc","event":"push","headBranch":"production"}]`,
		"commit が40桁の16進でない": `[{"databaseId":42,"attempt":1,"headSha":"` + strings.Repeat("g", 40) + `","event":"push","headBranch":"production"}]`,
		"実行 ID が負":           `[{"databaseId":-1,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"production"}]`,
		"試行が負":               `[{"databaseId":42,"attempt":-1,"headSha":"` + shaA + `","event":"push","headBranch":"production"}]`,
		"照会と違う起動の種類":         `[` + runJSON(42, "pull_request") + `]`,
		"照会と違うブランチ":          `[{"databaseId":42,"attempt":1,"headSha":"` + shaA + `","event":"push","headBranch":"production-old"}]`,
		"2件目だけが壊れている":        `[` + runJSON(42, "push") + `,{}]`,
	}
	for name, out := range bad {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()

			_, err := github{gh: (&fakeCommand{out: out}).run, repo: testRepo}.runsBy(t.Context(), "production", "push")
			require.ErrorIs(t, err, errBadResponse)
		})
	}

	t.Run("gh の失敗を返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("boom")
		_, err := github{gh: (&fakeCommand{err: boom}).run, repo: testRepo}.runsBy(t.Context(), "production", "push")
		require.ErrorIs(t, err, boom)
	})
}

func Test_github_newestShared(t *testing.T) {
	t.Parallel()

	const none = `{"total_count":0,"artifacts":[]}`

	// scripted は、push の実行の一覧 runs と、実行ごとの artifact の一覧を返す偽の gh。照会した実行の path を seen へ足す。
	scripted := func(runs string, byRun map[string]string, seen *[]string) commandFunc {
		return func(_ context.Context, args ...string) ([]byte, error) {
			if args[0] == "run" {
				if slices.Contains(args, "push") {
					return []byte(runs), nil
				}

				return []byte("[]"), nil
			}

			path := args[len(args)-1]
			*seen = append(*seen, path)

			if out, ok := byRun[path]; ok {
				return []byte(out), nil
			}

			return []byte(none), nil
		}
	}
	art := func(id, name, expired string) string {
		return `{"total_count":1,"artifacts":[{"id":` + id + `,"name":"` + name + `","expired":` + expired + `}]}`
	}

	t.Run("最新の実行に artifact が在れば、前の実行を照会しない", func(t *testing.T) {
		t.Parallel()

		var seen []string
		gh := scripted(runList("push", 43, 42), map[string]string{artifactsPath(43): art("7", "graphify-1", "false")}, &seen)
		r, id, skipped, err := github{gh: gh, repo: testRepo}.newestShared(t.Context(), "production")
		require.NoError(t, err)
		assert.Equal(t, int64(43), r.ID)
		assert.Equal(t, int64(7), id)
		assert.Empty(t, skipped)
		assert.Equal(t, []string{artifactsPath(43)}, seen)
	})

	t.Run("失効・欠け・試行の無い名前を飛ばし、飛ばした実行を新しい順に返す", func(t *testing.T) {
		t.Parallel()

		var seen []string
		gh := scripted(runList("push", 45, 42), map[string]string{
			artifactsPath(45): art("9", "graphify-1", "true"),
			artifactsPath(43): art("8", "graphify", "false"),
			artifactsPath(42): art("7", "graphify-1", "false"),
		}, &seen)
		r, id, skipped, err := github{gh: gh, repo: testRepo}.newestShared(t.Context(), "production")
		require.NoError(t, err)
		assert.Equal(t, int64(42), r.ID)
		assert.Equal(t, int64(7), id)
		assert.Equal(t, []int64{45, 44, 43}, runIDs(skipped))
	})

	t.Run("artifact を一意に決められない実行は飛ばさずに落とす", func(t *testing.T) {
		t.Parallel()

		var seen []string
		two := `{"total_count":2,"artifacts":[{"id":7,"name":"graphify-1","expired":false},{"id":9,"name":"graphify-1","expired":false}]}`
		gh := scripted(runList("push", 43, 42), map[string]string{artifactsPath(43): two, artifactsPath(42): art("5", "graphify-1", "false")}, &seen)
		_, _, _, err := github{gh: gh, repo: testRepo}.newestShared(t.Context(), "production")
		require.ErrorIs(t, err, errAmbiguousArt)
		assert.Equal(t, []string{artifactsPath(43)}, seen)
	})

	t.Run("最新の実行の artifact に名前が無ければ、前の実行へ遡らずに落とす", func(t *testing.T) {
		t.Parallel()

		var seen []string
		gh := scripted(runList("push", 43, 42), map[string]string{
			artifactsPath(43): `{"total_count":1,"artifacts":[{"id":8,"expired":false}]}`,
			artifactsPath(42): art("7", "graphify-1", "false"),
		}, &seen)
		_, _, _, err := github{gh: gh, repo: testRepo}.newestShared(t.Context(), "production")
		require.ErrorIs(t, err, errBadResponse)
		assert.Equal(t, []string{artifactsPath(43)}, seen)
	})

	t.Run("上限に達していても、読めた実行に artifact が在れば返す", func(t *testing.T) {
		t.Parallel()

		var seen []string
		gh := scripted(runList("push", 1000+runLimit-1, 1000), map[string]string{artifactsPath(1000): art("7", "graphify-1", "false")}, &seen)
		r, id, skipped, err := github{gh: gh, repo: testRepo}.newestShared(t.Context(), "production")
		require.NoError(t, err)
		assert.Equal(t, int64(1000), r.ID)
		assert.Equal(t, int64(7), id)
		assert.Len(t, skipped, runLimit-1)
	})

	t.Run("読み切った実行のどれにも無ければ、ブランチと件数を出して落とす", func(t *testing.T) {
		t.Parallel()

		var seen []string
		_, _, _, err := github{gh: scripted(runList("push", 43, 42), nil, &seen), repo: testRepo}.newestShared(t.Context(), "production")
		require.ErrorIs(t, err, errNoRun)
		assert.Contains(t, err.Error(), "production の成功した実行 2 件")
	})

	t.Run("上限まで読んでも無ければ、無いとは言わずに落とす", func(t *testing.T) {
		t.Parallel()

		var seen []string
		_, _, _, err := github{gh: scripted(runList("push", 1000+runLimit-1, 1000), nil, &seen), repo: testRepo}.newestShared(t.Context(), "production")
		require.ErrorIs(t, err, errRunLimit)
		require.NotErrorIs(t, err, errNoRun)
	})
}

var run42 = workflowRun{ID: 42, Attempt: 2}

func Test_github_artifactID(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		out    string
		want   int64
		wantOK bool
	}{
		"名前の合う失効していない artifact を返す": {
			out:  `{"total_count":2,"artifacts":[{"id":1,"name":"other","expired":false},{"id":7,"name":"graphify-2","expired":false}]}`,
			want: 7, wantOK: true,
		},
		"頁をまたいでも読み切って返す": {
			out:  `{"total_count":2,"artifacts":[{"id":1,"name":"other","expired":false}]}` + "\n" + `{"total_count":2,"artifacts":[{"id":7,"name":"graphify-2","expired":false}]}`,
			want: 7, wantOK: true,
		},
		"失効したものは数えない": {out: `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-2","expired":true}]}`},
		"失効した同名があっても、失効していないものが1つなら返す": {
			out:  `{"total_count":2,"artifacts":[{"id":5,"name":"graphify-2","expired":true},{"id":7,"name":"graphify-2","expired":false}]}`,
			want: 7, wantOK: true,
		},
		"ほかの試行の artifact は数えない": {
			out: `{"total_count":2,"artifacts":[{"id":5,"name":"graphify-1","expired":false},{"id":6,"name":"graphify-22","expired":false}]}`,
		},
		"無ければ ok は false": {out: `{"total_count":0,"artifacts":[]}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			gh := &fakeCommand{out: tc.out}
			got, ok, err := github{gh: gh.run, repo: testRepo}.artifactID(t.Context(), run42)
			require.NoError(t, err)
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, [][]string{{"api", "--hostname", "github.com", "--paginate", "repos/o/r/actions/runs/42/artifacts?per_page=100"}}, gh.calls)
		})
	}

	t.Run("失効していない同名の artifact が頁ごとに1つずつあっても落とす", func(t *testing.T) {
		t.Parallel()

		out := `{"total_count":2,"artifacts":[{"id":7,"name":"graphify-2","expired":false}]}` + "\n" + `{"total_count":2,"artifacts":[{"id":9,"name":"graphify-2","expired":false}]}`
		_, _, err := github{gh: (&fakeCommand{out: out}).run, repo: testRepo}.artifactID(t.Context(), run42)
		require.ErrorIs(t, err, errAmbiguousArt)
	})

	t.Run("失効していない同名の artifact が2つ以上なら、1つを選ばずに落とす", func(t *testing.T) {
		t.Parallel()

		out := `{"total_count":2,"artifacts":[{"id":7,"name":"graphify-2","expired":false},{"id":9,"name":"graphify-2","expired":false}]}`
		_, _, err := github{gh: (&fakeCommand{out: out}).run, repo: testRepo}.artifactID(t.Context(), run42)
		require.ErrorIs(t, err, errAmbiguousArt)
	})

	bad := map[string]string{
		"読めない応答":                   `[`,
		"空の応答":                     ``,
		"total_count が欠ける":         `{"artifacts":[]}`,
		"artifacts が欠ける":           `{"total_count":0}`,
		"1頁目だけで total_count に足りない": `{"total_count":120,"artifacts":[{"id":7,"name":"other","expired":false}]}`,
		"頁の間で総数が減り、読んだ件数が後の総数と合う": `{"total_count":3,"artifacts":[{"id":1,"name":"other","expired":false}]}` + "\n" + `{"total_count":2,"artifacts":[{"id":7,"name":"graphify-2","expired":false}]}`,
		"総数より多く読む":                    `{"total_count":1,"artifacts":[{"id":1,"name":"other","expired":false},{"id":7,"name":"graphify-2","expired":false}]}`,
		"別名の artifact の ID が頁をまたいで重複": `{"total_count":3,"artifacts":[{"id":1,"name":"other","expired":false},{"id":7,"name":"graphify-2","expired":false}]}` + "\n" + `{"total_count":3,"artifacts":[{"id":1,"name":"other","expired":false}]}`,
		"artifact の name が欠ける":        `{"total_count":1,"artifacts":[{"id":7,"expired":false}]}`,
		"artifact の name が null":      `{"total_count":1,"artifacts":[{"id":7,"name":null,"expired":false}]}`,
		"artifact の name が空":          `{"total_count":1,"artifacts":[{"id":7,"name":"","expired":false}]}`,
		"artifact の expired が欠ける":     `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-2"}]}`,
		"artifact の expired が null":   `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-2","expired":null}]}`,
		"負の ID の artifact がある":        `{"total_count":1,"artifacts":[{"id":-1,"name":"graphify-2","expired":false}]}`,
		"artifacts が null":            `{"total_count":0,"artifacts":null}`,
		"同じ artifact を2回読む":           `{"total_count":2,"artifacts":[{"id":7,"name":"graphify-2","expired":false}]}` + "\n" + `{"total_count":2,"artifacts":[{"id":7,"name":"graphify-2","expired":false}]}`,
		"正しい頁の後ろに余分な字句":               `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-2","expired":false}]}]`,
		"ID の無い artifact がある":         `{"total_count":2,"artifacts":[{"id":7,"name":"graphify-2","expired":false},{"name":"graphify-2","expired":false}]}`,
		"総数が負の頁の後に正しい頁":               `{"total_count":-1,"artifacts":[]}` + "\n" + `{"total_count":1,"artifacts":[{"id":7,"name":"graphify-2","expired":false}]}`,
	}
	for name, out := range bad {
		t.Run(name+"は「無い」と言わずに落とす", func(t *testing.T) {
			t.Parallel()

			_, _, err := github{gh: (&fakeCommand{out: out}).run, repo: testRepo}.artifactID(t.Context(), run42)
			require.ErrorIs(t, err, errBadResponse)
		})
	}

	t.Run("gh の失敗を返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("boom")
		_, _, err := github{gh: (&fakeCommand{err: boom}).run, repo: testRepo}.artifactID(t.Context(), run42)
		require.ErrorIs(t, err, boom)
	})
}

func Test_github_download(t *testing.T) {
	t.Parallel()

	t.Run("照会先と実行と artifact の名前と置き場を渡す", func(t *testing.T) {
		t.Parallel()

		gh := &fakeCommand{}
		require.NoError(t, github{gh: gh.run, repo: testRepo}.download(t.Context(), run42, "/tmp/x"))
		assert.Equal(t, [][]string{{"run", "download", "-R", "github.com/o/r", "42", "--name", "graphify-2", "--dir", "/tmp/x"}}, gh.calls)
	})

	t.Run("gh の失敗を返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("boom")
		require.ErrorIs(t, github{gh: (&fakeCommand{err: boom}).run, repo: testRepo}.download(t.Context(), run42, "/tmp/x"), boom)
	})
}
