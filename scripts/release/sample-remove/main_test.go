package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
	"scripts/lib/markers"
	"scripts/lib/releasecheckdecl"
	"scripts/lib/removaltouch"
	"scripts/lib/removedtree"
	"scripts/lib/testenv"
	"scripts/lib/xerrors"
)

const fixtureLock = `# header
"actions/checkout@v7.0.1" = "aaaa"
"acme/scan@v1" = "bbbb"
"acme/shared@v2" = "cccc"
`

// fixtureDomains は、テスト用の manifest。scan は自分の workflow でだけ使う pin を、
// shared は残る workflow も参照する pin を持つ。
var fixtureDomains = []domain{
	{name: "scan", paths: []string{".github/workflows/scan.yaml", "scan.properties"}, actions: []string{"acme/scan", "acme/shared"}},
	{name: "tool", paths: []string{"tool"}},
}

var errListFixture = xerrors.New("一覧を得られません")

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for p, c := range files {
		full := filepath.Join(root, p)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte(c), 0o644))
	}
}

func fixtureTree(t *testing.T) (string, []string) {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		pinFile:                       fixtureLock,
		".github/workflows/scan.yaml": "steps:\n  - uses: acme/scan@bbbb # v1\n  - uses: acme/shared@cccc # v2\n",
		".github/workflows/keep.yaml": "steps:\n  - uses: acme/shared@cccc # v2\n  - uses: actions/checkout@aaaa # v7.0.1\n",
		"scan.properties":             "k=v\n",
		"tool/main.go":                "// sample:bogus は消える側なので走査しない\n",
		"README.md":                   "a\n<!-- sample:begin -->\nscan の説明\n<!-- sample:end -->\nb\n",
		".github/egress.toml":         "[x]\n# sample:begin\n[job.\"scan.yaml:scan\"]\n# sample:end\n",
	}
	writeTree(t, root, files)
	list := make([]string, 0, len(files))
	for p := range files {
		list = append(list, p)
	}
	sort.Strings(list)
	return root, list
}

func Test_gitLsFiles(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("追跡されているファイルだけを返す", func(t *testing.T) {
			t.Parallel()
			_, err := exec.LookPath("git")
			require.NoError(t, err, "git が要ります")
			root := t.TempDir()
			writeTree(t, root, map[string]string{"a.txt": "a", "dir/b.txt": "b", "untracked.txt": "u"})
			for _, args := range [][]string{{"init", "-q"}, {"add", "a.txt", "dir/b.txt"}} {
				require.NoError(t, exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...).Run())
			}
			got, err := gitLsFiles(root)
			require.NoError(t, err)
			assert.Equal(t, []string{"a.txt", "dir/b.txt"}, got)
		})

		t.Run("index に残っていても作業ツリーで消したファイルは返さない", func(t *testing.T) {
			t.Parallel()
			_, err := exec.LookPath("git")
			require.NoError(t, err, "git が要ります")
			root := t.TempDir()
			writeTree(t, root, map[string]string{"a.txt": "a", "gone.txt": "g"})
			require.NoError(t, os.Symlink("nowhere", filepath.Join(root, "link")))
			for _, args := range [][]string{{"init", "-q"}, {"add", "a.txt", "gone.txt", "link"}} {
				require.NoError(t, exec.CommandContext(t.Context(), "git", append([]string{"-C", root}, args...)...).Run())
			}
			require.NoError(t, os.Remove(filepath.Join(root, "gone.txt")))
			got, err := gitLsFiles(root)
			require.NoError(t, err)
			assert.Equal(t, []string{"a.txt", "link"}, got, "先の無いリンクは、作業ツリーに在るので返す")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("リポジトリでなければエラーにする", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			_, err := gitLsFiles(root)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "git ls-files")
		})
	})
}

