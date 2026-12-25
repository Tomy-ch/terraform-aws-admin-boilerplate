// Package main は、リリースタグとリリースブランチを作成するツール。
//
//	tag    -bump <patch|minor|major> -next <種別>        基点のブランチの先頭を固定し、必須の検査の記録が達成なら
//	                                                     その commit にタグを打ち、記録を添えた GitHub Release を作り、
//	                                                     同じ commit から次の release の線を切ってデフォルトブランチにする
//	tag    -version <vX.Y.Z> -next <種別>                指定の版で同じことをする（タグが無い初回はこちら）
//	tag    -resume <vX.Y.Z>                              打ったタグの Release と記録の asset の欠けだけを足す
//	tag    -resume-line <vX.Y.Z> -next <種別>            公開したタグの次の線の欠けた段（作成・切り替え・確かめ）だけを足す
//	branch -bump <patch|minor|major> -line <役割>        次バージョンの線を切り、デフォルトブランチに設定する
//
// -next は、打つタグの版から次の線の版を決める種別（patch / minor / major）で、省略できない。none は線を切らずに
// タグだけを打つ（既に次の線があるときの hotfix の patch など）。省略と不正は、リポジトリの直下を確かめる前と、git と
// gh に触れる前に止める。
//
// 基点のブランチ（release_base）、線の役割（release / hotfix）の接頭辞、版の形は、分岐のパターンの宣言
// （`.github/settings/branches.json`、ADR-0603 決定1）を直下から読む。
//
// -bump は `git tag` の最新の版を起点に次バージョンを決める。-version は
// 既存のどのタグよりも新しい版だけを受け付け、-bump と同時には指定できない。
//
// タグの前に、管理側の usecase ごとの必須の検査を、固定した commit について走らせて記録を作り、未達ならタグを
// 打たずに止まる（ADR-0601 決定25。段は record.go）。次の線は、Release に添えた記録を読み戻せた後にだけ切る。
// 記録の workflow を起動する前（基点の先頭で）と、タグを打つ前と ref を作る直前（固定した commit で）に、デフォルト
// ブランチが切る線より古い release の線で、その線に基点から届かない commit が無く、次の線が origin に無いことを
// 確かめ、ref を作る直前には基点の先頭が固定した commit のままであることも確かめる。線は、手元のブランチを作らず、
// 固定した commit を指す ref を GitHub の refs API で新しく作る（既に在る ref は更新しない。在る ref がタグの commit を
// 指していれば作成済みとして続け、別の commit なら人の判断を求めて止まる）。最後にデフォルトブランチと線の先頭を読み直す。
// branch の線は git push で作る。
//
// -resume-line は、線が無ければ基点の先頭が固定した commit のままのときだけ作り、線が固定した commit に在るなら基点を
// 問わずにデフォルトブランチを切り替える（古い線に届かない commit があれば、運ぶべきものとして出す）。書き込む前に
// push と管理者の権限を確かめる。
//
// 取り消しの効かない操作（タグの push / Release の作成 / デフォルトブランチの切り替え）を
// 含むため、make のレシピではなくここに在る。理由は scripts/README.md の release 行。
//
// git / gh はホストの認証情報を使うため、ツールランナーではなくホストで実行する。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"scripts/lib/branchdecl"
	"scripts/lib/ghactions"
	"scripts/lib/releaserecord"
	"scripts/lib/reporoot"
	"scripts/lib/xerrors"
)

// git と gh の引数の字面。
const (
	remotePrefix = "origin/"
	headsPrefix  = "refs/heads/"
	apiRepos     = "repos/"
	cmdRevParse  = "rev-parse"
	flagVerify   = "--verify"
	flagTags     = "--tags"
	flagRepo     = "--repo"
)

// flagResumeLine は、次の線の欠けた段を足す版を受け取る flag の名前。
const flagResumeLine = "resume-line"

// lineHeadFormat は、線の先頭が期待した commit と違うことを、線・期待・観測の順に添える形。
const lineHeadFormat = "%s の先頭 期待 %s・観測 %s"

const (
	releaseNoteDir = ".github/release"
	// commandTimeout は、git / gh 1 コマンドあたりの上限。push や Release 作成は
	// ネットワーク越しのため、対話が無い前提で余裕を持たせる。
	commandTimeout = 120 * time.Second

	// lsRemoteNotFound は `git ls-remote --exit-code` が「一致が無い」ときに返す終了コード。
	// それ以外の非ゼロの扱いは remoteBranchExists を参照。
	lsRemoteNotFound = 2
)

var (
	errNoTag          = xerrors.New("❌ リリースタグが存在しません。最初のタグは -version vX.Y.Z（make tag-version VERSION=vX.Y.Z）で版を指定して打ってください")
	errNoTagForBranch = xerrors.New("❌ 最新のリリースタグを取得できませんでした。初期タグ作成が必要です\n" +
		"➡️ 先に make tag-version VERSION=vX.Y.Z で最初のタグを打ってから再実行してください")
	errUnknownBump        = xerrors.New("unknown -bump (patch / minor / major)")
	errVersionWithBump    = xerrors.New("❌ -version と -bump は同時に指定できません")
	errVersionFormat      = xerrors.New("❌ -version は vX.Y.Z の形で指定してください")
	errVersionExists      = xerrors.New("は既にタグとして存在します")
	errVersionNotNewer    = xerrors.New("は最新のタグより新しくありません")
	errHelpRequested      = xerrors.New("help requested")
	errNoReleaseNote      = xerrors.New("が存在しません。タグとリリースをスキップしました")
	errReleaseNoteNotFile = xerrors.New("はファイルではありません。タグとリリースをスキップしました")
	errEmptyReleaseNote   = xerrors.New("が空です。タグとリリースをスキップしました")
	errBranchExists       = xerrors.New("は既に存在します。処理を中止します")
	errDirtyWorktree      = xerrors.New("❌ 作業ツリーに未コミットの変更があります。変更をコミットまたは退避してから再実行してください")
	errUsage              = xerrors.New("❌ usage: release <tag|branch> [flags]")
	errUnknownSubcommand  = xerrors.New("❌ unknown subcommand (tag / branch)")
	errUnknownLine        = xerrors.New("❌ -line は線の役割を指定してください")
	errNoReleaseBase      = xerrors.New("❌ 宣言に release_base の印を持つブランチがありません")
	errBaseMoved          = xerrors.New("❌ 記録を作る間に基点のブランチの先頭が動きました。タグを打たずに止めました。打ち直してください")
	errAssetMismatch      = xerrors.New("❌ Release に添えた記録が、手元の記録と違います")
	errResumeFlags        = xerrors.New("❌ -resume は -bump・-version・-next・-resume-line と同時に指定できません")
	errResumeNoTag        = xerrors.New("❌ 再開するタグがありません")
	errResumeRecord       = xerrors.New("❌ 再開に使う記録が、タグと結びつく達成の記録ではありません")
	errNextKind           = xerrors.New("❌ -next（make の NEXT）に次の線の種別 patch / minor / major を指定してください。線を切らずにタグだけを打つなら none")
	errResumeLineFlags    = xerrors.New("❌ -resume-line は -bump・-version と同時に指定できません")
	errResumeLineRelease  = xerrors.New("❌ タグの Release か記録の asset がありません。先に make tag-resume で揃えてください")
	errDefaultBranch      = xerrors.New("❌ デフォルトブランチを読めません")
	errDefaultNotRelease  = xerrors.New("❌ デフォルトブランチが release の線ではありません")
	errNewerLine          = xerrors.New("❌ デフォルトブランチの線が、切ろうとする線より古くありません")
	errUnpromoted         = xerrors.New("❌ デフォルトブランチの線に、基点（タグを打つ commit）から届かない commit があります（昇格していない変更）")
	errLineBaseMoved      = xerrors.New("❌ 基点のブランチの先頭が、タグの commit から動いています")
	errLineHead           = xerrors.New("❌ origin の線の先頭が、タグの commit と違います")
	errRemoteRef          = xerrors.New("❌ origin の ref を読めません")
	errLineMismatch       = xerrors.New("❌ 線を切った後のデフォルトブランチか線の先頭が、期待と違います。自動では戻しません")
	errLineIncomplete     = xerrors.New("❌ 次の線の段が終わっていません")
	errLineStale          = xerrors.New("❌ 次の線を、タグの commit から予定どおりに切れない状態です")
	errLineDecision       = xerrors.New("❌ 人の判断が要ります。自動では続けません")
	errLineBlocked        = xerrors.New("❌ 予定の線はタグの commit に在りますが、今のデフォルトブランチから切り替えられません")
	errLineVanished       = xerrors.New("❌ 予定の線がタグの commit に在ると確かめた後に、origin で見えなくなりました")
	errExtraArgs          = xerrors.New("❌ フラグの後に余分な引数があります")
	errReleaseDraft       = xerrors.New("❌ タグの Release が下書きです。公開するか消すかを人が決めてから再開してください")
	errReleaseResponse    = xerrors.New("❌ Release の応答を読めません")
)

