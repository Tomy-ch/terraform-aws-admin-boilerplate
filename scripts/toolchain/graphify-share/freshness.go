package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// freshness は、共有グラフを作った commit と、作業ツリーの HEAD の関係である。
type freshness string

const (
	freshSame     freshness = "一致"
	freshOld      freshness = "古い"
	freshAhead    freshness = "先行"
	freshDiverged freshness = "分岐"
	freshUnknown  freshness = "不明"
)

// countsPattern は、git rev-list --left-right --count の出力の全体。
var countsPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\t(0|[1-9][0-9]*)\n$`)

// advice は、鮮度ごとに読み手がすること。
var advice = map[freshness]string{
	freshSame:     "手元の HEAD と同じ commit。そのまま使える",
	freshOld:      "手元の HEAD より前の commit。差分に関わる所はコードを読む",
	freshAhead:    "手元の HEAD に無い変更を含む。ベースを取り込むか、make graphify-update で手元のグラフを作る",
	freshDiverged: "手元の HEAD と両方に差がある。make graphify-update で手元のグラフを作る",
	freshUnknown:  "手元の履歴と比べられない。git fetch（浅い履歴なら git fetch --unshallow）してから取り直す",
}

func (f freshness) String() string {
	return fmt.Sprintf("%s（%s）", string(f), advice[f])
}

// freshness は、commit graphCommit と作業ツリーの HEAD の関係を返します。commit が手元の履歴に無いか、git が答えないか、浅い履歴で分岐に見えれば、不明とする。
// 未 commit の変更は見ない。
func (g github) freshness(ctx context.Context, graphCommit string) freshness {
	// 無い commit を rev-list へ渡すと、git の fatal が利用者の端末に出る。
	if _, err := g.git(ctx, "rev-parse", "--verify", "--quiet", graphCommit+"^{commit}"); err != nil {
		return freshUnknown
	}

	// 左は知識グラフの commit だけから、右は HEAD だけから届く commit の数。
	out, err := g.git(ctx, "rev-list", "--left-right", "--count", graphCommit+"...HEAD")
	if err != nil {
		return freshUnknown
	}

	counts := countsPattern.FindSubmatch(out)
	if counts == nil {
		return freshUnknown
	}

	graphOnly, headOnly := string(counts[1]) != "0", string(counts[2]) != "0"

	switch {
	case !graphOnly && !headOnly:
		return freshSame
	case !graphOnly:
		return freshOld
	case !headOnly:
		return freshAhead
	}

	// 浅い履歴では、祖先の関係が切れて分岐に見える。
	if out, err := g.git(ctx, "rev-parse", "--is-shallow-repository"); err != nil || strings.TrimSpace(string(out)) != "false" {
		return freshUnknown
	}

	return freshDiverged
}
