package agentrules

import (
	"strings"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
)

// Arg は、引用を外した argv の1語。Literal は、語が字面で決まる（変数・コマンド置換・算術を含まない）かである。
type Arg struct {
	Text    string
	Literal bool
}

// MatchContext は、行の条件が読む、コマンドが走る木の宣言。
type MatchContext struct {
	Branches branchdecl.Branches
}

// protected は、ref（`refs/heads/` を外して読む）が保護ブランチ（デプロイブランチか線の接頭辞で始まる名前）かを返します。
func (c MatchContext) protected(ref string) bool {
	ref = strings.TrimPrefix(ref, "refs/heads/")
	if ref == "" {
		return false
	}
	for _, d := range c.Branches.DeployNames() {
		if ref == d {
			return true
		}
	}
	for _, p := range c.Branches.Lines.Prefixes() {
		if strings.HasPrefix(ref, p) {
			return true
		}
	}

	return false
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
		if !a.Literal {
			known = false

			continue
		}
		name, _, _ := strings.Cut(a.Text, "=")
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
		case strings.HasPrefix(word, "-") && word != "-":
			p.flags = append(p.flags, word)
			if word == "--delete" || word == "-d" {
				p.delete = true
			}
		default:
			positional = append(positional, word)
		}
	}
	if len(positional) > 0 {
		p.remote = positional[0]
		p.refspecs = positional[1:]
	}

	return p, true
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
		for _, f := range p.flags {
			name, _, _ := strings.Cut(f, "=")
			switch {
			case name == "--force", name == "-f", name == "--force-with-lease", name == "--force-if-includes", name == "--mirror":
				return true, true
			case !strings.HasPrefix(f, "--") && strings.Contains(f[1:], "f"):
				return true, true
			}
		}
		for _, r := range p.refspecs {
			if strings.HasPrefix(r, "+") {
				return true, true
			}
		}
	case pushProtected:
		for _, r := range p.refspecs {
			dst := strings.TrimPrefix(r, "+")
			if _, after, found := strings.Cut(dst, ":"); found {
				dst = after
			}
			if ctx.protected(dst) {
				return true, true
			}
		}
	case pushTag:
		for _, f := range p.flags {
			if f == "--tags" || f == "--follow-tags" {
				return true, true
			}
		}
		for i, r := range p.refspecs {
			if r == "tag" && i+1 < len(p.refspecs) {
				return true, true
			}
			for _, part := range strings.Split(strings.TrimPrefix(r, "+"), ":") {
				if _, isVersion := branchdecl.ParseVersion(strings.TrimPrefix(part, "refs/tags/")); isVersion || strings.HasPrefix(part, "refs/tags/") {
					return true, true
				}
			}
		}
	}

	return false, true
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
		case len(a.Text) > 1 && a.Text[0] == '-' && a.Text[1] != '-':
			for j := 1; j < len(a.Text); j++ {
				if strings.IndexByte(commitValuedShort, a.Text[j]) >= 0 {
					if j == len(a.Text)-1 {
						i++
					}

					break
				}
			}
		}
	}

	return false, true
}

// gitSwitchProtected は、保護ブランチへの切り替え（`git switch`・`git checkout`・`git worktree add`）を見る条件。
//
// 作る branch の名前（`-c`・`-C`・`-b`・`-B`）が保護の形なら当たる。作らないときは、切り替える先が保護ブランチなら
// 当たる。`git checkout` は path の復元と同じ綴りを持つので、`--` が在るか位置の引数が2つ以上なら切り替えと読まない。
type gitSwitchProtected struct{}