// lineKinds は、-next に指定できる、次の線の版の種別。
var lineKinds = []string{"patch", "minor", "major"}

// noLine は、線を切らずにタグだけを打つ -next の値。
const noLine = "none"

// version は、タグと線の名前の版。読み書きと比較は宣言の読み手が持つ。
type version = branchdecl.Version

type step struct {
	name string
	args []string
}

// runner は、手順を実際に走らせる実行層。テストが差し替える継ぎ目（scripts/README.md の Test Strategy）。
type runner struct {
	run                func(s step) error
	output             func(name string, args ...string) (string, error)
	remoteBranchExists func(branch string) (bool, error)
	// remoteRef は、origin の ref（完全名）の commit を返す（remoteRef 関数）。無ければ found は偽。
	remoteRef func(ref string) (sha string, found bool, err error)
	// record は、タグの前の記録を作る（recorder.record）。未達なら errUnmet。
	record func(decl branchdecl.Branches, base, next string) (recordOut, error)
}

func main() {
	log.SetFlags(0)

	if err := start(hostRunner(), os.Args[1:], os.Getwd, reporoot.Toplevel); err != nil {
		log.Fatalf("%v", err)
	}
}

// start は、宣言を要しない引数の誤り（checkArgs）を確かめ、作業ディレクトリがリポジトリの直下であることを確かめ、分岐のパターンの宣言を直下から読んでから
// execute を呼びます。手順はリリースノートを直下からの相対パスで読む。宣言を読めなければ、手順を1つも実行しない。
func start(r runner, args []string, getwd, toplevel func() (string, error)) error {
	if err := checkArgs(args); err != nil {
		return err
	}

	if err := reporoot.Require(getwd, toplevel); err != nil {
		return err
	}

	root, err := getwd()
	if err != nil {
		return xerrors.Wrap(err, "作業ディレクトリの取得")
	}

	decl, err := branchdecl.Read(filepath.Join(root, branchdecl.File))
	if err != nil {
		return err
	}

	return execute(r, decl, args)
}

func execute(r runner, decl branchdecl.Branches, args []string) error {
	if len(args) == 0 {
		return errUsage
	}

	var err error

	switch args[0] {
	case "tag":
		err = runTag(r, decl, args[1:])
	case "branch":
		err = runBranch(r, decl, args[1:])
	default:
		return errUnknownSubcommand
	}

	// ヘルプ要求は失敗ではないので 0 で終える。usage は flag が既に出力している。
	if xerrors.Is(err, errHelpRequested) {
		return nil
	}

	return err
}

// latestVersion は、`git tag` の出力から最新のリリースバージョンを選びます。
// 比較は数値ごとに行うため、v1.9.0 より v1.10.0 が新しいと判定されます。
func latestVersion(tagOutput string) (version, bool) {
	versions := make([]version, 0)

	for line := range strings.SplitSeq(tagOutput, "\n") {
		if v, ok := branchdecl.ParseVersion(strings.TrimSpace(line)); ok {
			versions = append(versions, v)
		}
	}

	if len(versions) == 0 {
		return version{}, false
	}

	sort.Slice(versions, func(i, j int) bool { return versions[j].Less(versions[i]) })

	return versions[0], true
}

func bump(v version, kind string) (version, error) {
	switch kind {
	case "patch":
		return version{Major: v.Major, Minor: v.Minor, Patch: v.Patch + 1}, nil
	case "minor":
		return version{Major: v.Major, Minor: v.Minor + 1}, nil
	case "major":
		return version{Major: v.Major + 1}, nil
	default:
		return version{}, xerrors.Wrap(errUnknownBump, kind)
	}
}

func (s step) String() string { return s.name + " " + strings.Join(s.args, " ") }

// syncReleaseBaseSteps は、基点のブランチ base を origin の最新へ合わせてからタグを取り直す手順を返します。
func syncReleaseBaseSteps(base string) []step {
	return []step{
		{name: "git", args: []string{"fetch", "origin", base}},
		{name: "git", args: []string{"switch", base}},
		{name: "git", args: []string{"reset", "--hard", remotePrefix + base}},
		{name: "git", args: []string{"fetch", flagTags, "origin"}},
	}
}

// tagSteps は、固定した commit sha にタグを打って push し、ノートと記録の表を本文にした Release を作り、記録を asset
// として添える手順を返す。gh の操作は、origin と照らしたリポジトリ repo へ向ける。タグ本文は既定の cleanup だと `#`
// で始まる行を落とすので、ノートの見出しを残すよう verbatim で打つ。
func tagSteps(repo, next, sha, notePath, notesPath, recordPath string) []step {
	return []step{
		{name: "git", args: []string{"tag", "-a", next, sha, "--cleanup=verbatim", "-F", notePath}},
		{name: "git", args: []string{"push", "origin", next}},
		createStep(repo, next, notesPath),
		uploadStep(repo, next, recordPath),
	}
}

func createStep(repo, tag, notesPath string) step {
	return step{name: "gh", args: []string{"release", "create", tag, flagRepo, repo, "--verify-tag", "--title", tag, "--notes-file", notesPath}}
}

// uploadStep は、記録を asset として添える。既に在る asset を置き換えない。
func uploadStep(repo, tag, recordPath string) step {
	return step{name: "gh", args: []string{"release", "upload", tag, recordPath, flagRepo, repo}}
}

func branchSteps(base, branch string) []step {
	return []step{
		{name: "git", args: []string{"fetch", "origin", base}},
		{name: "git", args: []string{"switch", "-c", branch, remotePrefix + base}},
		{name: "git", args: []string{"push", "origin", branch}},
		{name: "gh", args: []string{"repo", "edit", "--default-branch", branch}},
	}
}

func notePath(v string) string { return releaseNoteDir + "/" + v + ".md" }

// listTags は、origin のタグを取り直してから `git tag` の出力を返します。
func listTags(r runner) (string, error) {
	if err := r.run(step{name: "git", args: []string{"fetch", flagTags, "origin"}}); err != nil {
		return "", err
	}

	return r.output("git", "tag")
}

