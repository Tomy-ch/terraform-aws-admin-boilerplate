package yamlblock

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_dropComment(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct{ line, want string }{
		"行頭の # から落とす":         {"# a: |", ""},
		"空白の直後の # から落とす":      {"a: b # c: |", "a: b "},
		"タブの直後の # から落とす":      {"a: b\t# c", "a: b\t"},
		"語の途中の # は落とさない":      {"a: b#c", "a: b#c"},
		"引用符の中の # も空白の後なら落とす": {`a: "x #y"`, `a: "x `},
		"# が無ければそのまま返す":       {"run: |", "run: |"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, dropComment(tt.line))
		})
	}
}