func (gitSwitchProtected) match(args []Arg, ctx MatchContext) (bool, bool) {
	rest, ok := StripGlobals("git", args)
	if !ok || len(rest) == 0 {
		return false, ok
	}
	words, ok := literalTexts(rest)
	if !ok {
		return false, false
	}
	sub, words := words[0], words[1:]
	if sub == "worktree" {
		if len(words) == 0 || words[0] != "add" {
			return false, true
		}
		words = words[1:]
	}
	creates := map[string]bool{"-c": true, "-C": true, "--create": true, "--force-create": true, "-b": true, "-B": true, "--orphan": true}
	created := false
	dashdash := false
	var positional []string
	for i := 0; i < len(words); i++ {
		word := words[i]
		name, value, hasValue := strings.Cut(word, "=")
		switch {
		case word == "--":
			dashdash = true
			i = len(words)
		case creates[name]:
			created = true
			if !hasValue && i+1 < len(words) {
				i++
				value = words[i]
			}
			if ctx.protected(value) {
				return true, true
			}
		case sub == "worktree" && word == "--reason":
			i++
		case strings.HasPrefix(word, "-"):
		default:
			positional = append(positional, word)
		}
	}
	if created {
		return false, true
	}
	switch sub {
	case "switch":
		return len(positional) > 0 && ctx.protected(positional[0]), true
	case "checkout":
		return !dashdash && len(positional) == 1 && ctx.protected(positional[0]), true
	default:
		return len(positional) > 1 && ctx.protected(positional[1]), true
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

// ghValued は、gh api の、次の語を値に取る option。
var ghValued = map[string]bool{
	"-X": true, "--method": true, "-f": true, "--raw-field": true, "-F": true, "--field": true, "-H": true, "--header": true,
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
		name, value, hasValue := word, "", false
		switch {
		case strings.HasPrefix(word, "--"):
			name, value, hasValue = strings.Cut(word, "=")
		case len(word) > 2 && word[0] == '-' && ghValued[word[:2]]:
			name, value, hasValue = word[:2], word[2:], true
		}
		if !ghValued[name] {
			if !strings.HasPrefix(word, "-") && p.endpoint == "" {
				p.endpoint = word
			}

			continue
		}
		if !hasValue {
			if i+1 >= len(words) {
				return ghAPI{}, false
			}
			i++
			value = words[i]
		}
		switch name {
		case "-X", "--method":
			p.method = strings.ToUpper(value)
		case "-f", "--raw-field", "-F", "--field":
			hasBody = true
			k, v, _ := strings.Cut(value, "=")
			if strings.HasPrefix(v, "@") && name != "-f" && name != "--raw-field" {
				p.opaque = true
			}
			p.fields[k] = v
		case "--input":
			hasBody = true
			p.opaque = true
		}
	}
	if p.method == "" {
		p.method = "GET"
		if hasBody {
			p.method = "POST"
		}
	}

	return p, p.endpoint != ""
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

// ghAPIWrite は、gh api の REST で、所有者が行う書き込みを見る条件。
type ghAPIWrite struct{}

func (ghAPIWrite) match(args []Arg, ctx MatchContext) (bool, bool) {
	p, ok := parseGHAPI(args)
	if !ok {
		return false, false
	}
	if p.endpoint == "graphql" || p.method == "GET" {
		return false, true
	}
	segs, repo := apiPath(p.endpoint)
	if !repo {
		return false, true
	}
	if len(segs) == 0 {
		return true, true
	}
	joined := strings.Join(segs, "/")
	for _, s := range segs {
		switch s {
		case "rulesets", "environments", "secrets", "variables", "dispatches", "private-vulnerability-reporting", "releases":
			return true, true
		}
	}
	switch {
	case strings.HasPrefix(joined, "actions/permissions"),
		len(segs) == 4 && segs[0] == "actions" && segs[1] == "workflows" && (segs[3] == "enable" || segs[3] == "disable"),
		len(segs) >= 3 && segs[0] == "branches" && segs[2] == "protection":
		return true, true
	case joined == "git/refs" && p.method == "POST":
		ref, has := p.fields["ref"]
		if !has || p.opaque {
			return false, false
		}

		return ctx.protected(ref) || strings.HasPrefix(ref, "refs/tags/"), true
	case strings.HasPrefix(joined, "git/refs/tags/"):
		return true, true
	case strings.HasPrefix(joined, "git/refs/heads/"):
		return ctx.protected(strings.TrimPrefix(joined, "git/refs/heads/")) || p.fields["force"] == "true", true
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

	return graphqlHasMutation(query), true
}

// graphqlHasMutation は、GraphQL の文書が、最も外の段に mutation の操作の定義を持つかを返します。文字列とコメントの中は
// 読まない。
func graphqlHasMutation(doc string) bool {
	depth := 0
	for i := 0; i < len(doc); i++ {
		c := doc[i]
		switch {
		case c == '#':
			for i < len(doc) && doc[i] != '\n' {
				i++
			}
		case strings.HasPrefix(doc[i:], `"""`):
			end := strings.Index(doc[i+3:], `"""`)
			if end < 0 {
				return false
			}
			i += end + 5
		case c == '"':
			for i++; i < len(doc) && doc[i] != '"'; i++ {
				if doc[i] == '\\' {
					i++
				}
			}
		case c == '{' || c == '(':
			depth++
		case c == '}' || c == ')':
			depth--
		case depth == 0 && isNameStart(c):
			j := i
			for j < len(doc) && (isNameStart(doc[j]) || doc[j] >= '0' && doc[j] <= '9') {
				j++
			}
			if doc[i:j] == "mutation" {
				return true
			}
			i = j - 1
		}
	}

	return false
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
