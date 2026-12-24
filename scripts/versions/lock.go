package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"

	"terraform-aws-boilerplate/scripts/lib/misetoml"
	"terraform-aws-boilerplate/scripts/lib/toolrun"
	"terraform-aws-boilerplate/scripts/lib/workdir"
	"terraform-aws-boilerplate/scripts/lib/xerrors"

	"gopkg.in/yaml.v3"
)

type toolFunc = toolrun.Func

const (
	stepMiseLock    = "mise-lock"
	stepMiseVersion = "mise-version"
)

var (
	errLock       = xerrors.New("mise.lock が mise.toml の宣言と合いません")
	errLockFailed = xerrors.New("mise lock が失敗しました")
	errLockStale  = xerrors.New("候補を作っている間に mise.toml か mise.lock が変わりました（もう一度 make mise-lock）")
	errLockBusy   = xerrors.New("ほかの make mise-lock が走っています")
	// mise の版が違うと、同じ宣言からでも lock の中身が変わる（新しい mise は npm・pypi の entry に行を足す）。
	errMiseVersion = xerrors.New("mise の版が mise.toml の min_version と違います（宣言の版の mise で走らせる手順は .makefiles/README.md の「直下」の節）")
)

// miseVersionRe は min_version の形です。x.y.z でなければ、照らす版が1つに決まりません。
var miseVersionRe = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// distSource は、配布元の host と、url の path が始まるべき接頭辞の一覧です。
type distSource struct {
	host     string
	prefixes []string
}

// distSources は、配布元を backend のキーから導けない backend と、その配布元です。
var distSources = map[string]distSource{
	"core:python":              {"github.com", []string{"/astral-sh/python-build-standalone/releases/download/"}},
	"core:go":                  {"dl.google.com", []string{"/go/"}},
	"core:node":                {"nodejs.org", []string{"/dist/"}},
	"aqua:hashicorp/terraform": {"releases.hashicorp.com", []string{"/terraform/"}},
	"aqua:aws/aws-cli":         {"awscli.amazonaws.com", []string{"/awscli-exe-", "/AWSCLIV2-"}},
}

func command(ctx context.Context, dir string, env []string, step string, operands ...string) *exec.Cmd {
	args := append([]string{"lock", "--"}, operands...)
	if step == stepMiseVersion {
		args = []string{"--version"}
	}
	cmd := exec.CommandContext(ctx, "mise", args...) //nolint:gosec // G204: operand は mise.toml から読んだ道具のキーで、境の後ろだけに置く。道具と option はリテラル。gosec が境の後ろの operand を区別できるようになれば外す
	cmd.Dir = dir
	cmd.Env = env

	return cmd
}

// lockTools は mise.toml の [tools] のうち、disable_tools に入らない道具のキーを、宣言の順で返します。
// 素の `mise lock` は disable_tools の道具も lock し、.mise/locks/ に npm の lockfile まで書く。
func lockTools(root string) ([]misetoml.Entry, error) {
	path := filepath.Join(root, miseFile)
	entries, err := misetoml.ParseFile(path)
	if err != nil {
		return nil, err
	}
	disabled, _, err := misetoml.DisableToolsFile(path)
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(entries, func(e misetoml.Entry) bool { return slices.Contains(disabled, e.Key) }), nil
}

// candidateDir は、writeLock が候補の lock を作る一時ディレクトリの置き場です（root から見た path）。本来の lock と同じ
// ファイルシステムに置くので、確かめた候補をそのまま rename できます。
const candidateDir = "tmp"

