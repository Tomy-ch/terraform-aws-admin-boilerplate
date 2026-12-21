package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// stack-instance-region-probe は、管理アカウントの apply-identity の role の、stack instance の操作の文
// （usecases/deployment-identity/internal/github-oidc/policies.tf の ManageMemberRoleStackInstances と
// LimitMemberRoleStackInstanceRegions）が、UpdateStackInstances の実際の要求で region を限るかを実測する
// （ADR-0702 決定27 の認可の実測、deployment-identity/ADR-0201 決定4）。

const (
	// probePrefix は、この入口が作る role・StackSet・inline policy の名前の接頭辞。probePath は role の path。
	probePrefix     = "g559p"
	probePath       = "/" + probePrefix + "/"
	probePolicyName = probePrefix + "-probe"
	usEast1         = "us-east-1"
	// probeTemplate は、probe の StackSet の template。本番の StackSet と同じ AWS::IAM::Role の type を持つ。instance は作らない。
	probeTemplate = `{"Resources":{"ProbeRole":{"Type":"AWS::IAM::Role","Properties":{"AssumeRolePolicyDocument":{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Principal":{"AWS":"*"},"Action":"sts:AssumeRole"}]}}}}}`

	// 待ちの回数と間隔。IAM の反映と StackSet の操作の終わりを待つ。
	assumeTries    = 12
	assumeInterval = 5 * time.Second
	allowTries     = 6
	allowInterval  = 10 * time.Second
	recheckWait    = 15 * time.Second
	operationTries = 60
	operationPoll  = 5 * time.Second
)

var (
	// stackInstanceProbeWrites は、この入口が起動する書き込みの閉じた一覧（ADR-0702 決定27）。
	stackInstanceProbeWrites = []string{
		"cloudformation create-stack-set", "iam create-role", "iam put-role-policy", "sts assume-role",
		"cloudformation update-stack-instances", "cloudformation delete-stack-set", "iam delete-role-policy", "iam delete-role",
	}

	errProbeCleanup = xerrors.New("作ったものを消し切れませんでした。出力の名前の role と StackSet を、同じ profile で消してください")

	errCodePattern     = regexp.MustCompile(`\(([A-Za-z]+)\) when calling`)
	resourcePattern    = regexp.MustCompile(`on resource: (\S+)`)
	probeIDPatterns    = []*regexp.Regexp{regexp.MustCompile(`\bou-[a-z0-9]{4,32}-[a-z0-9]{8,32}\b`), regexp.MustCompile(`\br-[a-z0-9]{4,32}\b`), regexp.MustCompile(`\bo-[a-z0-9]{10,32}\b`)}
	probeIDReplacement = []string{"<ou>", "<root>", "<org>"}
	// passCodes は、認可を通った後の検証の失敗を示す error code（UpdateStackInstances の API Reference の Errors と共通の ValidationError）。
	passCodes = []string{"ValidationError", "StackInstanceNotFoundException", "InvalidOperationException"}
	busy      = []string{"RUNNING", "QUEUED", "STOPPING"}
)

// outcome は、1つの要求の結果の分類。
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

// result は、1つの要求の結果。resource は拒否の errorMessage の resource（伏せた形）、detail は error code か operation。
type result struct {
	outcome  outcome
	resource string
	detail   string
	opID     string
}

// regionCase は、要求の regions の1通り。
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

// probeRole は、使い捨ての role の1つ。policy が空なら inline policy を付けない。want は regions の通りごとの期待。
type probeRole struct {
	suffix string
	label  string
	policy string
	want   []outcome
}

// probe は、1回の起動の状態。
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
	roles     []probeRole
	created   []probeRole
}

func (p *probe) roleName(r probeRole) string { return p.name + "-" + r.suffix }

func (p *probe) roleArn(r probeRole) string {
	return fmt.Sprintf("arn:%s:iam::%s:role%s%s", p.partition, p.account, probePath, p.roleName(r))
}

