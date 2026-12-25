package main

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_decisionSection(t *testing.T) {
	t.Parallel()

	t.Run("Decision の見出しの行と、次の節の見出しの行を返す", func(t *testing.T) {
		t.Parallel()

		start, end := decisionSection([]string{"## Context", "x", "## Decision", "y", "### 小見出し", "## 検証方法", "## 後"})
		assert.Equal(t, 2, start)
		assert.Equal(t, 5, end)
	})

	t.Run("次の節が無ければ、終わりは行の数", func(t *testing.T) {
		t.Parallel()

		start, end := decisionSection([]string{"## Decision", "y"})
		assert.Equal(t, 0, start)
		assert.Equal(t, 2, end)
	})

	t.Run("Decision の節が無ければ、始まりは -1", func(t *testing.T) {
		t.Parallel()

		start, end := decisionSection([]string{"## Context", "## 検証方法"})
		assert.Equal(t, -1, start)
		assert.Equal(t, 2, end)
	})
}

func Test_scanMarkers(t *testing.T) {
	t.Parallel()

	lines := []string{
		"## Decision",
		"  <!-- BEGIN_WILDCARD_EXCEPTION_COMBOS -->",
		"  <!-- END_WILDCARD_EXCEPTION_COMBOS -->",
		"<!-- BEGIN_WILDCARD_S3_OBJECT_COMBOS -->",
		"<!-- END_WILDCARD_S3_OBJECT_COMBOS -->",
	}

	t.Run("節の中で対になった区間の位置と字下げを返す", func(t *testing.T) {
		t.Parallel()

		got, err := scanMarkers(lines, 0, len(lines))
		require.NoError(t, err)
		assert.Equal(t, map[string]region{
			exceptionRegion: {begin: 1, end: 2, indent: "  "},
			s3ObjectRegion:  {begin: 3, end: 4, indent: ""},
		}, got)
	})

	t.Run("印が無ければ空の対応を返す", func(t *testing.T) {
		t.Parallel()

		got, err := scanMarkers([]string{"## Decision", "本文"}, 0, 2)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	cases := map[string]struct {
		lines      []string
		start, end int
	}{
		"知らない名前の印":      {[]string{"<!-- BEGIN_WILDCARD_OTHER -->"}, 0, 1},
		"節の前の印":         {lines, 2, len(lines)},
		"節の後の印":         {lines, 0, 4},
		"END の無い BEGIN": {lines[:2], 0, 2},
		"BEGIN の無い END": {lines[2:3], 0, 1},
	}

	for name, tc := range cases {
		t.Run(name+"なら、区間の誤り", func(t *testing.T) {
			t.Parallel()

			_, err := scanMarkers(tc.lines, tc.start, tc.end)
			require.ErrorIs(t, err, errRegion)
		})
	}
}

func Test_applyMarker(t *testing.T) {
	t.Parallel()

	begin := []string{"", "  ", "BEGIN", exceptionRegion}
	end := []string{"", "  ", "END", exceptionRegion}

	t.Run("BEGIN は区間を開いてその名前を返し、対応する END は閉じて空を返す", func(t *testing.T) {
		t.Parallel()

		found := map[string]region{}
		open, err := applyMarker(found, "", 3, begin)
		require.NoError(t, err)
		assert.Equal(t, exceptionRegion, open)
		assert.Equal(t, region{begin: 3, end: -1, indent: "  "}, found[exceptionRegion])

		open, err = applyMarker(found, open, 7, end)
		require.NoError(t, err)
		assert.Empty(t, open)
		assert.Equal(t, region{begin: 3, end: 7, indent: "  "}, found[exceptionRegion])
	})

	cases := map[string]struct {
		found map[string]region
		open  string
		m     []string
	}{
		"別の区間が開いている間の BEGIN": {map[string]region{}, s3ObjectRegion, begin},
		"閉じた区間の2つ目の BEGIN":   {map[string]region{exceptionRegion: {begin: 0, end: 1}}, "", begin},
		"開いていない区間の END":      {map[string]region{}, "", end},
		"閉じた区間の2つ目の END":     {map[string]region{exceptionRegion: {begin: 0, end: 1}}, exceptionRegion, end},
	}

	for name, tc := range cases {
		t.Run(name+"なら、区間の誤り", func(t *testing.T) {
			t.Parallel()

			_, err := applyMarker(tc.found, tc.open, 5, tc.m)
			require.ErrorIs(t, err, errRegion)
		})
	}
}

func Test_checkWithoutRow(t *testing.T) {
	t.Parallel()

	d := soundDeclValue(t)

	t.Run("組を持たない行の ID なら、その行として照らす", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkWithoutRow("S2", []string{"S2", "`MoveMemberAccounts` を借りる", "用途", "組は G2 の組"}, d))
	})

	t.Run("組を持たない行の照らしの誤りを返す", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, checkWithoutRow("S2", []string{"S2", "`ReadKeys`", "用途", "組は G2 の組"}, d), errEvidence)
	})

	t.Run("どちらの宣言にも無い ID なら、根拠の対応の誤り", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, checkWithoutRow("Z9", []string{"Z9", "`X`", "用途", "組"}, d), errEvidence)
	})
}

