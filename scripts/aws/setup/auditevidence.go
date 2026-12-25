package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"scripts/lib/publicdiag"
	"scripts/lib/xerrors"
)

const (
	auditEnv = "log-archive"
	// auditRetentionMode は、log-archive の既定の保持の mode（audit-evidence/ADR-0101 決定2）。
	auditRetentionMode = "COMPLIANCE"
	// auditRootFile は、-usecase（保管庫を呼ぶ workload root。env/log-archive）の中で module "audit_evidence" を持つファイル。
	auditRootFile = "main.tf"
	auditModule   = "audit_evidence"
	// auditPolicyFile と auditLandingPolicyFile は、module の source の中で、保管庫と Config の受けの Bucket の
	// Bucket Policy の文を持つファイル。
	auditPolicyFile        = "internal/archive-bucket/policy.tf"
	auditLandingPolicyFile = "internal/landing/policy.tf"
	// auditReplicationRule は、受けの Bucket から保管庫への複製のルールの ID（audit-evidence/ADR-0106 決定3）。
	auditReplicationRule = "config-to-vault"
	// auditConfigDelivery は、Config の配信元のアカウントごとの文の Sid の接頭辞（Sid は接頭辞にアカウント ID を続ける）。
	auditConfigDelivery = "AWSConfigBucketDelivery"
	// auditRetiredLocal は、workload root の、GuardDuty の finding のアカウントから外す env の local（RT303 が形を見る）。
	auditRetiredLocal = "guardduty_retired_envs"
)

var (
	auditConfigSid = regexp.MustCompile(`^AWSConfigBucketDelivery[0-9]{12}$`)
	auditPlainSid  = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)
	callerARN      = regexp.MustCompile(`^arn:([a-z-]+):[a-z]+::([0-9]{12}):(.+)$`)
	// organizationID は組織の ID の形（writers.cloudtrail_organization_trail.organization_id の validation と同じ）。
	organizationID = regexp.MustCompile(`^o-[a-z0-9]{10,32}$`)
)

type auditCaller struct {
	account   string
	partition string
}

// auditVault は、保管庫と Config の受けの Bucket の構成物の名前。usecases/audit-evidence と ops-notification の
// 公開の名前の規則で組む。
type auditVault struct {
	bucket       string
	bucketARN    string
	alarm        string
	topicARN     string
	source       string
	destARN      string
	aliasARN     string
	keyARNPrefix string

	landing     string
	landingARN  string
	landingBase string
	// landingRules は、受けの Bucket の複製のルールの ID。GuardDuty の受けの Bucket では finding のアカウントごとに1つ
	// （withFindingAccounts が組む。audit-evidence/ADR-0106 決定3）。
	landingRules []string
	// landingPrefixes は、複製のルールの ID から、そのルールの filter の prefix へ（audit-evidence/ADR-0106 決定3）。
	landingPrefixes map[string]string
	// replicationAlarms は複製の失敗と滞りの alarm の名前、alarmLabels はその行の頭（同じ順）。
	replicationAlarms []string
	alarmLabels       []string
	batchRoleARN      string
	// rowPrefix は、受けの Bucket の行の頭（landingRowPrefix）。
	rowPrefix string
}

// landingWriter は、受けの Bucket の書き手の種類（audit-evidence/ADR-0106 決定1）。token は名前の
// `<project>-<env>-audit-<token>`、rule は複製のルールの ID（決定3）、label は出力に使う書き手の名前。
type landingWriter struct {
	token string
	rule  string
	label string
}

var (
	configLanding    = landingWriter{token: "cfg", rule: auditReplicationRule, label: "Config"}
	guarddutyLanding = landingWriter{token: "gd", rule: "guardduty-to-vault", label: "GuardDuty"}
)

// retryDescription は、その書き手の受けの Bucket landing の複製に失敗した版を運ぶ job の Description。確認はこれで job を
// 見分ける。Bucket の名前は project とアカウントを持つので、同じアカウントのほかの project の job と分かれる。
func (w landingWriter) retryDescription(landing string) string {
	return w.rule + " FAILED retry " + landing
}

// backfillDescription は、その書き手の受けの Bucket landing の、複製の状態を持たない版を運ぶ job の Description。
func (w landingWriter) backfillDescription(landing string) string {
	return w.rule + " NONE backfill " + landing
}

// replicationJobKind は、受けの Bucket の版を運ぶ S3 Batch Replication の job の種類（audit-evidence/ADR-0106 決定8）。
// statuses は生成する manifest が選ぶ複製の状態、target は確認の文で運ぶ版を言う句。
type replicationJobKind struct {
	statuses    []string
	description func(w landingWriter, landing string) string
	token       string
	target      string
	title       string
	// perRun は、job の Description に起動ごとの識別子を足し、確認の入口がその起動の記録と job を対にすること。
	perRun bool
}

var (
	// failedRetry は、複製に失敗した版（FAILED）を運ぶ。
	failedRetry = replicationJobKind{statuses: []string{"FAILED"}, description: landingWriter.retryDescription, token: "retry", target: "複製の状態が FAILED の版", title: "%s の複製に失敗した版を運ぶ job"}
	// noneBackfill は、複製のルールが無い間に届き、複製の状態を持たない版（NONE）を運ぶ。
	noneBackfill = replicationJobKind{statuses: []string{"NONE"}, description: landingWriter.backfillDescription, token: "backfill", target: "複製の状態を持たない版", title: "%s の受けの Bucket の、複製の状態を持たない版を運ぶ job", perRun: true}
)

func readCaller(c *client) (auditCaller, error) {
	var resp struct {
		Account string `json:"Account"`
		Arn     string `json:"Arn"`
	}

	if err := c.read(&resp, "sts", "get-caller-identity"); err != nil {
		return auditCaller{}, err
	}

	m := callerARN.FindStringSubmatch(resp.Arn)
	if m == nil || !accountID.MatchString(resp.Account) || m[2] != resp.Account {
		return auditCaller{}, xerrors.Wrap(errAWSResponse, "sts get-caller-identity: アカウント ID か ARN を読めません")
	}

	return auditCaller{account: resp.Account, partition: m[1]}, nil
}

// auditDecl は、Terraform の宣言から読む、保管庫と受けの Bucket が持つべき形。vault と landing は、保管庫と受けの
// Bucket の Bucket Policy の、配信元ごとでない文の Sid と Effect。configSources は配信元の env で、受けの Bucket は
// 1つ以上のときだけ在り、その Bucket Policy の配信の文は配信元の数だけ在る。
type auditDecl struct {
	days          int
	configSources []string
	vault         map[string]string
	landing       map[string]string
	guardduty     *auditGuardDutyDecl
}

// auditGuardDutyDecl は、workload root が渡す GuardDuty の書き手。env は委任管理者のアカウントを引くアカウントの ID の
// 対応表の env、regions は detector のリージョン（folder を置くリージョン）、landing は GuardDuty の受けの Bucket の
// Bucket Policy の文の Sid と Effect、retired は finding のアカウントから外す env（local.guardduty_retired_envs）。
type auditGuardDutyDecl struct {
	env     string
	regions []string
	landing map[string]string
	retired []string
}

// readAuditDecl は、-usecase の workload root の module "audit_evidence" の retention_days と local.config_source_envs の
// 字面、module の source の2つの Bucket Policy の文の Sid と Effect を読む。project の字面が -project と違えば、別の宣言を
// 読んでいるので errDeclShape。
func readAuditDecl(o options) (auditDecl, error) {
	body, err := parseFile(o.readFile, path.Join(o.usecase, auditRootFile))
	if err != nil {
		return auditDecl{}, err
	}

	var found []int

	for i, b := range body.Blocks {
		if b.Type == "module" && len(b.Labels) == 1 && b.Labels[0] == auditModule {
			found = append(found, i)
		}
	}

	if len(found) != 1 {
		return auditDecl{}, xerrors.Wrapf(errDeclShape, "module %q が %d 件", auditModule, len(found))
	}

	attrs := body.Blocks[found[0]].Body.Attributes

	project, err := literalString(attrs["project"])
	if err != nil {
		return auditDecl{}, err
	}

	if project != o.project {
		return auditDecl{}, xerrors.Wrap(errDeclShape, moduleSubject+auditModule+" の project が -project と違います")
	}

	days, err := literal(attrs["retention_days"])
	if err != nil {
		return auditDecl{}, err
	}

	if days.Type() != cty.Number {
		return auditDecl{}, xerrors.Wrap(errDeclShape, "retention_days が数ではありません")
	}

	n, acc := days.AsBigFloat().Int64()
	if acc != 0 || n < 1 || n > 36500 {
		return auditDecl{}, xerrors.Wrap(errDeclShape, "retention_days が1以上 36500 以下の整数ではありません")
	}

	sources, err := configSourceEnvs(body)
	if err != nil {
		return auditDecl{}, err
	}

	source, err := literalString(attrs["source"])
	if err != nil {
		return auditDecl{}, err
	}

	vault, err := parseFile(o.readFile, path.Join(o.usecase, source, auditPolicyFile))
	if err != nil {
		return auditDecl{}, err
	}

	landing, err := parseFile(o.readFile, path.Join(o.usecase, source, auditLandingPolicyFile))
	if err != nil {
		return auditDecl{}, err
	}

	d := auditDecl{days: int(n), configSources: sources}

	vaultNames := []string{"deny_statements", "cloudtrail_statements"}

	reader, err := passesAuditReader(attrs["audit_reader_account_id"])
	if err != nil {
		return auditDecl{}, err
	}

	if reader {
		vaultNames = append(vaultNames, "reader_statements")
	}

	if d.vault, err = readPolicySids(vault, "", vaultNames...); err != nil {
		return auditDecl{}, err
	}

	if d.landing, err = readPolicySids(landing, "config_statements", "deny_statements", "config_statements"); err != nil {
		return auditDecl{}, err
	}

	// 書き手は、module の writers が引く local から読む。
	if !isWritersLocal(attrs["writers"]) {
		return auditDecl{}, xerrors.Wrap(errDeclShape, moduleSubject+auditModule+" の writers が local.audit_evidence_writers ではありません")
	}

	if d.guardduty, err = readGuardDutyWriter(body); err != nil {
		return auditDecl{}, err
	}

	if d.guardduty != nil {
		if d.guardduty.landing, err = readPolicySids(landing, "", "deny_statements", "folder_writer_statements", "guardduty_statements"); err != nil {
			return auditDecl{}, err
		}

		if d.guardduty.retired, err = envListLocal(body, auditRetiredLocal); err != nil {
			return auditDecl{}, err
		}
	}

	return d, nil
}

