package cientry

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ops-migrate の role の段（deployment-identity/ADR-0201 決定27）。記録を置く env の identity root は段を持たず、ほかの env の
// identity root は `locals` の [OpsStageLocal] に段を持つ。
const (
	// OpsStageLocal は、identity root が記録の鍵を引くか（段2 なら true）の local の名前。
	OpsStageLocal = "ops_ledger_key_lookup"
	// LedgerEnv は、記録の Bucket と鍵を置く env。
	LedgerEnv      = "log-archive"
	opsStageModule = "deployment_identity"
	// scpStageEnv の identity root は、段を organization-baseline の SCP の記録を守る分にも渡す（ops-ledger/ADR-0105 決定4）。
	scpStageEnv    = "admin"
	scpStageModule = "organization_baseline"
	scpStageInput  = "protect_ops_ledger"
)

var (
	// ErrStageParse は段を読めないエラー。
	ErrStageParse = xerrors.New("identity root の ops-migrate の段を解釈できません")
	// ErrStage は段が登録簿と合わないエラー。
	ErrStage = xerrors.New("identity root の ops-migrate の段が登録簿と一致しません")
)

// ParseOpsStage は identity root の Terraform のソース src の `locals` の [OpsStageLocal] を返します。すべての `locals` を
// 通じて無ければ found を偽にします。2つ以上在るか、値が bool のリテラルでなければ [ErrStageParse] です。
func ParseOpsStage(src []byte, filename string) (value, found bool, err error) {
	file, diags := hclsyntax.ParseConfig(src, filename, hcl.InitialPos)
	if diags.HasErrors() {
		return false, false, xerrors.Wrap(ErrStageParse, diags.Error())
	}
	// hclsyntax.ParseConfig の返す本体は常に *hclsyntax.Body。
	body := file.Body.(*hclsyntax.Body)
	var attrs []*hclsyntax.Attribute
	for _, block := range body.Blocks {
		if block.Type != "locals" {
			continue
		}
		if a, ok := block.Body.Attributes[OpsStageLocal]; ok {
			attrs = append(attrs, a)
		}
	}
	switch len(attrs) {
	case 0:
		return false, false, nil
	case 1:
	default:
		return false, false, xerrors.Wrap(ErrStageParse, fmt.Sprintf("%s: locals の %s が %d 個です（1個を期待）", filename, OpsStageLocal, len(attrs)))
	}
	lit, ok := attrs[0].Expr.(*hclsyntax.LiteralValueExpr)
	if !ok || lit.Val.Type() != cty.Bool || lit.Val.IsNull() {
		return false, false, xerrors.Wrap(ErrStageParse, fmt.Sprintf("%s %d 行目: %s が true か false のリテラルではありません", filename, attrs[0].SrcRange.Start.Line, OpsStageLocal))
	}
	return lit.Val.True(), true, nil
}

// OpsStageRepo は、リポジトリ repo の `env/<env>/identity/main.tf` から、[LedgerEnv] のほかの env の段を読みます。
// [LedgerEnv] の root が段を持つか、ほかの root が段を持たないか、段が module に届かなければ（checkOpsStageWiring）
// [ErrStageParse] です。identity root が1つも無いか、
// [LedgerEnv] のほかに無ければ [ErrStageParse] です。
func OpsStageRepo(repo string) (map[string]bool, error) {
	r, err := os.OpenRoot(repo)
	if err != nil {
		return nil, xerrors.Wrap(err, "open "+repo)
	}
	defer func() { _ = r.Close() }()
	files, err := fs.Glob(r.FS(), "env/*/identity/main.tf")
	if err != nil {
		return nil, xerrors.Wrap(err, "glob env/*/identity/main.tf")
	}
	out := map[string]bool{}
	for _, f := range files {
		env := strings.Split(f, "/")[1]
		src, err := r.ReadFile(f)
		if err != nil {
			return nil, xerrors.Wrap(err, "read "+f)
		}
		value, found, err := ParseOpsStage(src, f)
		if err == nil {
			err = checkOpsStageWiring(src, f, env != LedgerEnv)
		}
		if err == nil && env == scpStageEnv {
			err = checkSCPStageWiring(src, f)
		}
		switch {
		case err != nil:
			return nil, err
		case env == LedgerEnv && found:
			return nil, xerrors.Wrap(ErrStageParse, fmt.Sprintf("%s: 記録を置く env の identity root は %s を持ちません", f, OpsStageLocal))
		case env == LedgerEnv:
			continue
		case !found:
			return nil, xerrors.Wrap(ErrStageParse, fmt.Sprintf("%s: locals に %s がありません", f, OpsStageLocal))
		}
		out[env] = value
	}
	if len(out) == 0 {
		return nil, xerrors.Wrap(ErrStageParse, LedgerEnv+" のほかの env の identity root がありません")
	}
	return out, nil
}

// CheckOpsStage は、ops-migrate の種別の拒否を確かめ始める時点が、stages（env → 段2 か）と合うことを見ます。
// [DeniedAfterStage2] の種別は、すべての env が段1（false）のときに限り、[DeniedAlways] の種別は、すべての env が
// 段2（true）のときに限ります。合わなければ [ErrStage] です。
func CheckOpsStage(stages map[string]bool) error {
	return std.checkOpsStage(stages)
}

