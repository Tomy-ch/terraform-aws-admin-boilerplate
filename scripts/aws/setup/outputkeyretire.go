package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"scripts/lib/tfoutput"
	"scripts/lib/tfregion"
	"scripts/lib/xerrors"
)

// tfoutputSuffix は、output の暗号化の key の名前の接尾辞。
const tfoutputSuffix = "-tfoutput"

// 旧の出力の鍵（本リポジトリの -tfoutput の6本と、払い出しの -svc-<env>-tfoutput の3本）の、版の照合と退役の入口。

const (
	// retiringKeyLocal は、identity root の locals の、本リポジトリの旧の出力の鍵の ID の名前。
	retiringKeyLocal     = "retiring_output_key_id"
	retireStatementSid   = "BreakGlassKeyRetire"
	recoveryStatementSid = "BreakGlassKeyRecovery"
	manageOutputKeySid   = "ManageOutputKey"
	// keyPendingWindowDays は、鍵の削除の待ちの日数。modules/kms と払い出しの鍵の deletion_window_in_days と同じ。
	keyPendingWindowDays = "30"
	// retireBackupDir は、払い出しの鍵の、文を足す前の Key Policy の控えを置く、リポジトリの tmp/ の下の directory。
	retireBackupDir   = "tmp/owner/b3-retire"
	keyStateEnabled   = "Enabled"
	keyStatePending   = "PendingDeletion"
	identityRootDir   = "identity"
	rootProvidersFile = "providers.tf"
	// maxVersionPages は、1つの Bucket の版の一覧を読む頁の数の上限。超えれば頁が終わらないとして止める。
	maxVersionPages = 1000
	// ownForgets・serviceForgets は、PR-1 の plan の照合で、root が forget する address の数（払い出しを持つ env は5）。
	ownForgets     = 3
	serviceForgets = 5
)

