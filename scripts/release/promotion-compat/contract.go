package main

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"scripts/lib/egressdecl"
	"scripts/lib/xerrors"
)

// gateTarget は、promotion-lock の受付を走らせる make の入口。lockFileEnv は、その受付が判定の組を書くファイルの入力
// （scripts/release/promotion-lock/main.go の gate の入力）。artifact と output の照合は、この入口を run する step を起点にする。
const (
	gateTarget  = "promotion-lock-gate"
	lockFileEnv = "PROMOTION_LOCK_FILE"
)

// stepRef は、式の中の step の文脈への参照。読める形は `steps.<id>.outputs.<鍵>`・`steps.<id>.outputs['<鍵>']`
// （"" も）・`steps.<id>.outcome`・`steps.<id>.conclusion` で、`steps.` か `steps[` を持ちながらこれらに当たらない出現
// （step の id を添字で書く形を含む）は読めないとする。
var (
	stepRef  = regexp.MustCompile(`steps\.([A-Za-z0-9_-]+)\.(?:outputs(?:\.([A-Za-z0-9_-]+)|\[['"]([A-Za-z0-9_-]+)['"]\])|(?:outcome|conclusion)\b)`)
	stepWord = regexp.MustCompile(`steps\s*[.\[]`)
)

// ref は、step の文脈への参照1つ。key は output の鍵（outcome・conclusion なら空）。
type ref struct{ step, key string }

// stepRefs は、式 text の中の step の文脈への参照を返します。`steps.` か `steps[` の出現の位置ごとに、そこから読める形が
// 始まることを要り、1つでも読めない位置が在れば ok は偽。
func stepRefs(text string) ([]ref, bool) {
	words := stepWord.FindAllStringIndex(text, -1)
	out := make([]ref, 0, len(words))
	for _, w := range words {
		m := stepRef.FindStringSubmatchIndex(text[w[0]:])
		if m == nil || m[0] != 0 {
			return nil, false
		}
		sub := text[w[0]:]
		key := ""
		for _, g := range [][2]int{{m[4], m[5]}, {m[6], m[7]}} {
			if g[0] >= 0 {
				key = sub[g[0]:g[1]]
			}
		}
		out = append(out, ref{step: sub[m[2]:m[3]], key: key})
	}
	return out, true
}

// wfFile は、workflow のうち照合に使う欄。names は REST の job の一覧で名前がただ1つに決まる job の id → 名前。
type wfFile struct {
	RunName string           `yaml:"run-name"`
	On      yaml.Node        `yaml:"on"`
	Jobs    map[string]wfJob `yaml:"jobs"`
	names   map[string]string
}

// hasEvent は、on: が event で起動するかを返します。on: の3つの書き方（文字列・列・mapping）を読み、ほかの形は偽。
func (f wfFile) hasEvent(event string) bool {
	switch f.On.Kind {
	case yaml.ScalarNode:
		return f.On.Value == event
	case yaml.SequenceNode:
		for _, n := range f.On.Content {
			if n.Kind == yaml.ScalarNode && n.Value == event {
				return true
			}
		}
	case yaml.MappingNode:
		for i := 0; i < len(f.On.Content); i += 2 {
			if f.On.Content[i].Value == event {
				return true
			}
		}
	}
	return false
}

type wfJob struct {
	Outputs map[string]string `yaml:"outputs"`
	Steps   []wfStep          `yaml:"steps"`
}

// exprSource は、job の式を持ちうる欄1つ。where はその欄の名指し、text はその値。
type exprSource struct{ where, text string }

// exprSources は、job の outputs の値と、各 step の式を持ちうる欄の値を返します。
func (j wfJob) exprSources() []exprSource {
	var texts []exprSource
	for k, v := range j.Outputs {
		texts = append(texts, exprSource{where: "output " + k, text: v})
	}
	for i, s := range j.Steps {
		for _, e := range s.exprs() {
			texts = append(texts, exprSource{where: fmt.Sprintf("step %d", i+1), text: e})
		}
	}
	return texts
}

type wfStep struct {
	ID               string            `yaml:"id"`
	WorkingDirectory string            `yaml:"working-directory"`
	Uses             string            `yaml:"uses"`
	Run              string            `yaml:"run"`
	If               string            `yaml:"if"`
	Env              map[string]string `yaml:"env"`
	With             map[string]string `yaml:"with"`
}

// exprs は、step の式を持ちうる欄の値を返します。
func (s wfStep) exprs() []string {
	out := make([]string, 0, 2+len(s.Env)+len(s.With))
	out = append(out, s.Run, s.If)
	for _, v := range s.Env {
		out = append(out, v)
	}
	for _, v := range s.With {
		out = append(out, v)
	}
	return out
}

