package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_declaredFormat(t *testing.T) {
	t.Parallel()

	t.Run("宣言の provider_format_version を返す", func(t *testing.T) {
		t.Parallel()
		got, err := declaredFormat([]byte(`{"policy_plan":{"provider_format_version":"1.0"}}`))
		require.NoError(t, err)
		assert.Equal(t, "1.0", got)
	})

	t.Run("宣言に無ければ印を返す", func(t *testing.T) {
		t.Parallel()
		got, err := declaredFormat([]byte(`{"policy_plan":{}}`))
		require.NoError(t, err)
		assert.Equal(t, undeclared, got)
	})

	t.Run("JSON でなければ errRead", func(t *testing.T) {
		t.Parallel()
		_, err := declaredFormat([]byte("x"))
		require.ErrorIs(t, err, errRead)
	})
}

func Test_extractPlan(t *testing.T) {
	t.Parallel()

	t.Run("test_plan を1件取り出し、provider_schemas を除く", func(t *testing.T) {
		t.Parallel()
		got, err := extractPlan("a", []byte(`{"type":"other"}`+"\n"+planOK), "1.0")
		require.NoError(t, err)
		assert.JSONEq(t, `{"format_version":"1.2","provider_format_version":"1.0","resource_changes":[]}`, string(got))
	})

	for name, c := range map[string]struct {
		jsonl, want, msg string
	}{
		"test_plan が2件":                      {planOK + planOK, "1.0", "a: test_plan が 2 件です（1件を期待）"},
		"test_plan が0件":                      {`{"type":"other"}` + "\n", "1.0", "a: test_plan が 0 件です"},
		"provider_format_version が違う":        {planOK, "0.0", "test_plan の provider_format_version が 1.0 で、宣言の 0.0 ではありません"},
		"宣言に provider_format_version が無い":    {planOK, undeclared, "宣言の （宣言に無い） ではありません"},
		"plan に provider_format_version が無い": {`{"type":"test_plan","test_plan":{}}` + "\n", "1.0", "が （無い） で"},
		"JSON でない行":                          {"not json\n", "1.0", "terraform test の出力を解釈できません"},
	} {
		t.Run(name+"は errFailed", func(t *testing.T) {
			t.Parallel()
			_, err := extractPlan("a", []byte(c.jsonl), c.want)
			require.ErrorIs(t, err, errFailed)
			assert.Contains(t, err.Error(), c.msg)
		})
	}
}

