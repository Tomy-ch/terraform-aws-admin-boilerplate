package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/tfoutput"
)

const (
	okrEvidenceFile = "ev.json"
	okrDeletionDate = "2027-01-18T00:00:00+00:00"
	okrOtherKeyID   = "0bad0000-0000-4000-8000-abcdefabcdef"
)

// okrAccounts は、env ごとのアカウントの ID。admin は組織の管理アカウント（readAccountIDs が補う）。
var okrAccounts = map[string]string{
	"admin":       auditAdmin,
	"security":    strings.Repeat("2", 12),
	"log-archive": strings.Repeat("3", 12),
	"dev":         strings.Repeat("4", 12),
	"stg":         strings.Repeat("5", 12),
	"prd":         strings.Repeat("6", 12),
}

// okrOwnIDs は、identity root の locals の字面に置く、本リポジトリの旧の出力の鍵の ID。
var okrOwnIDs = map[string]string{
	"admin":       "d716ef1e-23b1-4e55-8472-4cd63e061eba",
	"security":    "3ef75919-0435-4242-b974-847fd19c8d28",
	"log-archive": "726fb9d2-4ef9-4223-8004-11a96688cd65",
	"dev":         "c8043aa9-5aaf-4a6b-ab5e-90915a0cbfe0",
	"stg":         "309b0237-7d75-4b9e-8dea-d7741ed9f1b3",
	"prd":         "e4fb5165-6d44-43fb-a8f1-861ad35a0012",
}

// okrStateID は、env の state の鍵（service なら払い出しの state の鍵）の ID。
func okrStateID(env string, service bool) string {
	i := slices.Index(outputKeyRetireEnvs, env)
	if service {
		i += 10
	}

	return fmt.Sprintf("5ea7e000-0000-4000-8000-abcdefabcd%02d", i)
}

func okrKeysOf(env string) []retiringKey {
	keys := []retiringKey{{env: env, id: okrOwnIDs[env]}}
	if id, ok := serviceRetiringKeyIDs[env]; ok {
		keys = append(keys, retiringKey{env: env, service: true, id: id})
	}

	return keys
}

func okrCallerOf(env string) auditCaller {
	return auditCaller{account: okrAccounts[env], partition: "aws"}
}

func okrRead(env string) string  { return " --profile ro-" + env }
func okrWrite(env string) string { return " --profile bg-" + env }

func okrProfiles(prefix string) string {
	pairs := make([]string, 0, len(outputKeyRetireEnvs))
	for _, env := range outputKeyRetireEnvs {
		pairs = append(pairs, env+"="+prefix+env)
	}

	return strings.Join(pairs, " ")
}

func okrSSOCaller(env, set string) string {
	return "arn:aws:sts::" + okrAccounts[env] + ":assumed-role/AWSReservedSSO_" + set + "_0123456789abcdef/s"
}

func okrBreakGlassCaller(env string) string {
	return "arn:aws:sts::" + okrAccounts[env] + ":assumed-role/tabp-break-glass/s"
}

func okrCallerJSON(env, arn string) awsResult {
	return ok(`{"Account":"` + okrAccounts[env] + `","Arn":"` + arn + `"}`)
}

func okrIdentityFile(env, file string) string {
	return path.Join(testUsecase, envRootsFromSectool, env, identityRootDir, file)
}

// okrFiles は、6つの identity root の locals と providers.tf、organization-baseline の permission set の一覧、統括の記録。
func okrFiles(t *testing.T) map[string]string {
	t.Helper()

	files := map[string]string{
		path.Join(testUsecase, "..", "organization-baseline", accessFile): orAccessTF,
		okrEvidenceFile: okrEvidence(t, nil),
	}

	for _, env := range outputKeyRetireEnvs {
		files[okrIdentityFile(env, rootMainFile)] = "locals {\n  " + retiringKeyLocal + " = \"" + okrOwnIDs[env] + "\"\n}\n"
		files[okrIdentityFile(env, rootProvidersFile)] = "provider \"aws\" {\n  region = \"" + testRegion + "\"\n}\n"
	}

	return files
}

// okrEvidence は、6行の揃った統括の記録。mutate で行を変える。
func okrEvidence(t *testing.T, mutate func(rows []map[string]any) []map[string]any) string {
	t.Helper()

	rows := make([]map[string]any, 0, len(outputKeyRetireEnvs))

	for _, env := range outputKeyRetireEnvs {
		forgets := ownForgets
		if _, ok := serviceRetiringKeyIDs[env]; ok {
			forgets = serviceForgets
		}

		rows = append(rows, map[string]any{
			"root": env + "-identity", "pr1_revision": strings.Repeat("a", 40), "apply_run": "101", "apply_attempt": "1", "apply_result": "success",
			"pr1_plan_run": "102", "pr1_plan_attempt": "1", "pr1_plan_result": "pass", "pr1_plan_forgets": forgets,
			"pr2_revision": strings.Repeat("b", 40), "pr2_plan_run": "103", "pr2_plan_attempt": "2", "pr2_plan_changes": 0,
		})
	}

	if mutate != nil {
		rows = mutate(rows)
	}

	b, err := json.Marshal(rows)
	require.NoError(t, err)

	return string(b)
}

func okrOptions(t *testing.T, files map[string]string) options {
	t.Helper()

	o := testOptions()
	o.region = ""
	o.usecase = testUsecase
	o.readFile = readFiles(files)
	o.profiles = okrProfiles("ro-")

	return o
}

// okrRetireOptions は、退役の入口の options。-profiles は P、-read-profiles は R。
func okrRetireOptions(t *testing.T, files map[string]string, store *memBackup, apply bool) options {
	t.Helper()

	o := okrOptions(t, files)
	o.profiles, o.readProfiles, o.evidence, o.apply = okrProfiles("bg-"), okrProfiles("ro-"), okrEvidenceFile, apply
	o.readBackup, o.writeBackup = store.read, store.write

	return o
}

func okrClient(f *fakeAWS) *client {
	f.namedReads = []string{headObjectRead}

	return &client{aws: f.fn(), writes: []string{"kms put-key-policy", "kms schedule-key-deletion", "kms delete-alias"}, namedReads: []string{headObjectRead}}
}

func okrKeyJSON(id, state string) awsResult {
	date := ""
	if state == keyStatePending {
		date = `,"DeletionDate":"` + okrDeletionDate + `"`
	}

	return ok(`{"KeyMetadata":{"KeyId":"` + id + `","Arn":"arn:aws:kms:` + testRegion + `:x:key/` + id + `","KeyState":"` + state + `","KeyManager":"CUSTOMER"` + date + `}}`)
}

func okrAliasesJSON(t *testing.T, aliases map[string]string) awsResult {
	t.Helper()

	list := []map[string]string{{"AliasName": "alias/aws/s3"}}
	for _, name := range slices.Sorted(maps.Keys(aliases)) {
		list = append(list, map[string]string{"AliasName": name, "TargetKeyId": aliases[name]})
	}

	b, err := json.Marshal(map[string]any{"Aliases": list})
	require.NoError(t, err)

	return ok(string(b))
}

func okrOutputAlias(env string, service bool) string {
	return "alias/" + retireNamePrefix(testProject, env, service) + "-tfoutput"
}

// okrServicePolicy は、払い出しの鍵の今の Key Policy（BreakGlassKeyRecovery を含む）。
func okrServicePolicy(env string) string {
	acct := okrAccounts[env]

	return `{"Version":"2012-10-17","Statement":[` +
		`{"Sid":"AccountKeyAdministration","Effect":"Allow","Principal":{"AWS":"arn:aws:iam::` + acct + `:root"},"Action":["kms:Describe*"],"Resource":"*"},` +
		`{"Sid":"BreakGlassKeyRecovery","Effect":"Allow","Principal":{"AWS":"arn:aws:iam::` + acct + `:root"},"Action":["kms:DescribeKey","kms:GetKeyPolicy","kms:PutKeyPolicy"],"Resource":"*",` +
		`"Condition":{"ArnEquals":{"aws:PrincipalArn":"arn:aws:iam::` + acct + `:role/break-glass/tabp-break-glass"}}}]}`
}

func okrPolicyJSON(t *testing.T, doc string) awsResult {
	t.Helper()

	b, err := json.Marshal(map[string]string{"Policy": doc})
	require.NoError(t, err)

	return ok(string(b))
}

func okrAdded(t *testing.T, env string) string {
	t.Helper()

	doc, err := appendRetireStatement(okrServicePolicy(env), retireStatement(testProject, okrCallerOf(env)))
	require.NoError(t, err)

	return doc
}

func okrBucket(env string, service bool, kind string) string {
	e := env
	if service {
		e = "svc-" + env
	}

	return tfoutput.BucketName(testProject, e, kind, okrAccounts[env], testRegion)
}

func okrEncryption(id string) awsResult {
	return ok(`{"ServerSideEncryptionConfiguration":{"Rules":[{"ApplyServerSideEncryptionByDefault":{"SSEAlgorithm":"aws:kms","KMSMasterKeyID":"arn:aws:kms:` + testRegion + `:x:key/` + id + `"},"BucketKeyEnabled":false}]}}`)
}

func okrManageARN(env string) string {
	return "arn:aws:iam::" + okrAccounts[env] + ":policy/tabp-" + env + "-ci-apply-identity-manage"
}

func okrSchedule(id, env string) string {
	return "kms schedule-key-deletion --key-id " + id + " --pending-window-in-days 30" + okrWrite(env)
}

func okrDelAlias(env string, service bool) string {
	return "kms delete-alias --alias-name " + okrOutputAlias(env, service) + okrWrite(env)
}

func okrGetPolicy(id, env string) string {
	return "kms get-key-policy --key-id " + id + " --policy-name default" + okrWrite(env)
}

func okrPutPolicy(id, env, doc string) string {
	return "kms put-key-policy --key-id " + id + " --policy-name default --policy " + doc + okrWrite(env)
}

// okrSpec は、世界の差分。state は鍵 ID ごとの状態（無ければ Enabled）、noAlias は -tfoutput の alias が無い鍵、premerge は
// 払い出しの Bucket の既定の鍵が旧の出力の鍵（切り替えの前）。
type okrSpec struct {
	state    map[string]string
	noAlias  map[string]bool
	premerge bool
}

// okrWorld は、6つの env の R（ro-<env>）と P（bg-<env>）の資格情報の世界。本リポジトリの出力の Bucket には state の鍵の版が
// 1つずつ在り、払い出しの Bucket は空。書き込みの後の読み直しは、その書き込みの結果を返す。
func okrWorld(t *testing.T, s okrSpec) *fakeAWS {
	t.Helper()

	ids := map[string]string{}
	for _, env := range outputKeyRetireEnvs[1:] {
		ids[env] = okrAccounts[env]
	}

	idsJSON, err := json.Marshal(ids)
	require.NoError(t, err)

	m := map[string]awsResult{}
	f := newFakeAWS(t, m)

	for _, env := range outputKeyRetireEnvs {
		ro, bg := okrRead(env), okrWrite(env)
		m["sts get-caller-identity"+ro] = okrCallerJSON(env, okrSSOCaller(env, "tabp-read-only"))
		m["sts get-caller-identity"+bg] = okrCallerJSON(env, okrBreakGlassCaller(env))

		for _, p := range []string{ro, bg} {
			m[describeOrg+p] = ok(`{"Organization":{"Id":"` + auditOrgID + `","MasterAccountId":"` + auditAdmin + `"}}`)
			m[accountIDsParam+p] = accountIDsOf(t, string(idsJSON))
		}

		arn := okrManageARN(env)
		m["iam get-policy --policy-arn "+arn+ro] = ok(`{"Policy":{"DefaultVersionId":"v3"}}`)
		m["iam get-policy-version --policy-arn "+arn+" --version-id v3"+ro] = ok(`{"PolicyVersion":{"Document":{"Version":"2012-10-17","Statement":[{"Sid":"ManageStateKey"}]}}}`)

		keys := okrKeysOf(env)
		aliases := okrAliases(s, env, keys)

		m["kms list-aliases"+ro] = okrAliasesJSON(t, aliases)
		remaining := maps.Clone(aliases)

		for _, k := range keys {
			okrAddKey(t, f, m, s, k, remaining)
		}
	}

	return f
}

// okrAliases は、env の鍵 keys の state の鍵の alias と、s.noAlias に無い出力の鍵の alias から、鍵の ID への対応。
func okrAliases(s okrSpec, env string, keys []retiringKey) map[string]string {
	aliases := map[string]string{}

	for _, k := range keys {
		aliases["alias/"+retireNamePrefix(testProject, env, k.service)+"-tfstate"] = okrStateID(env, k.service)
		if !s.noAlias[k.id] {
			aliases[okrOutputAlias(env, k.service)] = k.id
		}
	}

	return aliases
}

