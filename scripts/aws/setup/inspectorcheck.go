package main

import (
	"encoding/json"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"

	// sample:begin

	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	// sample:end

	"scripts/lib/xerrors"
)

const (
	inspectorPolicyKey = "inspector-scans"
	// inspectorStatusRead は、既定の読み取りの動詞に当たらないので、使う入口の namedReads に完全一致で名指す
	// （repository-wide/ADR-0702 決定26）。
	inspectorStatusRead = "inspector2 batch-get-account-status"
	// effectivePolicyNotFound は、対象に実効の policy が無いときの error code（Organizations API Reference の
	// DescribeEffectivePolicy の Errors の名前）。CLI がそのまま出すという仮説で、外れていれば失敗として止まる。
	effectivePolicyNotFound = "EffectivePolicyNotFoundException"
	codeScanKey             = "lambda_standard_scanning.lambda_code_scanning"
)

// inspectorScan は、policy の scan type の key と、batch-get-account-status の resourceState の欄と、その状態を評価する
// Security Hub のコントロールの名前。
type inspectorScan struct {
	key, field, control string
}

// inspectorScanKinds は、policy の最上位の scan type の key ごとの読み方。lambda_code_scanning は
// lambda_standard_scanning の中に書く（inspectorCodeScan）。
var inspectorScanKinds = map[string]inspectorScan{
	"ec2_scanning":             {key: "ec2_scanning", field: "ec2", control: "Inspector.1（EC2）"},
	"ecr_scanning":             {key: "ecr_scanning", field: "ecr", control: "Inspector.2（ECR）"},
	"lambda_standard_scanning": {key: "lambda_standard_scanning", field: "lambda", control: "Inspector.4（Lambda standard）"},
}

var inspectorCodeScan = inspectorScan{key: codeScanKey, field: "lambdaCode", control: "Inspector.3（Lambda code）"}

// inspectorStatuses は、Inspector の scan の状態が取りうる値（inspector2 の Status）。
var inspectorStatuses = []string{"ENABLING", "ENABLED", "DISABLING", "DISABLED", "SUSPENDING", "SUSPENDED"}

// inspectorDecl は、organization-baseline の Terraform から literal として読む、Inspector の有効化の policy の宣言。
type inspectorDecl struct {
	scans       []inspectorScan
	unavailable []string
	// targets は、policy_targets の inspector-scans の OU の名前。
	targets []string
	shape   inspectorShape
	off     bool // sample:line
}

// readInspectorDecl は、policies.tf の inspector_scan_types・inspector_code_unavailable_regions・policy_targets の
// inspector-scans と、委任管理者の指定のリージョンの集合を読む。Terraform を起動せず、読めない宣言の形は errDeclShape。
func readInspectorDecl(o options) (inspectorDecl, error) {
	shape, err := readInspectorShape(o)
	if err != nil {
		return inspectorDecl{}, err
	}

	body, err := parseFile(o.readFile, path.Join(o.usecase, policiesFile))
	if err != nil {
		return inspectorDecl{}, err
	}

	typesAttr, err := singleLocal(body, "inspector_scan_types")
	if err != nil {
		return inspectorDecl{}, err
	}

	types, err := literalStrings(typesAttr)
	if err != nil {
		return inspectorDecl{}, err
	}

	var scans []inspectorScan

	for _, t := range types {
		s, ok := inspectorScanKinds[t]
		if !ok {
			return inspectorDecl{}, xerrors.Wrap(errDeclShape, "locals の inspector_scan_types に、読み方を知らない scan type "+t+" が在ります")
		}

		scans = append(scans, s)
	}

	if slices.Contains(types, "lambda_standard_scanning") {
		scans = append(scans, inspectorCodeScan)
	}

	unavailableAttr, err := singleLocal(body, "inspector_code_unavailable_regions")
	if err != nil {
		return inspectorDecl{}, err
	}

	v, err := literal(unavailableAttr)
	if err != nil {
		return inspectorDecl{}, err
	}

	unavailable, err := stringList(v)
	if err != nil {
		return inspectorDecl{}, xerrors.Wrap(errDeclShape, "locals の inspector_code_unavailable_regions が文字列の並びではありません")
	}

	targets, err := readPolicyTargets(body, inspectorPolicyKey)
	if err != nil {
		return inspectorDecl{}, err
	}

	// sample:begin
	off, err := readInspectorOff(body)
	if err != nil {
		return inspectorDecl{}, err
	}

	// sample:end
	// sample:replace-begin
	return inspectorDecl{scans: scans, unavailable: unavailable, targets: targets, shape: shape, off: off}, nil
	// sample:replace-with
	// = return inspectorDecl{scans: scans, unavailable: unavailable, targets: targets, shape: shape}, nil
	// sample:replace-end
}

