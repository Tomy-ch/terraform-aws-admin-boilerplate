package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/publicdiag"
	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

// 管理アカウントの identity root で、CI の apply が作成の後に失敗して taint を残した resource の taint を外す段
// （ADR-0602 決定13。ci.mk の ci-reimport-admin-identity）。対象は decl.json が回復の対象として宣言した address だけで、
// 原因と撤回の条件は usecases/organization-baseline/README.md と usecases/state-backend/README.md の故障モードの表が持つ。
//
//	ci-reimport-targets（terraform）は identityReadTargets、ci-reimport-check（aws）は identityCheckTargets、
//	ci-reimport-import（terraform）は identityUntaintTargets、ci-reimport-show（terraform）は identityVerifyTargets を使う。
//	宣言の外の taint が1つでもあれば、targets の段で state に触らずに止める（identityTargets）。

const (
	identityRecoveryRoot = "admin-identity"

	stepIdentityUntaint  = "terraform-untaint"
	stepPermissionSet    = "sso-admin-describe-permission-set"
	stepPermissionSetTag = "sso-admin-list-tags-for-resource"
	stepKMSDescribeKey   = "kms-describe-key"

	identityKindPermissionSet = "permission-set"
	identityKindKey           = "kms-key"

	// memberAccessRole は、立ち上げの中のメンバーで apply-identity の role が引き受ける role（ADR-0604 決定6）。
	memberAccessRole    = "OrganizationAccountAccessRole"
	memberProfile       = "identity-recovery-member"
	permissionSetFormat = `%s["%s"]`
)

