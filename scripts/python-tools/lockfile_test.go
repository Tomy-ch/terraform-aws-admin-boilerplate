package main

import (
	"bufio"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	hashC = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	hashD = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"

	// wheelIndent は、uv が複数行の wheels の要素に付ける字下げです。
	wheelIndent = "    "

	fixtureIn = "# 版の正本は mise.toml\n\ngraphifyy[terraform]==0.9.130\n"

	// fixtureRequirements は fixtureIn の宣言の正規形です。
	fixtureRequirements = "graphifyy[terraform]==0.9.130"

	// fixtureLock は lock が書く形の lockfile です（1行目の requirements の行と、uv が書く本体）。直接の依存（graphifyy）は
	// 窓の内に公開され、推移的な依存は窓の外。1行の wheels と複数行の wheels、marker を持つパッケージを含む。
	fixtureLock = requirementsPrefix + `"` + fixtureRequirements + `"
` + fixtureBody

	// fixtureBody は uv が書く lockfile の本体です。
	fixtureBody = `lock-version = "1.0"
created-by = "uv"
requires-python = ">=3.14"

[[packages]]
name = "graphifyy"
version = "0.9.130"
wheels = [{ url = "https://files.pythonhosted.org/packages/aa/graphifyy-0.9.130-py3-none-any.whl", upload-time = 2026-12-22T00:00:00Z, size = 10, hashes = { sha256 = "` + hashA + `" } }]

[[packages]]
name = "networkx"
version = "3.7"
marker = "python_full_version >= '3.14'"
wheels = [{ url = "https://files.pythonhosted.org/packages/bb/networkx-3.7-py3-none-any.whl", upload-time = 2026-09-21T16:45:14Z, size = 20, hashes = { sha256 = "` + hashB + `" } }]

[[packages]]
name = "numpy"
version = "2.5.5"
wheels = [
` + wheelIndent + `{ url = "https://files.pythonhosted.org/packages/cc/numpy-2.5.5-cp314-cp314-macosx_11_0_arm64.whl", upload-time = 2026-11-15T21:31:00Z, size = 30, hashes = { sha256 = "` + hashC + `" } },
` + wheelIndent + `{ url = "https://files.pythonhosted.org/packages/dd/numpy-2.5.5-cp314-cp314-win_amd64.whl", upload-time = 2026-11-15T21:31:17.123Z, size = 31, hashes = { sha256 = "` + hashD + `" } },
]
`
)

// fixtureDecl は fixtureIn を parseIn した結果です。
func fixtureDecl() declaration {
	return declaration{direct: map[string]string{"graphifyy": "0.9.130"}, requirements: fixtureRequirements}
}

// replaceOnce は、s の old を1回だけ new にします。old が無ければテストを落とす（書き換えの空振りで通らないため）。
func replaceOnce(t *testing.T, s, old, repl string) string {
	t.Helper()
	require.Contains(t, s, old)

	return strings.Replace(s, old, repl, 1)
}

