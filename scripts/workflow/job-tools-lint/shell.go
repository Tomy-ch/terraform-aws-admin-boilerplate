package main

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"

	"scripts/lib/shcall"
	"scripts/lib/xerrors"
)

// shCall は、shell のコマンドの位置の1つの起動です。Words は引数を含む語の並びで、Literal[i] は Words[i] が字面で決まる
// （変数・コマンド置換・算術を含まない）かを表します。Assigns は起動の前置きの代入です。Line は src の中の行（1始まり）。
type shCall struct {
	Words   []string
	Literal []bool
	// Prefix[i] は、Words[i] の先頭の、字面で決まる部分です（Literal[i] なら Words[i] と同じ）。
	Prefix []string
	// Params[i] は、Words[i] がちょうど1つの位置引数か特殊な引数（$0・$1・"$@" など）なら、その名前です。
	Params []string
	// Subst[i] は、Words[i] が引用の無い1つのコマンド置換（$(...)）かを表します。展開の結果は語に分かれる。
	Subst []bool
	// Raw[i] は、Words[i] の引用と展開を残した原文です。字面で決まらない語どうし（"$d/x"）が同じかを比べるのに使う。
	Raw     []string
	Assigns map[string]string
	// AssignPrefix は、Assigns の値の先頭の、字面で決まる部分です（PATH="/x/tmp/bin:$PATH" の /x/tmp/bin:）。
	AssignPrefix map[string]string
	Line         int
}

// Name は、起動するコマンドの名前です。字面で決まらなければ空です。
func (c shCall) Name() string {
	if len(c.Words) == 0 || !c.Literal[0] {
		return ""
	}
	return c.Words[0]
}

// parseCalls は、src を bash として読み、コマンドの位置の起動をすべて返します。パイプの両辺、&&・||・; の後、case の枝、
// 関数の本文、コマンド置換・プロセス置換の中を含みます。echo の引数などの語の中の文字列は、起動に数えません。
func parseCalls(src string) ([]shCall, error) {
	parsed, err := shcall.Parse(src, syntax.LangBash)
	if err != nil {
		return nil, err
	}
	calls := make([]shCall, 0, len(parsed))
	for _, p := range parsed {
		c := shCall{
			Words: p.Words, Literal: p.Literal, Prefix: p.Prefix, Params: p.Params,
			Assigns: p.Assigns, AssignPrefix: p.AssignPrefix, Line: p.Line,
		}
		for _, w := range p.Nodes {
			c.Subst = append(c.Subst, len(w.Parts) == 1 && envUnsetSubst(w.Parts[0]))
			c.Raw = append(c.Raw, wordRaw(w))
		}
		calls = append(calls, c)
	}

	return calls, nil
}

// wordRaw は、語を shell の原文として書き戻します。書き戻せなければ空です。
func wordRaw(w *syntax.Word) string {
	var b strings.Builder
	if err := syntax.NewPrinter().Print(&b, w); err != nil {
		return ""
	}
	return b.String()
}

// envUnsetScript は、env の出力から AWS_ の名前の並びを env の -u の並びに書き換える sed の本文です
// （.makefiles/terraform/gates.mk の AWS_ENV_UNSET と同じ字面）。
const envUnsetScript = `s/^\(AWS_[A-Za-z0-9_]*\)=.*/-u \1/p`

// envUnsetSubst は、語の部分が $(env | sed -n 's/^\(<名前>\)=.*/-u \1/p') の形（env の -u の並びに展開する）かを
// 返します。.makefiles/terraform/gates.mk の AWS_ENV_UNSET の形で、ほかの置換は env の語として読めない。
func envUnsetSubst(p syntax.WordPart) bool {
	cs, ok := p.(*syntax.CmdSubst)
	if !ok || len(cs.Stmts) != 1 {
		return false
	}
	bc, ok := cs.Stmts[0].Cmd.(*syntax.BinaryCmd)
	if !ok || bc.Op != syntax.Pipe {
		return false
	}
	left, ok := bc.X.Cmd.(*syntax.CallExpr)
	if !ok || len(left.Args) != 1 || len(left.Assigns) > 0 {
		return false
	}
	if v, lit := shcall.WordLiteral(left.Args[0]); !lit || v != "env" {
		return false
	}
	right, ok := bc.Y.Cmd.(*syntax.CallExpr)
	if !ok || len(right.Args) != 3 || len(right.Assigns) > 0 {
		return false
	}
	var words []string
	for _, a := range right.Args {
		v, lit := shcall.WordLiteral(a)
		if !lit {
			return false
		}
		words = append(words, v)
	}
	return words[0] == "sed" && words[1] == "-n" && words[2] == envUnsetScript
}

