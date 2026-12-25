package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"

	"scripts/lib/publicdiag"
	"scripts/lib/workdir"
	"scripts/lib/xerrors"
)

// 立ち上げを閉じる段の既定の VPC の読み取り（ci-bootstrap-close-vpc。repository-wide/ADR-0604 決定6、
// account-baseline/ADR-0105 決定2）。メンバーの identity root の plan の入口で、その env を手放す removed block が在るとき、
// 集合（repository-wide/ADR-0209 決定2）のすべてのリージョンで既定の VPC を数える。読むのは plan の role で、SCP の
// 使うリージョンの外への要求の拒否の例外である（organization-baseline/ADR-0101 決定12）。

const (
	stepCICloseVPC = "ec2-describe-default-vpcs"

	// defaultRegionCount は、repository-wide/ADR-0209 決定2 の既定で有効なリージョンの数です。
	defaultRegionCount     = 17
	defaultRegionPartition = "aws"
)

var (
	errCloseVPCFound   = xerrors.New("❌ 既定の VPC が残っているリージョンがあります。立ち上げを閉じる前に消してください（docs/setup/member-bootstrap.md）")
	errCloseVPCUnread  = xerrors.New("❌ 既定の VPC を読めないリージョンがあります（理由は上の行）")
	errCloseVPCRegions = xerrors.New("❌ modules/default-regions の集合を読めません")
)