// writeLock は mise.lock を `mise lock` で書き直します。取得元と照合値の解決には上流の API が要るので、
// これを走らせるのは手元だけです。`mise lock` の前に、起動する mise の版を mise.toml の min_version と照らし、
// 違えば何も書かずに落とします（checkMiseVersion）。
//
// 候補は root の下の一時ディレクトリに mise.toml と既存の mise.lock を写して作り、checkLock と verify（AWS CLI の
// 署名の照合）が両方通ったそのファイルだけを root の mise.lock へ rename します。どちらかが落ちれば、root の
// mise.lock は1バイトも変えません（ADR-0503 決定2）。並んで走る writeLock は排他し、置く直前に root の mise.toml と
// mise.lock が写した時点のままかを確かめて、その間の手での編集を古い候補で上書きしません（確かめと置き換えの間の
// 編集は捕まえません）。
func writeLock(root string, out io.Writer, tool toolFunc, tables sourceTables, verify func(dir string, out io.Writer) error) (err error) {
	tools, err := lockTools(root)
	if err != nil {
		return err
	}
	if len(tools) == 0 {
		return xerrors.Wrap(errShape, miseFile+" の [tools] に lock する道具がありません")
	}
	keys := make([]string, 0, len(tools))
	for _, t := range tools {
		keys = append(keys, t.Key)
	}

	parent := filepath.Join(root, candidateDir)
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return xerrors.Wrap(err, parent)
	}
	parent, err = filepath.Abs(parent)
	if err != nil {
		return xerrors.Wrap(err, parent)
	}
	unlock, err := lockExclusive(filepath.Join(parent, "mise-lock.lock"))
	if err != nil {
		return err
	}
	defer func() {
		unlockErr := unlock()
		if err == nil && unlockErr != nil {
			unlockErr = xerrors.Wrap(unlockErr, misetoml.LockFile+" は置き換え済みで、排他の後始末に失敗しました")
		}
		err = xerrors.Join(err, unlockErr)
	}()
	dir, cleanup, err := workdir.Temp(parent, "mise-lock-")
	if err != nil {
		return xerrors.Wrap(err, parent)
	}
	defer cleanup()
	mise, err := copyFile(filepath.Join(root, miseFile), filepath.Join(dir, miseFile), true)
	if err != nil {
		return err
	}
	lock, err := copyFile(filepath.Join(root, misetoml.LockFile), filepath.Join(dir, misetoml.LockFile), false)
	if err != nil {
		return err
	}

	want, err := declaredMise(mise)
	if err != nil {
		return err
	}
	env := lockEnv(os.Environ(), dir, parent)
	path, err := checkMiseVersion(tool, dir, env, want)
	if err != nil {
		return err
	}

	cmd := tool(context.Background(), dir, env, stepMiseLock, keys...)
	cmd.Path = path
	cmd.Stdout, cmd.Stderr = out, out
	code, err := toolrun.Exec(cmd)
	if err != nil {
		return err
	}
	if code != 0 {
		return xerrors.Wrapf(errLockFailed, "mise lock の終了コード %d", code)
	}
	if err := checkLock(dir, tables); err != nil {
		return err
	}
	if err := verify(dir, out); err != nil {
		return err
	}
	if err := unchanged(filepath.Join(root, miseFile), mise); err != nil {
		return err
	}
	if err := unchanged(filepath.Join(root, misetoml.LockFile), lock); err != nil {
		return err
	}

	return xerrors.Wrap(os.Rename(filepath.Join(dir, misetoml.LockFile), filepath.Join(root, misetoml.LockFile)), misetoml.LockFile)
}

// declaredMise は、mise.toml の中身 content の min_version を返します。無い、または x.y.z でなければ errShape です。
func declaredMise(content []byte) (string, error) {
	version, found, err := misetoml.MinVersion(content)
	if err != nil {
		return "", err
	}
	if !found {
		return "", xerrors.Wrap(errShape, miseFile+" に最上位の min_version がありません")
	}
	if !miseVersionRe.MatchString(version) {
		return "", xerrors.Wrap(errShape, "min_version が x.y.z の形をしていません: "+version)
	}

	return version, nil
}