// resolveNext は、最新タグを取得して次バージョン（現在, 次）を決めます。
func resolveNext(r runner, bumpKind string) (version, version, error) {
	out, err := listTags(r)
	if err != nil {
		return version{}, version{}, err
	}

	current, ok := latestVersion(out)
	if !ok {
		return version{}, version{}, errNoTag
	}

	next, err := bump(current, bumpKind)
	if err != nil {
		return version{}, version{}, err
	}

	return current, next, nil
}

// resolveExplicit は、-version で指定された版を検証して返します。形の検査はタグを取得する前に行い、
// タグが 1 つも無ければ形だけを見ます。
func resolveExplicit(r runner, s string) (version, error) {
	v, ok := branchdecl.ParseVersion(s)
	// 先頭の 0 を正規化して受け付けると、打たれるタグ名が指定と食い違う。
	if !ok || v.String() != s {
		return version{}, xerrors.Wrap(errVersionFormat, strconv.Quote(s))
	}

	out, err := listTags(r)
	if err != nil {
		return version{}, err
	}

	for line := range strings.SplitSeq(out, "\n") {
		if strings.TrimSpace(line) == s {
			return version{}, xerrors.Wrap(errVersionExists, "❌ "+s)
		}
	}

	if latest, ok := latestVersion(out); ok && !latest.Less(v) {
		return version{}, xerrors.Wrap(errVersionNotNewer, "❌ "+s+"（最新: "+latest.String()+"）")
	}

	return v, nil
}

// flagsSet は、コマンドラインで明示されたフラグの名前を返します。空文字の指定も「指定あり」に数えます。
func flagsSet(fs *flag.FlagSet) map[string]bool {
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })

	return set
}

// parseFlags は、サブコマンドのフラグを解釈します。ヘルプ要求は失敗ではないため、通常のエラーと
// 区別できるよう errHelpRequested を返します。
func parseFlags(fs *flag.FlagSet, args []string) error {
	err := fs.Parse(args)
	switch {
	case err == nil:
		return nil
	case xerrors.Is(err, flag.ErrHelp):
		return errHelpRequested
	default:
		return xerrors.Wrap(err, "failed to parse flags")
	}
}

// tagArgs は、tag の解釈したフラグ。set は、コマンドラインで明示されたフラグの名前。
type tagArgs struct {
	bump, version, resume, resumeLine, next string
	set                                     map[string]bool
}

// parseTagFlags は、tag のフラグを解釈し、宣言を読まずに決まる組み合わせと -next の種別を確かめる。usage と解釈の誤りは
// out へ出す。
func parseTagFlags(args []string, out io.Writer) (tagArgs, error) {
	fs := flag.NewFlagSet("tag", flag.ContinueOnError)
	fs.SetOutput(out)

	var a tagArgs

	fs.StringVar(&a.bump, "bump", "", "patch / minor / major")
	fs.StringVar(&a.version, "version", "", "打つ版 vX.Y.Z（-bump と同時に指定できない）")
	fs.StringVar(&a.resume, "resume", "", "Release と記録の asset の欠けを足す、打ったタグの版 vX.Y.Z")
	fs.StringVar(&a.resumeLine, flagResumeLine, "", "次の線の欠けた段を足す、公開したタグの版 vX.Y.Z")
	fs.StringVar(&a.next, "next", "", "次の線の種別 patch / minor / major（線を切らないなら none）")

	if err := parseFlags(fs, args); err != nil {
		return tagArgs{}, err
	}

	if fs.NArg() != 0 {
		return tagArgs{}, xerrors.Wrapf(errExtraArgs, "%q", fs.Args())
	}

	a.set = flagsSet(fs)

	switch {
	case a.set["resume"]:
		if a.set["bump"] || a.set["version"] || a.set["next"] || a.set[flagResumeLine] {
			return tagArgs{}, errResumeFlags
		}
	case a.set[flagResumeLine]:
		if a.set["bump"] || a.set["version"] {
			return tagArgs{}, errResumeLineFlags
		}

		if err := checkNextKind(a.next, false); err != nil {
			return tagArgs{}, err
		}
	default:
		if a.set["bump"] && a.set["version"] {
			return tagArgs{}, errVersionWithBump
		}

		if err := checkNextKind(a.next, true); err != nil {
			return tagArgs{}, err
		}
	}

	return a, nil
}

// checkArgs は、リポジトリの直下と宣言を読む前に、宣言を要しない引数の誤りを返す。tag の -next の種別と、フラグの
// 組み合わせを確かめる。ヘルプ要求は誤りにしない（execute が usage を出す）。
func checkArgs(args []string) error {
	if len(args) == 0 || args[0] != "tag" {
		return nil
	}

	if _, err := parseTagFlags(args[1:], io.Discard); err != nil && !xerrors.Is(err, errHelpRequested) {
		return err
	}

	return nil
}

func runTag(r runner, decl branchdecl.Branches, args []string) error {
	a, err := parseTagFlags(args, os.Stderr)
	if err != nil {
		return err
	}

	base, ok := decl.ReleaseBase()
	if !ok {
		return errNoReleaseBase
	}

	if a.set["resume"] {
		return resumeTag(r, a.resume)
	}

	if a.set[flagResumeLine] {
		return resumeLine(r, decl, base.Branch, a.resumeLine, a.next)
	}

	if err := checkNext(decl, a.next, true); err != nil {
		return err
	}

	next, err := resolveTagVersion(r, a.set, a.bump, a.version)
	if err != nil {
		return err
	}

	line, err := nextLine(decl, next, a.next)
	if err != nil {
		return err
	}

	if line == "" {
		log.Printf("🔖 タグ %s を打ちます（線を切らない）", next)
	} else {
		log.Printf("🔖 タグ %s を打ち、次の線 %s を切ります", next, line)
	}

	// 基点へ合わせる reset --hard は、未コミットの変更を消す。
	if err := checkWorktree(r); err != nil {
		return err
	}

	// 基点のブランチを最新へ合わせてからリリースノートの有無を見る。順序は入れ替えないこと。
	// タグは基点の HEAD に打つので、確かめるべきは「基点にノートがあるか」であり、
	// switch 前の作業ツリー（別ブランチ）にノートがあるかではない。
	log.Printf("🔄 %s ブランチの最新を取得中...", base.Branch)

	if err := r.runAll(syncReleaseBaseSteps(base.Branch)); err != nil {
		return err
	}

	log.Printf("✅ 最新の %s を取得完了", base.Branch)

	note := notePath(next.String())
	if err := checkReleaseNote(note); err != nil {
		return err
	}

	// 記録の workflow を起動する前に、固定する前の基点の先頭で線を切れる見込みを確かめる。線を切れない実行に約20〜30分を
	// 使わない。固定した commit での確かめは、記録の後とタグの後に行う。
	if line != "" {
		repo, err := resolveRepo(r.output)
		if err != nil {
			return err
		}

		if err := checkLine(r, decl, repo, remotePrefix+base.Branch, line); err != nil {
			return prePublishHint(err)
		}
	}

	// 同じ版の実行を、記録の作成から公開まで1つに限る。公開する記録を、ほかの実行が書き換えない。
	unlock, err := lock(filepath.Join(recordDir, next.String()))
	if err != nil {
		return err
	}
	defer unlock()

	out, err := r.record(decl, base.Branch, next.String())
	if err != nil {
		return err
	}

	// 待つ間に基点が動いていれば、記録の commit は基点の先頭ではない。
	if err := r.run(step{name: "git", args: []string{"fetch", "origin", base.Branch}}); err != nil {
		return err
	}

	tip, err := r.output("git", cmdRevParse, flagVerify, remotePrefix+base.Branch)
	if err != nil {
		return err
	}

	if strings.TrimSpace(tip) != out.SHA {
		return xerrors.Wrapf(errBaseMoved, "記録 %s・先頭 %s", out.SHA, strings.TrimSpace(tip))
	}

	if line != "" {
		if err := checkLine(r, decl, out.Repo, out.SHA, line); err != nil {
			return prePublishHint(err)
		}
	}

	if err := r.runAll(tagSteps(out.Repo, next.String(), out.SHA, note, out.Notes, out.Record)); err != nil {
		return err
	}

	if err := verifyAsset(r, out.Repo, next.String(), out.Body); err != nil {
		return err
	}

	log.Printf("✅ タグを打ちました %s on %s（%s）", next, base.Branch, out.SHA)

	if line == "" {
		return nil
	}

	t := lineTarget{repo: out.Repo, base: base.Branch, sha: out.SHA, line: line}
	if err := cutLine(r, decl, t); err != nil {
		return settleLine(r, decl, t, next.String(), a.next, err)
	}

	return nil
}

