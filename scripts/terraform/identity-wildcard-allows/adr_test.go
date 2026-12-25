package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_findRegions(t *testing.T) {
	t.Parallel()

	const (
		exBegin = "    <!-- BEGIN_WILDCARD_EXCEPTION_COMBOS -->"
		exEnd   = "    <!-- END_WILDCARD_EXCEPTION_COMBOS -->"
		s3Begin = "    <!-- BEGIN_WILDCARD_S3_OBJECT_COMBOS -->"
		s3End   = "    <!-- END_WILDCARD_S3_OBJECT_COMBOS -->"
	)

	type regionCase struct {
		mutate func(string) string
		want   string
	}

	cases := map[string]regionCase{
		"例外の区間の BEGIN が無い":               {func(s string) string { return strings.Replace(s, exBegin+"\n", "", 1) }, "END に対応する BEGIN がありません"},
		"例外の区間の END が無く、次の区間の BEGIN が来る": {func(s string) string { return strings.Replace(s, exEnd+"\n", "", 1) }, "BEGIN が入れ子か2つ目です"},
		"最後の区間の END が無い":                 {func(s string) string { return strings.Replace(s, s3End+"\n", "", 1) }, "区間 WILDCARD_S3_OBJECT_COMBOS に END がありません"},
		"S3 object の区間が無い": {func(s string) string {
			return strings.Replace(strings.Replace(s, s3Begin+"\n", "", 1), s3End+"\n", "", 1)
		}, "区間 WILDCARD_S3_OBJECT_COMBOS がありません"},
		"区間が2対ある": {func(s string) string {
			return strings.Replace(s, "## 検証方法", exBegin+"\n"+exEnd+"\n\n## 検証方法", 1)
		}, "BEGIN が入れ子か2つ目です"},
		"END が BEGIN より前にある": {func(s string) string {
			return strings.Replace(strings.Replace(strings.Replace(s, exBegin, "@@", 1), exEnd, exBegin, 1), "@@", exEnd, 1)
		}, "END に対応する BEGIN がありません"},
		"区間が入れ子になる": {func(s string) string { return strings.Replace(s, exEnd+"\n", s3Begin+"\n"+exEnd+"\n", 1) }, "BEGIN が入れ子か2つ目です"},
		"知らない名前の区間がある": {func(s string) string {
			return strings.Replace(s, "前置き。", "前置き。\n<!-- BEGIN_WILDCARD_OTHER -->", 1)
		}, "知らない区間 WILDCARD_OTHER"},
		"区間が Decision の節の外にある": {func(s string) string { return strings.Replace(s, "## Decision\n", "", 1) + "\n## Decision\n" }, "の節の外にあります"},
		"END を候補の段落と表の後ろへ動かす": {func(s string) string {
			s = strings.Replace(s, exEnd+"\n", "", 1)

			return strings.Replace(s, "| 読み取り |\n", "| 読み取り |\n"+exEnd+"\n", 1)
		}, "生成した形でない行があります"},
		"区間の中に表が2つある": {func(s string) string { return strings.Replace(s, exEnd, "\n    | 2つ目 |\n"+exEnd, 1) }, "生成した形でない行があります"},
		"生成した表に手書きの行が直に続く": {func(s string) string {
			return strings.Replace(s, "| none |\n\n"+exEnd, "| none |\n    | R1 | 手書きの補足 |\n\n"+exEnd, 1)
		}, "生成した形でない行があります"},
		"区間の中身が見出しで始まらない": {func(s string) string {
			return strings.Replace(s, exBegin+"\n", exBegin+"\n    | 行 | 文 |\n", 1)
		}, "生成した表の見出しで始まりません"},
	}

	for name, tc := range cases {
		t.Run(name+"なら、区間の誤りで落とし、apply もファイルを書かない", func(t *testing.T) {
			t.Parallel()

			_, err := findRegions(strings.Split(tc.mutate(soundADR), "\n"))
			require.ErrorIs(t, err, errRegion)
			assert.Contains(t, err.Error(), tc.want)

			adr := tc.mutate(soundADR)

			require.NotEqual(t, soundADR, adr)

			root := writeRepo(t, soundDecl, adr)
			require.ErrorIs(t, sync(root, true, &bytes.Buffer{}), errRegion)
			require.ErrorIs(t, sync(root, false, &bytes.Buffer{}), errRegion)
			assert.Equal(t, adr, readADR(t, root))
		})
	}
}

