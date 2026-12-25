package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/lintreport"
)

// admin への昇格の受付の配線（ADR-0603 決定40〜42）。受付は admin の出所の検査の job の中に置き、plan の job はその成功を
// 待つ。merge の直前の照合（scripts/release/promotion-lock の merge-check）は、この job が上げる artifact を名前で引く。
const (
	lockFile     = "deploy-gate-admin.yaml"
	lockJob      = "deploy-source-check-admin"
	lockStepID   = "promotion-lock"
	lockRun      = "make promotion-lock-gate RUNNER_MODE=host"
	lockEnvFile  = "PROMOTION_LOCK_FILE"
	lockArtifact = "promotion-lock-${{ github.run_attempt }}"
	// lockJSON は、merge の直前の照合が artifact の中に求めるファイルの名前（scripts/release/promotion-lock の lockFile）。
	lockJSON = "promotion-lock.json"
)

// lockTypes は、受付の判定が draft の状態にも依るので、admin の gate の pull_request の types に足すもの。
var lockTypes = []string{"ready_for_review", "converted_to_draft"}

// lockOutputs は、受付の job の outputs の名前と、それが写す受付の step の output の名前。
var lockOutputs = map[string]string{
	"pr": "pr", "head-sha": "head_sha", "base-sha": "base_sha", "apply-run-id": "apply_run_id",
	"apply-run-attempt": "apply_run_attempt", "apply-head-sha": "apply_head_sha", "mode": "mode",
}

// lockFindings は、deploy-gate-admin.yaml の受付の配線を検査します。workflow が無ければ何もしない（出所の検査の
// required を報告する job の欠けは、ほかの検査が落とす）。
func lockFindings(docs []wfDoc) []lintreport.Finding {
	var findings []lintreport.Finding
	for _, d := range docs {
		if filepath.Base(d.file) != lockFile {
			continue
		}
		findings = append(findings, typesFindings(d, lockTypes)...)
		add := func(line int, format string, args ...any) {
			findings = append(findings, lintreport.Finding{File: d.file, Line: line, Message: "admin の受付（ADR-0603 決定40）: " + fmt.Sprintf(format, args...)})
		}
		i := slices.IndexFunc(d.jobs, func(j wfJob) bool { return j.id == lockJob })
		if i < 0 {
			add(1, "job `%s` がありません", lockJob)
			continue
		}
		job := d.jobs[i]
		lockStepFindings(job, add)
		lockOutputFindings(job, add)
		lockNeedsFindings(d.jobs, add)
	}
	return findings
}

// lockNeedsFindings は、admin の plan を走らせうる job が、それぞれ needs に受付の job を置くことを検査します。
func lockNeedsFindings(jobs []wfJob, add func(int, string, ...any)) {
	for _, j := range jobs {
		if j.id == lockJob || !runsPlan(j) {
			continue
		}
		var needs []string
		if _, n := j.get("needs"); n != nil {
			needs, _ = needsOf(n)
		}
		if !slices.Contains(needs, lockJob) {
			add(j.line, "plan の job `%s` の needs に `%s` を置いてください。受付の前に plan を始めます", j.id, lockJob)
		}
	}
}

// lockStepFindings は、受付の step がちょうど1つで、その後に artifact を上げる step があり、両方が受付の出力先を同じ
// 値で指すことを検査します。
func lockStepFindings(job wfJob, add func(int, string, ...any)) {
	_, steps := job.get("steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		add(job.line, "job `%s` に steps がありません", lockJob)
		return
	}
	lockAt, file := -1, ""
	uploads := 0
	for i, st := range steps.Content {
		if _, r := lookup(st, "run"); r != nil && strings.TrimSpace(r.Value) == lockRun {
			lockOrderFindings(r, lockAt >= 0, uploads > 0, add)
			lockAt = i
			file = lockRunStepFindings(st, r, file, add)
			continue
		}
		_, u := lookup(st, "uses")
		if u == nil || !strings.HasPrefix(u.Value, "actions/upload-artifact@") {
			continue
		}
		uploads++
		if lockAt >= 0 {
			lockUploadFindings(st, u, file, add)
		}
	}
	if lockAt < 0 {
		add(job.line, "job `%s` に `%s` の step がありません", lockJob, lockRun)
	}
	if lockAt >= 0 && uploads != 1 {
		add(job.line, "受付の step の後に、受付の artifact を上げる actions/upload-artifact の step がちょうど1つ要ります（実際: %d）", uploads)
	}
}