// from は、i 番目の語から後ろを、同じ前置きの代入の起動にします。
func (c shCall) from(i int) shCall {
	out := shCall{Assigns: c.Assigns, AssignPrefix: c.AssignPrefix, Line: c.Line}
	out.Words = c.Words[i:]
	out.Literal = c.Literal[i:]
	out.Prefix = c.Prefix[i:]
	out.Params = c.Params[i:]
	if len(c.Subst) >= len(c.Words) {
		out.Subst = c.Subst[i:]
	} else {
		out.Subst = make([]bool, len(out.Words))
	}
	if len(c.Raw) >= len(c.Words) {
		out.Raw = c.Raw[i:]
	} else {
		out.Raw = make([]string, len(out.Words))
	}
	return out
}

// envAssign は、env の引数の NAME=値 の形です。
var envAssign = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// unwrapCall は、後ろのコマンドを起動する前置き（exec・command・env）を外した起動を返します。wrapped は、外した前置きの
// 名前です（env は env 自身の起動の要求になる）。command -v などの問い合わせの形は外さない。env の字面で決まらない語は、
// 引用の無いコマンド置換（$(env | sed ...) が -u の並びに展開する形）だけを option として読み飛ばし、ほかは落とす。
func unwrapCall(c shCall) (out shCall, wrapped []string, err error) {
	out, wrapped, _, err = unwrapCallEnv(c)
	return out, wrapped, err
}

// unwrapCallEnv は unwrapCall と同じで、env を写せない形で変えたか（env -i、-u の並びに展開する置換）も返します。
func unwrapCallEnv(c shCall) (out shCall, wrapped []string, cleared bool, err error) {
	for {
		switch c.Name() {
		case "exec":
			if len(c.Words) < 2 {
				return c, wrapped, cleared, nil
			}
			wrapped = append(wrapped, "exec")
			c = c.from(1)
		case "command":
			next, ok, err := unwrapCommand(c)
			if !ok {
				return c, wrapped, cleared, err
			}
			wrapped = append(wrapped, "command")
			c = next
		case "env":
			wrapped = append(wrapped, "env")
			next, rest, envCleared, err := unwrapEnv(c)
			cleared = cleared || envCleared
			if !rest {
				return next, wrapped, cleared, err
			}
			c = next
		default:
			return c, wrapped, cleared, nil
		}
	}
}

// unwrapCommand は、command の起動 c から、command [-p] [--] の後ろのコマンドの起動を返します。ok は外したかで、command -v・
// -V（起動先の問い合わせで、起動しない）と、後ろにコマンドの無い形と、読めない option の形では false（読めない option は
// err も返す）。
func unwrapCommand(c shCall) (next shCall, ok bool, err error) {
	i := 1
	for i < len(c.Words) && (c.Words[i] == "-p" || c.Words[i] == "--") {
		i++
	}
	if isCommandQuery(c) || i == len(c.Words) {
		return c, false, nil
	}
	if strings.HasPrefix(c.Words[i], "-") {
		return c, false, xerrors.Wrapf(shcall.ErrShell, "command の option %s は読めません", c.Words[i])
	}
	return c.from(i), true, nil
}

