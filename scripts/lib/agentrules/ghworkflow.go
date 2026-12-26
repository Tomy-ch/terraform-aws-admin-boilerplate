package agentrules

import "strings"

// dispatchFree は、確かめずに起動してよい workflow。environment を使わず、実環境に触れないものだけを、ファイル名で並べる。
var dispatchFree = map[string]bool{
	"closed-loop-weekly.yaml": true,
	"graphify.yaml":           true,
	"scheduled-verify.yaml":   true,
}

// ghWorkflowRun は、gh workflow run のうち、確かめてから走らせるものを見る条件。
//
// 当てないのは、dispatchFree のファイル名を1つだけ指し、ref を省くか保護ブランチにした形だけである。番号・表示名・
// 別のリポジトリ・字面で決まらない語・読まない option は、どれも当てる。
type ghWorkflowRun struct{}

func (ghWorkflowRun) match(args []Arg, ctx MatchContext) (bool, bool) {
	words, ok := literalTexts(args)
	if !ok || len(words) < 2 || words[0] != "workflow" || words[1] != "run" {
		return true, true
	}
	name := ""
	for i := 2; i < len(words); i++ {
		option, value, hasValue := strings.Cut(words[i], "=")
		if !strings.HasPrefix(option, "-") {
			if name != "" {
				return true, true
			}
			name = words[i]

			continue
		}
		if !hasValue {
			i++
			if i >= len(words) {
				return true, true
			}
			value = words[i]
		}
		if !dispatchOption(option, value, ctx) {
			return true, true
		}
	}

	return !dispatchFree[name], true
}

// dispatchOption は、option が、確かめずに起動してよい形（入力の値か、保護ブランチの ref）かを返します。
func dispatchOption(option, value string, ctx MatchContext) bool {
	switch option {
	case "-f", rawFieldFlag, "-F", "--field":
		return true
	case "-r", "--ref":
		protected, known := ctx.protected(value)

		return known && protected
	default:
		return false
	}
}