var (
	// outputKeyRetireEnvs は、旧の出力の鍵を持つ env。2つの入口とも、-profiles（と -read-profiles）の env がこの集合と
	// ちょうど一致することを求める。
	outputKeyRetireEnvs = []string{"admin", "security", "log-archive", "dev", "stg", "prd"}
	// serviceRetiringKeyIDs は、払い出しの旧の出力の鍵の ID。Terraform はこの鍵を使わないので、入口が持つ。
	serviceRetiringKeyIDs = map[string]string{
		"dev": "a3dd64aa-6497-49e2-a464-69a149afc2ee",
		"stg": "6f145bff-5e02-4fb5-b0d6-967f7cdbe7f8",
		"prd": "32b7c8d5-c677-4e55-a070-5359429ae2d1",
	}
	retireKeyIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	gitRevision        = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// retiringKey は、退役する鍵の1本。service は払い出しの鍵か。
type retiringKey struct {
	env     string
	service bool
	id      string
}

// retireNamePrefix は、鍵の alias と Bucket の名前の頭。本リポジトリは <project>-<env>、払い出しは <project>-svc-<env>。
func retireNamePrefix(project, env string, service bool) string {
	if service {
		return project + "-svc-" + env
	}

	return project + "-" + env
}

// parseOutputKeyProfiles は、flagName の「<env>=<profile>」の並びを読み、env の集合が outputKeyRetireEnvs とちょうど一致する
// ことを求める。欠けも余りも、どのアカウントにも打つ前に errUsage。
func parseOutputKeyProfiles(s, flagName string) (map[string]string, error) {
	pairs, err := parseRetirePairs(s)
	if err != nil {
		return nil, xerrors.Wrap(err, flagName)
	}

	out := make(map[string]string, len(pairs))

	for _, p := range pairs {
		if !slices.Contains(outputKeyRetireEnvs, p.env) {
			return nil, xerrors.Wrapf(errUsage, "%s の env %s は旧の出力の鍵を持つ env ではありません。どのアカウントにも打ちません", flagName, p.env)
		}

		out[p.env] = p.profile
	}

	if len(out) != len(outputKeyRetireEnvs) {
		return nil, xerrors.Wrapf(errUsage, "%s には %s の %d つの env をちょうど渡します。どのアカウントにも打ちません", flagName, strings.Join(outputKeyRetireEnvs, "・"), len(outputKeyRetireEnvs))
	}

	return out, nil
}

// identityProviderRegion は、env の identity root の providers.tf の provider のリージョン。読めないか、1つに決まらなければ
// errDeclShape。
func identityProviderRegion(o options, env string) (string, error) {
	name := path.Join(o.usecase, envRootsFromSectool, env, identityRootDir, rootProvidersFile)

	src, err := o.readFile(name)
	if err != nil {
		return "", xerrors.Join(errDeclShape, err)
	}

	region, err := tfregion.Providers(string(src))
	if err != nil {
		return "", xerrors.Join(errDeclShape, xerrors.Wrap(err, name))
	}

	return region, nil
}

// readRetiringKeys は、退役する9本を env の順に返す。本リポジトリの6本は identity root の locals の字面から、払い出しの3本は
// serviceRetiringKeyIDs から読む。鍵 ID の形に当たらないか、9本に重なりがあれば errDeclShape。
func readRetiringKeys(o options) ([]retiringKey, error) {
	var keys []retiringKey

	for _, env := range outputKeyRetireEnvs {
		body, err := parseFile(o.readFile, path.Join(o.usecase, envRootsFromSectool, env, identityRootDir, rootMainFile))
		if err != nil {
			return nil, err
		}

		attr, err := singleLocal(body, retiringKeyLocal)
		if err != nil {
			return nil, xerrors.Wrapf(err, "env %s の identity root", env)
		}

		id, err := literalString(attr)
		if err != nil {
			return nil, xerrors.Wrapf(err, "env %s の identity root", env)
		}

		keys = append(keys, retiringKey{env: env, id: id})

		if sid, ok := serviceRetiringKeyIDs[env]; ok {
			keys = append(keys, retiringKey{env: env, service: true, id: sid})
		}
	}

	seen := map[string]bool{}

	for _, k := range keys {
		if !retireKeyIDPattern.MatchString(k.id) {
			return nil, xerrors.Wrapf(errDeclShape, "env %s の退役の鍵 ID %q が鍵 ID の形ではありません", k.env, k.id)
		}

		if seen[k.id] {
			return nil, xerrors.Wrapf(errDeclShape, "退役の鍵 ID %s が2回あります", k.id)
		}

		seen[k.id] = true
	}

	return keys, nil
}

// retireEnv は、1つの env の、R（読み取りの permission set の role）と P（break-glass の role）の client と、資格情報の
// アカウントと、その env の退役の鍵。版の照合の入口は P を持たない。
type retireEnv struct {
	env    string
	region string
	read   *client
	write  *client
	caller auditCaller
	keys   []retiringKey
}

// newRetireEnvs は、AWS を起動する前に、profile の並びと region と鍵 ID をすべて読み、env ごとの client を組む。R の client は
// 入口の namedReads だけを、P の client は入口の writes だけを持つ。writing なら -profiles は P で -read-profiles が R、そうで
// なければ -profiles が R。
func newRetireEnvs(o options, c *client, writing bool) ([]*retireEnv, error) {
	readFlag, readList := "-profiles", o.profiles

	var writes map[string]string

	if writing {
		readFlag, readList = "-read-profiles", o.readProfiles

		w, err := parseOutputKeyProfiles(o.profiles, "-profiles")
		if err != nil {
			return nil, err
		}

		writes = w
	}

	reads, err := parseOutputKeyProfiles(readList, readFlag)
	if err != nil {
		return nil, err
	}

	keys, err := readRetiringKeys(o)
	if err != nil {
		return nil, err
	}

	envs := make([]*retireEnv, 0, len(outputKeyRetireEnvs))

	for _, env := range outputKeyRetireEnvs {
		region, err := identityProviderRegion(o, env)
		if err != nil {
			return nil, err
		}

		e := &retireEnv{env: env, region: region, read: &client{aws: c.aws, region: region, namedReads: c.namedReads, profile: reads[env]}}
		if writing {
			e.write = &client{aws: c.aws, region: region, writes: c.writes, profile: writes[env]}
		}

		for _, k := range keys {
			if k.env == env {
				e.keys = append(e.keys, k)
			}
		}

		envs = append(envs, e)
	}

	return envs, nil
}

// readOnlySetName は、organization-baseline の permission set の一覧の read_only の名前。-usecase（usecases/state-backend）の
// 隣の organization-baseline から読む。
func readOnlySetName(o options) (string, error) {
	ob := o
	ob.usecase = path.Join(o.usecase, "..", "organization-baseline")

	names, err := permissionSetNames(ob)
	if err != nil {
		return "", err
	}

	name, ok := names[readOnlySet]
	if !ok {
		return "", xerrors.Wrap(errDeclShape, "permission set の一覧に "+readOnlySet+" がありません")
	}

	return name, nil
}

// requireRetireCallers は、R がその env のアカウントの read_only の permission set の role のセッションで、P（在れば）が同じ
// アカウントの break-glass の role のセッションであることを確かめ、資格情報のアカウントを e に覚える。
func requireRetireCallers(o options, e *retireEnv, readOnly string, w io.Writer) error {
	eo := o
	eo.env = e.env

	r, err := readSSOCaller(e.read)
	if err != nil {
		return xerrors.Wrapf(err, "env %s の読み取りの profile %s", e.env, e.read.profile)
	}

	if r.set != readOnly {
		return xerrors.Wrapf(errPrecondition, "env %s の読み取りの profile %s が、permission set %s の role のセッションではありません", e.env, e.read.profile, readOnly)
	}

	caller := auditCaller{account: r.account, partition: r.partition}
	if err := requireEnvAccount(eo, e.read, caller); err != nil {
		return err
	}

	writer := "無し"

	if e.write != nil {
		p, err := readCaller(e.write)
		if err != nil {
			return quietAWS("sts get-caller-identity", err)
		}

		if p != caller {
			return xerrors.Wrapf(errPrecondition, "env %s の書き込みの profile %s が、読み取りの profile と同じアカウントのものではありません", e.env, e.write.profile)
		}

		if err := requireBreakGlass(eo, e.write, p); err != nil {
			return err
		}

		if err := requireEnvAccount(eo, e.write, p); err != nil {
			return err
		}

		writer = e.write.profile
	}

	e.caller = caller
	fmt.Fprintf(w, "# env %s: region %s、読み取り %s、書き込み %s、アカウント ID の末尾 %s\n", e.env, e.region, e.read.profile, writer, caller.account[len(caller.account)-4:])

	return nil
}

// readAliasTargets は、資格情報のアカウントの client の region の alias の名前から参照先の鍵 ID へ。参照先を持たない alias は
// 載せない。一覧が無いか、続きが残るか、名前が欠けるか重なれば errAWSResponse。
func readAliasTargets(c *client) (map[string]string, error) {
	var resp struct {
		Aliases *[]struct {
			AliasName   string `json:"AliasName"`
			TargetKeyID string `json:"TargetKeyId"`
		} `json:"Aliases"`
		Truncated  bool   `json:"Truncated"`
		NextMarker string `json:"NextMarker"`
	}

	if err := c.read(&resp, "kms", "list-aliases"); err != nil {
		return nil, quietAWS("kms list-aliases", err)
	}

	if resp.Aliases == nil {
		return nil, xerrors.Wrap(errAWSResponse, "kms list-aliases: alias の一覧がありません")
	}

	// aws は頁をたどって1つの応答にまとめる。続きの印が残る応答は、一覧の全部ではない。
	if resp.Truncated || resp.NextMarker != "" {
		return nil, xerrors.Wrap(errAWSResponse, "kms list-aliases: 一覧の続きが残っています")
	}

	seen := map[string]bool{}
	out := map[string]string{}

	for _, a := range *resp.Aliases {
		if a.AliasName == "" || seen[a.AliasName] {
			return nil, xerrors.Wrap(errAWSResponse, "kms list-aliases: alias の名前が欠けるか重なっています")
		}

		seen[a.AliasName] = true
		// 参照先の欠けた alias も名前で残す。退役の alias の欠けた参照先を「alias が無い」と読まない。
		out[a.AliasName] = a.TargetKeyID
	}

	return out, nil
}

// retireAliasState は、退役の鍵の1本に対応する state の鍵の ID と、退役の鍵の alias が在るか。
type retireAliasState struct {
	stateID string
	aliased bool
}

// resolveRetireAliases は、1つの env の退役の鍵ごとに、対応する state の鍵（-tfstate、払い出しは -svc-<env>-tfstate）の ID を
// alias から引く。state の鍵の alias が無い、退役の鍵の alias が表の ID と別の鍵を指す、退役の ID がこの env の state の鍵の
// ID と同じ、のどれかなら errPrecondition。alias が無いことは、済みとも欠けとも読まない。
func resolveRetireAliases(project string, keys []retiringKey, aliases map[string]string) ([]retireAliasState, error) {
	out := make([]retireAliasState, len(keys))

	for i, k := range keys {
		prefix := retireNamePrefix(project, k.env, k.service)

		stateID, ok := aliases[kmsAliasPrefix+prefix+"-tfstate"]
		if !ok || stateID == "" {
			return nil, xerrors.Wrapf(errPrecondition, "alias/%s-tfstate が無いか参照先が欠けています。退役の ID が現役の鍵と重ならないことを確かめられません", prefix)
		}

		target, aliased := aliases[kmsAliasPrefix+prefix+tfoutputSuffix]
		if aliased && target != k.id {
			return nil, xerrors.Wrapf(errPrecondition, "alias/%s-tfoutput が、退役の鍵 %s ではない鍵を指しています。どちらも書きません", prefix, k.id)
		}

		out[i] = retireAliasState{stateID: stateID, aliased: aliased}
	}

	for _, k := range keys {
		for _, s := range out {
			if k.id == s.stateID {
				return nil, xerrors.Wrapf(errPrecondition, "退役の鍵 %s が、env %s の現役の state の鍵と同じです。書きません", k.id, k.env)
			}
		}
	}

	return out, nil
}

// objectVersion は、Bucket の版の1つ（削除の印を除く）。
type objectVersion struct {
	key          string
	versionID    string
	lastModified string
	latest       bool
}

// objectVersionPage は、list-object-versions の1頁。
type objectVersionPage struct {
	IsTruncated *bool  `json:"IsTruncated"`
	NextKey     string `json:"NextKeyMarker"`
	NextVersion string `json:"NextVersionIdMarker"`
	Versions    []struct {
		Key          string `json:"Key"`
		VersionID    string `json:"VersionId"`
		LastModified string `json:"LastModified"`
		IsLatest     bool   `json:"IsLatest"`
	} `json:"Versions"`
	DeleteMarkers []struct {
		Key       string `json:"Key"`
		VersionID string `json:"VersionId"`
	} `json:"DeleteMarkers"`
}

// entries は、頁の版と、削除の印の数を返す。版の Key・VersionId・LastModified か、削除の印の Key・VersionId が欠ければ
// errAWSResponse。
func (p objectVersionPage) entries() ([]objectVersion, int, error) {
	out := make([]objectVersion, 0, len(p.Versions))

	for _, v := range p.Versions {
		if v.Key == "" || v.VersionID == "" || v.LastModified == "" {
			return nil, 0, xerrors.Wrap(errAWSResponse, "s3api list-object-versions: 版の Key・VersionId・LastModified を読めません")
		}

		out = append(out, objectVersion{key: v.Key, versionID: v.VersionID, lastModified: v.LastModified, latest: v.IsLatest})
	}

	for _, m := range p.DeleteMarkers {
		if m.Key == "" || m.VersionID == "" {
			return nil, 0, xerrors.Wrap(errAWSResponse, "s3api list-object-versions: 削除の印の Key・VersionId を読めません")
		}
	}

	return out, len(p.DeleteMarkers), nil
}

// listBucketVersions は、Bucket の全版を、続きの印を辿って頁の終わりまで読み、版と削除の印の数を返す。続きの印が欠けるか、
// 既に読んだ印に戻るか、頁が maxVersionPages を超えれば、全部を読めたと言えないので errAWSResponse。
func listBucketVersions(c *client, bucket string) ([]objectVersion, int, error) {
	var (
		out     []objectVersion
		markers int
		marker  [2]string
	)

	seen := map[[2]string]bool{}

	for range maxVersionPages {
		var page objectVersionPage

		args := []string{"s3api", "list-object-versions", flagBucket, bucket, flagNoPaginate}
		if marker[0] != "" {
			args = append(args, "--key-marker", marker[0], "--version-id-marker", marker[1])
		}

		if err := c.read(&page, args...); err != nil {
			return nil, 0, quietAWS("s3api list-object-versions", err)
		}

		if page.IsTruncated == nil {
			return nil, 0, xerrors.Wrap(errAWSResponse, "s3api list-object-versions: IsTruncated を読めません")
		}

		versions, n, err := page.entries()
		if err != nil {
			return nil, 0, err
		}

		out = append(out, versions...)
		markers += n

		if !*page.IsTruncated {
			return out, markers, nil
		}

		next := [2]string{page.NextKey, page.NextVersion}
		if next[0] == "" || next[1] == "" || seen[next] {
			return nil, 0, xerrors.Wrap(errAWSResponse, "s3api list-object-versions: 続きの印を読めないか、既に読んだ印に戻ります")
		}

		seen[next] = true
		marker = next
	}

	return nil, 0, xerrors.Wrapf(errAWSResponse, "s3api list-object-versions: %d 頁を読んでも一覧が終わりません", maxVersionPages)
}

// keyIDOf は、鍵の ARN（…:key/<ID>）の鍵 ID。ARN でなければ s のまま。
func keyIDOf(s string) string {
	if i := strings.LastIndex(s, ":key/"); i >= 0 {
		return s[i+len(":key/"):]
	}

	return s
}

// headVersionKey は、版を指定した head-object で、その版を暗号化した鍵の ID を読む。SSEKMSKeyId が欠ければ、どの鍵の版とも
// 数えられないので errAWSResponse。
func headVersionKey(c *client, bucket string, v objectVersion) (string, error) {
	var head struct {
		SSEKMSKeyID string `json:"SSEKMSKeyId"`
	}

	if err := c.read(&head, "s3api", "head-object", flagBucket, bucket, "--key", v.key, flagVersionID, v.versionID); err != nil {
		return "", quietAWS("s3api head-object", err)
	}

	if head.SSEKMSKeyID == "" {
		return "", xerrors.Wrap(errAWSResponse, "s3api head-object: 版の SSEKMSKeyId がありません")
	}

	return keyIDOf(head.SSEKMSKeyID), nil
}

// bucketTally は、1つの Bucket の既定の鍵と、版を鍵ごとに数えたもの。retiringLatest は旧の鍵の版の最も新しい LastModified。
type bucketTally struct {
	bucket             string
	defaultKey         string
	versions           int
	markers            int
	retiringCurrent    int
	retiringNoncurrent int
	state              int
	third              int
	retiringLatest     string
}

// tallyBucket は、Bucket の既定の暗号化の鍵を読み、全版を読み、版ごとに head-object で鍵を読んで、state の鍵・旧の鍵・どちら
// でもない鍵に分けて数える。削除の印は数だけ数え、head-object を打たない。読み取りの異常は、そこまでの集計を返さずに止める。
func tallyBucket(c *client, bucket, stateID, retiringID string) (bucketTally, error) {
	var enc struct {
		Config *struct {
			Rules []struct {
				Default *struct {
					Algorithm string `json:"SSEAlgorithm"`
					KeyID     string `json:"KMSMasterKeyID"`
				} `json:"ApplyServerSideEncryptionByDefault"`
			} `json:"Rules"`
		} `json:"ServerSideEncryptionConfiguration"`
	}

	if err := c.read(&enc, "s3api", "get-bucket-encryption", flagBucket, bucket); err != nil {
		return bucketTally{}, quietAWS("s3api get-bucket-encryption", err)
	}

	if enc.Config == nil || len(enc.Config.Rules) != 1 || enc.Config.Rules[0].Default == nil {
		return bucketTally{}, xerrors.Wrap(errAWSResponse, "s3api get-bucket-encryption: 既定の暗号化の規則がちょうど1つではありません")
	}

	t := bucketTally{bucket: bucket}
	if d := enc.Config.Rules[0].Default; d.Algorithm == "aws:kms" {
		t.defaultKey = keyIDOf(d.KeyID)
	}

	versions, markers, err := listBucketVersions(c, bucket)
	if err != nil {
		return bucketTally{}, err
	}

	t.versions, t.markers = len(versions), markers

	for _, v := range versions {
		id, err := headVersionKey(c, bucket, v)
		if err != nil {
			return bucketTally{}, err
		}

		switch id {
		case retiringID:
			if v.latest {
				t.retiringCurrent++
			} else {
				t.retiringNoncurrent++
			}

			t.retiringLatest = max(t.retiringLatest, v.lastModified)
		case stateID:
			t.state++
		default:
			t.third++
		}
	}

	return t, nil
}

// judgeOutputBucket は、Bucket の集計を出し、判定を r に書く。本リポジトリの Bucket は、既定の鍵が state の鍵で、旧の鍵と
// 第三の鍵の版が無いこと（state の鍵の版は在ってよい）。払い出しの Bucket は、既定の鍵が、switched なら払い出しの state の鍵、
// そうでなければ払い出しの旧の出力の鍵で、版も削除の印も無いこと。
func judgeOutputBucket(r *report, t bucketTally, k retiringKey, a retireAliasState, switched bool) {
	kind := "どちらでもない鍵"

	switch t.defaultKey {
	case a.stateID:
		kind = "state の鍵"
	case k.id:
		kind = "旧の鍵"
	}

	latest := t.retiringLatest
	if latest == "" {
		latest = "無し"
	}

	fmt.Fprintf(r.w, "  %s: 既定の鍵 %s、版 %d（削除の印 %d）、旧の鍵の版 現行 %d・非現行 %d（最も新しい %s）、state の鍵の版 %d、どちらでもない鍵の版 %d\n",
		t.bucket, kind, t.versions, t.markers, t.retiringCurrent, t.retiringNoncurrent, latest, t.state, t.third)

	if !k.service {
		r.check(t.defaultKey == a.stateID, t.bucket+" の既定の鍵が state の鍵")
		r.check(t.retiringCurrent+t.retiringNoncurrent == 0, t.bucket+" に旧の鍵の版が無い")
		r.check(t.third == 0, t.bucket+" に第三の鍵の版が無い")

		return
	}

	if switched {
		r.check(t.defaultKey == a.stateID, t.bucket+" の既定の鍵が払い出しの state の鍵")
	} else {
		r.check(t.defaultKey == k.id, t.bucket+" の既定の鍵が払い出しの旧の出力の鍵")
	}

	r.check(t.versions == 0 && t.markers == 0, t.bucket+" に版も削除の印も無い")
}

// checkEnvOutputVersions は、1つの env の、退役の鍵ごとの2つの出力の Bucket（plan と apply）を R の client で集計して判定する。
func checkEnvOutputVersions(o options, e *retireEnv, aliases []retireAliasState, switched bool, r *report) error {
	for i, k := range e.keys {
		bucketEnv := e.env
		if k.service {
			bucketEnv = "svc-" + e.env
		}

		for _, kind := range []string{tfoutput.BucketPlan, tfoutput.BucketApply} {
			bucket := tfoutput.BucketName(o.project, bucketEnv, kind, e.caller.account, e.region)

			t, err := tallyBucket(e.read, bucket, aliases[i].stateID, k.id)
			if err != nil {
				return xerrors.Wrapf(err, "env %s の %s-%s", e.env, retireNamePrefix(o.project, e.env, k.service), kind)
			}

			judgeOutputBucket(r, t, k, aliases[i], switched)
		}
	}

	return nil
}

func envRetireAliases(o options, e *retireEnv) ([]retireAliasState, error) {
	aliases, err := readAliasTargets(e.read)
	if err != nil {
		return nil, xerrors.Wrapf(err, "env %s", e.env)
	}

	return resolveRetireAliases(o.project, e.keys, aliases)
}

// checkOutputKeyVersions は、state-backend-output-key-versions の入口。6つの env のアカウントで、読み取りの permission set の
// role の資格情報で、18の出力の Bucket の既定の鍵と全版の鍵を読んで判定する。-require-switched なら払い出しの Bucket の
// 既定の鍵が払い出しの state の鍵であること（予約の前）を、そうでなければ払い出しの旧の出力の鍵であること（merge の前）を
// 求める。書かない。
func checkOutputKeyVersions(o options, c *client, t *terminal) error {
	envs, err := newRetireEnvs(o, c, false)
	if err != nil {
		return err
	}

	readOnly, err := readOnlySetName(o)
	if err != nil {
		return err
	}

	for _, e := range envs {
		if err := requireRetireCallers(o, e, readOnly, t.out); err != nil {
			return err
		}
	}

	title := "旧の出力の鍵の版（merge の前の判定。払い出しの Bucket の既定の鍵が旧の出力の鍵）"
	if o.requireSwitched {
		title = "旧の出力の鍵の版（予約の前の判定。払い出しの Bucket の既定の鍵が払い出しの state の鍵）"
	}

	r := newReport(t.out, title)

	for _, e := range envs {
		aliases, err := envRetireAliases(o, e)
		if err != nil {
			return err
		}

		if err := checkEnvOutputVersions(o, e, aliases, o.requireSwitched, r); err != nil {
			return err
		}
	}

	return r.result()
}

// retireEvidence は、統括の記録の1行（1つの identity root）。入口は形と揃いだけを確かめ、記録が事実であることは確かめない。
type retireEvidence struct {
	Root           string `json:"root"`
	PR1Revision    string `json:"pr1_revision"`
	ApplyRun       string `json:"apply_run"`
	ApplyAttempt   string `json:"apply_attempt"`
	ApplyResult    string `json:"apply_result"`
	PR1PlanRun     string `json:"pr1_plan_run"`
	PR1PlanAttempt string `json:"pr1_plan_attempt"`
	PR1PlanResult  string `json:"pr1_plan_result"`
	PR1PlanForgets *int   `json:"pr1_plan_forgets"`
	PR2Revision    string `json:"pr2_revision"`
	PR2PlanRun     string `json:"pr2_plan_run"`
	PR2PlanAttempt string `json:"pr2_plan_attempt"`
	PR2PlanChanges *int   `json:"pr2_plan_changes"`
}

// readRetireEvidence は、-evidence の統括の記録（retireEvidence の JSON の配列）を読み、行が6つの identity root とちょうど
// 一致し、2つの revision がそれぞれ6行で同じで、apply が success、PR-1 の plan の照合が pass で forget の数がその root の
// 組の数、PR-2 の実 plan の変更が0件であることを確かめて、行を出す。読めない・欠け・重複・不一致は、書く前に errPrecondition。
func readRetireEvidence(o options, w io.Writer) ([]retireEvidence, error) {
	b, err := o.readFile(o.evidence)
	if err != nil {
		return nil, xerrors.Join(errPrecondition, xerrors.Wrap(err, "統括の記録を読めません"))
	}

	if err := noDuplicateKeys(b); err != nil {
		return nil, xerrors.Join(errPrecondition, xerrors.Wrap(err, "統括の記録に、同じ行の同じ欄が2つあります"))
	}

	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()

	var rows []retireEvidence
	if err := dec.Decode(&rows); err != nil {
		return nil, xerrors.Join(errPrecondition, xerrors.Wrap(err, "統括の記録が、行の JSON の配列ではありません"))
	}

	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, xerrors.Wrap(errPrecondition, "統括の記録の配列の後ろに余分なものがあります")
	}

	if len(rows) != len(outputKeyRetireEnvs) {
		return nil, xerrors.Wrapf(errPrecondition, "統括の記録の行が %d です。6つの identity root の %d 行が要ります", len(rows), len(outputKeyRetireEnvs))
	}

	seen := map[string]bool{}

	for _, row := range rows {
		env, ok := strings.CutSuffix(row.Root, "-"+identityRootDir)
		if !ok || !slices.Contains(outputKeyRetireEnvs, env) || seen[row.Root] {
			return nil, xerrors.Wrapf(errPrecondition, "統括の記録の root %q が、6つの identity root のどれでもないか重なっています", row.Root)
		}

		seen[row.Root] = true

		forgets := ownForgets
		if _, ok := serviceRetiringKeyIDs[env]; ok {
			forgets = serviceForgets
		}

		switch {
		case !gitRevision.MatchString(row.PR1Revision), row.PR1Revision != rows[0].PR1Revision,
			!gitRevision.MatchString(row.PR2Revision), row.PR2Revision != rows[0].PR2Revision:
			return nil, xerrors.Wrapf(errPrecondition, "統括の記録の %s の revision が、40桁の commit でないか、ほかの行と違います", row.Root)
		case !tfoutput.ValidCounter(row.ApplyRun), !tfoutput.ValidCounter(row.ApplyAttempt), row.ApplyResult != "success":
			return nil, xerrors.Wrapf(errPrecondition, "統括の記録の %s のデプロイの apply が、成功した run と attempt ではありません", row.Root)
		case !tfoutput.ValidCounter(row.PR1PlanRun), !tfoutput.ValidCounter(row.PR1PlanAttempt), row.PR1PlanResult != "pass",
			row.PR1PlanForgets == nil, *row.PR1PlanForgets != forgets:
			return nil, xerrors.Wrapf(errPrecondition, "統括の記録の %s の PR-1 の plan の照合が、合格で forget が %d 件ではありません", row.Root, forgets)
		case !tfoutput.ValidCounter(row.PR2PlanRun), !tfoutput.ValidCounter(row.PR2PlanAttempt), row.PR2PlanChanges == nil, *row.PR2PlanChanges != 0:
			return nil, xerrors.Wrapf(errPrecondition, "統括の記録の %s の PR-2 の実 plan の変更が0件ではありません", row.Root)
		}
	}

	fmt.Fprintf(w, "# 統括の記録（形と揃いだけを確かめた。事実であることは確かめていない）: PR-1 %s、PR-2 %s\n", rows[0].PR1Revision, rows[0].PR2Revision)

	for _, row := range rows {
		fmt.Fprintf(w, "  %s: apply run %s attempt %s %s、PR-1 の plan run %s attempt %s %s（forget %d）、PR-2 の plan run %s attempt %s（変更 %d）\n",
			row.Root, row.ApplyRun, row.ApplyAttempt, row.ApplyResult, row.PR1PlanRun, row.PR1PlanAttempt, row.PR1PlanResult, *row.PR1PlanForgets,
			row.PR2PlanRun, row.PR2PlanAttempt, *row.PR2PlanChanges)
	}

	return rows, nil
}

