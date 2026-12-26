package main

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func provFields(t *testing.T) map[string]any {
	t.Helper()

	data, err := json.Marshal(validProv)
	require.NoError(t, err)

	var fields map[string]any
	require.NoError(t, json.Unmarshal(data, &fields))

	return fields
}

func Test_provenanceFields(t *testing.T) {
	t.Parallel()

	t.Run("version 2 の欄を過不足なく返す", func(t *testing.T) {
		t.Parallel()

		got, err := provenanceFields()
		require.NoError(t, err)
		assert.Equal(t, []string{
			"branch", "generatedAt", "graphCommit", "graphifyVersion", "promptPin", "repository", "runAttempt", "runId",
			"semanticCommit", "semanticDiffBaseCommit", "sourceCommit", "version", "workflow",
		}, got)
	})
}

func Test_readProvenance(t *testing.T) {
	t.Parallel()

	t.Run("揃った情報を返す", func(t *testing.T) {
		t.Parallel()

		data, err := json.Marshal(validProv)
		require.NoError(t, err)

		got, err := readProvenance(data)
		require.NoError(t, err)
		assert.Equal(t, validProv, got)
	})

	t.Run("意味の抽出の3欄は null で書く", func(t *testing.T) {
		t.Parallel()

		fields := provFields(t)
		for _, key := range []string{"promptPin", "semanticCommit", "semanticDiffBaseCommit"} {
			got, ok := fields[key]
			assert.True(t, ok, key)
			assert.Nil(t, got, key)
		}
	})

	fields, err := provenanceFields()
	require.NoError(t, err)

	for _, key := range fields {
		t.Run(key+" の欄が欠ければ落とす", func(t *testing.T) {
			t.Parallel()

			m := provFields(t)
			delete(m, key)
			data, err := json.Marshal(m)
			require.NoError(t, err)

			_, err = readProvenance(data)
			require.ErrorIs(t, err, errBadProvenance)
		})
	}

	bad := map[string]map[string]any{
		"古い版":                               {"version": 1},
		"知らない版":                             {"version": 3},
		"リポジトリに所有者が無い":                      {"repository": "r"},
		"リポジトリの所有者が空":                       {"repository": "/r"},
		"リポジトリの名前が空":                        {"repository": "o/"},
		"リポジトリに host が付く":                   {"repository": "github.com/o/r"},
		"ブランチが空":                            {"branch": ""},
		"ほかの workflow":                      {"workflow": "other.yaml"},
		"workflow がパス":                      {"workflow": ".github/workflows/graphify.yaml"},
		"実行の ID が0":                         {"runId": 0},
		"実行の ID が負":                         {"runId": -1},
		"実行の ID が文字列":                       {"runId": "42"},
		"試行が0":                              {"runAttempt": 0},
		"生成元の commit が短い":                   {"sourceCommit": "abc"},
		"生成元の commit が41桁":                  {"sourceCommit": shaA + "a"},
		"知識グラフの commit が大文字":                {"graphCommit": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"},
		"graphify の版が要求の行":                  {"graphifyVersion": "graphifyy[terraform]==0.9.130"},
		"graphify の版が空":                     {"graphifyVersion": ""},
		"生成時刻が空":                            {"generatedAt": ""},
		"生成時刻が UTC の Z でない":                 {"generatedAt": "2026-12-23T09:00:00+09:00"},
		"生成時刻に秒の小数がある":                      {"generatedAt": "2026-12-23T00:00:00.5Z"},
		"生成時刻が無い日付":                         {"generatedAt": "2026-02-30T00:00:00Z"},
		"promptPin が null でない":              {"promptPin": "x"},
		"semanticCommit が null でない":         {"semanticCommit": shaA},
		"semanticDiffBaseCommit が null でない": {"semanticDiffBaseCommit": shaA},
		"知らない欄がある":                          {"extra": "x"},
	}
	for name, change := range bad {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()

			m := provFields(t)
			maps.Copy(m, change)
			data, err := json.Marshal(m)
			require.NoError(t, err)

			_, err = readProvenance(data)
			require.ErrorIs(t, err, errBadProvenance)
		})
	}

	for name, body := range map[string]string{"JSON でない": `{`, "空": ``, "null": `null`, "配列": `[]`} {
		t.Run(name+"なら落とす", func(t *testing.T) {
			t.Parallel()

			_, err := readProvenance([]byte(body))
			require.ErrorIs(t, err, errBadProvenance)
		})
	}

	t.Run("同じ欄が2つあれば、後の値が形に合っても落とす", func(t *testing.T) {
		t.Parallel()

		data, err := json.Marshal(validProv)
		require.NoError(t, err)

		_, err = readProvenance([]byte(`{"runId":41,` + string(data[1:])))
		require.ErrorIs(t, err, errBadProvenance)
	})

	t.Run("後ろに余分な字句があれば落とす", func(t *testing.T) {
		t.Parallel()

		data, err := json.Marshal(validProv)
		require.NoError(t, err)

		_, err = readProvenance(append(data, '{', '}'))
		require.ErrorIs(t, err, errBadProvenance)
	})

	t.Run("大文字小文字だけが違う欄の名前は、別の欄として落とす", func(t *testing.T) {
		t.Parallel()

		m := provFields(t)
		m["runid"] = m["runId"]
		delete(m, "runId")
		data, err := json.Marshal(m)
		require.NoError(t, err)

		_, err = readProvenance(data)
		require.ErrorIs(t, err, errBadProvenance)
	})
}