func Test_run(t *testing.T) {
	t.Parallel()
	noList := func(string) ([]string, error) { return nil, nil }

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("check は件数を書き、何も書き換えない", func(t *testing.T) {
			t.Parallel()
			root, list, p := fixturePlan(t)
			writeChecks(t, root, withDerived(t, root, p, treeFixture()))
			deriveAndWrite(t, root, fixtureDomains, p)
			var w bytes.Buffer
			require.NoError(t, run([]string{"check"}, root, fixtureDomains, func(string) ([]string, error) { return list, nil }, &w))
			assert.Equal(t, "✅ sample-remove check: 印 4 個（2 ファイル）、manifest のパス 3 件、pin の action 2 件を確認しました\n", w.String())
			assert.FileExists(t, filepath.Join(root, "scan.properties"))
		})

		t.Run("paths-apply は導いた paths を宣言へ書く", func(t *testing.T) {
			t.Parallel()
			root, list, p := fixturePlan(t)
			writeChecks(t, root, withTree(withDerived(t, root, p, treeFixture()), removedtree.Check, func([]string) []string { return []string{} }))
			var w bytes.Buffer
			require.NoError(t, run([]string{"paths-apply"}, root, fixtureDomains, func(string) ([]string, error) { return list, nil }, &w))
			assert.Equal(t, "✅ sample-remove paths-apply: "+checksdecl.File+" の "+removedtree.Check+" の paths と、"+removaltouch.File+" を書きました\n", w.String())
			require.NoError(t, checkDerivedPaths(root, p))
			require.NoError(t, checkScope(root, fixtureDomains, p))
		})

		t.Run("apply --dry-run は計画を書き、何も書き換えない", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			var w bytes.Buffer
			require.NoError(t, run([]string{"apply", "--dry-run"}, root, fixtureDomains, func(string) ([]string, error) { return list, nil }, &w))
			assert.Contains(t, w.String(), "消すパス（3 件）:")
			assert.True(t, strings.HasSuffix(w.String(), "（--dry-run のため何も書き換えていません）\n"))
			b, err := os.ReadFile(filepath.Join(root, "README.md"))
			require.NoError(t, err)
			assert.Contains(t, string(b), "sample:begin")
			assert.FileExists(t, filepath.Join(root, "scan.properties"))
		})

		t.Run("apply は計画を書いてから反映する", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			var w bytes.Buffer
			require.NoError(t, run([]string{"apply"}, root, fixtureDomains, func(string) ([]string, error) { return list, nil }, &w))
			assert.Contains(t, w.String(), "外す pin（1 件）:")
			assert.NoFileExists(t, filepath.Join(root, "scan.properties"))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, args := range [][]string{nil, {"bogus"}, {"check", "x"}, {"paths-apply", "x"}, {"apply", "--force"}, {"apply", "--dry-run", "x"}} {
			t.Run("引数 "+strings.Join(args, " ")+" は使い方のエラーにする", func(t *testing.T) {
				t.Parallel()
				err := run(args, t.TempDir(), fixtureDomains, noList, &bytes.Buffer{})
				require.ErrorIs(t, err, errUsage)
			})
		}

		t.Run("check は取り除いた後の木の検査の paths が欠けていれば落とす", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeChecks(t, root, withTree(treeFixture(), treeCheck, without("scripts/release/sample-remove/**")))
			err := run([]string{"check"}, root, fixtureDomains, func(string) ([]string, error) { return list, nil }, &bytes.Buffer{})
			require.ErrorIs(t, err, errTreePaths)
		})

		t.Run("check は取り除いた後に名前が残れば落とす", func(t *testing.T) {
			t.Parallel()
			root, list, p := fixturePlan(t)
			writeChecks(t, root, withDerived(t, root, p, treeFixture()))
			writeTree(t, root, map[string]string{"docs/a.md": "scan.properties を読む\n"})
			err := run([]string{"check"}, root, fixtureDomains, func(string) ([]string, error) { return append(list, "docs/a.md"), nil }, &bytes.Buffer{})
			require.ErrorIs(t, err, errLeftover)
		})

		t.Run("check は取り除いた後の木の線の検証の検査の paths が導いたものと違えば落とす", func(t *testing.T) {
			t.Parallel()
			root, list, p := fixturePlan(t)
			writeChecks(t, root, withTree(withDerived(t, root, p, treeFixture()), removedtree.Check, without("README.md")))
			err := run([]string{"check"}, root, fixtureDomains, func(string) ([]string, error) { return list, nil }, &bytes.Buffer{})
			require.ErrorIs(t, err, errDerivedPaths)
		})

		t.Run("check は取り除きの範囲の宣言が導いたものと違えば落とす", func(t *testing.T) {
			t.Parallel()
			root, list, p := fixturePlan(t)
			writeChecks(t, root, withDerived(t, root, p, treeFixture()))
			deriveAndWrite(t, root, fixtureDomains, p)
			writeTree(t, root, map[string]string{removaltouch.File: "{\"namespaces\": [\"x\"], \"terms\": [\"y\"], \"paths\": [\"z\"]}\n"})
			err := run([]string{"check"}, root, fixtureDomains, func(string) ([]string, error) { return list, nil }, &bytes.Buffer{})
			require.ErrorIs(t, err, errScopeDrift)
		})

		t.Run("paths-apply は範囲の宣言を導けなければ、検査の宣言も範囲の宣言も書かない", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeChecks(t, root, withTree(treeFixture(), removedtree.Check, func([]string) []string { return []string{} }))
			writeTree(t, root, map[string]string{"scripts/tool/main.go": "package main\n\nimport _ \"scripts/lib/none\"\n"})
			list = append(list, "scripts/tool/main.go")
			ds := append(slices.Clone(fixtureDomains), domain{name: "tool", class: classRemover, paths: []string{"scripts/tool"}})
			before, err := os.ReadFile(filepath.Join(root, checksdecl.File))
			require.NoError(t, err)
			err = run([]string{"paths-apply"}, root, ds, func(string) ([]string, error) { return list, nil }, &bytes.Buffer{})
			require.ErrorIs(t, err, errImports)
			after, err := os.ReadFile(filepath.Join(root, checksdecl.File))
			require.NoError(t, err)
			assert.Equal(t, string(before), string(after))
			assert.NoFileExists(t, filepath.Join(root, removaltouch.File))
		})

		t.Run("paths-apply は宣言に検査が無ければ宣言を書き換えずに errMissingCheck を返す", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeChecks(t, root, treeFixture())
			before, err := os.ReadFile(filepath.Join(root, checksdecl.File))
			require.NoError(t, err)
			err = run([]string{"paths-apply"}, root, fixtureDomains, func(string) ([]string, error) { return list, nil }, &bytes.Buffer{})
			require.ErrorIs(t, err, errMissingCheck)
			after, err := os.ReadFile(filepath.Join(root, checksdecl.File))
			require.NoError(t, err)
			assert.Equal(t, before, after)
		})

		t.Run("check は2回目のファイルの一覧を取れなければ落とす", func(t *testing.T) {
			t.Parallel()
			root, list, p := fixturePlan(t)
			writeChecks(t, root, withDerived(t, root, p, treeFixture()))
			calls := 0
			listOnce := func(string) ([]string, error) {
				calls++
				if calls > 1 {
					return nil, errListFixture
				}
				return list, nil
			}
			require.ErrorIs(t, run([]string{"check"}, root, fixtureDomains, listOnce, &bytes.Buffer{}), errListFixture)
		})

		t.Run("paths-apply は manifest のパスが無ければ何も書かずに落ちる", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"README.md": "<!-- sample:line -->\n"})
			err := run([]string{"paths-apply"}, root, fixtureDomains, func(string) ([]string, error) { return []string{"README.md"}, nil }, &bytes.Buffer{})
			require.ErrorIs(t, err, errMissingPath)
		})

		t.Run("apply は manifest のパスが無ければ何も書かずに落ちる", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"README.md": "<!-- sample:line -->\n"})
			err := run([]string{"apply"}, root, fixtureDomains, func(string) ([]string, error) { return []string{"README.md"}, nil }, &bytes.Buffer{})
			require.ErrorIs(t, err, errMissingPath)
			b, err := os.ReadFile(filepath.Join(root, "README.md"))
			require.NoError(t, err)
			assert.Equal(t, "<!-- sample:line -->\n", string(b))
		})
	})
}

func Test_countActions(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("domain をまたいで pin の action を数える", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, 2, countActions(fixtureDomains))
		})
	})
}

