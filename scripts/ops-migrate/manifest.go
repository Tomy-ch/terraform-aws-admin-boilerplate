package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const manifestFormat = 1

// manifest は、承認の単位です（ADR-0606 決定3-5）。鍵の順は構造体の宣言の順で固定し、資格情報を含めない。Local は手元の
// 経路の manifest だけが持ち（ADR-0606 決定19）、CI の経路の manifest は鍵ごと書かない（同じ format で字面が変わらない）。
type manifest struct {
	Format          int               `json:"format"`
	ExecutionID     string            `json:"execution_id"`
	Repository      string            `json:"repository"`
	Commit          string            `json:"commit"`
	MigrationPath   string            `json:"migration_path"`
	MigrationBlob   string            `json:"migration_blob"`
	Env             string            `json:"env"`
	Account         string            `json:"account"`
	Partition       string            `json:"partition"`
	Region          string            `json:"region"`
	Regions         []string          `json:"regions"`
	ExpectedRole    string            `json:"expected_role"`
	MechanismDigest string            `json:"mechanism_digest"`
	ControlPath     string            `json:"control_path"`
	ControlDigest   string            `json:"control_digest"`
	Created         string            `json:"created"`
	Expires         string            `json:"expires"`
	PlanSession     planSessionRecord `json:"plan_session"`
	Local           *localBasis       `json:"local,omitempty"`
	Lines           []manifestLine    `json:"lines"`
}

// planSessionRecord は、plan の session の記録です（ADR-0606 決定17）。plan の role は manifest の key にしか書けないので、
// manifest に置く。照合の窓は Started から CredentialExpiry まで。AssumedRoleID は manifest の key の role の ID と実行 ID の組で、
// apply と照合は、これから組み直した key を起動の -manifest-key と照らす。
type planSessionRecord struct {
	SessionARN       string `json:"session_arn"`
	AssumedRoleID    string `json:"assumed_role_id"`
	AccessKeyID      string `json:"access_key_id"`
	Started          string `json:"started"`
	CredentialExpiry string `json:"credential_expiry"`
}

// manifestLine は、manifest の1行です。Argv は Op から生成した argv（aws を含まない）、Action と Rule と Counts は
// 制御ファイルの照合の結果、Resume は再開の型（書き込みの行だけ）、PublicSummary は公開してよい要約です。
type manifestLine struct {
	N             int            `json:"n"`
	Op            operation      `json:"op"`
	Argv          []string       `json:"argv"`
	Preconditions []precondition `json:"preconditions"`
	Action        string         `json:"action"`
	Rule          string         `json:"rule"`
	Counts        []string       `json:"counts"`
	Resume        string         `json:"resume"`
	PublicSummary string         `json:"public_summary"`
}

// 条件の判定に使う読み取りは、書き込みの直前にやり直す。
type precondition struct {
	Op     operation `json:"op"`
	Argv   []string  `json:"argv"`
	Expect string    `json:"expect"`
}

// encodeManifest は、m を鍵の順と空白を固定した JSON にします。省いた配列と引数（nil）は空と同じに書き、
// 同じ中身が1通りの字面になるようにする。argv は文字列の配列のままで、要素の境界を保つ。
func encodeManifest(m manifest) ([]byte, error) {
	lines := make([]manifestLine, len(m.Lines))
	for i, l := range m.Lines {
		lines[i] = normalizeLine(l)
	}
	m.Lines = lines
	m.Regions = normalizeSlice(m.Regions)

	return canonicalJSON(m)
}

func normalizeLine(l manifestLine) manifestLine {
	l.Op = normalizeOp(l.Op)
	l.Argv = normalizeSlice(l.Argv)
	l.Counts = normalizeSlice(l.Counts)
	pre := make([]precondition, len(l.Preconditions))
	for k, p := range l.Preconditions {
		p.Op = normalizeOp(p.Op)
		p.Argv = normalizeSlice(p.Argv)
		pre[k] = p
	}
	l.Preconditions = pre

	return l
}

// lineDigest は、approve の行の本人による再確認が名指す、1行の digest です（ADR-0606 決定12・15）。
func lineDigest(l manifestLine) (string, error) {
	b, err := canonicalJSON(normalizeLine(l))
	if err != nil {
		return "", err
	}

	return digestOf(b), nil
}

// decodeManifest は、証跡の Bucket から読んだ manifest を読みます。未知の鍵を拒み、読んだ値を符号化し直した字面が
// 読んだバイト列と一致しなければ errManifest です（承認した digest の字面のほかの解釈を許さない）。
func decodeManifest(b []byte) (manifest, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var m manifest
	if err := dec.Decode(&m); err != nil {
		return manifest{}, xerrors.Wrapf(errManifest, "%v", err)
	}
	again, err := encodeManifest(m)
	if err != nil {
		return manifest{}, xerrors.Wrapf(errManifest, "%v", err)
	}
	if !bytes.Equal(again, b) {
		return manifest{}, xerrors.Wrap(errManifest, "符号化し直した字面が一致しません")
	}

	return m, nil
}

// loadManifest は、記録から読んだ manifest の本体を読み、plan の session から組み直した key が key と一致し、照合の
// リージョンの集合が、manifest の region を含む、重複の無いリージョンの並びであることを確かめます。apply と verify が
// 共有する読み込みで、どちらも同じ manifest だけを受ける。
func loadManifest(body []byte, key, env, executionID string) (manifest, error) {
	m, err := decodeManifest(body)
	if err != nil {
		return manifest{}, err
	}
	if err := checkManifestKey(m, key, env, executionID); err != nil {
		return manifest{}, err
	}
	if err := checkRegionList(m.Regions, m.Region); err != nil {
		return manifest{}, xerrors.Wrap(errManifest, "manifest のリージョンの集合が、region を含む重複の無いリージョンの並びではありません")
	}

	return m, nil
}

// approveLineDigests は、approve の行の digest（lineDigest）を行の順に返します。approve の run の題が名指す値です。
func approveLineDigests(lines []manifestLine) ([]string, error) {
	var digests []string
	for _, l := range lines {
		if l.Action != actionApprove {
			continue
		}
		d, err := lineDigest(l)
		if err != nil {
			return nil, err
		}
		digests = append(digests, d)
	}

	return digests, nil
}

// 承認は `encodeManifest` が出力したバイト列の digest に結び付ける。
func digestOf(b []byte) string {
	sum := sha256.Sum256(b)

	return hex.EncodeToString(sum[:])
}

func normalizeOp(op operation) operation {
	if op.Args == nil {
		op.Args = map[string]any{}
	}

	return op
}

func normalizeSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}

	return s
}