func Test_parseIn(t *testing.T) {
	t.Parallel()

	t.Run("== の宣言を正規化した名前で返し、extras とコメントと空行を外す", func(t *testing.T) {
		t.Parallel()
		got, err := parseIn([]byte(fixtureIn + "  Tree_Sitter.Zig==1.1.2  \n"))
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"graphifyy": "0.9.130", "tree-sitter-zig": "1.1.2"}, got.direct)
		assert.Equal(t, "graphifyy[terraform]==0.9.130; tree-sitter-zig==1.1.2", got.requirements)
	})
	t.Run("requirements は名前と extras を正規化し、extras と宣言を整列する", func(t *testing.T) {
		t.Parallel()
		got, err := parseIn([]byte("Zeta==1\nalpha[Zz_Top,a.b,mid]==2\n"))
		require.NoError(t, err)
		assert.Equal(t, "alpha[a-b,mid,zz-top]==2; zeta==1", got.requirements)
	})
	t.Run("空の extra は解釈できないとして落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := parseIn([]byte("alpha[a,,b]==2\n"))
		require.ErrorIs(t, err, errInLine)
	})
	for name, body := range map[string]string{
		"空のファイル":    "",
		"コメントと空行だけ": "# a\n\n# b\n",
	} {
		t.Run(name+"は宣言0件として落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := parseIn([]byte(body))
			require.ErrorIs(t, err, errNoDirect)
		})
	}
	for name, line := range map[string]string{
		"範囲の指定":     "graphifyy>=0.9",
		"版の無い名前":    "graphifyy",
		"ファイルの取り込み": "-r other.in",
		"行末のコメント":   "graphifyy==0.9.130 # x",
		"marker":    "graphifyy==0.9.130; python_version >= '3.14'",
		"URL":       "graphifyy @ https://example.invalid/x.whl",
	} {
		t.Run(name+"の行は解釈できないとして落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := parseIn([]byte(line + "\n"))
			require.ErrorIs(t, err, errInLine)
		})
	}
	t.Run("有効な宣言の後の長すぎる行で部分的な宣言を採用しない", func(t *testing.T) {
		t.Parallel()
		_, err := parseIn([]byte(fixtureIn + strings.Repeat("a", bufio.MaxScanTokenSize+1) + "\n"))
		require.ErrorIs(t, err, bufio.ErrTooLong)
	})
	t.Run("正規化して同じ名前の重複は落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := parseIn([]byte("Foo_Bar==1\nfoo-bar==2\n"))
		require.ErrorIs(t, err, errInLine)
	})
}

func Test_checkLockfileName(t *testing.T) {
	t.Parallel()

	for _, p := range []string{"pylock.toml", "/r/python/pylock.graphify.toml", "python/pylock.a-b_c.toml"} {
		t.Run(p+" は通る", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkLockfileName(p))
		})
	}
	for _, p := range []string{"graphify.pylock.toml", "pylock..toml", "pylock.a.b.toml", "pylock.toml.bak", "Pylock.toml", "pylock-graphify.toml", ""} {
		t.Run(p+" は落ちる", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkLockfileName(p), errLockfileName)
		})
	}
}

func Test_normalizeName(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"graphifyy":       "graphifyy",
		"Tree_Sitter.Zig": "tree-sitter-zig",
		"a--_.b":          "a-b",
		"PyYAML":          "pyyaml",
	} {
		t.Run(in+" は "+want, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, normalizeName(in))
		})
	}
}

