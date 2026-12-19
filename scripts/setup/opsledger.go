package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/zclconf/go-cty/cty"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	opsLedgerModule = "ops_ledger"
	// opsLedgerDescribeSid は、記録の鍵の Key Policy の、別のアカウントの root に alias を指した DescribeKey だけを許す文の
	// Sid（modules/kms の describe_key_accounts）。
	opsLedgerDescribeSid = "CrossAccountDescribeKey"
)

type opsLedgerNames struct {
	bucket       string
	alias        string
	aliasARN     string
	keyARNPrefix string
}

// Bucket 名と alias は `usecases/ops-ledger` の命名規則に合わせる。
func opsLedgerNamesOf(project, region string, la auditCaller) opsLedgerNames {
	base := project + "-" + auditEnv + "-ops-ledger"
	kms := "arn:" + la.partition + ":kms:" + region + ":" + la.account + ":"

	return opsLedgerNames{
		bucket:       base + "-" + la.account + "-" + region + "-an",
		alias:        "alias/" + base,
		aliasARN:     kms + "alias/" + base,
		keyARNPrefix: kms + "key/",
	}
}

// workload root の `module "ops_ledger"` では、`project` と `retention_days` をリテラルで指定する。
func readOpsLedgerDays(o options) (int, error) {
	body, err := parseFile(o.readFile, path.Join(o.usecase, auditRootFile))
	if err != nil {
		return 0, err
	}

	var found []int

	for i, b := range body.Blocks {
		if b.Type == "module" && len(b.Labels) == 1 && b.Labels[0] == opsLedgerModule {
			found = append(found, i)
		}
	}

	if len(found) != 1 {
		return 0, xerrors.Wrapf(errDeclShape, "module %q が %d 件", opsLedgerModule, len(found))
	}

	attrs := body.Blocks[found[0]].Body.Attributes

	project, err := literalString(attrs["project"])
	if err != nil {
		return 0, err
	}

	if project != o.project {
		return 0, xerrors.Wrap(errDeclShape, "module "+opsLedgerModule+" の project が -project と違います")
	}

	days, err := literal(attrs["retention_days"])
	if err != nil {
		return 0, err
	}

	if days.Type() != cty.Number {
		return 0, xerrors.Wrap(errDeclShape, "retention_days が数ではありません")
	}

	n, acc := days.AsBigFloat().Int64()
	if acc != 0 || n < 1 || n > 36500 {
		return 0, xerrors.Wrap(errDeclShape, "retention_days が1以上 36500 以下の整数ではありません")
	}

	return int(n), nil
}

// identity root の段2で記録の鍵を alias から引くための事前確認（deployment-identity/ADR-0201 決定24）。
func checkOpsLedgerStage2(o options, c *client, w io.Writer) error {
	days, err := readOpsLedgerDays(o)
	if err != nil {
		return err
	}

	la, err := readCaller(c)
	if err != nil {
		return err
	}

	org, err := readOrgIdentity(c)
	if err != nil {
		return err
	}

	ids, err := auditAccountIDs(c, la, o.project, org)
	if err != nil {
		return err
	}

	n := opsLedgerNamesOf(o.project, o.region, la)
	r := newReport(w, "log-archive の ops-ledger（identity root の段2 の前の確認）")

	var resp struct {
		Key *struct {
			Arn   string `json:"Arn"`
			State string `json:"KeyState"`
		} `json:"KeyMetadata"`
	}

	found, err := c.readOptional(kmsNotFoundCode, &resp, "kms", "describe-key", "--key-id", n.aliasARN)
	if err != nil {
		return quietAWS("kms describe-key", err)
	}

	keyOK := found && resp.Key != nil && strings.HasPrefix(resp.Key.Arn, n.keyARNPrefix) && len(resp.Key.Arn) > len(n.keyARNPrefix)
	r.check(keyOK && resp.Key.State == "Enabled", "記録の鍵の alias（"+n.alias+"）が、このアカウントの Enabled の鍵を指す")

	if keyOK {
		if err := checkOpsLedgerDescribers(c, r, resp.Key.Arn, n, la, ids); err != nil {
			return err
		}
	} else {
		r.ng("Key Policy の " + opsLedgerDescribeSid + " の文（鍵を引けないので確かめていません）")
	}

	if err := checkAuditObjectLock(c, r, auditVault{bucket: n.bucket}, days); err != nil {
		return err
	}

	return r.result()
}

