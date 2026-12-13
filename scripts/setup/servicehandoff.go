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
	handoffAccountID       = "AWS_ACCOUNT_ID"
	handoffRoleARN         = "AWS_ROLE_ARN"
	handoffResourceRoleARN = "AWS_RESOURCE_ROLE_ARN"
	handoffBucket          = "TF_STATE_BUCKET"
	handoffKeyARN          = "TF_STATE_KEY_ARN"
	handoffVersion         = "SERVICE_CONTRACT_VERSION"
)

// handoffEnvSpec は、受け側の environment の役割と、そこに置く role の secret の名前ごとの CI の role の役割。apply の
// environment は backend と resource の2つの role を置く（repository-wide/ADR-0605 決定7）。
type handoffEnvSpec struct {
	name  string
	roles []handoffRoleSecret
}

type handoffRoleSecret struct {
	secret string
	role   string
}

var (
	// handoffCommon は、どの environment にも置く、role の ARN のほかの secret の名前。
	handoffCommon = []string{handoffAccountID, handoffBucket, handoffKeyARN, handoffVersion}
	// handoffNames は、送り側が管理する secret の名前のすべて。受け側のほかの secret には触れない。
	handoffNames = []string{handoffAccountID, handoffRoleARN, handoffResourceRoleARN, handoffBucket, handoffKeyARN, handoffVersion}
	// handoffRoles は、受け側の CI の role の役割。role の名前の末尾はこの役割から固定で決まる。
	handoffRoles = []string{"plan", "backend", "resource", "unlock"}
	// handoffEnvironments は、受け側の environment と、そこに置く role の secret。
	handoffEnvironments = []handoffEnvSpec{
		{name: "plan", roles: []handoffRoleSecret{{handoffRoleARN, "plan"}}},
		{name: "apply", roles: []handoffRoleSecret{{handoffRoleARN, "backend"}, {handoffResourceRoleARN, "resource"}}},
		{name: "unlock", roles: []handoffRoleSecret{{handoffRoleARN, "unlock"}}},
	}

	errHandoff        = xerrors.New("引き渡しの値を読めません")
	errHandoffWrite   = xerrors.New("引き渡しの secret の書き込みか、その確かめが失敗しました")
	errHandoffMissing = xerrors.New("引き渡しの secret が environment にそろっていません")

	handoffEnv      = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	handoffRolePat  = regexp.MustCompile(`^arn:(aws[a-z-]*):iam::([0-9]{12}):role/([A-Za-z0-9+=,.@_-]+)$`)
	handoffKeyPat   = regexp.MustCompile(`^arn:(aws[a-z-]*):kms:([a-z0-9-]+):([0-9]{12}):key/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	handoffVersions = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// serviceHandoff は、払い出しの契約の parameter（repository-wide/ADR-0605 決定8）の値の形。role_arns は4つの役割の固定の
// キー。引き渡しに使わない項目（OIDC provider・push の role の boundary・出力の Bucket・image-registry）は、在ることだけを
// 許して読まない。
type serviceHandoff struct {
	AccountID       string            `json:"account_id"`
	RoleARNs        map[string]string `json:"role_arns"`
	StateBucket     string            `json:"state_bucket"`
	StateKeyARN     string            `json:"state_key_arn"`
	ContractVersion string            `json:"contract_version"`

	OIDCProviderARN     json.RawMessage `json:"oidc_provider_arn"`
	PushRoleBoundaryARN json.RawMessage `json:"push_role_boundary_arn"`
	OutputBuckets       json.RawMessage `json:"output_buckets"`
	ImageRegistry       json.RawMessage `json:"image_registry"`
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

	// 読めない理由（知らない項目の名前など）は出さない。
	if err := dec.Decode(&h); err != nil {
		return h, xerrors.Wrap(errHandoff, "JSON の object として読めないか、知らない項目か型の違う項目があります")
	}

	if _, err := dec.Token(); err != io.EOF {
		return h, xerrors.Wrap(errHandoff, "値の後ろに余分な文字があります")
	}

	if !accountID.MatchString(h.AccountID) {
		return h, xerrors.Wrap(errHandoff, "account_id が12桁の数字ではありません")
	}

	if len(h.RoleARNs) != len(handoffRoles) {
		return h, xerrors.Wrap(errHandoff, "role_arns は plan・backend・resource・unlock の4つのキーだけを持ちます")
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

// handoffEnvNames は、environment の役割 e に置く secret の名前（置く順）。
func handoffEnvNames(e handoffEnvSpec) []string {
	names := []string{handoffAccountID}
	for _, r := range e.roles {
		names = append(names, r.secret)
	}

	return append(names, handoffCommon[1:]...)
}

// handoffSecrets は、environment の名前を key に、その environment に置く secret の名前と値。role の ARN だけが役割ごとに違う。
func handoffSecrets(h serviceHandoff, env string) map[string]map[string]string {
	out := map[string]map[string]string{}

	for _, e := range handoffEnvironments {
		m := map[string]string{
			handoffAccountID: h.AccountID,
			handoffBucket:    h.StateBucket,
			handoffKeyARN:    h.StateKeyARN,
			handoffVersion:   h.ContractVersion,
		}
		for _, r := range e.roles {
			m[r.secret] = h.RoleARNs[r.role]
		}

		out[handoffEnvironment(env, e.name)] = m
	}

	return out
}

// secretsUpdated は、environment の secret のうち、送り側が管理する名前の更新の時刻。無い名前は map に入らない。
func secretsUpdated(gh ghFunc, repo, env string) (map[string]time.Time, error) {
	out, err := runGH(gh, nil, "secret", "list", "--repo", repo, "--env", env, "--json", "name,updatedAt")
	if err != nil {
		return nil, quietGH("gh secret list --env "+env, err)
	}

	var secrets []struct {
		Name      string    `json:"name"`
		UpdatedAt time.Time `json:"updatedAt"`
	}

	if b := bytes.TrimSpace(out); len(b) == 0 || b[0] != '[' {
		return nil, xerrors.Wrap(errGHResponse, "gh secret list: JSON の配列ではありません")
	}

	if err := json.Unmarshal(out, &secrets); err != nil {
		return nil, xerrors.Wrap(errGHResponse, "gh secret list: JSON の配列として読めません")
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
// 試してから、失敗の数で落とす。16 件すべてを確かめられたときだけ、check に渡す基準の時刻（書いた後に読み直した更新の
// 時刻のうち最も早いもの）を出す。
func setServiceHandoff(o options, t *terminal, gh ghFunc, h serviceHandoff, env string) error {
	if err := handoffTarget(o); err != nil {
		return err
	}

	targets := handoffSecrets(h, env)

	var envs []string
	for _, e := range handoffEnvironments {
		envs = append(envs, handoffEnvironment(env, e.name))
	}

	before := map[string]map[string]time.Time{}

	for _, e := range envs {
		u, err := secretsUpdated(gh, o.repo, e)
		if err != nil {
			return err
		}

		before[e] = u
	}

	fmt.Fprintf(t.out, "置くもの: リポジトリ %s の %s に %s・%s、%s には加えて %s（アカウント ID の末尾 %s。値は出しません）\n",
		o.repo, strings.Join(envs, "・"), handoffRoleARN, strings.Join(handoffCommon, "・"), handoffEnvironment(env, "apply"),
		handoffResourceRoleARN, h.AccountID[len(h.AccountID)-4:])

	if err := t.confirm(o.project); err != nil {
		return err
	}

	var (
		failed   []string
		baseline time.Time
	)

	for i, e := range envs {
		for _, n := range handoffEnvNames(handoffEnvironments[i]) {
			if _, err := runGH(gh, []byte(targets[e][n]), "secret", "set", n, "--repo", o.repo, "--env", e); err != nil {
				failed = append(failed, e+" "+n)
				fmt.Fprintf(t.out, "❌ %s の %s を置けませんでした\n", e, n)

				continue
			}

			var after time.Time

			if err := reread(o, func() (bool, error) {
				u, err := secretsUpdated(gh, o.repo, e)
				if err != nil {
					return false, err
				}

				got, ok := u[n]
				prev, had := before[e][n]
				after = got

				return ok && (!had || got.After(prev)), nil
			}); err != nil {
				failed = append(failed, e+" "+n)
				fmt.Fprintf(t.out, "❌ %s の %s を置いた後に、更新の時刻を確かめられませんでした\n", e, n)

				continue
			}

			if baseline.IsZero() || after.Before(baseline) {
				baseline = after
			}

			fmt.Fprintf(t.out, "✅ %s に %s を置きました\n", e, n)
		}
	}

	if len(failed) == 0 {
		fmt.Fprintf(t.out, "確認の基準の時刻: %s（置いた secret の更新の時刻のうち最も早いもの。service-handoff-check の SINCE に渡します）\n",
			baseline.UTC().Format(time.RFC3339))
	}

	if len(failed) > 0 {
		return xerrors.Wrap(errHandoffWrite, fmt.Sprintf("%d 件（%s）", len(failed), strings.Join(failed, "、")))
	}

	return nil
}

// checkServiceHandoff は、env の3つの environment に、送り側が管理する secret（apply は6つ、ほかは5つ）がそろい、どれも since 以後に
// 更新されたことを確かめる。since は set が出した基準の時刻（GitHub の更新の時刻）で、set の前の更新はそれより前に
// なる。受け側のほかの secret は見ない。値は読めないので、値の一致は確かめない。
func checkServiceHandoff(o options, w io.Writer, gh ghFunc, env string, since time.Time) error {
	if err := handoffTarget(o); err != nil {
		return err
	}

	if !handoffEnv.MatchString(env) {
		return xerrors.Wrap(errUsage, "env は英小文字・数字・- で書きます")
	}

	var problems []string

	for _, ev := range handoffEnvironments {
		e := handoffEnvironment(env, ev.name)

		u, err := secretsUpdated(gh, o.repo, e)
		if err != nil {
			return err
		}

		for _, n := range handoffEnvNames(ev) {
			at, ok := u[n]

			switch {
			case !ok:
				problems = append(problems, e+" "+n+" が無い")
			case at.Before(since):
				problems = append(problems, e+" "+n+" の更新が "+since.UTC().Format(time.RFC3339)+" より前のまま")
			default:
				fmt.Fprintf(w, "  %s: %s 在る（更新 %s）\n", e, n, at.UTC().Format(time.DateTime))
			}
		}
	}

	if len(problems) > 0 {
		return xerrors.Wrap(errHandoffMissing, strings.Join(problems, "、"))
	}

	fmt.Fprintln(w, "✅ 3つの environment に、管理する secret（apply は6つ、ほかは5つ）がそろっています（値は読めないので、値の一致は確かめていません）")

	return nil
}

// setServiceHandoffEntry は、資格情報のアカウントの払い出しの契約の parameter を読み、o.env の3つの environment に置く。
// parameter のアカウントは資格情報のアカウントと同じでなければ書かない。
func setServiceHandoffEntry(o options, c *client, t *terminal) error {
	var caller struct {
		Account string `json:"Account"`
	}

	if err := c.read(&caller, "sts", "get-caller-identity"); err != nil {
		return quietHandoffAWS("sts get-caller-identity", err)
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
		return quietHandoffAWS("ssm get-parameter", err)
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

// checkServiceHandoffEntry は、o.since（RFC 3339。必須）を読んで checkServiceHandoff を呼ぶ。
func checkServiceHandoffEntry(o options, w io.Writer) error {
	since, err := time.Parse(time.RFC3339, o.since)
	if err != nil {
		return xerrors.Wrap(errUsage, "-since は必須で、service-handoff-set が出した基準の時刻（RFC 3339）を渡します")
	}

	return checkServiceHandoff(o, w, o.gh, o.env, since)
}

// handoffTarget は、gh の宛先を -repo に固定できることを確かめる。set と check が同じ宛先を見るよう、両方が呼ぶ。
func handoffTarget(o options) error {
	if !repoName.MatchString(o.repo) {
		return xerrors.Wrap(errUsage, "-repo は <owner>/<リポジトリ> の形で渡します")
	}

	for _, k := range ghRepoEnv {
		if o.getenv(k) != "" {
			return xerrors.Wrap(errPrecondition, k+" が環境に在ります。gh の宛先が変わるので起動しません")
		}
	}

	return nil
}

// quietHandoffAWS は、aws の失敗・起動の失敗・読めない応答を、センチネルと操作の名前（失敗なら code）だけにする。
// 読めない応答の文は応答の字面を含みうる。
func quietHandoffAWS(op string, err error) error {
	switch {
	case xerrors.Is(err, errAWSFailed):
		return quietAWS(op, err)
	case xerrors.Is(err, errAWSResponse):
		return xerrors.Wrap(errAWSResponse, "aws "+op)
	case xerrors.Is(err, errAWSStart):
		return xerrors.Wrap(errAWSStart, "aws "+op)
	}

	return err
}

// quietGH は、gh の失敗を操作の名前だけにする。runGH のエラーは gh の stderr の1行目を含み、宛先や値の手がかりを
// 持ちうる。
func quietGH(op string, err error) error {
	switch {
	case xerrors.Is(err, errGHFailed):
		return xerrors.Wrap(errGHFailed, op)
	case xerrors.Is(err, errGHStart):
		return xerrors.Wrap(errGHStart, op)
	}

	return err
}