// rowsBefore は、ADR の区間 name の直前の根拠の表を読む。
func rowsBefore(t *testing.T, adr, name string) [][]string {
	t.Helper()

	lines := strings.Split(adr, "\n")
	regions, err := findRegions(lines)
	require.NoError(t, err)

	rows, err := evidenceTable(lines, regions[name].begin, name)
	require.NoError(t, err)

	return rows
}

func soundDeclValue(t *testing.T) decl {
	t.Helper()

	d, err := loadDecl(writeRepo(t, soundDecl, soundADR))
	require.NoError(t, err)

	return d
}

func Test_evidenceTable(t *testing.T) {
	t.Parallel()

	t.Run("区間の直前の表の本文の行だけを、空行を挟んでもセルに分けて返す。候補の表は読まない", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, [][]string{
			{"R1", "`ReadKeys` と `ReadEastKeys`", "鍵を読む", "key"},
			{"G2", "`MoveMemberAccounts`", "アカウントを動かす", "account"},
			{"S2", "`MoveMemberAccounts` の target", "target を動かす", "target。組は G2 の組"},
			{"S3", "`UpdateType`", "型を更新する", "type。`cloudformation:UpdateStackSet`、`arn:aws:cloudformation:*::type/x`、条件なし"},
		}, rowsBefore(t, soundADR, exceptionRegion))
		assert.Equal(t, [][]string{{"`WritePlanOutput`（plan の role、`aws_iam_role_policy.this[\"plan\"]`）", "PR ごとに分ける", "`apply/`"}}, rowsBefore(t, soundADR, s3ObjectRegion))
	})

	for name, table := range map[string]string{
		"表が無い": "    表の代わりの段落。\n",
		"区切りの行が Markdown の区切りでない": strings.Replace(exceptionTable, "| --- | --- | --- | --- |", "| 壊れた | 区切り | の | 行 |", 1),
		"本文の行の列の数が見出しと違う":         strings.Replace(exceptionTable, "| 鍵を読む |", "| 鍵を読む | 余分 |", 1),
		"区切りの列の数が見出しと違う":          strings.Replace(exceptionTable, "| --- | --- | --- | --- |", "| --- | --- | --- |", 1),
		"見出しと区切りだけの表":             "    | 行 | 文 | 用途 |\n    | --- | --- | --- |\n",
	} {
		t.Run(name+"なら、根拠の対応の誤り", func(t *testing.T) {
			t.Parallel()

			lines := strings.Split(adrWith(table, generatedExceptions, generatedS3), "\n")
			regions, err := findRegions(lines)
			require.NoError(t, err)

			_, err = evidenceTable(lines, regions[exceptionRegion].begin, exceptionRegion)
			require.ErrorIs(t, err, errEvidence)
		})
	}
}

func Test_splitCells(t *testing.T) {
	t.Parallel()

	t.Run("両端の縦線を外してセルに分け、エスケープした縦線は境界にしない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a", "b \\| c", "d"}, splitCells("    | a | b \\| c | d |"))
	})
}

