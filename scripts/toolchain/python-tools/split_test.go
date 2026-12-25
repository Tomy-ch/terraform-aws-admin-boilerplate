package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wheelItem は、url と公開時刻と sha256 を持つ wheels の1要素の字面を返します。
func wheelItem(url string) string {
	return `{ url = "` + url + `", upload-time = 2026-01-01T00:00:00Z, size = 1, hashes = { sha256 = "` + hashA + `" } }`
}

func Test_extrasSuffix(t *testing.T) {
	t.Parallel()

	t.Run("正規化して並べ替えた extras を角括弧で囲んで返す", func(t *testing.T) {
		t.Parallel()
		got, err := extrasSuffix("Terraform,sql", 3)
		require.NoError(t, err)
		assert.Equal(t, "[sql,terraform]", got)
	})
	t.Run("extras が無ければ空を返す", func(t *testing.T) {
		t.Parallel()
		got, err := extrasSuffix("", 3)
		require.NoError(t, err)
		assert.Empty(t, got)
	})
	t.Run("空の extra は行番号を添えて落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := extrasSuffix("a,,b", 3)
		require.ErrorIs(t, err, errInLine)
		assert.ErrorContains(t, err, "3行目")
	})
}

func Test_lockParser_line(t *testing.T) {
	t.Parallel()

	t.Run("[[packages]] より前の行を top として読む", func(t *testing.T) {
		t.Parallel()
		p := lockParser{top: map[string]bool{}}
		require.NoError(t, p.line(2, `lock-version = "1.0"`))
		assert.True(t, p.top["lock-version"])
	})
	t.Run("空行は読み飛ばす", func(t *testing.T) {
		t.Parallel()
		p := lockParser{top: map[string]bool{}}
		require.NoError(t, p.line(2, ""))
		assert.Equal(t, lockParser{top: map[string]bool{}}, p)
	})
	t.Run("[[packages]] の後の行をパッケージの中身として読む", func(t *testing.T) {
		t.Parallel()
		p := lockParser{top: map[string]bool{}}
		require.NoError(t, p.line(2, "[[packages]]"))
		require.NoError(t, p.line(3, `name = "numpy"`))
		require.Len(t, p.pkgs, 1)
		assert.Equal(t, "numpy", p.pkgs[0].name)
	})
	t.Run("複数行の wheels の中の行を wheel として読む", func(t *testing.T) {
		t.Parallel()
		p := lockParser{top: map[string]bool{}, cur: &lockPackage{}, inWheels: true}
		require.NoError(t, p.line(5, wheelIndent+wheelItem("https://x/a.whl")+","))
		assert.Len(t, p.cur.wheels, 1)
	})
	t.Run("コメントは1行目の requirements の行として読む", func(t *testing.T) {
		t.Parallel()
		p := lockParser{top: map[string]bool{}}
		require.NoError(t, p.line(1, requirementsLine("a==1")))
		assert.True(t, p.hasReq)
	})
	t.Run("top の行の誤りに行番号と行を添える", func(t *testing.T) {
		t.Parallel()
		p := lockParser{top: map[string]bool{}}
		err := p.line(4, "unknown")
		require.ErrorIs(t, err, errLockLine)
		assert.ErrorContains(t, err, "4行目: unknown")
	})
}

func Test_lockParser_wheelLine(t *testing.T) {
	t.Parallel()

	t.Run("] で wheels を閉じる", func(t *testing.T) {
		t.Parallel()
		p := lockParser{cur: &lockPackage{}, inWheels: true}
		require.NoError(t, p.wheelLine("]", "w"))
		assert.False(t, p.inWheels)
	})
	t.Run("要素の行を cur の wheel に足す", func(t *testing.T) {
		t.Parallel()
		p := lockParser{cur: &lockPackage{}, inWheels: true}
		require.NoError(t, p.wheelLine(wheelIndent+wheelItem("https://x/a.whl")+",", "w"))
		require.Len(t, p.cur.wheels, 1)
		assert.Equal(t, "https://x/a.whl", p.cur.wheels[0].url)
		assert.True(t, p.inWheels)
	})
	for name, line := range map[string]string{
		"末尾の , の無い要素": wheelIndent + wheelItem("https://x/a.whl"),
		"知らない欄の要素":    wheelIndent + `{ x = 1 },`,
	} {
		t.Run(name+"は置き場を添えて落ちる", func(t *testing.T) {
			t.Parallel()
			p := lockParser{cur: &lockPackage{}, inWheels: true}
			err := p.wheelLine(line, "5行目: w")
			require.ErrorIs(t, err, errLockLine)
			assert.ErrorContains(t, err, "5行目: w")
		})
	}
}

