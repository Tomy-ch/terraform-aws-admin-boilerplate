package main

import (
	"bytes"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const migrationVersion = 1

// migration は、移行のファイルです。各行は型付きの操作1つの argv（aws を含まない）で、書き込みの操作に限る。Basis は
// 対象が宣言の外である根拠で、state から外した Pull Request の番号か、Terraform が作らない理由のどちらか1つ（ADR-0606
// 決定1）。
type migration struct {
	Version int        `json:"version"`
	Basis   basis      `json:"basis"`
	Lines   [][]string `json:"lines"`
}

type basis struct {
	RemovedBy       int    `json:"removed_by,omitempty"`
	UnmanagedReason string `json:"unmanaged_reason,omitempty"`
}

var (
	migrationKeys = map[string]bool{"version": true, "basis": true, "lines": true}
	basisKeys     = map[string]bool{"removed_by": true, "unmanaged_reason": true}
	decimalInt    = regexp.MustCompile(`^(?:0|-?[1-9][0-9]{0,9})$`)
	accountID     = regexp.MustCompile(`^[0-9]{12}$`)
)

// accountPlaceholder は、移行のファイルの値に書ける唯一の置き換えの印です（ADR-0606 決定1）。
const accountPlaceholder = "${account_id}"

// decodeMigration は、移行のファイルを厳しく読みます。未知の鍵・重複した鍵・null・余分な内容と、根拠の欠けか両方の
// 指定、行の0件は errMigration です。
func decodeMigration(src []byte) (migration, error) {
	keysAt := func(path string) (map[string]bool, bool) {
		switch path {
		case "$":
			return migrationKeys, true
		case "$.basis":
			return basisKeys, true
		}

		return nil, false
	}
	if err := scanKeys(json.NewDecoder(bytes.NewReader(src)), "$", keysAt); err != nil {
		return migration{}, xerrors.Wrapf(errMigration, "%v", err)
	}

	dec := json.NewDecoder(bytes.NewReader(src))
	dec.DisallowUnknownFields()
	var m migration
	if err := dec.Decode(&m); err != nil {
		return migration{}, xerrors.Wrapf(errMigration, "%v", err)
	}
	if _, err := dec.Token(); !xerrors.Is(err, io.EOF) {
		return migration{}, xerrors.Wrap(errMigration, "値の後に余分な内容があります")
	}

	switch {
	case m.Version != migrationVersion:
		return migration{}, xerrors.Wrapf(errMigration, "version %d は %d ではありません", m.Version, migrationVersion)
	case (m.Basis.RemovedBy > 0) == (strings.TrimSpace(m.Basis.UnmanagedReason) != ""):
		return migration{}, xerrors.Wrap(errMigration, "basis は removed_by（正の Pull Request の番号）か unmanaged_reason（空白だけでない理由）のどちらか1つを持ちます")
	case m.Basis.RemovedBy < 0:
		return migration{}, xerrors.Wrap(errMigration, "basis.removed_by は正の番号です")
	case len(m.Lines) == 0:
		return migration{}, xerrors.Wrap(errMigration, "lines が0件です")
	}

	return m, nil
}

// parseLine は、移行のファイルの1行の argv を型付きの操作にします。組み込みの拒否に当たる argv、一覧に無い操作、
// 書き込みでない操作、宣言に無いか重複した option、値の無い option、型の違う値と、機構が生成する argv と字面の違う
// argv（option の順・整数の書き方）を拒む。
func parseLine(argv []string) (operation, error) {
	if err := builtinDeny(argv); err != nil {
		return operation{}, err
	}
	spec, ok := opCatalog[[2]string{argv[0], argv[1]}]
	if !ok {
		return operation{}, xerrors.Wrapf(errUnknownOp, "%s %s", argv[0], argv[1])
	}
	if !spec.write {
		return operation{}, xerrors.Wrapf(errMigration, "%s %s は書き込みの操作ではありません（読み取りは planner が前提として置く）", argv[0], argv[1])
	}

	op := operation{Service: argv[0], Operation: argv[1], Args: map[string]any{}}
	rest := argv[2:]
	if len(rest)%2 != 0 {
		return operation{}, xerrors.Wrapf(errOpArgs, "%s %s: option と値の組になっていません", argv[0], argv[1])
	}
	for i := 0; i < len(rest); i += 2 {
		name, value := strings.TrimPrefix(rest[i], "--"), rest[i+1]
		k := slices.IndexFunc(spec.params, func(p paramSpec) bool { return p.name == name })
		if !strings.HasPrefix(rest[i], "--") || k < 0 {
			return operation{}, xerrors.Wrapf(errOpArgs, "%d 番目の要素は宣言の option ではありません", 3+i)
		}
		switch spec.params[k].kind {
		case paramInt:
			if !decimalInt.MatchString(value) {
				return operation{}, xerrors.Wrapf(errOpArgs, "%s %s: %s の値は10進の整数です", argv[0], argv[1], rest[i])
			}
			n, _ := strconv.Atoi(value)
			op.Args[name] = n
		case paramString:
			op.Args[name] = value
		default:
			return operation{}, xerrors.Wrapf(errOpArgs, "%s %s: %s の型は移行のファイルに書けません", argv[0], argv[1], rest[i])
		}
	}

	again, err := generateArgv(op)
	if err != nil {
		return operation{}, err
	}
	if !slices.Equal(again, argv) {
		return operation{}, xerrors.Wrapf(errMigration, "%s %s: 機構が生成する argv と字面が違います（option は名前の順に1回ずつ書く）", argv[0], argv[1])
	}

	return op, nil
}

// substituteAccount は、移行のファイルの1行の argv の値の要素の accountPlaceholder を、plan の session の account に置き換えます。
// 値でない要素（サービス・操作・option の名前）の `$`、値の中の accountPlaceholder の外の `$`、12桁の数字でない account は
// errMigration です（ADR-0606 決定1）。
func substituteAccount(argv []string, account string) ([]string, error) {
	if !accountID.MatchString(account) {
		return nil, xerrors.Wrap(errMigration, "置き換えの account が12桁の数字ではありません")
	}
	out := make([]string, len(argv))
	for i, e := range argv {
		out[i] = e
		if !strings.Contains(e, "$") {
			continue
		}
		if i < 3 || i%2 == 0 {
			return nil, xerrors.Wrapf(errMigration, "%d 番目の要素は値でないので $ を含められません", i+1)
		}
		if strings.Contains(strings.ReplaceAll(e, accountPlaceholder, ""), "$") {
			return nil, xerrors.Wrapf(errMigration, "%d 番目の要素の $ は %s の形に限ります", i+1, accountPlaceholder)
		}
		out[i] = strings.ReplaceAll(e, accountPlaceholder, account)
	}

	return out, nil
}
