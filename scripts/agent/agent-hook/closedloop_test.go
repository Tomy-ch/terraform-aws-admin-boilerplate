package main

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/agentrules"
	"scripts/lib/closedloop"
	"scripts/lib/xerrors"
)

// loopEvent は、closed-loop の hook の入力。
func loopEvent(cwd, event, session string, extra map[string]any) map[string]any {
	in := map[string]any{"cwd": cwd, "hook_event_name": event, "session_id": session, "transcript_path": "/t/" + marker}
	for k, v := range extra {
		in[k] = v
	}

	return in
}

// loopStep は、closed-loop へ流す1つの事象。
type loopStep struct {
	event string
	extra map[string]any
}

// windows は、木 root の打刻の置き場の窓を返します。
func windows(t *testing.T, root string) []closedloop.Window {
	t.Helper()
	st, err := closedloop.Open(t.Context(), root)
	require.NoError(t, err)
	ws, err := st.Windows()
	require.NoError(t, err)

	return ws
}

// initRepo は、dir を git のリポジトリにします。
func initRepo(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", "init", "-q", dir)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

// openCount は、閉じていない窓の数を返します。
func openCount(ws []closedloop.Window) int {
	n := 0
	for _, w := range ws {
		if w.Closed == 0 {
			n++
		}
	}

	return n
}

func Test_runClosedLoop(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		start := func(source string) loopStep { return loopStep{"SessionStart", map[string]any{"source": source}} }
		compact := func(trigger string) loopStep { return loopStep{"PreCompact", map[string]any{"trigger": trigger}} }
		end := loopStep{"SessionEnd", map[string]any{"reason": "other"}}
		cases := []struct {
			name   string
			steps  []loopStep
			total  int
			open   int
			spawns int
		}{
			{name: "startup は窓を1つ開く", steps: []loopStep{start("startup")}, total: 1, open: 1, spawns: 1},
			{name: "resume は同じ窓を続ける", steps: []loopStep{start("startup"), start("resume")}, total: 1, open: 1, spawns: 2},
			{name: "SessionEnd の後の resume は新しい窓を開く", steps: []loopStep{start("startup"), end, start("resume")}, total: 2, open: 1, spawns: 2},
			{name: "clear は前の窓を閉じ、新しい窓を開く", steps: []loopStep{start("startup"), start("clear")}, total: 2, open: 1, spawns: 2},
			{name: "手動の圧縮は窓を切り替える", steps: []loopStep{start("startup"), compact("manual")}, total: 2, open: 1, spawns: 1},
			{name: "自動の圧縮は窓を変えない", steps: []loopStep{start("startup"), compact("auto")}, total: 1, open: 1, spawns: 1},
			{name: "SessionEnd は窓を閉じ、送出を起動しない", steps: []loopStep{start("startup"), end}, total: 1, open: 0, spawns: 1},
			{name: "fork は startup として新しい窓を開く", steps: []loopStep{start("fork")}, total: 1, open: 1, spawns: 1},
		}
		for _, agent := range []string{agentrules.AgentClaude, agentrules.AgentCodex} {
			for _, tc := range cases {
				t.Run(agent+": "+tc.name, func(t *testing.T) {
					t.Parallel()
					checkLoopSteps(t, agent, tc.steps, tc.total, tc.open, tc.spawns)
				})
			}
		}

		t.Run("Claude Code は、hook の cwd が別の木でも、binary を照らした CLAUDE_PROJECT_DIR の木に打刻し、そこで送出を起動する", func(t *testing.T) {
			t.Parallel()
			root, id := hookTree(t)
			other, _ := hookTree(t)
			e, r, _, errb := hookEnv(root, id)
			e.lookup = func(context.Context) func(string) (string, error) {
				return func(dir string) (string, error) {
					if strings.HasPrefix(dir, other) {
						return other, nil
					}

					return root, nil
				}
			}
			in := hookInput(t, loopEvent(filepath.Join(other, "docs"), "SessionStart", "s1", map[string]any{"source": "startup"}))
			assert.Equal(t, 0, runClosedLoop(t.Context(), hookFlags(agentrules.AgentClaude), in, e))
			assert.Len(t, windows(t, root), 1)
			assert.Empty(t, windows(t, other))
			assert.Equal(t, []string{root}, r.spawns)
			assert.Empty(t, errb.String())
		})

		t.Run("hook の入力の欄を打刻の事象へ写し、エージェントは表の側の引数で決める", func(t *testing.T) {
			t.Parallel()
			root, id := hookTree(t)
			e, r, _, _ := hookEnv(root, id)
			in := hookInput(t, loopEvent(root, "PreCompact", "s9", map[string]any{"trigger": "auto", "agent_type": "claude"}))
			assert.Equal(t, 0, runClosedLoop(t.Context(), hookFlags(agentrules.AgentCodex), in, e))
			assert.Equal(t, []closedloop.Event{{
				Kind: closedloop.EventPreCompact, Agent: agentrules.AgentCodex, SessionID: "s9", Trigger: "auto", Transcript: "/t/" + marker,
			}}, r.events)
		})
	})

	t.Run("異常系", checkClosedLoopErrors)
}

