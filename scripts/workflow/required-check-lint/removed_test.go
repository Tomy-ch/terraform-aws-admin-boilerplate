package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
	"scripts/lib/removedtree"
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ YAML の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

const removedCalledSrc = `on:
  workflow_call:
    inputs:
      remove_samples:
        type: boolean
        default: false
jobs:
  a:
    runs-on: x
    permissions:
      contents: read
    steps:
      - uses: actions/checkout@x
      - if: inputs.remove_samples
        uses: ./.github/actions/apply-sample-removal
      - run: make a
`

const removedCallerSrc = `on:
  workflow_call:
jobs:
  prepare-removal:
    runs-on: x
    steps:
      - run: make setup-remove-samples
  # check-callers:begin jobs
  call-a:
    needs: [prepare-removal]
    uses: ./.github/workflows/a.yaml
    with:
      remove_samples: true
    permissions:
      contents: read
  # check-callers:end
`

// editorconfig-checker-enable

// removedDecl は、除外の名前をすべて線の検証の検査として持ち、検査 a と extra を足した宣言を返す。
func removedDecl(extra ...checksdecl.Check) checksdecl.Decl {
	names := make([]string, 0, len(removedtree.Excluded))
	for n := range removedtree.Excluded {
		names = append(names, n)
	}
	slices.Sort(names)
	var cs []checksdecl.Check
	for _, n := range names {
		cs = append(cs, declCheck(n, n+".yaml", checksdecl.ScopeTree, true))
	}
	cs = append(cs, declCheck("a", "a.yaml", checksdecl.ScopeTree, true))
	return checksdecl.Decl{Checks: append(cs, extra...)}
}

func removedInput(t *testing.T, decl checksdecl.Decl, files map[string]string) (gateInput, map[string]wfDoc) {
	t.Helper()
	byName := map[string]wfDoc{}
	for name, src := range files {
		byName[name] = parsed(t, "wf/"+name, src)
	}
	return gateInput{decl: decl, checksPath: "checks.json", workflowsDir: "wf"}, byName
}