// okrAddKey は、鍵 k の状態・削除の予約・alias の削除・鍵の policy・出力の Bucket の応答を m と f へ足す。remaining は、alias を
// 消した後に残る alias で、k の alias を除く。
func okrAddKey(t *testing.T, f *fakeAWS, m map[string]awsResult, s okrSpec, k retiringKey, remaining map[string]string) {
	t.Helper()

	env := k.env
	ro, bg := okrRead(env), okrWrite(env)

	state := keyStateEnabled
	if st, ok := s.state[k.id]; ok {
		state = st
	}

	describe := "kms describe-key --key-id " + k.id + bg
	m[describe] = okrKeyJSON(k.id, state)
	m[okrSchedule(k.id, env)] = ok(`{}`)
	f.onWrite(okrSchedule(k.id, env), map[string]awsResult{describe: okrKeyJSON(k.id, keyStatePending)})

	delete(remaining, okrOutputAlias(env, k.service))
	m[okrDelAlias(env, k.service)] = ok("")
	f.onWrite(okrDelAlias(env, k.service), map[string]awsResult{"kms list-aliases" + ro: okrAliasesJSON(t, maps.Clone(remaining))})

	if k.service {
		added := okrAdded(t, env)
		m[okrGetPolicy(k.id, env)] = okrPolicyJSON(t, okrServicePolicy(env))
		m[okrPutPolicy(k.id, env, added)] = ok("")
		f.onWrite(okrPutPolicy(k.id, env, added), map[string]awsResult{okrGetPolicy(k.id, env): okrPolicyJSON(t, added)})
	}

	for _, kind := range []string{tfoutput.BucketPlan, tfoutput.BucketApply} {
		okrAddBucket(m, s, k, okrBucket(env, k.service, kind), ro)
	}
}

// okrAddBucket は、鍵 k の出力の Bucket b の暗号化と版の応答を m へ足す。払い出しの Bucket は空で、本リポジトリの Bucket には
// state の鍵の版が1つ在る。
func okrAddBucket(m map[string]awsResult, s okrSpec, k retiringKey, b, ro string) {
	if k.service {
		def := okrStateID(k.env, true)
		if s.premerge {
			def = k.id
		}

		m["s3api get-bucket-encryption --bucket "+b+ro] = okrEncryption(def)
		m["s3api list-object-versions --bucket "+b+" --no-paginate"+ro] = ok(`{"IsTruncated":false}`)

		return
	}

	m["s3api get-bucket-encryption --bucket "+b+ro] = okrEncryption(okrStateID(k.env, false))
	m["s3api list-object-versions --bucket "+b+" --no-paginate"+ro] = ok(`{"IsTruncated":false,"Versions":[{"Key":"pr/1","VersionId":"v1","LastModified":"2026-12-01T00:00:00.000Z","IsLatest":true}]}`)
	m["s3api head-object --bucket "+b+" --key pr/1 --version-id v1"+ro] = ok(`{"SSEKMSKeyId":"arn:aws:kms:` + testRegion + `:x:key/` + okrStateID(k.env, false) + `"}`)
}

// memBackup は、控えの置き場の偽物。既に在る名前には書かない。
type memBackup struct {
	files  map[string][]byte
	writes []string
}

func newMemBackup() *memBackup { return &memBackup{files: map[string][]byte{}} }

func (m *memBackup) read(name string) ([]byte, bool, error) {
	b, ok := m.files[name]

	return b, ok, nil
}

func (m *memBackup) write(name string, b []byte) error {
	if _, ok := m.files[name]; ok {
		return fs.ErrExist
	}

	m.files[name] = b
	m.writes = append(m.writes, name)

	return nil
}

// okrEnv は、世界の env の R・P の client と資格情報を持つ retireEnv。
func okrEnv(f *fakeAWS, env string) *retireEnv {
	f.namedReads = []string{headObjectRead}

	return &retireEnv{
		env: env, region: testRegion, caller: okrCallerOf(env), keys: okrKeysOf(env),
		read:  &client{aws: f.fn(), region: testRegion, namedReads: []string{headObjectRead}, profile: "ro-" + env},
		write: &client{aws: f.fn(), region: testRegion, writes: []string{"kms put-key-policy", "kms schedule-key-deletion", "kms delete-alias"}, profile: "bg-" + env},
	}
}

func Test_retireNamePrefix(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "tabp-dev", retireNamePrefix("tabp", "dev", false))
	assert.Equal(t, "tabp-svc-dev", retireNamePrefix("tabp", "dev", true))
}

func Test_parseOutputKeyProfiles(t *testing.T) {
	t.Parallel()

	t.Run("6つの env をちょうど受けて、env から profile へ返す", func(t *testing.T) {
		t.Parallel()

		got, err := parseOutputKeyProfiles(okrProfiles("ro-"), "-profiles")
		require.NoError(t, err)
		assert.Equal(t, "ro-log-archive", got["log-archive"])
		assert.Len(t, got, len(outputKeyRetireEnvs))
	})

	for name, s := range map[string]string{
		"1つ欠ける":         strings.TrimSuffix(okrProfiles("ro-"), " prd=ro-prd"),
		"対象の外の env が在る": okrProfiles("ro-") + " sandbox=ro-sandbox",
		"同じ env が2回":    okrProfiles("ro-") + " dev=x",
		"形の誤り":          okrProfiles("ro-") + " bad",
		"空":             "",
	} {
		t.Run(name+"なら errUsage", func(t *testing.T) {
			t.Parallel()

			_, err := parseOutputKeyProfiles(s, "-read-profiles")
			require.ErrorIs(t, err, errUsage)
			assert.Contains(t, err.Error(), "-read-profiles")
		})
	}
}

func Test_identityProviderRegion(t *testing.T) {
	t.Parallel()

	t.Run("workload root ではなく identity root の providers.tf の region を読む", func(t *testing.T) {
		t.Parallel()

		files := okrFiles(t)
		files[okrIdentityFile("dev", rootProvidersFile)] = "provider \"aws\" {\n  region = \"eu-west-1\"\n}\n"
		files[path.Join(testUsecase, envRootsFromSectool, "dev", rootProvidersFile)] = "provider \"aws\" {\n  region = \"us-west-2\"\n}\n"

		got, err := identityProviderRegion(okrOptions(t, files), "dev")
		require.NoError(t, err)
		assert.Equal(t, "eu-west-1", got)
	})

	t.Run("読めなければ errDeclShape", func(t *testing.T) {
		t.Parallel()

		files := okrFiles(t)
		delete(files, okrIdentityFile("dev", rootProvidersFile))

		_, err := identityProviderRegion(okrOptions(t, files), "dev")
		require.ErrorIs(t, err, errDeclShape)
	})

	t.Run("provider が無ければ errDeclShape", func(t *testing.T) {
		t.Parallel()

		files := okrFiles(t)
		files[okrIdentityFile("dev", rootProvidersFile)] = "# provider は無い\n"

		_, err := identityProviderRegion(okrOptions(t, files), "dev")
		require.ErrorIs(t, err, errDeclShape)
	})
}

func Test_readRetiringKeys(t *testing.T) {
	t.Parallel()

	t.Run("本リポジトリの6本を identity root から、払い出しの3本を表から、env の順に読む", func(t *testing.T) {
		t.Parallel()

		got, err := readRetiringKeys(okrOptions(t, okrFiles(t)))
		require.NoError(t, err)

		var want []retiringKey
		for _, env := range outputKeyRetireEnvs {
			want = append(want, okrKeysOf(env)...)
		}

		assert.Equal(t, want, got)
		assert.Len(t, got, 9)
	})

	for name, tc := range map[string]struct {
		src  string
		want error
	}{
		"local が無い":    {"locals {\n  other = \"x\"\n}\n", errDeclShape},
		"字面でない":        {"locals {\n  " + retiringKeyLocal + " = var.x\n}\n", errDeclShape},
		"鍵 ID の形でない":   {"locals {\n  " + retiringKeyLocal + " = \"alias/tabp-dev-tfoutput\"\n}\n", errDeclShape},
		"払い出しの鍵と同じ ID": {"locals {\n  " + retiringKeyLocal + " = \"" + serviceRetiringKeyIDs["stg"] + "\"\n}\n", errDeclShape},
		"HCL として読めない":  {"locals {", errHCL},
	} {
		t.Run(name+"なら止まる", func(t *testing.T) {
			t.Parallel()

			files := okrFiles(t)
			files[okrIdentityFile("prd", rootMainFile)] = tc.src

			_, err := readRetiringKeys(okrOptions(t, files))
			require.ErrorIs(t, err, tc.want)
		})
	}

	t.Run("2つの env の字面が同じなら errDeclShape", func(t *testing.T) {
		t.Parallel()

		files := okrFiles(t)
		files[okrIdentityFile("prd", rootMainFile)] = files[okrIdentityFile("admin", rootMainFile)]

		_, err := readRetiringKeys(okrOptions(t, files))
		require.ErrorIs(t, err, errDeclShape)
	})
}

func Test_newRetireEnvs(t *testing.T) {
	t.Parallel()

	t.Run("書く入口では、R の client は namedReads だけを、P の client は writes だけを持つ", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, nil)
		o := okrRetireOptions(t, okrFiles(t), newMemBackup(), false)

		envs, err := newRetireEnvs(o, okrClient(f), true)
		require.NoError(t, err)
		require.Len(t, envs, len(outputKeyRetireEnvs))

		for i, e := range envs {
			assert.Equal(t, outputKeyRetireEnvs[i], e.env)
			assert.Equal(t, "ro-"+e.env, e.read.profile)
			assert.Equal(t, "bg-"+e.env, e.write.profile)
			assert.Empty(t, e.read.writes)
			assert.Equal(t, []string{headObjectRead}, e.read.namedReads)
			assert.Empty(t, e.write.namedReads)
			assert.Equal(t, []string{"kms put-key-policy", "kms schedule-key-deletion", "kms delete-alias"}, e.write.writes)
			assert.Equal(t, okrKeysOf(e.env), e.keys)
		}

		// R の client で書き込みを組めず、P の client で head-object を組めない。
		require.ErrorIs(t, envs[0].read.write("kms", "schedule-key-deletion", "--key-id", "k"), errNotAllowed)
		require.ErrorIs(t, envs[0].write.read(&struct{}{}, "s3api", "head-object", "--bucket", "b"), errNotAllowed)
		assert.Empty(t, f.calls)
	})

	t.Run("読む入口では -profiles が R で、P を持たない", func(t *testing.T) {
		t.Parallel()

		envs, err := newRetireEnvs(okrOptions(t, okrFiles(t)), okrClient(newFakeAWS(t, nil)), false)
		require.NoError(t, err)
		assert.Equal(t, "ro-dev", envs[3].read.profile)
		assert.Nil(t, envs[3].write)
	})

	t.Run("region は identity root の providers.tf から決める", func(t *testing.T) {
		t.Parallel()

		files := okrFiles(t)
		files[okrIdentityFile("stg", rootProvidersFile)] = "provider \"aws\" {\n  region = \"eu-west-1\"\n}\n"

		envs, err := newRetireEnvs(okrOptions(t, files), okrClient(newFakeAWS(t, nil)), false)
		require.NoError(t, err)
		assert.Equal(t, "eu-west-1", envs[4].region)
		assert.Equal(t, "eu-west-1", envs[4].read.region)
		assert.Equal(t, testRegion, envs[3].region)
	})

	for name, mutate := range map[string]func(o *options){
		"-profiles の形の誤り":      func(o *options) { o.profiles = "dev=bg-dev bad" },
		"-read-profiles が足りない": func(o *options) { o.readProfiles = "dev=ro-dev" },
	} {
		t.Run(name+"は、aws を起動する前に errUsage", func(t *testing.T) {
			t.Parallel()

			f := newFakeAWS(t, nil)
			o := okrRetireOptions(t, okrFiles(t), newMemBackup(), true)
			mutate(&o)

			_, err := newRetireEnvs(o, okrClient(f), true)
			require.ErrorIs(t, err, errUsage)
			assert.Empty(t, f.calls)
		})
	}

	t.Run("identity root の region を読めなければ errDeclShape", func(t *testing.T) {
		t.Parallel()

		files := okrFiles(t)
		delete(files, okrIdentityFile("prd", rootProvidersFile))

		_, err := newRetireEnvs(okrOptions(t, files), okrClient(newFakeAWS(t, nil)), false)
		require.ErrorIs(t, err, errDeclShape)
	})
}

func Test_readOnlySetName(t *testing.T) {
	t.Parallel()

	t.Run("-usecase の隣の organization-baseline の read_only の名前", func(t *testing.T) {
		t.Parallel()

		got, err := readOnlySetName(okrOptions(t, okrFiles(t)))
		require.NoError(t, err)
		assert.Equal(t, "tabp-read-only", got)
	})

	t.Run("一覧に read_only が無ければ errDeclShape", func(t *testing.T) {
		t.Parallel()

		files := okrFiles(t)
		files[path.Join("organization-baseline", accessFile)] = strings.Replace(orAccessTF, "read_only ", "viewer ", 1)

		_, err := readOnlySetName(okrOptions(t, files))
		require.ErrorIs(t, err, errDeclShape)
	})
}

