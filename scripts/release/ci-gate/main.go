// ci-gate は、Pull Request の gate と線の検証の判定を行う（ADR-0603 決定17・18・37・38）。
//
//	changes: 走るべき検査と部分を決め、GITHUB_OUTPUT の run へ JSON の配列で書く。検査をまとめて起動する workflow と、
//	         部分を持つ検査の workflow の job select が読む。
//	needs:   needs のすべての job が success であることの判定。宣言を読まない。
//	poll:    Pull Request の gate の判定を、走るべき検査の workflow の run を問い合わせて行う（changes と同じ規則で集合を決める）。
//	line-poll: 線の検証の判定を、線への push の木の検査の workflow の run を問い合わせて行う。
//
// 宣言（checks.json と branches.json）は、引数の rev の木から読む。changes と poll は、Pull Request の base の commit と merge の
// 結果の木の両方の宣言を読み、どちらかで走るべき検査を走るべきとする —— Pull Request の側の宣言だけで判定すると、その
// Pull Request が宣言を1行変えるだけで自分の検査を省ける。
//
// 終了コードは、合格が 0、判定が不合格か入力が誤っているときが 1、宣言に検査が無いときが 2（ADR-0702 決定13）。
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

var (
	errUsage = xerrors.New("使い方が誤っています")
	errEvent = xerrors.New("線の検証は線への push でだけ判定します")
	errWrite = xerrors.New("出力先に書けません")
)

const pathErrFormat = "%s: %v"

