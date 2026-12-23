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
	assignRe = regexp.MustCompile(`^(?:(?:export|override)[ \t]+)*([A-Za-z0-9_.]+)[ \t]*(?:\?|\+|::?|!)?=`)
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
	text   string
	owner  string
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
		if m := assignRe.FindStringSubmatch(trimmed); m != nil && !recipe && define == "" && slices.Contains(append([]string{"RUN_SCRIPT"}, hostPrefixes...), m[1]) {
			if f.Name != runnerFile {
				return fileScan{}, xerrors.Wrapf(errShape, "%s:%d: 前置き %s を %s の外で定義しています", f.Name, l.No, m[1], runnerFile)
			}
			continue
		}
		fs.count += len(countRe.FindAllString(l.Text, -1))
		if inlineBuildRe.MatchString(l.Text) {
			return fileScan{}, xerrors.Wrapf(errShape, "%s:%d: 前置きを通らずに道具をビルドしています", f.Name, l.No)
		}
		for _, c := range callRe.FindAllStringSubmatch(l.Text, -1) {
			tool := strings.TrimSpace(c[2])
			if !toolRe.MatchString(tool) {
				return fileScan{}, xerrors.Wrapf(errShape, "%s:%d: 道具の名前を字面で読めません", f.Name, l.No)
			}
			fs.calls = append(fs.calls, call{File: f.Name, Line: l.No, Prefix: c[1], Tool: tool, text: l.Text, owner: owner})
		}
	}
	return fs, nil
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