// checkLoopSteps は、steps の事象を順に流した後の窓の数・開いた窓の数・送出の起動の数を確かめます。窓はどれも agent の
// session s1 のもので、stdout と stderr には何も出さない。
func checkLoopSteps(t *testing.T, agent string, steps []loopStep, total, open, spawns int) {
	t.Helper()
	root, id := hookTree(t)
	e, r, out, errb := hookEnv(root, id)
	for _, s := range steps {
		in := hookInput(t, loopEvent(filepath.Join(root, "docs"), s.event, "s1", s.extra))
		assert.Equal(t, 0, runClosedLoop(t.Context(), hookFlags(agent), in, e))
	}
	ws := windows(t, root)
	assert.Len(t, ws, total)
	assert.Equal(t, open, openCount(ws))
	for _, w := range ws {
		assert.Equal(t, agent, w.Agent)
		assert.Equal(t, "s1", w.SessionID)
	}
	assert.Len(t, r.spawns, spawns)
	for _, s := range r.spawns {
		assert.Equal(t, root, s)
	}
	assert.Empty(t, out.String())
	assert.Empty(t, errb.String())
}

func Test_storeEvent(t *testing.T) {
	t.Parallel()

	start := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: agentrules.AgentCodex, SessionID: "s1", Source: "startup"}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("期限の無い ctx なら、既定の待ちで打刻する", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			initRepo(t, root)
			require.NoError(t, storeEvent(context.Background(), root, start))
			assert.Len(t, windows(t, root), 1)
		})

		t.Run("期限に書き込みの分が残っていれば打刻する", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			initRepo(t, root)
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			require.NoError(t, storeEvent(ctx, root, start))
			assert.Len(t, windows(t, root), 1)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("期限に書き込みの分が残っていなければ、打刻せずに DeadlineExceeded", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			initRepo(t, root)
			ctx, cancel := context.WithTimeout(t.Context(), writeMargin/2)
			defer cancel()
			require.ErrorIs(t, storeEvent(ctx, root, start), context.DeadlineExceeded)
			assert.NoDirExists(t, filepath.Join(root, ".git", closedloop.Dir))
		})

		t.Run("ロックの持ち主がいれば、期限から書き込みの分を引いた残りだけ待ち、期限の前に ErrBusy", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			initRepo(t, root)
			release, ok, err := closedloop.TryLock(filepath.Join(root, ".git", closedloop.Dir, "state.lock"))
			require.NoError(t, err)
			require.True(t, ok)
			defer release()
			ctx, cancel := context.WithTimeout(t.Context(), writeMargin+time.Second)
			defer cancel()
			require.ErrorIs(t, storeEvent(ctx, root, start), closedloop.ErrBusy)
			// 期限の前に返ることの余裕は、構造上 writeMargin だけである。
			assert.NoError(t, ctx.Err(), "期限の前に返る")
			assert.Empty(t, windows(t, root))
		})
	})
}

func Test_closedLoopMsg(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct {
			err  error
			want string
		}{
			"事象の誤り":    {err: xerrors.Wrapf(closedloop.ErrEvent, "agent=%q", marker), want: msgClosedLoopPrefix + closedloop.ErrEvent.Error()},
			"ロックの誤り":   {err: closedloop.ErrBusy, want: msgClosedLoopPrefix + closedloop.ErrBusy.Error()},
			"置き場の誤り":   {err: xerrors.Wrap(closedloop.ErrStore, marker), want: msgClosedLoopPrefix + closedloop.ErrStore.Error()},
			"読めない一時置き": {err: closedloop.ErrStaged, want: msgClosedLoopPrefix + closedloop.ErrStaged.Error()},
			"ほかの誤りの包み": {err: xerrors.New(marker), want: msgClosedLoopOther},
		} {
			t.Run(name+"は種類だけの固定の1行", func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, tc.want, closedLoopMsg(tc.err))
			})
		}
	})
}

