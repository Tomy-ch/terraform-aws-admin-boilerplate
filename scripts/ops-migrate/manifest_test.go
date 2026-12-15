package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sampleManifest は、書き込みの行を1つ持つ manifest を返す。
func sampleManifest() manifest {
	return manifest{
		Format: manifestFormat, ExecutionID: "e1", Repository: "o/r", Commit: "c", MigrationPath: "ops/m.json", MigrationBlob: "b",
		Env: "sandbox", Account: "000000000000", Partition: "aws", Region: "ap-northeast-1", ExpectedRole: "arn:aws:iam::000000000000:role/r",
		MechanismDigest: "md", ControlPath: "ops/control.json", ControlDigest: "cd", Created: "2026-12-15T00:00:00Z", Expires: "2026-12-16T00:00:00Z",
		Lines: []manifestLine{{
			N:    1,
			Op:   operation{"sns", "delete-topic", map[string]any{"topic-arn": "t"}},
			Argv: []string{"sns", "delete-topic", "--topic-arn", "t"},
			Preconditions: []precondition{{
				Op: operation{"sns", "get-topic-attributes", map[string]any{"topic-arn": "t"}}, Argv: []string{"sns", "get-topic-attributes", "--topic-arn", "t"}, Expect: "exists",
			}},
			Action: actionApprove, Rule: "del", Counts: []string{"c"}, Resume: resumePostcondition, PublicSummary: "診断: service=sns; operation=DeleteTopic",
		}},
	}
}

func Test_encodeManifest(t *testing.T) {
	t.Parallel()

	t.Run("鍵の順と空白を固定した1通りの字面にする", func(t *testing.T) {
		t.Parallel()

		got, err := encodeManifest(sampleManifest())
		require.NoError(t, err)
		assert.Equal(t, `{"format":1,"execution_id":"e1","repository":"o/r","commit":"c","migration_path":"ops/m.json","migration_blob":"b",`+
			`"env":"sandbox","account":"000000000000","partition":"aws","region":"ap-northeast-1","expected_role":"arn:aws:iam::000000000000:role/r",`+
			`"mechanism_digest":"md","control_path":"ops/control.json","control_digest":"cd","created":"2026-12-15T00:00:00Z","expires":"2026-12-16T00:00:00Z",`+
			`"lines":[{"n":1,"op":{"service":"sns","operation":"delete-topic","args":{"topic-arn":"t"}},"argv":["sns","delete-topic","--topic-arn","t"],`+
			`"preconditions":[{"op":{"service":"sns","operation":"get-topic-attributes","args":{"topic-arn":"t"}},"argv":["sns","get-topic-attributes","--topic-arn","t"],"expect":"exists"}],`+
			`"action":"approve","rule":"del","counts":["c"],"resume":"postcondition","public_summary":"診断: service=sns; operation=DeleteTopic"}]}`, string(got))
	})

	t.Run("同じ中身は何度符号化しても同じ字面になる", func(t *testing.T) {
		t.Parallel()

		m := sampleManifest()
		m.Lines[0].Op.Args = map[string]any{"z": 1, "a": 2, "m": 3}
		first, err := encodeManifest(m)
		require.NoError(t, err)
		for range 20 {
			again, err := encodeManifest(m)
			require.NoError(t, err)
			assert.Equal(t, first, again)
		}
	})

	t.Run("省いた配列と引数は空と同じ字面になる", func(t *testing.T) {
		t.Parallel()

		withNil := sampleManifest()
		withNil.Lines[0].Op.Args, withNil.Lines[0].Counts, withNil.Lines[0].Preconditions[0].Op.Args, withNil.Lines[0].Preconditions[0].Argv = nil, nil, nil, nil
		withEmpty := sampleManifest()
		withEmpty.Lines[0].Op.Args, withEmpty.Lines[0].Counts = map[string]any{}, []string{}
		withEmpty.Lines[0].Preconditions[0].Op.Args, withEmpty.Lines[0].Preconditions[0].Argv = map[string]any{}, []string{}
		a, err := encodeManifest(withNil)
		require.NoError(t, err)
		b, err := encodeManifest(withEmpty)
		require.NoError(t, err)
		assert.Equal(t, string(b), string(a))

		noLines := sampleManifest()
		noLines.Lines = nil
		got, err := encodeManifest(noLines)
		require.NoError(t, err)
		assert.Contains(t, string(got), `"lines":[]`)
	})

	t.Run("要素の境界の違う argv は別の digest になる", func(t *testing.T) {
		t.Parallel()

		a, b := sampleManifest(), sampleManifest()
		a.Lines[0].Argv = []string{"a b", "c"}
		b.Lines[0].Argv = []string{"a", "b c"}
		ea, err := encodeManifest(a)
		require.NoError(t, err)
		eb, err := encodeManifest(b)
		require.NoError(t, err)
		assert.NotEqual(t, digestOf(ea), digestOf(eb))
	})

	t.Run("符号化できない引数は errEncode", func(t *testing.T) {
		t.Parallel()

		m := sampleManifest()
		m.Lines[0].Op.Args = map[string]any{"f": func() {}}
		_, err := encodeManifest(m)
		require.ErrorIs(t, err, errEncode)
	})
}

func Test_digestOf(t *testing.T) {
	t.Parallel()

	t.Run("SHA-256 を16進の小文字で返す", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", digestOf(nil))
		assert.Equal(t, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", digestOf([]byte("abc")))
	})
}

func Test_normalizeOp(t *testing.T) {
	t.Parallel()

	t.Run("nil の引数を空にし、在る引数はそのまま", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, map[string]any{}, normalizeOp(operation{}).Args)
		assert.Equal(t, map[string]any{"a": 1}, normalizeOp(operation{Args: map[string]any{"a": 1}}).Args)
	})
}

func Test_normalizeSlice(t *testing.T) {
	t.Parallel()

	t.Run("nil を空にし、在る配列はそのまま", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{}, normalizeSlice[string](nil))
		assert.Equal(t, []int{1}, normalizeSlice([]int{1}))
	})
}
