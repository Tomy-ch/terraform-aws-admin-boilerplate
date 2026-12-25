package markers

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMarkers_kind(t *testing.T) {
	t.Parallel()
	m := New("sample")

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("印の語を返す", func(t *testing.T) {
			t.Parallel()
			kind, ok, err := m.kind("x: 1 # sample:replace-end")
			require.NoError(t, err)
			assert.True(t, ok)
			assert.Equal(t, "replace-end", kind)
		})

		t.Run("印が無ければ ok を返さない", func(t *testing.T) {
			t.Parallel()
			_, ok, err := m.kind("# 普通のコメント")
			require.NoError(t, err)
			assert.False(t, ok)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		// 語の後ろを語境界で切ると、line-x が line として通る。
		t.Run("既知の語で始まる別の語はエラーにする", func(t *testing.T) {
			t.Parallel()
			_, _, err := m.kind("# sample:line-x")
			require.ErrorIs(t, err, ErrUnknownMarker)
		})

		t.Run("語の無い印はエラーにする", func(t *testing.T) {
			t.Parallel()
			_, _, err := m.kind("# sample:")
			require.ErrorIs(t, err, ErrUnknownMarker)
		})

		for _, line := range []string{"# SAMPLE:begin", "<!-- sample :line -->", "/* sample:line */", "-- sample:line"} {
			t.Run("綴りの揺れた印 "+line+" はエラーにする", func(t *testing.T) {
				t.Parallel()
				_, _, err := m.kind(line)
				require.ErrorIs(t, err, ErrUnknownMarker)
			})
		}

		t.Run("名前空間に続く : の無い語は印として扱わない", func(t *testing.T) {
			t.Parallel()
			_, ok, err := m.kind("see scripts/release/sample-remove/")
			require.NoError(t, err)
			assert.False(t, ok)
		})

		t.Run("1行に2つの印があればエラーにする", func(t *testing.T) {
			t.Parallel()
			_, _, err := m.kind("# sample:begin # sample:end")
			require.ErrorIs(t, err, ErrUnknownMarker)
		})
	})
}

func Test_restore(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			in   string
			want string
		}{
			{name: "# の行から字下げを残して戻す", in: "    # = key: v", want: "    key: v"},
			{name: "// の行を戻す", in: "// = x := 1", want: "x := 1"},
			{name: "HTML コメントの行を戻す", in: "<!-- = 本文 -->", want: "本文"},
			{name: "= の後ろが空なら空行に戻す", in: "# =", want: ""},
			{name: "空の HTML コメントの行は空行に戻す", in: "<!-- = -->", want: ""},
			{name: "字下げのタブを残す", in: "\t# = x", want: "\tx"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				got, err := restore(tt.in)
				require.NoError(t, err)
				assert.Equal(t, tt.want, got)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("= の無いコメントはエラーにする", func(t *testing.T) {
			t.Parallel()
			_, err := restore("# key: v")
			require.ErrorIs(t, err, ErrBadReplacement)
		})
	})
}

func Test_stripState_keep(t *testing.T) {
	t.Parallel()

	t.Run("行を足し、取り除いた跡の印を下ろす", func(t *testing.T) {
		t.Parallel()
		s := stripState{seam: true}
		s.keep("a")
		assert.Equal(t, []string{"a"}, s.out)
		assert.False(t, s.seam)
	})

	t.Run("取り除いた跡で直前が空行なら、空行を足さない", func(t *testing.T) {
		t.Parallel()
		s := stripState{out: []string{"a", ""}, seam: true}
		s.keep("  ")
		assert.Equal(t, []string{"a", ""}, s.out)
		assert.True(t, s.seam)
	})

	t.Run("取り除いた跡でなければ空行を重ねて足す", func(t *testing.T) {
		t.Parallel()
		s := stripState{out: []string{""}}
		s.keep("")
		assert.Equal(t, []string{"", ""}, s.out)
	})
}

func Test_stripState_inReplace(t *testing.T) {
	t.Parallel()

	t.Run("replace-with より前の行は消す", func(t *testing.T) {
		t.Parallel()
		s := stripState{replace: replaceBefore}
		require.NoError(t, s.inReplace(2, "x", "", false))
		assert.Empty(t, s.out)
		assert.True(t, s.seam)
	})

	t.Run("replace-with の後ろの行はコメントを外して戻す", func(t *testing.T) {
		t.Parallel()
		s := stripState{replace: replaceBefore}
		require.NoError(t, s.inReplace(2, "", kindReplaceWith, true))
		require.NoError(t, s.inReplace(3, "  # = x: 1", "", false))
		require.NoError(t, s.inReplace(4, "", kindReplaceEnd, true))
		assert.Equal(t, []string{"  x: 1"}, s.out)
		assert.Equal(t, replaceOutside, s.replace)
	})

	t.Run("begin の区間の中では戻す行も残さない", func(t *testing.T) {
		t.Parallel()
		s := stripState{replace: replaceAfter, depth: 1}
		require.NoError(t, s.inReplace(3, "# = x", "", false))
		assert.Empty(t, s.out)
	})

	t.Run("区間の中の replace-begin は ErrNestedReplace", func(t *testing.T) {
		t.Parallel()
		s := stripState{replace: replaceBefore}
		require.ErrorIs(t, s.inReplace(2, "", kindReplaceBegin, true), ErrNestedReplace)
	})

	t.Run("2回目の replace-with は ErrUnbalanced", func(t *testing.T) {
		t.Parallel()
		s := stripState{replace: replaceAfter}
		require.ErrorIs(t, s.inReplace(3, "", kindReplaceWith, true), ErrUnbalanced)
	})

	t.Run("区間の中の begin は ErrUnbalanced", func(t *testing.T) {
		t.Parallel()
		s := stripState{replace: replaceBefore}
		require.ErrorIs(t, s.inReplace(2, "", kindBegin, true), ErrUnbalanced)
	})

	t.Run("戻す行が = の形でなければ ErrBadReplacement", func(t *testing.T) {
		t.Parallel()
		s := stripState{replace: replaceAfter}
		require.ErrorIs(t, s.inReplace(3, "x: 1", "", false), ErrBadReplacement)
	})
}

