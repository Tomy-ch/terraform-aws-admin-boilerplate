package main

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"time"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	githubAPIDefault = "https://api.github.com"
	githubTimeout    = time.Minute
	resolvedByPost   = "postcondition"
)

var digestPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// applyFlags は、apply の起動の値です。Digest と VersionID は plan が出した manifest の digest と版 ID、RunID は apply を
// 起動した run、ApproveRunID は approve の行の再確認を受けた run です。
type applyFlags struct {
	commonFlags
	Digest       string
	VersionID    string
	Repository   string
	RunID        string
	ApproveRunID string
}

// runApply は、承認した digest の manifest だけを実行します（ADR-0606 決定6・12・14）。書き込みの前に、manifest の
// digest・主体・account・partition・region・binary と制御ファイルの digest・行と制御ファイルの照合・承認の記録・
// 試行の扱いをすべて確かめ、1つでも違えば何も送らない。
func runApply(ctx context.Context, f applyFlags, workdir string, out io.Writer, d deps) error {
	switch {
	case !digestPattern.MatchString(f.Digest):
		return xerrors.Wrapf(errUsage, "-digest %q は64桁の16進ではありません", f.Digest)
	case !versionIDPattern.MatchString(f.VersionID):
		return xerrors.Wrapf(errUsage, "-version-id %q の形が誤っています", f.VersionID)
	case !repositoryPattern.MatchString(f.Repository):
		return xerrors.Wrapf(errUsage, "-repository %q の形が誤っています", f.Repository)
	case !runIDPattern.MatchString(f.RunID):
		return xerrors.Wrapf(errUsage, "-run-id %q の形が誤っています", f.RunID)
	case f.ApproveRunID != "" && !runIDPattern.MatchString(f.ApproveRunID):
		return xerrors.Wrapf(errUsage, "-approve-run-id %q の形が誤っています", f.ApproveRunID)
	}
	api, err := githubAPI(d, f.Repository)
	if err != nil {
		return err
	}
	ctl, err := loadControl(workdir, f.Control, d.now())
	if err != nil {
		return err
	}
	mechanism, err := d.selfDigest()
	if err != nil {
		return xerrors.Wrapf(errRead, "機構の binary の digest を取れません: %v", err)
	}

	s, err := assumeRole(ctx, d, f.Region, f.RoleARN, f.ExecutionID)
	if err != nil {
		return err
	}
	svc := d.services(f.Region, s)
	lg := ledger{api: svc.ledger, bucket: f.Bucket}
	key, err := recordKey(recordManifest, f.Env, f.ExecutionID, 0, 0)
	if err != nil {
		return err
	}
	body, err := lg.get(ctx, key, f.VersionID)
	if err != nil {
		return err
	}
	if digestOf(body) != f.Digest {
		return xerrors.Wrap(errMismatch, "版 ID で読んだ manifest の digest が起動の入力と違います")
	}
	m, err := decodeManifest(body)
	if err != nil {
		return err
	}
	if err := checkManifest(m, f, s, mechanism, ctl.digest, d.now()); err != nil {
		return err
	}
	if err := checkLines(m, ctl.rules, f.Env, d.now()); err != nil {
		return err
	}

	rec, err := buildApproval(api, m, f.Digest, f.VersionID, f.Env, f.RunID, f.ApproveRunID)
	if err != nil {
		return err
	}
	if err := storeApproval(ctx, lg, rec, m, f); err != nil {
		return err
	}

	hist, err := readHistory(ctx, lg, f.Env, f.ExecutionID)
	if err != nil {
		return err
	}
	k, err := nextAttempt(hist, d.now())
	if err != nil {
		return err
	}
	startKey, err := recordKey(recordAttemptStart, f.Env, f.ExecutionID, k, 0)
	if err != nil {
		return err
	}
	start := attemptStartRecord{
		Attempt: k, ManifestDigest: f.Digest, RunID: f.RunID, SessionARN: s.ARN, AccessKeyID: s.AccessKeyID,
		Started: s.Started.UTC().Format(time.RFC3339Nano), CredentialExpiry: s.Expires.UTC().Format(time.RFC3339Nano),
	}
	if err := lg.putJSON(ctx, startKey, start); err != nil {
		if xerrors.Is(err, errRecordExists) {
			return xerrors.Wrapf(errAttemptTaken, "試行 %d はほかの起動が取りました", k)
		}

		return err
	}

	sent, runErr := applyLines(ctx, d, svc, lg, m, hist, k)
	endKey, err := recordKey(recordAttemptEnd, f.Env, f.ExecutionID, k, 0)
	if err == nil {
		err = lg.putJSON(ctx, endKey, attemptEndRecord{Attempt: k, Ended: d.now().UTC().Format(time.RFC3339Nano)})
	}
	printSummaries(out, m.Lines)
	fmt.Fprintf(out, "試行 %d: 送った行 %d / %d\n", k, sent, len(m.Lines))
	if runErr != nil {
		return runErr
	}

	return err
}

