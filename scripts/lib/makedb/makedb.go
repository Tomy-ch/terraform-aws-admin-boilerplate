// Package makedb は、`make -p` が出すデータベースを読み、make の入口から辿れる規則と変数を定義したファイルを返す。
// 検査の paths の .makefiles の部分を、検査の workflow が起動する make の入口から導くために使う。
package makedb

import (
	"regexp"
	"slices"
	"strings"

	"scripts/lib/xerrors"
)

var (
	// ErrUnknownTarget は、辿る入口か、規則が $(MAKE) で起動する入口が、データベースに無いことを表す。
	ErrUnknownTarget = xerrors.New("make の入口がデータベースにありません")
	// ErrEmpty は、データベースに規則が1つも無いことを表す。読み取りが壊れても、何も辿らずに空を返さない。
	ErrEmpty = xerrors.New("make のデータベースに規則がありません")

	recipeFrom = regexp.MustCompile("^#  (?:recipe|commands) to execute \\(from [`']([^']+)', line [0-9]+\\):$")
	varFrom    = regexp.MustCompile("^# makefile \\(from [`']([^']+)', line [0-9]+\\)$")
	varLine    = regexp.MustCompile(`^(?:override )?([A-Za-z_][A-Za-z0-9_.-]*) *(?::::|::|:|\+|\?|!)?= ?(.*)$`)
	varDefine  = regexp.MustCompile(`^(?:override )?define ([A-Za-z_][A-Za-z0-9_.-]*)`)
	varRef     = regexp.MustCompile(`\$[({](?:call )?([A-Za-z_][A-Za-z0-9_.-]*)`)
	makeCall   = regexp.MustCompile(`\$\(MAKE\)((?: +[^ ]+)*)`)
)

// Rule は、データベースの規則1つ。File は recipe を定義したファイルで、recipe が無ければ空。
type Rule struct {
	Deps   []string
	File   string
	Recipe []string
}

// Var は、makefile が定義した変数1つ。
type Var struct {
	File  string
	Value string
}

// DB は、読んだデータベース。
type DB struct {
	Rules map[string]Rule
	Vars  map[string]Var
}

// Parse は、`make -p` が出すデータベースを読む。
func Parse(out string) (DB, error) {
	db := DB{Rules: map[string]Rule{}, Vars: map[string]Var{}}
	lines := strings.Split(out, "\n")
	inFiles := false
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		switch {
		case l == "# Files":
			inFiles = true
		case strings.HasPrefix(l, "# ") && strings.HasSuffix(l, "Search Paths"):
			inFiles = false
		case varFrom.MatchString(l) && i+1 < len(lines):
			i = readVar(db, lines, i)
		case inFiles && isRuleLine(l):
			i = readRule(db, lines, i)
		}
	}
	if len(db.Rules) == 0 {
		return DB{}, ErrEmpty
	}
	return db, nil
}

func isRuleLine(l string) bool {
	return l != "" && !strings.HasPrefix(l, "#") && !strings.HasPrefix(l, "\t") && strings.Contains(l, ":") && !strings.Contains(l, "=")
}

// readVar は、行 i の起点の注記に続く変数の定義を読み、最後に読んだ行の位置を返す。
func readVar(db DB, lines []string, i int) int {
	file := varFrom.FindStringSubmatch(lines[i])[1]
	next := lines[i+1]
	if m := varDefine.FindStringSubmatch(next); m != nil {
		var body []string
		j := i + 2
		for ; j < len(lines) && lines[j] != "endef"; j++ {
			body = append(body, lines[j])
		}
		db.Vars[m[1]] = Var{File: file, Value: strings.Join(body, "\n")}
		return j
	}
	if m := varLine.FindStringSubmatch(next); m != nil {
		db.Vars[m[1]] = Var{File: file, Value: m[2]}
	}
	return i + 1
}

