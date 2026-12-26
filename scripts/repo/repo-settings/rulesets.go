package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

// rulesetsDir は、ruleset の宣言の置き場。保護対象の種類（線の役割とデプロイブランチ）ごとに `<種類>.json` を1つ持つ
// （ADR-0603 決定35）。生成する範囲は .github/settings/README.md の rulesets/ 節。
const rulesetsDir = ".github/settings/rulesets"

// ruleset の対象の区分。Static Analysis で値の違う規則を分ける。
const (
	roleLine   = "line"
	roleDeploy = "deploy"
)

// contextGate は、線の ruleset が required とする gate の context（ADR-0603 決定35）。
const contextGate = "ci-gate"

// env を持つデプロイブランチの ruleset が、plan の前と後に required とする context（ADR-0603 決定31・37）。
// contextDeploySource は出所の検査の context の接頭辞で、required とするのは宛先ごとの名前（[deploySourceContext]）
// だけである。同じ head の commit の昇格の Pull Request の間で、宛先に依る判定を同じ名前で報告すると、ほかの宛先の
// 成功が、その宛先の失敗と区別できない。
const (
	contextDeploySource = "deploy-source-check"
	contextLineGate     = "line-gate"
)

// deploySourceContext は、env のデプロイブランチの ruleset が required とする、その宛先だけの出所の検査の context。
func deploySourceContext(env string) string { return contextDeploySource + "-" + env }

var (
	errStaleRuleset   = xerrors.New("宣言に無い ruleset のファイルがあります。消える ruleset の宣言なので、ファイルを消してください")
	errMissingRuleset = xerrors.New("ruleset の宣言がありません。同じ区分（線かデプロイブランチ）のファイルを写し、name をファイル名に直してから、make repo-settings-apply で対象と required を生成してください")
	errRulesetSpec    = xerrors.New("ruleset の宣言の対象と required を組めません")
)

// rulesetSpec は、branches.json と checks.json が求める ruleset の宣言1件。name はファイル名から .json を除いたもので、
// 宣言の name と等しい。include と contexts は、生成する区間の値。
type rulesetSpec struct {
	path     string
	name     string
	role     string
	include  string
	contexts []string
}

func rulesetFile(name string) string { return rulesetsDir + "/" + name + ".json" }

// rulesetDecl は、ruleset の宣言1件の、ファイルの今の内容と、生成する区間を置き換えた内容。
type rulesetDecl struct {
	spec     rulesetSpec
	current  []byte
	rendered []byte
}

// readRulesets は ruleset の宣言をすべて読み、検証し、生成する区間を組み直します。順は [rulesetSpecs] のとおりです。
// 書き込みはしません。
func readRulesets(root string, b branches) ([]rulesetDecl, error) {
	checks, err := readChecks(root)
	if err != nil {
		return nil, err
	}
	specs, err := rulesetSpecs(b, checks)
	if err != nil {
		return nil, err
	}
	sources, err := readRulesetSources(root, specs)
	if err != nil {
		return nil, err
	}
	if err := checkStaleRulesets(root, specs); err != nil {
		return nil, err
	}
	out := make([]rulesetDecl, 0, len(specs))
	for i, spec := range specs {
		d, err := renderRuleset(spec, sources[i])
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s", spec.path)
		}
		out = append(out, d)
	}
	if err := checkCoverage(out, rulesetIncludes(b)); err != nil {
		return nil, err
	}
	return out, nil
}

// rulesetSpecs は、保護対象の種類ごとの ruleset を、線の役割、デプロイブランチの宣言の順に返します。線の役割と同じ名前の
// デプロイブランチは、ファイルが1つに重なるので拒みます。
func rulesetSpecs(b branches, checks checksdecl.Decl) ([]rulesetSpec, error) {
	if err := checkPlanEnvs(b, checks); err != nil {
		return nil, err
	}
	var out []rulesetSpec
	seen := map[string]bool{}
	for _, role := range branchdecl.Roles() {
		prefix, _ := b.Lines.Prefix(role)
		out = append(out, rulesetSpec{path: rulesetFile(role), name: role, role: roleLine, include: lineInclude(prefix), contexts: []string{contextGate}})
		seen[role] = true
	}
	for _, d := range b.Deploy {
		if seen[d.Branch] {
			return nil, xerrors.Wrapf(errRulesetSpec, "%s のデプロイブランチ %q が線の役割と同じ名前で、ruleset のファイルが重なります", branchesFile, d.Branch)
		}
		contexts, err := deployContexts(d.Env, checks)
		if err != nil {
			return nil, xerrors.Wrapf(err, "%s", rulesetFile(d.Branch))
		}
		out = append(out, rulesetSpec{path: rulesetFile(d.Branch), name: d.Branch, role: roleDeploy, include: deployInclude(d.Branch), contexts: contexts})
	}
	return out, nil
}

