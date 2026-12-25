package main

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/checktriggers"
	"scripts/lib/testenv"
)

func TestMain(m *testing.M) { os.Exit(testenv.RunGitIsolated(m)) }

const (
	checks   = `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": ["x/**", ".github/workflows/a.yaml"], "scope": "tree", "required": true}, {"name": "b", "workflow": "b.yaml", "paths": [], "scope": "tree", "required": true}]}`
	branches = `{"deploy": [{"branch": "production", "env": "prd", "from": ["release/"], "release_base": true}], "lines": {"release": "release/", "hotfix": "hotfix/"}, "line_version": "v<major>.<minor>.<patch>", "revert": "revert/"}`
	workflow = "name: X\n\non:\n  workflow_call:\n\njobs:\n  a: {}\n"
	wfA      = ".github/workflows/a.yaml"
	wfB      = ".github/workflows/b.yaml"
)

// tree は、2つの検査の宣言と印の無い workflow を root に置きます。files で上書きする（空なら置かない）。
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	all := map[string]string{checksdecl.File: checks, branchdecl.File: branches, wfA: workflow, wfB: workflow}
	for k, v := range files {
		all[k] = v
	}
	for k, v := range all {
		if v == "" {
			continue
		}
		p := filepath.Join(root, k)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(v), 0o644))
	}
	return root
}

func read(t *testing.T, root, file string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, file))
	require.NoError(t, err)
	return string(b)
}

func list(files ...string) listFunc {
	return func(string) ([]string, error) { return files, nil }
}

func Test_run(t *testing.T) {
	t.Parallel()

	for name, args := range map[string][]string{"引数が無い": nil, "知らないサブコマンド": {"x"}, "余分な引数": {"apply", "x"}} {
		t.Run(name+"なら usage で失敗する", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, run(args, t.TempDir(), list("f"), &bytes.Buffer{}), errUsage)
		})
	}

	t.Run("apply の後は check が通り、2度目の apply は何も書き換えない", func(t *testing.T) {
		t.Parallel()
		root := tree(t, nil)
		var out bytes.Buffer
		require.NoError(t, run([]string{"apply"}, root, list("x/f"), &out))
		require.NoError(t, run([]string{"check"}, root, list("x/f", "x"), &out))
		require.NoError(t, run([]string{"apply"}, root, list("x/f"), &out))
		assert.Equal(t, "✅ check-triggers: workflow 2 件を確かめ、2 件を書き換えました\n"+
			"✅ check-triggers: workflow 2 件の起動条件が宣言と一致し、ファイル 2 件で paths の判定が一致しました\n"+
			"✅ check-triggers: workflow 2 件を確かめ、0 件を書き換えました\n", out.String())
		assert.Contains(t, read(t, root, wfA), "    paths:\n      - 'x'\n      - 'x/**'\n      - '.github/workflows/a.yaml'\n")
	})

	t.Run("起動しない検査の、GitHub へ写せない paths では、apply も check も失敗しない", func(t *testing.T) {
		t.Parallel()
		deploy := `{"name": "d", "workflow": "d.yaml", "paths": ["env/?.tf"], "bases": ["deploy"], "scope": "change", "required": true}, `
		root := tree(t, map[string]string{checksdecl.File: strings.Replace(checks, `{"name": "a"`, deploy+`{"name": "a"`, 1)})
		require.NoError(t, run([]string{"apply"}, root, list("f"), &bytes.Buffer{}))
		require.NoError(t, run([]string{"check"}, root, list("f"), &bytes.Buffer{}))
	})

	t.Run("線への push だけで起動する検査の paths は、GitHub へ写せなくても失敗せず、push に写さない", func(t *testing.T) {
		t.Parallel()
		deploy := `{"name": "d", "workflow": "d.yaml", "paths": ["env/?.tf"], "bases": ["deploy"], "scope": "tree", "required": true}, `
		wfD := ".github/workflows/d.yaml"
		root := tree(t, map[string]string{wfD: workflow, checksdecl.File: strings.Replace(checks, `{"name": "a"`, deploy+`{"name": "a"`, 1)})
		require.NoError(t, run([]string{"apply"}, root, list("f"), &bytes.Buffer{}))
		require.NoError(t, run([]string{"check"}, root, list("f"), &bytes.Buffer{}))
		got := read(t, root, wfD)
		assert.Contains(t, got, "  # check-triggers:begin\n  push:\n    branches:\n      - 'release/**'\n      - 'hotfix/**'\n  # check-triggers:end\n")
	})

	for name, tc := range map[string]struct {
		files map[string]string
		want  error
	}{
		"検査の宣言が無い":     {map[string]string{checksdecl.File: ""}, fs.ErrNotExist},
		"検査の宣言を解釈できない": {map[string]string{checksdecl.File: "{"}, checksdecl.ErrDecl},
		"分岐の宣言が無い":     {map[string]string{branchdecl.File: ""}, fs.ErrNotExist},
		"分岐の宣言を解釈できない": {map[string]string{branchdecl.File: "{"}, branchdecl.ErrDeclaration},
		"検査の宣言が空":      {map[string]string{checksdecl.File: `{"checks": []}`}, checksdecl.ErrNoChecks},
		"分岐の宣言の形が誤り":   {map[string]string{branchdecl.File: `{}`}, branchdecl.ErrEmpty},
		"起動条件を生成できない":  {map[string]string{checksdecl.File: `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": ["a?", ".github/**"], "scope": "tree", "required": true}]}`}, checktriggers.ErrPath},
	} {
		t.Run(name+"なら失敗する", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, run([]string{"apply"}, tree(t, tc.files), list("f"), &bytes.Buffer{}), tc.want)
		})
	}
}

