package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sampleManifest() manifest {
	return manifest{
		Format: manifestFormat, ExecutionID: "e1", Repository: "o/r", Commit: "c", MigrationPath: "ops/m.json", MigrationBlob: "b",
		Env: "dev", Account: "000000000000", Partition: "aws", Region: "ap-northeast-1", ExpectedRole: "arn:aws:iam::000000000000:role/r",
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
			`"env":"dev","account":"000000000000","partition":"aws","region":"ap-northeast-1","regions":[],"expected_role":"arn:aws:iam::000000000000:role/r",`+
			`"mechanism_digest":"md","control_path":"ops/control.json","control_digest":"cd","created":"2026-12-15T00:00:00Z","expires":"2026-12-16T00:00:00Z",`+
			`"plan_session":{"session_arn":"","assumed_role_id":"","access_key_id":"","started":"","credential_expiry":""},`+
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

func Test_normalizeLine(t *testing.T) {
	t.Parallel()

	t.Run("行と前提の nil の引数と配列を空にする", func(t *testing.T) {
		t.Parallel()

		got := normalizeLine(manifestLine{Preconditions: []precondition{{}}})
		assert.Equal(t, map[string]any{}, got.Op.Args)
		assert.Equal(t, []string{}, got.Argv)
		assert.Equal(t, []string{}, got.Counts)
		assert.Equal(t, map[string]any{}, got.Preconditions[0].Op.Args)
		assert.Equal(t, []string{}, got.Preconditions[0].Argv)
		assert.Equal(t, []precondition{}, normalizeLine(manifestLine{}).Preconditions)
	})
}

func Test_lineDigest(t *testing.T) {
	t.Parallel()

	t.Run("行の中身で決まり、省いた配列は空と同じ digest になる", func(t *testing.T) {
		t.Parallel()

		l := sampleManifest().Lines[0]
		a, err := lineDigest(l)
		require.NoError(t, err)
		l.Counts = []string{"other"}
		b, err := lineDigest(l)
		require.NoError(t, err)
		assert.NotEqual(t, a, b)
		l.Counts = nil
		c, err := lineDigest(l)
		require.NoError(t, err)
		l.Counts = []string{}
		d, err := lineDigest(l)
		require.NoError(t, err)
		assert.Equal(t, c, d)
		assert.Len(t, a, 64)
	})

	t.Run("符号化できない引数は errEncode", func(t *testing.T) {
		t.Parallel()

		l := sampleManifest().Lines[0]
		l.Op.Args = map[string]any{"f": func() {}}
		_, err := lineDigest(l)
		require.ErrorIs(t, err, errEncode)
	})
}

func Test_decodeManifest(t *testing.T) {
	t.Parallel()

	t.Run("符号化した字面を読み戻せる", func(t *testing.T) {
		t.Parallel()

		m := sampleManifest()
		m.Lines[0].Op.Args = map[string]any{"pending-window-in-days": 7, "key-id": "k"}
		b, err := encodeManifest(m)
		require.NoError(t, err)
		got, err := decodeManifest(b)
		require.NoError(t, err)
		again, err := encodeManifest(got)
		require.NoError(t, err)
		assert.Equal(t, b, again)
	})

	t.Run("手元の経路の契機と根拠を lines の前に書き、読み戻せる", func(t *testing.T) {
		t.Parallel()

		m := sampleManifest()
		m.Local = &localBasis{Trigger: triggerSCPDenied, Basis: "event e-1"}
		b, err := encodeManifest(m)
		require.NoError(t, err)
		assert.Contains(t, string(b), `,"local":{"trigger":"scp-denied","basis":"event e-1"},"lines":`)
		got, err := decodeManifest(b)
		require.NoError(t, err)
		assert.Equal(t, m.Local, got.Local)
	})

	b, err := encodeManifest(sampleManifest())
	require.NoError(t, err)
	for name, src := range map[string]string{
		"未知の鍵":         strings.Replace(string(b), `{"format":1,`, `{"format":1,"x":1,`, 1),
		"空白を足した字面":     strings.Replace(string(b), `{"format":1,`, `{"format": 1,`, 1),
		"鍵の順の違う字面":     strings.Replace(string(b), `{"format":1,"execution_id":"e1",`, `{"execution_id":"e1","format":1,`, 1),
		"エスケープした文字":    strings.Replace(string(b), `"repository":"o/r"`, `"repository":"o`+"\\"+`/r"`, 1),
		"末尾の改行":        string(b) + "\n",
		"null の local": strings.Replace(string(b), `,"lines":`, `,"local":null,"lines":`, 1),
		"JSON でない":     "x",
	} {
		t.Run(name+"は errManifest", func(t *testing.T) {
			t.Parallel()

			_, err := decodeManifest([]byte(src))
			require.ErrorIs(t, err, errManifest)
		})
	}
}

func Test_loadManifest(t *testing.T) {
	t.Parallel()

	const key = "dev/AROAPLAN:e1/manifest.json"
	encode := func(t *testing.T, mutate func(*manifest)) []byte {
		t.Helper()

		m := sampleManifest()
		m.PlanSession.AssumedRoleID = "AROAPLAN:e1"
		m.Regions = []string{"us-east-1", "ap-northeast-1"}
		mutate(&m)
		b, err := encodeManifest(m)
		require.NoError(t, err)

		return b
	}

	t.Run("key と plan の session と、region を含む重複の無いリージョンの集合を持つ manifest を返す", func(t *testing.T) {
		t.Parallel()

		got, err := loadManifest(encode(t, func(*manifest) {}), key, "dev", "e1")
		require.NoError(t, err)
		assert.Equal(t, []string{"us-east-1", "ap-northeast-1"}, got.Regions)
	})

	t.Run("字面の読めない manifest は errManifest", func(t *testing.T) {
		t.Parallel()

		_, err := loadManifest([]byte("x"), key, "dev", "e1")
		require.ErrorIs(t, err, errManifest)
	})

	t.Run("plan の session から組み直した key が違えば errMismatch", func(t *testing.T) {
		t.Parallel()

		_, err := loadManifest(encode(t, func(m *manifest) { m.PlanSession.AssumedRoleID = "AROAOTHER:e1" }), key, "dev", "e1")
		require.ErrorIs(t, err, errMismatch)
	})

	for name, regions := range map[string][]string{
		"空":                 {},
		"region を欠く":        {"us-east-1"},
		"重複する":              {"ap-northeast-1", "ap-northeast-1"},
		"リージョンの形でない":        {"ap-northeast-1", "x"},
		"カンマで2つを1要素に持つ":     {"ap-northeast-1,us-east-1"},
		"region とカンマの要素を持つ": {"ap-northeast-1", "us-east-1,eu-west-1"},
	} {
		t.Run("リージョンの集合が"+name+"なら errManifest", func(t *testing.T) {
			t.Parallel()

			_, err := loadManifest(encode(t, func(m *manifest) { m.Regions = regions }), key, "dev", "e1")
			require.ErrorIs(t, err, errManifest)
		})
	}
}

func Test_approveLineDigests(t *testing.T) {
	t.Parallel()

	t.Run("approve の行の digest を行の順に返し、ほかの行を含めない", func(t *testing.T) {
		t.Parallel()

		a, b, c := sampleManifest().Lines[0], sampleManifest().Lines[0], sampleManifest().Lines[0]
		a.N, b.N, c.N = 1, 2, 3
		b.Action = actionAllow
		c.Argv = []string{"sns", "delete-topic", "--topic-arn", "u"}
		da, err := lineDigest(a)
		require.NoError(t, err)
		dc, err := lineDigest(c)
		require.NoError(t, err)
		got, err := approveLineDigests([]manifestLine{a, b, c})
		require.NoError(t, err)
		assert.Equal(t, []string{da, dc}, got)
	})

	t.Run("approve の行が無ければ空", func(t *testing.T) {
		t.Parallel()

		got, err := approveLineDigests(nil)
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}
