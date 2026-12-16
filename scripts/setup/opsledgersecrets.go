package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/cientry"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ops-migrate の記録の Bucket と鍵を、ops の environment の secret として渡す名前（.github/workflows の ops-migrate の
// workflow が読む）。Bucket の名前と鍵の ARN はアカウント ID を含むので、公開の宣言に置かない。
const (
	opsLedgerBucketVar = "OPS_LEDGER_BUCKET"
	opsLedgerKeyVar    = "OPS_LEDGER_KEY_ARN"
	// opsVerifyRole は、記録の鍵の ARN を受ける environment の role。照合だけが、S3 が呼んだ記録の鍵の KMS の event を
	// 鍵の ARN で見分ける。
	opsVerifyRole = "ops-verify"
)

var errNotOpsEnvironment = xerrors.New("environment が ops-migrate の plan・apply・照合の environment ではありません")

// opsSecret は、1つの environment に置く1つの secret。
type opsSecret struct {
	env, name, value string
}

// opsLedgerSecrets は、environment ごとに置く secret を、environment の順・Bucket・鍵の順で返す。Bucket はすべての ops の
// environment に、鍵の ARN は照合の environment にだけ置く。ops の role の environment でなければ errNotOpsEnvironment。
func opsLedgerSecrets(envs []string, bucket, keyARN string) ([]opsSecret, error) {
	var out []opsSecret

	for _, e := range envs {
		_, role, ok := cientry.SplitEnvironment(e)
		if !ok || !slices.Contains(cientry.OpsRoles(), role) {
			return nil, xerrors.Wrap(errNotOpsEnvironment, e)
		}

		out = append(out, opsSecret{env: e, name: opsLedgerBucketVar, value: bucket})

		if role == opsVerifyRole {
			out = append(out, opsSecret{env: e, name: opsLedgerKeyVar, value: keyARN})
		}
	}

	return out, nil
}

// readOpsLedgerKey は、記録の鍵の alias が指す、資格情報のアカウントの Enabled の鍵の ARN を読む。
func readOpsLedgerKey(c *client, n opsLedgerNames) (string, error) {
	var resp struct {
		Key *struct {
			Arn   string `json:"Arn"`
			State string `json:"KeyState"`
		} `json:"KeyMetadata"`
	}

	found, err := c.readOptional(kmsNotFoundCode, &resp, "kms", "describe-key", "--key-id", n.aliasARN)
	if err != nil {
		return "", quietAWS("kms describe-key", err)
	}

	switch {
	case !found:
		return "", xerrors.Wrap(errPrecondition, "記録の鍵の alias（"+n.alias+"）がありません。PROFILE が log-archive のものか、ops-ledger の apply が済んだかを確かめてください")
	case resp.Key == nil || !strings.HasPrefix(resp.Key.Arn, n.keyARNPrefix) || len(resp.Key.Arn) == len(n.keyARNPrefix):
		return "", xerrors.Wrap(errAWSResponse, "kms describe-key: 記録の鍵の ARN が、資格情報のアカウントの鍵の形ではありません")
	case resp.Key.State != "Enabled":
		return "", xerrors.Wrap(errPrecondition, "記録の鍵が Enabled ではありません（"+resp.Key.State+"）")
	}

	return resp.Key.Arn, nil
}

// setOpsLedgerSecrets は、-environments の ops の environment に、記録の Bucket の名前（OPS_LEDGER_BUCKET）と、照合の
// environment には記録の鍵の ARN（OPS_LEDGER_KEY_ARN）も置く。値は log-archive の資格情報で読み（名前の規則と、alias の
// 指す鍵）、gh の標準入力で渡し、出力にも引数にも出さない。在る secret は -replace のときだけ置き直し、置いたことは
// 更新日時が新しくなることで確かめる。宛先のリポジトリは -repo で固定する。
func setOpsLedgerSecrets(o options, c *client, t *terminal, gh ghFunc) error {
	if err := checkGHTarget(o); err != nil {
		return err
	}

	envs, err := targetEnvironments(o)
	if err != nil {
		return err
	}

	if _, err := opsLedgerSecrets(envs, "", ""); err != nil {
		return err
	}

	la, err := readCaller(c)
	if err != nil {
		return err
	}

	n := opsLedgerNamesOf(o.project, o.region, la)

	keyARN, err := readOpsLedgerKey(c, n)
	if err != nil {
		return err
	}

	secrets, err := opsLedgerSecrets(envs, n.bucket, keyARN)
	if err != nil {
		return err
	}

	targets, before, err := opsSecretTargets(o, t, gh, secrets)
	if err != nil || len(targets) == 0 {
		return err
	}

	for _, s := range targets {
		fmt.Fprintf(t.out, "置くもの: リポジトリ %s の %s に %s\n", o.repo, s.env, s.name)
	}

	if err := t.confirm(o.project); err != nil {
		return err
	}

	for i, s := range targets {
		if _, err := runGH(gh, []byte(s.value), "secret", "set", s.name, "--repo", o.repo, "--env", s.env); err != nil {
			return err
		}

		if err := reread(o, func() (bool, error) {
			u, err := namedSecretUpdated(gh, o.repo, s.env, s.name)

			return u != nil && (before[i] == nil || u.After(*before[i])), err
		}); err != nil {
			return xerrors.Wrap(err, "置いた後に "+s.env+" の "+s.name+" の更新を読めません。gh secret list --repo "+o.repo+" --env "+s.env+" で確かめてください")
		}

		fmt.Fprintf(t.out, "✅ %s に %s を置きました\n", s.env, s.name)
	}

	return nil
}

// opsSecretTargets は、secrets のうち書くもの（無いものと、-replace のときの在るもの）と、その書く前の更新日時を返す。
// 書くものが無ければ、そう出して空を返す。
func opsSecretTargets(o options, t *terminal, gh ghFunc, secrets []opsSecret) ([]opsSecret, []*time.Time, error) {
	var (
		targets []opsSecret
		before  []*time.Time
	)

	for _, s := range secrets {
		u, err := namedSecretUpdated(gh, o.repo, s.env, s.name)
		if err != nil {
			return nil, nil, err
		}

		switch {
		case u == nil:
			fmt.Fprintf(t.out, "  %s: %s 無い\n", s.env, s.name)
		case o.replace:
			fmt.Fprintf(t.out, "  %s: %s 在る（更新 %s）。置き直す\n", s.env, s.name, u.UTC().Format(time.DateTime))
		default:
			fmt.Fprintf(t.out, "  %s: %s 在る（更新 %s。値は読めないので確かめていない）。書かない（置き直すなら REPLACE=1）\n", s.env, s.name, u.UTC().Format(time.DateTime))

			continue
		}

		targets, before = append(targets, s), append(before, u)
	}

	if len(targets) == 0 {
		fmt.Fprintln(t.out, "✅ すべての environment に secret が在ります（値は読めないので確かめていません）。書き込みません")
	}

	return targets, before, nil
}