func Test_requireRetireCallers(t *testing.T) {
	t.Parallel()

	t.Run("R が read_only の role で、P が同じアカウントの break-glass なら、アカウントを覚えて出す", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		e := okrEnv(f, "dev")
		e.caller = auditCaller{}

		var out bytes.Buffer

		require.NoError(t, requireRetireCallers(testOptions(), e, "tabp-read-only", &out))
		assert.Equal(t, okrCallerOf("dev"), e.caller)
		assert.Contains(t, out.String(), "# env dev: region "+testRegion+"、読み取り ro-dev、書き込み bg-dev、アカウント ID の末尾 4444")
	})

	for name, arn := range map[string]string{
		"IAM user":          "arn:aws:iam::" + okrAccounts["dev"] + ":user/alice",
		"別の permission set": okrSSOCaller("dev", "tabp-terraform-plan"),
		"別の role":           "arn:aws:sts::" + okrAccounts["dev"] + ":assumed-role/tabp-dev-admin/s",
	} {
		t.Run("R が"+name+"なら errPrecondition で、P を読まない", func(t *testing.T) {
			t.Parallel()

			f := okrWorld(t, okrSpec{})
			f.responses["sts get-caller-identity"+okrRead("dev")] = okrCallerJSON("dev", arn)

			require.ErrorIs(t, requireRetireCallers(testOptions(), okrEnv(f, "dev"), "tabp-read-only", &bytes.Buffer{}), errPrecondition)

			for _, c := range f.joined() {
				assert.NotContains(t, c, "bg-dev")
			}
		})
	}

	t.Run("R が別の env のアカウントなら errPrecondition", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		f.responses["sts get-caller-identity"+okrRead("dev")] = okrCallerJSON("stg", okrSSOCaller("stg", "tabp-read-only"))

		require.ErrorIs(t, requireRetireCallers(testOptions(), okrEnv(f, "dev"), "tabp-read-only", &bytes.Buffer{}), errPrecondition)
	})

	t.Run("P が break-glass でなければ errPrecondition", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		f.responses["sts get-caller-identity"+okrWrite("dev")] = okrCallerJSON("dev", "arn:aws:sts::"+okrAccounts["dev"]+":assumed-role/tabp-dev-admin/s")

		require.ErrorIs(t, requireRetireCallers(testOptions(), okrEnv(f, "dev"), "tabp-read-only", &bytes.Buffer{}), errPrecondition)
	})

	t.Run("P が R と別のアカウントなら errPrecondition", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		f.responses["sts get-caller-identity"+okrWrite("dev")] = okrCallerJSON("stg", okrBreakGlassCaller("stg"))

		require.ErrorIs(t, requireRetireCallers(testOptions(), okrEnv(f, "dev"), "tabp-read-only", &bytes.Buffer{}), errPrecondition)
	})

	t.Run("P の資格情報を読めなければ errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		f.responses["sts get-caller-identity"+okrWrite("dev")] = fail(t, "An error occurred (ExpiredToken)")

		require.ErrorIs(t, requireRetireCallers(testOptions(), okrEnv(f, "dev"), "tabp-read-only", &bytes.Buffer{}), errAWSFailed)
	})
}

func Test_readAliasTargets(t *testing.T) {
	t.Parallel()

	t.Run("alias を名前から鍵 ID へ返し、参照先の欠けた alias も空の ID で残す", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{"kms list-aliases": okrAliasesJSON(t, map[string]string{"alias/a": "k1"})})
		got, err := readAliasTargets(testClient(f))
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"alias/a": "k1", "alias/aws/s3": ""}, got)
	})

	for name, resp := range map[string]string{
		"一覧が無い":   `{}`,
		"続きが残る":   `{"Aliases":[],"Truncated":true}`,
		"続きの印が残る": `{"Aliases":[],"NextMarker":"m"}`,
		"名前が欠ける":  `{"Aliases":[{"TargetKeyId":"k1"}]}`,
		"名前が重なる":  `{"Aliases":[{"AliasName":"alias/a","TargetKeyId":"k1"},{"AliasName":"alias/a"}]}`,
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			_, err := readAliasTargets(testClient(newFakeAWS(t, map[string]awsResult{"kms list-aliases": ok(resp)})))
			require.ErrorIs(t, err, errAWSResponse)
		})
	}

	t.Run("読めなければ errAWSFailed", func(t *testing.T) {
		t.Parallel()

		_, err := readAliasTargets(testClient(newFakeAWS(t, map[string]awsResult{"kms list-aliases": fail(t, "An error occurred (AccessDeniedException)")})))
		require.ErrorIs(t, err, errAWSFailed)
	})
}

func okrAliasMap(env string) map[string]string {
	m := map[string]string{}

	for _, k := range okrKeysOf(env) {
		m["alias/"+retireNamePrefix(testProject, env, k.service)+"-tfstate"] = okrStateID(env, k.service)
		m[okrOutputAlias(env, k.service)] = k.id
	}

	return m
}

func Test_resolveRetireAliases(t *testing.T) {
	t.Parallel()

	t.Run("鍵ごとに対応する state の鍵と、退役の鍵の alias の有無を返す", func(t *testing.T) {
		t.Parallel()

		aliases := okrAliasMap("dev")
		delete(aliases, okrOutputAlias("dev", true))

		got, err := resolveRetireAliases(testProject, okrKeysOf("dev"), aliases)
		require.NoError(t, err)
		assert.Equal(t, []retireAliasState{{stateID: okrStateID("dev", false), aliased: true}, {stateID: okrStateID("dev", true), aliased: false}}, got)
	})

	for name, mutate := range map[string]func(m map[string]string){
		"state の鍵の alias が無い":       func(m map[string]string) { delete(m, "alias/tabp-dev-tfstate") },
		"払い出しの state の鍵の alias が無い": func(m map[string]string) { delete(m, "alias/tabp-svc-dev-tfstate") },
		"退役の鍵の alias が別の鍵を指す":       func(m map[string]string) { m[okrOutputAlias("dev", false)] = okrOtherKeyID },
		"退役の ID が state の鍵の ID と同じ": func(m map[string]string) { m["alias/tabp-dev-tfstate"] = okrOwnIDs["dev"] },
		"退役の ID が払い出しの state の鍵と同じ": func(m map[string]string) { m["alias/tabp-svc-dev-tfstate"] = okrOwnIDs["dev"] },
		"払い出しの退役の ID が state の鍵と同じ": func(m map[string]string) { m["alias/tabp-dev-tfstate"] = serviceRetiringKeyIDs["dev"] },
		"退役の鍵の alias の参照先が欠ける":      func(m map[string]string) { m[okrOutputAlias("dev", false)] = "" },
		"state の鍵の alias の参照先が欠ける":  func(m map[string]string) { m["alias/tabp-dev-tfstate"] = "" },
	} {
		t.Run(name+"なら errPrecondition", func(t *testing.T) {
			t.Parallel()

			aliases := okrAliasMap("dev")
			mutate(aliases)

			_, err := resolveRetireAliases(testProject, okrKeysOf("dev"), aliases)
			require.ErrorIs(t, err, errPrecondition)
		})
	}
}

const okrListBucket = "s3api list-object-versions --bucket b --no-paginate"

func Test_listBucketVersions(t *testing.T) {
	t.Parallel()

	t.Run("続きの印を辿って全版を読み、削除の印は数だけ数える", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{
			okrListBucket: ok(`{"IsTruncated":true,"NextKeyMarker":"k2","NextVersionIdMarker":"v2","Versions":[{"Key":"k1","VersionId":"v1","LastModified":"t1","IsLatest":true}],"DeleteMarkers":[{"Key":"k0","VersionId":"d0"}]}`),
			okrListBucket + " --key-marker k2 --version-id-marker v2": ok(`{"IsTruncated":false,"Versions":[{"Key":"k2","VersionId":"v2","LastModified":"t2","IsLatest":false}]}`),
		})

		got, markers, err := listBucketVersions(testClient(f), "b")
		require.NoError(t, err)
		assert.Equal(t, []objectVersion{{key: "k1", versionID: "v1", lastModified: "t1", latest: true}, {key: "k2", versionID: "v2", lastModified: "t2"}}, got)
		assert.Equal(t, 1, markers)
	})

	t.Run("版が0件の Bucket は空で返す", func(t *testing.T) {
		t.Parallel()

		got, markers, err := listBucketVersions(testClient(newFakeAWS(t, map[string]awsResult{okrListBucket: ok(`{"IsTruncated":false}`)})), "b")
		require.NoError(t, err)
		assert.Empty(t, got)
		assert.Zero(t, markers)
	})

	for name, resp := range map[string]string{
		"IsTruncated が無い":   `{"Versions":[]}`,
		"続きの印が欠ける":          `{"IsTruncated":true,"NextKeyMarker":"k2"}`,
		"版の VersionId が欠ける": `{"IsTruncated":false,"Versions":[{"Key":"k1","LastModified":"t1"}]}`,
		"削除の印の Key が欠ける":    `{"IsTruncated":false,"DeleteMarkers":[{"VersionId":"d0"}]}`,
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			_, _, err := listBucketVersions(testClient(newFakeAWS(t, map[string]awsResult{okrListBucket: ok(resp)})), "b")
			require.ErrorIs(t, err, errAWSResponse)
		})
	}

	t.Run("同じ印が繰り返されれば errAWSResponse", func(t *testing.T) {
		t.Parallel()

		page := ok(`{"IsTruncated":true,"NextKeyMarker":"k2","NextVersionIdMarker":"v2","Versions":[]}`)
		f := newFakeAWS(t, map[string]awsResult{okrListBucket: page, okrListBucket + " --key-marker k2 --version-id-marker v2": page})

		_, _, err := listBucketVersions(testClient(f), "b")
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("頁が上限まで終わらなければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		m := map[string]awsResult{okrListBucket: ok(`{"IsTruncated":true,"NextKeyMarker":"k","NextVersionIdMarker":"v0"}`)}
		for i := range maxVersionPages {
			m[fmt.Sprintf("%s --key-marker k --version-id-marker v%d", okrListBucket, i)] = ok(fmt.Sprintf(`{"IsTruncated":true,"NextKeyMarker":"k","NextVersionIdMarker":"v%d"}`, i+1))
		}

		_, _, err := listBucketVersions(testClient(newFakeAWS(t, m)), "b")
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("途中の頁の 403 は、そこまでを返さずに errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{
			okrListBucket: ok(`{"IsTruncated":true,"NextKeyMarker":"k2","NextVersionIdMarker":"v2","Versions":[{"Key":"k1","VersionId":"v1","LastModified":"t1"}]}`),
			okrListBucket + " --key-marker k2 --version-id-marker v2": fail(t, "An error occurred (AccessDenied) when calling the ListObjectVersions operation"),
		})

		got, markers, err := listBucketVersions(testClient(f), "b")
		require.ErrorIs(t, err, errAWSFailed)
		assert.Nil(t, got)
		assert.Zero(t, markers)
	})
}

func Test_keyIDOf(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "k1", keyIDOf("arn:aws:kms:"+testRegion+":x:key/k1"))
	assert.Equal(t, "k1", keyIDOf("k1"))
	assert.Equal(t, "arn:aws:kms:"+testRegion+":x:alias/a", keyIDOf("arn:aws:kms:"+testRegion+":x:alias/a"))
}

const okrHead = "s3api head-object --bucket b --key k1 --version-id v1"

func Test_headVersionKey(t *testing.T) {
	t.Parallel()

	v := objectVersion{key: "k1", versionID: "v1"}

	t.Run("版を指定して、暗号化の鍵の ID を読む", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{okrHead: ok(`{"SSEKMSKeyId":"arn:aws:kms:` + testRegion + `:x:key/k9"}`)})
		got, err := headVersionKey(namedClient(f, headObjectRead), "b", v)
		require.NoError(t, err)
		assert.Equal(t, "k9", got)
	})

	t.Run("SSEKMSKeyId が欠ければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		_, err := headVersionKey(namedClient(newFakeAWS(t, map[string]awsResult{okrHead: ok(`{"ServerSideEncryption":"AES256"}`)}), headObjectRead), "b", v)
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("namedReads に無い client では打たない", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, nil)
		_, err := headVersionKey(testClient(f), "b", v)
		require.ErrorIs(t, err, errNotAllowed)
		assert.Empty(t, f.calls)
	})
}

func okrTallyWorld(t *testing.T, versions string, heads map[string]string) *fakeAWS {
	t.Helper()

	m := map[string]awsResult{
		"s3api get-bucket-encryption --bucket b": okrEncryption("st"),
		okrListBucket:                            ok(versions),
	}

	for v, key := range heads {
		m["s3api head-object --bucket b --key "+v+" --version-id "+v] = ok(`{"SSEKMSKeyId":"arn:aws:kms:` + testRegion + `:x:key/` + key + `"}`)
	}

	return newFakeAWS(t, m)
}