func Test_build(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("消すパス・印・外す pin を決め、何も書き換えない", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			p, err := build(root, fixtureDomains, func(string) ([]string, error) { return list, nil })
			require.NoError(t, err)
			assert.Equal(t, []string{".github/workflows/scan.yaml", "scan.properties", "tool"}, p.deletes)
			assert.Equal(t, 4, p.markerCount)
			assert.ElementsMatch(t, []string{"README.md", ".github/egress.toml"}, p.markedFiles)
			assert.Equal(t, "a\nb\n", p.writes["README.md"])
			assert.Equal(t, []string{"acme/scan@v1"}, p.droppedPins)
			b, err := os.ReadFile(filepath.Join(root, "README.md"))
			require.NoError(t, err)
			assert.Contains(t, string(b), "sample:begin")
		})

		t.Run("消す文書の隣に訳が在れば、訳も消す", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeTree(t, root, map[string]string{"guide.md": "x\n", "guide.ja.md": "x\n"})
			ds := slices.Clone(fixtureDomains)
			ds[1].paths = []string{"tool", "guide.md"}
			p, err := build(root, ds, func(string) ([]string, error) { return list, nil })
			require.NoError(t, err)
			assert.Equal(t, []string{".github/workflows/scan.yaml", "scan.properties", "tool", "guide.md", "guide.ja.md"}, p.deletes)
		})

		// guide.ja.md は解釈できない印を持つ。訳を消すパスへ加える前に走査すると build が落ちる。
		t.Run("消す文書の訳の中の印は解釈しない", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeTree(t, root, map[string]string{"guide.md": "x\n", "guide.ja.md": "<!-- sample\x3abegin -->\nx\n"})
			ds := slices.Clone(fixtureDomains)
			ds[1].paths = []string{"tool", "guide.md"}
			p, err := build(root, ds, func(string) ([]string, error) { return append(slices.Clone(list), "guide.md", "guide.ja.md"), nil })
			require.NoError(t, err)
			assert.Contains(t, p.deletes, "guide.ja.md")
			assert.NotContains(t, p.markedFiles, "guide.ja.md")
		})

		// tool/main.go は解釈できない印を持つ。消すパスの中まで走査すると build が落ちる。
		t.Run("消すパスの中の印は解釈しない", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			p, err := build(root, fixtureDomains, func(string) ([]string, error) { return list, nil })
			require.NoError(t, err)
			assert.NotContains(t, p.markedFiles, "tool/main.go")
		})

		t.Run("manifest の検査を gate の検査の宣言から外す計画を加える", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeTree(t, root, map[string]string{checksdecl.File: fixtureChecks, releasecheckdecl.File: fixtureReleaseChecks})
			ds := append(append([]domain{}, fixtureDomains...), domain{name: "scan-check", checks: []string{"scan-check"}})
			p, err := build(root, ds, func(string) ([]string, error) { return list, nil })
			require.NoError(t, err)
			assert.Equal(t, []string{"scan-check"}, p.droppedChecks)
			assert.Contains(t, p.writes, checksdecl.File)
			assert.NotContains(t, p.writes[checksdecl.File], "scan-check")
			assert.Equal(t, []string{"scan-check"}, p.droppedReleaseChecks)
			assert.NotContains(t, p.writes[releasecheckdecl.File], "scan-check")
		})

		t.Run("manifest の JSON のキーを外す計画を加える", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeTree(t, root, map[string]string{"d.json": declFixture})
			ds := append(append([]domain{}, fixtureDomains...), domain{name: "decl", jsonKeys: []jsonKey{{file: "d.json", object: []string{"decl", "types"}, key: "b"}}})
			p, err := build(root, ds, func(string) ([]string, error) { return list, nil })
			require.NoError(t, err)
			assert.Equal(t, declWithoutB, p.writes["d.json"])
			assert.Equal(t, []string{"d.json: decl > types > b"}, p.droppedJSONKeys)
		})

		t.Run("manifest の JSON のキーが無ければ、書かずに errMissingJSONKey にする", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeTree(t, root, map[string]string{"d.json": declFixture})
			ds := append(append([]domain{}, fixtureDomains...), domain{name: "decl", jsonKeys: []jsonKey{{file: "d.json", object: []string{"decl", "types"}, key: "z"}}})
			_, err := build(root, ds, func(string) ([]string, error) { return list, nil })
			require.ErrorIs(t, err, errMissingJSONKey)
		})

		t.Run("usecase ごとの必須の検査の宣言を読めなければ、書かずに誤りにする", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeTree(t, root, map[string]string{checksdecl.File: fixtureChecks})
			ds := append(append([]domain{}, fixtureDomains...), domain{name: "scan-check", checks: []string{"scan-check"}})
			_, err := build(root, ds, func(string) ([]string, error) { return list, nil })
			require.ErrorIs(t, err, errRead)
		})

		t.Run("消すパスが0件でも印があれば通す", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"a.md": "<!-- sample:line -->\n", pinFile: fixtureLock})
			p, err := build(root, []domain{{name: "x"}}, func(string) ([]string, error) { return []string{"a.md"}, nil })
			require.NoError(t, err)
			assert.Equal(t, 1, p.markerCount)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("manifest のパスが無ければエラーにする", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			require.NoError(t, os.Remove(filepath.Join(root, "scan.properties")))
			_, err := build(root, fixtureDomains, func(string) ([]string, error) { return list, nil })
			require.ErrorIs(t, err, errMissingPath)
			assert.Contains(t, err.Error(), "scan.properties")
		})

		t.Run("追跡ファイルが0件ならエラーにする", func(t *testing.T) {
			t.Parallel()
			root, _ := fixtureTree(t)
			_, err := build(root, fixtureDomains, func(string) ([]string, error) { return nil, nil })
			require.ErrorIs(t, err, errNoFiles)
		})

		t.Run("ファイルの一覧を取れなければエラーを返す", func(t *testing.T) {
			t.Parallel()
			root, _ := fixtureTree(t)
			sentinel := xerrors.New("ls")
			_, err := build(root, fixtureDomains, func(string) ([]string, error) { return nil, sentinel })
			require.ErrorIs(t, err, sentinel)
		})

		// manifest のパスだけで通すと、印の解釈が壊れて何も拾わなくなっても緑になる。
		t.Run("消すパスがあっても印が0件ならエラーにする", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"a.md": "a\n", "gone.txt": "x", pinFile: fixtureLock})
			_, err := build(root, []domain{{name: "x", paths: []string{"gone.txt"}}}, func(string) ([]string, error) { return []string{"a.md", "gone.txt"}, nil })
			require.ErrorIs(t, err, errNoTargets)
		})

		t.Run("印も消すパスも無ければエラーにする", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"a.md": "a\n", pinFile: fixtureLock})
			_, err := build(root, nil, func(string) ([]string, error) { return []string{"a.md"}, nil })
			require.ErrorIs(t, err, errNoTargets)
		})

		t.Run("解釈できない印があればファイル名を添えてエラーにする", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeTree(t, root, map[string]string{"README.md": "<!-- sample:begin -->\n"})
			_, err := build(root, fixtureDomains, func(string) ([]string, error) { return list, nil })
			require.ErrorIs(t, err, errBadMarker)
			require.ErrorIs(t, err, markers.ErrUnbalanced)
			assert.Contains(t, err.Error(), "README.md")
		})

		t.Run("綴りを誤った印はエラーにする", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeTree(t, root, map[string]string{"README.md": "<!-- sample:lin -->\n"})
			_, err := build(root, fixtureDomains, func(string) ([]string, error) { return list, nil })
			require.ErrorIs(t, err, markers.ErrUnknownMarker)
		})

		t.Run("pin の不備を build のエラーとして返す", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			ds := append([]domain{{name: "x", actions: []string{"acme/none"}}}, fixtureDomains...)
			_, err := build(root, ds, func(string) ([]string, error) { return list, nil })
			require.ErrorIs(t, err, errMissingPin)
		})

		t.Run("追跡ファイルを読めなければエラーにする", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			_, err := build(root, fixtureDomains, func(string) ([]string, error) { return append(list, "gone.md"), nil })
			require.ErrorIs(t, err, errRead)
			assert.Contains(t, err.Error(), "gone.md")
		})
	})
}

