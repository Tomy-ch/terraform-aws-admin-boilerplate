package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/cientry"
)

// readArgs は、read の引数。
func readArgs(tip, head string) []string {
	return []string{"read", "--env", env, "--base-sha", tip, "--head-sha", head}
}

// withCIMake は、tr の ci.mk の末尾に text を足した写しを返します。
func withCIMake(tr tree, text string) tree {
	c := tr.clone()
	c[cientry.Makefile] += text
	return c
}

func Test_runRead(t *testing.T) {
	t.Parallel()

	t.Run("基準の木と候補の木を読めれば 0 で、木ごとの行と verdict accept を出す。GitHub の入力は要らない", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		var out bytes.Buffer
		code := run(readArgs(tip, head), getenvOf(map[string]string{"RUNNER_TEMP": t.TempDir()}), nil, testRoot, r.dir, realGit, &out)
		require.Equal(t, 0, code, out.String())
		assert.Equal(t, "promotion-egress: read dev base "+tip+" jobs 4\npromotion-egress: read dev head "+head+" jobs 4\npromotion-egress: verdict accept\n", out.String())
	})

	t.Run("候補の ci.mk が登録簿に無い種別の入口を持てば、読めずに 2", func(t *testing.T) {
		t.Parallel()
		cand := withCIMake(s1(env), "define CI_ZZZ\nx\nendef\n.PHONY: ci-zzz-dev-identity\nci-zzz-dev-identity:\n\t@$(call CI_ZZZ,dev,identity)\n")
		r, tip, head := promotion(t, s1(env), cand)
		var out bytes.Buffer
		code := run(readArgs(tip, head), getenvOf(nil), nil, testRoot, r.dir, realGit, &out)
		assert.Equal(t, 2, code, out.String())
		assert.ErrorIs(t, readErr(t, r.dir, tip, head), cientry.ErrKindUnknown)
		assert.NotContains(t, out.String(), "read dev head")
		assert.Equal(t, "promotion-egress: verdict error", lastLine(out.String()))
	})

	t.Run("候補の ci.mk が、入口でないと名指していない ci- のターゲットを持てば、読めずに 2", func(t *testing.T) {
		t.Parallel()
		cand := withCIMake(s1(env), ".PHONY: ci-report-other\nci-report-other:\n\t@$(call TF_LOCAL,x)\n")
		r, tip, head := promotion(t, s1(env), cand)
		var out bytes.Buffer
		code := run(readArgs(tip, head), getenvOf(nil), nil, testRoot, r.dir, realGit, &out)
		assert.Equal(t, 2, code, out.String())
		assert.ErrorIs(t, readErr(t, r.dir, tip, head), cientry.ErrParse)
	})

	t.Run("基準の木を読めなくても 2 で、候補の木の行を出さない", func(t *testing.T) {
		t.Parallel()
		base := s1(env).clone()
		base[".github/egress.toml"] = "[job\n"
		r, tip, head := promotion(t, base, s1(env))
		var out bytes.Buffer
		code := run(readArgs(tip, head), getenvOf(nil), nil, testRoot, r.dir, realGit, &out)
		assert.Equal(t, 2, code, out.String())
		assert.ErrorIs(t, readErr(t, r.dir, tip, head), errRead)
		assert.NotContains(t, out.String(), "promotion-egress: read ")
	})

	t.Run("archive が木と違う（export-ignore）なら、checkout では読めても 2", func(t *testing.T) {
		t.Parallel()
		cand := s1(env).clone()
		cand[".gitattributes"] = "modules/** export-ignore\n"
		r, tip, head := promotion(t, s1(env), cand)
		var out bytes.Buffer
		code := run(readArgs(tip, head), getenvOf(nil), nil, testRoot, r.dir, realGit, &out)
		assert.Equal(t, 2, code, out.String())
		assert.ErrorIs(t, readErr(t, r.dir, tip, head), errTree)
	})

	t.Run("commit でない object（木）の SHA は、基準・候補のどちらでも、木を読めても 2 で、read の行を出さない", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		tipTree := gitT(t, r.dir, "rev-parse", tip+"^{tree}")
		headTree := gitT(t, r.dir, "rev-parse", head+"^{tree}")
		for name, args := range map[string][]string{
			"基準が木": readArgs(tipTree, head),
			"候補が木": readArgs(tip, headTree),
		} {
			var out bytes.Buffer
			code := run(args, getenvOf(nil), nil, testRoot, r.dir, realGit, &out)
			assert.Equal(t, 2, code, name+": "+out.String())
			assert.ErrorIs(t, runRead(checkout{git: realGit, dir: r.dir, tmp: t.TempDir()}, args[1:], &bytes.Buffer{}), errUsage, name)
			assert.NotContains(t, out.String(), "promotion-egress: read ", name)
		}
	})

	t.Run("手元に無い commit は、取り出せずに 2", func(t *testing.T) {
		t.Parallel()
		r, tip, _ := promotion(t, s1(env), s1(env))
		assert.ErrorIs(t, runRead(checkout{git: realGit, dir: r.dir, tmp: t.TempDir()}, readArgs(tip, strings.Repeat("1", 40))[1:], &bytes.Buffer{}), errTree)
	})

	t.Run("引数の誤りは 2", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), s1(env))
		for name, args := range map[string][]string{
			"env が無い":       {"read", "--base-sha", tip, "--head-sha", head},
			"env が読めない":     {"read", "--env", "Dev", "--base-sha", tip, "--head-sha", head},
			"SHA が短い":       {"read", "--env", env, "--base-sha", tip[:7], "--head-sha", head},
			"位置の引数を持つ":      append(readArgs(tip, head), "x"),
			"知らない flag を持つ": append(readArgs(tip, head), "--pr", "1"),
		} {
			var out bytes.Buffer
			code := run(args, getenvOf(nil), nil, testRoot, r.dir, realGit, &out)
			assert.Equal(t, 2, code, name)
			assert.True(t, strings.Contains(out.String(), "入力が誤っています"), name+": "+out.String())
		}
	})
}

