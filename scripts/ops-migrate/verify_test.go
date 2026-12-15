package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	delArgv  = []string{"sns", "delete-topic", "--topic-arn", "t"}
	readArgv = []string{"sns", "get-topic-attributes", "--topic-arn", "t"}
	lag      = 15 * time.Minute

	planSession = trailSession{Phase: phasePlan, AccessKeyID: "AKPLAN", Start: testNow, End: testNow.Add(10 * time.Minute)}
	// attempt1 は終了を記録せずに止まった試行で、窓の終わりは資格情報の失効の時刻。
	attempt1 = trailSession{Phase: phaseApply, Attempt: 1, AccessKeyID: "AK1", Start: testNow.Add(time.Hour), CredentialExpiry: testNow.Add(2 * time.Hour)}
	attempt2 = trailSession{Phase: phaseApply, Attempt: 2, AccessKeyID: "AK2", Start: testNow.Add(3 * time.Hour), End: testNow.Add(4 * time.Hour)}
)

// verifyIn は、3つの session と、配信を待ち終えた時刻の入力を返す。
func verifyIn(t *testing.T, lines []sentLine, events ...trailEvent) verifyInput {
	t.Helper()

	return verifyInput{
		Sessions:  []trailSession{planSession, attempt1, attempt2},
		Lines:     lines,
		Events:    events,
		PlanRules: compiled(t, okRule("read", "sns", "get-topic-attributes", "--topic-arn", "*")),
		Env:       "sandbox",
		Now:       testNow.Add(24 * time.Hour),
		Lag:       lag,
	}
}

func ev(id, key string, at time.Time, requestID string, argv []string) trailEvent {
	return trailEvent{EventID: id, AccessKeyID: key, Time: at, RequestID: requestID, Argv: argv}
}