func Test_prunePins(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("残る workflow が参照しない pin だけを外す", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml"}}
			require.NoError(t, prunePins(root, fixtureDomains, list, &p))
			assert.Equal(t, []string{"acme/scan@v1"}, p.droppedPins)
			assert.Equal(t, "# header\n\"actions/checkout@v7.0.1\" = \"aaaa\"\n\"acme/shared@v2\" = \"cccc\"\n", p.writes[pinFile])
		})

		t.Run("同じ action の pin が複数あれば、すべて外す", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeTree(t, root, map[string]string{pinFile: fixtureLock + "\"acme/scan@v2.0.0\" = \"dddd\"\n\"acme/scanner@v1\" = \"eeee\"\n"})
			p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml"}}
			require.NoError(t, prunePins(root, fixtureDomains, list, &p))
			assert.Equal(t, []string{"acme/scan@v1", "acme/scan@v2.0.0"}, p.droppedPins)
			assert.Equal(t, "# header\n\"actions/checkout@v7.0.1\" = \"aaaa\"\n\"acme/shared@v2\" = \"cccc\"\n\"acme/scanner@v1\" = \"eeee\"\n", p.writes[pinFile])
		})

		t.Run("参照が残る action は、版が複数あっても pin を外さない", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			writeTree(t, root, map[string]string{pinFile: fixtureLock + "\"acme/shared@v3\" = \"ffff\"\n"})
			ds := []domain{{name: "shared", actions: []string{"acme/shared"}}}
			p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml"}}
			require.NoError(t, prunePins(root, ds, list, &p))
			assert.Empty(t, p.droppedPins)
			assert.NotContains(t, p.writes, pinFile)
		})

		t.Run("domain をまたいで外した pin を順に積み、lockfile から両方消す", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			ds := []domain{{name: "a", actions: []string{"acme/scan"}}, {name: "b", actions: []string{"actions/checkout"}}}
			p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml", ".github/workflows/keep.yaml"}}
			require.NoError(t, prunePins(root, ds, list, &p))
			assert.Equal(t, []string{"acme/scan@v1", "actions/checkout@v7.0.1"}, p.droppedPins)
			assert.Equal(t, "# header\n\"acme/shared@v2\" = \"cccc\"\n", p.writes[pinFile])
		})

		t.Run("lockfile の書き換えが既にあれば、それを土台に pin を外す", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			p := plan{
				writes:  map[string]string{pinFile: strings.Replace(fixtureLock, "# header", "# 書き換え済み", 1)},
				deletes: []string{".github/workflows/scan.yaml"},
			}
			require.NoError(t, prunePins(root, fixtureDomains, list, &p))
			assert.Equal(t, "# 書き換え済み\n\"actions/checkout@v7.0.1\" = \"aaaa\"\n\"acme/shared@v2\" = \"cccc\"\n", p.writes[pinFile])
		})

		t.Run("外す pin が無ければ lockfile を書き換えない", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			p := plan{writes: map[string]string{}}
			require.NoError(t, prunePins(root, fixtureDomains, list, &p))
			assert.Empty(t, p.droppedPins)
			assert.NotContains(t, p.writes, pinFile)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("manifest の action の pin が lockfile に無ければ、何も外さずにエラーにする", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			ds := []domain{{name: "x", actions: []string{"acme/none"}}}
			p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml"}}
			err := prunePins(root, ds, list, &p)
			require.ErrorIs(t, err, errMissingPin)
			assert.Contains(t, err.Error(), "acme/none")
			assert.Empty(t, p.droppedPins)
			assert.NotContains(t, p.writes, pinFile)
		})

		t.Run("名前が前方一致するだけの pin は、manifest の action の pin として数えない", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			ds := []domain{{name: "x", actions: []string{"acme/sca"}}}
			p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml"}}
			err := prunePins(root, ds, list, &p)
			require.ErrorIs(t, err, errMissingPin)
			assert.Empty(t, p.droppedPins)
			assert.NotContains(t, p.writes, pinFile)
		})

		t.Run("manifest の action に版が付いていれば、lockfile を書き換えずにエラーにする", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			ds := []domain{{name: "x", actions: []string{"acme/scan@v1"}}}
			p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml"}}
			err := prunePins(root, ds, list, &p)
			require.ErrorIs(t, err, errVersionedAction)
			assert.Contains(t, err.Error(), "acme/scan@v1")
			assert.Empty(t, p.droppedPins)
			assert.NotContains(t, p.writes, pinFile)
		})

		t.Run("前の action を外したあとで後ろの action が不備なら、lockfile を書き換えずにエラーにする", func(t *testing.T) {
			t.Parallel()
			for _, c := range []struct {
				name  string
				later string
				want  error
			}{
				{"後ろの action の pin が無い", "acme/none", errMissingPin},
				{"後ろの action に版が付いている", "acme/shared@v2", errVersionedAction},
			} {
				t.Run(c.name, func(t *testing.T) {
					t.Parallel()
					root, list := fixtureTree(t)
					ds := []domain{{name: "a", actions: []string{"acme/scan"}}, {name: "b", actions: []string{c.later}}}
					p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml"}}
					err := prunePins(root, ds, list, &p)
					require.ErrorIs(t, err, c.want)
					require.Equal(t, []string{"acme/scan@v1"}, p.droppedPins, "前の action の pin を外した状態で失敗していること")
					assert.NotContains(t, p.writes, pinFile)
				})
			}
		})

		t.Run("lockfile を読めなければエラーにする", func(t *testing.T) {
			t.Parallel()
			err := prunePins(t.TempDir(), fixtureDomains, nil, &plan{writes: map[string]string{}})
			require.ErrorIs(t, err, errRead)
		})
	})
}

func Test_pinReferenced(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("残る workflow の uses: が参照していれば true を返す", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml"}}
			got, err := pinReferenced(root, "acme/shared", list, &p)
			require.NoError(t, err)
			assert.True(t, got)
		})

		t.Run("消す workflow だけが参照していれば false を返す", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml"}}
			got, err := pinReferenced(root, "acme/scan", list, &p)
			require.NoError(t, err)
			assert.False(t, got)
		})

		// 印で uses: の行だけを取り除いた workflow は、書き換え後の内容で見なければならない。
		t.Run("書き換え後の内容で参照を判定する", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			p := plan{writes: map[string]string{".github/workflows/keep.yaml": "steps: []\n"}, deletes: []string{".github/workflows/scan.yaml"}}
			got, err := pinReferenced(root, "acme/shared", list, &p)
			require.NoError(t, err)
			assert.False(t, got)
		})

		t.Run("action の下の path を指す参照も数える", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{".github/workflows/w.yaml": "    - uses: acme/scan/sub@bbbb\n"})
			got, err := pinReferenced(root, "acme/scan", []string{".github/workflows/w.yaml"}, &plan{writes: map[string]string{}})
			require.NoError(t, err)
			assert.True(t, got)
		})

		t.Run("composite action の参照も数える", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{".github/actions/x/action.yaml": "    - uses: \"acme/scan@bbbb\"\n"})
			got, err := pinReferenced(root, "acme/scan", []string{".github/actions/x/action.yaml"}, &plan{writes: map[string]string{}})
			require.NoError(t, err)
			assert.True(t, got)
		})

		t.Run("workflow 以外の言及は参照として数えない", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"README.md": "uses: acme/scan@v1\n"})
			got, err := pinReferenced(root, "acme/scan", []string{"README.md"}, &plan{writes: map[string]string{}})
			require.NoError(t, err)
			assert.False(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("workflow を読めなければエラーにする", func(t *testing.T) {
			t.Parallel()
			_, err := pinReferenced(t.TempDir(), "acme/scan", []string{".github/workflows/gone.yaml"}, &plan{writes: map[string]string{}})
			require.ErrorIs(t, err, errRead)
		})
	})
}

func Test_under(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name string
			path string
			want bool
		}{
			{name: "同じパスは当たる", path: "tool", want: true},
			{name: "配下のパスは当たる", path: "tool/main.go", want: true},
			{name: "名前が前方一致するだけのパスは当たらない", path: "toolbox/main.go", want: false},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tt.want, under(tt.path, []string{"tool"}))
			})
		}
	})
}

