package main

import (
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"scripts/lib/xerrors"
)

// retireTarget は、GuardDuty の finding のアカウントを外す手順の確認が読む値。env と id は外す env とそのアカウントの ID、
// writer は宣言の書き手（委任管理者）の env、retired は workload root の local.guardduty_retired_envs、accounts は finding の
// アカウントの対応表と、外す env を除かない対応表。
type retireTarget struct {
	la       auditCaller
	env      string
	id       string
	writer   string
	retired  []string
	accounts guardDutyAccounts
}

// readRetireTarget は、-usecase の workload root の GuardDuty の書き手と外す env の一覧を読み、一覧の全体を共有の parameter で
// 確かめてから、-env を共有の parameter で解く。書き手が無い、-env が書き手の env か管理アカウントの env、一覧か -env が
// 共有の parameter に無いときは errPrecondition。
func readRetireTarget(o options, c *client) (retireTarget, error) {
	if !accountIDsEnv.MatchString(o.env) {
		return retireTarget{}, xerrors.Wrap(errUsage, "-env が env の名前（英小文字で始まる英小文字・数字・ハイフン）ではありません")
	}

	writer, retired, err := readGuardDutyRetirement(o)
	if err != nil {
		return retireTarget{}, err
	}

	switch o.env {
	case writer:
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

	accounts, err := readGuardDutyAccounts(c, la, o.project, org, writer, retired)
	if err != nil {
		return retireTarget{}, err
	}

	if accounts.all[o.env] == "" {
		return retireTarget{}, xerrors.Wrap(errPrecondition, "アカウントの ID の対応表に env "+o.env+" がありません。外す env の対応は、identity root が外すまで共有の一覧に残します")
	}

	return retireTarget{la: la, env: o.env, id: accounts.all[o.env], writer: writer, retired: retired, accounts: accounts}, nil
}

// checkGuardDutyRetireDrain は、log-archive のアカウントの資格情報で、GuardDuty の finding のアカウントから -env を外す前に、
// GuardDuty の受けの Bucket の AWSLogs/<その env のアカウント>/GuardDuty/ の下の現行・非現行の版（0 byte の版を含む）を一覧の
// 終わりまで読み、どの版も複製の状態が COMPLETED で、保管庫に同じ key と version ID の replica が、保管庫の既定の保持の mode
// （COMPLIANCE。audit-evidence/ADR-0101）と、最後の保管庫の読み取りの後に読んだ時刻より後の期限を持つことを確かめる
// （docs/setup/audit-evidence.md の 6 の手順1）。照らせない版は状態ごとの数と版の行に出す。版が0件のときも件数を行に出して通す。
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

	type held struct {
		label, until string
		at           time.Time
	}

	var kept []held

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

		found, err := c.readOptional("Not Found", &replica, "s3api", headObject, flagBucket, v.bucket, "--key", ver.key, flagVersionID, ver.versionID)
		if err != nil {
			return quietAWS(headObjectRead, err)
		}

		until, perr := time.Parse(time.RFC3339Nano, replica.Until)
		if !found || replica.ReplicationStatus != "REPLICA" || replica.Mode != auditRetentionMode || perr != nil {
			counts["replica"]++
			fmt.Fprintf(w, "%s: 保管庫の replica（在る %t、状態 %s、mode %s、期限 %s）\n", label, found, replica.ReplicationStatus, replica.Mode, replica.Until)

			continue
		}

		kept = append(kept, held{label: label, until: replica.Until, at: until})
	}

	now := o.now()

	for _, h := range kept {
		if !h.at.After(now) {
			counts["replica"]++
			fmt.Fprintf(w, "%s: 保管庫の replica（在る true、状態 REPLICA、mode %s、期限 %s）\n", h.label, auditRetentionMode, h.until)

			continue
		}

		counts["COMPLETED"]++
	}

	other := len(versions) - counts["COMPLETED"] - counts["PENDING"] - counts["FAILED"] - counts["NONE"] - counts["replica"]
	r.check(counts["COMPLETED"] == len(versions), fmt.Sprintf("版 %d 件がどれも COMPLETED で、保管庫に同じ key と version ID の replica が "+auditRetentionMode+" の期限内の保持付きで在る"+
		"（照らせた版 %d、PENDING %d、FAILED %d、状態なし %d、ほかの状態 %d、COMPLETED で replica を照らせない版 %d）",
		len(versions), counts["COMPLETED"], counts["PENDING"], counts["FAILED"], counts["NONE"], other, counts["replica"]))

	return r.result()
}

