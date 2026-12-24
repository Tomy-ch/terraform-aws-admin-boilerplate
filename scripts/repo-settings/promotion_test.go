package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/workflow"
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ JSON と YAML の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

func prBody(state string, merged bool, head, base string) string {
	return fmt.Sprintf(`{"state": %q, "merged": %t, "head": {"sha": %q}, "base": {"ref": %q}}`, state, merged, head, base)
}

const prTarget = "GET /repos/o/r/pulls/7"

func Test_fetchPromotionPR(t *testing.T) {
	t.Parallel()

	read := func(t *testing.T, body, number, head string) (promotionPR, *fakeGitHub, error) {
		t.Helper()
		f, c := newFakeGitHub(t, map[string]fakeResponse{prTarget: ok(body)})
		a, err := newPromotionAPI(c, repo)
		require.NoError(t, err)
		pr, err := fetchPromotionPR(a, number, head)
		return pr, f, err
	}

	t.Run("head が一致すれば Pull Request の欄を返す", func(t *testing.T) {
		t.Parallel()
		pr, _, err := read(t, prBody("open", false, testHead, "admin"), "7", testHead)
		require.NoError(t, err)
		assert.Equal(t, "open", pr.State)
		assert.Equal(t, "admin", pr.Base.Ref)
	})
	t.Run("head が指定と違えば失敗する", func(t *testing.T) {
		t.Parallel()
		_, _, err := read(t, prBody("open", false, strings.Repeat("2", 40), "admin"), "7", testHead)
		require.ErrorIs(t, err, errPromotionPR)
	})
	for name, body := range map[string]string{
		"head が無い":   `{"state": "open", "merged": false, "base": {"ref": "admin"}}`,
		"base が無い":   `{"state": "open", "merged": false, "head": {"sha": "` + testHead + `"}}`,
		"merged が無い": `{"state": "open", "head": {"sha": "` + testHead + `"}, "base": {"ref": "admin"}}`,
		"state が無い":  `{"merged": false, "head": {"sha": "` + testHead + `"}, "base": {"ref": "admin"}}`,
	} {
		t.Run(name+"応答は読めない", func(t *testing.T) {
			t.Parallel()
			_, _, err := read(t, body, "7", testHead)
			require.ErrorIs(t, err, ghactions.ErrAPI)
		})
	}
	for name, in := range map[string][2]string{
		"番号が数でない":           {"x", testHead},
		"番号が0":              {"0", testHead},
		"番号が空":              {"", testHead},
		"head が完全な sha でない": {"7", testHead[:39]},
	} {
		t.Run(name+"なら問い合わせずに使い方の誤り", func(t *testing.T) {
			t.Parallel()
			_, f, err := read(t, prBody("open", false, testHead, "admin"), in[0], in[1])
			require.ErrorIs(t, err, errUsage)
			assert.Zero(t, requestCount(f))
		})
	}
}

func Test_deployOf(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeFile(t, root, branchesFile, sourceBranches)
	b, err := readBranches(root)
	require.NoError(t, err)
	pr := func(base string) promotionPR {
		p := promotionPR{}
		require.NoError(t, json.Unmarshal([]byte(prBody("open", false, testHead, base)), &p))
		return p
	}

	t.Run("base がデプロイブランチならそれを返す", func(t *testing.T) {
		t.Parallel()
		d, err := deployOf(b, pr("production"), "7")
		require.NoError(t, err)
		assert.Equal(t, "prd", d.Env)
	})
	t.Run("base がデプロイブランチでなければ失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := deployOf(b, pr("release/v1"), "7")
		require.ErrorIs(t, err, errPromotionPR)
	})
}

func Test_newPromotionAPI(t *testing.T) {
	t.Parallel()

	t.Run("token が無ければ errNoToken", func(t *testing.T) {
		t.Parallel()
		_, err := newPromotionAPI(githubClient{}, repo)
		require.ErrorIs(t, err, errNoToken)
	})
	t.Run("REST の根の下の repo を指す", func(t *testing.T) {
		t.Parallel()
		a, err := newPromotionAPI(githubClient{base: "https://api.test", token: "t"}, repo)
		require.NoError(t, err)
		assert.Equal(t, "https://api.test/repos/o/r", a.Base)
	})
}

