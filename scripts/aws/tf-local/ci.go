package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"scripts/lib/cientry"
	"scripts/lib/policyresult"
	"scripts/lib/publicdiag"
	"scripts/lib/tfoutput"
	"scripts/lib/unitresult"
	"scripts/lib/xerrors"
)

// このファイルのサブコマンドは、エラーの文が公開されるログに出るので、入力の値（アカウント ID、token、
// Bucket の key）を入れない。

// roleFormat は、usecases/deployment-identity の role 名 `<project>-<env>-ci-<役割>` の写し。
const roleFormat = "arn:aws:iam::%s:role/%s-%s-ci-%s"

// oidcAudience は、usecases/deployment-identity の OIDC provider の client_id_list の写し。
const oidcAudience = "sts.amazonaws.com"

// oidcHostSuffix は、GitHub Actions が ACTIONS_ID_TOKEN_REQUEST_URL に置く要求先の host。
const oidcHostSuffix = ".actions.githubusercontent.com"

const maxTokenSize = 16 << 10

var (
	subPattern     = regexp.MustCompile(`^repo:[^\s:]+:environment:[A-Za-z0-9_.-]+$`)
	counterPattern = regexp.MustCompile(`^[1-9][0-9]{0,19}$`) // lib/tfoutput の ValidCounter と同じ形（Test_planKey が突き合わせる）
	branchPattern  = regexp.MustCompile(`^[A-Za-z0-9_.-]+(/[A-Za-z0-9_.-]+)*$`)
	rootPattern    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	// assumeErrorPattern は、aws CLI が API のエラーを stderr に書く行。行頭の接頭辞は CLI の版で変わるので見ない。
	assumeErrorPattern = regexp.MustCompile(`An error occurred \(([A-Za-z0-9]{1,64})\) when calling the AssumeRoleWithWebIdentity operation`)

	errRole         = xerrors.New("❌ role の ARN を組めません（project・env・役割・アカウント ID のいずれかが不正です）")
	errOpsRole      = xerrors.New("❌ ops-migrate の role の資格情報は、ops-migrate だけが引き受けます")
	errOIDCToken    = xerrors.New("❌ OIDC token から sub を読めません")
	errOIDCRequest  = xerrors.New("❌ OIDC token を要求できません（job に id-token: write がありません）")
	errOIDCResponse = xerrors.New("❌ OIDC token の要求の応答から token を読めません")
	errPlanJSON     = xerrors.New("❌ plan の JSON を解釈できません")
	errPlanEmpty    = xerrors.New("❌ plan の JSON に resource の変更が1件もありません。検査の対象が0件です")
	errPlanErrored  = xerrors.New("❌ plan はエラーで終わっています")
	errPlanFailed   = xerrors.New("❌ plan が失敗しました（終了コード 1）")
	errPlanExitCode = xerrors.New("❌ plan の終了コードは 0 か 2 です")
	errPlanMismatch = xerrors.New("❌ plan の終了コードと JSON の変更の有無が食い違います")
	errPlanKey      = xerrors.New("❌ plan の出力の key を組めません")
	errPlanList     = xerrors.New("❌ 変わる resource の一覧の件数が、terraform の change_summary と食い違います")
	errApplyKey     = xerrors.New("❌ apply の出力の key を組めません")
	errApplyFailed  = xerrors.New("❌ apply が失敗しました")
	errApplyTimeout = xerrors.New("❌ apply を打ち切りました（timeout）")
	errDigest       = xerrors.New("❌ SHA-256 を計算するファイルを読めません")

	errAssumeSucceeded  = xerrors.New("❌ 拒否されるべき role の assume が通りました")
	errAssumeNotDenied  = xerrors.New("❌ role の assume が、AccessDenied ではない理由で失敗しました")
	errAssumeUnreadable = xerrors.New("❌ assume の失敗から、STS のエラーを1つに読めません")

	errPolicyJSON  = policyresult.ErrJSON
	errPolicyEmpty = policyresult.ErrEmpty
	errPolicyCount = policyresult.ErrCount
	errPolicyRules = policyresult.ErrRules
)