// checkGuardDutyRetireRemoval は、log-archive のアカウントの資格情報で、workload root が -env を外した昇格の後に、その env の
// 複製の失敗と滞りの alarm（2つの完全な名前）が無く、残す finding のアカウント（共有の parameter から
// local.guardduty_retired_envs を除き、管理アカウントを足したもの）の複製のルールと alarm が宣言とちょうど一致し、AWSLogs/ の
// 下の prefix が外した env のほかはどれも複製のルールに運ばれることを確かめる（docs/setup/audit-evidence.md の 6 の手順3）。
// -env が外す env の一覧に無ければ errPrecondition。
func checkGuardDutyRetireRemoval(o options, c *client, w io.Writer) error {
	t, err := readRetireTarget(o, c)
	if err != nil {
		return err
	}

	if !slices.Contains(t.retired, t.env) {
		return xerrors.Wrap(errPrecondition, "workload root の local."+auditRetiredLocal+" に env "+t.env+" がありません。その env を足した昇格の後に確かめます")
	}

	v := withFindingAccounts(auditNamesFor(o.project, o.region, t.la, guarddutyLanding), t.accounts.findings)
	r := newReport(w, "GuardDuty の finding のアカウント "+t.env+" を外した後の、GuardDuty の受けの Bucket の複製のルールと alarm")

	gone := []string{v.landingBase + replicationAlarmInfix + t.id + "-failed", v.landingBase + replicationAlarmInfix + t.id + "-delayed"}

	steps := []func() error{
		func() error { return checkGuardDutyAlarmSet(c, r, v, t.env, gone) },
		func() error { return checkLandingReplication(c, r, v) },
		func() error {
			return checkGuardDutyPrefixes(c, r, v, t.accounts.all[t.writer], retiredIDs(t.accounts.all, t.retired))
		},
	}

	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}

	return r.result()
}

// replicationMetrics は、複製の alarm の名前の末尾から、その alarm が見る AWS/S3 の metric へ（usecases/audit-evidence の
// internal/landing/alarm.tf）。
var replicationMetrics = map[string]string{"failed": "OperationsFailedReplication", "delayed": "ReplicationLatency"}

// alarmSet は、describe-alarms が返す3つの種類の alarm。metric alarm のほかは名前だけを読む。
type alarmSet struct {
	Metric    *[]metricAlarm `json:"MetricAlarms"`
	Composite *[]struct {
		Name string `json:"AlarmName"`
	} `json:"CompositeAlarms"`
	Log *[]struct {
		Name string `json:"AlarmName"`
	} `json:"LogAlarms"`
	Next string `json:"NextToken"`
}