// prePublishHint は、タグを打つ前の線の確かめの失敗 err に、デフォルトブランチが release の線でないときの打ち方を添える。
// 公開した後の案内には使わない。
func prePublishHint(err error) error {
	if xerrors.Is(err, errDefaultNotRelease) {
		return xerrors.Wrap(err, "hotfix の最中なら、線を release へ戻してから打つか NEXT=none で打ってください")
	}

	return err
}

// checkNextKind は、-next の種別 kind が patch / minor / major のどれかかを確かめる。allowNone が真なら none も受ける。
func checkNextKind(kind string, allowNone bool) error {
	if (allowNone && kind == noLine) || slices.Contains(lineKinds, kind) {
		return nil
	}

	return xerrors.Wrapf(errNextKind, "（指定 %q）", kind)
}

// checkNext は、-next の種別 kind を確かめる（checkNextKind）。線を切る種別なら、宣言が release の線の接頭辞を持つことも
// 確かめる。git と gh に触れる前に呼ぶ。
func checkNext(decl branchdecl.Branches, kind string, allowNone bool) error {
	if err := checkNextKind(kind, allowNone); err != nil || kind == noLine {
		return err
	}

	if prefix, ok := decl.Lines.Prefix(branchdecl.RoleRelease); !ok || prefix == "" {
		return xerrors.Wrapf(errUnknownLine, "宣言に %s の線の接頭辞がありません", branchdecl.RoleRelease)
	}

	return nil
}

// nextLine は、タグの版 tag を種別 kind で上げた、次の release の線の名前を返す。kind が none なら空を返す。
func nextLine(decl branchdecl.Branches, tag version, kind string) (string, error) {
	if kind == noLine {
		return "", nil
	}

	v, err := bump(tag, kind)
	if err != nil {
		return "", xerrors.Wrap(errNextKind, err.Error())
	}

	line, ok := decl.LineName(branchdecl.RoleRelease, v)
	if !ok {
		return "", xerrors.Wrapf(errUnknownLine, "宣言に %s の線の接頭辞がありません", branchdecl.RoleRelease)
	}

	return line, nil
}

// checkWorktree は、作業ツリーに未コミットの変更が無いことを確かめる。あれば何が汚れているかを見せて止まる。
func checkWorktree(r runner) error {
	status, err := r.output("git", "status", "--porcelain")
	if err != nil {
		return err
	}

	if strings.TrimSpace(status) != "" {
		_ = r.run(step{name: "git", args: []string{"status", "--short"}})

		return errDirtyWorktree
	}

	return nil
}

// readDefault は、リポジトリ repo のデフォルトブランチの名前を GitHub から読む。
func readDefault(r runner, repo string) (string, error) {
	out, err := r.output("gh", "api", apiRepos+repo, "--jq", ".default_branch")
	if err != nil {
		return "", err
	}

	name := strings.TrimSpace(out)
	if name == "" || strings.ContainsAny(name, " \n\t") {
		return "", xerrors.Wrapf(errDefaultBranch, "%s（%q）", repo, name)
	}

	return name, nil
}

// checkOldLineName は、今のデフォルトブランチ old が、切ろうとする線 line より古い release の線であることを確かめる。
func checkOldLineName(decl branchdecl.Branches, old, line string) error {
	role, oldV, ok := decl.ParseLine(old)
	if !ok || role != branchdecl.RoleRelease {
		return xerrors.Wrap(errDefaultNotRelease, old)
	}

	// line は nextLine が宣言から組み立てたので、必ず読める。
	_, lineV, _ := decl.ParseLine(line)
	if !oldV.Less(lineV) {
		return xerrors.Wrapf(errNewerLine, "デフォルトブランチ %s・切る線 %s", old, line)
	}

	return nil
}

// unpromoted は、origin の線 old にあって from から届かない commit を、短い sha と件名の行で返す。昇格は merge commit で
// 基点へ入るので、届かない commit は昇格していない変更。
func unpromoted(r runner, old, from string) ([]string, error) {
	if err := r.run(step{name: "git", args: []string{"fetch", "origin", old}}); err != nil {
		return nil, err
	}

	out, err := r.output("git", "log", "--format=%h %s", from+"..origin/"+old)
	if err != nil {
		return nil, err
	}

	var commits []string

	for line := range strings.SplitSeq(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			commits = append(commits, line)
		}
	}

	return commits, nil
}

// checkOldLine は、今のデフォルトブランチ old が、切ろうとする線 line より古い release の線で、from から届かない commit を
// 持たないことを確かめる。
func checkOldLine(r runner, decl branchdecl.Branches, old, from, line string) error {
	if err := checkOldLineName(decl, old, line); err != nil {
		return err
	}

	commits, err := unpromoted(r, old, from)
	if err != nil {
		return err
	}

	if len(commits) > 0 {
		return xerrors.Wrapf(errUnpromoted, "%s に %d 件: %s", old, len(commits), strings.Join(commits, "; "))
	}

	return nil
}

// checkLineAbsent は、線 line が origin に無いことを確かめる。
func checkLineAbsent(r runner, line string) error {
	exists, err := r.remoteBranchExists(line)
	if err != nil {
		return err
	}

	if exists {
		return xerrors.Wrap(errBranchExists, "❌ origin のブランチ【 "+line+" 】")
	}

	return nil
}

// checkLine は、from（commit か origin の ref）から線 line を切れる状態かを確かめる。デフォルトブランチが古い release の
// 線で、from から届かない commit を持たず、line がまだ無いこと。基点の先頭は呼び手が確かめる。
func checkLine(r runner, decl branchdecl.Branches, repo, from, line string) error {
	old, err := readDefault(r, repo)
	if err != nil {
		return err
	}

	if err := checkOldLine(r, decl, old, from, line); err != nil {
		return err
	}

	return checkLineAbsent(r, line)
}

// checkBase は、origin の基点のブランチ base の先頭が、固定した commit sha のままであることを確かめる。
func checkBase(r runner, base, sha string) error {
	tip, found, err := r.remoteRef(headsPrefix + base)
	if err != nil {
		return err
	}

	if !found || tip != sha {
		return xerrors.Wrapf(errLineBaseMoved, "%s の先頭 %q・タグの commit %s", base, tip, sha)
	}

	return nil
}

// checkWritePermission は、token の持ち主がリポジトリ repo へ書き込め、管理者の権限を持つことを確かめる（recorder の
// checkPermission と同じ条件）。線の push とデフォルトブランチの切り替えの前に呼ぶ。
func checkWritePermission(r runner, repo string) error {
	out, err := r.output("gh", "api", apiRepos+repo, "--jq", ".permissions")
	if err != nil {
		return err
	}

	var perm *struct {
		Push  bool `json:"push"`
		Admin bool `json:"admin"`
	}
	if err := json.Unmarshal([]byte(out), &perm); err != nil {
		return xerrors.Wrapf(errPermission, "%s の権限を読めません（%q）", repo, strings.TrimSpace(out))
	}

	if perm == nil || !perm.Push || !perm.Admin {
		return xerrors.Wrapf(errPermission, "%s（%s）", repo, strings.TrimSpace(out))
	}

	return nil
}

