package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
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

func Test_github_latestRun(t *testing.T) {
	t.Parallel()

	t.Run("起動の種類ごとに照会し、新しい方の実行を返す", func(t *testing.T) {
		t.Parallel()

		var calls [][]string
		gh := eventGH(map[string]string{
			"push":              `[{"databaseId":40,"attempt":1,"headSha":"old","event":"push","headBranch":"production"}]`,
			"workflow_dispatch": `[{"databaseId":42,"attempt":1,"headSha":"abc","event":"workflow_dispatch","headBranch":"production"}]`,
		}, &calls)
		got, ok, err := github{gh: gh, repo: testRepo}.latestRun(t.Context(), "production")
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, int64(42), got.ID)
		assert.Equal(t, "abc", got.HeadSHA)
		want := func(event string) []string {
			return []string{"run", "list", "-R", "github.com/o/r", "--workflow", workflowFile, "--status", "success",
				"--event", event, "--limit", "1", "--json", "databaseId,attempt,headSha,event,headBranch", "--branch", "production"}
		}
		assert.Equal(t, [][]string{want("push"), want("workflow_dispatch")}, calls)
	})

	t.Run("先に照会した種類の実行が新しければそれを返す", func(t *testing.T) {
		t.Parallel()

		var calls [][]string
		gh := eventGH(map[string]string{
			"push":              `[{"databaseId":42,"attempt":1,"headSha":"new","event":"push","headBranch":"production"}]`,
			"workflow_dispatch": `[{"databaseId":40,"attempt":1,"headSha":"old","event":"workflow_dispatch","headBranch":"production"}]`,
		}, &calls)
		got, ok, err := github{gh: gh, repo: testRepo}.latestRun(t.Context(), "production")
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "new", got.HeadSHA)
	})

	t.Run("片方の種類だけでも返す", func(t *testing.T) {
		t.Parallel()

		var calls [][]string
		gh := eventGH(map[string]string{"push": `[{"databaseId":40,"attempt":1,"headSha":"abc","event":"push","headBranch":"production"}]`}, &calls)
		got, ok, err := github{gh: gh, repo: testRepo}.latestRun(t.Context(), "production")
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, int64(40), got.ID)
	})

	t.Run("どちらにも実行が無ければ ok は false", func(t *testing.T) {
		t.Parallel()

		var calls [][]string
		_, ok, err := github{gh: eventGH(nil, &calls), repo: testRepo}.latestRun(t.Context(), "production")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	bad := map[string]string{
		"読めない応答":      `{`,
		"実行 ID が欠ける":  `[{"headSha":"abc","event":"push","headBranch":"production"}]`,
		"試行が欠ける":      `[{"databaseId":42,"headSha":"abc","event":"push","headBranch":"production"}]`,
		"commit が欠ける": `[{"databaseId":42,"attempt":1,"event":"push","headBranch":"production"}]`,
		"照会と違う起動の種類":  `[{"databaseId":42,"attempt":1,"headSha":"abc","event":"pull_request","headBranch":"production"}]`,
		"照会と違うブランチ":   `[{"databaseId":42,"attempt":1,"headSha":"abc","event":"push","headBranch":"production-old"}]`,
		"1件を求めた照会に2件": `[{"databaseId":42,"attempt":1,"headSha":"abc","event":"push","headBranch":"production"},{"databaseId":41,"attempt":1,"headSha":"x","event":"push","headBranch":"production"}]`,
	}
	for name, out := range bad {
		t.Run(name+"は落とす", func(t *testing.T) {
			t.Parallel()

			var calls [][]string
			_, _, err := github{gh: eventGH(map[string]string{"push": out}, &calls), repo: testRepo}.latestRun(t.Context(), "production")
			require.ErrorIs(t, err, errBadResponse)
		})
	}

	t.Run("gh の失敗を返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("boom")
		_, _, err := github{gh: (&fakeCommand{err: boom}).run, repo: testRepo}.latestRun(t.Context(), "production")
		require.ErrorIs(t, err, boom)
	})
}

