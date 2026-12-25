package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ProtonMail/go-crypto/openpgp"
	"github.com/ProtonMail/go-crypto/openpgp/packet"

	"scripts/lib/misetoml"
	"scripts/lib/toolrun"
	"scripts/lib/xerrors"
)

// awsCLITeamKeyHex は、AWS CLI の配布元が Linux の zip の署名に使う公開鍵（AWS CLI の install の頁が載せる armored の
// 鍵）の armor を外したバイナリを、16進の文字で書いたものです（`xxd -p` の形。空白と改行は読まない）。バイナリのまま
// 置くと、綴りと .editorconfig の検査がその追跡ファイルを走査できない。鍵を差し替えるときは、同じ頁の鍵と指紋を照らし、
// awsCLITeamFingerprint も揃えて直します。
//
//go:embed awscli-team.hex
var awsCLITeamKeyHex string

// awsCLITeamKey は awsCLITeamKeyHex を戻したバイナリの鍵です。16進として読めなければ空で、readKey が落とします。
var awsCLITeamKey = decodeHexKey(awsCLITeamKeyHex)

// decodeHexKey は、空白と改行を除いた16進の文字をバイト列に戻します。読めなければ nil を返します。
func decodeHexKey(text string) []byte {
	b, err := hex.DecodeString(strings.Join(strings.Fields(text), ""))
	if err != nil {
		return nil
	}

	return b
}

// awsCLITeamFingerprint は awsCLITeamKey の主鍵の指紋です。
const awsCLITeamFingerprint = "FB5DB77FD5C118B80511ADA8A6310ACC4672475C"

// awsCLIHost は、AWS CLI の配布物と署名を取る配布元です。
const awsCLIHost = "https://awscli.amazonaws.com/"

// awsCLILinuxArch は、署名を照らす lock の platform と、配布物の名前の arch です。lockfile_platforms との
// 一致は verifyAWSCLI が検めます。
var awsCLILinuxArch = map[string]string{
	"linux-x64":   "x86_64",
	"linux-arm64": "aarch64",
}

// awsCLIUnverifiedPrefix は、配布元が署名を出さないので照らさない platform の接頭辞です（ADR-0503 の保証しないこと）。
const awsCLIUnverifiedPrefix = "macos-"

// maxArtifactBytes は、配布物と署名を読む上限です。配布元が際限なく返しても、読み切る前に止めます。
const maxArtifactBytes = 512 << 20

var errSignature = xerrors.New("AWS CLI の mise.lock の照合値を配布元の署名で確かめられません")

// fetchFunc は url の中身を返します。テストは差し替えます。
type fetchFunc func(url string) ([]byte, error)

// pgpKey は、署名を照らす公開鍵（バイナリ）と、その主鍵の指紋です。
type pgpKey struct {
	binary      []byte
	fingerprint string
}

// signatureDeps は、署名の照合が外へ出る口です。lock の作り直しと signature-check が使います。
type signatureDeps struct {
	// verify は dir の mise.lock の AWS CLI の entry を、配布元の署名で照らします。
	verify func(dir string, out io.Writer) error
	// git は signature-check が base と比べるために git を起動します。
	git toolFunc
}

// repoSignature は、本物の配布元と git を使う signatureDeps です。
var repoSignature = signatureDeps{
	verify: func(dir string, out io.Writer) error {
		return verifyAWSCLI(dir, out, httpFetch, pgpKey{awsCLITeamKey, awsCLITeamFingerprint}, time.Now())
	},
	git: gitCommand,
}

// verifyAWSCLI は、dir の mise.lock の AWS CLI の Linux の platform ごとに、配布物と署名を取り、署名が key の主鍵の
// ものであることと、配布物の sha256 が lock の照合値と一致することを確かめます。照らす platform の集合が
// awsCLILinuxArch と一致しないとき（片側の欠け、未分類の platform）も落とします。
func verifyAWSCLI(dir string, out io.Writer, fetch fetchFunc, key pgpKey, now time.Time) error {
	targets, version, err := awsCLITargets(dir)
	if err != nil {
		return err
	}
	keyring, err := readKey(key, now)
	if err != nil {
		return err
	}

	for _, t := range targets {
		if err := verifyArtifact(t, keyring, key.fingerprint, fetch, now); err != nil {
			return err
		}
	}
	names := make([]string, 0, len(targets))
	for _, t := range targets {
		names = append(names, t.platform)
	}
	fmt.Fprintf(out, "✅ versions: AWS CLI %s の %s の照合値は、配布元の鍵で署名を照らした配布物の値です\n", version, strings.Join(names, "・"))
	fmt.Fprintf(out, "ℹ️ versions: AWS CLI の %s* の pkg は、配布元が署名を出さないので照らしていません\n", awsCLIUnverifiedPrefix)

	return nil
}

