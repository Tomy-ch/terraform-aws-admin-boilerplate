package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"scripts/lib/xerrors"
)

// policyVersion は、IAM の policy の文書の Version。
const policyVersion = "2012-10-17"

// stackSetLabel は、残りと消し損ねを名指す StackSet の行の接頭辞。
const stackSetLabel = "StackSet "

// stack-instance-region-probe は、管理アカウントの apply-identity の role の、stack instance の操作の文
// （usecases/deployment-identity/internal/github-oidc/policies.tf の ManageMemberRoleStackInstances と
// LimitMemberRoleStackInstanceRegions）が、UpdateStackInstances の実際の要求で region を限るかを実測する
// （ADR-0702 決定27 の認可の実測、deployment-identity/ADR-0201 決定4）。

const (
	probePrefix     = "g559p"
	probePath       = "/" + probePrefix + "/"
	probePolicyName = probePrefix + "-probe"
	usEast1         = "us-east-1"
	updateOperation = "UpdateStackInstances"
	// probeTemplate は、本番の StackSet と同じ type（AWS::IAM::Role）を持つ。要求で評価される type の ARN はこの type に依る。
	probeTemplate = `{"Resources":{"ProbeRole":{"Type":"AWS::IAM::Role","Properties":{"AssumeRolePolicyDocument":{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Principal":{"AWS":"*"},"Action":"sts:AssumeRole"}]}}}}}`

	assumeTries    = 12
	assumeInterval = 5 * time.Second
	allowTries     = 6
	allowInterval  = 10 * time.Second
	recheckWait    = 15 * time.Second
	operationTries = 60
	operationPoll  = 5 * time.Second
	cleanupTries   = 6
	cleanupPoll    = 10 * time.Second
	maxMessage     = 160
)

var (
	// stackInstanceProbeWrites に足せるのは、ADR-0702 決定27 の認可の実測の閉じた一覧の操作だけである。
	stackInstanceProbeWrites = []string{
		"cloudformation create-stack-set", "iam create-role", "iam put-role-policy", "sts assume-role",
		"cloudformation update-stack-instances", "cloudformation delete-stack-set", "iam delete-role-policy", "iam delete-role",
	}

	errProbeCleanup = xerrors.New("作ったものを消し切れたことを確かめられません。出力の名前の role と StackSet を、同じ profile で消してください")

	errCodePattern     = regexp.MustCompile(`\(([A-Za-z]+)\) when calling the ([A-Za-z]+) operation`)
	resourcePattern    = regexp.MustCompile(`on resource: (\S+)`)
	probeIDPatterns    = []*regexp.Regexp{regexp.MustCompile(`\bou-[a-z0-9]{4,32}-[a-z0-9]{8,32}\b`), regexp.MustCompile(`\br-[a-z0-9]{4,32}\b`), regexp.MustCompile(`\bo-[a-z0-9]{10,32}\b`)}
	probeIDReplacement = []string{"<ou>", "<root>", "<org>"}
	// passCodes は、UpdateStackInstances の認可を通った後の検証の失敗を示す error code。要求の検証は主体に依らないので、同じ形の
	// 要求で D0 が AccessDenied を受けていれば（対照）、これらの code は認可の後に返ったものである。
	passCodes      = []string{"ValidationError", "StackInstanceNotFoundException"}
	busy           = []string{"RUNNING", "QUEUED", "STOPPING"}
	terminalStates = []string{"SUCCEEDED", "FAILED", "STOPPED"}
	// goneCodes は、片付けの削除で「既に無い」を示す error code。作成の応答を受け取る前に止まった資源も消しに行くため。
	goneCodes = []string{"NoSuchEntity", "StackSetNotFoundException"}
)

type outcome int

const (
	undetermined outcome = iota
	denied
	passed
)

func (o outcome) String() string {
	switch o {
	case denied:
		return "拒否"
	case passed:
		return "通過"
	default:
		return "判定不能"
	}
}

// result の resource は、拒否の errorMessage の resource を伏せた形。
type result struct {
	outcome  outcome
	resource string
	detail   string
	opID     string
}

type regionCase struct {
	label   string
	regions []string
}

func regionCases(region string) []regionCase {
	return []regionCase{
		{"provider の region だけ", []string{region}},
		{"us-east-1 だけ", []string{usEast1}},
		{"両方", []string{region, usEast1}},
	}
}

