// Package main は、mise.toml が宣言する言語ランタイムの版を、それを書き写している箇所へ
// 反映・検証するツール。
//
//	apply            宣言どおりに書き換える
//	check            宣言からずれていないかを検査する（書き換えなし）。checks.json の自身の paths が、その workflow の
//	                 読む入力を覆うことも見る
//	lock             mise.lock を書き直す
//	lock-check       mise.lock が宣言どおりかを検査する
//	agent-check      エージェントが直接呼ぶ道具（ADR-0501 決定33 の但し書き）を、build・test・CI の経路が呼んでいないかを検査する
//	signature-check  mise.lock の AWS CLI の照合値を配布元の署名で照らす
//
// **版の正本は mise.toml である**（ADR-0501 決定19）。Dockerfile の `FROM golang:` や
// go.mod の `go` ディレクティブは同じ事実の写しであり、写しは放っておくと古くなる。
//
// ずれの捕まりにくさがこの道具の存在理由である。`mise.toml` の go と Dockerfile の
// `FROM golang:` がずれても、**イメージのビルドは通ってしまう** —— 落ちるのは、ずれた版に
// 存在しない機能を使ったときだけである。go.mod の `go` ディレクティブに至っては、
// 低い版を書いてもビルドは通る。どちらも「ずれている」と「揃っている」が緑で区別できない。
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/atomicwrite"
	"terraform-aws-boilerplate/scripts/lib/cooldown"
	"terraform-aws-boilerplate/scripts/lib/misetoml"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	miseFile = "mise.toml"
	filePerm = 0o644

	minutesPerDay = 24 * 60

	nodeToolsPkg  = "docker/tools/node/package.json"
	pnpmWorkspace = "docker/tools/node/pnpm-workspace.yaml"

	// 次の定数は mise.toml の [tools] のキーであり、`.makefiles/host-tools.mk` が焼き込む名前でもある。
	terraformTool = "aqua:hashicorp/terraform"
	awsCLITool    = "aqua:aws/aws-cli"
	pnpmTool      = "aqua:pnpm/pnpm"
	uvTool        = "aqua:astral-sh/uv"

	// npm の道具は、宣言側のキーと写し側の名前が `npm:` の有無だけ違う。**片方から導く** ——
	// 2つ並べて書くと、パッケージ名を直した側だけが動く。
	markdownlintPkg  = "markdownlint-cli2"
	commitlintPkg    = "@commitlint/cli"
	markdownlintTool = "npm:" + markdownlintPkg
	commitlintTool   = "npm:" + commitlintPkg

	// pypiPrefix は PyPI の道具のキーの接頭辞。写し側の名前は、キーからこれを外したもの。
	pypiPrefix = "pypi:"
	// graphifyTool は、ほかの PyPI の道具と違って宣言を要求する。.makefiles/python/tools.mk の make graphify が起動する。
	graphifyTool = pypiPrefix + "graphifyy"
	// pyToolsReqs は、uv が lockfile を解決する元の要求。extras はここが持ち、版の行は mise.toml の写しである。
	pyToolsReqs = "python/graphify.in"
)

var (
	errUsage = xerrors.New("usage: versions <apply|check|lock|lock-check|agent-check|signature-check [base]>")
	errDrift = xerrors.New("版の写しが mise.toml からずれています")
	errShape = xerrors.New("版の宣言または写しの形が想定と異なります")
)

// versionPattern は版の桁の並び。**1〜3桁を許す** —— `go = "1"` も `= "1.27"` も
// `= "1.27.1"` も宣言として現れる。捕獲群を持たないので、これを使う正規表現の群番号は
// この式の有無で動かない —— 群を1つ足すと dockerFromRe と bakedRe の後置きが `${3}` へ
// ずれ、goDirectiveRe は版の桁を `${2}` として拾う。Go はどちらもエラーにしない。
// **その不変条件は Test_versionPattern が固定する。**
const versionPattern = `\d+(?:\.\d+){0,2}`

