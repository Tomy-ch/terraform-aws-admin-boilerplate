// Package checksdecl は、検査と path の対応の宣言（`.github/settings/checks.json`）を読む
// （ADR-0603 決定17・19・20）。複数の道具がこの宣言を読む。各々が読むと、
// 一方だけが読める宣言が生まれ、もう一方は黙って検査の対象を失う。
package checksdecl

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"scripts/lib/branchdecl"
	"scripts/lib/xerrors"
)

// File は、宣言のリポジトリ直下からの位置。
const File = ".github/settings/checks.json"

// 検査の scope（tree: 木だけで決まる検査、change: 変更の範囲で決まる検査、pr: 変更の外の状態で結果が変わり、Pull Request
// でだけ走らせる検査）と、走る base の役割。線の検証は pr の検査を待たない（ADR-0603 決定51）。
const (
	ScopeTree   = "tree"
	ScopeChange = "change"
	ScopePR     = "pr"

	BaseLine   = "line"
	BaseDeploy = "deploy"

	// SelectRemoval は、サンプルを取り除いた後の木を検査する検査を、path ではなく変更が取り除きに関わるかで選ぶ印
	// （ADR-0603 決定17）。
	SelectRemoval = "removal"
)

var (
	// ErrDecl は、宣言を読めないか、形が誤っていることを表す。
	ErrDecl = xerrors.New("検査の宣言を解釈できません")
	// ErrNoChecks は、宣言に検査が1つも無いことを表す（ADR-0702 決定13）。
	ErrNoChecks = xerrors.New("検査の宣言に検査がありません")

	nameRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	workflowRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*\.yaml$`)
	envRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

	declKeys = map[string]bool{
		"checks": true, "name": true, "workflow": true, "paths": true, "scope": true, "required": true, "plan_env": true,
		"bases": true, "contexts": true, "parts": true, "select": true, "removable": true,
	}
)

// Check は、検査1つの宣言。検査を呼ぶ workflow では、呼び出しの job の id が [CallerJob] の Name になる。
type Check struct {
	Name     string   `json:"name"`
	Workflow string   `json:"workflow"`
	Paths    []string `json:"paths"`
	Scope    string   `json:"scope"`
	Required *bool    `json:"required"`
	PlanEnv  string   `json:"plan_env,omitempty"`
	// Bases は、その検査が走る Pull Request の base の役割（line・deploy）。無ければ両方で走る。
	Bases []string `json:"bases,omitempty"`
	// Contexts は、plan_env を持つ検査が、その env のデプロイブランチの ruleset で直接 required とする context。
	Contexts []string `json:"contexts,omitempty"`
	// Parts は、検査の workflow が [SelectJob] で選び、step ごとに走らせる部分。持つ検査の Paths は、部分の Paths の和
	// （[UnionPaths]）に一致させる。
	Parts []Part `json:"parts,omitempty"`
	// Select は、paths に代わる選び方。値は [SelectRemoval] だけで、持つ検査は [Change.RemovalTouched] で走る。
	Select string `json:"select,omitempty"`
	// Removable は、この検査を宣言から外す Pull Request を gate が通してよい理由（ADR-0603 決定18）。無ければ通さない。gate は
	// base の宣言の値を読むので、印を足す Pull Request と外す Pull Request は分かれる。
	Removable Reason `json:"removable,omitempty"`
}

// Part は、検査の job の中の、自分の入力が変わったときだけ走る step の組1つ。Name は宣言の中で検査の名前とも他の部分の
// 名前とも重ならない。
type Part struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}

// Decl は宣言の全体。
type Decl struct {
	Checks []Check `json:"checks"`
}

// IsRequired は、gate の合否に数える検査かを返す。
func (c Check) IsRequired() bool { return c.Required != nil && *c.Required }

// Reason は、理由の1行。宣言に無ければ空。
type Reason string

// UnmarshalJSON は、前後に空白の無い、空でない1行だけを読みます。null も誤りにする —— 省いたのと同じに読むと、書いた印が
// 効かないことに、検査を外すときまで気付かない。
func (r *Reason) UnmarshalJSON(raw []byte) error {
	var s *string
	if err := json.Unmarshal(raw, &s); err != nil {
		return xerrors.Wrap(err, "理由")
	}
	if s == nil || *s == "" || *s != strings.TrimSpace(*s) || strings.ContainsAny(*s, "\r\n") {
		return xerrors.Newf("理由 %s は、前後に空白の無い、空でない1行にします", raw)
	}
	*r = Reason(*s)
	return nil
}

// Parse は宣言を読み、形を検める。未知のキー、欠けたキー、重複したキー、重複した名前、解釈できない path はどれも誤りとする。
// 読み飛ばすと、その検査が「走るべきでない」と判定されて gate が黙って範囲を縮める。
func Parse(raw []byte) (Decl, error) {
	if err := branchdecl.CheckKeys(raw, declKeys); err != nil {
		return Decl{}, xerrors.Wrapf(ErrDecl, "%v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var d Decl
	if err := dec.Decode(&d); err != nil {
		return Decl{}, xerrors.Wrapf(ErrDecl, "%v", err)
	}
	if dec.More() {
		return Decl{}, xerrors.Wrapf(ErrDecl, "宣言のあとに余分な値があります")
	}
	if len(d.Checks) == 0 {
		return Decl{}, ErrNoChecks
	}
	seen := map[string]bool{}
	for i, c := range d.Checks {
		at := func(format string, args ...any) error {
			return xerrors.Wrapf(ErrDecl, "checks[%d]（%s）: "+format, append([]any{i, c.Name}, args...)...)
		}
		switch {
		case !nameRe.MatchString(c.Name):
			return Decl{}, at("name は小文字・数字・ハイフンだけにします")
		case seen[c.Name]:
			return Decl{}, at("name が重複しています")
		case !workflowRe.MatchString(c.Workflow):
			return Decl{}, at("workflow は .github/workflows の下のファイル名（.yaml）にします")
		case c.Paths == nil:
			return Decl{}, at("paths がありません（常に走る検査は空の配列にします）")
		case c.Scope != ScopeTree && c.Scope != ScopeChange && c.Scope != ScopePR:
			return Decl{}, at("scope は %q・%q・%q のどれかにします", ScopeTree, ScopeChange, ScopePR)
		case c.Required == nil:
			return Decl{}, at("required がありません")
		case c.PlanEnv != "" && !envRe.MatchString(c.PlanEnv):
			return Decl{}, at("plan_env の形が誤っています")
		case (c.PlanEnv == "") != (len(c.Contexts) == 0):
			return Decl{}, at("contexts は plan_env を持つ検査にだけ、1つ以上置きます")
		case !validContexts(c.Contexts):
			return Decl{}, at("contexts は空でなく前後に空白の無い名前の、重複の無い配列にします")
		case c.Bases != nil && !validBases(c.Bases):
			return Decl{}, at("bases は %q と %q の重複の無い空でない配列にします", BaseLine, BaseDeploy)
		}
		if err := validSelect(c, at); err != nil {
			return Decl{}, err
		}
		for _, p := range c.Paths {
			if err := ValidateGlob(p); err != nil {
				return Decl{}, at("%v", err)
			}
		}
		if err := validParts(c, at); err != nil {
			return Decl{}, err
		}
		seen[c.Name] = true
	}
	if err := uniquePartNames(d, seen); err != nil {
		return Decl{}, err
	}
	return d, nil
}

// validSelect は、select を持つ検査 c の形を検めます。select の検査は、線の検証が絞らずに走らせる検査（scope が tree で
// required）に限る —— 線の検証に無い検査を規則で省くと、省いた変更で誰も走らせない。
func validSelect(c Check, at func(string, ...any) error) error {
	switch {
	case c.Select == "":
		return nil
	case c.Select != SelectRemoval:
		return at("select は %q だけです", SelectRemoval)
	case len(c.Paths) > 0:
		return at("select を持つ検査の paths は空の配列にします")
	case c.Parts != nil || c.PlanEnv != "":
		return at("select を持つ検査は parts と plan_env を持てません")
	case c.Scope != ScopeTree || !c.IsRequired():
		return at("select を持つ検査は scope を %q、required を true にします", ScopeTree)
	}
	return nil
}

// uniquePartNames は、宣言 d の部分の名前が、検査の名前 seen とも他の部分の名前とも重ならないことを確かめます。seen へ
// 部分の名前を足す。
func uniquePartNames(d Decl, seen map[string]bool) error {
	for _, c := range d.Checks {
		for _, p := range c.Parts {
			if seen[p.Name] {
				return xerrors.Wrapf(ErrDecl, "検査 %s の部分 %s: 名前が検査か他の部分と重なっています", c.Name, p.Name)
			}
			seen[p.Name] = true
		}
	}
	return nil
}

// validParts は、検査 c の部分の形を検めます。部分は plan_env を持たない検査にだけ1つ以上置き、どの部分も名前と paths を持つ。
// 検査の paths は部分の paths の和に一致させる —— 2か所に書いた片方だけを直すと、束の workflow が起動しない変更で部分の
// 入力が変わる。
func validParts(c Check, at func(string, ...any) error) error {
	if c.Parts == nil {
		return nil
	}
	if len(c.Parts) == 0 || c.PlanEnv != "" {
		return at("parts は plan_env を持たない検査にだけ、1つ以上置きます")
	}
	for _, p := range c.Parts {
		if !nameRe.MatchString(p.Name) {
			return at("部分の name は小文字・数字・ハイフンだけにします")
		}
		if p.Paths == nil {
			return at("部分 %s の paths がありません（常に走る部分は空の配列にします）", p.Name)
		}
		for _, g := range p.Paths {
			if err := ValidateGlob(g); err != nil {
				return at("部分 %s: %v", p.Name, err)
			}
		}
	}
	if !sameSet(c.Paths, UnionPaths(c.Parts)) {
		return at("paths を部分の paths の和（%s）にします", JoinNames(UnionPaths(c.Parts)))
	}
	return nil
}

// UnionPaths は、部分の paths の和を、初めて現れた順に重複を除いて返します。どれかの部分の paths が空なら空 —— その部分は
// 常に走るので、束の workflow も常に起動する。
func UnionPaths(parts []Part) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, p := range parts {
		if len(p.Paths) == 0 {
			return []string{}
		}
		for _, g := range p.Paths {
			if !seen[g] {
				seen[g] = true
				out = append(out, g)
			}
		}
	}
	return out
}

func sameSet(a, b []string) bool {
	as := map[string]bool{}
	for _, s := range a {
		as[s] = true
	}
	bs := map[string]bool{}
	for _, s := range b {
		bs[s] = true
	}
	if len(as) != len(bs) {
		return false
	}
	for s := range as {
		if !bs[s] {
			return false
		}
	}
	return true
}

// PartRef は、検査 check の部分 part を、[SelectJob] の出力 run と、束の workflow の step の選びで名指す字面。
func PartRef(check, part string) string { return check + ":" + part }

// SelectJob は、変更から走らせる検査か部分を選ぶ job の id。選んだものの JSON の配列を、出力 run に書く。
const SelectJob = "select"

// SelectedRun は、[SelectJob] を needs に持つ job が、選びを読む式。Pull Request でない起動と、取り除いた後の木での起動では
// 空になる。
const SelectedRun = "needs." + SelectJob + ".outputs.run"

// Selection は、検査か部分の名前 name が選ばれたかの式。選びが空なら真で、全部を走らせる。
func Selection(name string) string {
	return SelectedRun + " == '' || contains(fromJSON(" + SelectedRun + "), '" + name + "')"
}

// PartSelection は、束の workflow で部分 part の step の if: の末尾に && で置く選びの式。
func PartSelection(check, part string) string { return "(" + Selection(PartRef(check, part)) + ")" }

// Unit は、宣言の検査か部分の名前 name の、paths と、それを走らせる workflow を返します。無ければ ok が false。
func (d Decl) Unit(name string) (paths []string, workflow string, ok bool) {
	for _, c := range d.Checks {
		if c.Name == name {
			return c.Paths, c.Workflow, true
		}
		for _, p := range c.Parts {
			if p.Name == name {
				return p.Paths, c.Workflow, true
			}
		}
	}
	return nil, "", false
}

// Names は宣言の検査の名前を宣言の順に返す。
func (d Decl) Names() []string {
	out := make([]string, 0, len(d.Checks))
	for _, c := range d.Checks {
		out = append(out, c.Name)
	}
	return out
}

// CallerPrefix は、検査を呼ぶ caller の job の id の接頭辞。skip された caller の job はその id を名前とする check を
// 作るので、検査の job と名前を分け、skipped（成功と数える）の check が同じ
// 名前の required の context に重ならないようにする（ADR-0603 決定38）。
const CallerPrefix = "call-"

// CallerJob は、検査 name を呼ぶ caller の job の id を返す。
func CallerJob(name string) string { return CallerPrefix + name }

// TreeChecks は、線の検証が走らせる検査（scope が tree で required、かつ plan_env を持たないもの）の名前を宣言の
// 順に返す。plan は AWS の状態に依り、木だけでは決まらない（ADR-0603 決定13）。
// デプロイブランチへ入る木の plan は、その ruleset が直接 required とする。
func (d Decl) TreeChecks() []string {
	decls := d.TreeCheckDecls()
	out := make([]string, 0, len(decls))
	for _, c := range decls {
		out = append(out, c.Name)
	}
	return out
}

// TreeCheckDecls は、[Decl.TreeChecks] と同じ検査の宣言を、宣言の順に返す。
func (d Decl) TreeCheckDecls() []Check {
	var out []Check
	for _, c := range d.Checks {
		if c.Scope == ScopeTree && c.IsRequired() && c.PlanEnv == "" {
			out = append(out, c)
		}
	}
	return out
}

// JoinNames は、名前を報告のために繋ぐ。
func JoinNames(names []string) string { return strings.Join(names, ", ") }

func validContexts(contexts []string) bool {
	seen := map[string]bool{}
	for _, c := range contexts {
		if strings.TrimSpace(c) != c || c == "" || seen[c] {
			return false
		}
		seen[c] = true
	}
	return true
}

func validBases(bases []string) bool {
	if len(bases) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, b := range bases {
		if (b != BaseLine && b != BaseDeploy) || seen[b] {
			return false
		}
		seen[b] = true
	}
	return true
}

// RunsOn は、base の役割 role の Pull Request でその検査が走るかを返す。
func (c Check) RunsOn(role string) bool {
	if c.Bases == nil {
		return true
	}
	for _, b := range c.Bases {
		if b == role {
			return true
		}
	}
	return false
}

// Format は、宣言 d を、宣言のファイルの字面（2つの空白の字下げ、HTML の文字を逃がさない、末尾の改行）で返します。宣言の
// ファイルはこの字面で書く —— 道具が宣言を書き直しても、触らない項の字面が変わらない。
func Format(d Decl) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(d); err != nil {
		return nil, xerrors.Wrapf(ErrDecl, "%v", err)
	}
	return b.Bytes(), nil
}