func Test_stripState_outside(t *testing.T) {
	t.Parallel()

	t.Run("深さ 0 の印でない行を残す", func(t *testing.T) {
		t.Parallel()
		s := stripState{}
		require.NoError(t, s.outside(1, "a", "", false))
		assert.Equal(t, []string{"a"}, s.out)
	})

	t.Run("begin で深さを数え、最初の begin の行を覚え、区間の中の行を消す", func(t *testing.T) {
		t.Parallel()
		s := stripState{}
		require.NoError(t, s.outside(1, "", kindBegin, true))
		require.NoError(t, s.outside(2, "", kindBegin, true))
		require.NoError(t, s.outside(3, "a", "", false))
		assert.Equal(t, 2, s.depth)
		assert.Equal(t, 1, s.blockStart)
		assert.Empty(t, s.out)
		require.NoError(t, s.outside(4, "", kindEnd, true))
		assert.Equal(t, 1, s.depth)
	})

	t.Run("line の印の行を消す", func(t *testing.T) {
		t.Parallel()
		s := stripState{}
		require.NoError(t, s.outside(1, "a # sample:line", kindLine, true))
		assert.Empty(t, s.out)
		assert.True(t, s.seam)
	})

	t.Run("replace-begin で区間に入り、その行を覚える", func(t *testing.T) {
		t.Parallel()
		s := stripState{}
		require.NoError(t, s.outside(5, "", kindReplaceBegin, true))
		assert.Equal(t, replaceBefore, s.replace)
		assert.Equal(t, 5, s.replaceStart)
	})

	t.Run("begin の無い end は ErrUnbalanced", func(t *testing.T) {
		t.Parallel()
		s := stripState{}
		require.ErrorIs(t, s.outside(1, "", kindEnd, true), ErrUnbalanced)
	})

	t.Run("replace-begin の無い replace-with は ErrUnbalanced", func(t *testing.T) {
		t.Parallel()
		s := stripState{}
		require.ErrorIs(t, s.outside(1, "", kindReplaceWith, true), ErrUnbalanced)
	})
}

func Test_stripState_finish(t *testing.T) {
	t.Parallel()

	t.Run("区間がすべて閉じていれば誤りを返さない", func(t *testing.T) {
		t.Parallel()
		s := stripState{}
		require.NoError(t, s.finish())
	})

	t.Run("replace の区間が閉じていなければ ErrUnbalanced で開いた行を名指す", func(t *testing.T) {
		t.Parallel()
		s := stripState{replace: replaceBefore, replaceStart: 7}
		err := s.finish()
		require.ErrorIs(t, err, ErrUnbalanced)
		assert.Contains(t, err.Error(), "7 行目")
	})

	t.Run("replace-with の後で replace-end が無ければ ErrUnbalanced で replace-begin の行を名指す", func(t *testing.T) {
		t.Parallel()
		s := stripState{replace: replaceAfter, replaceStart: 5}
		err := s.finish()
		require.ErrorIs(t, err, ErrUnbalanced)
		assert.Contains(t, err.Error(), "5 行目の replace-begin が閉じていません")
	})

	t.Run("begin の区間が閉じていなければ ErrUnbalanced で開いた行を名指す", func(t *testing.T) {
		t.Parallel()
		s := stripState{depth: 1, blockStart: 3}
		err := s.finish()
		require.ErrorIs(t, err, ErrUnbalanced)
		assert.Contains(t, err.Error(), "3 行目")
	})

	t.Run("replace の区間と begin の区間が両方開いていれば、replace-begin を先に報告する", func(t *testing.T) {
		t.Parallel()
		s := stripState{replace: replaceBefore, replaceStart: 7, depth: 1, blockStart: 3}
		err := s.finish()
		require.ErrorIs(t, err, ErrUnbalanced)
		assert.Contains(t, err.Error(), "7 行目の replace-begin が閉じていません")
		assert.NotContains(t, err.Error(), "3 行目")
	})
}
