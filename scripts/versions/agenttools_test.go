package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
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

var testRuleDirs = []string{"docker/hook/", "docker/rules/"}

var testNames = map[string]bool{"rtk": true}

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
		"docker/hook/h.go":          "package hook\n",
		"docker/rules/r.go":         "package rules\n",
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
		n, err := checkAgentTools(root, entriesOf(t, agentMise), tools, roots, testRuleDirs, walkLister)

		return n.text, err
	}
	checkRules := func(t *testing.T, files map[string]string, ruleDirs []string) (agentScan, error) {
		t.Helper()

		return checkAgentTools(agentTree(t, files), entriesOf(t, agentMise), testAgentTools, testRoots, ruleDirs, walkLister)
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
		_, err := checkAgentTools(agentTree(t, nil), entriesOf(t, "[tools]\ngo = \"1.27.1\"\n"), testAgentTools, testRoots, testRuleDirs, walkLister)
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
		_, err := checkAgentTools(agentTree(t, nil), entriesOf(t, agentMise), testAgentTools, testRoots, testRuleDirs,
			func(string, string) ([]string, error) { return nil, boom })
		require.ErrorIs(t, err, boom)
	})

	t.Run("列挙したファイルが読めなければ、件数を返さずにエラー", func(t *testing.T) {
		t.Parallel()
		_, err := checkAgentTools(agentTree(t, nil), entriesOf(t, agentMise), testAgentTools, []string{"x"}, testRuleDirs,
			func(root, p string) ([]string, error) {
				if p == "x" {
					return []string{"x/gone"}, nil
				}

				return walkLister(root, p)
			})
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
					"Makefile":                    "x:\n\t@true\n",
					"docker-compose.yaml":         "services: {}\n",
					"scripts/a/main.go":           "package main\n",
					"scripts/agent-hook/main.go":  "package main\n",
					"scripts/lib/agentrules/a.go": "package agentrules\n",
				}
				files[target] = "x\nrtk ls\n"
				_, err := checkAgentTools(agentTree(t, files), entriesOf(t, agentMise), testAgentTools, agentScanRoots, agentRuleDirs, walkLister)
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

	t.Run("規則の正本のディレクトリでは、名前の字句と .go 以外のデータを照らさない", func(t *testing.T) {
		t.Parallel()
		n, err := checkRules(t, map[string]string{
			"docker/rules/r.go":             "package rules\n\n// rtk を拒む\nvar denied = []string{\"rtk\", \"rtk ls\"}\n",
			"docker/rules/testdata/x.rules": "rtk\n",
			"docker/hook/v.jsonl":           "{\"cmd\":\"rtk ls\"}\n",
		}, testRuleDirs)
		require.NoError(t, err)
		assert.Equal(t, agentScan{text: 4, goFiles: 2}, n)
	})

	t.Run("規則の正本のディレクトリの中で rtk を起動する形は、ファイルと行を名指して errAgentToolUsed", func(t *testing.T) {
		t.Parallel()
		for name, tc := range map[string]struct {
			files map[string]string
			want  string
		}{
			"exec.Command の literal": {files: map[string]string{
				"docker/rules/r.go": "package rules\n\nimport \"os/exec\"\n\nvar c = exec.Command(\"rtk\", \"ls\")\n",
			}, want: "docker/rules/r.go:5"},
			"別名の import": {files: map[string]string{
				"docker/hook/h.go": "package hook\n\nimport ex \"os/exec\"\n\nvar c = ex.Command(\"rtk\")\n",
			}, want: "docker/hook/h.go:5"},
			"同じファイルの定数": {files: map[string]string{
				"docker/rules/r.go": "package rules\n\nimport \"os/exec\"\n\nconst tool = \"/usr/local/bin/rtk\"\n\nvar c = exec.Command(tool)\n",
			}, want: "docker/rules/r.go:7"},
			"同じパッケージの別のファイルの定数": {files: map[string]string{
				"docker/rules/c.go": "package rules\n\nconst tool = \"rtk\"\n",
				"docker/rules/r.go": "package rules\n\nimport \"os/exec\"\n\nvar c = exec.Command(tool)\n",
			}, want: "docker/rules/r.go:5"},
			"sh -c の後ろの literal": {files: map[string]string{
				"docker/rules/r.go": "package rules\n\nimport \"os/exec\"\n\nvar c = exec.Command(\"sh\", \"-c\", \"rtk ls\")\n",
			}, want: "docker/rules/r.go:5"},
			"_test.go の中": {files: map[string]string{
				"docker/rules/r_test.go": "package rules\n\nimport \"os/exec\"\n\nvar c = exec.Command(\"rtk\")\n",
			}, want: "docker/rules/r_test.go:5"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, err := checkRules(t, tc.files, testRuleDirs)
				require.ErrorIs(t, err, errAgentToolUsed)
				assert.Contains(t, err.Error(), tc.want)
			})
		}
	})

	t.Run("規則の正本の外の .go の字句は従来どおり拒む", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, map[string]string{"docker/tools/x.go": "package tools\n\n// rtk\n"}, testRuleDirs)
		require.ErrorIs(t, err, errAgentToolUsed)
		assert.Contains(t, err.Error(), "docker/tools/x.go:3")
	})

	t.Run("前方一致する隣のディレクトリは除かない", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, map[string]string{"docker/rulesx/a.txt": "rtk\n"}, testRuleDirs)
		require.ErrorIs(t, err, errAgentToolUsed)
		assert.Contains(t, err.Error(), "docker/rulesx/a.txt:1")
	})

	t.Run("規則の正本の .go が構文として読めなければ、黙って飛ばさずに errAgentRuleParse", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, map[string]string{"docker/rules/bad.go": "package rules\nfunc (\n"}, testRuleDirs)
		require.ErrorIs(t, err, errAgentRuleParse)
		assert.Contains(t, err.Error(), "docker/rules/bad.go")
	})

	t.Run("規則の正本のディレクトリの宣言が空なら errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, nil, nil)
		require.ErrorIs(t, err, errAgentScanEmpty)
	})

	t.Run("追跡されたファイルが無い規則の正本のディレクトリは、名指して errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, nil, []string{"docker/rules/", "docker/gone/"})
		require.ErrorIs(t, err, errAgentScanEmpty)
		assert.Contains(t, err.Error(), "docker/gone/")
	})

	t.Run("規則の正本のディレクトリに .go が1つも無ければ errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, nil, []string{"docker/tools/"})
		require.ErrorIs(t, err, errAgentScanEmpty)
	})

	t.Run("規則の正本の中の追跡された symlink は errAgentScanLink", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, nil)
		outside := filepath.Join(t.TempDir(), "outside.go")
		require.NoError(t, os.WriteFile(outside, []byte("package x\n"), 0o600))
		require.NoError(t, os.Symlink(outside, filepath.Join(root, "docker", "rules", "link.go")))
		_, err := checkAgentTools(root, entriesOf(t, agentMise), testAgentTools, testRoots, testRuleDirs, walkLister)
		require.ErrorIs(t, err, errAgentScanLink)
	})

	t.Run("本番の除外の表は空でなく、各々が / で終わり、ソースの木に .go を持つディレクトリ", func(t *testing.T) {
		t.Parallel()
		require.NotEmpty(t, agentRuleDirs)
		for _, d := range agentRuleDirs {
			assert.True(t, strings.HasSuffix(d, "/"), "%s は / で終わらない（前方一致で隣のディレクトリを巻き込む）", d)
			gos, err := filepath.Glob(filepath.Join("..", "..", filepath.FromSlash(d), "*.go"))
			require.NoError(t, err)
			assert.NotEmpty(t, gos, "%s に .go が無い（改名や移動で除外が宙に浮いている）", d)
		}
	})

	t.Run("コマンドの名前を含まない鍵だけでも違反になる", func(t *testing.T) {
		t.Parallel()
		tools := map[string]string{"aqua:o/r": "zz"}
		root := agentTree(t, map[string]string{".makefiles/b.mk": "x:\n\tmise install aqua:o/r\n"})
		_, err := checkAgentTools(root, entriesOf(t, "[tools]\n\"aqua:o/r\" = \"1.0.0\"\n"), tools, testRoots, testRuleDirs, walkLister)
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
		require.NoError(t, runAgentCheck(agentTree(t, nil), &out, testAgentTools, testRoots, testRuleDirs, walkLister))
		assert.Contains(t, out.String(), "エージェント専用の道具 1 件")
		assert.Contains(t, out.String(), "ファイル 4 件")
		assert.Contains(t, out.String(), ".go 2 件")
	})

	t.Run("本番の表で、レシピの rtk を拒む", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, map[string]string{".makefiles/b.mk": "x:\n\trtk ls\n"})
		var out bytes.Buffer
		require.ErrorIs(t, runAgentCheck(root, &out, agentTools, testRoots, testRuleDirs, walkLister), errAgentToolUsed)
		assert.Empty(t, out.String())
	})

	t.Run("mise.toml を読めなければエラー", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, nil)
		require.NoError(t, os.Remove(filepath.Join(root, miseFile)))
		require.ErrorIs(t, runAgentCheck(root, &bytes.Buffer{}, testAgentTools, testRoots, testRuleDirs, walkLister), os.ErrNotExist)
	})
}

