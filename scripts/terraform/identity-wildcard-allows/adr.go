package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/xerrors"
)

var (
	errRegion   = xerrors.New("組の表の区間の印が想定の形ではありません")
	errEvidence = xerrors.New("根拠の表と宣言の組が対応していません")

	// sidTokenRe は、根拠の表のセルにバッククォートで書いた Sid の形の語。英大文字で始まる英数字か、英大文字を含む
	// 英小文字で始まる英数字（`otherSid`）で、`aws` のような小文字だけの語は Sid として読まない。
	sidTokenRe = regexp.MustCompile("`([A-Z][A-Za-z0-9]*|[a-z][a-z0-9]*[A-Z][A-Za-z0-9]*)`")
	// addressTokenRe は、根拠の表のセルにバッククォートで書いた、github-oidc からの policy の address。
	addressTokenRe = regexp.MustCompile("`((?:module\\.[A-Za-z0-9_-]+(?:\\[(?:\"[^\"`]*\"|[0-9]+)\\])?\\.)*aws_iam_(?:role_)?policy\\.[^`]+)`")
	// actionTokenRe は、組を持たない例外表の行の第4列に書いた Action の形の語。全体の条件キー（`aws:TagKeys` など）は hasAction が除く。
	actionTokenRe = regexp.MustCompile("`([a-z0-9-]+):[A-Za-z*]+`")
	// rowIDRe は、例外表のセルの中の行の ID の形の語。前後が英数字でないことは rowIDs が確かめる。
	rowIDRe = regexp.MustCompile(`[A-Z]+[0-9]+`)
	// arnTokenRe は、組を持たない例外表の行の第4列に書いた ARN の語。
	arnTokenRe = regexp.MustCompile("`arn:[^`]+`")
	// generatedRowRe は、生成した表の本文の行。Action と Resource の列は、バッククォートの語を `, ` でつないだ並び。
	// 区間の中に、これに当たらない行があれば手書きとみなす。
	generatedRowRe = map[string]*regexp.Regexp{
		exceptionRegion: regexp.MustCompile("^\\| [A-Z]+[0-9]+ \\| `[^`]+` \\| `[^`]+` \\| `[^`]+`(?:, `[^`]+`)* \\| `[^`]+`(?:, `[^`]+`)* \\| none \\|$"),
		s3ObjectRegion:  regexp.MustCompile("^\\| `[^`]+` \\| `[^`]+` \\| `[^`]+`(?:, `[^`]+`)* \\| `[^`]+`(?:, `[^`]+`)* \\| none \\|$"),
	}
	// separatorRe は、Markdown の表の見出しの下の区切りの行。
	separatorRe = regexp.MustCompile(`^\|(?:[ \t]*:?-{3,}:?[ \t]*\|)+$`)
	markerRe    = regexp.MustCompile(`^([ \t]*)<!-- (BEGIN|END)_(WILDCARD_[A-Z0-9_]+) -->[ \t]*$`)
)

const (
	exceptionRegion = "WILDCARD_EXCEPTION_COMBOS"
	s3ObjectRegion  = "WILDCARD_S3_OBJECT_COMBOS"
	decisionHeading = "## Decision"
)

// region は、1つの区間の印の行の位置と字下げ。
type region struct {
	begin, end int
	indent     string
}

// findRegions は、Decision の節の中に、既知の名前の区間がちょうど1対ずつ在ることを検めて位置を返します。
// 知らない名前の印、片側の欠け、2対、逆順、入れ子、節の外の区間を拒む。
func findRegions(lines []string) (map[string]region, error) {
	sectionStart, sectionEnd := decisionSection(lines)
	if sectionStart < 0 {
		return nil, xerrors.Wrapf(errRegion, "%s に %q の節がありません", adrPath, decisionHeading)
	}

	found, err := scanMarkers(lines, sectionStart, sectionEnd)
	if err != nil {
		return nil, err
	}

	// 区間の中は、空か、生成した形の表1つだけを持つ。END を手書きの段落や表の後ろへ動かすと、apply がそれを消す。
	for name, r := range found {
		if err := generatedShape(name, lines[r.begin+1:r.end]); err != nil {
			return nil, err
		}
	}

	for _, name := range []string{exceptionRegion, s3ObjectRegion} {
		if _, ok := found[name]; !ok {
			return nil, xerrors.Wrapf(errRegion, "区間 %s がありません", name)
		}
	}

	return found, nil
}