func Test_removedFindings(t *testing.T) {
	t.Parallel()

	files := map[string]string{removedtree.Workflow: removedCallerSrc, "a.yaml": removedCalledSrc}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("除外の外の線の検証の検査をちょうど呼び、呼ばれる側が取り除きを当てれば通す", func(t *testing.T) {
			t.Parallel()
			in, byName := removedInput(t, removedDecl(), files)
			assert.Empty(t, removedFindings(in, byName, map[string]bool{}))
		})

		t.Run("宣言に取り除いた後の木の検査が無ければ何も見ない", func(t *testing.T) {
			t.Parallel()
			decl := removedDecl()
			decl.Checks = slices.DeleteFunc(decl.Checks, func(c checksdecl.Check) bool { return c.Name == removedtree.Check })
			in, byName := removedInput(t, decl, nil)
			assert.Empty(t, removedFindings(in, byName, map[string]bool{}))
		})

		t.Run("workflow を読めなかったときは、ほかの検査が返すので何もしない", func(t *testing.T) {
			t.Parallel()
			in, byName := removedInput(t, removedDecl(), nil)
			assert.Empty(t, removedFindings(in, byName, map[string]bool{removedtree.Workflow: true}))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("部分を持たない検査では、select の job にも取り除きを当てなければ落とす", func(t *testing.T) {
			t.Parallel()
			src := removedCalledSrc + "  select:\n    runs-on: x\n    steps:\n      - uses: actions/checkout@x\n"
			in, byName := removedInput(t, removedDecl(), map[string]string{removedtree.Workflow: removedCallerSrc, "a.yaml": src})
			assert.Contains(t, messages(removedFindings(in, byName, map[string]bool{})), "の job `select` の checkout の直後に")
		})

		t.Run("除外の名前が線の検証の検査に無ければ落とす", func(t *testing.T) {
			t.Parallel()
			decl := removedDecl()
			decl.Checks = slices.DeleteFunc(decl.Checks, func(c checksdecl.Check) bool { return c.Name == "kics" })
			in, byName := removedInput(t, decl, files)
			got := removedFindings(in, byName, map[string]bool{})
			require.Len(t, got, 1)
			assert.Contains(t, got[0].Message, "kics")
			assert.Contains(t, got[0].Message, removedtree.ErrStaleExclusion.Error())
		})

		t.Run("workflow が無ければ落とす", func(t *testing.T) {
			t.Parallel()
			in, byName := removedInput(t, removedDecl(), map[string]string{"a.yaml": removedCalledSrc})
			got := removedFindings(in, byName, map[string]bool{})
			require.Len(t, got, 1)
			assert.Contains(t, got[0].Message, removedtree.Workflow+" がありません")
		})

		t.Run("走らせる検査が0件なら落とす", func(t *testing.T) {
			t.Parallel()
			decl := removedDecl()
			decl.Checks = slices.DeleteFunc(decl.Checks, func(c checksdecl.Check) bool { return c.Name == "a" })
			in, byName := removedInput(t, decl, map[string]string{removedtree.Workflow: withoutJob(removedCallerSrc, "call-a")})
			assert.Contains(t, messages(removedFindings(in, byName, map[string]bool{})), "取り除いた後の木で走らせる検査が0件です")
		})

		t.Run("走らせる検査を呼ぶ job が無ければ、区間の違いと件数の差で落とす", func(t *testing.T) {
			t.Parallel()
			files := map[string]string{removedtree.Workflow: removedCallerSrc, "a.yaml": removedCalledSrc, "b.yaml": removedCalledSrc}
			in, byName := removedInput(t, removedDecl(declCheck("b", "b.yaml", checksdecl.ScopeTree, true)), files)
			msgs := messages(removedFindings(in, byName, map[string]bool{}))
			assert.Contains(t, msgs, removedtree.Workflow+" の check-callers の jobs の区間が、checks.json から作ったものと違います")
			assert.Contains(t, msgs, "call-* の job は 1 件、checks.json の検査は 2 件です")
		})

		for name, c := range map[string]struct{ old, new string }{
			"取り除きを待たない":   {"    needs: [prepare-removal]\n", ""},
			"入力に偽を渡す":     {"      remove_samples: true\n", "      remove_samples: false\n"},
			"if: を足す":     {"    needs: [prepare-removal]\n", "    needs: [prepare-removal]\n    if: false\n"},
			"secrets を足す": {"      contents: read\n  # check-callers:end", "      contents: read\n    secrets: inherit\n  # check-callers:end"},
		} {
			t.Run("呼び出しの job が"+name+"と、区間の違いとして落とす", func(t *testing.T) {
				t.Parallel()
				src := strings.Replace(removedCallerSrc, c.old, c.new, 1)
				require.NotEqual(t, removedCallerSrc, src)
				in, byName := removedInput(t, removedDecl(), map[string]string{removedtree.Workflow: src, "a.yaml": removedCalledSrc})
				got := removedFindings(in, byName, map[string]bool{})
				require.Len(t, got, 1, messages(got))
				assert.Equal(t, removedtree.Workflow+" の check-callers の jobs の区間が、checks.json から作ったものと違います。make check-callers-apply で書き直します", got[0].Message)
			})
		}

		t.Run("呼ばれる側を、区間の照合の後も呼び出しごとに検査する", func(t *testing.T) {
			t.Parallel()
			called := strings.Replace(removedCalledSrc, "        default: false\n", "        default: true\n", 1)
			in, byName := removedInput(t, removedDecl(), map[string]string{removedtree.Workflow: removedCallerSrc, "a.yaml": called})
			got := removedFindings(in, byName, map[string]bool{})
			require.Len(t, got, 1, messages(got))
			assert.Equal(t, "wf/a.yaml", got[0].File)
		})

		t.Run("取り除きの job が無ければ落とす", func(t *testing.T) {
			t.Parallel()
			in, byName := removedInput(t, removedDecl(), map[string]string{
				removedtree.Workflow: withoutJob(removedCallerSrc, prepareRemovalJob), "a.yaml": removedCalledSrc,
			})
			assert.Contains(t, messages(removedFindings(in, byName, map[string]bool{})), "job `prepare-removal` は 1 件必要です（実際: 0）")
		})

		t.Run("呼ばれる側が取り除きを当てなければ落とす", func(t *testing.T) {
			t.Parallel()
			called := strings.Replace(removedCalledSrc, "      - if: inputs.remove_samples\n        uses: ./.github/actions/apply-sample-removal\n", "", 1)
			in, byName := removedInput(t, removedDecl(), map[string]string{removedtree.Workflow: removedCallerSrc, "a.yaml": called})
			assert.Contains(t, messages(removedFindings(in, byName, map[string]bool{})), "checkout の直後に")
		})
	})
}