func roleARN(project, env, role, account string) (string, error) {
	if !tokenPattern.MatchString(project) || !cientry.ValidEnv(env) ||
		!slices.Contains(cientry.RolesFor(env), role) || !accountPattern.MatchString(account) {
		return "", errRole
	}

	return fmt.Sprintf(roleFormat, account, project, env, role), nil
}

// assumeDenied は、失敗した `aws sts assume-role-with-web-identity` の stderr から、拒否が AccessDenied で
// あることを確かめます。接続の失敗や token の不正は拒否ではないので、エラーの行がちょうど1つで、その Code が
// AccessDenied のときだけ成功します。stderr の全文はアカウント ID を含みうるので、文には Code だけを入れる。
func assumeDenied(role string, stderr []byte) (string, error) {
	matches := assumeErrorPattern.FindAllSubmatch(stderr, -1)
	if len(matches) != 1 {
		return "", xerrors.Wrapf(errAssumeUnreadable, "%s の role", role)
	}

	if code := string(matches[0][1]); code != "AccessDenied" {
		return "", xerrors.Wrapf(errAssumeNotDenied, "%s の role（%s）", role, code)
	}

	return fmt.Sprintf("✅ %s の role の assume は拒否されました（AccessDenied）", role), nil
}

// oidcURL は、GitHub Actions が渡す OIDC token の要求先に STS 向けの audience を付けて返します。
func oidcURL(environ []string) (string, error) {
	var request, bearer string

	for _, kv := range environ {
		if v, ok := strings.CutPrefix(kv, "ACTIONS_ID_TOKEN_REQUEST_URL="); ok {
			request = v
		}

		if v, ok := strings.CutPrefix(kv, "ACTIONS_ID_TOKEN_REQUEST_TOKEN="); ok {
			bearer = v
		}
	}

	if request == "" || bearer == "" {
		return "", errOIDCRequest
	}

	// bearer は audience を問わず token を発行させられるので、GitHub の要求先の外へ送らない。
	u, err := url.Parse(request)
	if err != nil || u.Scheme != "https" || u.User != nil || !strings.HasSuffix(u.Hostname(), oidcHostSuffix) || u.Hostname() == oidcHostSuffix {
		return "", xerrors.Wrap(errOIDCRequest, "要求先が GitHub Actions の https の URL ではありません")
	}

	q := u.Query()
	q.Set("audience", oidcAudience)
	u.RawQuery = q.Encode()

	return u.String(), nil
}

// oidcToken は、OIDC token の要求の応答 `{"value": "<JWT>"}` から token を返します。JWT の形でなければ失敗します。
func oidcToken(raw []byte) (string, error) {
	var resp struct {
		Value string `json:"value"`
	}

	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", xerrors.Wrap(errOIDCResponse, "応答が JSON ではありません")
	}

	parts := strings.Split(resp.Value, ".")
	if len(resp.Value) > maxTokenSize || len(parts) != 3 || slices.Contains(parts, "") || strings.ContainsAny(resp.Value, " \t\r\n") {
		return "", xerrors.Wrap(errOIDCResponse, "value が JWT の形ではありません")
	}

	return resp.Value, nil
}