// checkMiseVersion は、mise を `--version` で起動し、終了コード 0 の stdout の先頭の語が want と同じかを確かめ、
// 起動した実行ファイルの path を返します。writeLock はその path で `mise lock` を起動し、照らした実体と lock を
// 書く実体を揃えます。違う、0 以外で終わった、stdout が空のときは errMiseVersion です。
func checkMiseVersion(tool toolFunc, dir string, env []string, want string) (string, error) {
	cmd := tool(context.Background(), dir, env, stepMiseVersion)
	r, err := toolrun.Run(cmd)
	if err != nil {
		return "", err
	}
	if r.Code != 0 {
		return "", xerrors.Wrapf(errMiseVersion, "宣言 %s、mise --version の終了コード %d: %s", want, r.Code, strings.TrimSpace(r.Combined))
	}
	got := "（出力なし）"
	if fields := strings.Fields(r.Stdout); len(fields) > 0 {
		got = fields[0]
	}
	if got != want {
		return "", xerrors.Wrapf(errMiseVersion, "宣言 %s、実際 %s", want, got)
	}

	return cmd.Path, nil
}

// lockEnv は `mise lock` に渡す環境です。base の後ろに足すので、base が同じ名前を持っていても足した値が効きます。
//
// 候補のディレクトリの mise.toml は新しい path なので、mise は信頼の設定が無いと読まない。設定の探索は候補の
// ディレクトリで止め、root の mise.toml と mise.lock を読み書きさせない。
//
// MISE_USE_VERSIONS_HOST=0 は、照合値を mise の版の配信（mise-versions）から取らせず、配布元の照合値から取らせる。
// 配信から取った照合値には checksum_source が付き、checkLock が知らない key として落とす。
func lockEnv(base []string, dir, parent string) []string {
	return append(slices.Clone(base), "MISE_TRUSTED_CONFIG_PATHS="+dir, "MISE_CEILING_PATHS="+parent, "MISE_USE_VERSIONS_HOST=0")
}

// copyFile は src を dst へ写し、写した中身を返します。required でなければ、src が無いときは何もせず nil を返します。
func copyFile(src, dst string, required bool) ([]byte, error) {
	data, err := os.ReadFile(filepath.Clean(src))
	if err != nil {
		if !required && os.IsNotExist(err) {
			return nil, nil
		}

		return nil, xerrors.Wrap(err, src)
	}

	r, err := os.OpenRoot(filepath.Dir(dst))
	if err != nil {
		return nil, xerrors.Wrap(err, dst)
	}
	defer func() { _ = r.Close() }()

	return data, xerrors.Wrap(r.WriteFile(filepath.Base(dst), data, 0o600), dst)
}

// lockExclusive は path を開いて排他の flock を取り、外す関数を返します。ほかが持っていれば errLockBusy です。
// flock はプロセスが終われば外れるので、落ちたプロセスの残した印で止まりません。
func lockExclusive(path string) (func() error, error) {
	f, err := os.OpenFile(filepath.Clean(path), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, xerrors.Wrap(err, path)
	}

	return lockOpened(f, path)
}

// lockOpened は開いた f に排他の flock を取り、外す関数を返します。取れなければ f を閉じます。
//
// 外す関数は LOCK_UN を呼んでから閉じます。fork から exec までの間、子は fd の写しを持つので、閉じるだけでは
// その間ほかが取れません。
func lockOpened(f *os.File, path string) (func() error, error) {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if xerrors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errLockBusy
		}

		return nil, xerrors.Wrap(err, path)
	}

	return func() error {
		unlockErr := syscall.Flock(int(f.Fd()), syscall.LOCK_UN)

		return xerrors.Wrap(xerrors.Join(unlockErr, f.Close()), path)
	}, nil
}

// unchanged は、path の中身が want のままかを確かめます。want が nil なら、path が無いままであることを確かめます。
func unchanged(path string, want []byte) error {
	got, err := os.ReadFile(filepath.Clean(path))
	switch {
	case want == nil && os.IsNotExist(err):
		return nil
	case err != nil && !os.IsNotExist(err):
		return xerrors.Wrap(err, path)
	case want == nil || err != nil || !bytes.Equal(got, want):
		return xerrors.Wrap(errLockStale, path)
	}

	return nil
}