func main() {
	log.SetFlags(0)
	if err := run(os.Args[1:], hostGit("."), os.Getenv, os.Stdout); err != nil {
		log.Printf("❌ ci-gate: %v", err)
		if xerrors.Is(err, checksdecl.ErrNoChecks) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

type options struct {
	declRev string
	merge   string
	base    string
	head    string
	baseRef string
	event   string
	ref     string
	output  string
	summary string
	start   time.Time // このプログラムの起動
}

func run(args []string, g gitReader, getenv func(string) string, out io.Writer) error {
	return runWith(args, g, getenv, out, runsAPI{}, realClock())
}

// runWith は、run に、workflow runs の API（零なら [envRuns] で作る）と時計を渡す形。api と c を使うのは poll と line-poll だけ。
func runWith(args []string, g gitReader, getenv func(string) string, out io.Writer, api runsAPI, c clock) error {
	if len(args) == 0 {
		return xerrors.Wrap(errUsage, "ci-gate <changes|needs|poll|line-poll> [flags]")
	}
	sub := args[0]
	fs := flag.NewFlagSet(sub, flag.ContinueOnError)
	fs.SetOutput(out)
	o := options{start: c.now()}
	fs.StringVar(&o.declRev, "decl-rev", "", "宣言を読む rev（Pull Request では base の commit）")
	fs.StringVar(&o.base, "base", "", "差分の基点の commit")
	fs.StringVar(&o.merge, "merge", "", "changes・poll: Pull Request の merge commit。base と宣言をその第1の親から読む（--decl-rev・--base の代わり）")
	fs.StringVar(&o.head, "head", "", "差分の先の commit（--merge が無ければ、Pull Request の側の宣言もこの木から読む）")
	fs.StringVar(&o.baseRef, "base-ref", "", "Pull Request の base のブランチ名")
	fs.StringVar(&o.event, "event", "", "line-poll: 起動したイベント")
	fs.StringVar(&o.ref, "ref", "", "line-poll: 起動した ref")
	fs.StringVar(&o.output, "output", "", "changes: 出力を追記するファイル（GITHUB_OUTPUT）")
	fs.StringVar(&o.summary, "summary", "", "needs・poll・line-poll: 判定の表を追記するファイル（GITHUB_STEP_SUMMARY）")
	if err := fs.Parse(args[1:]); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if sub == "needs" {
		return runNeeds(o, getenv, out)
	}
	if o.merge != "" {
		if (sub != "changes" && sub != "poll") || o.declRev != "" || o.base != "" {
			return xerrors.Wrap(errUsage, "--merge は changes・poll で、--decl-rev と --base の代わりに渡します")
		}
		base, err := prBase(g, o.merge, o.head)
		if err != nil {
			return err
		}
		o.declRev, o.base = base, base
	}
	if o.declRev == "" {
		return xerrors.Wrap(errUsage, "--decl-rev が要ります")
	}
	d, b, err := readDecls(g, o.declRev)
	if err != nil {
		return err
	}

	switch sub {
	case "changes":
		return runPR(o, g, d, b, out)
	case "poll", "line-poll":
		if api.list == nil {
			a, err := envRuns(getenv)
			if err != nil {
				return err
			}
			api = a
		}
		if sub == "poll" {
			return runPoll(o, g, d, b, api, getenv, c, out)
		}
		return runLinePoll(o, d, b, api, getenv, c, out)
	default:
		return xerrors.Wrapf(errUsage, "未知のサブコマンド %q", sub)
	}
}

// errMerge は、--merge の commit が、Pull Request の head を第2の親に持つ merge commit でないことを表す。
var errMerge = xerrors.New("Pull Request の merge commit ではありません")

// prBase は、Pull Request の merge commit merge の第1の親を、宣言と差分の基点として返す。merge commit でないか、
// 第2の親が head でなければ errMerge（第1の親を使う理由は scripts/README.md の ci-gate/）。
func prBase(g gitReader, merge, head string) (string, error) {
	if head == "" {
		return "", xerrors.Wrap(errUsage, "--merge には --head が要ります")
	}
	ps, err := g.parents(merge)
	if err != nil {
		return "", err
	}
	if len(ps) != 2 {
		return "", xerrors.Wrapf(errMerge, "%s の親が %d 個です", merge, len(ps))
	}
	if ps[1] != head {
		return "", xerrors.Wrapf(errMerge, "%s の第2の親 %s が head %s と違います", merge, ps[1], head)
	}
	return ps[0], nil
}

// runNeeds は、needs のサブコマンドの判定を行う。宣言を読まず、受け取る flag は --summary だけである。
func runNeeds(o options, getenv func(string) string, out io.Writer) error {
	if o.declRev != "" || o.merge != "" || o.base != "" || o.head != "" || o.baseRef != "" || o.event != "" || o.ref != "" || o.output != "" {
		return xerrors.Wrap(errUsage, "needs が受け取るのは --summary だけです")
	}
	needs, err := parseNeeds(getenv("NEEDS"))
	if err != nil {
		return err
	}
	rows, verdict := judgeNeeds(needs)
	return report(o.summary, "needs", rows, verdict, out)
}

// runPR は、changes のサブコマンドを行い、[planPR] が選んだ検査と部分を o.output へ書く。
func runPR(o options, g gitReader, d checksdecl.Decl, b branchdecl.Branches, out io.Writer) error {
	if o.output == "" {
		return xerrors.Wrap(errUsage, "changes には --output が要ります")
	}
	p, err := planPR(o, g, d, b)
	if err != nil {
		return err
	}
	return writeChanges(o.output, p.run, len(p.files), p.notes, out)
}

// prPlan は、Pull Request で判定する検査と、そのうち走るべき検査。judged は [mergeDecls] の、should は
// [selectChecks] の、run は [runList] の、removed は [removedChecks] の結果で、notes は表に添える行。
type prPlan struct {
	judged checksdecl.Decl
	should []string
	run    []string
	notes  []string
	files  []string

	removed []checksdecl.Check
}

// planPR は、base の宣言 d・b、merge の結果の木の宣言、変更したファイルから、Pull Request で走るべき検査を決める。
// changes・poll が同じ規則で決める。
func planPR(o options, g gitReader, d checksdecl.Decl, b branchdecl.Branches) (prPlan, error) {
	if o.base == "" || o.head == "" || o.baseRef == "" {
		return prPlan{}, xerrors.Wrap(errUsage, "--base・--head・--base-ref が要ります")
	}
	rev := o.merge
	if rev == "" {
		rev = o.head
	}
	td, tb, err := readDecls(g, rev)
	if err != nil {
		return prPlan{}, xerrors.Wrap(err, "merge の結果の木の宣言")
	}
	judged := mergeDecls(d, td)
	files, err := changedFiles(g, o.base, o.head)
	if err != nil {
		return prPlan{}, err
	}
	// remover:replace-begin
	ch, notes, err := prChange(g, td, d, o, files)
	if err != nil {
		return prPlan{}, err
	}
	// remover:replace-with
	// = // 取り除いた後の木には取り除きの判定が無いので、select の検査は省かずに走らせる。
	// = ch, notes := checksdecl.Change{Files: files, RemovalTouched: true}, []string(nil)
	// remover:replace-end
	should, err := selectChecks(judged, ch, o.baseRef, selector{d, b}, selector{judged, tb})
	if err != nil {
		return prPlan{}, err
	}
	return prPlan{judged: judged, should: should, run: runList(judged, files, should), notes: notes, files: files, removed: removedChecks(d, td)}, nil
}

func readChecks(g gitReader, rev string) (checksdecl.Decl, error) {
	raw, err := g.show(rev, checksdecl.File)
	if err != nil {
		return checksdecl.Decl{}, err
	}
	d, err := checksdecl.Parse(raw)
	if err != nil {
		return checksdecl.Decl{}, xerrors.Wrapf(err, "%s:%s", rev, checksdecl.File)
	}
	return d, nil
}

func readDecls(g gitReader, rev string) (checksdecl.Decl, branchdecl.Branches, error) {
	d, err := readChecks(g, rev)
	if err != nil {
		return checksdecl.Decl{}, branchdecl.Branches{}, err
	}
	braw, err := g.show(rev, branchdecl.File)
	if err != nil {
		return checksdecl.Decl{}, branchdecl.Branches{}, err
	}
	tmp, cleanup, err := workdir.Temp("", "ci-gate-")
	if err != nil {
		return checksdecl.Decl{}, branchdecl.Branches{}, xerrors.Wrap(err, "作業ディレクトリ")
	}
	defer cleanup()
	p := filepath.Join(tmp, "branches.json")
	if err := os.WriteFile(p, braw, 0o600); err != nil {
		return checksdecl.Decl{}, branchdecl.Branches{}, xerrors.Wrap(err, "分岐の宣言の写し")
	}
	b, err := branchdecl.Read(p)
	if err != nil {
		return checksdecl.Decl{}, branchdecl.Branches{}, xerrors.Wrapf(err, "%s:%s", rev, branchdecl.File)
	}
	if err := branchdecl.Validate(b); err != nil {
		return checksdecl.Decl{}, branchdecl.Branches{}, xerrors.Wrapf(err, "%s:%s", rev, branchdecl.File)
	}
	return d, b, nil
}

// runList は、changes の job の出力（run）の並び。走るべき検査 should のあとに、そのうち部分を持つ検査の走る部分を
// [checksdecl.PartRef] の字面で続ける。gate の caller の job は検査の名前で、束の workflow の step は部分の字面で選ぶ。
//
// 部分を持つ検査が走るのに部分が1つも選ばれないとき（外した部分の paths にだけ当たる変更）は、その検査の部分を全部走らせる。
// 選ばれた部分が0の束の job は判定で落ちるので、gate の側で走らせる部分を明示する。
func runList(judged checksdecl.Decl, files, should []string) []string {
	parts := judged.SelectParts(files, should)
	for _, c := range judged.Checks {
		if len(c.Parts) == 0 || !slices.Contains(should, c.Name) {
			continue
		}
		prefix := checksdecl.PartRef(c.Name, "")
		if slices.ContainsFunc(parts, func(r string) bool { return strings.HasPrefix(r, prefix) }) {
			continue
		}
		for _, p := range c.Parts {
			parts = append(parts, checksdecl.PartRef(c.Name, p.Name))
		}
	}
	return append(slices.Clone(should), parts...)
}

// writeChanges は、走るべき検査と部分を JSON の配列で output へ追記する。0件は null ではなく [] と書く。
func writeChanges(output string, should []string, nFiles int, notes []string, out io.Writer) error {
	if should == nil {
		should = []string{}
	}
	enc, err := json.Marshal(should)
	if err != nil {
		return xerrors.Wrap(err, "出力の組み立て")
	}
	fmt.Fprintf(out, "ℹ️ ci-gate changes: 変更したファイル %d 件、走るべき検査 %d 件: %s\n", nFiles, len(should), checksdecl.JoinNames(should))
	for _, n := range notes {
		fmt.Fprintf(out, "ℹ️ %s\n", n)
	}
	if output == "" {
		return xerrors.Wrap(errUsage, "出力先がありません")
	}
	f, err := os.OpenFile(filepath.Clean(output), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return xerrors.Wrapf(errWrite, pathErrFormat, output, err)
	}
	defer func() { _ = f.Close() }()
	if _, err := fmt.Fprintf(f, "run=%s\n", enc); err != nil {
		return xerrors.Wrapf(errWrite, pathErrFormat, output, err)
	}
	return nil
}

// report は判定の表を out と summary へ全件書き、verdict を返す。notes は表の前に1行ずつ書く。不合格なら、失敗した job と step、
// 次の一手の案内（[advice]）を表の後に書く。
func report(summary, title string, rows []row, verdict error, out io.Writer, notes ...string) error {
	var b strings.Builder
	fmt.Fprintf(&b, "## %s\n\n", title)
	for _, n := range notes {
		fmt.Fprintf(&b, "%s\n\n", n)
	}
	fmt.Fprint(&b, "| 検査 | 合否に数える | 走るべき | 結果 | 判定 |\n| --- | --- | --- | --- | --- |\n")
	for _, r := range rows {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", r.Name, yesNo(r.Required), yesNo(r.Should), resultCell(r), mark(r))
	}
	if verdict != nil {
		fmt.Fprintf(&b, "\n❌ %v\n", verdict)
		writeFailedJobs(&b, rows)
		for _, line := range advice(rows) {
			fmt.Fprintf(&b, "\n💡 %s\n", line)
		}
	} else {
		fmt.Fprintf(&b, "\n✅ %d 件を確かめました\n", len(rows))
	}
	fmt.Fprint(out, b.String())
	if summary != "" {
		f, err := os.OpenFile(filepath.Clean(summary), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return xerrors.Wrapf(errWrite, pathErrFormat, summary, err)
		}
		defer func() { _ = f.Close() }()
		if _, err := fmt.Fprint(f, b.String()); err != nil {
			return xerrors.Wrapf(errWrite, pathErrFormat, summary, err)
		}
	}
	return verdict
}

// mark は、表の判定の欄。合否に数えない検査は、結果によらず - にする。
func mark(r row) string {
	switch {
	case !r.Required:
		return "-"
	case r.State == stateOK:
		return "✅"
	case r.State == statePending:
		return "⏳"
	}
	return "❌"
}

// resultCell は、表の結果の欄。run の URL が分かれば、run へのリンクにする。
func resultCell(r row) string {
	if r.URL == "" {
		return r.Result
	}
	return "[" + r.Result + "](" + r.URL + ")"
}

// advice は、合格しなかった、合否に数える検査の状態ごとの、次の一手の案内。
func advice(rows []row) []string {
	seen := map[runState]bool{}
	for _, r := range rows {
		if r.Required && (r.RunID != 0 || r.State == stateNotMade) {
			seen[r.State] = true
		}
	}
	var out []string
	if seen[stateFailed] {
		out = append(out, "失敗した検査だけを走り直したときは、その検査が成功した後で、この gate も走り直してください。この gate は、検査の走り直しでは起動しません。")
	}
	if seen[stateNotMade] {
		out = append(out, "run の作成が遅れただけなら、この gate を走り直すと合格します。base を付け替えた後は、前の base で走った run を数えないので、push するか、Pull Request を閉じて開き直してください。")
	}
	return out
}

func yesNo(v bool) string {
	if v {
		return "はい"
	}
	return "いいえ"
}

// envRuns は、環境変数の GITHUB_API_URL（無ければ https://api.github.com）・GITHUB_GRAPHQL_URL（無ければ
// https://api.github.com/graphql）・GITHUB_REPOSITORY・GITHUB_TOKEN で GitHub の API を読む runsAPI を返す。
// GITHUB_REPOSITORY か GITHUB_TOKEN が無ければ使い方の誤り。
func envRuns(getenv func(string) string) (runsAPI, error) {
	repo, token := getenv("GITHUB_REPOSITORY"), getenv("GITHUB_TOKEN")
	if repo == "" || token == "" {
		return runsAPI{}, xerrors.Wrap(errUsage, "poll と line-poll には GITHUB_REPOSITORY と GITHUB_TOKEN が要ります")
	}
	base := getenv("GITHUB_API_URL")
	if base == "" {
		base = "https://api.github.com"
	}
	graphql := getenv("GITHUB_GRAPHQL_URL")
	if graphql == "" {
		graphql = "https://api.github.com/graphql"
	}
	return ghAPI(&http.Client{Timeout: gitTimeout}, base, graphql, repo, token), nil
}

// gateCreated は、環境変数 GITHUB_RUN_ID の run（この判定を走らせている run）が作られた時刻を返す。再実行しても最初の試行の時刻のまま。
// rate limit で拒まれたとき・一時的に失敗したときの読み直しは [readWithRetry]。
func gateCreated(ctx context.Context, api runsAPI, getenv func(string) string, c clock, deadline time.Time, out io.Writer) (time.Time, error) {
	id, err := strconv.ParseInt(getenv("GITHUB_RUN_ID"), 10, 64)
	if err != nil || id <= 0 {
		return time.Time{}, xerrors.Wrapf(errUsage, "GITHUB_RUN_ID=%q が gate の run の ID ではありません", getenv("GITHUB_RUN_ID"))
	}
	return readWithRetry(ctx, c, deadline, out, "gate の run の作成", func(ctx context.Context) (time.Time, error) { return api.created(ctx, id) })
}

// runPoll は、poll のサブコマンドの判定を行う。走るべき検査を changes と同じ規則で起動の時に一度だけ決め、この Pull Request が
// 起動した run を問い合わせて判定する。
func runPoll(o options, g gitReader, d checksdecl.Decl, b branchdecl.Branches, api runsAPI, getenv func(string) string, c clock, out io.Writer) error {
	const title = "gate"
	p, err := planPR(o, g, d, b)
	if err != nil {
		return err
	}
	own, err := readOwnPull(getenv("GITHUB_EVENT_PATH"), o.head, o.baseRef)
	if err != nil {
		return err
	}
	removed, err := judgeRemoved(p.removed)
	notes := slices.Concat(p.notes, removed)
	if err != nil {
		return report(o.summary, title, nil, err, out, notes...)
	}
	ctx := context.Background()
	w := window{start: o.start, settled: o.start.Add(settleTime), deadline: o.start.Add(pollTimeout)}
	q := runsQuery{headSHA: o.head, event: "pull_request"}
	created, err := gateCreated(ctx, api, getenv, c, w.deadline, out)
	if err != nil {
		return err
	}
	rows, verdict := pollOwn(ctx, api, own, created, c, expectations(p.judged, p.should), q, w, out)
	addFailedJobs(ctx, api.jobs, rows, out)
	return report(o.summary, title, rows, verdict, out, notes...)
}

// pollOwn は、own が起動した検査 exps の run を、最後の base の変更より後のものだけで判定する。合格の直前に、gate の run の作成
// created から head と base が変わっていないことを確かめる。
func pollOwn(ctx context.Context, api runsAPI, own ownPull, created time.Time, c clock, exps []expectation, q runsQuery, w window, out io.Writer) ([]row, error) {
	s, err := settledPull(ctx, c, api.pull, own, w, out)
	if err != nil {
		return nil, err
	}
	rows, err := pollRuns(ctx, ownRuns(api.list, own, s.lastChange()), c, exps, q, w, out)
	if err != nil {
		return rows, err
	}
	s, err = readPull(ctx, c, api.pull, own, w, out)
	if err != nil {
		return rows, err
	}
	return rows, own.unchanged(s, created)
}

// runLinePoll は、line-poll のサブコマンドの判定を行う。線への push でだけ、push した commit（--decl-rev）の木の検査の、
// その線への push の run を問い合わせて判定する。
func runLinePoll(o options, d checksdecl.Decl, b branchdecl.Branches, api runsAPI, getenv func(string) string, c clock, out io.Writer) error {
	if o.event != "push" {
		return xerrors.Wrapf(errEvent, "event=%q", o.event)
	}
	branch, ok := strings.CutPrefix(o.ref, "refs/heads/")
	if !ok || !b.IsLine(branch) {
		return xerrors.Wrapf(errEvent, "ref=%q は線ではありません", o.ref)
	}
	ctx := context.Background()
	deadline := o.start.Add(pollTimeout)
	created, err := gateCreated(ctx, api, getenv, c, deadline, out)
	if err != nil {
		return err
	}
	tree := checksdecl.Decl{Checks: d.TreeCheckDecls()}
	rows, verdict := pollRuns(ctx, api.list, c, expectations(tree, tree.Names()), runsQuery{headSHA: o.declRev, event: "push", branch: branch}, window{since: created.Add(-staleMargin), start: o.start, deadline: deadline}, out)
	addFailedJobs(ctx, api.jobs, rows, out)
	return report(o.summary, "line-gate", rows, verdict, out)
}