// oidcSub は、GitHub Actions の OIDC token（JWT）の payload の sub を返します。署名は検証しない
// —— 値は公開ログへの表示用で、信頼の判断は AWS の STS が行う。
func oidcSub(raw string) (string, error) {
	token := strings.TrimSpace(raw)
	if token == "" || len(token) > maxTokenSize {
		return "", xerrors.Wrap(errOIDCToken, "token が空か、大きすぎます")
	}

	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", xerrors.Wrap(errOIDCToken, "JWT の形ではありません")
	}

	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return "", xerrors.Wrap(errOIDCToken, "payload が base64url ではありません")
	}

	var claims struct {
		Sub string `json:"sub"`
	}

	if err := json.Unmarshal(payload, &claims); err != nil {
		return "", xerrors.Wrap(errOIDCToken, "payload が JSON ではありません")
	}

	if !subPattern.MatchString(claims.Sub) {
		return "", xerrors.Wrap(errOIDCToken, "sub が environment 形式ではありません")
	}

	return claims.Sub, nil
}

type planJSON struct {
	FormatVersion   string           `json:"format_version"`
	Errored         bool             `json:"errored"`
	ResourceChanges []resourceChange `json:"resource_changes"`
	OutputChanges   map[string]struct {
		Actions []string `json:"actions"`
	} `json:"output_changes"`
}

type resourceChange struct {
	Address         string `json:"address"`
	PreviousAddress string `json:"previous_address"`
	Change          struct {
		Actions   []string        `json:"actions"`
		Importing json.RawMessage `json:"importing"`
	} `json:"change"`
}

type planCounts struct {
	importing, add, change, destroy, read, forget, move, outputs int
}

func (c planCounts) changed() bool {
	return c != planCounts{}
}

func (c planCounts) String() string {
	if !c.changed() {
		return "No changes."
	}

	var b strings.Builder

	fmt.Fprintf(&b, "Plan: %d to import, %d to add, %d to change, %d to destroy.", c.importing, c.add, c.change, c.destroy)

	for _, extra := range []struct {
		n    int
		what string
	}{{c.read, "to read"}, {c.forget, "to forget"}, {c.move, "to move"}, {c.outputs, "output changes"}} {
		if extra.n > 0 {
			fmt.Fprintf(&b, " %d %s.", extra.n, extra.what)
		}
	}

	return b.String()
}

// planSummary は、`terraform plan -detailed-exitcode` の終了コードと `terraform show -json` の変更を
// 独立に数え、食い違えば失敗します。どちらか一方だけでは、plan の失敗と「変更なし」を取り違えうるためです。
func planSummary(exitCode string, data []byte) (string, error) {
	if exitCode != "0" && exitCode != "2" {
		return "", errPlanExitCode
	}

	var p planJSON
	if err := json.Unmarshal(data, &p); err != nil || p.FormatVersion == "" {
		return "", errPlanJSON
	}

	if p.Errored {
		return "", errPlanErrored
	}

	if len(p.ResourceChanges) == 0 {
		return "", errPlanEmpty
	}

	c, err := countChanges(p)
	if err != nil {
		return "", err
	}

	if c.changed() != (exitCode == "2") {
		return "", xerrors.Wrap(errPlanMismatch, "終了コード "+exitCode+"、JSON "+c.String())
	}

	return c.String(), nil
}

func countChanges(p planJSON) (planCounts, error) {
	var c planCounts

	for _, rc := range p.ResourceChanges {
		if len(rc.Change.Importing) > 0 && string(rc.Change.Importing) != "null" {
			c.importing++
		}

		if rc.PreviousAddress != "" && rc.PreviousAddress != rc.Address {
			c.move++
		}

		switch strings.Join(rc.Change.Actions, ",") {
		case "no-op":
		case "create":
			c.add++
		case "update":
			c.change++
		case "delete":
			c.destroy++
		case "delete,create", "create,delete":
			c.add++
			c.destroy++
		case "read":
			c.read++
		case "forget":
			c.forget++
		default:
			return planCounts{}, xerrors.Wrap(errPlanJSON, "知らない actions: "+strconv.Quote(strings.Join(rc.Change.Actions, ",")))
		}
	}

	for _, oc := range p.OutputChanges {
		if !slices.Equal(oc.Actions, []string{"no-op"}) {
			c.outputs++
		}
	}

	return c, nil
}