// noDuplicateKeys は、JSON の文書のどの object にも、同じ名前の欄が2つ無いこと。encoding/json は後の値を採るので、
// 矛盾する2つの値の片方だけを読まないために、復号の前に字句で確かめる。
func noDuplicateKeys(b []byte) error {
	dec := json.NewDecoder(strings.NewReader(string(b)))

	var walk func() error

	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return err
		}

		d, ok := tok.(json.Delim)
		if !ok {
			return nil
		}

		switch d {
		case '{':
			seen := map[string]bool{}

			for dec.More() {
				k, err := dec.Token()
				if err != nil {
					return err
				}

				name, _ := k.(string)
				if seen[name] {
					return xerrors.Wrapf(errPrecondition, "欄 %q が2つあります", name)
				}

				seen[name] = true

				if err := walk(); err != nil {
					return err
				}
			}
		case '[':
			for dec.More() {
				if err := walk(); err != nil {
					return err
				}
			}
		}

		_, err = dec.Token()

		return err
	}

	return walk()
}

// requireNoManageOutputKey は、env のカスタマー管理ポリシー <project>-<env>-ci-apply-identity-manage の既定の版に Sid
// ManageOutputKey の文が無いことを、R の client で確かめる（PR-1 の apply の副作用）。policy が無い・版を読めない・Statement を
// 読めないことを「文が無い」と読まない。
func requireNoManageOutputKey(o options, e *retireEnv) error {
	arn := "arn:" + e.caller.partition + iamARNInfix + e.caller.account + ":policy/" + o.project + "-" + e.env + "-ci-apply-identity-manage"

	var policy struct {
		Policy *struct {
			DefaultVersionID string `json:"DefaultVersionId"`
		} `json:"Policy"`
	}

	if err := e.read.read(&policy, "iam", "get-policy", "--policy-arn", arn); err != nil {
		return quietAWS("iam get-policy", err)
	}

	if policy.Policy == nil || policy.Policy.DefaultVersionID == "" {
		return xerrors.Wrap(errAWSResponse, "iam get-policy: 既定の版を読めません")
	}

	var version struct {
		PolicyVersion *struct {
			Document json.RawMessage `json:"Document"`
		} `json:"PolicyVersion"`
	}

	if err := e.read.read(&version, "iam", "get-policy-version", "--policy-arn", arn, "--version-id", policy.Policy.DefaultVersionID); err != nil {
		return quietAWS("iam get-policy-version", err)
	}

	if version.PolicyVersion == nil {
		return xerrors.Wrap(errAWSResponse, "iam get-policy-version: 版を読めません")
	}

	stmts, err := policyStatements(version.PolicyVersion.Document)
	if err != nil {
		return err
	}

	for _, s := range stmts {
		if s.Sid == manageOutputKeySid {
			return xerrors.Wrapf(errPrecondition, "env %s の %s-%s-ci-apply-identity-manage に %s の文が在ります。PR-1 の apply が済んでいません", e.env, o.project, e.env, manageOutputKeySid)
		}
	}

	return nil
}