// 出力にはアカウント ID を載せず、アカウント数だけを出す。
func checkOpsLedgerDescribers(c *client, r *report, keyARN string, n opsLedgerNames, la auditCaller, ids map[string]string) error {
	var resp struct {
		Policy string `json:"Policy"`
	}

	if err := c.read(&resp, "kms", "get-key-policy", "--key-id", keyARN, "--policy-name", "default"); err != nil {
		return quietAWS("kms get-key-policy", err)
	}

	st, err := keyPolicyStatement(resp.Policy, opsLedgerDescribeSid)
	if err != nil {
		return err
	}

	want := describerRoots(ids, la)
	label := fmt.Sprintf("Key Policy の %s の文が、log-archive のほかの %d つの env のアカウントの root に、alias を指した DescribeKey だけを許す", opsLedgerDescribeSid, len(want))

	if st == nil {
		r.ng(label + "（文がありません）")

		return nil
	}

	r.check(describeStatementOK(st, want, n.alias), label)

	return nil
}

func describerRoots(ids map[string]string, la auditCaller) []string {
	var out []string

	for env, id := range ids {
		if env == auditEnv || id == la.account {
			continue
		}

		out = append(out, "arn:"+la.partition+":iam::"+id+":root")
	}

	sort.Strings(out)

	return slices.Compact(out)
}

func keyPolicyStatement(policy, sid string) (map[string]json.RawMessage, error) {
	var doc struct {
		Statement []map[string]json.RawMessage `json:"Statement"`
	}

	if err := json.Unmarshal([]byte(policy), &doc); err != nil {
		return nil, xerrors.Wrap(errAWSResponse, "kms get-key-policy: Key Policy を読めません")
	}

	var out map[string]json.RawMessage

	for _, s := range doc.Statement {
		var got string
		if json.Unmarshal(s["Sid"], &got) != nil || got != sid {
			continue
		}

		if out != nil {
			return nil, xerrors.Wrap(errAWSResponse, "kms get-key-policy: Sid "+sid+" の文が2つ以上あります")
		}

		out = s
	}

	return out, nil
}

// `modules/kms` が生成する `CrossAccountDescribeKey` の形と照合する。IAM policy の文字列と単一要素の配列は同じ値として扱い、配列の順は問わない。
func describeStatementOK(st map[string]json.RawMessage, roots []string, alias string) bool {
	keys := slices.Sorted(maps.Keys(st))
	if !slices.Equal(keys, []string{"Action", "Condition", "Effect", "Principal", "Resource", "Sid"}) {
		return false
	}

	var effect string
	if json.Unmarshal(st["Effect"], &effect) != nil || effect != "Allow" {
		return false
	}

	principal, ok := onlyKey(st["Principal"], "AWS")
	if !ok || !slices.Equal(stringOrList(principal), roots) {
		return false
	}

	cond, ok := onlyKey(st["Condition"], "StringEquals")
	if !ok {
		return false
	}

	requestAlias, ok := onlyKey(cond, "kms:RequestAlias")

	return ok && slices.Equal(stringOrList(st["Action"]), []string{"kms:DescribeKey"}) &&
		slices.Equal(stringOrList(st["Resource"]), []string{"*"}) && slices.Equal(stringOrList(requestAlias), []string{alias})
}

func onlyKey(raw json.RawMessage, key string) (json.RawMessage, bool) {
	var obj map[string]json.RawMessage
	if json.Unmarshal(raw, &obj) != nil || len(obj) != 1 {
		return nil, false
	}

	v, ok := obj[key]

	return v, ok
}

func stringOrList(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}
	}

	var many []string
	if json.Unmarshal(raw, &many) != nil {
		return nil
	}

	sort.Strings(many)

	return many
}