// createLineStep は、リポジトリ repo に、固定した commit sha を指す線 line の ref を GitHub の refs API で新しく作る手順を
// 返す。API の作成は既に在る ref を更新しない（422 で拒む）。--include で、応答の状態行を標準出力の先頭に出させる。
// API で作った ref も push と同じく push の event を起こし、線の検証の workflow を起動する
// （scripts/repo/repo-settings/setup.go が admin を同じ API で作り、docs/setup/bootstrap.md の段4 の準備がその作成の run を
// 前提にしている）。
func createLineStep(repo, line, sha string) step {
	return step{name: "gh", args: []string{
		"api", "--include", "-X", "POST", apiRepos + repo + "/git/refs", "-f", "ref=refs/heads/" + line, "-f", "sha=" + sha,
	}}
}

// defaultStep は、リポジトリ repo のデフォルトブランチを line へ切り替える手順を返す。
func defaultStep(repo, line string) step {
	return step{name: "gh", args: []string{"repo", "edit", repo, "--default-branch", line}}
}

// exitStderr は、err が終了したコマンドの誤りなら、その標準エラー出力を返す。
func exitStderr(err error) string {
	var exit *exec.ExitError
	if xerrors.As(err, &exit) {
		return string(exit.Stderr)
	}

	return ""
}

// httpStatus は、`gh api --include` の標準出力 out の先頭の状態行（`HTTP/<版> <3桁> <理由>`）から状態の番号を返す。
// 状態行でなければ 0 を返す。
func httpStatus(out string) int {
	first, _, _ := strings.Cut(out, "\n")

	fields := strings.Fields(strings.TrimSuffix(first, "\r"))
	if len(fields) < 2 || !strings.HasPrefix(fields[0], "HTTP/") || len(fields[1]) != 3 {
		return 0
	}

	code, err := strconv.Atoi(fields[1])
	if err != nil || code < 100 {
		return 0
	}

	return code
}

// createLine は、線 line を sha から作る。API が状態 422 で拒んだら、origin の line を読み直し、sha に在れば作成済みと
// して続け、別の commit なら errLineHead で止まる。線が無いままの 422 と、ほかの失敗は、その誤りを返す。
func createLine(r runner, repo, line, sha string) error {
	s := createLineStep(repo, line, sha)

	out, err := r.output(s.name, s.args...)
	if err == nil {
		return nil
	}

	stderr := strings.TrimSpace(exitStderr(err))
	if httpStatus(out) != http.StatusUnprocessableEntity {
		return xerrors.Wrapf(err, "線 %s を作れません（状態 %d、%s）", line, httpStatus(out), stderr)
	}

	head, found, rerr := r.remoteRef(headsPrefix + line)
	switch {
	case rerr != nil:
		return xerrors.Join(xerrors.Wrapf(err, "線 %s の作成が拒まれました（%s）", line, stderr), rerr)
	case !found:
		return xerrors.Wrapf(err, "線 %s の作成が拒まれ、線もありません（%s）", line, stderr)
	case head != sha:
		return xerrors.Wrapf(errLineHead, lineHeadFormat, line, sha, head)
	}

	log.Printf("ℹ️ 線 %s は既にタグの commit %s に在ります。デフォルトブランチの切り替えへ進みます", line, sha)

	return nil
}

// lineTarget は、公開したタグの次に切る線の組。repo は origin のリポジトリ、base は基点のブランチ、sha はタグの commit、
// line は線の名前。
type lineTarget struct {
	repo, base, sha, line string
}

// cutLine は、公開したタグの commit sha から線 line を切り、デフォルトブランチにして、読み直して確かめる。ref を作る
// 直前に、基点と古い線と line の不在を確かめ直す。
func cutLine(r runner, decl branchdecl.Branches, t lineTarget) error {
	if err := checkBase(r, t.base, t.sha); err != nil {
		return err
	}

	if err := checkLine(r, decl, t.repo, t.sha, t.line); err != nil {
		return err
	}

	if err := createLine(r, t.repo, t.line, t.sha); err != nil {
		return err
	}

	if err := r.run(defaultStep(t.repo, t.line)); err != nil {
		return err
	}

	return verifyLine(r, t.repo, t.line, t.sha)
}

// verifyLine は、デフォルトブランチが line で、origin の line の先頭が sha であることを読み直して確かめる。違えば
// 期待と観測を出して止まり、戻さない。
func verifyLine(r runner, repo, line, sha string) error {
	got, err := readDefault(r, repo)
	if err != nil {
		return err
	}

	head, found, err := r.remoteRef(headsPrefix + line)
	if err != nil {
		return err
	}

	if got != line || !found || head != sha {
		return xerrors.Wrapf(errLineMismatch, "デフォルトブランチ 期待 %s・観測 %s、%s の先頭 期待 %s・観測 %q", line, got, line, sha, head)
	}

	log.Printf("✅ 次の線 %s を %s から切り、デフォルトブランチにしました", line, sha)

	return nil
}

// afterTagError は、タグと Release を公開した後の線の段の失敗 err に、次に打つ入口を添える。人の判断を要する状態
// （needsDecision）なら、branch-* もその名前の線を作れないので、人の判断を求める。線が無く、基点か古い線が動いたなど、タグの commit から線を切れない状態なら make branch-<kind>
// （基点の先頭から切る）を示す。ほかは make tag-line-resume を示す。タグを打ち直す入口は示さない。線の有無は呼び手
// （settleLine）が確かめる。
func afterTagError(err error, tag, kind string) error {
	if needsDecision(err) {
		guide := fmt.Sprintf("タグ %s と Release は公開済みです。タグを打ち直さず、線の扱いを人が決めてください", tag)
		if xerrors.Is(err, errLineHead) || xerrors.Is(err, errLineBlocked) {
			guide += fmt.Sprintf("。予定の線は既に在るので、make branch-%s は同じ名前の線を作れません", kind)
		}

		return xerrors.Join(err, xerrors.Wrap(errLineDecision, guide))
	}

	if isStale(err) {
		return xerrors.Join(err, xerrors.Wrapf(errLineStale,
			"タグ %s と Release は公開済みです。タグを打ち直さず、状況を確かめてから make branch-%s で基点の先頭から線を切ってください", tag, kind))
	}

	return incompleteError(err, tag, kind)
}

// incompleteError は、err に make tag-line-resume の案内を添える。
func incompleteError(err error, tag, kind string) error {
	return xerrors.Join(err, xerrors.Wrapf(errLineIncomplete,
		"タグ %s と Release は公開済みです。タグを打ち直さず、make tag-line-resume VERSION=%s NEXT=%s で線の段を再開してください", tag, tag, kind))
}

// needsDecision は、err が人の判断を要する状態（予定の線が別の commit に在る、タグの commit に在るがデフォルトブランチから
// 切り替えられない、在ると確かめた線が見えなくなった）を表すかを返す。
func needsDecision(err error) bool {
	return xerrors.Is(err, errLineHead) || xerrors.Is(err, errLineBlocked) || xerrors.Is(err, errLineVanished)
}

// isStale は、err が、タグの commit から線を切れない状態（基点の移動、古い線の未昇格の変更、デフォルトブランチの線の
// 新しさ、release でないデフォルトブランチ）を表すかを返す。
func isStale(err error) bool {
	for _, stale := range []error{errLineBaseMoved, errUnpromoted, errNewerLine, errDefaultNotRelease} {
		if xerrors.Is(err, stale) {
			return true
		}
	}

	return false
}