// sample:begin

// readInspectorOff は、policies.tf の locals の inspector_on（このリポジトリの開発に使う組織の、月に1回の点検の間だけ
// true にする切り替え。security-tooling/ADR-0401 の「このリポジトリの運用」）を readSampleSwitch で読み、false なら
// 止める形の宣言と読む。
func readInspectorOff(body *hclsyntax.Body) (bool, error) {
	on, err := readSampleSwitch(body, "inspector_on")
	if err != nil {
		return false, err
	}

	return !on, nil
}

// readSampleSwitch は、body の locals の name（このリポジトリの開発に使う組織の、公式推奨から外れる構成の切り替え）を
// bool の literal として読む。無い・2つ在る・literal でない（式・変数）・bool でない（文字列・数）なら errDeclShape。
func readSampleSwitch(body *hclsyntax.Body, name string) (bool, error) {
	attr, err := singleLocal(body, name)
	if err != nil {
		return false, err
	}

	// 式（1 == 2 など）も bool に評価できるので、字面が literal であることを先に求める。
	if _, ok := attr.Expr.(*hclsyntax.LiteralValueExpr); !ok {
		return false, xerrors.Wrap(errDeclShape, localsSubject+name+" が bool の literal ではありません")
	}

	v, err := literal(attr)
	if err != nil {
		return false, err
	}

	if v.Type() != cty.Bool {
		return false, xerrors.Wrap(errDeclShape, localsSubject+name+" が bool の literal ではありません")
	}

	return v.True(), nil
}

// sample:end

// scansIn は、region で状態が要る scan type（Lambda code は提供の在るリージョンだけ）。
func (d inspectorDecl) scansIn(region string, regions []string) []inspectorScan {
	return slices.DeleteFunc(slices.Clone(d.scans), func(s inspectorScan) bool { return !slices.Contains(d.wantRegions(s, regions), region) })
}

// wantRegions は、scan が有効であるべきリージョン（Lambda code は提供の無いリージョンを引く）。
func (d inspectorDecl) wantRegions(s inspectorScan, regions []string) []string {
	if s.key != codeScanKey {
		return regions
	}

	return slices.DeleteFunc(slices.Clone(regions), func(r string) bool { return slices.Contains(d.unavailable, r) })
}

// inspectorEffective は、実効の Inspector の policy の scan type ごとの enable_in_regions と disable_in_regions。
type inspectorEffective struct {
	enable, disable map[string][]string
}

// readInspectorEffective は、対象の実効の Inspector の policy。name は誤りの文言に出す対象の名前。無いと読むのは、
// 失敗の error code が effectivePolicyNotFound のときと、成功の PolicyContent が key を1つも持たない JSON の object
// （policy の当たらないアカウントで返る形）のときだけ。文書は演算子を除いた形（一覧は文字列の配列）で読み、空の文字列・
// object でない JSON・inspector.enablement を持たない object を含め、それ以外の形は errAWSResponse。
func readInspectorEffective(c *client, target, name string) (inspectorEffective, bool, error) {
	content, found, err := readEffectivePolicy(c, inspectorPolicyType, target, name)
	if err != nil || !found {
		return inspectorEffective{}, false, err
	}

	what := "organizations describe-effective-policy（" + name + "）: "

	var doc struct {
		Inspector *struct {
			Enablement map[string]map[string]json.RawMessage `json:"enablement"`
		} `json:"inspector"`
	}

	if err := json.Unmarshal([]byte(content), &doc); err != nil || doc.Inspector == nil || doc.Inspector.Enablement == nil {
		return inspectorEffective{}, false, xerrors.Wrap(errAWSResponse, what+"PolicyContent が inspector.enablement を持つ JSON ではありません")
	}

	e := inspectorEffective{enable: map[string][]string{}, disable: map[string][]string{}}

	for key, scan := range doc.Inspector.Enablement {
		if err := e.add(key, scan); err != nil {
			return inspectorEffective{}, false, xerrors.Wrap(err, what+key)
		}

		if code, ok := scan["lambda_code_scanning"]; ok {
			// lambda_standard_scanning の外の Lambda code を、宣言どおりと判定しない。
			codeKey := key + ".lambda_code_scanning"

			var inner map[string]json.RawMessage
			if err := json.Unmarshal(code, &inner); err != nil {
				return inspectorEffective{}, false, xerrors.Wrap(errAWSResponse, what+codeKey+" が object ではありません")
			}

			if err := e.add(codeKey, inner); err != nil {
				return inspectorEffective{}, false, xerrors.Wrap(err, what+codeKey)
			}
		}
	}

	return e, true, nil
}