// mergeSourceRoutes は、#7（head は head、base は admin）が open で、デフォルトブランチが release/v1、admin の先頭が tip で、
// release/v1 の head への push の線の検証が成功している GitHub の代役の経路。
func mergeSourceRoutes(t *testing.T, head, tip string) map[string]fakeResponse {
	t.Helper()
	routes := lineRoutes(t, testLine, head, lineRun{})
	routes[prTarget] = ok(prBody("open", false, head, "admin"))
	routes["GET /repos/o/r"] = ok(`{"default_branch": "release/v1"}`)
	routes["GET /repos/o/r/git/ref/heads/admin"] = ok(`{"object": {"sha": "` + tip + `", "type": "commit"}}`)
	return routes
}

func Test_mergeSource(t *testing.T) {
	t.Parallel()

	r := newSourceRepo(t)
	merge := func(t *testing.T, routes map[string]fakeResponse, head string) (string, error) {
		t.Helper()
		_, c := newFakeGitHub(t, routes)
		var out bytes.Buffer
		err := mergeSource(r.dir, c, repo, "7", head, realGit, &out)
		return out.String(), err
	}

	t.Run("open な昇格の head が、今の先頭とデフォルトブランチで出所の検査と線の検証を通れば成功する", func(t *testing.T) {
		t.Parallel()
		out, err := merge(t, mergeSourceRoutes(t, r.head, r.base), r.head)
		require.NoError(t, err)
		assert.Contains(t, out, "線の検証が成功しています")
		assert.Contains(t, out, "gh pr merge 7 --repo o/r --merge --match-head-commit "+r.head, "merge を確かめたリポジトリと head に限る形を出す")
	})
	t.Run("線の検証の run が無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		routes := mergeSourceRoutes(t, r.head, r.base)
		routes[lineRunsTarget(testLine, r.head)] = ok(`{"total_count": 0, "workflow_runs": []}`)
		_, err := merge(t, routes, r.head)
		require.ErrorIs(t, err, errLineVerify)
	})
	t.Run("宛先の今の先頭を base の commit に使い、線に無い変更を持つ先頭なら拒む", func(t *testing.T) {
		t.Parallel()
		_, err := merge(t, mergeSourceRoutes(t, r.head, r.ahead), r.head)
		require.ErrorIs(t, err, errSource)
		assert.Contains(t, err.Error(), "一致しません")
	})
	t.Run("今のデフォルトブランチが from の線でなければ拒む", func(t *testing.T) {
		t.Parallel()
		routes := mergeSourceRoutes(t, r.head, r.base)
		routes["GET /repos/o/r"] = ok(`{"default_branch": "hotfix/v1"}`)
		_, err := merge(t, routes, r.head)
		require.ErrorIs(t, err, errSource)
	})
	t.Run("base がデプロイブランチでなければ失敗する", func(t *testing.T) {
		t.Parallel()
		routes := mergeSourceRoutes(t, r.head, r.base)
		routes[prTarget] = ok(prBody("open", false, r.head, "release/v1"))
		_, err := merge(t, routes, r.head)
		require.ErrorIs(t, err, errPromotionPR)
	})
	t.Run("Pull Request が open でなければ失敗する", func(t *testing.T) {
		t.Parallel()
		routes := mergeSourceRoutes(t, r.head, r.base)
		routes[prTarget] = ok(prBody("closed", true, r.head, "admin"))
		_, err := merge(t, routes, r.head)
		require.ErrorIs(t, err, errPromotionPR)
	})
	t.Run("デフォルトブランチを読めなければ失敗する", func(t *testing.T) {
		t.Parallel()
		routes := mergeSourceRoutes(t, r.head, r.base)
		routes["GET /repos/o/r"] = ok(`{"default_branch": ""}`)
		_, err := merge(t, routes, r.head)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})
	t.Run("宛先の先頭を読めなければ失敗する", func(t *testing.T) {
		t.Parallel()
		routes := mergeSourceRoutes(t, r.head, r.base)
		delete(routes, "GET /repos/o/r/git/ref/heads/admin")
		_, err := merge(t, routes, r.head)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})
	t.Run("token が無ければ問い合わせずに errNoToken", func(t *testing.T) {
		t.Parallel()
		f, c := newFakeGitHub(t, map[string]fakeResponse{})
		c.token = ""
		require.ErrorIs(t, mergeSource(r.dir, c, repo, "7", r.head, realGit, &bytes.Buffer{}), errNoToken)
		assert.Zero(t, requestCount(f))
	})
	t.Run("宣言を読めなければ問い合わせずに失敗する", func(t *testing.T) {
		t.Parallel()
		f, c := newFakeGitHub(t, map[string]fakeResponse{})
		require.Error(t, mergeSource(t.TempDir(), c, repo, "7", r.head, realGit, &bytes.Buffer{}))
		assert.Zero(t, requestCount(f))
	})
}