func Test_tallyBucket(t *testing.T) {
	t.Parallel()

	t.Run("版を鍵ごとに数え、削除の印には head-object を打たない", func(t *testing.T) {
		t.Parallel()

		f := okrTallyWorld(t, `{"IsTruncated":false,"Versions":[`+
			`{"Key":"a","VersionId":"a","LastModified":"2026-12-01T00:00:00.000Z","IsLatest":true},`+
			`{"Key":"b","VersionId":"b","LastModified":"2026-12-03T00:00:00.000Z","IsLatest":false},`+
			`{"Key":"c","VersionId":"c","LastModified":"2026-12-02T00:00:00.000Z","IsLatest":true},`+
			`{"Key":"d","VersionId":"d","LastModified":"2026-12-02T00:00:00.000Z","IsLatest":true}],`+
			`"DeleteMarkers":[{"Key":"m","VersionId":"m"}]}`,
			map[string]string{"a": "old", "b": "old", "c": "st", "d": "third"})

		got, err := tallyBucket(namedClient(f, headObjectRead), "b", "st", "old")
		require.NoError(t, err)
		assert.Equal(t, bucketTally{bucket: "b", defaultKey: "st", versions: 4, markers: 1, retiringCurrent: 1, retiringNoncurrent: 1, state: 1, third: 1, retiringLatest: "2026-12-03T00:00:00.000Z"}, got)
		assert.NotContains(t, f.joined(), "s3api head-object --bucket b --key m --version-id m")
	})

	t.Run("既定の暗号化が SSE-KMS でなければ、既定の鍵を空にする", func(t *testing.T) {
		t.Parallel()

		f := okrTallyWorld(t, `{"IsTruncated":false}`, nil)
		f.responses["s3api get-bucket-encryption --bucket b"] = ok(`{"ServerSideEncryptionConfiguration":{"Rules":[{"ApplyServerSideEncryptionByDefault":{"SSEAlgorithm":"AES256"}}]}}`)

		got, err := tallyBucket(namedClient(f, headObjectRead), "b", "st", "old")
		require.NoError(t, err)
		assert.Empty(t, got.defaultKey)
	})

	t.Run("Bucket が無ければ、0件にせず errAWSFailed", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{"s3api get-bucket-encryption --bucket b": fail(t, "An error occurred (NoSuchBucket) when calling the GetBucketEncryption operation")})
		_, err := tallyBucket(namedClient(f, headObjectRead), "b", "st", "old")
		require.ErrorIs(t, err, errAWSFailed)
	})

	t.Run("既定の暗号化の規則がちょうど1つでなければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, map[string]awsResult{"s3api get-bucket-encryption --bucket b": ok(`{"ServerSideEncryptionConfiguration":{"Rules":[]}}`)})
		_, err := tallyBucket(namedClient(f, headObjectRead), "b", "st", "old")
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("SSEKMSKeyId が欠けた版は、どちらでもない鍵に数えずに errAWSResponse", func(t *testing.T) {
		t.Parallel()

		f := okrTallyWorld(t, `{"IsTruncated":false,"Versions":[{"Key":"a","VersionId":"a","LastModified":"t","IsLatest":true}]}`, nil)
		f.responses["s3api head-object --bucket b --key a --version-id a"] = ok(`{}`)

		got, err := tallyBucket(namedClient(f, headObjectRead), "b", "st", "old")
		require.ErrorIs(t, err, errAWSResponse)
		assert.Equal(t, bucketTally{}, got)
	})
}

func Test_judgeOutputBucket(t *testing.T) {
	t.Parallel()

	own := retiringKey{env: "dev", id: "old"}
	svc := retiringKey{env: "dev", service: true, id: "svcold"}
	ownAlias := retireAliasState{stateID: "st"}
	svcAlias := retireAliasState{stateID: "svcst"}

	for name, tc := range map[string]struct {
		t        bucketTally
		k        retiringKey
		a        retireAliasState
		switched bool
		ok       bool
	}{
		"本リポジトリ: state の鍵の版が在っても OK":          {bucketTally{bucket: "b", defaultKey: "st", versions: 2, state: 2}, own, ownAlias, false, true},
		"本リポジトリ: 既定の鍵が旧の鍵なら NG（merge の前）":     {bucketTally{bucket: "b", defaultKey: "old"}, own, ownAlias, false, false},
		"本リポジトリ: 既定の鍵が旧の鍵なら NG（予約の前）":         {bucketTally{bucket: "b", defaultKey: "old"}, own, ownAlias, true, false},
		"本リポジトリ: 既定の鍵が第三の鍵なら NG":              {bucketTally{bucket: "b", defaultKey: "x"}, own, ownAlias, true, false},
		"本リポジトリ: 旧の鍵の非現行の版が1件在れば NG":          {bucketTally{bucket: "b", defaultKey: "st", versions: 1, retiringNoncurrent: 1}, own, ownAlias, true, false},
		"本リポジトリ: 第三の鍵の版が在れば NG":               {bucketTally{bucket: "b", defaultKey: "st", versions: 1, third: 1}, own, ownAlias, true, false},
		"払い出し: merge の前に既定の鍵が旧の鍵なら OK":        {bucketTally{bucket: "b", defaultKey: "svcold"}, svc, svcAlias, false, true},
		"払い出し: merge の前に既定の鍵が旧の鍵でなければ NG":     {bucketTally{bucket: "b", defaultKey: "svcst"}, svc, svcAlias, false, false},
		"払い出し: 予約の前に既定の鍵が払い出しの state の鍵なら OK": {bucketTally{bucket: "b", defaultKey: "svcst"}, svc, svcAlias, true, true},
		"払い出し: 予約の前に既定の鍵が旧の鍵なら NG":            {bucketTally{bucket: "b", defaultKey: "svcold"}, svc, svcAlias, true, false},
		"払い出し: 削除の印が1件在れば NG":                 {bucketTally{bucket: "b", defaultKey: "svcst", markers: 1}, svc, svcAlias, true, false},
		"払い出し: 版が1件在れば NG":                    {bucketTally{bucket: "b", defaultKey: "svcst", versions: 1, state: 1}, svc, svcAlias, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			var out bytes.Buffer

			r := newReport(&out, "x")
			judgeOutputBucket(r, tc.t, tc.k, tc.a, tc.switched)

			if tc.ok {
				require.NoError(t, r.result())
			} else {
				require.ErrorIs(t, r.result(), errNG)
			}
		})
	}

	t.Run("集計の行を出す", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		judgeOutputBucket(newReport(&out, "x"), bucketTally{bucket: "b", defaultKey: "st", versions: 3, markers: 1, retiringNoncurrent: 1, state: 2, retiringLatest: "t9"}, own, ownAlias, false)
		assert.Contains(t, out.String(), "  b: 既定の鍵 state の鍵、版 3（削除の印 1）、旧の鍵の版 現行 0・非現行 1（最も新しい t9）、state の鍵の版 2、どちらでもない鍵の版 0\n")
	})
}

func Test_checkEnvOutputVersions(t *testing.T) {
	t.Parallel()

	t.Run("本リポジトリの2つと払い出しの2つの Bucket を R の client で読み、版に head-object を打つ", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		e := okrEnv(f, "dev")
		aliases := []retireAliasState{{stateID: okrStateID("dev", false), aliased: true}, {stateID: okrStateID("dev", true), aliased: true}}

		var out bytes.Buffer

		r := newReport(&out, "x")
		require.NoError(t, checkEnvOutputVersions(testOptions(), e, aliases, true, r))
		require.NoError(t, r.result())
		assert.Contains(t, f.joined(), "s3api head-object --bucket "+okrBucket("dev", false, tfoutput.BucketApply)+" --key pr/1 --version-id v1"+okrRead("dev"))
		assert.Contains(t, f.joined(), "s3api get-bucket-encryption --bucket "+okrBucket("dev", true, tfoutput.BucketPlan)+okrRead("dev"))

		for _, c := range f.joined() {
			assert.NotContains(t, c, "bg-dev")
		}
	})

	t.Run("読み取りの異常は env を添えて返す", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		f.responses["s3api get-bucket-encryption --bucket "+okrBucket("dev", true, tfoutput.BucketApply)+okrRead("dev")] = fail(t, "An error occurred (AccessDenied)")
		aliases := []retireAliasState{{stateID: okrStateID("dev", false)}, {stateID: okrStateID("dev", true)}}

		err := checkEnvOutputVersions(testOptions(), okrEnv(f, "dev"), aliases, true, newReport(&bytes.Buffer{}, "x"))
		require.ErrorIs(t, err, errAWSFailed)
		assert.Contains(t, err.Error(), "env dev の tabp-svc-dev-tfapply")
	})
}

func Test_envRetireAliases(t *testing.T) {
	t.Parallel()

	t.Run("R の client で alias を読んで解く", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{noAlias: map[string]bool{okrOwnIDs["dev"]: true}})
		got, err := envRetireAliases(testOptions(), okrEnv(f, "dev"))
		require.NoError(t, err)
		assert.Equal(t, []retireAliasState{{stateID: okrStateID("dev", false)}, {stateID: okrStateID("dev", true), aliased: true}}, got)
		assert.Equal(t, []string{"kms list-aliases" + okrRead("dev")}, f.joined())
	})

	t.Run("読めなければ env を添えて返す", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		f.responses["kms list-aliases"+okrRead("dev")] = fail(t, "An error occurred (AccessDeniedException)")

		_, err := envRetireAliases(testOptions(), okrEnv(f, "dev"))
		require.ErrorIs(t, err, errAWSFailed)
		assert.Contains(t, err.Error(), "env dev")
	})
}

func Test_checkOutputKeyVersions(t *testing.T) {
	t.Parallel()

	t.Run("予約の前の判定で、18の Bucket が揃えば完了する", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		o := okrOptions(t, okrFiles(t))
		o.requireSwitched = true
		term, out := tty("")

		require.NoError(t, checkOutputKeyVersions(o, okrClient(f), term))
		assert.Empty(t, f.writes())
		// 本リポジトリの12 Bucket に3つずつ、払い出しの6 Bucket に2つずつの判定。
		assert.Equal(t, 12*3+6*2, strings.Count(out.String(), "✅ "))
		assert.Equal(t, "sts get-caller-identity"+okrRead("admin"), f.joined()[0])
	})

	t.Run("merge の前の判定は、払い出しの既定の鍵が旧の鍵であることを求める", func(t *testing.T) {
		t.Parallel()

		term, _ := tty("")
		require.NoError(t, checkOutputKeyVersions(okrOptions(t, okrFiles(t)), okrClient(okrWorld(t, okrSpec{premerge: true})), term))

		term, _ = tty("")
		require.ErrorIs(t, checkOutputKeyVersions(okrOptions(t, okrFiles(t)), okrClient(okrWorld(t, okrSpec{})), term), errNG)
	})

	t.Run("旧の鍵の版が1件でも在れば errNG", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		f.responses["s3api head-object --bucket "+okrBucket("prd", false, tfoutput.BucketPlan)+" --key pr/1 --version-id v1"+okrRead("prd")] = ok(`{"SSEKMSKeyId":"` + okrOwnIDs["prd"] + `"}`)
		o := okrOptions(t, okrFiles(t))
		o.requireSwitched = true
		term, _ := tty("")

		require.ErrorIs(t, checkOutputKeyVersions(o, okrClient(f), term), errNG)
	})

	t.Run("6つ目の env の R が read_only でなければ、どの Bucket も読まずに errPrecondition", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		f.responses["sts get-caller-identity"+okrRead("prd")] = okrCallerJSON("prd", okrSSOCaller("prd", "tabp-terraform-plan"))
		o := okrOptions(t, okrFiles(t))
		o.requireSwitched = true
		term, _ := tty("")

		require.ErrorIs(t, checkOutputKeyVersions(o, okrClient(f), term), errPrecondition)
		assert.NotContains(t, f.ops(), "s3api list-object-versions")
	})

	t.Run("env が足りなければ、aws を起動する前に errUsage", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, nil)
		o := okrOptions(t, okrFiles(t))
		o.profiles = "dev=ro-dev"
		term, _ := tty("")

		require.ErrorIs(t, checkOutputKeyVersions(o, okrClient(f), term), errUsage)
		assert.Empty(t, f.calls)
	})

	t.Run("退役の ID が現役の state の鍵と同じなら errPrecondition", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		aliases := okrAliasMap("stg")
		aliases["alias/tabp-svc-stg-tfstate"] = serviceRetiringKeyIDs["stg"]
		delete(aliases, okrOutputAlias("stg", true))
		f.responses["kms list-aliases"+okrRead("stg")] = okrAliasesJSON(t, aliases)
		o := okrOptions(t, okrFiles(t))
		o.requireSwitched = true
		term, _ := tty("")

		require.ErrorIs(t, checkOutputKeyVersions(o, okrClient(f), term), errPrecondition)
	})
}

