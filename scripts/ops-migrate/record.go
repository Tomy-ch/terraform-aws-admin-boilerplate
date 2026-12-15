package main

import (
	"fmt"
	"regexp"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

type recordKind int

const (
	recordManifest recordKind = iota
	recordApproval
	recordAttemptStart
	recordIntent
	recordResult
	recordAttemptEnd
)

var (
	recordEnvPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	executionPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
)

// approvalRecord は、承認の記録です。manifest の digest と版 ID の組に結び付け、approve の行の本人による再確認を含む
// （ADR-0606 決定12・15）。
type approvalRecord struct {
	ManifestDigest  string           `json:"manifest_digest"`
	VersionID       string           `json:"version_id"`
	Environment     string           `json:"environment"`
	RunID           string           `json:"run_id"`
	Approver        string           `json:"approver"`
	Reconfirmations []reconfirmation `json:"reconfirmations"`
}

// reconfirmation は、approve の行1つの本人による再確認です。
type reconfirmation struct {
	Line       int    `json:"line"`
	LineDigest string `json:"line_digest"`
	RunID      string `json:"run_id"`
	Approver   string `json:"approver"`
}

// AWS へ要求を送る前に試行開始を記録する（ADR-0606 決定14）。
// RunID は、その試行を起動した workflow の run です。
type attemptStartRecord struct {
	Attempt          int    `json:"attempt"`
	ManifestDigest   string `json:"manifest_digest"`
	RunID            string `json:"run_id"`
	SessionARN       string `json:"session_arn"`
	AccessKeyID      string `json:"access_key_id"`
	Started          string `json:"started"`
	CredentialExpiry string `json:"credential_expiry"`
}

type attemptEndRecord struct {
	Attempt int    `json:"attempt"`
	Ended   string `json:"ended"`
}

// 行の意図を記録できなければ、その行の AWS 要求は送らない。
type intentRecord struct {
	Attempt int      `json:"attempt"`
	Line    int      `json:"line"`
	Argv    []string `json:"argv"`
	Token   string   `json:"token,omitempty"`
	Written string   `json:"written"`
}

// resultRecord は、行の結果の記録です。Requests は再試行とページングを含む要求の数、RequestIDs は応答から取れた要求 ID、
// ErrorCode は AWS のエラーの code（成功なら空）。エラーの文と応答の本体は公開しない（ADR-0606 決定18）。Resolution は、
// 前の試行で結果を失った行を、送り直さずに事後の読み取りで達成と確かめたとき postcondition で、そのとき Requests は 0。
type resultRecord struct {
	Attempt    int      `json:"attempt"`
	Line       int      `json:"line"`
	Requests   int      `json:"requests"`
	RequestIDs []string `json:"request_ids"`
	ErrorCode  string   `json:"error_code,omitempty"`
	Resolution string   `json:"resolution,omitempty"`
	Written    string   `json:"written"`
}

func recordKey(kind recordKind, env, executionID string, attempt, line int) (string, error) {
	if !recordEnvPattern.MatchString(env) || !executionPattern.MatchString(executionID) {
		return "", xerrors.Wrapf(errRecordKey, "env %q か実行 ID %q の形が誤っています", env, executionID)
	}

	base := env + "/" + executionID
	needAttempt := kind >= recordAttemptStart && kind <= recordAttemptEnd
	needLine := kind == recordIntent || kind == recordResult
	if needAttempt != (attempt > 0) || needLine != (line > 0) || attempt < 0 || line < 0 {
		return "", xerrors.Wrapf(errRecordKey, "種類 %d に試行 %d と行 %d は合いません", kind, attempt, line)
	}

	switch kind {
	case recordManifest:
		return base + "/manifest.json", nil
	case recordApproval:
		return base + "/approval.json", nil
	case recordAttemptStart:
		return fmt.Sprintf("%s/attempt-%d/start.json", base, attempt), nil
	case recordIntent:
		return fmt.Sprintf("%s/attempt-%d/line-%d/intent.json", base, attempt, line), nil
	case recordResult:
		return fmt.Sprintf("%s/attempt-%d/line-%d/result.json", base, attempt, line), nil
	case recordAttemptEnd:
		return fmt.Sprintf("%s/attempt-%d/end.json", base, attempt), nil
	}

	return "", xerrors.Wrapf(errRecordKey, "知らない種類 %d", kind)
}