// checkLock は、mise.lock が mise.toml の宣言と同じ道具・版を持ち、lockfile_platforms の各 platform の取得元が
// 宣言の指す配布元であることを検めます。mise.lock は CI とイメージのビルドが道具を引く唯一の出所なので
// （ADR-0503 決定2）、ここで見ない取得元は誰も見ません。
func checkLock(root string, tables sourceTables) error {
	tools, err := lockTools(root)
	if err != nil {
		return err
	}
	if len(tools) == 0 {
		return xerrors.Wrap(errShape, miseFile+" の [tools] に lock する道具がありません")
	}
	platforms, found, err := misetoml.LockfilePlatformsFile(filepath.Join(root, miseFile))
	if err != nil {
		return err
	}
	if !found || len(platforms) == 0 {
		return xerrors.Wrap(errShape, miseFile+" の [settings] に lockfile_platforms がありません")
	}
	locked, err := misetoml.ParseLockFile(filepath.Join(root, misetoml.LockFile))
	if err != nil {
		return err
	}

	byKey := map[string]misetoml.LockEntry{}
	for _, e := range locked {
		byKey[e.Key] = e
	}
	var problems []string
	for _, t := range tools {
		e, ok := byKey[t.Key]
		if !ok {
			problems = append(problems, t.Key+" の entry がありません")

			continue
		}
		delete(byKey, t.Key)
		if e.Version != t.Version {
			problems = append(problems, fmt.Sprintf("%s の版が %s（宣言は %s）", t.Key, e.Version, t.Version))

			continue
		}
		problems = append(problems, checkSources(t.Key, e, platforms, tables)...)
	}
	for _, e := range locked {
		if _, extra := byKey[e.Key]; extra {
			problems = append(problems, e.Key+" は lock する道具ではありません")
		}
	}
	problems = append(problems, orphanEntries(tools, locked, tables)...)
	if len(problems) > 0 {
		return xerrors.Wrap(errLock, strings.Join(problems, "; "))
	}

	return nil
}

// shortBackends は、mise.toml が短い名前で宣言する道具と、その名前が解決されるべき backend です。lock の backend を
// 宣言の側から決めた値と突き合わせるために持ちます —— lock が書いた backend を信じると、backend と url を揃えて
// 別の repo へ向けた lock が通ります。
var shortBackends = map[string]string{
	"actionlint":    "aqua:rhysd/actionlint",
	"golangci-lint": "aqua:golangci/golangci-lint",
	"hadolint":      "aqua:hadolint/hadolint",
	"lefthook":      "aqua:evilmartians/lefthook",
	"shellcheck":    "aqua:koalaman/shellcheck",
	"go":            "core:go",
	"node":          "core:node",
	"python":        "core:python",
}

// unverifiedSources は、配布元が照合値を公開しないので mise.lock に照合値を持てない backend と、その理由です。
// ここに載る道具は TLS だけで配布元を信じて入る。
var unverifiedSources = map[string]string{}

// githubOwners は、github: の backend で取ってよい owner と、その理由です。github: は aqua の registry の定義を
// 経ずに、名指した repo の Release を取る経路なので、新しい owner が mise.toml の1行だけで入らないようにします。
var githubOwners = map[string]string{
	"terraform-linters": "TFLint の公式の org。.tflint.hcl の plugin も同じ org に限る（scripts/tool-cooldown の tflintTrustedOrg）",
}

var checksumRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// sourceTables は、取得元の検査と孤児の検査が使う4つの表です。どの表で検めるかを呼び出し側から受けるために
// 束ねます。
type sourceTables struct {
	short, unverified, githubOwners map[string]string
	dist                            map[string]distSource
}

var repoTables = sourceTables{short: shortBackends, dist: distSources, unverified: unverifiedSources, githubOwners: githubOwners}

