package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/ownedattrs"
)

func ownedDeps(src string, readErr error) deps {
	return deps{readFile: func(path string) ([]byte, error) {
		if path != ownedattrs.File {
			return nil, errors.New("想定外のパス " + path)
		}
		if readErr != nil {
			return nil, readErr
		}
		return []byte(src), nil
	}, root: "."}
}

const ownedHeader = "    | resource type | Attribute | Operation the triggering side performs |\n    | --- | --- | --- |\n"

func ownedDoc(rows ...string) string {
	return "## Decision\n\n20. 次の一覧に限る。\n\n" + ownedHeader + strings.Join(rows, "") + "\n    後の段落。\n"
}

func Test_ownedAttrsJSON(t *testing.T) {
	t.Parallel()

	const (
		rowECS = "    | `aws_ecs_service` | `task_definition` | 登録と更新 |\n"
		rowOrg = "    | `aws_organizations_organization` | `aws_service_access_principals` | 人の操作 |\n"
	)

	t.Run("一覧の組を、書かれた順に type と attribute の JSON で出す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		require.NoError(t, run([]string{"owned-attrs"}, &out, ownedDeps(ownedDoc(rowECS, rowOrg), nil)))
		assert.JSONEq(t, `{"owned_attributes":[{"type":"aws_ecs_service","attribute":"task_definition"},{"type":"aws_organizations_organization","attribute":"aws_service_access_principals"}]}`, out.String())
	})

	for name, tc := range map[string]struct {
		src     string
		readErr error
		want    error
	}{
		"ADR を読めなければ ErrRead":       {readErr: errors.New("x"), want: ownedattrs.ErrRead},
		"表が無ければ ErrNoTable":         {src: "## Decision\n\n本文だけ。\n", want: ownedattrs.ErrNoTable},
		"表に行が無ければ ErrEmpty":         {src: ownedDoc(), want: ownedattrs.ErrEmpty},
		"属性に all を置けば ErrMalformed": {src: ownedDoc("    | `aws_ecs_service` | `all` | x |\n"), want: ownedattrs.ErrMalformed},
		"表が2つなら ErrNoTable":         {src: ownedDoc(rowECS) + "\n" + ownedDoc(rowOrg), want: ownedattrs.ErrNoTable},
	} {
		t.Run(name+"、JSON を出さない", func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer
			err := run([]string{"owned-attrs"}, &out, ownedDeps(tc.src, tc.readErr))
			require.ErrorIs(t, err, tc.want)
			assert.Empty(t, out.String())
			assert.Equal(t, 2, exitCode(err))
		})
	}

	t.Run("引数があれば errUsage", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"owned-attrs", "x"}, &out, ownedDeps(ownedDoc(rowECS), nil)), errUsage)
		assert.Empty(t, out.String())
	})
}
