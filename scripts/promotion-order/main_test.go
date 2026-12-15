package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

func Test_main(t *testing.T) {
	t.Parallel()
	t.Skip("main は実の GitHub の REST と os.Exit を使うので、単体では検証できない。判定は run と各関数のテストが見る")
}

func gateEnv(dir string) map[string]string {
	return map[string]string{
		"GH_TOKEN": "t", "GITHUB_REPOSITORY": testRepo, "BASE_REF": "production", "HEAD_SHA": headSHA,
		"PR_NUMBER": strconv.Itoa(testPR), "GITHUB_OUTPUT": filepath.Join(dir, "out"), "GITHUB_STEP_SUMMARY": filepath.Join(dir, "summary"),
	}
}

func getenvOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("受け付けるときは 0", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"gate"}, getenvOf(gateEnv(dir)), okWorld(), testRoot, dir, &out))
		assert.True(t, strings.HasSuffix(out.String(), "promotion-order: verdict accept\n"))
	})

	t.Run("まだ受け付けないときは 1", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		w := okWorld()
		delete(w.applies, "develop/"+devTip)
		var out bytes.Buffer
		assert.Equal(t, 1, run([]string{"gate"}, getenvOf(gateEnv(dir)), w, testRoot, dir, &out))
		assert.Contains(t, out.String(), "promotion-order: develop running\n")
		assert.True(t, strings.HasSuffix(out.String(), "promotion-order: verdict wait\n"))
	})

	t.Run("先行がすべて failed なら 1 で、verdict は stop", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		w := okWorld().withStaging("completed", "failure", "skipped")
		w.applies["develop/"+devTip] = []run1{{id: 500, attempt: 1, status: "completed", identity: "success", workload: "failure"}}
		var out bytes.Buffer
		assert.Equal(t, 1, run([]string{"gate"}, getenvOf(gateEnv(dir)), w, testRoot, dir, &out))
		assert.True(t, strings.HasSuffix(out.String(), "promotion-order: verdict stop\n"))
	})

	t.Run("入力の誤りは 2", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		assert.Equal(t, 2, run(nil, getenvOf(gateEnv(writeDecl(t))), okWorld(), testRoot, writeDecl(t), &out))
	})

	t.Run("成立が無く読めない先行があれば 2", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		w := okWorld()
		w.broken["/git/ref/heads/develop"] = true
		var out bytes.Buffer
		assert.Equal(t, 2, run([]string{"gate"}, getenvOf(gateEnv(dir)), w, testRoot, dir, &out))
		assert.Contains(t, out.String(), "promotion-order: develop unknown\n")
		assert.True(t, strings.HasSuffix(out.String(), "promotion-order: verdict error\n"))
	})

	t.Run("head の commit を読めなければ 2 で、先行ごとに unknown の行を出す", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		w := okWorld()
		w.broken["/git/commits/"+headSHA] = true
		var out bytes.Buffer
		assert.Equal(t, 2, run([]string{"gate"}, getenvOf(gateEnv(dir)), w, testRoot, dir, &out))
		assert.Contains(t, out.String(), "promotion-order: develop unknown\n")
		assert.Contains(t, out.String(), "promotion-order: staging unknown\n")
	})
}

func Test_verdict(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		err   error
		lines string
		want  string
	}{
		"誤りが無ければ accept":                  {nil, "", "accept"},
		"受付の拒否でない誤りは error":               {xerrors.Wrap(ghactions.ErrAPI, "x"), "promotion-order: develop running\n", "error"},
		"pr mismatch は stop":              {errOrder, "promotion-order: pr mismatch\n", "stop"},
		"absent が在れば wait":                {errOrder, "promotion-order: develop failed\npromotion-order: staging absent\n", "wait"},
		"running が在れば wait":               {errOrder, "promotion-order: develop running\npromotion-order: staging failed\n", "wait"},
		"すべて failed なら stop":              {errOrder, "promotion-order: develop failed\npromotion-order: staging failed\n", "stop"},
		"理由の文の中の absent という語では wait にしない": {errOrder, "promotion-order: develop failed\nℹ️ develop: absent running\n", "stop"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, verdict(c.err, c.lines))
		})
	}
}