// checkPlanEnvs は、checks.json の plan_env がどれもデプロイブランチの env であることを確かめます —— ほかの env の plan は
// どこでも required にならない。
func checkPlanEnvs(b branches, checks checksdecl.Decl) error {
	for _, c := range checks.Checks {
		if c.PlanEnv == "" {
			continue
		}
		if _, ok := b.DeployForEnv(c.PlanEnv); !ok {
			return xerrors.Wrapf(errRulesetSpec, "%s の %s の plan_env %q の env を持つデプロイブランチがありません", checksdecl.File, c.Name, c.PlanEnv)
		}
	}
	return nil
}

// readRulesetSources は、specs のファイルの内容を specs の順に返します。無いファイルは、すべてを名指して
// [errMissingRuleset] にします。
func readRulesetSources(root string, specs []rulesetSpec) ([][]byte, error) {
	out := make([][]byte, 0, len(specs))
	var missing []string
	for _, s := range specs {
		src, err := os.ReadFile(filepath.Clean(filepath.Join(root, s.path)))
		switch {
		case xerrors.Is(err, os.ErrNotExist):
			missing = append(missing, s.path)
		case err != nil:
			return nil, xerrors.Wrapf(err, readFailedFormat, s.path)
		}
		out = append(out, src)
	}
	if len(missing) > 0 {
		return nil, xerrors.Wrapf(errMissingRuleset, "%s", strings.Join(missing, ", "))
	}
	return out, nil
}

func readChecks(root string) (checksdecl.Decl, error) {
	raw, err := os.ReadFile(filepath.Clean(filepath.Join(root, checksdecl.File)))
	if err != nil {
		return checksdecl.Decl{}, xerrors.Wrapf(err, readFailedFormat, checksdecl.File)
	}
	checks, err := checksdecl.Parse(raw)
	if err != nil {
		return checksdecl.Decl{}, xerrors.Wrapf(err, "%s", checksdecl.File)
	}
	return checks, nil
}

// renderRuleset は宣言を検証し、対象と required の context の一覧を spec の値で組み直します。
func renderRuleset(spec rulesetSpec, src []byte) (rulesetDecl, error) {
	if err := checkRuleset(src, spec); err != nil {
		return rulesetDecl{}, err
	}
	include, checks := []string{spec.include}, statusChecks(spec.contexts)
	rendered, err := renderRegion(src, includePath, include)
	if err != nil {
		return rulesetDecl{}, err
	}
	rendered, err = renderRegion(rendered, contextsPath, checks)
	if err != nil {
		return rulesetDecl{}, err
	}
	if err := verifyRegions(rendered, include, checks); err != nil {
		return rulesetDecl{}, err
	}
	return rulesetDecl{spec: spec, current: src, rendered: rendered}, nil
}

// deployContexts は、env のデプロイブランチの ruleset が required とする context を、その宛先の決定31 の検査、
// checks.json の宣言の順のその env の plan、線の検証の順に返します（ADR-0603 決定12・35）。plan の
// context が出所の検査の名前（接頭辞だけのものを含む）か線の検証と同じ名前か、2つの plan の検査が同じ context を名指す
// ときは失敗します —— 1つの check が2つの required を満たし、片方の検査が走らなくても ruleset は通る。
func deployContexts(env string, checks checksdecl.Decl) ([]string, error) {
	owner := map[string]string{}
	for _, c := range checks.Checks {
		for _, ctx := range c.Contexts {
			switch prev, ok := owner[ctx]; {
			case ctx == contextDeploySource || strings.HasPrefix(ctx, contextDeploySource+"-") || ctx == contextLineGate:
				return nil, xerrors.Wrapf(errRulesetSpec, "%s の %s の context %q は、デプロイブランチの ruleset が別に required とする名前か、出所の検査の名前（%s で始まる）です", checksdecl.File, c.Name, ctx, contextDeploySource)
			case ok && prev != c.Name:
				return nil, xerrors.Wrapf(errRulesetSpec, "%s の %s と %s が同じ context %q を名指しています", checksdecl.File, prev, c.Name, ctx)
			}
			owner[ctx] = c.Name
		}
	}
	out := []string{deploySourceContext(env)}
	for _, c := range checks.Checks {
		if c.PlanEnv == env {
			out = append(out, c.Contexts...)
		}
	}
	return append(out, contextLineGate), nil
}

