package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	testRepo   = "o/r"
	testRepoID = int64(7)
	testBase   = "https://api.test/repos/o/r"
	headSHA    = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	otherSHA   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	identityEn = "sandbox-apply-identity"
	workloadEn = "sandbox-apply"
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ JSON の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

// branchesJSON は、テストの分岐の宣言。admin が env を持つデプロイブランチ、production は env を持たない。
const branchesJSON = `{
  "deploy": [
    { "branch": "admin", "env": "admin", "from": ["release/"] },
    { "branch": "production", "release_base": true }
  ],
  "lines": { "release": "release/", "hotfix": "hotfix/" },
  "line_version": "v<major>.<minor>.<patch>",
  "revert": "revert/",
  "validation": { "env": "sandbox" }
}
`

// editorconfig-checker-enable

func testBranches(t *testing.T) branchdecl.Branches {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "branches.json")
	require.NoError(t, os.WriteFile(p, []byte(branchesJSON), 0o600))
	b, err := branchdecl.Read(p)
	require.NoError(t, err)
	require.NoError(t, branchdecl.Validate(b))
	return b
}

func at(minute int) time.Time { return time.Date(2026, 12, 13, 10, minute, 0, 0, time.UTC) }

func ptr[T any](v T) *T { return &v }

// page は偽の REST の1頁。
type page struct {
	body any
	raw  string
	next string
	err  error
}

// fakeGetter は、URL ごとに決めた頁を返す [getter]。読まれた URL を数える。
type fakeGetter struct {
	pages map[string]page
	calls map[string]int
}

func (f *fakeGetter) get(u string) ([]byte, string, error) {
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[u]++
	p, ok := f.pages[u]
	if !ok {
		return nil, "", xerrors.Wrapf(errAPI, "未知の URL %s", u)
	}
	if p.err != nil {
		return nil, "", p.err
	}
	if p.raw != "" || p.body == nil {
		return []byte(p.raw), p.next, nil
	}
	b, err := json.Marshal(p.body)
	if err != nil {
		panic(err)
	}
	return b, p.next, nil
}

// applyJob は、1つの apply の job の記録と、それを指す deployment。
type applyJob struct {
	dep deployment
	job job
}

// scenario は、照合が読む記録の一揃い。既定は、run 100・attempt 1 が headSHA を identity → workload の順に当てて
// 成功し、その後に apply が無い形である。
type scenario struct {
	identity []applyJob // 新しい順
	workload []applyJob // 新しい順
	attempts map[string]attemptRun
	jobs     map[string][]job
	pulls    map[int]pull
	extra    map[string]page
}

func app() *struct {
	Slug string `json:"slug"`
} {
	return &struct {
		Slug string `json:"slug"`
	}{Slug: actionsApp}
}

func recordName(r root, pr int, sha string) string {
	return fmt.Sprintf("%s for pull request %d from release/v0.2.0 to admin at %s", r.step, pr, sha)
}

func newApply(r root, env string, depID, jobID, runID int64, attempt int, sha string, created, stepStart int, conclusion string) applyJob {
	return applyJob{
		dep: deployment{ID: depID, SHA: sha, Ref: "release/v0.2.0", Environment: env, CreatedAt: at(created), App: app()},
		job: job{
			ID: jobID, RunID: runID, RunAttempt: attempt, HeadSHA: sha, Name: r.job, Status: "completed",
			Conclusion: ptr(conclusion), StartedAt: ptr(at(created)),
			Steps: []step{
				{Name: "Refuse stale commits", Conclusion: ptr("success"), StartedAt: ptr(at(created))},
				{Name: recordName(r, 42, sha), Conclusion: ptr(conclusion), StartedAt: ptr(at(stepStart))},
			},
		},
	}
}

func newScenario() *scenario {
	gates := make([]job, 0, len(gateJobs)+2)
	for i, g := range gateJobs {
		gates = append(gates, job{ID: int64(900 + i), Name: g, Conclusion: ptr("success")})
	}
	gates = append(gates, job{ID: 1001, Name: identity.job, Conclusion: ptr("success")}, job{ID: 1002, Name: workload.job, Conclusion: ptr("success")})
	return &scenario{
		identity: []applyJob{newApply(identity, identityEn, 501, 1001, 100, 1, headSHA, 0, 1, "success")},
		workload: []applyJob{newApply(workload, workloadEn, 502, 1002, 100, 1, headSHA, 4, 5, "success")},
		attempts: map[string]attemptRun{"100/1": goodAttempt(100, 1)},
		jobs:     map[string][]job{"100/1": gates},
		pulls:    map[int]pull{42: goodPull(42)},
		extra:    map[string]page{},
	}
}

func goodAttempt(runID int64, attempt int) attemptRun {
	r := attemptRun{
		ID: runID, RunAttempt: attempt, Path: workflowPath, Event: "pull_request", HeadSHA: headSHA, HeadBranch: "release/v0.2.0",
		Repository: &repoRef{ID: testRepoID}, HeadRepository: &repoRef{ID: testRepoID},
	}
	r.Actor = &struct {
		Login string `json:"login"`
	}{Login: "owner"}
	r.TriggeringActor = &struct {
		Login string `json:"login"`
	}{Login: "owner"}
	return r
}

func goodPull(n int) pull {
	var p pull
	p.Number = n
	p.Base.Ref = "admin"
	p.Head.Ref = "release/v0.2.0"
	p.Head.Repo = &repoRef{ID: testRepoID}
	p.User = &struct {
		Login string `json:"login"`
	}{Login: "owner"}
	return p
}

