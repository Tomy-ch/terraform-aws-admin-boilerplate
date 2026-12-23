package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var (
	errNoPages  = xerrors.New("取得した頁が1つもありません")
	errPageName = xerrors.New("頁のファイル名が page-<n>.json の形ではありません")
	errPageGap  = xerrors.New("頁が 1 から連続していません")
	errPage     = xerrors.New("頁を読めません")
	errPaging   = xerrors.New("頁の paging が食い違っています")
	errDupIssue = xerrors.New("同じ所見が2つの頁に現れました")
)

var pageName = regexp.MustCompile(`^page-([1-9][0-9]*)\.json$`)

// issue は api/issues/search が返す所見のうち、振り分けと SARIF に使う欄です。
type issue struct {
	Key       string `json:"key"`
	Rule      string `json:"rule"`
	Severity  string `json:"severity"`
	Component string `json:"component"`
	Line      int    `json:"line"`
	TextRange *struct {
		StartLine int `json:"startLine"`
	} `json:"textRange"`
	Message     string   `json:"message"`
	Impacts     []impact `json:"impacts"`
	IssueStatus string   `json:"issueStatus"`
}

type impact struct {
	SoftwareQuality string `json:"softwareQuality"`
	Severity        string `json:"severity"`
}

// page の paging は欄ごとに有無を見るため pointer で受けます。欠けた欄を 0 と読むと、
// total が 0 の空の頁と区別できません。
type page struct {
	Paging *struct {
		PageIndex *int `json:"pageIndex"`
		PageSize  *int `json:"pageSize"`
		Total     *int `json:"total"`
	} `json:"paging"`
	Issues *[]issue `json:"issues"`
}

// readPages は dir の page-<n>.json をすべて読み、頁の順に所見を並べて返します。
// 頁は 1 から欠けずに並び、どの頁も同じ pageSize と total を持ち、頁の数が
// total と pageSize から決まる数に一致し、最後の頁の外はどれも満杯でなければなりません。
func readPages(dir string) ([]issue, error) {
	entries, err := os.ReadDir(filepath.Clean(dir))
	if err != nil {
		return nil, xerrors.Wrapf(errPage, "%s: %v", dir, err)
	}
	byIndex := map[int]string{}
	for _, e := range entries {
		m := pageName.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			return nil, xerrors.Wrapf(errPageName, "%s", e.Name())
		}
		n, err := strconv.Atoi(m[1])
		if err != nil {
			return nil, xerrors.Wrapf(errPageName, "%s: %v", e.Name(), err)
		}
		byIndex[n] = e.Name()
	}
	if len(byIndex) == 0 {
		return nil, xerrors.Wrapf(errNoPages, "%s", dir)
	}

	var (
		all       []issue
		size      int
		total     int
		seen      = map[string]bool{}
		lastIndex = len(byIndex)
	)
	for i := 1; i <= lastIndex; i++ {
		name, ok := byIndex[i]
		if !ok {
			return nil, xerrors.Wrapf(errPageGap, "page-%d.json がありません（頁は %d 個）", i, lastIndex)
		}
		p, err := readPage(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if *p.Paging.PageIndex != i {
			return nil, xerrors.Wrapf(errPaging, "%s の pageIndex が %d", name, *p.Paging.PageIndex)
		}
		if i == 1 {
			size, total = *p.Paging.PageSize, *p.Paging.Total
			if size <= 0 || total < 0 {
				return nil, xerrors.Wrapf(errPaging, "%s の pageSize %d・total %d", name, size, total)
			}
		}
		if *p.Paging.PageSize != size || *p.Paging.Total != total {
			return nil, xerrors.Wrapf(errPaging, "%s の pageSize・total（%d・%d）が page-1.json（%d・%d）と違います",
				name, *p.Paging.PageSize, *p.Paging.Total, size, total)
		}
		if i < lastIndex && len(*p.Issues) != size {
			return nil, xerrors.Wrapf(errPaging, "%s は最後の頁ではないのに所見が %d 件（pageSize %d）", name, len(*p.Issues), size)
		}
		for _, is := range *p.Issues {
			if seen[is.Key] {
				return nil, xerrors.Wrapf(errDupIssue, "%s（%s）", is.Key, name)
			}
			seen[is.Key] = true
		}
		all = append(all, *p.Issues...)
	}
	if want := max(1, (total+size-1)/size); lastIndex != want {
		return nil, xerrors.Wrapf(errPaging, "頁が %d 個ありますが、total %d・pageSize %d からは %d 個です", lastIndex, total, size, want)
	}
	if len(all) != total {
		return nil, xerrors.Wrapf(errPaging, "所見が %d 件ですが、total は %d 件です", len(all), total)
	}

	return all, nil
}

func readPage(path string) (page, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return page{}, xerrors.Wrapf(errPage, "%s: %v", path, err)
	}
	var p page
	if err := json.Unmarshal(data, &p); err != nil {
		return page{}, xerrors.Wrapf(errPage, "%s: %v", path, err)
	}
	if p.Paging == nil || p.Paging.PageIndex == nil || p.Paging.PageSize == nil || p.Paging.Total == nil || p.Issues == nil {
		return page{}, xerrors.Wrapf(errPage, "%s に paging（pageIndex・pageSize・total）か issues がありません", path)
	}

	return p, nil
}
