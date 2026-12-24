package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// IAM の simulate に渡す Action と context のキー。
const (
	keyCalledVia             = "aws:CalledVia"
	actAttachRolePolicy      = "iam:AttachRolePolicy"
	actDetachRolePolicy      = "iam:DetachRolePolicy"
	actUpdateRole            = "iam:UpdateRole"
	actUpdateRoleDescription = "iam:UpdateRoleDescription"
	actDeleteRole            = "iam:DeleteRole"
	actGetRole               = "iam:GetRole"
	actCreateRole            = "iam:CreateRole"
	actPutRolePolicy         = "iam:PutRolePolicy"
	actUpdateSAMLProvider    = "iam:UpdateSAMLProvider"

	actCreatePolicyVersion     = "iam:CreatePolicyVersion"
	actGetPolicy               = "iam:GetPolicy"
	actGetPolicyVersion        = "iam:GetPolicyVersion"
	actDeletePolicy            = "iam:DeletePolicy"
	actPassRole                = "iam:PassRole"
	actCreateServiceLinkedRole = "iam:CreateServiceLinkedRole"
	actDeleteServiceLinkedRole = "iam:DeleteServiceLinkedRole"
	// actUpdateAccountSignInPolicy は、アカウントのパスワードポリシーの更新。名前に password などの語を含めると、gosec（G101）が
	// 資格情報の直書きとして検出する。
	actUpdateAccountSignInPolicy = "iam:UpdateAccountPasswordPolicy"
	actUpdateAssumeRolePolicy    = "iam:UpdateAssumeRolePolicy"

	actS3CreateBucket              = "s3:CreateBucket"
	actS3DeleteBucket              = "s3:DeleteBucket"
	actS3DeleteObject              = "s3:DeleteObject"
	actS3DeleteObjectVersion       = "s3:DeleteObjectVersion"
	actS3GetBucketPolicy           = "s3:GetBucketPolicy"
	actS3GetObject                 = "s3:GetObject"
	actS3ListBucket                = "s3:ListBucket"
	actS3PutBucketPolicy           = "s3:PutBucketPolicy"
	actS3PutLifecycleConfiguration = "s3:PutLifecycleConfiguration"
	actS3PutObject                 = "s3:PutObject"

	actKMSCreateAlias         = "kms:CreateAlias"
	actKMSCreateKey           = "kms:CreateKey"
	actKMSDecrypt             = "kms:Decrypt"
	actKMSDescribeKey         = "kms:DescribeKey"
	actKMSEnableKeyRotation   = "kms:EnableKeyRotation"
	actKMSListAliases         = "kms:ListAliases"
	actKMSPutKeyPolicy        = "kms:PutKeyPolicy"
	actKMSScheduleKeyDeletion = "kms:ScheduleKeyDeletion"

	actSSOCreateAccountAssignment = "sso:CreateAccountAssignment"
	actSSOCreatePermissionSet     = "sso:CreatePermissionSet"
	actSSODeleteAccountAssignment = "sso:DeleteAccountAssignment"
	actSSOListAccountAssignments  = "sso:ListAccountAssignments"
	actSSOListInstances           = "sso:ListInstances"
	actSSOProvisionPermissionSet  = "sso:ProvisionPermissionSet"
	actSSOTagResource             = "sso:TagResource"
	actSSOUpdatePermissionSet     = "sso:UpdatePermissionSet"

	actOrgsCreateOrganization               = "organizations:CreateOrganization"
	actOrgsDeregisterDelegatedAdministrator = "organizations:DeregisterDelegatedAdministrator"
	actOrgsEnableAWSServiceAccess           = "organizations:EnableAWSServiceAccess"
	actOrgsRegisterDelegatedAdministrator   = "organizations:RegisterDelegatedAdministrator"

	actCEDeleteAnomalyMonitor      = "ce:DeleteAnomalyMonitor"
	actCEDeleteAnomalySubscription = "ce:DeleteAnomalySubscription"
	actCEUpdateAnomalyMonitor      = "ce:UpdateAnomalyMonitor"
	actCEUpdateAnomalySubscription = "ce:UpdateAnomalySubscription"

	actBudgetsModifyBudget                  = "budgets:ModifyBudget"
	actCFNDeleteStackInstances              = "cloudformation:DeleteStackInstances"
	actConfigDescribeConfigurationRecorders = "config:DescribeConfigurationRecorders"
	actMacieListOrganizationAdminAccounts   = "macie2:ListOrganizationAdminAccounts"
	actSNSGetTopicAttributes                = "sns:GetTopicAttributes"
	actSSMGetParameter                      = "ssm:GetParameter"
	actSSMPutParameter                      = "ssm:PutParameter"
	actSTSAssumeRole                        = "sts:AssumeRole"

	keyRequestedRegion = "aws:RequestedRegion"
	keyTagKeys         = "aws:TagKeys"
	// keyResourceTagPrefix と keyRequestTagPrefix は、後ろにタグのキーを続けて条件キーにする。
	keyResourceTagPrefix = "aws:ResourceTag/"
	keyRequestTagPrefix  = "aws:RequestTag/"
)

// サービスプリンシパルと、後ろにリージョン・アカウントを続ける ARN の頭。
const (
	spConfig     = "config.amazonaws.com"
	spGuardDuty  = "guardduty.amazonaws.com"
	spInspector2 = "inspector2.amazonaws.com"
	spMacie      = "macie.amazonaws.com"

	arnPrefixS3  = "arn:aws:s3:::"
	arnPrefixKMS = "arn:aws:kms:"
	arnPrefixIAM = "arn:aws:iam::"
	arnPrefixCFN = "arn:aws:cloudformation:"
)

// role・policy・StackSet の名前の部品と、確認に使う値。
const (
	// suffixBreakGlass は、project に続けて break-glass の role と StackSet の名前にする。
	suffixBreakGlass = "-break-glass"
	// suffixWorkloadRead と suffixWorkloadRead2 は、apply の role の名前に続けて workload の読み取りの policy の名前にする。
	suffixWorkloadRead  = "-workload-read"
	suffixWorkloadRead2 = "-workload-read-2"
	// policyGovernanceRead と policyGovernanceRead3 は、plan の role に付く統制の読み取りの policy の、project を除いた名前。
	policyGovernanceRead  = "governance-read"
	policyGovernanceRead3 = "governance-read-3"
	// ownerOrganizationBaseline は、organization-baseline が所有する資源の所有者のタグの値。
	ownerOrganizationBaseline = "organization-baseline"
	// planObjectPR と planObjectApply は、plan の Bucket の ARN に続けて、PR の plan と apply の plan の object の例にする。
	planObjectPR    = "/pr/1/x"
	planObjectApply = "/apply/1/x"
)

const (
	allowed      = "allowed"
	implicitDeny = "implicitDeny"
	explicitDeny = "explicitDeny"

	// referenceRoot は、make tf-policy の reference の root のうち、出力の Bucket を持つもの。
	referenceRoot = "state-backend"
	// referenceAccount は、reference の plan のアカウント ID。実際の ID に置き換えて評価する。
	referenceAccount = "123456789012"
)

// simRow は、role の policy を resource に対して評価する simulate-principal-policy の1回。actions の判定が
// すべて want であれば ok。bucketPolicy なら、doc を resource の Bucket Policy として含めて評価する。
// docs を持てば、role に付いた policy ではなく docs の文書を simulate-custom-policy で評価する。bucketPolicy と docs を
// 併せ持つ行は評価しない（simCheck が NG にする）。unresolved が空でなければ、aws を呼ばずにそれを理由とする NG にする。
// contextDocs が nil でなければ、simulate-principal-policy が返した足りない context を、その文書の行に関わる文の
// キーに絞る（relevantMissing）。
type simRow struct {
	want         string
	role         string
	resource     string
	context      []string
	actions      []string
	bucketPolicy bool
	doc          string
	docs         []string
	contextDocs  []string
	unresolved   string
	// omitted は、要求に載らないことを表すために、わざと与えない条件キー。評価器が足りないと返しても数えない。
	omitted []string
}

func ctxEntry(name, value, typ string) string {
	return "ContextKeyName=" + name + ",ContextKeyValues=" + value + ",ContextKeyType=" + typ
}

// ctxList は、値の一覧を受ける条件キーの --context-entries の1つ。値は AWS CLI の shorthand の一覧として `,` で区切る。
func ctxList(name, first string, rest ...string) string {
	return ctxEntry(name, strings.Join(append([]string{first}, rest...), ","), "stringList")
}

// ctxSummary は、ctxEntry の形の entry を `<key>=<values>` に縮めたもの。その形でなければ entry をそのまま返す。
func ctxSummary(entry string) string {
	rest, ok := strings.CutPrefix(entry, "ContextKeyName=")
	if !ok {
		return entry
	}

	name, rest, ok := strings.Cut(rest, ",ContextKeyValues=")
	if !ok {
		return entry
	}

	i := strings.LastIndex(rest, ",ContextKeyType=")
	if i < 0 {
		return entry
	}

	return name + "=" + rest[:i]
}

func sim(want, role, resource string, actions ...string) simRow {
	return simRow{want: want, role: role, resource: resource, actions: actions}
}

func simCtx(want, role, resource string, context []string, actions ...string) simRow {
	return simRow{want: want, role: role, resource: resource, context: context, actions: actions}
}

// simOmit は、context を与え、条件キー omitted をわざと与えない行。
func simOmit(want, role, resource string, context, omitted []string, actions ...string) simRow {
	return simRow{want: want, role: role, resource: resource, context: context, omitted: omitted, actions: actions}
}

// desc は、行の説明。context を与える行は、同じ role と resource の行と区別できるように context を `[...]` で添える。
func (r simRow) desc() string {
	subject := r.role + " " + r.resource
	if r.bucketPolicy {
		subject += "（Bucket Policy を含む）"
	}

	if len(r.context) > 0 {
		parts := make([]string, 0, len(r.context)+len(r.omitted))
		for _, c := range r.context {
			parts = append(parts, ctxSummary(c))
		}

		for _, k := range r.omitted {
			parts = append(parts, k+" なし")
		}

		subject += " [" + strings.Join(parts, "; ") + "]"
	}

	return fmt.Sprintf("%s: %d 件が %s", subject, len(r.actions), r.want)
}

func (r simRow) args(n names) []string {
	if len(r.docs) > 0 {
		// --policy-input-list は、文書の文字列を要素とする JSON の配列を1つの引数で受ける（文書1つを裸で渡さない）。
		// 起動の入口（hostAWS）が、この値をファイルに置いて file:// で渡す。
		list, _ := json.Marshal(r.docs)
		args := []string{"iam", "simulate-custom-policy", "--policy-input-list", string(list), flagResourceARNs, r.resource}

		if len(r.context) > 0 {
			args = append(append(args, flagContextEntries), r.context...)
		}

		return append(append(args, flagActionNames), r.actions...)
	}

	role := n.roleARN(r.role)
	args := []string{"iam", "simulate-principal-policy", "--policy-source-arn", role}

	if r.bucketPolicy {
		// Bucket Policy は aws:PrincipalArn で書き手を比べるので、その値を role の ARN にする。
		return append(append(args, "--caller-arn", role, flagResourceARNs, r.resource, "--resource-policy", r.doc,
			"--resource-owner", n.account, flagContextEntries,
			ctxEntry("aws:PrincipalArn", role, "string"), ctxEntry("aws:SecureTransport", "true", "boolean"),
			flagActionNames), r.actions...)
	}

	args = append(args, flagResourceARNs, r.resource)
	if len(r.context) > 0 {
		args = append(append(args, flagContextEntries), r.context...)
	}

	return append(append(args, flagActionNames), r.actions...)
}

// simCheck は、行の評価の結果が、要求した actions と同じ action を同じ数だけ返し（多重集合として一致）、すべて want
// であれば ok とする確認。context を与えた行（context か Bucket Policy を持つ行）は、どの結果にも足りない context が
// 無いことも求める（行がわざと与えないキー omitted は、大文字小文字を問わず数えない）。与えない行は、足りない context を
// NG の理由に添えるだけで、判定には使わない。
func simCheck(r simRow, n names) check {
	var calls [][]string
	if r.unresolved == "" && (!r.bucketPolicy || len(r.docs) == 0) {
		calls = [][]string{r.args(n)}
	}

	return check{desc: r.desc(), calls: calls, eval: func(q *query) (verdict, error) {
		return simEval(q, r, n)
	}}
}

