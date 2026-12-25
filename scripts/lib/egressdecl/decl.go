// Package egressdecl は egress の宣言（.github/egress.toml）と、それが名指す木（workflow・ci.mk・Terraform の設定）を読む。
//
// 宣言の解析と検証、ジョブの実効の許可リストの展開、ジョブと root の対応、root が型を通して呼ぶ宛先の展開を持つ。
// 宣言の読み方を、workflow を書き換える生成器（scripts/toolchain/egress）の外からも同じ形で使えるように、ここ1か所に置く。
package egressdecl

import (
	"fmt"
	"net/netip"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/xerrors"
)

// scalarKeys はスカラーで書くキー。それ以外のキーは配列で書く。
var scalarKeys = map[string]bool{"egress_policy": true}

// elementMark は SSOT の本文に現れない文字で、配列の要素の位置を示す。
const elementMark = "\x00"

// File は宣言のファイルの、リポジトリ直下からのパス。
const File = ".github/egress.toml"

const (
	// policyAudit は許可リストを持たない唯一の egress-policy。
	policyAudit = "audit"
	policyBlock = "block"
)

var (
	sectionRe   = regexp.MustCompile(`^\[(class|job|root|type|region_set)\.(?:"([^"]+)"|([A-Za-z0-9_-]+))\]$`)
	scalarRe    = regexp.MustCompile(`^(\w+)\s*=\s*"([^"]*)"$`)
	arrayHeadRe = regexp.MustCompile(`^(\w+)\s*=\s*\[(.*)$`)
	quotedRe    = regexp.MustCompile(`"([^"]*)"`)
	// domainRe は bullfrog の allowed-domains が受け付ける形のうち、先頭の `*.` だけをワイルドカードとして
	// 許す。道具は途中や単独の `*` も通すが、意図より広い範囲を開けるので宣言で拒む。
	domainRe = regexp.MustCompile(`^(?:\*\.)?[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]*[A-Za-z0-9])?)+$`)
	// typeNameRe は resource / data source の型名。typePrefixRe は `_` で終わる接頭辞で、provider 名だけの
	// 接頭辞（`aws_`）はサービスをまたいで当たるので、少なくとも 2 要素を要る。
	typeNameRe   = regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)*$`)
	typePrefixRe = regexp.MustCompile(`^[a-z][a-z0-9]*(?:_[a-z0-9]+)+_$`)
	commentRe    = regexp.MustCompile(`^\s*#`)
	// elementListRe は、配列の `[` と `]` の間から引用符付きの要素を elementMark に置き換えた残りが取れる形。
	elementListRe = regexp.MustCompile(`^\s*(?:\x00\s*,\s*)*(?:\x00\s*,?\s*)?$`)
	// loopbackPrefix は allowed-ips に書ける範囲。allowed-ips はドメインの判定を経ずに通すので、
	// runner 自身の中（ローカルの DNS 転送役）より外を開けさせない。
	loopbackPrefix = netip.MustParsePrefix("127.0.0.0/8")
)

var (
	// ErrSSOTSyntax は宣言に解釈できない行があるエラー。
	ErrSSOTSyntax = xerrors.New("SSOT に解釈できない行があります")
	// errSSOTDuplicate は、SSOT にセクション / キー / 配列要素の重複があった場合のエラー。
	errSSOTDuplicate    = xerrors.New("SSOT に重複があります")
	errSSOTUnknownClass = xerrors.New("SSOT が未定義のクラスを参照しています")
	errSSOTClassCycle   = xerrors.New("SSOT のクラス継承が循環しています")
	errSSOTBaseClass    = xerrors.New("base クラスは全ジョブへ暗黙に適用されるため classes に書けません")
	// errSSOTPolicy は、egress_policy の値が不正、または audit ジョブが許可リストを持つ場合のエラー。
	errSSOTPolicy = xerrors.New("SSOT の egress_policy が不正です")
	// errSSOTDomain は、ポート付き・途中のワイルドカードなど、ドメイン名として書けない宛先のエラー。
	errSSOTDomain     = xerrors.New("SSOT の宛先がドメイン名の形をしていません")
	errSSOTIP         = xerrors.New("SSOT の ips が 127.0.0.0/8 内の IPv4 アドレスまたは CIDR ではありません")
	errSSOTIPScope    = xerrors.New("ips は base クラスだけが持てます")
	errSSOTUnknownJob = xerrors.New("SSOT の root が未定義のジョブを参照しています")
	errSSOTRootPath   = xerrors.New("SSOT の root がリポジトリ内の正規化された相対パスではありません")
	errSSOTTypeName   = xerrors.New("SSOT の type が resource / data source の型の接頭辞の形をしていません")
	// errSSOTTypeHosts は、宛先の無い接頭辞の type のエラー。API を呼ばない型は型名そのもので宣言する。
	errSSOTTypeHosts = xerrors.New("SSOT の接頭辞の type が宛先を持ちません")
	errSSOTRegionSet = xerrors.New("SSOT の region_set か、宛先の {<set>} が不正です")
	// errJobUndeclared は、宣言に無いジョブの許可リストを求められたエラー。
	errJobUndeclared = xerrors.New("SSOT に無いジョブです")
)

