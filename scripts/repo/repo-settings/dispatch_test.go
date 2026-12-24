package main

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_parseFlags(t *testing.T) {
	t.Parallel()

	t.Run("サブコマンドが受け付ける flag の値を読む", func(t *testing.T) {
		t.Parallel()
		f, err := parseFlags(subMergeSource, []string{"-repo", "o/r", "-pr", "7", "-head", "abc"})
		require.NoError(t, err)
		assert.Equal(t, runFlags{repo: "o/r", pr: "7", head: "abc"}, f)
	})

	t.Run("flag が無ければ空の値を返す", func(t *testing.T) {
		t.Parallel()
		f, err := parseFlags("apply", nil)
		require.NoError(t, err)
		assert.Equal(t, runFlags{}, f)
	})

	for name, c := range map[string]struct {
		sub  string
		rest []string
	}{
		"サブコマンドが受け付けない flag": {"apply", []string{"-repo", "o/r"}},
		"未知のサブコマンドの flag":    {"nope", []string{"-repo", "o/r"}},
		"位置引数":               {"check", []string{"x"}},
		"未知の flag":           {"drift", []string{"-nope", "x"}},
	} {
		t.Run(name+"は errUsage", func(t *testing.T) {
			t.Parallel()
			_, err := parseFlags(c.sub, c.rest)
			require.ErrorIs(t, err, errUsage)
		})
	}
}

func Test_dispatch(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeFile(t, root, branchesFile, sourceBranches)

	t.Run("deploy-branch は env のデプロイブランチの名前を書く", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{})
		var out bytes.Buffer
		require.NoError(t, dispatch(context.Background(), "deploy-branch", root, runFlags{env: "admin"}, c, &out))
		assert.Equal(t, "admin\n", out.String())
	})

	for name, tc := range map[string]struct {
		sub  string
		f    runFlags
		want error
	}{
		"未知のサブコマンド":                      {"nope", runFlags{}, errUsage},
		"drift に repo が無い":               {"drift", runFlags{}, errNoRepo},
		"sync の only が無い":                {"sync", runFlags{repo: repo}, errUsage},
		"source に base が無い":              {"source", runFlags{}, errUsage},
		"merge-source に repo が無い":        {subMergeSource, runFlags{}, errNoRepo},
		"deploy-branch に env が無い":        {"deploy-branch", runFlags{}, errUsage},
		"deploy-branch-exists に env が無い": {"deploy-branch-exists", runFlags{repo: repo}, errDeployEnvArg},
		"delete-ruleset に name が無い":      {"delete-ruleset", runFlags{repo: repo}, errUsage},
		"create-labels に repo が無い":       {subCreateLabels, runFlags{}, errNoRepo},
	} {
		t.Run(name+"なら、GitHub に問わずに誤りを返す", func(t *testing.T) {
			t.Parallel()
			f, c := newFakeGitHub(t, map[string]fakeResponse{})
			require.ErrorIs(t, dispatch(context.Background(), tc.sub, root, tc.f, c, &bytes.Buffer{}), tc.want)
			assert.Zero(t, requestCount(f))
		})
	}
}

func Test_requireWriter(t *testing.T) {
	t.Parallel()

	t.Run("repo と token があれば誤りを返さない", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, requireWriter(githubClient{token: "t"}, repo))
	})

	t.Run("repo が無ければ token より先に errNoRepo を返す", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, requireWriter(githubClient{}, ""), errNoRepo)
	})

	t.Run("token が無ければ errNoToken を返す", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, requireWriter(githubClient{}, repo), errNoToken)
	})
}

func Test_runSync(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	t.Run("only が対象のどれでもなければ、repo より先に errUsage を返す", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{})
		require.ErrorIs(t, runSync(context.Background(), root, c, runFlags{only: "other"}, &bytes.Buffer{}), errUsage)
	})

	t.Run("repo が無ければ errNoRepo を返す", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{})
		require.ErrorIs(t, runSync(context.Background(), root, c, runFlags{only: onlyRuleset}, &bytes.Buffer{}), errNoRepo)
	})

	t.Run("token が無ければ、GitHub に問わずに errNoToken を返す", func(t *testing.T) {
		t.Parallel()
		f, c := newFakeGitHub(t, map[string]fakeResponse{})
		c.token = ""
		require.ErrorIs(t, runSync(context.Background(), root, c, runFlags{repo: repo, only: onlyEnvironments}, &bytes.Buffer{}), errNoToken)
		assert.Zero(t, requestCount(f))
	})
}

func Test_runPromotionCheck(t *testing.T) {
	t.Parallel()

	t.Run("repo が無ければ errNoRepo を返す", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{})
		require.ErrorIs(t, runPromotionCheck(subMergedReporters, t.TempDir(), c, runFlags{}, &bytes.Buffer{}), errNoRepo)
	})

	t.Run("merge-source は宣言を先に読むので、宣言が無ければ token より先に失敗する", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{})
		c.token = ""
		err := runPromotionCheck(subMergeSource, t.TempDir(), c, runFlags{repo: repo}, &bytes.Buffer{})
		require.Error(t, err)
		assert.NotErrorIs(t, err, errNoToken)
	})

	t.Run("merged-reporters は token が無ければ、宣言を読まずに errNoToken を返す", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{})
		c.token = ""
		require.ErrorIs(t, runPromotionCheck(subMergedReporters, t.TempDir(), c, runFlags{repo: repo}, &bytes.Buffer{}), errNoToken)
	})
}

func Test_runDeployBranchExists(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeFile(t, root, branchesFile, sourceBranches)

	t.Run("env のデプロイブランチが在れば、在ることを書く", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{"GET /repos/o/r/branches/admin": ok(`{"name": "admin"}`)})
		var out bytes.Buffer
		require.NoError(t, runDeployBranchExists(context.Background(), root, c, runFlags{repo: repo, env: "admin"}, &out))
		assert.Equal(t, "✅ admin は o/r に在ります\n", out.String())
	})

	t.Run("env が無ければ、repo より先に errDeployEnvArg を返す", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{})
		require.ErrorIs(t, runDeployBranchExists(context.Background(), root, c, runFlags{}, &bytes.Buffer{}), errDeployEnvArg)
	})

	t.Run("repo が無ければ、GitHub に問わずに errNoRepo を返す", func(t *testing.T) {
		t.Parallel()
		f, c := newFakeGitHub(t, map[string]fakeResponse{})
		require.ErrorIs(t, runDeployBranchExists(context.Background(), root, c, runFlags{env: "admin"}, &bytes.Buffer{}), errNoRepo)
		assert.Zero(t, requestCount(f))
	})
}

func Test_runDeleteRuleset(t *testing.T) {
	t.Parallel()

	root := t.TempDir()

	t.Run("name が無ければ、repo より先に errUsage を返す", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{})
		require.ErrorIs(t, runDeleteRuleset(context.Background(), root, c, runFlags{}, &bytes.Buffer{}), errUsage)
	})

	t.Run("repo が無ければ errNoRepo を返す", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{})
		require.ErrorIs(t, runDeleteRuleset(context.Background(), root, c, runFlags{name: "x"}, &bytes.Buffer{}), errNoRepo)
	})

	t.Run("token が無ければ、GitHub に問わずに errNoToken を返す", func(t *testing.T) {
		t.Parallel()
		f, c := newFakeGitHub(t, map[string]fakeResponse{})
		c.token = ""
		require.ErrorIs(t, runDeleteRuleset(context.Background(), root, c, runFlags{repo: repo, name: "x"}, &bytes.Buffer{}), errNoToken)
		assert.Zero(t, requestCount(f))
	})
}