func Test_generatedShape(t *testing.T) {
	t.Parallel()

	t.Run("空の区間と、生成した表だけの区間は通る", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, generatedShape(exceptionRegion, []string{"", "  "}))
		require.NoError(t, generatedShape(exceptionRegion, strings.Split(generatedExceptions, "\n")))
		require.NoError(t, generatedShape(s3ObjectRegion, strings.Split(generatedS3, "\n")))
	})

	t.Run("複数の Action と、{ } * : を含む複数の Resource を書いた生成の行は、両区間で通る", func(t *testing.T) {
		t.Parallel()

		c := combo{
			Address:   `aws_iam_policy.boundary["plan"]`,
			Sid:       "ReadMany",
			Actions:   []string{"kms:DescribeKey", "kms:ListAliases"},
			Resources: []string{"arn:{partition}:kms:{region}:{account_id}:key/*", "arn:aws:kms:us-east-1:{account_id}:alias/*"},
		}
		d := decl{ExceptionRows: map[string][]combo{"R1": {c}}, S3ObjectStatements: []combo{c}}

		ex := renderExceptions([]string{"R1"}, d)
		s3 := renderS3([]s3Pair{{address: c.Address, sid: c.Sid}}, d)
		cells := "`kms:DescribeKey`, `kms:ListAliases` | `arn:{partition}:kms:{region}:{account_id}:key/*`, `arn:aws:kms:us-east-1:{account_id}:alias/*` | none |"

		require.Len(t, ex, 3)
		require.Len(t, s3, 3)
		assert.True(t, strings.HasSuffix(ex[2], cells))
		assert.True(t, strings.HasSuffix(s3[2], cells))
		require.NoError(t, generatedShape(exceptionRegion, ex))
		require.NoError(t, generatedShape(s3ObjectRegion, s3))
	})

	for name, tc := range map[string]struct {
		region string
		body   string
	}{
		"S3 object の区間に例外の表":                 {s3ObjectRegion, generatedExceptions},
		"見出しだけで区切りが無い":                       {exceptionRegion, "| Row | Policy (address from github-oidc) | Sid | Action | Resource | Condition |"},
		"見出しの字面だけが違う":                        {exceptionRegion, strings.Replace(generatedExceptions, "| Condition |", "| Condition column |", 1)},
		"本文の行の条件が none でない":                  {exceptionRegion, strings.Replace(generatedExceptions, "| none |", "| yes |", 1)},
		"本文の行の ID が例外の ID の形でない":             {exceptionRegion, strings.Replace(generatedExceptions, "| R1 |", "| R1 候補 |", 1)},
		"例外の本文の行の並びを旧い・でつなぐ":                 {exceptionRegion, strings.Replace(generatedExceptions, "`kms:DescribeKey` |", "`kms:DescribeKey`・`kms:ListAliases` |", 1)},
		"S3 object の本文の行の並びを旧い・でつなぐ":         {s3ObjectRegion, strings.Replace(generatedS3, "`s3:PutObject` |", "`s3:PutObject`・`s3:GetObject` |", 1)},
		"本文の行の Resource がバッククォートの語でない":       {exceptionRegion, strings.Replace(generatedExceptions, "`arn:aws:kms:us-east-1:{account_id}:key/*`", "arn:aws:kms:us-east-1:{account_id}:key/*", 1)},
		"例外の本文の行の Resource を旧い・でつなぐ":         {exceptionRegion, strings.Replace(generatedExceptions, "`arn:aws:kms:us-east-1:{account_id}:key/*` |", "`arn:aws:kms:us-east-1:{account_id}:key/*`・`arn:aws:kms:us-east-1:{account_id}:alias/*` |", 1)},
		"S3 object の本文の行の Resource を旧い・でつなぐ": {s3ObjectRegion, strings.Replace(generatedS3, "`arn:{partition}:s3:::{env}-tfplan/pr/*` |", "`arn:{partition}:s3:::{env}-tfplan/pr/*`・`arn:{partition}:s3:::{env}-tfplan/branch/*` |", 1)},
	} {
		t.Run(name+"なら、区間の誤り", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, generatedShape(tc.region, strings.Split(tc.body, "\n")), errRegion)
		})
	}
}

func Test_sidsOf(t *testing.T) {
	t.Parallel()

	t.Run("組の Sid を並びの順に返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"ReadKeys", "ReadEastKeys"}, sidsOf(soundDeclValue(t).ExceptionRows["R1"]))
	})
}

