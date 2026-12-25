package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"

	"scripts/lib/publicdiag"
	"scripts/lib/xerrors"
)

// 手元の経路の契機です（ADR-0606 決定19）。
const (
	triggerSCPDenied     = "scp-denied"
	triggerCIUnreachable = "ci-unreachable"
	triggerAdoptionTest  = "adoption-test"
)

const (
	// adoptionTestEnv は、採用の試験の契機を持てる唯一の env です（ADR-0606 決定19）。
	adoptionTestEnv = "dev"
	// maxCredentialFile は、資格情報のファイルの読む上限のバイト数です。
	maxCredentialFile = 64 << 10
	maxBasisBytes     = 2000
	// confirmHeadLen は、確認の打ち込みで求める digest の先頭の文字数です。
	confirmHeadLen = 12
	// confirmUnwritable は、確認の表示を端末へ書けないときの errOutput の詳細です。
	confirmUnwritable = "確認を出せません"
)

var (
	projectPattern           = regexp.MustCompile(`^[a-z0-9]{1,32}$`)
	breakGlassRoleARNPattern = regexp.MustCompile(`^arn:(aws|aws-cn|aws-us-gov):iam::([0-9]{12}):role/break-glass/([a-z0-9]{1,32}-break-glass)$`)
)

// localBasis は、手元の経路の manifest の契機と、その根拠の文です（ADR-0606 決定19）。CI の経路の manifest は持たない。
type localBasis struct {
	Trigger string `json:"trigger"`
	Basis   string `json:"basis"`
}

// breakGlassRoleARN は、roleARN の partition とアカウントの、project の break-glass の role の ARN を返します。roleARN が
// break-glass の role の ARN の形でなければ ok が偽です。
func breakGlassRoleARN(roleARN, project string) (arn string, ok bool) {
	m := breakGlassRoleARNPattern.FindStringSubmatch(roleARN)
	if m == nil {
		return "", false
	}

	return "arn:" + m[1] + ":iam::" + m[2] + ":role/break-glass/" + project + "-break-glass", true
}

// rolePartition は、CI の用途の role か break-glass の role の ARN の partition です。どちらの形でもなければ空です。
func rolePartition(roleARN string) string {
	if m := roleARNPattern.FindStringSubmatch(roleARN); m != nil {
		return m[1]
	}
	if m := breakGlassRoleARNPattern.FindStringSubmatch(roleARN); m != nil {
		return m[1]
	}

	return ""
}

// checkTrigger は、手元の経路の契機が閉じた一覧のもので、採用の試験の契機は env が adoptionTestEnv のときだけで、根拠が
// 空白だけでない、制御文字を含まない UTF-8 の文であることを確かめます。違えば errTrigger です。
func checkTrigger(trigger, basis, env string) error {
	switch trigger {
	case triggerSCPDenied, triggerCIUnreachable:
	case triggerAdoptionTest:
		if env != adoptionTestEnv {
			return xerrors.Wrapf(errTrigger, "採用の試験の契機は env %s だけが持てます", adoptionTestEnv)
		}
	default:
		return xerrors.Wrap(errTrigger, "契機が scp-denied・ci-unreachable・adoption-test のどれでもありません")
	}
	switch {
	case strings.TrimSpace(basis) == "":
		return xerrors.Wrap(errTrigger, "契機の根拠が空か空白だけです")
	case len(basis) > maxBasisBytes || !utf8.ValidString(basis) || strings.ContainsFunc(basis, unicode.IsControl):
		return xerrors.Wrap(errTrigger, "契機の根拠が長すぎるか、UTF-8 でないか、制御文字を含みます")
	}

	return nil
}

// openSession は、CI の経路では OIDC の token で f.RoleARN を引き受け、手元の経路では資格情報のファイルを読みます。
func openSession(ctx context.Context, d deps, workdir string, f commonFlags) (session, error) {
	if f.Local == "" {
		return assumeRole(ctx, d, f.Region, f.RoleARN, f.ExecutionID)
	}

	return localSession(ctx, d, workdir, f)
}

// credentialFile は、AWS CLI の `sts assume-role --output json` の出力のうち、手元の経路が読む部分です。ほかの鍵は読まない。
type credentialFile struct {
	Credentials *struct {
		AccessKeyID     string `json:"AccessKeyId"`
		SecretAccessKey string `json:"SecretAccessKey"`
		SessionToken    string `json:"SessionToken"`
		Expiration      string `json:"Expiration"`
	} `json:"Credentials"`
	AssumedRoleUser *struct {
		AssumedRoleID string `json:"AssumedRoleId"`
		ARN           string `json:"Arn"`
	} `json:"AssumedRoleUser"`
}

