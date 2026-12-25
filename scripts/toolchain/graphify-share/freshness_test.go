package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gitIn(dir string) commandFunc {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // テストが組む固定の引数

		return cmd.Output()
	}
}

func Test_github_freshness(t *testing.T) {
	t.Parallel()

	// history は、base の上に ahead、base の横に side の commit を持ち、base を HEAD とするリポジトリを作る。
	history := func(t *testing.T) (dir string, sha map[string]string) {
		t.Helper()

		dir = t.TempDir()
		git := func(args ...string) string {
			out, err := gitIn(dir)(t.Context(), append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
			require.NoError(t, err, args)

			return strings.TrimSpace(string(out))
		}
		commit := func(name string) string {
			git("commit", "-q", "--allow-empty", "-m", name)

			return git("rev-parse", "HEAD")
		}

		git("init", "-q", "-b", "work")
		sha = map[string]string{"root": commit("root"), "base": commit("base")}
		git("switch", "-q", "-c", "ahead")
		sha["ahead"] = commit("ahead")
		git("switch", "-q", "-c", "side", sha["root"])
		sha["side"] = commit("side")
		git("switch", "-q", "work")

		return dir, sha
	}

	for at, want := range map[string]freshness{"base": freshSame, "root": freshOld, "ahead": freshAhead, "side": freshDiverged} {
		t.Run("HEAD から見た "+at+" は"+string(want), func(t *testing.T) {
			t.Parallel()

			dir, sha := history(t)
			assert.Equal(t, want, github{git: gitIn(dir)}.freshness(t.Context(), sha[at]))
		})
	}

	t.Run("手元の履歴に無い commit は不明", func(t *testing.T) {
		t.Parallel()

		dir, _ := history(t)
		assert.Equal(t, freshUnknown, github{git: gitIn(dir)}.freshness(t.Context(), shaA))
	})

	t.Run("手元の履歴に無い commit は、件数の照会へ渡さない", func(t *testing.T) {
		t.Parallel()

		dir, _ := history(t)

		var called []string

		git := func(ctx context.Context, args ...string) ([]byte, error) {
			called = append(called, args[0])

			return gitIn(dir)(ctx, args...)
		}
		assert.Equal(t, freshUnknown, github{git: git}.freshness(t.Context(), shaA))
		assert.Equal(t, []string{"rev-parse"}, called)
	})

	t.Run("commit の無いリポジトリでは不明", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		_, err := gitIn(dir)(t.Context(), "init", "-q")
		require.NoError(t, err)
		assert.Equal(t, freshUnknown, github{git: gitIn(dir)}.freshness(t.Context(), shaA))
	})

	t.Run("浅い履歴で祖先の関係が切れていれば、分岐と言わずに不明とする", func(t *testing.T) {
		t.Parallel()

		dir, sha := history(t)
		shallow := filepath.Join(t.TempDir(), "shallow")
		_, err := gitIn(dir)(t.Context(), "clone", "-q", "--depth", "1", "--no-single-branch", "file://"+dir, shallow)
		require.NoError(t, err)
		require.FileExists(t, filepath.Join(shallow, ".git", "shallow"))
		assert.Equal(t, freshUnknown, github{git: gitIn(shallow)}.freshness(t.Context(), sha["ahead"]), "実際は先行")
		assert.Equal(t, freshSame, github{git: gitIn(shallow)}.freshness(t.Context(), sha["base"]))
	})

	boom := errors.New("boom")

	for name, tc := range map[string]struct {
		count, shallow       string
		countErr, shallowErr error
		want                 freshness
	}{
		"件数の照会が落ちれば不明":    {countErr: boom, shallow: "false\n", want: freshUnknown},
		"件数を読めなければ不明":     {count: "x\n", shallow: "false\n", want: freshUnknown},
		"件数が片方だけなら不明":     {count: "1\n", shallow: "false\n", want: freshUnknown},
		"件数が空なら不明":        {shallow: "false\n", want: freshUnknown},
		"浅さの照会が落ちれば不明":    {count: "1\t1\n", shallowErr: boom, want: freshUnknown},
		"浅さを読めなければ不明":     {count: "1\t1\n", want: freshUnknown},
		"浅くないと答えたときだけ分岐":  {count: "1\t1\n", shallow: "false\n", want: freshDiverged},
		"浅い履歴でも祖先と分かれば古い": {count: "0\t1\n", shallow: "true\n", want: freshOld},
		"浅い履歴でも子孫と分かれば先行": {count: "1\t0\n", shallow: "true\n", want: freshAhead},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			git := func(_ context.Context, args ...string) ([]byte, error) {
				switch {
				case args[0] == "rev-list":
					return []byte(tc.count), tc.countErr
				case args[1] == "--is-shallow-repository":
					return []byte(tc.shallow), tc.shallowErr
				}

				return []byte(shaA + "\n"), nil
			}
			assert.Equal(t, tc.want, github{git: git}.freshness(t.Context(), shaA))
		})
	}
}

func Test_freshness_String(t *testing.T) {
	t.Parallel()

	for _, f := range []freshness{freshSame, freshOld, freshAhead, freshDiverged, freshUnknown} {
		t.Run(string(f)+" に、読み手がすることを添える", func(t *testing.T) {
			t.Parallel()
			require.NotEmpty(t, advice[f])
			assert.Equal(t, string(f)+"（"+advice[f]+"）", f.String())
		})
	}

	t.Run("案内する make の入口が在る", func(t *testing.T) {
		t.Parallel()

		mk, err := os.ReadFile(filepath.Join("..", "..", "..", ".makefiles", "python", "tools.mk"))
		require.NoError(t, err)
		assert.Contains(t, string(mk), "\ngraphify-update:\n")
		assert.Contains(t, freshAhead.String()+freshDiverged.String(), "make graphify-update")
	})
}
