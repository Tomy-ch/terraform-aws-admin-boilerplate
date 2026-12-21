package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
)

func Test_main(t *testing.T) {
	t.Skip("os.Args・環境から run の依存を組むだけで、判断を持たない")
}

func Test_hostAPI(t *testing.T) {
	t.Parallel()
	a := hostAPI("https://api.example.test", "o/r", "t")
	assert.Equal(t, "https://api.example.test/repos/o/r", a.Base)
}

func Test_run(t *testing.T) {
	t.Parallel()
	d := deps{getenv: func(string) string { return "" }, stdout: &bytes.Buffer{}}
	require.ErrorIs(t, run(nil, d), errUsage)
	require.ErrorIs(t, run([]string{"other"}, d), errUsage)
}

// apiDeps は、環境 env と、偽の応答 f を読む REST の読み手の deps を返します。
func apiDeps(env map[string]string, f *fakeGetter) deps {
	return deps{getenv: func(k string) string { return env[k] }, stdout: &bytes.Buffer{},
		api: func(root, repo, _ string) ghactions.API { return ghactions.NewAPI(f, root, repo) }}
}

func Test_apiOf(t *testing.T) {
	t.Parallel()
	a, repo, err := apiOf(apiDeps(map[string]string{"GITHUB_API_URL": apiRoot, "GITHUB_REPOSITORY": repoName, "GH_TOKEN": "t"}, &fakeGetter{}))
	require.NoError(t, err)
	assert.Equal(t, repoName, repo)
	assert.Equal(t, base, a.Base)
	_, _, err = apiOf(apiDeps(map[string]string{"GITHUB_API_URL": apiRoot, "GITHUB_REPOSITORY": repoName}, &fakeGetter{}))
	require.ErrorIs(t, err, errUsage, "token が無い")
}

func Test_writeFile(t *testing.T) {
	t.Parallel()
	require.NoError(t, writeFile("", []byte("x")), "空の path は何もしない")
	p := filepath.Join(t.TempDir(), "f")
	require.NoError(t, writeFile(p, []byte("x")))
	b, err := os.ReadFile(p)
	require.NoError(t, err)
	assert.Equal(t, "x", string(b))
	require.ErrorIs(t, writeFile(filepath.Join(t.TempDir(), "missing", "f"), nil), errWrite)
}

func Test_appendFile(t *testing.T) {
	t.Parallel()
	require.NoError(t, appendFile("", "x"))
	p := filepath.Join(t.TempDir(), "f")
	require.NoError(t, appendFile(p, "a"))
	require.NoError(t, appendFile(p, "b"))
	b, err := os.ReadFile(p)
	require.NoError(t, err)
	assert.Equal(t, "ab", string(b))
	require.ErrorIs(t, appendFile(filepath.Join(t.TempDir(), "missing", "f"), "x"), errWrite)
}

func evidenceEnv() map[string]string {
	return map[string]string{"GITHUB_SHA": shaC, "GITHUB_RUN_ID": "7", "GITHUB_RUN_ATTEMPT": "2",
		"GITHUB_API_URL": apiRoot, "GITHUB_REPOSITORY": repoName, "GH_TOKEN": "t"}
}

func Test_runEvidence(t *testing.T) {
	t.Parallel()
	f := scenario(t)
	d := apiDeps(evidenceEnv(), f)
	out := filepath.Join(t.TempDir(), "e.json")
	require.NoError(t, run([]string{"evidence", "--pr", "5", "--base-ref", lineBranch, "--base-sha", shaCP, "--head-sha", shaH, "--out", out}, d))
	raw, err := os.ReadFile(out)
	require.NoError(t, err)
	var e Evidence
	require.NoError(t, json.Unmarshal(raw, &e))
	assert.Equal(t, shaC, e.CheckedSHA)
	assert.Equal(t, shaCP, e.Parent)
	assert.Equal(t, treeM, e.CheckedTree)
	assert.Equal(t, treeP, e.ParentTree)
	assert.Equal(t, 2, e.RunAttempt)

	require.ErrorIs(t, run([]string{"evidence", "--pr", "0", "--base-ref", "r", "--base-sha", shaP, "--head-sha", shaH, "--out", out}, d), errUsage)
	require.ErrorIs(t, run([]string{"evidence", "--bad"}, d), errUsage)
}

func Test_buildEvidence(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		e, err := buildEvidence(apiDeps(evidenceEnv(), scenario(t)), 5, lineBranch, shaCP, shaH)
		require.NoError(t, err)
		assert.Equal(t, evidenceVersion, e.Version)
		assert.Equal(t, repoName, e.Repository)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		env := evidenceEnv()
		env["GITHUB_RUN_ATTEMPT"] = "0"
		_, err := buildEvidence(apiDeps(env, scenario(t)), 5, lineBranch, shaCP, shaH)
		require.ErrorIs(t, err, errUsage, "attempt を読めない")

		_, err = buildEvidence(apiDeps(evidenceEnv(), scenario(t)), 5, lineBranch, shaCP, shaM)
		require.ErrorIs(t, err, ghactions.ErrAPI, "検査した commit の第2親が head でない")

		_, err = buildEvidence(apiDeps(evidenceEnv(), scenario(t)), 5, lineBranch, shaP, shaH)
		require.ErrorIs(t, err, ghactions.ErrAPI, "検査した commit の第1親が、イベントの base でない")

		f := scenario(t)
		delete(f.bodies, base+"/git/commits/"+shaCP)
		_, err = buildEvidence(apiDeps(evidenceEnv(), f), 5, lineBranch, shaCP, shaH)
		require.ErrorIs(t, err, ghactions.ErrAPI, "第1親を読めない")
	})
}