func Test_exceptionOrder(t *testing.T) {
	t.Parallel()

	d := soundDeclValue(t)
	r1 := []string{"R1", "`ReadKeys` `ReadEastKeys`"}
	g2 := []string{"G2", "`MoveMemberAccounts`"}
	s2 := []string{"S2", "`MoveMemberAccounts` を借りる", "用途", "target。組は G2 の組"}
	s3 := []string{"S3", "`UpdateType` は組の表に無い", "用途", "type。`cloudformation:UpdateStackSet`、`arn:aws:cloudformation:*::type/x`"}

	t.Run("表に現れた ID の順を返し、同じ ID の行が複数あっても全体で Sid を名指せば通る。小文字だけの語は Sid と読まない", func(t *testing.T) {
		t.Parallel()

		order, err := exceptionOrder([][]string{
			{"G2", "`MoveMemberAccounts`"},
			s3,
			{"R1", "`ReadKeys`。`aws` の partition に限る"},
			s2,
			{"R1", "`ReadEastKeys`。`<project>-x` は Sid でない"},
		}, d)
		require.NoError(t, err)
		assert.Equal(t, []string{"G2", "R1"}, order)
	})

	cases := map[string][][]string{
		"表の ID が宣言に無い":                 {r1, g2, s2, s3, {"G3", "`MoveMemberAccounts`"}},
		"宣言の ID が表に無い":                 {r1, s2, s3},
		"表の行が名指す Sid が、その ID の組に無い":    {r1, {"G2", "`MoveMemberAccounts` `ReadKeys`"}, s2, s3},
		"宣言の組の Sid を、その ID のどの行も名指さない": {{"R1", "`ReadKeys`"}, g2, s2, s3},
		"行の列が足りない":                     {{"R1"}},
		"組を借りる行が表に無い":                  {r1, g2, s3},
		"組を第4列に書く行が表に無い":               {r1, g2, s2},
		"組を借りる行の Sid が借りる先の組に無い":       {r1, g2, {"S2", "`ReadKeys`", "用途", "組は G2 の組"}, s3},
		"組を借りる行の第4列が別の借りる先を名指す":        {r1, g2, {"S2", "`MoveMemberAccounts`", "用途", "組は R1 の組"}, s3},
		"組を第4列に書く行の第4列が空":              {r1, g2, s2, {"S3", "`UpdateType`", "用途", ""}},
		"英大文字を含む小文字で始まる Sid を名指す":      {{"R1", "`ReadKeys` `ReadEastKeys` `otherSid`"}, g2, s2, s3},
	}

	for name, rows := range cases {
		t.Run(name+"なら、根拠の対応の誤り", func(t *testing.T) {
			t.Parallel()

			_, err := exceptionOrder(rows, d)
			require.ErrorIs(t, err, errEvidence)
		})
	}
}