// parseGo は、src を1つの Go のファイルとして読みます。
func parseGo(t *testing.T, src string) (*token.FileSet, *ast.File) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	require.NoError(t, err)

	return fset, f
}

func Test_checkRuleGoFiles(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, files map[string]string) string {
		t.Helper()
		root := t.TempDir()
		for rel, body := range files {
			p := filepath.Join(root, filepath.FromSlash(rel))
			require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o700))
			require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
		}

		return root
	}

	t.Run(".go だけを読んで数え、起動の形を名指す", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{
			"a/c.go":      "package a\n\nconst tool = \"rtk\"\n",
			"a/r.go":      "package a\n\nimport \"os/exec\"\n\nvar c = exec.Command(tool)\n",
			"a/x.rules":   "rtk\n",
			"b/b_test.go": "package b_test\n\nimport \"os/exec\"\n\nvar c = exec.Command(\"git\")\n",
		}
		hits, n, err := checkRuleGoFiles(write(t, files), []string{"a/c.go", "a/r.go", "a/x.rules", "b/b_test.go"}, testNames)
		require.NoError(t, err)
		assert.Equal(t, 3, n)
		assert.Equal(t, []string{"a/r.go:5"}, hits)
	})

	t.Run("定数は同じパッケージの中でだけ解く", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{
			"a/c.go":   "package a\n\nconst tool = \"rtk\"\n",
			"b/r.go":   "package b\n\nimport \"os/exec\"\n\nvar c = exec.Command(tool)\n",
			"a/r_x.go": "package a_test\n\nimport \"os/exec\"\n\nvar c = exec.Command(tool)\n",
		}
		hits, _, err := checkRuleGoFiles(write(t, files), []string{"a/c.go", "a/r_x.go", "b/r.go"}, testNames)
		require.NoError(t, err)
		assert.Empty(t, hits)
	})

	t.Run("読めない .go は errAgentRuleParse", func(t *testing.T) {
		t.Parallel()
		_, _, err := checkRuleGoFiles(write(t, map[string]string{"a/bad.go": "package\n"}), []string{"a/bad.go"}, testNames)
		require.ErrorIs(t, err, errAgentRuleParse)
	})

	t.Run("無い .go は errAgentRuleParse", func(t *testing.T) {
		t.Parallel()
		_, _, err := checkRuleGoFiles(t.TempDir(), []string{"a/gone.go"}, testNames)
		require.ErrorIs(t, err, errAgentRuleParse)
	})

	t.Run(".go が無ければ0件", func(t *testing.T) {
		t.Parallel()
		hits, n, err := checkRuleGoFiles(write(t, map[string]string{"a/x.jsonl": "rtk\n"}), []string{"a/x.jsonl"}, testNames)
		require.NoError(t, err)
		assert.Zero(t, n)
		assert.Empty(t, hits)
	})
}

