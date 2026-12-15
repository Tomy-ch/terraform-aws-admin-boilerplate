package main

import (
	"crypto/sha256"
	"encoding/hex"
)

// manifestFormat は、manifest の符号化の版です。
const manifestFormat = 1

// manifest は、承認の単位です（ADR-0606 決定3-5）。鍵の順は構造体の宣言の順で固定し、資格情報を含めない。
type manifest struct {
	Format          int            `json:"format"`
	ExecutionID     string         `json:"execution_id"`
	Repository      string         `json:"repository"`
	Commit          string         `json:"commit"`
	MigrationPath   string         `json:"migration_path"`
	MigrationBlob   string         `json:"migration_blob"`
	Env             string         `json:"env"`
	Account         string         `json:"account"`
	Partition       string         `json:"partition"`
	Region          string         `json:"region"`
	ExpectedRole    string         `json:"expected_role"`
	MechanismDigest string         `json:"mechanism_digest"`
	ControlPath     string         `json:"control_path"`
	ControlDigest   string         `json:"control_digest"`
	Created         string         `json:"created"`
	Expires         string         `json:"expires"`
	Lines           []manifestLine `json:"lines"`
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

// precondition は、書き込みの直前に読み直す読み取りの条件です。Expect は読み取りの結果に期待する状態です。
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
		lines[i] = l
	}
	m.Lines = lines

	return canonicalJSON(m)
}

// digestOf は、b の SHA-256 を16進の小文字で返します。承認の対象は encodeManifest の出力の digest です。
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
