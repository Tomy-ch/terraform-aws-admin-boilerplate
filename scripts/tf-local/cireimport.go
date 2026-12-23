package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/publicdiag"
	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/workdir"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// state の取り込み直しの入口（ci.mk の CI_REIMPORT。ADR-0602 決定13）の段。VPC Block Public Access の create が、AWS 側では
// 宣言どおりに入ったのに provider の waiter に失敗にされて taint されたときに、AWS の resource を変えずに state だけを直す。
// 原因と撤回の条件は usecases/account-baseline/README.md の故障モードの表、手順は docs/setup/account-baseline.md 3.3 が持つ。
//
//	ci-prepare（-mode reimport）・ci-init の後に、ci-reimport-targets（terraform）が state の中の taint された対象の
//	instance から region を求め、ci-reimport-check（aws）がそれぞれで AWS 側が宣言の mode で update-complete であることを
//	読み取りで確かめる。ci-reimport-import（terraform）が、taint がまだ付いていることを確かめ直してから、region ごとに
//	state から外して `<region>@<region>` で import し、ci-reimport-show（terraform）が取り込んだ state の id・region・mode
//	を確かめる。対象が無ければ、AWS の設定を読まず、state も変えずに終わる。CI の段は terraform と aws の stderr を公開の
//	ログへ流さない（ADR-0602 決定13）。
//
// 管理アカウントの identity root（identityRecoveryRoot）では、同じ4つの段が、回復の対象として宣言された taint を外す
// （identity_recovery.go）。

const (
	ciModeReimport = "reimport"

	stageReimportTargets = "reimport-targets"
	stageReimportCheck   = "reimport-check"
	stageReimportImport  = "reimport-import"

	stepBPADescribe  = "ec2-describe-vpc-block-public-access-options"
	stepBPAStateList = "terraform-state-list"
	stepBPAStateRm   = "terraform-state-rm"
	stepBPAImport    = "terraform-import"
	stepBPAShow      = "terraform-show-state"

	bpaAddressFormat = `module.account_baseline.module.regional_controls.aws_vpc_block_public_access_options.this["%s"]`
	bpaMode          = "block-bidirectional"
	bpaComplete      = "update-complete"
)

var (
	// bpaSummary と bpaDetail は、provider の waiter が default-state を見て create を失敗にした診断の summary と detail。
	bpaSummary = regexp.MustCompile(`^waiting for VPC Block Public Access Options \(([a-z]{2}(?:-[a-z]+)+-[0-9])\) create$`)
	bpaDetail  = regexp.MustCompile(`^unexpected state 'default-state', wanted target 'update-complete'`)
	// bpaAddressPattern は bpaAddressFormat の region を取り出す。
	bpaAddressPattern = regexp.MustCompile(`^module\.account_baseline\.module\.regional_controls\.aws_vpc_block_public_access_options\.this\["([a-z]{2}(?:-[a-z]+)+-[0-9])"\]$`)

	errBPANotReady  = xerrors.New("❌ AWS 側の VPC Block Public Access が、宣言の mode で update-complete になっていません。反映を待ってからやり直してください")
	errBPAAWS       = xerrors.New("❌ VPC Block Public Access の設定を AWS から読めません")
	errBPATerraform = xerrors.New("❌ terraform の state の操作が失敗しました")
	errBPAState     = xerrors.New("❌ 取り込んだ state が、region と宣言の mode を持っていません")
	errBPAShow      = xerrors.New("❌ terraform show -json の state を読めません")

	errReimportNotReady = xerrors.New("❌ state の取り込み直しの前の段が終わっていません")
	errBPAMoved         = xerrors.New("❌ 確かめた後に、state の taint が変わりました。起動し直してください")
)

func bpaAddress(region string) string {
	return fmt.Sprintf(bpaAddressFormat, region)
}