type class struct {
	includes []string
	hosts    []string
	ips      []string
}

// jobSpec は 1 ジョブの宣言。key は `<workflow ファイル名>:<job id>`。
type jobSpec struct {
	classes []string
	extra   []string
	policy  string
}

// rootSpec は CI が Terraform を実行する root 1 件の宣言。jobs はその root を実行するジョブ。
type rootSpec struct {
	jobs []string
}

// typeSpec は resource / data source の型の接頭辞 1 件が呼ぶ宛先。
type typeSpec struct {
	hosts []string
}

// regionSetSpec は region の集合 1 件。宛先の `{<name>}` を集合の各 region に展開する。
type regionSetSpec struct {
	regions []string
}

// Decl は .github/egress.toml の内容。
type Decl struct {
	regionSets map[string]*regionSetSpec
	classes    map[string]*class
	jobs       map[string]*jobSpec
	jobOrder   []string
	roots      map[string]*rootSpec
	rootOrder  []string
	types      map[string]*typeSpec
	typeOrder  []string
	baseHosts  []string
	baseIPs    []string
}

// section は解析中のセクション。どれか 1 つだけが nil でない。
type section struct {
	regionSet *regionSetSpec
	class     *class
	job       *jobSpec
	root      *rootSpec
	typ       *typeSpec
}

// orderedHosts は初出順を保ったまま重複を落とすホスト集合。
type orderedHosts struct {
	list []string
	seen map[string]bool
}

// Parse は宣言の本文を解析し、region_set を展開して、宣言だけで判定できる不整合を検証する。
func Parse(data string) (*Decl, error) {
	s := &Decl{
		classes: map[string]*class{}, jobs: map[string]*jobSpec{},
		roots: map[string]*rootSpec{}, types: map[string]*typeSpec{}, regionSets: map[string]*regionSetSpec{},
	}
	var cur section
	var seen map[string]bool

	lines := strings.Split(data, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(stripComment(lines[i]))
		if line == "" {
			continue
		}
		if m := sectionRe.FindStringSubmatch(line); m != nil {
			opened, err := s.openSection(m[1], m[2]+m[3])
			if err != nil {
				return nil, err
			}
			cur = opened
			seen = map[string]bool{}
			continue
		}
		if cur == (section{}) {
			return nil, xerrors.Wrap(ErrSSOTSyntax, fmt.Sprintf("%d 行目: %q（セクションの外に値があります）", i+1, line))
		}
		key, values, next, err := parseAssignment(lines, i)
		if err != nil {
			return nil, err
		}
		i = next
		if seen[key] {
			return nil, xerrors.Wrap(errSSOTDuplicate, fmt.Sprintf("%d 行目: キー %q", i+1, key))
		}
		seen[key] = true
		if err := assign(cur, key, values); err != nil {
			return nil, xerrors.Wrap(err, fmt.Sprintf("%d 行目", i+1))
		}
	}
	if err := s.expandRegionSets(); err != nil {
		return nil, err
	}
	return s, s.validate()
}