// checkGuardDutyAlarmSet は、GuardDuty の受けの Bucket の複製の alarm を名前の接頭辞（<受けの Bucket の名前の頭>-replication-）で
// metric・composite・log の3つの種類とも読み、外した env（env）の2つの完全な名前 gone の alarm がどの種類にも無く、宣言から
// 組んだ v.replicationAlarms のほかの alarm（metric でない alarm はすべて）が無く、宣言の各名前の metric alarm がただ1つ在り、
// その alarm が名前のアカウントのルールの metric（AWS/S3、RuleId・SourceBucket・DestinationBucket）を見て、通知先が
// ops-notification の Topic だけであることを確かめる。種類の欄が1つも無い応答、続きの token が残る応答、名前の欠けた alarm を
// 含む応答は、無いことの根拠にせず、どの行も出さずに errAWSResponse。
func checkGuardDutyAlarmSet(c *client, r *report, v auditVault, env string, gone []string) error {
	prefix := v.landingBase + replicationAlarmInfix

	var resp alarmSet

	// 種類を指定しない読み取りは metric alarm だけを返す。
	if err := c.read(&resp, "cloudwatch", "describe-alarms", "--alarm-name-prefix", prefix, "--alarm-types", "MetricAlarm", "CompositeAlarm", "LogAlarm"); err != nil {
		return quietAWS("cloudwatch describe-alarms", err)
	}

	if resp.Metric == nil && resp.Composite == nil && resp.Log == nil {
		return xerrors.Wrap(errAWSResponse, "cloudwatch describe-alarms: MetricAlarms・CompositeAlarms・LogAlarms のどれもありません")
	}

	// aws は頁をたどって1つの応答にまとめる。続きの token が残る応答は、一覧の全部ではない。
	if resp.Next != "" {
		return xerrors.Wrap(errAWSResponse, "cloudwatch describe-alarms: 一覧の続きが残っています")
	}

	var metrics []metricAlarm
	if resp.Metric != nil {
		metrics = *resp.Metric
	}

	others := resp.otherNames()
	names := slices.Clone(others)
	extra := len(others)

	for _, a := range metrics {
		names = append(names, a.Name)

		if !slices.Contains(v.replicationAlarms, a.Name) {
			extra++
		}
	}

	if slices.Contains(names, "") {
		return xerrors.Wrap(errAWSResponse, "cloudwatch describe-alarms: 名前の欠けた alarm があります")
	}

	left := 0

	for _, n := range names {
		if slices.Contains(gone, n) {
			left++
		}
	}

	r.check(left == 0, fmt.Sprintf("GuardDuty の %s の複製の失敗と滞りの alarm（2つの完全な名前）が、どの種類にも無い（%d 件）", env, left))
	r.check(extra == 0, fmt.Sprintf("GuardDuty の複製の alarm に、残す finding のアカウントの metric alarm のほかの alarm が無い（%d 件）", extra))

	checkDeclaredReplicationAlarms(r, v, metrics, prefix)

	return nil
}

// otherNames は、composite と log の alarm の名前を、その順に返す。
func (s alarmSet) otherNames() []string {
	var out []string

	if s.Composite != nil {
		for _, a := range *s.Composite {
			out = append(out, a.Name)
		}
	}

	if s.Log != nil {
		for _, a := range *s.Log {
			out = append(out, a.Name)
		}
	}

	return out
}

// checkDeclaredReplicationAlarms は、宣言の各名前（v.replicationAlarms）の metric alarm が metrics にただ1つ在り、その alarm が
// 名前から prefix を除いたアカウントのルールの metric を見て、通知先が v.topicARN だけであることを行にする。
func checkDeclaredReplicationAlarms(r *report, v auditVault, metrics []metricAlarm, prefix string) {
	for i, name := range v.replicationAlarms {
		var got []metricAlarm

		for _, a := range metrics {
			if a.Name == name {
				got = append(got, a)
			}
		}

		label := v.alarmLabels[i]
		r.check(len(got) == 1, fmt.Sprintf("%sの alarm がただ1つ在る（%d 件）", label, len(got)))

		if len(got) == 1 {
			r.check(watchesReplicationRule(got[0], v, strings.TrimPrefix(name, prefix)) && got[0].notifiesOnly(v.topicARN),
				label+"の alarm が、そのアカウントのルールの複製の metric（AWS/S3 の RuleId・SourceBucket・DestinationBucket）を見て、通知先が ops-notification の Topic だけ")
		}
	}
}

// watchesReplicationRule は、alarm a が、名前の末尾 suffix（<アカウント>-failed か <アカウント>-delayed）のアカウントの GuardDuty の複製の
// ルールの metric を、受けの Bucket から保管庫への複製について見ること。
func watchesReplicationRule(a metricAlarm, v auditVault, suffix string) bool {
	cut := strings.LastIndex(suffix, "-")
	if cut < 0 {
		return false
	}

	metric, ok := replicationMetrics[suffix[cut+1:]]
	want := map[string]string{"RuleId": guarddutyLanding.rule + "-" + suffix[:cut], "SourceBucket": v.landing, "DestinationBucket": v.bucket}
	got := map[string]string{}

	for _, d := range a.Dimensions {
		got[d.Name] = d.Value
	}

	return ok && a.Namespace == "AWS/S3" && a.MetricName == metric && len(a.Dimensions) == len(want) && maps.Equal(got, want)
}
