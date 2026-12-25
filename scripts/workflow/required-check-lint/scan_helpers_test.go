package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"scripts/lib/harden"
)

func Test_uploadSites(t *testing.T) {
	t.Parallel()

	src := "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: make x\n" + scanUploadStep +
		"  b:\n    uses: ./.github/workflows/x.yaml\n  c:\n    runs-on: x\n    steps:\n      - uses: ./.github/actions/up\n      - uses: ./.github/actions/other\n"
	got := uploadSites(parsed(t, "wf/x.yaml", src), map[string]bool{".github/actions/up": true})
	require.Len(t, got, 2)
	assert.Equal(t, "a", got[0].job.id)
	_, u := lookup(got[0].step, "uses")
	assert.Contains(t, u.Value, uploadSarifAction)
	assert.Equal(t, "c", got[1].job.id)
	_, u = lookup(got[1].step, "uses")
	assert.Equal(t, "./.github/actions/up", u.Value)
	assert.Empty(t, uploadSites(parsed(t, "wf/y.yaml", "on: push\njobs:\n  a:\n    runs-on: x\n    steps:\n      - run: make x\n"), nil))
}

func Test_uploadsVia(t *testing.T) {
	t.Parallel()

	actions := map[string]bool{".github/actions/up": true}
	for uses, want := range map[string]bool{
		"github/codeql-action/upload-sarif@0123456789abcdef0123456789abcdef01234567": true,
		"GitHub/CodeQL-Action/Upload-SARIF@v4":                                       true,
		"github/codeql-action/analyze@v4":                                            false,
		"someone/upload-sarif@v1":                                                    false,
		"./.github/actions/up":                                                       true,
		"./.github/actions/up/":                                                      true,
		"./.github/actions/other":                                                    false,
		"./github/codeql-action/upload-sarif":                                        false,
	} {
		assert.Equal(t, want, uploadsVia(uses, actions), uses)
	}
}

func Test_uploadingWorkflows(t *testing.T) {
	t.Parallel()

	docs, _ := scanDocs(t, map[string]string{
		"tool.yaml":  scanTool("  workflow_call:\n", "", scanUploadStep),
		"mid.yaml":   "on:\n  workflow_call:\njobs:\n  m:\n    uses: ./.github/workflows/tool.yaml\n",
		"top.yaml":   "on:\n  workflow_call:\njobs:\n  t:\n    uses: ./.github/workflows/mid.yaml\n",
		"other.yaml": "on:\n  workflow_call:\njobs:\n  o:\n    uses: ./.github/workflows/none.yaml\n",
	})
	got := uploadingWorkflows(docs, map[string][]uploadSite{"tool.yaml": {{}}})
	assert.Equal(t, map[string]bool{"tool.yaml": true, "mid.yaml": true, "top.yaml": true}, got)
	assert.Empty(t, uploadingWorkflows(docs, nil))
}

func Test_grantsSecurityEvents(t *testing.T) {
	t.Parallel()

	node := func(src string) *yaml.Node {
		if src == "" {
			return nil
		}
		return yamlNode(t, src)
	}
	for name, c := range map[string]struct {
		job, top string
		want     bool
	}{
		"job が write":              {job: "security-events: write", want: true},
		"job が write-all":          {job: "write-all", want: true},
		"job が無く workflow が write": {top: "security-events: write", want: true},
		"job の read が workflow の write より先に効く": {job: "security-events: read", top: "security-events: write", want: false},
		"job が別の権限だけ":                          {job: "contents: read", top: "security-events: write", want: false},
		"job が read-all":                       {job: "read-all", want: false},
		"どちらも無い":                               {want: false},
		"値がスカラーでない":                            {job: "security-events: [write]", want: false},
	} {
		assert.Equal(t, c.want, grantsSecurityEvents(node(c.job), node(c.top)), name)
	}
}

