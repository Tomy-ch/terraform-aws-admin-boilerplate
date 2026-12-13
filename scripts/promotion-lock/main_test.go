package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const goodCodeowners = "# 所有者\n.github/x.toml @owner-a\nscripts/ @owner-a\n"

func Test_main(t *testing.T) {
	t.Parallel()
	t.Skip("main は実の GitHub の REST と os.Exit を使うので、単体では検証できない。判定は run と各関数のテストが見る")
}

// gateEnv は、gate の入力の環境変数。dir に出力のファイルを置く。
func gateEnv(dir string) map[string]string {
	return map[string]string{
		"GH_TOKEN": "t", "GITHUB_REPOSITORY": testRepo, "BASE_REF": "admin", "BASE_SHA": baseSHA, "HEAD_SHA": headSHA,
		"PR_NUMBER": "12", "GITHUB_OUTPUT": filepath.Join(dir, "out"), "PROMOTION_LOCK_FILE": filepath.Join(dir, lockFile),
	}
}

func getenvOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("受け付けるときは 0", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t, goodCodeowners)
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"gate"}, getenvOf(gateEnv(dir)), okWorld(), testRoot, dir, &out))
	})

	t.Run("受け付けないときは 1", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t, goodCodeowners)
		w := okWorld()
		w.pulls = append(w.pulls, openPull(13, false))
		var out bytes.Buffer
		assert.Equal(t, 1, run([]string{"gate"}, getenvOf(gateEnv(dir)), w, testRoot, dir, &out))
		assert.Contains(t, out.String(), "L3")
	})

	t.Run("読み切れないときは 2", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t, goodCodeowners)
		w := okWorld()
		w.broken["/pulls"] = true
		var out bytes.Buffer
		assert.Equal(t, 2, run([]string{"gate"}, getenvOf(gateEnv(dir)), w, testRoot, dir, &out))
	})
}

func Test_dispatch(t *testing.T) {
	t.Parallel()

	dir := writeDecl(t, goodCodeowners)
	cases := map[string]struct {
		args []string
		env  map[string]string
	}{
		"subcommand が無い":          {args: nil, env: gateEnv(dir)},
		"知らない subcommand":         {args: []string{"other"}, env: gateEnv(dir)},
		"GH_TOKEN が無い":            {args: []string{"gate"}, env: map[string]string{"GITHUB_REPOSITORY": testRepo}},
		"GITHUB_REPOSITORY の形が違う": {args: []string{"gate"}, env: map[string]string{"GH_TOKEN": "t", "GITHUB_REPOSITORY": "x"}},
	}
	for name, tc := range cases {
		t.Run(name+"なら入力の誤り", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			err := dispatch(tc.args, getenvOf(tc.env), okWorld(), testRoot, dir, &out)
			require.ErrorIs(t, err, errUsage)
		})
	}
}

func Test_declarations(t *testing.T) {
	t.Parallel()

	t.Run("admin のデプロイブランチと所有者を返す", func(t *testing.T) {
		t.Parallel()
		branch, owner, err := declarations(writeDecl(t, goodCodeowners))
		require.NoError(t, err)
		assert.Equal(t, "admin", branch)
		assert.Equal(t, testOwner, owner)
	})

	t.Run("branches.json が無ければ誤り", func(t *testing.T) {
		t.Parallel()
		_, _, err := declarations(t.TempDir())
		require.Error(t, err)
	})
}

func Test_soleOwner(t *testing.T) {
	t.Parallel()

	t.Run("すべての行の所有者が同じ1人なら、その login", func(t *testing.T) {
		t.Parallel()
		got, err := soleOwner(filepath.Join(writeDecl(t, goodCodeowners), codeownersRel))
		require.NoError(t, err)
		assert.Equal(t, testOwner, got)
	})

	for name, body := range map[string]string{
		"所有者が2人":    "a @owner-a\nb @owner-b\n",
		"team の所有者": "a @org/team\n",
		"所有者の無い行":   "a\n",
		"所有者の行が0行":  "# 空\n",
	} {
		t.Run(name+"なら誤り", func(t *testing.T) {
			t.Parallel()
			_, err := soleOwner(filepath.Join(writeDecl(t, body), codeownersRel))
			require.ErrorIs(t, err, errUsage)
		})
	}

	t.Run("ファイルが無ければ誤り", func(t *testing.T) {
		t.Parallel()
		_, err := soleOwner(filepath.Join(t.TempDir(), "CODEOWNERS"))
		require.ErrorIs(t, err, errUsage)
	})
}