// getter は、scenario を URL ごとの頁にします。deployment は1頁に収める。
func (s *scenario) getter() *fakeGetter {
	pages := map[string]page{}
	a := api{base: testBase}
	for env, list := range map[string][]applyJob{identityEn: s.identity, workloadEn: s.workload} {
		deps := make([]deployment, 0, len(list))
		for _, x := range list {
			deps = append(deps, x.dep)
			pages[fmt.Sprintf("%s/deployments/%d/statuses?per_page=100", testBase, x.dep.ID)] = page{body: []deploymentStatus{
				{LogURL: fmt.Sprintf("https://github.com/%s/actions/runs/%d/job/%d", testRepo, x.job.RunID, x.job.ID)},
				{LogURL: ""},
			}}
			pages[fmt.Sprintf("%s/actions/jobs/%d", testBase, x.job.ID)] = page{body: x.job}
		}
		pages[a.deploymentsURL(env)] = page{body: deps}
	}
	for key, r := range s.attempts {
		pages[fmt.Sprintf("%s/actions/runs/%s", testBase, strings.Replace(key, "/", "/attempts/", 1))] = page{body: r}
	}
	for key, js := range s.jobs {
		pages[fmt.Sprintf("%s/actions/runs/%s/jobs?per_page=100", testBase, strings.Replace(key, "/", "/attempts/", 1))] = page{body: map[string]any{"total_count": len(js), "jobs": js}}
	}
	for n, p := range s.pulls {
		pages[fmt.Sprintf("%s/pulls/%d", testBase, n)] = page{body: p}
	}
	for u, p := range s.extra {
		pages[u] = p
	}
	return &fakeGetter{pages: pages}
}

func (s *scenario) verify(t *testing.T) (outcome, error) {
	t.Helper()
	return verify(api{g: s.getter(), base: testBase}, input{repo: testRepo, repoID: testRepoID, headSHA: headSHA, branches: testBranches(t)})
}

func Test_parseNext(t *testing.T) {
	t.Parallel()

	t.Run("rel=next の URL を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "https://x/2", parseNext(`<https://x/2>; rel="next", <https://x/9>; rel="last"`))
	})
	t.Run("next が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, parseNext(`<https://x/1>; rel="prev"`))
		assert.Empty(t, parseNext(""))
	})
}

func Test_httpGetter_get(t *testing.T) {
	t.Parallel()

	t.Run("token を付けて読み、Link の次の頁を返す", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
			w.Header().Set("Link", `<https://x/2>; rel="next"`)
			_, _ = w.Write([]byte(`[1]`))
		}))
		t.Cleanup(srv.Close)
		body, next, err := httpGetter{client: srv.Client(), token: "tok"}.get(srv.URL)
		require.NoError(t, err)
		assert.Equal(t, "[1]", string(body))
		assert.Equal(t, "https://x/2", next)
	})
	t.Run("200 でなければ errAPI", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
		t.Cleanup(srv.Close)
		_, _, err := httpGetter{client: srv.Client(), token: "tok"}.get(srv.URL)
		require.ErrorIs(t, err, errAPI)
	})
	t.Run("接続できなければ errAPI", func(t *testing.T) {
		t.Parallel()
		_, _, err := httpGetter{client: &http.Client{}, token: "tok"}.get("http://127.0.0.1:0/")
		require.ErrorIs(t, err, errAPI)
	})
	t.Run("URL として読めなければ errAPI", func(t *testing.T) {
		t.Parallel()
		_, _, err := httpGetter{client: &http.Client{}, token: "tok"}.get("://")
		require.ErrorIs(t, err, errAPI)
	})
}

func Test_api_getJSON(t *testing.T) {
	t.Parallel()

	t.Run("JSON を読み、次の頁を返す", func(t *testing.T) {
		t.Parallel()
		a := api{g: &fakeGetter{pages: map[string]page{"u": {raw: `{"id":3}`, next: "n"}}}}
		var d deployment
		next, err := a.getJSON("u", &d)
		require.NoError(t, err)
		assert.Equal(t, int64(3), d.ID)
		assert.Equal(t, "n", next)
	})
	t.Run("空の応答は errAPI", func(t *testing.T) {
		t.Parallel()
		a := api{g: &fakeGetter{pages: map[string]page{"u": {raw: " \n"}}}}
		_, err := a.getJSON("u", &deployment{})
		require.ErrorIs(t, err, errAPI)
	})
	t.Run("壊れた JSON は errAPI", func(t *testing.T) {
		t.Parallel()
		a := api{g: &fakeGetter{pages: map[string]page{"u": {raw: `{`}}}}
		_, err := a.getJSON("u", &deployment{})
		require.ErrorIs(t, err, errAPI)
	})
	t.Run("読み取りの失敗をそのまま返す", func(t *testing.T) {
		t.Parallel()
		a := api{g: &fakeGetter{pages: map[string]page{"u": {err: errAPI}}}}
		_, err := a.getJSON("u", &deployment{})
		require.ErrorIs(t, err, errAPI)
	})
}

func Test_api_one(t *testing.T) {
	t.Parallel()

	t.Run("1頁の資源を読む", func(t *testing.T) {
		t.Parallel()
		a := api{g: &fakeGetter{pages: map[string]page{"b/x": {raw: `{"id":1}`}}}, base: "b"}
		var d deployment
		require.NoError(t, a.one("/x", &d))
		assert.Equal(t, int64(1), d.ID)
	})
	t.Run("1つの資源に次の頁があれば errAPI", func(t *testing.T) {
		t.Parallel()
		a := api{g: &fakeGetter{pages: map[string]page{"b/x": {raw: `{"id":1}`, next: "b/x2"}}}, base: "b"}
		require.ErrorIs(t, a.one("/x", &deployment{}), errAPI)
	})
}