// iamStatementSid は、IAM の policy の文のうち、Sid だけを読んだもの。
type iamStatementSid struct {
	Sid string `json:"Sid"`
}

// policyStatements は、IAM の policy の本文の Statement を、配列でも1つの object でも文の並びとして読む。文が object でなければ
// errAWSResponse。Sid は JSON の文字列として復号して比べるので、escape で書かれた Sid も同じ名前と読む。
func policyStatements(doc json.RawMessage) ([]iamStatementSid, error) {
	var body struct {
		Statement json.RawMessage `json:"Statement"`
	}

	if err := json.Unmarshal(doc, &body); err != nil || len(body.Statement) == 0 {
		return nil, xerrors.Wrap(errAWSResponse, "iam get-policy-version: 本文の Statement を読めません")
	}

	var raws []json.RawMessage
	if err := json.Unmarshal(body.Statement, &raws); err != nil {
		raws = []json.RawMessage{body.Statement}
	}

	if len(raws) == 0 {
		return nil, xerrors.Wrap(errAWSResponse, "iam get-policy-version: 本文の Statement が空です")
	}

	out := make([]iamStatementSid, 0, len(raws))

	for _, r := range raws {
		if !strings.HasPrefix(strings.TrimSpace(string(r)), "{") {
			return nil, xerrors.Wrap(errAWSResponse, "iam get-policy-version: 本文の文が object ではありません")
		}

		var st iamStatementSid
		if err := json.Unmarshal(r, &st); err != nil {
			return nil, xerrors.Wrap(errAWSResponse, "iam get-policy-version: 本文の文の Sid を読めません")
		}

		out = append(out, st)
	}

	return out, nil
}