var regionTemplateRe = regexp.MustCompile(`\{([^{}]*)\}`)

// expandRegionSets は class・job の extra・type の宛先の `{<name>}` を、region_set の各 region に展開する。
// 未知の集合、使われない集合、空の集合、region の形でない要素、1 つの宛先に 2 つ以上の `{}` を拒む。
func (s *Decl) expandRegionSets() error {
	if err := s.validateRegionSets(); err != nil {
		return err
	}
	used := map[string]bool{}
	var err error
	for _, name := range sortedKeys(s.classes) {
		if s.classes[name].hosts, err = s.expandHosts("class "+name, s.classes[name].hosts, used); err != nil {
			return err
		}
	}
	for _, key := range s.jobOrder {
		if s.jobs[key].extra, err = s.expandHosts("job "+key, s.jobs[key].extra, used); err != nil {
			return err
		}
	}
	for _, name := range s.typeOrder {
		if s.types[name].hosts, err = s.expandHosts("type "+name, s.types[name].hosts, used); err != nil {
			return err
		}
	}
	for _, name := range sortedKeys(s.regionSets) {
		if !used[name] {
			return xerrors.Wrap(errSSOTRegionSet, name+"（どの宛先も使いません。"+File+" から削除してください）")
		}
	}
	return nil
}

// validateRegionSets は、どの region_set も空でなく、要素がすべて region の形であることを確かめます。
func (s *Decl) validateRegionSets() error {
	for name, rs := range s.regionSets {
		if len(rs.regions) == 0 {
			return xerrors.Wrap(errSSOTRegionSet, name+": regions が空です")
		}
		for _, r := range rs.regions {
			if !regionLabelRe.MatchString(r) {
				return xerrors.Wrap(errSSOTRegionSet, fmt.Sprintf("%s: %q は region の形ではありません", name, r))
			}
		}
	}
	return nil
}

// expandHosts は、owner の宛先 hosts の `{<name>}` を region_set の各 region に展開して返し、使った集合の名前を used に
// 記します。未知の集合、1 つの宛先に 2 つ以上の `{}`、展開した宛先とリテラルの宛先の重複を拒む。
func (s *Decl) expandHosts(owner string, hosts []string, used map[string]bool) ([]string, error) {
	var out []string
	for _, h := range hosts {
		m := regionTemplateRe.FindAllStringSubmatchIndex(h, -1)
		if len(m) == 0 {
			out = append(out, h)
			continue
		}
		if len(m) > 1 {
			return nil, xerrors.Wrap(errSSOTRegionSet, owner+": "+h+"（{} は 1 つだけ）")
		}
		name := h[m[0][2]:m[0][3]]
		rs, ok := s.regionSets[name]
		if !ok {
			return nil, xerrors.Wrap(errSSOTRegionSet, owner+": "+h+"（region_set "+name+" がありません）")
		}
		used[name] = true
		for _, r := range rs.regions {
			out = append(out, h[:m[0][0]]+r+h[m[0][1]:])
		}
	}
	// 展開した宛先と、同じリストのリテラルの宛先の重複を拒む（requireUnique と同じ理由）。
	if err := requireUnique(out); err != nil {
		return nil, xerrors.Wrap(err, owner)
	}
	return out, nil
}

// stripComment は行末コメントを落とす。値のクオート内に `#` は現れない前提。
func stripComment(line string) string {
	if before, _, ok := strings.Cut(line, "#"); ok {
		return before
	}
	return line
}

