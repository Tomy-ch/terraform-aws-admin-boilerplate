package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

type recordKind int

const (
	recordApproval recordKind = iota
	recordAttemptStart
	recordIntent
	recordResult
	recordAttemptEnd
	recordResolution
)

var (
	recordEnvPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	executionPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
	// assumedRoleIDPattern は、STS が返す AssumedRoleId（`<role の ID>:<session の名前>`）の形です。
	assumedRoleIDPattern = regexp.MustCompile(`^(AROA[0-9A-Z]{1,124}):([A-Za-z0-9+=,.@_-]{2,64})$`)
)

// manifestKey は、plan の session の AssumedRoleId の下の manifest の key `<env>/<role の ID>:<実行 ID>/manifest.json` です。
// 証跡の Bucket は、plan の role に、自分の `${aws:userid}` の下の manifest だけを書かせる（ops-ledger/ADR-0102 決定3）。
// AssumedRoleId の形が違うか、session の名前が実行 ID でなければ errRecordKey です。
func manifestKey(env, executionID, assumedRoleID string) (string, error) {
	if _, err := executionPrefix(env, executionID); err != nil {
		return "", err
	}
	m := assumedRoleIDPattern.FindStringSubmatch(assumedRoleID)
	if m == nil || m[2] != executionID {
		return "", xerrors.Wrap(errRecordKey, "AssumedRoleId が role の ID と実行 ID の組ではありません")
	}

	return env + "/" + assumedRoleID + "/manifest.json", nil
}

// validManifestKey は、key が、env と実行 ID の manifest の key（manifestKey の形）かを返します。
func validManifestKey(key, env, executionID string) bool {
	id, ok := strings.CutPrefix(key, env+"/")
	if !ok {
		return false
	}
	id, ok = strings.CutSuffix(id, "/manifest.json")
	if !ok {
		return false
	}
	want, err := manifestKey(env, executionID, id)

	return err == nil && want == key
}

// checkManifestKey は、manifest に記録した plan の session の AssumedRoleId と、起動の env・実行 ID から組み直した manifest の
// key が、読んだ key と同じかを確かめます。違えば errMismatch です。
func checkManifestKey(m manifest, key, env, executionID string) error {
	want, err := manifestKey(env, executionID, m.PlanSession.AssumedRoleID)
	if err != nil || want != key {
		return xerrors.Wrap(errMismatch, "manifest の plan の session から組み直した key が、読んだ key と違います")
	}

	return nil
}

// executionPrefix は、実行 ID の下の試行の記録の接頭辞 `<env>/<実行 ID>/` です。
func executionPrefix(env, executionID string) (string, error) {
	if !recordEnvPattern.MatchString(env) || !executionPattern.MatchString(executionID) {
		return "", xerrors.Wrap(errRecordKey, "env か実行 ID の形が誤っています")
	}

	return env + "/" + executionID + "/", nil
}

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
// RunID は、その試行を起動した workflow の run、ApprovalDigest は、その試行が使う承認の記録（試行の approval.json）の digest です。
type attemptStartRecord struct {
	Attempt          int    `json:"attempt"`
	ManifestDigest   string `json:"manifest_digest"`
	RunID            string `json:"run_id"`
	ApprovalDigest   string `json:"approval_digest"`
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
// ErrorCode は AWS のエラーの code（成功なら空）。エラーの文と応答の本体は公開しない（ADR-0606 決定18）。NotSent は、
// 意図を記録した後、送る直前の照らし直し（失効・制御ファイルのルール）で送らなかった理由で、そのとき Requests は 0。
type resultRecord struct {
	Attempt    int      `json:"attempt"`
	Line       int      `json:"line"`
	Requests   int      `json:"requests"`
	RequestIDs []string `json:"request_ids"`
	ErrorCode  string   `json:"error_code,omitempty"`
	NotSent    string   `json:"not_sent,omitempty"`
	Written    string   `json:"written"`
}

// resolutionRecord は、前の試行 IntentAttempt で意図だけが残った行を、送り直さずに事後の読み取りで達成と確かめた記録
// です（ADR-0606 決定14 の postcondition）。送信の結果ではない。Observed は事後の観測の字面です。
type resolutionRecord struct {
	Attempt       int    `json:"attempt"`
	Line          int    `json:"line"`
	IntentAttempt int    `json:"intent_attempt"`
	Observed      string `json:"observed"`
	Written       string `json:"written"`
}

// readRecord は、apply が行の前提か事後の読み取りを送る前に置く意図の記録です。Index は、その試行のその行の読み取りの
// 番号で、機構は1行に1回だけ読むので 1 です。送ったかは readResultRecord が示す。
type readRecord struct {
	Attempt int      `json:"attempt"`
	Line    int      `json:"line"`
	Index   int      `json:"index"`
	Argv    []string `json:"argv"`
	Written string   `json:"written"`
}

// readResultRecord は、読み取りの意図の後の記録です。応答を得た読み取りは RequestID を持ち、送る直前の照らし直しで送ら
// なかった読み取りは NotSent（expired か denied）を持つ。どちらでもない読み取り（応答を得られなかった）は記録しない。
type readResultRecord struct {
	Attempt   int    `json:"attempt"`
	Line      int    `json:"line"`
	Index     int    `json:"index"`
	RequestID string `json:"request_id,omitempty"`
	NotSent   string `json:"not_sent,omitempty"`
	Written   string `json:"written"`
}

func recordKey(kind recordKind, env, executionID string, attempt, line int) (string, error) {
	prefix, err := executionPrefix(env, executionID)
	if err != nil {
		return "", err
	}

	base := strings.TrimSuffix(prefix, "/")
	needLine := kind == recordIntent || kind == recordResult || kind == recordResolution
	if attempt < 1 || needLine != (line > 0) || line < 0 {
		return "", xerrors.Wrapf(errRecordKey, "種類 %d に試行 %d と行 %d は合いません", kind, attempt, line)
	}

	switch kind {
	case recordApproval:
		return fmt.Sprintf("%s/attempt-%d/approval.json", base, attempt), nil
	case recordAttemptStart:
		return fmt.Sprintf("%s/attempt-%d/start.json", base, attempt), nil
	case recordIntent:
		return fmt.Sprintf("%s/attempt-%d/line-%d/intent.json", base, attempt, line), nil
	case recordResult:
		return fmt.Sprintf("%s/attempt-%d/line-%d/result.json", base, attempt, line), nil
	case recordAttemptEnd:
		return fmt.Sprintf("%s/attempt-%d/end.json", base, attempt), nil
	case recordResolution:
		return fmt.Sprintf("%s/attempt-%d/line-%d/resolution.json", base, attempt, line), nil
	}

	return "", xerrors.Wrapf(errRecordKey, "知らない種類 %d", kind)
}

func readKey(env, executionID string, attempt, line, index int) (string, error) {
	return readKeyOf(env, executionID, attempt, line, index, ".json")
}

func readResultKey(env, executionID string, attempt, line, index int) (string, error) {
	return readKeyOf(env, executionID, attempt, line, index, ".result.json")
}

func readKeyOf(env, executionID string, attempt, line, index int, suffix string) (string, error) {
	intent, err := recordKey(recordIntent, env, executionID, attempt, line)
	if err != nil {
		return "", err
	}
	if index < 1 {
		return "", xerrors.Wrap(errRecordKey, "読み取りの番号は 1 から始まります")
	}

	return strings.TrimSuffix(intent, "intent.json") + "read-" + strconv.Itoa(index) + suffix, nil
}