func Test_api_deploymentsURL(t *testing.T) {
	t.Parallel()

	t.Run("environment を query として逃がす", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "b/deployments?environment=a+b%26c&per_page=100", api{base: "b"}.deploymentsURL("a b&c"))
	})
}

func Test_started(t *testing.T) {
	t.Parallel()

	mk := func(steps ...step) job { return job{ID: 1, Steps: steps} }
	for name, c := range map[string]struct {
		j       job
		started bool
	}{
		"記録を持つ apply の step が成功している":  {mk(step{Name: recordName(identity, 1, headSHA), Conclusion: ptr("success"), StartedAt: ptr(at(1))}), true},
		"記録の無い古い名前の apply の step も開始": {mk(step{Name: identity.step, Conclusion: ptr("failure"), StartedAt: ptr(at(1))}), true},
		"取り消された apply の step も開始":     {mk(step{Name: identity.step, Conclusion: ptr("cancelled"), StartedAt: ptr(at(1))}), true},
		"skipped は開始していない":            {mk(step{Name: identity.step, Conclusion: ptr("skipped"), StartedAt: ptr(at(1))}), false},
		"apply の step が無ければ開始していない":   {mk(step{Name: "Refuse stale commits", Conclusion: ptr("failure"), StartedAt: ptr(at(1))}), false},
		"まだ始まっていない":                   {mk(step{Name: identity.step}), false},
		"別の root の step は数えない":        {mk(step{Name: workload.step, Conclusion: ptr("success"), StartedAt: ptr(at(1))}), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, ok, err := started(c.j, identity)
			require.NoError(t, err)
			assert.Equal(t, c.started, ok)
		})
	}
	t.Run("apply の step が2つあれば errRecord", func(t *testing.T) {
		t.Parallel()
		_, _, err := started(mk(step{Name: identity.step}, step{Name: identity.step}), identity)
		require.ErrorIs(t, err, errRecord)
	})
	t.Run("終わったのに開始時刻が無ければ errRecord", func(t *testing.T) {
		t.Parallel()
		_, _, err := started(mk(step{Name: identity.step, Conclusion: ptr("failure")}), identity)
		require.ErrorIs(t, err, errRecord)
	})
}

