package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_parseNext(t *testing.T) {
	t.Parallel()

	t.Run("rel=next の URL を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "https://x/2", parseNext(`<https://x/2>; rel="next", <https://x/9>; rel="last"`))
	})

	t.Run("next が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, parseNext(`<https://x/9>; rel="last"`))
	})
}

func Test_httpGetter_get(t *testing.T) {
	t.Parallel()

	t.Run("token を Bearer で送り、本体と次の頁を返す", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
			w.Header().Set("Link", `<https://x/2>; rel="next"`)
			_, _ = w.Write([]byte(`{}`))
		}))
		t.Cleanup(srv.Close)
		body, next, err := httpGetter{client: srv.Client(), token: "tok", deadline: time.Now().Add(time.Minute)}.get(srv.URL)
		require.NoError(t, err)
		assert.Equal(t, "{}", string(body))
		assert.Equal(t, "https://x/2", next)
	})

	t.Run("200 でなければ読めない", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
		t.Cleanup(srv.Close)
		_, _, err := httpGetter{client: srv.Client(), token: "tok", deadline: time.Now().Add(time.Minute)}.get(srv.URL)
		require.ErrorIs(t, err, errAPI)
	})

	t.Run("期限の内なら、要求の context に httpGetter の deadline を付けて送る", func(t *testing.T) {
		t.Parallel()
		deadline := time.Now().Add(time.Minute)
		rt := &recordTrip{}
		_, _, err := httpGetter{client: &http.Client{Transport: rt}, token: "tok", deadline: deadline}.get("https://x/")
		require.NoError(t, err)
		got, ok := rt.deadline()
		require.True(t, ok)
		assert.True(t, got.Equal(deadline))
		assert.Equal(t, 1, rt.sent)
	})

	t.Run("要求に deadline を付け、過ぎていれば送らない", func(t *testing.T) {
		t.Parallel()
		deadline := time.Now().Add(-time.Second)
		rt := &recordTrip{}
		_, _, err := httpGetter{client: &http.Client{Transport: rt}, token: "tok", deadline: deadline}.get("https://x/")
		require.ErrorIs(t, err, errAPI)
		got, ok := rt.deadline()
		if ok {
			assert.True(t, got.Equal(deadline), "要求の context の deadline は httpGetter の deadline")
		}
		assert.Zero(t, rt.sent, "deadline を過ぎた要求は、応答を受け取らない")
	})
}

// recordTrip は、要求の context の deadline を記録し、context が生きていれば 200 を返す RoundTripper。
type recordTrip struct {
	at   time.Time
	ok   bool
	sent int
}

func (r *recordTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	r.at, r.ok = req.Context().Deadline()
	if err := req.Context().Err(); err != nil {
		return nil, err
	}
	r.sent++
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Header: http.Header{}}, nil
}

func (r *recordTrip) deadline() (time.Time, bool) { return r.at, r.ok }

func Test_api_one(t *testing.T) {
	t.Parallel()

	t.Run("1頁の資源を decode する", func(t *testing.T) {
		t.Parallel()
		var out map[string]int
		require.NoError(t, api{g: &fixed{body: `{"a":1}`}, base: testBase}.one("/x", &out))
		assert.Equal(t, map[string]int{"a": 1}, out)
	})

	for name, f := range map[string]*fixed{
		"次の頁があれば読み切れない":  {body: `[]`, next: "https://x/2"},
		"空の応答は読めない":      {body: ` `},
		"null は読めない":     {body: `null`},
		"JSON でなければ読めない": {body: `<html>`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var out any
			require.ErrorIs(t, api{g: f, base: testBase}.one("/x", &out), errAPI)
		})
	}
}

func Test_api_page(t *testing.T) {
	t.Parallel()

	t.Run("1頁を decode し、次の頁の URL を返す", func(t *testing.T) {
		t.Parallel()
		var out []int
		next, err := api{g: &fixed{body: `[1]`, next: "https://x/2"}, base: testBase}.page("https://x/1", &out)
		require.NoError(t, err)
		assert.Equal(t, []int{1}, out)
		assert.Equal(t, "https://x/2", next)
	})

	t.Run("null は読めない", func(t *testing.T) {
		t.Parallel()
		var out any
		_, err := api{g: &fixed{body: "null"}, base: testBase}.page("https://x/1", &out)
		require.ErrorIs(t, err, errAPI)
	})
}

func Test_newAPI(t *testing.T) {
	t.Parallel()

	t.Run("リポジトリの base と、/repositories/<id> の形を確かめる REST の根を持つ", func(t *testing.T) {
		t.Parallel()
		a := newAPI(&fixed{body: `{"id": 42, "full_name": "` + testRepo + `"}`}, testRoot, testRepo)
		assert.Equal(t, testBase, a.base)
		got, err := a.idBase()
		require.NoError(t, err)
		assert.Equal(t, testRoot+"/repositories/42", got)
	})
}

func Test_api_idBase(t *testing.T) {
	t.Parallel()

	t.Run("base の資源の id から、同じリポジトリの /repositories/<id> の URL を返す", func(t *testing.T) {
		t.Parallel()
		got, err := api{g: &fixed{body: `{"id": 42, "full_name": "` + testRepo + `"}`}, base: testBase, root: testRoot}.idBase()
		require.NoError(t, err)
		assert.Equal(t, testRoot+"/repositories/42", got)
	})

	t.Run("full_name は大文字と小文字を区別しない", func(t *testing.T) {
		t.Parallel()
		_, err := api{g: &fixed{body: `{"id": 42, "full_name": "` + strings.ToUpper(testRepo) + `"}`}, base: testBase, root: testRoot}.idBase()
		require.NoError(t, err)
	})

	for name, c := range map[string]struct {
		body string
		root string
	}{
		"REST の根が無い":   {body: `{"id": 42, "full_name": "` + testRepo + `"}`, root: ""},
		"id が無い":       {body: `{"full_name": "` + testRepo + `"}`, root: testRoot},
		"id が 0":       {body: `{"id": 0, "full_name": "` + testRepo + `"}`, root: testRoot},
		"full_name が別": {body: `{"id": 42, "full_name": "other/repo"}`, root: testRoot},
		"応答が null":     {body: `null`, root: testRoot},
	} {
		t.Run(name+"なら読めない", func(t *testing.T) {
			t.Parallel()
			_, err := api{g: &fixed{body: c.body}, base: testBase, root: c.root}.idBase()
			require.ErrorIs(t, err, errAPI)
		})
	}
}

func Test_api_raw(t *testing.T) {
	t.Parallel()

	t.Run("本体をそのまま返す", func(t *testing.T) {
		t.Parallel()
		b, err := api{g: &fixed{body: "PK"}, base: testBase}.raw("/z")
		require.NoError(t, err)
		assert.Equal(t, "PK", string(b))
	})

	t.Run("空の本体は読めない", func(t *testing.T) {
		t.Parallel()
		_, err := api{g: &fixed{body: ""}, base: testBase}.raw("/z")
		require.ErrorIs(t, err, errAPI)
	})
}