// workflows は、merge の木の workflow をファイル名ごとに遅延して読む。読めなかったファイルは err を持つ。
type workflows struct {
	read  func(name string) (string, error)
	cache map[string]wfResult
}

type wfResult struct {
	f   wfFile
	err error
}

func workflowsAt(d deps, dir, merge string) *workflows {
	return &workflows{
		read: func(name string) (string, error) {
			b, err := d.git(dir, "show", merge+":.github/workflows/"+name)
			return string(b), err
		},
		cache: map[string]wfResult{},
	}
}

// get は、name の workflow を読みます。無いか YAML として読めなければ誤り。
func (w *workflows) get(name string) (wfFile, error) {
	if r, ok := w.cache[name]; ok {
		return r.f, r.err
	}
	var r wfResult
	text, err := w.read(name)
	if err != nil {
		r.err = xerrors.Wrapf(err, "merge の木に workflow %s がありません", name)
	} else if err := yaml.Unmarshal([]byte(text), &r.f); err != nil {
		r.err = xerrors.Wrapf(err, "merge の木の workflow %s を読めません", name)
	} else {
		r.f.names = egressdecl.JobNames([]byte(text))
	}
	w.cache[name] = r
	return r.f, r.err
}

// hasJob は、REST の job の一覧で job の名前を持つ job が、ちょうど1つに決まるかを返します。受付は同じ名前の job が2つ
// 在ると読めないので、名前を字面から決められない job（matrix・reusable workflow・式の name）と重なりうるときも偽。
func (f wfFile) hasJob(job string) bool {
	n := 0
	for _, name := range f.names {
		if name == job {
			n++
		}
	}
	return n == 1
}

// gateStep は、gateTarget を run する step を探し、その job の id と step の位置を返します。id を持つその step が
// ちょうど1つでなければ誤り。
func (f wfFile) gateStep(file string) (string, int, error) {
	type hit struct {
		job string
		at  int
	}
	var hits []hit
	for jid, j := range f.Jobs {
		for i, s := range j.Steps {
			targets, ok := makeTargets(s.Run)
			if !ok && strings.Contains(s.Run, gateTarget) {
				return "", 0, xerrors.Newf("merge の木の %s の job %s の step %d の make の呼び出しを読めず、%s を run する step を数えられません", file, jid, i+1, gateTarget)
			}
			if slices.Contains(targets, gateTarget) {
				hits = append(hits, hit{job: jid, at: i})
			}
		}
	}
	if len(hits) != 1 || f.Jobs[hits[0].job].Steps[hits[0].at].ID == "" {
		return "", 0, xerrors.Newf("merge の木の %s に、id を持って make %s を run する step が %d 件です（id を持つ1件を期待）", file, gateTarget, len(hits))
	}
	return hits[0].job, hits[0].at, nil
}

// contractTools は、contract の入口を持つ受付の道具と、その行を照らす関数。
var contractTools = []struct {
	name  string
	check func(lines []string, wf *workflows) []string
}{
	{toolOrder, orderReasons},
	{toolLock, lockReasons},
	{toolSettings, sourceReasons},
}

// contractReasons は、先頭の受付の道具（[contractTools]）の contract を tipDir（先頭の宣言を置いた木）で起動し、
// その行を merge の木の workflow と照らします。
func contractReasons(d deps, tipDir string, bins map[string]string, wf *workflows) []string {
	var reasons []string
	for _, ct := range contractTools {
		tool := ct.name
		out, code, err := d.exec(bins[tool], tipDir, nil, "contract")
		switch {
		case err != nil:
			reasons = append(reasons, fmt.Sprintf("%s を起動できません: %v", tool, err))
			continue
		case code != 0 && lacksEntry(out):
			reasons = append(reasons, fmt.Sprintf("先頭の %s が contract の入口を持ちません。先に受付の名前の一覧の入口を、このデプロイブランチへ昇格してください", tool))
			continue
		case code != 0:
			reasons = append(reasons, fmt.Sprintf("先頭の %s contract が失敗しました: %s", tool, lastLines(out, 3)))
			continue
		}
		lines := contractLines(out, tool)
		if len(lines) == 0 {
			reasons = append(reasons, fmt.Sprintf("先頭の %s contract が契約の行を1つも出しません", tool))
			continue
		}
		reasons = append(reasons, ct.check(lines, wf)...)
	}
	return reasons
}

// contractLines は、out の `<tool>: contract ` で始まる行の残りを返します。
func contractLines(out, tool string) []string {
	prefix := tool + ": contract "
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(l, prefix); ok {
			lines = append(lines, rest)
		}
	}
	return lines
}