func Test_verify(t *testing.T) {
	t.Parallel()

	t.Run("成功元を特定する", func(t *testing.T) {
		t.Parallel()
		got, err := newScenario().verify(t)
		require.NoError(t, err)
		assert.True(t, got.found)
		assert.Equal(t, source{pr: 42, base: "admin", head: "release/v0.2.0", sha: headSHA, runID: 100, attempt: 1, identity: 1001, workload: 1002}, got.src)
	})

	t.Run("apply を開始した記録が1つも無ければ成功は無い", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		s.identity, s.workload = nil, nil
		got, err := s.verify(t)
		require.NoError(t, err)
		assert.False(t, got.found)
		assert.Contains(t, got.reason, "apply を開始した記録がありません")
	})

	// 失効: 成功元の後に CI が sandbox への apply を始めた。
	stale := map[string]func(s *scenario){
		"後に別の SHA の apply が成功している": func(s *scenario) {
			s.identity = append([]applyJob{newApply(identity, identityEn, 601, 2001, 200, 1, otherSHA, 10, 11, "success")}, s.identity...)
			s.workload = append([]applyJob{newApply(workload, workloadEn, 602, 2002, 200, 1, otherSHA, 14, 15, "success")}, s.workload...)
		},
		"後に別の SHA の identity だけが失敗している": func(s *scenario) {
			s.identity = append([]applyJob{newApply(identity, identityEn, 601, 2001, 200, 1, otherSHA, 10, 11, "failure")}, s.identity...)
		},
		"後に別の SHA の workload が取り消されている": func(s *scenario) {
			s.identity = append([]applyJob{newApply(identity, identityEn, 601, 2001, 200, 1, otherSHA, 10, 11, "success")}, s.identity...)
			s.workload = append([]applyJob{newApply(workload, workloadEn, 602, 2002, 200, 1, otherSHA, 14, 15, "cancelled")}, s.workload...)
		},
		"古い run の再実行が後に identity を当てている": func(s *scenario) {
			s.identity = append([]applyJob{newApply(identity, identityEn, 601, 3001, 50, 2, otherSHA, 20, 21, "success")}, s.identity...)
		},
		"同じ SHA の後の attempt が workload を失敗している": func(s *scenario) {
			s.identity = append([]applyJob{newApply(identity, identityEn, 601, 1101, 100, 2, headSHA, 10, 11, "success")}, s.identity...)
			s.workload = append([]applyJob{newApply(workload, workloadEn, 602, 1102, 100, 2, headSHA, 14, 15, "failure")}, s.workload...)
		},
	}
	for name, mutate := range stale {
		t.Run(name+"なら成功は無い", func(t *testing.T) {
			t.Parallel()
			s := newScenario()
			mutate(s)
			got, err := s.verify(t)
			require.NoError(t, err)
			assert.False(t, got.found)
			assert.NotEmpty(t, got.reason)
		})
	}

	t.Run("後の run が apply の前に止まったなら、成功は失効しない", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		refused := newApply(identity, identityEn, 601, 2001, 200, 1, otherSHA, 10, 11, "failure")
		refused.job.Steps[1] = step{Name: recordName(identity, 43, otherSHA), Conclusion: ptr("skipped"), StartedAt: ptr(at(10))}
		s.identity = append([]applyJob{refused}, s.identity...)
		got, err := s.verify(t)
		require.NoError(t, err)
		assert.True(t, got.found)
	})

	// 成功元にしない: 最後の apply の記録が条件を満たさない。
	notSource := map[string]func(s *scenario){
		"最後の apply が別の SHA": func(s *scenario) {
			s.identity = []applyJob{newApply(identity, identityEn, 501, 1001, 100, 1, otherSHA, 0, 1, "success")}
			s.workload = []applyJob{newApply(workload, workloadEn, 502, 1002, 100, 1, otherSHA, 4, 5, "success")}
		},
		"最後の workload が失敗": func(s *scenario) {
			s.workload = []applyJob{newApply(workload, workloadEn, 502, 1002, 100, 1, headSHA, 4, 5, "failure")}
		},
		"workload が identity より先に始まっている": func(s *scenario) {
			s.workload[0].job.Steps[1].StartedAt = ptr(at(1))
			s.identity[0].job.Steps[1].StartedAt = ptr(at(3))
			s.workload[0].dep.CreatedAt = at(4)
			s.workload[0].job.StartedAt = ptr(at(4))
		},
		"identity と workload が別の attempt": func(s *scenario) {
			s.workload[0].job.RunAttempt = 2
		},
		"apply の step が記録を持たない（古い名前）": func(s *scenario) {
			s.identity[0].job.Steps[1].Name = identity.step
		},
		"2つの記録の Pull Request が違う": func(s *scenario) {
			s.workload[0].job.Steps[1].Name = recordName(workload, 43, headSHA)
		},
		"記録の commit が job の commit と違う": func(s *scenario) {
			s.identity[0].job.Steps[1].Name = recordName(identity, 42, otherSHA)
			s.workload[0].job.Steps[1].Name = recordName(workload, 42, otherSHA)
		},
		"成功元の attempt の出所の検査が失敗": func(s *scenario) {
			s.jobs["100/1"][0].Conclusion = ptr("failure")
		},
		"成功元の attempt に出所の検査が無い": func(s *scenario) {
			s.jobs["100/1"] = s.jobs["100/1"][1:]
		},
		"成功元の run の workflow が違う": func(s *scenario) {
			r := s.attempts["100/1"]
			r.Path = ".github/workflows/other.yaml"
			s.attempts["100/1"] = r
		},
		"成功元の run の起動が pull_request でない": func(s *scenario) {
			r := s.attempts["100/1"]
			r.Event = "push"
			s.attempts["100/1"] = r
		},
		"成功元の run の head が fork": func(s *scenario) {
			r := s.attempts["100/1"]
			r.HeadRepository = &repoRef{ID: 99}
			s.attempts["100/1"] = r
		},
		"成功元の run の起動者が Dependabot": func(s *scenario) {
			r := s.attempts["100/1"]
			r.TriggeringActor.Login = dependabot
			s.attempts["100/1"] = r
		},
		"成功元の run の actor が Dependabot": func(s *scenario) {
			r := s.attempts["100/1"]
			r.Actor.Login = dependabot
			s.attempts["100/1"] = r
		},
		"成功元の run の head の branch が線でない": func(s *scenario) {
			r := s.attempts["100/1"]
			r.HeadBranch = "feature/x"
			s.attempts["100/1"] = r
		},
		"成功元の run の commit が違う": func(s *scenario) {
			r := s.attempts["100/1"]
			r.HeadSHA = otherSHA
			s.attempts["100/1"] = r
		},
		"Pull Request の base が env を持つデプロイブランチでない": func(s *scenario) {
			p := s.pulls[42]
			p.Base.Ref = "production"
			s.pulls[42] = p
		},
		"Pull Request の base が記録と違う": func(s *scenario) {
			s.identity[0].job.Steps[1].Name = strings.Replace(recordName(identity, 42, headSHA), "to admin", "to production", 1)
			s.workload[0].job.Steps[1].Name = strings.Replace(recordName(workload, 42, headSHA), "to admin", "to production", 1)
		},
		"Pull Request の head が線でない": func(s *scenario) {
			p := s.pulls[42]
			p.Head.Ref = "feature/x"
			s.pulls[42] = p
		},
		"Pull Request が fork のもの": func(s *scenario) {
			p := s.pulls[42]
			p.Head.Repo = &repoRef{ID: 99}
			s.pulls[42] = p
		},
		"Pull Request の作成者が Dependabot": func(s *scenario) {
			p := s.pulls[42]
			p.User.Login = dependabot
			s.pulls[42] = p
		},
	}
	for name, mutate := range notSource {
		t.Run(name+"なら成功は無い", func(t *testing.T) {
			t.Parallel()
			s := newScenario()
			mutate(s)
			got, err := s.verify(t)
			require.NoError(t, err)
			assert.False(t, got.found)
			assert.NotEmpty(t, got.reason)
		})
	}

	// 読み切れない: 記録の欠落・頁・順の曖昧さは照合の失敗。
	unreadable := map[string]func(s *scenario){
		"deployment を Actions 以外が作った": func(s *scenario) { s.identity[0].dep.App = nil },
		"deployment が job の開始より後に作られた": func(s *scenario) {
			s.identity[0].dep.CreatedAt = at(30)
		},
		"deployment の environment が違う":  func(s *scenario) { s.identity[0].dep.Environment = "other" },
		"deployment と job の commit が違う": func(s *scenario) { s.identity[0].dep.SHA = otherSHA },
		"identity の environment の deployment が workload の job を指す": func(s *scenario) {
			s.identity[0].job.Name = workload.job
		},
		"2つの deployment が同じ job を指す": func(s *scenario) {
			dup := s.identity[0]
			dup.dep.ID = 599
			s.identity = append(s.identity, dup)
		},
		"同じ作成の時刻に、開始した apply が2つある": func(s *scenario) {
			s.identity = append(s.identity, newApply(identity, identityEn, 499, 999, 90, 1, otherSHA, 0, 1, "success"))
		},
		"job の開始時刻が無い": func(s *scenario) { s.identity[0].job.StartedAt = nil },
	}
	for name, mutate := range unreadable {
		t.Run(name+"なら errRecord", func(t *testing.T) {
			t.Parallel()
			s := newScenario()
			mutate(s)
			_, err := s.verify(t)
			require.ErrorIs(t, err, errRecord)
		})
	}

	t.Run("status の log_url が job として読めなければ errRecord", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		s.extra[testBase+"/deployments/501/statuses?per_page=100"] = page{body: []deploymentStatus{{LogURL: "https://example.com/x"}}}
		_, err := s.verify(t)
		require.ErrorIs(t, err, errRecord)
	})
	t.Run("status の log_url が別のリポジトリなら errRecord", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		s.extra[testBase+"/deployments/501/statuses?per_page=100"] = page{body: []deploymentStatus{{LogURL: "https://github.com/x/y/actions/runs/100/job/1001"}}}
		_, err := s.verify(t)
		require.ErrorIs(t, err, errRecord)
	})
	t.Run("status が別々の job を指せば errRecord", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		s.extra[testBase+"/deployments/501/statuses?per_page=100"] = page{body: []deploymentStatus{
			{LogURL: "https://github.com/o/r/actions/runs/100/job/1001"}, {LogURL: "https://github.com/o/r/actions/runs/100/job/1009"},
		}}
		_, err := s.verify(t)
		require.ErrorIs(t, err, errRecord)
	})
	t.Run("job の記録が log_url の run と合わなければ errRecord", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		s.extra[testBase+"/deployments/501/statuses?per_page=100"] = page{body: []deploymentStatus{{LogURL: "https://github.com/o/r/actions/runs/101/job/1001"}}}
		_, err := s.verify(t)
		require.ErrorIs(t, err, errRecord)
	})
	t.Run("成功元の attempt の job を読み切れなければ errRecord", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		s.extra[testBase+"/actions/runs/100/attempts/1/jobs?per_page=100"] = page{body: map[string]any{"total_count": 99, "jobs": s.jobs["100/1"]}}
		_, err := s.verify(t)
		require.ErrorIs(t, err, errRecord)
	})
	t.Run("成功元の attempt の記録が合わなければ errRecord", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		r := s.attempts["100/1"]
		r.RunAttempt = 2
		s.attempts["100/1"] = r
		_, err := s.verify(t)
		require.ErrorIs(t, err, errRecord)
	})
	t.Run("Pull Request の記録の番号が合わなければ errRecord", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		p := s.pulls[42]
		p.Number = 41
		s.pulls[42] = p
		_, err := s.verify(t)
		require.ErrorIs(t, err, errRecord)
	})
	for name, u := range map[string]string{
		"deployment の一覧":    testBase + "/deployments?environment=sandbox-apply&per_page=100",
		"status":            testBase + "/deployments/502/statuses?per_page=100",
		"job":               testBase + "/actions/jobs/1002",
		"attempt":           testBase + "/actions/runs/100/attempts/1",
		"attempt の job の一覧": testBase + "/actions/runs/100/attempts/1/jobs?per_page=100",
		"Pull Request":      testBase + "/pulls/42",
	} {
		t.Run(name+"を読めなければ errAPI", func(t *testing.T) {
			t.Parallel()
			s := newScenario()
			s.extra[u] = page{err: xerrors.Wrap(errAPI, "HTTP 502")}
			_, err := s.verify(t)
			require.ErrorIs(t, err, errAPI)
		})
	}

	t.Run("deployment の次の頁を読み進めて、後の頁の成功元を特定する", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		refused := newApply(identity, identityEn, 601, 2001, 200, 1, otherSHA, 10, 11, "failure")
		refused.job.Steps[1] = step{Name: identity.step, Conclusion: ptr("skipped"), StartedAt: ptr(at(10))}
		g := s.getter()
		first := api{base: testBase}.deploymentsURL(identityEn)
		second := first + "&page=2"
		g.pages[first] = page{body: []deployment{refused.dep}, next: second}
		g.pages[second] = page{body: []deployment{s.identity[0].dep}}
		g.pages[testBase+"/deployments/601/statuses?per_page=100"] = page{body: []deploymentStatus{{LogURL: "https://github.com/o/r/actions/runs/200/job/2001"}}}
		g.pages[testBase+"/actions/jobs/2001"] = page{body: refused.job}
		got, err := verify(api{g: g, base: testBase}, input{repo: testRepo, repoID: testRepoID, headSHA: headSHA, branches: testBranches(t)})
		require.NoError(t, err)
		assert.True(t, got.found)
		assert.Equal(t, 1, g.calls[second])
	})
	t.Run("deployment の次の頁を読めなければ errAPI", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		refused := newApply(identity, identityEn, 601, 2001, 200, 1, otherSHA, 10, 11, "failure")
		refused.job.Steps[1] = step{Name: identity.step, Conclusion: ptr("skipped"), StartedAt: ptr(at(10))}
		g := s.getter()
		first := api{base: testBase}.deploymentsURL(identityEn)
		g.pages[first] = page{body: []deployment{refused.dep}, next: first + "&page=2"}
		g.pages[testBase+"/deployments/601/statuses?per_page=100"] = page{body: []deploymentStatus{{LogURL: "https://github.com/o/r/actions/runs/200/job/2001"}}}
		g.pages[testBase+"/actions/jobs/2001"] = page{body: refused.job}
		_, err := verify(api{g: g, base: testBase}, input{repo: testRepo, repoID: testRepoID, headSHA: headSHA, branches: testBranches(t)})
		require.ErrorIs(t, err, errAPI)
	})
	t.Run("最新の開始を見つけたら、それより前に作られた deployment は読まない", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		s.identity = append(s.identity, newApply(identity, identityEn, 400, 800, 80, 1, otherSHA, 0, 1, "success"))
		s.identity[1].dep.CreatedAt = at(0).Add(-time.Hour)
		g := s.getter()
		_, err := verify(api{g: g, base: testBase}, input{repo: testRepo, repoID: testRepoID, headSHA: headSHA, branches: testBranches(t)})
		require.NoError(t, err)
		assert.Zero(t, g.calls[testBase+"/actions/jobs/800"])
	})
	t.Run("検証の器の env が宣言に無ければ errRecord", func(t *testing.T) {
		t.Parallel()
		b := testBranches(t)
		b.Validation = nil
		_, err := verify(api{g: newScenario().getter(), base: testBase}, input{repo: testRepo, repoID: testRepoID, headSHA: headSHA, branches: b})
		require.ErrorIs(t, err, errRecord)
	})
}

