package checktriggers

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
)

func TestGitHubPaths(t *testing.T) {
	t.Parallel()

	t.Run("末尾の /** は、その名前のファイルの分を足し、順を保って重複を除く", func(t *testing.T) {
		t.Parallel()
		got, err := GitHubPaths([]string{"a/**", "**/*.go", "a", "b/**/**", "**"})
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "a/**", "**/*.go", "b/**", "b", "b/**/**", "**"}, got)
	})

	t.Run("空の並びは空のまま返す", func(t *testing.T) {
		t.Parallel()
		got, err := GitHubPaths(nil)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	for _, p := range []string{"a?.go", "a+b", "[ab].go", "a]", "!a", "a//b", "", "a\nb", "a\u0085b", "a\rb", "a\x00b"} {
		t.Run("GitHub と意味の違う形か誤った形 "+p+" は拒む", func(t *testing.T) {
			t.Parallel()
			_, err := GitHubPaths([]string{p})
			require.ErrorIs(t, err, ErrPath)
		})
	}
}

// 例は、GitHub の文書の「Patterns to match file paths」の表から取る。
func TestMatchGitHub(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		pattern   string
		match, no []string
	}{
		{"*", []string{"README.md", "server.rb"}, []string{"docs/a.md"}},
		{"**", []string{"all/the/files.md", "a"}, nil},
		{"*.js", []string{"app.js", "index.js"}, []string{"js/index.js", "appxjs"}},
		{"docs/*", []string{"docs/README.md"}, []string{"docs/a/b.md", "docs"}},
		{"docs/**", []string{"docs/README.md", "docs/mona/octocat.txt"}, []string{"docs", "xdocs/a", "a/docs/b"}},
		{"docs/**/*.md", []string{"docs/README.md", "docs/mona/hello-world.md", "docs/a/markdown/file.md"}, []string{"docs/a.txt", "docsa.md"}},
		{"**/docs/**", []string{"docs/hello.md", "dir/docs/my-file.txt", "space/docs/plan/space.doc"}, []string{"mydocs/a"}},
		{"**/README.md", []string{"README.md", "js/README.md"}, []string{"xREADME.md"}},
		{"**/*src/**", []string{"a/src/app.js", "my-src/code/js/app.js"}, []string{"src2/a"}},
		{"**/migrate-*.sql", []string{"migrate-10909.sql", "db/migrate-v1.0.sql", "db/sept/migrate-v1.sql"}, []string{"db/xmigrate-1.sql"}},
	} {
		t.Run(tc.pattern, func(t *testing.T) {
			t.Parallel()
			for _, f := range tc.match {
				assert.True(t, MatchGitHub(tc.pattern, f), f)
			}
			for _, f := range tc.no {
				assert.False(t, MatchGitHub(tc.pattern, f), f)
			}
		})
	}
}

func Test_githubRegexp(t *testing.T) {
	t.Parallel()
	assert.Equal(t, `\A(?s:a\.b/(?:.*/)?[^/]*\.go)\z`, githubRegexp("a.b/**/*.go").String())
}

func TestMismatches(t *testing.T) {
	t.Parallel()

	t.Run("写した paths は、短い名前から作ったどのファイルでも宣言と同じ判定になる", func(t *testing.T) {
		t.Parallel()
		segs := []string{"a", "b", "ab", ".a", "a.b"}
		files := append([]string{}, segs...)
		for from := 0; from < len(files) && strings.Count(files[from], "/") < 3; from++ {
			for _, s := range segs {
				files = append(files, files[from]+"/"+s)
			}
		}
		for _, p := range []string{"**", "a", "*", "a/**", "**/a", "**/a/**", "**/a*/**", "a/**/b", "**/*.b", "a/*", "a*/**/b/**", "**/**", "a/**/**", "**/a/**/b"} {
			paths, err := GitHubPaths([]string{p})
			require.NoError(t, err)
			assert.Empty(t, Mismatches([]string{p}, paths, files), p)
			assert.True(t, checksdecl.MatchGlob(p, "a") || checksdecl.MatchGlob(p, "a/b") || checksdecl.MatchGlob(p, "a/a/b/a") || checksdecl.MatchGlob(p, "a.b"), "%s はどのファイルにも当たらず、比べたことにならない", p)
		}
	})

	t.Run("どちらの向きの食い違いも、そのファイルだけを返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a", "b"}, Mismatches([]string{"a/**"}, []string{"a/**", "b"}, []string{"a", "a/x", "b", "c"}))
	})
}