func (e inspectorEffective) add(key string, scan map[string]json.RawMessage) error {
	for _, k := range []string{"enable_in_regions", "disable_in_regions"} {
		var regions []string
		if err := json.Unmarshal(scan[k], &regions); err != nil || regions == nil {
			return xerrors.Wrap(errAWSResponse, " の "+k+" が文字列の配列ではありません")
		}

		if k == "enable_in_regions" {
			e.enable[key] = regions
		} else {
			e.disable[key] = regions
		}
	}

	return nil
}

// matches は、実効の policy の scan type が宣言とちょうど同じで、有効のリージョンが宣言と集合として一致し、無効の一覧が空か。
// 一致しなければ、違いを1行で返す。
func (e inspectorEffective) matches(d inspectorDecl, regions []string) (bool, string) {
	keys := make([]string, 0, len(e.enable))
	wantKeys := make([]string, 0, len(d.scans))

	var diffs []string

	for k := range e.enable {
		keys = append(keys, k)
	}

	for _, s := range d.scans {
		wantKeys = append(wantKeys, s.key)
	}

	if !sameSet(keys, wantKeys) {
		slices.Sort(keys)

		return false, "scan type が " + joinOrNone(keys)
	}

	for _, s := range d.scans {
		diffs = append(diffs, e.scanDiffs(d, s, regions)...)
	}

	return len(diffs) == 0, strings.Join(diffs, "、")
}

// scanDiffs は、scan type s の有効のリージョンが宣言と集合として一致し、無効の一覧が空かを比べ、違いを返す。
func (e inspectorEffective) scanDiffs(d inspectorDecl, s inspectorScan, regions []string) []string {
	var diffs []string

	// sample:begin
	// 止める形では、有効の一覧が空で、無効のリージョンが宣言と集合として一致する。
	if d.off {
		missing, extra := setDiff(d.wantRegions(s, regions), e.disable[s.key])
		if len(missing) > 0 || len(extra) > 0 {
			diffs = append(diffs, fmt.Sprintf("%s の無効のリージョンに不足 %s・余分 %s", s.key, joinOrNone(missing), joinOrNone(extra)))
		}

		if len(e.enable[s.key]) > 0 {
			diffs = append(diffs, s.key+" の有効のリージョンに "+strings.Join(e.enable[s.key], "・"))
		}

		return diffs
	}

	// sample:end
	missing, extra := setDiff(d.wantRegions(s, regions), e.enable[s.key])
	if len(missing) > 0 || len(extra) > 0 {
		diffs = append(diffs, fmt.Sprintf("%s の有効のリージョンに不足 %s・余分 %s", s.key, joinOrNone(missing), joinOrNone(extra)))
	}

	if len(e.disable[s.key]) > 0 {
		diffs = append(diffs, s.key+" の無効のリージョンに "+strings.Join(e.disable[s.key], "・"))
	}

	return diffs
}

// inspectorAccountState は、1つのリージョンの1つのアカウントの scan type ごとの状態（欄の名前から状態へ）。failed は、
// 応答の failedAccounts に在ったときの errorCode。
type inspectorAccountState struct {
	status map[string]string
	failed string
}

// inspectorAccountStatus は、batch-get-account-status の応答の accounts の1行。
type inspectorAccountStatus struct {
	AccountID     string `json:"accountId"`
	ResourceState map[string]struct {
		Status string `json:"status"`
	} `json:"resourceState"`
}

