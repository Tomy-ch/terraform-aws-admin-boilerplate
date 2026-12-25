package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checkcallers"
	"scripts/lib/checksdecl"
	"scripts/lib/releasecheckdecl"
	"scripts/lib/removedtree"
	"scripts/lib/testenv"
)

// fixturePlan は、fixtureTree の木から作った plan を返します。
func fixturePlan(t *testing.T) (string, []string, plan) {
	t.Helper()
	root, list := fixtureTree(t)
	p, err := build(root, fixtureDomains, func(string) ([]string, error) { return list, nil })
	require.NoError(t, err)
	return root, list, p
}

// withExcluded は、d に、[removedtree.Excluded] の名前のうち無いものを、線の検証の検査として足した写しを返します。
func withExcluded(d checksdecl.Decl) checksdecl.Decl {
	yes := true
	out := checksdecl.Decl{Checks: slices.Clone(d.Checks)}
	names := make([]string, 0, len(removedtree.Excluded))
	for n := range removedtree.Excluded {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		if !slices.ContainsFunc(out.Checks, func(c checksdecl.Check) bool { return c.Name == n }) {
			out.Checks = append(out.Checks, checksdecl.Check{Name: n, Workflow: n + ".yaml", Paths: []string{}, Scope: checksdecl.ScopeTree, Required: &yes})
		}
	}
	return out
}

// withDerived は、d に除外の名前を足し、[removedtree.Check] の paths を root の木から導いたものにした写しを返します。
func withDerived(t *testing.T, root string, p plan, d checksdecl.Decl) checksdecl.Decl {
	t.Helper()
	out := withExcluded(d)
	paths, err := derivedPaths(root, p, out)
	require.NoError(t, err)
	return withTree(out, removedtree.Check, func([]string) []string { return paths })
}

func Test_leftoverTerms(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("領域の名前・消すパス・外す検査の名前を、重ねずに並べる", func(t *testing.T) {
			t.Parallel()
			ds := []domain{
				{name: "scan", paths: []string{"scan.yaml"}, checks: []string{"scan", "scan-tree"}},
				{name: "tool", paths: []string{"tool"}},
			}
			assert.Equal(t, []string{"scan", "scan.yaml", "scan-tree", "tool"}, leftoverTerms(ds))
		})
	})
}

func Test_afterContent(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("印を持つファイルは書き換えの後の中身を、ほかは今の中身を返す", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			got, err := afterContent(root, "README.md", p)
			require.NoError(t, err)
			assert.Equal(t, "a\nb\n", got)
			got, err = afterContent(root, "scan.properties", p)
			require.NoError(t, err)
			assert.Equal(t, "k=v\n", got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("読めないファイルは errRead にする", func(t *testing.T) {
			t.Parallel()
			_, err := afterContent(t.TempDir(), "missing.md", plan{writes: map[string]string{}})
			require.ErrorIs(t, err, errRead)
		})
	})
}

func Test_withoutCallerRegions(t *testing.T) {
	t.Parallel()

	src := "# x\njobs:\n  # check-callers:begin jobs\n  call-scan:\n  # check-callers:end\n  notify-failure:\n    needs:\n      # check-callers:begin needs\n      - call-scan\n      # check-callers:end\n"
	t.Run("check-callers の workflow は印の間だけを空にする", func(t *testing.T) {
		t.Parallel()
		got, err := withoutCallerRegions(".github/workflows/scheduled-verify.yaml", src)
		require.NoError(t, err)
		assert.Equal(t, "# x\njobs:\n  # check-callers:begin jobs\n  # check-callers:end\n  notify-failure:\n    needs:\n      # check-callers:begin needs\n      # check-callers:end\n", got)
	})
	t.Run("ほかのファイルはそのまま返す", func(t *testing.T) {
		t.Parallel()
		got, err := withoutCallerRegions(".github/workflows/other.yaml", src)
		require.NoError(t, err)
		assert.Equal(t, src, got)
	})
	t.Run("check-callers の workflow の印を読めなければ誤り", func(t *testing.T) {
		t.Parallel()
		_, err := withoutCallerRegions(".github/workflows/scheduled-verify.yaml", "jobs:\n")
		require.ErrorIs(t, err, errRead)
		require.ErrorIs(t, err, checkcallers.ErrMarkers)
	})
}

