package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/makedecl"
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
	ids := make([]string, 0, len(f.Jobs))
	for id := range f.Jobs {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		based, sawBase, calls := false, false, 0
		for i, s := range f.Jobs[id].Steps {
			if based && s.WorkingDirectory != "" && mentionsMake(s.Run) {
				reasons = append(reasons, fmt.Sprintf("merge の木の %s の job %s の step %d が working-directory で make を呼び、どの木のコードで走るかを読めません", file, id, i+1))
			}
			if strings.HasPrefix(s.Uses, "actions/checkout@") {
				ref := strings.ReplaceAll(s.With["ref"], " ", "")
				if p := strings.TrimSuffix(strings.TrimPrefix(s.With["path"], "./"), "/"); p != "" && p != "." {
					// 直下の木は置き換わらない。base の commit を別の path に置く形は、どの step がそのコードで走るかを読めない。
					if strings.Contains(ref, "base") {
						reasons = append(reasons, fmt.Sprintf("merge の木の %s の job %s が base の commit を path %q に checkout し、どの step がそのコードで走るかを読めません", file, id, s.With["path"]))
					}
					continue
				}
				based = ref == baseCheckoutRef
				if !based && strings.Contains(ref, "base") {
					reasons = append(reasons, fmt.Sprintf("merge の木の %s の job %s の checkout の ref %q を、base の commit かどうか読めません", file, id, s.With["ref"]))
				}
				sawBase = sawBase || based
				continue
			}
			if !based {
				continue
			}
			targets, ok := makeTargets(s.Run)
			if !ok {
				reasons = append(reasons, fmt.Sprintf("merge の木の %s の job %s の step %d の make の呼び出しを読めません（引用か \\ を持つ）", file, id, i+1))
			}
			for _, t := range targets {
				calls++
				if !declared[t] {
					reasons = append(reasons, fmt.Sprintf("merge の木の %s の job %s が、先頭の Makefile に無い make の入口 %s を、base の commit のコードで呼びます", file, id, t))
				}
			}
		}
		if sawBase {
			jobs++
			if calls == 0 {
				reasons = append(reasons, fmt.Sprintf("merge の木の %s の job %s は base の commit を checkout するのに、その後に make を呼ぶ step を読めません", file, id))
			}
		}
	}
	if jobs == 0 {
		reasons = append(reasons, fmt.Sprintf("merge の木の %s に、base の commit を checkout する job がありません", file))
	}
	return reasons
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
			f := strings.Fields(cmd)
			i := 0
			for i < len(f) && (assignWord.MatchString(f[i]) || f[i] == "env") {
				i++
			}
			if i >= len(f) || f[i] != "make" {
				continue
			}
			for _, w := range f[i+1:] {
				if strings.HasPrefix(w, "-") || strings.Contains(w, "=") {
					continue
				}
				out = append(out, w)
			}
		}
	}
	return out, ok
}