// readGuardDutyWriter は、locals の audit_evidence_writers の guardduty を読む。guardduty が無ければ nil。account_id は
// local.account_ids["<env>"] の形、detectors はリージョンの名前を字面のキーに持つ1件以上の object でなければ errDeclShape。
func readGuardDutyWriter(body *hclsyntax.Body) (*auditGuardDutyDecl, error) {
	attr, err := singleLocal(body, "audit_evidence_writers")
	if err != nil {
		return nil, err
	}

	writers, ok := attr.Expr.(*hclsyntax.ObjectConsExpr)
	if !ok {
		return nil, xerrors.Wrap(errDeclShape, "locals の audit_evidence_writers が object の式ではありません")
	}

	values, err := guardDutyWriterValues(writers)
	if err != nil {
		return nil, err
	}

	if len(values) == 0 {
		return nil, nil //nolint:nilnil // guardduty を渡さない root は GuardDuty の受けの Bucket を持たない
	}

	writer, ok := values[0].(*hclsyntax.ObjectConsExpr)
	if len(values) != 1 || !ok {
		return nil, xerrors.Wrap(errDeclShape, "audit_evidence_writers の guardduty がただ1つの object の式ではありません")
	}

	env, detectors, err := guardDutyEnvAndDetectors(writer)
	if err != nil {
		return nil, err
	}

	regions, err := guardDutyDetectorRegions(detectors)
	if err != nil {
		return nil, err
	}

	return &auditGuardDutyDecl{env: env, regions: regions}, nil
}

// guardDutyWriterValues は、audit_evidence_writers の guardduty のキーの値をすべて返す。字面でないキーがあれば errDeclShape。
func guardDutyWriterValues(writers *hclsyntax.ObjectConsExpr) ([]hclsyntax.Expression, error) {
	var values []hclsyntax.Expression

	for _, item := range writers.Items {
		switch objectKey(item.KeyExpr) {
		case "":
			return nil, xerrors.Wrap(errDeclShape, "audit_evidence_writers のキーが字面ではありません")
		case "guardduty":
			values = append(values, item.ValueExpr)
		}
	}

	return values, nil
}

// guardDutyEnvAndDetectors は、guardduty の object の account_id が引く env と、detectors の object を返す。
// account_id が local.account_ids["<env>"] の形でないか、detectors が object でないか、どちらかがただ1つでなければ errDeclShape。
func guardDutyEnvAndDetectors(writer *hclsyntax.ObjectConsExpr) (string, *hclsyntax.ObjectConsExpr, error) {
	var (
		envs      []string
		detectors []*hclsyntax.ObjectConsExpr
	)

	for _, item := range writer.Items {
		switch objectKey(item.KeyExpr) {
		case "account_id":
			env, ok := accountIDsLocalEnv(item.ValueExpr)
			if !ok {
				return "", nil, xerrors.Wrap(errDeclShape, `guardduty の account_id が local.account_ids["<env>"] の形ではありません`)
			}

			envs = append(envs, env)
		case "detectors":
			d, ok := item.ValueExpr.(*hclsyntax.ObjectConsExpr)
			if !ok {
				return "", nil, xerrors.Wrap(errDeclShape, "guardduty の detectors が object の式ではありません")
			}

			detectors = append(detectors, d)
		}
	}

	if len(envs) != 1 || len(detectors) != 1 {
		return "", nil, xerrors.Wrap(errDeclShape, "guardduty の account_id と detectors がそれぞれただ1つではありません")
	}

	return envs[0], detectors[0], nil
}

// guardDutyDetectorRegions は、detectors のキーのリージョンを辞書順で返す。キーが重複の無いリージョンの名前の字面でないか、
// 空なら errDeclShape。
func guardDutyDetectorRegions(detectors *hclsyntax.ObjectConsExpr) ([]string, error) {
	var regions []string

	for _, item := range detectors.Items {
		region := objectKey(item.KeyExpr)
		if !regionName.MatchString(region) || slices.Contains(regions, region) {
			return nil, xerrors.Wrap(errDeclShape, "guardduty の detectors のキーが、重複の無いリージョンの名前の字面ではありません")
		}

		regions = append(regions, region)
	}

	if len(regions) == 0 {
		return nil, xerrors.Wrap(errDeclShape, "guardduty の detectors が空です")
	}

	slices.Sort(regions)

	return regions, nil
}

// isWritersLocal は、attribute の式が local.audit_evidence_writers そのものであること。
func isWritersLocal(a *hclsyntax.Attribute) bool {
	if a == nil {
		return false
	}

	t, diags := hcl.AbsTraversalForExpr(a.Expr)
	if diags.HasErrors() || len(t) != 2 || t.RootName() != "local" {
		return false
	}

	attr, ok := t[1].(hcl.TraverseAttr)

	return ok && attr.Name == "audit_evidence_writers"
}

// accountIDsLocalEnv は、local.account_ids["<env>"] の形の式の env。
func accountIDsLocalEnv(expr hclsyntax.Expression) (string, bool) {
	t, diags := hcl.AbsTraversalForExpr(expr)
	if diags.HasErrors() || len(t) != 3 || t.RootName() != "local" {
		return "", false
	}

	attr, isAttr := t[1].(hcl.TraverseAttr)
	index, isIndex := t[2].(hcl.TraverseIndex)

	if !isAttr || !isIndex || attr.Name != "account_ids" || index.Key.IsNull() || index.Key.Type() != cty.String {
		return "", false
	}

	env := index.Key.AsString()

	return env, auditSourceEnv.MatchString(env)
}

// configSourceEnvs は、locals の config_source_envs の字面（重複の無い env の名前の list。空の list でもよい）の要素。
func configSourceEnvs(body *hclsyntax.Body) ([]string, error) {
	return envListLocal(body, "config_source_envs")
}

// envListLocal は、locals の name の字面（重複の無い env の名前の list。空の list でもよい）の要素。
func envListLocal(body *hclsyntax.Body, name string) ([]string, error) {
	attr, err := singleLocal(body, name)
	if err != nil {
		return nil, err
	}

	v, err := literal(attr)
	if err != nil {
		return nil, err
	}

	if !v.Type().IsTupleType() {
		return nil, xerrors.Wrap(errDeclShape, name+" が list ではありません")
	}

	envs := []string{}

	for it := v.ElementIterator(); it.Next(); {
		_, e := it.Element()
		if e.Type() != cty.String || e.IsNull() || !auditSourceEnv.MatchString(e.AsString()) || slices.Contains(envs, e.AsString()) {
			return nil, xerrors.Wrap(errDeclShape, name+" が、重複の無い env の名前（英小文字で始まる英小文字・数字・ハイフン）の list ではありません")
		}

		envs = append(envs, e.AsString())
	}

	return envs, nil
}

// readGuardDutyRetirement は、-usecase の workload root の GuardDuty の書き手の env と、local.guardduty_retired_envs の字面。
// 書き手が無ければ errPrecondition。
func readGuardDutyRetirement(o options) (string, []string, error) {
	body, err := parseFile(o.readFile, path.Join(o.usecase, auditRootFile))
	if err != nil {
		return "", nil, err
	}

	g, err := readGuardDutyWriter(body)
	if err != nil {
		return "", nil, err
	}

	if g == nil {
		return "", nil, xerrors.Wrap(errPrecondition, "宣言の書き手に guardduty がありません")
	}

	retired, err := envListLocal(body, auditRetiredLocal)
	if err != nil {
		return "", nil, err
	}

	return g.env, retired, nil
}

// findingIDs は、共有の parameter の対応表 shared（管理アカウントを足す前）から外す env retired を除き、管理アカウントの env に
// management を足した対応表（GuardDuty の finding のアカウント。env の root の guardduty_finding_account_ids と同じ組み方）。
// retired の env が、管理アカウントの env か、書き手（委任管理者）の env writer か、shared に無ければ errPrecondition（外す env の
// 対応は、identity root が外すまで共有の一覧に残す）。
func findingIDs(shared map[string]string, management, writer string, retired []string) (map[string]string, error) {
	out := maps.Clone(shared)

	for _, env := range retired {
		switch env {
		case managementEnv:
			return nil, xerrors.Wrap(errPrecondition, "local."+auditRetiredLocal+" が、管理アカウントの env "+env+" を含みます")
		case writer:
			return nil, xerrors.Wrap(errPrecondition, "local."+auditRetiredLocal+" が、GuardDuty の書き手の env "+env+" を含みます")
		}

		if _, ok := shared[env]; !ok {
			return nil, xerrors.Wrap(errPrecondition, "外す env "+env+" が、共有のアカウントの ID の一覧にありません。外す env の対応は、identity root が外すまで共有の一覧に残します")
		}

		delete(out, env)
	}

	out[managementEnv] = management

	return out, nil
}

// retiredIDs は、外す env retired のアカウントの ID。
func retiredIDs(ids map[string]string, retired []string) []string {
	out := make([]string, 0, len(retired))
	for _, env := range retired {
		out = append(out, ids[env])
	}

	return out
}

// guardDutyAccounts は、GuardDuty の finding のアカウントの対応表 findings（外す env を除く）と、外す env を除かない対応表 all
// （どちらも管理アカウントを足したもの）。
type guardDutyAccounts struct {
	findings map[string]string
	all      map[string]string
}

// readGuardDutyAccounts は、共有の parameter を読み、書き手の env writer と外す env retired から guardDutyAccounts を組む。
func readGuardDutyAccounts(c *client, la auditCaller, project string, org orgIdentity, writer string, retired []string) (guardDutyAccounts, error) {
	shared, err := auditSharedIDs(c, la, project, org)
	if err != nil {
		return guardDutyAccounts{}, err
	}

	findings, err := findingIDs(shared, org.management, writer, retired)
	if err != nil {
		return guardDutyAccounts{}, err
	}

	all := maps.Clone(shared)
	all[managementEnv] = org.management

	return guardDutyAccounts{findings: findings, all: all}, nil
}

// passesAuditReader は、module の audit_reader_account_id を渡しているか。argument が無いか、リテラルの null なら
// 渡していない。12桁の ID のリテラルか local.account_ids["<env>"] なら渡している。保管庫の Bucket Policy は、渡した
// ときだけ調査用の role の読み取りの文（reader_statements）を持つ（usecases/audit-evidence/internal/archive-bucket/policy.tf）。
// 実行時に null になりうる式（条件式など）は有無を決められないので errDeclShape。
func passesAuditReader(attr *hclsyntax.Attribute) (bool, error) {
	if attr == nil {
		return false, nil
	}

	if _, ok := accountIDsLocalEnv(attr.Expr); ok {
		return true, nil
	}

	// 式を評価せず、構文で null のリテラルか、補間の無い12桁の文字列のリテラルに限る（定数だけの条件式も受けない）。
	switch e := attr.Expr.(type) {
	case *hclsyntax.LiteralValueExpr:
		if e.Val.IsNull() {
			return false, nil
		}
	case *hclsyntax.TemplateExpr:
		if lit, ok := singleLiteralPart(e); ok && accountID.MatchString(lit) {
			return true, nil
		}
	}

	return false, xerrors.Wrap(errDeclShape, moduleSubject+auditModule+" の audit_reader_account_id が、null・12桁の ID のリテラル・local.account_ids[\"<env>\"] のどれでもありません")
}

// singleLiteralPart は、補間の無い文字列のテンプレートの字面。
func singleLiteralPart(e *hclsyntax.TemplateExpr) (string, bool) {
	if len(e.Parts) != 1 {
		return "", false
	}

	lit, ok := e.Parts[0].(*hclsyntax.LiteralValueExpr)
	if !ok || lit.Val.IsNull() || lit.Val.Type() != cty.String {
		return "", false
	}

	return lit.Val.AsString(), true
}

