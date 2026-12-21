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

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/cientry"
	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

func Test_main(t *testing.T) {
	t.Parallel()
	t.Skip("main は実の GitHub の REST と os.Exit を使うので、単体では検証できない。判定は run と各関数のテストが見る")
}

func gateVars(head, work string) map[string]string {
	return map[string]string{
		"GH_TOKEN": "secret-token", "GITHUB_REPOSITORY": testRepo, "BASE_REF": "develop", "HEAD_SHA": head,
		"PR_NUMBER": strconv.Itoa(testPR), "RUNNER_TEMP": work,
		"GITHUB_OUTPUT": filepath.Join(work, "out"), "GITHUB_STEP_SUMMARY": filepath.Join(work, "summary"),
	}
}

func getenvOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return lines[len(lines)-1]
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p) //nolint:gosec // テストの一時ディレクトリ
	require.NoError(t, err)
	return string(b)
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("受け付けるときは 0 で、verdict accept", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		var out bytes.Buffer
		code := run([]string{"gate"}, getenvOf(gateVars(head, t.TempDir())), okWorld(env, "develop", tip), testRoot, r.withDecl(), realGit, &out)
		assert.Equal(t, 0, code, out.String())
		assert.Equal(t, "promotion-egress: verdict accept", lastLine(out.String()))
	})

	t.Run("読み切ったうえで受け付けないときは 1 で、verdict reject", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		w := okWorld(env, "develop", tip)
		w.jobs["apply-dev-workload"] = "failure"
		var out bytes.Buffer
		assert.Equal(t, 1, run([]string{"gate"}, getenvOf(gateVars(head, t.TempDir())), w, testRoot, r.withDecl(), realGit, &out))
		assert.Equal(t, "promotion-egress: verdict reject", lastLine(out.String()))
	})

	t.Run("読み切れないときは 2 で、verdict error", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		w := okWorld(env, "develop", tip)
		w.runs = append(w.runs, runRow{id: 501, attempt: 1, status: "completed", sha: tip})
		var out bytes.Buffer
		assert.Equal(t, 2, run([]string{"gate"}, getenvOf(gateVars(head, t.TempDir())), w, testRoot, r.withDecl(), realGit, &out))
		assert.Equal(t, "promotion-egress: verdict error", lastLine(out.String()))
	})

	for name, mutate := range map[string]func(m map[string]string){
		"GH_TOKEN が無い":                       func(m map[string]string) { delete(m, "GH_TOKEN") },
		"HEAD_SHA が短い":                       func(m map[string]string) { m["HEAD_SHA"] = "abc1234" },
		"BASE_REF がデプロイブランチでない":              func(m map[string]string) { m["BASE_REF"] = "release/v1.0.0" },
		"PR_NUMBER が無い":                      func(m map[string]string) { delete(m, "PR_NUMBER") },
		"GITHUB_REPOSITORY が owner/repo でない": func(m map[string]string) { m["GITHUB_REPOSITORY"] = "x" },
	} {
		t.Run(name+"なら 2 で、REST を読まない", func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			m := gateVars(tipSHA, t.TempDir())
			mutate(m)
			w := okWorld(env, "develop", tipSHA)
			var out bytes.Buffer
			assert.Equal(t, 2, run([]string{"gate"}, getenvOf(m), w, testRoot, r.withDecl(), realGit, &out))
			assert.Empty(t, w.calls)
			assert.Equal(t, "promotion-egress: verdict error", lastLine(out.String()))
		})
	}

	t.Run("記録: output の鍵と summary の機械の行。token を書かない", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		w := okWorld(env, "develop", tip)
		w.jobs["apply-dev-workload"] = "failure"
		work := t.TempDir()
		var out bytes.Buffer
		require.Equal(t, 0, run([]string{"gate"}, getenvOf(gateVars(head, work)), w, testRoot, r.withDecl(), realGit, &out))
		assert.Equal(t, "base_tip="+tip+"\napply_run_id=500\napply_run_attempt=1\nbase_wired=true\nidentity=success\nidentity_rule=A\nworkload=not-success\nworkload_rule=A+B\n", readFile(t, filepath.Join(work, "out")))
		summary := readFile(t, filepath.Join(work, "summary"))
		assert.Contains(t, summary, "promotion-egress: base_wired true\n")
		assert.Contains(t, summary, "promotion-egress: env/dev/identity success A ok\n")
		assert.Contains(t, summary, "promotion-egress: env/dev not-success A+B ok\n")
		for _, s := range []string{out.String(), summary, readFile(t, filepath.Join(work, "out"))} {
			assert.NotContains(t, s, "secret-token")
		}
	})
}