func Test_extractAll(t *testing.T) {
	t.Parallel()

	t.Run("各 root の入力を書き、件数を返す", func(t *testing.T) {
		t.Parallel()
		out := tree(t, map[string]string{"runs/a.jsonl": planOK})
		require.NoError(t, writeText(filepath.Join(out, "plans.txt"), filepath.Join(out, "runs", "a.jsonl")+"\n"))
		n, err := extractAll(out, "1.0", &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.FileExists(t, filepath.Join(out, "inputs", "a.json"))
	})

	t.Run("落ちた root を最後まで見てから名指す", func(t *testing.T) {
		t.Parallel()
		out := tree(t, map[string]string{"runs/a.jsonl": planOK + planOK, "runs/b.jsonl": planOK})
		require.NoError(t, writeText(filepath.Join(out, "plans.txt"), filepath.Join(out, "runs", "a.jsonl")+"\n"+filepath.Join(out, "runs", "b.jsonl")+"\n"))
		var w bytes.Buffer
		n, err := extractAll(out, "1.0", &w)
		require.ErrorIs(t, err, errFailed)
		assert.Equal(t, 1, n)
		assert.Contains(t, w.String(), "❌ tf-policy が落ちたディレクトリ: a")
		assert.FileExists(t, filepath.Join(out, "inputs", "b.json"))
	})

	t.Run("一覧が空なら errNoInput", func(t *testing.T) {
		t.Parallel()
		out := tree(t, map[string]string{"plans.txt": ""})
		_, err := extractAll(out, "1.0", &bytes.Buffer{})
		require.ErrorIs(t, err, errNoInput)
	})

	t.Run("一覧の jsonl が無ければ errRead", func(t *testing.T) {
		t.Parallel()
		out := tree(t, map[string]string{"plans.txt": "/no/such.jsonl\n"})
		_, err := extractAll(out, "1.0", &bytes.Buffer{})
		require.ErrorIs(t, err, errRead)
	})

	t.Run("一覧が無ければ errRead", func(t *testing.T) {
		t.Parallel()
		_, err := extractAll(t.TempDir(), "1.0", &bytes.Buffer{})
		require.ErrorIs(t, err, errRead)
	})

}

func ruleTree(t *testing.T) string {
	t.Helper()
	return tree(t, map[string]string{
		"a.rego":     "package plan.a\n\ndeny contains \"a\" if false\n",
		"env_x.rego": "package plan.env_x\n\ndeny contains \"x\" if false\n\ndeny contains \"y\" if false\n",
	})
}

func extractOut(t *testing.T, envFiles map[string]string) string {
	t.Helper()
	files := map[string]string{"runs/a.jsonl": planOK}
	for k, v := range envFiles {
		files[k] = v
	}
	out := tree(t, files)
	require.NoError(t, writeText(filepath.Join(out, "plans.txt"), filepath.Join(out, "runs", "a.jsonl")+"\n"))
	return out
}

func Test_extractEnv(t *testing.T) {
	t.Parallel()

	decl := map[string]envMockRoot{"env-x": {Dir: "env/x", Namespaces: []string{"plan.env_x"}}}

	two := map[string]envMockRoot{"env-s": {Dir: "env/s", Namespaces: []string{"plan.env_x"}}, "env-l": {Dir: "env/l", Namespaces: []string{"plan.env_x"}}}
	twoOut := func(t *testing.T, names ...string) string {
		t.Helper()
		out := extractOut(t, map[string]string{"env/runs/env-s.jsonl": planOK, "env/runs/env-l.jsonl": planOK, "env/runs/env-u.jsonl": planOK})
		var lines []string
		for _, n := range names {
			lines = append(lines, filepath.Join(out, "env", "runs", n+".jsonl"))
		}
		require.NoError(t, writeText(filepath.Join(out, "env", "plans.txt"), joinLines(lines)))
		return out
	}

	t.Run("2つの root がそろえば、両方の入力を書く", func(t *testing.T) {
		t.Parallel()
		out := twoOut(t, "env-s", "env-l")
		n, err := extractEnv(out, "1.0", two, &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, 2, n)
		assert.FileExists(t, filepath.Join(out, "env", "inputs", "env-s.json"))
		assert.FileExists(t, filepath.Join(out, "env", "inputs", "env-l.json"))
	})

	for name, c := range map[string]struct {
		names []string
		want  string
	}{
		"送り手だけが欠ける":              {[]string{"env-l"}, "env-s（一覧に 0 件）"},
		"受け手だけが欠ける":              {[]string{"env-s"}, "env-l（一覧に 0 件）"},
		"片方が重なり、もう片方が欠ける（件数は合う）": {[]string{"env-s", "env-s"}, "env-l（一覧に 0 件）"},
		"そろったうえに宣言に無い行がある":       {[]string{"env-s", "env-l", "env-u"}, "env-u.jsonl（宣言の root の、この起動の出力ではない）"},
	} {
		t.Run(name+"なら、入力を書かずに errFailed", func(t *testing.T) {
			t.Parallel()
			out := twoOut(t, c.names...)
			_, err := extractEnv(out, "1.0", two, &bytes.Buffer{})
			require.ErrorIs(t, err, errFailed)
			assert.Contains(t, err.Error(), c.want)
			assert.NoDirExists(t, filepath.Join(out, "env", "inputs"))
		})
	}

	t.Run("宣言の root の入力を env/inputs に書き、件数を返す", func(t *testing.T) {
		t.Parallel()
		out := extractOut(t, map[string]string{"env/runs/env-x.jsonl": planOK})
		require.NoError(t, writeText(filepath.Join(out, "env", "plans.txt"), filepath.Join(out, "env", "runs", "env-x.jsonl")+"\n"))
		n, err := extractEnv(out, "1.0", decl, &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.FileExists(t, filepath.Join(out, "env", "inputs", "env-x.json"))
	})

	t.Run("plan が落ちて一覧から外れた root を名指して errFailed", func(t *testing.T) {
		t.Parallel()
		out := extractOut(t, map[string]string{"env/plans.txt": ""})
		_, err := extractEnv(out, "1.0", decl, &bytes.Buffer{})
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "（env-x（一覧に 0 件））")
	})

	t.Run("宣言に無い root の入力だけがあれば errFailed", func(t *testing.T) {
		t.Parallel()
		out := extractOut(t, map[string]string{"env/runs/env-y.jsonl": planOK})
		require.NoError(t, writeText(filepath.Join(out, "env", "plans.txt"), filepath.Join(out, "env", "runs", "env-y.jsonl")+"\n"))
		_, err := extractEnv(out, "1.0", decl, &bytes.Buffer{})
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "env-x（一覧に 0 件）")
	})

	t.Run("一覧の行が別の実行の出力を指せば、入力を書かずに errFailed", func(t *testing.T) {
		t.Parallel()
		out := extractOut(t, nil)
		other := tree(t, map[string]string{"env/runs/env-x.jsonl": planOK})
		require.NoError(t, writeText(filepath.Join(out, "env", "plans.txt"), filepath.Join(other, "env", "runs", "env-x.jsonl")+"\n"))
		_, err := extractEnv(out, "1.0", decl, &bytes.Buffer{})
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "（宣言の root の、この起動の出力ではない）")
		assert.NoFileExists(t, filepath.Join(out, "env", "inputs", "env-x.json"))
	})

	t.Run("一覧の行が別の実行の出力を指す symlink なら、入力を書かずに errFailed", func(t *testing.T) {
		t.Parallel()
		out := extractOut(t, nil)
		other := tree(t, map[string]string{"env-x.jsonl": planOK})
		p := filepath.Join(out, "env", "runs", "env-x.jsonl")
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.Symlink(filepath.Join(other, "env-x.jsonl"), p))
		require.NoError(t, writeText(filepath.Join(out, "env", "plans.txt"), p+"\n"))
		_, err := extractEnv(out, "1.0", decl, &bytes.Buffer{})
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "（宣言の root の、この起動の出力ではない）")
		assert.NoFileExists(t, filepath.Join(out, "env", "inputs", "env-x.json"))
	})

	t.Run("一覧に同じ root が2度あれば errFailed", func(t *testing.T) {
		t.Parallel()
		out := extractOut(t, map[string]string{"env/runs/env-x.jsonl": planOK})
		p := filepath.Join(out, "env", "runs", "env-x.jsonl")
		require.NoError(t, writeText(filepath.Join(out, "env", "plans.txt"), p+"\n"+p+"\n"))
		_, err := extractEnv(out, "1.0", decl, &bytes.Buffer{})
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "env-x（一覧に 2 件）")
	})

	t.Run("入力の置き場に宣言に無い入力が残っていれば errFailed", func(t *testing.T) {
		t.Parallel()
		out := extractOut(t, map[string]string{"env/runs/env-x.jsonl": planOK, "env/inputs/env-old.json": "{}"})
		require.NoError(t, writeText(filepath.Join(out, "env", "plans.txt"), filepath.Join(out, "env", "runs", "env-x.jsonl")+"\n"))
		_, err := extractEnv(out, "1.0", decl, &bytes.Buffer{})
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "env-old.json（入力の置き場に残った、宣言に無い入力）")
	})

	t.Run("test_plan を取り出せない root は errFailed", func(t *testing.T) {
		t.Parallel()
		out := extractOut(t, map[string]string{"env/runs/env-x.jsonl": planOK + planOK})
		require.NoError(t, writeText(filepath.Join(out, "env", "plans.txt"), filepath.Join(out, "env", "runs", "env-x.jsonl")+"\n"))
		_, err := extractEnv(out, "1.0", decl, &bytes.Buffer{})
		require.ErrorIs(t, err, errFailed)
		assert.NoFileExists(t, filepath.Join(out, "env", "inputs", "env-x.json"))
	})

	t.Run("env の一覧が無ければ errRead", func(t *testing.T) {
		t.Parallel()
		_, err := extractEnv(extractOut(t, nil), "1.0", decl, &bytes.Buffer{})
		require.ErrorIs(t, err, errRead)
	})
}