func Test_checkLeftovers(t *testing.T) {
	t.Parallel()

	// leftoverTree は、取り除いた後に「scan」が残るファイルと残らないファイルを持つ木。
	leftoverTree := func(t *testing.T, extra map[string]string) (string, []string, plan) {
		t.Helper()
		root, list, p := fixturePlan(t)
		writeTree(t, root, extra)
		for f := range extra {
			list = append(list, f)
		}
		return root, list, p
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("印で消える記述と消すパスの中の名前は残りに数えない", func(t *testing.T) {
			t.Parallel()
			root, list, p := fixturePlan(t)
			require.NoError(t, checkLeftovers(root, fixtureDomains, list, p))
		})

		t.Run("check-callers の印の間の名前は残りに数えない", func(t *testing.T) {
			t.Parallel()
			root, list, p := leftoverTree(t, map[string]string{".github/workflows/scheduled-verify.yaml": "jobs:\n" +
				"  # check-callers:begin jobs\n  call-scan:\n    uses: ./.github/workflows/scan.yaml\n  # check-callers:end\n" +
				"  notify-failure:\n    needs:\n      # check-callers:begin needs\n      - call-scan\n      # check-callers:end\n"})
			require.NoError(t, checkLeftovers(root, fixtureDomains, list, p))
		})

		t.Run("許しに当たるファイルの残りは通す", func(t *testing.T) {
			t.Parallel()
			root, list, p := leftoverTree(t, map[string]string{"notes/old.md": "SCAN の経緯\n"})
			ds := slices.Clone(fixtureDomains)
			ds[0].leftovers = []leftover{{"notes/**", "経緯の記録"}}
			require.NoError(t, checkLeftovers(root, ds, list, p))
		})

		t.Run("正本への許しは、その訳の残りにも当てる", func(t *testing.T) {
			t.Parallel()
			root, list, p := leftoverTree(t, map[string]string{"notes/old.md": "SCAN の経緯\n", "notes/old.ja.md": "SCAN の経緯\n"})
			ds := slices.Clone(fixtureDomains)
			ds[0].leftovers = []leftover{{"notes/old.md", "経緯の記録"}}
			require.NoError(t, checkLeftovers(root, ds, list, p))
		})

		t.Run("正本への許しは、訳にだけ残る名前に当たっても使ったものとする", func(t *testing.T) {
			t.Parallel()
			root, list, p := leftoverTree(t, map[string]string{"notes/old.md": "経緯\n", "notes/old.ja.md": "SCAN の経緯\n"})
			ds := slices.Clone(fixtureDomains)
			ds[0].leftovers = []leftover{{"notes/old.md", "経緯の記録"}}
			require.NoError(t, checkLeftovers(root, ds, list, p))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("取り除いた後に名前が大文字小文字を問わず残れば落とす", func(t *testing.T) {
			t.Parallel()
			root, list, p := leftoverTree(t, map[string]string{"docs/a.md": "See Scan.Properties\n"})
			err := checkLeftovers(root, fixtureDomains, list, p)
			require.ErrorIs(t, err, errLeftover)
			assert.Contains(t, err.Error(), "docs/a.md（scan・scan.properties）")
		})

		t.Run("訳にだけ残る名前も落とす", func(t *testing.T) {
			t.Parallel()
			root, list, p := leftoverTree(t, map[string]string{"docs/a.md": "x\n", "docs/a.ja.md": "scan を見る\n"})
			err := checkLeftovers(root, fixtureDomains, list, p)
			require.ErrorIs(t, err, errLeftover)
			assert.Contains(t, err.Error(), "docs/a.ja.md（scan）")
			assert.NotContains(t, err.Error(), "docs/a.md（")
		})

		t.Run("check-callers の workflow でも、印の外の名前は落とす", func(t *testing.T) {
			t.Parallel()
			root, list, p := leftoverTree(t, map[string]string{".github/workflows/scheduled-verify.yaml": "# scan を呼ぶ\njobs:\n" +
				"  # check-callers:begin jobs\n  call-scan:\n    uses: ./.github/workflows/scan.yaml\n  # check-callers:end\n" +
				"  notify-failure:\n    needs:\n      # check-callers:begin needs\n      - call-scan\n      # check-callers:end\n"})
			err := checkLeftovers(root, fixtureDomains, list, p)
			require.ErrorIs(t, err, errLeftover)
			assert.Contains(t, err.Error(), ".github/workflows/scheduled-verify.yaml（scan）")
		})

		t.Run("check-callers の workflow の印を読めなければ落とす", func(t *testing.T) {
			t.Parallel()
			root, list, p := leftoverTree(t, map[string]string{".github/workflows/scheduled-verify.yaml": "jobs:\n  # check-callers:begin jobs\n"})
			err := checkLeftovers(root, fixtureDomains, list, p)
			require.ErrorIs(t, err, errRead)
			require.ErrorIs(t, err, checkcallers.ErrMarkers)
		})

		t.Run("check-callers の workflow でない同じ名前のファイルは印の間も照らす", func(t *testing.T) {
			t.Parallel()
			root, list, p := leftoverTree(t, map[string]string{"docs/scheduled-verify.yaml": "jobs:\n" +
				"  # check-callers:begin jobs\n  call-scan:\n    uses: ./.github/workflows/scan.yaml\n  # check-callers:end\n" +
				"  notify-failure:\n    needs:\n      # check-callers:begin needs\n      - call-scan\n      # check-callers:end\n"})
			err := checkLeftovers(root, fixtureDomains, list, p)
			require.ErrorIs(t, err, errLeftover)
			assert.Contains(t, err.Error(), "docs/scheduled-verify.yaml（scan・.github/workflows/scan.yaml）")
		})

		t.Run("照らすファイルが0件なら落とす", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			err := checkLeftovers(root, fixtureDomains, []string{"scan.properties", "tool/main.go"}, p)
			require.ErrorIs(t, err, errNoLeftoverTargets)
		})

		t.Run("取り除いたものの名前が0件なら落とす", func(t *testing.T) {
			t.Parallel()
			root, list, p := fixturePlan(t)
			require.ErrorIs(t, checkLeftovers(root, nil, list, p), errNoLeftoverTargets)
		})

		t.Run("どの残りにも当たらない許しは落とす", func(t *testing.T) {
			t.Parallel()
			root, list, p := fixturePlan(t)
			ds := slices.Clone(fixtureDomains)
			ds[1].leftovers = []leftover{{"gone/**", "消えた残り"}}
			err := checkLeftovers(root, ds, list, p)
			require.ErrorIs(t, err, errStaleLeftover)
			assert.Contains(t, err.Error(), "gone/**")
		})

		t.Run("読めないファイルは errRead にする", func(t *testing.T) {
			t.Parallel()
			root, list, p := fixturePlan(t)
			err := checkLeftovers(root, fixtureDomains, append(list, "missing.md"), p)
			require.ErrorIs(t, err, errRead)
		})
	})
}