// lockOrderFindings は、受付の step r が2つ目であること（dup）と、受付の artifact を上げる step がその前にあること
// （uploadBefore）を違反として報せます。
func lockOrderFindings(r *yaml.Node, dup, uploadBefore bool, add func(int, string, ...any)) {
	if dup {
		add(r.Line, "`%s` の step が2つあります", lockRun)
	}
	if uploadBefore {
		add(r.Line, "受付の artifact を上げる step は、受付の step の後に置いてください")
	}
}

// lockRunStepFindings は、受付の step st（r はその run）の id・条件・出力先の env を検査し、artifact の path と照らす
// 出力先を返します。env が文字列の出力先を持たないときは file をそのまま返し、出力先の名前が違えば空を返します。
func lockRunStepFindings(st, r *yaml.Node, file string, add func(int, string, ...any)) string {
	if _, id := lookup(st, "id"); id == nil || id.Value != lockStepID {
		add(r.Line, "`%s` の step の id を `%s` にしてください。job の outputs がこの id を読みます", lockRun, lockStepID)
	}
	for _, key := range []string{"if", continueOnErrorKey} {
		if k, _ := lookup(st, key); k != nil {
			add(k.Line, "`%s` の step に %s: を置けません", lockRun, key)
		}
	}
	_, env := lookup(st, "env")
	if _, v := lookup(env, lockEnvFile); v != nil && v.Kind == yaml.ScalarNode && v.Tag == "!!str" {
		file = strings.TrimSpace(v.Value)
	}
	if file == "" || filepath.Base(file) != lockJSON {
		add(r.Line, "`%s` の step の env に、名前が `%s` のファイルを指す `%s` を置いてください。merge の直前の照合がその名前で読みます", lockRun, lockJSON, lockEnvFile)
		return ""
	}
	return file
}

// lockUploadFindings は、受付の後の artifact を上げる step st（u はその uses）が、決まった name、受付の出力先 file と
// 同じ path、if-no-files-found: error を持ち、条件を持たないことを検査します。
func lockUploadFindings(st, u *yaml.Node, file string, add func(int, string, ...any)) {
	_, with := lookup(st, "with")
	if _, name := lookup(with, "name"); name == nil || strings.TrimSpace(name.Value) != lockArtifact {
		add(u.Line, "受付の artifact の name は `%s` にしてください。merge の直前の照合が attempt ごとの名前で引きます", lockArtifact)
	}
	if _, path := lookup(with, "path"); path == nil || path.Kind != yaml.ScalarNode || path.Tag != "!!str" || file == "" || strings.TrimSpace(path.Value) != file {
		add(u.Line, "受付の artifact の path は、受付の step の `%s` と同じ値にしてください", lockEnvFile)
	}
	if _, nf := lookup(with, "if-no-files-found"); nf == nil || strings.TrimSpace(nf.Value) != "error" {
		add(u.Line, "受付の artifact の if-no-files-found は error にしてください。組が無いまま成功させません")
	}
	for _, key := range []string{"if", continueOnErrorKey} {
		if k, _ := lookup(st, key); k != nil {
			add(k.Line, "受付の artifact の step に %s: を置けません", key)
		}
	}
}

// lockOutputFindings は、受付の job の outputs が、受付の step の output をそれぞれ写すことを検査します。
func lockOutputFindings(job wfJob, add func(int, string, ...any)) {
	_, outputs := job.get("outputs")
	for name, step := range lockOutputs {
		want := "${{ steps." + lockStepID + ".outputs." + step + " }}"
		if _, v := lookup(outputs, name); v == nil || strings.TrimSpace(v.Value) != want {
			add(job.line, "job `%s` の outputs の `%s` を `%s` にしてください", lockJob, name, want)
		}
	}
}

// runsPlan は、job が admin の plan の入口（plan-admin-*）を走らせうるかを、plan の判定の検査と同じ入口の読み方（planRun）
// で返します。if: や continue-on-error: を持つ step も数える（条件つきでも走りうる plan は、受付を待つべきである）。
func runsPlan(j wfJob) bool {
	_, steps := j.get("steps")
	if steps == nil || steps.Kind != yaml.SequenceNode {
		return false
	}
	return slices.ContainsFunc(steps.Content, func(st *yaml.Node) bool {
		_, r := lookup(st, "run")
		if r == nil || r.Kind != yaml.ScalarNode {
			return false
		}
		m := planRun.FindStringSubmatch(strings.TrimSpace(r.Value))
		return m != nil && strings.HasPrefix(m[2], "plan-admin-")
	})
}