// probeRole の want は regionCases と同じ順に並べる。control の role の結果が want と違えば、後の role を打たない。
// typeDenial の role の拒否は、resource が type のときだけ期待どおりとする。
type probeRole struct {
	suffix     string
	label      string
	policy     string
	want       []outcome
	control    bool
	typeDenial bool
}

type probe struct {
	o         options
	c         *client
	w         io.Writer
	name      string
	partition string
	account   string
	ou        string
	sigs      chan os.Signal
	stackSet  bool
	// uncertain は、作成の要求の応答を受け取れず、作られたかが分からない資源（"role <名前>" か "StackSet <名前>"）。
	uncertain map[string]bool
	roles     []probeRole
	created   []probeRole
}

func (p *probe) roleName(r probeRole) string { return p.name + "-" + r.suffix }

func (p *probe) roleArn(r probeRole) string {
	return fmt.Sprintf("arn:%s:iam::%s:role%s%s", p.partition, p.account, probePath, p.roleName(r))
}

var stackInstanceActions = []string{"cloudformation:CreateStackInstances", "cloudformation:UpdateStackInstances"}

func stackSetArns(partition, account, region, stackSet string) []string {
	return []string{
		fmt.Sprintf("arn:%s:cloudformation:%s:%s:stackset/%s:*", partition, region, account, stackSet),
		fmt.Sprintf("arn:%s:cloudformation::%s:stackset-target/%s:*", partition, account, stackSet),
	}
}

// targetPolicy は、本番の2つの文の写し。違いは StackSet の名前を probe の StackSet にすることだけ。typeRegion が "*" なら、
// type の ARN の region を問わない形にする（条件だけが region を限るかを見る対照）。
func targetPolicy(partition, account, region, typeRegion, stackSet string) string {
	return mustJSON(map[string]any{
		"Version": policyVersion,
		"Statement": []map[string]any{
			{"Sid": "ManageMemberRoleStackInstances", "Effect": "Allow", "Action": stackInstanceActions, "Resource": stackSetArns(partition, account, region, stackSet)},
			{
				"Sid": "LimitMemberRoleStackInstanceRegions", "Effect": "Allow", "Action": stackInstanceActions,
				"Resource": []string{fmt.Sprintf("arn:%s:cloudformation:%s::type/resource/AWS-IAM-Role", partition, typeRegion)},
				"Condition": map[string]any{
					"ForAllValues:StringEquals": map[string]any{"cloudformation:TargetRegion": region},
					"Null":                      map[string]any{"cloudformation:TargetRegion": "false"},
				},
			},
		},
	})
}

// allowPolicy は、認可を通る側の対照。probe の StackSet と、region を問わない type の ARN だけに、更新だけを許す。
func allowPolicy(partition, account, region, stackSet string) string {
	return mustJSON(map[string]any{
		"Version": policyVersion,
		"Statement": []map[string]any{{
			"Sid": "AllowControl", "Effect": "Allow", "Action": "cloudformation:" + updateOperation,
			"Resource": append(stackSetArns(partition, account, region, stackSet), fmt.Sprintf("arn:%s:cloudformation:*::type/resource/AWS-IAM-Role", partition)),
		}},
	})
}

// trustPolicy は、呼び出し元の role の、呼び出し元のセッション（aws:userid）だけが引き受けられる信頼の文書。
func trustPolicy(partition, account, principal, userID string) string {
	return mustJSON(map[string]any{
		"Version": policyVersion,
		"Statement": []map[string]any{{
			"Effect": "Allow", "Principal": map[string]any{"AWS": fmt.Sprintf("arn:%s:iam::%s:root", partition, account)},
			"Action": "sts:AssumeRole",
			"Condition": map[string]any{
				"ArnEquals":    map[string]any{"aws:PrincipalArn": principal},
				"StringEquals": map[string]any{"aws:userid": userID},
			},
		}},
	})
}

func mustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}

	return string(b)
}

// probeName は、起動ごとの名前。片付けは名前で資源を名指すので、同時に起動した別の起動と重ならないよう、ナノ秒の時刻に
// 起動ごとの乱数を足す。
func probeName(now time.Time, nonce string) string {
	return probePrefix + strconv.FormatInt(now.UnixNano(), 36) + nonce
}