// keyMeta は、鍵 ID で読んだ鍵の状態と、削除の予定日（予約していなければ空）。
type keyMeta struct {
	state        string
	deletionDate string
}

// describeOutputKey は、鍵を ID で読む。NotFound は、予約から待ちを過ぎたのか ID の取り違えかを分けられないので、済みと
// 読まずに errPrecondition。customer managed の、その ID の鍵として読めなければ errAWSResponse。
func describeOutputKey(c *client, id string) (keyMeta, error) {
	var resp struct {
		KeyMetadata struct {
			KeyID        string          `json:"KeyId"`
			KeyState     string          `json:"KeyState"`
			KeyManager   string          `json:"KeyManager"`
			DeletionDate json.RawMessage `json:"DeletionDate"`
		} `json:"KeyMetadata"`
	}

	found, err := c.readOptional(kmsNotFound, &resp, "kms", "describe-key", flagKeyID, id)
	if err != nil {
		return keyMeta{}, quietAWS("kms describe-key", err)
	}

	if !found {
		return keyMeta{}, xerrors.Wrapf(errPrecondition, "鍵 %s が NotFound です。済みとは読みません。統括へ返します", id)
	}

	m := resp.KeyMetadata
	if m.KeyID != id || m.KeyManager != "CUSTOMER" || m.KeyState == "" {
		return keyMeta{}, xerrors.Wrap(errAWSResponse, "kms describe-key: "+id+" を、その ID の customer managed の鍵として読めません")
	}

	date := strings.Trim(string(m.DeletionDate), `"`)
	if date == "null" {
		date = ""
	}

	return keyMeta{state: m.KeyState, deletionDate: date}, nil
}