func Test_uploadIfAllowed(t *testing.T) {
	t.Parallel()

	for cond, want := range map[string]bool{
		"always()":                    true,
		"${{ always() }}":             true,
		harden.Guard + " && always()": true,
		harden.Guard + " && always() && hashFiles('tmp/x/out/results.sarif') != ''": true,
		"hashFiles('a') != ''":                    true,
		"always() && github.event_name == 'push'": false,
		"github.workflow_ref != ''":               false,
		"${{ false }}":                            false,
		"false":                                   false,
		"always() || false":                       false,
		"!always()":                               false,
		"always() &&":                             false,
		"":                                        false,
		"hashFiles('a') == ''":                    false,
		"hashFiles('a', 'b') != ''":               false,
		"hashFiles(github.ref) != ''":             false,
		"success()":                               false,
	} {
		assert.Equal(t, want, uploadIfAllowed(&yaml.Node{Kind: yaml.ScalarNode, Value: cond}), cond)
	}
	assert.False(t, uploadIfAllowed(nil))
	assert.False(t, uploadIfAllowed(yamlNode(t, "[always()]")))
}

func Test_localActionKey(t *testing.T) {
	t.Parallel()

	for uses, want := range map[string]string{
		"./.github/actions/up":        ".github/actions/up",
		"./.github/actions/a/../b":    ".github/actions/b",
		"./.github/actions/nested/x/": ".github/actions/nested/x",
		"actions/checkout@v4":         "",
		"./.github/workflows/x.yaml":  "",
		".github/actions/up":          "",
		"docker://alpine:3":           "",
	} {
		got, ok := localActionKey(uses)
		assert.Equal(t, want, got, uses)
		assert.Equal(t, want != "", ok, uses)
	}
}

func Test_readUploadActions(t *testing.T) {
	t.Parallel()

	composite := func(uses ...string) string {
		var b strings.Builder
		b.WriteString("runs:\n  using: composite\n  steps:\n    - run: echo\n      shell: bash\n")
		for _, u := range uses {
			b.WriteString("    - uses: " + u + "\n")
		}
		return b.String()
	}

	t.Run("直接と入れ子の送信を数え、送らない action は数えない", func(t *testing.T) {
		t.Parallel()
		root := writeFixture(t, map[string]string{
			"wf/x.yaml":                    "on: push\n",
			"actions/up/action.yml":        composite("github/codeql-action/upload-sarif@v4"),
			"actions/wrap/action.yaml":     composite("./.github/actions/up"),
			"actions/wrap2/action.yaml":    composite("./.github/actions/wrap/"),
			"actions/nested/x/action.yaml": composite("./.github/actions/wrap2"),
			"actions/plain/action.yaml":    composite("actions/checkout@v4", "./.github/actions/plain2"),
			"actions/plain2/action.yaml":   composite(),
			"actions/js/action.yaml":       "runs:\n  using: node20\n  main: index.js\n",
			"actions/up/README.md":         "x",
		})
		got, err := readUploadActions(root + "/wf")
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{".github/actions/up": true, ".github/actions/wrap": true, ".github/actions/wrap2": true, ".github/actions/nested/x": true}, got.uploads)
		require.Contains(t, got.defs, ".github/actions/up")
		assert.Equal(t, root+"/actions/up/action.yml", got.defs[".github/actions/up"].file)
		assert.Len(t, got.defs[".github/actions/up"].steps, 2)
		assert.Len(t, got.defs, 7)
		assert.Empty(t, got.defs[".github/actions/js"].steps)
	})

	t.Run("actions/ が無ければ空で通す", func(t *testing.T) {
		t.Parallel()
		got, err := readUploadActions(writeFixture(t, map[string]string{"wf/x.yaml": "on: push\n"}) + "/wf")
		require.NoError(t, err)
		assert.Empty(t, got.uploads)
		assert.Empty(t, got.defs)
	})

	for name, c := range map[string]struct{ body, want string }{
		"YAML として読めない":     {"runs: [\n", "yaml: line"},
		"最上位が mapping でない": {"- a\n", "最上位が mapping ではありません"},
		"空のファイル":           {"", "最上位が mapping ではありません"},
	} {
		t.Run("定義が"+name+"なら errActions", func(t *testing.T) {
			t.Parallel()
			root := writeFixture(t, map[string]string{"wf/x.yaml": "on: push\n", "actions/bad/action.yaml": c.body})
			_, err := readUploadActions(root + "/wf")
			require.ErrorIs(t, err, errActions)
			assert.Contains(t, err.Error(), "bad")
			assert.Contains(t, err.Error(), c.want)
		})
	}
}