func Test_parseLock(t *testing.T) {
	t.Parallel()

	t.Run("1行と複数行の wheels を読み、パッケージを書かれた順で返す", func(t *testing.T) {
		t.Parallel()
		got, err := parseLock([]byte(fixtureLock))
		require.NoError(t, err)
		assert.True(t, got.hasRequirements)
		assert.Equal(t, fixtureRequirements, got.requirements)
		pkgs := got.packages
		require.Len(t, pkgs, 3)
		assert.Equal(t, "graphifyy", pkgs[0].name)
		assert.Equal(t, "0.9.130", pkgs[0].version)
		assert.Equal(t, 6, pkgs[0].line)
		require.Len(t, pkgs[0].wheels, 1)
		assert.Equal(t, hashA, pkgs[0].wheels[0].sha256)
		assert.Equal(t, time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), pkgs[0].wheels[0].uploaded)
		require.Len(t, pkgs[2].wheels, 2)
		assert.Equal(t, hashD, pkgs[2].wheels[1].sha256)
		assert.Equal(t, "https://files.pythonhosted.org/packages/dd/numpy-2.5.5-cp314-cp314-win_amd64.whl", pkgs[2].wheels[1].url)
	})
	t.Run("requirements の行が無ければ、無いとして返す", func(t *testing.T) {
		t.Parallel()
		got, err := parseLock([]byte(fixtureBody))
		require.NoError(t, err)
		assert.False(t, got.hasRequirements)
		assert.Len(t, got.packages, 3)
	})
	t.Run("packages = [] は0件として返す", func(t *testing.T) {
		t.Parallel()
		got, err := parseLock([]byte("lock-version = \"1.0\"\ncreated-by = \"uv\"\nrequires-python = \">=3.14\"\npackages = []\n"))
		require.NoError(t, err)
		assert.Empty(t, got.packages)
	})
	for _, key := range []string{"sdist", "archive", "vcs", "directory"} {
		t.Run(key+" は読めない行ではなく wheel 以外の配布物として控える", func(t *testing.T) {
			t.Parallel()
			lock := replaceOnce(t, fixtureLock, "version = \"3.7\"\n", "version = \"3.7\"\n"+key+" = { url = \"https://example.invalid/x\" }\n")
			got, err := parseLock([]byte(lock))
			require.NoError(t, err)
			assert.Equal(t, []string{key}, got.packages[1].nonWheel)
		})
	}
	for name, lock := range map[string]string{
		"lock-version の無い lockfile":      strings.Replace(fixtureLock, "lock-version = \"1.0\"\n", "", 1),
		"読めない lock-version":              strings.Replace(fixtureLock, "lock-version = \"1.0\"", "lock-version = \"2.0\"", 1),
		"最上位の知らない行":                      strings.Replace(fixtureLock, "created-by = \"uv\"", "created-by = \"uv\"\nextras = []", 1),
		"最上位の key の重複":                   strings.Replace(fixtureLock, "created-by = \"uv\"", "created-by = \"uv\"\ncreated-by = \"pip\"", 1),
		"パッケージの中の知らない行":                  strings.Replace(fixtureLock, "version = \"3.7\"", "version = \"3.7\"\ndependencies = []", 1),
		"パッケージの中の key の重複":               strings.Replace(fixtureLock, "version = \"3.7\"", "version = \"3.7\"\nversion = \"3.8\"", 1),
		"wheels の重複":                     strings.Replace(fixtureLock, "version = \"2.5.5\"\n", "version = \"2.5.5\"\nwheels = []\n", 1),
		"閉じない複数行の wheels":                strings.TrimSuffix(fixtureLock, "]\n"),
		"複数行の wheels の字下げの違う要素":          strings.Replace(fixtureLock, "    { url = \"https://files.pythonhosted.org/packages/cc", "  { url = \"https://files.pythonhosted.org/packages/cc", 1),
		"wheel の知らない欄":                   strings.Replace(fixtureLock, "size = 20,", "size = 20, path = \"x.whl\",", 1),
		"packages = [] の後の [[packages]]": strings.Replace(fixtureLock, "requires-python = \">=3.14\"\n", "requires-python = \">=3.14\"\npackages = []\n", 1),
		"packages = [] の重複":              "lock-version = \"1.0\"\npackages = []\npackages = []\n",
		"末尾の , の無い複数行の wheels の要素":       strings.Replace(fixtureLock, hashC+"\" } },", hashC+"\" } }", 1),
		"末尾の , の無い複数行の wheels の最後の要素":    strings.Replace(fixtureLock, hashD+"\" } },", hashD+"\" } }", 1),
		"requirements の行のほかのコメント":        strings.Replace(fixtureLock, "created-by = \"uv\"\n", "created-by = \"uv\"\n# note\n", 1),
		"uv の見出しのコメント":                   "# This file was autogenerated by uv\n" + fixtureBody,
		"引用符の閉じない requirements の行":       strings.Replace(fixtureLock, fixtureRequirements+"\"", fixtureRequirements, 1),
		"字下げした key":                      strings.Replace(fixtureLock, "name = \"numpy\"", "  name = \"numpy\"", 1),
	} {
		t.Run(name+"は解釈できないとして落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := parseLock([]byte(lock))
			require.ErrorIs(t, err, errLockLine)
		})
	}
	t.Run("完全なパッケージの後の長すぎる行で照合を通さない", func(t *testing.T) {
		t.Parallel()
		lock := []byte(fixtureLock + strings.Repeat("x", 4*1024*1024+1) + "\n")
		_, err := parseLock(lock)
		require.ErrorIs(t, err, bufio.ErrTooLong)
		_, err = verify(lock, fixtureDecl(), fixedNow)
		require.ErrorIs(t, err, bufio.ErrTooLong)
	})
	t.Run("空のファイルは lock-version が無いとして落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := parseLock(nil)
		require.ErrorIs(t, err, errLockLine)
	})
	for name, lock := range map[string]string{
		"1行目でない requirements の行": "\n" + fixtureLock,
		"requirements の行の重複":     requirementsLine(fixtureRequirements) + "\n" + fixtureLock,
	} {
		t.Run(name+"は requirements のずれとして落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := parseLock([]byte(lock))
			require.ErrorIs(t, err, errRequirementsDrift)
			assert.Equal(t, 1, exitCode(err))
		})
	}
	t.Run("落ちた行の番号を添える", func(t *testing.T) {
		t.Parallel()
		_, err := parseLock([]byte(strings.Replace(fixtureLock, "version = \"3.7\"", "version = \"3.7\"\nunknown = 1", 1)))
		require.ErrorIs(t, err, errLockLine)
		assert.Contains(t, err.Error(), "14行目: unknown = 1")
	})
}