// decisionSection は、Decision の節の見出しの行と、次の `## ` の見出しの行（無ければ len(lines)）を返します。
// 節が無ければ start は -1 です。
func decisionSection(lines []string) (start, end int) {
	start, end = -1, len(lines)
	for i, l := range lines {
		if l == decisionHeading {
			start = i
		} else if start >= 0 && strings.HasPrefix(l, "## ") {
			return start, i
		}
	}

	return start, end
}

// scanMarkers は、lines の区間の印を上から読み、[sectionStart, sectionEnd) の中で対になった区間の位置を返します。
// 知らない名前の印、節の外の印、対にならない印は errRegion です。
func scanMarkers(lines []string, sectionStart, sectionEnd int) (map[string]region, error) {
	found := map[string]region{}
	open := ""

	for i, l := range lines {
		m := markerRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}

		name := m[3]
		if name != exceptionRegion && name != s3ObjectRegion {
			return nil, xerrors.Wrapf(errRegion, "%d 行目: 知らない区間 %s", i+1, name)
		}

		if i < sectionStart || i >= sectionEnd {
			return nil, xerrors.Wrapf(errRegion, "%d 行目: 区間 %s が %s の節の外にあります", i+1, name, decisionHeading)
		}

		var err error
		if open, err = applyMarker(found, open, i, m); err != nil {
			return nil, err
		}
	}

	if open != "" {
		return nil, xerrors.Wrapf(errRegion, "区間 %s に END がありません", open)
	}

	return found, nil
}

// applyMarker は、i 行目の印（markerRe の一致 m）を found へ当て、当てた後に開いている区間の名前を返します。
// 入れ子か2つ目の BEGIN と、対応する BEGIN の無い END は errRegion です。
func applyMarker(found map[string]region, open string, i int, m []string) (string, error) {
	name := m[3]
	r, seen := found[name]

	switch {
	case m[2] == "BEGIN" && (open != "" || seen):
		return "", xerrors.Wrapf(errRegion, "%d 行目: 区間 %s の BEGIN が入れ子か2つ目です", i+1, name)
	case m[2] == "BEGIN":
		found[name] = region{begin: i, end: -1, indent: m[1]}

		return name, nil
	case open != name || r.end >= 0:
		return "", xerrors.Wrapf(errRegion, "%d 行目: 区間 %s の END に対応する BEGIN がありません", i+1, name)
	default:
		r.end = i
		found[name] = r

		return "", nil
	}
}

// generatedShape は、区間の中身が空か、見出しと区切りが生成の形で、本文の各行が生成した行の形である1つの表かを検めます。
func generatedShape(name string, body []string) error {
	var rows []string

	for _, l := range body {
		if t := strings.TrimSpace(l); t != "" {
			rows = append(rows, t)
		}
	}

	if len(rows) == 0 {
		return nil
	}

	header := renderExceptions(nil, decl{})
	if name == s3ObjectRegion {
		header = renderS3(nil, decl{})
	}

	if len(rows) < 2 || rows[0] != header[0] || rows[1] != header[1] {
		return xerrors.Wrapf(errRegion, "区間 %s の中身が生成した表の見出しで始まりません", name)
	}

	for _, t := range rows[2:] {
		if !generatedRowRe[name].MatchString(t) {
			return xerrors.Wrapf(errRegion, "区間 %s の中に生成した形でない行があります: %q", name, t)
		}
	}

	return nil
}

// splitCells は、表の行をセルに分けます。エスケープした `\|` は境界にしない。
func splitCells(l string) []string {
	t := strings.TrimSpace(l)
	t = strings.TrimPrefix(t, "|")
	t = strings.TrimSuffix(t, "|")

	var cells []string

	var cur strings.Builder

	for i := 0; i < len(t); i++ {
		switch {
		case t[i] == '\\' && i+1 < len(t) && t[i+1] == '|':
			cur.WriteString(`\|`)
			i++
		case t[i] == '|':
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(t[i])
		}
	}

	return append(cells, strings.TrimSpace(cur.String()))
}