// orphanEntries は、shortBackends・distSources・unverifiedSources・githubOwners のうち、宣言のどの道具にも当たらない
// エントリを名指します。消えた道具のエントリが残ると、同じ名前の道具が戻ったとき、照合値の免除などが黙って
// 掛かります。
func orphanEntries(tools []misetoml.Entry, locked []misetoml.LockEntry, tables sourceTables) []string {
	declared := map[string]bool{}
	for _, t := range tools {
		declared[t.Key] = true
	}
	backends := map[string]bool{}
	for _, e := range locked {
		backends[e.Backend] = true
	}
	var problems []string
	for _, key := range slices.Sorted(maps.Keys(tables.short)) {
		if !declared[key] {
			problems = append(problems, "shortBackends の "+key+" は mise.toml の [tools] にありません")
		}
	}
	owners := map[string]bool{}
	for _, t := range tools {
		if name, ok := strings.CutPrefix(t.Key, "github:"); ok {
			owners[strings.SplitN(name, "/", 2)[0]] = true
		}
	}
	for _, owner := range slices.Sorted(maps.Keys(tables.githubOwners)) {
		if !owners[owner] {
			problems = append(problems, "githubOwners の "+owner+" は mise.toml のどの github: の道具にも当たりません")
		}
	}
	for _, table := range []struct {
		name    string
		entries []string
	}{
		{"distSources", slices.Sorted(maps.Keys(tables.dist))},
		{"unverifiedSources", slices.Sorted(maps.Keys(tables.unverified))},
	} {
		for _, b := range table.entries {
			if !backends[b] {
				problems = append(problems, table.name+" の "+b+" は mise.lock のどの backend にも当たりません")
			}
		}
	}

	return problems
}

func expectedBackend(key string, tables sourceTables) (string, bool) {
	if _, ok := repoOf(key); ok {
		return key, true
	}
	if strings.HasPrefix(key, "go:") || strings.HasPrefix(key, "npm:") {
		return key, true
	}
	b, ok := tables.short[key]

	return b, ok
}

// checkSources は1つの道具の backend と、platform ごとの取得元と照合値を検めます。go: と npm: は配布物を持たない
// backend なので、platform を持たないことだけを見ます。
func checkSources(key string, e misetoml.LockEntry, platforms []string, tables sourceTables) []string {
	want, ok := expectedBackend(key, tables)
	if !ok {
		return []string{key + " の解決されるべき backend を決められません（shortBackends に足す）"}
	}
	if e.Backend != want {
		return []string{fmt.Sprintf("%s の backend が %s です（宣言からは %s）", key, e.Backend, want)}
	}
	if strings.HasPrefix(e.Backend, "go:") || strings.HasPrefix(e.Backend, "npm:") {
		if len(e.Platforms) > 0 {
			return []string{key + " は platform の取得元を持たない backend です"}
		}

		return nil
	}
	if name, ok := strings.CutPrefix(e.Backend, "github:"); ok {
		owner := strings.SplitN(name, "/", 2)[0]
		if _, trusted := tables.githubOwners[owner]; !trusted {
			return []string{fmt.Sprintf("%s の owner %s は githubOwners にありません（足すなら理由とともに表へ）", key, owner)}
		}
	}

	var problems []string
	_, unverified := tables.unverified[e.Backend]
	for _, p := range platforms {
		src, ok := e.Platforms[p]
		if !ok || src.URL == "" {
			problems = append(problems, fmt.Sprintf("%s の %s に url がありません", key, p))

			continue
		}
		if msg := checkURL(e.Backend, e.Version, src.URL, tables); msg != "" {
			problems = append(problems, fmt.Sprintf("%s の %s の url %s: %s", key, p, src.URL, msg))
		}
		switch {
		case unverified && src.Checksum != "":
			problems = append(problems, fmt.Sprintf("%s の %s が照合値を持ちます（unverifiedSources から外す）", key, p))
		case !unverified && !checksumRe.MatchString(src.Checksum):
			problems = append(problems, fmt.Sprintf("%s の %s の照合値 %q が sha256 ではありません", key, p, src.Checksum))
		}
	}
	for p := range e.Platforms {
		if !slices.Contains(platforms, p) {
			problems = append(problems, fmt.Sprintf("%s の %s は lockfile_platforms にありません", key, p))
		}
	}

	return problems
}

