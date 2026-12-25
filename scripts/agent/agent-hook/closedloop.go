package main

import (
	"context"
	"fmt"
	"os/exec"
	"syscall"
	"time"

	"scripts/agent/agent-hook/internal/hookpayload"
	"scripts/lib/agentrules"
	"scripts/lib/closedloop"
	"scripts/lib/xerrors"
)

// closed-loop の固定の1行。
const (
	msgClosedLoopPrefix = "agent-hook: closed-loop: "
	msgSpawn            = msgClosedLoopPrefix + "送出を起動できません"
	msgClosedLoopOther  = msgClosedLoopPrefix + "打刻できません"
)

// sendTarget は、送出の make の target。
const sendTarget = "closed-loop-send"

// closedLoopDeadline は、closed-loop の全体の期限。SessionEnd の hook の timeout より短くし、エージェントに打ち切られる前に、
// 期限切れを固定の1行で知らせる。
const closedLoopDeadline = 2 * time.Second

// writeMargin は、期限のうち、ロックを取った後の書き込みに残す時間。ロックの待ちはその手前で打ち切る。
const writeMargin = 300 * time.Millisecond

// closedLoopKinds は、hook の event の名前から、打刻の事象の種類への写し。
var closedLoopKinds = map[string]string{
	agentrules.EventSessionStart: closedloop.EventSessionStart,
	agentrules.EventPreCompact:   closedloop.EventPreCompact,
	agentrules.EventSessionEnd:   closedloop.EventSessionEnd,
}

// runClosedLoop は、hook の事象を、binary を照らした木（prepare）のclone の打刻の置き場へ反映し（ADR-0703 決定4・8）、SessionStart では
// 送出を待たずに切り離して起動します（決定12）。どの誤りでも exit 0 で stdout に何も出さない（決定24）。
//
// エージェントは表の側の -agent で決め、hook の入力からは推さない。fork は新しい session なので startup として窓を開く。
// 子の session かどうかを hook の入力から決める手立てが無いので、どの事象も子でないとして渡す（決定5）。
func runClosedLoop(ctx context.Context, args []string, p hookpayload.Payload, e env) int {
	agent, repo, msg := prepare(ctx, "closed-loop", args, p, e)
	if msg != "" {
		return quietFail(e, msg)
	}
	kind, ok := closedLoopKinds[p.HookEventName]
	if !ok {
		return quietFail(e, msgPayload)
	}
	source := p.Source
	if source == "fork" {
		source = "startup"
	}
	ev := closedloop.Event{
		Kind: kind, Agent: agent, SessionID: p.SessionID, Source: source, Trigger: p.Trigger, Transcript: p.TranscriptPath,
	}
	if err := e.onEvent(ctx, repo, ev); xerrors.Is(err, context.DeadlineExceeded) {
		return quietFail(e, msgDeadline)
	} else if err != nil {
		fmt.Fprintln(e.stderr, closedLoopMsg(err))
	}
	if kind == closedloop.EventSessionStart && e.spawnSend(ctx, repo) != nil {
		fmt.Fprintln(e.stderr, msgSpawn)
	}

	return exitOK
}

// closedLoopMsg は、打刻の誤りを、種類だけの固定の1行にします。包んだ文は識別子の値を含みうるので出さない。
func closedLoopMsg(err error) string {
	for _, s := range []error{closedloop.ErrEvent, closedloop.ErrBusy, closedloop.ErrStore} {
		if xerrors.Is(err, s) {
			return msgClosedLoopPrefix + s.Error()
		}
	}

	return msgClosedLoopOther
}

// storeEvent は env.onEvent の実物です。ロックの待ちを、ctx の期限から書き込みの分（writeMargin）を引いた残りに縮める。
// ロックを取った後は最後まで書き、途中で見捨てない。残りが無ければ打刻せずに context.DeadlineExceeded を返す。
func storeEvent(ctx context.Context, repo string, ev closedloop.Event) error {
	common, err := closedloop.CommonDir(ctx, repo)
	if ctx.Err() != nil {
		return xerrors.Wrap(context.DeadlineExceeded, "打刻")
	}
	if err != nil {
		return err
	}
	s := closedloop.NewStore(repo, common)
	if deadline, ok := ctx.Deadline(); ok {
		s.LockWait = time.Until(deadline) - writeMargin
		if s.LockWait <= 0 {
			return xerrors.Wrap(context.DeadlineExceeded, "打刻")
		}
	}

	return s.OnEvent(ev, false)
}

// spawnSend は env.spawnSend の実物です。木 repo の `make -s closed-loop-send` を、新しい session で、標準入出力を
// /dev/null にして起動し、待たずに手放す。hook の期限で止めないよう、取り消されない ctx で起動する。
func spawnSend(ctx context.Context, repo string) error {
	cmd := exec.CommandContext(context.WithoutCancel(ctx), "make", "-s", "-C", repo, sendTarget) //nolint:gosec // G204: 引数は固定の target と、git が答えた作業ツリーの直下
	cmd.Dir = repo
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return xerrors.Wrap(err, sendTarget)
	}

	return xerrors.Wrap(cmd.Process.Release(), sendTarget)
}
