package main

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// parseExpr は、HCL の式 src を構文木にします。
func parseExpr(t *testing.T, src string) hclsyntax.Expression {
	t.Helper()
	e, diags := hclsyntax.ParseExpression([]byte(src), "x.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors(), diags.Error())

	return e
}

func Test_tosetRegions(t *testing.T) {
	t.Parallel()

	t.Run("toset の一覧のリージョンの名前を順に返す", func(t *testing.T) {
		t.Parallel()

		got, err := tosetRegions(parseExpr(t, `toset(["us-east-1", "ap-northeast-1"])`))
		require.NoError(t, err)
		assert.Equal(t, []string{"us-east-1", "ap-northeast-1"}, got)
	})

	t.Run("toset でない式、空の一覧、リージョンの名前でない要素は errRegions を返す", func(t *testing.T) {
		t.Parallel()

		for _, src := range []string{`["us-east-1"]`, `tolist(["us-east-1"])`, `toset(["us-east-1"], 1)`, `toset([])`, `toset(local.x)`, `toset(["nowhere"])`, `toset([1])`} {
			_, err := tosetRegions(parseExpr(t, src))
			require.ErrorIs(t, err, errRegions, src)
		}
	})
}

func Test_keyFindings_addUnreadRegion(t *testing.T) {
	t.Parallel()

	t.Run("リージョンを重ねずに、足した順に並べる", func(t *testing.T) {
		t.Parallel()

		var f keyFindings
		f.addUnreadRegion("eu-west-1")
		f.addUnreadRegion("us-west-2")
		f.addUnreadRegion("eu-west-1")
		assert.Equal(t, []string{"eu-west-1", "us-west-2"}, f.unreadRegions)
	})
}

func Test_keyFindings_addEvents(t *testing.T) {
	t.Parallel()

	t.Run("失敗した event を failed へ、成功した AssumeRole の key を重ねずに members へ足す", func(t *testing.T) {
		t.Parallel()

		assumed := trailEvent{EventName: "AssumeRole", ResponseElements: json.RawMessage(`{"credentials":{"accessKeyId":"` + memberKey + `"}}`)}
		failed := trailEvent{EventName: "AssumeRole", ErrorCode: "AccessDenied"}
		other := trailEvent{EventName: "GetCallerIdentity"}
		noKey := trailEvent{EventName: "AssumeRole"}

		var f keyFindings
		f.addEvents([]trailEvent{assumed, failed, other, noKey, assumed})
		assert.Equal(t, []trailEvent{failed}, f.failed)
		assert.Equal(t, []string{memberKey}, f.members)
	})
}
