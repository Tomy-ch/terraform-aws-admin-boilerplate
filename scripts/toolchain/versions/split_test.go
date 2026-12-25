package main

import (
	"strings"
	"testing"

	"scripts/lib/misetoml"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_unusedGithubOwners(t *testing.T) {
	t.Parallel()

	tools := []misetoml.Entry{{Key: "github:alpha/r"}, {Key: "aqua:beta/r"}}
	t.Run("宣言の github: の道具の owner だけを使われているとみなし、残りを名前の順に名指す", func(t *testing.T) {
		t.Parallel()
		got := unusedGithubOwners(tools, map[string]string{"alpha": "x", "gamma": "x", "beta": "x"})
		assert.Equal(t, []string{
			"githubOwners の beta は mise.toml のどの github: の道具にも当たりません",
			"githubOwners の gamma は mise.toml のどの github: の道具にも当たりません",
		}, got)
	})
	t.Run("どの owner も使われていれば何も返さない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, unusedGithubOwners(tools, map[string]string{"alpha": "x"}))
	})
}

func Test_unlockedBackends(t *testing.T) {
	t.Parallel()

	t.Run("lock の backend に無いものを表の名前とともに名指す", func(t *testing.T) {
		t.Parallel()
		got := unlockedBackends("distSources", []string{"aqua:a/b", "aqua:c/d"}, map[string]bool{"aqua:a/b": true})
		assert.Equal(t, []string{"distSources の aqua:c/d は mise.lock のどの backend にも当たりません"}, got)
	})
	t.Run("どれも lock に在れば何も返さない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, unlockedBackends("unverifiedSources", []string{"aqua:a/b"}, map[string]bool{"aqua:a/b": true}))
	})
}

func Test_checkBackend(t *testing.T) {
	t.Parallel()

	t.Run("backend が宣言と合い owner も信頼できれば、検めを続ける", func(t *testing.T) {
		t.Parallel()
		problems, done := checkBackend("github:terraform-linters/r", misetoml.LockEntry{Backend: "github:terraform-linters/r"}, lockTables)
		assert.False(t, done)
		assert.Empty(t, problems)
	})
	t.Run("platform を持たない go: の backend は、問題無く検めを終える", func(t *testing.T) {
		t.Parallel()
		problems, done := checkBackend("go:example.com/x", misetoml.LockEntry{Backend: "go:example.com/x"}, lockTables)
		assert.True(t, done)
		assert.Empty(t, problems)
	})
	for name, c := range map[string]struct {
		key  string
		e    misetoml.LockEntry
		want string
	}{
		"backend を決められない道具": {"unknown", misetoml.LockEntry{Backend: "aqua:x/y"}, "unknown の解決されるべき backend を決められません（shortBackends に足す）"},
		"宣言と違う backend":     {"actionlint", misetoml.LockEntry{Backend: "aqua:x/y"}, "actionlint の backend が aqua:x/y です（宣言からは aqua:rhysd/actionlint）"},
		"platform を持つ npm:": {"npm:x", misetoml.LockEntry{Backend: "npm:x", Platforms: map[string]misetoml.LockPlatform{"linux-x64": {}}}, "npm:x は platform の取得元を持たない backend です"},
		"信頼できない owner":      {"github:o/r", misetoml.LockEntry{Backend: "github:o/r"}, "github:o/r の owner o は githubOwners にありません（足すなら理由とともに表へ）"},
	} {
		t.Run(name+"は問題を返して検めを終える", func(t *testing.T) {
			t.Parallel()
			problems, done := checkBackend(c.key, c.e, lockTables)
			assert.True(t, done)
			assert.Equal(t, []string{c.want}, problems)
		})
	}
}

func Test_checkPlatformSource(t *testing.T) {
	t.Parallel()

	sum := "sha256:" + strings.Repeat("c", 64)
	entry := func(src misetoml.LockPlatform) misetoml.LockEntry {
		return misetoml.LockEntry{Version: "1.0.0", Backend: "aqua:o/r", Platforms: map[string]misetoml.LockPlatform{"linux-x64": src}}
	}
	okURL := "https://github.com/o/r/releases/download/v1.0.0/r.tar.gz"

	t.Run("配布元を指す url と照合値を持てば問題を返さない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkPlatformSource("aqua:o/r", "linux-x64", entry(misetoml.LockPlatform{URL: okURL, Checksum: sum}), false, lockTables))
	})
	t.Run("unverified なら照合値を持たなくてよい", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkPlatformSource("aqua:o/r", "linux-x64", entry(misetoml.LockPlatform{URL: okURL}), true, lockTables))
	})
	t.Run("url が無ければそれだけを名指す", func(t *testing.T) {
		t.Parallel()
		got := checkPlatformSource("aqua:o/r", "linux-arm64", entry(misetoml.LockPlatform{URL: okURL, Checksum: sum}), false, lockTables)
		assert.Equal(t, []string{"aqua:o/r の linux-arm64 に url がありません"}, got)
	})
	t.Run("url と照合値の問題を重ねて名指す", func(t *testing.T) {
		t.Parallel()
		got := checkPlatformSource("aqua:o/r", "linux-x64", entry(misetoml.LockPlatform{URL: "https://example.com/v1.0.0/r", Checksum: "bad"}), false, lockTables)
		require.Len(t, got, 2)
		assert.Contains(t, got[0], "の url https://example.com/v1.0.0/r: ")
		assert.Equal(t, `aqua:o/r の linux-x64 の照合値 "bad" が sha256 ではありません`, got[1])
	})
	t.Run("unverified なのに照合値を持てば名指す", func(t *testing.T) {
		t.Parallel()
		got := checkPlatformSource("aqua:o/r", "linux-x64", entry(misetoml.LockPlatform{URL: okURL, Checksum: sum}), true, lockTables)
		assert.Equal(t, []string{"aqua:o/r の linux-x64 が照合値を持ちます（unverifiedSources から外す）"}, got)
	})
}