func Test_s3Order(t *testing.T) {
	t.Parallel()

	d := soundDeclValue(t)

	multi := d
	multi.S3ObjectStatements = slices.Clone(d.S3ObjectStatements)
	for _, a := range []string{`aws_iam_policy.boundary["plan"]`, `module.child["a].b"].aws_iam_policy.boundary["plan-2"]`} {
		c := d.S3ObjectStatements[0]
		c.Address = a
		multi.S3ObjectStatements = append(multi.S3ObjectStatements, c)
	}

	t.Run("表の1列目の Sid と address の対を、表の順と address の並びの順で返す", func(t *testing.T) {
		t.Parallel()

		order, err := s3Order([][]string{
			{"`WritePlanOutput`（`module.child[\"a].b\"].aws_iam_policy.boundary[\"plan-2\"]`・`aws_iam_policy.boundary[\"plan\"]`。`log_archive_account_id` は address でない）", "上限"},
			{"`WritePlanOutput`（`aws_iam_role_policy.this[\"plan\"]`）", "理由"},
		}, multi)
		require.NoError(t, err)
		assert.Equal(t, []s3Pair{
			{address: `module.child["a].b"].aws_iam_policy.boundary["plan-2"]`, sid: "WritePlanOutput"},
			{address: `aws_iam_policy.boundary["plan"]`, sid: "WritePlanOutput"},
			{address: `aws_iam_role_policy.this["plan"]`, sid: "WritePlanOutput"},
		}, order)
	})

	twice := d
	twice.S3ObjectStatements = append(slices.Clone(d.S3ObjectStatements), d.S3ObjectStatements[0])

	plan := "`aws_iam_role_policy.this[\"plan\"]`"
	cases := map[string]struct {
		rows [][]string
		d    decl
	}{
		"1列目に Sid が無い":              {[][]string{{plan, "理由"}}, d},
		"1列目に Sid が2つある":            {[][]string{{"`WritePlanOutput` と `WriteOther` " + plan, "理由"}}, d},
		"1列目に address が無い":          {[][]string{{"`WritePlanOutput` " + plan}, {"`WritePlanOutput`（plan の role）", plan}}, d},
		"1列目で同じ address を2回名指す":     {[][]string{{"`WritePlanOutput` " + plan + "・" + plan}}, d},
		"同じ address と Sid の対が2回ある":  {[][]string{{"`WritePlanOutput` " + plan}, {"`WritePlanOutput` " + plan}}, d},
		"表の対が宣言に無い":                 {[][]string{{"`WritePlanOutput` " + plan}, {"`WritePlanOutput` `aws_iam_policy.boundary[\"plan\"]`"}}, d},
		"表の Sid が宣言のその address に無い": {[][]string{{"`WritePlanOutput` " + plan}, {"`WriteOther` " + plan}}, d},
		"宣言の対が表に無い":                 {[][]string{}, d},
		"宣言のある address の対だけが表に無い":   {[][]string{{"`WritePlanOutput` " + plan}}, multi},
		"宣言に同じ対の組が2つある":             {[][]string{{"`WritePlanOutput` " + plan}}, twice},
	}

	for name, tc := range cases {
		t.Run(name+"なら、根拠の対応の誤り", func(t *testing.T) {
			t.Parallel()

			_, err := s3Order(tc.rows, tc.d)
			require.ErrorIs(t, err, errEvidence)
		})
	}
}

func Test_comboCells(t *testing.T) {
	t.Parallel()

	t.Run("並びの各語をバッククォートで囲んでカンマでつなぎ、条件を none と書く", func(t *testing.T) {
		t.Parallel()

		c := combo{Address: "a.b", Sid: "S", Actions: []string{"x:A", "x:B"}, Resources: []string{"r1", "r2"}}
		assert.Equal(t, "`a.b` | `S` | `x:A`, `x:B` | `r1`, `r2` | none |", comboCells(c))
	})
}

func Test_renderExceptions(t *testing.T) {
	t.Parallel()

	t.Run("与えた ID の順に、ID ごとの組を宣言の順で1行ずつ書く", func(t *testing.T) {
		t.Parallel()

		got := renderExceptions([]string{"G2", "R1"}, soundDeclValue(t))
		require.Len(t, got, 5)
		assert.True(t, strings.HasPrefix(got[2], "| G2 | `aws_iam_policy.governance_5[0]` | `MoveMemberAccounts`"))
		assert.True(t, strings.HasPrefix(got[3], "| R1 | `aws_iam_role_policy.this[\"cleanup\"]` | `ReadKeys`"))
		assert.True(t, strings.HasPrefix(got[4], "| R1 | `aws_iam_role_policy.this[\"cleanup\"]` | `ReadEastKeys`"))
	})
}