func Test_writeNamespaces(t *testing.T) {
	t.Parallel()

	t.Run("reference には env の package を除いた package を、env には env の package を書く", func(t *testing.T) {
		t.Parallel()
		out := tree(t, map[string]string{"env/.keep": ""})
		require.NoError(t, writeNamespaces(out, ruleTree(t), map[string]envMockRoot{"env-x": {Namespaces: []string{"plan.env_x"}}, "env-y": {Namespaces: []string{"plan.env_x"}}}))
		assert.Equal(t, "plan.a\n", readText(t, filepath.Join(out, "namespaces.txt")))
		assert.Equal(t, "plan.env_x\n", readText(t, filepath.Join(out, "env", "namespaces.txt")))
	})

	t.Run("env の package が規則を持たなければ errFailed", func(t *testing.T) {
		t.Parallel()
		out := tree(t, map[string]string{"env/.keep": ""})
		err := writeNamespaces(out, ruleTree(t), map[string]envMockRoot{"env-x": {Namespaces: []string{"plan.env_none"}}})
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "plan.env_none に deny contains がありません")
		assert.NoFileExists(t, filepath.Join(out, "namespaces.txt"))
	})

	t.Run("接頭辞 plan.env_ の package がどの env の root にも掛からなければ errFailed", func(t *testing.T) {
		t.Parallel()
		out := tree(t, map[string]string{"env/.keep": ""})
		orphan := tree(t, map[string]string{
			"a.rego": "package plan.a\n\ndeny contains \"a\" if false\n", "env_x.rego": "package plan.env_x\n\ndeny contains \"x\" if false\n",
			"env_y.rego": "package plan.env_y\n\ndeny contains \"y\" if false\n",
		})
		err := writeNamespaces(out, orphan, map[string]envMockRoot{"env-x": {Namespaces: []string{"plan.env_x"}}})
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "plan.env_y はどの env の root にも掛かりません")
	})

	t.Run("reference に掛ける package が0件なら errFailed", func(t *testing.T) {
		t.Parallel()
		out := tree(t, map[string]string{"env/.keep": ""})
		only := tree(t, map[string]string{"env_x.rego": "package plan.env_x\n\ndeny contains \"x\" if false\n"})
		require.ErrorIs(t, writeNamespaces(out, only, map[string]envMockRoot{"env-x": {Namespaces: []string{"plan.env_x"}}}), errFailed)
	})

	t.Run("Policy の木を読めなければ errRead", func(t *testing.T) {
		t.Parallel()
		out := tree(t, map[string]string{"env/.keep": ""})
		require.ErrorIs(t, writeNamespaces(out, filepath.Join(t.TempDir(), "none"), map[string]envMockRoot{"env-x": {Namespaces: []string{"plan.env_x"}}}), errRead)
	})
}