// githubAPI は、GitHub の REST の読み手を組みます。根は GITHUB_API_URL（https に限る。無ければ api.github.com）で、
// token は GITHUB_TOKEN です。
func githubAPI(d deps, repository string) (ghactions.API, error) {
	root := d.getenv("GITHUB_API_URL")
	if root == "" {
		root = githubAPIDefault
	}
	u, err := url.Parse(root)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" {
		return ghactions.API{}, xerrors.Wrap(errUsage, "GITHUB_API_URL が https の URL ではありません")
	}
	token := d.getenv("GITHUB_TOKEN")
	if token == "" {
		return ghactions.API{}, xerrors.Wrap(errUsage, "GITHUB_TOKEN がありません")
	}

	return ghactions.NewAPI(ghactions.HTTPGetter{Client: d.http, Token: token, Deadline: d.now().Add(githubTimeout)}, root, repository), nil
}

// checkManifest は、manifest が起動の値・資格情報の主体・機構の binary・制御ファイルと一致し、失効していないことを
// 確かめます。違えば errMismatch か errManifestExpired です。
func checkManifest(m manifest, f applyFlags, s session, mechanism, controlDigest string, now time.Time) error {
	for _, c := range []struct{ name, got, want string }{
		{"format", strconv.Itoa(m.Format), strconv.Itoa(manifestFormat)},
		{"実行 ID", m.ExecutionID, f.ExecutionID},
		{"env", m.Env, f.Env},
		{"リポジトリ", m.Repository, f.Repository},
		{"account", m.Account, s.Account},
		{"partition", m.Partition, s.Partition},
		{"region", m.Region, f.Region},
		{"期待する role", m.ExpectedRole, s.RoleARN},
		{"機構の binary の digest", m.MechanismDigest, mechanism},
		{"制御ファイルの path", m.ControlPath, f.Control},
		{"制御ファイルの digest", m.ControlDigest, controlDigest},
	} {
		if c.got != c.want {
			return xerrors.Wrapf(errMismatch, "manifest の%sが実行の値と違います", c.name)
		}
	}
	expires, err := time.Parse(time.RFC3339, m.Expires)
	if err != nil {
		return xerrors.Wrap(errManifest, "失効の時刻を読めません")
	}
	if !now.Before(expires) {
		return xerrors.Wrapf(errManifestExpired, "%s", m.Expires)
	}

	return nil
}

// checkLines は、manifest の各行を、型付きの操作から生成し直した argv と、planner の前提・再開の型・公開の要約と、
// 制御ファイルの phase: apply の照合（行は manifest と同じ action と rule、前提の読み直しは allow）に照らします。
// 違えば errMismatch か errDenied です（ADR-0606 決定6）。
func checkLines(m manifest, rules []compiledRule, env string, now time.Time) error {
	if len(m.Lines) == 0 {
		return xerrors.Wrap(errManifest, "行が0件です")
	}
	for i, l := range m.Lines {
		if l.N != i+1 {
			return xerrors.Wrapf(errMismatch, "行 %d の番号が %d です", i+1, l.N)
		}
		op, err := parseLine(l.Argv)
		if err != nil {
			return xerrors.Wrapf(errMismatch, "行 %d: %v", l.N, err)
		}
		again, err := generateArgv(l.Op)
		if err != nil || !slices.Equal(again, l.Argv) {
			return xerrors.Wrapf(errMismatch, "行 %d: 操作から生成し直した argv が manifest の argv と違います", l.N)
		}
		g := guards[[2]string{op.Service, op.Operation}]
		readArgv, err := generateArgv(g.read(op.Args))
		if err != nil || len(l.Preconditions) != 1 || !slices.Equal(readArgv, l.Preconditions[0].Argv) {
			return xerrors.Wrapf(errMismatch, "行 %d: 前提が planner の組むものと違います", l.N)
		}
		if pre, err := generateArgv(l.Preconditions[0].Op); err != nil || !slices.Equal(pre, readArgv) {
			return xerrors.Wrapf(errMismatch, "行 %d: 前提の操作から生成し直した argv が違います", l.N)
		}
		if l.Resume != opCatalog[[2]string{op.Service, op.Operation}].resume || l.PublicSummary != lineSummary(op) {
			return xerrors.Wrapf(errMismatch, "行 %d: 再開の型か公開の要約が planner の組むものと違います", l.N)
		}
		if v, ok := op.Args["pending-window-in-days"]; ok {
			if _, err := argInt32(v); err != nil {
				return xerrors.Wrapf(errMismatch, "行 %d: %v", l.N, err)
			}
		}

		d := decide(rules, l.Argv, phaseApply, env, now)
		if d.Action == actionDeny || d.Action != l.Action || d.Rule != l.Rule {
			return xerrors.Wrapf(errDenied, "行 %d: 制御ファイルの照合が manifest と違います（%s %s）", l.N, d.Action, d.Cause)
		}
		if rd := decide(rules, readArgv, phaseApply, env, now); rd.Action != actionAllow {
			return xerrors.Wrapf(errDenied, "行 %d の前提の読み直し: phase: apply で許されません（%s）", l.N, rd.Cause)
		}
	}

	return nil
}

