// Package main は、ops-ledger の検証の中身（probe）。検証の driver（scripts/replica-test）が fixture から作った記録の Bucket の
// 複製に対して、ops-ledger に固有の確かめを段ごとに実行する。段の枠（引数・宣言・記録・公開の行・結果の書き込み）は
// scripts/lib/replica が持ち、ここは確かめの中身だけを持つ。段の間の順序は検証の入口（scripts/replica-run）が持つ。
//
//	replica-probe-ops-ledger settings -decl <宣言> -run <複製の project> -work <作業> -region <region>
//	replica-probe-ops-ledger write -decl <宣言> -run <複製の project> -work <作業> -region <region>
//	replica-probe-ops-ledger lock -decl <宣言> -run <複製の project> -work <作業> -region <region>
//
// 要求の主体は検証の role で、fixture が複製の唯一の書き手（env sandbox の apply）に置く。aws の書き込みは、書き手の条件付きの
// 書き込みと、否定の確かめの要求に限る（ADR-0702 決定26・27）。拒まれなければ害のある要求の順は、write.go と lock.go が持つ。
// 複製を消す操作は持たない。
package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const tool = "replica-probe-ops-ledger"

// clock は、段が時刻を読む口。
type clock struct {
	now func() time.Time
}

// steps は、この binary が持つ段。宣言（scripts/replica-test/expected/ops-ledger.json）の probes と同じ集合にする
// （違えば、どの段の起動も 2 で終える）。
func steps(c clock) map[string]replica.Step {
	return map[string]replica.Step{
		"settings": {Flags: []string{"region"}, Tool: replica.ToolAWS, Run: settings},
		"write":    {Flags: []string{"region"}, Tool: replica.ToolAWS, Run: write(c)},
		"lock":     {Flags: []string{"region"}, Tool: replica.ToolAWS, Run: lock(c)},
	}
}

// ledger は、この run の複製の記録の Bucket と、2つの鍵の ARN。
type ledger struct {
	bucket, region          string
	keyARN, accessLogKeyARN string
}

// readLedger は、記録 rec から ledger を読みます。2つの鍵の ARN が、rec の region の同じ partition と同じアカウントの、記録の
// ID の鍵でないか、Bucket の名前が無ければ replica.ErrRecord にする。
func readLedger(rec replica.Record) (ledger, error) {
	var partition, account string

	for _, k := range []string{"kms_key", "access_log_kms_key"} {
		a := strings.Split(rec.Outputs[k+"_arn"], ":")
		if len(a) != 6 || a[0] != "arn" || a[1] == "" || a[2] != "kms" || a[3] != rec.Region || !replica.AccountPattern.MatchString(a[4]) ||
			(account != "" && (a[1] != partition || a[4] != account)) || !replica.KeyIDPattern.MatchString(rec.Outputs[k+"_id"]) || a[5] != "key/"+rec.Outputs[k+"_id"] {
			return ledger{}, xerrors.Wrap(replica.ErrRecord, "鍵の ARN")
		}

		partition, account = a[1], a[4]
	}

	if rec.Outputs["bucket_name"] == "" {
		return ledger{}, xerrors.Wrap(replica.ErrRecord, "記録の Bucket の名前")
	}

	return ledger{bucket: rec.Outputs["bucket_name"], region: rec.Region, keyARN: rec.Outputs["kms_key_arn"], accessLogKeyARN: rec.Outputs["access_log_kms_key_arn"]}, nil
}

// passed は、同じ run の段 step の結果が 0（合う）かを返します。結果が無いか、読めないか、0 でなければ false を返す。
// 読み方は、検証の driver の verdict と同じ（前後の空白を除いた整数）にする。違えば、verdict が合格と読む結果を、ここが
// 不合格と読んで、確かめを省いたまま全体が合格になる。
func passed(s *replica.Stage, step string) bool {
	raw, err := s.Env.ReadFile(filepath.Join(s.Args.Work, replica.ResultsDir, step))
	if err != nil {
		return false
	}

	code, err := strconv.Atoi(strings.TrimSpace(string(raw)))

	return err == nil && code == 0
}

func main() {
	os.Exit(replica.Main(tool, steps(clock{now: time.Now}), os.Args[1:], replica.HostEnv()))
}
