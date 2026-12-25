package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"scripts/lib/workflow"
)

func lines(ls ...string) string { return strings.Join(ls, "\n") + "\n" }

var wfBasic = lines(
	"name: t",
	"on: pull_request",
	"env:",
	"  TOP: a",
	"jobs:",
	"  build:",
	"    runs-on: ubuntu-24.04",
	"    env:",
	"      JOB: b",
	"    steps:",
	"      - uses: ./.github/actions/setup-mise",
	"        with:",
	"          tools: go aqua:open-policy-agent/opa",
	"      - name: plain",
	"        run: make layer-check RUNNER_MODE=host",
	"      - name: block",
	"        env:",
	"          STEP: c",
	"        run: |",
	"          echo start",
	"          make root-check RUNNER_MODE=host",
	"  call:",
	"    uses: ./.github/workflows/other.yaml",
)

func Test_readWorkflow(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("job と step と env と run の行を読む", func(t *testing.T) {
			t.Parallel()
			f, err := readWorkflow("w.yaml", []byte(wfBasic))
			require.NoError(t, err)
			require.Len(t, f.Jobs, 2)
			assert.Equal(t, map[string]string{"TOP": "a"}, f.Env)
			b := f.Jobs[0]
			assert.Equal(t, "build", b.ID)
			assert.Equal(t, map[string]string{"JOB": "b"}, b.Env)
			require.Len(t, b.Steps, 3)
			assert.Equal(t, "go aqua:open-policy-agent/opa", b.Steps[0].With["tools"])
			assert.Equal(t, 15, b.Steps[1].RunLine)
			assert.False(t, b.Steps[1].RunBlock)
			assert.Equal(t, 19, b.Steps[2].RunLine)
			assert.True(t, b.Steps[2].RunBlock)
			assert.Equal(t, map[string]string{"STEP": "c"}, b.Steps[2].Env)
			assert.Equal(t, "./.github/workflows/other.yaml", f.Jobs[1].Uses)
			assert.Empty(t, f.Jobs[1].Steps)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		cases := map[string]struct {
			src  string
			want error
		}{
			"重複した key は読めない":            {strings.Replace(wfBasic, "    runs-on: ubuntu-24.04\n", "    runs-on: ubuntu-24.04\n    runs-on: ubuntu-22.04\n", 1), errRead},
			"アンカーは読めない":                 {strings.Replace(wfBasic, "  TOP: a", "  TOP: &x a", 1), errRead},
			"文書が2つなら読めない":               {wfBasic + "---\nname: u\n", errRead},
			"jobs が無ければ読めない":            {"name: t\non: push\n", errRead},
			"job が無ければ読めない":             {"name: t\njobs: {}\n", errRead},
			"step も uses も無い job は読めない": {lines("jobs:", "  a:", "    runs-on: x"), errRead},
			"run が scalar でなければ読めない":    {lines("jobs:", "  a:", "    steps:", "      - run: [a]"), errRead},
			"壊れた YAML は読めない":            {"jobs:\n  a: [\n", errRead},
			// YAML は読めるが、字面の走査は桁6の "- " だけを step と数える。1つの step の取り損ねで落ちる（決定15）。
			"字面の走査が step を取り損ねたら食い違い": {lines("jobs:", "  a:", "    steps:", "      - run: make x", "      -   run: make y"), errMismatch},
		}
		for name, tc := range cases {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, err := readWorkflow("w.yaml", []byte(tc.src))
				require.ErrorIs(t, err, tc.want)
			})
		}
	})
}

func node(t *testing.T, src string) *yaml.Node {
	t.Helper()
	n, err := decodeStrict("t.yaml", []byte(src))
	require.NoError(t, err)
	return n
}

func Test_readJob(t *testing.T) {
	t.Parallel()
	root := node(t, lines("a:", "  uses: ./x.yaml", "b:", "  env: {E: e}", "  steps:", "    - run: make x", "c: 1", "d:", "  steps: x"))
	j, err := readJob("t", root.Content[0], root.Content[1])
	require.NoError(t, err)
	assert.Equal(t, "./x.yaml", j.Uses)
	j, err = readJob("t", root.Content[2], root.Content[3])
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"E": "e"}, j.Env)
	require.Len(t, j.Steps, 1)
	_, err = readJob("t", root.Content[4], root.Content[5])
	require.ErrorIs(t, err, errRead, "mapping でない job")
	_, err = readJob("t", root.Content[6], root.Content[7])
	require.ErrorIs(t, err, errRead, "列でない steps")
}

func Test_readStep(t *testing.T) {
	t.Parallel()
	root := node(t, lines("s:", "  uses: u", "  if: always()", "  continue-on-error: true", "  with: {tools: go}", "  env: {A: b}", "  run: |", "    make x"))
	s, err := readStep("t", root.Content[1])
	require.NoError(t, err)
	assert.Equal(t, wfStep{Line: 2, Uses: "u", If: "always()", ContinueOnError: "true", With: map[string]string{"tools": "go"},
		Env: map[string]string{"A": "b"}, Run: "make x\n", RunLine: 7, RunBlock: true}, s)
	bad := node(t, lines("a: [x]", "b:", "  with: [x]", "c:", "  env: {A: [x]}"))
	for i := 1; i < len(bad.Content); i += 2 {
		_, err := readStep("t", bad.Content[i])
		require.ErrorIs(t, err, errRead)
	}
}