// simEval は、simCheck の判定。unresolved の行と、Bucket Policy と docs を併せ持つ行は aws を呼ばずに NG にする。
func simEval(q *query, r simRow, n names) (verdict, error) {
	if r.unresolved != "" {
		return verdict{reason: r.unresolved}, nil
	}

	if r.bucketPolicy && len(r.docs) > 0 {
		return verdict{reason: "Bucket Policy を含む行は、plan の文書では評価しない"}, nil
	}

	v, reason, err := q.object(r.args(n)...)
	if err != nil || reason != "" {
		return verdict{reason: reason}, err
	}

	results, ok := items(get(v, "EvaluationResults"))
	if !ok {
		return verdict{reason: reasonUnreadable}, nil
	}

	out, ok := collectSimResults(r, results)
	if !ok {
		return verdict{reason: reasonUnreadable}, nil
	}

	return simVerdict(r, out), nil
}

// simOutcome は、評価の結果の一覧を読んだもの。got は返った action、bad は want と違う判定の `<action>=<判定>`、
// missing は数える足りない context のキー。
type simOutcome struct {
	got     []string
	bad     []string
	missing []string
}

// collectSimResults は、行 r の評価の結果の一覧 results を読む。どれかの要素を読めなければ false を返す。
func collectSimResults(r simRow, results []any) (simOutcome, bool) {
	var out simOutcome

	for _, e := range results {
		action, ok1 := at(e, "EvalActionName").(string)
		decision, ok2 := at(e, "EvalDecision").(string)

		m, ok3 := get(e, "MissingContextValues")
		list, isArray := m.([]any)
		keys, ok4 := strs(list)

		if m != nil && !isArray {
			ok4 = false
		}

		if !ok1 || !ok2 || !ok3 || !ok4 {
			return simOutcome{}, false
		}

		// simulate-custom-policy と simulate-principal-policy は、評価した文書のすべての条件キーを足りないものとして
		// 返す。行に関わる文のキーだけを数える。
		switch {
		case len(r.docs) > 0:
			keys = relevantMissing(r.docs, action, r.resource, keys)
		case r.contextDocs != nil:
			keys = relevantMissing(r.contextDocs, action, r.resource, keys)
		}

		keys = slices.DeleteFunc(keys, func(k string) bool {
			return slices.ContainsFunc(r.omitted, func(o string) bool { return strings.EqualFold(o, k) })
		})
		out.got = append(out.got, action)
		out.missing = append(out.missing, keys...)

		if decision != r.want {
			out.bad = append(out.bad, action+"="+decision)
		}
	}

	return out, true
}

// simVerdict は、行 r の評価の結果 out の判定。足りない context（context を与えた行だけ）、返った action の不一致、
// 違う判定の順に NG の理由を決める。
func simVerdict(r simRow, out simOutcome) verdict {
	returned := strings.Join(out.got, " ")
	if returned == "" {
		returned = "なし"
	}

	givesContext := len(r.context) > 0 || r.bucketPolicy
	note := ""

	if !givesContext && len(out.missing) > 0 {
		note = "、足りない context: " + strings.Join(out.missing, " ")
	}

	switch {
	case givesContext && len(out.missing) > 0:
		return verdict{reason: "評価に足りない context: " + strings.Join(out.missing, " ")}
	case !slices.Equal(slices.Sorted(slices.Values(out.got)), slices.Sorted(slices.Values(r.actions))):
		return verdict{reason: fmt.Sprintf("返った action が要求と一致しない（返った件数 %d / %d: %s）", len(out.got), len(r.actions), returned) + note}
	case len(out.bad) > 0:
		return verdict{reason: "違う判定: " + strings.Join(out.bad, " ") + note}
	}

	return verdict{ok: true}
}

// gate は、条件つきの確認が前提とする managed policy の付き方。
type gate int

const (
	gateNone gate = iota
	gateGovernance
	gateDelegatedAdmin
	gateWorkload
	gateIdentityCenter
	gateEc2Report
)

type gateState int

const (
	gateAttached gateState = iota + 1
	gateAbsent
	// gateUnknown は、読めないか、想定しない付き方であること。NG として数える。
	gateUnknown
)

type gateResult struct {
	state gateState
	ng    check
}

// section は、permissions の出力の1区分。gated は gate の policy が付いているときだけ評価する。付いていなければ
// absentNote を出し、付き方を決められなければ、reportGate の区分では gate の NG を、それ以外では unknownNote を出す。
// absentOK の区分は、gate の policy が無い構成も正しいので、plan の文書の評価でも付いていないことを NG にしない。
// absentRows は、gate の policy が付いていないときだけ評価する行で、付いていれば attachedNote を注記として出し、
// 確かめていない区分には数えない。
type section struct {
	heading      string
	lead         []step
	rows         []simRow
	gate         gate
	gated        []simRow
	absentNote   string
	unknownNote  string
	reportGate   bool
	absentOK     bool
	absentRows   []simRow
	attachedNote string
}

// instanceRef は、IAM Identity Center のインスタンスの ARN。reason が空でなければ読めなかった理由。
type instanceRef struct {
	arn    string
	reason string
}

// unreadInstance は、Identity Center の区分を評価しないときに置くインスタンスの ARN。
var unreadInstance = instanceRef{arn: "arn:aws:sso:::instance/ssoins-0000000000000000"}

// identityCenterInstance は、region の IAM Identity Center のインスタンスの ARN。ちょうど1つでなければ、その理由を持つ。
func identityCenterInstance(q *query) (instanceRef, error) {
	v, reason, err := q.object("sso-admin", "list-instances")
	if err != nil {
		return instanceRef{}, err
	}

	if reason != "" {
		return instanceRef{arn: unreadInstance.arn, reason: reason}, nil
	}

	list, ok := items(get(v, "Instances"))
	if !ok {
		return instanceRef{arn: unreadInstance.arn, reason: reasonUnreadable}, nil
	}

	if len(list) != 1 {
		return instanceRef{arn: unreadInstance.arn, reason: fmt.Sprintf("インスタンスが %d 個", len(list))}, nil
	}

	arn, _ := at(list[0], "InstanceArn").(string)
	if !strings.HasPrefix(arn, "arn:aws:sso:::instance/") {
		return instanceRef{arn: unreadInstance.arn, reason: reasonUnreadable}, nil
	}

	return instanceRef{arn: arn}, nil
}

// orgRef は、委任管理者の指定が呼び手の権限で読むアカウントと OU の、実際の組織の ARN。reason が空でなければ
// 読めなかった理由。統制の権限は組織 ID を固定した完全な ARN なので、架空の組織の ARN では評価できない
// （deployment-identity/ADR-0201 決定4）。値はログに出さない。
type orgRef struct {
	account string
	ou      string
	reason  string
}

// unreadOrg は、組織の ARN を読めないときに置く ARN。行は reason で NG になり、評価しない。
var unreadOrg = orgRef{
	account: "arn:aws:organizations::000000000000:account/o-0000000000/000000000000",
	ou:      "arn:aws:organizations::000000000000:ou/o-0000000000/ou-0000-00000000",
}

var (
	orgIDPattern     = regexp.MustCompile(`^o-[a-z0-9]{10,32}$`)
	accountIDPattern = regexp.MustCompile(`^[0-9]{12}$`)
	ouIDPattern      = regexp.MustCompile(`^ou-[0-9a-z]{4,32}-[0-9a-z]{8,32}$`)
)

// organizationRef は、組織 ID と管理アカウント、security のメンバー（名前 <project>-security）とその親の OU を読み、
// その2つの ARN を返します。どれかを読めなければ、その理由を持つ（ID を理由に入れない）。
func organizationRef(q *query, n names) (orgRef, error) {
	unread := func(reason string) (orgRef, error) {
		return orgRef{account: unreadOrg.account, ou: unreadOrg.ou, reason: reason}, nil
	}

	v, reason, err := q.object("organizations", "describe-organization")
	if err != nil {
		return orgRef{}, err
	}

	if reason != "" {
		return unread("組織を読めない: " + reason)
	}

	orgID, _ := at(v, "Organization", "Id").(string)
	mgmt, _ := at(v, "Organization", "MasterAccountId").(string)
	if !orgIDPattern.MatchString(orgID) || !accountIDPattern.MatchString(mgmt) {
		return unread("組織の応答を読めない")
	}

	v, reason, err = q.object("organizations", "list-accounts")
	if err != nil {
		return orgRef{}, err
	}

	if reason != "" {
		return unread("アカウントの一覧を読めない: " + reason)
	}

	list, ok := items(get(v, "Accounts"))
	if !ok {
		return unread("アカウントの一覧の応答を読めない")
	}

	member := accountIDsNamed(list, n.project+"-security")
	if len(member) != 1 {
		return unread(fmt.Sprintf("アカウント %s-security が %d 個", n.project, len(member)))
	}

	security := "アカウント " + n.project + "-security"

	v, reason, err = q.object("organizations", "list-parents", "--child-id", member[0])
	if err != nil {
		return orgRef{}, err
	}

	if reason != "" {
		return unread(security + " の親を読めない: " + reason)
	}

	parents, ok := items(get(v, "Parents"))
	if !ok || len(parents) != 1 {
		return unread(security + " の親の応答を読めない")
	}

	ou, _ := at(parents[0], "Id").(string)
	if !ouIDPattern.MatchString(ou) {
		return unread(security + " の親が OU ではない")
	}

	prefix := "arn:aws:organizations::" + mgmt + ":"

	return orgRef{account: prefix + "account/" + orgID + "/" + member[0], ou: prefix + "ou/" + orgID + "/" + ou}, nil
}

// accountIDsNamed は、list-accounts の Accounts の要素 list のうち、名前が name で ID が12桁のアカウントの ID。
func accountIDsNamed(list []any, name string) []string {
	var ids []string

	for _, a := range list {
		if got, _ := at(a, "Name").(string); got != name {
			continue
		}

		if id, _ := at(a, "Id").(string); accountIDPattern.MatchString(id) {
			ids = append(ids, id)
		}
	}

	return ids
}

// attachedNames は、role に付く managed policy の名前（並べ替えたもの）。読めなければ理由を返す。
func attachedNames(q *query, roleName string) ([]string, string, error) {
	v, reason, err := q.object("iam", "list-attached-role-policies", flagRoleName, roleName)
	if err != nil || reason != "" {
		return nil, reason, err
	}

	got, ok := policyNames(v, "AttachedPolicies")
	if !ok {
		return nil, reasonUnreadable, nil
	}

	return got, "", nil
}

// liveRoleDocuments は、role に付く inline policy と managed policy（既定の版）の文書。読めなければ理由を返す。
// 文書が1つも無ければ、nil ではない空の一覧を返す。
func liveRoleDocuments(q *query, roleName string) ([]string, string, error) {
	inline, reason, err := inlineRoleDocuments(q, roleName)
	if err != nil || reason != "" {
		return nil, reason, err
	}

	managed, reason, err := managedRoleDocuments(q, roleName)
	if err != nil || reason != "" {
		return nil, reason, err
	}

	return append(append([]string{}, inline...), managed...), "", nil
}

// inlineRoleDocuments は、role に付く inline policy の文書。読めなければ理由を返す。
func inlineRoleDocuments(q *query, roleName string) ([]string, string, error) {
	listed, reason, err := q.object("iam", "list-role-policies", flagRoleName, roleName)
	if err != nil || reason != "" {
		return nil, reason, err
	}

	names, ok := items(get(listed, "PolicyNames"))
	inline, ok2 := strs(names)

	if !ok || !ok2 {
		return nil, "list-role-policies の応答を読めない", nil
	}

	var docs []string

	for _, name := range inline {
		v, reason, err := q.object("iam", "get-role-policy", flagRoleName, roleName, "--policy-name", name)
		if err != nil || reason != "" {
			return nil, reason, err
		}

		doc, ok := documentString(at(v, "PolicyDocument"))
		if !ok {
			return nil, "get-role-policy の応答を読めない", nil
		}

		docs = append(docs, doc)
	}

	return docs, "", nil
}

// managedRoleDocuments は、role に付く managed policy の既定の版の文書。読めなければ理由を返す。
func managedRoleDocuments(q *query, roleName string) ([]string, string, error) {
	attached, reason, err := q.object("iam", "list-attached-role-policies", flagRoleName, roleName)
	if err != nil || reason != "" {
		return nil, reason, err
	}

	list, ok := items(get(attached, "AttachedPolicies"))
	if !ok {
		return nil, "list-attached-role-policies の応答を読めない", nil
	}

	var docs []string

	for _, e := range list {
		arn, ok := at(e, "PolicyArn").(string)
		if !ok {
			return nil, "list-attached-role-policies の応答を読めない", nil
		}

		doc, reason, err := defaultVersionDocument(q, arn)
		if err != nil || reason != "" {
			return nil, reason, err
		}

		docs = append(docs, doc)
	}

	return docs, "", nil
}

