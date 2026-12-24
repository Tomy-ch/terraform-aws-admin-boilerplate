package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/misetoml"
	"scripts/lib/xerrors"
)

var testAgentTools = map[string]string{"aqua:rtk-ai/rtk": "rtk"}

const agentMise = "[tools]\n\"aqua:rtk-ai/rtk\" = \"1.3.0\"\n"

var testRoots = []string{".makefiles", ".github", "docker", ".lefthook.yaml"}

var testRules = ruleScope{dirs: []string{"docker/hook/", "docker/rules/"}}

var testNames = map[string]bool{"rtk": true}

var testPatterns = []*regexp.Regexp{commandPattern("rtk")}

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

// checkTree は、root の木を testRules で照らし、字句を照らしたファイルの数を返します。
func checkTree(t *testing.T, root string, tools map[string]string, roots []string) (int, error) {
	t.Helper()
	n, err := checkAgentTools(entriesOf(t, agentMise), tools, roots, testRules, walkIndex, root)

	return n.text, err
}

// checkRuleTree は、files を足した木を rules で照らします。
func checkRuleTree(t *testing.T, files map[string]string, rules ruleScope) (agentScan, error) {
	t.Helper()

	return checkAgentTools(entriesOf(t, agentMise), testAgentTools, testRoots, rules, walkIndex, agentTree(t, files))
}

func Test_checkAgentTools(t *testing.T) {
	t.Parallel()

	check, checkRules := checkTree, checkRuleTree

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
		_, err := checkAgentTools(entriesOf(t, "[tools]\ngo = \"1.27.1\"\n"), testAgentTools, testRoots, testRules, walkIndex, agentTree(t, nil))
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
		_, err := checkAgentTools(entriesOf(t, agentMise), testAgentTools, testRoots, testRules,
			func(string, string) ([]indexFile, error) { return nil, boom }, agentTree(t, nil))
		require.ErrorIs(t, err, boom)
	})

	for _, mode := range []string{modeGitlink, "040000", ""} {
		t.Run("通常のファイルでない index の項目（mode "+mode+"）は、照らさずに errAgentScanIndex", func(t *testing.T) {
			t.Parallel()
			read := func(string, string) ([]indexFile, error) {
				return []indexFile{{path: "x/sub", mode: mode, body: []byte("rtk\n")}}, nil
			}
			_, err := checkAgentTools(entriesOf(t, agentMise), testAgentTools, []string{"x"}, testRules, read, agentTree(t, nil))
			require.ErrorIs(t, err, errAgentScanIndex)
			require.NotErrorIs(t, err, errAgentToolUsed)
		})
	}

	t.Run("実行の mode（100755）のファイルも照らす", func(t *testing.T) {
		t.Parallel()
		read := func(string, string) ([]indexFile, error) {
			return []indexFile{{path: "x/run.sh", mode: modeExec, body: []byte("#!/bin/sh\nrtk ls\n")}}, nil
		}
		_, err := checkAgentTools(entriesOf(t, agentMise), testAgentTools, []string{"x"}, testRules, read, agentTree(t, nil))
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

	t.Run("本番の経路のどれに置いた rtk も拒む", checkAgentToolsProductionRoots)

	t.Run("Markdown と表そのものは照らさず、数えない", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, map[string]string{
			".github/release/v1.md":                         "rtk を入れた\n",
			"scripts/toolchain/versions/agenttools.go":      "\"rtk\"\n",
			"scripts/toolchain/versions/agenttools_test.go": "rtk\n",
		})
		n, err := check(t, root, testAgentTools, append(append([]string{}, testRoots...), "scripts"))
		require.NoError(t, err)
		assert.Equal(t, 4, n)
	})

	t.Run("コマンドの名前が現れたら、ファイルと行を名指して errAgentToolUsed", checkAgentToolsCommandHits)

	t.Run("名前の一部の rtk は呼び出しではない", checkAgentToolsNamePart)

	t.Run("規則の正本のディレクトリでは、名前の字句と data を照らさない", func(t *testing.T) {
		t.Parallel()
		n, err := checkRules(t, map[string]string{
			"docker/rules/r.go":               "package rules\n\n// rtk を拒む\nvar denied = []string{\"rtk\", \"rtk ls\"}\n",
			"docker/rules/x.rules":            "rtk\n",
			"docker/hook/v.jsonl":             "{\"cmd\":\"rtk ls\"}\n",
			"docker/hook/testdata/a/Makefile": "x:\n\trtk ls\n",
			"docker/hook/testdata/b.go":       "package b\nimport \"os/exec\"\nvar c = exec.Command(\"rtk\")\n",
		}, testRules)
		require.NoError(t, err)
		assert.Equal(t, agentScan{text: 4, goFiles: 2}, n)
	})

	t.Run("規則の正本のディレクトリの中で rtk を起動する形は、ファイルと行を名指して errAgentToolUsed", checkAgentToolsRuleStarts)

	t.Run("規則の正本のディレクトリの中で、起動する名前が静的に決まらなければ、ファイルと行と関数を名指して errAgentRuleDynamic", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{"docker/rules/r.go": "package rules\n\nimport \"os/exec\"\n\nfunc run(name string) {\n\t_ = exec.Command(name)\n}\n"}
		_, err := checkRules(t, files, testRules)
		require.ErrorIs(t, err, errAgentRuleDynamic)
		assert.Contains(t, err.Error(), "docker/rules/r.go:6")
		assert.Contains(t, err.Error(), "run")

		allowed := ruleScope{dirs: testRules.dirs, allow: []ruleExecAllow{{file: "docker/rules/r.go", fn: "run", reason: "テスト"}}}
		_, err = checkRules(t, files, allowed)
		require.NoError(t, err)

		other := ruleScope{dirs: testRules.dirs, allow: []ruleExecAllow{{file: "docker/rules/r.go", fn: "other", reason: "テスト"}}}
		_, err = checkRules(t, files, other)
		require.ErrorIs(t, err, errAgentRuleAllowStale, "関数の違う許可は当たらない")
	})

	t.Run("規則の正本のディレクトリの中で、sh -c の本文が実行時に決まれば、許可に無い関数では errAgentRuleDynamic", checkAgentToolsRuntimeShellBody)

	t.Run("どの呼び出しにも当たらない許可は、名指して errAgentRuleAllowStale", func(t *testing.T) {
		t.Parallel()
		stale := ruleScope{dirs: testRules.dirs, allow: []ruleExecAllow{{file: "docker/rules/gone.go", fn: "run", reason: "テスト"}}}
		_, err := checkRules(t, nil, stale)
		require.ErrorIs(t, err, errAgentRuleAllowStale)
		assert.Contains(t, err.Error(), "docker/rules/gone.go")
	})

	t.Run("規則の正本のディレクトリの、扱いを決めていない拡張子は、名指して errAgentRuleExt", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, map[string]string{"docker/rules/x.yaml": "a: b\n"}, testRules)
		require.ErrorIs(t, err, errAgentRuleExt)
		assert.Contains(t, err.Error(), "docker/rules/x.yaml")
	})

	t.Run("規則の正本の外の .go の字句は従来どおり拒む", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, map[string]string{"docker/tools/x.go": "package tools\n\n// rtk\n"}, testRules)
		require.ErrorIs(t, err, errAgentToolUsed)
		assert.Contains(t, err.Error(), "docker/tools/x.go:3")
	})

	t.Run("前方一致する隣のディレクトリは除かない", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, map[string]string{"docker/rulesx/a.txt": "rtk\n"}, testRules)
		require.ErrorIs(t, err, errAgentToolUsed)
		assert.Contains(t, err.Error(), "docker/rulesx/a.txt:1")
	})

	t.Run("規則の正本の .go が構文として読めなければ、黙って飛ばさずに errAgentRuleParse", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, map[string]string{"docker/rules/bad.go": "package rules\nfunc (\n"}, testRules)
		require.ErrorIs(t, err, errAgentRuleParse)
		assert.Contains(t, err.Error(), "docker/rules/bad.go")
	})

	t.Run("規則の正本のディレクトリの宣言が空なら errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, nil, ruleScope{})
		require.ErrorIs(t, err, errAgentScanEmpty)
	})

	t.Run("追跡されたファイルが無い規則の正本のディレクトリは、名指して errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, nil, ruleScope{dirs: []string{"docker/rules/", "docker/gone/"}})
		require.ErrorIs(t, err, errAgentScanEmpty)
		assert.Contains(t, err.Error(), "docker/gone/")
	})

	t.Run("規則の正本のディレクトリに .go が1つも無ければ errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		_, err := checkRules(t, map[string]string{"docker/data/x.jsonl": "{}\n"}, ruleScope{dirs: []string{"docker/data/"}})
		require.ErrorIs(t, err, errAgentScanEmpty)
	})

	for _, name := range []string{"link.go", "link.jsonl"} {
		t.Run("規則の正本の中の追跡された symlink（"+name+"）は errAgentScanLink", func(t *testing.T) {
			t.Parallel()
			root := agentTree(t, nil)
			require.NoError(t, os.Symlink("../outside", filepath.Join(root, "docker", "rules", name)))
			_, err := checkAgentTools(entriesOf(t, agentMise), testAgentTools, testRoots, testRules, walkIndex, root)
			require.ErrorIs(t, err, errAgentScanLink)
		})
	}

	t.Run("本番の除外は決めた2つのディレクトリにちょうど一致する", checkAgentToolsProductionRuleDirs)

	t.Run("本番の除外で、2つのディレクトリの中の名前は通し、隣のディレクトリの字句と中の起動は拒む", checkAgentToolsProductionRuleJudgments)

	t.Run("コマンドの名前を含まない鍵だけでも違反になる", func(t *testing.T) {
		t.Parallel()
		tools := map[string]string{"aqua:o/r": "zz"}
		root := agentTree(t, map[string]string{".makefiles/b.mk": "x:\n\tmise install aqua:o/r\n"})
		_, err := checkAgentTools(entriesOf(t, "[tools]\n\"aqua:o/r\" = \"1.0.0\"\n"), tools, testRoots, testRules, walkIndex, root)
		require.ErrorIs(t, err, errAgentToolUsed)
		assert.Contains(t, err.Error(), ".makefiles/b.mk:2")
	})
}