var (
	// goDirectiveRe は go.mod の `go` ディレクティブ。
	goDirectiveRe = regexp.MustCompile(`(?m)^(go )` + versionPattern + `$`)
	// versionRe は、宣言側から読んだ版がその形をしているかを見る。検める理由は applyRule の
	// 当該チェックが持つ。
	versionRe = regexp.MustCompile(`^` + versionPattern + `$`)
)

// dockerFromRe は Dockerfile の `FROM <image>:<version><suffix>` を捉える正規表現を返します。
//
// コメント行を除く理由（`[^#\n]*?` から `\n` を落としてはいけない理由）は bakedRe の宣言が持つ。
func dockerFromRe(image string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^[^#\n]*?(FROM\s+` + regexp.QuoteMeta(image) + `:)` + versionPattern + `(-[\w.-]+)`)
}

// dockerFromBareRe は、suffix を持たないタグの `FROM <image>:<version>` を捉える正規表現を返します。版の後ろは
// digest の `@`・空白・行末のどれかで、それを第2群に取って置換で残します。`-alpine` のような suffix の付いたタグには
// 当たりません。
func dockerFromBareRe(image string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^[^#\n]*?(FROM\s+` + regexp.QuoteMeta(image) + `:)` + versionPattern + `(@|[ \t]|$)`)
}

// bakedRe は `<前置き><錨><版><閉じ>` の形で焼き込まれた版を捉える正規表現を返します。
//
// **閉じを第2群に取るのは、版を行末に置かないためである** —— 行末が錨だと、末尾の空白や
// 継続行の有無で一致が変わる。
//
// `[^#\n]*?` でコメント行を除く。`\n` を落とすと Go の文字クラスは改行にも一致するので、
// マッチが行をまたいで広がり、間の行ごと置換で消える。件数は変わらないので件数のガードも
// 通り抜ける。**前置きは第1群の中に入れる** —— Makefile のレシピ行は `\t@` で、シェルの
// 継続行は空白で始まり、群の外で消費すると置換でその文字ごと消える。
func bakedRe(anchor, closing string) *regexp.Regexp {
	return regexp.MustCompile(
		`(?m)^([^#\n]*?` + regexp.QuoteMeta(anchor) + `)` + versionPattern + `(` + regexp.QuoteMeta(closing) + `)`)
}

// topLevelJSONRe は、2つの空白で字下げした JSON の最上位の key の文字列の値を取ります。入れ子の同じ key（字下げが
// 深い）や、字下げや空白の違う書き方には当たらないので、写す先は最上位の1件だけになる。
func topLevelJSONRe(key string) *regexp.Regexp {
	return regexp.MustCompile(`(?m)^(  ` + regexp.QuoteMeta(`"`+key+`": "`) + `)` + versionPattern + `(")`)
}

func miseInstallRe(tool string) *regexp.Regexp {
	return bakedRe(`mise install "`+tool+`@`, `"`)
}

func npmDepRe(pkg string) *regexp.Regexp {
	return bakedRe(`"`+pkg+`": "`, `"`)
}

const excludeKey = "minimumReleaseAgeExclude"

var pep503SepRe = regexp.MustCompile(`[-_.]+`)

// pep503Name は、PyPI のパッケージ名を PEP 503 の正規の形（小文字で、`-`・`_`・`.` の並びを `-` 1つ）にします。
func pep503Name(name string) string {
	return pep503SepRe.ReplaceAllString(strings.ToLower(name), "-")
}

// pyPinRe は、要求の行 `<pkg>[<extras>]==<版>` の版を捉える正規表現を返します。名前は PEP 503 で同じになる綴り
// （大文字・`-`・`_`・`.` の違い）にも当たり、extras は第1群に入れて置換で残します。
func pyPinRe(pkg string) *regexp.Regexp {
	parts := strings.Split(pep503Name(pkg), "-")
	for i, p := range parts {
		parts[i] = regexp.QuoteMeta(p)
	}

	return regexp.MustCompile(`(?mi)^(` + strings.Join(parts, `[-_.]+`) + `(?:\[[a-z0-9._,-]+\])?==)` + versionPattern + `$`)
}

// pyReqLineRe は、pyToolsReqs に置いてよい要求の行の形です。
var pyReqLineRe = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)(?:\[[A-Za-z0-9._,-]+\])?==` + versionPattern + `$`)

// checkPyToolsReqs は、pyToolsReqs の中身 data の要求が、空行とコメントを除いてどれも `<pkg>[<extras>]==<版>` の形で、
// 名前の集合が tools と PEP 503 の名前でちょうど同じで、同じ名前が2度現れないことを検めます。tools が空なら、何も
// 照らしていないので落とします。**宣言に無い要求や、`-r`・`--index-url`
// のような option の行を足すと、mise.toml の版の宣言も tool-cooldown の gate も経ずにイメージへ入る** —— 版の写しの
// rule は知っている名前の `==` の行しか見ない。
func checkPyToolsReqs(data []byte, tools []pypiTool) error {
	if len(tools) == 0 {
		return xerrors.Wrap(errShape, miseFile+" の [tools] に pypi の道具がありません")
	}
	want := make([]string, 0, len(tools))
	for _, p := range tools {
		want = append(want, pep503Name(p.Name))
	}
	sort.Strings(want)
	// 版の rule（pyPinRe）は版の直後を行末に取るので、CR の残る行には当たらない。読めない形として落とす。
	if strings.ContainsRune(string(data), '\r') {
		return xerrors.Wrap(errShape, pyToolsReqs+": 改行は LF だけにする（CR を含みます）")
	}
	seen := map[string]bool{}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSuffix(line, "\n")
		if trimmed := strings.TrimSpace(line); trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		m := pyReqLineRe.FindStringSubmatch(line)
		if m == nil {
			return xerrors.Wrapf(errShape, "%s: `<pkg>[<extras>]==<版>` の形でない行があります: %q", pyToolsReqs, line)
		}
		name := pep503Name(m[1])
		if seen[name] {
			return xerrors.Wrapf(errShape, "%s: %s の要求が2つあります", pyToolsReqs, name)
		}
		seen[name] = true
	}
	got := slices.Sorted(maps.Keys(seen))
	if !slices.Equal(got, want) {
		return xerrors.Wrap(errShape, fmt.Sprintf("%s: 要求が %v、宣言は %v", pyToolsReqs, got, want))
	}

	return nil
}

func npmPkgs() []string {
	pkgs := []string{markdownlintPkg, commitlintPkg}
	sort.Strings(pkgs)

	return pkgs
}

// checkNodeToolsDeps は、package.json の dependencies が npmPkgs とちょうど同じ名前の集合で
// あることを検めます。**宣言に無い依存を package.json へ足すと、mise.toml の版の宣言も
// tool-cooldown の gate も経ずにイメージへ入る** —— 版の写しの rule は知っている名前しか見ない。
func checkNodeToolsDeps(path string) error {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return xerrors.Wrap(err, nodeToolsPkg)
	}
	var pkg struct {
		Dependencies map[string]string `json:"dependencies"`
		DevDeps      map[string]string `json:"devDependencies"`
		OptDeps      map[string]string `json:"optionalDependencies"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return xerrors.Wrap(errShape, nodeToolsPkg+": "+err.Error())
	}
	if len(pkg.DevDeps)+len(pkg.OptDeps) > 0 {
		return xerrors.Wrap(errShape, nodeToolsPkg+": dependencies 以外の依存は置かない")
	}
	got := make([]string, 0, len(pkg.Dependencies))
	for name := range pkg.Dependencies {
		got = append(got, name)
	}
	sort.Strings(got)
	if want := npmPkgs(); strings.Join(got, ",") != strings.Join(want, ",") {
		return xerrors.Wrap(errShape, fmt.Sprintf("%s: dependencies が %v、宣言は %v", nodeToolsPkg, got, want))
	}

	return nil
}