// planChanges は、`terraform show -json` の resource_changes から、変わる resource の address と操作の一覧を作ります。
// 一覧の件数は plan の stream の change_summary と突き合わせ、食い違えば失敗します（ADR-0702 決定15）。
// 値を読まない型で受けるので、属性の値は一覧に入らない。address の key は許可の文法に当たるものだけを残す
// （publicdiag.MaskAddress）。
func planChanges(data []byte, stream streamDiag) ([]string, error) {
	var p struct {
		ResourceChanges []resourceChange `json:"resource_changes"`
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, errPlanJSON
	}

	var (
		lines  []string
		counts [4]int // import・add・change・destroy
	)

	for _, rc := range p.ResourceChanges {
		var ops []string

		if len(rc.Change.Importing) > 0 && string(rc.Change.Importing) != "null" {
			ops = append(ops, "import")
			counts[0]++
		}

		address := publicdiag.MaskAddress(rc.Address, addressKey)
		if rc.PreviousAddress != "" && rc.PreviousAddress != rc.Address {
			ops = append(ops, "move")
			address = publicdiag.MaskAddress(rc.PreviousAddress, addressKey) + " -> " + address
		}

		switch strings.Join(rc.Change.Actions, ",") {
		case "no-op":
		case "create":
			ops = append(ops, "create")
			counts[1]++
		case "update":
			ops = append(ops, "update")
			counts[2]++
		case "delete":
			ops = append(ops, "delete")
			counts[3]++
		case "delete,create", "create,delete":
			ops = append(ops, "replace")
			counts[1]++
			counts[3]++
		case "read":
			ops = append(ops, "read")
		case "forget":
			ops = append(ops, "forget")
		default:
			return nil, xerrors.Wrap(errPlanJSON, "知らない actions")
		}

		if len(ops) > 0 {
			lines = append(lines, strings.Join(ops, "+")+" "+address)
		}
	}

	want, err := changeSummary(stream)
	if err != nil {
		return nil, err
	}

	if counts != want {
		return nil, xerrors.Wrap(errPlanList, fmt.Sprintf("一覧 %v、change_summary %v（import・add・change・remove）", counts, want))
	}

	return lines, nil
}

// planKey は、plan の出力を置く object の key を返します。Pull Request の plan は `pr/`、保護ブランチの
// plan は `branch/` の下に置く —— plan の role が書けるのはこの2つの接頭辞だけである
// （usecases/deployment-identity/internal/github-oidc/policies.tf）。
func planKey(pr, branch, runID, attempt, root string) (string, error) {
	if !counterPattern.MatchString(runID) || !counterPattern.MatchString(attempt) || !rootPattern.MatchString(root) {
		return "", xerrors.Wrap(errPlanKey, "run・attempt・root のいずれかが不正です")
	}

	name := tfoutput.ObjectName(runID, attempt, root)

	switch {
	case pr != "" && branch == "":
		if !counterPattern.MatchString(pr) {
			return "", xerrors.Wrap(errPlanKey, "Pull Request の番号が不正です")
		}

		return tfoutput.PrefixPR + pr + "/" + name, nil
	case branch != "" && pr == "":
		if !branchPattern.MatchString(branch) || slices.Contains(strings.Split(branch, "/"), "..") || slices.Contains(strings.Split(branch, "/"), ".") {
			return "", xerrors.Wrap(errPlanKey, "ブランチ名が不正です")
		}

		return tfoutput.PrefixBranch + branch + "/" + name, nil
	default:
		return "", xerrors.Wrap(errPlanKey, "-pr と -branch のどちらか1つを渡してください")
	}
}