func Test_readRetireEvidence(t *testing.T) {
	t.Parallel()

	read := func(t *testing.T, ev string) ([]retireEvidence, string, error) {
		t.Helper()

		files := okrFiles(t)
		files[okrEvidenceFile] = ev
		o := okrOptions(t, files)
		o.evidence = okrEvidenceFile

		var out bytes.Buffer

		rows, err := readRetireEvidence(o, &out)

		return rows, out.String(), err
	}

	t.Run("揃った6行を読み、形と揃いだけを確かめたことと行を出す", func(t *testing.T) {
		t.Parallel()

		rows, out, err := read(t, okrEvidence(t, nil))
		require.NoError(t, err)
		assert.Len(t, rows, 6)
		assert.Contains(t, out, "事実であることは確かめていない")
		assert.Contains(t, out, "  prd-identity: apply run 101 attempt 1 success、PR-1 の plan run 102 attempt 1 pass（forget 5）、PR-2 の plan run 103 attempt 2（変更 0）\n")
	})

	set := func(i int, k string, v any) func(rows []map[string]any) []map[string]any {
		return func(rows []map[string]any) []map[string]any {
			rows[i][k] = v

			return rows
		}
	}

	for name, mutate := range map[string]func(rows []map[string]any) []map[string]any{
		"行が欠ける":                    func(rows []map[string]any) []map[string]any { return rows[:5] },
		"行が余る":                     func(rows []map[string]any) []map[string]any { return append(rows, rows[0]) },
		"root が重なる":                set(5, "root", "admin-identity"),
		"root が identity root でない": set(5, "root", "prd-workload"),
		"PR-1 の revision が行で違う":    set(3, "pr1_revision", strings.Repeat("c", 40)),
		"PR-2 の revision が行で違う":    set(3, "pr2_revision", strings.Repeat("c", 40)),
		"revision が40桁でない":         set(0, "pr1_revision", "abc"),
		"apply が成功でない":             set(2, "apply_result", "failure"),
		"apply の run が数でない":        set(2, "apply_run", "x"),
		"PR-1 の plan の照合が合格でない":    set(1, "pr1_plan_result", "fail"),
		"forget の件数が組の数と違う":        set(3, "pr1_plan_forgets", 3),
		"forget の件数が無い":            func(rows []map[string]any) []map[string]any { delete(rows[0], "pr1_plan_forgets"); return rows },
		"PR-2 の変更の件数が0でない":         set(4, "pr2_plan_changes", 1),
		"PR-2 の変更の件数が無い":           func(rows []map[string]any) []map[string]any { delete(rows[4], "pr2_plan_changes"); return rows },
		"知らない欄が在る":                 set(0, "note", "x"),
	} {
		t.Run(name+"なら errPrecondition", func(t *testing.T) {
			t.Parallel()

			_, _, err := read(t, okrEvidence(t, mutate))
			require.ErrorIs(t, err, errPrecondition)
		})
	}

	dup := strings.Replace(okrEvidence(t, nil), `"apply_result":"success"`, `"apply_result":"failure","apply_result":"success"`, 1)
	require.NotEqual(t, okrEvidence(t, nil), dup)

	for name, ev := range map[string]string{"JSON でない": "x", "配列の後ろに余分": okrEvidence(t, nil) + "[]", "空の配列": "[]", "同じ行に同じ欄が2つ在る": dup} {
		t.Run(name+"なら errPrecondition", func(t *testing.T) {
			t.Parallel()

			_, _, err := read(t, ev)
			require.ErrorIs(t, err, errPrecondition)
		})
	}

	t.Run("ファイルを読めなければ errPrecondition", func(t *testing.T) {
		t.Parallel()

		o := okrOptions(t, okrFiles(t))
		o.evidence = "missing.json"

		_, err := readRetireEvidence(o, &bytes.Buffer{})
		require.ErrorIs(t, err, errPrecondition)
	})
}

func Test_requireNoManageOutputKey(t *testing.T) {
	t.Parallel()

	getPolicy := "iam get-policy --policy-arn " + okrManageARN("dev") + okrRead("dev")
	getVersion := "iam get-policy-version --policy-arn " + okrManageARN("dev") + " --version-id v3" + okrRead("dev")

	t.Run("カスタマー管理ポリシーの既定の版に ManageOutputKey が無ければ通す。role の inline policy は読まない", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		require.NoError(t, requireNoManageOutputKey(testOptions(), okrEnv(f, "dev")))
		assert.Equal(t, []string{getPolicy, getVersion}, f.joined())
	})

	for name, tc := range map[string]struct {
		policy, version awsResult
		want            error
	}{
		"ManageOutputKey の文が在る":                {ok(`{"Policy":{"DefaultVersionId":"v3"}}`), ok(`{"PolicyVersion":{"Document":{"Statement":[{"Sid":"ManageOutputKey"}]}}}`), errPrecondition},
		"ManageOutputKey の文が1つの object で在る":    {ok(`{"Policy":{"DefaultVersionId":"v3"}}`), ok(`{"PolicyVersion":{"Document":{"Statement":{"Sid":"ManageOutputKey"}}}}`), errPrecondition},
		"ManageOutputKey の Sid が escape で書かれる": {ok(`{"Policy":{"DefaultVersionId":"v3"}}`), ok(`{"PolicyVersion":{"Document":{"Statement":[{"Sid":"ManageOutputKey"}]}}}`), errPrecondition},
		"policy が無い":      {awsResult{}, awsResult{}, errAWSFailed},
		"既定の版を読めない":       {ok(`{"Policy":{}}`), awsResult{}, errAWSResponse},
		"版が 403":          {ok(`{"Policy":{"DefaultVersionId":"v3"}}`), awsResult{}, errAWSFailed},
		"Statement が無い":   {ok(`{"Policy":{"DefaultVersionId":"v3"}}`), ok(`{"PolicyVersion":{"Document":{"Version":"2012-10-17"}}}`), errAWSResponse},
		"文が object でない":   {ok(`{"Policy":{"DefaultVersionId":"v3"}}`), ok(`{"PolicyVersion":{"Document":{"Statement":[null]}}}`), errAWSResponse},
		"Statement が文字列":  {ok(`{"Policy":{"DefaultVersionId":"v3"}}`), ok(`{"PolicyVersion":{"Document":{"Statement":"x"}}}`), errAWSResponse},
		"Statement が空の配列": {ok(`{"Policy":{"DefaultVersionId":"v3"}}`), ok(`{"PolicyVersion":{"Document":{"Statement":[]}}}`), errAWSResponse},
		"版が無い":            {ok(`{"Policy":{"DefaultVersionId":"v3"}}`), ok(`{}`), errAWSResponse},
	} {
		t.Run(name+"なら、文が無いと読まずに止まる", func(t *testing.T) {
			t.Parallel()

			f := okrWorld(t, okrSpec{})

			switch name {
			case "policy が無い":
				f.responses[getPolicy] = fail(t, "An error occurred (NoSuchEntity) when calling the GetPolicy operation")
			case "版が 403":
				f.responses[getVersion] = fail(t, "An error occurred (AccessDenied) when calling the GetPolicyVersion operation")
			default:
				f.responses[getPolicy] = tc.policy
				if tc.version.stdout != nil {
					f.responses[getVersion] = tc.version
				}
			}

			require.ErrorIs(t, requireNoManageOutputKey(testOptions(), okrEnv(f, "dev")), tc.want)
		})
	}
}

func Test_describeOutputKey(t *testing.T) {
	t.Parallel()

	const describe = "kms describe-key --key-id k1"

	t.Run("状態と削除の予定日を読む", func(t *testing.T) {
		t.Parallel()

		got, err := describeOutputKey(testClient(newFakeAWS(t, map[string]awsResult{describe: okrKeyJSON("k1", keyStatePending)})), "k1")
		require.NoError(t, err)
		assert.Equal(t, keyMeta{state: keyStatePending, deletionDate: okrDeletionDate}, got)

		got, err = describeOutputKey(testClient(newFakeAWS(t, map[string]awsResult{describe: okrKeyJSON("k1", keyStateEnabled)})), "k1")
		require.NoError(t, err)
		assert.Equal(t, keyMeta{state: keyStateEnabled}, got)
	})

	t.Run("NotFound は済みと読まずに errPrecondition", func(t *testing.T) {
		t.Parallel()

		_, err := describeOutputKey(testClient(newFakeAWS(t, map[string]awsResult{describe: fail(t, retireNotFoundKM)})), "k1")
		require.ErrorIs(t, err, errPrecondition)
	})

	for name, resp := range map[string]string{
		"別の ID":       `{"KeyMetadata":{"KeyId":"k2","KeyState":"Enabled","KeyManager":"CUSTOMER"}}`,
		"AWS managed": `{"KeyMetadata":{"KeyId":"k1","KeyState":"Enabled","KeyManager":"AWS"}}`,
		"状態が無い":       `{"KeyMetadata":{"KeyId":"k1","KeyManager":"CUSTOMER"}}`,
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			_, err := describeOutputKey(testClient(newFakeAWS(t, map[string]awsResult{describe: ok(resp)})), "k1")
			require.ErrorIs(t, err, errAWSResponse)
		})
	}

	t.Run("読めなければ errAWSFailed", func(t *testing.T) {
		t.Parallel()

		_, err := describeOutputKey(testClient(newFakeAWS(t, map[string]awsResult{describe: fail(t, "An error occurred (AccessDeniedException)")})), "k1")
		require.ErrorIs(t, err, errAWSFailed)
	})
}

func Test_readKeyPolicy(t *testing.T) {
	t.Parallel()

	const get = "kms get-key-policy --key-id k1 --policy-name default"

	t.Run("default の Key Policy を読む", func(t *testing.T) {
		t.Parallel()

		got, err := readKeyPolicy(testClient(newFakeAWS(t, map[string]awsResult{get: okrPolicyJSON(t, `{"Statement":[]}`)})), "k1")
		require.NoError(t, err)
		assert.JSONEq(t, `{"Statement":[]}`, got)
	})

	t.Run("Policy が無ければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		_, err := readKeyPolicy(testClient(newFakeAWS(t, map[string]awsResult{get: ok(`{}`)})), "k1")
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("読めなければ errAWSFailed", func(t *testing.T) {
		t.Parallel()

		_, err := readKeyPolicy(testClient(newFakeAWS(t, map[string]awsResult{get: fail(t, "An error occurred (AccessDeniedException)")})), "k1")
		require.ErrorIs(t, err, errAWSFailed)
	})
}

func Test_breakGlassRoleARN(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "arn:aws:iam::"+okrAccounts["dev"]+":role/break-glass/tabp-break-glass", breakGlassRoleARN("tabp", okrCallerOf("dev")))
}

func Test_retireStatement(t *testing.T) {
	t.Parallel()

	b, err := json.Marshal(retireStatement("tabp", okrCallerOf("dev")))
	require.NoError(t, err)
	assert.JSONEq(t, `{"Sid":"BreakGlassKeyRetire","Effect":"Allow","Principal":{"AWS":"arn:aws:iam::`+okrAccounts["dev"]+`:root"},`+
		`"Action":["kms:ScheduleKeyDeletion","kms:DeleteAlias"],"Resource":"*",`+
		`"Condition":{"ArnEquals":{"aws:PrincipalArn":"arn:aws:iam::`+okrAccounts["dev"]+`:role/break-glass/tabp-break-glass"}}}`, string(b))
}

func Test_parseKeyPolicy(t *testing.T) {
	t.Parallel()

	t.Run("Statement の外の欄と、Statement の並びに分ける", func(t *testing.T) {
		t.Parallel()

		top, stmts, err := parseKeyPolicy(`{"Version":"2012-10-17","Id":"x","Statement":[{"Sid":"A"},{"Sid":"B"}]}`)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"Version": "2012-10-17", "Id": "x"}, top)
		assert.Equal(t, []map[string]any{{"Sid": "A"}, {"Sid": "B"}}, stmts)
	})

	for name, doc := range map[string]string{
		"JSON でない":           "x",
		"null":               "null",
		"Statement が無い":      `{"Version":"2012-10-17"}`,
		"Statement が object": `{"Statement":{"Sid":"A"}}`,
		"文が object でない":      `{"Statement":["A"]}`,
		"後ろに余分":              `{"Statement":[]}{}`,
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			_, _, err := parseKeyPolicy(doc)
			require.ErrorIs(t, err, errAWSResponse)
		})
	}
}

func Test_statementsWithSid(t *testing.T) {
	t.Parallel()

	stmts := []map[string]any{{"Sid": "A"}, {"Sid": "B", "n": 1}, {"Sid": "B", "n": 2}, {}}
	assert.Equal(t, []map[string]any{{"Sid": "B", "n": 1}, {"Sid": "B", "n": 2}}, statementsWithSid(stmts, "B"))
	assert.Empty(t, statementsWithSid(stmts, "C"))
}