// readRule は、行 i の規則と、それに続く注記と recipe を読み、最後に読んだ行の位置を返す。
func readRule(db DB, lines []string, i int) int {
	name, deps, _ := strings.Cut(lines[i], ":")
	deps = strings.TrimPrefix(deps, ":")
	r := Rule{Deps: strings.Fields(strings.ReplaceAll(deps, "|", " "))}
	j := i + 1
	for ; j < len(lines) && lines[j] != ""; j++ {
		if m := recipeFrom.FindStringSubmatch(lines[j]); m != nil {
			r.File = m[1]
			continue
		}
		if strings.HasPrefix(lines[j], "\t") {
			r.Recipe = append(r.Recipe, strings.TrimPrefix(lines[j], "\t"))
		}
	}
	db.Rules[strings.TrimSpace(name)] = r
	return j
}

// Reach は、辿った結果。Files は辿った規則の recipe と変数を定義したファイルを字の順に重ねずに並べたもの、Texts は辿った
// recipe と変数の値。
type Reach struct {
	Files []string
	Texts []string
}

// Reach は、入口 targets から、前提と recipe の $(MAKE) の入口と extra が返す入口を辿り、辿った規則の recipe と、それらが
// 参照する変数（変数の値が参照する変数も）を返す。extra は、recipe が道具に起動させる
// 入口（make の外で決まるもの）を返す。辿る入口がデータベースに無ければ ErrUnknownTarget —— 黙って飛ばすと、その入口の
// ファイルが落ちる。
func (db DB) Reach(targets []string, extra func(target string, recipe []string) ([]string, error)) (Reach, error) {
	seen := map[string]bool{}
	seenVar := map[string]bool{}
	files := map[string]bool{}
	queue := slices.Clone(targets)
	var vars, texts []string
	for len(queue) > 0 {
		t := queue[0]
		queue = queue[1:]
		if seen[t] {
			continue
		}
		seen[t] = true
		r, ok := db.Rules[t]
		if !ok {
			return Reach{}, xerrors.Wrap(ErrUnknownTarget, t)
		}
		if r.File != "" {
			files[r.File] = true
		}
		queue = append(queue, r.Deps...)
		queue = append(queue, makeTargets(r.Recipe)...)
		more, err := extra(t, r.Recipe)
		if err != nil {
			return Reach{}, err
		}
		queue = append(queue, more...)
		recipe := strings.Join(r.Recipe, "\n")
		texts = append(texts, recipe)
		vars = append(vars, refs(recipe)...)
	}
	for len(vars) > 0 {
		v := vars[0]
		vars = vars[1:]
		if seenVar[v] {
			continue
		}
		seenVar[v] = true
		if d, ok := db.Vars[v]; ok {
			files[d.File] = true
			texts = append(texts, d.Value)
			vars = append(vars, refs(d.Value)...)
		}
	}
	out := make([]string, 0, len(files))
	for f := range files {
		out = append(out, f)
	}
	slices.Sort(out)
	return Reach{Files: out, Texts: texts}, nil
}

// refs は、s が参照する変数の名前（$(NAME)・${NAME}・$(call NAME,...)）を返す。make の関数の名前も混じるが、変数として
// 定義されていなければ辿らない。
func refs(s string) []string {
	ms := varRef.FindAllStringSubmatch(s, -1)
	out := make([]string, 0, len(ms))
	for _, m := range ms {
		out = append(out, m[1])
	}
	return out
}

// makeTargets は、recipe の $(MAKE) の起動の、option と変数の代入を除いた入口を返す。シェルの区切り（;・&・| ほか）で止める。
func makeTargets(recipe []string) []string {
	var out []string
	for _, l := range recipe {
		for _, m := range makeCall.FindAllStringSubmatch(l, -1) {
			for _, w := range strings.Fields(m[1]) {
				if strings.ContainsAny(w, ";&|><()") {
					break
				}
				if strings.HasPrefix(w, "-") || strings.ContainsAny(w, "=$\"'") {
					continue
				}
				out = append(out, w)
			}
		}
	}
	return out
}