// applyKey は、apply の出力を置く object の key を返します。apply-identity の role が書けるのは `apply/` の下だけで、
// plan の role はそこへ書けない（usecases/deployment-identity/internal/github-oidc/policies.tf）。
func applyKey(runID, attempt, root string) (string, error) {
	if !counterPattern.MatchString(runID) || !counterPattern.MatchString(attempt) || !rootPattern.MatchString(root) {
		return "", xerrors.Wrap(errApplyKey, "run・attempt・root のいずれかが不正です")
	}

	return tfoutput.PrefixApply + tfoutput.ObjectName(runID, attempt, root), nil
}

// applyTimedOut は、`timeout` が command を打ち切ったときに返す終了コード（GNU coreutils の timeout）。
const applyTimedOut = 124

// lockError は、Terraform が state の lock を取れなかったときに出す見出し（internal/command/clistate/state.go）。
// Terraform の版を上げたら、この文言が変わっていないかを見直す。
const lockError = "Error acquiring the state lock"

// runPolicyResult の -decl と -target は、-policy の木の package のうち、掛けた先（reference の入力か、宣言 env_mock_roots
// の env の root の入力か）の package だけを結果と突き合わせます。掛けた package の一覧（tf-policy extract が書く）とは
// 独立に、木と宣言から求めます。
func runPolicyResult(args []string, readFile func(string) ([]byte, error)) (string, error) {
	fs := flag.NewFlagSet("policy-result", flag.ContinueOnError)
	var f policyResultFlags
	fs.StringVar(&f.namespace, "namespace", "", "")
	fs.StringVar(&f.rego, "rego", "", "")
	fs.StringVar(&f.policy, "policy", "", "")
	fs.StringVar(&f.decl, "decl", "", "")
	fs.StringVar(&f.target, "target", "", "")
	fs.StringVar(&f.units, "units", "", "")

	if err := fs.Parse(args); err != nil {
		return "", xerrors.Wrap(errUsage, err.Error())
	}

	if err := f.validate(fs.NArg()); err != nil {
		return "", err
	}

	rules, err := f.rules(readFile)
	if err != nil {
		return "", err
	}

	if len(rules) == 0 {
		return "", xerrors.Wrap(errPolicyRules, "deny contains が1つもありません")
	}

	data, err := readFile(fs.Arg(0))
	if err != nil {
		return "", xerrors.Wrap(errPolicyJSON, "ファイルを読めません")
	}

	entries, err := policyresult.Parse(data)
	if err != nil {
		return "", err
	}

	if f.single() {
		entries = slices.DeleteFunc(entries, func(e policyresult.Entry) bool { return e.Namespace != f.namespace })
	}

	line, judgeErr := policyresult.Judge(rules, entries)

	if f.units != "" {
		if err := unitresult.Write(f.units, policyresult.Units("tf-policy-"+f.target, rules, entries)); err != nil {
			return "", xerrors.Join(judgeErr, xerrors.Wrapf(errPolicyJSON, "単位ごとの結果を書けません: %v", err))
		}
	}

	return line, judgeErr
}

// policyResultFlags は、policy-result の flag の値です。
type policyResultFlags struct {
	namespace, rego, policy, decl, target, units string
}

// single は、1つの rego の package（-namespace と -rego）を突き合わせる起動かを返します。
func (f policyResultFlags) single() bool { return f.namespace != "" || f.rego != "" }

// validate は、flag の組と位置の引数の数 nargs が使い方に合うかを確かめます。合わなければ errUsage です。
func (f policyResultFlags) validate(nargs int) error {
	if f.units != "" && f.target == "" {
		return xerrors.Wrap(errUsage, "-units は -target と一緒に渡します")
	}

	single := f.single()
	if nargs != 1 || single == (f.policy != "") || single && (f.namespace == "" || f.rego == "") || single && (f.decl != "" || f.target != "") || (f.decl == "") != (f.target == "") {
		return errUsage
	}

	return nil
}

