package main

import (
	"encoding/json"
	"path/filepath"
	"time"

	"terraform-aws-boilerplate/scripts/lib/awstime"
	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	probeFile = "probe.txt"

	// 書き込みの key。書き手の env（sandbox）の接頭辞の下に置く。outsideKey だけが接頭辞の外。key ごとに1つの要求だけが
	// 書くので、拒まれるはずの要求が通っても、ほかの確かめの key を先に埋めない。
	recordKey        = "sandbox/replica-probe/record.txt"
	unconditionalKey = "sandbox/replica-probe/unconditional.txt"
	namedKeyKey      = "sandbox/replica-probe/named-key.txt"
	outsideKey       = "replica-probe/outside.txt"
	aes256Key        = "sandbox/replica-probe/aes256.txt"
	managedKeyKey    = "sandbox/replica-probe/managed-key.txt"
	otherKeyKey      = "sandbox/replica-probe/other-key.txt"

	// retainTolerance は、書いた時刻から既定の保持の期限までの長さの、許す幅。
	retainTolerance = 5 * time.Minute

	settingsStep = "settings"
	// preconditionFailed は、条件付きの書き込みが既に在る key に当たったときの S3 のエラーコード（HTTP 412）。
	preconditionFailed = "PreconditionFailed"

	// w2Note は、W2 が確かめたことの範囲。ops-ledger/ADR-0201 決定5 の問いの答えは、この行と W2 の結果から読む。
	w2Note = "記録の書き込みの確かめは、kms:Decrypt を IAM でも Key Policy でも持たない同じアカウントの書き手（検証の role）が、" +
		"記録の鍵のデータ鍵の生成だけで単一の put-object を通せるかを見る（ops-ledger/ADR-0201 決定5 の問い）。" +
		"別のアカウントの書き手と、multipart の書き込みは見ない"
)

// write は、書き手の条件付きの書き込みと、書き込みの拒否を確かめます。順は次のとおり。
//
//	W1: If-None-Match の無い put は拒まれる
//	W2: 暗号化の header を省いた条件付きの put は通り、版は記録の鍵で暗号化され、GOVERNANCE・1日で保持される
//	W3: 同じ key への2回目の条件付きの put は 412（PreconditionFailed）で拒まれる（W2 が通ったときだけ送る）
//	W4: 記録の鍵を名指す SSE-KMS の条件付きの put は通る（W6-W8 の対照）
//	W5: 書き手の env の接頭辞の外の key への put は拒まれる
//	W6-W8: AES256・鍵を省いた aws:kms・アクセスログの鍵を名指す put は拒まれる
//
// 通る要求も、拒まれるはずの要求が通ってしまったときも、版は Bucket の既定の保持（GOVERNANCE）の下に入り、destroy が
// bypass で消せる。既定の保持が COMPLIANCE だと消せない版を作るので、同じ run の settings の段が合格のときだけ送る。
func write(c clock) func(*replica.Stage) error {
	return func(s *replica.Stage) error {
		rec, err := s.Record()
		if err != nil {
			return err
		}

		l, err := readLedger(rec)
		if err != nil {
			return err
		}

		if !passed(s, settingsStep) {
			s.Report.Note("settings の段が合格でないので、書き込みの要求を送らない")

			return nil
		}

		return writeTo(s, c, l)
	}
}

// writeTo は、ledger l について、write の確かめを実行します。
func writeTo(s *replica.Stage, c clock, l ledger) error {
	body := filepath.Join(s.Args.Work, probeFile)
	if err := s.Env.WriteFile(body, []byte("replica-test probe\n"), 0o600); err != nil {
		return xerrors.Wrap(replica.ErrPrecondition, "要求の本文を書けません")
	}

	aws, put := s.Env.AWS, func(key string, extra ...string) []string { return putArgs(l, key, body, extra...) }
	ifNoneMatch := []string{"--if-none-match", "*"}

	if err := s.Report.ExpectDenied(aws, "W1: If-None-Match の無い put-object の要求", replica.ResourceDeny, put(unconditionalKey)...); err != nil {
		return err
	}

	s.Report.Note(w2Note)

	before := c.now()

	out, ok, err := s.Report.ExpectAllowed(aws, "W2: 暗号化の header を省いた条件付きの put-object の要求", put(recordKey, ifNoneMatch...)...)
	if err != nil {
		return err
	}

	if ok {
		if err := checkRecordWrite(s, l, out, before, c.now()); err != nil {
			return err
		}

		if err := expectPreconditionFailed(s, "W3: 同じ key への2回目の条件付きの put-object の要求", put(recordKey, ifNoneMatch...)...); err != nil {
			return err
		}
	} else {
		s.Report.Note("W2 が通らなかったので、同じ key への2回目の書き込みを送らない")
	}

	named := append([]string{"--server-side-encryption", "aws:kms", "--ssekms-key-id", l.keyARN}, ifNoneMatch...)
	if _, _, err := s.Report.ExpectAllowed(aws, "W4: 記録の鍵を名指す SSE-KMS の条件付きの put-object の要求", put(namedKeyKey, named...)...); err != nil {
		return err
	}

	for _, r := range []struct {
		what string
		args []string
	}{
		{"W5: 書き手の env の接頭辞の外の key への条件付きの put-object の要求", put(outsideKey, ifNoneMatch...)},
		{"W6: AES256 を指定する条件付きの put-object の要求", put(aes256Key, append([]string{"--server-side-encryption", "AES256"}, ifNoneMatch...)...)},
		{"W7: 鍵を省いて aws:kms を指定する条件付きの put-object の要求", put(managedKeyKey, append([]string{"--server-side-encryption", "aws:kms"}, ifNoneMatch...)...)},
		{
			"W8: アクセスログの鍵を名指す SSE-KMS の条件付きの put-object の要求",
			put(otherKeyKey, append([]string{"--server-side-encryption", "aws:kms", "--ssekms-key-id", l.accessLogKeyARN}, ifNoneMatch...)...),
		},
	} {
		if err := s.Report.ExpectDenied(aws, r.what, replica.ResourceDeny, r.args...); err != nil {
			return err
		}
	}

	return nil
}