// checkAgentToolsProductionRoots は、Test_checkAgentTools の「本番の経路のどれに置いた rtk も拒む」。
func checkAgentToolsProductionRoots(t *testing.T) {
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
				"Makefile":                         "x:\n\t@true\n",
				"docker-compose.yaml":              "services: {}\n",
				"scripts/a/main.go":                "package main\n",
				"scripts/agent/agent-hook/main.go": "package main\n",
				"scripts/lib/agentrules/a.go":      "package agentrules\n",
			}
			files[target] = "x\nrtk ls\n"
			_, err := checkAgentTools(entriesOf(t, agentMise), testAgentTools, agentScanRoots, ruleScope{dirs: agentRuleDirs}, walkIndex, agentTree(t, files))
			require.ErrorIs(t, err, errAgentToolUsed)
			assert.Contains(t, err.Error(), target+":2")
		})
	}
}

// checkAgentToolsCommandHits は、Test_checkAgentTools の「コマンドの名前が現れたら、ファイルと行を名指して errAgentToolUsed」。
func checkAgentToolsCommandHits(t *testing.T) {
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
			_, err := checkTree(t, agentTree(t, map[string]string{tc.file: tc.body}), testAgentTools, testRoots)
			require.ErrorIs(t, err, errAgentToolUsed)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// checkAgentToolsNamePart は、Test_checkAgentTools の「名前の一部の rtk は呼び出しではない」。
func checkAgentToolsNamePart(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"artk:\n", "rtkx:\n", "x-rtk-y\n", "x-rtk\n", "rtk-y\n", "foo.rtk\n", "rtk.json\n", "RTK ?= x\n", "printf '%s' -rtk\n"} {
		t.Run(strings.TrimSpace(body), func(t *testing.T) {
			t.Parallel()
			_, err := checkTree(t, agentTree(t, map[string]string{".makefiles/b.mk": body}), testAgentTools, testRoots)
			require.NoError(t, err)
		})
	}
}

// checkAgentToolsRuleStarts は、Test_checkAgentTools の「規則の正本のディレクトリの中で rtk を起動する形は、ファイルと行を名指して errAgentToolUsed」。
func checkAgentToolsRuleStarts(t *testing.T) {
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
		"同じパッケージの別のファイルの定数": {files: map[string]string{
			"docker/rules/c.go": "package rules\n\nconst tool = \"/usr/local/bin/rtk\"\n",
			"docker/rules/r.go": "package rules\n\nimport \"os/exec\"\n\nvar c = exec.Command(tool)\n",
		}, want: "docker/rules/r.go:5"},
		"sh -c の本文": {files: map[string]string{
			"docker/rules/r.go": "package rules\n\nimport \"os/exec\"\n\nvar c = exec.Command(\"sh\", \"-c\", \"rtk ls\")\n",
		}, want: "docker/rules/r.go:5"},
		"_test.go の中": {files: map[string]string{
			"docker/rules/r_test.go": "package rules\n\nimport \"os/exec\"\n\nvar c = exec.Command(\"rtk\")\n",
		}, want: "docker/rules/r_test.go:5"},
		"規則の正本の .sh": {files: map[string]string{
			"docker/hook/launch.sh": "#!/bin/sh\nexec rtk ls\n",
		}, want: "docker/hook/launch.sh:2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := checkRuleTree(t, tc.files, testRules)
			require.ErrorIs(t, err, errAgentToolUsed)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// checkAgentToolsProductionRuleDirs は、Test_checkAgentTools の「本番の除外は決めた2つのディレクトリにちょうど一致する」。
func checkAgentToolsProductionRuleDirs(t *testing.T) {
	t.Parallel()
	want := []string{"scripts/agent/agent-hook/", "scripts/lib/agentrules/"}
	assert.ElementsMatch(t, want, agentRuleDirs)
	for _, d := range agentRuleDirs {
		assert.True(t, strings.HasPrefix(d, "scripts/"), "%s が探す経路 scripts の外", d)
	}
}

// checkAgentToolsProductionRuleJudgments は、Test_checkAgentTools の「本番の除外で、2つのディレクトリの中の名前は通し、隣のディレクトリの字句と中の起動は拒む」。
func checkAgentToolsProductionRuleJudgments(t *testing.T) {
	t.Parallel()
	base := map[string]string{
		"Makefile":            "x:\n\t@true\n",
		"docker-compose.yaml": "services: {}\n",
	}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}

		return m
	}
	prod := ruleScope{dirs: agentRuleDirs}
	_, err := checkAgentTools(entriesOf(t, agentMise), testAgentTools, agentScanRoots, prod, walkIndex, agentTree(t, with(map[string]string{
		"scripts/agent/agent-hook/a.go":   "package hook\n\n// rtk\n",
		"scripts/lib/agentrules/b.go":     "package agentrules\n\nvar x = \"rtk\"\n",
		"scripts/agent/agent-hookx/c.txt": "rtk\n",
	})))
	require.ErrorIs(t, err, errAgentToolUsed)
	assert.Contains(t, err.Error(), "scripts/agent/agent-hookx/c.txt:1", "同じ区分の隣のディレクトリは除外しない")
	assert.NotContains(t, err.Error(), "scripts/agent/agent-hook/a.go")
	assert.NotContains(t, err.Error(), "scripts/lib/agentrules/b.go")

	start := "package p\n\nimport \"os/exec\"\n\nvar c = exec.Command(\"rtk\")\n"
	_, err = checkAgentTools(entriesOf(t, agentMise), testAgentTools, agentScanRoots, prod, walkIndex, agentTree(t, with(map[string]string{
		"scripts/agent/agent-hook/a.go": start,
		"scripts/lib/agentrules/b.go":   start,
	})))
	require.ErrorIs(t, err, errAgentToolUsed)
	assert.Contains(t, err.Error(), "scripts/agent/agent-hook/a.go:5")
	assert.Contains(t, err.Error(), "scripts/lib/agentrules/b.go:5")
}