// probeNonce は、起動ごとの乱数（小文字の16進の6文字）。
func probeNonce() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)

	return hex.EncodeToString(b)
}

func probeOU(rootID string, now time.Time) string {
	return fmt.Sprintf("ou-%s-559%07d", strings.TrimPrefix(rootID, "r-"), now.Unix()%10_000_000)
}

// maskProbeIDs は、組織・Root・OU の ID を伏せる（12桁は出力の側で伏せる）。
func maskProbeIDs(s string) string {
	for i, re := range probeIDPatterns {
		s = re.ReplaceAllString(s, probeIDReplacement[i])
	}

	return s
}

// maskedError は、Error の文の組織・Root・OU の ID を伏せ、errors.Is のための連なりは保つ。
type maskedError struct{ err error }

func (m maskedError) Error() string { return maskProbeIDs(m.err.Error()) }

func (m maskedError) Unwrap() error { return m.err }

// errorCode は、aws の失敗の stderr の error code。operation が空でなければ、その操作のものだけを読む。
func errorCode(stderr, operation string) string {
	m := errCodePattern.FindStringSubmatch(stderr)
	if m == nil || (operation != "" && m[2] != operation) {
		return ""
	}

	return m[1]
}

// classify は、UpdateStackInstances の1回の結果を分類する。aws を起動できなかったときだけエラーを返す。
func classify(r awsResult) (result, error) {
	if r.err == nil {
		// 読めない応答も、OperationId の無い応答と同じく判定不能として行に出す（エラーにすると片付けの前に判定を失う）。
		id := operationID(r.stdout)
		if id == "" {
			return result{outcome: undetermined, detail: "受理の応答に OperationId がありません"}, nil
		}

		return result{outcome: passed, detail: "受理", opID: id}, nil
	}

	var exitErr *exec.ExitError
	if !xerrors.As(r.err, &exitErr) {
		return result{}, xerrors.Join(errAWSStart, r.err)
	}

	code := errorCode(r.stderr, updateOperation)

	switch {
	case code == "":
		return result{outcome: undetermined, detail: updateOperation + " の error code を読めません"}, nil
	case code == "AccessDenied" || code == "AccessDeniedException":
		rm := resourcePattern.FindStringSubmatch(r.stderr)
		if rm == nil {
			return result{outcome: undetermined, detail: code + "。拒否の resource を読めません"}, nil
		}

		return result{outcome: denied, detail: code, resource: maskProbeIDs(rm[1])}, nil
	case slices.Contains(passCodes, code):
		return result{outcome: passed, detail: code + ": " + errorMessage(r.stderr)}, nil
	default:
		return result{outcome: undetermined, detail: code + ": " + errorMessage(r.stderr)}, nil
	}
}

// errorMessage は、aws の失敗の1行目の、操作の名前の後の文（ID を伏せ、長ければ切る）。人が通過の理由を読むために出す。
func errorMessage(stderr string) string {
	line, _, _ := strings.Cut(stderr, "\n")
	_, msg, found := strings.Cut(line, " operation: ")
	if !found {
		return ""
	}

	r := []rune(maskProbeIDs(msg))
	if len(r) > maxMessage {
		return string(r[:maxMessage]) + "…"
	}

	return string(r)
}

func operationID(stdout []byte) string {
	var resp struct {
		OperationID string `json:"OperationId"`
	}

	if json.Unmarshal(stdout, &resp) != nil {
		return ""
	}

	return resp.OperationID
}

func resourceKind(resource string) string {
	for _, k := range []string{"stackset-target", "stackset", "type"} {
		if strings.Contains(resource, ":"+k+"/") {
			return k
		}
	}

	if resource == "" {
		return "resource なし"
	}

	return "ほか"
}

