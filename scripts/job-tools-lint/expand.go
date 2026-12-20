package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// recordEnv は、この道具を make の SHELL として起動したときに、記録を書くファイルを渡す環境変数です。
const recordEnv = "JOB_TOOLS_LINT_RECORD"

var errExpand = xerrors.New("make の入口を展開できません")

// expansion は、1つの make の起動を make -n で展開した結果です。Lines は make が出した recipe の行、Records は SHELL として
// 渡された（実行しなかった）コマンドです。$(MAKE) を含む行と $(shell ...) が Records に入ります。
type expansion struct {
	Lines   []string
	Records []string
}

// makeInvocation は、job の step の1つの make の起動です。Args は option・変数の代入・入口の並びのまま、Env は step に届く
// env のうち make に渡すものです。
type makeInvocation struct {
	Args []string
	Env  map[string]string
}

// expander は、make -n を、記録の道具だけを PATH に置いた環境で走らせます。make 自身は絶対パスで起動し、recipe の行は
// 実行させない（-n）。-n でも実行される行（$(MAKE) を含む行）と $(shell ...) は、SHELL に渡した記録の道具が受ける。
type expander struct {
	repo     string
	recorder string
	emptyDir string
}

func newExpander(repo, recorder, emptyDir string) (*expander, error) {
	for _, p := range []string{repo, recorder, emptyDir} {
		if !filepath.IsAbs(p) {
			return nil, xerrors.Wrapf(errExpand, "%s が絶対パスではありません", p)
		}
	}
	return &expander{repo: repo, recorder: recorder, emptyDir: emptyDir}, nil
}

// recordName は、記録のファイルの、一時のディレクトリの中の名前です。
const recordName = "record"

// reservedVars は、展開を制御する変数です。workflow の引数か env がこれを渡すと、記録の役（SHELL）か空の PATH を差し替えて、
// recipe を実行させない前提が崩れるので、make を起動する前に落とす。
var reservedVars = []string{"SHELL", ".SHELLFLAGS", "PATH", "MAKEFLAGS", "MFLAGS", "GNUMAKEFLAGS", "MAKELEVEL", "MAKE",
	"MAKEFILES", "MAKE_RESTARTS", "HOME", recordEnv}

// checkReserved は、make の引数と env が、展開を制御する変数を渡さないことを確かめます。
func checkReserved(inv makeInvocation) error {
	for _, a := range inv.Args {
		if m := makeVarAssign.FindStringSubmatch(a); m != nil && slices.Contains(reservedVars, m[1]) {
			return xerrors.Wrapf(errExpand, "make の引数が、展開を制御する変数 %s を渡します", m[1])
		}
		if strings.HasPrefix(a, ".SHELLFLAGS=") {
			return xerrors.Wrapf(errExpand, "make の引数が、展開を制御する変数 .SHELLFLAGS を渡します")
		}
	}
	for k := range inv.Env {
		if slices.Contains(reservedVars, k) {
			return xerrors.Wrapf(errExpand, "make の env が、展開を制御する変数 %s を渡します", k)
		}
	}
	return nil
}

