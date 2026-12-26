package main

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const deletePath = "DELETE /repos/o/r/rulesets/42"

// deleteRoutes は、宣言の ruleset がすべて宣言どおりに在り、ほかに宣言に無い old が1件在る実態。
func deleteRoutes(t *testing.T) map[string]fakeResponse {
	t.Helper()
	return map[string]fakeResponse{
		rulesetListPath(1):          ok("[" + liveRulesetList + `, {"id": 42, "name": "old", "source_type": "Repository"}]`),
		"GET /repos/o/r/rulesets/7": ok(liveBody(t, releaseFixture, 7)),
		"GET /repos/o/r/rulesets/8": ok(liveBody(t, hotfixFixture, 8)),
		"GET /repos/o/r/rulesets/9": ok(liveBody(t, mainFixture, 9)),
		deletePath:                  {status: http.StatusNoContent},
	}
}

func Test_deleteRuleset(t *testing.T) {
	t.Parallel()

	t.Run("宣言に無い名前がちょうど1件で、宣言の ruleset がすべて揃っていれば、その id を消す", func(t *testing.T) {
		t.Parallel()
		f, c := newFakeGitHub(t, deleteRoutes(t))
		var out bytes.Buffer
		require.NoError(t, deleteRuleset(context.Background(), writeRepo(t, releaseFixture), c, repo, "old", &out))
		require.Len(t, f.writes(), 1)
		assert.Equal(t, http.MethodDelete, f.writes()[0].method)
		assert.Equal(t, "✅ o/r の ruleset old（42）を消しました\n", out.String())
	})

	t.Run("承認者数だけの違いは、消すのを止めない", func(t *testing.T) {
		t.Parallel()
		routes := deleteRoutes(t)
		routes["GET /repos/o/r/rulesets/9"] = ok(liveBody(t, strings.Replace(mainFixture, `"required_approving_review_count": 1`, `"required_approving_review_count": 0`, 1), 9))
		f, c := newFakeGitHub(t, routes)
		require.NoError(t, deleteRuleset(context.Background(), writeRepo(t, releaseFixture), c, repo, "old", &bytes.Buffer{}))
		assert.Len(t, f.writes(), 1)
	})

	t.Run("組織から継いだ同じ名前の ruleset は数えない", func(t *testing.T) {
		t.Parallel()
		routes := deleteRoutes(t)
		routes[rulesetListPath(1)] = ok("[" + liveRulesetList + `, {"id": 41, "name": "old", "source_type": "Organization"}, {"id": 42, "name": "old", "source_type": "Repository"}]`)
		f, c := newFakeGitHub(t, routes)
		require.NoError(t, deleteRuleset(context.Background(), writeRepo(t, releaseFixture), c, repo, "old", &bytes.Buffer{}))
		require.Len(t, f.writes(), 1)
	})

	for name, target := range map[string]string{"線": "release", "デプロイブランチ": "main"} {
		t.Run("宣言に在る"+name+"の名前なら、問い合わせずに errDeclaredRuleset", func(t *testing.T) {
			t.Parallel()
			f, c := newFakeGitHub(t, map[string]fakeResponse{})
			err := deleteRuleset(context.Background(), writeRepo(t, releaseFixture), c, repo, target, &bytes.Buffer{})
			require.ErrorIs(t, err, errDeclaredRuleset)
			assert.ErrorContains(t, err, rulesetFile(target))
			assert.Equal(t, 0, requestCount(f))
		})
	}

	body := func(id string, src string) func(t *testing.T, routes map[string]fakeResponse) {
		return func(t *testing.T, routes map[string]fakeResponse) {
			t.Helper()
			routes["GET /repos/o/r/rulesets/"+id] = ok(src)
		}
	}
	list := func(items string) func(t *testing.T, routes map[string]fakeResponse) {
		return func(t *testing.T, routes map[string]fakeResponse) {
			t.Helper()
			routes[rulesetListPath(1)] = ok("[" + items + "]")
		}
	}
	const old = `, {"id": 42, "name": "old", "source_type": "Repository"}`
	for name, c := range map[string]struct {
		mutate  func(t *testing.T, routes map[string]fakeResponse)
		wantErr error
		message string
	}{
		"名前に当たるものが0件":                         {list(liveRulesetList), errRulesetMissing, "old"},
		"名前に当たるものが2件":                         {list(liveRulesetList + old + `, {"id": 43, "name": "old", "source_type": "Repository"}`), errAmbiguousRuleset, "old"},
		"source_type の無い要素が在る":                {list(liveRulesetList + `, {"id": 42, "name": "old"}`), errUnexpectedResponse, ""},
		"宣言の ruleset が1つ実在しない":                {list(`{"id": 7, "name": "release", "source_type": "Repository"}, {"id": 8, "name": "hotfix", "source_type": "Repository"}` + old), errNotReplaced, "ruleset main: 宣言の ruleset が実在しません"},
		"宣言の ruleset がどれも実在しない":               {list(`{"id": 42, "name": "old", "source_type": "Repository"}`), errNotReplaced, "ruleset release: 宣言の ruleset が実在しません"},
		"宣言の ruleset が2件在る":                   {list(liveRulesetList + old + `, {"id": 10, "name": "hotfix", "source_type": "Repository"}`), errAmbiguousRuleset, "hotfix"},
		"宣言の ruleset の規則が足りない":                {body("9", strings.Replace(mainFixture, `{"type": "deletion"},`, ``, 1)), errNotReplaced, "ruleset main: ルール deletion が実在しません"},
		"宣言の ruleset が無効":                     {body("8", strings.Replace(hotfixFixture, `"enforcement": "active"`, `"enforcement": "disabled"`, 1)), errNotReplaced, "ruleset hotfix: enforcement"},
		"宣言の ruleset の bypass_actors を観測できない": {body("7", strings.Replace(releaseFixture, ",\n  \"bypass_actors\": []", "", 1)), errNotReplaced, "ruleset release の bypass_actors"},
		"宣言の ruleset の本体を読めない": {func(t *testing.T, routes map[string]fakeResponse) {
			t.Helper()
			routes["GET /repos/o/r/rulesets/9"] = fakeResponse{status: http.StatusForbidden, body: "x"}
		}, errHTTP, ""},
		"一覧を読めない": {func(t *testing.T, routes map[string]fakeResponse) {
			t.Helper()
			routes[rulesetListPath(1)] = fakeResponse{status: http.StatusForbidden, body: "x"}
		}, errHTTP, ""},
	} {
		t.Run(name+"なら、消さずに失敗する", func(t *testing.T) {
			t.Parallel()
			routes := deleteRoutes(t)
			c.mutate(t, routes)
			f, client := newFakeGitHub(t, routes)
			var out bytes.Buffer
			err := deleteRuleset(context.Background(), writeRepo(t, releaseFixture), client, repo, "old", &out)
			require.ErrorIs(t, err, c.wantErr)
			require.ErrorContains(t, err, c.message)
			assert.Empty(t, f.writes())
			assert.Empty(t, out.String())
		})
	}

	t.Run("宣言が生成の結果とずれていれば、問い合わせずに失敗する", func(t *testing.T) {
		t.Parallel()
		f, c := newFakeGitHub(t, deleteRoutes(t))
		require.ErrorIs(t, deleteRuleset(context.Background(), writeRepo(t, staleRelease), c, repo, "old", &bytes.Buffer{}), errRulesetDrift)
		assert.Equal(t, 0, requestCount(f))
	})

	t.Run("宣言を読めなければ、問い合わせずに失敗する", func(t *testing.T) {
		t.Parallel()
		f, c := newFakeGitHub(t, map[string]fakeResponse{})
		require.Error(t, deleteRuleset(context.Background(), t.TempDir(), c, repo, "old", &bytes.Buffer{}))
		assert.Equal(t, 0, requestCount(f))
	})

	t.Run("消す要求が失敗すれば errHTTP", func(t *testing.T) {
		t.Parallel()
		routes := deleteRoutes(t)
		routes[deletePath] = fakeResponse{status: http.StatusForbidden, body: "x"}
		_, c := newFakeGitHub(t, routes)
		var out bytes.Buffer
		require.ErrorIs(t, deleteRuleset(context.Background(), writeRepo(t, releaseFixture), c, repo, "old", &out), errHTTP)
		assert.Empty(t, out.String())
	})
}