func Test_derivedPaths(t *testing.T) {
	t.Parallel()

	yes := true
	lint := func(paths ...string) checksdecl.Check {
		return checksdecl.Check{Name: "lint", Workflow: "lint.yaml", Paths: paths, Scope: checksdecl.ScopeTree, Required: &yes}
	}
	fixed := func() []string {
		return slices.Concat([]string{
			".github/egress.toml", ".github/workflows/scan.yaml", "README.md", "scan.properties", "tool/**",
			".github/workflows/" + removedtree.Workflow, checksdecl.File, pinFile, releasecheckdecl.File,
		}, treeExtras)
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("呼ぶ検査が無ければ、自身の workflow・消すパス（ディレクトリは配下）・印を持つファイル・追加の path と宣言を字の順に重ねずに返す", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			got, err := derivedPaths(root, p, withExcluded(treeFixture()))
			require.NoError(t, err)
			want := fixed()
			slices.Sort(want)
			assert.Equal(t, slices.Compact(want), got)
		})

		t.Run("取り除いた後の木の線の検証の検査が select を持てば、呼ぶ検査を問わず空を返す", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			d := withExcluded(treeFixture())
			for i := range d.Checks {
				if d.Checks[i].Name == removedtree.Check {
					d.Checks[i].Select = checksdecl.SelectRemoval
				}
			}
			d.Checks = append(d.Checks, lint("a/**"))
			got, err := derivedPaths(root, p, d)
			require.NoError(t, err)
			assert.Equal(t, []string{}, got)
		})

		t.Run("先の無いリンクの消すパスは、リンクの名前そのままで返す", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			require.NoError(t, os.Symlink(filepath.Join(root, "nowhere"), filepath.Join(root, "dangling")))
			p.deletes = append(p.deletes, "dangling")
			got, err := derivedPaths(root, p, withExcluded(treeFixture()))
			require.NoError(t, err)
			assert.Contains(t, got, "dangling")
			assert.NotContains(t, got, "dangling/**")
		})

		t.Run("呼ぶ検査がすべて paths を持てば、その paths も足す", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			d := withExcluded(treeFixture())
			d.Checks = append(d.Checks, lint("lint/**", "README.md"))
			got, err := derivedPaths(root, p, d)
			require.NoError(t, err)
			want := append(fixed(), "lint/**")
			slices.Sort(want)
			assert.Equal(t, slices.Compact(want), got)
		})

		t.Run("呼ぶ検査のどれかが常に走るなら空を返す", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			d := withExcluded(treeFixture())
			d.Checks = append(d.Checks, lint("lint/**"), checksdecl.Check{Name: "always", Workflow: "always.yaml", Paths: []string{}, Scope: checksdecl.ScopeTree, Required: &yes})
			got, err := derivedPaths(root, p, d)
			require.NoError(t, err)
			assert.NotNil(t, got)
			assert.Empty(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("消すパスが無ければ errMissingPath にする", func(t *testing.T) {
			t.Parallel()
			_, err := derivedPaths(t.TempDir(), plan{deletes: []string{"gone"}}, withExcluded(treeFixture()))
			require.ErrorIs(t, err, errMissingPath)
		})

		t.Run("除外の名前が線の検証の検査に無ければ ErrStaleExclusion にする", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			_, err := derivedPaths(root, p, treeFixture())
			require.ErrorIs(t, err, removedtree.ErrStaleExclusion)
		})
	})
}

