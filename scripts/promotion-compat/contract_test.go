package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// wfOf は、merge の木の代わりに files から workflow を読む workflows を返します。
func wfOf(files map[string]string) *workflows {
	return &workflows{
		read: func(name string) (string, error) {
			body, ok := files[name]
			if !ok {
				return "", assert.AnError
			}
			return body, nil
		},
		cache: map[string]wfResult{},
	}
}

func okFiles() map[string]string {
	out := map[string]string{}
	for p, body := range baseTree() {
		if name, ok := strings.CutPrefix(p, ".github/workflows/"); ok {
			out[name] = body
		}
	}
	return out
}

func Test_workflowsAt(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	sha := r.commit(baseTree())
	w := workflowsAt(okTools().deps(), r.dir, sha)
	f, err := w.get("deploy-gate-admin.yaml")
	require.NoError(t, err)
	assert.True(t, f.hasJob("deploy-source-check-admin"))
	_, err = w.get("none.yaml")
	assert.Error(t, err)
}

func Test_workflows_get(t *testing.T) {
	t.Parallel()
	calls := 0
	w := &workflows{read: func(name string) (string, error) {
		calls++
		if name == "bad.yaml" {
			return "jobs: [", nil
		}
		return okFiles()[name], nil
	}, cache: map[string]wfResult{}}
	_, err := w.get("deploy-gate-admin.yaml")
	require.NoError(t, err)
	_, err = w.get("deploy-gate-admin.yaml")
	require.NoError(t, err)
	assert.Equal(t, 1, calls)
	_, err = w.get("bad.yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "読めません")
}

func Test_wfFile_hasJob(t *testing.T) {
	t.Parallel()
	f := wfFile{Jobs: map[string]wfJob{"a": {}, "b": {Name: "B"}}}
	assert.True(t, f.hasJob("a"))
	assert.True(t, f.hasJob("B"))
	assert.False(t, f.hasJob("b"))
}

func Test_contractReasons(t *testing.T) {
	t.Parallel()
	bins := map[string]string{"promotion-order": "promotion-order", "promotion-lock": "promotion-lock"}

	t.Run("両方の契約が merge の木に在れば理由なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, contractReasons(okTools().deps(), t.TempDir(), bins, wfOf(okFiles())))
	})

	for name, c := range map[string]struct {
		r    result
		want string
	}{
		"入口を持たない古い道具": {r: result{out: "❌ promotion-lock: GH_TOKEN がありません\n", code: 2}, want: "contract の入口を持ちません"},
		"失敗":          {r: result{out: "boom\n", code: 2}, want: "contract が失敗しました: boom"},
		"契約の行が0件":     {r: result{out: "promotion-lock: verdict accept\n"}, want: "契約の行を1つも出しません"},
	} {
		t.Run(name+"は理由にする", func(t *testing.T) {
			t.Parallel()
			f := okTools()
			f.outputs["promotion-lock contract"] = c.r
			got := contractReasons(f.deps(), t.TempDir(), bins, wfOf(okFiles()))
			require.Len(t, got, 1)
			assert.Contains(t, got[0], c.want)
		})
	}
}

func Test_contractLines(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"a b", "c"}, contractLines("x: contract a b\nx: verdict accept\ny: contract z\nx: contract c\n", "x"))
	assert.Empty(t, contractLines("x: verdict accept\n", "x"))
}

func Test_orderReasons(t *testing.T) {
	t.Parallel()
	lines := contractLines(orderOK, "promotion-order")
	assert.Empty(t, orderReasons(lines, wfOf(okFiles())))

	renamed := okFiles()
	renamed["terraform-apply-dev.yaml"] = strings.ReplaceAll(renamed["terraform-apply-dev.yaml"], "apply-dev-workload", "apply-dev-wl")
	got := orderReasons(lines, wfOf(renamed))
	require.Len(t, got, 1)
	assert.Contains(t, got[0], "受付が探す job apply-dev-workload がありません")

	missing := okFiles()
	delete(missing, "terraform-apply-dev.yaml")
	assert.Len(t, orderReasons(lines, wfOf(missing)), 2)
	assert.Contains(t, orderReasons([]string{"a b c"}, wfOf(okFiles()))[0], "読めません")
}

