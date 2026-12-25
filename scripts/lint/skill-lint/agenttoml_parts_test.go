package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_tableHeader(t *testing.T) {
	t.Parallel()

	t.Run("表の見出しは、その名前と真を返す", func(t *testing.T) {
		t.Parallel()
		name, ok, err := tableHeader("[a . b] # 注釈", newKeySpace(), map[string]int{})
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "a.b", name)
	})

	t.Run("表の配列は、要素ごとに別の名前を返す", func(t *testing.T) {
		t.Parallel()
		keys, arrays := newKeySpace(), map[string]int{}
		first, ok, err := tableHeader("[[a]]", keys, arrays)
		require.NoError(t, err)
		assert.True(t, ok)
		second, _, err := tableHeader("[[a]]", keys, arrays)
		require.NoError(t, err)
		assert.Equal(t, "a#+", first)
		assert.Equal(t, "a#++", second)
	})

	t.Run("見出しでなければ偽を返す", func(t *testing.T) {
		t.Parallel()
		name, ok, err := tableHeader("a = 1", newKeySpace(), map[string]int{})
		require.NoError(t, err)
		assert.False(t, ok)
		assert.Empty(t, name)
	})

	t.Run("同じ表を2度定義すれば errInvalidTOML を返す", func(t *testing.T) {
		t.Parallel()
		keys := newKeySpace()
		_, _, err := tableHeader("[a]", keys, map[string]int{})
		require.NoError(t, err)
		_, _, err = tableHeader("[a]", keys, map[string]int{})
		require.ErrorIs(t, err, errInvalidTOML)
	})

	t.Run("表を表の配列として定義し直せば errInvalidTOML を返す", func(t *testing.T) {
		t.Parallel()
		keys := newKeySpace()
		_, _, err := tableHeader("[a]", keys, map[string]int{})
		require.NoError(t, err)
		_, _, err = tableHeader("[[a]]", keys, map[string]int{})
		require.ErrorIs(t, err, errInvalidTOML)
	})
}

func Test_keyValue(t *testing.T) {
	t.Parallel()

	t.Run("最上位のキーの値を top へ入れ、読んだ行は0", func(t *testing.T) {
		t.Parallel()
		top := map[string]tomlValue{}
		n, err := keyValue(`name = "x" # 注釈`, nil, "", newKeySpace(), top)
		require.NoError(t, err)
		assert.Zero(t, n)
		assert.Equal(t, map[string]tomlValue{"name": {str: "x", isString: true}}, top)
	})

	t.Run("複数行の文字列は、使った行の数を返す", func(t *testing.T) {
		t.Parallel()
		top := map[string]tomlValue{}
		n, err := keyValue(`d = """`, []string{"a", `b"""`, "c = 1"}, "", newKeySpace(), top)
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		assert.Equal(t, tomlValue{str: "a\nb", isString: true}, top["d"])
	})

	t.Run("表の中のキーとドットのキーは top へ入れない", func(t *testing.T) {
		t.Parallel()
		top := map[string]tomlValue{}
		_, err := keyValue("a = 1", nil, "t", newKeySpace(), top)
		require.NoError(t, err)
		_, err = keyValue("b.c = 1", nil, "", newKeySpace(), top)
		require.NoError(t, err)
		assert.Empty(t, top)
	})

	t.Run("文字列でない値は、文字列でない値として入れる", func(t *testing.T) {
		t.Parallel()
		top := map[string]tomlValue{}
		_, err := keyValue("n = 1", nil, "", newKeySpace(), top)
		require.NoError(t, err)
		assert.Equal(t, map[string]tomlValue{"n": {}}, top)
	})

	tests := map[string]struct {
		line string
		more []string
	}{
		"キーと値の組でなければ errInvalidTOML を返す":    {line: "x"},
		"値が読めなければ errInvalidTOML を返す":       {line: "a = ?"},
		"複数行の文字列が閉じなければ errInvalidTOML を返す": {line: `a = """`, more: []string{"x"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			top := map[string]tomlValue{}
			_, err := keyValue(tt.line, tt.more, "", newKeySpace(), top)
			require.ErrorIs(t, err, errInvalidTOML)
			assert.Empty(t, top)
		})
	}

	t.Run("同じキーを2度定義すれば errInvalidTOML を返す", func(t *testing.T) {
		t.Parallel()
		keys, top := newKeySpace(), map[string]tomlValue{}
		_, err := keyValue("a = 1", nil, "", keys, top)
		require.NoError(t, err)
		_, err = keyValue("a = 2", nil, "", keys, top)
		require.ErrorIs(t, err, errInvalidTOML)
	})
}