func Test_scheduledOnly(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		on   string
		want bool
	}{
		"schedule だけ":                         {on: "  schedule:\n    - cron: '0 0 * * 1'\n", want: true},
		"schedule と workflow_dispatch":        {on: "  schedule:\n    - cron: '0 0 * * 1'\n  workflow_dispatch:\n", want: true},
		"配列の記法の schedule と workflow_dispatch": {on: "[schedule, workflow_dispatch]\n", want: true},
		"workflow_dispatch だけ":                {on: "  workflow_dispatch:\n", want: false},
		"schedule と workflow_call":            {on: "  schedule:\n    - cron: '0 0 * * 1'\n  workflow_call:\n", want: false},
		"schedule と pull_request":             {on: "  schedule:\n    - cron: '0 0 * * 1'\n  pull_request:\n", want: false},
		"schedule と push":                     {on: "  schedule:\n    - cron: '0 0 * * 1'\n  push:\n", want: false},
		"schedule とほかのイベント":                   {on: "  schedule:\n    - cron: '0 0 * * 1'\n  merge_group:\n", want: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "on:\n" + c.on + "jobs:\n  x:\n    runs-on: x\n"
			if strings.HasPrefix(c.on, "[") {
				src = "on: " + c.on + "jobs:\n  x:\n    runs-on: x\n"
			}
			assert.Equal(t, c.want, scheduledOnly(parsed(t, "wf/x.yaml", src)))
		})
	}

	t.Run("最上位の on: が重なり、後の on: にほかのイベントがある workflow は対象から外さない", func(t *testing.T) {
		t.Parallel()
		d := parsed(t, "wf/x.yaml", "on:\n  schedule:\n    - cron: '0 0 * * 1'\non:\n  pull_request:\njobs:\n  x:\n    runs-on: x\n")
		require.Len(t, d.events, 1, "前提: 最初の on: だけが読まれる")
		assert.False(t, scheduledOnly(d))
	})

	t.Run("起動が1つも無い workflow は対象から外さない", func(t *testing.T) {
		t.Parallel()
		assert.False(t, scheduledOnly(wfDoc{}))
	})
}

func Test_onKeys(t *testing.T) {
	t.Parallel()

	mapping := func(t *testing.T, src string) *yaml.Node {
		t.Helper()
		var doc yaml.Node
		require.NoError(t, yaml.Unmarshal([]byte(src), &doc))
		return doc.Content[0]
	}

	t.Run("同じキーが重なれば、その数を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 2, onKeys(mapping(t, "on: a\njobs: b\non: c\n")))
	})
	t.Run("1つだけなら 1 を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 1, onKeys(mapping(t, "on: a\njobs: b\n")))
	})
	t.Run("入れ子のキーは数えない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 0, onKeys(mapping(t, "jobs:\n  on: a\n")))
	})
	t.Run("mapping でなければ 0 を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 0, onKeys(mapping(t, "- on\n")))
		assert.Equal(t, 0, onKeys(nil))
	})
}

func Test_pushCoversLines(t *testing.T) {
	t.Parallel()

	prefixes := []string{"release/", "hotfix/"}
	for name, c := range map[string]struct {
		on   string
		want bool
	}{
		"push の値が空":                 {on: "  push:\n", want: true},
		"push の配列の記法":               {on: "[push, workflow_call]\n", want: true},
		"branches が両方の線を含む":         {on: "  push:\n    branches:\n      - 'develop'\n      - 'release/**'\n      - 'hotfix/**'\n", want: true},
		"branches が ** を含む":         {on: "  push:\n    branches:\n      - '**'\n", want: true},
		"branches を持たず tags も持たない":  {on: "  push:\n    types: [x]\n", want: true},
		"push が無い":                  {on: "  workflow_call:\n", want: false},
		"branches が片方の線だけ":          {on: "  push:\n    branches:\n      - 'release/**'\n", want: false},
		"branches がデプロイブランチだけ":      {on: "  push:\n    branches:\n      - 'develop'\n", want: false},
		"線の pattern が深さを限る":         {on: "  push:\n    branches:\n      - 'release/*'\n      - 'hotfix/*'\n", want: false},
		"paths で絞る":                 {on: "  push:\n    branches:\n      - 'release/**'\n      - 'hotfix/**'\n    paths:\n      - 'x'\n", want: false},
		"paths-ignore で絞る":          {on: "  push:\n    paths-ignore:\n      - 'x'\n", want: false},
		"branches-ignore を持つ":       {on: "  push:\n    branches-ignore:\n      - 'x'\n", want: false},
		"tags だけを持つ":                {on: "  push:\n    tags:\n      - 'v*'\n", want: false},
		"tags-ignore だけを持つ":         {on: "  push:\n    tags-ignore:\n      - 'v*'\n", want: false},
		"branches に否定の pattern がある": {on: "  push:\n    branches:\n      - 'release/**'\n      - 'hotfix/**'\n      - '!release/x'\n", want: false},
		"branches が一覧でない":           {on: "  push:\n    branches: 'release/**'\n", want: false},
		"push の値がマッピングでも空でもない":      {on: "  push: x\n", want: false},
		"branches の要素がスカラーでない":      {on: "  push:\n    branches:\n      - [a]\n      - 'release/**'\n      - 'hotfix/**'\n", want: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := "on:\n" + c.on + "jobs:\n  x:\n    runs-on: x\n"
			if strings.HasPrefix(c.on, "[") {
				src = "on: " + c.on + "jobs:\n  x:\n    runs-on: x\n"
			}
			assert.Equal(t, c.want, pushCoversLines(parsed(t, "wf/x.yaml", src), prefixes))
		})
	}
}

