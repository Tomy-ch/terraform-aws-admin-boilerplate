package agentrules

import (
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
)

// Arg は、引用を外した argv の1語。Literal は、語が字面で決まる（変数・コマンド置換・算術を含まない）かで、Prefix は語の
// 先頭の字面で決まる部分（Literal なら Text と同じ）である。
type Arg struct {
	Text    string
	Literal bool
	Prefix  string
	// Single は、展開の後も1つの語に留まることが構文から決まるか（字面の語と、展開がすべて二重引用の中に在る語）。
	Single bool
}

// MatchContext は、行の条件が読む、コマンドが走る木の宣言。BranchesUnknown は、保護ブランチの宣言を読めなかったこと
// （その宣言を要る条件だけが決まらない）。
type MatchContext struct {
	Branches        branchdecl.Branches
	BranchesUnknown bool
}

// protected は、ref（`refs/heads/` を外して読む）が保護ブランチ（デプロイブランチか線の接頭辞で始まる名前）かと、宣言を
// 読めたかを返します。
func (c MatchContext) protected(ref string) (bool, bool) {
	if c.BranchesUnknown {
		return false, false
	}
	ref = strings.TrimPrefix(ref, "refs/heads/")
	if ref == "" {
		return false, true
	}
	for _, d := range c.Branches.DeployNames() {
		if ref == d {
			return true, true
		}
	}
	for _, p := range c.Branches.Lines.Prefixes() {
		if strings.HasPrefix(ref, p) {
			return true, true
		}
	}

	return false, true
}

// Matcher は、Pattern の後ろに課す条件。args は道具の名前の後ろのすべての語（global option を含む）で、hit は条件に
// 当たったか、known は判定に要る語がすべて字面で決まったかである。known が false なら行の Unknown が判定になる。
//
// 実装はこの package の中に閉じる（判定の種類を表の外で増やさない）。
type Matcher interface {
	match(args []Arg, ctx MatchContext) (hit, known bool)
}

