package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
)

// wantTrivyFiles は、Trivy 0.77.0 の既定の config の走査が読むファイルの名前の見本です。本体の trivyScanned から写さずに
// 書く —— 本体から名前が1つ消えれば、その名前だけを外した paths が通って落ちる。
var wantTrivyFiles = []string{
	"x.tf", "x.tf.json", "x.tfvars", "x.tofu", "x.tofu.json", ".terraform/modules/modules.json",
	"Dockerfile", "Containerfile", "Dockerfile.dev", "Containerfile.dev", "x.Dockerfile", "x.dockerfile", "x.containerfile",
	"x.yaml", "x.yml", "x.json",
	"Chart.yaml", "values.schema.json", "x.tpl", ".helmignore", "NOTES.txt", "x.tgz", "x.tar.gz",
	"tfplan", "x.tfplan",
	"ansible.cfg", "x.ini", "Makefile", "x",
}

// literalPaths は、names のそれぞれを、どこに置いたものにも当たる字面の pattern にします。
func literalPaths(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, "**/"+n)
	}
	return out
}

func trivyDecl(paths []string) checksdecl.Decl {
	yes := true
	return checksdecl.Decl{Checks: []checksdecl.Check{
		{Name: "terraform-gates", Workflow: "terraform-gates.yaml", Paths: []string{"usecases/**"}, Scope: checksdecl.ScopeTree, Required: &yes},
		{Name: trivyCheck, Workflow: "trivy-config.yaml", Paths: paths, Scope: checksdecl.ScopeTree, Required: &yes},
	}}
}

func Test_trivyCoverage(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, paths := range map[string][]string{
			"paths が空なら常に走るので通す":   {},
			"** はすべてを覆う":           {"**"},
			"どこに置いた見本の名前もすべて覆えば通す": literalPaths(wantTrivyFiles),
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				require.NoError(t, trivyCoverage(trivyDecl(paths), trivyScanned))
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, f := range wantTrivyFiles {
			t.Run(f+" を覆わなければ落とす", func(t *testing.T) {
				t.Parallel()
				paths := literalPaths(slices.DeleteFunc(slices.Clone(wantTrivyFiles), func(n string) bool { return n == f }))
				err := trivyCoverage(trivyDecl(paths), trivyScanned)
				require.ErrorIs(t, err, errTrivyPaths)
				assert.Contains(t, err.Error(), "の "+f)
			})
		}

		t.Run("root を限った paths は、どこに置いたものも覆わないので落とす", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, trivyCoverage(trivyDecl([]string{"usecases/**", "modules/**", "env/**", "docker/**/Dockerfile"}), trivyScanned), errTrivyPaths)
		})

		t.Run("宣言に検査が無ければ落とす", func(t *testing.T) {
			t.Parallel()
			d := trivyDecl([]string{"**"})
			d.Checks = d.Checks[:1]
			err := trivyCoverage(d, trivyScanned)
			require.ErrorIs(t, err, errTrivyPaths)
			assert.Contains(t, err.Error(), trivyCheck)
		})

		t.Run("走査が読む種類が0件なら落とす", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, trivyCoverage(trivyDecl([]string{"**"}), nil), errTrivyPaths)
		})
	})
}

func Test_runTrivyPaths(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, d checksdecl.Decl) string {
		t.Helper()
		root := t.TempDir()
		b, err := json.Marshal(d)
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Join(root, filepath.Dir(checksdecl.File)), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(root, checksdecl.File), b, 0o600))
		return root
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		var stderr bytes.Buffer
		require.NoError(t, runTrivyPaths([]string{"-base", write(t, trivyDecl([]string{}))}, &stderr))
		assert.Contains(t, stderr.String(), "✅ trivy-paths")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("paths が覆わなければ落とす", func(t *testing.T) {
			t.Parallel()
			err := runTrivyPaths([]string{"-base", write(t, trivyDecl([]string{"usecases/**"}))}, &bytes.Buffer{})
			require.ErrorIs(t, err, errTrivyPaths)
			assert.Equal(t, 1, exitCode(err))
		})

		t.Run("宣言が無ければ入力のエラーにする", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, runTrivyPaths([]string{"-base", t.TempDir()}, &bytes.Buffer{}), errInput)
		})

		t.Run("宣言を解釈できなければ入力のエラーにする", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, filepath.Dir(checksdecl.File)), 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(root, checksdecl.File), []byte("nope"), 0o600))
			err := runTrivyPaths([]string{"-base", root}, &bytes.Buffer{})
			require.ErrorIs(t, err, errInput)
			require.ErrorIs(t, err, checksdecl.ErrDecl)
		})

		t.Run("余分な引数は使い方の誤りにする", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, runTrivyPaths([]string{"x"}, &bytes.Buffer{}), errUsage)
		})
	})
}