// orderReasons は、`<宛先> <先行> <workflow> <job>` の行ごとに、merge の木の workflow がその job を持つかを照らします。
func orderReasons(lines []string, wf *workflows) []string {
	var reasons []string
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) != 4 {
			reasons = append(reasons, fmt.Sprintf("promotion-order の契約の行 %q を読めません", l))
			continue
		}
		file, err := wf.get(f[2])
		if err != nil {
			reasons = append(reasons, fmt.Sprintf("%s の先行 %s: %v", f[0], f[1], err))
			continue
		}
		if !file.hasJob(f[3]) {
			reasons = append(reasons, fmt.Sprintf("%s の先行 %s: merge の木の %s に、受付が探す job %s がありません", f[0], f[1], f[2], f[3]))
		}
	}
	return reasons
}

// sourceReasons は、repo-settings の `<種類> <workflow> <値>` の行を、merge の木の workflow と照らします。種類は job
// （その名前の job がただ1つ在る）と event（on: がそのイベントで起動する）。
func sourceReasons(lines []string, wf *workflows) []string {
	var reasons []string
	for _, l := range lines {
		f := strings.Fields(l)
		if len(f) != 3 {
			reasons = append(reasons, fmt.Sprintf("repo-settings の契約の行 %q を読めません", l))
			continue
		}
		file, err := wf.get(f[1])
		if err != nil {
			reasons = append(reasons, err.Error())
			continue
		}
		switch f[0] {
		case "job":
			if !file.hasJob(f[2]) {
				reasons = append(reasons, fmt.Sprintf("merge の木の %s に、出所の検査が探す job %s がありません", f[1], f[2]))
			}
		case "event":
			if !file.hasEvent(f[2]) {
				reasons = append(reasons, fmt.Sprintf("merge の木の %s が、出所の検査が探す %s で起動しません", f[1], f[2]))
			}
		default:
			reasons = append(reasons, fmt.Sprintf("repo-settings の契約の種類 %q を知りません", f[0]))
		}
	}
	return reasons
}

// lockReasons は、promotion-lock の `<種類> <workflow> <値>` の行を、merge の木の workflow と照らします。値は行の残り全体。
func lockReasons(lines []string, wf *workflows) []string {
	var reasons []string
	c := lockDecl{outputs: map[string][]string{}, jobs: map[string][]string{}, artifacts: map[string][2]string{}}
	for _, l := range lines {
		kind, rest, ok1 := strings.Cut(l, " ")
		file, value, ok2 := strings.Cut(rest, " ")
		if !ok1 || !ok2 || value == "" {
			reasons = append(reasons, fmt.Sprintf("promotion-lock の契約の行 %q を読めません", l))
			continue
		}
		f, err := wf.get(file)
		if err != nil {
			reasons = append(reasons, err.Error())
			continue
		}
		reasons = append(reasons, c.add(kind, file, value, f)...)
	}
	reasons = append(reasons, c.artifactReasons(wf)...)
	return append(reasons, c.outputReasons(wf)...)
}

// lockDecl は、promotion-lock の契約の行のうち、workflow ごとに集めてから照らすもの。artifacts は workflow → {name の式,
// ファイル}。
type lockDecl struct {
	outputs, jobs map[string][]string
	artifacts     map[string][2]string
}

// add は、workflow file（中身は f）についての契約の行 `<kind> <file> <value>` を集め、その場で照らせる種類の理由を返します。
func (c lockDecl) add(kind, file, value string, f wfFile) []string {
	switch kind {
	case "job":
		c.jobs[file] = append(c.jobs[file], value)
		if !f.hasJob(value) {
			return []string{fmt.Sprintf("merge の木の %s に、受付が探す job %s がありません", file, value)}
		}
	case "run-name":
		if f.RunName != value {
			return []string{fmt.Sprintf("merge の木の %s の run-name %q が、受付が読む形 %q と違います", file, f.RunName, value)}
		}
	case "artifact-name":
		a := c.artifacts[file]
		a[0] = value
		c.artifacts[file] = a
	case "artifact-file":
		a := c.artifacts[file]
		a[1] = value
		c.artifacts[file] = a
	case "output":
		c.outputs[file] = append(c.outputs[file], value)
	default:
		return []string{fmt.Sprintf("promotion-lock の契約の種類 %q を知りません", kind)}
	}
	return nil
}