func probeStackInstanceRegions(o options, c *client, t *terminal) (err error) {
	defer func() {
		if err != nil {
			err = maskedError{err}
		}
	}()

	p := &probe{o: o, c: c, w: t.out, name: probeName(o.now(), o.nonce())}

	principal, userID, err := p.preconditions()
	if err != nil {
		return err
	}

	all := []outcome{denied, denied, denied}
	p.roles = []probeRole{
		{suffix: "d0", label: "D0（権限なし）", want: all, control: true},
		{suffix: "a", label: "A（条件なしで許す）", policy: allowPolicy(p.partition, p.account, o.region, p.name), want: []outcome{passed, passed, passed}, control: true},
		{suffix: "c", label: "C（type の region を問わず、条件だけで限る）", policy: targetPolicy(p.partition, p.account, o.region, "*", p.name), want: []outcome{passed, denied, denied}, typeDenial: true},
		{suffix: "t", label: "T（本番の文の写し）", policy: targetPolicy(p.partition, p.account, o.region, o.region, p.name), want: []outcome{passed, denied, denied}, typeDenial: true},
	}

	names := make([]string, len(p.roles))
	for i, r := range p.roles {
		names[i] = p.roleName(r)
	}

	fmt.Fprintf(p.w, "# 作るもの: StackSet %s（SERVICE_MANAGED・instance なし）、role %s（path %s）\n", p.name, strings.Join(names, "・"), probePath)
	fmt.Fprintf(p.w, "# 打つ要求: role ごとに、存在しない OU を指す UpdateStackInstances を regions の3通り（provider の region %s だけ・us-east-1 だけ・両方）。D0 か A が期待と違えば、後の role は打たない\n", o.region)
	fmt.Fprintln(p.w, "# 終われば、中断しても、作ったものを消して読み直します")

	if err := t.confirm(o.project); err != nil {
		return err
	}

	p.sigs = make(chan os.Signal, 1)
	defer t.notify.start(p.sigs)()

	defer func() { err = xerrors.Join(err, p.cleanup(), p.interrupted()) }()

	return p.run(principal, userID)
}

// preconditions は、書く前の読み取り（ADR-0702 決定27）。
func (p *probe) preconditions() (principal, userID string, err error) {
	if p.o.region == usEast1 {
		return "", "", xerrors.Wrap(errPrecondition, "provider の region が us-east-1 なので、regions の3通りを分けられません")
	}

	caller, err := readSSOCaller(p.c)
	if err != nil {
		return "", "", err
	}

	p.partition, p.account = caller.partition, caller.account
	if p.partition != "aws" {
		return "", "", xerrors.Wrap(errPrecondition, "us-east-1 の通りを組めるのは aws の partition だけです")
	}

	sets, err := permissionSetNames(p.o)
	if err != nil {
		return "", "", err
	}

	if want := sets[organizationAdminSet]; caller.set != want {
		return "", "", xerrors.Wrap(errPrecondition, "PROFILE の資格情報が、"+organizationAdminSet+" の permission set（"+want+"）の role ではありません")
	}

	var ident struct {
		UserID string `json:"UserId"`
	}

	if err := p.c.read(&ident, "sts", "get-caller-identity"); err != nil {
		return "", "", err
	}

	var role struct {
		Role struct {
			Arn string `json:"Arn"`
		} `json:"Role"`
	}

	if err := p.c.read(&role, "iam", "get-role", flagRoleName, caller.role); err != nil {
		return "", "", err
	}

	if ident.UserID == "" || role.Role.Arn == "" {
		return "", "", xerrors.Wrap(errAWSResponse, "呼び出し元のセッションの ID か role の ARN を読めません")
	}

	if err := p.noLeftovers(); err != nil {
		return "", "", err
	}

	if err := p.absentOU(); err != nil {
		return "", "", err
	}

	return role.Role.Arn, ident.UserID, nil
}

// absentOU は、要求に使う OU の ID を組み、その OU が無いことを確かめる（要求が何も変えない前提）。
func (p *probe) absentOU() error {
	var roots struct {
		Roots []struct {
			ID string `json:"Id"`
		} `json:"Roots"`
	}

	if err := p.c.read(&roots, "organizations", "list-roots"); err != nil {
		return err
	}

	if len(roots.Roots) != 1 || !rootIDPattern.MatchString(roots.Roots[0].ID) {
		return xerrors.Wrap(errAWSResponse, "組織の Root の ID をちょうど1つ読めません")
	}

	p.ou = probeOU(roots.Roots[0].ID, p.o.now())

	r, err := p.c.call("", "organizations", "describe-organizational-unit", "--organizational-unit-id", p.ou)

	switch {
	case err == nil:
		return xerrors.Wrap(errPrecondition, "要求に使う OU の ID が在ります（要求が何も変えない前提が崩れています）")
	case errorCode(r.stderr, "DescribeOrganizationalUnit") == "OrganizationalUnitNotFoundException":
		return nil
	default:
		return err
	}
}

