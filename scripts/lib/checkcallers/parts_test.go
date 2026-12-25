package checkcallers

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"scripts/lib/checksdecl"
)

// partsCheck は、部分を持つ tree の検査 b。
func partsCheck() checksdecl.Check {
	return checksdecl.Check{Name: "b", Workflow: "b.yaml", Paths: []string{}, Scope: "tree", Required: &yes,
		Parts: []checksdecl.Part{{Name: "one", Paths: []string{}}}}
}

const selectedInput = "on:\n  workflow_call:\n    inputs:\n      selected:\n        type: string\n        default: ''\njobs:\n  b:\n    permissions:\n      contents: read\n"

func Test_writeHead_parts(t *testing.T) {
	t.Parallel()
	for _, tg := range Targets() {
		t.Run(tg.File, func(t *testing.T) {
			t.Parallel()
			var b strings.Builder
			writeHead(&b, tg, partsCheck())
			assert.NotContains(t, b.String(), SelectedInput+":", "呼び手は選びを渡さず、全部の部分を走らせる")
		})
	}
}

func TestRender_parts(t *testing.T) {
	t.Parallel()
	d := checksdecl.Decl{Checks: []checksdecl.Check{partsCheck()}}

	t.Run("入力を宣言した workflow は、選びを渡さずに呼べる", func(t *testing.T) {
		t.Parallel()
		r, err := Render(target(t, "line-verify.yaml"), d, func(string) ([]byte, error) { return []byte(selectedInput), nil })
		require.NoError(t, err)
		assert.NotContains(t, r.Jobs, SelectedInput+":")
	})

	t.Run("部分を持つ検査の workflow が入力を宣言しなければ ErrCalled", func(t *testing.T) {
		t.Parallel()
		src := strings.Replace(selectedInput, "    inputs:\n      selected:\n        type: string\n        default: ''\n", "", 1)
		_, err := Render(target(t, "line-verify.yaml"), d, func(string) ([]byte, error) { return []byte(src), nil })
		require.ErrorIs(t, err, ErrCalled)
	})
}

func Test_declaresSelected(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		src  string
		want bool
	}{
		"type string・既定の空":           {selectedInput, true},
		"required: false を許す":        {strings.Replace(selectedInput, "default: ''", "default: ''\n        required: false", 1), true},
		"二重引用の空も空":                   {strings.Replace(selectedInput, "default: ''", `default: ""`, 1), true},
		"required: true は渡さない呼び手を壊す": {strings.Replace(selectedInput, "default: ''", "default: ''\n        required: true", 1), false},
		"既定が空でなければ全部を走らせない":          {strings.Replace(selectedInput, "default: ''", "default: '[]'", 1), false},
		"既定が無い":                      {strings.Replace(selectedInput, "        default: ''\n", "", 1), false},
		"既定が null":                   {strings.Replace(selectedInput, "default: ''", "default:", 1), false},
		"type が boolean":             {strings.Replace(selectedInput, "type: string", "type: boolean", 1), false},
		"入力が無い":                      {"on:\n  workflow_call:\njobs:\n  b: {}\n", false},
		"既定が配列":                      {strings.Replace(selectedInput, "default: ''", "default: []", 1), false},
		"既定が mapping":                {strings.Replace(selectedInput, "default: ''", "default: {}", 1), false},
		"selected が mapping でない":     {"on:\n  workflow_call:\n    inputs:\n      selected: x\njobs:\n  b: {}\n", false},
		"on が無い":                     {"jobs:\n  b: {}\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var doc yaml.Node
			require.NoError(t, yaml.Unmarshal([]byte(tc.src), &doc))
			assert.Equal(t, tc.want, declaresSelected(doc.Content[0]))
		})
	}
}
