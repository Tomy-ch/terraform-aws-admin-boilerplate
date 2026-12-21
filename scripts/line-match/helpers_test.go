package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	apiRoot  = "https://api.example.test"
	repoName = "o/r"
	base     = apiRoot + "/repos/" + repoName
)

// sha は、文字 c の 40 桁の sha です。
func sha(c string) string { return strings.Repeat(c, 40) }

// fakeGetter は、URL から応答の本体を返す [ghactions.Getter] です。無い URL は ErrAPI、next は次の頁。
type fakeGetter struct {
	bodies map[string]string
	next   map[string]string
	// after は、URL を読んだ回数ごとに本体を差し替える（読み直しで最新の run が変わる場合）。
	after map[string][]string
	reads map[string]int
}

func (f *fakeGetter) Get(u string) ([]byte, string, error) {
	if f.reads == nil {
		f.reads = map[string]int{}
	}
	f.reads[u]++
	if seq, ok := f.after[u]; ok {
		i := f.reads[u] - 1
		if i >= len(seq) {
			i = len(seq) - 1
		}
		return []byte(seq[i]), f.next[u], nil
	}
	b, ok := f.bodies[u]
	if !ok {
		return nil, "", xerrors.Wrapf(ghactions.ErrAPI, "%s: HTTP 404", u)
	}
	return []byte(b), f.next[u], nil
}

func api(f *fakeGetter) ghactions.API { return ghactions.NewAPI(f, apiRoot, repoName) }

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

// zipOf は、name と本体の組の zip を返します。
func zipOf(t *testing.T, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for n, c := range files {
		f, err := w.Create(n)
		require.NoError(t, err)
		_, err = f.Write([]byte(c))
		require.NoError(t, err)
	}
	require.NoError(t, w.Close())
	return buf.String()
}