// leftovers は、名前が接頭辞で始まる role（path を問わない）と ACTIVE の StackSet。一覧の欄が欠けた応答と、名前の無い
// 項目は読めないものとする（欠けた一覧を「残りなし」と読まない）。
func (p *probe) leftovers() ([]string, error) {
	var roles struct {
		Roles *[]struct {
			RoleName string `json:"RoleName"`
		} `json:"Roles"`
	}

	if err := p.c.read(&roles, "iam", "list-roles"); err != nil {
		return nil, err
	}

	var sets struct {
		Summaries *[]struct {
			StackSetName string `json:"StackSetName"`
		} `json:"Summaries"`
	}

	if err := p.c.read(&sets, "cloudformation", "list-stack-sets", "--status", "ACTIVE"); err != nil {
		return nil, err
	}

	if roles.Roles == nil || sets.Summaries == nil {
		return nil, xerrors.Wrap(errAWSResponse, "role か StackSet の一覧の欄がありません")
	}

	var names []string

	for _, r := range *roles.Roles {
		if r.RoleName == "" {
			return nil, xerrors.Wrap(errAWSResponse, "名前の無い role が一覧に在ります")
		}

		if strings.HasPrefix(r.RoleName, probePrefix) {
			names = append(names, "role "+r.RoleName)
		}
	}

	for _, st := range *sets.Summaries {
		if st.StackSetName == "" {
			return nil, xerrors.Wrap(errAWSResponse, "名前の無い StackSet が一覧に在ります")
		}

		if strings.HasPrefix(st.StackSetName, probePrefix) {
			names = append(names, stackSetLabel+st.StackSetName)
		}
	}

	return names, nil
}

func (p *probe) noLeftovers() error {
	names, err := p.leftovers()
	if err != nil {
		return err
	}

	if len(names) > 0 {
		return xerrors.Wrap(errPrecondition, "前の起動の残りが在ります（消してから起動してください）: "+strings.Join(names, "・"))
	}

	return nil
}

func (p *probe) interrupted() error {
	select {
	case <-p.sigs:
		return errInterrupted
	default:
		return nil
	}
}

func (p *probe) wait(d time.Duration) error {
	if err := p.interrupted(); err != nil {
		return err
	}

	p.o.sleep(d)

	return p.interrupted()
}

// run は、作る資源を作成の要求の前に控える。応答を受け取る前に止まっても、片付けが消しに行く。AWS が作成を拒んだ
// （error code の在る応答の）資源は控えから外す。同じ名前の別の資源を消さないためである。
func (p *probe) run(principal, userID string) error {
	p.stackSet = true

	if r, err := p.c.call("", "cloudformation", "create-stack-set", flagStackSetName, p.name, "--template-body", probeTemplate,
		"--permission-model", "SERVICE_MANAGED", "--auto-deployment", "Enabled=false", "--capabilities", "CAPABILITY_IAM"); err != nil {
		p.stackSet = p.settle(r, "CreateStackSet", stackSetLabel+p.name)

		return err
	}

	trust := trustPolicy(p.partition, p.account, principal, userID)

	for _, r := range p.roles {
		if err := p.interrupted(); err != nil {
			return err
		}

		p.created = append(p.created, probeRole{suffix: r.suffix, policy: r.policy})

		if res, err := p.c.call("", "iam", "create-role", flagRoleName, p.roleName(r), "--path", probePath, "--assume-role-policy-document", trust); err != nil {
			if !p.settle(res, "CreateRole", "role "+p.roleName(r)) {
				p.created = p.created[:len(p.created)-1]
			}

			return err
		}

		if r.policy != "" {
			if err := p.c.write("iam", "put-role-policy", flagRoleName, p.roleName(r), "--policy-name", probePolicyName, "--policy-document", r.policy); err != nil {
				return err
			}
		}
	}

	var (
		results [][]result
		stop    error
	)

	for _, r := range p.roles {
		as, err := p.assume(r)
		if err != nil {
			results = append(results, nil)
			stop = err

			break
		}

		res, err := p.requests(as, r)
		results = append(results, res)

		if err != nil {
			stop = err

			break
		}

		if r.control && !slices.Equal(outcomes(res), r.want) {
			break
		}
	}

	if stop == nil {
		stop = p.interrupted()
	}

	if stop != nil {
		// 判定の表は出すが、終了の結果は止まった理由にする（aws の失敗を確認の NG の終了コードに変えない）。
		_ = p.verdict(results, stop)

		return stop
	}

	return p.verdict(results, nil)
}

