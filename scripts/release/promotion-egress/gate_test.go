package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/egressdecl"
	"scripts/lib/ghactions"
	"scripts/lib/gittree"
)

// promotion は、先頭 tip（基準の木 base）と、その子の head（候補の木 cand）を持つリポジトリ。
func promotion(t *testing.T, base, cand tree) (r *repo, tip, head string) {
	t.Helper()
	r = newRepo(t)
	tip = r.commit("", base)
	head = r.commit(tip, cand)
	return r, tip, head
}

// gateOf は、既定の open な Pull Request の一覧の head を head にして（未設定のときだけ）、testPR の gate を呼びます。
func gateOf(w *world, dir, tmp, branch, env, head string) (outcome, error) {
	if w.prHead == "" {
		w.prHead = head
	}
	return gate(w.api(), checkout{git: realGit, dir: dir, tmp: tmp}, branch, env, testPR, head)
}

// assertCallsLack は、読んだ URL の calls のどれも subs のどれをも含まないことを確かめます。
func assertCallsLack(t *testing.T, calls []string, subs ...string) {
	t.Helper()
	for _, c := range calls {
		for _, s := range subs {
			assert.NotContains(t, c, s)
		}
	}
}

// callIndexes は、読んだ URL の calls のうち match に当たるものの位置を返します。
func callIndexes(calls []string, match func(string) bool) []int {
	var out []int
	for i, c := range calls {
		if match(c) {
			out = append(out, i)
		}
	}
	return out
}