func Test_lockParser_commentLine(t *testing.T) {
	t.Parallel()

	t.Run("1行目の requirements の行を読む", func(t *testing.T) {
		t.Parallel()
		var p lockParser
		require.NoError(t, p.commentLine(1, requirementsLine("a==1"), "w"))
		assert.Equal(t, "a==1", p.req)
		assert.True(t, p.hasReq)
	})
	t.Run("requirements の行でないコメントは落ちる", func(t *testing.T) {
		t.Parallel()
		var p lockParser
		require.ErrorIs(t, p.commentLine(1, "# other", "w"), errLockLine)
	})
	t.Run("1行目でない requirements の行は落ちる", func(t *testing.T) {
		t.Parallel()
		var p lockParser
		require.ErrorIs(t, p.commentLine(2, requirementsLine("a==1"), "w"), errRequirementsDrift)
		assert.False(t, p.hasReq)
	})
}

func Test_lockParser_startPackage(t *testing.T) {
	t.Parallel()

	t.Run("新しいパッケージを始め、見た key を空にする", func(t *testing.T) {
		t.Parallel()
		p := lockParser{seen: map[string]bool{"name": true}}
		require.NoError(t, p.startPackage(7, "w"))
		require.Len(t, p.pkgs, 1)
		assert.Equal(t, 7, p.pkgs[0].line)
		assert.Same(t, &p.pkgs[0], p.cur)
		assert.Empty(t, p.seen)
	})
	t.Run("packages = [] の後なら落ちる", func(t *testing.T) {
		t.Parallel()
		p := lockParser{empty: true}
		require.ErrorIs(t, p.startPackage(7, "w"), errLockLine)
		assert.Empty(t, p.pkgs)
	})
}

func Test_lockParser_packageBodyLine(t *testing.T) {
	t.Parallel()

	newParser := func() lockParser { return lockParser{cur: &lockPackage{}, seen: map[string]bool{}} }
	t.Run("key を cur へ読み、見た key に記録する", func(t *testing.T) {
		t.Parallel()
		p := newParser()
		require.NoError(t, p.packageBodyLine(`name = "numpy"`, "w"))
		assert.Equal(t, "numpy", p.cur.name)
		assert.True(t, p.seen["name"])
	})
	t.Run("wheel 以外の配布物の key を控える", func(t *testing.T) {
		t.Parallel()
		p := newParser()
		require.NoError(t, p.packageBodyLine(`sdist = { url = "https://x/a.tar.gz" }`, "w"))
		assert.Equal(t, []string{"sdist"}, p.cur.nonWheel)
	})
	t.Run("複数行の wheels の始まりで wheels の中に入る", func(t *testing.T) {
		t.Parallel()
		p := newParser()
		require.NoError(t, p.packageBodyLine("wheels = [", "w"))
		assert.True(t, p.inWheels)
	})
	t.Run("1行の wheels では wheels の中に入らない", func(t *testing.T) {
		t.Parallel()
		p := newParser()
		require.NoError(t, p.packageBodyLine("wheels = []", "w"))
		assert.False(t, p.inWheels)
	})
	t.Run("同じ key の2度目は落ちる", func(t *testing.T) {
		t.Parallel()
		p := newParser()
		require.NoError(t, p.packageBodyLine(`name = "a"`, "w"))
		require.ErrorIs(t, p.packageBodyLine(`name = "b"`, "w"), errLockLine)
	})
	t.Run("読めない行は置き場を添えて落ちる", func(t *testing.T) {
		t.Parallel()
		p := newParser()
		err := p.packageBodyLine(`requires-python = ">=3.9"`, "9行目: x")
		require.ErrorIs(t, err, errLockLine)
		assert.ErrorContains(t, err, "9行目: x")
	})
}