// evidenceTable は、区間の BEGIN の直前（空行を挟んでよい）の表の本文の行を、セルの並びで返します。
func evidenceTable(lines []string, begin int, name string) ([][]string, error) {
	i := begin - 1
	for i >= 0 && strings.TrimSpace(lines[i]) == "" {
		i--
	}

	end := i + 1
	for i >= 0 && strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
		i--
	}

	table := lines[i+1 : end]
	if len(table) < 3 {
		return nil, xerrors.Wrapf(errEvidence, "区間 %s の直前に、本文の行を持つ根拠の表がありません", name)
	}

	split := splitCells

	width := len(split(table[0]))
	if !separatorRe.MatchString(strings.TrimSpace(table[1])) || len(split(table[1])) != width {
		return nil, xerrors.Wrapf(errEvidence, "区間 %s の直前の根拠の表の区切りの行が、見出しと揃った Markdown の区切りではありません", name)
	}

	rows := make([][]string, 0, len(table)-2)
	for _, l := range table[2:] {
		cells := split(l)
		if len(cells) != width {
			return nil, xerrors.Wrapf(errEvidence, "区間 %s の直前の根拠の表の行 %q の列の数が見出しと違います", name, strings.TrimSpace(l))
		}

		rows = append(rows, cells)
	}

	return rows, nil
}

func sidsOf(cs []combo) []string {
	out := make([]string, 0, len(cs))
	for _, c := range cs {
		out = append(out, c.Sid)
	}

	return out
}

// exceptionOrder は、例外表の行と宣言の exception_rows を ID と Sid で両方向に結び、表に現れた ID の順を返します。
// 同じ ID の行は複数あってよい。
func exceptionOrder(rows [][]string, d decl) ([]string, error) {
	var order []string
	named := map[string]map[string]bool{}
	withoutSeen := map[string]bool{}

	for _, cells := range rows {
		if len(cells) < 2 {
			return nil, xerrors.Wrapf(errEvidence, "例外表の行 %q の列が足りません", strings.Join(cells, "|"))
		}

		id := cells[0]

		cs, ok := d.ExceptionRows[id]
		if !ok {
			if err := checkWithoutRow(id, cells, d); err != nil {
				return nil, err
			}

			withoutSeen[id] = true

			continue
		}

		if named[id] == nil {
			named[id] = map[string]bool{}
			order = append(order, id)
		}

		if err := markNamedSids(id, cells[1], cs, named[id]); err != nil {
			return nil, err
		}
	}

	if err := checkExceptionCoverage(d, named, withoutSeen); err != nil {
		return nil, err
	}

	return order, nil
}

// checkWithoutRow は、宣言の exception_rows に無い ID の例外表の行を、exception_rows_without_combos の行として照らします。
// どちらにも無い ID は errEvidence です。
func checkWithoutRow(id string, cells []string, d decl) error {
	ref, without := d.withoutCombos()[id]
	if !without {
		return xerrors.Wrapf(errEvidence, "例外表の行 %s が宣言の exception_rows にも exception_rows_without_combos にもありません", id)
	}

	return withoutComboRow(id, cells, ref, d)
}

// markNamedSids は、例外表の行 id の Sid の列 cell が名指す Sid を seen へ記します。宣言の id の組 cs に無い Sid は
// errEvidence です。
func markNamedSids(id, cell string, cs []combo, seen map[string]bool) error {
	for _, m := range sidTokenRe.FindAllStringSubmatch(cell, -1) {
		if !slices.Contains(sidsOf(cs), m[1]) {
			return xerrors.Wrapf(errEvidence, "例外表の行 %s が名指す %s は、宣言の %s の組にありません", id, m[1], id)
		}

		seen[m[1]] = true
	}

	return nil
}

// checkExceptionCoverage は、宣言の exception_rows の各 ID とその組の Sid が named に、exception_rows_without_combos の
// 各 ID が withoutSeen に在ることを検めます。欠けがあれば errEvidence です。
func checkExceptionCoverage(d decl, named map[string]map[string]bool, withoutSeen map[string]bool) error {
	for id, cs := range d.ExceptionRows {
		if named[id] == nil {
			return xerrors.Wrapf(errEvidence, "宣言の exception_rows の %s が例外表にありません", id)
		}

		for _, sid := range sidsOf(cs) {
			if !named[id][sid] {
				return xerrors.Wrapf(errEvidence, "宣言の %s の組 %s を、例外表の %s の行が名指しません", id, sid, id)
			}
		}
	}

	for id := range d.withoutCombos() {
		if !withoutSeen[id] {
			return xerrors.Wrapf(errEvidence, "宣言の exception_rows_without_combos の %s が例外表にありません", id)
		}
	}

	return nil
}