func Test_crossCheck(t *testing.T) {
	t.Parallel()
	src := lines("jobs:", "  a:", "    steps:", "      - run: make x", "      - uses: u")
	f, err := readWorkflow("t", []byte(src))
	require.NoError(t, err)
	require.NoError(t, crossCheck("t", src, f))

	extra := f
	extra.Jobs = append(append([]wfJob{}, f.Jobs...), wfJob{ID: "ghost"})
	require.ErrorIs(t, crossCheck("t", src, extra), errMismatch, "job の数の食い違い")

	renamed := wfFile{Jobs: []wfJob{{ID: "b", Steps: f.Jobs[0].Steps}}}
	require.ErrorIs(t, crossCheck("t", src, renamed), errMismatch, "字面に無い job")

	moved := wfFile{Jobs: []wfJob{{ID: "a", Steps: []wfStep{{Line: 99, RunLine: 4}, f.Jobs[0].Steps[1]}}}}
	require.ErrorIs(t, crossCheck("t", src, moved), errMismatch, "step の行の食い違い")

	noRun := wfFile{Jobs: []wfJob{{ID: "a", Steps: []wfStep{{Line: 4}, f.Jobs[0].Steps[1]}}}}
	require.ErrorIs(t, crossCheck("t", src, noRun), errMismatch, "run: の有無の食い違い")

	require.ErrorIs(t, crossCheck("t", "name: x\n", f), errMismatch, "字面の走査が jobs: を見つけない")
}

func Test_textHasRun(t *testing.T) {
	t.Parallel()
	j := workflow.SplitJobs(lines("jobs:", "  a:", "    steps:", "      - run: x", "      - name: n", "        run: y", "      - name: n", "        with:", "          run: z"))
	steps := workflow.SplitSteps(j.Jobs[0])
	require.Len(t, steps, 3)
	assert.True(t, textHasRun(steps[0]), "先頭の行の run:")
	assert.True(t, textHasRun(steps[1]), "続きの行の run:")
	assert.False(t, textHasRun(steps[2]), "with: の下の run は step の key ではない")
}

func Test_decodeStrict(t *testing.T) {
	t.Parallel()
	_, err := decodeStrict("t", []byte("a: 1\n"))
	require.NoError(t, err)
	for name, src := range map[string]string{"列": "- a\n", "空": "", "2つの文書": "a: 1\n---\nb: 2\n", "重複": "a: 1\na: 2\n"} {
		_, err := decodeStrict("t", []byte(src))
		require.ErrorIs(t, err, errRead, name)
	}
}

func Test_badNode(t *testing.T) {
	t.Parallel()
	line, _ := badNode(node(t, "a: {b: 1, c: 2}\n"))
	assert.Zero(t, line)
	var n yaml.Node
	require.NoError(t, yaml.Unmarshal([]byte("a: 1\nb:\n  c: 1\n  c: 2\n"), &n))
	line, why := badNode(n.Content[0])
	assert.Equal(t, 4, line)
	assert.Contains(t, why, "重複")
	require.NoError(t, yaml.Unmarshal([]byte("a: &x 1\nb: *x\n"), &n))
	line, _ = badNode(n.Content[0])
	assert.Equal(t, 1, line)
}

func Test_lookup(t *testing.T) {
	t.Parallel()
	n := node(t, "a: 1\nb: 2\n")
	assert.Equal(t, "2", lookup(n, "b").Value)
	assert.Nil(t, lookup(n, "c"))
}

func Test_scalarMap(t *testing.T) {
	t.Parallel()
	n := node(t, "m: {a: x, b: y}\nl: [x]\nn: {a: [x]}\n")
	got, err := scalarMap("t", "env", lookup(n, "m"))
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"a": "x", "b": "y"}, got)
	_, err = scalarMap("t", "env", lookup(n, "l"))
	require.ErrorIs(t, err, errRead)
	_, err = scalarMap("t", "env", lookup(n, "n"))
	require.ErrorIs(t, err, errRead)
}

func Test_crossCheckSteps(t *testing.T) {
	t.Parallel()
	src := lines("jobs:", "  a:", "    steps:", "      - run: make x", "      - uses: u")
	f, err := readWorkflow("t", []byte(src))
	require.NoError(t, err)
	tj := workflow.SplitJobs(src).Jobs[0]
	steps := f.Jobs[0].Steps
	require.NoError(t, crossCheckSteps("t", f.Jobs[0], tj))

	for name, st := range map[string][]wfStep{
		"step の数":    steps[:1],
		"step の行":    {{Line: 99, RunLine: 4}, steps[1]},
		"run: の有無":   {{Line: 4}, steps[1]},
		"字面に無い run:": {steps[0], {Line: 5, RunLine: 5}},
	} {
		t.Run(name+"が食い違えば誤り", func(t *testing.T) {
			t.Parallel()
			err := crossCheckSteps("t", wfJob{ID: "a", Steps: st}, tj)
			require.ErrorIs(t, err, errMismatch)
		})
	}
}
