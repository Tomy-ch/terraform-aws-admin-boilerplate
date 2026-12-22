package main

import (
	"flag"
	"io"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// VPC Block Public Access の create が taint されたときに、所有者（人）が手元から state だけを直す入口
// （local.mk の local-bpa-reimport-<env>）の段。判定は CI の取り込み直しの入口（cireimport.go）と共有する。
// v1.0.0 で削除: #141

const (
	stageBPACheck  = "bpa-check"
	stageBPAImport = "bpa-import"
)

var errBPARegions = xerrors.New("❌ REGIONS は、取り込み直す region をカンマでつないだものです（例: us-east-1,us-west-2）") // v1.0.0 で削除: #141

// bpaRegions は、カンマでつないだ region の並びを返します。空・形の誤り・重複は失敗にします。 v1.0.0 で削除: #141
func bpaRegions(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, errBPARegions
	}
	var regions []string
	for r := range strings.SplitSeq(raw, ",") {
		if !regionPattern.MatchString(r) {
			return nil, xerrors.Wrapf(errBPARegions, "%q", r)
		}
		if slices.Contains(regions, r) {
			return nil, xerrors.Wrapf(errBPARegions, "%s が2回あります", r)
		}
		regions = append(regions, r)
	}

	return regions, nil
}

// localBPACheckStep は local-bpa-check です。前の試みの印を外してから、REGIONS のそれぞれで AWS 側の設定が bpaMode で update-complete であることを読み取りで確かめ、region を state に
// 残します。1つでも違えば、state に触る前に止めます。 v1.0.0 で削除: #141
func localBPACheckStep(args []string, d deps, stdout io.Writer) (string, error) {
	var raw string
	statePath, err := ciStepArgs("local-bpa-check", args, d, func(fs *flag.FlagSet) {
		fs.StringVar(&raw, "regions", "", "")
	})
	if err != nil {
		return "", err
	}
	regions, err := bpaRegions(raw)
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if err := localReady(s, stagePrepare, stageTree, stageInit); err != nil {
		return "", err
	}
	s.Done = slices.DeleteFunc(s.Done, func(stage string) bool { return stage == stageBPACheck || stage == stageBPAImport })
	s.BPARegions = nil
	if err := s.save(statePath); err != nil {
		return "", err
	}
	if err := bpaCheckRegions(d, s, regions, stdout); err != nil {
		return "", err
	}
	s.BPARegions = regions
	s.done(stageBPACheck)

	return "✅ AWS 側の設定は宣言のとおりです。state だけを取り込み直します", s.save(statePath)
}

// localBPAImportStep は local-bpa-import です。local-bpa-check が残した region のそれぞれで、resource が state に在れば
// 外し、`<region>@<region>` で import します。途中で落ちても、やり直せば state に無い region は import だけをします。
// v1.0.0 で削除: #141
func localBPAImportStep(args []string, d deps, stdout io.Writer) (string, error) {
	statePath, err := ciStepArgs("local-bpa-import", args, d, nil)
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if err := localReady(s, stageInit, stageBPACheck); err != nil {
		return "", err
	}
	if len(s.BPARegions) == 0 {
		return "", xerrors.Wrap(errLocalNotReady, "local-bpa-check が region を残していません")
	}
	s.Done = slices.DeleteFunc(s.Done, func(stage string) bool { return stage == stageBPAImport })
	if err := s.save(statePath); err != nil {
		return "", err
	}
	if err := bpaImportRegions(d, s, s.BPARegions, stdout); err != nil {
		return "", err
	}
	s.done(stageBPAImport)

	return "✅ state を取り込み直しました", s.save(statePath)
}

// localBPAShowStep は local-bpa-show です。local-bpa-import の後の state で、region のそれぞれの resource の id と
// region と aws_region がその region で、internet_gateway_block_mode が bpaMode であることを確かめます。 v1.0.0 で削除: #141
func localBPAShowStep(args []string, d deps, stdout io.Writer) (string, error) {
	statePath, err := ciStepArgs("local-bpa-show", args, d, nil)
	if err != nil {
		return "", err
	}
	s, err := loadCIState(statePath)
	if err != nil {
		return "", err
	}
	if err := localReady(s, stageBPACheck, stageBPAImport); err != nil {
		return "", err
	}
	if len(s.BPARegions) == 0 {
		return "", xerrors.Wrap(errLocalNotReady, "local-bpa-check が region を残していません")
	}
	if err := bpaVerifyRegions(d, s, s.BPARegions, stdout); err != nil {
		return "", err
	}

	return "✅ 取り込んだ state は region と宣言の mode を持っています。CI の apply を走らせ直す前に、docs/setup/account-baseline.md 3.3 の手順3 で BPA の replace が消えたことを確かめてください", nil
}