// layerDeclFile は、層の検査の宣言です。最上位の terraform_pin に mise.toml の Terraform の版を写します。
const layerDeclFile = "conftest/hcl/layer/decl.json"

// checkLayerPin は、層の検査の宣言の terraform_pin が最上位の文字列として1つだけ在ることを検めます。rules の照合は
// 行の字面で取るので、入れ子にだけ在る terraform_pin や、2つ在る terraform_pin を写し先と取り違えないようにする
// （Rego は最上位の値を読む）。
func checkLayerPin(path string) error {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return err
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return xerrors.Wrap(errShape, layerDeclFile+": "+err.Error())
	}
	var pin string
	if err := json.Unmarshal(top["terraform_pin"], &pin); err != nil {
		return xerrors.Wrap(errShape, layerDeclFile+": 最上位の terraform_pin が文字列ではありません")
	}
	if n := strings.Count(string(data), `"terraform_pin"`); n != 1 {
		return xerrors.Wrapf(errShape, "%s: terraform_pin が %d 箇所に在ります（最上位の1つにする）", layerDeclFile, n)
	}

	return nil
}

// checkDisableTools は、mise.toml の中身 content の [settings] の disable_tools が、[tools] が宣言する `npm:` と `pypi:` の道具と
// ちょうど同じ集合であることを検め、外した道具の数を返します。**npm・pypi の道具が外れていないと、mise が
// リポジトリの lockfile を読まずに推移的な依存を解決し直して入れる**（ADR-0503 決定1）。余りは、宣言した道具を
// mise の外へ黙って落とす。外す道具が1つも無い宣言は、何も照らしていないので落とす。
func checkDisableTools(content []byte) (int, error) {
	entries, err := misetoml.Parse(content)
	if err != nil {
		return 0, err
	}
	tools, found, err := misetoml.DisableTools(content)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, xerrors.Wrap(errShape, miseFile+" の [settings] に disable_tools がありません")
	}
	var want []string
	for _, e := range entries {
		if strings.HasPrefix(e.Key, "npm:") || strings.HasPrefix(e.Key, pypiPrefix) {
			want = append(want, e.Key)
		}
	}
	if len(want) == 0 {
		return 0, xerrors.Wrap(errShape, miseFile+" の [tools] に npm・pypi の道具がありません")
	}
	sort.Strings(want)
	got := append([]string(nil), tools...)
	sort.Strings(got)
	if !slices.Equal(got, want) {
		return 0, xerrors.Wrap(errShape, fmt.Sprintf("%s: disable_tools が %v、npm・pypi の道具は %v", miseFile, got, want))
	}

	return len(got), nil
}

