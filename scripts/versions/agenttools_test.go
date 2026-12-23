package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/misetoml"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var testAgentTools = map[string]string{"aqua:rtk-ai/rtk": "rtk"}

const agentMise = "[tools]\n\"aqua:rtk-ai/rtk\" = \"1.3.0\"\n"

var testRoots = []string{".makefiles", ".github", "docker", ".lefthook.yaml"}

// agentTree は、探す経路を持つ木を作り、files を書いて root を返します。
func agentTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	base := map[string]string{
		miseFile:                    agentMise,
		".makefiles/a.mk":           "lint:\n\t@true\n",
		".github/workflows/ci.yaml": "on: push\n",
		"docker/tools/Dockerfile":   "FROM scratch\n",
		".lefthook.yaml":            "pre-commit: {}\n",
	}
	for k, v := range files {
		base[k] = v
	}
	for rel, body := range base {
		p := filepath.Join(root, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o700))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}

	return root
}

// walkLister は、root の下を辿って path の下のファイルを返す lister の代わり（git を使わない）。
func walkLister(root, path string) ([]string, error) {
	var out []string
	err := filepath.Walk(filepath.Join(root, path), func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}

		return nil
	})
	if os.IsNotExist(err) {
		return nil, nil
	}
	sort.Strings(out)

	return out, err
}

func entriesOf(t *testing.T, mise string) []misetoml.Entry {
	t.Helper()
	e, err := misetoml.Parse([]byte(mise))
	require.NoError(t, err)

	return e
}