func Test_stringConsts(t *testing.T) {
	t.Parallel()

	_, f := parseGo(t, `package a

const single = "a"

const (
	x, y = "x", "y"
	z
	_ = "skip"
	typed Name = "t"
)

func g() {
	const local = "l"
}

var notConst = "v"
`)
	got := stringConsts([]*ast.File{f})
	lit := func(name string) []string {
		var out []string
		for _, e := range got[name] {
			out = append(out, resolveStrings(e, got, 0)...)
		}

		return out
	}
	assert.Equal(t, []string{"a"}, lit("single"))
	assert.Equal(t, []string{"x"}, lit("x"))
	assert.Equal(t, []string{"y"}, lit("y"))
	assert.Equal(t, []string{"x"}, lit("z"), "値を省いた定数は前の行の値を繰り返す")
	assert.Equal(t, []string{"t"}, lit("typed"))
	assert.Equal(t, []string{"l"}, lit("local"))
	assert.NotContains(t, got, "_")
	assert.NotContains(t, got, "notConst")
}

func Test_resolveStrings(t *testing.T) {
	t.Parallel()

	_, f := parseGo(t, "package a\n\nconst (\n\tbase = \"rt\"\n\ttool = base + \"k\"\n\tloop = loop\n\tdup = \"a\"\n)\n\nconst dup = \"b\"\n")
	consts := stringConsts([]*ast.File{f})
	for _, tc := range []struct {
		expr string
		want []string
	}{
		{expr: `"rtk"`, want: []string{"rtk"}},
		{expr: "`rtk`", want: []string{"rtk"}},
		{expr: `("rtk")`, want: []string{"rtk"}},
		{expr: "tool", want: []string{"rtk"}},
		{expr: `base + "k"`, want: []string{"rtk"}},
		{expr: "dup", want: []string{"a", "b"}},
		{expr: "unknown"},
		{expr: "loop"},
		{expr: `filepath.Join("a", "rtk")`},
		{expr: "os.Args[0]"},
		{expr: "1"},
		{expr: `"a" - "b"`},
		{expr: `"\x"`},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			t.Parallel()
			e, err := parser.ParseExpr(tc.expr)
			if err != nil {
				e = &ast.BasicLit{Kind: token.STRING, Value: tc.expr}
			}
			assert.Equal(t, tc.want, resolveStrings(e, consts, 0))
		})
	}
}