func Test_runExtract(t *testing.T) {
	t.Parallel()

	decl := `{"policy_plan":{"provider_format_version":"1.0","env_mock_roots":{"env-x":{"dir":"env/x","namespaces":["plan.env_x"]}}}}`
	okOut := func(t *testing.T) string {
		t.Helper()
		out := extractOut(t, map[string]string{"env/runs/env-x.jsonl": planOK, "decl.json": decl})
		require.NoError(t, writeText(filepath.Join(out, "env", "plans.txt"), filepath.Join(out, "env", "runs", "env-x.jsonl")+"\n"))
		return out
	}

	t.Run("宣言の版で reference と env の入力を取り出し、掛ける package の一覧を書き、件数を出す", func(t *testing.T) {
		t.Parallel()
		out := okOut(t)
		var w bytes.Buffer
		require.NoError(t, runExtract([]string{"-out", out, "-decl", filepath.Join(out, "decl.json"), "-policy", ruleTree(t)}, &w))
		assert.Equal(t, "✅ Policy の入力 1 件（reference の root ごとの plan）と、env の root の入力 1 件\n", w.String())
		assert.Equal(t, "plan.a\n", readText(t, filepath.Join(out, "namespaces.txt")))
		assert.Equal(t, "plan.env_x\n", readText(t, filepath.Join(out, "env", "namespaces.txt")))
	})

	t.Run("reference と env の両方で落ちれば、両方を見てから errFailed で、一覧を書かない", func(t *testing.T) {
		t.Parallel()
		out := tree(t, map[string]string{"runs/a.jsonl": planOK + planOK, "env/plans.txt": "", "decl.json": decl})
		require.NoError(t, writeText(filepath.Join(out, "plans.txt"), filepath.Join(out, "runs", "a.jsonl")+"\n"))
		var w bytes.Buffer
		err := runExtract([]string{"-out", out, "-decl", filepath.Join(out, "decl.json"), "-policy", ruleTree(t)}, &w)
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, w.String(), "❌ tf-policy が落ちたディレクトリ: a")
		assert.Contains(t, err.Error(), "env-x（一覧に 0 件）")
		assert.NoFileExists(t, filepath.Join(out, "namespaces.txt"))
	})

	t.Run("env だけがそろい reference が落ちれば、errFailed で一覧も成功の要約も書かない", func(t *testing.T) {
		t.Parallel()
		out := okOut(t)
		require.NoError(t, writeText(filepath.Join(out, "runs", "a.jsonl"), planOK+planOK))
		var w bytes.Buffer
		require.ErrorIs(t, runExtract([]string{"-out", out, "-decl", filepath.Join(out, "decl.json"), "-policy", ruleTree(t)}, &w), errFailed)
		assert.NoFileExists(t, filepath.Join(out, "namespaces.txt"))
		assert.NoFileExists(t, filepath.Join(out, "env", "namespaces.txt"))
		assert.NotContains(t, w.String(), "✅")
	})

	t.Run("reference だけがそろい env が落ちれば、errFailed で一覧も成功の要約も書かない", func(t *testing.T) {
		t.Parallel()
		out := okOut(t)
		require.NoError(t, writeText(filepath.Join(out, "env", "plans.txt"), ""))
		var w bytes.Buffer
		require.ErrorIs(t, runExtract([]string{"-out", out, "-decl", filepath.Join(out, "decl.json"), "-policy", ruleTree(t)}, &w), errFailed)
		assert.NoFileExists(t, filepath.Join(out, "namespaces.txt"))
		assert.NoFileExists(t, filepath.Join(out, "env", "namespaces.txt"))
		assert.NotContains(t, w.String(), "✅")
	})

	for name, files := range map[string]map[string]string{
		"宣言に無い plan.env_ の package が木にある": {
			"a.rego": "package plan.a\n\ndeny contains \"a\" if false\n", "env_x.rego": "package plan.env_x\n\ndeny contains \"x\" if false\n",
			"env_z.rego": "package plan.env_z\n\ndeny contains \"z\" if false\n",
		},
		"reference に掛ける package が0件": {"env_x.rego": "package plan.env_x\n\ndeny contains \"x\" if false\n"},
	} {
		t.Run(name+"なら、入力がそろっても errFailed で一覧も成功の要約も書かない", func(t *testing.T) {
			t.Parallel()
			out := okOut(t)
			var w bytes.Buffer
			require.ErrorIs(t, runExtract([]string{"-out", out, "-decl", filepath.Join(out, "decl.json"), "-policy", tree(t, files)}, &w), errFailed)
			assert.NoFileExists(t, filepath.Join(out, "namespaces.txt"))
			assert.NoFileExists(t, filepath.Join(out, "env", "namespaces.txt"))
			assert.NotContains(t, w.String(), "✅")
		})
	}

	t.Run("宣言に env_mock_roots が無ければ errFailed", func(t *testing.T) {
		t.Parallel()
		out := okOut(t)
		require.NoError(t, writeText(filepath.Join(out, "decl.json"), `{"policy_plan":{"provider_format_version":"1.0"}}`))
		require.ErrorIs(t, runExtract([]string{"-out", out, "-decl", filepath.Join(out, "decl.json"), "-policy", ruleTree(t)}, &bytes.Buffer{}), errFailed)
	})

	t.Run("宣言を読めなければ errRead", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, runExtract([]string{"-out", t.TempDir(), "-decl", filepath.Join(t.TempDir(), "none"), "-policy", "p"}, &bytes.Buffer{}), errRead)
	})

	t.Run("宣言が JSON でなければ errRead", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{"decl.json": "x"})
		require.ErrorIs(t, runExtract([]string{"-out", dir, "-decl", filepath.Join(dir, "decl.json"), "-policy", "p"}, &bytes.Buffer{}), errRead)
	})

	t.Run("引数の誤りは errUsage", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, runExtract([]string{"-out", "o"}, &bytes.Buffer{}), errUsage)
		require.ErrorIs(t, runExtract([]string{"-out", "o", "-decl", "d.json"}, &bytes.Buffer{}), errUsage, "-policy が無い")
	})
}

