package main

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
)

func Test_ciCovers(t *testing.T) {
	t.Parallel()

	both := newFakeIndex(testChecks, "go-test.yaml", "terraform-gates.yaml")

	t.Run("paths に当たる変更があれば走り、workflow を返す", func(t *testing.T) {
		t.Parallel()

		ok, wf, err := ciCovers(both, "terraform-gates", []string{"docs/a.md", "usecases/x/main.tf"})
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "terraform-gates.yaml", wf)
	})

	t.Run("paths に当たる変更が無ければ走らない", func(t *testing.T) {
		t.Parallel()

		ok, wf, err := ciCovers(both, "terraform-gates", []string{"docs/a.md", "scripts/a.go"})
		require.NoError(t, err)
		assert.False(t, ok)
		assert.Equal(t, "terraform-gates.yaml", wf)
	})

	t.Run("変更が0件なら走らない", func(t *testing.T) {
		t.Parallel()

		ok, _, err := ciCovers(both, "go-test", nil)
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("paths が空の検査は常に走る", func(t *testing.T) {
		t.Parallel()

		idx := newFakeIndex(`{"checks": [{"name": "go-test", "workflow": "go-test.yaml", "paths": [], "scope": "tree", "required": true}]}`, "go-test.yaml")
		ok, _, err := ciCovers(idx, "go-test", nil)
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("宣言に検査が無ければ誤り", func(t *testing.T) {
		t.Parallel()

		_, _, err := ciCovers(both, "tf-lint", []string{"usecases/x/main.tf"})
		require.ErrorIs(t, err, errCheckUndeclared)
	})

	t.Run("index に宣言が無ければ誤り", func(t *testing.T) {
		t.Parallel()

		_, _, err := ciCovers(newFakeIndex(""), "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, errIndexEntry)
	})

	t.Run("index の宣言が通常のファイルでなければ誤り", func(t *testing.T) {
		t.Parallel()

		idx := newFakeIndex(testChecks, "go-test.yaml")
		idx.items[".github/settings/checks.json"] = indexEntry{mode: "120000", blob: "decl"}
		_, _, err := ciCovers(idx, "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, errIndexEntry)
	})

	t.Run("index を読めなければ誤り", func(t *testing.T) {
		t.Parallel()

		idx := newFakeIndex(testChecks, "go-test.yaml")
		idx.err = errClosed
		_, _, err := ciCovers(idx, "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, errClosed)
	})

	t.Run("宣言の blob を読めなければ誤り", func(t *testing.T) {
		t.Parallel()

		idx := newFakeIndex(testChecks, "go-test.yaml")
		delete(idx.blobs, "decl")
		_, _, err := ciCovers(idx, "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, errIndexEntry)
	})

	t.Run("宣言を解釈できなければ誤り", func(t *testing.T) {
		t.Parallel()

		_, _, err := ciCovers(newFakeIndex(`{"checks": [{"name": "go-test"}]}`, "go-test.yaml"), "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, checksdecl.ErrDecl)
	})

	t.Run("index に workflow が無ければ誤り", func(t *testing.T) {
		t.Parallel()

		_, _, err := ciCovers(newFakeIndex(testChecks, "terraform-gates.yaml"), "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, errWorkflowMissing)
	})

	t.Run("index の workflow が symlink なら誤り", func(t *testing.T) {
		t.Parallel()

		idx := newFakeIndex(testChecks, "go-test.yaml")
		idx.items[".github/workflows/go-test.yaml"] = indexEntry{mode: "120000", blob: "x"}
		_, _, err := ciCovers(idx, "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, errWorkflowMissing)
	})
}

// commitRepo は、checks.json と workflow を commit したリポジトリを作り、その場所を返します。
func commitRepo(t *testing.T, checksJSON string, workflows ...string) string {
	t.Helper()

	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "settings"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".github", "settings", "checks.json"), []byte(checksJSON), 0o644))

	for _, wf := range workflows {
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".github", "workflows", wf), []byte("on: x\n"), 0o644))
	}

	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "init")

	return dir
}

// GIT_INDEX_FILE を差し替えるケースがあるので、親は並行に走らせない（t.Setenv）。
func Test_gitIndex_entries(t *testing.T) {
	t.Run("hook が渡す一時の index を読み、HEAD と通常の index は読まない", func(t *testing.T) {
		dir := commitRepo(t, testChecks, "go-test.yaml", "terraform-gates.yaml")
		// 通常の index からは go-test.yaml を外す。一時の index は HEAD から作り、terraform-gates.yaml を外す。
		gitIn(t, dir, "rm", "-q", "--cached", ".github/workflows/go-test.yaml")
		tmpIndex := filepath.Join(t.TempDir(), "index")
		for _, args := range [][]string{{"read-tree", "HEAD"}, {"rm", "-q", "--cached", ".github/workflows/terraform-gates.yaml"}} {
			cmd := exec.CommandContext(context.Background(), "git", append([]string{"-C", dir}, args...)...)
			cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+tmpIndex)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
		}

		t.Setenv("GIT_INDEX_FILE", tmpIndex)

		idx := gitIndex{root: dir}
		got, err := idx.entries()
		require.NoError(t, err)
		assert.Contains(t, got, ".github/workflows/go-test.yaml")
		assert.NotContains(t, got, ".github/workflows/terraform-gates.yaml")

		_, _, err = ciCovers(idx, "terraform-gates", []string{"usecases/x/main.tf"})
		require.ErrorIs(t, err, errWorkflowMissing)

		ok, _, err := ciCovers(idx, "go-test", []string{"scripts/a.go"})
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("宣言の中身も一時の index の版で決まる", func(t *testing.T) {
		dir := commitRepo(t, testChecks, "go-test.yaml", "terraform-gates.yaml")
		// 一時の index の宣言だけ、go-test の paths を docs/** にする。HEAD と通常の index は scripts/** のまま。
		narrowed := `{"checks": [{"name": "go-test", "workflow": "go-test.yaml", "paths": ["docs/**"], "scope": "tree", "required": true}]}`
		blob := hashObject(t, dir, narrowed)
		tmpIndex := filepath.Join(t.TempDir(), "index")
		for _, args := range [][]string{{"read-tree", "HEAD"}, {"update-index", "--cacheinfo", "100644," + blob + ",.github/settings/checks.json"}} {
			cmd := exec.CommandContext(context.Background(), "git", append([]string{"-C", dir}, args...)...)
			cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+tmpIndex)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
		}

		t.Setenv("GIT_INDEX_FILE", tmpIndex)

		idx := gitIndex{root: dir}
		ok, _, err := ciCovers(idx, "go-test", []string{"scripts/a.go"})
		require.NoError(t, err)
		assert.False(t, ok, "HEAD の宣言なら当たるが、一時の index の宣言では当たらない")

		ok, _, err = ciCovers(idx, "go-test", []string{"docs/a.md"})
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("一時の index が無ければ、作業ツリーに宣言があっても任せない", func(t *testing.T) {
		dir := commitRepo(t, testChecks, "go-test.yaml")
		t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "missing-index"))

		_, _, err := ciCovers(gitIndex{root: dir}, "go-test", []string{"scripts/a.go"})
		require.ErrorIs(t, err, errIndexEntry)
	})

	t.Run("index の宣言と workflow を通常のファイルとして返す", func(t *testing.T) {
		t.Parallel()

		dir := commitRepo(t, testChecks, "go-test.yaml")
		got, err := gitIndex{root: dir}.entries()
		require.NoError(t, err)
		assert.True(t, got[".github/settings/checks.json"].regular())
		assert.True(t, got[".github/workflows/go-test.yaml"].regular())
	})

	t.Run("作業ツリーだけに在る workflow は返さない", func(t *testing.T) {
		t.Parallel()

		dir := commitRepo(t, testChecks, "terraform-gates.yaml")
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".github", "workflows", "go-test.yaml"), []byte("on: x\n"), 0o644))
		got, err := gitIndex{root: dir}.entries()
		require.NoError(t, err)
		assert.NotContains(t, got, ".github/workflows/go-test.yaml")
	})

	t.Run("リポジトリでなければ誤り", func(t *testing.T) {
		t.Parallel()

		_, err := gitIndex{root: t.TempDir()}.entries()
		require.ErrorIs(t, err, errGit)
	})
}

