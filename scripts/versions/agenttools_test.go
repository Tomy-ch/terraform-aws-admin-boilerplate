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

// walkIndex は、root の下を辿って path の下のファイルを index の項目として返す indexReader の代わり（git を使わない）。
// symlink は指す先を中身にして mode 120000 にする。
func walkIndex(root, path string) ([]indexFile, error) {
	var out []indexFile
	err := filepath.Walk(filepath.Join(root, path), func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		f := indexFile{path: filepath.ToSlash(rel), mode: modeFile}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			f.mode, f.body = modeSymlink, []byte(target)
		} else if f.body, err = os.ReadFile(p); err != nil {
			return err
		}
		out = append(out, f)

		return nil
	})
	if os.IsNotExist(err) {
		return nil, nil
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })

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

		return checkAgentTools(entriesOf(t, agentMise), tools, roots, walkIndex, root)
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

	t.Run("表の誤りと経路の誤りが重なれば、表の誤りを先に返す", func(t *testing.T) {
		t.Parallel()
		_, err := check(t, agentTree(t, nil), map[string]string{}, nil)
		require.ErrorIs(t, err, errNoAgentTool)
		require.NotErrorIs(t, err, errAgentScanEmpty)
	})

	t.Run("表の道具が mise.toml に無ければ errAgentToolOrphan", func(t *testing.T) {
		t.Parallel()
		_, err := checkAgentTools(entriesOf(t, "[tools]\ngo = \"1.27.1\"\n"), testAgentTools, testRoots, walkIndex, agentTree(t, nil))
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
		_, err := checkAgentTools(entriesOf(t, agentMise), testAgentTools, testRoots,
			func(string, string) ([]indexFile, error) { return nil, boom }, agentTree(t, nil))
		require.ErrorIs(t, err, boom)
	})

	for _, mode := range []string{modeGitlink, "040000", ""} {
		t.Run("通常のファイルでない index の項目（mode "+mode+"）は、照らさずに errAgentScanIndex", func(t *testing.T) {
			t.Parallel()
			read := func(string, string) ([]indexFile, error) {
				return []indexFile{{path: "x/sub", mode: mode, body: []byte("rtk\n")}}, nil
			}
			_, err := checkAgentTools(entriesOf(t, agentMise), testAgentTools, []string{"x"}, read, agentTree(t, nil))
			require.ErrorIs(t, err, errAgentScanIndex)
			require.NotErrorIs(t, err, errAgentToolUsed)
		})
	}

	t.Run("実行の mode（100755）のファイルも照らす", func(t *testing.T) {
		t.Parallel()
		read := func(string, string) ([]indexFile, error) {
			return []indexFile{{path: "x/run.sh", mode: modeExec, body: []byte("#!/bin/sh\nrtk ls\n")}}, nil
		}
		_, err := checkAgentTools(entriesOf(t, agentMise), testAgentTools, []string{"x"}, read, agentTree(t, nil))
		require.ErrorIs(t, err, errAgentToolUsed)
		assert.Contains(t, err.Error(), "x/run.sh:2")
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
		_, err := checkAgentTools(entriesOf(t, "[tools]\n\"aqua:o/r\" = \"1.0.0\"\n"), tools, testRoots, walkIndex, root)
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

func Test_grepBytes(t *testing.T) {
	t.Parallel()

	re := []*regexp.Regexp{regexp.MustCompile(`b`)}
	t.Run("当たる行の番号を返す", func(t *testing.T) {
		t.Parallel()
		got, err := grepBytes("f", []byte("a\nb\nab\n"), re)
		require.NoError(t, err)
		assert.Equal(t, []int{2, 3}, got)
	})

	t.Run("NUL を含む中身は、名前を添えて errAgentScanBinary", func(t *testing.T) {
		t.Parallel()
		_, err := grepBytes("f.bin", []byte("b\x00\n"), re)
		require.ErrorIs(t, err, errAgentScanBinary)
		assert.Contains(t, err.Error(), "f.bin")
	})

	t.Run("空の中身は0行", func(t *testing.T) {
		t.Parallel()
		got, err := grepBytes("f", nil, re)
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}

func gitRepo(t *testing.T, files map[string]string) (string, func(args ...string)) {
	t.Helper()
	root := agentTree(t, files)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	git("init", "-q")

	return root, git
}

func Test_gitIndexFiles(t *testing.T) {
	t.Parallel()

	t.Run("index の項目だけを、指定の経路の下から、index の中身で返す", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t, map[string]string{"docker/untracked.txt": "x\n"})
		git("add", "docker/tools/Dockerfile", ".makefiles/a.mk")
		require.NoError(t, os.WriteFile(filepath.Join(root, "docker", "tools", "Dockerfile"), []byte("作業ツリーだけの中身\n"), 0o600))

		got, err := gitIndexFiles(root, "docker")
		require.NoError(t, err)
		assert.Equal(t, []indexFile{{path: "docker/tools/Dockerfile", mode: modeFile, body: []byte("FROM scratch\n")}}, got)

		none, err := gitIndexFiles(root, ".github")
		require.NoError(t, err)
		assert.Empty(t, none, "index に無い経路は0件（呼び手が errAgentScanEmpty にする）")
	})

	// 理由は indexReader の doc。
	t.Run("作業ツリーから消えて index に残るファイルも、index の中身で返す", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t, map[string]string{".makefiles/b.mk": "x:\n\trtk ls\n"})
		git("add", ".makefiles")
		require.NoError(t, os.Remove(filepath.Join(root, ".makefiles", "b.mk")))

		got, err := gitIndexFiles(root, ".makefiles")
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, indexFile{path: ".makefiles/b.mk", mode: modeFile, body: []byte("x:\n\trtk ls\n")}, got[1])

		_, err = checkAgentTools(entriesOf(t, agentMise), testAgentTools, []string{".makefiles"}, gitIndexFiles, root)
		require.ErrorIs(t, err, errAgentToolUsed)
		assert.Contains(t, err.Error(), ".makefiles/b.mk:2")
	})

	// 照らす経路の下の submodule を列挙から落とすと、照らさないまま件数だけが減る。
	t.Run("gitlink は中身を読まずに mode 160000 で返し、照らすときに errAgentScanIndex にする", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t, nil)
		git("add", "docker")
		git("update-index", "--add", "--cacheinfo", "160000,1111111111111111111111111111111111111111,docker/sub")

		got, err := gitIndexFiles(root, "docker")
		require.NoError(t, err)
		assert.Contains(t, got, indexFile{path: "docker/sub", mode: modeGitlink})
		assert.Contains(t, got, indexFile{path: "docker/tools/Dockerfile", mode: modeFile, body: []byte("FROM scratch\n")})

		_, err = checkAgentTools(entriesOf(t, agentMise), testAgentTools, []string{"docker"}, gitIndexFiles, root)
		require.ErrorIs(t, err, errAgentScanIndex)
	})

	t.Run("symlink は mode 120000 で返す", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t, nil)
		require.NoError(t, os.Symlink("../outside", filepath.Join(root, "docker", "link")))
		git("add", "docker")

		got, err := gitIndexFiles(root, "docker")
		require.NoError(t, err)
		assert.Contains(t, got, indexFile{path: "docker/link", mode: modeSymlink, body: []byte("../outside")})
	})

	t.Run("git のリポジトリでなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := gitIndexFiles(t.TempDir(), "docker")
		require.Error(t, err)
	})
}

