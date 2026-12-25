package main

import (
	"slices"
	"strings"

	"scripts/lib/checksdecl"
	"scripts/lib/makedb"
)

// sonarExcludedDir は、SonarCloud の走査が読まない直下のディレクトリ（sonar-project.properties の除外）。直下の Markdown
// も読まない。
const sonarExcludedDir = "docs"

func init() { derivers["sonarcloud"] = sonarPaths }

// sonarPaths は、SonarCloud の検査の paths を、追跡しているファイル tracked の直下のディレクトリ（docs を除き、配下の全部）と
// 直下のファイル（Markdown を除く）を字の順に並べたものにします。走査は docs と直下の Markdown を除く木の全体を読むので、
// それだけの変更で検査を省ける。直下に名前が増えると導いたものと違って落ち、書き直しを促す。
func sonarPaths(_ string, _ checksdecl.Check, _ makedb.DB, tracked []string) ([]string, []string, error) {
	var out []string
	for _, f := range tracked {
		top, _, nested := strings.Cut(f, "/")
		switch {
		case nested && top != sonarExcludedDir:
			out = append(out, top+"/**")
		case !nested && !strings.HasSuffix(f, ".md"):
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil, nil
}
