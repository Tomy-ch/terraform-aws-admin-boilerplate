package agentrules

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/makedecl"
)

func Test_Generate(t *testing.T) {
	t.Parallel()

	decls := quietDecl + ".PHONY: bootstrap-check-account ## x\n.PHONY: bootstrap-verify ## x\n.PHONY: enable-workflows ## x\n" +
		".PHONY: host-tools-install ## x\n.PHONY: sso-login ## x\n.PHONY: lint ## 検査\n"

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("make-targets.rules と表の rules をすべて返し、数を数える", func(t *testing.T) {
			t.Parallel()
			out, err := Generate(stmtsOf([]mf{{name: "a.mk", content: decls}}))
			require.NoError(t, err)
			assert.Equal(t, 6, out.Targets)
			assert.Equal(t, 5, out.Forbidden)
			assert.Contains(t, out.Files[MakeTargetsFile], `"ai-sso-login",`)
			for _, h := range codexHeaders {
				assert.Contains(t, out.Files, h.path)
			}
			assert.Len(t, out.Files, len(codexHeaders)+1)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name    string
			content string
			want    error
		}{
			{name: "宣言が読めなければその誤り", content: quietDecl, want: makedecl.ErrNoTargets},
			{name: "名前で挙げた target が無ければ ErrUnknownName", content: quietDecl + ".PHONY: lint ## 検査\n", want: ErrUnknownName},
		}
		for _, tc := range cases {
			t.Run(tc.name+"で、何も返さない", func(t *testing.T) {
				t.Parallel()
				out, err := Generate(stmtsOf([]mf{{name: "a.mk", content: tc.content}}))
				require.ErrorIs(t, err, tc.want)
				assert.Nil(t, out.Files)
			})
		}
	})
}