// state は、行の scan type ごとの状態を返す。scans の欄の状態が無いか、どの欄でも知らない値なら、what を頭にした
// errAWSResponse。scans の外の欄は、在れば読む。
func (a inspectorAccountStatus) state(scans []inspectorScan, what string) (inspectorAccountState, error) {
	s := inspectorAccountState{status: map[string]string{}}

	for _, scan := range scans {
		if _, ok := a.ResourceState[scan.field]; !ok {
			return inspectorAccountState{}, xerrors.Wrap(errAWSResponse, what+"resourceState に "+scan.field+" の状態がありません")
		}
	}

	for field, st := range a.ResourceState {
		if !slices.Contains(inspectorStatuses, st.Status) {
			return inspectorAccountState{}, xerrors.Wrap(errAWSResponse, what+"resourceState の "+field+" の状態が、知らない値です")
		}

		s.status[field] = st.Status
	}

	return s, nil
}

// readInspectorStates は、region で、ids のアカウントの scan type ごとの状態を読む。応答が要求したアカウントを欠くか、
// 同じアカウントが2回現れるか、scans（そのリージョンで状態が要る scan type）の欄の状態が無いか、どの欄でも知らない値なら
// errAWSResponse（欠けを「無効」と読まない）。scans の外の欄は、在れば読む。
func readInspectorStates(c *client, region string, ids []string, scans []inspectorScan) (map[string]inspectorAccountState, error) {
	label := "inspector2 batch-get-account-status（" + region + "）"
	what := label + ": "

	var resp struct {
		Accounts       *[]inspectorAccountStatus `json:"accounts"`
		FailedAccounts []struct {
			AccountID string `json:"accountId"`
			ErrorCode string `json:"errorCode"`
		} `json:"failedAccounts"`
	}

	args := append([]string{"inspector2", "batch-get-account-status", "--account-ids"}, ids...)
	if err := c.readIn(region, &resp, args...); err != nil {
		return nil, quietAWS(label, err)
	}

	if resp.Accounts == nil {
		return nil, xerrors.Wrap(errAWSResponse, what+"accounts がありません")
	}

	out := map[string]inspectorAccountState{}

	for _, a := range *resp.Accounts {
		if _, dup := out[a.AccountID]; dup || !slices.Contains(ids, a.AccountID) {
			return nil, xerrors.Wrap(errAWSResponse, what+"要求していないアカウントか、同じアカウントが2回在ります")
		}

		s, err := a.state(scans, what)
		if err != nil {
			return nil, err
		}

		out[a.AccountID] = s
	}

	for _, f := range resp.FailedAccounts {
		if _, dup := out[f.AccountID]; dup || !slices.Contains(ids, f.AccountID) || f.ErrorCode == "" {
			return nil, xerrors.Wrap(errAWSResponse, what+"failedAccounts に、要求していないか重なったアカウントか、errorCode の無い行が在ります")
		}

		out[f.AccountID] = inspectorAccountState{failed: f.ErrorCode}
	}

	if slices.ContainsFunc(ids, func(id string) bool { _, ok := out[id]; return !ok }) {
		return nil, xerrors.Wrap(errAWSResponse, what+"要求したアカウントの状態がありません")
	}

	return out, nil
}

// readInspectorMembers は、委任管理者が region で見るメンバーのアカウントの ID から関連づけの状態へ。
func readInspectorMembers(c *client, region string) (map[string]string, error) {
	var resp struct {
		Members *[]struct {
			AccountID          string `json:"accountId"`
			RelationshipStatus string `json:"relationshipStatus"`
		} `json:"members"`
	}

	what := "inspector2 list-members（" + region + "）"
	if err := c.readIn(region, &resp, "inspector2", "list-members"); err != nil {
		return nil, quietAWS(what, err)
	}

	if resp.Members == nil {
		return nil, xerrors.Wrap(errAWSResponse, what+": members がありません")
	}

	out := map[string]string{}

	for _, m := range *resp.Members {
		if m.AccountID == "" || m.RelationshipStatus == "" {
			return nil, xerrors.Wrap(errAWSResponse, what+": accountId か relationshipStatus の無いメンバーが在ります")
		}

		out[m.AccountID] = m.RelationshipStatus
	}

	return out, nil
}

// inspectorOrg は、組織から読んだアカウントと、委任管理者の資格情報の partition と、その partition の宣言のリージョン。
type inspectorOrg struct {
	orgMembers
	partition string
	regions   []string
}