// readPolicySids は、Bucket Policy の locals の names の文の、配信元ごとでない文の Sid と Effect を読む。文は Sid か
// Effect を持つ object で、入れ子の object（Principal・Condition）はどちらも持たない。perAccountIn が空でなければ、その
// local は Sid が auditConfigDelivery に補間を続ける配信元ごとの文をただ1つ持たなければならず、ほかの local は持てない。
// 文を持たない local が在るか、Sid か Effect が字面でないか、Sid が重なれば errDeclShape。
func readPolicySids(body *hclsyntax.Body, perAccountIn string, names ...string) (map[string]string, error) {
	sids := map[string]string{}
	perAccount := 0

	for _, name := range names {
		attr, err := singleLocal(body, name)
		if err != nil {
			return nil, err
		}

		var objs []*hclsyntax.ObjectConsExpr

		_ = hclsyntax.VisitAll(attr.Expr, func(n hclsyntax.Node) hcl.Diagnostics {
			if obj, ok := n.(*hclsyntax.ObjectConsExpr); ok {
				objs = append(objs, obj)
			}

			return nil
		})

		statements := 0

		for _, obj := range objs {
			st := statementSid(obj)

			switch {
			case !st.found:
				continue
			case st.effect == "" || st.perAccount == (st.sid != "") || st.perAccount && name != perAccountIn:
				return nil, xerrors.Wrap(errDeclShape, "Bucket Policy の "+name+" の文の Sid か Effect が字面ではありません")
			case st.perAccount:
				perAccount++
			case sids[st.sid] != "":
				return nil, xerrors.Wrap(errDeclShape, "Bucket Policy の文の Sid "+st.sid+" が重なります")
			default:
				sids[st.sid] = st.effect
			}

			statements++
		}

		if statements == 0 {
			return nil, xerrors.Wrap(errDeclShape, "Bucket Policy の "+name+" に文がありません")
		}
	}

	if perAccountIn != "" && perAccount != 1 {
		return nil, xerrors.Wrapf(errDeclShape, "Bucket Policy の %s の配信元ごとの文が %d 件です", perAccountIn, perAccount)
	}

	return sids, nil
}

// policyStatement は、Bucket Policy の文の object から読んだ Sid と Effect。字面でないものは空。perAccount は、Sid が
// auditConfigDelivery に補間をただ1つ続ける形であること（そのとき sid は空）。found は、object が文（Sid か Effect を
// 持つ）であること。
type policyStatement struct {
	sid        string
	effect     string
	perAccount bool
	found      bool
}

// statementSid は、object を Bucket Policy の文として読む。キーは識別子でも引用符付きでもよい。
func statementSid(obj *hclsyntax.ObjectConsExpr) policyStatement {
	var sidExpr, effectExpr hclsyntax.Expression

	for _, item := range obj.Items {
		switch objectKey(item.KeyExpr) {
		case "Sid":
			sidExpr = item.ValueExpr
		case "Effect":
			effectExpr = item.ValueExpr
		}
	}

	st := policyStatement{found: sidExpr != nil || effectExpr != nil}
	st.effect = literalText(effectExpr)
	st.sid = literalText(sidExpr)

	// 字面でない Sid のうち、"<auditConfigDelivery>${...}" の形だけを配信元ごとの文として受ける。
	if t, ok := sidExpr.(*hclsyntax.TemplateExpr); ok && st.sid == "" && len(t.Parts) == 2 {
		lit, ok := t.Parts[0].(*hclsyntax.LiteralValueExpr)
		st.perAccount = ok && lit.Val.Type() == cty.String && lit.Val.AsString() == auditConfigDelivery
	}

	return st
}

// objectKey は、object の key の名前。識別子と、引用符付きの字面の文字列を読む。
func objectKey(expr hclsyntax.Expression) string {
	if k, ok := expr.(*hclsyntax.ObjectConsKeyExpr); ok {
		if kw := hcl.ExprAsKeyword(k.Wrapped); kw != "" {
			return kw
		}

		expr = k.Wrapped
	}

	return literalText(expr)
}

// literalText は、変数も関数も使わない式の、空でない文字列の値。そうでなければ空。
func literalText(expr hclsyntax.Expression) string {
	if expr == nil {
		return ""
	}

	v, diags := expr.Value(nil)
	if diags.HasErrors() || !v.IsWhollyKnown() || v.IsNull() || v.Type() != cty.String {
		return ""
	}

	return v.AsString()
}

// landingRowPrefix は、受けの Bucket の行の頭。Config の受けの Bucket の行は頭を持たない。
func landingRowPrefix(w landingWriter) string {
	if w == configLanding {
		return ""
	}

	return w.label + " の"
}

// withFindingAccounts は、GuardDuty の受けの Bucket の複製のルールと alarm を、finding のアカウントの対応表 ids
// （findingIDs が外す env を除いたもの。security-tooling/ADR-0402 決定5）のアカウントごとに組む。行の頭は env の名前で、
// ID を載せない。
func withFindingAccounts(v auditVault, ids map[string]string) auditVault {
	envs := slices.Sorted(maps.Keys(ids))
	v.landingRules, v.replicationAlarms, v.alarmLabels = nil, nil, nil
	v.landingPrefixes = map[string]string{}

	for _, env := range envs {
		id := ids[env]
		v.landingRules = append(v.landingRules, guarddutyLanding.rule+"-"+id)
		v.landingPrefixes[guarddutyLanding.rule+"-"+id] = auditLandingPrefix + id + guarddutyKeySegment
		v.replicationAlarms = append(v.replicationAlarms, v.landingBase+replicationAlarmInfix+id+"-failed", v.landingBase+replicationAlarmInfix+id+"-delayed")
		v.alarmLabels = append(v.alarmLabels, v.rowPrefix+" "+env+" の複製の失敗", v.rowPrefix+" "+env+" の複製の滞り")
	}

	slices.Sort(v.landingRules)

	return v
}

// auditNames は、log-archive のアカウント la の保管庫と Config の受けの Bucket の名前を組む。
func auditNames(project, region string, la auditCaller) auditVault {
	return auditNamesFor(project, region, la, configLanding)
}

// auditNamesFor は、log-archive のアカウント la の保管庫と、書き手 w の受けの Bucket の名前を組む。
func auditNamesFor(project, region string, la auditCaller, w landingWriter) auditVault {
	base := project + "-" + auditEnv + "-audit"
	landing := base + "-" + w.token
	suffix := "-" + la.account + "-" + region + "-an"
	bucket := base + suffix
	source := base + "-access-log"
	prefix := func(service string) string {
		return "arn:" + la.partition + ":" + service + ":" + region + ":" + la.account + ":"
	}
	s3ARN := "arn:" + la.partition + ":s3:::"

	return auditVault{
		bucket:       bucket,
		bucketARN:    s3ARN + bucket,
		alarm:        bucket + "-delivery-stalled",
		topicARN:     prefix("sns") + project + "-" + auditEnv + "-ops-notification",
		source:       source,
		destARN:      prefix("logs") + "delivery-destination:" + source,
		aliasARN:     prefix("kms") + kmsAliasPrefix + base,
		keyARNPrefix: prefix("kms") + "key/",

		landing:           landing + suffix,
		landingARN:        s3ARN + landing + suffix,
		landingBase:       landing,
		landingRules:      []string{w.rule},
		landingPrefixes:   map[string]string{w.rule: auditLandingPrefix},
		replicationAlarms: []string{landing + "-replication-failed", landing + "-replication-delayed"},
		alarmLabels:       []string{landingRowPrefix(w) + "複製の失敗", landingRowPrefix(w) + "複製の滞り"},
		rowPrefix:         landingRowPrefix(w),
		batchRoleARN:      "arn:" + la.partition + iamARNInfix + la.account + ":role/" + landing + "-batch-replication",
	}
}

// checkAuditVault は、log-archive のアカウントの資格情報で、保管庫が書き手の配信の前の形で在ることを確かめる
// （docs/setup/audit-evidence.md「書き手の前の確認」）。読めない応答と aws の失敗は確認に通さず errAWSFailed か
// errAWSResponse で返す。
func checkAuditVault(o options, c *client, w io.Writer) error {
	d, err := readAuditDecl(o)
	if err != nil {
		return err
	}

	la, err := readCaller(c)
	if err != nil {
		return err
	}

	v := auditNames(o.project, o.region, la)
	r := newReport(w, "log-archive の証跡の保管庫（書き手の前の確認）")

	steps := []func() error{
		func() error { return checkAuditObjectLock(c, r, v, d.days) },
		func() error { return checkAuditBucketPolicy(c, r, v.bucket, "保管庫の Bucket Policy ", d.vault, 0) },
		func() error { return checkAuditAlarm(c, r, v, "ALARM", "書き手の配信の前") },
		func() error { return checkAuditDelivery(c, r, v) },
	}

	// 受けの Bucket は、Config の配信元が在るときだけ在る（audit-evidence/ADR-0106 決定1）。
	if sources := len(d.configSources); sources > 0 {
		steps = append(steps,
			func() error { return checkLandingObjectLock(c, r, v) },
			func() error {
				return checkAuditBucketPolicy(c, r, v.landing, "受けの Bucket の Bucket Policy ", d.landing, sources)
			},
			func() error { return checkLandingReplication(c, r, v) },
			func() error { return checkReplicationAlarms(c, r, v) },
		)
	}

	// GuardDuty の受けの Bucket は、GuardDuty の書き手を渡すときだけ在る。
	if g := d.guardduty; g != nil {
		org, err := readOrgIdentity(c)
		if err != nil {
			return err
		}

		accounts, err := readGuardDutyAccounts(c, la, o.project, org, g.env, g.retired)
		if err != nil {
			return err
		}

		ids := accounts.all
		if ids[g.env] == "" {
			return noGuardDutyWriterAccount(g.env)
		}

		vg := withFindingAccounts(auditNamesFor(o.project, o.region, la, guarddutyLanding), accounts.findings)
		steps = append(steps,
			func() error { return checkLandingObjectLock(c, r, vg) },
			func() error {
				return checkAuditBucketPolicy(c, r, vg.landing, "GuardDuty の受けの Bucket の Bucket Policy ", g.landing, 0)
			},
			func() error { return checkLandingReplication(c, r, vg) },
			func() error { return checkReplicationAlarms(c, r, vg) },
			func() error { return checkGuardDutyFolders(c, r, vg, ids, g) },
			func() error { return checkGuardDutyPrefixes(c, r, vg, ids[g.env], retiredIDs(ids, g.retired)) },
		)
	} else {
		steps = append(steps, func() error {
			fmt.Fprintln(w, "  GuardDuty の受けの Bucket は確かめていません（宣言の書き手に guardduty が無い）")

			return nil
		})
	}

	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}

	return r.result()
}

func checkAuditObjectLock(c *client, r *report, v auditVault, days int) error {
	var resp struct {
		Config *struct {
			Enabled string `json:"ObjectLockEnabled"`
			Rule    *struct {
				Retention *struct {
					Mode  string `json:"Mode"`
					Days  *int   `json:"Days"`
					Years *int   `json:"Years"`
				} `json:"DefaultRetention"`
			} `json:"Rule"`
		} `json:"ObjectLockConfiguration"`
	}

	if err := c.read(&resp, "s3api", "get-object-lock-configuration", flagBucket, v.bucket); err != nil {
		return err
	}

	cfg := resp.Config
	enabled := cfg != nil && cfg.Enabled == "Enabled" && cfg.Rule != nil && cfg.Rule.Retention != nil
	r.check(enabled, "Object Lock が有効で、既定の保持が在る")

	if !enabled {
		return nil
	}

	ret := cfg.Rule.Retention
	r.check(ret.Mode == auditRetentionMode, "既定の保持の mode が "+auditRetentionMode)
	r.check(ret.Years == nil && ret.Days != nil && *ret.Days == days, fmt.Sprintf("既定の保持が %d 日（env の root の retention_days）", days))

	return nil
}

