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

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	opsLedgerModule = "ops_ledger"
	// opsLedgerDescribeSid は、記録の鍵の Key Policy の、別のアカウントの root に alias を指した DescribeKey だけを許す文の
	// Sid（modules/kms の describe_key_accounts）。
	opsLedgerDescribeSid = "CrossAccountDescribeKey"
	// opsLedgerEnvsLocal は、workload root の、記録の書き手と読み手の env を並べる local。module "ops_ledger" の writers と
	// readers はこれから組み、Key Policy の DescribeKey の主体はその role のアカウントになる。
	opsLedgerEnvsLocal = "ops_envs"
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

// readOpsLedgerEnvs は、workload root の local ops_envs の字面から、log-archive を除いた env を辞書順で返す。module
// "ops_ledger" の writers と readers が local.ops_envs を参照しなければ、その local は Key Policy の正本ではないので誤り。
func readOpsLedgerEnvs(o options) ([]string, error) {
	body, err := parseFile(o.readFile, path.Join(o.usecase, auditRootFile))
	if err != nil {
		return nil, err
	}

	var (
		decl    []*hclsyntax.Attribute
		modules []*hclsyntax.Block
	)

	for _, b := range body.Blocks {
		switch {
		case b.Type == "locals":
			if a, ok := b.Body.Attributes[opsLedgerEnvsLocal]; ok {
				decl = append(decl, a)
			}
		case b.Type == "module" && len(b.Labels) == 1 && b.Labels[0] == opsLedgerModule:
			modules = append(modules, b)
		}
	}

	if len(decl) != 1 || len(modules) != 1 {
		return nil, xerrors.Wrapf(errDeclShape, "local %s が %d 件、module %q が %d 件", opsLedgerEnvsLocal, len(decl), opsLedgerModule, len(modules))
	}

	for _, name := range []string{"writers", "readers"} {
		if !forEachOpsEnv(modules[0].Body.Attributes[name]) {
			return nil, xerrors.Wrapf(errDeclShape, "module %q の %s が、local.%s の各 env を絞らずに key にする for 式ではありません", opsLedgerModule, name, opsLedgerEnvsLocal)
		}
	}

	envs, err := literalStrings(decl[0])
	if err != nil {
		return nil, err
	}

	envs = slices.DeleteFunc(envs, func(e string) bool { return e == auditEnv })
	if len(envs) == 0 {
		return nil, xerrors.Wrapf(errDeclShape, "local %s に %s のほかの env がありません", opsLedgerEnvsLocal, auditEnv)
	}

	sort.Strings(envs)

	return envs, nil
}

// forEachOpsEnv は、attr が `{ for e in local.ops_envs : e => ... }` の形（反復元が local.ops_envs そのもの、key が
// 反復の値、if の絞り込みが無い）なら真。この形でなければ、Key Policy の主体の集合を ops_envs から読めない。
func forEachOpsEnv(attr *hclsyntax.Attribute) bool {
	if attr == nil {
		return false
	}

	f, ok := attr.Expr.(*hclsyntax.ForExpr)
	if !ok || f.KeyExpr == nil || f.CondExpr != nil || f.Group || f.KeyVar != "" {
		return false
	}

	coll, ok := f.CollExpr.(*hclsyntax.ScopeTraversalExpr)
	if !ok || len(coll.Traversal) != 2 || coll.Traversal.RootName() != "local" {
		return false
	}

	if a, ok := coll.Traversal[1].(hcl.TraverseAttr); !ok || a.Name != opsLedgerEnvsLocal {
		return false
	}

	key, ok := f.KeyExpr.(*hclsyntax.ScopeTraversalExpr)

	return ok && len(key.Traversal) == 1 && key.Traversal.RootName() == f.ValVar
}

// identity root の段2で記録の鍵を alias から引くための事前確認（deployment-identity/ADR-0201 決定27）。
func checkOpsLedgerStage2(o options, c *client, w io.Writer) error {
	days, err := readOpsLedgerDays(o)
	if err != nil {
		return err
	}

	envs, err := readOpsLedgerEnvs(o)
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

	// 宣言の env が対応表に無ければ、見出しと項目を出す前に止める。
	want, err := describerRoots(ids, la, envs)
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
		if err := checkOpsLedgerDescribers(c, r, resp.Key.Arn, n, want); err != nil {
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
func checkOpsLedgerDescribers(c *client, r *report, keyARN string, n opsLedgerNames, want []string) error {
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

	label := fmt.Sprintf("Key Policy の %s の文が、local %s の log-archive のほかの %d つの env のアカウントの root に、alias を指した DescribeKey だけを許す", opsLedgerDescribeSid, opsLedgerEnvsLocal, len(want))

	if st == nil {
		r.ng(label + "（文がありません）")

		return nil
	}

	r.check(describeStatementOK(st, want, n.alias), label)

	return nil
}

// describerRoots は、宣言の env のアカウントの root を辞書順で重ねずに返す。Key Policy は自分のアカウントを名指さないので、
// 資格情報のアカウントは除く。対応表に無い env は errPrecondition（組織に無い env を宣言している）。
func describerRoots(ids map[string]string, la auditCaller, envs []string) ([]string, error) {
	var out []string

	for _, env := range envs {
		id, ok := ids[env]
		if !ok || id == "" {
			return nil, xerrors.Wrap(errPrecondition, "local "+opsLedgerEnvsLocal+" の "+env+" が、アカウントの ID の対応表にありません")
		}

		if id == la.account {
			continue
		}

		out = append(out, "arn:"+la.partition+":iam::"+id+":root")
	}

	sort.Strings(out)

	return slices.Compact(out), nil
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