// readInspectorWorld は、管理アカウントの資格情報（o.orgAWS）で、組織の ACTIVE のアカウントと管理アカウントを読み、
// 委任管理者の資格情報（c）が ACTIVE の <project>-<env> のアカウントのものであることを確かめる。リージョンは、
// 資格情報の partition の宣言の集合。アカウントが 0 か、リージョンが空なら errAWSResponse か errDeclShape。
func readInspectorWorld(o options, c *client, d inspectorDecl, org organization) (inspectorOrg, error) {
	members, err := readOrgMembers(o.orgAWS, o.project, org)
	if err != nil {
		return inspectorOrg{}, err
	}

	w := inspectorOrg{orgMembers: members}

	var caller struct {
		Account string `json:"Account"`
		Arn     string `json:"Arn"`
	}

	if err := c.read(&caller, "sts", "get-caller-identity"); err != nil {
		return inspectorOrg{}, quietAWS("sts get-caller-identity", err)
	}

	p := strings.Split(caller.Arn, ":")
	if caller.Account == "" || len(p) < 6 || p[0] != "arn" || p[1] == "" {
		return inspectorOrg{}, xerrors.Wrap(errAWSResponse, "sts get-caller-identity: Account か、ARN の partition を読めません")
	}

	if w.names[caller.Account] != d.shape.env {
		return inspectorOrg{}, xerrors.Wrap(errPrecondition, "資格情報のアカウントは、組織の ACTIVE の "+accountName(o.project, d.shape.env)+
			" ではありません。委任管理者のアカウントの read-only の profile を渡してください")
	}

	w.partition = p[1]
	w.regions = d.shape.regions[w.partition]

	if len(w.regions) == 0 {
		return inspectorOrg{}, xerrors.Wrap(errDeclShape, "partition "+w.partition+" に、委任管理者の指定を置くリージョンの集合がありません")
	}

	return w, nil
}

// checkInspector は、Inspector の有効化の policy を付けた後の受け入れの確認: Root で INSPECTOR_POLICY が有効で、policy の
// 付け先と、それが覆うアカウント（実際の範囲）が宣言と一致し、範囲のアカウントの実効の policy が宣言と一致し、
// 一般のメンバーが委任管理者に関連づき、scan type ごとの状態が実効の policy どおり有効であること。範囲に無いアカウントと
// 管理アカウントには、実効の Inspector の policy が無いことだけを求める。判定できない応答では止まる。
func checkInspector(o options, c *client, w io.Writer, org organization) error {
	d, err := readInspectorDecl(o)
	if err != nil {
		return err
	}

	want := scopeWant(d.targets, org)
	if len(want) == 0 {
		return xerrors.Wrap(errDeclShape, "宣言の付け先 "+strings.Join(d.targets, "・")+" の下に置くメンバーが無く、確かめる対象が 0 件です")
	}

	world, err := readInspectorWorld(o, c, d, org)
	if err != nil {
		return err
	}

	r := newReport(w, "Inspector の有効化の policy を付けた後の確認")

	targetIDs, targetsOK, err := checkInspectorTargets(o, r, org, d)
	if err != nil {
		return err
	}

	// 付け先が宣言と違えば、範囲と実効の policy の行は、宣言の付け先から組んだ範囲では実際の付け先の欠けを ✅ にしうるので、
	// 判定しない。
	if !targetsOK {
		return r.result()
	}

	got, err := scopeGot(o.orgAWS, world.orgMembers, targetIDs)
	if err != nil {
		return err
	}

	missing, extra := setDiff(want, got)
	r.check(len(missing) == 0 && len(extra) == 0, fmt.Sprintf("policy が覆うアカウントが、宣言の %s（不足 %s、余分 %s）", strings.Join(want, "・"), joinOrNone(missing), joinOrNone(extra)))

	if err := checkMembersPlaced(o.orgAWS, r, world.orgMembers, org, want); err != nil {
		return err
	}

	// 範囲が宣言と違えば、範囲のアカウントの行は、見るべきアカウントを欠いたまま ✅ になりうるので、判定しない。
	// 範囲の外と管理アカウントに実効の policy が無いことは、範囲に依らずに見る。
	scopeOK := len(missing) == 0 && len(extra) == 0

	inScope := map[string]bool{}
	for _, a := range world.accounts {
		inScope[a.ID] = slices.Contains(want, world.names[a.ID])
	}

	if err := checkInspectorEffectives(o, r, d, world, inScope, scopeOK); err != nil {
		return err
	}

	_, found, err := readInspectorEffective(o.orgAWS, world.management, "管理アカウント")
	if err != nil {
		return err
	}

	r.check(!found, "管理アカウントに実効の Inspector の policy が無い")

	if !scopeOK {
		return r.result()
	}

	associated, err := checkInspectorAssociation(o, c, r, d, world, inScope)
	if err != nil {
		return err
	}

	// 関連づいていないメンバーの状態は、委任管理者から読めない（ACCESS_DENIED）。付け先を広げた直後の反映の途中を、
	// 判定できずに止まる形にせず、上の ❌ の行で返す。
	if !associated {
		fmt.Fprintln(w, "# 範囲のアカウントの関連づけか委任管理者の指定が宣言どおりでないので、scan type の状態は読まない（宣言どおりでない行は上に在る）")

		return r.result()
	}

	return checkInspectorStates(c, w, r, d, world, inScope)
}