// awsTarget は、署名を照らす1つの platform の取得元と照合値です。
type awsTarget struct {
	platform, url, checksum string
}

// awsCLITargets は、dir の mise.toml の lockfile_platforms と mise.lock から、署名を照らす platform を
// lockfile_platforms の順で返します。
func awsCLITargets(dir string) ([]awsTarget, string, error) {
	platforms, found, err := misetoml.LockfilePlatformsFile(filepath.Join(dir, miseFile))
	if err != nil {
		return nil, "", xerrors.Wrap(errSignature, err.Error())
	}
	if !found {
		return nil, "", xerrors.Wrap(errSignature, miseFile+" の [settings] に lockfile_platforms がありません")
	}
	locked, err := misetoml.ParseLockFile(filepath.Join(dir, misetoml.LockFile))
	if err != nil {
		return nil, "", xerrors.Wrap(errSignature, err.Error())
	}

	return awsCLITargetsOf(platforms, locked)
}

func awsCLITargetsOf(platforms []string, locked []misetoml.LockEntry) ([]awsTarget, string, error) {
	i := slices.IndexFunc(locked, func(e misetoml.LockEntry) bool { return e.Key == awsCLITool })
	if i < 0 {
		return nil, "", xerrors.Wrap(errSignature, awsCLITool+" の entry がありません")
	}
	entry := locked[i]

	var targets []awsTarget
	for _, p := range platforms {
		target, ok, err := awsCLITargetOf(entry, p)
		if err != nil {
			return nil, "", err
		}
		if ok {
			targets = append(targets, target)
		}
	}
	for p := range awsCLILinuxArch {
		if !slices.Contains(platforms, p) {
			return nil, "", xerrors.Wrapf(errSignature, "lockfile_platforms に %s がありません", p)
		}
	}

	return targets, entry.Version, nil
}

// awsCLITargetOf は aws-cli の entry の platform p の照らす対象を返します。照らさない platform なら ok は偽。取得元が
// 公式の配布物の url と sha256 の照合値を持たなければ errSignature。
func awsCLITargetOf(entry misetoml.LockEntry, p string) (awsTarget, bool, error) {
	arch, ok := awsCLILinuxArch[p]
	if !ok {
		if strings.HasPrefix(p, awsCLIUnverifiedPrefix) {
			return awsTarget{}, false, nil
		}

		return awsTarget{}, false, xerrors.Wrapf(errSignature, "lockfile_platforms の %q を照らすか照らさないかが決まっていません（awsCLILinuxArch に足すか、照らさない理由を記録する）", p)
	}
	src, ok := entry.Platforms[p]
	if !ok {
		return awsTarget{}, false, xerrors.Wrapf(errSignature, "%s の %s の取得元がありません", awsCLITool, p)
	}
	want := awsCLIHost + "awscli-exe-linux-" + arch + "-" + entry.Version + ".zip"
	if src.URL != want {
		return awsTarget{}, false, xerrors.Wrapf(errSignature, "%s の %s の url は %q です（%s のはず）", awsCLITool, p, src.URL, want)
	}
	if !checksumRe.MatchString(src.Checksum) {
		return awsTarget{}, false, xerrors.Wrapf(errSignature, "%s の %s の照合値 %q が sha256 ではありません", awsCLITool, p, src.Checksum)
	}

	return awsTarget{platform: p, url: src.URL, checksum: src.Checksum}, true, nil
}

