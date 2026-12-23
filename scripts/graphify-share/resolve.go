package main

import (
	"slices"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// maxChain は、積んだ PR の base をたどる段の上限である。上限を超える連鎖は、循環を見落とした形と区別できない。
const maxChain = 32

var (
	errNotPublishing = xerrors.New("❌ 共有グラフを公開するブランチではありません")
	errUnresolved    = xerrors.New("❌ 作業のベースになる公開ブランチを特定できません。GRAPHIFY_BRANCH=<公開ブランチ> を指定してください")
)

// sources は、取得元の判定が読む作業ツリーと GitHub の状態である。
type sources struct {
	// current は、作業ツリーのブランチ名を返す。detached HEAD なら空文字列。
	current func() (string, error)
	// prBases は、head を head とする同じリポジトリの open な Pull Request の base を返す。
	prBases func(head string) ([]string, error)
	// upstream は、ローカルブランチ branch の origin の追跡先の短い名前を返す。追跡先が origin に無ければ空文字列。
	upstream func(branch string) (string, error)
}

// publishes は、name が共有グラフを公開するブランチ（release_base のデプロイブランチと、版の形の線）かを返します。
// 公開の workflow の起動条件（branch-set: release-base-lines）は線をグロブで受けるので、版の形でない線の ref は publish が書かずに落とす。
func publishes(decl branchdecl.Branches, name string) bool {
	if base, ok := decl.ReleaseBase(); ok && base.Branch == name {
		return true
	}

	_, _, ok := decl.ParseLine(name)

	return ok
}

// resolve は、共有グラフの取得元のブランチを返します。explicit が空でなければそれだけを使い、公開ブランチでなければ
// 自動の判定へ戻らずに落とす。空なら、作業ツリーのブランチ、同じリポジトリの open な Pull Request の base の連鎖、
// PR が無い段の origin の追跡先の順にたどる。一意に決まらなければ GRAPHIFY_BRANCH の指定を求める。
func resolve(decl branchdecl.Branches, explicit string, src sources) (string, error) {
	if explicit != "" {
		if !publishes(decl, explicit) {
			return "", xerrors.Wrapf(errNotPublishing, "GRAPHIFY_BRANCH=%q", explicit)
		}

		return explicit, nil
	}

	branch, err := src.current()
	if err != nil {
		return "", err
	}

	if branch == "" {
		return "", xerrors.Wrap(errUnresolved, "detached HEAD です")
	}

	var visited []string

	for range maxChain {
		if publishes(decl, branch) {
			return branch, nil
		}

		if slices.Contains(visited, branch) {
			return "", xerrors.Wrapf(errUnresolved, "PR の base が循環しています（%s）", branch)
		}

		visited = append(visited, branch)

		bases, err := src.prBases(branch)
		if err != nil {
			return "", err
		}

		switch len(bases) {
		case 0:
			return fromUpstream(decl, branch, src)
		case 1:
			branch = bases[0]
		default:
			return "", xerrors.Wrapf(errUnresolved, "%s を head とする open な PR が %d 件あります", branch, len(bases))
		}
	}

	if publishes(decl, branch) {
		return branch, nil
	}

	return "", xerrors.Wrapf(errUnresolved, "PR の base の連鎖が %d 段を超えました", maxChain)
}

// fromUpstream は、PR の無い branch の origin の追跡先が公開ブランチと完全に一致すれば、それを返します。
func fromUpstream(decl branchdecl.Branches, branch string, src sources) (string, error) {
	up, err := src.upstream(branch)
	if err != nil {
		return "", err
	}

	if up != "" && publishes(decl, up) {
		return up, nil
	}

	return "", xerrors.Wrapf(errUnresolved, "%s に open な PR が無く、origin の追跡先（%q）も公開ブランチではありません", branch, up)
}
