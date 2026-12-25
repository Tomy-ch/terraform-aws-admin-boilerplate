package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/ghactions"
	"scripts/lib/workdir"
	"scripts/lib/workflow"
	"scripts/lib/xerrors"
)

// 昇格を merge する手順の前後の確かめ（ADR-0603 決定31）。required の check は名前と報告元の app でしか照合されないので、
// merge の前に出所の検査を今の状態で取り直し、merge の後に required の名前の check の報告元の workflow のファイルを照らす。

var (
	errPromotionPR = xerrors.New("Pull Request が昇格の確かめの対象ではありません")
	errReporter    = xerrors.New("required の名前の check の報告元が、期待する workflow と合いません（ADR-0603 決定31）。次の昇格を止めてください")
	errNoReporter  = xerrors.New("required の context を報告する workflow を宣言から1つに決められません")
	jobName        = regexp.MustCompile(`^ {4}name:[ \t]*(.*?)[ \t]*$`)
)

// promotionPR は、昇格の Pull Request の、確かめに使う欄。
type promotionPR struct {
	State          string  `json:"state"`
	Merged         *bool   `json:"merged"`
	MergeCommitSHA *string `json:"merge_commit_sha"`
	Head           *struct {
		SHA string `json:"sha"`
	} `json:"head"`
	Base *struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// fetchPromotionPR は、Pull Request number を読み、head が head と一致することを確かめて返します。base がデプロイブランチで
// あることは、呼び手が信頼する宣言で確かめる。
func fetchPromotionPR(a ghactions.API, number, head string) (promotionPR, error) {
	if _, err := strconv.ParseUint(number, 10, 31); err != nil || number == "0" || !sourceSHAFormat.MatchString(head) {
		return promotionPR{}, xerrors.Wrapf(errUsage, "-pr %q・-head %q", number, head)
	}
	var pr promotionPR
	if err := a.One("/pulls/"+number, &pr); err != nil {
		return promotionPR{}, err
	}
	if pr.Head == nil || pr.Base == nil || pr.Merged == nil || pr.State == "" {
		return promotionPR{}, xerrors.Wrapf(ghactions.ErrAPI, "Pull Request #%s の state・merged・head・base を読めません", number)
	}
	if pr.Head.SHA != head {
		return promotionPR{}, xerrors.Wrapf(errPromotionPR, "#%s の head は %s で、指定の %s ではありません", number, pr.Head.SHA, head)
	}
	return pr, nil
}

// deployOf は、Pull Request の base が b のデプロイブランチであればそれを返し、でなければ errPromotionPR を返します。
func deployOf(b branches, pr promotionPR, number string) (branchdecl.DeployBranch, error) {
	d, ok := b.DeployForBranch(pr.Base.Ref)
	if !ok {
		return branchdecl.DeployBranch{}, xerrors.Wrapf(errPromotionPR, "#%s の base %s はデプロイブランチではありません", number, pr.Base.Ref)
	}
	return d, nil
}

func newPromotionAPI(c githubClient, repo string) (ghactions.API, error) {
	if c.token == "" {
		return ghactions.API{}, errNoToken
	}
	g := ghactions.HTTPGetter{Client: c.http, Token: c.token, Deadline: time.Now().Add(lineVerifyBudget)}
	return ghactions.NewAPI(g, c.base, repo), nil
}

// mergeSource は、昇格を merge する直前に、open な Pull Request number（head が head）について、出所の検査（[checkSource]）
// を今の状態で取り直します。base の commit は宛先のデプロイブランチの今の先頭、デフォルトブランチは今のものを GitHub から
// 読む。git の問い合わせは root の clone の refs/remotes/origin/ を使うので、呼び手は先に fetch しておく。
func mergeSource(root string, c githubClient, repo, number, head string, ops gitOps, out io.Writer) error {
	b, err := readBranches(root)
	if err != nil {
		return err
	}
	a, err := newPromotionAPI(c, repo)
	if err != nil {
		return err
	}
	pr, err := fetchPromotionPR(a, number, head)
	if err != nil {
		return err
	}
	d, err := deployOf(b, pr, number)
	if err != nil {
		return err
	}
	base := d.Branch
	if pr.State != "open" {
		return xerrors.Wrapf(errPromotionPR, "#%s は open ではありません（state %q）", number, pr.State)
	}
	var meta struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := a.One("", &meta); err != nil {
		return err
	}
	if meta.DefaultBranch == "" {
		return xerrors.Wrapf(ghactions.ErrAPI, "%s のデフォルトブランチを読めません", repo)
	}
	tip, err := ghactions.Tip(a, base)
	if err != nil {
		return err
	}
	verify := func(line, sha string) error { return verifyLine(a, line, sha) }
	if err := checkSource(root, sourceRequest{base: base, baseSHA: tip, headSHA: head, def: meta.DefaultBranch}, ops, verify, out); err != nil {
		return err
	}
	fmt.Fprintf(out, "merge は、確かめたリポジトリと head に限って行う: gh pr merge %s --repo %s --merge --match-head-commit %s\n", number, repo, head)
	return nil
}

// mergedReporters は、merge した昇格の Pull Request number（head が head）について、宛先の ruleset が required とする各
// context の名前の check run を head の commit からすべて読み、どれも、その context を報告する workflow のファイル
// （[expectedReporters]）の run から GitHub Actions が出したものであることを確かめます。違うものがあるか、check run を1つも
// 持たない context があれば errReporter。
//
// 期待（宛先・required の context・報告する workflow）は、作業ツリーではなく、merge commit の第1親（merge の前の宛先の
// 先頭）の木を、root の clone の git の object から読んで導く（[trustedRoot]）。作業ツリーは昇格した（まだ信頼しない）木で
// ありうる。呼び手は先に fetch しておく。
func mergedReporters(root string, c githubClient, repo, number, head string, ops gitOps, out io.Writer) error {
	a, err := newPromotionAPI(c, repo)
	if err != nil {
		return err
	}
	pr, err := fetchPromotionPR(a, number, head)
	if err != nil {
		return err
	}
	trusted, err := mergeFirstParent(a, pr, number, head)
	if err != nil {
		return err
	}
	tdir, cleanup, err := trustedRoot(ops.run, root, trusted)
	if err != nil {
		return err
	}
	defer cleanup()
	base, contexts, expected, err := trustedExpectation(tdir, pr, number)
	if err != nil {
		return err
	}
	runs, err := ghactions.CheckRuns(a, head)
	if err != nil {
		return err
	}
	findings, counted, err := reporterFindings(a, runs, contexts, expected)
	if err != nil {
		return err
	}
	if len(findings) > 0 {
		for _, f := range findings {
			fmt.Fprintf(out, "❌ %s\n", f)
		}
		return xerrors.Wrapf(errReporter, "%s の #%s の head %s で %d 件", base, number, head[:7], len(findings))
	}
	fmt.Fprintf(out, "✅ %s: %s の #%s の head %s の required の名前の check %d 件は、どれも期待する workflow（merge の前の先頭 %s の木）が報告しています\n",
		toolName, base, number, head[:7], counted, trusted[:7])
	return nil
}

// mergeFirstParent は、merge した Pull Request number の merge commit が第2親を head に持つ merge であることを確かめ、
// その第1親（merge の前の宛先の先頭）を返します。merge されていないか、そうした merge でなければ errPromotionPR。
func mergeFirstParent(a ghactions.API, pr promotionPR, number, head string) (string, error) {
	if !*pr.Merged || pr.MergeCommitSHA == nil || !sourceSHAFormat.MatchString(*pr.MergeCommitSHA) {
		return "", xerrors.Wrapf(errPromotionPR, "#%s は merge されていないか、merge commit を読めません", number)
	}
	merge, err := ghactions.CommitOf(a, *pr.MergeCommitSHA)
	if err != nil {
		return "", err
	}
	if len(merge.Parents) != 2 || merge.Parents[1] != head {
		return "", xerrors.Wrapf(errPromotionPR, "#%s の merge commit %s は、第2親を head %s に持つ merge ではありません（親 %v）", number, *pr.MergeCommitSHA, head, merge.Parents)
	}
	return merge.Parents[0], nil
}

// trustedExpectation は、信頼する木 tdir の宣言から、Pull Request の宛先のデプロイブランチ、その ruleset が required と
// する context、各 context を報告する workflow のファイル（[expectedReporters]）を導きます。
func trustedExpectation(tdir string, pr promotionPR, number string) (string, []string, map[string]string, error) {
	b, err := readBranches(tdir)
	if err != nil {
		return "", nil, nil, err
	}
	checks, err := readChecks(tdir)
	if err != nil {
		return "", nil, nil, err
	}
	d, err := deployOf(b, pr, number)
	if err != nil {
		return "", nil, nil, err
	}
	contexts, err := deployContexts(d.Env, checks)
	if err != nil {
		return "", nil, nil, err
	}
	expected, err := expectedReporters(tdir, contexts)
	if err != nil {
		return "", nil, nil, err
	}
	return d.Branch, contexts, expected, nil
}

// reporterFindings は、check run のうち名前が expected にあるものについて、GitHub Actions の app が、その名前に期待する
// workflow のファイルの run から報告したものでないものと、check run を1つも持たない contexts の所見を返します。照らした
// check run の数も返す。check suite の workflow のファイルは suite ごとに1回だけ読む。
func reporterFindings(a ghactions.API, runs []ghactions.CheckRun, contexts []string, expected map[string]string) ([]string, int, error) {
	paths := map[int64]string{}
	var findings []string
	counted := 0
	seen := map[string]bool{}
	for _, r := range runs {
		want, ok := expected[r.Name]
		if !ok {
			continue
		}
		counted++
		seen[r.Name] = true
		if r.AppID != githubActionsAppID {
			findings = append(findings, fmt.Sprintf("check run %d（%s）を app %d が報告しています", r.ID, r.Name, r.AppID))
			continue
		}
		got, err := suitePath(a, paths, r.SuiteID)
		if err != nil {
			return nil, 0, err
		}
		if got != want {
			findings = append(findings, fmt.Sprintf("check run %d（%s）を %s が報告しています（期待するのは %s）", r.ID, r.Name, got, want))
		}
	}
	for _, ctx := range contexts {
		if !seen[ctx] {
			findings = append(findings, fmt.Sprintf("required の context %s の check run が head にありません", ctx))
		}
	}
	return findings, counted, nil
}

// suitePath は、check suite id の run の workflow のファイルを返します。読んだものは paths に覚え、同じ suite を二度
// 問わない。
func suitePath(a ghactions.API, paths map[int64]string, id int64) (string, error) {
	if got, ok := paths[id]; ok {
		return got, nil
	}
	got, err := ghactions.SuiteWorkflowPath(a, id)
	if err != nil {
		return "", err
	}
	paths[id] = got
	return got, nil
}

// trustedFiles は、trustedRoot が commit から書き出す宣言。
var trustedFiles = []string{branchesFile, checksdecl.File}

// trustedRoot は、手元の clone dir の commit sha の宣言（trustedFiles）と、workflowsDir の直下の workflow（git ls-tree を
// 再帰せずに読んだ項目のうち、mode が 100644 か 100755（通常のファイルの blob）で、.yaml か .yml のもの）を、git の object
// から一時ディレクトリへ書き出し、その置き場と後片付けを返します。作業ツリーは読まない。object が無ければ（fetch していない）
// 失敗する。大文字小文字だけが違う2つの path は、同じファイルへ書かれうるので失敗にし、既に在るファイルは上書きしない。
func trustedRoot(run func(dir string, args ...string) (string, error), dir, sha string) (string, func(), error) {
	if !sourceSHAFormat.MatchString(sha) {
		return "", nil, xerrors.Wrapf(errSourceGit, "信頼する commit %q が完全な SHA ではありません", sha)
	}
	out, cleanup, err := workdir.Temp("", "repo-settings-trusted-")
	if err != nil {
		return "", nil, xerrors.Wrap(err, "一時ディレクトリの作成")
	}
	files := map[string]string{}
	for _, f := range trustedFiles {
		files[f] = sha + ":" + f
	}
	listing, err := run(dir, "ls-tree", "-z", sha, "--", workflowsDir+"/")
	if err != nil {
		cleanup()
		return "", nil, xerrors.Wrapf(errSourceGit, "%s の %s を読めません: %v", sha, workflowsDir, err)
	}
	for _, rec := range strings.Split(strings.TrimSuffix(listing, "\x00"), "\x00") {
		meta, name, ok := strings.Cut(rec, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || (f[0] != "100644" && f[0] != "100755") ||
			(!strings.HasSuffix(name, ".yaml") && !strings.HasSuffix(name, ".yml")) {
			continue
		}
		files[name] = f[2]
	}
	folded := map[string]string{}
	for name := range files {
		key := strings.ToLower(name)
		if other, dup := folded[key]; dup {
			cleanup()
			return "", nil, xerrors.Wrapf(errSourceGit, "%s の %s と %s は大文字小文字を区別しないファイルシステムで同じファイルになります", sha, other, name)
		}
		folded[key] = name
	}
	for name, obj := range files {
		body, err := run(dir, "cat-file", "blob", obj)
		if err == nil {
			err = os.MkdirAll(filepath.Join(out, filepath.Dir(name)), 0o750)
		}
		if err == nil {
			err = writeNew(filepath.Join(out, name), []byte(body))
		}
		if err != nil {
			cleanup()
			return "", nil, xerrors.Wrapf(errSourceGit, "%s の %s を書き出せません: %v", sha, name, err)
		}
	}
	return out, cleanup, nil
}

// writeNew は、まだ無いファイル path を作って body を書きます。既に在れば上書きせずに失敗する。
func writeNew(path string, body []byte) error {
	f, err := os.OpenFile(filepath.Clean(path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(body)
	return xerrors.Join(werr, f.Close())
}

// expectedReporters は、contexts の各々について、その名前の job を持つ workflow のファイルを root の .github/workflows から
// 探し、context → ファイル（リポジトリ直下からの位置）を返します。job の名前は name: があればその値、無ければ id である。
// どのファイルにも無いか、2つ以上のファイルに在れば errNoReporter。
func expectedReporters(root string, contexts []string) (map[string]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, workflowsDir))
	if err != nil {
		return nil, xerrors.Wrapf(err, readFailedFormat, workflowsDir)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	found := map[string][]string{}
	for _, file := range workflow.SelectFiles(names, workflowsDir) {
		src, err := os.ReadFile(filepath.Clean(filepath.Join(root, file)))
		if err != nil {
			return nil, xerrors.Wrapf(err, readFailedFormat, file)
		}
		for _, j := range workflow.SplitJobs(string(src)).Jobs {
			name := reportedName(j)
			if slices.Contains(contexts, name) && !slices.Contains(found[name], file) {
				found[name] = append(found[name], file)
			}
		}
	}
	out := make(map[string]string, len(contexts))
	for _, ctx := range contexts {
		files := found[ctx]
		if len(files) != 1 {
			sort.Strings(files)
			return nil, xerrors.Wrapf(errNoReporter, "context %s の job を持つ workflow: [%s]", ctx, strings.Join(files, ", "))
		}
		out[ctx] = files[0]
	}
	return out, nil
}

// reportedName は、job が check run に付ける名前を返します。job の直下の name: の値（引用符を外す）か、無ければ id。
func reportedName(j workflow.Job) string {
	for _, ln := range j.Lines {
		if m := jobName.FindStringSubmatch(ln.Text); m != nil {
			if v, err := strconv.Unquote(m[1]); err == nil {
				return v
			}
			return strings.Trim(m[1], "'")
		}
	}
	return j.ID
}