// checkAuditBucketPolicy は、bucket の Bucket Policy の文の Sid と Effect が、宣言の配信元ごとでない文 want と、
// configSources 件の Config の配信元ごとの文（Allow）に一致することを確かめる。文の Action・Principal・Condition は
// 見ない（plan の Policy Test の PLAN-AUDIT-03 が見る）。
func checkAuditBucketPolicy(c *client, r *report, bucket, label string, want map[string]string, configSources int) error {
	var resp struct {
		Policy string `json:"Policy"`
	}

	if err := c.read(&resp, "s3api", "get-bucket-policy", flagBucket, bucket); err != nil {
		return quietAWS("s3api get-bucket-policy", err)
	}

	var doc struct {
		Statement []struct {
			Sid    string `json:"Sid"`
			Effect string `json:"Effect"`
		} `json:"Statement"`
	}

	if err := json.Unmarshal([]byte(resp.Policy), &doc); err != nil || len(doc.Statement) == 0 {
		return xerrors.Wrap(errAWSResponse, "s3api get-bucket-policy: Statement の配列を読めません")
	}

	effects := map[string]string{}
	unique := true

	for _, s := range doc.Statement {
		if _, dup := effects[s.Sid]; dup || s.Sid == "" {
			unique = false
		}

		effects[s.Sid] = s.Effect
	}

	r.check(unique, label+"の文の Sid が空でなく重ならない")

	var missing, extra []string

	for sid, effect := range want {
		if effects[sid] != effect {
			missing = append(missing, sid)
		}
	}

	configs := 0

	for sid, effect := range effects {
		switch {
		case want[sid] != "":
		case configSources > 0 && auditConfigSid.MatchString(sid) && effect == "Allow":
			configs++
		default:
			extra = append(extra, auditPublicSid(sid))
		}
	}

	slices.Sort(missing)
	slices.Sort(extra)
	r.check(len(missing) == 0, label+"に宣言の文が、宣言の Effect でそろう（Sid と Effect）"+listed(missing))

	if configSources > 0 {
		r.check(configs == configSources, fmt.Sprintf("%sの Config の配信元ごとの文が、宣言の配信元の数だけ在る（%d 件、宣言 %d）", label, configs, configSources))
	}

	r.check(len(extra) == 0, label+"に宣言に無い文が無い"+listed(extra))

	return nil
}

func listed(names []string) string {
	if len(names) == 0 {
		return ""
	}

	return "（" + strings.Join(names, "・") + "）"
}

// auditPublicSid は、出力に載せる Sid。英数字でない Sid は伏せる（12桁の数字は出力の側でも伏せる）。
func auditPublicSid(sid string) string {
	if !auditPlainSid.MatchString(sid) {
		return "<形の違う Sid>"
	}

	return sid
}

// metricAlarm は、describe-alarms の MetricAlarms の1つ。
type metricAlarm struct {
	Name         string           `json:"AlarmName"`
	State        string           `json:"StateValue"`
	Enabled      bool             `json:"ActionsEnabled"`
	Actions      []string         `json:"AlarmActions"`
	OKActions    []string         `json:"OKActions"`
	InsufActions []string         `json:"InsufficientDataActions"`
	Namespace    string           `json:"Namespace"`
	MetricName   string           `json:"MetricName"`
	Dimensions   []alarmDimension `json:"Dimensions"`
}

// notifiesOnly は、alarm の action が有効で、ALARM・OK・INSUFFICIENT_DATA の通知先がどれも topic だけであること。
func (a metricAlarm) notifiesOnly(topic string) bool {
	want := []string{topic}

	return a.Enabled && slices.Equal(a.Actions, want) && slices.Equal(a.OKActions, want) && slices.Equal(a.InsufActions, want)
}

func readMetricAlarms(c *client, names ...string) ([]metricAlarm, error) {
	var resp struct {
		Alarms *[]metricAlarm `json:"MetricAlarms"`
	}

	args := append(append([]string{"cloudwatch", "describe-alarms", "--alarm-names"}, names...), "--alarm-types", "MetricAlarm")
	if err := c.read(&resp, args...); err != nil {
		return nil, quietAWS("cloudwatch describe-alarms", err)
	}

	if resp.Alarms == nil {
		return nil, xerrors.Wrap(errAWSResponse, "cloudwatch describe-alarms: MetricAlarms がありません")
	}

	return *resp.Alarms, nil
}

func checkAuditAlarm(c *client, r *report, v auditVault, state, when string) error {
	alarms, err := readMetricAlarms(c, v.alarm)
	if err != nil {
		return err
	}

	r.check(len(alarms) == 1 && alarms[0].Name == v.alarm, fmt.Sprintf("配信の途絶の alarm がただ1つ在る（%d 件）", len(alarms)))

	if len(alarms) != 1 || alarms[0].Name != v.alarm {
		return nil
	}

	a := alarms[0]
	r.check(a.State == state, "alarm の状態が "+state+"（"+when+"）")
	r.check(a.notifiesOnly(v.topicARN), "alarm の action が有効で、ALARM・OK・INSUFFICIENT_DATA の通知先がどれも ops-notification の Topic だけ")

	return nil
}

func checkAuditDelivery(c *client, r *report, v auditVault) error {
	var resp struct {
		Deliveries *[]struct {
			Source   string `json:"deliverySourceName"`
			DestARN  string `json:"deliveryDestinationArn"`
			DestType string `json:"deliveryDestinationType"`
		} `json:"deliveries"`
	}

	if err := c.read(&resp, "logs", "describe-deliveries"); err != nil {
		return err
	}

	if resp.Deliveries == nil {
		return xerrors.Wrap(errAWSResponse, "logs describe-deliveries: deliveries がありません")
	}

	var matched, toLogGroup int

	for _, d := range *resp.Deliveries {
		if d.Source != v.source {
			continue
		}

		matched++

		if d.DestARN == v.destARN && d.DestType == "CWL" {
			toLogGroup++
		}
	}

	r.check(matched == 1, fmt.Sprintf("Bucket の delivery source の delivery がただ1つ在る（%d 件）", matched))
	r.check(matched == 1 && toLogGroup == 1, "delivery の送り先がアクセスログの Log Group の delivery destination")

	return nil
}

// checkLandingObjectLock は、受けの Bucket が Object Lock を持たないことを確かめる。Config は Object Lock の既定の
// 保持を持つ Bucket へ配信できない（audit-evidence/ADR-0106）。
func checkLandingObjectLock(c *client, r *report, v auditVault) error {
	var resp struct {
		Config *struct {
			Enabled string `json:"ObjectLockEnabled"`
		} `json:"ObjectLockConfiguration"`
	}

	found, err := c.readOptional("ObjectLockConfigurationNotFoundError", &resp, "s3api", "get-object-lock-configuration", flagBucket, v.landing)
	if err != nil {
		return quietAWS("s3api get-object-lock-configuration", err)
	}

	// 構成が無いことは、ObjectLockConfigurationNotFoundError でだけ知る。構成の在る応答の ObjectLockEnabled は Enabled だけ。
	if found && (resp.Config == nil || resp.Config.Enabled != "Enabled") {
		return xerrors.Wrap(errAWSResponse, "s3api get-object-lock-configuration: ObjectLockEnabled を読めません")
	}

	r.check(!found, v.rowPrefix+"受けの Bucket の Object Lock が有効でない")

	return nil
}

// replicationRule は、get-bucket-replication の Rules の1つ。
type replicationRule struct {
	ID     string `json:"ID"`
	Status string `json:"Status"`
	Filter struct {
		Prefix string `json:"Prefix"`
	} `json:"Filter"`
	Source struct {
		SSEKMS struct {
			Status string `json:"Status"`
		} `json:"SseKmsEncryptedObjects"`
	} `json:"SourceSelectionCriteria"`
	Destination struct {
		Bucket string `json:"Bucket"`
	} `json:"Destination"`
}

// readLandingReplication は、受けの Bucket の複製のルール。複製の設定が無ければ空。受けの Bucket が無ければ
// errAWSFailed（NoSuchBucket）。
func readLandingReplication(c *client, v auditVault) ([]replicationRule, error) {
	var resp struct {
		Config *struct {
			Rules []replicationRule `json:"Rules"`
		} `json:"ReplicationConfiguration"`
	}

	found, err := c.readOptional("ReplicationConfigurationNotFoundError", &resp, "s3api", "get-bucket-replication", flagBucket, v.landing)
	if err != nil || !found {
		return nil, err
	}

	if resp.Config == nil {
		return nil, xerrors.Wrap(errAWSResponse, "s3api get-bucket-replication: ReplicationConfiguration がありません")
	}

	return resp.Config.Rules, nil
}

// ruleIDsMatch は、複製のルールの ID の集合が、宣言から組んだ v.landingRules とちょうど一致すること。
func ruleIDsMatch(rules []replicationRule, v auditVault) bool {
	ids := make([]string, 0, len(rules))
	for _, rule := range rules {
		ids = append(ids, rule.ID)
	}

	slices.Sort(ids)

	return slices.Equal(ids, v.landingRules)
}

// carries は、ルールが Enabled で、SSE-KMS の object を、保管庫へ送ること（audit-evidence/ADR-0106 決定3）。
func (rule replicationRule) carries(v auditVault) bool {
	return rule.Status == "Enabled" && rule.Source.SSEKMS.Status == "Enabled" && rule.Destination.Bucket == v.bucketARN
}

// replicatesToVault は、複製のルールが宣言の受けの Bucket のルールとちょうど一致し、どれも Enabled で、その ID の filter の
// prefix の SSE-KMS の object を保管庫へ送ること。
func replicatesToVault(rules []replicationRule, v auditVault) bool {
	return ruleIDsMatch(rules, v) && !slices.ContainsFunc(rules, func(rule replicationRule) bool {
		return !rule.carries(v) || rule.Filter.Prefix != v.landingPrefixes[rule.ID]
	})
}

func checkLandingReplication(c *client, r *report, v auditVault) error {
	rules, err := readLandingReplication(c, v)
	if err != nil {
		return quietAWS("s3api get-bucket-replication", err)
	}

	match := ruleIDsMatch(rules, v)
	// GuardDuty のルールの ID はアカウントの ID を持つので、行には件数だけを出す。
	single := len(v.landingRules) == 1 && v.rowPrefix == ""
	if single {
		r.check(match, fmt.Sprintf("%s受けの Bucket の複製のルールがただ1つの %s（%d 件）", v.rowPrefix, v.landingRules[0], len(rules)))
	} else {
		r.check(match, fmt.Sprintf("%s受けの Bucket の複製のルールが、finding のアカウントごとの %d 件とちょうど一致する（%d 件）", v.rowPrefix, len(v.landingRules), len(rules)))
	}

	if match && single {
		r.check(replicatesToVault(rules, v), v.rowPrefix+"複製のルールが Enabled で、送り先が保管庫")
	} else if match {
		r.check(replicatesToVault(rules, v), v.rowPrefix+"複製のルールがどれも Enabled で、ID ごとの prefix から保管庫へ送る")
	}

	return nil
}