const reporterChecks = `{"checks": [
  {"name": "plan-admin", "workflow": "plan.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "admin", "contexts": ["plan-admin-identity"]}
]}`

const (
	gateAdminWorkflow = `on:
  pull_request:
jobs:
  deploy-source-check-admin:
    runs-on: x
  run-plan-admin-identity:
    runs-on: x
  plan-admin-identity:
    runs-on: x
`
	lineVerifyFixture = `on:
  push:
jobs:
  call-hygiene:
    uses: ./.github/workflows/hygiene.yaml
  line-gate:
    runs-on: x
`
	prGateFixture = `on:
  pull_request:
jobs:
  gate:
    name: gate
    runs-on: x
`
)

// writeReporterTree は、admin の ruleset が required とする3つの context（deploy-source-check-admin・plan-admin-identity・
// line-gate）を、それぞれ1つの workflow の job が持つ木を root に書く。
func writeReporterTree(t *testing.T, root string) {
	t.Helper()
	writeFile(t, root, branchesFile, sourceBranches)
	writeFile(t, root, checksdecl.File, reporterChecks)
	writeFile(t, root, workflowsDir+"/deploy-gate-admin.yaml", gateAdminWorkflow)
	writeFile(t, root, workflowsDir+"/line-verify.yaml", lineVerifyFixture)
	writeFile(t, root, workflowsDir+"/pr-gate.yaml", prGateFixture)
	writeFile(t, root, workflowsDir+"/README.md", "line-gate:\n")
}

func reporterRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeReporterTree(t, root)
	return root
}

// reporterRepo は、宛先の merge の前の先頭 base（writeReporterTree の木）と、候補の木を持つ head と、base に head を merge した
// merge commit を持つ一時のリポジトリ。candidate は head の木を変え、作業ツリーは merge の後の木のまま残す。
type reporterRepo struct {
	dir, base, head, merge string
}

func newReporterRepo(t *testing.T, candidate func(dir string)) reporterRepo {
	t.Helper()
	dir := t.TempDir()
	gitT(t, dir, "init", "-q", "-b", "admin")
	writeReporterTree(t, dir)
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "base")
	r := reporterRepo{dir: dir, base: gitT(t, dir, "rev-parse", "HEAD")}
	gitT(t, dir, "switch", "-q", "-c", "rel")
	writeFile(t, dir, "main.tf", "b\n")
	if candidate != nil {
		candidate(dir)
	}
	gitT(t, dir, "add", "-A")
	gitT(t, dir, "commit", "-q", "-m", "candidate")
	r.head = gitT(t, dir, "rev-parse", "HEAD")
	gitT(t, dir, "switch", "-q", "admin")
	gitT(t, dir, "merge", "-q", "--no-ff", "-m", "merge", "rel")
	r.merge = gitT(t, dir, "rev-parse", "HEAD")
	return r
}

type checkRunFixture struct {
	id    int64
	name  string
	app   int64
	suite int64
}

func checkRunsTarget(sha string) string {
	return "GET /repos/o/r/commits/" + sha + "/check-runs?filter=all&per_page=100"
}

func suiteTarget(id int64) string {
	return fmt.Sprintf("GET /repos/o/r/actions/runs?check_suite_id=%d&per_page=100", id)
}

