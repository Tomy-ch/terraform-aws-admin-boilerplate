package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

// sharedCasesFile は、同じ判定の gate を持つほかのリポジトリと共有するテスト例。直すときは revision を上げ、共有する
// すべてのリポジトリで同じ内容に直す。写しのずれはこのテストでは見つからないので、jq -S -c で整えた出力の sha256 で比べる。
const sharedCasesFile = "testdata/shared-cases.json"

// sharedCases の時刻は、gate の起動からの秒数。
type sharedCases struct {
	Revision int             `json:"revision"`
	Titles   []sharedTitle   `json:"titles"`
	Removals []sharedRemoval `json:"removals"`
	Gates    []sharedGate    `json:"gates"`
}

type sharedPull struct {
	Number int    `json:"number"`
	Head   string `json:"head"`
	Base   string `json:"base"`
}

type sharedTitle struct {
	Name  string     `json:"name"`
	Title string     `json:"title"`
	Pull  sharedPull `json:"pull"`
	Want  bool       `json:"want"`
}

type sharedRemoval struct {
	Name   string             `json:"name"`
	Base   []checksdecl.Check `json:"base"`
	Merged []string           `json:"merged"`
	Want   struct {
		Rejected []string `json:"rejected"`
		Warned   []string `json:"warned"`
	} `json:"want"`
}