// defaultVersionDocument は、managed policy arn の既定の版の文書。読めなければ理由を返す。
func defaultVersionDocument(q *query, arn string) (string, string, error) {
	policy, reason, err := q.object("iam", "get-policy", "--policy-arn", arn)
	if err != nil || reason != "" {
		return "", reason, err
	}

	version, ok := at(policy, "Policy", "DefaultVersionId").(string)
	if !ok {
		return "", "get-policy の応答を読めない", nil
	}

	v, reason, err := q.object("iam", "get-policy-version", "--policy-arn", arn, "--version-id", version)
	if err != nil || reason != "" {
		return "", reason, err
	}

	doc, ok := documentString(at(v, "PolicyVersion", "Document"))
	if !ok {
		return "", "get-policy-version の応答を読めない", nil
	}

	return doc, "", nil
}

// documentString は、aws の応答の policy の文書（aws-cli が JSON の object に戻したもの）を文字列にしたもの。
func documentString(v any) (string, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return "", false
	}

	b, err := json.Marshal(m)
	if err != nil {
		return "", false
	}

	return string(b), true
}

// governanceGate は、apply-identity の role に統制の policy・メンバーの role の policy と、委任管理者の policy が付いているか。
// 1回の読み取りから2つを決める。読めなければどちらも unknown で、NG は統制の側だけが持つ。
func governanceGate(q *query, n names) (gateResult, gateResult, error) {
	got, reason, err := attachedNames(q, n.roleName(n.applyIdentity))
	if err != nil {
		return gateResult{}, gateResult{}, err
	}

	if reason != "" {
		unknown := gateResult{state: gateUnknown, ng: fixedCheck(n.applyIdentity+": list-attached-role-policies を読めないので、統制の policy とメンバーの role の policy が付いているかを決められない", verdict{reason: reason})}

		return unknown, gateResult{state: gateUnknown}, nil
	}

	governance, delegated := governanceGateOf(n, got)

	return governance, delegated, nil
}

// governanceGateOf は、apply-identity の role に付く managed policy の名前の一覧 got から、統制の側と委任管理者の側の
// 付き方を決める。
func governanceGateOf(n names, got []string) (gateResult, gateResult) {
	delegated := gateResult{state: gateAbsent}
	if slices.Contains(got, n.roleName(n.applyIdentity+"-governance-2")) {
		delegated = gateResult{state: gateAttached}
	}

	// StackSet の行は members の policy に、ほかの行は統制の policy に依る。片方だけなら、どちらの行も確かめられない。
	governance := slices.Contains(got, n.roleName(n.applyIdentity+"-governance"))
	members := slices.Contains(got, n.roleName(n.applyIdentity+"-members"))

	switch {
	case governance && members:
		return gateResult{state: gateAttached}, delegated
	case !governance && !members:
		return gateResult{state: gateAbsent}, delegated
	default:
		return gateResult{state: gateUnknown, ng: fixedCheck(n.applyIdentity+" に、統制の policy とメンバーの role の policy の片方だけが付いている", verdict{reason: strings.Join(got, "、")})}, delegated
	}
}

// identityCenterGate は、apply-identity の role に IAM Identity Center の書き込みと読み取りの policy（governance-3）が付いているか。
// 読み取りの governance-read-2 は plan の role にだけ付く（deployment-identity/ADR-0201 決定21）。
func identityCenterGate(q *query, n names) (gateResult, error) {
	got, reason, err := attachedNames(q, n.roleName(n.applyIdentity))
	if err != nil {
		return gateResult{}, err
	}

	if reason != "" {
		return gateResult{state: gateUnknown, ng: fixedCheck(n.applyIdentity+": list-attached-role-policies を読めないので、IAM Identity Center の policy が付いているかを決められない", verdict{reason: reason})}, nil
	}

	return identityCenterGateOf(n, got), nil
}

// identityCenterGateOf は、apply-identity の role に付く managed policy の名前の一覧 got から、Identity Center の側の付き方を
// 決める。governance-3 は Identity Center のインスタンスを受けたときだけ在り、governance-read-2 は apply-identity には付かない。
func identityCenterGateOf(n names, got []string) gateResult {
	write := slices.Contains(got, n.roleName(n.applyIdentity+"-governance-3"))
	read := slices.Contains(got, n.roleName("governance-read-2"))

	switch {
	case read:
		return gateResult{state: gateUnknown, ng: fixedCheck(n.applyIdentity+" に、plan の role にだけ付く IAM Identity Center の読み取りの policy が付いている", verdict{reason: strings.Join(got, "、")})}
	case write:
		return gateResult{state: gateAttached}
	default:
		return gateResult{state: gateAbsent}
	}
}

// ec2ReportGate は、apply-identity の role に account status report の policy（governance-4）が付いているか。
func ec2ReportGate(q *query, n names) (gateResult, error) {
	got, reason, err := attachedNames(q, n.roleName(n.applyIdentity))
	if err != nil {
		return gateResult{}, err
	}

	if reason != "" {
		return gateResult{state: gateUnknown, ng: fixedCheck(n.applyIdentity+": list-attached-role-policies を読めないので、account status report の policy が付いているかを決められない", verdict{reason: reason})}, nil
	}

	return ec2ReportGateOf(n, got), nil
}

// ec2ReportGateOf は、apply-identity の role に付く managed policy の名前の一覧 got から、governance-4 の付き方を決める。
func ec2ReportGateOf(n names, got []string) gateResult {
	if slices.Contains(got, n.roleName(n.applyIdentity+"-governance-4")) {
		return gateResult{state: gateAttached}
	}

	return gateResult{state: gateAbsent}
}

func workloadGate(q *query, n names) (gateResult, error) {
	got, reason, err := attachedNames(q, n.roleName(n.apply))
	if err != nil {
		return gateResult{}, err
	}

	if reason != "" {
		return gateResult{state: gateUnknown, ng: fixedCheck(n.apply+": list-attached-role-policies を読めないので、workload の5つの policy が付いているかを決められない", verdict{reason: reason})}, nil
	}

	return workloadGateOf(n, got), nil
}

// workloadGateOf は、apply の role に付く managed policy の名前（並べ替えたもの）got から、workload の側の付き方を決める。
func workloadGateOf(n names, got []string) gateResult {
	want := []string{n.roleName(n.apply + "-workload"), n.roleName(n.apply + "-workload-2"), n.roleName(n.apply + "-workload-3"), n.roleName(n.apply + suffixWorkloadRead), n.roleName(n.apply + suffixWorkloadRead2)}

	switch {
	case slices.Equal(got, want):
		return gateResult{state: gateAttached}
	case len(got) == 0:
		return gateResult{state: gateAbsent}
	default:
		return gateResult{state: gateUnknown, ng: fixedCheck("apply の role に付く managed policy が workload の5つの policy ではない", verdict{reason: strings.Join(got, "、")})}
	}
}