// localSession は、手元の経路の資格情報のファイル（f.Local。相対なら workdir から）を読み、その主体が f.RoleARN の
// break-glass の role の、実行 ID を session の名前とする session であることを確かめて、session にします。人の設定・
// 環境の資格情報・STS を読まない（ADR-0606 決定7・19）。開始の時刻は読んだ時刻です。ファイルの形・権限・失効が違えば
// errLocalCredential、主体が違えば errPrincipal です。
func localSession(ctx context.Context, d deps, workdir string, f commonFlags) (session, error) {
	path := f.Local
	if !filepath.IsAbs(path) {
		path = filepath.Join(workdir, path)
	}
	body, err := readCredentialFile(path, os.Getuid())
	if err != nil {
		return session{}, err
	}
	var cf credentialFile
	if err := json.Unmarshal(body, &cf); err != nil {
		return session{}, xerrors.Wrap(errLocalCredential, "JSON として読めません")
	}
	c, u := cf.Credentials, cf.AssumedRoleUser
	if c == nil || u == nil || c.AccessKeyID == "" || c.SecretAccessKey == "" || c.SessionToken == "" {
		return session{}, xerrors.Wrap(errLocalCredential, "資格情報か引き受けた主体の欄が欠けています")
	}
	expires, err := time.Parse(time.RFC3339, c.Expiration)
	if err != nil {
		return session{}, xerrors.Wrap(errLocalCredential, "失効の時刻を読めません")
	}
	expires, now := expires.UTC(), d.now()
	if !now.Before(expires) {
		return session{}, xerrors.Wrap(errLocalCredential, "資格情報が失効しています")
	}
	got, err := checkLocalPrincipal(u.ARN, u.AssumedRoleID, f.RoleARN, f.ExecutionID)
	if err != nil {
		return session{}, err
	}

	s := session{
		ARN: got[0], RoleARN: f.RoleARN, Account: got[2], Partition: got[1], Name: got[4], AssumedRoleID: u.AssumedRoleID,
		AccessKeyID: c.AccessKeyID, Started: now, Expires: expires,
		creds: aws.Credentials{
			AccessKeyID: c.AccessKeyID, SecretAccessKey: c.SecretAccessKey, SessionToken: c.SessionToken, CanExpire: true, Expires: expires,
		},
	}

	return s, checkCallerIdentity(ctx, d.services(f.Region, s).sts, s)
}

// checkCallerIdentity は、session s の資格情報で GetCallerIdentity を1回呼び、STS が返す主体（Arn・Account・UserId）が、
// 資格情報のファイルの自己申告（s の ARN・アカウント・AssumedRoleId）と一致することを確かめます。ファイルの主体の欄は
// 資格情報と別に書き換えられるので、STS に資格情報の持ち主を答えさせる。この要求は session の窓に入り、照合は手元の
// 経路の session ごとに1件を機構自身の要求として除く（identityOwn）。呼べなければ errAssume、違えば errPrincipal です。
func checkCallerIdentity(ctx context.Context, api stsAPI, s session) error {
	if api == nil {
		return xerrors.Wrap(errAssume, "STS の口がありません")
	}
	out, err := api.GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
	if err != nil {
		return awsError(errAssume, "STS", "GetCallerIdentity", err)
	}
	if aws.ToString(out.Arn) != s.ARN || aws.ToString(out.Account) != s.Account || aws.ToString(out.UserId) != s.AssumedRoleID {
		return xerrors.Wrap(errPrincipal, "STS が答えた資格情報の主体が、ファイルの主体と違います")
	}

	return nil
}