func Test_gitIndexFilesOuterGitEnv(t *testing.T) {
	t.Run("外側の GIT_DIR と GIT_INDEX_FILE があっても、root の index を列挙して読む", func(t *testing.T) {
		root, git := gitRepo(t, nil)
		git("add", "docker")
		outer, outerGit := gitRepo(t, map[string]string{"docker/outer.txt": "rtk\n", "docker/tools/Dockerfile": "FROM outer\n"})
		outerGit("add", "docker")
		t.Setenv("GIT_DIR", filepath.Join(outer, ".git"))
		t.Setenv("GIT_INDEX_FILE", filepath.Join(outer, ".git", "index"))

		got, err := gitIndexFiles(root, "docker")
		require.NoError(t, err)
		assert.Equal(t, []indexFile{{path: "docker/tools/Dockerfile", mode: modeFile, body: []byte("FROM scratch\n")}}, got)
	})
}

func Test_indexMise(t *testing.T) {
	t.Parallel()

	// pre-commit で部分的に stage したとき、commit に入るのは index の中身。表も同じ元から読む。
	t.Run("作業ツリーと食い違っても、index の mise.toml を読む", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t, nil)
		git("add", miseFile)
		require.NoError(t, os.WriteFile(filepath.Join(root, miseFile), []byte("[tools]\ngo = \"1.27.1\"\n"), 0o600))

		got, err := indexMise(root, gitIndexFiles)
		require.NoError(t, err)
		_, ok := misetoml.Lookup(got, "aqua:rtk-ai/rtk")
		assert.True(t, ok)
	})

	for name, files := range map[string][]indexFile{
		"無い":      nil,
		"symlink": {{path: miseFile, mode: modeSymlink, body: []byte("x")}},
		"別のパスだけ":  {{path: "other.toml", mode: modeFile, body: []byte(agentMise)}},
		"2件ある":    {{path: miseFile, mode: modeFile, body: []byte(agentMise)}, {path: miseFile, mode: modeFile, body: []byte(agentMise)}},
	} {
		t.Run("index の mise.toml が"+name+"なら errAgentScanIndex", func(t *testing.T) {
			t.Parallel()
			_, err := indexMise("", func(string, string) ([]indexFile, error) { return files, nil })
			require.ErrorIs(t, err, errAgentScanIndex)
		})
	}

	t.Run("実行の mode（100755）の mise.toml も読む", func(t *testing.T) {
		t.Parallel()
		got, err := indexMise("", func(string, string) ([]indexFile, error) {
			return []indexFile{{path: miseFile, mode: modeExec, body: []byte(agentMise)}}, nil
		})
		require.NoError(t, err)
		assert.Len(t, got, 1)
	})

	t.Run("読み手が失敗すればそのエラー", func(t *testing.T) {
		t.Parallel()
		boom := xerrors.New("index の失敗")
		_, err := indexMise("", func(string, string) ([]indexFile, error) { return nil, boom })
		require.ErrorIs(t, err, boom)
	})

	t.Run("中身を解釈できなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := indexMise("", func(string, string) ([]indexFile, error) {
			return []indexFile{{path: miseFile, mode: modeFile, body: []byte("[tools]\nbroken line\n")}}, nil
		})
		require.ErrorIs(t, err, misetoml.ErrInvalidLine)
	})
}