func (e *expander) expand(ctx context.Context, inv makeInvocation) (expansion, error) {
	if err := checkReserved(inv); err != nil {
		return expansion{}, err
	}
	tmp, err := os.OpenRoot(os.TempDir())
	if err != nil {
		return expansion{}, xerrors.Wrapf(errExpand, "一時のディレクトリ: %v", err)
	}
	defer func() { _ = tmp.Close() }()
	dir, err := os.MkdirTemp(tmp.Name(), "job-tools-lint-record-*")
	if err != nil {
		return expansion{}, xerrors.Wrapf(errExpand, "記録のディレクトリ: %v", err)
	}
	defer func() { _ = tmp.RemoveAll(filepath.Base(dir)) }()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return expansion{}, xerrors.Wrapf(errExpand, "記録のディレクトリ: %v", err)
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(recordName, nil, 0o600); err != nil {
		return expansion{}, xerrors.Wrapf(errExpand, "記録のファイル: %v", err)
	}
	recPath := filepath.Join(dir, recordName)

	// 固定の値は、workflow からの値の後ろに置く（同じ名前は後ろが勝つ。checkReserved が先に衝突を落とす）。
	args := append(append([]string{"-n"}, inv.Args...), "SHELL="+e.recorder, ".SHELLFLAGS=-c")
	// make は、この道具の PATH で探す（子の PATH は空のディレクトリで、recipe の起動を実行させない）。
	cmd := exec.CommandContext(ctx, "make", args...) //nolint:gosec // G204: 名前は make のリテラルで、引数は workflow から読んだ入口と変数の代入（make の option は閉じた一覧で読む）と -n・SHELL・.SHELLFLAGS の固定値。子の PATH は空で recipe を実行させない。make を引数の列なしで起動できるようになれば外す
	cmd.Dir = e.repo
	keys := make([]string, 0, len(inv.Env))
	for k := range inv.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var env []string
	for _, k := range keys {
		env = append(env, k+"="+inv.Env[k])
	}
	env = append(env, "PATH="+e.emptyDir, "HOME="+e.emptyDir, recordEnv+"="+recPath, "MAKEFLAGS=", "MAKELEVEL=")
	cmd.Env = env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return expansion{}, xerrors.Wrapf(errExpand, "make %s: %v: %s", strings.Join(inv.Args, " "), err, strings.TrimSpace(stderr.String()))
	}
	raw, err := root.ReadFile(recordName)
	if err != nil {
		return expansion{}, xerrors.Wrapf(errExpand, "記録のファイル: %v", err)
	}
	lines, err := joinRecipeLines(stdout.String())
	if err != nil {
		return expansion{}, xerrors.Wrapf(errExpand, "make %s の出力: %v", strings.Join(inv.Args, " "), err)
	}
	return expansion{Lines: lines, Records: splitRecords(raw)}, nil
}

// joinRecipeLines は、make -n の出力を、recipe の行の単位に戻します。make は recipe の行の \ の継続をそのまま出す。
func joinRecipeLines(out string) ([]string, error) {
	var lines []string
	var cur strings.Builder
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		l := sc.Text()
		if strings.HasSuffix(l, "\\") {
			cur.WriteString(strings.TrimSuffix(l, "\\"))
			cur.WriteString(" ")
			continue
		}
		cur.WriteString(l)
		if s := strings.TrimSpace(cur.String()); s != "" {
			lines = append(lines, s)
		}
		cur.Reset()
	}
	if err := sc.Err(); err != nil {
		return nil, err // 途中で読めなければ、それより後ろの recipe の要求が黙って消える
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		lines = append(lines, s)
	}
	return lines, nil
}

// recordSep は、記録の1件の区切りです。コマンドは改行を含みうるので、NUL で区切る。
const recordSep = "\x00"

func splitRecords(raw []byte) []string {
	var out []string
	for _, r := range strings.Split(string(raw), recordSep) {
		if r != "" {
			out = append(out, r)
		}
	}
	return out
}

// recordMain は、SHELL として起動されたときの本体です。args は SHELL に渡された引数（.SHELLFLAGS の -c とコマンド）です。
// コマンドを記録し、問い合わせの閉じた一覧に当たる $(shell ...) には、決めた値を返します。コマンドは実行しない。
func recordMain(args []string, recPath string, stdout, stderr io.Writer) int {
	if len(args) != 2 || args[0] != "-c" {
		fmt.Fprintf(stderr, "job-tools-lint record: SHELL の引数が -c とコマンドの2つではありません: %q\n", args)
		return 2
	}
	root, err := os.OpenRoot(filepath.Dir(recPath))
	if err != nil {
		fmt.Fprintf(stderr, "job-tools-lint record: %v\n", err)
		return 2
	}
	defer func() { _ = root.Close() }()
	f, err := root.OpenFile(filepath.Base(recPath), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintf(stderr, "job-tools-lint record: %v\n", err)
		return 2
	}
	defer func() { _ = f.Close() }()
	if _, err := f.WriteString(args[1] + recordSep); err != nil {
		fmt.Fprintf(stderr, "job-tools-lint record: %v\n", err)
		return 2
	}
	if v, ok := queryAnswer(args[1]); ok {
		fmt.Fprint(stdout, v)
	}
	return 0
}

// queryAnswer は、$(shell ...) の問い合わせの閉じた一覧に、決めた戻り値を返します。mise where は記号のパスを返す（連結した
// パスがもっともらしい別の場所を指さないように）。
func queryAnswer(cmd string) (string, bool) {
	f, ok := queryWords(cmd)
	if ok && len(f) == 3 && f[0] == "mise" && f[1] == "where" {
		return "/job-tools-lint/mise-where/" + strings.ReplaceAll(f[2], "/", "_"), true
	}
	return "", false
}