func Test_importLocals(t *testing.T) {
	t.Parallel()

	_, f := parseGo(t, `package a

import (
	"fmt"
	ex "os/exec"
	. "syscall"
	_ "os"
	osx "os"
)
`)
	assert.Equal(t, map[string]string{"ex": "os/exec", ".syscall": "syscall", "osx": "os"}, importLocals(f))

	_, f = parseGo(t, "package a\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n)\n")
	assert.Equal(t, map[string]string{"exec": "os/exec", "os": "os"}, importLocals(f))
}

func Test_execTarget(t *testing.T) {
	t.Parallel()

	locals := map[string]string{"exec": "os/exec", "syscall": "syscall", "os": "os"}
	str := func(es []ast.Expr) []string {
		var out []string
		for _, e := range es {
			if lit, ok := e.(*ast.BasicLit); ok {
				out = append(out, lit.Value)
			} else {
				out = append(out, "?")
			}
		}

		return out
	}
	for _, tc := range []struct {
		expr        string
		locals      map[string]string
		names, args []string
		notTarget   bool
	}{
		{expr: `exec.Command("a", "b", "c")`, names: []string{`"a"`}, args: []string{`"b"`, `"c"`}},
		{expr: `exec.CommandContext(ctx, "a", "b")`, names: []string{`"a"`}, args: []string{`"b"`}},
		{expr: `exec.Command("a", []string{"b", "c"}...)`, names: []string{`"a"`}, args: []string{`"b"`, `"c"`}},
		{expr: `exec.Command("a", "b", xs...)`, names: []string{`"a"`}, args: []string{`"b"`}},
		{expr: `exec.Command("a", v)`, names: []string{`"a"`}, args: []string{"?"}},
		{expr: `exec.LookPath("a")`, names: []string{`"a"`}},
		{expr: `syscall.Exec("/p", []string{"a", "b"}, nil)`, names: []string{`"/p"`, `"a"`}, args: []string{`"b"`}},
		{expr: `syscall.Exec("/p", argv, nil)`, names: []string{`"/p"`}},
		{expr: `os.StartProcess("/p", []string{"a"}, nil)`, names: []string{`"/p"`, `"a"`}},
		{expr: `Command("a")`, locals: map[string]string{".os/exec": "os/exec"}, names: []string{`"a"`}},
		{expr: `Command("a")`, notTarget: true},
		{expr: `strings.Command("a")`, notTarget: true},
		{expr: `exec.Other("a")`, notTarget: true},
		{expr: `exec.CommandContext(ctx)`, notTarget: true},
		{expr: `f()("a")`, notTarget: true},
		{expr: `x.y.Command("a")`, notTarget: true},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			t.Parallel()
			e, err := parser.ParseExpr(tc.expr)
			require.NoError(t, err)
			call, ok := e.(*ast.CallExpr)
			require.True(t, ok)
			l := locals
			if tc.locals != nil {
				l = tc.locals
			}
			names, args, ok := execTarget(call, l)
			if tc.notTarget {
				assert.False(t, ok)

				return
			}
			require.True(t, ok)
			assert.Equal(t, tc.names, str(names))
			assert.Equal(t, tc.args, str(args))
		})
	}
}