// git add -N の項目は index では空の blob。commit に入るのも空なので、空として照らす。
func Test_gitIndexFiles_intentToAdd(t *testing.T) {
	t.Parallel()

	t.Run("git add -N の項目は空の中身で返す", func(t *testing.T) {
		t.Parallel()
		root, git := gitRepo(t, map[string]string{"docker/new.sh": "rtk ls\n"})
		git("add", "docker/tools/Dockerfile")
		git("add", "-N", "docker/new.sh")

		got, err := gitIndexFiles(root, "docker")
		require.NoError(t, err)
		assert.Contains(t, got, indexFile{path: "docker/new.sh", mode: modeFile, body: []byte{}})
	})
}

func Test_parseLsFiles(t *testing.T) {
	t.Parallel()

	t.Run("mode・blob・パスを読み、空白を含むパスを保つ", func(t *testing.T) {
		t.Parallel()
		got, err := parseLsFiles([]byte("100644 aaa 0\ta b.txt\x00120000 bbb 0\tl\x00"))
		require.NoError(t, err)
		assert.Equal(t, []lsEntry{{mode: "100644", oid: "aaa", path: "a b.txt"}, {mode: "120000", oid: "bbb", path: "l"}}, got)
	})

	t.Run("空の出力は0件", func(t *testing.T) {
		t.Parallel()
		got, err := parseLsFiles(nil)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	for name, out := range map[string]string{
		"解決していない項目": "100644 aaa 2\tconflict.txt\x00",
		"tab が無い":   "100644 aaa 0 x\x00",
		"欄が足りない":    "100644 aaa\tx\x00",
		"パスが空":      "100644 aaa 0\t\x00",
	} {
		t.Run(name+"は errAgentScanIndex", func(t *testing.T) {
			t.Parallel()
			_, err := parseLsFiles([]byte(out))
			require.ErrorIs(t, err, errAgentScanIndex)
		})
	}
}

func Test_parseCatFile(t *testing.T) {
	t.Parallel()

	t.Run("渡した順に中身を返す", func(t *testing.T) {
		t.Parallel()
		got, err := parseCatFile([]byte("a1 blob 3\nfoo\nb2 blob 0\n\n"), []string{"a1", "b2"})
		require.NoError(t, err)
		assert.Equal(t, [][]byte{[]byte("foo"), {}}, got)
	})

	for name, out := range map[string]string{
		"見出しが無い":     "",
		"missing":    "a1 missing\n",
		"blob でない":   "a1 tree 3\nfoo\n",
		"名前が食い違う":    "zz blob 3\nfoo\n",
		"大きさが数でない":   "a1 blob x\nfoo\n",
		"中身が短い":      "a1 blob 9\nfoo\n",
		"中身の後に改行が無い": "a1 blob 3\nfooX",
		"余りがある":      "a1 blob 3\nfoo\nextra",
	} {
		t.Run(name+"なら、飛ばさずに errAgentScanIndex", func(t *testing.T) {
			t.Parallel()
			_, err := parseCatFile([]byte(out), []string{"a1"})
			require.ErrorIs(t, err, errAgentScanIndex)
		})
	}
}

func Test_runAgentCheck(t *testing.T) {
	t.Parallel()

	t.Run("通れば道具と照らしたファイルの数を出す", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, runAgentCheck(agentTree(t, nil), &out, testAgentTools, testRoots, walkIndex))
		assert.Contains(t, out.String(), "エージェント専用の道具 1 件")
		assert.Contains(t, out.String(), "ファイル 4 件")
	})

	t.Run("本番の表で、レシピの rtk を拒む", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, map[string]string{".makefiles/b.mk": "x:\n\trtk ls\n"})
		var out bytes.Buffer
		require.ErrorIs(t, runAgentCheck(root, &out, agentTools, testRoots, walkIndex), errAgentToolUsed)
		assert.Empty(t, out.String())
	})

	t.Run("mise.toml が index に無ければ errAgentScanIndex", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, nil)
		require.NoError(t, os.Remove(filepath.Join(root, miseFile)))
		require.ErrorIs(t, runAgentCheck(root, &bytes.Buffer{}, testAgentTools, testRoots, walkIndex), errAgentScanIndex)
	})
}

