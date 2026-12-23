package main

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

var errSARIF = xerrors.New("SARIF を組み立てられません")

// sarifLevel は影響の重大度を SARIF の level へ写します。code scanning は error を
// 失敗の側に数えますが、合否はこのツールの終了コードが持ちます（SARIF は表示用）。
var sarifLevel = map[int]string{
	sevBlocker: "error",
	sevHigh:    "error",
	sevMedium:  "warning",
	sevLow:     "note",
	sevInfo:    "note",
}

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

type sarifRun struct {
	Tool    sarifTool     `json:"tool"`
	Results []sarifResult `json:"results"`
}

type sarifTool struct {
	Driver sarifDriver `json:"driver"`
}

type sarifDriver struct {
	Name           string      `json:"name"`
	InformationURI string      `json:"informationUri"`
	Rules          []sarifRule `json:"rules"`
}

type sarifRule struct {
	ID string `json:"id"`
}

type sarifResult struct {
	RuleID    string          `json:"ruleId"`
	Level     string          `json:"level"`
	Message   sarifMessage    `json:"message"`
	Locations []sarifLocation `json:"locations,omitempty"`
}

type sarifMessage struct {
	Text string `json:"text"`
}

type sarifLocation struct {
	PhysicalLocation sarifPhysical `json:"physicalLocation"`
}

type sarifPhysical struct {
	ArtifactLocation sarifArtifact `json:"artifactLocation"`
	Region           *sarifRegion  `json:"region,omitempty"`
}

type sarifArtifact struct {
	URI string `json:"uri"`
}

type sarifRegion struct {
	StartLine int `json:"startLine"`
}

func sarifJSON(findings []finding) ([]byte, error) {
	var ruleIDs []string
	results := make([]sarifResult, 0, len(findings))
	for _, f := range findings {
		if !slices.Contains(ruleIDs, f.rule) {
			ruleIDs = append(ruleIDs, f.rule)
		}
		r := sarifResult{RuleID: f.rule, Level: sarifLevel[f.severity], Message: sarifMessage{Text: f.message}}
		if f.file != "" {
			loc := sarifLocation{PhysicalLocation: sarifPhysical{ArtifactLocation: sarifArtifact{URI: relURI(f.file)}}}
			if f.line > 0 {
				loc.PhysicalLocation.Region = &sarifRegion{StartLine: f.line}
			}
			r.Locations = []sarifLocation{loc}
		}
		results = append(results, r)
	}
	slices.Sort(ruleIDs)
	rules := make([]sarifRule, 0, len(ruleIDs))
	for _, id := range ruleIDs {
		rules = append(rules, sarifRule{ID: id})
	}
	doc := sarifLog{
		Schema:  "https://json.schemastore.org/sarif-2.1.0.json",
		Version: "2.1.0",
		Runs: []sarifRun{{
			Tool:    sarifTool{Driver: sarifDriver{Name: "SonarCloud", InformationURI: "https://sonarcloud.io", Rules: rules}},
			Results: results,
		}},
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, xerrors.Wrapf(errSARIF, "%v", err)
	}

	return append(out, '\n'), nil
}

// relURI はパスの要素ごとに URI の escape を掛けます。"#" や "?" を含むファイル名を断片や
// 問い合わせと、先頭の要素の ":" をスキームと読ませないためです。
func relURI(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = strings.ReplaceAll(url.PathEscape(s), ":", "%3A")
	}

	return strings.Join(parts, "/")
}