// openSection は kind のセクション name を登録し、以降の代入の宛先を返す。
func (s *Decl) openSection(kind, name string) (section, error) {
	dup := func() (section, error) { return section{}, xerrors.Wrap(errSSOTDuplicate, kind+" "+name) }
	switch kind {
	case "class":
		if _, ok := s.classes[name]; ok {
			return dup()
		}
		s.classes[name] = &class{}
		return section{class: s.classes[name]}, nil
	case "job":
		if _, ok := s.jobs[name]; ok {
			return dup()
		}
		s.jobs[name] = &jobSpec{}
		s.jobOrder = append(s.jobOrder, name)
		return section{job: s.jobs[name]}, nil
	case "region_set":
		if _, ok := s.regionSets[name]; ok {
			return dup()
		}
		s.regionSets[name] = &regionSetSpec{}
		return section{regionSet: s.regionSets[name]}, nil
	case "root":
		if _, ok := s.roots[name]; ok {
			return dup()
		}
		s.roots[name] = &rootSpec{}
		s.rootOrder = append(s.rootOrder, name)
		return section{root: s.roots[name]}, nil
	default:
		if _, ok := s.types[name]; ok {
			return dup()
		}
		s.types[name] = &typeSpec{}
		s.typeOrder = append(s.typeOrder, name)
		return section{typ: s.types[name]}, nil
	}
}

// parseAssignment は lines[i] から始まる代入を読み、キー・値・消費した最終行を返す。
// 配列は `]` が現れるまで後続行を取り込む。要素は二重引用符の文字列をカンマで区切ったものに限る。
func parseAssignment(lines []string, i int) (string, []string, int, error) {
	start := i
	line := strings.TrimSpace(stripComment(lines[i]))
	if m := scalarRe.FindStringSubmatch(line); m != nil {
		if !scalarKeys[m[1]] {
			return "", nil, 0, xerrors.Wrap(ErrSSOTSyntax, fmt.Sprintf("%d 行目: %s は配列で書く", i+1, m[1]))
		}
		return m[1], []string{m[2]}, i, nil
	}
	m := arrayHeadRe.FindStringSubmatch(line)
	if m == nil {
		return "", nil, 0, xerrors.Wrap(ErrSSOTSyntax, fmt.Sprintf("%d 行目: %q", i+1, line))
	}
	key, body := m[1], m[2]
	if scalarKeys[key] {
		return "", nil, 0, xerrors.Wrap(ErrSSOTSyntax, fmt.Sprintf("%d 行目: %s はスカラーで書く", i+1, key))
	}
	for !strings.Contains(body, "]") {
		i++
		if i >= len(lines) {
			return "", nil, 0, xerrors.Wrap(ErrSSOTSyntax, "配列が閉じられていません: "+key)
		}
		body += "\n" + stripComment(lines[i])
	}
	inner, after, _ := strings.Cut(body, "]")
	if strings.TrimSpace(after) != "" || !elementListRe.MatchString(quotedRe.ReplaceAllString(inner, elementMark)) {
		return "", nil, 0, xerrors.Wrap(ErrSSOTSyntax, fmt.Sprintf("%d-%d 行目: %s（要素は二重引用符の文字列をカンマで区切る）", start+1, i+1, key))
	}
	var values []string
	for _, q := range quotedRe.FindAllStringSubmatch(inner, -1) {
		values = append(values, q[1])
	}
	return key, values, i, nil
}

func assign(cur section, key string, values []string) error {
	if err := requireUnique(values); err != nil {
		return xerrors.Wrap(err, key)
	}
	c, j := cur.class, cur.job
	switch {
	case c != nil && key == "includes":
		c.includes = values
	case c != nil && key == "hosts":
		c.hosts = values
	case c != nil && key == "ips":
		c.ips = values
	case j != nil && key == "classes":
		j.classes = values
	case j != nil && key == "extra":
		j.extra = values
	case j != nil && key == "egress_policy" && len(values) == 1:
		j.policy = values[0]
	case cur.root != nil && key == "jobs":
		cur.root.jobs = values
	case cur.typ != nil && key == "hosts":
		cur.typ.hosts = values
	case cur.regionSet != nil && key == "regions":
		cur.regionSet.regions = values
	default:
		return xerrors.Wrap(ErrSSOTSyntax, "未知のキー "+key)
	}
	return nil
}

// requireUnique は同一リスト内の重複を弾く。重複は「どちらを直せばよいか」が読めなくなる。
func requireUnique(values []string) error {
	seen := map[string]bool{}
	for _, v := range values {
		if seen[v] {
			return xerrors.Wrap(errSSOTDuplicate, v)
		}
		seen[v] = true
	}
	return nil
}