func (r registry) checkOpsStage(stages map[string]bool) error {
	if len(stages) == 0 {
		return xerrors.Wrap(ErrStage, "段を読んだ identity root がありません")
	}
	var ops []Kind
	for _, k := range r {
		if slices.Contains(opsKinds, k.Name) {
			ops = append(ops, k)
		}
	}
	if len(ops) == 0 {
		return xerrors.Wrap(ErrStage, "登録簿に ops-migrate の種別がありません")
	}
	envs := slices.Sorted(maps.Keys(stages))
	for _, k := range ops {
		want := k.AssumeDeniedFrom == DeniedAlways
		var off []string
		for _, e := range envs {
			if stages[e] != want {
				off = append(off, e)
			}
		}
		if len(off) > 0 {
			return xerrors.Wrap(ErrStage, fmt.Sprintf("種別 %s は段%d を前提にしますが、%s の %s が %v ではありません（%s）",
				k.Name, map[bool]int{false: 1, true: 2}[want], path.Join("env", "<env>", "identity"), OpsStageLocal, want, strings.Join(off, ", ")))
		}
	}
	return nil
}

// checkOpsStageWiring は、src の module "deployment_identity" の [OpsStageLocal] の引数を見ます。wired なら同名の local
// （`local.ops_ledger_key_lookup`）の参照に限り、そうでなければ引数を置かない。local の段を変えても module が既定の段1 の
// まま動く配線を拒む。module がちょうど1つでなければ [ErrStageParse] です。
func checkOpsStageWiring(src []byte, filename string, wired bool) error {
	file, diags := hclsyntax.ParseConfig(src, filename, hcl.InitialPos)
	if diags.HasErrors() {
		return xerrors.Wrap(ErrStageParse, diags.Error())
	}
	var mods []*hclsyntax.Block
	for _, block := range file.Body.(*hclsyntax.Body).Blocks {
		if block.Type == "module" && len(block.Labels) == 1 && block.Labels[0] == opsStageModule {
			mods = append(mods, block)
		}
	}
	if len(mods) != 1 {
		return xerrors.Wrap(ErrStageParse, fmt.Sprintf("%s: module %q が %d 個です（1個を期待）", filename, opsStageModule, len(mods)))
	}
	attr, ok := mods[0].Body.Attributes[OpsStageLocal]
	switch {
	case !wired && ok:
		return xerrors.Wrap(ErrStageParse, fmt.Sprintf("%s: 記録を置く env の module.%s は %s を持ちません", filename, opsStageModule, OpsStageLocal))
	case !wired:
		return nil
	case !ok:
		return xerrors.Wrap(ErrStageParse, fmt.Sprintf("%s: module.%s に %s がありません", filename, opsStageModule, OpsStageLocal))
	}
	trav, ok := attr.Expr.(*hclsyntax.ScopeTraversalExpr)
	if ok && len(trav.Traversal) == 2 && trav.Traversal.RootName() == "local" {
		if step, isAttr := trav.Traversal[1].(hcl.TraverseAttr); isAttr && step.Name == OpsStageLocal {
			return nil
		}
	}
	return xerrors.Wrap(ErrStageParse, fmt.Sprintf("%s %d 行目: module.%s の %s が local.%s ではありません", filename, attr.SrcRange.Start.Line, opsStageModule, OpsStageLocal, OpsStageLocal))
}

// checkSCPStageWiring は、管理アカウントの identity root の module.organization_baseline が、SCP の記録を守る分の入力に段の
// local をそのまま渡すかを見ます。渡さなければ [ErrStageParse] です。
func checkSCPStageWiring(src []byte, filename string) error {
	file, diags := hclsyntax.ParseConfig(src, filename, hcl.InitialPos)
	if diags.HasErrors() {
		return xerrors.Wrap(ErrStageParse, diags.Error())
	}
	var mods []*hclsyntax.Block
	for _, block := range file.Body.(*hclsyntax.Body).Blocks {
		if block.Type == "module" && len(block.Labels) == 1 && block.Labels[0] == scpStageModule {
			mods = append(mods, block)
		}
	}
	if len(mods) != 1 {
		return xerrors.Wrap(ErrStageParse, fmt.Sprintf("%s: module %q が %d 個です（1個を期待）", filename, scpStageModule, len(mods)))
	}
	attr, ok := mods[0].Body.Attributes[scpStageInput]
	if !ok {
		return xerrors.Wrap(ErrStageParse, fmt.Sprintf("%s: module.%s に %s がありません", filename, scpStageModule, scpStageInput))
	}
	trav, ok := attr.Expr.(*hclsyntax.ScopeTraversalExpr)
	if ok && len(trav.Traversal) == 2 && trav.Traversal.RootName() == "local" {
		if step, isAttr := trav.Traversal[1].(hcl.TraverseAttr); isAttr && step.Name == OpsStageLocal {
			return nil
		}
	}

	return xerrors.Wrap(ErrStageParse, fmt.Sprintf("%s %d 行目: module.%s の %s が local.%s ではありません", filename, attr.SrcRange.Start.Line, scpStageModule, scpStageInput, OpsStageLocal))
}
