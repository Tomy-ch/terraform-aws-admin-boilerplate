// Package main は、github-oidc の Condition の無い接頭辞の ARN の Allow の宣言
// （conftest/plan/decl.json の deployment_identity_wildcard_allows）を、deployment-identity/ADR-0201
// 決定13 の組の表へ反映・検証し、identity root の plan から宣言の組の案を出すツール。
//
//	apply              宣言から ADR の組の表の区間を書く
//	check              根拠の表と宣言の対応と、区間が宣言からの生成と一致することを検査する（書き換えなし）
//	propose -inputs D  D の identity root の plan と宣言の差と、宣言に取り込める組の案を出す（書き換えなし）
//
// **組の正本は宣言である。** plan の文と宣言の組の照合は Policy Test（PLAN-WCA）が持ち、
// propose は宣言を書かない —— plan から宣言を作れば、検査は plan を plan と照らすことになる。
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/atomicwrite"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	declPath = "conftest/plan/decl.json"
	adrPath  = "usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md"
	// adrTranslationPath は adrPath の日本語の訳です。在れば、同じ組の表を訳の区間にも書く。
	adrTranslationPath = "usecases/deployment-identity/docs/adr/0201-enumerated-permissions.ja.md"
	filePerm           = 0o644
)

var errUsage = xerrors.New("usage: identity-wildcard-allows <apply|check|propose -inputs <dir>>")

func main() {
	log.SetFlags(0)

	if err := run(os.Args[1:], ".", os.Stdout); err != nil {
		log.Fatalf("%v", err)
	}
}

// run は、サブコマンドを解釈して固定処理へ振り分けます（scripts/README.md の Test Strategy）。
func run(args []string, root string, out io.Writer) error {
	if len(args) == 0 {
		return errUsage
	}

	cmd, rest := args[0], args[1:]

	switch {
	case cmd == "apply" && len(rest) == 0:
		return sync(root, false, out)
	case cmd == "check" && len(rest) == 0:
		return sync(root, true, out)
	case cmd == "propose" && len(rest) == 2 && rest[0] == "-inputs":
		return propose(root, rest[len(rest)-1], out)
	default:
		return errUsage
	}
}

func sync(root string, checkOnly bool, out io.Writer) error {
	d, err := loadDecl(root)
	if err != nil {
		return err
	}

	adr, err := os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(adrPath))))
	if err != nil {
		return xerrors.Wrapf(err, "%s の読み込み", adrPath)
	}

	next, err := renderADR(string(adr), d)
	if err != nil {
		return err
	}

	writes := map[string]string{}
	if next != string(adr) {
		writes[adrPath] = next
	}

	jaFile := filepath.Join(root, filepath.FromSlash(adrTranslationPath))
	ja, err := os.ReadFile(filepath.Clean(jaFile))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return xerrors.Wrapf(err, "%s の読み込み", adrTranslationPath)
	default:
		nextJa, err := copyRegions(string(ja), next)
		if err != nil {
			return err
		}
		if nextJa != string(ja) {
			writes[adrTranslationPath] = nextJa
		}
	}

	comboCount := 0
	for _, cs := range d.ExceptionRows {
		comboCount += len(cs)
	}

	if len(writes) == 0 {
		_, err := fmt.Fprintf(out, "✅ %s の組の表は宣言と一致しています（例外の行 %d、組 %d、S3 object の組 %d）\n",
			adrPath, len(d.ExceptionRows), comboCount, len(d.S3ObjectStatements))

		return err
	}

	drifted := slices.Sorted(maps.Keys(writes))
	if checkOnly {
		return xerrors.Wrapf(errDrift, "%s（make identity-wildcard-allows-apply で書き直してください）", strings.Join(drifted, "・"))
	}

	files := make(map[string]string, len(writes))
	for p, content := range writes {
		files[filepath.Join(root, filepath.FromSlash(p))] = content
	}
	if err := atomicwrite.Apply(files, filePerm); err != nil {
		return err
	}

	_, err = fmt.Fprintf(out, "%s の組の表を宣言から書き直しました\n", strings.Join(drifted, "・"))

	return err
}
