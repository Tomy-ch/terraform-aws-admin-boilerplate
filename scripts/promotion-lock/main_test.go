package main

import (
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
)

const goodCodeowners = "# 所有者\n.github/x.toml @owner-a\nscripts/ @owner-a\n"

func Test_main(t *testing.T) {
	t.Parallel()
	t.Skip("main は実の GitHub の REST と os.Exit を使うので、単体では検証できない。判定は run と各関数のテストが見る")
}

func gateEnv(dir string) map[string]string {
	return map[string]string{
		"GH_TOKEN": "t", "GITHUB_REPOSITORY": testRepo, "BASE_REF": "admin", "BASE_SHA": baseSHA, "HEAD_SHA": headSHA,
		"PR_NUMBER": "12", "GITHUB_OUTPUT": filepath.Join(dir, "out"), "PROMOTION_LOCK_FILE": filepath.Join(dir, lockFile),
	}
}

func getenvOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

// fixedNow は、M4 の窓の下限が testSince になる時刻（35日後）を、UTC でない地域時刻で返す。
func fixedNow() time.Time {
	return time.Date(2027, 1, 16, 9, 0, 0, 0, time.FixedZone("JST", 9*3600))
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("受け付けるときは 0", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t, goodCodeowners)
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"gate"}, getenvOf(gateEnv(dir)), okWorld(), testRoot, dir, fixedNow, &out))
	})

	t.Run("受け付けないときは 1", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t, goodCodeowners)
		w := okWorld()
		w.pulls = append(w.pulls, openPull(13, false))
		var out bytes.Buffer
		assert.Equal(t, 1, run([]string{"gate"}, getenvOf(gateEnv(dir)), w, testRoot, dir, fixedNow, &out))
		assert.Contains(t, out.String(), "L3")
	})

	t.Run("merge-check の入口は、照合が通れば 0 を返す", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t, goodCodeowners)
		w := okWorld().withArtifact(t, normalVerdict())
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"merge-check", "--pr", "12", "--head", headSHA}, getenvOf(map[string]string{"GH_TOKEN": "t", "GITHUB_REPOSITORY": testRepo}), w, testRoot, dir, fixedNow, &out))
		assert.Contains(t, out.String(), "#12 を merge してよい")
	})

	t.Run("merge-check の入口は、run の一覧の次の頁が /repositories/<id>/ の形でも、同じ問いとして読み切って 0 を返す", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t, goodCodeowners)
		w := okWorld().withArtifact(t, normalVerdict())
		w.idPaged = true
		w.windowed = []workflowRun{
			{ID: 801, RunAttempt: 1, Path: ".github/workflows/" + applyWorkflow, Status: "completed"},
			{ID: 802, RunAttempt: 1, Path: ".github/workflows/" + applyWorkflow, Status: "completed"},
		}
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"merge-check", "--pr", "12", "--head", headSHA}, getenvOf(map[string]string{"GH_TOKEN": "t", "GITHUB_REPOSITORY": testRepo}), w, testRoot, dir, fixedNow, &out), out.String())
		q := url.Values{"created": {">=" + testSince}, "page": {"2"}, "per_page": {"100"}}
		assert.Contains(t, w.calls, testIDBase+"/actions/workflows/"+applyWorkflow+"/runs?"+q.Encode(), "次の頁を読んだ")
	})

	t.Run("merge-check の入口は、/repositories/<id>/ の形の次の頁にだけ在る未完了の apply を見て 1 を返す", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t, goodCodeowners)
		w := okWorld().withArtifact(t, normalVerdict())
		w.idPaged = true
		w.windowed = []workflowRun{
			{ID: 801, RunAttempt: 1, Path: ".github/workflows/" + applyWorkflow, Status: "completed"},
			{ID: 802, RunAttempt: 1, Path: ".github/workflows/" + applyWorkflow, Status: "in_progress"},
		}
		var out bytes.Buffer
		assert.Equal(t, 1, run([]string{"merge-check", "--pr", "12", "--head", headSHA}, getenvOf(map[string]string{"GH_TOKEN": "t", "GITHUB_REPOSITORY": testRepo}), w, testRoot, dir, fixedNow, &out), out.String())
		q := url.Values{"created": {">=" + testSince}, "page": {"2"}, "per_page": {"100"}}
		assert.Contains(t, w.calls, testIDBase+"/actions/workflows/"+applyWorkflow+"/runs?"+q.Encode(), "次の頁を読んだ")
	})

	t.Run("merge-check の入口が受付の job の一覧を読めなければ 2、読めて失敗なら 1", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t, goodCodeowners)
		env := map[string]string{"GH_TOKEN": "t", "GITHUB_REPOSITORY": testRepo}
		args := []string{"merge-check", "--pr", "12", "--head", headSHA}

		broken := okWorld().withArtifact(t, normalVerdict())
		broken.broken["/actions/runs/700/attempts"] = true
		var out bytes.Buffer
		assert.Equal(t, 2, run(args, getenvOf(env), broken, testRoot, dir, fixedNow, &out))

		failed := okWorld().withArtifact(t, normalVerdict())
		failed.jobs[key(gateRun, 1)][0].Conclusion = "cancelled"
		out.Reset()
		assert.Equal(t, 1, run(args, getenvOf(env), failed, testRoot, dir, fixedNow, &out))
	})

	t.Run("読み切れないときは 2", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t, goodCodeowners)
		w := okWorld()
		w.broken["/pulls"] = true
		var out bytes.Buffer
		assert.Equal(t, 2, run([]string{"gate"}, getenvOf(gateEnv(dir)), w, testRoot, dir, fixedNow, &out))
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
			err := dispatch(tc.args, getenvOf(tc.env), okWorld(), testRoot, dir, fixedNow, &out)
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

	t.Run("branches.json が無ければ、ファイルが無いことを辿れる誤り", func(t *testing.T) {
		t.Parallel()
		_, _, err := declarations(t.TempDir())
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("admin の env を持つデプロイブランチが無ければ入力の誤り", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t, goodCodeowners)
		p := filepath.Join(dir, branchdecl.File)
		data, err := os.ReadFile(p)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(p, []byte(strings.Replace(string(data), `"env": "admin"`, `"env": "other"`, 1)), 0o600))
		_, _, err = declarations(dir)
		require.ErrorIs(t, err, errUsage)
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
		w := okWorld().withArtifact(t, normalVerdict())
		require.NoError(t, runMergeCheck(w.api(), []string{"--pr", "12", "--head", headSHA}, "admin", testOwner, fixedNow, &out))
		assert.Contains(t, out.String(), "#12 を merge してよい")
		assert.Equal(t, 1, w.called("created=%3E%3D2026-12-12T00%3A00%3A00Z"), "M4 の窓の下限は、時刻の35日前を UTC の RFC 3339 で送る")
	})

	for name, args := range map[string][]string{
		"--pr が無い":            {"--head", headSHA},
		"--head が完全な SHA でない": {"--pr", "12", "--head", "abc"},
		"余分な引数":               {"--pr", "12", "--head", headSHA, "x"},
	} {
		t.Run(name+"なら入力の誤り", func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			require.ErrorIs(t, runMergeCheck(okWorld().api(), args, "admin", testOwner, fixedNow, &out), errUsage)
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