// settle は、作成の要求の失敗の応答から、資源が作られうるかを返す。error code の在る応答は AWS が拒んだもので、作られない。
// 応答の無い失敗は作られたかが分からないので、片付けで待って読み直す。
func (p *probe) settle(r awsResult, operation, key string) bool {
	if errorCode(r.stderr, operation) != "" {
		return false
	}

	if p.uncertain == nil {
		p.uncertain = map[string]bool{}
	}

	p.uncertain[key] = true

	return true
}

func outcomes(res []result) []outcome {
	out := make([]outcome, len(res))
	for i, r := range res {
		out[i] = r.outcome
	}

	return out
}

// assume の引き受けの拒否は、IAM の反映の遅れを見込んで打ち直す。
func (p *probe) assume(r probeRole) (*client, error) {
	var creds struct {
		Credentials struct {
			AccessKeyID     string `json:"AccessKeyId"`
			SecretAccessKey string `json:"SecretAccessKey"`
			SessionToken    string `json:"SessionToken"`
		} `json:"Credentials"`
	}

	for i := range assumeTries {
		res, err := p.c.call("", "sts", "assume-role", "--role-arn", p.roleArn(r), "--role-session-name", probePrefix+"-probe", "--duration-seconds", "900")
		if err == nil {
			if json.Unmarshal(res.stdout, &creds) != nil || creds.Credentials.AccessKeyID == "" || creds.Credentials.SecretAccessKey == "" || creds.Credentials.SessionToken == "" {
				return nil, xerrors.Wrap(errAWSResponse, "aws sts assume-role: 資格情報を読めません")
			}

			env := []string{
				"AWS_ACCESS_KEY_ID=" + creds.Credentials.AccessKeyID,
				"AWS_SECRET_ACCESS_KEY=" + creds.Credentials.SecretAccessKey,
				"AWS_SESSION_TOKEN=" + creds.Credentials.SessionToken,
			}

			return &client{aws: p.o.awsAs(env), region: p.o.region, writes: []string{"cloudformation update-stack-instances"}}, nil
		}

		if errorCode(res.stderr, "AssumeRole") != "AccessDenied" || i == assumeTries-1 {
			return nil, err
		}

		if err := p.wait(assumeInterval); err != nil {
			return nil, err
		}
	}

	return nil, xerrors.Wrap(errAWSFailed, "aws sts assume-role")
}

func (p *probe) request(as *client, rc regionCase) (result, error) {
	if err := p.interrupted(); err != nil {
		return result{}, err
	}

	args := append([]string{"cloudformation", "update-stack-instances", flagStackSetName, p.name,
		"--deployment-targets", `{"OrganizationalUnitIds":["` + p.ou + `"]}`, "--regions"}, rc.regions...)

	// 失敗は分類する。aws を起動できなかったときだけ classify がエラーを返す。
	r, _ := as.call("", args...)

	res, err := classify(r)
	if err != nil {
		return result{}, err
	}

	if res.opID != "" {
		status, err := p.waitOperation(res.opID)
		if err != nil {
			return result{}, err
		}

		if !slices.Contains(terminalStates, status) {
			return result{outcome: undetermined, detail: "受理した操作の状態を読めません"}, nil
		}

		res.detail += "、操作は " + status
	}

	return res, nil
}

// requests は、A と C・T の拒否を、IAM の反映の遅れと分けるために打ち直す。途中で止まれば、それまでの結果も返す。
func (p *probe) requests(as *client, r probeRole) ([]result, error) {
	var out []result

	for _, rc := range regionCases(p.o.region) {
		res, err := p.request(as, rc)
		if err != nil {
			return out, err
		}

		switch {
		case r.suffix == "a":
			for i := 1; i < allowTries && res.outcome == denied; i++ {
				if err := p.wait(allowInterval); err != nil {
					return out, err
				}

				if res, err = p.request(as, rc); err != nil {
					return out, err
				}
			}
		case r.typeDenial && res.outcome == denied:
			if err := p.wait(recheckWait); err != nil {
				return out, err
			}

			again, err := p.request(as, rc)
			if err != nil {
				return out, err
			}

			if again.outcome != denied || again.resource != res.resource {
				res = result{outcome: undetermined, detail: "打ち直しで " + again.outcome.String() + "（" + again.detail + "）" + deniedResource(again) + " に変わりました（IAM の反映の遅れの疑い）"}
			}
		}

		out = append(out, res)
	}

	return out, nil
}

