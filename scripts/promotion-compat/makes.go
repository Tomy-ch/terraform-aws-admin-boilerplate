package main

import (
	"fmt"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/makedecl"
)

// baseCheckoutRef は、base の commit を checkout する step の ref の値。その後の step は、先頭のコードで走る。
const baseCheckoutRef = "${{ github.event.pull_request.base.sha }}"

// makeReasons は、env の deploy-gate の workflow で、base の commit を checkout する job のその後の step が呼ぶ make の
// 入口が、tipDir（先頭の Makefile と .makefiles）に宣言されているかを照らします。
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
	checked := 0
	for id, j := range f.Jobs {
		based := false
		for _, s := range j.Steps {
			if strings.HasPrefix(s.Uses, "actions/checkout@") && s.With["ref"] == baseCheckoutRef {
				based = true
				continue
			}
			if !based {
				continue
			}
			for _, t := range makeTargets(s.Run) {
				checked++
				if !declared[t] {
					reasons = append(reasons, fmt.Sprintf("merge の木の %s の job %s が、先頭の Makefile に無い make の入口 %s を、base の commit のコードで呼びます", file, id, t))
				}
			}
		}
	}
	if checked == 0 {
		reasons = append(reasons, fmt.Sprintf("merge の木の %s に、base の commit を checkout した後に make を呼ぶ step がありません", file))
	}
	return reasons
}

// makeTargets は、run の各行の `make` の後ろの、flag（`-` で始まる）と変数（`=` を含む）でない語を返します。
func makeTargets(run string) []string {
	var out []string
	for _, line := range strings.Split(run, "\n") {
		f := strings.Fields(line)
		for i := 0; i < len(f); i++ {
			if f[i] != "make" {
				continue
			}
			for _, w := range f[i+1:] {
				if w == "&&" || w == "||" || w == ";" || w == "|" {
					break
				}
				if strings.HasPrefix(w, "-") || strings.Contains(w, "=") {
					continue
				}
				out = append(out, w)
			}
			break
		}
	}
	return out
}