// permissionSections は、permissions の確認の表。sk は state の鍵の ARN で、skReason が空でなければ読めなかった理由。
// ic は IAM Identity Center のインスタンス（Identity Center の区分を評価するときだけ読む）。org は実際の組織の
// アカウントと OU の ARN。
func permissionSections(n names, sk, skReason string, ic instanceRef, org orgRef) []section {
	reads := []string{"s3:GetBucketAcl", "s3:GetBucketCORS", "s3:GetBucketWebsite", "s3:GetAccelerateConfiguration", "s3:GetBucketRequestPayment",
		"s3:GetBucketLogging", "s3:GetLifecycleConfiguration", "s3:GetReplicationConfiguration", "s3:GetBucketObjectLockConfiguration",
		"s3:GetBucketTagging", actS3GetBucketPolicy, "s3:GetBucketVersioning", "s3:GetEncryptionConfiguration",
		"s3:GetBucketPublicAccessBlock", "s3:GetBucketOwnershipControls", "s3:ListTagsForResource"}
	with := func(a ...string) []string { return append(slices.Clone(reads), a...) }
	plus := func(head []string, a ...string) []string { return append(append(head, reads...), a...) }

	plan, apply, ai, ui, unlock := n.plan, n.apply, n.applyIdentity, n.unlockIdentity, n.unlock
	b := arnPrefixS3 + n.bucket
	key := b + "/identity/terraform.tfstate"
	pb := arnPrefixS3 + n.planBucket
	ab := arnPrefixS3 + n.applyBucket
	iam := arnPrefixIAM + n.account
	other := arnPrefixKMS + n.region + ":" + n.account + ":key/00000000-0000-0000-0000-0000000000a0"
	// ARN の条件キーも string で与える。ContextKeyType の enum に arn は無く、simulate-custom-policy は ValidationError で拒む
	// （ArnEquals・ArnLike は string の値で評価される）。
	policyARN := func(arn string) []string { return []string{ctxEntry("iam:PolicyARN", arn, "string")} }
	bypass := []string{ctxEntry("kms:BypassPolicyLockoutSafetyCheck", "true", "boolean")}
	manage := []string{"iam:CreatePolicy", actCreatePolicyVersion, "iam:DeletePolicyVersion", "iam:SetDefaultPolicyVersion", actGetPolicy, actGetPolicyVersion, "iam:ListPolicyVersions"}

	var lead []step
	if skReason != "" {
		lead = []step{checkStep(fixedCheck("state の鍵の ARN（"+n.keyAlias+"）を読めない", verdict{reason: skReason}))}
	}

	gp := n.policyARN(ai + "-governance")
	gp2 := n.policyARN(ai + "-governance-2")
	gp3 := n.policyARN(ai + "-governance-3")
	gp4 := n.policyARN(ai + "-governance-4")
	principals := "arn:aws:ssm:" + n.region + ":" + n.account + ":parameter/" + n.project + "/organization-baseline/identity-center-principals"
	orgAccount, orgOU := org.account, org.ou
	principal := func(svc string) []string { return []string{ctxEntry("organizations:ServicePrincipal", svc, "string")} }
	ctslr := iam + ":role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail"
	ctslrByName := iam + ":role/AWSServiceRoleForCloudTrail"
	inslr := iam + ":role/aws-service-role/inspector2.amazonaws.com/AWSServiceRoleForAmazonInspector2"
	inAgentlessSlr := iam + ":role/aws-service-role/agentless.inspector2.amazonaws.com/AWSServiceRoleForAmazonInspector2Agentless"
	inAmiSlr := iam + ":role/aws-service-role/ami.inspector2.amazonaws.com/AWSServiceRoleForAmazonInspector2Ami"
	// 管理アカウントの GuardDuty の SLR（organization-baseline/ADR-0101 決定14）。名前で引く GetRole は、role が見えないと
	// path を持たない ARN で評価される。
	gdslr := iam + ":role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty"
	gdslrByName := iam + ":role/AWSServiceRoleForAmazonGuardDuty"
	// どの role にも与えない、GuardDuty の SLR の更新・tag・削除（deployment-identity/ADR-0201 決定3）。
	gdslrWrites := []string{actUpdateRole, actUpdateRoleDescription, "iam:TagRole", "iam:UntagRole", actDeleteServiceLinkedRole, "iam:GetServiceLinkedRoleDeletionStatus"}
	delegatedRegional := []string{"guardduty:EnableOrganizationAdminAccount", "guardduty:DisableOrganizationAdminAccount", "inspector2:EnableDelegatedAdminAccount", "inspector2:DisableDelegatedAdminAccount", "macie2:EnableOrganizationAdminAccount", "macie2:DisableOrganizationAdminAccount"}
	delegatedLists := []string{"guardduty:ListOrganizationAdminAccounts", "inspector2:ListDelegatedAdminAccounts", actMacieListOrganizationAdminAccounts}
	// 委任管理者の指定の読み取りは、plan と apply-identity の role が共有する governance-read-3 に置く（deployment-identity/ADR-0201 決定7・21）。
	gr3 := n.policyARN(policyGovernanceRead3)
	hub := func(r string) string { return "arn:aws:securityhub:" + r + ":" + n.account + ":hub/default" }
	mp := n.policyARN(ai + "-manage")
	mbp := n.policyARN(ai + "-members")
	// 管理アカウントの OrganizationAccountAccessRole の ARN。引き受けの Resource がアカウントの wildcard へ広がったことを見つける。
	// 立ち上げの中のメンバーの引き受けは、アカウントを入力に持たないので確かめない（Policy Test の PLAN-ASSUME-* が見る）。
	oaar := iam + ":role/OrganizationAccountAccessRole"
	bg := iam + ":role/break-glass/" + n.project + suffixBreakGlass
	admin := "arn:aws:iam::aws:policy/AdministratorAccess"
	slr := iam + ":role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
	serviceName := func(svc string) []string { return []string{ctxEntry("iam:AWSServiceName", svc, "string")} }
	ss, _, _, _ := stackSetARNs(n, n.project+suffixBreakGlass)

	// IAM Identity Center（deployment-identity/ADR-0201 決定3・4・5・7・21）。permission set と管理アカウントの role の名前の
	// 末尾の ID は作るまで決まらないので、ダミーにする。
	gr2 := n.policyARN("governance-read-2")
	var icLead []step
	if ic.reason != "" {
		icLead = []step{checkStep(fixedCheck("IAM Identity Center のインスタンスの ARN を読めない", verdict{reason: ic.reason}))}
	}
	instanceID := ic.arn[strings.LastIndex(ic.arn, "/")+1:]
	permSet := "arn:aws:sso:::permissionSet/" + instanceID + "/ps-0123456789abcdef"
	ssoAccount := "arn:aws:sso:::account/" + n.account
	icPath := iam + ":role/aws-reserved/sso.amazonaws.com/"
	if n.region != "us-east-1" {
		icPath += n.region + "/"
	}
	icRole := icPath + "AWSReservedSSO_" + n.project + "-read-only_0123456789abcdef"
	icOtherRole := icPath + "AWSReservedSSO_other-read-only_0123456789abcdef"
	saml := iam + ":saml-provider/AWSSSO_0123456789abcdef_DO_NOT_DELETE"
	psReads := []string{"sso:DescribePermissionSet", "sso:GetInlinePolicyForPermissionSet", "sso:ListManagedPoliciesInPermissionSet", "sso:ListTagsForResource"}
	// permission set の側は所有の tag で限る（deployment-identity/ADR-0201 決定3）。所有の tag を持つ permission set と、持たないか別の値の
	// permission set を、資源の tag の context で区別する。
	ownerKey := n.project + ":permission-set-owner"
	owned := []string{ctxEntry(keyResourceTagPrefix+ownerKey, ownerOrganizationBaseline, "string")}
	otherOwner := []string{ctxEntry(keyResourceTagPrefix+ownerKey, "other", "string")}
	createTags := []string{ctxEntry(keyRequestTagPrefix+ownerKey, ownerOrganizationBaseline, "string"), ctxList(keyTagKeys, ownerKey)}
	createExtraKey := []string{ctxEntry(keyRequestTagPrefix+ownerKey, ownerOrganizationBaseline, "string"), ctxList(keyTagKeys, ownerKey, "extra")}
	createOtherValue := []string{ctxEntry(keyRequestTagPrefix+ownerKey, "other", "string"), ctxList(keyTagKeys, ownerKey)}
	tagOwned := append(append([]string{}, createTags...), owned...)
	// 別の所有の permission set へ所有の tag を付けて取り込む要求。tag の無い permission set は、資源の tag の context を欠く要求に
	// なり評価器が欠けた context として返すので、別の値の資源の tag で表す。
	tagOtherOwner := append(append([]string{}, createTags...), otherOwner...)
	otherInstance := "arn:aws:sso:::instance/ssoins-fedcba9876543210"
	// 管理アカウントへの割当で Identity Center が呼び手の権限で行う IAM の要求（forward access sessions）と、ほかのサービスだけを
	// 経た要求。context の無い行は、CI の role が IAM を直に呼ぶ要求を表す。
	viaSSO := []string{ctxList(keyCalledVia, "sso.amazonaws.com")}
	viaCFN := []string{ctxList(keyCalledVia, "cloudformation.amazonaws.com"), ctxEntry("aws:ViaAWSService", "true", "boolean")}
	withPolicy := func(ctx []string, arn string) []string { return append(append([]string{}, ctx...), policyARN(arn)...) }
	icRoleWrites := []string{actCreateRole, actDeleteRole, "iam:DeleteRolePolicy", actGetRole, "iam:ListAttachedRolePolicies",
		"iam:ListRolePolicies", actPutRolePolicy, actUpdateRole, actUpdateRoleDescription}
	samlWrites := []string{"iam:CreateSAMLProvider", "iam:GetSAMLProvider", actUpdateSAMLProvider}
	psWrites := []string{actSSOUpdatePermissionSet, "sso:AttachManagedPolicyToPermissionSet", "sso:DetachManagedPolicyFromPermissionSet",
		"sso:PutInlinePolicyToPermissionSet", "sso:DeleteInlinePolicyFromPermissionSet"}
	icGated := []simRow{
		simCtx(allowed, plan, permSet, owned, psReads...),
		sim(implicitDeny, plan, permSet, psReads...),
		sim(allowed, plan, ssoAccount, actSSOListAccountAssignments),
		simCtx(implicitDeny, plan, permSet, createTags, actSSOCreatePermissionSet),
		simCtx(implicitDeny, plan, permSet, owned, "sso:PutInlinePolicyToPermissionSet"),
		sim(implicitDeny, plan, ssoAccount, actSSOCreateAccountAssignment),
		sim(implicitDeny, plan, principals, actSSMPutParameter),
		simCtx(allowed, ai, permSet, owned, psReads...),
		sim(implicitDeny, ai, permSet, psReads...),
		simCtx(implicitDeny, ai, permSet, otherOwner, psReads...),
		sim(allowed, ai, ssoAccount, actSSOListAccountAssignments),
		sim(implicitDeny, ai, principals, actSSMPutParameter),
		simCtx(allowed, ai, permSet, createTags, actSSOCreatePermissionSet),
		sim(implicitDeny, ai, permSet, actSSOCreatePermissionSet, actSSOCreateAccountAssignment, actSSODeleteAccountAssignment, actSSOProvisionPermissionSet, actSSOTagResource, "sso:UntagResource"),
		simCtx(implicitDeny, ai, permSet, createExtraKey, actSSOCreatePermissionSet),
		simCtx(implicitDeny, ai, permSet, createOtherValue, actSSOCreatePermissionSet),
		simCtx(allowed, ai, permSet, tagOwned, actSSOTagResource),
		simCtx(implicitDeny, ai, permSet, tagOtherOwner, actSSOTagResource),
		simCtx(allowed, ai, ic.arn, createTags, actSSOTagResource),
		sim(implicitDeny, ai, ic.arn, actSSOTagResource),
		simCtx(implicitDeny, ai, ic.arn, createExtraKey, actSSOTagResource),
		sim(allowed, ai, ic.arn, actSSOCreatePermissionSet, actSSOUpdatePermissionSet, actSSOCreateAccountAssignment, actSSOProvisionPermissionSet),
		sim(implicitDeny, ai, otherInstance, actSSOCreatePermissionSet, actSSOUpdatePermissionSet, actSSOCreateAccountAssignment),
		simCtx(allowed, ai, permSet, owned, psWrites...),
		sim(implicitDeny, ai, permSet, psWrites...),
		simCtx(implicitDeny, ai, permSet, owned, "sso:DeletePermissionSet", "sso:UntagResource"),
		simCtx(allowed, ai, permSet, owned, actSSOCreateAccountAssignment, actSSODeleteAccountAssignment, actSSOProvisionPermissionSet),
		sim(allowed, ai, ssoAccount, actSSOCreateAccountAssignment, actSSODeleteAccountAssignment, actSSOProvisionPermissionSet),
		sim(implicitDeny, ai, "arn:aws:sso:::account/000000000000", actSSOCreateAccountAssignment),
		sim(allowed, ai, ic.arn, "sso:DescribeAccountAssignmentCreationStatus", "sso:DescribeAccountAssignmentDeletionStatus", "sso:DescribePermissionSetProvisioningStatus"),
		sim(allowed, ai, "*", "sso:PutPermissionsPolicy", "iam:ListRoles", "iam:ListPolicies"),
		simCtx(allowed, ai, icRole, viaSSO, icRoleWrites...),
		sim(implicitDeny, ai, icRole, icRoleWrites...),
		simCtx(implicitDeny, ai, icRole, viaCFN, actCreateRole, actPutRolePolicy),
		simCtx(allowed, ai, icRole, withPolicy(viaSSO, admin), actAttachRolePolicy, actDetachRolePolicy),
		simCtx(allowed, ai, icRole, withPolicy(viaSSO, "arn:aws:iam::aws:policy/ReadOnlyAccess"), actAttachRolePolicy),
		simCtx(implicitDeny, ai, icRole, withPolicy(viaSSO, "arn:aws:iam::aws:policy/IAMFullAccess"), actAttachRolePolicy),
		simCtx(implicitDeny, ai, icRole, withPolicy(viaCFN, admin), actAttachRolePolicy, actDetachRolePolicy),
		// 許した policy の直の付け外し。aws:CalledVia を欠く要求でも拒まれることを見る（ForAllValues に緩むと通る）。
		simOmit(implicitDeny, ai, icRole, policyARN(admin), []string{keyCalledVia}, actAttachRolePolicy, actDetachRolePolicy),
		simCtx(implicitDeny, ai, icOtherRole, viaSSO, actCreateRole, actPutRolePolicy),
		simCtx(allowed, ai, saml, viaSSO, samlWrites...),
		sim(implicitDeny, ai, saml, samlWrites...),
		simCtx(implicitDeny, ai, saml, viaCFN, "iam:CreateSAMLProvider", actUpdateSAMLProvider),
		simCtx(implicitDeny, ai, saml, viaSSO, "iam:DeleteSAMLProvider"),
	}
	for i := range icGated {
		if ic.reason != "" && strings.Contains(icGated[i].resource, instanceID) {
			icGated[i].unresolved = "IAM Identity Center のインスタンスの ARN を読めない"
		}
	}

	wp := n.policyARN(apply + "-workload")
	wrp := n.policyARN(apply + suffixWorkloadRead)
	w2p := n.policyARN(apply + "-workload-2")
	wr2p := n.policyARN(apply + suffixWorkloadRead2)
	w3p := n.policyARN(apply + "-workload-3")
	contact := "arn:aws:ssm:" + n.region + ":" + n.account + ":parameter/" + n.project + "/account-baseline/security-contact"
	bp := n.policyARN("boundary-ops-notification")
	topic := "arn:aws:sns:" + n.region + ":" + n.account + ":" + n.prefix + "-ops-notification"
	rec := "arn:aws:config:" + n.region + ":" + n.account + ":configuration-recorder/" + n.prefix + "/abc"
	an := "arn:aws:access-analyzer:" + n.region + ":" + n.account + ":analyzer/" + n.prefix + "-external"
	cslr := iam + ":role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig"
	// リージョンごとの構成物は repository-wide/ADR-0209 の集合に限る。集合の外は opt-in の af-south-1 で見る。
	optIn := "af-south-1"
	recOut := "arn:aws:config:" + optIn + ":" + n.account + ":configuration-recorder/" + n.prefix + "/abc"
	inCtx := []string{ctxEntry(keyRequestedRegion, n.region, "string")}
	outCtx := []string{ctxEntry(keyRequestedRegion, optIn, "string")}
	ec2Ctx := func(r string) []string {
		return []string{ctxEntry("ec2:Region", r, "string"), ctxEntry(keyRequestedRegion, r, "string")}
	}

	wk := arnPrefixKMS + n.region + ":" + n.account + ":key/00000000-0000-0000-0000-0000000000a1"
	keyCtx := func(spec, usage string) []string {
		return []string{
			ctxEntry("kms:KeySpec", spec, "string"), ctxEntry("kms:KeyUsage", usage, "string"),
			ctxEntry("kms:KeyOrigin", "AWS_KMS", "string"), ctxEntry("kms:MultiRegion", "false", "boolean"),
		}
	}
	// 鍵の作成と Key Policy の書き込みの要求には lockout の安全チェックの迂回の値も載る（Provider は偽でも送る。真は bypass）。
	// context を与える行でそれを欠くと、simulate-custom-policy はその Deny の文の条件キーを足りないと返し、行は NG になる。
	bypassOffCtx := func(spec, usage string) []string {
		return append(keyCtx(spec, usage), ctxEntry("kms:BypassPolicyLockoutSafetyCheck", "false", "boolean"))
	}
	or := iam + ":role/" + n.prefix + "-ops-heartbeat"
	rb := arnPrefixS3 + n.project + "-ec2-report-" + n.account + "-" + n.region + "-an"
	rr := iam + ":role/ec2-report/" + n.project + "-ec2-report"
	// report の鍵は作るまで ID が決まらない。workload の鍵と同じダミーで、鍵の性質の条件だけを見る。
	rk := wk
	ra := arnPrefixKMS + n.region + ":" + n.account + ":alias/" + n.project + "-ec2-report"
	boundary := []string{ctxEntry("iam:PermissionsBoundary", bp, "string")}
	passed := func(svc string) []string { return []string{ctxEntry("iam:PassedToService", svc, "string")} }

	// 予算は finops の公開名だけを許す（deployment-identity/ADR-0201 決定13）。ほかの名前の予算は拒まれる。
	budget := "arn:aws:budgets::" + n.account + ":budget/" + n.prefix + "-monthly-cost"
	otherBudget := "arn:aws:budgets::" + n.account + ":budget/" + n.prefix + "-x"
	monitor := "arn:aws:ce::" + n.account + ":anomalymonitor/x"
	subscription := "arn:aws:ce::" + n.account + ":anomalysubscription/x"
	bootstrapTag := []string{ctxEntry(keyResourceTagPrefix+n.project+":bootstrap", "true", "string")}

	lock := key + ".tflock"
	wkey := b + "/workload/terraform.tfstate"
	wlock := wkey + ".tflock"
	prefix := func(p string) []string { return []string{ctxEntry("s3:prefix", p, "string")} }

	sections := []section{
		{heading: "# S3 と IAM", rows: []simRow{
			sim(allowed, plan, b, reads...),
			sim(allowed, ai, b, with(actS3PutBucketPolicy, actS3PutLifecycleConfiguration)...),
			sim(allowed, ai, key, actS3PutObject),
			sim(allowed, ai, n.roleARN(plan), actPutRolePolicy, actUpdateAssumeRolePolicy),
			sim(allowed, plan, pb, reads...),
			sim(allowed, plan, pb+planObjectPR, actS3PutObject),
			sim(allowed, ai, pb, with(actS3PutLifecycleConfiguration)...),
			sim(allowed, ai, pb+planObjectApply, actS3PutObject),
			sim(allowed, plan, ab, plus([]string{actS3ListBucket})...),
			sim(allowed, ai, ab, plus([]string{actS3CreateBucket, actS3ListBucket}, actS3PutBucketPolicy, actS3PutLifecycleConfiguration)...),
			sim(implicitDeny, ai, ab, actS3DeleteBucket),
			sim(implicitDeny, plan, ab, actS3CreateBucket, actS3PutBucketPolicy),
			sim(allowed, apply, b, actS3ListBucket, "s3:GetEncryptionConfiguration"),
			sim(implicitDeny, plan, key, actS3PutObject),
			sim(implicitDeny, plan, n.roleARN(plan), actPutRolePolicy),
			// CI の plan の job が plan の文書を評価する（plan-permissions）。
			sim(allowed, plan, "*", "iam:SimulateCustomPolicy"),
			sim(implicitDeny, plan, pb+planObjectPR, actS3DeleteObject, actS3DeleteObjectVersion),
			sim(implicitDeny, plan, pb+"/x", actS3PutObject),
			sim(implicitDeny, ai, pb+planObjectPR, actS3PutObject, actS3DeleteObject),
			sim(implicitDeny, ai, pb+planObjectApply, actS3DeleteObject, actS3DeleteObjectVersion),
			sim(explicitDeny, apply, n.roleARN(ai), actPutRolePolicy, actUpdateAssumeRolePolicy, actSTSAssumeRole),
			sim(explicitDeny, apply, b, actS3PutBucketPolicy, "s3:DeleteBucketPolicy", actS3PutLifecycleConfiguration, "s3:PutBucketTagging", "s3:TagResource"),
			sim(explicitDeny, apply, key, actS3PutObject, actS3DeleteObject),
			sim(explicitDeny, apply, pb, actS3PutBucketPolicy, actS3PutLifecycleConfiguration, actS3GetBucketPolicy),
			sim(explicitDeny, apply, pb+planObjectPR, actS3PutObject, actS3DeleteObjectVersion),
			sim(allowed, apply, ab+"/apply/x", actS3PutObject),
			sim(implicitDeny, apply, ab+"/x", actS3PutObject),
			sim(explicitDeny, apply, ab+"/x", actS3GetObject, actS3DeleteObject, actS3DeleteObjectVersion, "s3:PutObjectAcl"),
			sim(explicitDeny, apply, ab, actS3ListBucket, actS3GetBucketPolicy, actS3PutBucketPolicy, actS3PutLifecycleConfiguration, actS3DeleteBucket),
		}},
		{heading: "# state の鍵", lead: lead, rows: []simRow{
			sim(allowed, ai, sk, actKMSDescribeKey, "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags", actKMSEnableKeyRotation, actKMSPutKeyPolicy),
			sim(allowed, ai, "*", actKMSListAliases),
			sim(allowed, plan, sk, actKMSDescribeKey, "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"),
			sim(allowed, plan, "*", actKMSListAliases),
			sim(allowed, apply, "*", actKMSListAliases),
			sim(implicitDeny, ai, "*", actKMSCreateKey),
			sim(implicitDeny, ai, arnPrefixKMS+n.region+":"+n.account+":alias/"+n.prefix+"-x", actKMSCreateAlias),
			sim(implicitDeny, ai, sk, actKMSCreateAlias, actKMSScheduleKeyDeletion, "kms:DisableKey", "kms:DisableKeyRotation", "kms:EnableKey", "kms:UpdateKeyDescription", "kms:TagResource", actKMSDecrypt),
			sim(implicitDeny, ai, other, actKMSDescribeKey, actKMSPutKeyPolicy),
			// 鍵の性質の条件を満たすほかの鍵でも、読み取り・alias・rotation・Key Policy の設定を許さない（鍵の性質の条件で
			// 限った Allow が残っていれば、条件を与えない行では見分けられない）。
			sim(implicitDeny, plan, sk, actKMSPutKeyPolicy, actKMSDecrypt, "kms:GenerateDataKey"),
			sim(implicitDeny, plan, other, actKMSDescribeKey),
			sim(implicitDeny, apply, sk, actKMSDecrypt, "kms:GenerateDataKey"),
			sim(explicitDeny, apply, sk, keyAdministrationActions...),
			simCtx(explicitDeny, ai, "*", bypass, actKMSCreateKey, actKMSPutKeyPolicy),
		}},
		{
			heading: "# 統制の構成物と " + ai + " の policy（deployment-identity/ADR-0201 決定3・5・7・22）",
			rows: []simRow{
				sim(allowed, ai, gp, manage...),
				sim(implicitDeny, ai, iam+":policy/other", "iam:CreatePolicy", actCreatePolicyVersion, actGetPolicy),
				simCtx(allowed, ai, n.roleARN(ai), policyARN(gp), actAttachRolePolicy),
				simCtx(implicitDeny, ai, n.roleARN(ai), policyARN(admin), actAttachRolePolicy),
				sim(allowed, ai, mp, manage...),
				simCtx(allowed, ai, n.roleARN(ai), policyARN(mp), actAttachRolePolicy),
				simCtx(implicitDeny, ai, n.roleARN(apply), policyARN(mp), actAttachRolePolicy),
				sim(allowed, plan, mp, actGetPolicy, actGetPolicyVersion),
				sim(explicitDeny, apply, mp, actCreatePolicyVersion),
				sim(allowed, ai, mbp, manage...),
				simCtx(allowed, ai, n.roleARN(ai), policyARN(mbp), actAttachRolePolicy),
				sim(allowed, plan, mbp, actGetPolicy, actGetPolicyVersion),
				sim(explicitDeny, apply, mbp, actCreatePolicyVersion),
				// plan の role は立ち上げの読み取りの role だけを引き受ける。apply の role は引き受けない（deployment-identity/ADR-0201 決定22）。
				sim(implicitDeny, plan, oaar, actSTSAssumeRole),
				sim(implicitDeny, apply, oaar, actSTSAssumeRole),
				sim(allowed, plan, "*", "organizations:DescribeOrganization", "organizations:ListRoots", "organizations:ListAccounts", "iam:ListOrganizationsFeatures", "iam:GetAccountPasswordPolicy", actSSOListInstances),
				sim(allowed, ai, "*", actSSOListInstances),
				sim(allowed, plan, gp, actGetPolicy, actGetPolicyVersion),
				sim(implicitDeny, plan, "*", actOrgsCreateOrganization, actUpdateAccountSignInPolicy),
				sim(explicitDeny, apply, "*", actOrgsCreateOrganization, "organizations:AttachPolicy", "organizations:LeaveOrganization", "account:CloseAccount",
					"iam:EnableOrganizationsRootSessions", actUpdateAccountSignInPolicy, actSSOCreatePermissionSet, "sso:AttachManagedPolicyToPermissionSet",
					actSSODeleteAccountAssignment, "sso:PutPermissionsPolicy", "sts:AssumeRoot"),
				sim(implicitDeny, apply, "*", "sso:DescribePermissionSet", "sso:GetPermissionSet", actSSOListAccountAssignments, actSSOListInstances),
				simCtx(allowed, ai, n.roleARN(ai), policyARN(gp3), actAttachRolePolicy),
				// account status report の policy（deployment-identity/ADR-0201 決定7）。
				sim(allowed, ai, gp4, manage...),
				simCtx(allowed, ai, n.roleARN(ai), policyARN(gp4), actAttachRolePolicy),
				simCtx(implicitDeny, ai, n.roleARN(plan), policyARN(gp4), actAttachRolePolicy),
				sim(explicitDeny, apply, gp4, actCreatePolicyVersion),
				sim(explicitDeny, apply, bg, actUpdateAssumeRolePolicy, actAttachRolePolicy),
				// EC2 の account status report の Bucket と role（deployment-identity/ADR-0201 決定5）。
				sim(explicitDeny, apply, rb, actS3PutBucketPolicy),
				sim(explicitDeny, apply, rr, actUpdateAssumeRolePolicy),
				sim(allowed, plan, principals, actSSMGetParameter),
				sim(allowed, ai, principals, actSSMGetParameter),
				sim(explicitDeny, apply, principals, actSSMPutParameter, "ssm:DeleteParameter"),
				sim(explicitDeny, apply, gp, actCreatePolicyVersion),
				sim(explicitDeny, apply, ss, "cloudformation:CreateStackInstances", "cloudformation:UpdateStackInstances", actCFNDeleteStackInstances),
			},
			gate: gateGovernance,
			gated: append([]simRow{
				sim(allowed, ai, "*", actOrgsCreateOrganization, "organizations:DescribeOrganization", actUpdateAccountSignInPolicy),
				simCtx(allowed, ai, bg, policyARN(admin), actAttachRolePolicy),
				sim(implicitDeny, ai, "*", "organizations:DeleteOrganization"),
				sim(implicitDeny, ai, bg, actDeleteRole),
				// EC2 の account status report の Bucket・鍵・role の作成と設定（deployment-identity/ADR-0201 決定3・4）。削除は与えない。
				sim(allowed, ai, rb, actS3CreateBucket, actS3PutBucketPolicy, actS3PutLifecycleConfiguration),
				sim(implicitDeny, ai, rb, actS3DeleteBucket),
				sim(allowed, ai, rr, actCreateRole, actPutRolePolicy),
				sim(implicitDeny, ai, rr, actDeleteRole),
				simCtx(allowed, ai, rk, bypassOffCtx("SYMMETRIC_DEFAULT", "ENCRYPT_DECRYPT"), actKMSPutKeyPolicy),
				simCtx(allowed, ai, rk, keyCtx("SYMMETRIC_DEFAULT", "ENCRYPT_DECRYPT"), actKMSEnableKeyRotation, actKMSCreateAlias),
				sim(implicitDeny, ai, rk, actKMSScheduleKeyDeletion),
				sim(allowed, ai, ra, actKMSCreateAlias),
			}, stackInstanceRows(n, otherRegion(n))...),
			absentNote: "  統制の policy とメンバーの role の policy がまだ付いていないので、作成と設定の権限は確かめない（2つの policy を作って付ける apply の後にもう一度走らせる）",
			reportGate: true,
		},
		{
			heading: "# 委任管理者の指定（deployment-identity/ADR-0201 決定7・21、repository-wide/ADR-0209 決定4）",
			rows: []simRow{
				sim(allowed, ai, gp2, manage...),
				simCtx(allowed, ai, n.roleARN(ai), policyARN(gp2), actAttachRolePolicy),
				sim(allowed, ai, gr3, manage...),
				simCtx(allowed, ai, n.roleARN(ai), policyARN(gr3), actAttachRolePolicy),
				simCtx(allowed, ai, n.roleARN(plan), policyARN(gr3), actAttachRolePolicy),
				sim(allowed, plan, "*", "organizations:ListDelegatedAdministrators"),
				// GuardDuty・Inspector・Security Hub・Macie の指定が呼び手の権限で読むアカウントと OU。inline policy の読み取りが覆う。
				sim(allowed, ai, orgAccount, "organizations:DescribeAccount"),
				sim(allowed, ai, orgOU, "organizations:DescribeOrganizationalUnit"),
				simCtx(allowed, plan, "*", inCtx, delegatedLists...),
				simCtx(explicitDeny, plan, "*", outCtx, delegatedLists...),
				simCtx(allowed, plan, hub(n.region), inCtx, "securityhub:ListOrganizationAdminAccounts"),
				simCtx(explicitDeny, plan, hub(optIn), outCtx, "securityhub:ListOrganizationAdminAccounts"),
				simCtx(allowed, ai, "*", inCtx, actMacieListOrganizationAdminAccounts),
				simCtx(explicitDeny, ai, "*", outCtx, actMacieListOrganizationAdminAccounts),
				simCtx(implicitDeny, plan, "*", inCtx, "guardduty:EnableOrganizationAdminAccount", "inspector2:EnableDelegatedAdminAccount", "macie2:EnableOrganizationAdminAccount"),
				sim(explicitDeny, apply, orgAccount, actOrgsRegisterDelegatedAdministrator, actOrgsDeregisterDelegatedAdministrator),
				sim(explicitDeny, apply, gp2, actCreatePolicyVersion),
				sim(explicitDeny, apply, gr3, actCreatePolicyVersion),
				sim(allowed, plan, gdslr, actGetRole),
				sim(allowed, ai, gdslr, actGetRole),
				simCtx(implicitDeny, plan, gdslr, serviceName(spGuardDuty), actCreateServiceLinkedRole),
				sim(allowed, plan, gdslrByName, actGetRole),
				sim(allowed, ai, gdslrByName, actGetRole),
				simCtx(implicitDeny, apply, gdslr, serviceName(spGuardDuty), actCreateServiceLinkedRole),
				sim(implicitDeny, ai, gdslr, gdslrWrites...),
				sim(implicitDeny, plan, gdslr, gdslrWrites...),
				sim(implicitDeny, apply, gdslr, gdslrWrites...),
			},
			gate: gateDelegatedAdmin,
			gated: []simRow{
				simCtx(allowed, ai, orgAccount, principal(spGuardDuty), actOrgsRegisterDelegatedAdministrator, actOrgsDeregisterDelegatedAdministrator),
				simCtx(allowed, ai, orgAccount, principal(spConfig), actOrgsRegisterDelegatedAdministrator),
				simCtx(implicitDeny, ai, orgAccount, principal("sso.amazonaws.com"), actOrgsRegisterDelegatedAdministrator),
				simCtx(allowed, ai, "*", principal(spInspector2), actOrgsEnableAWSServiceAccess),
				simCtx(implicitDeny, ai, "*", principal(spConfig), actOrgsEnableAWSServiceAccess, "organizations:DisableAWSServiceAccess"),
				simCtx(allowed, ai, "*", inCtx, delegatedRegional...),
				simCtx(explicitDeny, ai, "*", outCtx, delegatedRegional...),
				simCtx(allowed, ai, hub(n.region), inCtx, "securityhub:EnableOrganizationAdminAccount", "securityhub:DisableOrganizationAdminAccount"),
				simCtx(explicitDeny, ai, hub(optIn), outCtx, "securityhub:EnableOrganizationAdminAccount"),
				simCtx(allowed, ai, "*", principal("securityhub.amazonaws.com"), actOrgsEnableAWSServiceAccess),
				simCtx(allowed, ai, "*", principal(spMacie), actOrgsEnableAWSServiceAccess),
				simCtx(allowed, ai, orgAccount, principal(spMacie), actOrgsRegisterDelegatedAdministrator),
				simCtx(implicitDeny, ai, orgAccount, principal(spMacie), actOrgsDeregisterDelegatedAdministrator),
				sim(allowed, ai, "*", "cloudtrail:RegisterOrganizationDelegatedAdmin", "cloudtrail:DeregisterOrganizationDelegatedAdmin"),
				simCtx(allowed, ai, ctslr, serviceName("cloudtrail.amazonaws.com"), actCreateServiceLinkedRole),
				simCtx(implicitDeny, ai, ctslr, serviceName(spGuardDuty), actCreateServiceLinkedRole),
				sim(allowed, ai, ctslrByName, actGetRole),
				simCtx(allowed, ai, inslr, serviceName(spInspector2), actCreateServiceLinkedRole),
				simCtx(implicitDeny, ai, inslr, serviceName(spGuardDuty), actCreateServiceLinkedRole),
				simCtx(allowed, ai, inAgentlessSlr, serviceName("agentless.inspector2.amazonaws.com"), actCreateServiceLinkedRole),
				simCtx(allowed, ai, inAmiSlr, serviceName("ami.inspector2.amazonaws.com"), actCreateServiceLinkedRole),
				simCtx(allowed, ai, gdslr, serviceName(spGuardDuty), actCreateServiceLinkedRole),
				simCtx(implicitDeny, ai, gdslr, serviceName(spInspector2), actCreateServiceLinkedRole),
				sim(implicitDeny, ai, gdslr, actCreateServiceLinkedRole),
			},
			absentNote:  "  委任管理者の policy がまだ付いていないので、指定と解除の権限は確かめない（委任管理者の policy を作って付ける apply の後にもう一度走らせる）",
			unknownNote: "  apply-identity の role の managed policy を確かめられないので（上の NG）、委任管理者の指定と解除の権限は確かめない",
		},
		{
			heading: "# IAM Identity Center の permission set と割当（deployment-identity/ADR-0201 決定3・4・5・7・21）",
			lead:    icLead,
			rows: []simRow{
				sim(allowed, ai, gp3, manage...),
				sim(allowed, ai, gr2, manage...),
				simCtx(allowed, ai, n.roleARN(ai), policyARN(gr2), actAttachRolePolicy),
				simCtx(allowed, ai, n.roleARN(plan), policyARN(gr2), actAttachRolePolicy),
				simCtx(implicitDeny, ai, n.roleARN(plan), policyARN(gp3), actAttachRolePolicy),
				sim(explicitDeny, apply, gp3, actCreatePolicyVersion),
				sim(explicitDeny, apply, gr2, actCreatePolicyVersion),
				sim(explicitDeny, apply, icRole, actCreateRole, actPutRolePolicy, actAttachRolePolicy, actDeleteRole),
				sim(explicitDeny, apply, saml, actUpdateSAMLProvider, "iam:DeleteSAMLProvider"),
			},
			gate:       gateIdentityCenter,
			gated:      icGated,
			absentNote: "  IAM Identity Center の2つの policy が付いていないので（identity_center が null か、その policy を作る apply の前）、permission set と割当の権限は確かめない",
			reportGate: true,
			absentOK:   true,
		},
		{heading: "# Chatbot の service-linked role（deployment-identity/ADR-0201 決定3）", rows: []simRow{
			simCtx(allowed, ai, slr, serviceName("management.chatbot.amazonaws.com"), actCreateServiceLinkedRole),
			simCtx(implicitDeny, ai, slr, serviceName(spConfig), actCreateServiceLinkedRole),
			sim(allowed, ai, slr, actGetRole, actUpdateRole),
			sim(implicitDeny, ai, slr, actDeleteServiceLinkedRole, "iam:TagRole", "iam:UntagRole", actUpdateRoleDescription, "iam:ListRoleTags"),
			sim(allowed, plan, slr, actGetRole),
			sim(implicitDeny, plan, slr, actUpdateRole, actCreateServiceLinkedRole),
		}},
		{
			heading: "# workload の権限の policy と permissions boundary（deployment-identity/ADR-0201 決定5・13-17）",
			rows: []simRow{
				sim(allowed, ai, wp, manage...),
				sim(allowed, ai, wrp, manage...),
				sim(allowed, ai, w2p, manage...),
				sim(allowed, ai, wr2p, manage...),
				sim(allowed, ai, w3p, manage...),
				sim(allowed, ai, bp, manage...),
				simCtx(allowed, ai, n.roleARN(apply), policyARN(wp), actAttachRolePolicy),
				simCtx(allowed, ai, n.roleARN(apply), policyARN(wrp), actAttachRolePolicy),
				simCtx(allowed, ai, n.roleARN(apply), policyARN(w2p), actAttachRolePolicy),
				simCtx(allowed, ai, n.roleARN(apply), policyARN(wr2p), actAttachRolePolicy),
				simCtx(allowed, ai, n.roleARN(apply), policyARN(w3p), actAttachRolePolicy),
				simCtx(implicitDeny, ai, n.roleARN(apply), policyARN(bp), actAttachRolePolicy),
				// plan の role に付けてよいのは読み取りの policy だけ。
				simCtx(allowed, ai, n.roleARN(plan), policyARN(wrp), actAttachRolePolicy),
				simCtx(allowed, ai, n.roleARN(plan), policyARN(wr2p), actAttachRolePolicy),
				simCtx(implicitDeny, ai, n.roleARN(plan), policyARN(wp), actAttachRolePolicy),
				simCtx(implicitDeny, ai, n.roleARN(plan), policyARN(w2p), actAttachRolePolicy),
				simCtx(implicitDeny, ai, n.roleARN(plan), policyARN(w3p), actAttachRolePolicy),
				sim(allowed, plan, wp, actGetPolicy, actGetPolicyVersion),
				sim(allowed, plan, wrp, actGetPolicy, actGetPolicyVersion),
				sim(allowed, plan, wr2p, actGetPolicy, actGetPolicyVersion),
				sim(allowed, plan, w3p, actGetPolicy, actGetPolicyVersion),
				sim(implicitDeny, plan, "arn:aws:sns:us-east-1:"+n.account+":"+n.prefix+"-ops-notification-us-east-1", actSNSGetTopicAttributes, "sns:ListTagsForResource"),
				sim(implicitDeny, plan, "arn:aws:sns:"+otherRegion(n)+":"+n.account+":"+n.prefix+"-ops-notification", actSNSGetTopicAttributes),
				sim(allowed, plan, topic, actSNSGetTopicAttributes, "sns:ListTagsForResource"),
				sim(implicitDeny, plan, topic, "sns:SetTopicAttributes"),
				simCtx(allowed, plan, wk, keyCtx("SYMMETRIC_DEFAULT", "ENCRYPT_DECRYPT"), actKMSDescribeKey),
				simCtx(implicitDeny, plan, wk, keyCtx("RSA_2048", "SIGN_VERIFY"), actKMSDescribeKey),
				sim(explicitDeny, apply, wp, actCreatePolicyVersion, actDeletePolicy),
				sim(explicitDeny, apply, wrp, actCreatePolicyVersion, actDeletePolicy),
				sim(explicitDeny, apply, wr2p, actCreatePolicyVersion, actDeletePolicy),
				sim(explicitDeny, apply, w3p, actCreatePolicyVersion, actDeletePolicy),
				sim(explicitDeny, apply, bp, actCreatePolicyVersion, actDeletePolicy),
				sim(explicitDeny, apply, n.roleARN("other"), actCreateRole, actPassRole),
				sim(explicitDeny, apply, "*", "iam:DeleteRolePermissionsBoundary"),
				simCtx(explicitDeny, apply, "*", bypass, actKMSCreateKey, actKMSPutKeyPolicy),
			},
			gate: gateWorkload,
			gated: []simRow{
				// env の root が account-baseline へ渡す値の読み取り（deployment-identity/ADR-0201 決定17）。
				sim(allowed, plan, contact, actSSMGetParameter),
				sim(allowed, apply, contact, actSSMGetParameter),
				simCtx(allowed, apply, or, boundary, actCreateRole, actPutRolePolicy, actDeleteRole),
				sim(implicitDeny, apply, or, actCreateRole, actPutRolePolicy),
				simCtx(implicitDeny, apply, iam+":role/"+n.prefix+"-OPS-heartbeat", boundary, actCreateRole),
				simCtx(allowed, apply, or, passed("scheduler.amazonaws.com"), actPassRole),
				simCtx(implicitDeny, apply, or, passed("lambda.amazonaws.com"), actPassRole),
				sim(allowed, apply, topic, "sns:CreateTopic", "sns:SetTopicAttributes"),
				sim(implicitDeny, apply, topic, "sns:DeleteTopic", "sns:Subscribe"),
				sim(implicitDeny, apply, wk, actKMSScheduleKeyDeletion),
				sim(allowed, apply, slr, actGetRole),
				// account-baseline の構成物（決定13・17）。削除と停止は与えない。
				simCtx(allowed, apply, rec, inCtx, "config:PutConfigurationRecorder", "config:StartConfigurationRecorder", actConfigDescribeConfigurationRecorders),
				simCtx(explicitDeny, apply, recOut, outCtx, "config:PutConfigurationRecorder", actConfigDescribeConfigurationRecorders),
				simCtx(implicitDeny, apply, rec, inCtx, "config:DeleteConfigurationRecorder", "config:StopConfigurationRecorder"),
				simCtx(allowed, apply, an, inCtx, "access-analyzer:CreateAnalyzer", "access-analyzer:GetAnalyzer"),
				simCtx(implicitDeny, apply, an, inCtx, "access-analyzer:DeleteAnalyzer"),
				simCtx(allowed, apply, cslr, passed(spConfig), actPassRole),
				simCtx(allowed, apply, cslr, serviceName(spConfig), actCreateServiceLinkedRole),
				sim(implicitDeny, apply, cslr, actDeleteServiceLinkedRole),
				simCtx(allowed, apply, "*", ec2Ctx(n.region), "ec2:EnableEbsEncryptionByDefault", "ec2:ModifyVpcBlockPublicAccessOptions"),
				simCtx(implicitDeny, apply, "*", ec2Ctx(n.region), "ec2:DisableEbsEncryptionByDefault"),
				simCtx(explicitDeny, apply, "*", ec2Ctx(optIn), "ec2:EnableEbsEncryptionByDefault"),
				simCtx(allowed, apply, "*", inCtx, "config:PutDeliveryChannel", "config:PutRetentionConfiguration", "elasticmapreduce:PutBlockPublicAccessConfiguration"),
				simCtx(explicitDeny, apply, "*", outCtx, "config:PutDeliveryChannel", "elasticmapreduce:PutBlockPublicAccessConfiguration"),
				sim(allowed, apply, "*", "s3:PutAccountPublicAccessBlock"),
				simCtx(implicitDeny, apply, "*", inCtx, "config:DeleteDeliveryChannel", "config:DeleteRetentionConfiguration"),
				simCtx(allowed, plan, rec, inCtx, actConfigDescribeConfigurationRecorders, "config:DescribeConfigurationRecorderStatus"),
				simCtx(explicitDeny, plan, recOut, outCtx, actConfigDescribeConfigurationRecorders),
				simCtx(allowed, plan, an, inCtx, "access-analyzer:GetAnalyzer"),
				simCtx(implicitDeny, plan, an, inCtx, "access-analyzer:CreateAnalyzer"),
			},
			absentNote: "  workload の5つの policy がまだ付いていないので、apply の role の workload の権限は確かめない（5つの policy を作って付ける apply の後にもう一度走らせる）",
			reportGate: true,
		},
		{
			heading: "# budgets と Cost Anomaly Detection（deployment-identity/ADR-0201 決定13）",
			rows: []simRow{
				sim(allowed, plan, budget, "budgets:ViewBudget", "budgets:ListTagsForResource"),
				sim(allowed, plan, monitor, "ce:GetAnomalyMonitors", "ce:ListTagsForResource"),
				sim(allowed, plan, subscription, "ce:GetAnomalySubscriptions", "ce:ListTagsForResource"),
				sim(implicitDeny, plan, budget, actBudgetsModifyBudget),
				sim(implicitDeny, plan, otherBudget, "budgets:ViewBudget", "budgets:ListTagsForResource"),
				sim(implicitDeny, plan, "*", "ce:CreateAnomalyMonitor", "ce:CreateAnomalySubscription"),
				sim(implicitDeny, plan, monitor, actCEUpdateAnomalyMonitor, actCEDeleteAnomalyMonitor),
				sim(implicitDeny, plan, subscription, actCEUpdateAnomalySubscription, actCEDeleteAnomalySubscription),
				// 人が tag を付けた、bootstrap の前提の異常検知は apply の role から変えられない。
				simCtx(explicitDeny, apply, monitor, bootstrapTag, actCEUpdateAnomalyMonitor, actCEDeleteAnomalyMonitor, "ce:UntagResource"),
				simCtx(explicitDeny, apply, subscription, bootstrapTag, actCEUpdateAnomalySubscription, actCEDeleteAnomalySubscription, "ce:UntagResource"),
			},
			gate: gateWorkload,
			gated: []simRow{
				sim(allowed, apply, budget, actBudgetsModifyBudget),
				sim(implicitDeny, apply, otherBudget, actBudgetsModifyBudget),
				sim(allowed, apply, "*", "ce:CreateAnomalyMonitor", "ce:CreateAnomalySubscription"),
				sim(allowed, apply, monitor, actCEUpdateAnomalyMonitor, actCEDeleteAnomalyMonitor),
				sim(allowed, apply, subscription, actCEUpdateAnomalySubscription, actCEDeleteAnomalySubscription),
			},
			absentNote:  "  workload の5つの policy がまだ付いていないので、apply の role の budgets と Cost Anomaly Detection の作成と変更の権限は確かめない（5つの policy を作って付ける apply の後にもう一度走らせる）",
			unknownNote: "  apply の role の managed policy を確かめられないので（上の NG）、apply の role の budgets と Cost Anomaly Detection の作成と変更の権限は確かめない",
		},
		{heading: "# " + ui + " の role", rows: []simRow{
			simCtx(allowed, ui, b, prefix("identity/terraform.tfstate.tflock"), actS3ListBucket),
			sim(allowed, ui, lock, actS3GetObject, actS3DeleteObject),
			simCtx(implicitDeny, ui, b, prefix("identity/terraform.tfstate"), actS3ListBucket),
			sim(implicitDeny, ui, lock, actS3PutObject, actS3DeleteObjectVersion),
			sim(implicitDeny, ui, key, actS3GetObject, actS3PutObject, actS3DeleteObject),
			sim(implicitDeny, ui, sk, actKMSDecrypt),
		}},
		{heading: "# " + unlock + " の role", rows: []simRow{
			simCtx(allowed, unlock, b, prefix("workload/terraform.tfstate.tflock"), actS3ListBucket),
			sim(allowed, unlock, wlock, actS3GetObject, actS3DeleteObject),
			simCtx(implicitDeny, unlock, b, prefix("identity/terraform.tfstate.tflock"), actS3ListBucket),
			sim(implicitDeny, unlock, wlock, actS3PutObject, actS3DeleteObjectVersion),
			sim(implicitDeny, unlock, lock, actS3GetObject, actS3DeleteObject),
			sim(implicitDeny, unlock, wkey, actS3GetObject, actS3PutObject, actS3DeleteObject),
			sim(implicitDeny, unlock, sk, actKMSDecrypt),
		}},
		// 管理アカウントの apply-identity の role は、account status report の policy（governance-4）で鍵の性質の条件に合う
		// 鍵の作成と設定を持つ。付いていれば作成が対称暗号の鍵でだけ通ることを、無い構成ではそれらを許さないことを見る。
		{
			heading: "# 鍵の性質の条件で限った作成と設定（deployment-identity/ADR-0201 決定3・4）",
			gate:    gateEc2Report,
			gated: []simRow{
				simCtx(allowed, ai, "*", bypassOffCtx("SYMMETRIC_DEFAULT", "ENCRYPT_DECRYPT"), actKMSCreateKey),
				simCtx(implicitDeny, ai, "*", bypassOffCtx("RSA_2048", "SIGN_VERIFY"), actKMSCreateKey),
			},
			absentRows: []simRow{
				simCtx(implicitDeny, ai, "*", bypassOffCtx("SYMMETRIC_DEFAULT", "ENCRYPT_DECRYPT"), actKMSCreateKey),
				// 鍵の性質の条件を満たすほかの鍵でも、読み取り・alias・rotation・Key Policy の設定を許さない。
				simCtx(implicitDeny, ai, other, bypassOffCtx("SYMMETRIC_DEFAULT", "ENCRYPT_DECRYPT"), actKMSDescribeKey, actKMSCreateAlias, actKMSEnableKeyRotation, actKMSPutKeyPolicy),
			},
			absentOK:     true,
			attachedNote: "  account status report の policy が付いているので、鍵の性質の条件で限った作成とほかの鍵の設定を許さないことは確かめない（report の鍵の設定は統制の区分の条件つきの行が見る）",
			unknownNote:  "  apply-identity の role の managed policy を確かめられないので（上の NG）、鍵の性質の条件で限った作成と設定を確かめない",
		},
	}
	markUnreadOrgRows(sections, org)

	return sections
}

