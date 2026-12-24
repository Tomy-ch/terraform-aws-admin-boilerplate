package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/makedecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// hostPrefixes は、運用機構の道具をホストで起動する前置き（.makefiles/runner.mk）。BUILD_SCRIPT_HOST はビルドだけをし、
// ビルドした道具を同じ入口がホストで起動する。
var hostPrefixes = []string{"RUN_SCRIPT_HOST", "RUN_SCRIPT_HOST_ARGS", "RUN_SCRIPT_HOST_GITHUB", "RUN_SCRIPT_HOST_GITHUB_ARGS", "BUILD_SCRIPT_HOST"}

// runnerFile は、前置き（hostPrefixes と RUN_SCRIPT）を定義するただ1つのファイル。ほかのファイルで定義し直せば、通常の入口を
// ホストへ回しても呼び出しとして数えられないので誤りにする。
const runnerFile = ".makefiles/runner.mk"

var (
	// callRe は、ホストの前置きの呼び出し。道具の名前は前置きの最初の引数である。
	callRe = regexp.MustCompile(`\$\(call (RUN_SCRIPT_HOST(?:_GITHUB)?(?:_ARGS)?|BUILD_SCRIPT_HOST),([^,)]*)`)
	// countRe は、callRe と独立に呼び出しを数える。字面の数と解釈した数の差で、読み落としを落とす（ADR-0702 決定15）。
	countRe = regexp.MustCompile(`(RUN_SCRIPT_HOST|BUILD_SCRIPT_HOST)`)
	toolRe  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	// markerRe は、決定4 の区分の印。`# host(<道具>): <区分>[,<区分>] — <理由>`。
	markerRe = regexp.MustCompile(`^#+ host\(([a-z0-9][a-z0-9-]*)\): ([a-z-]+(?:,[a-z-]+)*) — (\S.*)$`)
	// markerCandRe は、印の候補。綴りを誤った印を markerRe との差で落とす。
	markerCandRe = regexp.MustCompile(`^#+ *host\b`)
	// inlineBuildRe は、前置きを通らずに道具をビルドする行。ホストで起動しても印の検査を外れるので拒む。
	inlineBuildRe = regexp.MustCompile(`go -C scripts (?:build|run)\b`)
	defineRe      = regexp.MustCompile(`^(?:(?:export|override)[ \t]+)*define[ \t]+(\S+)`)
	endefRe       = regexp.MustCompile(`^endef(?:[ \t#]|$)`)
	// assignRe は、変数の代入の行。左辺がホストの前置きそのものなら、前置きの定義であって呼び出しではない。
	assignRe = regexp.MustCompile(`^(?:(?:export|override|private|unexport)[ \t]+)*([A-Za-z0-9_.]+)[ \t]*(?:\?|\+|::?|!)?=`)
)

var (
	errShape    = xerrors.New("ホストの入口か印の形が想定と異なります")
	errUnmarked = xerrors.New("ホストで起動する入口に、その道具の区分の印がありません")
	errStale    = xerrors.New("印に当たるホストの起動がありません")
	errVocab    = xerrors.New("印の区分が語彙にありません")
	errCount    = xerrors.New("ホストの前置きの字面の数と、解釈した呼び出しの数が食い違います")
	errNoCalls  = xerrors.New("ホストで起動する入口が1つもありません")
)

// call は、ホストの前置きの1つの呼び出し。
type call struct {
	File   string
	Line   int
	Prefix string
	Tool   string
	// text は、呼び出しの前置きの字面と引数（_ARGS の前置きは行の残りの、シェルのコメントの前まで）。
	text  string
	owner string
	// targets は、recipe の呼び出しの規則のすべての target。入口の単位の証拠は、どの target についても成り立つことを要する。
	targets []string
}

// marker は、1つの区分の印。
type marker struct {
	File       string
	Line       int
	Tool       string
	Categories []string
	owners     []string
	used       bool
}

// fileScan は、1つのファイルの呼び出しと印。
type fileScan struct {
	calls   []call
	markers []*marker
	count   int
}