func Test_latestStarted(t *testing.T) {
	t.Parallel()

	in := func(t *testing.T) input {
		return input{repo: testRepo, repoID: testRepoID, headSHA: headSHA, branches: testBranches(t)}
	}
	t.Run("新しい順で最初に開始した job を返す", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		refused := newApply(identity, identityEn, 601, 2001, 200, 1, otherSHA, 10, 11, "failure")
		refused.job.Steps[1].Conclusion = ptr("skipped")
		s.identity = append([]applyJob{refused}, s.identity...)
		j, ok, err := latestStarted(api{g: s.getter(), base: testBase}, in(t), identityEn, identity)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, int64(1001), j.ID)
	})
	t.Run("開始した job が無ければ ok が偽", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		s.identity[0].job.Steps[1].Conclusion = ptr("skipped")
		_, ok, err := latestStarted(api{g: s.getter(), base: testBase}, in(t), identityEn, identity)
		require.NoError(t, err)
		assert.False(t, ok)
	})
	t.Run("apply の step が2つある job は errRecord", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		s.identity[0].job.Steps = append(s.identity[0].job.Steps, s.identity[0].job.Steps[1])
		_, _, err := latestStarted(api{g: s.getter(), base: testBase}, in(t), identityEn, identity)
		require.ErrorIs(t, err, errRecord)
	})
}