func Test_runGate(t *testing.T) {
	t.Parallel()

	t.Run("受け付けると、組を PROMOTION_LOCK_FILE と GITHUB_OUTPUT へ書く", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		env := gateEnv(dir)
		var out bytes.Buffer
		require.NoError(t, runGate(okWorld().api(), nil, getenvOf(env), "admin", testOwner, &out))
		data, err := os.ReadFile(env["PROMOTION_LOCK_FILE"])
		require.NoError(t, err)
		var v verdict
		require.NoError(t, json.Unmarshal(data, &v))
		assert.Equal(t, normalVerdict(), v)
		lines, err := os.ReadFile(env["GITHUB_OUTPUT"])
		require.NoError(t, err)
		assert.Equal(t, strings.Join(outputLines(normalVerdict()), "\n")+"\n", string(lines))
	})

	t.Run("受け付けないときは、出力のファイルを書かない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		env := gateEnv(dir)
		w := okWorld()
		w.tips = []string{nextSHA}
		var out bytes.Buffer
		require.ErrorIs(t, runGate(w.api(), nil, getenvOf(env), "admin", testOwner, &out), errLock)
		assert.NoFileExists(t, env["PROMOTION_LOCK_FILE"])
		assert.NoFileExists(t, env["GITHUB_OUTPUT"])
	})

	for name, mutate := range map[string]func(map[string]string){
		"BASE_REF が admin でない":    func(m map[string]string) { m["BASE_REF"] = "security" },
		"PR_NUMBER が数でない":         func(m map[string]string) { m["PR_NUMBER"] = "x" },
		"BASE_SHA が完全な SHA でない":   func(m map[string]string) { m["BASE_SHA"] = "abc" },
		"PROMOTION_LOCK_FILE が無い": func(m map[string]string) { delete(m, "PROMOTION_LOCK_FILE") },
	} {
		t.Run(name+"なら入力の誤り", func(t *testing.T) {
			t.Parallel()
			env := gateEnv(t.TempDir())
			mutate(env)
			var out bytes.Buffer
			require.ErrorIs(t, runGate(okWorld().api(), nil, getenvOf(env), "admin", testOwner, &out), errUsage)
		})
	}
}

func Test_runMergeCheck(t *testing.T) {
	t.Parallel()

	t.Run("照合が通れば、merge してよいと書く", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, runMergeCheck(okWorld().withArtifact(t, normalVerdict()).api(), []string{"--pr", "12", "--head", headSHA}, "admin", testOwner, &out))
		assert.Contains(t, out.String(), "#12 を merge してよい")
	})

	for name, args := range map[string][]string{
		"--pr が無い":            {"--head", headSHA},
		"--head が完全な SHA でない": {"--pr", "12", "--head", "abc"},
		"余分な引数":               {"--pr", "12", "--head", headSHA, "x"},
	} {
		t.Run(name+"なら入力の誤り", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.ErrorIs(t, runMergeCheck(okWorld().api(), args, "admin", testOwner, &out), errUsage)
		})
	}
}

func Test_outputLines(t *testing.T) {
	t.Parallel()

	t.Run("組の7つを固定の順で並べる", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"pr=12", "head_sha=" + headSHA, "base_sha=" + baseSHA, "apply_run_id=500", "apply_run_attempt=1", "apply_head_sha=" + baseSHA, "mode=normal",
		}, outputLines(normalVerdict()))
	})
}

func Test_appendFile(t *testing.T) {
	t.Parallel()

	t.Run("空の path には何もしない", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, appendFile("", "x"))
	})

	t.Run("既に在るファイルの後ろへ足す", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(p, []byte("a\n"), 0o600))
		require.NoError(t, appendFile(p, "b\n"))
		data, err := os.ReadFile(p)
		require.NoError(t, err)
		assert.Equal(t, "a\nb\n", string(data))
	})

	t.Run("書けない path なら誤り", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, appendFile(filepath.Join(t.TempDir(), "no", "f"), "x"), errWrite)
	})
}