// checkInspectorAssociation は、範囲の一般のメンバーが宣言のリージョンのすべてで委任管理者に関連づくこと（ENABLED）と、
// 範囲に委任管理者本人が在れば、そのリージョンのすべてで委任管理者の指定が本人だけで ENABLED であることを見る。
// 範囲のアカウントのすべてが満たすときだけ true。
func checkInspectorAssociation(o options, c *client, r *report, d inspectorDecl, world inspectorOrg, inScope map[string]bool) (bool, error) {
	var adminID string

	for _, a := range world.accounts {
		if world.names[a.ID] == d.shape.env {
			adminID = a.ID
		}
	}

	unassociated, err := inspectorUnassociated(o, c, world, inScope, adminID)
	if err != nil {
		return false, err
	}

	for _, a := range world.accounts {
		if !inScope[a.ID] {
			continue
		}

		what := world.names[a.ID] + " が、宣言のリージョン " + strconv.Itoa(len(world.regions)) + " のすべてで委任管理者に関連づく"
		if a.ID == adminID {
			what = world.names[a.ID] + " が、宣言のリージョン " + strconv.Itoa(len(world.regions)) + " のすべてで Inspector の委任管理者に指定されている（本人の関連づけは判定しない）"
		}

		r.check(len(unassociated[a.ID]) == 0, what+map[bool]string{true: "", false: "（欠け: " + strings.Join(unassociated[a.ID], "・") + "）"}[len(unassociated[a.ID]) == 0])
	}

	return len(unassociated) == 0, nil
}

// inspectorUnassociated は、範囲のアカウントごとに、委任管理者に関連づいていない（委任管理者 adminID 本人なら、委任管理者の
// 指定が本人だけで ENABLED でない）リージョンを返す。
func inspectorUnassociated(o options, c *client, world inspectorOrg, inScope map[string]bool, adminID string) (map[string][]string, error) {
	unassociated := map[string][]string{}

	for _, region := range world.regions {
		members, err := readInspectorMembers(c, region)
		if err != nil {
			return nil, err
		}

		for _, id := range unassociatedMembers(world, inScope, adminID, members) {
			unassociated[id] = append(unassociated[id], region)
		}

		if inScope[adminID] {
			delegated, err := inspectorAdminDelegated(o, region, adminID)
			if err != nil {
				return nil, err
			}

			if !delegated {
				unassociated[adminID] = append(unassociated[adminID], region)
			}
		}
	}

	return unassociated, nil
}

// unassociatedMembers は、範囲の一般のメンバー（adminID の外）のうち、members で関連づけが ENABLED でないアカウントの ID を、
// world の順に返す。
func unassociatedMembers(world inspectorOrg, inScope map[string]bool, adminID string, members map[string]string) []string {
	var out []string

	for _, a := range world.accounts {
		if inScope[a.ID] && a.ID != adminID && members[a.ID] != "ENABLED" {
			out = append(out, a.ID)
		}
	}

	return out
}

// inspectorAdminDelegated は、region で Inspector の委任管理者の指定が adminID だけで ENABLED か。
func inspectorAdminDelegated(o options, region, adminID string) (bool, error) {
	admins, err := inspectorAdmins(o.orgAWS, region)
	if err != nil {
		return false, err
	}

	return len(admins) == 1 && admins[0].AccountID == adminID && admins[0].Status == "ENABLED", nil
}