func Test_checkAgentTools(t *testing.T) {
	t.Parallel()

	check := func(t *testing.T, root string, tools map[string]string, roots []string) (int, error) {
		t.Helper()

		return checkAgentTools(root, entriesOf(t, agentMise), tools, roots, walkLister)
	}

	t.Run("宣言されていて、どの経路にも現れなければ、照らしたファイルの数を返す", func(t *testing.T) {
		t.Parallel()
		n, err := check(t, agentTree(t, nil), testAgentTools, testRoots)
		require.NoError(t, err)
		assert.Equal(t, 4, n)
	})

	t.Run("表が空なら errNoAgentTool", func(t *testing.T) {
		t.Parallel()
		_, err := check(t, agentTree(t, nil), map[string]string{}, testRoots)
		require.ErrorIs(t, err, errNoAgentTool)
	})

	t.Run("表の道具が mise.toml に無ければ errAgentToolOrphan", func(t *testing.T) {
		t.Parallel()
		_, err := checkAgentTools(agentTree(t, nil), entriesOf(t, "[tools]\ngo = \"1.27.1\"\n"), testAgentTools, testRoots, walkLister)
		require.ErrorIs(t, err, errAgentToolOrphan)
	})

	t.Run("追跡されたファイルが1つも無い経路があれば、その経路を名指して errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		_, err := check(t, agentTree(t, nil), testAgentTools, []string{".makefiles", "no-such"})
		require.ErrorIs(t, err, errAgentScanEmpty)
		assert.Contains(t, err.Error(), "no-such")
	})

	t.Run("列挙が失敗すればそのエラーを返す", func(t *testing.T) {
		t.Parallel()
		boom := xerrors.New("列挙の失敗")
		_, err := checkAgentTools(agentTree(t, nil), entriesOf(t, agentMise), testAgentTools, testRoots,
			func(string, string) ([]string, error) { return nil, boom })
		require.ErrorIs(t, err, boom)
	})

	t.Run("列挙したファイルが読めなければ、件数を返さずにエラー", func(t *testing.T) {
		t.Parallel()
		_, err := checkAgentTools(agentTree(t, nil), entriesOf(t, agentMise), testAgentTools, []string{"x"},
			func(string, string) ([]string, error) { return []string{"x/gone"}, nil })
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("NUL を含むファイルは照らせないので errAgentScanBinary", func(t *testing.T) {
		t.Parallel()
		_, err := check(t, agentTree(t, map[string]string{"docker/tools/font.woff": "\x00\x01rtk\n"}), testAgentTools, testRoots)
		require.ErrorIs(t, err, errAgentScanBinary)
	})

	t.Run("探す経路の宣言が空なら errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		_, err := check(t, agentTree(t, nil), testAgentTools, nil)
		require.ErrorIs(t, err, errAgentScanEmpty)
	})

	t.Run("除外の後に照らすファイルが残らなければ errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, map[string]string{"docs/README.md": "x\n"})
		_, err := check(t, root, testAgentTools, []string{"docs"})
		require.ErrorIs(t, err, errAgentScanEmpty)
	})

	t.Run("追跡された symlink は指す先を読まずに errAgentScanLink", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, nil)
		outside := filepath.Join(t.TempDir(), "outside")
		require.NoError(t, os.WriteFile(outside, []byte("rtk\n"), 0o600))
		require.NoError(t, os.Symlink(outside, filepath.Join(root, "docker", "link")))
		_, err := check(t, root, testAgentTools, testRoots)
		require.ErrorIs(t, err, errAgentScanLink)
		require.NotErrorIs(t, err, errAgentToolUsed)
	})

	t.Run("本番の経路のどれに置いた rtk も拒む", func(t *testing.T) {
		t.Parallel()
		targets := map[string]string{
			"Makefile": "Makefile", ".makefiles": ".makefiles/a.mk", ".github": ".github/workflows/ci.yaml",
			"docker": "docker/tools/Dockerfile", "docker-compose.yaml": "docker-compose.yaml",
			".lefthook.yaml": ".lefthook.yaml", "scripts": "scripts/a/main.go",
		}
		for _, r := range agentScanRoots {
			t.Run(r, func(t *testing.T) {
				t.Parallel()
				target := targets[r]
				require.NotEmpty(t, target, "本番の経路 %s に置く先を決めていない", r)
				files := map[string]string{
					"Makefile":            "x:\n\t@true\n",
					"docker-compose.yaml": "services: {}\n",
					"scripts/a/main.go":   "package main\n",
				}
				files[target] = "x\nrtk ls\n"
				_, err := check(t, agentTree(t, files), testAgentTools, agentScanRoots)
				require.ErrorIs(t, err, errAgentToolUsed)
				assert.Contains(t, err.Error(), target+":2")
			})
		}
	})

	t.Run("Markdown と表そのものは照らさず、数えない", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, map[string]string{
			".github/release/v1.md":               "rtk を入れた\n",
			"scripts/versions/agenttools.go":      "\"rtk\"\n",
			"scripts/versions/agenttools_test.go": "rtk\n",
		})
		n, err := check(t, root, testAgentTools, append(append([]string{}, testRoots...), "scripts"))
		require.NoError(t, err)
		assert.Equal(t, 4, n)
	})

	t.Run("コマンドの名前が現れたら、ファイルと行を名指して errAgentToolUsed", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct {
			file, body, want string
		}{
			"make のレシピ":      {file: ".makefiles/b.mk", body: "x:\n\t@rtk git diff\n", want: ".makefiles/b.mk:2"},
			"make の - の接頭辞":  {file: ".makefiles/b.mk", body: "x:\n\t-rtk ls\n", want: ".makefiles/b.mk:2"},
			"make の + の接頭辞":  {file: ".makefiles/b.mk", body: "x:\n\t+rtk ls\n", want: ".makefiles/b.mk:2"},
			"make の @- の接頭辞": {file: ".makefiles/b.mk", body: "x:\n\t@-rtk ls\n", want: ".makefiles/b.mk:2"},
			"行頭":             {file: ".makefiles/b.mk", body: "a\nrtk ls\n", want: ".makefiles/b.mk:2"},
			"パスつき":           {file: ".lefthook.yaml", body: "pre-commit:\n  run: ./rtk ls\n", want: ".lefthook.yaml:2"},
			"引用":             {file: ".github/workflows/ci.yaml", body: "on: push\nrun: \"rtk\"\n", want: ".github/workflows/ci.yaml:2"},
			"カンマの前":          {file: "docker/tools/Dockerfile", body: "RUN x rtk, y\n", want: "docker/tools/Dockerfile:1"},
			"mise の版つきの名前":   {file: "docker/tools/Dockerfile", body: "RUN mise x rtk@1.3.0\n", want: "docker/tools/Dockerfile:1"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, err := check(t, agentTree(t, map[string]string{tc.file: tc.body}), testAgentTools, testRoots)
				require.ErrorIs(t, err, errAgentToolUsed)
				assert.Contains(t, err.Error(), tc.want)
			})
		}
	})

	t.Run("名前の一部の rtk は呼び出しではない", func(t *testing.T) {
		t.Parallel()
		for _, body := range []string{"artk:\n", "rtkx:\n", "x-rtk-y\n", "x-rtk\n", "rtk-y\n", "foo.rtk\n", "rtk.json\n", "RTK ?= x\n", "printf '%s' -rtk\n"} {
			t.Run(strings.TrimSpace(body), func(t *testing.T) {
				t.Parallel()
				_, err := check(t, agentTree(t, map[string]string{".makefiles/b.mk": body}), testAgentTools, testRoots)
				require.NoError(t, err)
			})
		}
	})

	t.Run("コマンドの名前を含まない鍵だけでも違反になる", func(t *testing.T) {
		t.Parallel()
		tools := map[string]string{"aqua:o/r": "zz"}
		root := agentTree(t, map[string]string{".makefiles/b.mk": "x:\n\tmise install aqua:o/r\n"})
		_, err := checkAgentTools(root, entriesOf(t, "[tools]\n\"aqua:o/r\" = \"1.0.0\"\n"), tools, testRoots, walkLister)
		require.ErrorIs(t, err, errAgentToolUsed)
		assert.Contains(t, err.Error(), ".makefiles/b.mk:2")
	})
}