func Test_verdict(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "accept", verdict(nil))
	assert.Equal(t, "reject", verdict(xerrors.Wrap(errAllowA, "x")))
	assert.Equal(t, "reject", verdict(xerrors.Wrap(errPRMismatch, "x")))
	assert.Equal(t, "error", verdict(xerrors.Wrap(errUsage, "x")))
	assert.Equal(t, "error", verdict(xerrors.Join(errAllowA, ghactions.ErrAPI)))
}

func Test_dispatch(t *testing.T) {
	t.Parallel()

	base := func(t *testing.T) (map[string]string, string) {
		t.Helper()
		return gateVars(tipSHA, t.TempDir()), newRepo(t).withDecl()
	}
	t.Run("subcommand が無い・知らないなら入力の誤り", func(t *testing.T) {
		t.Parallel()
		m, dir := base(t)
		for _, args := range [][]string{nil, {"merge"}} {
			err := dispatch(args, getenvOf(m), okWorld(env, "develop", tipSHA), testRoot, dir, realGit, &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage)
		}
	})

	t.Run("branches.json を読めなければ入力の誤り", func(t *testing.T) {
		t.Parallel()
		m, _ := base(t)
		err := dispatch([]string{"gate"}, getenvOf(m), okWorld(env, "develop", tipSHA), testRoot, t.TempDir(), realGit, &bytes.Buffer{})
		require.ErrorIs(t, err, errUsage)
	})

	t.Run("RUNNER_TEMP が無ければ OS の一時ディレクトリの下へ取り出す", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		m := gateVars(head, t.TempDir())
		delete(m, "RUNNER_TEMP")
		err := dispatch([]string{"gate"}, getenvOf(m), okWorld(env, "develop", tip), testRoot, r.withDecl(), realGit, &bytes.Buffer{})
		require.NoError(t, err)
	})
}

func Test_envOf(t *testing.T) {
	t.Parallel()

	b, err := branchdecl.Read(filepath.Join(newRepo(t).withDecl(), branchdecl.File))
	require.NoError(t, err)
	got, ok := envOf(b, "production")
	assert.True(t, ok)
	assert.Equal(t, "prd", got)
	_, ok = envOf(b, "release/v1.0.0")
	assert.False(t, ok)
}