func Test_report(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("消すパス・印のファイル・外す pin を件数とともに書く", func(t *testing.T) {
			t.Parallel()
			var w bytes.Buffer
			report(&w, plan{deletes: []string{"a"}, markedFiles: []string{"z.md", "b.md"}, markerCount: 3, droppedPins: []string{"acme/scan@v1"}, droppedChecks: []string{"scan-check"}, droppedReleaseChecks: []string{"scan-check"}, droppedJSONKeys: []string{"d.json: a > k"}})
			assert.Equal(t, "消すパス（1 件）:\n  - a\n印を取り除くファイル（2 件、印 3 個）:\n  - b.md\n  - z.md\n外す pin（1 件）:\n  - acme/scan@v1\ngate の検査から外すもの（1 件）:\n  - scan-check\nusecase ごとの必須の検査から外すもの（1 件）:\n  - scan-check\nJSON の宣言から外すキー（1 件）:\n  - d.json: a > k\n", w.String())
		})

		t.Run("空の plan でも各見出しを0件で書く", func(t *testing.T) {
			t.Parallel()
			var w bytes.Buffer
			report(&w, plan{})
			assert.Equal(t, "消すパス（0 件）:\n印を取り除くファイル（0 件、印 0 個）:\n外す pin（0 件）:\ngate の検査から外すもの（0 件）:\nusecase ごとの必須の検査から外すもの（0 件）:\nJSON の宣言から外すキー（0 件）:\n", w.String())
		})
	})
}

func Test_apply(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("書き換えてからパスを消す", func(t *testing.T) {
			t.Parallel()
			root, list := fixtureTree(t)
			p, err := build(root, fixtureDomains, func(string) ([]string, error) { return list, nil })
			require.NoError(t, err)
			require.NoError(t, apply(root, p))
			b, err := os.ReadFile(filepath.Join(root, "README.md"))
			require.NoError(t, err)
			assert.Equal(t, "a\nb\n", string(b))
			for _, gone := range []string{"tool", "scan.properties", ".github/workflows/scan.yaml"} {
				assert.NoFileExists(t, filepath.Join(root, gone))
			}
			lock, err := os.ReadFile(filepath.Join(root, pinFile))
			require.NoError(t, err)
			assert.NotContains(t, string(lock), "acme/scan@v1")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("root を開けなければ何も書き換えない（書き込みは通る root でも）", func(t *testing.T) {
			t.Parallel()
			testenv.RequireNonRoot(t, "読めないが辿れて書けるディレクトリを作る")
			root, list := fixtureTree(t)
			p, err := build(root, fixtureDomains, func(string) ([]string, error) { return list, nil })
			require.NoError(t, err)
			require.NotEmpty(t, p.writes)
			before := map[string]string{}
			for f := range p.writes {
				raw, err := os.ReadFile(filepath.Join(root, f)) //nolint:gosec // root は t.TempDir() 由来
				require.NoError(t, err)
				before[f] = string(raw)
			}
			// 読めない（開けない）が、辿れて書ける。書き換えだけが先に通る形を作る。
			require.NoError(t, os.Chmod(root, 0o311))
			t.Cleanup(func() { _ = os.Chmod(root, 0o755) })
			require.Error(t, apply(root, p))
			require.NoError(t, os.Chmod(root, 0o755))
			for f, want := range before {
				raw, err := os.ReadFile(filepath.Join(root, f)) //nolint:gosec // root は t.TempDir() 由来
				require.NoError(t, err)
				assert.Equal(t, want, string(raw), f)
			}
		})

		t.Run("書き換えに失敗したらパスを消さない", func(t *testing.T) {
			t.Parallel()
			testenv.RequireNonRoot(t, "読み取り専用のディレクトリへの書き込みを失敗させる")
			root, list := fixtureTree(t)
			p, err := build(root, fixtureDomains, func(string) ([]string, error) { return list, nil })
			require.NoError(t, err)
			dir := filepath.Join(root, ".github")
			require.NoError(t, os.Chmod(dir, 0o555))
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
			require.Error(t, apply(root, p))
			assert.FileExists(t, filepath.Join(root, "scan.properties"))
			assert.FileExists(t, filepath.Join(root, ".github/workflows/scan.yaml"))
			assert.DirExists(t, filepath.Join(root, "tool"))
			for path, want := range map[string]string{
				"README.md":           "a\n<!-- sample:begin -->\nscan の説明\n<!-- sample:end -->\nb\n",
				pinFile:               fixtureLock,
				".github/egress.toml": "[x]\n# sample:begin\n[job.\"scan.yaml:scan\"]\n# sample:end\n",
			} {
				b, err := os.ReadFile(filepath.Join(root, path))
				require.NoError(t, err)
				assert.Equal(t, want, string(b), path)
			}
		})
	})
}

const fixtureChecks = `{
	"checks": [
		{
			"name": "a",
			"workflow": "a.yaml",
			"paths": [],
			"scope": "tree",
			"required": true
		},
		{
			"name": "scan-check",
			"workflow": "scan-check.yaml",
			"paths": [
				"x/**"
			],
			"scope": "tree",
			"required": false
		}
	]
}
`