// checkInspectorStates は、範囲のアカウントの scan type ごとの状態を、コントロールごとに1行で判定する。範囲のアカウントの
// アカウントごとの失敗は判定できずに止まる。範囲に無いアカウントの状態は判定せずに出す。
func checkInspectorStates(c *client, w io.Writer, r *report, d inspectorDecl, world inspectorOrg, inScope map[string]bool) error {
	states, err := readInspectorRegionStates(c, d, world, inScope)
	if err != nil {
		return err
	}

	for _, scan := range d.scans {
		lacks := inspectorScanLacks(d, world, inScope, states, scan)
		// sample:begin
		if d.off {
			judgeInspectorScanStopped(r, w, scan, lacks)

			continue
		}

		// sample:end
		judgeInspectorScan(r, w, scan, lacks)
	}

	fmt.Fprintln(w, "# 判定しない項目")

	printUnavailableCodeScans(w, d, world, inScope, states)

	for _, a := range world.accounts {
		if inScope[a.ID] {
			continue
		}

		fmt.Fprintf(w, "  %s（範囲の外）: %s\n", world.names[a.ID], summarizeStates(d, world, states, a.ID))
	}

	return r.result()
}

// readInspectorRegionStates は、world のリージョンごとに、組織のアカウントの scan type ごとの状態を読む。範囲のアカウントの
// アカウントごとの失敗は、判定できないので errAWSResponse。
func readInspectorRegionStates(c *client, d inspectorDecl, world inspectorOrg, inScope map[string]bool) (map[string]map[string]inspectorAccountState, error) {
	states := map[string]map[string]inspectorAccountState{}

	for _, region := range world.regions {
		s, err := readInspectorStates(c, region, world.ids(), d.scansIn(region, world.regions))
		if err != nil {
			return nil, err
		}

		for _, a := range world.accounts {
			if inScope[a.ID] && s[a.ID].failed != "" {
				return nil, xerrors.Wrap(errAWSResponse, "inspector2 batch-get-account-status（"+region+"）: 範囲の "+world.names[a.ID]+" の状態を読めません（"+s[a.ID].failed+"）")
			}
		}

		states[region] = s
	}

	return states, nil
}

// inspectorScanLacks は、範囲のアカウントのうち、scan type scan の状態が宣言のリージョンのどれかで宣言どおりでないものを、
// "<名前>: <リージョン>=<状態>・..." の形で返す。
func inspectorScanLacks(d inspectorDecl, world inspectorOrg, inScope map[string]bool, states map[string]map[string]inspectorAccountState, scan inspectorScan) []string {
	var lacks []string

	want := "ENABLED"
	// sample:begin
	if d.off {
		want = "DISABLED"
	}

	// sample:end

	for _, a := range world.accounts {
		if !inScope[a.ID] {
			continue
		}

		if off := inspectorScanOff(want, scan, d.wantRegions(scan, world.regions), states, a.ID); len(off) > 0 {
			lacks = append(lacks, world.names[a.ID]+": "+strings.Join(off, "・"))
		}
	}

	return lacks
}

// inspectorScanOff は、アカウント id の scan type scan の状態が、regions のうち want でないリージョンを
// "<リージョン>=<状態>" の形で返す。
func inspectorScanOff(want string, scan inspectorScan, regions []string, states map[string]map[string]inspectorAccountState, id string) []string {
	var off []string

	for _, region := range regions {
		if states[region][id].status[scan.field] != want {
			off = append(off, region+"="+states[region][id].status[scan.field])
		}
	}

	return off
}

// judgeInspectorScan は、scan type scan の、範囲のアカウントの ENABLED でない状態 lacks を、コントロールの1行と内訳にする。
func judgeInspectorScan(r *report, w io.Writer, scan inspectorScan, lacks []string) {
	r.check(len(lacks) == 0, scan.control+": 範囲のアカウントのすべてが、宣言のリージョンのすべてで ENABLED")

	for _, l := range lacks {
		fmt.Fprintf(w, "  有効でない: %s\n", l)
	}
}

// sample:begin

// judgeInspectorScanStopped は、scan type scan の、範囲のアカウントの DISABLED でない状態 lacks を、止める形のコントロールの
// 1行と内訳にする。
func judgeInspectorScanStopped(r *report, w io.Writer, scan inspectorScan, lacks []string) {
	r.check(len(lacks) == 0, scan.control+": 範囲のアカウントのすべてが、宣言のリージョンのすべてで DISABLED（止める形）")

	for _, l := range lacks {
		fmt.Fprintf(w, "  止まっていない: %s\n", l)
	}
}

// sample:end

