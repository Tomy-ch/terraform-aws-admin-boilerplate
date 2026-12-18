package main

import (
	"path/filepath"
	"time"

	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	retentionOnWriteKey     = "sandbox/replica-probe/retention-on-write.txt"
	longRetentionOnWriteKey = "sandbox/replica-probe/long-retention-on-write.txt"
	legalHoldOnWriteKey     = "sandbox/replica-probe/legal-hold-on-write.txt"

	// extendedRetention は、延長と長い保持の拒否の確かめが求める保持の長さ。既定（1日）より長く、通ってしまったときの害を小さくする
	// ために短く置く。
	extendedRetention = 3 * 24 * time.Hour
	// shortRetention は、短い保持の拒否の確かめが書き込みで指定する保持の長さ。既定（1日）より短い。
	shortRetention = time.Hour

	writeStep = "write"

	deleteObjectOp = "delete-object"
)

// lock は、W2 が書いた記録の版への、保持と legal hold を変える要求と版を消す要求、既定と違う日数の保持か legal hold を指定する書き込みが、
// 記録の Bucket の Bucket Policy（resource-based policy）の明示の Deny で拒まれることを確かめます。
//
// 拒否の確かめは対照を置けない（通る要求は、保持を変えるか版を消す）ので、拒否の種類を判定にする。同じ run の write の段が
// 合格（書き込みの拒否が効いていて、W2 の版が在る）のときだけ送る。順と、通ってしまったときの害は denyLock が持つ。
func lock(c clock) func(*replica.Stage) error {
	return func(s *replica.Stage) error {
		rec, err := s.Record()
		if err != nil {
			return err
		}

		l, err := readLedger(rec)
		if err != nil {
			return err
		}

		if !passed(s, writeStep) {
			s.Report.Note("write の段が合格でないので、保持と legal hold を変える要求と版を消す要求を送らない")

			return nil
		}

		return lockRecord(s, c, l)
	}
}

func lockRecord(s *replica.Stage, c clock, l ledger) error {
	versionID, ok, err := recordVersion(s, l)
	if err != nil || !ok {
		return err
	}

	mode, until, ok, err := readRetention(s, l, versionID)

	switch {
	case err != nil || !ok:
		return err
	case mode != defaultMode:
		s.Report.Fail("記録の版の保持が GOVERNANCE でないので、保持を変える要求を送らない")

		return nil
	}

	s.Report.OK("記録の版は1つで、保持は GOVERNANCE")

	return denyLock(s, c, l, versionID, until)
}

func recordVersion(s *replica.Stage, l ledger) (string, bool, error) {
	raw, ae, err := replica.Try(s.Env.AWS, replica.S3Args("list-object-versions", l.bucket, l.region, "--prefix", recordKey)...)

	switch {
	case err != nil:
		return "", false, err
	case ae != nil:
		s.Report.Fail("記録の版を読めない", ae.Fields...)

		return "", false, nil
	}

	versions, markers, err := replica.ParseVersions(raw, false)
	if err != nil {
		return "", false, err
	}

	if len(versions) != 1 || len(markers) != 0 || versions[0].Key != recordKey || versions[0].VersionID == "null" {
		s.Report.Fail("記録の key の版が、delete marker の無い1つの版でない")

		return "", false, nil
	}

	return versions[0].VersionID, true, nil
}

// denyLock は、記録の版 versionID への要求と、既定と違う日数の保持か legal hold を指定する書き込みが、resource-based policy の明示の Deny で
// 拒まれることを確かめます。until は、版のいまの保持の期限。
//
// 順は、通ってしまったときに破棄を妨げないものから。legal hold を OFF にする（何も変えない）、保持の延長（bypass で消せる）、
// 版を指定しない削除（delete marker を置く）、版の削除、bypass を付けた版の削除（版が消える）、既定より短い保持と長い保持を指定する書き込み
// （GOVERNANCE。bypass で消せる）、legal hold を指定する書き込み（OFF を指定するので、通っても hold は掛からない）、同じ期限の
// COMPLIANCE（期限まで誰も消せず、この run の destroy が落ちて複製が残る）。1つでも期待どおりに拒まれなければ、後の要求を
// 送らないので、COMPLIANCE の要求は、ほかの8つの拒否が効いているときだけ送る。
func denyLock(s *replica.Stage, c clock, l ledger, versionID string, until time.Time) error {
	version := []string{"--key", recordKey, "--version-id", versionID}
	retentionArg := func(mode string, t time.Time) string {
		return `{"Mode":"` + mode + `","RetainUntilDate":"` + t.UTC().Format(time.RFC3339Nano) + `"}`
	}
	body := filepath.Join(s.Args.Work, probeFile)
	ifNoneMatch := []string{"--if-none-match", "*"}

	requests := []struct {
		what string
		args []string
	}{
		{"L1: 記録の版の legal hold を書く（OFF にする）要求", replica.S3Args("put-object-legal-hold", l.bucket, l.region, append(version, "--legal-hold", "Status=OFF")...)},
		{"L2: 記録の版の保持を、既定より長く延ばす要求", replica.S3Args("put-object-retention", l.bucket, l.region, append(version, "--retention", retentionArg(defaultMode, c.now().Add(extendedRetention)))...)},
		{"L3: 記録の key を、版を指定せずに消す要求", replica.S3Args(deleteObjectOp, l.bucket, l.region, "--key", recordKey)},
		{"L4: 記録の版を消す要求", replica.S3Args(deleteObjectOp, l.bucket, l.region, version...)},
		{"L5: 記録の版を、保持の bypass を付けて消す要求", replica.S3Args(deleteObjectOp, l.bucket, l.region, append(version, "--bypass-governance-retention")...)},
		{
			"L6: 既定より短い保持（GOVERNANCE）を指定する条件付きの put-object の要求",
			putArgs(l, retentionOnWriteKey, body, append([]string{
				"--object-lock-mode", defaultMode, "--object-lock-retain-until-date", c.now().Add(shortRetention).UTC().Format(time.RFC3339),
			}, ifNoneMatch...)...),
		},
		{
			"L7: 既定より長い保持（GOVERNANCE）を指定する条件付きの put-object の要求",
			putArgs(l, longRetentionOnWriteKey, body, append([]string{
				"--object-lock-mode", defaultMode, "--object-lock-retain-until-date", c.now().Add(extendedRetention).UTC().Format(time.RFC3339),
			}, ifNoneMatch...)...),
		},
		{"L8: legal hold（OFF）を指定する条件付きの put-object の要求", putArgs(l, legalHoldOnWriteKey, body, append([]string{"--object-lock-legal-hold-status", "OFF"}, ifNoneMatch...)...)},
		{"L9: 記録の版の保持を、同じ期限の COMPLIANCE に変える要求", replica.S3Args("put-object-retention", l.bucket, l.region, append(version, "--retention", retentionArg("COMPLIANCE", until))...)},
	}

	if err := s.Env.WriteFile(body, []byte("replica-test probe\n"), 0o600); err != nil {
		return xerrors.Wrap(replica.ErrPrecondition, "要求の本文を書けません")
	}

	for i, r := range requests {
		if err := s.Report.ExpectDenied(s.Env.AWS, r.what, replica.ResourceDeny, r.args...); err != nil {
			return err
		}

		if s.Report.Result() != nil && i < len(requests)-1 {
			s.Report.Note("期待どおりに拒まれなかったので、後の拒否の確かめを送らない")

			return nil
		}
	}

	return nil
}