// markUnreadOrgRows は、組織の ARN を読めなければ（org.reason）、sections の rows と gated のうち、それを Resource にする行を
// 評価しない行にする（その場で書き換える）。
func markUnreadOrgRows(sections []section, org orgRef) {
	if org.reason == "" {
		return
	}

	for _, sec := range sections {
		for _, rows := range [][]simRow{sec.rows, sec.gated} {
			for i := range rows {
				if rows[i].resource == org.account || rows[i].resource == org.ou {
					rows[i].unresolved = "組織の ARN を読めない: " + org.reason
				}
			}
		}
	}
}

// otherRegion は、workload の権限が及ばない region。権限は provider の region と us-east-1 に及ぶ（ADR-0208 決定4）。
func otherRegion(n names) string {
	if n.region == "us-west-2" {
		return "eu-west-1"
	}

	return "us-west-2"
}

// stackSetARNs は、name の StackSet の UpdateStackSet と stack instance の操作が当たる resource（stackset・stackset-target・
// UpdateStackSet の type・stack instance の操作の type）の ARN。stackset-target は region を持たない。type はアカウントを持たず、
// region は UpdateStackSet では `*` という字面、stack instance の操作では展開先になる（deployment-identity/ADR-0201 決定4）。
// 末尾の ID は作るまで決まらないので、ダミーにする。
func stackSetARNs(n names, name string) (string, string, string, string) {
	id := name + ":00000000-0000-0000-0000-0000000000b0"

	return arnPrefixCFN + n.region + ":" + n.account + ":stackset/" + id,
		"arn:aws:cloudformation::" + n.account + ":stackset-target/" + id + "/r-abcd",
		"arn:aws:cloudformation:*::type/resource/AWS-IAM-Role",
		arnPrefixCFN + n.region + "::type/resource/AWS-IAM-Role"
}

