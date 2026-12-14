package main

import (
	"fmt"
	"io"
	"path"
	"slices"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// retireTarget は、GuardDuty の finding のアカウントを外す手順の確認が読む値。env と id は外す env とそのアカウントの ID、
// writer は宣言の書き手（委任管理者）の env、retired は workload root の local.guardduty_retired_envs、ids はアカウントの ID の
// 対応表（外す env を除かない）。
type retireTarget struct {
	la      auditCaller
	env     string
	id      string
	writer  string
	retired []string
	ids     map[string]string
}

// readRetireTarget は、-usecase の workload root の GuardDuty の書き手と外す env の一覧を読み、-env をアカウントの ID の対応表
// （共有の parameter と管理アカウント）で解く。書き手が無い、-env が書き手の env か管理アカウントの env、対応表に無いときは
// errPrecondition。
func readRetireTarget(o options, c *client) (retireTarget, error) {
	if !accountIDsEnv.MatchString(o.env) {
		return retireTarget{}, xerrors.Wrap(errUsage, "-env が env の名前（英小文字で始まる英小文字・数字・ハイフン）ではありません")
	}

	body, err := parseFile(o.readFile, path.Join(o.usecase, auditRootFile))
	if err != nil {
		return retireTarget{}, err
	}

	g, err := readGuardDutyWriter(body)
	if err != nil {
		return retireTarget{}, err
	}

	if g == nil {
		return retireTarget{}, xerrors.Wrap(errPrecondition, "宣言の書き手に guardduty がありません")
	}

	retired, err := envListLocal(body, auditRetiredLocal)
	if err != nil {
		return retireTarget{}, err
	}

	switch o.env {
	case g.env:
		return retireTarget{}, xerrors.Wrap(errPrecondition, "GuardDuty の書き手（委任管理者）の env "+o.env+" は外せません")
	case managementEnv:
		return retireTarget{}, xerrors.Wrap(errPrecondition, "管理アカウントの env "+o.env+" は共有の一覧に無いので外せません")
	}

	la, err := readCaller(c)
	if err != nil {
		return retireTarget{}, err
	}

	org, err := readOrgIdentity(c)
	if err != nil {
		return retireTarget{}, err
	}

	ids, err := auditAccountIDs(c, la, o.project, org)
	if err != nil {
		return retireTarget{}, err
	}

	if ids[o.env] == "" {
		return retireTarget{}, xerrors.Wrap(errPrecondition, "アカウントの ID の対応表に env "+o.env+" がありません。外す env の対応は、identity root が外すまで共有の一覧に残します")
	}

	return retireTarget{la: la, env: o.env, id: ids[o.env], writer: g.env, retired: retired, ids: ids}, nil
}

// checkGuardDutyRetireDrain は、log-archive のアカウントの資格情報で、GuardDuty の finding のアカウントから -env を外す前に、
// GuardDuty の受けの Bucket の AWSLogs/<その env のアカウント>/GuardDuty/ の下の 0 byte を超える現行・非現行の版を一覧の終わりまで
// 読み、どの版も複製の状態が COMPLETED で、保管庫に同じ key と version ID の replica が Object Lock の保持付きで在ることを
// 確かめる（docs/setup/audit-evidence.md の 6 の手順1）。照らせない版は状態ごとの数と版の行に出す。
// 版が0件のときも件数を行に出して通す。
func checkGuardDutyRetireDrain(o options, c *client, w io.Writer) error {
	t, err := readRetireTarget(o, c)
	if err != nil {
		return err
	}

	v := auditNamesFor(o.project, o.region, t.la, guarddutyLanding)
	target := map[string]string{t.env: t.id}

	versions, err := listLandingVersions(c, v, target)
	if err != nil {
		return err
	}

	r := newReport(w, "GuardDuty の finding のアカウント "+t.env+" を外す前の、受けの Bucket の AWSLogs/<"+t.env+">/GuardDuty/ の版")
	counts := map[string]int{}

	for _, ver := range versions {
		state := "非現行"
		if ver.latest {
			state = "現行"
		}

		label := fmt.Sprintf("  %s（version %s、%s）", maskedKey(ver.key, target), ver.versionID, state)

		if ver.status != "COMPLETED" {
			counts[ver.status]++
			fmt.Fprintf(w, "%s: 複製の状態 %s\n", label, ver.status)

			continue
		}

		var replica struct {
			ReplicationStatus string `json:"ReplicationStatus"`
			Mode              string `json:"ObjectLockMode"`
			Until             string `json:"ObjectLockRetainUntilDate"`
		}

		found, err := c.readOptional("Not Found", &replica, "s3api", "head-object", "--bucket", v.bucket, "--key", ver.key, "--version-id", ver.versionID)
		if err != nil {
			return quietAWS("s3api head-object", err)
		}

		if !found || replica.ReplicationStatus != "REPLICA" || replica.Mode == "" || replica.Until == "" {
			counts["replica"]++
			fmt.Fprintf(w, "%s: 保管庫の replica（在る %t、状態 %s、mode %s、期限 %s）\n", label, found, replica.ReplicationStatus, replica.Mode, replica.Until)

			continue
		}

		counts["COMPLETED"]++
	}

	other := len(versions) - counts["COMPLETED"] - counts["PENDING"] - counts["FAILED"] - counts["NONE"] - counts["replica"]
	r.check(counts["COMPLETED"] == len(versions), fmt.Sprintf("版 %d 件がどれも COMPLETED で、保管庫に同じ key と version ID の replica が保持付きで在る"+
		"（照らせた版 %d、PENDING %d、FAILED %d、状態なし %d、ほかの状態 %d、COMPLETED で replica を照らせない版 %d）",
		len(versions), counts["COMPLETED"], counts["PENDING"], counts["FAILED"], counts["NONE"], other, counts["replica"]))

	return r.result()
}

// checkGuardDutyRetireRemoval は、log-archive のアカウントの資格情報で、workload root が -env を外した昇格の後に、その env の
// 複製の失敗と滞りの alarm（2つの完全な名前）が無く、残す finding のアカウント（対応表から local.guardduty_retired_envs を
// 除いたもの）の複製のルールと alarm が宣言とちょうど一致し、AWSLogs/ の下の prefix が外した env のほかはどれも複製のルールに
// 運ばれることを確かめる（docs/setup/audit-evidence.md の 6 の手順3）。-env が外す env の一覧に
// 無ければ errPrecondition。
func checkGuardDutyRetireRemoval(o options, c *client, w io.Writer) error {
	t, err := readRetireTarget(o, c)
	if err != nil {
		return err
	}

	if !slices.Contains(t.retired, t.env) {
		return xerrors.Wrap(errPrecondition, "workload root の local."+auditRetiredLocal+" に env "+t.env+" がありません。その env を足した昇格の後に確かめます")
	}

	findings, err := findingIDs(t.ids, t.retired)
	if err != nil {
		return err
	}

	v := withFindingAccounts(auditNamesFor(o.project, o.region, t.la, guarddutyLanding), findings)
	r := newReport(w, "GuardDuty の finding のアカウント "+t.env+" を外した後の、GuardDuty の受けの Bucket の複製のルールと alarm")

	gone, err := readMetricAlarms(c, v.landingBase+"-replication-"+t.id+"-failed", v.landingBase+"-replication-"+t.id+"-delayed")
	if err != nil {
		return err
	}

	r.check(len(gone) == 0, fmt.Sprintf("GuardDuty の %s の複製の失敗と滞りの alarm（2つの完全な名前）が無い（%d 件）", t.env, len(gone)))

	steps := []func() error{
		func() error { return checkLandingReplication(c, r, v) },
		func() error { return checkReplicationAlarms(c, r, v) },
		func() error { return checkGuardDutyPrefixes(c, r, v, t.ids[t.writer], retiredIDs(t.ids, t.retired)) },
	}

	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}

	return r.result()
}