func mergedPRBody(head, merge string) string {
	return fmt.Sprintf(`{"state": "closed", "merged": true, "merge_commit_sha": %q, "head": {"sha": %q}, "base": {"ref": "admin"}}`, merge, head)
}

// reporterRoutes は、r の #7（merge 済み、base は admin）と merge commit の親と、head の check run の一覧 runs と、check suite
// → workflow のファイル suites の GitHub の代役の経路。
func reporterRoutes(t *testing.T, r reporterRepo, runs []checkRunFixture, suites map[int64]string) map[string]fakeResponse {
	t.Helper()
	rows := make([]any, 0, len(runs))
	for _, cr := range runs {
		rows = append(rows, map[string]any{"id": cr.id, "name": cr.name, "app": map[string]any{"id": cr.app}, "check_suite": map[string]any{"id": cr.suite}})
	}
	tree := gitT(t, r.dir, "rev-parse", r.merge+"^{tree}")
	routes := map[string]fakeResponse{
		prTarget:                                ok(mergedPRBody(r.head, r.merge)),
		"GET /repos/o/r/git/commits/" + r.merge: ok(fmt.Sprintf(`{"sha": %q, "tree": {"sha": %q}, "parents": [{"sha": %q}, {"sha": %q}]}`, r.merge, tree, r.base, r.head)),
		checkRunsTarget(r.head):                 ok(mustJSON(t, map[string]any{"total_count": len(rows), "check_runs": rows})),
	}
	for id, path := range suites {
		routes[suiteTarget(id)] = ok(mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{map[string]any{"id": id + 1000, "check_suite_id": id, "path": path}}}))
	}
	return routes
}

// expectedRuns は、3つの context をそれぞれ期待する workflow が報告し、関係の無い check run も1つ持つ一覧。
var expectedRuns = []checkRunFixture{
	{1, "line-gate", githubActionsAppID, 100},
	{2, "deploy-source-check-admin", githubActionsAppID, 200},
	{3, "plan-admin-identity", githubActionsAppID, 200},
	{4, "hygiene", githubActionsAppID, 300},
}

var expectedSuites = map[int64]string{100: workflowsDir + "/line-verify.yaml", 200: workflowsDir + "/deploy-gate-admin.yaml"}