func Test_agentPatterns(t *testing.T) {
	t.Parallel()

	t.Run("鍵とコマンドの名前の2つの式を、鍵の順で返す", func(t *testing.T) {
		t.Parallel()
		got, err := agentPatterns(entriesOf(t, agentMise), testAgentTools)
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.True(t, got[0].MatchString("x aqua:rtk-ai/rtk y"))
		assert.True(t, got[1].MatchString("\t@rtk ls"))
	})

	t.Run("表が空なら errNoAgentTool", func(t *testing.T) {
		t.Parallel()
		_, err := agentPatterns(entriesOf(t, agentMise), map[string]string{})
		require.ErrorIs(t, err, errNoAgentTool)
	})

	t.Run("mise.toml に無い道具が2つあれば、鍵の辞書順で先のものを名指す", func(t *testing.T) {
		t.Parallel()
		tools := map[string]string{"aqua:z/z": "zz", "aqua:a/a": "aa", "aqua:m/m": "mm"}
		for range 20 {
			_, err := agentPatterns(entriesOf(t, "[tools]\n\"aqua:m/m\" = \"1.0.0\"\n"), tools)
			require.ErrorIs(t, err, errAgentToolOrphan)
			assert.Contains(t, err.Error(), "aqua:a/a")
		}
	})

	t.Run("表の道具が mise.toml に無ければ、名指して errAgentToolOrphan", func(t *testing.T) {
		t.Parallel()
		_, err := agentPatterns(entriesOf(t, "[tools]\ngo = \"1.27.1\"\n"), testAgentTools)
		require.ErrorIs(t, err, errAgentToolOrphan)
		assert.Contains(t, err.Error(), "aqua:rtk-ai/rtk")
	})
}