// checkReplicationAlarms は、複製の失敗と滞りの alarm がそれぞれただ1つ在り、通知先がどれも ops-notification の
// Topic だけであることを確かめる。状態は見ない（複製の metrics は複製が無い間は出ず、欠落を ignore で読む）。書き手の後の
// 確認では checkReplicationAlarmStates が状態を見る。
func checkReplicationAlarms(c *client, r *report, v auditVault) error {
	return eachReplicationAlarm(c, r, v, func(label string, a metricAlarm) {
		r.check(a.notifiesOnly(v.topicARN), label+"の alarm の action が有効で、ALARM・OK・INSUFFICIENT_DATA の通知先がどれも ops-notification の Topic だけ")
	})
}

// checkReplicationAlarmStates は、複製の失敗と滞りの alarm がそれぞれただ1つ在り、状態が ALARM でないことを確かめる。
// 複製が無い間は metrics が出ないので、INSUFFICIENT_DATA も受ける。ほかの値は読めない状態として NG にする。
func checkReplicationAlarmStates(c *client, r *report, v auditVault) error {
	return eachReplicationAlarm(c, r, v, func(label string, a metricAlarm) {
		r.check(a.State == "OK" || a.State == "INSUFFICIENT_DATA", label+"の alarm の状態が ALARM でない（OK か INSUFFICIENT_DATA）")
	})
}

// eachReplicationAlarm は、複製の失敗と滞りの alarm を1回で読み、それぞれがただ1つ在ることを行に出し、ただ1つのときだけ
// each に渡す。
func eachReplicationAlarm(c *client, r *report, v auditVault, each func(label string, a metricAlarm)) error {
	alarms, err := readMetricAlarms(c, v.replicationAlarms...)
	if err != nil {
		return err
	}

	labels := v.alarmLabels

	for i, name := range v.replicationAlarms {
		var got []metricAlarm

		for _, a := range alarms {
			if a.Name == name {
				got = append(got, a)
			}
		}

		r.check(len(got) == 1, fmt.Sprintf("%sの alarm がただ1つ在る（%d 件）", labels[i], len(got)))

		if len(got) == 1 {
			each(labels[i], got[0])
		}
	}

	return nil
}

// checkGuardDutyFolders は、GuardDuty の受けの Bucket に、detector のリージョンごとの folder
// （AWSLogs/<委任管理者のアカウント>/GuardDuty/<リージョン>/）が 0 byte で在ることを確かめる（audit-evidence/ADR-0106
// 決定9）。委任管理者のアカウントの ID は、アカウントの ID の対応表から宣言の env で引く。行にアカウントの ID は載せない。
func checkGuardDutyFolders(c *client, r *report, v auditVault, ids map[string]string, g *auditGuardDutyDecl) error {
	account := ids[g.env]
	if account == "" {
		return noGuardDutyWriterAccount(g.env)
	}

	for _, region := range g.regions {
		// folder の key は、その key を接頭辞に持つ key の辞書順で最初に来る。
		var resp struct {
			KeyCount *int `json:"KeyCount"`
			Contents []struct {
				Key  string `json:"Key"`
				Size *int64 `json:"Size"`
			} `json:"Contents"`
		}

		key := auditLandingPrefix + account + guarddutyKeySegment + region + "/"

		if err := c.read(&resp, "s3api", listObjectsV2, flagBucket, v.landing, flagPrefix, key, "--max-keys", "1", flagNoPaginate); err != nil {
			return quietAWS(listObjectsRead, err)
		}

		if resp.KeyCount == nil || *resp.KeyCount != len(resp.Contents) || len(resp.Contents) > 1 || len(resp.Contents) == 1 && resp.Contents[0].Size == nil {
			return xerrors.Wrap(errAWSResponse, listObjectsRead+": KeyCount か Contents の Size を読めません")
		}

		found := len(resp.Contents) == 1 && resp.Contents[0].Key == key
		r.check(found && *resp.Contents[0].Size == 0, fmt.Sprintf("GuardDuty の受けの Bucket に %s の folder（AWSLogs/<%s>/GuardDuty/%s/）が 0 byte で在る", region, g.env, region))
	}

	return nil
}

// checkGuardDutyPrefixes は、GuardDuty の受けの Bucket の AWSLogs/ の直下のアカウントの prefix のうち、その
// `AWSLogs/<アカウント>/GuardDuty/` を運ぶ Enabled の複製のルール（保管庫へ送るもの）が無いものを数える。そのアカウントの
// finding は、どの複製のルールにも当たらず、保管庫に入らないまま受けの Bucket の失効で消えうる（audit-evidence/ADR-0106 の
// 検証方法）。この件数から、既に消えた版は分からない。外れた prefix は数だけを出し、ID を載せない。外した env のアカウント
// retired の prefix は、外す前の確認（checkGuardDutyRetireDrain）が版を照らしたので数えず、その数を別に出す。委任管理者 admin の
// prefix は folder（決定9）が在るので一覧に必ず現れる。現れなければ一覧を読めていないとして errAWSResponse。
func checkGuardDutyPrefixes(c *client, r *report, v auditVault, admin string, retired []string) error {
	rules, err := readLandingReplication(c, v)
	if err != nil {
		return quietAWS("s3api get-bucket-replication", err)
	}

	carried := map[string]bool{}

	for _, rule := range rules {
		if rule.carries(v) {
			carried[rule.Filter.Prefix] = true
		}
	}

	var resp struct {
		IsTruncated    *bool `json:"IsTruncated"`
		CommonPrefixes []struct {
			Prefix string `json:"Prefix"`
		} `json:"CommonPrefixes"`
	}

	if err := c.read(&resp, "s3api", listObjectsV2, flagBucket, v.landing, flagPrefix, auditLandingPrefix, "--delimiter", "/", flagNoPaginate); err != nil {
		return quietAWS(listObjectsRead, err)
	}

	if resp.IsTruncated == nil || *resp.IsTruncated {
		return xerrors.Wrap(errAWSResponse, listObjectsRead+": AWSLogs/ の下の prefix を1回で読めません（IsTruncated）")
	}

	if !slices.ContainsFunc(resp.CommonPrefixes, func(p struct {
		Prefix string `json:"Prefix"`
	}) bool {
		return p.Prefix == auditLandingPrefix+admin+"/"
	}) {
		return xerrors.Wrap(errAWSResponse, listObjectsRead+": AWSLogs/ の下の prefix に、folder の在る委任管理者の prefix がありません")
	}

	outside, skipped := 0, 0

	for _, p := range resp.CommonPrefixes {
		switch {
		case carried[p.Prefix+"GuardDuty/"]:
		case slices.ContainsFunc(retired, func(id string) bool { return p.Prefix == auditLandingPrefix+id+"/" }):
			skipped++
		default:
			outside++
		}
	}

	r.check(outside == 0, fmt.Sprintf("GuardDuty の受けの Bucket の AWSLogs/ の下のアカウントの prefix が、どれも複製のルールに運ばれる（ルールの無いもの %d 件）", outside))

	if skipped > 0 {
		fmt.Fprintf(r.w, "  外した env のアカウントの prefix %d 件は数えていません（local.%s）\n", skipped, auditRetiredLocal)
	}

	return nil
}

// checkAuditDescribeKey は、管理アカウントの資格情報で、log-archive の鍵の DescribeKey が alias の ARN では通り、
// key の ARN では拒まれることを確かめる（audit-evidence/ADR-0201 決定5、Key Policy の kms:RequestAlias）。
// 拒否でない失敗は、拒まれたことの証拠にしない。
func checkAuditDescribeKey(o options, c *client, w io.Writer) error {
	admin, err := readCaller(c)
	if err != nil {
		return err
	}

	var org struct {
		Organization struct {
			MasterAccountID string `json:"MasterAccountId"`
		} `json:"Organization"`
	}

	if err := c.read(&org, "organizations", "describe-organization"); err != nil {
		return err
	}

	if org.Organization.MasterAccountID == "" {
		return xerrors.Wrap(errAWSResponse, "organizations describe-organization: MasterAccountId がありません")
	}

	if org.Organization.MasterAccountID != admin.account {
		return xerrors.Wrap(errPrecondition, "資格情報が組織の管理アカウントのものではありません")
	}

	accounts, err := listAccounts(c)
	if err != nil {
		return err
	}

	la, found, err := accountNamed(accounts, accountName(o.project, auditEnv))
	if err != nil {
		return err
	}

	r := newReport(w, "管理アカウントからの log-archive の証跡の鍵の DescribeKey（書き手の前の確認）")
	r.check(found && la.State == "ACTIVE" && la.ID != admin.account, "組織に ACTIVE の "+accountName(o.project, auditEnv)+" のアカウントが在る")

	if !found || la.State != "ACTIVE" || la.ID == admin.account {
		return r.result()
	}

	v := auditNames(o.project, o.region, auditCaller{account: la.ID, partition: admin.partition})

	var resp struct {
		Key *struct {
			Arn   string `json:"Arn"`
			State string `json:"KeyState"`
		} `json:"KeyMetadata"`
	}

	if err := c.read(&resp, "kms", "describe-key", flagKeyID, v.aliasARN); err != nil {
		return err
	}

	if resp.Key == nil {
		return xerrors.Wrap(errAWSResponse, "kms describe-key: KeyMetadata がありません")
	}

	keyOK := strings.HasPrefix(resp.Key.Arn, v.keyARNPrefix) && len(resp.Key.Arn) > len(v.keyARNPrefix)
	r.check(keyOK && resp.Key.State == "Enabled", "alias の ARN の DescribeKey が通り、log-archive の Enabled の鍵を返す")

	if !keyOK {
		r.ng("key の ARN の DescribeKey が拒まれる（alias から鍵の ARN を引けないので確かめていません）")

		return r.result()
	}

	res, err := c.call("", "kms", "describe-key", flagKeyID, resp.Key.Arn)

	var denied bool

	switch {
	case err == nil:
	case xerrors.Is(err, errAWSFailed):
		fields, ok := publicdiag.CLI(res.stderr)
		denied = ok && slices.Contains(fields, publicdiag.Field{Name: "code", Value: "AccessDeniedException"}) &&
			slices.Contains(fields, publicdiag.Field{Name: "operation", Value: "DescribeKey"})
	default:
		return err
	}

	r.check(denied, "key の ARN の DescribeKey が AccessDeniedException で拒まれる（Key Policy と IAM の拒否は区別しない）")

	return r.result()
}