func Test_mergedReporters(t *testing.T) {
	t.Parallel()

	r := newReporterRepo(t, nil)
	check := func(t *testing.T, r reporterRepo, routes map[string]fakeResponse) (string, *fakeGitHub, error) {
		t.Helper()
		f, c := newFakeGitHub(t, routes)
		var out bytes.Buffer
		err := mergedReporters(r.dir, c, repo, "7", r.head, realGit, &out)
		return out.String(), f, err
	}

	t.Run("required の名前の check をどれも期待する workflow が報告していれば成功する", func(t *testing.T) {
		t.Parallel()
		out, f, err := check(t, r, reporterRoutes(t, r, expectedRuns, expectedSuites))
		require.NoError(t, err)
		assert.Contains(t, out, "required の名前の check 3 件は、どれも期待する workflow（merge の前の先頭 "+r.base[:7]+" の木）が報告しています")
		for _, req := range f.requests {
			assert.NotEqual(t, strings.TrimPrefix(suiteTarget(300), "GET "), req.target, "required でない名前の check の報告元は読まない")
		}
	})

	// 候補の木（作業ツリー）が workflow と宣言を動かしても、期待は merge の前の先頭の木から導く。
	moved := newReporterRepo(t, func(dir string) {
		writeFile(t, dir, workflowsDir+"/line-verify.yaml", strings.Replace(lineVerifyFixture, "  line-gate:\n", "  other:\n", 1))
		writeFile(t, dir, workflowsDir+"/evil.yaml", "on:\n  pull_request:\njobs:\n  line-gate:\n    runs-on: x\n")
		writeFile(t, dir, checksdecl.File, strings.Replace(reporterChecks, `"contexts": ["plan-admin-identity"]`, `"contexts": ["plan-admin-x"]`, 1))
		writeFile(t, dir, branchesFile, strings.Replace(sourceBranches, `{"branch": "admin", "env": "admin", "from": ["release/"]}, `, "", 1))
	})
	t.Run("候補の木が workflow と宣言を動かしても、merge の前の先頭の木の期待で照らす", func(t *testing.T) {
		t.Parallel()
		require.FileExists(t, filepath.Join(moved.dir, workflowsDir, "evil.yaml"), "作業ツリーは候補の木である")
		out, _, err := check(t, moved, reporterRoutes(t, moved, expectedRuns, expectedSuites))
		require.NoError(t, err)
		assert.Contains(t, out, "3 件")
	})
	t.Run("候補の木で line-gate を名乗る workflow の報告は、期待する workflow のほかとして落とす", func(t *testing.T) {
		t.Parallel()
		runs := append([]checkRunFixture{{9, "line-gate", githubActionsAppID, 900}}, expectedRuns...)
		suites := map[int64]string{100: expectedSuites[100], 200: expectedSuites[200], 900: workflowsDir + "/evil.yaml"}
		out, _, err := check(t, moved, reporterRoutes(t, moved, runs, suites))
		require.ErrorIs(t, err, errReporter)
		assert.Contains(t, out, "check run 9（line-gate）を .github/workflows/evil.yaml が報告しています（期待するのは .github/workflows/line-verify.yaml）")
	})

	mismatched := map[string]struct {
		runs   []checkRunFixture
		suites map[int64]string
		want   string
	}{
		"line-gate を Pull Request の workflow が報告している": {
			append([]checkRunFixture{{5, "line-gate", githubActionsAppID, 400}}, expectedRuns...),
			map[int64]string{100: expectedSuites[100], 200: expectedSuites[200], 400: workflowsDir + "/pr-gate.yaml"},
			"check run 5（line-gate）を .github/workflows/pr-gate.yaml が報告しています（期待するのは .github/workflows/line-verify.yaml）",
		},
		"出所の検査の名前を別の workflow が報告している": {
			append([]checkRunFixture{{6, "deploy-source-check-admin", githubActionsAppID, 500}}, expectedRuns...),
			map[int64]string{100: expectedSuites[100], 200: expectedSuites[200], 500: workflowsDir + "/evil.yaml"},
			"check run 6（deploy-source-check-admin）を .github/workflows/evil.yaml が報告しています",
		},
		"plan の名前を別の workflow が報告している": {
			append([]checkRunFixture{{7, "plan-admin-identity", githubActionsAppID, 500}}, expectedRuns...),
			map[int64]string{100: expectedSuites[100], 200: expectedSuites[200], 500: workflowsDir + "/line-verify.yaml"},
			"check run 7（plan-admin-identity）を .github/workflows/line-verify.yaml が報告しています",
		},
		"GitHub Actions のほかの app が報告している": {
			append([]checkRunFixture{{8, "line-gate", 999, 600}}, expectedRuns...),
			expectedSuites,
			"check run 8（line-gate）を app 999 が報告しています",
		},
		"required の context の check run が無い": {
			expectedRuns[1:], expectedSuites,
			"required の context line-gate の check run が head にありません",
		},
		"check run が1件も無い": {
			nil, nil,
			"required の context deploy-source-check-admin の check run が head にありません",
		},
	}
	for name, tc := range mismatched {
		t.Run(name+"なら失敗する", func(t *testing.T) {
			t.Parallel()
			out, _, err := check(t, r, reporterRoutes(t, r, tc.runs, tc.suites))
			require.ErrorIs(t, err, errReporter)
			assert.Contains(t, out, tc.want)
		})
	}

	t.Run("merge されていなければ、check run を読まずに失敗する", func(t *testing.T) {
		t.Parallel()
		routes := reporterRoutes(t, r, expectedRuns, expectedSuites)
		routes[prTarget] = ok(prBody("open", false, r.head, "admin"))
		_, f, err := check(t, r, routes)
		require.ErrorIs(t, err, errPromotionPR)
		assert.Equal(t, 1, requestCount(f))
	})
	t.Run("merge commit の第2親が head でなければ失敗する", func(t *testing.T) {
		t.Parallel()
		routes := reporterRoutes(t, r, expectedRuns, expectedSuites)
		routes["GET /repos/o/r/git/commits/"+r.merge] = ok(strings.Replace(routes["GET /repos/o/r/git/commits/"+r.merge].body, r.head, r.base, 1))
		_, _, err := check(t, r, routes)
		require.ErrorIs(t, err, errPromotionPR)
	})
	t.Run("merge commit が merge でなければ（親が1つ）失敗する", func(t *testing.T) {
		t.Parallel()
		routes := reporterRoutes(t, r, expectedRuns, expectedSuites)
		routes["GET /repos/o/r/git/commits/"+r.merge] = ok(fmt.Sprintf(`{"sha": %q, "tree": {"sha": %q}, "parents": [{"sha": %q}]}`, r.merge, strings.Repeat("a", 40), r.head))
		_, _, err := check(t, r, routes)
		require.ErrorIs(t, err, errPromotionPR)
	})
	t.Run("merge の前の先頭の object が手元に無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		routes := reporterRoutes(t, r, expectedRuns, expectedSuites)
		absent := strings.Repeat("9", 40)
		routes["GET /repos/o/r/git/commits/"+r.merge] = ok(fmt.Sprintf(`{"sha": %q, "tree": {"sha": %q}, "parents": [{"sha": %q}, {"sha": %q}]}`, r.merge, strings.Repeat("a", 40), absent, r.head))
		_, _, err := check(t, r, routes)
		require.ErrorIs(t, err, errSourceGit)
	})
	t.Run("宛先が merge の前の先頭の宣言でデプロイブランチでなければ失敗する", func(t *testing.T) {
		t.Parallel()
		routes := reporterRoutes(t, r, expectedRuns, expectedSuites)
		routes[prTarget] = ok(strings.Replace(mergedPRBody(r.head, r.merge), `"ref": "admin"`, `"ref": "release/v1"`, 1))
		_, _, err := check(t, r, routes)
		require.ErrorIs(t, err, errPromotionPR)
	})
	t.Run("check run の一覧を読み切れなければ失敗する", func(t *testing.T) {
		t.Parallel()
		routes := reporterRoutes(t, r, expectedRuns, expectedSuites)
		routes[checkRunsTarget(r.head)] = ok(strings.Replace(routes[checkRunsTarget(r.head)].body, `"total_count":4`, `"total_count":5`, 1))
		_, _, err := check(t, r, routes)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})
	t.Run("check suite の run を1つに決められなければ失敗する", func(t *testing.T) {
		t.Parallel()
		routes := reporterRoutes(t, r, expectedRuns, expectedSuites)
		routes[suiteTarget(100)] = fakeResponse{status: http.StatusInternalServerError, body: "{}"}
		_, _, err := check(t, r, routes)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})
	t.Run("期待する workflow を merge の前の先頭の木から1つに決められなければ、check run を読まずに失敗する", func(t *testing.T) {
		t.Parallel()
		dup := newReporterRepo(t, nil)
		writeFile(t, dup.dir, workflowsDir+"/pr-gate.yaml", prGateFixture+"  line-gate:\n    runs-on: x\n")
		gitT(t, dup.dir, "commit", "-q", "-am", "dup")
		dup.base = gitT(t, dup.dir, "rev-parse", "HEAD")
		f, c := newFakeGitHub(t, reporterRoutes(t, dup, expectedRuns, expectedSuites))
		err := mergedReporters(dup.dir, c, repo, "7", dup.head, realGit, &bytes.Buffer{})
		require.ErrorIs(t, err, errNoReporter)
		for _, req := range f.requests {
			assert.NotContains(t, req.target, "/check-runs", "check run は読まない")
		}
	})
	t.Run("token が無ければ問い合わせずに errNoToken", func(t *testing.T) {
		t.Parallel()
		f, c := newFakeGitHub(t, map[string]fakeResponse{})
		c.token = ""
		require.ErrorIs(t, mergedReporters(r.dir, c, repo, "7", r.head, realGit, &bytes.Buffer{}), errNoToken)
		assert.Zero(t, requestCount(f))
	})
}

