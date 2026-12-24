package main

import (
	"errors"
	"testing"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testDecl は、名前と接頭辞をこのリポジトリの宣言から変えた宣言である。判定が宣言を読んでいて、名前を
// 焼き込んでいないことを確かめる。
var testDecl = branchdecl.Branches{
	Deploy: []branchdecl.DeployBranch{
		{Branch: "main-line", ReleaseBase: true},
		{Branch: "qa", Env: "qa", From: []string{"rel/"}},
	},
	Lines:       branchdecl.Lines{Release: "rel/", Hotfix: "fix/"},
	LineVersion: branchdecl.VersionForm,
}

type fakeSources struct {
	current    string
	currentErr error
	bases      map[string][]string
	upstreams  map[string]string
	err        error
	upErr      error
	asked      []string
}

func (f *fakeSources) sources() sources {
	return sources{
		current: func() (string, error) { return f.current, f.currentErr },
		prBases: func(head string) ([]string, error) {
			f.asked = append(f.asked, head)
			if f.err != nil {
				return nil, f.err
			}

			return f.bases[head], nil
		},
		upstream: func(b string) (string, error) { return f.upstreams[b], f.upErr },
	}
}

func Test_publishes(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		name string
		want bool
	}{
		"release_base のデプロイブランチは公開する": {"main-line", true},
		"版の形の release の線は公開する":        {"rel/v1.2.3", true},
		"版の形の hotfix の線は公開する":         {"fix/v1.2.4", true},
		"env を持つデプロイブランチは公開しない":       {"qa", false},
		"版の形でない線は公開しない":               {"rel/next", false},
		"版の桁が欠けた線は公開しない":              {"rel/v1.2", false},
		"線でないブランチは公開しない":              {"feature/x", false},
		"空のブランチ名は公開しない":               {"", false},
		"宣言と違う接頭辞の線は公開しない":            {"release/v1.0.0", false},
		"release_base の配下の名前は公開しない":   {"main-line/extra", false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, publishes(testDecl, tc.name))
		})
	}

	t.Run("release_base の無い宣言では線だけを公開する", func(t *testing.T) {
		t.Parallel()

		d := branchdecl.Branches{Lines: testDecl.Lines, LineVersion: branchdecl.VersionForm}
		assert.False(t, publishes(d, "main-line"))
		assert.True(t, publishes(d, "rel/v1.0.0"))
	})
}