func Test_runGate(t *testing.T) {
	t.Parallel()

	t.Run("gate は引数を取らない", func(t *testing.T) {
		t.Parallel()
		m := gateVars(tipSHA, t.TempDir())
		var out bytes.Buffer
		assert.Equal(t, 2, run([]string{"gate", "x"}, getenvOf(m), okWorld(env, "develop", tipSHA), testRoot, newRepo(t).withDecl(), realGit, &out))
	})

	t.Run("判定まで進まなければ output を書かない", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		w := okWorld(env, "develop", tip)
		w.runs = nil
		work := t.TempDir()
		var out bytes.Buffer
		require.Equal(t, 2, run([]string{"gate"}, getenvOf(gateVars(head, work)), w, testRoot, r.withDecl(), realGit, &out))
		assert.NoFileExists(t, filepath.Join(work, "out"))
		assert.FileExists(t, filepath.Join(work, "summary"))
	})

	t.Run("受け付けないときも、判定まで進めば output を書く", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		w := okWorld(env, "develop", tip)
		w.jobs["apply-dev-workload"] = "failure"
		work := t.TempDir()
		var out bytes.Buffer
		require.Equal(t, 1, run([]string{"gate"}, getenvOf(gateVars(head, work)), w, testRoot, r.withDecl(), realGit, &out))
		assert.Contains(t, readFile(t, filepath.Join(work, "out")), "workload=not-success\n")
		assert.Contains(t, out.String(), "promotion-egress: env/dev not-success A+B reject\n")
	})

	t.Run("受け付けない判定と書き込みの失敗が重なれば、書き込みの失敗を落とさず 2", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		w := okWorld(env, "develop", tip)
		w.jobs["apply-dev-workload"] = "failure"
		m := gateVars(head, t.TempDir())
		m["GITHUB_OUTPUT"] = filepath.Join(t.TempDir(), "missing", "out")
		var out bytes.Buffer
		assert.Equal(t, 2, run([]string{"gate"}, getenvOf(m), w, testRoot, r.withDecl(), realGit, &out))
		assert.Contains(t, out.String(), "出力先に書けません")
		assert.Equal(t, "promotion-egress: verdict error", lastLine(out.String()))
	})

	t.Run("受け付けない判定と書き込みの失敗が重なれば、返す誤りが両方を持つ", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		w := okWorld(env, "develop", tip)
		w.jobs["apply-dev-workload"] = "failure"
		m := gateVars(head, t.TempDir())
		m["GITHUB_OUTPUT"] = filepath.Join(t.TempDir(), "missing", "out")
		err := dispatch([]string{"gate"}, getenvOf(m), w, testRoot, r.withDecl(), realGit, &bytes.Buffer{})
		require.ErrorIs(t, err, errAllowB)
		require.ErrorIs(t, err, errWrite)
		assert.Equal(t, "error", verdict(err))
	})

	t.Run("summary に書けなければ、受け付ける判定でも失敗", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		m := gateVars(head, t.TempDir())
		m["GITHUB_STEP_SUMMARY"] = filepath.Join(t.TempDir(), "missing", "summary")
		var out bytes.Buffer
		assert.Equal(t, 2, run([]string{"gate"}, getenvOf(m), okWorld(env, "develop", tip), testRoot, r.withDecl(), realGit, &out))
		assert.Contains(t, out.String(), "出力先に書けません")
	})
}