func Test_principalARNOf(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "arn:r", principalARNOf(map[string]any{"Condition": map[string]any{"ArnEquals": map[string]any{"aws:PrincipalArn": "arn:r"}}}))
	assert.Empty(t, principalARNOf(map[string]any{"Condition": map[string]any{"StringEquals": map[string]any{"aws:PrincipalArn": "arn:r"}}}))
	assert.Empty(t, principalARNOf(map[string]any{"Condition": map[string]any{"ArnEquals": map[string]any{"aws:PrincipalArn": []any{"arn:r"}}}}))
	assert.Empty(t, principalARNOf(map[string]any{}))
}

func Test_samePolicy(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		a, b string
		want bool
	}{
		"空白と鍵の順と文の順だけが違えば同じ": {`{"Version":"1","Statement":[{"Sid":"A","Effect":"Allow"},{"Sid":"B"}]}`, "{\n \"Statement\": [{\"Sid\":\"B\"}, {\"Effect\":\"Allow\",\"Sid\":\"A\"}], \"Version\": \"1\"}", true},
		"文の中身が違えば違う":         {`{"Statement":[{"Sid":"A","Action":"kms:Decrypt"}]}`, `{"Statement":[{"Sid":"A","Action":["kms:Decrypt"]}]}`, false},
		"文の数が違えば違う":          {`{"Statement":[{"Sid":"A"}]}`, `{"Statement":[{"Sid":"A"},{"Sid":"A"}]}`, false},
		"Statement の外が違えば違う": {`{"Version":"1","Statement":[]}`, `{"Version":"2","Statement":[]}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := samePolicy(tc.a, tc.b)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("読めない文書は errAWSResponse", func(t *testing.T) {
		t.Parallel()

		_, err := samePolicy(`{"Statement":[]}`, "x")
		require.ErrorIs(t, err, errAWSResponse)
	})
}

func Test_appendRetireStatement(t *testing.T) {
	t.Parallel()

	stmt := retireStatement(testProject, okrCallerOf("dev"))

	t.Run("元の文を保ったまま1文だけ足す", func(t *testing.T) {
		t.Parallel()

		got, err := appendRetireStatement(okrServicePolicy("dev"), stmt)
		require.NoError(t, err)

		_, before, err := parseKeyPolicy(okrServicePolicy("dev"))
		require.NoError(t, err)

		top, after, err := parseKeyPolicy(got)
		require.NoError(t, err)
		assert.Equal(t, map[string]any{"Version": "2012-10-17"}, top)
		require.Len(t, after, len(before)+1)
		assert.Equal(t, before, after[:len(before)])

		last, err := json.Marshal(after[len(before)])
		require.NoError(t, err)

		want, err := json.Marshal(stmt)
		require.NoError(t, err)
		assert.JSONEq(t, string(want), string(last))
	})

	t.Run("元に BreakGlassKeyRetire が在れば errPrecondition", func(t *testing.T) {
		t.Parallel()

		_, err := appendRetireStatement(`{"Statement":[{"Sid":"BreakGlassKeyRetire"}]}`, stmt)
		require.ErrorIs(t, err, errPrecondition)
	})

	t.Run("読めない文書は errAWSResponse", func(t *testing.T) {
		t.Parallel()

		_, err := appendRetireStatement("x", stmt)
		require.ErrorIs(t, err, errAWSResponse)
	})
}

func Test_planServiceKeyPolicy(t *testing.T) {
	t.Parallel()

	stmt := retireStatement(testProject, okrCallerOf("dev"))
	orig := okrServicePolicy("dev")
	added := okrAdded(t, "dev")

	for name, tc := range map[string]struct {
		backup  string
		found   bool
		current string
		want    servicePolicyStep
	}{
		"控えが無く、文も無い":   {"", false, orig, policyFresh},
		"控えと同じ":        {orig, true, orig, policyPut},
		"控えに1文を足した形":   {orig, true, added, policySkip},
		"控えと空白と順だけが違う": {orig, true, strings.ReplaceAll(orig, ",", ", "), policyPut},
	} {
		t.Run(name+"なら進める", func(t *testing.T) {
			t.Parallel()

			got, err := planServiceKeyPolicy([]byte(tc.backup), tc.found, tc.current, stmt)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	dup := strings.Replace(added, `],"Version"`, `,{"Sid":"BreakGlassKeyRetire"}],"Version"`, 1)
	require.NotEqual(t, added, dup)

	otherAction := strings.Replace(added, "kms:DeleteAlias", "kms:CancelKeyDeletion", 1)
	otherPrincipal := strings.Replace(added, ":root\"},\"Resource\":\"*\",\"Sid\":\"BreakGlassKeyRetire\"", ":user/x\"},\"Resource\":\"*\",\"Sid\":\"BreakGlassKeyRetire\"", 1)
	changedOrig := strings.Replace(added, "kms:Describe*", "kms:*", 1)
	sessionARN := strings.ReplaceAll(orig, "role/break-glass/tabp-break-glass", "role/tabp-break-glass")
	// 足した文は最後に在るので、break-glass の role の ARN の最後の出現が足した文の Condition である。
	at := strings.LastIndex(added, "role/break-glass/tabp-break-glass")
	otherCondition := added[:at] + "role/break-glass/tabp-other" + added[at+len("role/break-glass/tabp-break-glass"):]
	require.Contains(t, otherCondition, `"Sid":"BreakGlassKeyRetire"`)

	for _, changed := range []string{otherAction, otherPrincipal, changedOrig, otherCondition} {
		require.NotEqual(t, added, changed)
	}

	require.NotEqual(t, orig, sessionARN)

	for name, tc := range map[string]struct {
		backup  string
		found   bool
		current string
	}{
		"控えが無く、文が既に在る":                         {"", false, added},
		"同じ Sid が2件":                           {orig, true, dup},
		"Action が違う":                           {orig, true, otherAction},
		"Principal が違う":                        {orig, true, otherPrincipal},
		"足した文の Condition だけが違う":                {orig, true, otherCondition},
		"元の文が控えと違う":                            {orig, true, changedOrig},
		"控えに既に文が在る":                            {added, true, added},
		"BreakGlassKeyRecovery の値が path を含まない": {"", false, sessionARN},
		"BreakGlassKeyRecovery が無い":            {"", false, `{"Statement":[{"Sid":"AccountKeyAdministration"}]}`},
	} {
		t.Run(name+"なら errPrecondition", func(t *testing.T) {
			t.Parallel()

			_, err := planServiceKeyPolicy([]byte(tc.backup), tc.found, tc.current, stmt)
			require.ErrorIs(t, err, errPrecondition)
		})
	}

	t.Run("今の文書を読めなければ errAWSResponse", func(t *testing.T) {
		t.Parallel()

		_, err := planServiceKeyPolicy([]byte(orig), true, "x", stmt)
		require.ErrorIs(t, err, errAWSResponse)
	})
}

func Test_retireBackupName(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "dev-svc-tfoutput-k1-key-policy.json", retireBackupName(retiringKey{env: "dev", service: true, id: "k1"}))
}

// t.Chdir は t.Parallel と両立しないので、この関数のケースは並べない。
func Test_readRetireBackup(t *testing.T) {
	t.Run("控えを読む", func(t *testing.T) {
		t.Chdir(t.TempDir())

		require.NoError(t, os.MkdirAll(retireBackupDir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(retireBackupDir, "x.json"), []byte(`{}`), 0o600))

		b, found, err := readRetireBackup("x.json")
		require.NoError(t, err)
		assert.True(t, found)
		assert.Equal(t, `{}`, string(b))
	})

	t.Run("directory も控えも無ければ false", func(t *testing.T) {
		t.Chdir(t.TempDir())

		_, found, err := readRetireBackup("x.json")
		require.NoError(t, err)
		assert.False(t, found)

		require.NoError(t, os.MkdirAll(retireBackupDir, 0o700))

		_, found, err = readRetireBackup("x.json")
		require.NoError(t, err)
		assert.False(t, found)
	})

	t.Run("directory が symlink なら読まない", func(t *testing.T) {
		t.Chdir(t.TempDir())

		require.NoError(t, os.MkdirAll(filepath.Join("real", "b3-retire"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join("real", "b3-retire", "x.json"), []byte(`{}`), 0o600))
		require.NoError(t, os.MkdirAll("tmp", 0o700))
		require.NoError(t, os.Symlink(filepath.Join("..", "real"), filepath.Join("tmp", "owner")))

		_, _, err := readRetireBackup("x.json")
		require.Error(t, err)
	})

	t.Run("控えが symlink なら読まない", func(t *testing.T) {
		t.Chdir(t.TempDir())

		require.NoError(t, os.MkdirAll(retireBackupDir, 0o700))
		require.NoError(t, os.WriteFile("other.json", []byte(`{}`), 0o600))
		require.NoError(t, os.Symlink(filepath.Join("..", "..", "..", "other.json"), filepath.Join(retireBackupDir, "x.json")))

		_, _, err := readRetireBackup("x.json")
		require.Error(t, err)
	})

	t.Run("directory を含む名前は読まない", func(t *testing.T) {
		t.Chdir(t.TempDir())

		_, _, err := readRetireBackup("../x.json")
		require.Error(t, err)
	})
}

// t.Chdir は t.Parallel と両立しないので、この関数のケースは並べない。
func Test_writeRetireBackup(t *testing.T) {
	name := filepath.Join(retireBackupDir, "x.json")

	t.Run("tmp/owner/b3-retire を作り、本人だけが読み書きできる file を書き、一時 file を残さない", func(t *testing.T) {
		t.Chdir(t.TempDir())

		require.NoError(t, writeRetireBackup("x.json", []byte(`{}`)))

		b, err := os.ReadFile(name)
		require.NoError(t, err)
		assert.Equal(t, `{}`, string(b))

		info, err := os.Stat(name)
		require.NoError(t, err)
		assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())

		found, err := filepath.Glob(filepath.Join(retireBackupDir, "*.partial"))
		require.NoError(t, err)
		assert.Empty(t, found)
	})

	t.Run("既に在る控えを置き換えず、一時 file も残さない", func(t *testing.T) {
		t.Chdir(t.TempDir())

		require.NoError(t, writeRetireBackup("x.json", []byte(`first`)))
		require.ErrorIs(t, writeRetireBackup("x.json", []byte(`second`)), fs.ErrExist)

		b, err := os.ReadFile(name)
		require.NoError(t, err)
		assert.Equal(t, `first`, string(b))

		found, err := filepath.Glob(filepath.Join(retireBackupDir, "*.partial"))
		require.NoError(t, err)
		assert.Empty(t, found)
	})

	for label, link := range map[string]string{"tmp/owner": filepath.Join("tmp", "owner"), "tmp/owner/b3-retire": retireBackupDir} {
		t.Run(label+" が symlink なら、その先へ書かない", func(t *testing.T) {
			t.Chdir(t.TempDir())

			outside := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Dir(link), 0o700))
			require.NoError(t, os.Symlink(outside, link))
			require.Error(t, writeRetireBackup("x.json", []byte(`{}`)))

			found, err := filepath.Glob(filepath.Join(outside, "*"))
			require.NoError(t, err)
			assert.Empty(t, found)
		})
	}

	t.Run("directory を含む名前は書かない", func(t *testing.T) {
		t.Chdir(t.TempDir())

		require.Error(t, writeRetireBackup("../x.json", []byte(`{}`)))
	})
}

func Test_prepareOutputKeyRetire(t *testing.T) {
	t.Parallel()

	t.Run("6つの env の前提が揃えば、9本の状態と読み分けを返し、何も書かない", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{state: map[string]string{okrOwnIDs["admin"]: keyStatePending}})
		store := newMemBackup()
		term, out := tty("")

		got, err := prepareOutputKeyRetire(okrRetireOptions(t, okrFiles(t), store, true), okrClient(f), term)
		require.NoError(t, err)
		require.Len(t, got, 9)
		assert.Equal(t, keyStatePending, got[0].state)
		assert.Equal(t, keyStateEnabled, got[4].state)
		assert.True(t, got[4].key.service)
		assert.Equal(t, policyFresh, got[4].policy)
		assert.Empty(t, f.writes())
		assert.Empty(t, store.writes)
		assert.Contains(t, out.String(), "# 統括の記録")
		assert.Equal(t, "sts get-caller-identity"+okrRead("admin"), f.joined()[0])
		// 払い出しの鍵の状態と Key Policy は P で、Bucket と alias は R で読む。
		assert.Contains(t, f.joined(), okrGetPolicy(serviceRetiringKeyIDs["dev"], "dev"))
		assert.Contains(t, f.joined(), "kms list-aliases"+okrRead("dev"))
	})

	for name, tc := range map[string]struct {
		spec   okrSpec
		mutate func(t *testing.T, f *fakeAWS, files map[string]string)
		want   error
	}{
		"6つ目の env の鍵が Disabled": {okrSpec{state: map[string]string{okrOwnIDs["prd"]: "Disabled"}}, nil, errPrecondition},
		"6つ目の env の払い出しの鍵が NotFound": {okrSpec{}, func(t *testing.T, f *fakeAWS, _ map[string]string) {
			f.responses["kms describe-key --key-id "+serviceRetiringKeyIDs["prd"]+okrWrite("prd")] = fail(t, retireNotFoundKM)
		}, errPrecondition},
		"6つ目の env に ManageOutputKey が残る": {okrSpec{}, func(_ *testing.T, f *fakeAWS, _ map[string]string) {
			f.responses["iam get-policy-version --policy-arn "+okrManageARN("prd")+" --version-id v3"+okrRead("prd")] = ok(`{"PolicyVersion":{"Document":{"Statement":[{"Sid":"ManageOutputKey"}]}}}`)
		}, errPrecondition},
		"6つ目の env の旧の鍵の版が1件在る": {okrSpec{}, func(_ *testing.T, f *fakeAWS, _ map[string]string) {
			f.responses["s3api head-object --bucket "+okrBucket("prd", false, tfoutput.BucketApply)+" --key pr/1 --version-id v1"+okrRead("prd")] = ok(`{"SSEKMSKeyId":"` + okrOwnIDs["prd"] + `"}`)
		}, errNG},
		"払い出しの Bucket が切り替えの前": {okrSpec{premerge: true}, nil, errNG},
		"6つ目の env の払い出しの Key Policy に控えの無い文が在る": {okrSpec{}, func(t *testing.T, f *fakeAWS, _ map[string]string) {
			f.responses[okrGetPolicy(serviceRetiringKeyIDs["prd"], "prd")] = okrPolicyJSON(t, okrAdded(t, "prd"))
		}, errPrecondition},
		"identity root の字面と alias の参照先が違う": {okrSpec{}, func(t *testing.T, f *fakeAWS, _ map[string]string) {
			aliases := okrAliasMap("prd")
			aliases[okrOutputAlias("prd", false)] = okrOtherKeyID
			f.responses["kms list-aliases"+okrRead("prd")] = okrAliasesJSON(t, aliases)
		}, errPrecondition},
		"統括の記録が欠ける": {okrSpec{}, func(t *testing.T, _ *fakeAWS, files map[string]string) {
			files[okrEvidenceFile] = okrEvidence(t, func(rows []map[string]any) []map[string]any { return rows[1:] })
		}, errPrecondition},
		"6つ目の env の P が別のアカウント": {okrSpec{}, func(_ *testing.T, f *fakeAWS, _ map[string]string) {
			f.responses["sts get-caller-identity"+okrWrite("prd")] = okrCallerJSON("dev", okrBreakGlassCaller("dev"))
		}, errPrecondition},
	} {
		t.Run(name+"なら、どの env にも書かずに止まる", func(t *testing.T) {
			t.Parallel()

			f := okrWorld(t, tc.spec)
			files := okrFiles(t)

			if tc.mutate != nil {
				tc.mutate(t, f, files)
			}

			store := newMemBackup()
			term, _ := tty("tabp\n")

			_, err := prepareOutputKeyRetire(okrRetireOptions(t, files, store, true), okrClient(f), term)
			require.ErrorIs(t, err, tc.want)
			assert.Empty(t, f.writes())
			assert.Empty(t, store.writes)
		})
	}

	t.Run("統括の記録の誤りは、aws を起動する前に止まる", func(t *testing.T) {
		t.Parallel()

		f := newFakeAWS(t, nil)
		files := okrFiles(t)
		files[okrEvidenceFile] = "[]"
		term, _ := tty("")

		_, err := prepareOutputKeyRetire(okrRetireOptions(t, files, newMemBackup(), true), okrClient(f), term)
		require.ErrorIs(t, err, errPrecondition)
		assert.Empty(t, f.calls)
	})
}

func Test_retireActionOf(t *testing.T) {
	t.Parallel()

	own := retiringKey{env: "dev", id: "k1"}
	svc := retiringKey{env: "dev", service: true, id: "k2"}

	for name, tc := range map[string]struct {
		tg   keyRetireTarget
		want string
	}{
		"済み":              {keyRetireTarget{key: own, state: keyStatePending}, ""},
		"alias だけが残る":     {keyRetireTarget{key: own, state: keyStatePending, alias: retireAliasState{aliased: true}}, "alias だけを消す"},
		"本リポジトリの Enabled": {keyRetireTarget{key: own, state: keyStateEnabled}, "削除を予約し、在れば alias を消す"},
		"払い出しの初回":         {keyRetireTarget{key: svc, state: keyStateEnabled, policy: policyFresh}, "今の Key Policy を " + retireBackupDir + " に控え、BreakGlassKeyRetire の文を足して put し、削除を予約し、在れば alias を消す"},
		"払い出しの控えの後":       {keyRetireTarget{key: svc, state: keyStateEnabled, policy: policyPut}, "控えに BreakGlassKeyRetire の文を足して put し、削除を予約し、在れば alias を消す"},
		"払い出しの put の後":    {keyRetireTarget{key: svc, state: keyStateEnabled, policy: policySkip}, "Key Policy に BreakGlassKeyRetire の文が在るので put を飛ばし、削除を予約し、在れば alias を消す"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, retireActionOf(&tc.tg))
		})
	}
}

func okrTarget(f *fakeAWS, env string, service bool) *keyRetireTarget {
	e := okrEnv(f, env)
	k := e.keys[0]

	if service {
		k = e.keys[1]
	}

	return &keyRetireTarget{env: e, key: k, state: keyStateEnabled}
}

func Test_putRetireStatement(t *testing.T) {
	t.Parallel()

	id := serviceRetiringKeyIDs["dev"]

	t.Run("控えが無ければ、今の文書を控えてから1文を足して put し、読み戻す", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		store := newMemBackup()
		o := okrRetireOptions(t, okrFiles(t), store, true)

		require.NoError(t, putRetireStatement(o, okrTarget(f, "dev", true)))
		assert.Equal(t, []string{okrPutPolicy(id, "dev", okrAdded(t, "dev"))}, f.writes())
		assert.Equal(t, okrServicePolicy("dev"), string(store.files[retireBackupName(retiringKey{env: "dev", service: true, id: id})]))
	})

	t.Run("put が通った後の打ち直しは、控えを書き換えず、put を打ち直さない", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		f.responses[okrGetPolicy(id, "dev")] = okrPolicyJSON(t, okrAdded(t, "dev"))
		store := newMemBackup()
		name := retireBackupName(retiringKey{env: "dev", service: true, id: id})
		store.files[name] = []byte(okrServicePolicy("dev"))

		require.NoError(t, putRetireStatement(okrRetireOptions(t, okrFiles(t), store, true), okrTarget(f, "dev", true)))
		assert.Empty(t, f.writes())
		assert.Empty(t, store.writes)
		assert.Equal(t, okrServicePolicy("dev"), string(store.files[name]))
	})

	t.Run("控えを書けなければ put しない", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		o := okrRetireOptions(t, okrFiles(t), newMemBackup(), true)
		o.writeBackup = func(string, []byte) error { return fs.ErrPermission }

		require.ErrorIs(t, putRetireStatement(o, okrTarget(f, "dev", true)), fs.ErrPermission)
		assert.Empty(t, f.writes())
	})

	t.Run("読み戻しに文が無ければ errPrecondition", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		f.after = nil

		require.ErrorIs(t, putRetireStatement(okrRetireOptions(t, okrFiles(t), newMemBackup(), true), okrTarget(f, "dev", true)), errPrecondition)
	})

	t.Run("書く直前の読み分けで止まれば、控えも put も書かない", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		f.responses[okrGetPolicy(id, "dev")] = okrPolicyJSON(t, okrAdded(t, "dev"))
		store := newMemBackup()

		require.ErrorIs(t, putRetireStatement(okrRetireOptions(t, okrFiles(t), store, true), okrTarget(f, "dev", true)), errPrecondition)
		assert.Empty(t, f.writes())
		assert.Empty(t, store.writes)
	})
}

func Test_retireOutputKey(t *testing.T) {
	t.Parallel()

	own := okrOwnIDs["dev"]
	svc := serviceRetiringKeyIDs["dev"]

	t.Run("本リポジトリの Enabled の鍵は、予約の後に alias を消す", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		var out bytes.Buffer

		require.NoError(t, retireOutputKey(okrRetireOptions(t, okrFiles(t), newMemBackup(), true), okrTarget(f, "dev", false), &out))
		assert.Equal(t, []string{okrSchedule(own, "dev"), okrDelAlias("dev", false)}, f.writes())
		assert.Contains(t, out.String(), "✅ env dev の鍵 "+own)
	})

	t.Run("alias が無く Enabled なら、済みと読まずに予約する", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{noAlias: map[string]bool{own: true}})

		require.NoError(t, retireOutputKey(okrRetireOptions(t, okrFiles(t), newMemBackup(), true), okrTarget(f, "dev", false), &bytes.Buffer{}))
		assert.Equal(t, []string{okrSchedule(own, "dev")}, f.writes())
	})

	t.Run("払い出しの鍵は、alias が無くても、控え・文・読み戻しの後に予約する", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{noAlias: map[string]bool{svc: true}})
		store := newMemBackup()

		require.NoError(t, retireOutputKey(okrRetireOptions(t, okrFiles(t), store, true), okrTarget(f, "dev", true), &bytes.Buffer{}))
		assert.Equal(t, []string{okrPutPolicy(svc, "dev", okrAdded(t, "dev")), okrSchedule(svc, "dev")}, f.writes())
		assert.Len(t, store.writes, 1)
	})

	t.Run("PendingDeletion で alias が残る鍵は、policy も予約も繰り返さず alias だけを消す", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{state: map[string]string{svc: keyStatePending}})
		store := newMemBackup()

		require.NoError(t, retireOutputKey(okrRetireOptions(t, okrFiles(t), store, true), okrTarget(f, "dev", true), &bytes.Buffer{}))
		assert.Equal(t, []string{okrDelAlias("dev", true)}, f.writes())
		assert.Empty(t, store.writes)
		assert.NotContains(t, f.joined(), okrGetPolicy(svc, "dev"))
	})

	t.Run("put の直後の読み戻しで止まったら予約せず、打ち直しは控えを保ち、put を繰り返さずに予約から進む", func(t *testing.T) {
		t.Parallel()

		store := newMemBackup()
		opts := okrRetireOptions(t, okrFiles(t), store, true)
		put := okrPutPolicy(svc, "dev", okrAdded(t, "dev"))

		first := okrWorld(t, okrSpec{})
		first.onWrite(put, map[string]awsResult{okrGetPolicy(svc, "dev"): fail(t, "An error occurred (AccessDenied) when calling the GetKeyPolicy operation")})

		require.Error(t, retireOutputKey(opts, okrTarget(first, "dev", true), &bytes.Buffer{}))
		assert.Equal(t, []string{put}, first.writes())
		require.Len(t, store.writes, 1)
		saved := store.files[store.writes[0]]
		assert.JSONEq(t, okrServicePolicy("dev"), string(saved))

		again := okrWorld(t, okrSpec{})
		again.responses[okrGetPolicy(svc, "dev")] = okrPolicyJSON(t, okrAdded(t, "dev"))

		require.NoError(t, retireOutputKey(opts, okrTarget(again, "dev", true), &bytes.Buffer{}))
		assert.Equal(t, []string{okrSchedule(svc, "dev"), okrDelAlias("dev", true)}, again.writes())
		assert.Len(t, store.writes, 1)
		assert.Equal(t, saved, store.files[store.writes[0]])
	})

	t.Run("確認の前に PendingDeletion と読んだ鍵が Enabled に戻っていれば、予約も policy の書き換えもしない", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		tg := okrTarget(f, "dev", true)
		tg.state = keyStatePending

		require.ErrorIs(t, retireOutputKey(okrRetireOptions(t, okrFiles(t), newMemBackup(), true), tg, &bytes.Buffer{}), errPrecondition)
		assert.Empty(t, f.writes())
	})

	t.Run("alias を消す直前の読み直しで参照先が変わっていれば、消さない", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		aliases := okrAliasMap("dev")
		aliases[okrOutputAlias("dev", false)] = okrOtherKeyID
		f.onWrite(okrSchedule(own, "dev"), map[string]awsResult{
			"kms describe-key --key-id " + own + okrWrite("dev"): okrKeyJSON(own, keyStatePending),
			"kms list-aliases" + okrRead("dev"):                  okrAliasesJSON(t, aliases),
		})

		require.ErrorIs(t, retireOutputKey(okrRetireOptions(t, okrFiles(t), newMemBackup(), true), okrTarget(f, "dev", false), &bytes.Buffer{}), errPrecondition)
		assert.Equal(t, []string{okrSchedule(own, "dev")}, f.writes())
	})

	t.Run("書く直前の状態が Disabled なら書かない", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{state: map[string]string{own: "Disabled"}})

		require.ErrorIs(t, retireOutputKey(okrRetireOptions(t, okrFiles(t), newMemBackup(), true), okrTarget(f, "dev", false), &bytes.Buffer{}), errPrecondition)
		assert.Empty(t, f.writes())
	})
}

func Test_verifyOutputKeysRetired(t *testing.T) {
	t.Parallel()

	targets := func(f *fakeAWS) []*keyRetireTarget {
		e := okrEnv(f, "dev")

		return []*keyRetireTarget{{env: e, key: e.keys[0]}, {env: e, key: e.keys[1]}}
	}
	pending := map[string]string{okrOwnIDs["dev"]: keyStatePending, serviceRetiringKeyIDs["dev"]: keyStatePending}

	t.Run("どれも PendingDeletion で削除の予定日が在り、alias が無ければ通す。alias は env ごとに1回読む", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{state: pending, noAlias: map[string]bool{okrOwnIDs["dev"]: true, serviceRetiringKeyIDs["dev"]: true}})

		require.NoError(t, verifyOutputKeysRetired(testOptions(), targets(f), &bytes.Buffer{}))
		assert.Equal(t, 1, strings.Count(strings.Join(f.joined(), "\n"), "kms list-aliases"))
	})

	t.Run("alias が残れば errNG", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{state: pending, noAlias: map[string]bool{okrOwnIDs["dev"]: true}})
		require.ErrorIs(t, verifyOutputKeysRetired(testOptions(), targets(f), &bytes.Buffer{}), errNG)
	})

	t.Run("Enabled が残れば errNG", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{state: map[string]string{okrOwnIDs["dev"]: keyStatePending}, noAlias: map[string]bool{okrOwnIDs["dev"]: true, serviceRetiringKeyIDs["dev"]: true}})
		require.ErrorIs(t, verifyOutputKeysRetired(testOptions(), targets(f), &bytes.Buffer{}), errNG)
	})

	t.Run("削除の予定日が無ければ errNG", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{state: pending, noAlias: map[string]bool{okrOwnIDs["dev"]: true, serviceRetiringKeyIDs["dev"]: true}})
		f.responses["kms describe-key --key-id "+okrOwnIDs["dev"]+okrWrite("dev")] = ok(`{"KeyMetadata":{"KeyId":"` + okrOwnIDs["dev"] + `","KeyState":"PendingDeletion","KeyManager":"CUSTOMER"}}`)
		require.ErrorIs(t, verifyOutputKeysRetired(testOptions(), targets(f), &bytes.Buffer{}), errNG)
	})

	t.Run("NotFound の鍵は errPrecondition", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{state: pending})
		f.responses["kms describe-key --key-id "+okrOwnIDs["dev"]+okrWrite("dev")] = fail(t, retireNotFoundKM)
		require.ErrorIs(t, verifyOutputKeysRetired(testOptions(), targets(f), &bytes.Buffer{}), errPrecondition)
	})
}

// okrAllWrites は、9本を Enabled の alias の在る状態から退役する書き込みの並び。
func okrAllWrites(t *testing.T, skip ...string) []string {
	t.Helper()

	var out []string

	for _, env := range outputKeyRetireEnvs {
		if slices.Contains(skip, env) {
			continue
		}

		for _, k := range okrKeysOf(env) {
			if k.service {
				out = append(out, okrPutPolicy(k.id, env, okrAdded(t, env)))
			}

			out = append(out, okrSchedule(k.id, env), okrDelAlias(env, k.service))
		}
	}

	return out
}

func Test_retireOutputKeys(t *testing.T) {
	t.Parallel()

	t.Run("-apply が無ければ、確認を求めず、何も書かずに 0 で終わる", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		store := newMemBackup()
		term, out := tty("")

		require.NoError(t, retireOutputKeys(okrRetireOptions(t, okrFiles(t), store, false), okrClient(f), term))
		assert.Empty(t, f.writes())
		assert.Empty(t, store.writes)
		assert.NotContains(t, out.String(), "project の名前")
		assert.Contains(t, out.String(), "# 退役の対象（9 本）")
		assert.Contains(t, out.String(), "書きません。書くには -apply")
	})

	t.Run("-apply なら、確認の後に9本を書き、読み戻して 0 で終わる", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		store := newMemBackup()
		term, out := tty("tabp\n")

		require.NoError(t, retireOutputKeys(okrRetireOptions(t, okrFiles(t), store, true), okrClient(f), term))
		assert.Equal(t, okrAllWrites(t), f.writes())
		assert.Len(t, store.writes, 3)
		assert.Contains(t, out.String(), "# 旧の出力の鍵の読み戻し")
		assert.Equal(t, 1, strings.Count(out.String(), "project の名前"))
	})

	t.Run("最後の env の控えが今の Key Policy と合わなければ、段A で止まり、確認を求めず、控えも AWS も書かない", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		store := newMemBackup()
		store.files[retireBackupName(okrKeysOf("prd")[1])] = []byte(strings.Replace(okrServicePolicy("prd"), "kms:Describe*", "kms:*", 1))
		term, out := tty("tabp\n")

		require.ErrorIs(t, retireOutputKeys(okrRetireOptions(t, okrFiles(t), store, true), okrClient(f), term), errPrecondition)
		assert.Empty(t, f.writes())
		assert.Empty(t, store.writes)
		assert.NotContains(t, out.String(), "project の名前")
	})

	t.Run("確認が拒まれたら、控えも AWS も書かない", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		store := newMemBackup()
		term, _ := tty("nope\n")

		require.ErrorIs(t, retireOutputKeys(okrRetireOptions(t, okrFiles(t), store, true), okrClient(f), term), errNotConfirmed)
		assert.Empty(t, f.writes())
		assert.Empty(t, store.writes)
	})

	t.Run("端末でなければ、控えも AWS も書かない", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		store := newMemBackup()
		term := newTerminal(strings.NewReader("tabp\n"), &bytes.Buffer{}, false)

		require.ErrorIs(t, retireOutputKeys(okrRetireOptions(t, okrFiles(t), store, true), okrClient(f), term), errNotTerminal)
		assert.Empty(t, f.writes())
		assert.Empty(t, store.writes)
	})

	t.Run("打ち直しは、済んだ鍵で止まらず残りを進める", func(t *testing.T) {
		t.Parallel()

		done := []string{okrOwnIDs["admin"], okrOwnIDs["security"]}
		spec := okrSpec{state: map[string]string{}, noAlias: map[string]bool{}}

		for _, id := range done {
			spec.state[id] = keyStatePending
			spec.noAlias[id] = true
		}

		f := okrWorld(t, spec)
		term, _ := tty("tabp\n")

		require.NoError(t, retireOutputKeys(okrRetireOptions(t, okrFiles(t), newMemBackup(), true), okrClient(f), term))
		assert.Equal(t, okrAllWrites(t, "admin", "security"), f.writes())
	})

	t.Run("9本とも済んでいれば、確認を求めず何も書かない", func(t *testing.T) {
		t.Parallel()

		spec := okrSpec{state: map[string]string{}, noAlias: map[string]bool{}}

		for _, env := range outputKeyRetireEnvs {
			for _, k := range okrKeysOf(env) {
				spec.state[k.id] = keyStatePending
				spec.noAlias[k.id] = true
			}
		}

		f := okrWorld(t, spec)
		term, out := tty("")

		require.NoError(t, retireOutputKeys(okrRetireOptions(t, okrFiles(t), newMemBackup(), true), okrClient(f), term))
		assert.Empty(t, f.writes())
		assert.Contains(t, out.String(), "9本とも削除の予約が済み")
	})

	t.Run("9本とも済んでいても、削除の予定日を読み戻せない鍵が在れば 0 で終わらない", func(t *testing.T) {
		t.Parallel()

		spec := okrSpec{state: map[string]string{}, noAlias: map[string]bool{}}

		for _, env := range outputKeyRetireEnvs {
			for _, k := range okrKeysOf(env) {
				spec.state[k.id] = keyStatePending
				spec.noAlias[k.id] = true
			}
		}

		f := okrWorld(t, spec)
		id := okrOwnIDs["stg"]
		f.responses["kms describe-key --key-id "+id+okrWrite("stg")] = ok(`{"KeyMetadata":{"KeyId":"` + id + `","Arn":"arn:aws:kms:` + testRegion + `:x:key/` + id + `","KeyState":"PendingDeletion","KeyManager":"CUSTOMER"}}`)
		term, _ := tty("")

		require.Error(t, retireOutputKeys(okrRetireOptions(t, okrFiles(t), newMemBackup(), true), okrClient(f), term))
		assert.Empty(t, f.writes())
	})

	t.Run("段A が欠ければ、事前表示も非ゼロ", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{state: map[string]string{okrOwnIDs["prd"]: "Disabled"}})
		term, _ := tty("")

		require.ErrorIs(t, retireOutputKeys(okrRetireOptions(t, okrFiles(t), newMemBackup(), false), okrClient(f), term), errPrecondition)
	})

	t.Run("途中の書き込みの失敗で止まり、後の鍵に書かない", func(t *testing.T) {
		t.Parallel()

		f := okrWorld(t, okrSpec{})
		f.responses[okrSchedule(okrOwnIDs["log-archive"], "log-archive")] = fail(t, "An error occurred (AccessDeniedException)")
		term, _ := tty("tabp\n")

		require.ErrorIs(t, retireOutputKeys(okrRetireOptions(t, okrFiles(t), newMemBackup(), true), okrClient(f), term), errAWSFailed)

		want := okrAllWrites(t)[:5]
		assert.Equal(t, want, f.writes())
	})
}

func Test_noDuplicateKeys(t *testing.T) {
	t.Parallel()

	for name, doc := range map[string]string{
		"欄の重ならない入れ子の object と配列": `[{"a":1,"b":{"a":2}},{"a":[{"a":3}]}]`,
		"空の配列": `[]`,
	} {
		t.Run(name+"なら通す", func(t *testing.T) {
			t.Parallel()

			require.NoError(t, noDuplicateKeys([]byte(doc)))
		})
	}

	for name, doc := range map[string]string{
		"行の同じ欄":    `[{"a":"failure","a":"success"}]`,
		"入れ子の同じ欄":  `[{"x":{"b":1,"b":2}}]`,
		"JSON でない": `[{"a":`,
	} {
		t.Run(name+"なら止める", func(t *testing.T) {
			t.Parallel()

			require.Error(t, noDuplicateKeys([]byte(doc)))
		})
	}
}

func Test_policyStatements(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		doc  string
		want []iamStatementSid
	}{
		"配列の文":            {`{"Statement":[{"Sid":"A"},{"Effect":"Allow"}]}`, []iamStatementSid{{Sid: "A"}, {}}},
		"1つの object の文":   {`{"Statement":{"Sid":"A"}}`, []iamStatementSid{{Sid: "A"}}},
		"escape で書いた Sid": {`{"Statement":[{"Sid":"\u0041"}]}`, []iamStatementSid{{Sid: "A"}}},
	} {
		t.Run(name+"を Sid の並びとして読む", func(t *testing.T) {
			t.Parallel()

			got, err := policyStatements(json.RawMessage(tc.doc))
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	for name, doc := range map[string]string{
		"Statement が無い":   `{}`,
		"文が null":         `{"Statement":[null]}`,
		"Statement が文字列":  `{"Statement":"x"}`,
		"Statement が空の配列": `{"Statement":[]}`,
		"Sid が文字列でない":     `{"Statement":[{"Sid":1}]}`,
		"本文が JSON でない":    `x`,
	} {
		t.Run(name+"なら errAWSResponse", func(t *testing.T) {
			t.Parallel()

			_, err := policyStatements(json.RawMessage(doc))
			require.ErrorIs(t, err, errAWSResponse)
		})
	}
}

func Test_objectVersionPage_entries(t *testing.T) {
	t.Parallel()

	page := func(t *testing.T, raw string) objectVersionPage {
		t.Helper()

		var p objectVersionPage
		require.NoError(t, json.Unmarshal([]byte(raw), &p))

		return p
	}

	t.Run("版と削除の印の数を返す", func(t *testing.T) {
		t.Parallel()

		versions, markers, err := page(t, `{"Versions":[{"Key":"k","VersionId":"v","LastModified":"t","IsLatest":true}],"DeleteMarkers":[{"Key":"k","VersionId":"m"}]}`).entries()
		require.NoError(t, err)
		assert.Equal(t, []objectVersion{{key: "k", versionID: "v", lastModified: "t", latest: true}}, versions)
		assert.Equal(t, 1, markers)
	})

	for name, raw := range map[string]string{
		"版の LastModified が欠ければ": `{"Versions":[{"Key":"k","VersionId":"v"}]}`,
		"削除の印の VersionId が欠ければ": `{"DeleteMarkers":[{"Key":"k"}]}`,
	} {
		t.Run(name+"、errAWSResponse を返す", func(t *testing.T) {
			t.Parallel()

			_, _, err := page(t, raw).entries()
			require.ErrorIs(t, err, errAWSResponse)
		})
	}
}