func Test_removedCalledFindings(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("入力を持ち、checkout の直後に取り除きを当てれば通す", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, removedCalledFindings(parsed(t, "a.yaml", removedCalledSrc), false))
		})

		t.Run("artifact の名前が入力で分かれていれば通す", func(t *testing.T) {
			t.Parallel()
			src := removedCalledSrc + "      - uses: actions/upload-artifact@x\n        with:\n          name: report${{ inputs.remove_samples && '-removed' || '' }}\n"
			assert.Empty(t, removedCalledFindings(parsed(t, "a.yaml", src), false))
		})

		t.Run("部分を持つ検査の workflow でだけ、選びの job の checkout を見ない", func(t *testing.T) {
			t.Parallel()
			src := removedCalledSrc + "  select:\n    runs-on: x\n    steps:\n      - uses: actions/checkout@x\n"
			assert.Empty(t, removedCalledFindings(parsed(t, "a.yaml", src), true))
			assert.Contains(t, messages(removedCalledFindings(parsed(t, "a.yaml", src), false)), "の job `select` の checkout の直後に")
		})

		t.Run("部分を持つ検査で、select だけが checkout すれば落とす", func(t *testing.T) {
			t.Parallel()
			head, _, ok := strings.Cut(removedCalledSrc, "jobs:\n")
			require.True(t, ok)
			src := head + "jobs:\n  select:\n    runs-on: x\n    steps:\n      - uses: actions/checkout@x\n"
			assert.Contains(t, messages(removedCalledFindings(parsed(t, "a.yaml", src), true)), "に checkout する job が1つもありません")
		})

		t.Run("checkout しない job は見ない", func(t *testing.T) {
			t.Parallel()
			src := removedCalledSrc + "  b:\n    runs-on: x\n    steps:\n      - run: make b\n"
			assert.Empty(t, removedCalledFindings(parsed(t, "a.yaml", src), false))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("checkout の直後でない位置に当てれば落とす", func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(removedCalledSrc, "      - uses: actions/checkout@x\n", "      - uses: actions/checkout@x\n      - run: make prep\n", 1)
			assert.Contains(t, messages(removedCalledFindings(parsed(t, "a.yaml", src), false)), "の job `a` の checkout の直後に")
		})

		t.Run("呼ばれる側に checkout する job が1つも無ければ落とす", func(t *testing.T) {
			t.Parallel()
			src := "on:\n  workflow_call:\n    inputs:\n      remove_samples:\n        type: boolean\n        default: false\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: make a\n"
			assert.Contains(t, messages(removedCalledFindings(parsed(t, "a.yaml", src), false)), "に checkout する job が1つもありません")
		})

		t.Run("steps が step の並びでなければ落とす", func(t *testing.T) {
			t.Parallel()
			src := removedCalledSrc + "  b:\n    runs-on: x\n    steps: x\n"
			assert.Contains(t, messages(removedCalledFindings(parsed(t, "a.yaml", src), false)), "の job `b` の steps を step の並びとして読めません")
		})

		t.Run("job が reusable workflow を呼べば落とす", func(t *testing.T) {
			t.Parallel()
			src := removedCalledSrc + "  b:\n    uses: ./.github/workflows/b.yaml\n"
			assert.Contains(t, messages(removedCalledFindings(parsed(t, "a.yaml", src), false)), "の job `b` が reusable workflow を呼びます")
		})

		t.Run("artifact の名前が入力で分かれていなければ落とす", func(t *testing.T) {
			t.Parallel()
			src := removedCalledSrc + "      - uses: actions/upload-artifact@x\n        with:\n          name: report\n"
			assert.Contains(t, messages(removedCalledFindings(parsed(t, "a.yaml", src), false)), "の job `a` の artifact の名前が入力 `remove_samples` で分かれていません")
		})

		t.Run("checkout が最後の step なら落とす", func(t *testing.T) {
			t.Parallel()
			src := removedCalledSrc + "  b:\n    runs-on: x\n    steps:\n      - uses: actions/checkout@x\n"
			assert.Contains(t, messages(removedCalledFindings(parsed(t, "a.yaml", src), false)), "の job `b` の checkout の直後に")
		})

		t.Run("入力が無ければ落とす", func(t *testing.T) {
			t.Parallel()
			src := strings.Replace(removedCalledSrc, "    inputs:\n      remove_samples:\n        type: boolean\n        default: false\n", "", 1)
			assert.Contains(t, messages(removedCalledFindings(parsed(t, "a.yaml", src), false)), "入力 `remove_samples` がありません")
		})
	})
}

