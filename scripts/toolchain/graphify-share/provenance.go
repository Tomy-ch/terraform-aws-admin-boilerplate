package main

import (
	"encoding/json"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"scripts/lib/xerrors"
)

const (
	provenanceFile = "provenance.json"
	// provenanceVersion は、provenance.json の形の版。欄を足すか意味を変えたら上げる。
	provenanceVersion = 2
	// generatedAtLayout は、生成時刻の形（UTC、秒まで）。
	generatedAtLayout = "2006-01-02T15:04:05Z"
)

var (
	errBadProvenance = xerrors.New("❌ provenance.json が共有グラフの生成元の形ではありません")

	commitRe     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	pinVersionRe = regexp.MustCompile(`^[0-9]+(\.[0-9A-Za-z]+)+$`)
)

// provenance は、共有グラフと一緒に公開する生成元の情報である。
type provenance struct {
	Version int `json:"version"`
	// Repository は OWNER/REPO。
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
	// Workflow は、公開の workflow のファイル名。
	Workflow     string `json:"workflow"`
	RunID        int64  `json:"runId"`
	RunAttempt   int    `json:"runAttempt"`
	SourceCommit string `json:"sourceCommit"`
	// GraphCommit は、graph.json の built_at_commit。
	GraphCommit string `json:"graphCommit"`
	// GraphifyVersion は、版の値だけ（要求の行ではない）。
	GraphifyVersion string `json:"graphifyVersion"`
	// GeneratedAt は、この情報を書いた時刻。
	GeneratedAt string `json:"generatedAt"`
	// 次の3つは LLM による意味の抽出の生成元。このリポジトリは抽出しないので、常に null である。
	PromptPin              *string `json:"promptPin"`
	SemanticCommit         *string `json:"semanticCommit"`
	SemanticDiffBaseCommit *string `json:"semanticDiffBaseCommit"`
}

func provenanceFields() ([]string, error) {
	data, err := json.Marshal(provenance{})
	if err != nil {
		return nil, xerrors.Wrap(err, provenanceFile)
	}

	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, xerrors.Wrap(err, provenanceFile)
	}

	return slices.Sorted(maps.Keys(fields)), nil
}

// readProvenance は、data を共有グラフの生成元の情報として読みます。欄の過不足と重なり、形に合わない値を落とす。
func readProvenance(data []byte) (provenance, error) {
	want, err := provenanceFields()
	if err != nil {
		return provenance{}, err
	}

	// 欄の名前は字面で照らす。構造体への読み取りは、大文字小文字の違う名前と欄の欠けを受け入れる。
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return provenance{}, xerrors.Wrap(errBadProvenance, err.Error())
	}

	if err := checkUniqueKeys(data); err != nil {
		return provenance{}, xerrors.Wrap(errBadProvenance, err.Error())
	}

	if got := slices.Sorted(maps.Keys(fields)); !slices.Equal(got, want) {
		return provenance{}, xerrors.Wrapf(errBadProvenance, "欄が %q ではなく %q です", want, got)
	}

	var p provenance
	if err := json.Unmarshal(data, &p); err != nil {
		return provenance{}, xerrors.Wrap(errBadProvenance, err.Error())
	}

	return p, p.check()
}

func (p provenance) check() error {
	at, timeErr := time.Parse(generatedAtLayout, p.GeneratedAt)

	for _, c := range []struct {
		field string
		ok    bool
	}{
		{"version", p.Version == provenanceVersion},
		{"repository", strings.Count(p.Repository, "/") == 1 && !strings.HasPrefix(p.Repository, "/") && !strings.HasSuffix(p.Repository, "/")},
		{"branch", p.Branch != ""},
		{"workflow", p.Workflow == workflowFile},
		{"runId", p.RunID > 0},
		{"runAttempt", p.RunAttempt > 0},
		{"sourceCommit", commitRe.MatchString(p.SourceCommit)},
		{"graphCommit", commitRe.MatchString(p.GraphCommit)},
		{"graphifyVersion", pinVersionRe.MatchString(p.GraphifyVersion)},
		// time.Parse は、書式に無い秒の小数を受け入れる。書き直した字面と照らす。
		{"generatedAt", timeErr == nil && at.Format(generatedAtLayout) == p.GeneratedAt},
		{"promptPin", p.PromptPin == nil},
		{"semanticCommit", p.SemanticCommit == nil},
		{"semanticDiffBaseCommit", p.SemanticDiffBaseCommit == nil},
	} {
		if !c.ok {
			return xerrors.Wrapf(errBadProvenance, "%s の値が形に合いません", c.field)
		}
	}

	return nil
}