// ciBootstrapCloseVPCStep は ci-bootstrap-close-vpc です。前の段が終わっていないか、その env を手放す removed block が
// 無ければ何もしません。リージョンごとに件数と判定だけを出し、VPC とアカウントの ID は出しません（ADR-0602 決定13）。
func ciBootstrapCloseVPCStep(args []string, d deps, stdout io.Writer) (string, error) {
	var regionsFile string
	statePath, err := ciStepArgs("ci-bootstrap-close-vpc", args, d, func(fs *flag.FlagSet) {
		fs.StringVar(&regionsFile, "regions-file", "", "")
	})
	if err != nil {
		return "", err
	}
	if regionsFile == "" {
		return "", xerrors.Wrap(errUsage, "ci-bootstrap-close-vpc は -regions-file が要ります")
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if !s.Close || s.Mode != ciModePlan {
		return "", xerrors.Wrap(errUsage, "既定の VPC の段は、立ち上げを閉じる順序の段を持つ plan の入口だけが持ちます")
	}
	if s.Stage != "" || !slices.Contains(s.Done, stageClose) {
		return "前の段が終わっていないので既定の VPC を読みません", nil
	}
	// 順序の段を終えた plan の入口は数を必ず残す。無い state は、黙って読まずに終えず、壊れた state として段の失敗に残す。
	if s.CloseTargets == nil || *s.CloseTargets < 0 {
		err := xerrors.Wrap(errCIState, "立ち上げを閉じる順序の段が、手放す removed block の数を残していません")
		s.fail(stageCloseVPC)
		s.Established = false
		if serr := s.save(statePath); serr != nil {
			return "", errors.Join(err, serr)
		}

		return "", err
	}
	if *s.CloseTargets == 0 {
		return "この env を手放す removed block が無いので既定の VPC を読みません", nil
	}
	err = ciRunCloseVPC(s, d, regionsFile, stdout)
	if err != nil {
		s.fail(stageCloseVPC)
		s.Established = isVerdict(err)
		if serr := s.save(statePath); serr != nil {
			return "", errors.Join(err, serr)
		}

		return "", err
	}
	s.done(stageCloseVPC)

	return fmt.Sprintf("✅ %d のリージョンに既定の VPC はありません", defaultRegionCount), s.save(statePath)
}

func ciRunCloseVPC(s ciState, d deps, regionsFile string, stdout io.Writer) error {
	regions, err := closeVPCRegions(d.readFile, regionsFile)
	if err != nil {
		return err
	}
	work, cleanup, err := workdir.Temp("", "tf-local-close-vpc-")
	if err != nil {
		return xerrors.Wrap(err, workDirDetail)
	}
	defer cleanup()
	var found, unread int
	for _, r := range regions {
		out, err := ciRunTool(d.tool, work, localEnv(d.environ, s.Profile, "AWS_REGION="+r), stepCICloseVPC, d.stderr)
		var line string
		n, perr := strconv.Atoi(strings.TrimSpace(string(out)))
		switch {
		case err != nil:
			unread++
			line = r + ": 読めません"
		// 既定の VPC はリージョンに高々1つである。ほかの値は、公開のログに出さずに読めない応答とする（ADR-0602 決定13）。
		case perr != nil || n < 0 || n > 1:
			unread++
			line = r + ": 応答が件数ではありません"
		case n == 1:
			found++
			line = r + ": 既定の VPC 1 件"
		default:
			line = r + ": 既定の VPC 0 件"
		}
		if _, werr := fmt.Fprintln(stdout, line); werr != nil {
			return werr
		}
	}
	switch {
	case found > 0:
		return xerrors.Wrapf(errCloseVPCFound, "%d のリージョン", found)
	case unread > 0:
		return xerrors.Wrapf(errCloseVPCUnread, "%d のリージョン", unread)
	}

	return nil
}

// closeVPCRegions は、modules/default-regions の output by_partition の aws の `toset([...])` の文字列の literal を
// 読みます。ほかの形、リージョンの名前でない要素、重複、repository-wide/ADR-0209 決定2 の数と違う集合は拒みます
// （読めた分だけを読むと、読まなかったリージョンの既定の VPC を見落とす）。
func closeVPCRegions(readFile func(string) ([]byte, error), path string) ([]string, error) {
	src, err := readFile(path)
	if err != nil {
		return nil, xerrors.Wrap(errCloseVPCRegions, "読めません")
	}
	file, diags := hclsyntax.ParseConfig(src, path, hcl.InitialPos)
	if diags.HasErrors() {
		return nil, xerrors.Wrap(errCloseVPCRegions, "HCL を解釈できません")
	}
	body, ok := file.Body.(*hclsyntax.Body)
	if !ok {
		return nil, errCloseVPCRegions
	}
	for _, b := range body.Blocks {
		if b.Type != "output" || len(b.Labels) != 1 || b.Labels[0] != "by_partition" {
			continue
		}
		value, ok := b.Body.Attributes["value"]
		if !ok {
			return nil, xerrors.Wrap(errCloseVPCRegions, "value がありません")
		}
		regions, err := closeVPCPartition(value.Expr)
		if err != nil {
			return nil, err
		}
		if len(regions) != defaultRegionCount {
			return nil, xerrors.Wrapf(errCloseVPCRegions, "%d 件です（%d 件のはずです）", len(regions), defaultRegionCount)
		}

		return regions, nil
	}

	return nil, xerrors.Wrap(errCloseVPCRegions, "output by_partition がありません")
}

func closeVPCPartition(expr hclsyntax.Expression) ([]string, error) {
	obj, ok := expr.(*hclsyntax.ObjectConsExpr)
	if !ok {
		return nil, xerrors.Wrap(errCloseVPCRegions, "object ではありません")
	}
	var regions []string
	for _, item := range obj.Items {
		key, diags := item.KeyExpr.Value(nil)
		if diags.HasErrors() || key.Type() != cty.String || key.AsString() != defaultRegionPartition {
			continue
		}
		if regions != nil {
			return nil, xerrors.Wrap(errCloseVPCRegions, defaultRegionPartition+" の key が2つあります")
		}
		var err error
		if regions, err = closeVPCRegionSet(item.ValueExpr); err != nil {
			return nil, err
		}
	}
	if regions == nil {
		return nil, xerrors.Wrap(errCloseVPCRegions, defaultRegionPartition+" の key がありません")
	}

	return regions, nil
}

// closeVPCRegionSet は、式が `toset([...])` でリージョンの名前の文字列の literal を重ならずに並べたものなら、その並びを
// 返します（空でも nil でない）。ほかの形は errCloseVPCRegions。
func closeVPCRegionSet(expr hclsyntax.Expression) ([]string, error) {
	call, ok := expr.(*hclsyntax.FunctionCallExpr)
	if !ok || call.Name != "toset" || len(call.Args) != 1 {
		return nil, xerrors.Wrap(errCloseVPCRegions, "toset([...]) ではありません")
	}
	tuple, ok := call.Args[0].(*hclsyntax.TupleConsExpr)
	if !ok {
		return nil, xerrors.Wrap(errCloseVPCRegions, "一覧ではありません")
	}
	regions := make([]string, 0, len(tuple.Exprs))
	for _, e := range tuple.Exprs {
		r, ok := regionLiteral(e)
		if !ok {
			return nil, xerrors.Wrap(errCloseVPCRegions, "リージョンの名前の文字列の literal でない要素があります")
		}
		if slices.Contains(regions, r) {
			return nil, xerrors.Wrapf(errCloseVPCRegions, "%s が重なっています", r)
		}
		regions = append(regions, r)
	}

	return regions, nil
}

// regionLiteral は、式が補間を持たない文字列の literal 1つで、リージョンの名前の形のときだけ、その値を返します。
// 条件式や関数の呼び出しは、値が決まっても受けない（宣言の形を literal の並びに限る）。
func regionLiteral(e hclsyntax.Expression) (string, bool) {
	t, ok := e.(*hclsyntax.TemplateExpr)
	if !ok || len(t.Parts) != 1 {
		return "", false
	}
	lit, ok := t.Parts[0].(*hclsyntax.LiteralValueExpr)
	if !ok || lit.Val.Type() != cty.String || !publicdiag.IsRegion(lit.Val.AsString()) {
		return "", false
	}

	return lit.Val.AsString(), true
}