// unwrapEnv は、env の起動 c の option と代入を読み、後ろのコマンドの起動を、代入を前置きの代入に足して返します。rest は
// 後ろにコマンドがあるかで、無ければ next は空の起動、読めない語があれば next は c で err も返す。cleared は、env を写せない
// 形で変えたか（env -i、-u の並びに展開する置換）です。
func unwrapEnv(c shCall) (next shCall, rest, cleared bool, err error) {
	assigns, prefixes := map[string]string{}, map[string]string{}
	for k, v := range c.Assigns {
		assigns[k], prefixes[k] = v, c.AssignPrefix[k]
	}
	i := 1
	for ; i < len(c.Words); i++ {
		stop, wordCleared, wordErr := envWord(c, i, assigns, prefixes)
		cleared = cleared || wordCleared
		if wordErr != nil {
			return c, false, cleared, wordErr
		}
		if stop {
			break
		}
	}
	if i == len(c.Words) {
		return shCall{}, false, cleared, nil
	}
	next = c.from(i)
	next.Assigns, next.AssignPrefix = assigns, prefixes
	return next, true, cleared, nil
}

// envWord は、env の起動 c の i 番目の語を読み、代入なら assigns と prefixes に足します。stop は、その語が後ろのコマンドの
// 始まりかで、cleared は、その語が env を写せない形で変えるかです。読めない語は誤り。
func envWord(c shCall, i int, assigns, prefixes map[string]string) (stop, cleared bool, err error) {
	switch {
	case !c.Literal[i] && i < len(c.Subst) && c.Subst[i]:
		// -u の並びで変数を消す。どれを消すかは env に依るので、後ろの make の env は写せない。
		return false, true, nil
	case !c.Literal[i] && envAssign.MatchString(c.Prefix[i]):
		name, prefix, _ := strings.Cut(c.Prefix[i], "=")
		assigns[name], prefixes[name] = shcall.DynamicValue, prefix
	case !c.Literal[i]:
		return false, false, xerrors.Wrapf(shcall.ErrShell, "env の語 %d が、option・代入・コマンドのどれか字面で決まりません", i)
	case envAssign.MatchString(c.Words[i]):
		name, value, _ := strings.Cut(c.Words[i], "=")
		assigns[name], prefixes[name] = value, value
	case c.Words[i] == "-i":
		return false, true, nil
	case strings.HasPrefix(c.Words[i], "-"):
		return false, false, xerrors.Wrapf(shcall.ErrShell, "env の option %s は読めません", c.Words[i])
	default:
		return true, false, nil
	}
	return false, false, nil
}

// isCommandQuery は、command -v・-V（起動先の問い合わせ）の形かを返します。
func isCommandQuery(c shCall) bool {
	if c.Name() != "command" {
		return false
	}
	for _, w := range c.Words[1:] {
		switch w {
		case "-v", "-V":
			return true
		case "-p":
			continue
		}
		return false
	}
	return false
}

// queryWords は、$(shell ...) の問い合わせが、1つの単純な起動（パイプ・列・置換を持たず、語がすべて字面で決まり、
// リダイレクトは 2>/dev/null だけ）なら、その語を返します。記録の役と収集の側が同じ判定を使う。
func queryWords(cmd string) ([]string, bool) {
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(cmd), "")
	if err != nil || len(f.Stmts) != 1 {
		return nil, false
	}
	st := f.Stmts[0]
	if st.Negated || st.Background || st.Coprocess {
		return nil, false
	}
	if !onlyStderrToDevNull(st.Redirs) {
		return nil, false
	}
	ce, ok := st.Cmd.(*syntax.CallExpr)
	if !ok || len(ce.Assigns) > 0 || len(ce.Args) == 0 {
		return nil, false
	}
	words := make([]string, 0, len(ce.Args))
	for _, w := range ce.Args {
		v, ok := shcall.WordLiteral(w)
		if !ok || strings.Contains(v, "$PWD") {
			return nil, false
		}
		words = append(words, v)
	}
	return words, true
}

// onlyStderrToDevNull は、リダイレクトがすべて 2>/dev/null（宛先が字面で決まるもの）かを返します。
func onlyStderrToDevNull(redirs []*syntax.Redirect) bool {
	for _, r := range redirs {
		if r.N == nil || r.N.Value != "2" || r.Op != syntax.RdrOut || r.Word == nil {
			return false
		}
		if w, ok := shcall.WordLiteral(r.Word); !ok || w != "/dev/null" {
			return false
		}
	}
	return true
}