// artifactReasons は、集めた artifact の名前とファイルの組を、merge の木の workflow と照らします。
func (c lockDecl) artifactReasons(wf *workflows) []string {
	var reasons []string
	for file, a := range c.artifacts {
		if a[0] == "" || a[1] == "" {
			reasons = append(reasons, fmt.Sprintf("promotion-lock の契約が、%s の artifact の名前とファイルの片方しか持ちません", file))
			continue
		}
		f, _ := wf.get(file)
		reasons = append(reasons, f.artifactReasons(file, a[0], a[1])...)
	}
	return reasons
}

// outputReasons は、集めた output の鍵と、受付を走らせる job が受付の確かめる job であることを、merge の木の workflow と照らします。
func (c lockDecl) outputReasons(wf *workflows) []string {
	var reasons []string
	for file, keys := range c.outputs {
		f, _ := wf.get(file)
		reasons = append(reasons, f.outputReasons(file, keys)...)
		if jid, _, err := f.gateStep(file); err == nil && !slices.Contains(c.jobs[file], f.names[jid]) {
			reasons = append(reasons, fmt.Sprintf("merge の木の %s で受付を走らせる job %s が、受付が成功を確かめる job %v ではありません", file, jid, c.jobs[file]))
		}
	}
	return reasons
}

// exprBody は、`${{ ... }}` の式の本体。
var exprBody = regexp.MustCompile(`\$\{\{(.*?)\}\}`)

// exprKey は、`${{ }}` の中の、引用の外の空白だけを除いた比較の鍵を返します。式の外の字面と引用の中は、そのまま比べる。
func exprKey(s string) string {
	return exprBody.ReplaceAllStringFunc(s, func(m string) string {
		var b strings.Builder
		var quote rune
		for _, r := range m {
			switch {
			case quote != 0:
				if r == quote {
					quote = 0
				}
			case r == '\'' || r == '"':
				quote = r
			case r == ' ' || r == '\t':
				continue
			}
			b.WriteRune(r)
		}
		return b.String()
	})
}

// artifactReasons は、workflow の中で name の式を使う upload の step がちょうど1つで、それが gate の step と同じ job の後に
// 在り、gate の step が lockFileEnv に置くファイル（名前が lockFile）を上げるかを照らします。
func (f wfFile) artifactReasons(file, name, lockFile string) []string {
	jid, at, err := f.gateStep(file)
	if err != nil {
		return []string{err.Error()}
	}
	src := f.Jobs[jid].Steps[at].Env[lockFileEnv]
	if src == "" || path.Base(src) != lockFile {
		return []string{fmt.Sprintf("merge の木の %s の受付の step が、%s に %s を置きません（%q）", file, lockFileEnv, lockFile, src)}
	}
	type hit struct {
		job  string
		at   int
		path string
	}
	var ups []hit
	for id, j := range f.Jobs {
		for i, s := range j.Steps {
			if strings.HasPrefix(s.Uses, "actions/upload-artifact@") && exprKey(s.With["name"]) == exprKey(name) {
				ups = append(ups, hit{job: id, at: i, path: s.With["path"]})
			}
		}
	}
	if len(ups) != 1 || ups[0].job != jid || ups[0].at <= at || ups[0].path != src {
		return []string{fmt.Sprintf("merge の木の %s で name %q を使う upload の step が、job %s の受付の後で %s を上げるただ1つの step ではありません（%d 件）", file, name, jid, src, len(ups))}
	}
	return nil
}

// outputReasons は、gate の step の job の中の step の output への参照（job の outputs と各 step の式）を解き、受付の step
// への参照の鍵が keys に在るか、参照先の step がその job に在るかを照らします。
func (f wfFile) outputReasons(file string, keys []string) []string {
	jid, at, err := f.gateStep(file)
	if err != nil {
		return []string{err.Error()}
	}
	j := f.Jobs[jid]
	gate := j.Steps[at].ID
	ids := map[string]bool{}
	for _, s := range j.Steps {
		if s.ID != "" {
			ids[s.ID] = true
		}
	}
	texts := j.exprSources()
	var reasons []string
	for _, t := range texts {
		refs, ok := stepRefs(t.text)
		if !ok {
			reasons = append(reasons, fmt.Sprintf("merge の木の %s の job %s の %s の式 %q で、step の参照を読めません", file, jid, t.where, t.text))
			continue
		}
		for _, r := range refs {
			switch {
			case !ids[r.step]:
				reasons = append(reasons, fmt.Sprintf("merge の木の %s の job %s が、無い step %s を参照します", file, jid, r.step))
			case r.step == gate && r.key != "" && !slices.Contains(keys, r.key):
				reasons = append(reasons, fmt.Sprintf("merge の木の %s が、受付の書かない output %s を読みます", file, r.key))
			}
		}
	}
	return reasons
}