// excludeBlock は、package.json へ版を書く npm の道具を窓から外す一覧を返します。名前を
// package.json の写しと同じ定数から作るので、依存を足し外ししたとき一覧だけが取り残されない。
func excludeBlock() string {
	pkgs := npmPkgs()

	var b strings.Builder
	b.WriteString(excludeKey + ":\n")
	for _, p := range pkgs {
		fmt.Fprintf(&b, "  - '%s'\n", p)
	}

	return b.String()
}

// yamlValueSpans は、行頭に `<key>:` を持つ行から、その値の最後の字下げされた行までを、
// 出現ごとに返します。
//
// **値の終わりは字下げされた行（と、字下げの無い要素の行）で決める。** 要素の形（`- x`）で終わりを決めると、間に空行や
// コメントを挟んだ要素が範囲の外に残り、宣言に無い名前が窓から外れたまま一致と報告される。
// 空行と行頭のコメントは、後ろに字下げされた行が続くときだけ範囲に入れる —— 次のキーの前に
// 置いた区切りとコメントは残す。
func yamlValueSpans(content, key string) [][2]int {
	lines := strings.SplitAfter(content, "\n")
	var spans [][2]int
	pos := 0
	for i := 0; i < len(lines); {
		start := pos
		pos += len(lines[i])
		i++
		if !strings.HasPrefix(lines[i-1], key+":") {
			continue
		}
		end := pos
		for i < len(lines) && lines[i] != "" {
			line := lines[i]
			trimmed := strings.TrimSpace(line)
			// 字下げの無い `- x` も、YAML ではキーの値の要素である。
			indented := line[0] == ' ' || line[0] == '\t' || line[0] == '-'
			if !indented && trimmed != "" && !strings.HasPrefix(trimmed, "#") {
				break
			}
			pos += len(line)
			i++
			if indented && trimmed != "" {
				end = pos
			}
		}
		spans = append(spans, [2]int{start, end})
	}

	return spans
}