// targetPolicy は、本番の2つの文の写し。違いは StackSet の名前を probe の StackSet にすることだけ。
func targetPolicy(partition, account, region, stackSet string) string {
	actions := []string{"cloudformation:CreateStackInstances", "cloudformation:UpdateStackInstances"}
	doc := map[string]any{
		"Version": "2012-10-17",
		"Statement": []map[string]any{
			{
				"Sid": "ManageMemberRoleStackInstances", "Effect": "Allow", "Action": actions,
				"Resource": []string{
					fmt.Sprintf("arn:%s:cloudformation:%s:%s:stackset/%s:*", partition, region, account, stackSet),
					fmt.Sprintf("arn:%s:cloudformation::%s:stackset-target/%s:*", partition, account, stackSet),
				},
			},
			{
				"Sid": "LimitMemberRoleStackInstanceRegions", "Effect": "Allow", "Action": actions,
				"Resource": []string{fmt.Sprintf("arn:%s:cloudformation:%s::type/resource/AWS-IAM-Role", partition, region)},
				"Condition": map[string]any{
					"ForAllValues:StringEquals": map[string]any{"cloudformation:TargetRegion": region},
					"Null":                      map[string]any{"cloudformation:TargetRegion": "false"},
				},
			},
		},
	}

	return mustJSON(doc)
}

// allowPolicy は、許す側の対照。同じ Action を条件なしで許す。
func allowPolicy() string {
	return mustJSON(map[string]any{
		"Version": "2012-10-17",
		"Statement": []map[string]any{{
			"Sid": "AllowControl", "Effect": "Allow",
			"Action":   []string{"cloudformation:CreateStackInstances", "cloudformation:UpdateStackInstances"},
			"Resource": "*",
		}},
	})
}