// readKey は、バイナリの公開鍵を読み、鍵がちょうど1つで、主鍵の指紋が宣言と一致し、now で失効も期限切れもして
// いないことを確かめます。
func readKey(key pgpKey, now time.Time) (openpgp.EntityList, error) {
	keyring, err := openpgp.ReadKeyRing(bytes.NewReader(key.binary))
	if err != nil {
		return nil, xerrors.Wrap(errSignature, "公開鍵を読めません: "+err.Error())
	}
	if len(keyring) != 1 {
		return nil, xerrors.Wrapf(errSignature, "公開鍵が %d 個です（1つにする）", len(keyring))
	}
	ent := keyring[0]
	if got := fingerprintOf(ent.PrimaryKey); got != key.fingerprint {
		return nil, xerrors.Wrapf(errSignature, "公開鍵の指紋が %s です（宣言は %s）", got, key.fingerprint)
	}
	if ent.Revoked(now) {
		return nil, xerrors.Wrap(errSignature, "公開鍵が失効しています")
	}
	sig, _ := ent.PrimarySelfSignature()
	if sig == nil || ent.PrimaryKey.KeyExpired(sig, now) {
		return nil, xerrors.Wrap(errSignature, "公開鍵の期限が切れています（配布元の頁の新しい鍵へ差し替える）")
	}

	return keyring, nil
}

func fingerprintOf(pk *packet.PublicKey) string {
	return strings.ToUpper(hex.EncodeToString(pk.Fingerprint))
}

// verifyArtifact は1つの platform の配布物と署名を取り、署名と照合値を確かめます。
func verifyArtifact(t awsTarget, keyring openpgp.EntityList, fingerprint string, fetch fetchFunc, now time.Time) error {
	artifact, err := fetch(t.url)
	if err != nil {
		return xerrors.Wrapf(errSignature, "%s の配布物を取れません: %v", t.platform, err)
	}
	sig, err := fetch(t.url + ".sig")
	if err != nil {
		return xerrors.Wrapf(errSignature, "%s の署名を取れません: %v", t.platform, err)
	}
	signer, err := openpgp.CheckDetachedSignature(keyring, bytes.NewReader(artifact), bytes.NewReader(sig), &packet.Config{Time: func() time.Time { return now }})
	if err != nil {
		return xerrors.Wrapf(errSignature, "%s の署名が配布元の鍵のものではありません: %v", t.platform, err)
	}
	if got := fingerprintOf(signer.PrimaryKey); got != fingerprint {
		return xerrors.Wrapf(errSignature, "%s の署名の鍵の指紋が %s です", t.platform, got)
	}
	sum := sha256.Sum256(artifact)
	if got := "sha256:" + hex.EncodeToString(sum[:]); got != t.checksum {
		return xerrors.Wrapf(errSignature, "%s の署名を照らした配布物の照合値は %s で、lock は %s です", t.platform, got, t.checksum)
	}

	return nil
}

// httpFetch は url を GET し、200 の本文を返します。本文が maxArtifactBytes を超えればエラーです。
func httpFetch(url string) ([]byte, error) {
	return fetchLimited(url, maxArtifactBytes)
}

// fetchLimited は url を GET し、200 の本文を返します。本文が limit バイトを超えればエラーで、本文を返しません。
func fetchLimited(url string, limit int) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	// 取得先は awsCLITargetsOf が配布元の url に固定したものなので、ほかの宛先へ移らない。
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, xerrors.Newf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(body) > limit {
		return nil, xerrors.Newf("%d バイトを超えます", limit)
	}

	return body, nil
}

func gitCommand(ctx context.Context, dir string, env []string, _ string, operands ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", operands...) //nolint:gosec // G204: operand は固定のサブコマンドと、呼び手が渡す base の ref と固定のファイル名だけ
	cmd.Dir = dir
	cmd.Env = env

	return cmd
}

// signatureInputFiles は、照合の入力のうち、変わっても署名を照らし直さずに済むかを中身で決められるファイルです。
// これ以外のファイル（鍵・照合の実装・その依存・起動の定義）が変わった変更は、いつも照らします。
var signatureInputFiles = []string{miseFile, misetoml.LockFile}