func Test_verify(t *testing.T) {
	t.Parallel()

	in1 := attempt1.Start.Add(time.Minute)
	in2 := attempt2.Start.Add(time.Minute)

	for name, c := range map[string]struct {
		line   sentLine
		events []trailEvent
		now    time.Time
		want   lineVerdict
		unapp  []string
	}{
		"要求 ID の event がちょうど1つなら一致": {
			sentLine{1, 1, delArgv, []string{"r1"}},
			[]trailEvent{ev("e1", "AK1", in1, "r1", delArgv)},
			time.Time{}, lineVerdict{1, 1, stateMatched, []string{"e1"}}, nil,
		},
		"再開の試行の session の event とも一致する": {
			sentLine{2, 1, delArgv, []string{"r1"}},
			[]trailEvent{ev("e1", "AK2", in2, "r1", delArgv)},
			time.Time{}, lineVerdict{2, 1, stateMatched, []string{"e1"}}, nil,
		},
		"同じ要求 ID の event が2つなら候補が複数": {
			sentLine{1, 1, delArgv, []string{"r1"}},
			[]trailEvent{ev("e1", "AK1", in1, "r1", delArgv), ev("e2", "AK1", in1, "r1", delArgv)},
			time.Time{}, lineVerdict{1, 1, stateMultiple, []string{"e1", "e2"}}, nil,
		},
		"要求 ID の event が無く、配信を待つ間は照合待ち": {
			sentLine{1, 1, delArgv, []string{"r1"}},
			nil,
			attempt1.CredentialExpiry.Add(lag - time.Nanosecond), lineVerdict{1, 1, statePending, nil}, nil,
		},
		"要求 ID の event が無く、配信を待ち終えたら要求IDの欠け": {
			sentLine{1, 1, delArgv, []string{"r1"}},
			nil,
			attempt1.CredentialExpiry.Add(lag), lineVerdict{1, 1, stateMissingID, nil}, nil,
		},
		"要求 ID の一部だけが見つかれば要求IDの欠け": {
			sentLine{1, 1, delArgv, []string{"r1", "r2"}},
			[]trailEvent{ev("e1", "AK1", in1, "r1", delArgv)},
			time.Time{}, lineVerdict{1, 1, stateMissingID, []string{"e1"}}, nil,
		},
		"同じ要求 ID でも操作が違う event は結び付けない": {
			sentLine{1, 1, delArgv, []string{"r1"}},
			[]trailEvent{ev("e1", "AK1", in1, "r1", readArgv)},
			time.Time{}, lineVerdict{1, 1, stateMissingID, nil}, []string{"e1"},
		},
		"同じ要求 ID でも別の試行の event は結び付けない": {
			sentLine{2, 1, delArgv, []string{"r1"}},
			[]trailEvent{ev("e1", "AK1", in1, "r1", delArgv)},
			time.Time{}, lineVerdict{2, 1, stateMissingID, nil}, []string{"e1"},
		},
		"要求 ID の無い行は、同じ操作の event が1つでも一致にしない": {
			sentLine{1, 1, delArgv, nil},
			[]trailEvent{ev("e1", "AK1", in1, "r1", delArgv)},
			time.Time{}, lineVerdict{1, 1, stateMissingID, []string{"e1"}}, nil,
		},
		"要求 ID の無い行は、同じ操作の event が2つなら候補が複数": {
			sentLine{1, 1, delArgv, nil},
			[]trailEvent{ev("e1", "AK1", in1, "r1", delArgv), ev("e2", "AK1", in1, "r2", delArgv)},
			time.Time{}, lineVerdict{1, 1, stateMultiple, []string{"e1", "e2"}}, nil,
		},
		"要求 ID の無い行は、event が無く配信を待つ間は照合待ち": {
			sentLine{1, 1, delArgv, nil},
			nil,
			attempt1.CredentialExpiry, lineVerdict{1, 1, statePending, nil}, nil,
		},
		"要求 ID の無い行は、event が無く配信を待ち終えたら要求IDの欠け": {
			sentLine{1, 1, delArgv, nil},
			nil,
			time.Time{}, lineVerdict{1, 1, stateMissingID, nil}, nil,
		},
		"session の記録の無い試行の行は要求IDの欠け": {
			sentLine{3, 1, delArgv, []string{"r1"}},
			nil,
			testNow, lineVerdict{3, 1, stateMissingID, nil}, nil,
		},
		"apply の session の、行に結び付かない event は承認行の無い要求": {
			sentLine{1, 1, delArgv, []string{"r1"}},
			[]trailEvent{ev("e1", "AK1", in1, "r1", delArgv), ev("x", "AK1", in1, "r9", []string{"kms", "schedule-key-deletion", "--key-id", "k"})},
			time.Time{}, lineVerdict{1, 1, stateMatched, []string{"e1"}}, []string{"x"},
		},
		"記録の無い session の event は除く": {
			sentLine{1, 1, delArgv, []string{"r1"}},
			[]trailEvent{ev("e1", "AK1", in1, "r1", delArgv), ev("x", "AKOTHER", in1, "r9", delArgv)},
			time.Time{}, lineVerdict{1, 1, stateMatched, []string{"e1"}}, nil,
		},
		"窓の外の event は除く": {
			sentLine{2, 1, delArgv, []string{"r1"}},
			[]trailEvent{ev("e1", "AK2", in2, "r1", delArgv), ev("x", "AK2", attempt2.End.Add(time.Nanosecond), "r9", delArgv)},
			time.Time{}, lineVerdict{2, 1, stateMatched, []string{"e1"}}, nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			in := verifyIn(t, []sentLine{c.line}, c.events...)
			if !c.now.IsZero() {
				in.Now = c.now
			}
			got := verify(in)
			require.Len(t, got.Lines, 1)
			assert.Equal(t, c.want, got.Lines[0])
			assert.Equal(t, c.unapp, got.Unapproved)
			assert.Equal(t, 1, got.Counts[c.want.State])
			assert.Equal(t, len(c.unapp), got.Counts[stateUnapproved])
		})
	}

	t.Run("plan の session の event は、phase: plan のルールが許す読み取りだけを除き、承認行の無い要求とする", func(t *testing.T) {
		t.Parallel()

		at := planSession.Start.Add(time.Minute)
		got := verify(verifyIn(t, nil,
			ev("read", "AKPLAN", at, "r1", readArgv),
			ev("write", "AKPLAN", at, "r2", delArgv),
			ev("other", "AKPLAN", at, "r3", []string{"kms", "describe-key", "--key-id", "k"}),
			ev("unparsed", "AKPLAN", at, "r4", nil),
		))
		assert.Empty(t, got.Lines)
		assert.Equal(t, []string{"write", "other", "unparsed"}, got.Unapproved)
		assert.Equal(t, 3, got.Counts[stateUnapproved])
	})

	t.Run("plan の session の event は、承認行に結び付けない", func(t *testing.T) {
		t.Parallel()

		got := verify(verifyIn(t, []sentLine{{1, 1, delArgv, []string{"r1"}}},
			ev("plan", "AKPLAN", planSession.Start, "r1", delArgv),
		))
		assert.Equal(t, stateMissingID, got.Lines[0].State)
		assert.Equal(t, []string{"plan"}, got.Unapproved)
	})

	t.Run("要求 ID を持つ行が先に event を取り、要求 ID の無い行の候補にしない", func(t *testing.T) {
		t.Parallel()

		got := verify(verifyIn(t,
			[]sentLine{{1, 1, delArgv, nil}, {1, 2, delArgv, []string{"r2"}}},
			ev("e1", "AK1", in1, "r1", delArgv), ev("e2", "AK1", in1, "r2", delArgv),
		))
		assert.Equal(t, []lineVerdict{
			{1, 1, stateMissingID, []string{"e1"}},
			{1, 2, stateMatched, []string{"e2"}},
		}, got.Lines)
		assert.Empty(t, got.Unapproved)
	})

	t.Run("行を試行と行の番号の順に返す", func(t *testing.T) {
		t.Parallel()

		got := verify(verifyIn(t, []sentLine{{2, 1, delArgv, nil}, {1, 2, delArgv, nil}, {1, 1, delArgv, nil}}))
		require.Len(t, got.Lines, 3)
		assert.Equal(t, [][2]int{{1, 1}, {1, 2}, {2, 1}}, [][2]int{
			{got.Lines[0].Attempt, got.Lines[0].Line}, {got.Lines[1].Attempt, got.Lines[1].Line}, {got.Lines[2].Attempt, got.Lines[2].Line},
		})
		assert.Equal(t, 3, got.Counts[stateMissingID])
	})
}