// shellVarRe は Dockerfile のレシピが焼き込んだ `<名前>="<版>"` を捉えます。ARG でなくシェル変数で
// ある理由は scripts/README.md の versions/ の行が持つ。
func shellVarRe(name string) *regexp.Regexp {
	return bakedRe(name+`="`, `"`)
}

type declared struct {
	Go           string
	Node         string
	Python       string
	Terraform    string
	AWSCLI       string
	Pnpm         string
	UV           string
	Markdownlint string
	Commitlint   string
	// Pypi は [tools] の `pypi:` の道具を、宣言の順で持つ。pyToolsReqs の版の rule は1つの道具に1つ作る。
	Pypi []pypiTool
}

// pypiTool は PyPI の道具1つの、パッケージ名（`pypi:` を外したもの）と版。
type pypiTool struct {
	Name    string
	Version string
}

// rule は、1つのファイルの中で正規表現に一致した箇所を1つの版へ揃える単位。
type rule struct {
	label string
	// file は root からの相対パス。
	file    string
	re      *regexp.Regexp
	version string
	// count は期待する一致件数。**下限ではなく厳密な件数である** —— 写しが増えたことも
	// 減ったことも、どちらも宣言との対応が崩れた合図なので落とす。
	count int
	// blockKey が空でなければ、行頭のそのキーの値の範囲（yamlValueSpans）を block で丸ごと
	// 置き換える。re と version は使わない。
	blockKey string
	block    string
}

func main() {
	log.SetFlags(0)

	if err := run(os.Args[1:], ".", os.Stdout, command, repoTables, repoSignature); err != nil {
		log.Fatalf("%v", err)
	}
}

// run は、サブコマンドを解釈して固定処理へ振り分けます（scripts/README.md の Test Strategy）。
func run(args []string, root string, out io.Writer, tool toolFunc, tables sourceTables, sig signatureDeps) error {
	if len(args) > 0 && args[0] == "signature-check" {
		rest := args[1:]
		if len(rest) > 1 {
			return errUsage
		}

		return checkSignature(root, strings.Join(rest, ""), out, sig)
	}
	if len(args) != 1 {
		return errUsage
	}

	switch args[0] {
	case "apply":
		return applyAll(root, false, out)
	case "check":
		if err := checkPaths(root); err != nil {
			return err
		}
		return applyAll(root, true, out)
	case "lock":
		return writeLock(root, out, tool, tables, sig.verify)
	case "agent-check":
		return runAgentCheck(root, out, agentTools, agentScanRoots, ruleScope{dirs: agentRuleDirs, allow: agentRuleExecAllow}, gitIndexFiles)
	case "lock-check":
		if err := checkLock(root, tables); err != nil {
			return err
		}
		if err := checkLockedInstalls(root); err != nil {
			return err
		}
		fmt.Fprintf(out, "✅ versions: %s が %s の宣言と一致し、取得元が配布元を指しています\n", misetoml.LockFile, miseFile)

		return nil
	default:
		return xerrors.Wrap(errUsage, "unknown subcommand: "+args[0])
	}
}