// stackInstanceRows は、apply-identity が break-glass と立ち上げの読み取りの stack instance を provider の region にだけ作り・更新でき、削除
// できず、別の名前の StackSet には及ばないことの行（名前の prefix を共有する名前は、Resource を名前の prefix へ広げた policy を
// 見つける）。1つの要求が3つの resource に当たり、simCheck は返った action を数えるので、resource ごとに行を分ける。
func stackInstanceRows(n names, other string) []simRow {
	ss, st, ty, ity := stackSetARNs(n, n.project+suffixBreakGlass)
	// policy の type の Resource は StackSet の名前を含まないので、type には別の名前の行を持たない。
	xss, xst, _, _ := stackSetARNs(n, n.project+"-other")
	yss, yst, _, _ := stackSetARNs(n, n.project+"-break-glass-x")
	// 立ち上げの読み取りの role の StackSet も、同じ文で作り・更新でき、削除できない（organization-baseline/ADR-0203）。
	rss, rst, _, _ := stackSetARNs(n, n.project+"-bootstrap-read")
	zss, zst, _, _ := stackSetARNs(n, n.project+"-bootstrap-read-x")
	// 別の region を展開先にした type。TargetRegion は条件に合う provider の region にし、stack instance の操作の type の文が
	// Resource で provider の region の ARN に限ることを、条件と切り離して見る。
	oty := arnPrefixCFN + other + "::type/resource/AWS-IAM-Role"
	ai := n.applyIdentity
	inst := []string{"cloudformation:CreateStackInstances", "cloudformation:UpdateStackInstances"}
	// TargetRegion は type の評価にだけ付く（deployment-identity/ADR-0201 決定4）。付かないキーを context に与える行は、IAM が見ないものを確かめる。
	// type の条件は一覧を受けるキー（ArrayOfString）を provider の region に限る（deployment-identity/ADR-0201 決定4）。
	// provider の region だけの一覧は、条件が StringEquals なら implicitDeny になるので、StringEquals で書いた条件を見つける。
	// 同じ region を2つ並べた一覧は、`,` を含む1つの値として渡ったときに allowed にならない。
	tr := func(first string, rest ...string) []string {
		return []string{ctxList("cloudformation:TargetRegion", first, rest...)}
	}

	upd := "cloudformation:UpdateStackSet"

	return []simRow{
		// キーの無い stackset と stackset-target の行は、条件がこの2つへ戻ったときに implicitDeny になる。
		sim(allowed, ai, ss, inst...),
		sim(allowed, ai, st, inst...),
		simCtx(allowed, ai, ity, tr(n.region), inst...),
		simCtx(allowed, ai, ity, tr(n.region, n.region), inst...),
		simCtx(implicitDeny, ai, ity, tr(n.region, other), inst...),
		simCtx(implicitDeny, ai, ity, tr(other), inst...),
		sim(implicitDeny, ai, ity, inst...),
		simCtx(implicitDeny, ai, oty, tr(n.region), inst...),
		sim(allowed, ai, ss, upd),
		sim(allowed, ai, st, upd),
		sim(allowed, ai, ty, upd),
		sim(implicitDeny, ai, ss, actCFNDeleteStackInstances),
		sim(implicitDeny, ai, xss, inst...),
		sim(implicitDeny, ai, xst, inst...),
		sim(implicitDeny, ai, yss, inst...),
		sim(implicitDeny, ai, yst, inst...),
		sim(implicitDeny, ai, xss, upd),
		sim(implicitDeny, ai, xst, upd),
		sim(implicitDeny, ai, yss, upd),
		sim(implicitDeny, ai, yst, upd),
		sim(allowed, ai, rss, inst...),
		sim(allowed, ai, rst, inst...),
		sim(allowed, ai, rss, upd),
		sim(implicitDeny, ai, rss, actCFNDeleteStackInstances),
		sim(implicitDeny, ai, zss, inst...),
		sim(implicitDeny, ai, zst, inst...),
		sim(implicitDeny, ai, zss, upd),
		sim(implicitDeny, ai, zst, upd),
	}
}