// settleLine は、公開した後の線の段の失敗 err を、予定の線 line の有無で決め直してから案内を添える。make branch-<kind> を
// 示す前に line を照会し、無ければそのまま示す。別の commit に在れば期待と観測を添えて人の判断を求め、タグの commit
// sha に在ればデフォルトブランチの状態から残りの段を行う（advanceLine）。照会できなければ tag-line-resume を示す。
func settleLine(r runner, decl branchdecl.Branches, t lineTarget, tag, kind string, err error) error {
	if needsDecision(err) || !isStale(err) {
		return afterTagError(err, tag, kind)
	}

	head, found, qerr := r.remoteRef(headsPrefix + t.line)
	switch {
	case qerr != nil:
		return incompleteError(xerrors.Join(err, qerr), tag, kind)
	case !found:
		return afterTagError(err, tag, kind)
	case head != t.sha:
		return afterTagError(xerrors.Join(err, xerrors.Wrapf(errLineHead, lineHeadFormat, t.line, t.sha, head)), tag, kind)
	}

	log.Printf("ℹ️ 線 %s はタグの commit %s に在ります。デフォルトブランチの状態から残りの段を決めます", t.line, t.sha)

	if aerr := advanceLine(r, decl, t, false); aerr != nil {
		return afterTagError(aerr, tag, kind)
	}

	return nil
}

// resumeLine は、公開したタグ tag の次の線（種別 kind）の欠けた段を足す。origin のタグの commit と、Release に添えた
// 記録を確かめ、origin の状態から段を決める（advanceLine）。
func resumeLine(r runner, decl branchdecl.Branches, base, tag, kind string) error {
	if err := checkNext(decl, kind, false); err != nil {
		return err
	}

	v, ok := branchdecl.ParseVersion(tag)
	if !ok || v.String() != tag {
		return xerrors.Wrap(errVersionFormat, strconv.Quote(tag))
	}

	line, err := nextLine(decl, v, kind)
	if err != nil {
		return err
	}

	unlock, err := lock(filepath.Join(recordDir, tag))
	if err != nil {
		return err
	}
	defer unlock()

	if err := checkWorktree(r); err != nil {
		return err
	}

	repo, sha, err := checkPublished(r, tag)
	if err != nil {
		return err
	}

	log.Printf("🔖 タグ %s（%s）の次の線 %s の欠けを足します", tag, sha, line)

	t := lineTarget{repo: repo, base: base, sha: sha, line: line}
	if err := advanceLine(r, decl, t, true); err != nil {
		return settleLine(r, decl, t, tag, kind, err)
	}

	return nil
}

// releaseNotFound は、gh が「Release が無い」と答えて失敗したか（標準エラー出力が gh の not found の文言の1行だけか）を
// 返す。末尾の改行1つ（\n か \r\n）だけを除いて比べ、その文言を含むほかの失敗は含めない。
func releaseNotFound(err error) bool {
	stderr := exitStderr(err)
	if s, ok := strings.CutSuffix(stderr, "\r\n"); ok {
		stderr = s
	} else {
		stderr = strings.TrimSuffix(stderr, "\n")
	}

	return stderr == "release not found"
}

// lookupRelease は、タグ tag の Release を名指しで読み、在るかと、添えてある asset の名前を返す。無ければ found は偽。
// 下書きなら errReleaseDraft、別のタグの Release か形の違う応答なら errReleaseResponse、読めなければその誤りを返す。
func lookupRelease(r runner, repo, tag string) (bool, []string, error) {
	out, err := r.output("gh", "release", "view", tag, flagRepo, repo, "--json", "tagName,isDraft,assets")
	if releaseNotFound(err) {
		return false, nil, nil
	}

	if err != nil {
		return false, nil, err
	}

	var rel struct {
		TagName *string `json:"tagName"`
		IsDraft *bool   `json:"isDraft"`
		Assets  *[]struct {
			Name string `json:"name"`
		} `json:"assets"`
	}
	if err := json.Unmarshal([]byte(out), &rel); err != nil || rel.TagName == nil || rel.IsDraft == nil || rel.Assets == nil {
		return false, nil, xerrors.Wrapf(errReleaseResponse, "%s（%q）", tag, strings.TrimSpace(out))
	}

	if *rel.TagName != tag {
		return false, nil, xerrors.Wrapf(errReleaseResponse, "%s を読んで %s の Release が返りました", tag, *rel.TagName)
	}

	if *rel.IsDraft {
		return false, nil, xerrors.Wrap(errReleaseDraft, tag)
	}

	names := make([]string, 0, len(*rel.Assets))
	for _, a := range *rel.Assets {
		if a.Name == "" {
			return false, nil, xerrors.Wrapf(errReleaseResponse, "%s の asset に名前の無いものがあります", tag)
		}

		names = append(names, a.Name)
	}

	return true, names, nil
}

// checkPublished は、タグ tag が origin に在り、その公開済みの Release に、タグの commit と版に結びつく達成の記録が添えて
// あることを確かめ、照らしたリポジトリとタグの commit を返す。
func checkPublished(r runner, tag string) (string, string, error) {
	repo, err := resolveRepo(r.output)
	if err != nil {
		return "", "", err
	}

	sha, found, err := r.remoteRef("refs/tags/" + tag)
	if err != nil {
		return "", "", err
	}

	if !found {
		return "", "", xerrors.Wrapf(errResumeNoTag, "origin に %s がありません", tag)
	}

	if err := r.run(step{name: "git", args: []string{"fetch", flagTags, "origin"}}); err != nil {
		return "", "", err
	}

	local, err := r.output("git", cmdRevParse, flagVerify, tag+"^{commit}")
	if err != nil {
		return "", "", err
	}

	if strings.TrimSpace(local) != sha {
		return "", "", xerrors.Wrapf(errResumeNoTag, "手元の %s は %s、origin は %s", tag, strings.TrimSpace(local), sha)
	}

	tree, err := r.output("git", cmdRevParse, flagVerify, tag+"^{tree}")
	if err != nil {
		return "", "", err
	}

	if err := checkRelease(r, repo, tag); err != nil {
		return "", "", err
	}

	body, err := r.output("gh", "release", "download", tag, flagRepo, repo, "--pattern", recordAsset, "--output", "-")
	if err != nil {
		return "", "", err
	}

	rec, err := parseRecord(tag+" の "+recordAsset, []byte(body))
	if err != nil {
		return "", "", err
	}

	if err := checkResumeRecord(rec, tag, sha, strings.TrimSpace(tree)); err != nil {
		return "", "", err
	}

	return repo, sha, nil
}

// checkRelease は、タグ tag の公開済みの Release に記録の asset が添えてあることを確かめる（lookupRelease）。Release か
// asset が無いときは errResumeLineRelease を返す。
func checkRelease(r runner, repo, tag string) error {
	found, assets, err := lookupRelease(r, repo, tag)
	if err != nil {
		return err
	}

	if !found {
		return xerrors.Wrapf(errResumeLineRelease, "%s の Release がありません", tag)
	}

	if !slices.Contains(assets, recordAsset) {
		return xerrors.Wrapf(errResumeLineRelease, "%s の %s", tag, recordAsset)
	}

	return nil
}