// storeApproval は、承認の記録を approval.json に置きます。既に在れば（再開）、置かれた唯一の版を読み、それが同じ
// digest と版 ID の組の承認であることを確かめる。新しく置いた記録も同じく確かめる。
func storeApproval(ctx context.Context, lg ledger, rec approvalRecord, m manifest, f applyFlags) error {
	if err := checkApproval(rec, m, f.Digest, f.VersionID, f.Env); err != nil {
		return err
	}
	key, err := recordKey(recordApproval, f.Env, f.ExecutionID, 0, 0)
	if err != nil {
		return err
	}
	err = lg.putJSON(ctx, key, rec)
	if !xerrors.Is(err, errRecordExists) {
		return err
	}

	body, err := lg.only(ctx, key)
	if err != nil {
		return err
	}
	var existing approvalRecord
	if err := strictJSON(body, &existing); err != nil {
		return xerrors.Wrapf(errNotApproved, "置かれた承認の記録を読めません: %v", err)
	}

	return checkApproval(existing, m, f.Digest, f.VersionID, f.Env)
}

// nextAttempt は、次の試行の番号を返します。前の試行のどれかが、終了を記録しておらず資格情報も失効していなければ、
// まだ送りうるので errAttemptActive です（何も送らずに終える）。
func nextAttempt(hist []attemptLog, now time.Time) (int, error) {
	for _, a := range hist {
		if a.End != nil {
			continue
		}
		expiry, err := time.Parse(time.RFC3339Nano, a.Start.CredentialExpiry)
		if err != nil {
			return 0, xerrors.Wrapf(errRecord, "試行 %d の資格情報の失効の時刻を読めません", a.Start.Attempt)
		}
		if !now.After(expiry) {
			return 0, xerrors.Wrapf(errAttemptActive, "試行 %d は終了も失効もしていません（%s まで）", a.Start.Attempt, a.Start.CredentialExpiry)
		}
	}

	return len(hist) + 1, nil
}

// lineHistory は、前の試行の記録から、行 n の扱いを返します。結果の在る行は done（AWS のエラーの結果なら failed）、
// 意図だけが在る行は pending です。
func lineHistory(hist []attemptLog, n int) (done, failed, pending bool) {
	for _, a := range hist {
		if r, ok := a.Results[n]; ok {
			done = true
			failed = failed || r.ErrorCode != ""
		}
		if _, ok := a.Intents[n]; ok {
			pending = true
		}
	}

	return done, failed, pending && !done
}