func Test_runCheck(t *testing.T) {
	t.Parallel()

	checkEnv := map[string]string{"GH_TOKEN": "t", "GITHUB_REPOSITORY": testRepo, "RUNNER_TEMP": os.TempDir()}

	t.Run("open な Pull Request の head で、受付と同じ判定をやり直す", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		w := okWorld(env, "develop", tip)
		w.pull["head"] = map[string]any{"sha": head}
		var out bytes.Buffer
		code := run([]string{"check", "--pr", strconv.Itoa(testPR), "--head", head}, getenvOf(checkEnv), w, testRoot, r.withDecl(), realGit, &out)
		assert.Equal(t, 0, code, out.String())
		assert.Contains(t, out.String(), "promotion-egress: env/dev success A ok\n")
	})

	t.Run("Pull Request を判定の前と受け付ける前の2回読む", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		w := okWorld(env, "develop", tip)
		w.pull["head"] = map[string]any{"sha": head}
		var out bytes.Buffer
		require.Equal(t, 0, run([]string{"check", "--pr", strconv.Itoa(testPR), "--head", head}, getenvOf(checkEnv), w, testRoot, r.withDecl(), realGit, &out))
		assert.Equal(t, 2, w.pullReads)
		lastTip, lastPull := -1, -1
		for i, c := range w.calls {
			switch {
			case strings.HasSuffix(c, "/git/ref/heads/develop"):
				lastTip = i
			case strings.HasSuffix(c, "/pulls/"+strconv.Itoa(testPR)):
				lastPull = i
			}
		}
		assert.Equal(t, len(w.calls)-1, lastPull, "Pull Request の読み直しが最後の読み取り")
		assert.Less(t, lastTip, lastPull, "先頭の読み直しの後に Pull Request を読み直す")
	})

	for name, after := range map[string]func(head string) map[string]any{
		"state が closed になった": func(head string) map[string]any {
			return map[string]any{"state": "closed", "head": map[string]any{"sha": head}, "base": map[string]any{"ref": "develop"}}
		},
		"head が進んだ": func(string) map[string]any {
			return map[string]any{"state": "open", "head": map[string]any{"sha": otherTip}, "base": map[string]any{"ref": "develop"}}
		},
		"base が変わった": func(head string) map[string]any {
			return map[string]any{"state": "open", "head": map[string]any{"sha": head}, "base": map[string]any{"ref": "production"}}
		},
	} {
		t.Run("判定の間に Pull Request の"+name+"なら、受け付ける判定でも pr mismatch で拒む", func(t *testing.T) {
			t.Parallel()
			r, tip, head := promotion(t, s1(env), s1(env))
			w := okWorld(env, "develop", tip)
			w.pull["head"] = map[string]any{"sha": head}
			w.pullAfter = after(head)
			var out bytes.Buffer
			assert.Equal(t, 1, run([]string{"check", "--pr", strconv.Itoa(testPR), "--head", head}, getenvOf(checkEnv), w, testRoot, r.withDecl(), realGit, &out))
			assert.Contains(t, out.String(), "promotion-egress: pr mismatch\n")
		})
	}

	t.Run("受け付ける前の読み直しで Pull Request を読めなければ読めない誤り", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		w := okWorld(env, "develop", tip)
		w.pull["head"] = map[string]any{"sha": head}
		w.pullAfter = map[string]any{"state": "open"}
		var out bytes.Buffer
		assert.Equal(t, 2, run([]string{"check", "--pr", strconv.Itoa(testPR), "--head", head}, getenvOf(checkEnv), w, testRoot, r.withDecl(), realGit, &out))
	})

	t.Run("今の先頭の不成功では、受付で通った候補も拒む", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		w := okWorld(env, "develop", tip)
		w.pull["head"] = map[string]any{"sha": head}
		w.jobs["apply-dev-workload"] = "failure"
		var out bytes.Buffer
		assert.Equal(t, 1, run([]string{"check", "--pr", strconv.Itoa(testPR), "--head", head}, getenvOf(checkEnv), w, testRoot, r.withDecl(), realGit, &out))
	})

	for name, pull := range map[string]map[string]any{
		"閉じた Pull Request": {"state": "closed", "head": map[string]any{"sha": tipSHA}, "base": map[string]any{"ref": "develop"}},
		"head が違う":         {"state": "open", "head": map[string]any{"sha": otherTip}, "base": map[string]any{"ref": "develop"}},
		"宛先が env を持つデプロイブランチでない": {"state": "open", "head": map[string]any{"sha": tipSHA}, "base": map[string]any{"ref": "release/v1.0.0"}},
	} {
		t.Run(name+"なら pr mismatch で拒み、先頭を読まない", func(t *testing.T) {
			t.Parallel()
			w := okWorld(env, "develop", tipSHA)
			w.pull = pull
			var out bytes.Buffer
			assert.Equal(t, 1, run([]string{"check", "--pr", strconv.Itoa(testPR), "--head", tipSHA}, getenvOf(checkEnv), w, testRoot, newRepo(t).withDecl(), realGit, &out))
			assert.Contains(t, out.String(), "promotion-egress: pr mismatch\n")
			assert.Zero(t, w.tipReads)
		})
	}

	t.Run("Pull Request の欄を読めなければ読めない誤り", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		w.pull = map[string]any{"state": "open"}
		var out bytes.Buffer
		assert.Equal(t, 2, run([]string{"check", "--pr", strconv.Itoa(testPR), "--head", tipSHA}, getenvOf(checkEnv), w, testRoot, newRepo(t).withDecl(), realGit, &out))
	})

	for name, args := range map[string][]string{
		"--pr が無い":   {"check", "--head", tipSHA},
		"--head が短い": {"check", "--pr", "1", "--head", "abc"},
		"余分な引数":      {"check", "--pr", "1", "--head", tipSHA, "x"},
		"知らない flag":  {"check", "--pr", "1", "--head", tipSHA, "--force"},
	} {
		t.Run(name+"なら入力の誤り", func(t *testing.T) {
			t.Parallel()
			w := okWorld(env, "develop", tipSHA)
			var out bytes.Buffer
			assert.Equal(t, 2, run(args, getenvOf(checkEnv), w, testRoot, newRepo(t).withDecl(), realGit, &out))
			assert.Empty(t, w.calls)
		})
	}
}