// rules は、突き合わせる package ごとの規則の数を返します。single なら -rego の1つの package、そうでなければ -policy の木の
// package（-target があれば、その掛けた先の package だけ）です。
func (f policyResultFlags) rules(readFile func(string) ([]byte, error)) (map[string]int, error) {
	if f.single() {
		src, err := readFile(f.rego)
		if err != nil {
			return nil, xerrors.Wrap(errPolicyRules, "ファイルを読めません")
		}

		if n := policyresult.CountRules(src); n > 0 {
			return map[string]int{f.namespace: n}, nil
		}

		return map[string]int{}, nil
	}

	rules, err := policyresult.Rules(f.policy, readFile)
	if err != nil {
		return nil, err
	}

	if f.target != "" {
		return selectTarget(rules, f.decl, f.target, readFile)
	}

	return rules, nil
}

// envNamespacePrefix は、宣言 env_mock_roots の env の root の入力にだけ掛ける package の名前の接頭辞です（tf-policy と同じ）。
const envNamespacePrefix = "plan.env_"

// selectTarget は、rules のうち target に掛ける package だけを返します。reference は envNamespacePrefix で始まらない
// package、env は宣言（decl の policy_plan.env_mock_roots の namespaces の和）の package です。宣言の package が
// envNamespacePrefix で始まらないか規則を持たないか、envNamespacePrefix で始まる package が宣言に無いか、target が
// どちらでもなければ失敗します。
func selectTarget(rules map[string]int, decl, target string, readFile func(string) ([]byte, error)) (map[string]int, error) {
	if target != "reference" && target != "env" {
		return nil, xerrors.Wrap(errUsage, "-target は reference か env です")
	}

	data, err := readFile(decl)
	if err != nil {
		return nil, xerrors.Wrap(errPolicyRules, decl+": ファイルを読めません")
	}

	env, err := envNamespaces(rules, decl, data)
	if err != nil {
		return nil, err
	}

	selected := map[string]int{}

	for ns, n := range rules {
		isEnv := strings.HasPrefix(ns, envNamespacePrefix)
		if isEnv && !env[ns] {
			return nil, xerrors.Wrap(errPolicyRules, ns+" はどの env の root にも掛かりません（"+decl+" の env_mock_roots に無い）")
		}

		if isEnv == (target == "env") {
			selected[ns] = n
		}
	}

	if len(selected) == 0 {
		return nil, xerrors.Wrap(errPolicyRules, target+" に掛ける package が1つもありません")
	}

	return selected, nil
}

// envNamespaces は、宣言 decl の本文 data の policy_plan.env_mock_roots の namespaces の和を返します。JSON を読めないか、
// envNamespacePrefix で始まらないか rules に規則を持たない package を含めば errPolicyRules です。
func envNamespaces(rules map[string]int, decl string, data []byte) (map[string]bool, error) {
	var d struct {
		PolicyPlan struct {
			EnvMockRoots map[string]struct {
				Namespaces []string `json:"namespaces"`
			} `json:"env_mock_roots"`
		} `json:"policy_plan"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, xerrors.Wrap(errPolicyRules, decl+": "+err.Error())
	}

	env := map[string]bool{}

	for _, r := range d.PolicyPlan.EnvMockRoots {
		for _, ns := range r.Namespaces {
			if !strings.HasPrefix(ns, envNamespacePrefix) || rules[ns] == 0 {
				return nil, xerrors.Wrap(errPolicyRules, decl+": env_mock_roots の "+ns+" は、"+envNamespacePrefix+" で始まり規則を持つ package ではありません")
			}

			env[ns] = true
		}
	}

	return env, nil
}

// fileSHA256 は、ファイルの SHA-256 を base64 で返します。S3 は受け取った本文をこの値と突き合わせ、違えば
// 書き込みを拒む。
func fileSHA256(path string, readFile func(string) ([]byte, error)) (string, error) {
	data, err := readFile(path)
	if err != nil {
		return "", errDigest
	}

	sum := sha256.Sum256(data)

	return base64.StdEncoding.EncodeToString(sum[:]), nil
}