func Test_inputFinding(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("boolean で既定が false なら空を返す", func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, inputFinding(parsed(t, "a.yaml", removedCalledSrc)))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, c := range []struct{ name, src, want string }{
			{"workflow_call が無ければ理由を返す", "on:\n  push:\njobs: {}\n", "がありません"},
			{"workflow_call が値を持たなければ理由を返す", "on:\n  workflow_call:\njobs: {}\n", "がありません"},
			{"inputs が mapping でなければ理由を返す", "on:\n  workflow_call:\n    inputs: x\njobs: {}\n", "がありません"},
			{"入力が無ければ理由を返す", "on:\n  workflow_call:\n    inputs:\n      other:\n        type: string\njobs: {}\n", "がありません"},
			{"型が boolean でなければ理由を返す", strings.Replace(removedCalledSrc, "type: boolean", "type: string", 1), "`type: boolean` と `default: false`"},
			{"既定が false でなければ理由を返す", strings.Replace(removedCalledSrc, "default: false", "default: true", 1), "`type: boolean` と `default: false`"},
			{"既定が無ければ理由を返す", strings.Replace(removedCalledSrc, "        default: false\n", "", 1), "`type: boolean` と `default: false`"},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				assert.Contains(t, inputFinding(parsed(t, "a.yaml", c.src)), c.want)
			})
		}
	})
}

func Test_stepUses(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("uses: の値を返し、無いか mapping でなければ空を返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "actions/checkout@x", stepUses(yamlNode(t, "uses: actions/checkout@x\n")))
			assert.Empty(t, stepUses(yamlNode(t, "run: make a\n")))
			assert.Empty(t, stepUses(yamlNode(t, "- a\n")))
			assert.Empty(t, stepUses(yamlNode(t, "uses: [a]\n")))
		})
	})
}

func Test_applyStep(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, cond := range []string{"inputs.remove_samples", "${{ inputs.remove_samples }}"} {
			t.Run("if: が "+cond+" で取り除きの action を使えば真", func(t *testing.T) {
				t.Parallel()
				assert.True(t, applyStep(yamlNode(t, "if: "+cond+"\nuses: ./.github/actions/apply-sample-removal\n")))
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, c := range []struct{ name, src string }{
			{"if: が無ければ偽", "uses: ./.github/actions/apply-sample-removal\n"},
			{"if: がほかの条件なら偽", "if: always()\nuses: ./.github/actions/apply-sample-removal\n"},
			{"ほかの action なら偽", "if: inputs.remove_samples\nuses: ./.github/actions/other\n"},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				assert.False(t, applyStep(yamlNode(t, c.src)))
			})
		}
	})
}

func Test_calledJobFindings(t *testing.T) {
	t.Parallel()

	collect := func(t *testing.T, src string) (int, []string) {
		t.Helper()
		var msgs []string
		n := calledJobFindings(parsed(t, "a.yaml", src).jobs[0], func(_ int, format string, args ...any) {
			msgs = append(msgs, fmt.Sprintf(format, args...))
		})
		return n, msgs
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("checkout の直後に当てる job は指摘なしで checkout の数を返す", func(t *testing.T) {
			t.Parallel()
			n, msgs := collect(t, removedCalledSrc)
			assert.Equal(t, 1, n)
			assert.Empty(t, msgs)
		})

		t.Run("Pull Request へ書く step を取り除いた後の木で止める job は指摘なし", func(t *testing.T) {
			t.Parallel()
			src := removedCalledSrc + "      - if: always() && !inputs.remove_samples\n        uses: ./.github/actions/upsert-pr-comment\n"
			_, msgs := collect(t, src)
			assert.Empty(t, msgs)
		})

		t.Run("checkout しない job は0を返す", func(t *testing.T) {
			t.Parallel()
			n, msgs := collect(t, "on:\n  workflow_call:\njobs:\n  a:\n    steps:\n      - run: x\n")
			assert.Zero(t, n)
			assert.Empty(t, msgs)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, c := range []struct{ name, src, want string }{
			{"job の uses: は0を返して指摘する", "on:\n  workflow_call:\njobs:\n  a:\n    uses: ./x.yaml\n", "reusable workflow を呼びます"},
			{"steps が無ければ0を返して指摘する", "on:\n  workflow_call:\njobs:\n  a:\n    runs-on: x\n", "steps を step の並びとして読めません"},
			{"Pull Request へ書く step が取り除いた後の木で止まらなければ指摘する", "on:\n  workflow_call:\njobs:\n  a:\n    steps:\n      - if: always()\n        uses: ./.github/actions/upsert-pr-comment\n", "Pull Request へ書く step の if:"},
			{"artifact/merge の名前が分かれていなければ指摘する", "on:\n  workflow_call:\njobs:\n  a:\n    steps:\n      - uses: actions/upload-artifact/merge@x\n        with:\n          name: r\n", "artifact の名前"},
			{"当てない checkout は数えて指摘する", "on:\n  workflow_call:\njobs:\n  a:\n    steps:\n      - uses: actions/checkout@x\n      - run: x\n", "checkout の直後に"},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				_, msgs := collect(t, c.src)
				require.Len(t, msgs, 1)
				assert.Contains(t, msgs[0], c.want)
			})
		}
	})
}

