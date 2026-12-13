// Package main は、ops-notification の検証の中身（probe）。検証の driver（scripts/replica-test）が fixture から作った
// 通知の経路の複製に対して、配線の確かめを実行する。段の枠（引数・宣言・記録・公開の行・結果の書き込み）は
// scripts/lib/replica が持ち、ここは確かめの中身だけを持つ。
//
//	replica-probe-ops-notification wiring -decl <宣言> -run <複製の project> -work <作業> -region <region>
//
// aws の要求はどれも読み取りで、message を送りも受けもしない。
package main

import (
	"os"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const tool = "replica-probe-ops-notification"

// steps は、この binary が持つ段。宣言（scripts/replica-test/expected/ops-notification.json）の probes と同じ集合にする。
func steps() map[string]replica.Step {
	return map[string]replica.Step{
		"wiring": {Flags: []string{"region"}, Tool: replica.ToolAWS, Run: wiring},
	}
}

// replicaSet は、この run の複製の識別子。partition とアカウントは run の region の鍵の ARN から取る。
type replicaSet struct {
	partition, account      string
	home, east              place
	heartbeatRole, chatRole string
	chatPolicy              string
}

// place は、1つの region に置いた Topic・鍵・心拍の schedule の組。label は、公開の行の頭の語。
type place struct {
	region, label   string
	topic, keyARN   string
	group, schedule string
}

// readReplica は、記録 rec から、この run の複製の識別子を読みます。2つの鍵の ARN が、rec の region と us-east-1 の同じ
// partition とアカウントの、記録の ID の鍵でないか、名前の output が欠ければ ErrRecord にする。
func readReplica(rec replica.Record) (replicaSet, error) {
	keys := make([][]string, 0, 2)

	for _, k := range []struct{ prefix, region string }{{"", rec.Region}, {"east_", replica.ExtraRegion}} {
		a := strings.Split(rec.Outputs[k.prefix+"key_arn"], ":")
		if len(a) != 6 || a[0] != "arn" || a[1] == "" || a[2] != "kms" || a[3] != k.region || !replica.AccountPattern.MatchString(a[4]) ||
			a[5] != "key/"+rec.Outputs[k.prefix+"key_id"] || !replica.KeyIDPattern.MatchString(rec.Outputs[k.prefix+"key_id"]) {
			return replicaSet{}, xerrors.Wrap(replica.ErrRecord, "鍵の ARN と ID")
		}

		keys = append(keys, a)
	}

	if keys[0][1] != keys[1][1] || keys[0][4] != keys[1][4] {
		return replicaSet{}, xerrors.Wrap(replica.ErrRecord, "2つの鍵の partition とアカウント")
	}

	o := rec.Outputs
	r := replicaSet{
		partition: keys[0][1], account: keys[0][4],
		home: place{
			region: rec.Region, label: "この run の",
			topic: o["topic_name"], keyARN: o["key_arn"], group: o["group_name"], schedule: o["schedule_name"],
		},
		east: place{
			region: replica.ExtraRegion, label: "この run の us-east-1 の",
			topic: o["east_topic_name"], keyARN: o["east_key_arn"], group: o["east_group_name"], schedule: o["east_schedule_name"],
		},
		heartbeatRole: o["heartbeat_role_name"], chatRole: o["chat_role_name"], chatPolicy: o["chat_policy_name"],
	}

	for _, p := range r.places() {
		if p.topic == "" || p.group == "" || p.schedule == "" {
			return replicaSet{}, xerrors.Wrap(replica.ErrRecord, "Topic・schedule group・schedule の名前")
		}
	}

	if r.heartbeatRole == "" || r.chatRole == "" || r.chatPolicy == "" {
		return replicaSet{}, xerrors.Wrap(replica.ErrRecord, "role・policy の名前")
	}

	return r, nil
}

// places は、run の region、us-east-1 の順の置き場を返します。
func (r replicaSet) places() []place {
	return []place{r.home, r.east}
}

// arn は、この run の partition・アカウントの、region（global な service は空）の service の resource の ARN を返します。
func (r replicaSet) arn(service, region, resource string) string {
	return strings.Join([]string{"arn", r.partition, service, region, r.account, resource}, ":")
}

func main() {
	os.Exit(replica.Main(tool, steps(), os.Args[1:], replica.HostEnv()))
}