func readKeyPolicy(c *client, id string) (string, error) {
	var resp struct {
		Policy string `json:"Policy"`
	}

	if err := c.read(&resp, "kms", "get-key-policy", flagKeyID, id, "--policy-name", "default"); err != nil {
		return "", quietAWS("kms get-key-policy", err)
	}

	if resp.Policy == "" {
		return "", xerrors.Wrap(errAWSResponse, "kms get-key-policy: Key Policy がありません")
	}

	return resp.Policy, nil
}

// breakGlassRoleARN は、env の identity root の local.break_glass_arn と同じ、/break-glass/ の path を含む break-glass の role の
// ARN。STS のセッションの ARN は path を持たないので、そこからは組まない。
func breakGlassRoleARN(project string, caller auditCaller) string {
	return "arn:" + caller.partition + iamARNInfix + caller.account + ":role/break-glass/" + project + "-break-glass"
}

// retireStatement は、払い出しの鍵の Key Policy に足す1文。アカウントの root を Principal に、break-glass の role だけに、予約と
// alias の削除の2つだけを許す。取り消しの操作は許さない。
func retireStatement(project string, caller auditCaller) map[string]any {
	return map[string]any{
		"Sid":       retireStatementSid,
		"Effect":    "Allow",
		"Principal": map[string]any{"AWS": "arn:" + caller.partition + iamARNInfix + caller.account + ":root"},
		"Action":    []any{"kms:ScheduleKeyDeletion", "kms:DeleteAlias"},
		"Resource":  "*",
		"Condition": map[string]any{"ArnEquals": map[string]any{"aws:PrincipalArn": breakGlassRoleARN(project, caller)}},
	}
}

// parseKeyPolicy は、Key Policy の文書を、Statement の外の欄と、object の Statement の並びに分ける。JSON の object でないか、
// Statement が object の配列でなければ errAWSResponse。
func parseKeyPolicy(doc string) (map[string]any, []map[string]any, error) {
	dec := json.NewDecoder(strings.NewReader(doc))
	dec.UseNumber()

	var top map[string]any
	if err := dec.Decode(&top); err != nil || top == nil {
		return nil, nil, xerrors.Wrap(errAWSResponse, "Key Policy が JSON の object ではありません")
	}

	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, nil, xerrors.Wrap(errAWSResponse, "Key Policy の後ろに余分なものがあります")
	}

	raw, ok := top["Statement"].([]any)
	if !ok {
		return nil, nil, xerrors.Wrap(errAWSResponse, "Key Policy の Statement が配列ではありません")
	}

	stmts := make([]map[string]any, 0, len(raw))

	for _, s := range raw {
		m, ok := s.(map[string]any)
		if !ok {
			return nil, nil, xerrors.Wrap(errAWSResponse, "Key Policy の Statement に object でない項目があります")
		}

		stmts = append(stmts, m)
	}

	delete(top, "Statement")

	return top, stmts, nil
}

func statementsWithSid(stmts []map[string]any, sid string) []map[string]any {
	var out []map[string]any

	for _, s := range stmts {
		if s["Sid"] == sid {
			out = append(out, s)
		}
	}

	return out
}

// principalARNOf は、文の Condition の ArnEquals の aws:PrincipalArn。文字列でなければ空。
func principalARNOf(stmt map[string]any) string {
	cond, _ := stmt["Condition"].(map[string]any)
	arnEquals, _ := cond["ArnEquals"].(map[string]any)
	arn, _ := arnEquals["aws:PrincipalArn"].(string)

	return arn
}

// samePolicy は、2つの Key Policy の文書が、空白と鍵の順を除いて Statement の外の欄が同じで、Statement の集合（順を除く）が
// 同じか。
func samePolicy(a, b string) (bool, error) {
	canon := func(doc string) (string, []string, error) {
		top, stmts, err := parseKeyPolicy(doc)
		if err != nil {
			return "", nil, err
		}

		head, err := json.Marshal(top)
		if err != nil {
			return "", nil, xerrors.Join(errAWSResponse, err)
		}

		out := make([]string, 0, len(stmts))

		for _, s := range stmts {
			body, err := json.Marshal(s)
			if err != nil {
				return "", nil, xerrors.Join(errAWSResponse, err)
			}

			out = append(out, string(body))
		}

		slices.Sort(out)

		return string(head), out, nil
	}

	ah, as, err := canon(a)
	if err != nil {
		return false, err
	}

	bh, bs, err := canon(b)
	if err != nil {
		return false, err
	}

	return ah == bh && slices.Equal(as, bs), nil
}

// appendRetireStatement は、base の文を保ったまま、stmt を1文だけ足した文書。base に既に Sid BreakGlassKeyRetire の文が在れば
// errPrecondition。
func appendRetireStatement(base string, stmt map[string]any) (string, error) {
	top, stmts, err := parseKeyPolicy(base)
	if err != nil {
		return "", err
	}

	if len(statementsWithSid(stmts, retireStatementSid)) > 0 {
		return "", xerrors.Wrap(errPrecondition, "元の Key Policy に "+retireStatementSid+" の文が既に在ります")
	}

	all := make([]any, 0, len(stmts)+1)
	for _, s := range stmts {
		all = append(all, s)
	}

	top["Statement"] = append(all, stmt)

	b, err := json.Marshal(top)
	if err != nil {
		return "", xerrors.Join(errAWSResponse, err)
	}

	return string(b), nil
}

// servicePolicyStep は、払い出しの鍵の Key Policy を、控えと今の文書から読み分けた次の手。
type servicePolicyStep int

const (
	// policyFresh は、控えが無く、今の文書に文が無い。控えを作ってから、今の文書に文を足して put する。
	policyFresh servicePolicyStep = iota
	// policyPut は、今の文書が控えと同じ。控えに文を足して put する。
	policyPut
	// policySkip は、今の文書が控えに文を1つ足した形。put を飛ばす。
	policySkip
)