func Test_deploymentJob(t *testing.T) {
	t.Parallel()

	t.Run("deployment が指す job の記録を返す", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		j, err := deploymentJob(api{g: s.getter(), base: testBase}, input{repo: testRepo}, s.identity[0].dep, identityEn, identity)
		require.NoError(t, err)
		assert.Equal(t, int64(1001), j.ID)
	})
	t.Run("log_url の無い status だけなら errRecord", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		s.extra[testBase+"/deployments/501/statuses?per_page=100"] = page{body: []deploymentStatus{{LogURL: ""}}}
		_, err := deploymentJob(api{g: s.getter(), base: testBase}, input{repo: testRepo}, s.identity[0].dep, identityEn, identity)
		require.ErrorIs(t, err, errRecord)
	})
	t.Run("log_url の id が桁あふれなら errRecord", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		s.extra[testBase+"/deployments/501/statuses?per_page=100"] = page{body: []deploymentStatus{{LogURL: "https://github.com/o/r/actions/runs/100/job/99999999999999999999"}}}
		_, err := deploymentJob(api{g: s.getter(), base: testBase}, input{repo: testRepo}, s.identity[0].dep, identityEn, identity)
		require.ErrorIs(t, err, errRecord)
	})
}

func Test_sourceJobs(t *testing.T) {
	t.Parallel()

	s := newScenario()
	id, wl := s.identity[0].job, s.workload[0].job
	t.Run("成功した2つの apply が順に走れば理由は空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, sourceJobs(id, wl, headSHA))
	})
	t.Run("job が終わっていなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		j := wl
		j.Status = "in_progress"
		assert.Contains(t, sourceJobs(id, j, headSHA), "成功していません")
	})
	t.Run("job が成功でも apply の step が失敗なら理由を返す", func(t *testing.T) {
		t.Parallel()
		j := wl
		j.Steps = []step{{Name: recordName(workload, 42, headSHA), Conclusion: ptr("failure"), StartedAt: ptr(at(5))}}
		assert.Contains(t, sourceJobs(id, j, headSHA), "apply の step が成功していません")
	})
	t.Run("同時に始まったなら理由を返す", func(t *testing.T) {
		t.Parallel()
		j := wl
		j.Steps = []step{{Name: recordName(workload, 42, headSHA), Conclusion: ptr("success"), StartedAt: ptr(at(1))}}
		assert.Contains(t, sourceJobs(id, j, headSHA), "後に始まっていません")
	})
}

func Test_records(t *testing.T) {
	t.Parallel()

	s := newScenario()
	t.Run("2つの記録を読む", func(t *testing.T) {
		t.Parallel()
		got, reason := records(s.identity[0].job, s.workload[0].job)
		assert.Empty(t, reason)
		assert.Equal(t, source{pr: 42, head: "release/v0.2.0", base: "admin", sha: headSHA}, got)
	})
	t.Run("番号が桁あふれなら理由を返す", func(t *testing.T) {
		t.Parallel()
		j := s.identity[0].job
		j.Steps = []step{{Name: fmt.Sprintf("%s for pull request 99999999999999999999 from release/v0.2.0 to admin at %s", identity.step, headSHA), Conclusion: ptr("success"), StartedAt: ptr(at(1))}}
		_, reason := records(j, s.workload[0].job)
		assert.Contains(t, reason, "番号を読めません")
	})
}