// applyAll は写しを宣言へ揃えます。
//
// **全部の rule を検証し終えるまで1バイトも書かない。** 途中で落ちると、前半だけが新しい版に
// なった状態が残り、呼び出し側には「失敗した」としか見えない。
//
// mise.toml と pyToolsReqs は1度だけ読み、検査と rule の両方をその中身に当てる。読み直すと、間に足された
// PyPI の道具が名前の集合の検査だけを通り、版の rule を持たないまま残りうる。
func applyAll(root string, dryRun bool, out io.Writer) error {
	mise, err := os.ReadFile(filepath.Clean(filepath.Join(root, miseFile)))
	if err != nil {
		return xerrors.Wrap(err, miseFile)
	}
	v, err := parseMise(mise)
	if err != nil {
		return err
	}
	if err := checkNodeToolsDeps(filepath.Join(root, nodeToolsPkg)); err != nil {
		return err
	}
	reqs, err := os.ReadFile(filepath.Clean(filepath.Join(root, pyToolsReqs)))
	if err != nil {
		return xerrors.Wrap(err, pyToolsReqs)
	}
	if err := checkPyToolsReqs(reqs, v.Pypi); err != nil {
		return err
	}
	disabled, err := checkDisableTools(mise)
	if err != nil {
		return err
	}
	if err := checkLayerPin(filepath.Join(root, layerDeclFile)); err != nil {
		return err
	}

	changes, err := plan(rules(v), root, map[string]string{pyToolsReqs: string(reqs)})
	if err != nil {
		return err
	}

	names := planNames(changes)
	if len(names) == 0 {
		// **照合した宣言をすべて名乗る。** 一部しか挙げないと、表から落ちた宣言があっても
		// 報告は同じ形で緑を返す。
		fmt.Fprintf(out,
			"✅ versions: go %s / node %s / python %s / terraform %s / aws-cli %s / pnpm %s / uv %s（host-tools.mk） / markdownlint %s / commitlint %s / %s / pnpm の窓 %d 日 の写しが宣言と一致し、npm・pypi の道具 %d 件を mise の install から外しています\n",
			v.Go, v.Node, v.Python, v.Terraform, v.AWSCLI, v.Pnpm, v.UV, v.Markdownlint, v.Commitlint, pypiReport(v.Pypi), cooldown.RegistryWindowDays, disabled)

		return nil
	}

	if dryRun {
		fmt.Fprintf(out, "❌ 版の写しが宣言からずれています: %s（make versions-apply で反映）\n",
			strings.Join(names, ", "))

		return errDrift
	}

	if err := atomicwrite.Apply(changes, filePerm); err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ versions-apply: %s へ反映しました\n", strings.Join(names, ", "))

	return nil
}

