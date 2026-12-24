package main

import (
	"context"
	"debug/buildinfo"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"terraform-aws-boilerplate/scripts/agent-hook/internal/hookpayload"
	"terraform-aws-boilerplate/scripts/lib/gitenv"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// 自動の作り直しの置き場（木の直下からの相対の path）。binary と同じ tmp/bin に置く。
const (
	binaryRel     = "tmp/bin/agent-hook"
	buildLockRel  = "tmp/bin/.agent-hook.build.lock"
	buildStateRel = "tmp/bin/.agent-hook.build.state"
	buildLogRel   = "tmp/bin/.agent-hook.build.log"
	// buildRunningRel は、make agent-hook-build が build の間だけ置く印（.makefiles/agents/codex.mk）。
	buildRunningRel = "tmp/bin/.agent-hook.build.running"
	// buildPrevRel は、make agent-hook-build が build の前の binary を写す置き場。
	buildPrevRel = "tmp/bin/.agent-hook.prev"
	buildTarget  = "agent-hook-build"
)

// 裏の起動の上限。作り直しは Go の cache が空でも収まる長さ、fetch は network の待ちを切る長さ。
const (
	rebuildTimeout = 10 * time.Minute
	fetchTimeout   = time.Minute
	// markerGrace は、作り直しが起動した make が印を置くまでに見込む長さ。
	markerGrace = 30 * time.Second
)

// 古い binary の知らせに添える1行。
const (
	msgRebuildFailed = "前回の自動の作り直しが失敗しました（" + buildLogRel + "）。make agent-hook-build を走らせてください"
	msgBuilding      = "別の build が走っている印があります（" + buildRunningRel + "）。終わるのを待ってください"
)

// 作り直しの結果。
const (
	buildFailed = "failed"
	buildOK     = "ok"
)

// releaseRefspec は、裏の fetch が取るリリースの線の ref。
const releaseRefspec = "+refs/heads/release/*:refs/remotes/origin/release/*"

// buildState は、最後に試した作り直しの source の hash と結果。同じ hash で失敗していれば、source が変わるまで繰り返さない。
type buildState struct {
	Hash   string `json:"hash"`
	Result string `json:"result"`
}

// spawnBackground は、木の binary（-root の木の tmp/bin/agent-hook）を args で、待たずに切り離して起動します。args は
// `<下位コマンド> -root <木>` の形で、木は最後の引数（絶対の path。子は木の直下で起動し、同じ -root を読み直す）。起動する名前は木の直下からの固定の相対の path で、呼び手は先に、走っている
// binary がその binary そのものであることを確かめる（ownBinary）。標準の入出力は捨てる。
func spawnBackground(ctx context.Context, args ...string) error {
	if len(args) < 3 || args[len(args)-2] != "-root" || !filepath.IsAbs(args[len(args)-1]) {
		return xerrors.Wrap(errSpawnArgs, strings.Join(args, " "))
	}
	cmd := exec.CommandContext(context.WithoutCancel(ctx), "./"+binaryRel, args...) //nolint:gosec // G204: 起動するのは木の直下からの固定の相対の path の binary で、引数は固定の下位コマンドと木の直下
	cmd.Dir = args[len(args)-1]
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return xerrors.Wrap(err, args[0])
	}

	return xerrors.Wrap(cmd.Process.Release(), args[0])
}

// errSpawnArgs は、切り離す起動の引数が `<下位コマンド> -root <木>` の形でないこと。
var errSpawnArgs = xerrors.New("切り離す起動の引数の形が違います")

// ownBinary は、いま走っている binary が、木 root の binary（root/tmp/bin/agent-hook）そのものかを返します。別の木の binary
// なら、その木を作り直さない（Claude Code の木と hook の cwd の木を取り違えて、別の木の binary を書き換えないため）。
func ownBinary(e env, root string) bool {
	exe, err := e.executable()
	if err != nil || root == "" {
		return false
	}
	got, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return false
	}
	want, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(binaryRel)))

	return err == nil && got == want
}

// readBuildState は、木 root の作り直しの記録を読みます。無いか読めなければ空。
func readBuildState(root string) buildState {
	var st buildState
	b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(buildStateRel))) //nolint:gosec // G304: 木の直下からの固定の相対の path
	if err != nil || json.Unmarshal(b, &st) != nil {
		return buildState{}
	}

	return st
}