// newDockerScan は、最初の stage を持つ読み始めの dockerScan を返す。
func newDockerScan() *dockerScan {
	cur := &dockerStage{call: -1}
	return &dockerScan{cur: cur, stages: []*dockerStage{cur}}
}

func Test_dockerScan_line(t *testing.T) {
	t.Parallel()

	t.Run("ENV の代入と mise の呼び出しを位置ごと記録する", func(t *testing.T) {
		t.Parallel()
		s := newDockerScan()
		s.line("ENV MISE_LOCKED=1\n")
		s.line("RUN mise install x\n")
		assert.Equal(t, []string{"1"}, s.cur.assigns)
		assert.Equal(t, 4, s.cur.assigned)
		assert.Equal(t, len("ENV MISE_LOCKED=1\n"), s.cur.call)
		assert.Equal(t, len("ENV MISE_LOCKED=1\nRUN mise install x\n"), s.offset)
	})
	t.Run("# で始まる行は読まずに位置だけ進める", func(t *testing.T) {
		t.Parallel()
		s := newDockerScan()
		s.line("# ENV MISE_LOCKED=1\n")
		assert.Empty(t, s.cur.assigns)
		assert.Equal(t, len("# ENV MISE_LOCKED=1\n"), s.offset)
	})
	t.Run("継続行は前の命令の続きとして読む", func(t *testing.T) {
		t.Parallel()
		s := newDockerScan()
		s.line("ENV A=1 \\\n")
		s.line("    MISE_LOCKED=1\n")
		assert.Equal(t, []string{"1"}, s.cur.assigns)
		assert.False(t, s.cont)
	})
	t.Run("最初の mise の呼び出しだけを記録する", func(t *testing.T) {
		t.Parallel()
		s := newDockerScan()
		s.line("RUN mise install x\n")
		s.line("RUN mise install y\n")
		assert.Equal(t, 0, s.cur.call)
	})
}

func Test_dockerScan_startInstruction(t *testing.T) {
	t.Parallel()

	t.Run("FROM で新しい stage を始める", func(t *testing.T) {
		t.Parallel()
		s := newDockerScan()
		s.startInstruction("from a AS b\n")
		assert.Equal(t, "FROM", s.kind)
		require.Len(t, s.stages, 2)
		assert.Same(t, s.stages[1], s.cur)
		assert.Equal(t, -1, s.cur.call)
	})
	t.Run("ほかの命令は名前だけを読む", func(t *testing.T) {
		t.Parallel()
		s := newDockerScan()
		s.startInstruction("ENV A=1\n")
		assert.Equal(t, "ENV", s.kind)
		assert.Len(t, s.stages, 1)
	})
	t.Run("命令で始まらない行は名前を空にする", func(t *testing.T) {
		t.Parallel()
		s := newDockerScan()
		s.kind = "ENV"
		s.startInstruction("\n")
		assert.Empty(t, s.kind)
	})
}

func Test_dockerScan_recordAssigns(t *testing.T) {
	t.Parallel()

	t.Run("行の代入をすべて書き足し、最後の代入の位置を残す", func(t *testing.T) {
		t.Parallel()
		s := newDockerScan()
		s.offset = 10
		s.recordAssigns("ENV MISE_LOCKED=1 MISE_LOCKED=0\n")
		assert.Equal(t, []string{"1", "0"}, s.cur.assigns)
		assert.Equal(t, 10+len("ENV MISE_LOCKED=1 "), s.cur.assigned)
	})
	t.Run("代入が無ければ何も書かない", func(t *testing.T) {
		t.Parallel()
		s := newDockerScan()
		s.recordAssigns("ENV A=1\n")
		assert.Empty(t, s.cur.assigns)
	})
}