func Test_topLine(t *testing.T) {
	t.Parallel()

	t.Run("最上位の3つの key を控える", func(t *testing.T) {
		t.Parallel()
		top := map[string]bool{}
		var empty bool
		for _, line := range []string{`lock-version = "1.0"`, `created-by = "uv"`, `requires-python = ">=3.14"`} {
			require.NoError(t, topLine(line, top, &empty))
		}
		assert.Equal(t, map[string]bool{"lock-version": true, "created-by": true, "requires-python": true}, top)
		assert.False(t, empty)
	})
	t.Run("packages = [] を控え、2度目は落ちる", func(t *testing.T) {
		t.Parallel()
		var empty bool
		require.NoError(t, topLine("packages = []", map[string]bool{}, &empty))
		assert.True(t, empty)
		require.ErrorIs(t, topLine("packages = []", map[string]bool{}, &empty), errLockLine)
	})
	for name, line := range map[string]string{
		"読めない lock-version": `lock-version = "1.1"`,
		"知らない key":          `environments = ["x"]`,
		"引用符の無い値":           `created-by = uv`,
	} {
		t.Run(name+"は落ちる", func(t *testing.T) {
			t.Parallel()
			var empty bool
			require.ErrorIs(t, topLine(line, map[string]bool{}, &empty), errLockLine)
		})
	}
	t.Run("key の重複は落ちる", func(t *testing.T) {
		t.Parallel()
		var empty bool
		require.ErrorIs(t, topLine(`created-by = "uv"`, map[string]bool{"created-by": true}, &empty), errLockLine)
	})
}

func Test_packageLine(t *testing.T) {
	t.Parallel()

	t.Run("name と version を書き、marker と index は key だけ返す", func(t *testing.T) {
		t.Parallel()
		var p lockPackage
		for line, want := range map[string]string{
			`name = "numpy"`:                     "name",
			`version = "2.5.5"`:                  "version",
			`marker = "sys_platform == 'linux'"`: "marker",
			`index = "https://pypi.org/simple"`:  "index",
		} {
			key, inline, err := packageLine(&p, line)
			require.NoError(t, err)
			assert.Equal(t, want, key)
			assert.False(t, inline)
		}
		assert.Equal(t, "numpy", p.name)
		assert.Equal(t, "2.5.5", p.version)
	})
	t.Run("複数行の wheels の始まりは inline でない wheels", func(t *testing.T) {
		t.Parallel()
		key, inline, err := packageLine(&lockPackage{}, "wheels = [")
		require.NoError(t, err)
		assert.Equal(t, "wheels", key)
		assert.False(t, inline)
	})
	t.Run("1行の wheels の要素をすべて読む", func(t *testing.T) {
		t.Parallel()
		var p lockPackage
		item := `{ url = "https://x/a.whl", upload-time = 2026-01-01T00:00:00Z, size = 1, hashes = { sha256 = "` + hashA + `" } }`
		key, inline, err := packageLine(&p, "wheels = ["+item+", "+item+"]")
		require.NoError(t, err)
		assert.Equal(t, "wheels", key)
		assert.True(t, inline)
		assert.Len(t, p.wheels, 2)
	})
	t.Run("空の1行の wheels は要素0件", func(t *testing.T) {
		t.Parallel()
		var p lockPackage
		_, inline, err := packageLine(&p, "wheels = []")
		require.NoError(t, err)
		assert.True(t, inline)
		assert.Empty(t, p.wheels)
	})
	for name, line := range map[string]string{
		"知らない key":       `requires-python = ">=3.9"`,
		"壊れた wheels の要素": `wheels = [{ url = "https://x/a.whl" ]`,
	} {
		t.Run(name+"は落ちる", func(t *testing.T) {
			t.Parallel()
			_, _, err := packageLine(&lockPackage{}, line)
			require.ErrorIs(t, err, errLockLine)
		})
	}
}