// trustPolicy は、呼び出し元の主体（principal）だけが引き受けられる信頼の文書。
func trustPolicy(partition, account, principal string) string {
	return mustJSON(map[string]any{
		"Version": "2012-10-17",
		"Statement": []map[string]any{{
			"Effect": "Allow", "Principal": map[string]any{"AWS": fmt.Sprintf("arn:%s:iam::%s:root", partition, account)},
			"Action":    "sts:AssumeRole",
			"Condition": map[string]any{"ArnEquals": map[string]any{"aws:PrincipalArn": principal}},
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

// probeOU は、Root の ID から、存在しない OU の ID の形の値を組む。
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

// classify は、aws の1回の結果を分類する。aws を起動できなかったときだけエラーを返す。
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

	m := errCodePattern.FindStringSubmatch(r.stderr)
	if m == nil {
		return result{outcome: undetermined, detail: "error code を読めません"}, nil
	}

	code := m[1]

	switch {
	case code == "AccessDenied" || code == "AccessDeniedException":
		res := result{outcome: denied, detail: code}
		if rm := resourcePattern.FindStringSubmatch(r.stderr); rm != nil {
			res.resource = maskProbeIDs(rm[1])
		}

		return res, nil
	case slices.Contains(passCodes, code):
		return result{outcome: passed, detail: code}, nil
	default:
		return result{outcome: undetermined, detail: code}, nil
	}
}

// operationID は、受理の応答の OperationId。読めなければ空。
func operationID(stdout []byte) string {
	var resp struct {
		OperationID string `json:"OperationId"`
	}

	if json.Unmarshal(stdout, &resp) != nil {
		return ""
	}

	return resp.OperationID
}

// resourceKind は、拒否の resource の型の欄。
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
	p := &probe{o: o, c: c, w: t.out, name: fmt.Sprintf("%s%d", probePrefix, o.now().Unix())}

	principal, err := p.preconditions()
	if err != nil {
		return err
	}

	p.roles = []probeRole{
		{suffix: "d0", label: "D0（権限なし）", want: []outcome{denied, denied, denied}},
		{suffix: "a", label: "A（条件なしで許す）", policy: allowPolicy(), want: []outcome{passed, passed, passed}},
		{suffix: "t", label: "T（本番の文の写し）", policy: targetPolicy(p.partition, p.account, o.region, p.name), want: []outcome{passed, denied, denied}},
	}

	fmt.Fprintf(p.w, "# 作るもの: StackSet %s（SERVICE_MANAGED・instance なし）、role %s・%s・%s（path %s）\n",
		p.name, p.roleName(p.roles[0]), p.roleName(p.roles[1]), p.roleName(p.roles[2]), probePath)
	fmt.Fprintf(p.w, "# 打つ要求: 3つの role で、存在しない OU を指す UpdateStackInstances を regions の3通り（provider の region %s だけ・us-east-1 だけ・両方）\n", o.region)
	fmt.Fprintln(p.w, "# 終われば、中断しても、作ったものを消して読み直します")

	if err := t.confirm(o.project); err != nil {
		return err
	}

	p.sigs = make(chan os.Signal, 1)
	defer t.notify.start(p.sigs)()

	defer func() { err = xerrors.Join(err, p.cleanup()) }()

	return p.run(principal)
}

// preconditions は、書く前の読み取り（ADR-0702 決定27）。呼び出し元の主体の ARN を返す。
func (p *probe) preconditions() (string, error) {
	if p.o.region == usEast1 {
		return "", xerrors.Wrap(errPrecondition, "provider の region が us-east-1 なので、regions の3通りを分けられません")
	}

	var caller struct {
		Account string `json:"Account"`
		Arn     string `json:"Arn"`
	}

	if err := p.c.read(&caller, "sts", "get-caller-identity"); err != nil {
		return "", err
	}

	parts := strings.SplitN(caller.Arn, ":", 6)
	if len(parts) != 6 || caller.Account == "" {
		return "", xerrors.Wrap(errAWSResponse, "呼び出し元の ARN を読めません")
	}

	p.partition, p.account = parts[1], caller.Account
	if p.partition != "aws" {
		return "", xerrors.Wrap(errPrecondition, "us-east-1 の通りを組めるのは aws の partition だけです")
	}

	principal, err := p.principal(parts[5])
	if err != nil {
		return "", err
	}

	if err := p.noLeftovers(); err != nil {
		return "", err
	}

	var roots struct {
		Roots []struct {
			ID string `json:"Id"`
		} `json:"Roots"`
	}

	if err := p.c.read(&roots, "organizations", "list-roots"); err != nil {
		return "", err
	}

	if len(roots.Roots) != 1 {
		return "", xerrors.Wrap(errAWSResponse, "組織の Root がちょうど1つではありません")
	}

	p.ou = probeOU(roots.Roots[0].ID, p.o.now())

	var ou map[string]any

	found, err := p.c.readOptional("OrganizationalUnitNotFoundException", &ou, "organizations", "describe-organizational-unit", "--organizational-unit-id", p.ou)
	if err != nil {
		return "", err
	}

	if found {
		return "", xerrors.Wrap(errPrecondition, "要求に使う OU の ID が在ります（要求が何も変えない前提が崩れています）")
	}

	return principal, nil
}

// principal は、信頼の文書に名指す呼び出し元の主体の ARN。role のセッションなら、path を含む role の ARN を読む。
func (p *probe) principal(resource string) (string, error) {
	switch {
	case resource == "root":
		return "", xerrors.Wrap(errPrecondition, "root の資格情報では role を引き受けられません")
	case strings.HasPrefix(resource, "user/"):
		return fmt.Sprintf("arn:%s:iam::%s:%s", p.partition, p.account, resource), nil
	case strings.HasPrefix(resource, "assumed-role/"):
		name, _, _ := strings.Cut(strings.TrimPrefix(resource, "assumed-role/"), "/")

		var role struct {
			Role struct {
				Arn string `json:"Arn"`
			} `json:"Role"`
		}

		if err := p.c.read(&role, "iam", "get-role", "--role-name", name); err != nil {
			return "", err
		}

		if role.Role.Arn == "" {
			return "", xerrors.Wrap(errAWSResponse, "呼び出し元の role の ARN を読めません")
		}

		return role.Role.Arn, nil
	default:
		return "", xerrors.Wrap(errPrecondition, "呼び出し元が role のセッションでも IAM user でもありません")
	}
}

// leftovers は、接頭辞の role と ACTIVE の StackSet の名前。
func (p *probe) leftovers() ([]string, error) {
	var roles struct {
		Roles []struct {
			RoleName string `json:"RoleName"`
		} `json:"Roles"`
	}

	if err := p.c.read(&roles, "iam", "list-roles", "--path-prefix", probePath); err != nil {
		return nil, err
	}

	var sets struct {
		Summaries []struct {
			StackSetName string `json:"StackSetName"`
		} `json:"Summaries"`
	}

	if err := p.c.read(&sets, "cloudformation", "list-stack-sets", "--status", "ACTIVE"); err != nil {
		return nil, err
	}

	var names []string

	for _, r := range roles.Roles {
		names = append(names, "role "+r.RoleName)
	}

	for _, s := range sets.Summaries {
		if strings.HasPrefix(s.StackSetName, probePrefix) {
			names = append(names, "StackSet "+s.StackSetName)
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

func (p *probe) run(principal string) error {
	if err := p.c.write("cloudformation", "create-stack-set", "--stack-set-name", p.name, "--template-body", probeTemplate,
		"--permission-model", "SERVICE_MANAGED", "--auto-deployment", "Enabled=false", "--capabilities", "CAPABILITY_IAM"); err != nil {
		return err
	}

	p.stackSet = true
	trust := trustPolicy(p.partition, p.account, principal)

	for _, r := range p.roles {
		if err := p.interrupted(); err != nil {
			return err
		}

		if err := p.c.write("iam", "create-role", "--role-name", p.roleName(r), "--path", probePath, "--assume-role-policy-document", trust); err != nil {
			return err
		}

		p.created = append(p.created, probeRole{suffix: r.suffix})

		if r.policy != "" {
			if err := p.c.write("iam", "put-role-policy", "--role-name", p.roleName(r), "--policy-name", probePolicyName, "--policy-document", r.policy); err != nil {
				return err
			}

			p.created[len(p.created)-1].policy = r.policy
		}
	}

	results := make([][]result, len(p.roles))

	for i, r := range p.roles {
		as, err := p.assume(r)
		if err != nil {
			return err
		}

		if results[i], err = p.requests(as, r); err != nil {
			return err
		}
	}

	return p.verdict(results)
}

// assume は、role を引き受け、その資格情報の client を返す。引き受けの拒否は IAM の反映を待って打ち直す。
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

		if !xerrors.Is(err, errAWSFailed) || !strings.Contains(err.Error(), "AccessDenied") || i == assumeTries-1 {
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

	args := append([]string{"cloudformation", "update-stack-instances", "--stack-set-name", p.name,
		"--deployment-targets", `{"OrganizationalUnitIds":["` + p.ou + `"]}`, "--regions"}, rc.regions...)

	// 失敗は分類する。aws を起動できなかったときだけ classify がエラーを返す。
	r, _ := as.call("", args...)

	res, err := classify(r)
	if err != nil {
		return result{}, err
	}

	if res.opID != "" {
		if err := p.waitOperation(res.opID); err != nil {
			return result{}, err
		}
	}

	return res, nil
}

// requests は、role の3通りの要求を打つ。A の拒否は反映を待って打ち直し、T の拒否は待ってから1回打ち直して、違えば判定不能にする。
func (p *probe) requests(as *client, r probeRole) ([]result, error) {
	var out []result

	for _, rc := range regionCases(p.o.region) {
		res, err := p.request(as, rc)
		if err != nil {
			return nil, err
		}

		switch r.suffix {
		case "a":
			for i := 1; i < allowTries && res.outcome == denied; i++ {
				if err := p.wait(allowInterval); err != nil {
					return nil, err
				}

				if res, err = p.request(as, rc); err != nil {
					return nil, err
				}
			}
		case "t":
			if res.outcome == denied {
				if err := p.wait(recheckWait); err != nil {
					return nil, err
				}

				again, err := p.request(as, rc)
				if err != nil {
					return nil, err
				}

				if again.outcome != denied {
					res = result{outcome: undetermined, detail: "打ち直しで " + again.outcome.String() + " に変わりました（IAM の反映の遅れの疑い）"}
				}
			}
		}

		out = append(out, res)
	}

	return out, nil
}

func (p *probe) waitOperation(id string) error {
	for range operationTries {
		var op struct {
			StackSetOperation struct {
				Status string `json:"Status"`
			} `json:"StackSetOperation"`
		}

		if err := p.c.read(&op, "cloudformation", "describe-stack-set-operation", "--stack-set-name", p.name, "--operation-id", id); err != nil {
			return err
		}

		if !slices.Contains(busy, op.StackSetOperation.Status) {
			return nil
		}

		if err := p.wait(operationPoll); err != nil {
			return err
		}
	}

	return xerrors.Wrap(errAWSResponse, "StackSet の操作が終わりません")
}

func (p *probe) verdict(results [][]result) error {
	r := newReport(p.w, "UpdateStackInstances の regions の認可（ADR-0702 決定27 の認可の実測）")
	cases := regionCases(p.o.region)
	controls := true

	for i, role := range p.roles {
		if role.suffix == "t" && !controls {
			r.ng("対照（D0・A）が期待と違うので、T を判定しません")

			for j, res := range results[i] {
				fmt.Fprintf(p.w, "  情報: %s・%s: %s（%s）%s\n", role.label, cases[j].label, res.outcome, res.detail, deniedResource(res))
			}

			continue
		}

		for j, res := range results[i] {
			ok := res.outcome == role.want[j]
			if !ok && role.suffix != "t" {
				controls = false
			}

			r.check(ok, fmt.Sprintf("%s・%s: %s（%s）%s。期待は%s", role.label, cases[j].label, res.outcome, res.detail, deniedResource(res), role.want[j]))
		}
	}

	return r.result()
}

func deniedResource(res result) string {
	if res.outcome != denied {
		return ""
	}

	return fmt.Sprintf("、resource の型 %s（%s）", resourceKind(res.resource), res.resource)
}

// cleanup は、作ったものを消し、接頭辞の名前が残っていないことを読み直す。中断のシグナルは預かったまま行う。
func (p *probe) cleanup() error {
	var errs []error

	if p.stackSet {
		if err := p.waitIdle(); err != nil {
			errs = append(errs, err)
		}

		if err := p.c.write("cloudformation", "delete-stack-set", "--stack-set-name", p.name); err != nil {
			errs = append(errs, err)
		}
	}

	for _, r := range p.created {
		if r.policy != "" {
			if err := p.c.write("iam", "delete-role-policy", "--role-name", p.roleName(r), "--policy-name", probePolicyName); err != nil {
				errs = append(errs, err)
			}
		}

		if err := p.c.write("iam", "delete-role", "--role-name", p.roleName(r)); err != nil {
			errs = append(errs, err)
		}
	}

	names, err := p.leftovers()
	if err != nil {
		errs = append(errs, err)
		fmt.Fprintln(p.w, "❌ 残りを読み直せません")
	} else {
		fmt.Fprintf(p.w, "残り %d", len(names))

		if len(names) > 0 {
			fmt.Fprintf(p.w, ": %s", strings.Join(names, "・"))
		}

		fmt.Fprintln(p.w)
	}

	if len(errs) > 0 || len(names) > 0 {
		return xerrors.Join(append([]error{errProbeCleanup}, errs...)...)
	}

	return nil
}

// waitIdle は、probe の StackSet の操作が終わるのを待つ（中断のシグナルでは止めない）。
func (p *probe) waitIdle() error {
	for range operationTries {
		var ops struct {
			Summaries []struct {
				Status string `json:"Status"`
			} `json:"Summaries"`
		}

		if err := p.c.read(&ops, "cloudformation", "list-stack-set-operations", "--stack-set-name", p.name); err != nil {
			return err
		}

		if !slices.ContainsFunc(ops.Summaries, func(s struct {
			Status string `json:"Status"`
		},
		) bool {
			return slices.Contains(busy, s.Status)
		}) {
			return nil
		}

		p.o.sleep(operationPoll)
	}

	return xerrors.Wrap(errAWSResponse, "StackSet の操作が終わりません（"+strconv.Itoa(operationTries)+" 回読みました）")
}