func Test_sessionOf(t *testing.T) {
	t.Parallel()

	sessions := []trailSession{planSession, attempt1, attempt2}
	for name, c := range map[string]struct {
		key     string
		at      time.Time
		want    trailSession
		matched bool
	}{
		"開始の瞬間は窓の中":             {"AK2", attempt2.Start, attempt2, true},
		"開始の1ナノ秒前は窓の外":          {"AK2", attempt2.Start.Add(-time.Nanosecond), trailSession{}, false},
		"終了の瞬間は窓の中":             {"AK2", attempt2.End, attempt2, true},
		"終了の1ナノ秒後は窓の外":          {"AK2", attempt2.End.Add(time.Nanosecond), trailSession{}, false},
		"終了の無い試行は失効の瞬間まで窓の中":    {"AK1", attempt1.CredentialExpiry, attempt1, true},
		"終了の無い試行の失効の1ナノ秒後は窓の外":  {"AK1", attempt1.CredentialExpiry.Add(time.Nanosecond), trailSession{}, false},
		"記録の無い access key":      {"AKX", attempt2.Start, trailSession{}, false},
		"窓の中でも別の session の key": {"AK1", attempt2.Start, trailSession{}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, ok := sessionOf(sessions, trailEvent{AccessKeyID: c.key, Time: c.at})
			assert.Equal(t, c.matched, ok)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_windowEnd(t *testing.T) {
	t.Parallel()

	t.Run("終了の記録が在ればその時刻、無ければ資格情報の失効の時刻", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, attempt2.End, windowEnd(attempt2))
		assert.Equal(t, attempt1.CredentialExpiry, windowEnd(attempt1))
	})
}