func Test_dropChecks(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("manifest の検査を外し、残りを同じ書式で書く", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{checksdecl.File: fixtureChecks})
			p := plan{writes: map[string]string{}}
			require.NoError(t, dropChecks(root, []domain{{name: "x", checks: []string{"scan-check"}}}, &p))
			assert.Equal(t, []string{"scan-check"}, p.droppedChecks)
			assert.Equal(t, "{\n  \"checks\": [\n    {\n      \"name\": \"a\",\n      \"workflow\": \"a.yaml\",\n      \"paths\": [],\n      \"scope\": \"tree\",\n      \"required\": true\n    }\n  ]\n}\n", p.writes[checksdecl.File])
		})

		t.Run("複数の domain が名指す検査は1度だけ外す", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{checksdecl.File: fixtureChecks})
			p := plan{writes: map[string]string{}}
			ds := []domain{{name: "x", checks: []string{"scan-check"}}, {name: "y", checks: []string{"scan-check"}}}
			require.NoError(t, dropChecks(root, ds, &p))
			assert.Equal(t, []string{"scan-check"}, p.droppedChecks)
			assert.NotContains(t, p.writes[checksdecl.File], "scan-check")
		})

		t.Run("manifest に検査が無ければ宣言を読まない", func(t *testing.T) {
			t.Parallel()
			p := plan{writes: map[string]string{}}
			require.NoError(t, dropChecks(t.TempDir(), []domain{{name: "x"}}, &p))
			assert.Empty(t, p.writes)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		// 宣言に無い名前を黙って飛ばすと、取り除いたつもりの検査が gate に残る。
		t.Run("宣言に無い検査は誤りにする", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{checksdecl.File: fixtureChecks})
			p := plan{writes: map[string]string{}}
			require.ErrorIs(t, dropChecks(root, []domain{{name: "x", checks: []string{"gone"}}}, &p), errMissingCheck)
			assert.Empty(t, p.writes)
		})

		t.Run("宣言を読めなければ誤りにする", func(t *testing.T) {
			t.Parallel()
			p := plan{writes: map[string]string{}}
			require.ErrorIs(t, dropChecks(t.TempDir(), []domain{{name: "x", checks: []string{"a"}}}, &p), errRead)
		})

		t.Run("宣言を解釈できなければ誤りにする", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{checksdecl.File: "{"})
			p := plan{writes: map[string]string{}}
			err := dropChecks(root, []domain{{name: "x", checks: []string{"a"}}}, &p)
			require.ErrorIs(t, err, errRead)
			require.ErrorIs(t, err, checksdecl.ErrDecl)
		})

		// 唯一の検査を外すと、検査の無い宣言になり gate が何も見なくなる。
		t.Run("外すと検査が0件になるなら誤りにする", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{checksdecl.File: `{"checks": [{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true}]}`})
			p := plan{writes: map[string]string{}}
			err := dropChecks(root, []domain{{name: "x", checks: []string{"a"}}}, &p)
			require.ErrorIs(t, err, errRead)
			require.ErrorIs(t, err, checksdecl.ErrNoChecks)
			assert.Empty(t, p.writes)
			assert.Empty(t, p.droppedChecks)
		})

		// required-check-lint と ci-gate line は、線の検証の検査が無い宣言を ErrNoChecks で落とす。
		t.Run("外すと線の検証が走らせる検査が0件になるなら誤りにする", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{checksdecl.File: `{"checks": [
	{"name": "a", "workflow": "a.yaml", "paths": [], "scope": "tree", "required": true},
	{"name": "c", "workflow": "c.yaml", "paths": [], "scope": "change", "required": true},
	{"name": "info", "workflow": "info.yaml", "paths": [], "scope": "tree", "required": false}
]}`})
			p := plan{writes: map[string]string{}}
			err := dropChecks(root, []domain{{name: "x", checks: []string{"a"}}}, &p)
			require.ErrorIs(t, err, checksdecl.ErrNoChecks)
			assert.Empty(t, p.writes)
			assert.Empty(t, p.droppedChecks)
		})
	})
}

const fixtureReleaseChecks = "{\n" +
	"  \"common_checks\": [\n" +
	"    \"a\",\n" +
	"    \"scan-check\"\n" +
	"  ],\n" +
	"  \"other_checks\": {\n" +
	"    \"other-scan\": \"理由\",\n" +
	"    \"z\": \"理由\"\n" +
	"  },\n" +
	"  \"common_packages\": [],\n" +
	"  \"usecases\": {\n" +
	"    \"u\": {\n" +
	"      \"packages\": [\n" +
	"        \"plan.u\"\n" +
	"      ]\n" +
	"    }\n" +
	"  },\n" +
	"  \"excluded_usecases\": {},\n" +
	"  \"excluded_packages\": {}\n" +
	"}\n"

func Test_dropReleaseChecks(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("common_checks の manifest の検査を外し、残りを同じ書式で書く", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{releasecheckdecl.File: fixtureReleaseChecks})
			p := plan{writes: map[string]string{}}
			require.NoError(t, dropReleaseChecks(root, []domain{{name: "x", checks: []string{"scan-check"}}}, &p))
			assert.Equal(t, []string{"scan-check"}, p.droppedReleaseChecks)
			assert.Equal(t, strings.Replace(fixtureReleaseChecks, ",\n    \"scan-check\"", "", 1), p.writes[releasecheckdecl.File])
		})

		t.Run("other_checks の manifest の検査も外す", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{releasecheckdecl.File: fixtureReleaseChecks})
			p := plan{writes: map[string]string{}}
			require.NoError(t, dropReleaseChecks(root, []domain{{name: "x", checks: []string{"scan-check"}}, {name: "y", checks: []string{"other-scan"}}}, &p))
			assert.Equal(t, []string{"scan-check", "other-scan"}, p.droppedReleaseChecks)
			got, err := releasecheckdecl.Parse([]byte(p.writes[releasecheckdecl.File]))
			require.NoError(t, err)
			assert.Equal(t, []string{"a"}, got.CommonChecks)
			assert.Equal(t, map[string]string{"z": "理由"}, got.OtherChecks)
		})

		t.Run("どちらの欄にも無い manifest の検査だけなら、書かずに通す", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{releasecheckdecl.File: fixtureReleaseChecks})
			p := plan{writes: map[string]string{}}
			require.NoError(t, dropReleaseChecks(root, []domain{{name: "x", checks: []string{"gate-only"}}}, &p))
			assert.Empty(t, p.writes)
			assert.Empty(t, p.droppedReleaseChecks)
		})

		t.Run("宣言に在るものと無いものが混ざれば、在るものだけを外したと記録する", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{releasecheckdecl.File: fixtureReleaseChecks})
			p := plan{writes: map[string]string{}}
			require.NoError(t, dropReleaseChecks(root, []domain{{name: "x", checks: []string{"gate-only", "scan-check"}}}, &p))
			assert.Equal(t, []string{"scan-check"}, p.droppedReleaseChecks)
			assert.Equal(t, strings.Replace(fixtureReleaseChecks, ",\n    \"scan-check\"", "", 1), p.writes[releasecheckdecl.File])
		})

		t.Run("manifest に検査が無ければ宣言を読まない", func(t *testing.T) {
			t.Parallel()
			p := plan{writes: map[string]string{}}
			require.NoError(t, dropReleaseChecks(t.TempDir(), []domain{{name: "x"}}, &p))
			assert.Empty(t, p.writes)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言を読めなければ誤りにする", func(t *testing.T) {
			t.Parallel()
			p := plan{writes: map[string]string{}}
			require.ErrorIs(t, dropReleaseChecks(t.TempDir(), []domain{{name: "x", checks: []string{"a"}}}, &p), errRead)
		})

		for name, body := range map[string]string{
			"解釈できない":              "{",
			"common_checks の欄が無い": strings.Replace(fixtureReleaseChecks, "\"common_checks\": [\n    \"a\",\n    \"scan-check\"\n  ],\n", "", 1),
			"other_checks の欄が無い":  strings.Replace(fixtureReleaseChecks, "\"other_checks\": {\n    \"other-scan\": \"理由\",\n    \"z\": \"理由\"\n  },\n", "", 1),
			"空の名前がある":             strings.Replace(fixtureReleaseChecks, "\"a\",", "\"\",", 1),
		} {
			t.Run("宣言が"+name+"なら誤りにする", func(t *testing.T) {
				t.Parallel()
				root := t.TempDir()
				writeTree(t, root, map[string]string{releasecheckdecl.File: body})
				p := plan{writes: map[string]string{}}
				err := dropReleaseChecks(root, []domain{{name: "x", checks: []string{"scan-check"}}}, &p)
				require.ErrorIs(t, err, errRead)
				require.ErrorIs(t, err, releasecheckdecl.ErrShape)
				assert.Empty(t, p.writes)
			})
		}

		for key, check := range map[string]string{"common_checks": "scan-check", "other_checks": "other-scan"} {
			t.Run(key+" のキーの字面が違い、書き直しの後に検査が残るなら、書かずに誤りにする", func(t *testing.T) {
				t.Parallel()
				root := t.TempDir()
				odd := strings.ToUpper(key[:1]) + key[1:]
				body := strings.Replace(fixtureReleaseChecks, "\""+key+"\"", "\""+odd+"\"", 1)
				require.NotEqual(t, fixtureReleaseChecks, body)
				writeTree(t, root, map[string]string{releasecheckdecl.File: body})
				p := plan{writes: map[string]string{}}
				err := dropReleaseChecks(root, []domain{{name: "x", checks: []string{check}}}, &p)
				require.ErrorIs(t, err, errStillListed)
				assert.Empty(t, p.writes)
				assert.Empty(t, p.droppedReleaseChecks)
			})
		}

		// common_checks を空にすると、release-checks-lint が何も照らさない宣言になる。
		t.Run("外すと common_checks が空になるなら、書かずに誤りにする", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{releasecheckdecl.File: fixtureReleaseChecks})
			p := plan{writes: map[string]string{}}
			err := dropReleaseChecks(root, []domain{{name: "x", checks: []string{"a", "scan-check"}}}, &p)
			require.ErrorIs(t, err, errRead)
			require.ErrorIs(t, err, releasecheckdecl.ErrShape)
			assert.Empty(t, p.writes)
			assert.Empty(t, p.droppedReleaseChecks)
		})
	})
}