// planServiceKeyPolicy は、払い出しの鍵の控え（found が false なら無い）と今の Key Policy を読み分ける。元の文書（控え、無ければ
// 今の文書）の BreakGlassKeyRecovery の aws:PrincipalArn が、足す文の break-glass の role の ARN と違えば止める。控えが無く今の
// 文書に文が在る、控えに既に文が在る、今の文書が控えとも控えに文を足した形とも違う、のどれも errPrecondition。
func planServiceKeyPolicy(backup []byte, found bool, current string, stmt map[string]any) (servicePolicyStep, error) {
	base := current
	if found {
		base = string(backup)
	}

	_, stmts, err := parseKeyPolicy(base)
	if err != nil {
		return 0, err
	}

	recovery := statementsWithSid(stmts, recoveryStatementSid)
	if len(recovery) != 1 {
		return 0, xerrors.Wrapf(errPrecondition, "Key Policy の %s の文が %d 件です", recoveryStatementSid, len(recovery))
	}

	if principalARNOf(recovery[0]) != principalARNOf(stmt) {
		return 0, xerrors.Wrapf(errPrecondition, "Key Policy の %s の aws:PrincipalArn が、足す文の break-glass の role の ARN と違います", recoveryStatementSid)
	}

	if !found {
		_, cur, err := parseKeyPolicy(current)
		if err != nil {
			return 0, err
		}

		if len(statementsWithSid(cur, retireStatementSid)) > 0 {
			return 0, xerrors.Wrapf(errPrecondition, "控えが無いのに %s の文が在ります。変更の前の文書を控えられません", retireStatementSid)
		}

		return policyFresh, nil
	}

	added, err := appendRetireStatement(base, stmt)
	if err != nil {
		return 0, err
	}

	same, err := samePolicy(current, base)
	if err != nil {
		return 0, err
	}

	if same {
		return policyPut, nil
	}

	if same, err = samePolicy(current, added); err != nil {
		return 0, err
	}

	if same {
		return policySkip, nil
	}

	return 0, xerrors.Wrap(errPrecondition, "今の Key Policy が、控えとも、控えに "+retireStatementSid+" の1文を足した形とも違います")
}

func retireBackupName(k retiringKey) string {
	return k.env + "-svc-tfoutput-" + k.id + "-key-policy.json"
}

// retireBackupDirs は、控えの directory とその親。どれも symlink でない directory であることを求める。
var retireBackupDirs = []string{"tmp", "tmp/owner", retireBackupDir}

// readRetireBackup は、作業ディレクトリ（リポジトリの直下）の retireBackupDir の下の name の控えを読む。directory か控えが
// 無ければ false。directory が symlink か、控えが普通の file でなければ読まない。
func readRetireBackup(name string) (b []byte, found bool, err error) {
	if name != path.Base(name) || name == "." || name == ".." {
		return nil, false, xerrors.New(name + " は控えの名前ではありません")
	}

	root, err := os.OpenRoot(".")
	if err != nil {
		return nil, false, err
	}
	defer func() { err = errors.Join(err, root.Close()) }()

	for _, d := range append(slices.Clone(retireBackupDirs), path.Join(retireBackupDir, name)) {
		info, err := root.Lstat(d)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, false, nil
		}

		if err != nil {
			return nil, false, xerrors.Wrap(err, d)
		}

		if d == path.Join(retireBackupDir, name) {
			if !info.Mode().IsRegular() {
				return nil, false, xerrors.New(d + " が普通の file ではないので、控えとして読みません")
			}

			continue
		}

		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return nil, false, xerrors.New(d + " が symlink か directory でないので、控えを読みません")
		}
	}

	b, err = root.ReadFile(path.Join(retireBackupDir, name))
	if err != nil {
		return nil, false, err
	}

	return b, true, nil
}

// writeRetireBackup は、作業ディレクトリの中だけで retireBackupDir を作り、その下の name へ、本人だけが読み書きできる file として
// b を初回だけ書く。既に在る控えは置き換えない（errors.Is(err, fs.ErrExist)）。tmp・tmp/owner・retireBackupDir が symlink なら
// 書かない。一時 file に書いて閉じてから、既存の名前を置き換えない hard link で付け、一時 file はどの場合も消す。
func writeRetireBackup(name string, b []byte) (err error) {
	if name != path.Base(name) || name == "." || name == ".." {
		return xerrors.New(name + " は控えの名前ではありません")
	}

	root, err := os.OpenRoot(".")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, root.Close()) }()

	if err := root.MkdirAll(retireBackupDir, 0o700); err != nil {
		return err
	}

	for _, d := range retireBackupDirs {
		info, err := root.Lstat(d)
		if err != nil {
			return xerrors.Wrap(err, d)
		}

		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return xerrors.New(d + " が symlink か directory でないので、控えを書きません")
		}
	}

	dir, err := root.OpenRoot(retireBackupDir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()

	f, partial, err := createPartial(dir, name)
	if err != nil {
		return err
	}

	if err := errors.Join(f.Chmod(0o600), writeAll(f, b)); err != nil {
		return errors.Join(err, f.Close(), dir.Remove(partial))
	}

	if err := f.Close(); err != nil {
		return errors.Join(err, dir.Remove(partial))
	}

	return errors.Join(dir.Link(partial, name), dir.Remove(partial))
}

// keyRetireTarget は、段A で読んだ退役の鍵の1本。policy は、払い出しの Enabled の鍵の Key Policy の読み分け。
type keyRetireTarget struct {
	env    *retireEnv
	key    retiringKey
	alias  retireAliasState
	state  string
	policy servicePolicyStep
}

// prepareOutputKeyRetire は、段A。どの env にも書く前に、6つの env のすべてで、資格情報の組、統括の記録、PR-1 の apply の
// 副作用、alias と ID の一致と現役の鍵との重なり、9本の鍵の状態（Enabled か PendingDeletion）、払い出しの Enabled の鍵の
// Key Policy の読み分け、予約の前の版の判定を、読み取りだけで確かめる。1つでも欠ければ、何も書かずに止める。
func prepareOutputKeyRetire(o options, c *client, t *terminal) ([]*keyRetireTarget, error) {
	envs, err := newRetireEnvs(o, c, true)
	if err != nil {
		return nil, err
	}

	readOnly, err := readOnlySetName(o)
	if err != nil {
		return nil, err
	}

	if _, err := readRetireEvidence(o, t.out); err != nil {
		return nil, err
	}

	for _, e := range envs {
		if err := requireRetireCallers(o, e, readOnly, t.out); err != nil {
			return nil, err
		}
	}

	var targets []*keyRetireTarget

	r := newReport(t.out, "旧の出力の鍵の版（予約の前の判定。払い出しの Bucket の既定の鍵が払い出しの state の鍵）")

	for _, e := range envs {
		aliases, err := envRetireAliases(o, e)
		if err != nil {
			return nil, err
		}

		if err := requireNoManageOutputKey(o, e); err != nil {
			return nil, err
		}

		for i, k := range e.keys {
			meta, err := describeOutputKey(e.write, k.id)
			if err != nil {
				return nil, xerrors.Wrapf(err, "env %s", e.env)
			}

			if meta.state != keyStateEnabled && meta.state != keyStatePending {
				return nil, xerrors.Wrapf(errPrecondition, "env %s の鍵 %s の状態が %s です。Enabled か PendingDeletion でなければ書きません", e.env, k.id, meta.state)
			}

			tg := &keyRetireTarget{env: e, key: k, alias: aliases[i], state: meta.state}

			if k.service && meta.state == keyStateEnabled {
				backup, found, err := o.readBackup(retireBackupName(k))
				if err != nil {
					return nil, err
				}

				current, err := readKeyPolicy(e.write, k.id)
				if err != nil {
					return nil, err
				}

				if tg.policy, err = planServiceKeyPolicy(backup, found, current, retireStatement(o.project, e.caller)); err != nil {
					return nil, xerrors.Wrapf(err, "env %s の払い出しの鍵 %s", e.env, k.id)
				}
			}

			targets = append(targets, tg)
		}

		if err := checkEnvOutputVersions(o, e, aliases, true, r); err != nil {
			return nil, err
		}
	}

	if err := r.result(); err != nil {
		return nil, err
	}

	return targets, nil
}