func Test_commandPattern(t *testing.T) {
	t.Parallel()

	re := commandPattern("rtk")
	for _, tc := range []struct {
		in   string
		want bool
	}{
		{in: "rtk", want: true},
		{in: "\t@rtk x", want: true},
		{in: "x rtk", want: true},
		{in: "x-rtk"},
		{in: "x -rtk"},
		{in: "\t-rtk", want: true},
		{in: "rtk.json"},
	} {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, re.MatchString(tc.in))
		})
	}
}

func Test_grepFile(t *testing.T) {
	t.Parallel()

	re := []*regexp.Regexp{regexp.MustCompile(`b`)}
	t.Run("当たる行の番号を返す", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(p, []byte("a\nb\nab\n"), 0o600))
		got, err := grepFile(p, re)
		require.NoError(t, err)
		assert.Equal(t, []int{2, 3}, got)
	})

	t.Run("NUL を含むファイルは errAgentScanBinary", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(p, []byte("b\x00\n"), 0o600))
		_, err := grepFile(p, re)
		require.ErrorIs(t, err, errAgentScanBinary)
	})

	t.Run("読めなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := grepFile(filepath.Join(t.TempDir(), "無い"), re)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_gitLsFiles(t *testing.T) {
	t.Parallel()

	t.Run("追跡されたファイルだけを、指定の経路の下から返す", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, map[string]string{"docker/untracked.txt": "x\n"})
		git := func(args ...string) {
			cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
			cmd.Dir = root
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
		}
		git("init", "-q")
		git("add", "docker/tools/Dockerfile", ".makefiles/a.mk")

		got, err := gitLsFiles(root, "docker")
		require.NoError(t, err)
		assert.Equal(t, []string{"docker/tools/Dockerfile"}, got)

		none, err := gitLsFiles(root, ".github")
		require.NoError(t, err)
		assert.Empty(t, none, "追跡されていない経路は0件（呼び手が errAgentScanEmpty にする）")
	})

	t.Run("git のリポジトリでなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := gitLsFiles(t.TempDir(), "docker")
		require.Error(t, err)
	})
}

func Test_runAgentCheck(t *testing.T) {
	t.Parallel()

	t.Run("通れば道具と照らしたファイルの数を出す", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, runAgentCheck(agentTree(t, nil), &out, testAgentTools, testRoots, walkLister))
		assert.Contains(t, out.String(), "エージェント専用の道具 1 件")
		assert.Contains(t, out.String(), "ファイル 4 件")
	})

	t.Run("本番の表で、レシピの rtk を拒む", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, map[string]string{".makefiles/b.mk": "x:\n\trtk ls\n"})
		var out bytes.Buffer
		require.ErrorIs(t, runAgentCheck(root, &out, agentTools, testRoots, walkLister), errAgentToolUsed)
		assert.Empty(t, out.String())
	})

	t.Run("mise.toml を読めなければエラー", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, nil)
		require.NoError(t, os.Remove(filepath.Join(root, miseFile)))
		require.ErrorIs(t, runAgentCheck(root, &bytes.Buffer{}, testAgentTools, testRoots, walkLister), os.ErrNotExist)
	})
}