func Test_attemptChecks(t *testing.T) {
	t.Parallel()

	t.Run("条件を満たせば理由は空", func(t *testing.T) {
		t.Parallel()
		reason, err := attemptChecks(api{g: newScenario().getter(), base: testBase}, input{repoID: testRepoID, headSHA: headSHA, branches: testBranches(t)}, 100, 1)
		require.NoError(t, err)
		assert.Empty(t, reason)
	})
	t.Run("前提の job が2つあれば理由を返す", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		s.jobs["100/1"] = append(s.jobs["100/1"], s.jobs["100/1"][0])
		reason, err := attemptChecks(api{g: s.getter(), base: testBase}, input{repoID: testRepoID, headSHA: headSHA, branches: testBranches(t)}, 100, 1)
		require.NoError(t, err)
		assert.Contains(t, reason, "2 件")
	})
}

func Test_pullChecks(t *testing.T) {
	t.Parallel()

	rec := source{pr: 42, base: "admin", head: "release/v0.2.0", sha: headSHA}
	t.Run("条件を満たせば理由は空", func(t *testing.T) {
		t.Parallel()
		reason, err := pullChecks(api{g: newScenario().getter(), base: testBase}, input{repoID: testRepoID, branches: testBranches(t)}, rec)
		require.NoError(t, err)
		assert.Empty(t, reason)
	})
	t.Run("記録の commit が完全な SHA でなければ errRecord", func(t *testing.T) {
		t.Parallel()
		r := rec
		r.sha = "abc"
		_, err := pullChecks(api{g: newScenario().getter(), base: testBase}, input{repoID: testRepoID, branches: testBranches(t)}, r)
		require.ErrorIs(t, err, errRecord)
	})
	t.Run("作成者が無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		s := newScenario()
		p := s.pulls[42]
		p.User = nil
		s.pulls[42] = p
		reason, err := pullChecks(api{g: s.getter(), base: testBase}, input{repoID: testRepoID, branches: testBranches(t)}, rec)
		require.NoError(t, err)
		assert.Contains(t, reason, "作成者")
	})
}

// env は、run に渡す環境変数。
func env(dir string, override map[string]string) func(string) string {
	m := map[string]string{
		"GH_TOKEN": "tok", "GITHUB_REPOSITORY": testRepo, "GITHUB_REPOSITORY_ID": "7", "HEAD_SHA": headSHA,
		"GITHUB_OUTPUT": filepath.Join(dir, "out"), "GITHUB_STEP_SUMMARY": filepath.Join(dir, "summary"),
	}
	for k, v := range override {
		m[k] = v
	}
	return func(k string) string { return m[k] }
}

// repoDir は、branches.json を置いた作業ディレクトリ。
func repoDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, branchdecl.File)
	require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
	require.NoError(t, os.WriteFile(p, []byte(branchesJSON), 0o600))
	return dir
}

func Test_run(t *testing.T) {
	t.Parallel()

	read := func(t *testing.T, p string) string {
		t.Helper()
		b, err := os.ReadFile(p)
		require.NoError(t, err)
		return string(b)
	}

	t.Run("観察の間は、成功元を特定しても apply を指示し、成功元を出力に残す", func(t *testing.T) {
		t.Parallel()
		dir := repoDir(t)
		var out bytes.Buffer
		require.NoError(t, run(env(dir, nil), newScenario().getter(), "https://api.test", dir, false, &out))
		got := read(t, filepath.Join(dir, "out"))
		assert.Contains(t, got, "decision=apply\nobserved=reuse\nsource-run=100\nsource-attempt=1\nsource-sha="+headSHA+"\nsource-pr=42\n")
		assert.Contains(t, read(t, filepath.Join(dir, "summary")), "observed=reuse")
	})
	t.Run("省くことを許せば、成功元を特定したときに reuse を指示する", func(t *testing.T) {
		t.Parallel()
		dir := repoDir(t)
		var out bytes.Buffer
		require.NoError(t, run(env(dir, nil), newScenario().getter(), "https://api.test", dir, true, &out))
		assert.True(t, strings.HasPrefix(read(t, filepath.Join(dir, "out")), "decision=reuse\nobserved=reuse\n"))
	})
	t.Run("成功が無ければ apply を指示し、理由を要約に出す", func(t *testing.T) {
		t.Parallel()
		dir := repoDir(t)
		s := newScenario()
		s.workload[0].job.Conclusion = ptr("failure")
		var out bytes.Buffer
		require.NoError(t, run(env(dir, nil), s.getter(), "https://api.test", dir, true, &out))
		assert.Equal(t, "decision=apply\nobserved=none\n", read(t, filepath.Join(dir, "out")))
		assert.Contains(t, out.String(), "有効な成功はありません")
	})
	t.Run("観察の間は、読み切れなくても apply を指示して成功する", func(t *testing.T) {
		t.Parallel()
		dir := repoDir(t)
		s := newScenario()
		s.identity[0].dep.App = nil
		var out bytes.Buffer
		require.NoError(t, run(env(dir, nil), s.getter(), "https://api.test", dir, false, &out))
		assert.Equal(t, "decision=apply\nobserved=unreadable\n", read(t, filepath.Join(dir, "out")))
		assert.Contains(t, out.String(), "記録を読み切れません")
	})
	t.Run("省くことを許せば、読み切れないときは失敗し、出力を書かない", func(t *testing.T) {
		t.Parallel()
		dir := repoDir(t)
		s := newScenario()
		s.identity[0].dep.App = nil
		var out bytes.Buffer
		require.ErrorIs(t, run(env(dir, nil), s.getter(), "https://api.test", dir, true, &out), errRecord)
		_, err := os.Stat(filepath.Join(dir, "out"))
		require.ErrorIs(t, err, os.ErrNotExist)
	})
	for name, override := range map[string]map[string]string{
		"GH_TOKEN が無い":                       {"GH_TOKEN": ""},
		"GITHUB_REPOSITORY が owner/repo でない": {"GITHUB_REPOSITORY": "o"},
		"GITHUB_REPOSITORY_ID が数字でない":        {"GITHUB_REPOSITORY_ID": "x"},
		"HEAD_SHA が短い":                       {"HEAD_SHA": "abc"},
		"GITHUB_OUTPUT が無い":                  {"GITHUB_OUTPUT": ""},
	} {
		t.Run(name+"なら errUsage", func(t *testing.T) {
			t.Parallel()
			dir := repoDir(t)
			var out bytes.Buffer
			require.ErrorIs(t, run(env(dir, override), newScenario().getter(), "https://api.test", dir, false, &out), errUsage)
		})
	}
	t.Run("branches.json を読めなければ失敗する", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		var out bytes.Buffer
		require.ErrorIs(t, run(env(dir, nil), newScenario().getter(), "https://api.test", dir, false, &out), os.ErrNotExist)
	})
	t.Run("出力先に書けなければ errWrite", func(t *testing.T) {
		t.Parallel()
		dir := repoDir(t)
		var out bytes.Buffer
		require.ErrorIs(t, run(env(dir, map[string]string{"GITHUB_OUTPUT": filepath.Join(dir, "missing", "out")}), newScenario().getter(), "https://api.test", dir, false, &out), errWrite)
	})
}