// retireActionOf は、段A で読んだ状態から、その鍵に書くことの説明。書くことが無ければ空。
func retireActionOf(tg *keyRetireTarget) string {
	switch {
	case tg.state == keyStatePending && tg.alias.aliased:
		return "alias だけを消す"
	case tg.state == keyStatePending:
		return ""
	case !tg.key.service:
		return "削除を予約し、在れば alias を消す"
	case tg.policy == policySkip:
		return "Key Policy に " + retireStatementSid + " の文が在るので put を飛ばし、削除を予約し、在れば alias を消す"
	case tg.policy == policyPut:
		return "控えに " + retireStatementSid + " の文を足して put し、削除を予約し、在れば alias を消す"
	default:
		return "今の Key Policy を " + retireBackupDir + " に控え、" + retireStatementSid + " の文を足して put し、削除を予約し、在れば alias を消す"
	}
}

// putRetireStatement は、払い出しの Enabled の鍵の Key Policy に、控えの確かめの後で文を足し、読み戻す。書く直前に読み分けを
// もう1度当てる。控えが無ければ、今の文書を初回だけ控えてから足す。読み戻しが控えに文を足した形でなければ errPrecondition。
func putRetireStatement(o options, tg *keyRetireTarget) error {
	e, k := tg.env, tg.key
	stmt := retireStatement(o.project, e.caller)
	name := retireBackupName(k)

	backup, found, err := o.readBackup(name)
	if err != nil {
		return err
	}

	current, err := readKeyPolicy(e.write, k.id)
	if err != nil {
		return err
	}

	step, err := planServiceKeyPolicy(backup, found, current, stmt)
	if err != nil {
		return err
	}

	if step == policyFresh {
		if err := o.writeBackup(name, []byte(current)); err != nil {
			return xerrors.Wrap(err, "Key Policy の控えを書けません。put しません")
		}

		backup, step = []byte(current), policyPut
	}

	want, err := appendRetireStatement(string(backup), stmt)
	if err != nil {
		return err
	}

	if step == policyPut {
		if err := e.write.write("kms", "put-key-policy", flagKeyID, k.id, "--policy-name", "default", "--policy", want); err != nil {
			return err
		}
	}

	got, err := readKeyPolicy(e.write, k.id)
	if err != nil {
		return err
	}

	if same, err := samePolicy(got, want); err != nil || !same {
		return errors.Join(err, xerrors.Wrap(errPrecondition, "読み戻した Key Policy が、控えに "+retireStatementSid+" の1文を足した形ではありません。予約しません"))
	}

	return nil
}

// retireOutputKey は、段B の鍵の1本。状態を ID で読み直し、Enabled なら（払い出しの鍵は文を足してから）削除を予約し、alias の
// 参照先を読み直して表の ID と同じときだけ alias を消す。PendingDeletion の鍵には policy の書き換えも予約も繰り返さない。
func retireOutputKey(o options, tg *keyRetireTarget, w io.Writer) error {
	e, k := tg.env, tg.key

	meta, err := describeOutputKey(e.write, k.id)
	if err != nil {
		return err
	}

	// 段A で PendingDeletion と読んで「alias だけを消す」と出した鍵は、確認の後に Enabled へ戻っていても予約しない。
	if tg.state == keyStatePending && meta.state != keyStatePending {
		return xerrors.Wrapf(errPrecondition, "鍵 %s の状態が、確認の前の %s から %s に変わりました。書きません", k.id, tg.state, meta.state)
	}

	switch meta.state {
	case keyStateEnabled:
		if k.service {
			if err := putRetireStatement(o, tg); err != nil {
				return err
			}
		}

		if err := e.write.write("kms", "schedule-key-deletion", flagKeyID, k.id, "--pending-window-in-days", keyPendingWindowDays); err != nil {
			return err
		}
	case keyStatePending:
	default:
		return xerrors.Wrapf(errPrecondition, "鍵 %s の状態が %s です。書きません", k.id, meta.state)
	}

	aliases, err := readAliasTargets(e.read)
	if err != nil {
		return err
	}

	alias := kmsAliasPrefix + retireNamePrefix(o.project, e.env, k.service) + tfoutputSuffix

	if target, found := aliases[alias]; found {
		if target != k.id {
			return xerrors.Wrapf(errPrecondition, "%s が、退役の鍵 %s ではない鍵を指しています。消しません", alias, k.id)
		}

		if err := e.write.write("kms", "delete-alias", "--alias-name", alias); err != nil {
			return err
		}
	}

	fmt.Fprintf(w, "✅ env %s の鍵 %s の削除の予約と alias の削除を済ませました\n", e.env, k.id)

	return nil
}

// verifyOutputKeysRetired は、9本を鍵 ID で読み戻し、どれも PendingDeletion で削除の予定日が在り、alias が無いことを確かめる。
func verifyOutputKeysRetired(o options, targets []*keyRetireTarget, w io.Writer) error {
	r := newReport(w, "旧の出力の鍵の読み戻し")
	aliases := map[*retireEnv]map[string]string{}

	for _, tg := range targets {
		e, k := tg.env, tg.key

		if _, ok := aliases[e]; !ok {
			a, err := readAliasTargets(e.read)
			if err != nil {
				return err
			}

			aliases[e] = a
		}

		meta, err := describeOutputKey(e.write, k.id)
		if err != nil {
			return err
		}

		alias := kmsAliasPrefix + retireNamePrefix(o.project, e.env, k.service) + tfoutputSuffix
		_, aliased := aliases[e][alias]

		r.check(meta.state == keyStatePending && meta.deletionDate != "" && !aliased,
			fmt.Sprintf("env %s の鍵 %s: 状態 %s、削除の予定日 %s、%s %s", e.env, k.id, meta.state, meta.deletionDate, alias, presence(aliased)))
	}

	return r.result()
}

// retireOutputKeys は、state-backend-output-key-retire の入口。段A（読み取りだけ）で全 env の前提を確かめ、対象と書くことを
// 出す。-apply が無ければ書かない。-apply なら project の名前の打ち込みの後に、9本を段B で書き、読み戻す。9本とも済んで
// いれば、確認を求めずに何も書かない。
func retireOutputKeys(o options, c *client, t *terminal) error {
	targets, err := prepareOutputKeyRetire(o, c, t)
	if err != nil {
		return err
	}

	pending := 0

	fmt.Fprintf(t.out, "# 退役の対象（%d 本）\n", len(targets))

	for _, tg := range targets {
		label := "本リポジトリ"
		if tg.key.service {
			label = "払い出し"
		}

		action := retireActionOf(tg)
		if action == "" {
			action = "済み（書かない）"
		} else {
			pending++
		}

		fmt.Fprintf(t.out, "  env %s %s の鍵 %s: 状態 %s、alias %s → %s\n", tg.env.env, label, tg.key.id, tg.state, presence(tg.alias.aliased), action)
	}

	if pending == 0 {
		fmt.Fprintln(t.out, "9本とも削除の予約が済み、alias もありません。書かずに読み戻します")

		return verifyOutputKeysRetired(o, targets, t.out)
	}

	if !o.apply {
		fmt.Fprintln(t.out, "書きません。書くには -apply を付けます（setup-state-backend-output-key-retire に APPLY=1）")

		return nil
	}

	if err := t.confirm(o.project); err != nil {
		return err
	}

	for _, tg := range targets {
		if err := retireOutputKey(o, tg, t.out); err != nil {
			return xerrors.Wrapf(err, "env %s の鍵 %s", tg.env.env, tg.key.id)
		}
	}

	return verifyOutputKeysRetired(o, targets, t.out)
}