// checkURL は、url が backend の配布元を https で指し、正規化した path に版を含むかを見ます。問題が無ければ
// 空を返します。
func checkURL(backend, version, raw string, tables sourceTables) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "query・fragment・利用者を持たない https の url ではありません"
	}
	// mise が url を読む WHATWG の解釈は、https の `\` を `/` として扱い、符号化した文字も復号して解決する。
	// Go の解釈と食い違う url は、ここで検めた先と mise が取る先が別になりうるので拒む。
	if strings.Contains(raw, "\\") || u.EscapedPath() != u.Path {
		return "\\ や符号化した文字を含みます"
	}
	if path.Clean(u.Path) != u.Path {
		return "path が正規化されていません"
	}
	if !versionIn(u.Path, version) {
		return "版 " + version + " を含みません"
	}
	if src, ok := tables.dist[backend]; ok {
		if u.Host != src.host || !slices.ContainsFunc(src.prefixes, func(p string) bool { return strings.HasPrefix(u.Path, p) }) {
			return "配布元は " + src.host + strings.Join(src.prefixes, " か "+src.host) + " です"
		}

		return ""
	}
	name, ok := repoOf(backend)
	if !ok {
		return "配布元を決められない backend です"
	}
	if u.Host != "github.com" || !strings.HasPrefix(u.Path, "/"+name+"/releases/download/") {
		return "配布元は github.com/" + name + " の Release です"
	}

	return ""
}

// versionIn は、p の中に version が別の版の一部としてでなく現れるかを見ます。前は数字と `.` 以外、後ろは数字以外
// （`.` なら、その次が数字以外）でなければなりません。`go1.27.4.linux-amd64` は 1.27.4 を含み、`v0.50.0` は 0.5 を
// 含みません。`-rc1` のような後ろの語は、配布物の名前の `-linux` などと区別できないので通します。
func versionIn(p, version string) bool {
	re := regexp.MustCompile(`(?:^|[^0-9.])` + regexp.QuoteMeta(version) + `(?:$|[^0-9.]|\.[^0-9])`)

	return re.MatchString(p)
}

// repoOf は `aqua:owner/repo` と `github:owner/repo` の owner/repo を返します。
func repoOf(key string) (string, bool) {
	for _, prefix := range []string{"aqua:", "github:"} {
		if name, ok := strings.CutPrefix(key, prefix); ok && strings.Count(name, "/") == 1 {
			return name, true
		}
	}

	return "", false
}

const (
	setupMiseAction = ".github/actions/setup-mise/action.yaml"
	toolsDockerfile = "docker/tools/Dockerfile"
	hostToolsMake   = ".makefiles/host-tools.mk"
)

// checkLockedInstalls は、CI とイメージのビルドと手元の導入（host-tools-install）が MISE_LOCKED で道具を入れることを
// 検めます。どれかが外れると、その経路は lock を読まずに上流の API で版を解決し、照合値も確かめません。
func checkLockedInstalls(root string) error {
	var problems []string
	action, err := os.ReadFile(filepath.Clean(filepath.Join(root, setupMiseAction)))
	if err != nil {
		return xerrors.Wrap(err, setupMiseAction)
	}
	if msg := lockedAction(action); msg != "" {
		problems = append(problems, setupMiseAction+": "+msg)
	}
	dockerfile, err := os.ReadFile(filepath.Clean(filepath.Join(root, toolsDockerfile)))
	if err != nil {
		return xerrors.Wrap(err, toolsDockerfile)
	}
	if msg := lockedDockerfile(dockerfile); msg != "" {
		problems = append(problems, toolsDockerfile+": "+msg)
	}
	makefile, err := os.ReadFile(filepath.Clean(filepath.Join(root, hostToolsMake)))
	if err != nil {
		return xerrors.Wrap(err, hostToolsMake)
	}
	if msg := lockedMakefile(makefile); msg != "" {
		problems = append(problems, hostToolsMake+": "+msg)
	}
	if len(problems) > 0 {
		return xerrors.Wrap(errLock, strings.Join(problems, "; "))
	}

	return nil
}