func Test_trustedRoot(t *testing.T) {
	t.Parallel()

	moved := newReporterRepo(t, func(dir string) {
		writeFile(t, dir, workflowsDir+"/evil.yaml", "on:\n  pull_request:\njobs:\n  line-gate:\n    runs-on: x\n")
		writeFile(t, dir, workflowsDir+"/nested/deep.yaml", "jobs:\n  x:\n    runs-on: x\n")
		writeFile(t, dir, workflowsDir+"/dir.yaml/inner.yaml", "jobs:\n  x:\n    runs-on: x\n")
	})

	t.Run("commit の宣言と直下の workflow だけを、作業ツリーでなく object から書き出す", func(t *testing.T) {
		t.Parallel()
		dir, cleanup, err := trustedRoot(git, moved.dir, moved.base)
		require.NoError(t, err)
		t.Cleanup(cleanup)
		for _, f := range []string{branchesFile, checksdecl.File, workflowsDir + "/line-verify.yaml", workflowsDir + "/deploy-gate-admin.yaml", workflowsDir + "/pr-gate.yaml"} {
			assert.FileExists(t, filepath.Join(dir, f))
		}
		assert.NoFileExists(t, filepath.Join(dir, workflowsDir, "evil.yaml"), "merge の後の木の workflow は書き出さない")
		assert.NoFileExists(t, filepath.Join(dir, workflowsDir, "README.md"), "workflow でないファイルは書き出さない")
		body, err := os.ReadFile(filepath.Join(dir, workflowsDir, "line-verify.yaml"))
		require.NoError(t, err)
		assert.Equal(t, lineVerifyFixture, string(body))
	})
	t.Run("直下より深い workflow と blob でない項目は書き出さない", func(t *testing.T) {
		t.Parallel()
		dir, cleanup, err := trustedRoot(git, moved.dir, moved.head)
		require.NoError(t, err)
		t.Cleanup(cleanup)
		assert.FileExists(t, filepath.Join(dir, workflowsDir, "evil.yaml"))
		assert.NoDirExists(t, filepath.Join(dir, workflowsDir, "nested"))
		assert.NoFileExists(t, filepath.Join(dir, workflowsDir, "dir.yaml"), "名前が .yaml でもディレクトリ（tree）は workflow でない")
	})
	t.Run("後片付けで書き出した置き場を消す", func(t *testing.T) {
		t.Parallel()
		dir, cleanup, err := trustedRoot(git, moved.dir, moved.base)
		require.NoError(t, err)
		cleanup()
		assert.NoDirExists(t, dir)
	})
	t.Run("commit が完全な SHA でなければ git を呼ばずに失敗する", func(t *testing.T) {
		t.Parallel()
		called := false
		_, _, err := trustedRoot(func(string, ...string) (string, error) { called = true; return "", nil }, moved.dir, "admin")
		require.ErrorIs(t, err, errSourceGit)
		assert.False(t, called)
	})
	t.Run("通常のファイルの workflow は書き出し、.yaml の symlink（mode 120000）は書き出さない", func(t *testing.T) {
		t.Parallel()
		repoDir := t.TempDir()
		gitT(t, repoDir, "init", "-q", "-b", "x")
		writeReporterTree(t, repoDir)
		require.NoError(t, os.Symlink("line-verify.yaml", filepath.Join(repoDir, workflowsDir, "link.yaml")))
		gitT(t, repoDir, "add", "-A")
		gitT(t, repoDir, "commit", "-q", "-m", "symlink")
		require.Contains(t, gitT(t, repoDir, "ls-tree", "HEAD", "--", workflowsDir+"/link.yaml"), "120000", "fixture は symlink を commit している")
		dir, cleanup, err := trustedRoot(git, repoDir, gitT(t, repoDir, "rev-parse", "HEAD"))
		require.NoError(t, err)
		t.Cleanup(cleanup)
		assert.FileExists(t, filepath.Join(dir, workflowsDir, "line-verify.yaml"))
		_, err = os.Lstat(filepath.Join(dir, workflowsDir, "link.yaml"))
		require.ErrorIs(t, err, os.ErrNotExist)
	})
	t.Run("大文字小文字だけが違う2つの workflow は、書き出す前に失敗する", func(t *testing.T) {
		t.Parallel()
		blob := strings.Repeat("b", 40)
		var wrote []string
		fake := func(_ string, args ...string) (string, error) {
			if args[0] == "ls-tree" {
				return "100644 blob " + blob + "\t" + workflowsDir + "/a.yaml\x00100644 blob " + blob + "\t" + workflowsDir + "/A.yaml\x00", nil
			}
			wrote = append(wrote, args[len(args)-1])
			return "x", nil
		}
		_, _, err := trustedRoot(fake, t.TempDir(), strings.Repeat("c", 40))
		require.ErrorIs(t, err, errSourceGit)
		assert.Contains(t, err.Error(), "大文字小文字を区別しない")
		assert.Empty(t, wrote, "object を1つも読まない")
	})
	t.Run("宣言の object が無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		bare := t.TempDir()
		gitT(t, bare, "init", "-q", "-b", "x")
		writeFile(t, bare, workflowsDir+"/a.yaml", "jobs:\n")
		gitT(t, bare, "add", "-A")
		gitT(t, bare, "commit", "-q", "-m", "no-decl")
		_, _, err := trustedRoot(git, bare, gitT(t, bare, "rev-parse", "HEAD"))
		require.ErrorIs(t, err, errSourceGit)
	})
}