func Test_report(t *testing.T) {
	t.Parallel()

	t.Run("判定まで進めば、機械の行と人の行を出す", func(t *testing.T) {
		t.Parallel()
		o := outcome{tip: tipSHA, ev: evOf(stateSuccess, stateNotSuccess), wired: false, treesRead: true, roots: []rootVerdict{
			{kind: cientry.RootIdentity, dir: "env/dev/identity", state: stateSuccess, rule: ruleA, jobs: 2, hosts: 1},
			{kind: cientry.RootWorkload, dir: "env/dev", state: stateNotSuccess, rule: ruleSuccess, jobs: 2, hosts: 3, reasons: []string{"r1"}},
		}}
		got := report(testPR, otherTip, o)
		assert.Equal(t, "## egress の許可の受付（#21、head "+otherTip+"）\n\n"+
			"ℹ️ 基準の先頭: "+tipSHA+"\n"+
			"ℹ️ 先頭の apply: run 500・attempt 1（status completed）\n"+
			"promotion-egress: base_wired false\n"+
			"promotion-egress: env/dev/identity success A ok\n"+
			"ℹ️ env/dev/identity: 証拠 success・条件 A・照らした job 2・要る宛先 1\n"+
			"promotion-egress: env/dev not-success success-required reject\n"+
			"ℹ️ env/dev: 証拠 not-success・条件 success-required・照らした job 2・要る宛先 3\n"+
			"❌ env/dev: r1\n", got)
	})

	t.Run("判定を打ち切って照らさなかった root は unjudged", func(t *testing.T) {
		t.Parallel()
		o := outcome{tip: tipSHA, ev: evOf(stateSuccess, stateAbsent), treesRead: true, roots: []rootVerdict{
			{kind: cientry.RootIdentity, dir: "env/dev/identity", state: stateSuccess, rule: ruleNone},
			{kind: cientry.RootWorkload, dir: "env/dev", state: stateAbsent, rule: ruleNone, reasons: []string{"r"}},
		}}
		got := report(testPR, otherTip, o)
		assert.Contains(t, got, "promotion-egress: env/dev/identity success - unjudged\n")
		assert.Contains(t, got, "promotion-egress: env/dev absent - reject\n")
	})

	t.Run("何も読まなければ見出しだけ", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "## egress の許可の受付（#21、head "+otherTip+"）\n\n", report(testPR, otherTip, outcome{}))
	})
}

func Test_outputs(t *testing.T) {
	t.Parallel()

	o := outcome{tip: tipSHA, ev: evOf(stateRunning, stateSuccess), wired: true, roots: []rootVerdict{
		{kind: cientry.RootIdentity, state: stateRunning, rule: ruleAB}, {kind: cientry.RootWorkload, state: stateSuccess, rule: ruleA},
	}}
	assert.Equal(t, "base_tip="+tipSHA+"\napply_run_id=500\napply_run_attempt=1\nbase_wired=true\nidentity=running\nidentity_rule=A+B\nworkload=success\nworkload_rule=A\n", outputs(o))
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
		require.NoError(t, appendFile(p, "a\n"))
		require.NoError(t, appendFile(p, "b\n"))
		assert.Equal(t, "a\nb\n", readFile(t, p))
	})

	t.Run("開けなければ errWrite", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, appendFile(filepath.Join(t.TempDir(), "missing", "f"), "x"), errWrite)
	})
}

func Test_readPull(t *testing.T) {
	t.Parallel()

	t.Run("state・head・base を返す", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		got, err := readPull(w.api(), testPR)
		require.NoError(t, err)
		assert.Equal(t, pull{state: "open", head: tipSHA, base: "develop"}, got)
	})

	t.Run("head が完全な SHA でなければ読めない誤り", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		w.pull["head"] = map[string]any{"sha": "abc"}
		_, err := readPull(w.api(), testPR)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})
}