// retryReplication は、log-archive のアカウントの資格情報で、書き手 w の受けの Bucket の複製の状態が FAILED の版を
// 保管庫へ運ぶ S3 Batch Replication の job を作る（audit-evidence/ADR-0106 決定8）。manifest は S3 が生成し、manifest と
// 完了の report を保存しない。名前は資格情報のアカウントから組むので、受けの Bucket（アカウント ID を名前に持つ）と
// 保管庫への複製のルールが読めることを、資格情報が log-archive のアカウントであることの確かめにする。FAILED の版が
// 在るかは読まないので、確認を受ければ毎回 job を作る。
func retryReplication(o options, c *client, t *terminal, w landingWriter, kind replicationJobKind) error {
	la, err := readCaller(c)
	if err != nil {
		return err
	}

	v, ids, err := retryVault(o, c, la, w)
	if err != nil {
		return err
	}

	role, err := checkBatchReplicationRole(c, v)
	if err != nil {
		return err
	}

	run := o.now().UTC().Format("20060102T150405.000000000Z")

	// 状態を持たない版は、運ぶ前に現行・非現行の版ごとに出し、候補として残して後の確認（checkGuardDutyBackfill）が
	// 照らす（audit-evidence/ADR-0106 決定8）。列挙か状態の読み取りが落ちるか、候補が0件なら job を作らない。
	var candidates []backfillCandidate

	if kind.perRun {
		if candidates, err = perRunBackfillCandidates(o, c, t, la, v, ids); err != nil {
			return err
		}

		if len(candidates) == 0 {
			fmt.Fprintf(t.out, "受けの Bucket %s に、複製の状態を持たない版はありません。job は作りません\n", v.landing)

			return nil
		}
	}

	fmt.Fprintf(t.out, "受けの Bucket %s の、%sを保管庫へ運ぶ S3 Batch Replication の job を作ります（role %s、"+
		"manifest は S3 が生成して保存せず、完了の report も保存しません。job は確認を待たずに始まります）\n", v.landing, kind.target, role)

	if err := t.confirm(o.project); err != nil {
		return err
	}

	// 候補を残せなければ、後で照らせないので job を作らない。
	if len(candidates) > 0 {
		if err := writeBackfillCandidates(o, v, run, candidates); err != nil {
			return err
		}

		fmt.Fprintf(t.out, "候補 %d 件を %s に残しました（確認の入口が照らします）\n", len(candidates), backfillCandidatesPath(v))
	}

	id, err := createReplicationJob(c, v, la, w, kind, run)
	if err != nil {
		return err
	}

	status, err := rereadJobStatus(o, c, la, id)
	if err != nil {
		return xerrors.Wrap(err, "作った job "+id+" を読めません")
	}

	fmt.Fprintf(t.out, "✅ job %s を作りました（状態 %s）\n", id, status)

	return nil
}

// guardDutyFindingAccounts は、GuardDuty の書き手の宣言と退役の一覧から、findings を書くアカウントの env と ID の対応を返す。
func guardDutyFindingAccounts(o options, c *client, la auditCaller) (map[string]string, error) {
	writer, retired, err := readGuardDutyRetirement(o)
	if err != nil {
		return nil, err
	}

	org, err := readOrgIdentity(c)
	if err != nil {
		return nil, err
	}

	accounts, err := readGuardDutyAccounts(c, la, o.project, org, writer, retired)
	if err != nil {
		return nil, err
	}

	return accounts.findings, nil
}

// checkBatchReplicationRole は、v の Batch Replication の role が在り、その Arn が宣言のものであることを確かめ、role の名前を
// 返す。無ければ errPrecondition、Arn が読めないか違えば errAWSResponse。
func checkBatchReplicationRole(c *client, v auditVault) (string, error) {
	role := v.batchRoleARN[strings.LastIndex(v.batchRoleARN, "/")+1:]

	var roleResp struct {
		Role *struct {
			Arn string `json:"Arn"`
		} `json:"Role"`
	}

	found, err := c.readOptional("NoSuchEntity", &roleResp, "iam", "get-role", flagRoleName, role)
	if err != nil {
		return "", err
	}

	if !found {
		return "", xerrors.Wrap(errPrecondition, "Batch Replication の role "+role+" がありません")
	}

	if roleResp.Role == nil || roleResp.Role.Arn != v.batchRoleARN {
		return "", xerrors.Wrap(errAWSResponse, "iam get-role: Batch Replication の role の Arn を読めません")
	}

	return role, nil
}

// perRunBackfillCandidates は、資格情報が log-archive の break-glass の role のセッションであることを確かめ、受けの Bucket の
// 版を出して、複製の状態を持たない版を候補として返す。job は所有者が break-glass の role の profile で作る
// （audit-evidence/ADR-0106 決定8）。role の名前は organization-baseline の公開契約。
func perRunBackfillCandidates(o options, c *client, t *terminal, la auditCaller, v auditVault, ids map[string]string) ([]backfillCandidate, error) {
	var who struct {
		Arn string `json:"Arn"`
	}

	if err := c.read(&who, "sts", "get-caller-identity"); err != nil {
		return nil, err
	}

	if !strings.HasPrefix(who.Arn, "arn:"+la.partition+":sts::"+la.account+":assumed-role/"+o.project+"-break-glass/") {
		return nil, xerrors.Wrap(errPrecondition, "資格情報が log-archive の "+o.project+"-break-glass の role のセッションではありません")
	}

	versions, err := listLandingVersions(c, v, ids)
	if err != nil {
		return nil, err
	}

	printLandingVersions(t.out, versions, ids)

	var candidates []backfillCandidate

	for _, ver := range versions {
		if ver.status == "NONE" {
			candidates = append(candidates, backfillCandidate{Key: ver.key, VersionID: ver.versionID})
		}
	}

	return candidates, nil
}

// rereadJobStatus は、la のアカウントの S3 Batch Operations の job id を、状態が読めるまで読み直し、その状態を返す。
func rereadJobStatus(o options, c *client, la auditCaller, id string) (string, error) {
	var status string

	err := reread(o, func() (bool, error) {
		var resp struct {
			Job *struct {
				JobID  string `json:"JobId"`
				Status string `json:"Status"`
			} `json:"Job"`
		}

		if err := c.read(&resp, "s3control", "describe-job", flagAccountID, la.account, "--job-id", id); err != nil {
			return false, err
		}

		if resp.Job == nil || resp.Job.JobID != id || resp.Job.Status == "" {
			return false, nil
		}

		status = resp.Job.Status

		return true, nil
	})

	return status, err
}

// createReplicationJob は、create-job を起動して job の ID を返す。ClientRequestToken は起動の時刻から組み、
// 起動ごとに別の job にする。
func createReplicationJob(c *client, v auditVault, la auditCaller, w landingWriter, kind replicationJobKind, run string) (string, error) {
	generator, err := json.Marshal(map[string]any{"S3JobManifestGenerator": map[string]any{
		"ExpectedBucketOwner":  la.account,
		"SourceBucket":         v.landingARN,
		"EnableManifestOutput": false,
		"Filter": map[string]any{
			"EligibleForReplication":    true,
			"ObjectReplicationStatuses": kind.statuses,
		},
	}})
	if err != nil {
		return "", err
	}

	token := strings.ToLower(w.label) + "-replication-" + kind.token + "-" + run

	res, err := c.call("", "s3control", "create-job", flagAccountID, la.account, "--no-confirmation-required",
		"--operation", `{"S3ReplicateObject":{}}`, "--report", `{"Enabled":false}`, "--manifest-generator", string(generator),
		"--priority", "10", "--role-arn", v.batchRoleARN, "--client-request-token", token,
		"--description", jobDescription(w, v, kind, run))
	if err != nil {
		return "", err
	}

	var resp struct {
		JobID string `json:"JobId"`
	}

	if err := json.Unmarshal(res.stdout, &resp); err != nil || resp.JobID == "" {
		return "", xerrors.Wrap(errAWSResponse, "s3control create-job: JobId を読めません。job が作られたかは aws s3control list-jobs で確かめてください")
	}

	return resp.JobID, nil
}

// checkReplicationRetry は、log-archive のアカウントの資格情報で、retryReplication が書き手 lw について作った job のうち
// 最も新しいもの（list-jobs が返す90日以内）が Complete で、失敗した task が無いことを確かめる。job は完了の report を
// 保存しないので、版ごとの失敗の理由は読めない（audit-evidence/ADR-0106 の保証範囲）。
func checkReplicationRetry(o options, c *client, w io.Writer, lw landingWriter, kind replicationJobKind) error {
	la, err := readCaller(c)
	if err != nil {
		return err
	}

	return checkLatestJob(c, w, la, fmt.Sprintf(kind.title, lw.label), kind.description(lw, auditNamesFor(o.project, o.region, la, lw).landing))
}

// jobDescription は、作る job の Description。起動ごとの種類は、起動の識別子 run を足す。
func jobDescription(w landingWriter, v auditVault, kind replicationJobKind, run string) string {
	if kind.perRun {
		return kind.description(w, v.landing) + " " + run
	}

	return kind.description(w, v.landing)
}

// checkLatestJob は、Description が description の S3ReplicateObject の job のうち最も新しいもの（list-jobs が返す
// 90日以内）が Complete で、失敗した task が無く、成功した task が1件以上在ることを確かめる（audit-evidence/ADR-0106
// 決定8）。
func checkLatestJob(c *client, w io.Writer, la auditCaller, title, description string) error {
	var resp struct {
		Jobs []struct {
			JobID       string `json:"JobId"`
			Description string `json:"Description"`
			Operation   string `json:"Operation"`
			Status      string `json:"Status"`
			Created     string `json:"CreationTime"`
			Progress    *struct {
				Total     *int64 `json:"TotalNumberOfTasks"`
				Succeeded *int64 `json:"NumberOfTasksSucceeded"`
				Failed    *int64 `json:"NumberOfTasksFailed"`
			} `json:"ProgressSummary"`
		} `json:"Jobs"`
	}

	if err := c.read(&resp, "s3control", "list-jobs", flagAccountID, la.account); err != nil {
		return err
	}

	r := newReport(w, title)

	latest := -1

	var latestAt time.Time

	for i, j := range resp.Jobs {
		if j.Description != description {
			continue
		}

		// Description の合う行の Operation が読めなければ、ほかの行へ進まずに止める（古い job を最新と取り違えない）。
		if j.Operation == "" {
			return xerrors.Wrap(errAWSResponse, "s3control list-jobs: Operation がありません")
		}

		if j.Operation != "S3ReplicateObject" {
			continue
		}

		at, err := time.Parse(time.RFC3339Nano, j.Created)
		if err != nil {
			return xerrors.Wrap(errAWSResponse, "s3control list-jobs: CreationTime を読めません")
		}

		if latest < 0 || at.After(latestAt) {
			latest, latestAt = i, at
		}
	}

	r.check(latest >= 0, "この入口が作った job が90日以内に在る")

	if latest < 0 {
		return r.result()
	}

	j := resp.Jobs[latest]
	if j.JobID == "" || j.Progress == nil || j.Progress.Total == nil || j.Progress.Succeeded == nil || j.Progress.Failed == nil {
		return xerrors.Wrap(errAWSResponse, "s3control list-jobs: JobId か ProgressSummary の件数がありません")
	}

	fmt.Fprintf(w, "  最新の job %s（作成 %s）: task 全 %d・成功 %d・失敗 %d\n", j.JobID, latestAt.UTC().Format(time.RFC3339), *j.Progress.Total, *j.Progress.Succeeded, *j.Progress.Failed)
	r.check(j.Status == "Complete", "最新の job の状態が Complete（"+j.Status+"）")
	r.check(*j.Progress.Failed == 0, fmt.Sprintf("最新の job の失敗した task が無い（%d 件）", *j.Progress.Failed))
	r.check(*j.Progress.Total > 0, fmt.Sprintf("最新の job の task が1件以上在る（task 全 %d 件）", *j.Progress.Total))
	r.check(*j.Progress.Succeeded > 0, fmt.Sprintf("最新の job の成功した task が1件以上在る（%d 件）", *j.Progress.Succeeded))

	return r.result()
}