// scanFile は、1つの .mk の呼び出しと印を読みます。
//
// 印は、入口の宣言の直上のコメントの塊に置く。recipe の行の呼び出しは、その recipe の規則の target の名前を持ち主とし、
// その target の規則の行か `.PHONY` の行の直上の塊の印に当たる。define の本文の呼び出しは define の行の直上の塊の印に、
// それ以外の行（変数の代入）の呼び出しは、その行の直上の塊の印に当たる。
func scanFile(f makedecl.File) (fileScan, error) {
	var fs fileScan
	var block []*marker
	var rule []string
	define := ""
	for _, l := range makedecl.Lines(f.Content) {
		trimmed := strings.TrimLeft(l.Text, " \t")
		recipe := strings.HasPrefix(l.Text, "\t")
		if !recipe && strings.HasPrefix(trimmed, "#") {
			if markerCandRe.MatchString(trimmed) {
				m, err := parseMarker(f.Name, l, trimmed)
				if err != nil {
					return fileScan{}, err
				}
				block = append(block, m)
				fs.markers = append(fs.markers, m)
			}
			continue
		}
		if strings.TrimSpace(l.Text) == "" {
			block = nil
			continue
		}
		owner, err := ownerOf(l, trimmed, recipe, &rule, &define, block)
		block = nil
		if err != nil {
			return fileScan{}, xerrors.Wrapf(err, "%s:%d", f.Name, l.No)
		}
		if name, plain, ok := reservedDef(trimmed); ok && !recipe {
			if f.Name != runnerFile || !plain {
				return fileScan{}, xerrors.Wrapf(errShape, "%s:%d: 前置き %s は %s の代入でだけ定義する", f.Name, l.No, name, runnerFile)
			}
			_, rhs, _ := strings.Cut(trimmed, "=")
			if countRe.MatchString(rhs) {
				return fileScan{}, xerrors.Wrapf(errShape, "%s:%d: 前置き %s の定義がホストの前置きを参照しています", f.Name, l.No, name)
			}
			continue
		}
		fs.count += len(countRe.FindAllString(l.Text, -1))
		if inlineBuildRe.MatchString(l.Text) {
			return fileScan{}, xerrors.Wrapf(errShape, "%s:%d: 前置きを通らずに道具をビルドしています", f.Name, l.No)
		}
		for _, idx := range callRe.FindAllStringSubmatchIndex(l.Text, -1) {
			prefix, tool := l.Text[idx[2]:idx[3]], strings.TrimSpace(l.Text[idx[4]:idx[5]])
			if !toolRe.MatchString(tool) {
				return fileScan{}, xerrors.Wrapf(errShape, "%s:%d: 道具の名前を字面で読めません", f.Name, l.No)
			}
			var targets []string
			if recipe && define == "" {
				targets = slices.Clone(rule)
			}
			span, err := callSpan(l.Text, idx[0], prefix)
			if err != nil {
				return fileScan{}, xerrors.Wrapf(err, "%s:%d", f.Name, l.No)
			}
			fs.calls = append(fs.calls, call{File: f.Name, Line: l.No, Prefix: prefix, Tool: tool, text: span, owner: owner, targets: targets})
		}
	}
	if define != "" {
		return fileScan{}, xerrors.Wrapf(errShape, "%s: define が endef で閉じていません", f.Name)
	}
	return fs, nil
}

// reservedNames は、前置きの名前。runnerFile の代入でだけ定義できる。
var reservedNames = append([]string{"RUN_SCRIPT"}, hostPrefixes...)

// reservedDef は、行が前置きの名前を定義するかを返します。plain は、ふつうの代入（define と target ごとの代入でない）か。
func reservedDef(trimmed string) (string, bool, bool) {
	if m := assignRe.FindStringSubmatch(trimmed); m != nil && slices.Contains(reservedNames, m[1]) {
		return m[1], true, true
	}
	if m := defineRe.FindStringSubmatch(trimmed); m != nil && slices.Contains(reservedNames, m[1]) {
		return m[1], false, true
	}
	if _, ok := ruleNames(trimmed); ok {
		_, rest, _ := strings.Cut(trimmed, ":")
		if m := assignRe.FindStringSubmatch(strings.TrimSpace(rest)); m != nil && slices.Contains(reservedNames, m[1]) {
			return m[1], false, true
		}
	}
	return "", false, false
}

// callSpan は、text の start から始まる前置き prefix の呼び出しの字面を返します。括弧の対応で閉じる `$(call …)` までを
// 読み、_ARGS の前置きは引数を後ろに続けるので、続けて最初のシェルのコマンドの終わり（shellWords）までを足す。括弧か
// 引用が閉じなければ errShape です。
func callSpan(text string, start int, prefix string) (string, error) {
	rest := text[start:]
	end := -1
	depth := 0
	for i := 0; i < len(rest) && end < 0; i++ {
		switch rest[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				end = i + 1
			}
		}
	}
	if end < 0 {
		return "", xerrors.Wrap(errShape, "前置きの呼び出しの括弧が閉じていません")
	}
	if !strings.HasSuffix(prefix, "_ARGS") {
		return rest[:end], nil
	}
	_, n, err := shellWords(rest[end:])
	if err != nil {
		return "", err
	}
	return rest[:end+n], nil
}