func Test_lineGlobs(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"release/**", "hotfix/**"}, lineGlobs([]string{"release/", "hotfix/"}))
	assert.Empty(t, lineGlobs(nil))
}

func Test_sarifMismatch(t *testing.T) {
	t.Parallel()

	step := func(cond, with string) *yaml.Node {
		src := "uses: github/codeql-action/upload-sarif@v4\n"
		if cond != "" {
			src = "if: " + cond + "\n" + src
		}
		if with != "" {
			src += "with:\n  " + with + "\n"
		}
		return yamlNode(t, src)
	}
	for name, c := range map[string]struct {
		cond, with string
		bad        bool
		got, want  string
	}{
		"同じパス":                {cond: "always() && hashFiles('a/r.sarif') != ''", with: "sarif_file: a/r.sarif"},
		"整えると同じパス":            {cond: "hashFiles('./a//r.sarif') != ''", with: "sarif_file: a/r.sarif"},
		"違うパス":                {cond: "always() && hashFiles('a/typo.sarif') != ''", with: "sarif_file: a/r.sarif", bad: true, got: "a/typo.sarif", want: "a/r.sarif"},
		"${{ }} で囲んでも違うパス":    {cond: "${{ hashFiles('x') != '' }}", with: "sarif_file: y", bad: true, got: "x", want: "y"},
		"sarif_file が式":       {cond: "hashFiles('x') != ''", with: "sarif_file: ${{ env.F }}"},
		"sarif_file が無い":      {cond: "hashFiles('x') != ''", with: "category: c"},
		"with が無い":            {cond: "hashFiles('x') != ''"},
		"if: が無い":             {with: "sarif_file: y"},
		"hashFiles の項が無い":     {cond: "always()", with: "sarif_file: y"},
		"sarif_file がスカラーでない": {cond: "hashFiles('x') != ''", with: "sarif_file: [y]"},
	} {
		line, got, want, bad := sarifMismatch(step(c.cond, c.with))
		assert.Equal(t, c.bad, bad, name)
		assert.Equal(t, c.got, got, name)
		assert.Equal(t, c.want, want, name)
		if c.bad {
			assert.Equal(t, 1, line, name)
		}
	}
}

func Test_uploadPathFindings(t *testing.T) {
	t.Parallel()

	composite := "runs:\n  using: composite\n  steps:\n"
	acts := scanActions(t, map[string]string{
		"actions/up/action.yaml":    composite + "    - if: always() && hashFiles('a') != ''\n      uses: github/codeql-action/upload-sarif@v4\n      with:\n        sarif_file: b\n",
		"actions/mid/action.yaml":   composite + "    - if: github.event_name == 'push'\n      uses: ./.github/actions/up\n    - if: ${{ false }}\n      uses: actions/checkout@v4\n",
		"actions/top/action.yaml":   composite + "    - uses: ./.github/actions/mid\n    - uses: ./.github/actions/top\n",
		"actions/plain/action.yaml": composite + "    - if: ${{ false }}\n      uses: ./.github/actions/other\n",
	})
	var got []string
	add := func(file string, line int, format string, args ...any) {
		got = append(got, filepath.Base(filepath.Dir(file))+":"+strconv.Itoa(line)+" "+fmt.Sprintf(format, args...))
	}
	uploadPathFindings(".github/actions/top", acts, map[string]bool{}, add)
	require.Len(t, got, 2, got)
	assert.True(t, strings.HasPrefix(got[0], "mid:4 composite action `.github/actions/mid` の、SARIF の送信へ至る step の if:"), got[0])
	assert.True(t, strings.HasPrefix(got[1], "up:4 composite action `.github/actions/up` の SARIF を送る step の if: の hashFiles('a') が"), got[1])

	got = nil
	uploadPathFindings(".github/actions/plain", acts, map[string]bool{}, add)
	assert.Empty(t, got, "送信へ至らない step の if: は見ない")
	uploadPathFindings(".github/actions/missing", acts, map[string]bool{}, add)
	assert.Empty(t, got, "定義の無い action は何も返さない")
}