func Test_provenance_matchGraph(t *testing.T) {
	t.Parallel()

	t.Run("3つの commit が同じなら通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, validProv.matchGraph(shaA))
	})

	for name, change := range map[string]func(*provenance){
		"graphCommit":  func(p *provenance) { p.GraphCommit = shaB },
		"sourceCommit": func(p *provenance) { p.SourceCommit = shaB },
	} {
		t.Run(name+" だけが違えば落とす", func(t *testing.T) {
			t.Parallel()

			p := validProv
			change(&p)
			require.ErrorIs(t, p.matchGraph(shaA), errMismatch)
		})
	}
}

func Test_provenance_matchRun(t *testing.T) {
	t.Parallel()

	r := workflowRun{ID: 42, Attempt: 1, HeadSHA: shaA, Event: "push", HeadBranch: "rel/v1.0.0"}

	t.Run("選んだ実行と同じなら通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, validProv.matchRun(testRepo, "rel/v1.0.0", r))
	})

	t.Run("リポジトリの大文字小文字の違いは通す", func(t *testing.T) {
		t.Parallel()

		p := validProv
		p.Repository = "O/R"
		require.NoError(t, p.matchRun(testRepo, "rel/v1.0.0", r))
	})

	for field, change := range map[string]func(*provenance){
		"repository":   func(p *provenance) { p.Repository = "o/other" },
		"branch":       func(p *provenance) { p.Branch = "main-line" },
		"workflow":     func(p *provenance) { p.Workflow = "other.yaml" },
		"runId":        func(p *provenance) { p.RunID = 41 },
		"runAttempt":   func(p *provenance) { p.RunAttempt = 2 },
		"sourceCommit": func(p *provenance) { p.SourceCommit = shaB },
	} {
		t.Run(field+" だけが違えば、その欄を名指して落とす", func(t *testing.T) {
			t.Parallel()

			p := validProv
			change(&p)
			err := p.matchRun(testRepo, "rel/v1.0.0", r)
			require.ErrorIs(t, err, errMismatch)
			assert.Contains(t, err.Error(), field)
		})
	}
}

func Test_provenance_matchRun_controlCharacters(t *testing.T) {
	t.Parallel()

	t.Run("食い違う値の制御文字を、そのまま出さない", func(t *testing.T) {
		t.Parallel()

		p := validProv
		p.Branch = "x\x1b[2J\n"
		err := p.matchRun(testRepo, "rel/v1.0.0", workflowRun{ID: 42, Attempt: 1, HeadSHA: shaA})
		require.ErrorIs(t, err, errMismatch)
		assert.Contains(t, err.Error(), `branch が "x\x1b[2J\n"、選んだ実行は "rel/v1.0.0"`)
	})
}

func Test_runProvenance(t *testing.T) {
	t.Parallel()

	t.Run("環境変数から実行を表す欄だけを埋め、ref を返す", func(t *testing.T) {
		t.Parallel()

		p, ref, err := runProvenance(envOf(map[string]string{
			"GITHUB_REF": "refs/heads/x", "GITHUB_SHA": shaA, "GITHUB_RUN_ID": "42", "GITHUB_RUN_ATTEMPT": "3",
			"GITHUB_REPOSITORY": "o/r", "GITHUB_WORKFLOW_REF": "o/r/.github/workflows/graphify.yaml@refs/heads/x",
		}))
		require.NoError(t, err)
		assert.Equal(t, "refs/heads/x", ref)
		assert.Equal(t, provenance{Version: 2, Repository: "o/r", Workflow: "graphify.yaml", RunID: 42, RunAttempt: 3, SourceCommit: shaA}, p)
	})
}

func Test_provenance_check(t *testing.T) {
	t.Parallel()

	t.Run("形に合う値は通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, validProv.check())
	})

	t.Run("形に合わない欄を名指して落とす", func(t *testing.T) {
		t.Parallel()

		p := validProv
		p.RunAttempt = -1
		err := p.check()
		require.ErrorIs(t, err, errBadProvenance)
		assert.Contains(t, err.Error(), "runAttempt")
	})
}