func Test_gitIndex_blob(t *testing.T) {
	t.Parallel()

	t.Run("index の中身を返し、未ステージの作業ツリーの変更は読まない", func(t *testing.T) {
		t.Parallel()

		dir := commitRepo(t, testChecks, "go-test.yaml", "terraform-gates.yaml")
		widened := `{"checks": [{"name": "terraform-gates", "workflow": "terraform-gates.yaml", "paths": ["**"], "scope": "tree", "required": true}]}`
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".github", "settings", "checks.json"), []byte(widened), 0o644))

		idx := gitIndex{root: dir}
		entries, err := idx.entries()
		require.NoError(t, err)
		got, err := idx.blob(entries[".github/settings/checks.json"].blob, maxDecl)
		require.NoError(t, err)
		assert.Equal(t, testChecks, string(got))

		// 未ステージで paths を広げても、任せる判定は index の宣言に照らす。
		ok, _, err := ciCovers(idx, "terraform-gates", []string{"docs/a.md"})
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("置き換え（refs/replace）の中身は読まない", func(t *testing.T) {
		t.Parallel()

		dir := commitRepo(t, testChecks, "go-test.yaml", "terraform-gates.yaml")
		idx := gitIndex{root: dir}
		entries, err := idx.entries()
		require.NoError(t, err)

		widened := `{"checks": [{"name": "terraform-gates", "workflow": "terraform-gates.yaml", "paths": ["**"], "scope": "tree", "required": true}]}`
		gitIn(t, dir, "replace", entries[".github/settings/checks.json"].blob, hashObject(t, dir, widened))

		got, err := idx.blob(entries[".github/settings/checks.json"].blob, maxDecl)
		require.NoError(t, err)
		assert.Equal(t, testChecks, string(got))

		ok, _, err := ciCovers(idx, "terraform-gates", []string{"docs/a.md"})
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("上限を超える blob は誤り", func(t *testing.T) {
		t.Parallel()

		dir := commitRepo(t, testChecks, "go-test.yaml")
		idx := gitIndex{root: dir}
		entries, err := idx.entries()
		require.NoError(t, err)
		_, err = idx.blob(entries[".github/settings/checks.json"].blob, 10)
		require.ErrorIs(t, err, errNotRegular)
	})

	t.Run("無い blob は誤り", func(t *testing.T) {
		t.Parallel()

		dir := commitRepo(t, testChecks, "go-test.yaml")
		_, err := gitIndex{root: dir}.blob("0000000000000000000000000000000000000000", maxDecl)
		require.ErrorIs(t, err, errIndexEntry)
	})

	t.Run("リポジトリでなければ誤り", func(t *testing.T) {
		t.Parallel()

		_, err := gitIndex{root: t.TempDir()}.blob("x", maxDecl)
		require.ErrorIs(t, err, errGit)
	})
}

func Test_indexEntry_regular(t *testing.T) {
	t.Parallel()

	for mode, want := range map[string]bool{"100644": true, "100755": true, "120000": false, "160000": false, "": false} {
		t.Run("mode "+mode, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, indexEntry{mode: mode}.regular())
		})
	}
}