func Test_checkDerivedPaths(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言の paths が導いたものと同じなら通す", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			writeChecks(t, root, withDerived(t, root, p, treeFixture()))
			require.NoError(t, checkDerivedPaths(root, p))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("足りない path と余分な path を挙げて落とす", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			d := withDerived(t, root, p, treeFixture())
			d = withTree(d, removedtree.Check, func(ps []string) []string {
				return append(slices.DeleteFunc(ps, func(x string) bool { return x == "README.md" }), "zz/**")
			})
			writeChecks(t, root, d)
			err := checkDerivedPaths(root, p)
			require.ErrorIs(t, err, errDerivedPaths)
			assert.Contains(t, err.Error(), "足りない: README.md / 余分: zz/**")
		})

		t.Run("宣言の paths が重なっていれば落とす", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			d := withTree(withDerived(t, root, p, treeFixture()), removedtree.Check, func(ps []string) []string { return append(ps, ps[0]) })
			writeChecks(t, root, d)
			require.ErrorIs(t, checkDerivedPaths(root, p), errDerivedPaths)
		})

		t.Run("消すパスが無ければ errMissingPath にする", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			writeChecks(t, root, withDerived(t, root, p, treeFixture()))
			p.deletes = append(p.deletes, "gone")
			require.ErrorIs(t, checkDerivedPaths(root, p), errMissingPath)
		})

		t.Run("呼ぶ検査のどれかが常に走るのに宣言の paths が空でなければ落とす", func(t *testing.T) {
			t.Parallel()
			yes := true
			root, _, p := fixturePlan(t)
			d := withExcluded(treeFixture())
			d.Checks = append(d.Checks, checksdecl.Check{Name: "always", Workflow: "always.yaml", Paths: []string{}, Scope: checksdecl.ScopeTree, Required: &yes})
			writeChecks(t, root, withTree(d, removedtree.Check, func([]string) []string { return []string{"README.md"} }))
			err := checkDerivedPaths(root, p)
			require.ErrorIs(t, err, errDerivedPaths)
			assert.Contains(t, err.Error(), "余分: README.md")
		})

		t.Run("同じ集合でも字の順でなければ落とす", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			d := withTree(withDerived(t, root, p, treeFixture()), removedtree.Check, func(ps []string) []string {
				slices.Reverse(ps)
				return ps
			})
			writeChecks(t, root, d)
			err := checkDerivedPaths(root, p)
			require.ErrorIs(t, err, errDerivedPaths)
			assert.Contains(t, err.Error(), "字の順")
		})

		t.Run("検査が宣言に無ければ errMissingCheck にする", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			writeChecks(t, root, treeFixture())
			require.ErrorIs(t, checkDerivedPaths(root, p), errMissingCheck)
		})

		t.Run("宣言を読めなければ errRead にする", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			require.ErrorIs(t, checkDerivedPaths(root, p), errRead)
		})
	})
}