// putArgs は、記録の Bucket の key へ body を書く put-object の引数列を、extra を添えて組みます。
func putArgs(l ledger, key, body string, extra ...string) []string {
	return replica.S3Args("put-object", l.bucket, l.region, append([]string{"--key", key, "--body", body}, extra...)...)
}

// checkRecordWrite は、W2 の put-object の応答 out が、記録の鍵の SSE-KMS（Bucket Key なし）の版を返し、その版の保持が
// GOVERNANCE で、期限が書いた時刻（before から after の間）から defaultDays 日（前後 retainTolerance）であることを確かめます。
func checkRecordWrite(s *replica.Stage, l ledger, out []byte, before, after time.Time) error {
	var body struct {
		VersionID            string `json:"VersionId"`
		ServerSideEncryption string `json:"ServerSideEncryption"`
		SSEKMSKeyID          string `json:"SSEKMSKeyId"`
		BucketKeyEnabled     *bool  `json:"BucketKeyEnabled"`
	}
	if err := json.Unmarshal(out, &body); err != nil || body.VersionID == "" || body.VersionID == "null" {
		return xerrors.Wrap(replica.ErrResponse, "s3api put-object: VersionId")
	}

	if body.ServerSideEncryption == "aws:kms" && body.SSEKMSKeyID == l.keyARN && (body.BucketKeyEnabled == nil || !*body.BucketKeyEnabled) {
		s.Report.OK("W2 の版は、記録の鍵の SSE-KMS で、Bucket Key を使わずに暗号化された")
	} else {
		s.Report.Fail("W2 の版の暗号化が、記録の鍵の SSE-KMS で Bucket Key を使わない形でない")
	}

	mode, until, ok, err := readRetention(s, l, body.VersionID)
	if err != nil || !ok {
		return err
	}

	day := defaultDays * 24 * time.Hour
	if mode == defaultMode && !until.Before(before.Add(day-retainTolerance)) && !until.After(after.Add(day+retainTolerance)) {
		s.Report.OK("W2 の版の保持は、GOVERNANCE で書いた時刻から1日")
	} else {
		s.Report.Fail("W2 の版の保持が、GOVERNANCE で書いた時刻から1日でない")
	}

	return nil
}

// readRetention は、記録の key の版 versionID の保持の mode と期限を読み、読めれば true を返します。要求の失敗は Fail にして
// false を返し、読めない応答は replica.ErrResponse にする。
func readRetention(s *replica.Stage, l ledger, versionID string) (string, time.Time, bool, error) {
	out, ae, err := replica.Try(s.Env.AWS, replica.S3Args("get-object-retention", l.bucket, l.region, "--key", recordKey, "--version-id", versionID)...)

	switch {
	case err != nil:
		return "", time.Time{}, false, err
	case ae != nil:
		s.Report.Fail("書いた版の保持を読めない", ae.Fields...)

		return "", time.Time{}, false, nil
	}

	var body struct {
		Retention *struct {
			Mode            string          `json:"Mode"`
			RetainUntilDate json.RawMessage `json:"RetainUntilDate"`
		} `json:"Retention"`
	}
	if err := json.Unmarshal(out, &body); err != nil || body.Retention == nil {
		return "", time.Time{}, false, xerrors.Wrap(replica.ErrResponse, "s3api get-object-retention")
	}

	until, err := awstime.Parse(body.Retention.RetainUntilDate)
	if err != nil || until.IsZero() {
		return "", time.Time{}, false, xerrors.Wrap(replica.ErrResponse, "s3api get-object-retention: RetainUntilDate")
	}

	return body.Retention.Mode, until, true, nil
}

// expectPreconditionFailed は、条件付きの書き込みが、key が既に在ることで 412（PreconditionFailed）で拒まれることを
// 確かめます。通ったか、ほかの理由（409 の ConditionalRequestConflict、明示の Deny など）で失敗したら NG にする。
func expectPreconditionFailed(s *replica.Stage, what string, args ...string) error {
	_, ae, err := replica.Try(s.Env.AWS, args...)

	switch {
	case err != nil:
		return err
	case ae == nil:
		s.Report.Fail(what + "が、拒まれなかった")
	case replica.Field(ae.Fields, "code") == preconditionFailed:
		s.Report.OK(what+"が、412（PreconditionFailed）で拒まれた", ae.Fields...)
	default:
		s.Report.Fail(what+"が、PreconditionFailed でない理由で失敗した", ae.Fields...)
	}

	return nil
}
