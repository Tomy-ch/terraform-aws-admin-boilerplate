package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/makedecl"
)

// baseCheckoutRef は、base の commit を checkout する step の ref の式（式の中の空白を除いた形）。その後の step は、
// 先頭のコードで走る。
const baseCheckoutRef = "${{github.event.pull_request.base.sha}}"

// assignWord は、コマンドの先頭に置く環境変数の代入。
var assignWord = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// makeReasons は、env の deploy-gate の workflow で、base の commit を checkout した job のその後の step が呼ぶ make の
// 入口が、tipDir（先頭の Makefile と .makefiles）に宣言されているかを照らします。checkout は step ごとに対象の木を
// 判定し直し、base の commit を指すか読めない ref、base の commit を checkout して make を呼ばない job は理由にする。
func makeReasons(tipDir, env string, wf *workflows) []string {
	file := "deploy-gate-" + env + ".yaml"
	f, err := wf.get(file)
	if err != nil {
		return []string{err.Error()}
	}
	stmts, err := makedecl.Read(tipDir)
	if err != nil {
		return []string{fmt.Sprintf("先頭の Makefile を読めません: %v", err)}
	}
	decls, err := makedecl.Decls(stmts)
	if err != nil {
		return []string{fmt.Sprintf("先頭の Makefile の宣言を読めません: %v", err)}
	}
	declared := map[string]bool{}
	for _, d := range decls {
		declared[d.Name] = true
	}
	var reasons []string
	jobs := 0
	for _, id := range slices.Sorted(maps.Keys(f.Jobs)) {
		r, sawBase := jobMakeReasons(file, id, f.Jobs[id], declared)
		reasons = append(reasons, r...)
		if sawBase {
			jobs++
		}
	}
	if jobs == 0 {
		reasons = append(reasons, fmt.Sprintf("merge の木の %s に、base の commit を checkout する job がありません", file))
	}
	return reasons
}

// jobMakeReasons は、workflow file の job id の step を順に読み、[makeReasons] の理由と、その job が base の commit を
// checkout したかを返します。
func jobMakeReasons(file, id string, job wfJob, declared map[string]bool) ([]string, bool) {
	j := jobScan{file: file, id: id, declared: declared}
	for i, s := range job.Steps {
		j.step(i, s)
	}
	if j.sawBase && j.calls == 0 {
		j.reasons = append(j.reasons, fmt.Sprintf("merge の木の %s の job %s は base の commit を checkout するのに、その後に make を呼ぶ step を読めません", file, id))
	}
	return j.reasons, j.sawBase
}

// jobScan は、1つの job の step を順に読む間の状態。based は直下の木が base の commit であること、sawBase はそれが一度でも
// 在ったこと、calls は base の commit のコードで呼んだ make の入口の数。
type jobScan struct {
	file, id string
	declared map[string]bool
	based    bool
	sawBase  bool
	calls    int
	reasons  []string
}

// step は、i 番目の step s を読み、状態と理由を更新します。
func (j *jobScan) step(i int, s wfStep) {
	if j.based && s.WorkingDirectory != "" && mentionsMake(s.Run) {
		j.reasons = append(j.reasons, fmt.Sprintf("merge の木の %s の job %s の step %d が working-directory で make を呼び、どの木のコードで走るかを読めません", j.file, j.id, i+1))
	}
	if strings.HasPrefix(s.Uses, "actions/checkout@") {
		j.checkout(s)
		return
	}
	if !j.based {
		return
	}
	j.makeCalls(i, s.Run)
}

// checkout は、checkout の step s が直下の木を base の commit にするかを判定し直します。
func (j *jobScan) checkout(s wfStep) {
	ref := strings.ReplaceAll(s.With["ref"], " ", "")
	if p := strings.TrimSuffix(strings.TrimPrefix(s.With["path"], "./"), "/"); p != "" && p != "." {
		// 直下の木は置き換わらない。base の commit を別の path に置く形は、どの step がそのコードで走るかを読めない。
		if strings.Contains(ref, "base") {
			j.reasons = append(j.reasons, fmt.Sprintf("merge の木の %s の job %s が base の commit を path %q に checkout し、どの step がそのコードで走るかを読めません", j.file, j.id, s.With["path"]))
		}
		return
	}
	j.based = ref == baseCheckoutRef
	if !j.based && strings.Contains(ref, "base") {
		j.reasons = append(j.reasons, fmt.Sprintf("merge の木の %s の job %s の checkout の ref %q を、base の commit かどうか読めません", j.file, j.id, s.With["ref"]))
	}
	j.sawBase = j.sawBase || j.based
}

// makeCalls は、base の commit のコードで走る i 番目の step の run が呼ぶ make の入口を数え、先頭の Makefile に無い入口と
// 読めない呼び出しを理由にします。
func (j *jobScan) makeCalls(i int, run string) {
	targets, ok := makeTargets(run)
	if !ok {
		j.reasons = append(j.reasons, fmt.Sprintf("merge の木の %s の job %s の step %d の make の呼び出しを読めません（引用か \\ を持つ）", j.file, j.id, i+1))
	}
	for _, t := range targets {
		j.calls++
		if !j.declared[t] {
			j.reasons = append(j.reasons, fmt.Sprintf("merge の木の %s の job %s が、先頭の Makefile に無い make の入口 %s を、base の commit のコードで呼びます", j.file, j.id, t))
		}
	}
}

// makeWord は、make を実行語に持ちうる語。
var makeWord = regexp.MustCompile(`(^|[^A-Za-z0-9_./-])make([^A-Za-z0-9_.-]|$)`)

// mentionsMake は、run が make を語として持つかを返します。
func mentionsMake(run string) bool { return makeWord.MatchString(run) }

// makeTargets は、run の各行を `;`・`&`・`|` で分け、先頭の環境変数の代入と `env` を除いた実行語が `make` のコマンドの、
// flag（`-` で始まる）と変数（`=` を含む）でない語を返します。make を語として持つ行が引用か `\` を持てば、語の境界を
// 読めないので ok を偽にする（読めない形を通さない）。
func makeTargets(run string) ([]string, bool) {
	var out []string
	ok := true
	for _, line := range strings.Split(run, "\n") {
		if mentionsMake(line) && strings.ContainsAny(line, `'"\`) {
			ok = false
			continue
		}
		for _, cmd := range strings.FieldsFunc(line, func(r rune) bool { return r == ';' || r == '&' || r == '|' }) {
			out = append(out, commandTargets(cmd)...)
		}
	}
	return out, ok
}

// commandTargets は、1つのコマンド cmd の、先頭の環境変数の代入と `env` を除いた実行語が `make` なら、flag と変数でない
// 語を返します。make でなければ空です。
func commandTargets(cmd string) []string {
	f := strings.Fields(cmd)
	i := 0
	for i < len(f) && (assignWord.MatchString(f[i]) || f[i] == "env") {
		i++
	}
	if i >= len(f) || f[i] != "make" {
		return nil
	}
	var out []string
	for _, w := range f[i+1:] {
		if strings.HasPrefix(w, "-") || strings.Contains(w, "=") {
			continue
		}
		out = append(out, w)
	}
	return out
}