func Test_markNamedSids(t *testing.T) {
	t.Parallel()

	cs := []combo{{Sid: "ReadKeys"}, {Sid: "ReadEastKeys"}}

	t.Run("組にある Sid を記し、小文字だけの語は Sid と読まない", func(t *testing.T) {
		t.Parallel()

		seen := map[string]bool{"ReadEastKeys": true}
		require.NoError(t, markNamedSids("R1", "`ReadKeys`。`aws` に限る", cs, seen))
		assert.Equal(t, map[string]bool{"ReadKeys": true, "ReadEastKeys": true}, seen)
	})

	t.Run("組に無い Sid なら、根拠の対応の誤り", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, markNamedSids("R1", "`ReadKeys` `Other`", cs, map[string]bool{}), errEvidence)
	})
}

func Test_checkExceptionCoverage(t *testing.T) {
	t.Parallel()

	d := soundDeclValue(t)
	named := func() map[string]map[string]bool {
		return map[string]map[string]bool{
			"R1": {"ReadKeys": true, "ReadEastKeys": true},
			"G2": {"MoveMemberAccounts": true},
		}
	}
	without := func() map[string]bool { return map[string]bool{"S2": true, "S3": true} }

	t.Run("宣言の ID と Sid と組を持たない行がすべて表に在れば通る", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkExceptionCoverage(d, named(), without()))
	})

	cases := map[string]func(map[string]map[string]bool, map[string]bool){
		"組を持つ行の ID が表に無い":   func(n map[string]map[string]bool, _ map[string]bool) { delete(n, "G2") },
		"組の Sid を表が名指さない":   func(n map[string]map[string]bool, _ map[string]bool) { delete(n["R1"], "ReadEastKeys") },
		"組を持たない行の ID が表に無い": func(_ map[string]map[string]bool, w map[string]bool) { delete(w, "S3") },
	}

	for name, mutate := range cases {
		t.Run(name+"なら、根拠の対応の誤り", func(t *testing.T) {
			t.Parallel()

			n, w := named(), without()
			mutate(n, w)
			require.ErrorIs(t, checkExceptionCoverage(d, n, w), errEvidence)
		})
	}
}

func Test_s3RowPairs(t *testing.T) {
	t.Parallel()

	t.Run("1つの Sid と、各 address の対を address の並びの順で返す", func(t *testing.T) {
		t.Parallel()

		got, err := s3RowPairs("`WritePlanOutput`（`aws_iam_policy.b[\"x\"]`・`aws_iam_role_policy.a`）")
		require.NoError(t, err)
		assert.Equal(t, []s3Pair{
			{address: `aws_iam_policy.b["x"]`, sid: "WritePlanOutput"},
			{address: "aws_iam_role_policy.a", sid: "WritePlanOutput"},
		}, got)
	})

	for name, cell := range map[string]string{
		"Sid が無い":     "`aws_iam_role_policy.a`",
		"Sid が2つある":   "`WritePlanOutput` `WriteOther` `aws_iam_role_policy.a`",
		"address が無い": "`WritePlanOutput`（plan の role）",
	} {
		t.Run(name+"なら、根拠の対応の誤り", func(t *testing.T) {
			t.Parallel()

			_, err := s3RowPairs(cell)
			require.ErrorIs(t, err, errEvidence)
		})
	}
}