func validateDomain(d string) error {
	if !domainRe.MatchString(d) {
		return xerrors.Wrap(errSSOTDomain, d)
	}
	return nil
}

func validateIP(v string) error {
	if a, err := netip.ParseAddr(v); err == nil && a.Is4() && loopbackPrefix.Contains(a) {
		return nil
	}
	if p, err := netip.ParsePrefix(v); err == nil && p.Addr().Is4() &&
		p.Bits() >= loopbackPrefix.Bits() && loopbackPrefix.Contains(p.Addr()) {
		return nil
	}
	return xerrors.Wrap(errSSOTIP, v)
}

// validate は SSOT 単体で判定できる不整合を返す。
func (s *Decl) validate() error {
	if base, ok := s.classes["base"]; ok {
		s.baseHosts = base.hosts
		s.baseIPs = base.ips
	}
	for name, c := range s.classes {
		if err := s.validateClass(name, c); err != nil {
			return err
		}
	}
	for _, key := range s.jobOrder {
		if err := s.validateJob(key, s.jobs[key]); err != nil {
			return err
		}
	}
	for _, name := range s.rootOrder {
		if err := s.validateRoot(name, s.roots[name]); err != nil {
			return err
		}
	}
	for _, name := range s.typeOrder {
		if err := s.validateType(name); err != nil {
			return err
		}
	}
	return nil
}

// validateClass は、クラス name の ips が base だけにあって loopback の範囲に収まり、宛先がドメイン名の形で、includes が
// 定義されたクラスを名指すことを確かめます。
func (s *Decl) validateClass(name string, c *class) error {
	if len(c.ips) > 0 && name != "base" {
		return xerrors.Wrap(errSSOTIPScope, name)
	}
	for _, ip := range c.ips {
		if err := validateIP(ip); err != nil {
			return xerrors.Wrap(err, name)
		}
	}
	for _, h := range c.hosts {
		if err := validateDomain(h); err != nil {
			return xerrors.Wrap(err, name)
		}
	}
	for _, inc := range c.includes {
		if _, ok := s.classes[inc]; !ok {
			return xerrors.Wrap(errSSOTUnknownClass, name+" includes "+inc)
		}
	}
	return nil
}

// validateType は、type name が型名か型の接頭辞の形で、接頭辞なら宛先を持ち、宛先がドメイン名の形であることを確かめます。
func (s *Decl) validateType(name string) error {
	prefix := typePrefixRe.MatchString(name)
	if !prefix && !typeNameRe.MatchString(name) {
		return xerrors.Wrap(errSSOTTypeName, name)
	}
	if prefix && len(s.types[name].hosts) == 0 {
		return xerrors.Wrap(errSSOTTypeHosts, name)
	}
	for _, h := range s.types[name].hosts {
		if err := validateDomain(h); err != nil {
			return xerrors.Wrap(err, "type "+name)
		}
	}
	return nil
}