func Test_parseStage(t *testing.T) {
	t.Parallel()

	t.Run("NUL で区切った項を読む", func(t *testing.T) {
		t.Parallel()

		got, err := parseStage([]byte("100644 " + oidA + " 0\t.github/settings/checks.json\x00120000 " + oidB + " 0\t.github/workflows/l.yaml\x00"))
		require.NoError(t, err)
		assert.Equal(t, map[string]indexEntry{
			".github/settings/checks.json": {mode: "100644", blob: oidA},
			".github/workflows/l.yaml":     {mode: "120000", blob: oidB},
		}, got)
	})

	t.Run("空なら0件", func(t *testing.T) {
		t.Parallel()

		got, err := parseStage(nil)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	for name, in := range map[string]string{
		"タブが無い":           "100644 " + oidA + " 0 path\x00",
		"パスが空":            "100644 " + oidA + " 0\t\x00",
		"欄の数が違う":          "100644 " + oidA + "\tpath\x00",
		"衝突の途中の項":         "100644 " + oidA + " 2\tpath\x00",
		"NUL で終わらない":      "100644 " + oidA + " 0\tpath",
		"同じパスが2回":         "100644 " + oidA + " 0\tpath\x00100644 " + oidB + " 0\tpath\x00",
		"blob の名前が短い":     "100644 aaa 0\tpath\x00",
		"blob の名前が16進でない": "100644 " + strings.Repeat("g", 40) + " 0\tpath\x00",
	} {
		t.Run(name+"なら誤り", func(t *testing.T) {
			t.Parallel()

			_, err := parseStage([]byte(in))
			require.ErrorIs(t, err, errIndexEntry)
		})
	}
}

// oidA と oidB は、テストの blob の名前。
var (
	oidA = strings.Repeat("a", 40)
	oidB = strings.Repeat("b", 64)
)

func Test_parseBatch(t *testing.T) {
	t.Parallel()

	read := func(in string, limit int) ([]byte, error) {
		return parseBatch(bufio.NewReader(strings.NewReader(in)), oidA, limit)
	}

	t.Run("見出しの大きさだけ中身を読む", func(t *testing.T) {
		t.Parallel()

		got, err := read(oidA+" blob 3\nabc\n", 10)
		require.NoError(t, err)
		assert.Equal(t, "abc", string(got))
	})

	t.Run("上限ちょうどは読み、超えれば中身を読まずに誤り", func(t *testing.T) {
		t.Parallel()

		_, err := read(oidA+" blob 3\nabc\n", 3)
		require.NoError(t, err)
		_, err = read(oidA+" blob 3\n", 2)
		require.ErrorIs(t, err, errNotRegular)
	})

	for name, in := range map[string]string{
		"見出しが無い":     "",
		"blob でない":   oidA + " tree 3\nabc\n",
		"別の名前":       oidB + " blob 3\nabc\n",
		"missing":    oidA + " missing\n",
		"大きさが数でない":   oidA + " blob x\nabc\n",
		"大きさが負":      oidA + " blob -1\nabc\n",
		"中身が短い":      oidA + " blob 5\nabc",
		"中身の後に改行が無い": oidA + " blob 3\nabc",
		"中身の後が改行でない": oidA + " blob 3\nabcX",
		"後に余分な出力":    oidA + " blob 3\nabc\nextra",
	} {
		t.Run(name+"なら誤り", func(t *testing.T) {
			t.Parallel()

			_, err := read(in, 10)
			require.ErrorIs(t, err, errIndexEntry)
		})
	}
}

// hashObject は、body を dir のリポジトリへ blob として書き、その名前を返します。
func hashObject(t *testing.T, dir, body string) string {
	t.Helper()

	cmd := exec.CommandContext(context.Background(), "git", "-C", dir, "hash-object", "-w", "--stdin")
	cmd.Stdin = strings.NewReader(body)
	out, err := cmd.Output()
	require.NoError(t, err)

	return strings.TrimSpace(string(out))
}

// gitIn は、dir で git を起動し、失敗したらテストを落とします。
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()

	out, err := exec.CommandContext(context.Background(), "git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	require.NoError(t, err, string(out))
}

// GIT_INDEX_FILE を差し替えるケースがあるので、親は並行に走らせない（t.Setenv）。
func Test_stagedFiles(t *testing.T) {
	t.Run("hook が渡す GIT_INDEX_FILE の一時の index を読む（`git commit <path>` の形）", func(t *testing.T) {
		dir := t.TempDir()
		gitIn(t, dir, "init", "-q")
		gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "init")
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "scripts"), 0o755))
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "usecases"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "scripts", "a.go"), []byte("x"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "usecases", "x.tf"), []byte("x"), 0o644))
		// 通常の index には scripts/a.go を、一時の index には usecases/x.tf だけを置く。
		gitIn(t, dir, "add", "scripts/a.go")

		tmpIndex := filepath.Join(t.TempDir(), "index")
		cmd := exec.CommandContext(context.Background(), "git", "-C", dir, "add", "usecases/x.tf")
		cmd.Env = append(os.Environ(), "GIT_INDEX_FILE="+tmpIndex)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))

		t.Setenv("GIT_INDEX_FILE", tmpIndex)

		got, err := stagedFiles(dir)
		require.NoError(t, err)
		assert.Equal(t, []string{"usecases/x.tf"}, got)
	})

	t.Run("index と HEAD の差のファイルを、空白を含む名前も含めて返す", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		gitIn(t, dir, "init", "-q")
		gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "init")
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "usecases"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "usecases", "a b.tf"), []byte("x"), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "unstaged.md"), []byte("x"), 0o644))
		gitIn(t, dir, "add", "usecases/a b.tf")

		got, err := stagedFiles(dir)
		require.NoError(t, err)
		assert.Equal(t, []string{"usecases/a b.tf"}, got)
	})

	t.Run("改名は元と先の両方を返す", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		gitIn(t, dir, "init", "-q")
		require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "settings"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".github", "settings", "checks.json"), []byte(testChecks), 0o644))
		gitIn(t, dir, "add", ".")
		gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "init")
		gitIn(t, dir, "mv", ".github/settings/checks.json", "moved.json")

		got, err := stagedFiles(dir)
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{".github/settings/checks.json", "moved.json"}, got)
	})

	t.Run("何も staged していなければ0件", func(t *testing.T) {
		t.Parallel()

		dir := t.TempDir()
		gitIn(t, dir, "init", "-q")
		gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "init")

		got, err := stagedFiles(dir)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("リポジトリでなければ誤り", func(t *testing.T) {
		t.Parallel()

		_, err := stagedFiles(t.TempDir())
		require.Error(t, err)
	})
}
