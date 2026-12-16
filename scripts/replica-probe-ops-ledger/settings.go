package main

import (
	"encoding/json"

	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	// sandbox の記録の Bucket の既定の保持（ops-ledger/ADR-0101）。
	defaultMode = "GOVERNANCE"
	defaultDays = 1
)

// settings は、書き込みの前に読める記録の Bucket の設定と拒否を確かめます。Object Lock の既定の保持が GOVERNANCE・1日で
// あること、既定の暗号化が記録の鍵で Bucket Key を使わないこと、TLS でない要求が resource-based policy の明示の Deny で
// 拒まれること（対照は https の同じ要求）。どの要求も読み取り。
func settings(s *replica.Stage) error {
	rec, err := s.Record()
	if err != nil {
		return err
	}

	l, err := readLedger(rec)
	if err != nil {
		return err
	}

	if err := checkObjectLock(s, l); err != nil {
		return err
	}

	if err := checkEncryption(s, l); err != nil {
		return err
	}

	aws := s.Env.AWS
	if err := s.Report.ExpectDenied(aws, "TLS でない（http の endpoint の）list-objects-v2 の要求", replica.ResourceDeny,
		replica.S3Args("list-objects-v2", l.bucket, l.region, "--max-keys", "1", "--endpoint-url", "http://s3."+l.region+".amazonaws.com")...); err != nil {
		return err
	}

	_, _, err = s.Report.ExpectAllowed(aws, "https の list-objects-v2 の要求", replica.S3Args("list-objects-v2", l.bucket, l.region, "--max-keys", "1")...)

	return err
}

// checkObjectLock は、記録の Bucket の Object Lock が有効で、既定の保持が defaultMode・defaultDays であることを確かめます。
func checkObjectLock(s *replica.Stage, l ledger) error {
	out, ae, err := replica.Try(s.Env.AWS, replica.S3Args("get-object-lock-configuration", l.bucket, l.region)...)

	switch {
	case err != nil:
		return err
	case ae != nil:
		s.Report.Fail("記録の Bucket の Object Lock の設定を読めない", ae.Fields...)

		return nil
	}

	var body struct {
		ObjectLockConfiguration *struct {
			ObjectLockEnabled string `json:"ObjectLockEnabled"`
			Rule              *struct {
				DefaultRetention *struct {
					Mode  string `json:"Mode"`
					Days  *int   `json:"Days"`
					Years *int   `json:"Years"`
				} `json:"DefaultRetention"`
			} `json:"Rule"`
		} `json:"ObjectLockConfiguration"`
	}
	if err := json.Unmarshal(out, &body); err != nil || body.ObjectLockConfiguration == nil {
		return xerrors.Wrap(replica.ErrResponse, "s3api get-object-lock-configuration")
	}

	c := body.ObjectLockConfiguration
	if c.ObjectLockEnabled == "Enabled" && c.Rule != nil && c.Rule.DefaultRetention != nil && c.Rule.DefaultRetention.Mode == defaultMode &&
		c.Rule.DefaultRetention.Days != nil && *c.Rule.DefaultRetention.Days == defaultDays && c.Rule.DefaultRetention.Years == nil {
		s.Report.OK("記録の Bucket の Object Lock は有効で、既定の保持は GOVERNANCE・1日")
	} else {
		s.Report.Fail("記録の Bucket の Object Lock の既定の保持が、GOVERNANCE・1日でない")
	}

	return nil
}

// checkEncryption は、記録の Bucket の既定の暗号化が、ルール1つの、記録の鍵の SSE-KMS で、Bucket Key を使わないことを
// 確かめます（Bucket Key を使うと、KMS の CloudTrail に object ごとの記録が残らない。ops-ledger/ADR-0201）。
func checkEncryption(s *replica.Stage, l ledger) error {
	out, ae, err := replica.Try(s.Env.AWS, replica.S3Args("get-bucket-encryption", l.bucket, l.region)...)

	switch {
	case err != nil:
		return err
	case ae != nil:
		s.Report.Fail("記録の Bucket の既定の暗号化を読めない", ae.Fields...)

		return nil
	}

	var body struct {
		ServerSideEncryptionConfiguration *struct {
			Rules []struct {
				ApplyServerSideEncryptionByDefault *struct {
					SSEAlgorithm   string `json:"SSEAlgorithm"`
					KMSMasterKeyID string `json:"KMSMasterKeyID"`
				} `json:"ApplyServerSideEncryptionByDefault"`
				BucketKeyEnabled *bool `json:"BucketKeyEnabled"`
			} `json:"Rules"`
		} `json:"ServerSideEncryptionConfiguration"`
	}
	if err := json.Unmarshal(out, &body); err != nil || body.ServerSideEncryptionConfiguration == nil {
		return xerrors.Wrap(replica.ErrResponse, "s3api get-bucket-encryption")
	}

	rules := body.ServerSideEncryptionConfiguration.Rules
	if len(rules) == 1 && rules[0].ApplyServerSideEncryptionByDefault != nil && rules[0].ApplyServerSideEncryptionByDefault.SSEAlgorithm == "aws:kms" &&
		rules[0].ApplyServerSideEncryptionByDefault.KMSMasterKeyID == l.keyARN && (rules[0].BucketKeyEnabled == nil || !*rules[0].BucketKeyEnabled) {
		s.Report.OK("記録の Bucket の既定の暗号化は、記録の鍵の SSE-KMS で、Bucket Key を使わない")
	} else {
		s.Report.Fail("記録の Bucket の既定の暗号化が、記録の鍵の SSE-KMS で Bucket Key を使わない形でない")
	}

	return nil
}