// withoutComboRow は、組を持たない例外表の行を照らします。組を借りる行は、第4列が借りる先の ID を名指し、第2列の Sid が
// 借りる先の組にあること。借りる先の無い行（組を第4列に書く行）は、第4列が Action と ARN を書いていること。その Sid は組の表に
// 現れないので照らさない。
func withoutComboRow(id string, cells []string, ref *string, d decl) error {
	if len(cells) < 4 {
		return xerrors.Wrapf(errEvidence, "例外表の行 %s の列が足りません（第4列に組か借りる先を書く）", id)
	}

	if ref == nil {
		if !hasAction(cells[3]) || !arnTokenRe.MatchString(cells[3]) {
			return xerrors.Wrapf(errEvidence, "例外表の行 %s は組を持たないので、第4列に Action と ARN を書くこと", id)
		}

		return nil
	}

	if named := rowIDs(cells[3], d); len(named) != 1 || named[0] != *ref {
		return xerrors.Wrapf(errEvidence, "例外表の行 %s の第4列が名指す行 %v が、宣言の借りる先 %s だけではありません", id, named, *ref)
	}

	ms := sidTokenRe.FindAllStringSubmatch(cells[1], -1)
	if len(ms) == 0 {
		return xerrors.Wrapf(errEvidence, "例外表の行 %s は %s の組を借りますが、Sid を名指しません", id, *ref)
	}

	for _, m := range ms {
		if !slices.Contains(sidsOf(d.ExceptionRows[*ref]), m[1]) {
			return xerrors.Wrapf(errEvidence, "例外表の行 %s が名指す %s は、借りる先の %s の組にありません", id, m[1], *ref)
		}
	}

	return nil
}

// rowIDs は、セルが名指す宣言の行の ID（組を持つ行と持たない行）を、重ねずに現れた順で返します。`EC2` のような
// 行の ID でない同じ形の語は数えない。
func rowIDs(cell string, d decl) []string {
	var ids []string

	alnum := func(i int) bool {
		if i < 0 || i >= len(cell) {
			return false
		}

		c := cell[i]

		return c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z'
	}

	for _, loc := range rowIDRe.FindAllStringIndex(cell, -1) {
		id := cell[loc[0]:loc[1]]
		_, withCombos := d.ExceptionRows[id]
		_, without := d.withoutCombos()[id]

		if (withCombos || without) && !alnum(loc[0]-1) && !alnum(loc[1]) && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}

	return ids
}

// hasAction は、セルが全体の条件キーでない Action の形の語を持つかを返します。
func hasAction(cell string) bool {
	for _, m := range actionTokenRe.FindAllStringSubmatch(cell, -1) {
		if m[1] != "aws" {
			return true
		}
	}

	return false
}

// s3Pair は、S3 object の表の1行が受け持つ文の address と Sid の対。
type s3Pair struct{ address, sid string }

// s3Order は、S3 object の表の各行の1列目の Sid と address の対を、宣言の s3_object_statements と両方向に結び、表の順を返します。
// 1行は Sid を1つと、その説明が受け持つ address を1つ以上名指し、各対は表と宣言にちょうど1回ずつ現れる。
func s3Order(rows [][]string, d decl) ([]s3Pair, error) {
	var order []s3Pair

	for _, cells := range rows {
		pairs, err := s3RowPairs(cells[0])
		if err != nil {
			return nil, err
		}

		for _, p := range pairs {
			if slices.Contains(order, p) {
				return nil, xerrors.Wrapf(errEvidence, "S3 object の表に %s の %s が2回あります", p.address, p.sid)
			}

			order = append(order, p)
		}
	}

	if err := checkS3Coverage(order, d); err != nil {
		return nil, err
	}

	return order, nil
}