func Test_parseWheel(t *testing.T) {
	t.Parallel()

	t.Run("url と公開時刻と sha256 を読む", func(t *testing.T) {
		t.Parallel()
		w, err := parseWheel(`{ url = "https://x/a.whl", upload-time = 2026-12-13T21:51:30Z, size = 2233922, hashes = { sha256 = "` + hashA + `" } }`)
		require.NoError(t, err)
		assert.Equal(t, wheel{url: "https://x/a.whl", uploaded: time.Date(2026, 12, 13, 21, 51, 30, 0, time.UTC), sha256: hashA}, w)
	})
	t.Run("欠けた欄は空のまま返す", func(t *testing.T) {
		t.Parallel()
		w, err := parseWheel(`{ size = 1 }`)
		require.NoError(t, err)
		assert.Equal(t, wheel{}, w)
	})
	t.Run("空のハッシュの表は sha256 を空のまま返す", func(t *testing.T) {
		t.Parallel()
		w, err := parseWheel(`{ url = "https://x/a.whl", hashes = {} }`)
		require.NoError(t, err)
		assert.Empty(t, w.sha256)
	})
	for name, s := range map[string]string{
		"知らない欄":          `{ url = "https://x/a.whl", path = "a.whl" }`,
		"sha256 以外のハッシュ": `{ hashes = { md5 = "x" } }`,
		"読めない公開時刻":       `{ upload-time = 2026-12-13 }`,
		"数でない size":      `{ size = "1" }`,
		"引用符の無い url":     `{ url = https://x/a.whl }`,
		"エスケープを含む url":   `{ url = "https://x/\"a.whl" }`,
		"引用符の無い sha256":  `{ hashes = { sha256 = ` + hashA + ` } }`,
		"表でない":           `url = "https://x/a.whl"`,
	} {
		t.Run(name+"は落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := parseWheel(s)
			require.ErrorIs(t, err, errLockLine)
		})
	}
}

func Test_parseInline(t *testing.T) {
	t.Parallel()

	t.Run("key から値の字面への対応を返し、入れ子の表を1つの値にする", func(t *testing.T) {
		t.Parallel()
		got, err := parseInline(`{ a = "x, y", b = 1, c = { d = "e" } }`)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"a": `"x, y"`, "b": "1", "c": `{ d = "e" }`}, got)
	})
	t.Run("空の表は0件", func(t *testing.T) {
		t.Parallel()
		got, err := parseInline("{}")
		require.NoError(t, err)
		assert.Empty(t, got)
	})
	for name, s := range map[string]string{
		"波括弧で始まらない": `a = 1 }`,
		"波括弧で終わらない": `{ a = 1`,
		"= の無い欄":    `{ a }`,
		"空の値":       `{ a = }`,
		"key の重複":   `{ a = 1, a = 2 }`,
		"閉じない入れ子":   `{ a = { b = 1 }`,
	} {
		t.Run(name+"は落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := parseInline(s)
			require.ErrorIs(t, err, errLockLine)
		})
	}
}

func Test_splitTop(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		in   string
		want []string
	}{
		"入れ子と文字列の中の , では区切らない": {`{ a = "1,2" }, { b = { c = 1, d = 2 } }`, []string{`{ a = "1,2" }`, `{ b = { c = 1, d = 2 } }`}},
		"末尾の , は許す":            {`a, b,`, []string{"a", "b"}},
		"空は0件":                 {"", nil},
		"空白だけも0件":              {"   ", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := splitTop(c.in)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}
	for name, s := range map[string]string{
		"空の要素":       `a, , b`,
		", だけ":       `,`,
		"閉じない引用符":    `"a, b`,
		"閉じない波括弧":    `{ a`,
		"開いていない閉じ括弧": `a }, { b`,
	} {
		t.Run(name+"は落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := splitTop(s)
			require.ErrorIs(t, err, errLockLine)
		})
	}
}

