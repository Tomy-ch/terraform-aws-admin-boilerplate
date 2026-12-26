// closed-loop は、閉じた窓の件数と分類とエージェントの種類と時刻と参照だけを、checkout の origin の issue tracker へ送ります（ADR-0703）。
//
//	closed-loop send
//	    閉じて未送出の窓を Feedback Issue として送る。SessionStart の hook が背景で起動する。標準出力に何も出さず、
//	    結果を置き場の send.log に足す。送らずに終える理由（origin・gh・label が無い、別の送出が走っている）は
//	    失敗ではない。
//
//	closed-loop report
//	    置き場のすべての窓の、送出の状態と、段の間の秒数と、所見（閉じていない、打刻が前後しているなど）を標準出力に出す。
//
//	closed-loop send-dry
//	    send が送る予定の宛先と label の候補と題と本文を標準出力に出す。gh を起動せず、送出索引も書かない。
//
//	closed-loop weekly
//	    origin の feedback の Issue を分類ごとに集計し、Markdown の表を標準出力に出す。週次の workflow が Job Summary へ
//	    写す。Issue を読むだけで書き換えない。期間は環境変数 CLOSED_LOOP_FROM と CLOSED_LOOP_TO（YYYY-MM-DD。JST の
//	    完了した日で、両端を含む）で渡し、無ければ直近に完了した月曜から日曜。
//
//	closed-loop mark [<段の名前>]
//	    この道具を動かしている session の開いた窓に、段の時刻を打刻する。session は、エージェントが渡す環境変数から読む。
//	    置き場に書けない sandbox の中では checkout に一時的に置き、次の hook か送出が窓へ移す。
//	    スキルと git の post-commit が make closed-loop-mark で起動する。名前を引数で渡さなければ環境変数
//	    CLOSED_LOOP_MARK から読む（make が名前を shell の本文に埋めないため）。開いた窓が無ければ何もせずに 0 で終える。
//
// 作業ディレクトリをリポジトリ直下として読む。終了コードは、成功と送らずに終えたときが 0、送れなかった窓があるか置き場が
// 読めないときが 1、使い方の誤りが 2。hook はどの終了コードでも作業を止めない（決定24）。
package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"scripts/lib/closedloop"
	"scripts/lib/gitenv"
	"scripts/lib/xerrors"
)

const logFile = "send.log"

var errUsage = xerrors.New("使い方が誤っています（closed-loop send | send-dry | report | weekly | mark [<段の名前>]）")

func main() {
	st, err := closedloop.Open(context.Background(), ".")
	if err != nil {
		fmt.Fprintf(os.Stdout, "closed-loop: %v\n", err)
		os.Exit(1)
	}
	os.Exit(run(os.Args[1:], st, execRun, os.Getenv, os.Stdout))
}

func run(args []string, st closedloop.Store, r runFunc, getenv func(string) string, out io.Writer) int {
	if len(args) > 0 && args[0] == "mark" && len(args) <= 2 {
		name := getenv("CLOSED_LOOP_MARK")
		if len(args) == 2 {
			name = args[len(args)-1]
		}
		return mark(st, sessionOf(getenv), name, out)
	}
	if len(args) != 1 || !slices.Contains([]string{"send", "send-dry", "report", "weekly"}, args[0]) {
		fmt.Fprintf(out, "closed-loop: %v\n", errUsage)
		return 2
	}
	cfg, err := closedloop.LoadConfig(st.Repo)
	if err != nil {
		if args[0] == "weekly" {
			// 週次の出力は Job Summary に載るので、設定の値を含む文言を出さない。
			fmt.Fprintf(out, "closed-loop: %s（%s）\n", closedloop.ErrConfig.Error(), closedloop.ConfigFile)
		} else {
			fmt.Fprintf(out, "closed-loop: %v\n", err)
		}
		return 1
	}
	if args[0] == "weekly" {
		p, err := resolvePeriod(getenv("CLOSED_LOOP_FROM"), getenv("CLOSED_LOOP_TO"), st.Now())
		if err != nil {
			fmt.Fprintf(out, "closed-loop: %v\n", err)
			return 2
		}
		if err := weekly(r, cfg, p, out); err != nil {
			fmt.Fprintf(out, "closed-loop: %v\n", err)
			return 1
		}
		return 0
	}
	if args[0] == "report" {
		return shown(report(st, cfg, out), out)
	}
	if args[0] == "send-dry" {
		return shown(sendDry(st, cfg, r, out), out)
	}
	log, closeLog := openLog(st.Root)
	defer closeLog()
	err = send(st, cfg, r, log)
	switch {
	case err == nil:
		return 0
	case skipped(err):
		fmt.Fprintf(log, "closed-loop: 送らずに終えました: %v\n", err)
		return 0
	default:
		fmt.Fprintf(log, "closed-loop: %v\n", err)
		return 1
	}
}

// shown は、標準出力に出すだけの下位コマンドの終了コードを返します。
func shown(err error, out io.Writer) int {
	if err != nil {
		fmt.Fprintf(out, "closed-loop: %v\n", err)
		return 1
	}
	return 0
}

// sessionEnv は、エージェントが起動するコマンドに session の識別子を渡す環境変数。先に在るものを使う。
var sessionEnv = []string{"CODEX_SESSION_ID", "CODEX_THREAD_ID", "CLAUDE_CODE_SESSION_ID"}

// sessionOf は、この道具を動かしている session の識別子を返します。エージェントの外なら空です。
func sessionOf(getenv func(string) string) string {
	for _, k := range sessionEnv {
		if v := getenv(k); v != "" {
			return v
		}
	}
	return ""
}

// mark は、session の開いた窓に段 name を打刻します。窓が無いのは人の commit などで、誤りではない。
func mark(st closedloop.Store, session, name string, out io.Writer) int {
	err := st.Mark(session, name)
	switch {
	case err == nil, xerrors.Is(err, closedloop.ErrNoWindow):
		return 0
	case xerrors.Is(err, closedloop.ErrMark):
		fmt.Fprintf(out, "closed-loop: %v\n", err)
		return 2
	default:
		fmt.Fprintf(out, "closed-loop: %v\n", err)
		return 1
	}
}

// openLog は、置き場の send.log を追記で開きます。開けなければ捨て先を返します。
func openLog(root string) (io.Writer, func()) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return io.Discard, func() {
			// 捨て先は、閉じる物を持たない。
		}
	}
	f, err := os.OpenFile(filepath.Clean(filepath.Join(root, logFile)), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return io.Discard, func() {
			// 捨て先は、閉じる物を持たない。
		}
	}
	return f, func() { _ = f.Close() }
}

// execRun は、git と gh を、git がリポジトリの位置を決める変数を外した env で起動します。gh の宛先を環境で変えないよう、
// GH_HOST と GH_REPO を外し、GH_HOST を ghHost に固定します。
func execRun(stdin []byte, name string, args ...string) ([]byte, error) {
	env, err := gitenv.Env(os.Environ())
	if err != nil {
		return nil, err
	}
	env = slices.DeleteFunc(env, func(kv string) bool {
		return strings.HasPrefix(kv, "GH_HOST=") || strings.HasPrefix(kv, "GH_REPO=")
	})
	cmd := exec.CommandContext(context.Background(), name, args...) // #nosec G204 -- name は git と gh に限り、引数は本体が組む
	env = append(env, "GH_HOST="+ghHost)
	cmd.Env = env
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	return cmd.Output()
}