func Test_renderS3(t *testing.T) {
	t.Parallel()

	t.Run("与えた対の順に1行ずつ書き、ID の列を持たない", func(t *testing.T) {
		t.Parallel()

		d := soundDeclValue(t)
		boundary := d.S3ObjectStatements[0]
		boundary.Address = `aws_iam_policy.boundary["plan"]`
		boundary.Resources = []string{"arn:{partition}:s3:::{env}-tfplan/branch/*"}
		other := boundary
		other.Sid = "WriteOther"
		other.Resources = []string{"arn:{partition}:s3:::{env}-tfplan/other/*"}
		d.S3ObjectStatements = append(d.S3ObjectStatements, other, boundary)

		got := renderS3([]s3Pair{
			{address: `aws_iam_policy.boundary["plan"]`, sid: "WritePlanOutput"},
			{address: `aws_iam_role_policy.this["plan"]`, sid: "WritePlanOutput"},
		}, d)
		assert.Equal(t, []string{
			"| Policy (address from github-oidc) | Sid | Action | Resource | Condition |",
			"| --- | --- | --- | --- | --- |",
			"| `aws_iam_policy.boundary[\"plan\"]` | `WritePlanOutput` | `s3:PutObject` | `arn:{partition}:s3:::{env}-tfplan/branch/*` | none |",
			"| `aws_iam_role_policy.this[\"plan\"]` | `WritePlanOutput` | `s3:PutObject` | `arn:{partition}:s3:::{env}-tfplan/pr/*` | none |",
		}, got)
	})
}

func Test_renderADR(t *testing.T) {
	t.Parallel()

	t.Run("区間の中だけを書き、区間の外の本文と字下げはそのまま残す", func(t *testing.T) {
		t.Parallel()

		got, err := renderADR(adrWith(exceptionTable, strings.Replace(generatedExceptions, "`kms:DescribeKey`", "`kms:Old`", 1), "\n"), soundDeclValue(t))
		require.NoError(t, err)
		assert.Equal(t, soundADR, got)
	})

	t.Run("根拠の対応が誤っていれば書かずに誤りを返す", func(t *testing.T) {
		t.Parallel()

		_, err := renderADR(adrWith(strings.Replace(exceptionTable, " と `ReadEastKeys`", "", 1), "", ""), soundDeclValue(t))
		require.ErrorIs(t, err, errEvidence)
	})

	t.Run("区間の印が誤っていれば誤りを返す", func(t *testing.T) {
		t.Parallel()

		_, err := renderADR(strings.Replace(soundADR, "<!-- END_WILDCARD_S3_OBJECT_COMBOS -->", "", 1), soundDeclValue(t))
		require.ErrorIs(t, err, errRegion)
	})
}

func Test_withoutComboRow(t *testing.T) {
	t.Parallel()

	d := soundDeclValue(t)
	g2 := "G2"
	r1 := "R1"

	t.Run("借りる先を第4列で名指し、その組の Sid だけを名指せば通る。借りる先の無い行は第4列の Action と ARN で通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, withoutComboRow("S2", []string{"S2", "`MoveMemberAccounts` の target", "用途", "target。組は G2 の組"}, &g2, d))
		require.NoError(t, withoutComboRow("S2", []string{"S2", "`MoveMemberAccounts`", "用途", "組は G2 の組。EC2 は行の ID でない"}, &g2, d))
		require.NoError(t, withoutComboRow("S3", []string{"S3", "`UpdateType`", "用途", "`cloudformation:UpdateStackSet`、`arn:aws:cloudformation:*::type/x`"}, nil, d))
	})

	cases := map[string]struct {
		cells []string
		ref   *string
	}{
		"列が足りない":                              {[]string{"S2", "`MoveMemberAccounts`"}, &g2},
		"Sid を名指さない":                          {[]string{"S2", "target だけ", "用途", "組は G2 の組"}, &g2},
		"借りる先の組に無い Sid を名指す":                  {[]string{"S2", "`MoveMemberAccounts` と `ReadKeys`", "用途", "組は G2 の組"}, &g2},
		"第4列が借りる先を名指さない":                      {[]string{"S2", "`MoveMemberAccounts`", "用途", "組は G22 の組"}, &g2},
		"第4列が宣言と別の借りる先を名指す":                   {[]string{"S2", "`ReadKeys`", "用途", "組は G2 の組"}, &r1},
		"第4列が借りる先のほかの行も名指す":                   {[]string{"S2", "`MoveMemberAccounts`", "用途", "組は R1 の組（G2 は対象外）"}, &g2},
		"借りる先の無い行の第4列の Action の形の語が全体の条件キーだけ": {[]string{"S3", "`UpdateType`", "用途", "`arn:aws:config:x`。`Null` で `aws:TagKeys` が `true`"}, nil},
		"借りる先の無い行の第4列が空":                      {[]string{"S3", "`UpdateType`", "用途", ""}, nil},
		"借りる先の無い行の第4列に ARN が無い":               {[]string{"S3", "`UpdateType`", "用途", "`cloudformation:UpdateStackSet`"}, nil},
		"借りる先の無い行の第4列に Action が無い":            {[]string{"S3", "`UpdateType`", "用途", "`arn:aws:cloudformation:*::type/x`"}, nil},
	}

	for name, tc := range cases {
		t.Run(name+"なら、根拠の対応の誤り", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, withoutComboRow(tc.cells[0], tc.cells, tc.ref, d), errEvidence)
		})
	}
}

