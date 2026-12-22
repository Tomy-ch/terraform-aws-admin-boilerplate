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
			if based && s.WorkingDirectory != "" && len(makeTargets(s.Run)) > 0 {
				reasons = append(reasons, fmt.Sprintf("merge の木の %s の job %s の step %d が working-directory で make を呼び、どの木のコードで走るかを読めません", file, id, i+1))
			}
			if strings.HasPrefix(s.Uses, "actions/checkout@") {
				if s.With["path"] != "" {
					// 作業ディレクトリの直下の木は置き換わらない。
					continue
				}
				ref := strings.ReplaceAll(s.With["ref"], " ", "")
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
			for _, t := range makeTargets(s.Run) {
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

// makeTargets は、run の各行を、引用の外のコマンドの区切り（`;`・`&`・`|`）で分け、先頭の環境変数の代入と `env` を除いた
// 実行語が `make` のコマンドの、flag（`-` で始まる）と変数（`=` を含む）でない語を返します。
func makeTargets(run string) []string {
	var out []string
	for _, line := range strings.Split(run, "\n") {
		for _, cmd := range splitCommands(line) {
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
	return out
}

// splitCommands は、1行を引用（” と ""）の外の `;`・`&`・`|` で分けます。
func splitCommands(line string) []string {
	var out []string
	var cur strings.Builder
	var quote rune
	for _, r := range line {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
			cur.WriteRune(r)
		case r == '\'' || r == '"':
			quote = r
			cur.WriteRune(r)
		case r == ';' || r == '&' || r == '|':
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	return append(out, cur.String())
}
