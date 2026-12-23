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
		code := run([]string{"gate"}, getenvOf(gateVars(head, t.TempDir())), okWorld(env, "develop", tip).withHead(head), testRoot, r.withDecl(), realGit, &out)
		assert.Equal(t, 0, code, out.String())
		assert.Equal(t, "promotion-egress: verdict accept", lastLine(out.String()))
	})

	t.Run("読み切ったうえで受け付けないときは 1 で、verdict reject", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		w := okWorld(env, "develop", tip)
		w.jobs["apply-dev-workload"] = "failure"
		var out bytes.Buffer
		assert.Equal(t, 1, run([]string{"gate"}, getenvOf(gateVars(head, t.TempDir())), w.withHead(head), testRoot, r.withDecl(), realGit, &out))
		assert.Equal(t, "promotion-egress: verdict reject", lastLine(out.String()))
	})

	t.Run("読み切れないときは 2 で、verdict error", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		w := okWorld(env, "develop", tip)
		w.runs = append(w.runs, runRow{id: 501, attempt: 1, status: "completed", sha: tip})
		var out bytes.Buffer
		assert.Equal(t, 2, run([]string{"gate"}, getenvOf(gateVars(head, t.TempDir())), w.withHead(head), testRoot, r.withDecl(), realGit, &out))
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

	t.Run("同じ宛先の open な Pull Request が0件なら、対象が無いので 1 で、数 0 を記録する", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		w := okWorld(env, "develop", tip)
		w.pulls = []map[string]any{}
		work := t.TempDir()
		var out bytes.Buffer
		require.Equal(t, 1, run([]string{"gate"}, getenvOf(gateVars(head, work)), w, testRoot, r.withDecl(), realGit, &out), out.String())
		assert.Contains(t, readFile(t, filepath.Join(work, "summary")), "promotion-egress: open_pulls 0\n")
		assert.Contains(t, readFile(t, filepath.Join(work, "out")), "open_pulls=0\n")
	})

	t.Run("PR_NUMBER の番号で一覧の対象を探す", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		for pr, want := range map[int]int{34: 0, testPR: 1} {
			w := okWorld(env, "develop", tip)
			w.pulls = []map[string]any{openPull(34, head, "develop", false)}
			m := gateVars(head, t.TempDir())
			m["PR_NUMBER"] = strconv.Itoa(pr)
			var out bytes.Buffer
			assert.Equal(t, want, run([]string{"gate"}, getenvOf(m), w, testRoot, r.withDecl(), realGit, &out), "PR_NUMBER=%d: %s", pr, out.String())
		}
	})

	t.Run("記録: output の鍵と summary の機械の行。token を書かない", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		w := okWorld(env, "develop", tip)
		w.jobs["apply-dev-workload"] = "failure"
		work := t.TempDir()
		var out bytes.Buffer
		require.Equal(t, 0, run([]string{"gate"}, getenvOf(gateVars(head, work)), w.withHead(head), testRoot, r.withDecl(), realGit, &out))
		assert.Equal(t, "base_tip="+tip+"\napply_run_id=500\napply_run_attempt=1\nbase_wired=true\nidentity=success\nidentity_rule=A\nworkload=not-success\nworkload_rule=A+B\nopen_pulls=1\n", readFile(t, filepath.Join(work, "out")))
		summary := readFile(t, filepath.Join(work, "summary"))
		assert.Contains(t, summary, "promotion-egress: base_wired true\n")
		assert.Contains(t, summary, "promotion-egress: open_pulls 1\n")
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
	assert.Equal(t, "reject", verdict(xerrors.Wrap(errNotSole, "x")))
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
		for _, args := range [][]string{nil, {"merge"}, {"check", "--pr", "21", "--head", tipSHA}} {
			w := okWorld(env, "develop", tipSHA)
			err := dispatch(args, getenvOf(m), w, testRoot, dir, realGit, &bytes.Buffer{})
			require.ErrorIs(t, err, errUsage, "%v", args)
			assert.Empty(t, w.calls, "%v", args)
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
		err := dispatch([]string{"gate"}, getenvOf(m), okWorld(env, "develop", tip).withHead(head), testRoot, r.withDecl(), realGit, &bytes.Buffer{})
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
		assert.Equal(t, 2, run([]string{"gate"}, getenvOf(m), okWorld(env, "develop", tip).withHead(head), testRoot, r.withDecl(), realGit, &out))
		assert.Contains(t, out.String(), "出力先に書けません")
	})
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

	t.Run("open な Pull Request を読み切れば、その数の行を出す", func(t *testing.T) {
		t.Parallel()
		got := report(testPR, otherTip, outcome{tip: tipSHA, treesRead: true, wired: true, openPulls: 2, pullsRead: true})
		assert.Contains(t, got, "promotion-egress: base_wired true\npromotion-egress: open_pulls 2\n")
		assert.NotContains(t, report(testPR, otherTip, outcome{tip: tipSHA, treesRead: true}), "open_pulls", "読んでいなければ出さない")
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
	assert.Equal(t, "base_tip="+tipSHA+"\napply_run_id=500\napply_run_attempt=1\nbase_wired=true\nidentity=running\nidentity_rule=A+B\nworkload=success\nworkload_rule=A\n", outputs(o), "open な Pull Request を読まなければ open_pulls を書かない")
	o.openPulls, o.pullsRead = 2, true
	assert.Contains(t, outputs(o), "workload_rule=A\nopen_pulls=2\n")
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