func Test_apply(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		b    string
		want error
	}{
		"後の workflow が無い":         {"", fs.ErrNotExist},
		"後の workflow に置けない":       {"name: X\non:\n  pull_request:\njobs:\n", checktriggers.ErrPlace},
		"後の workflow の on: が読めない": {"name: X\non: push\njobs:\n", checktriggers.ErrMarkers},
	} {
		t.Run(name+"なら、先の workflow も書き換えずに失敗する", func(t *testing.T) {
			t.Parallel()
			root := tree(t, map[string]string{wfB: tc.b})
			require.ErrorIs(t, run([]string{"apply"}, root, list("f"), &bytes.Buffer{}), tc.want)
			assert.Equal(t, workflow, read(t, root, wfA))
		})
	}
}

func Test_apply_writeFailure(t *testing.T) {
	t.Parallel()
	root := tree(t, nil)
	rest := filepath.Join(root, wfB+".atomicwrite.tmp")
	require.NoError(t, os.WriteFile(rest, []byte("rest"), 0o644))
	require.ErrorIs(t, run([]string{"apply"}, root, list("f"), &bytes.Buffer{}), fs.ErrExist)
	assert.Equal(t, workflow, read(t, root, wfA))
	assert.Equal(t, workflow, read(t, root, wfB))
	assert.Equal(t, "rest", read(t, root, wfB+".atomicwrite.tmp"))
	assert.NoFileExists(t, filepath.Join(root, wfA+".atomicwrite.tmp"))
}

func Test_check(t *testing.T) {
	t.Parallel()

	applied := func(t *testing.T) string {
		t.Helper()
		root := tree(t, nil)
		require.NoError(t, run([]string{"apply"}, root, list("f"), &bytes.Buffer{}))
		return root
	}
	write := func(t *testing.T, root, file, body string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(root, file), []byte(body), 0o644))
	}

	t.Run("印の無い workflow・ずれた workflow・残った印を全件挙げて失敗する", func(t *testing.T) {
		t.Parallel()
		root := applied(t)
		write(t, root, wfB, read(t, root, wfA))
		write(t, root, ".github/workflows/old.yml", read(t, root, wfA))
		write(t, root, wfA, workflow)
		var out bytes.Buffer
		err := run([]string{"check"}, root, list("f"), &out)
		require.ErrorIs(t, err, errDrift)
		require.ErrorContains(t, err, "3 件")
		assert.Contains(t, out.String(), wfA+": check-triggers の印がありません\n")
		assert.Contains(t, out.String(), wfB+": 印の間が生成したものと違います\n")
		assert.Contains(t, out.String(), "old.yml: 宣言から起動しない workflow に印が残っています\n")
	})

	t.Run("題だけのずれも、その workflow だけを挙げて失敗し、apply で戻る", func(t *testing.T) {
		t.Parallel()
		root := applied(t)
		want := read(t, root, wfB)
		write(t, root, wfB, strings.Replace(want, "pr={0} base={1}", "pr={0}", 1))
		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"check"}, root, list("f"), &out), errDrift)
		assert.Equal(t, wfB+": 印の間が生成したものと違います\n", out.String())
		require.NoError(t, run([]string{"apply"}, root, list("f"), &bytes.Buffer{}))
		assert.Equal(t, want, read(t, root, wfB))
	})

	t.Run("on だけのずれも、その workflow だけを挙げて失敗し、apply で戻る", func(t *testing.T) {
		t.Parallel()
		root := applied(t)
		want := read(t, root, wfB)
		write(t, root, wfB, strings.Replace(want, "      - 'release/**'\n", "\n", 1))
		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"check"}, root, list("f"), &out), errDrift)
		assert.Equal(t, wfB+": 印の間が生成したものと違います\n", out.String())
		require.NoError(t, run([]string{"apply"}, root, list("f"), &bytes.Buffer{}))
		assert.Equal(t, want, read(t, root, wfB))
	})

	t.Run("concurrency だけのずれも、その workflow だけを挙げて失敗する", func(t *testing.T) {
		t.Parallel()
		root := applied(t)
		write(t, root, wfB, strings.Replace(read(t, root, wfB), "cancel-in-progress: true", "cancel-in-progress: false", 1))
		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"check"}, root, list("f"), &out), errDrift)
		assert.Equal(t, wfB+": 印の間が生成したものと違います\n", out.String())
	})

	t.Run("workflow がずれていなくても、paths の判定が食い違えば失敗する", func(t *testing.T) {
		t.Parallel()
		root := applied(t)
		d, err := checksdecl.Parse([]byte(checks))
		require.NoError(t, err)
		want := map[string]checktriggers.Regions{}
		for _, f := range []string{wfA, wfB} {
			want[filepath.Base(f)], err = checktriggers.Extract([]byte(read(t, root, f)))
			require.NoError(t, err)
		}
		same := func(p []string) ([]string, error) { return p, nil }
		var out bytes.Buffer
		require.ErrorIs(t, check(os.DirFS(root), root, d, want, same, list("x"), &out), errPaths)
		assert.Equal(t, "a: x の判定が食い違います\n", out.String())
	})

	t.Run("起動しない workflow を読めなければ失敗する", func(t *testing.T) {
		t.Parallel()
		root := applied(t)
		require.NoError(t, os.Mkdir(filepath.Join(root, ".github/workflows/dir.yaml"), 0o755))
		err := run([]string{"check"}, root, list("f"), &bytes.Buffer{})
		require.ErrorContains(t, err, "dir.yaml")
		var pe *fs.PathError
		require.ErrorAs(t, err, &pe)
	})

	t.Run("workflow が無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		root := applied(t)
		require.NoError(t, os.Remove(filepath.Join(root, wfB)))
		require.ErrorIs(t, run([]string{"check"}, root, list("f"), &bytes.Buffer{}), fs.ErrNotExist)
	})

	t.Run("追跡しているファイルを読めなければ失敗する", func(t *testing.T) {
		t.Parallel()
		fail := func(string) ([]string, error) { return nil, errFiles }
		require.ErrorIs(t, run([]string{"check"}, applied(t), fail, &bytes.Buffer{}), errFiles)
	})
}

