package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"scripts/lib/xerrors"
)

var (
	errDeclaredRuleset = xerrors.New("宣言に在る ruleset は消しません。消すなら先に宣言から外してください")
	errRulesetMissing  = xerrors.New("その名前の ruleset はリポジトリにありません")
	errNotReplaced     = xerrors.New("宣言の ruleset が宣言どおりに実在すると確かめられないので、消しません。先に make setup-branch-protection-apply で揃え、管理者の資格情報で消してください")
)

// deleteRuleset は、宣言に無い名前の ruleset を消します。名前に当たるものがちょうど1件で、宣言の ruleset がどれも
// 宣言どおりに実在するとき（[checkReplaced]）だけ消し、ほかのときは何も消さずに失敗します（ADR-0603 決定35）。
func deleteRuleset(ctx context.Context, root string, c githubClient, repo, name string, out io.Writer) error {
	want, err := loadDesired(root)
	if err != nil {
		return err
	}
	for _, r := range want.Rulesets {
		if r.Name == name {
			return xerrors.Wrapf(errDeclaredRuleset, "%s（%s）", name, rulesetFile(name))
		}
	}
	refs, err := fetchRepositoryRulesets(ctx, c, repo)
	if err != nil {
		return err
	}
	ids := map[string][]int64{}
	for _, r := range refs {
		ids[r.Name] = append(ids[r.Name], r.ID)
	}
	switch n := len(ids[name]); n {
	case 0:
		return xerrors.Wrapf(errRulesetMissing, "%s: %s", repo, name)
	case 1:
	default:
		return xerrors.Wrapf(errAmbiguousRuleset, "%s: %d 件", name, n)
	}
	if err := checkReplaced(ctx, c, repo, want.Rulesets, ids); err != nil {
		return err
	}
	id := ids[name][0]
	if err := c.do(ctx, http.MethodDelete, fmt.Sprintf("/repos/%s/rulesets/%d", repo, id), nil, nil); err != nil {
		return err
	}
	fmt.Fprintf(out, "✅ %s の ruleset %s（%d）を消しました\n", repo, name, id)

	return nil
}

// checkReplaced は、宣言の ruleset want がどれもちょうど1件ずつ実在し、承認者数（ADR-0603 決定7 の例外）のほかに宣言との
// 違いが無いことを確かめます。観測できない欄（書き込み権限の無い読み取りには返らない bypass_actors）があるときも
// 失敗します。
func checkReplaced(ctx context.Context, c githubClient, repo string, want []desiredRuleset, ids map[string][]int64) error {
	if len(want) == 0 {
		return errNoRulesets
	}
	names := make([]string, 0, len(want))
	for _, r := range want {
		names = append(names, r.Name)
	}
	bodies, err := fetchRulesetBodies(ctx, c, repo, names, ids)
	if err != nil {
		return err
	}
	d := computeDiff(desired{Rulesets: want}, live{Rulesets: bodies})
	problems := d.findings()
	for _, u := range d.Unobserved {
		problems = append(problems, u+" を観測できません")
	}
	if len(problems) > 0 {
		return xerrors.Wrapf(errNotReplaced, "%s", strings.Join(problems, "; "))
	}
	return nil
}
