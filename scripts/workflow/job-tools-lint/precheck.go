package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"scripts/lib/xerrors"
)

var errPrecheck = xerrors.New("make -n で安全に展開できない形が make の定義にあります")

// make -n の展開は、recipe の行を実行しないことと、-n でも実行される行が $(MAKE) を直接含む行だけであることに依る。次の形は
// その前提を崩すので、展開の前に落とす。
var (
	// + の接頭辞の行は、-n でも実行される。
	plusRecipe = regexp.MustCompile(`^\t[@-]*\+`)
	// .ONESHELL は、recipe を1つの shell で走らせ、記録の単位を変える。.SHELLFLAGS は記録の役の引数の形を変える。
	specialTarget = regexp.MustCompile(`^\s*(?:\.ONESHELL|\.SHELLFLAGS|\.POSIX)\b`)
	// make の file 関数は、SHELL を経ずにファイルを書く。
	fileFunc = regexp.MustCompile(`\$[({]file\s`)
	// 変数の値に入れた $(MAKE) は、recipe の行の字面に $(MAKE) が出ないので、-n が実行するかが行ごとに読めない。
	makeInVar = regexp.MustCompile(`^(?:override\s+|export\s+)?[A-Za-z_][A-Za-z0-9_]*\s*(?::=|::=|\?=|\+=|=).*\$[({]MAKE[)}]`)
	// include するファイルを作る rule は、-n でも make が作り直して読み直す。
	makefileRule = regexp.MustCompile(`^(?:Makefile|\S+\.mk)\s*::?(?:[^=]|$)`)
)

// precheckMake は、repo の Makefile と .makefiles の下の .mk を読み、make -n で安全に展開できない形を位置つきで落とします。
func precheckMake(repo string) error {
	files := []string{filepath.Join(repo, "Makefile")}
	err := filepath.WalkDir(filepath.Join(repo, ".makefiles"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && strings.HasSuffix(p, ".mk") {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return xerrors.Wrapf(errPrecheck, "%v", err)
	}
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Clean(f))
		if err != nil {
			return xerrors.Wrapf(errPrecheck, "%v", err)
		}
		rel, _ := filepath.Rel(repo, f)
		for i, l := range strings.Split(string(raw), "\n") {
			if err := precheckLine(rel, i+1, l); err != nil {
				return err
			}
		}
	}
	return nil
}

// precheckLine は、ファイル rel の line 行目の l が make -n で安全に展開できない形なら、位置つきの誤りを返します。recipe
// でない行は、# から後ろのコメントを外して見る。
func precheckLine(rel string, line int, l string) error {
	code := l
	if !strings.HasPrefix(l, "\t") {
		if j := strings.Index(l, "#"); j >= 0 {
			code = l[:j]
		}
	}
	switch {
	case plusRecipe.MatchString(code):
		return xerrors.Wrapf(errPrecheck, "%s:%d: + の接頭辞の行は -n でも実行されます", rel, line)
	case specialTarget.MatchString(code):
		return xerrors.Wrapf(errPrecheck, "%s:%d: %s は記録の単位か引数の形を変えます", rel, line, strings.TrimSpace(code))
	case fileFunc.MatchString(code):
		return xerrors.Wrapf(errPrecheck, "%s:%d: file 関数は SHELL を経ずに書きます", rel, line)
	case makeInVar.MatchString(code):
		return xerrors.Wrapf(errPrecheck, "%s:%d: 変数の値に $(MAKE) を入れると、-n が実行する行が字面で読めません", rel, line)
	case makefileRule.MatchString(code):
		return xerrors.Wrapf(errPrecheck, "%s:%d: make の定義を作る rule は、-n でも作り直して読み直されます", rel, line)
	}
	return nil
}