func Test_readRoots(t *testing.T) {
	t.Parallel()

	t.Run("各経路の項目を、経路の順に並べて返す", func(t *testing.T) {
		t.Parallel()
		read := func(_, path string) ([]indexFile, error) {
			return []indexFile{{path: path + "/a", mode: modeFile}}, nil
		}
		got, err := readRoots("", []string{"x", "y"}, read)
		require.NoError(t, err)
		assert.Equal(t, []indexFile{{path: "x/a", mode: modeFile}, {path: "y/a", mode: modeFile}}, got)
	})

	t.Run("経路の宣言が空なら errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		_, err := readRoots("", nil, walkIndex)
		require.ErrorIs(t, err, errAgentScanEmpty)
	})

	t.Run("項目が無い経路があれば、名指して errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		read := func(_, path string) ([]indexFile, error) {
			if path == "empty" {
				return nil, nil
			}
			return []indexFile{{path: path + "/a", mode: modeFile}}, nil
		}
		_, err := readRoots("", []string{"x", "empty"}, read)
		require.ErrorIs(t, err, errAgentScanEmpty)
		assert.Contains(t, err.Error(), "empty")
	})

	t.Run("読み手が失敗すればそのエラー", func(t *testing.T) {
		t.Parallel()
		boom := xerrors.New("index の失敗")
		_, err := readRoots("", []string{"x"}, func(string, string) ([]indexFile, error) { return nil, boom })
		require.ErrorIs(t, err, boom)
	})
}

func Test_scanAgentFiles(t *testing.T) {
	t.Parallel()

	patterns := []*regexp.Regexp{commandPattern("rtk")}

	t.Run("Markdown と表そのものを除いて照らし、照らした数を返す", func(t *testing.T) {
		t.Parallel()
		files := []indexFile{
			{path: "a.mk", mode: modeFile, body: []byte("x\n")},
			{path: "b.sh", mode: modeExec, body: []byte("y\n")},
			{path: "c.md", mode: modeFile, body: []byte("rtk\n")},
			{path: "scripts/versions/agenttools.go", mode: modeFile, body: []byte("rtk\n")},
		}
		got, err := scanAgentFiles(files, patterns)
		require.NoError(t, err)
		assert.Equal(t, 2, got)
	})

	t.Run("当たった行を、ファイルと行で名指して errAgentToolUsed", func(t *testing.T) {
		t.Parallel()
		_, err := scanAgentFiles([]indexFile{{path: "a.mk", mode: modeFile, body: []byte("x\nrtk ls\n")}}, patterns)
		require.ErrorIs(t, err, errAgentToolUsed)
		assert.Contains(t, err.Error(), "a.mk:2")
	})

	t.Run("symlink は errAgentScanLink", func(t *testing.T) {
		t.Parallel()
		_, err := scanAgentFiles([]indexFile{{path: "l", mode: modeSymlink, body: []byte("rtk")}}, patterns)
		require.ErrorIs(t, err, errAgentScanLink)
	})

	t.Run("通常のファイルでない項目は errAgentScanIndex", func(t *testing.T) {
		t.Parallel()
		_, err := scanAgentFiles([]indexFile{{path: "sub", mode: modeGitlink}}, patterns)
		require.ErrorIs(t, err, errAgentScanIndex)
	})

	t.Run("NUL を含む中身は errAgentScanBinary", func(t *testing.T) {
		t.Parallel()
		_, err := scanAgentFiles([]indexFile{{path: "b", mode: modeFile, body: []byte("\x00")}}, patterns)
		require.ErrorIs(t, err, errAgentScanBinary)
	})

	t.Run("照らすものが残らなければ errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		_, err := scanAgentFiles([]indexFile{{path: "c.md", mode: modeFile}}, patterns)
		require.ErrorIs(t, err, errAgentScanEmpty)
	})
}