// rules は、宣言から写しへの対応を返します。**写し先の対応表はここが唯一の在処である。**
// ただし mise.toml 側で何を読むかは parseMise が別に持つ —— 道具を足すときは、declared の
// フィールド・parseMise の表の行・applyAll の成功報告・この表を揃える必要がある。PyPI の道具だけは [tools] の
// `pypi:` のキーごとに pyToolsReqs の版の rule を1つ作るので、足すのは要求の行だけでよい。
func rules(v declared) []rule {
	const (
		toolsDockerfile = "docker/tools/Dockerfile"
		hostToolsMk     = ".makefiles/host-tools.mk"
		// 層の検査（conftest/hcl/layer）が、required_version の下限が pin と同じでないことを見るために読む pin
		// （ADR-0502 決定2）。Rego は最上位の terraform_pin を読むので、照合も最上位の字下げ（2つの空白）の行に限る。
		layerDecl = layerDeclFile
	)

	fixed := []rule{
		{label: "golang イメージ", file: toolsDockerfile, re: dockerFromRe("golang"), version: v.Go, count: 2},
		{label: "node イメージ", file: toolsDockerfile, re: dockerFromRe("node"), version: v.Node, count: 2},
		{label: "python イメージ", file: toolsDockerfile, re: dockerFromRe("python"), version: v.Python, count: 2},
		{label: "uv イメージ", file: toolsDockerfile, re: dockerFromBareRe("ghcr.io/astral-sh/uv"), version: v.UV, count: 1},
		{label: "go ディレクティブ", file: "scripts/go.mod", re: goDirectiveRe, version: v.Go, count: 1},
		{label: "terraform の導入", file: hostToolsMk, re: miseInstallRe(terraformTool), version: v.Terraform, count: 1},
		{label: "AWS CLI の導入", file: hostToolsMk, re: miseInstallRe(awsCLITool), version: v.AWSCLI, count: 1},
		{label: "pnpm の導入", file: hostToolsMk, re: miseInstallRe(pnpmTool), version: v.Pnpm, count: 1},
		{label: "python の導入", file: hostToolsMk, re: miseInstallRe("python"), version: v.Python, count: 1},
		{label: "uv の導入", file: hostToolsMk, re: miseInstallRe(uvTool), version: v.UV, count: 1},
		{label: "層の検査の terraform の pin", file: layerDecl, re: topLevelJSONRe("terraform_pin"), version: v.Terraform, count: 1},
		// ベースイメージの実ランタイムと突き合わせる側の値（ADR-0503 決定3）。イメージの
		// タグの行が合っていても、tag が指す中身がずれていればこちらが落とす。
		{label: "go の照合値", file: toolsDockerfile, re: shellVarRe("declared_go"), version: v.Go, count: 1},
		{label: "node の照合値", file: toolsDockerfile, re: shellVarRe("declared_node"), version: v.Node, count: 1},
		{label: "python の照合値", file: toolsDockerfile, re: shellVarRe("declared_python"), version: v.Python, count: 1},
		{label: "markdownlint の導入", file: nodeToolsPkg, re: npmDepRe(markdownlintPkg), version: v.Markdownlint, count: 1},
		{label: "commitlint の導入", file: nodeToolsPkg, re: npmDepRe(commitlintPkg), version: v.Commitlint, count: 1},
		{label: "pnpm の供給網の窓", file: pnpmWorkspace, re: bakedRe("minimumReleaseAge: ", "\n"),
			version: strconv.Itoa(cooldown.RegistryWindowDays * minutesPerDay), count: 1},
		{label: "pnpm の窓の除外", file: pnpmWorkspace, blockKey: excludeKey, block: excludeBlock(), count: 1},
	}
	rs := make([]rule, 0, len(fixed)+len(v.Pypi))
	rs = append(rs, fixed...)
	for _, p := range v.Pypi {
		rs = append(rs, rule{label: p.Name + " の導入", file: pyToolsReqs, re: pyPinRe(p.Name), version: p.Version, count: 1})
	}

	return rs
}

// pypiReport は、成功報告に載せる PyPI の道具の名前と版を並べます。
func pypiReport(tools []pypiTool) string {
	parts := make([]string, 0, len(tools))
	for _, p := range tools {
		parts = append(parts, p.Name+" "+p.Version)
	}

	return strings.Join(parts, " / ")
}

// plan は、書き換えが要るファイルとその内容を返します。空なら宣言と一致しています。
//
// 同じファイルに複数の rule が掛かるので、途中の状態を持ち回って順に当てます。read は root からの相対パスごとに、
// 呼び手が検査に使った中身を渡すもので、そのファイルは読み直さずにこれへ rule を当てます。
func plan(rs []rule, root string, read map[string]string) (map[string]string, error) {
	// **rule が0件なら何も検査していない。** 表が空になったことを「一致」と報告しない
	// （ADR-0702 決定13）。
	if len(rs) == 0 {
		return nil, xerrors.Wrap(errShape, "対応表が空です")
	}

	current := map[string]string{}
	original := map[string]string{}

	for _, r := range rs {
		path := filepath.Join(root, r.file)

		if _, ok := current[path]; !ok {
			data, ok := read[r.file]
			if !ok {
				raw, err := os.ReadFile(filepath.Clean(path))
				if err != nil {
					return nil, xerrors.Wrap(err, r.file)
				}
				data = string(raw)
			}
			current[path] = data
			original[path] = data
		}

		next, err := applyRule(r, current[path])
		if err != nil {
			return nil, err
		}
		current[path] = next
	}

	changes := map[string]string{}
	for path, after := range current {
		if after != original[path] {
			changes[path] = after
		}
	}

	return changes, nil
}