func Test_unquote(t *testing.T) {
	t.Parallel()

	t.Run("基本文字列の中身を返す", func(t *testing.T) {
		t.Parallel()
		got, err := unquote(`"https://x/a.whl"`)
		require.NoError(t, err)
		assert.Equal(t, "https://x/a.whl", got)
	})
	for name, v := range map[string]string{
		"引用符が無い":     `abc`,
		"片側だけ":       `"abc`,
		"エスケープを含む":   `"a\"b"`,
		"リテラル文字列":    `'abc'`,
		"引用符の外に字がある": `"a" b`,
	} {
		t.Run(name+"は落ちる", func(t *testing.T) {
			t.Parallel()
			_, err := unquote(v)
			require.ErrorIs(t, err, errLockLine)
		})
	}
}

func Test_verify(t *testing.T) {
	t.Parallel()

	t.Run("wheel だけ・ハッシュつき・宣言どおり・窓の外ならパッケージの件数を返す。直接の依存は窓の内でよい", func(t *testing.T) {
		t.Parallel()
		n, err := verify([]byte(fixtureLock), fixtureDecl(), fixedNow)
		require.NoError(t, err)
		assert.Equal(t, 3, n)
	})
	t.Run("直接の依存の名前は正規化して比べる", func(t *testing.T) {
		t.Parallel()
		lock := replaceOnce(t, fixtureLock, `name = "graphifyy"`, `name = "GraphifyY"`)
		_, err := verify([]byte(lock), fixtureDecl(), fixedNow)
		require.NoError(t, err)
	})
	t.Run("推移的な依存の公開がちょうど窓の境なら通り、1秒新しければ落ちる", func(t *testing.T) {
		t.Parallel()
		border := fixedNow.Add(-7 * 24 * time.Hour)
		at := func(ts time.Time) string {
			return replaceOnce(t, fixtureLock, "upload-time = 2026-09-21T16:45:14Z", "upload-time = "+ts.Format(time.RFC3339))
		}
		_, err := verify([]byte(at(border)), fixtureDecl(), fixedNow)
		require.NoError(t, err)
		_, err = verify([]byte(at(border.Add(time.Second))), fixtureDecl(), fixedNow)
		require.ErrorIs(t, err, errTooNew)
		assert.Contains(t, err.Error(), "networkx")
	})
	t.Run("窓の日数は cooldown の RegistryWindowDays", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 7*24*time.Hour, window)
	})
	t.Run("同じ名前のパッケージが marker で分かれていてもよく、直接の依存ならどれも宣言の版でなければ落ちる", func(t *testing.T) {
		t.Parallel()
		second := "\n[[packages]]\nname = \"graphifyy\"\nversion = \"0.9.131\"\nwheels = [{ url = \"https://x/graphifyy-0.9.131-py3-none-any.whl\", upload-time = 2026-01-01T00:00:00Z, size = 1, hashes = { sha256 = \"" + hashA + "\" } }]\n"
		_, err := verify([]byte(fixtureLock+second), fixtureDecl(), fixedNow)
		require.ErrorIs(t, err, errLockDrift)
		assert.Contains(t, err.Error(), ".in は 0.9.130、lockfile は 0.9.131")
	})
	for name, c := range map[string]struct {
		lock string
		want error
	}{
		"sdist を持つパッケージ": {
			strings.Replace(fixtureLock, "version = \"3.7\"\n", "version = \"3.7\"\nsdist = { url = \"https://x/networkx-3.7.tar.gz\" }\n", 1), errNotWheel,
		},
		".whl で終わらない url": {
			strings.Replace(fixtureLock, "networkx-3.7-py3-none-any.whl", "networkx-3.7.tar.gz", 1), errNotWheel,
		},
		"url の無い wheel": {
			strings.Replace(fixtureLock, `url = "https://files.pythonhosted.org/packages/bb/networkx-3.7-py3-none-any.whl", `, "", 1), errNotWheel,
		},
		"sha256 の無い wheel": {
			strings.Replace(fixtureLock, `, hashes = { sha256 = "`+hashC+`" }`, "", 1), errNoHash,
		},
		"64桁でない sha256": {
			strings.Replace(fixtureLock, hashB, hashB[:63], 1), errNoHash,
		},
		"大文字の sha256": {
			strings.Replace(fixtureLock, hashB, strings.ToUpper(hashB), 1), errNoHash,
		},
		"公開時刻の無い wheel": {
			strings.Replace(fixtureLock, "upload-time = 2026-11-15T21:31:17.123Z, ", "", 1), errNoUploadTime,
		},
		"wheel の無いパッケージ": {
			strings.Replace(fixtureLock, "wheels = [{ url = \"https://files.pythonhosted.org/packages/bb/networkx-3.7-py3-none-any.whl\", upload-time = 2026-09-21T16:45:14Z, size = 20, hashes = { sha256 = \""+hashB+"\" } }]\n", "", 1), errNoWheels,
		},
		"空の wheels": {
			strings.Replace(fixtureLock, "wheels = [{ url = \"https://files.pythonhosted.org/packages/bb/networkx-3.7-py3-none-any.whl\", upload-time = 2026-09-21T16:45:14Z, size = 20, hashes = { sha256 = \""+hashB+"\" } }]", "wheels = []", 1), errNoWheels,
		},
		"version の無いパッケージ": {
			strings.Replace(fixtureLock, "version = \"3.7\"\n", "", 1), errPackageField,
		},
		"name の無いパッケージ": {
			strings.Replace(fixtureLock, "name = \"networkx\"\n", "", 1), errPackageField,
		},
		"直接の依存の版のずれ": {
			strings.Replace(fixtureLock, `version = "0.9.130"`, `version = "0.9.129"`, 1), errLockDrift,
		},
		"requirements の行の無い lockfile": {
			fixtureBody, errRequirementsDrift,
		},
		"extras だけが .in と違う requirements の行": {
			strings.Replace(fixtureLock, "graphifyy[terraform]", "graphifyy[sql,terraform]", 1), errRequirementsDrift,
		},
		"直接の依存の欠け": {
			strings.Replace(fixtureLock, `name = "graphifyy"`, `name = "graphify"`, 1), errLockDrift,
		},
	} {
		t.Run(name+"は落ちる", func(t *testing.T) {
			t.Parallel()
			require.NotEqual(t, fixtureLock, c.lock, "書き換えが当たっていない")
			_, err := verify([]byte(c.lock), fixtureDecl(), fixedNow)
			require.ErrorIs(t, err, c.want)
		})
	}
	t.Run("複数の違反をまとめて返す", func(t *testing.T) {
		t.Parallel()
		lock := replaceOnce(t, fixtureLock, hashB, "x")
		lock = replaceOnce(t, lock, `version = "0.9.130"`, `version = "0.9.129"`)
		_, err := verify([]byte(lock), fixtureDecl(), fixedNow)
		require.ErrorIs(t, err, errNoHash)
		require.ErrorIs(t, err, errLockDrift)
	})
	t.Run("パッケージが0件なら落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := verify([]byte("lock-version = \"1.0\"\npackages = []\n"), fixtureDecl(), fixedNow)
		require.ErrorIs(t, err, errNoPackages)
	})
	t.Run("直接の依存が0件なら lockfile を読む前に落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := verify([]byte("unknown"), declaration{}, fixedNow)
		require.ErrorIs(t, err, errNoDirect)
	})
	t.Run("解釈できない lockfile は落ちる", func(t *testing.T) {
		t.Parallel()
		_, err := verify([]byte(fixtureLock+"unknown = 1\n"), fixtureDecl(), fixedNow)
		require.ErrorIs(t, err, errLockLine)
	})
}

func Test_requirementsLine(t *testing.T) {
	t.Parallel()

	t.Run("前置きと引用符で囲んだ正規形を1行にし、parseLock が読み戻せる", func(t *testing.T) {
		t.Parallel()
		line := requirementsLine(fixtureRequirements)
		assert.Equal(t, `# python-tools: requirements = "graphifyy[terraform]==0.9.130"`, line)
		got, err := parseLock([]byte(line + "\n" + fixtureBody))
		require.NoError(t, err)
		assert.Equal(t, fixtureRequirements, got.requirements)
	})
}