func Test_resolve(t *testing.T) {
	t.Parallel()

	t.Run("明示の指定は作業ツリーより先に使い、PR を照会しない", func(t *testing.T) {
		t.Parallel()

		f := &fakeSources{current: "", bases: map[string][]string{"feature/a": {"rel/v1.0.0"}}}
		got, err := resolve(testDecl, "fix/v1.0.1", f.sources())
		require.NoError(t, err)
		assert.Equal(t, "fix/v1.0.1", got)
		assert.Empty(t, f.asked)
	})

	t.Run("明示の指定が公開ブランチでなければ、自動の判定へ戻らずに落とす", func(t *testing.T) {
		t.Parallel()

		f := &fakeSources{current: "rel/v1.0.0"}
		_, err := resolve(testDecl, "feature/a", f.sources())
		require.ErrorIs(t, err, errNotPublishing)
		assert.Empty(t, f.asked)
	})

	t.Run("作業ツリーが公開ブランチならそのまま使い、PR を照会しない", func(t *testing.T) {
		t.Parallel()

		f := &fakeSources{current: "main-line"}
		got, err := resolve(testDecl, "", f.sources())
		require.NoError(t, err)
		assert.Equal(t, "main-line", got)
		assert.Empty(t, f.asked)
	})

	t.Run("通常の PR の base を使う", func(t *testing.T) {
		t.Parallel()

		f := &fakeSources{current: "feature/a", bases: map[string][]string{"feature/a": {"rel/v2.0.0"}}}
		got, err := resolve(testDecl, "", f.sources())
		require.NoError(t, err)
		assert.Equal(t, "rel/v2.0.0", got)
	})

	t.Run("積んだ PR の base を公開ブランチまでたどり、追跡先を見ない", func(t *testing.T) {
		t.Parallel()

		f := &fakeSources{
			current:   "feature/child",
			bases:     map[string][]string{"feature/child": {"feature/parent"}, "feature/parent": {"fix/v1.0.1"}},
			upstreams: map[string]string{"feature/child": "main-line"},
		}
		got, err := resolve(testDecl, "", f.sources())
		require.NoError(t, err)
		assert.Equal(t, "fix/v1.0.1", got)
		assert.Equal(t, []string{"feature/child", "feature/parent"}, f.asked)
	})

	t.Run("PR が無ければ、公開ブランチと一致する追跡先を使う", func(t *testing.T) {
		t.Parallel()

		f := &fakeSources{current: "feature/new", upstreams: map[string]string{"feature/new": "rel/v1.0.0"}}
		got, err := resolve(testDecl, "", f.sources())
		require.NoError(t, err)
		assert.Equal(t, "rel/v1.0.0", got)
	})

	t.Run("作業ツリーのブランチの照会の失敗を、detached HEAD と区別して返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("git が落ちた")
		_, err := resolve(testDecl, "", (&fakeSources{currentErr: boom}).sources())
		require.ErrorIs(t, err, boom)
		assert.NotErrorIs(t, err, errUnresolved)
	})

	cycles := map[string]struct {
		f     *fakeSources
		asked int
	}{
		"自分を base にする循環は1段で止める": {&fakeSources{current: "feature/a", bases: map[string][]string{"feature/a": {"feature/a"}}}, 1},
		"2段の循環は2段で止める": {&fakeSources{current: "feature/a", bases: map[string][]string{
			"feature/a": {"feature/b"}, "feature/b": {"feature/a"},
		}}, 2},
	}
	for name, tc := range cycles {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := resolve(testDecl, "", tc.f.sources())
			require.ErrorIs(t, err, errUnresolved)
			assert.Len(t, tc.f.asked, tc.asked, "上限の段まで回らずに循環として止める")
		})
	}

	unresolved := map[string]*fakeSources{
		"detached HEAD":     {current: ""},
		"PR も追跡先も無い":        {current: "feature/new"},
		"追跡先が公開ブランチでない":     {current: "feature/new", upstreams: map[string]string{"feature/new": "feature/new"}},
		"open な PR が2件":     {current: "feature/a", bases: map[string][]string{"feature/a": {"rel/v1.0.0", "main-line"}}},
		"base が同じでも2件なら止める": {current: "feature/a", bases: map[string][]string{"feature/a": {"rel/v1.0.0", "rel/v1.0.0"}}},
	}
	for name, f := range unresolved {
		t.Run(name+"なら GRAPHIFY_BRANCH の指定を求める", func(t *testing.T) {
			t.Parallel()

			got, err := resolve(testDecl, "", f.sources())
			require.ErrorIs(t, err, errUnresolved)
			assert.Empty(t, got)
		})
	}

	t.Run("連鎖が上限の段を超えたら止める", func(t *testing.T) {
		t.Parallel()

		bases := map[string][]string{}
		for i := range maxChain + 1 {
			bases[branchName(i)] = []string{branchName(i + 1)}
		}

		f := &fakeSources{current: branchName(0), bases: bases}
		_, err := resolve(testDecl, "", f.sources())
		require.ErrorIs(t, err, errUnresolved)
		assert.Len(t, f.asked, maxChain)
	})

	t.Run("連鎖が上限の段ちょうどで公開ブランチに着けば返す", func(t *testing.T) {
		t.Parallel()

		bases := map[string][]string{}
		for i := range maxChain - 1 {
			bases[branchName(i)] = []string{branchName(i + 1)}
		}
		bases[branchName(maxChain-1)] = []string{"rel/v1.0.0"}

		f := &fakeSources{current: branchName(0), bases: bases}
		got, err := resolve(testDecl, "", f.sources())
		require.NoError(t, err)
		assert.Equal(t, "rel/v1.0.0", got)
		assert.Len(t, f.asked, maxChain)
	})

	t.Run("PR の照会の失敗は、PR が無いことと区別して返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("gh が落ちた")
		f := &fakeSources{current: "feature/a", upstreams: map[string]string{"feature/a": "main-line"}, err: boom}
		_, err := resolve(testDecl, "", f.sources())
		require.ErrorIs(t, err, boom)
	})
}

func branchName(i int) string {
	return "feature/" + string(rune('a'+i%26)) + string(rune('a'+i/26))
}

func Test_fromUpstream(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		upstream string
		want     string
	}{
		"公開ブランチの追跡先を返す":        {upstream: "main-line", want: "main-line"},
		"追跡先が無ければ落とす":          {upstream: ""},
		"公開ブランチと部分一致するだけなら落とす": {upstream: "main-line-old"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := &fakeSources{upstreams: map[string]string{"feature/a": tc.upstream}}
			got, err := fromUpstream(testDecl, "feature/a", f.sources())
			if tc.want == "" {
				require.ErrorIs(t, err, errUnresolved)

				return
			}

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("追跡先の照会の失敗を返す", func(t *testing.T) {
		t.Parallel()

		boom := errors.New("git が落ちた")
		_, err := fromUpstream(testDecl, "feature/a", (&fakeSources{upErr: boom}).sources())
		require.ErrorIs(t, err, boom)
	})
}