// checkSignature は、base が空なら root の lock を照らします。base が在れば、base...HEAD で変わったファイルが
// signatureInputFiles に収まり、AWS CLI の照合の入力（awsCLIInputs）が base と同じときだけ、
// 配布元へ要求せずに通します。base を読めないときは落とします。
func checkSignature(root, base string, out io.Writer, sig signatureDeps) error {
	if base == "" {
		return sig.verify(root, out)
	}
	if strings.HasPrefix(base, "-") {
		return xerrors.Wrap(errUsage, "base が - で始まります")
	}
	changed, err := gitOutput(root, sig.git, "diff", "--name-only", "-z", "--no-renames", base+"...HEAD", "--")
	if err != nil {
		return err
	}
	files := slices.DeleteFunc(strings.Split(changed, "\x00"), func(f string) bool { return f == "" })
	if !slices.ContainsFunc(files, func(f string) bool { return !slices.Contains(signatureInputFiles, f) }) {
		same, err := sameAWSCLIInputs(root, base, sig.git)
		if err != nil {
			return err
		}
		if same {
			what := "変わったファイルはありません"
			if len(files) > 0 {
				what = "変わったのは " + strings.Join(files, "・") + " だけ"
			}
			fmt.Fprintf(out, "✅ versions: AWS CLI の照合の入力は %s と同じです（%s）。配布元へ要求していません\n", base, what)

			return nil
		}
	}

	return sig.verify(root, out)
}

// sameAWSCLIInputs は、base と root の作業木で、awsCLIInputs が同じかを返します。
// どちらかを読めなければ落とします（「差分なし」に読み替えない）。
func sameAWSCLIInputs(root, base string, git toolFunc) (bool, error) {
	baseMise, err := gitOutput(root, git, "show", base+":"+miseFile)
	if err != nil {
		return false, err
	}
	baseLock, err := gitOutput(root, git, "show", base+":"+misetoml.LockFile)
	if err != nil {
		return false, err
	}
	headMise, err := os.ReadFile(filepath.Clean(filepath.Join(root, miseFile)))
	if err != nil {
		return false, xerrors.Wrap(errSignature, err.Error())
	}
	headLock, err := os.ReadFile(filepath.Clean(filepath.Join(root, misetoml.LockFile)))
	if err != nil {
		return false, xerrors.Wrap(errSignature, err.Error())
	}
	a, err := awsCLIInputs([]byte(baseMise), []byte(baseLock))
	if err != nil {
		return false, xerrors.Wrap(err, base)
	}
	b, err := awsCLIInputs(headMise, headLock)
	if err != nil {
		return false, err
	}

	return a == b, nil
}

// awsCLIInputs は、照合の入力を1つの文字列に並べます。比べるのは、照らす platform ごとの url と照合値と、lock の
// AWS CLI の entry の区画の字面すべてです（照らさない macOS の欄や、パーサーが読まない欄が変わっても、照らし直しへ送る）。
func awsCLIInputs(mise, lock []byte) (string, error) {
	platforms, found, err := misetoml.LockfilePlatforms(mise)
	if err != nil {
		return "", xerrors.Wrap(errSignature, err.Error())
	}
	if !found {
		return "", xerrors.Wrap(errSignature, miseFile+" の [settings] に lockfile_platforms がありません")
	}
	locked, err := misetoml.ParseLock(lock)
	if err != nil {
		return "", xerrors.Wrap(errSignature, err.Error())
	}
	targets, version, err := awsCLITargetsOf(platforms, locked)
	if err != nil {
		return "", err
	}
	parts := []string{version}
	for _, t := range targets {
		parts = append(parts, t.platform+" "+t.url+" "+t.checksum)
	}
	parts = append(parts, awsCLISections(lock))

	return strings.Join(parts, "\n"), nil
}

func gitOutput(root string, git toolFunc, operands ...string) (string, error) {
	r, err := toolrun.Run(git(context.Background(), root, os.Environ(), "git", operands...))
	if err != nil {
		return "", err
	}
	if r.Code != 0 {
		return "", xerrors.Wrapf(errSignature, "git %s の終了コード %d: %q", strings.Join(operands, " "), r.Code, strings.TrimSpace(r.Combined))
	}

	return r.Stdout, nil
}

// awsCLISections は、lock のうち AWS CLI の entry の区画（`[[tools."aqua:aws/aws-cli"]]` と、その platform の区画）の
// 行を、書かれた順につないで返します。
func awsCLISections(lock []byte) string {
	var b strings.Builder
	in := false
	for line := range strings.Lines(string(lock)) {
		// 見出しの見分け方は misetoml.ParseLock と同じく、前後の空白を外して読む。
		if head := strings.TrimSpace(line); strings.HasPrefix(head, "[") {
			in = strings.HasPrefix(head, `[[tools."`+awsCLITool+`"]]`) || strings.HasPrefix(head, `[tools."`+awsCLITool+`".`)
		}
		if in {
			b.WriteString(line)
		}
	}

	return b.String()
}