// writeBuildState は、木 root の作り直しの記録を書きます。
func writeBuildState(root string, st buildState) error {
	b, err := json.Marshal(st)
	if err != nil {
		return xerrors.Wrap(err, "state")
	}

	return xerrors.Wrap(os.WriteFile(filepath.Join(root, filepath.FromSlash(buildStateRel)), append(b, '\n'), 0o600), "state")
}

// healStale は、木 root の binary が source と合わないときに、作り直しを裏で1回だけ起動し、知らせを返します。stale は
// 作り直しを起動しなかったときの知らせ、started は起動したときの知らせ（手で build を打たせない文）。いま走っている binary が
// root の binary でなければ起動しない。同じ source の hash で作り直しが失敗していれば、起動せずに失敗を添える。
func healStale(ctx context.Context, e env, root, stale, started string) string {
	if !ownBinary(e, root) {
		return stale
	}
	if hash, err := sourceHash(ctx, root); err == nil {
		if st := readBuildState(root); st.Hash == hash && st.Result == buildFailed {
			return stale + " " + msgRebuildFailed
		}
	}
	if building(root) {
		return stale + " " + msgBuilding
	}
	if e.spawnBackground(ctx, "rebuild", "-root", root) != nil {
		return stale
	}

	return started
}

// ownMarker は、木 root の build の印が、start に起動した自分の make が置いたもの（起動から30秒の内に置かれた）かを返します。
// 後から始めた手の build が置き直した印なら、その build の binary と印に触れない。
func ownMarker(root string, start time.Time) bool {
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(buildRunningRel))) //nolint:gosec // G703: 木の直下からの固定の相対の path

	return err == nil && info.ModTime().Before(start.Add(markerGrace))
}

// builtFresh は、木 root の binary が、source の hash を埋め込んで build を終えたものか（期限が、build を終えた直後に来たか）を
// 返します。binary を起動せず、build の記録（-ldflags）から埋め込んだ値を読む（identity は今の source の hash を計算するので、
// 埋め込んだ値の照合にならない）。
func builtFresh(ctx context.Context, root string) bool {
	info, err := buildinfo.ReadFile(filepath.Join(root, filepath.FromSlash(binaryRel)))
	if err != nil {
		return false
	}
	id := embeddedID(info)
	hash, err := sourceHash(context.WithoutCancel(ctx), root)

	return id != "" && err == nil && id == hash
}

// embeddedID は、build の記録の -ldflags から、`-X main.buildID=` で埋め込んだ値を返します。無ければ空。-trimpath で build した
// binary は -ldflags を記録しないので空になり、期限の後は build を終えていても前の binary へ戻す（安全な側）。
func embeddedID(info *debug.BuildInfo) string {
	for _, st := range info.Settings {
		if st.Key != "-ldflags" {
			continue
		}
		if m := buildIDRe.FindStringSubmatch(st.Value); m != nil {
			return m[1]
		}
	}

	return ""
}

// buildIDRe は、-ldflags の中の `-X main.buildID=<値>` の値。
var buildIDRe = regexp.MustCompile(`-X[= ]main\.buildID=([0-9a-f]+)`)

// building は、木 root で make agent-hook-build が走っている印が、作り直しの上限の内に置かれたものかを返します。recipe は同じ
// 印を `find -mmin -10` で見る（10分は rebuildTimeout と揃える。BSD の find は分を切り上げるので、境では recipe の側が先に古いと
// 読み、作り直しが自分の make に拒まれる向きにはならない）。
func building(root string) bool {
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(buildRunningRel)))

	return err == nil && time.Since(info.ModTime()) < rebuildTimeout
}

// runRebuild は、木 -root の binary を `make agent-hook-build` で作り直します（hook の古さに気づいた binary が、切り離して
// 起動する）。錠を待たずに取り、取れなければ何もしない。いま走っている binary が木の binary でないとき、source が既に binary
// に合うとき、同じ hash で失敗しているときも何もしない。結果は記録に、出力はログに残す。どの場合も 0 で終わる。
func runRebuild(ctx context.Context, args []string, _ hookpayload.Payload, e env) int {
	fs := newFlags("rebuild")
	root := fs.String("root", "", "")
	if fs.Parse(args) != nil || fs.NArg() != 0 || *root == "" || !ownBinary(e, *root) {
		return exitOK
	}
	unlock, ok := tryLock(filepath.Join(*root, filepath.FromSlash(buildLockRel)))
	if !ok {
		return exitOK
	}
	defer unlock()
	hash, err := sourceHash(ctx, *root)
	if err != nil || hash == e.buildID {
		return exitOK
	}
	if st := readBuildState(*root); (st.Hash == hash && st.Result == buildFailed) || building(*root) {
		return exitOK
	}
	result := buildOK
	if e.build(ctx, *root) != nil {
		// 自分の make は終わるときに自分の印を外すので、残っている印は別の build のもの。その build に拒まれた落ちは記録しない。
		if building(*root) {
			return exitOK
		}
		result = buildFailed
	}
	_ = writeBuildState(*root, buildState{Hash: hash, Result: result})

	return exitOK
}