type sharedGate struct {
	Name   string     `json:"name"`
	Pull   sharedPull `json:"pull"`
	Checks []struct {
		Name   string `json:"name"`
		Should bool   `json:"should"`
	} `json:"checks"`
	Elapsed int `json:"elapsed"`
	// BaseChanges は base の変更で、無ければ空。gate は手動と自動を同じに扱うので、Automatic は判定に使わない。
	BaseChanges []struct {
		At        int  `json:"at"`
		Automatic bool `json:"automatic"`
	} `json:"base_changes"`
	Runs []struct {
		ID         int64  `json:"id"`
		Check      string `json:"check"`
		Title      string `json:"title"`
		Head       string `json:"head"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		Created    int    `json:"created"`
	} `json:"runs"`
	PullBeforePass sharedPull `json:"pull_before_pass"`
	Want           string     `json:"want"`
}

// errStillPending は、1回目の問い合わせで判定が決まらず、gate が次の問い合わせまで待とうとしたことを表す。
var errStillPending = xerrors.New("判定が決まらず待っています")

// sharedVerdicts は、gates の want の語と、この gate が返す誤り。pass は誤りなし。
var sharedVerdicts = map[string]error{
	"pass":        nil,
	"pending":     errStillPending,
	"failed":      errFailed,
	"not_started": errNotStarted,
	"moved":       errPullMoved,
}

func readSharedCases(t *testing.T) sharedCases {
	t.Helper()
	raw, err := os.ReadFile(filepath.FromSlash(sharedCasesFile))
	require.NoError(t, err)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var c sharedCases
	require.NoError(t, dec.Decode(&c))
	require.Positive(t, c.Revision)
	require.NotEmpty(t, c.Titles)
	require.NotEmpty(t, c.Removals)
	require.NotEmpty(t, c.Gates)
	return c
}

func Test_sharedCases(t *testing.T) {
	t.Parallel()
	c := readSharedCases(t)

	for _, tc := range c.Titles {
		t.Run("題: "+tc.Name, func(t *testing.T) {
			t.Parallel()
			own := ownPull{number: tc.Pull.Number, base: tc.Pull.Base}
			assert.Equal(t, tc.Want, own.started(wfRun{DisplayTitle: tc.Title}))
		})
	}

	for _, tc := range c.Removals {
		t.Run("検査を外す変更: "+tc.Name, func(t *testing.T) {
			t.Parallel()
			var merged checksdecl.Decl
			for _, name := range tc.Merged {
				merged.Checks = append(merged.Checks, checksdecl.Check{Name: name})
			}
			notes, err := judgeRemoved(removedChecks(checksdecl.Decl{Checks: tc.Base}, merged))
			if len(tc.Want.Rejected) == 0 {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, errRemoved)
				require.ErrorContains(t, err, checksdecl.JoinNames(tc.Want.Rejected)+"（")
			}
			require.Len(t, notes, len(tc.Want.Warned))
			for i, name := range tc.Want.Warned {
				assert.Contains(t, notes[i], "検査 "+name+" を外します")
			}
		})
	}

	seen := map[string]bool{}
	for _, tc := range c.Gates {
		want, ok := sharedVerdicts[tc.Want]
		require.True(t, ok, "want=%q を知りません（%s）", tc.Want, tc.Name)
		seen[tc.Want] = true
		t.Run("gate: "+tc.Name, func(t *testing.T) {
			t.Parallel()
			err := runSharedGate(t, tc)
			if want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, want)
		})
	}
	assert.Len(t, seen, len(sharedVerdicts), "want のどの語にも例が要ります")
}

// runSharedGate は、gate を例の Pull Request で起動し、起動から Elapsed 秒の時刻に1回だけ問い合わせさせた結果を返す。
func runSharedGate(t *testing.T, tc sharedGate) error {
	t.Helper()
	var decl checksdecl.Decl
	yes := true
	for _, c := range tc.Checks {
		paths := []string{}
		if !c.Should {
			paths = []string{"not-changed/**"}
		}
		decl.Checks = append(decl.Checks, checksdecl.Check{Name: c.Name, Workflow: c.Name + ".yaml", Paths: paths, Scope: "change", Required: &yes})
	}
	raw, err := json.Marshal(decl)
	require.NoError(t, err)
	tree := map[string]string{checksdecl.File: string(raw), branchdecl.File: strings.Replace(branchesFixture, "production", tc.Pull.Base, 1)}
	head := tc.Pull.Head
	g := fakeGit{trees: map[string]map[string]string{"base": tree, head: tree}, rng: "base..." + head, files: []string{"a.txt"}}

	var runs []wfRun
	for _, r := range tc.Runs {
		require.True(t, strings.Contains(string(raw), `"`+r.Check+`.yaml"`), "run の検査 %q が checks にありません", r.Check)
		runs = append(runs, wfRun{
			ID: r.ID, Path: ".github/workflows/" + r.Check + ".yaml", Event: "pull_request", HeadSHA: r.Head, DisplayTitle: r.Title,
			RunAttempt: 1, Status: r.Status, Conclusion: r.Conclusion, CreatedAt: t0.Add(time.Duration(r.Created) * time.Second),
		})
	}
	now := t0
	api := runsAPI{
		created: func(context.Context, int64) (time.Time, error) { return t0, nil },
		list:    func(context.Context, runsQuery) ([]wfRun, rateInfo, error) { return runs, rateInfo{remaining: -1}, nil },
		pull: func(_ context.Context, number int) (pullState, error) {
			assert.Equal(t, tc.Pull.Number, number)
			s := pullState{headSHA: tc.PullBeforePass.Head, base: tc.PullBeforePass.Base}
			for _, c := range tc.BaseChanges {
				if at := t0.Add(time.Duration(c.At) * time.Second); !at.After(now) {
					s.changes = append(s.changes, baseChange{At: at, From: "x", To: "y"})
				}
			}
			return s, nil
		},
		jobs: func(context.Context, int64, int) ([]runJob, int, error) { return nil, 0, nil },
	}
	c := clock{now: func() time.Time { return now }, sleep: func(context.Context, time.Duration) error {
		if now.After(t0) {
			return errStillPending
		}
		now = t0.Add(time.Duration(tc.Elapsed) * time.Second)
		return nil
	}}
	env := envOf(map[string]string{"GITHUB_RUN_ID": "42", "GITHUB_EVENT_PATH": eventFile(t, eventOf(tc.Pull.Number, head, "feature/x", 100))})
	return runWith([]string{"poll", "--decl-rev", "base", "--base", "base", "--head", head, "--base-ref", tc.Pull.Base}, g.reader(), env, &bytes.Buffer{}, api, c)
}