// bpaReady は、`aws ec2 describe-vpc-block-public-access-options --output json` の応答が、account と region の設定で、
// mode が bpaMode、状態が update-complete であることです。
func bpaReady(raw []byte, account, region string) error {
	var out struct {
		Options *struct {
			AwsAccountID string `json:"AwsAccountId"`
			AwsRegion    string `json:"AwsRegion"`
			State        string `json:"State"`
			Mode         string `json:"InternetGatewayBlockMode"`
		} `json:"VpcBlockPublicAccessOptions"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.Options == nil {
		return xerrors.Wrapf(errBPAAWS, "%s の応答を読めません", region)
	}
	o := out.Options
	if o.AwsAccountID != account || o.AwsRegion != region {
		return xerrors.Wrapf(errBPAAWS, "%s の応答が、別のアカウントか region の設定です", region)
	}
	// 応答の値は公開の面へ出さない。宣言と違う欄の名前だけを出す。
	var wrong []string
	if o.Mode != bpaMode {
		wrong = append(wrong, "mode")
	}
	if o.State != bpaComplete {
		wrong = append(wrong, "状態")
	}
	if len(wrong) > 0 {
		return xerrors.Wrapf(errBPANotReady, "%s: %s が宣言と違います", region, strings.Join(wrong, "・"))
	}

	return nil
}

// bpaCLIArgs は、TF_CLI_ARGS_<サブコマンド> に渡す値です。terraform は値を shell の語の規則で分けるので、それぞれを
// 単引用符で囲み、address の二重引用符を残す。値は bpaAddress と形を確かめた region から組み、単引用符を含まない。
func bpaCLIArgs(values ...string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = "'" + v + "'"
	}

	return strings.Join(quoted, " ")
}

// bpaTerraform は、root で terraform の段を起動して stdout を返します。extra は環境に足す値（TF_CLI_ARGS_<サブコマンド>）。
// stderr は公開のログへ出さず、ランナーの中の全文（s.Out）にだけ足す（ADR-0602 決定13）。
func bpaTerraform(d deps, s ciState, step string, extra ...string) ([]byte, error) {
	var out, errOut bytes.Buffer
	cmd := d.tool(context.Background(), s.Dir, localEnv(d.environ, s.Profile, append([]string{"AWS_REGION=" + s.Region}, extra...)...), step)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	code, err := toolrun.Exec(cmd)
	if werr := appendPrivate(s, errOut.Bytes()); werr != nil {
		return nil, errors.Join(err, werr)
	}
	if err != nil {
		return nil, xerrors.Wrap(err, step)
	}
	if code != 0 {
		return nil, xerrors.Wrapf(errBPATerraform, "%s: exit status %d", step, code)
	}

	return out.Bytes(), nil
}

// appendPrivate は、CI の段の stderr を、ランナーの中の全文（s.Out）に足します。空なら何もしない。全文は公開の面へ
// 出さない。
func appendPrivate(s ciState, raw []byte) error {
	if len(raw) == 0 {
		return nil
	}
	f, err := appendOut(s)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = f.Write(raw)

	return xerrors.Wrap(err, "全文")
}

// bpaRunAWS は、region で aws の段を起動します。失敗したときは許可の文法に当たる欄だけを出す（ciRunTool）。
func bpaRunAWS(d deps, s ciState, work, region, step string) ([]byte, error) {
	return ciRunTool(d.tool, work, localEnv(d.environ, s.Profile, "AWS_REGION="+region), step, d.stderr)
}

// bpaShown は、`terraform show -json` の state の resource のうち読む欄です。
type bpaShown struct {
	Values  map[string]any `json:"values"`
	Tainted bool           `json:"tainted"`
}

// bpaShowValues は、`terraform show -json` の state から、address ごとの resource を返します。resource が1つも無い
// state は values を持たないので、空を返します。
func bpaShowValues(raw []byte) (map[string]bpaShown, error) {
	type module struct {
		Resources []struct {
			Address string `json:"address"`
			bpaShown
		} `json:"resources"`
		ChildModules []json.RawMessage `json:"child_modules"`
	}
	var show *struct {
		Values *struct {
			RootModule json.RawMessage `json:"root_module"`
		} `json:"values"`
	}
	if err := json.Unmarshal(raw, &show); err != nil || show == nil {
		return nil, errBPAShow
	}
	values := map[string]bpaShown{}
	if show.Values == nil {
		return values, nil
	}
	pending := []json.RawMessage{show.Values.RootModule}
	for len(pending) > 0 {
		var m module
		if err := json.Unmarshal(pending[0], &m); err != nil {
			return nil, xerrors.Wrap(errBPAShow, "module")
		}
		pending = append(pending[1:], m.ChildModules...)
		for _, r := range m.Resources {
			values[r.Address] = r.bpaShown
		}
	}

	return values, nil
}

// bpaTaintedRegions は、state の中で taint された VPC Block Public Access の instance の region を、並べて返します。
// region の key が公開の文法（publicdiag.IsRegion）に当たらない instance があれば、値を出さずに件数で失敗します。
func bpaTaintedRegions(values map[string]bpaShown) ([]string, error) {
	var regions []string
	odd := 0
	for addr, v := range values {
		m := bpaAddressPattern.FindStringSubmatch(addr)
		if m == nil || !v.Tainted {
			continue
		}
		if !publicdiag.IsRegion(m[1]) {
			odd++
			continue
		}
		regions = append(regions, m[1])
	}
	if odd > 0 {
		return nil, xerrors.Wrapf(errBPAState, "taint された instance のうち %d 件の key を region として読めません", odd)
	}
	slices.Sort(regions)

	return regions, nil
}

// bpaCheckRegions は、regions のそれぞれで AWS 側の設定が bpaMode で update-complete であることを読み取りで確かめます。
// 1つでも違えば、そこで止めます。
func bpaCheckRegions(d deps, s ciState, regions []string, stdout io.Writer) error {
	work, cleanup, err := workdir.Temp("", "tf-local-bpa-")
	if err != nil {
		return xerrors.Wrap(err, "作業ディレクトリ")
	}
	defer cleanup()
	for _, r := range regions {
		out, err := bpaRunAWS(d, s, work, r, stepBPADescribe)
		if err != nil {
			return xerrors.Join(errBPAAWS, err)
		}
		if err := bpaReady(out, s.Account, r); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(stdout, "%s: %s・%s\n", r, bpaMode, bpaComplete); err != nil {
			return err
		}
	}

	return nil
}

// bpaImportRegions は、regions のそれぞれで、resource が state に在れば外し、`<region>@<region>` で import します。
// region の無い import は provider の既定のリージョンを state に書く。途中で落ちても、やり直せば state に無い region は
// import だけをする。
func bpaImportRegions(d deps, s ciState, regions []string, stdout io.Writer) error {
	// 確かめの段の後に state が直っていれば、taint の無い instance を外すことになる。外す前に確かめ直す。
	raw, err := bpaTerraform(d, s, stepBPAShow)
	if err != nil {
		return err
	}
	values, err := bpaShowValues(raw)
	if err != nil {
		return err
	}
	tainted, err := bpaTaintedRegions(values)
	if err != nil {
		return err
	}
	if !slices.Equal(tainted, regions) {
		return xerrors.Wrapf(errBPAMoved, "確かめた region %s、いまの taint %s", strings.Join(regions, ","), strings.Join(tainted, ","))
	}
	for _, r := range regions {
		addr := bpaAddress(r)
		// address で絞った state list は、無い address で失敗するので、すべてを引いて探す。
		listed, err := bpaTerraform(d, s, stepBPAStateList)
		if err != nil {
			return err
		}
		if slices.Contains(strings.Split(strings.TrimSpace(string(listed)), "\n"), addr) {
			if _, err := bpaTerraform(d, s, stepBPAStateRm, "TF_CLI_ARGS_state_rm="+bpaCLIArgs(addr)); err != nil {
				return err
			}
		}
		if _, err := bpaTerraform(d, s, stepBPAImport, "TF_CLI_ARGS_import=-input=false -no-color "+bpaCLIArgs(addr, r+"@"+r)); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(stdout, "%s: 取り込み直しました\n", r); err != nil {
			return err
		}
	}

	return nil
}

// bpaVerifyRegions は、取り込んだ後の state で、region のそれぞれの resource が taint されておらず、id と region と
// aws_region がその region で、internet_gateway_block_mode が bpaMode であることを確かめます。
func bpaVerifyRegions(d deps, s ciState, regions []string, stdout io.Writer) error {
	raw, err := bpaTerraform(d, s, stepBPAShow)
	if err != nil {
		return err
	}
	values, err := bpaShowValues(raw)
	if err != nil {
		return err
	}
	for _, r := range regions {
		shown, ok := values[bpaAddress(r)]
		if !ok {
			return xerrors.Wrapf(errBPAState, "%s が state にありません", r)
		}
		if shown.Tainted {
			return xerrors.Wrapf(errBPAState, "%s が taint されたままです", r)
		}
		v := shown.Values
		var wrong []string
		for _, f := range []struct {
			name string
			want any
		}{{"id", r}, {"region", r}, {"aws_region", r}, {"internet_gateway_block_mode", bpaMode}} {
			if v[f.name] != f.want {
				wrong = append(wrong, f.name)
			}
		}
		if len(wrong) > 0 {
			// 値は公開の面へ出さない。欄の名前だけを出す。
			return xerrors.Wrapf(errBPAState, "%s: %s が宣言と違います", r, strings.Join(wrong, "・"))
		}
		if _, err := fmt.Fprintf(stdout, "%s: id・region %s、mode %s\n", r, r, bpaMode); err != nil {
			return err
		}
	}

	return nil
}

// reimportReady は、state が取り込み直しの入口のもので、失敗した段が無く、stages がすべて終わっていることです。
func reimportReady(s ciState, stages ...string) error {
	if s.Mode != ciModeReimport {
		return xerrors.Wrapf(errReimportNotReady, "state は %s の入口のものです", s.Mode)
	}
	if s.Stage != "" {
		return xerrors.Wrapf(errReimportNotReady, "%s の段が失敗しています", s.Stage)
	}
	for _, stage := range stages {
		if !slices.Contains(s.Done, stage) {
			return xerrors.Wrapf(errReimportNotReady, "%s の段が終わっていません", stage)
		}
	}

	return nil
}

// ciReimportTargetsStep は ci-reimport-targets です。前の試みの印を外してから、state の中の taint された対象の instance の
// region を求めて、state に残します。対象が無ければ空のまま終わります。terraform だけを起動する。
func ciReimportTargetsStep(args []string, d deps, stdout io.Writer) (string, error) {
	var declPath string
	statePath, err := ciStepArgs("ci-reimport-targets", args, d, func(fs *flag.FlagSet) { fs.StringVar(&declPath, "decl", "", "") })
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if err := reimportReady(s, stagePrepare, stageInit); err != nil {
		return "", err
	}
	if err := identityRootGuard(s.Root); err != nil {
		return "", err
	}
	s.Done = slices.DeleteFunc(s.Done, func(stage string) bool {
		return stage == stageReimportTargets || stage == stageReimportCheck || stage == stageReimportImport
	})
	s.BPARegions, s.IdentityTargets = nil, nil
	if err := s.save(statePath); err != nil {
		return "", err
	}
	if s.Root == identityRecoveryRoot {
		targets, err := identityReadTargets(d, s, declPath)
		if err != nil {
			return "", err
		}
		for _, t := range targets {
			if _, err := fmt.Fprintf(stdout, "%s: taint されています\n", t.Label); err != nil {
				return "", err
			}
		}
		s.IdentityTargets = targets
		s.done(stageReimportTargets)
		if len(targets) == 0 {
			return "✅ 回復の対象として宣言された taint は state にありません。何も変えません", s.save(statePath)
		}

		return fmt.Sprintf("✅ 回復の対象として宣言された taint は %d 件です", len(targets)), s.save(statePath)
	}
	raw, err := bpaTerraform(d, s, stepBPAShow)
	if err != nil {
		return "", err
	}
	values, err := bpaShowValues(raw)
	if err != nil {
		return "", err
	}
	regions, err := bpaTaintedRegions(values)
	if err != nil {
		return "", err
	}
	for _, r := range regions {
		if _, err := fmt.Fprintf(stdout, "%s: taint されています\n", r); err != nil {
			return "", err
		}
	}
	s.BPARegions = regions
	s.done(stageReimportTargets)
	if len(regions) == 0 {
		return "✅ taint された VPC Block Public Access は state にありません。何も変えません", s.save(statePath)
	}

	return fmt.Sprintf("✅ taint された VPC Block Public Access は %d region です", len(regions)), s.save(statePath)
}

// ciReimportCheckStep は ci-reimport-check です。ci-reimport-targets が残した region のそれぞれで、AWS 側の設定が
// 宣言どおりであることを確かめます。1つでも宣言どおりでなければ、state に触る前に止めます。対象が無ければ AWS を
// 読まずに終わります。aws だけを起動する。
func ciReimportCheckStep(args []string, d deps, stdout io.Writer) (string, error) {
	statePath, err := ciStepArgs("ci-reimport-check", args, d, nil)
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if err := reimportReady(s, stageReimportTargets); err != nil {
		return "", err
	}
	s.Done = slices.DeleteFunc(s.Done, func(stage string) bool { return stage == stageReimportCheck || stage == stageReimportImport })
	if err := s.save(statePath); err != nil {
		return "", err
	}
	if s.Root == identityRecoveryRoot {
		if err := identityCheckTargets(d, s, s.IdentityTargets, stdout); err != nil {
			return "", err
		}
		s.done(stageReimportCheck)
		if len(s.IdentityTargets) == 0 {
			return "✅ 確かめる対象はありません", s.save(statePath)
		}

		return fmt.Sprintf("✅ %d 件は、state に記録された同じ実体が AWS に在り、作成を終えています。state の taint だけを外します", len(s.IdentityTargets)), s.save(statePath)
	}
	if err := bpaCheckRegions(d, s, s.BPARegions, stdout); err != nil {
		return "", err
	}
	s.done(stageReimportCheck)
	if len(s.BPARegions) == 0 {
		return "✅ 確かめる対象はありません", s.save(statePath)
	}

	return fmt.Sprintf("✅ taint された VPC Block Public Access の %d region は、AWS 側で宣言のとおりです。state だけを取り込み直します", len(s.BPARegions)), s.save(statePath)
}

// ciReimportImportStep は ci-reimport-import です。ci-reimport-check が残した region を取り込み直します。
func ciReimportImportStep(args []string, d deps, stdout io.Writer) (string, error) {
	var declPath string
	statePath, err := ciStepArgs("ci-reimport-import", args, d, func(fs *flag.FlagSet) { fs.StringVar(&declPath, "decl", "", "") })
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if err := reimportReady(s, stageReimportTargets, stageReimportCheck); err != nil {
		return "", err
	}
	s.Done = slices.DeleteFunc(s.Done, func(stage string) bool { return stage == stageReimportImport })
	if err := s.save(statePath); err != nil {
		return "", err
	}
	if s.Root == identityRecoveryRoot {
		if len(s.IdentityTargets) > 0 {
			if err := identityUntaintTargets(d, s, declPath, stdout); err != nil {
				return "", err
			}
		}
		s.done(stageReimportImport)
		if len(s.IdentityTargets) == 0 {
			return "✅ taint を外す対象はありません", s.save(statePath)
		}

		return "✅ state の taint を外しました", s.save(statePath)
	}
	if len(s.BPARegions) > 0 {
		if err := bpaImportRegions(d, s, s.BPARegions, stdout); err != nil {
			return "", err
		}
	}
	s.done(stageReimportImport)
	if len(s.BPARegions) == 0 {
		return "✅ 取り込み直す対象はありません", s.save(statePath)
	}

	return "✅ state を取り込み直しました", s.save(statePath)
}

// ciReimportShowStep は ci-reimport-show です。取り込み直した region のそれぞれで、state が宣言どおりかを確かめます。
func ciReimportShowStep(args []string, d deps, stdout io.Writer) (string, error) {
	statePath, err := ciStepArgs("ci-reimport-show", args, d, nil)
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if err := reimportReady(s, stageReimportTargets, stageReimportCheck, stageReimportImport); err != nil {
		return "", err
	}
	if s.Root == identityRecoveryRoot {
		if len(s.IdentityTargets) == 0 {
			return "✅ taint を外した対象はありません", nil
		}
		if err := identityVerifyTargets(d, s, stdout); err != nil {
			return "", err
		}

		return "✅ taint は外れ、確かめた実体を指しています。plan-admin-identity で置換が消えたことを確かめてください（docs/setup/organization-baseline.md 3.3、docs/setup/member-bootstrap.md 3.2）", nil
	}
	if len(s.BPARegions) == 0 {
		return "✅ 取り込み直した対象はありません", nil
	}
	if err := bpaVerifyRegions(d, s, s.BPARegions, stdout); err != nil {
		return "", err
	}

	return "✅ 取り込んだ state は region と宣言の mode を持っています。apply を走らせ直す前に、docs/setup/account-baseline.md 3.3 のとおり plan で VPC Block Public Access の replace が消えたことを確かめてください", nil
}

// bpaDefaultState は、error の診断が、provider の waiter が default-state を見て VPC BPA の create を失敗にしたもの
// （bpaSummary・bpaDetail）であれば、その region を返します。
func bpaDefaultState(diag streamDiagnostic) (string, bool) {
	if !strings.Contains(diag.Address, ".aws_vpc_block_public_access_options.") || !bpaDetail.MatchString(diag.Detail) {
		return "", false
	}
	m := bpaSummary.FindStringSubmatch(diag.Summary)
	if m == nil || !publicdiag.IsRegion(m[1]) {
		return "", false
	}

	return m[1], true
}

// reimportEnvs は、取り込み直しの入口（ci.mk の ci-reimport-<env>-workload）を持つ env。
var reimportEnvs = []string{"admin", "security", "log-archive", "dev", "stg", "prd"}

// reimportWorkflow は、env の取り込み直しの workflow のファイル名です。管理アカウントの workflow は env の接尾辞を持たない。
func reimportWorkflow(env string) string {
	if env == "admin" {
		return "terraform-reimport.yaml"
	}

	return "terraform-reimport-" + env + ".yaml"
}

// bpaRecovery は、d に bpaDefaultState の診断の region があれば、回復の1行を返します。env に取り込み直しの入口が
// あれば、その workflow を名指し、無い env では手順書を名指します。診断が無ければ nil です。
func bpaRecovery(d streamDiag, env string) []string {
	if len(d.BPARegions) == 0 {
		return nil
	}
	regions := strings.Join(slices.Compact(slices.Sorted(slices.Values(d.BPARegions))), ",")
	if !slices.Contains(reimportEnvs, env) {
		return []string{fmt.Sprintf("回復: apply を走らせ直さない（replace は別の region の BPA を off にする）。env %s には"+
			"取り込み直しの入口が無い。region %s の state の扱いは docs/setup/account-baseline.md 3.3 を見る", env, regions)}
	}

	return []string{fmt.Sprintf("回復: apply を走らせ直さない（replace は別の region の BPA を off にする）。AWS 側が update-complete に"+
		"なってから、.github/workflows/%s を起動して region %s の state を取り込み直す（docs/setup/account-baseline.md 3.3）",
		reimportWorkflow(env), regions)}
}