func Test_readInput(t *testing.T) {
	t.Parallel()

	t.Run("環境変数と宣言を読む", func(t *testing.T) {
		t.Parallel()
		dir := repoDir(t)
		in, output, summary, err := readInput(env(dir, nil), dir)
		require.NoError(t, err)
		assert.Equal(t, testRepo, in.repo)
		assert.Equal(t, testRepoID, in.repoID)
		assert.Equal(t, headSHA, in.headSHA)
		assert.Equal(t, "sandbox", in.branches.ValidationEnv())
		assert.Equal(t, filepath.Join(dir, "out"), output)
		assert.Equal(t, filepath.Join(dir, "summary"), summary)
	})
	t.Run("宣言が規則に反すれば失敗する", func(t *testing.T) {
		t.Parallel()
		dir := repoDir(t)
		require.NoError(t, os.WriteFile(filepath.Join(dir, branchdecl.File), []byte(strings.Replace(branchesJSON, `"release_base": true`, `"release_base": false`, 1)), 0o600))
		_, _, _, err := readInput(env(dir, nil), dir)
		require.ErrorIs(t, err, branchdecl.ErrDeclaration)
	})
	t.Run("GITHUB_REPOSITORY_ID が 0 なら errUsage", func(t *testing.T) {
		t.Parallel()
		dir := repoDir(t)
		_, _, _, err := readInput(env(dir, map[string]string{"GITHUB_REPOSITORY_ID": "0"}), dir)
		require.ErrorIs(t, err, errUsage)
	})
}

func Test_decide(t *testing.T) {
	t.Parallel()

	found := outcome{found: true, src: source{pr: 42, sha: headSHA, runID: 100, attempt: 1, identity: 1001, workload: 1002}}
	t.Run("読み切れなければ apply と unreadable", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"decision=apply", "observed=unreadable"}, decide(found, errRecord, true))
	})
	t.Run("成功が無ければ apply と none", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"decision=apply", "observed=none"}, decide(outcome{}, nil, true))
	})
	t.Run("観察の間は成功元があっても apply", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "decision=apply", decide(found, nil, false)[0])
	})
	t.Run("許せば reuse と成功元の値", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"decision=reuse", "observed=reuse", "source-run=100", "source-attempt=1", "source-sha=" + headSHA,
			"source-pr=42", "source-identity-job=1001", "source-workload-job=1002",
		}, decide(found, nil, true))
	})
}

func Test_render(t *testing.T) {
	t.Parallel()

	t.Run("出力の行と、読めない理由を出す", func(t *testing.T) {
		t.Parallel()
		got := render([]string{"decision=apply"}, "", errRecord)
		assert.Contains(t, got, "- `decision=apply`")
		assert.Contains(t, got, "⚠️ 記録を読み切れません")
	})
	t.Run("成功が無い理由を出す", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, render(nil, "x", nil), "ℹ️ 有効な成功はありません: x")
	})
	t.Run("理由が無ければ行だけ", func(t *testing.T) {
		t.Parallel()
		got := render([]string{"a"}, "", nil)
		assert.NotContains(t, got, "⚠️")
		assert.NotContains(t, got, "ℹ️")
	})
}

func Test_writeOutput(t *testing.T) {
	t.Parallel()

	t.Run("行を追記する", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "out")
		require.NoError(t, os.WriteFile(p, []byte("x=1\n"), 0o600))
		require.NoError(t, writeOutput(p, []string{"a=b", "c=d"}))
		b, err := os.ReadFile(p)
		require.NoError(t, err)
		assert.Equal(t, "x=1\na=b\nc=d\n", string(b))
	})
	t.Run("開けなければ errWrite", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, writeOutput(filepath.Join(t.TempDir(), "no", "out"), []string{"a"}), errWrite)
	})
}

func Test_write(t *testing.T) {
	t.Parallel()

	t.Run("out と summary に書く", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "s")
		var out bytes.Buffer
		require.NoError(t, write(p, "t", &out))
		b, err := os.ReadFile(p)
		require.NoError(t, err)
		assert.Equal(t, "t", string(b))
		assert.Equal(t, "t", out.String())
	})
	t.Run("summary が空なら out だけ", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.NoError(t, write("", "t", &out))
		assert.Equal(t, "t", out.String())
	})
	t.Run("summary を開けなければ errWrite", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		require.ErrorIs(t, write(filepath.Join(t.TempDir(), "no", "s"), "t", &out), errWrite)
	})
}