func Test_lockedStage(t *testing.T) {
	t.Parallel()

	sound := &dockerStage{assigns: []string{"1"}, assigned: 0, call: 5}
	for name, c := range map[string]struct {
		stages []*dockerStage
		want   string
	}{
		"mise を呼ぶ1つの stage が呼ぶ前に 1 を1つ代入すれば空": {[]*dockerStage{{call: -1}, sound}, ""},
		"mise を呼ぶ stage が無ければ名指す":             {[]*dockerStage{{call: -1}}, "mise を呼ぶ stage が 0 個です（1つにする）"},
		"mise を呼ぶ stage が2つなら名指す":             {[]*dockerStage{sound, sound}, "mise を呼ぶ stage が 2 個です（1つにする）"},
		"代入の数が1でなければ名指す":                      {[]*dockerStage{{call: 5}}, "mise を呼ぶ stage の ENV・ARG の MISE_LOCKED の代入が 0 件です（1件にする）"},
		"値が 1 でなければ名指す":                       {[]*dockerStage{{assigns: []string{"0"}, call: 5}}, "MISE_LOCKED が 0 です"},
		"代入が呼び出しより後ろなら名指す":                    {[]*dockerStage{{assigns: []string{"1"}, assigned: 9, call: 5}}, "MISE_LOCKED の代入が、その stage で最初に mise を呼ぶより後ろにあります"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, lockedStage(c.stages))
		})
	}
}

func Test_makeRecipes(t *testing.T) {
	t.Parallel()

	t.Run("レシピの行を target ごとに、継続をつなぎ頭の記号を外して返す", func(t *testing.T) {
		t.Parallel()
		got := makeRecipes([]byte("a: b\n\t@echo \\\n\t  one\nc:\n\t-rm x\n"))
		assert.Equal(t, []makeRecipe{{"a", "echo one"}, {"c", "rm x"}}, got)
	})
	t.Run("レシピが無ければ空を返す", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, makeRecipes([]byte("a: b\n")))
	})
}

func Test_lockedRecipes(t *testing.T) {
	t.Parallel()

	install := makeRecipe{hostToolsTarget, `MISE_LOCKED=1 mise install "x@1.0.0"`}
	for name, c := range map[string]struct {
		recipes []makeRecipe
		want    string
	}{
		"道具を入れる行と許した行だけなら空": {[]makeRecipe{install, {hostToolsTarget, "mise reshim"}, {"other", "echo hi"}}, ""},
		"ほかの target が mise を呼べば名指す": {[]makeRecipe{install, {"other", "mise install y"}},
			hostToolsTarget + ` のほかの target（other）のレシピが mise を呼びます: "mise install y"`},
		"読めない行があれば名指す": {[]makeRecipe{install, {hostToolsTarget, "rm -rf x"}},
			hostToolsTarget + ` のレシピに、道具を MISE_LOCKED=1 の mise install だけで入れると読めない行があります: "rm -rf x"`},
		"道具を入れる行が無ければ名指す": {[]makeRecipe{{hostToolsTarget, "mise reshim"}}, hostToolsTarget + " に、道具を入れる行がありません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, lockedRecipes(c.recipes))
		})
	}
}

func Test_awsCLITargetOf(t *testing.T) {
	t.Parallel()

	sum := "sha256:" + strings.Repeat("c", 64)
	url := awsCLIHost + "awscli-exe-linux-x86_64-2.0.0.zip"
	entry := misetoml.LockEntry{Version: "2.0.0", Platforms: map[string]misetoml.LockPlatform{"linux-x64": {URL: url, Checksum: sum}}}

	t.Run("照らす platform の対象を返す", func(t *testing.T) {
		t.Parallel()
		got, ok, err := awsCLITargetOf(entry, "linux-x64")
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, awsTarget{platform: "linux-x64", url: url, checksum: sum}, got)
	})
	t.Run("照らさない platform は ok を偽にする", func(t *testing.T) {
		t.Parallel()
		_, ok, err := awsCLITargetOf(entry, "macos-arm64")
		require.NoError(t, err)
		assert.False(t, ok)
	})
	for name, c := range map[string]struct {
		e misetoml.LockEntry
		p string
	}{
		"照らすか決まっていない platform": {entry, "windows-x64"},
		"取得元の無い platform":      {entry, "linux-arm64"},
		"公式でない url":            {misetoml.LockEntry{Version: "2.0.0", Platforms: map[string]misetoml.LockPlatform{"linux-x64": {URL: "https://example.com/x.zip", Checksum: sum}}}, "linux-x64"},
		"sha256 でない照合値":        {misetoml.LockEntry{Version: "2.0.0", Platforms: map[string]misetoml.LockPlatform{"linux-x64": {URL: url, Checksum: "bad"}}}, "linux-x64"},
	} {
		t.Run(name+"は errSignature", func(t *testing.T) {
			t.Parallel()
			_, _, err := awsCLITargetOf(c.e, c.p)
			require.ErrorIs(t, err, errSignature)
		})
	}
}