// applyLines は、試行 k で各行を、意図の記録・AWS への送信・結果の記録の順に実行します（ADR-0606 決定14）。前の試行で
// 結果の在る行を飛ばし、意図だけの行を再開の型で扱う。送った行の数を返す。
//
// 止まる場合：前の試行の AWS のエラー（errManifestEnded）、再開の型が送り直さない行（errReplan）、失効（errManifestExpired）、
// 前提の変化（errPrecondition）、意図を記録できない（送らない）、応答か結果の記録を失った（errResultUnknown）、AWS の
// エラー（結果を記録して errAWS）。
func applyLines(ctx context.Context, d deps, svc services, lg ledger, m manifest, hist []attemptLog, k int) (int, error) {
	expires, err := time.Parse(time.RFC3339, m.Expires)
	if err != nil {
		return 0, xerrors.Wrap(errManifest, "失効の時刻を読めません")
	}

	sent := 0
	for _, l := range m.Lines {
		done, failed, pending := lineHistory(hist, l.N)
		switch {
		case failed:
			return sent, xerrors.Wrapf(errManifestEnded, "行 %d は前の試行で AWS がエラーを返しました", l.N)
		case done:
			continue
		case pending && l.Resume == resumePostcondition:
			g := guards[[2]string{l.Op.Service, l.Op.Operation}]
			observed, err := observe(ctx, svc, l.Preconditions[0].Op)
			if err != nil {
				return sent, xerrors.Wrapf(err, "行 %d の事後の読み取り", l.N)
			}
			if observed != g.done {
				return sent, xerrors.Wrapf(errReplan, "行 %d: 前の試行の結果が不明で、事後の状態から達成を確かめられません", l.N)
			}
			key, err := recordKey(recordResult, m.Env, m.ExecutionID, k, l.N)
			if err != nil {
				return sent, err
			}
			if err := lg.putJSON(ctx, key, resultRecord{Attempt: k, Line: l.N, RequestIDs: []string{}, Resolution: resolvedByPost, Written: d.now().UTC().Format(time.RFC3339Nano)}); err != nil {
				return sent, err
			}

			continue
		case pending && l.Resume != resumeToken:
			return sent, xerrors.Wrapf(errReplan, "行 %d: 前の試行の結果が不明で、再開の型 %q は送り直しません", l.N, l.Resume)
		}

		if !d.now().Before(expires) {
			return sent, xerrors.Wrapf(errManifestExpired, "行 %d の前に %s を過ぎました", l.N, m.Expires)
		}
		for _, p := range l.Preconditions {
			if pending {
				break // token の行は、承認の時に固定した同じ要求を送り直す。前の送信で前提は変わりうる。
			}
			observed, err := observe(ctx, svc, p.Op)
			if err != nil {
				return sent, xerrors.Wrapf(err, "行 %d の前提の読み直し", l.N)
			}
			if observed != p.Expect {
				return sent, xerrors.Wrapf(errPrecondition, "行 %d: 前提が plan の時点から変わりました", l.N)
			}
		}
		if err := sendLine(ctx, d, svc, lg, m, l, k); err != nil {
			return sent, err
		}
		sent++
	}

	return sent, nil
}

// sendLine は、1行の意図を記録し、AWS へ1回送り、結果を記録します。意図を記録できなければ送らない。応答の無い失敗と、
// 送った後に結果を記録できないときは errResultUnknown。AWS がエラーを返せば、その code を結果に記録して errAWS。
func sendLine(ctx context.Context, d deps, svc services, lg ledger, m manifest, l manifestLine, k int) error {
	intentKey, err := recordKey(recordIntent, m.Env, m.ExecutionID, k, l.N)
	if err != nil {
		return err
	}
	resultKey, err := recordKey(recordResult, m.Env, m.ExecutionID, k, l.N)
	if err != nil {
		return err
	}
	if err := lg.putJSON(ctx, intentKey, intentRecord{Attempt: k, Line: l.N, Argv: l.Argv, Written: d.now().UTC().Format(time.RFC3339Nano)}); err != nil {
		return xerrors.Wrapf(err, "行 %d の意図を記録できず、送りません", l.N)
	}

	md, sendErr := send(ctx, svc, l.Op)
	r := classify(sendErr, md)
	if !r.Answered {
		return xerrors.Wrapf(errResultUnknown, "行 %d: 応答がありません", l.N)
	}
	res := resultRecord{Attempt: k, Line: l.N, Requests: 1, RequestIDs: []string{}, Written: d.now().UTC().Format(time.RFC3339Nano)}
	if r.RequestID != "" {
		res.RequestIDs = []string{r.RequestID}
	}
	if sendErr != nil {
		res.ErrorCode = r.Code
		if res.ErrorCode == "" {
			res.ErrorCode = "HTTP" + strconv.Itoa(r.Status)
		}
	}
	if err := lg.putJSON(ctx, resultKey, res); err != nil {
		return xerrors.Wrapf(errResultUnknown, "行 %d: 結果を記録できません: %v", l.N, err)
	}
	if sendErr != nil {
		return xerrors.Wrapf(awsError(errAWS, serviceID(l.Op.Service), camelName(l.Op.Operation), sendErr), "行 %d", l.N)
	}

	return nil
}