// checkAgentToolsRuntimeShellBody は、Test_checkAgentTools の「sh -c の本文が実行時に決まれば…」。
func checkAgentToolsRuntimeShellBody(t *testing.T) {
	t.Parallel()
	files := map[string]string{"docker/rules/r.go": "package rules\n\nimport \"os/exec\"\n\nfunc run(command string) {\n\t_ = exec.Command(\"sh\", \"-c\", command)\n}\n"}
	_, err := checkRuleTree(t, files, testRules)
	require.ErrorIs(t, err, errAgentRuleDynamic)
	assert.Contains(t, err.Error(), "docker/rules/r.go:6")
	assert.Contains(t, err.Error(), "-c の本文")

	allowed := ruleScope{dirs: testRules.dirs, allow: []ruleExecAllow{{file: "docker/rules/r.go", fn: "run", reason: "テスト"}}}
	_, err = checkRuleTree(t, files, allowed)
	require.NoError(t, err)

	stale := ruleScope{dirs: testRules.dirs, allow: append(allowed.allow, ruleExecAllow{file: "docker/rules/r.go", fn: "gone", reason: "テスト"})}
	_, err = checkRuleTree(t, files, stale)
	require.ErrorIs(t, err, errAgentRuleAllowStale)
	assert.Contains(t, err.Error(), "gone")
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

		_, err = checkAgentTools(entriesOf(t, agentMise), testAgentTools, []string{".makefiles"}, testRules, gitIndexFiles, root)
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

		_, err = checkAgentTools(entriesOf(t, agentMise), testAgentTools, []string{"docker"}, testRules, gitIndexFiles, root)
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
		git("add", "docker/tools")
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
		require.NoError(t, runAgentCheck(agentTree(t, nil), &out, testAgentTools, testRoots, testRules, walkIndex))
		assert.Contains(t, out.String(), "エージェント専用の道具 1 件")
		assert.Contains(t, out.String(), "ファイル 4 件")
		assert.Contains(t, out.String(), ".go 2 件に、対象の起動の形を検出しませんでした")
	})

	t.Run("本番の表で、レシピの rtk を拒む", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, map[string]string{".makefiles/b.mk": "x:\n\trtk ls\n"})
		var out bytes.Buffer
		require.ErrorIs(t, runAgentCheck(root, &out, agentTools, testRoots, testRules, walkIndex), errAgentToolUsed)
		assert.Empty(t, out.String())
	})

	t.Run("mise.toml が index に無ければ errAgentScanIndex", func(t *testing.T) {
		t.Parallel()
		root := agentTree(t, nil)
		require.NoError(t, os.Remove(filepath.Join(root, miseFile)))
		require.ErrorIs(t, runAgentCheck(root, &bytes.Buffer{}, testAgentTools, testRoots, testRules, walkIndex), errAgentScanIndex)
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
			{path: "scripts/toolchain/versions/agenttools.go", mode: modeFile, body: []byte("rtk\n")},
		}
		got, err := scanAgentFiles(files, patterns, nil)
		require.NoError(t, err)
		assert.Equal(t, 2, got)
	})

	t.Run("当たった行を、ファイルと行で名指して errAgentToolUsed", func(t *testing.T) {
		t.Parallel()
		_, err := scanAgentFiles([]indexFile{{path: "a.mk", mode: modeFile, body: []byte("x\nrtk ls\n")}}, patterns, nil)
		require.ErrorIs(t, err, errAgentToolUsed)
		assert.Contains(t, err.Error(), "a.mk:2")
	})

	t.Run("symlink は errAgentScanLink", func(t *testing.T) {
		t.Parallel()
		_, err := scanAgentFiles([]indexFile{{path: "l", mode: modeSymlink, body: []byte("rtk")}}, patterns, nil)
		require.ErrorIs(t, err, errAgentScanLink)
	})

	t.Run("通常のファイルでない項目は errAgentScanIndex", func(t *testing.T) {
		t.Parallel()
		_, err := scanAgentFiles([]indexFile{{path: "sub", mode: modeGitlink}}, patterns, nil)
		require.ErrorIs(t, err, errAgentScanIndex)
	})

	t.Run("NUL を含む中身は errAgentScanBinary", func(t *testing.T) {
		t.Parallel()
		_, err := scanAgentFiles([]indexFile{{path: "b", mode: modeFile, body: []byte("\x00")}}, patterns, nil)
		require.ErrorIs(t, err, errAgentScanBinary)
	})

	t.Run("照らすものが残らなければ errAgentScanEmpty", func(t *testing.T) {
		t.Parallel()
		_, err := scanAgentFiles([]indexFile{{path: "c.md", mode: modeFile}}, patterns, nil)
		require.ErrorIs(t, err, errAgentScanEmpty)
	})

	t.Run("規則の正本のディレクトリの下は、拡張子を問わず照らさず数えない", func(t *testing.T) {
		t.Parallel()
		files := []indexFile{
			{path: "a.mk", mode: modeFile, body: []byte("x\n")},
			{path: "r/x.go", mode: modeFile, body: []byte("rtk\n")},
			{path: "r/run.sh", mode: modeFile, body: []byte("rtk\n")},
			{path: "r/l.jsonl", mode: modeSymlink},
			{path: "rx/y.txt", mode: modeFile, body: []byte("rtk\n")},
		}
		_, err := scanAgentFiles(files, patterns, []string{"r/"})
		require.ErrorIs(t, err, errAgentToolUsed)
		assert.Contains(t, err.Error(), "rx/y.txt:1")
		assert.NotContains(t, err.Error(), "r/x.go")
		assert.NotContains(t, err.Error(), "r/run.sh")
		got, err := scanAgentFiles(files[:4], patterns, []string{"r/"})
		require.NoError(t, err)
		assert.Equal(t, 1, got)
	})
}

// typedFile は、src を1つのパッケージの1つのファイルとして読み、規則の正本と同じ設定で型を調べます。
func typedFile(t *testing.T, src string) (*token.FileSet, *ast.File, *types.Info) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x.go", src, parser.SkipObjectResolution)
	require.NoError(t, err)
	info := newRuleInfo()
	conf := types.Config{Importer: newRuleImporter(), Error: func(error) {}}
	_, _ = conf.Check("p", fset, []*ast.File{f}, info)

	return fset, f, info
}