// readCredentialFile は、path の最終の要素を辿らずに（O_NOFOLLOW）、FIFO で待たずに（O_NONBLOCK）開き、同じ記述子の
// Fstat で、通常のファイルで、所有者が uid で、group と other の権限の bit を持たないことを確かめて読みます。違えば
// errLocalCredential です。
func readCredentialFile(path string, uid int) ([]byte, error) {
	file, err := os.OpenFile(filepath.Clean(path), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, xerrors.Wrap(errLocalCredential, "ファイルを開けないか、symlink です")
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, xerrors.Wrap(errLocalCredential, "通常のファイルでないか、権限が 0600 より広いです")
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || int64(st.Uid) != int64(uid) {
		return nil, xerrors.Wrap(errLocalCredential, "ファイルの所有者が自分ではありません")
	}
	body, err := io.ReadAll(io.LimitReader(file, maxCredentialFile+1))
	if err != nil || len(body) > maxCredentialFile {
		return nil, xerrors.Wrap(errLocalCredential, "ファイルを読めないか、大きすぎます")
	}

	return body, nil
}

// checkLocalPrincipal は、assumed-role の session の ARN が、roleARN（break-glass の role）の partition・アカウント・
// role の名前の、session の名前が実行 ID の session で、AssumedRoleId が role の ID と実行 ID の組であることを確かめ、
// ARN の部分（全体・partition・アカウント・role の名前・session の名前）を返します。違えば errPrincipal です。
func checkLocalPrincipal(arn, assumedRoleID, roleARN, executionID string) ([]string, error) {
	role := breakGlassRoleARNPattern.FindStringSubmatch(roleARN)
	got := assumedARNPattern.FindStringSubmatch(arn)
	if role == nil || got == nil || got[1] != role[1] || got[2] != role[2] || got[3] != role[3] || got[4] != executionID {
		return nil, xerrors.Wrap(errPrincipal, "session の ARN が、名指した break-glass の role と実行 ID のものではありません")
	}
	if id := assumedRoleIDPattern.FindStringSubmatch(assumedRoleID); id == nil || id[2] != executionID {
		return nil, xerrors.Wrap(errPrincipal, "AssumedRoleId が、role の ID と実行 ID の組ではありません")
	}

	return got, nil
}

// localSessionARN は、手元の経路の manifest m の apply が使う session の ARN です（m の期待する role の break-glass の
// role の、実行 ID の session）。m の期待する role が break-glass の role の形でなければ空です。
func localSessionARN(m manifest) string {
	role := breakGlassRoleARNPattern.FindStringSubmatch(m.ExpectedRole)
	if role == nil || role[1] != m.Partition || role[2] != m.Account {
		return ""
	}

	return "arn:" + m.Partition + ":sts::" + m.Account + ":assumed-role/" + role[3] + "/" + m.ExecutionID
}

// freshCredential は、手元の経路の session s の access key が、plan の session と前の試行のどれとも違うことを確かめます。
// 資格情報は段・試行ごとに取り直す（同じ access key の窓が重なれば、照合が段と試行を分けられない）。違わなければ
// errLocalCredential です。
func freshCredential(s session, m manifest, hist []attemptLog) error {
	if s.AccessKeyID == m.PlanSession.AccessKeyID {
		return xerrors.Wrap(errLocalCredential, "plan の session と同じ資格情報です。段ごとに取り直してください")
	}
	for _, a := range hist {
		if s.AccessKeyID == a.Start.AccessKeyID {
			return xerrors.Wrapf(errLocalCredential, "試行 %d と同じ資格情報です。試行ごとに取り直してください", a.Start.Attempt)
		}
	}

	return nil
}

// requireTerminal は、標準入力が端末であることを確かめます。手元の経路は、端末でなければ書かない（ADR-0606 決定19、
// ADR-0702 決定27）。違えば errNotTerminal です。
func requireTerminal(d deps) error {
	if d.isTerminal == nil || !d.isTerminal() {
		return xerrors.Wrap(errNotTerminal, "手元の経路は端末から起動します")
	}

	return nil
}

// console は、手元の経路の確認の打ち込みを読む端末です。
type console struct {
	in  *bufio.Reader
	out io.Writer
}

// newConsole は、d の標準入力から読み、確認の詳細と促しを d の標準エラー（stderr）に出す端末です。標準出力には、公開して
// よい要約だけを残す。口が無ければ、空の入力と捨てる出力にする。
func newConsole(d deps) console {
	in, out := d.stdin, d.stderr
	if in == nil {
		in = strings.NewReader("")
	}
	if out == nil {
		out = io.Discard
	}

	return console{in: bufio.NewReader(in), out: out}
}

// ask は、prompt を出して1行を読み、前後の空白を落として返します。読めなければ errConfirm です。
func (c console) ask(prompt string) (string, error) {
	if _, err := io.WriteString(c.out, prompt); err != nil {
		return "", xerrors.Wrap(errOutput, confirmUnwritable)
	}
	line, err := c.in.ReadString('\n')
	if err != nil && (!xerrors.Is(err, io.EOF) || line == "") {
		return "", xerrors.Wrap(errConfirm, "打ち込みを読めません")
	}

	return strings.TrimSpace(line), nil
}

// confirm は、digest の先頭 confirmHeadLen 文字と project の名前の打ち込みを求めます。どちらかが違えば errConfirm です。
func (c console) confirm(digest, project string) error {
	head, err := c.ask(fmt.Sprintf("digest の先頭 %d 文字を入力してください: ", confirmHeadLen))
	if err != nil {
		return err
	}
	name, err := c.ask("project の名前を入力してください: ")
	if err != nil {
		return err
	}
	if len(digest) < confirmHeadLen || head != digest[:confirmHeadLen] || name != project {
		return xerrors.Wrap(errConfirm, "digest の先頭か project の名前が違います")
	}

	return nil
}

// confirmApply は、手元の経路の apply の最初の書き込みの前に、契機・根拠・manifest の要約を出し、manifest の digest の
// 先頭と project の名前の打ち込みを求めます（ADR-0606 決定19）。
func (c console) confirmApply(m manifest, digest, version, project string) error {
	if m.Local == nil {
		return xerrors.Wrap(errMismatch, "manifest が手元の経路のものではありません")
	}
	if _, err := fmt.Fprintf(c.out, "手元の経路の apply（ADR-0606 決定19）\n契機: %s\n根拠: %s\nenv=%s region=%s execution_id=%s\nmanifest_digest=%s\nmanifest_version_id=%s\n行: %d 件\n",
		m.Local.Trigger, m.Local.Basis, m.Env, m.Region, m.ExecutionID, digest, version, len(m.Lines)); err != nil {
		return xerrors.Wrap(errOutput, confirmUnwritable)
	}
	if err := printSummaries(c.out, m.Lines); err != nil {
		return err
	}
	for _, l := range m.Lines {
		if err := c.printArgv(l); err != nil {
			return err
		}
	}

	return c.confirm(digest, project)
}

// printArgv は、行 l の番号・action・argv（要素の境界を保つ JSON の配列）を端末に出します。端末は所有者の手元だけに
// 出る面で、決定18 の公開の出力ではないので、対象の ARN を含む argv を出す（ADR-0606 決定15 の「対象・影響」）。
func (c console) printArgv(l manifestLine) error {
	argv, err := canonicalJSON(normalizeSlice(l.Argv))
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(c.out, "行 %d（%s）: %s\n", l.N, l.Action, argv); err != nil {
		return xerrors.Wrap(errOutput, confirmUnwritable)
	}

	return nil
}

// confirmLine は、approve の行 l の送信の前に、行の番号と公開の要約と argv と行の digest を出し、行の digest の先頭と project の
// 名前の打ち込みを求めます（ADR-0606 決定15・19）。確かめた行の digest を返す。
func (c console) confirmLine(l manifestLine, project string) (string, error) {
	ld, err := lineDigest(l)
	if err != nil {
		return "", err
	}
	summary := l.PublicSummary
	if !publicdiag.Valid(summary) {
		summary = "（伏せた要約）"
	}
	if _, err := fmt.Fprintf(c.out, "行 %d は approve の行です: %s\n", l.N, summary); err != nil {
		return "", xerrors.Wrap(errOutput, confirmUnwritable)
	}
	if err := c.printArgv(l); err != nil {
		return "", err
	}
	if _, err := fmt.Fprintf(c.out, "line_digest=%s\n", ld); err != nil {
		return "", xerrors.Wrap(errOutput, confirmUnwritable)
	}

	return ld, c.confirm(ld, project)
}

// lineHooks は、手元の経路の apply が行の実行に足す振る舞いです。CI の経路では零値で、何も足さない。confirm は approve の
// 行を送る前（記録の前）に呼び、stopAfter は採用の試験で受理の直後に止める行の番号です（0 なら止めない）。
type lineHooks struct {
	confirm   func(ctx context.Context, l manifestLine, k int) error
	stopAfter int
}

// lineConfirmRecord は、手元の経路の approve の行の、本人による再確認の記録です（ADR-0606 決定15・19）。その行の
// 読み取りと意図より前に置く。
type lineConfirmRecord struct {
	Attempt        int    `json:"attempt"`
	Line           int    `json:"line"`
	LineDigest     string `json:"line_digest"`
	ManifestDigest string `json:"manifest_digest"`
	VersionID      string `json:"version_id"`
	SessionARN     string `json:"session_arn"`
	Confirmed      string `json:"confirmed"`
}

// localHooks は、手元の経路の apply の行の振る舞いを組みます。approve の行は、打ち込みが合えば再確認の記録を置いてから
// 先へ進み、合わなければその行の記録を何も置かずに errConfirm で止まる。
func localHooks(d deps, con console, lg ledger, m manifest, digest, version, project, sessionARN string, stopAfter int) lineHooks {
	return lineHooks{
		stopAfter: stopAfter,
		confirm: func(ctx context.Context, l manifestLine, k int) error {
			ld, err := con.confirmLine(l, project)
			if err != nil {
				return err
			}
			key, err := recordKey(recordConfirm, m.Env, m.ExecutionID, k, l.N)
			if err != nil {
				return err
			}

			return lg.putJSON(ctx, key, lineConfirmRecord{
				Attempt: k, Line: l.N, LineDigest: ld, ManifestDigest: digest, VersionID: version, SessionARN: sessionARN,
				Confirmed: d.now().UTC().Format(time.RFC3339Nano),
			})
		},
	}
}
