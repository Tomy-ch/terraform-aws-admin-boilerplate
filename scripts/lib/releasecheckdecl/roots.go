package releasecheckdecl

import (
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// ErrNoCalls は、env の下に usecase を呼ぶ module の呼び出しが1つも無いこと。走査が何も見なかったことを、
// 呼び出しの無い usecase の違反と区別する。
var ErrNoCalls = xerrors.New("env の下に usecase を呼ぶ module の呼び出しがありません")

// sourceLine は、module の source の行。usecase の呼び出しは相対パスで書く（ADR-0102 決定14）。
var sourceLine = regexp.MustCompile(`(?m)^\s*source\s*=\s*"([^"]+)"`)

// CallingRoots は、fsys（リポジトリ直下）の env の下の `.tf` を読み、usecase の名前ごとに、それを module の source に
// 名指す root のディレクトリ（`env/admin/identity` の形）を辞書順で返す。source は、その `.tf` のディレクトリからの
// 相対パスとして解き、`usecases/<名前>` にちょうど当たるものだけを数える。呼び出しが1つも無ければ ErrNoCalls。
func CallingRoots(fsys fs.FS) (map[string][]string, error) {
	found := map[string]map[string]bool{}

	err := fs.WalkDir(fsys, "env", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			if d.Name() == ".terraform" || d.Name() == "tests" {
				return fs.SkipDir
			}

			return nil
		}

		if path.Ext(p) != ".tf" {
			return nil
		}

		src, err := fs.ReadFile(fsys, p)
		if err != nil {
			return xerrors.Wrapf(err, "%s の読み取り", p)
		}

		dir := path.Dir(p)
		for _, m := range sourceLine.FindAllStringSubmatch(string(src), -1) {
			target := path.Clean(path.Join(dir, m[1]))
			name, ok := strings.CutPrefix(target, "usecases/")
			if !ok || name == "" || strings.Contains(name, "/") {
				continue
			}

			if found[name] == nil {
				found[name] = map[string]bool{}
			}

			found[name][dir] = true
		}

		return nil
	})
	if err != nil {
		return nil, xerrors.Wrapf(err, "env の走査")
	}

	if len(found) == 0 {
		return nil, ErrNoCalls
	}

	out := map[string][]string{}
	for name, dirs := range found {
		out[name] = slices.Sorted(maps.Keys(dirs))
	}

	return out, nil
}
