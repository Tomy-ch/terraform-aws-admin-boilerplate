package main

import (
	"maps"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	setupMiseUses = "./.github/actions/setup-mise"
	setupGoPrefix = "actions/setup-go@"
	// supplyGo は、actions/setup-go が供給する道具の名前です。mise の go と同じ要求を満たします。
	supplyGo = "go"
	// supplyMise は、setup-mise が供給する mise 本体の名前です。
	supplyMise = "mise"
)

var errSupply = xerrors.New("step が供給する道具を決められません")

// runPoint は、run: を持つ1つの step と、その step より前の step が確実に供給した道具と、step に届く env です。
type runPoint struct {
	Job      *wfJob
	Step     *wfStep
	Supplied map[string]bool
	Env      map[string]string
}

// runPoints は、job の run: の step ごとに、その前の step が確実に供給した道具を積み上げて返します。if: か
// continue-on-error を持つ step は、実行と成功を保証できないので、確実な供給に数えません。setup-mise の tools が式なら
// 落とします。
func runPoints(f *wfFile, j *wfJob) ([]runPoint, error) {
	supplied := map[string]bool{}
	var out []runPoint
	for i := range j.Steps {
		s := &j.Steps[i]
		if s.Run != "" {
			env := maps.Clone(f.Env)
			if env == nil {
				env = map[string]string{}
			}
			maps.Copy(env, j.Env)
			maps.Copy(env, s.Env)
			out = append(out, runPoint{Job: j, Step: s, Supplied: maps.Clone(supplied), Env: env})
			continue
		}
		got, err := stepSupplies(f.Path, s)
		if err != nil {
			return nil, err
		}
		if len(got) == 0 || !certain(s) {
			continue
		}
		for _, g := range got {
			supplied[g] = true
		}
	}
	return out, nil
}

// stepSupplies は、uses: の step が供給する道具を返します。setup-mise は mise 本体と tools の各指定、setup-go は go です。
func stepSupplies(path string, s *wfStep) ([]string, error) {
	switch {
	case s.Uses == setupMiseUses:
		tools := s.With["tools"]
		if strings.Contains(tools, "${{") {
			return nil, xerrors.Wrapf(errSupply, "%s:%d: setup-mise の tools が式です", path, s.Line)
		}
		return append([]string{supplyMise}, strings.Fields(tools)...), nil
	case strings.HasPrefix(s.Uses, setupGoPrefix):
		return []string{supplyGo}, nil
	}
	return nil, nil
}

// certain は、step が、前の step の成否に関わらず実行され、失敗すれば job を止めるかを返します。
func certain(s *wfStep) bool {
	return strings.TrimSpace(s.If) == "" && (s.ContinueOnError == "" || s.ContinueOnError == "false")
}