func Test_spawnSend(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("取り消し済みの ctx でも送出を起動する", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			initRepo(t, root)
			done := filepath.Join(root, "sent")
			require.NoError(t, os.WriteFile(filepath.Join(root, "Makefile"), []byte("closed-loop-send:\n\t@echo ok > "+done+"\n"), 0o600))
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			require.NoError(t, spawnSend(ctx, root))
			assert.Eventually(t, func() bool {
				_, err := os.Stat(done)
				return err == nil
			}, 10*time.Second, 50*time.Millisecond)
		})

		t.Run("木の make closed-loop-send を待たずに起動し、hook の ctx が終わっても止めない", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			initRepo(t, root)
			done := filepath.Join(root, "sent")
			mk := "closed-loop-send:\n\t@sleep 1; echo ok > " + done + "\n"
			require.NoError(t, os.WriteFile(filepath.Join(root, "Makefile"), []byte(mk), 0o600))
			ctx, cancel := context.WithCancel(t.Context())
			began := time.Now()
			require.NoError(t, spawnSend(ctx, root))
			cancel()
			assert.Less(t, time.Since(began), 900*time.Millisecond, "送出の終わりを待たない")
			assert.Eventually(t, func() bool {
				b, err := os.ReadFile(done) //nolint:gosec // G304: テストの一時ディレクトリの中
				return err == nil && strings.TrimSpace(string(b)) == "ok"
			}, 10*time.Second, 50*time.Millisecond)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("木のディレクトリが無ければ起動の誤りを返す", func(t *testing.T) {
			t.Parallel()
			_, err := exec.LookPath("make")
			require.NoError(t, err, "make が在り、ディレクトリが無いことだけが誤りの原因である")
			require.ErrorIs(t, spawnSend(t.Context(), filepath.Join(t.TempDir(), "missing")), fs.ErrNotExist)
		})
	})
}

// checkClosedLoopErrors は、Test_runClosedLoop の「異常系」を確かめます。
func checkClosedLoopErrors(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		agent  string
		id     string
		in     func(root string) map[string]any
		msg    string
		events int
	}{
		{name: "binary が古い", id: "stale", in: func(root string) map[string]any {
			return loopEvent(root, "SessionStart", "s1", map[string]any{"source": "startup"})
		}, msg: msgStale},
		{name: "知らない event", in: func(root string) map[string]any { return loopEvent(root, "Stop", "s1", nil) }, msg: msgPayload},
		{name: "Codex で cwd が作業ツリーの外", agent: agentrules.AgentCodex, in: func(root string) map[string]any {
			return loopEvent(root+"-outside", "SessionEnd", "s1", nil)
		}, msg: msgLookup},
		{name: "形の誤った session_id", in: func(root string) map[string]any {
			return loopEvent(root, "SessionEnd", "../"+marker, nil)
		}, msg: msgClosedLoopPrefix + closedloop.ErrEvent.Error(), events: 1},
		{name: "知らない source", in: func(root string) map[string]any {
			return loopEvent(root, "SessionStart", "s1", map[string]any{"source": marker})
		}, msg: msgClosedLoopPrefix + closedloop.ErrEvent.Error(), events: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name+"なら、置き場を変えず、stdout に何も出さず、固定の1行を stderr に出して 0", func(t *testing.T) {
			t.Parallel()
			root, id := hookTree(t)
			if tc.id != "" {
				id = tc.id
			}
			agent := tc.agent
			if agent == "" {
				agent = agentrules.AgentClaude
			}
			e, r, out, errb := hookEnv(root, id)
			assert.Equal(t, 0, runClosedLoop(t.Context(), hookFlags(agent), hookInput(t, tc.in(root)), e))
			assert.Empty(t, windows(t, root))
			assert.Len(t, r.events, tc.events)
			assert.Empty(t, out.String())
			assert.Equal(t, tc.msg+"\n", errb.String())
			assert.NotContains(t, errb.String(), marker)
		})
	}

	t.Run("打刻に入った後で期限が残っていなければ、送出を起動せず、固定の1行を stderr に出して 0", func(t *testing.T) {
		t.Parallel()
		root, id := hookTree(t)
		e, r, out, errb := hookEnv(root, id)
		entered := false
		e.onEvent = func(context.Context, string, closedloop.Event) error {
			entered = true

			return xerrors.Wrap(context.DeadlineExceeded, marker)
		}
		in := hookInput(t, loopEvent(root, "SessionStart", "s1", map[string]any{"source": "startup"}))
		assert.Equal(t, 0, runClosedLoop(t.Context(), hookFlags(agentrules.AgentClaude), in, e))
		assert.True(t, entered, "打刻に入った後の期限切れである")
		assert.Empty(t, r.spawns)
		assert.Empty(t, out.String())
		assert.Equal(t, msgDeadline+"\n", errb.String())
	})

	t.Run("SessionStart の打刻に失敗しても送出は起動し、送出の起動に失敗しても 0", func(t *testing.T) {
		t.Parallel()
		root, id := hookTree(t)
		e, _, out, errb := hookEnv(root, id)
		e.onEvent = func(context.Context, string, closedloop.Event) error { return xerrors.Wrap(closedloop.ErrBusy, marker) }
		spawned := 0
		e.spawnSend = func(context.Context, string) error {
			spawned++

			return xerrors.New(marker)
		}
		in := hookInput(t, loopEvent(root, "SessionStart", "s1", map[string]any{"source": "startup"}))
		assert.Equal(t, 0, runClosedLoop(t.Context(), hookFlags(agentrules.AgentClaude), in, e))
		assert.Equal(t, 1, spawned)
		assert.Empty(t, out.String())
		assert.Equal(t, msgClosedLoopPrefix+closedloop.ErrBusy.Error()+"\n"+msgSpawn+"\n", errb.String())
	})
}