// s3RowPairs は、S3 object の表の行の1列目 cell が名指す Sid と address の対を、address の並びの順で返します。
// Sid がちょうど1つでないか、address が無ければ errEvidence です。
func s3RowPairs(cell string) ([]s3Pair, error) {
	ms := sidTokenRe.FindAllStringSubmatch(cell, -1)
	if len(ms) != 1 {
		return nil, xerrors.Wrapf(errEvidence, "S3 object の表の行 %q の1列目の Sid が %d 個です（1つを期待）", cell, len(ms))
	}

	as := addressTokenRe.FindAllStringSubmatch(cell, -1)
	if len(as) == 0 {
		return nil, xerrors.Wrapf(errEvidence, "S3 object の表の行 %q の1列目が address を名指しません", cell)
	}

	pairs := make([]s3Pair, 0, len(as))
	for _, a := range as {
		pairs = append(pairs, s3Pair{address: a[1], sid: ms[0][1]})
	}

	return pairs, nil
}

// checkS3Coverage は、order の各対が宣言の s3_object_statements にちょうど1件あり、宣言の各組が order に在ることを
// 検めます。外れれば errEvidence です。
func checkS3Coverage(order []s3Pair, d decl) error {
	for _, p := range order {
		n := 0

		for _, c := range d.S3ObjectStatements {
			if c.Address == p.address && c.Sid == p.sid {
				n++
			}
		}

		if n != 1 {
			return xerrors.Wrapf(errEvidence, "S3 object の表の %s の %s の組が宣言に %d 件です（1件を期待）", p.address, p.sid, n)
		}
	}

	for _, c := range d.S3ObjectStatements {
		if !slices.Contains(order, s3Pair{address: c.Address, sid: c.Sid}) {
			return xerrors.Wrapf(errEvidence, "宣言の s3_object_statements の %s の %s が S3 object の表にありません", c.Address, c.Sid)
		}
	}

	return nil
}

// comboCells は、組の address 以降のセルを返します。並びの各語はバッククォートで囲み、`, ` でつなぐ。
func comboCells(c combo) string {
	code := func(xs []string) string {
		return "`" + strings.Join(xs, "`, `") + "`"
	}

	return fmt.Sprintf("`%s` | `%s` | %s | %s | none |", c.Address, c.Sid, code(c.Actions), code(c.Resources))
}

func renderExceptions(order []string, d decl) []string {
	out := []string{
		"| Row | Policy (address from github-oidc) | Sid | Action | Resource | Condition |",
		"| --- | --- | --- | --- | --- | --- |",
	}

	for _, id := range order {
		for _, c := range d.ExceptionRows[id] {
			out = append(out, fmt.Sprintf("| %s | %s", id, comboCells(c)))
		}
	}

	return out
}

func renderS3(order []s3Pair, d decl) []string {
	out := []string{
		"| Policy (address from github-oidc) | Sid | Action | Resource | Condition |",
		"| --- | --- | --- | --- | --- |",
	}

	for _, p := range order {
		for _, c := range d.S3ObjectStatements {
			if c.Address == p.address && c.Sid == p.sid {
				out = append(out, "| "+comboCells(c))
			}
		}
	}

	return out
}

// renderADR は、根拠の表と宣言の対応を検めてから、2つの区間の中だけを宣言から書いた内容を返します。
func renderADR(content string, d decl) (string, error) {
	lines := strings.Split(content, "\n")

	regions, err := findRegions(lines)
	if err != nil {
		return "", err
	}

	exRows, err := evidenceTable(lines, regions[exceptionRegion].begin, exceptionRegion)
	if err != nil {
		return "", err
	}

	exOrder, err := exceptionOrder(exRows, d)
	if err != nil {
		return "", err
	}

	s3Rows, err := evidenceTable(lines, regions[s3ObjectRegion].begin, s3ObjectRegion)
	if err != nil {
		return "", err
	}

	s3Ord, err := s3Order(s3Rows, d)
	if err != nil {
		return "", err
	}

	bodies := map[string][]string{
		exceptionRegion: renderExceptions(exOrder, d),
		s3ObjectRegion:  renderS3(s3Ord, d),
	}

	// 後ろの区間から差し替えて、前の区間の位置をずらさない。
	names := []string{exceptionRegion, s3ObjectRegion}
	slices.SortFunc(names, func(a, b string) int { return regions[b].begin - regions[a].begin })

	for _, name := range names {
		r := regions[name]
		body := []string{""}

		for _, l := range bodies[name] {
			body = append(body, r.indent+l)
		}

		body = append(body, "")
		lines = slices.Concat(lines[:r.begin+1], body, lines[r.end:])
	}

	return strings.Join(lines, "\n"), nil
}