func Test_splitByInput(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("with.name が入力を読めば真", func(t *testing.T) {
			t.Parallel()
			assert.True(t, splitByInput(yamlNode(t, "with:\n  name: r${{ inputs.remove_samples && '-x' || '' }}\n")))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, c := range []struct{ name, src string }{
			{"with が無ければ偽", "uses: actions/upload-artifact@x\n"},
			{"with が mapping でなければ偽", "with: x\n"},
			{"name が無ければ偽", "with:\n  path: a\n"},
			{"name が入力を読まなければ偽", "with:\n  name: report\n"},
			{"両方の枝が同じ字面なら偽", "with:\n  name: r${{ inputs.remove_samples && '' || '' }}\n"},
			{"式の外の字面なら偽", "with:\n  name: trufflehog-inputs.remove_samples\n"},
			{"接頭辞が同じ別の入力なら偽", "with:\n  name: r${{ inputs.remove_samples_x && '-x' || '' }}\n"},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				assert.False(t, splitByInput(yamlNode(t, c.src)))
			})
		}
	})
}

func Test_uploadsArtifact(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("upload-artifact とその下の action は真、ほかは偽", func(t *testing.T) {
			t.Parallel()
			assert.True(t, uploadsArtifact("actions/upload-artifact@x"))
			assert.True(t, uploadsArtifact("actions/upload-artifact/merge@x"))
			assert.False(t, uploadsArtifact("actions/upload-artifactx@x"))
			assert.False(t, uploadsArtifact("actions/download-artifact@x"))
		})
	})
}

func Test_skipsWhenRemoved(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, cond := range []string{"always() && !inputs.remove_samples", "${{ !inputs.remove_samples }}", "a && !inputs.remove_samples && b", "(a || b) && !inputs.remove_samples", "c == 'x || y' && !inputs.remove_samples"} {
			t.Run("if: が "+cond+" なら真", func(t *testing.T) {
				t.Parallel()
				assert.True(t, skipsWhenRemoved(yamlNode(t, "if: "+cond+"\n")))
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, c := range []struct{ name, src string }{
			{"if: が無ければ偽", "uses: x\n"},
			{"if: が mapping なら偽", "if:\n  a: b\n"},
			{"積の項でなければ偽", "if: a || !inputs.remove_samples\n"},
			{"括弧の外の || の後の積の項なら偽", "if: always() || a && !inputs.remove_samples\n"},
			{"別の入力なら偽", "if: always() && !inputs.remove_samples_x\n"},
		} {
			t.Run(c.name, func(t *testing.T) {
				t.Parallel()
				assert.False(t, skipsWhenRemoved(yamlNode(t, c.src)))
			})
		}
	})
}

func Test_topLevelAnd(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("括弧と引用符の中を除いて && で分ける", func(t *testing.T) {
			t.Parallel()
			got, ok := topLevelAnd("(a && b) && c == 'x && y' && d")
			require.True(t, ok)
			assert.Equal(t, []string{"(a && b)", "c == 'x && y'", "d"}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("括弧の外に || があれば偽", func(t *testing.T) {
			t.Parallel()
			_, ok := topLevelAnd("a || b && c")
			assert.False(t, ok)
		})
	})
}