func Test_github_artifactID(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		out    string
		want   int64
		wantOK bool
	}{
		"名前の合う失効していない artifact を返す": {
			out:  `{"total_count":2,"artifacts":[{"id":1,"name":"other","expired":false},{"id":7,"name":"graphify","expired":false}]}`,
			want: 7, wantOK: true,
		},
		"頁をまたいでも読み切って返す": {
			out:  `{"total_count":2,"artifacts":[{"id":1,"name":"other","expired":false}]}` + "\n" + `{"total_count":2,"artifacts":[{"id":7,"name":"graphify","expired":false}]}`,
			want: 7, wantOK: true,
		},
		"失効したものは数えない": {out: `{"total_count":1,"artifacts":[{"id":7,"name":"graphify","expired":true}]}`},
		"失効した同名があっても、失効していないものが1つなら返す": {
			out:  `{"total_count":2,"artifacts":[{"id":5,"name":"graphify","expired":true},{"id":7,"name":"graphify","expired":false}]}`,
			want: 7, wantOK: true,
		},
		"無ければ ok は false": {out: `{"total_count":0,"artifacts":[]}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			gh := &fakeCommand{out: tc.out}
			got, ok, err := github{gh: gh.run, repo: testRepo}.artifactID(t.Context(), 42)
			require.NoError(t, err)
			assert.Equal(t, tc.wantOK, ok)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, [][]string{{"api", "--hostname", "github.com", "--paginate", "repos/o/r/actions/runs/42/artifacts?per_page=100"}}, gh.calls)
		})
	}

	t.Run("失効していない同名の artifact が頁ごとに1つずつあっても落とす", func(t *testing.T) {
		t.Parallel()

		out := `{"total_count":2,"artifacts":[{"id":7,"name":"graphify","expired":false}]}` + "\n" + `{"total_count":2,"artifacts":[{"id":9,"name":"graphify","expired":false}]}`
		_, _, err := github{gh: (&fakeCommand{out: out}).run, repo: testRepo}.artifactID(t.Context(), 42)
		require.ErrorIs(t, err, errAmbiguousArt)
	})

	t.Run("失効していない同名の artifact が2つ以上なら、1つを選ばずに落とす", func(t *testing.T) {
		t.Parallel()

		out := `{"total_count":2,"artifacts":[{"id":7,"name":"graphify","expired":false},{"id":9,"name":"graphify","expired":false}]}`
		_, _, err := github{gh: (&fakeCommand{out: out}).run, repo: testRepo}.artifactID(t.Context(), 42)
		require.ErrorIs(t, err, errAmbiguousArt)
	})

	bad := map[string]string{
		"読めない応答":                   `[`,
		"空の応答":                     ``,
		"total_count が欠ける":         `{"artifacts":[]}`,
		"artifacts が欠ける":           `{"total_count":0}`,
		"1頁目だけで total_count に足りない": `{"total_count":120,"artifacts":[{"id":7,"name":"other","expired":false}]}`,
		"頁の間で総数が減り、読んだ件数が後の総数と合う": `{"total_count":3,"artifacts":[{"id":1,"name":"other","expired":false}]}` + "\n" + `{"total_count":2,"artifacts":[{"id":7,"name":"graphify","expired":false}]}`,
		"総数より多く読む":                    `{"total_count":1,"artifacts":[{"id":1,"name":"other","expired":false},{"id":7,"name":"graphify","expired":false}]}`,
		"別名の artifact の ID が頁をまたいで重複": `{"total_count":3,"artifacts":[{"id":1,"name":"other","expired":false},{"id":7,"name":"graphify","expired":false}]}` + "\n" + `{"total_count":3,"artifacts":[{"id":1,"name":"other","expired":false}]}`,
		"負の ID の artifact がある":        `{"total_count":1,"artifacts":[{"id":-1,"name":"graphify","expired":false}]}`,
		"artifacts が null":            `{"total_count":0,"artifacts":null}`,
		"同じ artifact を2回読む":           `{"total_count":2,"artifacts":[{"id":7,"name":"graphify","expired":false}]}` + "\n" + `{"total_count":2,"artifacts":[{"id":7,"name":"graphify","expired":false}]}`,
		"正しい頁の後ろに余分な字句":               `{"total_count":1,"artifacts":[{"id":7,"name":"graphify","expired":false}]}]`,
		"ID の無い artifact がある":         `{"total_count":2,"artifacts":[{"id":7,"name":"graphify","expired":false},{"name":"graphify","expired":false}]}`,
		"総数が負の頁の後に正しい頁":               `{"total_count":-1,"artifacts":[]}` + "\n" + `{"total_count":1,"artifacts":[{"id":7,"name":"graphify","expired":false}]}`,
	}
	for name, out := range bad {
		t.Run(name+"は「無い」と言わずに落とす", func(t *testing.T) {
			t.Parallel()

			_, _, err := github{gh: (&fakeCommand{out: out}).run, repo: testRepo}.artifactID(t.Context(), 42)
			require.ErrorIs(t, err, errBadResponse)
		})
	}

	t.Run("gh の失敗を返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("boom")
		_, _, err := github{gh: (&fakeCommand{err: boom}).run, repo: testRepo}.artifactID(t.Context(), 42)
		require.ErrorIs(t, err, boom)
	})
}

func Test_github_download(t *testing.T) {
	t.Parallel()

	t.Run("照会先と実行と artifact の名前と置き場を渡す", func(t *testing.T) {
		t.Parallel()

		gh := &fakeCommand{}
		require.NoError(t, github{gh: gh.run, repo: testRepo}.download(t.Context(), 42, "/tmp/x"))
		assert.Equal(t, [][]string{{"run", "download", "-R", "github.com/o/r", "42", "--name", artifactName, "--dir", "/tmp/x"}}, gh.calls)
	})

	t.Run("gh の失敗を返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("boom")
		require.ErrorIs(t, github{gh: (&fakeCommand{err: boom}).run, repo: testRepo}.download(t.Context(), 42, "/tmp/x"), boom)
	})
}