func Test_execCallHits(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, body string
		hit        bool
	}{
		{name: "literal の名前", body: `exec.Command("rtk")`, hit: true},
		{name: "パスつきの名前", body: `exec.Command("/usr/local/bin/rtk", "ls")`, hit: true},
		{name: "CommandContext の名前", body: `exec.CommandContext(ctx, "rtk")`, hit: true},
		{name: "LookPath", body: `exec.LookPath("rtk")`, hit: true},
		{name: "syscall.Exec の path", body: `syscall.Exec("/bin/rtk", nil, nil)`, hit: true},
		{name: "syscall.Exec の argv[0]", body: `syscall.Exec("/bin/x", []string{"rtk"}, nil)`, hit: true},
		{name: "os.StartProcess", body: `os.StartProcess("rtk", nil, nil)`, hit: true},
		{name: "sh -c の文", body: `exec.Command("sh", "-c", "x && rtk ls")`, hit: true},
		{name: "bash -ec の文", body: `exec.Command("/bin/bash", "-ec", "rtk")`, hit: true},
		{name: "zsh -c の可変長の文", body: `exec.Command("zsh", []string{"-c", "rtk"}...)`, hit: true},
		{name: "sh -c の定数の文", body: `exec.Command("sh", "-c", script)`, hit: true},
		{name: "ほかの名前", body: `exec.Command("git", "rtk")`},
		{name: "名前の一部", body: `exec.Command("artk")`},
		{name: "sh の -c より前", body: `exec.Command("sh", "rtk.sh", "-c")`},
		{name: "sh -c の文の語の一部", body: `exec.Command("sh", "-c", "x-rtk-y")`},
		{name: "sh -c の実行時の文", body: `exec.Command("sh", "-c", command)`},
		{name: "実行時に決まる名前", body: `exec.Command(os.Args[0], "rtk")`},
		{name: "filepath.Join の名前", body: `exec.Command(filepath.Join(d, "rtk"))`},
		{name: "起動でない呼び出し", body: `fmt.Println("rtk")`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := "package a\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"syscall\"\n)\n\nconst script = \"rtk ls\"\n\nfunc f() {\n\t_ = " + tc.body + "\n}\n"
			fset, f := parseGo(t, src)
			hits := execCallHits(fset, "a/x.go", f, stringConsts([]*ast.File{f}), testNames)
			if tc.hit {
				assert.Equal(t, []string{"a/x.go:12"}, hits)
			} else {
				assert.Empty(t, hits)
			}
		})
	}

	t.Run("起動する道具の import が無ければ照らさない", func(t *testing.T) {
		t.Parallel()
		fset, f := parseGo(t, "package a\n\nfunc Command(string) {}\n\nfunc g() { Command(\"rtk\") }\n")
		assert.Empty(t, execCallHits(fset, "a/x.go", f, nil, testNames))
	})

	t.Run("dot import の形", func(t *testing.T) {
		t.Parallel()
		fset, f := parseGo(t, "package a\n\nimport . \"os/exec\"\n\nvar c = Command(\"rtk\")\n")
		assert.Equal(t, []string{"a/x.go:5"}, execCallHits(fset, "a/x.go", f, nil, testNames))
	})
}