func Test_rowIDs(t *testing.T) {
	t.Parallel()

	t.Run("前後が英数字でない行の ID を、重ねずに現れた順で返す", func(t *testing.T) {
		t.Parallel()
		d := soundDeclValue(t)
		assert.Equal(t, []string{"S2", "G2"}, rowIDs("組は S2 の組（G2・S2 と同じ。EC2 と G2x と xS3 と `aws` は数えない）", d))
		assert.Empty(t, rowIDs("組は表に無い", d))
	})
}

func Test_hasAction(t *testing.T) {
	t.Parallel()

	t.Run("全体の条件キーでない Action の形の語があれば真を返す", func(t *testing.T) {
		t.Parallel()
		assert.True(t, hasAction("`config:PutConfigurationAggregator`。`Null` で `aws:TagKeys`"))
		assert.False(t, hasAction("`Null` で `aws:TagKeys` が `true`"))
		assert.False(t, hasAction("config:PutConfigurationAggregator（バッククォートが無い）"))
	})
}

func Test_markerPairs(t *testing.T) {
	t.Parallel()

	t.Run("印の対を出てくる順に返す", func(t *testing.T) {
		t.Parallel()

		got, err := markerPairs(strings.Split("a\n<!-- BEGIN_WILDCARD_A -->\nx\n<!-- END_WILDCARD_A -->\n<!-- BEGIN_WILDCARD_B -->\n<!-- END_WILDCARD_B -->", "\n"))
		require.NoError(t, err)
		assert.Equal(t, []namedRegion{{name: "WILDCARD_A", begin: 1, end: 3}, {name: "WILDCARD_B", begin: 4, end: 5}}, got)
	})

	for name, content := range map[string]string{
		"入れ子":           "<!-- BEGIN_WILDCARD_A -->\n<!-- BEGIN_WILDCARD_B -->\n<!-- END_WILDCARD_B -->\n<!-- END_WILDCARD_A -->",
		"END が無い":       "<!-- BEGIN_WILDCARD_A -->\nx",
		"BEGIN の無い END": "<!-- END_WILDCARD_A -->",
		"名前の合わない END":   "<!-- BEGIN_WILDCARD_A -->\n<!-- END_WILDCARD_B -->",
	} {
		t.Run(name+"は誤り", func(t *testing.T) {
			t.Parallel()

			_, err := markerPairs(strings.Split(content, "\n"))
			require.ErrorIs(t, err, errRegion)
		})
	}
}