// advanceLine は、origin の線 line とデフォルトブランチの状態から、欠けた段だけを行う。線が無ければ、基点の先頭が sha
// のままで古い線に届かない commit が無いことを確かめて作成・切り替え・確かめ。線が sha に在りデフォルトブランチが古い
// 線なら、切り替え・確かめ（古い線に届かない commit があれば、運ぶべきものとして出して続ける）。両方済みなら確かめだけ。
// 書き込む前に、push と管理者の権限を確かめる。allowCreate が偽なら線を作らず、線が無ければ errLineVanished で止まる。
func advanceLine(r runner, decl branchdecl.Branches, t lineTarget, allowCreate bool) error {
	head, found, err := r.remoteRef(headsPrefix + t.line)
	if err != nil {
		return err
	}

	if !found && !allowCreate {
		return xerrors.Wrapf(errLineVanished, "%s。線を作らずに止めました", t.line)
	}

	def, err := readDefault(r, t.repo)
	if err != nil {
		return err
	}

	switch {
	case found && head != t.sha:
		return xerrors.Wrapf(errLineHead, lineHeadFormat, t.line, t.sha, head)
	case found && def == t.line:
		return verifyLine(r, t.repo, t.line, t.sha)
	case found:
		if err := checkOldLineName(decl, def, t.line); err != nil {
			return xerrors.Wrapf(errLineBlocked, "予定の線 %s は既にタグの commit %s に在ります。デフォルトブランチ %s から切り替えられません（%v）", t.line, t.sha, def, err)
		}

		commits, err := unpromoted(r, def, t.sha)
		if err != nil {
			return err
		}

		if len(commits) > 0 {
			log.Printf("⚠️ %s に、タグの commit から届かない commit が %d 件あります。Pull Request で %s へ運んでください:\n  %s",
				def, len(commits), t.line, strings.Join(commits, "\n  "))
		}

		if err := checkWritePermission(r, t.repo); err != nil {
			return err
		}
	default:
		if err := checkBase(r, t.base, t.sha); err != nil {
			return err
		}

		if err := checkOldLine(r, decl, def, t.sha, t.line); err != nil {
			return err
		}

		if err := checkWritePermission(r, t.repo); err != nil {
			return err
		}

		if err := createLine(r, t.repo, t.line, t.sha); err != nil {
			return err
		}
	}

	if err := r.run(defaultStep(t.repo, t.line)); err != nil {
		return err
	}

	return verifyLine(r, t.repo, t.line, t.sha)
}

// verifyAsset は、Release に添えた記録を読み戻し、判定した記録 want と同じであることを確かめる。
func verifyAsset(r runner, repo, tag string, want []byte) error {
	got, err := r.output("gh", "release", "download", tag, flagRepo, repo, "--pattern", recordAsset, "--output", "-")
	if err != nil {
		return err
	}

	if got != string(want) {
		return xerrors.Wrapf(errAssetMismatch, "%s の %s", tag, recordAsset)
	}

	return nil
}

// checkResumeRecord は、手元の記録 rec が、版 tag の、commit sha と木 tree に結びつく達成の記録として欠けなく揃って
// いるかを確かめる。記録の行が宣言の求めるすべての行かは、記録を作った判定が確かめている。ここでは、達成でない
// 行と、空の行と、run・attempt・木の食い違いを落とす。
func checkResumeRecord(rec releaserecord.Record, tag, sha, tree string) error {
	switch {
	case !rec.Met || rec.Release != tag || rec.SHA != sha:
		return xerrors.Wrapf(errResumeRecord, "%s（記録の版 %s・commit %s・達成 %t、タグの commit %s）", tag, rec.Release, rec.SHA, rec.Met, sha)
	case rec.Version != 1 || rec.Verify.ID < 1 || rec.Drift.ID < 1 || rec.Verify.Attempt != 1 || rec.Drift.Attempt != 1 ||
		rec.Tree != tree || len(rec.Problems) > 0 || len(rec.Usecases) == 0:
		return xerrors.Wrapf(errResumeRecord, "%s: 記録の版・run・attempt・木・usecase が欠けているかタグと合わないか、問題が残っています", tag)
	}

	for _, u := range rec.Usecases {
		if !u.Met || u.Name == "" || len(u.Rows) == 0 {
			return xerrors.Wrapf(errResumeRecord, "%s: usecase %q が達成でありません", tag, u.Name)
		}

		for _, row := range u.Rows {
			if row.Status != releaserecord.Met || row.Check == "" || row.Unit == "" {
				return xerrors.Wrapf(errResumeRecord, "%s: %s の %q・%q が達成でありません", tag, u.Name, row.Check, row.Unit)
			}
		}
	}

	return nil
}

// resumeTag は、打ったタグ tag の Release と記録の asset の欠けを足す。手元の記録が、そのタグの commit と版に結びつく
// 達成の記録でなければ止まる。Release を名指しで読み（lookupRelease）、無ければタグの commit のノートと記録から作った表を
// 本文にして作り、下書きなら止まる。asset が無ければ添え、在れば置き換えずに読み戻して確かめる。タグを打ち直さない。
func resumeTag(r runner, tag string) error {
	if v, ok := branchdecl.ParseVersion(tag); !ok || v.String() != tag {
		return xerrors.Wrap(errVersionFormat, strconv.Quote(tag))
	}

	out, err := listTags(r)
	if err != nil {
		return err
	}

	if !slices.Contains(strings.Fields(out), tag) {
		return xerrors.Wrap(errResumeNoTag, tag)
	}

	shaOut, err := r.output("git", cmdRevParse, flagVerify, tag+"^{commit}")
	if err != nil {
		return err
	}

	treeOut, err := r.output("git", cmdRevParse, flagVerify, tag+"^{tree}")
	if err != nil {
		return err
	}

	sha := strings.TrimSpace(shaOut)
	dir := filepath.Join(recordDir, tag)
	recordPath := filepath.Join(dir, recordAsset)

	unlock, err := lock(dir)
	if err != nil {
		return err
	}
	defer unlock()

	body, err := os.ReadFile(filepath.Clean(recordPath))
	if err != nil {
		return xerrors.Wrapf(errResumeRecord, "%s: %v", recordPath, err)
	}

	rec, err := parseRecord(recordPath, body)
	if err != nil {
		return err
	}

	if err := checkResumeRecord(rec, tag, sha, strings.TrimSpace(treeOut)); err != nil {
		return err
	}

	repo, err := resolveRepo(r.output)
	if err != nil {
		return err
	}

	found, assets, err := lookupRelease(r, repo, tag)
	if err != nil {
		return err
	}

	if !found {
		note, err := r.output("git", "show", sha+":"+notePath(tag))
		if err != nil {
			return err
		}

		notes, err := writeNotes(dir, note, rec.Table())
		if err != nil {
			return err
		}

		if err := r.run(createStep(repo, tag, notes)); err != nil {
			return err
		}
	}

	if !slices.Contains(assets, recordAsset) {
		if err := r.run(uploadStep(repo, tag, recordPath)); err != nil {
			return err
		}
	}

	if err := verifyAsset(r, repo, tag, body); err != nil {
		return err
	}

	log.Printf("✅ %s の Release と記録の asset を揃えました", tag)

	return nil
}

// checkReleaseNote は、path がタグと Release の本文にできるリリースノートかを確かめます。
// 無い・ディレクトリ・空白だけのときはそれぞれのセンチネルを、読めないときはその理由を返します。
func checkReleaseNote(path string) error {
	body, err := os.ReadFile(path) //nolint:gosec // path は版から組み立てた .github/release 配下のノート
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return xerrors.Wrap(errNoReleaseNote, "❌ "+path)
	case err != nil:
		if info, statErr := os.Stat(path); statErr == nil && info.IsDir() {
			return xerrors.Wrap(errReleaseNoteNotFile, "❌ "+path)
		}

		return xerrors.Wrap(err, "❌ リリースノート "+path+" を読めません")
	case strings.TrimSpace(string(body)) == "":
		return xerrors.Wrap(errEmptyReleaseNote, "❌ "+path)
	}

	return nil
}