func Test_checkS3Coverage(t *testing.T) {
	t.Parallel()

	d := soundDeclValue(t)
	pair := s3Pair{address: d.S3ObjectStatements[0].Address, sid: d.S3ObjectStatements[0].Sid}

	t.Run("表の対と宣言の組がちょうど1件ずつ対応すれば通る", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkS3Coverage([]s3Pair{pair}, d))
	})

	twice := d
	twice.S3ObjectStatements = append(slices.Clone(d.S3ObjectStatements), d.S3ObjectStatements[0])

	cases := map[string]struct {
		order []s3Pair
		d     decl
	}{
		"表の対が宣言に無い":     {[]s3Pair{pair, {address: "aws_iam_policy.x", sid: pair.sid}}, d},
		"宣言の組が表に無い":     {nil, d},
		"宣言に同じ対の組が2つある": {[]s3Pair{pair}, twice},
	}

	for name, tc := range cases {
		t.Run(name+"なら、根拠の対応の誤り", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, checkS3Coverage(tc.order, tc.d), errEvidence)
		})
	}
}

func Test_validateStatementRow(t *testing.T) {
	t.Parallel()

	d := soundDeclValue(t)

	t.Run("宣言の root と basis だけを名指す行は通る", func(t *testing.T) {
		t.Parallel()

		for _, s := range d.Statements {
			require.NoError(t, validateStatementRow(s, d))
		}
	})

	cases := map[string]func(*row){
		"roots が空":            func(s *row) { s.Roots = nil },
		"root が宣言の roots に無い": func(s *row) { s.Roots = []string{"env-c-identity"} },
		"basis が登録の無い ID":     func(s *row) { s.Basis = "R9" },
		"basis が進行中でない群":      func(s *row) { s.Basis = "直す途中（群99）" },
	}

	for name, mutate := range cases {
		t.Run(name+"なら、宣言の形の誤り", func(t *testing.T) {
			t.Parallel()

			s := d.Statements[0]
			mutate(&s)
			require.ErrorIs(t, validateStatementRow(s, d), errShape)
		})
	}
}

func Test_hasOIDCPolicyDocument(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		typ, address string
		actions      []string
		want         bool
	}{
		"github-oidc の policy の作成":        {"aws_iam_policy", policyPrefix + "aws_iam_policy.a", []string{"create"}, true},
		"github-oidc の inline policy の更新": {"aws_iam_role_policy", policyPrefix + "aws_iam_role_policy.a", []string{"update"}, true},
		"消して作り直す変更":                       {"aws_iam_policy", policyPrefix + "aws_iam_policy.a", []string{"delete", "create"}, true},
		"github-oidc の外の policy":          {"aws_iam_policy", "module.other.aws_iam_policy.a", nil, false},
		"policy でない資源":                    {"aws_iam_role", policyPrefix + "aws_iam_role.a", nil, false},
		"消す変更":                            {"aws_iam_policy", policyPrefix + "aws_iam_policy.a", []string{"delete"}, false},
		"管理から外す変更":                        {"aws_iam_policy", policyPrefix + "aws_iam_policy.a", []string{"forget"}, false},
	}

	for name, tc := range cases {
		t.Run(name+"の判定を返す", func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, hasOIDCPolicyDocument(tc.typ, tc.address, tc.actions))
		})
	}
}

func Test_policyStatements(t *testing.T) {
	t.Parallel()

	t.Run("文の配列も1つの object の文も、文の並びで返す", func(t *testing.T) {
		t.Parallel()

		got, err := policyStatements("p.json", "a", map[string]any{"policy": `{"Statement": {"Sid": "Only", "Effect": "Allow"}}`})
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "Only", got[0].Sid)

		got, err = policyStatements("p.json", "a", map[string]any{"policy": `{"Statement": [{"Sid": "A"}, {"Sid": "B"}]}`})
		require.NoError(t, err)
		assert.Equal(t, []string{"A", "B"}, []string{got[0].Sid, got[1].Sid})
	})

	for name, after := range map[string]map[string]any{
		"after が無い":         nil,
		"policy が文字列でない":    {"policy": 1},
		"policy が JSON でない": {"policy": "{"},
		"Statement が無い":     {"policy": `{}`},
		"Statement が空の配列":   {"policy": `{"Statement": []}`},
		"Statement が文でない":   {"policy": `{"Statement": 1}`},
	} {
		t.Run(name+"なら、入力の誤り", func(t *testing.T) {
			t.Parallel()

			_, err := policyStatements("p.json", "a", after)
			require.ErrorIs(t, err, errInput)
		})
	}
}