// globalOptions は、道具ごとの、下位コマンドより前に置ける option。valued は次の語を値に取る（`=` の形は1語）。
var globalOptions = map[string]struct {
	valued map[string]bool
	flags  map[string]bool
}{
	"git": {
		valued: map[string]bool{"-C": true, "-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true, "--config-env": true},
		flags: map[string]bool{
			"--no-pager": true, "-p": true, "--paginate": true, "-P": true, "--bare": true, "--literal-pathspecs": true,
			"--no-replace-objects": true, "--no-optional-locks": true, "--exec-path": true,
		},
	},
	"gh":        {valued: map[string]bool{"-R": true, "--repo": true}},
	"terraform": {flags: map[string]bool{"-help": true, "-version": true}},
	"aws": {
		valued: map[string]bool{
			"--profile": true, "--region": true, "--output": true, "--query": true, "--endpoint-url": true, "--ca-bundle": true,
			"--cli-read-timeout": true, "--cli-connect-timeout": true, "--color": true, "--cli-binary-format": true,
		},
		flags: map[string]bool{
			"--debug": true, "--no-verify-ssl": true, "--no-paginate": true, "--no-sign-request": true, "--no-cli-pager": true,
			"--cli-auto-prompt": true, "--no-cli-auto-prompt": true,
		},
	},
}

// StripGlobals は、道具 tool の argv（道具の名前の後ろ）から、先頭に並ぶ global option とその値を除いた並びを返します。
// `-chdir=<dir>` のような `=` の形と、`-C<dir>` のように値を付けた1文字の option も除く。ok は、除いた語がすべて字面で
// 決まったかである（字面で決まらない語は option か下位コマンドかを決められないので、そこで止める）。
func StripGlobals(tool string, args []Arg) (rest []Arg, ok bool) {
	g := globalOptions[tool]
	i := 0
	for i < len(args) {
		a := args[i]
		if !a.Literal {
			return args[i:], false
		}
		name, _, hasValue := strings.Cut(a.Text, "=")
		switch {
		case g.valued[name] && !hasValue:
			i += 2
		case g.valued[name], g.flags[name], tool == "terraform" && name == "-chdir":
			i++
		case len(a.Text) > 2 && a.Text[0] == '-' && a.Text[1] != '-' && g.valued[a.Text[:2]]:
			i++
		default:
			return args[i:], true
		}
	}

	return nil, true
}

// pairs は、規則の中身 X ごとに `X` と `X *` の対を返します。
func pairs(specs ...string) []string {
	out := make([]string, 0, 2*len(specs))
	for _, s := range specs {
		out = append(out, s, s+" *")
	}

	return out
}

// literalTexts は、args がすべて字面で決まるかと、その語の並びを返します。
func literalTexts(args []Arg) ([]string, bool) {
	out := make([]string, 0, len(args))
	for _, a := range args {
		if !a.Literal {
			return nil, false
		}
		out = append(out, a.Text)
	}

	return out, true
}

// anyFlag は、names のどれかの option（`=` で値を付けた形も）を持てば当たる条件。
type anyFlag struct {
	names []string
}

func (m anyFlag) match(args []Arg, _ MatchContext) (bool, bool) {
	known := true
	for _, a := range args {
		text := a.Text
		if !a.Literal {
			// `-name="$X"` のように名前と = が字面で決まり、展開の後も1語に留まる語は、名前だけで当てる。
			if !a.Single || !strings.Contains(a.Prefix, "=") {
				known = false

				continue
			}
			text = a.Prefix
		}
		name, _, _ := strings.Cut(text, "=")
		for _, n := range m.names {
			if name == n {
				return true, true
			}
		}
	}

	return false, known
}

// pushKind は、gitPushMatcher が見るものの種類。
type pushKind int

const (
	pushForce pushKind = iota
	pushProtected
	pushTag
)

// gitPush は、git push の引数を読んだもの。
type gitPush struct {
	flags    []string
	remote   string
	refspecs []string
	delete   bool
}

// pushValued は、git push の、次の語を値に取る option。
var pushValued = map[string]bool{"--repo": true, "-o": true, "--push-option": true, "--receive-pack": true, "--exec": true}

// parsePush は、git の global option を除いた argv（先頭が push）を、option・remote・refspec に分けます。
// ok は、読むのに要る語がすべて字面で決まったかである。
func parsePush(args []Arg) (gitPush, bool) {
	rest, ok := StripGlobals("git", args)
	if !ok || len(rest) == 0 {
		return gitPush{}, ok
	}
	words, ok := literalTexts(rest[1:])
	if !ok {
		return gitPush{}, false
	}
	p, positional := splitPushWords(words)
	if len(positional) > 0 {
		p.remote = positional[0]
		p.refspecs = positional[1:]
	}

	return p, true
}

// splitPushWords は、git push の push の後ろの語を、option（p.flags と p.delete）と位置の引数に分けます。
func splitPushWords(words []string) (gitPush, []string) {
	var p gitPush
	var positional []string
	for i := 0; i < len(words); i++ {
		word := words[i]
		switch {
		case word == "--":
			positional = append(positional, words[i+1:]...)
			i = len(words)
		case pushValued[word]:
			i++
		case len(word) > 2 && word[0] == '-' && word[1] != '-':
			flag, takesNext := pushShortFlag(word)
			if flag != "" {
				p.flags = append(p.flags, flag)
			}
			if takesNext {
				i++
			}
		case strings.HasPrefix(word, "-") && word != "-":
			p.flags = append(p.flags, word)
			p.delete = p.delete || word == "--delete" || word == "-d"
		default:
			positional = append(positional, word)
		}
	}

	return p, positional
}

// pushShortFlag は、まとめた1文字の option の語（`-uo` など）から、値を取る o より前の文字の option と、o が最後の文字で
// 次の語がその値になるかを返します。o より前に文字が無ければ option は空。
func pushShortFlag(word string) (string, bool) {
	letters := word[1:]
	takesNext := false
	if j := strings.IndexByte(letters, 'o'); j >= 0 {
		takesNext = j == len(letters)-1
		letters = letters[:j]
	}
	if letters == "" {
		return "", takesNext
	}

	return "-" + letters, takesNext
}

// gitPushMatcher は、git push の力ずくの更新・保護ブランチ・tag を見る条件。
type gitPushMatcher struct {
	kind pushKind
}

func (m gitPushMatcher) match(args []Arg, ctx MatchContext) (bool, bool) {
	p, ok := parsePush(args)
	if !ok {
		return false, false
	}
	switch m.kind {
	case pushForce:
		return pushForceHit(p), true
	case pushProtected:
		return pushProtectedHit(p, ctx)
	case pushTag:
		return pushTagHit(p), true
	}

	return false, true
}

// tagRefPrefix は、tag の ref の接頭辞。
const tagRefPrefix = "refs/tags/"

// pushForceHit は、git push が力ずくの更新（`--force` の類・まとめた1文字の option の f・`+` の refspec）かを返します。
func pushForceHit(p gitPush) bool {
	for _, f := range p.flags {
		name, _, _ := strings.Cut(f, "=")
		switch {
		case name == "--force", name == "-f", name == "--force-with-lease", name == "--force-if-includes", name == "--mirror":
			return true
		case !strings.HasPrefix(f, "--") && strings.Contains(f[1:], "f"):
			return true
		}
	}
	for _, r := range p.refspecs {
		if strings.HasPrefix(r, "+") {
			return true
		}
	}

	return false
}

// pushProtectedHit は、git push の refspec の宛先に保護ブランチが在るかを返します。宣言を読めなければ known が false。
func pushProtectedHit(p gitPush, ctx MatchContext) (bool, bool) {
	for _, r := range p.refspecs {
		dst := strings.TrimPrefix(r, "+")
		if _, after, found := strings.Cut(dst, ":"); found {
			dst = after
		}
		if hit, known := ctx.protected(dst); !known || hit {
			return hit, known
		}
	}

	return false, true
}

// pushTagHit は、git push が tag を送るか（`--tags`・`--follow-tags`、`tag <名前>`、版の形か refs/tags/ の refspec）を
// 返します。
func pushTagHit(p gitPush) bool {
	for _, f := range p.flags {
		if f == "--tags" || f == "--follow-tags" {
			return true
		}
	}
	for i, r := range p.refspecs {
		if r == "tag" && i+1 < len(p.refspecs) {
			return true
		}
		if tagRefspec(r) {
			return true
		}
	}

	return false
}

// tagRefspec は、refspec の送り元か宛先のどちらかが、版の形か refs/tags/ の ref かを返します。
func tagRefspec(r string) bool {
	for _, part := range strings.Split(strings.TrimPrefix(r, "+"), ":") {
		if _, isVersion := branchdecl.ParseVersion(strings.TrimPrefix(part, tagRefPrefix)); isVersion || strings.HasPrefix(part, tagRefPrefix) {
			return true
		}
	}

	return false
}

// gitPullRebase は、git pull の rebase（`--rebase`・`-r`・`--rebase=<false でない値>`）を見る条件。
type gitPullRebase struct{}

func (gitPullRebase) match(args []Arg, _ MatchContext) (bool, bool) {
	rest, ok := StripGlobals("git", args)
	if !ok {
		return false, false
	}
	known := true
	for _, a := range rest {
		switch {
		case !a.Literal:
			known = false
		case a.Text == "--rebase", a.Text == "-r":
			return true, true
		case strings.HasPrefix(a.Text, "--rebase=") && a.Text != "--rebase=false":
			return true, true
		}
	}

	return false, known
}

// commitValuedLong と commitValuedShort は、git commit の、次の語を値に取る option。
var (
	commitValuedLong = map[string]bool{
		"--message": true, "--file": true, "--reuse-message": true, "--reedit-message": true, "--author": true,
		"--date": true, "--fixup": true, "--squash": true, "--template": true, "--cleanup": true, "--trailer": true,
		"--pathspec-from-file": true,
	}
	commitValuedShort = "mFCct"
)

// gitAmend は、git commit の `--amend` を、option の値の位置と区別して見る条件。
type gitAmend struct{}

func (gitAmend) match(args []Arg, _ MatchContext) (bool, bool) {
	rest, ok := StripGlobals("git", args)
	if !ok {
		return false, false
	}
	for i := 1; i < len(rest); i++ {
		a := rest[i]
		if !a.Literal {
			return false, false
		}
		switch {
		case a.Text == "--":
			return false, true
		case a.Text == "--amend":
			return true, true
		case commitValuedLong[a.Text]:
			i++
		case len(a.Text) > 1 && a.Text[0] == '-' && a.Text[1] != '-' && commitShortTakesNext(a.Text):
			i++
		}
	}

	return false, true
}

// commitShortTakesNext は、まとめた1文字の option の語で、値を取る最初の文字が最後に在り、次の語がその値になるかを返します。
func commitShortTakesNext(text string) bool {
	for j := 1; j < len(text); j++ {
		if strings.IndexByte(commitValuedShort, text[j]) >= 0 {
			return j == len(text)-1
		}
	}

	return false
}

// gitSwitchProtected は、保護ブランチへの切り替え（`git switch`・`git checkout`・`git worktree add`）を見る条件。
//
// 作る branch の名前（`-c`・`-C`・`-b`・`-B`）が保護の形なら当たる。作らないときは、切り替える先が保護ブランチなら
// 当たる。`git checkout` は path の復元と同じ綴りを持つので、`--` が在るか位置の引数が2つ以上なら切り替えと読まない。
type gitSwitchProtected struct{}

func (gitSwitchProtected) match(args []Arg, ctx MatchContext) (bool, bool) {
	sub, tail, decided, ok := switchTail(args)
	if decided {
		return false, ok
	}
	words, ok := literalTexts(tail)
	if !ok {
		return false, false
	}
	w, hit, known := scanSwitchWords(sub, words, ctx)
	switch {
	case !known || hit:
		return hit, known
	case w.created:
		return false, true
	}

	return switchDestination(sub, w, ctx)
}

// switchWords は、git switch・checkout・worktree add の語を読んだもの。
type switchWords struct {
	created    bool
	dashdash   bool
	positional []string
}

// switchTail は、global option を除いた argv から、下位コマンドと、その後ろの読む語（worktree なら add の後ろ）を返します。
// decided は、語を読まずに判定が決まった（当たらない）ことで、そのとき ok はその判定の known である。
func switchTail(args []Arg) (sub string, tail []Arg, decided, ok bool) {
	rest, ok := StripGlobals("git", args)
	if !ok || len(rest) == 0 {
		return "", nil, true, ok
	}
	if !rest[0].Literal {
		return "", nil, true, false
	}
	sub, tail = rest[0].Text, rest[1:]
	if sub != "worktree" {
		return sub, tail, false, true
	}
	if len(tail) == 0 || !tail[0].Literal {
		return sub, nil, true, len(tail) == 0
	}
	if tail[0].Text != "add" {
		return sub, nil, true, true
	}

	return sub, tail[1:], false, true
}

// switchCreates は、作る branch の名前を値に取る option。
var switchCreates = map[string]bool{"-c": true, "-C": true, "--create": true, "--force-create": true, "-b": true, "-B": true, "--orphan": true}

// scanSwitchWords は、語を読み、作る branch の名前が保護の形なら hit を返します。宣言を読めなければ known が false。
func scanSwitchWords(sub string, words []string, ctx MatchContext) (switchWords, bool, bool) {
	var w switchWords
	for i := 0; i < len(words); i++ {
		word := words[i]
		name, value, hasValue := strings.Cut(word, "=")
		switch {
		case word == "--":
			w.dashdash = true
			i = len(words)
		case switchCreates[name]:
			w.created = true
			if !hasValue && i+1 < len(words) {
				i++
				value = words[i]
			}
			if hit, known := ctx.protected(value); !known || hit {
				return w, hit, known
			}
		case sub == "worktree" && word == "--reason":
			i++
		case strings.HasPrefix(word, "-"):
		default:
			w.positional = append(w.positional, word)
		}
	}

	return w, false, true
}

// switchDestination は、branch を作らないときの切り替える先が保護ブランチかを返します。`git checkout` は、`--` が在るか
// 位置の引数が2つ以上なら path の復元と読み、当てない。
func switchDestination(sub string, w switchWords, ctx MatchContext) (bool, bool) {
	switch {
	case sub == "switch" && len(w.positional) > 0:
		return ctx.protected(w.positional[0])
	case sub == "checkout" && !w.dashdash && len(w.positional) == 1:
		return ctx.protected(w.positional[0])
	case sub == "worktree" && len(w.positional) > 1:
		return ctx.protected(w.positional[1])
	default:
		return false, true
	}
}

// ghAPI は、gh api の引数を読んだもの。
type ghAPI struct {
	method   string
	endpoint string
	fields   map[string]string
	// opaque は、値を字面で読めない入力（`--input`、`@<file>` の値）を持つか。
	opaque bool
}

// rawFieldFlag は、gh api の、値を字面のまま送る field の長い option。
const rawFieldFlag = "--raw-field"

// ghValued は、gh api の、次の語を値に取る option。
var ghValued = map[string]bool{
	"-X": true, "--method": true, "-f": true, rawFieldFlag: true, "-F": true, "--field": true, "-H": true, "--header": true,
	"--input": true, "-q": true, "--jq": true, "-t": true, "--template": true, "--hostname": true, "-p": true,
	"--preview": true, "--cache": true,
}

// parseGHAPI は、gh の global option を除いた argv（先頭が api）を読みます。method は明示が無ければ、field か
// `--input` が在れば POST、無ければ GET とする。ok は、method・endpoint・field の値が字面で決まったかである。
func parseGHAPI(args []Arg) (ghAPI, bool) {
	rest, ok := StripGlobals("gh", args)
	if !ok || len(rest) == 0 {
		return ghAPI{}, false
	}
	words, ok := literalTexts(rest[1:])
	if !ok {
		return ghAPI{}, false
	}
	p := ghAPI{fields: map[string]string{}}
	hasBody := false
	for i := 0; i < len(words); i++ {
		word := words[i]
		name, value, hasValue := ghOption(word)
		if !ghValued[name] {
			p.setEndpoint(word)

			continue
		}
		if !hasValue {
			if i+1 >= len(words) {
				return ghAPI{}, false
			}
			i++
			value = words[i]
		}
		hasBody = p.apply(name, value) || hasBody
	}
	if p.method == "" {
		p.method = defaultMethod(hasBody)
	}

	return p, p.endpoint != ""
}

// setEndpoint は、option でない最初の語を endpoint にします。
func (p *ghAPI) setEndpoint(word string) {
	if !strings.HasPrefix(word, "-") && p.endpoint == "" {
		p.endpoint = word
	}
}

// defaultMethod は、method の明示が無いときの method（本文が在れば POST、無ければ GET）を返します。
func defaultMethod(hasBody bool) string {
	if hasBody {
		return "POST"
	}

	return "GET"
}

// ghOption は、gh api の語を、option の名前と、同じ語に付いた値（`--name=value`・`-Xvalue`）に分けます。option でない語は
// 語そのものを名前として返す。
func ghOption(word string) (name, value string, hasValue bool) {
	switch {
	case strings.HasPrefix(word, "--"):
		return strings.Cut(word, "=")
	case len(word) > 2 && word[0] == '-' && ghValued[word[:2]]:
		return word[:2], word[2:], true
	default:
		return word, "", false
	}
}

// apply は、値を取る option の name と値を p に写し、本文（field か `--input`）を持つ option かを返します。
func (p *ghAPI) apply(name, value string) bool {
	switch name {
	case "-X", "--method":
		p.method = strings.ToUpper(value)
	case "-f", rawFieldFlag, "-F", "--field":
		k, v, _ := strings.Cut(value, "=")
		if strings.HasPrefix(v, "@") && name != "-f" && name != rawFieldFlag {
			p.opaque = true
		}
		p.fields[k] = v

		return true
	case "--input":
		p.opaque = true

		return true
	}

	return false
}

// apiPath は、endpoint を、先頭の `/` と query を外して、`repos/<owner>/<repo>/` の後ろの段に分けます。repo は、
// endpoint が `repos/<owner>/<repo>` で始まるかである。
func apiPath(endpoint string) (segments []string, repo bool) {
	endpoint, _, _ = strings.Cut(strings.TrimPrefix(endpoint, "/"), "?")
	parts := strings.Split(strings.TrimSuffix(endpoint, "/"), "/")
	if len(parts) >= 3 && parts[0] == "repos" {
		return parts[3:], true
	}

	return parts, false
}

// readMethods は、書き込まない HTTP の method。
var readMethods = map[string]bool{"GET": true, "HEAD": true, "OPTIONS": true}

// ghAPIWrite は、gh api の REST で、所有者が行う書き込みを見る条件。
type ghAPIWrite struct{}

func (ghAPIWrite) match(args []Arg, ctx MatchContext) (bool, bool) {
	p, ok := parseGHAPI(args)
	if !ok {
		return false, false
	}
	if p.endpoint == "graphql" || readMethods[p.method] {
		return false, true
	}
	segs, repo := apiPath(p.endpoint)
	if !repo {
		return false, true
	}

	return restWrite(segs, p, ctx)
}

// restWrite は、`repos/<owner>/<repo>/` の後ろの段 segs への書き込みが、所有者が行う書き込みかを返します。リソースの名前は
// 決まった位置で照らし、ref の名前と path（`contents/...` ほか）の中の語には当てない。
func restWrite(segs []string, p ghAPI, ctx MatchContext) (bool, bool) {
	switch segAt(segs, 0) {
	case "", "rulesets", "environments", "private-vulnerability-reporting", "releases", "dispatches":
		return true, true
	case "dependabot", "codespaces":
		return segAt(segs, 1) == "secrets", true
	case "actions":
		return actionsWrite(segs), true
	case "branches":
		return len(segs) >= 3 && slices.Contains(segs[2:], "protection"), true
	case "git":
		return gitRefsWrite(segs, p, ctx)
	}

	return false, true
}

// segAt は、segs の i 番目の段を返します。無ければ空。
func segAt(segs []string, i int) string {
	if i < len(segs) {
		return segs[i]
	}

	return ""
}

// actionsWrite は、`actions/` の下への書き込みが、所有者が行う書き込み（secret・variable・権限、workflow の起動と有効・
// 無効）かを返します。
func actionsWrite(segs []string) bool {
	switch segAt(segs, 1) {
	case "secrets", "variables", "permissions":
		return true
	case "workflows":
		op := segAt(segs, 3)

		return op == "dispatches" || op == "enable" || op == "disable"
	}

	return false
}

// gitRefsWrite は、`git/` の下への書き込みが、tag か保護 ref の作成・更新・削除かを返します。作る ref の名前が字面で
// 決まらなければ known が false。
func gitRefsWrite(segs []string, p ghAPI, ctx MatchContext) (bool, bool) {
	if segAt(segs, 1) != "refs" {
		return false, true
	}
	switch segAt(segs, 2) {
	case "":
		if p.method != "POST" {
			return false, true
		}
		ref, has := p.fields["ref"]
		if !has || p.opaque {
			return false, false
		}
		if strings.HasPrefix(ref, tagRefPrefix) {
			return true, true
		}

		return ctx.protected(ref)
	case "tags":
		return true, true
	case "heads":
		if p.fields["force"] == "true" {
			return true, true
		}
		if len(segs) <= 3 {
			return ctx.protected("")
		}

		return ctx.protected(strings.Join(segs[3:], "/"))
	}

	return false, true
}

// ghGraphQLMutation は、gh api graphql の文書が mutation を持つかを見る条件。文書を字面で読めなければ known が false。
type ghGraphQLMutation struct{}

func (ghGraphQLMutation) match(args []Arg, _ MatchContext) (bool, bool) {
	p, ok := parseGHAPI(args)
	if !ok {
		return false, false
	}
	if p.endpoint != "graphql" {
		return false, true
	}
	query, has := p.fields["query"]
	if !has || p.opaque || strings.HasPrefix(query, "@") {
		return false, false
	}

	return graphqlHasMutation(query)
}

// graphqlHasMutation は、GraphQL の文書が mutation の操作の定義を持つかを返します。操作の種類は、最も外の段で定義が
// 始まる位置の語だけで読み、その後ろの操作の名前・fragment の名前と型の条件は種類として読まない。文字列とコメントの中は読まない。
// 閉じていない文字列を持つ文書は読めないので ok が false。
func graphqlHasMutation(doc string) (mutation, ok bool) {
	depth := 0
	start := true
	for i := 0; i < len(doc); i++ {
		c := doc[i]
		switch {
		case c == '#' || c == '"':
			end, closed := graphqlSkip(doc, i)
			if !closed {
				return false, false
			}
			i = end
		case strings.IndexByte("{}()", c) >= 0:
			depth, start = graphqlBracket(c, depth, start)
		case depth == 0 && isNameStart(c):
			j := graphqlNameEnd(doc, i)
			if start && doc[i:j] == "mutation" {
				return true, true
			}
			start = false
			i = j - 1
		}
	}

	return false, true
}

// graphqlBracket は、括弧 c の後の深さと、次の語が定義の始まりかを返します。開く括弧は定義の中に入り、最も外の段へ
// 戻る `}` は次の定義の始まりにする。
func graphqlBracket(c byte, depth int, start bool) (int, bool) {
	if c == '{' || c == '(' {
		return depth + 1, false
	}
	depth--

	return depth, start || c == '}' && depth == 0
}

// graphqlSkip は、doc の i から始まるコメント（`#`）・ブロック文字列（`"""`）・文字列（`"`）の最後の文字の位置を返します。
// 文字列が閉じていなければ closed が false。
func graphqlSkip(doc string, i int) (end int, closed bool) {
	switch {
	case doc[i] == '#':
		for i < len(doc) && doc[i] != '\n' {
			i++
		}

		return i, true
	case strings.HasPrefix(doc[i:], `"""`):
		e := blockStringEnd(doc, i+3)
		if e < 0 {
			return 0, false
		}

		return e + 2, true
	default:
		for i++; i < len(doc) && doc[i] != '"'; i++ {
			if doc[i] == '\\' {
				i++
			}
		}

		return i, i < len(doc)
	}
}

// graphqlNameEnd は、doc の i から始まる名前の直後の位置を返します。
func graphqlNameEnd(doc string, i int) int {
	for i < len(doc) && (isNameStart(doc[i]) || doc[i] >= '0' && doc[i] <= '9') {
		i++
	}

	return i
}

// blockStringEnd は、doc の from から、ブロック文字列を閉じる `"""` の始まりの位置を返します。`\"""` は閉じない。
// 無ければ -1。
func blockStringEnd(doc string, from int) int {
	for i := from; i+3 <= len(doc); i++ {
		switch {
		case strings.HasPrefix(doc[i:], `\"""`):
			i += 3
		case strings.HasPrefix(doc[i:], `"""`):
			return i
		}
	}

	return -1
}

// isNameStart は、c が GraphQL の名前の先頭に置ける文字かを返します。
func isNameStart(c byte) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// rtkOutside は、rtk の読み取りの5つの形（`git diff`・`git status`・`git log`・`ls`・`find`）の外を見る条件。
type rtkOutside struct{}

func (rtkOutside) match(args []Arg, _ MatchContext) (bool, bool) {
	if len(args) == 0 {
		return true, true
	}
	if !args[0].Literal {
		return false, false
	}
	switch args[0].Text {
	case "ls", "find":
		return false, true
	case "git":
		if len(args) < 2 {
			return true, true
		}
		if !args[1].Literal {
			return false, false
		}
		switch args[1].Text {
		case "diff", "status", "log":
			return false, true
		}
	}

	return true, true
}