// exprOf は、src の関数 f の中の最初の式文の式を返します（型は typedFile で調べたもの）。
func exprOf(t *testing.T, body string) (ast.Expr, *types.Info) {
	t.Helper()
	_, f, info := typedFile(t, "package p\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"syscall\"\n)\n\nconst tool = \"rtk\"\n\nfunc f(v string, xs []string) {\n\t_ = "+body+"\n}\n")
	var e ast.Expr
	ast.Inspect(f, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok && e == nil {
			if id, ok := as.Lhs[0].(*ast.Ident); ok && id.Name == "_" {
				e = as.Rhs[0]
			}
		}

		return e == nil
	})
	require.NotNil(t, e)

	return e, info
}

// ruleIndex は、files を index の項目として並べます。
func ruleIndex(files map[string]string) []indexFile {
	var out []indexFile
	for p, b := range files {
		out = append(out, indexFile{path: p, mode: modeFile, body: []byte(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].path < out[j].path })

	return out
}

func Test_checkRuleDirs(t *testing.T) {
	t.Parallel()

	t.Run("本番の2つのディレクトリの中身は、本番の許可の一覧で通る", func(t *testing.T) {
		t.Parallel()
		n, err := checkRuleDirs(filepath.Join("..", "..", ".."), ruleScope{dirs: agentRuleDirs, allow: agentRuleExecAllow}, walkIndex, testNames, testPatterns)
		require.NoError(t, err)
		assert.Positive(t, n.goFiles)
		assert.Positive(t, n.textFiles, "scripts/agent/agent-hook/launch.sh を字句で照らす")
	})

	t.Run("本番の2つのディレクトリの中身は、許可の一覧が無ければ errAgentRuleDynamic", func(t *testing.T) {
		t.Parallel()
		_, err := checkRuleDirs(filepath.Join("..", "..", ".."), ruleScope{dirs: agentRuleDirs}, walkIndex, testNames, testPatterns)
		require.ErrorIs(t, err, errAgentRuleDynamic)
		for _, a := range agentRuleExecAllow {
			assert.Contains(t, err.Error(), a.file)
		}
	})

	t.Run("本番の許可の一覧は、規則の正本の中のファイルと関数を、理由とともに名指す", func(t *testing.T) {
		t.Parallel()
		require.Len(t, agentRuleExecAllow, 8)
		for _, a := range agentRuleExecAllow {
			assert.NotEmpty(t, a.fn)
			assert.NotEmpty(t, a.reason)
			assert.True(t, strings.HasPrefix(a.file, agentRuleDirs[0]) || strings.HasPrefix(a.file, agentRuleDirs[1]), a.file)
		}
	})

	t.Run("字句の当たりと起動の形の当たりを合わせて名指す", func(t *testing.T) {
		t.Parallel()
		read := func(_, p string) ([]indexFile, error) {
			return ruleIndex(map[string]string{
				p + "a.go":  "package a\n\nimport \"os/exec\"\n\nvar c = exec.Command(\"rtk\")\n",
				p + "b.sh":  "rtk ls\n",
				p + "c.txt": "x\n",
			}), nil
		}
		_, err := checkRuleDirs("", ruleScope{dirs: []string{"r/"}}, read, testNames, testPatterns)
		require.ErrorIs(t, err, errAgentRuleExt, "扱いを決めていない拡張子を先に落とす")

		read2 := func(_, p string) ([]indexFile, error) {
			return ruleIndex(map[string]string{
				p + "a.go": "package a\n\nimport \"os/exec\"\n\nvar c = exec.Command(\"rtk\")\n",
				p + "b.sh": "rtk ls\n",
			}), nil
		}
		_, err = checkRuleDirs("", ruleScope{dirs: []string{"r/"}}, read2, testNames, testPatterns)
		require.ErrorIs(t, err, errAgentToolUsed)
		assert.Contains(t, err.Error(), "r/a.go:5")
		assert.Contains(t, err.Error(), "r/b.sh:1")
	})

	t.Run("読み手が失敗すればそのエラー", func(t *testing.T) {
		t.Parallel()
		boom := xerrors.New("index の失敗")
		_, err := checkRuleDirs("", ruleScope{dirs: []string{"r/"}}, func(string, string) ([]indexFile, error) { return nil, boom }, testNames, testPatterns)
		require.ErrorIs(t, err, boom)
	})
}

func Test_classifyRuleFiles(t *testing.T) {
	t.Parallel()

	t.Run(".go を集め、.sh を字句で照らし、data を飛ばす", func(t *testing.T) {
		t.Parallel()
		files := []indexFile{
			{path: "r/a.go", mode: modeFile, body: []byte("package a\n")},
			{path: "r/run.sh", mode: modeExec, body: []byte("x\nrtk ls\n")},
			{path: "r/x.rules", mode: modeFile, body: []byte("rtk\n")},
			{path: "r/testdata/y.txt", mode: modeFile, body: []byte("rtk\n")},
		}
		gos, texts, hits, err := classifyRuleFiles(files, testPatterns)
		require.NoError(t, err)
		assert.Equal(t, files[:1], gos)
		assert.Equal(t, 1, texts)
		assert.Equal(t, []string{"r/run.sh:2"}, hits)
	})

	for name, tc := range map[string]struct {
		f    indexFile
		want error
	}{
		"symlink":     {f: indexFile{path: "r/l.jsonl", mode: modeSymlink}, want: errAgentScanLink},
		"gitlink":     {f: indexFile{path: "r/sub", mode: modeGitlink}, want: errAgentScanIndex},
		"知らない拡張子":     {f: indexFile{path: "r/x.yaml", mode: modeFile}, want: errAgentRuleExt},
		"NUL を含む .sh": {f: indexFile{path: "r/x.sh", mode: modeFile, body: []byte("\x00")}, want: errAgentScanBinary},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, _, _, err := classifyRuleFiles([]indexFile{tc.f}, testPatterns)
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func Test_regularFile(t *testing.T) {
	t.Parallel()

	require.NoError(t, regularFile(indexFile{path: "a", mode: modeFile}))
	require.NoError(t, regularFile(indexFile{path: "a", mode: modeExec}))
	require.ErrorIs(t, regularFile(indexFile{path: "a", mode: modeSymlink}), errAgentScanLink)
	err := regularFile(indexFile{path: "a/sub", mode: modeGitlink})
	require.ErrorIs(t, err, errAgentScanIndex)
	assert.Contains(t, err.Error(), "a/sub")
}

func Test_ruleFileKind(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		path string
		want ruleKind
	}{
		{path: "r/a.go", want: ruleGo},
		{path: "r/a_test.go", want: ruleGo},
		{path: "r/x.rules", want: ruleData},
		{path: "r/x.jsonl", want: ruleData},
		{path: "r/testdata/a/Makefile", want: ruleData},
		{path: "r/testdata/b.go", want: ruleData},
		{path: "r/launch.sh", want: ruleText},
	} {
		t.Run(tc.path, func(t *testing.T) {
			t.Parallel()
			got, err := ruleFileKind(tc.path)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
	for _, p := range []string{"r/x.yaml", "r/Makefile", "r/README.md", "r/mytestdata/x.txt"} {
		t.Run(p, func(t *testing.T) {
			t.Parallel()
			_, err := ruleFileKind(p)
			require.ErrorIs(t, err, errAgentRuleExt)
			assert.Contains(t, err.Error(), p)
		})
	}
}

func Test_inspectRuleGo(t *testing.T) {
	t.Parallel()

	t.Run("パッケージごとに型を調べ、別のファイルの定数を解く", func(t *testing.T) {
		t.Parallel()
		got, err := inspectRuleGo(ruleIndex(map[string]string{
			"a/c.go":      "package a\n\nconst tool = \"rtk\"\n",
			"a/r.go":      "package a\n\nimport \"os/exec\"\n\nvar c = exec.Command(tool)\n",
			"b/r.go":      "package b\n\nimport \"os/exec\"\n\nconst tool = \"git\"\n\nvar c = exec.Command(tool)\n",
			"a/x_test.go": "package a_test\n\nimport \"os/exec\"\n\nconst tool = \"git\"\n\nvar c = exec.Command(tool)\n",
		}), testNames)
		require.NoError(t, err)
		assert.Equal(t, []ruleFinding{{file: "a/r.go", line: 5, used: true}}, got)
	})

	t.Run("読めない .go は errAgentRuleParse", func(t *testing.T) {
		t.Parallel()
		_, err := inspectRuleGo(ruleIndex(map[string]string{"a/bad.go": "package\n"}), testNames)
		require.ErrorIs(t, err, errAgentRuleParse)
		assert.Contains(t, err.Error(), "a/bad.go")
	})

	t.Run(".go が無ければ0件", func(t *testing.T) {
		t.Parallel()
		got, err := inspectRuleGo(nil, testNames)
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}

func Test_checkRulePackage(t *testing.T) {
	t.Parallel()

	parse := func(t *testing.T, fset *token.FileSet, src string) *ast.File {
		t.Helper()
		f, err := parser.ParseFile(fset, "a/x.go", src, parser.SkipObjectResolution)
		require.NoError(t, err)

		return f
	}

	t.Run("型の誤り（読めない依存）があっても照らす", func(t *testing.T) {
		t.Parallel()
		fset := token.NewFileSet()
		f := parse(t, fset, "package a\n\nimport (\n\t\"os/exec\"\n\t\"example.com/x\"\n)\n\nvar c = exec.Command(\"rtk\", x.Y)\n")
		got, err := checkRulePackage(fset, []*ast.File{f}, map[*ast.File]string{f: "a/x.go"}, newRuleImporter(), testNames)
		require.NoError(t, err)
		assert.Equal(t, []ruleFinding{{file: "a/x.go", line: 8, used: true}}, got)
	})

	t.Run("起動する関数のパッケージを読めなければ errAgentRuleTypes", func(t *testing.T) {
		t.Parallel()
		fset := token.NewFileSet()
		f := parse(t, fset, "package a\n\nimport \"os/exec\"\n\nvar c = exec.Command(\"git\")\n")
		imp := &ruleImporter{std: failingImporter{}, fakes: map[string]*types.Package{}}
		_, err := checkRulePackage(fset, []*ast.File{f}, map[*ast.File]string{f: "a/x.go"}, imp, testNames)
		require.ErrorIs(t, err, errAgentRuleTypes)
		assert.Contains(t, err.Error(), "os/exec")
	})
}

// failingImporter は、どの import も読めない Importer。
type failingImporter struct{}

func (failingImporter) Import(p string) (*types.Package, error) {
	return nil, xerrors.Newf("読めない: %s", p)
}

func Test_newRuleImporter(t *testing.T) {
	t.Parallel()

	imp := newRuleImporter()
	pkg, err := imp.Import("os/exec")
	require.NoError(t, err)
	assert.NotNil(t, pkg.Scope().Lookup("Command"), "起動する関数のパッケージは本物を読む")
	assert.Empty(t, imp.failed)
}

func Test_ruleImporter_Import(t *testing.T) {
	t.Parallel()

	t.Run("起動する関数のパッケージでないものは、読まずに空のパッケージを返す", func(t *testing.T) {
		t.Parallel()
		imp := &ruleImporter{std: failingImporter{}, fakes: map[string]*types.Package{}}
		pkg, err := imp.Import("scripts/lib/xerrors")
		require.NoError(t, err)
		assert.Equal(t, "xerrors", pkg.Name())
		again, err := imp.Import("scripts/lib/xerrors")
		require.NoError(t, err)
		assert.Same(t, pkg, again)
		assert.Empty(t, imp.failed)
	})

	t.Run("起動する関数のパッケージを読めなければ、記録して空のパッケージを返す", func(t *testing.T) {
		t.Parallel()
		imp := &ruleImporter{std: failingImporter{}, fakes: map[string]*types.Package{}}
		pkg, err := imp.Import("syscall")
		require.NoError(t, err)
		assert.Nil(t, pkg.Scope().Lookup("Exec"))
		require.Len(t, imp.failed, 1)
		assert.Contains(t, imp.failed[0], "syscall")
	})
}

func Test_newRuleInfo(t *testing.T) {
	t.Parallel()

	info := newRuleInfo()
	assert.NotNil(t, info.Types)
	assert.NotNil(t, info.Uses)
	assert.NotNil(t, info.Defs)
	assert.NotNil(t, info.Selections)
}

func Test_fileExecFindings(t *testing.T) {
	t.Parallel()

	const head = "package p\n\nimport (\n\t\"os\"\n\t\"os/exec\"\n\t\"path/filepath\"\n\t\"syscall\"\n)\n\n// 使わない import は型の誤りで、落とさない。\n\nconst tool = \"rtk\"\n\nconst script = \"rtk ls\"\n\n"
	// 本文は 16 行目から。
	for _, tc := range []struct {
		name, body string
		used       bool
		why        string
	}{
		{name: "literal の名前", body: "func f() { _ = exec.Command(\"rtk\") }", used: true},
		{name: "パスつきの名前", body: "func f() { _ = exec.Command(\"/usr/local/bin/rtk\", \"ls\") }", used: true},
		{name: "定数の名前", body: "func f() { _ = exec.Command(tool) }", used: true},
		{name: "string の変換", body: "const t2 = string(\"rt\" + \"k\")\n\nfunc f() { _ = exec.Command(t2) }", used: true},
		{name: "CommandContext の名前", body: "func f() { _ = exec.CommandContext(nil, \"rtk\") }", used: true},
		{name: "括弧で包んだ呼び先", body: "func f() { _ = (exec.Command)(\"rtk\") }", used: true},
		{name: "LookPath", body: "func f() { _, _ = exec.LookPath(\"rtk\") }", used: true},
		{name: "syscall.Exec のプログラム", body: "func f() { _ = syscall.Exec(\"/bin/rtk\", nil, nil) }", used: true},
		{name: "syscall.Exec の argv[0] だけ", body: "func f() { _ = syscall.Exec(\"/bin/echo\", []string{\"rtk\"}, nil) }"},
		{name: "os.StartProcess のプログラム", body: "func f() { _, _ = os.StartProcess(\"rtk\", nil, nil) }", used: true},
		{name: "os.StartProcess の argv[0] だけ", body: "func f() { _, _ = os.StartProcess(\"/bin/echo\", []string{\"rtk\"}, nil) }"},
		{name: "syscall.Exec のシェルの argv[1:]", body: "func f() { _ = syscall.Exec(\"/bin/sh\", []string{\"sh\", \"-c\", \"rtk ls\"}, nil) }", used: true},
		{name: "sh -c の本文", body: "func f() { _ = exec.Command(\"sh\", \"-c\", \"x && rtk ls\") }", used: true},
		{name: "sh -c rtk", body: "func f() { _ = exec.Command(\"sh\", \"-c\", \"rtk\") }", used: true},
		{name: "sh rtk（スクリプトのファイル）", body: "func f() { _ = exec.Command(\"sh\", \"rtk\") }"},
		{name: "sh -c true rtk（位置引数）", body: "func f() { _ = exec.Command(\"sh\", \"-c\", \"true\", \"rtk\") }"},
		{name: "本文の echo の引数", body: "func f() { _ = exec.Command(\"sh\", \"-c\", \"echo rtk\") }"},
		{name: "本文の引用で割ったコマンド語", body: "func f() { _ = exec.Command(\"sh\", \"-c\", `r\"t\"k ls`) }", used: true},
		{name: "本文のパイプの後ろ", body: "func f() { _ = exec.Command(\"bash\", \"-ec\", \"echo x | rtk\") }", used: true},
		{name: "-o の値の後ろの -c", body: "func f() { _ = exec.Command(\"bash\", \"-o\", \"pipefail\", \"-c\", \"rtk\") }", used: true},
		{name: "zsh -c の添字つき slice", body: "func f() { _ = exec.Command(\"zsh\", []string{1: \"rtk ls\", 0: \"-c\"}...) }", used: true},
		{name: "sh -c の定数の本文", body: "func f() { _ = exec.Command(\"sh\", \"-c\", script) }", used: true},
		{name: "sh -c の実行時の本文", body: "func f(command string) { _ = exec.Command(\"sh\", \"-c\", command) }", why: "-c の本文"},
		{name: "sh -c の連結で組む実行時の本文", body: "func f(code string) { _ = exec.Command(\"sh\", \"-c\", \"exit \"+code) }", why: "-c の本文"},
		{name: "シェルの slice の変数", body: "func f() { args := []string{\"-c\", \"rtk ls\"}; _ = exec.Command(\"sh\", args...) }", why: "シェルの引数"},
		{name: "シェルの option が実行時に決まる", body: "func f(o string) { _ = exec.Command(\"sh\", o, \"rtk\") }", why: "シェルの option"},
		{name: "本文を shell として読めない", body: "func f() { _ = exec.Command(\"sh\", \"-c\", \"if then (\") }", why: "shell として読めません"},
		{name: "シェルでない名前の実行時の引数", body: "func f(xs []string) { _ = exec.Command(\"git\", append([]string{\"-c\"}, xs...)...) }"},
		{name: "ほかの名前", body: "func f() { _ = exec.Command(\"git\", \"rtk\") }"},
		{name: "名前の一部", body: "func f() { _ = exec.Command(\"artk\") }"},
		{name: "定数と同じ名前の引数", body: "func f(tool string) { _ = exec.Command(tool) }", why: "起動する名前"},
		{name: "定数を隠すローカルの変数", body: "func f() { tool := os.Getenv(\"X\"); _ = exec.Command(tool) }", why: "起動する名前"},
		{name: "定数を隠すローカルの定数", body: "func f() { const tool = \"git\"; _ = exec.Command(tool) }"},
		{name: "実行時に決まる名前", body: "func f() { _ = exec.Command(os.Args[0]) }", why: "起動する名前"},
		{name: "filepath.Join の名前", body: "func f(d string) { _ = exec.Command(filepath.Join(d, \"x\")) }", why: "起動する名前"},
		{name: "呼び出しの外の参照", body: "func f() { start := exec.Command; _ = start }", why: "呼び出しの外"},
		{name: "exec.Cmd の Path", body: "func f() { _ = (&exec.Cmd{Path: \"/usr/bin/rtk\"}).Run() }", used: true},
		{name: "exec.Cmd の実行時の Path", body: "func f(p string) { _ = &exec.Cmd{Path: p} }", why: "起動する名前"},
		{name: "exec.Cmd のシェルの Args", body: "func f() { _ = exec.Cmd{Path: \"/bin/sh\", Args: []string{\"sh\", \"-c\", \"rtk\"}} }", used: true},
		{name: "exec.Cmd の Args[0] だけ", body: "func f() { _ = exec.Cmd{Path: \"/bin/echo\", Args: []string{\"rtk\"}} }"},
		{name: "exec.Cmd の Path の代入", body: "func f(c *exec.Cmd) { c.Path = \"/bin/rtk\" }", used: true},
		{name: "Path の無い exec.Cmd", body: "func f() { _ = exec.Cmd{Dir: \"/\"} }"},
		{name: "起動でない呼び出し", body: "func f() { _ = filepath.Join(\"rtk\") }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fset, f, info := typedFile(t, head+tc.body+"\n")
			got := fileExecFindings(fset, "p/x.go", f, info, testNames)
			switch {
			case tc.used:
				require.Len(t, got, 1)
				assert.Equal(t, ruleFinding{file: "p/x.go", line: got[0].line, fn: got[0].fn, used: true}, got[0])
				assert.GreaterOrEqual(t, got[0].line, 16)
			case tc.why != "":
				require.Len(t, got, 1)
				assert.False(t, got[0].used)
				assert.Contains(t, got[0].why, tc.why)
			default:
				assert.Empty(t, got)
			}
		})
	}

	t.Run("囲む関数の名前を、関数リテラルの中でも宣言の名前で持つ", func(t *testing.T) {
		t.Parallel()
		fset, f, info := typedFile(t, head+"func outer() {\n\trun := func(p string) { _ = exec.Command(p) }\n\trun(\"x\")\n}\n\nvar top = exec.Command(\"rtk\")\n")
		got := fileExecFindings(fset, "p/x.go", f, info, testNames)
		require.Len(t, got, 2)
		assert.Equal(t, "outer", got[0].fn)
		assert.Equal(t, 17, got[0].line)
		assert.Equal(t, ruleFinding{file: "p/x.go", line: 21, used: true}, got[1])
	})

	t.Run("dot import の形", func(t *testing.T) {
		t.Parallel()
		fset, f, info := typedFile(t, "package p\n\nimport . \"os/exec\"\n\nvar c = Command(\"rtk\")\n")
		assert.Equal(t, []ruleFinding{{file: "p/x.go", line: 5, used: true}}, fileExecFindings(fset, "p/x.go", f, info, testNames))
	})

	t.Run("別名の import と、それを隠すローカルの名前", func(t *testing.T) {
		t.Parallel()
		fset, f, info := typedFile(t, "package p\n\nimport ex \"os/exec\"\n\nvar c = ex.Command(\"rtk\")\n\ntype T struct{}\n\nfunc (T) Command(string) {}\n\nfunc g() { ex := T{}; ex.Command(\"rtk\") }\n")
		assert.Equal(t, []ruleFinding{{file: "p/x.go", line: 5, used: true}}, fileExecFindings(fset, "p/x.go", f, info, testNames))
	})
}

func Test_execCallees(t *testing.T) {
	t.Parallel()

	_, f, _ := typedFile(t, "package p\n\nimport \"os/exec\"\n\nfunc f() {\n\t_ = exec.Command(\"a\")\n\t_ = (exec.Command)(\"b\")\n\tstart := exec.Command\n\t_ = start\n}\n")
	got := execCallees(f)
	var names []string
	for id := range got {
		names = append(names, id.Name)
	}
	sort.Strings(names)
	assert.Equal(t, []string{"Command", "Command"}, names, "呼び先の2つだけ。値としての参照は入れない")
}

func Test_execFuncIdent(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		expr, want string
	}{
		{expr: "exec.Command", want: "Command"},
		{expr: "(exec.Command)", want: "Command"},
		{expr: "((Command))", want: "Command"},
		{expr: "f()"},
		{expr: "xs[0]"},
	} {
		t.Run(tc.expr, func(t *testing.T) {
			t.Parallel()
			e, err := parser.ParseExpr(tc.expr)
			require.NoError(t, err)
			id := execFuncIdent(e)
			if tc.want == "" {
				assert.Nil(t, id)

				return
			}
			require.NotNil(t, id)
			assert.Equal(t, tc.want, id.Name)
		})
	}
}

func Test_execSpecOfObj(t *testing.T) {
	t.Parallel()

	imp := newRuleImporter()
	execPkg, err := imp.Import("os/exec")
	require.NoError(t, err)
	spec, ok := execSpecOfObj(execPkg.Scope().Lookup("CommandContext"))
	require.True(t, ok)
	assert.Equal(t, execSpec{name: 1, argv: 2}, spec)

	_, ok = execSpecOfObj(execPkg.Scope().Lookup("ErrNotFound"))
	assert.False(t, ok, "関数でない")
	_, ok = execSpecOfObj(nil)
	assert.False(t, ok)
	other := types.NewPackage("example.com/exec", "exec")
	_, ok = execSpecOfObj(types.NewFunc(token.NoPos, other, "Command", types.NewSignatureType(nil, nil, nil, nil, nil, false)))
	assert.False(t, ok, "同じ名前でも別のパッケージ")
	cmd := execPkg.Scope().Lookup("Cmd").Type()
	run, _, _ := types.LookupFieldOrMethod(types.NewPointer(cmd), true, execPkg, "Run")
	_, ok = execSpecOfObj(run)
	assert.False(t, ok, "メソッドは対象外")
}

func Test_execNodeVerdicts(t *testing.T) {
	t.Parallel()

	_, f, info := typedFile(t, "package p\n\nimport \"os/exec\"\n\nfunc f(c *exec.Cmd) {\n\t_ = exec.Command(\"rtk\")\n\t_ = exec.Cmd{Path: \"rtk\"}\n\tc.Path, c.Dir = \"rtk\", \"/\"\n\tstart := exec.Command\n\t_ = start\n}\n")
	callees := execCallees(f)
	var used, dynamic int
	ast.Inspect(f, func(n ast.Node) bool {
		for _, v := range execNodeVerdicts(n, callees, info, testNames) {
			if v.used {
				used++
			} else {
				dynamic++
			}
		}

		return true
	})
	assert.Equal(t, 3, used, "呼び出し・Cmd の literal・Path の代入")
	assert.Equal(t, 1, dynamic, "値としての参照")
}

func Test_callExecArgs(t *testing.T) {
	t.Parallel()

	values := func(info *types.Info, es []ast.Expr) []string {
		var out []string
		for _, e := range es {
			v, ok := stringValue(e, info)
			if !ok {
				v = "?"
			}
			out = append(out, v)
		}

		return out
	}
	for _, tc := range []struct {
		body, prog string
		args       []string
		known      bool
	}{
		{body: `exec.Command("a", "b", "c")`, prog: "a", args: []string{"b", "c"}, known: true},
		{body: `exec.CommandContext(nil, "a", "b")`, prog: "a", args: []string{"b"}, known: true},
		{body: `exec.Command("a", []string{"b", "c"}...)`, prog: "a", args: []string{"b", "c"}, known: true},
		{body: `exec.Command("a", []string{2: "c", 0: "b"}...)`, prog: "a", args: []string{"b", "", "c"}, known: true},
		{body: `exec.Command("a", xs...)`, prog: "a", known: false},
		{body: `exec.Command("a", v)`, prog: "a", args: []string{"?"}, known: true},
		{body: `exec.LookPath("a")`, prog: "a", known: true},
		{body: `syscall.Exec("/p", []string{"a", "b"}, nil)`, prog: "/p", args: []string{"b"}, known: true},
		{body: `syscall.Exec("/p", xs, nil)`, prog: "/p", known: false},
		{body: `os.StartProcess("/p", []string{}, nil)`, prog: "/p", known: true},
	} {
		t.Run(tc.body, func(t *testing.T) {
			t.Parallel()
			e, info := exprOf(t, tc.body)
			call, ok := e.(*ast.CallExpr)
			require.True(t, ok)
			spec, ok := execSpecOfObj(info.Uses[execFuncIdent(call.Fun)])
			require.True(t, ok)
			prog, args, known := callExecArgs(call, spec, info)
			v, _ := stringValue(prog, info)
			assert.Equal(t, tc.prog, v)
			assert.Equal(t, tc.args, values(info, args))
			assert.Equal(t, tc.known, known)
		})
	}
}

func Test_cmdLiteralArgs(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		body, prog  string
		nargs       int
		known, isOK bool
	}{
		{body: `exec.Cmd{Path: "/p", Args: []string{"a", "b"}}`, prog: "/p", nargs: 1, known: true, isOK: true},
		{body: `exec.Cmd{Path: "/p"}`, prog: "/p", known: true, isOK: true},
		{body: `exec.Cmd{Path: "/p", Args: xs}`, prog: "/p", known: false, isOK: true},
		{body: `exec.Cmd{Dir: "/"}`},
		{body: `[]string{"a"}`},
	} {
		t.Run(tc.body, func(t *testing.T) {
			t.Parallel()
			e, info := exprOf(t, tc.body)
			lit, ok := e.(*ast.CompositeLit)
			require.True(t, ok)
			prog, args, known, ok := cmdLiteralArgs(lit, info)
			assert.Equal(t, tc.isOK, ok)
			if !tc.isOK {
				return
			}
			v, _ := stringValue(prog, info)
			assert.Equal(t, tc.prog, v)
			assert.Len(t, args, tc.nargs)
			assert.Equal(t, tc.known, known)
		})
	}
}

func Test_cmdPathAssign(t *testing.T) {
	t.Parallel()

	_, f, info := typedFile(t, "package p\n\nimport \"os/exec\"\n\ntype T struct{ Path string }\n\nfunc f(c *exec.Cmd, d exec.Cmd, t T) {\n\tc.Path, c.Dir = \"a\", \"/\"\n\td.Path = \"b\"\n\tt.Path = \"c\"\n\tc.Path, d.Path = g()\n}\n\nfunc g() (string, string) { return \"\", \"\" }\n")
	var got []string
	ast.Inspect(f, func(n ast.Node) bool {
		if as, ok := n.(*ast.AssignStmt); ok {
			for _, e := range cmdPathAssign(as, info) {
				v, _ := stringValue(e, info)
				got = append(got, v)
			}
		}

		return true
	})
	assert.Equal(t, []string{"a", "b"}, got, "exec.Cmd の Path だけ。多値の代入は右辺を対にできないので見ない")
}

func Test_isExecCmd(t *testing.T) {
	t.Parallel()

	imp := newRuleImporter()
	execPkg, err := imp.Import("os/exec")
	require.NoError(t, err)
	cmd := execPkg.Scope().Lookup("Cmd").Type()
	assert.True(t, isExecCmd(cmd))
	assert.True(t, isExecCmd(types.NewPointer(cmd)))
	assert.False(t, isExecCmd(nil))
	assert.False(t, isExecCmd(types.Typ[types.String]))
	other := types.NewNamed(types.NewTypeName(token.NoPos, types.NewPackage("example.com/exec", "exec"), "Cmd", nil), types.NewStruct(nil, nil), nil)
	assert.False(t, isExecCmd(other))
}

func Test_sliceElems(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		body string
		want []string
		ok   bool
	}{
		{body: `[]string{"a", "b"}`, want: []string{"a", "b"}, ok: true},
		{body: `([]string{"a"})`, want: []string{"a"}, ok: true},
		{body: `[]string{1: "b", 0: "a"}`, want: []string{"a", "b"}, ok: true},
		{body: `[]string{2: "c", "d"}`, want: []string{"", "", "c", "d"}, ok: true},
		{body: `[]string{}`, ok: true},
		{body: `xs`},
		{body: `append(xs, "a")`},
	} {
		t.Run(tc.body, func(t *testing.T) {
			t.Parallel()
			e, info := exprOf(t, tc.body)
			got, ok := sliceElems(e, info)
			assert.Equal(t, tc.ok, ok)
			var vals []string
			for _, g := range got {
				v, _ := stringValue(g, info)
				vals = append(vals, v)
			}
			assert.Equal(t, tc.want, vals)
		})
	}
}

func Test_stringValue(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		body, want string
		ok         bool
	}{
		{body: `"rtk"`, want: "rtk", ok: true},
		{body: "`rtk`", want: "rtk", ok: true},
		{body: `("rtk")`, want: "rtk", ok: true},
		{body: `tool`, want: "rtk", ok: true},
		{body: `"r" + "tk"`, want: "rtk", ok: true},
		{body: `string("rtk")`, want: "rtk", ok: true},
		{body: `v`},
		{body: `os.Args[0]`},
		{body: `1`},
	} {
		t.Run(tc.body, func(t *testing.T) {
			t.Parallel()
			e, info := exprOf(t, tc.body)
			got, ok := stringValue(e, info)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("添字の欠けた要素（nil）は空の文字列", func(t *testing.T) {
		t.Parallel()
		got, ok := stringValue(nil, newRuleInfo())
		assert.True(t, ok)
		assert.Empty(t, got)
	})
}

func Test_judgeExec(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		body, why string
		used      bool
	}{
		{body: `exec.Command("rtk")`, used: true},
		{body: `exec.Command("git", "rtk")`},
		{body: `exec.Command("/bin/sh", "-c", "rtk ls")`, used: true},
		{body: `exec.Command("/bin/sh", "-c", "echo rtk")`},
		{body: `exec.Command("sh", xs...)`, why: "シェルの引数"},
		{body: `exec.Command("sh", "-c", v)`, why: "-c の本文"},
		{body: `exec.Command("sh", "-c", "if then (")`, why: "shell として読めません"},
		{body: `exec.Command(v)`, why: "起動する名前"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			t.Parallel()
			e, info := exprOf(t, tc.body)
			call, ok := e.(*ast.CallExpr)
			require.True(t, ok)
			spec, ok := execSpecOfObj(info.Uses[execFuncIdent(call.Fun)])
			require.True(t, ok)
			prog, args, known := callExecArgs(call, spec, info)
			got := judgeExec(call.Pos(), prog, args, known, info, testNames)
			switch {
			case tc.used:
				assert.Equal(t, []execVerdict{{pos: call.Pos(), used: true}}, got)
			case tc.why != "":
				require.Len(t, got, 1)
				assert.False(t, got[0].used)
				assert.Contains(t, got[0].why, tc.why)
			default:
				assert.Empty(t, got)
			}
		})
	}

	t.Run("名前の引数が無ければ、静的に決まらない", func(t *testing.T) {
		t.Parallel()
		got := judgeExec(7, nil, nil, true, newRuleInfo(), testNames)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].why, "起動する名前")
	})
}

func Test_shellBody(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		body, want, why string
		found           bool
	}{
		{body: `exec.Command("sh", "-c", "rtk", "x")`, want: "rtk", found: true},
		{body: `exec.Command("sh", "-e", "-c", "a")`, want: "a", found: true},
		{body: `exec.Command("sh", "-o", "pipefail", "-c", "a")`, want: "a", found: true},
		{body: `exec.Command("sh", "+e", "-xc", "a")`, want: "a", found: true},
		{body: `exec.Command("sh", "script.sh", "-c", "a")`},
		{body: `exec.Command("sh", "-c")`},
		{body: `exec.Command("sh", "-c", v)`, why: "-c の本文"},
		{body: `exec.Command("sh", v, "-c", "a")`, why: "シェルの option"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			t.Parallel()
			e, info := exprOf(t, tc.body)
			call, ok := e.(*ast.CallExpr)
			require.True(t, ok)
			body, found, why := shellBody(call.Args[1:], info)
			assert.Equal(t, tc.want, body)
			assert.Equal(t, tc.found, found)
			assert.Contains(t, why, tc.why)
			if tc.why == "" {
				assert.Empty(t, why)
			}
		})
	}
}