// statusCheck は、required の context 1件と、その報告元の app。
type statusCheck struct {
	Context       string `json:"context"`
	IntegrationID int    `json:"integration_id"`
}

// statusChecks は、contexts を GitHub Actions の報告に限って required とする一覧（ADR-0603 決定34）を返します。
func statusChecks(contexts []string) []statusCheck {
	out := make([]statusCheck, 0, len(contexts))
	for _, c := range contexts {
		out = append(out, statusCheck{Context: c, IntegrationID: githubActionsAppID})
	}
	return out
}

// checkStaleRulesets は、rulesets/ にある .json が宣言の ruleset のファイルだけであることを確かめます。
func checkStaleRulesets(root string, specs []rulesetSpec) error {
	declared := map[string]bool{}
	for _, s := range specs {
		declared[s.path] = true
	}
	entries, err := os.ReadDir(filepath.Join(root, rulesetsDir))
	if err != nil {
		return xerrors.Wrapf(err, readFailedFormat, rulesetsDir)
	}
	var stale []string
	for _, e := range entries {
		p := rulesetsDir + "/" + e.Name()
		if strings.HasSuffix(e.Name(), ".json") && !declared[p] {
			stale = append(stale, p)
		}
	}
	if len(stale) > 0 {
		return xerrors.Wrapf(errStaleRuleset, "%s", strings.Join(stale, ", "))
	}
	return nil
}

// checkCoverage は、ruleset の対象が互いに重ならず、合わせると保護対象の全集合と一致することを確かめます
// （ADR-0603 決定35）。組み直した内容を読み直し、対象を組む [rulesetSpecs] とは別に得た protected と比べる。
func checkCoverage(decls []rulesetDecl, protected []string) error {
	owner := map[string]string{}
	var all []string
	for _, d := range decls {
		include, err := decodeInclude(d.rendered)
		if err != nil {
			return xerrors.Wrapf(err, "%s", d.spec.path)
		}
		for _, ref := range include {
			if prev, ok := owner[ref]; ok {
				return xerrors.Wrapf(errRulesetPolicy, "%s と %s が同じ対象 %s を持ちます", prev, d.spec.path, ref)
			}
			owner[ref] = d.spec.path
			all = append(all, ref)
		}
	}
	if !slices.Equal(sortedCopy(all), sortedCopy(protected)) {
		return xerrors.Wrapf(errRulesetPolicy, "%s の ruleset の対象を合わせたもの [%s] が、保護対象の全集合 [%s] と一致しません", rulesetsDir, strings.Join(all, ", "), strings.Join(protected, ", "))
	}
	return nil
}

func decodeInclude(src []byte) ([]string, error) {
	var decl struct {
		Conditions struct {
			RefName struct {
				Include []string `json:"include"`
			} `json:"ref_name"`
		} `json:"conditions"`
	}
	if err := json.Unmarshal(src, &decl); err != nil {
		return nil, xerrors.Wrapf(errRegion, "include の解釈: %v", err)
	}
	return decl.Conditions.RefName.Include, nil
}

func sortedCopy(s []string) []string {
	out := append([]string{}, s...)
	sort.Strings(out)
	return out
}

// decodeStatusChecks は、required_status_checks のルールが持つ context の一覧を返します。
func decodeStatusChecks(src []byte) ([]statusCheck, error) {
	var decl struct {
		Rules []struct {
			Type       string `json:"type"`
			Parameters struct {
				Checks []statusCheck `json:"required_status_checks"`
			} `json:"parameters"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(src, &decl); err != nil {
		return nil, xerrors.Wrapf(errRegion, "required_status_checks の解釈: %v", err)
	}
	var out []statusCheck
	for _, r := range decl.Rules {
		if r.Type == ruleStatusChecks {
			out = append(out, r.Parameters.Checks...)
		}
	}
	return out, nil
}