func Test_checkTargets(t *testing.T) {
	t.Parallel()

	t.Run("manifest の検査を、重ねずに manifest の順で返す", func(t *testing.T) {
		t.Parallel()
		ds := []domain{{name: "x", checks: []string{"b", "a"}}, {name: "y"}, {name: "z", checks: []string{"a", "c"}}}
		assert.Equal(t, []string{"b", "a", "c"}, checkTargets(ds))
	})

	t.Run("検査を持つ domain が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkTargets([]domain{{name: "x"}}))
	})
}

func Test_rewriteReleaseChecks(t *testing.T) {
	t.Parallel()

	// 辞書順でない並びの object と、名前を持たない欄を含む宣言。
	const unsorted = "{\n" +
		"  \"common_checks\": [\n" +
		"    \"z\",\n" +
		"    \"scan-check\",\n" +
		"    \"a\"\n" +
		"  ],\n" +
		"  \"other_checks\": {\n" +
		"    \"y\": \"理由 <b>\",\n" +
		"    \"other-scan\": \"理由\",\n" +
		"    \"b\": \"理由\"\n" +
		"  },\n" +
		"  \"excluded_usecases\": {\n" +
		"    \"zz\": \"後\",\n" +
		"    \"aa\": \"先\"\n" +
		"  }\n" +
		"}\n"

	t.Run("外す名前だけを除き、ほかの欄と並びを元の字面のまま残す", func(t *testing.T) {
		t.Parallel()
		got, err := rewriteReleaseChecks([]byte(unsorted), []string{"scan-check", "other-scan"})
		require.NoError(t, err)
		want := strings.NewReplacer("    \"scan-check\",\n", "", "    \"other-scan\": \"理由\",\n", "").Replace(unsorted)
		assert.Equal(t, want, string(got))
	})

	t.Run("外す名前が無ければ、元と同じ字面を返す", func(t *testing.T) {
		t.Parallel()
		got, err := rewriteReleaseChecks([]byte(unsorted), []string{"gone"})
		require.NoError(t, err)
		assert.Equal(t, unsorted, string(got))
	})

	for name, raw := range map[string]string{
		"object でない":                "[]",
		"common_checks が配列でない":      `{"common_checks": {}}`,
		"other_checks が object でない": `{"other_checks": []}`,
		"other_checks の値が文字列でない":    `{"other_checks": {"a": 1}}`,
		"壊れている":                     `{"common_checks": [`,
	} {
		t.Run(name+"なら誤りにする", func(t *testing.T) {
			t.Parallel()
			_, err := rewriteReleaseChecks([]byte(raw), []string{"a"})
			require.Error(t, err)
		})
	}
}

func Test_dropFromArray(t *testing.T) {
	t.Parallel()

	t.Run("外して、要素を4つの字下げで書く", func(t *testing.T) {
		t.Parallel()
		got, err := dropFromArray([]byte(`["a","b","c"]`), []string{"b"})
		require.NoError(t, err)
		assert.Equal(t, "[\n    \"a\",\n    \"c\"\n  ]", got)
	})

	t.Run("外すものが無ければ元の字面", func(t *testing.T) {
		t.Parallel()
		got, err := dropFromArray([]byte(`[ "a" ]`), []string{"x"})
		require.NoError(t, err)
		assert.Equal(t, `[ "a" ]`, got)
	})

	t.Run("すべて外せば空の配列", func(t *testing.T) {
		t.Parallel()
		got, err := dropFromArray([]byte(`["a"]`), []string{"a"})
		require.NoError(t, err)
		assert.Equal(t, "[]", got)
	})

	t.Run("文字列の配列でなければ誤り", func(t *testing.T) {
		t.Parallel()
		_, err := dropFromArray([]byte(`[1]`), []string{"a"})
		require.Error(t, err)
	})
}

func Test_dropFromObject(t *testing.T) {
	t.Parallel()

	t.Run("外して、元の並びと4つの字下げで書く", func(t *testing.T) {
		t.Parallel()
		got, err := dropFromObject([]byte(`{"z":"1","a":"2","m":"3"}`), []string{"a"})
		require.NoError(t, err)
		assert.Equal(t, "{\n    \"z\": \"1\",\n    \"m\": \"3\"\n  }", got)
	})

	t.Run("外すものが無ければ元の字面", func(t *testing.T) {
		t.Parallel()
		got, err := dropFromObject([]byte(`{ "a": "1" }`), []string{"x"})
		require.NoError(t, err)
		assert.Equal(t, `{ "a": "1" }`, got)
	})

	t.Run("すべて外せば空の object", func(t *testing.T) {
		t.Parallel()
		got, err := dropFromObject([]byte(`{"a":"1"}`), []string{"a"})
		require.NoError(t, err)
		assert.Equal(t, "{}", got)
	})

	for name, raw := range map[string]string{"object でない": `["a"]`, "値が文字列でない": `{"a":true}`} {
		t.Run(name+"なら誤り", func(t *testing.T) {
			t.Parallel()
			_, err := dropFromObject([]byte(raw), []string{"a"})
			require.Error(t, err)
		})
	}
}

func Test_quote(t *testing.T) {
	t.Parallel()

	t.Run("HTML の文字を逃がさず、引用符と制御文字は逃がす", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, `"<a&b> \"x\"\n"`, quote("<a&b> \"x\"\n"))
	})
}

func Test_readErr(t *testing.T) {
	t.Parallel()

	t.Run("パスと元のエラーを添えて errRead で包む", func(t *testing.T) {
		t.Parallel()
		err := readErr("a.json", xerrors.New("壊れている"))
		require.ErrorIs(t, err, errRead)
		assert.Contains(t, err.Error(), "a.json: 壊れている")
	})
}