// readErr は、run を介さずに runRead の誤りを返します（誤りの種類を assert するため）。
func readErr(t *testing.T, dir, tip, head string) error {
	t.Helper()
	var out bytes.Buffer
	return runRead(checkout{git: realGit, dir: dir, tmp: t.TempDir()}, readArgs(tip, head)[1:], &out)
}

func Test_extractAndRead(t *testing.T) {
	t.Parallel()

	t.Run("基準の木は要る宛先まで読み、候補の木はそれを読まない", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		base, cand, err := extractAndRead(checkout{git: realGit, dir: r.dir, tmp: t.TempDir()}, env, tip, head)
		require.NoError(t, err)
		assert.NotEmpty(t, base.roots[cientry.RootWorkload].required)
		assert.Empty(t, cand.roots[cientry.RootWorkload].required)
		assert.Len(t, cand.allowed, 4)
	})

	t.Run("候補の commit が無ければ、取り出せずに errTree", func(t *testing.T) {
		t.Parallel()
		r, tip, _ := promotion(t, s1(env), s1(env))
		_, _, err := extractAndRead(checkout{git: realGit, dir: r.dir, tmp: t.TempDir()}, env, tip, strings.Repeat("0", 40))
		assert.ErrorIs(t, err, errTree)
	})
}

func Test_readTrees(t *testing.T) {
	t.Parallel()

	t.Run("読めれば、基準・候補の順に SHA と job の数を返す", func(t *testing.T) {
		t.Parallel()
		r, tip, head := promotion(t, s1(env), dropC(s1(env)))
		got, err := readTrees(checkout{git: realGit, dir: r.dir, tmp: t.TempDir()}, env, tip, head)
		require.NoError(t, err)
		assert.Equal(t, []readSide{{side: "base", sha: tip, jobs: 4}, {side: "head", sha: head, jobs: 4}}, got)
	})

	t.Run("読めなければ、記録を返さずに誤りを返す", func(t *testing.T) {
		t.Parallel()
		cand := withCIMake(s1(env), ".PHONY: ci-report-other\nci-report-other:\n\t@$(call TF_LOCAL,x)\n")
		r, tip, head := promotion(t, s1(env), cand)
		got, err := readTrees(checkout{git: realGit, dir: r.dir, tmp: t.TempDir()}, env, tip, head)
		assert.ErrorIs(t, err, cientry.ErrParse)
		assert.Nil(t, got)
	})
}