// waitOperation は、受理した操作の終わりの状態を返す。読めない状態はそのまま返し、呼び出し元が判定不能にする。
func (p *probe) waitOperation(id string) (string, error) {
	for range operationTries {
		var op struct {
			StackSetOperation struct {
				Status string `json:"Status"`
			} `json:"StackSetOperation"`
		}

		if err := p.c.read(&op, "cloudformation", "describe-stack-set-operation", flagStackSetName, p.name, "--operation-id", id); err != nil {
			return "", err
		}

		if !slices.Contains(busy, op.StackSetOperation.Status) {
			return op.StackSetOperation.Status, nil
		}

		if err := p.wait(operationPoll); err != nil {
			return "", err
		}
	}

	return "", xerrors.Wrap(errAWSResponse, "StackSet の操作が終わりません")
}

// verdict は、stop が nil でなければ、途中で止まった role と、その後の打たなかった role も NG の行に出す。
func (p *probe) verdict(results [][]result, stop error) error {
	r := newReport(p.w, "判定: UpdateStackInstances の regions の認可（ADR-0702 決定27 の認可の実測）")
	cases := regionCases(p.o.region)
	reason := "対照（D0・A）が期待と違うので、"

	if stop != nil {
		reason = "途中で止まったので、"
	}

	for i, role := range p.roles {
		rows, ran := rowsAt(results, i)
		if !ran {
			r.ng(reason + role.label + " は打っていません")

			continue
		}

		for j, res := range rows {
			ok := res.outcome == role.want[j]
			if ok && res.outcome == denied && role.typeDenial {
				ok = resourceKind(res.resource) == "type"
			}

			want := role.want[j].String()
			if role.want[j] == denied && role.typeDenial {
				want += "（resource の型 type）"
			}

			r.check(ok, fmt.Sprintf("%s・%s: %s（%s）%s。期待は%s", role.label, cases[j].label, res.outcome, res.detail, deniedResource(res), want))
		}

		if len(rows) < len(cases) {
			r.ng(role.label + " は途中で止まりました")
		}
	}

	return r.result()
}

// rowsAt は、i 番目の role の結果と、その role を打ったか。
func rowsAt(results [][]result, i int) ([]result, bool) {
	if i < 0 || i >= len(results) {
		return nil, false
	}

	return results[i], true
}

func deniedResource(res result) string {
	if res.outcome != denied {
		return ""
	}

	return fmt.Sprintf("、resource の型 %s（%s）", resourceKind(res.resource), res.resource)
}

// cleanup は、中断のシグナルを預かったまま行う。「既に無い」は消えたとみなす。消した後の一覧は結果整合なので、この起動の
// 資源が見えれば消し直して読み直し、作られたかが分からない資源があれば、一覧が空でも待って読み直す。ほかの起動の資源は消さない。
func (p *probe) cleanup() error {
	failed := map[string]error{}

	if p.stackSet {
		p.deleteStackSet(failed)
	}

	for _, r := range p.created {
		p.deleteRole(p.roleName(r), failed)
	}

	names, err := p.ownLeftovers()
	for i := 1; i < cleanupTries && err == nil && (len(names) > 0 || len(p.uncertain) > 0); i++ {
		for _, n := range names {
			delete(p.uncertain, n)

			if kind, name, _ := strings.Cut(n, " "); kind == "role" {
				p.deleteRole(name, failed)
			} else {
				p.deleteStackSet(failed)
			}
		}

		p.o.sleep(cleanupPoll)
		names, err = p.ownLeftovers()
	}

	errs := slices.Collect(maps.Values(failed))
	unknown := ""

	if len(p.uncertain) > 0 {
		unknown = "。作られたかを確かめられていない資源: " + strings.Join(slices.Sorted(maps.Keys(p.uncertain)), "・") + "（後でもう一度読み、在れば消してください）"
	}

	switch {
	case err != nil:
		errs = append(errs, err)

		fmt.Fprintf(p.w, "# 片付け: ❌ 残りを読み直せません（%s で始まる role と StackSet を読んでから消してください）%s\n", p.name, unknown)
	case len(names) > 0:
		fmt.Fprintf(p.w, "# 片付け: ❌ 残り %d: %s%s\n", len(names), strings.Join(names, "・"), unknown)
	case len(errs) > 0:
		fmt.Fprintf(p.w, "# 片付け: ❌ 削除に失敗した操作があります（残りは 0 と読めました）%s\n", unknown)
	case unknown != "":
		fmt.Fprintf(p.w, "# 片付け: ❌ 残り 0%s\n", unknown)
	default:
		fmt.Fprintln(p.w, "# 片付け: 残り 0")
	}

	if len(errs) > 0 || len(names) > 0 || len(p.uncertain) > 0 {
		return xerrors.Join(append([]error{errProbeCleanup}, errs...)...)
	}

	return nil
}