func Test_lockReasons(t *testing.T) {
	t.Parallel()
	lines := contractLines(lockOK, "promotion-lock")

	t.Run("契約のすべてが merge の木に在れば理由なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, lockReasons(lines, wfOf(okFiles())))
	})

	edit := func(file, old, repl string) map[string]string {
		f := okFiles()
		require.Contains(t, f[file], old)
		f[file] = strings.Replace(f[file], old, repl, 1)
		return f
	}
	for name, c := range map[string]struct {
		files map[string]string
		want  string
	}{
		"gate の job の改名":      {files: edit("deploy-gate-admin.yaml", "deploy-source-check-admin:", "dsc-admin:"), want: "job deploy-source-check-admin がありません"},
		"run-name の項目の順の入れ替え": {files: edit("admin-recovery-approve.yaml", "base=${{ inputs.base }} pr=${{ inputs.pr }}", "pr=${{ inputs.pr }} base=${{ inputs.base }}"), want: "run-name"},
		"artifact の名前の接尾辞の変更": {files: edit("deploy-gate-admin.yaml", "promotion-lock-${{ github.run_attempt }}", "promotion-lock-${{ github.run_id }}"), want: "upload の step がありません"},
		"artifact のファイルの改名":   {files: edit("deploy-gate-admin.yaml", "promotion-lock/promotion-lock.json", "promotion-lock/lock.json"), want: "upload の step がありません"},
		"受付の書かない output を読む":  {files: edit("deploy-gate-admin.yaml", "outputs.mode", "outputs.kind"), want: "output kind"},
		"受付の step に id が無い":   {files: edit("deploy-gate-admin.yaml", "      - id: promotion-lock\n        run:", "      - run:"), want: "0 件です"},
	} {
		t.Run(name+"は理由にする", func(t *testing.T) {
			t.Parallel()
			got := lockReasons(lines, wfOf(c.files))
			require.Len(t, got, 1, got)
			assert.Contains(t, got[0], c.want)
		})
	}

	t.Run("読めない行と知らない種類と片方だけの artifact は理由にする", func(t *testing.T) {
		t.Parallel()
		got := lockReasons([]string{"job", "x deploy-gate-admin.yaml v", "artifact-file deploy-gate-admin.yaml promotion-lock.json"}, wfOf(okFiles()))
		require.Len(t, got, 3, got)
		assert.Contains(t, got[0], "読めません")
		assert.Contains(t, got[1], "知りません")
		assert.Contains(t, got[2], "片方しか持ちません")
	})
}

func Test_wfFile_uploads(t *testing.T) {
	t.Parallel()
	f, err := wfOf(okFiles()).get("deploy-gate-admin.yaml")
	require.NoError(t, err)
	assert.True(t, f.uploads("promotion-lock-${{ github.run_attempt }}", "promotion-lock.json"))
	assert.False(t, f.uploads("promotion-lock-${{ github.run_attempt }}", "other.json"))
	assert.False(t, f.uploads("x", "promotion-lock.json"))
}

func Test_wfFile_outputReasons(t *testing.T) {
	t.Parallel()
	f, err := wfOf(okFiles()).get("deploy-gate-admin.yaml")
	require.NoError(t, err)
	assert.Empty(t, f.outputReasons("g", []string{"pr", "mode"}))
	got := f.outputReasons("g", []string{"pr"})
	require.Len(t, got, 1)
	assert.Contains(t, got[0], "output mode")
	assert.Contains(t, wfFile{}.outputReasons("g", nil)[0], "0 件です")
}