// tryLock は、path に flock を待たずに取ります。取れれば外す関数と true を返す。持ち主が落ちれば OS が外す。
func tryLock(path string) (func(), bool) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // G304: 木の直下からの固定の相対の path
	if err != nil {
		return nil, false
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()

		return nil, false
	}

	return func() { _ = f.Close() }, true
}

// buildTree は、木 root で `make -s agent-hook-build` を rebuildTimeout の内で走らせ、出力をログへ書きます。make を新しい
// process group で起動し、期限では group ごと止める（make だけを止めると recipe が孤児として binary を書き続ける）。止めたときは、
// recipe の落ちの分岐の代わりに、build の前の binary（.agent-hook.prev）を戻し、build の印を外す。
func buildTree(ctx context.Context, root string) error {
	ctx, cancel := context.WithTimeout(ctx, rebuildTimeout)
	defer cancel()
	log, err := os.Create(filepath.Join(root, filepath.FromSlash(buildLogRel))) //nolint:gosec // G304: 木の直下からの固定の相対の path
	if err != nil {
		return xerrors.Wrap(err, "log")
	}
	defer func() { _ = log.Close() }()
	cmd := exec.CommandContext(ctx, "make", "-s", "-C", root, buildTarget) //nolint:gosec // G204: 引数は固定の target と、木の直下
	cmd.Dir = root
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	start := time.Now()
	err = cmd.Run()
	if ctx.Err() != nil && ownMarker(root, start) {
		if !builtFresh(ctx, root) {
			// prev が無ければ Rename は落ち、binary はそのまま残る。
			_ = os.Rename(filepath.Join(root, filepath.FromSlash(buildPrevRel)), filepath.Join(root, filepath.FromSlash(binaryRel))) //nolint:gosec // G703: 木の直下からの固定の相対の path
		}
		_ = os.Remove(filepath.Join(root, filepath.FromSlash(buildRunningRel))) //nolint:gosec // G703: 木の直下からの固定の相対の path
	}

	return xerrors.Wrap(err, buildTarget)
}

// runFetchRelease は、木 -root で、origin のリリースの線の ref を取り直します（セッションの開始で、本体の遅れの数を次の
// セッションで新しくするため）。refs/remotes だけを書き、作業ツリーに触れない。どの誤りも黙って 0 で終わる。
func runFetchRelease(ctx context.Context, args []string, _ hookpayload.Payload, e env) int {
	fs := newFlags("fetch-release")
	root := fs.String("root", "", "")
	if fs.Parse(args) != nil || fs.NArg() != 0 || *root == "" {
		return exitOK
	}
	_ = e.fetch(ctx, *root)

	return exitOK
}

// fetchRelease は、木 root で、リリースの線の ref を fetchTimeout の内で取り直します。hook が渡す GIT_DIR などを外す。
// FETCH_HEAD と自動の maintenance を書かない。認証の問いは、端末の問い（GIT_TERMINAL_PROMPT）と askpass の両方で止める。
// GIT_ASKPASS を空で置くと、git は core.askPass と SSH_ASKPASS に落ちずに端末の問いへ進み、そこで落ちる（空の資格情報を送らない）。
// ssh の askpass は never にする。利用者の ssh の設定と credential helper は上書きしない。
func fetchRelease(ctx context.Context, root string) error {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	environ, err := gitenv.EnvContext(ctx, os.Environ())
	if err != nil {
		return xerrors.Wrap(err, "env")
	}
	cmd := exec.CommandContext(ctx, "git", "-C", root, "-c", "core.hooksPath=/dev/null", "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--no-auto-maintenance", "origin", releaseRefspec) //nolint:gosec // G204: 引数は固定の refspec と、git が答えた作業ツリーの直下
	environ = append(environ, "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "SSH_ASKPASS_REQUIRE=never")
	cmd.Env = environ

	return xerrors.Wrap(cmd.Run(), "fetch")
}

// startedSession は、SessionStart の source が、セッションを始めたか開き直したとき（startup・resume）かを返します。
func startedSession(source string) bool {
	return source == "startup" || source == "resume"
}