// miseCallRe は、コマンドの位置で mise を呼ぶ行の中の呼び出しです。前は行頭か区切り（`;`・`&`・`|`・`(`）と空白、
// 後ろは同じ行の空白に限ります（文の中の mise の語は拾わない）。Dockerfile の行頭の RUN の後もコマンドの位置です。どのサブコマンドが道具を入れるかを数え上げると、option を挟んだ起動や新しい
// サブコマンドを取りこぼすので、呼び出しそのものを拾います。
var miseCallRe = regexp.MustCompile(`(?m)(?:^[ \t]*(?:RUN[ \t]+)?|[;&|(][ \t]*)mise[ \t]+(\S+)`)

// miseCalls は、text の中の mise の呼び出しのうち、`mise --version` を除いたものの位置を返します。
func miseCalls(text string) []int {
	var at []int
	for _, m := range miseCallRe.FindAllStringSubmatchIndex(text, -1) {
		if text[m[2]:m[3]] == "--version" {
			continue
		}
		at = append(at, m[0])
	}

	return at
}

// lockedAction は、composite action の、mise を呼ぶ step がどれも env の MISE_LOCKED を "1" に持ち、run の本文で
// MISE_LOCKED を書き換えず、そうした step が1つ以上あるかを見ます。問題が無ければ空を返します。
func lockedAction(content []byte) string {
	var action struct {
		Runs struct {
			Steps []struct {
				Name string            `yaml:"name"`
				Run  string            `yaml:"run"`
				Env  map[string]string `yaml:"env"`
			} `yaml:"steps"`
		} `yaml:"runs"`
	}
	if err := yaml.Unmarshal(content, &action); err != nil {
		return "読めません: " + err.Error()
	}
	calls := 0
	for _, st := range action.Runs.Steps {
		if strings.Contains(st.Run, "MISE_LOCKED") {
			return fmt.Sprintf("step %q が run の中で MISE_LOCKED を書き換えます", st.Name)
		}
		if len(miseCalls(st.Run)) == 0 {
			continue
		}
		calls++
		if st.Env["MISE_LOCKED"] != "1" {
			return fmt.Sprintf("step %q が MISE_LOCKED を \"1\" にしていません", st.Name)
		}
	}
	if calls == 0 {
		return "mise を呼ぶ step がありません"
	}

	return ""
}

var lockedAssignRe = regexp.MustCompile(`\bMISE_LOCKED=(\S*)`)

// dockerInstructionRe は、Dockerfile の命令の行の頭です。継続行はこれに当たりません。
var dockerInstructionRe = regexp.MustCompile(`(?i)^\s*([a-z]+)\b`)

// lockedDockerfile は、mise を呼ぶ stage の ENV・ARG の命令が MISE_LOCKED をちょうど1つ 1 に代入し、それが
// その stage で最初に mise を呼ぶより前にあり、mise を呼ぶ stage が1つだけであるかを見ます。`#` で始まる行は
// コメントとして読みません。問題が無ければ空を返します。
func lockedDockerfile(content []byte) string {
	type stage struct {
		assigns  []string
		assigned int
		call     int
	}
	cur := &stage{call: -1}
	stages := []*stage{cur}
	kind := ""
	cont := false
	offset := 0
	for line := range strings.Lines(string(content)) {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			offset += len(line)

			continue
		}
		if !cont {
			kind = ""
			if m := dockerInstructionRe.FindStringSubmatch(line); m != nil {
				kind = strings.ToUpper(m[1])
			}
			if kind == "FROM" {
				cur = &stage{call: -1}
				stages = append(stages, cur)
			}
		}
		if kind == "ENV" || kind == "ARG" {
			for _, m := range lockedAssignRe.FindAllStringSubmatchIndex(line, -1) {
				cur.assigns = append(cur.assigns, line[m[2]:m[3]])
				cur.assigned = offset + m[0]
			}
		}
		if at := miseCalls(line); len(at) > 0 && cur.call < 0 {
			cur.call = offset + at[0]
		}
		cont = strings.HasSuffix(trimmed, "\\")
		offset += len(line)
	}

	var calling []*stage
	for _, st := range stages {
		if st.call >= 0 {
			calling = append(calling, st)
		}
	}
	if len(calling) != 1 {
		return fmt.Sprintf("mise を呼ぶ stage が %d 個です（1つにする）", len(calling))
	}
	st := calling[0]
	if len(st.assigns) != 1 {
		return fmt.Sprintf("mise を呼ぶ stage の ENV・ARG の MISE_LOCKED の代入が %d 件です（1件にする）", len(st.assigns))
	}
	if st.assigns[0] != "1" {
		return "MISE_LOCKED が " + st.assigns[0] + " です"
	}
	if st.assigned > st.call {
		return "MISE_LOCKED の代入が、その stage で最初に mise を呼ぶより後ろにあります"
	}

	return ""
}