func Test_expectedReporters(t *testing.T) {
	t.Parallel()

	t.Run("context ごとに、その名前の job を持つ唯一の workflow を返す", func(t *testing.T) {
		t.Parallel()
		got, err := expectedReporters(reporterRoot(t), []string{"deploy-source-check-admin", "plan-admin-identity", "line-gate"})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{
			"deploy-source-check-admin": workflowsDir + "/deploy-gate-admin.yaml",
			"plan-admin-identity":       workflowsDir + "/deploy-gate-admin.yaml",
			"line-gate":                 workflowsDir + "/line-verify.yaml",
		}, got)
	})
	t.Run("name: で context の名前を名乗る job も数える", func(t *testing.T) {
		t.Parallel()
		root := reporterRoot(t)
		writeFile(t, root, workflowsDir+"/pr-gate.yaml", prGateFixture+"  other:\n    name: \"line-gate\"\n    runs-on: x\n")
		_, err := expectedReporters(root, []string{"line-gate"})
		require.ErrorIs(t, err, errNoReporter)
		assert.Contains(t, err.Error(), "line-verify.yaml, .github/workflows/pr-gate.yaml")
	})
	t.Run("どの workflow にも無い context は失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := expectedReporters(reporterRoot(t), []string{"plan-admin-workload"})
		require.ErrorIs(t, err, errNoReporter)
	})
	t.Run("workflow の置き場が無ければ失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := expectedReporters(t.TempDir(), []string{"line-gate"})
		require.Error(t, err)
	})
}