// auditTrailPrefix は、組織の trail が組織の ID の下に配信する object の key の接頭辞（CloudTrail の組織の trail の
// 配信先の形。Bucket Policy の AWSCloudTrailOrganizationWrite の文の Resource と同じ）。
func auditTrailPrefix(orgID string) string {
	return auditLandingPrefix + orgID + "/"
}

// auditRetentionSlack は、object の保持の期限と、作成の時刻に既定の保持の日数を足した時刻の、許す差。
const auditRetentionSlack = time.Hour

// checkAuditWriter は、log-archive のアカウントの資格情報で、書き手が配信を始めた後の保管庫を確かめる
// （docs/setup/audit-evidence.md「書き手の後の確認」）。配信された object が無ければ NG にする（書き手がまだ配信して
// いないことを確認に通さない）。Config は、宣言の配信元の env ごとに見る。aws の失敗の文は、どの経路でも code と
// 操作の名前だけにする。
func checkAuditWriter(o options, c *client, w io.Writer) error {
	since, err := parseAuditSince(o.since)
	if err != nil {
		return err
	}

	d, err := readAuditDecl(o)
	if err != nil {
		return err
	}

	la, err := readCaller(c)
	if err != nil {
		return quietAWS("sts get-caller-identity", err)
	}

	org, err := readOrgIdentity(c)
	if err != nil {
		return err
	}

	if !organizationID.MatchString(org.id) {
		return xerrors.Wrap(errAWSResponse, "organizations describe-organization: 組織の ID を読めません")
	}

	v := auditNames(o.project, o.region, la)
	r := newReport(w, "log-archive の証跡の保管庫（書き手の後の確認）")

	if err := checkAuditObjectRetention(c, r, v, auditTrailPrefix(org.id), d.days); err != nil {
		return err
	}

	// 受けの Bucket は、Config の配信元が在るときだけ在る（audit-evidence/ADR-0106 決定1）。
	if len(d.configSources) == 0 {
		fmt.Fprintln(w, "  Config の配信は確かめていません（宣言の配信元 config_source_envs が0件）")
	} else {
		ids, err := auditAccountIDs(c, la, o.project, org)
		if err != nil {
			return err
		}

		if err := checkConfigSources(c, r, w, v, d.configSources, ids, d.days, since); err != nil {
			return err
		}

		if err := checkReplicationAlarmStates(c, r, v); err != nil {
			return err
		}
	}

	if err := checkAuditAlarm(c, r, v, "OK", "書き手の配信の後"); err != nil {
		return err
	}

	return r.result()
}

// auditAccountIDs は、配信元の env をアカウントの ID へ解く対応表。log-archive の資格情報で引けるのは、管理アカウントが
// 組織へ共有する parameter だけである（organizations list-accounts はメンバーから呼べない）。対応表の log-archive が
// 資格情報のアカウントでなければ errPrecondition（別のアカウントの資格情報か、env と ID の対応がずれた対応表）。
func auditAccountIDs(c *client, la auditCaller, project string, org orgIdentity) (map[string]string, error) {
	ids, err := auditSharedIDs(c, la, project, org)
	if err != nil {
		return nil, err
	}

	ids[managementEnv] = org.management

	return ids, nil
}

// auditSharedIDs は、管理アカウントが組織へ共有する parameter の対応表そのもの（管理アカウントを足さない）。対応表の
// log-archive が資格情報のアカウントでなければ errPrecondition。
func auditSharedIDs(c *client, la auditCaller, project string, org orgIdentity) (map[string]string, error) {
	ids, err := readAccountIDsParameter(c, c.region, la.partition, project, org.management)
	if err != nil {
		return nil, err
	}

	if ids[auditEnv] != la.account {
		return nil, xerrors.Wrap(errPrecondition, "資格情報のアカウントが、アカウントの ID の対応表の "+auditEnv+" ではありません")
	}

	return ids, nil
}

// checkAuditObjectRetention は、prefix の下の key の辞書順で最初の object を読み、その保持が既定の保持（COMPLIANCE・days
// 日）であることを確かめる。object の key と組織の ID は出力に載せない（aws の失敗の文も、code と操作の名前だけにする）。
func checkAuditObjectRetention(c *client, r *report, v auditVault, prefix string, days int) error {
	var list struct {
		KeyCount *int `json:"KeyCount"`
		Contents []struct {
			Key          string `json:"Key"`
			LastModified string `json:"LastModified"`
		} `json:"Contents"`
	}

	if err := c.read(&list, "s3api", listObjectsV2, flagBucket, v.bucket, flagPrefix, prefix, "--max-keys", "1", flagNoPaginate); err != nil {
		return quietAWS(listObjectsRead, err)
	}

	if list.KeyCount == nil || *list.KeyCount != len(list.Contents) || *list.KeyCount > 1 {
		return xerrors.Wrap(errAWSResponse, listObjectsRead+": KeyCount と Contents を読めません")
	}

	r.check(len(list.Contents) == 1, "組織の trail が配信した object が在る（AWSLogs/<組織の ID>/ の下）")

	if len(list.Contents) == 0 {
		return nil
	}

	obj := list.Contents[0]

	created, err := time.Parse(time.RFC3339Nano, obj.LastModified)
	if err != nil || !strings.HasPrefix(obj.Key, prefix) || obj.Key == prefix {
		return xerrors.Wrap(errAWSResponse, listObjectsRead+": object の key か LastModified を読めません")
	}

	var ret struct {
		Retention *struct {
			Mode  string `json:"Mode"`
			Until string `json:"RetainUntilDate"`
		} `json:"Retention"`
	}

	found, err := c.readOptional("NoSuchObjectLockConfiguration", &ret, "s3api", "get-object-retention", flagBucket, v.bucket, "--key", obj.Key)
	if err != nil {
		return quietAWS("s3api get-object-retention", err)
	}

	if found && ret.Retention == nil {
		return xerrors.Wrap(errAWSResponse, "s3api get-object-retention: Retention がありません")
	}

	r.check(found, "object に保持が付く")

	if !found {
		return nil
	}

	until, err := time.Parse(time.RFC3339Nano, ret.Retention.Until)
	if err != nil {
		return xerrors.Wrap(errAWSResponse, "s3api get-object-retention: RetainUntilDate を読めません")
	}

	want := created.AddDate(0, 0, days)
	r.check(ret.Retention.Mode == auditRetentionMode, "object の保持の mode が "+auditRetentionMode)
	r.check(until.Sub(want).Abs() < auditRetentionSlack, fmt.Sprintf("object の保持の期限が、作成から %d 日（env の root の retention_days）", days))

	return nil
}

// auditLandingPrefix は、受けの Bucket の複製のルールが保管庫へ送る key の接頭辞。Config はこの下の、アカウントの ID の段に
// 配信する。
const auditLandingPrefix = "AWSLogs/"

// headObjectRead は、版の複製の状態と保持を読む操作。既定の読み取りの動詞に当たらないので、使う入口の namedReads に
// 完全一致で名指す（repository-wide/ADR-0702 決定26）。
const headObjectRead = "s3api head-object"

// s3api の読み取りの操作の名前と、その誤りの文言に使う名前。
const (
	headObject      = "head-object"
	listObjectsV2   = "list-objects-v2"
	listObjectsRead = "s3api list-objects-v2"
)

// guarddutyKeySegment は、受けの Bucket の key で、アカウントの段の後に GuardDuty が配信する段。
const guarddutyKeySegment = "/GuardDuty/"

// replicationAlarmInfix は、複製の失敗と遅延の alarm の名前で、受けの Bucket の名前の後に続く段。
const replicationAlarmInfix = "-replication-"

// backfillRecordSubject は、候補の記録の読み書きの誤りの文言で、記録の path の前に置く語。
const backfillRecordSubject = "候補の記録 "

// noGuardDutyWriterAccount は、アカウントの ID の対応表に GuardDuty の書き手の env が無いことを示す errPrecondition を返す。
func noGuardDutyWriterAccount(env string) error {
	return xerrors.Wrap(errPrecondition, "アカウントの ID の対応表に、GuardDuty の書き手の env "+env+" がありません")
}

// landingVersion は、受けの Bucket の、GuardDuty の複製のルールの prefix の下の版（0 byte の版を含む）と、その大きさ
// （byte）と複製の状態（状態を持たなければ NONE）。
type landingVersion struct {
	key, versionID, status string
	size                   int64
	latest                 bool
}

// listLandingVersions は、GuardDuty の受けの Bucket の AWSLogs/ の下の版のうち、宣言の finding のアカウント ids の
// 複製のルールの prefix の下にある版を、0 byte の版を含め、head-object で複製の状態を読んで返す。delete marker は返さない。
// 続きの印が欠けるか既に読んだ印に戻れば errAWSResponse。
func listLandingVersions(c *client, v auditVault, ids map[string]string) ([]landingVersion, error) {
	var out []landingVersion

	for _, env := range slices.Sorted(maps.Keys(ids)) {
		versions, err := listLandingPrefix(c, v, auditLandingPrefix+ids[env]+guarddutyKeySegment)
		if err != nil {
			return nil, err
		}

		out = append(out, versions...)
	}

	return out, nil
}

// listLandingPrefix は、受けの Bucket の prefix の下の版を、続きの印を辿って終わりまで読む。続きの印が欠けるか、既に
// 読んだ組に戻れば、全部を読めたと言えないので errAWSResponse。
func listLandingPrefix(c *client, v auditVault, prefix string) ([]landingVersion, error) {
	var out []landingVersion

	marker := [2]string{}
	seen := map[[2]string]bool{}

	for {
		versions, next, truncated, err := readLandingPage(c, v, prefix, marker)
		if err != nil {
			return nil, err
		}

		out = append(out, versions...)

		if !truncated {
			return out, nil
		}

		if next[0] == "" || next[1] == "" || seen[next] {
			return nil, xerrors.Wrap(errAWSResponse, "s3api list-object-versions: 続きの印を読めないか、既に読んだ印に戻ります")
		}

		seen[next] = true
		marker = next
	}
}

// readLandingPage は、受けの Bucket の prefix の下の版の1頁（marker は続きの key と version ID の印、空なら最初の頁）を
// 読み、各版の複製の状態を head-object で読んで返す。次の頁の印と、続きがあるかも返す。Key・VersionId・Size が欠けるか
// prefix の外の版があれば errAWSResponse。
func readLandingPage(c *client, v auditVault, prefix string, marker [2]string) ([]landingVersion, [2]string, bool, error) {
	var list struct {
		IsTruncated *bool  `json:"IsTruncated"`
		NextKey     string `json:"NextKeyMarker"`
		NextVersion string `json:"NextVersionIdMarker"`
		Versions    []struct {
			Key       string `json:"Key"`
			VersionID string `json:"VersionId"`
			Size      *int64 `json:"Size"`
			IsLatest  bool   `json:"IsLatest"`
		} `json:"Versions"`
	}

	args := []string{"s3api", "list-object-versions", flagBucket, v.landing, flagPrefix, prefix, flagNoPaginate}
	if marker[0] != "" {
		args = append(args, "--key-marker", marker[0], "--version-id-marker", marker[1])
	}

	if err := c.read(&list, args...); err != nil {
		return nil, [2]string{}, false, quietAWS("s3api list-object-versions", err)
	}

	if list.IsTruncated == nil {
		return nil, [2]string{}, false, xerrors.Wrap(errAWSResponse, "s3api list-object-versions: IsTruncated を読めません")
	}

	out := make([]landingVersion, 0, len(list.Versions))

	for _, ver := range list.Versions {
		if ver.Key == "" || ver.VersionID == "" || ver.Size == nil || !strings.HasPrefix(ver.Key, prefix) {
			return nil, [2]string{}, false, xerrors.Wrap(errAWSResponse, "s3api list-object-versions: Key・VersionId・Size を読めないか、prefix の外の版があります")
		}

		status, err := readReplicationStatus(c, v.landing, ver.Key, ver.VersionID)
		if err != nil {
			return nil, [2]string{}, false, err
		}

		out = append(out, landingVersion{key: ver.Key, versionID: ver.VersionID, status: status, size: *ver.Size, latest: ver.IsLatest})
	}

	return out, [2]string{list.NextKey, list.NextVersion}, *list.IsTruncated, nil
}