// hostToolsTarget は、手元の導入の make の target です。
const hostToolsTarget = "host-tools-install"

// hostToolsLineRes は、手元の導入の target のレシピに置いてよい行の形です（`\` の継続を1行に読み、頭の `@+-` を
// 外した形）。道具を入れる行は、同じコマンドの頭に MISE_LOCKED=1 を持つ1つの mise install だけにする。
var (
	hostToolsInstallRe = regexp.MustCompile(`^MISE_LOCKED=1 mise install "[^"\s]+@[^"\s]+"$`)
	hostToolsOtherRes  = []*regexp.Regexp{
		// mise が在るかを見る行。在れば何もしない。
		regexp.MustCompile(`^command -v mise >/dev/null 2>&1 \|\| \{ echo "[^"]*"; exit 1; \}$`),
		regexp.MustCompile(`^mise reshim$`),
		regexp.MustCompile(`^echo "[^"]*"$`),
	}
	makeTargetRe = regexp.MustCompile(`^([A-Za-z0-9_.%-]+)[ \t]*:`)
	miseWordRe   = regexp.MustCompile(`\bmise\b`)
)

// lockedMakefile は、host-tools-install のレシピの行がどれも hostToolsInstallRe か hostToolsOtherRes の形で、道具を
// 入れる行が1つ以上あり、ほかの target のレシピが mise の語を持たないかを見ます。読めない形の行は、道具を入れて
// いないと言えないので落とします。問題が無ければ空を返します。
func lockedMakefile(content []byte) string {
	type recipe struct{ target, line string }
	var recipes []recipe
	target := ""
	cont := false
	for line := range strings.Lines(string(content)) {
		trimmed := strings.TrimRight(line, "\r\n")
		switch {
		case cont:
			last := &recipes[len(recipes)-1]
			last.line = strings.TrimSpace(last.line) + " " + strings.TrimSpace(strings.TrimSuffix(trimmed, "\\"))
		case strings.HasPrefix(trimmed, "\t"):
			recipes = append(recipes, recipe{target, strings.TrimLeft(strings.TrimPrefix(strings.TrimSuffix(trimmed, "\\"), "\t"), "@+- \t")})
		default:
			cont = false
			if m := makeTargetRe.FindStringSubmatch(trimmed); m != nil {
				target = m[1]
			}

			continue
		}
		cont = strings.HasSuffix(trimmed, "\\")
	}

	installs := 0
	for _, r := range recipes {
		r.line = strings.TrimSpace(r.line)
		if r.target != hostToolsTarget {
			if miseWordRe.MatchString(r.line) || strings.Contains(r.line, "MISE_LOCKED") {
				return fmt.Sprintf("%s のほかの target（%s）のレシピが mise を呼びます: %q", hostToolsTarget, r.target, r.line)
			}

			continue
		}
		if hostToolsInstallRe.MatchString(r.line) {
			installs++

			continue
		}
		if !slices.ContainsFunc(hostToolsOtherRes, func(re *regexp.Regexp) bool { return re.MatchString(r.line) }) {
			return fmt.Sprintf("%s のレシピに、道具を MISE_LOCKED=1 の mise install だけで入れると読めない行があります: %q", hostToolsTarget, r.line)
		}
	}
	if installs == 0 {
		return hostToolsTarget + " に、道具を入れる行がありません"
	}

	return ""
}