func Test_readActionDef(t *testing.T) {
	t.Parallel()

	open := func(t *testing.T, files map[string]string) (*os.Root, string) {
		t.Helper()
		dir := writeFixture(t, files)
		root, err := os.OpenRoot(dir)
		require.NoError(t, err)
		t.Cleanup(func() { _ = root.Close() })
		return root, dir
	}

	t.Run("定義のファイルの場所と steps を返す", func(t *testing.T) {
		t.Parallel()
		root, dir := open(t, map[string]string{"up/action.yml": "runs:\n  using: composite\n  steps:\n    - run: echo\n    - uses: x\n"})
		def, err := readActionDef(root, dir, "up/action.yml")
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(dir, "up", "action.yml"), def.file)
		assert.Len(t, def.steps, 2)
	})

	t.Run("steps が無ければ steps は空", func(t *testing.T) {
		t.Parallel()
		root, dir := open(t, map[string]string{"js/action.yml": "runs:\n  using: node20\n"})
		def, err := readActionDef(root, dir, "js/action.yml")
		require.NoError(t, err)
		assert.Empty(t, def.steps)
	})

	for name, c := range map[string]struct{ files map[string]string }{
		"ファイルが無い":          {files: map[string]string{"other": "x"}},
		"YAML として読めない":     {files: map[string]string{"up/action.yml": "runs: [\n"}},
		"最上位が mapping でない": {files: map[string]string{"up/action.yml": "- x\n"}},
	} {
		t.Run(name+"なら errActions", func(t *testing.T) {
			t.Parallel()
			root, dir := open(t, c.files)
			_, err := readActionDef(root, dir, "up/action.yml")
			require.ErrorIs(t, err, errActions)
		})
	}
}

func Test_actionStepDeps(t *testing.T) {
	t.Parallel()

	t.Run("リポジトリの中の action と upload-sarif の直接の使用を返す", func(t *testing.T) {
		t.Parallel()
		steps := stepsOf(t, "- uses: ./.github/actions/x/\n- uses: github/codeql-action/upload-sarif@v4\n- run: echo\n- uses: [a]\n- uses: ./.github/actions/y\n")
		deps, uploads := actionStepDeps(steps)
		assert.Equal(t, []string{".github/actions/x", ".github/actions/y"}, deps)
		assert.True(t, uploads)
	})

	t.Run("どちらも無ければ空", func(t *testing.T) {
		t.Parallel()
		deps, uploads := actionStepDeps(stepsOf(t, "- uses: actions/checkout@v4\n- run: echo\n"))
		assert.Empty(t, deps)
		assert.False(t, uploads)
	})
}

func Test_uploadClosure(t *testing.T) {
	t.Parallel()

	t.Run("直接送る action と、それを入れ子で使う action を返す", func(t *testing.T) {
		t.Parallel()
		got := uploadClosure(map[string]bool{"a": true}, map[string][]string{"c": {"b"}, "b": {"x", "a"}, "d": {"e"}, "e": nil})
		assert.Equal(t, map[string]bool{"a": true, "b": true, "c": true}, got)
	})

	t.Run("直接送る action が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, uploadClosure(map[string]bool{}, map[string][]string{"b": {"a"}}))
	})
}

func Test_branchesCoverLines(t *testing.T) {
	t.Parallel()

	prefixes := []string{"release/", "hotfix/"}
	for src, want := range map[string]bool{
		"['release/**', 'hotfix/**', 'develop']": true,
		"['**']":                                 true,
		"['release/**']":                         false,
		"['**', '!release/x']":                   false,
		"[[release/**]]":                         false,
		"release/**":                             false,
	} {
		t.Run(src+" の判定", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, branchesCoverLines(yamlNode(t, src), prefixes))
		})
	}
}