func Test_packageErrs(t *testing.T) {
	t.Parallel()

	cutoff := fixedNow.Add(-window)
	good := wheel{url: "https://x/a.whl", sha256: hashA, uploaded: cutoff.Add(-time.Hour)}
	t.Run("wheel だけで、どれも揃っていれば違反は無い", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, packageErrs(lockPackage{wheels: []wheel{good, good}}, "w", false, cutoff))
	})
	t.Run("wheel 以外の配布物を key ごとに数える", func(t *testing.T) {
		t.Parallel()
		errs := packageErrs(lockPackage{wheels: []wheel{good}, nonWheel: []string{"sdist", "vcs"}}, "w", false, cutoff)
		require.Len(t, errs, 2)
		require.ErrorIs(t, errs[0], errNotWheel)
		assert.ErrorContains(t, errs[1], "w: vcs")
	})
	t.Run("wheel が無ければ落とす", func(t *testing.T) {
		t.Parallel()
		errs := packageErrs(lockPackage{}, "w", false, cutoff)
		require.Len(t, errs, 1)
		require.ErrorIs(t, errs[0], errNoWheels)
	})
	t.Run("各 wheel の違反を入力の順に集める", func(t *testing.T) {
		t.Parallel()
		noHash := good
		noHash.url = "https://x/no-hash.whl"
		noHash.sha256 = ""
		noTime := good
		noTime.url = "https://x/no-time.whl"
		noTime.uploaded = time.Time{}
		errs := packageErrs(lockPackage{wheels: []wheel{noHash, noTime}}, "w", false, cutoff)
		require.Len(t, errs, 2)
		require.ErrorIs(t, errs[0], errNoHash)
		assert.ErrorContains(t, errs[0], noHash.url)
		require.ErrorIs(t, errs[1], errNoUploadTime)
		assert.ErrorContains(t, errs[1], noTime.url)
	})
}

func Test_wheelErrs(t *testing.T) {
	t.Parallel()

	cutoff := fixedNow.Add(-window)
	good := wheel{url: "https://x/a.whl", sha256: hashA, uploaded: cutoff.Add(-time.Hour)}
	t.Run("揃った wheel に違反は無い", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, wheelErrs(good, "w", false, cutoff))
	})
	t.Run("直接の依存は窓の内に公開されていてもよい", func(t *testing.T) {
		t.Parallel()
		w := good
		w.uploaded = fixedNow
		assert.Empty(t, wheelErrs(w, "w", true, cutoff))
	})
	for name, c := range map[string]struct {
		edit func(*wheel)
		want error
	}{
		".whl を指さない URL":   {func(w *wheel) { w.url = "https://x/a.tar.gz" }, errNotWheel},
		"空の URL":           {func(w *wheel) { w.url = "" }, errNotWheel},
		"読めない URL":         {func(w *wheel) { w.url = "://bad.whl" }, errNotWheel},
		"sha256 の無い wheel": {func(w *wheel) { w.sha256 = "" }, errNoHash},
		"公開時刻の無い wheel":    {func(w *wheel) { w.uploaded = time.Time{} }, errNoUploadTime},
		"窓の内に公開された推移的な依存":  {func(w *wheel) { w.uploaded = fixedNow }, errTooNew},
	} {
		t.Run(name+"を違反として返す", func(t *testing.T) {
			t.Parallel()
			w := good
			c.edit(&w)
			errs := wheelErrs(w, "w", false, cutoff)
			require.Len(t, errs, 1)
			require.ErrorIs(t, errs[0], c.want)
		})
	}
}

func Test_directDriftErrs(t *testing.T) {
	t.Parallel()

	t.Run("宣言と同じ版だけで載っていれば違反は無い", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, directDriftErrs(map[string]string{"a": "1"}, map[string][]string{"a": {"1"}, "b": {"2"}}))
	})
	t.Run("載っていない依存と版の違う依存を名前の順に返す", func(t *testing.T) {
		t.Parallel()
		errs := directDriftErrs(map[string]string{"b": "1", "a": "1"}, map[string][]string{"b": {"1", "2"}})
		require.Len(t, errs, 2)
		require.ErrorIs(t, errs[0], errLockDrift)
		assert.ErrorContains(t, errs[0], "a が lockfile にありません")
		assert.ErrorContains(t, errs[1], "b: .in は 1、lockfile は 2")
	})
}