func (s *Decl) validateRoot(name string, r *rootSpec) error {
	if !filepath.IsLocal(name) || path.Clean(name) != name || name == "." || strings.Contains(name, `\`) {
		return xerrors.Wrap(errSSOTRootPath, name)
	}
	for _, key := range r.jobs {
		if _, ok := s.jobs[key]; !ok {
			return xerrors.Wrap(errSSOTUnknownJob, name+" jobs "+key)
		}
	}
	return nil
}

func (s *Decl) validateJob(key string, j *jobSpec) error {
	switch j.policy {
	case "", policyBlock:
		j.policy = policyBlock
	case policyAudit:
		if len(j.classes) > 0 || len(j.extra) > 0 {
			return xerrors.Wrap(errSSOTPolicy, key+": audit は許可リストを持ちません")
		}
	default:
		return xerrors.Wrap(errSSOTPolicy, key+": "+j.policy)
	}
	for _, cn := range j.classes {
		if cn == "base" {
			return xerrors.Wrap(errSSOTBaseClass, key)
		}
		if _, ok := s.classes[cn]; !ok {
			return xerrors.Wrap(errSSOTUnknownClass, key+" classes "+cn)
		}
	}
	for _, h := range j.extra {
		if err := validateDomain(h); err != nil {
			return xerrors.Wrap(err, key)
		}
	}
	_, err := s.hostsFor(key)
	return err
}

// hostsFor は 1 ジョブの許可リストを算出する。base → classes（includes 展開込み）→ extra の順で、
// 重複は初出を残す。並びを SSOT の宣言順に固定しているため、生成物の差分はレビューで読める。
func (s *Decl) hostsFor(key string) ([]string, error) {
	j := s.jobs[key]
	if j.policy == policyAudit {
		return nil, nil
	}
	out := &orderedHosts{seen: map[string]bool{}}
	out.add(s.baseHosts)
	for _, cn := range j.classes {
		if err := s.expandClass(cn, out, map[string]bool{}); err != nil {
			return nil, xerrors.Wrap(err, key)
		}
	}
	out.add(j.extra)
	return out.list, nil
}

// expandClass は includes を先に展開してからクラス自身の hosts を足す。
func (s *Decl) expandClass(name string, out *orderedHosts, visiting map[string]bool) error {
	if visiting[name] {
		return xerrors.Wrap(errSSOTClassCycle, name)
	}
	visiting[name] = true
	defer delete(visiting, name)

	c, ok := s.classes[name]
	if !ok {
		return xerrors.Wrap(errSSOTUnknownClass, name)
	}
	for _, inc := range c.includes {
		if err := s.expandClass(inc, out, visiting); err != nil {
			return err
		}
	}
	out.add(c.hosts)
	return nil
}

func (o *orderedHosts) add(hosts []string) {
	for _, h := range hosts {
		if o.seen[h] {
			continue
		}
		o.seen[h] = true
		o.list = append(o.list, h)
	}
}

// Read は repo の宣言のファイル（File）を読み、Parse する。
func Read(repo string) (*Decl, error) {
	raw, err := os.ReadFile(filepath.Join(repo, File)) //nolint:gosec // path is repo + literal filename
	if err != nil {
		return nil, xerrors.Wrap(err, "read "+File)
	}
	return Parse(string(raw))
}

// Allowed はジョブ key の実効の許可リスト（宛先のドメイン）と、そのジョブが audit（許可リストを持たず、遮断しない）か
// を返す。並びは base → classes（includes 展開込み）→ extra の順で、重複は初出を残す。audit のジョブの許可リストは空。
// 宣言に無いジョブはエラー。
func (s *Decl) Allowed(key string) ([]string, bool, error) {
	j, ok := s.jobs[key]
	if !ok {
		return nil, false, xerrors.Wrap(errJobUndeclared, key)
	}
	hosts, err := s.hostsFor(key)
	if err != nil {
		return nil, false, err
	}
	return hosts, j.policy == policyAudit, nil
}

// HasJob は、鍵（`<workflow ファイル名>:<job id>`）のジョブを宣言しているかを返す。
func (s *Decl) HasJob(key string) bool {
	_, ok := s.jobs[key]
	return ok
}

// Jobs はジョブの鍵（`<workflow ファイル名>:<job id>`）を宣言の順で返す。
func (s *Decl) Jobs() []string { return slices.Clone(s.jobOrder) }

// BaseIPs は base クラスの ips を返す。
func (s *Decl) BaseIPs() []string { return slices.Clone(s.baseIPs) }

// Roots は root のパスを宣言の順で返す。
func (s *Decl) Roots() []string { return slices.Clone(s.rootOrder) }

// RootJobs は root が名指すジョブの鍵を宣言の順で返す。宣言に無い root は空。
func (s *Decl) RootJobs(root string) []string {
	r, ok := s.roots[root]
	if !ok {
		return nil
	}
	return slices.Clone(r.jobs)
}

// Types は type（resource / data source の型名か、`_` で終わる接頭辞）を宣言の順で返す。
func (s *Decl) Types() []string { return slices.Clone(s.typeOrder) }

// TypeHosts は type の宛先を、region_set を展開した形で返す。宣言に無い type は空。
func (s *Decl) TypeHosts(name string) []string {
	t, ok := s.types[name]
	if !ok {
		return nil
	}
	return slices.Clone(t.hosts)
}