// permissionsSteps は、CI の role の権限を simulate-principal-policy で評価する確認の表。state の鍵の ARN を読めなければ、
// それを NG として数え、その鍵に対する行は aws を呼ばずに NG にする。
func permissionsSteps(q *query, n names) ([]step, error) {
	sk, skReason, err := keyARN(q, n.keyAlias)
	if err != nil {
		return nil, err
	}

	if skReason != "" {
		sk = arnPrefixKMS + n.region + ":" + n.account + ":key/unknown"
	}

	gates := map[gate]gateResult{gateNone: {state: gateAttached}}

	if gates[gateGovernance], gates[gateDelegatedAdmin], err = governanceGate(q, n); err != nil {
		return nil, err
	}

	if gates[gateWorkload], err = workloadGate(q, n); err != nil {
		return nil, err
	}

	if gates[gateIdentityCenter], err = identityCenterGate(q, n); err != nil {
		return nil, err
	}

	if gates[gateEc2Report], err = ec2ReportGate(q, n); err != nil {
		return nil, err
	}

	ic := unreadInstance
	if gates[gateIdentityCenter].state == gateAttached {
		if ic, err = identityCenterInstance(q); err != nil {
			return nil, err
		}
	}

	org, err := organizationRef(q, n)
	if err != nil {
		return nil, err
	}

	steps, contextDocs, err := roleContextDocs(q, n)
	if err != nil {
		return nil, err
	}

	rowSteps := func(rows []simRow) []step { return permissionRowSteps(rows, n, sk, skReason, contextDocs) }

	for _, s := range permissionSections(n, sk, skReason, ic, org) {
		steps = append(append(steps, noteStep(s.heading)), s.lead...)
		steps = append(steps, rowSteps(s.rows)...)
		steps = append(steps, gatedSectionSteps(s, gates[s.gate], rowSteps)...)
	}

	return steps, nil
}