// copyRegions は、訳 dst の組の表の区間の中身を、正本 src の同じ区間の中身で置き換えます（ADR-0701 決定7。生成区間は
// 正本と訳で同じバイト）。訳の見出しは訳されているので、節の位置は問わず、印の対の並びが正本と同じことだけを求める。
func copyRegions(dst, src string) (string, error) {
	srcLines := strings.Split(src, "\n")
	dstLines := strings.Split(dst, "\n")

	srcRegions, err := markerPairs(srcLines)
	if err != nil {
		return "", xerrors.Wrapf(err, "%s", adrPath)
	}

	dstRegions, err := markerPairs(dstLines)
	if err != nil {
		return "", xerrors.Wrapf(err, "%s", adrTranslationPath)
	}

	if len(srcRegions) != len(dstRegions) {
		return "", xerrors.Wrapf(errRegion, "%s の区間 %d 個が、%s の区間 %d 個と合いません", adrTranslationPath, len(dstRegions), adrPath, len(srcRegions))
	}

	// 後ろの区間から差し替えて、前の区間の位置をずらさない。
	for i := len(dstRegions) - 1; i >= 0; i-- {
		s, d := srcRegions[i], dstRegions[i]
		if s.name != d.name {
			return "", xerrors.Wrapf(errRegion, "%s の %d 番目の区間 %s が、%s の %s と合いません", adrTranslationPath, i+1, d.name, adrPath, s.name)
		}

		if _, known := generatedRowRe[d.name]; !known {
			return "", xerrors.Wrapf(errRegion, "%s の区間 %s は組の表の区間ではありません", adrTranslationPath, d.name)
		}

		// 訳の区間の中身も、生成の形の表1つであることを求める。END が人の散文や、空行を挟んで手で書いた表の行を
		// 巻き込んだ訳を、正本の表で上書きしない。
		body := dstLines[d.begin+1 : d.end]
		if err := generatedShape(d.name, body); err != nil {
			return "", xerrors.Wrapf(err, "%s", adrTranslationPath)
		}
		if err := oneBlock(body); err != nil {
			return "", xerrors.Wrapf(err, "%s の区間 %s", adrTranslationPath, d.name)
		}

		dstLines = slices.Concat(dstLines[:d.begin+1], srcLines[s.begin+1:s.end], dstLines[d.end:])
	}

	return strings.Join(dstLines, "\n"), nil
}

// oneBlock は、body の前後の空行を除いた中に空行が無いことを確かめます。
func oneBlock(body []string) error {
	first, last := -1, -1
	for i, l := range body {
		if strings.TrimSpace(l) != "" {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	for i := first + 1; i < last; i++ {
		if strings.TrimSpace(body[i]) == "" {
			return xerrors.Wrapf(errRegion, "表の行の間に空行があります（区間の %d 行目）", i+1)
		}
	}

	return nil
}

// namedRegion は、印の対1つの名前と行の位置。
type namedRegion struct {
	name       string
	begin, end int
}

// markerPairs は、組の表の区間の印の対を、出てくる順に返します。入れ子、片側の欠け、対応しない END を拒む。
func markerPairs(lines []string) ([]namedRegion, error) {
	var out []namedRegion

	open := -1

	for i, l := range lines {
		m := markerRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}

		switch {
		case m[2] == "BEGIN" && open >= 0:
			return nil, xerrors.Wrapf(errRegion, "%d 行目: 区間 %s の BEGIN が入れ子です", i+1, m[3])
		case m[2] == "BEGIN":
			out = append(out, namedRegion{name: m[3], begin: i, end: -1})
			open = len(out) - 1
		case open < 0 || out[open].name != m[3]:
			return nil, xerrors.Wrapf(errRegion, "%d 行目: 区間 %s の END に対応する BEGIN がありません", i+1, m[3])
		default:
			out[open].end = i
			open = -1
		}
	}

	if open >= 0 {
		return nil, xerrors.Wrapf(errRegion, "区間 %s に END がありません", out[open].name)
	}

	return out, nil
}