func Test_orNone(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("空なら「なし」、ほかは中黒で繋ぐ", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "なし", orNone(nil))
			assert.Equal(t, "a・b", orNone([]string{"a", "b"}))
		})
	})
}

func Test_readChecksDecl(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言を読む", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeChecks(t, root, treeFixture())
			got, err := readChecksDecl(root)
			require.NoError(t, err)
			assert.Len(t, got.Checks, len(treeFixture().Checks))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ファイルが無ければ errRead にする", func(t *testing.T) {
			t.Parallel()
			_, err := readChecksDecl(t.TempDir())
			require.ErrorIs(t, err, errRead)
		})

		t.Run("解釈できなければ errRead にする", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{checksdecl.File: "{"})
			_, err := readChecksDecl(root)
			require.ErrorIs(t, err, errRead)
		})
	})
}

func Test_writeDerivedPaths(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("導いた paths を書き、checkDerivedPaths が通るようになる", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			d := withTree(withDerived(t, root, p, treeFixture()), removedtree.Check, func([]string) []string { return []string{} })
			writeChecks(t, root, d)
			require.ErrorIs(t, checkDerivedPaths(root, p), errDerivedPaths)
			require.NoError(t, writeDerivedPaths(root, p))
			require.NoError(t, checkDerivedPaths(root, p))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("検査が宣言に無ければ何も書かずに errMissingCheck にする", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			writeChecks(t, root, treeFixture())
			before, err := os.ReadFile(filepath.Join(root, checksdecl.File))
			require.NoError(t, err)
			require.ErrorIs(t, writeDerivedPaths(root, p), errMissingCheck)
			after, err := os.ReadFile(filepath.Join(root, checksdecl.File))
			require.NoError(t, err)
			assert.Equal(t, before, after)
		})

		t.Run("消すパスが無ければ宣言を書き換えずに errMissingPath にする", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			writeChecks(t, root, withDerived(t, root, p, treeFixture()))
			before, err := os.ReadFile(filepath.Join(root, checksdecl.File))
			require.NoError(t, err)
			p.deletes = append(p.deletes, "gone")
			require.ErrorIs(t, writeDerivedPaths(root, p), errMissingPath)
			after, err := os.ReadFile(filepath.Join(root, checksdecl.File))
			require.NoError(t, err)
			assert.Equal(t, before, after)
		})

		t.Run("宣言の置き場に書けなければ宣言を書き換えずに落ちる", func(t *testing.T) {
			t.Parallel()
			testenv.RequireNonRoot(t, "root は書き込みの拒否を受けない")
			root, _, p := fixturePlan(t)
			d := withTree(withDerived(t, root, p, treeFixture()), removedtree.Check, func([]string) []string { return []string{} })
			writeChecks(t, root, d)
			dir := filepath.Dir(filepath.Join(root, checksdecl.File))
			before, err := os.ReadFile(filepath.Join(root, checksdecl.File))
			require.NoError(t, err)
			require.NoError(t, os.Chmod(dir, 0o500))
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
			err = writeDerivedPaths(root, p)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "書き換えに失敗しました")
			after, err := os.ReadFile(filepath.Join(root, checksdecl.File))
			require.NoError(t, err)
			assert.Equal(t, before, after)
		})

		t.Run("宣言を読めなければ errRead にする", func(t *testing.T) {
			t.Parallel()
			root, _, p := fixturePlan(t)
			require.ErrorIs(t, writeDerivedPaths(root, p), errRead)
		})
	})
}

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ JSON の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