// matchGraph は、知識グラフを作った commit が、生成元の情報の graphCommit と sourceCommit に一致するかを確かめます。
// 公開の workflow は checkout した commit のグラフだけを作るので、違えば別の回の知識グラフである。
func (p provenance) matchGraph(builtAt string) error {
	if p.GraphCommit != builtAt || p.SourceCommit != builtAt {
		return xerrors.Wrapf(errMismatch, "知識グラフの commit %q、graphCommit %q、sourceCommit %q", builtAt, p.GraphCommit, p.SourceCommit)
	}

	return nil
}

// matchRun は、生成元の情報が、取得元に選んだリポジトリ repo のブランチ branch の実行 r のものかを確かめます。
// 食い違う値は artifact から来るので、端末の制御文字が効かない字面で出す。
func (p provenance) matchRun(repo repoRef, branch string, r workflowRun) error {
	for _, c := range []struct {
		field     string
		ok        bool
		got, want any
	}{
		// GitHub は、リポジトリの名前の大文字小文字を区別しない。
		{"repository", strings.EqualFold(p.Repository, repo.owner+"/"+repo.name), p.Repository, repo.owner + "/" + repo.name},
		{"branch", p.Branch == branch, p.Branch, branch},
		{"workflow", p.Workflow == workflowFile, p.Workflow, workflowFile},
		{"runId", p.RunID == r.ID, p.RunID, r.ID},
		{"runAttempt", p.RunAttempt == r.Attempt, p.RunAttempt, r.Attempt},
		{"sourceCommit", p.SourceCommit == r.HeadSHA, p.SourceCommit, r.HeadSHA},
	} {
		if !c.ok {
			return xerrors.Wrapf(errMismatch, "%s が %#v、選んだ実行は %#v", c.field, c.got, c.want)
		}
	}

	return nil
}

// runProvenance は、公開の workflow の環境変数から、実行を表す欄を埋めた生成元の情報を返します。ref は GITHUB_REF。
func runProvenance(getenv func(string) string) (p provenance, ref string, err error) {
	env := map[string]string{}
	for _, key := range []string{"GITHUB_REF", "GITHUB_SHA", "GITHUB_REPOSITORY", "GITHUB_WORKFLOW_REF", "GITHUB_RUN_ID", "GITHUB_RUN_ATTEMPT"} {
		if env[key] = getenv(key); env[key] == "" {
			return provenance{}, "", xerrors.Wrap(errMissingEnv, key)
		}
	}

	runID, err := strconv.ParseInt(env["GITHUB_RUN_ID"], 10, 64)
	if err != nil {
		return provenance{}, "", xerrors.Wrap(errBadProvenance, "GITHUB_RUN_ID が数ではありません")
	}

	attempt, err := strconv.Atoi(env["GITHUB_RUN_ATTEMPT"])
	if err != nil {
		return provenance{}, "", xerrors.Wrap(errBadProvenance, "GITHUB_RUN_ATTEMPT が数ではありません")
	}

	// OWNER/REPO/.github/workflows/<ファイル>@<ref> の形。
	workflow, _, _ := strings.Cut(env["GITHUB_WORKFLOW_REF"], "@")

	return provenance{
		Version: provenanceVersion, Repository: env["GITHUB_REPOSITORY"], Workflow: path.Base(workflow),
		RunID: runID, RunAttempt: attempt, SourceCommit: env["GITHUB_SHA"],
	}, env["GITHUB_REF"], nil
}