func Test_inlineValue(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			value string
			want  tomlValue
		}{
			"基本文字列はエスケープを解く":  {value: `"a\tb"`, want: tomlValue{str: "a\tb", isString: true}},
			"リテラル文字列はそのまま":    {value: `'a\tb'`, want: tomlValue{str: `a\tb`, isString: true}},
			"文字列でない値は中身を持たない": {value: "[1, 2]", want: tomlValue{}},
			"値の後ろの注釈は受ける":     {value: `"x"  # 注釈`, want: tomlValue{str: "x", isString: true}},
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got, err := inlineValue(tt.value)
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]string{
			"値の後ろに余分な文字があれば errInvalidTOML を返す": `"x" y`,
			"文字列が閉じていなければ errInvalidTOML を返す":   `"x`,
			"値として読めなければ errInvalidTOML を返す":     "?",
		}
		for name, value := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, err := inlineValue(value)
				require.ErrorIs(t, err, errInvalidTOML)
			})
		}
	})
}

func Test_closeMultiline(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			body  string
			delim string
			want  string
		}{
			"開きの直後の改行は中身に含めない": {body: "\na\"\"\"", delim: `"""`, want: "a"},
			"閉じの直後の引用符2つは中身":   {body: `x"""""`, delim: `"""`, want: `x""`},
			"基本文字列はエスケープを解く":   {body: `a\tb"""`, delim: `"""`, want: "a\tb"},
			"リテラルはエスケープを解かない":  {body: `a\tb'''`, delim: `'''`, want: `a\tb`},
			"閉じの後ろの注釈は受ける":     {body: `x""" # 注釈`, delim: `"""`, want: "x"},
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				end := strings.Index(tt.body, tt.delim)
				got, err := closeMultiline(tt.body, end, tt.delim)
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
			})
		}
	})

	t.Run("閉じの後ろに余分な文字があれば errInvalidTOML を返す", func(t *testing.T) {
		t.Parallel()
		_, err := closeMultiline(`x""" y`, 1, `"""`)
		require.ErrorIs(t, err, errInvalidTOML)
	})

	t.Run("エスケープが読めなければ errInvalidTOML を返す", func(t *testing.T) {
		t.Parallel()
		_, err := closeMultiline(`\q"""`, 2, `"""`)
		require.ErrorIs(t, err, errInvalidTOML)
	})
}

func Test_unicodeEscape(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			s     string
			c     byte
			want  rune
			wantN int
		}{
			"\\u は4桁を読み、後ろの文字を残す": {s: "00e9bc", c: 'u', want: 'é', wantN: 4},
			"\\U は8桁を読む":          {s: "0001F600", c: 'U', want: '\U0001F600', wantN: 8},
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got, n, err := unicodeEscape(tt.s, tt.c)
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
				assert.Equal(t, tt.wantN, n)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		tests := map[string]struct {
			s string
			c byte
		}{
			"桁が足りなければ errInvalidTOML を返す":         {s: "00e", c: 'u'},
			"16進数でなければ errInvalidTOML を返す":        {s: "00g9", c: 'u'},
			"Unicode の範囲を超えれば errInvalidTOML を返す": {s: "00110000", c: 'U'},
			"サロゲートは errInvalidTOML を返す":           {s: "D800", c: 'u'},
		}
		for name, tt := range tests {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, _, err := unicodeEscape(tt.s, tt.c)
				require.ErrorIs(t, err, errInvalidTOML)
			})
		}
	})
}

func Test_startsLineEnd(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		s    string
		want bool
	}{
		"改行で始まれば真":     {s: "\nx", want: true},
		"空白を挟んだ改行も真":   {s: " \t\nx", want: true},
		"改行の前に文字があれば偽": {s: " x\n", want: false},
		"空白だけなら偽":      {s: " \t", want: false},
		"空なら偽":         {s: "", want: false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, startsLineEnd(tt.s))
		})
	}
}

func Test_skipLineContinuation(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		body string
		i    int
		want int
	}{
		"空白と改行を、次の空白でない文字の手前まで落とす": {body: "a\\ \n  b", i: 1, want: 5},
		"末尾まで空白なら最後の文字の位置を返す":      {body: "a\\\n ", i: 1, want: 3},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, skipLineContinuation(tt.body, tt.i))
		})
	}
}
