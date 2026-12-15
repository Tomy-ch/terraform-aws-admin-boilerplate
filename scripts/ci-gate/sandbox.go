package main

import (
	"regexp"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// sandbox の apply の判定の job が needs で受ける job の id（.github/workflows/README.md の「sandbox の apply の job」）。
// workflow の形は required-check-lint と oidc-job-lint が見る。
const (
	reuseJob    = "sandbox-apply-reuse"
	identityJob = "apply-sandbox-identity"
	workloadJob = "apply-sandbox-workload"
)

// gateJobs は、apply の job が待つ前提の検査の job（出所の検査と、検出・順序・層・root の検査）。判定の job の needs は、
// これらをすべて持つか、1つも持たないかのどちらかである。持つときは、照合の指示によらず、すべての success を合格の条件にする
// （照合が前提の検査を待たない形で、省いた run の検査の失敗を合格に数えないため）。持たない形は、この判定器が base に入る
// 前の workflow のもの。
var gateJobs = []string{"sandbox-source-check", "sandbox-infra-code-gate", "sandbox-resource-order-check", "sandbox-layer-check", "sandbox-root-check"}

var (
	errSandbox = xerrors.New("sandbox の apply の判定が合格ではありません")
	decimal    = regexp.MustCompile(`^[1-9][0-9]*$`)
	sha40      = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// judgeSandbox は、sandbox の apply の判定（ADR-0603 決定33）。合格は次の2つの形だけである。
//
//   - 実際に apply した形: 照合が success で decision=apply、identity と workload の apply の job がどちらも success
//   - 省いた形: 照合が success で decision=reuse、成功元の run・attempt・Pull Request（数字）と完全な SHA（head と一致）が
//     そろい、identity と workload の apply の job がどちらも skipped
//
// needs はこの3つの job と、gateJobs のすべてか無しで、ほかの形（照合の失敗・取り消し・skip、出力の欠落、指示と結果の
// 不一致、前提の検査の success でない結果）はすべて不合格にする。apply の job の skip を成功に数えるのは、省いた形の中だけ
// である。
func judgeSandbox(needs map[string]need, headSHA string) ([]row, error) {
	if err := sameSet([]string{reuseJob, identityJob, workloadJob}, gateJobs, needs); err != nil {
		return nil, err
	}
	var gates []row
	failed := ""
	for _, name := range gateJobs {
		n, ok := needs[name]
		if !ok {
			continue
		}
		gates = append(gates, row{Name: name, Required: true, Should: true, Result: n.Result, OK: n.Result == "success"})
		if n.Result != "success" && failed == "" {
			failed = name
		}
	}
	if len(gates) != 0 && len(gates) != len(gateJobs) {
		return nil, xerrors.Wrapf(errNeeds, "前提の検査の job を一部だけ持ちます（%d 件のうち %d 件）", len(gateJobs), len(gates))
	}
	rows, err := judgeSandboxResult(needs, headSHA)
	rows = append(rows, gates...)
	if err != nil {
		return rows, err
	}
	if failed != "" {
		return rows, xerrors.Wrapf(errSandbox, "前提の検査の job %s が %q です", failed, needs[failed].Result)
	}

	return rows, nil
}

// judgeSandboxResult は、照合の指示と2つの apply の job の結果を、合格の2つの形に照らします。
func judgeSandboxResult(needs map[string]need, headSHA string) ([]row, error) {
	reuse, id, wl := needs[reuseJob], needs[identityJob], needs[workloadJob]
	decision := reuse.Outputs["decision"]
	rows := []row{
		{Name: reuseJob, Required: true, Should: true, Result: reuse.Result + " decision=" + decision},
		{Name: identityJob, Required: true, Should: true, Result: id.Result},
		{Name: workloadJob, Required: true, Should: true, Result: wl.Result},
	}
	mark := func(ok ...bool) {
		for i := range rows {
			rows[i].OK = ok[i]
		}
	}
	if reuse.Result != "success" {
		mark(false, id.Result == "success", wl.Result == "success")
		return rows, xerrors.Wrapf(errSandbox, "照合の job が %q です", reuse.Result)
	}
	switch decision {
	case "apply":
		mark(true, id.Result == "success", wl.Result == "success")
		if id.Result != "success" || wl.Result != "success" {
			return rows, xerrors.Wrapf(errSandbox, "apply の指示に、identity が %q、workload が %q です", id.Result, wl.Result)
		}
		return rows, nil
	case "reuse":
		o := reuse.Outputs
		complete := decimal.MatchString(o["source-run"]) && decimal.MatchString(o["source-attempt"]) &&
			decimal.MatchString(o["source-pr"]) && sha40.MatchString(o["source-sha"]) && o["source-sha"] == headSHA
		mark(complete, id.Result == "skipped", wl.Result == "skipped")
		if !complete {
			return rows, xerrors.Wrap(errSandbox, "省く指示に、成功元の run・attempt・Pull Request・head と一致する完全な SHA がそろっていません")
		}
		if id.Result != "skipped" || wl.Result != "skipped" {
			return rows, xerrors.Wrapf(errSandbox, "省く指示に、identity が %q、workload が %q です", id.Result, wl.Result)
		}
		rows[0].Result += " source-run=" + o["source-run"] + " source-attempt=" + o["source-attempt"] + " source-pr=" + o["source-pr"] + " source-sha=" + o["source-sha"]
		return rows, nil
	default:
		mark(false, false, false)
		return rows, xerrors.Wrapf(errSandbox, "照合の decision %q を読めません", decision)
	}
}