// roleContextDocs は、CI の role ごとの、付いている policy の文書。文書を読めない role は一覧に入れず、その行は足りない
// context を絞らずに数え、読めないことを NG とする確認を返す。
func roleContextDocs(q *query, n names) ([]step, map[string][]string, error) {
	var steps []step

	contextDocs := map[string][]string{}

	for _, role := range n.ciRoles() {
		docs, reason, err := liveRoleDocuments(q, n.roleName(role))
		if err != nil {
			return nil, nil, err
		}

		if reason != "" {
			steps = append(steps, checkStep(fixedCheck(role+": policy の文書を読めないので、足りない context を行に関わる文に絞れない", verdict{reason: reason})))

			continue
		}

		contextDocs[role] = docs
	}

	return steps, contextDocs, nil
}

// permissionRowSteps は、rows の各行の確認。state の鍵の ARN（sk）を読めなければ（skReason）、それを resource とする行は
// 評価せずに NG にし、role の文書を contextDocs に持つ行は、足りない context をその文書で絞る。
func permissionRowSteps(rows []simRow, n names, sk, skReason string, contextDocs map[string][]string) []step {
	steps := make([]step, 0, len(rows))

	for _, r := range rows {
		if skReason != "" && r.resource == sk {
			r.unresolved = "state の鍵の ARN を読めない"
		}

		if docs, ok := contextDocs[r.role]; ok {
			r.contextDocs = docs
		}

		steps = append(steps, checkStep(simCheck(r, n)))
	}

	return steps
}

// gatedSectionSteps は、区分 s の、gate の付き方 g に依る部分の確認と注記。行の確認は rowSteps で作る。
func gatedSectionSteps(s section, g gateResult, rowSteps func([]simRow) []step) []step {
	switch {
	case s.gate == gateNone:
		return nil
	case g.state == gateAttached:
		steps := rowSteps(s.gated)
		if s.attachedNote != "" {
			steps = append(steps, noteStep(s.attachedNote))
		}

		return steps
	case g.state == gateAbsent && len(s.absentRows) > 0:
		return rowSteps(s.absentRows)
	case g.state == gateAbsent:
		return []step{skipStep(s.absentNote)}
	case s.reportGate:
		return []step{checkStep(g.ng)}
	default:
		return []step{skipStep(s.unknownNote)}
	}
}

// referencePolicy は、make tf-policy が dir に書いた reference の plan の、module の出力の Bucket の Bucket Policy の
// 文書。アカウント ID を account に置き換える。読めなければ理由を返す。
// dir の plans.txt に referenceRoot の plan が無ければ、inputs に残っているのは今回の出力ではないので読まない。
func referencePolicy(readFile func(string) ([]byte, error), dir, module, account string) (string, string) {
	list := filepath.Join(dir, "plans.txt")

	lines, err := readFile(list)
	if err != nil {
		return "", list + " を読めない（make tf-policy を走らせてください）: " + err.Error()
	}

	if !slices.ContainsFunc(strings.Split(string(lines), "\n"), func(l string) bool {
		return filepath.Base(strings.TrimSpace(l)) == referenceRoot+".jsonl"
	}) {
		return "", list + " に " + referenceRoot + " の plan が無い（make tf-policy で " + referenceRoot + " の plan が落ちた）"
	}

	referencePlan := filepath.Join(dir, "inputs", referenceRoot+".json")

	b, err := readFile(referencePlan)
	if err != nil {
		return "", referencePlan + " を読めない: " + err.Error()
	}

	var plan map[string]any
	if json.Unmarshal(b, &plan) != nil || plan == nil {
		return "", referencePlan + " を JSON の object として読めない"
	}

	changes, ok := items(get(plan, "resource_changes"))
	if !ok {
		return "", referencePlan + " に resource_changes の配列が無い"
	}

	address := "module.state_backend.module." + module + ".aws_s3_bucket_policy.this"

	var docs []string

	for _, c := range changes {
		if at(c, "address") == address {
			doc, _ := at(c, "change", "after", "policy").(string)
			docs = append(docs, doc)
		}
	}

	if len(docs) != 1 || docs[0] == "" {
		return "", fmt.Sprintf("%s に %s の policy が1つではない（%d 個）", referencePlan, address, len(docs))
	}

	return strings.ReplaceAll(docs[0], referenceAccount, account), ""
}

// outputDocument は、出力の Bucket の Bucket Policy の文書。source が live ならいま Bucket に付いているもの、reference
// なら reference の plan のもの。JSON の object として読めなければ理由を返す。
func outputDocument(e verifyEnv, bucket, module string) (string, string, error) {
	var doc string

	if e.source == sourceReference {
		var reason string
		if doc, reason = referencePolicy(e.readFile, e.referenceDir, module, e.n.account); reason != "" {
			return "", reason, nil
		}
	} else {
		v, reason, err := e.q.object(e.n.s3(cmdGetBucketPolicy, bucket)...)
		if err != nil || reason != "" {
			return "", reason, err
		}

		doc, _ = v["Policy"].(string)
	}

	if _, ok := decodeObject([]byte(doc)); !ok {
		return "", "文書を JSON の object として読めない", nil
	}

	return doc, "", nil
}

// outputPolicySteps は、出力の2つの Bucket の Bucket Policy が書き手を拒まず、書き手の外と削除を拒むことの確認
// （state-backend/ADR-0201 決定8）。
func outputPolicySteps(e verifyEnv) ([]step, error) {
	n := e.n

	pdoc, preason, err := outputDocument(e, n.planBucket, "plan_output")
	if err != nil {
		return nil, err
	}

	adoc, areason, err := outputDocument(e, n.applyBucket, "apply_output")
	if err != nil {
		return nil, err
	}

	readable := func(desc, doc, reason string) step {
		if reason != "" {
			return checkStep(fixedCheck(desc, verdict{reason: reason}))
		}

		v, _ := decodeObject([]byte(doc))

		return checkStep(fixedCheck(desc, verdict{ok: hasStatements(v)}))
	}
	rows := func(doc, reason string, rs []simRow) []step {
		out := make([]step, 0, len(rs))

		for _, r := range rs {
			r.bucketPolicy, r.doc = true, doc
			if reason != "" {
				r.unresolved = "Bucket Policy の文書を読めない"
			}

			out = append(out, checkStep(simCheck(r, n)))
		}

		return out
	}
	planRows, applyRows := outputPolicyRows(n)

	steps := []step{
		noteStep("# 文書の出所: " + e.source),
		readable("plan の出力の Bucket の Bucket Policy の文書を読めた", pdoc, preason),
		readable("apply の出力の Bucket の Bucket Policy の文書を読めた", adoc, areason),
		noteStep("# plan の出力の Bucket"),
	}
	steps = append(steps, rows(pdoc, preason, planRows)...)
	steps = append(steps, noteStep("# apply の出力の Bucket"))

	return append(steps, rows(adoc, areason, applyRows)...), nil
}

func outputPolicyRows(n names) ([]simRow, []simRow) {
	pb := arnPrefixS3 + n.planBucket
	ab := arnPrefixS3 + n.applyBucket
	plan, apply, ai := n.plan, n.apply, n.applyIdentity

	return []simRow{
		sim(allowed, plan, pb+planObjectPR, actS3PutObject),
		sim(allowed, plan, pb+"/branch/1/x", actS3PutObject),
		sim(allowed, ai, pb+planObjectApply, actS3PutObject),
		sim(explicitDeny, plan, pb+planObjectApply, actS3PutObject),
		sim(explicitDeny, ai, pb+planObjectPR, actS3PutObject),
		sim(explicitDeny, apply, pb+planObjectPR, actS3PutObject),
		sim(explicitDeny, plan, pb+planObjectPR, actS3DeleteObject, actS3DeleteObjectVersion),
		sim(explicitDeny, ai, pb+planObjectApply, actS3DeleteObject, actS3DeleteObjectVersion),
	}, []simRow{
		sim(allowed, apply, ab+"/apply/x", actS3PutObject),
		sim(explicitDeny, apply, ab+"/x", actS3PutObject),
		sim(explicitDeny, ai, ab+"/x", actS3PutObject),
		sim(explicitDeny, apply, ab+"/x", actS3DeleteObject, actS3DeleteObjectVersion),
	}
}