func resolveTagVersion(r runner, set map[string]bool, bumpKind, explicit string) (version, error) {
	if !set["version"] {
		current, next, err := resolveNext(r, bumpKind)
		if err != nil {
			return version{}, err
		}

		log.Printf("🔖 タグから最新タグバージョンを取得: %s", current)
		log.Printf("➡️ 次のリリースバージョンを作成: %s", next)

		return next, nil
	}

	if set["bump"] {
		return version{}, errVersionWithBump
	}

	next, err := resolveExplicit(r, explicit)
	if err != nil {
		return version{}, err
	}

	log.Printf("➡️ 指定のリリースバージョンを作成: %s", next)

	return next, nil
}

func runBranch(r runner, decl branchdecl.Branches, args []string) error {
	releaseBase, ok := decl.ReleaseBase()
	if !ok {
		return errNoReleaseBase
	}

	roles := strings.Join(branchdecl.Roles(), " / ")
	fs := flag.NewFlagSet("branch", flag.ContinueOnError)
	bumpKind := fs.String("bump", "", "patch / minor / major")
	line := fs.String("line", branchdecl.RoleRelease, "切る線の役割 ("+roles+")")
	base := fs.String("base", releaseBase.Branch, "分岐元ブランチ")

	if err := parseFlags(fs, args); err != nil {
		return err
	}

	// 線の役割は、origin へ触れる前に確かめる。接頭辞の無い役割では線の名前を組めない。
	if prefix, ok := decl.Lines.Prefix(*line); !ok || prefix == "" {
		return xerrors.Wrapf(errUnknownLine, "%q（%s）", *line, roles)
	}

	log.Printf("🔄 最新のタグを取得中...")

	current, next, err := resolveNext(r, *bumpKind)
	if err != nil {
		if xerrors.Is(err, errNoTag) {
			return errNoTagForBranch
		}

		return err
	}

	log.Printf("✅ 最新のタグを取得完了")

	// 役割と接頭辞は上で確かめたので、LineName は必ず名前を返す。
	branch, _ := decl.LineName(*line, next)

	log.Printf("🔖 タグから最新リリースバージョンを取得: 【 %s 】", current)
	log.Printf("➡️ 次のリリースバージョンを作成: 【 %s 】", next)
	log.Printf("🌱 ブランチを作成: %s → 【 %s 】", *base, branch)

	exists, err := r.remoteBranchExists(branch)
	if err != nil {
		return err
	}
	if exists {
		return xerrors.Wrap(errBranchExists, "❌ ブランチ【 "+branch+" 】")
	}

	status, err := r.output("git", "status", "--porcelain")
	if err != nil {
		return err
	}

	if strings.TrimSpace(status) != "" {
		_ = r.run(step{name: "git", args: []string{"status", "--short"}})

		return errDirtyWorktree
	}

	if err := r.runAll(branchSteps(*base, branch)); err != nil {
		return err
	}

	log.Printf("✅ デフォルトブランチを %s に切り替えて、プッシュしました。", branch)

	return nil
}

func hostRunner() runner {
	return runner{run: run, output: output, remoteBranchExists: remoteBranchExists, remoteRef: remoteRef, record: hostRecord}
}

// remoteRef は、origin の ref（完全名）の commit を返す。annotated tag は commit まで剥がす。remoteBranchExists と同じく、
// 「無い」（found が偽）と「確認できなかった」（エラー）を畳まない。
func remoteRef(ref string) (string, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()

	//nolint:gosec // ref は宣言とタグの版から組み立てた名前
	out, err := exec.CommandContext(ctx, "git", "ls-remote", "--exit-code", "origin", ref, ref+"^{}").Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == lsRemoteNotFound {
			return "", false, nil
		}

		return "", false, xerrors.Wrapf(errRemoteRef, "git ls-remote origin %s（origin へ照会できません）: %v", ref, err)
	}

	return parseLsRemote(string(out), ref)
}

// parseLsRemote は、`git ls-remote` の出力 out から、名前がちょうど ref の行の commit を返す。剥がした行（ref^{}）が
// あればそちらを返す。空の出力だけが「無い」。形の正しい別の ref の行は数えない。`<commit>\t<名前>` の形でない行（空白
// だけの行、名前の末尾に CR や空白のある行を含む）、同じ名前で commit の違う行、剥がす前の行の無い剥がした行は
// errRemoteRef。
func parseLsRemote(out, ref string) (string, bool, error) {
	if out == "" {
		return "", false, nil
	}

	var direct, peeled string

	for line := range strings.SplitSeq(strings.TrimSuffix(out, "\n"), "\n") {
		sha, name, ok := strings.Cut(line, "\t")
		if !ok || !ghactions.FullSHA.MatchString(sha) || name == "" || strings.ContainsAny(name, " \t\r\n\v\f") {
			return "", false, xerrors.Wrapf(errRemoteRef, "git ls-remote の行 %q を読めません", line)
		}

		var slot *string

		switch name {
		case ref:
			slot = &direct
		case ref + "^{}":
			slot = &peeled
		default:
			continue
		}

		if *slot != "" && *slot != sha {
			return "", false, xerrors.Wrapf(errRemoteRef, "%s が違う commit で2つあります（%s・%s）", name, *slot, sha)
		}

		*slot = sha
	}

	switch {
	case peeled != "" && direct == "":
		return "", false, xerrors.Wrapf(errRemoteRef, "%s^{} があり %s がありません", ref, ref)
	case peeled != "":
		return peeled, true, nil
	case direct != "":
		return direct, true, nil
	default:
		return "", false, nil
	}
}

// remoteBranchExists は、origin に同名ブランチが既にあるかを返します。
//
// **「無い」と「確認できなかった」を畳まない。** `git ls-remote --exit-code` は、見つからない
// とき 2 を、origin を解決できない・認証が通らないときは別の値を返す。両方を「無い」にすると、
// 照会が失敗しただけで「衝突なし」と判定し、取り消しの効かない手順（push・デフォルトブランチ
// 切替）へ進む。確認できなかったときはエラーを返して止める。
func remoteBranchExists(branch string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()

	//nolint:gosec // branch はタグ由来のバージョン文字列
	err := exec.CommandContext(ctx, "git", "ls-remote", "--exit-code", "--heads", "origin", branch).Run()
	if err == nil {
		return true, nil
	}

	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == lsRemoteNotFound {
		return false, nil
	}

	return false, xerrors.Wrap(err, "git ls-remote origin "+branch+"（origin へ照会できません）")
}

func run(s step) error {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, s.name, s.args...) //nolint:gosec // 引数は本ファイル内で組み立てた固定手順
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		return xerrors.Wrap(err, "failed: "+s.String())
	}

	return nil
}

// runAll は、失敗した時点で残りの手順を実行しません。
func (r runner) runAll(steps []step) error {
	for _, s := range steps {
		if err := r.run(s); err != nil {
			return err
		}
	}

	return nil
}

// output は、コマンドの標準出力を返す。失敗しても、それまでの標準出力を誤りと一緒に返す（`gh api --include` の状態行を
// 読むため）。標準エラー出力は誤りの exec.ExitError が持つ。
func output(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()

	out, err := exec.CommandContext(ctx, name, args...).Output() //nolint:gosec // 引数は本ファイル内の固定値
	if err != nil {
		return string(out), xerrors.Wrap(err, "failed: "+name+" "+strings.Join(args, " "))
	}

	return string(out), nil
}