func Test_dispatch(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		args []string
		env  map[string]string
	}{
		"subcommand が無い":          {nil, nil},
		"知らない subcommand":         {[]string{"x"}, nil},
		"GH_TOKEN が無い":            {[]string{"gate"}, map[string]string{"GH_TOKEN": ""}},
		"GITHUB_REPOSITORY が形でない": {[]string{"gate"}, map[string]string{"GITHUB_REPOSITORY": "x"}},
	} {
		t.Run(name+"なら入力の誤り", func(t *testing.T) {
			t.Parallel()
			dir := writeDecl(t)
			env := gateEnv(dir)
			for k, v := range c.env {
				env[k] = v
			}
			err := dispatch(c.args, getenvOf(env), okWorld(), testRoot, dir, &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage)
		})
	}

	t.Run("宣言を読めなければ入力の誤り", func(t *testing.T) {
		t.Parallel()
		err := dispatch([]string{"gate"}, getenvOf(gateEnv(t.TempDir())), okWorld(), testRoot, t.TempDir(), &bytes.Buffer{})
		require.ErrorIs(t, err, errUsage)
	})

	t.Run("check の入口へ振り分ける", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		var out bytes.Buffer
		err := dispatch([]string{"check", "--pr", strconv.Itoa(testPR), "--head", headSHA}, getenvOf(gateEnv(dir)), okWorld(), testRoot, dir, &out)
		require.NoError(t, err)
		assert.Contains(t, out.String(), "promotion-order: develop ok\n")
	})
}

func Test_runGate(t *testing.T) {
	t.Parallel()

	t.Run("受け付けると、先行ごとの行と要約を書き、GITHUB_OUTPUT に証拠を書く", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		env := gateEnv(dir)
		var out bytes.Buffer
		require.NoError(t, runGate(okWorld().api(), readDecl(t, dir), dir, nil, getenvOf(env), &out))
		assert.Contains(t, out.String(), "promotion-order: develop ok\npromotion-order: staging absent\n")
		got, err := os.ReadFile(env["GITHUB_OUTPUT"])
		require.NoError(t, err)
		assert.Equal(t, "predecessor=develop\npredecessor_tip="+devTip+"\napply_run_id=500\napply_run_attempt=1\n", string(got))
		summary, err := os.ReadFile(env["GITHUB_STEP_SUMMARY"])
		require.NoError(t, err)
		assert.Equal(t, out.String(), string(summary))
	})

	t.Run("受け付けないときも要約を書き、GITHUB_OUTPUT には書かない", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		env := gateEnv(dir)
		w := okWorld()
		delete(w.applies, "develop/"+devTip)
		err := runGate(w.api(), readDecl(t, dir), dir, nil, getenvOf(env), &bytes.Buffer{})
		require.ErrorIs(t, err, errOrder)
		_, statErr := os.Stat(env["GITHUB_OUTPUT"])
		assert.True(t, os.IsNotExist(statErr))
		summary, err := os.ReadFile(env["GITHUB_STEP_SUMMARY"])
		require.NoError(t, err)
		assert.Contains(t, string(summary), "promotion-order: develop running\n")
	})

	for name, c := range map[string]struct {
		args []string
		env  map[string]string
	}{
		"引数がある":             {[]string{"x"}, nil},
		"PR_NUMBER が数でない":   {nil, map[string]string{"PR_NUMBER": "x"}},
		"PR_NUMBER が 0":     {nil, map[string]string{"PR_NUMBER": "0"}},
		"HEAD_SHA が完全な形でない": {nil, map[string]string{"HEAD_SHA": "abc"}},
		"BASE_REF が先行を持たない": {nil, map[string]string{"BASE_REF": "staging"}},
		"BASE_REF が空":       {nil, map[string]string{"BASE_REF": ""}},
	} {
		t.Run(name+"なら入力の誤りで、GitHub を読まない", func(t *testing.T) {
			t.Parallel()
			dir := writeDecl(t)
			env := gateEnv(dir)
			for k, v := range c.env {
				env[k] = v
			}
			w := okWorld()
			err := runGate(w.api(), readDecl(t, dir), dir, c.args, getenvOf(env), &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage)
			assert.Empty(t, w.calls)
		})
	}

	t.Run("GITHUB_OUTPUT に書けなければ失敗", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		env := gateEnv(dir)
		env["GITHUB_OUTPUT"] = filepath.Join(dir, "missing", "out")
		err := runGate(okWorld().api(), readDecl(t, dir), dir, nil, getenvOf(env), &bytes.Buffer{})
		require.ErrorIs(t, err, errWrite)
	})
}