func Test_reportedName(t *testing.T) {
	t.Parallel()

	jobs := workflow.SplitJobs("jobs:\n  a:\n    runs-on: x\n  b:\n    name: \"line-gate\"\n  c:\n    name: 'quoted'\n  d:\n    name: plain\n    steps:\n      - name: step\n").Jobs
	require.Len(t, jobs, 4)
	for i, want := range []string{"a", "line-gate", "quoted", "plain"} {
		t.Run(jobs[i].ID+" の名前は "+want, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, reportedName(jobs[i]))
		})
	}
}

func Test_writeNew(t *testing.T) {
	t.Parallel()

	t.Run("無いファイルを作って書く", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "a.yaml")
		require.NoError(t, writeNew(p, []byte("x")))
		body, err := os.ReadFile(p)
		require.NoError(t, err)
		assert.Equal(t, "x", string(body))
	})
	t.Run("既に在るファイルは上書きせずに失敗する", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "a.yaml")
		require.NoError(t, os.WriteFile(p, []byte("first"), 0o600))
		require.ErrorIs(t, writeNew(p, []byte("second")), os.ErrExist)
		body, err := os.ReadFile(p)
		require.NoError(t, err)
		assert.Equal(t, "first", string(body))
	})
}

// editorconfig-checker-enable