// printUnavailableCodeScans は、コードの scan を提供しない world のリージョンでの、範囲のアカウントのその欄の状態を、
// 判定せずに出す。
func printUnavailableCodeScans(w io.Writer, d inspectorDecl, world inspectorOrg, inScope map[string]bool, states map[string]map[string]inspectorAccountState) {
	for _, region := range d.unavailable {
		if !slices.Contains(world.regions, region) {
			continue
		}

		for _, a := range world.accounts {
			if !inScope[a.ID] {
				continue
			}

			st := states[region][a.ID].status[inspectorCodeScan.field]
			if st == "" {
				st = "欄が無い"
			}

			fmt.Fprintf(w, "  %s の %s の %s（提供なし。リージョンの例外の記録）: %s\n", world.names[a.ID], region, inspectorCodeScan.field, st)
		}
	}
}

// summarizeStates は、1つのアカウントの状態を、scan type ごとに、状態の値とそのリージョンの数で1行にまとめる。
func summarizeStates(d inspectorDecl, world inspectorOrg, states map[string]map[string]inspectorAccountState, id string) string {
	var parts []string

	failed := map[string]int{}

	for _, region := range world.regions {
		if f := states[region][id].failed; f != "" {
			failed[f]++
		}
	}

	for f, n := range failed {
		parts = append(parts, fmt.Sprintf("読めない（%s）%d", f, n))
	}

	for _, scan := range d.scans {
		if s := summarizeScanStates(scan, world.regions, states, id); s != "" {
			parts = append(parts, s)
		}
	}

	slices.Sort(parts)

	return joinOrNone(parts)
}

// summarizeScanStates は、アカウント id の scan type scan の状態を、"<欄>=<状態> <リージョンの数>・..." の形にまとめる。
// どのリージョンでも状態が無ければ空。
func summarizeScanStates(scan inspectorScan, regions []string, states map[string]map[string]inspectorAccountState, id string) string {
	count := map[string]int{}

	for _, region := range regions {
		if st := states[region][id].status[scan.field]; st != "" {
			count[st]++
		}
	}

	var cs []string

	for _, st := range inspectorStatuses {
		if count[st] > 0 {
			cs = append(cs, fmt.Sprintf("%s %d", st, count[st]))
		}
	}

	if len(cs) == 0 {
		return ""
	}

	return scan.field + "=" + strings.Join(cs, "・")
}

// checkInspectorEffectives は、組織のアカウントごとに、範囲の外なら実効の Inspector の policy が無いことを、範囲のアカウントなら
// それが宣言と一致することを行にする。scopeOK が偽なら、範囲のアカウントは判定しない。
func checkInspectorEffectives(o options, r *report, d inspectorDecl, world inspectorOrg, inScope map[string]bool, scopeOK bool) error {
	for _, a := range world.accounts {
		if !scopeOK && inScope[a.ID] {
			continue
		}

		name := world.names[a.ID]

		e, found, err := readInspectorEffective(o.orgAWS, a.ID, name)
		if err != nil {
			return err
		}

		if !inScope[a.ID] {
			r.check(!found, name+"（範囲の外）に実効の Inspector の policy が無い")

			continue
		}

		if !found {
			r.ng(name + " の実効の Inspector の policy が宣言と一致する（今: 無い）")

			continue
		}

		same, diff := e.matches(d, world.regions)
		r.check(same, name+" の実効の Inspector の policy が宣言と一致する"+map[bool]string{true: "", false: "（" + diff + "）"}[same])
	}

	return nil
}

// checkInspectorTargets は、Root で INSPECTOR_POLICY が ENABLED であることと、Inspector の policy の付け先が宣言と一致する
// ことを r の行にし、付け先の ID と、どちらも満たすかを返す。ENABLED でなければ、付け先を読まずに偽を返す。
func checkInspectorTargets(o options, r *report, org organization, d inspectorDecl) ([]string, bool, error) {
	root, err := readRoot(o.orgAWS)
	if err != nil {
		return nil, false, quietAWS("organizations list-roots", err)
	}

	status, err := policyTypeStatus(root, inspectorPolicyType)
	if err != nil {
		return nil, false, err
	}

	r.check(status == "ENABLED", "Root で "+inspectorPolicyType+" が ENABLED（今: "+status+"）")

	if status != "ENABLED" {
		return nil, false, nil
	}

	return checkPolicyTargets(o.orgAWS, r, org, inspectorPolicyType, o.project+"-"+inspectorPolicyKey, d.targets, nil)
}