// readReplicationStatus は、受けの Bucket の版の複製の状態。状態を持たなければ NONE。
func readReplicationStatus(c *client, bucket, key, versionID string) (string, error) {
	var head struct {
		ReplicationStatus string `json:"ReplicationStatus"`
	}

	if err := c.read(&head, "s3api", headObject, flagBucket, bucket, "--key", key, flagVersionID, versionID); err != nil {
		return "", quietAWS(headObjectRead, err)
	}

	if head.ReplicationStatus == "" {
		return "NONE", nil
	}

	return head.ReplicationStatus, nil
}

// underFindingPrefix は、key が finding のアカウント ids のどれかの AWSLogs/<アカウント>/GuardDuty/ の下にあること。
func underFindingPrefix(key string, ids map[string]string) bool {
	for _, id := range ids {
		if strings.HasPrefix(key, auditLandingPrefix+id+guarddutyKeySegment) {
			return true
		}
	}

	return false
}

// maskedKey は、key の AWSLogs/<アカウント>/ を AWSLogs/<env>/ に替える。行にアカウントの ID を載せない。
func maskedKey(key string, ids map[string]string) string {
	for env, id := range ids {
		if rest, ok := strings.CutPrefix(key, auditLandingPrefix+id+"/"); ok {
			return "AWSLogs/<" + env + ">/" + rest
		}
	}

	return key
}

// printLandingVersions は、版ごとに key（アカウントは env に替える）・version ID・現行か非現行か・大きさ・複製の状態を出し、
// 複製の状態を持たない版の数を返す。
func printLandingVersions(w io.Writer, versions []landingVersion, ids map[string]string) int {
	pending := 0

	fmt.Fprintf(w, "GuardDuty の受けの Bucket の、finding のアカウントの prefix の下の版（%d 件）\n", len(versions))

	for _, ver := range versions {
		state := "非現行"
		if ver.latest {
			state = "現行"
		}

		fmt.Fprintf(w, "  %s（version %s、%s、%d byte）: 複製の状態 %s\n", maskedKey(ver.key, ids), ver.versionID, state, ver.size, ver.status)

		if ver.status == "NONE" {
			pending++
		}
	}

	return pending
}

// backfillCandidate は、状態を持たない版を運ぶ job を作る前に出した、回収の候補の版。
type backfillCandidate struct {
	Key       string `json:"key"`
	VersionID string `json:"versionId"`
}

// backfillRecord は、job を作る前に残す候補の記録。landing は受けの Bucket の名前、run は job の Description に足す
// 起動の識別子。
type backfillRecord struct {
	Landing    string              `json:"landing"`
	Run        string              `json:"run"`
	Candidates []backfillCandidate `json:"candidates"`
}

// backfillCandidatesName は、候補の記録の file の名前（setupRecordDir の下）。
func backfillCandidatesName(v auditVault) string {
	return v.landing + "-backfill-candidates.json"
}

// backfillCandidatesPath は、候補の記録の、リポジトリの直下からのパス。
func backfillCandidatesPath(v auditVault) string {
	return setupRecordDir + "/" + backfillCandidatesName(v)
}

func writeBackfillCandidates(o options, v auditVault, run string, candidates []backfillCandidate) error {
	b, err := json.MarshalIndent(backfillRecord{Landing: v.landing, Run: run, Candidates: candidates}, "", "  ")
	if err != nil {
		return err
	}

	if o.writeFile == nil {
		return xerrors.Wrap(errPrecondition, "候補の記録を書けません")
	}

	if err := o.writeFile(backfillCandidatesName(v), b); err != nil {
		return xerrors.Wrap(errPrecondition, backfillRecordSubject+backfillCandidatesPath(v)+" を書けません: "+err.Error())
	}

	return nil
}

// readBackfillCandidates は、job を作る前に残した候補の記録を読む。無いか、別の受けの Bucket の記録か、候補が0件なら
// errPrecondition。
func readBackfillCandidates(o options, v auditVault) (backfillRecord, error) {
	b, err := o.readFile(backfillCandidatesPath(v))
	if err != nil {
		return backfillRecord{}, xerrors.Wrap(errPrecondition, backfillRecordSubject+backfillCandidatesPath(v)+" を読めません。guardduty-replication-backfill を走らせた checkout で確かめてください")
	}

	var rec backfillRecord
	if err := json.Unmarshal(b, &rec); err != nil || rec.Landing != v.landing || rec.Run == "" || len(rec.Candidates) == 0 {
		return backfillRecord{}, xerrors.Wrap(errPrecondition, backfillRecordSubject+backfillCandidatesPath(v)+" が、この受けの Bucket の、起動の識別子と1件以上の候補を持つ記録ではありません")
	}

	for _, cand := range rec.Candidates {
		if cand.Key == "" || cand.VersionID == "" {
			return backfillRecord{}, xerrors.Wrap(errPrecondition, "候補の記録に、key か version ID の無い候補があります")
		}
	}

	return rec, nil
}

// checkGuardDutyBackfill は、log-archive のアカウントの資格情報で、状態を持たない版を運ぶ job の後に、最新の job を確かめ
// （checkReplicationRetry）、job を作る前に残した候補の key と version ID の組をすべて照らす（audit-evidence/ADR-0106
// 決定8）。組ごとに、受けの Bucket のその版の複製の状態が COMPLETED で、保管庫の同じ key と version ID の版が replica で
// Object Lock の保持を持つことを確かめる。版を読めない組を含め、確かめられなかった組を NG の行として出す。
func checkGuardDutyBackfill(o options, c *client, w io.Writer) error {
	writer, retired, err := readGuardDutyRetirement(o)
	if err != nil {
		return err
	}

	la, err := readCaller(c)
	if err != nil {
		return err
	}

	org, err := readOrgIdentity(c)
	if err != nil {
		return err
	}

	accounts, err := readGuardDutyAccounts(c, la, o.project, org, writer, retired)
	if err != nil {
		return err
	}

	ids := accounts.all
	v := withFindingAccounts(auditNamesFor(o.project, o.region, la, guarddutyLanding), accounts.findings)

	rec, err := readBackfillCandidates(o, v)
	if err != nil {
		return err
	}

	// 候補の記録と同じ起動の job を見る。別の起動の job の完了で、この記録の候補を確かめたことにしない。
	jobErr := checkLatestJob(c, w, la, fmt.Sprintf(noneBackfill.title, guarddutyLanding.label), jobDescription(guarddutyLanding, v, noneBackfill, rec.Run))
	if jobErr != nil && !xerrors.Is(jobErr, errNG) {
		return jobErr
	}

	r := newReport(w, fmt.Sprintf("job を作る前の候補 %d 件の、受けの Bucket の複製の状態と保管庫の replica", len(rec.Candidates)))
	unconfirmed := 0

	for _, cand := range rec.Candidates {
		label := maskedKey(cand.Key, ids) + "（version " + cand.VersionID + "）"

		var src struct {
			ReplicationStatus string `json:"ReplicationStatus"`
		}

		var status string

		found, err := c.readOptional("Not Found", &src, "s3api", headObject, flagBucket, v.landing, "--key", cand.Key, flagVersionID, cand.VersionID)

		switch {
		case err != nil:
			status = "受けの Bucket で読めない: " + quietAWS(headObjectRead, err).Error()
		case !found:
			status = "受けの Bucket で読めない"
		default:
			status = src.ReplicationStatus
		}

		var replica struct {
			ReplicationStatus string `json:"ReplicationStatus"`
			Mode              string `json:"ObjectLockMode"`
			Until             string `json:"ObjectLockRetainUntilDate"`
		}

		inVault, vaultErr := c.readOptional("Not Found", &replica, "s3api", headObject, flagBucket, v.bucket, "--key", cand.Key, flagVersionID, cand.VersionID)
		vaultNote := ""

		if vaultErr != nil {
			inVault = false
			vaultNote = "、保管庫で読めない: " + quietAWS(headObjectRead, vaultErr).Error()
		}

		completed := err == nil && found && src.ReplicationStatus == "COMPLETED"
		held := inVault && replica.ReplicationStatus == "REPLICA" && replica.Mode != "" && replica.Until != ""
		r.check(completed, label+"の、受けの Bucket の複製の状態が COMPLETED（"+status+"）")
		r.check(held, fmt.Sprintf("%sの replica が保管庫に在り、Object Lock の保持を持つ（在る %t、mode %s、期限 %s%s）", label, inVault, replica.Mode, replica.Until, vaultNote))

		if !completed || !held {
			unconfirmed++
		}
	}

	fmt.Fprintf(w, "  候補 %d 件のうち、確かめられなかった組 %d 件\n", len(rec.Candidates), unconfirmed)

	if err := r.result(); err != nil {
		return err
	}

	return jobErr
}

// retryVault は、資格情報のアカウント la から書き手 w の受けの Bucket と保管庫の名前を組み（GuardDuty なら findings を書く
// アカウントの対応も返す）、受けの Bucket の複製のルールが宣言どおり保管庫へ送ることを確かめる。受けの Bucket が無いか、
// ルールが宣言どおりでなければ errPrecondition。
func retryVault(o options, c *client, la auditCaller, w landingWriter) (auditVault, map[string]string, error) {
	v := auditNamesFor(o.project, o.region, la, w)

	var ids map[string]string

	if w == guarddutyLanding {
		var err error
		if ids, err = guardDutyFindingAccounts(o, c, la); err != nil {
			return auditVault{}, nil, err
		}

		v = withFindingAccounts(v, ids)
	}

	rules, err := readLandingReplication(c, v)
	if xerrors.Is(err, errAWSFailed) && strings.Contains(err.Error(), "NoSuchBucket") {
		return auditVault{}, nil, xerrors.Wrap(errPrecondition, w.label+" の受けの Bucket "+v.landing+" がありません。資格情報が log-archive のアカウントのものか、env/log-archive がその書き手を渡しているかを確かめてください")
	}

	if err != nil {
		return auditVault{}, nil, err
	}

	if !replicatesToVault(rules, v) {
		return auditVault{}, nil, xerrors.Wrap(errPrecondition, "受けの Bucket "+v.landing+" の複製のルールが、宣言のルール "+strings.Join(v.landingRules, "・")+" とちょうど一致し、どれも Enabled で保管庫へ送る形ではありません。apply の状態を確かめてください")
	}

	return v, ids, nil
}
