package main

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"terraform-aws-boilerplate/scripts/lib/shcall"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var errMakeArgs = xerrors.New("make の起動を読めません")

// makeOptions は、読み飛ばす make の option の閉じた一覧です。-C・-f のように、読む Makefile を変える option は落とす。
var makeOptions = []string{"-k", "-s", "--no-print-directory", "--keep-going", "--silent"}

var (
	makeVarAssign = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=(.*)$`)
	makeGoal      = regexp.MustCompile(`^[A-Za-z0-9_.%/-]+$`)
	jobsOption    = regexp.MustCompile(`^-j[0-9]*$`)
)

// displayCommands は、引数の make を起動ではなく文字として扱うコマンドです。
var displayCommands = []string{"echo", "printf"}

// dynamicArg は、字面で決まらない変数の値の代わりに置く記号の接頭辞です。
const dynamicArg = "job-tools-lint-dynamic-"

// stepMake は、step の run: の1つの make の起動です。Line は workflow の中の行です。
type stepMake struct {
	Point runPoint
	Line  int
	Inv   makeInvocation
	Goals []string
}

// makeEnvKeys は、job の env のうち make に渡す変数です。make の変数は環境から読まれるので、step・job・workflow の env を
// すべて渡す。値が式（${{ }}）の変数は、その値を make が知らないので、記号の値に置く（展開がその値で分岐すれば、要求の
// 集合で検出する）。
func makeEnv(env map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range env {
		if strings.Contains(v, "${{") {
			v = "job-tools-lint-expr-" + k
		}
		out[k] = v
	}
	return out
}

// stepMakes は、run: の本文の make の起動を返します。読めない形（字面で決まらない入口・代入・option、-C・-f、入口の
// 無い make）は位置つきで落とします。
func stepMakes(p runPoint) ([]stepMake, error) {
	calls, err := parseCalls(p.Step.Run)
	if err != nil {
		return nil, xerrors.Wrapf(errMakeArgs, "%s:%d: %v", p.Job.File, p.Step.RunLine, err)
	}
	var out []stepMake
	for _, raw := range calls {
		sm, err := stepMakeOf(p, raw)
		if err != nil {
			return nil, err
		}
		if sm != nil {
			out = append(out, *sm)
		}
	}
	return out, nil
}

// stepMakeOf は、run: の本文の1つの起動 raw が make なら、その起動を返します。make でなければ nil。
func stepMakeOf(p runPoint, raw shCall) (*stepMake, error) {
	line := runLine(p.Step, raw.Line)
	// 位置は誤りを返すときにだけ組む（Job を持たない起動でも、誤りでなければ読める）。
	where := func() string { return p.Job.File + ":" + strconv.Itoa(line) }
	if isCommandQuery(raw) {
		return nil, nil
	}
	c, _, cleared, err := unwrapCallEnv(raw)
	if err != nil {
		return nil, xerrors.Wrapf(errMakeArgs, "%s: %v", where(), err)
	}
	if cleared && c.Name() == "make" {
		return nil, xerrors.Wrapf(errMakeArgs, "%s: env -i か変数を消す置換の後ろの make は、env を写せないので読めません", where())
	}
	if c.Name() != "make" {
		// make を、読めない前置き（sudo・timeout・xargs など）の引数として起動する形は、検査から黙って外さずに落とす。
		if !slices.Contains(displayCommands, raw.Name()) && slices.Contains(raw.Words[1:], "make") {
			return nil, xerrors.Wrapf(errMakeArgs, "%s: %s の引数の make は読めません", where(), raw.Name())
		}
		return nil, nil
	}
	inv := makeInvocation{Env: makeEnv(p.Env)}
	for k, v := range c.Assigns {
		if v == shcall.DynamicValue {
			return nil, xerrors.Wrapf(errMakeArgs, "%s: make の前置きの %s の値が字面で決まりません", where(), k)
		}
		inv.Env[k] = v
	}
	goals, err := stepMakeArgs(c, &inv, where)
	if err != nil {
		return nil, err
	}
	if len(goals) == 0 {
		return nil, xerrors.Wrapf(errMakeArgs, "%s: make の入口がありません", where())
	}
	return &stepMake{Point: p, Line: line, Inv: inv, Goals: goals}, nil
}

// stepMakeArgs は、make の起動 c の引数を inv の Args に足し、入口を返します。where は誤りに添える位置を返す。
func stepMakeArgs(c shCall, inv *makeInvocation, where func() string) ([]string, error) {
	var goals []string
	for i := 1; i < len(c.Words); i++ {
		w := c.Words[i]
		if !c.Literal[i] {
			// 変数の代入の値だけが字面で決まらない形は、値を記号に置いて読む（値は make の入口と道具を選ばないと
			// みなす。値が起動を変えれば、展開の結果が記号を含んで、要求の照合で落ちる）。
			m := makeVarAssign.FindStringSubmatch(c.Prefix[i])
			if m == nil {
				return nil, xerrors.Wrapf(errMakeArgs, "%s: make の引数 %d が字面で決まりません", where(), i)
			}
			inv.Args = append(inv.Args, m[1]+"="+dynamicArg+m[1])
			continue
		}
		switch {
		case strings.HasPrefix(w, "-"):
			if !slices.Contains(makeOptions, w) {
				return nil, xerrors.Wrapf(errMakeArgs, "%s: make の option %s は読めません", where(), w)
			}
			inv.Args = append(inv.Args, w)
		case makeVarAssign.MatchString(w):
			inv.Args = append(inv.Args, w)
		case makeGoal.MatchString(w):
			inv.Args = append(inv.Args, w)
			goals = append(goals, w)
		default:
			return nil, xerrors.Wrapf(errMakeArgs, "%s: make の引数 %q は読めません", where(), w)
		}
	}
	return goals, nil
}

// runLine は、run: の本文の中の行を、workflow の中の行にします。ブロックの scalar の本文は、run: の次の行から始まる。
func runLine(s *wfStep, inner int) int {
	if s.RunBlock {
		return s.RunLine + inner
	}
	return s.RunLine + inner - 1
}

// checkChildArgs は、子の make の引数が、読む形（閉じた一覧の option・NAME=値・入口）だけかを確かめます。:= などの
// コマンドラインの代入の形は、展開を制御する変数の検査を通り抜けるので落とす。
func checkChildArgs(args []string) error {
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, "-"):
			// -j<数> は並列の度合いで、何を走らせるかを変えない。recipe の子の make に限って読む。
			if !slices.Contains(makeOptions, a) && !jobsOption.MatchString(a) {
				return xerrors.Wrapf(errMakeArgs, "子の make の option %s は読めません", a)
			}
		case makeVarAssign.MatchString(a), makeGoal.MatchString(a):
		default:
			return xerrors.Wrapf(errMakeArgs, "子の make の引数 %q は読めません", a)
		}
	}
	return nil
}