// ownLeftovers は、この起動が作った（作ったかが分からないものを含む）role と StackSet の残り。作成を拒まれた名前は含めない。
// 同じ名前の、ほかの起動の資源を消さないためである。
func (p *probe) ownLeftovers() ([]string, error) {
	names, err := p.leftovers()
	if err != nil {
		return nil, err
	}

	own := map[string]bool{}
	if p.stackSet {
		own[stackSetLabel+p.name] = true
	}

	for _, r := range p.created {
		own["role "+p.roleName(r)] = true
	}

	return slices.DeleteFunc(names, func(n string) bool { return !own[n] }), nil
}

// deleteRole は、role の inline policy と role を消す。失敗は failed に名前ごとに残し、成功か「既に無い」で消す。
func (p *probe) deleteRole(name string, failed map[string]error) {
	if err := p.remove("DeleteRolePolicy", "iam", "delete-role-policy", flagRoleName, name, "--policy-name", probePolicyName); err != nil {
		failed["role "+name] = err

		return
	}

	if err := p.remove("DeleteRole", "iam", "delete-role", flagRoleName, name); err != nil {
		failed["role "+name] = err

		return
	}

	delete(failed, "role "+name)
}

func (p *probe) deleteStackSet(failed map[string]error) {
	key := stackSetLabel + p.name

	err := p.waitIdle()
	if err == nil {
		err = p.remove("DeleteStackSet", "cloudformation", "delete-stack-set", flagStackSetName, p.name)
	}

	if err != nil {
		failed[key] = err

		return
	}

	delete(failed, key)
}

// remove は、削除の要求を打つ。「既に無い」の error code は成功とみなす。
func (p *probe) remove(operation string, args ...string) error {
	r, err := p.c.call("", args...)
	if err != nil && slices.Contains(goneCodes, errorCode(r.stderr, operation)) {
		return nil
	}

	return err
}

// waitIdle は片付けの中で使うので、中断のシグナルで待ちを打ち切らない。StackSet が無ければ待たない。
func (p *probe) waitIdle() error {
	for range operationTries {
		var ops struct {
			Summaries *[]struct {
				Status string `json:"Status"`
			} `json:"Summaries"`
		}

		r, err := p.c.call("", "cloudformation", "list-stack-set-operations", flagStackSetName, p.name)
		if err != nil {
			if errorCode(r.stderr, "ListStackSetOperations") == "StackSetNotFoundException" {
				return nil
			}

			return err
		}

		if b := bytes.TrimSpace(r.stdout); len(b) == 0 || b[0] != '{' || json.Unmarshal(b, &ops) != nil || ops.Summaries == nil {
			return xerrors.Wrap(errAWSResponse, "aws cloudformation list-stack-set-operations: 応答を読めません")
		}

		idle := true

		for _, op := range *ops.Summaries {
			switch {
			case slices.Contains(busy, op.Status):
				idle = false
			case !slices.Contains(terminalStates, op.Status):
				return xerrors.Wrap(errAWSResponse, "aws cloudformation list-stack-set-operations: 操作の状態を読めません")
			}
		}

		if idle {
			return nil
		}

		p.o.sleep(operationPoll)
	}

	return xerrors.Wrap(errAWSResponse, "StackSet の操作が終わりません")
}