func Test_referenceNamespaces(t *testing.T) {
	t.Parallel()

	t.Run("plan.env_ で始まらない package を辞書順に返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"plan.a", "plan.input", "plan.z"}, referenceNamespaces(map[string]int{"plan.z": 1, "plan.env_x": 2, "plan.a": 1, "plan.input": 3}))
	})
}

func Test_extractList(t *testing.T) {
	t.Parallel()

	t.Run("渡した一覧の入力だけを書き、落ちた root を名指して errFailed", func(t *testing.T) {
		t.Parallel()
		out := tree(t, map[string]string{"runs/a.jsonl": planOK, "runs/b.jsonl": planOK + planOK})
		var w bytes.Buffer
		n, err := extractList(out, []string{filepath.Join(out, "runs", "a.jsonl"), filepath.Join(out, "runs", "b.jsonl")}, "1.0", &w)
		require.ErrorIs(t, err, errFailed)
		assert.Equal(t, 1, n)
		assert.FileExists(t, filepath.Join(out, "inputs", "a.json"))
		assert.Contains(t, w.String(), "❌ tf-policy が落ちたディレクトリ: b")
	})

	t.Run("一覧に無い jsonl は取り出さず、一覧の入力の中身を書く", func(t *testing.T) {
		t.Parallel()
		out := tree(t, map[string]string{"runs/a.jsonl": planOK, "runs/b.jsonl": planOK})
		n, err := extractList(out, []string{filepath.Join(out, "runs", "a.jsonl")}, "1.0", &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.JSONEq(t, `{"format_version":"1.2","provider_format_version":"1.0","resource_changes":[]}`, readText(t, filepath.Join(out, "inputs", "a.json")))
		assert.NoFileExists(t, filepath.Join(out, "inputs", "b.json"))
	})

	t.Run("一覧が空なら errNoInput", func(t *testing.T) {
		t.Parallel()
		_, err := extractList(t.TempDir(), nil, "1.0", &bytes.Buffer{})
		require.ErrorIs(t, err, errNoInput)
	})
}

func Test_regularFile(t *testing.T) {
	t.Parallel()

	t.Run("symlink でない通常のファイルだけを真と読む", func(t *testing.T) {
		t.Parallel()
		base := tree(t, map[string]string{"f": "", "d/x": ""})
		require.NoError(t, os.Symlink(filepath.Join(base, "f"), filepath.Join(base, "link")))
		assert.True(t, regularFile(filepath.Join(base, "f")))
		assert.False(t, regularFile(filepath.Join(base, "link")))
		assert.False(t, regularFile(filepath.Join(base, "d")))
		assert.False(t, regularFile(filepath.Join(base, "none")))
	})
}

func Test_listedEnvProblems(t *testing.T) {
	t.Parallel()

	decl := map[string]envMockRoot{"env-a": {Dir: "env/a"}, "env-b": {Dir: "env/b"}}

	t.Run("宣言の root がこの起動の出力でちょうど1行ずつなら何も名指さない", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{"runs/env-a.jsonl": "", "runs/env-b.jsonl": ""})
		listed := []string{filepath.Join(dir, "runs", "env-a.jsonl"), filepath.Join(dir, "runs", "env-b.jsonl")}
		assert.Empty(t, listedEnvProblems(dir, listed, decl))
	})

	t.Run("宣言に無い行・別の置き場の行と、1行ずつでない root を、その順に名指す", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{"runs/env-a.jsonl": "", "runs/env-u.jsonl": "", "other/env-b.jsonl": ""})
		a := filepath.Join(dir, "runs", "env-a.jsonl")
		u := filepath.Join(dir, "runs", "env-u.jsonl")
		other := filepath.Join(dir, "other", "env-b.jsonl")
		got := listedEnvProblems(dir, []string{a, a, u, other}, decl)
		assert.Equal(t, []string{
			u + "（宣言の root の、この起動の出力ではない）",
			other + "（宣言の root の、この起動の出力ではない）",
			"env-a（一覧に 2 件）",
			"env-b（一覧に 0 件）",
		}, got)
	})

	t.Run("通常のファイルでない行を名指す", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{"runs/x": "", "runs/env-b.jsonl": ""})
		a := filepath.Join(dir, "runs", "env-a.jsonl")
		require.NoError(t, os.Symlink(filepath.Join(dir, "runs", "x"), a))
		got := listedEnvProblems(dir, []string{a, filepath.Join(dir, "runs", "env-b.jsonl")}, decl)
		assert.Equal(t, []string{a + "（宣言の root の、この起動の出力ではない）", "env-a（一覧に 0 件）"}, got)
	})
}

func Test_strayEnvInputs(t *testing.T) {
	t.Parallel()

	decl := map[string]envMockRoot{"env-a": {Dir: "env/a"}}

	t.Run("宣言に無い root の .json だけを名指す", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{"inputs/env-a.json": "", "inputs/env-u.json": "", "inputs/note.txt": ""})
		got, err := strayEnvInputs(dir, decl)
		require.NoError(t, err)
		assert.Equal(t, []string{"env-u.json（入力の置き場に残った、宣言に無い入力）"}, got)
	})

	t.Run("置き場が無ければ空", func(t *testing.T) {
		t.Parallel()
		got, err := strayEnvInputs(t.TempDir(), decl)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("置き場を読めなければ errRead", func(t *testing.T) {
		t.Parallel()
		dir := tree(t, map[string]string{"inputs": ""})
		_, err := strayEnvInputs(dir, decl)
		require.ErrorIs(t, err, errRead)
	})
}