func Test_replacePaths(t *testing.T) {
	t.Parallel()

	const decl = `{
  "checks": [
    {
      "name": "a",
      "workflow": "a.yaml",
      "paths": ["x"],
      "scope": "tree"
    },
    {
      "name": "b",
      "workflow": "b.yaml",
      "paths": [],
      "scope": "tree"
    }
  ]
}
`

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("名指した検査の paths だけを1行1つの配列に替え、ほかの字面を残す", func(t *testing.T) {
			t.Parallel()
			got, err := replacePaths([]byte(decl), "b", []string{"p/**", "q.md"})
			require.NoError(t, err)
			want := `{
  "checks": [
    {
      "name": "a",
      "workflow": "a.yaml",
      "paths": ["x"],
      "scope": "tree"
    },
    {
      "name": "b",
      "workflow": "b.yaml",
      "paths": [
        "p/**",
        "q.md"
      ],
      "scope": "tree"
    }
  ]
}
`
			assert.Equal(t, want, string(got))
		})

		t.Run("paths より前の欄が同じ字面の値を持っても paths だけを替える", func(t *testing.T) {
			t.Parallel()
			raw := `{"checks": [{"name": "b", "bases": [], "paths": [], "scope": "tree"}]}`
			got, err := replacePaths([]byte(raw), "b", []string{"p"})
			require.NoError(t, err)
			assert.Equal(t, `{"checks": [{"name": "b", "bases": [], "paths": [
        "p"
      ], "scope": "tree"}]}`, string(got))
		})

		t.Run("空の paths は [] にする", func(t *testing.T) {
			t.Parallel()
			got, err := replacePaths([]byte(decl), "a", nil)
			require.NoError(t, err)
			var d checksdecl.Decl
			require.NoError(t, json.Unmarshal(got, &d))
			assert.Empty(t, d.Checks[0].Paths)
			assert.Contains(t, string(got), `"paths": [],`)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("検査が無ければ errMissingCheck にする", func(t *testing.T) {
			t.Parallel()
			_, err := replacePaths([]byte(decl), "c", nil)
			require.ErrorIs(t, err, errMissingCheck)
		})

		t.Run("検査が paths を持たなければ ErrDecl にする", func(t *testing.T) {
			t.Parallel()
			_, err := replacePaths([]byte(`{"checks": [{"name": "a"}]}`), "a", nil)
			require.ErrorIs(t, err, checksdecl.ErrDecl)
		})

		t.Run("checks が無ければ ErrDecl にする", func(t *testing.T) {
			t.Parallel()
			_, err := replacePaths([]byte(`{"other": []}`), "a", nil)
			require.ErrorIs(t, err, checksdecl.ErrDecl)
		})

		t.Run("checks の項が object でなければ ErrDecl にする", func(t *testing.T) {
			t.Parallel()
			_, err := replacePaths([]byte(`{"checks": [1]}`), "a", nil)
			require.ErrorIs(t, err, checksdecl.ErrDecl)
		})

		t.Run("object でなければ誤りにする", func(t *testing.T) {
			t.Parallel()
			_, err := replacePaths([]byte(`[]`), "a", nil)
			require.Error(t, err)
		})
	})
}

