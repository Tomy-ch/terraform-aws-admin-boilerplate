package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 利用者と機械の git の設定（署名・hook・file の拒否）に、結果が左右されないようにする。
func gitIn(dir string) commandFunc {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // テストが組む固定の引数
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")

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

	t.Run("手元の履歴に無い commit は、git の誤りの文も出さずに不明とする", func(t *testing.T) {
		t.Parallel()

		dir, _ := history(t)

		var called []string

		git := func(ctx context.Context, args ...string) ([]byte, error) {
			called = append(called, strings.Join(args, " "))

			return gitIn(dir)(ctx, args...)
		}
		assert.Equal(t, freshUnknown, github{git: git}.freshness(t.Context(), shaA))
		assert.Equal(t, []string{"rev-parse --verify --quiet " + shaA + "^{commit}"}, called)
	})

	t.Run("HEAD がまだ commit を持たないブランチなら不明", func(t *testing.T) {
		t.Parallel()

		dir, sha := history(t)
		_, err := gitIn(dir)(t.Context(), "switch", "-q", "--orphan", "empty")
		require.NoError(t, err)
		assert.Equal(t, freshUnknown, github{git: gitIn(dir)}.freshness(t.Context(), sha["base"]))
	})

	t.Run("浅い履歴で祖先の関係が切れていれば、分岐と言わずに不明とする", func(t *testing.T) {
		t.Parallel()

		dir, sha := history(t)
		shallow := filepath.Join(t.TempDir(), "shallow")
		_, err := gitIn(dir)(t.Context(), "clone", "-q", "--depth", "1", "--no-single-branch", "file://"+dir, shallow)
		require.NoError(t, err)

		counts, err := gitIn(shallow)(t.Context(), "rev-list", "--left-right", "--count", sha["ahead"]+"...HEAD")
		require.NoError(t, err)
		require.Equal(t, "1\t1\n", string(counts), "両方の commit が在り、祖先の関係だけが切れている")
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
		"件数が負なら不明":        {count: "-1\t0\n", shallow: "false\n", want: freshUnknown},
		"件数の後ろに続きがあれば不明":  {count: "0\t0\nx\n", shallow: "false\n", want: freshUnknown},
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

	for f, want := range map[freshness]string{
		freshSame:     "一致（手元の HEAD と同じ commit。そのまま使える）",
		freshOld:      "古い（手元の HEAD より前の commit。差分に関わる所はコードを読む）",
		freshAhead:    "先行（手元の HEAD に無い変更を含む。ベースを取り込むか、make graphify-update で手元のグラフを作る）",
		freshDiverged: "分岐（手元の HEAD と両方に差がある。make graphify-update で手元のグラフを作る）",
		freshUnknown:  "不明（手元の履歴と比べられない。git fetch（浅い履歴なら git fetch --unshallow）してから取り直す）",
	} {
		t.Run(string(f)+" に、読み手がすることを添える", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, f.String())
		})
	}

	// 案内の文の入口の名前は、make の target の名前の写しである。
	t.Run("案内する make の入口が在る", func(t *testing.T) {
		t.Parallel()

		mk, err := os.ReadFile(filepath.Join("..", "..", "..", ".makefiles", "python", "tools.mk"))
		require.NoError(t, err)

		named := 0

		for f, text := range advice {
			for _, m := range regexp.MustCompile(`make ([a-z-]+)`).FindAllStringSubmatch(text, -1) {
				named++

				assert.Contains(t, string(mk), "\n"+m[1]+":", "%s の案内", string(f))
			}
		}

		assert.Equal(t, 2, named, "先行と分岐が入口を案内する")
	})
}
