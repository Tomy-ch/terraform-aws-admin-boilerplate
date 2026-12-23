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

	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/workflow"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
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
	State  string `json:"state"`
	Merged *bool  `json:"merged"`
	Head   *struct {
		SHA string `json:"sha"`
	} `json:"head"`
	Base *struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// readPromotionPR は、Pull Request number を読み、head が head と一致し、base がデプロイブランチであることを確かめて、その
// base のデプロイブランチの名前を返します。
func readPromotionPR(a ghactions.API, b branches, number, head string) (promotionPR, string, error) {
	if _, err := strconv.ParseUint(number, 10, 31); err != nil || number == "0" || !sourceSHAFormat.MatchString(head) {
		return promotionPR{}, "", xerrors.Wrapf(errUsage, "-pr %q・-head %q", number, head)
	}
	var pr promotionPR
	if err := a.One("/pulls/"+number, &pr); err != nil {
		return promotionPR{}, "", err
	}
	if pr.Head == nil || pr.Base == nil || pr.Merged == nil || pr.State == "" {
		return promotionPR{}, "", xerrors.Wrapf(ghactions.ErrAPI, "Pull Request #%s の state・merged・head・base を読めません", number)
	}
	if pr.Head.SHA != head {
		return promotionPR{}, "", xerrors.Wrapf(errPromotionPR, "#%s の head は %s で、指定の %s ではありません", number, pr.Head.SHA, head)
	}
	if _, ok := b.DeployForBranch(pr.Base.Ref); !ok {
		return promotionPR{}, "", xerrors.Wrapf(errPromotionPR, "#%s の base %s はデプロイブランチではありません", number, pr.Base.Ref)
	}
	return pr, pr.Base.Ref, nil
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
	pr, base, err := readPromotionPR(a, b, number, head)
	if err != nil {
		return err
	}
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
	return checkSource(root, sourceRequest{base: base, baseSHA: tip, headSHA: head, def: meta.DefaultBranch}, ops, verify, out)
}

// mergedReporters は、merge した昇格の Pull Request number（head が head）について、宛先の ruleset が required とする各
// context の名前の check run を head の commit からすべて読み、どれも、その context を報告する workflow のファイル
// （[expectedReporters]）の run から GitHub Actions が出したものであることを確かめます。違うものがあるか、check run を1つも
// 持たない context があれば errReporter。
func mergedReporters(root string, c githubClient, repo, number, head string, out io.Writer) error {
	b, err := readBranches(root)
	if err != nil {
		return err
	}
	checks, err := readChecks(root)
	if err != nil {
		return err
	}
	a, err := newPromotionAPI(c, repo)
	if err != nil {
		return err
	}
	pr, base, err := readPromotionPR(a, b, number, head)
	if err != nil {
		return err
	}
	if !*pr.Merged {
		return xerrors.Wrapf(errPromotionPR, "#%s は merge されていません", number)
	}
	d, _ := b.DeployForBranch(base)
	contexts, err := deployContexts(d.Env, checks)
	if err != nil {
		return err
	}
	expected, err := expectedReporters(root, contexts)
	if err != nil {
		return err
	}
	runs, err := ghactions.CheckRuns(a, head)
	if err != nil {
		return err
	}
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
		got, seen := paths[r.SuiteID]
		if !seen {
			if got, err = ghactions.SuiteWorkflowPath(a, r.SuiteID); err != nil {
				return err
			}
			paths[r.SuiteID] = got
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
	if len(findings) > 0 {
		for _, f := range findings {
			fmt.Fprintf(out, "❌ %s\n", f)
		}
		return xerrors.Wrapf(errReporter, "%s の #%s の head %s で %d 件", base, number, head[:7], len(findings))
	}
	fmt.Fprintf(out, "✅ %s: %s の #%s の head %s の required の名前の check %d 件は、どれも期待する workflow が報告しています\n",
		toolName, base, number, head[:7], counted)
	return nil
}

// expectedReporters は、contexts の各々について、その名前の job を持つ workflow のファイルを root の .github/workflows から
// 探し、context → ファイル（リポジトリ直下からの位置）を返します。job の名前は name: があればその値、無ければ id である。
// どのファイルにも無いか、2つ以上のファイルに在れば errNoReporter。
func expectedReporters(root string, contexts []string) (map[string]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, workflowsDir))
	if err != nil {
		return nil, xerrors.Wrapf(err, "%s の読み取り", workflowsDir)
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
			return nil, xerrors.Wrapf(err, "%s の読み取り", file)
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
