// Package driftrecord は、drift の job が、実際に plan した commit と木と判定を書き、読む形を持つ。drift の job は
// 起動した ref ではなくデプロイブランチの先頭を plan するので、どの commit の木を plan したかは、job の外からは
// 分からない。job の中で書いた記録だけが、それを示す。
package driftrecord

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"terraform-aws-boilerplate/scripts/lib/atomicwrite"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// version は、記録の JSON の形の版。読み手は、版が違う記録を読まない。
const version = 1

// Result は drift の job の判定。
type Result string

const (
	// Clean は、plan が差を示さなかったこと。
	Clean Result = "clean"
	// Drift は、plan が差を示したこと。
	Drift Result = "drift"
	// Inconclusive は、apply と重なったなどで判定しなかったこと。
	Inconclusive Result = "inconclusive"
	// Failed は、段が終わらなかったこと。
	Failed Result = "failed"
)

// ErrRecord は、記録の形が違うこと。
var ErrRecord = xerrors.New("drift の記録の形が違います")

var (
	oidRe   = regexp.MustCompile(`^[0-9a-f]{40}$|^[0-9a-f]{64}$`)
	stateRe = regexp.MustCompile(`^[a-z0-9-]+-(identity|workload)$`)
)

// Record は、drift の job 1つの記録。State は `<env>-<root>`、SHA と Tree は plan した commit とその木。
type Record struct {
	Version int    `json:"version"`
	State   string `json:"state"`
	SHA     string `json:"sha"`
	Tree    string `json:"tree"`
	Result  Result `json:"result"`
}

// Write は r を path へ書く。親のディレクトリが無ければ作る。形が違えば書かずに ErrRecord を返す。
func Write(path string, r Record) error {
	r.Version = version
	if err := check(r); err != nil {
		return err
	}

	body, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return xerrors.Wrapf(err, "%s の組み立て", path)
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return xerrors.Wrapf(err, "%s の親の作成", path)
	}

	return atomicwrite.Apply(map[string]string{path: string(body) + "\n"}, 0o600)
}

// Read は path の記録を読む。読めなければその誤りを、形が違えば ErrRecord を返す。
func Read(path string) (Record, error) {
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return Record{}, xerrors.Wrapf(err, "%s の読み取り", path)
	}

	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()

	var r Record
	if err := dec.Decode(&r); err != nil {
		return Record{}, xerrors.Wrapf(ErrRecord, "%s: %v", path, err)
	}

	if _, err := dec.Token(); !xerrors.Is(err, io.EOF) {
		return Record{}, xerrors.Wrapf(ErrRecord, "%s: 記録の後に余分な値があります", path)
	}

	if r.Version != version {
		return Record{}, xerrors.Wrapf(ErrRecord, "%s: 版 %d を読めません（読めるのは %d）", path, r.Version, version)
	}

	if err := check(r); err != nil {
		return Record{}, xerrors.Wrapf(err, "%s", path)
	}

	return r, nil
}

func check(r Record) error {
	if !stateRe.MatchString(r.State) {
		return xerrors.Wrapf(ErrRecord, "state %q が <env>-identity か <env>-workload の形ではありません", r.State)
	}

	if !oidRe.MatchString(r.SHA) || !oidRe.MatchString(r.Tree) {
		return xerrors.Wrapf(ErrRecord, "%s: sha %q か tree %q が git の object の名前ではありません", r.State, r.SHA, r.Tree)
	}

	switch r.Result {
	case Clean, Drift, Inconclusive, Failed:
	default:
		return xerrors.Wrapf(ErrRecord, "%s: 判定 %q を知りません", r.State, r.Result)
	}

	return nil
}