// applyRule は1つの rule を内容へ当てます。一致件数が期待と違えばエラーにします。
func applyRule(r rule, content string) (string, error) {
	if r.blockKey != "" {
		spans := yamlValueSpans(content, r.blockKey)
		if len(spans) != r.count {
			return "", xerrors.Wrap(errShape,
				fmt.Sprintf("%s (%s): 一致が %d 件、期待は %d 件", r.label, r.file, len(spans), r.count))
		}
		// 後ろから置き換え、前の範囲の位置をずらさない。
		for i := len(spans) - 1; i >= 0; i-- {
			content = content[:spans[i][0]] + r.block + content[spans[i][1]:]
		}

		return content, nil
	}

	// **宣言が空なら書き換えない。** 空の版で書き換えると `FROM golang:-bookworm` のような
	// 壊れた行を作り、しかも件数のガードは通る。
	if r.version == "" {
		return "", xerrors.Wrap(errShape, r.label+": 宣言側の版が空です")
	}

	// **書き込む値も版の形に照らす。** 一致は versionPattern で見るのに置換は無検査、という
	// 非対称を塞ぐ —— 宣言は手で編集されるので、余分な空白も `$` も現実に入り得る。Go の置換
	// 文字列は `$` を後方参照として解釈するので、`1.2.3$1` のような値は別の群へ化けて写し先へ
	// 埋まり、写し先が Makefile なら `$(shell ...)` が実行され得る。
	if !versionRe.MatchString(r.version) {
		return "", xerrors.Wrap(errShape, r.label+": 宣言側の版が版の形をしていません: "+r.version)
	}

	// **置換は前置きの群 ${1} を要する。** 群が無い正規表現を渡されると、Go は参照を
	// エラーにせず空文字へ落とすので、前置きを失った内容が err == nil のまま書き出される。
	// 後置きの ${2} は goDirectiveRe のように持たない rule もあり、そちらは空でよい。
	if r.re.NumSubexp() < 1 {
		return "", xerrors.Wrap(errShape, r.label+": 写し先の正規表現が前置きの捕獲群を持ちません")
	}

	found := len(r.re.FindAllString(content, -1))
	if found != r.count {
		return "", xerrors.Wrap(errShape,
			fmt.Sprintf("%s (%s): 一致が %d 件、期待は %d 件", r.label, r.file, found, r.count))
	}

	return r.re.ReplaceAllString(content, "${1}"+r.version+"${2}"), nil
}

// parseMise は mise.toml の中身 content の [tools] が宣言する版のうち、rules が写し先を持つものを返します。
//
// [tools] の読み取りそのものは misetoml が持ち、ここが決めるのはどのキーを要求するかだけである。
func parseMise(content []byte) (declared, error) {
	entries, err := misetoml.Parse(content)
	if err != nil {
		return declared{}, err
	}

	var v declared
	var missing []string
	for _, d := range []struct {
		name string
		dst  *string
	}{
		{"go", &v.Go},
		{"node", &v.Node},
		{"python", &v.Python},
		{terraformTool, &v.Terraform},
		{awsCLITool, &v.AWSCLI},
		{pnpmTool, &v.Pnpm},
		{uvTool, &v.UV},
		{markdownlintTool, &v.Markdownlint},
		{commitlintTool, &v.Commitlint},
		{graphifyTool, new(string)},
	} {
		// **宣言が欠けていたらそこで止める。** 空のまま進むと、写しを空の版で書き潰す。
		version, ok := misetoml.Lookup(entries, d.name)
		if !ok {
			missing = append(missing, d.name)

			continue
		}
		*d.dst = version
	}
	for _, e := range entries {
		if name, ok := strings.CutPrefix(e.Key, pypiPrefix); ok {
			v.Pypi = append(v.Pypi, pypiTool{Name: name, Version: e.Version})
		}
	}
	if len(missing) > 0 {
		return declared{}, xerrors.Wrap(errShape, miseFile+" の [tools] に "+strings.Join(missing, ", ")+" がありません")
	}

	return v, nil
}

func planNames(changes map[string]string) []string {
	names := make([]string, 0, len(changes))
	for path := range changes {
		names = append(names, filepath.Base(path))
	}
	sort.Strings(names)

	return names
}