// shellWords は、s の最初のシェルのコマンドの語（引用を外したもの）と、そのコマンドが s の中で終わる位置を返します。
// コマンドは、引用の外の `;`・`|`・`&`（`>&` の `&` を除く）か、語の始まりの `#` で終わる。`\` は引用の外で次の文字を
// そのまま語に入れ、二重引用の中では `$`・“ ` “・`"`・`\` の前だけで外す。引用が閉じなければ errShape です。
func shellWords(s string) ([]string, int, error) {
	var words []string
	var cur strings.Builder
	inWord := false
	var quote byte
	flush := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote == '\'':
			if c == '\'' {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case quote == '"':
			switch {
			case c == '"':
				quote = 0
			case c == '\\' && i+1 < len(s) && strings.IndexByte("$`\"\\", s[i+1]) >= 0:
				i++
				cur.WriteByte(s[i])
			default:
				cur.WriteByte(c)
			}
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			inWord = true
		case c == '\'' || c == '"':
			quote = c
			inWord = true
		case c == ' ' || c == '\t':
			flush()
		case c == '#' && !inWord:
			flush()
			return words, i, nil
		case c == '&' && i > 0 && s[i-1] == '>':
			cur.WriteByte(c)
			inWord = true
		case c == ';' || c == '|' || c == '&':
			flush()
			return words, i, nil
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, 0, xerrors.Wrap(errShape, "シェルの引用が閉じていません")
	}
	flush()
	return words, len(s), nil
}

// ownerOf は、行の持ち主を返し、規則と define の状態を進めます。直上の塊の印に、その持ち主を足す。
func ownerOf(l makedecl.Line, trimmed string, recipe bool, rule *[]string, define *string, block []*marker) (string, error) {
	if *define != "" {
		if defineRe.MatchString(trimmed) {
			return "", xerrors.Wrap(errShape, "入れ子の define は読めません")
		}
		owner := *define
		if endefRe.MatchString(trimmed) {
			*define = ""
		}
		return owner, nil
	}
	if recipe {
		if len(*rule) == 0 {
			return "", xerrors.Wrap(errShape, "規則の無い recipe の行です")
		}
		return "target:" + (*rule)[0], nil
	}
	if m := defineRe.FindStringSubmatch(trimmed); m != nil {
		*define = "define:" + m[1] + "@" + strconv.Itoa(l.No)
		*rule = nil
		addOwner(block, *define)
		return *define, nil
	}
	if names, ok := phonyNames(trimmed); ok {
		*rule = nil
		for _, n := range names {
			addOwner(block, "target:"+n)
		}
		return "phony", nil
	}
	if names, ok := ruleNames(trimmed); ok {
		*rule = names
		for _, n := range names {
			addOwner(block, "target:"+n)
		}
		return "target:" + names[0], nil
	}
	*rule = nil
	owner := "line:" + strconv.Itoa(l.No)
	addOwner(block, owner)
	return owner, nil
}

func addOwner(block []*marker, owner string) {
	for _, m := range block {
		m.owners = append(m.owners, owner)
	}
}

// phonyNames は、`.PHONY:` の行の target の名前を返します。make のコメント（`#` から後ろ。`##` の説明を含む）は除く。
func phonyNames(trimmed string) ([]string, bool) {
	rest, ok := strings.CutPrefix(trimmed, ".PHONY")
	if !ok {
		return nil, false
	}
	rest, ok = strings.CutPrefix(strings.TrimLeft(rest, " \t"), ":")
	if !ok {
		return nil, false
	}
	body, _, _ := strings.Cut(rest, "#")
	return strings.Fields(body), true
}

// ruleNames は、規則の行の target の名前を返します。代入（`:=` を含む）と条件の行は規則でない。
func ruleNames(trimmed string) ([]string, bool) {
	i := strings.Index(trimmed, ":")
	if i <= 0 || strings.ContainsAny(trimmed[:i], "=") || strings.HasPrefix(trimmed[i:], ":=") || strings.HasPrefix(trimmed[i:], "::=") {
		return nil, false
	}
	for _, kw := range []string{"ifeq", "ifneq", "ifdef", "ifndef", "else", "endif", "include", "export", "override", "unexport", "vpath"} {
		if trimmed == kw || strings.HasPrefix(trimmed, kw+" ") || strings.HasPrefix(trimmed, kw+"\t") {
			return nil, false
		}
	}
	names := strings.Fields(trimmed[:i])
	return names, len(names) > 0
}

// parseMarker は、印の候補の行を読みます。区分の語彙の外は errVocab、形が違えば errShape です。
func parseMarker(file string, l makedecl.Line, trimmed string) (*marker, error) {
	m := markerRe.FindStringSubmatch(trimmed)
	if m == nil {
		return nil, xerrors.Wrapf(errShape, "%s:%d: 印の形は `# host(<道具>): <区分>[,<区分>] — <理由>`", file, l.No)
	}
	cats := strings.Split(m[2], ",")
	for _, c := range cats {
		if _, ok := categories[c]; !ok {
			return nil, xerrors.Wrapf(errVocab, "%s:%d: %q", file, l.No, c)
		}
	}
	return &marker{File: file, Line: l.No, Tool: m[1], Categories: cats}, nil
}