func Test_topLevelFields(t *testing.T) {
	t.Parallel()

	t.Run("最上位のキーと値の字面を、書かれた順で返す", func(t *testing.T) {
		t.Parallel()
		got, err := topLevelFields([]byte(`{"z": [1, 2], "a": {"k": "v"}}`))
		require.NoError(t, err)
		assert.Equal(t, []rawField{{key: "z", value: json.RawMessage(`[1, 2]`)}, {key: "a", value: json.RawMessage(`{"k": "v"}`)}}, got)
	})

	t.Run("空の object は0件", func(t *testing.T) {
		t.Parallel()
		got, err := topLevelFields([]byte(`{}`))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	for name, raw := range map[string]string{"object でない": `[]`, "壊れている": `{"a": `, "空": ``} {
		t.Run(name+"なら誤り", func(t *testing.T) {
			t.Parallel()
			_, err := topLevelFields([]byte(raw))
			require.Error(t, err)
		})
	}
}

func Test_withTranslations(t *testing.T) {
	t.Parallel()

	got := withTranslations([]string{"docs/a.md", "docs/b.ja.md", "x.yaml", "dir"})
	assert.Equal(t, []string{"docs/a.md", "docs/b.ja.md", "x.yaml", "dir", "docs/a.ja.md"}, got)
}

func Test_deletePaths(t *testing.T) {
	t.Parallel()

	t.Run("消すパスと、在る訳を manifest の順に返す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"a.md": "x\n", "a.ja.md": "x\n", "b.md": "x\n", "c/d.yaml": "x\n"})
		got, err := deletePaths(root, []domain{{name: "x", paths: []string{"a.md", "b.md"}}, {name: "y", paths: []string{"c"}}})
		require.NoError(t, err)
		assert.Equal(t, []string{"a.md", "a.ja.md", "b.md", "c"}, got)
	})

	t.Run("先の無いリンクも消すパス", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.Symlink(filepath.Join(root, "gone"), filepath.Join(root, "link")))
		got, err := deletePaths(root, []domain{{name: "x", paths: []string{"link"}}})
		require.NoError(t, err)
		assert.Equal(t, []string{"link"}, got)
	})

	t.Run("無いパスは domain を添えて errMissingPath", func(t *testing.T) {
		t.Parallel()
		_, err := deletePaths(t.TempDir(), []domain{{name: "x", paths: []string{"gone.md"}}})
		require.ErrorIs(t, err, errMissingPath)
		assert.Contains(t, err.Error(), "gone.md（x）")
	})
}

func Test_existingTranslation(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeTree(t, root, map[string]string{"a.md": "x\n", "a.ja.md": "x\n", "b.md": "x\n", "c.ja.md": "x\n", "d.yaml": "x\n"})
	require.NoError(t, os.Symlink(filepath.Join(root, "gone"), filepath.Join(root, "e.ja.md")))
	for name, tc := range map[string]struct {
		path string
		want string
		ok   bool
	}{
		"訳の在る文書":        {path: "a.md", want: "a.ja.md", ok: true},
		"訳の無い文書":        {path: "b.md"},
		"訳そのもの":         {path: "c.ja.md"},
		"文書でない":         {path: "d.yaml"},
		"訳が先の無いリンクなら無い": {path: "e.md"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := existingTranslation(root, tc.path)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

func Test_stripFile(t *testing.T) {
	t.Parallel()

	t.Run("名前空間の印を取り除いた内容と印の数を返す", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"a.md": "a\n<!-- sample\x3abegin -->\nx\n<!-- sample\x3aend -->\nb\n"})
		content, n, err := stripFile(root, "a.md", []string{"sample"}, nil)
		require.NoError(t, err)
		assert.Equal(t, "a\nb\n", content)
		assert.Equal(t, 2, n)
	})

	t.Run("印の無いファイルは残る名前空間の印を確かめない", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"a.md": "<!-- paid\x3abegin -->\n"})
		content, n, err := stripFile(root, "a.md", []string{"sample"}, []string{"paid"})
		require.NoError(t, err)
		assert.Zero(t, n)
		assert.Equal(t, "<!-- paid\x3abegin -->\n", content)
	})

	t.Run("取り除いた後に残る名前空間の印が壊れれば errBadMarker", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"a.md": "<!-- sample\x3abegin -->\n<!-- paid\x3abegin -->\n<!-- sample\x3aend -->\n<!-- paid\x3aend -->\n"})
		_, _, err := stripFile(root, "a.md", []string{"sample"}, []string{"paid"})
		require.ErrorIs(t, err, errBadMarker)
		assert.Contains(t, err.Error(), "a.md（sample の印を取り除いた後の paid の印）")
	})

	t.Run("解釈できない印は errBadMarker", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTree(t, root, map[string]string{"a.md": "<!-- sample\x3abegin -->\n"})
		_, _, err := stripFile(root, "a.md", []string{"sample"}, nil)
		require.ErrorIs(t, err, errBadMarker)
	})

	t.Run("読めないファイルは errRead", func(t *testing.T) {
		t.Parallel()
		_, _, err := stripFile(t.TempDir(), "gone.md", []string{"sample"}, nil)
		require.ErrorIs(t, err, errRead)
	})
}

func Test_dropDerived(t *testing.T) {
	t.Parallel()

	t.Run("pin・gate の検査・必須の検査・JSON のキーを外す書き換えを加える", func(t *testing.T) {
		t.Parallel()
		root, list := fixtureTree(t)
		writeTree(t, root, map[string]string{checksdecl.File: fixtureChecks, releasecheckdecl.File: fixtureReleaseChecks, "d.json": declFixture})
		ds := append(slices.Clone(fixtureDomains),
			domain{name: "scan-check", checks: []string{"scan-check"}},
			domain{name: "decl", jsonKeys: []jsonKey{{file: "d.json", object: []string{"decl", "types"}, key: "b"}}})
		p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml", "scan.properties", "tool"}}
		require.NoError(t, dropDerived(root, ds, list, &p))
		assert.Equal(t, []string{"acme/scan@v1"}, p.droppedPins)
		assert.Equal(t, []string{"scan-check"}, p.droppedChecks)
		assert.Equal(t, []string{"scan-check"}, p.droppedReleaseChecks)
		assert.Equal(t, []string{"d.json: decl > types > b"}, p.droppedJSONKeys)
	})

	t.Run("先の書き換えが誤れば後の書き換えを加えない", func(t *testing.T) {
		t.Parallel()
		root, list := fixtureTree(t)
		writeTree(t, root, map[string]string{"d.json": declFixture})
		ds := append(slices.Clone(fixtureDomains),
			domain{name: "scan-check", checks: []string{"scan-check"}},
			domain{name: "decl", jsonKeys: []jsonKey{{file: "d.json", object: []string{"decl", "types"}, key: "b"}}})
		p := plan{writes: map[string]string{}, deletes: []string{".github/workflows/scan.yaml", "scan.properties", "tool"}}
		require.ErrorIs(t, dropDerived(root, ds, list, &p), errRead)
		assert.Equal(t, []string{"acme/scan@v1"}, p.droppedPins)
		assert.Empty(t, p.droppedJSONKeys)
	})
}