func Test_shellBodyHit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		body string
		hit  bool
	}{
		{body: "rtk", hit: true},
		{body: "rtk ls", hit: true},
		{body: "true; rtk", hit: true},
		{body: "a && rtk", hit: true},
		{body: "a || rtk", hit: true},
		{body: "a | rtk", hit: true},
		{body: `r"t"k ls`, hit: true},
		{body: "/usr/bin/rtk", hit: true},
		{body: "exec rtk ls", hit: true},
		{body: "command rtk", hit: true},
		{body: "echo rtk"},
		{body: "git rtk"},
		{body: "x-rtk"},
		{body: "$X ls"},
		{body: "exec"},
	} {
		t.Run(tc.body, func(t *testing.T) {
			t.Parallel()
			got, err := shellBodyHit(tc.body, testNames)
			require.NoError(t, err)
			assert.Equal(t, tc.hit, got)
		})
	}

	t.Run("shell として読めなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := shellBodyHit("if then (", testNames)
		require.Error(t, err)
	})
}

func Test_splitRuleFindings(t *testing.T) {
	t.Parallel()

	findings := []ruleFinding{
		{file: "r/a.go", line: 3, used: true},
		{file: "r/b.go", line: 4, fn: "run", why: "起動する名前が静的に決まりません"},
		{file: "r/b.go", line: 9, fn: "other", why: "起動する名前が静的に決まりません"},
	}

	t.Run("起動の当たりと静的に決まらないものを分け、許可に当たるものを外す", func(t *testing.T) {
		t.Parallel()
		used, dynamic, err := splitRuleFindings(findings, []ruleExecAllow{{file: "r/b.go", fn: "run", reason: "x"}})
		require.NoError(t, err)
		assert.Equal(t, []string{"r/a.go:3"}, used)
		require.Len(t, dynamic, 1)
		assert.Contains(t, dynamic[0], "r/b.go:9")
		assert.Contains(t, dynamic[0], "other")
	})

	t.Run("許可は起動の当たりを外さない", func(t *testing.T) {
		t.Parallel()
		used, _, err := splitRuleFindings(findings[:1], []ruleExecAllow{{file: "r/a.go", fn: "", reason: "x"}})
		require.ErrorIs(t, err, errAgentRuleAllowStale)
		assert.Nil(t, used)
	})

	t.Run("当たらない許可は、名指して errAgentRuleAllowStale", func(t *testing.T) {
		t.Parallel()
		_, _, err := splitRuleFindings(findings, []ruleExecAllow{{file: "r/b.go", fn: "run", reason: "x"}, {file: "r/c.go", fn: "f", reason: "y"}})
		require.ErrorIs(t, err, errAgentRuleAllowStale)
		assert.Contains(t, err.Error(), "r/c.go")
	})
}

func Test_underDirs(t *testing.T) {
	t.Parallel()

	dirs := []string{"a/", "b/c/"}
	assert.True(t, underDirs("a/x", dirs))
	assert.True(t, underDirs("b/c/d/e", dirs))
	assert.False(t, underDirs("ax/y", dirs), "前方一致する隣のディレクトリ")
	assert.False(t, underDirs("b/x", dirs))
	assert.False(t, underDirs("a/x", nil))
}

func Test_dropArgv0(t *testing.T) {
	t.Parallel()

	a, b := &ast.Ident{Name: "a"}, &ast.Ident{Name: "b"}
	assert.Equal(t, []ast.Expr{b}, dropArgv0([]ast.Expr{a, b}))
	assert.Empty(t, dropArgv0([]ast.Expr{a}))
	assert.Nil(t, dropArgv0(nil))
}