// editorconfig-checker-enable

func Test_termHits(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("大文字小文字を問わずに含む名前を、名前の順で返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []string{"scan", "tool"}, termHits("Tool と SCAN", []string{"scan", "tool", "gone"}))
			assert.Empty(t, termHits("無関係", []string{"scan"}))
		})

		t.Run("ハイフンとアンダースコアの違いを同じに扱う", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []string{"scan-tool", "a_b"}, termHits("resource.aws_scan_tool と A-B", []string{"scan-tool", "a_b"}))
		})
	})
}

func Test_checkElems(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("同じ字面の項も、それぞれの位置で返す", func(t *testing.T) {
			t.Parallel()
			raw := []byte(`{"x": {"name": "a"}, "checks": [{"name": "a"}, {"name": "a"}]}`)
			got, err := checkElems(raw)
			require.NoError(t, err)
			require.Len(t, got, 2)
			for _, e := range got {
				assert.Equal(t, string(e.raw), string(raw[e.at:e.at+len(e.raw)]))
			}
			assert.Greater(t, got[0].at, len(`{"x": {"name": "a"}, "checks": [`)-1)
			assert.Greater(t, got[1].at, got[0].at)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("checks が配列でなければ ErrDecl にする", func(t *testing.T) {
			t.Parallel()
			_, err := checkElems([]byte(`{"checks": {}}`))
			require.ErrorIs(t, err, checksdecl.ErrDecl)
		})
	})
}

func Test_formatPaths(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("1行1つで宣言の字下げに書き、空なら [] にする", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "[\n        \"a\",\n        \"b/**\"\n      ]", formatPaths([]string{"a", "b/**"}))
			assert.Equal(t, "[]", formatPaths(nil))
		})
	})
}

func Test_pathsAt(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("キーの後の値の位置と字面を返し、同じ字面の前の値を取り違えない", func(t *testing.T) {
			t.Parallel()
			obj := json.RawMessage(`{"a": [], "paths": []}`)
			off, v, err := pathsAt(obj)
			require.NoError(t, err)
			assert.Equal(t, "[]", string(v))
			assert.Equal(t, len(`{"a": [], "paths": `), off)
		})

		t.Run("キーが無ければ値は nil", func(t *testing.T) {
			t.Parallel()
			_, v, err := pathsAt(json.RawMessage(`{"a": 1}`))
			require.NoError(t, err)
			assert.Nil(t, v)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, c := range []struct{ name, src string }{
			{"object でなければ ErrDecl にする", `[1]`},
			{"値が崩れていれば ErrDecl にする", `{"a": }`},
			{"paths が2つあれば ErrDecl にする", `{"paths": [], "paths": ["a"]}`},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				_, _, err := pathsAt(json.RawMessage(c.src))
				require.ErrorIs(t, err, checksdecl.ErrDecl)
			})
		}
	})
}

func Test_staleAllows(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("使われなかった許しのパスだけを返す", func(t *testing.T) {
			t.Parallel()
			allows := []leftover{{"a/**", "x"}, {"b.md", "y"}}
			assert.Equal(t, []string{"b.md"}, staleAllows(allows, []bool{true, false}))
			assert.Empty(t, staleAllows(allows, []bool{true, true}))
		})
	})
}

func Test_normalizeTerm(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("小文字にし、アンダースコアをハイフンに揃える", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "aws-securityhub-standards", normalizeTerm("AWS_SecurityHub-Standards"))
		})
	})
}

func Test_canonicalDoc(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"訳は正本のパスに読み替える", "docs/adr/0101-x.ja.md", "docs/adr/0101-x.md"},
		{"正本はそのまま返す", "docs/adr/0101-x.md", "docs/adr/0101-x.md"},
		{"Markdown でないファイルはそのまま返す", "scripts/x.go", "scripts/x.go"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, canonicalDoc(tt.in))
		})
	}
}