func Test_copyRegions(t *testing.T) {
	t.Parallel()

	header := strings.Join(renderExceptions(nil, decl{}), "\n")
	row := "| X1 | `Sid` | `s3:GetObject` | a | b | none |"
	src := "S\n<!-- BEGIN_WILDCARD_EXCEPTION_COMBOS -->\n" + header + "\n" + row + "\n<!-- END_WILDCARD_EXCEPTION_COMBOS -->\nS2"

	t.Run("訳の区間の中身だけを正本の中身に置き換える", func(t *testing.T) {
		t.Parallel()

		got, err := copyRegions("訳\n<!-- BEGIN_WILDCARD_EXCEPTION_COMBOS -->\n"+header+"\n<!-- END_WILDCARD_EXCEPTION_COMBOS -->\n訳2", src)
		require.NoError(t, err)
		assert.Equal(t, "訳\n<!-- BEGIN_WILDCARD_EXCEPTION_COMBOS -->\n"+header+"\n"+row+"\n<!-- END_WILDCARD_EXCEPTION_COMBOS -->\n訳2", got)
	})

	t.Run("空の区間も置き換える", func(t *testing.T) {
		t.Parallel()

		got, err := copyRegions("<!-- BEGIN_WILDCARD_EXCEPTION_COMBOS -->\n<!-- END_WILDCARD_EXCEPTION_COMBOS -->", src)
		require.NoError(t, err)
		assert.Contains(t, got, row)
	})

	t.Run("訳の区間が人の散文を巻き込んでいれば上書きせずに誤り", func(t *testing.T) {
		t.Parallel()

		_, err := copyRegions("<!-- BEGIN_WILDCARD_EXCEPTION_COMBOS -->\n"+header+"\n\n手で書いた段落\n<!-- END_WILDCARD_EXCEPTION_COMBOS -->", src)
		require.ErrorIs(t, err, errRegion)
	})

	t.Run("訳の区間が空行を挟んで手で書いた表の行を巻き込んでいれば上書きせずに誤り", func(t *testing.T) {
		t.Parallel()

		_, err := copyRegions("<!-- BEGIN_WILDCARD_EXCEPTION_COMBOS -->\n"+header+"\n\n"+row+"\n<!-- END_WILDCARD_EXCEPTION_COMBOS -->", src)
		require.ErrorIs(t, err, errRegion)
	})

	t.Run("訳の S3 object の区間も、空行を挟んだ表の行を巻き込んでいれば上書きせずに誤り", func(t *testing.T) {
		t.Parallel()

		s3Header := strings.Join(renderS3(nil, decl{}), "\n")
		s3Row := "| `Sid` | `aws_s3_object.x` | a | b | none |"
		s3Src := "<!-- BEGIN_WILDCARD_S3_OBJECT_COMBOS -->\n" + s3Header + "\n" + s3Row + "\n<!-- END_WILDCARD_S3_OBJECT_COMBOS -->"
		_, err := copyRegions("<!-- BEGIN_WILDCARD_S3_OBJECT_COMBOS -->\n"+s3Header+"\n\n"+s3Row+"\n<!-- END_WILDCARD_S3_OBJECT_COMBOS -->", s3Src)
		require.ErrorIs(t, err, errRegion)
	})

	t.Run("組の表でない名前の区間は誤り", func(t *testing.T) {
		t.Parallel()

		other := "<!-- BEGIN_WILDCARD_OTHER -->\n<!-- END_WILDCARD_OTHER -->"
		_, err := copyRegions(other, other)
		require.ErrorIs(t, err, errRegion)
	})

	t.Run("区間の数が合わなければ誤り", func(t *testing.T) {
		t.Parallel()

		_, err := copyRegions("訳", src)
		require.ErrorIs(t, err, errRegion)
	})

	t.Run("区間の名前が合わなければ誤り", func(t *testing.T) {
		t.Parallel()

		_, err := copyRegions("<!-- BEGIN_WILDCARD_S3_OBJECT_COMBOS -->\n<!-- END_WILDCARD_S3_OBJECT_COMBOS -->", src)
		require.ErrorIs(t, err, errRegion)
	})
}

func Test_oneBlock(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		body []string
		ok   bool
	}{
		"前後の空行は問わない": {body: []string{"", "a", "b", ""}, ok: true},
		"空":          {body: nil, ok: true},
		"空行だけ":       {body: []string{"", " "}, ok: true},
		"行の間の空行は誤り":  {body: []string{"a", "", "b"}},
		"空白だけの行も空行とみなす": {body: []string{"a", " \t", "b"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := oneBlock(tc.body)
			if tc.ok {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, errRegion)
			}
		})
	}
}