var (
	// instance の ID の形は deployment-identity の identity_center_instance_arn の検査と同じ。
	permissionSetARN = regexp.MustCompile(`^arn:aws[a-z-]*:sso:::permissionSet/((?:sso)?ins-[a-zA-Z0-9.-]{16})/ps-[a-zA-Z0-9.-]{16}$`)
	instanceARN      = regexp.MustCompile(`^arn:aws[a-z-]*:sso:::instance/((?:sso)?ins-[a-zA-Z0-9.-]{16})$`)
	accountID        = regexp.MustCompile(`^[0-9]{12}$`)
	keyARN           = regexp.MustCompile(`^arn:(aws[a-z-]*):kms:([a-z0-9-]+):([0-9]{12}):key/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	declKey          = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	declModule       = regexp.MustCompile(`^module\.state_backend_[a-z0-9_]+\.$`)
	// declRootModule・declKeyAddress は、state_backend.module（区切りの . で終わる module の接頭辞）と、その下の state の鍵の
	// 相対 address の形。module の途中で切れた接頭辞を、state_key の前方一致だけで通さない。
	declRootModule = regexp.MustCompile(`^(module\.[a-z0-9_]+\.)+$`)
	declKeyAddress = regexp.MustCompile(`^(module\.[a-z0-9_]+\.)*aws_kms_key\.[a-z0-9_]+$`)
	declName       = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

	errIdentityDecl     = xerrors.New("❌ decl.json の回復の対象の宣言を読めません")
	errIdentityOutside  = xerrors.New("❌ 回復の対象として宣言されていない taint が state にあります。state を変えずに止めます（所有者に返す）")
	errIdentityState    = xerrors.New("❌ taint された対象の state が、宣言の型の識別子を持っていません")
	errIdentityAWS      = xerrors.New("❌ 対象を AWS から読めません。state を変えません")
	errIdentityMismatch = xerrors.New("❌ AWS の実体が、state に記録された実体と違うか、作成を終えていません。state を変えません")
	errIdentityRoot     = xerrors.New("❌ taint を外す入口は管理アカウントの identity root にだけあります")
)

// identityTarget は、ci-reimport-targets が state から読んで後の段へ運ぶ、taint された対象の1件です。Label は宣言から
// 組んだ公開してよい名前で、ID・Instance・Account・Tags は state の値なので公開の面へ出さない。Account は、メンバーの鍵の
// 宣言の env のアカウントを、鍵の ARN と別に state の組織のアカウントから読んだもの。
type identityTarget struct {
	Address  string            `json:"address"`
	Kind     string            `json:"kind"`
	Label    string            `json:"label"`
	ID       string            `json:"id"`
	Instance string            `json:"instance,omitempty"`
	Account  string            `json:"account,omitempty"`
	Tags     map[string]string `json:"tags,omitempty"`
}

type declaredTarget struct {
	kind  string
	label string
	// account は、メンバーの鍵の env のアカウントの resource の address。
	account string
}

// identityDecl は、decl.json の policy_plan のうち、回復の対象を決める欄です。
type identityDecl struct {
	PolicyPlan struct {
		IdentityRecovery *struct {
			PermissionSet     string   `json:"permission_set"`
			PermissionSetKeys []string `json:"permission_set_keys"`
			MemberAccount     string   `json:"member_account"`
		} `json:"identity_recovery"`
		StateBackend *struct {
			Module    string `json:"module"`
			StateKey  string `json:"state_key"`
			Instances map[string][]struct {
				Name         string `json:"name"`
				Env          string `json:"env"`
				StateBackend string `json:"state_backend"`
			} `json:"instances"`
		} `json:"state_backend"`
	} `json:"policy_plan"`
}

// identityDeclared は、decl.json から、回復の対象として宣言された address と、その種類・公開してよい名前を返します。
// permission set は identity_recovery の key、メンバーの鍵は state_backend.instances の admin-identity の接頭辞と
// state_key の相対 address から組み、env のアカウントの address を member_account から組む。立ち上げの中の
// メンバーが無ければ鍵は0件で、欄が欠けるか形が崩れていれば失敗する。
func identityDeclared(raw []byte) (map[string]declaredTarget, error) {
	var d identityDecl
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, xerrors.Wrap(errIdentityDecl, "JSON として読めません")
	}
	ir, sb := d.PolicyPlan.IdentityRecovery, d.PolicyPlan.StateBackend
	if ir == nil || sb == nil {
		return nil, xerrors.Wrap(errIdentityDecl, "identity_recovery か state_backend がありません")
	}
	if ir.PermissionSet == "" || len(ir.PermissionSetKeys) == 0 || ir.MemberAccount == "" {
		return nil, xerrors.Wrap(errIdentityDecl, "permission set の address か key か、メンバーのアカウントの address がありません")
	}
	declared, err := permissionSetTargets(ir.PermissionSet, ir.PermissionSetKeys)
	if err != nil {
		return nil, err
	}
	stateKey, okState := strings.CutPrefix(sb.StateKey, sb.Module)
	if !declRootModule.MatchString(sb.Module) || !okState || !declKeyAddress.MatchString(stateKey) {
		return nil, xerrors.Wrap(errIdentityDecl, "state_backend の鍵の address が module の下にありません")
	}
	// admin-identity のキーの省略は立ち上げの中のメンバーが無いことで、instances の欠落・空と、キーがあって空の配列は
	// 宣言の崩れ（plan.state_backend_write_deny の instances の形の検査と同じ）。
	if len(sb.Instances) == 0 {
		return nil, xerrors.Wrap(errIdentityDecl, "state_backend.instances が無いか空です")
	}
	members, ok := sb.Instances[identityRecoveryRoot]
	if ok && len(members) == 0 {
		return nil, xerrors.Wrap(errIdentityDecl, "state_backend.instances の admin-identity が空です")
	}
	for _, inst := range members {
		if !declModule.MatchString(inst.StateBackend) || !declName.MatchString(inst.Name) || !declName.MatchString(inst.Env) {
			return nil, xerrors.Wrap(errIdentityDecl, "admin-identity の instance の接頭辞か名前か env の形が不正です")
		}
		account := fmt.Sprintf(permissionSetFormat, ir.MemberAccount, inst.Env)
		declared[inst.StateBackend+stateKey] = declaredTarget{identityKindKey, inst.Name + " の state の鍵", account}
	}

	return declared, nil
}

// permissionSetTargets は、permission set の address set の key ごとの instance を、回復の対象として返します。key の形が
// 不正なら errIdentityDecl です。
func permissionSetTargets(set string, keys []string) (map[string]declaredTarget, error) {
	declared := map[string]declaredTarget{}
	for _, k := range keys {
		if !declKey.MatchString(k) {
			return nil, xerrors.Wrap(errIdentityDecl, "permission set の key の形が不正です")
		}
		declared[fmt.Sprintf(permissionSetFormat, set, k)] = declaredTarget{kind: identityKindPermissionSet, label: "permission set " + k}
	}

	return declared, nil
}

// identityTargets は、state の taint された instance を宣言と突き合わせ、対象を address の順に返します。宣言の外の taint
// が1つでもあれば、address を出さずに件数で失敗する。対象の識別子が型の形でなければ失敗する。
func identityTargets(values map[string]bpaShown, declared map[string]declaredTarget) ([]identityTarget, error) {
	var targets []identityTarget
	outside := 0
	for addr, v := range values {
		if !v.Tainted {
			continue
		}
		decl, ok := declared[addr]
		if !ok {
			outside++
			continue
		}
		t, err := identityTargetOf(addr, decl, v.Values, values)
		if err != nil {
			return nil, err
		}
		targets = append(targets, t)
	}
	if outside > 0 {
		return nil, xerrors.Wrapf(errIdentityOutside, "%d 件", outside)
	}
	slices.SortFunc(targets, func(a, b identityTarget) int { return strings.Compare(a.Address, b.Address) })

	return targets, nil
}

// identityTargetOf は、taint された1件の state の値から対象を組みます。メンバーの鍵は、宣言の env のアカウントを values
// の組織のアカウントから読み、鍵の ARN のアカウントと一致することを求める。
func identityTargetOf(addr string, decl declaredTarget, v map[string]any, values map[string]bpaShown) (identityTarget, error) {
	t := identityTarget{Address: addr, Kind: decl.kind, Label: decl.label}
	t.ID, _ = v["arn"].(string)
	switch decl.kind {
	case identityKindPermissionSet:
		t.Instance, _ = v["instance_arn"].(string)
		ps, inst := permissionSetARN.FindStringSubmatch(t.ID), instanceARN.FindStringSubmatch(t.Instance)
		if ps == nil || inst == nil || ps[1] != inst[1] {
			return t, xerrors.Wrapf(errIdentityState, "%s: arn か instance_arn", decl.label)
		}
		var err error
		if t.Tags, err = permissionSetTags(v, decl.label); err != nil {
			return t, err
		}
	case identityKindKey:
		m := keyARN.FindStringSubmatch(t.ID)
		if m == nil {
			return t, xerrors.Wrapf(errIdentityState, "%s: arn", decl.label)
		}
		t.Account, _ = values[decl.account].Values["id"].(string)
		if !accountID.MatchString(t.Account) {
			return t, xerrors.Wrapf(errIdentityState, "%s: env のアカウントを state から読めません", decl.label)
		}
		if m[3] != t.Account {
			return t, xerrors.Wrapf(errIdentityState, "%s: 鍵の ARN のアカウントが、宣言の env のアカウントと違います", decl.label)
		}
	}

	return t, nil
}

// permissionSetTags は、permission set の state の値 v の tags_all を返します。文字列でない値があるか、空なら
// errIdentityState です（permissionSetReady が tag で作成の完了を確かめるので、tag の無い state は確かめられない）。
// 文字列でない値のときも、それまでに読めた tag を返す。
func permissionSetTags(v map[string]any, label string) (map[string]string, error) {
	tags, _ := v["tags_all"].(map[string]any)
	out := map[string]string{}
	for k, raw := range tags {
		s, ok := raw.(string)
		if !ok {
			return out, xerrors.Wrapf(errIdentityState, "%s: tags_all", label)
		}
		out[k] = s
	}
	if len(out) == 0 {
		return out, xerrors.Wrapf(errIdentityState, "%s: tags_all が空です", label)
	}

	return out, nil
}

// identityReadTargets は、state を読み、decl の宣言と突き合わせた対象を返します。
func identityReadTargets(d deps, s ciState, declPath string) ([]identityTarget, error) {
	if declPath == "" {
		return nil, xerrors.Wrap(errUsage, "管理アカウントの identity root では -decl が要ります")
	}
	rawDecl, err := readInRoot(declPath)
	if err != nil {
		return nil, xerrors.Wrap(errIdentityDecl, err.Error())
	}
	declared, err := identityDeclared(rawDecl)
	if err != nil {
		return nil, err
	}
	raw, err := bpaTerraform(d, s, stepBPAShow)
	if err != nil {
		return nil, err
	}
	values, err := bpaShowValues(raw)
	if err != nil {
		return nil, err
	}

	return identityTargets(values, declared)
}

// identityRunAWS は、作業ディレクトリに input を input.json として置き、aws の段を起動します。
func identityRunAWS(d deps, work string, env []string, step string, input any) ([]byte, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, xerrors.Wrap(err, inputFile)
	}
	if err := os.WriteFile(filepath.Join(work, inputFile), raw, 0o600); err != nil {
		return nil, xerrors.Wrap(err, inputFile)
	}
	out, err := ciRunTool(d.tool, work, env, step, d.stderr)
	if err != nil {
		return nil, xerrors.Join(errIdentityAWS, err)
	}

	return out, nil
}

// permissionSetReady は、permission set が state と同じ ARN で読め、state の tag をすべて同じ値で持つことです。
// apply-identity の role の読み取りは所有の tag に限られるので、読めることと tag が揃うことを作成の完了の証拠にする。
func permissionSetReady(describe, tags []byte, t identityTarget) error {
	var ps struct {
		PermissionSet *struct {
			PermissionSetArn string `json:"PermissionSetArn"`
		} `json:"PermissionSet"`
	}
	if err := json.Unmarshal(describe, &ps); err != nil || ps.PermissionSet == nil {
		return xerrors.Wrapf(errIdentityAWS, "%s の応答を読めません", t.Label)
	}
	if ps.PermissionSet.PermissionSetArn != t.ID {
		return xerrors.Wrapf(errIdentityMismatch, "%s: ARN", t.Label)
	}
	var tl struct {
		Tags *[]struct {
			Key   string  `json:"Key"`
			Value *string `json:"Value"`
		} `json:"Tags"`
	}
	if err := json.Unmarshal(tags, &tl); err != nil || tl.Tags == nil {
		return xerrors.Wrapf(errIdentityAWS, "%s の tag の応答を読めません", t.Label)
	}
	got := map[string]string{}
	for _, tag := range *tl.Tags {
		// Value の欠落・null を空の値と読まない。
		if tag.Value == nil {
			return xerrors.Wrapf(errIdentityAWS, "%s の tag の応答を読めません", t.Label)
		}
		got[tag.Key] = *tag.Value
	}
	for k, v := range t.Tags {
		if gv, ok := got[k]; !ok || gv != v {
			// tag の名前と値は公開の面へ出さない。
			return xerrors.Wrapf(errIdentityMismatch, "%s: tag", t.Label)
		}
	}

	return nil
}

// keyReady は、鍵が state と同じ ARN・アカウントの、有効で削除の予約の無い、単一 region の顧客管理の鍵であることです。
func keyReady(describe []byte, t identityTarget, account string) error {
	var out struct {
		KeyMetadata *struct {
			Arn          string  `json:"Arn"`
			AWSAccountID string  `json:"AWSAccountId"`
			KeyState     string  `json:"KeyState"`
			KeyManager   string  `json:"KeyManager"`
			MultiRegion  *bool   `json:"MultiRegion"`
			DeletionDate *string `json:"DeletionDate"`
		} `json:"KeyMetadata"`
	}
	// MultiRegion の欠落を単一 region と読まない。
	if err := json.Unmarshal(describe, &out); err != nil || out.KeyMetadata == nil || out.KeyMetadata.MultiRegion == nil {
		return xerrors.Wrapf(errIdentityAWS, "%s の応答を読めません", t.Label)
	}
	m := out.KeyMetadata
	var wrong []string
	if m.Arn != t.ID || m.AWSAccountID != account {
		wrong = append(wrong, "ARN")
	}
	if m.KeyState != "Enabled" || m.DeletionDate != nil {
		wrong = append(wrong, "状態")
	}
	if m.KeyManager != "CUSTOMER" || *m.MultiRegion {
		wrong = append(wrong, "種類")
	}
	if len(wrong) > 0 {
		return xerrors.Wrapf(errIdentityMismatch, "%s: %s", t.Label, strings.Join(wrong, "・"))
	}

	return nil
}

// memberConfig は、apply-identity の profile を元に、メンバーの OrganizationAccountAccessRole を引き受ける profile の
// aws の config です。資格情報は持たず、元の profile の資格情報で aws CLI が引き受ける。
func memberConfig(source, partition, account, region string) string {
	return fmt.Sprintf("[profile %s]\nrole_arn = arn:%s:iam::%s:role/%s\nsource_profile = %s\nregion = %s\n",
		memberProfile, partition, account, memberAccessRole, source, region)
}

// identityCheckTargets は、対象ごとに、state に記録された同じ実体が AWS に在り、作成を終えた状態にあることを読み取りで
// 確かめます。1件でも確かめられなければ、そこで止める。
func identityCheckTargets(d deps, s ciState, targets []identityTarget, stdout io.Writer) error {
	work, cleanup, err := workdir.Temp("", "tf-local-identity-")
	if err != nil {
		return xerrors.Wrap(err, workDirDetail)
	}
	defer cleanup()
	for _, t := range targets {
		switch t.Kind {
		case identityKindPermissionSet:
			env := localEnv(d.environ, s.Profile, "AWS_REGION="+s.Region)
			describe, err := identityRunAWS(d, work, env, stepPermissionSet, map[string]string{"InstanceArn": t.Instance, "PermissionSetArn": t.ID})
			if err != nil {
				return err
			}
			tags, err := identityRunAWS(d, work, env, stepPermissionSetTag, map[string]string{"InstanceArn": t.Instance, "ResourceArn": t.ID})
			if err != nil {
				return err
			}
			if err := permissionSetReady(describe, tags, t); err != nil {
				return err
			}
		case identityKindKey:
			m := keyARN.FindStringSubmatch(t.ID)
			if m == nil || !publicdiag.IsRegion(m[2]) {
				return xerrors.Wrapf(errIdentityState, "%s: arn", t.Label)
			}
			partition, region, account := m[1], m[2], m[3]
			if account != t.Account {
				return xerrors.Wrapf(errIdentityState, "%s: 鍵の ARN のアカウントが、宣言の env のアカウントと違います", t.Label)
			}
			// 管理アカウント自身の鍵は段4 の実行者が作り、この入口の対象ではない。
			if account == s.Account {
				return xerrors.Wrapf(errIdentityState, "%s: 管理アカウントの鍵です", t.Label)
			}
			config := filepath.Join(work, "config")
			if err := os.WriteFile(config, []byte(memberConfig(s.Profile, partition, account, region)), 0o600); err != nil {
				return xerrors.Wrap(err, "config")
			}
			env := localEnv(d.environ, memberProfile, "AWS_CONFIG_FILE="+config, "AWS_REGION="+region)
			describe, err := identityRunAWS(d, work, env, stepKMSDescribeKey, map[string]string{"KeyId": t.ID})
			if err != nil {
				return err
			}
			if err := keyReady(describe, t, account); err != nil {
				return err
			}
		default:
			return xerrors.Wrapf(errIdentityState, "%s: 種類", t.Label)
		}
		if _, err := fmt.Fprintf(stdout, "%s: 同じ実体が在り、作成を終えています\n", t.Label); err != nil {
			return err
		}
	}

	return nil
}

// identitySameTargets は、state から読み直した対象が、確かめた対象と、照合に使った値（address・識別子・アカウント・tag）で
// 一致することです。
func identitySameTargets(checked, now []identityTarget) bool {
	return slices.EqualFunc(checked, now, func(a, b identityTarget) bool {
		return a.Address == b.Address && a.Kind == b.Kind && a.ID == b.ID && a.Instance == b.Instance &&
			a.Account == b.Account && maps.Equal(a.Tags, b.Tags)
	})
}

// identityUntaintTargets は、state が確かめた時のままであることを確かめ直してから、対象を1件ずつ untaint します。
// 途中で落ちても、やり直せば ci-reimport-targets が残りを state から取り直す。
func identityUntaintTargets(d deps, s ciState, declPath string, stdout io.Writer) error {
	now, err := identityReadTargets(d, s, declPath)
	if err != nil {
		return err
	}
	if !identitySameTargets(s.IdentityTargets, now) {
		return xerrors.Wrapf(errBPAMoved, "確かめた対象 %d 件、いまの taint %d 件", len(s.IdentityTargets), len(now))
	}
	for _, t := range s.IdentityTargets {
		if _, err := bpaTerraform(d, s, stepIdentityUntaint, "TF_CLI_ARGS_untaint=-no-color "+bpaCLIArgs(t.Address)); err != nil {
			return err
		}
		if _, err := fmt.Fprintf(stdout, "%s: taint を外しました\n", t.Label); err != nil {
			return err
		}
	}

	return nil
}

// identityVerifyTargets は、untaint の後の state で、対象のそれぞれが taint されておらず、確かめた実体を指すことを
// 確かめます。
func identityVerifyTargets(d deps, s ciState, stdout io.Writer) error {
	raw, err := bpaTerraform(d, s, stepBPAShow)
	if err != nil {
		return err
	}
	values, err := bpaShowValues(raw)
	if err != nil {
		return err
	}
	for _, t := range s.IdentityTargets {
		shown, ok := values[t.Address]
		switch {
		case !ok:
			return xerrors.Wrapf(errIdentityState, "%s が state にありません", t.Label)
		case shown.Tainted:
			return xerrors.Wrapf(errIdentityState, "%s が taint されたままです", t.Label)
		case shown.Values["arn"] != t.ID:
			return xerrors.Wrapf(errIdentityState, "%s: ARN が確かめた実体と違います", t.Label)
		}
		if _, err := fmt.Fprintf(stdout, "%s: taint は無く、確かめた実体を指しています\n", t.Label); err != nil {
			return err
		}
	}

	return nil
}

// identityRootGuard は、identity root の取り込み直しが管理アカウントの root に限られることです。workload root は VPC
// BPA の段へ進む。
func identityRootGuard(root string) error {
	if strings.HasSuffix(root, "-identity") && root != identityRecoveryRoot {
		return xerrors.Wrap(errIdentityRoot, root)
	}

	return nil
}
