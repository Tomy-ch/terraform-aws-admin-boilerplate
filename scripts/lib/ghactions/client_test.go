package ghactions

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

func TestHTTPGetter_Get(t *testing.T) {
	t.Parallel()

	t.Run("token を Bearer で送り、本体と次の頁を返す", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
			w.Header().Set("Link", `<https://x/2>; rel="next"`)
			_, _ = w.Write([]byte(`{}`))
		}))
		t.Cleanup(srv.Close)
		body, next, err := HTTPGetter{Client: srv.Client(), Token: "tok", Deadline: time.Now().Add(time.Minute)}.Get(srv.URL)
		require.NoError(t, err)
		assert.Equal(t, "{}", string(body))
		assert.Equal(t, "https://x/2", next)
	})

	t.Run("200 でなければ読めない", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
		t.Cleanup(srv.Close)
		_, _, err := HTTPGetter{Client: srv.Client(), Token: "tok", Deadline: time.Now().Add(time.Minute)}.Get(srv.URL)
		require.ErrorIs(t, err, ErrAPI)
	})

	maxBody := func(t *testing.T, body string, limit int64) ([]byte, error) {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		t.Cleanup(srv.Close)
		got, _, err := HTTPGetter{Client: srv.Client(), Token: "tok", Deadline: time.Now().Add(time.Minute), MaxBody: limit}.Get(srv.URL)
		return got, err
	}

	t.Run("MaxBody ちょうどの本体は読む", func(t *testing.T) {
		t.Parallel()
		got, err := maxBody(t, "12345", 5)
		require.NoError(t, err)
		assert.Equal(t, "12345", string(got))
	})

	t.Run("MaxBody を1バイトでも超える本体は読めない", func(t *testing.T) {
		t.Parallel()
		_, err := maxBody(t, "123456", 5)
		require.ErrorIs(t, err, ErrAPI)
	})

	t.Run("MaxBody が0なら上限を置かない", func(t *testing.T) {
		t.Parallel()
		got, err := maxBody(t, "123456", 0)
		require.NoError(t, err)
		assert.Equal(t, "123456", string(got))
	})

	t.Run("期限の内なら、要求の context に HTTPGetter の Deadline を付けて送る", func(t *testing.T) {
		t.Parallel()
		deadline := time.Now().Add(time.Minute)
		rt := &recordTrip{}
		_, _, err := HTTPGetter{Client: &http.Client{Transport: rt}, Token: "tok", Deadline: deadline}.Get("https://x/")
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
		_, _, err := HTTPGetter{Client: &http.Client{Transport: rt}, Token: "tok", Deadline: deadline}.Get("https://x/")
		require.ErrorIs(t, err, ErrAPI)
		got, ok := rt.deadline()
		if ok {
			assert.True(t, got.Equal(deadline), "要求の context の deadline は HTTPGetter の Deadline")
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

func TestAPI_One(t *testing.T) {
	t.Parallel()

	t.Run("1頁の資源を decode する", func(t *testing.T) {
		t.Parallel()
		var out map[string]int
		require.NoError(t, API{G: &fixed{body: `{"a":1}`}, Base: testBase}.One("/x", &out))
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
			require.ErrorIs(t, API{G: f, Base: testBase}.One("/x", &out), ErrAPI)
		})
	}
}

func TestAPI_Page(t *testing.T) {
	t.Parallel()

	t.Run("1頁を decode し、次の頁の URL を返す", func(t *testing.T) {
		t.Parallel()
		var out []int
		next, err := API{G: &fixed{body: `[1]`, next: "https://x/2"}, Base: testBase}.Page("https://x/1", &out)
		require.NoError(t, err)
		assert.Equal(t, []int{1}, out)
		assert.Equal(t, "https://x/2", next)
	})

	t.Run("null は読めない", func(t *testing.T) {
		t.Parallel()
		var out any
		_, err := API{G: &fixed{body: "null"}, Base: testBase}.Page("https://x/1", &out)
		require.ErrorIs(t, err, ErrAPI)
	})
}

func Test_NewAPI(t *testing.T) {
	t.Parallel()

	t.Run("リポジトリの base と、/repositories/<id> の形を確かめる REST の根を持つ", func(t *testing.T) {
		t.Parallel()
		a := NewAPI(&fixed{body: `{"id": 42, "full_name": "` + testRepo + `"}`}, testRoot, testRepo)
		assert.Equal(t, testBase, a.Base)
		got, err := a.IDBase()
		require.NoError(t, err)
		assert.Equal(t, testRoot+"/repositories/42", got)
	})
}

func TestAPI_IDBase(t *testing.T) {
	t.Parallel()

	t.Run("base の資源の id から、同じリポジトリの /repositories/<id> の URL を返す", func(t *testing.T) {
		t.Parallel()
		got, err := API{G: &fixed{body: `{"id": 42, "full_name": "` + testRepo + `"}`}, Base: testBase, Root: testRoot}.IDBase()
		require.NoError(t, err)
		assert.Equal(t, testRoot+"/repositories/42", got)
	})

	t.Run("full_name は大文字と小文字を区別しない", func(t *testing.T) {
		t.Parallel()
		_, err := API{G: &fixed{body: `{"id": 42, "full_name": "` + strings.ToUpper(testRepo) + `"}`}, Base: testBase, Root: testRoot}.IDBase()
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
			_, err := API{G: &fixed{body: c.body}, Base: testBase, Root: c.root}.IDBase()
			require.ErrorIs(t, err, ErrAPI)
		})
	}
}

func TestAPI_Raw(t *testing.T) {
	t.Parallel()

	t.Run("本体をそのまま返す", func(t *testing.T) {
		t.Parallel()
		b, err := API{G: &fixed{body: "PK"}, Base: testBase}.Raw("/z")
		require.NoError(t, err)
		assert.Equal(t, "PK", string(b))
	})

	t.Run("空の本体は読めない", func(t *testing.T) {
		t.Parallel()
		_, err := API{G: &fixed{body: ""}, Base: testBase}.Raw("/z")
		require.ErrorIs(t, err, ErrAPI)
	})
}