func Test_staleRegions(t *testing.T) {
	t.Parallel()
	root := tree(t, map[string]string{wfA: checktriggers.EndMarker + "\n", ".github/workflows/c.yml": "  " + checktriggers.ConcurrencyBeginMarker})
	got, err := staleRegions(os.DirFS(root), map[string]checktriggers.Regions{"a.yaml": {}})
	require.NoError(t, err)
	assert.Equal(t, []string{"c.yml"}, got)
}

func Test_startedChecks(t *testing.T) {
	t.Parallel()
	b, err := branchdecl.Read(filepath.Join(tree(t, nil), branchdecl.File))
	require.NoError(t, err)
	line, deploy := checksdecl.Check{Name: "a", Paths: []string{"x/**"}}, checksdecl.Check{Name: "b", Bases: []string{checksdecl.BaseDeploy}}
	got, err := startedChecks(checksdecl.Decl{Checks: []checksdecl.Check{line, deploy}}, b)
	require.NoError(t, err)
	assert.Equal(t, []checksdecl.Check{line}, got.Checks)
	_, err = startedChecks(checksdecl.Decl{Checks: []checksdecl.Check{{Name: "p", PlanEnv: "none"}}}, b)
	require.ErrorIs(t, err, checksdecl.ErrPlanEnv)
}

func Test_checkPaths(t *testing.T) {
	t.Parallel()

	t.Run("食い違うファイルを検査ごとに全件挙げて失敗する", func(t *testing.T) {
		t.Parallel()
		same := func(p []string) ([]string, error) { return p, nil }
		var out bytes.Buffer
		err := checkPaths(checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Paths: []string{"x/**"}}, {Name: "always"}, {Name: "b", Paths: []string{"y/**"}}}}, same, []string{"x", "x/f", "y"}, &out)
		require.ErrorIs(t, err, errPaths)
		require.ErrorContains(t, err, "2 件")
		assert.Equal(t, "a: x の判定が食い違います\nb: y の判定が食い違います\n", out.String())
	})

	t.Run("写せない path は、検査の名前を添えて失敗する", func(t *testing.T) {
		t.Parallel()
		err := checkPaths(checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Paths: []string{"a?"}}}}, checktriggers.GitHubPaths, []string{"f"}, &bytes.Buffer{})
		require.ErrorIs(t, err, checktriggers.ErrPath)
		require.ErrorContains(t, err, "a: ")
	})
}

func Test_gitLsFiles(t *testing.T) {
	t.Parallel()

	repo := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		out, err := exec.CommandContext(t.Context(), "git", "-C", dir, "init", "-q").CombinedOutput()
		require.NoError(t, err, string(out))
		return dir
	}

	t.Run("追跡しているファイルだけを、引用せずに返す", func(t *testing.T) {
		t.Parallel()
		dir := repo(t)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "日本.md"), nil, 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "a\nb.md"), nil, 0o644))
		out, err := exec.CommandContext(t.Context(), "git", "-C", dir, "add", ".").CombinedOutput()
		require.NoError(t, err, string(out))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "new.md"), nil, 0o644))
		got, err := gitLsFiles(dir)
		require.NoError(t, err)
		assert.Equal(t, []string{"a\nb.md", "日本.md"}, got)
	})

	t.Run("1つも追跡していなければ失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := gitLsFiles(repo(t))
		require.ErrorIs(t, err, errFiles)
	})

	t.Run("リポジトリでなければ失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := gitLsFiles(t.TempDir())
		require.ErrorIs(t, err, errFiles)
	})
}
