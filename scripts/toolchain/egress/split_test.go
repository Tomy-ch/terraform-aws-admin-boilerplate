package main

import (
	"testing"

	"scripts/lib/egressdecl"
	"scripts/lib/workflow"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_ssot_checkRootEndpoints(t *testing.T) {
	t.Parallel()

	const rootOne = "[root.r]\njobs = [\"a.yaml:one\"]\n"

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宛先がジョブの許可リストにあれば、使った type と呼んだ宛先を書き足す", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, rootOne+"[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			repo := endpointRepo(t, "resource \"aws_kms_key\" \"k\" {}\n")
			used, called := map[string]bool{}, map[string]bool{}
			require.NoError(t, s.checkRootEndpoints(repo, "r", terraformRuns(s), used, called))
			assert.Equal(t, map[string]bool{"aws_kms_": true}, used)
			assert.Equal(t, map[string]bool{"aws_kms_ kms.test": true}, called)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("root がジョブを持たなければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[root.r]\njobs = []\n")
			err := s.checkRootEndpoints(t.TempDir(), "r", nil, map[string]bool{}, map[string]bool{})
			require.ErrorIs(t, err, errRootNoJobs)
		})

		t.Run("どのジョブもその root で Terraform を実行しなければ弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, rootOne)
			err := s.checkRootEndpoints(t.TempDir(), "r", map[string]egressdecl.RootRuns{}, map[string]bool{}, map[string]bool{})
			require.ErrorIs(t, err, errRootNoTerraform)
		})

		t.Run("型が呼ぶ宛先がジョブの許可リストに無ければ、root と type を添えて弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, rootOne+"[type.aws_x_]\nhosts = [\"x.test\"]\n")
			repo := endpointRepo(t, "resource \"aws_x_y\" \"k\" {}\n")
			err := s.checkRootEndpoints(repo, "r", terraformRuns(s), map[string]bool{}, map[string]bool{})
			require.ErrorIs(t, err, errEndpointMissing)
			assert.Contains(t, err.Error(), "root r: aws_x_")
		})
	})
}

func Test_ssot_requireHostsPlaced(t *testing.T) {
	t.Parallel()

	s := endpointSSOT(t, "[root.r]\njobs = [\"a.yaml:one\"]\n[type.aws_kms_]\nhosts = [\"kms.test\", \"s3.test\"]\n")

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("使う type の宛先がすべて呼ばれていれば成功する", func(t *testing.T) {
			t.Parallel()
			called := map[string]bool{"aws_kms_ kms.test": true, "aws_kms_ s3.test": true}
			assert.NoError(t, s.requireHostsPlaced(map[string]bool{"aws_kms_": true}, called))
		})

		t.Run("どの root も使わない type の宛先は見ない", func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, s.requireHostsPlaced(map[string]bool{}, map[string]bool{}))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("使う type の宛先のどれかが呼ばれていなければ弾く", func(t *testing.T) {
			t.Parallel()
			err := s.requireHostsPlaced(map[string]bool{"aws_kms_": true}, map[string]bool{"aws_kms_ kms.test": true})
			require.ErrorIs(t, err, errHostUnplaced)
			assert.Contains(t, err.Error(), "aws_kms_: s3.test")
		})
	})
}

func Test_ssot_requireTypesUsed(t *testing.T) {
	t.Parallel()

	s := endpointSSOT(t, "[type.aws_kms_]\nhosts = [\"kms.test\"]\n[type.aws_s3_]\nhosts = [\"s3.test\"]\n")

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("すべての type が使われていれば成功する", func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, s.requireTypesUsed(map[string]bool{"aws_kms_": true, "aws_s3_": true}))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("使われない type を並べて弾く", func(t *testing.T) {
			t.Parallel()
			err := s.requireTypesUsed(map[string]bool{})
			require.ErrorIs(t, err, errTypeOrphan)
			assert.Contains(t, err.Error(), "aws_kms_, aws_s3_")
		})
	})
}

func Test_ifContinuation(t *testing.T) {
	t.Parallel()

	t.Run("深く字下げした続きの行を空行を挟んで集め、番号を書き足す", func(t *testing.T) {
		t.Parallel()
		covered := map[int]bool{}
		lines := []workflow.Line{
			{Number: 3, Text: "          a &&"},
			{Number: 4, Text: ""},
			{Number: 5, Text: "          b"},
			{Number: 6, Text: "        run: y"},
		}
		assert.Equal(t, []string{"a &&", "b"}, ifContinuation(lines, covered))
		assert.Equal(t, map[int]bool{3: true, 4: true, 5: true}, covered)
	})

	t.Run("続きの行が無ければ何も返さない", func(t *testing.T) {
		t.Parallel()
		covered := map[int]bool{}
		assert.Empty(t, ifContinuation([]workflow.Line{{Number: 3, Text: "        run: y"}}, covered))
		assert.Empty(t, covered)
	})
}

func Test_unwrapExpr(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ in, want string }{
		"${{ }} を外して前後の空白を除く": {"${{ always() }}", "always()"},
		"閉じていない ${{ は外さない":    {"${{ always()", "${{ always()"},
		"${{ で始まらない式はそのまま返す":  {"always() }}", "always() }}"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, unwrapExpr(c.in))
		})
	}
}

func Test_quoteEnd(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		expr   string
		open   int
		want   int
		closed bool
	}{
		"閉じる引用符の位置を返す":        {"x 'ab' y", 2, 5, true},
		"'' は引用符そのものとして読み飛ばす": {"'it''s'", 0, 6, true},
		"閉じていなければ偽":           {"'ab", 0, 0, false},
		"末尾の '' だけでは閉じない":     {"'a''", 0, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, closed := quoteEnd(c.expr, c.open)
			assert.Equal(t, c.closed, closed)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_withBlockEnd(t *testing.T) {
	t.Parallel()

	ls := stepOf(nameLine, usesLine, "        with:", "          a: 1", "          b: 2", "", "          c: 3").Lines
	t.Run("キーの字下げを持つ行が続く終わりを返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 5, withBlockEnd(ls, 3))
	})
	t.Run("本文が無ければ始まりの位置を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 5, withBlockEnd(ls, 5))
	})
}

func Test_firstTrailing(t *testing.T) {
	t.Parallel()

	blankAndComment := stepOf("", "        # c").Lines
	t.Run("last の step は空行とコメントを許す", func(t *testing.T) {
		t.Parallel()
		_, bad := firstTrailing(blankAndComment, true)
		assert.False(t, bad)
	})
	t.Run("last の step でも、それ以外の行は最初のものを返す", func(t *testing.T) {
		t.Parallel()
		l, bad := firstTrailing(stepOf("", "        env: x", "        run: y").Lines, true)
		require.True(t, bad)
		assert.Equal(t, workflow.Line{Number: 2, Text: "        env: x"}, l)
	})
	t.Run("last でない step は空行も許さない", func(t *testing.T) {
		t.Parallel()
		l, bad := firstTrailing(blankAndComment, false)
		require.True(t, bad)
		assert.Equal(t, 1, l.Number)
	})
	t.Run("後ろに行が無ければ偽", func(t *testing.T) {
		t.Parallel()
		_, bad := firstTrailing(nil, false)
		assert.False(t, bad)
	})
}
