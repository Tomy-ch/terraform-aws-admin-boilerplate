package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// サービス基盤のリポジトリへの引き渡し（repository-wide/ADR-0605 決定7、deployment-identity/ADR-0003）。送り側の値を、
// 受け側の役割ごとの environment（`<env>-service-<役割>`）に secret として置き、置いたことを更新の時刻で確かめる。値は
// 読み戻せないので、値の一致は確かめない。
const (
	handoffAccountID = "AWS_ACCOUNT_ID"
	handoffRoleARN   = "AWS_ROLE_ARN"
	handoffBucket    = "TF_STATE_BUCKET"
	handoffKeyARN    = "TF_STATE_KEY_ARN"
	handoffVersion   = "SERVICE_CONTRACT_VERSION"
)

var (
	// handoffNames は、送り側が各 environment に置いて管理する secret の名前。受け側のほかの secret には触れない。
	handoffNames = []string{handoffAccountID, handoffRoleARN, handoffBucket, handoffKeyARN, handoffVersion}
	// handoffRoles は、受け側の CI の役割。environment と role の名前の末尾はこの役割から固定で決まる。
	handoffRoles = []string{"plan", "apply", "unlock"}

	errHandoff        = xerrors.New("引き渡しの値を読めません")
	errHandoffWrite   = xerrors.New("引き渡しの secret の書き込みか、その確かめが失敗しました")
	errHandoffMissing = xerrors.New("引き渡しの secret が environment にそろっていません")

	handoffEnv      = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	handoffRolePat  = regexp.MustCompile(`^arn:(aws[a-z-]*):iam::([0-9]{12}):role/([A-Za-z0-9+=,.@_-]+)$`)
	handoffKeyPat   = regexp.MustCompile(`^arn:(aws[a-z-]*):kms:([a-z0-9-]+):([0-9]{12}):key/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	handoffVersions = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// serviceHandoff は、払い出しの契約の parameter（repository-wide/ADR-0605 決定8）の値の形。role_arns は3つの役割の固定の
// キー。引き渡しに使わない項目（OIDC provider・push の role の boundary・出力の Bucket）は、在ることだけを許して読まない。
type serviceHandoff struct {
	AccountID       string            `json:"account_id"`
	RoleARNs        map[string]string `json:"role_arns"`
	StateBucket     string            `json:"state_bucket"`
	StateKeyARN     string            `json:"state_key_arn"`
	ContractVersion string            `json:"contract_version"`

	OIDCProviderARN     json.RawMessage `json:"oidc_provider_arn"`
	PushRoleBoundaryARN json.RawMessage `json:"push_role_boundary_arn"`
	OutputBuckets       json.RawMessage `json:"output_buckets"`
}

// handoffParameterName は、払い出しの契約の parameter の名前（deployment-identity の policies_service.tf と同じ）。
func handoffParameterName(project string) string {
	return "/" + project + "/deployment-identity/service-contract"
}

// parseHandoff は、b を env の引き渡しの値として読み、形と互いの一致を検める。role の名前の末尾が役割と合うことを見るので、
// 同じアカウントの中で役割を入れ替えた値は受けない。
func parseHandoff(b []byte, env string) (serviceHandoff, error) {
	var h serviceHandoff

	if !handoffEnv.MatchString(env) {
		return h, xerrors.Wrap(errUsage, "env は英小文字・数字・- で書きます")
	}

	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()

	if err := dec.Decode(&h); err != nil {
		return h, xerrors.Join(errHandoff, err)
	}

	if dec.More() {
		return h, xerrors.Wrap(errHandoff, "値の後ろに余分な JSON があります")
	}

	if !accountID.MatchString(h.AccountID) {
		return h, xerrors.Wrap(errHandoff, "account_id が12桁の数字ではありません")
	}

	if len(h.RoleARNs) != len(handoffRoles) {
		return h, xerrors.Wrap(errHandoff, "role_arns は plan・apply・unlock の3つのキーだけを持ちます")
	}

	partition := ""

	for _, r := range handoffRoles {
		m := handoffRolePat.FindStringSubmatch(h.RoleARNs[r])

		switch {
		case m == nil:
			return h, xerrors.Wrap(errHandoff, "role_arns の "+r+" が IAM role の ARN ではありません")
		case m[2] != h.AccountID:
			return h, xerrors.Wrap(errHandoff, "role_arns の "+r+" のアカウントが account_id と違います")
		case !strings.HasSuffix(m[3], "-"+env+"-ci-service-"+r):
			return h, xerrors.Wrap(errHandoff, "role_arns の "+r+" の名前が、"+env+" の "+r+" の role ではありません")
		case partition != "" && m[1] != partition:
			return h, xerrors.Wrap(errHandoff, "role_arns の partition がそろっていません")
		}

		partition = m[1]
	}

	k := handoffKeyPat.FindStringSubmatch(h.StateKeyARN)

	switch {
	case k == nil:
		return h, xerrors.Wrap(errHandoff, "state_key_arn が KMS の鍵の ARN ではありません")
	case k[1] != partition:
		return h, xerrors.Wrap(errHandoff, "state_key_arn の partition が role と違います")
	case k[3] != h.AccountID:
		return h, xerrors.Wrap(errHandoff, "state_key_arn のアカウントが account_id と違います")
	}

	bucket := regexp.MustCompile(`^[a-z0-9]+-svc-` + regexp.QuoteMeta(env) + `-tfstate-` + h.AccountID + `-` + regexp.QuoteMeta(k[2]) + `-an$`)

	switch {
	case !bucket.MatchString(h.StateBucket) || len(h.StateBucket) > 63:
		return h, xerrors.Wrap(errHandoff, "state_bucket が、"+env+" の払い出しの state Bucket の名前（鍵と同じアカウントと region）ではありません")
	case !handoffVersions.MatchString(h.ContractVersion):
		return h, xerrors.Wrap(errHandoff, "contract_version が正の整数ではありません")
	}

	return h, nil
}

// handoffEnvironment は、env の役割 role の受け側の environment の名前。
func handoffEnvironment(env, role string) string { return env + "-service-" + role }

// handoffSecrets は、environment の名前を key に、その environment に置く secret の名前と値。AWS_ROLE_ARN だけが役割ごとに違う。
func handoffSecrets(h serviceHandoff, env string) map[string]map[string]string {
	out := map[string]map[string]string{}

	for _, r := range handoffRoles {
		out[handoffEnvironment(env, r)] = map[string]string{
			handoffAccountID: h.AccountID,
			handoffRoleARN:   h.RoleARNs[r],
			handoffBucket:    h.StateBucket,
			handoffKeyARN:    h.StateKeyARN,
			handoffVersion:   h.ContractVersion,
		}
	}

	return out
}

// secretsUpdated は、environment の secret のうち、送り側が管理する名前の更新の時刻。無い名前は map に入らない。
func secretsUpdated(gh ghFunc, repo, env string) (map[string]time.Time, error) {
	out, err := runGH(gh, nil, "secret", "list", "--repo", repo, "--env", env, "--json", "name,updatedAt")
	if err != nil {
		return nil, err
	}

	var secrets []struct {
		Name      string    `json:"name"`
		UpdatedAt time.Time `json:"updatedAt"`
	}

	if b := bytes.TrimSpace(out); len(b) == 0 || b[0] != '[' {
		return nil, xerrors.Wrap(errGHResponse, "gh secret list: JSON の配列ではありません")
	}

	if err := json.Unmarshal(out, &secrets); err != nil {
		return nil, xerrors.Join(errGHResponse, err)
	}

	got := map[string]time.Time{}

	for _, s := range secrets {
		switch {
		case s.Name == "":
			return nil, xerrors.Wrap(errGHResponse, "gh secret list: name の無い secret があります")
		case !slices.Contains(handoffNames, s.Name):
			continue
		case s.UpdatedAt.IsZero():
			return nil, xerrors.Wrap(errGHResponse, "gh secret list: "+s.Name+" の updatedAt がありません")
		}

		got[s.Name] = s.UpdatedAt
	}

	return got, nil
}

// setServiceHandoff は、h を env の3つの environment に置く。値は gh の標準入力で渡し、出力にも引数にも出さない。書き込みの
// 失敗と、書いた後に更新の時刻が進まないことは、environment と secret の名前と成否だけを出す（gh の出力は出さない）。全件を
// 試してから、失敗の数で落とす。check に渡す時刻（書き込みの前に読んだ時刻）を出す。
func setServiceHandoff(o options, t *terminal, gh ghFunc, h serviceHandoff, env string) error {
	if !repoName.MatchString(o.repo) {
		return xerrors.Wrap(errUsage, "-repo は <owner>/<リポジトリ> の形で渡します")
	}

	for _, k := range ghRepoEnv {
		if o.getenv(k) != "" {
			return xerrors.Wrap(errPrecondition, k+" が環境に在ります。gh の宛先が変わるので書き込みません")
		}
	}

	targets := handoffSecrets(h, env)

	var envs []string
	for _, r := range handoffRoles {
		envs = append(envs, handoffEnvironment(env, r))
	}

	before := map[string]map[string]time.Time{}

	for _, e := range envs {
		u, err := secretsUpdated(gh, o.repo, e)
		if err != nil {
			return err
		}

		before[e] = u
	}

	fmt.Fprintf(t.out, "置くもの: リポジトリ %s の %s に %s（アカウント ID の末尾 %s。値は出しません）\n",
		o.repo, strings.Join(envs, "・"), strings.Join(handoffNames, "・"), h.AccountID[len(h.AccountID)-4:])

	if err := t.confirm(o.project); err != nil {
		return err
	}

	start := o.now().UTC()

	var failed []string

	for _, e := range envs {
		for _, n := range handoffNames {
			if _, err := runGH(gh, []byte(targets[e][n]), "secret", "set", n, "--repo", o.repo, "--env", e); err != nil {
				failed = append(failed, e+" "+n)
				fmt.Fprintf(t.out, "❌ %s の %s を置けませんでした\n", e, n)

				continue
			}

			if err := reread(o, func() (bool, error) {
				u, err := secretsUpdated(gh, o.repo, e)
				if err != nil {
					return false, err
				}

				after, ok := u[n]
				prev, had := before[e][n]

				return ok && (!had || after.After(prev)), nil
			}); err != nil {
				failed = append(failed, e+" "+n)
				fmt.Fprintf(t.out, "❌ %s の %s を置いた後に、更新の時刻を確かめられませんでした\n", e, n)

				continue
			}

			fmt.Fprintf(t.out, "✅ %s に %s を置きました\n", e, n)
		}
	}

	fmt.Fprintf(t.out, "書き込みの前の時刻: %s（service-handoff-check の -since に渡します）\n", start.Format(time.RFC3339))

	if len(failed) > 0 {
		return xerrors.Wrap(errHandoffWrite, fmt.Sprintf("%d 件（%s）", len(failed), strings.Join(failed, "、")))
	}

	return nil
}

// checkServiceHandoff は、env の3つの environment に、送り側が管理する5つの secret がそろうことを確かめる。since が
// nil でなければ、どれもその時刻より後に更新されたことも確かめる。受け側のほかの secret は見ない。値は読めないので、
// 値の一致は確かめない。
func checkServiceHandoff(o options, w io.Writer, gh ghFunc, env string, since *time.Time) error {
	if !repoName.MatchString(o.repo) {
		return xerrors.Wrap(errUsage, "-repo は <owner>/<リポジトリ> の形で渡します")
	}

	if !handoffEnv.MatchString(env) {
		return xerrors.Wrap(errUsage, "env は英小文字・数字・- で書きます")
	}

	var problems []string

	for _, r := range handoffRoles {
		e := handoffEnvironment(env, r)

		u, err := secretsUpdated(gh, o.repo, e)
		if err != nil {
			return err
		}

		for _, n := range handoffNames {
			at, ok := u[n]

			switch {
			case !ok:
				problems = append(problems, e+" "+n+" が無い")
			case since != nil && !at.After(*since):
				problems = append(problems, e+" "+n+" が "+since.Format(time.RFC3339)+" より後に更新されていない")
			default:
				fmt.Fprintf(w, "  %s: %s 在る（更新 %s）\n", e, n, at.UTC().Format(time.DateTime))
			}
		}
	}

	if len(problems) > 0 {
		return xerrors.Wrap(errHandoffMissing, strings.Join(problems, "、"))
	}

	fmt.Fprintln(w, "✅ 3つの environment に、管理する5つの secret がそろっています（値は読めないので、値の一致は確かめていません）")

	return nil
}

// setServiceHandoffEntry は、資格情報のアカウントの払い出しの契約の parameter を読み、o.env の3つの environment に置く。
// parameter のアカウントは資格情報のアカウントと同じでなければ書かない。
func setServiceHandoffEntry(o options, c *client, t *terminal) error {
	var caller struct {
		Account string `json:"Account"`
	}

	if err := c.read(&caller, "sts", "get-caller-identity"); err != nil {
		return err
	}

	if !accountID.MatchString(caller.Account) {
		return xerrors.Wrap(errAWSResponse, "資格情報のアカウント ID を読めません")
	}

	var p struct {
		Parameter struct {
			Type  string `json:"Type"`
			Value string `json:"Value"`
		} `json:"Parameter"`
	}

	if err := c.read(&p, "ssm", "get-parameter", "--name", handoffParameterName(o.project)); err != nil {
		return err
	}

	if p.Parameter.Type != "String" {
		return xerrors.Wrap(errHandoff, "払い出しの契約の parameter が String ではありません")
	}

	h, err := parseHandoff([]byte(p.Parameter.Value), o.env)
	if err != nil {
		return err
	}

	if h.AccountID != caller.Account {
		return xerrors.Wrap(errHandoff, "払い出しの契約の account_id が、資格情報のアカウントと違います")
	}

	return setServiceHandoff(o, t, o.gh, h, o.env)
}

// checkServiceHandoffEntry は、o.since（RFC 3339。空なら更新の時刻を見ない）を読んで checkServiceHandoff を呼ぶ。
func checkServiceHandoffEntry(o options, w io.Writer) error {
	var since *time.Time

	if o.since != "" {
		at, err := time.Parse(time.RFC3339, o.since)
		if err != nil {
			return xerrors.Wrap(errUsage, "-since は RFC 3339 の時刻で渡します（service-handoff-set が出した時刻）")
		}

		since = &at
	}

	return checkServiceHandoff(o, w, o.gh, o.env, since)
}