func Test_gate(t *testing.T) {
	t.Parallel()

	t.Run("2つの木を取り出して判定し、受け付けるときは読み直してから返す", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		w := okWorld(env, "develop", tip)
		tmp := t.TempDir()
		o, err := gateOf(w, r.dir, tmp, "develop", env, head)
		require.NoError(t, err)
		assert.Equal(t, tip, o.tip)
		assert.True(t, o.wired)
		assert.True(t, o.treesRead)
		assert.Equal(t, int64(500), o.ev.run)
		require.Len(t, o.roots, 2)
		assert.Equal(t, 2, w.tipReads, "判定の前と、返す直前に先頭を読む")
		entries, err := os.ReadDir(tmp)
		require.NoError(t, err)
		assert.Empty(t, entries, "取り出した木を残さない")
	})

	t.Run("受け付けないときは読み直さない", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		w := okWorld(env, "develop", tip)
		w.jobs["apply-dev-workload"] = "failure"
		o, err := gateOf(w, r.dir, t.TempDir(), "develop", env, head)
		require.ErrorIs(t, err, errAllowB)
		assert.Equal(t, 1, w.tipReads)
		assert.Equal(t, stateNotSuccess, o.roots[1].state)
		assert.False(t, o.pullsRead, "判定で拒めば open な Pull Request を読まない")
		for _, c := range w.calls {
			assert.NotContains(t, c, testBase+"/pulls", "判定で拒めば一覧を問い合わせもしない")
		}
	})

	t.Run("同じ宛先にほかの open な Pull Request が在れば、判定が通っても拒み、読み直さない", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		w := okWorld(env, "develop", tip)
		w.pulls = []map[string]any{openPull(testPR, head, "develop", false), openPull(34, tip, "develop", true)}
		o, err := gateOf(w, r.dir, t.TempDir(), "develop", env, head)
		require.ErrorIs(t, err, errNotSole)
		assert.True(t, isReject(err))
		assert.True(t, o.pullsRead)
		assert.Equal(t, 2, o.openPulls)
		require.Len(t, o.roots, 2, "判定の記録は残す")
		assert.Equal(t, 1, w.tipReads)
		assert.Equal(t, 1, w.runReads, "証拠も読み直さない")
		assert.Equal(t, 1, w.jobReads)
	})

	t.Run("open な Pull Request は判定の後、証拠と先頭の読み直しの前に読む", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		w := okWorld(env, "develop", tip)
		_, err := gateOf(w, r.dir, t.TempDir(), "develop", env, head)
		require.NoError(t, err)
		idx := func(match func(string) bool) []int { return callIndexes(w.calls, match) }
		pulls := idx(func(c string) bool { return strings.HasPrefix(c, testBase+"/pulls?") })
		jobs := idx(func(c string) bool { return strings.Contains(c, "/jobs") })
		tips := idx(func(c string) bool { return strings.HasPrefix(c, testBase+"/git/ref/heads/develop") })
		runs := idx(func(c string) bool { return strings.Contains(c, "/runs?") })
		require.Len(t, pulls, 1)
		require.Len(t, jobs, 2)
		require.Len(t, tips, 2)
		assert.Greater(t, pulls[0], jobs[0], "判定の証拠の後")
		require.Len(t, runs, 2)
		assert.Less(t, pulls[0], runs[1], "証拠の読み直し（run の一覧）の前")
		assert.Less(t, pulls[0], jobs[1], "証拠の読み直しの前")
		assert.Less(t, pulls[0], tips[1], "先頭の読み直しの前")
	})

	t.Run("open な Pull Request を読めなければ読めない誤りで、数を記録しない", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		w := okWorld(env, "develop", tip)
		w.pullsNext = testBase + "/pulls?page=2"
		o, err := gateOf(w, r.dir, t.TempDir(), "develop", env, head)
		require.ErrorIs(t, err, ghactions.ErrAPI)
		assert.False(t, isReject(err))
		assert.False(t, o.pullsRead)
	})

	t.Run("受け付ける直前の読み直しで先頭が進んでいれば拒む", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		w := okWorld(env, "develop", tip)
		w.tips = []string{tip, otherTip}
		_, err := gateOf(w, r.dir, t.TempDir(), "develop", env, head)
		require.ErrorIs(t, err, errMoved)
	})

	t.Run("判定の前から先頭が head に無い変更を持てば拒み、先頭の変更を持つ head なら受け付ける", func(t *testing.T) {
		t.Parallel()
		r := newRepo(t)
		e := r.commit("", s1(env))
		withX := s1(env)
		withX["usecases/x/main.tf"] = "locals {}\n"
		tip := r.commit(e, withX)
		stale := r.commit(e, s1(env))
		fresh := r.commit(tip, withX)
		w := okWorld(env, "develop", tip)
		_, err := gateOf(w, r.dir, t.TempDir(), "develop", env, stale)
		require.ErrorIs(t, err, errMergeTree)
		assert.Zero(t, w.runReads, "merge の木が一致しなければ証拠を読まない")
		w.prHead = fresh
		_, err = gateOf(w, r.dir, t.TempDir(), "develop", env, fresh)
		require.NoError(t, err)
	})

	t.Run("先頭の object が手元に無ければ落とす", func(t *testing.T) {
		t.Parallel()
		r, _, head := promotion(t, s1(env), s1(env))
		_, err := gateOf(okWorld(env, "develop", missing), r.dir, t.TempDir(), "develop", env, head)
		require.ErrorIs(t, err, errTree)
	})

	t.Run("head の木に symlink があれば落とす", func(t *testing.T) {
		t.Parallel()
		r, tip, _ := promotion(t, s1(env), s1(env))
		require.NoError(t, os.Symlink("main.tf", filepath.Join(r.dir, "env", "dev", "link.tf")))
		gitT(t, r.dir, "add", "-A")
		gitT(t, r.dir, "commit", "-q", "-m", "link")
		head := gitT(t, r.dir, "rev-parse", "HEAD")
		_, err := gateOf(okWorld(env, "develop", tip), r.dir, t.TempDir(), "develop", env, head)
		require.ErrorIs(t, err, gittree.ErrTree)
	})

	t.Run("head の宣言を読めなければ落とす", func(t *testing.T) {
		t.Parallel()
		bad := s1(env)
		bad[egressdecl.File] += "\nnot toml\n"
		r, tip, head := promotion(t, s1(env), bad)
		o, err := gateOf(okWorld(env, "develop", tip), r.dir, t.TempDir(), "develop", env, head)
		require.ErrorIs(t, err, errRead)
		assert.False(t, o.treesRead)
	})

	t.Run("基準の木を読めなければ落とす", func(t *testing.T) {
		t.Parallel()
		bad := s1(env)
		bad["env/dev/main.tf"] = "resource \"aws_unknown_x\" \"x\" {}\n"
		r, tip, head := promotion(t, bad, s1(env))
		_, err := gateOf(okWorld(env, "develop", tip), r.dir, t.TempDir(), "develop", env, head)
		require.ErrorIs(t, err, egressdecl.ErrTypeUnmapped)
	})

	t.Run("先頭を読めなければ落とす", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		w.broken = map[string]bool{"/git/ref/": true}
		_, err := gateOf(w, t.TempDir(), t.TempDir(), "develop", env, otherTip)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})

	t.Run("証拠を読めなければ、木を読んだ記録を残して落とす", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		w := okWorld(env, "develop", tip)
		w.runs = nil
		o, err := gateOf(w, r.dir, t.TempDir(), "develop", env, head)
		require.ErrorIs(t, err, ghactions.ErrNoApply)
		assert.True(t, o.treesRead)
		assert.Empty(t, o.roots)
	})

	t.Run("取り出し先を作れなければ落とす", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		_, err := gateOf(okWorld(env, "develop", tip), r.dir, filepath.Join(t.TempDir(), "missing"), "develop", env, head)
		require.ErrorIs(t, err, errTree)
	})

	t.Run("prd: develop・staging の両 root の成功が在っても、production の root の不成功で許可を減らす候補を拒み、先行を読まない", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1("prd"), s1("prd").workloadJobs("prd", "classes = [\"wl\"]"))
		w := okWorld("prd", "production", tip)
		w.jobs["apply-prd-workload"] = "failure"
		w.otherTips = map[string]string{"develop": otherTip, "staging": missing}
		for i, p := range []struct{ branch, env, sha string }{{"develop", "dev", otherTip}, {"staging", "stg", missing}} {
			w.runs = append(w.runs, runRow{workflow: namesOf(p.env).applyWF, branch: p.branch, id: int64(600 + i), attempt: 1, status: "completed", sha: p.sha,
				jobs: map[string]string{"apply-" + p.env + "-identity": "success", "apply-" + p.env + "-workload": "success"}})
		}
		o, err := gateOf(w, r.dir, t.TempDir(), "production", "prd", head)
		require.ErrorIs(t, err, errAllowB)
		assert.Contains(t, strings.Join(o.roots[1].reasons, "\n"), "m.example.com を通しません（条件B")
		assertCallsLack(t, w.calls, "develop", "staging", "terraform-apply-dev.yaml", "terraform-apply-stg.yaml", "/actions/runs/600/", "/actions/runs/601/")
	})

	t.Run("admin: 一致する回復の承認の run が在っても、admin の root の不成功で許可を減らす候補を拒み、承認を読まない", func(t *testing.T) {
		t.Parallel()
		for _, c := range []struct {
			cand tree
			want error
		}{
			{cand: s1("admin").workloadJobs("admin", "classes = [\"wl\"]"), want: errAllowB},
			{cand: s1("admin")},
		} {
			r, tip, head := promotion(t, s1("admin"), c.cand)
			w := okWorld("admin", "admin", tip)
			w.jobs["apply-admin-workload"] = "failure"
			w.runs = append(w.runs, runRow{workflow: "admin-recovery-approve.yaml", id: 700, attempt: 1, status: "completed", sha: tip,
				jobs: map[string]string{"approve": "success"}})
			o, err := gateOf(w, r.dir, t.TempDir(), "admin", "admin", head)
			if c.want == nil {
				require.NoError(t, err, "許可を残す候補")
			} else {
				require.ErrorIs(t, err, c.want)
				assert.Contains(t, strings.Join(o.roots[1].reasons, "\n"), "m.example.com を通しません（条件B")
			}
			assertCallsLack(t, w.calls, "admin-recovery-approve", "/actions/runs/700/")
		}
	})
}
