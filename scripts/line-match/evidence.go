package main

import (
	"encoding/json"
	"flag"
	"strconv"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// evidenceVersion は、証拠の JSON の形の版です。照合の側は、版が違う証拠を読まない。
const evidenceVersion = 1

// Evidence は、gate の job が検査した木の証拠です。CheckedSHA は run が checkout した commit（pull_request の merge ref の
// commit）で、Parent はその第1親（検査の時点の base）。照合の側は、CheckedSHA の commit を API で読み直して、木と親を
// この申告と独立に確かめる。
type Evidence struct {
	Version     int    `json:"version"`
	Repository  string `json:"repository"`
	RunID       int64  `json:"run_id"`
	RunAttempt  int    `json:"run_attempt"`
	PR          int    `json:"pr"`
	BaseRef     string `json:"base_ref"`
	BaseSHA     string `json:"base_sha"`
	HeadSHA     string `json:"head_sha"`
	CheckedSHA  string `json:"checked_sha"`
	CheckedTree string `json:"checked_tree"`
	Parent      string `json:"checked_parent"`
	ParentTree  string `json:"checked_parent_tree"`
}

// runEvidence は、gate の成功の後の job の環境（GITHUB_SHA・GITHUB_RUN_ID・GITHUB_RUN_ATTEMPT と REST の読み手）と flag
// から証拠を組み、--out へ書きます。検査した commit の木と親は REST から読む。
func runEvidence(args []string, d deps) error {
	fs := flag.NewFlagSet("evidence", flag.ContinueOnError)
	fs.SetOutput(d.stdout)
	pr := fs.Int("pr", 0, "Pull Request の番号")
	baseRef := fs.String("base-ref", "", "Pull Request の base のブランチ名")
	baseSHA := fs.String("base-sha", "", "Pull Request の base の commit")
	headSHA := fs.String("head-sha", "", "Pull Request の head の commit")
	out := fs.String("out", "", "証拠を書くファイル")
	if err := fs.Parse(args); err != nil {
		return xerrors.Wrapf(errUsage, "%v", err)
	}
	if *pr < 1 || *baseRef == "" || !ghactions.FullSHA.MatchString(*baseSHA) || !ghactions.FullSHA.MatchString(*headSHA) || *out == "" || fs.NArg() > 0 {
		return xerrors.Wrap(errUsage, "evidence には --pr・--base-ref・--base-sha・--head-sha・--out が要ります")
	}
	e, err := buildEvidence(d, *pr, *baseRef, *baseSHA, *headSHA)
	if err != nil {
		return err
	}
	body, err := json.MarshalIndent(e, "", "  ")
	if err != nil {
		return xerrors.Wrapf(errWrite, "%v", err)
	}
	return writeFile(*out, append(body, '\n'))
}

func buildEvidence(d deps, pr int, baseRef, baseSHA, headSHA string) (Evidence, error) {
	checked := d.getenv("GITHUB_SHA")
	runID, err1 := strconv.ParseInt(d.getenv("GITHUB_RUN_ID"), 10, 64)
	attempt, err2 := strconv.Atoi(d.getenv("GITHUB_RUN_ATTEMPT"))
	if !ghactions.FullSHA.MatchString(checked) || err1 != nil || runID < 1 || err2 != nil || attempt < 1 {
		return Evidence{}, xerrors.Wrap(errUsage, "GITHUB_SHA・GITHUB_RUN_ID・GITHUB_RUN_ATTEMPT を読めません")
	}
	a, repo, err := apiOf(d)
	if err != nil {
		return Evidence{}, err
	}
	c, err := ghactions.CommitOf(a, checked)
	if err != nil {
		return Evidence{}, err
	}
	if len(c.Parents) != 2 || c.Parents[1] != headSHA || c.Parents[0] != baseSHA {
		return Evidence{}, xerrors.Wrapf(ghactions.ErrAPI, "検査した commit %s は、base %s と head %s を親に持つ merge ではありません", checked, baseSHA, headSHA)
	}
	p, err := ghactions.CommitOf(a, c.Parents[0])
	if err != nil {
		return Evidence{}, err
	}
	return Evidence{
		Version: evidenceVersion, Repository: repo, RunID: runID, RunAttempt: attempt, PR: pr,
		BaseRef: baseRef, BaseSHA: baseSHA, HeadSHA: headSHA,
		CheckedSHA: checked, CheckedTree: c.Tree, Parent: c.Parents[0], ParentTree: p.Tree,
	}, nil
}