func Test_runCheck(t *testing.T) {
	t.Parallel()

	args := []string{"--pr", strconv.Itoa(testPR), "--head", headSHA}

	t.Run("Pull Request が問いと合い、先行が成立すれば成功", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		var out bytes.Buffer
		require.NoError(t, runCheck(okWorld().api(), readDecl(t, dir), dir, args, &out))
		assert.Contains(t, out.String(), "promotion-order: develop ok\n")
	})

	t.Run("先行が失敗で終わっていれば、行に failed を出して受け付けない", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		w := okWorld().withStaging("completed", "failure", "skipped")
		w.applies["develop/"+devTip] = []run1{{id: 500, attempt: 1, status: "completed", identity: "success", workload: "failure"}}
		var out bytes.Buffer
		err := runCheck(w.api(), readDecl(t, dir), dir, args, &out)
		require.ErrorIs(t, err, errOrder)
		assert.Contains(t, out.String(), "promotion-order: develop failed\n")
		assert.Contains(t, out.String(), "promotion-order: staging failed\n")
	})

	for name, pull := range map[string]map[string]any{
		"closed":       {"state": "closed", "head": map[string]any{"sha": headSHA}, "base": map[string]any{"ref": "production"}},
		"head が違う":     {"state": "open", "head": map[string]any{"sha": otherSHA}, "base": map[string]any{"ref": "production"}},
		"宛先が先行を持たない":   {"state": "open", "head": map[string]any{"sha": headSHA}, "base": map[string]any{"ref": "staging"}},
		"宛先が宣言に無いブランチ": {"state": "open", "head": map[string]any{"sha": headSHA}, "base": map[string]any{"ref": "qa"}},
	} {
		t.Run(name+"の Pull Request は pr mismatch の行を出して受け付けない", func(t *testing.T) {
			t.Parallel()
			dir := writeDecl(t)
			w := okWorld()
			w.pull = pull
			var out bytes.Buffer
			err := runCheck(w.api(), readDecl(t, dir), dir, args, &out)
			require.ErrorIs(t, err, errOrder)
			assert.Equal(t, "promotion-order: pr mismatch\n", out.String())
		})
	}

	for name, a := range map[string][]string{
		"引数が無い":      nil,
		"--pr が 0":   {"--pr", "0", "--head", headSHA},
		"--head が短い": {"--pr", "1", "--head", "abc"},
		"余分な引数がある":   {"--pr", "1", "--head", headSHA, "x"},
		"知らない flag":  {"--x"},
	} {
		t.Run(name+"なら入力の誤り", func(t *testing.T) {
			t.Parallel()
			dir := writeDecl(t)
			err := runCheck(okWorld().api(), readDecl(t, dir), dir, a, &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage)
		})
	}

	for name, pull := range map[string]map[string]any{
		"空の応答":             {},
		"state が無い":        {"head": map[string]any{"sha": headSHA}, "base": map[string]any{"ref": "production"}},
		"head の sha が形でない": {"state": "open", "head": map[string]any{"sha": "x"}, "base": map[string]any{"ref": "production"}},
		"base が無い":         {"state": "open", "head": map[string]any{"sha": headSHA}},
	} {
		t.Run("Pull Request の応答が"+name+"なら、mismatch でなく読めない誤り", func(t *testing.T) {
			t.Parallel()
			dir := writeDecl(t)
			w := okWorld()
			w.pull = pull
			var out bytes.Buffer
			err := runCheck(w.api(), readDecl(t, dir), dir, args, &out)
			require.ErrorIs(t, err, ghactions.ErrAPI)
			assert.NotContains(t, out.String(), "pr mismatch")
		})
	}

	t.Run("Pull Request を読めなければ読めない誤り", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		w := okWorld()
		w.broken["/pulls/"] = true
		err := runCheck(w.api(), readDecl(t, dir), dir, args, &bytes.Buffer{})
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})
}

func Test_report(t *testing.T) {
	t.Parallel()

	rs := []result{
		{predecessor: devPred(), state: stateOK, tip: devTip, run: 500, attempt: 1},
		{predecessor: stgPred(), state: stateAbsent, reason: "まだ"},
	}

	t.Run("先行ごとの機械の行と理由と、受付の行を出す", func(t *testing.T) {
		t.Parallel()
		got := report(testPR, headSHA, rs[0], rs, nil)
		assert.Equal(t, "## prd への昇格の受付（#21、head "+headSHA+"）\n\n"+
			"promotion-order: develop ok\n"+
			"promotion-order: staging absent\nℹ️ staging: まだ\n"+
			"✅ develop の先頭 "+devTip+" の apply（run 500・attempt 1）で受け付けます\n", got)
	})

	t.Run("失敗のときは受付の行を出さない", func(t *testing.T) {
		t.Parallel()
		got := report(testPR, headSHA, result{}, rs[1:], errOrder)
		assert.NotContains(t, got, "✅")
	})
}

func Test_appendFile(t *testing.T) {
	t.Parallel()

	t.Run("空の path なら何もしない", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, appendFile("", "x"))
	})

	t.Run("既存の内容の後ろへ足す", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "f")
		require.NoError(t, os.WriteFile(p, []byte("a\n"), 0o600))
		require.NoError(t, appendFile(p, "b\n"))
		got, err := os.ReadFile(p)
		require.NoError(t, err)
		assert.Equal(t, "a\nb\n", string(got))
	})

	t.Run("書けなければ errWrite", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, appendFile(filepath.Join(t.TempDir(), "no", "f"), "x"), errWrite)
	})
}
